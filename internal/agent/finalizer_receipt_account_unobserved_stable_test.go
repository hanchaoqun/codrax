package agent

import (
	"errors"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The account is the plan's, not the observer's: a dispatch nobody observes
// writes the same account of the same request. Both dispatches run on one
// fixture, each on its own shallow clone of it, so the two accounts can
// differ only by what observing the dispatch changes. Two fixtures built one
// after the other differ in their temporary directories, stored-result
// names, publication digests and observed_at stamps, and so in the bytes of
// the units that print them.
func TestFinalizerReceiptAccountIsTheSameObservedOrNot(t *testing.T) {
	logs := withTempDebugLogger(t)
	ctx, path := hmc320BusinessFinalizer(t)
	hmc320BusinessQuery(t, ctx, path, map[string]any{"pid": 700})
	dispatch := func(observe bool) (*hmc326BudgetCapture, []FinalizerRequest) {
		capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("captured first request")}, window: 2000000}
		registry := tool.NewRegistry()
		registry.Register(&tool.EmitAnswerDocument{})
		registry.Register(&tool.EmitAnswerDocumentPatch{})
		var seen []FinalizerRequest
		deps := &Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
			AgentSettings: types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce}}
		if observe {
			deps.FinalizerRequestObserver = func(request FinalizerRequest) { seen = append(seen, request) }
		}
		if _, err := NewFinalizerAgent(deps).Execute(ctx.ShallowClone(), traceTeachingSkill(t, "answer-document-skill")); capture.calls != 1 || !errors.Is(err, capture.stop) {
			t.Fatalf("observe=%v: calls=%d err=%v", observe, capture.calls, err)
		}
		return capture, seen
	}
	_, seen := dispatch(true)
	if len(seen) != 1 {
		t.Fatalf("observed %d requests", len(seen))
	}
	observed := checkPlanAccount(t, seen[0])
	dispatch(false)
	text := logs()
	logged, closed := loggedFirstRequestReceipts(text), loggedClosedReceipts(text)
	if len(logged) != 2 || len(closed) != 2 || closed[0] != string(seen[0].Receipt) {
		t.Fatalf("two dispatches, two plan and two closed receipts, the first closed one the observed one; logged %d and %d", len(logged), len(closed))
	}
	unobserved := decodePlanAccount(t, []byte(logged[1]))
	if len(unobserved.Units) == 0 || len(unobserved.Units) != len(observed.Units) {
		t.Fatalf("the unobserved dispatch accounts for %d units, the observed one for %d", len(unobserved.Units), len(observed.Units))
	}
	for i := range observed.Units {
		if unobserved.Units[i] != observed.Units[i] {
			t.Fatalf("unit %d: observed %+v, unobserved %+v", i, observed.Units[i], unobserved.Units[i])
		}
	}
	if *unobserved.BytesOutsideUnits != *observed.BytesOutsideUnits || unobserved.PublishedBytes != observed.PublishedBytes {
		t.Fatalf("the two accounts of one request differ: %s / %s", logged[0], logged[1])
	}
}
