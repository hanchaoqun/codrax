package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// What a finalizer request contains is decided by the dispatch's inputs. How
// long the host took to build it decides nothing: a wall clock is a noisy
// signal, and the units a slow construction used to drop are facts and
// boundaries, not optional guidance. Only a cancelled dispatch stops building,
// and then nothing is measured against the allocation or handed to the model.

var errDynamicContextRequestCaptured = errors.New("captured first request")

const (
	dynamicContextRuleSynthesis = "CURRENT_SYNTHESIS_OF_THE_ACCEPTED_INVESTIGATION"
	dynamicContextRuleNote      = "INDEPENDENT_BOUNDARY_OF_THE_ACCEPTED_INVESTIGATION"
)

// dynamicContextRuleState prepares one finalizer state in which both
// second-pass units have something to say: a trace ledger with an event
// inventory and its optional preview, and an accepted investigation with a
// current synthesis and an independent note. Every dispatch of a test runs on
// this one state, so two requests can differ only by what a dispatch decided.
func dynamicContextRuleState(t *testing.T) *types.AgentContext {
	t.Helper()
	ctx, _ := eventMemberScopeHMC237Context(t)
	artifacts := *ctx.Mutable.TurnAArtifacts()
	artifacts.InvestigationNotes = []string{dynamicContextRuleSynthesis, dynamicContextRuleNote}
	artifacts.AcceptedClosureReason, artifacts.AcceptedResultKind = dynamicContextRuleSynthesis, "resolved"
	ctx.Mutable.SetTurnAArtifacts(artifacts)
	ctx.Mutable.SetInvestigationComplete(dynamicContextRuleSynthesis)
	ctx.Mutable.SetInvestigationResultKind("resolved")
	// A dispatch does not inherit the plan the fixture compiled while it
	// collected its facts.
	return ctx.ShallowClone()
}

// dynamicContextRoomyWindow is a context window whose allocation has room for
// every unit of the rule state, the optional preview included.
const dynamicContextRoomyWindow = 2000000

// dynamicContextPressuredWindow is a context window whose allocation still
// holds the request that roomy sent, but too tightly to prefer the optional
// preview: the dispatch publishes the preview's not-published form instead.
func dynamicContextPressuredWindow(roomy dynamicContextDispatch) int {
	return (roomy.requestSize*5 + 15) / 16
}

// dynamicContextDispatch is what one finalizer dispatch did up to its first
// request: whether the adapter was reached, with which bytes, and which
// checkpoints the dispatch's clock was asked at.
type dynamicContextDispatch struct {
	sent        int
	err         error
	messages    []llm.Message
	tools       []llm.ToolSchema
	request     []byte
	requestSize int
	dynamic     string
	checkpoints []DynamicContextCheckpoint
	eval        *answerDocumentEvaluator
}

// dispatchFinalizer runs the public finalizer entry on ctx with an adapter
// that declares the given context window and stops the run at its first
// request. clock answers the n-th checkpoint of the dispatch; nil never
// reports any time.
func dispatchFinalizer(t *testing.T, ctx *types.AgentContext, sk *skill.Config, window int, clock func(n int, at DynamicContextCheckpoint) time.Duration) dynamicContextDispatch {
	t.Helper()
	capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errDynamicContextRequestCaptured}, window: window}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	var run dynamicContextDispatch
	finalizer := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
		AgentSettings: types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
		FinalizerDynamicContextClock: func(at DynamicContextCheckpoint) time.Duration {
			n := len(run.checkpoints)
			run.checkpoints = append(run.checkpoints, at)
			if clock == nil {
				return 0
			}
			return clock(n, at)
		}}).(*BaseAgent)
	_, run.err = finalizer.Execute(ctx, sk)
	run.sent = capture.calls
	run.eval = finalizer.eval.(*answerDocumentEvaluator)
	if capture.calls > 0 {
		body, err := json.Marshal(struct {
			Messages []llm.Message
			Tools    []llm.ToolSchema
		}{capture.messages, capture.tools})
		if err != nil {
			t.Fatal(err)
		}
		run.messages, run.tools = capture.messages, capture.tools
		run.request, run.requestSize = body, llm.EstimateRequestBytes(capture.messages, capture.tools)
		run.dynamic = hmc326DynamicRequestMessage(t, capture)
	}
	return run
}

