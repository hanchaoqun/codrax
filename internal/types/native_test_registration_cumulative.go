package types

import "slices"

// The explicit primary plan, not artifact ordering, owns current registration
// authority. Historical assertions remain visible but cannot discharge its
// newly registered obligations, even after another effective-report projection.
func effectiveCumulativeNativeRegistrationArtifacts(primary *ChangePlan, artifacts []VerificationProofArtifact) []VerificationProofArtifact {
	if primary == nil || len(artifacts) < 2 {
		return artifacts
	}
	refs := map[string]bool{}
	if primary.NativeTestRegistration != nil || primary.PersistenceKind == PlanPersistenceNativeTestRegistration {
		for _, observation := range primary.ProjectTestObservations {
			for _, ref := range observation.ContractRefs {
				refs[ref] = true
			}
		}
	}
	// Keep the current retained-file check separate from the same contract
	// observed in another plan. Never use execution in the historical plan
	// to invent a comparison in the current registration.
	if IsPersistedNativeTestRegistrationPlan(primary) {
		targets := ChangePlanVerificationTargetPaths(primary, nil)
		for _, c := range primary.BehaviorContracts {
			loc, ok := ParseAnswerSourceLocationSurface(c.EvidenceRef)
			if ok && loc.LineStart > 0 && loc.LineStart == loc.LineEnd && nativeTestRegistrationFileSHA(primary, loc.File) != "" &&
				RegisteredSourceLiteralContract(c) && !slices.Contains(targets, loc.File) {
				refs[c.ID] = true
			}
		}
	}
	var out []VerificationProofArtifact
	for i := 1; i < len(artifacts); i++ {
		old := artifacts[i].Report
		if old == nil || (len(refs) == 0 && len(old.RegisteredSourceComparisons) == 0) {
			continue
		}
		if out == nil {
			out = slices.Clone(artifacts)
		}
		report := *old
		// This result binds a read-only comparison on one registration;
		// it is not a current source inspection for a later ordinary plan.
		if len(report.RegisteredSourceComparisons) > 0 {
			active := RequiredWriteBehaviorContractIDs(ChangePlanVerificationBehaviorContracts(primary), true)
			report.RegisteredSourceComparisons = slices.DeleteFunc(slices.Clone(report.RegisteredSourceComparisons), func(r RegisteredSourceComparison) bool {
				_, current := active[r.ContractRef]
				return current
			})
		}
		report.verificationExcludedContractRefs = make(map[string]bool, len(refs)+len(report.verificationExcludedContractRefs))
		for ref, excluded := range out[i].Report.verificationExcludedContractRefs {
			report.verificationExcludedContractRefs[ref] = excluded
		}
		for ref := range refs {
			report.verificationExcludedContractRefs[ref] = true
		}
		report.VerificationConfidence = EffectiveVerificationConfidence(out[i].Plan, &report)
		out[i].Report = &report
	}
	if out == nil {
		return artifacts
	}
	return out
}

func excludeCumulativeNativeRegistrationConfidence(report *ChangeReport, records []VerificationConfidenceRecord) []VerificationConfidenceRecord {
	if report == nil || len(report.verificationExcludedContractRefs) == 0 {
		return records
	}
	out := make([]VerificationConfidenceRecord, 0, len(records))
	for _, record := range records {
		if record.Status != "satisfied" || len(record.ContractRefs) == 0 {
			out = append(out, record)
			continue
		}
		var retained, excluded []string
		for _, ref := range record.ContractRefs {
			if report.verificationExcludedContractRefs[ref] {
				excluded = append(excluded, ref)
			} else {
				retained = append(retained, ref)
			}
		}
		if len(excluded) == 0 {
			out = append(out, record)
			continue
		}
		if len(retained) > 0 {
			kept := record
			kept.ContractRefs = retained
			out = append(out, kept)
		}
		record.ContractRefs = excluded
		record.Status, record.Severity = "advisory", "info"
		record.ReasonCode = "native_test_registration_current_receipt_required"
		record.Detail = "Historical contract proof cannot substitute for the current native test registration's receipt."
		out = append(out, record)
	}
	return out
}
