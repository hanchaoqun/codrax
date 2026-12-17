package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC413OriginRepairUsesSiblingConstraints(t *testing.T) {
	tool := &EmitWriteAnalysis{}
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(tool.Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	description := schema.Properties["constraints"].Description
	command := map[string]any{"argv": []string{"count", "--view"}, "working_dir": ".",
		"stdout_contract_ref": map[string]string{"report_as": "out"}, "exit_code_contract_ref": "status"}
	runner := map[string]any{"argv": []string{"runner"}, "working_dir": ".", "stdout_contract_ref": map[string]string{"report_as": "suite"}}
	keep := types.WriteConstraint{Kind: types.WriteConstraintRunExistingTest, Target: originTestFile}
	cite := types.WriteConstraint{Kind: "command_request_literal", Target: "out", Note: "count --view"}
	emit := func(cmds []any, constraints ...types.WriteConstraint) (*types.WriteAnalysisIR, types.ToolResult, error) {
		t.Helper()
		bus := protectedReadBus(t, originTestFile)
		bus.Mutable.SetObjective("Run the existing tests. Report `count --view` stdout and require exit 0.")
		bus.Mutable.AppendDispatchToolResult(protectedReadResult(t, bus, originTestFile))
		raw, err := json.Marshal(map[string]any{
			"task":        map[string]string{"kind": "bugfix", "scope": "micro", "summary": "Preserve existing tests"},
			"risk":        map[string]any{"affects_public_api": false, "changes_persistence": false, "changes_build_system": false, "overall": "low"},
			"constraints": append([]types.WriteConstraint{keep}, constraints...), "command_invocations": cmds,
			"behavior_contracts": []any{map[string]string{"id": "status", "kind": "command_result", "operator": "equals", "expected": "0"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		r, err := tool.Execute(bus, raw)
		if err != nil {
			t.Fatal(err)
		}
		return bus.Mutable.WriteAnalysisIR(), r, toolparam.Validate(raw, tool.Parameters())
	}
	_, r, schemaErr := emit([]any{runner, command})
	if schemaErr != nil || r.Success || r.Repair == nil {
		t.Fatal(schemaErr, r.Summary)
	}
	for _, s := range []string{description, r.Repair.Hint} {
		if !strings.Contains(s, "top-level constraints[]") || !strings.Contains(s, `"kind":"command_request_literal"`) {
			t.Errorf("ambiguous command citation: %s", s)
		}
	}
	command["command_request_literal"] = cite
	if ir, r, e := emit([]any{command}); ir != nil || r.Success || e == nil {
		t.Fatal("nested citation accepted", r.Summary, e)
	}
	delete(command, "command_request_literal")
	if _, r, _ := emit([]any{command}, cite, cite); r.Success {
		t.Fatal("duplicate citation accepted")
	}
	ir, r, e := emit([]any{command}, cite)
	if e != nil || !r.Success || ir == nil {
		t.Fatal(r.Summary, e)
	}
	got := ir.Request.BehaviorContracts
	if len(got) != 2 || got[0].ID != "status" || got[0].Expected != "0" || got[0].Operator != types.WriteBehaviorOpEquals ||
		got[1].ID != "out" || got[1].Expected != "" || got[1].Operator != types.WriteBehaviorOpSatisfies ||
		got[0].CommandObservation == nil || got[0].CommandObservation.Channel != types.WriteCommandExitCode ||
		got[1].CommandObservation == nil || got[1].CommandObservation.Channel != types.WriteCommandStdout {
		t.Fatalf("lost report vs assertion: %+v", got)
	}
}
