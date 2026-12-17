package tool

import (
	"encoding/json"

	"github.com/hanchaoqun/codrax/internal/types"
)

// RuntimeMemberSetChoices supplies the same current candidates to Explorer's
// completion schema and the missing-roster repair. Each candidate describes
// one population. Only completionRuntimeMeasurementMemberSets checks whether
// the model's entire selection covers the requested dimensions and windows.
func RuntimeMemberSetChoices(ctx *types.BusContext) []types.AnswerRuntimeMeasurementReceipt {
	if ctx == nil || ctx.Mutable == nil || ctx.AnalysisIR == nil {
		return nil
	}
	rm := &ctx.AnalysisIR.RequestModel
	if !types.RuntimeMeasurementMemberSetDomain(rm, types.BuildRuntimeSourceAnswerAuthoritySnapshotForBusContext(ctx, types.ObservationLedger{})) {
		return nil
	}
	var choices []types.AnswerRuntimeMeasurementReceipt
	for _, table := range types.BuildAnswerSemanticViewForBusContext(ctx).RuntimeMeasurementContract.Choices() {
		if table.CoversMemberSet(rm) {
			choices = append(choices, types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View})
		}
	}
	return choices
}

const runtimeRosterRepairHint = "For the requested list, prefer top-level runtime_measurement_member_sets with matching observation_id/view pairs for every required window and population. native_fact_handoff.runtime_measurements alone does not select a roster. Otherwise supply exact members in aggregate_facts (kind=member_set), or absence_justification for genuine absence."

// A repair can survive a change of query. Keep IDs only in the immediate
// tool result, never in queued guidance. Show all choices or defer to the
// current enum: a truncated list could hide a required window or parent.
func runtimeRosterRepairSummary(choices []types.AnswerRuntimeMeasurementReceipt) string {
	summary := runtimeRosterRepairHint
	if len(choices) <= 16 {
		if b, err := json.Marshal(choices); err == nil && len(b) <= 512 {
			return summary + " Available candidates (choose only relevant pairs): " + string(b)
		}
	}
	return summary + " See the current field's items.enum for exact pairs."
}