// expiredFrom reports a time past the threshold from the n-th checkpoint of
// the dispatch on, and no time before it.
func expiredFrom(n int) func(int, DynamicContextCheckpoint) time.Duration {
	return func(at int, _ DynamicContextCheckpoint) time.Duration {
		if at >= n {
			return answerDocDynamicSoftBudget + time.Nanosecond
		}
		return 0
	}
}

func sameCheckpoints(a, b []DynamicContextCheckpoint) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// assertSentComplete is the invariant of every request that reaches the
// adapter: no unit of its dynamic context is recorded as not executed.
func assertSentComplete(t *testing.T, name string, run dynamicContextDispatch) {
	t.Helper()
	if run.eval.dynamicContextStopped() != nil || len(run.eval.dynamicUnitsNotExecuted) != 0 {
		t.Errorf("%s: a request reached the adapter although construction stopped: err=%v not_executed=%v", name, run.eval.dynamicContextStopped(), run.eval.dynamicUnitsNotExecuted)
	}
	if receipt := run.eval.promptBudget; receipt != nil && (receipt.DynamicUnexecutedGroups != 0 || len(receipt.UnitsNotExecuted) != 0) {
		t.Errorf("%s: the receipt of a sent request names units not executed: count=%d units=%v", name, receipt.DynamicUnexecutedGroups, receipt.UnitsNotExecuted)
	}
}

// receiptLine is the dispatch's byte receipt as the operator log carries it.
func receiptLine(t *testing.T, run dynamicContextDispatch) string {
	t.Helper()
	line, err := json.Marshal(run.eval.promptBudget)
	if err != nil {
		t.Fatal(err)
	}
	return string(line)
}

