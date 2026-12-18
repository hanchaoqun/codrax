package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC414PeakBoundsBelongToTheirOwnGroup(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	refs[0].RowIndices = []int{2, 0}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare writes and reads.", NativeRefs: refs})
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	c := investigationNativeReferenceContexts(h, contract)[0][0]
	const want = "峰值分 2 段，合计 6 ms，单段最短 2 ms、最长 4 ms"
	if len(c.RowDetails) != 2 || !strings.Contains(c.RowDetails[0], want) || strings.Contains(c.RowDetails[1], want) {
		t.Errorf("range missing or attached to the wrong group: %v", c.RowDetails)
	}
	// Fit exactly the row details without either piece of display header.
	// The title and columns must remain local until this view was published.
	preview := func(budget int) investigationInterpretationPreview {
		return previewInvestigationInterpretationWithReferenceContexts(h, budget, strings.TrimSpace, true, map[int][]investigationNativeReferenceContext{0: {c}})
	}
	compact := compactInvestigationNativeReferenceContexts([]investigationNativeReferenceContext{c})
	withHeader, _ := json.Marshal(compact)
	compact[0].Label, compact[0].Columns, compact[0].ColumnsInView = "", nil, true
	compact[0].RowDetails = c.RowDetails
	withDetails, _ := json.Marshal(compact)
	c.RowDetails = nil
	c.publishedInRequest = false
	base := preview(0).unitBytes[0]
	full, _ := json.Marshal(investigationNativeReferenceNavigation([]investigationNativeReferenceContext{c}))
	c.RowDetails = compact[0].RowDetails
	budget := base - len(full) + len(withDetails)
	local := preview(budget)
	if !strings.Contains(local.text, string(withHeader)) || local.publishedBytes > budget {
		t.Fatalf("unpublished view lost its own header: %s", local.text)
	}
	c.publishedInRequest = true
	shared := preview(budget)
	if !strings.Contains(shared.text, string(withDetails)) || shared.publishedBytes != budget {
		t.Fatalf("exact published view lost its aligned details: %s", shared.text)
	}
	for _, view := range []types.RuntimeMeasurementView{types.RuntimeMeasurementMembers, types.RuntimeMeasurementDistribution} {
		r := types.AnswerRuntimeMeasurementReceipt{ObservationID: sel[0].ObservationID, View: view}
		if !types.BindRuntimeMeasurementReceipt(&r, contract) {
			t.Fatal("missing native view")
		}
		for _, k := range []types.AnswerBlockKind{types.BlockSummary, types.BlockTable, types.BlockDiagram} {
			doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "rows", Kind: k, RuntimeMeasurement: &r}}}
			if strings.Count(render.RenderAnswerDocument(doc, "zh"), want) != 1 {
				t.Errorf("%s/%s lost or repeated the range", view, k)
			}
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("bounds granted causal authority")
	}
}
