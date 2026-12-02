package tool

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/types"
)

var traceFrameSearchWindowLine = regexp.MustCompile(`(?mi)^(?:目标 current|基线 baseline|current|baseline)[：:]\s*time_start=([0-9]+(?:\.[0-9]+)?)[，,]\s*time_end=([0-9]+(?:\.[0-9]+)?)[。.]?\r?$`)

const preparedFrameMeasurementMemo = "prepared_frame_measurement"
const preparedFrameDelayMemo = "prepared_frame_delay"

func PreparedFrameMeasurement(m *types.MutableState) (types.ToolResult, bool) {
	return m.ToolResultMemo(preparedFrameMeasurementMemo, "window_stats")
}

func PreparedFrameDelay(m *types.MutableState) (types.ToolResult, bool) {
	return m.ToolResultMemo(preparedFrameDelayMemo, "window_stats")
}

// The analysis window answers the wider jank question; the selected doFrame
// windows retain their independent comparison accounts.
func MeasurePreparedFrameDelay(ctx *types.BusContext) (types.ToolResult, bool) {
	if ctx.AnalysisIR == nil {
		return types.ToolResult{}, false
	}
	rm := ctx.AnalysisIR.RequestModel
	selection := rm.NativeFrameSelection
	if !rm.RuntimeQuestionProfile.RequestsFrameCausality() || selection == nil || selection.Workbench != nil || selection.Pair == nil ||
		selection.AnalysisWindow.MatchesWindow(selection.Pair.Current.TID, selection.Pair.Current.StartNS, selection.Pair.Current.EndNS) {
		return types.ToolResult{}, false
	}
	if _, attempted := PreparedFrameDelay(ctx.Mutable); attempted {
		return types.ToolResult{}, false
	}
	source, _ := json.Marshal(map[string]string{"source": "path", "path": rm.RuntimeArtifactScopeProfile.Comparison.Current.Path})
	params := frameInvestigationSide(source, selection.AnalysisWindow, "frame_root_cause_bundle")
	result, err := (&TraceQuery{}).Execute(ctx, params)
	ctx.Mutable.StoreToolResultMemo(preparedFrameDelayMemo, "window_stats", result)
	return result, err == nil && result.Success
}

// MeasurePreparedFramePair publishes one baseline/current state account in
// the Explorer's evidence generation, after the scheduler resets Turn A.
func MeasurePreparedFramePair(ctx *types.BusContext) (types.ToolResult, bool) {
	if ctx.AnalysisIR == nil {
		return types.ToolResult{}, false
	}
	rm := ctx.AnalysisIR.RequestModel
	pair, paired := rm.RequestedTraceFramePair()
	if !paired || !pair.Current.HasWindow() || !pair.Baseline.HasWindow() {
		return types.ToolResult{}, false
	}
	if _, attempted := PreparedFrameMeasurement(ctx.Mutable); attempted {
		return types.ToolResult{}, false
	}
	var selectors [2]json.RawMessage
	view := "window_stats"
	if rm.RuntimeQuestionProfile.RequestsFrameCausality() {
		view = "frame_root_cause_bundle"
	}
	for i, side := range rm.RuntimeArtifactScopeProfile.Comparison.Sides() {
		source, _ := json.Marshal(map[string]string{"source": "path", "path": side.Path})
		selectors[i] = frameInvestigationSide(source, [2]types.TraceFrameAnchor{pair.Baseline, pair.Current}[i], view)
	}
	params, _ := json.Marshal(map[string]traceMeasurementPairParams{"comparison": {Baseline: selectors[0], Current: selectors[1]}})
	logging.Info("[frame_preflight] publishing exact selected frame measurements for Explorer")
	result, err := (&TraceQuery{}).Execute(ctx, params)
	ctx.Mutable.StoreToolResultMemo(preparedFrameMeasurementMemo, "window_stats", result)
	return result, err == nil && result.Success
}

