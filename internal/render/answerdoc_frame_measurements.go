package render

import (
	"fmt"
	"html"
	"strings"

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
		fmt.Fprintf(b, "- %s · TID %d · %s %.3f ms [%.9f, %.9f) s · doFrame %.3f ms [%.9f, %.9f) s\n",
			title, scope.Frame.TID, label("统计窗", "measurement window"), float64(scope.Window.EndNS-scope.Window.StartNS)/1e6, float64(scope.Window.StartNS)/1e9, float64(scope.Window.EndNS)/1e9,
			float64(scope.Frame.EndNS-scope.Frame.StartNS)/1e6, float64(scope.Frame.StartNS)/1e9, float64(scope.Frame.EndNS)/1e9)
		if jank := scope.JankEvent; jank != nil {
			fmt.Fprintf(b, "  - %s `jank_event_sync` · TID %d · L%d · `jank_frames=%d` · [%.9f, %.9f) s · %.6f ms\n",
				label("卡顿记录", "Recorded jank"), scope.Frame.TID, jank.Line, jank.Frames, float64(jank.StartNS)/1e9, float64(jank.EndNS)/1e9, float64(jank.EndNS-jank.StartNS)/1e6)
		}
		if scope.ClosedRunningNS != nil {
			fmt.Fprintf(b, "  - %s %.3f ms\n", label("doFrame 闭区间内主线程 CPU 运行", "Main-thread CPU running within the closed doFrame"), float64(*scope.ClosedRunningNS)/1e6)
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
				counts := []string{label("调用次数（总计 / 帧前 / 与帧重叠 / 帧后）", "Calls (total / before / overlapping / after doFrame)")}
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
					sources[0] = label("其中的等待函数", "Recorded wait callers")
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
