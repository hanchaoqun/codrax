package tool

import (
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A stale marginal is individually plausible (within both totals) but
// incompatible with its original partition. Never teach it on a side channel.
func TestHMC417PairedStartsAllSurfaces(t *testing.T) {
	for _, tc := range []struct {
		name    string
		matched int
		want    string
	}{
		{"consistent", 3, "3"}, {"contradiction", 0, ""}, {"partial_partition", 3, ""},
		{"legacy", 2, "2"}, {"zero", 0, "0"}, {"lines", 3, ""}, {"no_window", 3, ""},
		{"missing", 0, ""}, {"legacy_lines", 2, ""}, {"legacy_invalid", 5, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stats := &tracequery.IOInFlightStats{
				GroupCount: 1, Window: &tracequery.IOInFlightWindow{StartTs: 5, EndTs: 6},
				Groups: []tracequery.IOInFlightGroup{{
					SourcePath: "a.trace", Layer: "block", EndpointFamily: "rq", Dev: "8:1", Operation: "R",
					IssueCount: 6, AcceptedPairCount: 4, OmittedMembers: 4,
					PairedStartsInWindow: &tc.matched, EndpointWindowCounts: &tracequery.IOInFlightEndpointWindowCounts{BothInside: 2, IssueOnly: 1, CompleteOnly: 1},
				}},
			}
			g := &stats.Groups[0]
			switch tc.name {
			case "partial_partition":
				g.EndpointWindowCounts.CompleteOnly = 0
			case "legacy", "legacy_invalid":
				g.EndpointWindowCounts = nil
			case "legacy_lines":
				g.EndpointWindowCounts = nil
				stats.LineEnd = 8
			case "missing":
				g.PairedStartsInWindow = nil
			case "zero":
				g.EndpointWindowCounts = &tracequery.IOInFlightEndpointWindowCounts{CompleteOnly: 4}
			case "lines":
				stats.LineStart = 2
			case "no_window":
				stats.Window = nil
			}
			withoutWindow := stats.LineStart != 0 || stats.LineEnd != 0 || stats.Window == nil
			if withoutWindow {
				stats.Coverage = []tracequery.IOInFlightPairingCoverage{{
					Family: "block", Status: tracequery.IOInFlightCoverageAvailable, AcceptedPairCount: 4,
					WindowStarts: &tracequery.IOInFlightWindowStarts{IssueCount: 6, PairedStartsInWindow: 3},
				}}
			}
			var b strings.Builder
			writeTraceIOInFlight(&b, stats)
			ref := types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: g.SourcePath, PayloadRef: "result.json", QueryScopeID: "selected"}
			obs := traceQueryTypedIOInFlightObservations(stats, ref, "selected", "")
			if len(obs) < 2 || obs[0].Predicate != "io_inflight" {
				t.Fatal("lost original groups")
			}
			r := obs[0]
			pub, ok := types.DecodeRuntimeMeasurementPublication(r)
			if !ok || len(pub.Tables) == 0 {
				t.Fatal("lost native summary")
			}
			if withoutWindow {
				for _, v := range obs {
					if strings.Contains(v.Summary, "全族窗内发起事件") || strings.Contains(strings.Join(v.RichNotes, "\n"), "selected_window=5.") {
						t.Error("unqualified query published a window or a timed family marginal")
					}
				}
				if strings.Contains(b.String(), "全族窗内发起事件") || !strings.Contains(pub.Tables[0].Notes[0], "Continuous time window unavailable") {
					t.Error("line or missing range supplied a time denominator")
				}
			}
			for _, pair := range [][2]string{
				{b.String(), "其中获配="}, {r.Summary, "其中获配="},
				{strings.Join(r.RichNotes, "\n"), "paired_starts_in_window="},
				{strings.Join(pub.Tables[0].Notes, "\n"), "Started inside the window AND accepted as complete pairs: "},
			} {
				if strings.Contains(pair[0], pair[1]) != (tc.want != "") || (tc.want != "" && !strings.Contains(pair[0], pair[1]+tc.want)) {
					t.Errorf("inconsistent %q: %.340s", pair[1], pair[0])
				}
			}
			if row := pub.Tables[0].Rows[0]; row[4] != strconv.Itoa(g.AcceptedPairCount) || row[5] != strconv.Itoa(g.IssueCount) {
				t.Fatal("marginal invalidated independent counts")
			}
			for _, r := range obs[1:] {
				if r.Predicate == types.RuntimeIOInFlightGroupsPredicate {
					table, ok := types.DecodeRuntimeMeasurementPublication(r)
					want := tc.want
					if want == "" {
						want = "unavailable"
					}
					if !ok || table.Tables[0].Rows[0][10] != want {
						t.Fatalf("roster disagrees with group, want %s", want)
					}
					return
				}
			}
			t.Fatal("lost roster")
		})
	}
}
