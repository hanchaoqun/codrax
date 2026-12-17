package tool

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/logging"
	repotypes "github.com/hanchaoqun/codrax/internal/tool/repomap/types"
	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

const InvalidTraceCaliber = "answer_invalid_trace_caliber"

type invalidTraceCaliber struct{ error }

// Block-only carrier dispatch for emit_answer_document.
//
// Schema validation discipline (R2 / R12 from
// docs/migration/block_only_carrier.md §3):
//   - blocks[] MUST be present and non-empty
//   - every block.kind MUST be in AllAnswerBlockKinds()
//   - full emit may materialize missing block.id from typed block kind +
//     model index; patch emit remains strict because delta ops address ids
//   - V1 fields (shape / steps / symbols / value / boolean /
//     symbols_completeness) MUST NOT appear at the top level —
//     V1-or-V2 hybrid emits are rejected to keep the carriers
//     mutually exclusive
//   - summary at top level (V1 field) MUST NOT appear

// emitAnswerDocumentV2Params mirrors AnswerDocumentV2 one-to-one for
// JSON unmarshalling. We DO NOT reuse types.AnswerDocumentV2
// directly so the tool layer can run schema-level checks (forbid V1
// fields) before constructing the typed value. CitationRef is
// transported as FlexInt to accept either int or string forms.
type emitAnswerDocumentV2Params struct {
	DocumentModel         string                             `json:"document_model"`
	Blocks                []emitAnswerBlockV2                `json:"blocks"`
	Citations             []emitAnswerCitationV2             `json:"citations,omitempty"`
	ExactResolution       *types.AnswerExactResolution       `json:"exact_resolution,omitempty"`
	MissingRequestedRoles []types.AnswerMissingRequestedRole `json:"missing_requested_roles,omitempty"`
	Caveats               []string                           `json:"caveats,omitempty"`
	Snippets              []emitCodeSnippetV2                `json:"snippets,omitempty"`
	TraceRootCauses       json.RawMessage                    `json:"trace_root_causes,omitempty"`
	FrameSelectionTableID string                             `json:"frame_selection_table_block_id,omitempty"`
	RuntimeWorkBinding    *emitRuntimeWorkBinding            `json:"runtime_work_binding,omitempty"`
}

type emitRuntimeWorkBinding struct {
	BlockID string `json:"block_id"`
	emitRuntimeWorkRelationReceipt
}

type emitAnswerCitationV2 struct {
	File             string              `json:"file"`
	Line             FlexInt             `json:"line"`
	Quote            string              `json:"quote,omitempty"`
	Scope            types.EvidenceScope `json:"scope,omitempty"`
	LineEnd          FlexInt             `json:"line_end,omitempty"`
	SectionPath      string              `json:"section_path,omitempty"`
	FileRoleLabel    types.FileRoleLabel `json:"file_role_label,omitempty"`
	CrossfileSummary string              `json:"crossfile_summary,omitempty"`
	NegativePattern  string              `json:"negative_pattern,omitempty"`
}

type emitCodeSnippetV2 struct {
	File      string  `json:"file"`
	StartLine FlexInt `json:"start_line"`
	EndLine   FlexInt `json:"end_line"`
	Language  string  `json:"language,omitempty"`
	Code      string  `json:"code"`
}

type emitAnswerBlockV2 struct {
	ID                           string                                   `json:"id"`
	Kind                         string                                   `json:"kind"`
	Title                        string                                   `json:"title,omitempty"`
	Text                         string                                   `json:"text,omitempty"`
	Caveat                       string                                   `json:"caveat,omitempty"`
	ErrorGranularityVerdict      string                                   `json:"error_granularity_verdict,omitempty"`
	CurrentStatusVerdict         string                                   `json:"current_status_verdict,omitempty"`
	TraceCausalClaimCaliber      string                                   `json:"trace_causal_claim_caliber,omitempty"`
	ScopeDisclosure              string                                   `json:"scope_disclosure,omitempty"`
	SourceInventoryFamily        string                                   `json:"source_inventory_family,omitempty"`
	RuntimeWorkRelation          *emitRuntimeWorkRelationReceipt          `json:"runtime_work_relation,omitempty"`
	RuntimeMeasurement           *types.AnswerRuntimeMeasurementReceipt   `json:"runtime_measurement,omitempty"`
	RuntimeComparison            *types.AnswerRuntimeComparisonReceipt    `json:"runtime_comparison,omitempty"`
	RequestedDimensionIndices    []int                                    `json:"requested_dimension_indices,omitempty"`
	ConceptualTerminalResolution *emitConceptualTerminalResolutionReceipt `json:"conceptual_terminal_resolution,omitempty"`
	Columns                      []string                                 `json:"columns,omitempty"`
	Items                        []emitAnswerBlockItemV2                  `json:"items,omitempty"`
	Diagram                      *emitAnswerDiagramV2                     `json:"diagram,omitempty"`
	ClaimUses                    []types.RenderedClaimUse                 `json:"claim_uses,omitempty"`
	EdgeAnchors                  []types.DiagramEdgeAnchor                `json:"edge_anchors,omitempty"`
	ParticipantBoundaries        []types.DiagramParticipantBoundary       `json:"participant_boundaries,omitempty"`
	RequestedRelationScope       string                                   `json:"requested_relation_scope,omitempty"`
	RelationClaims               []types.AnswerRelationClaim              `json:"relation_claims,omitempty"`
	FacetIDs                     []string                                 `json:"facet_ids,omitempty"`
	SurfaceRole                  string                                   `json:"surface_role,omitempty"`
}

type emitRuntimeWorkRelationReceipt struct {
	ObservationID string `json:"observation_id"`
	Conclusion    string `json:"conclusion"`
}

type emitConceptualTerminalResolutionReceipt struct {
	EvidenceID string `json:"evidence_id,omitempty"`
	Conclusion string `json:"conclusion"`
}

type emitAnswerBlockItemV2 struct {
	ID                   string   `json:"id,omitempty"`
	Label                string   `json:"label,omitempty"`
	Text                 string   `json:"text,omitempty"`
	Cells                []string `json:"cells,omitempty"`
	CandidateRole        string   `json:"candidate_role,omitempty"`
	SourceInventoryRowID string   `json:"source_inventory_row_id,omitempty"`
	EvidenceIDs          []string `json:"evidence_ids,omitempty"`
	// CitationRef is a pointer so an ABSENT/null citation_ref (the item
	// is uncited → types.CitationRefUnset) is distinguishable from an
	// explicit citation_ref:0 (a valid zero-based index into the first
	// pooled citation). A value FlexInt here collapsed both to 0, which
	// glued citations[0] onto items the LLM left intentionally uncited.
	CitationRef *FlexInt `json:"citation_ref,omitempty"`
	// CitationRefs carries zero or more additional anchors for a visible item.
	// NormalizeEmitAnswerBlock canonicalizes the first available ref into the
	// legacy primary slot and deduplicates the remainder.
	CitationRefs []FlexInt `json:"citation_refs,omitempty"`
}

type emitAnswerDiagramV2 struct {
	Kind                  string                                     `json:"kind"`
	Language              string                                     `json:"language,omitempty"`
	Body                  string                                     `json:"body"`
	RuntimeNotesV1        []types.RuntimeDiagramNoteSelection        `json:"runtime_notes_v1,omitempty"`
	RuntimeParticipantsV1 []types.RuntimeDiagramParticipantSelection `json:"runtime_participants_v1,omitempty"`
}

// executeAnswerDocumentV2 handles block-only emits. It validates the
// schema, rejects mixed V1+V2 fields, and writes
// the typed AnswerDocumentV2 to MutableState via
// SetAnswerDocumentV2. The result Summary string mirrors V1's tone
// so finalize_preview / orchestrator hooks render consistent
// per-call text.
func executeAnswerDocumentV2(toolName string, ctx *types.BusContext, raw json.RawMessage, now time.Time) (result types.ToolResult, err error) {
	// V2-3 fold-in (§40.44): ONE result-exit choke point for the optional
	// carriers of this call (the root-cause selector).
	carriers := newOptionalCarrierLedger(toolName)
	defer func() { result = carriers.finalize(result) }()
	carriers.captureTraceRootCauseParamIntegrity(raw)
	// §40.44 G-emit-faces fold-in #1: the selector commit tail runs on EVERY
	// exit after the selector was resolved (zero-value selection before that
	// = no-op) — the pre-emit hard-hint reject remembers the rejected draft
	// as the next patch base (★16), so a valid selector riding it must be
	// staged and an invalid one disclosed + marked, exactly like the patch
	// executor's reject exits.
	var rootCauseSelection traceRootCauseSelection
	defer func() { commitTraceRootCauseSelection(ctx, result, err, rootCauseSelection) }()
	prepared, bodyErr, _ := prepareAnswerArgumentEnvelope(raw, (&EmitAnswerDocument{}).Parameters())
	raw = prepared
	if bodyErr != nil {
		rootCauseSelection = resolveTraceRootCauseSelectionFromRawParams(ctx, carriers, raw, false)
		return failEmit(toolName, now, "argument envelope rejected: %s", bodyErr)
	}
	if repaired, ok := normalizeFlatRuntimeWorkBinding(raw); ok {
		logging.Debug("[emit_answer_document] normalized flat runtime_work_binding object")
		raw = repaired
	}
	if repaired, ok := normalizeFlatAnswerSummary(raw); ok {
		logging.Info("[emit_answer_document] moved an unambiguous flat summary block into blocks[]")
		raw = repaired
	}
	var recovery answerDocumentRecoveryReport
	if paths := answerDocumentPayloadOwnershipPaths(raw, answerDocumentFullEmitQuarantineProfile); len(paths) > 0 {
		preserveAnswerDocumentOwnershipDraft(ctx, raw)
		rootCauseSelection = resolveTraceRootCauseSelectionFromRawParams(ctx, carriers, raw, false)
		return failEmitWithRepair(toolName, now, answerDocumentPayloadOwnershipRepair(paths, answerDocumentFullEmitQuarantineProfile), "visible answer field ownership is unresolved: %s", strings.Join(paths, ", "))
	}
	// First pass: detect retired top-level fields (shape / steps /
	// symbols / value / boolean / summary / symbols_completeness).
	// The answer payload lives entirely inside blocks[]; these
	// top-level fields would silently shadow the block contract and
	// must be moved into the appropriate block kind.
	if violation := detectV1FieldsInV2Emit(raw); violation != "" {
		persistRecoveredAnswerDraft(ctx, raw, recovery, nil)
		// §40.43 round-six #4: every reject exit BEFORE the strict decode
		// resolves the selector from the raw payload (see the patch executor)
		// — a valid selector riding the reject is staged, an invalid one is
		// disclosed and marked, through the deferred commit tail.
		rootCauseSelection = resolveTraceRootCauseSelectionFromRawParams(ctx, carriers, raw, false)
		return failEmit(toolName, now,
			"top-level field %q is not accepted; the answer is expressed through blocks[] only — move any answer payload into the appropriate block kind",
			violation)
	}
	// relation_claims is optional typed metadata on the model-authored block
	// that declares the relation. Do not let the general unknown-field
	// quarantine silently discard a document-level misplacement: that turns a
	// precise carrier error into repeated, apparently inexplicable closure
	// failures. We reject only the exact structured key and leave all prose and
	// conclusion ownership with the model.
	if answerDocumentHasTopLevelField(raw, "relation_claims") {
		persistRecoveredAnswerDraft(ctx, raw, recovery, nil)
		rootCauseSelection = resolveTraceRootCauseSelectionFromRawParams(ctx, carriers, raw, false) // §40.43 round-six #4
		return failEmit(toolName, now,
			"top-level field %q is not accepted; place the exact typed claim object(s) under blocks[i].relation_claims on the model-authored block that uses the values (never at $.relation_claims)",
			"relation_claims")
	}
	if paths := answerDocumentStructuralCarrierCorruptionPaths(raw); len(paths) > 0 {
		// Run before compatibility normalizers: an orphan-annotation pass can
		// otherwise absorb the surviving value and erase the delimiter-bearing
		// key that proves model-authored block loss.
		persistRecoveredAnswerDraft(ctx, raw, recovery, nil)
		rootCauseSelection = resolveTraceRootCauseSelectionFromRawParams(ctx, carriers, raw, false) // §40.43 round-six #4
		return failEmitWithRepair(toolName, now, answerDocumentStructuralCarrierCorruptionRepair(paths),
			"answer_document carrier contains serialized JSON boundary text in field name(s): %s; the surviving fields are only a partial model answer",
			strings.Join(paths, ", "))
	}
	if repaired, ok := normalizeMisplacedTraceRootCauseSelection(raw, "trace_root_causes"); ok {
		logging.Warning("[emit_answer_document] re-homed top-level root_causes selection into trace_root_causes via local-model JSON tolerance")
		raw = repaired
	}
	if repaired, ok := normalizeMisplacedTraceRootCauseSchemaVersion(raw, "trace_root_causes"); ok {
		logging.Warning("[emit_answer_document] re-homed exact root-cause schema_version into trace_root_causes via local-model JSON tolerance")
		raw = repaired
	}
	if repaired, ok := normalizeBareTraceRootCauseSelectionCarrier(raw, "trace_root_causes"); ok {
		logging.Warning("[emit_answer_document] wrapped a pure ordered root-cause selection in its current report container")
		raw = repaired
	}

	// Flat-mode tolerance. Some LLMs emit nested arrays as JSON
	// strings ("[{...}]") instead of real arrays — typically a
	// streaming artefact where the model ran the array through
	// JSON.stringify before placing it in the tool-call. We
	// repair top-level blocks[] AND every nested array on each
	// block (items / claim_uses) so the
	// LLM gets accepted instead of forced to retry, while a WARN
	// log surfaces the recovery for operator visibility.
	if repaired, report, ok := repairBlocksAsStringDetailed(raw); ok {
		logging.Warning("[emit_answer_document] blocks[] arrived as JSON-encoded string; re-parsed via flat-mode tolerance path")
		raw = repaired
		recovery = report
	}
	// Run the answer-document's exact, lossless nested-shape compatibility
	// before the generic schema normalizer. Once the public schema names inner
	// fields such as claim_uses[].facet_id, a plural legacy carrier like
	// facet_ids:["x"] can otherwise be similarity-renamed to facet_id while
	// retaining its array value, turning an unambiguous repair into a type
	// error. The local pass knows the container and preserves the existing
	// one-value-repair / multi-value-fail-closed contract.
	if repaired, paths, ok := repairNestedAnswerBlockFields(raw); ok {
		logging.Warning("[emit_answer_document] nested block fields normalized via local-model JSON tolerance (paths: %s)",
			strings.Join(paths, ", "))
		raw = repaired
	}
	if !answerDocumentHasUnresolvedClaimUsePluralFacetIDs(raw, "blocks") {
		raw = applyStructuredPayloadCompatWithLegacyStringFieldRepair(toolName, raw, (&EmitAnswerDocument{}).Parameters(), "exact_resolution")
		// Generic normalization may have lifted a top-level singleton
		// blocks object into blocks[]. Run the exact nested pass once more
		// so its newly reachable block fields receive the same lossless
		// compatibility treatment.
		if repaired, paths, ok := repairNestedAnswerBlockFields(raw); ok {
			logging.Warning("[emit_answer_document] nested block fields normalized after top-level JSON tolerance (paths: %s)",
				strings.Join(paths, ", "))
			raw = repaired
		}
	}
	if repaired, paths, ok := repairOrphanAnswerBlockAnnotations(raw); ok {
		logging.Warning("[emit_answer_document] orphan block annotations merged via local-model JSON tolerance (paths: %s)",
			strings.Join(paths, ", "))
		raw = repaired
	}
	if repaired, paths, ok := quarantineUnknownAnswerDocumentFields(raw, answerDocumentFullEmitQuarantineProfile); ok {
		logging.Warning("[emit_answer_document] quarantined schema-unknown answer-document field(s) without retry: %s",
			strings.Join(paths, ", "))
		raw = repaired
	}
	// A JSON-encoded blocks string reaches this executor before it has a native
	// array shape, so the agent-level compatibility validator cannot check its
	// item discriminators and dispatch-local enum. Recovery remains lossless,
	// but the recovered native carrier must now pass the exact blocks schema
	// projected from this BusContext. This prevents the repair path from
	// laundering a diagram (or another omitted kind/payload) that the same
	// dispatch did not publish to the model.
	if strings.TrimSpace(recovery.Mode) != "" {
		if err := validateRecoveredAnswerBlocksAgainstDispatchSchema(ctx, raw); err != nil {
			persistRecoveredAnswerDraft(ctx, raw, recovery, nil)
			rootCauseSelection = resolveTraceRootCauseSelectionFromRawParams(ctx, carriers, raw, false) // §40.43 round-six #4
			repair := &types.ToolRepair{
				Code:   "answer_doc_recovered_blocks_schema",
				Fields: []string{"blocks"},
				Hint:   "The JSON-encoded blocks[] value was recovered losslessly, but the recovered native blocks do not match this dispatch's projected schema. Re-emit only block kinds and sibling payload fields present in the current emit_answer_document schema; preserve the answer facts and citations.",
			}
			return failEmitWithRepair(toolName, now, repair,
				"recovered blocks[] does not match the current dispatch schema: %v", err)
		}
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var p emitAnswerDocumentV2Params
	if err := dec.Decode(&p); err != nil {
		persistRecoveredAnswerDraft(ctx, raw, recovery, nil)
		// §40.43 round-seven #2: a strict-decode reject (unknown field / type
		// mismatch on a SIBLING field — caveats objects, exact_resolution
		// string, document_model number, …) is still a JSON object, and the
		// selector is a raw top-level field the raw resolver reads perfectly;
		// this exit is NOT the ledger's carve-out (only a payload that is not
		// a JSON object is). A valid selector riding it is staged, an invalid
		// one disclosed + marked, through the deferred commit tail.
		rootCauseSelection = resolveTraceRootCauseSelectionFromRawParams(ctx, carriers, raw, false)
		return failStrictDecode(toolName, now, err, answerDocumentV2MisplacedHints, raw, &p)
	}
	// §40.44 G-emit-faces fold-in #1: resolve the optional selector
	// immediately after the strict decode, BEFORE any reject or pre-emit
	// check (the resolver needs only ctx + the submitted field; persist has
	// not run). It never owns answer eligibility; an ignored selector is
	// disclosed on whichever result this call returns, never only logged, and
	// the deferred commit tail stages/marks it on every exit.
	rootCauseSelection = resolveTraceRootCauseSelectionForEmit(ctx, carriers, p.TraceRootCauses, false)
	if id := p.FrameSelectionTableID; id != "" {
		i := slices.IndexFunc(p.Blocks, func(b emitAnswerBlockV2) bool { return b.ID == id })
		if !frameSelectionTableAvailable(ctx.Mutable.RequestModel()) || !rootCauseSelection.boundFromSubmit || len(rootCauseSelection.report.RootCauses) == 0 ||
			i < 0 || p.Blocks[i].Kind != string(types.BlockTable) || len(p.Blocks[i].Columns) != 0 || len(p.Blocks[i].Items) != 0 {
			return failEmit(toolName, now, "frame_selection_table_block_id requires an empty table and a nonempty bound frame selection in this call. Omit the link for a custom table.")
		}
		p.Blocks[i].Columns, p.Blocks[i].Items = frameSelectionRows(rootCauseSelection.report, requestedAnswerDocumentLanguage(ctx))
	}
	if binding := p.RuntimeWorkBinding; binding != nil && len(p.Blocks) > 0 {
		owner := slices.IndexFunc(p.Blocks, func(block emitAnswerBlockV2) bool { return block.ID == binding.BlockID })
		if binding.BlockID == "" || owner < 0 {
			return failEmit(toolName, now, "runtime_work_binding.block_id must name a block submitted in blocks[]")
		}
		block := &p.Blocks[owner]
		if block.RuntimeWorkRelation != nil && *block.RuntimeWorkRelation != binding.emitRuntimeWorkRelationReceipt {
			return failEmit(toolName, now, "runtime_work_binding conflicts with the selected block's runtime_work_relation")
		}
		if block.SurfaceRole != "" && block.SurfaceRole != string(types.SurfacePrincipal) {
			return failEmit(toolName, now, "runtime_work_binding must select a principal block")
		}
		block.RuntimeWorkRelation = &binding.emitRuntimeWorkRelationReceipt
		block.SurfaceRole = string(types.SurfacePrincipal)
		for _, facet := range []string{string(types.RequestedAnswerDimensionRuntimeWorkRelation), string(types.FacetObservedArtifactFact)} {
			if !slices.Contains(block.FacetIDs, facet) {
				block.FacetIDs = append(block.FacetIDs, facet)
			}
		}
		claim := types.RenderedClaimUse{FacetID: string(types.FacetObservedArtifactFact), ClaimForm: types.ClaimExternalObservation}
		if !slices.Contains(block.ClaimUses, claim) {
			block.ClaimUses = append(block.ClaimUses, claim)
		}
	}

	// document_model is no longer surfaced to the LLM. The system
	// runs only one carrier so any value (or absence) the model
	// happens to emit is silently accepted — the dispatcher always
	// routes to this executor and the typed model is hardcoded
	// downstream. Future migration to a second carrier would
	// re-introduce validation here.
	if len(p.Blocks) == 0 {
		persistRecoveredAnswerDraft(ctx, raw, recovery, nil)
		repair := &types.ToolRepair{
			Code:   types.ToolRepairCodeAnswerDocBlocksRequired,
			Fields: []string{"blocks"},
			Hint:   "Re-emit a complete `emit_answer_document` payload with a non-empty `blocks[]` array. Preserve the same answer facts and citations; do not send only `citations[]`, metadata, or free-form prose outside the tool call.",
		}
		if p.RuntimeWorkBinding != nil {
			repair.Hint = "The previous call supplied a binding but omitted the answer. Write the missing blocks in one call, preserving the chosen binding if the current schema still offers its pair. The evidence and causal limits remain those of the current dispatch."
		}
		// Advertise the retained prior draft so the model knows its
		// previous blocks are recoverable via emit_answer_document_patch
		// unchanged_block_ids instead of re-typing the whole document.
		if count, source := answerDocPriorDraftSnapshot(ctx); count > 0 {
			repair.Metadata = map[string]string{
				"prior_draft_block_count": strconv.Itoa(count),
				"prior_draft_source":      source,
			}
			repair.Hint += fmt.Sprintf(" A prior structured draft with %d block(s) is retained: recover it with emit_answer_document_patch (unchanged_block_ids preserves those blocks byte-identical).", count)
		}
		return failEmitWithRepair(toolName, now, repair,
			"blocks[] is required and must be non-empty")
	}

	// Build typed AnswerDocumentV2 — per-block validation lives in
	// NormalizeEmitAnswerBlock (shared with the patch path so a typed
	// annotation field added to AnswerBlock surfaces in BOTH paths).
	// Merged-doc invariants (block-id uniqueness, diagram payload,
	// max blocks) are enforced inside ApplyAndPersistMutation so
	// both paths share them.
	doc := &types.AnswerDocumentV2{
		DocumentModel:         "v2",
		Citations:             enrichCitationsWithEnclosingFunction(decodeEmitCitations(ctx, p.Citations), ctx),
		ExactResolution:       p.ExactResolution,
		MissingRequestedRoles: p.MissingRequestedRoles,
		Caveats:               p.Caveats,
		Snippets:              convertEmitCodeSnippetsToTyped(p.Snippets),
	}
	// §29.174 RUN2AUDIT-1 F6: the model-submitted citation count is the
	// baseline for the accepted-summary submitted→registered delta
	// disclosure. runnable_2.txt shipped "emit_answer_document blocks=3
	// citations=5" followed by "答案草稿已写入：3 个区块 · 0 条引用" with
	// zero explanation for the 5→0 drop (runtime-artifact references are
	// deliberately rerouted through the E# evidence index; the reroute
	// was correct, the silence was the defect).
	submittedCitations := len(doc.Citations)
	droppedRuntimeArtifactCitations := 0
	droppedPseudoObservationCitations := 0
	// entry.modelIndex, never the loop position: validation-error
	// fieldPaths must name the block's index in the MODEL's own
	// blocks[] array, not its system-shifted post-split position.
	blockEntries, displayFields := compactNativeDisplayOnlyBlockFragments(p.Blocks)
	if len(displayFields) > 0 {
		logging.Warning("[emit_answer_document] native display-only block fragment(s) absorbed without retry: %s",
			strings.Join(displayFields, ", "))
	}
	if repaired, fields := materializeFullEmitBlockIDs(blockEntries); len(fields) > 0 {
		blockEntries = repaired
		logging.Warning("[emit_answer_document] materialized missing internal block id(s) without retry: %s",
			strings.Join(fields, ", "))
	}
	// V2-4 (§40.51): every block's normalize error is listed in ONE reject
	// (the patch twin does the same for replace/add); a single error keeps
	// its historical text byte-identical.
	var blockViolations []string
	var caliberFields []string
	completeRejectedProjection := true
	view := types.BuildAnswerSemanticViewForBusContext(ctx)
	measurementContract := runtimeMeasurementContractForView(view)
	for _, entry := range splitFusedDiagramBlockEntries(toolName, blockEntries) {
		blk, err := NormalizeEmitAnswerBlock(entry.raw, fmt.Sprintf("blocks[%d]", entry.modelIndex), measurementContract)
		if err != nil {
			if _, ok := err.(invalidTraceCaliber); ok {
				caliberFields = append(caliberFields, fmt.Sprintf("blocks[%d].trace_causal_claim_caliber", entry.modelIndex))
			}
			blockViolations = append(blockViolations, err.Error())
			if _, shapeOnly := err.(answerStructuredTableShapeError); !shapeOnly {
				completeRejectedProjection = false
				continue
			}
		}
		blk.FrameSelectionTable = p.FrameSelectionTableID != "" && blk.ID == p.FrameSelectionTableID
		doc.Blocks = append(doc.Blocks, blk)
		if entry.companionLineage != nil {
			doc.BlockCompanionLineages = append(doc.BlockCompanionLineages, *entry.companionLineage)
		}
	}
	if len(blockViolations) > 0 {
		if completeRejectedProjection && !answerDocumentRecoveryLostUnattachedBlocks(recovery) && types.ValidateAnswerDocumentPatchBaseIdentity(doc) == nil {
			rememberRejectedAnswerDocumentDraft(ctx, doc)
		}
		persistRecoveredAnswerDraft(ctx, raw, mergeAnswerDocumentRecoveryAttachments(recovery, doc), doc)
		rejected, err := failEmit(toolName, now, "%s", emitBlockViolationsMessage(blockViolations))
		if len(blockViolations) == 1 && len(caliberFields) == 1 && !answerDocumentRecoveryLostUnattachedBlocks(recovery) {
			rejected.Repair = &types.ToolRepair{Code: InvalidTraceCaliber, Fields: caliberFields}
		}
		return rejected, err
	}
	doc.BlockCompanionLineages = types.NormalizeAnswerBlockCompanionLineages(doc.BlockCompanionLineages)
	if changed, fields := normalizeAnswerDocumentBlockIDSurface(doc); changed {
		logging.Warning("[emit_answer_document] id duplicate(s) normalized via transactional tolerance: %s",
			strings.Join(fields, ", "))
	}
	if err := types.ValidateAnswerDocumentPatchBaseIdentity(doc); err != nil {
		rememberRejectedAnswerDocumentDraft(ctx, doc)
		persistRecoveredAnswerDraft(ctx, raw, mergeAnswerDocumentRecoveryAttachments(recovery, doc), doc)
		return failEmit(toolName, now, "%s", err)
	}
	if answerDocumentRecoveryLostUnattachedBlocks(recovery) {
		persistRecoveredAnswerDraft(ctx, raw, mergeAnswerDocumentRecoveryAttachments(recovery, doc), doc)
		return failEmitWithRepair(toolName, now, answerDocumentLossyBlocksRecoveryRepair(recovery),
			"structured recovery could not preserve every visible blocks[] item (%d candidate block(s), %d structured block(s), %d recovered attachment(s)); re-emit a complete native JSON blocks[] array, not a JSON-encoded string",
			recovery.CandidateBlocks, recovery.RecoveredBlocks, len(recovery.Attachments))
	}
	visibleRecovery := mergeAnswerDocumentRecoveryAttachments(recovery, doc)
	// Quote pass ORDER (QCE GAP-B 2026-07-05): this first pass runs
	// BEFORE the pre-emit repair chain on purpose — quote-driven
	// citation_ref repairs inside the chain
	// (normalizeItemCitationRefsByUniqueBacktickCitationQuote) need the
	// model-authored + source-verified quotes as their matching signal.
	// Citations that are still quoteless after this pass (repair-chain
	// appended ones, plus any bare model citation this pass could not
	// fill) are retried by the gated passes at the end of
	// normalizeAnswerDocumentForPreEmit and before persist in
	// persistMergedAnswerDocument. Do not reorder any of these passes
	// alone.
	if fixed := normalizeInvalidCurrentSourceCitationRows(doc, ctx); fixed > 0 {
		logging.Warning("[%s] removed or detached %d invalid current-source citation row carrier(s)", toolName, fixed)
	}
	if fixed := normalizeCurrentSourceCitationQuotes(doc, ctx); fixed > 0 {
		recordCitationQuoteRewriteDegradation(ctx, fixed)
		logCurrentSourceCitationQuoteRepairs(toolName, fixed)
	}
	// Model-authority red line: typed exclusion policy is supplied to the
	// finalizer as guidance and to structured validators as evidence. It must
	// never become a post-hoc token replacement pass over model-authored text.

	// P1 (2026-05-10) — emit-time pre-validation chokepoint.
	// Before we persist the doc, run the structural checks and split
	// their typed hints through the central ViolationKind registry.
	// SoftByDefault hints are logged as advisories and allowed to
	// reach the post-emit caveat path; only genuinely hard hints
	// reject the tool call.
	//
	// View-aware: when no view is available (single-shot tests,
	// pre-AnalysisIR paths) the pre-check returns nil and the
	// post-emit chain in internal/orchestrator runs unchanged.
	if view != nil {
		preEmitCtx := newPreEmitCheckContext(ctx)
		// Capture model-owned citation-index carriers before any deterministic
		// repair can add, move, or remove an item citation. B1224's exact
		// evidence-ID adoption gate must never fire on a system-created ref.
		markModelSubmittedItemCitationRefs(doc)
		markModelSubmittedItemEvidenceIDAdoptionRequired(doc, view, preEmitCtx)
		if fixed := carryForwardCitationsFromRejectedDraft(doc, ctx); fixed > 0 {
			logging.Warning("[emit_answer_document] restored %d citation(s) from previous answer draft", fixed)
		}
		if fixed := promoteRecoveredDiagramBlocks(doc, view, visibleRecovery); fixed > 0 {
			logging.Warning("[emit_answer_document] promoted %d recovered diagram attachment(s) into diagram block(s)", fixed)
			recovery.Attachments = filterAttachmentsAlreadyRepresentedInDocument(recovery.Attachments, doc)
			visibleRecovery.Attachments = filterAttachmentsAlreadyRepresentedInDocument(visibleRecovery.Attachments, doc)
		}
		normalizeAnswerDocumentForPreEmit(toolName, doc, view, ctx, preEmitCtx)
		droppedRuntimeArtifactCitations = preEmitCtx.citationsDroppedRuntimeArtifact
		droppedPseudoObservationCitations = preEmitCtx.citationsDroppedPseudoObservation
		if hints := runPreEmitChecksWithContext(doc, view, preEmitOracleFromCtx(ctx), preEmitCtx); len(hints) > 0 {
			if summaries, edges := repairTraceAnswerPresentation(doc, view, ctx, hints); summaries+edges > 0 {
				logging.Info("[emit_answer_document] repaired Trace presentation locally: supplemental_sections=%d unsupported_call_arrows_removed=%d", summaries, edges)
				hints = runPreEmitChecksWithContext(doc, view, preEmitOracleFromCtx(ctx), preEmitCtx)
			}
			if fixed := materializeRequiredCaveatWhenOnlyMissing(doc, view, hints, ctx); fixed > 0 {
				logging.Warning("[emit_answer_document] materialized %d required caveat block(s) from uncertainty contract", fixed)
				hints = runPreEmitChecksWithContext(doc, view, preEmitOracleFromCtx(ctx), preEmitCtx)
			}
			hardHints, advisoryHints := splitPreEmitHintsByGate(hints)
			if len(advisoryHints) > 0 {
				logSoftPreEmitAdvisory(toolName, "pre-emit structural", advisoryHints)
			}
			if len(hardHints) > 0 {
				rememberRejectedAnswerDocumentDraft(ctx, doc)
				persistRecoveredAnswerDraft(ctx, raw, visibleRecovery, doc)
				return failEmitWithRepair(toolName, now, withRuntimeMeasurementBindingRepair(emitFixHintsRepair(hardHints), doc, view),
					"%s", formatEmitFixHintsWithRetryCompanions(hardHints, advisoryHints))
			}
		}
	}
	if hints := preCheckModelSurfaceTerms(doc, ctx); len(hints) > 0 {
		if len(hints) > 0 {
			logSoftPreEmitAdvisory(toolName, "model-emitted surface_terms", hints)
		}
	}
	citationsBeforeUnusedPrune := len(doc.Citations)
	if fixed := normalizeUnusedCitationPoolEntries(doc, ctx); fixed > 0 {
		logging.Warning("[%s] pruned/remapped %d unused citation-pool slot(s) after deterministic citation normalization", toolName, fixed)
	}
	prunedUnusedCitations := citationsBeforeUnusedPrune - len(doc.Citations)

	// v3 B4 (2026-05-04): route the full-emit write through the
	// unified mutation runtime — same chokepoint as the patch path,
	// merged-doc validation + persist + telemetry shared.
	//
	// A2 件6 (§29.178 B 批 P3 移交, 2026-07-21) comment 失实修. EVOLUTION
	// RECORD: this comment used to claim the two faces "cannot fork" because
	// the registered count reads the persisted document — TRUE for the count
	// itself, but the wording 「N 条提交 → M 条入册」 implied 入册 ⊆ 提交,
	// which is FALSE when the persist chain RE-MINTS citations (QCE GAP-B:
	// row normalization inside ApplyAndPersistMutation can appendOrReuse
	// fresh file:line pool entries that the model never submitted). The
	// pool size entering the persist call is snapshotted below and the net
	// persist-minted count is disclosed as its own token, so the delta note
	// stops implying a pure submitted→surviving mapping.
	poolAtPersistEntry := len(doc.Citations)
	mutation := types.NewReplaceAllMutation(doc)
	// The optional selector was resolved right after the strict decode and is
	// committed by the deferred commitTraceRootCauseSelection on every exit.
	res, err := ApplyAndPersistMutation(ctx, toolName, mutation, nil, now)
	if err == nil && res.Success && ctx != nil && ctx.Mutable != nil {
		// §29.174 F6: disclose the submitted→registered citation delta
		// on the accepted summary. The registered count is read from the
		// PERSISTED merged document (the same value the summary's
		// "citations=N" reports). The suffix is appended here — not in the
		// shared mutation runtime — because only the full-emit path knows
		// the model's submitted pool size for this call.
		if merged := ctx.Mutable.AnswerDocumentV2(); merged != nil {
			mintedPersist := len(merged.Citations) - poolAtPersistEntry
			res.Summary += answerDocumentCitationLedgerSuffix(submittedCitations, len(merged.Citations),
				droppedRuntimeArtifactCitations, droppedPseudoObservationCitations, prunedUnusedCitations,
				mintedPersist)
		}
		attachments := filterAcceptedAnswerDisplayAttachments(doc, recovery.Attachments)
		ctx.Mutable.SetAnswerDisplayAttachments(attachments)
		if len(attachments) > 0 {
			logging.Warning("[emit_answer_document] preserved %d recovered display attachment(s) after %s recovery (candidate_blocks=%d recovered_blocks=%d)",
				len(attachments), recovery.Mode, recovery.CandidateBlocks, recovery.RecoveredBlocks)
		}
	}
	// The outcome disclosure, when any, is attached by the deferred finalize
	// after the citation-ledger suffix, so line one stays the accepted counts
	// line and the disclosure is its own line; the selector commit tail is
	// the deferred commitTraceRootCauseSelection.
	return res, err
}

func validateRecoveredAnswerBlocksAgainstDispatchSchema(ctx *types.BusContext, raw json.RawMessage) error {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		return err
	}
	blocks, ok := document["blocks"]
	if !ok {
		return fmt.Errorf("blocks property is missing after recovery")
	}
	view := types.BuildAnswerSemanticViewForBusContext(ctx)
	schema := BuildAnswerDocumentParametersFor(view, runtimeDiagramRelationsForContext(ctx))
	schema = projectAnswerRuntimeComparison(schema, ctx, "blocks")
	var schemaRoot struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(schema, &schemaRoot); err != nil {
		return fmt.Errorf("projected schema is invalid: %w", err)
	}
	blocksSchema, ok := schemaRoot.Properties["blocks"]
	if !ok {
		return fmt.Errorf("projected schema does not expose blocks")
	}
	if view != nil {
		// §391 T2: the schema offers one selector per typed table identity;
		// a witnessing call's own selector names the same table and still
		// binds, so it is checked as the offered selector it resolves to.
		blocks = RuntimeMeasurementOfferedSelectors(blocks, view.RuntimeMeasurementContract)
	}
	return toolparam.Validate(blocks, blocksSchema)
}

