package types

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

// A ×N merged row re-derives its D-state / IO-wait split from its members
// instead of keeping the first member's. Real shape: Douyin device-reboot cold
// start 5, TID 11105, a ×15 D row of 24.612 ms published d_state 22.326 (one
// member's partition) and first requests and the side file stated that seed as
// the row's wait composition. The rule, in order:
//  1. one member is the complete census of the others → its own split;
//  2. the value is not a member sum (union, mirror, cross-window maximum)
//     → no split, and "not derivable" when a member published one;
//  3. a Σ value with no member split → nothing;
//  4. a Σ value whose members each break down their own value → ΣD / ΣIO;
//  5. otherwise → ΣD / ΣIO, "member sum partial" with the count of members
//     that published a split.

func splitSeat(id string, ms, d, io float64) TraceCausalProjectionNode {
	node := TraceCausalProjectionNode{EvidenceID: id, Subject: "app-100", Object: "d_state_or_io_wait",
		ImpactMS: ms, CumulativeImpactMS: ms, EffectiveImpactMS: ms, DStateSplitMS: d, IOWaitSplitMS: io}
	if d > 0 {
		node.StateOccupancyPresence |= traceStateOccupancyDState
	}
	if io > 0 {
		node.StateOccupancyPresence |= traceStateOccupancyIOWait
	}
	return node
}

