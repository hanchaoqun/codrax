package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC461TerminalDebt(t *testing.T) {
	mu := types.NewMutableState("test")
	o := &Orchestrator{busCtx: &types.BusContext{Mutable: mu, Mode: types.ModeApply, Language: "zh", WorkDir: t.TempDir()}}
	p := &types.ChangePlan{ID: "shape", BehaviorContracts: []types.WriteBehaviorContract{{ID: "debt", Kind: types.WriteBehaviorInvariant, Required: true, Subject: "storage.py", Expected: "两个实现彼此独立"}, {ID: "ignored", Subject: "not-required", Required: false}}}
	r := &types.ChangeReport{PlanID: p.ID, Passed: true, Channel: types.ChangeReportChannelPostApplyVerify}
	c := &types.WriteWorkflowCompletion{Verdict: types.WriteWorkflowCompletionUnverified, ReasonCode: "verification_proof_incomplete"}
	run := types.WriteWorkflowRun{RunID: "terminal", Status: types.WriteWorkflowRunComplete, Completion: c, ActiveBatchID: "finish", Batches: []types.WriteWorkflowBatch{{ID: "finish", PlanID: p.ID, Status: types.WriteWorkflowBatchComplete, Completion: c}}}
	mu.SetChangePlan(p)
	o.recordWorkflowVerification(&run, r, "unverified", "verification_proof_incomplete", false)
	mu.SetChangeReport(r)
	mu.SetWriteWorkflowRun(&run)
	o.publishWriteWorkflowCompletionResult(run, "done")
	if got := mu.Result(); strings.Count(got, "两个实现彼此独立") != 1 || strings.Contains(got, "not-required") {
		t.Fatal(got)
	}
	run.Batches[0].VerifyRef = ""
	if got := o.terminalMissingContracts(&run, true); got != "" {
		t.Fatal(got)
	}
}

func TestHMC461TerminalDebtArchive(t *testing.T) {
	root := os.Getenv("CODRAX_HMC461_PLANS")
	if root == "" {
		t.Skip("requires sealed §460 plan and final ledger")
	}
	read := func(name string, dst any) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			t.Fatal(err)
		}
	}
	plans := map[string]*types.ChangePlan{}
	for _, id := range []string{"plan-1798688188926637000-27813", "plan-1798688285480343000-27813"} {
		p := new(types.ChangePlan)
		read(id+".json", p)
		plans[id] = p
	}
	var f struct {
		Ledger types.VerificationProofLedger `json:"proof_ledger"`
	}
	read("plan-1798688285480343000-27813.final.json", &f)
	if text := renderMissingContracts(f.Ledger, plans, true); strings.Count(text, "不互相调用") != 1 || strings.Count(text, "    ") != 1 || strings.Contains(text, "bc_independent_impl") {
		t.Fatal(text)
	}
}

func TestHMC461TerminalDebtLiteral(t *testing.T) {
	c := types.WriteBehaviorContract{Operator: types.WriteBehaviorOpNotContains, Subject: "demo", Expected: "a  b\n", CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandStdout}}
	if got := missingContractLabel(c, true); !strings.Contains(got, "标准输出") || !strings.Contains(got, "不包含") || !strings.HasSuffix(got, c.Expected) {
		t.Fatal(got)
	}
	c.Operator, c.Expected = types.WriteBehaviorOpSatisfies, ""
	if !strings.Contains(missingContractLabel(c, true), "仅需实测") {
		t.Fatal("lost report-only role")
	}
}