// RuntimeMeasurementOfferedSelectors rewrites, in a copy used only for schema
// validation, every runtime_measurement selector of a repeated table
// publication to the offered selector of the same typed identity. Both schema
// checks of an answer argument read it: the recovered-JSON path here and the
// agent's repaired-subtree check (toolparam.ValidateRepairs, §391 N7).
func RuntimeMeasurementOfferedSelectors(blocks json.RawMessage, contract *types.RuntimeMeasurementContract) json.RawMessage {
	if contract == nil {
		return blocks
	}
	var value any
	if json.Unmarshal(blocks, &value) != nil {
		return blocks
	}
	changed := false
	var walk func(any)
	walk = func(node any) {
		switch v := node.(type) {
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			if selector, ok := v["runtime_measurement"].(map[string]any); ok {
				id, idOK := selector["observation_id"].(string)
				view, viewOK := selector["view"].(string)
				if idOK && viewOK {
					offeredID, offeredView := contract.OfferedSelector(id, types.RuntimeMeasurementView(view))
					if offeredID != id || string(offeredView) != view {
						selector["observation_id"], selector["view"] = offeredID, string(offeredView)
						changed = true
					}
				}
			}
			for _, item := range v {
				walk(item)
			}
		}
	}
	walk(value)
	if !changed {
		return blocks
	}
	out, err := json.Marshal(value)
	if err != nil {
		return blocks
	}
	return out
}

// answerDocumentCitationLedgerSuffix renders the machine-readable
// submitted→registered citation delta tokens appended to the accepted
// tool-result summary (§29.174 RUN2AUDIT-1 F6). Token spelling is
// load-bearing: none of the keys may contain the literal "citations="
// (the renderer's registered-count regex `citations=([0-9]+)` scans
// greedily and would otherwise re-bind to the suffix). The renderer
// (internal/render/structured_tool_summary.go) words these tokens into
// the user-facing "N 条提交 → M 条入册" note; delta == 0 renders
// nothing, keeping the pre-§29.174 summary byte-identical.
// A2 件6 (2026-07-21): mintedPersist is the NET pool growth across the
// persist chain (registered − pool-at-persist-entry, floored at 0 by the
// caller passing the raw difference; ≤0 emits nothing). It fires the suffix
// even on submitted == registered when a PRE-persist drop offsets an
// in-persist mint (net > 0 at the persist boundary).
// Dual-review F7 (2026-07-21, known residual — filed, QCE GAP-B family):
// net counting means visibility stops at net growth > 0 — an IN-chain
// offsetting churn ("drop one, mint one" inside the persist chain) nets to
// zero and stays silent. Root-fix direction on record: count the persist
// chain's dropped and minted entries as two separate tokens instead of one
// net difference.
func answerDocumentCitationLedgerSuffix(submitted, registered, redirectedRuntime, rejectedForm, prunedUnused, mintedPersist int) string {
	if submitted == registered && mintedPersist <= 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, " citations_submitted=%d", submitted)
	if redirectedRuntime > 0 {
		fmt.Fprintf(&b, " citations_redirected_runtime=%d", redirectedRuntime)
	}
	if rejectedForm > 0 {
		fmt.Fprintf(&b, " citations_rejected_form=%d", rejectedForm)
	}
	if prunedUnused > 0 {
		fmt.Fprintf(&b, " citations_pruned_unused=%d", prunedUnused)
	}
	if mintedPersist > 0 {
		fmt.Fprintf(&b, " citations_minted_persist=%d", mintedPersist)
	}
	return b.String()
}

// detectV1FieldsInV2Emit scans the raw JSON for any top-level field
// that belongs to V1's shape-specific schema. Returns the first
// offending field name, or "" when none are present. The check is
// intentionally a flat regex-free string match because the field
// list is short and explicit.
func detectV1FieldsInV2Emit(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return ""
	}
	v1Fields := []string{
		"shape",
		"steps",
		"symbols",
		"value",
		"boolean",
		"symbols_completeness",
		"summary",
	}
	for _, f := range v1Fields {
		if _, present := probe[f]; present {
			return f
		}
	}
	return ""
}

type answerDocumentRecoveryReport struct {
	Mode                  string
	Lossless              bool
	CandidateBlocks       int
	RecoveredBlocks       int
	CandidateKinds        []types.AnswerBlockKind
	RecoveredKinds        []types.AnswerBlockKind
	DroppedVisiblePayload bool
	UnownedVisibleFields  []string
	Attachments           []types.AnswerDisplayAttachment
	Diagnostics           []string
}

func persistRecoveredAnswerDraft(ctx *types.BusContext, raw json.RawMessage, report answerDocumentRecoveryReport, doc *types.AnswerDocumentV2) {
	if ctx == nil || ctx.Mutable == nil {
		return
	}
	attachments := ctx.Mutable.AnswerDisplayAttachments()
	initialLen := len(attachments)
	appendReport := func(r answerDocumentRecoveryReport) {
		for _, att := range r.Attachments {
			attachments = appendRecoveredAttachment(attachments, att)
		}
	}
	appendDoc := func(candidate *types.AnswerDocumentV2, source string) bool {
		if candidate == nil || len(candidate.Blocks) == 0 {
			return false
		}
		appendReport(mergeAnswerDocumentRecoveryAttachments(answerDocumentRecoveryReport{
			Mode: source,
		}, candidate))
		if att, ok := answerDocumentDraftTextAttachment(candidate, source); ok {
			attachments = appendRecoveredAttachment(attachments, att)
			return true
		}
		return false
	}
	appendReport(report)
	addedDoc := false
	if len(bytes.TrimSpace(raw)) > 0 {
		if rec, ok := recoverAnswerDocumentV2FromRawCandidate(raw); ok {
			appendReport(answerDocumentRecoveryReport{Mode: rec.Mode, Attachments: rec.Attachments})
			addedDoc = appendDoc(rec.Document, rec.Mode)
		}
	}
	if !addedDoc {
		source := strings.TrimSpace(report.Mode)
		if source == "" {
			source = "rejected_answer_document"
		}
		addedDoc = appendDoc(doc, source)
	}
	if len(attachments) == initialLen {
		return
	}
	ctx.Mutable.SetAnswerDisplayAttachments(attachments)
	logging.Warning("[emit_answer_document] preserved %d recovered display attachment(s) from rejected answer draft",
		len(attachments)-initialLen)
}

func mergeAnswerDocumentRecoveryAttachments(report answerDocumentRecoveryReport, doc *types.AnswerDocumentV2) answerDocumentRecoveryReport {
	if doc == nil || len(doc.Blocks) == 0 {
		return report
	}
	for _, blk := range doc.Blocks {
		att, ok := displayAttachmentFromAnswerDiagramBlock(blk)
		if !ok {
			continue
		}
		report.Attachments = appendRecoveredAttachment(report.Attachments, att)
	}
	if len(report.Attachments) > 0 && strings.TrimSpace(report.Mode) == "" {
		report.Mode = "rejected_answer_document"
	}
	return report
}

func answerDocumentDraftTextAttachment(doc *types.AnswerDocumentV2, source string) (types.AnswerDisplayAttachment, bool) {
	body := renderRecoveredAnswerDocumentDraft(doc)
	if body == "" {
		return types.AnswerDisplayAttachment{}, false
	}
	att := types.AnswerDisplayAttachment{
		Kind:   types.AnswerDisplayAttachmentMarkdown,
		Body:   body,
		Source: "emit_answer_document.rejected_payload",
		Reason: "rejected structured answer draft contained user-visible text",
	}
	if strings.TrimSpace(source) != "" {
		att.Source = "emit_answer_document." + strings.TrimSpace(source)
	}
	att.Hash = answerDisplayAttachmentHash(att.Kind, att.Language, att.Body)
	return att, true
}

func answerDocumentRecoveryLostUnattachedBlocks(report answerDocumentRecoveryReport) bool {
	if len(report.UnownedVisibleFields) > 0 {
		return true
	}
	if strings.TrimSpace(report.Mode) == "" || report.Lossless {
		return false
	}
	recoveredVisible := report.RecoveredBlocks + len(report.Attachments)
	return report.CandidateBlocks > recoveredVisible
}

func answerDocumentLossyBlocksRecoveryRepair(report answerDocumentRecoveryReport) *types.ToolRepair {
	return &types.ToolRepair{
		Code:   "answer_doc_lossy_blocks_string_recovery",
		Fields: []string{"blocks"},
		Hint:   "Re-emit `emit_answer_document` with `blocks` as a complete native JSON array of block objects. Do not JSON-encode the array as a string, and preserve every model-authored visible block from the previous draft.",
		Metadata: map[string]string{
			"candidate_blocks":      strconv.Itoa(report.CandidateBlocks),
			"recovered_blocks":      strconv.Itoa(report.RecoveredBlocks),
			"recovered_attachments": strconv.Itoa(len(report.Attachments)),
			"candidate_kinds":       answerDocumentBlockKindsMetadata(report.CandidateKinds),
			"recovered_kinds":       answerDocumentBlockKindsMetadata(report.RecoveredKinds),
			"recovery_mode":         strings.TrimSpace(report.Mode),
		},
	}
}

func answerDocumentBlockKindsMetadata(kinds []types.AnswerBlockKind) string {
	if len(kinds) == 0 {
		return ""
	}
	out := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		s := strings.TrimSpace(string(kind))
		if s == "" {
			continue
		}
		out = append(out, s)
	}
	return strings.Join(out, ",")
}

