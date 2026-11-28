package agent

// answer_document_trace_overlap_pairs_hmc378_test.go — HMC378 L8 (RE-B6(a),
// R-378-3 ④(a), amend §3.6): the first request prints every cross-direction
// relation a row carries, not the first three. A relation the row publishes
// never leaves the request.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC378RequestPrintsEveryOverlapEntryOfARow(t *testing.T) {
	inside := true
	entries := []types.TraceCausalProjectionCrossDirectionOverlap{
		{OverlapMS: 79.961, LineStart: 103025, LineEnd: 208327, Direction: "frequency_thermal", Basis: "self_running_intervals"},
		{OverlapMS: 9.622, LineStart: 103351, LineEnd: 188626, Direction: "io_dependency", Basis: "dio_segment_intervals"},
		{OverlapMS: 2.129, LineStart: 103367, LineEnd: 208286, Direction: "lock_priority", Basis: "runnable_intervals"},
		{OverlapMS: 0.208, LineStart: 103773, LineEnd: 185209, Direction: "io_dependency", Basis: "dio_segment_intervals"},
		{OverlapMS: 0.072, LineStart: 152924, LineEnd: 152938, Direction: "io_dependency", Basis: "single_segment_identity"},
	}
	work := types.TraceCausalProjectionNode{
		EvidenceID: "own-work", Subject: "app-100", SemanticClass: "class_verification",
		ImpactMS: 92.026, EffectiveImpactMS: 92.026, Rank: 1, FixDirection: "self_workload",
		LineStart: 106712, LineEnd: 153146, CrossDirectionOverlaps: entries,
		WithinRequestedWindow: &inside,
	}
	projection := types.TraceCausalProjection{
		OnChainCauses: []types.TraceCausalProjectionNode{work},
		RankedSeats:   []types.TraceCausalProjectionNode{work},
	}
	got := renderAnswerDocTraceDecisionHandoffSet(
		types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}},
		runtimeTraceGuidanceView{},
	)
	for index, entry := range entries {
		want := fmt.Sprintf("; physical_overlap_%d=`%.3fms@lines:%d..%d`; peer_fix_direction=`%s`; overlap_basis=`%s`; overlap_addition=`forbidden`",
			index+1, entry.OverlapMS, entry.LineStart, entry.LineEnd, entry.Direction, entry.Basis)
		if !strings.Contains(got, want) {
			t.Fatalf("the request must print entry %d of the row (%+v):\n%s", index+1, entry, got)
		}
	}
	if strings.Contains(got, "physical_overlap_6=") {
		t.Fatalf("no entry is invented beyond the row's own:\n%s", got)
	}
}

// hmc378RosterSeat is one on-chain ranked seat of one board and window.
func hmc378RosterSeat(rank int, token, direction string, value float64, start, end int) types.TraceCausalProjectionNode {
	inside := true
	return types.TraceCausalProjectionNode{
		EvidenceID: fmt.Sprintf("trace_query:publication-1#root_cause_rank:%d", rank), Rank: rank, Subject: "app-11105",
		Object: token, TypeToken: token, FixDirection: direction,
		ImpactMS: value, EffectiveImpactMS: value, EffectiveImpactPublished: true,
		ChainRelevance: "on_chain", WithinRequestedWindow: &inside, LineStart: start, LineEnd: end,
		RankBoardTarget: "app-11105", RankBoardParamsFingerprint: "board-a",
		RankQueryWindowStartTs: 140.911304, RankQueryWindowEndTs: 141.835458,
	}
}

func hmc378RosterRender(seats []types.TraceCausalProjectionNode) string {
	projection := types.TraceCausalProjection{
		ArtifactLabel: "capture.ftrace", WindowStartTs: 140.911304, WindowEndTs: 141.835458,
		WakeupPath: []string{"worker-1", "app-11105"}, RankedSeats: seats, OnChainCauses: seats,
	}
	return renderAnswerDocTraceDecisionHandoffSet(
		types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}},
		runtimeTraceGuidanceView{},
	)
}

