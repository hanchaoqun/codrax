package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A finalizer dispatch hands every request to a byte guard before its model.
// A caller that measures requests observes them at that guard: the same
// messages and tool schemas, the guard's reading, and the units of the
// dynamic context as their producers rendered them. Production installs no
// observer and nothing is recorded.

func observedFinalizerRequest(t *testing.T, window int, clock DynamicContextClock) (seen []FinalizerRequest, capture *hmc326BudgetCapture, err error) {
	t.Helper()
	return observedFinalizerRequestUnder(t, nil, window, clock)
}

// observedFinalizerRequestUnder is observedFinalizerRequest for a dispatch
// that runs under the given context; nil keeps the fixture's own.
func observedFinalizerRequestUnder(t *testing.T, dispatch context.Context, window int, clock DynamicContextClock) (seen []FinalizerRequest, capture *hmc326BudgetCapture, err error) {
	t.Helper()
	ctx, path := hmc320BusinessFinalizer(t)
	hmc320BusinessQuery(t, ctx, path, map[string]any{"pid": 700})
	return observedFinalizerRequestOn(t, ctx, dispatch, window, clock)
}

// observedFinalizerRequestOn is observedFinalizerRequestUnder on a given
// finalizer state.
func observedFinalizerRequestOn(t *testing.T, ctx *types.AgentContext, dispatch context.Context, window int, clock DynamicContextClock) (seen []FinalizerRequest, capture *hmc326BudgetCapture, err error) {
	t.Helper()
	if dispatch != nil {
		ctx.Ctx = dispatch
	}
	capture = &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("captured first request")}, window: window}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	finalizer := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
		AgentSettings:                types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
		FinalizerDynamicContextClock: clock,
		FinalizerRequestObserver:     func(request FinalizerRequest) { seen = append(seen, request) }})
	_, err = finalizer.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
	return seen, capture, err
}

// locateDynamicUnits finds every unit's text in the dynamic context in the
// order the units are listed and returns what lies between them.
func locateDynamicUnits(t *testing.T, dynamic string, units []DynamicContextUnit) (between []string) {
	t.Helper()
	at := 0
	for _, unit := range units {
		if unit.Text == "" {
			continue
		}
		i := strings.Index(dynamic[at:], unit.Text)
		if i < 0 {
			t.Fatalf("unit %s (%d bytes) does not stand in the dynamic context after the units listed before it", unit.Unit, len(unit.Text))
		}
		between = append(between, dynamic[at:at+i])
		at += i + len(unit.Text)
	}
	return append(between, dynamic[at:])
}

