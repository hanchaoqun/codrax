package agent

// answer_document_trace_overlap_row_clause_hmc378_test.go — HMC378 L8 fix-up
// (R-378-9 item 3): a row's own relation clauses state each cross-direction
// partner once, valued by the pair total of the one helper the reader's
// mutual sentences and the relation roster read. The partner is the one row
// identity of the projection at the entry's exact line envelope with the
// row's subject and the entry's fix direction; otherwise every entry keeps its
// own reading, as before.

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func hmc378ClauseEntry(ms float64, start, end int, direction, basis string) types.TraceCausalProjectionCrossDirectionOverlap {
	return types.TraceCausalProjectionCrossDirectionOverlap{OverlapMS: ms, LineStart: start, LineEnd: end, Direction: direction, Basis: basis}
}

// hmc378ClauseRender renders the decision handoff of one projection whose
// RankedSeats are seats and whose other lanes are given.
func hmc378ClauseRender(seats []types.TraceCausalProjectionNode, lanes func(*types.TraceCausalProjection)) string {
	projection := types.TraceCausalProjection{
		ArtifactLabel: "capture.ftrace", WindowStartTs: 140.911304, WindowEndTs: 141.835458,
		WakeupPath: []string{"worker-1", "app-11105"}, RankedSeats: seats,
	}
	if lanes != nil {
		lanes(&projection)
	}
	return renderAnswerDocTraceDecisionHandoffSet(
		types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}},
		runtimeTraceGuidanceView{},
	)
}

// hmc378ClauseWorkLine is the own-work seat's axis-B line.
func hmc378ClauseWorkLine(t *testing.T, got string) string {
	t.Helper()
	var found []string
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, "rank=#1; ") && strings.Contains(line, "kind=`class_verification`") {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("premise: one own-work seat line, got %d:\n%s", len(found), got)
	}
	return found[0]
}

const (
	hmc378ClauseWorkStart, hmc378ClauseWorkEnd = 106712, 153146
	hmc378ClauseDStart, hmc378ClauseDEnd       = 103351, 207931
)

func hmc378ClauseWork(entries ...types.TraceCausalProjectionCrossDirectionOverlap) types.TraceCausalProjectionNode {
	work := hmc378RosterSeat(1, "class_verification", "self_workload", 92.026, hmc378ClauseWorkStart, hmc378ClauseWorkEnd)
	work.CrossDirectionOverlaps = entries
	return work
}

func hmc378ClauseD(rank int, back float64) types.TraceCausalProjectionNode {
	d := hmc378RosterSeat(rank, "d_state_or_io_wait", "io_dependency", 24.612, hmc378ClauseDStart, hmc378ClauseDEnd)
	d.MergedCount = 15
	if back > 0 {
		d.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
			hmc378ClauseEntry(back, hmc378ClauseWorkStart, hmc378ClauseWorkEnd, "self_workload", "semantic_member_intervals"),
		}
	}
	return d
}

