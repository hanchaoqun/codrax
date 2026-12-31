package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC457BoundaryOwnership(t *testing.T) {
	ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	refs[0].RowIndices = []int{4, 0}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare the boundary events of the subtotal and the read group.", NativeRefs: refs})
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	rows := investigationNativeReferenceContexts(h, contract)[0][0].RowDetails
	// Both RQ reads that finish at or after the end count here. The
	// BIO read finishing exactly at the end is not part of this rollup.
	const note = "窗前发起→窗内完成：R×1；窗内发起→窗末或以后完成：R×2。"
	if len(rows) != 2 || !strings.Contains(rows[0], note) || strings.Contains(rows[1], note) {
		t.Error("missing subtotal-specific boundary owners in investigation")
	}
	if strings.Count(result.Summary, note) != 1 {
		t.Error("missing or duplicate boundary owners in public preview")
	}
	r := types.AnswerRuntimeMeasurementReceipt{ObservationID: sel[0].ObservationID, View: types.RuntimeMeasurementDistribution}
	if !types.BindRuntimeMeasurementReceipt(&r, contract) {
		t.Fatal("missing native distribution")
	}
	for _, k := range []types.AnswerBlockKind{types.BlockSummary, types.BlockTable, types.BlockDiagram} {
		doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "rows", Kind: k, RuntimeMeasurement: &r}}}
		body := render.RenderAnswerDocument(doc, "zh")
		for _, want := range []string{note, "面积用请求·ms", "不能据此判断设备排队与否、忙闲或线程等待"} {
			if strings.Count(body, want) != 1 {
				t.Errorf("%s: missing or duplicate %s", k, want)
			}
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed causal facts")
	}
}
