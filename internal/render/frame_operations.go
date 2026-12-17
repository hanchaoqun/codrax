package render

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

var frameOperationNames = map[string]string{
	"draw": "绘制阶段", "measure": "视图测量", "layout": "布局", "inflate": "视图加载", "animation": "动画更新", "input": "输入处理", "Record View#draw()": "绘制指令录制",
	"flush commands": "绘制命令处理", "flush layers": "图层处理", "drawLayer": "图层绘制", "FillRectOp": "矩形填充", "GrFillRectOp": "矩形填充",
	"Clear": "清除绘制区域", "AtlasTextOp": "文字绘制", "CircularRRectOp": "圆角矩形绘制", "CircleOp": "圆形绘制", "TextureOp": "纹理绘制",
	"DrawPathOp": "路径绘制", "PathOp": "路径绘制", "DrawVerticesOp": "顶点绘制", "eglSwapBuffersWithDamageKHR": "图形缓冲区交换",
	"shader_cache_hit": "着色器处理（含缓存命中）", "cache_hit": "着色器缓存命中路径", "shader_cache_miss": "着色器缓存未命中路径",
	"driver_compile_shader": "驱动着色器编译", "shader_compile": "着色器处理（缓存结果未知）",
}

func frameWorkName(kind string) string {
	if label := frameOperationNames[kind]; label != "" {
		return label
	}
	if label := types.TraceSemanticWorkLabel(kind, true); label != "" {
		return label
	}
	return kind
}

// FrameWorkOpening elects measured work when it outweighs competing off-CPU time.
// A broad callback, a wakeup edge or a ranked saving cannot establish this.
func FrameWorkOpening(f *types.TraceFrameJointAnalysis) string {
	opening, _ := frameWorkLead(f)
	return opening
}

func frameWorkLead(f *types.TraceFrameJointAnalysis) (string, *types.TraceFrameOperation) {
	if f == nil || f.MainStatesNS["unknown"] != 0 {
		return "", nil
	}
	start, end := f.Frame.Seconds()
	if start != f.AnalysisWindow.StartTs || end != f.AnalysisWindow.EndTs {
		return "", nil
	}
	frameMs := float64(f.Frame.EndNS-f.Frame.StartNS) / 1e6
	var lead types.TraceFrameOperation
	var thread string
	for side, ops := range [][]types.TraceFrameOperation{f.MainWork, f.RenderWork} {
		for _, op := range ops {
			if op.Kind == "draw" || op.Kind == "cache_hit" || op.Kind == "flush commands" || op.Kind == "flush layers" || op.Kind == "drawLayer" {
				continue
			}
			if side == 1 && (f.RenderTask.StartTs < start || f.RenderTask.EndTs > end) {
				continue
			}
			if op.RunningMs > lead.RunningMs {
				lead = op
				thread = []string{"主线程", "渲染线程"}[side]
			}
		}
	}
	if lead.RunningMs <= float64(f.ImpactThresholdNS)/1e6 || lead.RunningMs*2 <= lead.WallMs {
		return "", nil
	}
	mainCPU := float64(f.MainStatesNS["running"]) / 1e6
	if thread == "主线程" && lead.RunningMs <= max(frameMs-mainCPU, mainCPU-lead.RunningMs, float64(f.RenderStatesNS["running"])/1e6) {
		return "", nil
	}
	if thread == "渲染线程" && lead.RunningMs <= max(mainCPU, frameMs-float64(f.DelegatedSleepNS)/1e6-mainCPU) {
		return "", nil
	}
	var main *types.TraceFrameOperation
	if thread == "主线程" {
		main = &lead
	}
	return fmt.Sprintf("这帧的主要问题是%s%s耗时过长，累计 %.3f ms，占整帧 %.3f ms 的 %.2f%%。\n\n", thread, frameWorkName(lead.Kind), lead.WallMs, frameMs, lead.WallMs*100/frameMs), main
}

