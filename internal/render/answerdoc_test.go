package render

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestRenderV2_TraceAnswerStartsWithOneConclusion(t *testing.T) {
	const details = "帧内各阶段的量测见下文。"
	single := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{
		{ID: "summary", Kind: types.BlockSummary, Text: "这帧的主要问题是主线程计算量过高：布局阶段独占 113.437 ms CPU 时间。\n\n" + details},
	}}
	if got := RenderAnswerDocument(single, "zh"); !strings.HasPrefix(got, "这帧的主要问题是主线程计算量过高：布局阶段独占 113.437 ms CPU 时间。\n\n"+details) {
		t.Fatalf("expected the named work to remain in the opening sentence: %s", got)
	}
	fact := func(metric string, baseline, target int64) *types.TraceComparisonFact {
		delta := target - baseline
		return &types.TraceComparisonFact{Metric: metric, Status: "available", Delta: &delta,
			Baseline: &types.TraceComparisonMeasurement{ID: metric + "_baseline", Value: &baseline},
			Current:  &types.TraceComparisonMeasurement{ID: metric + "_target", Value: &target}}
	}
	pair := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{
		{ID: "summary", Kind: types.BlockSummary, Text: "这两份 Trace 的主要差异是：目标帧比基线长 117.692 ms。\n\n" + details},
	}, VerifiedTraceComparison: &types.TraceFrameComparisonEvidence{
		Window: fact("frame.window", 117692000, 122469000),
		States: []*types.TraceComparisonFact{
			fact("thread.running_wall_time", 47145000, 48424000),
			fact("thread.sleep_wall_time", 69543000, 73048000),
		},
	}}
	got := RenderAnswerDocumentSurfaces(pair, "zh")
	want := "这两份 Trace 的主要差异是目标帧比基线帧长 4.777 ms，最大增量在主线程的可中断睡眠。"
	if !strings.HasPrefix(got.Answer, want+"\n\n"+details) || strings.Contains(got.Answer, "比基线长 117.692 ms") {
		t.Fatalf("expected the verified comparison conclusion above its details: %s", got.Answer)
	}
	if strings.Contains(got.Primary, want) {
		t.Fatal("the verified lead must remain system-owned")
	}
	pair.Blocks[0].ID = types.TraceComparisonFindingBlockID
	pair.Blocks[0].Text = "这两份 Trace 的主要差异是目标侧布局多等了同步 Binder 回复和 InternTable 锁。\n\n" + details
	got = RenderAnswerDocumentSurfaces(pair, "zh")
	want = "这两份 Trace 的主要差异是目标侧布局多等了同步 Binder 回复和 InternTable 锁，目标帧比基线帧长 4.777 ms。"
	if !strings.HasPrefix(got.Answer, want+"\n\n"+details) {
		t.Fatalf("the concrete finding must precede the verified total delta: %s", got.Answer)
	}
}

func TestRenderV2_FrameComparisonEvidenceFollowsAuthoredConclusion(t *testing.T) {
	baseline, current, delta := int64(4_781_000), int64(27_157_000), int64(22_376_000)
	fact := &types.TraceComparisonFact{
		Metric: "measure", Status: "available", CausalStatus: "unresolved", Delta: &delta,
		Baseline: &types.TraceComparisonMeasurement{Value: &baseline},
		Current:  &types.TraceComparisonMeasurement{Value: &current},
		Summary:  "Existing measurement detail.",
	}
	doc := &types.AnswerDocumentV2{FrameComparisonLead: fact, Blocks: []types.AnswerBlock{
		{ID: "lead", Kind: types.BlockSummary, Text: "Existing model summary."},
		{ID: "measure", Kind: types.BlockSection, RuntimeComparison: &types.AnswerRuntimeComparisonReceipt{Bound: fact}},
	}}
	got := RenderAnswerDocumentSurfaces(doc, "zh-CN")
	want := "**目标侧 `measure` 区间耗时增加 22.376 ms**，基线为 4.781 ms，目标为 27.157 ms。"
	if !strings.HasPrefix(got.Answer, doc.Blocks[0].Text) || !strings.Contains(got.Answer, want) ||
		strings.Contains(got.Answer, "差异原因尚未证实") || !strings.Contains(got.Answer, fact.Summary) {
		t.Fatalf("authored conclusion or comparison evidence missing: %q", got.Answer)
	}
	doc.FrameComparisonLead = nil
	withoutLead := RenderAnswerDocumentSurfaces(doc, "zh-CN")
	if got.Primary != withoutLead.Primary || got.Principal != withoutLead.Principal ||
		got.ComparisonReport == nil || len(got.ComparisonReport.Comparisons) != 1 ||
		*got.ComparisonReport.Comparisons[0].Delta != delta ||
		got.ComparisonReport.Comparisons[0].CausalStatus != "unresolved" {
		t.Fatalf("presentation changed report evidence or model-owned surfaces: %+v", got)
	}
}

// ── B5-T8 V2 renderer per-BlockKind 单测 ───────────────────────────

func TestRenderV2_BlockSummary(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		DocumentModel: "v2",
		Blocks: []types.AnswerBlock{
			{ID: "b1", Kind: types.BlockSummary, Title: "Conclusion", Text: "the answer is X"},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "## Conclusion") {
		t.Errorf("missing summary heading; got %q", out)
	}
	if !strings.Contains(out, "the answer is X") {
		t.Errorf("missing summary body; got %q", out)
	}
}

func TestRenderV2_RuntimeWorkRelationReceiptIsVisibleWithoutInternalEnums(t *testing.T) {
	receipt := &types.AnswerRuntimeWorkRelationReceipt{
		ObservationID: "trace_query:test#trace_semantic_span:1",
		Conclusion:    types.RuntimeWorkRelationConclusionRelatedCausalityUnproven,
		BoundRow: types.RuntimeWorkRelationRow{
			ObservationID: "trace_query:test#trace_semantic_span:1",
			WorkLabel:     "VerifyClass Demo", Subject: "worker-7", MeasuredDurationMS: 0.285,
			AllowedConclusions: []types.RuntimeWorkRelationConclusion{
				types.RuntimeWorkRelationConclusionRelatedCausalityUnproven,
			},
			Credential: "host_direct_wakeup_edge",
		},
	}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{
		ID: "summary", Kind: types.BlockSummary, Text: "模型给出的分析与优化方向。",
		RuntimeWorkRelation: receipt,
	}}}
	zh := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{"运行时工作关系判断", "VerifyClass Demo", "worker-7", "0.285ms", "直接唤醒目标", "尚未证明"} {
		if !strings.Contains(zh, want) {
			t.Fatalf("zh runtime-work receipt missing %q:\n%s", want, zh)
		}
	}
	for _, leaked := range []string{"related_causality_unproven", "host_direct_wakeup_edge"} {
		if strings.Contains(zh, leaked) {
			t.Fatalf("internal runtime-work enum leaked to reader: %q\n%s", leaked, zh)
		}
	}
	en := RenderAnswerDocument(doc, "en")
	for _, want := range []string{"Runtime-work relation conclusion", "VerifyClass Demo", "0.285ms", "wake the target directly", "remain unproved"} {
		if !strings.Contains(en, want) {
			t.Fatalf("en runtime-work receipt missing %q:\n%s", want, en)
		}
	}
}

