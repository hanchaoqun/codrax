package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The finalizer's wall-clock rule (R-378-5 §D): time removes no unit from a
// request, and a dispatch withdrawn by its caller sends nothing. The tests
// below pin what the lane's own tests leave open: the production clock (no
// clock injected), a cancellation seen at a unit that runs instead of
// rendering text, a dispatch whose deadline passed, a cancellation after the
// last unit boundary while the first iteration builds its tool list, a
// cancellation that arrives while a tool of the first round runs (the later
// request keeps the adapter's cancellation and the salvage), and the progress
// every top-level phase shows while it runs.

// On the production path, with no injected clock and a construction far past
// the slow-construction threshold, every unit of both passes, run units
// included, is built exactly once, in registration order, and nothing is
// recorded as not executed.
func TestFinalizerProductionWallClockPastTheThresholdBuildsEveryUnit(t *testing.T) {
	trace := newAnswerDocDynamicTrace(&types.AgentContext{Stage: types.StageFinalize})
	trace.promptBudget = &finalizerPromptBudget{RequestAllocationBytes: 100000}
	trace.started = time.Now().Add(-answerDocDynamicSoftBudget - time.Minute)
	if trace.clock != nil {
		t.Fatal("fixture: the production path has no injected clock")
	}
	var b strings.Builder
	ran := false
	steps := []dynamicContextUnit{dynamicUnitRetryState, dynamicUnitSemanticView, dynamicUnitClaimBindings, dynamicUnitObservationLedger,
		dynamicUnitAcceptedClosure, dynamicUnitInvestigationNarrativeHandoff, dynamicUnitSupportPlan, dynamicUnitAggregateFacts}
	for _, unit := range steps {
		unit := unit
		var ok bool
		if unit == dynamicUnitSemanticView || unit == dynamicUnitSupportPlan {
			ok = trace.runSection(unit, func() { ran = true; b.WriteString("\n\nrun-" + string(unit.ID)) })
		} else {
			ok = trace.appendSection(&b, unit, func() string { return "text-" + string(unit.ID) })
		}
		if !ok {
			t.Fatalf("the wall clock stopped the first pass at %s", unit.ID)
		}
	}
	got := trace.finishBudgeted(b.String())
	last := -1
	for _, unit := range steps {
		marker := "text-" + string(unit.ID)
		if unit == dynamicUnitSemanticView || unit == dynamicUnitSupportPlan {
			marker = "run-" + string(unit.ID)
		}
		at := strings.Index(got, marker)
		if at <= last || strings.Count(got, marker) != 1 {
			t.Fatalf("unit %s is missing, repeated or out of registration order (ran=%v):\n%q", unit.ID, ran, got)
		}
		last = at
	}
	if len(trace.unitsNotExecuted()) != 0 || trace.promptBudget.DynamicUnexecutedGroups != 0 || trace.stopErr != nil {
		t.Fatalf("a slow, uncancelled construction recorded units as not executed: %+v", trace.promptBudget)
	}
}

// cancelAtUnitReading cancels while the dispatch's clock answers its n-th
// reading (1-based) at a first-pass checkpoint of unit. A boundary reads the
// context before the clock, so the stop is seen at the next boundary.
func cancelAtUnitReading(cancel context.CancelFunc, unit dynamicContextUnit, n int) func(int, DynamicContextCheckpoint) time.Duration {
	seen := 0
	return func(_ int, at DynamicContextCheckpoint) time.Duration {
		if !at.Deferred && at.Unit == string(unit.ID) {
			seen++
			if seen == n {
				cancel()
			}
		}
		return 0
	}
}

