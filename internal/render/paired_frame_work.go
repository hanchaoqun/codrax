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
	present      [2]bool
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
			row.present[side] = true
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
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := math.Abs(rows[i].delta()), math.Abs(rows[j].delta())
		if a == b {
			return rows[i].key.phase+"\x00"+rows[i].name+"\x00"+rows[i].key.kind < rows[j].key.phase+"\x00"+rows[j].name+"\x00"+rows[j].key.kind
		}
		return a > b
	})
	return rows
}

func pairedOperations(base, target []types.TraceFrameOperation) []frameCostPair {
	type key struct{ kind, within string }
	index := make(map[key]int)
	var rows []frameCostPair
	for side, ops := range [][]types.TraceFrameOperation{base, target} {
		for _, op := range ops {
			k := key{op.Kind, op.Within}
			i, ok := index[k]
			if !ok {
				name := frameWorkName(op.Kind)
				if op.Within != "" {
					name = frameWorkName(op.Within) + "内 " + name
				}
				i = len(rows)
				index[k] = i
				rows = append(rows, frameCostPair{name: name})
			}
			r := &rows[i]
			r.present[side] = true
			r.counts[side] = op.Count
			if side == 0 {
				r.base = op.WallMs
			} else {
				r.target = op.WallMs
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return math.Abs(rows[i].delta()) > math.Abs(rows[j].delta()) })
	return rows
}

func (r frameCostPair) matched() bool { return r.present[0] && r.present[1] }

func writePairedCost(b *strings.Builder, r frameCostPair) {
	if !r.matched() {
		cells := [2]string{"未观测", "未观测"}
		for i, ms := range []float64{r.base, r.target} {
			if r.present[i] {
				cells[i] = fmt.Sprintf("%.3f（%d 次）", ms, r.counts[i])
			}
		}
		fmt.Fprintf(b, "| %s | %s | %s | — | 单侧观测 |\n", strings.ReplaceAll(r.name, "|", "\\|"), cells[1], cells[0])
		return
	}
	counts := "—"
	if r.counts[0] > 0 && r.counts[1] > 0 {
		counts = fmt.Sprintf("%d / %d", r.counts[1], r.counts[0])
	}
	fmt.Fprintf(b, "| %s | %.3f | %.3f | %+.3f | %s |\n", strings.ReplaceAll(r.name, "|", "\\|"), r.target, r.base, r.delta(), counts)
}

func closedFramePair(e *types.TraceFrameComparisonEvidence) bool {
	if e == nil || e.Window == nil || e.Window.Delta == nil {
		return false
	}
	base, target := e.BaselineJoint, e.CurrentJoint
	for _, f := range []*types.TraceFrameJointAnalysis{base, target} {
		if f == nil || f.RenderTask.EndTs <= f.RenderTask.StartTs || f.MainStatesNS == nil || f.MainStatesNS["unknown"] != 0 {
			return false
		}
		start, end := f.Frame.Seconds()
		if start != f.AnalysisWindow.StartTs || end != f.AnalysisWindow.EndTs {
			return false
		}
	}
	return true
}

// FrameMetricReferences binds each signed delta to its scope. A phase is the
// union of its occurrences, not the longest call or the entire callback.
func FrameMetricReferences(e *types.TraceFrameComparisonEvidence) map[string]string {
	if !closedFramePair(e) {
		return nil
	}
	base, target := e.BaselineJoint, e.CurrentJoint
	refs := map[string]string{}
	add := func(key, label string, delta float64) {
		refs["[[metric:"+key+"]]"] = fmt.Sprintf("%s%+.3f ms", label, delta)
	}
	add("frame.wall", "整帧耗时", float64(*e.Window.Delta)/1e6)
	for key, label := range map[string]string{"running": "运行", "s_sleep": "睡眠", "runnable": "就绪等待", "d_sleep": "非 I/O 不可中断等待", "io_wait": "I/O 等待"} {
		a, okA := base.MainStatesNS[key]
		b, okB := target.MainStatesNS[key]
		if okA && okB {
			add("frame."+key, "整帧主线程"+label, float64(b-a)/1e6)
		}
	}
	for _, cur := range target.MainWork {
		for _, ref := range base.MainWork {
			if cur.Kind != ref.Kind || cur.Within != ref.Within {
				continue
			}
			name := frameWorkName(cur.Kind)
			if cur.Within != "" {
				name = frameWorkName(cur.Within) + "内" + name
			}
			key := "phase." + cur.Within + "/" + cur.Kind + "."
			add(key+"wall", name+"累计耗时", cur.WallMs-ref.WallMs)
			add(key+"running", name+"内主线程运行", cur.RunningMs-ref.RunningMs)
			add(key+"s_sleep", name+"内主线程睡眠", cur.SleepMs-ref.SleepMs)
			add(key+"blocked", name+"内主线程 D 状态（含 I/O）", cur.BlockedMs-ref.BlockedMs)
		}
	}
	return refs
}

// RenderFrameCostDifference is shared by the comparison handoff and HTML.
// Only compare closed selected callbacks; a wider jank window stays separate.
func RenderFrameCostDifference(e *types.TraceFrameComparisonEvidence) string {
	if !closedFramePair(e) {
		return ""
	}
	base, target := e.BaselineJoint, e.CurrentJoint
	main := pairedOperations(base.MainWork, target.MainWork)
	draw := pairedOperations(base.RenderWork, target.RenderWork)
	waits := pairedPhaseWaits(base, target)
	render := frameCostPair{present: [2]bool{true, true}, name: "同帧渲染任务", base: (base.RenderTask.EndTs - base.RenderTask.StartTs) * 1000, target: (target.RenderTask.EndTs - target.RenderTask.StartTs) * 1000}
	var b strings.Builder
	b.WriteString("单侧观测只说明该侧存在记录，另一侧可能缺少覆盖或范围不同，不能按零计算差值。各项按差异或单侧时长排列，不代表因果顺序。\n\n")
	if e.SelectionGrade != "verified" {
		b.WriteString("两帧按相同阶段对照，画面内容是否等价尚未确认。\n\n")
	}
	const header = "| 工作或等待（ms） | 目标 | 基线 | 目标减基线 | 操作或等待段数（目标 / 基线） |\n|---|---:|---:|---:|---:|\n"
	b.WriteString("### 主线程工作与等待差异\n\n")
	for _, cur := range target.MainWork {
		for _, ref := range base.MainWork {
			if cur.Kind != ref.Kind || cur.Within != ref.Within {
				continue
			}
			fmt.Fprintf(&b, "%s内，主线程运行时间从 %.3f ms 变为 %.3f ms（%+.3f ms），睡眠从 %.3f ms 变为 %.3f ms（%+.3f ms），D 状态（含 I/O）变化 %+.3f ms。\n\n", frameWorkName(cur.Kind), ref.RunningMs, cur.RunningMs, cur.RunningMs-ref.RunningMs, ref.SleepMs, cur.SleepMs, cur.SleepMs-ref.SleepMs, cur.BlockedMs-ref.BlockedMs)
		}
	}
	b.WriteString(header)
	writePairedCost(&b, frameCostPair{present: [2]bool{true, true}, name: "整帧", target: float64(target.Frame.EndNS-target.Frame.StartNS) / 1e6, base: float64(base.Frame.EndNS-base.Frame.StartNS) / 1e6})
	for _, r := range main {
		writePairedCost(&b, r)
	}
	for _, w := range waits {
		r := w.frameCostPair
		if w.key.phase != "" {
			r.name = frameWorkName(w.key.phase) + "内 " + r.name
		}
		writePairedCost(&b, r)
	}
	b.WriteString("\n")
	for _, w := range waits {
		if w.matched() && w.key.phase != "" && w.key.kind != "render_wake" && math.Abs(w.delta()) >= 0.1 {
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

	}
	b.WriteString("### 同帧渲染线程的具体工作\n\n" + header)
	writePairedCost(&b, render)
	for _, r := range draw {
		writePairedCost(&b, r)
	}
	b.WriteString("\n")
	for _, r := range draw {
		if !r.matched() || math.Abs(r.delta()) < 0.0005 {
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
