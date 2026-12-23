package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC434FullSelectionMissingRowRepair(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	choices := tool.NativeFactHandoffChoices(bus)
	if len(choices) < 17 {
		t.Fatalf("need an over-budget current population: %d", len(choices))
	}
	row := func(i int) types.InvestigationNativeRowReference {
		return types.InvestigationNativeRowReference{ObservationID: choices[i].ObservationID, View: choices[i].View, RowIndices: []int{0}}
	}
	for _, tc := range []struct {
		n       int
		missing bool
	}{
		{15, true}, {16, true}, {16, false},
	} {
		n := tc.n
		other, code := row(16), "not_selected"
		if !tc.missing {
			other, code = row(0), "duplicate_view"
		}
		units := []types.InvestigationInterpretationUnit{
			{Text: "Each group has its own origin.", NativeRefs: []types.InvestigationNativeRowReference{row(0), other}},
			{Text: "Retain the coverage boundary.", NativeRefs: []types.InvestigationNativeRowReference{row(2)}},
		}
		raw, err := json.Marshal(map[string]any{"reason": "Review coverage.", "confidence": "high", "result_kind": "resolved",
			"native_fact_handoff": map[string]any{"runtime_measurements": choices[:n], "answer_display": choices[1:2], "interpretation_units": units}})
		if err != nil {
			t.Fatal(err)
		}
		result, err := (&tool.EmitInvestigationComplete{}).Execute(bus, raw)
		if err != nil || result.Success || result.Repair == nil || !strings.Contains(result.Summary, code) ||
			ctx.Mutable.AcceptedInvestigationNativeFactHandoff() != nil {
			t.Fatalf("missing current selection must remain rejected: %v %s", err, result.Summary)
		}
		for _, msg := range []string{result.Summary, result.Repair.Hint} {
			wantReview := tc.missing && n == 16
			if strings.Contains(msg, "review runtime_measurements positions") != wantReview ||
				wantReview && !strings.Contains(msg, "positions [3,4,5,6,7,8,9,10,11,12,13,14,15]") || strings.Contains(msg, choices[3].ObservationID) {
				t.Fatalf("review must preserve both cited and display-only pairs without echoing identifiers: %s", msg)
			}
		}
	}
}
