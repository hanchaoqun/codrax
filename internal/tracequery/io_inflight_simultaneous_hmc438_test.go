package tracequery

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Pin the wire distinction between absent, measured zero, and a first
// timestamp of zero. Neither clipped segments nor the preview are inputs.
func checkSimultaneous438(t *testing.T, row any, want string) {
	t.Helper()
	b, err := json.Marshal(row)
	var wire struct {
		Points json.RawMessage `json:"simultaneous_endpoints"`
	}
	if err != nil || json.Unmarshal(b, &wire) != nil || string(wire.Points) != want {
		t.Errorf("simultaneous_endpoints = %q, want %q (%v)", wire.Points, want, err)
	}
}

func TestHMC438IOInFlightSameGroup(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	s := ioInflightPublicDecode(t, ioInflightPublicStats(t, string(body), 1, 1.010))
	if len(s.Groups) != 4 || len(s.OperationRollups) != 1 {
		t.Fatal("expected all four operations and the device RQ subtotal")
	}
	const one = `{"count":1,"first":{"ts":1.006,"issues":1,"completions":1}}`
	found := false
	for _, g := range s.Groups {
		if g.EndpointFamily != blockEndpointFamilyRQ || g.Dev != "8,0" || g.Operation != "R" {
			checkSimultaneous438(t, g, `{"count":0}`)
			continue
		}
		found = true
		ioInflightPublicValues(t, g, 4, 6, 2, 1.4, 10, 14)
		if len(g.Segments) != 4 || g.Segments[2] != (IOInFlightSegment{StartTs: 1.004, EndTs: 1.008, Requests: 1}) {
			t.Fatalf("same-depth exchange split the depth timeline: %+v", g.Segments)
		}
		checkSimultaneous438(t, g, one)
	}
	if !found {
		t.Fatal("missing RQ read group")
	}
	// A matching clock on another device or on ambiguous and unclosed
	// starts does not form an admitted pair exchange at 1.003 or 1.009.
	checkSimultaneous438(t, s.OperationRollups[0], one)
}

