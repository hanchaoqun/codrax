package render

import (
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hanchaoqun/codrax/internal/mermaidcompat"
	"github.com/hanchaoqun/codrax/internal/types"
)

// RenderAnswerDocument renders an AnswerDocumentV2 (block-only
// carrier) into the user-visible markdown string. B5 落地. The
// renderer iterates blocks in declared order; each block kind has a
// dedicated helper. Citations + Snippets blocks render after the
// main blocks, mirroring V1's RenderAnswerDocument tail.
//
// Per docs/migration/block_only_carrier.md §5.5 design:
//   - NO shape switch — the renderer never reads doc.Shape (V2 has
//     none); it dispatches on per-block Kind.
//   - The renderer NEVER writes to the document — output is the
//     final string only. Per the feedback_no_system_backfill_to_user
//     _panel red line, we cannot mutate doc.Blocks even to upgrade
//     missing block IDs.
//   - Caveat / surface_role / claim_uses are read for display
//     decoration but never modified.
func RenderAnswerDocument(doc *types.AnswerDocumentV2, lang string) string {
	return RenderAnswerDocumentSurfaces(doc, lang).Answer
}

// RenderAnswerDocumentSurfaces captures ownership while rendering, without
// changing the customer answer. Primary excludes system-owned blocks and the
// citation/snippet appendix; Principal also retains that document appendix.
// Unattributed document-level caveats/role disclosures can mix model and system
// additions, so neither surface can use them as proof of model explanation.
// Neither surface includes recovered attachments or last-mile supplements.
func RenderAnswerDocumentSurfaces(doc *types.AnswerDocumentV2, lang string) types.AnswerRenderedSurfaces {
	if doc == nil {
		return types.AnswerRenderedSurfaces{}
	}
	docLang := normalizeAnswerDocLang(lang)
	structuredDiagramBodies := answerDocumentStructuredDiagramBodyKeys(doc)
	duplicatedSectionItems := answerDocumentDuplicatedSectionItemBlocks(doc)
	nativeDataReuse := answerDocumentNativeDataReuse(doc)
	var b strings.Builder
	var primary strings.Builder

	frameDifference := renderTraceFrameOpening(doc.VerifiedTraceComparison, doc.Blocks, docLang)
	var pairBody string
	if docLang == answerDocLangZH {
		if pair := RenderFrameCostDifference(doc.VerifiedTraceComparison); pair != "" {
			frameDifference, pairBody, _ = strings.Cut(pair, "\n\n")
			frameDifference += "\n\n"
		}
	}
	var workOpening, workDetails string
	var mainLead *types.TraceFrameOperation
	var correctTime func(string) string
	var narrative map[string]string
	var cacheAccount string
	if f := doc.VerifiedFrameJoint; doc.VerifiedTraceComparison == nil && f != nil {
		correctTime = frameTimeCorrections(f)
		if docLang == answerDocLangZH {
			workOpening, mainLead = frameWorkLead(f)
			workDetails = frameWorkDetails(f, true)
			if workOpening != "" {
				narrative = map[string]string{}
				cacheAccount = frameCacheAccount(f.RenderWork)
				b.WriteString(workOpening)
			}
		}
	}
	var appendix strings.Builder
	b.WriteString(frameDifference)
	renderAnswerDocV2ExactResolution(&primary, doc.ExactResolution, docLang)
	b.WriteString(primary.String())
	renderedScopeDisclosures := map[types.ScopeDisclosureKind]bool{}
	var renderedConceptualReceipts []*types.AnswerConceptualTerminalResolutionReceipt
	comparison := types.TraceComparisonReport{VerifiedEvidence: doc.VerifiedTraceComparison}
	var frameTraceDetails strings.Builder
	var blockingDetails strings.Builder
	blockingDetails.WriteString(RenderTraceBlockingDiagnosis(doc.VerifiedFrameBlocking, lang, ""))
	if doc.VerifiedTraceComparison != nil {
		renderTraceLockWorkLead(&blockingDetails, doc.VerifiedTraceComparison.LockWork, docLang)
		for _, side := range doc.VerifiedTraceComparison.WaitEvidence {
			role := side.Side
			if docLang == answerDocLangZH {
				if role == "baseline" {
					role = "基线"
				} else if role == "current" {
					role = "目标"
				}
			}
			blockingDetails.WriteString(RenderTraceBlockingDiagnosis(side.Wait.Diagnosis, lang, role+" "+filepath.Base(side.Source)))
		}
	}
	for index, blk := range doc.Blocks {
		authored := blk.SystemGeneratedKind == types.AnswerSystemGeneratedBlockUnknown
		if authored && correctTime != nil {
			blk = frameTimedBlock(blk, correctTime)
		}
		if narrative != nil && authored && blk.Kind == types.BlockSummary {
			// The measured opening is authoritative.
			blk.Text, blk.Title = "", ""
		}
		if pairBody != "" && authored && blk.Kind == types.BlockSummary {
			_, blk.Text, _ = strings.Cut(strings.TrimSpace(blk.Text), "\n\n")
			blk.Title = ""
		} else if frameDifference != "" && blk.Kind == types.BlockSummary && strings.HasPrefix(strings.TrimSpace(blk.Text), "这两份 Trace 的主要差异是") {
			// The verified delta owns the opening. Keep any later model prose.
			_, blk.Text, _ = strings.Cut(strings.TrimSpace(blk.Text), "\n\n")
		}
		if doc.HideFrameIntakeReview && blk.SystemGeneratedKind == types.AnswerSystemGeneratedBlockUnknown {
			var show bool
			blk, show = publicFrameAnswerBlock(blk)
			if !show {
				continue
			}
		}
		section := &b
		var prose strings.Builder
		slot := blk.ID
		if pairBody != "" {
			slot = strings.ReplaceAll(slot, "_", "-")
			section = &appendix
			if authored && blk.Kind == types.BlockSection && (slot == "pair-cause" || slot == "pair-offset") {
				section = &prose
			}
		}
		if narrative != nil {
			section = &appendix
			if authored && blk.Kind == types.BlockSection {
				slot = frameProseSlot(blk, doc.VerifiedFrameJoint, doc.VerifiedFrameBlocking)
				if narrative[slot] == "" {
					switch slot {
					case "frame-main", "frame-render", "frame-wait":
						section = &prose
						if slot == "frame-wait" {
							blk.Title = "主线程等待与唤醒"
						}
					case "frame-cache":
						if cacheAccount == "" {
							section = &prose
						}
					}
				}
			}
		}
		if (doc.FrameMeasurements != nil || workOpening != "") && (blk.SystemGeneratedKind.IsRuntimeTraceSupplement() ||
			blk.SystemGeneratedKind == types.AnswerSystemGeneratedNativeFacts) {
			section = &frameTraceDetails
		}
		start := section.Len()
		blk = stripDuplicateStructuredDiagramFencesFromBlock(blk, structuredDiagramBodies)
		if duplicatedSectionItems[strings.TrimSpace(blk.ID)] {
			blk.Items = nil
		}
		if section == &prose && blk.RuntimeWorkRelation != nil {
			renderV2RuntimeWorkRelationReceipt(&appendix, blk, docLang)
			blk.RuntimeWorkRelation = nil
		}
		if section == &prose && blk.Text != "" {
			// Keep the diagnosis readable while retaining the supporting prose,
			// claim items and references in the same document.
			lead, detail, _ := strings.Cut(strings.TrimSpace(blk.Text), "\n\n")
			if slot == "frame-main" || slot == "frame-render" {
				focus, other := frameWorkProse(slot, lead)
				if focus != "" {
					lead = focus
					if other != "" {
						detail = strings.TrimSpace(other + "\n\n" + detail)
					}
				}
			}
			if detail != "" || len(blk.Items) > 0 {
				extra := blk
				extra.Text = detail
				renderV2BlockSection(&appendix, extra, doc, docLang)
			}
			blk.Text, blk.Items = lead, nil
		}
		renderAnswerDocV2BlockWithNativeData(section, blk, doc, docLang, nativeDataReuse[index])
		if blk.RuntimeComparison != nil && blk.RuntimeComparison.Bound != nil {
			comparison.Add(blk.RuntimeComparison.Bound)
		}
		renderedConceptualReceipts = renderV2ConceptualTerminalResolutionReceiptOnce(section, blk, docLang, renderedConceptualReceipts)
		renderAnswerDocV2ScopeDisclosure(section, blk.ScopeDisclosure, docLang, renderedScopeDisclosures)
		if blk.SystemGeneratedKind == types.AnswerSystemGeneratedBlockUnknown {
			primary.WriteString(section.String()[start:])
			if section == &prose && pairBody != "" {
				b.WriteString(prose.String())
			} else if section == &prose {
				narrative[slot] = prose.String()
			}
			if workOpening == "" && workDetails != "" {
				b.WriteString("\n\n" + workDetails)
				workDetails = ""
			}
			if pairBody == "" && workOpening == "" && blockingDetails.Len() > 0 {
				b.WriteString(blockingDetails.String())
				blockingDetails.Reset()
			}
		}
	}
	if pairBody != "" {
		b.WriteString(pairBody)
		b.WriteString("## 附录 · 双帧分析明细与证据\n\n")
		b.WriteString(framePairAppendix(doc.VerifiedTraceComparison))
		b.WriteString(appendix.String())
	}
	if narrative != nil {
		f := doc.VerifiedFrameJoint
		if op := mainLead; op != nil {
			if !strings.Contains(narrative["frame-main"], fmt.Sprintf("%.3f", op.RunningMs)) {
				fmt.Fprintf(&b, "主线程 %d 在%s期间实际运行 %.3f ms", f.Frame.TID, frameWorkName(op.Kind), op.RunningMs)
				if op.SelfRunningMs > 0 && op.SelfRunningMs < op.RunningMs && !strings.Contains(narrative["frame-main"], fmt.Sprintf("%.3f", op.SelfRunningMs)) {
					fmt.Fprintf(&b, "，扣除子阶段后，%s自身仍占用 %.3f ms CPU 时间", frameWorkName(op.Kind), op.SelfRunningMs)
				}
				b.WriteString("。\n\n")
			}
		}
		b.WriteString(narrative["frame-main"])
		if mainLead != nil {
			for _, child := range f.MainWork {
				if child.Within != mainLead.Kind {
					continue
				}
				if !frameOperationMention(narrative["frame-main"]+narrative["frame-render"], child) {
					fmt.Fprintf(&b, "%s内耗时最长的已识别子阶段是%s，累计 %.3f ms，占该阶段的 %.2f%%。\n\n", frameWorkName(mainLead.Kind), frameWorkName(child.Kind), child.WallMs, child.WallMs*100/mainLead.WallMs)
				}
				break
			}
		}
		b.WriteString(frameDrawFindings(f, narrative["frame-render"]))
		b.WriteString(frameRenderPhases(f))
		b.WriteString(frameDrawTable(f))
		b.WriteString(cacheAccount)
		b.WriteString(narrative["frame-cache"])
		b.WriteString(frameWaitNarrative(f, doc.VerifiedFrameBlocking, narrative["frame-wait"]))
		b.WriteString("## 附录 · 分析明细与证据\n\n")
		b.WriteString(workDetails)
		b.WriteString(appendix.String())
		b.WriteString("\n\n### 线程状态与等待链证据\n\n")
	}
	b.WriteString(blockingDetails.String())
	renderAnswerFrameMeasurements(&b, doc.FrameMeasurements, docLang)
	b.WriteString(RenderFrameJointAnalysis(doc.VerifiedFrameJoint, lang))
	if evidence := comparison.VerifiedEvidence; evidence != nil {
		renderVerifiedTraceComparison(&b, evidence, docLang)
		b.WriteString(RenderPairedFrameSpans(evidence.SpanDeltas, evidence.LockWaits, lang))
		b.WriteString(RenderFrameExclusiveRunning(evidence.RunningDeltas, evidence.BaselineRunning, evidence.CurrentRunning, lang))
		waitSides := append([]types.TraceFrameWaitEvidenceSide(nil), evidence.WaitEvidence...)
		for i, side := range waitSides {
			wait := *side.Wait
			wait.Diagnosis = nil
			waitSides[i].Wait = &wait
		}
		b.WriteString(RenderFrameWaitEvidence(waitSides, lang))
		b.WriteString(RenderFrameDelaySections(evidence.CurrentFrameDelay, lang))
		b.WriteString(RenderPairedFrameJointAnalysis(evidence.BaselineJoint, evidence.CurrentJoint, evidence.CurrentWideJoint, lang))
		facts := []*types.TraceComparisonFact{evidence.Window}
		for _, phase := range evidence.Phases {
			facts = append(facts, phase.Duration)
		}
		for _, f := range facts {
			if f == nil {
				continue
			}
			found := false
			for _, existing := range comparison.Comparisons {
				if existing.Baseline.ID == f.Baseline.ID && existing.Current.ID == f.Current.ID {
					found = true
					break
				}
			}
			if !found {
				comparison.Add(f)
			}
		}
	}
	if lead := doc.FrameComparisonLead; lead != nil {
		renderFrameComparisonLead(&b, lead, docLang)
	}

	if len(doc.MissingRequestedRoles) > 0 {
		renderAnswerDocV2MissingRequestedRoles(&b, doc.MissingRequestedRoles, docLang)
	}

	if len(doc.Caveats) > 0 {
		renderAnswerDocV2Caveats(&b, doc.Caveats, docLang)
	}
	b.WriteString(frameTraceDetails.String())
	appendixStart := b.Len()

	// Reuse V1's citation pool + snippet renderers; both already
	// take their input by Citation / CodeSnippet slice — they don't
	// care about V1 vs V2 docs.
	if len(doc.Citations) > 0 {
		renderAnswerDocV2Citations(&b, doc.Citations, docLang)
	}
	if len(doc.Snippets) > 0 {
		renderAnswerDocV2Snippets(&b, doc.Snippets, docLang)
	}

	primaryText := strings.TrimRight(primary.String(), "\n")
	principalText := strings.TrimRight(primary.String()+b.String()[appendixStart:], "\n")
	surfaces := types.AnswerRenderedSurfaces{
		Answer:  strings.TrimRight(b.String(), "\n") + "\n",
		Primary: primaryText, Principal: principalText,
	}
	if len(comparison.Comparisons) > 0 {
		surfaces.ComparisonReport = &comparison
	}
	return surfaces
}