func renderRecoveredAnswerDocumentDraft(doc *types.AnswerDocumentV2) string {
	if doc == nil {
		return ""
	}
	var b strings.Builder
	for _, blk := range doc.Blocks {
		if blk.Kind == types.BlockDiagram {
			continue
		}
		if title := strings.TrimSpace(blk.Title); title != "" {
			if blk.Kind == types.BlockSummary {
				fmt.Fprintf(&b, "## %s\n\n", title)
			} else {
				fmt.Fprintf(&b, "### %s\n\n", title)
			}
		}
		if text := strings.TrimSpace(blk.Text); text != "" {
			b.WriteString(text)
			b.WriteString("\n\n")
		}
		for i, item := range blk.Items {
			line := recoveredAnswerItemLine(doc, blk.Kind, item, i)
			if line == "" {
				continue
			}
			b.WriteString(line)
			b.WriteByte('\n')
		}
		if len(blk.Items) > 0 {
			b.WriteByte('\n')
		}
	}
	if len(doc.Caveats) > 0 {
		b.WriteString("Caveats:\n")
		for _, caveat := range doc.Caveats {
			if caveat = strings.TrimSpace(caveat); caveat != "" {
				fmt.Fprintf(&b, "- %s\n", caveat)
			}
		}
		b.WriteByte('\n')
	}
	if len(doc.Citations) > 0 {
		b.WriteString("References:\n")
		for _, cite := range doc.Citations {
			if ref := recoveredCitationRef(cite); ref != "" {
				fmt.Fprintf(&b, "- %s\n", ref)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func recoveredAnswerItemLine(doc *types.AnswerDocumentV2, kind types.AnswerBlockKind, item types.AnswerBlockItem, idx int) string {
	label := strings.TrimSpace(item.Label)
	text := strings.TrimSpace(item.Text)
	if label == "" && text == "" {
		return ""
	}
	body := text
	if label != "" && text != "" {
		body = label + ": " + text
	} else if label != "" {
		body = label
	}
	if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) {
		if ref := recoveredCitationRef(doc.Citations[item.CitationRef]); ref != "" {
			body += " (" + ref + ")"
		}
	}
	if kind == types.BlockOrderedList {
		return fmt.Sprintf("%d. %s", idx+1, body)
	}
	return "- " + body
}

func recoveredCitationRef(c types.Citation) string {
	file := strings.TrimSpace(c.File)
	if file == "" {
		return ""
	}
	if c.Line <= 0 {
		return file
	}
	if c.LineEnd > c.Line {
		return fmt.Sprintf("%s:%d-%d", file, c.Line, c.LineEnd)
	}
	return fmt.Sprintf("%s:%d", file, c.Line)
}

func displayAttachmentFromAnswerDiagramBlock(blk types.AnswerBlock) (types.AnswerDisplayAttachment, bool) {
	if blk.Kind != types.BlockDiagram || blk.Diagram == nil {
		return types.AnswerDisplayAttachment{}, false
	}
	body := strings.TrimSpace(blk.Diagram.Body)
	if body == "" {
		return types.AnswerDisplayAttachment{}, false
	}
	lang := strings.TrimSpace(blk.Diagram.Language)
	if lang == "" {
		lang = "mermaid"
	}
	att := types.AnswerDisplayAttachment{
		Kind:     types.AnswerDisplayAttachmentDiagram,
		Title:    blk.Title,
		Language: lang,
		Body:     body,
		Source:   "emit_answer_document.rejected_payload",
		Reason:   "rejected structured answer draft contained a visible diagram",
	}
	att.Hash = answerDisplayAttachmentHash(att.Kind, att.Language, att.Body)
	return att, true
}

func rememberRejectedAnswerDocumentDraft(ctx *types.BusContext, doc *types.AnswerDocumentV2) {
	if ctx == nil || ctx.Mutable == nil || doc == nil || len(doc.Blocks) == 0 {
		return
	}
	ctx.Mutable.SetLastRejectedAnswerDocumentV2(doc)
}

func normalizeAnswerDocumentForPreEmit(toolName string, doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext, pctx *preEmitCheckContext) {
	if doc == nil || view == nil {
		return
	}
	if n := repairRuntimeComparisonSummaries(doc, view, ctx); n > 0 {
		logging.Info("[%s] moved %d surplus Trace comparison summaries to sections", toolName, n)
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	// The model may still follow a legacy citation-pool instruction even when
	// this dispatch exposes stable current-source evidence IDs. If every
	// model-selected citation resolves to one and only one accepted evidence
	// identity, preserve that exact selection as the stable carrier before any
	// pool mutation. Ambiguous locations remain on the existing fail-closed
	// correction lane; no visible answer content participates in this pass.
	if fixed := normalizeUniqueModelCitationRefsToEvidenceIDs(doc, view, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeUniqueModelCitationRefsToEvidenceIDs", fixed)
		logging.Warning("[%s] stabilized %d uniquely selected current-source item citation set(s) as evidence IDs", toolName, fixed)
	}
	// B649-CITATIONPOOLCOLLISION1: quarantine every model-submitted
	// out-of-range item reference before any typed repair is allowed to append
	// citations. Otherwise an empty/short model pool plus refs such as
	// 0,1,3,4,2 can be accidentally "made valid" by unrelated citations that
	// earlier items append at those indexes. That turns a structurally invalid
	// carrier into a wrong source binding solely because of iteration order.
	// Detaching first is lossless for authority: the normalizers below may bind
	// the item again only from typed evidence/source-inventory rows. No answer
	// prose or request text is consulted.
	if fixed := normalizeOutOfRangeCitationRefsBeforePoolGrowth(doc); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeOutOfRangeCitationRefsBeforePoolGrowth", fixed)
		logging.Warning("[%s] quarantined %d out-of-range item citation_ref value(s) before citation-pool growth", toolName, fixed)
	}
	if fixed := normalizeInvertedCitationLineRanges(doc); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeInvertedCitationLineRanges", fixed)
		logging.Warning("[%s] swapped %d inverted citation line range(s) (line/line_end transposition)", toolName, fixed)
	}
	if fixed := normalizeInvisibleOutOfRangeCitationRefs(doc); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeInvisibleOutOfRangeCitationRefs", fixed)
		logging.Warning("[%s] detached %d invisible out-of-range citation_ref carrier(s)", toolName, fixed)
	}
	if fixed := normalizeOrphanDiagramEdgeAnchors(doc, view); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeOrphanDiagramEdgeAnchors", fixed)
		logging.Warning("[%s] detached %d orphan diagram edge anchor(s) after all typed diagram blocks were removed", toolName, fixed)
	}
	if fixed := normalizeExactReportLocalRuntimeTemporalEdgeAnchors(doc, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeExactReportLocalRuntimeTemporalEdgeAnchors", fixed)
		logging.Warning("[%s] restored %d omitted report-local runtime temporal edge anchor(s)", toolName, fixed)
	}
	if fixed := normalizeDiagramEdgeAnchorMetadata(doc); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeDiagramEdgeAnchorMetadata", fixed)
		logging.Warning("[%s] normalized %d diagram edge anchor metadata value(s)", toolName, fixed)
	}
	if ctx != nil && ctx.Mutable != nil {
		recipes := ctx.Mutable.FinalizerTypedRelationRecipeAnchors()
		recipes = append(recipes, ctx.Mutable.FinalizerTypedRelationSemanticHandoffAnchors()...)
		if fixed := normalizeFusedDiagramCompanionEdgeAnchorIdentitiesFromClaimUses(doc, pctx, recipes); fixed > 0 {
			pctx.recordPreEmitRepair("normalizeFusedDiagramCompanionEdgeAnchorIdentitiesFromClaimUses", fixed)
			logging.Warning("[%s] restored %d fused companion endpoint identity field(s) from exact model-selected relation evidence", toolName, fixed)
		}
	}
	normalizeDiagramEdgeAnchorIdentitiesFromFinalizerTypedRecipes(toolName, doc, ctx, pctx)
	if answerDocumentHasVisibleDiagram(doc) {
		if fixed, err := normalizeNativeDiagramParticipants(doc, runtimeDiagramRelationsForContext(ctx), nativeDiagramParticipantRequest(ctx)); err == nil && fixed > 0 {
			pctx.recordPreEmitRepair("normalizeNativeDiagramParticipants", fixed)
		}
		if fixed := normalizeRuntimeDiagramDefaultEndpointLabels(doc, runtimeDiagramRelationsForContext(ctx)); fixed > 0 {
			pctx.recordPreEmitRepair("normalizeRuntimeDiagramDefaultEndpointLabels", fixed)
			logging.Warning("[%s] reused %d producer endpoint names for default runtime diagram labels", toolName, fixed)
		}
	}
	// Bind the model's explicit evidence selection before weaker label/role
	// repairs can create an unnecessary point citation at the same start line.
	// The final binding pass still runs after all repairs; both use exact extent
	// identity and leave existing model pool entries and visible text unchanged.
	if fixed := normalizeItemCitationRefsByEvidenceIDWithContext(doc, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsByEvidenceID.initial", fixed)
	}
	// Capture an exact model-selected Principal Enumeration Row before any
	// weaker candidate or aggregate citation repair can move its citation. The
	// row-id binder applies equally to source inventories and conceptual member
	// sets; it changes only the hidden identity carrier, never visible content.
	if fixed := normalizePrincipalEnumerationRowIDsByExactIdentityAndCitationWithContext(doc, ctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizePrincipalEnumerationRowIDsByExactIdentityAndCitationWithContext", fixed)
		logging.Warning("[%s] preserved %d principal enumeration row id value(s) from exact typed identity and citation location", toolName, fixed)
	}
	if fixed := normalizeItemCitationRefsByUniqueBacktickCitationQuoteWithContext(doc, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsByUniqueBacktickCitationQuote", fixed)
		logging.Warning("[%s] repaired %d item citation_ref value(s) by explicit code-surface citation quotes", toolName, fixed)
	}
	if fixed := normalizeItemCitationRefsByTypedCandidateRoleWithContext(doc, view, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsByTypedCandidateRoleWithContext", fixed)
		logging.Warning("[%s] repaired %d item citation_ref value(s) by typed candidate-role source rows", toolName, fixed)
	}
	if fixed := normalizeItemCitationRefsByUniqueLabelCitationWithContext(doc, view, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsByUniqueLabelCitationWithContext", fixed)
		logging.Warning("[%s] repaired %d item citation_ref value(s) by typed label/citation corroboration", toolName, fixed)
	}
	if fixed := normalizeItemCitationRefsByUniquePreEmitCandidateWithContext(doc, view, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsByUniquePreEmitCandidateWithContext", fixed)
		logging.Warning("[%s] repaired %d item citation_ref value(s) by typed pre-emit citation candidates", toolName, fixed)
	}
	if fixed := normalizeContentBearingAggregateItemCitationRefsByUniqueExplicitSupportWithContext(doc, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeContentBearingAggregateItemCitationRefsByUniqueExplicitSupportWithContext", fixed)
		logging.Warning("[%s] bound %d item citation_ref value(s) to unique explicit aggregate member support", toolName, fixed)
	}
	if fixed := normalizePrincipalAggregateItemCitationRefsWithContext(doc, ctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizePrincipalAggregateItemCitationRefsWithContext", fixed)
		logging.Warning("[%s] bound %d item citation_ref value(s) to exact principal aggregate support rows", toolName, fixed)
	}
	// Principal-row identity is more specific than the generic candidate-role /
	// label candidate lanes above. Apply it after those repairs so a same-name
	// declaration or conceptual member cannot overwrite an exact prompt-visible
	// row binding.
	if fixed := normalizeItemCitationRefsByUniqueSourceInventoryDisplayRowWithContext(doc, ctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsByUniqueSourceInventoryDisplayRowWithContext", fixed)
		logging.Warning("[%s] repaired %d item citation_ref value(s) by unique typed principal enumeration row", toolName, fixed)
	}
	if fixed := normalizePrincipalEnumerationRowIDsByExactIdentityAndCitationWithContext(doc, ctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizePrincipalEnumerationRowIDsByExactIdentityAndCitationWithContext", fixed)
		logging.Warning("[%s] bound %d principal enumeration row id value(s) by exact typed identity and citation location", toolName, fixed)
	}
	// An explicit (or just normalized) row id is the strongest citation
	// selector. Keep it last in the row-identity chain so no weaker repair can
	// move the citation away from the selected typed row.
	if fixed := normalizeItemCitationRefsBySourceInventoryRowIDWithContext(doc, ctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsBySourceInventoryRowIDWithContext", fixed)
		logging.Warning("[%s] bound %d item citation_ref value(s) by exact source_inventory_row_id", toolName, fixed)
	}
	// A row-local typed relation edge is more specific than aggregate member
	// support: the latter may legitimately point at an endpoint definition while
	// the visible row asserts a call/handoff at a different line. Re-apply the
	// unique typed-edge binding after aggregate/source-inventory lanes so those
	// weaker selectors cannot move a relation row back to a definition or a
	// sibling callsite. Exact source_inventory_row_id rows do not match this
	// relation-only normalizer and therefore retain their stronger ownership.
	if fixed := normalizeItemCitationRefsByUniquePreEmitCandidateWithContext(doc, view, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsByUniquePreEmitCandidateWithContext.final", fixed)
		logging.Warning("[%s] restored %d relation-row citation_ref value(s) from exact typed edge anchors", toolName, fixed)
	}
	if fixed := normalizeScalarCodeIdentityCitationRefsWithContext(doc, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeScalarCodeIdentityCitationRefsWithContext", fixed)
		logging.Warning("[%s] normalized %d scalar code-identity citation_ref value(s) by typed evidence endpoints", toolName, fixed)
	}
	if fixed := normalizeScalarLiteralCitationRefsWithContext(doc, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeScalarLiteralCitationRefsWithContext", fixed)
		logging.Warning("[%s] normalized %d scalar literal citation_ref value(s) by typed value-bearing source authority", toolName, fixed)
	}
	// An exact structured source-location cell is the model's strongest
	// presentation selector. Apply it after generic label/claim repairs and
	// before invalid-ref disposal so weaker definition/guard candidates cannot
	// replace a row-local `file:line[, line...]` citation set.
	if fixed := normalizeItemCitationRefsByExactStructuredSourceLocationCells(doc); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsByExactStructuredSourceLocationCells", fixed)
		logging.Warning("[%s] aligned %d structured item citation set(s) to exact source-location cells", toolName, fixed)
	}
	if fixed := detachInvalidItemCitationRefsWithoutSafeCandidateWithContext(doc, view, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("detachInvalidItemCitationRefsWithoutSafeCandidateWithContext", fixed)
		logging.Warning("[%s] detached %d invalid item citation_ref value(s) with no safe replacement candidate", toolName, fixed)
		// G6 (2026-06-12 sweep): a detached reference is a visible
		// degradation, not a silent repair — disclose it as a caveat.
		// QCE GAP-A (2026-07-05): the caveat is NOT appended here. Later
		// passes in this chain (prunePrincipalEnumerationExtraneousItems)
		// may still remove the detached item
		// entirely, so wording chosen at detach time ("条目内容保留") can be
		// false by persist time. The typed detach records are ferried at the
		// end of this function and materialized once by
		// materializeDetachedCitationRefCaveats inside
		// persistMergedAnswerDocument, after the last content-mutating pass —
		// same typed signal for disposal and wording.
	}
	if fixed := normalizeOutOfRangeItemCitationRefsByEvidenceSurfaceWithContext(doc, view, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeOutOfRangeItemCitationRefsByEvidenceSurfaceWithContext", fixed)
		logging.Warning("[%s] repaired %d out-of-range item citation_ref value(s) by evidence-surface corroboration", toolName, fixed)
	}
	// evidence_ids is the strongest non-inventory item citation selector. Apply
	// it after every prose/role/location candidate repair and heuristic detach
	// so no weaker lane can move or remove the model-selected evidence row. The
	// binder changes only citation indexes. Before binding, repair the one safe
	// contradiction shape: a single valid ID names a different typed endpoint
	// while exactly one accepted citable row names the structured code label.
	// Ambiguous/composite carriers remain model-owned and visible to the precise
	// advisory/check below.
	if fixed := normalizeSingleItemEvidenceIDByUniqueTypedLabelCandidate(doc, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeSingleItemEvidenceIDByUniqueTypedLabelCandidate", fixed)
		logging.Warning("[%s] rebound %d single item evidence ID(s) to unique typed label candidates", toolName, fixed)
	}
	if fixed := normalizeItemCitationRefsByEvidenceIDWithContext(doc, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeItemCitationRefsByEvidenceIDWithContext", fixed)
		logging.Warning("[%s] bound %d item citation set(s) by exact accepted evidence ID", toolName, fixed)
	}
	if !sourceInventoryPrincipalAnswerIsModelOwned(ctx) {
		if fixed := appendPrincipalEnumerationTypedSupplements(doc, ctx); fixed > 0 {
			pctx.recordPreEmitRepair("appendPrincipalEnumerationTypedSupplements", fixed)
			logging.Warning("[%s] appended %d separately marked typed enumeration supplement block(s)", toolName, fixed)
		}
	}
	if fixed := normalizeCurrentSourceCitationSupplement(doc, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeCurrentSourceCitationSupplement", fixed)
		logging.Warning("[%s] materialized %d current-source citation support row(s) from accepted evidence", toolName, fixed)
	}
	if fixed := normalizeAggregateNegativeProofSupplement(doc, ctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeAggregateNegativeProofSupplement", fixed)
		logging.Warning("[%s] materialized %d typed negative-proof supplement row(s) from accepted aggregate evidence", toolName, fixed)
	}
	if fixed := compileCitationBackedTableRows(doc); fixed > 0 {
		logging.Warning("[%s] compiled %d citation-backed table row(s) from incomplete structured table carriers", toolName, fixed)
	}
	if ctx != nil {
		if !sourceInventoryPrincipalAnswerIsModelOwned(ctx) {
			if fixed := normalizeAggregateMemberSetCarriers(doc, ctx); fixed > 0 {
				pctx.recordPreEmitRepair("normalizeAggregateMemberSetCarriers", fixed)
				logging.Warning("[%s] materialized %d principal aggregate member row(s) from accepted exhaustive enumeration handoff", toolName, fixed)
			}
		}
	}
	if fixed := normalizeViewCompatibleAnswerDocument(doc, view); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeViewCompatibleAnswerDocument", fixed)
		logging.Warning("[%s] repaired %d view-compatible typed lane field(s)", toolName, fixed)
	}
	if fixed := normalizeClaimUseEvidenceIDsByProjection(doc, ctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeClaimUseEvidenceIDsByProjection", fixed)
		logging.Warning("[%s] detached %d incompatible claim_use evidence_id value(s) from citation-backed blocks", toolName, fixed)
	}
	if fixed := normalizeRuntimeArtifactObservationCurrentSourceCitationRefsWithContext(doc, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeRuntimeArtifactObservationCurrentSourceCitationRefsWithContext", fixed)
		logging.Warning("[%s] detached %d current-source citation_ref value(s) from typed runtime-artifact observation items", toolName, fixed)
	}
	// §29.174 F6: the two typed pool-cleanup passes below are the drop
	// points behind the "N citations submitted → M registered" delta.
	// Record HOW MANY top-level pool entries each pass removed (the
	// pass return value mixes removals with citation_ref remaps, so a
	// before/after length delta is the honest drop count) — the
	// accepted-summary disclosure and the per-entry DEBUG logs inside
	// dropAnswerDocumentCitationsByIndex share these drop events.
	citationsBeforeArtifactCleanup := len(doc.Citations)
	if fixed := normalizeRuntimeArtifactCitationRefsWithContext(doc, ctx, pctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeRuntimeArtifactCitationRefs", fixed)
		logging.Warning("[%s] normalized %d runtime-artifact citation carrier(s) to observation provenance", toolName, fixed)
	}
	if pctx != nil {
		pctx.citationsDroppedRuntimeArtifact += citationsBeforeArtifactCleanup - len(doc.Citations)
	}
	citationsBeforePseudoCleanup := len(doc.Citations)
	if fixed := normalizeExternalObservationPseudoCitations(doc, ctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeExternalObservationPseudoCitations", fixed)
		logging.Warning("[%s] normalized %d non-line external observation citation carrier(s) to observation provenance", toolName, fixed)
	}
	if pctx != nil {
		pctx.citationsDroppedPseudoObservation += citationsBeforePseudoCleanup - len(doc.Citations)
	}
	// QCE GAP-B (2026-07-05): passes above can append fresh citation-pool
	// entries (appendOrReusePreEmitCitation → bare file:line, no quote),
	// and the first quote pass ran BEFORE this chain — see the ordering
	// note at the normalizeCurrentSourceCitationQuotes call site in
	// executeAnswerDocumentV2. The gate is precise but not one-shot: a
	// bare citation this pass CANNOT fill (missing file, oversized,
	// out-of-repo) keeps the gate open on every later chain run, at the
	// bounded cost of one stat/read attempt per cited file per run.
	// Runtime-artifact citations are excluded inside the gate.
	if fixed := normalizeInvalidCurrentSourceCitationRows(doc, ctx); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeInvalidCurrentSourceCitationRows", fixed)
		logging.Warning("[%s] removed or detached %d invalid current-source citation row carrier(s)", toolName, fixed)
	}
	if answerDocumentHasQuotelessCurrentSourceCitation(doc, ctx) {
		if fixed := normalizeCurrentSourceCitationQuotes(doc, ctx); fixed > 0 {
			recordCitationQuoteRewriteDegradation(ctx, fixed)
			pctx.recordPreEmitRepair("backfillQuotelessCitationQuotes", fixed)
			logging.Warning("[%s] backfilled %d quoteless citation quote(s) from current source file:line", toolName, fixed)
		}
	}
	if fixed := normalizeAnswerDocumentItemCitationSets(doc); fixed > 0 {
		pctx.recordPreEmitRepair("normalizeAnswerDocumentItemCitationSets", fixed)
	}
	// QCE GAP-A (2026-07-05): the detach disclosure is NOT materialized
	// here. The persist chain can append separately marked typed supplements
	// after this chain returns. Ferry the typed records (replace semantics,
	// set even when
	// empty so a rejected attempt can never leak stale records into a
	// later persist) to the persist chokepoint, which materializes the
	// caveat from each item's final presence in the merged document.
	if ctx != nil && ctx.Mutable != nil {
		ctx.Mutable.SetPendingDetachedCitationDisclosures(pctx.detachedCitationDisclosures())
	}
	pctx.logPreEmitRepairSummary(toolName)
}

// normalizeDiagramEdgeAnchorIdentitiesFromFinalizerTypedRecipes is the single
// wiring point for the existing typed-recipe identity repair. The patch path
// also invokes it before a retry-local relation lease is checked: a model may
// select an allowed visible edge without repeating its invisible canonical
// identity fields, and the lease must compare the exact repaired tuple rather
// than reject it before this deterministic metadata step runs.
//
// The underlying normalizer requires an already model-authored visible edge
// and anchor, exact direction/relation, and a unique typed recipe/component
// mapping. It never creates, selects, removes, reverses, or relabels an edge.
func normalizeDiagramEdgeAnchorIdentitiesFromFinalizerTypedRecipes(
	toolName string,
	doc *types.AnswerDocumentV2,
	ctx *types.BusContext,
	pctx *preEmitCheckContext,
) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	recipes := ctx.Mutable.FinalizerTypedRelationRecipeAnchors()
	recipes = append(recipes, ctx.Mutable.FinalizerTypedRelationSemanticHandoffAnchors()...)
	fixed := normalizeDiagramEdgeAnchorIdentitiesFromTypedRecipes(doc, recipes)
	if fixed <= 0 {
		return 0
	}
	if pctx != nil {
		pctx.recordPreEmitRepair("normalizeDiagramEdgeAnchorIdentitiesFromTypedRecipes", fixed)
	}
	logging.Warning("[%s] restored %d exact relation edge identity pair(s) from the finalizer typed-recipe receipt", toolName, fixed)
	return fixed
}

// diagramAnchorIdentitySnapshot is private to one normalization call. It
// records the exact model-selected anchors before system-only identity repair;
// it is never decoded from model JSON or retained across retry generations.
type diagramAnchorIdentitySnapshot map[string][]types.DiagramEdgeAnchor

type diagramAnchorIdentityRepairReceipt struct {
	before, after diagramAnchorIdentitySnapshot
}

func recordDiagramAnchorIdentityRepair(before diagramAnchorIdentitySnapshot, doc *types.AnswerDocumentV2) diagramAnchorIdentityRepairReceipt {
	return diagramAnchorIdentityRepairReceipt{before: before, after: snapshotDiagramAnchorIdentities(doc)}
}

func snapshotDiagramAnchorIdentities(doc *types.AnswerDocumentV2) diagramAnchorIdentitySnapshot {
	out := make(diagramAnchorIdentitySnapshot)
	if doc == nil {
		return out
	}
	ambiguous := make(map[string]bool)
	for _, block := range doc.Blocks {
		id := strings.TrimSpace(block.ID)
		if id == "" || ambiguous[id] {
			continue
		}
		if _, exists := out[id]; exists {
			delete(out, id)
			ambiguous[id] = true
			continue
		}
		out[id] = append([]types.DiagramEdgeAnchor(nil), block.EdgeAnchors...)
	}
	return out
}

// stabilizeUnlistedRelationLeaseAnchorIdentities reconciles only identity
// changes observed across this single system normalizer invocation. It does
// not re-resolve recipes or aliases. The before/after occurrence is a private
// receipt: every other anchor field must remain exactly equal, and the full
// pre-normalization anchor multiset must equal the unlisted lease group.
// Thus model changes, extra/missing occurrences and label/claim reassignment
// cannot borrow a normalization receipt. Equivalent model reorderings remain
// subject to the original lease rules, with no new ordering gate.
// Restored identities are only the lease-comparison form; ordinary pre-emit
// normalization and evidence validation still run after this comparison.
func stabilizeUnlistedRelationLeaseAnchorIdentities(
	doc *types.AnswerDocumentV2,
	lease *types.AnswerDiagramRelationRepairLease,
	receipt diagramAnchorIdentityRepairReceipt,
) int {
	if doc == nil || lease == nil || len(receipt.before) == 0 {
		return 0
	}
	type visibleKey struct {
		from, to string
		kind     types.DiagramRelationKind
	}
	keyOf := func(anchor types.DiagramEdgeAnchor) visibleKey {
		return visibleKey{strings.TrimSpace(anchor.FromNode), strings.TrimSpace(anchor.ToNode), anchor.RelationKind}
	}
	withoutIdentity := func(anchor types.DiagramEdgeAnchor) types.DiagramEdgeAnchor {
		anchor.FromIdentity, anchor.ToIdentity = "", ""
		return anchor
	}
	sameUnorderedPair := func(aFrom, aTo, bFrom, bTo string) bool {
		aFrom, aTo = strings.TrimSpace(aFrom), strings.TrimSpace(aTo)
		bFrom, bTo = strings.TrimSpace(bFrom), strings.TrimSpace(bTo)
		return (aFrom == bFrom && aTo == bTo) || (aFrom == bTo && aTo == bFrom)
	}
	failureMatches := func(blockID string, anchor types.DiagramEdgeAnchor) bool {
		for _, failure := range lease.Failures {
			if strings.TrimSpace(failure.BlockID) != blockID {
				continue
			}
			if sameUnorderedPair(failure.FromNode, failure.ToNode, anchor.FromNode, anchor.ToNode) ||
				(anchor.HasEndpointIdentityPair() && sameUnorderedPair(failure.FromIdentity, failure.ToIdentity, anchor.FromIdentity, anchor.ToIdentity)) {
				return true
			}
		}
		return false
	}
	resultBlocks := make(map[string]*types.AnswerBlock)
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		id := strings.TrimSpace(block.ID)
		if _, exists := resultBlocks[id]; exists {
			resultBlocks[id] = nil // ambiguous block IDs cannot use a receipt
		} else {
			resultBlocks[id] = block
		}
	}
	fixed := 0
	for _, leaseBlock := range lease.Blocks {
		blockID := strings.TrimSpace(leaseBlock.BlockID)
		block := resultBlocks[blockID]
		prior, found := receipt.before[blockID]
		after, afterFound := receipt.after[blockID]
		if block == nil || !found || !afterFound || len(prior) != len(block.EdgeAnchors) || len(after) != len(prior) {
			continue
		}
		groups := make(map[visibleKey][]types.DiagramEdgeAnchor)
		for _, anchor := range leaseBlock.BaseAnchors {
			key := keyOf(anchor)
			if key.from == "" || key.to == "" || !key.kind.IsValid() || failureMatches(blockID, anchor) {
				continue
			}
			groups[key] = append(groups[key], anchor)
		}
		for key, baseline := range groups {
			counts := make(map[types.DiagramEdgeAnchor]int, len(baseline))
			for _, anchor := range baseline {
				counts[anchor]++
			}
			var indexes []int
			compatible := true
			for i, anchor := range prior {
				if keyOf(anchor) != key {
					continue
				}
				indexes = append(indexes, i)
				counts[anchor]--
				current := block.EdgeAnchors[i]
				if counts[anchor] < 0 || current != after[i] || withoutIdentity(current) != withoutIdentity(anchor) ||
					(current != anchor && !current.HasEndpointIdentityPair()) {
					compatible = false
				}
			}
			if !compatible || len(indexes) != len(baseline) {
				continue
			}
			for _, index := range indexes {
				anchor := &block.EdgeAnchors[index]
				if *anchor != prior[index] {
					anchor.FromIdentity, anchor.ToIdentity = prior[index].FromIdentity, prior[index].ToIdentity
					fixed++
				}
			}
		}
	}
	return fixed
}

func normalizeOutOfRangeCitationRefsBeforePoolGrowth(doc *types.AnswerDocumentV2) int {
	if doc == nil {
		return 0
	}
	poolSize := len(doc.Citations)
	fixed := 0
	for bi := range doc.Blocks {
		for ii := range doc.Blocks[bi].Items {
			item := &doc.Blocks[bi].Items[ii]
			refs := types.AnswerBlockItemCitationRefs(*item)
			kept := make([]int, 0, len(refs))
			for _, ref := range refs {
				if ref < poolSize {
					kept = append(kept, ref)
					continue
				}
				fixed++
			}
			types.SetAnswerBlockItemCitationRefs(item, kept)
		}
	}
	return fixed
}

