package tool

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A scheduler wake identifies the notifier. It does not identify the operation
// the waiter was blocked on or the event that completed that operation.
type dominantSleepHop struct {
	event types.RuntimeWakeupEvent
	wait  *types.TraceWakeupMeasuredWait
	path  string
}

func dominantSleepCompletion(ctx *types.BusContext) (gap string, rejection string) {
	if ctx.AnalysisIR == nil || !ctx.AttachedTraceMaterial.SinglePhysicalSource() {
		return "", ""
	}
	pid, start, end, ok := types.KnownSingleFrameTraceTarget(&ctx.AnalysisIR.RequestModel)
	if !ok {
		return "", ""
	}
	var records []types.ObservationRecord
	for _, result := range ctx.Mutable.DispatchToolResults() {
		if result.ToolName == "trace_query" && result.Success && result.TraceViewCancellation == nil {
			records = append(records, result.Observations...)
		}
	}
	var hops []dominantSleepHop
	var primary dominantSleepHop
	for _, record := range records {
		event, ok := types.DecodeRuntimeWakeupEvent(record)
		if !ok || event.Waker.PID <= 0 {
			continue
		}
		wait, ok := types.DecodeTraceWakeupMeasuredWait(record)
		if !ok || wait.SegmentState != "s_sleep" {
			continue
		}
		hop := dominantSleepHop{event: event, wait: wait, path: record.SourceRef.Path}
		hops = append(hops, hop)
		overlap := math.Min(end, wait.EndTs) - math.Max(start, wait.StartTs)
		if event.Wakee.PID == pid && event.Timestamp <= end && overlap > (end-start)/2 {
			primary = hop
		}
	}
	if primary.wait == nil {
		return "", ""
	}

	var pending, gaps []string
	type wakeKey struct {
		path string
		line int
	}
	native := make(map[wakeKey]types.TraceBlockingWait)
	for _, record := range records {
		if d := record.TraceBlockingDiagnosis; d != nil && d.Target.PID == pid && d.Window.StartTs == start && d.Window.EndTs == end {
			for i := range d.Waits {
				for hop := &d.Waits[i]; hop != nil; hop = hop.Upstream {
					native[wakeKey{record.SourceRef.Path, hop.WakeupLine}] = *hop
				}
			}
		}
	}
	// Walk upstream only while an observed sleep accounts for most of the
	// downstream interval. Choose the latest wake if the same peer slept again.
	for hop := primary; hop.wait != nil; {
		start := hop.wait.StartTs
		if hop.wait.ActualStartTs != nil {
			start = *hop.wait.ActualStartTs
		}
		var upstream dominantSleepHop
		for _, candidate := range hops {
			if candidate.path == hop.path && candidate.event.Wakee.PID == hop.event.Waker.PID &&
				candidate.event.Timestamp < hop.event.Timestamp &&
				math.Min(hop.event.Timestamp, candidate.wait.EndTs)-math.Max(start, candidate.wait.StartTs) > (hop.event.Timestamp-start)/2 &&
				(upstream.wait == nil || candidate.event.Timestamp > upstream.event.Timestamp) {
				upstream = candidate
			}
		}
		workStart := start
		if upstream.wait != nil {
			workStart = upstream.event.Timestamp
		}
		measured, hasNative := native[wakeKey{hop.path, hop.event.Line}]
		if dominantSleepCompletionWitness(records, hop) || hasNative && (measured.Binder != nil ||
			measured.Lock != nil && (measured.Lock.Source == "contention_payload" || measured.Lock.Source == "ns_span_derivation")) {
			hop = upstream
			continue
		}
		waiter, peer := hop.event.Wakee.PID, hop.event.Waker.PID
		wake := hop.event.Timestamp
		// Use a local boundary search to preserve the actual entry/exit
		// records, independently of a potentially truncated peer work roster.
		const boundarySeconds = 0.0005
		for _, probe := range []struct {
			pid        int
			start, end float64
			boundary   bool
			purpose    string
		}{
			{waiter, math.Max(0, start-boundarySeconds), start, true, "what the waiter entered before sleeping"},
			{peer, workStart, wake, false, "what the waker did before the handoff"},
			{peer, math.Max(workStart, wake-boundarySeconds), wake, true, "which event completed the wait"},
		} {
			if !hasNative && !dominantSleepProbeRead(records, hop.path, probe.pid, probe.start, probe.end, probe.boundary) {
				pending = append(pending, fmt.Sprintf("trace_query(source=\"attached_trace\", view=\"event_search\", pid=%d, time_start=%.9f, time_end=%.9f, limit=40) for %s", probe.pid, probe.start, probe.end, probe.purpose))
			}
		}
		gaps = append(gaps, fmt.Sprintf("TID %d → TID %d: wakeup at L%d is observed. Missing evidence linking what TID %d was waiting for at sleep entry L%d to the operation TID %d completed at the handoff",
			peer, waiter, hop.event.Line, waiter, hop.wait.StartLine, peer))
		hop = upstream
	}
	if len(pending) != 0 {
		return "", "dominant sleep needs focused follow-up before completion. Prefer one frame_root_cause_bundle for the exact requested frame, which measures the peer in the wait interval. For individual raw probes use these arguments without pattern, event_types, event_names or other filters: " +
			strings.Join(pending, " | ") + ". Boundary queries require complete rows, so raise limit if truncated."
	}
	if len(gaps) != 0 {
		gap = "Dominant sleep remains unresolved. " + strings.Join(gaps, " | ")
	}
	return gap, ""
}