// The Douyin shape: the parts toward the ×15 D row (9.830 of D segments, 0.072
// of one single-segment member) are one clause of 9.902 with no basis, at the
// place of the first part; the other partners keep their clause, their basis
// and their order, numbered without a gap.
func TestHMC378RowClauseStatesEachPartnerOnceInClauseOrder(t *testing.T) {
	work := hmc378ClauseWork(
		hmc378ClauseEntry(9.830, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "dio_segment_intervals"),
		hmc378ClauseEntry(79.961, 103025, 208327, "frequency_thermal", "self_running_intervals"),
		hmc378ClauseEntry(0.072, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "single_segment_identity"),
		hmc378ClauseEntry(2.129, 103367, 208286, "lock_priority", "runnable_intervals"),
	)
	freq := hmc378RosterSeat(6, "low_frequency", "frequency_thermal", 6.724, 103025, 208327)
	freq.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		hmc378ClauseEntry(79.961, hmc378ClauseWorkStart, hmc378ClauseWorkEnd, "self_workload", "semantic_member_intervals"),
	}
	lock := hmc378RosterSeat(7, "priority_inversion_runnable_wait", "lock_priority", 5.145, 103367, 208286)
	lock.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		hmc378ClauseEntry(2.129, hmc378ClauseWorkStart, hmc378ClauseWorkEnd, "self_workload", "semantic_member_intervals"),
	}
	line := hmc378ClauseWorkLine(t, hmc378ClauseRender([]types.TraceCausalProjectionNode{work, hmc378ClauseD(2, 9.902), freq, lock}, nil))
	want := "; physical_overlap_1=`9.902ms@lines:103351..207931`; peer_fix_direction=`io_dependency`; overlap_addition=`forbidden`" +
		"; physical_overlap_2=`79.961ms@lines:103025..208327`; peer_fix_direction=`frequency_thermal`; overlap_basis=`self_running_intervals`; overlap_addition=`forbidden`" +
		"; physical_overlap_3=`2.129ms@lines:103367..208286`; peer_fix_direction=`lock_priority`; overlap_basis=`runnable_intervals`; overlap_addition=`forbidden`"
	if !strings.Contains(line, want) {
		t.Fatalf("each partner once, in clause order, numbered without a gap:\nwant %s\ngot  %s", want, line)
	}
	if strings.Contains(line, "physical_overlap_4=") || strings.Count(line, "9.902ms@lines:") != 1 {
		t.Fatalf("the pair is one clause:\n%s", line)
	}
}

// The Honeybird-reboot shape: two parts of one basis toward the D row are one
// clause of 3.437 that keeps that basis; the row's clauses toward other
// partners (another direction, or the same direction at another envelope)
// with other bases are not mixed in.
func TestHMC378RowClauseKeepsTheBasisOfSameBasisParts(t *testing.T) {
	work := hmc378ClauseWork(
		hmc378ClauseEntry(3.372, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "dio_segment_intervals"),
		hmc378ClauseEntry(33.090, 103025, 208327, "frequency_thermal", "self_running_intervals"),
		hmc378ClauseEntry(0.065, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "dio_segment_intervals"),
		hmc378ClauseEntry(0.500, 152924, 152938, "io_dependency", "single_segment_identity"),
	)
	freq := hmc378RosterSeat(6, "low_frequency", "frequency_thermal", 6.724, 103025, 208327)
	freq.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		hmc378ClauseEntry(33.090, hmc378ClauseWorkStart, hmc378ClauseWorkEnd, "self_workload", "semantic_member_intervals"),
	}
	line := hmc378ClauseWorkLine(t, hmc378ClauseRender([]types.TraceCausalProjectionNode{work, hmc378ClauseD(2, 3.437), freq}, nil))
	want := "; physical_overlap_1=`3.437ms@lines:103351..207931`; peer_fix_direction=`io_dependency`; overlap_basis=`dio_segment_intervals`; overlap_addition=`forbidden`" +
		"; physical_overlap_2=`33.090ms@lines:103025..208327`; peer_fix_direction=`frequency_thermal`; overlap_basis=`self_running_intervals`; overlap_addition=`forbidden`" +
		"; physical_overlap_3=`0.500ms@lines:152924..152938`; peer_fix_direction=`io_dependency`; overlap_basis=`single_segment_identity`; overlap_addition=`forbidden`"
	if !strings.Contains(line, want) || strings.Contains(line, "physical_overlap_4=") {
		t.Fatalf("one clause with the parts' one basis:\nwant %s\ngot  %s", want, line)
	}
}