// materializeDetachedCitationRefCaveats appends the user-visible disclosure
// for citation_refs detached during the pre-emit normalize chain. It runs at
// the persist chokepoint — after the LAST content-mutating pass — so wording
// is driven by the same typed signal as the disposal itself: a detach record
// whose item is still visible in the merged document is disclosed as
// "content kept, anchor removed"; a record whose item was removed by a later
// structural pass is disclosed as "item removed". Never claims retention for
// content that is gone (QCE GAP-A red line).
func materializeDetachedCitationRefCaveats(doc *types.AnswerDocumentV2, ctx *types.BusContext, records []types.DetachedCitationDisclosure) {
	if doc == nil || len(records) == 0 {
		return
	}
	// Kind partitions select the wording lane only; disposal and presence
	// share the same typed records for every lane (QCE GAP-A red line).
	// Legacy (unverifiable-source) wording is byte-stable; the
	// runtime_artifact lane (CPD #58) states the true reason — the
	// reference was runtime provenance, never a repo source anchor.
	kept, removed := 0, 0
	artifactKept, artifactRemoved := 0, 0
	originMismatchKept, originMismatchRemoved := 0, 0
	for _, rec := range records {
		visible := detachedCitationItemStillVisible(doc, rec)
		switch rec.Kind {
		case types.DetachedCitationKindRuntimeArtifact:
			if visible {
				artifactKept++
			} else {
				artifactRemoved++
			}
		case types.DetachedCitationKindEvidenceOriginMismatch:
			if visible {
				originMismatchKept++
			} else {
				originMismatchRemoved++
			}
		default:
			if visible {
				kept++
			} else {
				removed++
			}
		}
	}
	zh := principalEnumerationPrefersZH(ctx)
	if kept > 0 {
		if zh {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d 处条目的来源引用无法对应到任何已验证来源，已移除该引用（条目内容保留，但不再带源码锚点）。", kept))
		} else {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d item source reference(s) could not be matched to a verified source and were removed (item text kept, but without a source anchor).", kept))
		}
	}
	if removed > 0 {
		if zh {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d 处条目的来源引用无法对应到任何已验证来源，且条目未通过结构化答案校验，条目已连同内容一并移除。", removed))
		} else {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d item(s) whose source reference could not be matched to a verified source also failed structured answer validation and were removed together with their content.", removed))
		}
	}
	if artifactKept > 0 {
		if zh {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d 处条目的引用指向附件运行时材料（运行时观测出处，非当前仓库源码引用），已移除该引用（条目内容保留）。", artifactKept))
		} else {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d item reference(s) pointed at the attached runtime artifact (runtime observation provenance, not a current-repository source citation) and were removed (item text kept).", artifactKept))
		}
	}
	if artifactRemoved > 0 {
		if zh {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d 处条目的引用指向附件运行时材料（非当前仓库源码引用），且条目未通过结构化答案校验，条目已连同内容一并移除。", artifactRemoved))
		} else {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d item(s) whose reference pointed at the attached runtime artifact (not a current-repository source citation) also failed structured answer validation and were removed together with their content.", artifactRemoved))
		}
	}
	if originMismatchKept > 0 {
		if zh {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d 处运行时观测条目错误借用了当前仓库源码引用；源码行可解释机制但不能证明该次运行时测量，已移除条目上的源码引用（条目内容保留）。", originMismatchKept))
		} else {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d runtime-observation item(s) incorrectly borrowed a current-source citation; the source line may explain the mechanism but cannot prove this runtime measurement, so the item citation was removed (item text kept).", originMismatchKept))
		}
	}
	if originMismatchRemoved > 0 {
		if zh {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d 处运行时观测条目错误借用了当前仓库源码引用，且条目未通过结构化答案校验，条目已连同内容一并移除。", originMismatchRemoved))
		} else {
			doc.Caveats = append(doc.Caveats, fmt.Sprintf("%d runtime-observation item(s) incorrectly borrowed a current-source citation and also failed structured answer validation, so the items were removed together with their content.", originMismatchRemoved))
		}
	}
}

// detachedCitationItemStillVisible reports whether the recorded detached
// item still renders in the final document. Both identity legs are
// block-scoped: model-authored item IDs are only unique per block (the
// materializer fills MISSING ids, it does not dedupe across blocks), so an
// unrelated same-ID item in another block must not fabricate a "content
// kept" claim for a removed item (QCE review 2026-07-05 finding 5). The
// label leg is the fallback for ID-less direct-call paths.
func detachedCitationItemStillVisible(doc *types.AnswerDocumentV2, rec types.DetachedCitationDisclosure) bool {
	if doc == nil {
		return false
	}
	for _, blk := range doc.Blocks {
		if blk.ID != rec.BlockID {
			continue
		}
		for _, item := range blk.Items {
			if rec.ItemID != "" {
				if item.ID == rec.ItemID {
					return true
				}
				continue
			}
			if rec.Label != "" && strings.TrimSpace(item.Label) == rec.Label {
				return true
			}
		}
	}
	return false
}

func normalizeInvisibleOutOfRangeCitationRefs(doc *types.AnswerDocumentV2) int {
	if doc == nil {
		return 0
	}
	fixed := 0
	for bi := range doc.Blocks {
		for ii := range doc.Blocks[bi].Items {
			item := &doc.Blocks[bi].Items[ii]
			if strings.TrimSpace(types.AnswerBlockItemVisibleSurface(*item)) != "" {
				continue
			}
			refs := types.AnswerBlockItemCitationRefs(*item)
			kept := make([]int, 0, len(refs))
			for _, ref := range refs {
				if ref >= 0 && ref >= len(doc.Citations) {
					fixed++
					continue
				}
				kept = append(kept, ref)
			}
			types.SetAnswerBlockItemCitationRefs(item, kept)
		}
	}
	return fixed
}

func normalizeClaimUseEvidenceIDsByProjection(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	pool := ctx.Mutable.EmittedEvidence()
	if len(pool) == 0 {
		return 0
	}
	byID := make(map[string]types.EvidenceItem, len(pool))
	for _, ev := range pool {
		id := strings.TrimSpace(ev.ID)
		if id != "" {
			byID[id] = ev
		}
	}
	if len(byID) == 0 {
		return 0
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if !answerBlockHasValidCitationCarrier(*block, doc) {
			continue
		}
		for ci := range block.ClaimUses {
			claim := &block.ClaimUses[ci]
			evidenceID := strings.TrimSpace(claim.EvidenceID)
			if evidenceID == "" || claim.ClaimForm == "" {
				continue
			}
			ev, ok := byID[evidenceID]
			if !ok {
				continue
			}
			projected := types.ClaimFormOf(ev)
			if projected == types.ClaimUnknown || projected == claim.ClaimForm {
				continue
			}
			claim.EvidenceID = ""
			fixed++
		}
	}
	return fixed
}

func answerBlockHasValidCitationCarrier(block types.AnswerBlock, doc *types.AnswerDocumentV2) bool {
	if doc == nil || len(doc.Citations) == 0 {
		return false
	}
	for _, item := range block.Items {
		for _, ref := range types.AnswerBlockItemCitationRefs(item) {
			if ref >= 0 && ref < len(doc.Citations) {
				return true
			}
		}
	}
	return false
}

func carryForwardCitationsFromRejectedDraft(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	maxRef := -1
	for _, block := range doc.Blocks {
		for _, item := range block.Items {
			for _, ref := range types.AnswerBlockItemCitationRefs(item) {
				if ref > maxRef {
					maxRef = ref
				}
			}
		}
	}
	if maxRef < 0 || len(doc.Citations) > maxRef {
		return 0
	}
	prev := ctx.Mutable.LastRejectedAnswerDocumentV2()
	if prev == nil || len(prev.Citations) <= maxRef {
		prev = ctx.Mutable.AnswerDocumentV2()
	}
	if prev == nil || len(prev.Citations) <= maxRef {
		return 0
	}
	if len(doc.Citations) > 0 {
		if len(doc.Citations) > len(prev.Citations) {
			return 0
		}
		for i := range doc.Citations {
			if !equivalentAnswerCitation(doc.Citations[i], prev.Citations[i]) {
				return 0
			}
		}
	}
	needed := maxRef + 1
	doc.Citations = append(doc.Citations[:len(doc.Citations):len(doc.Citations)], prev.Citations[len(doc.Citations):needed]...)
	return needed
}

func promoteRecoveredDiagramBlocks(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, report answerDocumentRecoveryReport) int {
	if doc == nil || view == nil || !viewRequiresDiagramBlock(view) || answerDocumentHasBlockKind(doc, types.BlockDiagram) {
		return 0
	}
	// Cap headroom guard: this system-fabricated block runs before
	// the maxBlocksPerDoc hard gate — appending to an at-cap doc
	// would reject the emit with a count the model never produced.
	if len(doc.Blocks) >= maxBlocksPerDoc {
		logging.Warning("[answer_document] recovered diagram promotion skipped: document already at the %d-block cap", maxBlocksPerDoc)
		return 0
	}
	fixed := 0
	for _, att := range report.Attachments {
		if att.Kind != types.AnswerDisplayAttachmentDiagram {
			continue
		}
		body := strings.TrimSpace(att.Body)
		if body == "" {
			continue
		}
		lang := strings.TrimSpace(att.Language)
		if lang == "" {
			lang = "mermaid"
		}
		block := types.AnswerBlock{
			ID:      uniqueAnswerBlockID(doc, "recovered_diagram"),
			Kind:    types.BlockDiagram,
			Title:   strings.TrimSpace(att.Title),
			Diagram: &types.AnswerDiagramBlock{Kind: inferRecoveredDiagramKind(body), Language: lang, Body: body},
		}
		doc.Blocks = append(doc.Blocks, block)
		fixed++
		break
	}
	return fixed
}

func filterAttachmentsAlreadyRepresentedInDocument(in []types.AnswerDisplayAttachment, doc *types.AnswerDocumentV2) []types.AnswerDisplayAttachment {
	if len(in) == 0 || doc == nil {
		return in
	}
	diagramBodies := make(map[string]bool)
	for _, block := range doc.Blocks {
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		body := strings.TrimSpace(block.Diagram.Body)
		if body != "" {
			diagramBodies[body] = true
		}
	}
	if len(diagramBodies) == 0 {
		return in
	}
	out := make([]types.AnswerDisplayAttachment, 0, len(in))
	for _, att := range in {
		if att.Kind == types.AnswerDisplayAttachmentDiagram && diagramBodies[strings.TrimSpace(att.Body)] {
			continue
		}
		out = append(out, att)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func viewRequiresDiagramBlock(view *types.AnswerSemanticView) bool {
	if view == nil {
		return false
	}
	for _, req := range view.RequiredBlocks {
		if req.Required && req.Kind == types.BlockDiagram && req.MinCount > 0 {
			return true
		}
	}
	return false
}

func answerDocumentHasBlockKind(doc *types.AnswerDocumentV2, kind types.AnswerBlockKind) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		if block.Kind == kind {
			return true
		}
	}
	return false
}

func firstRequiredBlockRequirement(view *types.AnswerSemanticView, kind types.AnswerBlockKind) types.BlockRequirement {
	if view == nil {
		return types.BlockRequirement{}
	}
	for _, req := range view.RequiredBlocks {
		if req.Required && req.Kind == kind {
			return req
		}
	}
	return types.BlockRequirement{}
}

func inferRecoveredDiagramKind(body string) types.DiagramKind {
	lower := strings.ToLower(strings.TrimSpace(body))
	switch {
	case strings.Contains(lower, "sequencediagram"):
		return types.DiagramSequence
	case strings.Contains(lower, "flowchart") || strings.Contains(lower, "graph td") ||
		strings.Contains(lower, "graph lr") || strings.Contains(lower, "graph tb") ||
		strings.Contains(lower, "graph bt"):
		return types.DiagramFlow
	default:
		return types.DiagramArchitecture
	}
}

func uniqueAnswerBlockID(doc *types.AnswerDocumentV2, base string) string {
	if doc == nil {
		return base
	}
	used := make(map[string]bool, len(doc.Blocks))
	for _, block := range doc.Blocks {
		used[strings.TrimSpace(block.ID)] = true
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s_%d", base, i)
		if !used[candidate] {
			return candidate
		}
	}
}

func materializeFullEmitBlockIDs(entries []splitEmitBlockEntry) ([]splitEmitBlockEntry, []string) {
	if len(entries) == 0 {
		return entries, nil
	}
	out := append([]splitEmitBlockEntry(nil), entries...)
	used := make(map[string]bool, len(out))
	for _, entry := range out {
		if id := strings.TrimSpace(entry.raw.ID); id != "" {
			used[id] = true
		}
	}
	var fields []string
	for i := range out {
		if strings.TrimSpace(out[i].raw.ID) != "" {
			continue
		}
		kind := types.AnswerBlockKind(strings.TrimSpace(out[i].raw.Kind))
		if kind == "" || !types.IsValidAnswerBlockKind(kind) {
			continue
		}
		id := uniquePatchBlockID(used, fmt.Sprintf("auto_%s_%d", kind, out[i].modelIndex+1))
		used[id] = true
		out[i].raw.ID = id
		fields = append(fields, fmt.Sprintf("blocks[%d].id→%q", out[i].modelIndex, id))
	}
	return out, fields
}

func materializeRequiredCaveatWhenOnlyMissing(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, hints []emitFixHint, ctx *types.BusContext) int {
	if doc == nil || view == nil || len(hints) == 0 || len(view.UncertaintyRules) == 0 {
		return 0
	}
	hasCaveatHint := false
	for _, hint := range hints {
		if hint.Field == "blocks[].kind=caveat" {
			hasCaveatHint = true
			break
		}
	}
	if !hasCaveatHint {
		return 0
	}
	if answerDocumentHasBlockKind(doc, types.BlockCaveat) {
		return 0
	}
	// Cap headroom guard: declining to materialize at the cap keeps
	// the model-attributable "missing caveat" hard hint standing —
	// the model can resolve it by replacing a block. Appending here
	// instead would trip the maxBlocksPerDoc gate with a
	// system-fabricated count.
	if len(doc.Blocks) >= maxBlocksPerDoc {
		logging.Warning("[answer_document] scope caveat materialization skipped: document already at the %d-block cap", maxBlocksPerDoc)
		return 0
	}
	title, text := materializedScopeCaveatCopy(ctx)
	doc.Blocks = append(doc.Blocks, types.AnswerBlock{
		ID:                  uniqueAnswerBlockID(doc, "scope_caveat"),
		Kind:                types.BlockCaveat,
		Title:               title,
		Text:                text,
		SystemGeneratedKind: types.AnswerSystemGeneratedEvidenceScope,
		FacetIDs:            []string{string(types.FacetUncertaintyBoundary)},
	})
	return 1
}

func materializedScopeCaveatCopy(ctx *types.BusContext) (title string, text string) {
	if answerDocumentRequiresChinese(requestedAnswerDocumentLanguage(ctx)) {
		return "范围说明", "以下结论仅限于本轮已经读取并校验过的证据；未解析或未搜索到的区域不视为已经被证明。"
	}
	return "Scope note", "This answer is limited to the evidence that was read and validated in this run; unresolved or unsearched areas are not treated as proven."
}

// repairBlocksAsString detects the "blocks[] arrived as JSON
// string" failure mode and returns a re-encoded RawMessage with
// blocks[] inlined as a real array.
//
// Trigger condition: top-level object whose `blocks` field decodes
// as a JSON string AND that string itself decodes as a JSON array.
// Anything else returns (_, false) and the caller proceeds with the
// original raw JSON unchanged — a hard parse error then surfaces
// the original schema violation to the LLM via the existing
// rejection path.
//
// The repair is conservative: only `blocks` is patched; every other
// top-level key passes through verbatim. This means downstream
// V1-field detection (detectV1FieldsInV2Emit) still fires after the
// repair, so we cannot soften any of the V1↔V2 mutual-exclusion
// invariants.
// repairBlocksAsString is the layered recovery entry-point. The
// layers, in order:
//
//  1. Path A — pure-array stringify (`{"blocks":"[…]"}`); the LLM
//     stringified just the blocks array; everything else is at
//     top-level.
//  2. Path B — whole-document stringify (`{"blocks":"[…], \"citations\":[…]"}`);
//     the LLM put the entire answer body inside the blocks string.
//  3. Path C — structured control-char normalisation: Paths A/B fail
//     when raw \n / \r / \t / 0x00–0x1F appears inside a string
//     literal (strict json.Unmarshal rejects unescaped control
//     bytes in strings). The state-machine pass walks every byte,
//     re-escapes control bytes ONLY inside string scope, and retries
//     Paths A/B.
//  4. Path D (heuristic) — brace-balanced block extraction: when
//     everything above fails, walk the trimmed string and emit one
//     `{...}` element per top-level brace pair. Each candidate is
//     individually json.Unmarshal-validated before being kept; bad
//     blocks are silently dropped. Validators downstream still run
//     on the recovered set so a partial recovery does not silently
//     ship — block-coverage / claim-use / facet-coverage oracles
//     will reject if the recovered set is below the contract floor,
//     triggering the standard reject→LLM-retry path.
//
// Each layer falls through to the next on failure. Returns
// `(repaired, true)` on the first successful layer; `(nil, false)`
// when even Path D could not extract a single valid block.
func repairBlocksAsString(raw json.RawMessage) (json.RawMessage, bool) {
	patched, _, ok := repairBlocksAsStringDetailed(raw)
	return patched, ok
}

// RepairEmitAnswerDocumentMalformedParams salvages malformed outer
// emit_answer_document arguments before the tool runtime can decode
// them. It intentionally reuses the same block recovery pipeline as
// the in-tool repair path, so the agent layer does not grow a parallel
// answer-document taxonomy.
func RepairEmitAnswerDocumentMalformedParams(raw json.RawMessage) (json.RawMessage, bool) {
	if len(answerDocumentPayloadOwnershipPaths(raw, answerDocumentFullEmitQuarantineProfile)) > 0 {
		return nil, false
	}
	patched, ok := repairBlocksAsString(raw)
	if !ok {
		return nil, false
	}
	recovered := extractLooseAnswerDocumentSiblingFields(string(raw))
	if len(recovered) == 0 {
		return patched, true
	}
	var merged map[string]json.RawMessage
	if err := json.Unmarshal(patched, &merged); err != nil || len(merged) == 0 {
		return patched, true
	}
	changed := false
	for k, v := range recovered {
		if _, exists := merged[k]; exists {
			continue
		}
		merged[k] = v
		changed = true
	}
	if !changed {
		return patched, true
	}
	out, err := json.Marshal(merged)
	if err != nil || !json.Valid(out) {
		return patched, true
	}
	return out, true
}

func repairBlocksAsStringDetailed(raw json.RawMessage) (patched json.RawMessage, report answerDocumentRecoveryReport, ok bool) {
	defer func() {
		if paths := answerDocumentPayloadOwnershipPaths(raw, answerDocumentFullEmitQuarantineProfile); ok && len(paths) > 0 {
			report.Lossless = false
			report.DroppedVisiblePayload = true
			report.Diagnostics = append(report.Diagnostics, paths...)
			report.UnownedVisibleFields = append(report.UnownedVisibleFields, paths...)
		}
	}()
	if len(raw) == 0 {
		return nil, answerDocumentRecoveryReport{}, false
	}
	// Pass 1: try as-is (handles the well-formed string-wrapped
	// case where Paths A or B succeed without normalisation).
	if patched, ok := tryRepairBlocksAsString(raw); ok {
		return patched, losslessRecoveryReport("string_wrapped_blocks", patched), true
	}
	// Pass 2 (Path C): normalise control characters inside string
	// scope, then retry the structural Paths A/B. Fixes the streaming
	// bug where the LLM emits unescaped \n / \r / \t inside diagram
	// bodies / multi-line text fields.
	if normalised, changed := normalizeControlCharsInJSONStrings(string(raw)); changed {
		if patched, ok := tryRepairBlocksAsString(json.RawMessage(normalised)); ok {
			return patched, losslessRecoveryReport("control_char_normalized_blocks", patched), true
		}
	}
	// Pass 3 (Path D, heuristic): brace-balanced extraction. When
	// structural normalisation cannot rescue the payload (truncated
	// closing brackets, mid-string unescaped quotes, mixed corruption),
	// walk byte-by-byte and emit one valid `{...}` block per top-level
	// brace pair. Bad blocks drop silently; validator oracles
	// downstream catch insufficient recovery and trigger LLM retry
	// through the existing reject→retry path.
	if patched, report, ok := extractBlocksByBraceBalanceDetailed(raw); ok {
		return patched, report, true
	}
	return nil, answerDocumentRecoveryReport{}, false
}

// tryRepairBlocksAsString runs Path A + Path B against the supplied
// payload (no normalisation). Returns (patched, true) on success;
// (nil, false) on any structural mismatch — including the outer
// json.Unmarshal failing, which is the dominant failure mode when
// the outer raw itself contains unescaped control characters.
func tryRepairBlocksAsString(raw json.RawMessage) (json.RawMessage, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, false
	}
	rawBlocks, ok := probe["blocks"]
	if !ok {
		return nil, false
	}
	if len(rawBlocks) == 0 || rawBlocks[0] != '"' {
		return nil, false
	}
	var encoded string
	if err := json.Unmarshal(rawBlocks, &encoded); err != nil {
		return nil, false
	}
	trimmed := strings.TrimSpace(encoded)
	if !strings.HasPrefix(trimmed, "[") {
		return nil, false
	}
	if patched, ok := tryRepairBlocksStringBody(probe, trimmed); ok {
		return patched, true
	}
	if repaired, changed := stripDanglingQuotesAfterCompositeValues(trimmed); changed {
		if patched, ok := tryRepairBlocksStringBody(probe, repaired); ok {
			return patched, true
		}
	}
	if normalised, changed := normalizeControlCharsInJSONStrings(trimmed); changed {
		if patched, ok := tryRepairBlocksStringBody(probe, normalised); ok {
			return patched, true
		}
		if repaired, changed := stripDanglingQuotesAfterCompositeValues(normalised); changed {
			if patched, ok := tryRepairBlocksStringBody(probe, repaired); ok {
				return patched, true
			}
		}
	}
	return nil, false
}

func tryRepairBlocksStringBody(probe map[string]json.RawMessage, trimmed string) (json.RawMessage, bool) {
	if !strings.HasPrefix(strings.TrimSpace(trimmed), "[") {
		return nil, false
	}
	// Path A: pure-array stringify. Repair just blocks; preserve all
	// other top-level keys verbatim.
	var inner []json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &inner); err == nil {
		merged := cloneRawMessageMap(probe)
		merged["blocks"] = mustMarshal(inner)
		if patched, err := json.Marshal(merged); err == nil {
			return patched, true
		}
	}
	// Path A1: stringified blocks array with a missing top-level
	// block close before the next block begins. This is a common
	// model syntax slip for diagram/table blocks that contain nested
	// objects. The repair is still lossless: it only inserts the
	// missing outer `}` at a top-level array element boundary, and it
	// is accepted only if the entire result parses into block-shaped
	// objects.
	if repairedBlocks, ok := repairAnswerBlocksArraySyntax(trimmed); ok {
		merged := cloneRawMessageMap(probe)
		merged["blocks"] = repairedBlocks
		if patched, err := json.Marshal(merged); err == nil {
			return patched, true
		}
	}
	// Path B: whole-document stringify — the LLM sometimes places
	// the whole answer body inside the blocks string:
	//
	//   "[{block...}], \"citations\": [...]"
	//
	// and sometimes includes the closing object brace too:
	//
	//   "[{block...}], \"citations\": [...]}"
	//
	// Build the candidate object from the leading blocks array plus
	// sibling fields instead of blindly suffixing a brace, otherwise
	// the second shape falls through to Path D and citation objects
	// can be mistaken for block objects.
	if patched, ok := finishWholeDocumentStringRepair(probe, trimmed); ok {
		return patched, true
	}
	return nil, false
}

func cloneRawMessageMap(in map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(in))
	for k, v := range in {
		out[k] = append(json.RawMessage(nil), v...)
	}
	return out
}

func stripDanglingQuotesAfterCompositeValues(s string) (string, bool) {
	if s == "" {
		return s, false
	}
	var out strings.Builder
	out.Grow(len(s))
	inStr := false
	esc := false
	changed := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			out.WriteByte(c)
			if esc {
				esc = false
				continue
			}
			switch c {
			case '\\':
				esc = true
			case '"':
				inStr = false
			}
			continue
		}
		if c == '"' && danglingQuoteAfterCompositeValue(s, i) {
			changed = true
			continue
		}
		out.WriteByte(c)
		if c == '"' {
			inStr = true
		}
	}
	if !changed {
		return s, false
	}
	return out.String(), true
}

func danglingQuoteAfterCompositeValue(s string, quoteAt int) bool {
	prev := byte(0)
	for i := quoteAt - 1; i >= 0; i-- {
		if isAnswerDocJSONSpace(s[i]) {
			continue
		}
		prev = s[i]
		break
	}
	if prev != ']' && prev != '}' {
		return false
	}
	next := byte(0)
	for i := quoteAt + 1; i < len(s); i++ {
		if isAnswerDocJSONSpace(s[i]) {
			continue
		}
		next = s[i]
		break
	}
	switch next {
	case '}', ']', ',':
		return true
	default:
		return false
	}
}

func losslessRecoveryReport(mode string, patched json.RawMessage) answerDocumentRecoveryReport {
	kinds := recoveredBlockKinds(patched)
	return answerDocumentRecoveryReport{
		Mode:            mode,
		Lossless:        true,
		CandidateBlocks: len(kinds),
		RecoveredBlocks: len(kinds),
		CandidateKinds:  append([]types.AnswerBlockKind(nil), kinds...),
		RecoveredKinds:  kinds,
	}
}

func recoveredBlockKinds(raw json.RawMessage) []types.AnswerBlockKind {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil
	}
	var blocks []json.RawMessage
	if err := json.Unmarshal(probe["blocks"], &blocks); err != nil {
		return nil
	}
	out := make([]types.AnswerBlockKind, 0, len(blocks))
	for _, blk := range blocks {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(blk, &obj); err != nil {
			continue
		}
		if kind, ok := blockKindFromObject(obj); ok {
			out = append(out, kind)
		}
	}
	return out
}

// extractBlocksByBraceBalance is Path D's heuristic recovery.
//
// The input is the original raw payload (post-normalisation if Path
// C ran). The function:
//
//  1. Locates the JSON-encoded string value of the `blocks` key by
//     finding the first `"blocks"` entry at the top level of the
//     outer object. We can't rely on json.Unmarshal because the
//     payload is corrupt; we use a small state-machine to find the
//     blocks-string boundary ourselves.
//  2. Walks the inner string content (or directly the raw if blocks
//     turns out to be a real array) byte-by-byte, tracking string
//     state + brace depth. Each top-level `{...}` group at depth 0
//     becomes one element candidate.
//  3. Each candidate is independently `json.Unmarshal`-validated
//     against `map[string]json.RawMessage`. Pass = keep; fail = drop.
//  4. If at least one valid block survives, marshals the recovered
//     array as the new blocks value and returns the merged top-level
//     payload.
//
// Heuristic safety: per-block validation prevents structurally-broken
// bytes from poisoning the merged payload. The downstream block-
// coverage / claim-use / facet-coverage oracles will reject if the
// recovered set is incomplete — that triggers the existing
// reject→LLM-retry path, so a "partial-but-incomplete" recovery does
// NOT silently ship.
func extractBlocksByBraceBalance(raw json.RawMessage) (json.RawMessage, bool) {
	patched, _, ok := extractBlocksByBraceBalanceDetailed(raw)
	return patched, ok
}

