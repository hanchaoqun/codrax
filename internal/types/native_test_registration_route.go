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
	ledger := BuildVerificationProofLedger(plan, report, nil)
	// Keep reviewed execution visible even when some contracts are not
	// bound to a probe or an existing method. This never narrows the grant.
	repairs := g.reviewedRepairs(plan, report, ledger)
	var hints []reviewedAssertionHint
	if len(repairs) == 0 {
		hints = reviewedAssertionHints(g.Contracts, plan, report, ledger)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.nativeTestRegistrationAuthorization; current != nil && current.ID == id &&
		current.contextDigest == m.nativeRegistrationContextDigestLocked() {
		if len(repairs) > 0 {
			current.assertionRepairs = repairs
		}
		current.reviewHints = hints
	}
}

func (g *NativeTestRegistrationAuthorization) reviewedRepairs(plan *ChangePlan, report *ChangeReport, ledger VerificationProofLedger) []nativeAssertionRepair {
	debt := nativeAssertionDebt(g.Contracts, ledger, ChangePlanVerificationProbes(plan)...)
	if debt == nil {
		return nil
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
				return nil
			}
			repairs = append(repairs, nativeAssertionRepair{obs.TestPath, ref})
			matched[ref] = true
		}
	}
	if len(matched) != len(debt) {
		return nil
	}
	if len(debt) == 0 {
		return reviewedProbeAssertionRepairs(plan, report, ledger, receipts)
	}
	return repairs
}

// A non-nil, empty native debt means every pending assertion was bound
// to an executed probe, not that any test checked it. Limit registration
// only when each ref independently cites a physical method that ran.
// Never expand a misdeclared method's existing repair scope.
func reviewedProbeAssertionRepairs(plan *ChangePlan, report *ChangeReport, ledger VerificationProofLedger, receipts map[int]*ExistingTestExecutionReceipt) []nativeAssertionRepair {
	pending := map[string]bool{}
	for _, row := range ledger.Obligations {
		switch row.Status {
		case VerificationProofLedgerItemCovered, VerificationProofLedgerItemAdvisory:
			continue
		}
		switch row.ReasonCode {
		case "behavior_contract_observation_missing", derivedBehaviorContractWitnessMissing,
			VerificationProbeMissingRequiredContractReasonCode, "verification_probe_missing_soft_contract_ref",
			"python_plain_probe_assertion_witness_missing":
			pending[row.ContractRef] = true
		default:
			return nil
		}
	}
	var repairs []nativeAssertionRepair
	for _, c := range ChangePlanVerificationBehaviorContracts(plan) {
		if !pending[c.ID] {
			continue
		}
		ref, ok := singleWriteSourceSpan(c.EvidenceRef)
		if !ok {
			return nil
		}
		loc, ok := nativeMethodLocation(ref)
		if !ok || !IsKnownWriteBehaviorContractKind(string(c.Kind)) || c.Comparator != nil || c.Transition != nil || c.Placement != nil {
			return nil
		}
		matches := 0
		for i, r := range receipts {
			if r == nil || r.TestPath != loc.File || r.FailedAssertionCount != 0 {
				continue
			}
			for _, digest := range r.AssertionDigests {
				if r.methodRange(digest, report.ExecutedCommands[i].InvocationID).contains(r.TestPath, loc) {
					matches++
				}
			}
		}
		if matches != 1 {
			return nil
		}
		repairs = append(repairs, nativeAssertionRepair{loc.File, c.ID})
		delete(pending, c.ID)
	}
	if len(pending) != 0 {
		return nil
	}
	return repairs
}

func reviewedAssertionLedger(ledger VerificationProofLedger) bool {
	if ledger.State != VerificationProofLedgerLowConfidence || ledger.Cumulative ||
		len(ledger.Obligations) >= verificationProofLedgerMaxItems || len(ledger.Capabilities) >= verificationProofLedgerMaxItems {
		return false
	}
	for _, c := range ledger.Capabilities {
		if c.Status != VerificationProofLedgerItemCovered && c.Status != VerificationProofLedgerItemAdvisory {
			return false
		}
	}
	return true
}

func nativeAssertionDebt(contracts []WriteBehaviorContract, ledger VerificationProofLedger, executed ...VerificationProbe) map[string]bool {
	if !reviewedAssertionLedger(ledger) {
		return nil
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
