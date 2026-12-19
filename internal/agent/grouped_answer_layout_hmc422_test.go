package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC422NativeGroupLayoutUsesBoundPublicSelection(t *testing.T) {
	ctx := queryMembersHMC402(t, "")
	ctx.Language = "zh"
	rm := &ctx.AnalysisIR.RequestModel
	dims := []types.RequestedAnswerDimension{
		{Index: 1, Label: "α", Role: types.RequestedAnswerDimensionMemberSet, Required: true},
		{Index: 2, Label: "β", Role: types.RequestedAnswerDimensionObservedValue, Required: true},
		{Index: 3, Label: "γ", Role: types.RequestedAnswerDimensionCount, Required: true},
	}
	rm.RequestedAnswerDimensions = &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Confidence: 1, Dimensions: dims}
	ctx.Mutable.SetRequestModel(*rm)
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	if groupedAnswerLayout(ctx, view, true) != "" {
		t.Fatal("no roster was selected")
	}
	var receipts []types.AnswerRuntimeMeasurementReceipt
	for _, table := range view.RuntimeMeasurementContract.Offer() {
		if table.View == types.RuntimeMeasurementMembers && table.Grouping != nil && table.MemberSet != nil && table.MemberSet.PopulationID == types.RuntimeIOInFlightGroupsPredicate {
			receipts = append(receipts, types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View})
		}
	}
	if len(receipts) != 1 {
		t.Fatalf("need one native group selector: %v", receipts)
	}
	data, _ := json.Marshal(map[string]any{"reason": "measured", "confidence": "high", "result_kind": "resolved", "runtime_measurement_member_sets": receipts})
	result, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), data)
	if err != nil || !ctx.Mutable.IsInvestigationComplete() || len(ctx.Mutable.InvestigationMeasurementMemberSets()) != 1 {
		t.Fatalf("missing public selection: %v %s", err, result.Summary)
	}
	before := string(hmc218CausalProjection(t, ctx))
	for stage, msg := range map[string]string{"initial": renderAnswerDocRequestedAnswerDimensions(ctx), "repair": requestedAnswerDimensionCoverageHint(ctx, dims[1:], "zh")} {
		if strings.Count(msg, "同一张分组表") != 1 || strings.Contains(msg, "每个维度都是独立的可见输出面") || !strings.Contains(msg, "摘要") {
			t.Errorf("%s: missing joint layout: %s", stage, msg)
		}
	}
	if string(hmc218CausalProjection(t, ctx)) != before {
		t.Fatal("layout changed projection")
	}
	view = types.BuildAnswerSemanticViewForAgentContext(ctx)
	if indices := view.RuntimeMeasurementContract.NativeDisplayDimensionsForSelector(receipts[0].ObservationID, receipts[0].View); len(indices) != 1 || indices[0] != 1 {
		t.Fatal("layout granted extra coverage", indices)
	}
	end := 1.011
	rm.RuntimeArtifactScopeProfile.TimeEnd = &end
	if groupedAnswerLayout(ctx, view, true) != "" {
		t.Fatal("changed window inherited the layout")
	}
	end = 1.01
	if groupedAnswerLayout(ctx, view, true) == "" {
		t.Fatal("restored window missing")
	}
	receipts[0].ObservationID = "stale"
	ctx.Mutable.SetInvestigationMeasurementMemberSets(receipts)
	if groupedAnswerLayout(ctx, view, true) != "" {
		t.Fatal("unbound selector inherited layout")
	}
}
