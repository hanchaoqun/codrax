package types

import (
	"slices"
	"sort"
	"strings"
)

// Ordinary one-line comparisons were stored without their source operand.
// A matching plan can recover it; a detached display row cannot tell an
// actual single line from a historical comparison of the first item of a
// list. Keep that audit observation explicitly advisory, not a new verdict.
// records and their ref slices must already be detached from stored history.
func effectivePlanOwnedSourceComparisons(plan *ChangePlan, report *ChangeReport, records []VerificationConfidenceRecord) []VerificationConfidenceRecord {
	var exact map[string]bool
	out := records[:0]
	for _, rec := range records {
		if rec.Source == "post_apply_source_observation" && rec.Category == "source_contract_refs" {
			sourceKind := rec.WitnessKind == "" || rec.WitnessKind == WriteBehaviorWitnessSourceText
			if legacyGroupedSourceWitness(rec, plan, report) {
				if rec.Detail == "" {
					rec.Detail = "Historical grouped source evidence; the contract-kind matrix applies when a plan is available. This is not a single-line literal comparison."
				}
				out = append(out, rec)
				continue
			}
			result := ""
			switch rec.ReasonCode {
			case "post_apply_source_contract_observed":
				result = "satisfied"
			case "post_apply_source_contract_value_mismatch":
				result = "missing"
			}
			bound := sourceKind && result != "" && plan != nil && plan.ID != "" && plan.ID == report.PlanID
			oneRef := len(rec.ContractRefs) == 1
			if bound {
				if exact == nil {
					exact = map[string]bool{}
					for _, c := range ChangePlanVerificationBehaviorContracts(plan) {
						_, exact[c.ID] = ParseWriteSourceComparisonLine(c.EvidenceRef)
					}
				}
				rec.ContractRefs = slices.DeleteFunc(rec.ContractRefs, func(ref string) bool { return !exact[ref] })
				if len(rec.ContractRefs) == 0 {
					continue // No exact operand, so no comparison result.
				}
			}
			if !bound || !oneRef || rec.Status != result {
				rec.Status, rec.Severity, rec.ReasonCode = "advisory", "info", "source_comparison_operand_unverified"
				rec.Detail = "The stored claim has no consistent source comparison result tied to a matching plan and exact line."
			}
		}
		out = append(out, rec)
	}
	return out
}

// Old category-only rows can name several contracts. The records-only reader
// has a compatibility projection for an unstamped group; a source-kind-stamped
// group requires the plan so the witness matrix can exclude behavioral refs.
// Neither representation asserts that an individual source line was compared.
func legacyGroupedSourceWitness(rec VerificationConfidenceRecord, plan *ChangePlan, report *ChangeReport) bool {
	if rec.ReasonCode != "" || rec.WitnessKind != "" && rec.WitnessKind != WriteBehaviorWitnessSourceText ||
		len(rec.ContractRefs) < 2 || len(dedupVerificationScopeStrings(rec.ContractRefs)) < 2 {
		return false
	}
	if plan == nil {
		return rec.WitnessKind == "" && report.PlanID != ""
	}
	return plan.ID != "" && (report.PlanID == "" || plan.ID == report.PlanID)
}