func TestRenderV2_ConservativeRuntimeWorkConclusionKeepsExactCredentialVisible(t *testing.T) {
	receipt := &types.AnswerRuntimeWorkRelationReceipt{
		ObservationID: "trace_query:test#trace_semantic_span:1",
		Conclusion:    types.RuntimeWorkRelationConclusionRelationUnproven,
		BoundRow: types.RuntimeWorkRelationRow{
			ObservationID:      "trace_query:test#trace_semantic_span:1",
			WorkLabel:          "VerifyClass Demo",
			Subject:            "worker-7",
			MeasuredDurationMS: 0.285,
			AllowedConclusions: []types.RuntimeWorkRelationConclusion{
				types.RuntimeWorkRelationConclusionRelatedCausalityUnproven,
				types.RuntimeWorkRelationConclusionRelationUnproven,
			},
			Credential: "host_direct_wakeup_edge",
		},
	}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{
		ID: "summary", Kind: types.BlockSummary, Text: "模型选择保守结论。",
		RuntimeWorkRelation: receipt,
	}}}
	zh := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{"宿主线程随后直接唤醒目标", "工作完成触发唤醒", "因果关系仍未证"} {
		if !strings.Contains(zh, want) {
			t.Fatalf("conservative zh receipt dropped exact credential/boundary %q:\n%s", want, zh)
		}
	}
	if strings.Contains(zh, string(types.RuntimeWorkRelationConclusionRelationUnproven)) {
		t.Fatalf("conservative zh receipt leaked internal enum:\n%s", zh)
	}
	en := RenderAnswerDocument(doc, "en")
	for _, want := range []string{"wake the target directly afterward", "work-completion", "causal relation is still unproved"} {
		if !strings.Contains(en, want) {
			t.Fatalf("conservative en receipt dropped exact credential/boundary %q:\n%s", want, en)
		}
	}
}

func TestRenderV2ConceptualTerminalResolutionKeepsModelOwnershipAndHidesEnums(t *testing.T) {
	receipt := &types.AnswerConceptualTerminalResolutionReceipt{
		EvidenceID: "ev-terminal",
		Conclusion: types.ConceptualTerminalResolutionCurrentTerminalDiffers,
		Bound:      true,
		BoundRow: types.ConceptualTerminalResolutionRow{
			EvidenceID:       "ev-terminal",
			TerminalCallable: "AuditLog.record",
			ExactOperation:   "System.out.println",
			Source:           "src/AuditLog.java:6",
		},
	}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{
		ID: "summary", Kind: types.BlockSummary, Text: "模型给出的调用链结论。",
		ConceptualTerminalResolution: receipt,
	}}}
	zh := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{"概念目标核对", "AuditLog.record", "System.out.println", "src/AuditLog.java:6", "模型判断", "并未达到"} {
		if !strings.Contains(zh, want) {
			t.Fatalf("zh conceptual-terminal receipt missing %q:\n%s", want, zh)
		}
	}
	if strings.Contains(zh, string(types.ConceptualTerminalResolutionCurrentTerminalDiffers)) {
		t.Fatalf("internal conceptual-terminal enum leaked:\n%s", zh)
	}
	en := RenderAnswerDocument(doc, "en")
	for _, want := range []string{"Conceptual-destination check", "AuditLog.record", "System.out.println", "the model concludes", "does not reach"} {
		if !strings.Contains(en, want) {
			t.Fatalf("en conceptual-terminal receipt missing %q:\n%s", want, en)
		}
	}
}

func TestRenderV2_CitationDisplayNeverPrintsLineZero(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{{
			ID:   "b1",
			Kind: types.BlockBulletList,
			Items: []types.AnswerBlockItem{{
				ID:          "i1",
				Label:       "changed path",
				Text:        "external diff path without a current-source line",
				CitationRef: 0,
			}},
		}},
		Citations: []types.Citation{{File: "internal/tool/builtin.go", Line: 0}},
	}
	out := RenderAnswerDocument(doc, "en")
	if strings.Contains(out, ":0") || strings.Contains(out, "line 0") {
		t.Fatalf("renderer must not display non-positive pseudo citation lines:\n%s", out)
	}
	if !strings.Contains(out, "`internal/tool/builtin.go`") {
		t.Fatalf("renderer should still display the model-authored citation file when no pre-emit normalizer ran:\n%s", out)
	}
}

func TestRenderV2_PreservesAuthoredTextAcrossBlockKinds(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "summary", Kind: types.BlockSummary, Text: "summary-authored-text"},
			{ID: "section", Kind: types.BlockSection, Text: "section-authored-text"},
			{ID: "ordered", Kind: types.BlockOrderedList, Text: "ordered-authored-text", Items: []types.AnswerBlockItem{{Label: "first"}}},
			{ID: "bullets", Kind: types.BlockBulletList, Text: "bullet-authored-text", Items: []types.AnswerBlockItem{{Label: "one"}}},
			{ID: "scalar", Kind: types.BlockScalar, Text: "scalar-authored-text"},
			{ID: "decision", Kind: types.BlockDecision, Text: "decision-authored-text"},
			{ID: "table", Kind: types.BlockTable, Text: "| A | B |\n|---|---|\n| table-authored-text | value |"},
			{ID: "diagram", Kind: types.BlockDiagram, Text: "diagram-authored-text", Diagram: &types.AnswerDiagramBlock{
				Kind: types.DiagramFlow,
				Body: "flowchart LR\n  A --> B",
			}},
			{ID: "caveat", Kind: types.BlockCaveat, Text: "caveat-authored-text"},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	for _, want := range []string{
		"summary-authored-text",
		"section-authored-text",
		"ordered-authored-text",
		"bullet-authored-text",
		"scalar-authored-text",
		"decision-authored-text",
		"table-authored-text",
		"diagram-authored-text",
		"caveat-authored-text",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("renderer dropped authored block text %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_BlockSection(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "s1", Kind: types.BlockSection, Title: "Layer A", Text: "responsibility"},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "### Layer A") {
		t.Errorf("missing section heading; got %q", out)
	}
}

func TestRenderV2_BlockSectionItemsKeepCitations(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "s1",
				Kind:  types.BlockSection,
				Title: "Layer A",
				Items: []types.AnswerBlockItem{
					{Label: "Fact", Text: "grounded detail", CitationRef: 0},
				},
			},
		},
		Citations: []types.Citation{{File: "internal/foo.go", Line: 42}},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "- **Fact** — grounded detail (`internal/foo.go:42`)") {
		t.Fatalf("section item citation was hidden:\n%s", out)
	}
}

func TestRenderV2_BlockOrderedList(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "l1",
				Kind: types.BlockOrderedList,
				Items: []types.AnswerBlockItem{
					{Label: "Step 1", Text: "do thing", CitationRef: -1},
					{Label: "Step 2", Text: "next thing", CitationRef: -1},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "1. **Step 1**") || !strings.Contains(out, "2. **Step 2**") {
		t.Errorf("ordered list rendering wrong; got %q", out)
	}
	if strings.Contains(out, "Next steps") || strings.Contains(out, "下一步") {
		t.Errorf("ordinary untitled ordered list should not get a synthetic heading; got %q", out)
	}
}

