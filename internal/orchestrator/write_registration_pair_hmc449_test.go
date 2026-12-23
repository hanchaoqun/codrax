package orchestrator

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC449RegistrationPairProvenance(t *testing.T) {
	f := issuedRegistrationRoute441(t, "paired-wire")
	o := f.o
	ctx, mu := o.busCtx, o.busCtx.Mutable
	attempt, ok := selectedWorkflowReportAttempt(mu.WriteWorkflowRun(), f.source.ID)
	if !ok {
		t.Fatal("missing original attempt")
	}
	original, _ := o.loadWorkflowAttemptReport(attempt)
	review := mu.ChangeReport()
	matches := func(r *types.ChangeReport) bool {
		return tool.ProbeReviewMatchesSource(ctx, f.source, f.source.VerificationProbes[0], original, r, attempt.ReportID)
	}
	if !matches(review) {
		t.Fatal("matching source and review rejected")
	}
	old := slices.IndexFunc(review.ExecutedCommands, func(c types.ExecutedCommand) bool {
		return c.Source == "verification_probe_main_snapshot_baseline"
	})
	if old < 0 {
		t.Fatal("missing baseline")
	}
	for _, tc := range []string{"missing", "duplicate", "other-source", "other-execution"} {
		t.Run(tc, func(t *testing.T) {
			broken := *review
			rows := slices.Clone(review.ExecutedCommands)
			switch tc {
			case "missing":
				rows = slices.Delete(rows, old, old+1)
			case "duplicate":
				rows = append(rows, rows[old])
			case "other-source":
				rows[old].ReviewedProbeReportID = mu.WriteWorkflowRun().Batches[1].VerifyRef
			case "other-execution":
				e := *rows[old].ProbeExecution
				e.ExecutionID += "-other"
				rows[old].ProbeExecution = &e
			}
			broken.ExecutedCommands = rows
			if matches(&broken) {
				t.Fatal("unmatched baseline was treated as reviewed")
			}
		})
	}
	// Even two unchanged, sealed reports cannot suppress the ordinary
	// route when the physical baseline changed since that review.
	if err := os.WriteFile(filepath.Join(ctx.MainRepoRoot, "other.py"), []byte("x=1"), 0600); err != nil {
		t.Fatal(err)
	}
	o.prepareNativeTestRegistration(f.source)
	if matches(review) || mu.NativeTestRegistrationAuthorization() == nil || mu.NativeAssertionRepairOnly() {
		t.Fatal("stale baseline should leave both planning choices open")
	}
	o.prepareControllerPlanningState()
	ctx.PipelineStage = types.StagePlan
	if r, err := (&tool.EmitChangePlan{}).Execute(ctx, registrationProbe441()); err != nil || !r.Success || !types.IsPersistedProofProbeOnlyPlan(mu.ChangePlan()) {
		t.Fatalf("lost legal probe-only route: %v %s", err, r.Summary)
	}
}
