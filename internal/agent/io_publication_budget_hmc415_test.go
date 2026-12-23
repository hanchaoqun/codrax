package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC415CompactPublicationRequiresEveryReferencedView(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	refs[0].RowIndices = []int{2, 0}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare the time without accepted requests.", NativeRefs: refs})
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	contexts := investigationNativeReferenceContexts(h, c)
	for _, full := range []bool{false, true, false} {
		contexts[0][0].publishedInRequest = full
		p := previewInvestigationInterpretationWithReferenceContexts(h, 1800, strings.TrimSpace, true, contexts)
		if p.publishedBytes > 1800 || !strings.Contains(p.text, types.IORequestStateBoundary) ||
			!strings.Contains(p.text, "Address validation does not validate text, arithmetic, causality or diagram notes") ||
			!strings.Contains(p.text, "native_reference_limits=") || !strings.Contains(p.text, "row_notes") {
			t.Fatalf("invalid reference payload (publication %v): %s", full, p.text)
		}
		if full {
			for _, want := range []string{"本组零贡献 4 ms", "本组零贡献 0 ms", "columns_in_referenced_view"} {
				if !strings.Contains(p.text, want) {
					t.Errorf("missing %s in %s", want, p.text)
				}
			}
		} else if !strings.Contains(p.text, "does not certify row publication") || strings.Contains(p.text, "columns_in_referenced_view") {
			t.Fatal("partial publication borrowed a header or lost its warning")
		}
	}
}
