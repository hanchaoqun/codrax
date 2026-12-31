package orchestrator

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool/repomap"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Real delivery and run_tests. Verify-only reviews a single changed
// function's receipt; later fresh retries must stand on their own.
func TestHMC464NamedReviewDispatch(t *testing.T) {
	const src = "def increment(value):\n    return value + 1\n\n\ndef previous(value):\n    return value - 1\n"
	f := newControllerRegistrationSource(t, "slice-1", src)
	o, p := f.o, f.source
	ctx := o.busCtx
	ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
	run := ctx.Mutable.WriteWorkflowRun()
	run.Batches, run.ProgressLedger = run.Batches[:1], nil
	source := &run.Batches[0]
	run.ActiveBatchID = source.ID
	source.Attempts[0].ArtifactRef = f.head
	ctx.Mutable.SetWriteWorkflowRun(run)
	files := repomap.ParseFiles([]repomap.FileEntry{{RelPath: "value.py", AbsPath: filepath.Join(ctx.RepoRoot, "value.py"), Language: repomap.LangPython}}, ctx.RepoRoot)
	ctx.Mutable.SetSearchGraph(repomap.BuildGraph(ctx.RepoRoot, files))
	p.BehaviorContracts[0].Operator = types.WriteBehaviorOpSatisfies
	p.VerificationProbes = []types.VerificationProbe{{
		ID: "caller", Language: "python", WorkingDir: ".",
		Code:              "import os\nfrom value import previous\nif os.environ.get('CODRAX_HMC464_RUN') == 'yes':\n    assert previous(12) == 11",
		ChangedSymbolRefs: []string{"previous", "path:value.py"},
	}}
	t.Setenv("CODRAX_HMC464_RUN", "yes")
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
	ctx.Mutable.ResetChangeReport()
	first := runReview404(t, o)
	applyVerifyCoverageToChangePlan(p, first, nil)
	source.VerifyRef = o.publishChangeReportSnapshot(first).ReportID
	source.Attempts = append(source.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: source.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	if ok, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, first, passed); err != nil || !ok {
		t.Fatalf("missing controller review: %v", err)
	}
	batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
	original := slices.Clone(batch.SuccessCriteria)
	verify := func(call string) *types.ChangeReport {
		t.Helper()
		t.Setenv("CODRAX_HMC464_RUN", call)
		batch.Status = types.WriteWorkflowBatchVerifying
		ctx.Mutable.SetWriteWorkflowRun(run)
		ctx.Mutable.ResetChangeReport()
		current := runReview404(t, o)
		if outcome := reconcileProofFollowupVerifyOutcome(run, p, current, passed); outcome.Kind != writeflow.VerifyOutcomeVerificationIncomplete {
			t.Fatalf("expected outstanding proof: %+v", outcome)
		}
		batch.Status = types.WriteWorkflowBatchComplete
		batch.VerifyRef = o.publishChangeReportSnapshot(current).ReportID
		batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "unverified", ReasonCode: "verification_proof_incomplete", PlanID: p.ID, ReportID: batch.VerifyRef})
		ctx.Mutable.SetWriteWorkflowRun(run)
		return current
	}
	review := verify("yes")
	if !slices.ContainsFunc(review.ExecutedCommands, func(c types.ExecutedCommand) bool {
		return c.ProbeExecution != nil && c.ReviewedProbeReportID == run.Batches[0].VerifyRef
	}) || len(types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], review).Paths) != 0 {
		t.Fatal("expected partial, reviewed execution")
	}
	has := func(rows []string, ref string) bool {
		return slices.ContainsFunc(rows, func(row string) bool { return slices.Contains(strings.Fields(row), ref) })
	}
	next, ok := o.verificationProofPlanningFollowupDecision(run, p, review)
	if !ok || has(next.SuccessCriteria, "symbol=previous") || !has(next.SuccessCriteria, "symbol=path:value.py") ||
		!has(next.SuccessCriteria, "contract_ref=increment-result") || !slices.Equal(batch.SuccessCriteria, original) {
		t.Fatalf("partial review repeated a function or lost file/assertion debt: original=%q next=%+v", original, next)
	}
	var hit, miss, name string
	for _, finding := range p.PatchReview.Findings {
		item := impactRepairQueueItemFromFinding(finding)
		if finding.Relation == "symbol_ref" && finding.SubjectSymbol == "previous" {
			item.Paths = batch.ExpectedPaths
			name = impactRepairSuccessCriteria([]impactRepairQueueItem{item})[0]
		}
		if finding.Relation == "patch_hunk" {
			switch finding.EvidenceRef {
			case "value.py:1":
				miss = impactRepairSuccessCriteria([]impactRepairQueueItem{item})[0]
			case "value.py:5":
				hit = impactRepairSuccessCriteria([]impactRepairQueueItem{item})[0]
			}
		}
	}
	if hit == "" || miss == "" || name == "" {
		t.Fatalf("incomplete two-function fixture: %+v", p.PatchReview.Findings)
	}
	ledger := types.BuildVerificationProofLedger(p, review, nil)
	foreign := name + " extra=unknown"
	got := o.refillReviewTargets(run, *batch, p, review, ledger, []string{hit, miss, name, foreign})
	if slices.Contains(got, hit) || slices.Contains(got, name) || !slices.Contains(got, miss) || !slices.Contains(got, foreign) {
		t.Errorf("incorrect graph or declaration dispatch: %q", got)
	}
	// A reviewed command needs both the selected reference and identical
	// execution content. Neither a copied ID nor a second result is enough.
	firstReceipt := o.originalReviewTargets(run, p, batch.ExpectedPaths)
	if firstReceipt.report == nil || firstReceipt.namedExecutionSource(review, "caller") != firstReceipt.report {
		t.Fatal("missing exact selected execution")
	}
	for _, scenario := range []string{"wrong-reference", "different-execution", "duplicated-command", "missing-result"} {
		changed := *review
		changed.ExecutedCommands = slices.Clone(review.ExecutedCommands)
		for i, c := range changed.ExecutedCommands {
			if c.ProbeExecution == nil {
				continue
			}
			switch scenario {
			case "wrong-reference":
				changed.ExecutedCommands[i].ReviewedProbeReportID = batch.VerifyRef
			case "different-execution":
				other := *c.ProbeExecution
				other.ExecutionID += "-different"
				changed.ExecutedCommands[i].ProbeExecution = &other
			case "duplicated-command":
				changed.ExecutedCommands = append(changed.ExecutedCommands, c)
			case "missing-result":
				changed.TestResults = nil
			}
			break
		}
		if firstReceipt.namedExecutionSource(&changed, "caller") != nil {
			t.Errorf("admitted invalid review: %s", scenario)
		}
	}
	ref := run.Batches[0].VerifyRef
	run.Batches[0].VerifyRef = batch.VerifyRef
	if got := o.refillReviewTargets(run, *batch, p, review, ledger, []string{name}); !has(got, "symbol=previous") {
		t.Error("borrowed evidence after detaching the original report")
	}
	run.Batches[0].VerifyRef = ref
	// An actual second review is a new process, not permission to use
	// the old hit when the new invocation only imports the module.
	retry := verify("no")
	got = o.refillReviewTargets(run, *batch, p, retry, types.BuildVerificationProofLedger(p, retry, nil), []string{hit})
	if !slices.Contains(got, hit) || !has(got, "symbol=previous") || !has(got, "symbol=path:value.py") {
		t.Fatalf("current miss lost to historical execution: %q", got)
	}
	fresh := verify("yes")
	got = o.refillReviewTargets(run, *batch, p, fresh, types.BuildVerificationProofLedger(p, fresh, nil), []string{hit, name, miss})
	if slices.Contains(got, hit) || has(got, "symbol=previous") || !slices.Contains(got, miss) || !has(got, "symbol=path:value.py") {
		t.Fatalf("fresh execution should retain only the sibling and file: %q", got)
	}
}