func TestFinalizerRequestObserverSeesTheRequestTheByteGuardMeasured(t *testing.T) {
	seen, capture, err := observedFinalizerRequest(t, 2000000, nil)
	if capture.calls != 1 || !errors.Is(err, capture.stop) {
		t.Fatalf("first request was not sent: calls=%d err=%v", capture.calls, err)
	}
	if len(seen) != 1 {
		t.Fatalf("the guard measured one request and the observer saw %d", len(seen))
	}
	request := seen[0]
	if request.Refused {
		t.Fatal("a request the guard let through was observed as refused")
	}
	// The observed request is the one the model received, tails included.
	if !reflect.DeepEqual(request.Messages, capture.messages) || !reflect.DeepEqual(request.Tools, capture.tools) {
		t.Fatalf("observed request differs from the request sent: %d/%d messages, %d/%d tools",
			len(request.Messages), len(capture.messages), len(request.Tools), len(capture.tools))
	}
	if last := request.Messages[len(request.Messages)-1]; last.Content == request.DynamicContext {
		t.Fatal("fixture no longer appends a tail after the dynamic context, so it cannot tell the request from its durable history")
	}
	if want := llm.EstimateRequestBytes(capture.messages, capture.tools); request.ContentBytes != want {
		t.Fatalf("observed content bytes %d, the guard's measure of the sent request is %d", request.ContentBytes, want)
	}
	// 2,000,000 tokens of window, one eighth kept free, output cap unknown.
	if want := 2000000*types.BytesPerToken - 2000000*types.BytesPerToken/8; request.AllocationBytes != want {
		t.Fatalf("observed allocation %d, want %d from the adapter's window", request.AllocationBytes, want)
	}
	var receipt struct {
		Allocation int `json:"request_allocation_bytes"`
		Published  int `json:"dynamic_published_bytes"`
	}
	if err := json.Unmarshal(request.Receipt, &receipt); err != nil {
		t.Fatalf("observed receipt: %v", err)
	}
	if receipt.Allocation != request.AllocationBytes || receipt.Published != len(request.DynamicContext) {
		t.Fatalf("receipt allocation %d published %d, observation allocation %d dynamic context %d bytes",
			receipt.Allocation, receipt.Published, request.AllocationBytes, len(request.DynamicContext))
	}
	if dynamic := hmc326DynamicRequestMessage(t, capture); request.DynamicContext != dynamic {
		t.Fatalf("observed dynamic context (%d bytes) is not the dynamic message of the request (%d bytes)", len(request.DynamicContext), len(dynamic))
	}

	// The dynamic context is its units in order, as their producers rendered
	// them. What stands between them is separators and the two texts this
	// dispatch writes outside any unit: the opening note, and the support
	// plan, which its unit computes and the builder writes afterwards.
	between := locateDynamicUnits(t, request.DynamicContext, request.DynamicUnits)
	if !strings.HasPrefix(between[0], "> Note — structural emit-time constraints") {
		t.Fatalf("the text before the first unit is not the opening note: %q", between[0])
	}
	var outside []string
	for _, gap := range between[1:] {
		if text := strings.Trim(gap, "\n"); text != "" {
			outside = append(outside, text)
		}
	}
	if len(outside) != 1 || !strings.HasPrefix(outside[0], "## Typed Answer Support Lanes\n") {
		t.Fatalf("text outside every unit must be the support plan alone, got %d piece(s): %.80q", len(outside), outside)
	}
	byName := map[string]DynamicContextUnit{}
	order := map[string]int{}
	for i, unit := range request.DynamicUnits {
		if _, twice := byName[unit.Unit]; twice {
			t.Fatalf("unit %s is listed twice", unit.Unit)
		}
		byName[unit.Unit], order[unit.Unit] = unit, i
	}
	ledger, ok := byName["observation_ledger"]
	if !ok || !ledger.Deferred || ledger.NotBuilt || ledger.Text == "" {
		t.Fatalf("the ledger must be listed as a second-pass unit with the text it rendered: %+v", DynamicContextUnit{Unit: ledger.Unit, Deferred: ledger.Deferred, NotBuilt: ledger.NotBuilt})
	}
	// The plan's trace-file unit, assembled last, stands before every unit
	// the builder registers.
	firstBuilt := 0
	if _, stated := byName[string(dynamicUnitTraceFilesAndQueryRecords.ID)]; stated {
		if order[string(dynamicUnitTraceFilesAndQueryRecords.ID)] != 0 {
			t.Fatalf("the trace-file unit must stand first: at %d", order[string(dynamicUnitTraceFilesAndQueryRecords.ID)])
		}
		firstBuilt = 1
	}
	if first, ok := byName["retry_state"]; !ok || first.Deferred || order["retry_state"] != firstBuilt {
		t.Fatalf("the first registered unit must be listed first and as a first-pass unit: %+v at %d", first, order["retry_state"])
	}
	if order["observation_ledger"] >= order["submission_checklist"] {
		t.Fatalf("units are not listed in the order they stand in the request: ledger %d, checklist %d", order["observation_ledger"], order["submission_checklist"])
	}
}

