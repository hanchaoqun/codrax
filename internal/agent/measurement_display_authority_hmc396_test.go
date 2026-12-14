package agent

import (
	"encoding/json"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC396DisplayIsNotSourceAuthority(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	refs[0].RowIndices = []int{0, 4}
	hmc364CompleteUnit(t, ctx, sel[:1], types.InvestigationInterpretationUnit{Text: "compare groups", NativeRefs: refs[:1]})
	if !types.BindRuntimeMeasurementReceipt(&sel[0], types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract) {
		t.Fatal("missing original")
	}
	current := *sel[0].BoundTable
	var decoded types.RuntimeMeasurementTable
	b, err := json.Marshal(current)
	if err != nil || json.Unmarshal(b, &decoded) != nil {
		t.Fatal("public table round trip")
	}
	p := &answerDocNativePresentationReceipt{}
	p.observeMeasurementView(current, true)
	if !answerDocSeparatedNativeFactHandoff(ctx, p).nativeViewsComplete() ||
		p.measurementViewPresentation(decoded) != (answerDocMeasurementViewPresentation{true, true}) ||
		p.measurementViews[nativeFactHandoffViewKey(decoded)] {
		t.Fatal("public rows and notes should be visible without transferring authority")
	}
	onlyDecoded := &answerDocNativePresentationReceipt{}
	onlyDecoded.observeMeasurementView(decoded, true)
	if answerDocSeparatedNativeFactHandoff(ctx, onlyDecoded).nativeViewsComplete() {
		t.Fatal("serialized copy certified a current publication")
	}
	for _, rows := range []bool{false, true} {
		mixed := cloneNativePresentationReceipt(p)
		mixed.observeMeasurementViewDetails(decoded, rows, !rows)
		if answerDocSeparatedNativeFactHandoff(ctx, mixed).nativeViewsComplete() {
			t.Fatal("an earlier full publication masked a partial display")
		}
		mixed.observeMeasurementView(current, true)
		if mixed.measurementViewPresentation(current) != (answerDocMeasurementViewPresentation{rows, !rows}) {
			t.Fatal("republication upgraded missing components")
		}
	}
}
