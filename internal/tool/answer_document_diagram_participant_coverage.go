package tool

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/mermaidcompat"
	"github.com/hanchaoqun/codrax/internal/stageauthority"
	"github.com/hanchaoqun/codrax/internal/types"
)

type DiagramParticipantCoverageIssue string

const (
	DiagramParticipantCoverageMissingBoundary    DiagramParticipantCoverageIssue = "missing_unproven_boundary"
	DiagramParticipantCoverageStaleBoundary      DiagramParticipantCoverageIssue = "stale_boundary_for_connected_participant"
	DiagramParticipantCoverageNodeMissing        DiagramParticipantCoverageIssue = "boundary_participant_not_visible"
	DiagramParticipantCoverageUnknownBoundary    DiagramParticipantCoverageIssue = "unknown_or_context_only_boundary"
	DiagramParticipantCoverageDuplicate          DiagramParticipantCoverageIssue = "duplicate_unproven_boundary"
	DiagramParticipantCoverageTypedEdgeMissing   DiagramParticipantCoverageIssue = "available_typed_incident_edge_not_rendered"
	DiagramParticipantCoverageIdentityMissing    DiagramParticipantCoverageIssue = "required_participant_identity_not_visible"
	DiagramParticipantCoverageBoundaryConnected  DiagramParticipantCoverageIssue = "unproven_boundary_has_visible_incident_edge"
	DiagramParticipantCoverageEndpointRetargeted DiagramParticipantCoverageIssue = "participant_visible_on_nonincident_endpoint"
	DiagramParticipantCoverageComponentSplit     DiagramParticipantCoverageIssue = "typed_requested_component_not_connected"

	diagramParticipantComponentJoinEndpointMappingIssue = types.AnswerDiagramRelationRepairIssueParticipantComponentJoinEndpointMapping
	diagramParticipantEndpointMappingIssue              = types.AnswerDiagramRelationRepairIssueParticipantEndpointMapping
)

// DiagramParticipantCoverageMismatch is derived only from the analyzer's
// typed participant slate, model-authored boundary rows, parsed Mermaid
// identities/edges, and typed relation anchors. No request or answer prose is
// read as authority.
type DiagramParticipantCoverageMismatch struct {
	BlockID     string
	Participant string
	Issue       DiagramParticipantCoverageIssue
}

type diagramParticipantRepairDelta struct {
	Version           int                                     `json:"version"`
	Mismatches        []diagramParticipantRepairDeltaMismatch `json:"mismatches"`
	Actions           string                                  `json:"actions,omitempty"`
	Candidates        string                                  `json:"candidates,omitempty"`
	EndpointConflicts string                                  `json:"endpoint_conflicts,omitempty"`
}

type diagramParticipantRepairDeltaMismatch struct {
	BlockID     string                          `json:"block_id,omitempty"`
	Participant string                          `json:"participant"`
	Issue       DiagramParticipantCoverageIssue `json:"issue"`
}

// diagramParticipantTypedIncidentCandidate is an already-grounded relation
// row plus the one requested-participant endpoint it may display. Keeping the
// typed value separate from its retry-string rendering lets the component
// gate select an executable join frontier without parsing its own prose.
type diagramParticipantTypedIncidentCandidate struct {
	participant             string
	relation                types.DiagramRelationKind
	anchor                  types.AnchorKind
	from                    string
	to                      string
	location                string
	participantEndpointSide string
	stageAuthority          bool
	directParticipantPair   bool
	visibleLabel            string
	// localOnly keeps an independently grounded operation visible without
	// allowing it to close the requested multi-participant relation.  The
	// candidate is authoring input only; the existing participant boundary and
	// connectivity gates remain authoritative.
	localOnly bool
}

// diagramParticipantEndpointCarrierAuthority is the narrow display-side
// permission carried by one request-scoped typed incident candidate. It does
// not authorize the relation: the ordinary relation/evidence gate still
// validates relation/from/to below. It only records that the candidate
// provider explicitly told the model to display the requested participant on
// one endpoint while retaining the technical identity in the edge anchor.
type diagramParticipantEndpointCarrierAuthority struct {
	participant string
	relation    types.DiagramRelationKind
	from        string
	to          string
	side        string
}

// diagramParticipantEndpointCarrierAuthorities derives display permissions
// from the same typed provider used by participant coverage and repair
// guidance. RequestModel participant identities are typed planning input, not
// relation evidence, so these rows can never mint an edge or satisfy relation
// authority on their own. A local-only candidate may still carry its exact
// participant on the provider-declared display side: the ordinary relation
// gate independently proves its technical tuple, while participant coverage
// continues to exclude local-only rows from requested-relation closure and
// retains the unproven boundary. Excluding it here would let an addition_ref
// authorize a visible carrier that the post-emit identity gate then rejects.
func diagramParticipantEndpointCarrierAuthorities(
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
) []diagramParticipantEndpointCarrierAuthority {
	obligations, allSurfaces := diagramParticipantCandidateObligations(rm)
	if len(obligations) == 0 {
		return nil
	}
	relationScope := buildFlowParticipantRelationScope(rm, obligations, allSurfaces, evidence, stagePrecedence)
	limit := len(diagramRequestedRelationEvidenceForRequest(evidence, rm)) + len(stagePrecedence) + 1
	out := make([]diagramParticipantEndpointCarrierAuthority, 0, len(obligations))
	seen := make(map[string]bool)
	for i, obligation := range obligations {
		candidates := diagramParticipantTypedIncidentCandidateValuesWithScope(
			rm, obligation, evidence, stagePrecedence, limit,
			obligations, allSurfaces, i, relationScope,
		)
		for _, candidate := range candidates {
			if !candidate.relation.IsValid() ||
				strings.TrimSpace(candidate.participant) == "" ||
				strings.TrimSpace(candidate.from) == "" || strings.TrimSpace(candidate.to) == "" {
				continue
			}
			row := diagramParticipantEndpointCarrierAuthority{
				participant: strings.TrimSpace(candidate.participant),
				relation:    candidate.relation,
				from:        strings.TrimSpace(candidate.from), to: strings.TrimSpace(candidate.to),
				side: strings.TrimSpace(candidate.participantEndpointSide),
			}
			key := strings.ToLower(strings.Join([]string{
				row.participant, string(row.relation), row.from, row.to, row.side,
			}, "\x00"))
			if !seen[key] {
				seen[key] = true
				out = append(out, row)
			}
		}
	}
	return out
}

func diagramParticipantEndpointCarrierAuthorizes(
	authorities []diagramParticipantEndpointCarrierAuthority,
	anchor types.DiagramEdgeAnchor,
	side string,
	visibleNode string,
	visibleIdentity string,
	labels map[string]string,
) bool {
	visibleNode = strings.TrimSpace(visibleNode)
	visibleIdentity = strings.TrimSpace(visibleIdentity)
	if visibleNode == "" || !anchor.HasEndpointIdentityPair() {
		return false
	}
	for _, authority := range authorities {
		if authority.relation != diagramAnchorRelation(anchor) ||
			!types.AnswerCodeIdentitySurfacesEquivalent(authority.from, anchor.FromIdentity) ||
			!types.AnswerCodeIdentitySurfacesEquivalent(authority.to, anchor.ToIdentity) {
			continue
		}
		if authority.side != side && authority.side != "from_or_to" {
			continue
		}
		// The participant contract deliberately separates the reader-facing
		// component carrier from the exact technical endpoint retained in the
		// anchor. A node such as Mutable["Mutable<br/>*MutableState"] may have
		// one uniquely citable type identity (*MutableState), while the same
		// request-scoped typed candidate explicitly permits the exact Mutable
		// participant node to display bus.Mutable.Objective. Requiring the
		// generic resolver's one citable identity to equal the participant here
		// contradicts that candidate. Accept only the exact participant node ID
		// or one exact participant identity in its parsed label; business aliases,
		// nearby owners, messages, request prose, and arbitrary labels cannot
		// create this permission.
		if strings.EqualFold(authority.participant, visibleIdentity) ||
			diagramParticipantEndpointExplicitlyDisplaysIdentity(
				[]string{authority.participant}, visibleNode, labels,
			) {
			return true
		}
	}
	return false
}

func preCheckDiagramParticipantCoverage(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) []emitFixHint {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.AnalysisIR == nil {
		return nil
	}
	original := doc
	doc = diagramModelAuthoredRelationDocument(doc)
	// Keep the first emit-time gate and the later orchestrator contract on one
	// evidence provider. In particular, BusContext.EvidenceItems may contain
	// lossless deterministic relation rows that are intentionally wider than
	// Mutable.EmittedEvidence/TurnA prompt caps. Letting only the later gate see
	// that pool creates an impossible contract where one unproven boundary is
	// required here and rejected after persistence.
	evidence := DiagramEvidenceForValidation(pctx.ctx, doc, view, pctx.evidenceItems())
	evidence = preEmitEvidenceWithExactTypedDiagramRelations(doc, pctx.ctx, evidence)
	mismatches := DiagramParticipantCoverageMismatchesWithRuntimeContext(
		pctx.ctx, doc, view, evidence,
	)
	if len(mismatches) == 0 {
		bindNativeDiagramCoverage(original, pctx.ctx)
		return nil
	}
	parts := make([]string, 0, len(mismatches))
	for _, mismatch := range mismatches {
		parts = append(parts, "participant="+strings.TrimSpace(mismatch.Participant)+" issue="+string(mismatch.Issue))
	}
	candidates := diagramParticipantCoverageCandidateGuidance(
		doc,
		pctx.ctx.AnalysisIR.RequestModel,
		mismatches,
		evidence,
		diagramVerifiedReadModeStagePrecedence(pctx.ctx, view),
		diagramExistingSourceBinding{evidence: evidence, required: view.RequiredMechanismAnchors},
	)
	actions := diagramParticipantCoverageRepairActions(mismatches)
	endpointConflicts, endpointConflictDelta := diagramParticipantEndpointConflictRepair(
		doc,
		pctx.ctx.AnalysisIR.RequestModel,
		mismatches,
		evidence,
	)
	compactDelta := diagramParticipantRepairDeltaJSON(
		doc, pctx.ctx.AnalysisIR.RequestModel, mismatches, evidence,
		diagramVerifiedReadModeStagePrecedence(pctx.ctx, view), actions, endpointConflicts,
		diagramExistingSourceBinding{evidence: evidence, required: view.RequiredMechanismAnchors},
	)
	participantAdditionDelta := diagramParticipantRepairAdditionDeltaJSON(
		doc, pctx.ctx, mismatches, evidence,
		diagramVerifiedReadModeStagePrecedence(pctx.ctx, view),
	)
	participantRelationDelta := types.MergeAnswerDiagramRelationRepairDeltaJSON([]string{
		participantAdditionDelta,
		endpointConflictDelta,
	})
	// This precheck runs only after the document has already parsed into the
	// block-level ParticipantBoundaries field. Do not prepend a generic JSON
	// placement warning here: doing so falsely tells a model with valid JSON to
	// move a correctly placed field and hides the actual typed coverage issue.
	// Schema/decoder failures own malformed-placement teaching; this lane names
	// only the participant mismatch it actually observed.
	expected := "Typed participant coverage mismatch: " + strings.Join(parts, "; ") + ". For every typed incident_required participant with an available request-scoped evidence-backed relation, render one matching typed visible incident edge authored from that relation; do not replace that request-scoped evidence with an unproven boundary. A local operation that merely touches a participant is an independent fact: when the typed request-scope authority says the complete requested relation is unproved, that local operation may coexist with the participant's unproven requested-relation boundary and does not eliminate it. The requested participant identity must itself remain present as the exact Mermaid endpoint node id or as a visible node/subgraph/group label; an internal operation endpoint that is merely owned by or statically bound to that participant does not replace the business/component identity. A stable exact participant node id may carry a concise business-facing visible label when the proved edge terminates on that same node id and edge_anchors preserve the exact technical endpoint identities. The candidate map publishes participant_endpoint_side=from|to|from_or_to plus participant_node_id and participant_node_side. When existing_visible_participant_endpoint_ids publishes one or more exact IDs, choose and reuse one of those already-authored node/subgraph IDs on the candidate-declared side instead of creating a second node for the same participant; otherwise participant_node_id is the exact fallback identity. Keep the candidate's technical from_identity/to_identity unchanged in edge_anchor_identity_fields. A different requested participant may appear on the opposite visible endpoint only when that opposite typed endpoint is independently incident to it; anchor metadata does not license retargeting the reader-visible endpoint to another component. technical_endpoint_identity_stays_in_edge_anchor=true means the broader reader-facing participant node replaces that side only in diagram.body and edge_anchors[].from_node/to_node, never in from_identity/to_identity. visible_arrow_label is safe reader wording for the immutable relation_kind; use it instead of displaying the raw relation enum. Do not draw the technical method as a separate endpoint and then add an unanchored bridge edge to the participant. Alternatively, place the exact technical endpoint inside that participant's visible group. When the requested directed relation is unproved, retain exactly one {participant:<typed identity>,status:\"unproven\"} row. That boundary forbids using an unproved directed edge as the requested relation; it does not forbid an independently proved local technical edge, exact local endpoint, or no-arrow containment/grouping. For a bounded participant, make the exact typed identity the Mermaid node id or the first visible node label, including a visible subgraph/group label; a short node id whose typed identity appears only in a secondary parenthetical or later multiline label is not that primary identity. Omit participant_boundaries or emit [] when all required participants have the requested typed incidence. Remove stale, unknown, context_only, or already-covered boundary rows. The system does not create or choose an edge."
	if endpointConflicts != "" {
		expected = "Resolve these exact endpoint-ID/label collisions first. Preserve each existing visible edge, canonical from_identity/to_identity, relation_kind, and direction. Choose one fresh non-participant Mermaid node ID for the technical endpoint; change only that side of the visible body edge and the matching edge_anchor from_node/to_node field. If that endpoint's visible label also equals the unproven participant, relabel the same technical node with concise technical wording derived from the already-published exact from_identity/to_identity; do not alter those anchor identities. Keep the exact participant separate from that directed edge and retain its unproven boundary; an independently grounded, already-authored no-arrow subgraph/grouping remains valid and must not be flattened or removed. The system is identifying an already model-authored unique edge/anchor pair and its parsed visible label, not creating or selecting a relation or choosing replacement wording: " + endpointConflicts + ". " + expected
	}
	if actions != "" {
		expected += ". Typed repair actions (apply only the row for each failed participant; these actions preserve model ownership of the visible diagram): " + actions
	}
	expected += " " + runtimeDiagramUnmappedParticipantTeaching(runtimeDiagramRelationsForContext(pctx.ctx), &pctx.ctx.AnalysisIR.RequestModel)
	if candidates != "" {
		expected += ". Existing typed candidate map (choose only the relevant candidate edges needed for the failed participant or its typed join frontier; this list is not a requirement to render every candidate and does not create an edge). Each candidate's edge_anchor_identity_fields are the exact schema fields to copy alongside model-authored from_node/to_node IDs; never replace those exact identities with the broader participant name: " + candidates
	}
	// A requested participant bound to a published runtime row needs one named
	// row and one operation, not the general participant guidance above.
	if endpointConflicts == "" && candidates == "" {
		if compact := diagramParticipantRuntimeCompactRepair(doc, mismatches, runtimeDiagramRelationsForContext(pctx.ctx), participantRelationDelta); compact != "" {
			expected = "Typed participant coverage mismatch: " + strings.Join(parts, "; ") + ". " + compact
			// The correction above names the one operation. The general
			// action rows describe a visible-label repair that publishes no
			// local operation for this case, so they are not repeated.
			compactDelta = diagramParticipantRepairDeltaJSON(
				doc, pctx.ctx.AnalysisIR.RequestModel, mismatches, evidence,
				diagramVerifiedReadModeStagePrecedence(pctx.ctx, view), "", endpointConflicts,
				diagramExistingSourceBinding{evidence: evidence, required: view.RequiredMechanismAnchors},
			)
		}
	}
	return []emitFixHint{{
		Field:                             "blocks[kind=diagram].participant_boundaries AND blocks[kind=diagram].diagram.body",
		HardSignal:                        preEmitHardSignalTypedDiagramParticipantCoverage,
		OffendingBlockKinds:               []types.AnswerBlockKind{types.BlockDiagram},
		ExpectedShape:                     expected,
		Reason:                            "the typed participant slate is precise completeness authority for participant presence, but never relation evidence; an explicit typed boundary preserves honesty when exploration did not prove an incident relation.",
		DiagramParticipantRepairDeltaJSON: compactDelta,
		DiagramRelationRepairDeltaJSON:    participantRelationDelta,
	}}
}

// diagramParticipantRepairAdditionDeltaJSON gives a participant-only retry an
// executable, current-generation addition capability for the same precise
// typed candidates named by its coverage delta. It does not choose a candidate
// or author visible endpoints/wording. When the target diagram is ambiguous or
// no exact candidate exists, it emits no lease metadata and the repair stays
// on its honest boundary-only lane.
func diagramParticipantRepairAdditionDeltaJSON(
	doc *types.AnswerDocumentV2,
	ctx *types.BusContext,
	mismatches []DiagramParticipantCoverageMismatch,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
) string {
	if doc == nil || ctx == nil || ctx.AnalysisIR == nil || len(mismatches) == 0 {
		return ""
	}
	rm := ctx.AnalysisIR.RequestModel
	// A requested participant bound to a published runtime row has the same
	// exact addition candidate whether or not its identity is already
	// visible. For targeting only, treat that mismatch like a missing typed
	// edge; candidate selection below still reads the original issues.
	targeting := append([]DiagramParticipantCoverageMismatch(nil), mismatches...)
	if runtimeRows := runtimeDiagramRelationsForContext(ctx); len(runtimeRows) > 0 {
		for i, mismatch := range targeting {
			if mismatch.Issue == DiagramParticipantCoverageIdentityMissing &&
				len(diagramParticipantMissingRuntimeRelations(runtimeRows, []DiagramParticipantCoverageMismatch{mismatch}, rm)) > 0 {
				targeting[i].Issue = DiagramParticipantCoverageTypedEdgeMissing
			}
		}
	}
	blockIDs := diagramParticipantRepairAdditionTargetBlockIDs(doc, targeting)
	if len(blockIDs) == 0 {
		return ""
	}
	if rm.DiagramHint == nil {
		return ""
	}

	failed := make(map[string]bool)
	componentSplit := false
	for _, mismatch := range mismatches {
		switch mismatch.Issue {
		case DiagramParticipantCoverageTypedEdgeMissing:
			if participant := strings.ToLower(strings.TrimSpace(mismatch.Participant)); participant != "" {
				failed[participant] = true
			}
		case DiagramParticipantCoverageComponentSplit:
			componentSplit = true
		}
	}
	var typed []diagramParticipantTypedIncidentCandidate
	if componentSplit {
		binding := diagramExistingSourceBinding{evidence: evidence}
		if view := types.BuildAnswerSemanticViewForBusContext(ctx); view != nil {
			binding.required = view.RequiredMechanismAnchors
		}
		typed = diagramParticipantTypedJoinCandidates(doc, rm, evidence, stagePrecedence, 4, binding)
	} else if len(failed) > 0 {
		obligations, allSurfaces := diagramParticipantCandidateObligations(rm)
		relationScope := buildFlowParticipantRelationScope(rm, obligations, allSurfaces, evidence, stagePrecedence)
		for i, obligation := range obligations {
			if !failed[strings.ToLower(strings.TrimSpace(obligation.Identity))] {
				continue
			}
			typed = append(typed, diagramParticipantTypedIncidentCandidateValuesWithScope(
				rm, obligation, evidence, stagePrecedence, 1,
				obligations, allSurfaces, i, relationScope,
			)...)
		}
	}
	allowed := make([]types.AnswerDiagramRelationRepairCandidate, 0, len(typed)*len(blockIDs))
	seen := make(map[string]int)
	for _, candidate := range typed {
		if !candidate.relation.IsValid() || strings.TrimSpace(candidate.from) == "" ||
			strings.TrimSpace(candidate.to) == "" || strings.TrimSpace(candidate.location) == "" {
			continue
		}
		for _, blockID := range blockIDs {
			row := newDiagramRelationRepairCandidate(blockID, candidate)
			bindDiagramRelationRepairCandidateParticipantAndExistingNodeIDs(&row, doc, rm, candidate, evidence)
			key := strings.Join([]string{row.BlockID, string(row.RelationKind), row.FromIdentity, row.ToIdentity}, "\x00")
			if index, exists := seen[key]; exists {
				mergeDiagramRelationRepairCandidateNodeIDs(&allowed[index], row)
				continue
			}
			seen[key] = len(allowed)
			allowed = append(allowed, row)
		}
	}
	allowed = appendRuntimeDiagramRepairCandidates(allowed,
		diagramParticipantMissingRuntimeRelations(runtimeDiagramRelationsForContext(ctx), mismatches, rm), blockIDs, 8)
	if len(allowed) == 0 {
		return ""
	}
	if ctx.Mutable != nil {
		receipts := ctx.Mutable.FinalizerTypedRelationRecipeAnchors()
		receipts = append(receipts, ctx.Mutable.FinalizerTypedRelationSemanticHandoffAnchors()...)
		allowed = diagramRelationRepairAllowedAdditionsWithTypedReceipts(allowed, receipts, doc, 8)
	}
	filtered := allowed[:0]
	anchoredFailures := make([]types.AnswerDiagramRelationRepairFailure, 0, len(allowed))
	for _, candidate := range allowed {
		if diagramParticipantRepairCandidateAlreadyAnchored(doc, candidate) {
			// A component-join tuple can already exist on an exact prior anchor
			// while its model-authored visible endpoint still belongs to the wrong
			// reader component. Re-advertising the tuple as an addition would create
			// a duplicate relation; dropping it altogether leaves the participant
			// hard gate with no executable local escape. Publish only a unique
			// occurrence-bound replacement carrier in that narrow shape. The model
			// still chooses whether to replace it and authors both visible endpoints
			// and the label; the hidden typed tuple remains immutable.
			if componentSplit {
				if failure, ok := diagramParticipantRepairAnchoredJoinReplacementFailure(doc, candidate); ok {
					anchoredFailures = append(anchoredFailures, failure)
				}
			}
			continue
		}
		filtered = append(filtered, candidate)
	}
	allowed = filtered
	if len(anchoredFailures) > 0 {
		anchoredFailures = types.AssignAnswerDiagramRelationRepairFailureRefs(doc, anchoredFailures)
		for _, failure := range anchoredFailures {
			if failure.TargetCarrier != types.AnswerDiagramRelationRepairCarrierPriorAnchor ||
				len(failure.AllowedActions) != 1 ||
				failure.AllowedActions[0] != types.AnswerDiagramRelationRepairActionReplace ||
				strings.TrimSpace(failure.FailureRef) == "" {
				// One ambiguous or over-broad carrier must not turn the whole
				// component retry into a misleading executable contract.
				anchoredFailures = nil
				break
			}
		}
	}
	if len(allowed) == 0 && len(anchoredFailures) == 0 {
		return ""
	}
	raw, err := json.Marshal(types.AnswerDiagramRelationRepairDelta{
		Version:  types.AnswerDiagramRelationRepairDeltaVersion,
		Failures: anchoredFailures, PreserveUnlistedEdges: true,
		AllowedAdditions: allowed,
	})
	if err != nil || len(raw) > types.AnswerDiagramRelationRepairDeltaMaxJSONBytes {
		return ""
	}
	return string(raw)
}

