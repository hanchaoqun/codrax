package tool

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC403PythonFileModule(t *testing.T) {
	runner, ok := resolvePythonDryBuildRunner()
	if !ok {
		t.Skip("no usable Python on PATH")
	}
	const source = `import os
import unittest

WIDGET_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

class LocationTests(unittest.TestCase):
    def test_location(self):
        self.assertEqual(os.path.basename(__file__), "test_location.py")
        self.assertTrue(os.path.isabs(WIDGET_DIR))
`
	for _, name := range []string{"file", "typo"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			src := source
			if name == "typo" {
				src = strings.Replace(src, "basename(__file__)", "basename(__fiel__)", 1)
			}
			if err := os.WriteFile(filepath.Join(root, "test_location.py"), []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
			if name == "file" {
				cmd := exec.Command(runner.ExePath, append(runner.FixedArgs, "-m", "unittest", "test_location.py")...)
				cmd.Dir = root
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("native unittest failed: %v: %s", err, out)
				}
			}
			mu := types.NewMutableState("verify module location")
			mu.SetChangePlan(&types.ChangePlan{ID: "location", Status: types.PlanStatusPending, TargetPaths: []string{"test_location.py"}})
			ctx := &types.BusContext{Mutable: mu, Mode: types.ModeApply, PipelineStage: types.StageVerify, RepoRoot: root, MainRepoRoot: root}
			result, err := (&RunTests{}).Execute(ctx, runTestsJSONParams(t, map[string]any{"runner": "python", "framework": "unittest"}))
			r := mu.ChangeReport()
			if err != nil || r == nil || len(r.TestResults) != 1 {
				t.Fatalf("RunTests: %v, report=%+v", err, r)
			}
			row := r.TestResults[0]
			if name == "typo" {
				if result.Success || !r.BuildFailed || r.FailureReasonCode != "python_static_undefined_name" ||
					len(row.BuildErrors) != 1 || row.BuildErrors[0].Line != 8 || !strings.Contains(row.BuildErrors[0].Message, "'__fiel__'") {
					t.Fatalf("expected only the misspelled global: reason=%s row=%+v", r.FailureReasonCode, row)
				}
			} else if !result.Success || !r.Passed || !row.Passed || !strings.Contains(row.Suite, "LocationTests") {
				t.Fatalf("native unittest passed but RunTests did not deliver it: %+v", row)
			}
		})
	}
	t.Run("command", func(t *testing.T) {
		ctx, plan, _ := reviewedCommandFixture(t, "print(__file__)")
		r := existingTestDeliveryPublicRun(t, ctx)
		got := r.IndependentExecution
		if got == nil || got.ExitCode == 0 || len(got.Stdout) != 0 || !strings.Contains(string(got.Stderr), "NameError") ||
			!strings.Contains(string(got.Stderr), "__file__") || types.BehaviorContractRefHasVerificationWitness(plan, r, types.WriteCommandStdout) {
			t.Fatalf("python -c must not acquire a file binding or stdout witness: %+v", got)
		}
	})
}