func extractBlocksByBraceBalanceDetailed(raw json.RawMessage) (json.RawMessage, answerDocumentRecoveryReport, bool) {
	if len(raw) == 0 {
		return nil, answerDocumentRecoveryReport{}, false
	}
	body, leadKeys, trailKeys, ok := isolateBlocksStringBody(raw)
	if !ok {
		return nil, answerDocumentRecoveryReport{}, false
	}
	body = strings.TrimSpace(body)
	if len(body) < 2 {
		return nil, answerDocumentRecoveryReport{}, false
	}
	// Strip leading `[` if present; final `]` is balanced via
	// state-machine below.
	start := 0
	if body[0] == '[' {
		start = 1
	}
	scan := body[start:]

	var elements []json.RawMessage
	var candidateKinds []types.AnswerBlockKind
	var recoveredKinds []types.AnswerBlockKind
	var attachments []types.AnswerDisplayAttachment
	repairedMalformedCandidate := false
	depth := 0
	inStr := false
	esc := false
	elemStart := -1
	for i := 0; i < len(scan); i++ {
		c := scan[i]
		if inStr {
			if esc {
				esc = false
				continue
			}
			switch c {
			case '\\':
				esc = true
			case '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			// A document sibling owns its entire value. Its nested objects
			// (including unknown metadata shaped like a block) are not blocks.
			if depth == 0 {
				if end, ok := recoverySiblingValueEnd(scan, i); ok {
					i = end - 1
					continue
				}
			}
			inStr = true
		case '{':
			if depth <= 0 {
				elemStart = i
				depth = 1
				continue
			}
			depth++
		case '}':
			if depth <= 0 {
				depth = 0
				elemStart = -1
				continue
			}
			depth--
			if depth == 0 && elemStart >= 0 {
				candidate := strings.TrimSpace(scan[elemStart : i+1])
				elemStart = -1
				if candidate == "" {
					continue
				}
				if kind, likely := answerBlockKindFromCandidate(candidate); likely {
					candidateKinds = append(candidateKinds, kind)
				}
				var probe map[string]json.RawMessage
				if err := json.Unmarshal([]byte(candidate), &probe); err == nil && isAnswerBlockCandidate(probe) {
					recovered := json.RawMessage(candidate)
					if annotated, ok := mergeTrailingAnswerBlockAnnotations(probe, scan[i+1:]); ok {
						recovered = annotated
					}
					elements = append(elements, recovered)
					if kind, ok := blockKindFromObject(probe); ok {
						recoveredKinds = append(recoveredKinds, kind)
					}
				} else if repaired, ok := recoverMalformedDiagramCandidateBlock(candidate); ok {
					elements = append(elements, repaired)
					recoveredKinds = append(recoveredKinds, types.BlockDiagram)
					repairedMalformedCandidate = true
				} else if att, ok := displayAttachmentFromMalformedCandidate(candidate); ok {
					attachments = appendRecoveredAttachment(attachments, att)
				}
				// Else drop silently — downstream validators catch
				// insufficient recovery and trigger LLM retry.
			}
		case '[':
			if depth > 0 {
				depth++ // nested array inside a block — count as depth
			}
			// outer-level `[` (e.g. starting nested arrays inside
			// values) is structurally fine; we only treat braces
			// as block boundaries.
		case ']':
			if depth > 0 {
				depth--
			} else {
				depth = 0
			}
		}
	}
	if len(elements) == 0 {
		return nil, answerDocumentRecoveryReport{}, false
	}
	if !containsAnswerBlockKind(recoveredKinds, types.BlockDiagram) {
		if att, ok := displayAttachmentFromText(body); ok {
			attachments = appendRecoveredAttachment(attachments, att)
		}
	}
	if recovered := extractLooseAnswerDocumentSiblingFields(body); len(recovered) > 0 {
		if trailKeys == nil {
			trailKeys = make(map[string]json.RawMessage, len(recovered))
		}
		for k, v := range recovered {
			if _, ok := leadKeys[k]; ok {
				continue
			}
			if _, ok := trailKeys[k]; ok {
				continue
			}
			trailKeys[k] = v
		}
	}
	candidateBlocks := len(candidateKinds)
	if markerBlocks := countAnswerBlockKindMarkers(body); markerBlocks > candidateBlocks {
		candidateBlocks = markerBlocks
	}
	// Reconstruct merged payload: leadKeys ∪ {"blocks": elements} ∪
	// trailKeys. Keys collide only on `blocks`; the recovered array
	// wins. Other key data is preserved byte-for-byte.
	merged := make(map[string]json.RawMessage, len(leadKeys)+len(trailKeys)+1)
	for k, v := range leadKeys {
		merged[k] = v
	}
	for k, v := range trailKeys {
		merged[k] = v
	}
	merged["blocks"] = mustMarshal(elements)
	patched, err := json.Marshal(merged)
	if err != nil {
		return nil, answerDocumentRecoveryReport{}, false
	}
	report := answerDocumentRecoveryReport{
		Mode:            "brace_balanced_blocks",
		Lossless:        !repairedMalformedCandidate && candidateBlocks == len(recoveredKinds) && len(attachments) == 0,
		CandidateBlocks: candidateBlocks,
		RecoveredBlocks: len(recoveredKinds),
		CandidateKinds:  candidateKinds,
		RecoveredKinds:  recoveredKinds,
		Attachments:     attachments,
	}
	report.DroppedVisiblePayload = len(attachments) > 0 || candidateBlocks > len(recoveredKinds)
	if candidateBlocks == 0 {
		report.CandidateBlocks = len(recoveredKinds)
		report.CandidateKinds = append([]types.AnswerBlockKind(nil), recoveredKinds...)
		report.Lossless = len(attachments) == 0
		report.DroppedVisiblePayload = len(attachments) > 0
	}
	return patched, report, true
}

func mergeTrailingAnswerBlockAnnotations(probe map[string]json.RawMessage, tail string) (json.RawMessage, bool) {
	if !isAnswerBlockCandidate(probe) {
		return nil, false
	}
	bounded := strings.TrimSpace(answerBlockAnnotationTail(tail))
	if bounded == "" {
		return nil, false
	}
	merged := cloneRawMessageMap(probe)
	changed := false
	for _, field := range []struct {
		name  string
		open  byte
		close byte
	}{
		{"facet_ids", '[', ']'},
		{"claim_uses", '[', ']'},
		{"edge_anchors", '[', ']'},
	} {
		if _, exists := merged[field.name]; exists {
			continue
		}
		raw, ok := extractLooseJSONFieldValue(bounded, field.name, field.open, field.close)
		if !ok {
			continue
		}
		merged[field.name] = raw
		changed = true
	}
	for _, field := range []string{"surface_role", "title"} {
		if _, exists := merged[field]; exists {
			continue
		}
		value, ok := extractJSONStringFieldLoose(bounded, field)
		if !ok {
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			continue
		}
		merged[field] = raw
		changed = true
	}
	if !changed {
		return nil, false
	}
	out, err := json.Marshal(merged)
	if err != nil || !json.Valid(out) {
		return nil, false
	}
	var wire emitAnswerBlockV2
	if err := json.Unmarshal(out, &wire); err != nil {
		return nil, false
	}
	if _, err := normalizeRecoveredNativeFactBlock(wire, "recovered_blocks[0]"); err != nil {
		return nil, false
	}
	return json.RawMessage(out), true
}

func answerBlockAnnotationTail(tail string) string {
	if tail == "" {
		return ""
	}
	depth := 0
	inStr := false
	esc := false
	for i := 0; i < len(tail); i++ {
		c := tail[i]
		if inStr {
			if esc {
				esc = false
				continue
			}
			switch c {
			case '\\':
				esc = true
			case '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			if depth == 0 {
				return tail[:i]
			}
			depth++
		case '[':
			depth++
		case '}', ']':
			if depth > 0 {
				depth--
			}
		}
	}
	return tail
}

func countAnswerBlockKindMarkers(s string) int {
	return countRecoveryBlockObjects(s)
}

// isAnswerBlockCandidate is Path D's structural filter. The brace
// extractor scans the entire stringified payload, so top-level sibling
// objects such as citations (`{"file":"x.go","line":1}`) can appear at
// the same brace depth as real answer blocks. Keep only block-shaped
// objects here; NormalizeEmitAnswerBlock still performs the full
// validation later.
func isAnswerBlockCandidate(probe map[string]json.RawMessage) bool {
	if len(probe) == 0 {
		return false
	}
	if _, ok := probe["id"]; !ok {
		return false
	}
	if _, ok := probe["kind"]; !ok {
		return false
	}
	return true
}

func recoverMalformedDiagramCandidateBlock(candidate string) (json.RawMessage, bool) {
	kind, likely := answerBlockKindFromCandidate(candidate)
	if !likely || kind != types.BlockDiagram {
		return nil, false
	}
	body := extractDiagramBodyLoose(candidate)
	if body == "" {
		body = extractMermaidBody(candidate)
	}
	body = cleanRecoveredDiagramBody(body)
	if body == "" || !textLooksLikeMermaid(body) {
		return nil, false
	}
	id, _ := extractJSONStringFieldLoose(candidate, "id")
	id = strings.TrimSpace(id)
	if id == "" {
		id = "recovered_diagram"
	}
	title, _ := extractJSONStringFieldLoose(candidate, "title")
	block := map[string]interface{}{
		"id":    id,
		"kind":  string(types.BlockDiagram),
		"title": strings.TrimSpace(title),
		"diagram": map[string]interface{}{
			"kind":     string(inferRecoveredDiagramKind(body)),
			"language": "mermaid",
			"body":     body,
		},
	}
	if strings.TrimSpace(title) == "" {
		delete(block, "title")
	}
	raw, err := json.Marshal(block)
	if err != nil {
		return nil, false
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil || !isAnswerBlockCandidate(probe) {
		return nil, false
	}
	return raw, true
}

func extractLooseAnswerDocumentSiblingFields(body string) map[string]json.RawMessage {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil
	}
	out := make(map[string]json.RawMessage)
	for _, field := range []struct {
		name  string
		open  byte
		close byte
	}{
		{"citations", '[', ']'},
		{"caveats", '[', ']'},
		{"snippets", '[', ']'},
		{"missing_requested_roles", '[', ']'},
		{"exact_resolution", '{', '}'},
	} {
		if raw, ok := extractLooseTopLevelJSONFieldValue(body, field.name, field.open, field.close); ok {
			if !looseAnswerDocumentSiblingFieldValid(field.name, raw) {
				continue
			}
			out[field.name] = raw
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func extractLooseTopLevelJSONFieldValue(s, field string, open, close byte) (json.RawMessage, bool) {
	depth := 0
	inStr := false
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			if esc {
				esc = false
				continue
			}
			switch c {
			case '\\':
				esc = true
			case '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			end := findJSONStringEnd(s, i)
			if end < 0 {
				return extractLooseTrailingSiblingJSONFieldValue(s, field, open, close)
			}
			if depth <= 1 && s[i+1:end] == field {
				cur := end + 1
				for cur < len(s) && isAnswerDocJSONSpace(s[cur]) {
					cur++
				}
				if cur < len(s) && s[cur] == ':' {
					cur++
					for cur < len(s) && isAnswerDocJSONSpace(s[cur]) {
						cur++
					}
					if cur < len(s) && s[cur] == open {
						valueEnd := findMatchingJSONClose(s, cur, open, close)
						if valueEnd >= 0 {
							raw := strings.TrimSpace(s[cur : valueEnd+1])
							if json.Valid([]byte(raw)) {
								return json.RawMessage(raw), true
							}
						}
					}
				}
			}
			i = end
		case '{', '[':
			depth++
		case '}', ']':
			if depth > 0 {
				depth--
			}
		}
	}
	return extractLooseTrailingSiblingJSONFieldValue(s, field, open, close)
}

func extractLooseTrailingSiblingJSONFieldValue(s, field string, open, close byte) (json.RawMessage, bool) {
	needle := `"` + field + `"`
	search := s
	base := 0
	for {
		idx := strings.LastIndex(search, needle)
		if idx < 0 {
			return nil, false
		}
		idx += base
		raw, end, ok := extractLooseJSONFieldValueAt(s, idx, field, open, close)
		if ok && !looseFieldValueLooksNestedBlockSuffix(s[end+1:]) {
			return raw, true
		}
		if idx <= 0 {
			return nil, false
		}
		search = s[:idx]
		base = 0
	}
}

func extractLooseJSONFieldValueAt(s string, idx int, field string, open, close byte) (json.RawMessage, int, bool) {
	needle := `"` + field + `"`
	if idx < 0 || idx+len(needle) > len(s) || s[idx:idx+len(needle)] != needle {
		return nil, -1, false
	}
	cur := idx + len(needle)
	for cur < len(s) && isAnswerDocJSONSpace(s[cur]) {
		cur++
	}
	if cur >= len(s) || s[cur] != ':' {
		return nil, -1, false
	}
	cur++
	for cur < len(s) && isAnswerDocJSONSpace(s[cur]) {
		cur++
	}
	if cur >= len(s) || s[cur] != open {
		return nil, -1, false
	}
	end := findMatchingJSONClose(s, cur, open, close)
	if end < 0 {
		return nil, -1, false
	}
	raw := strings.TrimSpace(s[cur : end+1])
	if !json.Valid([]byte(raw)) {
		return nil, -1, false
	}
	return json.RawMessage(raw), end, true
}

func looseFieldValueLooksNestedBlockSuffix(s string) bool {
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if strings.HasPrefix(trimmed, "}]") || strings.HasPrefix(trimmed, "},") {
		return true
	}
	return false
}

func findJSONStringEnd(s string, start int) int {
	if start < 0 || start >= len(s) || s[start] != '"' {
		return -1
	}
	esc := false
	for i := start + 1; i < len(s); i++ {
		if esc {
			esc = false
			continue
		}
		switch s[i] {
		case '\\':
			esc = true
		case '"':
			return i
		}
	}
	return -1
}

func extractLooseJSONFieldValue(s, field string, open, close byte) (json.RawMessage, bool) {
	needle := `"` + field + `"`
	searchFrom := 0
	for {
		idx := strings.Index(s[searchFrom:], needle)
		if idx < 0 {
			return nil, false
		}
		idx += searchFrom
		cur := idx + len(needle)
		for cur < len(s) && isAnswerDocJSONSpace(s[cur]) {
			cur++
		}
		if cur >= len(s) || s[cur] != ':' {
			searchFrom = idx + len(needle)
			continue
		}
		cur++
		for cur < len(s) && isAnswerDocJSONSpace(s[cur]) {
			cur++
		}
		if cur >= len(s) || s[cur] != open {
			searchFrom = idx + len(needle)
			continue
		}
		end := findMatchingJSONClose(s, cur, open, close)
		if end < 0 {
			searchFrom = idx + len(needle)
			continue
		}
		raw := strings.TrimSpace(s[cur : end+1])
		if json.Valid([]byte(raw)) {
			return json.RawMessage(raw), true
		}
		searchFrom = end + 1
	}
}

func looseAnswerDocumentSiblingFieldValid(field string, raw json.RawMessage) bool {
	switch field {
	case "citations":
		var v []emitAnswerCitationV2
		return json.Unmarshal(raw, &v) == nil
	case "caveats":
		var v []string
		return json.Unmarshal(raw, &v) == nil
	case "snippets":
		var v []emitCodeSnippetV2
		return json.Unmarshal(raw, &v) == nil
	case "missing_requested_roles":
		var v []types.AnswerMissingRequestedRole
		return json.Unmarshal(raw, &v) == nil
	case "exact_resolution":
		var v types.AnswerExactResolution
		return json.Unmarshal(raw, &v) == nil
	default:
		return false
	}
}

func blockKindFromObject(probe map[string]json.RawMessage) (types.AnswerBlockKind, bool) {
	raw, ok := probe["kind"]
	if !ok {
		return "", false
	}
	var kind string
	if err := json.Unmarshal(raw, &kind); err != nil {
		return "", false
	}
	k := types.AnswerBlockKind(strings.TrimSpace(kind))
	if !types.IsValidAnswerBlockKind(k) {
		return "", false
	}
	return k, true
}

func answerBlockKindFromCandidate(candidate string) (types.AnswerBlockKind, bool) {
	if !strings.Contains(candidate, `"id"`) || !strings.Contains(candidate, `"kind"`) {
		return "", false
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal([]byte(candidate), &probe); err == nil {
		return blockKindFromObject(probe)
	}
	kind, ok := extractJSONStringFieldLoose(candidate, "kind")
	if !ok {
		return "", true
	}
	k := types.AnswerBlockKind(strings.TrimSpace(kind))
	if !types.IsValidAnswerBlockKind(k) {
		return "", true
	}
	return k, true
}

func containsAnswerBlockKind(kinds []types.AnswerBlockKind, want types.AnswerBlockKind) bool {
	for _, kind := range kinds {
		if kind == want {
			return true
		}
	}
	return false
}

func appendRecoveredAttachment(in []types.AnswerDisplayAttachment, att types.AnswerDisplayAttachment) []types.AnswerDisplayAttachment {
	if strings.TrimSpace(att.Body) == "" {
		return in
	}
	if att.Hash == "" {
		att.Hash = answerDisplayAttachmentHash(att.Kind, att.Language, att.Body)
	}
	for _, existing := range in {
		if existing.Hash != "" && existing.Hash == att.Hash {
			return in
		}
		if strings.TrimSpace(existing.Body) == strings.TrimSpace(att.Body) &&
			strings.TrimSpace(existing.Kind) == strings.TrimSpace(att.Kind) {
			return in
		}
	}
	return append(in, att)
}

func displayAttachmentFromMalformedCandidate(candidate string) (types.AnswerDisplayAttachment, bool) {
	kind, likely := answerBlockKindFromCandidate(candidate)
	if !likely && !textLooksLikeMermaid(candidate) {
		return types.AnswerDisplayAttachment{}, false
	}
	if kind != "" && kind != types.BlockDiagram && !textLooksLikeMermaid(candidate) {
		return types.AnswerDisplayAttachment{}, false
	}
	body := extractDiagramBodyLoose(candidate)
	if body == "" {
		body = extractMermaidBody(candidate)
	}
	return newRecoveredDiagramAttachment(body)
}

func displayAttachmentFromText(s string) (types.AnswerDisplayAttachment, bool) {
	if !textLooksLikeMermaid(s) {
		return types.AnswerDisplayAttachment{}, false
	}
	return newRecoveredDiagramAttachment(extractMermaidBody(s))
}

func newRecoveredDiagramAttachment(body string) (types.AnswerDisplayAttachment, bool) {
	body = cleanRecoveredDiagramBody(body)
	if body == "" || !textLooksLikeMermaid(body) {
		return types.AnswerDisplayAttachment{}, false
	}
	att := types.AnswerDisplayAttachment{
		Kind:     types.AnswerDisplayAttachmentDiagram,
		Language: "mermaid",
		Body:     body,
		Source:   "emit_answer_document.recovery",
		Reason:   "structured recovery could not preserve every visible block",
	}
	att.Hash = answerDisplayAttachmentHash(att.Kind, att.Language, att.Body)
	return att, true
}

func answerDisplayAttachmentHash(kind, lang, body string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(kind) + "\x00" + strings.TrimSpace(lang) + "\x00" + strings.TrimSpace(body)))
	return fmt.Sprintf("%x", sum[:])
}

func extractDiagramBodyLoose(candidate string) string {
	var typed struct {
		Diagram *struct {
			Body string `json:"body"`
		} `json:"diagram"`
	}
	if err := json.Unmarshal([]byte(candidate), &typed); err == nil && typed.Diagram != nil {
		if body := strings.TrimSpace(typed.Diagram.Body); body != "" {
			return body
		}
	}
	body, ok := extractJSONStringFieldLoose(candidate, "body")
	if !ok {
		return ""
	}
	return body
}

func extractJSONStringFieldLoose(s, field string) (string, bool) {
	needle := `"` + field + `"`
	searchFrom := 0
	for {
		idx := strings.Index(s[searchFrom:], needle)
		if idx < 0 {
			return "", false
		}
		idx += searchFrom
		cur := idx + len(needle)
		for cur < len(s) && isAnswerDocJSONSpace(s[cur]) {
			cur++
		}
		if cur >= len(s) || s[cur] != ':' {
			searchFrom = idx + len(needle)
			continue
		}
		cur++
		for cur < len(s) && isAnswerDocJSONSpace(s[cur]) {
			cur++
		}
		if cur >= len(s) || s[cur] != '"' {
			searchFrom = idx + len(needle)
			continue
		}
		if value, ok := readJSONStringLiteralLoose(s, cur); ok {
			return value, true
		}
		searchFrom = idx + len(needle)
	}
}

func readJSONStringLiteralLoose(s string, quoteAt int) (string, bool) {
	if quoteAt < 0 || quoteAt >= len(s) || s[quoteAt] != '"' {
		return "", false
	}
	esc := false
	for i := quoteAt + 1; i < len(s); i++ {
		c := s[i]
		if esc {
			esc = false
			continue
		}
		if c == '\\' {
			esc = true
			continue
		}
		if c != '"' {
			continue
		}
		j := i + 1
		for j < len(s) && isAnswerDocJSONSpace(s[j]) {
			j++
		}
		if j < len(s) && s[j] != ',' && s[j] != '}' {
			continue
		}
		raw := s[quoteAt : i+1]
		if value, err := strconv.Unquote(raw); err == nil {
			return value, true
		}
		if normalised, changed := normalizeControlCharsInJSONStrings(raw); changed {
			if value, err := strconv.Unquote(normalised); err == nil {
				return value, true
			}
		}
		return decodeEscapedTextLoose(strings.Trim(raw, `"`)), true
	}
	return "", false
}

func isAnswerDocJSONSpace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

func textLooksLikeMermaid(s string) bool {
	lower := strings.ToLower(s)
	for _, marker := range []string{
		"sequencediagram",
		"flowchart ",
		"graph td",
		"graph lr",
		"graph tb",
		"graph bt",
		"statediagram",
		"classdiagram",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func extractMermaidBody(s string) string {
	lower := strings.ToLower(s)
	best := -1
	for _, marker := range []string{
		"sequencediagram",
		"flowchart ",
		"graph td",
		"graph lr",
		"graph tb",
		"graph bt",
		"statediagram",
		"classdiagram",
	} {
		if idx := strings.Index(lower, marker); idx >= 0 && (best < 0 || idx < best) {
			best = idx
		}
	}
	if best < 0 {
		return ""
	}
	return cleanRecoveredDiagramBody(s[best:])
}

func cleanRecoveredDiagramBody(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "```mermaid")
	s = strings.TrimPrefix(s, "```")
	if end := strings.Index(s, "```"); end >= 0 {
		s = s[:end]
	}
	// A malformed/stringified block can close diagram.body and then continue
	// with sibling JSON fields inside the recovered candidate, for example:
	//
	//   RM-->>IF: find?", "kind": "sequence", "language": "mermaid"
	//
	// Those bytes are transport structure, not Mermaid. Trim only the exact
	// quoted-value -> sibling-key boundary on this recovery-only path; ordinary
	// diagram labels/messages containing the words kind/language remain intact.
	for _, boundary := range []string{
		`", "kind":`, `","kind":`, `", "language":`, `","language":`,
	} {
		if idx := strings.Index(s, boundary); idx > 0 {
			s = s[:idx]
		}
	}
	for _, field := range []string{`"edge_anchors"`, `"claim_uses"`, `"facet_ids"`, `"surface_role"`, `"citations"`, `"caveats"`, `"snippets"`} {
		if idx := strings.Index(s, field); idx > 0 {
			s = s[:idx]
		}
	}
	s = decodeEscapedTextLoose(s)
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, `"' ,}]`)
	s = strings.TrimSpace(s)
	return s
}

func decodeEscapedTextLoose(s string) string {
	replacer := strings.NewReplacer(
		`\\n`, "\n",
		`\n`, "\n",
		`\\r`, "\n",
		`\r`, "\n",
		`\\t`, "\t",
		`\t`, "\t",
		`\"`, `"`,
		`\\`, `\`,
	)
	return replacer.Replace(s)
}

// isolateBlocksStringBody finds the `blocks` string value within a
// corrupt outer JSON object and returns its (best-effort decoded)
// content along with the unaffected outer keys. Used by Path D when
// json.Unmarshal of the outer raw fails.
//
// Strategy:
//  1. Try the happy path: `json.Unmarshal(raw, &probe)`. If success
//     and `blocks` is a JSON string, decode it and return its body
//     plus all other top-level keys. (Same conditions as
//     tryRepairBlocksAsString — ensures Path D can rescue cases that
//     pass the outer parse but fail the inner array parse.)
//  2. Fallback: walk the bytes manually to extract the value of
//     `blocks` even when the outer object is malformed. Returns the
//     content between the opening / closing quotes of the blocks
//     string (or the array body if it is a real array). Other keys
//     cannot be rescued in this branch — empty maps returned.
func isolateBlocksStringBody(raw json.RawMessage) (body string, lead map[string]json.RawMessage, trail map[string]json.RawMessage, ok bool) {
	// Branch 1: outer JSON parses cleanly.
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err == nil {
		rawBlocks, present := probe["blocks"]
		if !present {
			return "", nil, nil, false
		}
		// Other keys preserved.
		others := make(map[string]json.RawMessage, len(probe)-1)
		for k, v := range probe {
			if k == "blocks" {
				continue
			}
			others[k] = v
		}
		switch {
		case len(rawBlocks) == 0:
			return "", nil, nil, false
		case rawBlocks[0] == '[':
			// Already a real array — repair was not needed. Path D
			// must NOT fire on well-formed input; the contract is
			// "repair returns true ONLY when an actual structural fix
			// was made", and a clean array means no fix is needed.
			// (If the array body itself were malformed we would still
			// hit Branch 2 below via outer parse failure.)
			return "", nil, nil, false
		case rawBlocks[0] == '"':
			var encoded string
			if err := json.Unmarshal(rawBlocks, &encoded); err != nil {
				return "", nil, nil, false
			}
			return encoded, others, nil, true
		default:
			return "", nil, nil, false
		}
	}
	// Branch 2: outer JSON broken. Best-effort byte walk to find
	// `"blocks"` key + its associated value.
	bs := []byte(raw)
	idx := bytes.Index(bs, []byte(`"blocks"`))
	if idx < 0 {
		return "", nil, nil, false
	}
	// Skip past `"blocks"`, optional whitespace, ':' separator.
	cur := idx + len(`"blocks"`)
	for cur < len(bs) && (bs[cur] == ' ' || bs[cur] == '\t') {
		cur++
	}
	if cur >= len(bs) || bs[cur] != ':' {
		return "", nil, nil, false
	}
	cur++
	for cur < len(bs) && (bs[cur] == ' ' || bs[cur] == '\t') {
		cur++
	}
	if cur >= len(bs) {
		return "", nil, nil, false
	}
	switch bs[cur] {
	case '[':
		// Find balanced closing `]` via state-machine.
		depth := 0
		inStr := false
		esc := false
		closeAt := -1
		for j := cur; j < len(bs); j++ {
			c := bs[j]
			if inStr {
				if esc {
					esc = false
					continue
				}
				switch c {
				case '\\':
					esc = true
				case '"':
					inStr = false
				}
				continue
			}
			if c == '"' {
				inStr = true
				continue
			}
			if c == '[' {
				depth++
			} else if c == ']' {
				depth--
				if depth == 0 {
					closeAt = j
					break
				}
			}
		}
		if closeAt < 0 {
			// Truncated; return whatever we have.
			return string(bs[cur:]), nil, nil, true
		}
		return string(bs[cur : closeAt+1]), nil, nil, true
	case '"':
		closeAt := likelyMalformedJSONStringClose(bs, cur)
		if closeAt < 0 {
			return "", nil, nil, false
		}
		// json.Unmarshal the quoted string to get the decoded body.
		var encoded string
		if err := json.Unmarshal(bs[cur:closeAt+1], &encoded); err != nil {
			encoded = decodeEscapedTextLoose(string(bs[cur+1 : closeAt]))
		}
		return encoded, nil, nil, true
	default:
		return "", nil, nil, false
	}
}

func likelyMalformedJSONStringClose(bs []byte, openAt int) int {
	if openAt < 0 || openAt >= len(bs) || bs[openAt] != '"' {
		return -1
	}
	end := len(bs) - 1
	for end > openAt && (bs[end] == ' ' || bs[end] == '\t' || bs[end] == '\r' || bs[end] == '\n') {
		end--
	}
	if end > openAt && bs[end] == '}' {
		end--
		for end > openAt && (bs[end] == ' ' || bs[end] == '\t' || bs[end] == '\r' || bs[end] == '\n') {
			end--
		}
		if end > openAt && bs[end] == '"' {
			return end
		}
	}
	esc := false
	for j := openAt + 1; j < len(bs); j++ {
		c := bs[j]
		if esc {
			esc = false
			continue
		}
		if c == '\\' {
			esc = true
			continue
		}
		if c == '"' {
			return j
		}
	}
	return -1
}

// finishStringWrappedRepair takes the outer `probe` (top-level keys
// of the original raw payload) and a `wrapped` candidate `{"blocks":
// ... }` byte slice. When the wrapped slice parses successfully and
// its `blocks` value is a real array, the function merges the wrapped
// fields with the outer probe (outer wins on key conflicts other
// than `blocks`) and returns the marshalled patched payload. Used by
// Path B and Path C-B which share this merge / serialise tail.
func finishStringWrappedRepair(probe map[string]json.RawMessage, wrapped []byte) (json.RawMessage, bool) {
	var fullDoc map[string]json.RawMessage
	if err := json.Unmarshal(wrapped, &fullDoc); err != nil {
		return nil, false
	}
	innerBlocks, ok := fullDoc["blocks"]
	if !ok || len(innerBlocks) == 0 || innerBlocks[0] != '[' {
		return nil, false
	}
	merged := make(map[string]json.RawMessage, len(probe)+len(fullDoc))
	for k, v := range fullDoc {
		merged[k] = v
	}
	for k, v := range probe {
		if k == "blocks" {
			continue
		}
		merged[k] = v
	}
	patched, err := json.Marshal(merged)
	if err != nil {
		return nil, false
	}
	return patched, true
}

// finishWholeDocumentStringRepair repairs the common flat-mode shape
// where the `blocks` value is a string that begins with a blocks array
// and may continue with additional top-level document fields. It keeps
// all recovered sibling fields (citations / caveats / exact_resolution /
// snippets / missing_requested_roles) in the document-level container.
func finishWholeDocumentStringRepair(probe map[string]json.RawMessage, trimmed string) (json.RawMessage, bool) {
	trimmed = strings.TrimSpace(trimmed)
	if !strings.HasPrefix(trimmed, "[") {
		return nil, false
	}
	arrayEnd := findMatchingJSONClose(trimmed, 0, '[', ']')
	if arrayEnd < 0 {
		return nil, false
	}
	blocks := strings.TrimSpace(trimmed[:arrayEnd+1])
	rest := strings.TrimSpace(trimmed[arrayEnd+1:])
	if rest == "" {
		return finishStringWrappedRepair(probe, []byte(`{"blocks": `+blocks+`}`))
	}
	if !strings.HasPrefix(rest, ",") {
		return nil, false
	}

	candidates := []string{
		`{"blocks": ` + blocks + rest,
		`{"blocks": ` + blocks + rest + `}`,
	}
	if repairedBlocks, ok := repairAnswerBlocksArraySyntax(blocks); ok {
		repaired := string(repairedBlocks)
		candidates = append([]string{
			`{"blocks": ` + repaired + rest,
			`{"blocks": ` + repaired + rest + `}`,
		}, candidates...)
	}
	for _, candidate := range candidates {
		if patched, ok := finishStringWrappedRepair(probe, []byte(candidate)); ok {
			return patched, true
		}
	}
	return nil, false
}

func repairAnswerBlocksArraySyntax(rawArray string) (json.RawMessage, bool) {
	rawArray = strings.TrimSpace(rawArray)
	if !strings.HasPrefix(rawArray, "[") {
		return nil, false
	}
	for _, candidate := range answerBlocksArraySyntaxCandidates(rawArray) {
		if candidate == rawArray {
			continue
		}
		var inner []json.RawMessage
		if err := json.Unmarshal([]byte(candidate), &inner); err != nil {
			continue
		}
		if !rawAnswerBlockArrayLooksValid(inner) {
			continue
		}
		return mustMarshal(inner), true
	}
	return nil, false
}

func answerBlocksArraySyntaxCandidates(rawArray string) []string {
	candidates := make([]string, 0, 8)
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		candidates = append(candidates, s)
	}
	add(rawArray)
	for i := 0; i < len(candidates) && len(candidates) < 16; i++ {
		base := candidates[i]
		if repaired, changed := repairAnswerBlockProseFieldQuotes(base); changed {
			add(repaired)
		}
		if repaired, changed := insertMissingArrayObjectOpeners(base); changed {
			add(repaired)
		}
		if repaired, changed := insertMissingTopLevelBlockObjectClosers(base); changed {
			add(repaired)
		}
		for _, candidate := range toolparam.JSONRepairCandidates(base) {
			add(candidate)
		}
	}
	return candidates
}

// repairAnswerBlockProseFieldQuotes fixes malformed JSON only when the bad
// quote sits inside a known prose carrier. Structural fields such as id/kind/
// label remain untouched so authority-bearing schema mistakes still fail loud.
func repairAnswerBlockProseFieldQuotes(s string) (string, bool) {
	return repairJSONProseFieldQuotes(s, answerBlockProseQuoteRepairField)
}

func repairJSONProseFieldQuotes(s string, allowedField func(string) bool) (string, bool) {
	if strings.TrimSpace(s) == "" {
		return s, false
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	changed := false
	for i := 0; i < len(s); {
		if s[i] != '"' {
			b.WriteByte(s[i])
			i++
			continue
		}
		key, ok := quotedObjectKeyAt(s, i)
		if !ok || !allowedField(key) {
			b.WriteByte(s[i])
			i++
			continue
		}
		valueQuote := answerBlockStringFieldValueQuoteAt(s, i)
		if valueQuote < 0 {
			b.WriteByte(s[i])
			i++
			continue
		}
		b.WriteString(s[i:valueQuote])
		lit, end, litChanged, ok := repairJSONStringObjectValueLiteralQuotes(s, valueQuote)
		if !ok {
			b.WriteByte(s[i])
			i++
			continue
		}
		b.WriteString(lit)
		if litChanged {
			changed = true
		}
		i = end
	}
	if !changed {
		return s, false
	}
	return b.String(), true
}

func answerBlockProseQuoteRepairField(field string) bool {
	switch field {
	case "text", "body", "quote", "crossfile_summary":
		return true
	default:
		return false
	}
}

func answerBlockStringFieldValueQuoteAt(s string, keyQuoteAt int) int {
	if keyQuoteAt < 0 || keyQuoteAt >= len(s) || s[keyQuoteAt] != '"' {
		return -1
	}
	i := keyQuoteAt + 1
	esc := false
	for ; i < len(s); i++ {
		ch := s[i]
		if esc {
			esc = false
			continue
		}
		if ch == '\\' {
			esc = true
			continue
		}
		if ch == '"' {
			i++
			break
		}
	}
	for i < len(s) && isJSONSpaceByte(s[i]) {
		i++
	}
	if i >= len(s) || s[i] != ':' {
		return -1
	}
	i++
	for i < len(s) && isJSONSpaceByte(s[i]) {
		i++
	}
	if i >= len(s) || s[i] != '"' {
		return -1
	}
	return i
}

func repairJSONStringObjectValueLiteralQuotes(s string, quoteAt int) (string, int, bool, bool) {
	if quoteAt < 0 || quoteAt >= len(s) || s[quoteAt] != '"' {
		return "", 0, false, false
	}
	var b strings.Builder
	b.Grow(64)
	b.WriteByte('"')
	changed := false
	esc := false
	for i := quoteAt + 1; i < len(s); i++ {
		ch := s[i]
		if esc {
			b.WriteByte(ch)
			esc = false
			continue
		}
		if ch == '\\' {
			b.WriteByte(ch)
			esc = true
			continue
		}
		if ch != '"' {
			b.WriteByte(ch)
			continue
		}
		if jsonObjectStringValueCanCloseAt(s, i) {
			b.WriteByte('"')
			return b.String(), i + 1, changed, true
		}
		b.WriteByte('\\')
		b.WriteByte('"')
		changed = true
	}
	return "", 0, false, false
}

func jsonObjectStringValueCanCloseAt(s string, quoteAt int) bool {
	for i := quoteAt + 1; i < len(s); i++ {
		if isJSONSpaceByte(s[i]) {
			continue
		}
		return s[i] == ',' || s[i] == '}'
	}
	return false
}

func rawAnswerBlockArrayLooksValid(blocks []json.RawMessage) bool {
	if len(blocks) == 0 {
		return false
	}
	for _, raw := range blocks {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return false
		}
		if !isAnswerBlockCandidate(obj) {
			return false
		}
		if _, ok := blockKindFromObject(obj); !ok {
			return false
		}
	}
	return true
}

func insertMissingTopLevelBlockObjectClosers(s string) (string, bool) {
	if strings.TrimSpace(s) == "" {
		return s, false
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	inString := false
	escape := false
	arrayDepth := 0
	objectDepth := 0
	changed := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inString {
			b.WriteByte(ch)
			if escape {
				escape = false
				continue
			}
			switch ch {
			case '\\':
				escape = true
			case '"':
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
			b.WriteByte(ch)
		case '[':
			arrayDepth++
			b.WriteByte(ch)
		case ']':
			if arrayDepth > 0 {
				arrayDepth--
			}
			b.WriteByte(ch)
		case '{':
			objectDepth++
			b.WriteByte(ch)
		case '}':
			if objectDepth > 0 {
				objectDepth--
			}
			b.WriteByte(ch)
		case ',':
			if arrayDepth == 1 && objectDepth == 1 && nextNonSpaceByteIs(s, i+1, '{') {
				b.WriteByte('}')
				objectDepth--
				changed = true
			}
			b.WriteByte(ch)
		default:
			b.WriteByte(ch)
		}
	}
	if !changed {
		return s, false
	}
	return b.String(), true
}

func nextNonSpaceByteIs(s string, start int, want byte) bool {
	for i := start; i < len(s); i++ {
		if isAnswerDocJSONSpace(s[i]) {
			continue
		}
		return s[i] == want
	}
	return false
}

func findMatchingJSONClose(s string, openAt int, open, close byte) int {
	if openAt < 0 || openAt >= len(s) || s[openAt] != open {
		return -1
	}
	depth := 0
	inStr := false
	esc := false
	for i := openAt; i < len(s); i++ {
		c := s[i]
		if inStr {
			if esc {
				esc = false
				continue
			}
			switch c {
			case '\\':
				esc = true
			case '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func normalizeControlCharsInJSONStrings(s string) (string, bool) {
	return toolparam.NormalizeControlCharsInJSONStrings(s)
}

func mustMarshal(v interface{}) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// decodeEmitCitations is the one decode of an answer's citations (full
// answer, patch, recovered text). A citation whose file is exactly a trace
// file name the answer request stated, and names no other existing file, is
// read by every validator as that capture's path (R-378-7 §3 (ingest)); its
// file keeps the model's spelling. Nothing else is resolved: no prefix or
// suffix match, no line suffix parsing, no prose.
//
// A decode without a bus (the context-free text recovery) resolves nothing;
// a recovered document is resolved where it meets its validators with one
// (resolveAnswerRequestTraceFileCitations at the shared persist path and the
// degraded export).
func decodeEmitCitations(ctx *types.BusContext, in []emitAnswerCitationV2) []types.Citation {
	out := convertEmitCitationsToTyped(in)
	resolveAnswerRequestTraceFileCitations(ctx, out)
	return out
}

// resolveAnswerRequestTraceFileCitations sets the validation path of every
// citation whose file is exactly a stated trace file name that names no
// other existing file. It is idempotent and changes no other field.
func resolveAnswerRequestTraceFileCitations(ctx *types.BusContext, citations []types.Citation) {
	if ctx == nil || ctx.Mutable == nil {
		return
	}
	for i := range citations {
		path, stated := ctx.Mutable.AnswerRequestTraceFile(citations[i].File)
		if !stated || types.TraceFileNameNamesAnotherFile(citations[i].File, path, ctx.RepoRoot, ctx.WorkDir) {
			continue
		}
		citations[i].ResolvedArtifactPath = path
	}
}

func convertEmitCitationsToTyped(in []emitAnswerCitationV2) []types.Citation {
	if len(in) == 0 {
		return nil
	}
	out := make([]types.Citation, 0, len(in))
	for _, c := range in {
		out = append(out, types.Citation{
			File:             c.File,
			Line:             c.Line.Int(),
			Quote:            c.Quote,
			Scope:            c.Scope,
			LineEnd:          c.LineEnd.Int(),
			SectionPath:      c.SectionPath,
			FileRoleLabel:    c.FileRoleLabel,
			CrossfileSummary: c.CrossfileSummary,
			NegativePattern:  c.NegativePattern,
		})
	}
	return out
}

func convertEmitCodeSnippetsToTyped(in []emitCodeSnippetV2) []types.CodeSnippet {
	if len(in) == 0 {
		return nil
	}
	out := make([]types.CodeSnippet, 0, len(in))
	for _, s := range in {
		out = append(out, types.CodeSnippet{
			File:      s.File,
			StartLine: s.StartLine.Int(),
			EndLine:   s.EndLine.Int(),
			Language:  s.Language,
			Code:      s.Code,
		})
	}
	return out
}

// repairStringWrappedArrayFields scans every top-level key of raw and repairs
// uniquely recoverable array-shape mistakes. It covers the same MiniMax
// streaming-bug pattern that repairBlocksAsString targets for the `blocks`
// field, generalised to every top-level array slot, and also accepts singleton
// object/string values for known array fields where wrapping into a one-element
// array is lossless.
//
// Layered:
//
//  1. Outer-level Path C normalisation: the outer json.Unmarshal
//     can fail when ANY string field contains raw control bytes
//     (not just array-typed fields). When the bare unmarshal fails
//     and normalisation changes the bytes, retry the unmarshal on
//     the normalised payload.
//  2. Per-field singleton object: known object-array fields that arrive as a
//     raw object are wrapped as a one-element array.
//  3. Per-field Path A: each top-level value that looks like a JSON-encoded
//     string starting with `[` gets unwrapped and parsed as a real array.
//     Success → replace; failure → fall through.
//  4. Per-field Path C: re-run the per-field parse on the normalised inner
//     string when Path A fails (the inner stringified content may itself carry
//     unescaped control chars for the same reason the outer payload did).
//  5. Per-field singleton string/object: known string-array/object-array fields
//     that arrive as a single value are wrapped as one-element arrays.
//
// Returns (raw, nil, false) when nothing needed repair. Returns
// (patched, [list of repaired field names], true) when at least one
// field was rebuilt OR when only the outer normalisation was
// applied (in that case the field list contains the sentinel
// "<outer-normalisation>"). Path D (brace-balance) is intentionally
// NOT generalised here — it is specific to the `blocks` semantics
// (object array with id contracts) and lives in
// extractBlocksByBraceBalance.
func repairStringWrappedArrayFields(raw json.RawMessage) (json.RawMessage, []string, bool) {
	if len(raw) == 0 {
		return nil, nil, false
	}
	var probe map[string]json.RawMessage
	outerNormalised := false
	if err := json.Unmarshal(raw, &probe); err != nil {
		normalised, changed := normalizeControlCharsInJSONStrings(string(raw))
		if !changed {
			return raw, nil, false
		}
		if err := json.Unmarshal([]byte(normalised), &probe); err != nil {
			return raw, nil, false
		}
		outerNormalised = true
	}

	var repaired []string
	for key, val := range probe {
		val = bytes.TrimSpace(val)
		if len(val) == 0 {
			continue
		}
		if val[0] == '{' && topLevelArrayFieldAcceptsSingletonObject(key) {
			var item json.RawMessage
			if err := json.Unmarshal(val, &item); err == nil {
				probe[key] = mustMarshal([]json.RawMessage{item})
				repaired = append(repaired, key)
			}
			continue
		}
		if val[0] != '"' {
			continue
		}
		var encoded string
		if err := json.Unmarshal(val, &encoded); err != nil {
			continue
		}
		trimmed := strings.TrimSpace(encoded)
		if strings.HasPrefix(trimmed, "[") {
			// Path A: direct array decode after the string unwrap.
			var inner []json.RawMessage
			if err := json.Unmarshal([]byte(trimmed), &inner); err == nil {
				probe[key] = mustMarshal(inner)
				repaired = append(repaired, key)
				continue
			}
			if topLevelArrayFieldContainsAnswerBlocks(key) {
				if repairedBlocks, ok := repairAnswerBlocksArraySyntax(trimmed); ok {
					probe[key] = repairedBlocks
					repaired = append(repaired, key)
					continue
				}
			}
			if repairedArray, ok := repairStringWrappedArrayJSON(trimmed); ok {
				probe[key] = repairedArray
				repaired = append(repaired, key)
				continue
			}
			if repairedArray, ok := repairStringWrappedObjectFragmentArray(trimmed); ok {
				probe[key] = repairedArray
				repaired = append(repaired, key)
				continue
			}
			// Path A2: direct array decode after trimming redundant
			// trailing JSON closers. Some local models produce a valid
			// stringified array followed by an extra ']' or '}' while the
			// outer tool-call JSON remains valid, e.g.
			// `"replace_citations":"[{...}]]"`. Only accept this when
			// the suffix after the first balanced array contains closers
			// and whitespace exclusively; comma-led whole-document
			// stringify remains Path B below.
			if trimmedArray, ok := trimRedundantTrailingClosersAfterJSONArray(trimmed); ok {
				if err := json.Unmarshal([]byte(trimmedArray), &inner); err == nil {
					probe[key] = mustMarshal(inner)
					repaired = append(repaired, key)
					continue
				}
			}
			// Path B: whole-document stringify — the LLM put MULTIPLE
			// top-level fields inside this string value (typical when
			// the blocks array is followed by replace_citations / etc
			// inside the same stringified blob). Wrap as
			// `{"<key>": <trimmed>}` and parse; the merged document
			// then has the array at `key` plus the other top-level keys
			// re-surfaced. Outer keys not in the wrapped doc are
			// preserved (the outer probe wins on conflict).
			if patched, ok := mergeWholeDocStringifyVariants(probe, key, trimmed); ok {
				probe = patched
				repaired = append(repaired, key)
				continue
			}
			// Path C inner: normalise control chars inside the inner
			// string and retry both Path A and Path B.
			if normalised, changed := normalizeControlCharsInJSONStrings(trimmed); changed {
				if err := json.Unmarshal([]byte(normalised), &inner); err == nil {
					probe[key] = mustMarshal(inner)
					repaired = append(repaired, key)
					continue
				}
				if topLevelArrayFieldContainsAnswerBlocks(key) {
					if repairedBlocks, ok := repairAnswerBlocksArraySyntax(normalised); ok {
						probe[key] = repairedBlocks
						repaired = append(repaired, key)
						continue
					}
				}
				if trimmedArray, ok := trimRedundantTrailingClosersAfterJSONArray(normalised); ok {
					if err := json.Unmarshal([]byte(trimmedArray), &inner); err == nil {
						probe[key] = mustMarshal(inner)
						repaired = append(repaired, key)
						continue
					}
				}
				if repairedArray, ok := repairStringWrappedObjectFragmentArray(normalised); ok {
					probe[key] = repairedArray
					repaired = append(repaired, key)
					continue
				}
				if patched, ok := mergeWholeDocStringifyVariants(probe, key, normalised); ok {
					probe = patched
					repaired = append(repaired, key)
					continue
				}
			}
		}
		if strings.HasPrefix(trimmed, "{") && topLevelArrayFieldAcceptsSingletonObject(key) {
			var item json.RawMessage
			if err := json.Unmarshal([]byte(trimmed), &item); err == nil {
				probe[key] = mustMarshal([]json.RawMessage{item})
				repaired = append(repaired, key)
				continue
			}
			if normalised, changed := normalizeControlCharsInJSONStrings(trimmed); changed {
				if err := json.Unmarshal([]byte(normalised), &item); err == nil {
					probe[key] = mustMarshal([]json.RawMessage{item})
					repaired = append(repaired, key)
					continue
				}
			}
		}
		if topLevelArrayFieldAcceptsSingletonString(key) && trimmed != "" {
			probe[key] = mustMarshal([]string{trimmed})
			repaired = append(repaired, key)
			continue
		}
	}

	if len(repaired) == 0 && !outerNormalised {
		return raw, nil, false
	}
	patched, err := json.Marshal(probe)
	if err != nil {
		return raw, nil, false
	}
	if len(repaired) == 0 {
		// Outer normalisation alone fixed control-char-in-string-
		// field issues; surface that so the caller can log it
		// distinctly.
		return patched, []string{"<outer-normalisation>"}, true
	}
	return patched, repaired, true
}

func repairSelectedStringWrappedArrayFields(raw json.RawMessage, fields ...string) (json.RawMessage, []string, bool) {
	if len(raw) == 0 || len(fields) == 0 {
		return raw, nil, false
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return raw, nil, false
	}
	subset := make(map[string]json.RawMessage, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		if val, ok := probe[field]; ok {
			subset[field] = val
		}
	}
	if len(subset) == 0 {
		return raw, nil, false
	}
	subsetRaw, err := json.Marshal(subset)
	if err != nil {
		return raw, nil, false
	}
	repairedSubset, repairedFields, ok := repairStringWrappedArrayFields(subsetRaw)
	if !ok || len(repairedFields) == 0 {
		return raw, nil, false
	}
	var repairedMap map[string]json.RawMessage
	if err := json.Unmarshal(repairedSubset, &repairedMap); err != nil {
		return raw, nil, false
	}
	allowed := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field != "" {
			allowed[field] = struct{}{}
		}
	}
	// A string-wrapped selected array may contain the rest of the outer
	// document after its closing bracket. repairStringWrappedArrayFields
	// recovers those sibling keys into repairedMap as one lossless object.
	// Do not copy only the originally selected carrier and silently discard
	// recovered schema-owned siblings. Conversely, an unexpected inner key
	// that is absent from the real outer object is ambiguous: abandon the
	// compatibility repair so strict decoding can fail loudly.
	for key, val := range repairedMap {
		if _, ok := allowed[key]; ok {
			continue
		}
		outer, exists := probe[key]
		if !exists || !bytes.Equal(bytes.TrimSpace(outer), bytes.TrimSpace(val)) {
			return raw, nil, false
		}
	}
	repairedSet := make(map[string]struct{}, len(repairedFields))
	for _, field := range repairedFields {
		if field != "<outer-normalisation>" {
			repairedSet[field] = struct{}{}
		}
	}
	var repaired []string
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		val, ok := repairedMap[field]
		if !ok {
			continue
		}
		_, explicitlyRepaired := repairedSet[field]
		_, existedInSelectedSubset := subset[field]
		recoveredSibling := !existedInSelectedSubset
		if !explicitlyRepaired && !recoveredSibling {
			continue
		}
		trimmed := bytes.TrimSpace(val)
		if len(trimmed) == 0 || trimmed[0] != '[' {
			// Selected fields are array-typed by construction. Refuse a
			// partial recovery rather than reintroducing a string carrier.
			return raw, nil, false
		}
		probe[field] = val
		repaired = append(repaired, field)
	}
	if len(repaired) == 0 {
		return raw, nil, false
	}
	patched, err := json.Marshal(probe)
	if err != nil {
		return raw, nil, false
	}
	return patched, repaired, true
}

func repairStringWrappedArrayJSON(trimmed string) (json.RawMessage, bool) {
	for _, candidate := range toolparam.JSONRepairCandidates(trimmed) {
		if candidate == trimmed {
			continue
		}
		var inner []json.RawMessage
		if err := json.Unmarshal([]byte(candidate), &inner); err != nil {
			continue
		}
		return mustMarshal(inner), true
	}
	return nil, false
}

func repairStringWrappedObjectFragmentArray(trimmed string) (json.RawMessage, bool) {
	candidate, changed := insertMissingObjectBracesInArray(trimmed)
	if !changed {
		return nil, false
	}
	candidate, _ = attachTrailingArrayObjectField(candidate, "load_bearing_summary")
	var inner []json.RawMessage
	if err := json.Unmarshal([]byte(candidate), &inner); err != nil {
		return nil, false
	}
	return mustMarshal(inner), true
}

func insertMissingObjectBracesInArray(s string) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "[") {
		return s, false
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	inString := false
	escape := false
	arrayDepth := 0
	objectDepth := 0
	changed := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inString {
			b.WriteByte(ch)
			if escape {
				escape = false
				continue
			}
			if ch == '\\' {
				escape = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
			b.WriteByte(ch)
		case '[':
			arrayDepth++
			b.WriteByte(ch)
		case ']':
			if arrayDepth > 0 {
				arrayDepth--
			}
			b.WriteByte(ch)
		case '{':
			objectDepth++
			b.WriteByte(ch)
		case '}':
			if objectDepth > 0 {
				objectDepth--
			}
			b.WriteByte(ch)
		case ',':
			b.WriteByte(ch)
			if arrayDepth == 1 && objectDepth == 0 {
				j := i + 1
				for j < len(s) && isJSONSpaceByte(s[j]) {
					b.WriteByte(s[j])
					j++
				}
				if j < len(s) && s[j] == '"' {
					key, ok := quotedObjectKeyAt(s, j)
					if ok && stringWrappedArrayObjectStartKey(key) {
						b.WriteByte('{')
						objectDepth++
						changed = true
					}
				}
				i = j - 1
			}
		default:
			b.WriteByte(ch)
		}
	}
	if !changed {
		return s, false
	}
	return b.String(), true
}

func attachTrailingArrayObjectField(s, field string) (string, bool) {
	if strings.TrimSpace(field) == "" {
		return s, false
	}
	needle := `}, "` + field + `":`
	idx := strings.LastIndex(s, needle)
	if idx < 0 {
		return s, false
	}
	tail := strings.TrimSpace(s[idx+len(needle):])
	if !strings.HasSuffix(tail, "}]") {
		return s, false
	}
	return s[:idx] + `, "` + field + `":` + s[idx+len(needle):], true
}

func isJSONSpaceByte(b byte) bool {
	return b == ' ' || b == '\n' || b == '\r' || b == '\t'
}

func quotedObjectKeyAt(s string, start int) (string, bool) {
	if start < 0 || start >= len(s) || s[start] != '"' {
		return "", false
	}
	i := start + 1
	var b strings.Builder
	escape := false
	for ; i < len(s); i++ {
		ch := s[i]
		if escape {
			b.WriteByte(ch)
			escape = false
			continue
		}
		if ch == '\\' {
			escape = true
			continue
		}
		if ch == '"' {
			j := i + 1
			for j < len(s) && isJSONSpaceByte(s[j]) {
				j++
			}
			return b.String(), j < len(s) && s[j] == ':'
		}
		b.WriteByte(ch)
	}
	return "", false
}

func stringWrappedArrayObjectStartKey(key string) bool {
	switch key {
	case "id", "label", "text", "source", "subject", "anchor_kind", "anchor_symbol", "evidence_kind", "scope", "file", "line":
		return true
	default:
		return false
	}
}

func topLevelArrayFieldAcceptsSingletonObject(field string) bool {
	switch field {
	case "blocks",
		"citations",
		"snippets",
		"missing_requested_roles",
		"replace_blocks",
		"add_blocks",
		"replace_citations",
		"append_citations",
		"replace_missing_requested_roles",
		"replace_snippets",
		"diagram_edge_edits",
		"diagram_boundary_replacements":
		return true
	default:
		return false
	}
}

func topLevelArrayFieldContainsAnswerBlocks(field string) bool {
	switch field {
	case "blocks", "replace_blocks", "add_blocks":
		return true
	default:
		return false
	}
}

func topLevelArrayFieldAcceptsSingletonString(field string) bool {
	switch field {
	case "caveats",
		"replace_caveats",
		"unchanged_block_ids",
		"remove_block_ids":
		return true
	default:
		return false
	}
}

// repairStringWrappedObjectFields repairs selected top-level object fields
// that arrived as JSON-encoded strings. Unlike the array repair above this is
// intentionally field-gated: top-level free-text fields may legitimately begin
// with "{" in future schemas, while exact_resolution-style fields are known
// object carriers.
func repairStringWrappedObjectFields(raw json.RawMessage, fields ...string) (json.RawMessage, []string, bool) {
	if len(raw) == 0 || len(fields) == 0 {
		return nil, nil, false
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		normalised, changed := normalizeControlCharsInJSONStrings(string(raw))
		if !changed {
			return raw, nil, false
		}
		if err := json.Unmarshal([]byte(normalised), &probe); err != nil {
			return raw, nil, false
		}
	}

	var repaired []string
	for _, field := range fields {
		if r, ok := repairObjectField(probe, field); ok {
			probe[field] = r
			repaired = append(repaired, field)
		}
	}
	if len(repaired) == 0 {
		return raw, nil, false
	}
	patched, err := json.Marshal(probe)
	if err != nil {
		return raw, nil, false
	}
	return patched, repaired, true
}

func trimRedundantTrailingClosersAfterJSONArray(s string) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "[") {
		return "", false
	}
	end := findMatchingJSONClose(trimmed, 0, '[', ']')
	if end < 0 || end == len(trimmed)-1 {
		return "", false
	}
	suffix := strings.TrimSpace(trimmed[end+1:])
	if suffix == "" {
		return "", false
	}
	for _, r := range suffix {
		if r != ']' && r != '}' {
			return "", false
		}
	}
	return strings.TrimSpace(trimmed[:end+1]), true
}

func trimRedundantTrailingClosersAfterJSONObject(s string) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "{") {
		return "", false
	}
	end := findMatchingJSONClose(trimmed, 0, '{', '}')
	if end < 0 || end == len(trimmed)-1 {
		return "", false
	}
	suffix := strings.TrimSpace(trimmed[end+1:])
	if suffix == "" {
		return "", false
	}
	for _, r := range suffix {
		if r != ']' && r != '}' {
			return "", false
		}
	}
	return strings.TrimSpace(trimmed[:end+1]), true
}

