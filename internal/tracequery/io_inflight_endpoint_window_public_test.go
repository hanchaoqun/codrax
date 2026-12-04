package tracequery

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
)

// Exercise the public result, including the JSON distinction between a
// measured zero cell and an unknown partition (older/line-scoped results).
func TestIOInFlightEndpointWindowPublicPartition(t *testing.T) {
	pairs := []ioInflightPublicPair{
		{.980, .990},   // disjoint, not admitted
		{.990, 1},      // completion point at inclusive left edge
		{.991, 1.020},  // spans both sides; neither point is inside
		{1, 1.010},     // interval fits exactly, but completion is at exclusive right edge
		{1.002, 1.002}, // legitimate zero-duration pair
		{1.010, 1.011}, // existing selector admits touching right; not a spanning interval
	}
	for i := 0; i < IOInFlightMemberLimit+1; i++ {
		pairs = append(pairs, ioInflightPublicPair{1.003, 1.004})
	}
	body := ioInflightPublicRQ(pairs...) +
		"io-40 (40) [003] .... 1.006000: block_rq_issue: 8,0 R 4096 () 7777 + 8 [io]\n"
	idx := buildTraceIndex(t, "boundaries.systrace", body)
	stats := Run(idx, Query{View: "window_stats", PID: 777, TimeStart: 1, TimeEnd: 1.010, Limit: 1}).WindowStats
	if stats == nil || stats.IOInFlight == nil || stats.IOInFlight.QueryPID != 777 || len(stats.IOInFlight.Groups) != 1 {
		t.Fatal("public query did not preserve the measured all-issuer group and query target")
	}
	g := stats.IOInFlight.Groups[0]
	both := IOInFlightMemberLimit + 2
	if g.AcceptedPairCount != both+4 || g.IssueCount != both+2 || g.PairedStartsInWindow == nil || *g.PairedStartsInWindow != both+1 || g.OmittedMembers == 0 {
		t.Fatalf("fixture did not separate accepted, starts, unpaired and retained populations: %+v", g)
	}
	published, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Counts map[string]int `json:"endpoint_window_counts"`
	}
	if err := json.Unmarshal(published, &wire); err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"both_inside": both, "issue_only": 1, "complete_only": 1, "neither_inside": 2}
	if !reflect.DeepEqual(wire.Counts, want) {
		t.Fatalf("complete accepted-pair endpoint partition: got %v, want %v (preview %d/%d)", wire.Counts, want, len(g.Members), g.AcceptedPairCount)
	}
}

func TestIOInFlightOperationRollupsPrecedeCapsAndRequireKnownDomains(t *testing.T) {
	// No displayable member witness; one domain also exceeds the maximum
	// number of operation rows. Its true peak and endpoint counts must
	// still include every accepted request exactly once.
	var pairs []ioInFlightInterval
	put := func(source, family, device, operation string, start, end float64) {
		key := ioInFlightGroupKey{source, "storage", family, device, operation}
		pairs = append(pairs, ioInFlightInterval{key: key, start: start, end: end})
	}
	ops := ioInFlightGroupLimit + 2
	for i := 0; i < ops; i++ {
		put("a", "transfer", "d", fmt.Sprint(i), 1, 1.75)
	}
	put("a", "transfer", "d", "0", .75, 1.25)
	put("a", "transfer", "d", "1", 1.75, 2)
	put("a", "transfer", "d", "2", .5, 2.5)
	// Each is a separate singleton, not a cross-operation domain.
	put("b", "transfer", "d", "R", 1, 1.5)
	put("a", "another", "d", "R", 1, 1.5)
	put("a", "transfer", "other", "R", 1, 1.5)
	for _, op := range []string{"R", "W"} {
		put("", "transfer", "d", op, 1, 1.5)
		put("a", "transfer", "", op, 1, 1.5)
		put("a", "transfer", "unknown", op, 1, 1.5)
		put("a", "transfer", "partial-op-identity", op, 1, 1.5)
	}
	put("a", "transfer", "partial-op-identity", "", 1, 1.5)
	s := buildIOInFlightStats(Query{TimeStart: 1, TimeEnd: 2}, blockPairingResult{}, storagePairingResult{intervals: pairs})
	if s.OmittedGroups == 0 || len(s.OperationRollups) != 1 {
		t.Fatalf("preview cap or unrelated domain affected rollup: %+v", s.OperationRollups)
	}
	r := s.OperationRollups[0]
	if r.OperationCount != ops || r.AcceptedPairCount != ops+3 || r.EndpointWindowCounts == nil ||
		*r.EndpointWindowCounts != (IOInFlightEndpointWindowCounts{BothInside: ops, IssueOnly: 1, CompleteOnly: 1, NeitherInside: 1}) {
		t.Fatalf("incomplete operation or endpoint count: %+v", r)
	}
	if r.Values == nil || r.Values.PeakRequests != ops+2 || r.Values.BusyMs != 1000 || r.Values.RequestMs != float64(ops*750+1500) {
		t.Fatalf("wrong union, area or peak of merged deltas: %+v", r.Values)
	}
	for _, q := range []Query{{TimeStart: 1, TimeEnd: 2, LineStart: 1}, {TimeStart: 1, TimeEnd: 1}, {TimeStart: 1, TimeEnd: math.Inf(1)}} {
		s := buildIOInFlightStats(q, blockPairingResult{}, storagePairingResult{intervals: pairs})
		if len(s.OperationRollups) != 0 || len(s.Groups) == 0 || s.Groups[0].EndpointWindowCounts != nil {
			t.Fatal("unproven denominator became an endpoint partition or a cross-operation measure")
		}
	}
}