func TestFinalizerRequestObserverSeesARefusedRequestThatNoModelReceives(t *testing.T) {
	seen, capture, err := observedFinalizerRequest(t, 20000, nil)
	var refusal *AnswerContextByteBudgetError
	if !errors.As(err, &refusal) || capture.calls != 0 {
		t.Fatalf("a 20,000-token window must refuse the first request locally: calls=%d err=%v", capture.calls, err)
	}
	if len(seen) != 1 || !seen[0].Refused {
		t.Fatalf("the refused request must be observed once, as refused: %d observation(s)", len(seen))
	}
	request := seen[0]
	if request.ContentBytes != refusal.ActualBytes || request.AllocationBytes != refusal.AllocatedBytes {
		t.Fatalf("observation %d/%d, refusal %d/%d", request.ContentBytes, request.AllocationBytes, refusal.ActualBytes, refusal.AllocatedBytes)
	}
	if got := llm.EstimateRequestBytes(request.Messages, request.Tools); got != request.ContentBytes || len(request.Tools) == 0 {
		t.Fatalf("the refused request must be handed over whole: %d bytes in %d messages and %d tools, guard measured %d",
			got, len(request.Messages), len(request.Tools), request.ContentBytes)
	}
	locateDynamicUnits(t, request.DynamicContext, request.DynamicUnits)
}

// Time removes no unit: with the dispatch's clock past the threshold from the
// ledger's second-pass checkpoint on, the observed request lists the ledger
// and the narrative after it as built, like every other unit, and its receipt
// names nothing as not executed. Only cancellation leaves a unit unbuilt, and
// a dispatch cancelled while it builds its context hands no request to its
// guard, so the observer never sees a unit that was not built.
func TestFinalizerRequestObserverSeesNoUnitNotBuiltWhateverTheClockReads(t *testing.T) {
	expired := false
	seen, _, _ := observedFinalizerRequest(t, 2000000, func(at DynamicContextCheckpoint) time.Duration {
		if at.Unit == "observation_ledger" && at.Deferred {
			expired = true
		}
		if expired {
			return answerDocDynamicSoftBudget + time.Nanosecond
		}
		return 0
	})
	if len(seen) != 1 {
		t.Fatalf("observer saw %d requests", len(seen))
	}
	if !expired {
		t.Fatal("fixture: the clock was never asked at the ledger's second-pass checkpoint")
	}
	var ledger, narrative *DynamicContextUnit
	for i := range seen[0].DynamicUnits {
		switch unit := &seen[0].DynamicUnits[i]; unit.Unit {
		case "observation_ledger":
			ledger = unit
		case "investigation_narrative_handoff":
			narrative = unit
		}
		if seen[0].DynamicUnits[i].NotBuilt {
			t.Fatalf("a clock past the threshold left unit %s listed as not built", seen[0].DynamicUnits[i].Unit)
		}
	}
	if ledger == nil || !ledger.Deferred || ledger.Text == "" {
		t.Fatalf("the ledger must be listed as a built second-pass unit with its text whatever the clock reads: %+v", ledger)
	}
	if narrative == nil || !narrative.Deferred {
		t.Fatalf("the narrative after the ledger must be listed as a second-pass unit: %+v", narrative)
	}
	var receipt map[string]any
	if err := json.Unmarshal(seen[0].Receipt, &receipt); err != nil {
		t.Fatalf("observed receipt: %v", err)
	}
	if _, listed := receipt["units_not_executed"]; listed || receipt["dynamic_groups_not_executed"] != float64(0) {
		t.Fatalf("the receipt of an observed request names no unit as not executed: units_not_executed %v, dynamic_groups_not_executed %v",
			receipt["units_not_executed"], receipt["dynamic_groups_not_executed"])
	}
	locateDynamicUnits(t, seen[0].DynamicContext, seen[0].DynamicUnits)

	// Cancelled while the ledger is rendered in the second pass: the ledger
	// is built, the narrative after it is not, and no request reaches the guard.
	cancelled, cancel := context.WithCancel(context.Background())
	defer cancel()
	fired := false
	seen, capture, err := observedFinalizerRequestUnder(t, cancelled, 2000000, func(at DynamicContextCheckpoint) time.Duration {
		if !fired && at.Unit == "observation_ledger" && at.Deferred {
			fired = true
			cancel()
		}
		return 0
	})
	if !fired || !errors.Is(err, context.Canceled) || capture.calls != 0 {
		t.Fatalf("fixture: the dispatch cancelled at the ledger must send nothing and return the context's error: cancelled=%v calls=%d err=%v", fired, capture.calls, err)
	}
	if len(seen) != 0 {
		t.Fatalf("a dispatch cancelled while it built its context handed %d request(s) to its observer", len(seen))
	}
}

