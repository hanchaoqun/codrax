package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

func TestHMC464Caller(t *testing.T) {
	for _, phase := range []string{"emit", "dispatch"} {
		t.Run(phase, func(t *testing.T) {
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

			repeat := p.VerificationProbes[0]
			repeat.ID = "redeclared"
			repeat.Code = "from value import previous as prev\nprint(prev(-5))"
			repeat.ExpectedStdout = []string{"-6"}
			if phase == "emit" {
				b := &run.Batches[len(run.Batches)-1]
				b.PlanID, b.ExecutionMode = "", ""
				ctx.Mutable.SetWriteWorkflowRun(run)
				ctx.Mutable.SetChangePlan(p)
				ctx.Mutable.SetWriteAnalysisIR(f.ir)
				ctx.PipelineStage = types.StagePlan
				o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
					*steps++
					if got := tool.SpentProofCallers(ctx); len(got) != 1 || got[0].Symbol != "previous" {
						t.Fatalf("incorrect planner budget: %v", got)
					}
					params := map[string]any{"summary": "Check only remaining assertions", "changes": []any{}, "verification_probes": []types.VerificationProbe{repeat}}
					raw, _ := json.Marshal(params)
					out, err := (&tool.EmitChangePlan{}).Execute(ctx, raw)
					if err != nil || out.Success || !strings.Contains(out.Summary, "previous") {
						t.Fatalf("admitted repeated caller or missing repair: %v %.300s", err, out.Summary)
					}
					repeated := p.VerificationProbes[0]
					repeated.ExpectedStdout = []string{"-6"}
					params["verification_probes"] = []types.VerificationProbe{repeated}
					raw, _ = json.Marshal(params)
					out, err = (&tool.EmitPlanSkeleton{}).Execute(ctx, raw)
					if err != nil || out.Success || !strings.Contains(out.Summary, "previous") {
						t.Fatalf("skeleton did not identify identical call with new assertion: %v %.300s", err, out.Summary)
					}
					valid := next.VerificationProbes[0]
					valid.Code = "from value import previous, increment\n# previous(-5)\nlabel = 'previous(-5)'\nprevious = increment\nassert previous(2) == 3"
					params["verification_probes"] = []types.VerificationProbe{valid}
					controllerRegistrationTool(t, ctx, (&tool.EmitChangePlan{}).Execute, params)
					return &agent.StageOutput{}, nil
				}
				if err := o.runControllerPlanBatch(&writeflow.WriteBatchPlan{ID: "proof", Purpose: "verification_proof_followup"}, new(int)); err != nil {
					t.Fatal(err)
				}
				if tool.SpentProofCallers(ctx) != nil {
					t.Fatal("caller budget escaped controller turn")
				}
				return
			}
			next.VerificationProbes = append(next.VerificationProbes, repeat)
			ctx.Mutable.SetChangePlan(next)
			ctx.Mutable.ResetChangeReport()
			o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
				*steps++
				r, err := (&tool.RunTests{}).Execute(ctx, json.RawMessage("{}"))
				if err != nil || r.Success || !strings.Contains(r.Summary, "caller_observation_already_consumed") {
					t.Fatalf("expected incomplete receipt: %v %.240s", err, r.Summary)
				}
				return &agent.StageOutput{ToolResults: []types.ToolResult{r}}, nil
			}
			if err := o.runControllerVerifyBatch(new(int)); err != nil {
				t.Fatal(err)
			}
			report := ctx.Mutable.ChangeReport()
			if report == nil {
				t.Fatal("no report")
			}
			var reviewed, fresh bool
			for _, cmd := range report.ExecutedCommands {
				if e := cmd.ProbeExecution; e != nil && e.TargetExecution != nil {
					switch e.TargetExecution.ProbeID {
					case "redeclared":
						t.Fatal("redeclared probe launched a second process")
					case "first":
						reviewed = cmd.ReviewedProbeReportID == run.Batches[0].VerifyRef
					case "new":
						fresh = cmd.ReviewedProbeReportID == ""
					}
				}
			}
			if report.Passed || !reviewed || !fresh || report.FailureKind != types.FailureKindVerificationIncomplete || report.FailureReasonCode != "caller_observation_already_consumed" {
				t.Fatalf("passed=%v reviewed=%v fresh=%v: %.250s", report.Passed, reviewed, fresh, report.FailureSummary)
			}
		})
	}
}

// Replay only the producer and review selected before the offending draft.
// Reading receipts never executes archived code or treats a review as a call.
func TestHMC464CallerBeforeReauthoring(t *testing.T) {
	dir := os.Getenv("CODRAX_HMC464_PLANS")
	if dir == "" {
		t.Skip("requires prior sealed plans")
	}
	data, err := os.ReadFile(filepath.Join(dir, "workflows", "wf-1798702289812936000-67342.json"))
	var run types.WriteWorkflowRun
	if err != nil || json.Unmarshal(data, &run) != nil || len(run.Batches) != 3 {
		t.Fatal("missing original workflow", err)
	}
	o := &Orchestrator{busCtx: &types.BusContext{Mutable: types.NewMutableState("")}, reportDir: dir}
	source := o.loadDurablePlanArtifact(run.Batches[0].PlanID)
	if source == nil {
		t.Fatal("missing producer")
	}
	run.Batches[2].Attempts = nil
	h := o.callerHistory(&run, source)
	if h.Incomplete || len(h.Attempts) != 2 {
		t.Fatal("expected two bound attempts")
	}
	spent := types.SpentCallerObservations(source, h)
	if len(spent) != 1 || spent[0].Target != "packages/widget/widget.py::decrement(12)" {
		t.Fatalf("missing prior call: %v", spent)
	}
	if types.SpentCallerObservations(source, types.VerificationCallerHistory{}) != nil {
		t.Fatal("definition alone consumed caller budget")
	}
	h.Incomplete = true
	if len(types.SpentCallerObservations(source, h)) != 1 {
		t.Fatal("an unavailable report refunded an observed call")
	}
	if ledger := types.BuildVerificationProofLedgerWithCallers(source, h.Attempts[0].Report, nil, h); !hasCallerStatus(ledger, types.VerificationProofLedgerItemUnverified) {
		t.Fatal("budget became proof")
	}
}
