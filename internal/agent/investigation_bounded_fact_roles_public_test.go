package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Reproduce the actual completion shape: the whole selected observation was
// the only locator for each verdict, not a row address or independent source.
func TestBoundedFactInvestigationRolesPublicConsumers(t *testing.T) {
	checkBoundedFactInvestigationRolesPublicConsumers(t, []string{"facts", "diagnosis", "frame", "work_relation"})
}

// The two representations of a requested relation must deliver the same clue.
// An optional or inactive dimension does not change a fact-only question.
func TestBoundedFactInvestigationRelationCarriersPublicConsumers(t *testing.T) {
	checkBoundedFactInvestigationRolesPublicConsumers(t, []string{"work_relation", "legacy_required", "legacy_optional", "legacy_inactive"})
}

func checkBoundedFactInvestigationRolesPublicConsumers(t *testing.T, scopes []string) {
	t.Helper()
	ctx, _, _ := ioInFlightPublicContext(t, "en", types.RuntimeQuestionScopeBoundedFactSet, "")
	var selected types.AnswerRuntimeMeasurementReceipt
	for _, r := range tool.NativeFactHandoffChoices(types.ToolBusContext(ctx, types.AgentExplorer)) {
		if r.View == types.RuntimeMeasurementDistribution && strings.HasSuffix(r.ObservationID, "#io_inflight_groups") {
			selected = r
		}
	}
	if selected.ObservationID == "" {
		t.Fatal("no actual native matrix")
	}
	const unsupported = "A possible underlying mechanism was assessed by the investigator."
	const business = "Compare this business step with its source-level callback."
	const arithmetic = "The independent intersection is not the entire arrival population."
	units := []types.InvestigationInterpretationUnit{
		{Text: unsupported, SupportRefs: []string{selected.ObservationID}},
		{Text: business, Boundaries: []string{"Not a verified dependency."}, SupportRefs: []string{"callback.go:17"}},
		{Text: arithmetic, NativeRefs: []types.InvestigationNativeRowReference{{ObservationID: selected.ObservationID, View: selected.View, RowIndices: []int{0}}}},
	}
	raw, _ := json.Marshal(map[string]any{
		"confidence": "high", "result_kind": "resolved", "reason": "Typed native table and separate investigation.",
		"native_fact_handoff": map[string]any{"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{selected},
			"interpretation_role": "independent_analysis", "interpretation_units": units},
	})
	r, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !r.Success || ctx.Mutable.AcceptedInvestigationNativeFactHandoff() == nil {
		t.Fatalf("public completion failed: %v / %s", err, r.Summary)
	}
	before, _ := json.Marshal(ctx.Mutable.AcceptedInvestigationNativeFactHandoff())
	for _, scope := range scopes {
		t.Run(scope, func(t *testing.T) {
			copy := ctx.ShallowClone()
			ir, rm, profile := *ctx.AnalysisIR, ctx.AnalysisIR.RequestModel, *ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile
			if scope == "diagnosis" {
				profile.Scope = types.RuntimeQuestionScopeCausalDiagnosis
			}
			profile.FrameCausalityRequested = scope == "frame"
			profile.RuntimeWorkRelationRequested = scope == "work_relation"
			rm.RuntimeQuestionProfile = &profile
			switch scope {
			case "legacy_required", "legacy_optional", "legacy_inactive":
				rm.RequestedAnswerDimensions = &types.RequestedAnswerDimensionProfile{
					IsDimensionedAnswer: scope != "legacy_inactive",
					Dimensions: []types.RequestedAnswerDimension{{
						Index: 1, Role: types.RequestedAnswerDimensionRuntimeWorkRelation, Required: scope != "legacy_optional",
					}},
				}
			}
			ir.RequestModel = rm
			copy.AnalysisIR = &ir
			for stage, msg := range map[string]string{
				"extract":  (&extractorEvaluator{}).BuildInitialInstruction(copy.ShallowClone(), nil),
				"finalize": dependencyObservationMessages(t, copy.ShallowClone()),
			} {
				if scope != "facts" && scope != "legacy_optional" && scope != "legacy_inactive" {
					if !strings.Contains(msg, unsupported) {
						t.Errorf("%s: bounded presentation policy escaped its scope", stage)
					}
					continue
				}
				if strings.Contains(msg, unsupported) || !strings.Contains(msg, "whole-view locator") {
					t.Errorf("%s: whole-observation opinion occupied the fact prompt without a separate basis", stage)
				}
				if !strings.Contains(msg, arithmetic) || strings.Index(msg, arithmetic) > strings.Index(msg, business) ||
					!strings.Contains(msg, "Address validation does not validate text, arithmetic, causality") {
					t.Errorf("%s: row-backed navigation did not precede the independent clue under the existing budget", stage)
				}
			}
		})
	}
	after, _ := json.Marshal(ctx.Mutable.AcceptedInvestigationNativeFactHandoff())
	if string(after) != string(before) || !strings.Contains(string(after), unsupported) {
		t.Fatal("projection mutated the original advisory")
	}
	// The real regression had no independently scoped units at all. Publish
	// the source locator index, not another interpretation section or an
	// impression that the whole investigation was lost to a token limit.
	for _, unit := range units {
		unit := unit
		unit.NativeRefs, unit.Boundaries, unit.SupportRefs = nil, nil, []string{selected.ObservationID}
		original := types.InvestigationNativeFactHandoff{InterpretationRole: types.InvestigationIndependentAnalysis, InterpretationUnits: []types.InvestigationInterpretationUnit{unit}}
		index := previewInvestigationFactNarrative(&original, 1800, func(s string) string { return s }, false, nil, boundedInvestigationFactSources{selected.ObservationID: true})
		if !index.indexOnly || index.publishedBytes != 0 || strings.Contains(index.text, unit.Text) || !strings.Contains(index.text, "original unit indices [0]") {
			t.Fatal("a solely whole-view opinion leaked or lost its recoverable index")
		}
	}
}

func TestBoundedFactWholeViewLocatorHasNoSemanticAuthority(t *testing.T) {
	s := boundedInvestigationFactSources{"same-query": true, "second-view": true}
	for _, tc := range []struct {
		name      string
		unit      types.InvestigationInterpretationUnit
		deferText bool
	}{
		{"only_selected_locators", types.InvestigationInterpretationUnit{SupportRefs: []string{"same-query", "second-view"}}, true},
		{"external_source_only", types.InvestigationInterpretationUnit{SupportRefs: []string{"independent-source:17"}}, false},
		{"external_and_selected", types.InvestigationInterpretationUnit{SupportRefs: []string{"same-query", "independent-source:17"}}, false},
		{"no_claimed_locator", types.InvestigationInterpretationUnit{}, false},
		{"scoped_hypothesis", types.InvestigationInterpretationUnit{SupportRefs: []string{"same-query"}, Boundaries: []string{"Source coverage is partial."}}, false},
		{"not_an_id_prefix_match", types.InvestigationInterpretationUnit{SupportRefs: []string{"same-query-extra"}}, false},
	} {
		// Changing the words changes neither the source role nor its lack of authority.
		for _, content := range []string{"A supported calculation", "设备饱和", "no queue pressure"} {
			unit := tc.unit
			unit.Text = content
			if s.wholeViewOnly(unit) != tc.deferText {
				t.Errorf("%s: locator or text misclassified", tc.name)
			}
		}
	}
}
