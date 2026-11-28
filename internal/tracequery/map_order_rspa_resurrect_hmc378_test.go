package tracequery

// R-378-7 §6 (lane reb1d, found on re-checking the census verdicts that rest
// on LineStart): the reanchor pass resurrects a suppressed chain periodic
// D∧timer seat per thread and appends it to the rank rows; every rank row is
// then sorted by sortRootCauseRankItems, whose last key is LineStart. A
// resurrected seat's LineStart is its chain aggregate's first interval line,
// and one sched_switch line opens an interval for two threads, so two
// resurrected seats can tie on every sort key and the stable sort keeps the
// order they were appended in: thread-id order, never the walk of the
// per-thread decision map.

import (
	"fmt"
	"reflect"
	"testing"
)

// Two threads with the same multi-partition periodic D∧timer shape as
// TestRSPADiscountTransferFailsClosedOnMultiSeat, measured over the same
// lines: both chain periodic seats resurrect and tie on every sort key.
func hmc378TwinResurrectFixture(t *testing.T) (ChainResult, WindowStats, []RootCauseRankItem) {
	t.Helper()
	base := buildPeriodicTimerChain(gapB2TimerIntervalsMs, gapB2TimerDStateMs, gapB2TimerRunnableMs,
		[]string{"timerfd_read+0x74/0x120"})
	chain := ChainResult{Target: base.Target}
	for _, pid := range []int{611, 610} {
		for _, impact := range base.CausalImpacts {
			impact.Thread = ThreadRef{PID: pid, Comm: "TimerDispatcher"}
			chain.CausalImpacts = append(chain.CausalImpacts, impact)
		}
		for _, node := range base.Nodes {
			node.Thread = ThreadRef{PID: pid, Comm: "TimerDispatcher"}
			node.ID = fmt.Sprintf("%s-%d", node.ID, pid)
			chain.Nodes = append(chain.Nodes, node)
		}
	}
	chain.AggregatedImpacts = aggregateWakeupCausalImpacts(&chain)
	if len(chain.AggregatedImpacts) != 2 || !chain.AggregatedImpacts[0].PeriodicTimerWait || !chain.AggregatedImpacts[1].PeriodicTimerWait {
		t.Fatalf("fixture precondition: two periodic D∧timer aggregates, got %+v", chain.AggregatedImpacts)
	}
	fullD := chain.AggregatedImpacts[0].DStateMs
	firstD := fullD * 0.4
	secondD := fullD - firstD
	stats := WindowStats{
		chainAnchorsByPID:      chainAnchorWindowsByPID(chain),
		offCPUProducerDisjoint: true,
		dstateCensus:           map[string]ThreadDuration{},
	}
	var items []RootCauseRankItem
	for _, pid := range []int{610, 611} {
		thread := ThreadRef{PID: pid, Comm: "TimerDispatcher"}
		for part, ms := range []float64{firstD, secondD} {
			stats.dstateCensus[fmt.Sprintf("%d|%d", pid, part)] = ThreadDuration{Thread: thread, DurationMs: ms, anchoredMs: ms}
			items = append(items, RootCauseRankItem{
				Thread: thread, Type: "d_state_or_io_wait", Source: "window_stats",
				DStateMs: ms, CumulativeImpactMs: ms, ImpactMs: ms, EffectiveImpactMs: ms,
				DominantState:  string(StateDSleep),
				ChainRelevance: "on_chain", Causality: "on_wakeup_chain",
				ledgerAnchorStamped: true, ledgerAnchoredDMs: ms,
			})
		}
	}
	return chain, stats, items
}

func TestHMC378ResurrectedPeriodicSeatsTiedOnEverySortKeyKeepPIDOrder(t *testing.T) {
	for call := 0; call < 64; call++ {
		chain, stats, items := hmc378TwinResurrectFixture(t)
		out := reanchorOnChainStateSeats(chain, stats, items)
		var resurrected []RootCauseRankItem
		for _, item := range out {
			if item.Source != "window_stats" && item.PeriodicSource {
				resurrected = append(resurrected, item)
			}
		}
		if len(resurrected) != 2 {
			t.Fatalf("call %d: premise: both chain periodic seats resurrect, got %d of %+v", call, len(resurrected), out)
		}
		a, b := resurrected[0], resurrected[1]
		if a.EffectiveImpactMs != b.EffectiveImpactMs || a.Score != b.Score || a.ImpactMs != b.ImpactMs || a.LineStart != b.LineStart ||
			a.ChainRelevance != b.ChainRelevance || a.InheritedTargetBlockedMs != b.InheritedTargetBlockedMs {
			t.Fatalf("call %d: premise: the resurrected seats tie on every sort key, got %+v / %+v", call, a, b)
		}
		if got := []int{a.Thread.PID, b.Thread.PID}; !reflect.DeepEqual(got, []int{610, 611}) {
			t.Fatalf("call %d: resurrected seats appended as %v, want thread order [610 611]", call, got)
		}
		sortRootCauseRankItems(resurrected, true)
		if got := []int{resurrected[0].Thread.PID, resurrected[1].Thread.PID}; !reflect.DeepEqual(got, []int{610, 611}) {
			t.Fatalf("call %d: sorted resurrected seats %v, want thread order [610 611]", call, got)
		}
	}
}