// R-378-8 ③: a row pair whose entries have different support bases states
// ONE relation, valued by the pair total both faces read (9.902, not the first
// entry's 9.830). R-378-9 item 3: the row's own clauses state the partner
// once with the same total too; the parts (9.830, 0.072) stay in the typed
// projection, and the clause names no basis (no composite basis string).
func TestHMC378RosterStatesOneRelationWithThePairTotal(t *testing.T) {
	work := hmc378RosterSeat(1, "class_verification", "self_workload", 92.026, 106712, 153146)
	dio := hmc378RosterSeat(2, "d_state_or_io_wait", "io_dependency", 24.612, 103351, 207931)
	dio.MergedCount = 15
	work.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		{OverlapMS: 9.830, LineStart: 103351, LineEnd: 207931, Direction: "io_dependency", Basis: "dio_segment_intervals"},
		{OverlapMS: 0.072, LineStart: 103351, LineEnd: 207931, Direction: "io_dependency", Basis: "single_segment_identity"},
	}
	dio.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		{OverlapMS: 9.902, LineStart: 106712, LineEnd: 153146, Direction: "self_workload", Basis: "semantic_member_intervals"},
	}
	for _, seats := range [][]types.TraceCausalProjectionNode{{work, dio}, {dio, work}} {
		got := hmc378RosterRender(seats)
		if n := strings.Count(got, "relation_scope=`cross_direction`"); n != 1 {
			t.Fatalf("one relation per row pair, got %d:\n%s", n, got)
		}
		if !strings.Contains(got, "physical_relation=`overlap`; addition=`forbidden`; measured_physical_overlap=9.902ms") {
			t.Fatalf("the relation carries the pair total 9.902 ms:\n%s", got)
		}
		for _, part := range []string{"measured_physical_overlap=9.830ms", "measured_physical_overlap=0.072ms"} {
			if strings.Contains(got, part) {
				t.Fatalf("a part is stated as the pair %q:\n%s", part, got)
			}
		}
		for _, clause := range []string{
			"; physical_overlap_1=`9.902ms@lines:103351..207931`; peer_fix_direction=`io_dependency`; overlap_addition=`forbidden`",
			"; physical_overlap_1=`9.902ms@lines:106712..153146`; peer_fix_direction=`self_workload`; overlap_basis=`semantic_member_intervals`; overlap_addition=`forbidden`",
		} {
			if n := strings.Count(got, clause); n != 1 {
				t.Fatalf("each row states its partner once with the pair total (want 1, got %d) %q:\n%s", n, clause, got)
			}
		}
		for _, part := range []string{"=`9.830ms@lines:", "=`0.072ms@lines:", "physical_overlap_2="} {
			if strings.Contains(got, part) {
				t.Fatalf("a part is stated as a row clause %q:\n%s", part, got)
			}
		}
	}
}

// Twin partners on one envelope (two seats of one direction and envelope
// that the frequency row both states) never add into one pair: each twin
// keeps its own relation with its own entry, as before.
func TestHMC378RosterKeepsTwinPartnersApart(t *testing.T) {
	runnable := hmc378RosterSeat(1, "runnable_wait", "scheduling_supply", 192.583, 558620, 593673)
	latency := hmc378RosterSeat(2, "scheduler_latency", "scheduling_supply", 192.385, 558620, 593673)
	freq := hmc378RosterSeat(4, "low_frequency", "frequency_thermal", 11.765, 587475, 589148)
	back := []types.TraceCausalProjectionCrossDirectionOverlap{{OverlapMS: 11.765, LineStart: 587475, LineEnd: 589148, Direction: "frequency_thermal", Basis: "single_segment_identity"}}
	runnable.CrossDirectionOverlaps, latency.CrossDirectionOverlaps = back, back
	freq.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		{OverlapMS: 11.765, LineStart: 558620, LineEnd: 593673, Direction: "scheduling_supply", Basis: "runnable_intervals"},
		{OverlapMS: 11.765, LineStart: 558620, LineEnd: 593673, Direction: "scheduling_supply", Basis: "family_member_segment_intervals"},
	}
	got := hmc378RosterRender([]types.TraceCausalProjectionNode{runnable, latency, freq})
	if n := strings.Count(got, "measured_physical_overlap=11.765ms"); n != 2 {
		t.Fatalf("each twin keeps its own 11.765 ms relation (got %d):\n%s", n, got)
	}
	if strings.Contains(got, "measured_physical_overlap=23.530ms") {
		t.Fatalf("twins never add:\n%s", got)
	}
}

// The entries the presentation fold left unlisted are counted in the request.
func TestHMC378RequestCountsUnlistedOverlaps(t *testing.T) {
	work := hmc378RosterSeat(1, "class_verification", "self_workload", 92.026, 106712, 153146)
	work.CrossDirectionOverlapsOmitted = 2
	got := hmc378RosterRender([]types.TraceCausalProjectionNode{work})
	const teaching = "- `physical_overlap_omitted` is the number of further physical overlaps of that row that this request does not list; like the listed ones they share measured wall clock with the row and are not additive.\n"
	if !strings.Contains(got, "; physical_overlap_omitted=`2`") || strings.Count(got, teaching) != 1 {
		t.Fatalf("the request counts the row's unlisted overlaps and says once what the count is:\n%s", got)
	}
	work.CrossDirectionOverlapsOmitted = 0
	if got := hmc378RosterRender([]types.TraceCausalProjectionNode{work}); strings.Contains(got, "physical_overlap_omitted") {
		t.Fatalf("nothing omitted, nothing printed or taught:\n%s", got)
	}
	// A row with listed overlaps and none left out: the relation teaching is
	// printed, the count's sentence is not.
	work.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		{OverlapMS: 9.902, LineStart: 103351, LineEnd: 207931, Direction: "io_dependency", Basis: "dio_segment_intervals"},
	}
	got = hmc378RosterRender([]types.TraceCausalProjectionNode{work})
	if !strings.Contains(got, "`physical_overlap` rows share measured wall clock and are not additive") || strings.Contains(got, "physical_overlap_omitted") {
		t.Fatalf("listed overlaps only: the relation teaching without the count's sentence:\n%s", got)
	}
}

// R10 (L8 review, R-378-9 item 4): a count of one is printed on the row too.
func TestHMC378RequestCountsASingleUnlistedOverlap(t *testing.T) {
	work := hmc378RosterSeat(1, "class_verification", "self_workload", 92.026, 106712, 153146)
	work.CrossDirectionOverlapsOmitted = 1
	got := hmc378RosterRender([]types.TraceCausalProjectionNode{work})
	if !strings.Contains(got, "; physical_overlap_omitted=`1`") {
		t.Fatalf("a single unlisted overlap is counted on the row:\n%s", got)
	}
}
