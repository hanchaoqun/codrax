package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestTraceQueryEventLookupKeepsHitsOutsideIOEndpointWindow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lookup.systrace")
	body := "reader-11 (11) [000] .... 0.999800: block_rq_issue: 8,0 R 4096 () 1000 + 8 [reader]\n" +
		"reader-11 (11) [000] .... 1.000000: block_rq_issue: 8,0 R 4096 () 2000 + 8 [reader]\n" +
		"irq-12 (2) [000] .... 1.009999999: block_rq_complete: 8,0 R () 1000 + 8 [0]\n" +
		"irq-12 (2) [000] .... 1.010000: block_rq_complete: 8,0 R () 2000 + 8 [0]\n" +
		"reader-11 (11) [000] .... 1.010100: block_bio_queue: 8,0 R 5000 + 8 [reader]\n" +
		"reader-11 (11) [000] .... 1.010200: print: C|11|block_rq_complete|1\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := &types.BusContext{RepoRoot: dir, WorkDir: dir, Mutable: types.NewMutableState("lookup")}
	result := businessRefTestQuery(t, ctx, map[string]any{"view": "event_search", "path": path, "time_start": json.Number("1.0"), "time_end": json.Number("1.01")})
	record := requireEventSearchInventory(t, result)
	c := record.EventSearchInventory.Coverage
	if record.SourceRef.QueryWindowKnown || !record.EventSearchInventory.RowsComplete || c.MatchedTotal != 6 ||
		c.ScanScope == nil || c.ScanScope.TimeStart != .9995 || c.ScanScope.TimeEnd != 1.0105 {
		t.Fatalf("lookup changed scope, acquired measurement authority or dropped hits: %+v", c)
	}
	if strings.Contains(result.Summary, "selected_window=0.999500..1.010500") || !strings.Contains(result.Summary, "role=lookup_only") ||
		!strings.Contains(result.Summary, "io_endpoint_window=[1.000000,1.010000)") || !strings.Contains(result.Summary, "ts=1.009999999 ") {
		t.Fatal(result.Summary)
	}
	var next map[string]any
	var emitted int
	for _, line := range strings.Split(result.Summary, "\n") {
		if _, encoded, ok := strings.Cut(line, "optional_next_trace_query="); ok {
			if err := json.Unmarshal([]byte(encoded), &next); err != nil {
				t.Fatal(err)
			}
		}
		if strings.HasPrefix(line, "- line=") {
			emitted++
			outside := strings.HasPrefix(line, "- line=1 ") || strings.HasPrefix(line, "- line=4 ") || strings.HasPrefix(line, "- line=5 ")
			if strings.Contains(line, " outside_endpoint_window ") != outside {
				t.Fatalf("incorrect endpoint classification: %s", line)
			}
		}
	}
	if emitted != 6 || next["time_start"] != "1.0" || next["time_end"] != "1.01" || next["view"] != "window_stats" {
		t.Fatalf("lost rows or original measurement bounds: %d %+v", emitted, next)
	}
	follow := businessRefTestQuery(t, ctx, next)
	stats := businessSpanSchedulerPublicPayload(t, follow).WindowStats
	if stats == nil || stats.IOActivity == nil || stats.IOActivity.Coverage.SupportedEndpointCount != 2 || stats.IOActivity.Window == nil ||
		stats.IOActivity.Window.StartTs != 1 || stats.IOActivity.Window.EndTs != 1.01 || stats.IOActivity.Window.EndInclusive {
		t.Fatal("measurement inherited the lookup population or lost its half-open window")
	}
}

func TestTraceQueryEventLookupNoInventedMeasurementWindow(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args map[string]any
		note string
	}{
		{"omitted", map[string]any{}, ""},
		{"line_precedence", map[string]any{"line_start": 3, "line_end": 5, "time_start": "1.0", "time_end": "1.01"}, ""},
		{"point", map[string]any{"time_start": "1.01", "time_end": "1.01"}, "requested_window=1.010000..1.010000"},
		{"open_left", map[string]any{"time_end": "1.01"}, "requested_window=unbounded..1.010000"},
		{"open_right", map[string]any{"time_start": "1.0"}, "requested_window=1.000000..unbounded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			ctx := &types.BusContext{RepoRoot: dir, WorkDir: dir, Mutable: types.NewMutableState("lookup")}
			tc.args["view"], tc.args["path"] = "event_search", path
			r := businessRefTestQuery(t, ctx, tc.args)
			record := requireEventSearchInventory(t, r)
			if record.SourceRef.QueryWindowKnown || !strings.Contains(r.Summary, "io_query_navigation") ||
				strings.Contains(r.Summary, "io_endpoint_window=") || strings.Contains(r.Summary, "outside_endpoint_window") {
				t.Fatal(r.Summary)
			}
			notes := strings.Join(record.RichNotes, "\n")
			for _, text := range []string{notes, r.Summary} {
				if tc.note == "" && strings.Contains(text, "matching_window_policy=") || tc.note != "" && !strings.Contains(text, tc.note) {
					t.Fatalf("wrong lookup metadata: %s", text)
				}
			}
		})
	}
}

func TestEventSearchBannerSeparatesDisplayPrecisionFromAppliedBounds(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ctx := &types.BusContext{RepoRoot: dir, WorkDir: dir, Mutable: types.NewMutableState("precision")}
	r := businessRefTestQuery(t, ctx, map[string]any{
		"view": "event_search", "path": path, "time_start": "1s 2ms 915ns", "time_end": "1s 9ms 999us 999ns",
	})
	for _, want := range []string{
		"time_start=1.002001", "time_end=1.010000",
		"normalized=1.002000915", "normalized=1.009999999",
		"exact_input_seconds=1.002000915", "exact_input_seconds=1.009999999",
		"scan_selector=time[1.002000915,1.009999999]",
	} {
		if !strings.Contains(r.Summary, want) {
			t.Errorf("missing %q: %s", want, r.Summary)
		}
	}
	for _, key := range []string{"line_start", "line_end"} {
		r := businessRefTestQuery(t, ctx, map[string]any{
			"view": "event_search", "path": path, key: 5, "time_start": "1.003s", "time_end": "1.004s",
		})
		if !strings.Contains(r.Summary, "query_tolerance_seconds=not_applied") ||
			strings.Contains(r.Summary, "matching_window=") || strings.Contains(r.Summary, "selected_window=") ||
			strings.Contains(strings.Join(requireEventSearchInventory(t, r).RichNotes, " "), "matching_window_policy=") {
			t.Fatalf("line bounds must not acquire a time selector: %s", r.Summary)
		}
	}
}
