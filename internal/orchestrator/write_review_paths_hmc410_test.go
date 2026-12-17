package orchestrator

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/worktree"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// The source may have no graph review at all. Exercise the real emitter
// and both verifier invocations before reconciling the synthetic path row.
func TestHMC410PathReview(t *testing.T) {
	for _, binary := range []string{"git", "python3"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip(binary + " unavailable")
		}
	}
	root, err := filepath.EvalSymlinks(setupGitFixture(t, "value.py", "def increment(value):\n    return value\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "test_value.py"), []byte(controllerRegistrationTestSource), 0600); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string { return runGitForWorkflowRestoreTest(t, root, args...) }
	git("add", "test_value.py")
	git("commit", "-qm", "retain test")
	mu := types.NewMutableState("correct increment and run existing tests")
	mu.SetWriteAnalysisIR(&types.WriteAnalysisIR{Request: types.WriteRequestModel{
		Task: types.WriteTask{Kind: types.WriteTaskBugfix, Scope: types.ScopePackage, Summary: "increment adds one"},
		BehaviorContracts: []types.WriteBehaviorContract{
			{ID: "existing", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpSatisfies, Expected: "increment(4) == 5", EvidenceRef: "test_value.py:4", Required: true},
			{ID: "caller", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpSatisfies, Expected: "increment(-5) == -4", EvidenceRef: "value.py:2", Required: true},
		},
	}})
	ctx := &types.BusContext{Mutable: mu, RepoRoot: root, MainRepoRoot: root, WorktreePath: root, WorkDir: t.TempDir(), Mode: types.ModeApply, PipelineStage: types.StagePlan}
	controllerRegistrationTool(t, ctx, (&tool.EmitChangePlan{}).Execute, map[string]any{
		"request": "correct increment", "summary": "Return the next integer.",
		"changes":                   []map[string]any{{"path": "value.py", "kind": "modify", "new_content": "def increment(value):\n    return value + 1\n", "rationale": "fix result"}},
		"verification_probes":       []types.VerificationProbe{{ID: "direct", Language: "python", Code: "from value import increment\nassert increment(-5) == -4", ContractRefs: []string{"caller"}, ChangedSymbolRefs: []string{"path:value.py"}}},
		"project_test_observations": []types.ProjectTestObservation{{ID: "native", TestPath: "test_value.py", AssertionSuite: "test_value.ValueTest", AssertionID: "test_increment", ContractRefs: []string{"existing"}}},
	})
	p := mu.ChangePlan()
	ctx.PipelineStage = types.StageApply
	controllerRegistrationTool(t, ctx, (&tool.ApplyPatch{}).Execute, map[string]any{"path": "value.py", "kind": "modify"})
	git("add", "value.py")
	git("commit", "-qm", "applied")
	head := strings.TrimSpace(git("rev-parse", "HEAD"))
	diff, err := worktree.CaptureCommitPatch(root, head)
	if err != nil {
		t.Fatal(err)
	}
	effect := writeflow.PatchEffectRecordFromUnifiedDiff(p.ID, "slice-1", "applied_commit", head+"^", head, diff)
	p.PatchEffect, p.AppliedCommitSHA, p.WorktreePath, p.Status = &effect, head, root, types.PlanStatusApplied
	ctx.PlanPath = filepath.Join(ctx.WorkDir, "plans", p.ID+".json")
	run := &types.WriteWorkflowRun{RunID: "wire-review", Status: types.WriteWorkflowRunInProgress, ActiveBatchID: "source", Batches: []types.WriteWorkflowBatch{
		{ID: "source", PlanID: p.ID, Status: types.WriteWorkflowBatchComplete, Attempts: []types.WriteWorkflowAttempt{{Kind: "apply", Status: "applied", PlanID: p.ID, ArtifactRef: head}}},
	}}
	mu.SetWriteWorkflowRun(run)
	ctx.PipelineStage = types.StageVerify
	controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
	report := mu.ChangeReport()
	ar, sr, sar := buildRegistries(nil)
	o := New(types.PipelineSettings{WriteWorkflowEngine: types.WriteWorkflowEngineController}, ar, sr, sar)
	o.busCtx = ctx
	o.syncMutablePlanStatusAfterVerify(report, nil)
	o.recordWorkflowVerification(run, report, "passed", "tests_passed", true)
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	if appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, passed); err != nil || !appended {
		t.Fatalf("missing real cumulative follow-up: %v", err)
	}
	batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
	if batch.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly || len(batch.SuccessCriteria) != 2 ||
		!strings.Contains(batch.SuccessCriteria[1], "kind=changed_symbol code=python_target_execution_unobserved paths=value.py symbol=path:value.py ") {
		t.Fatalf("expected caller followed by the separate target check: %q", batch.SuccessCriteria)
	}
	if c, ok := types.ParseProofBehaviorCriterion(batch.SuccessCriteria[0]); !ok || c.Ref != "caller" {
		t.Fatalf("wrong review criterion: %q", batch.SuccessCriteria)
	}
	original := slices.Clone(batch.SuccessCriteria)
	o.cancelTokenPtr.Store(NewCancelToken())
	review := runReview404(t, o)
	if got := types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], review); !slices.Equal(got.Paths, []string{"value.py"}) {
		t.Fatalf("real execution missing: %+v", got)
	}
	if outcome := reconcileProofFollowupVerifyOutcome(run, p, review, passed); outcome.Kind != writeflow.VerifyOutcomeVerificationIncomplete {
		t.Fatal("target execution silently promoted to behavior")
	}
	batch.Status = types.WriteWorkflowBatchComplete
	batch.VerifyRef = o.publishChangeReportSnapshot(review).ReportID
	batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "unverified", ReasonCode: "verification_proof_incomplete", PlanID: p.ID, ReportID: batch.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	next, ok := o.verificationProofPlanningFollowupDecision(run, p, review)
	if !ok || !slices.Equal(next.SuccessCriteria, original[:1]) {
		t.Fatalf("stale path request after observed execution: %+v", next)
	}
	if !slices.Equal(batch.SuccessCriteria, original) || types.BehaviorContractRefHasVerificationWitness(p, review, "caller") {
		t.Fatal("authoring changed historical work or signed the caller contract")
	}

	ledger := types.BuildVerificationProofLedger(p, review, nil)
	keep := func(b types.WriteWorkflowBatch, current *types.ChangeReport, row string) {
		t.Helper()
		if got := o.refillReviewTargets(run, b, p, current, ledger, []string{row}); !slices.Equal(got, []string{row}) {
			t.Fatalf("dropped unrelated or unproved request: %q", row)
		}
	}
	path := original[1]
	keep(*batch, report, path)
	keep(*batch, review, path+" extra=unknown")
	keep(*batch, review, strings.ReplaceAll(path, "path:value.py", "increment"))
	keep(*batch, review, strings.ReplaceAll(path, p.ID, "other-plan"))
	wrongScope := *batch
	wrongScope.ExpectedPaths = []string{"other.py"}
	keep(wrongScope, review, path)
	probe := p.VerificationProbes[0]
	other := probe
	other.ID = "other"
	p.VerificationProbes = []types.VerificationProbe{probe, other}
	if reviewExecutedTarget(p, review, "path:value.py", "value.py", "", "") != nil {
		t.Fatal("multiple declaring probes accepted")
	}
	p.VerificationProbes = []types.VerificationProbe{probe}
	noExecution := *review
	noExecution.ExecutedCommands = nil
	if reviewExecutedTarget(p, &noExecution, "path:value.py", "value.py", "", "") != nil {
		t.Fatal("bare report accepted")
	}
	if err := os.WriteFile(filepath.Join(root, "value.py"), []byte("def increment(value):\n    return 42\n"), 0600); err != nil {
		t.Fatal(err)
	}
	keep(*batch, review, path)
	if reviewExecutedTarget(p, review, "path:value.py", "value.py", "", "") != nil {
		t.Fatal("changed source matched the old execution")
	}
}
