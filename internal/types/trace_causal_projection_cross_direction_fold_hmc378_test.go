package types

// trace_causal_projection_cross_direction_fold_hmc378_test.go — HMC378 L8
// (RE-B6(a), R-378-3 ④(b), R-378-5 §C Q6, R-378-8): the one presentation
// fold of the cross-direction pair entries of Σ-merged rows, the pair total
// both faces read, and the roster carriage through the same-fact absorb and
// the semantic display copy.

import (
	"math"
	"reflect"
	"testing"
)

const hmc378FoldSubject = "app-100"

func hmc378FoldWork(entries ...TraceCausalProjectionCrossDirectionOverlap) TraceCausalProjectionNode {
	return TraceCausalProjectionNode{
		EvidenceID: "trace_query:publication-1#root_cause_rank:1", Subject: hmc378FoldSubject,
		Object: "class_verification", SemanticClass: "class_verification", TypeToken: "class_verification",
		ImpactMS: 240, EffectiveImpactMS: 240, Rank: 1, ChainRelevance: "on_chain",
		LineStart: 2, LineEnd: 157, StartTs: 10.010, EndTs: 10.290, FixDirection: "self_workload",
		CrossDirectionOverlaps: entries,
	}
}

func hmc378FoldD(rank int, ms float64, start, end int, ts float64, entries ...TraceCausalProjectionCrossDirectionOverlap) TraceCausalProjectionNode {
	return TraceCausalProjectionNode{
		EvidenceID: "trace_query:publication-1#root_cause_rank:" + string(rune('0'+rank)), Subject: hmc378FoldSubject,
		Object: "d_state_or_io_wait", TypeToken: "d_state_or_io_wait", StateKind: "d_state_or_io_wait",
		ImpactMS: ms, EffectiveImpactMS: ms, Rank: rank, ChainRelevance: "on_chain",
		LineStart: start, LineEnd: end, StartTs: ts, EndTs: ts + ms/1000, FixDirection: "io_dependency",
		CrossDirectionOverlaps: entries,
	}
}

func hmc378Entry(ms float64, start, end int, direction, basis string) TraceCausalProjectionCrossDirectionOverlap {
	return TraceCausalProjectionCrossDirectionOverlap{OverlapMS: ms, LineStart: start, LineEnd: end, Direction: direction, Basis: basis}
}

