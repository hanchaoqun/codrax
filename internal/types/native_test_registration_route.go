package types

import "slices"

// An assertion repair narrows this grant only. It never supplies the method
// identity, interprets the test, or changes the contracts or proof ledger.
type nativeAssertionRepair struct{ path, ref string }

func (g *NativeTestRegistrationAuthorization) AssertionRepairOnly() bool {
	return g != nil && len(g.assertionRepairs) != 0
}

func (g *NativeTestRegistrationAuthorization) AssertionRepairRefs() []string {
	var refs []string
	for _, r := range g.assertionRepairs {
		if !slices.Contains(refs, r.ref) {
			refs = append(refs, r.ref)
		}
	}
	return refs
}

func (g *NativeTestRegistrationAuthorization) allowsAssertionRepair(path, ref string) bool {
	return slices.Contains(g.assertionRepairs, nativeAssertionRepair{path, ref})
}

// The controller has checked the review's generation and every changed
// target. Inspect the full ledger, never the four-row planning preview. At
// the storage bound completeness is unknown, so keep both routes open.
func (m *MutableState) RestrictToNativeAssertionRepair(id string, plan *ChangePlan, report *ChangeReport) {
	g := m.NativeTestRegistrationAuthorization()
	if g == nil || g.ID != id || len(g.identityChoices) == 0 || plan == nil || report == nil ||
		plan.ID != g.Delivery.SourcePlanID || report.PlanID != plan.ID {
		return
	}
	debt := nativeAssertionDebt(g.Contracts, BuildVerificationProofLedger(plan, report, nil), ChangePlanVerificationProbes(plan)...)
	if len(debt) == 0 {
		return
	}
	index := NewNativeTestInvocationIndex(report)
	receipts := g.historicalMethodReceipts(report, index)
	matched := map[string]bool{}
	var repairs []nativeAssertionRepair
	for _, obs := range ChangePlanVerificationProjectTestObservations(plan) {
		for _, ref := range obs.ContractRefs {
			if !debt[ref] {
				continue
			}
			// Identify the exact executed file, not a guessed replacement
			// method. The planner must still read it and select a real pair.
			if !slices.ContainsFunc(report.ExistingTestExecutions, func(r ExistingTestExecutionReceipt) bool {
				return r.TestPath == obs.TestPath && receipts[r.CommandIndex] != nil && r.FailedAssertionCount == 0
			}) {
				return
			}
			repairs = append(repairs, nativeAssertionRepair{obs.TestPath, ref})
			matched[ref] = true
		}
	}
	if len(matched) != len(debt) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.nativeTestRegistrationAuthorization; current != nil && current.ID == id &&
		current.contextDigest == m.nativeRegistrationContextDigestLocked() {
		current.assertionRepairs = repairs
	}
}

func nativeAssertionDebt(contracts []WriteBehaviorContract, ledger VerificationProofLedger, executed ...VerificationProbe) map[string]bool {
	if ledger.State != VerificationProofLedgerLowConfidence || ledger.Cumulative ||
		len(ledger.Obligations) >= verificationProofLedgerMaxItems || len(ledger.Capabilities) >= verificationProofLedgerMaxItems {
		return nil
	}
	for _, c := range ledger.Capabilities {
		if c.Status != VerificationProofLedgerItemCovered && c.Status != VerificationProofLedgerItemAdvisory {
			return nil
		}
	}
	required := RequiredWriteBehaviorContractIDs(contracts, true)
	for _, c := range contracts {
		if c.CommandObservation != nil || WriteBehaviorWitnessSatisfies(c.Kind, WriteBehaviorWitnessSourceText) {
			delete(required, c.ID)
		}
	}
	refs := map[string]bool{}
	// An executed path says nothing about a different required result.
	// Each outstanding ref needs its own known assertion-only reason,
	// independent of the order of aggregate and detailed ledger rows.
	pending := map[string]bool{}
	for _, x := range ledger.Obligations {
		switch x.Status {
		case VerificationProofLedgerItemCovered, VerificationProofLedgerItemAdvisory:
			continue
		case VerificationProofLedgerItemMissing, VerificationProofLedgerItemUnverified:
		default:
			return nil
		}
		if _, ok := required[x.ContractRef]; !ok || x.Kind != "behavior_contract" {
			return nil
		}
		pending[x.ContractRef] = true
		if x.Source == "project_test_observation" && x.Category == "project_test_contract_refs" &&
			x.ReasonCode == VerificationProjectTestAssertionNotObservedReasonCode {
			refs[x.ContractRef] = true
		}
	}
	// Reviews can collapse probe details into an aggregate missing row.
	// Use only exact declarations on the controller-verified executions.
	// Repetition cannot prove an assertion or authorize a new declaration.
	for ref := range pending {
		if !refs[ref] && !slices.ContainsFunc(executed, func(p VerificationProbe) bool {
			return VerificationProbeUsesExecutionOnlyWitness(p.Language) && slices.Contains(p.ContractRefs, ref)
		}) {
			return nil
		}
	}
	return refs
}
