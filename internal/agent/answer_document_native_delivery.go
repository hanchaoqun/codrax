package agent

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func renderAcceptedNativeAnswerDisplay(ctx *types.AgentContext, view *types.AnswerSemanticView) string {
	text, _ := acceptedNativeAnswerDisplay(ctx, view, currentNativeDisplayHandoff(ctx))
	return text
}

func currentNativeDisplayHandoff(ctx *types.AgentContext) *types.InvestigationNativeFactHandoff {
	if ctx == nil || ctx.Mutable == nil || ctx.Ctx != nil && ctx.Ctx.Err() != nil {
		return nil
	}
	return ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
}

// Count distinct original addresses per offered view, not mentions, units,
// or preview positions. A support_refs string can never supply an address.
func nativeDisplayCitations(h *types.InvestigationNativeFactHandoff, c *types.RuntimeMeasurementContract) map[investigationOfferedView]map[int]bool {
	if !types.InvestigationNativeRowReferencesCurrent(h, c) {
		return nil
	}
	rows := map[investigationOfferedView]map[int]bool{}
	for _, unit := range h.InterpretationUnits {
		for _, r := range unit.NativeRefs {
			id, kind := c.OfferedSelector(r.ObservationID, r.View)
			k := investigationOfferedView{id, kind}
			if rows[k] == nil {
				rows[k] = map[int]bool{}
			}
			for _, i := range r.RowIndices {
				rows[k][i] = true
			}
		}
	}
	return rows
}

// The same current selectors drive the accepted plan and the per-view hints.
// A stale layout or an investigation-only selection is not an output promise.
func acceptedNativeAnswerDisplay(ctx *types.AgentContext, view *types.AnswerSemanticView, handoff *types.InvestigationNativeFactHandoff) (string, map[investigationOfferedView]bool) {
	if ctx == nil || view == nil {
		return "", nil
	}
	var rm *types.RequestModel
	if ctx.AnalysisIR != nil {
		rm = &ctx.AnalysisIR.RequestModel
	} else if ctx.Mutable != nil {
		rm = ctx.Mutable.RequestModel()
	}
	selected, defaults, unavailable := types.ResolveRuntimeNativeFactDisplay(handoff, rm, view.RuntimeMeasurementContract)
	listed := make(map[investigationOfferedView]bool, len(selected)+len(defaults))
	for _, r := range defaults {
		listed[investigationOfferedView{r.ObservationID, r.View}] = true
	}
	if len(selected) == 0 && unavailable == 0 {
		return "", listed
	}
	var b strings.Builder
	b.WriteString("### Accepted native answer display\n\nThe investigation explicitly selected these current native views for final display. The system preserves every retained row and all notes, independently of the prompt preview budget. Do not retype the values. You may position the same complete view through its supported runtime_measurement surface; a different view, subset, grouped summary or unrelated diagram does not replace it. This display plan grants no dimension, complete-member, source-code or causal authority and does not remove independent interpretation.\n")
	for _, r := range selected {
		listed[investigationOfferedView{r.ObservationID, r.View}] = true
		fmt.Fprintf(&b, "- observation_id=%q view=%q; final_retained_rows=%d; all_notes=%d\n", r.ObservationID, r.View, len(r.BoundTable.Rows), len(r.BoundTable.Notes))
	}
	if unavailable > 0 {
		fmt.Fprintf(&b, "- Previously selected views no longer current: %d. Do not reconstruct them from old prose or preview values; the final display discloses unavailability.\n", unavailable)
	}
	return b.String() + "\n", listed
}
