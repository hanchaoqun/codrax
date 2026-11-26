package types

import "math"

// The closed values of TraceCausalProjectionNode.MergedStateSplitBasis.
const (
	// TraceMergedStateSplitMemberSumPartial: the split is the members' Σ, but
	// not every member broke down its own value, so the split covers only
	// part of the row's value.
	TraceMergedStateSplitMemberSumPartial = "member_sum_partial"
	// TraceMergedStateSplitNotDerivable: the row's value is not a member sum,
	// so no member split adds up to it and none is given.
	TraceMergedStateSplitNotDerivable = "not_derivable"
)

// traceCausalProjectionMergedStateSplit decides a ×N merged row's D-state /
// IO-wait split from its members, after the merge body has decided the row's
// value. The merged row is a copy of one member, so without this decision it
// would print that member's split under the members' value.
//
// In order:
//  1. covered: one member is the complete census of the others; the row is
//     that member (the merge seeds on it) and its own split stands.
//  2. The value is not a member sum (cross-window union, same-segment mirror,
//     cross-window maximum): no member split adds up to it, so the row has
//     none and, when a member published one, says it is not derivable.
//  3. A Σ value with no member split: nothing to give.
//  4. A Σ value whose members each break down their own value within the
//     same-value tie (a valueless member without a split does too): the split
//     is their Σ and adds up to the row's value.
//  5. Any other Σ value: the members' Σ is kept, marked partial with the count
//     of members that published a split.
//
// Rule 1 comes first because the cover publishes its value through the union
// caliber. A member that is itself a merged row brings its own statement: a
// partial member is never a complete breakdown and a not-derivable member
// keeps the outer row from going silent. Only the D-state and IO-wait fields
// and their presence bits are decided here; the other state fields are not.
func traceCausalProjectionMergedStateSplit(aggregate *TraceCausalProjectionNode, nodes []TraceCausalProjectionNode, members []int, covered bool) {
	if covered {
		// The cover is an unmerged census row (traceCausalProjectionCompleteStateCover),
		// so it carries no qualifier of its own.
		return
	}
	const splitBits = traceStateOccupancyDState | traceStateOccupancyIOWait
	var dState, ioWait float64
	var bits uint8
	published, complete, notDerivableMember := 0, true, false
	for _, idx := range members {
		member := nodes[idx]
		split := member.DStateSplitMS + member.IOWaitSplitMS
		if split > 0 {
			published++
		}
		if member.MergedStateSplitBasis == TraceMergedStateSplitNotDerivable {
			notDerivableMember = true
		}
		dState += member.DStateSplitMS
		ioWait += member.IOWaitSplitMS
		bits |= member.StateOccupancyPresence & splitBits
		if member.MergedStateSplitBasis != "" ||
			!(math.Abs(split-traceCausalProjectionDisplayValue(member)) < TraceCausalProjectionSameValueTieMS) {
			complete = false
		}
	}
	aggregate.DStateSplitMS, aggregate.IOWaitSplitMS = 0, 0
	aggregate.StateOccupancyPresence &^= splitBits
	basis, withSplit := "", 0
	switch {
	case aggregate.MergedIntervalUnion || aggregate.MergedSameSegmentMirror || aggregate.MergedCrossWindowMax:
		if published > 0 || notDerivableMember {
			basis = TraceMergedStateSplitNotDerivable
		}
	case published == 0:
		if notDerivableMember {
			basis = TraceMergedStateSplitNotDerivable
		}
	default:
		aggregate.DStateSplitMS, aggregate.IOWaitSplitMS = dState, ioWait
		aggregate.StateOccupancyPresence |= bits
		if !complete {
			basis, withSplit = TraceMergedStateSplitMemberSumPartial, published
		}
	}
	// The seed's own qualifier never speaks for the merged row.
	aggregate.MergedStateSplitBasis, aggregate.MergedStateSplitMembers = basis, withSplit
}
