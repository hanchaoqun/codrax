package tracequery

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

var (
	artCollectionMarker = regexp.MustCompile(`(?i)^(?:(?:Alloc|Background|Explicit|NativeAlloc|CollectorTransition)\s+)?(?:young\s+)?(?:concurrent copying|concurrent mark sweep|mark sweep|semi-space|mark compact)\s+GC$`)
	arkCollectionMarker = regexp.MustCompile(`^(?:PartialGC::(?:RunPhases[01](?:;.*)?|Initialize|Mark|Sweep|Evacuate|Finish)|FullGC::(?:RunPhases(?:;.*)?|Initialize|Mark|Sweep|Finish)|GC::(?:MarkOldToNew|MarkRoots|ProcessOldToNew|ProcessNativeDelete|MarkJitCodeMap))$`)
)

func isMeasuredGCCollection(marker TraceSpanSummary) bool {
	name := publicHiTraceMarkerName(marker)
	return artCollectionMarker.MatchString(name) || strings.HasPrefix(strings.TrimSpace(marker.Name), "H:") && arkCollectionMarker.MatchString(name)
}

func bufferProducerMarker(name string) bool {
	return strings.HasPrefix(name, "RequestBuffer name:") || harmonyStageNamed(name, "ProducerSurfaceDelegator::QueueBuffer",
		"ProducerSurfaceDelegator::DequeueBuffer", "ProducerDelegator::QueueBuffer", "ProducerDelegator::DequeueBuffer",
		"queueBuffer", "dequeueBuffer", "eglSwapBuffers", "eglSwapBuffersWithDamageKHR",
		"NativeWindowRequestBuffer", "NativeWindowFlushBuffer")
}

func measureDependencyMechanisms(idx *Index, q Query, chain ChainResult, stats WindowStats, cache *chainQueryCache) []RootCauseRankItem {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return nil
	}
	target := chain.Target
	closed := completePhysicalThreadMarkers(idx, target.PID, stats.traceSpanFullInventory, nil)
	var queue, fence, gc []TraceSpanSummary
	rsObserved := false
	for _, marker := range closed {
		name := publicHiTraceMarkerName(marker)
		switch {
		case bufferProducerMarker(name):
			queue = append(queue, marker)
		case strings.HasPrefix(marker.Name, "H:") && harmonyStageNamed(name, "AcquireBuffer", "WaitFence", "WaitForFence"):
			fence = append(fence, marker)
		}
		rsObserved = rsObserved || strings.HasPrefix(marker.Name, "H:RSMainThread::")
		if isMeasuredGCCollection(marker) {
			gc = append(gc, marker)
		}
	}

	minimum := max(1, (jointTimeNS(q.TimeEnd)-jointTimeNS(q.TimeStart)+19)/20)
	var result []RootCauseRankItem
	for _, candidate := range []struct {
		token string
		calls []TraceSpanSummary
	}{
		{types.TraceBufferQueueWait, queue},
		{types.TraceHarmonyBufferWait, fence},
	} {
		if len(candidate.calls) == 0 || candidate.token == types.TraceHarmonyBufferWait && !rsObserved {
			continue
		}
		groups := map[ThreadState][]TraceSpanSummary{
			StateSSleep: candidate.calls, StateDSleep: candidate.calls, StateIOWait: candidate.calls,
		}
		if item, ok := measureMarkerStateGroups(q, target, groups, nil, cache, candidate.token, "", minimum); ok {
			if candidate.token == types.TraceBufferQueueWait {
				linked := stats.BufferWait
				if linked == nil && q.PID != target.PID {
					scope := q
					scope.PID = target.PID
					linked = collectBufferWaits(idx, scope, stats.traceSpanFullInventory)
				}
				if linked != nil && len(linked.Links) > 0 {
					item.Summary += fmt.Sprintf(" Observed %d matching same-queue release/wakeup link(s); those endpoints do not prove queue exhaustion or GPU delay.", len(linked.Links))
				}
			}
			result = append(result, item)
		}
	}
	if len(gc) > 0 {
		if item, ok := measureMarkerRunning(q, target, gc, markerChildIntervals(closed, gc), cache, types.TraceGCExecution, ""); ok {
			result = append(result, item)
		}
	}
	return append(result, measureGCDependencyWork(idx, q, chain, closed, stats.traceSpanFullInventory, cache)...)
}