// diagramParticipantRepairAnchoredJoinReplacementFailure binds one exact
// already-authored relation tuple to its unique visible body occurrence. It is
// used only after the typed component-split provider selected this tuple as a
// crossing frontier. Ambiguous blocks, anchors, or body occurrences fail
// closed; labels and message text never participate in the selection.
func diagramParticipantRepairAnchoredJoinReplacementFailure(
	doc *types.AnswerDocumentV2,
	candidate types.AnswerDiagramRelationRepairCandidate,
) (types.AnswerDiagramRelationRepairFailure, bool) {
	if doc == nil || strings.TrimSpace(candidate.BlockID) == "" ||
		!candidate.RelationKind.IsValid() || strings.TrimSpace(candidate.FromIdentity) == "" ||
		strings.TrimSpace(candidate.ToIdentity) == "" {
		return types.AnswerDiagramRelationRepairFailure{}, false
	}
	var selected *types.DiagramEdgeAnchor
	for blockIndex := range doc.Blocks {
		block := &doc.Blocks[blockIndex]
		if strings.TrimSpace(block.ID) != strings.TrimSpace(candidate.BlockID) ||
			block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		for anchorIndex := range block.EdgeAnchors {
			anchor := &block.EdgeAnchors[anchorIndex]
			if anchor.RelationKind != candidate.RelationKind ||
				strings.TrimSpace(anchor.FromIdentity) != strings.TrimSpace(candidate.FromIdentity) ||
				strings.TrimSpace(anchor.ToIdentity) != strings.TrimSpace(candidate.ToIdentity) {
				continue
			}
			if selected != nil {
				return types.AnswerDiagramRelationRepairFailure{}, false
			}
			copy := *anchor
			selected = &copy
		}
	}
	if selected == nil || strings.TrimSpace(selected.FromNode) == "" || strings.TrimSpace(selected.ToNode) == "" {
		return types.AnswerDiagramRelationRepairFailure{}, false
	}
	failure := bindDiagramRelationRepairAnchorBodyCarrier(doc, types.AnswerDiagramRelationRepairFailure{
		BlockID:      strings.TrimSpace(candidate.BlockID),
		Issue:        diagramParticipantComponentJoinEndpointMappingIssue,
		RelationKind: candidate.RelationKind,
		FromNode:     strings.TrimSpace(selected.FromNode), ToNode: strings.TrimSpace(selected.ToNode),
		FromIdentity: strings.TrimSpace(selected.FromIdentity), ToIdentity: strings.TrimSpace(selected.ToIdentity),
	})
	if failure.BodyOccurrence < 1 ||
		!types.AnswerDiagramRelationRepairFailureHasCompleteLocator(failure) {
		return types.AnswerDiagramRelationRepairFailure{}, false
	}
	return failure, true
}

// diagramParticipantRepairCandidateAlreadyAnchored prevents the participant
// retry lane from advertising action=add for a canonical typed tuple that is
// already present in its exact target carrier. Endpoint node ids and visible
// labels remain model-authored and deliberately do not participate.
func diagramParticipantRepairCandidateAlreadyAnchored(
	doc *types.AnswerDocumentV2,
	candidate types.AnswerDiagramRelationRepairCandidate,
) bool {
	if doc == nil || strings.TrimSpace(candidate.BlockID) == "" || !candidate.RelationKind.IsValid() {
		return false
	}
	blockCounts := diagramEvidenceBodyEdgeBlockCounts(doc)
	for blockIndex, block := range doc.Blocks {
		if strings.TrimSpace(block.ID) != strings.TrimSpace(candidate.BlockID) {
			continue
		}
		for _, anchor := range diagramEvidenceEffectiveAnchorsForBlock(doc, blockIndex, blockCounts) {
			if anchor.RelationKind == candidate.RelationKind &&
				strings.TrimSpace(anchor.FromIdentity) == strings.TrimSpace(candidate.FromIdentity) &&
				strings.TrimSpace(anchor.ToIdentity) == strings.TrimSpace(candidate.ToIdentity) {
				return true
			}
		}
	}
	return false
}

func diagramParticipantRepairAdditionTargetBlockIDs(
	doc *types.AnswerDocumentV2,
	mismatches []DiagramParticipantCoverageMismatch,
) []string {
	if doc == nil {
		return nil
	}
	type blockState struct {
		count   int
		diagram bool
	}
	states := make(map[string]blockState)
	allDiagramIDs := make([]string, 0)
	for _, block := range doc.Blocks {
		id := strings.TrimSpace(block.ID)
		if id == "" {
			continue
		}
		state := states[id]
		state.count++
		state.diagram = state.diagram || (block.Kind == types.BlockDiagram && block.Diagram != nil && strings.TrimSpace(block.Diagram.Body) != "")
		states[id] = state
		if block.Kind == types.BlockDiagram && block.Diagram != nil && strings.TrimSpace(block.Diagram.Body) != "" {
			allDiagramIDs = append(allDiagramIDs, id)
		}
	}
	targeted := make(map[string]bool)
	hasUnscoped := false
	for _, mismatch := range mismatches {
		switch mismatch.Issue {
		case DiagramParticipantCoverageTypedEdgeMissing, DiagramParticipantCoverageComponentSplit:
		default:
			continue
		}
		id := strings.TrimSpace(mismatch.BlockID)
		if id == "" {
			hasUnscoped = true
			continue
		}
		targeted[id] = true
	}
	if hasUnscoped {
		if len(allDiagramIDs) != 1 {
			return nil
		}
		targeted[allDiagramIDs[0]] = true
	}
	out := make([]string, 0, len(targeted))
	for id := range targeted {
		state := states[id]
		if state.count != 1 || !state.diagram {
			return nil
		}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func diagramParticipantRepairDeltaJSON(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	mismatches []DiagramParticipantCoverageMismatch,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	actions string,
	endpointConflicts string,
	sourceBindings ...diagramExistingSourceBinding,
) string {
	if len(mismatches) == 0 {
		return ""
	}
	rows := make([]diagramParticipantRepairDeltaMismatch, 0, len(mismatches))
	seen := make(map[string]bool, len(mismatches))
	for _, mismatch := range mismatches {
		participant := strings.TrimSpace(mismatch.Participant)
		if participant == "" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(mismatch.BlockID)) + "\x00" +
			strings.ToLower(participant) + "\x00" + string(mismatch.Issue)
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, diagramParticipantRepairDeltaMismatch{
			BlockID: strings.TrimSpace(mismatch.BlockID), Participant: participant, Issue: mismatch.Issue,
		})
	}
	if len(rows) == 0 {
		return ""
	}
	compactCandidates := diagramParticipantCoverageCompactCandidateGuidance(
		doc, rm, mismatches, evidence, stagePrecedence, sourceBindings...,
	)
	raw, err := json.Marshal(diagramParticipantRepairDelta{
		Version: 1, Mismatches: rows, Actions: strings.TrimSpace(actions),
		Candidates: strings.TrimSpace(compactCandidates), EndpointConflicts: strings.TrimSpace(endpointConflicts),
	})
	if err != nil {
		return ""
	}
	return string(raw)
}

// diagramParticipantEndpointConflictGuidance publishes the exact already
// model-authored edge/anchor tuple behind a boundary-connected mismatch. It
// never chooses a replacement node ID or creates a relation. Guidance is
// emitted only when one body edge and one exact typed anchor uniquely own the
// conflicting participant endpoint; ambiguous pairs retain the generic
// fail-open repair text.
func diagramParticipantEndpointConflictGuidance(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	mismatches []DiagramParticipantCoverageMismatch,
	evidence []types.EvidenceItem,
) string {
	guidance, _ := diagramParticipantEndpointConflictRepair(doc, rm, mismatches, evidence)
	return guidance
}

// diagramParticipantEndpointConflictRepair preserves the human-readable
// collision tuple and additionally publishes one opaque replace-only selector
// when that tuple owns exactly one live prior anchor and visible body
// occurrence. The selector carries no replacement endpoint, label, relation,
// direction, or conclusion: the model authors presentation while the executor
// restores the immutable typed relation tuple from the rejected draft.
func diagramParticipantEndpointConflictRepair(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	mismatches []DiagramParticipantCoverageMismatch,
	evidence []types.EvidenceItem,
) (string, string) {
	if doc == nil || rm.DiagramHint == nil || len(mismatches) == 0 {
		return "", ""
	}
	participantSurfaces := make(map[string][]string)
	allParticipantSurfaces := make([][]string, 0, len(rm.DiagramHint.Participants))
	for _, participant := range rm.DiagramHint.Participants {
		identity := strings.TrimSpace(participant.Identity)
		if identity == "" || participant.Role != types.DiagramParticipantIncidentRequired {
			continue
		}
		surfaces := []string{identity}
		for _, resolved := range types.DiagramParticipantIdentitySurfaces(rm, participant) {
			if !diagramParticipantSurfaceListContainsExact(surfaces, resolved) {
				surfaces = append(surfaces, resolved)
			}
		}
		participantSurfaces[strings.ToLower(identity)] = surfaces
		allParticipantSurfaces = append(allParticipantSurfaces, surfaces)
	}
	requestedRelationEvidence := diagramRequestedRelationEvidenceForRequest(evidence, rm)
	blockCounts := diagramEvidenceBodyEdgeBlockCounts(doc)
	rows := make([]string, 0)
	failures := make([]types.AnswerDiagramRelationRepairFailure, 0)
	seen := make(map[string]bool)
	for _, mismatch := range mismatches {
		if mismatch.Issue != DiagramParticipantCoverageBoundaryConnected &&
			mismatch.Issue != DiagramParticipantCoverageEndpointRetargeted {
			continue
		}
		participant := strings.TrimSpace(mismatch.Participant)
		surfaces := participantSurfaces[strings.ToLower(participant)]
		if participant == "" || len(surfaces) == 0 {
			continue
		}
		type endpointConflictCandidate struct {
			blockID              string
			fromNode             string
			toNode               string
			side                 string
			conflictSurface      string
			visibleLabelConflict bool
			anchor               types.DiagramEdgeAnchor
		}
		var candidates []endpointConflictCandidate
		for blockIndex := range doc.Blocks {
			block := &doc.Blocks[blockIndex]
			if block.Kind != types.BlockDiagram || block.Diagram == nil ||
				(mismatch.BlockID != "" && block.ID != mismatch.BlockID) {
				continue
			}
			labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
			anchors := diagramEvidenceEffectiveAnchorsForBlock(doc, blockIndex, blockCounts)
			for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
				fromConflict, fromSurface, fromLabelConflict := diagramParticipantEndpointConflictSurface(surfaces, edge.From, labels)
				toConflict, toSurface, toLabelConflict := diagramParticipantEndpointConflictSurface(surfaces, edge.To, labels)
				if fromConflict == toConflict { // neither side, or both sides: not unique
					continue
				}
				var exact []types.DiagramEdgeAnchor
				for _, anchor := range anchors {
					if diagramEvidenceEdgeKey(anchor.FromNode, anchor.ToNode) != diagramEvidenceEdgeKey(edge.From, edge.To) ||
						strings.TrimSpace(anchor.FromIdentity) == "" || strings.TrimSpace(anchor.ToIdentity) == "" ||
						!anchor.RelationKind.IsValid() {
						continue
					}
					exact = append(exact, anchor)
				}
				if len(exact) != 1 {
					continue
				}
				// Endpoint-retarget mismatches may coexist with valid edges for the
				// same participant (for example a valid analyzer->explorer stage
				// edge plus an invalid analyzer-labelled local method edge). Name
				// only the exact non-incident edge that caused the mismatch. This
				// mirrors the hard gate's same-side incidence plus independently
				// aligned opposite-side predicate; it does not select a replacement
				// node, label, relation, or edge for the model.
				if mismatch.Issue == DiagramParticipantCoverageEndpointRetargeted {
					conflictIdentity := exact[0].ToIdentity
					oppositeNode, oppositeIdentity := edge.From, exact[0].FromIdentity
					if fromConflict {
						conflictIdentity = exact[0].FromIdentity
						oppositeNode, oppositeIdentity = edge.To, exact[0].ToIdentity
					}
					incidentToDifferentRequestedParticipant := diagramParticipantIdentityIncidentToAnyRequestedParticipant(
						allParticipantSurfaces, conflictIdentity, requestedRelationEvidence,
					)
					oppositeAligned := diagramParticipantEndpointHasAlignedRequestedParticipant(
						allParticipantSurfaces, oppositeNode, oppositeIdentity, labels, requestedRelationEvidence,
					)
					if diagramParticipantIncidentEndpointMatches(surfaces, conflictIdentity, requestedRelationEvidence) ||
						(!oppositeAligned && !incidentToDifferentRequestedParticipant) {
						continue
					}
				}
				side := "to"
				conflictSurface := toSurface
				visibleLabelConflict := toLabelConflict
				if fromConflict {
					side = "from"
					conflictSurface = fromSurface
					visibleLabelConflict = fromLabelConflict
				}
				candidates = append(candidates, endpointConflictCandidate{
					blockID: block.ID, fromNode: edge.From, toNode: edge.To, side: side,
					conflictSurface: conflictSurface, visibleLabelConflict: visibleLabelConflict, anchor: exact[0],
				})
			}
		}
		if len(candidates) != 1 {
			continue
		}
		selected := candidates[0]
		key := strings.ToLower(participant + "\x00" + selected.blockID + "\x00" + selected.fromNode + "\x00" + selected.toNode)
		if seen[key] {
			continue
		}
		seen[key] = true
		nodeFields := "body.to_node+edge_anchor.to_node"
		if selected.side == "from" {
			nodeFields = "body.from_node+edge_anchor.from_node"
		}
		rows = append(rows, fmt.Sprintf(
			"typed_endpoint_collision[%s]={block_id:%s,body_edge:{from_node:%s,to_node:%s},conflict_endpoint_side:%s,conflict_visible_surface:%s,visible_label_collision:%t,node_fields_to_change:%s,edge_anchor_identity_fields:{from_identity:%s,to_identity:%s,relation_kind:%s}}",
			strconv.Quote(participant), strconv.Quote(selected.blockID),
			strconv.Quote(selected.fromNode), strconv.Quote(selected.toNode), strconv.Quote(selected.side),
			strconv.Quote(selected.conflictSurface), selected.visibleLabelConflict, strconv.Quote(nodeFields), strconv.Quote(selected.anchor.FromIdentity),
			strconv.Quote(selected.anchor.ToIdentity), strconv.Quote(string(selected.anchor.RelationKind)),
		))
		failure := bindDiagramRelationRepairAnchorBodyCarrier(doc, types.AnswerDiagramRelationRepairFailure{
			BlockID: strings.TrimSpace(selected.blockID), Issue: diagramParticipantEndpointMappingIssue,
			RelationKind: selected.anchor.RelationKind,
			FromNode:     strings.TrimSpace(selected.fromNode), ToNode: strings.TrimSpace(selected.toNode),
			FromIdentity: strings.TrimSpace(selected.anchor.FromIdentity),
			ToIdentity:   strings.TrimSpace(selected.anchor.ToIdentity),
		})
		if failure.BlockID != "" && failure.BodyOccurrence > 0 &&
			types.AnswerDiagramRelationRepairFailureHasCompleteLocator(failure) {
			failures = append(failures, failure)
		}
	}
	guidance := strings.Join(rows, "; ")
	if len(failures) == 0 {
		return guidance, ""
	}
	failures = types.AssignAnswerDiagramRelationRepairFailureRefs(doc, failures)
	for _, failure := range failures {
		if failure.TargetCarrier != types.AnswerDiagramRelationRepairCarrierPriorAnchor ||
			len(failure.AllowedActions) != 1 ||
			failure.AllowedActions[0] != types.AnswerDiagramRelationRepairActionReplace ||
			strings.TrimSpace(failure.FailureRef) == "" {
			return guidance, ""
		}
	}
	raw, err := json.Marshal(types.AnswerDiagramRelationRepairDelta{
		Version:  types.AnswerDiagramRelationRepairDeltaVersion,
		Failures: failures, PreserveUnlistedEdges: true,
	})
	if err != nil || len(raw) > types.AnswerDiagramRelationRepairDeltaMaxJSONBytes {
		return guidance, ""
	}
	return guidance, string(raw)
}

func diagramParticipantIdentityIncidentToAnyRequestedParticipant(
	participantSurfaces [][]string,
	typedIdentity string,
	evidence []types.EvidenceItem,
) bool {
	for _, surfaces := range participantSurfaces {
		if diagramParticipantIncidentEndpointMatches(surfaces, typedIdentity, evidence) {
			return true
		}
	}
	return false
}

func diagramParticipantEndpointHasAlignedRequestedParticipant(
	participantSurfaces [][]string,
	node string,
	typedIdentity string,
	labels map[string]string,
	evidence []types.EvidenceItem,
) bool {
	for _, surfaces := range participantSurfaces {
		if diagramParticipantEndpointExplicitlyDisplaysIdentity(surfaces, node, labels) &&
			diagramParticipantIncidentEndpointMatches(surfaces, typedIdentity, evidence) {
			return true
		}
	}
	return false
}

// diagramParticipantEndpointConflictSurface uses the same two precise Mermaid
// identity lanes as the boundary-connected gate: stable node ID and parsed
// primary visible label. The former implementation inspected only node IDs,
// so a common `n6["Mutable"]` shape was rejected by the label-aware gate but
// could not receive its unique endpoint-collision repair tuple. This helper
// changes guidance only; it creates no edge, alias, label, or relation.
func diagramParticipantEndpointConflictSurface(
	surfaces []string,
	node string,
	labels map[string]string,
) (matched bool, conflictSurface string, visibleLabelConflict bool) {
	node = strings.TrimSpace(node)
	visible := diagramParticipantVisibleEndpoint(node, labels)
	nodeMatch := diagramParticipantSurfaceListContainsExact(surfaces, node)
	labelMatch := diagramParticipantSurfaceListContainsExact(surfaces, visible)
	switch {
	case labelMatch:
		return true, visible, true
	case nodeMatch:
		return true, node, false
	default:
		return false, "", false
	}
}

// diagramParticipantCoverageRepairActions translates each precise typed
// mismatch into one bounded structural action.  It deliberately does not
// choose a candidate, node id, label, layout, or edge: those remain model
// authored.  Separating edge authority, visible participant identity, and
// boundary state prevents a repair from fixing one lane by corrupting another
// (for example retargeting o.busCtx.PipelineStage to BusContext).
func diagramParticipantCoverageRepairActions(mismatches []DiagramParticipantCoverageMismatch) string {
	if len(mismatches) == 0 {
		return ""
	}
	rows := make([]string, 0, len(mismatches))
	seen := make(map[string]bool, len(mismatches))
	for _, mismatch := range mismatches {
		participant := strings.TrimSpace(mismatch.Participant)
		if participant == "" {
			continue
		}
		key := strings.ToLower(participant) + "\x00" + string(mismatch.Issue)
		if seen[key] {
			continue
		}
		seen[key] = true
		var edgeAction, identityAction, boundaryAction string
		switch mismatch.Issue {
		case DiagramParticipantCoverageTypedEdgeMissing:
			edgeAction = "reuse_one_existing_typed_candidate_as_one_edge_and_map_only_its_declared_participant_endpoint_side_to_the_exact_participant_node_id_without_adding_a_bridge_edge"
			identityAction = "use_the_exact_participant_as_that_edge_endpoint_node_id_with_a_business_label_or_group_the_exact_technical_endpoint_inside_it"
			boundaryAction = "recompute_from_the_complete_requested_relation_authority_omit_only_when_complete_otherwise_retain_exactly_one_unproven_requested_relation_boundary"
		case DiagramParticipantCoverageIdentityMissing:
			edgeAction = "retain_an_already_rendered_valid_candidate_or_select_one_existing_typed_candidate"
			identityAction = "add_only_the_missing_visible_participant_label_or_group_without_retargeting_canonical_endpoints"
			boundaryAction = "recompute_from_the_complete_requested_relation_authority_omit_only_when_complete_otherwise_retain_exactly_one_unproven_requested_relation_boundary"
		case DiagramParticipantCoverageStaleBoundary:
			edgeAction = "retain_existing_typed_incident_edge"
			identityAction = "retain_existing_visible_participant_identity"
			boundaryAction = "remove_stale_boundary"
		case DiagramParticipantCoverageMissingBoundary:
			edgeAction = "none_for_missing_requested_relation_keep_independent_typed_local_facts_if_any"
			identityAction = "ensure_exact_visible_participant_without_directed_incident_edge_and_preserve_any_existing_grounded_no_arrow_grouping"
			boundaryAction = "add_exactly_one_unproven_boundary"
		case DiagramParticipantCoverageNodeMissing:
			edgeAction = "none_for_missing_requested_relation_keep_independent_typed_local_facts_if_any"
			identityAction = "ensure_exact_visible_participant_without_directed_incident_edge_and_preserve_any_existing_grounded_no_arrow_grouping"
			boundaryAction = "retain_exactly_one_unproven_boundary"
		case DiagramParticipantCoverageDuplicate:
			edgeAction = "none"
			identityAction = "retain_exact_visible_participant_without_directed_incident_edge_and_preserve_any_existing_grounded_no_arrow_grouping"
			boundaryAction = "deduplicate_to_exactly_one_unproven_boundary"
		case DiagramParticipantCoverageBoundaryConnected:
			edgeAction = "move_existing_typed_edge_to_its_exact_technical_endpoint_and_keep_participant_out_of_that_directed_edge"
			identityAction = "retain_exact_visible_participant_and_preserve_any_existing_grounded_no_arrow_grouping"
			boundaryAction = "retain_exactly_one_unproven_boundary"
		case DiagramParticipantCoverageEndpointRetargeted:
			edgeAction = "keep_the_existing_typed_edge_and_anchor_direction_but_remove_the_requested_participant_identity_from_the_nonincident_endpoint"
			identityAction = "map_each_requested_participant_only_to_an_endpoint_that_is_typed_incident_to_it_or_keep_it_in_an_honest_unproven_group"
			boundaryAction = "recompute_from_the_corrected_visible_incidence_without_inventing_an_edge"
		case DiagramParticipantCoverageComponentSplit:
			edgeAction = "retain_every_valid_visible_edge_and_reuse_existing_typed_candidate_edges_that_join_the_current_visible_components"
			identityAction = "keep_each_requested_participant_on_its_typed_incident_endpoint_and_keep_shared_technical_handoff_nodes_visible"
			boundaryAction = "omit_unproven_boundary_because_the_typed_evidence_graph_already_proves_the_join"
		case DiagramParticipantCoverageUnknownBoundary:
			edgeAction = "none"
			identityAction = "none"
			boundaryAction = "remove_unknown_or_context_only_boundary"
		default:
			continue
		}
		rows = append(rows, fmt.Sprintf(
			"repair_action[%s]={issue:%s,edge_action:%s,identity_action:%s,boundary_action:%s}",
			strconv.Quote(participant), strconv.Quote(string(mismatch.Issue)), strconv.Quote(edgeAction),
			strconv.Quote(identityAction), strconv.Quote(boundaryAction),
		))
	}
	return strings.Join(rows, "; ")
}

