package tracequery

import (
	"fmt"
	"path/filepath"

	"github.com/hanchaoqun/codrax/internal/types"
)

const artAppImageUpdatingMarker = "AppImage:Updating"

func artAppImageUpdateMarkers(idx *Index, tid int, spans []TraceSpanSummary) []TraceSpanSummary {
	return completePhysicalThreadMarkers(idx, tid, spans, func(name string) bool {
		return name == artAppImageUpdatingMarker
	})
}

func completePhysicalThreadMarkers(idx *Index, tid int, spans []TraceSpanSummary, match func(string) bool) []TraceSpanSummary {
	if idx == nil || tid <= 0 || len(idx.TraceArtifacts) != 1 || idx.RelationScoped {
		return nil
	}
	source := idx.TraceArtifacts[0]
	if !source.CausalCompatible || source.VirtualLineBase != 0 || filepath.Clean(source.SourcePath) != filepath.Clean(idx.Path) {
		return nil
	}
	var markers []TraceSpanSummary
	for _, span := range spans {
		if span.Thread.PID == tid && span.Kind == "sync" && span.EndLine > span.StartLine &&
			span.SourcePath == source.SourcePath && (match == nil || match(semanticVocabOperationHead(span.Name))) {
			markers = append(markers, span)
		}
	}
	return markers
}

// The ART marker labels a phase, while sched_switch establishes the part
// spent on CPU. The generic semantic ranker prices elapsed marker time.
func measureARTAppImageUpdate(idx *Index, q Query, target ThreadRef, spans []TraceSpanSummary, cache *chainQueryCache) (RootCauseRankItem, bool) {
	return measureMarkerRunning(q, target, artAppImageUpdateMarkers(idx, target.PID, spans), nil, cache, types.TraceARTAppImageUpdateCPU, artAppImageUpdatingMarker)
}

func measureMarkerRunning(q Query, target ThreadRef, markers []TraceSpanSummary, children map[int][]foldInterval, cache *chainQueryCache, mechanism, phase string) (RootCauseRankItem, bool) {
	return measureMarkerState(q, target, markers, children, cache, mechanism, phase, StateRunning)
}

func measureMarkerState(q Query, target ThreadRef, markers []TraceSpanSummary, children map[int][]foldInterval, cache *chainQueryCache, mechanism, phase string, state ThreadState) (RootCauseRankItem, bool) {
	return measureMarkerStateWithMinimum(q, target, markers, children, cache, mechanism, phase, state, markerStateMinimumNS(q))
}

func markerStateMinimumNS(q Query) int64 {
	return max(1, (jointTimeNS(q.TimeEnd)-jointTimeNS(q.TimeStart)+19)/20)
}

func measureMarkerStateWithMinimum(q Query, target ThreadRef, markers []TraceSpanSummary, children map[int][]foldInterval, cache *chainQueryCache, mechanism, phase string, state ThreadState, minimumNS int64) (RootCauseRankItem, bool) {
	if len(markers) == 0 {
		return RootCauseRankItem{}, false
	}
	return measureMarkerStateGroups(q, target, map[ThreadState][]TraceSpanSummary{state: markers}, children, cache, mechanism, phase, minimumNS)
}

func measureMarkerStateGroups(q Query, target ThreadRef, groups map[ThreadState][]TraceSpanSummary, children map[int][]foldInterval, cache *chainQueryCache, mechanism, phase string, minimumNS int64) (RootCauseRankItem, bool) {
	item, members := measureMarkerStateEvidence(q, target, groups, children, cache, mechanism, phase, minimumNS)
	return item, len(members) > 0
}

