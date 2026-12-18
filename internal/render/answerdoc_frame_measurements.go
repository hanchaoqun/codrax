package render

import (
	"fmt"
	"html"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracefence"
	"github.com/hanchaoqun/codrax/internal/types"
)

func renderAnswerFrameMeasurements(b *strings.Builder, m *types.AnswerFrameMeasurements, lang answerDocLang) {
	if m == nil {
		return
	}
	label := func(zh, en string) string {
		if lang == answerDocLangZH {
			return zh
		}
		return en
	}
	writeRow := func(cells []string) {
		fmt.Fprintf(b, "| %s |\n", strings.Join(renderV2EscapedTableCells(cells), " | "))
	}
	header := []string{label("测量项", "Measurement")}
	fmt.Fprintf(b, "\n## %s\n\n", label("帧窗口实测明细", "Frame window measurements"))
	for _, scope := range m.Scopes {
		role := label("目标帧", "Target frame")
		switch scope.Role {
		case "paired_target":
			role = label("对比窗目标帧", "Target frame, comparison window")
		case "baseline":
			role = label("参照帧", "Comparison frame")
		}
		title := fmt.Sprintf("%s %d", role, scope.Frame.ID)
		header = append(header, title)
		windowLabel := label("统计窗", "measurement window")
		wall := scope.Window.EndNS - scope.Window.StartNS
		if scope.WindowRule == types.WorkbenchJankMarkerWindowRule {
			windowLabel = label("整帧分析窗（卡顿点回推至同帧 RenderThread DrawFrame 结束）", "whole frame (jank marker lookback to the end of the matching RenderThread DrawFrame)")
		}
		fmt.Fprintf(b, "- %s · TID %d · %s %.3f ms [%.9f, %.9f) s · doFrame %.3f ms [%.9f, %.9f) s\n",
			title, scope.Frame.TID, windowLabel, float64(wall)/1e6, float64(scope.Window.StartNS)/1e9, float64(scope.Window.EndNS)/1e9,
			float64(scope.Frame.EndNS-scope.Frame.StartNS)/1e6, float64(scope.Frame.StartNS)/1e9, float64(scope.Frame.EndNS)/1e9)
		wholeWindow, wholeRunning := scope.Window, scope.MainRunningNS
		whole := scope.WindowRule == types.WorkbenchJankMarkerWindowRule
		if original := scope.OriginalJankWindow; original != nil {
			wholeWindow, wholeRunning, whole = original.Window.WorkbenchFrameRange, original.MainRunningNS, true
			fmt.Fprintf(b, "  - %s [%.9f, %.9f) s · %.3f ms\n", label("参照帧整帧分析窗", "Comparison frame's original jank window"), float64(wholeWindow.StartNS)/1e9, float64(wholeWindow.EndNS)/1e9, float64(wholeWindow.EndNS-wholeWindow.StartNS)/1e6)
		}
		if duration := wholeWindow.EndNS - wholeWindow.StartNS; whole && wholeRunning != nil && duration > 0 {
			fmt.Fprintf(b, "  - %s %.3f ms / %.3f ms = %.1f%%\n", label("整帧主线程 Running", "Whole-frame main-thread Running"), float64(*wholeRunning)/1e6, float64(duration)/1e6, 100*float64(*wholeRunning)/float64(duration))
		}
		if jank := scope.JankEvent; jank != nil && jank.EndNS > jank.StartNS {
			fmt.Fprintf(b, "  - %s `jank_event_sync` · TID %d · L%d · `jank_frames=%d` · [%.9f, %.9f) s · %.6f ms\n",
				label("卡顿记录载荷区间", "Recorded jank payload interval"), scope.Frame.TID, jank.Line, jank.Frames, float64(jank.StartNS)/1e9, float64(jank.EndNS)/1e9, float64(jank.EndNS-jank.StartNS)/1e6)
		}
		if j := scope.JankEvent; j != nil && whole {
			fmt.Fprintf(b, "  - %s %.9f s (L%d) · RenderThread TID %d · DrawFrame %s %.9f s (L%d)\n", label("卡顿点", "Jank marker"), float64(j.MarkerNS)/1e9, j.Line, j.RenderTID, label("结束", "end"), float64(j.RenderEndNS)/1e9, j.RenderEndLine)
		}
		if scope.ClosedRunningNS != nil {
			fmt.Fprintf(b, "  - %s %.3f ms\n", label("doFrame 闭区间内主线程 CPU 运行", "Main-thread CPU running within the closed doFrame"), float64(*scope.ClosedRunningNS)/1e6)
		}
	}
	if p := m.PairedPriority; p != nil {
		fmt.Fprintf(b, "\n### %s\n\n", label("成对帧优先级不足", "Paired-frame priority insufficiency"))
		encoding := label("数值越小优先级越高", "smaller values indicate higher priority")
		if p.Target.Semantics == "higher_number_is_higher" {
			encoding = label("数值越大优先级越高", "larger values indicate higher priority")
		}
		fmt.Fprintf(b, label(
			"在同规则统计窗内，目标与基线在 Runnable 中覆盖最久的优先级分别为 %d（%.3f ms）和 %d（%.3f ms），双方编码一致（%s）。Runnable 总量为目标 %.3f ms、基线 %.3f ms，相差 +%.3f ms。该差值是两窗的实测差；优先级调整能节省的时长需独立验证。\n",
			"Across windows measured by the same rule, the longest-observed Runnable priorities were %d (%.3f ms) on the target and %d (%.3f ms) on the baseline, using the same encoding (%s). Runnable totaled %.3f ms on the target and %.3f ms on the baseline, a difference of +%.3f ms. Savings from a priority change require separate evidence.\n"),
			p.Target.SelectedPriority, float64(p.Target.SelectedNS)/1e6, p.Baseline.SelectedPriority, float64(p.Baseline.SelectedNS)/1e6,
			encoding, float64(p.Target.RunnableNS)/1e6, float64(p.Baseline.RunnableNS)/1e6, float64(p.ImpactNS)/1e6)
	}
	if len(m.PairedDifferences) > 0 {
		fmt.Fprintf(b, "\n### %s\n\n", label("成对帧差异归因", "Paired-frame difference findings"))
		writeRow([]string{label("结论", "Finding"), label("对象", "Subject"), label("目标", "Target"),
			label("参照", "Comparison"), label("状态增量", "State increase"), label("归因时长", "Attributed duration")})
		b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
		for _, cause := range m.PairedDifferences {
			name := cause.Mechanism
			switch cause.Mechanism {
			case "cpu_supply":
				name = label("算力供给不足", "CPU supply deficit")
			case "function_load":
				name = label("函数独占 Running 增加", "Increased function exclusive Running")
			case "cpu_scheduling_delay":
				name = label("调度竞争", "Scheduling competition")
			case "sleep_dependency":
				name = label("唤醒依赖等待", "Wakeup dependency wait")
			case "synchronous_wait":
				name = label("同步等待", "Synchronous wait")
			case "lock_contention":
				name = label("锁等待", "Lock wait")
				if cause.State == "d" {
					name = label("D-state 调用点等待", "D-state caller wait")
				}
			case "io_blocking":
				name = label("按文件归因的 I/O 等待", "File-attributed I/O wait")
			}
			format := func(v types.WorkbenchFramePairedContribution) string {
				line := ""
				if len(v.Lines) > 0 {
					line = fmt.Sprintf(" [L%d]", v.Lines[0])
				}
				return fmt.Sprintf("%.3f ms%s", float64(v.AmountNS)/1e6, line)
			}
			baseline := format(cause.Baseline)
			switch cause.BaselineStatus {
			case "no_matching_witness":
				baseline = label("未见同类证据（差值按 0 计）", "No matching witness (zero for this delta)")
			case "not_applicable":
				baseline = label("不适用", "Not applicable")
			}
			impact := fmt.Sprintf("%.3f ms", float64(cause.ImpactNS)/1e6)
			if cause.ImpactKind == "counterfactual_estimate" {
				impact += label("（估算）", " (estimate)")
			}
			writeRow([]string{name, html.EscapeString(cause.Target.Identity), format(cause.Target), baseline,
				fmt.Sprintf("+%.3f ms", float64(cause.StateDeltaNS)/1e6), impact})
		}
	}
	if m.Difference {
		header = append(header, label("目标 − 参照", "Target − comparison"))
		if m.ReferenceOnly {
			fmt.Fprintf(b, "\n%s\n", label("两帧为参考对照，差值描述各自统计窗内的实测差异。", "The two frames form a descriptive comparison of their measured windows."))
		}
	}
	for _, business := range []bool{false, true} {
		started := false
		for _, row := range m.Rows {
			if (row.Group != "") != business {
				continue
			}
			if !started {
				if business {
					fmt.Fprintf(b, "\n### %s\n\n", label("业务组与代表符号的独占 CPU 时长", "Exclusive CPU time by business group and representative symbol"))
					if len(m.Scopes) > 1 {
						fmt.Fprintf(b, "%s\n\n", label("空白项用「—」表示，该侧缺少可展示的测量。", "A dash marks a measurement unavailable for that side."))
					}
				} else {
					fmt.Fprintf(b, "\n### %s\n\n%s\n\n", label("主线程 I/O 等待", "Main-thread I/O waits"), label("每格依次为段数、统计窗累计时长、与 doFrame 重叠时长。", "Each cell gives interval count, total time in the measurement window, and time overlapping doFrame."))
				}
				writeRow(header)
				b.WriteString("|" + strings.Repeat(" --- |", len(header)) + "\n")
				started = true
			}
			name := ""
			switch row.Kind {
			case types.WorkbenchIOIRQSleep:
				name = label("IRQ 唤醒的 S", "IRQ-woken S")
			case types.WorkbenchIOMarkedD:
				name = label("关联 iowait 的 D", "Associated iowait D")
			case "main.io":
				name = label("I/O 合计", "Total I/O")
			case "function":
				name = label("业务组 ", "Group ") + html.EscapeString(row.Group)
			case "symbol":
				name = html.EscapeString(row.Symbol)
			}
			cells := []string{name}
			format := func(c *types.AnswerFrameMeasurementCell, delta bool) string {
				if c == nil {
					return "—"
				}
				ms := float64(c.TotalNS) / 1e6
				if business {
					if delta {
						return fmt.Sprintf("%+.3f ms", ms)
					}
					return fmt.Sprintf("%.3f ms", ms)
				}
				if delta {
					return fmt.Sprintf("%+d / %+.3f ms / %+.3f ms", c.Count, ms, float64(c.OverlapNS)/1e6)
				}
				return fmt.Sprintf("%d / %.3f ms / %.3f ms", c.Count, ms, float64(c.OverlapNS)/1e6)
			}
			for _, c := range row.Cells {
				cells = append(cells, format(c, false))
			}
			if m.Difference {
				cells = append(cells, format(row.Delta, true))
			}
			writeRow(cells)
			if row.Kind == "function" {
				counts := []string{label("调用次数（总计 / doFrame 前 / 与 doFrame 重叠 / doFrame 后）", "Calls (total / before / overlapping / after doFrame)")}
				hasCounts := false
				for _, c := range row.Cells {
					if c == nil || c.BusinessCalls == nil {
						counts = append(counts, "—")
						continue
					}
					hasCounts = true
					v := c.BusinessCalls
					counts = append(counts, fmt.Sprintf("%d / %d / %d / %d", v.Total, v.Before, v.Overlapping, v.After))
				}
				if hasCounts {
					if m.Difference {
						diff := "—"
						if row.Delta != nil && row.Delta.BusinessCalls != nil {
							v := row.Delta.BusinessCalls
							diff = fmt.Sprintf("%+d / %+d / %+d / %+d", v.Total, v.Before, v.Overlapping, v.After)
						}
						counts = append(counts, diff)
					}
					writeRow(counts)
				}
			}
			if row.Kind == types.WorkbenchIOIRQSleep || row.Kind == types.WorkbenchIOMarkedD {
				sources := []string{label("其中的唤醒线程", "Recorded waking threads")}
				if row.Kind == types.WorkbenchIOMarkedD {
					sources[0] = label("其中的等待函数", tracefence.RecordedWaitHeadEN + " callers")
				}
				hasSources := false
				for _, c := range row.Cells {
					var details []string
					if c != nil {
						for _, s := range c.Sources {
							details = append(details, fmt.Sprintf("%s (%d / %.3f ms)", html.EscapeString(s.Name), s.Count, float64(s.TotalNS)/1e6))
						}
					}
					if len(details) > 0 {
						hasSources = true
						sources = append(sources, strings.Join(details, ", "))
					} else {
						sources = append(sources, "—")
					}
				}
				if hasSources {
					if m.Difference {
						sources = append(sources, "—")
					}
					writeRow(sources)
				}
			}
		}
	}
	b.WriteByte('\n')
}