func TestRenderV2_NextStepsListIDGetsLocalizedHeading(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "next_steps",
				Kind: types.BlockOrderedList,
				Items: []types.AnswerBlockItem{
					{Label: "查看 rival-30", Text: "确认 same-CPU pressure"},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	if !strings.Contains(out, "**下一步**") ||
		!strings.Contains(out, "1. **查看 rival-30**") ||
		!strings.Contains(out, "same-CPU pressure") {
		t.Fatalf("next_steps list should preserve a visible next-step heading:\n%s", out)
	}
}

func TestRenderV2_BlockBulletList(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "b1",
				Kind: types.BlockBulletList,
				Items: []types.AnswerBlockItem{
					{Label: "Item A", CitationRef: -1},
					{Label: "Item B", CitationRef: -1},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "- **Item A**") {
		t.Errorf("bullet list rendering wrong; got %q", out)
	}
}

// TestRenderV2_SkipsEmptyItems pins the 2026-05-05 fix: items
// without Label or Text (e.g. carriers of typed claim_use only)
// MUST NOT render as bare "- " bullets. Section / BulletList /
// OrderedList all share the same chokepoint.
func TestRenderV2_SkipsEmptyItems(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID: "s1", Kind: types.BlockSection, Title: "S", Text: "body",
				Items: []types.AnswerBlockItem{
					{CitationRef: -1}, // empty (claim_use-only emit shape)
					{CitationRef: -1},
				},
			},
			{
				ID: "b1", Kind: types.BlockBulletList,
				Items: []types.AnswerBlockItem{
					{Label: "Real", CitationRef: -1},
					{CitationRef: -1}, // empty — should be skipped
				},
			},
			{
				ID: "o1", Kind: types.BlockOrderedList,
				Items: []types.AnswerBlockItem{
					{CitationRef: -1}, // empty — should be skipped
					{Label: "Two", CitationRef: -1},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if strings.Contains(out, "- \n") {
		t.Errorf("rendered empty bullet '- '; output:\n%s", out)
	}
	if strings.Contains(out, "1. \n") || strings.Contains(out, "2. \n") {
		t.Errorf("rendered empty ordered item; output:\n%s", out)
	}
	if !strings.Contains(out, "- **Real**") {
		t.Errorf("non-empty bullet item missing; output:\n%s", out)
	}
	// OrderedList numbering must be re-indexed after skipping empty:
	// only "Two" remains, so it should be "1. **Two**", not "2. ...".
	if !strings.Contains(out, "1. **Two**") {
		t.Errorf("ordered-list re-numbering after skip wrong; output:\n%s", out)
	}
}

func TestRenderV2_BlockScalar(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "v1", Kind: types.BlockScalar, Text: "42"},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "Value:") || !strings.Contains(out, "`42`") {
		t.Errorf("scalar rendering wrong; got %q", out)
	}
}

func TestRenderV2_BlockScalarZH(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "v1", Kind: types.BlockScalar, Text: "42"},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	if !strings.Contains(out, "值：") {
		t.Errorf("scalar zh rendering wrong; got %q", out)
	}
}

func TestRenderV2_UntitledScalarInMixedDocumentDoesNotInventValueLabel(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "summary", Kind: types.BlockSummary, Text: "命令统计得到 42，并结合源码解释如下。"},
			{ID: "v1", Kind: types.BlockScalar, Text: "42"},
			{ID: "detail", Kind: types.BlockSection, Text: "该数值来自确定性命令输出。"},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	if strings.Contains(out, "值：") || strings.Contains(out, "Value:") {
		t.Fatalf("mixed untitled scalar should not get a synthetic generic label:\n%s", out)
	}
	if !strings.Contains(out, "`42`") {
		t.Fatalf("scalar literal should remain visible:\n%s", out)
	}
}

func TestRenderV2_BlockScalarTitleBecomesVisibleLabel(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "v1",
				Kind:  types.BlockScalar,
				Title: `包含 "scalar" 的提交数量`,
				Text:  "6",
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	if !strings.Contains(out, `**包含 "scalar" 的提交数量：** `+"`6`") {
		t.Fatalf("scalar title should label the value instead of becoming a footnote:\n%s", out)
	}
	if strings.Contains(out, "值：") {
		t.Fatalf("titled scalar should not be flattened to a generic value label:\n%s", out)
	}
}

func TestRenderV2_BlockDecision(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "d1", Kind: types.BlockDecision, Title: "Availability", Text: "Yes"},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "**Availability**") ||
		!strings.Contains(out, "Decision:") ||
		!strings.Contains(out, "Yes") {
		t.Errorf("decision rendering wrong; got %q", out)
	}
}

func TestRenderV2_ExactResolutionVisibleLead(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		ExactResolution: &types.AnswerExactResolution{
			Status:      types.AnswerExactResolutionAbsent,
			ContextMode: types.AnswerExactResolutionContextGroundedOnly,
		},
		Blocks: []types.AnswerBlock{
			{ID: "s1", Kind: types.BlockSummary, Text: "附近上下文仍然有效。"},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{
		"当前已验证范围内未找到完全一致的精确目标。",
		"仅作为已落地上下文",
		"附近上下文仍然有效。",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("exact_resolution lead missing %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_BlockDecisionRendersErrorGranularityVerdict(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:                      "d1",
				Kind:                    types.BlockDecision,
				Text:                    "The cited path rejects the bad record while continuing siblings.",
				ErrorGranularityVerdict: types.ErrorGranularityPerItemRejection,
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "`per_item_rejection`") ||
		!strings.Contains(out, "The cited path rejects") {
		t.Errorf("decision verdict rendering wrong; got %q", out)
	}
}

func TestRenderV2_BlockDecisionDedupesLeadingTypedVerdict(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:                      "d1",
				Kind:                    types.BlockDecision,
				Text:                    "per_item_rejection。batch 继续处理其余项。",
				ErrorGranularityVerdict: types.ErrorGranularityPerItemRejection,
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	// SPR #72: zh decision verdicts render mapped wording, never the raw
	// enum token; the leading duplicate token in the model text is still
	// stripped against the raw verdict before the wording prefix is added.
	if strings.Contains(out, "per_item_rejection") {
		t.Fatalf("zh decision surface must not leak the raw verdict token, got:\n%s", out)
	}
	if !strings.Contains(out, "逐条拒绝 — batch 继续处理其余项。") {
		t.Fatalf("decision body should keep model rationale after typed verdict wording, got:\n%s", out)
	}
}

func TestRenderV2_BlockDecisionRendersCurrentStatusVerdict(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:                   "d1",
				Kind:                 types.BlockDecision,
				Text:                 "The current checkout no longer has the observed nil path.",
				CurrentStatusVerdict: types.CurrentStatusFixed,
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "`fixed`") ||
		!strings.Contains(out, "The current checkout") {
		t.Errorf("current-status verdict rendering wrong; got %q", out)
	}
}

func TestRenderV2_BlockTable(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "t1",
				Kind:  types.BlockTable,
				Title: "Layers",
				Items: []types.AnswerBlockItem{
					{Label: "L1", Text: "first"},
					{Label: "L2", Text: "second"},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "| L1 | first |") || !strings.Contains(out, "| L2 | second |") {
		t.Errorf("table rendering wrong; got %q", out)
	}
	if !strings.Contains(out, "| Item | Details |") {
		t.Errorf("english fallback table header should be polished; got %q", out)
	}
}

func TestRenderV2_SourceInventoryFamilyIsVisibleWhenCollectionTitleIsAbsent(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:                    "table",
				Kind:                  types.BlockTable,
				SourceInventoryFamily: "public class",
				Items:                 []types.AnswerBlockItem{{Label: "Widget", Text: "widget.cj:4"}},
			},
			{
				ID:                    "ordered",
				Kind:                  types.BlockOrderedList,
				SourceInventoryFamily: "extend",
				Items:                 []types.AnswerBlockItem{{Label: "String", Text: "string.cj:6"}},
			},
			{
				ID:                    "section",
				Kind:                  types.BlockSection,
				SourceInventoryFamily: "foreign func",
				Items:                 []types.AnswerBlockItem{{Label: "native_add", Text: "bridge.cj:6"}},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	for _, want := range []string{"**public class**", "**extend**", "### foreign func"} {
		if !strings.Contains(out, want) {
			t.Fatalf("typed source-inventory family should remain visibly attached to its collection %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_SourceInventoryAuthoredTitleWinsWithoutDuplicateFamilyHeading(t *testing.T) {
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{
		ID:                    "classes",
		Kind:                  types.BlockTable,
		Title:                 "Exported classes",
		SourceInventoryFamily: "public class",
		Items:                 []types.AnswerBlockItem{{Label: "Widget", Text: "widget.cj:4"}},
	}}}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "**Exported classes**") {
		t.Fatalf("authored collection title should remain visible:\n%s", out)
	}
	if strings.Contains(out, "**public class**") {
		t.Fatalf("typed family fallback must not duplicate an authored title:\n%s", out)
	}
}

func TestRenderV2_OrdinaryUntitledCollectionDoesNotGainFamilyHeading(t *testing.T) {
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{
		ID:    "comparison",
		Kind:  types.BlockTable,
		Items: []types.AnswerBlockItem{{Label: "A", Text: "B"}},
	}}}
	out := RenderAnswerDocument(doc, "en")
	if strings.Contains(out, "**comparison**") {
		t.Fatalf("ordinary collection ids must not become visible headings:\n%s", out)
	}
	if !strings.Contains(out, "| A | B |") {
		t.Fatalf("ordinary collection rendering changed:\n%s", out)
	}
}