// The clock is made to pass the threshold at every checkpoint of the dispatch
// in turn. Whichever checkpoint that is, the request handed to the adapter is
// byte for byte the one built when the clock never reports any time, and so
// is the dispatch's receipt.
func TestFinalizerRequestIsTheSameWhateverTheDispatchClockReports(t *testing.T) {
	ctx := dynamicContextRuleState(t)
	sk := traceTeachingSkill(t, "answer-document-skill")
	roomy := dispatchFinalizer(t, ctx, sk, dynamicContextRoomyWindow, nil)
	if roomy.sent != 1 || !errors.Is(roomy.err, errDynamicContextRequestCaptured) {
		t.Fatalf("fixture: the roomy request was not captured: sent=%d err=%v", roomy.sent, roomy.err)
	}
	for _, plan := range []struct {
		name             string
		window           int
		previewPublished bool
	}{
		{"an allocation with room for every unit", dynamicContextRoomyWindow, true},
		// Here the dispatch makes one more decision, by bytes: its optional
		// preview is not published. The clock moves that decision as little as
		// it moves any unit.
		{"an allocation that leaves the optional preview unpublished", dynamicContextPressuredWindow(roomy), false},
	} {
		t.Run(plan.name, func(t *testing.T) {
			complete := dispatchFinalizer(t, ctx, sk, plan.window, nil)
			if complete.sent != 1 || !errors.Is(complete.err, errDynamicContextRequestCaptured) {
				t.Fatalf("the complete request was not captured: sent=%d err=%v", complete.sent, complete.err)
			}
			for _, heading := range []string{"## Observation Ledger\n", "## Investigation Narrative Handoff\n", "## Submission Checklist\n"} {
				if !strings.Contains(complete.dynamic, heading) {
					t.Fatalf("fixture: the complete request lacks %q", heading)
				}
			}
			if published := strings.Contains(complete.dynamic, "### Trace Event Search Inventories\n"); published != plan.previewPublished {
				t.Fatalf("fixture: optional preview published = %v, want %v", published, plan.previewPublished)
			}
			firstPass, secondPass := 0, 0
			for _, at := range complete.checkpoints {
				if at.Deferred {
					secondPass++
				} else {
					firstPass++
				}
			}
			if firstPass < len(answerDocDynamicContextUnits) || secondPass != 2 {
				t.Fatalf("fixture: the dispatch must report checkpoints of every unit and of both second-pass units, got %d and %d", firstPass, secondPass)
			}
			assertSentComplete(t, "complete", complete)
			// The state is dispatched in place: a second dispatch that is told the
			// same builds the same bytes, so any difference below comes from the
			// clock.
			if again := dispatchFinalizer(t, ctx, sk, plan.window, nil); !bytes.Equal(again.request, complete.request) {
				t.Fatalf("fixture: two dispatches of one state with the same clock differ (%d and %d bytes)", len(again.request), len(complete.request))
			}

			changed := 0
			for n := range complete.checkpoints {
				at := complete.checkpoints[n]
				name := fmt.Sprintf("clock passes the threshold at checkpoint %d (%s, second pass %v)", n, at.Unit, at.Deferred)
				run := dispatchFinalizer(t, ctx, sk, plan.window, expiredFrom(n))
				if run.sent != 1 || !errors.Is(run.err, errDynamicContextRequestCaptured) {
					t.Errorf("%s: the request did not reach the adapter: sent=%d err=%v", name, run.sent, run.err)
					changed++
					continue
				}
				if !bytes.Equal(run.request, complete.request) {
					changed++
					missing := 0
					for _, line := range strings.Split(complete.dynamic, "\n") {
						if strings.HasPrefix(line, "## ") && !strings.Contains(run.dynamic, line+"\n") {
							missing++
						}
					}
					t.Errorf("%s: the request changed: %d bytes instead of %d, %d of the complete request's sections missing, budget note present=%v",
						name, run.requestSize, complete.requestSize, missing, strings.Contains(run.dynamic, "## Dynamic Prompt Budget"))
					continue
				}
				if !sameCheckpoints(run.checkpoints, complete.checkpoints) {
					t.Errorf("%s: the dispatch asked its clock at %d checkpoints, the complete one at %d", name, len(run.checkpoints), len(complete.checkpoints))
				}
				if got, want := receiptLine(t, run), receiptLine(t, complete); got != want {
					t.Errorf("%s: the receipt changed:\n got %s\nwant %s", name, got, want)
				}
				assertSentComplete(t, name, run)
			}
			if changed > 0 {
				t.Errorf("the clock changed the request at %d of %d checkpoints", changed, len(complete.checkpoints))
			}
		})
	}
}

// A ledger with business accounts and measurement tables is as indifferent to
// the clock as the small one above: the units that carry them are the ones a
// slow construction used to lose.
func TestFinalizerRequestWithBusinessAccountsIsTheSameWhateverTheDispatchClockReports(t *testing.T) {
	ctx, path := hmc323BusinessBudgetContext(t)
	hmc320BusinessQuery(t, ctx, path, map[string]any{"view": "event_search", "time_start": 5.0, "time_end": 5.4, "limit": 40})
	sk := traceTeachingSkill(t, "answer-document-skill")
	complete := dispatchFinalizer(t, ctx, sk, dynamicContextRoomyWindow, nil)
	if complete.sent != 1 || !errors.Is(complete.err, errDynamicContextRequestCaptured) {
		t.Fatalf("the complete request was not captured: sent=%d err=%v", complete.sent, complete.err)
	}
	for _, heading := range []string{"## Observation Ledger\n", "### Trace Event Search Inventories\n", "## Submission Checklist\n"} {
		if !strings.Contains(complete.dynamic, heading) {
			t.Fatalf("fixture: the complete request lacks %q", heading)
		}
	}
	if !strings.Contains(complete.dynamic, "RepeatedBusiness") {
		t.Fatal("fixture: the complete request lacks the business accounts of its ledger")
	}
	secondPassBegins := -1
	for n, at := range complete.checkpoints {
		if at.Deferred {
			secondPassBegins = n
			break
		}
	}
	if secondPassBegins <= 0 {
		t.Fatal("fixture: the dispatch reported no second-pass checkpoint")
	}
	for _, from := range []int{0, secondPassBegins} {
		at := complete.checkpoints[from]
		name := fmt.Sprintf("clock past the threshold from checkpoint %d (%s, second pass %v) on", from, at.Unit, at.Deferred)
		run := dispatchFinalizer(t, ctx, sk, dynamicContextRoomyWindow, expiredFrom(from))
		if run.sent != 1 || !bytes.Equal(run.request, complete.request) {
			t.Errorf("%s: the request changed: sent=%d err=%v, %d bytes instead of %d", name, run.sent, run.err, run.requestSize, complete.requestSize)
			continue
		}
		assertSentComplete(t, name, run)
	}
}

