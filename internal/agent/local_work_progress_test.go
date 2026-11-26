package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// An agent's local work can run for a minute or two before its first request
// (the finalizer builds every unit of its context whatever the clock reads).
// The preflight watchdog that writes the operator's "still running" lines also
// tells the reader, through a render event, how long the work has been
// running: first after 5s, then every 10s. The event is shown and nothing
// else: no request, answer or stored result reads it. These tests drive the
// watchdog with a clock of their own, so no test waits for real time.

// fakePreflightClock is a watchdog clock whose time moves only when a test
// lets one of its timers run out.
type fakePreflightClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakePreflightTimer
}

func newFakePreflightClock() *fakePreflightClock {
	return &fakePreflightClock{now: time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)}
}

func (c *fakePreflightClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakePreflightClock) NewTimer(d time.Duration) preflightWatchdogTimer {
	t := &fakePreflightTimer{clock: c, c: make(chan time.Time), reset: make(chan time.Duration), stopped: make(chan struct{}), armed: []time.Duration{d}}
	c.mu.Lock()
	c.timers = append(c.timers, t)
	c.mu.Unlock()
	return t
}

// live returns the timers whose watchdog has not stopped them, in the order
// they were created.
func (c *fakePreflightClock) live() []*fakePreflightTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*fakePreflightTimer
	for _, t := range c.timers {
		select {
		case <-t.stopped:
		default:
			out = append(out, t)
		}
	}
	return out
}

// fireAll lets the current wait of every live timer run out, one after the
// other, and returns how many of them a watchdog handled.
func (c *fakePreflightClock) fireAll() int {
	handled := 0
	for _, t := range c.live() {
		if t.fire() {
			handled++
		}
	}
	return handled
}

type fakePreflightTimer struct {
	clock    *fakePreflightClock
	c        chan time.Time
	reset    chan time.Duration
	stopped  chan struct{}
	stopOnce sync.Once
	mu       sync.Mutex
	armed    []time.Duration // the first wait, then every re-arm
}

func (t *fakePreflightTimer) C() <-chan time.Time { return t.c }

func (t *fakePreflightTimer) Reset(d time.Duration) {
	t.mu.Lock()
	t.armed = append(t.armed, d)
	t.mu.Unlock()
	select {
	case t.reset <- d:
	case <-t.stopped:
	}
}

func (t *fakePreflightTimer) Stop() { t.stopOnce.Do(func() { close(t.stopped) }) }

func (t *fakePreflightTimer) waits() []time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]time.Duration(nil), t.armed...)
}

// fire moves the clock to the instant the timer's current wait ends and
// delivers the tick. It returns once the watchdog has handled the tick and
// armed the timer again, and false when the watchdog had stopped instead.
func (t *fakePreflightTimer) fire() bool {
	waits := t.waits()
	t.clock.mu.Lock()
	t.clock.now = t.clock.now.Add(waits[len(waits)-1])
	now := t.clock.now
	t.clock.mu.Unlock()
	select {
	case t.c <- now:
	case <-t.stopped:
		return false
	}
	select {
	case <-t.reset:
		return true
	case <-t.stopped:
		return false
	}
}

// eventLog collects the events an agent emits. An emitter must be safe for
// concurrent use: the watchdogs emit from their own goroutines.
type eventLog struct {
	mu     sync.Mutex
	events []render.Event
}

func (l *eventLog) emit(ev render.Event) {
	l.mu.Lock()
	l.events = append(l.events, ev)
	l.mu.Unlock()
}

func (l *eventLog) all() []render.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]render.Event(nil), l.events...)
}

