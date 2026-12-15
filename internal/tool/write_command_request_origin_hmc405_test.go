package tool

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC405MixedCommandOriginRepairPublic(t *testing.T) {
	const objective = "Run the existing tests. Separately report `count --view`."
	base := types.WriteConstraint{Kind: types.WriteConstraintRunExistingTest, Target: originTestFile}
	specs := []writeRequestedInvocation{
		{WorkingDir: ".", Argv: []string{"private-runner", "-m", "unittest"}, StdoutRef: "suite-text", ExitCodeRef: "suite-status"},
		{WorkingDir: ".", Argv: []string{"count", "--view"}, StdoutRef: "view", ExitCodeRef: "status"},
		{WorkingDir: "private-dir", Argv: []string{"other"}, ExitCodeRef: "other-status"},
	}
	contracts := []types.WriteBehaviorContract{
		{ID: "status", Kind: types.WriteBehaviorCommandResult, Expected: "0"},
		{ID: "suite-status", Kind: types.WriteBehaviorCommandResult, Expected: "private-status"},
		{ID: "view", Kind: types.WriteBehaviorStdout, Expected: "8\n", Operator: types.WriteBehaviorOpEquals},
		{ID: "other-status", Kind: types.WriteBehaviorCommandResult, Expected: "0"},
		{ID: "suite-text", Kind: types.WriteBehaviorStdout, Expected: "private-text"},
	}
	for _, tc := range []struct {
		name  string
		hints []types.WriteConstraint
	}{
		{"unanchored", []types.WriteConstraint{base}},
		{"bad_literal_and_unanchored", []types.WriteConstraint{base, {Kind: writeConstraintCommandLiteral, Target: "suite-status", Note: "count --view"}}},
		{"unbound_literal_and_unanchored", []types.WriteConstraint{base, {Kind: writeConstraintCommandLiteral, Target: "unknown", Note: "count --view"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ir, r := emitCommandOriginFixture(t, objective, "", tc.hints, contracts, specs)
			if r.Success || ir != nil || !slices.Equal(r.UnresolvedCommandMentions, []string{"count --view"}) {
				t.Fatalf("rejected emit must preserve only the independently grounded mention: %+v", r)
			}
			if r.Repair == nil || r.Repair.Code != "write_command_origin_required" {
				t.Fatalf("missing structured channel repair: %s", r.Summary)
			}
			if tc.name == "unbound_literal_and_unanchored" && !slices.Contains(r.Repair.Fields, "constraints[1].target") {
				t.Fatalf("missing orphan citation: %+v", r.Repair)
			}
			for field, target := range map[string]string{
				"command_invocations[0].stdout_contract_ref":    "behavior_contracts[4]",
				"command_invocations[0].exit_code_contract_ref": "behavior_contracts[1]",
				"command_invocations[2].exit_code_contract_ref": "behavior_contracts[3]",
			} {
				if !slices.Contains(r.Repair.Fields, field) || r.Repair.Metadata[field] != target || !strings.Contains(r.Summary, target) {
					t.Errorf("lost %s -> %s: %+v / %s", field, target, r.Repair, r.Summary)
				}
			}
			for _, want := range []string{"command_invocations[0]", "command_invocations[2]", "run_existing_test", "runner-only", "unresolved_command_request"} {
				if !strings.Contains(r.Summary, want) {
					t.Errorf("retry missing %s: %s", want, r.Summary)
				}
			}
			repair, err := json.Marshal(r.Repair)
			if err != nil {
				t.Fatal(err)
			}
			for _, unwanted := range []string{"private-", "suite-status", "other-status", "suite-text", "command_invocations[1]", "behavior_contracts[0]", "behavior_contracts[2]"} {
				if strings.Contains(string(repair)+r.Summary, unwanted) {
					t.Errorf("reported an unrelated owner or echoed proposal data: %s", unwanted)
				}
			}
		})
	}
}

func TestHMC405ExistingTestIndependentCommandRetryPublic(t *testing.T) {
	const objective = "Run the existing tests. Separately report `count --view`."
	constraints := []types.WriteConstraint{{Kind: types.WriteConstraintRunExistingTest, Target: originTestFile}}
	contracts := []types.WriteBehaviorContract{
		{ID: "ordinary", Kind: types.WriteBehaviorCommandResult, Subject: "caller result", Required: true, Expected: "ok", Operator: types.WriteBehaviorOpEquals},
		{ID: "view", Kind: types.WriteBehaviorStdout, Required: true, Expected: "8\n", Operator: types.WriteBehaviorOpEquals},
		{ID: "printed", Kind: types.WriteBehaviorStdout, Subject: "caller output", Required: true, Expected: "ok\n", Operator: types.WriteBehaviorOpEquals},
		{ID: "status", Kind: types.WriteBehaviorCommandResult, Subject: "view exit status", Required: true},
	}
	specs := []writeRequestedInvocation{{WorkingDir: ".", Argv: []string{"count", "--view"}, StdoutRef: "view", ExitCodeRef: "status"}}
	// Compare unowned contracts to the public no-command path: its existing
	// normalization is distinct from independent stdout's byte-exact contract.
	ordinary, r := emitCommandOriginFixture(t, objective, "", constraints, []types.WriteBehaviorContract{contracts[0], contracts[2]}, nil)
	if !r.Success || ordinary == nil || len(ordinary.Request.BehaviorContracts) != 2 {
		t.Fatal(r.Summary)
	}
	ir, r := emitCommandOriginFixture(t, objective, "", constraints, contracts, specs)
	if !r.Success || ir == nil || len(ir.Request.BehaviorContracts) != len(contracts) || !reflect.DeepEqual(ir.Request.Constraints, constraints) {
		t.Fatalf("lost existing test or ordinary contract: %s", r.Summary)
	}
	got := ir.Request.BehaviorContracts
	if !reflect.DeepEqual([]types.WriteBehaviorContract{got[0], got[2]}, ordinary.Request.BehaviorContracts) {
		t.Fatalf("changed ordinary contracts: %+v", got)
	}
	for i, want := range contracts {
		c := got[i]
		if c.ID != want.ID || !c.Required {
			t.Fatalf("changed assertion: %+v", c)
		}
		if c.ID == "ordinary" || c.ID == "printed" {
			if c.CommandObservation != nil {
				t.Fatalf("ordinary contract acquired process ownership: %+v", c)
			}
			continue
		}
		o := c.CommandObservation
		if o == nil || c.Expected != want.Expected || o.LiteralSupport != types.WriteCommandArgvMention || !slices.Equal(o.Argv, specs[0].Argv) {
			t.Fatalf("missing independent command: %+v", c)
		}
	}
	retry := slices.Clone(got)
	raw, err := UnbindWriteRequestedInvocationsForRetry(retry, constraints...)
	if err != nil {
		t.Fatal(err)
	}
	var invoked []writeRequestedInvocation
	if err := json.Unmarshal(raw, &invoked); err != nil || !reflect.DeepEqual(invoked, specs) {
		t.Fatalf("changed command channels: %+v, %v", invoked, err)
	}
	again, r := emitCommandOriginFixture(t, objective, "", constraints, retry, invoked)
	if !r.Success || !reflect.DeepEqual(again.Request.BehaviorContracts, got) {
		t.Fatalf("retry lost contract identity: %s", r.Summary)
	}
}
