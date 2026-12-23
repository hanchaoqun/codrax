package tracequery

import (
	"encoding/json"
	"math"
	"testing"
)

func TestHMC414PeakRangeSchedulerSameDepthExchange(t *testing.T) {
	idx := buildTraceIndex(t, "runs.systrace", concurrencyPublicTrace(
		concurrencyPublicWake(1.001, 10), concurrencyPublicSwitch(1.003, 0, 0, 10, "S"),
		concurrencyPublicWake(1.005, 11), concurrencyPublicSwitch(1.007, 1, 0, 11, "S"),
		concurrencyPublicWake(1.007, 12), concurrencyPublicSwitch(1.009, 2, 0, 12, "S"),
	))
	r := Run(idx, Query{View: "window_stats", TimeStart: 1, TimeEnd: 1.010, TimeStartSet: true, TimeEndSet: true})
	for _, g := range r.WindowStats.SchedulerConcurrency.Groups {
		if g.State != "runnable" {
			continue
		}
		d := g.DepthDuration
		if d == nil || d.PeakDepth != 1 || d.PeakSpans != 2 || d.PeakSpanMs == nil ||
			math.Abs(d.PeakSpanMs.Min-2) > 1e-7 || math.Abs(d.PeakSpanMs.Max-4) > 1e-7 || math.Abs(d.PeakDurationMs-6) > 1e-7 {
			t.Fatalf("expected two maximal runnable spans despite a change of thread: %+v", d)
		}
		return
	}
	t.Fatal("missing runnable population")
}

// The second peak is one connected span even though its request changes.
// A lower, earlier maximum (and the displayed prefix) must leave no residue.
func TestHMC414PeakRangeBeforeTruncation(t *testing.T) {
	var pairs []ioInflightPublicPair
	for i := 0; i < IOInFlightMemberLimit+22; i++ {
		start := 1 + float64(i)*.01
		pairs = append(pairs, ioInflightPublicPair{start, start + .001})
	}
	base := 2 + float64(len(pairs))*.01
	pairs = append(pairs, ioInflightPublicPair{base, base + .010}, ioInflightPublicPair{base, base + .002}, ioInflightPublicPair{base + .005, base + .007}, ioInflightPublicPair{base + .007, base + .009})
	stats := ioInflightPublicStats(t, ioInflightPublicRQ(pairs...), 1, base+.02)
	g := ioInflightPublicDecode(t, stats).Groups[0]
	if g.OmittedSegments == 0 || g.DepthDuration == nil || g.DepthDuration.PeakSpans != 2 || math.Abs(g.DepthDuration.PeakDurationMs-6) > 1e-7 {
		t.Fatal("missing late peak fixture")
	}
	b, err := json.Marshal(g.DepthDuration)
	var wire struct {
		Bounds *struct{ Min, Max float64 } `json:"peak_span_ms"`
	}
	if err != nil || json.Unmarshal(b, &wire) != nil || wire.Bounds == nil || math.Abs(wire.Bounds.Min-2) > 1e-7 || math.Abs(wire.Bounds.Max-4) > 1e-7 {
		t.Fatalf("cannot infer individual runs from the 6 ms sum: %s", b)
	}
}
