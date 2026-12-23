package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Use the public query and the actual finalizer, including the ledger plan
// with an independent selector budget. A family diagnostic is not another
// quantity that can be added to a group's excluded starts.
func TestHMC448IOInterpretationScope(t *testing.T) {
	for _, scope := range []types.RuntimeQuestionScope{types.RuntimeQuestionScopeBoundedFactSet, types.RuntimeQuestionScopeCausalDiagnosis} {
		ctx, _, _ := ioInFlightPublicContext(t, "zh", scope, "")
		before := string(hmc218CausalProjection(t, ctx))
		for _, prompt := range []string{renderAnswerDocObservationLedger(ctx), dependencyObservationMessages(t, ctx.ShallowClone())} {
			_, account, ok := strings.Cut(prompt, "#### IO In-Flight Measurements\n")
			if !ok {
				t.Fatal("missing in-flight account")
			}
			account, _, _ = strings.Cut(account, "\n###")
			for _, evidence := range []string{"全族窗内发起事件 10，其中获配 7；相交配对 8", "范围内发起=6，其中获配=3；相交完整配对请求=4", "ambiguous_cohorts=1 pairing_suppressed=2"} {
				if !strings.Contains(account, evidence) {
					t.Errorf("missing independent populations: %s", evidence)
				}
			}
			for _, rule := range []string{"paired_starts_in_window is the intersection", "Suppressed starts include those in ambiguous cohorts; never add the cohort count", "Keep gaps and peaks local", types.IORequestStateBoundary} {
				if strings.Count(account, rule) != 1 {
					t.Errorf("%s: missing or repeated interpretation rule: %s", scope, rule)
				}
			}
		}
		if string(hmc218CausalProjection(t, ctx)) != before {
			t.Error("in-flight interpretation changed causal projection")
		}
	}
}
