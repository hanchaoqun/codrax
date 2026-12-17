package orchestrator

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC404CommandReviewBoundaries(t *testing.T) {
	f, run, report := commandSource404(t, "exact")
	o := f.o
	view := o.buildCumulativePatchReviewPlan(run, report, nil)
	if view == nil {
		t.Fatal("missing actual diff")
	}
	items := []impactRepairQueueItem{
		{Source: "verification_proof_ledger", Kind: "behavior_contract", Code: "independent_command_execution_not_observed", ContractRef: "out"},
		{Source: "verification_proof_ledger", Kind: "behavior_contract", Code: "independent_command_execution_not_observed", ContractRef: "exit"},
		{Source: "patch_review", Kind: "behavior_contract", Code: "behavior_contract_without_verify_coverage", ContractRef: "out"},
	}
	check := func(want ...string) {
		t.Helper()
		var got []string
		for _, v := range o.reconcileCumulativeCommandRows(run, view, report, items) {
			got = append(got, v.Source+":"+v.ContractRef)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("pending: %v want %v", got, want)
		}
	}
	const out, exit, unrelated = "verification_proof_ledger:out", "verification_proof_ledger:exit", "patch_review:out"
	check(unrelated)
	for i, c := range view.BehaviorContracts {
		if c.ID != "out" {
			continue
		}
		view.BehaviorContracts[i].Expected = "8"
		check(out, unrelated) // same ID, different bytes
		view.BehaviorContracts[i] = c
	}
	active := &run.Batches[0]
	old := slices.Clone(active.Attempts)
	active.Attempts = append(active.Attempts, types.WriteWorkflowAttempt{Kind: "verify", PlanID: f.source.ID, Status: "passed"})
	check(out, exit, unrelated)
	active.Attempts = old
	check(unrelated)
	if err := os.WriteFile(filepath.Join(o.busCtx.RepoRoot, "value.py"), []byte("def increment(n): return n-1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(out, exit, unrelated)
}

func TestHMC404ReviewCriterionOwnership(t *testing.T) {
	f, _, report := commandSource404(t, "all-satisfied")
	const prefix = "impact_obligation=ob kind=behavior_contract verification_probe_required=true "
	for row, want := range map[string]bool{
		"contract_ref=out":                      false,
		"evidence_ref=exit":                     false,
		"contract_ref=increment-result":         false,
		"contract_ref=other evidence_ref=out":   true,
		"evidence_ref=value.py:2":               true,
		"contract_ref=out contract_ref=other":   true,
		"contract_ref=out,other":                true,
		"contract_ref=exit kind=changed_symbol": true,
		"contract_ref=exit unknown field":       true,
	} {
		if got := proofCriterionNeedsAuthor(prefix+row, f.source, report); got != want {
			t.Errorf("author(%q)=%v", row, got)
		}
	}
}
