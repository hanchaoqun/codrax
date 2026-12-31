package types

import (
	"fmt"
	"math"
	"reflect"
	"strings"
)

// VerificationCallerHistory is separate from the winning reports used by
// contract and test proofs. Earlier attempts can disprove "once"; only a
// selected report may positively witness a successful observation.
type VerificationCallerHistory struct {
	Attempts   []VerificationProofArtifact
	Selected   []VerificationProofArtifact
	Planner    []CallerProcessCount
	Incomplete bool
}

type callerProcess struct {
	call     VerificationCallerReceipt
	binding  string
	proved   bool
	observed bool
}

type callerTally struct {
	missingCount bool
	processes    map[string]callerProcess
	expected     map[string]string
	count        int
	conflict     bool
}

func (t *callerTally) record(c VerificationCallerReceipt, id, binding string, proved bool) {
	t.recordProcess(id, callerProcess{call: c, binding: binding, proved: proved})
}

func (t *callerTally) recordProcess(id string, process callerProcess) {
	c, binding := process.call, process.binding
	if id == "" || binding == "" || c.Count < 0 {
		t.conflict = true
		return
	}
	if prior, ok := t.processes[id]; ok {
		if prior.binding != binding || !reflect.DeepEqual(prior.call, c) {
			t.conflict = true
			return
		}
		process.proved = process.proved || prior.proved
		process.observed = process.observed || prior.observed
	} else {
		if c.Count > math.MaxInt-t.count {
			t.conflict = true
			return
		}
		t.count += c.Count
	}
	t.processes[id] = process
}

// A retry may have returned the same value. Disclose it only when every
// positive count is a separately resolved, successful direct invocation,
// including an authoritative selection. Never turn this into a single call.
func (t *callerTally) repeatedReturn() *int64 {
	var value *int64
	selected := false
	for _, process := range t.processes {
		c := process.call
		if c.Count == 0 {
			continue
		}
		if !process.observed || c.Count != 1 || !c.Matched || c.Value == nil || value != nil && *value != *c.Value {
			return nil
		}
		v := *c.Value
		value = &v
		selected = selected || process.proved
	}
	if !selected {
		return nil
	}
	return value
}

// Runner fallbacks can start a fresh process on the same delivery. They
// count against uniqueness but are not a positive caller witness. The
// main-snapshot baseline and planner use different accounting channels.
func currentCallerProbe(cmd ExecutedCommand) bool {
	if cmd.Runner != "verification_probe" || cmd.Framework != "python" || cmd.ProbeExecution == nil {
		return false
	}
	switch cmd.Source {
	case "pre_suite_verification_probe", "no_tests_verification_probe", "runner_missing_verification_probe", "parser_error_verification_probe":
		return true
	}
	return false
}

