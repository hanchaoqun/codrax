package tracequery

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Compare the public wire projection, including presence of measured zeros.
// Never reconstruct totals from the bounded device/operation previews.
func checkPhaseCoverage419(t *testing.T, s *IOActivityStats, want string) {
	t.Helper()
	raw, err := json.Marshal(s.Coverage)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	var expected any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	rows, present := fields["endpoint_counts"]
	if present != (expected != nil) || !reflect.DeepEqual(rows, expected) {
		t.Fatalf("endpoint phase breakdown: got %s, want endpoint_counts=%s", raw, want)
	}
}

func TestHMC419IOEndpointInventoryAndPairs(t *testing.T) {
	idx, err := BuildIndex(context.Background(), filepath.Join("..", "..", "eval", "fixtures", "hmosperf_io_inflight", "events.systrace"))
	if err != nil {
		t.Fatal(err)
	}
	s := Run(idx, Query{View: "window_stats", TimeStart: 1, TimeEnd: 1.01, Limit: 1}).WindowStats
	if s == nil || s.IOActivity == nil || s.IOInFlight == nil {
		t.Fatal("missing public IO faces")
	}
	// Two completions at the exact right endpoint belong to retrieval only.
	if s.BlockIssueCount != 10 || s.BlockCompleteCount != 9 || s.IOActivity.Coverage.SupportedEndpointCount != 17 {
		t.Fatalf("retrieval starts=%d done=%d; admitted=%d", s.BlockIssueCount, s.BlockCompleteCount, s.IOActivity.Coverage.SupportedEndpointCount)
	}
	var pairs, matchedStarts, matchedDone int
	for _, g := range s.IOInFlight.Groups {
		p := g.EndpointWindowCounts
		if p == nil {
			t.Fatal("missing accepted pair partition")
		}
		pairs += g.AcceptedPairCount
		matchedStarts += p.BothInside + p.IssueOnly
		matchedDone += p.BothInside + p.CompleteOnly
	}
	if pairs != 8 || matchedStarts != 7 || matchedDone != 5 {
		t.Fatalf("distinct paired population lost: accepted=%d starts=%d done=%d", pairs, matchedStarts, matchedDone)
	}
	checkPhaseCoverage419(t, s.IOActivity, `[
		{"layer":"block","endpoint_family":"block_bio","start_count":1,"done_count":0},
		{"layer":"block","endpoint_family":"block_rq","start_count":9,"done_count":7}
	]`)
}

func TestHMC419IOEndpointMarginalBeforePreview(t *testing.T) {
	var body strings.Builder
	const n = IOActivityGroupLimit + 3
	for i := 0; i < n; i++ {
		fmt.Fprintf(&body, "irq-2 (2) [001] .... 1.01: block_rq_complete: 8,%d R () 1 + 8 [0]\n", i)
	}
	body.WriteString("syncer-70 (70) [004] .... 1.02: f2fs_sync_file_exit: dev=8:0 ino=0x9 cp_reason=0 datasync=1 ret=0\n")
	body.WriteString("io-40 (40) [001] .... 1.03: block_rq_issue: 0,0 R 4096 () 1 + 8 [io]\n")
	idx := buildTraceIndex(t, "tail.systrace", body.String())
	s := ioActivityPublicRun(t, idx, Query{TimeStart: 1, TimeEnd: 1.1})
	if s.OmittedGroups != n+1-IOActivityGroupLimit || s.Coverage.SupportedEndpointCount != n+1 || s.Coverage.RejectedEndpointCount != 1 {
		t.Fatalf("invalid cap/admission: %+v", s.Coverage)
	}
	checkPhaseCoverage419(t, s, fmt.Sprintf(`[
		{"layer":"block","endpoint_family":"block_rq","start_count":0,"done_count":%d},
		{"layer":"f2fs","endpoint_family":"f2fs_sync_file","start_count":0,"done_count":1}
	]`, n))
}

func TestHMC419IOEndpointSelectionAndProvenance(t *testing.T) {
	idx := buildTraceIndex(t, "selection.systrace", ioInflightPublicRQ(ioInflightPublicPair{0, .01}))
	const one = `[{"layer":"block","endpoint_family":"block_rq","start_count":1,"done_count":0}]`
	const both = `[{"layer":"block","endpoint_family":"block_rq","start_count":1,"done_count":1}]`
	const tail = `[{"layer":"block","endpoint_family":"block_rq","start_count":0,"done_count":1}]`
	for _, tc := range []struct {
		q    Query
		want string
	}{
		{Query{TimeStartSet: true, TimeEnd: .01}, one},
		{Query{TimeEnd: .01}, one},
		{Query{}, both}, // implicit extent includes capture tail
		{Query{LineStart: 2, LineEnd: 2}, tail},
		{Query{TimeStart: .01, TimeEnd: .01}, tail},
		{Query{TimeStart: 1, TimeEnd: 2}, "null"},
	} {
		checkPhaseCoverage419(t, ioActivityPublicRun(t, idx, tc.q), tc.want)
	}
	// The caller cannot turn two endpoints without physical provenance into
	// a measured family just because retrieval found both rows.
	unresolved := *idx
	unresolved.Path, unresolved.TraceArtifacts = "", nil
	s := ioActivityPublicRun(t, &unresolved, Query{})
	if s.Coverage.UnresolvedSourceCount != 2 || s.Coverage.SupportedEndpointCount != 0 {
		t.Fatalf("unknown source entered the admitted population: %+v", s.Coverage)
	}
	checkPhaseCoverage419(t, s, "null")
}