func DiagramParticipantCoverageMismatches(
	doc *types.AnswerDocumentV2,
	view *types.AnswerSemanticView,
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence ...stageauthority.PrecedenceRelation,
) []DiagramParticipantCoverageMismatch {
	return diagramParticipantCoverageMismatches(doc, view, rm, evidence, stagePrecedence, nil)
}

func diagramParticipantCoverageMismatches(
	doc *types.AnswerDocumentV2,
	view *types.AnswerSemanticView,
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	runtimeRelations []RuntimeDiagramRelation,
) []DiagramParticipantCoverageMismatch {
	doc = diagramModelAuthoredRelationDocument(doc)
	if doc == nil || view == nil || view.DiagramPlan == nil || !view.DiagramPlan.Required {
		return nil
	}
	obligations := diagramIncidentParticipantObligations(view)
	if len(obligations) == 0 || !answerDocumentContainsDiagramPayload(doc) {
		return nil
	}

	type state struct {
		obligation                       types.DiagramParticipantHint
		surfaces                         []string
		visibleCovered                   bool
		identityVisible                  bool
		typedEdgeAvailable               bool
		independentLocalIncidenceAllowed bool
		bounded                          bool
	}
	states := make([]state, 0, len(obligations))
	allSurfaces := make([][]string, 0, len(obligations))
	requestedRelationEvidence := diagramRequestedRelationEvidenceForRequest(evidence, rm)
	sourceBinding := diagramExistingSourceBinding{evidence: evidence, required: view.RequiredMechanismAnchors}
	for _, obligation := range obligations {
		// The analyzer's typed display identity is always its own exact
		// presentation surface, including schema-valid labels with spaces such
		// as "Analyzer Agent". Resolved code identities are additional aliases;
		// they must not make the original typed identity impossible to name.
		surfaces := []string{strings.TrimSpace(obligation.Identity)}
		for _, resolved := range types.DiagramParticipantIdentitySurfaces(rm, obligation) {
			if !diagramParticipantSurfaceListContainsExact(surfaces, resolved) {
				surfaces = append(surfaces, resolved)
			}
		}
		allSurfaces = append(allSurfaces, surfaces)
		// Source planning aliases are not native bindings. The shared bridge
		// adds only current, provider-validated selected thread endpoints.
		runtimeSurfaces := requestedRuntimeParticipantSurfaces(obligation.Identity, runtimeRelations)
		runtimeCovered := diagramParticipantHasRuntimeIncident(doc, runtimeSurfaces, runtimeRelations)
		states = append(states, state{
			obligation:      obligation,
			surfaces:        surfaces,
			visibleCovered:  runtimeCovered || diagramParticipantHasTypedVisibleIncident(doc, surfaces, requestedRelationEvidence, stagePrecedence, sourceBinding),
			identityVisible: runtimeCovered || diagramParticipantIdentityVisible(doc, surfaces, stagePrecedence),
		})
	}
	relationScope := buildFlowParticipantRelationScope(rm, obligations, allSurfaces, evidence, stagePrecedence)
	requestedParticipantGraphComplete := diagramParticipantRequestedGraphConnected(doc, allSurfaces, requestedRelationEvidence, stagePrecedence, sourceBinding)
	evidenceParticipantGraphComplete := len(obligations) > 1
	for i := range states {
		requestScopedEdgeAvailable := relationScope.effectiveParticipantCovered(i)
		states[i].typedEdgeAvailable = requestScopedEdgeAvailable || len(diagramParticipantRuntimeRelations(requestedRuntimeParticipantSurfaces(states[i].obligation.Identity, runtimeRelations), runtimeRelations)) > 0
		if requestScopedEdgeAvailable {
			candidates := diagramParticipantTypedIncidentCandidateValuesWithScope(
				rm, states[i].obligation, evidence, stagePrecedence, 8,
				obligations, allSurfaces, i, relationScope,
			)
			if diagramParticipantHasRenderedRequestScopedCandidate(doc, states[i].surfaces, candidates) {
				states[i].visibleCovered = true
				states[i].identityVisible = true
			}
		}
		if !requestScopedEdgeAvailable || !relationScope.completionParticipantConnectedCovered(i) {
			evidenceParticipantGraphComplete = false
		}
		// Requested-relation coverage and local technical incidence are
		// orthogonal. When the complete requested graph remains unproved and
		// this participant has no request-scoped candidate, an independently
		// typed local edge cannot make its required unproven boundary stale or
		// contradictory merely because the technical endpoint shares an exact
		// identity with the participant.
		states[i].independentLocalIncidenceAllowed = len(obligations) > 1 &&
			!requestedParticipantGraphComplete && !requestScopedEdgeAvailable && !states[i].typedEdgeAvailable
	}

	var out []DiagramParticipantCoverageMismatch
	for blockIndex, block := range doc.Blocks {
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		for _, boundary := range block.ParticipantBoundaries {
			if boundary.Status != types.DiagramParticipantBoundaryUnproven {
				out = append(out, DiagramParticipantCoverageMismatch{
					BlockID: block.ID, Participant: strings.TrimSpace(boundary.Participant),
					Issue: DiagramParticipantCoverageUnknownBoundary,
				})
				continue
			}
			// Exact typed identity has precedence over short/qualified alias
			// compatibility. Without this two obligations such as Foo and
			// pkg.Foo can make the exact boundary "pkg.Foo" ambiguous; decorated
			// identities can be rejected as unknown and simultaneously reported
			// missing. Alias matching remains the fail-closed fallback only when
			// no exact typed identity exists.
			matches := make([]int, 0, 1)
			for i := range states {
				if strings.EqualFold(
					strings.TrimSpace(states[i].obligation.Identity),
					strings.TrimSpace(boundary.Participant),
				) {
					matches = append(matches, i)
				}
			}
			if len(matches) == 0 {
				for i := range states {
					if diagramParticipantSurfaceMatches(states[i].surfaces, boundary.Participant) {
						matches = append(matches, i)
					}
				}
			}
			if len(matches) != 1 {
				out = append(out, DiagramParticipantCoverageMismatch{
					BlockID: block.ID, Participant: strings.TrimSpace(boundary.Participant),
					Issue: DiagramParticipantCoverageUnknownBoundary,
				})
				continue
			}
			idx := matches[0]
			if states[idx].bounded {
				out = append(out, DiagramParticipantCoverageMismatch{
					BlockID: block.ID, Participant: states[idx].obligation.Identity,
					Issue: DiagramParticipantCoverageDuplicate,
				})
				continue
			}
			if states[idx].visibleCovered && states[idx].identityVisible && !states[idx].independentLocalIncidenceAllowed {
				out = append(out, DiagramParticipantCoverageMismatch{
					BlockID: block.ID, Participant: states[idx].obligation.Identity,
					Issue: DiagramParticipantCoverageStaleBoundary,
				})
				continue
			}
			if states[idx].typedEdgeAvailable && !states[idx].independentLocalIncidenceAllowed {
				issue := DiagramParticipantCoverageTypedEdgeMissing
				if !states[idx].identityVisible {
					issue = DiagramParticipantCoverageIdentityMissing
				}
				out = append(out, DiagramParticipantCoverageMismatch{
					BlockID: block.ID, Participant: states[idx].obligation.Identity,
					Issue: issue,
				})
				states[idx].bounded = true
				continue
			}
			states[idx].bounded = true
			if !states[idx].independentLocalIncidenceAllowed &&
				diagramParticipantDocumentHasVisibleIncidentEdge(doc, states[idx].surfaces) {
				// An unresolved role on an independently verified native lifeline
				// is still bounded. Never count it as a request-scoped incident.
				if len(obligations) == 1 && boundary.Participant == states[idx].obligation.Identity &&
					nativeBoundaryOnVerifiedLifeline(doc, blockIndex, states[idx].surfaces, boundary.Participant, runtimeRelations, &rm) {
					continue
				}
				out = append(out, DiagramParticipantCoverageMismatch{
					BlockID: block.ID, Participant: states[idx].obligation.Identity,
					Issue: DiagramParticipantCoverageBoundaryConnected,
				})
				continue
			}
			if !diagramParticipantBlockHasVisibleNode(block, states[idx].surfaces) &&
				!diagramParticipantBlockHasVisibleSubgraph(block, states[idx].surfaces) {
				out = append(out, DiagramParticipantCoverageMismatch{
					BlockID: block.ID, Participant: states[idx].obligation.Identity,
					Issue: DiagramParticipantCoverageNodeMissing,
				})
			}
		}
	}
	for _, current := range states {
		if current.bounded || (current.visibleCovered && current.identityVisible && !current.independentLocalIncidenceAllowed) {
			continue
		}
		issue := DiagramParticipantCoverageMissingBoundary
		if current.typedEdgeAvailable && !current.independentLocalIncidenceAllowed {
			issue = DiagramParticipantCoverageTypedEdgeMissing
			if !current.identityVisible {
				issue = DiagramParticipantCoverageIdentityMissing
			}
		}
		out = append(out, DiagramParticipantCoverageMismatch{
			Participant: current.obligation.Identity,
			Issue:       issue,
		})
	}
	// Per-participant incidence is insufficient when the exact typed evidence
	// graph already proves one connected requested flow: a finalizer can choose
	// one valid local edge per participant and accidentally re-split that graph
	// into several reader-visible islands. Require a visible join only under the
	// precise evidence-complete signal. If source evidence itself is split or
	// unavailable, explicit unproven boundaries remain the valid fallback.
	// A component-split hard reject is actionable only when the same typed
	// provider can publish at least one exact candidate that crosses two of the
	// model's current visible components. Participant-level connectivity may be
	// proved through an identity shared by several technical components; that
	// is useful exploration authority but is not itself a copyable diagram edge.
	// Without a crossing candidate, keep the split as an honest bounded result
	// instead of forcing the model to guess a bridge through repeated retries.
	joinCandidates := diagramParticipantTypedJoinCandidates(doc, rm, evidence, stagePrecedence, 4, sourceBinding)
	if evidenceParticipantGraphComplete && !requestedParticipantGraphComplete && len(joinCandidates) > 0 {
		principal := diagramParticipantRequestedGraphPrincipalCovered(doc, allSurfaces, requestedRelationEvidence, stagePrecedence, sourceBinding)
		outsidePrincipal := make(map[string]bool, len(states))
		for i, current := range states {
			if i < len(principal) && principal[i] {
				continue
			}
			outsidePrincipal[strings.ToLower(strings.TrimSpace(current.obligation.Identity))] = true
		}
		// A crossing candidate is a more complete repair frontier than a local
		// incidence/identity candidate for the same participant.  Collapse those
		// local symptoms into the component-level issue so retry guidance cannot
		// hide the executable join behind a lower-value edge.  Other precise
		// issues (unknown boundary, duplicate row, endpoint retargeting) remain
		// independent and are not erased.
		filtered := out[:0]
		for _, mismatch := range out {
			participant := strings.ToLower(strings.TrimSpace(mismatch.Participant))
			if outsidePrincipal[participant] &&
				(mismatch.Issue == DiagramParticipantCoverageTypedEdgeMissing ||
					mismatch.Issue == DiagramParticipantCoverageIdentityMissing) {
				continue
			}
			filtered = append(filtered, mismatch)
		}
		out = filtered
		existingComponent := make(map[string]bool, len(out))
		for _, mismatch := range out {
			if mismatch.Issue == DiagramParticipantCoverageComponentSplit {
				existingComponent[strings.ToLower(strings.TrimSpace(mismatch.Participant))] = true
			}
		}
		for i, current := range states {
			participant := strings.TrimSpace(current.obligation.Identity)
			if i < len(principal) && principal[i] || existingComponent[strings.ToLower(participant)] {
				continue
			}
			out = append(out, DiagramParticipantCoverageMismatch{
				Participant: participant,
				Issue:       DiagramParticipantCoverageComponentSplit,
			})
		}
	}
	out = append(out, diagramParticipantVisibleEndpointRetargetMismatches(
		doc, obligations, allSurfaces, requestedRelationEvidence,
	)...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].BlockID != out[j].BlockID {
			return out[i].BlockID < out[j].BlockID
		}
		if out[i].Participant != out[j].Participant {
			return out[i].Participant < out[j].Participant
		}
		return out[i].Issue < out[j].Issue
	})
	return out
}

// diagramParticipantVisibleEndpointRetargetMismatches keeps the reader-facing
// participant identity on the same side as its typed endpoint incidence. Edge
// anchors intentionally allow concise business labels, so this check does not
// require every visible label to repeat an internal symbol. It rejects only a
// much narrower contradiction: an endpoint node id or primary label explicitly
// names one of the analyzer's requested participants while the exact typed
// endpoint on that side is not incident to that participant. A visible group
// may legitimately contain several internal endpoints, so grouping alone is
// not treated as endpoint retargeting.
//
// This closes the shape where an honest o.busCtx -> BuildAgentContext anchor is
// displayed as BusContext -> Analyzer. The typed metadata still proves the
// operation, but it cannot authorize moving the Analyzer identity onto the
// BuildAgentContext endpoint. No request text, answer prose, fuzzy label, or
// inferred relation participates.
func diagramParticipantVisibleEndpointRetargetMismatches(
	doc *types.AnswerDocumentV2,
	obligations []types.DiagramParticipantHint,
	allSurfaces [][]string,
	evidence []types.EvidenceItem,
) []DiagramParticipantCoverageMismatch {
	if doc == nil || len(obligations) == 0 || len(obligations) != len(allSurfaces) {
		return nil
	}
	blockCounts := diagramEvidenceBodyEdgeBlockCounts(doc)
	seen := make(map[string]bool)
	var out []DiagramParticipantCoverageMismatch
	for blockIndex := range doc.Blocks {
		block := &doc.Blocks[blockIndex]
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
		anchors := diagramEvidenceEffectiveAnchorsForBlock(doc, blockIndex, blockCounts)
		typedRelations := diagramTypedAnchorRelationSet(anchors)
		parsedEdges := mermaidcompat.ParseEdges(block.Diagram.Body)
		edgeCounts := make(map[string]int, len(parsedEdges))
		anchorsByPair := make(map[string][]types.DiagramEdgeAnchor)
		for _, edge := range parsedEdges {
			edgeCounts[diagramEvidenceEdgeKey(edge.From, edge.To)]++
		}
		for _, anchor := range anchors {
			key := diagramEvidenceEdgeKey(anchor.FromNode, anchor.ToNode)
			anchorsByPair[key] = append(anchorsByPair[key], anchor)
		}
		edgeOccurrence := make(map[string]int, len(edgeCounts))
		for _, edge := range parsedEdges {
			if !diagramHasValidTypedRelation(typedRelations[diagramEvidenceEdgeKey(edge.From, edge.To)]) {
				continue
			}
			key := diagramEvidenceEdgeKey(edge.From, edge.To)
			occurrence := edgeOccurrence[key]
			edgeOccurrence[key]++
			fromIdentity, toIdentity, present, conflict := "", "", false, false
			pairAnchors := anchorsByPair[key]
			if len(pairAnchors) == edgeCounts[key] && occurrence < len(pairAnchors) {
				anchor := pairAnchors[occurrence]
				fromIdentity, toIdentity = strings.TrimSpace(anchor.FromIdentity), strings.TrimSpace(anchor.ToIdentity)
				present = fromIdentity != "" && toIdentity != "" && anchor.RelationKind.IsValid()
			} else {
				fromIdentity, toIdentity, present, conflict = diagramEvidenceEdgeIdentityPair(edge.From, edge.To, anchors)
			}
			if !present || conflict || strings.TrimSpace(fromIdentity) == "" || strings.TrimSpace(toIdentity) == "" {
				continue
			}
			fromVisible := make([]bool, len(obligations))
			toVisible := make([]bool, len(obligations))
			fromIncident := make([]bool, len(obligations))
			toIncident := make([]bool, len(obligations))
			fromHasAlignedParticipant := false
			toHasAlignedParticipant := false
			for participantIndex, obligation := range obligations {
				if obligation.Role != types.DiagramParticipantIncidentRequired {
					continue
				}
				surfaces := allSurfaces[participantIndex]
				fromVisible[participantIndex] = diagramParticipantEndpointExplicitlyDisplaysIdentity(surfaces, edge.From, labels)
				toVisible[participantIndex] = diagramParticipantEndpointExplicitlyDisplaysIdentity(surfaces, edge.To, labels)
				fromIncident[participantIndex] = diagramParticipantIncidentEndpointMatches(surfaces, fromIdentity, evidence)
				toIncident[participantIndex] = diagramParticipantIncidentEndpointMatches(surfaces, toIdentity, evidence)
				fromHasAlignedParticipant = fromHasAlignedParticipant || (fromVisible[participantIndex] && fromIncident[participantIndex])
				toHasAlignedParticipant = toHasAlignedParticipant || (toVisible[participantIndex] && toIncident[participantIndex])
			}
			for participantIndex, obligation := range obligations {
				participant := strings.TrimSpace(obligation.Identity)
				if participant == "" || obligation.Role != types.DiagramParticipantIncidentRequired {
					continue
				}
				fromIncidentToOtherParticipant := false
				toIncidentToOtherParticipant := false
				for otherIndex, other := range obligations {
					if otherIndex == participantIndex || other.Role != types.DiagramParticipantIncidentRequired {
						continue
					}
					fromIncidentToOtherParticipant = fromIncidentToOtherParticipant || fromIncident[otherIndex]
					toIncidentToOtherParticipant = toIncidentToOtherParticipant || toIncident[otherIndex]
				}
				fromRetargeted := fromVisible[participantIndex] && !fromIncident[participantIndex] &&
					(toHasAlignedParticipant || fromIncidentToOtherParticipant)
				toRetargeted := toVisible[participantIndex] && !toIncident[participantIndex] &&
					(fromHasAlignedParticipant || toIncidentToOtherParticipant)
				if !fromRetargeted && !toRetargeted {
					continue
				}
				key := strings.ToLower(strings.TrimSpace(block.ID) + "\x00" + participant)
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, DiagramParticipantCoverageMismatch{
					BlockID: block.ID, Participant: participant,
					Issue: DiagramParticipantCoverageEndpointRetargeted,
				})
			}
		}
	}
	return out
}

func diagramParticipantEndpointExplicitlyDisplaysIdentity(
	surfaces []string,
	node string,
	labels map[string]string,
) bool {
	node = strings.TrimSpace(node)
	if node == "" {
		return false
	}
	if diagramParticipantSurfaceListContainsExact(surfaces, node) {
		return true
	}
	if label := strings.TrimSpace(labels[strings.ToLower(node)]); label != "" {
		// A requested participant is not necessarily a source-code symbol. Keep
		// the complete parsed display label as an exact first-class identity so
		// business/component names such as "read mode" can be carried by a safe
		// Mermaid node id such as readmode. The code-identity candidates below
		// remain useful for qualified source labels, but deliberately reject
		// whitespace-bearing business names. Exact whole-label matching here is
		// therefore required before that code-only projection; substrings and
		// presentation qualifiers still cannot create participant authority.
		if diagramParticipantSurfaceListContainsExact(surfaces, label) {
			return true
		}
		// Share the full-document boundary's exact primary display projection.
		// A later line may retain native thread metadata without erasing a
		// business identity on the first line. This proves visible presence
		// only; typed endpoint and relation authority remain separate checks.
		if diagramParticipantSurfaceListContainsExact(surfaces, diagramEvidenceLabelSymbol(label)) {
			return true
		}
		for _, candidate := range diagramEvidenceLabelIdentityCandidates(label) {
			if diagramParticipantSurfaceListContainsExact(surfaces, candidate) {
				return true
			}
		}
	}
	return false
}

