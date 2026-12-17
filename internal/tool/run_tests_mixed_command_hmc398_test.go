package tool

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Retain the earlier, wrong project-method registration while fixing the
// declaration through a read-only plan. Verify the controller's cumulative
// view, not just the two successful RunTests results.
func TestHMC398MixedCommandRegistration(t *testing.T) {
	ctx, src, _ := reviewedCommandFixture(t, commandBody396)
	ctx.WorkDir = t.TempDir()
	src.BehaviorContracts[0].Kind = types.WriteBehaviorStdout
	src.BehaviorContracts = append(src.BehaviorContracts, types.WriteBehaviorContract{ID: "increment-result", Kind: types.WriteBehaviorObservable, Polarity: types.WriteBehaviorPolarityExpected, Operator: types.WriteBehaviorOpEquals, Expected: "3", Required: true, Source: "write_analyzer"})
	src.ProjectTestObservations = []types.ProjectTestObservation{{ID: "old", TestPath: "test_widget.py", AssertionSuite: "test_widget.Tests", AssertionID: "Tests.test_value", ContractRefs: []string{"increment-result", types.WriteCommandStdout}}}
	src.VerificationProbes = []types.VerificationProbe{{ID: "execute", Language: "python", Code: "import widget\nassert widget.increment(2) == 3\n", ChangedSymbolRefs: []string{"path:widget.py"}, ContractRefs: []string{"increment-result", types.WriteCommandStdout}}}
	src.WriteAnalysisIR = &types.WriteAnalysisIR{Request: types.WriteRequestModel{Task: types.WriteTask{Kind: types.WriteTaskBugfix, Scope: types.ScopePackage, Summary: "increment adds one"}, BehaviorContracts: src.BehaviorContracts}}
	ctx.Mutable.SetWriteAnalysisIR(src.WriteAnalysisIR)
	ctx.Mutable.SetChangePlan(src)
	old := existingTestDeliveryPublicRun(t, ctx)
	if old.IndependentExecution == nil || !old.Passed {
		t.Fatal("no independent execution on the applied source")
	}
	initial := types.BuildVerificationProofLedger(src, old, nil)
	if initial.State == types.VerificationProofLedgerVerified || !slices.Contains(initial.ReasonCodes, types.VerificationProjectTestAssertionNotObservedReasonCode) {
		t.Fatalf("a command cannot fulfill the missing project method: %v", initial.ReasonCodes)
	}
	delivery, ok := types.VerificationDeliverySnapshotFromAppliedPlan(src)
	if !ok {
		t.Fatal("no applied delivery")
	}
	ctx.PipelineStage = types.StagePlan
	ctx.Mutable.SetWriteWorkflowRun(&types.WriteWorkflowRun{RunID: "proof-run", Status: types.WriteWorkflowRunInProgress, ActiveBatchID: "proof", Batches: []types.WriteWorkflowBatch{{ID: "proof", Purpose: "verification_proof_followup", ExecutionMode: types.WriteWorkflowBatchExecutionVerifyOnly}}})
	if err := ctx.Mutable.AuthorizeNativeTestRegistration(repositoryReadPhysicalIdentity(ctx.RepoRoot), delivery, src.BehaviorContracts, src.TargetPaths); err != nil {
		t.Fatal(err)
	}
	nativeRegistrationPublicRead(t, ctx, true, 100)
	if result := nativeRegistrationPublicEmit(t, ctx, "full", nativeRegistrationPublicPayload()); !result.Success {
		t.Fatal(result.Summary)
	}
	current := ctx.Mutable.ChangePlan()
	nativeRegistrationPublicAuthorizeExecution(t, ctx, delivery, src.BehaviorContracts)
	report := existingTestDeliveryPublicRun(t, ctx)
	if !types.IsPersistedNativeTestRegistrationPlan(current) || len(current.Changes) != 0 || len(report.ExistingTestExecutions) != 1 || !report.Passed || report.IndependentExecution == nil || report.IndependentExecution.InvocationID != old.IndependentExecution.InvocationID {
		t.Fatal("not a read-only followup over the original invocation", report.VerificationStatus)
	}
	history := []types.VerificationProofArtifact{{Plan: src, Report: old}}
	before, _ := json.Marshal(history)
	profile := types.BuildCumulativeVerificationProofProfile(current, report, history)
	ledger := types.BuildVerificationProofLedger(current, report, history)
	for _, reason := range []string{"verification_probe_missing_required_contract_ref", types.VerificationProjectTestAssertionNotObservedReasonCode} {
		if slices.Contains(profile.ReasonCodes, reason) || slices.Contains(ledger.ReasonCodes, reason) {
			t.Errorf("resolved contract still charged to another channel: %s", reason)
		}
	}
	if ledger.State != types.VerificationProofLedgerVerified || ledger.CoveredCount != ledger.ObligationCount {
		t.Errorf("outstanding at terminal: %v", ledger.ReasonCodes)
	}
	// A different generation cannot take credit for the historical invocation.
	stale := *report
	stale.IndependentExecution = nil
	control := types.BuildVerificationProofLedger(current, &stale, history)
	if control.State == types.VerificationProofLedgerVerified || control.CoveredCount == control.ObligationCount {
		t.Fatalf("missing current command receipt discharged by prior coverage: %+v", control.ReasonCodes)
	}
	after, _ := json.Marshal(history)
	if string(before) != string(after) {
		t.Error("history edited")
	}
}
