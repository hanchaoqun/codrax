package tracequery

import (
	"math"
	"strings"
	"testing"
)

func TestHMC406LatencyOriginIsNotRoundedOrInferred(t *testing.T) {
	p := IOPressureSummary{BlockMaxLatencyMs: 5, StorageMaxLatencyMs: 5}
	block := StorageLatencySummary{Layer: "block", PairedCount: 1, MaxLatencyMs: 5}
	scsi := StorageLatencySummary{Layer: "scsi", PairedCount: 1, MaxLatencyMs: 5}
	for _, tc := range []struct {
		a, b StorageLatencySummary
		want string
	}{
		{block, scsi, "block+non_block"},
		{scsi, block, "block+non_block"},
		{StorageLatencySummary{Layer: "block", PairedCount: 1, MaxLatencyMs: 4.99999}, scsi, "non_block"},
		{StorageLatencySummary{Layer: "block", PairedCount: 1, MaxLatencyMs: 5.00001}, scsi, ""},
		{StorageLatencySummary{Layer: "block", MaxLatencyMs: 5}, scsi, ""},
		{StorageLatencySummary{PairedCount: 1, MaxLatencyMs: 5}, scsi, ""},
	} {
		if got := p.StorageMaxOrigin([]StorageLatencySummary{tc.a, tc.b}); got != tc.want {
			t.Errorf("origin=%q, want %q", got, tc.want)
		}
	}
	if p.StorageMaxOrigin(nil) != "" {
		t.Fatal("same maximum values do not establish source")
	}
}

func TestHMC406LatencyCountAndMaxOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, body, basis, origin string
		count, paired             int
	}{
		{"orphan",
			"irq-2 (2) [001] .... 1.001000: block_rq_complete: 8,0 R () 1024 + 8 [0]\n",
			"cohort_starts+orphan_done", "", 1, 0},
		{"generic",
			"scsi-40 (40) [001] .... 0.999000: scsi_dispatch_cmd_start: dev=12,80 op=read bytes=4096\n" +
				"scsi-40 (40) [001] .... 1.004000: scsi_dispatch_cmd_done: dev=12,80 op=read bytes=4096\n",
			"cohort_endpoints", "non_block", 2, 1},
		{"both_edges", ioInflightPublicRQ(ioInflightPublicPair{.995, 1}, ioInflightPublicPair{1.01, 1.014}),
			"cohort_starts+orphan_done", "block", 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stats := ioInflightPublicStats(t, tc.body, 1, 1.01)
			if len(stats.StorageLatencyByLayer) != 1 {
				t.Fatalf("latency rows=%d", len(stats.StorageLatencyByLayer))
			}
			s := stats.StorageLatencyByLayer[0]
			if s.Count != tc.count || s.PairedCount != tc.paired {
				t.Fatalf("wrong cohort: %+v", s)
			}
			for _, want := range []string{"count_basis=" + tc.basis, "not window starts"} {
				if !strings.Contains(s.Summary, want) {
					t.Errorf("missing %s: %s", want, s.Summary)
				}
			}
			if tc.paired == 0 {
				if stats.IOPressureSummary != nil || s.UnpairedDoneCount != 1 {
					t.Error("orphan became latency evidence")
				}
				return
			}
			p := stats.IOPressureSummary
			if p == nil || math.Abs(p.Score-5) > 1e-6 || !strings.Contains(p.Summary, "storage_max_origin="+tc.origin) {
				t.Errorf("missing actual maximum origin or score drift: %+v", p)
			}
			if stats.IOInFlight == nil || len(stats.IOInFlight.Groups) != 1 || stats.IOInFlight.Groups[0].IssueCount != 0 {
				t.Error("an intersecting cohort must not imply any in-window starts")
			}
		})
	}
}
