package tracequery

import (
	"regexp"
	"slices"
	"sort"

	"github.com/hanchaoqun/codrax/internal/types"
)

var (
	aospApplicationFrame = regexp.MustCompile(`(?i)^(?:Choreographer[#.]doFrame|doFrame)\s+[0-9]+(?:\b|$)`)
	aospInputDelivery    = regexp.MustCompile(`^deliverInputEvent src=0x[0-9a-f]{1,8} eventTimeNano=[0-9]{1,19} id=0x[0-9a-f]{1,8}$`)
	imageEncodeCall      = regexp.MustCompile(`(?:Bitmap[.#]compress|Sk(?:Png|Jpeg|Webp|Avif)Encoder::Encode|encodeBitmap|encodeImage)(?:\b|[ (])`)
)

var aospApplicationCPUTokens = [...]string{
	types.TraceGraphicsReadbackCPU,
	types.TraceTextLayout,
	types.TraceAndroidRVPrefetch,
	types.TraceComposeLayout,
	types.TraceGraphicsContextCreation,
	types.TraceGraphicsCapture,
	types.TraceInputHandler,
	types.TraceShaderCacheCPU,
	types.TraceAndroidRepeatedTraversal,
	types.TraceComposeRecomposition,
	types.TraceAndroidRVBind,
	types.TraceAndroidRVCreate,
	types.TraceClassLoading,
	types.TraceImageEncode,
}

var aospApplicationWaitTokens = [...]string{
	types.TraceGraphicsReadbackWait,
	types.TraceGraphicsReadbackFenceWait,
	types.TraceGPUCompletionWait,
}

func measureAOSPApplicationMechanisms(idx *Index, q Query, target ThreadRef, spans []TraceSpanSummary, cache *chainQueryCache) []RootCauseRankItem {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return nil
	}
	groups, children := aospApplicationMarkerGroups(idx, q, target, completePhysicalThreadMarkers(idx, target.PID, spans, nil))
	var items []RootCauseRankItem
	for _, token := range aospApplicationCPUTokens {
		if item, ok := measureMarkerRunning(q, target, groups[token], children, cache, token, ""); ok {
			items = append(items, item)
		}
	}
	minimumNS := max(1, (jointTimeNS(q.TimeEnd)-jointTimeNS(q.TimeStart)+19)/20)
	for _, token := range aospApplicationWaitTokens {
		markers := groups[token]
		if len(markers) == 0 {
			continue
		}
		// Wait accounts for the union of measured states in the complete
		// invocation. CPU self-time and blocking have different rulers.
		waitStates := map[ThreadState][]TraceSpanSummary{
			StateSSleep: markers, StateDSleep: markers, StateIOWait: markers,
		}
		if item, ok := measureMarkerStateGroups(q, target, waitStates, nil, cache, token, "", minimumNS); ok {
			items = append(items, item)
		}
	}
	return items
}

// The caller supplies closed synchronous calls from one physical source and
// TID. Native Harmony and the Android guest need not share the capture flavor.
func aospApplicationMarkerGroups(idx *Index, q Query, target ThreadRef, markers []TraceSpanSummary) (map[string][]TraceSpanSummary, map[int][]foldInterval) {
	if len(markers) == 0 {
		return nil, nil
	}
	android := q.TraceFlavor == TraceFlavorAndroidAtrace || idx.TraceFlavor == TraceFlavorAndroidAtrace
	renderer := target.Comm == "RenderThread"
	var frames, surfaceReads []TraceSpanSummary
	for _, marker := range markers {
		name := publicHiTraceMarkerName(marker)
		switch {
		case aospApplicationFrame.MatchString(name):
			frames = append(frames, marker)
		case frameCatalogDrawID.MatchString(name):
			renderer = true
		case name == "copySurfaceInto":
			surfaceReads = append(surfaceReads, marker)
		}
	}
	android = android || renderer || len(frames) > 0

	groups := make(map[string][]TraceSpanSummary)
	var selected []TraceSpanSummary
	for _, marker := range markers {
		name := publicHiTraceMarkerName(marker)
		marker.Name = name
		if imageEncodeCall.MatchString(name) {
			groups[types.TraceImageEncode] = append(groups[types.TraceImageEncode], marker)
			selected = append(selected, marker)
		}
		if !android {
			continue
		}
		cpu, wait := aospApplicationMarkerTokens(marker, renderer, surfaceReads)
		if cpu != "" {
			groups[cpu] = append(groups[cpu], marker)
			selected = append(selected, marker)
		}
		if wait != "" {
			groups[wait] = append(groups[wait], marker)
		}
	}
	if len(frames) > 0 {
		repeated := aospRepeatedTraversalMarkers(markers, frames)
		groups[types.TraceAndroidRepeatedTraversal] = repeated
		selected = append(selected, repeated...)
	}
	if len(selected) == 0 {
		return groups, nil
	}
	return groups, markerChildIntervals(slices.Clone(markers), selected)
}

