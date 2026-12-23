package tool

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC431BlockRequestDisplayUnits(t *testing.T) {
	// RQ's independent issue byte count is deliberately not 8 * 512.
	const body = "io-40 (40) [001] .... 1.001000: block_rq_issue: 8,0 R 1024 () 64 + 8 [io]\n" +
		"irq-2 (2) [001] .... 1.002000: block_rq_complete: 8,0 R () 64 + 8 [0]\n" +
		"bio-41 (41) [001] .... 1.003000: block_bio_queue: 8,0 R 128 + 8 [bio]\n" +
		"irq-2 (2) [001] .... 1.004000: block_bio_complete: 8,0 R 128 + 8 [0]\n" +
		"io-40 (40) [001] .... 1.005000: f2fs_direct_IO_exit: dev=8:0 ino=0x9 pos=0 len=4096 rw=read ret=2048\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "units.systrace")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := &types.BusContext{RepoRoot: dir, WorkDir: dir, Mutable: types.NewMutableState("Inspect IO lengths")}
	result := businessRefTestQuery(t, ctx, map[string]any{"view": "window_stats", "path": path, "time_start": 1, "time_end": 1.01})
	stats := businessSpanSchedulerPublicPayload(t, result).WindowStats
	if stats == nil || len(stats.IOLatencies) != 2 || stats.IOActivity == nil {
		t.Fatal("missing measured RQ/BIO pairs or independent byte counts")
	}
	foundBytes := false
	for _, g := range stats.IOActivity.Groups {
		if g.EndpointFamily == "block_rq" && g.Phase == "start" && g.ByteCaliber == "request_bytes" {
			foundBytes = g.Values.KnownBytes != nil && *g.Values.KnownBytes == 1024
		}
	}
	if !foundBytes {
		t.Fatal("RQ issue bytes must come from the explicit wire field")
	}
	for _, tc := range []struct{ family, sector, issuer string }{{"block_rq", "64", "io-40"}, {"block_bio", "128", "bio-41"}} {
		var summary string
		for _, row := range result.Observations {
			if row.Predicate != "io_latency" || row.Object != tc.family {
				continue
			}
			if row.ClaimKey != "io_latency:"+tc.family+":8,0:R:"+tc.sector+":8" || row.Unit != "ms" ||
				!slices.Contains(row.RichNotes, "io_len=8") || !slices.Contains(row.RichNotes, "io_sector="+tc.sector) ||
				row.IORequestEndpoints == nil || row.IORequestEndpoints.Length != "8" || row.IORequestEndpoints.Sector != tc.sector {
				t.Fatalf("changed native identity: %s %s %+v %v", row.ClaimKey, row.Unit, row.IORequestEndpoints, row.RichNotes)
			}
			summary = row.Summary
		}
		for face, line := range map[string]string{
			"observation": summary,
			"preview":     traceQuerySummaryLineWithPrefix(result.Summary, "- io_latency family="+tc.family+" "),
			"evidence":    traceQuerySummaryLineWithPrefix(result.Summary, "- "+tc.issuer+" io_latency "),
		} {
			if !strings.Contains(line, "sector="+tc.sector+" len=8 len_unit=sectors") || strings.Contains(line, "4096") {
				t.Errorf("%s %s: missing sector unit or invented byte length: %s", tc.family, face, line)
			}
		}
	}
	events := businessRefTestQuery(t, ctx, map[string]any{"view": "event_search", "path": path, "pattern": "f2fs_direct_IO_exit"})
	if !strings.Contains(events.Summary, "len=4096 ret=2048") || strings.Contains(events.Summary, "len_unit=sectors") {
		t.Errorf("filesystem length changed: %s", events.Summary)
	}
}