func renderTraceFrameOpening(evidence *types.TraceFrameComparisonEvidence, blocks []types.AnswerBlock, lang answerDocLang) string {
	if lang != answerDocLangZH || evidence == nil || evidence.Window == nil || evidence.Window.Delta == nil {
		return ""
	}
	delta := *evidence.Window.Delta
	prefix := "这两份 Trace 的主要差异是"
	direction, factorWord := "长", "增量"
	if delta < 0 {
		direction, factorWord = "短", "降幅"
	}
	var duration string
	if delta == 0 {
		duration = "两个所选帧总时长相同"
	} else {
		duration = fmt.Sprintf("目标帧比基线帧%s %.3f ms", direction, math.Abs(float64(delta))/1e6)
	}
	// Lock-holder evidence also exists for frames without a render task.
	// Compare only waits at the same site with work aligned on both captures.
	var lockLead string
	var largest float64
	for _, lock := range evidence.LockWork {
		wait := lock.Current.WaitMs - lock.Baseline.WaitMs
		if wait*float64(delta) <= 0 || math.Abs(wait) <= largest {
			continue
		}
		change := "增加"
		if wait < 0 {
			change = "减少"
		}
		for _, group := range lock.Groups {
			if !group.Paired {
				continue
			}
			var running float64
			for i, item := range group.Current {
				running += item.RunningMs - group.Baseline[i].RunningMs
			}
			if running*wait <= 0 {
				continue
			}
			largest = math.Abs(wait)
			lockLead = fmt.Sprintf("%s%s，目标线程 %d 等待线程 %d 释放锁的时间%s %.3f ms，等待期间持锁方执行 %s 的 CPU 时间%s %.3f ms。\n\n", prefix, duration, lock.Current.WaiterTID, lock.Current.HolderTID, change, largest, group.Name, change, math.Abs(running))
			break
		}
	}
	if lockLead != "" {
		return lockLead
	}
	for _, block := range blocks {
		if block.Kind != types.BlockSummary || block.ID != types.TraceComparisonFindingBlockID {
			continue
		}
		first, _, _ := strings.Cut(strings.TrimSpace(block.Text), "\n\n")
		finding, ok := strings.CutPrefix(first, prefix)
		finding = strings.Trim(finding, " ：。")
		if ok && finding != "" {
			return prefix + finding + "，" + duration + "。\n\n"
		}
	}
	lead := prefix + duration
	if delta != 0 && evidence.BaselineJoint != nil && evidence.BaselineJoint.EffectiveStatesNS != nil &&
		evidence.CurrentJoint != nil && evidence.CurrentJoint.EffectiveStatesNS != nil {
		return lead + "。\n\n"
	}
	var dominant *types.TraceComparisonFact
	for _, state := range evidence.States {
		if state.Delta != nil && *state.Delta != 0 && (delta == 0 || (*state.Delta > 0) == (delta > 0)) &&
			(dominant == nil || math.Abs(float64(*state.Delta)) > math.Abs(float64(*dominant.Delta))) {
			dominant = state
		}
	}
	if dominant != nil {
		names := map[string]string{
			"thread.running_wall_time":                  "运行时间",
			"thread.sleep_wall_time":                    "可中断睡眠",
			"thread.runnable_wall_time":                 "等 CPU 的时间",
			"thread.d_state_excluding_io_wall_time":     "不可中断等待",
			"thread.scheduler_marked_io_wait_wall_time": "调度器标记的 I/O 等待",
		}
		if name := names[dominant.Metric]; name != "" {
			if delta == 0 {
				change := "增加"
				if *dominant.Delta < 0 {
					change = "减少"
				}
				return fmt.Sprintf("%s总时长相同，主线程的%s%s %.3f ms。\n\n", prefix, name, change, math.Abs(float64(*dominant.Delta))/1e6)
			}
			lead += "，最大" + factorWord + "在主线程的" + name
		}
	}
	if delta == 0 {
		return "这两份 Trace 的所选帧总时长相同。\n\n"
	}
	return lead + "。\n\n"
}

func renderVerifiedTraceComparison(b *strings.Builder, evidence *types.TraceFrameComparisonEvidence, lang answerDocLang) {
	if window := evidence.Window; window != nil {
		if lang == answerDocLangZH {
			b.WriteString("\n### 已核验的帧窗量测\n\n")
			fmt.Fprintf(b, "- 基线帧 %s，%.3f ms\n- 目标帧 %s，%.3f ms\n- 目标减基线 %+.3f ms\n\n", evidence.Pair.Baseline, float64(*window.Baseline.Value)/1e6, evidence.Pair.Current, float64(*window.Current.Value)/1e6, float64(*window.Delta)/1e6)
		} else {
			b.WriteString("\n### Verified frame window measurements\n\n")
			fmt.Fprintf(b, "- Baseline %s, %.3f ms\n- Target %s, %.3f ms\n- Target minus baseline %+.3f ms\n\n", evidence.Pair.Baseline, float64(*window.Baseline.Value)/1e6, evidence.Pair.Current, float64(*window.Current.Value)/1e6, float64(*window.Delta)/1e6)
		}
	}
	if evidence.SelectionGrade == "reference_only" {
		if lang == answerDocLangZH {
			b.WriteString("\n所选基线可作对照，逐帧对应关系仍未确认。\n\n")
		} else {
			b.WriteString("\nThe selected baseline is a reference. Frame correspondence remains unconfirmed.\n\n")
		}
	}
	if len(evidence.States) > 0 {
		if lang == answerDocLangZH {
			b.WriteString("\n### 整帧调度状态变化\n\n")
		} else {
			b.WriteString("\n### Whole-frame scheduler state changes\n\n")
		}
		for _, state := range evidence.States {
			fmt.Fprintf(b, "- `%s` %.3f ms → %.3f ms (%+.3f ms)\n", state.Metric, float64(*state.Baseline.Value)/1e6, float64(*state.Current.Value)/1e6, float64(*state.Delta)/1e6)
		}
		b.WriteString("\n")
	}
	b.WriteString(renderTraceLockWorkComparisons(evidence.LockWork, lang))
	if len(evidence.Phases) == 0 {
		return
	}
	label := func(zh, en string) string {
		if lang == answerDocLangZH {
			return zh
		}
		return en
	}
	b.WriteString(label("\n### 已核验的内部阶段与线程状态\n\n", "\n### Verified internal phases and thread states\n\n"))
	for _, phase := range evidence.Phases[:min(2, len(evidence.Phases))] {
		f := phase.Duration
		fmt.Fprintf(b, label("`%s` 从基线 %.3f ms 到目标 %.3f ms，差值 %+.3f ms。", "`%s` changed from %.3f ms on the baseline to %.3f ms on the target, a difference of %+.3f ms. "),
			f.Metric, float64(*f.Baseline.Value)/1e6, float64(*f.Current.Value)/1e6, float64(*f.Delta)/1e6)
		if len(phase.States) > 0 {
			var parts []string
			for _, state := range phase.States {
				if *state.Delta == 0 {
					continue
				}
				name := state.Metric
				switch name {
				case "thread.running_wall_time":
					name = label("运行", "running")
				case "thread.sleep_wall_time":
					name = label("睡眠", "sleep")
				case "thread.runnable_wall_time":
					name = label("就绪", "runnable")
				case "thread.d_state_excluding_io_wall_time":
					name = label("D 态（不含 I/O）", "D state excluding I/O")
				case "thread.scheduler_marked_io_wait_wall_time":
					name = label("调度标记的 I/O 等待", "scheduler-marked I/O wait")
				}
				parts = append(parts, fmt.Sprintf("%s %+.3f ms", name, float64(*state.Delta)/1e6))
			}
			if len(parts) > 0 {
				fmt.Fprintf(b, label("同阶段、同线程口径的状态差值为 %s。", "Within the same phase on the corresponding threads, state differences were %s. "), strings.Join(parts, label("，", ", ")))
			}
		}
		if len(phase.Missing) > 0 {
			b.WriteString(label("该阶段的状态分解有缺项。", "The state breakdown has gaps. "))
		}
		fmt.Fprintf(b, label("（基线 Trace 行 %d–%d，目标 Trace 行 %d–%d。）\n\n", "(Baseline Trace lines %d–%d, target Trace lines %d–%d.)\n\n"),
			f.Baseline.StartLine, f.Baseline.EndLine, f.Current.StartLine, f.Current.EndLine)
	}
	b.WriteString(label("嵌套阶段的耗时不能相加。唤醒或时间重叠只能说明观察到的关系，等待依赖和直接帧因果仍需独立证据。\n\n",
		"Nested phase durations overlap. A wakeup or temporal overlap establishes only the observed relation. A wait dependency or direct frame cause requires separate evidence.\n\n"))
	for _, side := range []struct {
		role, display string
		tid           int
	}{{"baseline", label("基线", "Baseline"), evidence.Pair.Baseline.TID}, {"current", label("目标", "Target"), evidence.Pair.Current.TID}} {
		if edge, ok := FrameComparisonReportWakeup(evidence, side.role, side.tid); ok {
			fmt.Fprintf(b, label("%s侧观察到 `%s` 唤醒 `%s`（`%s:%d`，%.6f s）。\n\n",
				"%s: `%s` woke `%s` (`%s:%d`, %.6f s).\n\n"), side.display,
				edge.Subject, edge.Object, filepath.Base(edge.Source), edge.Span.LineStart, edge.Span.StartTs)
		}
	}
}

// FrameComparisonReportWakeup returns the wakeup that the report displays for a frame side.
func FrameComparisonReportWakeup(evidence *types.TraceFrameComparisonEvidence, side string, tid int) (types.TraceComparisonRelation, bool) {
	if evidence == nil || len(evidence.Phases) == 0 {
		return types.TraceComparisonRelation{}, false
	}
	suffix := fmt.Sprintf("-%d", tid)
	for _, edge := range evidence.Relations {
		if edge.Side == side && edge.Kind == "wakeup_event" && strings.HasSuffix(edge.Object, suffix) {
			return edge, true
		}
	}
	return types.TraceComparisonRelation{}, false
}

func renderFrameComparisonLead(b *strings.Builder, fact *types.TraceComparisonFact, lang answerDocLang) {
	delta := *fact.Delta
	verb, verbZH := "increased", "增加"
	if delta < 0 {
		verb, verbZH = "decreased", "缩短"
		delta = -delta
	}
	baseline, current, magnitude := float64(*fact.Baseline.Value)/1e6, float64(*fact.Current.Value)/1e6, float64(delta)/1e6
	if lang == answerDocLangZH {
		fmt.Fprintf(b, "**目标侧 `%s` 区间耗时%s %.3f ms**，基线为 %.3f ms，目标为 %.3f ms。两侧使用各自参考帧内的测量。\n\n", fact.Metric, verbZH, magnitude, baseline, current)
		return
	}
	fmt.Fprintf(b, "**The target `%s` span %s by %.3f ms**, from %.3f ms on the baseline side to %.3f ms on the target side. Each measurement is from its own reference frame.\n\n", fact.Metric, verb, magnitude, baseline, current)
}

func answerDocumentDuplicatedSectionItemBlocks(doc *types.AnswerDocumentV2) map[string]bool {
	out := map[string]bool{}
	if doc == nil || len(doc.Blocks) == 0 {
		return out
	}
	carrierItems := map[string]bool{}
	for _, blk := range doc.Blocks {
		switch blk.Kind {
		case types.BlockOrderedList, types.BlockBulletList, types.BlockTable:
		default:
			continue
		}
		for _, it := range blk.Items {
			if key := answerDocumentVisibleItemKey(it); key != "" {
				carrierItems[key] = true
			}
		}
	}
	if len(carrierItems) == 0 {
		return out
	}
	for _, blk := range doc.Blocks {
		if blk.Kind != types.BlockSection || strings.TrimSpace(blk.ID) == "" || len(blk.Items) == 0 {
			continue
		}
		visible := 0
		covered := 0
		for _, it := range blk.Items {
			key := answerDocumentVisibleItemKey(it)
			if key == "" {
				continue
			}
			visible++
			if carrierItems[key] {
				covered++
			}
		}
		if visible > 0 && covered == visible {
			out[strings.TrimSpace(blk.ID)] = true
		}
	}
	return out
}

