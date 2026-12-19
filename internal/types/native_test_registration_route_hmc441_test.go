package types

import "testing"

func TestHMC441CompleteAssertionDebt(t *testing.T) {
	contracts := []WriteBehaviorContract{{ID: "a", Kind: WriteBehaviorObservable, Required: true}}
	missing := VerificationProofLedgerItem{
		Status: VerificationProofLedgerItemMissing, Kind: "behavior_contract", ContractRef: "a",
		Source: "project_test_observation", Category: "project_test_contract_refs", ReasonCode: VerificationProjectTestAssertionNotObservedReasonCode,
	}
	ledger := VerificationProofLedger{State: VerificationProofLedgerLowConfidence, Obligations: []VerificationProofLedgerItem{missing}}
	covered := VerificationProofLedgerItem{Status: VerificationProofLedgerItemCovered}
	for i := 0; i < 10; i++ {
		ledger.Obligations = append(ledger.Obligations, covered)
	}
	if !nativeAssertionDebt(contracts, ledger)["a"] {
		t.Fatal("complete native assertion debt not recognized")
	}
	for _, extra := range []VerificationProofLedgerItem{
		{Kind: "changed_symbol", Status: VerificationProofLedgerItemMissing},
		{Kind: "behavior_contract", Status: VerificationProofLedgerItemUnverified, ContractRef: "unknown"},
		{Kind: "behavior_contract", Status: VerificationProofLedgerItemUnknown, ContractRef: "a"},
		{Kind: "behavior_contract", Status: VerificationProofLedgerItemFailed, ContractRef: "a"},
		{Kind: "changed_file", Status: VerificationProofLedgerItemUnavailable},
	} {
		mixed := ledger
		mixed.Obligations = append(mixed.Obligations, extra)
		if nativeAssertionDebt(contracts, mixed) != nil {
			t.Fatalf("ignored work beyond preview: %+v", extra)
		}
		mixed = ledger
		mixed.Capabilities = []VerificationProofLedgerItem{extra}
		if nativeAssertionDebt(contracts, mixed) != nil {
			t.Fatalf("ignored unresolved capability: %+v", extra)
		}
	}
	for len(ledger.Obligations) < verificationProofLedgerMaxItems {
		ledger.Obligations = append(ledger.Obligations, covered)
	}
	if nativeAssertionDebt(contracts, ledger) != nil {
		t.Fatal("potentially clipped ledger restricted execution")
	}
}
