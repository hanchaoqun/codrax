package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC394RowOwnsResidenceAndBalance(t *testing.T) {
	for _, view := range []types.RuntimeMeasurementView{types.RuntimeMeasurementDistribution, types.RuntimeMeasurementMembers} {
		t.Run(string(view), func(t *testing.T) {
			ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
			selected, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, view)
			if len(refs) != 1 {
				t.Fatal("no group census")
			}
			refs[0].RowIndices = []int{0}
			unit := types.InvestigationInterpretationUnit{Text: "Compare arrivals and intersections.", NativeRefs: refs}
			hmc364CompleteUnit(t, ctx, selected, unit)
			msg := dependencyObservationMessages(t, ctx.ShallowClone())
			if !strings.Contains(msg, "a difference of counts alone does not identify excluded members") {
				t.Fatal("missing cross-population interpretation boundary")
			}
			_, tail, ok := strings.Cut(msg, "  native_reference_context=")
			line, _, _ := strings.Cut(tail, "\n")
			var contexts []investigationNativeReferenceContext
			if !ok || json.Unmarshal([]byte(line), &contexts) != nil || len(contexts) != 1 || len(contexts[0].RowDetails) != 1 {
				t.Fatalf("one complete cited row expected: %s", line)
			}
			note := contexts[0].RowDetails[0]
			if !strings.Contains(note, "完整驻留 4–6 ms") || !strings.Contains(note, "窗内发起 6＝配对 3＋未纳入 3；相交配对 4＝窗内发起 3＋窗外发起 1。") || strings.Contains(note, "2–6 ms") {
				t.Fatalf("misplaced group account: %s", note)
			}
		})
	}
}
