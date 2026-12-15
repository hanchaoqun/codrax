package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC403GroupInterpretationDelivery(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	if n := strings.Count(msg, types.IOGroupInterpretationTeaching); n != 1 {
		t.Errorf("group boundary in actual final request %d times", n)
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed causal projection")
	}
	cpu, _ := measurementMemberPublicContext(t)
	if strings.Contains(renderAnswerDocRuntimeMeasurementChoices(cpu), types.IOGroupInterpretationTeaching) {
		t.Fatal("unrelated roster inherited IO reasoning")
	}
}