func answerDocumentVisibleItemKey(it types.AnswerBlockItem) string {
	refParts := make([]string, 0, 1+len(it.CitationRefs))
	for _, ref := range types.AnswerBlockItemCitationRefs(it) {
		refParts = append(refParts, fmt.Sprintf("%d", ref))
	}
	parts := []string{
		strings.TrimSpace(it.Label),
		strings.TrimSpace(it.Text),
		strings.Join(refParts, ","),
	}
	for _, cell := range it.Cells {
		parts = append(parts, strings.TrimSpace(cell))
	}
	joined := strings.Join(parts, "\x00")
	if strings.Trim(joined, "\x00 \t\r\n") == "" {
		return ""
	}
	return strings.ToLower(joined)
}

// RenderAnswerDocumentWithAttachments renders the structured V2 answer
// plus best-effort visible fragments recovered from malformed model
// output. Attachments are appended after the validated answer so they
// never masquerade as citation-checked blocks, but model-authored
// content that would otherwise be lost remains inspectable.
func RenderAnswerDocumentWithAttachments(doc *types.AnswerDocumentV2, attachments []types.AnswerDisplayAttachment, lang string) string {
	return RenderAnswerDocumentWithAttachmentSurfaces(doc, attachments, lang).Answer
}

func RenderAnswerDocumentWithAttachmentSurfaces(doc *types.AnswerDocumentV2, attachments []types.AnswerDisplayAttachment, lang string) types.AnswerRenderedSurfaces {
	s := RenderAnswerDocumentSurfaces(doc, lang)
	base := s.Answer
	extra := renderAnswerDisplayAttachments(doc, attachments, normalizeAnswerDocLang(lang))
	if strings.TrimSpace(extra) == "" {
		return s
	}
	if strings.TrimSpace(base) == "" {
		s.Answer = extra
		return s
	}
	s.Answer = strings.TrimRight(base, "\n") + "\n\n" + extra
	return s
}

// renderAnswerDocV2Block dispatches on block.Kind. Unknown / empty
// kind silently skips — schema validation (B3) already guarantees
// every block has a valid kind, so this branch is a defensive
// no-op only.
func renderAnswerDocV2Block(b *strings.Builder, blk types.AnswerBlock, doc *types.AnswerDocumentV2, lang answerDocLang) {
	renderAnswerDocV2BlockWithNativeData(b, blk, doc, lang, nativeMeasurementDataPlacement{})
}

func renderAnswerDocV2BlockWithNativeData(b *strings.Builder, blk types.AnswerBlock, doc *types.AnswerDocumentV2, lang answerDocLang, placement nativeMeasurementDataPlacement) {
	if blk.RuntimeComparison != nil && blk.RuntimeComparison.Bound != nil {
		if title := strings.TrimSpace(blk.Title); title != "" {
			fmt.Fprintf(b, "### %s\n\n", title)
		}
		fact := blk.RuntimeComparison.Bound
		fmt.Fprintf(b, "%s\n\n", renderUserSurfaceProseText(fact.Summary))
		if text := renderUserSurfaceProseText(fact.Explanation); text != "" {
			fmt.Fprintf(b, "%s\n\n", text)
		}
		return
	}
	if renderV2RuntimeEventMeasurement(b, blk, lang) {
		return
	}
	switch blk.Kind {
	case types.BlockSummary:
		renderV2BlockSummary(b, blk, lang)
	case types.BlockSection:
		renderV2BlockSection(b, blk, doc, lang)
	case types.BlockOrderedList:
		renderV2BlockOrderedList(b, blk, doc, lang)
	case types.BlockBulletList:
		renderV2BlockBulletList(b, blk, doc, lang)
	case types.BlockScalar:
		renderV2BlockScalar(b, blk, doc, lang)
	case types.BlockDecision:
		renderV2BlockDecision(b, blk, doc, lang)
	case types.BlockTable:
		if placement.number > 0 {
			renderV2RuntimeMeasurementData(b, blk, lang, placement)
		} else {
			renderV2BlockTable(b, blk, doc, lang)
		}
	case types.BlockDiagram:
		renderV2BlockDiagram(b, blk, lang)
	case types.BlockCaveat:
		renderV2BlockCaveat(b, blk, lang)
	}
	renderV2StandaloneTypedRelations(b, blk, doc)
	renderV2RuntimeWorkRelationReceipt(b, blk, lang)
}

func renderV2RuntimeWorkRelationReceipt(b *strings.Builder, blk types.AnswerBlock, lang answerDocLang) {
	receipt := blk.RuntimeWorkRelation
	if b == nil || receipt == nil || !receipt.IsBound() || blk.SystemGeneratedKind != types.AnswerSystemGeneratedBlockUnknown {
		return
	}
	row := receipt.BoundRow
	if measurement, ordinary := row.BusinessSpanMeasurement(); ordinary {
		if lang == answerDocLangZH {
			fmt.Fprintf(b, "**运行时工作关系判断**：`%s`（线程 `%s`）查询窗内实测 %.3fms，区间 %.6f–%.6f 秒（查询窗 %.6f–%.6f 秒）", row.WorkLabel, row.Subject, row.MeasuredDurationMS, measurement.StartTs, measurement.EndTs, measurement.QueryStartTs, measurement.QueryEndTs)
			if measurement.FullKnown {
				fmt.Fprintf(b, "；同条记录的原始配对范围 %.6f–%.6f 秒，完整耗时 %.3fms（不是查询窗内耗时）", measurement.FullStartTs, measurement.FullEndTs, measurement.FullDurationMS)
			}
			b.WriteString("；已观测到该业务区间及所属线程，但仅凭该打点尚未证明它对目标等待或响应的因果贡献。\n\n")
		} else {
			fmt.Fprintf(b, "**Runtime-work relation conclusion**: `%s` (thread `%s`) measured %.3fms in the query window, interval %.6f–%.6f s (query window %.6f–%.6f s)", row.WorkLabel, row.Subject, row.MeasuredDurationMS, measurement.StartTs, measurement.EndTs, measurement.QueryStartTs, measurement.QueryEndTs)
			if measurement.FullKnown {
				fmt.Fprintf(b, "; the same record's full paired range is %.6f–%.6f s, full elapsed %.3fms (not the in-window duration)", measurement.FullStartTs, measurement.FullEndTs, measurement.FullDurationMS)
			}
			b.WriteString("; the work interval and its thread are observed, but this marker alone does not establish a causal contribution to the target's wait or response.\n\n")
		}
		return
	}
	measurement := row.SemanticSpanMeasurement()
	label := row.WorkLabel
	if measurement.MemberCount > 1 {
		label = types.TraceSemanticWorkLabel(label, lang == answerDocLangZH)
		if label == "" {
			label = "Observed work"
			if lang == answerDocLangZH {
				label = "观测到的同类工作"
			}
		}
	}
	if lang == answerDocLangZH {
		fmt.Fprintf(b, "**运行时工作关系判断**：`%s`", label)
		if row.Subject != "" {
			fmt.Fprintf(b, "（线程 `%s`）", row.Subject)
		}
		renderRuntimeSemanticMeasurement(b, row.MeasuredDurationMS, measurement, true)
		fmt.Fprintf(b, "；%s\n\n", runtimeWorkRelationConclusionZH(receipt.Conclusion, row.Credential, row.FrameCausalityApplicable))
		return
	}
	fmt.Fprintf(b, "**Runtime-work relation conclusion**: `%s`", label)
	if row.Subject != "" {
		fmt.Fprintf(b, " (thread `%s`)", row.Subject)
	}
	renderRuntimeSemanticMeasurement(b, row.MeasuredDurationMS, measurement, false)
	fmt.Fprintf(b, "; %s\n\n", runtimeWorkRelationConclusionEN(receipt.Conclusion, row.Credential, row.FrameCausalityApplicable))
}

func renderRuntimeSemanticMeasurement(b *strings.Builder, ms float64, m types.RuntimeWorkSemanticMeasurement, zh bool) {
	window := m.HasQueryWindow()
	if m.MemberCount <= 1 {
		if zh {
			if window {
				b.WriteString("查询窗内")
			}
			fmt.Fprintf(b, "实测 %.3fms", ms)
		} else {
			fmt.Fprintf(b, " measured %.3fms", ms)
			if window {
				b.WriteString(" in the query window")
			}
		}
	} else if zh {
		fmt.Fprintf(b, "：%d 条记录", m.MemberCount)
		if window {
			b.WriteString("在查询窗内")
		}
		fmt.Fprintf(b, "合计 %.3fms（记录数不代表发生次数", ms)
		if m.OverlapDeduplicated {
			b.WriteString("；重叠区间只计一次")
		}
		b.WriteString("）")
	} else {
		fmt.Fprintf(b, ": %d records total %.3fms", m.MemberCount, ms)
		if window {
			b.WriteString(" in the query window")
		}
		b.WriteString(" (record count, not occurrence count")
		if m.OverlapDeduplicated {
			b.WriteString("; overlapping intervals counted once")
		}
		b.WriteString(")")
	}
	if window {
		fmt.Fprintf(b, " [%.6f, %.6f)", m.QueryStartTs, m.QueryEndTs)
		if zh {
			b.WriteString(" 秒")
		} else {
			b.WriteString(" s")
		}
	}
	if m.LongestLabel != "" {
		if zh && window {
			fmt.Fprintf(b, "；最长记录 `%s`（窗内 %.3fms）", m.LongestLabel, m.LongestMS)
		} else if zh {
			fmt.Fprintf(b, "；最长记录 `%s`（%.3fms）", m.LongestLabel, m.LongestMS)
		} else if window {
			fmt.Fprintf(b, "; longest record `%s` (%.3fms in the window)", m.LongestLabel, m.LongestMS)
		} else {
			fmt.Fprintf(b, "; longest record `%s` (%.3fms)", m.LongestLabel, m.LongestMS)
		}
	}
	if m.FullDurationMS > 0 {
		switch {
		case zh && m.MemberCount > 1:
			fmt.Fprintf(b, "；同组记录的完整配对范围合计 %.3fms（重叠只计一次，不是窗内耗时）", m.FullDurationMS)
		case zh:
			fmt.Fprintf(b, "；同条记录完整耗时 %.3fms（不是窗内耗时）", m.FullDurationMS)
		case m.MemberCount > 1:
			fmt.Fprintf(b, "; these records' full paired intervals total %.3fms (overlaps counted once; not the in-window duration)", m.FullDurationMS)
		default:
			fmt.Fprintf(b, "; the same record's full elapsed %.3fms (not the in-window duration)", m.FullDurationMS)
		}
	}
}

// runtimeWorkRelationConclusionZH — RECEIPT-1 (§40.32): the unproven-mechanism
// clause names a dropped frame / frame deadline only on a typed frame
// question (frame=true); otherwise it names the generic target-wait /
// completion mechanism. Credential facts are identical on both forks.
func runtimeWorkRelationConclusionZH(conclusion types.RuntimeWorkRelationConclusion, credential string, frame bool) string {
	unprovenTail := "目标等待其完成或它构成因果贡献"
	hostTail := "工作完成触发唤醒、目标等待该工作或该工作构成因果贡献"
	selfTail := "是否构成因果贡献仍需独立的等待或截止期证据"
	selfTailShort := "是否构成因果贡献仍未证"
	if frame {
		unprovenTail = "目标等待其完成或它造成丢帧"
		hostTail = "工作完成触发唤醒、目标等待该工作或该工作造成丢帧"
		selfTail = "是否造成该帧超时仍需独立帧或截止期证据"
		selfTailShort = "是否造成该帧超时仍未证"
	}
	switch conclusion {
	case types.RuntimeWorkRelationConclusionRelatedCausalityUnproven:
		if credential == "host_direct_wakeup_edge" {
			return "已证实该宿主线程随后直接唤醒目标，但尚未证明" + hostTail
		}
		return "已证实它与链上区间存在关系，但尚未证明" + unprovenTail
	case types.RuntimeWorkRelationConclusionTargetSelfWorkObserved:
		return "已证实这是目标自身执行的工作；" + selfTail
	case types.RuntimeWorkRelationConclusionCausalContributionSupported:
		return "现有链上证据支持其构成因果贡献，结论范围受该证据链约束"
	case types.RuntimeWorkRelationConclusionRelationUnproven:
		switch credential {
		case "host_direct_wakeup_edge":
			return "已证实宿主线程随后直接唤醒目标；但尚未证明该" + hostTail + "，因此工作到目标的因果关系仍未证"
		case "typed_chain_interval_overlap":
			return "已证实该工作与链上区间存在关系；但尚未证明" + unprovenTail + "，因此工作到目标的因果关系仍未证"
		case "target_self_execution":
			return "已证实这是目标自身执行的工作；" + selfTailShort
		default:
			return "已观测到该工作，但当前证据尚未建立它与目标的关系"
		}
	default:
		return "已观测到该工作，但当前证据尚未建立它与目标的关系"
	}
}

