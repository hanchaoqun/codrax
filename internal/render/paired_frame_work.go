package render

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Align work by participant and marker, never by numeric thread IDs or
// absolute timestamps across captures. A missing marker is not zero cost.
type frameCostPair struct {
	name         string
	base, target float64
	counts       [2]int
}

func (r frameCostPair) delta() float64 { return r.target - r.base }

type phaseWaitKey struct{ phase, kind, object, state string }
type pairedWaitCost struct {
	frameCostPair
	key   phaseWaitKey
	sides [2][]types.TracePhaseWait
}

func pairedPhaseWaits(base, target *types.TraceFrameJointAnalysis) []pairedWaitCost {
	groups := map[phaseWaitKey]*pairedWaitCost{}
	for side, f := range []*types.TraceFrameJointAnalysis{base, target} {
		for _, w := range f.PhaseWaits {
			key := phaseWaitKey{w.Phase, w.Kind, w.Object, w.State}
			row := groups[key]
			if row == nil {
				label := w.Object
				switch w.Kind {
				case "lock":
					label += " 竞争期间的"
				case "transact":
					label += " 调用期间的"
				case "render_wake":
					label = "由渲染线程唤醒的主线程"
				}
				switch w.State {
				case "s_sleep":
					label += "等待"
				case "d_sleep":
					label += " D 状态"
				case "io_wait":
					label += " I/O 等待"
				}
				row = &pairedWaitCost{key: key, frameCostPair: frameCostPair{name: label}}
				groups[key] = row
			}
			row.sides[side] = append(row.sides[side], w)
			row.counts[side]++
			ms := (w.Wait.EndTs - w.Wait.StartTs) * 1000
			if side == 0 {
				row.base += ms
			} else {
				row.target += ms
			}
		}
	}
	var rows []pairedWaitCost
	for _, row := range groups {
		if row.counts[0] > 0 && row.counts[1] > 0 {
			rows = append(rows, *row)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := math.Abs(rows[i].delta()), math.Abs(rows[j].delta())
		if a == b {
			return rows[i].key.phase+rows[i].name < rows[j].key.phase+rows[j].name
		}
		return a > b
	})
	return rows
}

func pairedOperations(base, target []types.TraceFrameOperation) []frameCostPair {
	ref := map[string]types.TraceFrameOperation{}
	for _, op := range base {
		ref[op.Kind] = op
	}
	var rows []frameCostPair
	for _, op := range target {
		b, ok := ref[op.Kind]
		if !ok || b.Within != op.Within {
			continue
		}
		switch op.Kind {
		case "draw", "flush commands", "flush layers", "drawLayer", "shader_cache_hit":
			continue
		}
		rows = append(rows, frameCostPair{frameWorkName(op.Kind), b.WallMs, op.WallMs, [2]int{b.Count, op.Count}})
	}
	sort.SliceStable(rows, func(i, j int) bool { return math.Abs(rows[i].delta()) > math.Abs(rows[j].delta()) })
	return rows
}

func writePairedCost(b *strings.Builder, r frameCostPair) {
	counts := "—"
	if r.counts[0] > 0 && r.counts[1] > 0 {
		counts = fmt.Sprintf("%d / %d", r.counts[1], r.counts[0])
	}
	fmt.Fprintf(b, "| %s | %.3f | %.3f | %+.3f | %s |\n", strings.ReplaceAll(r.name, "|", "\\|"), r.target, r.base, r.delta(), counts)
}