func TestHMC438IOInFlightEndpointBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pairs []ioInflightPublicPair
		want  string
	}{
		{"real_left_and_exclusive_right", []ioInflightPublicPair{{.9, 1}, {1, 1.01}, {1.01, 1.02}},
			`{"count":1,"first":{"ts":1,"issues":1,"completions":1}}`},
		{"clipped_start_not_issue", []ioInflightPublicPair{{.9, 1}, {.98, 1.02}}, `{"count":0}`},
		{"point_pairs_only", []ioInflightPublicPair{{1.001, 1.001}, {1.001, 1.001}}, `{"count":0}`},
		{"one_ns_apart", []ioInflightPublicPair{{1, 1.002000001}, {1.002000002, 1.004}}, `{"count":0}`},
		// The first change increases depth. A zero-net-only detector misses
		// it. The point pair at that exact instant counts on neither side.
		{"multiple_and_unequal", []ioInflightPublicPair{
			{1.002000001, 1.005}, {1, 1.002000001}, {1.001, 1.002000001}, {1.002000001, 1.006},
			{1.002000001, 1.007}, {1.002000001, 1.002000001}, {1.005, 1.008},
		}, `{"count":2,"first":{"ts":1.002000001,"issues":3,"completions":2}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := ioInflightPublicRQ(tc.pairs...)
			s := ioInflightPublicDecode(t, ioInflightPublicStats(t, body, 1, 1.01))
			if len(s.Groups) != 1 || s.Groups[0].AcceptedPairCount != len(tc.pairs) {
				t.Fatalf("expected distinct accepted pairs: %+v", s.Groups)
			}
			checkSimultaneous438(t, s.Groups[0], tc.want)
		})
	}
}

func TestHMC438IOInFlightExchangeBeforePreviewLimits(t *testing.T) {
	var pairs []ioInflightPublicPair
	for i := 0; i < IOInFlightMemberLimit+1; i++ {
		start := 1 + float64(i)*.01
		pairs = append(pairs, ioInflightPublicPair{start, start + .001})
	}
	pairs = append(pairs, ioInflightPublicPair{2, 2.25}, ioInflightPublicPair{2.25, 2.5})
	s := ioInflightPublicDecode(t, ioInflightPublicStats(t, ioInflightPublicRQ(pairs...), 1, 3))
	g := s.Groups[0]
	if g.OmittedMembers < 2 || g.OmittedSegments == 0 || g.Values == nil || g.Values.PeakRequests != 1 ||
		g.DepthDuration == nil || g.DepthDuration.PeakSpans != len(pairs)-1 {
		t.Fatalf("expected bounded preview and joined equal-depth peak: %+v", g)
	}
	checkSimultaneous438(t, g, `{"count":1,"first":{"ts":2.25,"issues":1,"completions":1}}`)
}

func TestHMC438IOInFlightRollupReplaysEndpointBuckets(t *testing.T) {
	body := ioInflightPublicRQ(ioInflightPublicPair{1.001, 1.002}) +
		strings.ReplaceAll(ioInflightPublicRQ(ioInflightPublicPair{1.002, 1.003}), "8,0 R ", "8,0 W ")
	s := ioInflightPublicDecode(t, ioInflightPublicStats(t, body, 1, 1.01))
	if len(s.Groups) != 2 || len(s.OperationRollups) != 1 {
		t.Fatal("missing operation domain")
	}
	for _, g := range s.Groups {
		checkSimultaneous438(t, g, `{"count":0}`)
	}
	checkSimultaneous438(t, s.OperationRollups[0], `{"count":1,"first":{"ts":1.002,"issues":1,"completions":1}}`)

	// No member witnesses, more operations than returned rows, a shared
	// exchange at trace zero, and an unrelated physical source.
	var storage storagePairingResult
	add := func(source, op string, start, end float64) {
		key := ioInFlightGroupKey{source, "scsi", "transfer", "8,0", op}
		storage.intervals = append(storage.intervals, ioInFlightInterval{key: key, start: start, end: end})
	}
	n := ioInFlightGroupLimit + 2
	for i := 0; i < n; i++ {
		op := fmt.Sprint(i)
		add("one", op, -1, 0)
		add("one", op, 0, .5)
	}
	add("other", "other", 0, .5)
	q := Query{TimeStartSet: true, TimeEnd: 1}
	s = buildIOInFlightStats(q, blockPairingResult{}, storage)
	if s.OmittedGroups == 0 || len(s.OperationRollups) != 1 || s.OperationRollups[0].OperationCount != n {
		t.Fatal("missing full operation subtotal")
	}
	checkSimultaneous438(t, s.OperationRollups[0], fmt.Sprintf(`{"count":1,"first":{"ts":0,"issues":%d,"completions":%d}}`, n, n))
}

func TestHMC438IOInFlightUnmeasuredIsNotZero(t *testing.T) {
	body := ioInflightPublicRQ(ioInflightPublicPair{1, 1.002}, ioInflightPublicPair{1.002, 1.005})
	idx := buildTraceIndex(t, "lines.systrace", body)
	q := Query{View: "window_stats", LineStart: 1, LineEnd: 4, TimeStart: 1, TimeEnd: 1.01}
	s := ioInflightPublicDecode(t, *Run(idx, q).WindowStats)
	if len(s.Groups) != 1 || s.Groups[0].AcceptedPairCount != 2 || s.Window != nil {
		t.Fatal("line selection must retain pairs without a time denominator")
	}
	checkSimultaneous438(t, s.Groups[0], "")
	unpaired := "io-40 (40) [003] .... 1.004000: block_rq_issue: 8,0 R 4096 () 1000 + 8 [io]\n"
	s = ioInflightPublicDecode(t, ioInflightPublicStats(t, unpaired, 1, 1.01))
	if len(s.Groups) != 1 || s.Groups[0].AcceptedPairCount != 0 {
		t.Fatal("expected only unpaired issue")
	}
	checkSimultaneous438(t, s.Groups[0], "")
	var old IOInFlightGroup
	if err := json.Unmarshal([]byte(`{"accepted_pair_count":1,"issue_count":1}`), &old); err != nil {
		t.Fatal(err)
	}
	checkSimultaneous438(t, old, "")
}