func runtimeWorkRelationConclusionEN(conclusion types.RuntimeWorkRelationConclusion, credential string, frame bool) string {
	hostTail := "work-completion, target-wait, and causal-contribution mechanisms remain unproved"
	overlapTail := "target wait/completion and causal contribution remain unproved"
	selfTail := "whether it constitutes a causal contribution needs separate wait or deadline evidence"
	selfTailShort := "whether it constitutes a causal contribution remains unproved"
	if frame {
		hostTail = "work-completion, target-wait, and dropped-frame causality remain unproved"
		overlapTail = "target wait/completion and dropped-frame causality remain unproved"
		selfTail = "whether it caused the frame or deadline miss needs separate frame evidence"
		selfTailShort = "whether it caused the frame or deadline miss remains unproved"
	}
	switch conclusion {
	case types.RuntimeWorkRelationConclusionRelatedCausalityUnproven:
		if credential == "host_direct_wakeup_edge" {
			return "the host thread is proved to wake the target directly afterward, but " + hostTail
		}
		return "a typed chain-interval relation is proved, but " + overlapTail
	case types.RuntimeWorkRelationConclusionTargetSelfWorkObserved:
		return "this is proved target-self work; " + selfTail
	case types.RuntimeWorkRelationConclusionCausalContributionSupported:
		return "typed on-chain evidence supports a causal contribution within that evidence boundary"
	case types.RuntimeWorkRelationConclusionRelationUnproven:
		switch credential {
		case "host_direct_wakeup_edge":
			return "the host thread is proved to wake the target directly afterward; " + hostTail + ", so the work-to-target causal relation is still unproved"
		case "typed_chain_interval_overlap":
			return "a typed chain-interval relation is proved; " + overlapTail + ", so the work-to-target causal relation is still unproved"
		case "target_self_execution":
			return "this is proved target-self work; " + selfTailShort
		default:
			return "the work is observed, but its relation to the target is not established by current evidence"
		}
	default:
		return "the work is observed, but its relation to the target is not established by current evidence"
	}
}

// Only identical, fully bound code receipts share a system disclosure within
// one rendering. Compare the whole typed value (including non-JSON binding
// fields), not its displayed text, model prose, or diagram. Runtime/Trace
// receipts have independent scopes and never enter this document-local set.
func renderV2ConceptualTerminalResolutionReceiptOnce(b *strings.Builder, blk types.AnswerBlock, lang answerDocLang, rendered []*types.AnswerConceptualTerminalResolutionReceipt) []*types.AnswerConceptualTerminalResolutionReceipt {
	for _, previous := range rendered {
		if reflect.DeepEqual(previous, blk.ConceptualTerminalResolution) {
			return rendered
		}
	}
	if renderV2ConceptualTerminalResolutionReceipt(b, blk, lang) {
		return append(rendered, blk.ConceptualTerminalResolution)
	}
	return rendered
}

func renderV2ConceptualTerminalResolutionReceipt(b *strings.Builder, blk types.AnswerBlock, lang answerDocLang) bool {
	receipt := blk.ConceptualTerminalResolution
	if b == nil || receipt == nil || !receipt.IsBound() || blk.SystemGeneratedKind != types.AnswerSystemGeneratedBlockUnknown {
		return false
	}
	row := receipt.BoundRow
	if lang == answerDocLangZH {
		b.WriteString("**概念目标核对**：")
		if row.TerminalCallable != "" && row.ExactOperation != "" {
			fmt.Fprintf(b, "当前已证终点操作为 `%s` 调用 `%s`", row.TerminalCallable, row.ExactOperation)
			if row.Source != "" {
				fmt.Fprintf(b, "（`%s`）", row.Source)
			}
			b.WriteString("；")
		}
		b.WriteString(conceptualTerminalResolutionConclusionZH(receipt.Conclusion, row.TerminalCallable != ""))
		b.WriteString("\n\n")
		return true
	}
	b.WriteString("**Conceptual-destination check**: ")
	if row.TerminalCallable != "" && row.ExactOperation != "" {
		fmt.Fprintf(b, "the grounded terminal operation is `%s` calling `%s`", row.TerminalCallable, row.ExactOperation)
		if row.Source != "" {
			fmt.Fprintf(b, " (`%s`)", row.Source)
		}
		b.WriteString("; ")
	}
	b.WriteString(conceptualTerminalResolutionConclusionEN(receipt.Conclusion, row.TerminalCallable != ""))
	b.WriteString("\n\n")
	return true
}

func conceptualTerminalResolutionConclusionZH(conclusion types.ConceptualTerminalResolutionConclusion, hasOperation bool) string {
	switch conclusion {
	case types.ConceptualTerminalResolutionDestinationSupported:
		return "模型判断该精确操作支持用户要求的概念目标；结论范围只到这条已证操作，不额外证明未观测的下游效果"
	case types.ConceptualTerminalResolutionCurrentTerminalDiffers:
		return "模型判断当前实现终止于该精确操作，并未达到用户所述的概念目标"
	case types.ConceptualTerminalResolutionDestinationUnproven:
		if hasOperation {
			return "模型判断这条精确操作不足以确认用户所述的概念目标已经达到"
		}
		return "模型判断当前没有已证终点操作，无法确认用户所述的概念目标已经达到"
	default:
		return "模型判断现有证据不足以确认用户所述的概念目标已经达到"
	}
}

func conceptualTerminalResolutionConclusionEN(conclusion types.ConceptualTerminalResolutionConclusion, hasOperation bool) string {
	switch conclusion {
	case types.ConceptualTerminalResolutionDestinationSupported:
		return "the model concludes that this exact operation supports the requested conceptual destination; the conclusion extends only to this grounded operation and does not prove unobserved downstream effects"
	case types.ConceptualTerminalResolutionCurrentTerminalDiffers:
		return "the model concludes that the current implementation terminates at this exact operation and does not reach the requested conceptual destination"
	case types.ConceptualTerminalResolutionDestinationUnproven:
		if hasOperation {
			return "the model concludes that this exact operation is insufficient to establish that the requested conceptual destination was reached"
		}
		return "the model concludes that no grounded terminal operation is available, so the requested conceptual destination remains unproven"
	default:
		return "the model concludes that the current evidence is insufficient to establish the requested conceptual destination"
	}
}

// renderV2StandaloneTypedRelations makes model-authored relation metadata
// visible when it intentionally lives on a principal list/table without a
// Mermaid block. The system contributes only fixed Markdown punctuation. Both
// endpoints and the reader-facing label are copied from model-authored
// surfaces; an exact sibling-diagram alias may resolve to that diagram's
// unique visible label. RelationKind is checked for ownership but never
// translated into prose.
func renderV2StandaloneTypedRelations(b *strings.Builder, blk types.AnswerBlock, doc *types.AnswerDocumentV2) {
	if b == nil || blk.SurfaceRole != types.SurfacePrincipal || blk.Diagram != nil {
		return
	}
	switch blk.Kind {
	case types.BlockOrderedList, types.BlockBulletList, types.BlockTable:
	default:
		return
	}
	forms := make(map[types.ClaimForm]bool, len(blk.ClaimUses))
	for _, use := range blk.ClaimUses {
		if use.ClaimForm != types.ClaimUnknown {
			forms[use.ClaimForm] = true
		}
	}
	rendered := 0
	for _, anchor := range blk.EdgeAnchors {
		form := types.ClaimFormForRelation(anchor.RelationKind)
		if form == types.ClaimUnknown || !forms[form] {
			continue
		}
		fromNode, toNode := standaloneRelationReaderEndpoints(doc, anchor)
		from := renderUserSurfaceText(fromNode)
		to := renderUserSurfaceText(toNode)
		label := renderUserSurfaceText(anchor.VisibleLabel)
		if from == "" || to == "" || label == "" {
			continue
		}
		// A structured item can already carry the same model-authored relation
		// as a visible `source -> target` row. In that shape the anchor is
		// authority metadata, not a request for a second prose bullet. Keep the
		// fallback only for anchors whose relation is otherwise invisible.
		if standaloneRelationAlreadyVisibleInItems(blk, anchor) {
			continue
		}
		fmt.Fprintf(b, "- **%s → %s** — %s\n", from, to, label)
		rendered++
	}
	if rendered > 0 {
		b.WriteString("\n")
	}
}

func standaloneRelationAlreadyVisibleInItems(blk types.AnswerBlock, anchor types.DiagramEdgeAnchor) bool {
	for _, item := range blk.Items {
		surfaces := make([]string, 0, 1+len(item.Cells))
		surfaces = append(surfaces, item.Label)
		surfaces = append(surfaces, item.Cells...)
		for _, surface := range surfaces {
			left, right, ok := types.AnswerAggregateMemberRelationParts(surface)
			if !ok {
				continue
			}
			fromMatches := types.AnswerCodeIdentitySurfacesCompatible(left, anchor.FromIdentity) ||
				types.AnswerCodeIdentitySurfacesCompatible(left, anchor.FromNode)
			toMatches := types.AnswerCodeIdentitySurfacesCompatible(right, anchor.ToIdentity) ||
				types.AnswerCodeIdentitySurfacesCompatible(right, anchor.ToNode)
			if fromMatches && toMatches {
				return true
			}
		}
	}
	return false
}

// standaloneRelationReaderEndpoints replaces diagram-local aliases on a
// sibling structured relation carrier with the model-authored labels already
// visible in that exact diagram. Resolution is deliberately structural: both
// aliases must form one visible directed edge, and each alias must have one
// unambiguous label in that same diagram. It never guesses from alias spelling,
// endpoint identities, request text, or answer prose, and it never mutates the
// typed carrier. Ambiguous/missing mappings preserve the authored endpoints.
func standaloneRelationReaderEndpoints(doc *types.AnswerDocumentV2, anchor types.DiagramEdgeAnchor) (string, string) {
	fromNode := strings.TrimSpace(anchor.FromNode)
	toNode := strings.TrimSpace(anchor.ToNode)
	if doc == nil || fromNode == "" || toNode == "" {
		return fromNode, toNode
	}

	var resolvedFrom, resolvedTo string
	matches := 0
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		if !mermaidBodyHasDirectedEdge(block.Diagram.Body, fromNode, toNode) {
			continue
		}
		labels := mermaidUniqueReaderLabels(block.Diagram.Body)
		fromLabel := strings.TrimSpace(labels[strings.ToLower(fromNode)])
		toLabel := strings.TrimSpace(labels[strings.ToLower(toNode)])
		if fromLabel == "" || toLabel == "" {
			continue
		}
		matches++
		if matches > 1 {
			return fromNode, toNode
		}
		resolvedFrom, resolvedTo = fromLabel, toLabel
	}
	if matches == 1 {
		return resolvedFrom, resolvedTo
	}
	return fromNode, toNode
}

func mermaidBodyHasDirectedEdge(body, from, to string) bool {
	for _, edge := range mermaidcompat.ParseEdges(body) {
		if strings.EqualFold(strings.TrimSpace(edge.From), strings.TrimSpace(from)) &&
			strings.EqualFold(strings.TrimSpace(edge.To), strings.TrimSpace(to)) {
			return true
		}
	}
	return false
}

func mermaidUniqueReaderLabels(body string) map[string]string {
	candidates := make(map[string]map[string]bool)
	add := func(decl mermaidcompat.NodeDecl) {
		id := strings.ToLower(strings.TrimSpace(decl.Ident))
		label := strings.TrimSpace(decl.Label)
		if id == "" || label == "" {
			return
		}
		if candidates[id] == nil {
			candidates[id] = make(map[string]bool)
		}
		candidates[id][label] = true
	}
	sequence := false
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		sequence = mermaidcompat.FirstKeywordIn(line) == "sequenceDiagram"
		break
	}
	for _, line := range strings.Split(body, "\n") {
		for _, decl := range mermaidcompat.SequenceParticipantDeclarations(line) {
			add(decl)
		}
		if sequence {
			continue
		}
		for _, decl := range mermaidcompat.NodeDeclarationsAll(line) {
			add(decl)
		}
	}
	out := make(map[string]string)
	for id, labels := range candidates {
		if len(labels) != 1 {
			continue
		}
		for label := range labels {
			out[id] = label
		}
	}
	return out
}

func renderV2BlockSummary(b *strings.Builder, blk types.AnswerBlock, lang answerDocLang) {
	if strings.TrimSpace(blk.Title) != "" {
		fmt.Fprintf(b, "## %s\n\n", blk.Title)
	}
	if text := renderUserSurfaceProseText(blk.Text); text != "" {
		if lang == answerDocLangZH {
			for _, prefix := range []string{"这帧的主要问题是", "这两份 Trace 的主要差异是"} {
				if detail, ok := strings.CutPrefix(text, prefix+"："); ok {
					text = prefix + strings.TrimSpace(detail)
					break
				}
			}
		}
		b.WriteString(text)
		b.WriteString("\n\n")
	}
}

