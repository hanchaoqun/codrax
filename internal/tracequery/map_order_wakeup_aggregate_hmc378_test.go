package tracequery

// R-378-7 §6 (lane reb1d, found on re-checking the census verdicts that rest
// on LineStart): the wakeup-chain aggregates sort on (dominant impact,
// occurrence count, LineStart), and an aggregate's LineStart is the first
// line of its members' state intervals, where one sched_switch line opens an
// interval for two threads (the one switched out and the one switched in). Two
// aggregates of different threads can therefore tie on every sort key; the tie
// and the aggregates the top-8 trim keeps follow the aggregate key (thread id,
// then state), never the walk of the accumulation map.

import (
	"reflect"
	"testing"
)

func TestHMC378WakeupAggregatesTiedOnEverySortKeyKeepKeyOrder(t *testing.T) {
	member := func(pid int, startTs float64) WakeupCausalImpact {
		return WakeupCausalImpact{
			Thread:           ThreadRef{Comm: "dep", PID: pid},
			Window:           TimeWindow{StartTs: startTs, EndTs: startTs + 0.002},
			ChainDepth:       1,
			OnChain:          true,
			DominantState:    string(StateRunning),
			DominantImpactMs: 2,
			TotalMs:          2,
			RunningMs:        2,
			LineStart:        40,
			LineEnd:          60,
		}
	}
	impacts := func() []WakeupCausalImpact {
		var out []WakeupCausalImpact
		for _, pid := range []int{20, 10} {
			out = append(out, member(pid, 5.0), member(pid, 6.0))
		}
		return out
	}
	for call := 0; call < 64; call++ {
		chain := ChainResult{CausalImpacts: impacts()}
		aggregates := aggregateWakeupCausalImpacts(&chain)
		if len(aggregates) != 2 {
			t.Fatalf("call %d: premise: two aggregates, got %+v", call, aggregates)
		}
		a, b := aggregates[0], aggregates[1]
		if a.DominantImpactMs != b.DominantImpactMs || a.OccurrenceCount != b.OccurrenceCount || a.LineStart != b.LineStart {
			t.Fatalf("call %d: premise: the aggregates tie on every sort key, got %+v / %+v", call, a, b)
		}
		if got := []int{a.Thread.PID, b.Thread.PID}; !reflect.DeepEqual(got, []int{10, 20}) {
			t.Fatalf("call %d: aggregates %v, want key order [10 20]", call, got)
		}
	}
}
