package orchestrator

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tool/repomap"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// A rejected child process cannot witness either changed symbol. A real
// native method and a separate command already own the behavior proofs.
func TestHMC408ResidualReview(t *testing.T) {
	f, run, _ := commandSource404(t, "all-satisfied")
	o, p := f.o, f.source
	ctx := o.busCtx
	files := repomap.ParseFiles([]repomap.FileEntry{{RelPath: "value.py", AbsPath: filepath.Join(ctx.RepoRoot, "value.py"), Language: repomap.LangPython}}, ctx.RepoRoot)
	ctx.Mutable.SetSearchGraph(repomap.BuildGraph(ctx.RepoRoot, files))
	p.BehaviorContracts[0].Operator = types.WriteBehaviorOpSatisfies
	p.BehaviorContracts[0].EvidenceRef = "test_value.py:4"
	for _, id := range []string{"direct", "caller", "partition", "positive"} {
		c := p.BehaviorContracts[0]
		c.ID = id
		if id == "partition" {
			c.EvidenceRef = "value.py:2"
		}
		p.BehaviorContracts = append(p.BehaviorContracts, c)
		obs := &p.ProjectTestObservations[0]
		obs.ContractRefs = append(obs.ContractRefs, id)
	}
	p.VerificationProbes = []types.VerificationProbe{{ID: "caller", Language: "python", WorkingDir: ".",
		Code: "import subprocess, sys\nfrom value import increment\nassert increment(4) == 5\nsubprocess.run([sys.executable, '-c', 'pass'], check=True)\nprint('ok')", TimeoutSeconds: 10,
		ExpectedStdout: []string{"ok"}, ContractRefs: []string{"increment-result"},
		ChangedSymbolRefs: []string{"increment", "path:value.py"}}}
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
	auth, err := tool.ParseReviewedCommand(`[".","python3","-c","from value import increment; print(increment(7))"]`)
	if err != nil {
		t.Fatal(err)
	}
	ctx.Ctx = auth.Bind(context.Background())
	controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
	report := ctx.Mutable.ChangeReport()
	applyVerifyCoverageToChangePlan(p, report, nil)
	source := &run.Batches[0]
	source.VerifyRef = o.publishChangeReportSnapshot(report).ReportID
	source.Attempts = append(source.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: source.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	for _, c := range p.BehaviorContracts {
		if !types.BehaviorContractRefHasVerificationWitness(p, report, c.ID) {
			t.Fatalf("missing real proof for %s; receipts=%d confidence=%+v", c.ID, len(report.ExistingTestExecutions), report.VerificationConfidence)
		}
	}
	view := o.buildCumulativePatchReviewPlan(run, report, nil)
	raw := selectImpactRepairQueueItems(view, report, 0)
	stale := impactRepairSuccessCriteria(reviewSeats(view, raw))
	if len(stale) != 4 || len(types.NativeAssertionReviewRefs(p, report)) != 5 {
		t.Fatalf("expected four historical criteria and five exact method witnesses: %v", stale)
	}
	for _, row := range stale {
		if _, ok := types.ParseProofBehaviorCriterion(row); !ok {
			t.Fatalf("expected historical behavior-only seats: %q", row)
		}
	}
	for _, mutate := range []func(*types.ChangeReport){
		func(r *types.ChangeReport) { r.ExistingTestExecutions = nil },
		func(r *types.ChangeReport) { r.PlanID += "-other" },
		func(r *types.ChangeReport) {
			r.ExistingTestExecutions = append(slices.Clone(r.ExistingTestExecutions), r.ExistingTestExecutions[0])
		},
	} {
		bad := *report
		mutate(&bad)
		if refs := types.NativeAssertionReviewRefs(p, &bad); len(refs) != 0 {
			t.Errorf("detached or ambiguous native witnesses: %v", refs)
		}
	}
	item := impactRepairQueueItem{Kind: "behavior_contract", Source: "verification_proof_ledger",
		Code: "behavior_contract_observation_missing", ContractRef: "caller", CoverageStatus: impactCoverageUnverified}
	keep := []impactRepairQueueItem{item, item, item}
	keep[0].Paths = []string{"other.py"}
	keep[1].Code = "unknown"
	keep[2].CoverageStatus = "failed"
	if got := o.cumulativeReviewWork(run, view, report, append(slices.Clone(keep), item)); !reflect.DeepEqual(got, keep) {
		t.Fatalf("changed unrelated work: %+v", got)
	}
	changed := *view
	changed.BehaviorContracts = slices.Clone(view.BehaviorContracts)
	changed.BehaviorContracts[0].Expected += "!"
	if got := o.cumulativeReviewWork(run, &changed, report, []impactRepairQueueItem{item}); len(got) != 1 {
		t.Error("mismatched declaration accepted")
	}
	if appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, passed); err != nil || !appended {
		t.Fatalf("expected independent cumulative review: %v", err)
	}
	batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
	check := func(rows []string) {
		t.Helper()
		if len(rows) == 0 || len(rows) > 4 {
			t.Errorf("invalid review size: %v", rows)
		}
		found := false
		for _, row := range rows {
			for _, field := range strings.Fields(row) {
				if strings.HasPrefix(field, "contract_ref=") {
					t.Errorf("already witnessed behavior displaced a symbol: %s", field)
				}
				found = found || field == "symbol=increment"
			}
		}
		if !found {
			t.Errorf("unwitnessed changed symbol missing: %v", rows)
		}
	}
	if batch.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly {
		t.Fatalf("expected verify-only; got %v", batch.ExecutionMode)
	}
	check(batch.SuccessCriteria)
	fresh := slices.Clone(batch.SuccessCriteria)
	batch.SuccessCriteria = slices.Clone(stale)
	ctx.Mutable.SetWriteWorkflowRun(run)
	review := runReview404(t, o)
	batch.Status = types.WriteWorkflowBatchComplete
	batch.VerifyRef = o.publishChangeReportSnapshot(review).ReportID
	batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "unverified", ReasonCode: "verification_proof_incomplete", PlanID: p.ID, ReportID: batch.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	next, ok := o.verificationProofPlanningFollowupDecision(run, p, review)
	if !ok {
		t.Fatal("restored review did not refill displaced symbol proof work")
	}
	check(next.SuccessCriteria)
	if len(next.SuccessCriteria) != 2 || !slices.Equal(next.ExpectedPaths, []string{"value.py"}) {
		t.Fatalf("expected only declared target pair: %v", next)
	}
	batch.SuccessCriteria = fresh
	if current, ok := o.verificationProofPlanningFollowupDecision(run, p, review); !ok {
		t.Error("fresh review did not dispatch unresolved work")
	} else {
		check(current.SuccessCriteria)
	}
	batch.SuccessCriteria = slices.Clone(stale)
	ledger := types.BuildVerificationProofLedger(p, review, nil)
	badScope := *batch
	badScope.ExpectedPaths = []string{"other.py"}
	if got := o.refillReviewTargets(run, badScope, p, review, ledger, nil); len(got) != 0 {
		t.Errorf("broadened review paths: %v", got)
	}
	if got := o.refillReviewTargets(run, *batch, p, report, ledger, nil); len(got) != 0 {
		t.Errorf("accepted old verification: %v", got)
	}
	if !slices.Equal(batch.SuccessCriteria, stale) {
		t.Fatal("rewrote historical review criteria")
	}
}