func splitNear(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func splitAssert(t *testing.T, label string, got TraceCausalProjectionNode, d, io float64, basis string, members int) {
	t.Helper()
	if !splitNear(got.DStateSplitMS, d) || !splitNear(got.IOWaitSplitMS, io) {
		t.Errorf("%s: split d_state %.3f / io_wait %.3f, want %.3f / %.3f", label, got.DStateSplitMS, got.IOWaitSplitMS, d, io)
	}
	if got.MergedStateSplitBasis != basis || got.MergedStateSplitMembers != members {
		t.Errorf("%s: basis %q members %d, want %q %d", label, got.MergedStateSplitBasis, got.MergedStateSplitMembers, basis, members)
	}
}

// Rule 4: the members each break down their own value, so the merged row's
// split is their Σ and adds up to the row's value, whichever member seeds it.
func TestHMC378MergedRowStateSplitIsTheMembersSum(t *testing.T) {
	t.Run("d_state_partition_seats", func(t *testing.T) {
		nodes := []TraceCausalProjectionNode{splitSeat("a", 3, 3, 0), splitSeat("b", 2, 2, 0), splitSeat("g", 1, 1, 0),
			splitSeat("r", 0.8, 0.8, 0), splitSeat("d", 0.5, 0.5, 0)}
		merged := traceCausalProjectionMergeSameKindMembers(nodes, 0, r10p4Members(len(nodes)))
		splitAssert(t, "×5", merged, 7.3, 0, "", 0)
		if !splitNear(merged.DStateSplitMS+merged.IOWaitSplitMS, merged.ImpactMS) {
			t.Errorf("a plain Σ split adds up to the row's value: %.3f + %.3f vs %.3f", merged.DStateSplitMS, merged.IOWaitSplitMS, merged.ImpactMS)
		}
	})
	t.Run("d_and_io_members_seeded_on_any_member", func(t *testing.T) {
		for first := 0; first < 3; first++ {
			nodes := []TraceCausalProjectionNode{splitSeat("a", 4, 4, 0), splitSeat("b", 1.5, 0, 1.5), splitSeat("c", 2, 1.25, 0.75)}
			merged := traceCausalProjectionMergeSameKindMembers(nodes, first, r10p4Members(len(nodes)))
			splitAssert(t, fmt.Sprintf("seed %d", first), merged, 5.25, 2.25, "", 0)
		}
	})
	t.Run("aggregate_pass", func(t *testing.T) {
		out := traceCausalProjectionAggregateSameKind([]TraceCausalProjectionNode{
			splitSeat("a", 3, 3, 0), splitSeat("b", 2, 2, 0), splitSeat("c", 1, 1, 0)})
		if len(out) != 1 || out[0].MergedCount != 3 {
			t.Fatalf("premise: one ×3 row, got %+v", out)
		}
		splitAssert(t, "×3", out[0], 6, 0, "", 0)
	})
}

// Rule 5: a member's D/IO is only a side component of its value, or a member
// published none — the Σ is kept (never silence) with the count of members
// that published a split. The scheduler-state fields outside D/IO keep the
// bytes they had (the seed's), which is outside this rule.
func TestHMC378MergedRowPartialSplitNamesItsMembers(t *testing.T) {
	running := func(id string, ms, run, d, io float64) TraceCausalProjectionNode {
		node := splitSeat(id, ms, d, io)
		node.Object = "running"
		node.RunningMS = run
		node.StateOccupancyPresence |= traceStateOccupancyRunning
		return node
	}
	for first, label := range []string{"seed_with_split", "seed_without_split", "seed_with_io"} {
		nodes := []TraceCausalProjectionNode{running("a", 4, 3.5, 0.5, 0), running("b", 3, 3, 0, 0), running("c", 2, 1.75, 0, 0.25)}
		order := []int{0, 1, 2}
		order[0], order[first] = order[first], order[0]
		reordered := []TraceCausalProjectionNode{nodes[order[0]], nodes[order[1]], nodes[order[2]]}
		merged := traceCausalProjectionMergeSameKindMembers(reordered, 0, r10p4Members(3))
		splitAssert(t, label, merged, 0.5, 0.25, TraceMergedStateSplitMemberSumPartial, 2)
		if merged.MergedCount != 3 {
			t.Fatalf("%s: premise ×3, got %d", label, merged.MergedCount)
		}
		if merged.RunningMS != reordered[0].RunningMS {
			t.Errorf("%s: the running field keeps its bytes (%.3f), got %.3f", label, reordered[0].RunningMS, merged.RunningMS)
		}
		if merged.StateOccupancyPresence&(traceStateOccupancyDState|traceStateOccupancyIOWait) != traceStateOccupancyDState|traceStateOccupancyIOWait {
			t.Errorf("%s: the D and IO presence bits are the members' OR, got %05b", label, merged.StateOccupancyPresence)
		}
		if merged.StateOccupancyPresence&traceStateOccupancyRunning == 0 {
			t.Errorf("%s: the running presence bit keeps its bytes, got %05b", label, merged.StateOccupancyPresence)
		}
	}
	t.Run("d_partition_with_an_unsplit_member", func(t *testing.T) {
		nodes := []TraceCausalProjectionNode{splitSeat("a", 3, 3, 0), splitSeat("b", 2, 0, 0), splitSeat("c", 1, 1, 0)}
		merged := traceCausalProjectionMergeSameKindMembers(nodes, 0, r10p4Members(3))
		splitAssert(t, "unsplit member", merged, 4, 0, TraceMergedStateSplitMemberSumPartial, 2)
	})
}

// The plain Σ needs every positive-valued member to break down its own value
// within the same-value tie (0.0005 ms), the tie the addition-identity reader
// uses. A member whose split misses its value by 0.001 ms is partial.
func TestHMC378MergedRowSplitCompletenessIsTheSameValueTie(t *testing.T) {
	inside := []TraceCausalProjectionNode{splitSeat("a", 3, 3, 0), splitSeat("b", 2, 1.9996, 0), splitSeat("c", 1, 1, 0)}
	splitAssert(t, "0.0004 ms short", traceCausalProjectionMergeSameKindMembers(inside, 0, r10p4Members(3)), 5.9996, 0, "", 0)
	outside := []TraceCausalProjectionNode{splitSeat("a", 3, 3, 0), splitSeat("b", 2, 1.999, 0), splitSeat("c", 1, 1, 0)}
	splitAssert(t, "0.001 ms short", traceCausalProjectionMergeSameKindMembers(outside, 0, r10p4Members(3)), 5.999, 0, TraceMergedStateSplitMemberSumPartial, 3)
	valueless := []TraceCausalProjectionNode{splitSeat("a", 3, 3, 0), splitSeat("b", 0, 0, 0), splitSeat("c", 1, 1, 0)}
	splitAssert(t, "valueless member", traceCausalProjectionMergeSameKindMembers(valueless, 0, r10p4Members(3)), 4, 0, "", 0)
	// A member whose split is not part of any value: the Σ split would exceed
	// the row's value, so it is not a plain breakdown.
	splitOnly := []TraceCausalProjectionNode{splitSeat("a", 3, 3, 0), splitSeat("b", 0, 0.5, 0), splitSeat("c", 1, 1, 0)}
	splitAssert(t, "split without a value", traceCausalProjectionMergeSameKindMembers(splitOnly, 0, r10p4Members(3)), 4.5, 0, TraceMergedStateSplitMemberSumPartial, 3)
}

// Rule 3: no member published a split, so the merged row has none and no
// qualifier: the projection JSON of such a row gains no key.
func TestHMC378MergedRowWithoutMemberSplitGainsNothing(t *testing.T) {
	nodes := []TraceCausalProjectionNode{splitSeat("a", 3, 0, 0), splitSeat("b", 2, 0, 0), splitSeat("c", 1, 0, 0)}
	nodes[0].Object, nodes[1].Object, nodes[2].Object = "class_verification", "class_verification", "class_verification"
	merged := traceCausalProjectionMergeSameKindMembers(nodes, 0, r10p4Members(3))
	splitAssert(t, "no split", merged, 0, 0, "", 0)
	if merged.StateOccupancyPresence != 0 {
		t.Errorf("no presence bit is minted: %05b", merged.StateOccupancyPresence)
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"merged_state_split_basis", "merged_state_split_members", "d_state_split_ms", "io_wait_split_ms"} {
		if strings.Contains(string(raw), `"`+key+`"`) {
			t.Errorf("a split-less merged row must not gain the key %q: %s", key, raw)
		}
	}
	plain := traceCausalProjectionMergeSameKindMembers([]TraceCausalProjectionNode{splitSeat("a", 3, 3, 0), splitSeat("b", 2, 2, 0)}, 0, []int{0, 1})
	raw, _ = json.Marshal(plain)
	if strings.Contains(string(raw), "merged_state_split") {
		t.Errorf("a plain Σ split carries no qualifier key: %s", raw)
	}
}

// Rule 1 before rule 2: the complete-state cover publishes its value through
// the union caliber, so checking "not a member sum" first would wrongly
// withhold the census's own split.
func TestHMC378CoveredMergeKeepsTheCensusSplit(t *testing.T) {
	for _, order := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 0, 2}} {
		all := []TraceCausalProjectionNode{stateCoverTestNode("total", 1, 2, 100), stateCoverTestNode("a", 1.1, 1.2, 10), stateCoverTestNode("b", 1.4, 1.5, 15)}
		var nodes []TraceCausalProjectionNode
		for _, i := range order {
			all[i].Object = "d_sleep"
			all[i].DStateSplitMS = all[i].ImpactMS
			all[i].StateOccupancyPresence = traceStateOccupancyDState
			nodes = append(nodes, all[i])
		}
		got := traceCausalProjectionAggregateSameKind(nodes)
		if len(got) != 1 || got[0].ImpactMS != 100 || !got[0].MergedIntervalUnion {
			t.Fatalf("order %v: premise, the census covers its subwindows: %+v", order, got)
		}
		splitAssert(t, fmt.Sprintf("order %v", order), got[0], 100, 0, "", 0)
	}
}