// EffectiveChangedPathVerificationCoverage is a read-only projection. Stored
// Python plain-probe labels cannot stand in for a current target receipt, and
// even a valid receipt grants execution, never behavior. The aggregate-only
// Make adapter likewise cannot grant target execution from a stored label;
// an independently attached current receipt may still establish it. Native
// typed runners keep their existing authority. Source-check-owned claims require
// an exact successful source execution receipt. Stored reports are not migrated.
func EffectiveChangedPathVerificationCoverage(plan *ChangePlan, report *ChangeReport) []ChangedPathVerificationCoverage {
	if report == nil {
		return nil
	}
	out := append([]ChangedPathVerificationCoverage(nil), report.ChangedPathCoverage...)
	probes := pythonReportProbes(plan, report)
	for i := range out {
		row := &out[i]
		row.LanguageFamilies = append([]VerificationLanguageFamily(nil), row.LanguageFamilies...)
		*row = effectiveSourceCheckCoverage(plan, report, *row)
		if row.Status == ChangedPathVerificationCovered &&
			ProjectRunnerChangedPathCapability(row.Runner) == VerificationCapabilityUnknown &&
			(row.Capability == VerificationCapabilityTargetBehavior || row.Capability == VerificationCapabilityTargetExecution || row.Capability == VerificationCapabilityUnknown || row.Capability == "") {
			row.Capability = VerificationCapabilityUnknown
			row.ReasonCode = "aggregate_project_target_execution_unobserved"
			// Make could also mask an equally ranked native suite that had
			// already been independently scheduled. Only its recorded exact
			// executor scope can restore the original native-runner authority.
			if plan == nil || plan.ID == report.PlanID {
				for _, command := range report.ExecutedCommands {
					if NativeProjectCommandCoversChangedPath(command, row.Path) {
						row.Capability = VerificationCapabilityTargetBehavior
						row.Caliber = ChangedPathVerificationProjectRunner
						row.Runner, row.Source = command.Runner, command.Source
						row.ReasonCode = ""
						break
					}
				}
			}
			if row.Capability == VerificationCapabilityTargetBehavior {
				continue
			}
			// Old reports could choose Make's inflated behavior label over an
			// actual probe receipt. Reuse the same exact receipt resolver; never
			// infer execution from matching language, command or source text.
			ids := make([]string, 0, len(probes))
			for id := range probes {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				resolution := ResolveVerificationProbeTargetExecution(plan, probes[id], report)
				for _, path := range resolution.Paths {
					if path == row.Path {
						row.Capability = VerificationCapabilityTargetExecution
						row.Caliber = ChangedPathVerificationProbe
						row.Runner, row.Source = "verification_probe", id
						row.ReasonCode = "python_changed_owners_executed"
						break
					}
				}
				if row.Capability == VerificationCapabilityTargetExecution {
					break
				}
			}
		}
		if row.Caliber != ChangedPathVerificationProbe && row.Runner != "verification_probe" {
			continue
		}
		probe, python := probes[row.Source]
		for _, family := range row.LanguageFamilies {
			python = python || family == VerificationLanguagePython
		}
		if !python {
			continue
		}
		if probe.ID == "" {
			probe = VerificationProbe{ID: row.Source, Language: "python"}
		}
		resolution := ResolveVerificationProbeTargetExecution(plan, probe, report)
		if row.Status != ChangedPathVerificationCovered {
			continue
		}
		row.Capability, row.Status = VerificationCapabilityUnknown, ChangedPathVerificationUncovered
		row.ReasonCode = "python_target_execution_unobserved"
		for _, path := range resolution.Paths {
			if path == row.Path {
				row.Capability, row.Status = VerificationCapabilityTargetExecution, ChangedPathVerificationCovered
				row.ReasonCode = "python_changed_owners_executed"
			}
		}
	}
	return out
}

// EffectiveVerificationConfidence retains observations but withdraws satisfied
// Python plain-probe contract/placement claims. Ref declarations are not
// assertion receipts. Exact native project-test and source-text witnesses are
// deliberately outside this lane. Mixed legacy records retain only refs also
// backed by an explicitly declared passing non-Python probe in this plan.
// Source-compile claims independently require a successful exact-path receipt;
// that local observation may survive a failed or unavailable aggregate report.
func EffectiveVerificationConfidence(plan *ChangePlan, report *ChangeReport) []VerificationConfidenceRecord {
	if report == nil {
		return nil
	}
	out := append([]VerificationConfidenceRecord(nil), report.VerificationConfidence...)
	for i := range out {
		out[i].ContractRefs = append([]string(nil), out[i].ContractRefs...)
		out[i].ChangedSymbolRefs = append([]string(nil), out[i].ChangedSymbolRefs...)
		out[i] = effectiveSourceCheckConfidence(plan, report, out[i])
	}
	out = effectivePlanOwnedSourceComparisons(plan, report, out)
	out = effectiveNativeTestRegistrationConfidence(plan, report, out)
	out = effectiveIndependentConfidence(plan, report, out)
	out = effectiveFunctionRelations(plan, report, out)
	python := pythonReportProbes(plan, report)
	if len(python) == 0 {
		return excludeCumulativeNativeRegistrationConfidence(report, out)
	}
	contracts, placements, symbols := map[string]bool{}, map[string]bool{}, map[string]bool{}
	if plan == nil {
		for _, probe := range python {
			for _, path := range ResolveVerificationProbeTargetExecution(nil, probe, report).Paths {
				symbols["path:"+path] = true
			}
		}
	}
	if plan != nil && plan.ID == report.PlanID {
		for _, probe := range ChangePlanVerificationProbes(plan) {
			passed := false
			language := probe.Language
			if VerificationProbeLanguageIsPython(language) {
				language = "python"
			}
			for _, result := range report.TestResults {
				if result.AssertionID == probe.ID && result.Suite == "verification_probe/"+language && result.Passed {
					passed = true
				}
			}
			if !passed {
				continue
			}
			if VerificationProbeUsesExecutionOnlyWitness(probe.Language) {
				resolution := ResolveVerificationProbeTargetExecution(plan, probe, report)
				for _, ref := range probe.ChangedSymbolRefs {
					for _, path := range resolution.Paths {
						if ref == "path:"+path {
							symbols[ref] = true
						}
					}
				}
				continue
			}
			for _, ref := range probe.ContractRefs {
				contracts[ref] = true
			}
			for _, ref := range probe.PlacementRefs {
				placements[ref] = true
			}
			for _, ref := range probe.ChangedSymbolRefs {
				symbols[ref] = true
			}
		}
	}
	for i := range out {
		rec := &out[i]
		if rec.Status != "satisfied" {
			continue
		}
		witness, _ := VerificationConfidenceRecordWitnessKind(*rec)
		if witness == WriteBehaviorWitnessProjectTest || witness == WriteBehaviorWitnessSourceText {
			continue
		}
		var allowed map[string]bool
		switch rec.Category {
		case "probe_contract_refs", "probe_soft_contract_refs":
			allowed = contracts
		case "probe_placement_refs":
			allowed = placements
		case "probe_changed_symbol":
			allowed = symbols
		default:
			continue
		}
		refs := rec.ContractRefs
		if rec.Category == "probe_changed_symbol" {
			refs = rec.ChangedSymbolRefs
		}
		kept := make([]string, 0, len(refs))
		for _, ref := range refs {
			if allowed[ref] {
				kept = append(kept, ref)
			}
		}
		if len(kept) == len(refs) && len(refs) > 0 {
			continue
		}
		if len(kept) == 0 {
			rec.Status, rec.Severity, rec.ReasonCode = "unverified", "warning", "python_plain_probe_assertion_witness_missing"
			if rec.Category == "probe_changed_symbol" {
				rec.ReasonCode = "python_target_execution_unobserved"
			}
		} else if rec.Category == "probe_changed_symbol" {
			rec.ChangedSymbolRefs = kept
		} else {
			rec.ContractRefs = kept
		}
	}
	return excludeCumulativeNativeRegistrationConfidence(report, out)
}