func renderV2BlockSection(b *strings.Builder, blk types.AnswerBlock, doc *types.AnswerDocumentV2, lang answerDocLang) {
	heading := renderV2AuthoredOrSourceInventoryHeading(blk)
	if heading == "" {
		// A Section without an explicit Title is rendered without a
		// heading line; the body still appears. Source-inventory sections
		// have a typed family fallback, so their row ownership stays visible.
	} else if blk.SystemGeneratedKind.IsRuntimeTraceSupplement() {
		// Runtime-trace supplements are independently navigable report
		// chapters, not subheadings of whichever model-authored section happened
		// to precede them.  The authority bit is json:"-", so model prose cannot
		// opt itself into this structural promotion.
		fmt.Fprintf(b, "## %s\n\n", heading)
	} else {
		fmt.Fprintf(b, "### %s\n\n", heading)
	}
	if text := renderUserSurfaceProseText(blk.Text); text != "" {
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	rendered := 0
	for _, it := range blk.Items {
		// Skip items that contribute no user-visible prose. Some LLM
		// emits attach typed claim annotations (items[i].claim_use)
		// without Label/Text — those are contract-layer signals, not
		// answer prose. Without this guard the renderer prints "- "
		// per signal-only item.
		s := renderV2BlockItem(it, doc, lang)
		if strings.TrimSpace(s) == "" {
			continue
		}
		fmt.Fprintf(b, "- %s\n", s)
		rendered++
	}
	if rendered > 0 {
		b.WriteString("\n")
	}
}

func renderV2BlockOrderedList(b *strings.Builder, blk types.AnswerBlock, doc *types.AnswerDocumentV2, lang answerDocLang) {
	if heading := renderV2ListHeading(blk, lang); heading != "" {
		renderV2ListOrTableHeading(b, blk, heading)
	}
	if text := renderUserSurfaceProseText(blk.Text); text != "" {
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	idx := 0
	for _, it := range blk.Items {
		s := renderV2BlockItem(it, doc, lang)
		if strings.TrimSpace(s) == "" {
			continue
		}
		idx++
		fmt.Fprintf(b, "%d. %s\n", idx, s)
	}
	if idx > 0 {
		b.WriteString("\n")
	}
}

func renderV2BlockBulletList(b *strings.Builder, blk types.AnswerBlock, doc *types.AnswerDocumentV2, lang answerDocLang) {
	if heading := renderV2ListHeading(blk, lang); heading != "" {
		renderV2ListOrTableHeading(b, blk, heading)
	}
	if text := renderUserSurfaceProseText(blk.Text); text != "" {
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	rendered := 0
	for _, it := range blk.Items {
		s := renderV2BlockItem(it, doc, lang)
		if strings.TrimSpace(s) == "" {
			continue
		}
		fmt.Fprintf(b, "- %s\n", s)
		rendered++
	}
	if rendered > 0 {
		b.WriteString("\n")
	}
}

func renderV2ListHeading(blk types.AnswerBlock, lang answerDocLang) string {
	if heading := renderV2AuthoredOrSourceInventoryHeading(blk); heading != "" {
		return heading
	}
	if !answerBlockIDIsNextStepCarrier(blk.ID) {
		return ""
	}
	if lang == answerDocLangZH {
		return "下一步"
	}
	return "Next steps"
}

// renderV2AuthoredOrSourceInventoryHeading keeps authored presentation in charge while
// ensuring an exact typed source-inventory partition never becomes invisible.
// SourceInventoryFamily has already been validated against the admitted row
// registry; unlike Title/Text/item prose, it is the block's family authority.
// Rendering it as a fallback label does not infer, move, merge, or rewrite any
// model-owned member or conclusion.
func renderV2AuthoredOrSourceInventoryHeading(blk types.AnswerBlock) string {
	if title := strings.TrimSpace(blk.Title); title != "" {
		return title
	}
	if family := strings.TrimSpace(blk.SourceInventoryFamily); family != "" {
		return family
	}
	return ""
}

// renderV2ListOrTableHeading keeps ordinary model-authored list/table titles
// byte-compatible while giving authenticated runtime-trace decision and audit
// surfaces real chapter headings.  This fixes the HTML information hierarchy
// without trusting a title string or reserved ID supplied by the model.
func renderV2ListOrTableHeading(b *strings.Builder, blk types.AnswerBlock, heading string) {
	if b == nil || strings.TrimSpace(heading) == "" {
		return
	}
	if blk.SystemGeneratedKind.IsRuntimeTraceSupplement() {
		fmt.Fprintf(b, "## %s\n\n", heading)
		return
	}
	fmt.Fprintf(b, "**%s**\n\n", heading)
}

func answerBlockIDIsNextStepCarrier(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	id = strings.NewReplacer("-", "_", " ", "_").Replace(id)
	switch id {
	case "next_step", "next_steps":
		return true
	default:
		return false
	}
}

func renderV2BlockScalar(b *strings.Builder, blk types.AnswerBlock, doc *types.AnswerDocumentV2, lang answerDocLang) {
	literal := renderUserSurfaceText(blk.Text)
	if len(blk.Items) > 0 && literal == "" {
		// Scalar may use first item's Label as literal when Text is
		// empty (B3 schema accepts both shapes).
		literal = renderUserSurfaceText(blk.Items[0].Label)
	}
	if literal == "" {
		return
	}
	label := renderUserSurfaceText(blk.Title)
	cite := blockTopCitation(blk, doc)
	code := renderScalarLiteralAsCodeSpan(literal)
	if label == "" && answerDocumentHasVisibleNonScalarBlock(doc) {
		// In mixed explanatory answers, an untitled scalar is usually a
		// supporting value that the model already names in surrounding prose.
		// Rendering a synthetic "Value/值" heading makes system-authored
		// wording look like part of the answer contract. Keep the literal
		// visible without inventing a label.
		if code {
			fmt.Fprintf(b, "`%s`", literal)
		} else {
			b.WriteString(literal)
		}
		if cite != "" {
			fmt.Fprintf(b, " (%s)", cite)
		}
		b.WriteString("\n\n")
		return
	}
	if label == "" {
		label = "Value"
		if lang == answerDocLangZH {
			label = "值"
		}
	}
	sep := ":"
	if lang == answerDocLangZH {
		sep = "："
	}
	if code {
		fmt.Fprintf(b, "**%s%s** `%s`", label, sep, literal)
	} else {
		fmt.Fprintf(b, "**%s%s** %s", label, sep, literal)
	}
	if cite != "" {
		fmt.Fprintf(b, " (%s)", cite)
	}
	b.WriteString("\n\n")
}

// renderScalarLiteralAsCodeSpan reports whether a scalar block's literal may
// render inside a single-backtick code span.
//
// DISP-3 item8 (§29.8 P3 "opendir 反引号整段落 metric 块形+嵌套反引号破损",
// real_trace_campaign_20260705.md, 2026-07-09; witness
// cust_trace_opendir_792.txt lines 57/59): the model can put a whole
// metric-explanation PARAGRAPH into a scalar block — the unconditional wrap
// rendered a paragraph-sized code span, and a literal that itself contains a
// backtick (the line-59 form: `AssetManager.getResourceValue` inside the
// paragraph) produced broken nested code spans. Such literals now render as
// plain text — no system wording is added, the model's bytes pass through
// unchanged; only the broken/absurd markup is withheld.
//
// Verbatim glyph checks only (a display-form fork, never a reject gate):
//   - a backtick cannot nest inside a single-backtick code span;
//   - a newline cannot live inside one either;
//   - CJK sentence enders (。！？) and the ASCII ". " sentence break mark the
//     literal as prose, not a single literal value (a decimal "3.14" never
//     matches — its '.' is not followed by a space).
//
// True scalars (numbers, identifiers, paths, config values) contain none of
// these and keep the code span byte-identically.
func renderScalarLiteralAsCodeSpan(literal string) bool {
	if strings.ContainsAny(literal, "`\n") {
		return false
	}
	if strings.ContainsAny(literal, "。！？") {
		return false
	}
	return !strings.Contains(literal, ". ")
}

func answerDocumentHasVisibleNonScalarBlock(doc *types.AnswerDocumentV2) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		if block.Kind == types.BlockScalar {
			continue
		}
		if strings.TrimSpace(block.Title) != "" ||
			strings.TrimSpace(block.Text) != "" ||
			len(block.Items) > 0 ||
			block.Diagram != nil {
			return true
		}
	}
	return false
}

func renderV2BlockDecision(b *strings.Builder, blk types.AnswerBlock, doc *types.AnswerDocumentV2, lang answerDocLang) {
	if strings.TrimSpace(blk.Title) != "" {
		fmt.Fprintf(b, "**%s**\n\n", blk.Title)
	}
	prefix := "Decision:"
	if lang == answerDocLangZH {
		prefix = "结论："
	}
	body := renderUserSurfaceProseText(blk.Text)
	if blk.CurrentStatusVerdict != "" {
		rawVerdict := string(blk.CurrentStatusVerdict)
		body = stripLeadingDecisionVerdict(body, rawVerdict)
		var verdict string
		if types.CurrentStatusDowngradeForBlock(doc, blk) != nil {
			// SPR #72 (RTC §8.3): run-level evidence downgrade — the
			// origin-lane ledger holds zero current_source evidence, so
			// the side-picked verdict renders as a caveat disclosure
			// instead of an asserted conclusion. The model's prose body
			// is preserved verbatim below.
			verdict = decisionVerdictDowngradeDisplay(rawVerdict, lang)
		} else {
			verdict = decisionVerdictDisplay(rawVerdict, lang)
		}
		if body != "" {
			body = verdict + " — " + body
		} else {
			body = verdict
		}
	}
	if blk.ErrorGranularityVerdict != "" {
		rawVerdict := string(blk.ErrorGranularityVerdict)
		body = stripLeadingDecisionVerdict(body, rawVerdict)
		verdict := decisionVerdictDisplay(rawVerdict, lang)
		if body != "" {
			body = verdict + " — " + body
		} else {
			body = verdict
		}
	}
	fmt.Fprintf(b, "**%s** %s", prefix, body)
	cite := blockTopCitation(blk, doc)
	if cite != "" {
		fmt.Fprintf(b, " (%s)", cite)
	}
	b.WriteString("\n\n")
}

func stripLeadingDecisionVerdict(body, verdict string) string {
	body = strings.TrimSpace(body)
	verdict = strings.TrimSpace(verdict)
	if body == "" || verdict == "" {
		return body
	}
	candidates := []string{"`" + verdict + "`", verdict}
	for _, candidate := range candidates {
		if len(body) < len(candidate) || !strings.EqualFold(body[:len(candidate)], candidate) {
			continue
		}
		if len(body) > len(candidate) {
			next, _ := utf8.DecodeRuneInString(body[len(candidate):])
			if !isDecisionVerdictBoundary(next) {
				continue
			}
		}
		rest := strings.TrimSpace(body[len(candidate):])
		rest = strings.TrimLeft(rest, " \t\r\n-:：—–，,。.;；")
		return strings.TrimSpace(rest)
	}
	return body
}

func isDecisionVerdictBoundary(r rune) bool {
	switch r {
	case ' ', '\t', '\r', '\n', '-', ':', '：', '—', '–', '，', ',', '。', '.', ';', '；':
		return true
	default:
		return false
	}
}

func renderAnswerDocV2ExactResolution(b *strings.Builder, exact *types.AnswerExactResolution, lang answerDocLang) {
	if exact == nil || exact.Status == "" {
		return
	}
	line := exactResolutionDisplayLine(exact, lang)
	if strings.TrimSpace(line) == "" {
		return
	}
	fmt.Fprintf(b, "> %s\n\n", line)
}

func exactResolutionDisplayLine(exact *types.AnswerExactResolution, lang answerDocLang) string {
	if exact == nil {
		return ""
	}
	anchor := strings.TrimSpace(exact.Anchor)
	context := exact.ContextMode == types.AnswerExactResolutionContextGroundedOnly
	if lang == answerDocLangZH {
		var line string
		switch exact.Status {
		case types.AnswerExactResolutionExactMatch:
			if anchor != "" {
				line = fmt.Sprintf("精确目标已命中：`%s`。", anchor)
			} else {
				line = "精确目标已命中。"
			}
		case types.AnswerExactResolutionAliasMatch:
			if anchor != "" {
				line = fmt.Sprintf("未找到完全一致的精确目标，但已验证等价/别名锚点：`%s`。", anchor)
			} else {
				line = "未找到完全一致的精确目标，但已验证等价/别名锚点。"
			}
		case types.AnswerExactResolutionAbsent:
			line = "当前已验证范围内未找到完全一致的精确目标。"
		default:
			return ""
		}
		if context {
			line += " 下文的相关内容仅作为已落地上下文，不代表精确命中。"
		}
		return line
	}
	var line string
	switch exact.Status {
	case types.AnswerExactResolutionExactMatch:
		if anchor != "" {
			line = fmt.Sprintf("Exact target resolved: `%s`.", anchor)
		} else {
			line = "Exact target resolved."
		}
	case types.AnswerExactResolutionAliasMatch:
		if anchor != "" {
			line = fmt.Sprintf("No exact target match was found, but a verified alias/equivalent anchor was resolved: `%s`.", anchor)
		} else {
			line = "No exact target match was found, but a verified alias/equivalent anchor was resolved."
		}
	case types.AnswerExactResolutionAbsent:
		line = "No exact target match was found within the verified scope."
	default:
		return ""
	}
	if context {
		line += " Related content below is grounded context only, not an exact match."
	}
	return line
}

func renderAnswerDocV2ScopeDisclosure(b *strings.Builder, disclosure types.ScopeDisclosureKind, lang answerDocLang, seen map[types.ScopeDisclosureKind]bool) {
	if disclosure == types.ScopeDisclosureUnknown || !disclosure.IsValid() {
		return
	}
	if seen != nil {
		if seen[disclosure] {
			return
		}
		seen[disclosure] = true
	}
	line := scopeDisclosureDisplayLine(disclosure, lang)
	if strings.TrimSpace(line) == "" {
		return
	}
	fmt.Fprintf(b, "> %s\n\n", line)
}

func scopeDisclosureDisplayLine(disclosure types.ScopeDisclosureKind, lang answerDocLang) string {
	if lang == answerDocLangZH {
		switch disclosure {
		case types.ScopeDisclosureInactiveScopeNamed:
			return "范围说明：答案已显式标注当前活跃仓范围之外的相关子仓。"
		case types.ScopeDisclosureOutOfActiveScope:
			return "范围说明：目标不在当前活跃仓范围内，本回答只覆盖本次已激活的仓库集合。"
		case types.ScopeDisclosureRequiresWorkspaceAdjust:
			return "范围说明：需要调整活跃仓库范围后再验证这个目标。"
		default:
			return ""
		}
	}
	switch disclosure {
	case types.ScopeDisclosureInactiveScopeNamed:
		return "Scope note: the answer explicitly names relevant sub-repositories outside the current active set."
	case types.ScopeDisclosureOutOfActiveScope:
		return "Scope note: the target is outside the current active repository set; this answer only covers the repositories active in this run."
	case types.ScopeDisclosureRequiresWorkspaceAdjust:
		return "Scope note: adjust the active repository set before verifying this target."
	default:
		return ""
	}
}

func renderV2BlockTable(b *strings.Builder, blk types.AnswerBlock, _ *types.AnswerDocumentV2, lang answerDocLang) {
	if blk.RuntimeMeasurement != nil {
		renderV2RuntimeMeasurementTable(b, blk, lang)
		return
	}
	if heading := renderV2AuthoredOrSourceInventoryHeading(blk); heading != "" {
		renderV2ListOrTableHeading(b, blk, heading)
	}
	if text := renderUserSurfaceText(blk.Text); text != "" {
		b.WriteString(text)
		b.WriteString("\n\n")
		if types.AnswerTextLooksLikeMarkdownTable(text) {
			return
		}
	}
	if text := renderV2TableItemMarkdownText(blk); text != "" {
		b.WriteString(text)
		b.WriteString("\n\n")
		return
	}
	if len(blk.Items) == 0 {
		return
	}
	if renderV2StructuredTable(b, blk, lang) {
		return
	}
	rendered := 0
	for _, it := range blk.Items {
		if strings.TrimSpace(it.Label) == "" && strings.TrimSpace(it.Text) == "" {
			continue
		}
		rendered++
	}
	if rendered == 0 {
		return
	}
	labelHeader, detailHeader := renderV2TableFallbackHeaders(lang)
	fmt.Fprintf(b, "| %s | %s |\n|---|---|\n", labelHeader, detailHeader)
	for _, it := range blk.Items {
		label := strings.TrimSpace(it.Label)
		text := strings.TrimSpace(it.Text)
		if label == "" && text == "" {
			continue
		}
		fmt.Fprintf(b, "| %s | %s |\n", escapePipe(label), escapePipe(text))
	}
	b.WriteString("\n")
}

func renderV2TableText(blk types.AnswerBlock) string {
	text := renderUserSurfaceText(blk.Text)
	if text != "" && types.AnswerTextLooksLikeMarkdownTable(text) {
		return text
	}
	return renderV2TableItemMarkdownText(blk)
}

func renderV2TableItemMarkdownText(blk types.AnswerBlock) string {
	var parts []string
	seen := make(map[string]bool)
	for _, it := range blk.Items {
		for _, raw := range []string{it.Label, it.Text} {
			candidate := renderUserSurfaceText(raw)
			if candidate == "" || !types.AnswerTextLooksLikeMarkdownTable(candidate) {
				continue
			}
			key := strings.TrimSpace(candidate)
			if seen[key] {
				continue
			}
			seen[key] = true
			parts = append(parts, candidate)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n")
}

func renderV2StructuredTable(b *strings.Builder, blk types.AnswerBlock, lang answerDocLang) bool {
	columns := renderV2NormalizeTableStrings(blk.Columns)
	hasStructuredCarrier := len(columns) > 0
	rows := make([]renderV2TableRow, 0, len(blk.Items))
	hasLabel := false
	maxCells := 0
	for _, it := range blk.Items {
		label := strings.TrimSpace(it.Label)
		if len(renderV2NormalizeTableStrings(it.Cells)) > 0 {
			hasStructuredCarrier = true
		}
		cells := renderV2TableItemCells(it)
		if label == "" && len(cells) == 0 {
			continue
		}
		if label != "" {
			hasLabel = true
		}
		if len(cells) > maxCells {
			maxCells = len(cells)
		}
		rows = append(rows, renderV2TableRow{label: label, cells: cells})
	}
	if !hasStructuredCarrier || len(rows) == 0 || (len(columns) == 0 && maxCells == 0) {
		return false
	}
	headers := renderV2StructuredTableHeaders(columns, hasLabel, maxCells, lang)
	if len(headers) == 0 {
		return false
	}
	renderRows := make([][]string, 0, len(rows))
	for _, row := range rows {
		cells := make([]string, 0, len(headers))
		if hasLabel {
			cells = append(cells, row.label)
		}
		cells = append(cells, row.cells...)
		for len(cells) < len(headers) {
			cells = append(cells, "")
		}
		if len(cells) > len(headers) {
			cells = cells[:len(headers)]
		}
		renderRows = append(renderRows, cells)
	}
	headers, renderRows = renderV2CompactEmptyStructuredColumns(headers, renderRows)
	if len(headers) == 0 {
		return false
	}
	fmt.Fprintf(b, "| %s |\n", strings.Join(renderV2EscapedTableCells(headers), " | "))
	b.WriteString("|")
	for range headers {
		b.WriteString("---|")
	}
	b.WriteString("\n")
	for _, cells := range renderRows {
		fmt.Fprintf(b, "| %s |\n", strings.Join(renderV2EscapedTableCells(cells), " | "))
	}
	b.WriteString("\n")
	return true
}

type renderV2TableRow struct {
	label string
	cells []string
}

func renderV2TableItemCells(it types.AnswerBlockItem) []string {
	cells := renderV2NormalizeTableStrings(it.Cells)
	text := strings.TrimSpace(it.Text)
	if len(cells) == 0 {
		if text == "" {
			return nil
		}
		return []string{text}
	}
	if text != "" && !renderV2TableCellsContain(cells, text) {
		cells = append(cells, text)
	}
	return cells
}

func renderV2TableCellsContain(cells []string, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return true
	}
	for _, cell := range cells {
		if strings.TrimSpace(cell) == text {
			return true
		}
	}
	return false
}

func renderV2StructuredTableHeaders(columns []string, hasLabel bool, maxCells int, lang answerDocLang) []string {
	if hasLabel {
		switch {
		case len(columns) == maxCells+1:
			return renderV2FillTableHeaders(columns, len(columns), lang, true)
		case len(columns) >= maxCells+1 && maxCells > 0:
			return renderV2FillTableHeaders(columns[:maxCells+1], maxCells+1, lang, true)
		case maxCells == 0 && len(columns) > 0:
			return renderV2FillTableHeaders(columns[:1], 1, lang, true)
		case len(columns) > 0:
			headers := append([]string{renderV2TableRowHeader(lang)}, columns...)
			return renderV2FillTableHeaders(headers, maxCells+1, lang, true)
		default:
			return renderV2FillTableHeaders([]string{renderV2TableRowHeader(lang)}, maxCells+1, lang, true)
		}
	}
	width := maxCells
	if len(columns) > width {
		width = len(columns)
	}
	return renderV2FillTableHeaders(columns, width, lang, false)
}

func renderV2CompactEmptyStructuredColumns(headers []string, rows [][]string) ([]string, [][]string) {
	if len(headers) == 0 || len(rows) == 0 {
		return headers, rows
	}
	keep := make([]bool, len(headers))
	kept := 0
	for col := range headers {
		for _, row := range rows {
			if col < len(row) && strings.TrimSpace(row[col]) != "" {
				keep[col] = true
				kept++
				break
			}
		}
	}
	if kept == 0 {
		keep[0] = true
		kept = 1
	}
	if kept == len(headers) {
		return headers, rows
	}
	outHeaders := make([]string, 0, kept)
	for col, h := range headers {
		if keep[col] {
			outHeaders = append(outHeaders, h)
		}
	}
	outRows := make([][]string, 0, len(rows))
	for _, row := range rows {
		out := make([]string, 0, kept)
		for col := range headers {
			if !keep[col] {
				continue
			}
			if col < len(row) {
				out = append(out, row[col])
			} else {
				out = append(out, "")
			}
		}
		outRows = append(outRows, out)
	}
	return outHeaders, outRows
}

func renderV2FillTableHeaders(headers []string, width int, lang answerDocLang, hasLabel bool) []string {
	if width <= 0 {
		return nil
	}
	out := append([]string(nil), headers...)
	for len(out) < width {
		out = append(out, renderV2SyntheticTableHeader(len(out), width, lang, hasLabel))
	}
	for i, h := range out {
		if strings.TrimSpace(h) == "" {
			out[i] = renderV2SyntheticTableHeader(i, width, lang, hasLabel)
		}
	}
	return out
}

func renderV2SyntheticTableHeader(index, width int, lang answerDocLang, hasLabel bool) string {
	if hasLabel && index == 0 {
		return renderV2TableRowHeader(lang)
	}
	if width == 2 && hasLabel && index == 1 {
		_, detail := renderV2TableFallbackHeaders(lang)
		return detail
	}
	if lang == answerDocLangZH {
		return fmt.Sprintf("列 %d", index+1)
	}
	return fmt.Sprintf("Column %d", index+1)
}

func renderV2TableRowHeader(lang answerDocLang) string {
	label, _ := renderV2TableFallbackHeaders(lang)
	return label
}

func renderV2NormalizeTableStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.TrimSpace(s)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func renderV2EscapedTableCells(cells []string) []string {
	out := make([]string, len(cells))
	for i, cell := range cells {
		out[i] = escapePipe(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(cell), "\r\n", "\n"), "\n", "<br>"))
	}
	return out
}