// Rule 2: union, same-segment mirror and cross-window maximum publish a value
// that is not the members' Σ, so no member split adds up to it. The row says
// so instead of dropping the breakdown silently.
func TestHMC378NonSumMergedValueSaysTheSplitIsNotDerivable(t *testing.T) {
	withD := func(record ObservationRecord, d float64) ObservationRecord {
		record.RichNotes = append(record.RichNotes, fmt.Sprintf("d_state=%.3f", d))
		return record
	}
	t.Run("cross_window_union", func(t *testing.T) {
		const big, small = "3680.569..3682.819", "3680.800..3681.001"
		records := []ObservationRecord{
			withD(n2Record("E1", "binder:8815_1-6581", "d_sleep", 104.127, 3680.6909, 3680.8192, 117231, 140719, big), 104.127),
			withD(n2Record("E2", "binder:8815_1-6581", "d_sleep", 50.057, 3680.9000, 3680.9800, 141000, 152000, big), 50.057),
			withD(n2Record("E3", "binder:8815_1-6581", "d_sleep", 15.206, 3680.7995, 3680.8192, 136600, 140719, small), 15.206),
		}
		agg := n2FindMerged(t, TraceCausalProjectionFromObservationRecords(records).OnChainCauses, 3)
		if !agg.MergedIntervalUnion {
			t.Fatalf("premise: union caliber: %+v", agg)
		}
		splitAssert(t, "union", *agg, 0, 0, TraceMergedStateSplitNotDerivable, 0)
		if agg.StateOccupancyPresence&(traceStateOccupancyDState|traceStateOccupancyIOWait) != 0 {
			t.Errorf("union: no D/IO presence bit on a split that is not given: %05b", agg.StateOccupancyPresence)
		}
	})
	t.Run("cross_window_max", func(t *testing.T) {
		records := []ObservationRecord{
			withD(cwdRankRecord("E1", "worker-7", "d_sleep", 5.5, 100, 200, "3680.568..3680.668"), 5.5),
			withD(cwdRankRecord("E2", "worker-7", "d_sleep", 13.8, 210, 300, "3680.569..3680.719"), 13.8),
			withD(cwdRankRecord("E3", "worker-7", "d_sleep", 5.8, 310, 400, "3680.818..3680.919"), 5.8),
		}
		agg := n2FindMerged(t, TraceCausalProjectionFromObservationRecords(records).OnChainCauses, 3)
		if !agg.MergedCrossWindowMax {
			t.Fatalf("premise: cross-window maximum: %+v", agg)
		}
		splitAssert(t, "max", *agg, 0, 0, TraceMergedStateSplitNotDerivable, 0)
	})
	t.Run("same_segment_mirror", func(t *testing.T) {
		nodes := []TraceCausalProjectionNode{splitSeat("a", 5, 5, 0), splitSeat("b", 4, 4, 0)}
		nodes[0].StartTs, nodes[0].EndTs = 1.0, 1.5
		nodes[1].StartTs, nodes[1].EndTs = 1.1, 1.5
		merged := traceCausalProjectionMergeSameKindMembersLane(nodes, 0, []int{0, 1}, true)
		if !merged.MergedSameSegmentMirror {
			t.Fatalf("premise: mirror caliber: %+v", merged)
		}
		splitAssert(t, "mirror", merged, 0, 0, TraceMergedStateSplitNotDerivable, 0)
	})
	t.Run("union_without_member_split", func(t *testing.T) {
		const big, small = "3680.569..3682.819", "3680.800..3681.001"
		records := []ObservationRecord{
			n2Record("E1", "binder:8815_1-6581", "runnable", 104.127, 3680.6909, 3680.8192, 117231, 140719, big),
			n2Record("E2", "binder:8815_1-6581", "runnable", 50.057, 3680.9000, 3680.9800, 141000, 152000, big),
			n2Record("E3", "binder:8815_1-6581", "runnable", 15.206, 3680.7995, 3680.8192, 136600, 140719, small),
		}
		agg := n2FindMerged(t, TraceCausalProjectionFromObservationRecords(records).OnChainCauses, 3)
		splitAssert(t, "union without split", *agg, 0, 0, "", 0)
	})
}

