package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC411CommandChannelPresence(t *testing.T) {
	const stdout = `"stdout_contract_ref":{"report_as":"out"}`
	const exit = `"exit_code_contract_ref":{"report_as":"rc"}`
	const emptyComparison = `[{"id":"silent","kind":"stdout","operator":"equals","expected":""}]`
	for _, tc := range []struct{ name, channels, contracts, rejectField, wantChannel string }{
		{"empty_stdout", `"stdout_contract_ref":"",` + exit, "[]", "stdout_contract_ref", ""},
		{"empty_exit", stdout + `,"exit_code_contract_ref":""`, "[]", "exit_code_contract_ref", ""},
		{"empty_with_comparison", `"stdout_contract_ref":"silent","exit_code_contract_ref":""`, emptyComparison, "exit_code_contract_ref", ""},
		{"omit_stdout", exit, "[]", "", types.WriteCommandExitCode},
		{"omit_exit", stdout, "[]", "", types.WriteCommandStdout},
		{"empty_operand", `"stdout_contract_ref":"silent"`, emptyComparison, "", types.WriteCommandStdout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := newTestBusForWriteAnalysis()
			e := &EmitWriteAnalysis{}
			raw := json.RawMessage(`{"task":{"kind":"bugfix","scope":"micro","summary":"Observe the command"},"risk":{"overall":"low","affects_public_api":false,"changes_persistence":false,"changes_build_system":false},"behavior_contracts":` + tc.contracts + `,"command_invocations":[{"argv":["tool",""],"working_dir":".",` + tc.channels + `}]}`)
			schemaErr := toolparam.Validate(raw, e.Parameters())
			r, err := e.Execute(bus, raw)
			if err != nil {
				t.Fatal(err)
			}
			ir := bus.Mutable.WriteAnalysisIR()
			if tc.rejectField != "" {
				if schemaErr == nil || !strings.Contains(schemaErr.Error(), tc.rejectField) {
					t.Errorf("expected schema rejection at %s, got %v", tc.rejectField, schemaErr)
				}
				if r.Success || ir != nil || !strings.Contains(r.Summary, tc.rejectField) {
					t.Errorf("invalid channel must reject the entire proposal: success=%v installed=%v: %s", r.Success, ir != nil, r.Summary)
				}
				return
			}
			if schemaErr != nil || !r.Success || ir == nil || len(ir.Request.BehaviorContracts) != 1 {
				t.Fatalf("valid single channel rejected: schema=%v emit=%s", schemaErr, r.Summary)
			}
			c := ir.Request.BehaviorContracts[0]
			if c.CommandObservation == nil || c.CommandObservation.Channel != tc.wantChannel || c.Expected != "" ||
				(tc.contracts == emptyComparison && c.Operator != types.WriteBehaviorOpEquals) {
				t.Fatalf("changed observation or operand: %+v", c)
			}
		})
	}
}
