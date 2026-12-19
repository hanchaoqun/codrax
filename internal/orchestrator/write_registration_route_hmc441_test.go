package orchestrator

import (
	"encoding/json"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// A real source verification and review have both exercised the owner. A
// misdeclared native method and an unrelated caller assertion remain open.
func issuedRegistrationRoute441(t *testing.T, scenario string) controllerRegistrationFixture {
	t.Helper()
	f := newControllerRegistrationFixtureForDelivery(t, "slice-1")
	o, p := f.o, f.source
	ctx := o.busCtx
	ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
	p.BehaviorContracts[0].EvidenceRef = "test_value.py:4"
	p.BehaviorContracts = append(p.BehaviorContracts, types.WriteBehaviorContract{
		ID: "caller", Kind: types.WriteBehaviorObservable, Required: true, Operator: types.WriteBehaviorOpReturns, Expected: "-4", Source: "write_analyzer",
	})
	p.ProjectTestObservations = []types.ProjectTestObservation{{
		ID: "wrong", TestPath: "test_value.py", AssertionSuite: "test_value.ValueTest",
		AssertionID: "test_value.ValueTest.test_increment", ContractRefs: []string{"increment-result"},
	}}
	code := "from value import increment\nassert increment(-5) == -4"
	if scenario == "missing-owner" {
		code = "from value import increment\nassert callable(increment)"
	}
	p.VerificationProbes = []types.VerificationProbe{{ID: "caller", Language: "python", Code: code, ContractRefs: []string{"caller"}, ChangedSymbolRefs: []string{"path:value.py"}}}
	if scenario == "display" {
		p.VerificationProbes[0].Code = "from value import increment\nresult = increment(-5)\nassert result == -4\nprint(result)"
		p.VerificationProbes[0].ExpectedStdout = []string{"-4"}
	}
	if scenario == "unbound" {
		// Execution of the same path cannot assign an unrelated requirement
		// to this probe or the existing test declaration.
		p.VerificationProbes[0].ContractRefs = nil
	}
	f.ir.Request.BehaviorContracts = p.BehaviorContracts
	mu := ctx.Mutable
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
	if got := types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], review).Paths; (len(got) == 0) != (scenario == "missing-owner") {
		t.Fatalf("unexpected owner execution: %v", got)
	}
	if out := reconcileProofFollowupVerifyOutcome(run, p, review, passed); out.Kind != writeflow.VerifyOutcomeVerificationIncomplete {
		t.Fatalf("fixture lost assertion debt: %v", out)
	}
	o.recordWorkflowVerification(run, review, "unverified", "verification_proof_incomplete", true)
	updateWorkflowRunBatchStatus(run, run.ActiveBatchID, types.WriteWorkflowBatchComplete)
	mu.SetWriteWorkflowRun(run)
	d := o.normalizeControllerTypedStateDecision(writeflow.WriteWorkflowDecision{Action: writeflow.ActionFinish}, run)
	if d.Action != writeflow.ActionExploreCode || d.Batch == nil {
		t.Fatalf("missing natural proof route: %s", d.Action)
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
	return f
}

func registrationRoute441(t *testing.T, scenario string) controllerRegistrationFixture {
	t.Helper()
	f := issuedRegistrationRoute441(t, scenario)
	o := f.o
	ctx, mu := o.busCtx, o.busCtx.Mutable
	o.prepareNativeTestRegistration(f.source)
	if mu.NativeTestRegistrationAuthorization() == nil || len(mu.NativeTestRegistrationIdentityChoices(ctx.RepoRoot)) != 1 {
		t.Fatal("missing native registration capability")
	}
	o.prepareControllerPlanningState()
	ctx.PipelineStage = types.StagePlan
	return f
}