func mergeWholeDocStringifyVariants(probe map[string]json.RawMessage, key, trimmed string) (map[string]json.RawMessage, bool) {
	candidates := []string{
		`{"` + key + `": ` + trimmed + `}`,
		`{"` + key + `": ` + trimmed,
	}
	for _, candidate := range candidates {
		if patched, ok := mergeWholeDocStringify(probe, key, []byte(candidate)); ok {
			return patched, true
		}
	}
	return nil, false
}

// repairNestedAnswerBlockFields detects the same "JSON-encoded string where a
// native JSON array/object is expected" failure mode for structured fields
// inside each block. It repairs block arrays (items, columns, claim_uses,
// edge_anchors, facet_ids), item arrays (items[].cells), and block objects
// (diagram). Mirrors repairBlocksAsString
// conservatively — only known structured fields are patched; everything else
// passes through verbatim so downstream V1-field detection + schema validation
// still fire on whatever else may be wrong.
//
// Returns (raw, [list of repaired paths], true) on at least one
// repair, or (raw, nil, false) when nothing was repaired.
//
// Paths use dotted-bracket notation so the WARN log can name the
// exact site (e.g. blocks[0].items, blocks[2].claim_uses).
func repairNestedAnswerBlockFields(raw json.RawMessage) (json.RawMessage, []string, bool) {
	if len(raw) == 0 {
		return nil, nil, false
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, nil, false
	}
	rawBlocks, ok := probe["blocks"]
	if !ok || len(rawBlocks) == 0 || rawBlocks[0] != '[' {
		return nil, nil, false
	}
	var blocks []json.RawMessage
	if err := json.Unmarshal(rawBlocks, &blocks); err != nil {
		return nil, nil, false
	}
	var paths []string
	repaired := false
	for i, blk := range blocks {
		var blkObj map[string]json.RawMessage
		if err := json.Unmarshal(blk, &blkObj); err != nil {
			continue
		}
		if fields, ok := repairMisplacedDiagramBlockFields(blkObj); ok {
			for _, field := range fields {
				paths = append(paths, fmt.Sprintf("blocks[%d].diagram.%s->blocks[%d].%s", i, field, i, field))
			}
			repaired = true
		}
		for _, field := range answerBlockArrayFieldNames {
			if r, ok := repairBlockArrayField(blkObj, field); ok {
				blkObj[field] = r
				paths = append(paths, fmt.Sprintf("blocks[%d].%s", i, field))
				repaired = true
			}
		}
		for _, field := range answerBlockObjectFieldNames {
			if r, ok := repairObjectField(blkObj, field); ok {
				blkObj[field] = r
				paths = append(paths, fmt.Sprintf("blocks[%d].%s", i, field))
				repaired = true
			}
		}
		if fields, ok := repairAnswerBlockItemScalarFragments(blkObj); ok {
			for _, field := range fields {
				paths = append(paths, fmt.Sprintf("blocks[%d].%s", i, field))
			}
			repaired = true
		}
		if fields, ok := repairMisplacedItemClaimUses(blkObj); ok {
			for _, field := range fields {
				paths = append(paths, fmt.Sprintf("blocks[%d].%s", i, field))
			}
			repaired = true
		}
		if fields, ok := repairAnswerBlockItemArrayFields(blkObj); ok {
			for _, field := range fields {
				paths = append(paths, fmt.Sprintf("blocks[%d].%s", i, field))
			}
			repaired = true
		}
		if fields, ok := repairMisplacedAnswerBlockItemClaimUses(blkObj); ok {
			for _, field := range fields {
				paths = append(paths, fmt.Sprintf("blocks[%d].%s", i, field))
			}
			repaired = true
		}
		if fields, ok := repairAnswerBlockItemTextAliases(blkObj); ok {
			for _, field := range fields {
				paths = append(paths, fmt.Sprintf("blocks[%d].%s", i, field))
			}
			repaired = true
		}
		if fields, ok := repairAnswerBlockAnnotationShape(blkObj); ok {
			for _, field := range fields {
				paths = append(paths, fmt.Sprintf("blocks[%d].%s", i, field))
			}
			repaired = true
		}
		if patched, err := json.Marshal(blkObj); err == nil {
			blocks[i] = patched
		}
	}
	if !repaired {
		return raw, nil, false
	}
	if patchedBlocks, err := json.Marshal(blocks); err == nil {
		probe["blocks"] = patchedBlocks
	}
	out, err := json.Marshal(probe)
	if err != nil {
		return raw, nil, false
	}
	return out, paths, true
}

