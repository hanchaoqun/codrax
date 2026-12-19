package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A separate aggregate can account for the requested membership. A selected
// native table is still a better layout than six copies of its measurements.
func TestHMC424InspectedGroupsUseJointLayoutWithoutRosterGrant(t *testing.T) {
	for _, inspectMembers := range []bool{true, false} {
		ctx := queryMembersHMC402(t, "")
		ctx.Language = "zh"
		rm := &ctx.AnalysisIR.RequestModel
		dims := []types.RequestedAnswerDimension{
			{Index: 1, Label: "α", Role: types.RequestedAnswerDimensionMemberSet, Required: true},
			{Index: 2, Label: "β", Role: types.RequestedAnswerDimensionObservedValue, Required: true},
		}
		rm.RequestedAnswerDimensions.Dimensions = dims
		ctx.Mutable.SetRequestModel(*rm)
		bus := types.ToolBusContext(ctx, types.AgentExplorer)
		choices := tool.RuntimeMemberSetChoices(bus)
		if len(choices) != 1 {
			t.Fatal(choices)
		}
		id := choices[0].ObservationID
		dist := choices[0]
		dist.View = types.RuntimeMeasurementDistribution
		inspected := []types.AnswerRuntimeMeasurementReceipt{dist}
		if inspectMembers {
			inspected = append(inspected, choices[0])
		}
		data, _ := json.Marshal(map[string]any{
			"reason": "Current measures", "confidence": "high", "result_kind": "resolved",
			"aggregate_facts":     []any{map[string]any{"kind": "member_set", "role": "principal_answer", "label": "groups", "value": "4", "support_refs": []string{id}, "members": []string{"block_rq/8,0/R", "block_bio/8,0/R", "block_rq/8,0/W", "block_rq/8,1/R"}}},
			"native_fact_handoff": map[string]any{"runtime_measurements": inspected, "interpretation_role": "independent_analysis", "interpretation": ""},
		})
		r, err := (&tool.EmitInvestigationComplete{}).Execute(bus, data)
		if err != nil || !r.Success || ctx.Mutable.AcceptedInvestigationNativeFactHandoff() == nil || len(ctx.Mutable.InvestigationMeasurementMemberSets()) != 0 {
			t.Fatalf("expected only inspection: %v %s", err, r.Summary)
		}
		ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
		before := string(hmc218CausalProjection(t, ctx))
		for _, m := range []string{renderAnswerDocRequestedAnswerDimensions(ctx), requestedAnswerDimensionCoverageHint(ctx, dims[1:], "zh")} {
			if strings.Contains(m, "同一张分组表") != inspectMembers {
				t.Errorf("inspection layout not bound to authorized table (members=%t)", inspectMembers)
			}
		}
		if len(ctx.Mutable.InvestigationMeasurementMemberSets()) != 0 || string(hmc218CausalProjection(t, ctx)) != before {
			t.Fatal("changed evidence")
		}
		ctx.Mutable.SetInvestigationComplete("superseded")
		if strings.Contains(renderAnswerDocRequestedAnswerDimensions(ctx), "同一张分组表") {
			t.Fatal("stale selection")
		}
	}
}
