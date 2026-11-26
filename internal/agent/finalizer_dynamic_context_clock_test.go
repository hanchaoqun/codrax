package agent

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A finalizer dispatch reads how long it has been building its dynamic
// context through its own clock. Production leaves the clock unset and reads
// the wall clock; a caller that must not depend on the load of its host
// supplies the readings instead. Either way the reading is for the operator:
// it is reported once when it passes the threshold and removes nothing.

func dynamicContextClockRequest(t *testing.T, clock DynamicContextClock) (dynamic string, calls int) {
	t.Helper()
	ctx, path := hmc320BusinessFinalizer(t)
	hmc320BusinessQuery(t, ctx, path, map[string]any{"pid": 700})
	capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("captured first request")}, window: 2000000}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	finalizer := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
		AgentSettings:                types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
		FinalizerDynamicContextClock: clock})
	if _, err := finalizer.Execute(ctx, traceTeachingSkill(t, "answer-document-skill")); capture.calls != 1 || !errors.Is(err, capture.stop) {
		t.Fatalf("first request was not captured: calls=%d err=%v", capture.calls, err)
	}
	return hmc326DynamicRequestMessage(t, capture), capture.calls
}

// The clock is asked at every unit of both passes. Both passes reach the
// ledger: the first only gives it a position, the second renders it. The
// second-pass checkpoint is the only one a deferred group has, so it must be
// distinguishable from the first-pass one.
func TestFinalizerDynamicContextClockIsAskedAtEveryUnitOfBothPasses(t *testing.T) {
	var seen []DynamicContextCheckpoint
	dynamicContextClockRequest(t, func(at DynamicContextCheckpoint) time.Duration {
		seen = append(seen, at)
		return 0
	})
	first, second := -1, -1
	for i, at := range seen {
		if at.Unit != "observation_ledger" {
			continue
		}
		if at.Deferred && second < 0 {
			second = i
		}
		if !at.Deferred && first < 0 {
			first = i
		}
	}
	if first < 0 || second < first {
		t.Fatalf("checkpoints do not name the ledger in both passes in build order: first=%d second=%d of %d", first, second, len(seen))
	}
	for _, at := range seen[second:] {
		if !at.Deferred {
			t.Fatalf("a first-pass checkpoint %q followed the deferred pass", at.Unit)
		}
	}

	// A clock that is past the threshold from the start is still asked at
	// every one of those checkpoints: construction runs to the last unit.
	var seenWhenSlow []DynamicContextCheckpoint
	dynamicContextClockRequest(t, func(at DynamicContextCheckpoint) time.Duration {
		seenWhenSlow = append(seenWhenSlow, at)
		return answerDocDynamicSoftBudget + time.Nanosecond
	})
	if !sameCheckpoints(seenWhenSlow, seen) {
		t.Fatalf("a slow construction was asked at %d checkpoints, a fast one at %d", len(seenWhenSlow), len(seen))
	}
}

// slowConstructionReports counts the operator lines that report a
// construction past the threshold.
func slowConstructionReports(log string) int {
	return strings.Count(log, "budget exceeded elapsed=")
}

func TestFinalizerDynamicContextThresholdIsTwentySecondsOfWallClockAndOnlyReports(t *testing.T) {
	if answerDocDynamicSoftBudget != 20*time.Second {
		t.Fatalf("dynamic-context threshold = %s, want 20s", answerDocDynamicSoftBudget)
	}
	unit := dynamicContextUnit{ID: "unit"}
	// boundary asks one unit boundary of a dispatch that has been building
	// for age of wall clock, with or without its own clock, and returns
	// whether construction stops there and how many reports were written.
	boundary := func(age time.Duration, clock DynamicContextClock) (stops bool, reports int) {
		logs := withTempDebugLogger(t)
		trace := newAnswerDocDynamicTrace(&types.AgentContext{})
		trace.started = time.Now().Add(-age)
		trace.clock = clock
		stops = trace.cancelled(unit)
		// Later boundaries of the same dispatch do not report again.
		stops = trace.cancelled(unit) || stops
		return stops, slowConstructionReports(logs())
	}
	reading := func(d time.Duration) DynamicContextClock {
		return func(DynamicContextCheckpoint) time.Duration { return d }
	}
	for _, c := range []struct {
		name    string
		age     time.Duration
		clock   DynamicContextClock
		reports int
	}{
		// No injected clock: the wall clock since the dispatch began building.
		{"wall clock below the threshold", 19 * time.Second, nil, 0},
		{"wall clock past the threshold", 21 * time.Second, nil, 1},
		// An injected clock is the only authority of its dispatch, in both
		// directions, and exactly at the threshold nothing is reported yet.
		{"injected clock at zero after an hour of wall clock", time.Hour, reading(0), 0},
		{"injected clock exactly at the threshold", time.Hour, reading(20 * time.Second), 0},
		{"injected clock just past the threshold with no wall clock", 0, reading(20*time.Second + time.Nanosecond), 1},
	} {
		stops, reports := boundary(c.age, c.clock)
		if stops {
			t.Errorf("%s: construction stopped; time never stops it", c.name)
		}
		if reports != c.reports {
			t.Errorf("%s: %d reports of a slow construction, want %d", c.name, reports, c.reports)
		}
	}
}

// The operator line of a slow construction says where it was noticed and
// that nothing was left out because of it.
func TestFinalizerDynamicContextSlowConstructionReportSaysNothingIsOmitted(t *testing.T) {
	logs := withTempDebugLogger(t)
	trace := newAnswerDocDynamicTrace(&types.AgentContext{Stage: types.StageFinalize})
	trace.clock = func(DynamicContextCheckpoint) time.Duration { return 43 * time.Second }
	if trace.cancelled(dynamicUnitObservationLedger) {
		t.Fatal("time stopped construction")
	}
	line := ""
	for _, candidate := range strings.Split(logs(), "\n") {
		if strings.Contains(candidate, "budget exceeded") {
			line = candidate
		}
	}
	for _, want := range []string{"phase=prompt_dynamic_instruction", "section=observation_ledger", "stage=finalize", "budget exceeded elapsed=43s", "nothing is omitted"} {
		if !strings.Contains(line, want) {
			t.Errorf("slow-construction report lacks %q: %q", want, line)
		}
	}
	if strings.Contains(line, "omitting") {
		t.Errorf("slow-construction report still announces an omission: %q", line)
	}
}