func repairNestedArraysAsString(raw json.RawMessage) (json.RawMessage, []string, bool) {
	return repairNestedAnswerBlockFields(raw)
}

func repairOrphanAnswerBlockAnnotations(raw json.RawMessage) (json.RawMessage, []string, bool) {
	if len(raw) == 0 {
		return nil, nil, false
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, nil, false
	}
	rawBlocks, ok := probe["blocks"]
	if !ok || len(rawBlocks) == 0 || rawBlocks[0] != '[' {
		return nil, nil, false
	}
	var blocks []json.RawMessage
	if err := json.Unmarshal(rawBlocks, &blocks); err != nil || len(blocks) == 0 {
		return nil, nil, false
	}
	out := make([]json.RawMessage, 0, len(blocks))
	var paths []string
	for i, rawBlock := range blocks {
		var orphan map[string]json.RawMessage
		if err := json.Unmarshal(rawBlock, &orphan); err != nil || !answerBlockObjectIsAnnotationOnlyOrphan(orphan) || len(out) == 0 {
			out = append(out, rawBlock)
			continue
		}
		var target map[string]json.RawMessage
		if err := json.Unmarshal(out[len(out)-1], &target); err != nil || !answerBlockObjectHasIdentity(target) {
			out = append(out, rawBlock)
			continue
		}
		fields, ok := mergeAnswerBlockAnnotationOrphan(target, orphan)
		if !ok || len(fields) == 0 {
			out = append(out, rawBlock)
			continue
		}
		patched, err := json.Marshal(target)
		if err != nil {
			out = append(out, rawBlock)
			continue
		}
		out[len(out)-1] = patched
		for _, field := range fields {
			paths = append(paths, fmt.Sprintf("blocks[%d].%s->blocks[%d].%s", i, field, len(out)-1, field))
		}
	}
	if len(paths) == 0 || len(out) == len(blocks) {
		return raw, nil, false
	}
	patchedBlocks, err := json.Marshal(out)
	if err != nil {
		return raw, nil, false
	}
	probe["blocks"] = patchedBlocks
	patched, err := json.Marshal(probe)
	if err != nil {
		return raw, nil, false
	}
	return patched, paths, true
}

func answerBlockObjectIsAnnotationOnlyOrphan(block map[string]json.RawMessage) bool {
	if len(block) == 0 {
		return false
	}
	if rawNonEmptyJSONString(block["id"]) || rawNonEmptyJSONString(block["kind"]) {
		return false
	}
	found := false
	for field, raw := range block {
		switch field {
		case "claim_uses", "edge_anchors", "facet_ids", "surface_role":
			if len(bytes.TrimSpace(raw)) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
				found = true
			}
		default:
			return false
		}
	}
	return found
}

func answerBlockObjectHasIdentity(block map[string]json.RawMessage) bool {
	return rawNonEmptyJSONString(block["id"]) && rawNonEmptyJSONString(block["kind"])
}

func rawNonEmptyJSONString(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return false
	}
	return strings.TrimSpace(value) != ""
}

func mergeAnswerBlockAnnotationOrphan(target, orphan map[string]json.RawMessage) ([]string, bool) {
	var fields []string
	for _, field := range []string{"claim_uses", "edge_anchors", "facet_ids"} {
		raw, ok := orphan[field]
		if !ok {
			continue
		}
		merged, changed, ok := mergeRawJSONArrayField(target[field], raw)
		if !ok {
			return nil, false
		}
		if changed {
			target[field] = merged
			fields = append(fields, field)
		}
	}
	if raw, ok := orphan["surface_role"]; ok {
		changed, ok := mergeRawJSONStringField(target, "surface_role", raw)
		if !ok {
			return nil, false
		}
		if changed {
			fields = append(fields, "surface_role")
		}
	}
	return fields, true
}

func mergeRawJSONArrayField(existing, incoming json.RawMessage) (json.RawMessage, bool, bool) {
	incoming = bytes.TrimSpace(incoming)
	if len(incoming) == 0 || bytes.Equal(incoming, []byte("null")) {
		return existing, false, true
	}
	var incomingItems []json.RawMessage
	if err := json.Unmarshal(incoming, &incomingItems); err != nil {
		return nil, false, false
	}
	if len(incomingItems) == 0 {
		return existing, false, true
	}
	existing = bytes.TrimSpace(existing)
	if len(existing) == 0 || bytes.Equal(existing, []byte("null")) {
		encoded, err := json.Marshal(incomingItems)
		return encoded, true, err == nil
	}
	var existingItems []json.RawMessage
	if err := json.Unmarshal(existing, &existingItems); err != nil {
		return nil, false, false
	}
	merged := append(append([]json.RawMessage(nil), existingItems...), incomingItems...)
	encoded, err := json.Marshal(merged)
	return encoded, true, err == nil
}

func mergeRawJSONStringField(target map[string]json.RawMessage, field string, incoming json.RawMessage) (bool, bool) {
	incoming = bytes.TrimSpace(incoming)
	if len(incoming) == 0 || bytes.Equal(incoming, []byte("null")) {
		return false, true
	}
	var incomingValue string
	if err := json.Unmarshal(incoming, &incomingValue); err != nil {
		return false, false
	}
	incomingValue = strings.TrimSpace(incomingValue)
	if incomingValue == "" {
		return false, true
	}
	existing, ok := target[field]
	existing = bytes.TrimSpace(existing)
	if !ok || len(existing) == 0 || bytes.Equal(existing, []byte("null")) {
		target[field] = mustMarshal(incomingValue)
		return true, true
	}
	var existingValue string
	if err := json.Unmarshal(existing, &existingValue); err != nil {
		return false, false
	}
	if strings.TrimSpace(existingValue) != incomingValue {
		return false, false
	}
	return false, true
}

// mergeWholeDocStringify is the Path B helper for
// repairStringWrappedArrayFields. It parses `wrapped` (a candidate
// `{"<key>": <trimmed>}` byte slice that, on success, supplies the
// array at `key` along with any sibling top-level fields that the
// LLM crammed inside the stringified blob), then merges the result
// back into the outer probe so the patch payload retains every
// originally-emitted top-level key.
//
// Returns (patched, true) when wrapped parses to a JSON object
// whose `key` field is a real array; (nil, false) otherwise. The
// merge rule: wrapped's keys win for `key` AND for any sibling key
// the outer probe did not already define; the outer probe wins on
// conflict for every other key (so non-target fields are not
// silently overridden by malformed inner content).
func mergeWholeDocStringify(probe map[string]json.RawMessage, key string, wrapped []byte) (map[string]json.RawMessage, bool) {
	var fullDoc map[string]json.RawMessage
	if err := json.Unmarshal(wrapped, &fullDoc); err != nil {
		return nil, false
	}
	rawArr, ok := fullDoc[key]
	if !ok || len(rawArr) == 0 || rawArr[0] != '[' {
		return nil, false
	}
	merged := make(map[string]json.RawMessage, len(probe)+len(fullDoc))
	for k, v := range probe {
		merged[k] = v
	}
	merged[key] = rawArr
	for k, v := range fullDoc {
		if k == key {
			continue
		}
		if _, exists := merged[k]; !exists {
			merged[k] = v
		}
	}
	return merged, true
}

// repairNestedArraysInPatch applies the same block nested-field repair that
// repairNestedAnswerBlockFields does for the full emit, but operates on the
// patch tool's `replace_blocks` AND `add_blocks` arrays (the emit's `blocks`
// is the singular equivalent).
func repairNestedArraysInPatch(raw json.RawMessage) (json.RawMessage, []string, bool) {
	if len(raw) == 0 {
		return nil, nil, false
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, nil, false
	}
	var paths []string
	repairedAny := false
	for _, topField := range []string{"replace_blocks", "add_blocks"} {
		rawList, ok := probe[topField]
		if !ok || len(rawList) == 0 || rawList[0] != '[' {
			continue
		}
		var blocks []json.RawMessage
		if err := json.Unmarshal(rawList, &blocks); err != nil {
			continue
		}
		listChanged := false
		for i, blk := range blocks {
			var blkObj map[string]json.RawMessage
			if err := json.Unmarshal(blk, &blkObj); err != nil {
				continue
			}
			blockChanged := false
			if fields, ok := repairMisplacedDiagramBlockFields(blkObj); ok {
				for _, field := range fields {
					paths = append(paths, fmt.Sprintf("%s[%d].diagram.%s->%s[%d].%s", topField, i, field, topField, i, field))
				}
				blockChanged = true
			}
			for _, field := range answerBlockArrayFieldNames {
				if r, ok := repairBlockArrayField(blkObj, field); ok {
					blkObj[field] = r
					paths = append(paths, fmt.Sprintf("%s[%d].%s", topField, i, field))
					blockChanged = true
				}
			}
			for _, field := range answerBlockObjectFieldNames {
				if r, ok := repairObjectField(blkObj, field); ok {
					blkObj[field] = r
					paths = append(paths, fmt.Sprintf("%s[%d].%s", topField, i, field))
					blockChanged = true
				}
			}
			if fields, ok := repairAnswerBlockItemScalarFragments(blkObj); ok {
				for _, field := range fields {
					paths = append(paths, fmt.Sprintf("%s[%d].%s", topField, i, field))
				}
				blockChanged = true
			}
			if fields, ok := repairMisplacedItemClaimUses(blkObj); ok {
				for _, field := range fields {
					paths = append(paths, fmt.Sprintf("%s[%d].%s", topField, i, field))
				}
				blockChanged = true
			}
			if fields, ok := repairAnswerBlockItemArrayFields(blkObj); ok {
				for _, field := range fields {
					paths = append(paths, fmt.Sprintf("%s[%d].%s", topField, i, field))
				}
				blockChanged = true
			}
			if fields, ok := repairAnswerBlockItemTextAliases(blkObj); ok {
				for _, field := range fields {
					paths = append(paths, fmt.Sprintf("%s[%d].%s", topField, i, field))
				}
				blockChanged = true
			}
			if fields, ok := repairAnswerBlockAnnotationShape(blkObj); ok {
				for _, field := range fields {
					paths = append(paths, fmt.Sprintf("%s[%d].%s", topField, i, field))
				}
				blockChanged = true
			}
			if blockChanged {
				if patched, err := json.Marshal(blkObj); err == nil {
					blocks[i] = patched
					listChanged = true
				}
			}
		}
		if listChanged {
			if patched, err := json.Marshal(blocks); err == nil {
				probe[topField] = patched
				repairedAny = true
			}
		}
	}
	if !repairedAny {
		return raw, nil, false
	}
	out, err := json.Marshal(probe)
	if err != nil {
		return raw, nil, false
	}
	return out, paths, true
}

var answerBlockArrayFieldNames = []string{"items", "columns", "claim_uses", "edge_anchors", "participant_boundaries", "relation_claims", "facet_ids"}
var answerBlockObjectFieldNames = []string{"diagram"}
var answerBlockFieldsAllowedFromDiagram = []string{"claim_uses", "edge_anchors", "participant_boundaries", "requested_relation_scope", "facet_ids", "surface_role"}

