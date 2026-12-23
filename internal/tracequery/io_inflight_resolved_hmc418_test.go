package tracequery

import (
	"reflect"
	"strings"
	"testing"
)

func TestHMC418IOResolvedZeroWindow(t *testing.T) {
	body := ioInflightPublicRQ(ioInflightPublicPair{0, .004}) +
		strings.ReplaceAll(ioInflightPublicRQ(ioInflightPublicPair{.005, .009}), "8,0 R ", "8,0 W ") +
		"tail-1 (1) [003] .... 0.010000000: tracing_mark_write: B|1|tail\n"
	idx := buildTraceIndex(t, "rebased.systrace", body)
	query := func(q Query) *IOInFlightStats {
		t.Helper()
		q.View = "window_stats"
		stats := Run(idx, q).WindowStats
		if stats == nil || stats.IOInFlight == nil {
			t.Fatal("missing public result")
		}
		return ioInflightPublicDecode(t, *stats)
	}
	ref := query(Query{TimeStartSet: true, TimeEnd: .01})
	if ref.Window == nil || ref.Window.StartTs != 0 || ref.Window.EndTs != .01 ||
		len(ref.Groups) != 2 || len(ref.OperationRollups) != 1 || ref.OperationRollups[0].EndpointWindowCounts == nil || ref.OperationRollups[0].EndpointWindowCounts.BothInside != 2 {
		t.Fatalf("unexpected explicit baseline: %+v", ref)
	}
	for _, g := range ref.Groups {
		if g.IssueCount != 1 || g.PairedStartsInWindow == nil || *g.PairedStartsInWindow != 1 || g.AcceptedPairCount != 1 ||
			g.EndpointWindowCounts == nil || g.EndpointWindowCounts.BothInside != 1 {
			t.Fatalf("unexpected group: %+v", g)
		}
	}
	for _, q := range []Query{{}, {TimeEnd: .01}} {
		got := query(q)
		if !reflect.DeepEqual(got, ref) {
			t.Errorf("resolved zero start with end=%g changed counts: %+v", q.TimeEnd, got)
		}
	}
}
