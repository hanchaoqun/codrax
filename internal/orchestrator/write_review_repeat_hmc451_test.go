package orchestrator

import (
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// The original probe only imports the module. Its cumulative row is a
// genuine miss, not a successful execution projected onto a synthetic ID.
func TestHMC451RepeatedMissingReviewPath(t *testing.T) {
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
	p.VerificationProbes = []types.VerificationProbe{{ID: "conditional", Language: "python", WorkingDir: ".",
		Code:         "import os\nfrom value import increment\nassert callable(increment)\nif os.environ.get('CODRAX_HMC451_CALL') == 'yes':\n    assert increment(4) == 5",
		ContractRefs: []string{"increment-result"}, ChangedSymbolRefs: []string{"path:value.py"}}}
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
	t.Setenv("CODRAX_HMC451_CALL", "no")
	controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
	first := ctx.Mutable.ChangeReport()
	applyVerifyCoverageToChangePlan(p, first, nil)
	source.VerifyRef = o.publishChangeReportSnapshot(first).ReportID
	source.Attempts = append(source.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: source.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	if appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, first, passed); err != nil || !appended {
		t.Fatalf("missing cumulative review: %v", err)
	}
	batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
	original := slices.Clone(batch.SuccessCriteria)
	if len(original) != 2 || !strings.Contains(original[1], "code=verification_probe_target_execution_unobserved paths=value.py symbol=path:value.py ") {
		t.Fatalf("missing original target: %q", original)
	}
	review := func(call string, paths []string) *types.ChangeReport {
		t.Helper()
		t.Setenv("CODRAX_HMC451_CALL", call)
		batch.Status = types.WriteWorkflowBatchVerifying
		ctx.Mutable.SetWriteWorkflowRun(run)
		report := runReview404(t, o)
		if got := types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], report); !slices.Equal(got.Paths, paths) {
			t.Fatalf("unexpected target execution: %+v", got)
		}
		if outcome := reconcileProofFollowupVerifyOutcome(run, p, report, passed); outcome.Kind != writeflow.VerifyOutcomeVerificationIncomplete {
			t.Fatalf("expected independent behavior debt: %+v", outcome)
		}
		batch.Status = types.WriteWorkflowBatchComplete
		batch.VerifyRef = o.publishChangeReportSnapshot(report).ReportID
		batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "unverified", ReasonCode: "verification_proof_incomplete", PlanID: p.ID, ReportID: batch.VerifyRef})
		ctx.Mutable.SetWriteWorkflowRun(run)
		return report
	}
	miss := review("no", nil)
	if next, ok := o.verificationProofPlanningFollowupDecision(run, p, miss); !ok || len(next.SuccessCriteria) != 2 ||
		next.SuccessCriteria[0] != original[0] || !strings.Contains(next.SuccessCriteria[1], "verification-confidence:probe_changed_symbol:verification_probe_target_execution_unobserved:path:value.py ") {
		t.Errorf("expected just caller and current missing path: %+v", next)
	}
	// The synthetic ID cannot convert a genuine miss into a provisional
	// request. A row with different producer data is not this request either.
	foreign := []string{original[1] + " extra=unknown", strings.ReplaceAll(original[1], "verification_probe_target_execution_unobserved", "python_target_execution_unobserved")}
	batch.SuccessCriteria = append(slices.Clone(original), foreign...)
	if next, ok := o.verificationProofPlanningFollowupDecision(run, p, miss); !ok || len(next.SuccessCriteria) != 4 || !slices.Equal(next.SuccessCriteria[2:], foreign) {
		t.Errorf("unrelated requests lost to duplicate seats: %+v", next)
	}
	batch.SuccessCriteria = original
	hit := review("yes", []string{"value.py"})
	if next, ok := o.verificationProofPlanningFollowupDecision(run, p, hit); !ok || !slices.Equal(next.SuccessCriteria, original[:1]) {
		t.Errorf("executed target left historical work: %+v", next)
	}
	if !slices.Equal(batch.SuccessCriteria, original) || types.BehaviorContractRefHasVerificationWitness(p, hit, "increment-result") {
		t.Fatal("changed the completed batch or signed the caller")
	}
	ledger := types.BuildVerificationProofLedger(p, hit, nil)
	if got := o.refillReviewTargets(run, *batch, p, hit, ledger, foreign); !slices.Equal(got, foreign) {
		t.Errorf("current execution retired a foreign request: %q", got)
	}
	// Even a real current execution cannot identify historical work after
	// the selected source report is detached.
	run.Batches[0].VerifyRef = batch.VerifyRef
	if got := o.refillReviewTargets(run, *batch, p, hit, ledger, original); !slices.Equal(got, original) {
		t.Errorf("retired a row without its original report: %q", got)
	}
}
