package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC397CitedViewsKeepTheirOwnPublication(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	// Same record, different views; different record, same view. The
	// distribution is selected but only the two members tables are cited.
	other, _ := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	census, groups := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	child, pairs := hmc364RefsFor(t, ctx, "io_inflight", types.RuntimeMeasurementMembers)
	if len(other) == 0 || len(census) == 0 || len(child) == 0 {
		t.Fatal("missing expected public views")
	}
	groups[0].RowIndices = []int{1, 0}
	unit := types.InvestigationInterpretationUnit{
		Text:        "Compare the observed request to the two groups.",
		NativeRefs:  []types.InvestigationNativeRowReference{pairs[0], groups[0]},
		Boundaries:  []string{"Request residence does not prove device or thread state."},
		SupportRefs: []string{"possible independent next step"},
	}
	sel := []types.AnswerRuntimeMeasurementReceipt{other[0], census[0], child[0]}
	hmc364CompleteUnit(t, ctx, sel, unit)
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	full := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, full)
	for i := range sel {
		if !types.BindRuntimeMeasurementReceipt(&sel[i], c) || !full.measurementViews[nativeFactHandoffViewKey(*sel[i].BoundTable)] {
			t.Fatalf("expected complete actual publication %d", i)
		}
	}
	all := answerDocSeparatedNativeFactHandoff(ctx, full)
	if !all.nativeViewsComplete() {
		t.Fatal("no full baseline")
	}
	checkHMC396ReferenceIndex(t, all.text, []types.InvestigationInterpretationUnit{unit})
	for _, tc := range []struct {
		name        string
		index       int
		rows, notes bool
	}{
		{"other_notes", 0, true, false}, {"other_rows", 0, false, true},
		{"cited_notes", 1, true, false}, {"cited_rows", 2, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := cloneNativePresentationReceipt(full)
			p.observeMeasurementViewDetails(*sel[tc.index].BoundTable, tc.rows, tc.notes)
			got := answerDocSeparatedNativeFactHandoff(ctx, p)
			if got.nativeViewsComplete() || got.completeViews != 2 || got.selectedViews != 3 || !strings.Contains(got.text, "2 of 3 selected views") {
				t.Fatal("lost the separate incomplete publication warning")
			}
			if (got.rowsCompleteViews == 3) != tc.rows || (got.notesCompleteViews == 3) != tc.notes {
				t.Fatal("row and note coverage were not counted independently")
			}
			if tc.index != 0 {
				if strings.Contains(got.text, unit.Text) || !strings.Contains(got.text, "0 of 1 declared units shown whole") {
					t.Fatal("a sibling view or another group certified the missing operand")
				}
				return
			}
			if got.publishedInterpretationBytes != all.publishedInterpretationBytes || got.publishedInterpretationBytes > 1800 {
				t.Fatalf("uncited publication displaced the comparison: retained %d, want %d", got.publishedInterpretationBytes, all.publishedInterpretationBytes)
			}
			checkHMC396ReferenceIndex(t, got.text, []types.InvestigationInterpretationUnit{unit})
		})
	}
	for _, lane := range []string{"diagnosis", "frame", "work_relation", "unspecified"} {
		t.Run(lane, func(t *testing.T) {
			causal := ctx.ShallowClone()
			ir := *ctx.AnalysisIR
			profile := *ir.RequestModel.RuntimeQuestionProfile
			if lane == "diagnosis" {
				profile.Scope = types.RuntimeQuestionScopeCausalDiagnosis
			}
			profile.FrameCausalityRequested = lane == "frame"
			profile.RuntimeWorkRelationRequested = lane == "work_relation"
			ir.RequestModel.RuntimeQuestionProfile = &profile
			if lane == "unspecified" {
				ir.RequestModel.RuntimeQuestionProfile = nil
			}
			causal.AnalysisIR = &ir
			p := cloneNativePresentationReceipt(full)
			p.observeMeasurementViewDetails(*sel[0].BoundTable, true, false)
			got := answerDocSeparatedNativeFactHandoff(causal, p)
			if !got.ownsCurrentNarrative || got.completeViews != 2 || strings.Contains(got.text, unit.Text) {
				t.Fatal("fact-set reuse escaped its scope")
			}
		})
	}
	// A publicly identical view has no private generation credential.
	detached := &answerDocNativePresentationReceipt{}
	for i, r := range sel {
		table := *r.BoundTable
		if i == 1 {
			b, err := json.Marshal(table)
			if err != nil {
				t.Fatal(err)
			}
			table = types.RuntimeMeasurementTable{}
			if err := json.Unmarshal(b, &table); err != nil {
				t.Fatal(err)
			}
		}
		detached.observeMeasurementView(table, true)
	}
	if got := answerDocSeparatedNativeFactHandoff(ctx, detached); got.completeViews != 2 || strings.Contains(got.text, unit.Text) {
		t.Fatal("decoded table lent private authority to the comparison")
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("causal projection changed")
	}
}