func (l *eventLog) of(kind render.EventKind) []render.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []render.Event
	for _, ev := range l.events {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

func watchedAgent(t *testing.T, log *eventLog) (*BaseAgent, *fakePreflightClock) {
	t.Helper()
	b := NewBaseAgent(types.AgentExplorer, &Dependencies{Emit: log.emit}, &stubEvaluator{})
	clock := newFakePreflightClock()
	b.preflightClock = clock
	return b, clock
}

func onlyTimer(t *testing.T, clock *fakePreflightClock) *fakePreflightTimer {
	t.Helper()
	live := clock.live()
	if len(live) != 1 {
		t.Fatalf("expected one live watchdog timer, got %d", len(live))
	}
	return live[0]
}

func TestPreflightWatchdogShowsNoProgressBeforeItsFirstThreshold(t *testing.T) {
	log := &eventLog{}
	b, clock := watchedAgent(t, log)
	stop := b.startPreflightWatchdog(&types.AgentContext{Stage: types.StageExplore}, "tool_schemas")
	timer := onlyTimer(t, clock)
	if waits := timer.waits(); len(waits) != 1 || waits[0] != 5*time.Second {
		t.Fatalf("the first tick is due 5s after the work starts, the timer waits %v", waits)
	}
	if got := log.of(render.EventLocalWorkStart); len(got) != 1 {
		t.Fatalf("the start of local work is shown once, got %d", len(got))
	}
	if got := log.of(render.EventLocalWorkProgress); len(got) != 0 {
		t.Fatalf("no progress is shown before the first threshold, got %+v", got)
	}
	stop()
	if timer.fire() {
		t.Fatal("a stopped phase still handled a tick")
	}
	if got := log.of(render.EventLocalWorkProgress); len(got) != 0 {
		t.Fatalf("a phase that ended before its first threshold shows no progress, got %+v", got)
	}
}

func TestPreflightWatchdogShowsProgressAfterFiveSecondsAndThenEveryTenSeconds(t *testing.T) {
	log := &eventLog{}
	b, clock := watchedAgent(t, log)
	ctx := &types.AgentContext{Stage: types.StageExplore, ParallelGroupID: "grp-3", ExploreDispatchKey: "unit-1", ExploreDispatchKind: types.NodeProbe}
	stop := b.startPreflightWatchdog(ctx, "initial_messages")
	defer stop()
	timer := onlyTimer(t, clock)
	for i := 0; i < 4; i++ {
		if !timer.fire() {
			t.Fatalf("tick %d was not handled", i+1)
		}
	}
	got := log.of(render.EventLocalWorkProgress)
	if len(got) != 4 {
		t.Fatalf("four ticks show four progress events, got %d", len(got))
	}
	for i, want := range []time.Duration{5 * time.Second, 15 * time.Second, 25 * time.Second, 35 * time.Second} {
		ev := got[i]
		if ev.WaitTick != i+1 || ev.WaitElapsed != want {
			t.Errorf("progress %d: tick %d after %v, want tick %d after %v", i, ev.WaitTick, ev.WaitElapsed, i+1, want)
		}
		if ev.Agent != types.AgentExplorer || ev.Stage != types.StageExplore {
			t.Errorf("progress %d names the agent and the stage it belongs to: %+v", i, ev)
		}
		if ev.ParallelGroupID != "grp-3" || ev.ParallelUnitID != "unit-1" || ev.DispatchKind != string(types.NodeProbe) {
			t.Errorf("progress %d names the unit it belongs to: %+v", i, ev)
		}
	}
	if waits := timer.waits(); len(waits) != 5 || waits[0] != 5*time.Second || waits[1] != 10*time.Second || waits[4] != 10*time.Second {
		t.Errorf("the timer waits 5s once and then 10s, got %v", waits)
	}
}

func TestPreflightWatchdogOfACancelledDispatchShowsNoFurtherProgress(t *testing.T) {
	log := &eventLog{}
	b, clock := watchedAgent(t, log)
	cctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := b.startPreflightWatchdog(&types.AgentContext{Stage: types.StageFinalize, Ctx: cctx}, "initial_messages")
	defer stop()
	timer := onlyTimer(t, clock)
	if !timer.fire() {
		t.Fatal("the first tick was not handled")
	}
	cancel()
	for i := 0; i < 3; i++ {
		// The operator's lines go on while the cancelled work unwinds.
		if !timer.fire() {
			t.Fatalf("tick %d after the cancellation was not handled", i+2)
		}
	}
	if got := log.of(render.EventLocalWorkProgress); len(got) != 1 || got[0].WaitTick != 1 {
		t.Fatalf("a cancelled dispatch shows no progress after its cancellation, got %+v", got)
	}
}

// The progress is display only, so a watchdog that has nowhere to show it, or
// no dispatch to name, still writes its operator lines and shows nothing.
func TestPreflightWatchdogWithoutAnEmitterOrADispatchShowsNothing(t *testing.T) {
	clock := newFakePreflightClock()
	silent := &BaseAgent{name: types.AgentFinalizer, deps: &Dependencies{}, preflightClock: clock}
	stop := silent.startPreflightWatchdog(&types.AgentContext{Stage: types.StageFinalize}, "initial_messages")
	if !onlyTimer(t, clock).fire() {
		t.Fatal("the tick of a watchdog without an emitter was not handled")
	}
	stop()

	log := &eventLog{}
	b, clock := watchedAgent(t, log)
	stop = b.startPreflightWatchdog(nil, "initial_messages")
	defer stop()
	if !onlyTimer(t, clock).fire() {
		t.Fatal("the tick of a watchdog without a dispatch was not handled")
	}
	if got := log.all(); len(got) != 0 {
		t.Fatalf("a watchdog without a dispatch shows nothing, got %+v", got)
	}
}

// endingPhaseClock gives a watchdog one timer whose first tick is handled
// while the phase runs, and whose re-arm ends the phase with the next tick
// already due: the watchdog then meets the end of its phase and a tick at the
// same moment.
type endingPhaseClock struct {
	stop  func()
	timer *endingPhaseTimer
}

func (c *endingPhaseClock) Now() time.Time { return time.Time{} }

func (c *endingPhaseClock) NewTimer(time.Duration) preflightWatchdogTimer {
	c.timer = &endingPhaseTimer{clock: c, c: make(chan time.Time, 1), stopped: make(chan struct{})}
	return c.timer
}

type endingPhaseTimer struct {
	clock    *endingPhaseClock
	c        chan time.Time
	stopped  chan struct{}
	stopOnce sync.Once
	resets   int // read and written by the watchdog's goroutine only
}

func (t *endingPhaseTimer) C() <-chan time.Time { return t.c }

func (t *endingPhaseTimer) Reset(time.Duration) {
	t.resets++
	if t.resets == 1 {
		t.clock.stop()
		t.c <- time.Time{}
	}
}

func (t *endingPhaseTimer) Stop() { t.stopOnce.Do(func() { close(t.stopped) }) }

// A tick that arrives as its phase ends is not shown: the phase is over. Each
// round has the watchdog meet both at once; it must never take the tick.
func TestPreflightWatchdogShowsNoProgressOnceItsPhaseHasEnded(t *testing.T) {
	log := &eventLog{}
	b := NewBaseAgent(types.AgentFinalizer, &Dependencies{Emit: log.emit}, &stubEvaluator{})
	const rounds = 64
	for i := 0; i < rounds; i++ {
		clock := &endingPhaseClock{}
		b.preflightClock = clock
		clock.stop = b.startPreflightWatchdog(&types.AgentContext{Stage: types.StageFinalize}, "parse_output")
		clock.timer.c <- time.Time{}
		<-clock.timer.stopped
	}
	got := log.of(render.EventLocalWorkProgress)
	if len(got) != rounds {
		t.Fatalf("each round shows the one tick of its running phase and nothing after it ended: %d events in %d rounds", len(got), rounds)
	}
	for _, ev := range got {
		if ev.WaitTick != 1 {
			t.Fatalf("a tick of an ended phase was shown: %+v", ev)
		}
	}
}

// A phase watched inside another watched phase writes the operator's lines
// and leaves the progress to the phase around it, so one stretch of local
// work is shown once.
func TestNestedPreflightWatchdogLeavesProgressToTheEnclosingPhase(t *testing.T) {
	log := &eventLog{}
	b, clock := watchedAgent(t, log)
	ctx := &types.AgentContext{Stage: types.StageFinalize}
	stopOuter := b.startPreflightWatchdog(ctx, "initial_messages")
	defer stopOuter()
	stopInner := b.startNestedPreflightWatchdog(ctx, "prompt_dynamic_instruction")
	defer stopInner()
	live := clock.live()
	if len(live) != 2 {
		t.Fatalf("expected two live watchdog timers, got %d", len(live))
	}
	if !live[1].fire() || !live[1].fire() {
		t.Fatal("the nested phase did not handle its ticks")
	}
	if got := log.of(render.EventLocalWorkProgress); len(got) != 0 {
		t.Fatalf("the nested phase must not show progress of its own, got %+v", got)
	}
	if !live[0].fire() {
		t.Fatal("the enclosing phase did not handle its tick")
	}
	if got := log.of(render.EventLocalWorkProgress); len(got) != 1 {
		t.Fatalf("the enclosing phase shows the progress, got %d events", len(got))
	}
}

// localWorkDispatch is one finalizer dispatch up to its first request, with
// the progress its watchdog showed and what a non-terminal renderer wrote.
type localWorkDispatch struct {
	sent        int
	err         error
	request     []byte
	receipt     string
	checkpoints int
	progress    []render.Event
	rendered    string
}

// dispatchFinalizerWithLocalWorkTicks runs the public finalizer entry with a
// watchdog clock that, when ticking is set, lets every live watchdog timer
// run out at each checkpoint of the dynamic context, while that context is
// being built.
func dispatchFinalizerWithLocalWorkTicks(t *testing.T, ctx *types.AgentContext, sk *skill.Config, ticking bool) localWorkDispatch {
	t.Helper()
	capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errDynamicContextRequestCaptured}, window: dynamicContextRoomyWindow}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	var out bytes.Buffer
	renderer := render.New(&out, false)
	toRenderer := renderer.Emitter()
	log := &eventLog{}
	clock := newFakePreflightClock()
	var run localWorkDispatch
	finalizer := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
		AgentSettings: types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
		Emit: func(ev render.Event) {
			log.emit(ev)
			toRenderer(ev)
		},
		FinalizerDynamicContextClock: func(DynamicContextCheckpoint) time.Duration {
			run.checkpoints++
			if ticking {
				clock.fireAll()
			}
			return 0
		}}).(*BaseAgent)
	finalizer.preflightClock = clock
	_, run.err = finalizer.Execute(ctx, sk)
	run.sent = capture.calls
	if capture.calls > 0 {
		body, err := json.Marshal(struct {
			Messages []llm.Message
			Tools    []llm.ToolSchema
		}{capture.messages, capture.tools})
		if err != nil {
			t.Fatal(err)
		}
		run.request = body
	}
	receipt, err := json.Marshal(finalizer.eval.(*answerDocumentEvaluator).promptBudget)
	if err != nil {
		t.Fatal(err)
	}
	run.receipt = string(receipt)
	run.progress = log.of(render.EventLocalWorkProgress)
	run.rendered = out.String()
	return run
}

