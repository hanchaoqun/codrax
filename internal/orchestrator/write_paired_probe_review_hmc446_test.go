package orchestrator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Count actual calls outside both repositories, including the failing old
// version. Neither two equal line numbers nor a passed suite proves one call.
func TestHMC446ControllerPairReview(t *testing.T) {
	for _, tc := range []string{"same", "moved-base", "extra-import", "exit-not-assert", "dirty-before", "mutated-report"} {
		t.Run(tc, func(t *testing.T) {
			f, run, _ := commandSource404(t, "exact")
			o, p := f.o, f.source
			ctx := o.busCtx
			auth, err := tool.ParseReviewedCommand(`[".","python3","-c","from value import increment; print(increment(7))"]`)
			if err != nil {
				t.Fatal(err)
			}
			ctx.Ctx = auth.Bind(context.Background())
			counter := filepath.Join(t.TempDir(), "calls")
			check := "assert result == -4"
			if tc == "exit-not-assert" {
				check = "if result != -4: raise SystemExit(1)"
			}
			p.VerificationProbes = []types.VerificationProbe{{
				ID: "increment", Language: "python", WorkingDir: ".", ChangedSymbolRefs: []string{"path:value.py"}, ContractRefs: []string{"increment-result"}, ExpectsBaselineFailure: true,
				Code: fmt.Sprintf("from value import increment\nresult = increment(-5)\nwith open(%q, 'a') as f: f.write(str(result))\n%s", counter, check),
			}}
			ctx.Mutable.SetChangePlan(p)
			if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
				t.Fatal(err)
			}
			if tc == "dirty-before" {
				if err := os.WriteFile(filepath.Join(ctx.MainRepoRoot, "value.py"), []byte("def increment(value):\n    return value # not committed\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx.Mutable.ResetChangeReport()
			src := runReview404(t, o)
			pair := func(r *types.ChangeReport) [2]*types.ExecutedCommand {
				t.Helper()
				var out [2]*types.ExecutedCommand
				for i := range r.ExecutedCommands {
					c := &r.ExecutedCommands[i]
					if c.ProbeExecution == nil {
						continue
					}
					index := 0
					if c.Source == "verification_probe_main_snapshot_baseline" {
						index = 1
						if c.Outcome != types.ExecutedCommandOutcomeExpectedFailureObserved || c.ExitCode != 1 {
							t.Fatalf("unexpected baseline %s/%d", c.Outcome, c.ExitCode)
						}
					} else if c.Source != "pre_suite_verification_probe" || c.ExitCode != 0 {
						t.Fatal("unexpected current")
					}
					if out[index] != nil {
						t.Fatal("duplicated side")
					}
					out[index] = c
				}
				if out[0] == nil || out[1] == nil || out[0].ProbeExecution.ExecutionID == out[1].ProbeExecution.ExecutionID {
					t.Fatal("missing distinct sides")
				}
				return out
			}
			original := pair(src)
			if tc == "mutated-report" {
				original[1].ProbeExecution.ExecutionID = original[0].ProbeExecution.ExecutionID
			}
			snap := o.publishChangeReportSnapshot(src)
			if snap == nil {
				t.Fatal("missing source report")
			}
			batch := &run.Batches[0]
			batch.VerifyRef = snap.ReportID
			batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: snap.ReportID})
			ctx.Mutable.SetWriteWorkflowRun(run)
			ok, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, src, writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"})
			if err != nil || !ok {
				t.Fatalf("no review %v", err)
			}
			switch tc {
			case "moved-base":
				runGitForWorkflowRestoreTest(t, ctx.MainRepoRoot, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "different snapshot")
			case "extra-import":
				if err := os.WriteFile(filepath.Join(ctx.MainRepoRoot, "added.py"), []byte("x=1"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx.Mutable.ResetChangeReport()
			reviewed := runReview404(t, o)
			got := pair(reviewed)
			want := "-4-5-4-5"
			reuse := tc == "same"
			if reuse {
				want = "-4-5"
			}
			for i, c := range got {
				if (c.ProbeExecution.ExecutionID == original[i].ProbeExecution.ExecutionID) != reuse || (c.ReviewedProbeReportID == snap.ReportID) != reuse || (types.VerificationCommandNonExecutionDisplay(*c) != "") != reuse {
					t.Errorf("side %d incorrect origin", i)
				}
			}
			checkCalls := func(want string) {
				t.Helper()
				b, err := os.ReadFile(counter)
				if err != nil || string(b) != want {
					t.Fatalf("actual calls %q want %q: %v", b, want, err)
				}
			}
			checkCalls(want)
			if reuse {
				if len(types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], reviewed).Paths) != 1 || types.BehaviorContractRefHasVerificationWitness(p, reviewed, "increment-result") {
					t.Fatal("changed target or assertion authority")
				}
				if src.IndependentExecution == nil || reviewed.IndependentExecution == nil || src.IndependentExecution.InvocationID != reviewed.IndependentExecution.InvocationID {
					t.Fatal("lost independent command")
				}
				ctx.Mutable.ResetChangeReport()
				pair(runReview404(t, o))
				checkCalls(want + "-4-5")
			}
		})
	}
}
