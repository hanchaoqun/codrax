package tracequery

import (
	"maps"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC415RankPreservesBelowThresholdSemanticWork(t *testing.T) {
	raw, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ marker, semantic, measured string }{
		{"JIT compiling void app.draw() (kind=optimized) from /data/app/base.apk", "jit_compile", types.TraceMeasuredJITCompile},
		{"H:FullGC::RunPhases;foreground", "gc_pause", types.TraceGCExecution},
	} {
		t.Run(tc.semantic, func(t *testing.T) {
			data := strings.Replace(string(raw), "AppImage:Updating", tc.marker, 1)
			data = strings.Replace(data, "AppImage:Updating", "unrelated child", 1)
			idx := buildTraceIndex(t, "rank.ftrace", data)
			for _, end := range []float64{5.020, 5.160} {
				q := Query{PID: 100, TimeStart: 5, TimeEnd: end, TimeStartSet: true, TimeEndSet: true, Limit: 32}
				rank := BuildRootCauseRank(idx, q)
				var rows []RootCauseRankItem
				for _, row := range rank.Items {
					if row.Rank > 0 && row.Thread.PID == q.PID && (row.Type == tc.semantic || row.Type == tc.measured) {
						rows = append(rows, row)
					}
				}
				// The same marker spans 15 ms including a nested 2 ms operation.
				// Its exclusive Running (7 ms) meets 5% only in the narrow window.
				if end == 5.020 {
					if len(rows) != 1 || !rootCauseItemIsOnChain(rows[0]) {
						t.Fatalf("end %.3f: need exactly one on-chain semantic seat, got %d", end, len(rows))
					}
					row := rows[0]
					if row.Type != tc.measured || row.RunningMs != 7 || row.EffectiveImpactMs != 7 {
						t.Fatalf("lost exclusive Running: %s running=%g effective=%g", row.Type, row.RunningMs, row.EffectiveImpactMs)
					}
					continue
				}
				// The wider window keeps one wall-clock account, including
				// the 5 ms waiting inside that span and 10 ms outside the wait.
				if len(rows) != 2 || rows[0].OwnWorkAccount == "" || rows[0].OwnWorkAccount != rows[1].OwnWorkAccount {
					t.Fatalf("end %.3f: expected a single partitioned wall-clock account, got %d seats", end, len(rows))
				}
				want := map[string]float64{SemanticOwnWorkAccountPartOwnWork: 10, SemanticOwnWorkAccountPartChainWait: 5}
				for _, row := range rows {
					ms, ok := want[row.OwnWorkAccountPart]
					if !ok || !rootCauseItemIsOnChain(row) || row.Type != tc.semantic || math.Abs(row.EffectiveImpactMs-ms) > 1e-6 || row.RunningMs != 0 {
						t.Fatalf("invalid account part: %s %q running=%g effective=%g", row.Type, row.OwnWorkAccountPart, row.RunningMs, row.EffectiveImpactMs)
					}
					delete(want, row.OwnWorkAccountPart)
				}
			}
		})
	}
}

