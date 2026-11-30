package tool

import (
	"fmt"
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
		if !p.TimeStart.Set() && !p.TimeEnd.Set() {
			p.TimeStart, p.TimeEnd = traceSecondFromAutoWindow(lo), traceSecondFromAutoWindow(hi)
		} else if !p.TimeStart.Set() || !p.TimeEnd.Set() || !types.TraceCausalProjectionPrincipalValueWindowContains(lo, hi, p.TimeStart.Seconds(), p.TimeEnd.Seconds()) {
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