// Count each physical invocation separately, even for a failed probe or a
// repeated definition in a single report. Only the full unmodified report
// can resolve a successful probe. Reviewed copies are not new processes.
func tallyCallerProcesses(d VerificationDeliverySnapshot, a VerificationProofArtifact, selected bool, calls map[string]*callerTally) {
	candidate, ok := ResolveVerificationDelivery(a.Plan)
	if !ok || a.Report == nil || a.Report.PlanID != a.Plan.ID || !candidate.Equal(d) {
		return
	}
	// Every started current-tree Python probe must have an explicit count,
	// including a zero. A timeout or lost hook is not evidence of no calls.
	// An inherited review may refer back to a process in the source report.
	for _, cmd := range a.Report.ExecutedCommands {
		if cmd.Runner == "python" && cmd.InvocationID != "" {
			tallyAdditionalCalls(d, calls, cmd.CallerCounts, cmd.InvocationID)
		}
		e := cmd.ProbeExecution
		if !currentCallerProbe(cmd) {
			continue
		}
		binding := VerificationProbeTargetInvocationSHA256(e)
		for _, t := range calls {
			if old, seen := t.expected[e.ExecutionID]; binding == "" || (seen && old != binding) {
				t.conflict = true
			}
			t.expected[e.ExecutionID] = binding
		}
	}
	for _, p := range ChangePlanVerificationProbes(a.Plan) {
		if p.Language != "python" {
			continue
		}
		var success probeTargetResolution
		if a.Report.Passed {
			success = resolveProbeTargets(a.Plan, p, a.Report)
		}
		for _, cmd := range a.Report.ExecutedCommands {
			e := cmd.ProbeExecution
			if !currentCallerProbe(cmd) || e.TargetExecution == nil || e.TargetExecution.ProbeID != p.ID {
				continue
			}
			one := *a.Report
			one.ExecutedCommands = []ExecutedCommand{cmd}
			observed := inspectProbeTargets(a.Plan, p, &one, true)
			for _, c := range observed.calls {
				if t := calls[c.Target]; t != nil {
					passed := cmd.Source == "pre_suite_verification_probe" && success.executionID == observed.executionID
					t.recordProcess(observed.executionID, callerProcess{
						call: c, binding: e.TargetExecution.InvocationBindingSHA256,
						proved: selected && passed,
						observed: passed && cmd.ReviewedProbeReportID == "" && d.Valid() && d.AppliedCommitSHA == e.TargetExecution.SourceCommitSHA &&
							a.Report.Channel == ChangeReportChannelPostApplyVerify && a.Report.NormalizeVerificationStatus() == VerificationStatusPassed,
					})
				}
			}
		}
	}
}

// One physical invocation inventory feeds both the proof ledger and the
// deny-only caller budget. Missing attempts withhold proof, but do not
// refund a known call from an independent, nonconflicting receipt.
func callerInventory(plan *ChangePlan, artifacts []VerificationProofArtifact, history VerificationCallerHistory) ([]CallerObservation, map[string]*callerTally) {
	if plan == nil || plan.WriteAnalysisIR == nil {
		return nil, nil
	}
	selected, err := RequestedCallerObservations(plan.WriteAnalysisIR.Request)
	if err != nil || len(selected) == 0 {
		return nil, nil
	}
	delivery, ok := ResolveVerificationDelivery(plan)
	if !ok {
		return nil, nil
	}
	calls := map[string]*callerTally{}
	for _, s := range selected {
		calls[s.Target] = &callerTally{processes: make(map[string]callerProcess), expected: make(map[string]string)}
	}
	for _, a := range artifacts {
		tallyCallerProcesses(delivery, a, true, calls)
	}
	for _, a := range history.Selected {
		tallyCallerProcesses(delivery, a, true, calls)
	}
	for _, a := range history.Attempts {
		tallyCallerProcesses(delivery, a, false, calls)
	}
	tallyAdditionalCalls(delivery, calls, history.Planner, "")
	var eligible []CallerObservation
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
		eligible = append(eligible, s)
		t := calls[s.Target]
		for id, binding := range t.expected {
			if p, found := t.processes[id]; !found || p.binding != binding {
				t.conflict = true
			}
		}
	}
	return eligible, calls
}