func frameWorkDetails(f *types.TraceFrameJointAnalysis, zh bool) string {
	var b strings.Builder
	if !zh {
		fmt.Fprintf(&b, "Same-frame DrawFrames task: %.3f ms. Concrete drawing work ordered by measured elapsed time (exclude parent phases, shaders and submission):", (f.RenderTask.EndTs-f.RenderTask.StartTs)*1000)
		for _, op := range f.RenderWork {
			if frameDrawOperation(op.Kind) {
				fmt.Fprintf(&b, " %s (%s) %.3f ms", op.Kind, frameWorkName(op.Kind), op.WallMs)
				if op.Kind == "texture_upload" && op.WallMs > 0 {
					fmt.Fprintf(&b, " [%d uploads, longest %.2f%% of upload time; other sizes and UI objects unspecified]", op.Count, (op.Example.EndTs-op.Example.StartTs)*100000/op.WallMs)
				}
			}
		}
		b.WriteString("\n")
	}
	for side, ops := range [][]types.TraceFrameOperation{f.MainWork, f.RenderWork} {
		if len(ops) == 0 {
			continue
		}
		if zh {
			fmt.Fprintf(&b, "### %s\n\n", []string{"主线程工作", "同帧渲染任务"}[side])
			if side == 1 {
				fmt.Fprintf(&b, "渲染线程 %d 执行帧 %d 的绘制任务，历时 %.3f ms。下表包含准备和提交阶段。\n\n", f.RenderTID, f.Frame.ID, (f.RenderTask.EndTs-f.RenderTask.StartTs)*1000)
			}
			b.WriteString("| 工作 | 次数 | 累计耗时 | CPU 运行 | 最长单次与 Trace 行号 |\n|---|---:|---:|---:|---|\n")
		}
		for _, op := range ops {
			ex := op.Example
			if !zh {
				self := "unavailable"
				if side == 0 {
					self = fmt.Sprintf("%.3f", op.SelfRunningMs)
				}
				fmt.Fprintf(&b, "- %s tid=%d %s count=%d wall=%.3fms running=%.3fms self_cpu_ms=%s within=%q largest=%s %.3fms time_s=[%.9f,%.9f) lines=L%d–L%d\n", []string{"main", "renderer"}[side], []int{f.Frame.TID, f.RenderTID}[side], op.Kind, op.Count, op.WallMs, op.RunningMs, self, op.Within, op.Largest, (ex.EndTs-ex.StartTs)*1000, ex.StartTs, ex.EndTs, ex.LineStart, ex.LineEnd)
				continue
			}
			label := frameWorkName(op.Kind)
			if op.Kind == "texture_upload" {
				label += "（单次最久 " + strings.ReplaceAll(op.Largest, "|", "\\|") + "）"
			}
			fmt.Fprintf(&b, "| %s | %d | %.3f ms | %.3f ms | %s %.3f ms，%.6f–%.6f 秒，L%d–%d |\n", frameWorkName(op.Kind), op.Count, op.WallMs, op.RunningMs, strings.NewReplacer("|", "\\|", "\n", " ").Replace(op.Largest), (ex.EndTs-ex.StartTs)*1000, ex.StartTs, ex.EndTs, ex.LineStart, ex.LineEnd)
		}
		b.WriteString("\n")
		for _, op := range ops {
			if side == 0 && op.Kind == ops[0].Kind && op.SelfRunningMs > 0 && op.RunningMs > op.SelfRunningMs && zh {
				fmt.Fprintf(&b, "%s期间主线程实际运行 %.3f ms，扣除子阶段后自身仍占用 %.3f ms CPU 时间。", frameWorkName(op.Kind), op.RunningMs, op.SelfRunningMs)
				if op.SelfRunningMs > op.WallMs/2 {
					fmt.Fprintf(&b, "主要开销来自%s自身的计算。", frameWorkName(op.Kind))
				}
				b.WriteString("\n\n")
			}
			if op.Kind == "shader_cache_hit" {
				if zh {
					fmt.Fprintf(&b, "%d 段着色器处理共 %.3f ms，均有缓存命中证据。", op.Count, op.WallMs)
					for _, child := range ops {
						if child.Kind == "cache_hit" {
							fmt.Fprintf(&b, "其中缓存命中路径占 %.3f ms。", child.WallMs)
						}
					}
					b.WriteString("外层时长包含缓存访问，不能全部计作编译。\n\n")
				} else {
					b.WriteString("The shader_cache_hit wrappers include cache lookup. Never attribute their duration to compilation. Only report separately observed driver_compile_shader work as driver compilation.\n")
				}
			}
		}
	}
	if b.Len() > 0 && zh {
		b.WriteString("同类区间已去重。父子操作可能嵌套，表中各行不能直接相加。\n\n")
	}
	return b.String()
}

// A source line pair sometimes appears as the fractional part of two
// timestamps. Only rewrite a pair bound to the same measured span.
var lineTimePair = regexp.MustCompile(`(\d+)\.(\d+)\s*[-–—~至]\s*(\d+)\.(\d+)`)

