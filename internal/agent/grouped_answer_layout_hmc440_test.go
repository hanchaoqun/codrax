package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A per-member answer may name only measures and limits as dimensions.
// Its current selected roster, not the words in those labels, owns the rows.
func TestHMC440LayoutWithSelectedGroupsAndMeasuresOnly(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			ctx := queryMembersHMC402(t, "")
			rm := &ctx.AnalysisIR.RequestModel
			ctx.Language, rm.Language = lang, lang
			dims := []types.RequestedAnswerDimension{
				{Index: 1, Label: "α", Role: types.RequestedAnswerDimensionObservedValue, Required: true},
				{Index: 2, Label: "β", Role: types.RequestedAnswerDimensionCount, Required: true},
				{Index: 3, Label: "γ", Role: types.RequestedAnswerDimensionBoundary, Required: true},
			}
			rm.RequestedAnswerDimensions.Dimensions = dims
			ctx.Mutable.SetRequestModel(*rm)
			bus := types.ToolBusContext(ctx, types.AgentExplorer)
			choices := tool.RuntimeMemberSetChoices(bus)
			if len(choices) != 1 || groupedAnswerLayout(ctx, types.BuildAnswerSemanticViewForAgentContext(ctx), true) != "" {
				t.Fatal("an offered table alone is not a selected group roster")
			}
			raw, err := json.Marshal(map[string]any{
				"confidence": "high", "reason": "Checked the groups.", "result_kind": "resolved",
				"runtime_measurement_member_sets": choices,
			})
			if err != nil {
				t.Fatal(err)
			}
			r, err := (&tool.EmitInvestigationComplete{}).Execute(bus, raw)
			if err != nil || !r.Success || !ctx.Mutable.IsInvestigationComplete() {
				t.Fatalf("public roster selection: %v %s", err, r.Summary)
			}
			ctx.Stage, ctx.AgentName = types.StageFinalize, types.AgentFinalizer
			before := string(hmc218CausalProjection(t, ctx))
			view := types.BuildAnswerSemanticViewForAgentContext(ctx)
			for stage, msg := range map[string]string{
				"first":  dependencyObservationMessages(t, ctx.ShallowClone()),
				"repair": requestedAnswerDimensionCoverageHint(ctx, dims[1:], lang),
			} {
				if strings.Count(msg, jointTableTeaching(lang == "zh")) != 1 || strings.Contains(msg, "每个维度都是独立的可见输出面") || strings.Contains(msg, "Every dimension is an independent visible output surface") {
					t.Errorf("%s must request one joint table, differences and limits", stage)
				}
			}
			if len(view.RuntimeMeasurementContract.NativeDisplayDimensionChoices()) != 0 || before != string(hmc218CausalProjection(t, ctx)) {
				t.Fatal("layout granted coverage or changed causal projection")
			}
			checkOff := func(reason string) {
				t.Helper()
				if groupedAnswerLayout(ctx, view, true) != "" {
					t.Error(reason)
				}
			}
			rm.Predicates.HasPerMemberTable = false
			checkOff("counts alone triggered grouped layout")
			rm.Predicates.HasPerMemberTable = true
			dims[0].Required, dims[1].Required = false, false
			checkOff("no required measure")
			dims[0].Required, dims[1].Required = true, true
			end := 1.02
			rm.RuntimeArtifactScopeProfile.TimeEnd = &end
			checkOff("different window")
			end = 1.01
			choices[0].ObservationID = "obsolete"
			ctx.Mutable.SetInvestigationMeasurementMemberSets(choices)
			checkOff("stale selection")
		})
	}
}