func TestRenderV2_BlockTableFallbackHeaderZH(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "t1",
				Kind:  types.BlockTable,
				Title: "配置来源",
				Items: []types.AnswerBlockItem{
					{Label: "codrax.yaml", Text: "运行时配置"},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	if !strings.Contains(out, "| 项目 | 说明 |") || strings.Contains(out, "| Item | Detail |") {
		t.Fatalf("zh fallback table header should be localized and not leak Item/Detail:\n%s", out)
	}
	if !strings.Contains(out, "**配置来源**") || !strings.Contains(out, "| codrax.yaml | 运行时配置 |") {
		t.Fatalf("fallback table lost title or row:\n%s", out)
	}
}

func TestRenderV2_BlockTableStructuredCellsPreserveMultipleColumns(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:      "comparison",
				Kind:    types.BlockTable,
				Title:   "读模式防幻觉对比",
				Columns: []string{"维度", "codrax", "opencode"},
				Items: []types.AnswerBlockItem{
					{ID: "r1", Cells: []string{"证据追踪", "EvidenceItem + citation_ref", "无结构化追踪"}},
					{ID: "r2", Cells: []string{"交验策略", "ContractCheck + PreEmitCheck", "主要依赖模型自检"}},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{
		"| 维度 | codrax | opencode |",
		"| 证据追踪 | EvidenceItem + citation_ref | 无结构化追踪 |",
		"| 交验策略 | ContractCheck + PreEmitCheck | 主要依赖模型自检 |",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("structured table should preserve multi-column cell %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "| 项目 | 说明 |") || strings.Contains(out, "| Item | Details |") {
		t.Fatalf("structured multi-column table must not collapse to two-column fallback:\n%s", out)
	}
}

func TestRenderV2_BlockTableStructuredCellsWithRowLabels(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:      "comparison",
				Kind:    types.BlockTable,
				Columns: []string{"codrax", "opencode"},
				Items: []types.AnswerBlockItem{
					{ID: "r1", Label: "证据追踪", Cells: []string{"citations[] 池", "无等价结构"}},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	if !strings.Contains(out, "| 项目 | codrax | opencode |") ||
		!strings.Contains(out, "| 证据追踪 | citations[] 池 | 无等价结构 |") {
		t.Fatalf("row label should become the first column without losing cells:\n%s", out)
	}
}

func TestRenderV2_BlockTableDropsAllEmptyStructuredColumns(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:      "system_supplement",
				Kind:    types.BlockTable,
				Title:   "系统按已验证证据补充成员：配置字段（2）",
				Columns: []string{"符号名称", "定义位置", "说明"},
				Items: []types.AnswerBlockItem{
					{ID: "shape", Label: "shape_violation", Cells: []string{"", ""}},
					{ID: "other", Label: "other", Cells: []string{"", ""}},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	if !strings.Contains(out, "| 符号名称 |") ||
		!strings.Contains(out, "| shape_violation |") ||
		!strings.Contains(out, "| other |") {
		t.Fatalf("member-only structured table should still render member rows:\n%s", out)
	}
	if strings.Contains(out, "定义位置") || strings.Contains(out, "说明") ||
		strings.Contains(out, "| 项目 |") {
		t.Fatalf("renderer should drop all-empty structured columns instead of exposing blank cells:\n%s", out)
	}
}

func TestRenderV2_BlockTableStructuredCellsPreserveItemTextOverflow(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:      "kind_rows",
				Kind:    types.BlockTable,
				Columns: []string{"符号名称", "定义位置", "说明"},
				Items: []types.AnswerBlockItem{
					{
						ID:    "k_external",
						Label: "KindExternalArtifactDecoded",
						Cells: []string{
							"internal/analysis/criterion/grammar.go:65",
							"Kind常量",
						},
						Text: "Kind = Kind(types.CritExternalArtifactDecoded)，为兼容性保留，已废弃",
					},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{
		"| 项目 | 符号名称 | 定义位置 | 说明 |",
		"KindExternalArtifactDecoded",
		"为兼容性保留，已废弃",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("structured table renderer dropped item text surface %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_BlockTableIntroTextDoesNotHideStructuredRows(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:      "symbols",
				Kind:    types.BlockTable,
				Text:    "下面按公开符号类别列出。",
				Columns: []string{"符号名称", "说明"},
				Items: []types.AnswerBlockItem{
					{Label: "Eval", Cells: []string{"对单个 Criterion 求值"}},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{
		"下面按公开符号类别列出。",
		"| 符号名称 | 说明 |",
		"| Eval | 对单个 Criterion 求值 |",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("table intro text should not hide structured rows %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_BlockTableTextOnly(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "t1",
				Kind:  types.BlockTable,
				Title: "Layers",
				Text:  "| Layer | Detail |\n|---|---|\n| code default | DefaultExploreHeuristics() |",
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	for _, want := range []string{
		"**Layers**",
		"| code default | DefaultExploreHeuristics() |",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("text-only table rendering missing %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_BlockTableMarkdownTextWinsOverRowItems(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "t1",
				Kind: types.BlockTable,
				Text: "| Layer | Source | Mode |\n|---|---|---|\n| override | stale.go:1 | read |",
				Items: []types.AnswerBlockItem{
					{Label: "override", Text: "cmd/root.go:1430"},
					{Label: "default", Text: "cmd/root.go:71"},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	for _, want := range []string{
		"| Layer | Source | Mode |",
		"| override | stale.go:1 | read |",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("markdown table text should be authoritative for multi-column tables; missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "| Item | Detail |") || strings.Contains(out, "| default | cmd/root.go:71 |") {
		t.Fatalf("table renderer must not synthesize an alternate two-column table when block text is present:\n%s", out)
	}
}

func TestRenderV2_BlockTableMarkdownItemTextWinsOverFallback(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "t1",
				Kind:  types.BlockTable,
				Title: "对比结果",
				Items: []types.AnswerBlockItem{
					{
						ID: "r1",
						Text: strings.Join([]string{
							"| 维度 | codrax | opencode |",
							"|---|---|---|",
							"| 引用校验 | citations[] + citation_ref | 无等价结构 |",
						}, "\n"),
					},
					{ID: "carrier", Label: "引用校验", Text: "citation-only row carrier"},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{
		"**对比结果**",
		"| 维度 | codrax | opencode |",
		"| 引用校验 | citations[] + citation_ref | 无等价结构 |",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("markdown table inside item text should be preserved; missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "| 项目 | 说明 |") || strings.Contains(out, "citation-only row carrier") {
		t.Fatalf("markdown table item text must not collapse to fallback rows:\n%s", out)
	}
}

func TestRenderV2_BlockTablePreservesComparisonColumnsWithRowCitationItems(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "comparison_table",
				Kind:  types.BlockTable,
				Title: "防幻觉机制对比",
				Text: strings.Join([]string{
					"| 对比维度 | codrax (读模式) | opencode (读模式) |",
					"|---|---|---|",
					"| 证据追踪 | EvidenceClosure 追踪 readSet/readRanges/fileTotalLines | 无任何追踪机制 |",
					"| 引用验证 | ContractCheck 校验 citation_ref | 无引用验证 |",
				}, "\n"),
				Items: []types.AnswerBlockItem{
					{ID: "r1", Label: "证据追踪", CitationRef: 0},
					{ID: "r2", Label: "引用验证", CitationRef: 1},
				},
			},
		},
		Citations: []types.Citation{
			{File: "internal/agent/evidence_closure.go", Line: 10},
			{File: "internal/orchestrator/contract_check.go", Line: 784},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{
		"**防幻觉机制对比**",
		"| 对比维度 | codrax (读模式) | opencode (读模式) |",
		"| 证据追踪 | EvidenceClosure 追踪 readSet/readRanges/fileTotalLines | 无任何追踪机制 |",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("comparison table lost markdown column surface %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "| Item | Detail |") || strings.Contains(out, "| 证据追踪 |  |") {
		t.Fatalf("row citation carriers must not collapse a multi-column table to Item/Detail:\n%s", out)
	}
}

func TestRenderV2_BlockTableTextSurvivesCitationOnlyItems(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "t1",
				Kind: types.BlockTable,
				Text: "| Layer | Source | Value |\n|---|---|---|\n| default | internal/types/config.go:943 | absent |",
				Items: []types.AnswerBlockItem{
					{ID: "r1", CitationRef: 0},
					{ID: "r2", CitationRef: 1},
				},
			},
		},
		Citations: []types.Citation{
			{File: "internal/types/config.go", Line: 943},
			{File: "cmd/root.go", Line: 2429},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "| default | internal/types/config.go:943 | absent |") {
		t.Fatalf("markdown table text should render when items are citation-only anchors:\n%s", out)
	}
	if strings.Contains(out, "|  |  |") {
		t.Fatalf("citation-only table items must not render empty rows:\n%s", out)
	}
}

func TestRenderV2_BlockDiagram(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "d1",
				Kind: types.BlockDiagram,
				Diagram: &types.AnswerDiagramBlock{
					Kind:     types.DiagramFlow,
					Language: "mermaid",
					Body:     "flowchart LR\n  A --> B",
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "```mermaid") || !strings.Contains(out, "flowchart LR") {
		t.Errorf("diagram rendering wrong; got %q", out)
	}
}

func TestRenderV2_BlockDiagramKeepsAuthoredText(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "d1",
				Kind:  types.BlockDiagram,
				Title: "Flow",
				Text:  "The diagram shows the accepted control path.",
				Diagram: &types.AnswerDiagramBlock{
					Kind:     types.DiagramFlow,
					Language: "mermaid",
					Body:     "flowchart LR\n  A --> B",
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	for _, want := range []string{"**Flow**", "The diagram shows the accepted control path.", "```mermaid"} {
		if !strings.Contains(out, want) {
			t.Fatalf("diagram block lost authored text %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_BlockDiagramPublishesModelAuthoredParticipantBoundary(t *testing.T) {
	doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{
		ID: "d1", Kind: types.BlockDiagram,
		Diagram: &types.AnswerDiagramBlock{Kind: types.DiagramFlow, Language: "mermaid", Body: "flowchart LR\n M[\"MutableState\"]"},
		ParticipantBoundaries: []types.DiagramParticipantBoundary{{
			Participant: "MutableState", Status: types.DiagramParticipantBoundaryUnproven,
		}},
	}}}
	got := RenderAnswerDocument(doc, "zh-CN")
	if !strings.Contains(got, "未证关系边界") || !strings.Contains(got, "`MutableState`") {
		t.Fatalf("model-authored typed participant boundary was not rendered:\n%s", got)
	}
	if !strings.Contains(got, "已证局部事实或包含关系") || !strings.Contains(got, "不得据此补画连接") {
		t.Fatalf("Chinese boundary must distinguish local facts from the unproved requested relation:\n%s", got)
	}
	if strings.Count(got, "MutableState") != 2 {
		t.Fatalf("renderer should preserve one model node and one typed disclosure without inventing content:\n%s", got)
	}
	english := RenderAnswerDocument(doc, "en")
	if !strings.Contains(english, "Unproven relation boundaries") || !strings.Contains(english, "`MutableState`") {
		t.Fatalf("English lane lost the same model-authored typed boundary:\n%s", english)
	}
	if !strings.Contains(english, "proved local facts or containment") || !strings.Contains(english, "no connecting edge may be inferred") {
		t.Fatalf("English boundary must preserve the same relation-specific semantics:\n%s", english)
	}
}

func TestRenderV2_BlockDiagramPublishesModelAuthoredWholeRelationScope(t *testing.T) {
	doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{
		ID: "d1", Kind: types.BlockDiagram,
		Diagram:                &types.AnswerDiagramBlock{Kind: types.DiagramFlow, Language: "mermaid", Body: "flowchart LR\n A --> B\n C --> D"},
		RequestedRelationScope: types.DiagramRelationScopePartialUnproven,
	}}}
	zh := RenderAnswerDocument(doc, "zh-CN")
	for _, want := range []string{"关系覆盖范围", "已有证据支持的局部关系", "尚未证明", "完整端到端关系"} {
		if !strings.Contains(zh, want) {
			t.Fatalf("Chinese whole-relation scope disclosure lost %q:\n%s", want, zh)
		}
	}
	if strings.Contains(zh, "partial_unproven") {
		t.Fatalf("internal relation-scope enum leaked into reader output:\n%s", zh)
	}
	english := RenderAnswerDocument(doc, "en")
	for _, want := range []string{"Relationship coverage", "locally proved relations", "does not yet prove", "complete requested end-to-end relation"} {
		if !strings.Contains(english, want) {
			t.Fatalf("English whole-relation scope disclosure lost %q:\n%s", want, english)
		}
	}
}

func TestRenderV2_BlockDiagram_StripsNestedMermaidFence(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "d1",
				Kind: types.BlockDiagram,
				Diagram: &types.AnswerDiagramBlock{
					Kind:     types.DiagramFlow,
					Language: "mermaid",
					Body:     "```mermaid\nflowchart TD\n  A --> B\n```",
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if strings.Count(out, "```mermaid") != 1 {
		t.Fatalf("nested mermaid fence should be normalized to a single outer fence:\n%s", out)
	}
	if !strings.Contains(out, "flowchart TD") {
		t.Fatalf("normalized diagram body missing payload:\n%s", out)
	}
}

func TestRenderV2_BlockDiagramNormalizesPortableMermaidSource(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "d1",
				Kind: types.BlockDiagram,
				Diagram: &types.AnswerDiagramBlock{
					Kind:     types.DiagramFlow,
					Language: "mermaid",
					Body: strings.Join([]string{
						"flowchart TD",
						"    ../A.md --> proof",
						`    proof -->|success (measurement==true)| kv["kvBanner: origin=command_measurement, count"]`,
						`    kv --> PS[preStages: LogTriage, PerfTriage\n(Conditional)]`,
					}, "\n"),
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	for _, want := range []string{
		`codraxNode1["../A.md"] --> proof`,
		`proof -->|"success (measurement==true)"| kv`,
		`kv --> PS["preStages: LogTriage, PerfTriage<br/>(Conditional)"]`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("diagram source was not normalized for portable Mermaid renderers; missing %q in:\n%s", want, out)
		}
	}
}

func TestRenderV2_ProseMermaidFenceNormalizesPortableSource(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "s1",
				Kind: types.BlockSummary,
				Text: strings.Join([]string{
					"Draft diagram:",
					"",
					"```mermaid",
					"flowchart TD",
					"    ../A.md --> B",
					"    B -->|ok (verified)| C",
					"```",
				}, "\n"),
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	for _, want := range []string{
		`codraxNode1["../A.md"] --> B`,
		`B -->|"ok (verified)"| C`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("prose Mermaid fence was not normalized; missing %q in:\n%s", want, out)
		}
	}
}

func TestRenderV2_DedupesExactStructuredDiagramFenceInProse(t *testing.T) {
	body := "sequenceDiagram\n    User->>Agent: ask\n    Agent-->>User: answer"
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "s1",
				Kind: types.BlockSummary,
				Text: "这里是解释。\n\n```mermaid\n" + body + "\n```\n\n这里是补充说明。",
			},
			{
				ID:    "d1",
				Kind:  types.BlockDiagram,
				Title: "调用时序",
				Diagram: &types.AnswerDiagramBlock{
					Kind:     types.DiagramSequence,
					Language: "mermaid",
					Body:     body,
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	if strings.Count(out, "sequenceDiagram") != 1 {
		t.Fatalf("exact duplicate diagram fence should render once:\n%s", out)
	}
	if !strings.Contains(out, "这里是解释。") || !strings.Contains(out, "这里是补充说明。") {
		t.Fatalf("surrounding prose must be preserved:\n%s", out)
	}
}

func TestRenderV2_KeepsNonIdenticalDiagramFenceInProse(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "s1",
				Kind: types.BlockSummary,
				Text: "```mermaid\nsequenceDiagram\n    A->>B: draft\n```",
			},
			{
				ID:   "d1",
				Kind: types.BlockDiagram,
				Diagram: &types.AnswerDiagramBlock{
					Kind:     types.DiagramSequence,
					Language: "mermaid",
					Body:     "sequenceDiagram\n    A->>B: final",
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if strings.Count(out, "sequenceDiagram") != 2 {
		t.Fatalf("non-identical diagram fences must both render to avoid data loss:\n%s", out)
	}
}

func TestRenderV2_WithRecoveredDiagramAttachment(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{{
			ID:   "s1",
			Kind: types.BlockSummary,
			Text: "主体答案。",
		}},
	}
	out := RenderAnswerDocumentWithAttachments(doc, []types.AnswerDisplayAttachment{{
		Kind:     types.AnswerDisplayAttachmentDiagram,
		Language: "mermaid",
		Body:     "sequenceDiagram\n    User->>Agent: ask",
	}}, "zh")
	if !strings.Contains(out, "主体答案。") {
		t.Fatalf("summary lost:\n%s", out)
	}
	for _, want := range []string{
		"主体答案。\n\n---\n\n> **系统保留内容**",
		"> 下面内容来自模型已生成但未能完整进入结构化答案的输出",
		"#### 保留的图",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("recovered diagram attachment missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "```mermaid\nsequenceDiagram\n    User->>Agent: ask\n```") {
		t.Fatalf("recovered diagram not rendered:\n%s", out)
	}
}

func TestRenderV2_WithRecoveredDiagramAttachmentDedupesStructuredDiagram(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "s1", Kind: types.BlockSummary, Text: "answer"},
			{ID: "d1", Kind: types.BlockDiagram, Diagram: &types.AnswerDiagramBlock{
				Kind:     types.DiagramSequence,
				Language: "mermaid",
				Body:     "sequenceDiagram\n    A->>B: ok",
			}},
		},
	}
	out := RenderAnswerDocumentWithAttachments(doc, []types.AnswerDisplayAttachment{{
		Kind:     types.AnswerDisplayAttachmentDiagram,
		Language: "mermaid",
		Body:     "sequenceDiagram\n    A->>B: ok",
	}}, "en")
	if strings.Count(out, "sequenceDiagram") != 1 {
		t.Fatalf("duplicate recovered diagram rendered:\n%s", out)
	}
}

func TestRenderV2_DedupesCanonicalRecoveredDiagramVariants(t *testing.T) {
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{
		ID: "s1", Kind: types.BlockSummary, Text: "answer",
	}}}
	body := "sequenceDiagram\n    A->>B: ok"
	out := RenderAnswerDocumentWithAttachments(doc, []types.AnswerDisplayAttachment{
		{Kind: types.AnswerDisplayAttachmentDiagram, Language: "mermaid", Body: body},
		{Kind: types.AnswerDisplayAttachmentDiagram, Language: "mermaid", Body: "```mermaid\n" + body + "\n```"},
	}, "en")
	if strings.Count(out, "sequenceDiagram") != 1 {
		t.Fatalf("canonical recovered diagram variants must render once:\n%s", out)
	}
}

func TestRenderV2_WithRecoveredTextAttachmentUsesDivider(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{{
			ID:   "s1",
			Kind: types.BlockSummary,
			Text: "主体答案。",
		}},
	}
	out := RenderAnswerDocumentWithAttachments(doc, []types.AnswerDisplayAttachment{{
		Kind: types.AnswerDisplayAttachmentText,
		Body: "模型最后一轮保留下来的原文。",
	}}, "zh")
	for _, want := range []string{
		"主体答案。",
		"---\n\n> **系统保留内容**",
		"> 下面内容来自模型已生成但未能完整进入结构化答案的输出",
		"#### 保留的原文",
		"模型最后一轮保留下来的原文。",
		"\n---\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("recovered text attachment missing %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_DedupesRecoveredTextAttachmentMatchingRenderedAnswer(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{{
			ID:   "s1",
			Kind: types.BlockSummary,
			Text: "主体答案。",
		}},
	}
	out := RenderAnswerDocumentWithAttachments(doc, []types.AnswerDisplayAttachment{{
		Kind: types.AnswerDisplayAttachmentText,
		Body: RenderAnswerDocument(doc, "zh"),
	}}, "zh")
	if strings.Contains(out, "系统保留内容") || strings.Contains(out, "保留的原文") {
		t.Fatalf("attachment identical to the final rendered answer must be suppressed:\n%s", out)
	}
	if strings.Count(out, "主体答案。") != 1 {
		t.Fatalf("final answer should render exactly once:\n%s", out)
	}
}

func TestRenderV2_DedupesRecoveredTextAttachmentCoveredByRenderedAnswer(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{{
			ID:    "s1",
			Kind:  types.BlockSummary,
			Title: "结论",
			Text:  "主体答案包含关键结论，并解释当前实现影响。",
		}},
	}
	out := RenderAnswerDocumentWithAttachments(doc, []types.AnswerDisplayAttachment{{
		Kind: types.AnswerDisplayAttachmentMarkdown,
		Body: "### 结论\n\n- 主体答案包含关键结论，并解释当前实现影响。",
	}}, "zh")
	if strings.Contains(out, "系统保留内容") || strings.Contains(out, "保留的原文") {
		t.Fatalf("near-duplicate attachment already covered by final answer must be suppressed:\n%s", out)
	}
	if strings.Count(out, "主体答案包含关键结论") != 1 {
		t.Fatalf("final answer should still render once:\n%s", out)
	}
}

func TestRenderV2_KeepsRecoveredTextAttachmentWithAdditionalContent(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{{
			ID:   "s1",
			Kind: types.BlockSummary,
			Text: "主体答案包含关键结论，并解释当前实现影响。",
		}},
	}
	out := RenderAnswerDocumentWithAttachments(doc, []types.AnswerDisplayAttachment{{
		Kind: types.AnswerDisplayAttachmentMarkdown,
		Body: "主体答案包含关键结论，并解释当前实现影响。\n\n额外模型观察：该路径仍需要后续验证。",
	}}, "zh")
	if !strings.Contains(out, "系统保留内容") || !strings.Contains(out, "额外模型观察") {
		t.Fatalf("attachment with additional model-authored content must remain visible:\n%s", out)
	}
}

func TestRenderV2_RecoveredAttachmentCapDisclosesOmittedItems(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{{ID: "s1", Kind: types.BlockSummary, Text: "主体答案。"}},
	}
	attachments := []types.AnswerDisplayAttachment{
		{Kind: types.AnswerDisplayAttachmentText, Body: "保留内容 1"},
		{Kind: types.AnswerDisplayAttachmentText, Body: "保留内容 2"},
		{Kind: types.AnswerDisplayAttachmentText, Body: "保留内容 3"},
		{Kind: types.AnswerDisplayAttachmentText, Body: "保留内容 4"},
		{Kind: types.AnswerDisplayAttachmentText, Body: "保留内容 5"},
	}
	out := RenderAnswerDocumentWithAttachments(doc, attachments, "zh")
	if !strings.Contains(out, "保留内容 4") || strings.Contains(out, "保留内容 5") {
		t.Fatalf("attachment cap should show first four unique attachments only:\n%s", out)
	}
	if !strings.Contains(out, "另有 1 条保留内容未显示") {
		t.Fatalf("attachment cap should disclose omitted preserved content:\n%s", out)
	}
}

func TestRenderV2_BlockCaveat(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "c1", Kind: types.BlockCaveat, Text: "scope is bounded"},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "> scope is bounded") {
		t.Errorf("caveat rendering wrong; got %q", out)
	}
}

func TestRenderV2_ScopeDisclosureVisibleOnce(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "s1", Kind: types.BlockSummary, Text: "没有找到目标。", ScopeDisclosure: types.ScopeDisclosureOutOfActiveScope},
			{ID: "c1", Kind: types.BlockCaveat, Text: "只检查了当前活跃仓。", ScopeDisclosure: types.ScopeDisclosureOutOfActiveScope},
		},
	}
	out := RenderAnswerDocument(doc, "zh")
	if count := strings.Count(out, "目标不在当前活跃仓范围内"); count != 1 {
		t.Fatalf("scope_disclosure should render once, got %d:\n%s", count, out)
	}
	if !strings.Contains(out, "没有找到目标。") || !strings.Contains(out, "只检查了当前活跃仓。") {
		t.Fatalf("scope_disclosure rendering dropped block prose:\n%s", out)
	}
}

func TestRenderV2_DocumentLevelCaveatsAndCitations(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "b1", Kind: types.BlockSummary, Text: "x"},
		},
		Caveats: []string{"out of scope"},
		Citations: []types.Citation{
			{File: "internal/foo.go", Line: 42, Scope: types.ScopeLine},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "Caveats:") || !strings.Contains(out, "out of scope") {
		t.Errorf("doc-level caveat missing; got %q", out)
	}
	if !strings.Contains(out, "internal/foo.go:42") {
		t.Errorf("citation pool missing; got %q", out)
	}
}

func TestRenderV2_MissingRequestedRoles(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "b1", Kind: types.BlockSummary, Text: "exact key is absent"},
		},
		MissingRequestedRoles: []types.AnswerMissingRequestedRole{
			{Role: types.EvidenceDiagramRoleConfig, Label: "codrax.yaml"},
			{Role: types.EvidenceDiagramRoleOverride, Label: "CLI"},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	for _, want := range []string{
		"Missing requested layers:",
		"No codrax.yaml entry binds this exact target.",
		"No CLI flag or command-line override binding exists for this exact target.",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_SkipsSectionItemsDuplicatedByPrincipalList(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "types_section",
				Kind:  types.BlockSection,
				Title: "Types",
				Text:  "Types are listed below.",
				Items: []types.AnswerBlockItem{
					{ID: "t1", Label: "Kind", Text: "type alias", CitationRef: 0},
					{ID: "t2", Label: "Env", Text: "runtime data", CitationRef: 1},
				},
			},
			{
				ID:   "types_list",
				Kind: types.BlockOrderedList,
				Items: []types.AnswerBlockItem{
					{ID: "t1", Label: "Kind", Text: "type alias", CitationRef: 0},
					{ID: "t2", Label: "Env", Text: "runtime data", CitationRef: 1},
				},
			},
		},
		Citations: []types.Citation{
			{File: "internal/analysis/criterion/grammar.go", Line: 26},
			{File: "internal/analysis/criterion/grammar.go", Line: 124},
		},
	}

	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "Types are listed below.") {
		t.Fatalf("section prose should remain visible:\n%s", out)
	}
	if strings.Count(out, "**Kind**") != 1 || strings.Count(out, "**Env**") != 1 {
		t.Fatalf("duplicated section items should render only through the principal list:\n%s", out)
	}
}

