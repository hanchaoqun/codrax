package tracequery

import (
	"fmt"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracewire"
)

func TestPerfWithheldLeafDimensionsDoNotCreateNamedHotspots(t *testing.T) {
	for _, tc := range []struct {
		name, source, symbol, dso, status string
		wantSymbols, wantDSOs             int
	}{
		{"long-symbol", "trace_streamer_db", "", "lib.so", "leaf_symbol_over_budget", 0, 1},
		{"unrepresentable-flat-spelling", "trace_streamer_db", "", "lib.so", "leaf_symbol_spelling_unavailable", 0, 1},
		{"unrepresentable-flat-dso", "trace_streamer_db", "", "", "leaf_dso_identity_unavailable", 0, 0},
		// A new SQL status on a different producer does not alter its
		// own pre-existing fallback/quality policy, or qualify exact frames.
		{"other-source", "raw_perfdata_fallback", "", "lib.so", "leaf_symbol_over_budget", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire := fmt.Sprintf("worker-11 (10) [000] .... 1.100000: perf_sample: pid=10 tid=11 cpu=0 cpu_known=true sample_weight=19 event=cycles symbol=%q dso=%q ip=0x04 source=%s symbolization_status=%s clock=trace_streamer_db clock_confidence=calibrated callchain_status=missing", tc.symbol, tc.dso, tc.source, tc.status)
			idx := buildTraceIndex(t, "dimensions.perftrace", wire)
			q := Query{View: "perf_stats", TimeStart: 1, TimeEnd: 2}
			res := Run(idx, q)
			p := res.PerfStats
			if p == nil || p.SampleCount != 1 || p.TotalPeriod != 19 || len(p.TopSymbols) != tc.wantSymbols || len(p.TopDSO) != tc.wantDSOs {
				t.Fatalf("flat dimensions/denominator: %+v", p)
			}
			if p.Quality == nil || p.Quality.CallchainKnownCount != 0 || p.Quality.CallchainUnknownCount != 1 {
				t.Fatal("flat status signed a frame path")
			}
			q.View = "perf_timeline"
			tt := Run(idx, q).PerfTimeline
			if tt == nil {
				t.Fatal("missing timeline")
			}
			var seen int
			for _, b := range tt.Buckets {
				if b.SampleCount != 0 {
					seen += b.SampleCount
					if b.Period != 19 || b.TopSymbol != "" || b.TopDSO != tc.dso {
						t.Fatalf("timeline projected absent leaf/DSO: %+v", b)
					}
				}
			}
			if seen != 1 {
				t.Fatal("timeline lost sample")
			}
		})
	}
}

func TestPerfFlatLeafWithheldStatusIsSQLWriterOnly(t *testing.T) {
	row := tracewire.PerfSampleRow{Layout: tracewire.PerfSampleLayoutSourceOnlyIdentity, CPU: 0, CPUKnown: true, SampleWeight: 7, Event: "cycles", Source: tracewire.PerfSampleSourceTraceStreamerDB, SampleKind: tracewire.PerfSampleKindUnknown, Clock: tracewire.PerfSampleClockTraceStreamerDB, ClockConfidence: tracewire.PerfClockConfidenceCalibrated, CallchainStatus: tracewire.PerfCallchainStatusMissing, PerfSourceTID: 11}
	for _, status := range []tracewire.PerfSymbolizationStatus{tracewire.PerfSymbolizationLeafOverBudget, tracewire.PerfSymbolizationLeafSpellingUnavailable, tracewire.PerfSymbolizationLeafDSOUnavailable} {
		r := row
		r.SymbolizationStatus = status
		if _, e := tracewire.BuildPerfSampleBody(r); e != nil {
			t.Fatal(e)
		}
		r.Symbol = "invented"
		if _, e := tracewire.BuildPerfSampleBody(r); e == nil {
			t.Fatal("conflicting retained symbol")
		}
		r.Symbol = ""
		r.Source = tracewire.PerfSampleSourceSimpleperfReportSample
		r.Layout = tracewire.PerfSampleLayoutBase
		r.Clock = tracewire.PerfSampleClockRecord
		r.ClockConfidence = tracewire.PerfClockConfidenceAssumed
		r.PerfSourceTID = 0
		if _, e := tracewire.BuildPerfSampleBody(r); e == nil {
			t.Fatal("foreign writer acquired SQL status")
		}
	}
	r := row
	r.SymbolizationStatus = tracewire.PerfSymbolizationLeafDSOUnavailable
	r.DSO = "invented"
	if _, e := tracewire.BuildPerfSampleBody(r); e == nil {
		t.Fatal("conflicting retained library")
	}
}