// cancelAt cancels the dispatch while it answers the first checkpoint that
// names the unit in the given pass.
func cancelAt(cancel context.CancelFunc, unit dynamicContextUnit, secondPass bool) func(int, DynamicContextCheckpoint) time.Duration {
	fired := false
	return func(_ int, at DynamicContextCheckpoint) time.Duration {
		if !fired && at.Unit == string(unit.ID) && at.Deferred == secondPass {
			fired = true
			cancel()
		}
		return 0
	}
}

func unitNames(units []dynamicContextUnitNotExecuted) string {
	names := make([]string, 0, len(units))
	for _, unit := range units {
		names = append(names, string(unit.Unit))
	}
	return strings.Join(names, ",")
}

func tableNames(units []dynamicContextUnit) string {
	names := make([]string, 0, len(units))
	for _, unit := range units {
		names = append(names, string(unit.ID))
	}
	return strings.Join(names, ",")
}

func tableAfter(t *testing.T, unit dynamicContextUnit) []dynamicContextUnit {
	t.Helper()
	for i, registered := range answerDocDynamicContextUnits {
		if registered.ID == unit.ID {
			return answerDocDynamicContextUnits[i+1:]
		}
	}
	t.Fatalf("unit %q is not registered", unit.ID)
	return nil
}

