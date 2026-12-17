package tool

import (
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// One file may be both the suite to run and a CLI with its own public output.
// The teaching is not a rule to reject or normalize away the second obligation.
func TestExistingFileExecutionAndIndependentCommandCanCoexist(t *testing.T) {
	const path = "checks/retained.py"
	ctx := protectedReadBus(t, path)
	ctx.Mutable.AppendDispatchToolResult(protectedReadResult(t, ctx, path))
	independent := types.WriteBehaviorContract{ID: "listing", Kind: types.WriteBehaviorCommandResult,
		Subject: "python checks/retained.py --describe stdout", Operator: types.WriteBehaviorOpEquals, Expected: "ready", Required: true}
	params := runTestsJSONParams(t, map[string]any{
		"task":               map[string]string{"kind": "bugfix", "scope": "micro", "summary": "Run the retained suite; its separate --describe invocation must print ready."},
		"risk":               map[string]string{"overall": "low"},
		"constraints":        []types.WriteConstraint{{Kind: types.WriteConstraintRunExistingTest, Target: path}},
		"behavior_contracts": []types.WriteBehaviorContract{independent},
	})
	if result, err := (&EmitWriteAnalysis{}).Execute(ctx, params); err != nil || !result.Success {
		t.Fatalf("legitimate independent command outcome rejected: %+v %v", result, err)
	}
	req := ctx.Mutable.WriteAnalysisIR().Request
	if len(req.Constraints) != 1 || req.Constraints[0].Target != path || req.Constraints[0].Kind != types.WriteConstraintRunExistingTest ||
		!slices.ContainsFunc(req.BehaviorContracts, func(c types.WriteBehaviorContract) bool {
			return c.ID == independent.ID && c.Kind == independent.Kind && c.Required && c.Subject == independent.Subject && c.Operator == independent.Operator && c.Expected == independent.Expected
		}) {
		t.Fatalf("file execution or same-file CLI result disappeared from the accepted analysis: %+v", req)
	}
}

// A successful file-selected invocation is not proof of another command's
// result. A separately mapped real method which ran that command can be.
func TestRegisteredFileRunDoesNotSignIndependentCommand(t *testing.T) {
	const path = "test_widget.py"
	const body = "import subprocess, sys, unittest\nfrom widget import increment\n\nclass Tests(unittest.TestCase):\n" +
		"    def test_value(self):\n        self.assertEqual(increment(2), 3)\n" +
		"    def test_listing(self):\n        result = subprocess.run([sys.executable, __file__, '--describe'], capture_output=True, text=True, check=True)\n        self.assertEqual(result.stdout, 'ready\\n')\n" +
		"if __name__ == '__main__' and sys.argv[1:] == ['--describe']:\n    print('ready')\n"
	for _, tc := range []struct {
		name   string
		mapCLI bool
	}{{"file_receipt_only", false}, {"own_assertion_receipt", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, source, delivery := nativeRegistrationPublicFixtureForTestPath(t, body, path, map[string]string{path: body})
			source.BehaviorContracts[0].EvidenceRef = path + ":5-6"
			const cli, historical = "cli-listing", "suite-outcome"
			source.BehaviorContracts = append(source.BehaviorContracts,
				types.WriteBehaviorContract{ID: cli, Kind: types.WriteBehaviorCommandResult, Operator: types.WriteBehaviorOpEquals, Subject: "python test_widget.py --describe stdout", Expected: "ready", Required: true, EvidenceRef: path + ":7-9"},
				// Old commandless emissions remain genuine pending obligations;
				// the file receipt or an import line cannot retrospectively sign one.
				types.WriteBehaviorContract{ID: historical, Kind: types.WriteBehaviorCommandResult, Operator: types.WriteBehaviorOpSatisfies, Subject: path, Expected: "existing suite passes", Required: true, EvidenceRef: path + ":1"})
			if err := ctx.Mutable.AuthorizeNativeTestRegistration(ctx.RepoRoot, delivery, source.BehaviorContracts, source.TargetPaths); err != nil {
				t.Fatal(err)
			}
			nativeRegistrationPublicRead(t, ctx, true, 100)
			payload := nativeRegistrationPublicPayload()
			if tc.mapCLI {
				obs := payload["project_test_observations"].([]types.ProjectTestObservation)
				payload["project_test_observations"] = append(obs, types.ProjectTestObservation{ID: "cli-assertion", TestPath: path, AssertionSuite: "test_widget.Tests", AssertionID: "test_listing", ContractRefs: []string{cli}})
			}
			if result := nativeRegistrationPublicEmit(t, ctx, "full", payload); !result.Success {
				t.Fatal(result.Summary)
			}
			plan := ctx.Mutable.ChangePlan()
			nativeRegistrationPublicAuthorizeExecution(t, ctx, delivery, source.BehaviorContracts)
			report := existingTestDeliveryPublicRun(t, ctx)
			exec := types.ExistingTestExecutionConfidence(plan, report)
			if !report.Passed || len(report.ExistingTestExecutions) != 1 || len(exec) != 1 || exec[0].Status != "satisfied" || len(exec[0].ContractRefs) != 0 {
				t.Fatalf("missing or overclaimed file-level execution receipt: %+v", exec)
			}
			if !types.BehaviorContractRefHasVerificationWitness(plan, report, "increment-result") ||
				types.BehaviorContractRefHasVerificationWitness(plan, report, cli) != tc.mapCLI ||
				types.BehaviorContractRefHasVerificationWitness(plan, report, historical) {
				t.Fatalf("wrong command or method attributed to a green suite (explicit CLI mapping %v): %+v", tc.mapCLI, report.VerificationConfidence)
			}
		})
	}
}