// The state-ruler merge sums the account members through the same body; a
// wakeup_chain seat inside that account is evidence and adds nothing to the
// split either.
func TestHMC378StateRulerMergeSplitIsTheAccountMembersSum(t *testing.T) {
	dio := func(rank int, source string, ms float64) ObservationRecord {
		record := r12RankRecord(rank, source, ms, 100, 100, "f1")
		record.Object = "d_state_or_io_wait"
		for i, note := range record.RichNotes {
			if note == "type=runnable_wait" {
				record.RichNotes[i] = "type=d_state_or_io_wait"
			}
			if note == "dominant_state=runnable" {
				record.RichNotes[i] = "dominant_state=d_sleep"
			}
		}
		record.RichNotes = append(record.RichNotes, fmt.Sprintf("d_state=%.3f", ms), "io_wait=0.000")
		return record
	}
	out := traceCausalProjectionAggregateSameKind(r12Nodes(dio(2, "window_stats", 6), dio(3, "wakeup_chain", 4), dio(8, "window_stats", 1)))
	if len(out) != 1 || out[0].MergedCount != 2 || !r12Near(out[0].ImpactMS, 7) {
		t.Fatalf("premise: the census account of 7.000 ms with the wakeup_chain seat as evidence: %+v", out)
	}
	splitAssert(t, "state ruler", out[0], 7, 0, "", 0)
}

