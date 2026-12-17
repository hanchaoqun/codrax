package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A real investigation cites endpoint totals in a different order than the
// query. Do not rely on abbreviated IDs or the order of the retained roster.
func TestHMC412CurrentEndpointLabelsSurviveCompaction(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, refs := hmc364RefsFor(t, ctx, "io_activity", types.RuntimeMeasurementSummary)
	if len(refs) != 5 {
		t.Fatalf("expected all five endpoint groups, got %d", len(refs))
	}
	unit := types.InvestigationInterpretationUnit{
		Text:       strings.Repeat("X", 950),
		NativeRefs: []types.InvestigationNativeRowReference{refs[4], refs[1], refs[0]},
	}
	hmc364CompleteUnit(t, ctx, sel, unit)
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	_, after, ok := strings.Cut(msg, "scope_by_source=")
	line, _, _ := strings.Cut(after, "\n")
	var scopes map[int]string
	if !ok || json.Unmarshal([]byte(line), &scopes) != nil || len(scopes) != len(unit.NativeRefs) {
		_, debug, _ := strings.Cut(msg, "## Independent Investigation Interpretation")
		t.Fatalf("same-request table scope lost beside compressed operands: %.540s", debug)
	}
	views := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract.Choices()
	for i, ref := range unit.NativeRefs {
		for _, v := range views {
			if v.ObservationID == ref.ObservationID && v.View == ref.View && scopes[i] != v.Label {
				t.Errorf("source %d got a different endpoint: %q vs %q", i, scopes[i], v.Label)
			}
		}
	}
	checkHMC396ReferenceIndex(t, msg, []types.InvestigationInterpretationUnit{unit})
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("navigation changed the causal projection")
	}
}

func TestHMC412LegendIsOptionalAndBoundToEachOfferedSource(t *testing.T) {
	ref := func(id string, view types.RuntimeMeasurementView) types.InvestigationNativeRowReference {
		return types.InvestigationNativeRowReference{ObservationID: id, View: view, RowIndices: []int{0}}
	}
	a, b := ref("a", types.RuntimeMeasurementSummary), ref("b", types.RuntimeMeasurementSummary)
	set := publishedInvestigationRows{
		units: []types.InvestigationInterpretationUnit{
			{NativeRefs: []types.InvestigationNativeRowReference{b, a}},
			{NativeRefs: []types.InvestigationNativeRowReference{ref("a", types.RuntimeMeasurementTimeline)}},
		},
		contexts: map[int][]investigationNativeReferenceContext{
			0: {{Label: "加载", publishedInRequest: true}, {Label: "绘制", publishedInRequest: true}},
			1: {{Label: "时序", publishedInRequest: true}},
		},
	}
	sources := []string{"b", "a"}
	const want = "scope_by_source={\"0\":\"加载\",\"1\":\"绘制\"}\n"
	if got := set.scopeLegend([]int{0}, sources, len(want)); got != want {
		t.Fatalf("changed order or charged runes: %s", got)
	}
	if set.scopeLegend([]int{0}, sources, len(want)-1) != "" ||
		set.scopeLegend([]int{0, 1}, sources, 2048) != "" {
		t.Fatal("overflow or conflicting view label was re-used")
	}
	set.contexts[0][0].publishedInRequest = false
	if set.scopeLegend([]int{0}, sources, 2048) != "" {
		t.Fatal("partial table was used as a source legend")
	}
}
