package render

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func RenderPairedFrameJointAnalysis(baseline, current, wide *types.TraceFrameJointAnalysis, lang string) string {
	var b strings.Builder
	for i, side := range []*types.TraceFrameJointAnalysis{baseline, current, wide} {
		if side == nil {
			continue
		}
		label := [3]string{"Baseline selected frame", "Current selected frame", "Current declared jank window"}[i]
		if strings.HasPrefix(strings.ToLower(lang), "zh") {
			label = [3]string{"基线选定帧", "目标选定帧", "目标丢帧分析窗"}[i]
		}
		fmt.Fprintf(&b, "\n**%s**\n", label)
		b.WriteString(RenderFrameJointAnalysis(side, lang))
	}
	if baseline != nil && current != nil && baseline.MainStatesNS["unknown"] == 0 && current.MainStatesNS["unknown"] == 0 {
		label := "Delegated Sleep, current minus baseline"
		if strings.HasPrefix(strings.ToLower(lang), "zh") {
			label = "去重 Sleep 差值，目标减基线"
		}
		fmt.Fprintf(&b, "\n- %s %+.3f ms.\n", label, float64(current.DelegatedSleepNS-baseline.DelegatedSleepNS)/1e6)
	}
	return b.String()
}

// RenderFrameJointAnalysis is shared by the tool preview and report handoff.
func RenderFrameJointAnalysis(frame *types.TraceFrameJointAnalysis, lang string) string {
	if frame == nil {
		return ""
	}
	var b strings.Builder
	zh := strings.HasPrefix(strings.ToLower(lang), "zh")
	if zh {
		fmt.Fprintf(&b, "\n### 帧 %d 主线程与渲染线程联合量测\n\n- 分析窗 `[%.9f, %.9f)` s。主线程 TID %d 原始 Sleep %.3f ms，交接区间内实测可去重 Sleep %.3f ms。\n- 同帧 RenderThread TID %d 任务 `[%.9f, %.9f)` s，Trace 行 %d–%d。\n",
			frame.Frame.ID, frame.AnalysisWindow.StartTs, frame.AnalysisWindow.EndTs, frame.Frame.TID, float64(frame.MainStatesNS["s_sleep"])/1e6,
			float64(frame.DelegatedSleepNS)/1e6, frame.RenderTID, frame.RenderTask.StartTs, frame.RenderTask.EndTs, frame.RenderTask.LineStart, frame.RenderTask.LineEnd)
	} else {
		fmt.Fprintf(&b, "\n### Frame %d main and render thread measurements\n\n- Analysis window `[%.9f, %.9f)` s. Main TID %d raw Sleep %.3f ms, measured delegated Sleep %.3f ms.\n- Same-frame render TID %d task `[%.9f, %.9f)` s, Trace lines %d–%d.\n",
			frame.Frame.ID, frame.AnalysisWindow.StartTs, frame.AnalysisWindow.EndTs, frame.Frame.TID, float64(frame.MainStatesNS["s_sleep"])/1e6,
			float64(frame.DelegatedSleepNS)/1e6, frame.RenderTID, frame.RenderTask.StartTs, frame.RenderTask.EndTs, frame.RenderTask.LineStart, frame.RenderTask.LineEnd)
	}
	for _, handoff := range frame.Handoffs {
		fmt.Fprintf(&b, "- `postAndWait` `[%.9f, %.9f)` s (L%d–L%d), task overlap `[%.9f, %.9f)` s.\n",
			handoff.Wait.StartTs, handoff.Wait.EndTs, handoff.Wait.LineStart, handoff.Wait.LineEnd, handoff.Overlap.StartTs, handoff.Overlap.EndTs)
	}
	if states := frame.RenderStatesNS; states != nil {
		fmt.Fprintf(&b, "- RenderThread Running %.3f ms, Runnable %.3f ms, Sleep %.3f ms, D %.3f ms, I/O %.3f ms, Unknown %.3f ms.\n",
			float64(states["running"])/1e6, float64(states["runnable"])/1e6, float64(states["s_sleep"])/1e6,
			float64(states["d_sleep"])/1e6, float64(states["io_wait"])/1e6, float64(states["unknown"])/1e6)
	}
	if running := frame.RenderRunning; running != nil {
		for _, path := range running.Paths[:min(3, len(running.Paths))] {
			fmt.Fprintf(&b, "  - RenderThread exclusive Running %.3f ms, %s, L%d.\n", path.RunningMs, strings.Join(path.Path, " → "), path.FirstLine)
		}
	}
	fmt.Fprintf(&b, "- Assessment `%s`, frame impact threshold %.3f ms.\n", frame.Assessment, float64(frame.ImpactThresholdNS)/1e6)
	for _, candidate := range frame.Candidates {
		if candidate.Admission == "admitted" {
			fmt.Fprintf(&b, "  - %s TID %d `%s` %.3f ms, %s, L%d–L%d", candidate.Participant, candidate.TID,
				candidate.Mechanism, float64(candidate.ImpactNS)/1e6, candidate.WaitRelation, candidate.Evidence.LineStart, candidate.Evidence.LineEnd)
			if candidate.Label != "" {
				fmt.Fprintf(&b, " (%s)", candidate.Label)
			}
			b.WriteString(".\n")
		}
	}
	if len(frame.Mechanisms) > 0 {
		fmt.Fprintf(&b, "- %d special-mechanism observations in `mechanisms`, with individual scope, bounds and evidence lines.\n", len(frame.Mechanisms))
	}
	return b.String()
}
