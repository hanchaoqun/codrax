package orchestrator

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A reviewed command may have a malformed report operand. Preserve the
// request to execute, not a fabricated success or a rewritten comparison.
func TestHMC409CommandReportOperands(t *testing.T) {
	const command = "python3 -c 'from value import increment; print(increment(7))'"
	const request = "Keep existing tests and separately report stdout and status of `" + command + "`."
	argv := []string{"python3", "-c", "from value import increment; print(increment(7))"}
	for _, tc := range []struct {
		name, dir, out, status string
	}{
		{"descriptions", ".", "标准输出（实际输出由执行回执给出）", "进程退出状态（不预先断言）"},
		{"matching_is_not_an_assertion", ".", "8\n", "0"},
		{"whitespace_is_not_empty", ".", "\n", " \t "},
		{"report_and_description", ".", "", "status from the process"},
		{"wrong_directory", "other", "actual stdout", "actual status"},
		{"no_review", "", "actual stdout", "actual status"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newControllerRegistrationFixtureForDelivery(t, "source-slice")
			bus, plan := f.o.busCtx, f.source
			bus.WorktreePath, bus.PlanPath = bus.RepoRoot, f.sourceRef
			bus.PipelineStage = types.StageWriteAnalyze
			bus.Mutable.SetObjective(request)
			if tc.dir != "" {
				wire, err := json.Marshal(append([]string{tc.dir}, argv...))
				if err != nil {
					t.Fatal(err)
				}
				review, err := tool.ParseReviewedCommand(string(wire))
				if err != nil {
					t.Fatal(err)
				}
				bus.Ctx = review.Bind(context.Background())
			}
			controllerRegistrationTool(t, bus, (&tool.ReadFile{}).Execute, map[string]string{"path": "test_value.py"})
			controllerRegistrationTool(t, bus, (&tool.EmitWriteAnalysis{}).Execute, map[string]any{
				"task":        map[string]string{"summary": "correct the implementation"},
				"risk":        map[string]string{"overall": "low"},
				"constraints": []types.WriteConstraint{{Kind: types.WriteConstraintRunExistingTest, Target: "test_value.py"}},
				"behavior_contracts": []map[string]any{
					{"id": "out", "kind": "stdout", "subject": "stdout", "required": true, "operator": "satisfies", "expected": tc.out},
					{"id": "status", "kind": "command_result", "subject": "exit code", "required": true, "operator": "satisfies", "expected": tc.status},
				},
				"command_invocations": []map[string]any{{"working_dir": ".", "argv": argv, "stdout_contract_ref": "out", "exit_code_contract_ref": "status"}},
			})
			original := bus.Mutable.WriteAnalysisIR()
			ir, _ := repairWriteAnalysisIRQualityInRun(bus, original)
			cs := ir.Request.BehaviorContracts
			if len(cs) != 2 || cs[0].Expected != tc.out || cs[1].Expected != tc.status {
				t.Fatal("changed the original operands")
			}
			authorized := tc.dir == "."
			for i, c := range cs {
				if types.IsHardRequiredWriteBehaviorContract(c) != authorized ||
					c.Operator != types.WriteBehaviorOpSatisfies || !reflect.DeepEqual(c.CommandObservation, original.Request.BehaviorContracts[i].CommandObservation) {
					t.Errorf("wrong command ownership or operand for %s: required=%t source=%s", c.ID, c.Required, c.Source)
				}
			}
			bus.Mutable.SetWriteAnalysisIR(ir)
			plan.BehaviorContracts, plan.WriteAnalysisIR = cs, ir
			bus.Mutable.SetChangePlan(plan)
			if err := types.WritePlanToFile(plan, f.sourceRef); err != nil {
				t.Fatal(err)
			}
			bus.PipelineStage = types.StageVerify
			controllerRegistrationTool(t, bus, (&tool.RunTests{}).Execute, map[string]any{})
			report := bus.Mutable.ChangeReport()
			if report == nil || (report.IndependentExecution != nil) != authorized {
				t.Fatal("independent execution missing or borrowed")
			}
			if !authorized {
				return
			}
			r := report.IndependentExecution
			if r.AppliedCommitSHA != f.head || r.ExitCode != 0 || string(r.Stdout) != "8\n" {
				t.Fatal("wrong applied command receipt")
			}
			reasons := map[string]string{}
			for _, rec := range types.EffectiveVerificationConfidence(plan, report) {
				if rec.Category == "independent_command_observations" && len(rec.ContractRefs) == 1 {
					reasons[rec.ContractRefs[0]] = rec.ReasonCode
				}
			}
			for _, c := range cs {
				want := "independent_command_assertion_unverified"
				if c.Expected == "" {
					want = "independent_command_observed"
				}
				if reasons[c.ID] != want || types.BehaviorContractRefHasVerificationWitness(plan, report, c.ID) != (c.Expected == "") {
					t.Errorf("confused process result with assertion for %s: %v", c.ID, reasons)
				}
			}
		})
	}
}

func TestHMC409CommandReportNormalization(t *testing.T) {
	contracts := []types.WriteBehaviorContract{
		{ID: "report", Kind: types.WriteBehaviorCommandResult, Operator: types.WriteBehaviorOpSatisfies, Expected: "  status\n", CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandExitCode}},
		{ID: "comparison", Kind: types.WriteBehaviorCommandResult, Operator: types.WriteBehaviorOpEquals, Expected: "  7\n", CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandExitCode}},
		{ID: "ordinary", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpSatisfies, Expected: "  description\n"},
	}
	first := types.NormalizeWriteBehaviorContracts(contracts, nil)
	for _, cs := range [][]types.WriteBehaviorContract{first, types.RebaseExpectedOutcomeFallbackWriteBehaviorContracts(first, nil)} {
		if len(cs) != 3 || cs[0].Expected != "  status\n" || cs[1].Expected != "7" || cs[2].Expected != "description" {
			t.Fatal("only the command report operand needs to bypass exit-code trimming")
		}
	}
}
