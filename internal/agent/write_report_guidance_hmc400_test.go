package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC400IndependentReportTeaching(t *testing.T) {
	var schema struct {
		Properties map[string]struct{ Description string }
	}
	if err := json.Unmarshal((&tool.EmitWriteAnalysis{}).Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	registry := skill.NewRegistry()
	skill.RegisterDefaults(registry)
	sk, err := registry.Get("write-analysis-skill")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"initial": strings.Join(sk.Workflow, "\n"),
		"retry":   skill.GateTeachingWriteExactContractGrounding.Text,
		"schema":  schema.Properties["command_invocations"].Description,
	} {
		for _, part := range []string{`required=true, polarity=expected, operator=satisfies, expected=""`, "Do not predict stdout or assume a successful exit", "preserve stdout whitespace including any final newline"} {
			if strings.Count(body, part) != 1 {
				t.Errorf("%s must distinguish reporting from comparison once: %s", name, part)
			}
		}
		if strings.Contains(body, ". Omit behavior_contracts[] when expected_outcomes[]") || strings.Contains(body, ". operator=satisfies is soft behavior guidance") {
			t.Errorf("%s still demotes requested reports in generic guidance", name)
		}
	}
}

func TestHMC400PlannerIndependentProofOwners(t *testing.T) {
	mu := types.NewMutableState("review process results")
	contracts := []types.WriteBehaviorContract{
		{ID: "return", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpEquals, Expected: "ok", Required: true, Source: "write_analyzer"},
		{ID: "out", Kind: types.WriteBehaviorStdout, Operator: types.WriteBehaviorOpEquals, Expected: " ok\n", Required: true, Source: "write_analyzer", CommandObservation: &types.WriteCommandObservation{WorkingDir: ".", Argv: []string{"run"}, Channel: types.WriteCommandStdout}},
		{ID: "exit", Kind: types.WriteBehaviorCommandResult, Operator: types.WriteBehaviorOpSatisfies, Required: true, Source: "write_analyzer", CommandObservation: &types.WriteCommandObservation{WorkingDir: ".", Argv: []string{"run"}, Channel: types.WriteCommandExitCode}},
		{ID: "draft", Kind: types.WriteBehaviorStdout, Operator: types.WriteBehaviorOpSatisfies, Source: types.WriteBehaviorContractSourcePlanningOnlyUngrounded, CommandObservation: &types.WriteCommandObservation{WorkingDir: ".", Argv: []string{"other"}, Channel: types.WriteCommandStdout}},
	}
	for _, selected := range [][]types.WriteBehaviorContract{contracts, contracts[1:]} {
		mu.SetWriteAnalysisIR(&types.WriteAnalysisIR{Request: types.WriteRequestModel{Task: types.WriteTask{Kind: types.WriteTaskBugfix, Scope: types.ScopeMicro}, BehaviorContracts: selected}})
		got := (&plannerEvaluator{}).buildTaskFramingSection(&types.AgentContext{Mutable: mu})
		for _, want := range []string{`expected=" ok\n"`, "independent receipt only (not test or probe contract_refs): exit, out\n", "planning-only context ids (these refs alone close no required proof): draft\n"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %s in %s", want, got)
			}
		}
		if mixed := len(selected) == len(contracts); strings.Contains(got, "required contract_refs for a verified close:") != mixed || (mixed && !strings.Contains(got, "required contract_refs for a verified close: return\n")) {
			t.Errorf("ordinary mapping has wrong owners: %s", got)
		}
	}
}
