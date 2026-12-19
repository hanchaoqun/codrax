package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC438PairedEndpointTimesReachIOGroupRows(t *testing.T) {
	// The RQ read changes members at 1.006 despite unchanged depth. The
	// ambiguous and unpaired starts at 1.003/1.009 do not add subtotal times.
	const swap = "发起完成同刻1处，首处1.006000s（发1完1）"
	const none = "发起完成同刻0处"
	for _, view := range []types.RuntimeMeasurementView{types.RuntimeMeasurementMembers, types.RuntimeMeasurementDistribution} {
		t.Run(string(view), func(t *testing.T) {
			ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
			before := string(hmc218CausalProjection(t, ctx))
			if !strings.Contains(result.Summary, swap) {
				t.Error("initial investigation missing simultaneous endpoints")
			}
			sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, view)
			refs[0].RowIndices = []int{2, 0}
			hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare the two operations.", NativeRefs: refs})
			msg := dependencyObservationMessages(t, ctx.ShallowClone())
			receipt := sel[0]
			if !types.BindRuntimeMeasurementReceipt(&receipt, types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract) {
				t.Fatal("missing current native table")
			}
			rows := receipt.BoundTable.RowDetails()
			want := []string{swap, none, none, none}
			if view == types.RuntimeMeasurementDistribution {
				want = append(want, swap)
			}
			if len(rows) != len(want) {
				t.Fatal("changed row population")
			}
			for i, s := range want {
				if strings.Count(rows[i], s) != 1 {
					t.Errorf("row %d lost its own endpoint witness: %s", i, rows[i])
				}
			}
			notes := hmc282SelectorNotes(t, msg)[receipt.ObservationID+"/"+string(view)]
			doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "group", Kind: types.BlockTable, RuntimeMeasurement: &receipt}}}
			for face, text := range map[string]string{"final prompt": strings.Join(notes, " "), "render": render.RenderAnswerDocument(doc, "zh")} {
				if strings.Count(text, swap) != len(want)-3 || strings.Count(text, none) != 3 {
					t.Errorf("%s lost or repeated group evidence", face)
				}
				for _, phrase := range []string{"同刻不证先后", "窗内深度段只用裁后端点", "不能断言同一物理 IO"} {
					if strings.Count(text, phrase) != 1 {
						t.Errorf("%s needs one %q", face, phrase)
					}
				}
			}
			if before != string(hmc218CausalProjection(t, ctx)) {
				t.Fatal("endpoint context changed causal projection")
			}
		})
	}
}