// The partner is read by exact typed identity: a row of another thread, or a
// row of another fix direction, at the same line envelope is not the D row;
// the row's own entry toward that other-direction row keeps its own basis.
func TestHMC378RowClauseReadsOnlyTheNamedPartner(t *testing.T) {
	work := hmc378ClauseWork(
		hmc378ClauseEntry(3.372, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "dio_segment_intervals"),
		hmc378ClauseEntry(0.065, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "dio_segment_intervals"),
		hmc378ClauseEntry(5.000, hmc378ClauseDStart, hmc378ClauseDEnd, "frequency_thermal", "self_running_intervals"),
	)
	stranger := hmc378ClauseD(3, 3.437)
	stranger.EvidenceID, stranger.Subject = "trace_query:publication-1#root_cause_rank:3", "worker-300"
	sameEnvelope := hmc378RosterSeat(4, "low_frequency", "frequency_thermal", 6.724, hmc378ClauseDStart, hmc378ClauseDEnd)
	sameEnvelope.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		hmc378ClauseEntry(5.000, hmc378ClauseWorkStart, hmc378ClauseWorkEnd, "self_workload", "semantic_member_intervals"),
	}
	line := hmc378ClauseWorkLine(t, hmc378ClauseRender([]types.TraceCausalProjectionNode{work, hmc378ClauseD(2, 3.437), stranger, sameEnvelope}, nil))
	want := "; physical_overlap_1=`3.437ms@lines:103351..207931`; peer_fix_direction=`io_dependency`; overlap_basis=`dio_segment_intervals`; overlap_addition=`forbidden`" +
		"; physical_overlap_2=`5.000ms@lines:103351..207931`; peer_fix_direction=`frequency_thermal`; overlap_basis=`self_running_intervals`; overlap_addition=`forbidden`"
	if !strings.Contains(line, want) || strings.Contains(line, "physical_overlap_3=") {
		t.Fatalf("the D row's pair once; the other direction's own clause:\nwant %s\ngot  %s", want, line)
	}
}

// Without one partner row that states the same total back, every entry keeps
// its own reading (today's): twins on one envelope, a partner without the
// entry back, a copy of the partner that does not state it back, no partner
// row at all.
func TestHMC378RowClauseKeepsEachEntryWhenThePartnerIsNotOneRow(t *testing.T) {
	parts := func() types.TraceCausalProjectionNode {
		return hmc378ClauseWork(
			hmc378ClauseEntry(9.830, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "dio_segment_intervals"),
			hmc378ClauseEntry(0.072, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "single_segment_identity"),
		)
	}
	twin := hmc378ClauseD(3, 9.902)
	twin.EvidenceID = "trace_query:publication-1#root_cause_rank:3"
	for _, tc := range []struct {
		name  string
		seats []types.TraceCausalProjectionNode
		lanes func(*types.TraceCausalProjection)
	}{
		{"twins on one envelope", []types.TraceCausalProjectionNode{parts(), hmc378ClauseD(2, 9.902), twin}, nil},
		{"partner without the entry back", []types.TraceCausalProjectionNode{parts(), hmc378ClauseD(2, 0)}, nil},
		{"a copy of the partner without the entry back", []types.TraceCausalProjectionNode{parts(), hmc378ClauseD(2, 9.902)},
			func(p *types.TraceCausalProjection) {
				p.OnChainCauses = []types.TraceCausalProjectionNode{hmc378ClauseD(2, 0)}
			}},
		{"no partner row", []types.TraceCausalProjectionNode{parts()}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := hmc378ClauseWorkLine(t, hmc378ClauseRender(tc.seats, tc.lanes))
			want := "; physical_overlap_1=`9.830ms@lines:103351..207931`; peer_fix_direction=`io_dependency`; overlap_basis=`dio_segment_intervals`; overlap_addition=`forbidden`" +
				"; physical_overlap_2=`0.072ms@lines:103351..207931`; peer_fix_direction=`io_dependency`; overlap_basis=`single_segment_identity`; overlap_addition=`forbidden`"
			if !strings.Contains(line, want) || strings.Contains(line, "9.902ms@lines:") {
				t.Fatalf("each entry keeps its own reading:\nwant %s\ngot  %s", want, line)
			}
		})
	}
}