// hmc378FoldProjection: the own-work row pairs with four D seats of its
// thread (three with D-segment support, one single segment); the four seats
// merge into one ×4 row of the on-chain lane.
func hmc378FoldProjection() TraceCausalProjection {
	toWork := func(ms float64) TraceCausalProjectionCrossDirectionOverlap {
		return hmc378Entry(ms, 2, 157, "self_workload", "semantic_member_intervals")
	}
	work := hmc378FoldWork(
		hmc378Entry(16, 3, 159, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(3, 45, 167, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(1, 49, 171, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(0.6, 153, 155, "io_dependency", "single_segment_identity"),
		hmc378Entry(0.46, 4, 180, "scheduling_supply", "runnable_intervals"),
	)
	runnable := TraceCausalProjectionNode{
		EvidenceID: "trace_query:publication-1#root_cause_rank:9", Subject: hmc378FoldSubject,
		Object: "runnable_wait", TypeToken: "runnable_wait", StateKind: "runnable",
		ImpactMS: 0.54, EffectiveImpactMS: 0.54, Rank: 9, ChainRelevance: "on_chain",
		LineStart: 4, LineEnd: 180, FixDirection: "scheduling_supply",
		CrossDirectionOverlaps: []TraceCausalProjectionCrossDirectionOverlap{toWork(0.46)},
	}
	return TraceCausalProjection{OnChainCauses: []TraceCausalProjectionNode{
		work,
		hmc378FoldD(2, 19, 3, 159, 10.011, toWork(16)),
		hmc378FoldD(3, 5, 45, 167, 10.060, toWork(3)),
		hmc378FoldD(4, 2, 49, 171, 10.070, toWork(1)),
		hmc378FoldD(5, 0.6, 153, 155, 10.270, toWork(0.6)),
		runnable,
	}}
}

func hmc378FoldRows(out TraceCausalProjection) (work, merged *TraceCausalProjectionNode) {
	for i := range out.OnChainCauses {
		node := &out.OnChainCauses[i]
		switch {
		case node.FixDirection == "self_workload":
			work = node
		case node.MergedCount > 1:
			merged = node
		}
	}
	return work, merged
}

// The merged row gets its members' reciprocal pairs, folded per basis; the
// own-work row's entries toward the members point at the merged row, one per
// basis (Q6); both rows state the same pair total; no value moves; the
// compile-local record is gone after the pass.
func TestHMC378FoldGivesTheMergedRowItsMembersPairs(t *testing.T) {
	out := hmc378FoldProjection()
	traceCausalProjectionAggregateForPresentation(&out)
	work, merged := hmc378FoldRows(out)
	if work == nil || merged == nil || merged.MergedCount != 4 {
		t.Fatalf("fixture premise: one ×4 D row beside the own-work row: %+v", out.OnChainCauses)
	}
	if merged.ImpactMS != 26.6 && math.Abs(merged.ImpactMS-26.6) > 1e-9 || work.ImpactMS != 240 {
		t.Fatalf("no value moves: merged %.3f work %.3f", merged.ImpactMS, work.ImpactMS)
	}
	wantWork := []TraceCausalProjectionCrossDirectionOverlap{
		hmc378Entry(20, merged.LineStart, merged.LineEnd, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(0.6, merged.LineStart, merged.LineEnd, "io_dependency", "single_segment_identity"),
		hmc378Entry(0.46, 4, 180, "scheduling_supply", "runnable_intervals"),
	}
	if !reflect.DeepEqual(work.CrossDirectionOverlaps, wantWork) {
		t.Fatalf("own-work entries: got %+v want %+v", work.CrossDirectionOverlaps, wantWork)
	}
	wantMerged := []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(20.6, 2, 157, "self_workload", "semantic_member_intervals")}
	if !reflect.DeepEqual(merged.CrossDirectionOverlaps, wantMerged) {
		t.Fatalf("merged-row entries: got %+v want %+v", merged.CrossDirectionOverlaps, wantMerged)
	}
	total, ok := TraceCausalProjectionCrossDirectionPairOverlap(*work, *merged)
	back, backOK := TraceCausalProjectionCrossDirectionPairOverlap(*merged, *work)
	if !ok || !backOK || total != 20.6 || back != 20.6 {
		t.Fatalf("one pair total on both sides: %.3f %v / %.3f %v", total, ok, back, backOK)
	}
	if work.CrossDirectionOverlapsOmitted != 0 || merged.CrossDirectionOverlapsOmitted != 0 {
		t.Fatalf("nothing is cut: %d / %d", work.CrossDirectionOverlapsOmitted, merged.CrossDirectionOverlapsOmitted)
	}
	for _, node := range out.OnChainCauses {
		if node.crossDirectionFoldMembers != nil {
			t.Fatalf("the compile-local record survives the pass on %s", node.EvidenceID)
		}
	}
}

// Both sides merged: the own-work row is a ×N row too (three class
// verifications), and every member pair is folded from both sides.
func TestHMC378FoldPairsTwoMergedRows(t *testing.T) {
	out := hmc378FoldProjection()
	base := out.OnChainCauses[0]
	base.CrossDirectionOverlaps = nil
	var works []TraceCausalProjectionNode
	// Three own-work members: A pairs with the first two D seats, B with the
	// third, C with the single segment.
	for i, spec := range []struct {
		start, end int
		entries    []TraceCausalProjectionCrossDirectionOverlap
	}{
		{2, 40, []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(10, 3, 159, "io_dependency", "dio_segment_intervals"), hmc378Entry(3, 45, 167, "io_dependency", "dio_segment_intervals")}},
		{60, 100, []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(1, 49, 171, "io_dependency", "dio_segment_intervals")}},
		{120, 157, []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(0.6, 153, 155, "io_dependency", "single_segment_identity")}},
	} {
		work := base
		work.EvidenceID = "trace_query:publication-1#trace_semantic_span:" + string(rune('1'+i))
		work.SemanticClass, work.TypeToken = "", ""
		work.Rank = 0
		work.ImpactMS, work.EffectiveImpactMS = 80, 0
		work.LineStart, work.LineEnd = spec.start, spec.end
		work.StartTs, work.EndTs = 10.010+float64(i)*0.1, 10.090+float64(i)*0.1
		work.CrossDirectionOverlaps = spec.entries
		works = append(works, work)
	}
	ds := []TraceCausalProjectionNode{
		hmc378FoldD(2, 19, 3, 159, 10.011, hmc378Entry(10, 2, 40, "self_workload", "semantic_member_intervals")),
		hmc378FoldD(3, 5, 45, 167, 10.060, hmc378Entry(3, 2, 40, "self_workload", "semantic_member_intervals")),
		hmc378FoldD(4, 2, 49, 171, 10.070, hmc378Entry(1, 60, 100, "self_workload", "semantic_member_intervals")),
		hmc378FoldD(5, 0.6, 153, 155, 10.270, hmc378Entry(0.6, 120, 157, "self_workload", "semantic_member_intervals")),
	}
	out = TraceCausalProjection{OnChainCauses: append(works, ds...)}
	traceCausalProjectionAggregateForPresentation(&out)
	var work, merged *TraceCausalProjectionNode
	for i := range out.OnChainCauses {
		node := &out.OnChainCauses[i]
		if node.MergedCount <= 1 {
			continue
		}
		if node.FixDirection == "self_workload" {
			work = node
		} else {
			merged = node
		}
	}
	if work == nil || merged == nil || work.MergedCount != 3 || merged.MergedCount != 4 {
		t.Fatalf("fixture premise: a ×3 own-work row and a ×4 D row: %+v", out.OnChainCauses)
	}
	wantWork := []TraceCausalProjectionCrossDirectionOverlap{
		hmc378Entry(14, merged.LineStart, merged.LineEnd, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(0.6, merged.LineStart, merged.LineEnd, "io_dependency", "single_segment_identity"),
	}
	if !reflect.DeepEqual(work.CrossDirectionOverlaps, wantWork) {
		t.Fatalf("merged own-work entries: got %+v want %+v", work.CrossDirectionOverlaps, wantWork)
	}
	wantMerged := []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(14.6, work.LineStart, work.LineEnd, "self_workload", "semantic_member_intervals")}
	if !reflect.DeepEqual(merged.CrossDirectionOverlaps, wantMerged) {
		t.Fatalf("merged D entries: got %+v want %+v", merged.CrossDirectionOverlaps, wantMerged)
	}
	if total, ok := TraceCausalProjectionCrossDirectionPairOverlap(*work, *merged); !ok || total != 14.6 {
		t.Fatalf("pair total %.3f %v", total, ok)
	}
}