func TestRenderV2_KeepsDistinctSectionItems(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:    "context",
				Kind:  types.BlockSection,
				Title: "Context",
				Items: []types.AnswerBlockItem{
					{ID: "note", Label: "Kind", Text: "extra section-only context", CitationRef: 0},
				},
			},
			{
				ID:   "types_list",
				Kind: types.BlockOrderedList,
				Items: []types.AnswerBlockItem{
					{ID: "t1", Label: "Kind", Text: "type alias", CitationRef: 0},
				},
			},
		},
		Citations: []types.Citation{{File: "internal/analysis/criterion/grammar.go", Line: 26}},
	}

	out := RenderAnswerDocument(doc, "en")
	if !strings.Contains(out, "extra section-only context") || !strings.Contains(out, "type alias") {
		t.Fatalf("distinct section items must remain visible:\n%s", out)
	}
}

func TestRenderV2_StripsAuthorityMarkersFromPrincipalBlocks(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "s1", Kind: types.BlockSummary, Text: "[hedged] current code suggests the failure starts here."},
			{
				ID:   "o1",
				Kind: types.BlockOrderedList,
				Items: []types.AnswerBlockItem{
					{Label: "[historical] ParseOutput", Text: "[illustrative] old stack frame", CitationRef: -1},
				},
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	for _, forbidden := range []string{"[hedged]", "[historical]", "[illustrative]"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("authority marker %q leaked into rendered output:\n%s", forbidden, out)
		}
	}
	for _, want := range []string{"current code suggests the failure starts here.", "ParseOutput", "old stack frame"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered output missing %q after stripping markers:\n%s", want, out)
		}
	}
}