func TestHMC415WaitAuthority(t *testing.T) {
	for _, path := range []string{"testdata/art_app_image_update.ftrace", "testdata/gc_dependency_execution.ftrace"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		data := strings.Replace(string(raw), "AppImage:Updating", "GC: Wait For Completion", 1)
		data = strings.Replace(data, "AppImage:Updating", "unrelated child", 1)
		idx := buildTraceIndex(t, "rank.ftrace", data)
		q := Query{PID: 100, TimeStart: 5, TimeEnd: 5.020, TimeStartSet: true, TimeEndSet: true, Limit: 32}
		rank := BuildRootCauseRank(idx, q)
		if len(rank.Items) == 0 || rank.Items[0].Type != types.TraceGCCompletionWait || rank.Items[0].Rank != 1 ||
			rank.Items[0].SleepMs != 5 || rank.Items[0].RankFamilyKey == "" {
			t.Fatalf("%s: missing 5 ms measured wait owner", path)
		}
		for _, item := range rank.Items {
			if item.Thread.PID == q.PID && (item.Type == "gc_pause" || item.Type == types.TraceRuntimePause) {
				t.Fatalf("%s: duplicate claimant %s", path, item.Type)
			}
		}
		found := false
		for _, item := range rank.AbsorbedItems {
			if item.Type == "gc_pause" && item.Rank == 0 && item.AbsorbedIntoFamily == rank.Items[0].RankFamilyKey &&
				math.Abs(item.ActualImpactMs-15) < 1e-6 {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: lost underlying 15 ms operation", path)
		}
	}
}

func TestHMC415SchedulerPlacementUsesIndependentTopology(t *testing.T) {
	for _, tc := range []struct {
		source, topology, domains string
		want                      bool
	}{
		{CoreCapabilitySourceDefault, CoreCapabilityTopologyComovement, ClusterFreqSourceDerived, false},
		{CoreCapabilitySourceDefault, CoreCapabilityTopologyKeyedRail, ClusterFreqSourceDerived, true},
		{CoreCapabilitySourceDefault, "", ClusterFreqSourceExplicit, true},
		{CoreCapabilitySourceEvidence, "", ClusterFreqSourceDerived, true},
		{"", "", ClusterFreqSourceExplicit, false},
	} {
		m := coreCapabilityMap{source: tc.source, topologySource: tc.topology, domains: clusterFreqDomains{source: tc.domains}}
		if schedulerPlacementTopologyKnown(m) != tc.want {
			t.Fatalf("unexpected placement authority: %+v", tc)
		}
	}
}

func TestHMC415RecordedWaitEvidenceIsExactAndUnambiguous(t *testing.T) {
	const name = "WaitForGcToComplete"
	target := ThreadRef{PID: 72}
	chain := &ChainResult{Target: target, directDependencyWindows: map[int][]targetWaitDependencyWindow{
		9: {{startTs: 1, endTs: 1.005}},
	}}
	spans := []TraceSpanSummary{{Thread: target, Name: name, Kind: "sync", SourcePath: "a", StartLine: 1, EndLine: 10}}
	own := RootCauseRankItem{Thread: target, Type: "gc_pause", SemanticClass: "gc_pause", SpanName: name,
		PhysicalSourcePath: "a", Source: "window_stats.trace_spans.semantic", ChainRelevance: "on_chain",
		LineStart: 1, LineEnd: 10, StartTs: 1, EndTs: 1.005, SleepMs: 5, EffectiveImpactMs: 5}
	detail := own
	detail.Type, detail.Source = types.TraceGCCompletionWait, "window_stats.trace_spans."+types.TraceGCCompletionWait
	detail.OnChainBasis, detail.MemberLineRanges = RootCauseOnChainBasisSelfWallClockInterval, []string{"1..10"}
	detail.semanticMemberIntervals = []foldInterval{{start: 1, end: 1.005}}
	relay := own
	relay.Thread.PID = 9
	check := func(want map[int]int, pool ...RootCauseRankItem) {
		t.Helper()
		got := map[int]int{}
		reconcileRecordedWaitMeasurements(pool, chain, spans, got)
		if !maps.Equal(want, got) {
			t.Fatalf("absorbed seats: got %v want %v", got, want)
		}
	}
	check(map[int]int{1: 0}, own, detail, relay)
	check(map[int]int{0: 1}, own, detail)
	check(nil, own, detail, relay, own)
	other := own
	other.PhysicalSourcePath = "b"
	check(nil, other, detail, relay)
	other = own
	other.EndTs += 1e-9
	check(nil, other, detail, relay)
	relay.Thread.PID = 8
	check(map[int]int{0: 1}, own, detail, relay) // same interval, but not the waker
}

func TestHMC415MeasuredSeatBudgetCountsOnlyProvenSelfBreakdowns(t *testing.T) {
	base := hmc376BoardRow("runnable_wait", 42, 1, "on_chain", false)
	item := hmc376BoardRow(types.TraceGraphicsAPIWork, 11, 10, "on_chain", false)
	item.OnChainBasis = RootCauseOnChainBasisSelfDeterministicSpan
	kept, _ := selectRootCauseRankCapSurvivors([]RootCauseRankItem{item, base}, 1)
	if len(kept) != 1 {
		t.Fatal("a type token without physical intervals expanded the board")
	}
	item.semanticMemberIntervals = []foldInterval{{start: 3, end: 3.01}}
	kept, _ = selectRootCauseRankCapSurvivors([]RootCauseRankItem{item, base}, 1)
	if len(kept) != 2 || kept[1].Thread.PID != 42 {
		t.Fatal("a measured self breakdown evicted the upstream seat")
	}
	for _, basis := range []string{"", RootCauseOnChainBasisHostWakeupEdge} {
		other := item
		other.Type, other.OnChainBasis = types.TraceGCExecution, basis
		if n := rootCauseRankSupplementalOnChainSeats([]RootCauseRankItem{item, item, other, base}); n != 1 {
			t.Fatalf("basis=%q: duplicate or non-self rows changed the supplement: %d", basis, n)
		}
	}
}
