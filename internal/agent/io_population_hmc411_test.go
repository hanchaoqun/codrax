package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC411PopulationAndAreaHandoff(t *testing.T) {
	ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	refs[0].RowIndices = []int{0}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Read requests.", NativeRefs: refs})
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	detail := investigationNativeReferenceContexts(h, contract)[0][0].RowDetails[0]
	const family = "窗内发起事件 10，其中获配 7；相交配对 8（含窗外发起 1）"
	const area = "14 请求·ms ÷ 10 ms ≈ 1.4 个"
	const group = "范围内发起=6，其中获配=3；相交完整配对请求=4"
	if !strings.Contains(detail, area) || strings.Contains(detail, family) {
		t.Errorf("row must explain area without assigning family counts: %s", detail)
	}
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	for k, s := range map[string]string{"tool": result.Summary, "final": msg} {
		for _, want := range []string{group, family} {
			if !strings.Contains(s, want) {
				t.Errorf("%s missing %s", k, want)
			}
		}
	}
	for _, v := range []types.RuntimeMeasurementView{types.RuntimeMeasurementMembers, types.RuntimeMeasurementDistribution} {
		r := types.AnswerRuntimeMeasurementReceipt{ObservationID: sel[0].ObservationID, View: v}
		if !types.BindRuntimeMeasurementReceipt(&r, contract) {
			t.Fatal("missing receipt")
		}
		for _, k := range []types.AnswerBlockKind{types.BlockSummary, types.BlockTable, types.BlockDiagram} {
			doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "view", Kind: k, RuntimeMeasurement: &r}}}
			body := render.RenderAnswerDocument(doc, "zh")
			for _, want := range []string{family, area, "不能据此判断设备排队"} {
				if strings.Count(body, want) != 1 {
					t.Errorf("%s/%s wrong frequency for %s", v, k, want)
				}
			}
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("IO changes affected causal projection")
	}
}