// A cancellation seen after a run unit was built names every unit after it; a
// cancellation seen before a run unit is built names that unit and every unit
// after it.
func TestFinalizerCancelledFirstPassAtARunUnitNamesExactlyTheUnitsNotBuilt(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	for _, c := range []struct {
		name string
		at   dynamicContextUnit
		read int
		want []dynamicContextUnit
	}{
		{"seen after the run unit semantic_view was built", dynamicUnitSemanticView, 1, tableAfter(t, dynamicUnitSemanticView)},
		{"seen before the run unit semantic_view is built", dynamicUnitSavedFrameEvidence, 2, append([]dynamicContextUnit{dynamicUnitSemanticView}, tableAfter(t, dynamicUnitSemanticView)...)},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := dynamicContextRuleState(t)
			cancelled, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx.Ctx = cancelled
			run := dispatchFinalizer(t, ctx, sk, dynamicContextRoomyWindow, cancelAtUnitReading(cancel, c.at, c.read))
			if run.sent != 0 || !errors.Is(run.err, context.Canceled) {
				t.Fatalf("a cancelled dispatch must send nothing: sent=%d err=%v", run.sent, run.err)
			}
			if got, want := unitNames(run.eval.dynamicUnitsNotExecuted), tableNames(c.want); got != want {
				t.Fatalf("units not executed:\n got %s\nwant %s", got, want)
			}
		})
	}
}

// schemaBuildHookTool is a tool whose description is read once per build of a
// dispatch's tool list; the hook sees each build.
type schemaBuildHookTool struct{ onDescribe func() }

func (h *schemaBuildHookTool) Name() string { return "schema_build_hook" }
func (h *schemaBuildHookTool) Description() string {
	if h.onDescribe != nil {
		h.onDescribe()
	}
	return "test hook"
}
func (h *schemaBuildHookTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{}}`)
}
func (h *schemaBuildHookTool) Execute(*types.BusContext, json.RawMessage) (types.ToolResult, error) {
	return types.ToolResult{}, nil
}
func (h *schemaBuildHookTool) IsWrite() bool       { return false }
func (h *schemaBuildHookTool) Confidence() float64 { return 0 }

// hookedFinalizerDispatch runs the public finalizer entry with the hook tool
// offered beside the answer tools. The hook is told how many dynamic-context
// checkpoints the dispatch had passed when each tool list was built.
func hookedFinalizerDispatch(t *testing.T, ctx *types.AgentContext, window int, onDescribe func(build, checkpoints int)) (sent int, err error) {
	t.Helper()
	sk0 := traceTeachingSkill(t, "answer-document-skill")
	sk := *sk0
	sk.ToolSuggestions = append(append([]string(nil), sk0.ToolSuggestions...), "schema_build_hook")
	checkpoints, builds := 0, 0
	hook := &schemaBuildHookTool{onDescribe: func() {
		onDescribe(builds, checkpoints)
		builds++
	}}
	capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errDynamicContextRequestCaptured}, window: window}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	registry.Register(hook)
	finalizer := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
		AgentSettings:                types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
		FinalizerDynamicContextClock: func(DynamicContextCheckpoint) time.Duration { checkpoints++; return 0 }})
	_, err = finalizer.Execute(ctx, &sk)
	return capture.calls, err
}

// A dispatch whose deadline passed is stopped like a cancelled one, where its
// construction stops: it builds no more tool lists than a dispatch cancelled
// before it started, sends nothing, is not measured, and returns the
// context's own error.
func TestFinalizerDispatchPastItsDeadlineSendsNothing(t *testing.T) {
	for _, window := range []int{dynamicContextRoomyWindow, 1000} {
		builds := func(ctx context.Context) (int, int, error) {
			state := dynamicContextRuleState(t)
			state.Ctx = ctx
			n := 0
			sent, err := hookedFinalizerDispatch(t, state, window, func(int, int) { n++ })
			return n, sent, err
		}
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		cancelledBuilds, cancelledSent, cancelledErr := builds(cancelled)
		if cancelledSent != 0 || !errors.Is(cancelledErr, context.Canceled) {
			t.Fatalf("window %d: fixture: a dispatch cancelled before it started: sent=%d err=%v", window, cancelledSent, cancelledErr)
		}
		expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer stop()
		expiredBuilds, sent, err := builds(expired)
		var refused *AnswerContextByteBudgetError
		if sent != 0 || errors.As(err, &refused) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("window %d: a dispatch past its deadline: sent=%d err=%v", window, sent, err)
		}
		if expiredBuilds != cancelledBuilds {
			t.Fatalf("window %d: a dispatch past its deadline built %d tool list(s), one cancelled before it started %d: it went on past where its construction stopped", window, expiredBuilds, cancelledBuilds)
		}
	}
}

// The tool list is part of what the byte guard measures. The first iteration
// builds it again after the last unit boundary; a cancellation that arrives
// while it is built stops the dispatch before the guard and before the
// adapter, as one that arrives while the messages are built does: nothing
// sent, no refusal by size (from which the typed refusal record of a request
// that sent nothing would be derived), the context's own error.
func TestFinalizerCancelledWhileTheFirstRequestsToolListIsBuiltReachesNeitherGuardNorAdapter(t *testing.T) {
	for _, window := range []int{dynamicContextRoomyWindow, 1000} {
		ctx := dynamicContextRuleState(t)
		cctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ctx.Ctx = cctx
		var builds []int
		sent, err := hookedFinalizerDispatch(t, ctx, window, func(build, checkpoints int) {
			builds = append(builds, checkpoints)
			if checkpoints > 0 && build >= 2 { // the build after the last unit boundary
				cancel()
			}
		})
		if cctx.Err() == nil {
			t.Fatalf("window %d: fixture: the dispatch was not cancelled (tool lists built at checkpoints %v)", window, builds)
		}
		var refused *AnswerContextByteBudgetError
		if sent != 0 || errors.As(err, &refused) || !errors.Is(err, context.Canceled) {
			t.Errorf("window %d: cancelled while its first request's tool list was built: adapter_calls=%d byte_refusal=%v err=%v",
				window, sent, errors.As(err, &refused), err)
		}
	}
}

// cancellingTool withdraws the dispatch while it runs: the cancellation is
// first seen after the dispatch's first request was sent.
type cancellingTool struct{ cancel context.CancelFunc }

func (h *cancellingTool) Name() string        { return "cancelling_tool" }
func (h *cancellingTool) Description() string { return "test hook" }
func (h *cancellingTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{}}`)
}
func (h *cancellingTool) Execute(*types.BusContext, json.RawMessage) (types.ToolResult, error) {
	h.cancel()
	return types.ToolResult{Success: true, Summary: "first-round tool result"}, nil
}
func (h *cancellingTool) IsWrite() bool       { return false }
func (h *cancellingTool) Confidence() float64 { return 0 }

