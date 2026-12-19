package tool

import (
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestPythonProbeDisplayStdoutPublicRunTests(t *testing.T) {
	for _, tc := range []struct {
		name, emit, display string
	}{
		{"complete with unrelated stderr", "print(value)\nprint('warning', file=sys.stderr)", "42\n"},
		{"substring assertion only", "print('trace:', value)", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, plan := b1575PythonExecutionContext(t, "import widget, sys\nvalue = widget.Client().sync_value()\n"+tc.emit+"\n", []int{7})
			plan.VerificationProbes[0].ExpectedStdout = []string{"42"}
			ctx.Mutable.SetChangePlan(plan)
			report := b1575PublicPythonReport(t, ctx)
			probe := plan.VerificationProbes[0]
			resolved := types.ResolveVerificationProbeTargetExecution(plan, probe, report)
			if len(resolved.Paths) != 1 || resolved.Paths[0] != "widget.py" {
				t.Fatalf("lost actual target execution after report round trip: %+v", resolved)
			}
			if refs := types.CoveredWriteBehaviorContractIDs(plan.BehaviorContracts, report.VerificationConfidence); len(refs) != 0 {
				t.Errorf("stdout signed an unobserved behavior contract: %v", refs)
			}
			if profile := types.BuildVerificationProofProfile(plan, report); profile.TargetBehaviorPaths != 0 {
				t.Errorf("stdout granted target behavior: %+v", profile)
			}
			for _, command := range report.ExecutedCommands {
				if command.Source != "pre_suite_verification_probe" || command.ProbeExecution == nil {
					continue
				}
				receipt := command.ProbeExecution
				if receipt.DisplayStdout != tc.display {
					t.Fatalf("isolated stdout = %q, want %q", receipt.DisplayStdout, tc.display)
				}
				receipt.DisplayStdout = "changed"
				if got := types.ResolveVerificationProbeTargetExecution(plan, probe, report); len(got.Paths) != 0 {
					t.Error("changed stdout remained bound to the original execution")
				}
				return
			}
			t.Fatal("missing current probe execution")
		})
	}
}

func TestPythonProbeDisplayStdoutPublicFailures(t *testing.T) {
	for _, tc := range []struct {
		name, emit, outcome string
	}{
		{"stderr only", "print(value, file=sys.stderr)", types.ExecutedCommandOutcomeExpectedStdoutMissing},
		{"failed after printing", "print(value)\nassert False", types.ExecutedCommandOutcomeExecuted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, plan := b1575PythonExecutionContext(t, "import widget, sys\nvalue = widget.Client().sync_value()\n"+tc.emit+"\n", []int{7})
			plan.VerificationProbes[0].ExpectedStdout = []string{"42"}
			ctx.Mutable.SetChangePlan(plan)
			if _, err := (&RunTests{}).Execute(ctx, runTestsJSONParams(t, map[string]any{"runner": "python", "framework": "unittest"})); err != nil {
				t.Fatal(err)
			}
			report := ctx.Mutable.ChangeReport()
			if report == nil || report.Passed {
				t.Fatal("expected unsuccessful probe report")
			}
			for _, command := range report.ExecutedCommands {
				if command.Source != "pre_suite_verification_probe" || command.ProbeExecution == nil {
					continue
				}
				if command.Outcome != tc.outcome || command.ProbeExecution.DisplayStdout != "" {
					t.Fatalf("failed probe: outcome=%q display=%q", command.Outcome, command.ProbeExecution.DisplayStdout)
				}
				return
			}
			t.Fatal("missing failed probe execution")
		})
	}
}
