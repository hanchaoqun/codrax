package tool

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A one-row native preview shows only running. Its scope note must still
// distinguish all four intervening ready intervals from their envelope.
func TestHMC443NativeTimelineRepeatedStatePublic(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 32; i++ {
		from, to := 0, 41
		if i%2 == 1 {
			from, to = to, from
		}
		fmt.Fprintf(&body, "idle-0 (0) [000] .... 1.%03d000: sched_switch: prev_comm=p%d prev_pid=%d prev_prio=120 prev_state=R ==> next_comm=p%d next_pid=%d next_prio=120\n", i, from, from, to, to)
	}
	for _, view := range []string{"thread_timeline", "window_stats"} {
		t.Run(view, func(t *testing.T) {
			ctx, path := businessRefTestContext(t, body.String())
			query := func(end float64) types.RuntimeMeasurementTable {
				result := businessRefTestQuery(t, ctx, map[string]any{"source": "path", "path": path, "view": view, "pid": 41, "time_start": 1.0005, "time_end": end})
				if !result.Success {
					t.Fatal(result.Summary)
				}
				return nativeTimelinePublicTable(t, result, TraceThreadTimelinePredicate)
			}
			small := query(1.0085)
			if len(small.Rows) != 9 || small.Rows[0][1] != "运行" || len(small.Notes) < 4 {
				t.Fatalf("unexpected timeline: %v", small.Rows)
			}
			for _, want := range []string{"运行5段", "[1.000500,1.001000)", "[1.008000,1.008500)",
				"可运行4段：[1.001000,1.002000)、[1.003000,1.004000)、[1.005000,1.006000)、[1.007000,1.008000)"} {
				if !strings.Contains(small.Notes[1], want) {
					t.Errorf("missing %q from first-row handoff: %s", want, small.Notes[1])
				}
			}
			if strings.Contains(small.Notes[1], "[1.001000,1.008000)") || !strings.Contains(small.Notes[2], "唤醒是事件点") {
				t.Fatal("invented continuity or displaced wake boundary")
			}
			large := query(1.0285)
			if len(large.Rows) != 29 || !strings.Contains(large.Notes[1], "可运行14段") ||
				!strings.Contains(large.Notes[1], "省略") || strings.Contains(large.Notes[1], "[1.001000,1.002000)") {
				t.Errorf("large timeline must retain all rows and counts, not partial ranges: %s", large.Notes[1])
			}
		})
	}
}

func TestHMC443NativeTimelinePositiveClipsOnly(t *testing.T) {
	r, ref := nativeTimelineTestResult()
	tl := r.Timeline
	iv := func(s tracequery.ThreadState, a, b float64) tracequery.Interval {
		return tracequery.Interval{Thread: tl.Thread, State: s, StartTs: a, EndTs: b, DurationMs: (b - a) * 1000}
	}
	tl.Intervals = []tracequery.Interval{
		iv(tracequery.StateSSleep, 1, 1.0020001), iv(tracequery.StateRunning, 1.0020001, 1.009),
		iv(tracequery.StateSSleep, 1.009, 1.01), iv(tracequery.StateRunning, 1.01, 1.01),
	}
	obs := traceQueryNativeTimelineObservations(r, ref, "scope", "now")
	table := nativeTimelinePublicTable(t, types.ToolResult{Observations: obs}, TraceThreadTimelinePredicate)
	if len(table.Rows) != 4 || !strings.Contains(table.Notes[1], "S态睡眠2段：[1.000000,1.0020001)、[1.009000,1.010000)") ||
		strings.Contains(table.Notes[1], "运行2段") {
		t.Fatalf("collapsed precision or counted boundary-only row: %v", table.Notes)
	}
	tl.Intervals[1].StartTs = 1.001
	for _, row := range traceQueryNativeTimelineObservations(r, ref, "scope", "now") {
		if row.Predicate == TraceThreadTimelinePredicate {
			t.Fatal("invalid partition supplied a timeline")
		}
	}
}