// The partner is found in every delivered lane of the projection.
func TestHMC378RowClauseResolvesAPartnerInEveryDeliveredLane(t *testing.T) {
	for _, lane := range []string{"primary", "ranked", "on_chain", "adjacent", "background", "semantic"} {
		t.Run(lane, func(t *testing.T) {
			work := hmc378ClauseWork(
				hmc378ClauseEntry(9.830, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "dio_segment_intervals"),
				hmc378ClauseEntry(0.072, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "single_segment_identity"),
			)
			d := hmc378ClauseD(2, 9.902)
			seats := []types.TraceCausalProjectionNode{work}
			lanes := func(p *types.TraceCausalProjection) {
				only := []types.TraceCausalProjectionNode{d}
				switch lane {
				case "primary":
					p.PrimaryRootCauses = only
				case "ranked":
					p.RankedSeats = append(p.RankedSeats, d)
				case "on_chain":
					p.OnChainCauses = only
				case "adjacent":
					p.AdjacentCauses = only
				case "background":
					p.BackgroundCauses = only
				case "semantic":
					p.SemanticSpans = only
				}
			}
			line := hmc378ClauseWorkLine(t, hmc378ClauseRender(seats, lanes))
			if !strings.Contains(line, "; physical_overlap_1=`9.902ms@lines:103351..207931`; peer_fix_direction=`io_dependency`; overlap_addition=`forbidden`") ||
				strings.Contains(line, "physical_overlap_2=") {
				t.Fatalf("the partner in lane %s gives the pair total:\n%s", lane, line)
			}
		})
	}
}

// The partner of a row clause is read in the row's own projection. A request
// with two trace inputs states each input's pair total from that input's rows
// only: when the first input has no row at the envelope, and when it has its
// own pair at the same lines, subject and direction.
func TestHMC378RowClausePartnerIsReadInTheRowsOwnProjection(t *testing.T) {
	douyin := func(publication string, near, far, back float64) []types.TraceCausalProjectionNode {
		work := hmc378ClauseWork(
			hmc378ClauseEntry(near, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "dio_segment_intervals"),
			hmc378ClauseEntry(far, hmc378ClauseDStart, hmc378ClauseDEnd, "io_dependency", "single_segment_identity"),
		)
		d := hmc378ClauseD(2, back)
		work.EvidenceID = "trace_query:" + publication + "#root_cause_rank:1"
		d.EvidenceID = "trace_query:" + publication + "#root_cause_rank:2"
		return []types.TraceCausalProjectionNode{work, d}
	}
	projection := func(label string, seats []types.TraceCausalProjectionNode) types.TraceCausalProjection {
		return types.TraceCausalProjection{
			ArtifactLabel: label, WindowStartTs: 140.911304, WindowEndTs: 141.835458,
			WakeupPath: []string{"worker-1", "app-11105"}, RankedSeats: seats,
		}
	}
	for _, tc := range []struct {
		name  string
		first []types.TraceCausalProjectionNode
	}{
		// another capture whose rows sit elsewhere
		{"first input without a row at the envelope", []types.TraceCausalProjectionNode{
			hmc378RosterSeat(1, "class_verification", "self_workload", 30.0, 5000, 6000)}},
		// another capture with rows at the same lines, subject and direction
		{"first input with its own pair at the same lines", douyin("publication-2", 5.000, 0.100, 5.100)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{
				projection("first.ftrace", tc.first),
				projection("second.ftrace", douyin("publication-1", 9.830, 0.072, 9.902)),
			}}
			got := renderAnswerDocTraceDecisionHandoffSet(set, runtimeTraceGuidanceView{})
			_, second, ok := strings.Cut(got, "### Decision input: `second.ftrace`")
			if !ok {
				t.Fatalf("premise: the second input is rendered:\n%s", got)
			}
			line := hmc378ClauseWorkLine(t, second)
			if !strings.Contains(line, "; physical_overlap_1=`9.902ms@lines:103351..207931`; peer_fix_direction=`io_dependency`; overlap_addition=`forbidden`") ||
				strings.Contains(line, "physical_overlap_2=") {
				t.Fatalf("the second input's row states its own pair total once:\n%s", line)
			}
			if strings.Contains(tc.name, "own pair") {
				first, _, _ := strings.Cut(got, "### Decision input: `second.ftrace`")
				_, first, _ = strings.Cut(first, "### Decision input: `first.ftrace`")
				line := hmc378ClauseWorkLine(t, first)
				if !strings.Contains(line, "; physical_overlap_1=`5.100ms@lines:103351..207931`; peer_fix_direction=`io_dependency`; overlap_addition=`forbidden`") ||
					strings.Contains(line, "physical_overlap_2=") {
					t.Fatalf("the first input's row states its own pair total once:\n%s", line)
				}
			}
		})
	}
}
