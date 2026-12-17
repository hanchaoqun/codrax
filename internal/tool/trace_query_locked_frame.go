package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/attachment"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// An explicit interval within the locked frame is a targeted drill-down. An
// omitted interval comes from the typed frame in trace seconds. Source
// preparation still owns physical input identity and generation checks.
func traceQueryBindLockedFrame(ctx *types.BusContext, p *traceQueryParams, material *attachment.TraceMaterial) (bool, *types.ToolResult) {
	if ctx == nil || ctx.AnalysisIR == nil {
		return false, nil
	}
	rm := &ctx.AnalysisIR.RequestModel
	if sel := rm.NativeFrameSelection; sel != nil && sel.Workbench != nil {
		return traceQueryBindWorkbenchFrame(ctx, p, material, sel.Workbench)
	}
	pair, ok := rm.RequestedTraceFramePair()
	if !ok || !pair.BaselineSpecified || !pair.Current.HasWindow() || !pair.Baseline.HasWindow() {
		return false, nil
	}
	for i, side := range rm.RuntimeArtifactScopeProfile.Comparison.Sides() {
		if !types.RuntimeArtifactComparisonPathEqual(p.Path, side.Path, ctx.RepoRoot) &&
			(material == nil || !material.MatchesOriginalSource(types.RuntimeArtifactComparisonLocalPath(side.Path, ctx.RepoRoot))) {
			continue
		}
		anchor := [2]types.TraceFrameAnchor{pair.Baseline, pair.Current}[i]
		lo, hi := anchor.Seconds()
		scopeLo, scopeHi := lo, hi
		if selection := rm.NativeFrameSelection; i == 1 && selection != nil && selection.AnalysisWindow.HasWindow() &&
			p.TimeStart.Set() && p.TimeEnd.Set() && (p.PID.Int() == 0 || p.PID.Int() == anchor.TID) && strings.TrimSpace(p.Thread) == "" {
			switch tracequery.CanonicalViewName(p.View) {
			case "window_stats", "thread_timeline", "frame_timeline", "frame_flow", "event_search", "wakeup_chain", "root_cause_rank", "critical_blocking_calls", "frame_root_cause_bundle":
				scopeLo, scopeHi = selection.AnalysisWindow.Seconds()
			}
		}
		if !p.TimeStart.Set() && !p.TimeEnd.Set() {
			p.TimeStart, p.TimeEnd = traceSecondFromAutoWindow(lo), traceSecondFromAutoWindow(hi)
		} else if !p.TimeStart.Set() || !p.TimeEnd.Set() || !types.TraceCausalProjectionPrincipalValueWindowContains(scopeLo, scopeHi, p.TimeStart.Seconds(), p.TimeEnd.Seconds()) {
			hint := fmt.Sprintf("Query is outside the locked %s. Omit time_start and time_end to use the exact frame in seconds, or supply an interval within it.", anchor)
			return true, &types.ToolResult{ToolName: "trace_query", Summary: hint, Timestamp: time.Now(),
				Repair: &types.ToolRepair{Code: "trace_locked_frame_window", Hint: hint, Fields: []string{"time_start", "time_end"}}}
		}
		if p.PID.Int() == 0 && strings.TrimSpace(p.Thread) == "" {
			switch tracequery.CanonicalViewName(p.View) {
			case "window_stats", "root_cause_rank", "thread_timeline", "wakeup_chain", "critical_blocking_calls", "frame_root_cause_bundle", "scheduler_latency_stats":
				p.PID = FlexInt(anchor.TID)
			}
		}
		return true, nil
	}
	return false, nil
}