// diagramParticipantRequestedGraphConnected checks only model-authored visible
// edges that already carry a valid typed anchor. Each endpoint must map to one
// unique requested participant through the same exact node/visible-group rules
// used by participant coverage. Local operations confined to one participant
// therefore cannot masquerade as a complete requested flow, while a real
// typed cross-participant graph may close the boundary without a special case.
// Direction and relation kind remain owned by the existing edge validators;
// this helper only establishes weak connectivity across the requested roster.
func diagramParticipantRequestedGraphConnected(
	doc *types.AnswerDocumentV2,
	participantSurfaces [][]string,
	requestedRelationEvidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	sourceBinding diagramExistingSourceBinding,
) bool {
	principal := diagramParticipantRequestedGraphPrincipalCovered(doc, participantSurfaces, requestedRelationEvidence, stagePrecedence, sourceBinding)
	if len(principal) < 2 {
		return false
	}
	for _, covered := range principal {
		if !covered {
			return false
		}
	}
	return true
}

// diagramParticipantRequestedGraphPrincipalCovered computes weak connectivity
// over model-authored visible edges that already carry typed anchors. Unlike a
// direct participant-pair check, it keeps shared technical handoff nodes in
// the graph, so A -> builder <- B is recognized as one reader-visible
// component without pretending that builder is itself a requested component.
// It returns only the largest stable participant group; callers may request a
// missing bridge but never synthesize one.
func diagramParticipantRequestedGraphPrincipalCovered(
	doc *types.AnswerDocumentV2,
	participantSurfaces [][]string,
	requestedRelationEvidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	sourceBinding diagramExistingSourceBinding,
) []bool {
	covered := make([]bool, len(participantSurfaces))
	if doc == nil || len(participantSurfaces) == 0 {
		return covered
	}
	participantParent := make([]int, len(participantSurfaces))
	for i := range participantParent {
		participantParent[i] = i
	}
	var participantFind func(int) int
	participantFind = func(v int) int {
		if participantParent[v] != v {
			participantParent[v] = participantFind(participantParent[v])
		}
		return participantParent[v]
	}
	participantUnion := func(a, b int) {
		a, b = participantFind(a), participantFind(b)
		if a != b {
			participantParent[b] = a
		}
	}

	blockCounts := diagramEvidenceBodyEdgeBlockCounts(doc)
	for blockIndex, block := range doc.Blocks {
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		type visibleNode struct {
			parent       int
			participants map[int]bool
		}
		nodes := make(map[string]*visibleNode)
		nodeIndex := make(map[string]int)
		ordered := make([]string, 0)
		ensureNode := func(raw string) int {
			key := strings.ToLower(strings.TrimSpace(raw))
			if index, ok := nodeIndex[key]; ok {
				return index
			}
			index := len(ordered)
			nodeIndex[key] = index
			ordered = append(ordered, key)
			nodes[key] = &visibleNode{parent: index, participants: make(map[int]bool)}
			return index
		}
		var nodeFind func(int) int
		nodeFind = func(v int) int {
			key := ordered[v]
			if nodes[key].parent != v {
				nodes[key].parent = nodeFind(nodes[key].parent)
			}
			return nodes[key].parent
		}
		nodeUnion := func(a, b int) {
			a, b = nodeFind(a), nodeFind(b)
			if a != b {
				nodes[ordered[b]].parent = a
			}
		}

		labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
		anchors := diagramEvidenceEffectiveAnchorsForBlock(doc, blockIndex, blockCounts)
		typedRelations := diagramTypedAnchorRelationSet(anchors)
		occurrences := make(map[string]int)
		for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
			key := diagramEvidenceEdgeKey(edge.From, edge.To)
			occurrence := occurrences[key]
			occurrences[key]++
			if !diagramHasValidTypedRelation(typedRelations[diagramEvidenceEdgeKey(edge.From, edge.To)]) {
				continue
			}
			if !diagramParticipantEdgeHasRequestedRelationAuthority(
				edge.From, edge.To, occurrence, anchors, labels, requestedRelationEvidence, stagePrecedence, sourceBinding,
			) {
				continue
			}
			fromIndex, toIndex := ensureNode(edge.From), ensureNode(edge.To)
			nodeUnion(fromIndex, toIndex)
			from, to := diagramEvidenceEdgeEndpointSymbolsAtOccurrence(edge.From, edge.To, occurrence, anchors, labels, requestedRelationEvidence)
			fromParticipants := diagramParticipantEndpointRosterMatches(block, edge.From, from, labels, participantSurfaces, requestedRelationEvidence)
			toParticipants := diagramParticipantEndpointRosterMatches(block, edge.To, to, labels, participantSurfaces, requestedRelationEvidence)
			if typedRelations[diagramEvidenceEdgeKey(edge.From, edge.To)][types.DiagramRelPrecedence] {
				stageFrom, stageTo := diagramParticipantVerifiedStageEndpointRosterMatches(
					diagramParticipantVisibleEndpoint(edge.From, labels),
					diagramParticipantVisibleEndpoint(edge.To, labels),
					participantSurfaces,
					stagePrecedence,
				)
				fromParticipants = appendUniqueParticipantIndexes(fromParticipants, stageFrom...)
				toParticipants = appendUniqueParticipantIndexes(toParticipants, stageTo...)
			}
			if len(fromParticipants) == 1 {
				nodes[ordered[fromIndex]].participants[fromParticipants[0]] = true
			}
			if len(toParticipants) == 1 {
				nodes[ordered[toIndex]].participants[toParticipants[0]] = true
			}
		}
		componentParticipants := make(map[int]map[int]bool)
		for i, key := range ordered {
			root := nodeFind(i)
			if componentParticipants[root] == nil {
				componentParticipants[root] = make(map[int]bool)
			}
			for participantIndex := range nodes[key].participants {
				componentParticipants[root][participantIndex] = true
			}
		}
		for _, members := range componentParticipants {
			first := -1
			for participantIndex := range members {
				if first < 0 {
					first = participantIndex
					continue
				}
				participantUnion(first, participantIndex)
			}
		}
	}

	type participantGroup struct {
		members  []int
		earliest int
	}
	groups := make(map[int]*participantGroup)
	for i := range participantSurfaces {
		root := participantFind(i)
		group := groups[root]
		if group == nil {
			group = &participantGroup{earliest: i}
			groups[root] = group
		}
		group.members = append(group.members, i)
		if i < group.earliest {
			group.earliest = i
		}
	}
	var principal *participantGroup
	for _, group := range groups {
		if principal == nil || len(group.members) > len(principal.members) ||
			(len(group.members) == len(principal.members) && group.earliest < principal.earliest) {
			principal = group
		}
	}
	if principal != nil {
		for _, participantIndex := range principal.members {
			covered[participantIndex] = true
		}
	}
	return covered
}

// diagramParticipantEdgeHasRequestedRelationAuthority keeps reader-visible
// requested-participant connectivity on the same producer-owned lane as the
// completion and first-pass candidate providers. A valid edge anchor may be a
// truthful background/local fact, but it joins the requested graph only when
// it is either checkout-verified stage precedence or exactly one
// Explorer-selected operation. This prevents repo-wide expansions from
// stitching unrelated owners together through a shared participant label.
func diagramParticipantEdgeHasRequestedRelationAuthority(
	fromNode, toNode string,
	occurrence int,
	anchors []types.DiagramEdgeAnchor,
	labels map[string]string,
	requestedRelationEvidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	sourceBinding diagramExistingSourceBinding,
) bool {
	edgeKey := diagramEvidenceEdgeKey(fromNode, toNode)
	for _, anchor := range anchors {
		if diagramEvidenceEdgeKey(anchor.FromNode, anchor.ToNode) != edgeKey {
			continue
		}
		relation := diagramAnchorRelation(anchor)
		from, to := diagramEvidenceAnchorEndpointSymbols(anchor, labels, requestedRelationEvidence)
		if relation == types.DiagramRelCall {
			from, to = diagramEvidenceEdgeEndpointSymbolsAtOccurrence(fromNode, toNode, occurrence, anchors, labels, requestedRelationEvidence)
		}
		from, to = strings.TrimSpace(from), strings.TrimSpace(to)
		if !relation.IsValid() || from == "" || to == "" {
			continue
		}
		if relation == types.DiagramRelCall && !diagramExistingSourceBindingHasPartialIdentity(anchors, edgeKey) &&
			sourceBinding.provesRequestedCall(from, to, requestedRelationEvidence) {
			return true
		}
		if relation == types.DiagramRelPrecedence {
			for _, precedence := range stagePrecedence {
				if diagramStageRowIdentityMatches(precedence.From, from) &&
					diagramStageRowIdentityMatches(precedence.To, to) {
					return true
				}
			}
			continue
		}
		for _, operation := range requestedRelationEvidence {
			expectedRelation := diagramRequestedEvidenceRelation(operation)
			expectedFrom, expectedTo := strings.TrimSpace(operation.Subject), strings.TrimSpace(operation.Object)
			if operation.AnchorKind == types.AnchorAssignment || operation.AnchorKind == types.AnchorInitializer {
				receiver, value, ok := types.AssignmentEvidenceEndpoints(operation)
				if !ok {
					continue
				}
				switch relation {
				case types.DiagramRelDataFlow:
					expectedRelation, expectedFrom, expectedTo = types.DiagramRelDataFlow, value, receiver
				case types.DiagramRelAssignment:
					expectedRelation, expectedFrom, expectedTo = types.DiagramRelAssignment, receiver, value
				default:
					continue
				}
			}
			if relation == expectedRelation &&
				diagramParticipantRequestedRelationIdentityEqual(from, expectedFrom) &&
				diagramParticipantRequestedRelationIdentityEqual(to, expectedTo) {
				return true
			}
		}
	}
	return false
}

func diagramParticipantRequestedRelationIdentityEqual(left, right string) bool {
	left, right = strings.TrimSpace(left), strings.TrimSpace(right)
	return left != "" && right != "" &&
		(strings.EqualFold(left, right) || types.AnswerCodeIdentitySurfacesEquivalent(left, right))
}

func diagramParticipantVerifiedStageEndpointRosterMatches(
	from, to string,
	participantSurfaces [][]string,
	stagePrecedence []stageauthority.PrecedenceRelation,
) (fromParticipants, toParticipants []int) {
	matched := make([]stageauthority.PrecedenceRelation, 0, 1)
	for _, relation := range stagePrecedence {
		if diagramStageRowIdentityMatches(relation.From, from) && diagramStageRowIdentityMatches(relation.To, to) {
			matched = append(matched, relation)
		}
	}
	if len(matched) != 1 {
		return nil, nil
	}
	for participantIndex, surfaces := range participantSurfaces {
		for _, alias := range matched[0].From.IdentityAliases() {
			if diagramParticipantSurfaceMatches(surfaces, alias) {
				fromParticipants = append(fromParticipants, participantIndex)
				break
			}
		}
		for _, alias := range matched[0].To.IdentityAliases() {
			if diagramParticipantSurfaceMatches(surfaces, alias) {
				toParticipants = append(toParticipants, participantIndex)
				break
			}
		}
	}
	return fromParticipants, toParticipants
}

func appendUniqueParticipantIndexes(dst []int, values ...int) []int {
	for _, value := range values {
		found := false
		for _, existing := range dst {
			if existing == value {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, value)
		}
	}
	return dst
}

func diagramParticipantEndpointRosterMatches(
	block types.AnswerBlock,
	node, typedEndpoint string,
	labels map[string]string,
	participantSurfaces [][]string,
	evidence []types.EvidenceItem,
) []int {
	matches := make([]int, 0, 1)
	for i, surfaces := range participantSurfaces {
		if diagramParticipantIncidentEndpointMatches(surfaces, typedEndpoint, evidence) &&
			diagramParticipantVisibleEndpointCarriesIdentity(block, surfaces, node, typedEndpoint, labels) {
			matches = append(matches, i)
		}
	}
	return matches
}

// diagramParticipantIdentityVisible is deliberately independent from typed
// relation incidence. A parser-owned operation may prove that an internal
// endpoint belongs to BusContext/MutableState, but that identity bridge cannot
// make the user-requested component disappear from the visual layer.
func diagramParticipantIdentityVisible(
	doc *types.AnswerDocumentV2,
	surfaces []string,
	stagePrecedence []stageauthority.PrecedenceRelation,
) bool {
	if doc == nil {
		return false
	}
	blockCounts := diagramEvidenceBodyEdgeBlockCounts(doc)
	for blockIndex, block := range doc.Blocks {
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		if diagramParticipantBlockHasVisibleNode(block, surfaces) ||
			diagramParticipantBlockHasVisibleSubgraph(block, surfaces) {
			return true
		}
		labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
		anchors := diagramEvidenceEffectiveAnchorsForBlock(doc, blockIndex, blockCounts)
		for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
			fromIdentity, toIdentity, present, conflict := diagramEvidenceEdgeIdentityPair(edge.From, edge.To, anchors)
			if present && !conflict &&
				(diagramParticipantSurfaceListContainsExact(surfaces, fromIdentity) ||
					diagramParticipantSurfaceListContainsExact(surfaces, toIdentity)) {
				// An explicit endpoint identity is model-authored metadata for
				// this visible edge. Unlike an inferred owner/static binding, it
				// is sufficient to bind a business label to the typed identity.
				return true
			}
			if diagramParticipantHasVerifiedStageIncident(
				surfaces,
				diagramParticipantVisibleEndpoint(edge.From, labels),
				diagramParticipantVisibleEndpoint(edge.To, labels),
				stagePrecedence,
			) {
				return true
			}
		}
	}
	return false
}

func diagramParticipantBlockHasVisibleSubgraph(block types.AnswerBlock, surfaces []string) bool {
	if block.Kind != types.BlockDiagram || block.Diagram == nil {
		return false
	}
	for _, line := range strings.Split(block.Diagram.Body, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToLower(trimmed), "subgraph ") {
			continue
		}
		rest := strings.TrimSpace(trimmed[len("subgraph "):])
		if rest == "" {
			continue
		}
		candidates := []string{rest}
		if idx := strings.IndexAny(rest, "[\""); idx > 0 {
			candidates = append(candidates, strings.TrimSpace(rest[:idx]))
		}
		if open := strings.IndexAny(rest, "[\""); open >= 0 {
			label := strings.TrimSpace(rest[open:])
			label = strings.Trim(label, "[](){}\"' ")
			if label != "" {
				candidates = append(candidates, label)
			}
		}
		for _, candidate := range candidates {
			if diagramParticipantSurfaceMatches(surfaces, candidate) {
				return true
			}
		}
	}
	return false
}

func diagramParticipantCoverageCandidateGuidance(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	mismatches []DiagramParticipantCoverageMismatch,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	sourceBindings ...diagramExistingSourceBinding,
) string {
	if rm.DiagramHint == nil || len(mismatches) == 0 {
		return ""
	}
	failed := make(map[string]bool)
	componentSplit := false
	for _, mismatch := range mismatches {
		if mismatch.Issue == DiagramParticipantCoverageTypedEdgeMissing ||
			mismatch.Issue == DiagramParticipantCoverageIdentityMissing ||
			mismatch.Issue == DiagramParticipantCoverageEndpointRetargeted ||
			mismatch.Issue == DiagramParticipantCoverageComponentSplit {
			failed[strings.ToLower(strings.TrimSpace(mismatch.Participant))] = true
		}
		componentSplit = componentSplit || mismatch.Issue == DiagramParticipantCoverageComponentSplit
	}
	if len(failed) == 0 {
		return ""
	}
	for participant := range diagramParticipantLocalOnlyCandidateParticipants(rm, evidence, stagePrecedence) {
		failed[participant] = true
	}
	joinGuidance := ""
	if componentSplit {
		// A bridge can be incident to the already-visible principal component
		// rather than to the participants reported outside it. Publish the same
		// bounded typed roster for the whole requested frontier, but lead with the
		// subset that actually crosses two current visible components. This still
		// creates no edge or wording.
		joinGuidance = diagramParticipantTypedJoinCandidateGuidance(doc, rm, evidence, stagePrecedence, 4, sourceBindings...)
		if joinGuidance != "" {
			// The exact crossing frontier is the smallest actionable repair for a
			// split requested graph. Publishing every local incident candidate in
			// the same turn dilutes that choice and caused repeated non-joining
			// patches. The next deterministic check will publish any remaining local
			// issue after the model-authored join is present.
			return joinDiagramParticipantCandidateGuidance(
				joinGuidance,
				diagramParticipantExistingVisibleEndpointGuidance(doc, rm, mismatches),
			)
		}
	}
	incidentGuidance := flowParticipantTypedIncidentCandidateGuidance(rm, evidence, stagePrecedence, failed, 3)
	return joinDiagramParticipantCandidateGuidance(
		incidentGuidance,
		diagramParticipantExistingVisibleEndpointGuidance(doc, rm, mismatches),
	)
}

// diagramParticipantCoverageCompactCandidateGuidance publishes only the
// smallest executable candidate frontier for a local patch retry. The initial
// authoring prompt and first reject may retain the wider teaching roster; a
// retry needs at most two component-joining choices or one incident choice per
// currently failed participant. The model still selects whether to use one.
func diagramParticipantCoverageCompactCandidateGuidance(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	mismatches []DiagramParticipantCoverageMismatch,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	sourceBindings ...diagramExistingSourceBinding,
) string {
	if rm.DiagramHint == nil || len(mismatches) == 0 {
		return ""
	}
	failed := make(map[string]bool)
	componentSplit := false
	for _, mismatch := range mismatches {
		switch mismatch.Issue {
		case DiagramParticipantCoverageTypedEdgeMissing,
			DiagramParticipantCoverageIdentityMissing,
			DiagramParticipantCoverageEndpointRetargeted:
			failed[strings.ToLower(strings.TrimSpace(mismatch.Participant))] = true
		case DiagramParticipantCoverageComponentSplit:
			componentSplit = true
		}
	}
	if componentSplit {
		return joinDiagramParticipantCandidateGuidance(
			diagramParticipantTypedJoinCandidateGuidance(doc, rm, evidence, stagePrecedence, 4, sourceBindings...),
			diagramParticipantExistingVisibleEndpointGuidance(doc, rm, mismatches),
		)
	}
	if len(failed) == 0 {
		return ""
	}
	for participant := range diagramParticipantLocalOnlyCandidateParticipants(rm, evidence, stagePrecedence) {
		failed[participant] = true
	}
	return joinDiagramParticipantCandidateGuidance(
		flowParticipantTypedIncidentCandidateGuidance(rm, evidence, stagePrecedence, failed, 1),
		diagramParticipantExistingVisibleEndpointGuidance(doc, rm, mismatches),
	)
}

func joinDiagramParticipantCandidateGuidance(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "; ")
}

// diagramParticipantExistingVisibleEndpointGuidance publishes only exact
// Mermaid IDs that the model already authored for a failed typed participant.
// It is syntax reuse guidance, never relation authority: labels are matched by
// exact participant identity surfaces and the selected typed candidate still
// owns relation kind, direction, and canonical technical endpoints.
func diagramParticipantExistingVisibleEndpointGuidance(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	mismatches []DiagramParticipantCoverageMismatch,
) string {
	if doc == nil || rm.DiagramHint == nil || len(mismatches) == 0 {
		return ""
	}
	wanted := make(map[string]bool)
	for _, mismatch := range mismatches {
		switch mismatch.Issue {
		case DiagramParticipantCoverageTypedEdgeMissing,
			DiagramParticipantCoverageIdentityMissing,
			DiagramParticipantCoverageComponentSplit:
			if participant := strings.TrimSpace(mismatch.Participant); participant != "" {
				wanted[strings.ToLower(participant)] = true
			}
		}
	}
	if len(wanted) == 0 {
		return ""
	}

	rows := make([]string, 0, len(wanted))
	for _, participant := range rm.DiagramHint.Participants {
		identity := strings.TrimSpace(participant.Identity)
		if identity == "" || !wanted[strings.ToLower(identity)] {
			continue
		}
		surfaces := []string{identity}
		for _, resolved := range types.DiagramParticipantIdentitySurfaces(rm, participant) {
			if !diagramParticipantSurfaceListContainsExact(surfaces, resolved) {
				surfaces = append(surfaces, resolved)
			}
		}
		ids := make(map[string]bool)
		for _, block := range doc.Blocks {
			if block.Kind != types.BlockDiagram || block.Diagram == nil {
				continue
			}
			for _, raw := range strings.Split(block.Diagram.Body, "\n") {
				line := strings.TrimSpace(raw)
				for _, decl := range mermaidcompat.NodeDeclarationsAll(line) {
					nodeID, label := strings.TrimSpace(decl.Ident), strings.TrimSpace(decl.Label)
					if nodeID != "" &&
						(diagramParticipantSurfaceListContainsExact(surfaces, nodeID) ||
							diagramParticipantSurfaceListContainsExact(surfaces, diagramEvidenceLabelSymbol(label))) {
						ids[nodeID] = true
					}
				}
				if !strings.HasPrefix(strings.ToLower(line), "subgraph ") {
					continue
				}
				rest := strings.TrimSpace(line[len("subgraph "):])
				nodeID, label := mermaidcompat.ParseNodeToken(rest)
				nodeID, label = strings.TrimSpace(nodeID), strings.TrimSpace(label)
				if nodeID == "" {
					continue
				}
				if diagramParticipantSurfaceListContainsExact(surfaces, nodeID) ||
					diagramParticipantSurfaceListContainsExact(surfaces, diagramEvidenceLabelSymbol(label)) {
					ids[nodeID] = true
				}
			}
		}
		if len(ids) == 0 {
			continue
		}
		ordered := make([]string, 0, len(ids))
		for id := range ids {
			ordered = append(ordered, id)
		}
		sort.Strings(ordered)
		encoded := make([]string, 0, len(ordered))
		for _, id := range ordered {
			encoded = append(encoded, strconv.Quote(id))
		}
		rows = append(rows, fmt.Sprintf("existing_visible_participant_endpoint_ids[%s]=[%s]",
			strconv.Quote(identity), strings.Join(encoded, ",")))
	}
	return strings.Join(rows, "; ")
}