func frameTimeCorrections(f *types.TraceFrameJointAnalysis) func(string) string {
	times := map[string]string{}
	add := func(ex types.ObservationSpan) {
		if ex.LineStart > 0 && ex.LineEnd > ex.LineStart {
			key := fmt.Sprintf("%d.%d-%d.%d", int64(ex.StartTs), ex.LineStart, int64(ex.EndTs), ex.LineEnd)
			times[key] = fmt.Sprintf("%.6f–%.6f", ex.StartTs, ex.EndTs)
		}
	}
	add(f.RenderTask)
	for _, ops := range [][]types.TraceFrameOperation{f.MainWork, f.RenderWork} {
		for _, op := range ops {
			add(op.Example)
		}
	}
	return func(s string) string {
		return lineTimePair.ReplaceAllStringFunc(s, func(pair string) string {
			m := lineTimePair.FindStringSubmatch(pair)
			if t, ok := times[m[1]+"."+m[2]+"-"+m[3]+"."+m[4]]; ok {
				return t
			}
			return pair
		})
	}
}

func frameTimedBlock(blk types.AnswerBlock, correct func(string) string) types.AnswerBlock {
	blk.Title, blk.Text = correct(blk.Title), correct(blk.Text)
	blk.Items = slices.Clone(blk.Items)
	for i := range blk.Items {
		it := &blk.Items[i]
		it.Label, it.Text = correct(it.Label), correct(it.Text)
		it.Cells = slices.Clone(it.Cells)
		for j, c := range it.Cells {
			it.Cells[j] = correct(c)
		}
	}
	return blk
}

func frameDrawOperation(kind string) bool {
	return strings.HasSuffix(kind, "Op") || kind == "Clear" || kind == "texture_upload"
}

func frameDrawTable(f *types.TraceFrameJointAnalysis) string {
	var b strings.Builder
	for _, op := range f.RenderWork {
		if !frameDrawOperation(op.Kind) {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("| 绘制工作 | 次数 | 累计耗时 | 最长单次 |\n|---|---:|---:|---:|\n")
		}
		label := frameWorkName(op.Kind)
		if op.Kind == "texture_upload" {
			label += "（单次最久 " + strings.ReplaceAll(op.Largest, "|", "\\|") + "）"
		}
		fmt.Fprintf(&b, "| %s | %d | %.3f ms | %.3f ms |\n", label, op.Count, op.WallMs, (op.Example.EndTs-op.Example.StartTs)*1000)
	}
	if b.Len() > 0 {
		b.WriteString("\n仅计有正时长的操作，覆盖同帧渲染任务（含准备阶段）。嵌套操作与所属阶段不能重复相加。\n\n")
	}
	return b.String()
}

// Hit markers are collected only under wrappers with a verified hit.
// The driver group has its own denominator and never defines the remainder.
func frameCacheAccount(ops []types.TraceFrameOperation) string {
	var wrappers, hits, driver types.TraceFrameOperation
	for _, op := range ops {
		switch op.Kind {
		case "shader_cache_hit":
			wrappers = op
		case "cache_hit":
			hits = op
		case "driver_compile_shader":
			driver = op
		}
	}
	if wrappers.Count == 0 || hits.Count == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("### 着色器处理与缓存命中\n\n")
	fmt.Fprintf(&b, "%d 段带有缓存命中记录的 shader_compile 共 %.3f ms，其中 cache_hit 占 %.3f ms。", wrappers.Count, wrappers.WallMs, hits.WallMs)
	if left := wrappers.WallMs - hits.WallMs; left >= 0.0005 {
		fmt.Fprintf(&b, "余下 %.3f ms 的具体用途无法仅凭外层标记确定。", left)
	}
	if driver.Count > 0 {
		fmt.Fprintf(&b, "驱动编译按 driver_compile_shader 单独统计，共 %d 次、%.3f ms。", driver.Count, driver.WallMs)
	}
	b.WriteString("\n\n")
	return b.String()
}

func frameRenderPhases(f *types.TraceFrameJointAnalysis) string {
	if f.RenderTask.EndTs <= f.RenderTask.StartTs {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "渲染线程 %d 处理同帧 DrawFrames %d 用时 %.3f ms", f.RenderTID, f.Frame.ID, (f.RenderTask.EndTs-f.RenderTask.StartTs)*1000)
	for _, op := range f.RenderWork {
		switch op.Kind {
		case "draw", "flush commands", "flush layers":
			fmt.Fprintf(&b, "，%s %.3f ms", frameWorkName(op.Kind), op.WallMs)
		}
	}
	b.WriteString("。\n\n")
	return b.String()
}

