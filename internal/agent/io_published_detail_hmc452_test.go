package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC452PublishedSupplementStaysWithItsGroup(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	refs[0].RowIndices = []int{2, 0}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare the time without accepted requests.", NativeRefs: refs})
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	contexts := investigationNativeReferenceContexts(h, contract)
	c := &contexts[0][0]
	if len(c.RowDetails) != 2 || len(c.rowDetailCores) != 2 {
		t.Fatal("missing bound producer details")
	}
	for i, note := range []string{"在途并集分2段，最长连续4 ms；本组空档3段。", "在途并集分1段，最长连续10 ms；本组空档0段。"} {
		if c.RowDetails[i] != c.rowDetailCores[i]+note {
			t.Errorf("wrong row or wrong supplement: %s", c.RowDetails[i])
		}
	}
	for _, published := range []bool{false, true, false} {
		c.publishedInRequest = published
		for _, budget := range []int{1800, 8192} {
			p := previewInvestigationInterpretationWithReferenceContexts(h, budget, strings.TrimSpace, true, contexts)
			for i, detail := range c.RowDetails {
				if p.publishedBytes > budget || !strings.Contains(p.text, c.RowNotes[i]) ||
					strings.Contains(p.text, detail) != (budget == 8192) ||
					strings.Contains(p.text, c.rowDetailCores[i]) != (published || budget == 8192) {
					t.Errorf("changed row or reused unoffered detail, published=%t budget=%d row=%d", published, budget, i)
				}
			}
		}
	}
}