// RenderFrameCostDifference is shared by the comparison handoff and HTML.
// Only compare closed selected callbacks; a wider jank window stays separate.
func RenderFrameCostDifference(e *types.TraceFrameComparisonEvidence) string {
	if e == nil || e.Window == nil || e.Window.Delta == nil || *e.Window.Delta == 0 {
		return ""
	}
	base, target := e.BaselineJoint, e.CurrentJoint
	for _, f := range []*types.TraceFrameJointAnalysis{base, target} {
		if f == nil || f.RenderTask.EndTs <= f.RenderTask.StartTs || f.MainStatesNS == nil || f.MainStatesNS["unknown"] != 0 {
			return ""
		}
		start, end := f.Frame.Seconds()
		if start != f.AnalysisWindow.StartTs || end != f.AnalysisWindow.EndTs {
			return ""
		}
	}
	delta := float64(*e.Window.Delta) / 1e6
	main := pairedOperations(base.MainWork, target.MainWork)
	draw := pairedOperations(base.RenderWork, target.RenderWork)
	waits := pairedPhaseWaits(base, target)
	render := frameCostPair{name: "同帧渲染任务", base: (base.RenderTask.EndTs - base.RenderTask.StartTs) * 1000, target: (target.RenderTask.EndTs - target.RenderTask.StartTs) * 1000}
	var lead frameCostPair
	for _, r := range main {
		if r.delta()*delta > 0 {
			lead = r
			break
		}
	}
	if render.delta()*delta > 0 && math.Abs(render.delta()) > math.Abs(lead.delta()) {
		lead = render
	}
	for _, w := range waits {
		if w.key.phase == "" && w.key.kind != "render_wake" && w.delta()*delta > 0 && math.Abs(w.delta()) > math.Abs(lead.delta()) {
			lead = w.frameCostPair
		}
	}
	if lead.name == "" {
		return ""
	}
	direction, verb := "慢", "增加"
	if delta < 0 {
		direction, verb = "快", "减少"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "这两份 Trace 的主要差异是目标帧 %d 比基线帧 %d %s %.3f ms，%s耗时%s %.3f ms", target.Frame.ID, base.Frame.ID, direction, math.Abs(delta), lead.name, verb, math.Abs(lead.delta()))
	var focus []string
	var sleepDelta, identifiedSleep float64
	var identifiedLabels []string
	if lead.name == render.name {
		for _, r := range draw {
			if r.delta()*delta > 0 && math.Abs(r.delta()) >= 0.0005 {
				focus = append(focus, fmt.Sprintf("%s%s %.3f ms", r.name, verb, math.Abs(r.delta())))
			}
			if len(focus) == 2 {
				break
			}
		}
	} else {
		for _, cur := range target.MainWork {
			if frameWorkName(cur.Kind) != lead.name {
				continue
			}
			for _, ref := range base.MainWork {
				if ref.Kind != cur.Kind || ref.Within != cur.Within {
					continue
				}
				sleepDelta = cur.SleepMs - ref.SleepMs
				cpu := cur.RunningMs - ref.RunningMs
				if cpu*delta > 0 && math.Abs(cpu) > math.Abs(cur.SleepMs-ref.SleepMs)+math.Abs(cur.BlockedMs-ref.BlockedMs) {
					focus = append(focus, fmt.Sprintf("主线程实际运行时间%s %.3f ms", verb, math.Abs(cpu)))
				}
			}
		}
		for _, w := range waits {
			if frameWorkName(w.key.phase) == lead.name && w.delta()*delta > 0 && math.Abs(w.delta()) >= 0.0005 {
				label := w.name
				if w.key.kind == "transact" {
					if i := strings.LastIndex(label, "."); i >= 0 {
						label = label[i+1:]
					}
				}
				if w.key.state == "s_sleep" && sleepDelta*w.delta() > 0 {
					identifiedSleep += w.delta()
					identifiedLabels = append(identifiedLabels, strings.TrimSuffix(label, "期间的等待"))
				}
				focus = append(focus, fmt.Sprintf("%s%s %.3f ms", label, verb, math.Abs(w.delta())))
			}
			if len(focus) == 2 {
				break
			}
		}
	}
	if len(focus) > 0 {
		b.WriteString("，其中 " + strings.Join(focus, "，"))
	}
	b.WriteString("。\n\n")
	if e.SelectionGrade != "verified" {
		b.WriteString("两帧按相同阶段对照，画面内容是否等价尚未确认。\n\n")
	}
	const header = "| 工作或等待（ms） | 目标 | 基线 | 目标减基线 | 操作或等待段数（目标 / 基线） |\n|---|---:|---:|---:|---:|\n"
	b.WriteString("### 主线程工作与等待差异\n\n")
	if len(main) > 0 {
		for _, cur := range target.MainWork {
			if frameWorkName(cur.Kind) != main[0].name {
				continue
			}
			for _, ref := range base.MainWork {
				if cur.Kind != ref.Kind {
					continue
				}
				fmt.Fprintf(&b, "%s内，主线程运行时间从 %.3f ms 变为 %.3f ms（%+.3f ms），睡眠从 %.3f ms 变为 %.3f ms（%+.3f ms），D 状态（含 I/O）变化 %+.3f ms。\n\n", main[0].name, ref.RunningMs, cur.RunningMs, cur.RunningMs-ref.RunningMs, ref.SleepMs, cur.SleepMs, cur.SleepMs-ref.SleepMs, cur.BlockedMs-ref.BlockedMs)
			}
		}
	}
	if len(identifiedLabels) > 0 && math.Round(math.Abs(identifiedSleep)*1e6) <= math.Round(math.Abs(sleepDelta)*1e6) {
		fmt.Fprintf(&b, "%s期间的睡眠合计%s %.3f ms，占%s睡眠变化的 %.1f%%。\n\n", strings.Join(identifiedLabels, " 和 "), verb, math.Abs(identifiedSleep), lead.name, 100*identifiedSleep/sleepDelta)
	}
	b.WriteString(header)
	writePairedCost(&b, frameCostPair{name: "整帧", target: float64(target.Frame.EndNS-target.Frame.StartNS) / 1e6, base: float64(base.Frame.EndNS-base.Frame.StartNS) / 1e6})
	for _, r := range main[:min(4, len(main))] {
		writePairedCost(&b, r)
	}
	for _, w := range waits[:min(5, len(waits))] {
		r := w.frameCostPair
		if w.key.phase != "" {
			r.name = frameWorkName(w.key.phase) + "内 " + r.name
		}
		writePairedCost(&b, r)
	}
	b.WriteString("\n")
	for _, w := range waits[:min(5, len(waits))] {
		if w.key.phase != "" && w.key.kind != "render_wake" && w.delta()*delta > 0 && math.Abs(w.delta()) >= 0.1 {
			var longest [2]float64
			var markers [2]int
			for side, occurrences := range w.sides {
				seen := map[int]bool{}
				for _, row := range occurrences {
					if row.MarkerLine > 0 {
						seen[row.MarkerLine] = true
					}
					longest[side] = max(longest[side], (row.Wait.EndTs-row.Wait.StartTs)*1000)
				}
				markers[side] = len(seen)
			}
			fmt.Fprintf(&b, "%s内的 %s，", frameWorkName(w.key.phase), w.key.object)
			if markers[0] > 0 && markers[1] > 0 {
				if markers[0] == markers[1] {
					fmt.Fprintf(&b, "两侧各有 %d 个包含等待的打点，", markers[0])
				} else {
					fmt.Fprintf(&b, "包含等待的打点从 %d 个变为 %d 个，", markers[0], markers[1])
				}
			}
			fmt.Fprintf(&b, "等待段数为基线 %d 段、目标 %d 段，最长一段从 %.3f ms 变为 %.3f ms。", w.counts[0], w.counts[1], longest[0], longest[1])
			if markers[0] > 0 && markers[0] == markers[1] && w.counts[0] != w.counts[1] {
				b.WriteString("一次打点可以包含多段等待，段数变化不能说明竞争或调用次数变化。")
			}
			b.WriteString("\n\n")
		}
		for side, occurrences := range w.sides {
			type lockKey struct {
				tid         int
				comm        string
				owner, site string
			}
			totals := map[lockKey]float64{}
			var order []lockKey
			for _, occ := range occurrences {
				for _, lock := range occ.WakerLocks {
					site, _, _ := strings.Cut(lock.Site, "(")
					if i := strings.LastIndex(site, "."); i >= 0 {
						site = site[i+1:]
					}
					k := lockKey{occ.Waker.PID, occ.Waker.Comm, lock.Owner, site}
					if _, ok := totals[k]; !ok {
						order = append(order, k)
					}
					totals[k] += (lock.Span.EndTs - lock.Span.StartTs) * 1000
				}
			}
			for _, k := range order {
				site := ""
				if k.site != "" {
					site = "在执行 " + k.site + " 时"
				}
				fmt.Fprintf(&b, "%s的 %s 等待期间，唤醒线程 %s-%d %s竞争 %s 持有的锁，打点累计 %.3f ms。这段时间已包含在等待内，无法单凭唤醒事件认定全部等待都由该锁导致。\n\n", []string{"基线", "目标"}[side], w.key.object, k.comm, k.tid, site, k.owner, totals[k])
			}
		}
	}
	b.WriteString("### 同帧渲染线程的具体工作\n\n" + header)
	writePairedCost(&b, render)
	for _, r := range draw[:min(6, len(draw))] {
		writePairedCost(&b, r)
	}
	b.WriteString("\n")
	for _, r := range draw {
		if math.Abs(r.delta()) < 0.0005 {
			continue
		}
		if r.counts[0] > 0 && r.counts[0] == r.counts[1] {
			fmt.Fprintf(&b, "%s两侧均为 %d 次，平均每次耗时从基线的 %.3f ms 变为目标的 %.3f ms。", r.name, r.counts[0], r.base/float64(r.counts[0]), r.target/float64(r.counts[1]))
		} else if r.counts[0] > 0 && r.counts[1] > 0 {
			fmt.Fprintf(&b, "%s由 %d 次变为 %d 次，平均每次从 %.3f ms 变为 %.3f ms。", r.name, r.counts[0], r.counts[1], r.base/float64(r.counts[0]), r.target/float64(r.counts[1]))
		}
		break
	}
	for _, cur := range target.RenderWork {
		if cur.Kind != "shader_cache_hit" {
			continue
		}
		for _, ref := range base.RenderWork {
			if ref.Kind == cur.Kind && cur.Within == ref.Within && cur.Count > 0 && ref.Count > 0 {
				fmt.Fprintf(&b, "\n\n包含缓存命中的外层着色器处理从 %.3f ms 变为 %.3f ms（%+.3f ms），外层单次平均从 %.3f ms 变为 %.3f ms。缓存命中只是其中的子阶段，不能用外层时长推算编译耗时。\n\n", ref.WallMs, cur.WallMs, cur.WallMs-ref.WallMs, ref.WallMs/float64(ref.Count), cur.WallMs/float64(cur.Count))
			}
		}
	}
	b.WriteString("父子阶段、主线程睡眠与渲染运行可能重叠，差值不能累加。\n\n")
	return b.String()
}

