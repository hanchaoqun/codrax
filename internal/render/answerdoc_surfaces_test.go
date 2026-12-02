package render

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestRenderV2_WorkbenchNarrativePrecedesNativeTimeline(t *testing.T) {
	doc := &types.AnswerDocumentV2{FrameMeasurements: &types.AnswerFrameMeasurements{}, Blocks: []types.AnswerBlock{
		{Kind: types.BlockSummary, Text: "观察到主线程等待。"},
		{Kind: types.BlockTable, Title: "原始调度时间线", SystemGeneratedKind: types.AnswerSystemGeneratedRuntimeTrace},
		{Kind: types.BlockTable, Title: "局部原生统计", SystemGeneratedKind: types.AnswerSystemGeneratedNativeFacts},
		{Kind: types.BlockSection, Text: "等待区间与本帧的依赖仍需核实。"},
	}}
	got := RenderAnswerDocumentSurfaces(doc, "zh")
	previous := -1
	for _, part := range []string{doc.Blocks[0].Text, doc.Blocks[3].Text, "帧窗口实测明细", doc.Blocks[1].Title, doc.Blocks[2].Title} {
		position := strings.Index(got.Answer, part)
		if position <= previous || strings.Count(got.Answer, part) != 1 {
			t.Fatalf("missing, duplicated, or out-of-order section %q: %q", part, got.Answer)
		}
		previous = position
	}
}

func TestRenderV2_PairedFrameEvidenceFollowsAnswer(t *testing.T) {
	baseline, current, delta := int64(7_325_000), int64(29_775_000), int64(22_450_000)
	lockDeltaMs := 22.450
	fact := &types.TraceComparisonFact{
		Metric: "layout", Status: "available", CausalStatus: "unresolved", Delta: &delta,
		Baseline: &types.TraceComparisonMeasurement{ID: "baseline", Value: &baseline},
		Current:  &types.TraceComparisonMeasurement{ID: "current", Value: &current},
	}
	evidence := &types.TraceFrameComparisonEvidence{
		SelectionGrade: "reference_only",
		Phases:         []types.TraceComparisonPhase{{Duration: fact}},
		LockWaits:      []types.TraceFrameLockWaitComparison{{Path: []string{"layout", "monitor"}, DeltaMs: &lockDeltaMs}},
	}
	doc := &types.AnswerDocumentV2{VerifiedTraceComparison: evidence, Blocks: []types.AnswerBlock{
		{ID: "conclusion", Kind: types.BlockSummary, Text: "结论：目标帧多耗时主要集中在 layout。"},
		{ID: "table", Kind: types.BlockTable, Title: "模型对比表"},
		{ID: "limits", Kind: types.BlockSection, Text: "因果边界：尚未确认等待依赖。"},
	}}
	got := RenderAnswerDocumentSurfaces(doc, "zh")
	if !strings.HasPrefix(got.Answer, doc.Blocks[0].Text) {
		t.Fatalf("published answer did not start with the authored conclusion: %q", got.Answer)
	}
	previous := -1
	for _, want := range []string{"模型对比表", doc.Blocks[2].Text, "逐帧对应关系仍未确认", "已核验的内部阶段与线程状态", "双侧锁等待与持锁侧证据"} {
		position := strings.Index(got.Answer, want)
		if position <= previous || strings.Count(got.Answer, want) != 1 {
			t.Fatalf("missing, duplicated, or out-of-order section %q: %q", want, got.Answer)
		}
		previous = position
	}
	if strings.Contains(got.Primary+got.Principal, "双侧锁等待与持锁侧证据") ||
		got.ComparisonReport == nil || got.ComparisonReport.VerifiedEvidence != evidence ||
		len(got.ComparisonReport.Comparisons) != 1 || !reflect.DeepEqual(got.ComparisonReport.Comparisons[0], fact) {
		t.Fatalf("moving the evidence changed answer ownership or the structured comparison: %+v", got)
	}
}

