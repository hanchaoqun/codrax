package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC456MergedPeakHandoff(t *testing.T) {
	ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	refs[0].RowIndices = []int{4, 0}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare a subtotal with its read group.", NativeRefs: refs})
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	rows := investigationNativeReferenceContexts(h, contract)[0][0].RowDetails
	const mix = "合并峰值中仅一种操作在途0 ms，多种操作同时在途2 ms。"
	if len(rows) != 2 || !strings.Contains(rows[0], mix) || strings.Contains(rows[1], mix) {
		t.Fatalf("wrong peak scope: %v", rows)
	}
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	if strings.Count(msg, "Cite a subtotal's own row number") != 1 || !strings.Contains(msg, "not a slowness threshold") {
		t.Error("missing or duplicated subtotal guidance")
	}
	r := types.AnswerRuntimeMeasurementReceipt{ObservationID: sel[0].ObservationID, View: types.RuntimeMeasurementDistribution}
	if !types.BindRuntimeMeasurementReceipt(&r, contract) {
		t.Fatal("missing native view")
	}
	notes := hmc282SelectorNotes(t, msg)[r.ObservationID+"/"+string(r.View)]
	check := func(face, body string) {
		if strings.Count(body, mix) != 1 || !strings.Contains(body, "峰值分 2 段，合计 2 ms") {
			t.Errorf("missing or duplicated merged peak partition on %s", face)
		}
	}
	check("tool", result.Summary)
	check("selector", strings.Join(notes, " "))
	for _, k := range []types.AnswerBlockKind{types.BlockSummary, types.BlockTable, types.BlockDiagram} {
		doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "rows", Kind: k, RuntimeMeasurement: &r}}}
		check(string(k), render.RenderAnswerDocument(doc, "zh"))
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed trace causal projection")
	}
}