func measureGCDependencyWork(idx *Index, q Query, chain ChainResult, targetMarkers, inventory []TraceSpanSummary, cache *chainQueryCache) []RootCauseRankItem {
	if !chain.directDependencyWindowsBuilt || len(chain.directDependencyWindows) == 0 || chain.Target.TGID <= 0 {
		return nil
	}
	waitMarkers := runtimeMemoryMarkerGroups(targetMarkers)
	if len(waitMarkers.gcWait) == 0 && len(waitMarkers.harmonyGCWait) == 0 {
		return nil
	}
	targetTimeline := cache.timeline(q, chain.Target)
	sleepMarkers := append(slices.Clone(waitMarkers.gcWait), waitMarkers.harmonyGCWait...)
	var qualifiedWaits []foldInterval
	for _, state := range targetTimeline.Intervals {
		var markers []TraceSpanSummary
		switch state.State {
		case StateSSleep:
			markers = sleepMarkers
		case StateDSleep, StateIOWait:
			markers = waitMarkers.harmonyGCWait
		}
		for _, marker := range markers {
			if start, end := max(marker.StartTs, state.StartTs), min(marker.EndTs, state.EndTs); start < end {
				qualifiedWaits = append(qualifiedWaits, foldInterval{start: start, end: end})
			}
		}
	}
	waitUnion := foldIntervalUnion(qualifiedWaits)
	if len(waitUnion) == 0 {
		return nil
	}

	// Reuse the accepted wakeup owner's state windows. Merely concurrent
	// collection, or collection between two GC waits, supplies no attribution.
	workers := make(map[int]bool)
	for _, marker := range inventory {
		tid := marker.Thread.PID
		if marker.Thread.TGID == chain.Target.TGID && len(chain.directDependencyWindows[tid]) > 0 &&
			marker.Kind == "sync" && isMeasuredGCCollection(marker) {
			workers[tid] = true
		}
	}
	tids := make([]int, 0, len(workers))
	for tid := range workers {
		tids = append(tids, tid)
	}
	slices.Sort(tids)
	var result []RootCauseRankItem
	for _, tid := range tids {
		closed := completePhysicalThreadMarkers(idx, tid, inventory, nil)
		if len(closed) == 0 {
			continue
		}
		// Re-select from the validated roster before dereferencing source rows.
		var collections []TraceSpanSummary
		for _, marker := range closed {
			if marker.Thread.TGID == chain.Target.TGID && isMeasuredGCCollection(marker) {
				collections = append(collections, marker)
			}
		}
		var clipped []TraceSpanSummary
		windows := chain.directDependencyWindows[tid]
		for _, marker := range collections {
			for _, window := range windows {
				for _, wait := range waitUnion {
					start := max(marker.StartTs, window.startTs, wait.start)
					end := min(marker.EndTs, window.endTs, wait.end)
					if start < end {
						part := marker
						part.StartTs, part.EndTs = start, end
						clipped = append(clipped, part)
					}
				}
			}
		}
		if len(clipped) == 0 {
			continue
		}
		item, ok := measureMarkerRunning(q, clipped[0].Thread, clipped, markerChildIntervals(closed, collections), cache, types.TraceGCExecution, "")
		if !ok {
			continue
		}
		item.Causality, item.OnChainBasis = "on_wakeup_chain", RootCauseOnChainBasisHostWakeupEdge
		item.HostWakeupEdgeAnchorVia = "direct"
		for _, window := range windows {
			for _, part := range item.semanticMemberIntervals {
				if part.start < window.endTs && window.startTs < part.end {
					item.HostWakeupEdgeAnchorTs = max(item.HostWakeupEdgeAnchorTs, window.wakeupTs)
				}
			}
		}
		item.Summary = fmt.Sprintf("%s measured %.3f ms exclusive GC Running inside an observed GC-completion wait it ended for %s; worker CPU time explains part of the wait and must not be added to it. Whether this GC call triggered the wakeup requires separate evidence.",
			threadLabel(clipped[0].Thread), item.EffectiveImpactMs, threadLabel(chain.Target))
		result = append(result, item)
	}
	return result
}

func gcCollectionMarkers(closed []TraceSpanSummary) []TraceSpanSummary {
	var markers []TraceSpanSummary
	for _, marker := range closed {
		if isMeasuredGCCollection(marker) {
			markers = append(markers, marker)
		}
	}
	return markers
}

func withoutGCCollectionSpans(stats WindowStats, measured []TraceSpanSummary) WindowStats {
	if len(measured) == 0 {
		return stats
	}
	members := make(map[semanticSpanMemberIdentity]bool, len(measured))
	for _, marker := range measured {
		members[semanticSpanMemberIdentityOf(marker)] = true
	}
	remove := func(marker TraceSpanSummary) bool { return members[semanticSpanMemberIdentityOf(marker)] }
	stats.TraceSpans = slices.DeleteFunc(slices.Clone(stats.TraceSpans), remove)
	stats.traceSpanFullInventory = slices.DeleteFunc(slices.Clone(stats.traceSpanFullInventory), remove)
	return stats
}
