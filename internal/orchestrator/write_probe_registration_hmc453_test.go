package orchestrator

import (
	"encoding/json"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// No native method was declared on the source plan. The review has a
// physical execution, not an assertion. Keep the registration opportunity.
func TestHMC453ReviewedProbeRegistration(t *testing.T) {
	for _, scenario := range []string{"executed", "unbound", "source", "stale", "no-anchor", "outside-method", "mixed", "disjoint", "open-range", "closed-range"} {
		t.Run(scenario, func(t *testing.T) {
			f := newControllerRegistrationFixtureForDelivery(t, "slice-1")
			o, p := f.o, f.source
			ctx, mu := o.busCtx, o.busCtx.Mutable
			ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
			p.BehaviorContracts[0].EvidenceRef = "test_value.py:4"
			probe := types.VerificationProbe{ID: "caller", Language: "python", Code: "from value import increment\nassert increment(4) == 5",
				ContractRefs: []string{"increment-result"}, ChangedSymbolRefs: []string{"path:value.py"}}
			switch scenario {
			case "unbound":
				probe.ContractRefs = nil
			case "source":
				p.BehaviorContracts[0].Kind = types.WriteBehaviorFileLayout
				p.BehaviorContracts[0].EvidenceRef = "value.py:2"
			case "no-anchor":
				p.BehaviorContracts[0].EvidenceRef = ""
			case "outside-method":
				p.BehaviorContracts[0].EvidenceRef = "test_value.py:1"
			case "disjoint":
				p.BehaviorContracts[0].EvidenceRef = "test_value.py:4,1"
			case "open-range":
				p.BehaviorContracts[0].EvidenceRef = "test_value.py:4-"
			case "closed-range":
				p.BehaviorContracts[0].EvidenceRef = "test_value.py:4-4"
			case "mixed":
				other := p.BehaviorContracts[0]
				other.ID, other.EvidenceRef = "other-result", ""
				p.BehaviorContracts = append(p.BehaviorContracts, other)
				probe.ContractRefs = append(probe.ContractRefs, other.ID)
			}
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
			checkReviewedProbe449(t, f, source, review)
			if len(review.ExistingTestExecutions) != 1 || len(review.ExistingTestExecutions[0].AssertionSourceRanges) != 1 {
				t.Fatal("expected an actual unittest method execution")
			}
			if out := reconcileProofFollowupVerifyOutcome(run, p, review, passed); out.Kind != writeflow.VerifyOutcomeVerificationIncomplete {
				t.Fatalf("expected outstanding assertion: %v", out)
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
			o.prepareNativeTestRegistration(p)
			if mu.NativeTestRegistrationAuthorization() == nil || types.BehaviorContractRefHasVerificationWitness(p, review, "increment-result") {
				t.Fatal("missing registration grant or invented assertion")
			}
			o.prepareControllerPlanningState()
			ctx.PipelineStage = types.StagePlan
			params, _ := json.Marshal(map[string]any{"request": "verify", "summary": "Check applied behavior", "changes": []any{}, "verification_probes": []types.VerificationProbe{probe}})
			r, err := (&tool.EmitChangePlan{}).Execute(ctx, params)
			registrationOnly := scenario == "executed" || scenario == "closed-range"
			if err != nil || r.Success == registrationOnly {
				t.Fatalf("incorrect probe admission: success=%v err=%v %s", r.Success, err, r.Summary)
			}
			if !registrationOnly {
				return
			}
			read := controllerRegistrationTool(t, ctx, (&tool.ReadFile{}).Execute, map[string]any{"path": "test_value.py"})
			gen := mu.BeginDispatchRepositoryFileRead()
			msg := mu.BindDispatchRepositoryReadMessage(gen, "read-test", read)
			if !mu.RecordDispatchRepositoryReadDelivery(gen, []types.DispatchRepositoryReadMessageReceipt{msg}) {
				t.Fatal("missing delivered read")
			}
			observation := types.ProjectTestObservation{ID: "existing", TestPath: "test_value.py", AssertionSuite: "test_value.ValueTest", AssertionID: "test_increment", ContractRefs: []string{"increment-result"}}
			controllerRegistrationTool(t, ctx, (&tool.EmitChangePlan{}).Execute, map[string]any{"summary": "Register existing assertion", "changes": []any{}, "project_test_observations": []types.ProjectTestObservation{observation}})
			plan, current := mu.ChangePlan(), mu.WriteWorkflowRun()
			if !types.IsPersistedNativeTestRegistrationPlan(plan) {
				t.Fatal("registration unavailable after rejecting redundant probe")
			}
			mu.RevokeNativeTestRegistrationAuthorization()
			o.stampWorkflowPlanForActiveBatch(plan, current)
			updateWorkflowRunBatchPlan(current, current.ActiveBatchID, plan, p)
			o.stampCumulativeVerificationScope(plan, current, p)
			updateWorkflowRunBatchStatus(current, current.ActiveBatchID, types.WriteWorkflowBatchPlanned)
			promoteActiveProofProbeOnlyBatchToVerifyOnly(current)
			mu.SetWriteWorkflowRun(current)
			fresh := runReview404(t, o)
			if len(types.ChangePlanVerificationProbes(plan)) != 0 || len(fresh.ExistingTestExecutions) != 1 ||
				!types.BehaviorContractRefHasVerificationWitness(plan, fresh, "increment-result") {
				t.Fatal("expected only fresh registered method evidence")
			}
		})
	}
}
