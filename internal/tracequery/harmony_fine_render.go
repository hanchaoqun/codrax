package tracequery

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

var harmonyFineRenderStages = []string{
	types.TraceOHUIBuild, types.TraceOHUIAnimation, types.TraceOHRSAnimation,
	types.TraceOHRSOcclusion, types.TraceOHRSPrepare, types.TraceOHRSDraw,
	types.TraceOHUIUpdate,
	types.TraceOHUIInput,
	types.TraceOHUITransaction,
	types.TraceOHRSTransaction,
	types.TraceOHRSSync,
	types.TraceOHRSCache,
	types.TraceOHRSHandoff,
	types.TraceOHRSOutput,
	types.TraceOHRSDirect,
	types.TraceOHRSSkip,
	types.TraceOHCustomBuild,
	types.TraceOHLazyBuild,
	types.TraceOHTextMeasure,
	types.TraceOHDirtyLayout,
	types.TraceOHActiveAnimation,
	types.TraceOHPageLoad,
	types.TraceOHRSMarshal,
}

var harmonyRenderWaits = [...]struct{ stage, wait string }{
	{types.TraceOHRSSync, types.TraceOHRSSyncWait},
	{types.TraceOHRSCache, types.TraceOHRSCacheWait},
	{types.TraceOHRSHandoff, types.TraceOHRSHandoffWait},
	{types.TraceOHRSOutput, types.TraceOHRSOutputWait},
}

// Match Workbench's exact producer boundaries and its non-work wrappers.
var (
	harmonyBinderEnvelope = regexp.MustCompile(`(?i)^binder[ _]+transaction($|[\s_(])`)
	harmonyFrameEnvelope  = regexp.MustCompile(`^(Choreographer[.#]doFrame|doFrame|DrawFrames?|syncAndDrawFrame)($|\s+[0-9]+\s*$|\s*\([^)]*\)\s*$)`)
)