func TestHMC441RegistrationRoutes(t *testing.T) {
	for _, scenario := range []string{"assertions", "missing-owner", "stale", "unbound"} {
		t.Run(scenario, func(t *testing.T) {
			f := registrationRoute441(t, scenario)
			ctx := f.o.busCtx
			probe := types.VerificationProbe{ID: "new", Language: "python", Code: "from value import increment\nassert increment(4) == 5", ChangedSymbolRefs: []string{"path:value.py"}, ContractRefs: []string{"caller"}}
			params, _ := json.Marshal(map[string]any{"request": "verify", "summary": "Check applied behavior", "changes": []any{}, "verification_probes": []types.VerificationProbe{probe}})
			for _, emit := range []func(*types.BusContext, json.RawMessage) (types.ToolResult, error){(&tool.EmitChangePlan{}).Execute, (&tool.EmitPlanSkeleton{}).Execute} {
				r, err := emit(ctx, params)
				if err != nil || r.Success != (scenario != "assertions") {
					t.Errorf("%s wrong admission: %v %s", r.ToolName, err, r.Summary)
				}
				ctx.Mutable.ResetChangePlan()
			}
			if scenario != "assertions" {
				return
			}
			raw, _ := json.Marshal(map[string]any{"dry_run": true, "verification_probe": probe})
			if r, err := (&tool.RunTests{}).Execute(ctx, raw); err != nil || r.Success || len(ctx.Mutable.PlanStageProbeReports()) != 0 {
				t.Errorf("dry-run bypassed registration: %v %s", err, r.Summary)
			}
			mu := ctx.Mutable
			observation := types.ProjectTestObservation{ID: "fixed", TestPath: "test_value.py", AssertionSuite: "test_value.ValueTest", AssertionID: "test_increment", ContractRefs: []string{"increment-result"}}
			register := func(obs types.ProjectTestObservation) bool {
				p, _ := json.Marshal(map[string]any{"summary": "Reference existing assertion", "changes": []any{}, "project_test_observations": []types.ProjectTestObservation{obs}})
				r, err := (&tool.EmitChangePlan{}).Execute(ctx, p)
				if err != nil {
					t.Fatal(err)
				}
				if !r.Success {
					t.Log(r.Summary)
				}
				return r.Success
			}
			if register(observation) {
				t.Fatal("registration bypassed full read")
			}
			read := controllerRegistrationTool(t, ctx, (&tool.ReadFile{}).Execute, map[string]any{"path": "test_value.py"})
			gen := mu.BeginDispatchRepositoryFileRead()
			msg := mu.BindDispatchRepositoryReadMessage(gen, "read-test", read)
			if !mu.RecordDispatchRepositoryReadDelivery(gen, []types.DispatchRepositoryReadMessageReceipt{msg}) {
				t.Fatal("missing delivered read")
			}
			bad := observation
			bad.ContractRefs = []string{"caller"}
			if register(bad) || !register(observation) {
				t.Fatal("wrong restricted registration authority")
			}
			mu.RevokeNativeTestRegistrationAuthorization()
			plan, run := mu.ChangePlan(), mu.WriteWorkflowRun()
			f.o.stampWorkflowPlanForActiveBatch(plan, run)
			updateWorkflowRunBatchPlan(run, run.ActiveBatchID, plan, f.source)
			f.o.stampCumulativeVerificationScope(plan, run, f.source)
			updateWorkflowRunBatchStatus(run, run.ActiveBatchID, types.WriteWorkflowBatchPlanned)
			promoteActiveProofProbeOnlyBatchToVerifyOnly(run)
			mu.SetWriteWorkflowRun(run)
			fresh := runReview404(t, f.o)
			if len(types.ChangePlanVerificationProbes(plan)) != 0 || len(fresh.ExistingTestExecutions) != 1 ||
				!types.BehaviorContractRefHasVerificationWitness(plan, fresh, "increment-result") ||
				types.BehaviorContractRefHasVerificationWitness(plan, fresh, "caller") {
				t.Fatal("registration did not isolate native assertion debt")
			}
		})
	}
}
