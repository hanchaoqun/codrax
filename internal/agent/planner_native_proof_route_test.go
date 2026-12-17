package agent

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Capture the actual request after an unmatched declaration. The source
// invocation, not the old declaration, owns both visible identity strings.
func TestPlannerMixedProofRoutesNativeIdentityAndIndependentProcess(t *testing.T) {
	source, _ := nativeIdentityPublicRun(t, "test_other", false)
	report := source.Mutable.ChangeReport()
	// Controller grant fixture only; the assertion and exact selector must
	// both come from the real native invocation above.
	sha := strings.Repeat("a", 40)
	delivery := types.VerificationDeliverySnapshot{SourcePlanID: report.PlanID, AppliedCommitSHA: sha,
		PatchEffect: &types.PatchEffectRecord{PlanID: report.PlanID, RecordID: "dispatch-fixture", Source: "applied_commit", HeadRef: sha, DiffFingerprint: strings.Repeat("b", 64)}}
	root, err := filepath.EvalSymlinks(source.RepoRoot)
	if err != nil {
		t.Fatal(err)
	}
	const assertion = "impact_obligation=a kind=behavior_contract contract_ref=increment verification_probe_required=true source=verification_proof_ledger"
	const independent = "impact_obligation=b kind=behavior_contract contract_ref=out verification_probe_required=true source=verification_proof_ledger"
	const target = "impact_obligation=c kind=changed_symbol symbol=increment verification_probe_required=true"
	mu := currentBatchPromptFixture()
	run := mu.WriteWorkflowRun()
	run.ProgressLedger = []types.WriteWorkflowProgress{{BatchID: "batch-1", ReasonCode: "verification_proof_followup_requested"}}
	run.Batches[1].SuccessCriteria = []string{assertion, independent, target}
	mu.SetWriteWorkflowRun(run)
	contracts := []types.WriteBehaviorContract{
		{ID: "increment", Kind: types.WriteBehaviorObservable, Required: true},
		{ID: "out", Kind: types.WriteBehaviorStdout, Required: true, CommandObservation: &types.WriteCommandObservation{
			WorkingDir: "packages/widget", Argv: []string{"other"}, Channel: types.WriteCommandStdout,
		}},
	}
	if err := mu.AuthorizeNativeTestRegistration(root, delivery, contracts, []string{"packages/widget/widget.py"}); err != nil {
		t.Fatal(err)
	}
	mu.InstallNativeTestRegistrationIdentity(mu.NativeTestRegistrationAuthorization().ID, report)
	bus := &types.BusContext{Mutable: mu, RepoRoot: root, WorkDir: t.TempDir(), Mode: types.ModeApply}
	registry := tool.NewRegistry()
	tool.RegisterDefaults(registry)
	capture := &traceTeachingCaptureLLM{stop: errors.New("capture only")}
	before := b1122JSON(t, []any{run, report})
	planner := NewPlannerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1})
	_, err = planner.Execute(ctxbuilder.BuildAgentContext(bus, types.AgentPlanner, types.StagePlan), traceTeachingSkill(t, "change-plan-skill"))
	if !errors.Is(err, capture.stop) || capture.calls != 1 {
		t.Fatalf("planner request missing: %v", err)
	}
	var b strings.Builder
	for _, row := range capture.messages {
		b.WriteString(row.Content)
	}
	for _, required := range []string{
		`"assertion_suite":"python/unittest@packages/widget::tests.test_widget.IncrementTest"`,
		`"assertion_id":"python/unittest@packages/widget::test_increment"`,
		`read_candidates=["packages/widget/tests/test_widget.py"]`,
		"contract_ref=increment fresh_verification_evidence_required=true",
		"contract_ref=out independent_command_receipt_required=true",
		target,
	} {
		if !strings.Contains(b.String(), required) {
			t.Errorf("planner omitted %s", required)
		}
	}
	if strings.Contains(b.String(), "contract_ref=out fresh_verification_evidence_required=true") ||
		strings.Contains(b.String(), independent) || strings.Contains(b.String(), assertion) {
		t.Error("mixed obligations directed to the wrong proof source")
	}
	if !bytes.Equal(before, b1122JSON(t, []any{mu.WriteWorkflowRun(), report})) || mu.ChangePlan() != nil ||
		mu.ChangeReport() != nil || mu.NativeTestRegistrationExecutionAuthorized(source.Mutable.ChangePlan(), root) {
		t.Fatal("planner display changed durable proof or authorization")
	}
}
