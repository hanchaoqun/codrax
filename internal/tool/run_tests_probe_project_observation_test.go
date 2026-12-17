package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// The smoke check passes independently of the actual nested unittest verdict.
// Only the project invocation can establish the declared assertion's identity.
func TestRunTestsProbeThenProjectObservation(t *testing.T) {
	if !GitAvailable() {
		t.Skip("git unavailable")
	}
	if _, ok := resolvePythonDryBuildRunner(); !ok {
		t.Skip("Python unavailable")
	}
	for _, tc := range []struct {
		name, result, method, want string
	}{
		{"pass", "1", "test_increment", "satisfied"},
		{"failure", "2", "test_increment", "missing"},
		{"identity_gap", "1", "test_other", "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			const src, test = "packages/widget/widget.py", "packages/widget/tests/test_widget.py"
			writeSurfaceFile(t, root, ".gitignore", "__pycache__/\n*.pyc\n")
			writeSurfaceFile(t, root, "packages/widget/setup.py", "from setuptools import setup\nsetup(name='widget', version='0.0.0')\n")
			writeSurfaceFile(t, root, src, "def increment(x):\n    return x + "+tc.result+"\n")
			writeSurfaceFile(t, root, "packages/widget/tests/__init__.py", "")
			writeSurfaceFile(t, root, test, "import unittest\nfrom widget import increment\nclass IncrementTest(unittest.TestCase):\n    def test_increment(self):\n        self.assertEqual(increment(2), 3)\n")
			plan := &types.ChangePlan{
				ID: "probe-and-project", Status: types.PlanStatusApplied,
				WriteAnalysisIR: &types.WriteAnalysisIR{Request: types.WriteRequestModel{
					Constraints: []types.WriteConstraint{{Kind: types.WriteConstraintRunExistingTest, Target: test}},
				}},
				TargetPaths: []string{src}, Changes: []types.FileChange{{Path: src, Kind: "modify"}},
				BehaviorContracts: []types.WriteBehaviorContract{{ID: "increment", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpEquals, Expected: "add one", Required: true}},
				VerificationProbes: []types.VerificationProbe{{
					ID: "smoke", Language: "python", WorkingDir: "packages/widget",
					Code:              "from widget import increment\nassert increment(0) > 0\n",
					ChangedSymbolRefs: []string{"path:" + src},
				}},
				ProjectTestObservations: []types.ProjectTestObservation{{
					ID: "existing", TestPath: test, ContractRefs: []string{"increment"},
					AssertionSuite: "python/unittest@packages/widget::tests.test_widget.IncrementTest",
					AssertionID:    "python/unittest@packages/widget::" + tc.method,
				}},
			}
			ctx := newTestBusCtx()
			ctx.RepoRoot, ctx.MainRepoRoot, ctx.WorkDir = root, root, t.TempDir()
			ctx.Mode, ctx.PipelineStage = types.ModeApply, types.StageVerify
			b1575BindAppliedPythonLines(t, ctx, plan, src, []int{2})
			res, err := (&RunTests{}).Execute(ctx, runTestsJSONParams(t, map[string]any{}))
			if err != nil || ctx.Mutable.ChangeReport() == nil {
				t.Fatalf("run_tests: %v %+v", err, res)
			}
			wire, err := json.Marshal(ctx.Mutable.ChangeReport())
			if err != nil {
				t.Fatal(err)
			}
			var restored types.ChangeReport
			if err := json.Unmarshal(wire, &restored); err != nil {
				t.Fatal(err)
			}
			t.Logf("reloaded results=%+v confidence=%+v", restored.TestResults, restored.VerificationConfidence)
			pass := tc.result == "1"
			zero, native := false, false
			for _, cmd := range restored.ExecutedCommands {
				zero = zero || (cmd.WorkingDir == "." && cmd.Outcome == types.ExecutedCommandOutcomeZeroTests)
			}
			for _, row := range restored.TestResults {
				native = native || (row.ObservationScope == types.TestObservationScopeAssertion && row.Passed == pass && row.AssertionID == "python/unittest@packages/widget::test_increment")
			}
			if !zero || !native || restored.Passed != pass || res.Success != pass {
				t.Fatalf("mixed result: zero=%t native=%t passed=%t success=%t", zero, native, restored.Passed, res.Success)
			}
			assertMixedProjectObservation(t, plan, &restored, tc.want)
		})
	}
}

func assertMixedProjectObservation(t *testing.T, plan *types.ChangePlan, report *types.ChangeReport, want string) {
	t.Helper()
	passed := false
	for _, cmd := range report.ExecutedCommands {
		if cmd.Source == "pre_suite_verification_probe" && cmd.Outcome == types.ExecutedCommandOutcomeExecuted && cmd.ExitCode == 0 {
			passed = true
		}
	}
	if !passed {
		t.Fatal("missing passing pre-suite probe")
	}
	const category = "project_test_contract_refs"
	var statuses []string
	for _, rec := range report.VerificationConfidence {
		if rec.Category == category {
			statuses = append(statuses, rec.Status+":"+strings.Join(rec.ContractRefs, ","))
		}
	}
	if len(statuses) != 1 || statuses[0] != want+":increment" {
		t.Errorf("persisted project observations=%v, want only %s:increment", statuses, want)
	}
	var prompts, obligations int
	for _, item := range types.WriteContextPackFromChangeReport(report).Items {
		if item.Kind == "verification_confidence" && strings.Contains(item.Text, "category="+category) {
			prompts++
		}
	}
	for _, item := range types.BuildVerificationProofLedger(plan, report, nil).Obligations {
		if item.Category == category {
			obligations++
		}
	}
	if prompts != 1 || obligations != 1 {
		t.Errorf("one project contract generated %d prompts, %d obligations", prompts, obligations)
	}
}
