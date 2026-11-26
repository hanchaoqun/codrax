package tool

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Through the public trace_query entry, the projection's ×N merged D row
// carries its members' Σ as its split, not the first member's. The synthetic
// capture is the R10P-4 shape: the analysed thread's D account split by proven
// caller into 3, 2, 1 and 0.5 ms seats and a 0.8 ms remainder; the projection
// merges the five seats into one 7.300 ms row, whose split at the base was the
// seed's 3.000 ms. Every member breaks down its own value, so the row's split
// is plain (no qualifier).
func TestHMC378MergedDRowSplitIsItsMembersSumAtThePublicEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hmc378_merged_split.systrace")
	if err := os.WriteFile(path, []byte(hmc377R10P4Trace()), 0o644); err != nil {
		t.Fatal(err)
	}
	d := hmc377DeliverWindow(t, path, 100, 10.000, 10.100)
	members := 0
	for _, item := range d.rank.Items {
		if item.Thread.PID == 100 && item.Type == "d_state_or_io_wait" {
			members++
			if math.Abs(item.DStateMs-item.ImpactMs) > 0.0005 || item.IOWaitMs != 0 {
				t.Fatalf("premise: each D seat breaks down its own value: %+v", item)
			}
		}
	}
	if members != 5 {
		t.Fatalf("premise: five D seats of the analysed thread, got %d", members)
	}
	bus := newBusForMutationTest()
	bus.AnalysisIR = &types.AnalysisIR{RequestModel: types.RequestModel{Intent: types.IntentTrace, Scenario: types.ScenarioPerformanceBottleneck}}
	bus.ToolResults = d.results
	set := types.CompileTraceCausalProjectionSet(types.CompileObservationLedger(types.ObservationLedgerInputFromBusContext(bus, types.ObservationExtractLedgerEvidenceLimit)))
	lanes := map[string]int{}
	for _, projection := range set.Projections {
		for name, lane := range map[string][]types.TraceCausalProjectionNode{"ranked_seats": projection.RankedSeats, "on_chain_causes": projection.OnChainCauses} {
			for _, node := range lane {
				if node.MergedCount != 5 || node.Object != "d_state_or_io_wait" {
					continue
				}
				lanes[name]++
				if math.Abs(node.ImpactMS-7.3) > 1e-9 || math.Abs(node.DStateSplitMS-7.3) > 1e-9 || node.IOWaitSplitMS != 0 {
					t.Errorf("%s: the ×5 row of %.3f ms must carry its members' Σ as its split, got d_state %.3f / io_wait %.3f",
						name, node.ImpactMS, node.DStateSplitMS, node.IOWaitSplitMS)
				}
				if node.MergedStateSplitBasis != "" || node.MergedStateSplitMembers != 0 {
					t.Errorf("%s: every member breaks down its own value, so the split is plain: %q %d", name, node.MergedStateSplitBasis, node.MergedStateSplitMembers)
				}
			}
		}
	}
	if lanes["ranked_seats"] != 1 || lanes["on_chain_causes"] != 1 {
		t.Fatalf("premise: the merged row sits in both lanes once, got %v", lanes)
	}
}