// diagramParticipantLocalOnlyCandidateParticipants returns only participants
// that have a citable local operation but are not covered by the requested
// multi-participant relation component.  Publishing these identities beside a
// real repair candidate does not relax coverage: each rendered candidate is
// explicitly marked local-only and must retain its unproven boundary.
func diagramParticipantLocalOnlyCandidateParticipants(
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
) map[string]bool {
	out := make(map[string]bool)
	obligations, allSurfaces := diagramParticipantCandidateObligations(rm)
	if len(obligations) < 2 {
		return out
	}
	relationScope := buildFlowParticipantRelationScope(rm, obligations, allSurfaces, evidence, stagePrecedence)
	for i, obligation := range obligations {
		if i >= len(relationScope.participantLocalOperation) || !relationScope.participantLocalOperation[i] ||
			relationScope.effectiveParticipantCovered(i) {
			continue
		}
		if key := strings.ToLower(strings.TrimSpace(obligation.Identity)); key != "" {
			out[key] = true
		}
	}
	return out
}

type diagramParticipantVisibleComponentIndex struct {
	blockID       string
	nodeComponent map[string]int
	labels        map[string]string
	anchors       []types.DiagramEdgeAnchor
}

// diagramParticipantTypedJoinCandidateGuidance publishes only candidates that
// cross two components already visible in the current model-authored diagram.
// The crossing predicate is computed from parsed node IDs, typed anchor
// identities, and the analyzer's typed participant surfaces; it never reads
// labels or prose as relation authority and never chooses an edge for the
// model.
func diagramParticipantTypedJoinCandidateGuidance(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	limit int,
	sourceBindings ...diagramExistingSourceBinding,
) string {
	candidates := diagramParticipantTypedJoinCandidates(doc, rm, evidence, stagePrecedence, limit, sourceBindings...)
	rows := make([]string, 0, len(candidates))
	for i, candidate := range candidates {
		rows = append(rows, fmt.Sprintf("typed_join_candidate[%d]=%s", i+1,
			renderDiagramParticipantTypedIncidentCandidate(candidate, rm.Language)))
	}
	return strings.Join(rows, "; ")
}

func diagramParticipantTypedJoinCandidates(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	limit int,
	sourceBindings ...diagramExistingSourceBinding,
) []diagramParticipantTypedIncidentCandidate {
	if doc == nil || rm.DiagramHint == nil || limit <= 0 {
		return nil
	}
	obligations, allSurfaces := diagramParticipantCandidateObligations(rm)
	if len(obligations) < 2 {
		return nil
	}
	requestedRelationEvidence := diagramRequestedRelationEvidenceForRequest(evidence, rm)
	sourceBinding := diagramExistingSourceBinding{evidence: evidence}
	if len(sourceBindings) > 0 {
		sourceBinding = sourceBindings[0]
	}
	indexes := diagramParticipantVisibleComponentIndexes(doc, requestedRelationEvidence, stagePrecedence, sourceBinding)
	if len(indexes) == 0 {
		return nil
	}
	relationScope := buildFlowParticipantRelationScope(rm, obligations, allSurfaces, evidence, stagePrecedence)
	// Build the complete internal candidate pool, then bound only the exact
	// crossing rows published to the model. This avoids hiding a useful bridge
	// behind three higher-ranked local incident edges.
	poolLimit := len(evidence) + len(stagePrecedence) + 1
	if poolLimit < 8 {
		poolLimit = 8
	}
	seen := make(map[string]bool)
	pool := make([]diagramParticipantTypedIncidentCandidate, 0, poolLimit)
	for obligationIndex, obligation := range obligations {
		candidates := diagramParticipantTypedIncidentCandidateValuesWithScope(
			rm, obligation, evidence, stagePrecedence, poolLimit,
			obligations, allSurfaces, obligationIndex, relationScope,
		)
		for _, candidate := range candidates {
			key := strings.ToLower(candidate.participant + "\x00" + string(candidate.relation) + "\x00" +
				candidate.from + "\x00" + candidate.to + "\x00" + candidate.participantEndpointSide)
			if seen[key] {
				continue
			}
			seen[key] = true
			pool = append(pool, candidate)
		}
	}
	// Preserve the established one-edge frontier first. It is the smallest
	// exact repair and keeps existing replacement leases stable.
	out := make([]diagramParticipantTypedIncidentCandidate, 0, limit)
	for _, candidate := range pool {
		participantIndex := -1
		for i, obligation := range obligations {
			if strings.EqualFold(strings.TrimSpace(obligation.Identity), strings.TrimSpace(candidate.participant)) {
				participantIndex = i
				break
			}
		}
		if participantIndex < 0 ||
			!diagramParticipantTypedCandidateCrossesVisibleComponents(candidate, allSurfaces[participantIndex], indexes) {
			continue
		}
		out = append(out, candidate)
		if len(out) >= limit {
			return out
		}
	}
	if len(out) > 0 {
		return out
	}

	// A complete typed relation may need two or more already-proved edges
	// through a technical handoff node that is not yet visible. No individual
	// edge crosses the current visible islands in that shape, so the historical
	// single-edge predicate silently accepted a disconnected answer. Resolve a
	// bounded shortest path over exact typed endpoint identities instead. The
	// path is only a model-selectable candidate roster: it does not choose node
	// IDs, visible labels, layout, or a conclusion, and ambiguity still fails
	// closed.
	return diagramParticipantTypedMultiEdgeJoinCandidates(pool, obligations, allSurfaces, indexes, limit)
}

const maxDiagramParticipantTypedJoinPathEdges = 4

type diagramParticipantTypedJoinGraphEdge struct {
	from      int
	to        int
	candidate diagramParticipantTypedIncidentCandidate
}

func diagramParticipantTypedMultiEdgeJoinCandidates(
	pool []diagramParticipantTypedIncidentCandidate,
	obligations []types.DiagramParticipantHint,
	allSurfaces [][]string,
	indexes []diagramParticipantVisibleComponentIndex,
	limit int,
) []diagramParticipantTypedIncidentCandidate {
	if len(pool) < 2 || len(obligations) < 2 || len(indexes) == 0 || limit < 2 {
		return nil
	}
	participantSurfaces := func(candidate diagramParticipantTypedIncidentCandidate) []string {
		for i, obligation := range obligations {
			if i < len(allSurfaces) && strings.EqualFold(
				strings.TrimSpace(obligation.Identity), strings.TrimSpace(candidate.participant),
			) {
				return allSurfaces[i]
			}
		}
		return nil
	}
	for _, index := range indexes {
		groups := make([]string, 0, len(pool)*2)
		groupFor := func(identity string) int {
			identity = strings.TrimSpace(identity)
			if identity == "" {
				return -1
			}
			for i, current := range groups {
				if diagramParticipantTypedIdentityEquivalent(current, identity) {
					return i
				}
			}
			groups = append(groups, identity)
			return len(groups) - 1
		}
		edges := make([]diagramParticipantTypedJoinGraphEdge, 0, len(pool))
		groupComponents := make([]map[int]bool, 0, len(pool)*2)
		ensureComponentSlots := func() {
			for len(groupComponents) < len(groups) {
				groupComponents = append(groupComponents, make(map[int]bool))
			}
		}
		for _, candidate := range pool {
			from, to := groupFor(candidate.from), groupFor(candidate.to)
			if from < 0 || to < 0 || from == to {
				continue
			}
			ensureComponentSlots()
			for component := range diagramParticipantVisibleComponentsForIdentity(index, candidate.from) {
				groupComponents[from][component] = true
			}
			for component := range diagramParticipantVisibleComponentsForIdentity(index, candidate.to) {
				groupComponents[to][component] = true
			}
			participantComponents := diagramParticipantVisibleComponentsForParticipant(index, participantSurfaces(candidate))
			switch candidate.participantEndpointSide {
			case "from":
				for component := range participantComponents {
					groupComponents[from][component] = true
				}
			case "to":
				for component := range participantComponents {
					groupComponents[to][component] = true
				}
				// from_or_to is deliberately not projected onto both endpoints. Its
				// display side is ambiguous, so it cannot create a multi-edge hard
				// repair path; exact identity matches above remain usable.
			}
			edges = append(edges, diagramParticipantTypedJoinGraphEdge{from: from, to: to, candidate: candidate})
		}
		if len(edges) < 2 || len(groups) < 3 {
			continue
		}
		adjacency := make([][]int, len(groups))
		for edgeIndex, edge := range edges {
			adjacency[edge.from] = append(adjacency[edge.from], edgeIndex)
			adjacency[edge.to] = append(adjacency[edge.to], edgeIndex)
		}
		type state struct {
			group int
			path  []int
		}
		for startGroup, startComponents := range groupComponents {
			if len(startComponents) == 0 {
				continue
			}
			for _, startComponent := range diagramParticipantSortedComponentIDs(startComponents) {
				queue := []state{{group: startGroup}}
				bestDepth := map[int]int{startGroup: 0}
				for len(queue) > 0 {
					current := queue[0]
					queue = queue[1:]
					if len(current.path) >= maxDiagramParticipantTypedJoinPathEdges {
						continue
					}
					for _, edgeIndex := range adjacency[current.group] {
						edge := edges[edgeIndex]
						next := edge.from
						if next == current.group {
							next = edge.to
						}
						path := append(append([]int(nil), current.path...), edgeIndex)
						for _, component := range diagramParticipantSortedComponentIDs(groupComponents[next]) {
							if component == startComponent || len(path) < 2 || len(path) > limit {
								continue
							}
							out := make([]diagramParticipantTypedIncidentCandidate, 0, len(path))
							for _, selected := range path {
								out = append(out, edges[selected].candidate)
							}
							return out
						}
						if prior, seen := bestDepth[next]; seen && prior <= len(path) {
							continue
						}
						bestDepth[next] = len(path)
						queue = append(queue, state{group: next, path: path})
					}
				}
			}
		}
	}
	return nil
}

func diagramParticipantSortedComponentIDs(values map[int]bool) []int {
	out := make([]int, 0, len(values))
	for value := range values {
		out = append(out, value)
	}
	sort.Ints(out)
	return out
}

func diagramParticipantVisibleComponentIndexes(
	doc *types.AnswerDocumentV2,
	requestedRelationEvidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	sourceBinding diagramExistingSourceBinding,
) []diagramParticipantVisibleComponentIndex {
	if doc == nil {
		return nil
	}
	blockCounts := diagramEvidenceBodyEdgeBlockCounts(doc)
	out := make([]diagramParticipantVisibleComponentIndex, 0)
	for blockIndex := range doc.Blocks {
		block := &doc.Blocks[blockIndex]
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		anchors := diagramEvidenceEffectiveAnchorsForBlock(doc, blockIndex, blockCounts)
		typedRelations := diagramTypedAnchorRelationSet(anchors)
		labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
		nodeIndex := make(map[string]int)
		ordered := make([]string, 0)
		parent := make([]int, 0)
		ensureNode := func(raw string) int {
			key := strings.ToLower(strings.TrimSpace(raw))
			if index, ok := nodeIndex[key]; ok {
				return index
			}
			index := len(ordered)
			nodeIndex[key] = index
			ordered = append(ordered, key)
			parent = append(parent, index)
			return index
		}
		var find func(int) int
		find = func(v int) int {
			if parent[v] != v {
				parent[v] = find(parent[v])
			}
			return parent[v]
		}
		union := func(a, b int) {
			a, b = find(a), find(b)
			if a != b {
				parent[b] = a
			}
		}
		occurrences := make(map[string]int)
		for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
			key := diagramEvidenceEdgeKey(edge.From, edge.To)
			occurrence := occurrences[key]
			occurrences[key]++
			if !diagramHasValidTypedRelation(typedRelations[diagramEvidenceEdgeKey(edge.From, edge.To)]) {
				continue
			}
			if !diagramParticipantEdgeHasRequestedRelationAuthority(
				edge.From, edge.To, occurrence, anchors, labels, requestedRelationEvidence, stagePrecedence, sourceBinding,
			) {
				continue
			}
			union(ensureNode(edge.From), ensureNode(edge.To))
		}
		if len(ordered) == 0 {
			continue
		}
		components := make(map[string]int, len(ordered))
		for i, node := range ordered {
			components[node] = find(i)
		}
		out = append(out, diagramParticipantVisibleComponentIndex{
			blockID: strings.TrimSpace(block.ID), nodeComponent: components,
			labels: labels, anchors: anchors,
		})
	}
	return out
}

func diagramParticipantTypedCandidateCrossesVisibleComponents(
	candidate diagramParticipantTypedIncidentCandidate,
	participantSurfaces []string,
	indexes []diagramParticipantVisibleComponentIndex,
) bool {
	for _, index := range indexes {
		participantComponents := diagramParticipantVisibleComponentsForParticipant(index, participantSurfaces)
		if len(participantComponents) == 0 {
			continue
		}
		fromComponents := diagramParticipantVisibleComponentsForIdentity(index, candidate.from)
		toComponents := diagramParticipantVisibleComponentsForIdentity(index, candidate.to)
		switch candidate.participantEndpointSide {
		case "from":
			fromComponents = participantComponents
		case "to":
			toComponents = participantComponents
		case "from_or_to":
			if diagramParticipantComponentSetsDiffer(participantComponents, toComponents) ||
				diagramParticipantComponentSetsDiffer(fromComponents, participantComponents) {
				return true
			}
			continue
		default:
			continue
		}
		if diagramParticipantComponentSetsDiffer(fromComponents, toComponents) {
			return true
		}
	}
	return false
}

func diagramParticipantVisibleComponentsForParticipant(
	index diagramParticipantVisibleComponentIndex,
	surfaces []string,
) map[int]bool {
	out := make(map[int]bool)
	for node, component := range index.nodeComponent {
		if diagramParticipantEndpointExplicitlyDisplaysIdentity(surfaces, node, index.labels) {
			out[component] = true
		}
	}
	return out
}

func diagramParticipantVisibleComponentsForIdentity(
	index diagramParticipantVisibleComponentIndex,
	identity string,
) map[int]bool {
	out := make(map[int]bool)
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return out
	}
	add := func(node string) {
		if component, ok := index.nodeComponent[strings.ToLower(strings.TrimSpace(node))]; ok {
			out[component] = true
		}
	}
	for _, anchor := range index.anchors {
		if diagramParticipantTypedIdentityEquivalent(identity, anchor.FromIdentity) {
			add(anchor.FromNode)
		}
		if diagramParticipantTypedIdentityEquivalent(identity, anchor.ToIdentity) {
			add(anchor.ToNode)
		}
	}
	for node := range index.nodeComponent {
		if diagramParticipantTypedIdentityEquivalent(identity, node) ||
			diagramParticipantTypedIdentityEquivalent(identity, index.labels[node]) {
			add(node)
		}
	}
	return out
}

func diagramParticipantTypedIdentityEquivalent(left, right string) bool {
	left, right = strings.TrimSpace(left), strings.TrimSpace(right)
	return left != "" && right != "" &&
		(strings.EqualFold(left, right) || types.AnswerCodeIdentitySurfacesEquivalent(left, right))
}

func diagramParticipantComponentSetsDiffer(left, right map[int]bool) bool {
	for leftComponent := range left {
		for rightComponent := range right {
			if leftComponent != rightComponent {
				return true
			}
		}
	}
	return false
}

// FlowParticipantTypedIncidentCandidateGuidance publishes the same bounded,
// typed participant-to-endpoint choices used by the hard participant gate,
// but early enough for first-pass authoring. It is deliberately a candidate
// roster: it does not choose a row, create a visible edge, assign Mermaid node
// IDs on the model's behalf, or change the relation/boundary decision.
//
// Keeping this exported seam in the tool package prevents prompt construction
// from growing a second language-specific endpoint matcher that can drift from
// validation. No request prose or answer text participates.
func FlowParticipantTypedIncidentCandidateGuidance(
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	limitPerParticipant int,
) string {
	return flowParticipantTypedIncidentCandidateGuidance(rm, evidence, stagePrecedence, nil, limitPerParticipant)
}

func flowParticipantTypedIncidentCandidateGuidance(
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	participants map[string]bool,
	limitPerParticipant int,
) string {
	if rm.DiagramHint == nil || limitPerParticipant <= 0 {
		return ""
	}
	obligations, allSurfaces := diagramParticipantCandidateObligations(rm)
	if len(obligations) == 0 {
		return ""
	}
	relationScope := buildFlowParticipantRelationScope(rm, obligations, allSurfaces, evidence, stagePrecedence)
	rows := make([]string, 0, len(rm.DiagramHint.Participants)*limitPerParticipant)
	for obligationIndex, obligation := range obligations {
		participant := strings.TrimSpace(obligation.Identity)
		if participants != nil && !participants[strings.ToLower(participant)] {
			continue
		}
		candidates := diagramParticipantTypedIncidentCandidatesWithScope(
			rm, obligation, evidence, stagePrecedence, limitPerParticipant,
			obligations, allSurfaces, obligationIndex, relationScope,
		)
		for i, candidate := range candidates {
			rows = append(rows, fmt.Sprintf("typed_candidate[%s][%d]=%s", participant, i+1, candidate))
		}
	}
	return strings.Join(rows, "; ")
}

// diagramRelationRepairLocalCandidateGuidance returns a globally bounded
// subset of local-only participant operations for a relation-authority retry.
// The initial authoring prompt may publish a wider roster; a local retry needs
// only enough precise alternatives to avoid deleting every useful relation
// when one speculative edge pair failed. Candidates remain optional and retain
// their unproven requested-relation boundary.
func diagramRelationRepairLocalCandidateGuidance(
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	totalLimit int,
) string {
	if rm.DiagramHint == nil || totalLimit <= 0 {
		return ""
	}
	localParticipants := diagramParticipantLocalOnlyCandidateParticipants(rm, evidence, stagePrecedence)
	if len(localParticipants) == 0 {
		return ""
	}
	obligations, allSurfaces := diagramParticipantCandidateObligations(rm)
	relationScope := buildFlowParticipantRelationScope(rm, obligations, allSurfaces, evidence, stagePrecedence)
	rows := make([]string, 0, min(totalLimit, len(localParticipants)))
	for obligationIndex, obligation := range obligations {
		participant := strings.TrimSpace(obligation.Identity)
		if !localParticipants[strings.ToLower(participant)] {
			continue
		}
		candidates := diagramParticipantTypedIncidentCandidateValuesWithScope(
			rm, obligation, evidence, stagePrecedence, 1,
			obligations, allSurfaces, obligationIndex, relationScope,
		)
		if len(candidates) == 0 {
			continue
		}
		rows = append(rows, fmt.Sprintf(
			"typed_candidate[%s][1]=%s",
			participant,
			renderDiagramParticipantTypedIncidentCandidate(candidates[0], rm.Language),
		))
		if len(rows) >= totalLimit {
			break
		}
	}
	return strings.Join(rows, "; ")
}

// diagramRelationRepairAllowedAdditions projects the same exact typed
// relation providers into machine-readable lease permissions. Unlike the
// nearby rendered candidate guidance, this value is never parsed from text:
// stage authority and typed evidence construct it directly. The model still
// chooses whether to use a row and owns node ids, labels, and layout.
func diagramRelationRepairAllowedAdditions(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	blockIDs []string,
	exactCandidates []preEmitStandaloneRelationRepairCandidate,
	totalLimit int,
) []types.AnswerDiagramRelationRepairCandidate {
	if totalLimit <= 0 {
		return nil
	}
	targets := make([]string, 0, len(blockIDs))
	targetSeen := make(map[string]bool, len(blockIDs))
	for _, blockID := range blockIDs {
		blockID = strings.TrimSpace(blockID)
		if blockID == "" || targetSeen[blockID] {
			continue
		}
		targetSeen[blockID] = true
		targets = append(targets, blockID)
	}
	sort.Strings(targets)
	if len(targets) == 0 {
		return nil
	}
	seen := make(map[string]int)
	out := make([]types.AnswerDiagramRelationRepairCandidate, 0, totalLimit)
	for _, candidate := range exactCandidates {
		if !candidate.relation.IsValid() || strings.TrimSpace(candidate.from) == "" ||
			strings.TrimSpace(candidate.to) == "" || strings.TrimSpace(candidate.source) == "" {
			continue
		}
		// The checkout provider is the closed authority for precedence whose
		// two endpoints are both verified read stages. A generic evidence row
		// may compress an ordered membership list into first -> last; do not
		// publish that lossy transitive tuple beside the provider's exact
		// adjacent repair choices.
		if candidate.relation == types.DiagramRelPrecedence &&
			diagramVerifiedStageEndpointPair(stagePrecedence, candidate.from, candidate.to) &&
			!diagramStagePrecedenceHasTypedAuthority(stagePrecedence, candidate.from, candidate.to) {
			continue
		}
		for _, blockID := range candidate.blockIDs {
			blockID = strings.TrimSpace(blockID)
			if !targetSeen[blockID] {
				continue
			}
			row := types.AnswerDiagramRelationRepairCandidate{
				BlockID: blockID, RelationKind: candidate.relation,
				FromIdentity: strings.TrimSpace(candidate.from), ToIdentity: strings.TrimSpace(candidate.to),
				EvidenceID: strings.TrimSpace(candidate.evidenceID),
				Source:     strings.TrimSpace(candidate.source),
			}
			bindDiagramRelationRepairCandidateTechnicalNodeIDs(&row)
			bindDiagramRelationRepairCandidateExistingTypedNodeIDs(&row, doc, evidence)
			bindDiagramRelationRepairCandidateExistingStageNodeIDs(&row, doc, stagePrecedence)
			key := strings.ToLower(row.BlockID + "\x00" + string(row.RelationKind) + "\x00" +
				row.FromIdentity + "\x00" + row.ToIdentity + "\x00" + row.EvidenceID)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = len(out)
			out = append(out, row)
			if len(out) >= totalLimit {
				return out
			}
		}
	}

	typed := make([]diagramParticipantTypedIncidentCandidate, 0, len(stagePrecedence)+4)
	for _, relation := range stagePrecedence {
		typed = append(typed, diagramParticipantTypedIncidentCandidate{
			relation: types.DiagramRelPrecedence,
			from:     strings.TrimSpace(relation.From.AgentValue),
			to:       strings.TrimSpace(relation.To.AgentValue),
			location: fmt.Sprintf("%s:%d-%d", relation.SourceFile, relation.LineStart, relation.LineEnd),
		})
	}
	if rm.DiagramHint != nil {
		obligations, allSurfaces := diagramParticipantCandidateObligations(rm)
		relationScope := buildFlowParticipantRelationScope(rm, obligations, allSurfaces, evidence, stagePrecedence)
		for i, obligation := range obligations {
			typed = append(typed, diagramParticipantTypedIncidentCandidateValuesWithScope(
				rm, obligation, evidence, stagePrecedence, 2,
				obligations, allSurfaces, i, relationScope,
			)...)
		}
	}
	sort.SliceStable(typed, func(i, j int) bool {
		left, right := typed[i], typed[j]
		if left.relation != right.relation {
			return left.relation < right.relation
		}
		if left.from != right.from {
			return left.from < right.from
		}
		if left.to != right.to {
			return left.to < right.to
		}
		return left.location < right.location
	})

	normalizeParticipantSides := func() {
		for rowIndex := range out {
			for _, candidate := range typed {
				if out[rowIndex].RelationKind != candidate.relation ||
					!strings.EqualFold(strings.TrimSpace(out[rowIndex].FromIdentity), strings.TrimSpace(candidate.from)) ||
					!strings.EqualFold(strings.TrimSpace(out[rowIndex].ToIdentity), strings.TrimSpace(candidate.to)) {
					continue
				}
				bindDiagramRelationRepairCandidateParticipantNodes(&out[rowIndex], doc, rm, candidate)
			}
		}
	}
	for _, candidate := range typed {
		if !candidate.relation.IsValid() || strings.TrimSpace(candidate.from) == "" ||
			strings.TrimSpace(candidate.to) == "" || strings.TrimSpace(candidate.location) == "" {
			continue
		}
		for _, blockID := range targets {
			row := newDiagramRelationRepairCandidate(blockID, candidate)
			bindDiagramRelationRepairCandidateParticipantNodes(&row, doc, rm, candidate)
			bindDiagramRelationRepairCandidateExistingTypedNodeIDs(&row, doc, evidence)
			key := strings.ToLower(row.BlockID + "\x00" + string(row.RelationKind) + "\x00" +
				row.FromIdentity + "\x00" + row.ToIdentity)
			if index, exists := seen[key]; exists {
				mergeDiagramRelationRepairCandidateNodeIDs(&out[index], row)
				continue
			}
			seen[key] = len(out)
			out = append(out, row)
			if len(out) >= totalLimit {
				normalizeParticipantSides()
				for i := range out {
					bindDiagramRelationRepairCandidateExistingTypedNodeIDs(&out[i], doc, evidence)
					bindDiagramRelationRepairCandidateExistingStageNodeIDs(&out[i], doc, stagePrecedence)
				}
				return out
			}
		}
	}
	normalizeParticipantSides()
	for i := range out {
		bindDiagramRelationRepairCandidateExistingTypedNodeIDs(&out[i], doc, evidence)
		bindDiagramRelationRepairCandidateExistingStageNodeIDs(&out[i], doc, stagePrecedence)
	}
	return out
}

