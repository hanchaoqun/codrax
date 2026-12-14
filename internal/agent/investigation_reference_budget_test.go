package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestNativeRowSpaceCannotBuyAdvisoryText(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "en", types.RuntimeQuestionScopeBoundedFactSet, "")
	selections, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	unit := types.InvestigationInterpretationUnit{Text: "Compare with source.", NativeRefs: refs[:1]}
	h := hmc364CompleteUnit(t, ctx, selections[:1], unit)
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	contexts := investigationNativeReferenceContexts(h, contract)
	preview := func(space int) investigationInterpretationPreview {
		return previewInvestigationFactNarrativeWithRowSpace(h, 900, space, func(s string) string { return s }, true, contexts, nil, nil)
	}
	// The same reference needs more than 900 bytes with its original cells
	// and full limit. Reuse only available space; never strip either one.
	if tight := preview(0); tight.publishedBytes != 0 || !strings.Contains(tight.text, "0 of 1") {
		t.Fatal("oversized unit survived without its complete evidence")
	}
	const extra = 780
	enough := preview(extra)
	if enough.publishedBytes <= 900 || enough.publishedBytes > 900+extra || !strings.Contains(enough.text, "native_reference_limits=") || !strings.Contains(enough.text, `"rows":[[`) {
		t.Fatal("did not keep the complete scope under the combined allowance")
	}
	// Even when evidence space is ample it cannot pay for a longer opinion.
	h.InterpretationUnits[0].Text = strings.Repeat("q", 901)
	if got := preview(2048); got.publishedBytes != 0 || !strings.Contains(got.text, "0 of 1") {
		t.Fatal("row reserve paid for model text")
	}
}