func dominantSleepProbeRead(records []types.ObservationRecord, path string, pid int, start, end float64, boundary bool) bool {
	const timestampResolution = 0.000001
	for _, record := range records {
		inventory := record.EventSearchInventory
		if inventory == nil || record.SourceRef.Path != path || inventory.Query.PID != pid ||
			!types.IsValidTraceEventSearchInventoryRecord(record) {
			continue
		}
		query, coverage := inventory.Query, inventory.Coverage
		scan := coverage.ScanScope
		if scan == nil || !scan.TimeStartApplied || !scan.TimeEndApplied || !coverage.ScopeComplete ||
			scan.TimeStart > start+timestampResolution || scan.TimeEnd < end-timestampResolution ||
			query.Pattern != "" || query.SpanName != "" || len(query.Patterns)+len(query.EventTypes)+len(query.EventNames)+len(query.TraceMarkActions)+len(query.EventFieldFilters) != 0 {
			continue
		}
		if !boundary || inventory.RowsComplete {
			return true
		}
	}
	return false
}

func dominantSleepCompletionWitness(records []types.ObservationRecord, hop dominantSleepHop) bool {
	// The native Binder and block-IO publications verify the same operation
	// across the wait and its completion. Join their exact wakeup line.
	line := strconv.Itoa(hop.event.Line)
	for _, record := range records {
		if record.SourceRef.Path != hop.path ||
			(record.Predicate != "target_binder_wait_interval" && record.Predicate != "io_latency") {
			continue
		}
		waiter, _ := traceThreadLabelTrailingPID(record.Subject)
		if waiter != hop.event.Wakee.PID {
			continue
		}
		if record.Predicate == "target_binder_wait_interval" && record.Object == "verified_reply_wakeup" &&
			record.Span.LineStart == hop.wait.StartLine && record.Span.LineEnd == hop.event.Line {
			return true
		}
		endpoints := record.IORequestEndpoints
		peer, _ := traceThreadLabelTrailingPID(traceObservationNoteValue(record.RichNotes, types.TraceNoteKeyIOCompleteThread))
		if endpoints != nil && endpoints.CompleteLine > 0 && endpoints.CompleteLine <= hop.event.Line &&
			peer == hop.event.Waker.PID &&
			traceObservationNoteValue(record.RichNotes, types.TraceNoteKeyIOCompletionWokeIssuer) == "true" &&
			traceObservationNoteValue(record.RichNotes, types.TraceNoteKeyIOWakeupLine) == line {
			return true
		}
	}
	return false
}