// EffectiveVerificationProbeReport projects probe authority and explicit native
// execution requirements without rewriting original command/test receipts.
// Missing or failed new execution requirements narrow completion status; legacy
// plans retain their pass/score values. It never persists the projected view.
func EffectiveVerificationProbeReport(plan *ChangePlan, report *ChangeReport) *ChangeReport {
	if report == nil {
		return nil
	}
	report = EffectiveExistingTestExecutionReport(plan, report)
	out := *report
	out.ChangedPathCoverage = EffectiveChangedPathVerificationCoverage(plan, report)
	out.VerificationConfidence = EffectiveVerificationConfidence(plan, report)
	return &out
}

func pythonReportProbes(plan *ChangePlan, report *ChangeReport) map[string]VerificationProbe {
	out := map[string]VerificationProbe{}
	if plan != nil {
		for _, probe := range ChangePlanVerificationProbes(plan) {
			if VerificationProbeLanguageIsPython(probe.Language) {
				out[probe.ID] = probe
			}
		}
	}
	if report == nil {
		return out
	}
	for _, result := range report.TestResults {
		if result.Suite == "verification_probe/python" && result.AssertionID != "" {
			if _, found := out[result.AssertionID]; !found {
				out[result.AssertionID] = VerificationProbe{ID: result.AssertionID, Language: "python"}
			}
		}
	}
	for _, command := range report.ExecutedCommands {
		if command.Runner == "verification_probe" && ((command.Framework != "" && VerificationProbeLanguageIsPython(command.Framework)) || command.Suite == "verification_probe/python") {
			id := ""
			if command.ProbeExecution != nil && command.ProbeExecution.TargetExecution != nil {
				id = command.ProbeExecution.TargetExecution.ProbeID
			}
			if _, found := out[id]; !found {
				out[id] = VerificationProbe{ID: id, Language: "python"}
			}
		}
	}
	for _, row := range report.ChangedPathCoverage {
		if row.Caliber != ChangedPathVerificationProbe && row.Runner != "verification_probe" {
			continue
		}
		for _, family := range row.LanguageFamilies {
			if family == VerificationLanguagePython {
				id := strings.TrimSpace(row.Source)
				if _, found := out[id]; !found {
					out[id] = VerificationProbe{ID: id, Language: "python"}
				}
			}
		}
	}
	return out
}

func effectiveVerificationProofArtifacts(artifacts []VerificationProofArtifact) []VerificationProofArtifact {
	out := append([]VerificationProofArtifact(nil), artifacts...)
	for i := range out {
		if aliases := out[i].ExecutedAliases; len(aliases) > 0 && out[i].Report != nil {
			// The old probe still missed the target. Count the path/name pair
			// once in its missing set, not as two different executions. Keep the
			// path debt for the normal exact receipt reconciliation.
			history := *out[i].Report
			history.VerificationConfidence = slices.Clone(history.VerificationConfidence)
			for i, rec := range history.VerificationConfidence {
				if rec.Source != "verification_probe" || rec.Status != "missing" || rec.Category != "probe_changed_symbol" || rec.ReasonCode != "verification_probe_target_execution_unobserved" {
					continue
				}
				history.VerificationConfidence[i].ChangedSymbolRefs = slices.DeleteFunc(slices.Clone(rec.ChangedSymbolRefs), func(ref string) bool {
					path, ok := aliases[ref]
					return ok && slices.Contains(rec.ChangedSymbolRefs, "path:"+path)
				})
			}
			out[i].Report = &history
			out[i].ExecutedAliases = nil
		}
		out[i].Report = EffectiveVerificationProbeReport(out[i].Plan, out[i].Report)
	}
	return out
}
