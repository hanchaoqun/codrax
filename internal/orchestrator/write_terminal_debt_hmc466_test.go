package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Read the frozen §465 B final ledger directly, never recompute it from a
// newer proof engine or execute the archived checkout.
func TestHMC466TerminalPathArchive(t *testing.T) {
	dir := os.Getenv("CODRAX_HMC466_PLANS")
	if dir == "" {
		t.Skip("requires §465 B original plans and final report")
	}
	read := func(file string, v any) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, v); err != nil {
			t.Fatal(err)
		}
	}
	const source, follow = "plan-1798707382313066000-88077", "plan-1798707564739551000-88077"
	plans := map[string]*types.ChangePlan{source: {}, follow: {}}
	for id, p := range plans {
		read(id+".json", p)
	}
	var final types.WriteFinalReport
	read(follow+".final.json", &final)
	if final.Plan.ID != follow || !types.IsPersistedProofProbeOnlyPlan(plans[follow]) {
		t.Fatal("expected the original probe-only follow-up")
	}
	origins := map[string]int{}
	for _, item := range final.ProofLedger.Obligations {
		if item.Kind == "changed_symbol" && item.Symbol == "path:packages/widget/widget.py" &&
			item.Status == types.VerificationProofLedgerItemMissing && item.ReasonCode == "verification_probe_target_execution_unobserved" {
			origins[item.ReportPlanID]++
		}
	}
	if len(origins) != 2 || origins[source] != 1 || origins[follow] != 1 {
		t.Fatalf("expected two unresolved original report records, got %v", origins)
	}
	before, _ := json.Marshal(final.ProofLedger)
	got := renderMissingContracts(final.ProofLedger, plans, true)
	for _, want := range []string{"decrement 应满足", "packages/widget/widget.py:1 · increment",
		"文件内变更代码的执行覆盖：packages/widget/widget.py", "原验证与追加验证"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("missing or repeated %q: %s", want, got)
		}
	}
	if strings.Count(got, "    ") != 3 || strings.Contains(got, "plan-") {
		t.Errorf("expected three reader-facing rows: %s", got)
	}
	after, _ := json.Marshal(final.ProofLedger)
	if string(before) != string(after) {
		t.Fatal("terminal changed original proof")
	}
}

