package tracequery

import (
	"regexp"

	"github.com/hanchaoqun/codrax/internal/types"
)

var (
	runtimePauseMarker        = regexp.MustCompile("(?:WaitForGcToComplete|WaitForGC|SuspendAll|StopTheWorld|SafepointSynchronize::begin)\\b")
	gcCompletionMarker        = regexp.MustCompile("(?i)^(?:GC:\\s*Wait For Completion(?:\\s+\\w+)*|(?:art::gc::Heap::)?WaitForGcToComplete(?:Locked)?|WaitForGC)(?:$|[ (])")
	memoryPageFaultMarker     = regexp.MustCompile("(?:handle_mm_fault|do_swap_page|major_page_fault)\\b")
	memoryDirectReclaimMarker = regexp.MustCompile("(?:try_to_free_pages|do_try_to_free_pages|direct[ _]reclaim)\\b")
)

type runtimeMemoryMarkers struct {
	pause, gcWait, harmonyGCWait, pageFault, directReclaim []TraceSpanSummary
	children                                               map[int][]foldInterval
}

func runtimeMemoryMarkerGroups(closed []TraceSpanSummary) runtimeMemoryMarkers {
	var groups runtimeMemoryMarkers
	var memory []TraceSpanSummary
	for _, marker := range closed {
		name := publicHiTraceMarkerName(marker)
		if runtimePauseMarker.MatchString(name) {
			groups.pause = append(groups.pause, marker)
		}
		if gcCompletionMarker.MatchString(name) {
			groups.gcWait = append(groups.gcWait, marker)
		}
		if name == "SuspendTime::WaitGCFinished" {
			groups.harmonyGCWait = append(groups.harmonyGCWait, marker)
		}
		fault := memoryPageFaultMarker.MatchString(name)
		reclaim := memoryDirectReclaimMarker.MatchString(name)
		if fault {
			groups.pageFault = append(groups.pageFault, marker)
		}
		if reclaim {
			groups.directReclaim = append(groups.directReclaim, marker)
		}
		if fault || reclaim {
			memory = append(memory, marker)
		}
	}
	if len(memory) > 0 {
		groups.children = markerChildIntervals(closed, memory)
	}
	return groups
}

func measureRuntimeMemoryMechanisms(idx *Index, q Query, target ThreadRef, spans []TraceSpanSummary, cache *chainQueryCache) []RootCauseRankItem {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return nil
	}
	groups := runtimeMemoryMarkerGroups(completePhysicalThreadMarkers(idx, target.PID, spans, nil))
	minimum := max(1, (jointTimeNS(q.TimeEnd)-jointTimeNS(q.TimeStart)+19)/20)
	var items []RootCauseRankItem
	if len(groups.pause) > 0 {
		pause := map[ThreadState][]TraceSpanSummary{StateSSleep: groups.pause, StateDSleep: groups.pause, StateIOWait: groups.pause}
		if item, ok := measureMarkerStateGroups(q, target, pause, nil, cache, types.TraceRuntimePause, "", minimum); ok {
			items = append(items, item)
		}
	}
	if len(groups.gcWait)+len(groups.harmonyGCWait) > 0 {
		// The ART verdict uses observed Sleep. Workbench's Ark frame tags
		// accept Sleep, D-state and I/O wait inside WaitGCFinished.
		gcWait := map[ThreadState][]TraceSpanSummary{
			StateSSleep: append(groups.gcWait, groups.harmonyGCWait...),
			StateDSleep: groups.harmonyGCWait,
			StateIOWait: groups.harmonyGCWait,
		}
		if item, ok := measureMarkerStateGroups(q, target, gcWait, nil, cache, types.TraceGCCompletionWait, "", minimum); ok {
			items = append(items, item)
		}
	}
	for _, family := range []struct {
		mechanism string
		markers   []TraceSpanSummary
	}{
		{types.TraceMemoryPageFaultDuration, groups.pageFault},
		{types.TraceMemoryDirectReclaim, groups.directReclaim},
	} {
		if item, ok := measureMarkerRunning(q, target, family.markers, groups.children, cache, family.mechanism, ""); ok {
			items = append(items, item)
		}
	}
	return items
}