// Only reciprocal member pairs are folded: an entry whose partner does not
// point back keeps its bytes and its own envelope.
func TestHMC378FoldSkipsOneSidedEntries(t *testing.T) {
	out := hmc378FoldProjection()
	// the third D seat no longer points back at the own-work row
	out.OnChainCauses[3].CrossDirectionOverlaps = nil
	traceCausalProjectionAggregateForPresentation(&out)
	work, merged := hmc378FoldRows(out)
	want := []TraceCausalProjectionCrossDirectionOverlap{
		hmc378Entry(19, merged.LineStart, merged.LineEnd, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(1, 49, 171, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(0.6, merged.LineStart, merged.LineEnd, "io_dependency", "single_segment_identity"),
		hmc378Entry(0.46, 4, 180, "scheduling_supply", "runnable_intervals"),
	}
	if !reflect.DeepEqual(work.CrossDirectionOverlaps, want) {
		t.Fatalf("one-sided entry kept as it was: got %+v want %+v", work.CrossDirectionOverlaps, want)
	}
	if !reflect.DeepEqual(merged.CrossDirectionOverlaps, []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(19.6, 2, 157, "self_workload", "semantic_member_intervals")}) {
		t.Fatalf("merged row folds only reciprocal member pairs: %+v", merged.CrossDirectionOverlaps)
	}
}

// A member envelope that another row still publishes keeps every entry as it
// was: the merged row is not folded (its seed's entries as before).
func TestHMC378FoldLeavesAContestedMergeAlone(t *testing.T) {
	plain := hmc378FoldProjection()
	before := append([]TraceCausalProjectionNode(nil), plain.OnChainCauses...)
	contested := hmc378FoldProjection()
	contested.PrimaryRootCauses = []TraceCausalProjectionNode{before[2]} // the 45..167 seat, unmerged in another lane
	traceCausalProjectionAggregateForPresentation(&contested)
	work, merged := hmc378FoldRows(contested)
	if !reflect.DeepEqual(work.CrossDirectionOverlaps, before[0].CrossDirectionOverlaps) {
		t.Fatalf("own-work entries move although a member is contested: %+v", work.CrossDirectionOverlaps)
	}
	if !reflect.DeepEqual(merged.CrossDirectionOverlaps, before[1].CrossDirectionOverlaps) {
		t.Fatalf("the merged row keeps its seed's entries: %+v", merged.CrossDirectionOverlaps)
	}
}

// Merges whose value is not the members' sum record nothing.
func TestHMC378FoldRecordsOnlySumValuedMerges(t *testing.T) {
	nodes := hmc378FoldProjection().OnChainCauses[1:5]
	members := []int{0, 1, 2, 3}
	for name, mark := range map[string]func(*TraceCausalProjectionNode){
		"interval union / cover": func(n *TraceCausalProjectionNode) { n.MergedIntervalUnion = true },
		"same-segment mirror":    func(n *TraceCausalProjectionNode) { n.MergedSameSegmentMirror = true },
		"cross-window maximum":   func(n *TraceCausalProjectionNode) { n.MergedCrossWindowMax = true },
	} {
		aggregate := nodes[0]
		mark(&aggregate)
		traceCausalProjectionRecordCrossDirectionFoldMembers(&aggregate, nodes, members)
		if aggregate.crossDirectionFoldMembers != nil {
			t.Errorf("%s: a merge that is no member sum records nothing", name)
		}
	}
	aggregate := nodes[0]
	traceCausalProjectionRecordCrossDirectionFoldMembers(&aggregate, nodes, members)
	if len(aggregate.crossDirectionFoldMembers) != 4 {
		t.Fatalf("a Σ merge records every member: %+v", aggregate.crossDirectionFoldMembers)
	}
	bare := append([]TraceCausalProjectionNode(nil), nodes...)
	for i := range bare {
		bare[i].CrossDirectionOverlaps = nil
	}
	aggregate = bare[0]
	traceCausalProjectionRecordCrossDirectionFoldMembers(&aggregate, bare, members)
	if aggregate.crossDirectionFoldMembers != nil {
		t.Fatal("members without entries leave nothing to fold")
	}
}

// A folded pair above the smaller of its two rows' values is cut on both
// rows and counted; so are entries beyond the partner cap.
func TestHMC378FoldCutsAreCountedOnBothRows(t *testing.T) {
	out := hmc378FoldProjection()
	out.OnChainCauses[0].ImpactMS = 15 // own-work smaller than the 20 ms the members state
	out.OnChainCauses[0].EffectiveImpactMS = 15
	traceCausalProjectionAggregateForPresentation(&out)
	work, merged := hmc378FoldRows(out)
	for _, entry := range work.CrossDirectionOverlaps {
		if entry.LineStart == merged.LineStart && entry.LineEnd == merged.LineEnd {
			t.Fatalf("the pair above the smaller row is cut on the own-work row: %+v", work.CrossDirectionOverlaps)
		}
	}
	if len(merged.CrossDirectionOverlaps) != 0 {
		t.Fatalf("and on the merged row: %+v", merged.CrossDirectionOverlaps)
	}
	if work.CrossDirectionOverlapsOmitted != 2 || merged.CrossDirectionOverlapsOmitted != 1 {
		t.Fatalf("counted on both rows: own-work %d (two bases), merged %d", work.CrossDirectionOverlapsOmitted, merged.CrossDirectionOverlapsOmitted)
	}

	// Cap: a merged row whose members pair with seven different partners.
	var nodes []TraceCausalProjectionNode
	var dMembers []TraceCausalProjectionNode
	for p := 0; p < 7; p++ {
		start := 1000 + p*100
		partner := TraceCausalProjectionNode{
			EvidenceID: "trace_query:publication-2#root_cause_rank:p" + string(rune('a'+p)), Subject: hmc378FoldSubject,
			Object: "running_" + string(rune('a'+p)), ImpactMS: 50, EffectiveImpactMS: 50, Rank: 10 + p,
			LineStart: start, LineEnd: start + 50, FixDirection: "frequency_thermal",
		}
		member := hmc378FoldD(2, 10, 10+p*10, 15+p*10, 11+float64(p)*0.1)
		member.EvidenceID = "trace_query:publication-2#root_cause_rank:d" + string(rune('a'+p))
		value := float64(p + 1)
		member.CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(value, start, start+50, "frequency_thermal", "self_running_intervals")}
		partner.CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(value, member.LineStart, member.LineEnd, "io_dependency", "dio_segment_intervals")}
		nodes = append(nodes, partner)
		dMembers = append(dMembers, member)
	}
	capped := TraceCausalProjection{OnChainCauses: append(nodes, dMembers...)}
	traceCausalProjectionAggregateForPresentation(&capped)
	var row *TraceCausalProjectionNode
	cut := 0
	for i := range capped.OnChainCauses {
		node := &capped.OnChainCauses[i]
		if node.MergedCount == 7 {
			row = node
		}
		if node.FixDirection == "frequency_thermal" && node.CrossDirectionOverlapsOmitted == 1 && len(node.CrossDirectionOverlaps) == 0 {
			cut++
		}
	}
	if row == nil || len(row.CrossDirectionOverlaps) != TraceCausalProjectionCrossDirectionOverlapCap || row.CrossDirectionOverlapsOmitted != 1 {
		t.Fatalf("the merged row keeps the cap's six largest pairs and counts the seventh: %+v", row)
	}
	if row.CrossDirectionOverlaps[5].OverlapMS != 2 || cut != 1 {
		t.Fatalf("the smallest pair (1 ms) is the one cut, on its partner too: last kept %.3f, partners cut %d", row.CrossDirectionOverlaps[5].OverlapMS, cut)
	}
}