func harmonyFineRenderMarkers(idx *Index, q Query, target ThreadRef, markers []TraceSpanSummary, timeline TimelineResult) (map[string][]TraceSpanSummary, map[int][]foldInterval, map[int][]foldInterval) {
	if len(markers) == 0 || timeline.IntegrityFailure != "" || timeline.MeasurementDomain == nil {
		return nil, nil, nil
	}
	// Workbench admits these conclusions only for a fully observed scheduler window.
	cursor := jointTimeNS(q.TimeStart)
	for _, interval := range timeline.Intervals {
		start, end := jointTimeNS(interval.StartTs), jointTimeNS(interval.EndTs)
		if start != cursor || (interval.State != StateRunning && interval.State != StateRunnable &&
			interval.State != StateSSleep && interval.State != StateDSleep && interval.State != StateIOWait) {
			return nil, nil, nil
		}
		cursor = end
	}
	if cursor != jointTimeNS(q.TimeEnd) {
		return nil, nil, nil
	}

	// The generic rank entry has no Workbench frame_domain. Establish RS from
	// the same physical thread's role or a closed RS producer point there.
	rs := false
	switch strings.ToLower(target.Comm) {
	case "render_service", "unirender", "rsunirender", "rsrenderthread", "rsmainthread":
		rs = true
	}
	var work, uiFrames, renderFrames, commands []TraceSpanSummary
	var dirtyFlushed, activeAnimation bool
	var firstDirty int
	var threadCatalog map[int]ThreadRef
	for _, marker := range markers {
		name := publicHiTraceMarkerName(marker)
		if strings.HasPrefix(strings.TrimSpace(marker.Name), "H:") {
			switch {
			case name == "RenderFrame":
				renderFrames = append(renderFrames, marker)
			case harmonyStageNamed(name, "RSMainThread::ProcessCommandUni", "RSMainThread::ProcessCommand"):
				commands = append(commands, marker)
				rs = true
			case harmonyStageNamed(name, "UIVsyncTask", "UITaskScheduler::FlushTask", "FlushDirtyNodeUpdate"):
				uiFrames = append(uiFrames, marker)
			case harmonyStageNamed(name, "RSMainThread::DoComposition", "RSMainThread::ProcessCommandUni", "RSMainThread::CalcOcclusion",
				"RSUniRender::QuickPrepare", "RSUniRender:QuickPrepareScreenRenderNode", "RSUniRender:QuickPrepareLogicalDisplayRenderNode",
				"RSUniRenderVisitor::QuickPrepareScreenRenderNode", "RSSurfaceRenderNodeDrawable::OnDraw"):
				rs = true
			}
		}
		// Inventory timestamps are clipped to the query when an endpoint lies
		// outside it. Such markers can establish a role but cannot be measured.
		if marker.ActualEndTs > marker.ActualStartTs || marker.StartTs < q.TimeStart ||
			marker.EndTs > q.TimeEnd || marker.StartTs >= marker.EndTs ||
			harmonyBinderEnvelope.MatchString(name) || harmonyFrameEnvelope.MatchString(name) {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(marker.Name), "H:") {
			dirtyFlushed = dirtyFlushed || harmonyStageNamed(name, "FlushDirtyNodeUpdate")
			activeAnimation = activeAnimation || harmonyActiveAnimation.MatchString(name)
			if harmonyStageNamed(name, "CustomNodeUpdate", "AddDirtyLayoutNode", "AddDirtyRenderNode", "AddDirtyCustomNode", "AddDirtyPropertyNode") &&
				(firstDirty == 0 || marker.StartLine < firstDirty) {
				firstDirty = marker.StartLine
			}
		}
		work = append(work, marker)
	}
	stages := make(map[string][]TraceSpanSummary)
	var selected, blockingStages []TraceSpanSummary
	for _, marker := range work {
		if !strings.HasPrefix(strings.TrimSpace(marker.Name), "H:") {
			continue
		}
		name := publicHiTraceMarkerName(marker)
		stage, detail := "", ""
		if rs {
			switch {
			case harmonyStageNamed(name, "RSMainThread::ProcessCommandUni") || name == "RSMainThread::ProcessCommand":
				// Command execution has its own existing producer, but owns
				// its blocking time when nested in another classified stage.
				blockingStages = append(blockingStages, marker)
			case strings.HasPrefix(name, "[pid:"):
				if threadCatalog == nil {
					threadCatalog = buildThreadCatalog(idx, q)
				}
				if harmonyRSSelectedTransaction(name, marker, commands, threadCatalog) {
					stage = types.TraceOHRSTransaction
				} else {
					blockingStages = append(blockingStages, marker)
				}
			case name == "Sync":
				for _, frame := range renderFrames {
					if renderMarkerWithin(marker, frame) {
						stage = types.TraceOHRSSync
						break
					}
				}
			case harmonyStageNamed(name, "Drawing cachedImage by capture", "DrawCacheImageForMultiScreenView", "RSSubThread::DrawableCache", "RsSubThreadCache::SubDraw"):
				stage = types.TraceOHRSCache
			case harmonyStageNamed(name, "PostAndWait") || name == "UnlockMainThread":
				stage = types.TraceOHRSHandoff
			case name == "Repaint" || name == "SwapBuffers" || name == "Commit":
				stage = types.TraceOHRSOutput
			case name == "DoDirectComposition PostProcess":
				stage = types.TraceOHRSDirect
			case harmonyStageNamed(name, "Animate"):
				stage = types.TraceOHRSAnimation
				if activeAnimation {
					detail = types.TraceOHActiveAnimation
				}
			case harmonyStageNamed(name, "RSMainThread::CalcOcclusion"):
				stage = types.TraceOHRSOcclusion
			case harmonyStageNamed(name, "QuickPrepareSurfaceRenderNode", "QuickPrepareCanvasRenderNode", "QuickPrepareScreenRenderNode",
				"RSUniRender::QuickPrepare", "RSUniRender:QuickPrepareScreenRenderNode", "RSUniRender:QuickPrepareLogicalDisplayRenderNode",
				"RSUniRenderVisitor::QuickPrepareScreenRenderNode"):
				stage = types.TraceOHRSPrepare
			case harmonyStageNamed(name, "RSSurfaceRenderNodeDrawable::OnDraw") &&
				(strings.Contains(name, "SkipDraw") || strings.Contains(name, "occlusion skip") ||
					strings.Contains(name, "should not paint") || strings.Contains(name, "surface skipped")):
				stage = types.TraceOHRSSkip
			case harmonyStageNamed(name, "Render vsyncId", "RSSurfaceRenderNodeDrawable::OnDraw"):
				stage = types.TraceOHRSDraw
			}
		} else {
			switch {
			case harmonyStageNamed(name, "PageRouterManager::LoadPage", "JsiDeclarativeEngine::LoadPageSource"):
				stage = types.TraceOHPageLoad
			case harmonyStageNamed(name, "MarshRSTransferData", "SendCommands"):
				stage = types.TraceOHRSMarshal
			case harmonyFFRTWait.MatchString(name):
				stage = types.TraceOHFFRTWait
			case harmonyStageNamed(name, "FlushDirtyNodeUpdate", "CustomNodeUpdate", "FlushDirtyPropertyNodes"):
				stage = types.TraceOHUIUpdate
			case harmonyStageNamed(name, "FlushTouchEvents"):
				stage = types.TraceOHUIInput
			case harmonyStageNamed(name, "FlushMessages"):
				stage = types.TraceOHUITransaction
			case harmonyStageNamed(name, "FlushLayoutTask") && dirtyFlushed && firstDirty > 0 && firstDirty <= marker.StartLine:
				detail = types.TraceOHDirtyLayout
			case harmonyStageNamed(name, "CustomNode:BuildItem"):
				stage, detail = types.TraceOHUIBuild, types.TraceOHCustomBuild
			case harmonyStageNamed(name, "Builder:BuildLazyItem"):
				stage, detail = types.TraceOHUIBuild, types.TraceOHLazyBuild
			case harmonyStageNamed(name, "CustomNode:BuildRecycle"):
				stage = types.TraceOHUIBuild
			case harmonyStageNamed(name, "ListLayoutAlgorithm::MeasureListItem"):
				detail = types.TraceOHLazyBuild
			case harmonyStageNamed(name, "TextLayoutAlgorithm::MeasureContent"):
				detail = types.TraceOHTextMeasure
			case harmonyStageNamed(name, "Build"):
				for _, frame := range uiFrames {
					if renderMarkerWithin(marker, frame) {
						stage = types.TraceOHUIBuild
						break
					}
				}
			case harmonyStageNamed(name, "FlushAnimation", "FlushAnimationClosure"):
				stage = types.TraceOHUIAnimation
				if activeAnimation && harmonyStageNamed(name, "FlushAnimation") {
					detail = types.TraceOHActiveAnimation
				}
			}
		}
		marker.Name = "H:" + name
		if stage != "" {
			stages[stage] = append(stages[stage], marker)
			blockingStages = append(blockingStages, marker)
		}
		if detail != "" {
			stages[detail] = append(stages[detail], marker)
		}
		if stage != "" || detail != "" {
			selected = append(selected, marker)
		}
	}
	if len(selected) == 0 {
		return nil, nil, nil
	}
	build, custom := stages[types.TraceOHUIBuild], stages[types.TraceOHCustomBuild]
	if len(build) == 1 && len(custom) == 1 && build[0].StartLine == custom[0].StartLine {
		delete(stages, types.TraceOHUIBuild)
	}
	return stages, markerChildIntervals(work, selected), markerChildIntervals(blockingStages, blockingStages)
}

