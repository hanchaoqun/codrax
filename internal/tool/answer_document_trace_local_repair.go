package tool

import (
	"encoding/json"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// repairTraceAnswerPresentation uses the same producer-owned edge leases as
// model patches. Only an exact unsupported call arrow can be removed here.
// A required diagram and every unlisted edge stay model-owned.
func repairTraceAnswerPresentation(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext, hints []emitFixHint) (summaries, edges int) {
	if view.Family != types.QFRootCauseTrace {
		return 0, 0
	}
	if viewRequiresSingleSummaryBlock(view) {
		lead := 0
		for _, block := range doc.Blocks {
			if block.Kind == types.BlockSummary && strings.TrimSpace(block.Title) == "" {
				lead++
			}
		}
		if lead == 1 {
			for i := range doc.Blocks {
				block := &doc.Blocks[i]
				if block.Kind == types.BlockSummary && strings.TrimSpace(block.Title) != "" &&
					len(block.FacetIDs) == 0 && block.TraceCausalClaimCaliber == "" {
					block.Kind = types.BlockSection
					summaries++
				}
			}
		}
	}
	// The prepared single-frame workflow has independent measured evidence
	// behind its answer. Other Trace workflows still use the graph repair gate.
	if _, prepared := ctx.AttachedLogCatalog.PreparedFrameFact(); !prepared || !ctx.AttachedTraceMaterial.SinglePhysicalSource() {
		return summaries, 0
	}
	if view.DiagramPlan != nil && view.DiagramPlan.Required {
		return summaries, 0
	}
	for _, req := range view.RequiredBlocks {
		if req.Kind == types.BlockDiagram && req.Required {
			return summaries, 0
		}
	}
	var failures []types.AnswerDiagramRelationRepairFailure
	seen := map[string]bool{}
	for _, hint := range hints {
		if hint.DiagramRelationRepairDeltaJSON == "" {
			continue
		}
		var delta types.AnswerDiagramRelationRepairDelta
		if json.Unmarshal([]byte(hint.DiagramRelationRepairDeltaJSON), &delta) != nil || !delta.PreserveUnlistedEdges {
			continue
		}
		for _, failure := range delta.Failures {
			if failure.Issue == diagramCallEdgeIssueMissingAnchor &&
				types.AnswerDiagramRelationRepairFailureEffectiveRelation(failure) == types.DiagramRelCall &&
				failure.TargetCarrier == types.AnswerDiagramRelationRepairCarrierVisibleBodyEdge &&
				failure.BodyOccurrence > 0 && failure.AllowsAction("remove") && !seen[failure.FailureRef] {
				failures = append(failures, failure)
				seen[failure.FailureRef] = true
			}
		}
	}
	lease := types.NewAnswerDiagramRelationRepairLease(doc, failures, nil)
	if lease == nil {
		return summaries, 0
	}
	edits := make([]emitAnswerDiagramEdgeEdit, 0, len(lease.Failures))
	for _, failure := range lease.Failures {
		edits = append(edits, emitAnswerDiagramEdgeEdit{Action: "remove", FailureRef: failure.FailureRef})
	}
	var patch types.AnswerDocumentV2Patch
	if err := applyModelAuthoredDiagramAtomicEdits(doc, &patch, edits, nil, lease); err != nil {
		return summaries, 0
	}
	for _, block := range patch.ReplaceBlocks {
		for i := range doc.Blocks {
			if doc.Blocks[i].ID == block.ID {
				doc.Blocks[i] = block
				break
			}
		}
	}
	return summaries, len(edits)
}