// twoRoundLLM answers the first request with one call of cancellingTool and
// records whether the second request arrived with its context cancelled.
type twoRoundLLM struct {
	calls           int
	secondCancelled error
}

func (l *twoRoundLLM) Chat(ctx context.Context, _ []llm.Message, _ []llm.ToolSchema, _ llm.ChatOptions) (llm.Response, error) {
	l.calls++
	if l.calls == 1 {
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "cancelling_tool", Params: json.RawMessage(`{}`)}}}, nil
	}
	l.secondCancelled = ctx.Err()
	if ctx.Err() != nil {
		return llm.Response{}, ctx.Err()
	}
	return llm.Response{}, errors.New("fixture: the second request arrived with a live context")
}
func (*twoRoundLLM) ModelID() string               { return "two-round" }
func (*twoRoundLLM) MaxContextTokens() int         { return 2000000 }
func (*twoRoundLLM) MaxOutputTokens() int          { return 4096 }
func (*twoRoundLLM) RequestTimeout() time.Duration { return 0 }
func (*twoRoundLLM) RetryMaxAttempts() int         { return 0 }

// The check before the byte guard stops only a dispatch that has sent
// nothing. A dispatch withdrawn while a tool of its first round runs has sent
// its first request: its second request goes through the guard to the
// adapter with the cancelled context, the adapter's own cancellation ends the
// dispatch, and the salvage keeps what the first round produced. The dispatch
// returns the salvage output together with the context's own error.
func TestFinalizerCancelledWhileAFirstRoundToolRunsKeepsTheLaterRequestAndItsSalvage(t *testing.T) {
	state := dynamicContextRuleState(t)
	cctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state.Ctx = cctx
	sk0 := traceTeachingSkill(t, "answer-document-skill")
	sk := *sk0
	sk.ToolSuggestions = append(append([]string(nil), sk0.ToolSuggestions...), "cancelling_tool")
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	registry.Register(&cancellingTool{cancel: cancel})
	model := &twoRoundLLM{}
	finalizer := NewFinalizerAgent(&Dependencies{LLM: model, Tools: registry, MaxIterations: 3,
		AgentSettings: types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce}})
	out, err := finalizer.Execute(state, &sk)
	if cctx.Err() == nil {
		t.Fatalf("fixture: the first round's tool did not withdraw the dispatch (adapter calls %d)", model.calls)
	}
	if model.calls != 2 || !errors.Is(model.secondCancelled, context.Canceled) {
		t.Fatalf("the second request reaches the adapter with the cancelled context: adapter_calls=%d second_request_context=%v err=%v", model.calls, model.secondCancelled, err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("the dispatch returns the context's own error: %v", err)
	}
	var refused *AnswerContextByteBudgetError
	if errors.As(err, &refused) {
		t.Fatalf("the later request is not refused by size: %v", err)
	}
	if out == nil {
		t.Fatalf("the salvage output of the cancelled later request is gone: err=%v", err)
	}
	kept := false
	for _, result := range out.ToolResults {
		if result.Summary == "first-round tool result" {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("the salvage output keeps the first round's tool result: %+v", out.ToolResults)
	}
}

// phaseFiringEvaluator lets every live watchdog timer run out while each
// top-level phase of Execute runs.
type phaseFiringEvaluator struct {
	stubEvaluator
	fire func(phase string)
}

func (e *phaseFiringEvaluator) BuildInitialInstruction(ctx *types.AgentContext, sk *skill.Config) string {
	e.fire("initial_messages")
	return e.stubEvaluator.BuildInitialInstruction(ctx, sk)
}
func (e *phaseFiringEvaluator) ParseOutput(ctx *types.AgentContext, m []llm.Message, r []types.ToolResult, mc []types.MCPResponse) (*StageOutput, error) {
	e.fire("parse_output")
	return e.stubEvaluator.ParseOutput(ctx, m, r, mc)
}
func (e *phaseFiringEvaluator) DetermineMissingPiece(ctx *types.AgentContext, out *StageOutput) types.MissingPiece {
	e.fire("determine_missing_piece")
	return e.stubEvaluator.DetermineMissingPiece(ctx, out)
}

// Each top-level phase of Execute that shows the reader progress
// (tool_schemas, initial_messages, parse_output, determine_missing_piece)
// emits exactly one progress event when its watchdog ticks once.
func TestEveryTopLevelPhaseOfExecuteShowsProgress(t *testing.T) {
	log := &eventLog{}
	clock := newFakePreflightClock()
	got := map[string]int{}
	fire := func(phase string) {
		before := len(log.of(render.EventLocalWorkProgress))
		clock.fireAll()
		got[phase] += len(log.of(render.EventLocalWorkProgress)) - before
	}
	schemaBuilds := 0
	hook := &schemaBuildHookTool{onDescribe: func() {
		schemaBuilds++
		if schemaBuilds == 1 {
			fire("tool_schemas")
		}
	}}
	registry := tool.NewRegistry()
	registry.Register(traceTool{})
	registry.Register(hook)
	mut := types.NewMutableState("every top-level phase")
	mut.SetExploreBudget(&types.ExploreBudget{
		PerToolCap:  map[string]int{"trace_tool": 1, "schema_build_hook": 1},
		PerToolUsed: map[string]int{"trace_tool": 1, "schema_build_hook": 1},
		OverallCap:  1,
		OverallUsed: 1,
	})
	eval := &phaseFiringEvaluator{fire: fire}
	b := NewBaseAgent(types.AgentExplorer, &Dependencies{LLM: &neverCalledBudgetExhaustedLLM{}, Tools: registry, MaxIterations: 2, Emit: log.emit}, eval)
	b.preflightClock = clock
	if _, err := b.Execute(&types.AgentContext{AgentName: types.AgentExplorer, Stage: types.StageExplore, Mutable: mut},
		&skill.Config{ToolSuggestions: []string{"trace_tool", "schema_build_hook"}}); err != nil {
		t.Fatalf("fixture: Execute: %v", err)
	}
	for _, phase := range []string{"tool_schemas", "initial_messages", "parse_output", "determine_missing_piece"} {
		if got[phase] != 1 {
			t.Errorf("phase %s: %d progress events for one watchdog tick, want 1 (all: %v)", phase, got[phase], got)
		}
	}
}
