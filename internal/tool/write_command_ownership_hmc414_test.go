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

func TestHMC414CommandOwnershipPublic(t *testing.T) {
	const command = "count --view"
	const objective = "Run the original tests and independently report `" + command + "`."
	const out = "command_invocations[0].stdout_contract_ref"
	const rc = "command_invocations[0].exit_code_contract_ref"
	const report = `{"report_as":"private-out"}`
	const status = `{"report_as":"private-status"}`
	const caller = `{"id":"caller","kind":"observable","operator":"equals","expected":"private-value"}`
	const output = `{"id":"private-out","kind":"stdout","operator":"satisfies","expected":""}`
	const exit = `{"id":"private-status","kind":"command_result","operator":"equals","expected":"0"}`
	const invocation = `{"argv":["count","--view"],"working_dir":"pkg","stdout_contract_ref":` + report + `,"exit_code_contract_ref":` + status + `}`
	const citation = `,{"kind":"command_request_literal","target":"out","note":"count --view"}`
	emit := func(t *testing.T, request, specs, contracts, extra string) (*types.WriteAnalysisIR, types.ToolResult) {
		t.Helper()
		ctx := protectedReadBus(t, originTestFile)
		ctx.Mutable.SetObjective(request)
		ctx.Mutable.AppendDispatchToolResult(protectedReadResult(t, ctx, originTestFile))
		raw := json.RawMessage(`{"task":{"kind":"bugfix","scope":"micro","summary":"Observe the command"},"risk":{"overall":"low","affects_public_api":false,"changes_persistence":false,"changes_build_system":false},"constraints":[{"kind":"run_existing_test","target":"` + originTestFile + `"}` + extra + `],"behavior_contracts":[` + contracts + `],"command_invocations":[` + specs + `]}`)
		e := &EmitWriteAnalysis{}
		if err := toolparam.Validate(raw, e.Parameters()); err != nil {
			t.Fatal(err)
		}
		result, err := e.Execute(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		return ctx.Mutable.WriteAnalysisIR(), result
	}
	for _, tc := range []struct {
		name, specs, contracts, extra string
		fields                        []string
	}{
		{"both_channels_and_wrong_citation", invocation, caller + "," + output + "," + exit, citation, []string{out + ".report_as", "behavior_contracts[1].id", rc + ".report_as", "behavior_contracts[2].id", "constraints[1].target"}},
		{"same_inline_id", strings.Replace(invocation, status, report, 1), caller, "", []string{out + ".report_as", rc + ".report_as"}},
		{"implicit_id", strings.Replace(invocation, "private-out", "contract-1", 1), strings.Replace(caller, "caller", "", 1), "", []string{out + ".report_as", "behavior_contracts[0].id"}},
		{"inline_and_ref", invocation + `,{"argv":["other"],"working_dir":".","stdout_contract_ref":"private-out"}`, caller, "", []string{out + ".report_as", "command_invocations[1].stdout_contract_ref"}},
		{"ref_before_inline", `{"argv":["other"],"working_dir":".","stdout_contract_ref":"private-out"},` + invocation, output, "", []string{out, "command_invocations[1].stdout_contract_ref.report_as", "behavior_contracts[0].id"}},
		{"two_refs", strings.ReplaceAll(strings.Replace(invocation, report, `"private-status"`, 1), status, `"private-status"`), exit, "", []string{out, rc}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ir, r := emit(t, objective, tc.specs, tc.contracts, tc.extra)
			if ir != nil || r.Success || r.Repair == nil || r.Repair.Code != "write_command_channel_conflict" {
				t.Fatalf("expected a channel conflict, no stored IR; got %s", r.Summary)
			}
			if !slices.Equal(r.UnresolvedCommandMentions, []string{command}) {
				t.Errorf("missing isolated command mention: %q", r.UnresolvedCommandMentions)
			}
			if len(r.Repair.Fields) != len(tc.fields) {
				t.Fatal(r.Repair.Fields)
			}
			for _, field := range tc.fields {
				if !slices.Contains(r.Repair.Fields, field) || !strings.Contains(r.Summary, field) {
					t.Errorf("lost original input path %s: %v %s", field, r.Repair.Fields, r.Summary)
				}
			}
			wire, err := json.Marshal(r)
			if err != nil || strings.Contains(string(wire), "private-") || strings.Contains(string(wire), command) || strings.Contains(string(wire), "--view") {
				t.Fatal("rejected proposal or fallback mention escaped into the repair")
			}
			if tc.extra != "" {
				for _, want := range []string{"string ID", "report_as", "operator", "expected", "caller", "command_request_literal"} {
					if !strings.Contains(r.Repair.Hint, want) {
						t.Errorf("missing repair guidance for %s: %s", want, r.Repair.Hint)
					}
				}
			}
		})
	}
	t.Run("no_debt_for_bad_or_unanchored_vectors", func(t *testing.T) {
		for _, pair := range [][2]string{{objective, strings.Replace(invocation, `"pkg"`, `"../pkg"`, 1)}, {objective, invocation + "," + invocation}, {objective + objective, invocation}, {"other", invocation}} {
			ir, r := emit(t, pair[0], pair[1], caller+","+output+","+exit, "")
			if ir != nil || r.Success || len(r.UnresolvedCommandMentions) != 0 {
				t.Fatal("invalid vector acquired debt or authority")
			}
		}
	})
	t.Run("repaired_mixed_channel_retry", func(t *testing.T) {
		ir, r := emit(t, objective, strings.Replace(invocation, status, `"private-status"`, 1), caller+","+exit, strings.Replace(citation, `"out"`, `"private-out"`, 1))
		if !r.Success || ir == nil || len(ir.Request.BehaviorContracts) != 3 {
			t.Fatal(r.Summary)
		}
		got := ir.Request.BehaviorContracts
		if got[0].CommandObservation != nil || got[1].Expected != "0" || got[1].Operator != types.WriteBehaviorOpEquals || got[1].CommandObservation == nil || got[1].CommandObservation.Channel != types.WriteCommandExitCode ||
			got[2].Operator != types.WriteBehaviorOpSatisfies || got[2].Expected != "" || got[2].CommandObservation == nil || got[2].CommandObservation.Channel != types.WriteCommandStdout {
			t.Fatalf("caller and independent checks mixed: %+v", got)
		}
		rows, specs, err := WriteAnalysisRetryFields(got, ir.Request.Constraints...)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		again, r := emit(t, objective, string(specs[1:len(specs)-1]), string(b[1:len(b)-1]), strings.Replace(citation, `"out"`, `"private-out"`, 1))
		if !r.Success || again == nil || !reflect.DeepEqual(got, again.Request.BehaviorContracts) {
			t.Fatalf("lost assertion during retry: %s", r.Summary)
		}
	})
}