func TestRenderV2_VerifiedFrameWindowSurvivesMissingDraft(t *testing.T) {
	baseline := types.TraceFrameAnchor{ID: 81, TID: 12, StartNS: 1_000_000_000, EndNS: 1_004_000_000}
	current := types.TraceFrameAnchor{ID: 37, TID: 45, StartNS: 2_000_000_000, EndNS: 2_007_000_000}
	b, c, d := int64(4_000_000), int64(7_000_000), int64(3_000_000)
	evidence := &types.TraceFrameComparisonEvidence{Pair: types.TraceFramePair{Baseline: baseline, Current: current}, Window: &types.TraceComparisonFact{
		ID: "window", Status: "available", Delta: &d,
		Baseline: &types.TraceComparisonMeasurement{ID: "b", Value: &b},
		Current:  &types.TraceComparisonMeasurement{ID: "c", Value: &c},
	}}
	surfaces := RenderAnswerDocumentSurfaces(&types.AnswerDocumentV2{VerifiedTraceComparison: evidence}, "zh")
	if surfaces.ComparisonReport == nil || surfaces.ComparisonReport.VerifiedEvidence != evidence ||
		!strings.Contains(surfaces.Answer, baseline.String()) || !strings.Contains(surfaces.Answer, current.String()) ||
		!strings.Contains(surfaces.Answer, "+3.000 ms") || surfaces.Primary != "" {
		t.Fatalf("verified evidence missing from delivery: %+v", surfaces)
	}
}

func TestRenderV2_ExclusiveRunningAccountsSurviveUnpairedPaths(t *testing.T) {
	baseUnassigned, targetUnassigned := .082, .216
	baseWindow, targetWindow, delta := int64(1_753_000), int64(5_178_000), int64(3_425_000)
	evidence := &types.TraceFrameComparisonEvidence{
		Window: &types.TraceComparisonFact{ID: "window", Status: "available", Delta: &delta,
			Baseline: &types.TraceComparisonMeasurement{ID: "b", Value: &baseWindow},
			Current:  &types.TraceComparisonMeasurement{ID: "c", Value: &targetWindow}},
		BaselineRunning: &types.TraceFrameRunningAccount{MappedMs: 1.131, UnassignedMs: &baseUnassigned},
		CurrentRunning: &types.TraceFrameRunningAccount{MappedMs: 4.303, UnassignedMs: &targetUnassigned,
			Paths: []types.TraceFrameRunningPath{{Path: []string{"layout"}, Calls: 1, RunningMs: 1.014, FirstLine: 21}}},
	}
	surfaces := RenderAnswerDocumentSurfaces(&types.AnswerDocumentV2{VerifiedTraceComparison: evidence}, "zh")
	for _, want := range []string{"基线侧业务路径独占 Running", "目标侧业务路径独占 Running", "1.131 ms", "4.303 ms", "layout: 1.014 ms"} {
		if !strings.Contains(surfaces.Answer, want) {
			t.Fatalf("unpaired Running account missing %q: %s", want, surfaces.Answer)
		}
	}
	if surfaces.ComparisonReport == nil || surfaces.ComparisonReport.VerifiedEvidence != evidence || len(evidence.RunningDeltas) != 0 {
		t.Fatalf("rendering changed the structured account: %+v", surfaces.ComparisonReport)
	}
}

