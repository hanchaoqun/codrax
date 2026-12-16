package tool

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC410CommandChannelReports(t *testing.T) {
	const objective = "Run the existing tests and report `count --view`."
	const reports = `{"argv":["count","--view"],"working_dir":".","stdout_contract_ref":{"report_as":"printed"},"exit_code_contract_ref":{"report_as":"status"}}`
	emit := func(t *testing.T, spec, contracts string) (*types.WriteAnalysisIR, types.ToolResult) {
		t.Helper()
		bus := protectedReadBus(t, originTestFile)
		bus.Mutable.SetObjective(objective)
		bus.Mutable.AppendDispatchToolResult(protectedReadResult(t, bus, originTestFile))
		raw := json.RawMessage(`{"task":{"kind":"bugfix","scope":"micro","summary":"Preserve existing tests"},"risk":{"affects_public_api":false,"changes_persistence":false,"changes_build_system":false,"overall":"low"},"constraints":[{"kind":"run_existing_test","target":"` + originTestFile + `"}],"behavior_contracts":` + contracts + `,"command_invocations":[` + spec + `]}`)
		e := &EmitWriteAnalysis{}
		r, err := e.Execute(bus, raw)
		if err != nil {
			t.Fatal(err)
		}
		if r.Success {
			if err := toolparam.Validate(raw, e.Parameters()); err != nil {
				t.Fatal(err)
			}
		}
		return bus.Mutable.WriteAnalysisIR(), r
	}
	const exact = `[{"id":"printed","kind":"stdout","operator":"equals","expected":" 8\n"}]`
	mixed := strings.Replace(reports, `{"report_as":"printed"}`, `"printed"`, 1)
	for _, tc := range []struct{ name, spec, contracts string }{
		{"only", reports, "[]"}, {"comparison_and_report", mixed, exact},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ir, r := emit(t, tc.spec, tc.contracts)
			if !r.Success || ir == nil {
				t.Fatal(r.Summary)
			}
			got := ir.Request.BehaviorContracts
			if len(got) != 2 {
				t.Fatal(got)
			}
			for i, c := range got {
				if c.ID != []string{"printed", "status"}[i] || c.CommandObservation == nil || c.CommandObservation.Channel != []string{"stdout", "exit_code"}[i] || c.CommandObservation.LiteralSupport == "" || !types.IsHardRequiredWriteBehaviorContract(c) || c.Source != "write_analyzer" {
					t.Fatal(c)
				}
				if i == 0 && tc.spec == mixed {
					if c.Expected != " 8\n" || c.Operator != types.WriteBehaviorOpEquals {
						t.Fatal(c)
					}
				} else if c.Expected != "" || c.Operator != types.WriteBehaviorOpSatisfies || c.Comparator != nil || c.Polarity != types.WriteBehaviorPolarityExpected {
					t.Fatal(c)
				}
			}
			retry, inv, err := WriteAnalysisRetryFields(got, ir.Request.Constraints...)
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(retry)
			if err != nil {
				t.Fatal(err)
			}
			again, r := emit(t, strings.TrimSuffix(strings.TrimPrefix(string(inv), "["), "]"), string(b))
			if !r.Success || again == nil || !reflect.DeepEqual(got, again.Request.BehaviorContracts) {
				t.Fatalf("changed on retry: %s %+v", r.Summary, again)
			}
		})
	}
	for _, tc := range []struct{ name, spec, contracts string }{
		{"collision", reports, exact},
		{"same_id", strings.Replace(reports, "status", "printed", 1), "[]"},
		{"empty", strings.Replace(reports, "printed", " ", 1), "[]"},
		{"operand", strings.Replace(reports, `"printed"`, `"printed","expected":"8"`, 1), "[]"},
		{"unresolved_reference", mixed, "[]"},
		{"null", strings.Replace(reports, `{"report_as":"printed"}`, "null", 1), "[]"},
		{"bad_origin", strings.Replace(reports, "count", "other", 1), "[]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ir, r := emit(t, tc.spec, tc.contracts)
			if r.Success || ir != nil {
				t.Fatal("invalid report accepted")
			}
			if tc.name == "bad_origin" && (r.Repair == nil || !slices.Contains(r.Repair.Fields, "command_invocations[0].stdout_contract_ref") || strings.Contains(r.Summary, "behavior_contracts[")) {
				t.Fatalf("repair points to absent input: %+v", r.Repair)
			}
		})
	}
}
