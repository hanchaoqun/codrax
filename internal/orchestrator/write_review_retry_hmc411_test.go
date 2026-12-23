package orchestrator

import (
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// A conditional probe can pass twice on one delivery while only the first
// invocation runs the edited function. Never borrow its execution on retry.
func TestHMC411MissingPathOnReview(t *testing.T) {
	checkMissingPathOnReview(t, false)
}

func TestHMC411MissingPathOnFullReview(t *testing.T) {
	checkMissingPathOnReview(t, true)
}

func checkMissingPathOnReview(t *testing.T, full bool) {
	t.Helper()
	f := newControllerRegistrationFixtureForDelivery(t, "slice-1")
	o, p := f.o, f.source
	ctx := o.busCtx
	ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
	run := ctx.Mutable.WriteWorkflowRun()
	run.Batches, run.ProgressLedger = run.Batches[:1], nil
	source := &run.Batches[0]
	run.ActiveBatchID = source.ID
	source.Attempts[0].ArtifactRef = f.head
	ctx.Mutable.SetWriteWorkflowRun(run)
	p.BehaviorContracts[0].Operator = types.WriteBehaviorOpSatisfies
	p.VerificationProbes = []types.VerificationProbe{{ID: "caller", Language: "python", WorkingDir: ".",
		Code:         "import os\nfrom value import increment\nassert callable(increment)\nif os.environ.get('CODRAX_HMC411_CALL') == 'yes':\n    assert increment(4) == 5",
		ContractRefs: []string{"increment-result"}, ChangedSymbolRefs: []string{"path:value.py"}}}
	if full {
		for _, id := range []string{"direct", "negative", "positive"} {
			c := p.BehaviorContracts[0]
			c.ID = id
			p.BehaviorContracts = append(p.BehaviorContracts, c)
			p.VerificationProbes[0].ContractRefs = append(p.VerificationProbes[0].ContractRefs, id)
		}
	}
	f.ir.Request.BehaviorContracts = p.BehaviorContracts
	ctx.Mutable.SetWriteAnalysisIR(f.ir)
	stampChangePlanImpactObligations(p, o.writeImpactGraphProvider())
	r := writeflow.ReviewAppliedPatchSemantic(writeflow.SemanticPatchReviewInput{
		Plan: p, ImpactAnalysis: p.ImpactAnalysis, ImpactObligations: p.ImpactObligations,
		ActiveSlice: types.ChangePlanSlice{ID: "slice-1", Paths: []string{"value.py"}},
	})
	p.PatchReview = &r
	ctx.Mutable.SetChangePlan(p)
	if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODRAX_HMC411_CALL", "yes")
	controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
	report := ctx.Mutable.ChangeReport()
	if got := types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], report); !slices.Equal(got.Paths, []string{"value.py"}) {
		t.Fatalf("first execution missing: %+v", got)
	}
	applyVerifyCoverageToChangePlan(p, report, nil)
	source.VerifyRef = o.publishChangeReportSnapshot(report).ReportID
	source.Attempts = append(source.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: source.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	if appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, passed); err != nil || !appended {
		t.Fatalf("missing cumulative follow-up: %v", err)
	}
	batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
	original := slices.Clone(batch.SuccessCriteria)
	if batch.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly {
		t.Fatal("expected verify-only review")
	}
	if full {
		if len(original) != 4 {
			t.Fatalf("expected four behavior requests: %q", original)
		}
		for _, row := range original {
			if _, ok := types.ParseProofBehaviorCriterion(row); !ok {
				t.Fatalf("expected behavior request: %q", row)
			}
		}
	} else if len(original) != 2 ||
		!strings.Contains(original[1], "code=python_target_execution_unobserved paths=value.py symbol=path:value.py ") {
		t.Fatalf("missing provisional path: %q", original)
	}
	t.Setenv("CODRAX_HMC411_CALL", "no")
	review := runReview404(t, o)
	if got := types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], review); len(got.Paths) != 0 {
		t.Fatalf("retry should only import: %+v", got)
	}
	if outcome := reconcileProofFollowupVerifyOutcome(run, p, review, passed); outcome.Kind != writeflow.VerifyOutcomeVerificationIncomplete {
		t.Fatalf("missing target should remain unverified: %+v", outcome)
	}
	batch.Status = types.WriteWorkflowBatchComplete
	batch.VerifyRef = o.publishChangeReportSnapshot(review).ReportID
	batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "unverified", ReasonCode: "verification_proof_incomplete", PlanID: p.ID, ReportID: batch.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	next, ok := o.verificationProofPlanningFollowupDecision(run, p, review)
	if full {
		if !ok || len(next.SuccessCriteria) != 4 || !slices.Equal(next.SuccessCriteria[:3], original[:3]) ||
			!strings.Contains(next.SuccessCriteria[3], "code=verification_probe_target_execution_unobserved paths=value.py symbol=path:value.py ") {
			t.Fatalf("four behavior requests displaced the current missing target: %+v", next)
		}
		if !slices.Equal(batch.SuccessCriteria, original) {
			t.Fatal("rewrote the completed review")
		}
		for _, c := range p.BehaviorContracts {
			if types.BehaviorContractRefHasVerificationWitness(p, review, c.ID) {
				t.Fatalf("invented assertion for %s", c.ID)
			}
		}
		// A restored preview with an already visible target stays in order.
		path := next.SuccessCriteria[3]
		batch.SuccessCriteria = slices.Insert(slices.Clone(original), 1, path)
		if got, ok := o.verificationProofPlanningFollowupDecision(run, p, review); !ok ||
			!slices.Equal(got.SuccessCriteria, batch.SuccessCriteria[:4]) {
			t.Fatalf("moved an already visible path: %+v", got)
		}
		// A previous report cannot promote a path even if its exact row
		// remains in restored criteria beyond the four visible seats.
		batch.SuccessCriteria = append(slices.Clone(original), path)
		if got, ok := o.verificationProofPlanningFollowupDecision(run, p, report); !ok ||
			!slices.Equal(got.SuccessCriteria, original) {
			t.Fatalf("stale report changed seat priority: %+v", got)
		}
		return
	}
	if !ok || len(next.SuccessCriteria) != 2 || next.SuccessCriteria[0] != original[0] ||
		!strings.Contains(next.SuccessCriteria[1], "code=verification_probe_target_execution_unobserved paths=value.py symbol=path:value.py ") {
		t.Fatalf("want just caller and current missing path: %+v", next)
	}
	if !slices.Equal(batch.SuccessCriteria, original) || types.BehaviorContractRefHasVerificationWitness(p, review, "increment-result") {
		t.Fatal("rewrote the completed review or signed the caller assertion")
	}
	current := next.SuccessCriteria[1]
	// Restored work may already carry both producers. Reconciliation must
	// run before the four-seat cap and preserve unrelated diagnostics.
	tail := []string{original[1] + " extra=unknown", strings.Replace(original[1], "paths=value.py", "paths=other.py", 1)}
	batch.SuccessCriteria = append([]string{original[0], original[1], current}, tail...)
	if got, ok := o.verificationProofPlanningFollowupDecision(run, p, review); !ok ||
		!slices.Equal(got.SuccessCriteria, []string{original[0], current, tail[0], tail[1]}) {
		t.Fatalf("duplicate path displaced independent work: %+v", got)
	}
	batch.SuccessCriteria = original
	ledger := types.BuildVerificationProofLedger(p, review, nil)
	// Old and current snapshots serve different roles. Without the exact
	// first attempt we cannot safely alias its provisional request.
	source = &run.Batches[0]
	ref := source.VerifyRef
	source.VerifyRef = batch.VerifyRef
	if got := o.refillReviewTargets(run, *batch, p, review, ledger, original); !slices.Equal(got, []string{original[0], original[1], current}) {
		t.Fatalf("unbound history merged with current work: %q", got)
	}
	source.VerifyRef = ref
	if got := o.refillReviewTargets(run, *batch, p, report, ledger, original); !slices.Equal(got, original) {
		t.Fatalf("old report processed as a retry: %q", got)
	}
	// A later, real retry can resolve the target, not the assertion.
	t.Setenv("CODRAX_HMC411_CALL", "yes")
	batch.Status = types.WriteWorkflowBatchVerifying
	ctx.Mutable.SetWriteWorkflowRun(run)
	retry := runReview404(t, o)
	batch.Status = types.WriteWorkflowBatchComplete
	batch.VerifyRef = o.publishChangeReportSnapshot(retry).ReportID
	batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "unverified", ReasonCode: "verification_proof_incomplete", PlanID: p.ID, ReportID: batch.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	if got, ok := o.verificationProofPlanningFollowupDecision(run, p, retry); !ok || !slices.Equal(got.SuccessCriteria, original[:1]) {
		t.Fatalf("fresh observed retry did not retain only the caller: %+v", got)
	}
}
