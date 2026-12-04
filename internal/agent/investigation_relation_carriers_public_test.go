package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A whole-view clue stays advisory in a requested relationship investigation;
// an optional or inactive relationship dimension cannot promote it into facts.
func TestBoundedFactInvestigationRelationCarriersPublicConsumers(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "en", types.RuntimeQuestionScopeBoundedFactSet, "")
	var selected types.AnswerRuntimeMeasurementReceipt
	for _, r := range tool.NativeFactHandoffChoices(types.ToolBusContext(ctx, types.AgentExplorer)) {
		if r.View == types.RuntimeMeasurementDistribution && strings.HasSuffix(r.ObservationID, "#io_inflight_groups") {
			selected = r
		}
	}
	if selected.ObservationID == "" {
		t.Fatal("missing native distribution")
	}
	const clue = "Consult the investigation for this separate explanation."
	raw, err := json.Marshal(map[string]any{
		"confidence": "high", "result_kind": "resolved", "reason": "Separate native evidence and investigation.",
		"native_fact_handoff": map[string]any{"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{selected},
			"interpretation_role": "independent_analysis", "interpretation_units": []types.InvestigationInterpretationUnit{{Text: clue, SupportRefs: []string{selected.ObservationID}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !r.Success || ctx.Mutable.AcceptedInvestigationNativeFactHandoff() == nil {
		t.Fatalf("public completion failed: %v / %s", err, r.Summary)
	}
	for _, tc := range []struct {
		name                               string
		direct, active, required, wantClue bool
	}{
		{"dedicated", true, false, false, true},
		{"legacy_required", false, true, true, true},
		{"legacy_optional", false, true, false, false},
		{"legacy_inactive", false, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := ctx.ShallowClone()
			ir, profile := *ctx.AnalysisIR, *ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile
			profile.RuntimeWorkRelationRequested = tc.direct
			ir.RequestModel.RuntimeQuestionProfile = &profile
			ir.RequestModel.RequestedAnswerDimensions = &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: tc.active,
				Dimensions: []types.RequestedAnswerDimension{{Index: 1, Role: types.RequestedAnswerDimensionRuntimeWorkRelation, Required: tc.required}}}
			c.AnalysisIR = &ir
			for stage, msg := range map[string]string{"extract": (&extractorEvaluator{}).BuildInitialInstruction(c.ShallowClone(), nil), "finalize": dependencyObservationMessages(t, c.ShallowClone())} {
				if strings.Contains(msg, clue) != tc.wantClue || (!tc.wantClue && !strings.Contains(msg, "whole-view locator")) {
					t.Errorf("%s: clue or recoverable index did not match the relationship request", stage)
				}
			}
		})
	}
}
