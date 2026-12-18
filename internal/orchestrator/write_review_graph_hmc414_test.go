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
func TestHMC414PatchReviewDispatch(t *testing.T) {
	f, run, _ := commandSource404(t, "exact")
	o, p := f.o, f.source
	ctx := o.busCtx
	files := repomap.ParseFiles([]repomap.FileEntry{{RelPath: "value.py", AbsPath: filepath.Join(ctx.RepoRoot, "value.py"), Language: repomap.LangPython}}, ctx.RepoRoot)
	ctx.Mutable.SetSearchGraph(repomap.BuildGraph(ctx.RepoRoot, files))
	p.BehaviorContracts[0].Operator = types.WriteBehaviorOpSatisfies
	p.VerificationProbes = []types.VerificationProbe{{ID: "caller", Language: "python", WorkingDir: ".",
		Code: "from value import increment\nassert increment(4) == 5\nprint('ok')", TimeoutSeconds: 10,
		ExpectedStdout: []string{"ok"}, ContractRefs: []string{"increment-result"},
		ChangedSymbolRefs: []string{"path:value.py"}}}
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
		if strings.Contains(row, "source=patch_review") && strings.Contains(row, "path=value.py") {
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
	keep := func(current *types.ChangeReport, row string) {
		t.Helper()
		ledger := types.BuildVerificationProofLedger(p, current, nil)
		if got := o.refillReviewTargets(run, *batch, p, current, ledger, []string{row}); !slices.Equal(got, []string{row}) {
			t.Fatalf("lost distinct or unresolved work: got %q, want %q", got, row)
		}
	}
	keep(review, symbol+" extra=unknown")
	keep(report, symbol)
	paths := batch.ExpectedPaths
	batch.ExpectedPaths = []string{"other.py"}
	keep(review, symbol)
	batch.ExpectedPaths = paths
	original := p.PatchReview
	other := *original
	p.PatchReview = &other
	other.HardBlock = true
	keep(review, symbol)
	other.HardBlock, other.DiffFingerprint = false, "another-generation"
	keep(review, symbol)
	p.PatchReview = original

	var finding types.PatchReviewFinding
	for _, f := range original.Findings {
		if f.Relation == "patch_hunk" && f.Code == "changed_symbol_without_probe_coverage" {
			finding = f
		}
	}
	target := reviewExecutedTarget(p, review, "path:value.py", "value.py", "", files[0].Hash)
	if target == nil || !exactReviewFunctionRan(finding, files[0], target) {
		t.Fatal("no unique executed function")
	}
	fn := target.Owners[0]
	for _, lines := range [][]int{nil, {1}} {
		modified := *target
		modified.Owners = []types.VerificationProbeTargetExecutionOwner{fn}
		modified.Owners[0].ExecutedLines = lines
		if exactReviewFunctionRan(finding, files[0], &modified) {
			t.Fatal("only an unchanged line ran")
		}
	}
	duplicate := *files[0]
	duplicate.Symbols = append(slices.Clone(duplicate.Symbols), duplicate.Symbols[0])
	if exactReviewFunctionRan(finding, &duplicate, target) {
		t.Fatal("duplicate declaration retired")
	}
	finding.SubjectSymbol = "increment"
	if exactReviewFunctionRan(finding, files[0], target) {
		t.Fatal("name substituted for full graph identity")
	}

	batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", PlanID: p.ID})
	keep(review, symbol)
}
