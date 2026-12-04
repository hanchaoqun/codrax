package tool

import (
	"encoding/json"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// This joins only witnesses already held by one query result. In particular
// a later thread_timeline query, even on the same pathname, cannot complete
// a missing switch. Indices below retain only candidate wake/switch lines.
func traceQueryBindFirstDispatches(result tracequery.Result, records []types.ObservationRecord) {
	// Only consume the private partition retained by this native query. A
	// replay that grafts a serialized public timeline onto a chain does not
	// prove that the two were measured from the same source generation.
	if result.Timeline != nil {
		return
	}
	tl, chain := result.NativeTargetTimeline(), result.WakeupChain
	if tl == nil || chain == nil || len(chain.Edges) == 0 || tl.IntegrityFailure != "" || tl.MeasurementDomain == nil ||
		tl.Thread.PID <= 0 || tl.Thread.TGID <= 0 || tl.Thread != chain.Target || tl.Window.StartTs != chain.Window.StartTs ||
		tl.Window.EndTs != chain.Window.EndTs || len(result.TraceArtifacts) != 1 {
		return
	}
	domain, src := tl.MeasurementDomain, result.TraceArtifacts[0]
	if domain.Version != 1 || domain.Status != "constructed_partition" || domain.Method != "thread_timeline" || domain.PartitionID == "" ||
		domain.TargetTID != tl.Thread.PID || domain.WindowStartTs != tl.Window.StartTs || domain.WindowEndTs != tl.Window.EndTs ||
		domain.QueryLineStart != 0 || domain.QueryLineEnd != 0 || src.SourcePath != result.SourcePath || src.SourcePath == "" ||
		src.VirtualLineBase != 0 || src.BundleSchema != "" || src.LocalLineCount <= 0 || !src.CausalCompatible ||
		src.TimeDomain == "" || src.CanonicalTimeDomain != src.TimeDomain || src.ClockAlignment != "identity" {
		return
	}
	type witness struct {
		waker, wakee tracequery.ThreadRef
		at           float64
		wait         types.TraceWakeupMeasuredWait
		sleep, ready *tracequery.Interval
		conflict     bool
	}
	wakes := map[int]*witness{}
	for _, e := range chain.Edges {
		if e.Wakee.PID != tl.Thread.PID || e.WakeupLine <= 0 {
			continue
		}
		w := wakes[e.WakeupLine]
		valid := e.Wakee == tl.Thread && e.Waker.PID > 0 && e.MeasuredWait.Valid() && e.MeasuredWait.EndTs == e.WakeupTs && e.MeasuredWait.SegmentEndTs == e.WakeupTs
		if w != nil {
			if !valid || e.Waker != w.waker || e.Wakee != w.wakee || e.WakeupTs != w.at || !sameDispatchWait(*e.MeasuredWait, w.wait) {
				w.conflict = true
			}
			continue
		}
		w = &witness{waker: e.Waker, wakee: e.Wakee, at: e.WakeupTs, conflict: !valid}
		if valid {
			w.wait = *e.MeasuredWait
		}
		wakes[e.WakeupLine] = w
	}
	if len(wakes) == 0 {
		return
	}
	for _, e := range chain.Edges {
		if w := wakes[e.WakeupLine]; w != nil && e.Wakee != w.wakee {
			w.conflict = true // one physical wake row cannot name two targets
		}
	}
	// The line, not just the timestamp, must be shared at both boundaries.
	for i := range tl.Intervals {
		row := &tl.Intervals[i]
		if w := wakes[row.EndLine]; w != nil && !w.conflict {
			if (w.sleep != nil && *w.sleep != *row) || row.Thread != tl.Thread || string(row.State) != w.wait.SegmentState ||
				row.StartLine != w.wait.StartLine || row.StartLine >= row.EndLine || row.StartTs != w.wait.StartTs ||
				(w.wait.ActualStartTs != nil && row.ActualStartTs != *w.wait.ActualStartTs) || row.EndTs != w.at || row.ActualEndTs != w.at {
				w.conflict = true
			} else {
				w.sleep = row
			}
		}
		if w := wakes[row.StartLine]; w != nil && !w.conflict {
			if (w.ready != nil && *w.ready != *row) || row.Thread != tl.Thread || row.State != tracequery.StateRunnable ||
				row.WakeupLine != row.StartLine || row.StartTs != w.at || row.ActualStartTs != w.at ||
				row.ActualEndTs != row.EndTs || !(w.at < row.EndTs && row.EndTs < tl.Window.EndTs) ||
				row.EndLine <= row.StartLine || row.EndLine > src.LocalLineCount {
				w.conflict = true
			} else {
				w.ready = row
			}
		}
	}
	type switchIn struct {
		run      *tracequery.Interval
		conflict bool
	}
	runs := map[int]*switchIn{}
	for _, w := range wakes {
		if !w.conflict && w.ready != nil && w.sleep != nil {
			runs[w.ready.EndLine] = &switchIn{}
		}
	}
	if len(runs) == 0 {
		return
	}
	for i := range tl.Intervals {
		row := &tl.Intervals[i]
		if s := runs[row.StartLine]; s != nil {
			if (s.run != nil && *s.run != *row) || row.Thread != tl.Thread || row.State != tracequery.StateRunning ||
				row.ActualStartTs != row.StartTs || !row.CPUKnown || row.CPU < 0 {
				s.conflict = true
			} else {
				s.run = row
			}
		}
	}
	for i := range records {
		r := &records[i]
		w := wakes[r.Span.LineStart]
		if r.Predicate != "wakeup_chain_edge" || w == nil || w.conflict || w.sleep == nil || w.ready == nil {
			continue
		}
		s := runs[w.ready.EndLine]
		if s == nil || s.conflict || s.run == nil || s.run.StartTs != w.ready.EndTs {
			continue
		}
		e, ok := types.DecodeRuntimeWakeupEvent(*r)
		ref := r.SourceRef
		if !ok || ref.Path != src.SourcePath || ref.TimeDomain != src.TimeDomain || ref.QueryWindowStartTs != tl.Window.StartTs ||
			ref.QueryWindowEndTs != tl.Window.EndTs || e.Timestamp != w.at || e.Waker != types.RuntimeWakeupThread(w.waker) || e.Wakee != types.RuntimeWakeupThread(w.wakee) {
			continue
		}
		prefix := types.TraceNoteKeyWakeupMeasuredWait + "="
		for j, note := range r.RichNotes {
			wire, ok := strings.CutPrefix(note, prefix)
			if !ok {
				continue
			}
			var p types.TraceWakeupMeasuredWaitPublication
			if json.Unmarshal([]byte(wire), &p) != nil || !sameDispatchWait(w.wait, p.Wait) {
				continue
			}
			d := types.TraceWakeupFirstDispatch{Timestamp: s.run.StartTs, Line: s.run.StartLine, CPU: s.run.CPU}
			d.Binding = d.Receipt(ref, e, p.Wait)
			if d.Binding == "" {
				continue
			}
			p.FirstDispatch, _ = json.Marshal(d) // Receipt rejects non-finite operands.
			if b, err := json.Marshal(p); err == nil {
				r.RichNotes[j] = prefix + string(b)
				types.MarkNativeWakeupDispatchMint(r, r.RichNotes[j])
			}
		}
	}
}

func sameDispatchWait(a, b types.TraceWakeupMeasuredWait) bool {
	aa, bb := a.ActualStartTs, b.ActualStartTs
	a.ActualStartTs, b.ActualStartTs = nil, nil
	return a == b && (aa == nil && bb == nil || aa != nil && bb != nil && *aa == *bb)
}