func TestHMC378PairOverlapIsOneFigureOrNone(t *testing.T) {
	work := hmc378FoldWork(
		hmc378Entry(9.830, 103351, 207931, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(0.072, 103351, 207931, "io_dependency", "single_segment_identity"),
		hmc378Entry(0.072, 103351, 207931, "io_dependency", "single_segment_identity"), // a repeated entry counts once
	)
	d := hmc378FoldD(2, 24.612, 103351, 207931, 140.9, hmc378Entry(9.902, 2, 157, "self_workload", "semantic_member_intervals"))
	if got, ok := TraceCausalProjectionCrossDirectionPairOverlap(work, d); !ok || got != 9.902 {
		t.Fatalf("parts of different bases are one pair: %.3f %v", got, ok)
	}
	if got, ok := TraceCausalProjectionCrossDirectionPairOverlap(d, work); !ok || got != 9.902 {
		t.Fatalf("the same figure from the other side: %.3f %v", got, ok)
	}
	// Twins: two partner rows on one envelope; the frequency row states both,
	// each twin states its own. No pair total.
	freq := TraceCausalProjectionNode{Subject: "net-1", LineStart: 587475, LineEnd: 589148, FixDirection: "frequency_thermal",
		CrossDirectionOverlaps: []TraceCausalProjectionCrossDirectionOverlap{
			hmc378Entry(11.765, 558620, 593673, "scheduling_supply", "runnable_intervals"),
			hmc378Entry(11.765, 558620, 593673, "scheduling_supply", "family_member_segment_intervals"),
		}}
	twin := TraceCausalProjectionNode{Subject: "net-1", LineStart: 558620, LineEnd: 593673, FixDirection: "scheduling_supply",
		CrossDirectionOverlaps: []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(11.765, 587475, 589148, "frequency_thermal", "single_segment_identity")}}
	if _, ok := TraceCausalProjectionCrossDirectionPairOverlap(freq, twin); ok {
		t.Fatal("twin partners on one envelope never add into one pair")
	}
	if _, ok := TraceCausalProjectionCrossDirectionPairOverlap(twin, freq); ok {
		t.Fatal("twin partners on one envelope never add into one pair (other side)")
	}
	oneSided := hmc378FoldD(3, 5, 45, 167, 10.06)
	if _, ok := TraceCausalProjectionCrossDirectionPairOverlap(work, oneSided); ok {
		t.Fatal("a pair needs both sides")
	}
	other := d
	other.FixDirection = "frequency_thermal"
	if _, ok := TraceCausalProjectionCrossDirectionPairOverlap(work, other); ok {
		t.Fatal("an entry of another direction is no entry toward this partner")
	}
	single := hmc378FoldWork(hmc378Entry(0.46, 4, 180, "scheduling_supply", "runnable_intervals"))
	runnable := TraceCausalProjectionNode{Subject: hmc378FoldSubject, LineStart: 4, LineEnd: 180, FixDirection: "scheduling_supply",
		CrossDirectionOverlaps: []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(0.46, 2, 157, "self_workload", "semantic_member_intervals")}}
	if got, ok := TraceCausalProjectionCrossDirectionPairOverlap(single, runnable); !ok || got != 0.46 {
		t.Fatalf("a one-entry pair reads its entry: %.3f %v", got, ok)
	}
}

// The roster travels with the fact through the same-fact absorb and to the
// semantic display copy that shows the seat (empty-slot fill).
func TestHMC378OverlapRosterTravelsWithTheFactAndTheSeat(t *testing.T) {
	roster := []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(3.868, 19091, 28861, "frequency_thermal", "self_running_intervals")}
	survivor := TraceCausalProjectionNode{EvidenceID: "span-record", Subject: hmc378FoldSubject, ImpactMS: 3.928, LineStart: 20000, LineEnd: 26000}
	loser := survivor
	loser.EvidenceID = "rank-record"
	loser.Rank = 1
	loser.CrossDirectionOverlaps = roster
	traceCausalProjectionAbsorbSameFact(&survivor, loser, map[string]bool{"span-record": true}, &traceCausalProjectionSupplyFoldBackfill{})
	if !reflect.DeepEqual(survivor.CrossDirectionOverlaps, roster) {
		t.Fatalf("the survivor carries the absorbed record's roster: %+v", survivor.CrossDirectionOverlaps)
	}
	survivor.CrossDirectionOverlaps[0].OverlapMS = 1
	if loser.CrossDirectionOverlaps[0].OverlapMS != 3.868 {
		t.Fatal("the carried roster is a copy")
	}
	own := []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(1.5, 30000, 30100, "io_dependency", "dio_segment_intervals")}
	kept := TraceCausalProjectionNode{EvidenceID: "span-record", Subject: hmc378FoldSubject, CrossDirectionOverlaps: own}
	traceCausalProjectionAbsorbSameFact(&kept, loser, map[string]bool{"span-record": true}, &traceCausalProjectionSupplyFoldBackfill{})
	if !reflect.DeepEqual(kept.CrossDirectionOverlaps, own) {
		t.Fatal("a survivor with its own roster keeps it")
	}

	seat := TraceCausalProjectionNode{
		EvidenceID: "trace_query:publication-3#root_cause_rank:1", Subject: hmc378FoldSubject, SemanticClass: "class_verification",
		ImpactMS: 92.026, EffectiveImpactMS: 92.026, Rank: 1, LineStart: 106712, LineEnd: 153146, FixDirection: "self_workload",
		CrossDirectionOverlaps: roster, CrossDirectionOverlapsOmitted: 1,
	}
	display := TraceCausalProjectionNode{
		EvidenceID: "trace_query:publication-3#root_cause_rank:1", Subject: hmc378FoldSubject, Role: TraceCausalRoleSemanticSpan,
		ImpactMS: 92.026, LineStart: 106712, LineEnd: 153146,
	}
	out := TraceCausalProjection{OnChainCauses: []TraceCausalProjectionNode{seat}, SemanticSpans: []TraceCausalProjectionNode{display}}
	traceCausalProjectionUnifySemanticSpanSeats(&out)
	if !reflect.DeepEqual(out.SemanticSpans[0].CrossDirectionOverlaps, roster) || out.SemanticSpans[0].CrossDirectionOverlapsOmitted != 1 {
		t.Fatalf("the display copy shows its seat's roster: %+v", out.SemanticSpans[0])
	}
}