func renderV2TableFallbackHeaders(lang answerDocLang) (string, string) {
	if lang == answerDocLangZH {
		return "项目", "说明"
	}
	return "Item", "Details"
}

func renderV2BlockDiagram(b *strings.Builder, blk types.AnswerBlock, lang answerDocLang) {
	if blk.Diagram == nil {
		return
	}
	d := blk.Diagram
	body := normalizeDiagramBodyForRender(d.Body)
	if body == "" {
		return
	}
	if strings.TrimSpace(blk.Title) != "" {
		fmt.Fprintf(b, "**%s**\n\n", blk.Title)
	}
	if text := renderUserSurfaceProseText(blk.Text); text != "" {
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	diagramLang := strings.TrimSpace(d.Language)
	if diagramLang == "" {
		diagramLang = "mermaid"
	}
	fmt.Fprintf(b, "```%s\n%s\n```\n\n", diagramLang, body)
	if blk.RequestedRelationScope == types.DiagramRelationScopePartialUnproven {
		if lang == answerDocLangZH {
			b.WriteString("**关系覆盖范围：** 当前图仅展示已有证据支持的局部关系；现有证据尚未证明这些片段构成用户所请求的完整端到端关系。\n\n")
		} else {
			b.WriteString("**Relationship coverage:** This diagram shows only locally proved relations; current evidence does not yet prove that these segments form the complete requested end-to-end relation.\n\n")
		}
	}
	if len(blk.ParticipantBoundaries) > 0 {
		unmapped, nativeRelations := blk.NativeDiagramCoverage()
		unmappedSet := make(map[string]bool, len(unmapped))
		for i, participant := range unmapped {
			unmappedSet[participant] = true
			unmapped[i] = "`" + participant + "`"
		}
		if len(unmapped) > 0 {
			if lang == answerDocLangZH {
				fmt.Fprintf(b, "**未证关系边界 · 业务身份对应尚未核实：** %s。该限制针对业务角色与记录中线程的对应，不否定本图已验证的 %d 条线程关系；不能仅凭显示标签推断角色对应或额外因果连接。\n\n", strings.Join(unmapped, "、"), nativeRelations)
			} else {
				fmt.Fprintf(b, "**Unproven relation boundaries · Business-role mapping remains unverified:** %s. This limits the mapping from requested roles to native threads, not the %d verified native relations in this diagram. Display labels cannot establish that mapping or additional causal links.\n\n", strings.Join(unmapped, ", "), nativeRelations)
			}
		}
		participants := make([]string, 0, len(blk.ParticipantBoundaries))
		for _, boundary := range blk.ParticipantBoundaries {
			if boundary.Status != types.DiagramParticipantBoundaryUnproven || strings.TrimSpace(boundary.Participant) == "" || unmappedSet[boundary.Participant] {
				continue
			}
			participants = append(participants, "`"+strings.TrimSpace(boundary.Participant)+"`")
		}
		if len(participants) > 0 {
			if lang == answerDocLangZH {
				fmt.Fprintf(b, "**未证关系边界：** %s（图中保留已证局部事实或包含关系，但当前证据未证明用户所请求的有向关系；不得据此补画连接）。\n\n", strings.Join(participants, "、"))
			} else {
				fmt.Fprintf(b, "**Unproven relation boundaries:** %s (the diagram may retain proved local facts or containment, but current evidence does not prove the requested directed relation; no connecting edge may be inferred).\n\n", strings.Join(participants, ", "))
			}
		}
	}
}

const (
	maxAnswerDisplayAttachments = 4
	// maxAnswerDisplayBodyRunes is a protective ceiling only — it must dwarf
	// any REAL answer shape. TRUNC 批 (P1, §29.10-1, 2026-07-09): the old
	// 16000-rune value silently amputated huadong_792's preserved first
	// draft mid-body with a bare "..." (witness cut byte-exact at rune
	// 16000) — a full multi-window trace draft runs 2-4 万 runes. 200000
	// is pinned as a ratchet by TestTRUNCDisplayBodyCapRatchet; when the
	// ceiling does fire, trimDisplayAttachmentBody now returns a typed
	// truncation signal and the renderer appends an explicit disclosure
	// (total + shown rune counts) — customer-facing answers never
	// silently truncate.
	maxAnswerDisplayBodyRunes = 200000
)

func renderAnswerDisplayAttachments(doc *types.AnswerDocumentV2, attachments []types.AnswerDisplayAttachment, lang answerDocLang) string {
	if len(attachments) == 0 {
		return ""
	}
	seen := answerDocumentVisibleAttachmentIndex(doc, lang)
	var b strings.Builder
	rendered := 0
	skipped := 0
	// P2-1 (§29.47.1 follow-up, 2026-07-12): the panel lead-in forks on the
	// typed Source class — preserved MODEL output keeps the incumbent
	// model-provenance wording; SYSTEM-authored deterministic content (the
	// cross-check appendix, review notes) opens under the system's own
	// voice. Two passes, model panel first (the historical order), one
	// shared dedupe index and one shared display cap across both.
	renderGroup := func(systemAuthored bool, panelStart string) {
		groupRendered := 0
		for _, att := range attachments {
			if att.SystemAuthored() != systemAuthored {
				continue
			}
			body, totalRunes, truncated := trimDisplayAttachmentBody(att.Body)
			if body == "" {
				continue
			}
			if seen.Contains(att.Kind, body) {
				continue
			}
			seen.Add(att.Kind, body)
			if rendered >= maxAnswerDisplayAttachments {
				skipped++
				continue
			}
			if groupRendered == 0 {
				start := panelStart
				// DISPLAY-HYG 二轮 catalog C6 (§29.104.18.1, 2026-07-17):
				// consecutive horizontal rules collapse — when the previous
				// group's closing rule already separates the panels, the next
				// panel's leading rule is redundant (witness L960/L962 double
				// `---`). Single-panel renders keep their bytes.
				if strings.HasSuffix(b.String(), "---\n\n") {
					start = strings.TrimPrefix(start, "---\n\n")
				}
				b.WriteString(start)
			}
			renderDisplayAttachment(&b, att, body, lang)
			if truncated {
				renderDisplayAttachmentTruncationNote(&b, totalRunes, lang)
			}
			groupRendered++
			rendered++
		}
		if groupRendered > 0 {
			b.WriteString(displayAttachmentPanelEnd())
		}
	}
	renderGroup(false, displayAttachmentPanelStart(lang))
	renderGroup(true, displaySystemAttachmentPanelStart(lang))
	if rendered == 0 {
		return ""
	}
	if skipped > 0 {
		renderDisplayAttachmentOmissionNote(&b, skipped, lang)
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

type displayAttachmentIndex struct {
	exact     map[string]bool
	plainText []string
}

func answerDocumentVisibleAttachmentIndex(doc *types.AnswerDocumentV2, lang answerDocLang) displayAttachmentIndex {
	seen := displayAttachmentIndex{exact: map[string]bool{}}
	if doc == nil {
		return seen
	}
	if full := strings.TrimSpace(RenderAnswerDocument(doc, answerDocLangCode(lang))); full != "" {
		seen.Add(types.AnswerDisplayAttachmentMarkdown, full)
		seen.Add(types.AnswerDisplayAttachmentText, full)
	}
	for _, blk := range doc.Blocks {
		if blk.Diagram != nil {
			body := normalizeDiagramBodyForRender(blk.Diagram.Body)
			if body != "" {
				seen.Add(types.AnswerDisplayAttachmentDiagram, body)
			}
		}
		if text := strings.TrimSpace(blk.Text); text != "" {
			seen.Add(types.AnswerDisplayAttachmentMarkdown, text)
			seen.Add(types.AnswerDisplayAttachmentText, text)
		}
	}
	return seen
}

func (idx *displayAttachmentIndex) Contains(kind, body string) bool {
	if idx == nil {
		return false
	}
	if idx.exact[displayAttachmentKey(kind, body)] {
		return true
	}
	if !displayAttachmentKindCanUsePlainTextDedup(kind) {
		return false
	}
	key := displayAttachmentPlainTextDedupKey(body)
	if key == "" {
		return false
	}
	for _, existing := range idx.plainText {
		if existing == key || strings.Contains(existing, key) {
			return true
		}
	}
	return false
}

func (idx *displayAttachmentIndex) Add(kind, body string) {
	if idx == nil {
		return
	}
	if idx.exact == nil {
		idx.exact = map[string]bool{}
	}
	idx.exact[displayAttachmentKey(kind, body)] = true
	if !displayAttachmentKindCanUsePlainTextDedup(kind) {
		return
	}
	if key := displayAttachmentPlainTextDedupKey(body); key != "" {
		idx.plainText = append(idx.plainText, key)
	}
}

func displayAttachmentKindCanUsePlainTextDedup(kind string) bool {
	return kind == types.AnswerDisplayAttachmentMarkdown || kind == types.AnswerDisplayAttachmentText || strings.TrimSpace(kind) == ""
}

func displayAttachmentPlainTextDedupKey(s string) string {
	s = renderUserSurfaceText(s)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	parts := make([]string, 0, len(lines))
	inFence := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if !inFence && answerDocMarkdownTableSeparatorLine(trimmed) {
			continue
		}
		parts = append(parts, displayAttachmentPlainLineKey(trimmed))
	}
	key := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
	if utf8.RuneCountInString(key) < 16 {
		return ""
	}
	return key
}

func answerDocMarkdownTableSeparatorLine(s string) bool {
	if s == "" || !strings.Contains(s, "|") {
		return false
	}
	for _, r := range s {
		switch r {
		case '|', '-', ':', ' ', '\t':
			continue
		default:
			return false
		}
	}
	return true
}

func displayAttachmentPlainLineKey(line string) string {
	line = strings.TrimSpace(line)
	for strings.HasPrefix(line, "#") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "#"))
	}
	for strings.HasPrefix(line, ">") {
		line = strings.TrimSpace(strings.TrimPrefix(line, ">"))
	}
	for strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
		line = strings.TrimSpace(line[2:])
	}
	if dot := strings.Index(line, ". "); dot > 0 {
		prefix := line[:dot]
		allDigits := true
		for _, r := range prefix {
			if !unicode.IsDigit(r) {
				allDigits = false
				break
			}
		}
		if allDigits {
			line = strings.TrimSpace(line[dot+2:])
		}
	}
	line = strings.ReplaceAll(line, "**", "")
	line = strings.ReplaceAll(line, "__", "")
	line = strings.ReplaceAll(line, "`", "")
	var b strings.Builder
	lastSpace := true
	for _, r := range line {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func answerDocLangCode(lang answerDocLang) string {
	if lang == answerDocLangZH {
		return "zh"
	}
	return "en"
}

func answerDocumentStructuredDiagramBodyKeys(doc *types.AnswerDocumentV2) map[string]bool {
	seen := map[string]bool{}
	if doc == nil {
		return seen
	}
	for _, blk := range doc.Blocks {
		if blk.Kind != types.BlockDiagram || blk.Diagram == nil {
			continue
		}
		if key := diagramBodyDedupKey(blk.Diagram.Body); key != "" {
			seen[key] = true
		}
	}
	return seen
}

func stripDuplicateStructuredDiagramFencesFromBlock(blk types.AnswerBlock, diagramBodies map[string]bool) types.AnswerBlock {
	if len(diagramBodies) == 0 {
		return blk
	}
	blk.Text = stripDuplicateStructuredDiagramFences(blk.Text, diagramBodies)
	for i := range blk.Items {
		blk.Items[i].Label = stripDuplicateStructuredDiagramFences(blk.Items[i].Label, diagramBodies)
		blk.Items[i].Text = stripDuplicateStructuredDiagramFences(blk.Items[i].Text, diagramBodies)
	}
	return blk
}

func stripDuplicateStructuredDiagramFences(text string, diagramBodies map[string]bool) string {
	if strings.TrimSpace(text) == "" || len(diagramBodies) == 0 || !strings.Contains(text, "```") {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "```") {
			out = append(out, line)
			i++
			continue
		}
		info := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
		end := -1
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "```" {
				end = j
				break
			}
		}
		if end < 0 {
			out = append(out, line)
			i++
			continue
		}
		body := strings.Join(lines[i+1:end], "\n")
		if answerDocFenceCanDedupStructuredDiagram(info) && diagramBodies[diagramBodyDedupKey(body)] {
			i = end + 1
			continue
		}
		out = append(out, lines[i:end+1]...)
		i = end + 1
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func answerDocFenceCanDedupStructuredDiagram(info string) bool {
	info = strings.TrimSpace(info)
	if info == "" {
		return true
	}
	fields := strings.Fields(info)
	if len(fields) == 0 {
		return true
	}
	return strings.EqualFold(fields[0], "mermaid")
}

func renderDisplayAttachment(b *strings.Builder, att types.AnswerDisplayAttachment, body string, lang answerDocLang) {
	title := strings.TrimSpace(att.Title)
	switch att.Kind {
	case types.AnswerDisplayAttachmentDiagram:
		body = normalizeDiagramBodyForRender(body)
		if body == "" {
			return
		}
		if title == "" {
			if lang == answerDocLangZH {
				title = "保留的图"
			} else {
				title = "Preserved diagram"
			}
		}
		fmt.Fprintf(b, "#### %s\n\n", title)
		fenceLang := strings.TrimSpace(att.Language)
		if fenceLang == "" {
			fenceLang = "mermaid"
		}
		fmt.Fprintf(b, "```%s\n%s\n```\n\n", fenceLang, body)
	default:
		if title == "" {
			if lang == answerDocLangZH {
				title = "保留的原文"
			} else {
				title = "Preserved text"
			}
		}
		fmt.Fprintf(b, "#### %s\n\n%s\n\n", title, renderUserSurfaceText(body))
	}
}

func renderDisplayAttachmentOmissionNote(b *strings.Builder, skipped int, lang answerDocLang) {
	if skipped <= 0 {
		return
	}
	if lang == answerDocLangZH {
		fmt.Fprintf(b, "> 另有 %d 条保留内容未显示，以避免答案面板过长；结构化答案主体不受影响。\n\n", skipped)
		return
	}
	fmt.Fprintf(b, "> %d additional preserved item(s) were not shown to keep the answer panel readable; the structured answer body is unaffected.\n\n", skipped)
}

func displayAttachmentPanelStart(lang answerDocLang) string {
	if lang == answerDocLangZH {
		return "---\n\n> **系统保留内容**\n>\n> 下面内容来自模型已生成但未能完整进入结构化答案的输出，系统按原文保留展示；这部分不是上方已校验结构化答案的主体，请按补充参考阅读。\n\n"
	}
	return "---\n\n> **System-preserved content**\n>\n> The following content was generated by the model but could not be fully preserved in the structured answer. It is shown verbatim as supplemental reference, not as part of the validated structured answer above.\n\n"
}

// displaySystemAttachmentPanelStart is the SYSTEM-authored group's lead-in
// (P2-1): deterministic system-voice content is never introduced as
// preserved model output.
func displaySystemAttachmentPanelStart(lang answerDocLang) string {
	if lang == answerDocLangZH {
		return "---\n\n> **系统生成内容**\n>\n> 以下为系统生成的确定性内容（校验附注、审阅备注等），不属于模型撰写的正文；请与上方结构化答案对照参考。\n\n"
	}
	return "---\n\n> **System-generated content**\n>\n> The following is deterministic content generated by the system (cross-check notes, review notes); it is not part of the model-authored answer body and is provided for reference alongside the structured answer above.\n\n"
}

func displayAttachmentPanelEnd() string {
	return "---\n\n"
}

// trimDisplayAttachmentBody bounds one attachment body at the protective
// ceiling. TRUNC 批 (§29.10-1): the legacy shape returned the cut body with a
// bare "\n..." — the huadong_792 witness's silent mid-draft amputation. The
// truncation is now a typed return (trimmed body, total rune count, fired
// flag) so the caller renders an EXPLICIT disclosure instead of a bare
// ellipsis; the trimmed body itself carries no marker.
func trimDisplayAttachmentBody(body string) (string, int, bool) {
	body = strings.TrimSpace(body)
	if body == "" {
		return "", 0, false
	}
	rs := []rune(body)
	if len(rs) <= maxAnswerDisplayBodyRunes {
		return body, len(rs), false
	}
	return strings.TrimRight(string(rs[:maxAnswerDisplayBodyRunes]), "\n"), len(rs), true
}

// renderDisplayAttachmentTruncationNote appends the explicit truncation
// disclosure for one over-ceiling attachment body. Customer-facing answers
// never silently truncate: the note states the total and shown rune counts
// in the answer language (TRUNC §29.10-1 修根,取代 witness 的裸 "..." 行).
func renderDisplayAttachmentTruncationNote(b *strings.Builder, totalRunes int, lang answerDocLang) {
	if lang == answerDocLangZH {
		fmt.Fprintf(b, "> ⚠ 此条保留内容过长已被截断：原文共 %d 字符，此处仅显示前 %d 字符；上方已校验结构化答案主体不受影响。\n\n", totalRunes, maxAnswerDisplayBodyRunes)
		return
	}
	fmt.Fprintf(b, "> ⚠ This preserved item was truncated for display: %d characters total, only the first %d are shown; the validated structured answer above is unaffected.\n\n", totalRunes, maxAnswerDisplayBodyRunes)
}

func displayAttachmentKey(kind, body string) string {
	if strings.EqualFold(strings.TrimSpace(kind), types.AnswerDisplayAttachmentDiagram) {
		body = diagramBodyDedupKey(body)
	}
	return strings.ToLower(strings.TrimSpace(kind)) + "\x00" + strings.TrimSpace(body)
}

func normalizeDiagramBodyForRender(body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	if !strings.HasPrefix(body, "```") {
		return mermaidcompat.NormalizeSourceForMarkdown(body)
	}
	lines := strings.Split(body, "\n")
	if len(lines) < 2 {
		return body
	}
	first := strings.TrimSpace(lines[0])
	last := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(first, "```") || last != "```" {
		return body
	}
	inner := strings.Join(lines[1:len(lines)-1], "\n")
	return mermaidcompat.NormalizeSourceForMarkdown(strings.TrimSpace(inner))
}

func diagramBodyDedupKey(body string) string {
	body = normalizeDiagramBodyForRender(body)
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	return strings.TrimSpace(body)
}

func renderV2BlockCaveat(b *strings.Builder, blk types.AnswerBlock, _ answerDocLang) {
	body := renderUserSurfaceProseText(blk.Text)
	if body == "" {
		return
	}
	// Caveat blocks are rendered with a leading marker so the user
	// can spot them at a glance. Mirror the docs/architecture.md
	// guidance: caveats are out-of-band notes, not principal answer.
	if strings.TrimSpace(blk.Title) != "" {
		fmt.Fprintf(b, "> **%s** %s\n\n", blk.Title, body)
		return
	}
	fmt.Fprintf(b, "> %s\n\n", body)
}

// renderV2BlockItem returns the inline string for one item: Label
// + optional Text + optional Cells + optional citation marker. Used by
// ordered / bullet / section lists.
func renderV2BlockItem(it types.AnswerBlockItem, doc *types.AnswerDocumentV2, _ answerDocLang) string {
	parts := make([]string, 0, 3)
	if l := renderUserSurfaceText(it.Label); l != "" {
		parts = append(parts, "**"+l+"**")
	}
	if t := renderUserSurfaceProseText(it.Text); t != "" {
		parts = append(parts, t)
	}
	if len(it.Cells) > 0 {
		cells := make([]string, 0, len(it.Cells))
		for _, cell := range it.Cells {
			if visible := renderUserSurfaceText(cell); visible != "" {
				cells = append(cells, visible)
			}
		}
		if len(cells) > 0 {
			// Accepted section/list cells remain visible alongside Label/Text;
			// a row label or prose body must not hide the other authored values.
			// The renderer contributes only a neutral delimiter; every visible
			// value remains model-authored and in original order, even repeats.
			parts = append(parts, strings.Join(cells, " | "))
		}
	}
	out := strings.Join(parts, " — ")
	if strings.TrimSpace(out) == "" {
		return ""
	}
	if doc != nil {
		cites := make([]string, 0, 1+len(it.CitationRefs))
		for _, ref := range types.AnswerBlockItemCitationRefs(it) {
			if ref < 0 || ref >= len(doc.Citations) {
				continue
			}
			if cite := renderCitationDisplay(doc.Citations[ref]); cite != "" {
				cites = append(cites, cite)
			}
		}
		if len(cites) > 0 {
			out = out + " (" + strings.Join(cites, "; ") + ")"
		}
	}
	return out
}

// blockTopCitation pulls the first valid citation reference from a
// block's items[] / claim_uses[]. Returns "" when no usable cite
// exists.
func blockTopCitation(blk types.AnswerBlock, doc *types.AnswerDocumentV2) string {
	if doc == nil {
		return ""
	}
	for _, it := range blk.Items {
		for _, ref := range types.AnswerBlockItemCitationRefs(it) {
			if ref >= 0 && ref < len(doc.Citations) {
				return renderCitationDisplay(doc.Citations[ref])
			}
		}
	}
	return ""
}

func renderAnswerDocV2Caveats(b *strings.Builder, caveats []string, lang answerDocLang) {
	heading := "**Caveats:**"
	if lang == answerDocLangZH {
		heading = "**说明**："
	}
	fmt.Fprintf(b, "\n%s\n\n", heading)
	for _, c := range caveats {
		fmt.Fprintf(b, "- %s\n", strings.TrimSpace(c))
	}
}

func renderAnswerDocV2MissingRequestedRoles(b *strings.Builder, roles []types.AnswerMissingRequestedRole, lang answerDocLang) {
	if len(roles) == 0 {
		return
	}
	if lang == answerDocLangZH {
		b.WriteString("\n**缺失的请求层**：\n\n")
	} else {
		b.WriteString("\n**Missing requested layers:**\n\n")
	}
	for _, role := range roles {
		line := renderMissingRequestedRoleLine(role, lang)
		if strings.TrimSpace(line) == "" {
			continue
		}
		fmt.Fprintf(b, "- %s\n", line)
	}
	b.WriteString("\n")
}

func renderMissingRequestedRoleLine(role types.AnswerMissingRequestedRole, lang answerDocLang) string {
	label := strings.TrimSpace(role.Label)
	switch role.Role {
	case types.EvidenceDiagramRoleConfig:
		if lang == answerDocLangZH {
			if label != "" {
				return fmt.Sprintf("%s 层没有为这个精确目标提供匹配的配置项。", label)
			}
			return "配置文件层没有为这个精确目标提供匹配的配置项。"
		}
		if label != "" {
			return fmt.Sprintf("No %s entry binds this exact target.", label)
		}
		return "No config-file entry binds this exact target."
	case types.EvidenceDiagramRoleOverride:
		if strings.EqualFold(label, "cli") {
			if lang == answerDocLangZH {
				return "CLI 标志或命令行覆盖层未绑定这个精确目标。"
			}
			return "No CLI flag or command-line override binding exists for this exact target."
		}
		if lang == answerDocLangZH {
			if label != "" {
				return fmt.Sprintf("%s 覆盖层未绑定这个精确目标。", label)
			}
			return "覆盖层未绑定这个精确目标。"
		}
		if label != "" {
			return fmt.Sprintf("No %s override binding exists for this exact target.", label)
		}
		return "No override binding exists for this exact target."
	case types.EvidenceDiagramRoleDefault:
		if lang == answerDocLangZH {
			if label != "" {
				return fmt.Sprintf("%s 层没有为这个精确目标提供默认绑定。", label)
			}
			return "代码默认层没有为这个精确目标提供绑定。"
		}
		if label != "" {
			return fmt.Sprintf("No %s binding exists for this exact target.", label)
		}
		return "No code-default binding exists for this exact target."
	case types.EvidenceDiagramRoleRuntime:
		if lang == answerDocLangZH {
			if label != "" {
				return fmt.Sprintf("%s 层没有为这个精确目标提供运行时绑定。", label)
			}
			return "运行时层没有为这个精确目标提供绑定。"
		}
		if label != "" {
			return fmt.Sprintf("No %s binding exists for this exact target.", label)
		}
		return "No runtime binding exists for this exact target."
	default:
		return ""
	}
}

func renderAnswerDocV2Citations(b *strings.Builder, citations []types.Citation, lang answerDocLang) {
	if lang == answerDocLangZH {
		b.WriteString("\n**引用**：\n\n")
	} else {
		b.WriteString("\n**Citations:**\n\n")
	}
	for _, c := range citations {
		fmt.Fprintf(b, "- %s\n", renderCitationDisplay(c))
	}
}

func renderAnswerDocV2Snippets(b *strings.Builder, snippets []types.CodeSnippet, lang answerDocLang) {
	if lang == answerDocLangZH {
		b.WriteString("\n**关键代码**：\n\n")
	} else {
		b.WriteString("\n**Key snippets:**\n\n")
	}
	for _, s := range snippets {
		header := s.File
		if s.StartLine > 0 {
			header = fmt.Sprintf("%s:%d", s.File, s.StartLine)
			if s.EndLine > s.StartLine {
				header = fmt.Sprintf("%s-%d", header, s.EndLine)
			}
		}
		fmt.Fprintf(b, "📄 **`%s`**\n\n```%s\n%s\n```\n\n", header, s.Language, s.Code)
	}
}

// escapePipe replaces unescaped pipe characters in markdown table
// cells so a Label / Text containing "|" doesn't break the table.
func escapePipe(s string) string {
	return strings.ReplaceAll(s, "|", "\\|")
}

func renderUserSurfaceText(s string) string {
	s = StripAuthorityArtifactsForRender(s)
	s = normalizeMermaidFencesForAnswerMarkdown(s)
	return strings.TrimSpace(s)
}

// renderUserSurfaceProseText performs one display-only recovery that is safe
// for narrative fields: JSON models occasionally emit the four literal bytes
// `\\n\\n` where they meant a Markdown paragraph break.  The structured value
// remains untouched; only its rendered prose form receives real newlines.
//
// This intentionally is not part of renderUserSurfaceText. Scalar values,
// table cells, relation labels, evidence literals, snippets, and Mermaid bodies
// must remain byte-faithful. Inline and fenced code inside a prose field are
// likewise excluded so a visible escape sequence in an example is preserved.
func renderUserSurfaceProseText(s string) string {
	s = renderUserSurfaceText(s)
	return strings.TrimSpace(normalizeLiteralParagraphEscapesInProse(s))
}

func normalizeLiteralParagraphEscapesInProse(s string) string {
	if !strings.Contains(s, `\n\n`) {
		return s
	}

	var out strings.Builder
	out.Grow(len(s))
	inFence := false
	var fenceChar byte
	fenceWidth := 0
	inlineTicks := 0

	for _, line := range strings.SplitAfter(s, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if width, ch := markdownFenceMarker(trimmed); width >= 3 {
			if !inFence {
				inFence = true
				fenceChar = ch
				fenceWidth = width
			} else if ch == fenceChar && width >= fenceWidth {
				inFence = false
				fenceChar = 0
				fenceWidth = 0
			}
			out.WriteString(line)
			continue
		}
		if inFence {
			out.WriteString(line)
			continue
		}

		for i := 0; i < len(line); {
			if line[i] == '`' {
				j := i + 1
				for j < len(line) && line[j] == '`' {
					j++
				}
				width := j - i
				if inlineTicks == 0 {
					inlineTicks = width
				} else if inlineTicks == width {
					inlineTicks = 0
				}
				out.WriteString(line[i:j])
				i = j
				continue
			}
			if inlineTicks == 0 && strings.HasPrefix(line[i:], `\n\n`) {
				out.WriteString("\n\n")
				i += len(`\n\n`)
				continue
			}
			out.WriteByte(line[i])
			i++
		}
	}
	return out.String()
}

func markdownFenceMarker(line string) (int, byte) {
	if len(line) < 3 || (line[0] != '`' && line[0] != '~') {
		return 0, 0
	}
	ch := line[0]
	i := 1
	for i < len(line) && line[i] == ch {
		i++
	}
	return i, ch
}

func normalizeMermaidFencesForAnswerMarkdown(text string) string {
	if text == "" || !strings.Contains(text, "```") || !mayContainMermaid(text) {
		return text
	}
	return fencedBlockRe.ReplaceAllStringFunc(text, func(match string) string {
		nl := strings.Index(match, "\n")
		if nl < 0 {
			return match
		}
		infoLine := strings.TrimSpace(match[3:nl])
		bodyEnd := strings.LastIndex(match, "\n```")
		if bodyEnd <= nl {
			return match
		}
		body := match[nl+1 : bodyEnd]
		full, ok := answerDocCanonicalMermaidBody(infoLine, body)
		if !ok {
			return match
		}
		full = strings.TrimSpace(mermaidcompat.NormalizeSourceForMarkdown(full))
		if full == "" {
			return match
		}
		return "```mermaid\n" + full + "\n```"
	})
}

func answerDocCanonicalMermaidBody(info, body string) (string, bool) {
	if strings.HasPrefix(info, "mermaid") {
		if directive, _ := mermaidInfoLineDirective(info); directive != "" &&
			firstMermaidKeywordIn(firstNonEmptyTrimmed(body)) == "" {
			if strings.TrimSpace(body) == "" {
				return directive, true
			}
			return directive + "\n" + strings.TrimRight(body, "\n"), true
		}
		return strings.TrimRight(body, "\n"), true
	}
	if kw := firstMermaidKeywordIn(info); kw != "" {
		_ = kw
		if strings.TrimSpace(body) == "" {
			return info, true
		}
		return info + "\n" + strings.TrimRight(body, "\n"), true
	}
	if (info == "" || strings.EqualFold(info, "text")) && looksLikeMermaidBody(body) {
		return strings.TrimRight(body, "\n"), true
	}
	return "", false
}