// newDiagramRelationRepairCandidate is the single typed tuple constructor for
// ordinary relation retries and participant-coverage retries. Qualified or
// path-like endpoint identities receive the same deterministic Mermaid-safe
// carriers on every lane before any independently authorized participant-side
// display aliases are added. It does not choose a relation or visible edge.
func newDiagramRelationRepairCandidate(
	blockID string,
	candidate diagramParticipantTypedIncidentCandidate,
) types.AnswerDiagramRelationRepairCandidate {
	row := types.AnswerDiagramRelationRepairCandidate{
		BlockID: blockID, RelationKind: candidate.relation,
		FromIdentity: strings.TrimSpace(candidate.from), ToIdentity: strings.TrimSpace(candidate.to),
		Source: strings.TrimSpace(candidate.location),
	}
	bindDiagramRelationRepairCandidateTechnicalNodeIDs(&row)
	return row
}

// bindDiagramRelationRepairCandidateTechnicalNodeIDs publishes the one stable
// syntax-safe alias for each exact typed endpoint when Mermaid cannot use that
// identity as a portable node ID. It reads no request prose, model prose,
// visible labels, messages, or inferred topology. The model remains free to
// use or ignore these endpoint carriers and still authors every visible label
// and relation choice.
func bindDiagramRelationRepairCandidateTechnicalNodeIDs(row *types.AnswerDiagramRelationRepairCandidate) {
	if row == nil {
		return
	}
	fromIdentity := strings.TrimSpace(row.FromIdentity)
	toIdentity := strings.TrimSpace(row.ToIdentity)
	if alias := mermaidcompat.CanonicalFlowchartNodeID(fromIdentity); alias != "" && alias != fromIdentity {
		row.FromNodeIDs = append(row.FromNodeIDs, alias)
	}
	if alias := mermaidcompat.CanonicalFlowchartNodeID(toIdentity); alias != "" && alias != toIdentity {
		row.ToNodeIDs = append(row.ToNodeIDs, alias)
	}
}

// bindDiagramRelationRepairCandidateExistingTypedNodeIDs carries a Mermaid
// node alias only when the current block declares it and the accepted evidence
// resolves that declaration to one unique code identity on the candidate's
// exact endpoint side. This makes an executable repair use the same alias
// authority as the ordinary relation validator instead of forcing the model to
// create a duplicate technical node. Message payloads, request text, answer
// prose, and fuzzy label similarity never participate. A class/owner label is
// deliberately insufficient for one of its methods: only equivalent or
// unambiguous qualified/unqualified identity surfaces are admitted.
func bindDiagramRelationRepairCandidateExistingTypedNodeIDs(
	row *types.AnswerDiagramRelationRepairCandidate,
	doc *types.AnswerDocumentV2,
	evidence []types.EvidenceItem,
) {
	if row == nil || doc == nil || len(evidence) == 0 ||
		strings.TrimSpace(row.BlockID) == "" {
		return
	}
	appendUnique := func(values []string, additions ...string) []string {
		seen := make(map[string]bool, len(values)+len(additions))
		out := make([]string, 0, len(values)+len(additions))
		for _, raw := range append(append([]string(nil), values...), additions...) {
			value := strings.TrimSpace(raw)
			key := value
			if value == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, value)
		}
		sort.Strings(out)
		return out
	}
	binds := func(resolved, endpoint string) bool {
		return types.AnswerCodeIdentitySurfacesEquivalent(resolved, endpoint) ||
			types.AnswerCodeIdentitySurfacesCompatible(resolved, endpoint)
	}
	// An existing declaration may carry a qualified presentation identity
	// while the selected typed relation uses the exact short endpoint recorded
	// by evidence (for example `agent.buildAnalysisIR` versus
	// `buildAnalysisIR`). The ordinary relation validator already treats those
	// surfaces as compatible, but diagramEvidenceExactNodeIdentity deliberately
	// requires an equivalent evidence spelling. Bridge that representational
	// split only inside this candidate's exact endpoint seat: the endpoint must
	// itself appear in citable evidence, and exactly one identity candidate in
	// the declaration may bind it. Multiple compatible qualified identities
	// remain ambiguous and owner-only labels still cannot stand for a method.
	declaredNodeBindsEndpoint := func(nodeID string, labels map[string]string, endpoint string) bool {
		if resolved, ok := diagramEvidenceExactNodeIdentity(nodeID, labels, evidence); ok {
			return binds(resolved, endpoint)
		}
		if !diagramEvidenceIdentityAppearsExactly(evidence, endpoint) {
			return false
		}
		label := strings.TrimSpace(labels[strings.ToLower(strings.TrimSpace(nodeID))])
		if label == "" {
			return false
		}
		matches := make([]string, 0, 1)
		for _, candidate := range diagramEvidenceLabelIdentityCandidates(label) {
			if !binds(candidate, endpoint) {
				continue
			}
			duplicate := false
			for _, existing := range matches {
				if types.AnswerCodeIdentitySurfacesEquivalent(existing, candidate) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				matches = append(matches, candidate)
			}
		}
		return len(matches) == 1
	}
	for _, block := range doc.Blocks {
		if strings.TrimSpace(block.ID) != strings.TrimSpace(row.BlockID) ||
			block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		var fromMatches, toMatches []string
		for _, declaration := range diagramExplicitSourceNodeDeclarations(block.Diagram.Body, block.Diagram.Kind) {
			nodeID := declaration.ID
			// The code-identity resolver keeps its existing lookup dialect, but
			// receives only this exact source declaration (no case-colliding peer).
			labels := map[string]string{strings.ToLower(nodeID): declaration.Label}
			if declaredNodeBindsEndpoint(nodeID, labels, row.FromIdentity) {
				fromMatches = append(fromMatches, nodeID)
			}
			if declaredNodeBindsEndpoint(nodeID, labels, row.ToIdentity) {
				toMatches = append(toMatches, nodeID)
			}
		}
		// A short endpoint such as collect_files may be compatible with more
		// than one qualified declaration. Do not let that tail match choose an
		// alias; an executable permission is added only for one unique node.
		if len(fromMatches) == 1 {
			row.FromNodeIDs = appendUnique(row.FromNodeIDs, fromMatches[0])
		}
		if len(toMatches) == 1 {
			row.ToNodeIDs = appendUnique(row.ToNodeIDs, toMatches[0])
		}
	}
}

// bindDiagramRelationRepairCandidateExistingStageNodeIDs publishes every
// exact, already-declared sequence participant that denotes the verified read
// stage on one side of a precedence candidate. Multiple declarations are a
// model-owned presentation choice, not an ambiguity the system may resolve:
// the lease therefore carries the complete executable choice set while the
// atomic patch executor continues to fail closed if the model uses an
// undeclared alias. Request prose, answer prose, message labels, and display
// similarity never participate.
func bindDiagramRelationRepairCandidateExistingStageNodeIDs(
	row *types.AnswerDiagramRelationRepairCandidate,
	doc *types.AnswerDocumentV2,
	stagePrecedence []stageauthority.PrecedenceRelation,
) {
	if row == nil || doc == nil || row.RelationKind != types.DiagramRelPrecedence ||
		len(stagePrecedence) == 0 || strings.TrimSpace(row.BlockID) == "" {
		return
	}
	fromStage, fromOK := atomicSequenceUniqueStageIdentity(stagePrecedence, row.FromIdentity)
	toStage, toOK := atomicSequenceUniqueStageIdentity(stagePrecedence, row.ToIdentity)
	if !fromOK && !toOK {
		return
	}

	exactUnique := func(values []string) []string {
		seen := make(map[string]bool, len(values))
		out := make([]string, 0, len(values))
		for _, raw := range values {
			value := strings.TrimSpace(raw)
			if value == "" || seen[value] {
				continue
			}
			seen[value] = true
			out = append(out, value)
		}
		sort.Strings(out)
		return out
	}
	retainDeclaredAndAppend := func(current, matches []string, declared map[string]bool) []string {
		if len(matches) == 0 {
			return current
		}
		out := make([]string, 0, len(current)+len(matches))
		for _, value := range current {
			value = strings.TrimSpace(value)
			if declared[value] {
				out = append(out, value)
			}
		}
		out = append(out, matches...)
		return exactUnique(out)
	}

	for _, block := range doc.Blocks {
		if strings.TrimSpace(block.ID) != strings.TrimSpace(row.BlockID) ||
			block.Kind != types.BlockDiagram || block.Diagram == nil ||
			types.MermaidBodySyntaxFamily(block.Diagram.Body) != types.MermaidSyntaxSequence {
			continue
		}
		declared := make(map[string]bool)
		var fromMatches, toMatches []string
		for _, line := range strings.Split(block.Diagram.Body, "\n") {
			for _, declaration := range mermaidcompat.SequenceParticipantDeclarations(line) {
				ident := strings.TrimSpace(declaration.Ident)
				if ident == "" {
					continue
				}
				declared[ident] = true
				matchesStage := func(target string, ok bool) bool {
					if !ok {
						return false
					}
					if stage, matched := atomicSequenceUniqueStageIdentity(stagePrecedence, ident); matched && stage == target {
						return true
					}
					stage, matched := atomicSequenceUniqueStageIdentity(stagePrecedence, declaration.Label)
					return matched && stage == target
				}
				if matchesStage(fromStage, fromOK) {
					fromMatches = append(fromMatches, ident)
				}
				if matchesStage(toStage, toOK) {
					toMatches = append(toMatches, ident)
				}
			}
		}
		row.FromNodeIDs = retainDeclaredAndAppend(row.FromNodeIDs, fromMatches, declared)
		row.ToNodeIDs = retainDeclaredAndAppend(row.ToNodeIDs, toMatches, declared)
	}
}

func mergeDiagramRelationRepairCandidateNodeIDs(
	target *types.AnswerDiagramRelationRepairCandidate,
	source types.AnswerDiagramRelationRepairCandidate,
) {
	if target == nil {
		return
	}
	merge := func(left, right []string) []string {
		seen := make(map[string]bool, len(left)+len(right))
		out := make([]string, 0, len(left)+len(right))
		for _, raw := range append(append([]string(nil), left...), right...) {
			value := strings.TrimSpace(raw)
			key := value
			if value == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, value)
		}
		sort.Strings(out)
		return out
	}
	target.FromNodeIDs = merge(target.FromNodeIDs, source.FromNodeIDs)
	target.ToNodeIDs = merge(target.ToNodeIDs, source.ToNodeIDs)
}

// bindDiagramRelationRepairCandidateParticipantNodes carries only the exact
// display-side permission already minted by the typed participant provider.
// It never derives an endpoint from Mermaid messages or reader wording. An
// exact pre-existing declaration is the sole permission on the mapped side;
// the participant identity is a stable fallback only when no such declaration
// exists. Technical endpoint identities remain byte-preserved in the sibling
// edge anchor, so excluding their generated aliases from the mapped visible
// side loses no evidence and prevents one participant from splitting into a
// second implicit Mermaid node during repair.
func bindDiagramRelationRepairCandidateParticipantNodes(
	row *types.AnswerDiagramRelationRepairCandidate,
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	candidate diagramParticipantTypedIncidentCandidate,
) {
	if row == nil || strings.TrimSpace(candidate.participant) == "" {
		return
	}
	nodeIDs := diagramParticipantExactVisibleEndpointIDs(
		doc, rm, candidate.participant, row.BlockID,
	)
	if len(nodeIDs) == 0 {
		nodeIDs = []string{strings.TrimSpace(candidate.participant)}
	}
	switch strings.TrimSpace(candidate.participantEndpointSide) {
	case "from":
		row.FromNodeIDs = append([]string(nil), nodeIDs...)
	case "to":
		row.ToNodeIDs = append([]string(nil), nodeIDs...)
	case "from_or_to":
		row.FromNodeIDs = append(row.FromNodeIDs, nodeIDs...)
		row.ToNodeIDs = append(row.ToNodeIDs, nodeIDs...)
	}
}

// bindDiagramRelationRepairCandidateParticipantAndExistingNodeIDs keeps the
// participant-only producer on the same executable alias contract as ordinary
// relation repair. A request participant may be the short endpoint
// (`buildAnalysisIR`) while an already-authored declaration carries its exact
// qualified evidence identity (`agent.buildAnalysisIR`). The participant
// mapper intentionally understands only request identities, so the second
// step rebinds unique evidence-backed declarations before the lease freezes.
// Both steps read typed structures only; neither inspects message/prose labels
// nor chooses a visible edge.
func bindDiagramRelationRepairCandidateParticipantAndExistingNodeIDs(
	row *types.AnswerDiagramRelationRepairCandidate,
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	candidate diagramParticipantTypedIncidentCandidate,
	evidence []types.EvidenceItem,
) {
	bindDiagramRelationRepairCandidateParticipantNodes(row, doc, rm, candidate)
	bindDiagramRelationRepairCandidateExistingTypedNodeIDs(row, doc, evidence)
}

func diagramParticipantExactVisibleEndpointIDs(
	doc *types.AnswerDocumentV2,
	rm types.RequestModel,
	participantIdentity string,
	blockID string,
) []string {
	if doc == nil || rm.DiagramHint == nil || strings.TrimSpace(participantIdentity) == "" {
		return nil
	}
	var surfaces []string
	for _, participant := range rm.DiagramHint.Participants {
		if !strings.EqualFold(strings.TrimSpace(participant.Identity), strings.TrimSpace(participantIdentity)) {
			continue
		}
		surfaces = append(surfaces, strings.TrimSpace(participant.Identity))
		surfaces = append(surfaces, types.DiagramParticipantIdentitySurfaces(rm, participant)...)
		break
	}
	if len(surfaces) == 0 {
		return nil
	}
	ids := make(map[string]string)
	for _, block := range doc.Blocks {
		if strings.TrimSpace(block.ID) != strings.TrimSpace(blockID) ||
			block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		for _, declaration := range diagramExplicitSourceNodeDeclarations(block.Diagram.Body, block.Diagram.Kind) {
			nodeID := declaration.ID
			labelIdentity := diagramEvidenceLabelSymbol(declaration.Label)
			if nodeID == "" || (!diagramParticipantSurfaceListContainsExact(surfaces, nodeID) &&
				!diagramParticipantSurfaceListContainsExact(surfaces, labelIdentity)) {
				continue
			}
			ids[nodeID] = nodeID
		}
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// diagramRelationRepairAllowedAdditionsWithTypedReceipts keeps the retry
// lease in the same exact identity dialect as the authoring receipt consumed
// by the metadata normalizer. A provider may expose equivalent declaration
// and runtime enum surfaces (for example AgentAnalyzer and analyzer), while the
// initial typed authoring capsule may assign one exact local node alias (for
// example n1) to that endpoint. If the retry lease omits either exact carrier,
// the model can follow the initial recipe and then be rejected by the same
// system. Expand only an already-allowed typed tuple to an equivalent exact
// dispatch receipt and add only a two-way-unique, syntax-safe receipt alias
// that does not conflict with the current block. No Mermaid message, visible
// label, request, or answer prose participates and no new relation/direction
// is authorized.
func diagramRelationRepairAllowedAdditionsWithTypedReceipts(
	allowed []types.AnswerDiagramRelationRepairCandidate,
	receipts []types.DiagramEdgeAnchor,
	doc *types.AnswerDocumentV2,
	totalLimit int,
) []types.AnswerDiagramRelationRepairCandidate {
	if totalLimit <= 0 || len(allowed) == 0 || len(receipts) == 0 {
		return allowed
	}
	out := append([]types.AnswerDiagramRelationRepairCandidate(nil), allowed...)
	type aliasBinding struct {
		node     string
		identity string
	}
	bindings := make([]aliasBinding, 0, len(receipts)*2)
	for _, receipt := range receipts {
		for _, binding := range []aliasBinding{
			{node: strings.TrimSpace(receipt.FromNode), identity: strings.TrimSpace(receipt.FromIdentity)},
			{node: strings.TrimSpace(receipt.ToNode), identity: strings.TrimSpace(receipt.ToIdentity)},
		} {
			if binding.node == "" || binding.identity == "" || strings.ContainsAny(binding.node, "\r\n") ||
				mermaidcompat.CanonicalFlowchartNodeID(binding.node) != binding.node {
				continue
			}
			bindings = append(bindings, binding)
		}
	}
	uniqueReceiptAlias := func(node, identity string) bool {
		node, identity = strings.TrimSpace(node), strings.TrimSpace(identity)
		if node == "" || identity == "" {
			return false
		}
		seenNode, seenIdentity := false, false
		for _, binding := range bindings {
			if binding.node == node {
				seenNode = true
				if !types.AnswerCodeIdentitySurfacesEquivalent(binding.identity, identity) {
					return false
				}
			}
			if types.AnswerCodeIdentitySurfacesEquivalent(binding.identity, identity) {
				seenIdentity = true
				if binding.node != node {
					return false
				}
			}
		}
		return seenNode && seenIdentity
	}
	appendUniqueNode := func(values []string, node string) []string {
		if atomicDiagramNodeIDListed(node, values) {
			return values
		}
		out := append(append([]string(nil), values...), node)
		sort.Strings(out)
		return out
	}
	bindReceiptNodes := func(candidate *types.AnswerDiagramRelationRepairCandidate, receipt types.DiagramEdgeAnchor) {
		if candidate == nil || candidate.RelationKind != receipt.RelationKind ||
			!types.AnswerCodeIdentitySurfacesEquivalent(candidate.FromIdentity, receipt.FromIdentity) ||
			!types.AnswerCodeIdentitySurfacesEquivalent(candidate.ToIdentity, receipt.ToIdentity) {
			return
		}
		fromNode := strings.TrimSpace(receipt.FromNode)
		toNode := strings.TrimSpace(receipt.ToNode)
		if uniqueReceiptAlias(fromNode, receipt.FromIdentity) &&
			diagramRelationRepairReceiptAliasAllowedByCurrentBlock(doc, candidate.BlockID, fromNode, receipt.FromIdentity, candidate.FromNodeIDs) {
			candidate.FromNodeIDs = appendUniqueNode(candidate.FromNodeIDs, fromNode)
		}
		if uniqueReceiptAlias(toNode, receipt.ToIdentity) &&
			diagramRelationRepairReceiptAliasAllowedByCurrentBlock(doc, candidate.BlockID, toNode, receipt.ToIdentity, candidate.ToNodeIDs) {
			candidate.ToNodeIDs = appendUniqueNode(candidate.ToNodeIDs, toNode)
		}
	}
	seen := make(map[string]bool, len(out))
	for _, candidate := range out {
		seen[strings.Join([]string{
			strings.TrimSpace(candidate.BlockID), string(candidate.RelationKind),
			strings.TrimSpace(candidate.FromIdentity), strings.TrimSpace(candidate.ToIdentity),
		}, "\x00")] = true
	}
	for _, receipt := range receipts {
		if !receipt.RelationKind.IsValid() || !receipt.HasEndpointIdentityPair() {
			continue
		}
		for candidateIndex := range out {
			candidate := out[candidateIndex]
			if candidate.RelationKind != receipt.RelationKind ||
				!types.AnswerCodeIdentitySurfacesEquivalent(candidate.FromIdentity, receipt.FromIdentity) ||
				!types.AnswerCodeIdentitySurfacesEquivalent(candidate.ToIdentity, receipt.ToIdentity) {
				continue
			}
			bindReceiptNodes(&out[candidateIndex], receipt)
			expanded := candidate
			expanded.FromIdentity = strings.TrimSpace(receipt.FromIdentity)
			expanded.ToIdentity = strings.TrimSpace(receipt.ToIdentity)
			bindReceiptNodes(&expanded, receipt)
			key := strings.Join([]string{
				strings.TrimSpace(expanded.BlockID), string(expanded.RelationKind),
				expanded.FromIdentity, expanded.ToIdentity,
			}, "\x00")
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, expanded)
			if len(out) >= totalLimit {
				return out
			}
		}
	}
	return out
}

// diagramRelationRepairReceiptAliasAllowedByCurrentBlock keeps prompt-time
// recipe aliases and retry-time endpoint capabilities on one typed source
// without letting a stale alias override the model's current graph. A receipt
// alias is admitted only when it does not conflict with an existing typed
// anchor and no different already-declared candidate node is available on the
// same endpoint side. Labels, messages, request text and answer prose are not
// identity inputs.
func diagramRelationRepairReceiptAliasAllowedByCurrentBlock(
	doc *types.AnswerDocumentV2,
	blockID, alias, identity string,
	currentNodeIDs []string,
) bool {
	alias, identity = strings.TrimSpace(alias), strings.TrimSpace(identity)
	if alias == "" || identity == "" {
		return false
	}
	if doc == nil {
		return true
	}
	for _, block := range doc.Blocks {
		if strings.TrimSpace(block.ID) != strings.TrimSpace(blockID) || block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		declared := make(map[string]bool)
		for _, declaration := range diagramExplicitSourceNodeDeclarations(block.Diagram.Body, block.Diagram.Kind) {
			declared[declaration.ID] = true
		}
		aliasDeclared := declared[alias]
		for _, nodeID := range currentNodeIDs {
			if declared[strings.TrimSpace(nodeID)] && strings.TrimSpace(nodeID) != alias {
				return false
			}
		}
		for _, anchor := range block.EdgeAnchors {
			if strings.TrimSpace(anchor.FromNode) == alias && strings.TrimSpace(anchor.FromIdentity) != "" &&
				!types.AnswerCodeIdentitySurfacesEquivalent(anchor.FromIdentity, identity) {
				return false
			}
			if strings.TrimSpace(anchor.ToNode) == alias && strings.TrimSpace(anchor.ToIdentity) != "" &&
				!types.AnswerCodeIdentitySurfacesEquivalent(anchor.ToIdentity, identity) {
				return false
			}
		}
		// An undeclared alias is safe to introduce only when no current
		// declared candidate owns this endpoint. A declared receipt alias is
		// itself the current model-authored carrier and remains eligible.
		return aliasDeclared || len(declared) == 0 || !diagramRelationRepairHasDeclaredCandidateNode(currentNodeIDs, declared)
	}
	return true
}

func diagramRelationRepairHasDeclaredCandidateNode(currentNodeIDs []string, declared map[string]bool) bool {
	for _, nodeID := range currentNodeIDs {
		if declared[strings.TrimSpace(nodeID)] {
			return true
		}
	}
	return false
}

func diagramParticipantCandidateObligations(rm types.RequestModel) ([]types.DiagramParticipantHint, [][]string) {
	if rm.DiagramHint == nil {
		return nil, nil
	}
	obligations := make([]types.DiagramParticipantHint, 0, len(rm.DiagramHint.Participants))
	allSurfaces := make([][]string, 0, len(rm.DiagramHint.Participants))
	for _, participant := range rm.DiagramHint.Participants {
		if participant.Role != types.DiagramParticipantIncidentRequired || strings.TrimSpace(participant.Identity) == "" {
			continue
		}
		obligations = append(obligations, participant)
		surfaces := []string{strings.TrimSpace(participant.Identity)}
		surfaces = append(surfaces, types.DiagramParticipantIdentitySurfaces(rm, participant)...)
		allSurfaces = append(allSurfaces, surfaces)
	}
	return obligations, allSurfaces
}

func diagramParticipantTypedIncidentCandidates(
	rm types.RequestModel,
	obligation types.DiagramParticipantHint,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	limit int,
) []string {
	if limit <= 0 {
		return nil
	}
	obligations, allSurfaces := diagramParticipantCandidateObligations(rm)
	obligationIndex := -1
	for i, participant := range obligations {
		if strings.EqualFold(strings.TrimSpace(participant.Identity), strings.TrimSpace(obligation.Identity)) {
			obligationIndex = i
			break
		}
	}
	relationScope := buildFlowParticipantRelationScope(rm, obligations, allSurfaces, evidence, stagePrecedence)
	return diagramParticipantTypedIncidentCandidatesWithScope(
		rm, obligation, evidence, stagePrecedence, limit,
		obligations, allSurfaces, obligationIndex, relationScope,
	)
}

func diagramParticipantTypedIncidentCandidatesWithScope(
	rm types.RequestModel,
	obligation types.DiagramParticipantHint,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	limit int,
	obligations []types.DiagramParticipantHint,
	allSurfaces [][]string,
	obligationIndex int,
	relationScope flowParticipantRelationScope,
) []string {
	candidates := diagramParticipantTypedIncidentCandidateValuesWithScope(
		rm, obligation, evidence, stagePrecedence, limit,
		obligations, allSurfaces, obligationIndex, relationScope,
	)
	rows := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		rows = append(rows, renderDiagramParticipantTypedIncidentCandidate(candidate, rm.Language))
	}
	return rows
}