// The cap cuts read one snapshot: a pair one row cuts for its cap never
// changes whether another row reaches its cap, so the outcome is the same
// whatever order the rows are visited in. The merged D row pairs with seven
// running rows (its smallest, 1 ms, goes to the merged frequency row P1); P1
// pairs with the D row and with six runnable rows of 0.5 ms each, so its
// seventh entry is the sixth runnable pair. Both cuts are made, every run.
func TestHMC378FoldCapCutsDoNotDependOnVisitOrder(t *testing.T) {
	build := func() TraceCausalProjection {
		var nodes []TraceCausalProjectionNode
		var dMembers, pMembers []TraceCausalProjectionNode
		for p := 0; p < 7; p++ {
			member := hmc378FoldD(2, 10, 10+p*10, 15+p*10, 11+float64(p)*0.1)
			member.EvidenceID = "trace_query:publication-4#root_cause_rank:d" + string(rune('a'+p))
			if p == 0 {
				// the pair with P1, member-level on both sides
				member.CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(1, 1000, 1050, "frequency_thermal", "self_running_intervals")}
				dMembers = append(dMembers, member)
				continue
			}
			start := 1100 + p*100
			partner := TraceCausalProjectionNode{
				EvidenceID: "trace_query:publication-4#root_cause_rank:p" + string(rune('a'+p)), Subject: hmc378FoldSubject,
				Object: "running_" + string(rune('a'+p)), ImpactMS: 50, EffectiveImpactMS: 50, Rank: 10 + p,
				LineStart: start, LineEnd: start + 50, FixDirection: "frequency_thermal",
			}
			value := float64(p + 1)
			member.CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(value, start, start+50, "frequency_thermal", "self_running_intervals")}
			partner.CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(value, member.LineStart, member.LineEnd, "io_dependency", "dio_segment_intervals")}
			nodes = append(nodes, partner)
			dMembers = append(dMembers, member)
		}
		for k := 0; k < 7; k++ {
			start := 2000 + k*60
			member := TraceCausalProjectionNode{
				EvidenceID: "trace_query:publication-4#root_cause_rank:f" + string(rune('a'+k)), Subject: hmc378FoldSubject,
				Object: "low_frequency", TypeToken: "low_frequency", ImpactMS: 20 + float64(k), EffectiveImpactMS: 20 + float64(k), Rank: 30,
				ChainRelevance: "on_chain", LineStart: start, LineEnd: start + 50, StartTs: 20 + float64(k)*0.1, EndTs: 20.02 + float64(k)*0.1,
				FixDirection: "frequency_thermal",
			}
			if k == 0 {
				member.LineStart, member.LineEnd = 1000, 1050
				member.CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(1, 10, 15, "io_dependency", "dio_segment_intervals")}
				pMembers = append(pMembers, member)
				continue
			}
			rs := 3000 + k*100
			runnable := TraceCausalProjectionNode{
				EvidenceID: "trace_query:publication-4#root_cause_rank:r" + string(rune('a'+k)), Subject: hmc378FoldSubject,
				Object: "runnable_" + string(rune('a'+k)), ImpactMS: 40, EffectiveImpactMS: 40, Rank: 40 + k,
				LineStart: rs, LineEnd: rs + 50, FixDirection: "scheduling_supply",
				CrossDirectionOverlaps: []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(0.5, member.LineStart, member.LineEnd, "frequency_thermal", "self_running_intervals")},
			}
			member.CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(0.5, rs, rs+50, "scheduling_supply", "runnable_intervals")}
			nodes = append(nodes, runnable)
			pMembers = append(pMembers, member)
		}
		return TraceCausalProjection{OnChainCauses: append(append(nodes, dMembers...), pMembers...)}
	}
	var first []TraceCausalProjectionNode
	for run := 0; run < 64; run++ {
		out := build()
		traceCausalProjectionAggregateForPresentation(&out)
		if run == 0 {
			first = out.OnChainCauses
			var d, p *TraceCausalProjectionNode
			for i := range out.OnChainCauses {
				node := &out.OnChainCauses[i]
				switch {
				case node.MergedCount == 7 && node.FixDirection == "io_dependency":
					d = node
				case node.MergedCount == 7 && node.FixDirection == "frequency_thermal":
					p = node
				}
			}
			if d == nil || p == nil {
				for _, node := range out.OnChainCauses {
					t.Logf("row %s obj=%s dir=%s merged=%d lines=%d..%d", node.EvidenceID, node.Object, node.FixDirection, node.MergedCount, node.LineStart, node.LineEnd)
				}
				t.Fatalf("fixture premise: a ×7 D row and a ×7 frequency row")
			}
			if len(d.CrossDirectionOverlaps) != 6 || d.CrossDirectionOverlapsOmitted != 1 {
				t.Fatalf("the D row keeps six pairs and counts its seventh: %+v (omitted %d)", d.CrossDirectionOverlaps, d.CrossDirectionOverlapsOmitted)
			}
			if len(p.CrossDirectionOverlaps) != 5 || p.CrossDirectionOverlapsOmitted != 2 {
				t.Fatalf("P1 loses the D pair to the D row's cap and its own seventh to its cap: %+v (omitted %d)", p.CrossDirectionOverlaps, p.CrossDirectionOverlapsOmitted)
			}
			continue
		}
		if !reflect.DeepEqual(out.OnChainCauses, first) {
			t.Fatalf("run %d: the fold's outcome depends on the order the rows are visited in", run)
		}
	}
}

