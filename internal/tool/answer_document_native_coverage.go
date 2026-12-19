package tool

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/mermaidcompat"
	"github.com/hanchaoqun/codrax/internal/types"
)

// RuntimeDiagramUnmappedRequestedParticipants reports only an absence of an
// exact requested-identity binding. Labels, role names and adjacency cannot
// create that binding. It does not deny independently verified native arrows.
func RuntimeDiagramUnmappedRequestedParticipants(rows []RuntimeDiagramRelation, rm *types.RequestModel) []string {
	if !runtimeDiagramRowsHaveObservedThreadLanes(rows) || rm == nil || rm.DiagramHint == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range rm.DiagramHint.Participants {
		if p.Role == types.DiagramParticipantIncidentRequired && p.Identity != "" && !seen[p.Identity] &&
			len(diagramParticipantRuntimeRelations(requestedRuntimeParticipantSurfaces(p.Identity, rows), rows)) == 0 {
			out = append(out, p.Identity)
			seen[p.Identity] = true
		}
	}
	return out
}

func runtimeDiagramUnmappedParticipantTeaching(rows []RuntimeDiagramRelation, rm *types.RequestModel) string {
	participants := RuntimeDiagramUnmappedRequestedParticipants(rows, rm)
	if len(participants) == 0 {
		return ""
	}
	data, _ := json.Marshal(participants)
	return fmt.Sprintf("requested_native_identity_unverified=%s: the missing proof is the mapping of these requested roles to observed threads, not the existence of the separately listed verified event pairs. Keep the unproven boundary and proved arrows. A sequence lifeline with a distinct verified native anchor per message may show the exact requested identity first and its complete observed thread label on a second <br/> line. Match numeric thread IDs. Preserve that lane's node ID, notes and anchors rather than creating a duplicate. This display never proves a business role.\n", data)
}

// Called only after participant coverage accepts the document. This is a
// display receipt, not a new way to satisfy that gate or infer a business role.
func bindNativeDiagramCoverage(doc *types.AnswerDocumentV2, ctx *types.BusContext) {
	if doc == nil || ctx == nil || ctx.AnalysisIR == nil {
		return
	}
	rows := runtimeDiagramRelationsForContext(ctx)
	unmapped := map[string]bool{}
	for _, p := range RuntimeDiagramUnmappedRequestedParticipants(rows, &ctx.AnalysisIR.RequestModel) {
		unmapped[p] = true
	}
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		block.BindNativeDiagramCoverage(nil, 0)
		if block.Kind != types.BlockDiagram || block.Diagram == nil || block.SystemGeneratedKind != types.AnswerSystemGeneratedBlockUnknown {
			continue
		}
		var participants []string
		for _, b := range block.ParticipantBoundaries {
			if b.Status == types.DiagramParticipantBoundaryUnproven && unmapped[b.Participant] {
				participants = append(participants, b.Participant)
			}
		}
		visible := map[string]bool{}
		for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
			visible[diagramEvidenceEdgeKey(edge.From, edge.To)] = true
		}
		verified := map[[3]string]bool{}
		// A block-local snapshot cannot certify mutable sibling-block legacy
		// anchors. Those keep their existing validators but get no receipt here.
		for _, anchor := range block.EdgeAnchors {
			if visible[diagramEvidenceEdgeKey(anchor.FromNode, anchor.ToNode)] && anchor.HasEndpointIdentityPair() &&
				!runtimeDiagramAnchorAliasConflict(rows, anchor) && runtimeThreadDiagramRelationProved(rows, anchor) {
				verified[[3]string{anchor.FromIdentity, anchor.ToIdentity, string(anchor.RelationKind)}] = true
			}
		}
		block.BindNativeDiagramCoverage(participants, len(verified))
	}
}

func runtimeThreadDiagramRelationProved(rows []RuntimeDiagramRelation, anchor types.DiagramEdgeAnchor) bool {
	for _, row := range rows {
		if row.threadEndpoints != nil && row.Kind == anchor.RelationKind && row.FromIdentity == anchor.FromIdentity && row.ToIdentity == anchor.ToIdentity {
			return true
		}
	}
	return false
}

// A single requested role has no requested participant graph to separate
// from local incidence. Keep the mapping unproved on a shared lifeline only
// when every arrow touching that role independently belongs to that same
// observed thread. Neither a lookup nor a display label grants a binding.
func nativeBoundaryOnVerifiedLifeline(doc *types.AnswerDocumentV2, blockIndex int, surfaces []string, participant string, rows []RuntimeDiagramRelation, rm *types.RequestModel) bool {
	block := doc.Blocks[blockIndex]
	if block.Diagram.Kind != types.DiagramSequence || !slices.Contains(RuntimeDiagramUnmappedRequestedParticipants(rows, rm), participant) {
		return false
	}
	for i, other := range doc.Blocks {
		if i != blockIndex && diagramParticipantBlockHasVisibleIncidentEdge(other, surfaces) {
			return false
		}
	}
	bindings, err := runtimeDiagramParticipantBindings(block, rows)
	if err != nil {
		return false
	}
	labels := diagramEvidenceNodeLabels(block.Diagram.Body, block.Diagram.Kind)
	// An unrelated anchor, or another arrow with the same endpoints,
	// cannot witness this message. Match block-local occurrences one to one.
	type message struct{ from, to, label string }
	needed := map[message]int{}
	var host string
	for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
		incident := false
		for _, node := range []string{edge.From, edge.To} {
			if !diagramParticipantTouchesEndpoint(surfaces, node, labels) {
				continue
			}
			if host != "" && host != node {
				return false
			}
			host, incident = node, true
		}
		if incident {
			needed[message{edge.From, edge.To, edge.Label}]++
		}
	}
	lane := bindings[host]
	observed := runtimeDiagramEndpointLabels(rows)[lane]
	index := runtimeDiagramThreadIndexOf(rows)
	if host == "" || observed == "" || !runtimeDiagramLaneJoined(index.groups, lane) {
		return false
	}
	if id, err := strconv.Atoi(participant); err == nil && id != index.subjects[lane].tid {
		return false
	}
	display := strings.TrimSpace(labels[strings.ToLower(host)])
	if !slices.Contains([]string{participant + "<br/>" + observed, participant + "<br>" + observed, participant + "\\n" + observed}, display) {
		return false
	}
	seen := map[[2]string]bool{}
	for _, a := range block.EdgeAnchors {
		if a.FromNode != host && a.ToNode != host {
			continue
		}
		key := message{a.FromNode, a.ToNode, a.VisibleLabel}
		instance := [2]string{a.FromIdentity, a.ToIdentity}
		if needed[key] == 0 || seen[instance] || !a.HasEndpointIdentityPair() ||
			runtimeDiagramAnchorAliasConflict(rows, a) || !runtimeThreadDiagramRelationProved(rows, a) {
			return false
		}
		seen[instance] = true
		needed[key]--
		if needed[key] == 0 {
			delete(needed, key)
		}
	}
	return len(needed) == 0
}
