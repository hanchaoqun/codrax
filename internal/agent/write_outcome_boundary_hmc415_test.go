package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC415OutcomeBoundaryTeaching(t *testing.T) {
	registry := skill.NewRegistry()
	skill.RegisterDefaults(registry)
	sk, err := registry.Get("write-analysis-skill")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]struct{ Description string }
	}
	if err := json.Unmarshal((&tool.EmitWriteAnalysis{}).Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"workflow": strings.Join(sk.Workflow, "\n"),
		"outcomes": schema.Properties["expected_outcomes"].Description,
	} {
		for _, rule := range []string{
			types.WriteAnalysisIndependentOutcomeTeaching,
			"Keep execution prerequisites",
			"independently required result",
			"must-not-change restrictions in constraints[]",
		} {
			if strings.Count(body, rule) != 1 {
				t.Errorf("%s: missing or repeated rule %q", name, rule)
			}
		}
	}
	for name, body := range map[string]string{
		"workflow": strings.Join(sk.Workflow, "\n"),
		"schema":   string((&tool.EmitWriteAnalysis{}).Parameters()),
	} {
		if strings.Count(body, "inside the asserting method") != 1 || !strings.Contains(body, "not a module import or shared setup") {
			t.Errorf("%s: native method applicability missing or duplicated", name)
		}
	}
}

func TestHMC415OutcomeBoundaryFraming(t *testing.T) {
	for _, tc := range []struct {
		name, authority string
		contract        types.WriteBehaviorContract
	}{
		{"caller", "soft_required=true proof=required", types.WriteBehaviorContract{Operator: types.WriteBehaviorOpSatisfies}},
		{"comparison", "hard_required=true", types.WriteBehaviorContract{Operator: types.WriteBehaviorOpEquals}},
		{"legacy observed", "", types.WriteBehaviorContract{Polarity: types.WriteBehaviorPolarityObserved}},
		{"fallback", "planning_only=true", types.WriteBehaviorContract{Source: types.WriteBehaviorContractSourceExpectedOutcomeFallback}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.contract
			c.ID, c.Kind, c.Required, c.Expected = "check", types.WriteBehaviorObservable, true, strings.Repeat("value", 60)
			ir := &types.WriteAnalysisIR{Request: types.WriteRequestModel{BehaviorContracts: []types.WriteBehaviorContract{c}}}
			ctx := &types.AgentContext{Mutable: types.NewMutableState("check behavior")}
			ctx.Mutable.SetWriteAnalysisIR(ir)
			view := types.WriteContextPackFromWriteAnalysisIR(ir).View(types.WriteConsumerPlanner, 10)
			if len(view.Items) != 1 || len([]rune(view.Items[0].Text)) != 243 {
				t.Fatalf("expected one bounded contract, got %+v", view.Items)
			}
			for name, body := range map[string]string{
				"planner":    (&plannerEvaluator{}).buildTaskFramingSection(ctx),
				"controller": renderWriteControllerTaskSection(ctx),
				"pack":       view.Items[0].Text,
			} {
				if !strings.Contains(body, "id=check") || !strings.Contains(body, tc.authority) {
					t.Errorf("%s lost authority %q: %s", name, tc.authority, body)
				}
				for _, field := range []string{"hard_required=true", "soft_required=true", "proof=required", "planning_only=true"} {
					if strings.Contains(body, field) != strings.Contains(tc.authority, field) {
						t.Errorf("%s disagrees on %s: %s", name, field, body)
					}
				}
			}
		})
	}
}