func diagramParticipantTypedIncidentCandidateValuesWithScope(
	rm types.RequestModel,
	obligation types.DiagramParticipantHint,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
	limit int,
	obligations []types.DiagramParticipantHint,
	allSurfaces [][]string,
	obligationIndex int,
	relationScope flowParticipantRelationScope,
) []diagramParticipantTypedIncidentCandidate {
	if limit <= 0 {
		return nil
	}
	localOnlyParticipant := false
	if len(obligations) > 1 && (obligationIndex < 0 ||
		!relationScope.effectiveParticipantCovered(obligationIndex)) {
		localOnlyParticipant = obligationIndex >= 0 &&
			obligationIndex < len(relationScope.participantLocalOperation) &&
			relationScope.participantLocalOperation[obligationIndex]
		if !localOnlyParticipant {
			return nil
		}
	}
	var surfaces []string
	if obligationIndex >= 0 && obligationIndex < len(allSurfaces) {
		surfaces = allSurfaces[obligationIndex]
	} else {
		surfaces = []string{strings.TrimSpace(obligation.Identity)}
		surfaces = append(surfaces, types.DiagramParticipantIdentitySurfaces(rm, obligation)...)
	}
	seen := make(map[string]bool)
	candidates := make([]diagramParticipantTypedIncidentCandidate, 0, limit)
	add := func(relation types.DiagramRelationKind, anchor types.AnchorKind, from, to, location, participantEndpointSide, visibleLabel string, stageAuthority, directParticipantPair, localOnly bool) {
		from, to = strings.TrimSpace(from), strings.TrimSpace(to)
		participantEndpointSide = strings.TrimSpace(participantEndpointSide)
		if !relation.IsValid() || from == "" || to == "" || participantEndpointSide == "" {
			return
		}
		key := strings.ToLower(string(relation) + "\x00" + from + "\x00" + to + "\x00" + location)
		if seen[key] {
			return
		}
		seen[key] = true
		candidates = append(candidates, diagramParticipantTypedIncidentCandidate{
			participant: strings.TrimSpace(obligation.Identity),
			relation:    relation, anchor: anchor, from: from, to: to, location: location,
			participantEndpointSide: participantEndpointSide, stageAuthority: stageAuthority,
			directParticipantPair: directParticipantPair,
			visibleLabel:          strings.TrimSpace(visibleLabel), localOnly: localOnly,
		})
	}
	for _, relation := range stagePrecedence {
		if localOnlyParticipant {
			continue
		}
		fromIncident := stageauthority.ParticipantMatchesStageRow(rm, obligation, relation.From)
		toIncident := stageauthority.ParticipantMatchesStageRow(rm, obligation, relation.To)
		if fromIncident || toIncident {
			add(types.DiagramRelPrecedence, types.AnchorPrecedence, relation.From.AgentValue, relation.To.AgentValue,
				fmt.Sprintf("%s:%d-%d", relation.SourceFile, relation.LineStart, relation.LineEnd),
				diagramParticipantCandidateEndpointSide(fromIncident, toIncident),
				stageauthority.ReadModeTransitionReaderLabel(relation.From.StageValue, relation.To.StageValue,
					strings.HasPrefix(strings.ToLower(strings.TrimSpace(rm.Language)), "zh")), true, true, false)
		}
	}
	for operationIndex, operation := range diagramRequestedRelationEvidenceForRequest(evidence, rm) {
		operationRequestScoped := operationIndex < len(relationScope.operationRelevant) &&
			relationScope.operationRelevant[operationIndex]
		if len(obligations) > 1 && !operationRequestScoped && !localOnlyParticipant {
			continue
		}
		if localOnlyParticipant && diagramParticipantLocalOnlyScalarReturn(operation) {
			// A scalar return remains a citable local fact, but its value is not a
			// component identity. Offering `callable -> nil/true/42/"name"` as a
			// diagram relation adds model burden without preserving a meaningful
			// participant operation. Exact returned code identities remain eligible.
			continue
		}
		from, to := strings.TrimSpace(operation.Subject), strings.TrimSpace(operation.Object)
		relation := diagramRequestedEvidenceRelation(operation)
		if operation.AnchorKind == types.AnchorAssignment || operation.AnchorKind == types.AnchorInitializer {
			receiver, value, ok := types.AssignmentEvidenceEndpoints(operation)
			if !ok {
				continue
			}
			relation, from, to = types.DiagramRelDataFlow, value, receiver
		}
		resolvedFrom, resolvedTo := flowResolvedOperationParticipantEndpoints(
			rm, obligations, allSurfaces, from, to, operation, evidence, stagePrecedence,
		)
		fromIncident, toIncident := false, false
		for _, participantIndex := range resolvedFrom {
			fromIncident = fromIncident || participantIndex == obligationIndex
		}
		for _, participantIndex := range resolvedTo {
			toIncident = toIncident || participantIndex == obligationIndex
		}
		if obligationIndex < 0 {
			fromIncident = diagramParticipantCandidateEndpointMatches(surfaces, from, operation, evidence)
			toIncident = diagramParticipantCandidateEndpointMatches(surfaces, to, operation, evidence)
		}
		if fromIncident || toIncident {
			directPair := len(resolvedFrom) == 1 && len(resolvedTo) == 1 && resolvedFrom[0] != resolvedTo[0]
			add(relation, operation.AnchorKind, from, to, operation.DisplayLocation(true),
				diagramParticipantCandidateEndpointSide(fromIncident, toIncident), "", false,
				directPair, localOnlyParticipant)
		}
	}
	// Candidate ordering is selection guidance only: it never creates, removes,
	// reverses, or rewrites a typed relation. Prefer a verified stage edge when
	// the participant is itself a verified stage, then rank the already-typed
	// operations by the analyzer's typed predicate axis. Deterministic typed
	// endpoint/location keys make the bounded roster independent of evidence
	// arrival order; no request or answer prose participates in the ranking.
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		leftRank := diagramParticipantTypedCandidateRank(rm.PredicateAxis, left.relation, left.anchor, left.stageAuthority)
		rightRank := diagramParticipantTypedCandidateRank(rm.PredicateAxis, right.relation, right.anchor, right.stageAuthority)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		if left.directParticipantPair != right.directParticipantPair {
			return left.directParticipantPair
		}
		if left.location != right.location {
			return left.location < right.location
		}
		if left.relation != right.relation {
			return left.relation < right.relation
		}
		if left.from != right.from {
			return left.from < right.from
		}
		if left.to != right.to {
			return left.to < right.to
		}
		return left.participantEndpointSide < right.participantEndpointSide
	})
	return boundDiagramParticipantTypedIncidentCandidates(candidates, limit)
}

func diagramParticipantLocalOnlyScalarReturn(operation types.EvidenceItem) bool {
	if operation.AnchorKind != types.AnchorReturn {
		return false
	}
	value := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(operation.Object), ",;}"))
	if value == "" {
		return true
	}
	switch strings.ToLower(value) {
	case "true", "false", "nil", "null", "none", "undefined":
		return true
	}
	if len(value) >= 2 {
		first, last := value[0], value[len(value)-1]
		if (first == '"' && last == '"') || (first == '\'' && last == '\'') || (first == '`' && last == '`') {
			return true
		}
	}
	numeric := strings.ReplaceAll(value, "_", "")
	if _, err := strconv.ParseFloat(numeric, 64); err == nil {
		return true
	}
	return false
}

// boundDiagramParticipantTypedIncidentCandidates preserves the existing hard
// roster cap while preventing one typed authority family from consuming every
// slot. Stage precedence and source-observed operations answer different
// reader questions; when both exist and at least two slots are available, the
// bounded roster retains at least one of each. Selection remains in the
// already-established typed rank order and never creates or chooses a visible
// edge for the model.
func boundDiagramParticipantTypedIncidentCandidates(
	candidates []diagramParticipantTypedIncidentCandidate,
	limit int,
) []diagramParticipantTypedIncidentCandidate {
	if limit <= 0 || len(candidates) == 0 {
		return nil
	}
	if len(candidates) <= limit {
		return candidates
	}
	if limit == 1 {
		return candidates[:1]
	}
	selected := make([]bool, len(candidates))
	stageSelected, operationSelected := false, false
	for i := 0; i < limit; i++ {
		selected[i] = true
		if candidates[i].stageAuthority {
			stageSelected = true
		} else {
			operationSelected = true
		}
	}
	wantStage := -1
	wantOperation := -1
	for i, candidate := range candidates {
		if candidate.stageAuthority && wantStage < 0 {
			wantStage = i
		}
		if !candidate.stageAuthority && wantOperation < 0 {
			wantOperation = i
		}
	}
	replaceLast := func(want int) {
		if want < 0 || selected[want] {
			return
		}
		for i := len(selected) - 1; i >= 0; i-- {
			if selected[i] {
				selected[i] = false
				selected[want] = true
				return
			}
		}
	}
	if !stageSelected && wantStage >= 0 {
		replaceLast(wantStage)
	} else if !operationSelected && wantOperation >= 0 {
		replaceLast(wantOperation)
	}
	out := make([]diagramParticipantTypedIncidentCandidate, 0, limit)
	for i, candidate := range candidates {
		if selected[i] {
			out = append(out, candidate)
		}
	}
	return out
}

func renderDiagramParticipantTypedIncidentCandidate(candidate diagramParticipantTypedIncidentCandidate, language string) string {
	localBoundary := ""
	if candidate.localOnly {
		localBoundary = `,candidate_scope:"local_operation_only",requested_relation_closure:"unproven",retain_participant_boundary:true`
	}
	visibleLabel := strings.TrimSpace(candidate.visibleLabel)
	if visibleLabel == "" {
		visibleLabel = diagramParticipantReaderArrowLabel(candidate.relation, language)
	}
	return fmt.Sprintf("{relation_kind:%s,visible_arrow_label:%s,from_identity:%s,to_identity:%s,participant_endpoint_side:%s,participant_node_id:%s,participant_node_side:%s,technical_endpoint_identity_stays_in_edge_anchor:true%s,source:%s,edge_anchor_identity_fields:{from_identity:%s,to_identity:%s,relation_kind:%s}}",
		strconv.Quote(string(candidate.relation)), strconv.Quote(visibleLabel), strconv.Quote(candidate.from), strconv.Quote(candidate.to), strconv.Quote(candidate.participantEndpointSide), strconv.Quote(candidate.participant), strconv.Quote(candidate.participantEndpointSide), localBoundary,
		strconv.Quote(candidate.location), strconv.Quote(candidate.from), strconv.Quote(candidate.to), strconv.Quote(string(candidate.relation)))
}

// diagramParticipantTypedCandidateRank orders only already-grounded typed
// candidates. The tens digit represents predicate-axis affinity; the units
// digit is a stable relation-family preference within that axis. It is not a
// proof score and never decides whether a candidate exists.
func diagramParticipantTypedCandidateRank(
	axis types.PredicateAxis,
	relation types.DiagramRelationKind,
	anchor types.AnchorKind,
	stageAuthority bool,
) int {
	if stageAuthority {
		return 0
	}
	axisMatch := 1
	for _, allowed := range types.PredicateAxisToAnchorKinds(axis) {
		if allowed == anchor {
			axisMatch = 0
			break
		}
	}
	relationRank := 8
	switch axis {
	case types.AxisCall:
		switch relation {
		case types.DiagramRelCall:
			relationRank = 0
		case types.DiagramRelCallback, types.DiagramRelArgumentFlow:
			relationRank = 1
		case types.DiagramRelReturn:
			relationRank = 2
		}
	case types.AxisRegister:
		switch relation {
		case types.DiagramRelRegister:
			relationRank = 0
		case types.DiagramRelDataFlow, types.DiagramRelAssignment:
			relationRank = 1
		case types.DiagramRelCall:
			relationRank = 2
		}
	case types.AxisReturn:
		if relation == types.DiagramRelReturn {
			relationRank = 0
		}
	case types.AxisConfigure:
		switch relation {
		case types.DiagramRelDataFlow, types.DiagramRelAssignment:
			relationRank = 0
		case types.DiagramRelCall:
			relationRank = 1
		}
	case types.AxisCondition:
		switch relation {
		case types.DiagramRelGuard, types.DiagramRelControlFlow:
			relationRank = 0
		}
	case types.AxisImplement:
		if relation == types.DiagramRelTypeRelation {
			relationRank = 0
		}
	case types.AxisFlow:
		switch relation {
		case types.DiagramRelDataFlow, types.DiagramRelAssignment:
			relationRank = 0
		case types.DiagramRelArgumentFlow:
			relationRank = 1
		case types.DiagramRelReturn, types.DiagramRelCallback:
			relationRank = 2
		case types.DiagramRelCall:
			relationRank = 3
		case types.DiagramRelPrecedence:
			relationRank = 4
		}
	default:
		switch relation {
		case types.DiagramRelCall:
			relationRank = 0
		case types.DiagramRelDataFlow, types.DiagramRelAssignment, types.DiagramRelArgumentFlow:
			relationRank = 1
		case types.DiagramRelReturn, types.DiagramRelCallback, types.DiagramRelPrecedence:
			relationRank = 2
		}
	}
	return 10 + axisMatch*10 + relationRank
}

// diagramParticipantReaderArrowLabel supplies reader wording for an already
// typed immutable relation. It does not infer a relation from prose and it is
// never called to mint, select, reverse, or connect an edge. Containment is a
// no-arrow grouping facet, so it deliberately has no arrow label here.
func diagramParticipantReaderArrowLabel(relation types.DiagramRelationKind, lang string) string {
	zh := strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "zh")
	if zh {
		switch relation {
		case types.DiagramRelCall:
			return "调用"
		case types.DiagramRelCallback:
			return "传递回调函数（未证明已执行）"
		case types.DiagramRelArgumentFlow:
			return "作为参数传递"
		case types.DiagramRelGuard:
			return "受此条件约束"
		case types.DiagramRelControlFlow:
			return "条件成立时执行"
		case types.DiagramRelImport:
			return "依赖"
		case types.DiagramRelPrecedence:
			return "随后进入"
		case types.DiagramRelTypeRelation:
			return "具有声明的类型关系"
		case types.DiagramRelObserve:
			return "由此观测到"
		case types.DiagramRelRegister:
			return "注册或绑定"
		case types.DiagramRelAssignment:
			return "赋值给"
		case types.DiagramRelDataFlow:
			return "数据写入"
		case types.DiagramRelReturn:
			return "返回"
		case types.DiagramRelTemporal:
			return "随后发生（未证明因果）"
		case types.DiagramRelWakeup:
			return "唤醒"
		}
		return ""
	}
	switch relation {
	case types.DiagramRelCall:
		return "invoke"
	case types.DiagramRelCallback:
		return "pass callback (execution not proven)"
	case types.DiagramRelArgumentFlow:
		return "pass as an argument"
	case types.DiagramRelGuard:
		return "governed by this condition"
	case types.DiagramRelControlFlow:
		return "execute when the condition holds"
	case types.DiagramRelImport:
		return "depend on"
	case types.DiagramRelPrecedence:
		return "then continue to"
	case types.DiagramRelTypeRelation:
		return "have a declared type relation to"
	case types.DiagramRelObserve:
		return "observe from"
	case types.DiagramRelRegister:
		return "register or bind"
	case types.DiagramRelAssignment:
		return "assign to"
	case types.DiagramRelDataFlow:
		return "write data to"
	case types.DiagramRelReturn:
		return "return value to"
	case types.DiagramRelTemporal:
		return "occur before (causality unproven)"
	case types.DiagramRelWakeup:
		return "wake up"
	default:
		return ""
	}
}

func diagramParticipantCandidateEndpointMatches(
	surfaces []string,
	endpoint string,
	operation types.EvidenceItem,
	evidence []types.EvidenceItem,
) bool {
	for _, surface := range surfaces {
		if types.AnswerCodeIdentitySurfacesCompatible(surface, endpoint) ||
			types.AnswerCodeIdentityOwnsEndpoint(surface, endpoint) ||
			types.AnswerCodeIdentityIncidentViaDeclaredBinding(surface, endpoint, operation, evidence) {
			return true
		}
	}
	return false
}

func diagramParticipantCandidateEndpointSide(fromIncident, toIncident bool) string {
	switch {
	case fromIncident && toIncident:
		return "from_or_to"
	case fromIncident:
		return "from"
	case toIncident:
		return "to"
	default:
		return ""
	}
}

func diagramIncidentParticipantObligations(view *types.AnswerSemanticView) []types.DiagramParticipantHint {
	if view == nil {
		return nil
	}
	out := make([]types.DiagramParticipantHint, 0, len(view.DiagramParticipantObligations))
	seen := make(map[string]bool)
	for _, obligation := range view.DiagramParticipantObligations {
		identity := strings.TrimSpace(obligation.Identity)
		key := strings.ToLower(identity)
		if identity == "" || obligation.Role != types.DiagramParticipantIncidentRequired || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, obligation)
	}
	return out
}