// PrepareNativeFrameSelection handles the Workbench's explicit native selector
// before the model plans evidence. The same trace_query path admits and reads
// both captures and the existing frame catalog producer decides match status.
func PrepareNativeFrameSelection(ctx *types.BusContext, raw string) *types.NativeFrameSelection {
	if !strings.Contains(raw, "comparison.target_frame_vsync=") {
		return nil
	}
	pair, ok := types.ParseTraceFramePair(raw)
	if !ok || !pair.NativeSelectionRequested || !pair.Current.HasWindow() {
		return nil
	}
	sides, ok := traceFrameCaptureSides(raw)
	if !ok {
		return nil
	}
	for _, line := range traceFrameSearchWindowLine.FindAllStringSubmatch(raw, -1) {
		i := 1
		if strings.HasPrefix(line[0], "基线") || strings.HasPrefix(strings.ToLower(line[0]), "baseline") {
			i = 0
		}
		start, startErr := strconv.ParseFloat(line[1], 64)
		end, endErr := strconv.ParseFloat(line[2], 64)
		if sides[i].HasExplicitWindow() || startErr != nil || endErr != nil || start >= end {
			return nil
		}
		sides[i].TimeStart, sides[i].TimeEnd = &start, &end
	}
	scope := &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, Confidence: 1,
		Comparison: &types.RuntimeArtifactComparisonScope{Baseline: sides[0], Current: sides[1]}}
	if !sides[0].HasExplicitWindow() || !sides[1].HasExplicitWindow() ||
		types.RuntimeArtifactComparisonPathEqual(sides[0].Path, sides[1].Path, ctx.RepoRoot) {
		return nil
	}
	start, end := pair.Current.Seconds()
	if !scope.ComparisonWindowAllows(sides[1].Path, ctx.RepoRoot, start, end) {
		return nil
	}
	var selectors [2]json.RawMessage
	for i, side := range sides {
		p := map[string]any{"source": "path", "path": side.Path, "view": "frame_catalog", "time_start": side.TimeStart, "time_end": side.TimeEnd}
		if i == 1 {
			p["pid"] = pair.Current.TID
		}
		selectors[i], _ = json.Marshal(p)
	}
	params, _ := json.Marshal(map[string]traceMeasurementPairParams{"comparison": {
		Baseline: selectors[0], Current: selectors[1], TargetFrameVsync: &pair.Current.ID,
	}})
	// The temporary request supplies source and window authority. It has no
	// declared frame pair yet, so catalog selection does not run window_stats.
	ctx.AnalysisIR = &types.AnalysisIR{RequestModel: types.RequestModel{RuntimeArtifactScopeProfile: scope}}
	logging.Info("[frame_preflight] selecting native baseline before planning target_vsync=%d", pair.Current.ID)
	result, err := (&TraceQuery{}).Execute(ctx, params)
	selection := &types.NativeFrameSelection{Scope: scope, Status: "unavailable", AnalysisWindow: pair.Current}
	if err == nil && result.Success && result.NativeFrameSelection != nil {
		selection.Status = result.NativeFrameSelection.Status
		selected := result.NativeFrameSelection.Pair
		if selected != nil && selected.Current.ID == pair.Current.ID && selected.Current.TID == pair.Current.TID &&
			selected.Current.StartNS >= pair.Current.StartNS && selected.Current.EndNS <= pair.Current.EndNS {
			selected.Current.Marker = pair.Current.Marker
			selection.Pair = selected
		}
	}
	if selection.Pair != nil {
		logging.Info("[frame_preflight] selected target_vsync=%d baseline_vsync=%d status=%s receipt=%s", pair.Current.ID, selection.Pair.Baseline.ID, selection.Status, result.RawRef)
		if !pair.Current.MatchesWindow(selection.Pair.Current.TID, selection.Pair.Current.StartNS, selection.Pair.Current.EndNS) {
			logging.Info("[frame_preflight] retained separate analysis and native frame windows: analysis=%s native=%s", pair.Current, selection.Pair.Current)
		}
	} else {
		logging.Info("[frame_preflight] no usable baseline for target_vsync=%d status=%s", pair.Current.ID, selection.Status)
	}
	return selection
}
