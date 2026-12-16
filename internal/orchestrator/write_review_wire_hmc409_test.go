package orchestrator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/worktree"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Do not manufacture the live probe from a persisted plan. Emit accepts a
// silent assertion without expected_stdout; only the durable owner has been
// through the plan JSON codec when the first cumulative review runs.
func TestHMC409SilentProbeCumulativeReview(t *testing.T) {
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
	owner := o.reviewSourceOwner(run, p, report, "passed")
	if owner == nil || !types.NativeAssertionReviewRefs(p, report)["existing"] {
		t.Fatal("missing original delivery or exact native method witness")
	}
	view := o.buildCumulativePatchReviewPlan(run, report, nil)
	if !sameReviewDeclarations(p, view) || len(p.VerificationProbes) != 1 || len(p.VerificationProbes[0].ExpectedStdout) != 0 {
		t.Fatal("missing cumulative view of silent probe")
	}
	if !sameReviewDeclarations(owner, p) {
		t.Errorf("same emitted probe differs after persistence: live=%#v disk=%#v", p.VerificationProbes, owner.VerificationProbes)
	}
	items := selectImpactRepairQueueItems(view, report, 0)
	pending := func(rows []impactRepairQueueItem, ref string) bool {
		rows = filterPassedVerifyGraphTelemetryItems(run, run.ActiveBatchID, rows, nativeTestFileRetryCandidates(p, report))
		rows = filterPassedVerifyAdvisoryProofTelemetryItems(report, rows)
		for _, row := range rows {
			if row.ContractRef == ref || row.EvidenceRef == ref {
				return true
			}
		}
		return false
	}
	left := o.cumulativeReviewWork(run, view, report, items)
	if !pending(items, "existing") || pending(left, "existing") {
		t.Fatal("the exact native witness did not clear its synthetic duplicate before budgeting")
	}
	if !pending(left, "caller") {
		t.Fatal("the native assertion erased an unrelated caller obligation")
	}
	owner.VerificationProbes[0].ExpectedStdout = []string{"5"}
	if err := types.WritePlanToFile(owner, ctx.PlanPath); err != nil {
		t.Fatal(err)
	}
	if !pending(o.cumulativeReviewWork(run, view, report, items), "existing") {
		t.Fatal("a different persisted assertion was allowed to suppress work")
	}
	if err := types.WritePlanToFile(p, ctx.PlanPath); err != nil {
		t.Fatal(err)
	}
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	if appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, passed); err != nil || !appended {
		t.Fatalf("missing real cumulative follow-up: %v", err)
	}
	batch, ok := activeWorkflowBatch(run)
	// Only caller remains as a behavior obligation. A synthetic plan cannot
	// own a Python target execution, so its independent path check must stay.
	if !ok || batch.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly || len(batch.SuccessCriteria) != 2 ||
		!strings.Contains(batch.SuccessCriteria[1], "kind=changed_symbol code=python_target_execution_unobserved paths=value.py symbol=path:value.py ") {
		t.Fatalf("expected caller followed by the separate target check, got %q", batch.SuccessCriteria)
	}
	if c, ok := types.ParseProofBehaviorCriterion(batch.SuccessCriteria[0]); !ok || c.Ref != "caller" {
		t.Fatalf("wrong review criterion: %q", batch.SuccessCriteria)
	}
}

func TestHMC409ReviewProbeWireIdentity(t *testing.T) {
	base := types.VerificationProbe{ID: "probe", Language: "python", WorkingDir: ".", Code: "assert True", TimeoutSeconds: 10}
	empty := base
	empty.ExpectedStdout, empty.ContractRefs, empty.PlacementRefs, empty.ChangedSymbolRefs = []string{}, []string{}, []string{}, []string{}
	live, disk := []types.VerificationProbe{empty}, []types.VerificationProbe{base}
	if !sameReviewProbes(live, disk) || !sameReviewProbes(disk, live) || !sameReviewProbes(nil, []types.VerificationProbe{}) {
		t.Fatal("empty optional wire fields are not equivalent")
	}
	if live[0].ExpectedStdout == nil || disk[0].ExpectedStdout != nil {
		t.Fatal("comparison mutated its input")
	}
	for name, mutate := range map[string]func(*types.VerificationProbe){
		"id":        func(p *types.VerificationProbe) { p.ID += "-other" },
		"language":  func(p *types.VerificationProbe) { p.Language = "go" },
		"directory": func(p *types.VerificationProbe) { p.WorkingDir = "src" },
		"code":      func(p *types.VerificationProbe) { p.Code += "\n" },
		"timeout":   func(p *types.VerificationProbe) { p.TimeoutSeconds++ },
		"output":    func(p *types.VerificationProbe) { p.ExpectedStdout = []string{""} },
		"contract":  func(p *types.VerificationProbe) { p.ContractRefs = []string{"c"} },
		"placement": func(p *types.VerificationProbe) { p.PlacementRefs = []string{"a"} },
		"symbol":    func(p *types.VerificationProbe) { p.ChangedSymbolRefs = []string{"f"} },
		"baseline":  func(p *types.VerificationProbe) { p.ExpectsBaselineFailure = true },
	} {
		other := base
		mutate(&other)
		if sameReviewProbes(live, []types.VerificationProbe{other}) {
			t.Errorf("lost %s difference", name)
		}
	}
	a, b := base, base
	a.ExpectedStdout, b.ExpectedStdout = []string{"5", "6"}, []string{"6", "5"}
	if sameReviewProbes([]types.VerificationProbe{a, b}, []types.VerificationProbe{b, a}) ||
		sameReviewProbes(live, append(disk, base)) {
		t.Fatal("probe order or multiplicity lost")
	}
}