// A cancelled dispatch stops at the next unit boundary and returns the
// context's error. The request it was building is never measured against the
// allocation and never handed to the adapter, and the receipt names every
// unit that was not executed.
func TestFinalizerDispatchCancelledWhileBuildingItsContextSendsNothing(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	const roomy = dynamicContextRoomyWindow
	ledger, narrative := dynamicUnitObservationLedger, dynamicUnitInvestigationNarrativeHandoff
	cases := []struct {
		name   string
		window int
		// at is the unit during whose checkpoint the cancellation arrives, in
		// the first or the second pass; nil cancels before the dispatch starts.
		at         *dynamicContextUnit
		secondPass bool
		// notExecuted is the exact list, in registration order.
		notExecuted string
	}{
		{name: "before the dispatch starts", window: roomy,
			notExecuted: tableNames(answerDocDynamicContextUnits)},
		// The truncated request of a cancelled dispatch would be far over a
		// small allocation: the cancellation is reported, not a refusal by size.
		{name: "before the dispatch starts, with an allocation the static request already exceeds", window: 1000,
			notExecuted: tableNames(answerDocDynamicContextUnits)},
		// Without a known window there is no byte receipt; the dispatch still
		// records what it did not build and sends nothing.
		{name: "before the dispatch starts, without a known context window", window: 0,
			notExecuted: tableNames(answerDocDynamicContextUnits)},
		// The unit being built when the cancellation arrives is finished; the
		// boundary after it stops the first pass before the ledger's position.
		{name: "in the first pass, before the second-pass units have a position", window: roomy, at: &dynamicUnitRuntimeTraceDecisionHandoff,
			notExecuted: tableNames(tableAfter(t, dynamicUnitRuntimeTraceDecisionHandoff))},
		// The ledger already has its position and is never rendered; the
		// narrative group lies after the stop.
		{name: "in the first pass, after the ledger has its position", window: roomy, at: &dynamicUnitAcceptedClosure,
			notExecuted: tableNames(append([]dynamicContextUnit{ledger}, tableAfter(t, dynamicUnitAcceptedClosure)...))},
		// The ledger is being rendered when the cancellation arrives; the
		// group after it is not started.
		{name: "in the second pass, while the ledger is rendered", window: roomy, at: &ledger, secondPass: true,
			notExecuted: tableNames([]dynamicContextUnit{narrative})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := dynamicContextRuleState(t)
			cancelled, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx.Ctx = cancelled
			var clock func(int, DynamicContextCheckpoint) time.Duration
			if c.at == nil {
				cancel()
			} else {
				clock = cancelAt(cancel, *c.at, c.secondPass)
			}
			run := dispatchFinalizer(t, ctx, sk, c.window, clock)
			if run.sent != 0 {
				t.Fatalf("the adapter received the request of a cancelled dispatch: %d bytes, dynamic message %d bytes", run.requestSize, len(run.dynamic))
			}
			if !errors.Is(run.err, context.Canceled) {
				t.Fatalf("the dispatch must return the context's error, got %v", run.err)
			}
			if !errors.Is(run.eval.dynamicContextStopped(), context.Canceled) {
				t.Fatalf("the dispatch did not record why construction stopped: %v", run.eval.dynamicContextStopped())
			}
			if got := unitNames(run.eval.dynamicUnitsNotExecuted); got != c.notExecuted {
				t.Fatalf("units not executed:\n got %s\nwant %s", got, c.notExecuted)
			}
			for _, unit := range run.eval.dynamicUnitsNotExecuted {
				if unit.Reason != dynamicContextStopCancelled {
					t.Fatalf("unit %q not executed for reason %q, want %q", unit.Unit, unit.Reason, dynamicContextStopCancelled)
				}
			}
			receipt := run.eval.promptBudget
			if c.window == 0 {
				if receipt != nil {
					t.Fatal("fixture: a dispatch without a known window has no byte receipt")
				}
				return
			}
			if receipt == nil || unitNames(receipt.UnitsNotExecuted) != c.notExecuted || receipt.DynamicUnexecutedGroups != len(receipt.UnitsNotExecuted) {
				t.Fatalf("the receipt does not name the units not executed: %+v", receipt)
			}
			line, err := json.Marshal(receipt)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(line), `"units_not_executed":[{"unit":"`) || !strings.Contains(string(line), `"reason":"cancelled"}`) {
				t.Fatalf("the operator's receipt line does not carry the typed list: %s", line)
			}
		})
	}
}