// Causality projection can remove the whole clause containing the wakeup.
// Restore only directly measured facts, never the discarded dependency.
func frameWaitNarrative(f *types.TraceFrameJointAnalysis, d *types.TraceBlockingDiagnosis, prose string) string {
	if d == nil || len(d.Waits) == 0 {
		return prose
	}
	w := d.Waits[0]
	peer := w.Peer
	if peer == nil || w.Waker.PID != f.RenderTID || peer.Thread.PID != w.Waker.PID || w.Lock != nil || w.Binder != nil {
		return prose
	}
	ms := (w.Wait.EndTs - w.Wait.StartTs) * 1000
	if strings.Contains(prose, fmt.Sprintf("%.3f", ms)) && strings.Contains(prose, fmt.Sprintf("%.3f", peer.RunningMs)) && strings.Contains(prose, fmt.Sprintf("%.3f", peer.MarkedRunningMs)) {
		return prose
	}
	return fmt.Sprintf("### 主线程等待与唤醒\n\n主线程在 %.6f–%.6f 秒等待 %.3f ms，随后由渲染线程 %d 唤醒。同期渲染线程运行 %.3f ms，其中 %.3f ms 有执行打点覆盖。Trace 未将等待入口与渲染完成动作关联，无法确定这段等待中有多少由绘制引起。\n\n", w.Wait.StartTs, w.Wait.EndTs, ms, w.Waker.PID, peer.RunningMs, peer.MarkedRunningMs)
}

// Section IDs are model-authored. When they vary, match the section to
// measured work by operation name and cost, never by its position.
func frameProseSlot(blk types.AnswerBlock, f *types.TraceFrameJointAnalysis, d *types.TraceBlockingDiagnosis) string {
	switch blk.ID {
	case "frame-main", "frame-render", "frame-cache", "frame-wait":
		return blk.ID
	}
	text := blk.Title + " " + blk.Text
	if d != nil && len(d.Waits) > 0 {
		w := d.Waits[0].Wait
		if strings.Contains(text, fmt.Sprintf("%.3f", (w.EndTs-w.StartTs)*1000)) && (strings.Contains(blk.Title, "等待") || strings.Contains(blk.Title, "唤醒") || strings.Contains(blk.Title, "睡眠")) {
			return "frame-wait"
		}
	}
	// A section may start with a nested main operation before explaining
	// concrete drawing work. Prefer the latter over a duplicate main section.
	for _, op := range f.RenderWork {
		if frameDrawOperation(op.Kind) && frameOperationMention(text, op) {
			return "frame-render"
		}
	}
	for _, op := range f.MainWork {
		if frameOperationMention(text, op) {
			return "frame-main"
		}
	}
	return ""
}

func frameOperationMention(text string, op types.TraceFrameOperation) bool {
	return (strings.Contains(text, frameWorkName(op.Kind)) || strings.Contains(text, op.Kind)) && strings.Contains(text, fmt.Sprintf("%.3f", op.WallMs))
}

// Keep the model's interpretation of measured work. Put state inventories,
// secondary mechanisms and their citations in the evidence chapter.
func frameWorkProse(slot, text string) (string, string) {
	var focus, other strings.Builder
	for _, sentence := range strings.SplitAfter(text, "。") {
		if sentence == "" {
			continue
		}
		switch {
		case strings.Contains(sentence, "shader_compile") || strings.Contains(sentence, "着色器") || strings.Contains(sentence, "cache_hit"):
			other.WriteString(sentence)
		case slot == "frame-main" && strings.Contains(sentence, "可运行") && strings.Contains(sentence, "不可中断") && !strings.Contains(sentence, "自身运行"):
			other.WriteString(sentence)
		default:
			focus.WriteString(sentence)
		}
	}
	return focus.String(), other.String()
}

func frameDrawFindings(f *types.TraceFrameJointAnalysis, prose string) string {
	var top []string
	var upload string
	for _, op := range f.RenderWork {
		if !frameDrawOperation(op.Kind) {
			continue
		}
		if len(top) < 2 {
			top = append(top, fmt.Sprintf("%s %.3f ms", frameWorkName(op.Kind), op.WallMs))
		}
		if op.Kind == "texture_upload" && op.WallMs > 0 && !strings.Contains(prose, fmt.Sprintf("%.3f", (op.Example.EndTs-op.Example.StartTs)*1000)) {
			upload = fmt.Sprintf("%d 次纹理上传中，单次最久的是 %s，耗时 %.3f ms，占上传总耗时 %.2f%%。仅凭尺寸无法确定对应的界面对象。", op.Count, op.Largest, (op.Example.EndTs-op.Example.StartTs)*1000, (op.Example.EndTs-op.Example.StartTs)*100000/op.WallMs)
		}
	}
	if len(top) == 0 {
		return prose
	}
	if prose == "" {
		prose = "### 同帧渲染工作\n\n可识别的具体绘制操作中，耗时居前的是" + strings.Join(top, "、") + "。\n\n"
	}
	if upload != "" {
		prose += upload + "\n\n"
	}
	return prose
}
