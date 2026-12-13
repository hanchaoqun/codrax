package tracequery

import (
	"sort"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func measureRenderMechanisms(idx *Index, q Query, target ThreadRef, spans []TraceSpanSummary, cache *chainQueryCache) []RootCauseRankItem {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return nil
	}
	markers := completePhysicalThreadMarkers(idx, target.PID, spans, nil)
	stages := harmonyRenderMarkers(markers)
	children := harmonyRenderChildIntervals(markers, stages)
	var items []RootCauseRankItem
	for _, stage := range []string{types.TraceOHUILayout, types.TraceOHUIRenderTask, types.TraceOHRSCommand, types.TraceOHHardwareCommit} {
		if item, ok := measureMarkerRunning(q, target, stages[stage], children, cache, stage, ""); ok {
			items = append(items, item)
		}
	}

	if fine, children, blockingChildren := harmonyFineRenderMarkers(idx, q, target, markers, cache.timeline(q, target)); len(fine) > 0 {
		for _, stage := range harmonyFineRenderStages {
			excluded := children
			if stage == types.TraceOHDirtyLayout || stage == types.TraceOHActiveAnimation {
				excluded = nil
			}
			if item, ok := measureMarkerRunning(q, target, fine[stage], excluded, cache, stage, ""); ok {
				items = append(items, item)
			}
		}
		minimumNS := max(1, (jointTimeNS(q.TimeEnd)-jointTimeNS(q.TimeStart)+19)/20)
		if marks := fine[types.TraceOHFFRTWait]; len(marks) > 0 {
			states := map[ThreadState][]TraceSpanSummary{StateSSleep: marks, StateDSleep: marks, StateIOWait: marks}
			if item, ok := measureMarkerStateGroups(q, target, states, nil, cache, types.TraceOHFFRTWait, "", minimumNS); ok {
				items = append(items, item)
			}
		}
		for _, rule := range harmonyRenderWaits {
			if marks := fine[rule.stage]; len(marks) > 0 {
				waitStates := map[ThreadState][]TraceSpanSummary{StateSSleep: marks, StateDSleep: marks, StateIOWait: marks}
				if item, ok := measureMarkerStateGroups(q, target, waitStates, blockingChildren, cache, rule.wait, "", minimumNS); ok {
					items = append(items, item)
				}
			}
		}
	}

	linkedWaits, linkedStateSync := linkedAOSPRenderMarkers(idx, q, target, markers, true)
	if item, ok := measureMarkerState(q, target, linkedWaits, nil, cache, types.TraceAOSPRenderWait, "postAndWait", StateSSleep); ok {
		items = append(items, item)
	}
	if item, ok := measureMarkerRunning(q, target, linkedStateSync, nil, cache, types.TraceAOSPRenderState, "syncFrameState"); ok {
		items = append(items, item)
	}
	return items
}

