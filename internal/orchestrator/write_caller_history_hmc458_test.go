package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Read the prior immutable generation, never load the fixture as executable
// code or re-run any of its probes. Each selected command has a valid return;
// only the complete workflow can disprove the single-call claim.
func TestHMC458CallerArchivedTerminal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC458_PRIOR")
	if path == "" {
		t.Skip("requires a sealed prior workflow")
	}
	var run types.WriteWorkflowRun
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &run) != nil || len(run.Batches) != 3 {
		t.Fatalf("missing archived workflow: %v", err)
	}
	ctx := &types.BusContext{Mutable: types.NewMutableState(""), Language: "zh"}
	o := &Orchestrator{busCtx: ctx, reportDir: filepath.Dir(filepath.Dir(path))}
	batch := run.Batches[2]
	p := o.loadDurablePlanArtifact(batch.PlanID)
	report, reason := o.loadWorkflowAttemptReport(latestBatchReportAttempt(batch, batch.VerifyRef, batch.PlanID))
	if p == nil || report == nil || !types.IsPersistedProofProbeOnlyPlan(p) {
		t.Fatalf("archived follow-up unavailable: %v", reason)
	}
	ctx.Mutable.SetChangePlan(p)
	ctx.Mutable.SetChangeReport(report)
	ctx.Mutable.SetWriteWorkflowRun(&run)
	o.publishWriteWorkflowCompletionResult(run, "done")
	got := ctx.Mutable.Result()
	if strings.Contains(got, "直接调用一次") || !strings.Contains(got, "3 次") || !strings.Contains(got, "decrement(-5)") {
		t.Fatalf("terminal did not account for all three real calls: %.400s", got)
	}
}

func TestHMC458CallerDispatch(t *testing.T) {
	f := newControllerRegistrationSource(t, "slice-1", "def increment(value):\n    return value + 1\n\n\ndef previous(value):\n    return value - 1\n")
	o, p := f.o, f.source
	ctx := o.busCtx
	ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
	run := ctx.Mutable.WriteWorkflowRun()
	run.Batches, run.ProgressLedger = run.Batches[:1], nil
	run.ActiveBatchID = run.Batches[0].ID
	run.Batches[0].Attempts[0].ArtifactRef = f.head
	ctx.Mutable.SetWriteWorkflowRun(run)
	f.ir.Request.RawRequest = "call previous(-5) once"
	f.ir.Request.Constraints = []types.WriteConstraint{{Kind: "observe_call", Target: "value.py::previous(-5)", Note: f.ir.Request.RawRequest}}
	p.WriteAnalysisIR = f.ir
	p.VerificationProbes = []types.VerificationProbe{{ID: "first", Language: "python", WorkingDir: ".", Code: "from value import previous\nresult = previous(-5)", ChangedSymbolRefs: []string{"path:value.py"}}}
	ctx.Mutable.SetChangePlan(p)
	if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
		t.Fatal(err)
	}
	verify := func(status string) *types.ChangeReport {
		ctx.Mutable.ResetChangeReport()
		r := runReview404(t, o)
		ref := o.publishChangeReportSnapshot(r).ReportID
		b := &run.Batches[len(run.Batches)-1]
		b.VerifyRef = ref
		b.Status = types.WriteWorkflowBatchComplete
		b.Attempts = append(b.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: status, PlanID: r.PlanID, ReportID: ref})
		ctx.Mutable.SetWriteWorkflowRun(run)
		return r
	}
	r := verify("passed")
	if ok, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, r, writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}); err != nil || !ok {
		t.Fatalf("missing cumulative review: %v", err)
	}
	verify("unverified")
	previous := run.ActiveBatchID
	d, ok := types.VerificationDeliverySnapshotFromAppliedPlan(p)
	if !ok {
		t.Fatal("missing applied delivery")
	}
	next := &types.ChangePlan{ID: "follow", Status: types.PlanStatusNoChangeRequired, PersistenceKind: types.PlanPersistenceProofProbeOnly,
		WorktreePath: p.WorktreePath, TargetPaths: []string{"value.py"}, WriteAnalysisIR: f.ir,
		VerificationProbes:          []types.VerificationProbe{{ID: "new", Language: "python", WorkingDir: ".", Code: "from value import increment\nassert increment(2)==3", ChangedSymbolRefs: []string{"path:value.py"}}},
		CumulativeVerificationScope: &types.CumulativeVerificationScope{SourcePlanIDs: []string{p.ID}, AppliedSources: []types.VerificationDeliverySnapshot{d}, TargetPaths: []string{"value.py"}, VerificationProbes: p.VerificationProbes}}
	run.ActiveBatchID = "proof"
	run.Batches = append(run.Batches, types.WriteWorkflowBatch{ID: "proof", PlanID: next.ID, ExecutionMode: types.WriteWorkflowBatchExecutionVerifyOnly, Purpose: "verification_proof_followup", DependsOn: []string{previous}})
	run.ProgressLedger = append(run.ProgressLedger, types.WriteWorkflowProgress{Stage: string(types.StageWriteController), Status: "progress", BatchID: previous, FollowupBatchID: "proof", ReasonCode: "verification_proof_probe_plan_requested"})
	ctx.Mutable.SetWriteWorkflowRun(run)
	ctx.Mutable.SetChangePlan(next)
	final := verify("unverified")
	seen := map[string]bool{}
	for _, cmd := range final.ExecutedCommands {
		if e := cmd.ProbeExecution; e != nil && e.TargetExecution != nil {
			seen[e.TargetExecution.ProbeID] = true
			switch e.TargetExecution.ProbeID {
			case "first":
				if cmd.ReviewedProbeReportID != run.Batches[0].VerifyRef || e.TargetExecution.PlanID != p.ID {
					t.Error("inherited process rerun")
				}
			case "new":
				if cmd.ReviewedProbeReportID != "" || e.TargetExecution.PlanID != next.ID {
					t.Error("fresh probe not executed")
				}
			}
		}
	}
	if !seen["first"] || !seen["new"] {
		t.Fatalf("missing process %v", seen)
	}
	h := o.callerHistory(run, next)
	if got := types.RenderWorkflowCallerObservations(next, final, h, true); !strings.Contains(got, "previous(-5) = -6") {
		t.Fatalf("history: %s", got)
	}
	run.Batches[1].Attempts[len(run.Batches[1].Attempts)-1].ReportID = ""
	if got := types.RenderWorkflowCallerObservations(next, final, o.callerHistory(run, next), true); !strings.Contains(got, "无法核实") {
		t.Fatalf("missing history promoted: %s", got)
	}
}
