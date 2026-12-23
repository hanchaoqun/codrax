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

func TestHMC439ControllerReviewProbeExecution(t *testing.T) {
	for _, tc := range []string{
		"same", "old-report", "different-definition", "unexecuted-owner", "different-scope",
		"changed-report", "moved-head", "intervening-failure", "outside-controller",
	} {
		t.Run(tc, func(t *testing.T) {
			f, run, _ := commandSource404(t, "exact")
			o, p := f.o, f.source
			ctx := o.busCtx
			// commandSource404 has spent the fixture's previous one-shot
			// permission. Start this generation with a fresh authorization.
			auth, err := tool.ParseReviewedCommand(`[".","python3","-c","from value import increment; print(increment(7))"]`)
			if err != nil {
				t.Fatal(err)
			}
			ctx.Ctx = auth.Bind(context.Background())
			counter := filepath.Join(t.TempDir(), "calls")
			check := "assert increment(4) == 5"
			if tc == "unexecuted-owner" {
				check = "assert callable(increment)"
			}
			p.VerificationProbes = []types.VerificationProbe{{
				ID: "owner", Language: "python", WorkingDir: ".", ChangedSymbolRefs: []string{"path:value.py"},
				ContractRefs: []string{"increment-result"},
				Code:         fmt.Sprintf("from value import increment\n%s\nwith open(%q, 'a') as f: f.write('x')", check, counter),
			}}
			if tc == "intervening-failure" {
				p.VerificationProbes[0].Code += fmt.Sprintf("\nwith open(%q) as f: assert f.read() != 'xx'", counter)
			}
			ctx.Mutable.SetChangePlan(p)
			if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
				t.Fatal(err)
			}
			source := &run.Batches[0]
			publish := func(r *types.ChangeReport) string {
				t.Helper()
				snapshot := o.publishChangeReportSnapshot(r)
				if snapshot == nil {
					t.Fatal("missing source snapshot")
				}
				source.VerifyRef = snapshot.ReportID
				source.Attempts = append(source.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: snapshot.ReportID})
				ctx.Mutable.SetWriteWorkflowRun(run)
				return snapshot.ReportID
			}
			probe := func(r *types.ChangeReport) *types.VerificationProbeExecutionReceipt {
				t.Helper()
				for _, c := range r.ExecutedCommands {
					if c.Source == "pre_suite_verification_probe" && c.ProbeExecution != nil {
						return c.ProbeExecution
					}
				}
				t.Fatal("missing actual pre-suite probe")
				return nil
			}
			native := func(r *types.ChangeReport) string {
				t.Helper()
				for _, row := range r.TestResults {
					if row.AssertionID == "test_increment" && row.Passed && row.InvocationID != "" {
						return row.InvocationID
					}
				}
				t.Fatal("missing real native test")
				return ""
			}
			ctx.Mutable.ResetChangeReport()
			var report *types.ChangeReport
			if tc == "outside-controller" {
				controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
				report = ctx.Mutable.ChangeReport()
			} else {
				report = runReview404(t, o)
			}
			original := probe(report)
			paths := types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], report).Paths
			if (len(paths) == 1) != (tc != "unexecuted-owner") {
				t.Fatalf("wrong source execution scope: %v", paths)
			}
			if tc == "changed-report" {
				report.GeneratedAt = report.GeneratedAt.Add(1)
			}
			sourceID := publish(report)
			want := "xx"
			if tc == "old-report" {
				ctx.Mutable.ResetChangeReport()
				publish(runReview404(t, o))
				source.VerifyRef = sourceID
				ctx.Mutable.SetWriteWorkflowRun(run)
				want = "xxx"
			}
			if tc == "intervening-failure" {
				ctx.Mutable.ResetChangeReport()
				if err := o.runControllerVerifyBatch(new(int)); err != nil {
					t.Fatal(err)
				}
				// A failed non-authoritative probe can coexist with a passing
				// suite. The passing aggregate must never rehabilitate it.
				report = ctx.Mutable.ChangeReport()
				original = probe(report)
				failed := false
				for _, cmd := range report.ExecutedCommands {
					if cmd.ProbeExecution == original && cmd.ExitCode != 0 {
						failed = true
					}
				}
				if !failed || !report.Passed {
					t.Fatal("missing failed probe in passing native suite")
				}
				sourceID = publish(report)
				want = "xxx"
			}
			outcome := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
			appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, outcome)
			if err != nil || !appended {
				t.Fatalf("controller did not request review: %v", err)
			}
			switch tc {
			case "same":
				want = "x"
			case "different-definition":
				p.VerificationProbes[0].Code += "\nassert callable(increment)"
			case "different-scope":
				p.BehaviorContracts[0].Expected = "increment(5) == 6"
			case "moved-head":
				runGitForWorkflowRestoreTest(t, ctx.RepoRoot, "-c", "user.name=Test", "-c", "user.email=test@example.invalid",
					"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "other generation")
			}
			ctx.Mutable.SetChangePlan(p)
			ctx.Mutable.ResetChangeReport()
			review := runReview404(t, o)
			current := probe(review)
			for _, cmd := range review.ExecutedCommands {
				if cmd.ProbeExecution == current && (cmd.ReviewedProbeReportID == sourceID) != (tc == "same") {
					t.Errorf("incorrect origin report %q", cmd.ReviewedProbeReportID)
				}
			}
			calls, err := os.ReadFile(counter)
			if err != nil || string(calls) != want || (current.ExecutionID == original.ExecutionID) != (tc == "same") {
				t.Fatalf("calls %q want %q, probe execution IDs %s → %s: %v", calls, want, original.ExecutionID, current.ExecutionID, err)
			}
			if tc == "same" {
				if !original.StartedAt.Equal(current.StartedAt) || !original.FinishedAt.Equal(current.FinishedAt) ||
					native(report) == native(review) || report.IndependentExecution == nil || review.IndependentExecution == nil ||
					report.IndependentExecution.InvocationID != review.IndependentExecution.InvocationID ||
					len(types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], review).Paths) != 1 ||
					types.BehaviorContractRefHasVerificationWitness(p, review, "increment-result") {
					t.Fatal("review changed execution identity, native freshness, or assertion authority")
				}
				ctx.Mutable.ResetChangeReport()
				next := probe(runReview404(t, o))
				calls, err := os.ReadFile(counter)
				if err != nil || string(calls) != "xx" || next.ExecutionID == original.ExecutionID {
					t.Fatal("already consumed receipt survived a second review")
				}
			}
		})
	}
}