// A member that is itself a merged row brings its own split statement: a
// not-derivable member never leaves the outer row silent, and a partial one
// keeps the outer row partial.
func TestHMC378NestedMergedRowsCarryTheirSplitStatement(t *testing.T) {
	notDerivable := splitSeat("u", 6, 0, 0)
	notDerivable.MergedCount, notDerivable.MergedIntervalUnion = 3, true
	notDerivable.MergedStateSplitBasis = TraceMergedStateSplitNotDerivable
	t.Run("not_derivable_member_without_other_split", func(t *testing.T) {
		merged := traceCausalProjectionMergeSameKindMembers([]TraceCausalProjectionNode{notDerivable, splitSeat("b", 2, 0, 0)}, 0, []int{0, 1})
		splitAssert(t, "outer", merged, 0, 0, TraceMergedStateSplitNotDerivable, 0)
	})
	t.Run("not_derivable_member_beside_a_split_member", func(t *testing.T) {
		merged := traceCausalProjectionMergeSameKindMembers([]TraceCausalProjectionNode{splitSeat("b", 2, 2, 0), notDerivable}, 0, []int{0, 1})
		splitAssert(t, "outer", merged, 2, 0, TraceMergedStateSplitMemberSumPartial, 1)
	})
	t.Run("partial_member", func(t *testing.T) {
		partial := splitSeat("p", 5, 5, 0)
		partial.MergedCount, partial.MergedStateSplitBasis, partial.MergedStateSplitMembers = 3, TraceMergedStateSplitMemberSumPartial, 2
		merged := traceCausalProjectionMergeSameKindMembers([]TraceCausalProjectionNode{splitSeat("b", 2, 2, 0), partial}, 0, []int{0, 1})
		splitAssert(t, "outer", merged, 7, 0, TraceMergedStateSplitMemberSumPartial, 2)
	})
	t.Run("plain_member", func(t *testing.T) {
		inner := traceCausalProjectionMergeSameKindMembers([]TraceCausalProjectionNode{splitSeat("a", 3, 3, 0), splitSeat("b", 2, 2, 0)}, 0, []int{0, 1})
		merged := traceCausalProjectionMergeSameKindMembers([]TraceCausalProjectionNode{splitSeat("c", 1, 0, 1), inner}, 0, []int{0, 1})
		splitAssert(t, "outer", merged, 5, 1, "", 0)
	})
	t.Run("a_seed_qualifier_never_survives", func(t *testing.T) {
		seed := splitSeat("p", 5, 0, 0)
		seed.MergedCount, seed.MergedStateSplitBasis, seed.MergedStateSplitMembers = 3, TraceMergedStateSplitMemberSumPartial, 2
		seed.DStateSplitMS = 5
		merged := traceCausalProjectionMergeSameKindMembers([]TraceCausalProjectionNode{seed, splitSeat("b", 2, 2, 0)}, 0, []int{0, 1})
		if merged.MergedStateSplitMembers != 2 || merged.MergedStateSplitBasis != TraceMergedStateSplitMemberSumPartial {
			t.Fatalf("premise: partial: %+v", merged)
		}
		clean := traceCausalProjectionMergeSameKindMembers([]TraceCausalProjectionNode{seed, splitSeat("b", 2, 0, 0)}, 0, []int{0, 1})
		// The seed's qualifier counts its own members (2); at this level one
		// member of two published a split.
		splitAssert(t, "outer", clean, 5, 0, TraceMergedStateSplitMemberSumPartial, 1)
	})
}