// A requested observation is independent of assertion quality. Only a
// current delivery's actual process may discharge it, not a prediction,
// registered test, printed constant, or a receipt from a different edit.
func callerObservationItems(plan *ChangePlan, artifacts []VerificationProofArtifact, history VerificationCallerHistory) []VerificationProofLedgerItem {
	selected, calls := callerInventory(plan, artifacts, history)
	var rows []VerificationProofLedgerItem
	for _, s := range selected {
		row := VerificationProofLedgerItem{
			ID: "caller:" + s.Target, Kind: "caller_observation", Source: "verification_probe",
			PlanID: plan.ID, Path: s.Path, Status: VerificationProofLedgerItemMissing,
			ReasonCode: "caller_observation_missing",
			Detail:     "Directly import and call once in a Python probe; report the observed return. Do not invent an expected value.",
		}
		t := calls[s.Target]
		switch {
		case history.Incomplete || t.conflict || t.missingCount:
			row.Status, row.ReasonCode, row.Detail = VerificationProofLedgerItemUnverified, "caller_history_incomplete", "Incomplete or conflicting execution receipts; do not repeat automatically."
			if t.missingCount && !history.Incomplete && !t.conflict && t.count > 0 {
				row.ObservedCallsLowerBound = t.count
				row.Detail = fmt.Sprintf("At least %d call(s) observed; some processes lack counts. Do not repeat automatically.", t.count)
			}
		case t.count > 0:
			row.ObservedCalls = t.count
			row.Status, row.ReasonCode, row.Detail = VerificationProofLedgerItemUnverified, "caller_observation_ambiguous", fmt.Sprintf("%d function call(s) observed; exactly one successful direct call with the requested input and return was not established. Do not repeat automatically.", t.count)
			if t.count > 1 {
				row.RepeatedDirectReturn = t.repeatedReturn()
			}
			for id, process := range t.processes {
				c := process.call
				if t.count == 1 && process.proved && c.Count == 1 && c.Matched && c.Value != nil {
					row.Status, row.ReasonCode, row.EvidenceRef = VerificationProofLedgerItemCovered, "caller_observed", id
					row.Detail = fmt.Sprintf("%s = %d", s.Target, *c.Value)
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// SpentCallerObservations is a restriction only. Reuse the ledger's physical
// process tally across all channels, not a probe ID or an assertion result.
// An unknown count is not a positive measurement.
func SpentCallerObservations(plan *ChangePlan, history VerificationCallerHistory) []CallerObservation {
	selected, calls := callerInventory(plan, nil, history)
	var spent []CallerObservation
	for _, c := range selected {
		if t := calls[c.Target]; !t.conflict && t.count > 0 {
			spent = append(spent, c)
		}
	}
	return spent
}

func RenderCallerObservations(plan *ChangePlan, report *ChangeReport, zh bool) string {
	// Agent prompts only receive positive observations from this report;
	// a stale or unbound process has no presentation authority.
	return renderCallerObservations(plan, report, VerificationCallerHistory{}, zh, false)
}

func RenderWorkflowCallerObservations(plan *ChangePlan, report *ChangeReport, history VerificationCallerHistory, zh bool) string {
	return renderCallerObservations(plan, report, history, zh, true)
}

func renderCallerObservations(plan *ChangePlan, report *ChangeReport, history VerificationCallerHistory, zh, workflow bool) string {
	var lines []string
	for _, row := range callerObservationItems(plan, []VerificationProofArtifact{{Plan: plan, Report: report}}, history) {
		if workflow && row.Status == VerificationProofLedgerItemUnverified {
			target := strings.TrimPrefix(row.ID, "caller:")
			label := "Call count could not be verified"
			if zh {
				label = "调用次数无法核实"
			}
			if n := row.ObservedCallsLowerBound; n > 0 {
				label = fmt.Sprintf("Observed at least %d function call(s); total call count could not be verified", n)
				if zh {
					label = fmt.Sprintf("至少观测到函数调用 %d 次，总次数无法核实", n)
				}
			} else if row.ObservedCalls > 0 {
				label = fmt.Sprintf("Observed %d function call(s); single direct call not verified", row.ObservedCalls)
				if zh {
					label = fmt.Sprintf("观测到函数调用 %d 次，不满足单次实测证明要求", row.ObservedCalls)
				}
				if v := row.RepeatedDirectReturn; v != nil {
					label = fmt.Sprintf("Called %d times; all returned %d. The single-call requirement was not met.", row.ObservedCalls, *v)
					if zh {
						label = fmt.Sprintf("实际调用 %d 次，均返回 %d；不满足只调用一次的要求。", row.ObservedCalls, *v)
					}
				}
			}
			lines = append(lines, target+": "+label)
		}
		if row.Status != VerificationProofLedgerItemCovered {
			continue
		}
		label := "Observed return (direct call in the supplied evidence, not an assertion): "
		if zh {
			label = "实测返回值（直接调用一次，不代表断言通过）："
		}
		lines = append(lines, label+row.Detail)
	}
	return strings.Join(lines, "\n")
}
