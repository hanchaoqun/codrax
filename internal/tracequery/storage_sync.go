package tracequery

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Match the operation itself, optionally namespace- or class-qualified.
// Merely mentioning fsync in the body of another marker is insufficient.
var storageSyncOperation = regexp.MustCompile(`^(?:[A-Za-z_$][\w$]*(?:::|[.#]))*(fsync|fdatasync|FileChannel[.#]force)(?:$|[ \t(\[|])`)

// measureStorageSync counts only scheduler waits of the issuer inside a
// complete synchronous call. Endpoint residence and marker wall time remain
// separate measurements, even when the caller and file are both known.
func measureStorageSync(idx *Index, q Query, target ThreadRef, stats WindowStats, cache *chainQueryCache) (RootCauseRankItem, bool) {
	if idx == nil || target.PID <= 0 || q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart ||
		len(idx.TraceArtifacts) != 1 || idx.RelationScoped {
		return RootCauseRankItem{}, false
	}
	source := idx.TraceArtifacts[0]
	if !source.CausalCompatible || source.VirtualLineBase != 0 {
		return RootCauseRankItem{}, false
	}
	type syncCall struct {
		foldInterval
		operation          string
		lineStart, lineEnd int
	}
	var calls []syncCall
	for _, span := range completePhysicalThreadMarkers(idx, target.PID, stats.traceSpanFullInventory, nil) {
		if operation := storageSyncOperation.FindStringSubmatch(semanticVocabOperationHead(span.Name)); operation != nil {
			calls = append(calls, syncCall{foldInterval{start: span.StartTs, end: span.EndTs}, operation[1], span.StartLine, span.EndLine})
		}
	}
	if stats.IOInFlight != nil {
		for _, group := range stats.IOInFlight.Groups {
			if group.SourcePath != source.SourcePath || (group.EndpointFamily != "f2fs_sync_file" && group.EndpointFamily != "ext4_sync_file") {
				continue
			}
			// Use only individual pairs accepted by the physical endpoint matcher.
			// Group bounds, latency totals and nearby block I/O cannot prove a call.
			for _, member := range group.Members {
				if member.IssueThread.PID == target.PID && member.CompleteThread.PID == target.PID {
					calls = append(calls, syncCall{foldInterval{start: member.ActualStartTs, end: member.ActualEndTs},
						group.EndpointFamily, member.IssueLine, member.CompleteLine})
				}
			}
		}
	}
	if len(calls) == 0 {
		return RootCauseRankItem{}, false
	}
	timeline := cache.timeline(q, target)
	if timeline.IntegrityFailure != "" || timeline.MeasurementDomain == nil {
		return RootCauseRankItem{}, false
	}
	var waits []Interval
	for _, interval := range timeline.Intervals {
		switch interval.State {
		case StateSSleep, StateDSleep, StateIOWait:
			waits = append(waits, interval)
		}
	}
	hitsByState := map[ThreadState][]foldInterval{}
	operations := map[string]bool{}
	var supportingCalls []TraceSpanSummary
	var lineStart, lineEnd int
	for _, call := range calls {
		contributes := false
		for _, wait := range waits {
			lo, hi := max(call.start, wait.StartTs, q.TimeStart), min(call.end, wait.EndTs, q.TimeEnd)
			if hi <= lo {
				continue
			}
			hitsByState[wait.State] = append(hitsByState[wait.State], foldInterval{start: lo, end: hi})
			contributes = true
		}
		if contributes {
			if len(supportingCalls) == 0 || call.lineStart < lineStart {
				lineStart = call.lineStart
			}
			lineEnd = max(lineEnd, call.lineEnd)
			operations[call.operation] = true
			supportingCalls = append(supportingCalls, TraceSpanSummary{StartLine: call.lineStart, EndLine: call.lineEnd})
		}
	}
	var waitSegments []foldInterval
	var totalNS int64
	msByState := map[ThreadState]float64{}
	for state, hits := range hitsByState {
		merged, _ := foldIntervalUnionWithDisjoint(hits)
		var stateNS int64
		for _, hit := range merged {
			stateNS += jointTimeNS(hit.end) - jointTimeNS(hit.start)
		}
		msByState[state] = float64(stateNS) / 1e6
		totalNS += stateNS
		waitSegments = append(waitSegments, merged...)
	}
	// Match the Workbench supplementary-work minimum of 1 ms. Each bucket
	// is a union and the underlying scheduler state's buckets are disjoint.
	if totalNS < 1_000_000 {
		return RootCauseRankItem{}, false
	}
	label := strings.Join(slices.Sorted(maps.Keys(operations)), ", ")
	ms := float64(totalNS) / 1e6
	sleep, d, io := msByState[StateSSleep], msByState[StateDSleep], msByState[StateIOWait]
	item := rootCauseItem(types.TraceStorageSync, target, ms, 1, lineStart, lineEnd, "window_stats.storage_sync",
		fmt.Sprintf("%s spent %.3f ms in measured scheduler waits inside complete storage sync calls (%s): Sleep %.3f ms, D-state %.3f ms, I/O wait %.3f ms. File or device identity, successful persistence and frame delay require separate evidence.",
			threadLabel(target), ms, label, sleep, d, io))
	item.PhysicalSourcePath = source.SourcePath
	item.SpanName, item.SpanKind = label, "sync"
	item.EffectiveImpactMs, item.SleepMs, item.DStateMs, item.IOWaitMs = ms, sleep, d, io
	item.ChainRelevance = "on_chain"
	item.Causality, item.OnChainBasis = RootCauseCausalitySelfWallClock, RootCauseOnChainBasisSelfWallClockInterval
	item.semanticMemberIntervals, _ = foldIntervalUnionWithDisjoint(waitSegments)
	item.StartTs, item.EndTs = item.semanticMemberIntervals[0].start, item.semanticMemberIntervals[len(item.semanticMemberIntervals)-1].end
	item.MemberLineRanges = (SemanticSpanFamily{Members: supportingCalls}).MemberLineRangeEntries()
	return item, true
}
