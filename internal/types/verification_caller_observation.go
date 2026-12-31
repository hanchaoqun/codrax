package types

import (
	"fmt"
	"reflect"
	"strings"
)

// A requested observation is independent of assertion quality. Only a
// current delivery's actual process may discharge it, not a prediction,
// registered test, printed constant, or a receipt from a different edit.
func callerObservationItems(plan *ChangePlan, artifacts []VerificationProofArtifact) []VerificationProofLedgerItem {
	if plan == nil || plan.WriteAnalysisIR == nil {
		return nil
	}
	selected, err := RequestedCallerObservations(plan.WriteAnalysisIR.Request)
	if err != nil || len(selected) == 0 {
		return nil
	}
	delivery, ok := ResolveVerificationDelivery(plan)
	if !ok {
		return nil
	}
	type seenCall struct {
		receipt  VerificationCallerReceipt
		id       string
		conflict bool
	}
	calls := map[string]seenCall{}
	for _, a := range artifacts {
		candidate, ok := ResolveVerificationDelivery(a.Plan)
		if !ok || a.Report == nil || a.Report.PlanID != a.Plan.ID || !reflect.DeepEqual(candidate, delivery) {
			continue
		}
		for _, p := range a.Plan.VerificationProbes {
			r := resolveProbeTargets(a.Plan, p, a.Report)
			for _, c := range r.calls {
				previous, exists := calls[c.Target]
				if exists {
					// Reviewing the same immutable process does not call the function again.
					if previous.id != r.executionID || !reflect.DeepEqual(previous.receipt, c) {
						previous.conflict = true
						calls[c.Target] = previous
					}
					continue
				}
				calls[c.Target] = seenCall{receipt: c, id: r.executionID}
			}
		}
	}
	var rows []VerificationProofLedgerItem
	for _, s := range selected {
		// Never expand a slice's authorized paths from free-form constraints.
		included := false
		for _, file := range delivery.PatchEffect.Files {
			if file.Path == s.Path && !file.Binary && file.AddedLines > 0 {
				included = true
			}
		}
		if !included {
			continue
		}
		row := VerificationProofLedgerItem{
			ID: "caller:" + s.Target, Kind: "caller_observation", Source: "verification_probe",
			PlanID: plan.ID, Path: s.Path, Status: VerificationProofLedgerItemMissing,
			ReasonCode: "caller_observation_missing",
			Detail:     "Directly import and call once in a Python probe; report the observed return. Do not invent an expected value.",
		}
		if found, ok := calls[s.Target]; ok {
			c := found.receipt
			row.Status, row.ReasonCode, row.Detail = VerificationProofLedgerItemUnverified, "caller_observation_ambiguous", "A call was observed but its input, count or return was not established. Do not repeat automatically."
			if !found.conflict && found.id != "" && c.Count == 1 && c.Matched && c.Value != nil {
				row.Status, row.ReasonCode, row.EvidenceRef = VerificationProofLedgerItemCovered, "caller_observed", found.id
				row.Detail = fmt.Sprintf("%s = %d", s.Target, *c.Value)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func RenderCallerObservations(plan *ChangePlan, report *ChangeReport, zh bool) string {
	var lines []string
	for _, row := range callerObservationItems(plan, []VerificationProofArtifact{{Plan: plan, Report: report}}) {
		if row.Status != VerificationProofLedgerItemCovered {
			continue
		}
		label := "Observed return (one direct call, not an assertion): "
		if zh {
			label = "实测返回值（直接调用一次，不代表断言通过）："
		}
		lines = append(lines, label+row.Detail)
	}
	return strings.Join(lines, "\n")
}