func TestRenderV2_HidesAuthorityCaveatFromUserSurface(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{
				ID:   "_authority_caveat",
				Kind: types.BlockCaveat,
				Text: AuthorityCaveatPrefix + AuthorityCaveatTag() + "Answer rests on mixed-authority evidence.",
			},
		},
	}
	out := RenderAnswerDocument(doc, "en")
	if strings.Contains(out, AuthorityCaveatTag()) {
		t.Fatalf("rendered authority caveat leaked private tag to user surface:\n%s", out)
	}
	if strings.Contains(out, "Authority:") || strings.Contains(out, "Answer rests on mixed-authority evidence.") {
		t.Fatalf("rendered authority caveat should stay internal, got:\n%s", out)
	}
}

func TestRenderV2_BoundaryEmptyBlocks(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{
			{ID: "b1", Kind: types.BlockOrderedList}, // empty Items
			{ID: "b2", Kind: types.BlockSummary},     // empty Text
		},
	}
	// Should not crash; produces minimal output.
	out := RenderAnswerDocument(doc, "en")
	if out == "" {
		t.Error("expected non-empty output even for empty blocks")
	}
}

func TestRenderV2_SkipsCitationOnlyListItems(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks: []types.AnswerBlock{{
			ID:   "empty_items",
			Kind: types.BlockBulletList,
			Items: []types.AnswerBlockItem{
				{ID: "signal_only", CitationRef: 0},
				{ID: "visible", Label: "buildAnalysisIR", Text: "分析入口", CitationRef: 0},
			},
		}},
		Citations: []types.Citation{{File: "internal/agent/analyzer.go", Line: 123}},
	}

	out := RenderAnswerDocument(doc, "zh")
	if strings.Contains(out, "-  (") || strings.Contains(out, "- (") {
		t.Fatalf("citation-only item must not render as a blank bullet:\n%s", out)
	}
	if !strings.Contains(out, "buildAnalysisIR") ||
		!strings.Contains(out, "internal/agent/analyzer.go:123") {
		t.Fatalf("visible cited item should still render:\n%s", out)
	}
	if !strings.Contains(out, "**引用**") {
		t.Fatalf("citation pool should remain available even when signal-only item is skipped:\n%s", out)
	}
}

