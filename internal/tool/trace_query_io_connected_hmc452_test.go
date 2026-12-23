package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC452SingleCoverageSurfaces(t *testing.T) {
	const point = "io-40 (40) [003] .... 1.010000000: block_rq_issue: 8,0 R 4096 () 8 + 8 [io]\n" +
		"irq-2 (2) [003] .... 1.010000000: block_rq_complete: 8,0 R () 8 + 8 [0]\n"
	const adjacent = "io-40 (40) [003] .... 1.000000000: block_rq_issue: 8,0 R 4096 () 8 + 8 [io]\n" +
		"irq-2 (2) [003] .... 1.010000000: block_rq_complete: 8,0 R () 8 + 8 [0]\n" +
		"io-40 (40) [003] .... 1.010000000: block_rq_issue: 8,0 R 4096 () 16 + 8 [io]\n" +
		"irq-2 (2) [003] .... 1.070000000: block_rq_complete: 8,0 R () 16 + 8 [0]\n"
	for _, tc := range []struct{ name, body, want string }{
		{"point", point, "在途并集0段；本组空档1段。"},
		{"adjacent", adjacent, "在途并集分1段，最长连续70 ms；本组空档0段。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, stats, row, compact := ioInFlightPrecisionPublicQuery(t, tc.body, 1, 1.07, 0, 0)
			g := stats.Groups[0]
			for key, text := range map[string]string{
				"query": result.Summary, "compact": compact,
				"typed": traceObservationNoteValue(row.RichNotes, types.TraceNoteKeyIOInFlightCoverage),
				"table": traceQueryIOInFlightReceipt(row, stats, g), "subtotal": ioSweepNote(g.Values, g.DepthDuration, true),
			} {
				if !strings.Contains(text, tc.want) {
					t.Errorf("%s missing %s", key, tc.want)
				}
			}
		})
	}
}

func TestHMC452CoverageRequiresNativeRunEvidence(t *testing.T) {
	v := &tracequery.IOInFlightValues{BusyMs: 6}
	d := tracequery.IntervalDepthDuration{WindowMs: 10, ZeroContributionMs: 4, PositiveSpans: 2, ZeroSpans: 1, LongestPositiveMs: 4}
	if ioConnectedSpans(v, &d) == "" {
		t.Fatal("native run account absent")
	}
	for _, edit := range []func(*tracequery.IntervalDepthDuration){
		func(d *tracequery.IntervalDepthDuration) { d.PositiveSpans, d.ZeroSpans, d.LongestPositiveMs = 0, 0, 0 },
		func(d *tracequery.IntervalDepthDuration) { d.LongestPositiveMs = 7 },
		func(d *tracequery.IntervalDepthDuration) { d.ZeroSpans = 0 },
		func(d *tracequery.IntervalDepthDuration) { d.PositiveSpans = 4 },
		func(d *tracequery.IntervalDepthDuration) { d.ZeroContributionMs = 8 },
	} {
		copy := d
		edit(&copy)
		if s := ioConnectedSpans(v, &copy); s != "" {
			t.Errorf("inferred from stale or inconsistent evidence: %s", s)
		}
	}
}