// The end of construction is a boundary too. A cancellation that arrives when
// no unit boundary is left, while the last unit is built or right after it,
// finds every unit executed, and the dispatch still sends nothing: it returns
// the context's error before its request is measured, and names no unit as
// not executed.
func TestFinalizerDispatchCancelledAfterItsLastUnitBoundarySendsNothing(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	for _, c := range []struct {
		name   string
		window int
		// refused says the complete request of this dispatch is over its
		// allocation: without the cancellation it ends in a refusal by size.
		refused bool
	}{
		// The last boundary of a dispatch with a byte allocation precedes the
		// last group of its second pass.
		{name: "with a byte allocation", window: dynamicContextRoomyWindow},
		// The cancellation is reported, not the refusal: a withdrawn dispatch
		// is not measured.
		{name: "with an allocation the complete request exceeds", window: 1000, refused: true},
		// Without a known window there is no second pass: the last boundary
		// follows the last registered unit.
		{name: "without a known context window", window: 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := dynamicContextRuleState(t)
			whole := dispatchFinalizer(t, ctx, sk, c.window, nil)
			if len(whole.checkpoints) == 0 {
				t.Fatal("fixture: the dispatch reported no checkpoint")
			}
			var tooLarge *AnswerContextByteBudgetError
			if refused := whole.sent == 0 && errors.As(whole.err, &tooLarge); refused != c.refused || (!c.refused && whole.sent != 1) {
				t.Fatalf("fixture: the uncancelled dispatch: sent=%d err=%v, refused by size want %v", whole.sent, whole.err, c.refused)
			}
			last := len(whole.checkpoints) - 1
			cancelled, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx.Ctx = cancelled
			// A boundary reads the context before it reads the clock, so a
			// cancellation raised by the last clock reading has no boundary
			// left to be seen at.
			run := dispatchFinalizer(t, ctx, sk, c.window, func(n int, _ DynamicContextCheckpoint) time.Duration {
				if n == last {
					cancel()
				}
				return 0
			})
			if !sameCheckpoints(run.checkpoints, whole.checkpoints) {
				t.Fatalf("fixture: the cancelled dispatch must pass every boundary: %d checkpoints of %d", len(run.checkpoints), len(whole.checkpoints))
			}
			if run.sent != 0 {
				t.Fatalf("the adapter received the request of a cancelled dispatch: %d bytes", run.requestSize)
			}
			if !errors.Is(run.err, context.Canceled) {
				t.Fatalf("the dispatch must return the context's error, got %v", run.err)
			}
			if !errors.Is(run.eval.dynamicContextStopped(), context.Canceled) {
				t.Fatalf("the dispatch did not record why it sent nothing: %v", run.eval.dynamicContextStopped())
			}
			if len(run.eval.dynamicUnitsNotExecuted) != 0 {
				t.Fatalf("every unit was executed, yet the dispatch names units not executed: %s", unitNames(run.eval.dynamicUnitsNotExecuted))
			}
			receipt := run.eval.promptBudget
			if c.window == 0 {
				if receipt != nil {
					t.Fatal("fixture: a dispatch without a known window has no byte receipt")
				}
				return
			}
			if receipt == nil || receipt.DynamicUnexecutedGroups != 0 || len(receipt.UnitsNotExecuted) != 0 {
				t.Fatalf("every unit was executed, yet the receipt names units not executed: %+v", receipt)
			}
		})
	}
}

// The operator is told once where a cancelled dispatch stopped: at the unit
// boundary that saw the cancellation, or after the last unit. The boundaries
// the dispatch still passes afterwards do not say it again.
func TestFinalizerDispatchCancelledWhileBuildingItsContextReportsOnceWhereItStopped(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	stopReports := func(log string) []string {
		var lines []string
		for _, line := range strings.Split(log, "\n") {
			if strings.Contains(line, "phase=prompt_dynamic_instruction") && strings.Contains(line, " canceled ") {
				lines = append(lines, line)
			}
		}
		return lines
	}
	whole := dispatchFinalizer(t, dynamicContextRuleState(t), sk, dynamicContextRoomyWindow, nil)
	if whole.sent != 1 {
		t.Fatalf("fixture: the complete request was not captured: %v", whole.err)
	}
	last := len(whole.checkpoints) - 1
	for _, c := range []struct {
		name  string
		clock func(context.CancelFunc) func(int, DynamicContextCheckpoint) time.Duration
		want  string
	}{
		// The ledger has its position when the first pass stops, so the second
		// pass still passes that group's boundary under the same cancellation.
		{"at a unit boundary of the first pass", func(cancel context.CancelFunc) func(int, DynamicContextCheckpoint) time.Duration {
			return cancelAt(cancel, dynamicUnitAcceptedClosure, false)
		}, "section=" + string(dynamicUnitAcceptedClosure.ID) + " stage=finalize canceled err=context canceled"},
		{"after the last unit boundary", func(cancel context.CancelFunc) func(int, DynamicContextCheckpoint) time.Duration {
			return func(n int, _ DynamicContextCheckpoint) time.Duration {
				if n == last {
					cancel()
				}
				return 0
			}
		}, "stage=finalize canceled after the last unit err=context canceled"},
	} {
		t.Run(c.name, func(t *testing.T) {
			logs := withTempDebugLogger(t)
			ctx := dynamicContextRuleState(t)
			cancelled, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx.Ctx = cancelled
			run := dispatchFinalizer(t, ctx, sk, dynamicContextRoomyWindow, c.clock(cancel))
			if run.sent != 0 || !errors.Is(run.err, context.Canceled) {
				t.Fatalf("fixture: the cancelled dispatch must send nothing and return the context's error: sent=%d err=%v", run.sent, run.err)
			}
			lines := stopReports(logs())
			if len(lines) != 1 || !strings.Contains(lines[0], c.want) {
				t.Fatalf("the dispatch must report once where it stopped (%q), got %d lines:\n%s", c.want, len(lines), strings.Join(lines, "\n"))
			}
		})
	}
}

