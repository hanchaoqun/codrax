package tracequery_test

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/hitraceconv"
	tq "github.com/hanchaoqun/codrax/internal/tracequery"
)

// Physical RQ events, independently paired in integer microseconds. In WCHS
// the longest request contributes the shortest interval in the query. A
// range derived from clipped durations would reverse that witness's role.
func TestIOResidenceOriginalGZIP(t *testing.T) {
	src := os.Getenv("CODRAX_REAL_RQ_GZIP_INPUT")
	if src == "" {
		t.Skip("set CODRAX_REAL_RQ_GZIP_INPUT to the pinned reference trace")
	}
	tmp := t.TempDir()
	prepared, err := hitraceconv.PrepareGzipTraceText(t.Context(), hitraceconv.Options{
		InputPath: src, OutputPath: filepath.Join(tmp, "decoded.systrace"), RuntimeAnchor: filepath.Join(tmp, "runtime"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if prepared.SourceSHA256 != "4d66880019663f81462fe5df1615da58b368b6c5225e211dae88600cfc5396e9" ||
		prepared.DecodedSHA256 != "f9d1e3a77441e38eaf659272d7430f5227cb1434ef4251c2425b213d3069b572" {
		t.Fatal("reference trace or decoded source changed")
	}
	const lo, hi = 170438.570, 170438.575
	idx, err := tq.BuildIndexWithOptions(t.Context(), prepared.DecodedPath, tq.BuildOptions{
		AllowWindowedParse: true, CollectBlockInFlight: true,
		TimeStart: lo, TimeEnd: hi, TimeStartSet: true, TimeEndSet: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	stats := tq.Run(idx, tq.Query{
		View: "window_stats", TimeStart: lo, TimeEnd: hi, TimeStartSet: true, TimeEndSet: true, Limit: 1,
	}).WindowStats
	if stats == nil || stats.IOInFlight == nil || len(stats.IOInFlight.OperationRollups) != 1 {
		t.Fatal("missing in-flight census or same-device rollup")
	}
	type expected struct{ pairs, minUS, maxUS, areaUS int }
	want := map[string]expected{
		"WCHS": {16, 56, 139, 1451}, "RS": {1, 298, 298, 241},
		"FS": {1, 706, 706, 706}, "WFCHS": {1, 200, 200, 200},
	}
	us := func(ms float64) int { return int(math.Round(ms * 1000)) }
	check := func(op string, count int, full *tq.IOInFlightResidenceRange, v *tq.IOInFlightValues, w expected) {
		t.Helper()
		if full == nil || v == nil || (expected{count, us(full.Min), us(full.Max), us(v.RequestMs)}) != w {
			t.Fatalf("%s pairs=%d full=%+v window=%+v, want %+v", op, count, full, v, w)
		}
	}
	found := false
	for _, g := range stats.IOInFlight.Groups {
		w, ok := want[g.Operation]
		if !ok || g.Layer != "block" || g.EndpointFamily != "block_rq" || g.Dev != "12,80" {
			t.Fatalf("unexpected or duplicate group: %s/%s/%s/%s", g.Layer, g.EndpointFamily, g.Dev, g.Operation)
		}
		check(g.Operation, g.AcceptedPairCount, g.FullResidenceMs, g.Values, w)
		delete(want, g.Operation)
		for _, m := range g.Members {
			if g.Operation == "WCHS" && m.IssueLocalLine == 200897 && m.CompleteLocalLine == 200919 {
				found = m.FullResidenceMs != nil && us(*m.FullResidenceMs) == 139 &&
					m.WindowContributionMs != nil && us(*m.WindowContributionMs) == 51
			}
		}
	}
	if !found || len(want) != 0 {
		t.Fatalf("right-edge witness=%t missing groups=%v", found, want)
	}
	r := stats.IOInFlight.OperationRollups[0]
	check("all operations", r.AcceptedPairCount, r.FullResidenceMs, r.Values, expected{19, 56, 706, 2598})
	// The final 51 µs also include RS: the WCHS peak alone omits them.
	if d, mix := r.DepthDuration, r.PeakComposition; d == nil || d.PeakDepth != 2 || d.PeakSpans != 9 ||
		us(d.PeakDurationMs) != 326 || mix == nil || us(mix.SingleOperationMs) != 275 || us(mix.MultipleOperationsMs) != 51 {
		t.Fatalf("merged peak=%+v composition=%+v", d, mix)
	}
}