// A state-ruler merge publishes the account ruler, not the members' sum: it
// records nothing, whatever its members carry.
func TestHMC378FoldRecordsNothingForAStateRulerMerge(t *testing.T) {
	nodes := r12Nodes(r12RankRecord(2, "window_stats", 6, 100, 100, "f1"), r12RankRecord(3, "wakeup_chain", 4, 100, 100, "f1"), r12RankRecord(8, "window_stats", 1, 100, 100, "f1"))
	if _, subset := traceCausalProjectionStateRulerSplit(nodes, []int{0, 1, 2}); len(subset) == 0 {
		t.Fatal("fixture premise: the group holds both rulers of one account")
	}
	for i := range nodes {
		nodes[i].FixDirection = "scheduling_supply"
		nodes[i].LineStart, nodes[i].LineEnd = 10+i*10, 15+i*10
		nodes[i].CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(0.5, 2, 157, "self_workload", "semantic_member_intervals")}
	}
	aggregate := nodes[0]
	traceCausalProjectionRecordCrossDirectionFoldMembers(&aggregate, nodes, []int{0, 1, 2})
	if aggregate.crossDirectionFoldMembers != nil {
		t.Fatalf("a state-ruler merge records nothing: %+v", aggregate.crossDirectionFoldMembers)
	}
}

// Two merged rows that claim one member with different envelopes (two lanes
// merged different member sets): the member is ambiguous, neither merged row
// folds and the own-work row keeps its entries as they were.
func TestHMC378FoldLeavesAMemberTwoMergesClaimAlone(t *testing.T) {
	plain := hmc378FoldProjection()
	before := append([]TraceCausalProjectionNode(nil), plain.OnChainCauses...)
	out := hmc378FoldProjection()
	// The primary lane merges the last three of the four D seats into a row
	// of its own envelope (45..171); the on-chain lane merges all four (3..171).
	out.PrimaryRootCauses = append([]TraceCausalProjectionNode(nil), before[2], before[3], before[4])
	traceCausalProjectionAggregateForPresentation(&out)
	if len(out.PrimaryRootCauses) != 1 || out.PrimaryRootCauses[0].MergedCount != 3 {
		t.Fatalf("fixture premise: a ×3 primary-lane row: %+v", out.PrimaryRootCauses)
	}
	work, merged := hmc378FoldRows(out)
	if !reflect.DeepEqual(work.CrossDirectionOverlaps, before[0].CrossDirectionOverlaps) {
		t.Fatalf("own-work entries move although two merges claim a member: %+v", work.CrossDirectionOverlaps)
	}
	if !reflect.DeepEqual(merged.CrossDirectionOverlaps, before[1].CrossDirectionOverlaps) ||
		!reflect.DeepEqual(out.PrimaryRootCauses[0].CrossDirectionOverlaps, before[2].CrossDirectionOverlaps) {
		t.Fatalf("both merged rows keep their seed's entries: %+v / %+v", merged.CrossDirectionOverlaps, out.PrimaryRootCauses[0].CrossDirectionOverlaps)
	}
}

// Reciprocity is the same pair stated back with the same value: a D seat
// whose entry toward the own-work row states another value is not folded.
func TestHMC378FoldNeedsTheSameValueBack(t *testing.T) {
	out := hmc378FoldProjection()
	out.OnChainCauses[3].CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{
		hmc378Entry(1.5, 2, 157, "self_workload", "semantic_member_intervals"), // the own-work row states 1 ms
	}
	traceCausalProjectionAggregateForPresentation(&out)
	work, merged := hmc378FoldRows(out)
	want := []TraceCausalProjectionCrossDirectionOverlap{
		hmc378Entry(19, merged.LineStart, merged.LineEnd, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(1, 49, 171, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(0.6, merged.LineStart, merged.LineEnd, "io_dependency", "single_segment_identity"),
		hmc378Entry(0.46, 4, 180, "scheduling_supply", "runnable_intervals"),
	}
	if !reflect.DeepEqual(work.CrossDirectionOverlaps, want) {
		t.Fatalf("a pair stated back with another value is no pair: got %+v want %+v", work.CrossDirectionOverlaps, want)
	}
	if !reflect.DeepEqual(merged.CrossDirectionOverlaps, []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(19.6, 2, 157, "self_workload", "semantic_member_intervals")}) {
		t.Fatalf("the merged row folds only the pairs stated back with their value: %+v", merged.CrossDirectionOverlaps)
	}
}

// The merged row keeps, verbatim, an entry of its seed that no member pair
// accounts for (it published that entry before the fold).
func TestHMC378FoldKeepsTheSeedsOwnUnpairedEntry(t *testing.T) {
	out := hmc378FoldProjection()
	unpaired := hmc378Entry(0.25, 9000, 9100, "frequency_thermal", "self_running_intervals")
	out.OnChainCauses[1].CrossDirectionOverlaps = append(out.OnChainCauses[1].CrossDirectionOverlaps, unpaired)
	traceCausalProjectionAggregateForPresentation(&out)
	_, merged := hmc378FoldRows(out)
	want := []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(20.6, 2, 157, "self_workload", "semantic_member_intervals"), unpaired}
	if !reflect.DeepEqual(merged.CrossDirectionOverlaps, want) {
		t.Fatalf("the seed's unpaired entry stays as it was: got %+v want %+v", merged.CrossDirectionOverlaps, want)
	}
}

// A member without a fix direction cannot be matched to the entries that
// point at it: the merged row is not folded (its seed's entries as before).
func TestHMC378FoldNeedsEveryMembersDirection(t *testing.T) {
	plain := hmc378FoldProjection()
	before := append([]TraceCausalProjectionNode(nil), plain.OnChainCauses...)
	out := hmc378FoldProjection()
	out.OnChainCauses[4].FixDirection = ""
	traceCausalProjectionAggregateForPresentation(&out)
	work, merged := hmc378FoldRows(out)
	if merged == nil || merged.MergedCount != 4 {
		t.Fatalf("fixture premise: the four D seats still merge: %+v", out.OnChainCauses)
	}
	if !reflect.DeepEqual(merged.CrossDirectionOverlaps, before[1].CrossDirectionOverlaps) || !reflect.DeepEqual(work.CrossDirectionOverlaps, before[0].CrossDirectionOverlaps) {
		t.Fatalf("nothing folds: merged %+v, own-work %+v", merged.CrossDirectionOverlaps, work.CrossDirectionOverlaps)
	}
}