// Only members actually priced in a successful measurement can supersede
// an elapsed-time fact. Neither a matching marker nor its preview is proof.
func measureMarkerStateEvidence(q Query, target ThreadRef, groups map[ThreadState][]TraceSpanSummary, children map[int][]foldInterval, cache *chainQueryCache, mechanism, phase string, minimumNS int64) (RootCauseRankItem, []TraceSpanSummary) {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return RootCauseRankItem{}, nil
	}
	timeline := cache.timeline(q, target)
	if timeline.IntegrityFailure != "" || timeline.MeasurementDomain == nil {
		return RootCauseRankItem{}, nil
	}
	var hits []foldInterval
	var members []TraceSpanSummary
	var lineStart, lineEnd int
	seen := make(map[int]bool)
	msByState := make(map[ThreadState]float64)
	var measuredNS int64
	for _, state := range []ThreadState{StateRunning, StateSSleep, StateDSleep, StateIOWait} {
		if len(groups[state]) == 0 {
			continue
		}
		var stateIntervals []foldInterval
		for _, interval := range timeline.Intervals {
			if interval.State == state {
				stateIntervals = append(stateIntervals, foldInterval{start: interval.StartTs, end: interval.EndTs})
			}
		}
		var stateHits []foldInterval
		for _, marker := range groups[state] {
			var measured []foldInterval
			for _, interval := range stateIntervals {
				start := max(marker.StartTs, interval.start, q.TimeStart)
				end := min(marker.EndTs, interval.end, q.TimeEnd)
				if start < end {
					measured = append(measured, foldInterval{start: start, end: end})
				}
			}
			if childSpans := children[marker.StartLine]; len(childSpans) > 0 {
				measured = foldIntervalSubtract(measured, childSpans)
			}
			if len(measured) == 0 {
				continue
			}
			stateHits = append(stateHits, measured...)
			if !seen[marker.StartLine] {
				seen[marker.StartLine] = true
				if len(members) == 0 || marker.StartLine < lineStart {
					lineStart = marker.StartLine
				}
				members = append(members, marker)
				lineEnd = max(lineEnd, marker.EndLine)
			}
		}
		union := foldIntervalUnion(stateHits)
		var stateNS int64
		for _, interval := range union {
			stateNS += jointTimeNS(interval.end) - jointTimeNS(interval.start)
		}
		measuredNS += stateNS
		msByState[state] = float64(stateNS) / 1e6
		hits = append(hits, union...)
	}
	if len(members) == 0 || measuredNS < minimumNS {
		return RootCauseRankItem{}, nil
	}
	merged := foldIntervalUnion(hits)
	if phase == "" {
		phase = semanticVocabOperationHead(members[0].Name)
	}
	ms := float64(measuredNS) / 1e6
	label := types.TraceSemanticWorkLabel(mechanism, false)
	caliber := "measured Running CPU"
	if types.TraceMeasuredMarkerExclusiveRunningMechanism(mechanism) {
		caliber = "measured exclusive Running CPU"
	}
	if groups[StateRunning] == nil {
		caliber = "measured scheduler wait"
		if len(groups) == 1 && groups[StateSSleep] != nil {
			caliber = "measured Sleep"
		}
	}
	source := "window_stats.trace_spans." + mechanism
	if mechanism == types.TraceARTAppImageUpdateCPU {
		source = "window_stats.trace_spans.app_image"
	}
	item := rootCauseItem(mechanism, target, ms, 1, lineStart, lineEnd, source,
		fmt.Sprintf("%s (%s): the analyzed thread %s used %.3f ms of %s inside %d complete marker span(s). Frame deadline dependency requires separate evidence.",
			label, phase, threadLabel(target), ms, caliber, len(members)))
	item.PhysicalSourcePath = members[0].SourcePath
	item.StartTs, item.EndTs = merged[0].start, merged[len(merged)-1].end
	item.EffectiveImpactMs = ms
	if len(groups) == 1 {
		for state := range groups {
			item.DominantState = string(state)
		}
	}
	item.SpanName, item.SpanKind = phase, "sync"
	item.ChainRelevance = "on_chain"
	if groups[StateRunning] != nil {
		item.RunningMs, item.OwnWorkOnCPUMs = ms, ms
		item.SemanticClass = mechanism
		item.Causality, item.OnChainBasis = RootCauseCausalitySelfDeterministic, RootCauseOnChainBasisSelfDeterministicSpan
	} else {
		item.SleepMs, item.DStateMs, item.IOWaitMs = msByState[StateSSleep], msByState[StateDSleep], msByState[StateIOWait]
		item.Causality, item.OnChainBasis = RootCauseCausalitySelfWallClock, RootCauseOnChainBasisSelfWallClockInterval
	}
	item.semanticMemberIntervals = merged
	item.MemberLineRanges = (SemanticSpanFamily{Members: members}).MemberLineRangeEntries()
	return item, members
}