var harmonyFFRTWait = regexp.MustCompile(`^(?:ffrt(?:::|_)(?:wait|task_wait)|FFRT[: ](?:Wait|TaskWait))\b`)
var harmonyActiveAnimation = regexp.MustCompile(`^RunningCustomAnimation\s+num:\[([1-9]\d*)\]`)
var harmonyRSChildTransaction = regexp.MustCompile(`^\[pid:([0-9]+), index:([0-9]+)\]$`)
var harmonyRSCommandTuple = regexp.MustCompile(`^(?:(cache)[ \t]*|(?:(skip to)[ \t]*))?(\[[ \t]*[0-9]+[ \t]*,[ \t]*[0-9]+[ \t]*\]|\([ \t]*[0-9]+[ \t]*,[ \t]*[0-9]+[ \t]*\))`)

func harmonyRSSelectedTransaction(name string, marker TraceSpanSummary, commands []TraceSpanSummary, catalog map[int]ThreadRef) bool {
	pair := harmonyRSChildTransaction.FindStringSubmatch(name)
	if pair == nil {
		return false
	}
	process, processErr := strconv.ParseInt(pair[1], 10, 32)
	index, indexErr := strconv.ParseInt(pair[2], 10, 32)
	owner := catalog[int(process)]
	if processErr != nil || indexErr != nil || process <= 0 || owner.TGID != int(process) {
		return false
	}
	var parent TraceSpanSummary
	for _, command := range commands {
		if command.StartLine > parent.StartLine && renderMarkerWithin(marker, command) {
			parent = command
		}
	}
	if parent.StartLine == 0 {
		return false
	}
	op := publicHiTraceMarkerName(parent)
	rest, _ := strings.CutPrefix(op, "RSMainThread::ProcessCommand")
	rest = strings.TrimPrefix(rest, "Uni")
	selected := false
	seen := make(map[transactionKey]bool)
	for rest = strings.TrimSpace(rest); rest != ""; rest = strings.TrimSpace(rest) {
		parts := harmonyRSCommandTuple.FindStringSubmatch(rest)
		if parts == nil || (parts[1] == "" && parts[3][0] != '[') {
			return false
		}
		tuple := "[" + parts[3][1:len(parts[3])-1] + "]"
		_, keys, malformed := transactionProtocol(Event{Type: EventTraceMark, SpanAction: "B", SpanName: "H:RSMainThread::ProcessCommandUni " + tuple})
		if malformed || len(keys) != 1 || seen[keys[0]] {
			return false
		}
		seen[keys[0]] = true
		if parts[1] == "" && parts[2] == "" && keys[0].tid == int(process) && keys[0].seq == strconv.FormatInt(index, 10) {
			selected = true
		}
		rest = rest[len(parts[0]):]
	}
	return selected
}

func harmonyStageNamed(name string, producers ...string) bool {
	for _, producer := range producers {
		if tail, ok := strings.CutPrefix(name, producer); ok &&
			(tail == "" || strings.ContainsRune(" [:,(|", rune(tail[0]))) {
			return true
		}
	}
	return false
}