// R4 (L8 review, R-378-9 item 4): a ×N row whose every member lies inside its
// partner shares its whole value with it; that pair equals the smaller row's
// value and is kept, not cut.
func TestHMC378FoldKeepsAPairEqualToTheSmallerRowsValue(t *testing.T) {
	toWork := func(ms float64) TraceCausalProjectionCrossDirectionOverlap {
		return hmc378Entry(ms, 2, 157, "self_workload", "semantic_member_intervals")
	}
	out := TraceCausalProjection{OnChainCauses: []TraceCausalProjectionNode{
		hmc378FoldWork(
			hmc378Entry(19, 3, 159, "io_dependency", "dio_segment_intervals"),
			hmc378Entry(5, 45, 167, "io_dependency", "dio_segment_intervals"),
			hmc378Entry(2, 49, 171, "io_dependency", "dio_segment_intervals"),
		),
		hmc378FoldD(2, 19, 3, 159, 10.011, toWork(19)),
		hmc378FoldD(3, 5, 45, 167, 10.060, toWork(5)),
		hmc378FoldD(4, 2, 49, 171, 10.070, toWork(2)),
	}}
	traceCausalProjectionAggregateForPresentation(&out)
	work, merged := hmc378FoldRows(out)
	if work == nil || merged == nil || merged.MergedCount != 3 {
		t.Fatalf("fixture premise: one ×3 D row beside the own-work row: %+v", out.OnChainCauses)
	}
	total, ok := TraceCausalProjectionCrossDirectionPairOverlap(*work, *merged)
	if !ok || total != 26 || work.CrossDirectionOverlapsOmitted != 0 || merged.CrossDirectionOverlapsOmitted != 0 {
		t.Fatalf("a fully contained ×N row keeps its pair (26 ms): total=%.3f ok=%v omitted=%d/%d work=%+v merged=%+v",
			total, ok, work.CrossDirectionOverlapsOmitted, merged.CrossDirectionOverlapsOmitted, work.CrossDirectionOverlaps, merged.CrossDirectionOverlaps)
	}
}

// R4 at the printed precision (increment-3a code review, C-B2): the fold
// rounds a folded pair to the engine's printed precision (%.3f), while the
// bound it cuts against is a row's unrounded value — for the ×N row, the float
// sum of its members. Members of 19 + 5.004 + 2 ms sum to 26.003999999999998
// and fold to a pair of 26.004: the pair equals the smaller row's value at the
// printed precision and is kept on both rows (the page-fault D inside class
// verification R4 was written for). One printed unit above the smaller row —
// the own-work row worth 26.003 ms — the same pair is cut on both rows and
// counted.
func TestHMC378FoldKeepsAPairEqualToTheSmallerRowsValueAtPrintedPrecision(t *testing.T) {
	const a, b, c = 19.0, 5.004, 2.0
	fold := func(t *testing.T, workMS float64) (work, merged *TraceCausalProjectionNode) {
		t.Helper()
		toWork := func(ms float64) TraceCausalProjectionCrossDirectionOverlap {
			return hmc378Entry(ms, 2, 157, "self_workload", "semantic_member_intervals")
		}
		own := hmc378FoldWork(
			hmc378Entry(a, 3, 159, "io_dependency", "dio_segment_intervals"),
			hmc378Entry(b, 45, 167, "io_dependency", "dio_segment_intervals"),
			hmc378Entry(c, 49, 171, "io_dependency", "dio_segment_intervals"),
		)
		own.ImpactMS, own.EffectiveImpactMS = workMS, workMS
		out := TraceCausalProjection{OnChainCauses: []TraceCausalProjectionNode{
			own,
			hmc378FoldD(2, a, 3, 159, 10.011, toWork(a)),
			hmc378FoldD(3, b, 45, 167, 10.060, toWork(b)),
			hmc378FoldD(4, c, 49, 171, 10.070, toWork(c)),
		}}
		traceCausalProjectionAggregateForPresentation(&out)
		work, merged = hmc378FoldRows(out)
		if work == nil || merged == nil || merged.MergedCount != 3 {
			t.Fatalf("fixture premise: one ×3 D row beside the own-work row: %+v", out.OnChainCauses)
		}
		if value := traceCausalProjectionDisplayValue(*merged); value >= 26.004 || math.Round(value*1000)/1000 != 26.004 {
			t.Fatalf("fixture premise: the ×3 row's value lies just below its 3-decimal rounding 26.004, got %.17g", value)
		}
		return work, merged
	}
	t.Run("equal at the printed precision: kept", func(t *testing.T) {
		work, merged := fold(t, 240)
		total, ok := TraceCausalProjectionCrossDirectionPairOverlap(*work, *merged)
		if !ok || total != 26.004 || work.CrossDirectionOverlapsOmitted != 0 || merged.CrossDirectionOverlapsOmitted != 0 {
			t.Fatalf("a fully contained ×N row keeps its pair at the printed precision (26.004 ms): total=%.3f ok=%v omitted=%d/%d work=%+v merged=%+v",
				total, ok, work.CrossDirectionOverlapsOmitted, merged.CrossDirectionOverlapsOmitted, work.CrossDirectionOverlaps, merged.CrossDirectionOverlaps)
		}
		// The helper above rounds what it reads; the fold stores the pair at
		// the printed precision itself, on both rows, so every reader of the
		// stored entry reads 26.004 and not the members' float sum.
		for _, side := range []struct {
			row, partner *TraceCausalProjectionNode
		}{{work, merged}, {merged, work}} {
			stored := 0
			for _, entry := range side.row.CrossDirectionOverlaps {
				if entry.LineStart != side.partner.LineStart || entry.LineEnd != side.partner.LineEnd {
					continue
				}
				stored++
				if entry.OverlapMS != 26.004 {
					t.Fatalf("the row at lines %d..%d stores the folded pair as %.17g ms, not at the printed precision 26.004: %+v",
						side.row.LineStart, side.row.LineEnd, entry.OverlapMS, side.row.CrossDirectionOverlaps)
				}
			}
			if stored == 0 {
				t.Fatalf("the row at lines %d..%d stores no entry naming its partner at lines %d..%d: %+v",
					side.row.LineStart, side.row.LineEnd, side.partner.LineStart, side.partner.LineEnd, side.row.CrossDirectionOverlaps)
			}
		}
	})
	t.Run("one printed unit above the smaller row: cut on both rows", func(t *testing.T) {
		work, merged := fold(t, 26.003)
		if _, ok := TraceCausalProjectionCrossDirectionPairOverlap(*work, *merged); ok || len(merged.CrossDirectionOverlaps) != 0 {
			t.Fatalf("a pair 0.001 ms above the own-work row's value is cut: work=%+v merged=%+v", work.CrossDirectionOverlaps, merged.CrossDirectionOverlaps)
		}
		for _, entry := range work.CrossDirectionOverlaps {
			if entry.LineStart == merged.LineStart && entry.LineEnd == merged.LineEnd {
				t.Fatalf("and on the own-work row: %+v", work.CrossDirectionOverlaps)
			}
		}
		if work.CrossDirectionOverlapsOmitted != 1 || merged.CrossDirectionOverlapsOmitted != 1 {
			t.Fatalf("counted on both rows: own-work %d, merged %d", work.CrossDirectionOverlapsOmitted, merged.CrossDirectionOverlapsOmitted)
		}
	})
}

