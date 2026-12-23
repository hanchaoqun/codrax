package orchestrator

import (
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC456ReviewBudget(t *testing.T) {
	p := &types.ChangePlan{ID: "delivery", TargetPaths: []string{"module.py"}}
	ledger := types.VerificationProofLedger{State: types.VerificationProofLedgerLowConfidence}
	for _, ref := range []string{"alpha", "beta", "gamma", "delta"} {
		row := types.VerificationProofLedgerItem{ID: ref, ReportPlanID: p.ID, ContractRef: ref, Kind: "behavior_contract", Status: types.VerificationProofLedgerItemMissing,
			ReasonCode: types.VerificationProjectTestAssertionNotObservedReasonCode, Source: "project_test_observation", Category: "project_test_contract_refs"}
		if ref == "delta" {
			row.ReasonCode, row.Source, row.Category = "behavior_contract_observation_missing", "change_plan_behavior_contract", ""
		}
		ledger.Obligations = append(ledger.Obligations, row)
	}
	criteria := impactRepairSuccessCriteria(repairItemsForLedger(p, ledger))
	a, b, c, d := criteria[0], criteria[1], criteria[2], criteria[3]
	path := "current path"
	for _, tc := range []struct {
		name       string
		rows, want []string
	}{
		{"lone caller last", []string{a, b, c, d, path}, []string{a, b, d, path, c}},
		{"lone caller first", []string{d, a, b, c, path}, []string{d, a, b, path, c}},
		{"no displacement", []string{a, b, c, path, d}, []string{a, b, c, path, d}},
		{"other scope", []string{a, b, c, d + " extra=other", path}, []string{a, b, c, path, d + " extra=other"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reserveReviewPath(tc.rows, map[string]bool{path: true}, p, ledger)
			if !slices.Equal(tc.rows, tc.want) {
				t.Fatalf("wrong four-seat preview or lost a deferred row: %q", tc.rows)
			}
		})
	}
}