func framePairAppendix(e *types.TraceFrameComparisonEvidence) string {
	var b strings.Builder
	for side, f := range []*types.TraceFrameJointAnalysis{e.CurrentJoint, e.BaselineJoint} {
		fmt.Fprintf(&b, "### %s帧 %d · 线程工作与等待明细\n\n", []string{"目标", "基线"}[side], f.Frame.ID)
		b.WriteString(frameWorkDetails(f, true))
		for _, w := range f.PhaseWaits {
			fmt.Fprintf(&b, "- %s %s %s，%.6f–%.6f 秒，%.3f ms（L%d–L%d）", frameWorkName(w.Phase), w.Object, w.State, w.Wait.StartTs, w.Wait.EndTs, (w.Wait.EndTs-w.Wait.StartTs)*1000, w.Wait.LineStart, w.Wait.LineEnd)
			if w.MarkerLine > 0 {
				fmt.Fprintf(&b, "，标记 L%d", w.MarkerLine)
			}
			if w.Waker.PID > 0 {
				fmt.Fprintf(&b, "，唤醒者 %s-%d", w.Waker.Comm, w.Waker.PID)
			}
			for _, lock := range w.WakerLocks {
				fmt.Fprintf(&b, "，该线程在 %s 竞争 %s 持有的锁 %.3f ms（L%d–L%d）", lock.Site, lock.Owner, (lock.Span.EndTs-lock.Span.StartTs)*1000, lock.Span.LineStart, lock.Span.LineEnd)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}