// DiagramParticipantUnprovenBoundaryShapeComplete reports whether one
// model-authored node-only diagram has discharged every typed
// incident_required participant with the exact explicit no-relation shape:
//
//   - the diagram contains no directed Mermaid edge;
//   - every required participant is visibly present by its exact typed
//     identity; and
//   - every required participant has exactly one status=unproven boundary,
//     with no extra boundary rows.
//
// This is presentation-shape authority only. It does not inspect or replace
// evidence and cannot authorize a relation. The evidence-aware participant
// validator still rejects the boundary as stale when a request-scoped typed
// relation is available. Keeping this predicate beside the participant parser
// ensures the emit-time and orchestrator contracts agree on the same exact
// disconnected-boundary shape instead of demanding an invented edge after the
// model has already disclosed that the requested relation is unproved.
func DiagramParticipantUnprovenBoundaryShapeComplete(
	block *types.AnswerBlock,
	view *types.AnswerSemanticView,
) bool {
	if block == nil || block.Kind != types.BlockDiagram || block.Diagram == nil ||
		strings.TrimSpace(block.Diagram.Body) == "" ||
		len(mermaidcompat.ParseEdges(block.Diagram.Body)) != 0 {
		return false
	}
	obligations := diagramIncidentParticipantObligations(view)
	if len(obligations) == 0 || len(block.ParticipantBoundaries) != len(obligations) {
		return false
	}

	required := make(map[string]string, len(obligations))
	for _, obligation := range obligations {
		identity := strings.TrimSpace(obligation.Identity)
		required[strings.ToLower(identity)] = identity
	}
	seen := make(map[string]bool, len(block.ParticipantBoundaries))
	for _, boundary := range block.ParticipantBoundaries {
		identity := strings.TrimSpace(boundary.Participant)
		key := strings.ToLower(identity)
		exact, ok := required[key]
		if !ok || seen[key] || boundary.Status != types.DiagramParticipantBoundaryUnproven ||
			!strings.EqualFold(identity, exact) {
			return false
		}
		if !diagramParticipantBlockHasVisibleNode(*block, []string{exact}) &&
			!diagramParticipantBlockHasVisibleSubgraph(*block, []string{exact}) {
			return false
		}
		seen[key] = true
	}
	return len(seen) == len(required)
}

func answerDocumentContainsDiagramPayload(doc *types.AnswerDocumentV2) bool {
	for _, block := range doc.Blocks {
		if block.Kind == types.BlockDiagram && block.Diagram != nil && strings.TrimSpace(block.Diagram.Body) != "" {
			return true
		}
	}
	return false
}

func diagramParticipantHasTypedVisibleIncident(doc *types.AnswerDocumentV2, surfaces []string, evidence []types.EvidenceItem, stagePrecedence []stageauthority.PrecedenceRelation, sourceBinding diagramExistingSourceBinding) bool {
	blockCounts := diagramEvidenceBodyEdgeBlockCounts(doc)
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
		anchors := diagramEvidenceEffectiveAnchorsForBlock(doc, i, blockCounts)
		typedRelations := diagramTypedAnchorRelationSet(anchors)
		occurrences := make(map[string]int)
		for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
			key := diagramEvidenceEdgeKey(edge.From, edge.To)
			occurrence := occurrences[key]
			occurrences[key]++
			relations := typedRelations[diagramEvidenceEdgeKey(edge.From, edge.To)]
			if !diagramHasValidTypedRelation(relations) {
				continue
			}
			if !diagramParticipantEdgeHasRequestedRelationAuthority(
				edge.From, edge.To, occurrence, anchors, labels, evidence, stagePrecedence, sourceBinding,
			) {
				continue
			}
			from, to := diagramEvidenceEdgeEndpointSymbolsAtOccurrence(edge.From, edge.To, occurrence, anchors, labels, evidence)
			// A technical endpoint owned by a requested component proves the
			// relation, but it does not by itself prove that the visible graph
			// connects that component. Keep technical authority and display
			// identity on the same endpoint: the endpoint must either carry the
			// requested participant label or sit inside its visible subgraph.
			// Otherwise a disconnected `BusContext` node plus an unrelated
			// `o.busCtx.Mutable.SetResult` edge would be accepted as a connected
			// BusContext, even though the user-visible graph contains no such
			// relation.
			if diagramParticipantIncidentEndpointMatches(surfaces, from, evidence) &&
				diagramParticipantVisibleEndpointCarriesIdentity(*block, surfaces, edge.From, from, labels) {
				return true
			}
			if diagramParticipantIncidentEndpointMatches(surfaces, to, evidence) &&
				diagramParticipantVisibleEndpointCarriesIdentity(*block, surfaces, edge.To, to, labels) {
				return true
			}
			if relations[types.DiagramRelPrecedence] && diagramParticipantHasVerifiedStageIncident(
				surfaces,
				diagramParticipantVisibleEndpoint(edge.From, labels),
				diagramParticipantVisibleEndpoint(edge.To, labels),
				stagePrecedence,
			) {
				return true
			}
		}
	}
	return false
}

// Native instance identities stay in their own authority lane. A participant
// may select an exact published endpoint or node, never a reader label as an
// identity resolver. In particular, an unresolved business role needs the
// ordinary unproven boundary; it cannot borrow an adjacent native event.
func diagramParticipantRuntimeEndpointMatches(surfaces []string, node, identity string) bool {
	for _, surface := range surfaces {
		surface = strings.TrimSpace(surface)
		if surface != "" && (surface == node || surface == identity) {
			return true
		}
	}
	return false
}

func diagramParticipantRuntimeRelations(surfaces []string, rows []RuntimeDiagramRelation) []RuntimeDiagramRelation {
	var selected []RuntimeDiagramRelation
	for _, row := range rows {
		if diagramParticipantRuntimeEndpointMatches(surfaces, row.FromNode, row.FromIdentity) ||
			diagramParticipantRuntimeEndpointMatches(surfaces, row.ToNode, row.ToIdentity) {
			selected = append(selected, row)
		}
	}
	return selected
}

func diagramParticipantHasRuntimeIncident(doc *types.AnswerDocumentV2, surfaces []string, rows []RuntimeDiagramRelation) bool {
	selected := diagramParticipantRuntimeRelations(surfaces, rows)
	if len(selected) == 0 {
		return false
	}
	counts := diagramEvidenceBodyEdgeBlockCounts(doc)
	for i, block := range doc.Blocks {
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
		visible := make(map[string]bool)
		for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
			visible[diagramEvidenceEdgeKey(edge.From, edge.To)] = true
		}
		for _, anchor := range diagramEvidenceEffectiveAnchorsForBlock(doc, i, counts) {
			if !visible[diagramEvidenceEdgeKey(anchor.FromNode, anchor.ToNode)] ||
				!anchor.HasEndpointIdentityPair() || runtimeDiagramAnchorAliasConflict(rows, anchor) ||
				!runtimeDiagramRelationProved(selected, anchor.FromIdentity, anchor.ToIdentity, anchor.RelationKind) {
				continue
			}
			for _, row := range selected {
				if row.FromIdentity != anchor.FromIdentity || row.ToIdentity != anchor.ToIdentity || row.Kind != anchor.RelationKind {
					continue
				}
				if diagramParticipantRuntimeEndpointMatches(surfaces, row.FromNode, row.FromIdentity) &&
					diagramParticipantVisibleEndpointCarriesIdentity(block, surfaces, anchor.FromNode, anchor.FromIdentity, labels) ||
					diagramParticipantRuntimeEndpointMatches(surfaces, row.ToNode, row.ToIdentity) &&
						diagramParticipantVisibleEndpointCarriesIdentity(block, surfaces, anchor.ToNode, anchor.ToIdentity, labels) {
					return true
				}
			}
		}
	}
	return false
}

func diagramParticipantMissingRuntimeRelations(rows []RuntimeDiagramRelation, mismatches []DiagramParticipantCoverageMismatch, rm types.RequestModel) []RuntimeDiagramRelation {
	if rm.DiagramHint == nil {
		return nil
	}
	var selected []RuntimeDiagramRelation
	for _, mismatch := range mismatches {
		if mismatch.Issue != DiagramParticipantCoverageTypedEdgeMissing && mismatch.Issue != DiagramParticipantCoverageIdentityMissing {
			continue
		}
		for _, participant := range rm.DiagramHint.Participants {
			if participant.Role != types.DiagramParticipantIncidentRequired || participant.Identity != mismatch.Participant {
				continue
			}
			selected = append(selected, diagramParticipantRuntimeRelations(requestedRuntimeParticipantSurfaces(participant.Identity, rows), rows)...)
		}
	}
	return selected
}

// diagramParticipantHasRenderedRequestScopedCandidate recognizes only a
// relation selected by the same typed, request-scoped provider used to author
// participant repair guidance. The canonical anchor tuple must already exist,
// its exact node pair must be a parsed visible edge, and the provider-declared
// participant side must visibly carry the participant. It neither infers a
// relation from Mermaid text nor chooses an edit for the model.
func diagramParticipantHasRenderedRequestScopedCandidate(
	doc *types.AnswerDocumentV2,
	surfaces []string,
	candidates []diagramParticipantTypedIncidentCandidate,
) bool {
	if doc == nil || len(surfaces) == 0 || len(candidates) == 0 {
		return false
	}
	blockCounts := diagramEvidenceBodyEdgeBlockCounts(doc)
	for blockIndex := range doc.Blocks {
		block := &doc.Blocks[blockIndex]
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
		visiblePairs := make(map[string]bool)
		for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
			visiblePairs[diagramEvidenceEdgeKey(edge.From, edge.To)] = true
		}
		for _, anchor := range diagramEvidenceEffectiveAnchorsForBlock(doc, blockIndex, blockCounts) {
			if !visiblePairs[diagramEvidenceEdgeKey(anchor.FromNode, anchor.ToNode)] {
				continue
			}
			for _, candidate := range candidates {
				if candidate.localOnly || candidate.relation != anchor.RelationKind ||
					strings.TrimSpace(candidate.from) != strings.TrimSpace(anchor.FromIdentity) ||
					strings.TrimSpace(candidate.to) != strings.TrimSpace(anchor.ToIdentity) {
					continue
				}
				fromCarries := diagramParticipantVisibleEndpointCarriesIdentity(
					*block, surfaces, anchor.FromNode, anchor.FromIdentity, labels,
				)
				toCarries := diagramParticipantVisibleEndpointCarriesIdentity(
					*block, surfaces, anchor.ToNode, anchor.ToIdentity, labels,
				)
				switch strings.TrimSpace(candidate.participantEndpointSide) {
				case "from":
					if fromCarries {
						return true
					}
				case "to":
					if toCarries {
						return true
					}
				case "from_or_to":
					if fromCarries || toCarries {
						return true
					}
				}
			}
		}
	}
	return false
}

func diagramParticipantVisibleEndpointCarriesIdentity(
	block types.AnswerBlock,
	surfaces []string,
	node string,
	typedEndpoint string,
	labels map[string]string,
) bool {
	// Mermaid node IDs are the stable structured identity lane while labels are
	// intentionally free to use concise business language.  When the model
	// makes the exact typed participant the endpoint node ID, and the same edge
	// retains its canonical technical identity in edge_anchors, that is an
	// explicit model-authored participant mapping.  Requiring the visible label
	// to repeat the internal identity would contradict the display contract and
	// can strand an otherwise valid evidence-backed edge in a retry loop.
	if diagramParticipantSurfaceMatches(surfaces, node) {
		return true
	}
	// An exact structured endpoint-to-participant identity is already the
	// model-authored mapping for this visible node. Its label may therefore be
	// business language (for example "理解请求" for Analyzer) without exposing
	// an internal symbol. The stricter label/group requirement below applies
	// only to broader owner/static-binding bridges.
	for _, surface := range surfaces {
		if types.AnswerCodeIdentitySurfacesCompatible(surface, typedEndpoint) {
			return true
		}
	}
	if diagramParticipantSurfaceMatches(surfaces, diagramParticipantVisibleEndpoint(node, labels)) {
		return true
	}
	return diagramParticipantNodeInsideVisibleSubgraph(block, surfaces, node)
}

// diagramParticipantNodeInsideVisibleSubgraph keeps the component/group
// presentation lane precise. A model may preserve an exact technical node
// label for evidence matching and place it inside a business-facing component
// subgraph. That is a visible incident relation. Merely declaring the same
// business participant as a disconnected node elsewhere is not.
func diagramParticipantNodeInsideVisibleSubgraph(block types.AnswerBlock, surfaces []string, node string) bool {
	if block.Kind != types.BlockDiagram || block.Diagram == nil || strings.TrimSpace(node) == "" {
		return false
	}
	var matchingStack []bool
	for _, line := range strings.Split(block.Diagram.Body, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "subgraph ") {
			parentMatches := len(matchingStack) > 0 && matchingStack[len(matchingStack)-1]
			matchingStack = append(matchingStack, parentMatches || diagramParticipantSubgraphLineMatches(trimmed, surfaces))
			continue
		}
		if lower == "end" {
			if len(matchingStack) > 0 {
				matchingStack = matchingStack[:len(matchingStack)-1]
			}
			continue
		}
		if len(matchingStack) == 0 || !matchingStack[len(matchingStack)-1] {
			continue
		}
		for _, decl := range mermaidcompat.NodeDeclarationsAll(line) {
			if strings.EqualFold(strings.TrimSpace(decl.Ident), strings.TrimSpace(node)) {
				return true
			}
		}
		for _, edge := range mermaidcompat.ParseEdges("flowchart TD\n" + line) {
			if strings.EqualFold(strings.TrimSpace(edge.From), strings.TrimSpace(node)) ||
				strings.EqualFold(strings.TrimSpace(edge.To), strings.TrimSpace(node)) {
				return true
			}
		}
	}
	return false
}

func diagramParticipantSubgraphLineMatches(line string, surfaces []string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(strings.ToLower(trimmed), "subgraph ") {
		return false
	}
	rest := strings.TrimSpace(trimmed[len("subgraph "):])
	if rest == "" {
		return false
	}
	candidates := []string{rest}
	if idx := strings.IndexAny(rest, "[\""); idx > 0 {
		candidates = append(candidates, strings.TrimSpace(rest[:idx]))
	}
	if open := strings.IndexAny(rest, "[\""); open >= 0 {
		label := strings.TrimSpace(rest[open:])
		label = strings.Trim(label, "[](){}\"' ")
		if label != "" {
			candidates = append(candidates, label)
		}
	}
	for _, candidate := range candidates {
		if diagramParticipantSurfaceMatches(surfaces, candidate) {
			return true
		}
	}
	return false
}

// diagramParticipantIncidentEndpointMatches lets a model-authored component
// node be covered by an already-proved operation on that exact receiver. The
// typed edge still owns its technical endpoint identity and direction; this
// helper only reconciles the broader participant display layer. Keep it out of
// boundary-node visibility checks, where a method label must not impersonate a
// missing disconnected participant node.
func diagramParticipantIncidentEndpointMatches(surfaces []string, endpoint string, evidence []types.EvidenceItem) bool {
	if diagramParticipantSurfaceMatches(surfaces, endpoint) {
		return true
	}
	for _, surface := range surfaces {
		for _, operation := range types.FlowOperationEvidence(evidence) {
			if !types.AnswerCodeIdentitySurfacesEquivalent(endpoint, operation.Subject) &&
				!types.AnswerCodeIdentitySurfacesEquivalent(endpoint, operation.Object) {
				continue
			}
			if types.AnswerCodeIdentityOwnsEndpoint(surface, endpoint) {
				return true
			}
			if types.AnswerCodeIdentityIncidentViaDeclaredBinding(surface, endpoint, operation, evidence) {
				return true
			}
		}
	}
	return false
}

func diagramParticipantVisibleEndpoint(node string, labels map[string]string) string {
	if label := strings.TrimSpace(labels[strings.ToLower(strings.TrimSpace(node))]); label != "" {
		return diagramEvidenceLabelSymbol(label)
	}
	return strings.TrimSpace(node)
}

func diagramParticipantHasVerifiedStageIncident(surfaces []string, from, to string, relations []stageauthority.PrecedenceRelation) bool {
	matched := make([]stageauthority.PrecedenceRelation, 0, 1)
	for _, relation := range relations {
		if diagramStageRowIdentityMatches(relation.From, from) && diagramStageRowIdentityMatches(relation.To, to) {
			matched = append(matched, relation)
		}
	}
	if len(matched) != 1 {
		return false
	}
	for _, row := range []stageauthority.StageRow{matched[0].From, matched[0].To} {
		for _, alias := range row.IdentityAliases() {
			if diagramParticipantSurfaceMatches(surfaces, alias) {
				return true
			}
		}
	}
	return false
}

// DiagramParticipantCoverageMismatchesWithRuntimeContext keeps pre-emit and
// post-finalizer participant coverage on the same checkout-verified stage
// authority. It remains document-local and does not persist derived evidence.
func DiagramParticipantCoverageMismatchesWithRuntimeContext(
	ctx *types.BusContext,
	doc *types.AnswerDocumentV2,
	view *types.AnswerSemanticView,
	evidence []types.EvidenceItem,
) []DiagramParticipantCoverageMismatch {
	if ctx == nil || ctx.AnalysisIR == nil {
		return nil
	}
	evidence = DiagramEvidenceForValidation(ctx, doc, view, evidence)
	evidence = preEmitEvidenceWithExactTypedDiagramRelations(doc, ctx, evidence)
	return diagramParticipantCoverageMismatches(
		doc, view, ctx.AnalysisIR.RequestModel, evidence,
		diagramVerifiedReadModeStagePrecedence(ctx, view), runtimeDiagramRelationsForContext(ctx),
	)
}

// DiagramParticipantCoverageReceipt is a control-plane receipt for the exact
// typed participant-coverage contract already enforced by the production
// validator. It contains counts only: no request text, answer prose, Mermaid
// label/message, relation, endpoint, or model conclusion is copied into it.
// Covered equals Required only when both the participant validator and the
// whole requested-relation scope validator accept the same document.
type DiagramParticipantCoverageReceipt struct {
	Version            int
	Required           int
	Covered            int
	UnprovenBoundaries int
}

// AcceptedDiagramParticipantCoverageReceiptWithRuntimeContext returns an
// accepted receipt only for an active model-authored diagram participant contract.
// It deliberately delegates to the same mismatch providers as the hard gate;
// it is observability for an already-accepted typed fact, not a second or
// weaker acceptance algorithm.
func AcceptedDiagramParticipantCoverageReceiptWithRuntimeContext(
	ctx *types.BusContext,
	doc *types.AnswerDocumentV2,
	view *types.AnswerSemanticView,
	evidence []types.EvidenceItem,
) (DiagramParticipantCoverageReceipt, bool) {
	doc = diagramModelAuthoredRelationDocument(doc)
	if ctx == nil || ctx.AnalysisIR == nil || doc == nil || view == nil || view.DiagramPlan == nil ||
		!view.DiagramPlan.Required ||
		!answerDocumentContainsDiagramPayload(doc) {
		return DiagramParticipantCoverageReceipt{}, false
	}
	obligations := diagramIncidentParticipantObligations(view)
	if len(obligations) == 0 {
		return DiagramParticipantCoverageReceipt{}, false
	}
	if len(DiagramParticipantCoverageMismatchesWithRuntimeContext(ctx, doc, view, evidence)) > 0 ||
		len(DiagramRequestedRelationScopeMismatchesWithRuntimeContext(ctx, doc, view, evidence)) > 0 {
		return DiagramParticipantCoverageReceipt{}, false
	}
	boundaries := 0
	for _, block := range doc.Blocks {
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		for _, boundary := range block.ParticipantBoundaries {
			if boundary.Status == types.DiagramParticipantBoundaryUnproven {
				boundaries++
			}
		}
	}
	return DiagramParticipantCoverageReceipt{
		Version:            1,
		Required:           len(obligations),
		Covered:            len(obligations),
		UnprovenBoundaries: boundaries,
	}, true
}

func diagramParticipantBlockHasVisibleNode(block types.AnswerBlock, surfaces []string) bool {
	if block.Kind != types.BlockDiagram || block.Diagram == nil {
		return false
	}
	for nodeID, label := range diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind) {
		for _, candidate := range []string{nodeID, diagramEvidenceLabelSymbol(label)} {
			if diagramParticipantSurfaceMatches(surfaces, candidate) {
				return true
			}
		}
	}
	return false
}

// diagramParticipantBlockHasVisibleIncidentEdge enforces the literal
// semantics of an unproven participant boundary. A participant with no typed
// incident candidate may remain visible, but that exact business identity
// must not be used as either endpoint of a visible edge. A separately labelled
// technical operation may still own its existing typed edge.
func diagramParticipantBlockHasVisibleIncidentEdge(block types.AnswerBlock, surfaces []string) bool {
	if block.Kind != types.BlockDiagram || block.Diagram == nil {
		return false
	}
	labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
	for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
		for _, endpoint := range []string{edge.From, edge.To} {
			if diagramParticipantTouchesEndpoint(surfaces, endpoint, labels) {
				return true
			}
		}
	}
	return false
}

func diagramParticipantTouchesEndpoint(surfaces []string, endpoint string, labels map[string]string) bool {
	return diagramParticipantSurfaceMatches(surfaces, endpoint) ||
		diagramParticipantSurfaceMatches(surfaces, diagramParticipantVisibleEndpoint(endpoint, labels))
}

func diagramParticipantDocumentHasVisibleIncidentEdge(doc *types.AnswerDocumentV2, surfaces []string) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		if diagramParticipantBlockHasVisibleIncidentEdge(block, surfaces) {
			return true
		}
	}
	return false
}

func diagramParticipantSurfaceMatches(surfaces []string, candidate string) bool {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return false
	}
	for _, surface := range surfaces {
		if strings.EqualFold(strings.TrimSpace(surface), candidate) {
			return true
		}
		if types.AnswerCodeIdentitySurfacesCompatible(surface, candidate) {
			return true
		}
	}
	return false
}

func diagramParticipantSurfaceListContainsExact(surfaces []string, candidate string) bool {
	for _, surface := range surfaces {
		if strings.EqualFold(strings.TrimSpace(surface), strings.TrimSpace(candidate)) {
			return true
		}
	}
	return false
}