func traceQueryBindWorkbenchFrame(ctx *types.BusContext, p *traceQueryParams, material *attachment.TraceMaterial, frame *types.WorkbenchFrameResult) (bool, *types.ToolResult) {
	repair := func(reason string) (bool, *types.ToolResult) {
		return true, &types.ToolResult{ToolName: "trace_query", Summary: reason, Timestamp: time.Now(),
			Repair: &types.ToolRepair{Code: "trace_locked_frame_window", Hint: reason, Fields: []string{"path", "time_start", "time_end"}}}
	}
	if p.Source == "attached_trace" && p.Path == "" && material == nil {
		return false, nil // The physical source is checked after resolving the attachment.
	}
	for _, side := range []*types.WorkbenchFrameSide{&frame.Target, frame.PairedTarget, frame.Baseline} {
		if side == nil {
			continue
		}
		p.Path = bindWorkbenchDrivePathAlias(p.Path, side.Path, ctx.RepoRoot)
		if !types.RuntimeArtifactComparisonPathEqual(p.Path, side.Path, ctx.RepoRoot) &&
			(material == nil || !material.MatchesOriginalSource(types.RuntimeArtifactComparisonLocalPath(side.Path, ctx.RepoRoot))) {
			continue
		}
		if side.Frame == nil {
			break
		}
		lo, hi := side.Frame.Seconds()
		if workbenchWindowReady(side) {
			lo, hi = float64(side.Window.StartNS)/1e9, float64(side.Window.EndNS)/1e9
		} else {
			switch tracequery.CanonicalViewName(p.View) {
			case "window_stats", "thread_timeline", "frame_root_cause_bundle", "root_cause_rank", "wakeup_chain",
				"critical_blocking_calls", "scheduler_latency_stats":
				if side == &frame.Target && frame.PairedTarget != nil {
					continue
				}
				return repair("This side has no verified Workbench analysis window. The closed frame may only be used for identity and call verification.")
			}
		}
		if !p.TimeStart.Set() && !p.TimeEnd.Set() &&
			(side != frame.Baseline && frame.Selection.Target.Verified ||
				side == frame.Baseline && frame.Selection.Baseline != nil && frame.Selection.Baseline.Verified) {
			if tracequery.CanonicalViewName(p.View) == "thread_timeline" {
				lo, hi = side.Frame.Seconds()
			}
			p.TimeStart, p.TimeEnd = traceSecondFromAutoWindow(lo), traceSecondFromAutoWindow(hi)
		}
		if !p.TimeStart.Set() || !p.TimeEnd.Set() ||
			!types.TraceCausalProjectionPrincipalValueWindowContains(lo, hi, p.TimeStart.Seconds(), p.TimeEnd.Seconds()) {
			if side == &frame.Target && frame.PairedTarget != nil {
				continue
			}
			return repair("Use explicit interval bounds for the evidence gap within the locked Workbench frame window.")
		}
		if p.TimeStart.Seconds() == lo && p.TimeEnd.Seconds() == hi && tracequery.CanonicalViewName(p.View) == "frame_catalog" &&
			(frame.Selection.Target.Verified && side != frame.Baseline || side == frame.Baseline && frame.Selection.Baseline != nil && frame.Selection.Baseline.Verified) {
			return repair("The selected frame identity is already bound. Use the selected frame and investigate the remaining causal or measurement gap.")
		}
		return true, nil
	}
	return repair("This source is outside the selected Workbench frame investigation.")
}

// A Windows drive path may be rendered without its extended-length prefix in
// a tool call. Rewrite only an alias of this selected file: subsequent source
// preparation and evidence identifiers retain its original bound spelling.
func bindWorkbenchDrivePathAlias(requested, selected, root string) string {
	if runtime.GOOS != "windows" || requested == "" || requested == selected {
		return requested
	}
	left := types.RuntimeArtifactComparisonLocalPath(requested, root)
	right := types.RuntimeArtifactComparisonLocalPath(selected, root)
	const prefix = `\\?\`
	l, lExtended := strings.CutPrefix(left, prefix)
	r, rExtended := strings.CutPrefix(right, prefix)
	if lExtended == rExtended || len(filepath.VolumeName(r)) != 2 || !filepath.IsAbs(r) || !strings.EqualFold(l, r) {
		return requested
	}
	source, err := os.Stat(left)
	if err == nil {
		if bound, err := os.Stat(right); err == nil && os.SameFile(source, bound) {
			return selected
		}
	}
	return requested
}
