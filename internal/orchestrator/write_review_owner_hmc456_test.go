package orchestrator

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// One Python invocation is not a claim about every changed function in its file.
func TestHMC456ReviewOneChangedFunction(t *testing.T) {
	for _, tc := range []struct {
		name, check string
		reuse       bool
	}{
		{"existing-function", "assert increment(7) == 8", true},
		{"new-function", "assert previous(-5) == -6", true},
		{"only-import", "assert callable(previous)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newControllerRegistrationSource(t, "slice-1", "def increment(value):\n    return value + 1\n\n\ndef previous(value):\n    return value - 1\n")
			o, p := f.o, f.source
			ctx := o.busCtx
			ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
			run := ctx.Mutable.WriteWorkflowRun()
			run.Batches, run.ProgressLedger = run.Batches[:1], nil
			source := &run.Batches[0]
			run.ActiveBatchID = source.ID
			source.Attempts[0].ArtifactRef = f.head
			ctx.Mutable.SetWriteWorkflowRun(run)
			counter := filepath.Join(t.TempDir(), "calls")
			probe := types.VerificationProbe{
				ID: "caller", Language: "python", WorkingDir: ".", ChangedSymbolRefs: []string{"path:value.py"},
				Code: fmt.Sprintf("from value import previous, increment\n%s\nwith open(%q, 'a') as f: f.write('x')", tc.check, counter),
			}
			p.VerificationProbes = []types.VerificationProbe{probe}
			ctx.Mutable.SetChangePlan(p)
			if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
				t.Fatal(err)
			}
			verify := func() (types.ExecutedCommand, string, *types.ChangeReport) {
				t.Helper()
				ctx.Mutable.ResetChangeReport()
				r := runReview404(t, o)
				var cmd types.ExecutedCommand
				var native string
				for _, c := range r.ExecutedCommands {
					if c.ProbeExecution != nil {
						if cmd.ProbeExecution != nil {
							t.Fatal("more than one probe")
						}
						cmd = c
					}
				}
				for _, row := range r.TestResults {
					if row.AssertionID == "test_increment" && row.Passed {
						native = row.InvocationID
					}
				}
				if native == "" || cmd.ProbeExecution == nil || cmd.ProbeExecution.TargetExecution == nil || cmd.ProbeExecution.TargetExecution.Status != "complete" {
					t.Fatal("missing real native or probe execution")
				}
				if len(types.ResolveVerificationProbeTargetExecution(p, probe, r).Paths) != 0 ||
					types.BehaviorContractRefHasVerificationWitness(p, r, "increment-result") {
					t.Fatal("one process granted whole-file coverage or assertion proof")
				}
				return cmd, native, r
			}
			first, native, report := verify()
			ref := o.publishChangeReportSnapshot(report).ReportID
			source.VerifyRef = ref
			source.Attempts = append(source.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: ref})
			ctx.Mutable.SetWriteWorkflowRun(run)
			passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
			if ok, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, passed); err != nil || !ok {
				t.Fatalf("missing controller review: %v", err)
			}
			review, fresh, _ := verify()
			calls, err := os.ReadFile(counter)
			want, reviewed := "xx", ""
			if tc.reuse {
				want, reviewed = "x", ref
			}
			if err != nil || string(calls) != want || native == fresh || review.ReviewedProbeReportID != reviewed ||
				(first.ProbeExecution.ExecutionID == review.ProbeExecution.ExecutionID) != tc.reuse {
				t.Fatalf("calls=%q want=%q native reran=%t reviewed=%q: %v", calls, want, native != fresh, review.ReviewedProbeReportID, err)
			}
		})
	}
}
