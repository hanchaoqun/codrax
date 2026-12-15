package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC406DepthDurationStaysWithItsGroup(t *testing.T) {
	for _, view := range []types.RuntimeMeasurementView{types.RuntimeMeasurementDistribution, types.RuntimeMeasurementMembers} {
		t.Run(string(view), func(t *testing.T) {
			ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
			before := string(hmc218CausalProjection(t, ctx))
			selected, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, view)
			refs[0].RowIndices = []int{2, 0}
			hmc364CompleteUnit(t, ctx, selected, types.InvestigationInterpretationUnit{Text: "Compare the time without accepted requests.", NativeRefs: refs})
			msg := dependencyObservationMessages(t, ctx.ShallowClone())
			_, tail, _ := strings.Cut(msg, "  native_reference_context=")
			line, _, _ := strings.Cut(tail, "\n")
			var contexts []investigationNativeReferenceContext
			if json.Unmarshal([]byte(line), &contexts) != nil || len(contexts) != 1 || len(contexts[0].RowDetails) != 2 {
				start := strings.Index(msg, "- unit[0]:")
				if start >= 0 && tail != "" {
					t.Logf("base %d, compact %d", len(msg)-len(tail)-start, len(line))
				}
				t.Fatalf("missing two cited rows: %s", line)
			}
			notes := contexts[0].RowDetails
			if !strings.Contains(notes[0], "本组零贡献 4 ms") || !strings.Contains(notes[1], "本组零贡献 0 ms") {
				t.Errorf("cited write and read lost their distinct measured gaps: %v", notes)
			}
			r := types.AnswerRuntimeMeasurementReceipt{ObservationID: refs[0].ObservationID, View: view}
			if !types.BindRuntimeMeasurementReceipt(&r, types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract) {
				t.Fatal("missing receipt")
			}
			want := []string{"0", "0", "4", "6"}
			if view == types.RuntimeMeasurementDistribution {
				want = append(want, "0")
			}
			details := r.BoundTable.RowDetails()
			if len(details) != len(want) {
				t.Fatal("lost detail or subtotal")
			}
			for i, n := range want {
				if !strings.Contains(details[i], "本组零贡献 "+n+" ms") {
					t.Errorf("row %d: %q", i, details[i])
				}
			}
			for _, kind := range []types.AnswerBlockKind{types.BlockSummary, types.BlockTable, types.BlockDiagram} {
				doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "group", Kind: kind, RuntimeMeasurement: &r}}}
				if got := render.RenderAnswerDocument(doc, "zh"); strings.Count(got, "本组零贡献") != len(want) {
					t.Errorf("%s lost group duration or double counted", kind)
				}
			}
			if before != string(hmc218CausalProjection(t, ctx)) {
				t.Fatal("changed causal projection")
			}
		})
	}
}
