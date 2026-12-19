package orchestrator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC445TerminalProbeOutputAfterRegistration(t *testing.T) {
	f := registrationRoute441(t, "display")
	o, mu := f.o, f.o.busCtx.Mutable
	read := controllerRegistrationTool(t, o.busCtx, (&tool.ReadFile{}).Execute, map[string]any{"path": "test_value.py"})
	gen := mu.BeginDispatchRepositoryFileRead()
	msg := mu.BindDispatchRepositoryReadMessage(gen, "read", read)
	if !mu.RecordDispatchRepositoryReadDelivery(gen, []types.DispatchRepositoryReadMessageReceipt{msg}) {
		t.Fatal("missing read delivery")
	}
	controllerRegistrationTool(t, o.busCtx, (&tool.EmitChangePlan{}).Execute, map[string]any{
		"summary": "Register existing assertion", "changes": []any{},
		"project_test_observations": []types.ProjectTestObservation{{ID: "fixed", TestPath: "test_value.py", AssertionSuite: "test_value.ValueTest", AssertionID: "test_increment", ContractRefs: []string{"increment-result"}}},
	})
	mu.RevokeNativeTestRegistrationAuthorization()
	p, run := mu.ChangePlan(), mu.WriteWorkflowRun()
	o.stampWorkflowPlanForActiveBatch(p, run)
	updateWorkflowRunBatchPlan(run, run.ActiveBatchID, p, f.source)
	o.stampCumulativeVerificationScope(p, run, f.source)
	updateWorkflowRunBatchStatus(run, run.ActiveBatchID, types.WriteWorkflowBatchPlanned)
	promoteActiveProofProbeOnlyBatchToVerifyOnly(run)
	mu.SetWriteWorkflowRun(run)
	r := runReview404(t, o)
	if types.BehaviorContractRefHasVerificationWitness(p, r, "caller") {
		t.Fatal("registration invented a caller assertion")
	}
	run = mu.WriteWorkflowRun()
	o.recordWorkflowVerification(run, r, "unverified", "verification_proof_incomplete", true)
	updateWorkflowRunBatchStatus(run, run.ActiveBatchID, types.WriteWorkflowBatchComplete)
	run.Status = types.WriteWorkflowRunComplete
	run.Completion = &types.WriteWorkflowCompletion{Verdict: types.WriteWorkflowCompletionUnverified}
	mu.SetWriteWorkflowRun(run)
	render := func() string {
		mu.SetResult("")
		o.publishWriteWorkflowCompletionResult(*run, "done")
		return mu.Result()
	}
	o.busCtx.Language = "en"
	if got := render(); strings.Count(got, `stdout="-4\n"`) != 1 || !strings.Contains(got, "unverified") || !strings.Contains(got, "not a return") {
		t.Fatalf("lost original stdout or overclaimed: %s", got)
	}
	o.busCtx.Language = "zh"
	if got := render(); strings.Count(got, `标准输出="-4\n"`) != 1 || !strings.Contains(got, "未完全验证") {
		t.Fatalf("missing localized observation: %s", got)
	}
	for i := range run.Batches {
		before := run.Batches[i].VerifyRef
		run.Batches[i].VerifyRef = strings.Repeat("f", 64)
		if (i == 0 || i == len(run.Batches)-1) && strings.Contains(render(), "-4") {
			t.Errorf("accepted stale selection %d", i)
		}
		run.Batches[i].VerifyRef = before
	}
	other := types.CloneWriteWorkflowRun(*run)
	other.RunID += "-different"
	if output := o.terminalProbeOutput(&other, true); output != "" {
		t.Fatalf("output crossed workflow: %s", output)
	}
	if err := os.WriteFile(filepath.Join(o.busCtx.RepoRoot, "value.py"), []byte("def increment(v): return v\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := render(); strings.Contains(got, "-4") {
		t.Fatal("source changed but earlier output was still displayed")
	}
}