func linkedAOSPRenderMarkers(idx *Index, q Query, target ThreadRef, markers []TraceSpanSummary, includeWaits bool) ([]TraceSpanSummary, []TraceSpanSummary) {
	var waits, stateSync []TraceSpanSummary
	for _, marker := range markers {
		switch {
		case includeWaits && renderOperationNamed(marker.Name, "postAndWait"):
			waits = append(waits, marker)
		case renderOperationNamed(marker.Name, "syncFrameState"):
			stateSync = append(stateSync, marker)
		}
	}
	if target.TGID <= 0 || len(waits)+len(stateSync) == 0 {
		return nil, nil
	}

	// Reuse the same physical process, completed doFrame/DrawFrames and
	// VSync identity used by the joint frame view. Being on another thread
	// at the same time cannot establish this association.
	scope := Query{PID: target.TGID, TargetScope: TargetScopeProcess, TimeStart: q.TimeStart, TimeEnd: q.TimeEnd,
		TimeStartSet: true, TimeEndSet: true, runCancel: q.runCancel}
	anchors, _ := FindSpanWindows(idx, scope, len(idx.Events))
	if q.runCancel.fired() {
		return nil, nil
	}
	type anchorsByFrame struct {
		main, render []TraceSpanSummary
	}
	byFrame := make(map[uint64]*anchorsByFrame)
	for _, anchor := range anchors {
		if anchor.Kind != "sync" || anchor.EndLine <= anchor.StartLine || anchor.SourcePath != idx.TraceArtifacts[0].SourcePath ||
			anchor.Thread.TGID != target.TGID || anchor.EndTs <= q.TimeStart || anchor.StartTs >= q.TimeEnd {
			continue
		}
		idText, isMain := strings.CutPrefix(anchor.Name, "Choreographer#doFrame ")
		if !isMain {
			match := frameCatalogDrawID.FindStringSubmatch(anchor.Name)
			if len(match) != 2 {
				continue
			}
			idText = match[1]
		}
		if !isAllDigits(idText) {
			continue
		}
		id, err := strconv.ParseUint(idText, 10, 64)
		if err != nil {
			continue
		}
		pair := byFrame[id]
		if pair == nil {
			pair = &anchorsByFrame{}
			byFrame[id] = pair
		}
		if isMain {
			pair.main = append(pair.main, anchor)
		} else {
			pair.render = append(pair.render, anchor)
		}
	}
	var linkedWaits, linkedStateSync []TraceSpanSummary
	for _, pair := range byFrame {
		if len(pair.main) != 1 || len(pair.render) != 1 {
			continue
		}
		main, render := pair.main[0], pair.render[0]
		if main.Thread.PID == render.Thread.PID || main.StartTs >= render.EndTs || render.StartTs >= main.EndTs ||
			threadIncarnationConflictForQuery(idx, scope, main.Thread.PID) != nil ||
			threadIncarnationConflictForQuery(idx, scope, render.Thread.PID) != nil {
			continue
		}
		for _, marker := range waits {
			if renderMarkerWithin(marker, main) {
				linkedWaits = append(linkedWaits, marker)
			}
		}
		for _, marker := range stateSync {
			if renderMarkerWithin(marker, render) {
				linkedStateSync = append(linkedStateSync, marker)
			}
		}
	}
	sort.Slice(linkedWaits, func(i, j int) bool { return linkedWaits[i].StartLine < linkedWaits[j].StartLine })
	sort.Slice(linkedStateSync, func(i, j int) bool { return linkedStateSync[i].StartLine < linkedStateSync[j].StartLine })
	return linkedWaits, linkedStateSync
}

func harmonyRenderChildIntervals(markers []TraceSpanSummary, stages map[string][]TraceSpanSummary) map[int][]foldInterval {
	var selected []TraceSpanSummary
	for _, token := range []string{types.TraceOHUILayout, types.TraceOHUIRenderTask, types.TraceOHRSCommand} {
		selected = append(selected, stages[token]...)
	}
	if len(selected) == 0 {
		return nil
	}
	return markerChildIntervals(markers, selected)
}

func harmonyRenderMarkers(markers []TraceSpanSummary) map[string][]TraceSpanSummary {
	var uiContexts []TraceSpanSummary
	stages := make(map[string][]TraceSpanSummary)
	for _, marker := range markers {
		name := publicHiTraceMarkerName(marker)
		switch {
		case harmonyStageNamed(name, "UITaskScheduler::FlushTask", "UIVsyncTask"):
			uiContexts = append(uiContexts, marker)
		case harmonyStageNamed(name, "FlushLayoutTask", "CreateTaskMeasure", "CreateTaskLayout", "Measure", "Layout"):
			stages[types.TraceOHUILayout] = append(stages[types.TraceOHUILayout], marker)
		case harmonyStageNamed(name, "FlushRenderTask", "FrameNode::RenderTask") ||
			strings.HasPrefix(name, "FrameNode[") && strings.HasSuffix(name, "::RenderTask"):
			stages[types.TraceOHUIRenderTask] = append(stages[types.TraceOHUIRenderTask], marker)
		case harmonyStageNamed(name, "RSMainThread::ProcessCommandUni") || name == "RSMainThread::ProcessCommand":
			stages[types.TraceOHRSCommand] = append(stages[types.TraceOHRSCommand], marker)
		case strings.HasPrefix(name, "CommitLayers rate:"):
			stages[types.TraceOHHardwareCommit] = append(stages[types.TraceOHHardwareCommit], marker)
		}
	}
	for _, stage := range []string{types.TraceOHUILayout, types.TraceOHUIRenderTask} {
		calls := stages[stage]
		accepted := calls[:0]
		for _, call := range calls {
			for _, parent := range uiContexts {
				if renderMarkerWithin(call, parent) {
					accepted = append(accepted, call)
					break
				}
			}
		}
		stages[stage] = accepted
	}
	return stages
}

func renderOperationNamed(name, operation string) bool {
	tail, ok := strings.CutPrefix(name, operation)
	return ok && (tail == "" || strings.ContainsRune(" |([", rune(tail[0])))
}

func renderMarkerWithin(marker, parent TraceSpanSummary) bool {
	return marker.Thread.PID == parent.Thread.PID && marker.StartLine > parent.StartLine && marker.EndLine < parent.EndLine &&
		marker.StartTs >= parent.StartTs && marker.EndTs <= parent.EndTs
}
