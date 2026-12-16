package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC410IOEndpointRowsAndDisjointPeaks(t *testing.T) {
	ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	refs[0].RowIndices = []int{1, 0}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare the two read groups.", NativeRefs: refs})
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	c := investigationNativeReferenceContexts(h, contract)[0][0]
	if len(c.RowDetails) != 2 || len(c.Rows) != 2 || c.Rows[0][1] != "block_bio" || c.Rows[1][1] != "block_rq" {
		t.Fatal("missing original group identities")
	}
	const read = "两端在窗 1、仅发起 2、仅完成 1、两端在窗外 0"
	const bio = "两端在窗 0、仅发起 1、仅完成 0、两端在窗外 0"
	const peak = "峰值分 2 段，合计 4 ms"
	if !strings.Contains(c.RowDetails[0], bio) || !strings.Contains(c.RowDetails[1], read) || !strings.Contains(c.RowDetails[1], peak) {
		t.Errorf("wrong row scope or discontinuous peak lost: %v", c.RowDetails)
	}
	if !strings.Contains(result.Summary, peak) {
		t.Error("query preview lost the peak partition")
	}
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	for _, v := range []types.RuntimeMeasurementView{types.RuntimeMeasurementMembers, types.RuntimeMeasurementDistribution} {
		r := types.AnswerRuntimeMeasurementReceipt{ObservationID: sel[0].ObservationID, View: v}
		if !types.BindRuntimeMeasurementReceipt(&r, contract) {
			t.Fatal("missing native view")
		}
		notes := hmc282SelectorNotes(t, msg)[r.ObservationID+"/"+string(v)]
		want := []string{peak}
		if v == types.RuntimeMeasurementMembers {
			want = append(want, read, bio, "两端在窗 2、仅发起 0、仅完成 0、两端在窗外 0", "两端在窗 1、仅发起 0、仅完成 0、两端在窗外 0")
		} else {
			// The RQ subtotal has its own independent depth sweep; the two peak spans
			// are [2,3) and [8,9) ms rather than [2,4) and [8,10).
			want = append(want, "峰值分 2 段，合计 2 ms")
		}
		check := func(surface, body string) {
			for _, s := range want {
				if strings.Count(body, s) != 1 {
					t.Errorf("%s/%s lost or duplicated %q", v, surface, s)
				}
			}
		}
		check("selector", strings.Join(notes, " "))
		for _, k := range []types.AnswerBlockKind{types.BlockSummary, types.BlockTable, types.BlockDiagram} {
			doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "rows", Kind: k, RuntimeMeasurement: &r}}}
			check(string(k), render.RenderAnswerDocument(doc, "zh"))
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed causal projection")
	}
}