// What stopped one dispatch belongs to that dispatch. An agent that was
// cancelled while it built a context builds its next one to the end and sends
// it.
func TestFinalizerDispatchAfterACancelledOneSendsItsCompleteRequest(t *testing.T) {
	ctx := dynamicContextRuleState(t)
	sk := traceTeachingSkill(t, "answer-document-skill")
	complete := dispatchFinalizer(t, ctx, sk, dynamicContextRoomyWindow, nil)
	if complete.sent != 1 {
		t.Fatalf("the complete request was not captured: %v", complete.err)
	}

	capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errDynamicContextRequestCaptured}, window: dynamicContextRoomyWindow}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	finalizer := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
		AgentSettings: types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce}}).(*BaseAgent)
	eval := finalizer.eval.(*answerDocumentEvaluator)

	live := ctx.Ctx
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	ctx.Ctx = cancelled
	if _, err := finalizer.Execute(ctx, sk); capture.calls != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("fixture: the cancelled dispatch must send nothing and return the context's error: sent=%d err=%v", capture.calls, err)
	}
	if eval.dynamicContextStopped() == nil || len(eval.dynamicUnitsNotExecuted) == 0 {
		t.Fatal("fixture: the cancelled dispatch recorded neither its stop nor the units it did not build")
	}

	ctx.Ctx = live
	if _, err := finalizer.Execute(ctx, sk); capture.calls != 1 || !errors.Is(err, errDynamicContextRequestCaptured) {
		t.Fatalf("the dispatch after a cancelled one did not reach the adapter: sent=%d err=%v", capture.calls, err)
	}
	if eval.dynamicContextStopped() != nil || len(eval.dynamicUnitsNotExecuted) != 0 {
		t.Errorf("the dispatch after a cancelled one still carries its stop: err=%v not_executed=%v", eval.dynamicContextStopped(), eval.dynamicUnitsNotExecuted)
	}
	if receipt := eval.promptBudget; receipt == nil || receipt.DynamicUnexecutedGroups != 0 || len(receipt.UnitsNotExecuted) != 0 {
		t.Errorf("the receipt of the dispatch after a cancelled one names units not executed: %+v", receipt)
	}
	body, err := json.Marshal(struct {
		Messages []llm.Message
		Tools    []llm.ToolSchema
	}{capture.messages, capture.tools})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(body, complete.request) {
		t.Errorf("the request after a cancelled dispatch is not the complete one: %d bytes instead of %d", len(body), len(complete.request))
	}
}

// The receipt of a sent request does not grow a key: tooling that compares a
// receipt with a recorded one sees the same fields as before.
func TestFinalizerReceiptOfACompleteRequestHasNoListOfUnitsNotExecuted(t *testing.T) {
	ctx := dynamicContextRuleState(t)
	run := dispatchFinalizer(t, ctx, traceTeachingSkill(t, "answer-document-skill"), dynamicContextRoomyWindow, expiredFrom(0))
	if run.sent != 1 || run.eval.promptBudget == nil {
		t.Fatalf("fixture: the request must be sent with a byte receipt: sent=%d err=%v", run.sent, run.err)
	}
	line := receiptLine(t, run)
	if strings.Contains(line, "units_not_executed") || !strings.Contains(line, `"dynamic_groups_not_executed":0`) {
		t.Fatalf("receipt of a complete request: %s", line)
	}
}