// The progress a reader sees while the finalizer builds its context is never
// part of what the model is sent: the first request built while the watchdog
// ticks at every unit boundary is byte for byte the one built while it is
// silent, and so is the dispatch's receipt.
func TestFinalizerFirstRequestIsTheSameWhileItsLocalWorkShowsProgress(t *testing.T) {
	ctx := dynamicContextRuleState(t)
	sk := traceTeachingSkill(t, "answer-document-skill")
	silent := dispatchFinalizerWithLocalWorkTicks(t, ctx, sk, false)
	if silent.sent != 1 || !errors.Is(silent.err, errDynamicContextRequestCaptured) {
		t.Fatalf("fixture: the request built without ticks was not captured: sent=%d err=%v", silent.sent, silent.err)
	}
	if len(silent.progress) != 0 || strings.Contains(silent.rendered, "正在整理分析材料") {
		t.Fatalf("fixture: a watchdog that never ticks shows no progress, got %d events:\n%s", len(silent.progress), silent.rendered)
	}
	ticking := dispatchFinalizerWithLocalWorkTicks(t, ctx, sk, true)
	if ticking.sent != 1 || !errors.Is(ticking.err, errDynamicContextRequestCaptured) {
		t.Fatalf("the request built while the watchdog ticks was not captured: sent=%d err=%v", ticking.sent, ticking.err)
	}
	if ticking.checkpoints < len(answerDocDynamicContextUnits) || ticking.checkpoints != silent.checkpoints {
		t.Fatalf("fixture: the two dispatches must pass the same unit boundaries, got %d and %d", ticking.checkpoints, silent.checkpoints)
	}
	// One tick shown per boundary: the phase that builds the whole request
	// shows it, the phase nested inside it does not show it again.
	if len(ticking.progress) != ticking.checkpoints {
		t.Fatalf("expected one progress event per unit boundary (%d), got %d", ticking.checkpoints, len(ticking.progress))
	}
	durable := 0
	for i, ev := range ticking.progress {
		if ev.WaitTick != i+1 || ev.Stage != types.StageFinalize || ev.Agent != types.AgentFinalizer {
			t.Fatalf("progress %d: %+v", i, ev)
		}
		if ev.WaitTick&(ev.WaitTick-1) == 0 {
			durable++
		}
	}
	if got := strings.Count(ticking.rendered, "正在整理分析材料（已用 "); got != durable {
		t.Errorf("the renderer writes one line per power-of-two tick (%d), got %d:\n%s", durable, got, ticking.rendered)
	}
	if !bytes.Equal(ticking.request, silent.request) {
		t.Fatalf("the progress changed the first request: %d bytes while ticking, %d while silent", len(ticking.request), len(silent.request))
	}
	if ticking.receipt != silent.receipt {
		t.Errorf("the progress changed the dispatch's receipt:\n got %s\nwant %s", ticking.receipt, silent.receipt)
	}
	for _, word := range []string{"正在整理分析材料", "Preparing the analysis material"} {
		if bytes.Contains(ticking.request, []byte(word)) {
			t.Errorf("the request carries the progress words %q", word)
		}
	}
}