// repairMisplacedItemClaimUses hoists item-level claim_use(s) that local
// models sometimes emit despite the schema's block-level-only contract. This
// is a structural relocation: claim annotations are not interpreted here, only
// moved to the block's claim_uses[] pool before the normal annotation-shape
// repair canonicalizes aliases such as claimForm/facetId.
func repairMisplacedItemClaimUses(blkObj map[string]json.RawMessage) ([]string, bool) {
	if len(blkObj) == 0 {
		return nil, false
	}
	rawItems, ok := blkObj["items"]
	rawItems = bytes.TrimSpace(rawItems)
	if !ok || len(rawItems) == 0 || rawItems[0] != '[' {
		return nil, false
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(rawItems, &items); err != nil || len(items) == 0 {
		return nil, false
	}
	existing, ok := decodeClaimUseArrayRaw(blkObj["claim_uses"])
	if !ok {
		return nil, false
	}
	seen := make(map[string]bool, len(existing))
	for _, raw := range existing {
		seen[canonicalRawObjectKey(raw)] = true
	}
	changed := false
	for i := range items {
		for _, field := range []string{"claim_uses", "claim_use"} {
			raw, exists := items[i][field]
			if !exists {
				continue
			}
			claims, parsed := decodeItemClaimUseRaw(raw)
			if !parsed {
				continue
			}
			for _, claim := range claims {
				key := canonicalRawObjectKey(claim)
				if seen[key] {
					continue
				}
				seen[key] = true
				existing = append(existing, claim)
			}
			delete(items[i], field)
			changed = true
		}
	}
	if !changed {
		return nil, false
	}
	blkObj["items"] = mustMarshal(items)
	blkObj["claim_uses"] = mustMarshal(existing)
	return []string{"items[].claim_use(s)->claim_uses"}, true
}

func repairAnswerBlockItemArrayFields(blkObj map[string]json.RawMessage) ([]string, bool) {
	if len(blkObj) == 0 {
		return nil, false
	}
	rawItems, ok := blkObj["items"]
	rawItems = bytes.TrimSpace(rawItems)
	if !ok || len(rawItems) == 0 || rawItems[0] != '[' {
		return nil, false
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(rawItems, &items); err != nil || len(items) == 0 {
		return nil, false
	}
	var paths []string
	changed := false
	for i := range items {
		for _, field := range []string{"cells", "citation_refs"} {
			if r, ok := repairBlockArrayField(items[i], field); ok {
				items[i][field] = r
				paths = append(paths, fmt.Sprintf("items[%d].%s", i, field))
				changed = true
			}
		}
	}
	if !changed {
		return nil, false
	}
	blkObj["items"] = mustMarshal(items)
	return paths, true
}

var answerBlockItemKnownFieldNames = map[string]bool{
	"id":             true,
	"label":          true,
	"text":           true,
	"cells":          true,
	"candidate_role": true,
	"citation_ref":   true,
	"citation_refs":  true,
}

var answerBlockItemTextAliasForbiddenFieldNames = map[string]bool{
	"claim_form":  true,
	"facet_id":    true,
	"evidence_id": true,
}

// repairMisplacedAnswerBlockItemClaimUses repairs one narrow, lossless local-
// model carrier mistake: claim annotation fields were emitted inside an item
// instead of the parent block's claim_uses[] lane. The exact typed values move
// to the parent; they are never converted into visible text. If the item then
// has no visible/citation carrier and the block already has complete prose, the
// empty shell is dropped so enums such as "call_edge" cannot render as list
// rows. If no visible block text can preserve the answer, the malformed item is
// left untouched so strict decoding/retry remains fail-loud.
func repairMisplacedAnswerBlockItemClaimUses(blkObj map[string]json.RawMessage) ([]string, bool) {
	if len(blkObj) == 0 {
		return nil, false
	}
	rawItems := bytes.TrimSpace(blkObj["items"])
	if len(rawItems) == 0 || rawItems[0] != '[' {
		return nil, false
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(rawItems, &items); err != nil || len(items) == 0 {
		return nil, false
	}
	var claims []map[string]json.RawMessage
	if rawClaims := bytes.TrimSpace(blkObj["claim_uses"]); len(rawClaims) > 0 {
		if err := json.Unmarshal(rawClaims, &claims); err != nil {
			return nil, false
		}
	}
	seen := make(map[string]bool, len(claims))
	for _, claim := range claims {
		seen[canonicalRawObjectKey(mustMarshal(claim))] = true
	}
	hasBlockText := jsonStringFieldNonEmpty(blkObj["text"])
	kept := make([]map[string]json.RawMessage, 0, len(items))
	var paths []string
	changed := false
	for i, item := range items {
		claimText, ok := jsonStringFieldValue(item["claim_form"])
		claimForm := types.ClaimForm(strings.TrimSpace(claimText))
		if !ok || !claimForm.IsValid() {
			kept = append(kept, item)
			continue
		}
		remaining := make(map[string]json.RawMessage, len(item))
		for key, value := range item {
			remaining[key] = value
		}
		claim := map[string]json.RawMessage{"claim_form": mustMarshal(string(claimForm))}
		delete(remaining, "claim_form")
		for _, field := range []string{"facet_id", "evidence_id"} {
			if value, exists := remaining[field]; exists {
				if text, valid := jsonStringFieldValue(value); valid && strings.TrimSpace(text) != "" {
					claim[field] = mustMarshal(strings.TrimSpace(text))
					delete(remaining, field)
				}
			}
		}
		if !answerBlockItemRawHasRenderableCarrier(remaining) && !hasBlockText {
			// Moving the metadata would leave a content-less list row with no
			// sibling prose to preserve the answer. Keep the malformed shape so
			// the strict decoder can request a targeted retry.
			kept = append(kept, item)
			continue
		}
		key := canonicalRawObjectKey(mustMarshal(claim))
		if !seen[key] {
			claims = append(claims, claim)
			seen[key] = true
		}
		paths = append(paths, fmt.Sprintf("items[%d].claim_form->claim_uses", i))
		if answerBlockItemRawHasRenderableCarrier(remaining) {
			kept = append(kept, remaining)
		} else {
			paths = append(paths, fmt.Sprintf("items[%d].empty_metadata_shell->dropped", i))
		}
		changed = true
	}
	if !changed {
		return nil, false
	}
	blkObj["items"] = mustMarshal(kept)
	blkObj["claim_uses"] = mustMarshal(claims)
	return paths, true
}

func answerBlockItemRawHasRenderableCarrier(item map[string]json.RawMessage) bool {
	if len(item) == 0 {
		return false
	}
	if jsonStringFieldNonEmpty(item["label"]) || jsonStringFieldNonEmpty(item["text"]) ||
		jsonStringArrayFieldNonEmpty(item["cells"]) {
		return true
	}
	// ID-only shells are not visible. citation_ref, however, is a valid
	// scalar/decision citation anchor even when no item prose is rendered.
	_, hasCitation := item["citation_ref"]
	_, hasCitations := item["citation_refs"]
	return hasCitation || hasCitations
}

// repairAnswerBlockItemTextAliases preserves user-visible item prose when a
// local model emits exactly one schema-unknown string field on an item that has
// no text/cells carrier. The field name itself is intentionally not interpreted:
// the safe structural signal is "one non-empty string payload would otherwise
// be quarantined and the row would render empty".
func repairAnswerBlockItemTextAliases(blkObj map[string]json.RawMessage) ([]string, bool) {
	if len(blkObj) == 0 {
		return nil, false
	}
	rawItems, ok := blkObj["items"]
	rawItems = bytes.TrimSpace(rawItems)
	if !ok || len(rawItems) == 0 || rawItems[0] != '[' {
		return nil, false
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(rawItems, &items); err != nil || len(items) == 0 {
		return nil, false
	}
	var paths []string
	changed := false
	for i := range items {
		if jsonStringFieldNonEmpty(items[i]["text"]) || jsonStringArrayFieldNonEmpty(items[i]["cells"]) {
			continue
		}
		aliasField := ""
		aliasText := ""
		ambiguous := false
		for field, raw := range items[i] {
			if answerBlockItemKnownFieldNames[field] {
				continue
			}
			if answerBlockItemTextAliasForbiddenFieldNames[field] {
				continue
			}
			text, ok := jsonStringFieldValue(raw)
			if !ok || strings.TrimSpace(text) == "" {
				continue
			}
			if aliasField != "" {
				ambiguous = true
				break
			}
			aliasField = field
			aliasText = strings.TrimSpace(text)
		}
		if aliasField == "" || ambiguous {
			continue
		}
		items[i]["text"] = mustMarshal(aliasText)
		delete(items[i], aliasField)
		paths = append(paths, fmt.Sprintf("items[%d].%s->text", i, aliasField))
		changed = true
	}
	if !changed {
		return nil, false
	}
	blkObj["items"] = mustMarshal(items)
	return paths, true
}

// repairAnswerBlockItemScalarFragments handles a narrow local-model
// corruption mode inside block.items[]:
//   - a complete item object is JSON-encoded as a string; or
//   - a display-rich block already has block.text OR display-rich
//     item objects, and the items[] array contains stray scalar
//     fragments around at least one valid object.
//
// The first case is lossless. The second case is intentionally gated:
// visible answer content must already be preserved by block.text or
// by kept item object(s), and any scalar being discarded must look like
// structural JSON/citation sidecar noise rather than standalone prose.
// This accepts local-model stream fragments without letting the system
// silently delete user-visible answer text.
func repairAnswerBlockItemScalarFragments(blkObj map[string]json.RawMessage) ([]string, bool) {
	if len(blkObj) == 0 {
		return nil, false
	}
	rawItems, ok := blkObj["items"]
	rawItems = bytes.TrimSpace(rawItems)
	if !ok || len(rawItems) == 0 || rawItems[0] != '[' {
		return nil, false
	}
	var rawList []json.RawMessage
	if err := json.Unmarshal(rawItems, &rawList); err != nil || len(rawList) == 0 {
		return nil, false
	}
	hasVisibleText := jsonStringFieldNonEmpty(blkObj["text"])
	kept := make([]json.RawMessage, 0, len(rawList))
	changed := false
	invalidScalar := false
	nonIgnorableScalar := false
	for _, raw := range rawList {
		trimmedRaw := bytes.TrimSpace(raw)
		if len(trimmedRaw) == 0 || bytes.Equal(trimmedRaw, []byte("null")) {
			invalidScalar = true
			changed = true
			continue
		}
		switch trimmedRaw[0] {
		case '{':
			kept = append(kept, trimmedRaw)
		case '"':
			var encoded string
			if err := json.Unmarshal(trimmedRaw, &encoded); err != nil {
				return nil, false
			}
			inner := strings.TrimSpace(encoded)
			if strings.HasPrefix(inner, "{") {
				var item json.RawMessage
				if err := json.Unmarshal([]byte(inner), &item); err == nil {
					kept = append(kept, item)
					changed = true
					continue
				}
				if normalised, normChanged := normalizeControlCharsInJSONStrings(inner); normChanged {
					if err := json.Unmarshal([]byte(normalised), &item); err == nil {
						kept = append(kept, item)
						changed = true
						continue
					}
				}
			}
			invalidScalar = true
			if !isIgnorableAnswerItemScalarFragment(inner) {
				nonIgnorableScalar = true
			}
			changed = true
		default:
			invalidScalar = true
			nonIgnorableScalar = true
			changed = true
		}
	}
	if !changed || len(kept) == 0 {
		return nil, false
	}
	if invalidScalar && !hasVisibleText {
		if nonIgnorableScalar || !answerBlockItemObjectsPreserveVisibleDisplay(kept) {
			return nil, false
		}
	}
	blkObj["items"] = mustMarshal(kept)
	return []string{"items[] scalar fragments"}, true
}

func answerBlockItemObjectsPreserveVisibleDisplay(items []json.RawMessage) bool {
	for _, raw := range items {
		var item map[string]json.RawMessage
		if err := json.Unmarshal(raw, &item); err != nil {
			continue
		}
		if jsonStringFieldNonEmpty(item["text"]) || jsonStringFieldNonEmpty(item["label"]) || jsonStringArrayFieldNonEmpty(item["cells"]) {
			return true
		}
	}
	return false
}

func isIgnorableAnswerItemScalarFragment(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	if isJSONPunctuationOnlyFragment(s) {
		return true
	}
	normalized := strings.ToLower(s)
	for _, old := range []string{"\"", "'", "{", "}", "[", "]", ",", " ", "\t", "\r", "\n"} {
		normalized = strings.ReplaceAll(normalized, old, "")
	}
	normalized = strings.TrimSpace(normalized)
	if strings.HasPrefix(normalized, "citation_ref:") || strings.HasPrefix(normalized, "citation_ref=") {
		rest := normalized[len("citation_ref:"):]
		if strings.HasPrefix(normalized, "citation_ref=") {
			rest = normalized[len("citation_ref="):]
		}
		if rest == "" {
			return true
		}
		if rest[0] == '-' || rest[0] == '+' {
			rest = rest[1:]
		}
		if rest == "" {
			return false
		}
		for _, r := range rest {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	return false
}

func isJSONPunctuationOnlyFragment(s string) bool {
	for _, r := range s {
		switch r {
		case ' ', '\t', '\r', '\n', '{', '}', '[', ']', '(', ')', ',', ':', ';', '"', '\'', '\\':
			continue
		default:
			return false
		}
	}
	return true
}

func jsonStringFieldNonEmpty(raw json.RawMessage) bool {
	text, ok := jsonStringFieldValue(raw)
	return ok && strings.TrimSpace(text) != ""
}

func jsonStringFieldValue(raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

func jsonStringArrayFieldNonEmpty(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '[' {
		return false
	}
	var cells []string
	if err := json.Unmarshal(raw, &cells); err != nil {
		return false
	}
	for _, cell := range cells {
		if strings.TrimSpace(cell) != "" {
			return true
		}
	}
	return false
}

func decodeClaimUseArrayRaw(raw json.RawMessage) ([]json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, true
	}
	if raw[0] == '"' {
		if repaired, ok := repairBlockArrayField(map[string]json.RawMessage{"claim_uses": raw}, "claim_uses"); ok {
			raw = repaired
		}
	}
	if len(raw) == 0 || raw[0] != '[' {
		return nil, false
	}
	var out []json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, false
	}
	return out, true
}

func decodeItemClaimUseRaw(raw json.RawMessage) ([]json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, false
	}
	if raw[0] == '"' {
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err != nil {
			return nil, false
		}
		raw = json.RawMessage(strings.TrimSpace(encoded))
	}
	switch raw[0] {
	case '[':
		var out []json.RawMessage
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, false
		}
		return out, true
	case '{':
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(raw, &probe); err != nil {
			return nil, false
		}
		return []json.RawMessage{mustMarshal(probe)}, true
	default:
		return nil, false
	}
}

func canonicalRawObjectKey(raw json.RawMessage) string {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		if b, marshalErr := json.Marshal(obj); marshalErr == nil {
			return string(b)
		}
	}
	return string(bytes.TrimSpace(raw))
}

// repairMisplacedDiagramBlockFields moves known block-level annotation fields
// that a local model placed inside the sibling diagram object back onto the
// block. This is a structural relocation only: the exact JSON value is
// preserved, conflicts are left untouched for the strict decoder, and shape
// validation still runs after the move.
func repairMisplacedDiagramBlockFields(blkObj map[string]json.RawMessage) ([]string, bool) {
	if len(blkObj) == 0 {
		return nil, false
	}
	rawDiagram, ok := blkObj["diagram"]
	rawDiagram = bytes.TrimSpace(rawDiagram)
	if !ok || len(rawDiagram) == 0 || rawDiagram[0] != '{' {
		return nil, false
	}
	var diagram map[string]json.RawMessage
	if err := json.Unmarshal(rawDiagram, &diagram); err != nil || len(diagram) == 0 {
		return nil, false
	}
	var moved []string
	for _, field := range answerBlockFieldsAllowedFromDiagram {
		rawField, ok := diagram[field]
		if !ok || len(rawField) == 0 {
			continue
		}
		if existing, exists := blkObj[field]; exists {
			if bytes.Equal(bytes.TrimSpace(existing), bytes.TrimSpace(rawField)) {
				delete(diagram, field)
				moved = append(moved, field)
			}
			continue
		}
		if !misplacedDiagramFieldShapeOK(field, rawField) {
			continue
		}
		blkObj[field] = rawField
		delete(diagram, field)
		moved = append(moved, field)
	}
	if len(moved) == 0 {
		return nil, false
	}
	blkObj["diagram"] = mustMarshal(diagram)
	return moved, true
}

func misplacedDiagramFieldShapeOK(field string, raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return false
	}
	switch field {
	case "claim_uses", "edge_anchors", "participant_boundaries", "facet_ids":
		return raw[0] == '[' || raw[0] == '"' ||
			(raw[0] == '{' && answerBlockArrayFieldAcceptsSingletonObject(field))
	case "surface_role", "requested_relation_scope":
		return raw[0] == '"'
	default:
		return false
	}
}

// repairBlockArrayField detects uniquely recoverable array-shape
// mistakes at obj[field] and returns the re-encoded array RawMessage:
// JSON-encoded arrays, JSON-encoded singleton objects for object-array
// fields, raw singleton objects for object-array fields, and raw singleton
// strings for string-array fields. Conservative: any ambiguous shape is left
// untouched so the regular validator surfaces the real schema violation.
func repairBlockArrayField(obj map[string]json.RawMessage, field string) (json.RawMessage, bool) {
	rawField, ok := obj[field]
	rawField = bytes.TrimSpace(rawField)
	if !ok || len(rawField) == 0 {
		return nil, false
	}
	switch rawField[0] {
	case '[':
		return nil, false
	case '{':
		if answerBlockArrayFieldAcceptsSingletonObject(field) {
			var item json.RawMessage
			if err := json.Unmarshal(rawField, &item); err == nil {
				return mustMarshal([]json.RawMessage{item}), true
			}
		}
		return nil, false
	case '"':
		var encoded string
		if err := json.Unmarshal(rawField, &encoded); err != nil {
			return nil, false
		}
		trimmed := strings.TrimSpace(encoded)
		if strings.HasPrefix(trimmed, "[") {
			var inner []json.RawMessage
			if err := json.Unmarshal([]byte(trimmed), &inner); err == nil {
				return mustMarshal(inner), true
			}
			if trimmedArray, ok := trimRedundantTrailingClosersAfterJSONArray(trimmed); ok {
				if err := json.Unmarshal([]byte(trimmedArray), &inner); err == nil {
					return mustMarshal(inner), true
				}
			}
			if normalised, changed := normalizeControlCharsInJSONStrings(trimmed); changed {
				if err := json.Unmarshal([]byte(normalised), &inner); err == nil {
					return mustMarshal(inner), true
				}
				if trimmedArray, ok := trimRedundantTrailingClosersAfterJSONArray(normalised); ok {
					if err := json.Unmarshal([]byte(trimmedArray), &inner); err == nil {
						return mustMarshal(inner), true
					}
				}
			}
		}
		if strings.HasPrefix(trimmed, "{") && answerBlockArrayFieldAcceptsSingletonObject(field) {
			var item json.RawMessage
			if err := json.Unmarshal([]byte(trimmed), &item); err == nil {
				return mustMarshal([]json.RawMessage{item}), true
			}
			if normalised, changed := normalizeControlCharsInJSONStrings(trimmed); changed {
				if err := json.Unmarshal([]byte(normalised), &item); err == nil {
					return mustMarshal([]json.RawMessage{item}), true
				}
			}
		}
		if answerBlockArrayFieldAcceptsSingletonString(field) && trimmed != "" {
			return mustMarshal([]string{trimmed}), true
		}
		return nil, false
	default:
		return nil, false
	}
}

func answerBlockArrayFieldAcceptsSingletonObject(field string) bool {
	switch field {
	case "items", "claim_uses", "edge_anchors", "relation_claims":
		return true
	default:
		return false
	}
}

func answerBlockArrayFieldAcceptsSingletonString(field string) bool {
	switch field {
	case "columns", "facet_ids":
		return true
	default:
		return false
	}
}

// repairObjectField is the object-shaped sibling of repairBlockArrayField. It
// is shared by top-level exact_resolution repair and block-level diagram
// repair. Only a successfully parsed JSON object is accepted.
func repairObjectField(obj map[string]json.RawMessage, field string) (json.RawMessage, bool) {
	rawField, ok := obj[field]
	if !ok || len(rawField) == 0 {
		return nil, false
	}
	if rawField[0] != '"' {
		return nil, false
	}
	var encoded string
	if err := json.Unmarshal(rawField, &encoded); err != nil {
		return nil, false
	}
	trimmed := strings.TrimSpace(encoded)
	if !strings.HasPrefix(trimmed, "{") {
		return nil, false
	}
	var inner map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &inner); err == nil {
		return mustMarshal(inner), true
	}
	if trimmedObject, ok := trimRedundantTrailingClosersAfterJSONObject(trimmed); ok {
		if err := json.Unmarshal([]byte(trimmedObject), &inner); err == nil {
			return mustMarshal(inner), true
		}
	}
	if normalised, changed := normalizeControlCharsInJSONStrings(trimmed); changed {
		if err := json.Unmarshal([]byte(normalised), &inner); err == nil {
			return mustMarshal(inner), true
		}
		if trimmedObject, ok := trimRedundantTrailingClosersAfterJSONObject(normalised); ok {
			if err := json.Unmarshal([]byte(trimmedObject), &inner); err == nil {
				return mustMarshal(inner), true
			}
		}
	}
	return nil, false
}

// summarizeV2Blocks builds a short " (kinds=summary,ordered_list,…)"
// snippet for the tool result Summary. Helps operators eyeball the
// shape of the V2 emit without reading the full doc.
func summarizeV2Blocks(blocks []types.AnswerBlock) string {
	if len(blocks) == 0 {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		parts = append(parts, string(b.Kind))
	}
	return " (kinds=" + strings.Join(parts, ",") + ")"
}

// answerDocumentV2MisplacedHints lists field-name patterns
// historically seen as `unknown field` strict-decode rejects in
// V2 emit calls — typically caused by the LLM placing a sibling
// field inside a nested object whose description grew large
// enough to look like a "metadata bag". The remap rewrites the
// strict-decode error to surface the correct paths so the next
// retry sees concrete relocation guidance instead of a bare
// field-name reject.
//
// Provenance:
//   - citation_ref → claim_use / claim_uses: u3a-1 forensic
//     2026-05-04 (7 retry iters before recovery). Phase 3-C3
//     added from_node/to_node to claim_use; LLMs increasingly
//     guessed citation_ref into the same nested object.
//
// Adding new entries: confirm via grep + real-eval log that the
// LLM mistake is recurring (not a one-off), then add the pattern
// here and a regression test.
var answerDocumentV2MisplacedHints = []MisplacedFieldHint{
	{
		Field:          "citation_ref",
		ContainerNames: []string{"claim_uses"},
		CorrectPaths: []string{
			"items[i].citation_ref (anchor scalar / decision blocks via a one-element items=[{citation_ref:N}])",
		},
	},
	{
		Field:          "facet_ids",
		ContainerNames: []string{"claim_uses"},
		CorrectPaths: []string{
			"blocks[i].facet_ids (plural, block-level coverage list)",
			"blocks[i].claim_uses[j].facet_id (singular, block-level claim annotation)",
		},
	},
	// V1 carrier residue: scalar blocks used to carry value{literal,
	// citation_ref}, decision blocks used to carry boolean{decision,
	// rationale, citation_ref}. V2 carrier puts the literal / verdict
	// in block.text and the citation on a one-element items[].
	// LLMs trained on the old shape may still emit value / boolean
	// at block top level; the remap directs them to the V2 location.
	{
		Field:          "value",
		ContainerNames: []string{"block (top-level)"},
		CorrectPaths: []string{
			"blocks[i].text (put the literal here directly, e.g. text=\"42\")",
			"blocks[i].items=[{id:\"v\", citation_ref: N}] (anchor citation here)",
		},
	},
	{
		Field:          "boolean",
		ContainerNames: []string{"block (top-level)"},
		CorrectPaths: []string{
			"blocks[i].text (put the verdict + rationale here directly, e.g. text=\"yes — the function returns ...\")",
			"blocks[i].items=[{id:\"d\", citation_ref: N}] (anchor citation here)",
		},
	},
	{
		Field:          "literal",
		ContainerNames: []string{"value (the value field is rejected; this targets the nested literal)"},
		CorrectPaths: []string{
			"blocks[i].text (the literal goes directly in block.text on a scalar block)",
		},
	},
	{
		Field:          "decision",
		ContainerNames: []string{"boolean (the boolean field is rejected; this targets the nested decision)"},
		CorrectPaths: []string{
			"blocks[i].text (the verdict and rationale go directly in block.text on a decision block)",
		},
	},
	{
		Field:          "rationale",
		ContainerNames: []string{"boolean (the boolean field is rejected; this targets the nested rationale)"},
		CorrectPaths: []string{
			"blocks[i].text (the verdict and rationale go directly in block.text on a decision block)",
		},
	},
	// Phase 1-B source-fix follow-on (2026-05-04): from_node /
	// to_node previously lived inside RenderedClaimUse and were
	// removed for source-level information-density reduction.
	// LLMs trained on the old shape may still place them inside
	// claim_use; remap to the new edge_anchors[] location.
	{
		Field:          "from_node",
		ContainerNames: []string{"claim_uses"},
		CorrectPaths: []string{
			"blocks[i].edge_anchors[j].from_node",
		},
	},
	{
		Field:          "to_node",
		ContainerNames: []string{"claim_uses"},
		CorrectPaths: []string{
			"blocks[i].edge_anchors[j].to_node",
		},
	},
	// G3 (post_v2_runtime_gap_remediation, 2026-05-04). relation_kind
	// is typed-only on EdgeAnchor; LLMs that have not yet learned the
	// new schema may misplace it inside claim_use (alongside its
	// neighbour fields from_node / to_node).
	{
		Field:          "relation_kind",
		ContainerNames: []string{"claim_uses"},
		CorrectPaths: []string{
			"blocks[i].edge_anchors[j].relation_kind",
		},
	},
}

// enrichCitationsWithEnclosingFunction populates each Citation's
// EnclosingFunction field by looking up the cite's (File, Line) in
// the repo graph's per-file Symbol table. The graph is fetched from
// MutableState.SearchGraph (set once per Run by the explorer's
// pre-scan). Only ScopeLine / ScopeLineRange / ScopeSection citations
// trigger the lookup — File / Crossfile / Negative citations carry
// their own context fields and do not need a per-line enrichment.
//
// Idempotent on EnclosingFunction already populated. Returns the
// input slice mutated in place (caller still receives the slice
// header for assignment readability). Graceful degradation: any
// missing graph / file / symbol bracket leaves the field empty —
// the renderer treats empty as "no enclosing function known" and
// emits the cite without the (in `<fn>`) suffix.
func enrichCitationsWithEnclosingFunction(citations []types.Citation, ctx *types.BusContext) []types.Citation {
	if len(citations) == 0 || ctx == nil || ctx.Mutable == nil {
		return citations
	}
	rawGraph := ctx.Mutable.SearchGraph()
	if rawGraph == nil {
		return citations
	}
	graph, ok := rawGraph.(*repotypes.Graph)
	if !ok || graph == nil {
		return citations
	}
	for i := range citations {
		c := &citations[i]
		if c.EnclosingFunction != "" {
			continue
		}
		switch c.Scope {
		case types.ScopeFile, types.ScopeCrossfile, types.ScopeNegative:
			continue
		}
		if c.File == "" || c.Line <= 0 {
			continue
		}
		fi, ok := graph.FileIndex[c.File]
		if !ok || fi == nil {
			continue
		}
		c.EnclosingFunction = lookupEnclosingFunction(fi.Symbols, c.Line)
	}
	return citations
}

// lookupEnclosingFunction walks the file's Symbols and returns the
// callable identifier whose body brackets the given line. Prefers
// the smallest enclosing range (innermost function for nested
// callables), and formats methods as `Receiver.Name` so the cite
// reader sees the type-qualified handle.
//
// Empty when no callable Symbol brackets the line — module-level
// declarations, imports, comments, struct-literal lines outside
// any function. Language-agnostic: relies on Symbol.Kind values
// the per-language extractor populates ("function" / "method" are
// the universal kinds; other languages map their concept onto these
// in the repomap layer).
func lookupEnclosingFunction(symbols []repotypes.Symbol, line int) string {
	if line <= 0 {
		return ""
	}
	bestStart := 0
	var best string
	for _, sym := range symbols {
		if sym.Kind != "function" && sym.Kind != "method" {
			continue
		}
		if sym.Line <= 0 || sym.EndLine <= 0 {
			continue
		}
		if sym.Line > line || sym.EndLine < line {
			continue
		}
		if sym.Line <= bestStart && best != "" {
			continue
		}
		bestStart = sym.Line
		if sym.Receiver != "" {
			best = sym.Receiver + "." + sym.Name
		} else {
			best = sym.Name
		}
	}
	return best
}

// answerDocPriorDraftSnapshot reports the block count and source slot of
// the most recent recoverable structured draft, mirroring the evaluator's
// patch-base probe order (accepted document, previous emit JSON, last
// rejected draft). Advisory metadata only — never a gate input.
func answerDocPriorDraftSnapshot(ctx *types.BusContext) (int, string) {
	if ctx == nil || ctx.Mutable == nil {
		return 0, ""
	}
	if doc := ctx.Mutable.AnswerDocumentV2(); doc != nil && len(doc.Blocks) > 0 {
		return len(doc.Blocks), "accepted_document"
	}
	if rs := ctx.Mutable.RetryState(); rs != nil && len(rs.PrevEmitJSON) > 0 {
		var doc types.AnswerDocumentV2
		if err := json.Unmarshal(rs.PrevEmitJSON, &doc); err == nil && len(doc.Blocks) > 0 {
			return len(doc.Blocks), "previous_emit"
		}
	}
	if doc := ctx.Mutable.LastRejectedAnswerDocumentV2(); doc != nil && len(doc.Blocks) > 0 {
		return len(doc.Blocks), "last_rejected_draft"
	}
	return 0, ""
}

// normalizeInvertedCitationLineRanges swaps citations whose line_end
// sits above line (F3-3): the swapped range covers the identical line
// set — a pure transposition with no semantic change — where the
// inverted form previously rendered as a silent single-line anchor.
// Pool membership is never touched (the non-softenable citation floor
// counts the pool, not the ranges).
func normalizeInvertedCitationLineRanges(doc *types.AnswerDocumentV2) int {
	if doc == nil {
		return 0
	}
	fixed := 0
	for i := range doc.Citations {
		c := &doc.Citations[i]
		if c.LineEnd > 0 && c.Line > 0 && c.LineEnd < c.Line {
			c.Line, c.LineEnd = c.LineEnd, c.Line
			fixed++
		}
	}
	return fixed
}
