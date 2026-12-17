package agent

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func renderAcceptedNativeAnswerDisplay(ctx *types.AgentContext, view *types.AnswerSemanticView) string {
	text, _ := acceptedNativeAnswerDisplay(ctx, view)
	return text
}

// The same current selectors drive the accepted plan and the per-view hints.
// A stale layout or an investigation-only selection is not an output promise.
func acceptedNativeAnswerDisplay(ctx *types.AgentContext, view *types.AnswerSemanticView) (string, map[string]bool) {
	if ctx == nil || ctx.Mutable == nil || view == nil || ctx.Ctx != nil && ctx.Ctx.Err() != nil {
		return "", nil
	}
	rm := ctx.Mutable.RequestModel()
	if ctx.AnalysisIR != nil {
		rm = &ctx.AnalysisIR.RequestModel
	}
	selected, unavailable := types.ResolveInvestigationNativeAnswerDisplay(ctx.Mutable.AcceptedInvestigationNativeFactHandoff(), rm, view.RuntimeMeasurementContract)
	if len(selected) == 0 && unavailable == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("### Accepted native answer display\n\nThe investigation explicitly selected these current native views for final display. The system preserves every retained row and all notes, independently of the prompt preview budget. Do not retype the values. You may position the same complete view through its supported runtime_measurement surface; a different view, subset, grouped summary or unrelated diagram does not replace it. This display plan grants no dimension, complete-member, source-code or causal authority and does not remove independent interpretation.\n")
	// §391 B1: an explorer-selected witness is echoed as the selector the
	// request offers for its typed table identity, with that offered view's
	// rows and notes; witnesses of one identity list one selector.
	listed := map[string]bool{}
	for _, r := range selected {
		if offered, ok := view.RuntimeMeasurementContract.OfferedReceipt(r); ok {
			r = offered
		}
		key := r.ObservationID + "\x00" + string(r.View)
		if listed[key] {
			continue
		}
		listed[key] = true
		fmt.Fprintf(&b, "- observation_id=%q view=%q; final_retained_rows=%d; all_notes=%d\n", r.ObservationID, r.View, len(r.BoundTable.Rows), len(r.BoundTable.Notes))
	}
	if unavailable > 0 {
		fmt.Fprintf(&b, "- Previously selected views no longer current: %d. Do not reconstruct them from old prose or preview values; the final display discloses unavailability.\n", unavailable)
	}
	return b.String() + "\n", listed
}