func TestAnswerRenderedSurfacesFollowOwnershipNotTitlesOrPositions(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, heading := range []string{"主要时间占用", "Trace 因果投影", "renamed system chapter"} {
			doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{
				{ID: "front", Kind: types.BlockSection, Title: heading, Text: "system-only-marker", SystemGeneratedKind: types.AnswerSystemGeneratedRuntimeTrace},
				{ID: "model", Kind: types.BlockSection, Title: "Trace 因果投影", Text: "model-owned-before"},
				{ID: "middle", Kind: types.BlockSection, Text: "system-middle-marker", SystemGeneratedKind: types.AnswerSystemGeneratedEvidenceSupplement},
				{ID: "patched-summary", Kind: types.BlockSummary, Text: "model-owned-after"},
			}, Citations: []types.Citation{{File: "citation-only.go", Line: 1}}, Snippets: []types.CodeSnippet{{File: "snippet.go", StartLine: 1, Code: "snippet-only-marker"}}}
			before := types.CaptureSystemGeneratedBlockKinds(doc)
			s := RenderAnswerDocumentWithAttachmentSurfaces(doc, []types.AnswerDisplayAttachment{{Kind: types.AnswerDisplayAttachmentText, Body: "recovery-only-marker"}}, lang)
			if s.Answer != RenderAnswerDocumentWithAttachments(doc, []types.AnswerDisplayAttachment{{Kind: types.AnswerDisplayAttachmentText, Body: "recovery-only-marker"}}, lang) {
				t.Fatal("audit changed the answer")
			}
			for _, text := range []string{"model-owned-before", "model-owned-after", "Trace 因果投影"} {
				if !strings.Contains(s.Primary, text) || !strings.Contains(s.Principal, text) {
					t.Fatalf("lost model text %q: %+v", text, s)
				}
			}
			for _, text := range []string{"system-only-marker", "system-middle-marker", "recovery-only-marker"} {
				if !strings.Contains(s.Answer, text) || strings.Contains(s.Primary+s.Principal, text) {
					t.Fatalf("ownership leak %q: %+v", text, s)
				}
			}
			for _, text := range []string{"citation-only.go", "snippet-only-marker"} {
				if strings.Contains(s.Primary, text) || !strings.Contains(s.Principal, text) {
					t.Fatalf("appendix scope %q: %+v", text, s)
				}
			}
			if !reflect.DeepEqual(before, types.CaptureSystemGeneratedBlockKinds(doc)) {
				t.Fatal("mutated private ownership")
			}
		}
	}
}

func TestAnswerRenderedSurfacesDoNotResurrectDeduplicatedContent(t *testing.T) {
	items := []types.AnswerBlockItem{{Text: "only-in-system-table"}}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{
		{ID: "model-section", Kind: types.BlockSection, Text: "model text", Items: items},
		{ID: "system-table", Kind: types.BlockTable, Items: items, SystemGeneratedKind: types.AnswerSystemGeneratedRuntimeTrace},
	}}
	s := RenderAnswerDocumentSurfaces(doc, "zh")
	if !strings.Contains(s.Answer, items[0].Text) || strings.Contains(s.Primary, items[0].Text) {
		t.Fatalf("filtered re-render resurrected hidden content: %+v", s)
	}
}

func TestAnswerRenderedSurfacesJSONCannotMintOwnership(t *testing.T) {
	var doc types.AnswerDocumentV2
	if err := json.Unmarshal([]byte(`{"blocks":[{"id":"runtime_trace_causal_projection","kind":"section","title":"Trace 因果投影","text":"model statement","system_generated_kind":"runtime_trace"}]}`), &doc); err != nil {
		t.Fatal(err)
	}
	if s := RenderAnswerDocumentSurfaces(&doc, "zh"); !strings.Contains(s.Primary, "model statement") {
		t.Fatalf("model JSON hid its statement: %+v", s)
	}
}

func TestAnswerRenderedSurfacesMixedDocumentCaveatsCannotProveModelExplanation(t *testing.T) {
	doc := &types.AnswerDocumentV2{
		Blocks:                []types.AnswerBlock{{ID: "model", Kind: types.BlockCaveat, Text: "model-owned-caveat"}},
		Caveats:               []string{"system-added-measurement-47ms", "unattributed-document-caveat"},
		MissingRequestedRoles: []types.AnswerMissingRequestedRole{{Role: types.EvidenceDiagramRoleConfig, Label: "unattributed-role-receipt"}},
	}
	for _, lang := range []string{"zh", "en"} {
		s := RenderAnswerDocumentSurfaces(doc, lang)
		for _, want := range []string{"system-added-measurement-47ms", "unattributed-document-caveat", "unattributed-role-receipt"} {
			if !strings.Contains(s.Answer, want) || strings.Contains(s.Primary+s.Principal, want) {
				t.Fatalf("mixed document-level metadata borrowed model authority: %q: %+v", want, s)
			}
		}
		if !strings.Contains(s.Primary, "model-owned-caveat") {
			t.Fatal("an actual model caveat block was excluded")
		}
	}
}
