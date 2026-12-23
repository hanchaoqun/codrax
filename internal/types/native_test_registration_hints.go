package types

import "slices"

// ReviewedAssertion describes only the outstanding observation and where
// it was declared. Never treat a declaration as a method or return value.
type ReviewedAssertion uint8

const (
	ReviewedAssertionUnknown ReviewedAssertion = iota
	ReviewedAssertionUnbound
	ReviewedProbeAssertion
	ReviewedNativeAssertion
	ReviewedSourceUnresolved
)

type reviewedAssertionHint struct {
	ref  string
	kind ReviewedAssertion
}

func (g *NativeTestRegistrationAuthorization) ReviewedAssertion(ref string) ReviewedAssertion {
	if g != nil {
		for _, hint := range g.reviewHints {
			if hint.ref == ref {
				return hint.kind
			}
		}
	}
	return ReviewedAssertionUnknown
}

// Called after the controller has rejoined the original and reviewed
// executions. Read the full ledger before reducing to the planner's seats.
// A missing symbol or an unknown obligation precludes this projection.
func reviewedAssertionHints(contracts []WriteBehaviorContract, plan *ChangePlan, report *ChangeReport, ledger VerificationProofLedger) []reviewedAssertionHint {
	if !reviewedAssertionLedger(ledger) {
		return nil
	}
	required := RequiredWriteBehaviorContractIDs(contracts, true)
	pending := map[string]bool{}
	for _, row := range ledger.Obligations {
		switch row.Status {
		case VerificationProofLedgerItemCovered, VerificationProofLedgerItemAdvisory:
			continue
		case VerificationProofLedgerItemMissing, VerificationProofLedgerItemUnverified:
		default:
			return nil
		}
		if _, ok := required[row.ContractRef]; !ok || row.Kind != "behavior_contract" {
			return nil
		}
		pending[row.ContractRef] = true
	}
	probes := ChangePlanVerificationProbes(plan)
	tests := ChangePlanVerificationProjectTestObservations(plan)
	var hints []reviewedAssertionHint
	for _, c := range contracts {
		if !pending[c.ID] || c.CommandObservation != nil || c.Comparator != nil || c.Transition != nil ||
			c.Placement != nil || !IsKnownWriteBehaviorContractKind(string(c.Kind)) {
			continue
		}
		kind := ReviewedAssertionUnbound
		switch {
		case WriteBehaviorWitnessSatisfies(c.Kind, WriteBehaviorWitnessSourceText):
			if !slices.ContainsFunc(report.VerificationConfidence, func(r VerificationConfidenceRecord) bool {
				return r.Source == "post_apply_source_observation" && r.Category == "source_text_presence" &&
					r.ReasonCode == "post_apply_source_contract_line_unresolved" && r.Status == "advisory" &&
					r.WitnessKind == WriteBehaviorWitnessSourceText && slices.Equal(r.ContractRefs, []string{c.ID})
			}) {
				continue
			}
			kind = ReviewedSourceUnresolved
		case slices.ContainsFunc(tests, func(t ProjectTestObservation) bool { return slices.Contains(t.ContractRefs, c.ID) }):
			kind = ReviewedNativeAssertion
		case slices.ContainsFunc(probes, func(p VerificationProbe) bool { return slices.Contains(p.ContractRefs, c.ID) }):
			kind = ReviewedProbeAssertion
		}
		hints = append(hints, reviewedAssertionHint{c.ID, kind})
	}
	return hints
}
