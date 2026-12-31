package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// §464 B: render the public final report's frozen ledger. A disposed worktree
// and another process's command cannot be re-attested by a terminal replay.
func TestHMC465TerminalArchive(t *testing.T) {
	dir := os.Getenv("CODRAX_HMC465_PLANS")
	if dir == "" {
		t.Skip("requires §464 B plans and immutable workflow reports")
	}
	var run types.WriteWorkflowRun
	raw, err := os.ReadFile(filepath.Join(dir, "workflows", "wf-1798705176070499000-65466.json"))
	if err != nil || json.Unmarshal(raw, &run) != nil || len(run.Batches) != 3 {
		t.Fatalf("invalid archived workflow: %v", err)
	}
	mu := types.NewMutableState("")
	o := &Orchestrator{busCtx: &types.BusContext{Mutable: mu, Language: "zh"}, reportDir: dir}
	b := &run.Batches[2]
	p := o.loadDurablePlanArtifact(b.PlanID)
	r, reason := o.loadWorkflowAttemptReport(latestBatchReportAttempt(*b, b.VerifyRef, b.PlanID))
	if !types.IsPersistedNativeTestRegistrationPlan(p) || r == nil {
		t.Fatalf("registration not selected: %s", reason)
	}
	mu.SetChangePlan(p)
	mu.SetChangeReport(r)
	mu.SetWriteWorkflowRun(&run)
	o.publishWriteWorkflowCompletionResult(run, "done")
	published := mu.Result()
	if !strings.Contains(published, "未完全验证") || !strings.Contains(published, "decrement(12) = 11") ||
		strings.Contains(published, "退出码=0") || o.terminalMissingContracts(&run, true) != "" {
		t.Fatalf("cross-process replay changed authority: %s", published)
	}
	if cmd := r.IndependentExecution; cmd == nil || cmd.ExitCode != 0 || string(cmd.Stdout) != "8\n" {
		t.Fatal("missing original command result")
	}
	var final types.WriteFinalReport
	raw, err = os.ReadFile(filepath.Join(dir, b.PlanID+".final.json"))
	if err != nil || json.Unmarshal(raw, &final) != nil || final.RunID != run.RunID || final.ActiveBatchID != b.ID ||
		len(final.Batches) != 3 || final.Batches[2].VerifyRef != b.VerifyRef {
		t.Fatalf("final report not bound to registration: %v", err)
	}
	source := o.loadDurablePlanArtifact(run.Batches[0].PlanID)
	if source == nil {
		t.Fatal("missing source plan")
	}
	got := renderMissingContracts(final.ProofLedger, map[string]*types.ChangePlan{source.ID: source, p.ID: p}, true)
	for _, want := range []string{
		"decrement 应满足",
		"变更符号的验证覆盖：packages/widget/widget.py:1 · increment",
		"文件内变更代码的执行覆盖：packages/widget/widget.py",
	} {
		if strings.Count(got, want) != 1 {
			t.Errorf("missing or duplicated %q in:\n%s", want, got)
		}
	}
	for _, raw := range []string{"python::", "path:", "dec_call_12", "verification_probe_", "changed_symbol"} {
		if strings.Contains(got, raw) {
			t.Errorf("internal token leaked %q", raw)
		}
	}
	b.VerifyRef = ""
	mu.SetWriteWorkflowRun(&run)
	if got := o.terminalMissingContracts(&run, true); got != "" {
		t.Fatalf("unselected report still disclosed: %s", got)
	}
}

