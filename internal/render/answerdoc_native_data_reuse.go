package render

import (
	"sort"

	"github.com/hanchaoqun/codrax/internal/types"
)

type nativeMeasurementDataPlacement struct {
	number      int
	reference   bool
	detailNotes []string
	queryStart  int
	queryCount  int
}

// Plan whole displayed bodies, not textual matches. Only an authenticated
// system-owned table may use an earlier complete native table; model-owned
// blocks, summaries, graphs and partial selections are never suppressed.
// Original document/receipts stay untouched and each query keeps its notes.
func answerDocumentNativeDataReuse(doc *types.AnswerDocumentV2) map[int]nativeMeasurementDataPlacement {
	out := map[int]nativeMeasurementDataPlacement{}
	first := map[string]int{}
	groups := map[int][]int{}
	for index, block := range doc.Blocks {
		if block.Kind != types.BlockTable || block.RuntimeMeasurement == nil || !block.RuntimeMeasurement.IsBound() || block.RuntimeMeasurement.EventSelection != nil {
			continue
		}
		// Only adjacent model-owned tables are guaranteed to appear
		// together on the primary surface. Never depend on a supplement.
		if index > 0 && !doc.HideFrameIntakeReview && block.SystemGeneratedKind == types.AnswerSystemGeneratedBlockUnknown &&
			block.RuntimeMeasurement.View == types.RuntimeMeasurementDistribution {
			prev := doc.Blocks[index-1]
			if prev.Kind == types.BlockTable && prev.RuntimeComparison == nil && prev.SystemGeneratedKind == types.AnswerSystemGeneratedBlockUnknown &&
				prev.RuntimeMeasurement.IsBound() && prev.RuntimeMeasurement.EventSelection == nil {
				if notes, ok := block.RuntimeMeasurement.BoundTable.DistributionNotesAfter(*prev.RuntimeMeasurement.BoundTable); ok {
					out[index] = nativeMeasurementDataPlacement{detailNotes: notes}
				}
			}
		}
		key := block.RuntimeMeasurement.BoundTable.NativeDisplayDataKey()
		if key == "" {
			continue
		}
		prior, found := first[key]
		if !found {
			first[key] = index
		} else if block.SystemGeneratedKind == types.AnswerSystemGeneratedNativeFacts {
			groups[prior] = append(groups[prior], index)
		}
	}
	indices := make([]int, 0, len(groups))
	for index := range groups {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	// Whole-body references take precedence: always leave the full notes
	// on a numbered table, even if it could share individual details.
	for i, index := range indices {
		out[index] = nativeMeasurementDataPlacement{number: i + 1}
		for _, duplicate := range groups[index] {
			out[duplicate] = nativeMeasurementDataPlacement{number: i + 1, reference: true}
		}
	}
	if !doc.HideFrameIntakeReview && doc.VerifiedTraceComparison == nil && doc.VerifiedFrameJoint == nil {
		shareAdjacentQueryNotes(doc.Blocks, out)
	}
	return out
}

// Each reference must resolve directly to the first complete table in a
// contiguous same-role run, never to another reference or a supplement.
// Omitted roles are visible too, but never promoted to principal.
func shareAdjacentQueryNotes(blocks []types.AnswerBlock, out map[int]nativeMeasurementDataPlacement) {
	var first *types.RuntimeMeasurementTable
	for index, block := range blocks {
		r := block.RuntimeMeasurement
		_, placed := out[index]
		if placed || block.Kind != types.BlockTable || (block.SurfaceRole != "" && block.SurfaceRole != types.SurfacePrincipal) ||
			block.SystemGeneratedKind != types.AnswerSystemGeneratedBlockUnknown || block.RuntimeComparison != nil ||
			r == nil || r.BoundTable == nil || r.BoundTable.SharedQueryNotes == nil ||
			r.EventSelection != nil || !r.IsBound() ||
			r.BoundTable.MemberSet != nil && !r.BoundTable.MemberSet.Complete {
			first = nil
			continue
		}
		table := r.BoundTable
		if first != nil && blocks[index-1].SurfaceRole == block.SurfaceRole {
			if start, count, ok := table.SharedQueryNoteRangeAfter(*first); ok {
				out[index] = nativeMeasurementDataPlacement{queryStart: start, queryCount: count}
				continue
			}
		}
		first = table
	}
}