func TestFinalizerRequestObserverReportsTheFormAUnitIsCarriedIn(t *testing.T) {
	expanded := func(name string) string { return "## " + name + "\n" + strings.Repeat(name+" row\n", 40) }
	build := func(allocation int) (string, []DynamicContextUnit) {
		trace := newAnswerDocDynamicTrace(&types.AgentContext{})
		trace.recordUnits = true
		trace.promptBudget = &finalizerPromptBudget{Policy: types.FinalizerRequestByteEnforce, RequestAllocationBytes: allocation, DynamicAllocatedBytes: allocation}
		var b strings.Builder
		b.WriteString("opening note\n\n")
		for _, name := range []string{"small", "large"} {
			trace.appendEquivalentSection(&b, dynamicContextUnit{ID: dynamicContextUnitID(name)}, func(bool) finalizerTextProjection {
				compact := "## " + name + " (same rows, short form)\n"
				if name == "small" {
					// Saves little, so the larger saving is taken first.
					compact = expanded(name)[:len(expanded(name))-8]
				}
				return finalizerTextProjection{expanded: expanded(name), compact: compact}
			})
		}
		trace.runSection(dynamicContextUnit{ID: "inline"}, func() { b.WriteString("\n\ninline text of a unit that writes for itself\n") })
		trace.appendSection(&b, dynamicContextUnit{ID: "plain"}, func() string { return "## plain\nrow\n" })
		return trace.finishBudgeted(b.String()), trace.units
	}

	roomy, units := build(1 << 20)
	if len(units) != 4 || units[0].Expanded != "" || units[1].Expanded != "" || units[0].Text != expanded("small") || units[1].Text != expanded("large") {
		t.Fatalf("with room every unit is carried in its expanded form: %d units", len(units))
	}
	if units[2].Unit != "inline" || units[2].Text != "\n\ninline text of a unit that writes for itself\n" {
		t.Fatalf("a unit that writes for itself must be listed with what it wrote: %+v", units[2])
	}
	locateDynamicUnits(t, roomy, units)

	// One byte short of the expanded text: the larger saving alone suffices.
	tight, units := build(len(roomy) - 1)
	if units[0].Text != expanded("small") || units[0].Expanded != "" {
		t.Fatalf("a unit whose short form was not taken must be listed in its expanded form: %+v", units[0])
	}
	if units[1].Text != "## large (same rows, short form)\n" || units[1].Expanded != expanded("large") {
		t.Fatalf("a unit carried in its short form must be listed with both forms: text %q, expanded %d bytes", units[1].Text, len(units[1].Expanded))
	}
	if len(tight) >= len(roomy) {
		t.Fatalf("the short form was not taken: %d bytes, expanded %d", len(tight), len(roomy))
	}
	locateDynamicUnits(t, tight, units)

	// Without an observer nothing is kept.
	trace := newAnswerDocDynamicTrace(&types.AgentContext{})
	var b strings.Builder
	trace.appendSection(&b, dynamicContextUnit{ID: "plain"}, func() string { return "## plain\nrow\n" })
	if trace.finishBudgeted(b.String()); len(trace.units) != 0 {
		t.Fatalf("a dispatch nobody observes kept %d unit(s)", len(trace.units))
	}
}
