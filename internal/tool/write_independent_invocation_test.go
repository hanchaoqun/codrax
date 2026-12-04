package tool

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestEmitWriteAnalysisIndependentInvocationPublicWire(t *testing.T) {
	bus := newTestBusForWriteAnalysis()
	result, err := (&EmitWriteAnalysis{}).Execute(bus, json.RawMessage(`{
		"task":{"kind":"bugfix","scope":"micro","summary":"Independent command, separately observed channels"},
		"risk":{"overall":"low"},
		"behavior_contracts":[
			{"id":"cli-out","kind":"stdout","operator":"equals","expected":"8\n"},
			{"id":"cli-exit","kind":"command_result","subject":"process exit"}
		],
		"command_invocations":[{"working_dir":"packages/widget","argv":["python3","-c","from widget import increment; print(increment(7))"],"stdout_contract_ref":"cli-out","exit_code_contract_ref":"cli-exit"}]
	}`))
	if err != nil || !result.Success {
		t.Fatalf("public emit_write_analysis failed: %s (%v)", result.Summary, err)
	}
	ir := bus.Mutable.WriteAnalysisIR()
	b, err := json.Marshal(ir.Request.BehaviorContracts)
	if err != nil {
		t.Fatal(err)
	}
	var records []struct {
		Expected           string
		CommandObservation *struct {
			WorkingDir string   `json:"working_dir"`
			Argv       []string `json:"argv"`
			Channel    string   `json:"channel"`
		} `json:"command_observation"`
	}
	if err := json.Unmarshal(b, &records); err != nil || len(records) != 2 || records[0].Expected != "8\n" {
		t.Fatalf("independent observations changed: %s (%v)", b, err)
	}
	for i, channel := range []string{"stdout", "exit_code"} {
		o := records[i].CommandObservation
		if o == nil || o.Channel != channel || o.WorkingDir != "packages/widget" || len(o.Argv) != 3 || o.Argv[2] != "from widget import increment; print(increment(7))" {
			t.Fatalf("typed command ownership missing from accepted contract: %s", b)
		}
	}
	plan := &types.ChangePlan{ID: "candidate"}
	if msg, _ := attachWriteBehaviorContracts(bus, plan, nil); msg != "" {
		t.Fatal(msg)
	}
	if !reflect.DeepEqual(plan.BehaviorContracts, ir.Request.BehaviorContracts) {
		t.Fatal("contract attachment lost request identity")
	}
	refs := verifyFailureRequiredBehaviorContractIDs(bus)
	if len(refs) != 0 || len(probeCoverageContractRefs(plan.BehaviorContracts)) != 0 {
		t.Fatal("separate invocation was routed to generic verification probe")
	}
	if !types.IsHardRequiredWriteBehaviorContract(plan.BehaviorContracts[1]) {
		t.Fatal("a requested exit observation without a predicted value must survive the failure rebase")
	}
	report := &types.ChangeReport{PlanID: plan.ID, Passed: true}
	found := false
	for _, r := range verificationConfidenceRecordsFromReport(plan, report) {
		if r.ReasonCode == "independent_command_execution_not_observed" && r.Status == "missing" && len(r.ContractRefs) == 2 {
			found = true
		}
	}
	if !found {
		t.Fatal("passing run without an independent receipt must disclose both missing channels")
	}
}

func TestIndependentInvocationAdmissionAndSchema(t *testing.T) {
	const contracts = `[{"id":"out","kind":"stdout","expected":"line"},{"id":"exit","kind":"command_result","subject":"child exit"}]`
	const spec = `{"argv":["runner",""],"working_dir":".","stdout_contract_ref":"out"}`
	cases := []struct {
		name, contracts, specs string
		ok                     bool
	}{
		{"root_and_empty_argument", contracts, "[" + spec + "]", true},
		{"legacy", contracts, "[]", true},
		{"duplicate_spec", contracts, "[" + spec + "," + spec + "]", false},
		{"same_ref_two_calls", contracts, "[" + spec + "," + strings.Replace(spec, "runner", "other", 1) + "]", false},
		{"changed_argv_same_cwd_distinct_contracts", contracts, "[" + spec + ",{\"argv\":[\"other\"],\"working_dir\":\".\",\"exit_code_contract_ref\":\"exit\"}]", true},
		{"wrong_channel", contracts, `[{"argv":["x"],"working_dir":".","exit_code_contract_ref":"out"}]`, false},
		{"ambiguous_contract", strings.Replace(contracts, `"exit"`, `"out"`, 1), "[" + spec + "]", false},
		{"missing_contract", contracts, `[{"argv":["x"],"working_dir":".","stdout_contract_ref":"unseen"}]`, false},
		{"traversal_dir", contracts, "[" + strings.Replace(spec, `"."`, `"a/../b"`, 1) + "]", false},
		{"nul_arg", contracts, "[" + strings.Replace(spec, `"runner"`, `"r\u0000"`, 1) + "]", false},
		{"argv_string", contracts, `[{"argv":"echo ok","working_dir":".","stdout_contract_ref":"out"}]`, false},
		{"null_argument", contracts, `[{"argv":["x",null],"working_dir":".","stdout_contract_ref":"out"}]`, false},
		{"array_null", contracts, `null`, false},
		{"cwd_case_alias", contracts, `[{"argv":["x"],"Working_Dir":".","stdout_contract_ref":"out"}]`, false},
		{"missing_program", contracts, `[{"argv":[],"working_dir":".","stdout_contract_ref":"out"}]`, false},
		{"no_channel", contracts, `[{"argv":["x"],"working_dir":"."}]`, false},
		{"caller_owned_receipt", contracts, `[{"argv":["x"],"working_dir":".","stdout_contract_ref":"out","exit_code":0}]`, false},
		{"forged_persisted_form", strings.Replace(contracts, `"expected":"line"`, `"expected":"line","command_observation":{"channel":"stdout","working_dir":".","argv":["x"]}`, 1), "[]", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bus := newTestBusForWriteAnalysis()
			p := json.RawMessage(fmt.Sprintf(`{"task":{"kind":"bugfix","scope":"micro","summary":"test"},"risk":{"overall":"low"},"behavior_contracts":%s,"command_invocations":%s}`, tc.contracts, tc.specs))
			r, err := (&EmitWriteAnalysis{}).Execute(bus, p)
			if (tc.ok && err != nil) || r.Success != tc.ok || (bus.Mutable.WriteAnalysisIR() != nil) != tc.ok {
				t.Fatalf("success=%v err=%v: %s", r.Success, err, r.Summary)
			}
		})
	}
	var schema struct {
		Properties map[string]struct {
			Items struct {
				Properties map[string]any
				Required   []string
			}
		}
	}
	if err := json.Unmarshal((&EmitWriteAnalysis{}).Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	s := schema.Properties["command_invocations"].Items
	if len(s.Properties) != 4 || !reflect.DeepEqual(s.Required, []string{"argv", "working_dir"}) {
		t.Fatalf("invalid spec schema: %+v", s)
	}
	if _, ok := schema.Properties["behavior_contracts"].Items.Properties["command_observation"]; ok {
		t.Fatal("persisted binding leaked into analysis input")
	}
}