// The normal immediate completion path must honour the selected attempt even
// when there is no missing behavior contract to introduce the coverage debt.
func TestHMC465SelectedTerminal(t *testing.T) {
	mu := types.NewMutableState("test")
	o := &Orchestrator{busCtx: &types.BusContext{Mutable: mu, Mode: types.ModeApply, Language: "en", WorkDir: t.TempDir()}}
	p := &types.ChangePlan{ID: "current", TargetPaths: []string{"index.go"},
		PatchReview: &types.PatchReviewRecord{Findings: []types.PatchReviewFinding{{
			Code: "changed_symbol_without_probe_coverage", Category: types.PatchReviewCategorySemanticCoverage,
			CoverageStatus: types.PatchReviewCoverageUnverified, ImpactKind: types.PatchReviewImpactKindChangedSymbol,
			Path: "index.go", EvidenceRef: "index.go:14", SubjectSymbol: "go::search::Index::Remove::1",
		}}}}
	r := &types.ChangeReport{PlanID: p.ID, Passed: true, Channel: types.ChangeReportChannelPostApplyVerify,
		VerificationConfidence: []types.VerificationConfidenceRecord{{
			Source: "verification_probe", Category: "probe_changed_symbol", Status: "missing",
			ReasonCode: "verification_probe_target_execution_unobserved", ChangedSymbolRefs: []string{"path:index.go"},
		}}}
	c := &types.WriteWorkflowCompletion{Verdict: types.WriteWorkflowCompletionUnverified, ReasonCode: "verification_proof_incomplete"}
	run := types.WriteWorkflowRun{RunID: "selected", Status: types.WriteWorkflowRunComplete, Completion: c, ActiveBatchID: "check",
		Batches: []types.WriteWorkflowBatch{{ID: "check", PlanID: p.ID, Status: types.WriteWorkflowBatchComplete, Completion: c}}}
	mu.SetChangePlan(p)
	o.recordWorkflowVerification(&run, r, "unverified", "verification_proof_incomplete", false)
	mu.SetChangeReport(r)
	mu.SetWriteWorkflowRun(&run)
	o.publishWriteWorkflowCompletionResult(run, "done")
	got := mu.Result()
	for _, want := range []string{"Final delivery status: unverified", "Verification coverage of changed symbol: index.go:14 · Index.Remove", "Execution coverage of changed code in file: index.go"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("missing or duplicated %q: %s", want, got)
		}
	}
	run.Completion = &types.WriteWorkflowCompletion{Verdict: types.WriteWorkflowCompletionVerified}
	if text := o.terminalMissingContracts(&run, false); text != "" {
		t.Fatalf("overrode verified verdict: %s", text)
	}
	run.Completion = c
	run.Batches[0].VerifyRef = ""
	if text := o.terminalMissingContracts(&run, false); text != "" {
		t.Fatalf("unselected target debt: %s", text)
	}
}

func TestHMC465TerminalCoverageBudgetAndIdentity(t *testing.T) {
	p := &types.ChangePlan{ID: "a", TargetPaths: []string{"a.go"}, CumulativeVerificationScope: &types.CumulativeVerificationScope{TargetPaths: []string{"b.go"}}}
	plans := map[string]*types.ChangePlan{p.ID: p}
	missing := types.VerificationProofLedgerItemMissing
	l := types.VerificationProofLedger{Obligations: []types.VerificationProofLedgerItem{
		{PlanID: p.ID, Kind: "changed_symbol", Status: missing, Symbol: "Open", Path: "a.go", EvidenceRef: "a.go:2"},
		{PlanID: p.ID, Kind: "changed_symbol", Status: types.VerificationProofLedgerItemUnverified, Symbol: "Open", Path: "a.go", EvidenceRef: "a.go:2", Source: "patch_review"},
		{PlanID: p.ID, Kind: "changed_symbol", Status: missing, Symbol: "Open", Path: "b.go", EvidenceRef: "unrelated.go:9"},
		{ReportPlanID: p.ID, Kind: "changed_symbol", Status: missing, Symbol: "path:b.go"},
		{PlanID: p.ID, Kind: "changed_file", Status: missing, Path: "b.go"},
		{PlanID: p.ID, Kind: "changed_symbol", Status: types.VerificationProofLedgerItemCovered, Symbol: "closed"},
		{PlanID: p.ID, Kind: "changed_symbol", Status: types.VerificationProofLedgerItemAdvisory, Symbol: "advice"},
		{PlanID: "old", ReportPlanID: p.ID, Kind: "changed_symbol", Status: missing, Symbol: "stale"},
		{PlanID: p.ID, Kind: "changed_symbol", Status: missing, Symbol: "path:a.go", Path: "b.go"},
		{PlanID: p.ID, Kind: "changed_symbol", Status: missing, Symbol: "path:outside.go"},
	}}
	got := renderMissingContracts(l, plans, true)
	if strings.Count(got, "    ") != 3 || !strings.Contains(got, "a.go:2 · Open") ||
		!strings.Contains(got, "b.go · Open") || !strings.Contains(got, "变更文件的验证覆盖：b.go") {
		t.Fatal(got)
	}
	for i := 0; i < 7; i++ {
		id := strconv.Itoa(i)
		p.BehaviorContracts = append(p.BehaviorContracts, types.WriteBehaviorContract{
			ID: id, Kind: types.WriteBehaviorInvariant, Required: true, Subject: "case" + id, Expected: strings.Repeat("测", 300),
		})
		l.Obligations = append(l.Obligations, types.VerificationProofLedgerItem{
			PlanID: p.ID, Kind: "behavior_contract", Status: missing, ContractRef: id,
		})
	}
	got = renderMissingContracts(l, plans, true)
	if strings.Count(got, "    ") != 7 || strings.Count(got, "case") != 4 || !strings.Contains(got, "… +4") ||
		!strings.Contains(got, "a.go:2 · Open") || !strings.Contains(got, "变更文件的验证覆盖：b.go") || strings.Contains(got, strings.Repeat("测", 201)) {
		t.Fatal(got)
	}
}
