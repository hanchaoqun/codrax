package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC417PublishedEndpointAdvisoryKeepsLimit(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, refs := hmc364RefsFor(t, ctx, "io_activity", types.RuntimeMeasurementSummary)
	if len(refs) != 5 {
		t.Fatalf("got %d endpoint groups", len(refs))
	}
	u := types.InvestigationInterpretationUnit{
		Text:       strings.Repeat("x", 650),
		Boundaries: []string{strings.Repeat("y", 80)},
		NativeRefs: []types.InvestigationNativeRowReference{refs[3], refs[4], refs[0], refs[1], refs[2]},
	}
	hmc364CompleteUnit(t, ctx, sel, u)
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	checkHMC396ReferenceIndex(t, msg, []types.InvestigationInterpretationUnit{u})
	_, section, ok := strings.Cut(msg, investigationIndexHeading)
	intro, _, found := strings.Cut(section, "observation_ids=")
	if !ok || !found || strings.Count(intro, "Event counts or deltas cannot establish pairs, tail state or residence.") != 1 || !strings.Contains(intro, types.IORequestStateBoundary) {
		t.Fatalf("full source limit not shared at the cited operands: %.640s", intro)
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed trace causal projection")
	}
}

func TestHMC417SharedLimitIsAllOrNothing(t *testing.T) {
	for _, m := range []string{"exact", "short", "window", "selection", "tid", "limit", "incomplete", "unaddressed"} {
		t.Run(m, func(t *testing.T) {
			c := investigationNativeReferenceContext{QueryWindow: "[2,4)", ThreadTID: 13, QuerySelection: "threads", UseLimit: strings.Repeat("limit ", 40), publishedInRequest: true}
			set := publishedInvestigationRows{
				units: []types.InvestigationInterpretationUnit{{
					NativeRefs: []types.InvestigationNativeRowReference{{ObservationID: "a"}, {ObservationID: "b"}},
				}},
				contexts: map[int][]investigationNativeReferenceContext{0: {c, c}},
			}
			other := &set.contexts[0][1]
			switch m {
			case "window":
				other.QueryWindow = "[2,4]"
			case "selection":
				other.QuerySelection = "all"
			case "tid":
				other.ThreadTID++
			case "limit":
				other.UseLimit += "!"
			case "incomplete":
				other.publishedInRequest = false
			case "unaddressed":
				set.units[0].NativeRefs = nil
				set.contexts[0] = nil
			}
			head, body := set.withSharedRowLimit([]int{0}, investigationIndexHeading+"Advisory. text", "rows", 410, 256)
			if m == "short" {
				head, body = set.withSharedRowLimit([]int{0}, investigationIndexHeading+"Advisory. text", "rows", len(investigationIndexHeading), 4)
			}
			if len(head) > 410 || len(body) > 256 || !strings.HasSuffix(head+body, "Advisory. textrows") || strings.Contains(head+body, c.UseLimit) != (m == "exact") {
				t.Fatalf("incorrect optional budget or scope: %q", head+body)
			}
		})
	}
}
