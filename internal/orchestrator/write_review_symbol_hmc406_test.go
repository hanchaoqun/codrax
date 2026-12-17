package orchestrator

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tool/repomap"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Exercise both actual run_tests invocations across the cumulative review.
// The changed function executed, but the probe cannot prove a contract.
func TestHMC406SymbolReview(t *testing.T) {
	f, run, _ := commandSource404(t, "exact")
	o, p := f.o, f.source
	ctx := o.busCtx
	files := repomap.ParseFiles([]repomap.FileEntry{{RelPath: "value.py", AbsPath: filepath.Join(ctx.RepoRoot, "value.py"), Language: repomap.LangPython}}, ctx.RepoRoot)
	ctx.Mutable.SetSearchGraph(repomap.BuildGraph(ctx.RepoRoot, files))
	p.BehaviorContracts[0].Operator = types.WriteBehaviorOpSatisfies
	p.VerificationProbes = []types.VerificationProbe{{ID: "caller", Language: "python", WorkingDir: ".",
		Code: "from value import increment\nassert increment(4) == 5\nprint('ok')", TimeoutSeconds: 10,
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
	controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
	report := ctx.Mutable.ChangeReport()
	applyVerifyCoverageToChangePlan(p, report, nil)
	source := &run.Batches[0]
	source.VerifyRef = o.publishChangeReportSnapshot(report).ReportID
	source.Attempts = append(source.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: source.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	if appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, passed); err != nil || !appended {
		t.Fatalf("expected independent cumulative review: %v", err)
	}
	batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
	var symbol string
	for _, row := range batch.SuccessCriteria {
		if slices.Contains(strings.Fields(row), "symbol=increment") {
			symbol = row
		}
	}
	if symbol == "" || batch.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly {
		t.Fatalf("fixture did not trigger symbol review: %+v", batch)
	}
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
	if !ok || len(next.SuccessCriteria) != 1 || !slices.Contains(strings.Fields(next.SuccessCriteria[0]), "contract_ref=increment-result") {
		t.Fatalf("registration blocked by stale probe demand: %+v", next)
	}
	if !slices.Contains(batch.SuccessCriteria, symbol) || types.BehaviorContractRefHasVerificationWitness(p, review, "increment-result") {
		t.Fatal("authoring budget must not change historical work or claim an assertion")
	}
	// An exact planner row is a dispatch request, not authority. Unrecognized
	// siblings, foreign reports and a newer unfinished attempt must survive.
	keep := func(criteria, paths []string, current *types.ChangeReport) {
		t.Helper()
		input := &writeflow.WriteBatchPlan{SuccessCriteria: criteria, ExpectedPaths: paths}
		if got := o.remainingReviewCriteria(run, p, current, input); !slices.Equal(got, criteria) {
			t.Fatalf("lost distinct or unresolved work: got %q, want %q", got, criteria)
		}
	}
	keep([]string{symbol + " extra=unknown"}, next.ExpectedPaths, review)
	keep([]string{symbol}, []string{"other.py"}, review)
	keep([]string{symbol}, next.ExpectedPaths, report)
	hard := *p.PatchReview
	hard.HardBlock = true
	original := p.PatchReview
	p.PatchReview = &hard
	keep([]string{symbol}, next.ExpectedPaths, review)
	hard.HardBlock, hard.DiffFingerprint = false, "another-generation"
	keep([]string{symbol}, next.ExpectedPaths, review)
	p.PatchReview = original
	if !reviewSymbolExecuted(p, review, files, "increment", "caller") {
		t.Fatal("fixture missing exact executing owner")
	}
	other := *files[0]
	other.Symbols = slices.Clone(other.Symbols)
	other.Symbols[0].EndLine++
	if reviewSymbolExecuted(p, review, []*repomap.FileInfo{&other}, "increment", "caller") ||
		reviewSymbolExecuted(p, review, append(files, &other), "increment", "caller") ||
		reviewSymbolExecuted(p, review, files, "increment", "another") ||
		reviewSymbolExecuted(p, review, files, "unknown", "caller") {
		t.Fatal("wrong owner span, ambiguous name, or unrelated probe accepted")
	}
	noExecution := *review
	noExecution.ExecutedCommands = nil
	if reviewSymbolExecuted(p, &noExecution, files, "increment", "caller") {
		t.Fatal("report pass or assertion substituted for physical execution")
	}
	batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", PlanID: p.ID, Status: "unverified"})
	keep([]string{symbol}, next.ExpectedPaths, review)
}
