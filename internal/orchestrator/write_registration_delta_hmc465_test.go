package orchestrator

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// The method proves the original increment contract. The only probe calls
// a different function and the delivery still needs additional verification.
func TestHMC465RegistrationDelta(t *testing.T) {
	for _, scenario := range []string{"plan", "skeleton", "retry", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			f := newControllerRegistrationSource(t, "slice-1", "def increment(value):\n    return value + 1\n\ndef previous(value):\n    return value - 1\n")
			o, p := f.o, f.source
			ctx, mu := o.busCtx, o.busCtx.Mutable
			ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
			p.BehaviorContracts[0].EvidenceRef = "test_value.py:4"
			observation := types.ProjectTestObservation{ID: "first", TestPath: "test_value.py", AssertionSuite: "ValueTest", AssertionID: "test_increment", ContractRefs: []string{"increment-result"}}
			p.ProjectTestObservations = []types.ProjectTestObservation{observation}
			probe := types.VerificationProbe{ID: "caller", Language: "python", WorkingDir: ".", Code: "from value import previous\nresult=previous(12)", ChangedSymbolRefs: []string{"path:value.py"}}
			p.VerificationProbes = []types.VerificationProbe{probe}
			f.ir.Request.BehaviorContracts = p.BehaviorContracts
			f.ir.Request.Constraints = []types.WriteConstraint{{Kind: types.WriteConstraintRunExistingTest, Target: "test_value.py"}}
			p.WriteAnalysisIR = f.ir
			mu.SetWriteAnalysisIR(f.ir)
			mu.SetChangePlan(p)
			if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
				t.Fatal(err)
			}
			run := mu.WriteWorkflowRun()
			run.Batches, run.ProgressLedger = run.Batches[:1], nil
			run.ActiveBatchID = run.Batches[0].ID
			run.Batches[0].Attempts[0].ArtifactRef = f.head
			mu.SetWriteWorkflowRun(run)
			mu.ResetChangeReport()
			source := runReview404(t, o)
			o.recordWorkflowVerification(run, source, "passed", "tests_passed", true)
			mu.SetWriteWorkflowRun(run)
			passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
			if ok, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, source, passed); !ok || err != nil {
				t.Fatalf("missing cumulative review: %v", err)
			}
			mu.ResetChangeReport()
			review := runReview404(t, o)

			if !types.NativeAssertionReviewRefs(p, review)["increment-result"] {
				t.Fatal("expected proven method")
			}
			o.recordWorkflowVerification(run, review, "unverified", "verification_proof_incomplete", true)
			updateWorkflowRunBatchStatus(run, run.ActiveBatchID, types.WriteWorkflowBatchComplete)
			mu.SetWriteWorkflowRun(run)
			d := o.normalizeControllerTypedStateDecision(writeflow.WriteWorkflowDecision{Action: writeflow.ActionFinish}, run)
			if d.Action != writeflow.ActionExploreCode || d.Batch == nil {
				t.Fatal("lost read-only registration opportunity")
			}
			next, err := writeflow.ApplyWorkflowDecisionToRun(*run, d)
			if err != nil {
				t.Fatal(err)
			}
			updateWorkflowRunBatchStatus(&next, next.ActiveBatchID, types.WriteWorkflowBatchReadyToPlan)
			if scenario == "stale" {
				next.Batches[1].VerifyRef = next.Batches[0].VerifyRef
			}
			mu.SetWriteWorkflowRun(&next)

			if scenario == "retry" {
				mu.ResetChangeReport()
				mu.SetChangePlan(nil)
				o.prepareNativeTestRegistration(nil)
			} else {
				o.prepareNativeTestRegistration(p)
			}
			if g := mu.NativeTestRegistrationAuthorization(); g == nil || g.AssertionRepairOnly() {
				t.Fatal("expected incremental choices")
			}
			o.prepareControllerPlanningState()
			ctx.PipelineStage = types.StagePlan
			read := controllerRegistrationTool(t, ctx, (&tool.ReadFile{}).Execute, map[string]any{"path": "test_value.py"})
			gen := mu.BeginDispatchRepositoryFileRead()
			msg := mu.BindDispatchRepositoryReadMessage(gen, "read-test", read)
			if !mu.RecordDispatchRepositoryReadDelivery(gen, []types.DispatchRepositoryReadMessageReceipt{msg}) {
				t.Fatal("missing delivered read")
			}

			observation.ID, observation.AssertionSuite = "renamed", "test_value.ValueTest"
			raw, _ := json.Marshal(map[string]any{"summary": "Register existing assertion", "changes": []any{}, "project_test_observations": []types.ProjectTestObservation{observation}})
			emit := (&tool.EmitChangePlan{}).Execute
			if scenario == "skeleton" {
				choices := mu.NativeTestRegistrationIdentityChoices(ctx.RepoRoot)
				if len(choices) != 1 {
					t.Fatal("missing method selector")
				}
				raw, _ = json.Marshal(map[string]any{"summary": "Use current selector", "changes": []any{}, "project_test_observations": []any{
					map[string]any{"id": observation.ID, "test_path": observation.TestPath, "assertion_ref": choices[0].Ref, "contract_refs": observation.ContractRefs},
				}})
				emit = (&tool.EmitPlanSkeleton{}).Execute
			}
			if scenario != "stale" {
				a := &types.AgentContext{Mutable: mu, RepoRoot: ctx.RepoRoot, Mode: ctx.Mode, Stage: ctx.PipelineStage}
				for _, schema := range []json.RawMessage{(&tool.EmitChangePlan{}).ParametersFor(a), (&tool.EmitPlanSkeleton{}).ParametersFor(a)} {
					if !strings.Contains(string(schema), "only new, directly checked") ||
						!strings.Contains(mu.NativeTestRegistrationAuthorization().ReviewedMethodCoverage(), "test_increment") {
						t.Fatal("missing incremental registration guidance")
					}
				}
			}
			out, err := emit(ctx, raw)
			if scenario == "stale" {
				if err != nil || !out.Success {
					t.Fatalf("stale report suppressed registration: %v %s", err, out.Summary)
				}
				return
			}
			if err != nil || out.Success || !strings.Contains(out.Summary, "increment-result") || !strings.Contains(out.Summary, "test_increment") {
				t.Fatalf("repeated method and contract: success=%v err=%v %.260s", out.Success, err, out.Summary)
			}
			probe.ID, probe.Code = "missing", "from value import increment\nassert increment(8)==9"
			controllerRegistrationTool(t, ctx, emit, map[string]any{"summary": "Check remaining target", "changes": []any{}, "verification_probes": []types.VerificationProbe{probe}})
			if !types.IsPersistedProofProbeOnlyPlan(mu.ChangePlan()) {
				t.Fatal("expected probe-only plan")
			}
		})
	}
}
