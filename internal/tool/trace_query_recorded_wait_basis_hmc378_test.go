package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// skill.TraceRecordedWaitTeaching tells the model which bases a recorded wait
// of a thread other than the analysed one can carry. The sentence must stay
// true of the engine: such a row never takes the host-edge basis, and when it
// is on the chain its basis is the chain-interval relation. Public trace_query
// entry, synthetic captures in which the wait of another thread is on the
// chain, so the pin is not vacuous. The engine's lane decision for a host that
// holds a wakeup edge and is no chain member is pinned with its executed
// controls by TestHMC376WaitOnAnotherThreadNeverTakesHostEdgeLane.
func TestHMC378RecordedWaitOfAnotherThreadCarriesOnlyTheTaughtBases(t *testing.T) {
	if !strings.Contains(skill.TraceRecordedWaitTeaching, "never takes "+tracequery.RootCauseOnChainBasisHostWakeupEdge+" and is on-chain only as a "+tracequery.RootCauseOnChainBasisSemanticChainIntervalRelation+" row") {
		t.Fatal("the teaching no longer names the bases this test pins; re-pin the sentence it states")
	}
	sawRelation := false
	for _, c := range hmc378StanceNames {
		shapes := map[string]string{
			// relay-200 records the marker over its own sleep, a chain
			// window, and wakes the analysed thread.
			"relay": hmc378RecordedWaitCapture(t, c.name),
			// waker-150 records the marker while it runs inside its chain
			// window, before it wakes the analysed thread.
			"waker": hmc376WakerCapture(t, c.name, 10.150000, 10.199000, 0),
		}
		for shape, path := range shapes {
			_, native := hmc376QueryTarget(t, path, "root_cause_rank", map[string]any{"pid": 100, "target_scope": "thread"}, 10.0, 10.31)
			if native.RootCauseRank == nil {
				t.Fatalf("%s %s: no ranking", shape, c.name)
			}
			for _, row := range native.RootCauseRank.Items {
				if !c.waits || row.Thread.PID == 100 || row.SpanName != c.name {
					continue
				}
				switch {
				case row.OnChainBasis == tracequery.RootCauseOnChainBasisHostWakeupEdge, row.OnChainBasis == tracequery.RootCauseOnChainBasisSelfDeterministicSpan:
					t.Errorf("%s %s: a recorded wait of another thread took basis %s: %s", shape, c.name, row.OnChainBasis, hmc376RowLabel(row))
				case row.ChainRelevance == "on_chain" && row.OnChainBasis != tracequery.RootCauseOnChainBasisSemanticChainIntervalRelation:
					t.Errorf("%s %s: an on-chain recorded wait of another thread is not a chain-interval relation row: %s", shape, c.name, hmc376RowLabel(row))
				case row.ChainRelevance == "on_chain":
					sawRelation = true
				}
			}
		}
	}
	if !sawRelation {
		t.Fatal("no recorded wait of another thread reached the chain; the shapes no longer exercise the pin")
	}
}