// R6 (L8 review, R-378-9 item 4): a row without a fix direction that still
// sits at a member's place contests the member: the merge is not folded.
func TestHMC378FoldDirectionlessRowAtAMembersPlaceContestsTheMerge(t *testing.T) {
	out := hmc378FoldProjection()
	out.AdjacentCauses = []TraceCausalProjectionNode{{
		EvidenceID: "trace_query:publication-1#root_cause_rank:40", Subject: hmc378FoldSubject,
		Object: "pacing_idle", TypeToken: "pacing_idle", ImpactMS: 7, LineStart: 3, LineEnd: 159,
	}}
	traceCausalProjectionAggregateForPresentation(&out)
	work, merged := hmc378FoldRows(out)
	if work == nil || merged == nil {
		t.Fatalf("fixture premise: %+v", out.OnChainCauses)
	}
	for _, e := range work.CrossDirectionOverlaps {
		if e.LineStart == merged.LineStart && e.LineEnd == merged.LineEnd && e.Direction == "io_dependency" {
			t.Fatalf("a contested merge is not folded: %+v", work.CrossDirectionOverlaps)
		}
	}
}

// R7 (L8 review, R-378-9 item 4): reciprocity reads the direction of the entry
// that points back; an entry back toward the same envelope with another
// direction is not this pair.
func TestHMC378FoldReciprocityReadsTheDirection(t *testing.T) {
	out := hmc378FoldProjection()
	// The first D member points back at the own-work envelope with a direction
	// that is not the own-work row's.
	out.OnChainCauses[1].CrossDirectionOverlaps = []TraceCausalProjectionCrossDirectionOverlap{
		hmc378Entry(16, 2, 157, "frequency_thermal", "semantic_member_intervals"),
	}
	traceCausalProjectionAggregateForPresentation(&out)
	work, _ := hmc378FoldRows(out)
	found := false
	for _, e := range work.CrossDirectionOverlaps {
		if e.LineStart == 3 && e.LineEnd == 159 && e.OverlapMS == 16 {
			found = true
		}
	}
	if !found {
		t.Fatalf("the one-sided entry keeps its member envelope: %+v", work.CrossDirectionOverlaps)
	}
}

// R8 (L8 review, R-378-9 item 4): the semantic display copy that has its own
// roster keeps it (empty-slot fill, the same doctrine the absorb follows).
func TestHMC378SemanticDisplayCopyKeepsItsOwnRoster(t *testing.T) {
	roster := []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(3.868, 19091, 28861, "frequency_thermal", "self_running_intervals")}
	own := []TraceCausalProjectionCrossDirectionOverlap{hmc378Entry(1.5, 30000, 30100, "io_dependency", "dio_segment_intervals")}
	seat := TraceCausalProjectionNode{
		EvidenceID: "trace_query:publication-3#root_cause_rank:1", Subject: hmc378FoldSubject, SemanticClass: "class_verification",
		ImpactMS: 92.026, EffectiveImpactMS: 92.026, Rank: 1, LineStart: 106712, LineEnd: 153146, FixDirection: "self_workload",
		CrossDirectionOverlaps: roster,
	}
	display := TraceCausalProjectionNode{
		EvidenceID: "trace_query:publication-3#root_cause_rank:1", Subject: hmc378FoldSubject, Role: TraceCausalRoleSemanticSpan,
		ImpactMS: 92.026, LineStart: 106712, LineEnd: 153146, CrossDirectionOverlaps: own,
	}
	out := TraceCausalProjection{OnChainCauses: []TraceCausalProjectionNode{seat}, SemanticSpans: []TraceCausalProjectionNode{display}}
	traceCausalProjectionUnifySemanticSpanSeats(&out)
	if len(out.SemanticSpans[0].CrossDirectionOverlaps) != 1 || out.SemanticSpans[0].CrossDirectionOverlaps[0] != own[0] {
		t.Fatalf("a display copy with its own roster keeps it: %+v", out.SemanticSpans[0].CrossDirectionOverlaps)
	}
}

// R11 (L8 review, R-378-9 item 4): two entries of one basis with different
// values toward one partner are both parts of the pair figure.
func TestHMC378PairTotalSumsTwoEntriesOfOneBasis(t *testing.T) {
	work := hmc378FoldWork(
		hmc378Entry(3.372, 103351, 207931, "io_dependency", "dio_segment_intervals"),
		hmc378Entry(0.065, 103351, 207931, "io_dependency", "dio_segment_intervals"),
	)
	d := hmc378FoldD(2, 18.031, 103351, 207931, 162.4, hmc378Entry(3.437, 2, 157, "self_workload", "semantic_member_intervals"))
	if got, ok := TraceCausalProjectionCrossDirectionPairOverlap(work, d); !ok || got != 3.437 {
		t.Fatalf("two same-basis parts are one pair of 3.437: %.3f %v", got, ok)
	}
}