// Keep exercising the display join even if the upstream engine can now
// close both file obligations in the archived scenario.
func TestHMC466TerminalPathIdentity(t *testing.T) {
	const path = "src/value.py"
	fixture := func(t *testing.T) (*types.ChangePlan, *types.ChangePlan, types.VerificationProofLedger) {
		t.Helper()
		source, follow := verificationDeliverySource(), verificationDeliveryProof("check")
		source.Status, follow.Status = types.PlanStatusApplied, types.PlanStatusApplied
		source.WorktreePath, follow.WorktreePath = "/delivery", "/delivery"
		d, ok := types.VerificationDeliverySnapshotFromAppliedPlan(source)
		if !ok {
			t.Fatal("invalid source delivery")
		}
		follow.CumulativeVerificationScope = &types.CumulativeVerificationScope{
			SourcePlanIDs: []string{source.ID}, AppliedSources: []types.VerificationDeliverySnapshot{d}, TargetPaths: []string{path},
		}
		miss := types.VerificationProofLedgerItem{Kind: "changed_symbol", Symbol: "path:" + path,
			Status: types.VerificationProofLedgerItemMissing, ReasonCode: "verification_probe_target_execution_unobserved",
			Source: "verification_probe", Category: "probe_changed_symbol"}
		original, added := miss, miss
		original.ReportPlanID, added.ReportPlanID = source.ID, follow.ID
		return source, follow, types.VerificationProofLedger{Obligations: []types.VerificationProofLedgerItem{added, original}}
	}
	t.Run("follow_up_first_and_already_resolved", func(t *testing.T) {
		source, follow, ledger := fixture(t)
		plans := map[string]*types.ChangePlan{source.ID: source, follow.ID: follow}
		if got := renderMissingContracts(ledger, plans, false); strings.Count(got, path) != 1 || !strings.Contains(got, "original and follow-up checks") {
			t.Fatal(got)
		}
		ledger.Obligations[1].Status = types.VerificationProofLedgerItemCovered
		if got := renderMissingContracts(ledger, plans, false); strings.Count(got, path) != 1 || strings.Contains(got, "original") {
			t.Fatalf("already resolved source repeated or hid follow-up: %s", got)
		}
		ledger.Obligations[0].Status = types.VerificationProofLedgerItemCovered
		if got := renderMissingContracts(ledger, plans, false); got != "" {
			t.Fatalf("resolved coverage became debt: %s", got)
		}
	})
	t.Run("no_original_debt_and_shared_budget", func(t *testing.T) {
		source, follow, ledger := fixture(t)
		other := *follow
		other.ID = "another-check"
		ledger.Obligations[1].ReportPlanID = other.ID
		plans := map[string]*types.ChangePlan{source.ID: source, follow.ID: follow, other.ID: &other}
		for _, name := range []string{"First", "Second", "Third", "Fourth", "Fifth", "Sixth"} {
			ledger.Obligations = append(ledger.Obligations, types.VerificationProofLedgerItem{
				Kind: "changed_symbol", Status: types.VerificationProofLedgerItemMissing, PlanID: source.ID, Symbol: name,
			})
		}
		got := renderMissingContracts(ledger, plans, true)
		if strings.Count(got, path) != 1 || !strings.Contains(got, "多项追加验证") ||
			strings.Contains(got, "原验证") || !strings.HasSuffix(got, "… +1\n") {
			t.Fatalf("expected one retained follow-up group before limiting rows: %s", got)
		}
		delete(plans, source.ID)
		if got = renderMissingContracts(ledger, plans, true); strings.Count(got, path) != 2 {
			t.Fatalf("combined follow-ups without the applied source: %s", got)
		}
	})
	for _, tc := range []struct {
		name string
		edit func(*types.ChangePlan, *types.ChangePlan, []types.VerificationProofLedgerItem)
	}{
		{"new_revision", func(s, _ *types.ChangePlan, _ []types.VerificationProofLedgerItem) {
			s.AppliedCommitSHA = strings.Repeat("f", 40)
			s.PatchEffect.HeadRef = s.AppliedCommitSHA
		}},
		{"same_commit_different_patch", func(s, _ *types.ChangePlan, _ []types.VerificationProofLedgerItem) {
			s.PatchEffect.Files[0].Hunks[0].AddedLineTexts[0].Text = "different"
		}},
		{"other_worktree", func(_, p *types.ChangePlan, _ []types.VerificationProofLedgerItem) {
			p.WorktreePath = "/another-delivery"
		}},
		{"no_snapshot", func(_, p *types.ChangePlan, _ []types.VerificationProofLedgerItem) {
			p.CumulativeVerificationScope.AppliedSources = nil
		}},
		{"ambiguous_source", func(_, p *types.ChangePlan, _ []types.VerificationProofLedgerItem) {
			p.CumulativeVerificationScope.SourcePlanIDs = append(p.CumulativeVerificationScope.SourcePlanIDs, "another")
		}},
		{"target_not_applied", func(s, _ *types.ChangePlan, _ []types.VerificationProofLedgerItem) {
			s.AppliedPaths = nil
		}},
		{"different_role", func(_, _ *types.ChangePlan, rows []types.VerificationProofLedgerItem) {
			rows[0] = types.VerificationProofLedgerItem{Kind: "changed_file", Path: path, Status: rows[0].Status, PlanID: rows[0].ReportPlanID}
		}},
		{"symbols_not_paths", func(_, _ *types.ChangePlan, rows []types.VerificationProofLedgerItem) {
			for i := range rows {
				rows[i].Symbol, rows[i].Path = "Search", path
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p, ledger := fixture(t)
			tc.edit(s, p, ledger.Obligations)
			got := renderMissingContracts(ledger, map[string]*types.ChangePlan{s.ID: s, p.ID: p}, false)
			if strings.Count(got, path) != 2 || strings.Contains(got, "original and follow-up") {
				t.Fatalf("merged distinct coverage: %s", got)
			}
		})
	}
}
