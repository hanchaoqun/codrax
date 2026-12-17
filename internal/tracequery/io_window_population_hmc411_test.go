package tracequery

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestHMC411PopulationBeforeGroupLimit(t *testing.T) {
	var body strings.Builder
	// One carry-in, nine in-window matched starts, two unmatched starts.
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&body, "io-40 (40) [003] .... %.6f: block_rq_issue: 8,%d R 4096 () 0 + 8 [io]\n", .999+float64(i)*.001, i)
	}
	for i := 10; i < 12; i++ {
		fmt.Fprintf(&body, "io-40 (40) [003] .... 1.009000: block_rq_issue: 8,%d R 4096 () 0 + 8 [io]\n", i)
	}
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&body, "irq-2 (2) [003] .... 1.010000: block_rq_complete: 8,%d R () 0 + 8 [0]\n", i)
	}
	stats := ioInflightPublicDecode(t, ioInflightPublicStats(t, body.String(), 1, 1.010))
	if stats.GroupCount != 12 || stats.OmittedGroups != 4 || stats.Coverage[0].AcceptedPairCount != 10 {
		t.Fatalf("fixture: %+v", stats.Coverage)
	}
	data, err := json.Marshal(stats.Coverage[0])
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Starts *struct {
			Issues  int `json:"issue_count"`
			Matched int `json:"paired_starts_in_window"`
		} `json:"window_starts"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Starts == nil || wire.Starts.Issues != 11 || wire.Starts.Matched != 9 {
		t.Fatalf("family confused with preview, pairs or completions: %s", data)
	}
}

func TestHMC411WindowPopulationScope(t *testing.T) {
	key := ioInFlightGroupKey{"A", "block", "block_rq", "8,0", "R"}
	full := Query{TimeStart: 1, TimeEnd: 2, TimeStartSet: true, TimeEndSet: true}
	for _, tc := range []struct {
		name                             string
		lines, mixed, stale, unavailable bool
	}{
		{name: "no overlap with starts"},
		{name: "line bounded", lines: true},
		{name: "distinct sources", mixed: true},
		{name: "inconsistent pair count", stale: true},
		{name: "unavailable", unavailable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := full
			if tc.lines {
				q.LineStart = 1
			}
			coverage := IOInFlightPairingCoverage{Family: "block", Status: IOInFlightCoverageAvailable, AcceptedPairCount: 1}
			if tc.stale {
				coverage.AcceptedPairCount = 2
			}
			if tc.unavailable {
				coverage.Status = IOInFlightCoverageUnavailable
			}
			starts := ioInFlightStarts{key: 1}
			if tc.mixed {
				other := key
				other.source = "B"
				starts[other] = 1
			}
			result := buildIOInFlightStats(q, blockPairingResult{starts: starts, coverage: coverage, census: []IOLatencySummary{{SourcePath: "A", EndpointFamily: key.family, Dev: key.dev, Op: key.operation, IssueTs: .99, CompleteTs: 1.01}}}, storagePairingResult{})
			got := result.Coverage[0].WindowStarts
			if tc.lines || tc.mixed || tc.stale || tc.unavailable {
				if got != nil {
					t.Fatalf("unqualified starts: %+v", got)
				}
			} else if got == nil || got.IssueCount != 1 || got.PairedStartsInWindow != 0 {
				t.Fatalf("equal totals are not a matched subset: %+v", got)
			}
		})
	}
}