func aospApplicationMarkerTokens(marker TraceSpanSummary, renderer bool, surfaceReads []TraceSpanSummary) (cpu, wait string) {
	name := marker.Name
	switch name {
	case "RenderProxy#copyLayerInto readback", "RenderProxy#copyHWBitmapInto readback", "RenderProxy#copyImageInto readback":
		return types.TraceGraphicsReadbackCPU, types.TraceGraphicsReadbackWait
	case "copySurfaceInto", "copyLayerInto", "copyImageInto":
		if renderer {
			return types.TraceGraphicsReadbackCPU, ""
		}
	case "sync_wait":
		if renderer {
			for _, parent := range surfaceReads {
				if renderMarkerWithin(marker, parent) {
					return "", types.TraceGraphicsReadbackFenceWait
				}
			}
		}
	case "Finishing GPU work":
		if renderer {
			return "", types.TraceGPUCompletionWait
		}
	case "Constructing StaticLayout", "Generating StaticLayout For DynamicLayout":
		return types.TraceTextLayout, ""
	case "RV Prefetch", "RV Prefetch forced - needed next frame", "RV Nested Prefetch", "RV Nested Prefetch forced - needed next frame":
		return types.TraceAndroidRVPrefetch, ""
	case "AndroidOwner:measureAndLayout", "AndroidOwner:onMeasure":
		return types.TraceComposeLayout, ""
	case "Creating EGLContext":
		if renderer {
			return types.TraceGraphicsContextCreation, ""
		}
	case "endCapture":
		if renderer {
			return types.TraceGraphicsCapture, ""
		}
	case "initShaderDiskCache", "ShaderCache::load", "ShaderCache::store", "ShaderCache::saveToDiskLocked":
		return types.TraceShaderCacheCPU, ""
	default:
		switch {
		case aospInputDelivery.MatchString(name):
			return types.TraceInputHandler, ""
		case harmonyStageNamed(name, "Recomposer:recompose", "Compose:recompose", "Compose recompose", "recompose", "Recomposer.runRecompose"):
			return types.TraceComposeRecomposition, ""
		case harmonyStageNamed(name, "RV onBindViewHolder", "RV OnBindView", "RecyclerView#onBindViewHolder", "RecyclerView.onBindViewHolder"):
			return types.TraceAndroidRVBind, ""
		case harmonyStageNamed(name, "RV onCreateViewHolder", "RV CreateView", "RecyclerView#onCreateViewHolder", "RecyclerView.onCreateViewHolder",
			"LayoutInflater#inflate", "LayoutInflater.inflate") || name == "inflate":
			return types.TraceAndroidRVCreate, ""
		case harmonyStageNamed(name, "ClassLinker::FindClass", "ClassLoader.loadClass", "dex2oat"):
			return types.TraceClassLoading, ""
		}
	}
	return "", ""
}

func aospRepeatedTraversalMarkers(markers, frames []TraceSpanSummary) []TraceSpanSummary {
	type traversalFrame struct {
		callbacks, layoutCalls []TraceSpanSummary
		firstTrigger           int
	}
	byFrame := make([]traversalFrame, len(frames))
	for _, marker := range markers {
		name := publicHiTraceMarkerName(marker)
		outer := name == "traversal" || harmonyStageNamed(name, "performTraversals", "ViewRootImpl#performTraversals", "ViewRootImpl.performTraversals")
		layout := harmonyStageNamed(name, "performMeasure", "performLayout")
		trigger := harmonyStageNamed(name, "requestLayout", "invalidate", "scheduleTraversals")
		if !outer && !layout && !trigger {
			continue
		}
		frame := -1
		for i, parent := range frames {
			if renderMarkerWithin(marker, parent) {
				if frame >= 0 {
					frame = -1
					break
				}
				frame = i
			}
		}
		if frame < 0 {
			continue
		}
		evidence := &byFrame[frame]
		marker.Name = name
		switch {
		case trigger:
			if evidence.firstTrigger == 0 || marker.EndLine < evidence.firstTrigger {
				evidence.firstTrigger = marker.EndLine
			}
		case outer:
			evidence.callbacks = append(evidence.callbacks, marker)
		default:
			evidence.layoutCalls = append(evidence.layoutCalls, marker)
		}
	}
	var measured []TraceSpanSummary
	for _, evidence := range byFrame {
		callbacks := evidence.callbacks
		sort.Slice(callbacks, func(i, j int) bool { return callbacks[i].StartLine < callbacks[j].StartLine })
		var independent []TraceSpanSummary
		for _, call := range callbacks {
			if len(independent) == 0 || call.StartLine > independent[len(independent)-1].EndLine {
				independent = append(independent, call)
			}
		}
		if len(independent) >= 2 {
			measured = append(measured, independent...)
		}
		if evidence.firstTrigger > 0 {
			for _, call := range append(callbacks, evidence.layoutCalls...) {
				if call.StartLine > evidence.firstTrigger {
					measured = append(measured, call)
				}
			}
		}
	}
	sort.Slice(measured, func(i, j int) bool { return measured[i].StartLine < measured[j].StartLine })
	return slices.CompactFunc(measured, func(a, b TraceSpanSummary) bool { return a.StartLine == b.StartLine })
}