func TestRenderV2_SectionCellOnlyItemsRemainVisible(t *testing.T) {
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{
		ID:    "frames",
		Kind:  types.BlockSection,
		Title: "关键栈帧",
		Items: []types.AnswerBlockItem{{
			ID:    "frame-1",
			Cells: []string{"1", "cache.(*Store).Get", "store.go:88", "日志中的崩溃帧"},
		}},
	}}}

	out := RenderAnswerDocument(doc, "zh")
	for _, want := range []string{"关键栈帧", "cache.(*Store).Get", "store.go:88", "日志中的崩溃帧"} {
		if !strings.Contains(out, want) {
			t.Fatalf("section cell-only item lost %q:\n%s", want, out)
		}
	}
}

func TestRenderV2_NilSafe(t *testing.T) {
	if got := RenderAnswerDocument(nil, "en"); got != "" {
		t.Errorf("nil doc should return empty; got %q", got)
	}
}

// ── B5-T7 V1/V2 一致性 fixture (smoke-level: V2 渲染产用户 visible markdown) ──

func TestRenderV2_AllBlockKindsCoveredBySwitch(t *testing.T) {
	// 结构性测试: 每 BlockKind 都被 renderer dispatch 处理 (即使是 no-op).
	// 手段: 构造一个 doc 含每种 BlockKind, 渲染不 panic 且非空.
	blocks := []types.AnswerBlock{
		{ID: "1", Kind: types.BlockSummary, Text: "x"},
		{ID: "2", Kind: types.BlockSection, Title: "S", Text: "y"},
		{ID: "3", Kind: types.BlockOrderedList, Items: []types.AnswerBlockItem{{Label: "a"}}},
		{ID: "4", Kind: types.BlockBulletList, Items: []types.AnswerBlockItem{{Label: "a"}}},
		{ID: "5", Kind: types.BlockScalar, Text: "42"},
		{ID: "6", Kind: types.BlockDecision, Text: "Yes"},
		{ID: "7", Kind: types.BlockTable, Items: []types.AnswerBlockItem{{Label: "a", Text: "b"}}},
		{ID: "8", Kind: types.BlockDiagram, Diagram: &types.AnswerDiagramBlock{Kind: types.DiagramFlow, Body: "x"}},
		{ID: "9", Kind: types.BlockCaveat, Text: "z"},
	}
	if len(blocks) != len(types.AllAnswerBlockKinds()) {
		t.Fatalf("test fixture covers %d kinds but AllAnswerBlockKinds has %d — update fixture",
			len(blocks), len(types.AllAnswerBlockKinds()))
	}
	doc := &types.AnswerDocumentV2{Blocks: blocks}
	out := RenderAnswerDocument(doc, "en")
	if out == "" {
		t.Fatal("expected non-empty render for full-coverage doc")
	}
}
