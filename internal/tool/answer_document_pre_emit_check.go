// Package tool — answer_document_pre_emit_check.go (P1, 2026-05-10).
//
// Emit-time pre-validation chokepoint. When the LLM calls
// emit_answer_document, this layer runs common structural-compliance
// checks BEFORE the doc lands on Mutable. Each hint is tagged with the
// matching ViolationKind; the executor only hard-rejects kinds that are
// not SoftByDefault in the central registry. Soft hints are logged as
// advisories and later materialized through the normal caveat path.
//
// Pre-emit covers the validator axes that the post-emit chain in
// internal/orchestrator/contract_check.go runs after persist:
//
//   - block_coverage_missing   (validateRequiredBlockCoverage)
//   - principal_claim_use_missing (validatePrincipalClaimUse)
//   - uncertainty_block_missing  (validateUncertaintyBlockPresence)
//   - facet_uncovered          (validateFacetCoverage)
//
// Soft validators remain advisory at the tool boundary. This preserves
// the structured diagnostics for operators without turning uncertain
// shape/citation/member-set observations into same-turn LLM rewrites.
//
// Forensic anchor: May-9 sweep showed block_coverage_missing +
// facet_uncovered + uncertainty_block + principal_claim_use_missing
// account for ~69% of repair-loop activations. Pre-emit chokepoint
// converts those from a full orchestrator retry round (3-5min) to
// a same-call tool retry (~5s).
//
// Architecture:
//
//   - The four checks are intentionally LIGHTWEIGHT re-implementations
//     of the post-emit logic (not copies of the full validator
//     functions). Pre-emit needs only "is the structural shape
//     compliant?" — it does NOT need the full types.Violation envelope
//     (cluster keys / suspected roots / repair locus mapping). That
//     distinction is the post-emit chain's job.
//   - Output is []emitFixHint with user-vocab Field+ExpectedShape
//     strings the failEmit rejection turns into a numbered list the
//     LLM can mechanically apply (matches the design doc's
//     "structured fix-list" surface).
//   - Empty fix-list → ApplyAndPersistMutation runs unchanged.
//   - This is a NEW chokepoint, not a replacement; the post-emit
//     chain remains the load-bearing correctness layer for SOFT
//     advisory cases + cluster-routed repair planning.
package tool

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/hanchaoqun/codrax/internal/analysis/contract"
	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/mermaidcompat"
	"github.com/hanchaoqun/codrax/internal/stageauthority"
	"github.com/hanchaoqun/codrax/internal/tool/ground"
	"github.com/hanchaoqun/codrax/internal/types"
)

const preEmitAttachedMetadataMaxLines = 12

// preEmitOracleFromCtx pulls the SymbolOracle the orchestrator
// stashed on Mutable. Returns nil when:
//   - ctx or Mutable is nil (unit-test / no-bus paths)
//   - the orchestrator hasn't wired the oracle yet
//
// Tools in internal/tool can't import internal/tool/repomap to
// build the oracle directly (cycle: repomap → tool → repomap), so
// the orchestrator constructs once during explorer wire-up and
// Mutable.SetSymbolOracle ferries it across the package boundary.
// Mirrors the SetCrossRepoOracle pattern at
// internal/tool/ground/ground.go:23.
//
// 2026-05-10 P1.
func preEmitOracleFromCtx(ctx *types.BusContext) types.SymbolOracle {
	if ctx == nil || ctx.Mutable == nil {
		return nil
	}
	return ctx.Mutable.SymbolOracle()
}

type preEmitCheckContext struct {
	ctx                          *types.BusContext
	groundCtx                    *ground.Context
	evidence                     *preEmitEvidenceIndex
	sourceInventoryAuthority     *SourceInventoryAnswerPreEmitAuthority
	surfacePlan                  *types.AnswerSurfacePlan
	surfacePlanBuilt             bool
	stableAggregateFacts         []types.AnswerAggregateFact
	stableAggregateFactsBuilt    bool
	stableFactsExcluded          bool
	principalAggregateRefs       []types.AnswerAggregateFactRef
	principalAggregateRefsBuilt  bool
	automaticCitationContext     *preEmitCheckContext
	sourceQualifiedAggregateRefs bool
	derivedBuilds                preEmitDerivedBuildCounts
	// repairCounts collects per-pass mechanical-repair counts from the
	// pre-emit normalize chain (F3-4): one structured summary line per
	// emit replaces scattered warnings as the telemetry surface, so
	// repaired-at-chokepoint counts can be compared against retried
	// counts. Observability only — never a gate input.
	repairCounts map[string]int
	// citationsDroppedRuntimeArtifact / citationsDroppedPseudoObservation
	// count TOP-LEVEL citation-pool entries removed by the two typed
	// cleanup passes (runtime-artifact redirect-to-evidence-index and
	// pseudo current-source carrier rejection) during this normalize
	// chain (§29.174 RUN2AUDIT-1 F6). Observability only — they feed
	// the accepted-summary submitted→registered delta disclosure and
	// never gate anything.
	citationsDroppedRuntimeArtifact   int
	citationsDroppedPseudoObservation int
	// detachedCitationItems records the identity of every item whose
	// citation_ref was detached by
	// detachInvalidItemCitationRefsWithoutSafeCandidateWithContext during
	// this normalize chain. The user-facing disclosure caveat is
	// materialized ONCE at the end of the chain from these records plus
	// the item's ACTUAL final presence in the document, so the caveat
	// wording ("content kept" vs "item removed") and the disposal outcome
	// are driven by the same typed signal and cannot fork (QCE GAP-A
	// 2026-07-05: the caveat used to claim "条目内容保留" at detach time
	// while a later enumeration prune deleted the items).
	detachedCitationItems []preEmitDetachedCitationItem
}

func markModelSubmittedItemCitationRefs(doc *types.AnswerDocumentV2) {
	if doc == nil {
		return
	}
	for bi := range doc.Blocks {
		for ii := range doc.Blocks[bi].Items {
			item := &doc.Blocks[bi].Items[ii]
			refs := types.AnswerBlockItemCitationRefs(*item)
			item.CitationRefsModelSubmitted = len(refs) > 0
			item.CitationRefsModelSubmittedValues = append(item.CitationRefsModelSubmittedValues[:0], refs...)
			item.CitationRefsModelSubmittedCitations = nil
			for _, ref := range refs {
				citation := types.Citation{}
				if ref >= 0 && ref < len(doc.Citations) {
					citation = doc.Citations[ref]
				}
				item.CitationRefsModelSubmittedCitations = append(item.CitationRefsModelSubmittedCitations, citation)
			}
			item.CitationRefsEvidenceIDAdoptionEvaluated = false
			item.CitationRefsEvidenceIDAdoptionRequired = false
		}
	}
}

// markModelSubmittedItemEvidenceIDAdoptionRequired freezes B1224's adoption
// decision before the general citation-normalization chain runs. A model-owned
// citation set is eligible only when every submitted pool index already names
// at least one accepted, citable current-source evidence row with the same
// extent (overlap alone does not authorize a different source selection). Consequently an
// out-of-range/aggregate/source-inventory legacy carrier keeps its existing
// dedicated repair lane, while a later system-added or rebound citation can
// never manufacture a new evidence-ID obligation.
func markModelSubmittedItemEvidenceIDAdoptionRequired(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) {
	if doc == nil || view == nil || !view.ItemEvidenceIdentityAvailable || pctx == nil {
		return
	}
	for bi := range doc.Blocks {
		for ii := range doc.Blocks[bi].Items {
			item := &doc.Blocks[bi].Items[ii]
			// An atomic metadata edit must not stamp unrelated/system-created
			// items that never submitted a citation selection at all.
			if !item.CitationRefsModelSubmitted || len(item.CitationRefsModelSubmittedValues) == 0 ||
				item.CitationRefsEvidenceIDAdoptionEvaluated {
				continue
			}
			item.CitationRefsEvidenceIDAdoptionEvaluated = true
			item.CitationRefsEvidenceIDAdoptionRequired = false
			if len(item.CitationRefsModelSubmittedCitations) != len(item.CitationRefsModelSubmittedValues) ||
				len(normalizeAnswerItemEvidenceIDs(item.EvidenceIDs)) > 0 ||
				strings.TrimSpace(item.SourceInventoryRowID) != "" {
				continue
			}
			eligible := true
			for _, citation := range item.CitationRefsModelSubmittedCitations {
				if citation.File == "" {
					eligible = false
					break
				}
				matches, ok := pctx.citedEvidenceItems(citation)
				if !ok {
					eligible = false
					break
				}
				citable := false
				for _, ev := range matches {
					id := strings.TrimSpace(ev.ID)
					if id == "" {
						id = strings.TrimSpace(types.StableEvidenceID(ev))
					}
					if id == "" {
						continue
					}
					if selected, ok := preEmitCitationForItemEvidence(ev, pctx); ok &&
						preEmitCitationSameExtent(pctx.canonicalCitation(citation), selected) {
						citable = true
						break
					}
				}
				if !citable {
					eligible = false
					break
				}
			}
			item.CitationRefsEvidenceIDAdoptionRequired = eligible
		}
	}
}

// normalizeUniqueModelCitationRefsToEvidenceIDs removes one avoidable retry
// from the stable current-source evidence lane. The model has already selected
// each citation pool entry. When, and only when, every selected entry resolves
// to exactly one accepted citable evidence identity with the same extent, this pass records that
// same identity in evidence_ids so later binding is stable across pool edits.
//
// This is a transport normalization, not evidence selection: ambiguous source
// locations, multiple evidence rows at one location, unsupported rows,
// Principal Enumeration Rows, system-added refs, and dispatches without the
// stable-ID carrier remain untouched and continue through the precise retry
// lane. No item label/text/cells, request prose, or claim wording is read.
func normalizeUniqueModelCitationRefsToEvidenceIDs(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) int {
	if doc == nil || view == nil || !view.ItemEvidenceIdentityAvailable || pctx == nil {
		return 0
	}
	fixed := 0
	for bi := range doc.Blocks {
		for ii := range doc.Blocks[bi].Items {
			item := &doc.Blocks[bi].Items[ii]
			if !item.CitationRefsEvidenceIDAdoptionRequired ||
				len(item.CitationRefsModelSubmittedCitations) != len(item.CitationRefsModelSubmittedValues) ||
				len(normalizeAnswerItemEvidenceIDs(item.EvidenceIDs)) > 0 ||
				strings.TrimSpace(item.SourceInventoryRowID) != "" {
				continue
			}
			ids := make([]string, 0, len(item.CitationRefsModelSubmittedValues))
			seen := make(map[string]bool, len(item.CitationRefsModelSubmittedValues))
			valid := true
			for _, citation := range item.CitationRefsModelSubmittedCitations {
				if citation.File == "" {
					valid = false
					break
				}
				matches, ok := pctx.citedEvidenceItems(citation)
				if !ok {
					valid = false
					break
				}
				unique := ""
				ambiguous := false
				for _, ev := range matches {
					if selected, ok := preEmitCitationForItemEvidence(ev, pctx); !ok ||
						!preEmitCitationSameExtent(pctx.canonicalCitation(citation), selected) {
						continue
					}
					id := strings.TrimSpace(ev.ID)
					if id == "" {
						id = strings.TrimSpace(types.StableEvidenceID(ev))
					}
					if id == "" || id == unique {
						continue
					}
					if unique != "" {
						ambiguous = true
						break
					}
					unique = id
				}
				if ambiguous || unique == "" {
					valid = false
					break
				}
				if !seen[unique] {
					seen[unique] = true
					ids = append(ids, unique)
				}
			}
			if !valid || len(ids) == 0 {
				continue
			}
			item.EvidenceIDs = ids
			item.CitationRefsEvidenceIDAdoptionRequired = false
			fixed++
		}
	}
	return fixed
}

// preEmitDetachedCitationItem identifies one item whose citation_ref was
// detached, so end-of-chain disclosure can check whether the item is still
// visible in the final document. kind selects the persist-time wording lane
// (unverifiable-source vs runtime-artifact); it never changes disposal.
type preEmitDetachedCitationItem struct {
	blockID string
	itemID  string
	label   string
	kind    types.DetachedCitationDisclosureKind
}

// recordDetachedCitationItem notes one detached item citation for the
// persist-time disclosure caveat (unverifiable-source wording lane).
func (pctx *preEmitCheckContext) recordDetachedCitationItem(blockID, itemID, label string) {
	pctx.recordDetachedCitationItemKind(blockID, itemID, label, types.DetachedCitationKindUnverifiableSource)
}

// recordDetachedCitationItemKind is the kind-aware recorder behind
// recordDetachedCitationItem. ONE recorder feeds ONE ferry (QCE §7.13: no
// second disclosure mechanism); the kind only picks the wording lane at the
// persist chokepoint.
func (pctx *preEmitCheckContext) recordDetachedCitationItemKind(blockID, itemID, label string, kind types.DetachedCitationDisclosureKind) {
	if pctx == nil {
		return
	}
	pctx.detachedCitationItems = append(pctx.detachedCitationItems, preEmitDetachedCitationItem{
		blockID: blockID,
		itemID:  itemID,
		label:   strings.TrimSpace(label),
		kind:    kind,
	})
}

// detachedCitationDisclosures converts this chain run's detach records into
// the typed ferry shape consumed by the persist chokepoint.
func (pctx *preEmitCheckContext) detachedCitationDisclosures() []types.DetachedCitationDisclosure {
	if pctx == nil || len(pctx.detachedCitationItems) == 0 {
		return nil
	}
	out := make([]types.DetachedCitationDisclosure, 0, len(pctx.detachedCitationItems))
	for _, rec := range pctx.detachedCitationItems {
		out = append(out, types.DetachedCitationDisclosure{
			BlockID: rec.blockID,
			ItemID:  rec.itemID,
			Label:   rec.label,
			Kind:    rec.kind,
		})
	}
	return out
}

// recordPreEmitRepair notes one normalize pass's repair count.
func (pctx *preEmitCheckContext) recordPreEmitRepair(pass string, count int) {
	if pctx == nil || count <= 0 {
		return
	}
	if pctx.repairCounts == nil {
		pctx.repairCounts = map[string]int{}
	}
	pctx.repairCounts[pass] += count
}

// logPreEmitRepairSummary emits the single structured repaired-vs-retried
// telemetry line for this emit's normalize chain.
func (pctx *preEmitCheckContext) logPreEmitRepairSummary(toolName string) {
	if pctx == nil || len(pctx.repairCounts) == 0 {
		return
	}
	parts := make([]string, 0, len(pctx.repairCounts))
	for pass, count := range pctx.repairCounts {
		parts = append(parts, fmt.Sprintf("%s×%d", pass, count))
	}
	sort.Strings(parts)
	logging.Info("[%s] pre-emit mechanical repairs: %s", toolName, strings.Join(parts, ", "))
}

type preEmitEvidenceIndex struct {
	items  []types.EvidenceItem
	byFile map[string][]types.EvidenceItem
}

func newPreEmitCheckContext(ctxOpt ...*types.BusContext) *preEmitCheckContext {
	var ctx *types.BusContext
	if len(ctxOpt) > 0 {
		ctx = ctxOpt[0]
	}
	return &preEmitCheckContext{ctx: ctx}
}

func (c *preEmitCheckContext) ctxArgs() []*types.BusContext {
	if c == nil || c.ctx == nil {
		return nil
	}
	return []*types.BusContext{c.ctx}
}

func (c *preEmitCheckContext) evidenceItems() []types.EvidenceItem {
	if c == nil || c.ctx == nil || c.ctx.Mutable == nil {
		return nil
	}
	if c.evidence == nil {
		c.evidence = newPreEmitEvidenceIndex(c)
	}
	return c.evidence.items
}

func (c *preEmitCheckContext) citedEvidenceItems(cit types.Citation) ([]types.EvidenceItem, bool) {
	if c == nil || c.ctx == nil || c.ctx.Mutable == nil {
		return nil, false
	}
	if c.evidence == nil {
		c.evidence = newPreEmitEvidenceIndex(c)
	}
	return c.evidence.citedEvidenceItems(c.canonicalCitation(cit))
}

func (c *preEmitCheckContext) canonicalPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if c != nil && c.ctx != nil {
		if c.groundCtx == nil {
			c.groundCtx = ground.BuildContext(c.ctx)
		}
		if canon := ground.CanonicalContextPath(c.groundCtx, raw); canon != "" {
			return canon
		}
	}
	return ground.CanonicalRepoRelative(raw, "")
}

func (c *preEmitCheckContext) canonicalCitation(cit types.Citation) types.Citation {
	cit.File = c.canonicalPath(cit.File)
	return cit
}

func (c *preEmitCheckContext) sourceInventoryAnswerAuthority() SourceInventoryAnswerPreEmitAuthority {
	if c == nil || c.ctx == nil || c.ctx.Mutable == nil {
		return SourceInventoryAnswerPreEmitAuthority{}
	}
	if c.sourceInventoryAuthority == nil {
		auth := BuildSourceInventoryAnswerPreEmitAuthority(c.ctx, c.stableAggregateFactsForCheck())
		c.sourceInventoryAuthority = &auth
	}
	return *c.sourceInventoryAuthority
}

func newPreEmitEvidenceIndex(pctx *preEmitCheckContext) *preEmitEvidenceIndex {
	idx := &preEmitEvidenceIndex{}
	var ctx *types.BusContext
	if pctx != nil {
		ctx = pctx.ctx
	}
	if ctx == nil || ctx.Mutable == nil {
		return idx
	}
	var raw []types.EvidenceItem
	// BusContext.EvidenceItems is the lossless stage-output truth set. It can
	// legitimately be wider than TurnAArtifacts.EvidenceItems, whose 24-row
	// cap exists only to bound the extractor prompt. Final answer validation
	// must consume the former: otherwise deterministic parser/graph relations
	// can be shown to the finalizer through the runtime evidence context yet be
	// rejected by the validator as absent merely because they fell below a
	// prompt-summary cap. These are typed stage outputs, not model prose.
	if len(ctx.EvidenceItems) > 0 {
		raw = append(raw, ctx.EvidenceItems...)
	}
	if artifacts := ctx.Mutable.TurnAArtifacts(); artifacts != nil && len(artifacts.EvidenceItems) > 0 {
		raw = append(raw, artifacts.EvidenceItems...)
	}
	if emitted := ctx.Mutable.EmittedEvidence(); len(emitted) > 0 {
		raw = append(raw, emitted...)
	}
	if len(raw) == 0 {
		return idx
	}
	idx.byFile = make(map[string][]types.EvidenceItem)
	idx.items = make([]types.EvidenceItem, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, ev := range raw {
		if !ctx.Mode.IsWrite() && ctx.Mutable.IsRecoveryNavigationMaterial(ctx.RepoRoot, ev.Source) {
			continue
		}
		ev.Source = pctx.canonicalPath(ev.Source)
		key := strings.TrimSpace(ev.ID)
		if key == "" {
			key = types.StableEvidenceID(ev)
		}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		idx.items = append(idx.items, ev)
		file := strings.TrimSpace(ev.Source)
		if file == "" {
			continue
		}
		idx.byFile[file] = append(idx.byFile[file], ev)
	}
	return idx
}

func (idx *preEmitEvidenceIndex) citedEvidenceItems(cit types.Citation) ([]types.EvidenceItem, bool) {
	if idx == nil {
		return nil, false
	}
	file := strings.TrimSpace(cit.File)
	if file == "" || cit.Line <= 0 {
		return nil, false
	}
	candidates := idx.byFile[file]
	if len(candidates) == 0 {
		return idx.citedEvidenceItemsByUniqueEquivalentPath(file, cit.Line)
	}
	out := preEmitCitedEvidenceFromPool(candidates, file, cit.Line)
	return out, len(out) > 0
}

func (idx *preEmitEvidenceIndex) citedEvidenceItemsByUniqueEquivalentPath(file string, line int) ([]types.EvidenceItem, bool) {
	if idx == nil || strings.TrimSpace(file) == "" || line <= 0 {
		return nil, false
	}
	var out []types.EvidenceItem
	matchedFile := ""
	for candidateFile, candidates := range idx.byFile {
		if !preEmitPathMatches(candidateFile, file) {
			continue
		}
		matches := preEmitCitedEvidenceFromPool(candidates, candidateFile, line)
		if len(matches) == 0 {
			continue
		}
		if matchedFile != "" && !preEmitPathMatches(matchedFile, candidateFile) {
			return nil, false
		}
		matchedFile = candidateFile
		out = append(out, matches...)
	}
	return out, len(out) > 0
}

// emitFixHint is the user-facing fix instruction surfaced when a
// pre-emit check fails. Formatted by formatEmitFixHints into a
// rejection prose string that the LLM reads and acts on within the
// same tool dispatch.
//
// Field is the schema-level token (block.facet_ids /
// block.claim_uses / etc.) — matches the user-section vocab the
// finalizer skill prompt teaches. ExpectedShape names what the LLM
// should emit; Reason is the one-sentence "why" so the LLM
// understands the structural requirement, not just the literal fix.
type emitFixHint struct {
	Field         string
	ExpectedShape string
	Reason        string
	Kind          types.ViolationKind
	ForceHard     bool
	// ForceAdvisoryOnly is the per-hint ownership boundary for presentation-
	// only guidance that shares a broad violation family with a structural hard
	// gate. It wins over ForceHard, HardSignal, and registry defaults: display
	// wording can accompany an independently required retry, but can never
	// create one by itself.
	ForceAdvisoryOnly bool
	HardSignal        preEmitSameTurnHardSignal
	// RetryCompanion marks a soft hint that may be shown only when another,
	// independently hard hint has already required the same candidate document
	// to be retried. It never changes hard/advisory routing and can never create
	// an extra retry by itself. This is used for bounded, executable repair
	// context that would otherwise be stranded in debug logs during a retry the
	// model must already perform.
	RetryCompanion     bool
	ExpectedBlockKinds []types.AnswerBlockKind
	// OffendingBlockKinds records where the actual typed mismatch lives. It is
	// distinct from ExpectedBlockKinds, which describes a missing/required
	// carrier. Repair routing must consume this exact location metadata rather
	// than infer "diagram" from a historical violation-family name.
	OffendingBlockKinds []types.AnswerBlockKind
	// BlockCardinalityRelation is a closed producer-owned comparison between
	// the emitted typed block count and a required MinCount/MaxCount.
	BlockCardinalityRelation preEmitBlockCardinalityRelation
	// SameCauseFingerprint is an optional deterministic identity of the
	// UNRESOLVED cause behind this hint (XGAP-FIX ② F8-T4 breaker lane).
	// It is exported to the reject repair metadata so the finalizer
	// evaluator can count non-consecutive repeats of the byte-identical
	// cause and stop paying retries for a proven no-progress storm. It
	// must be built ONLY from model-controlled deficit state — never from
	// counters or text the reject handler itself mutates per round.
	SameCauseFingerprint string
	// DiagramRelationFailurePairs identifies exact canonical-symbol and parsed-
	// alias endpoint pairs that failed source-relation authority. Each stable
	// hash intentionally ignores relation kind, allowing the finalizer to
	// recognise call -> precedence -> assignment churn without reading prose.
	DiagramRelationFailurePairs []string
	// RelationRepairOrdinaryBlockIDs names exact non-diagram structured blocks
	// that this same producer generation requires ordinary relation validation
	// to change. A concurrent diagram relation lease may defer only these IDs;
	// all other blocks remain frozen by that lease.
	RelationRepairOrdinaryBlockIDs []string
	// DiagramRelationFailureIssues carries the producer-owned closed issue
	// enum(s) for retry routing. It lets the finalizer distinguish a grounded
	// visible edge that only lacks metadata from an unproved relation without
	// scanning the human-readable rejection text.
	DiagramRelationFailureIssues []string
	// DiagramGroundedAnchorPatchJSON is a producer-owned complete replacement
	// for edge_anchors on blocks whose visible call edges are all already
	// grounded and only lack metadata. It never contains or changes Mermaid
	// body text.
	DiagramGroundedAnchorPatchJSON string
	// DiagramParticipantRepairDeltaJSON is a producer-owned compact projection
	// of only the participant mismatches in this hint plus bounded candidate
	// choices. It prevents patch retries from rebuilding the full relation
	// authority prompt while preserving model ownership of the visible graph.
	DiagramParticipantRepairDeltaJSON string
	// DiagramRelationRepairDeltaJSON is the analogous local projection for
	// source relation-authority failures. It carries exact failed edge tuples
	// and only a bounded set of already-grounded alternatives, never a complete
	// relation catalog or system-authored visible edge.
	DiagramRelationRepairDeltaJSON string
}

type preEmitBlockCardinalityRelation string

const (
	preEmitBlockCardinalityUnderMin preEmitBlockCardinalityRelation = "under_min"
	preEmitBlockCardinalityOverMax  preEmitBlockCardinalityRelation = "over_max"
)

type preEmitSameTurnHardSignal string

const (
	preEmitHardSignalCompletePrincipalMemberSet      preEmitSameTurnHardSignal = "complete_principal_member_set"
	preEmitHardSignalTypedRequiredBlockKind          preEmitSameTurnHardSignal = "typed_required_block_kind"
	preEmitHardSignalTypedCallEdgeEvidence           preEmitSameTurnHardSignal = "typed_call_edge_evidence"
	preEmitHardSignalTypedDiagramParticipantCoverage preEmitSameTurnHardSignal = "typed_diagram_participant_coverage"
	preEmitHardSignalTypedCallChainEndpoints         preEmitSameTurnHardSignal = "typed_call_chain_endpoints"
	preEmitHardSignalRuntimeTraceModelPrincipal      preEmitSameTurnHardSignal = "runtime_trace_model_principal"
	preEmitHardSignalTypedTraceCausalClaimCaliber    preEmitSameTurnHardSignal = "typed_trace_causal_claim_caliber"
	preEmitHardSignalTypedSourceInventoryRowID       preEmitSameTurnHardSignal = "typed_source_inventory_row_identity"
	preEmitHardSignalTypedItemEvidenceIdentity       preEmitSameTurnHardSignal = "typed_item_evidence_identity"
	preEmitHardSignalTypedFacetCandidateOwnership    preEmitSameTurnHardSignal = "typed_facet_candidate_ownership"
	preEmitHardSignalExactReceiptBinding             preEmitSameTurnHardSignal = "exact_receipt_binding"
)

type preEmitSameTurnHardPolicyRow struct {
	Kind   types.ViolationKind
	Signal preEmitSameTurnHardSignal
}

func preEmitSameTurnHardPolicyRows() []preEmitSameTurnHardPolicyRow {
	return []preEmitSameTurnHardPolicyRow{
		{Kind: types.ViolExhaustiveMemberSetCoverageDrift, Signal: preEmitHardSignalCompletePrincipalMemberSet},
		{Kind: types.ViolBlockCoverageMissing, Signal: preEmitHardSignalTypedRequiredBlockKind},
		{Kind: types.ViolDiagramCallEdgeUnproven, Signal: preEmitHardSignalTypedCallEdgeEvidence},
		{Kind: types.ViolDiagramParticipantCoverage, Signal: preEmitHardSignalTypedDiagramParticipantCoverage},
		{Kind: types.ViolCallChainEndpointOmitted, Signal: preEmitHardSignalTypedCallChainEndpoints},
		{Kind: types.ViolBlockCoverageMissing, Signal: preEmitHardSignalRuntimeTraceModelPrincipal},
		{Kind: types.ViolAuthorityOverreach, Signal: preEmitHardSignalTypedTraceCausalClaimCaliber},
		{Kind: types.ViolCitation, Signal: preEmitHardSignalTypedSourceInventoryRowID},
		{Kind: types.ViolCitation, Signal: preEmitHardSignalTypedItemEvidenceIdentity},
		{Kind: types.ViolFacetUncovered, Signal: preEmitHardSignalTypedFacetCandidateOwnership},
		// This is the existing persist-time exact pair check, reported early;
		// it does not evaluate or choose the model's conclusion.
		{Kind: types.ViolAcceptance, Signal: preEmitHardSignalExactReceiptBinding},
	}
}

// preEmitSubgateRouteRow declares one pre-emit checker call site:
// its stable subgate name, the ViolationKind its hints are tagged
// with, and the ONLY typed hard lane (if any) that may reject the
// emit same-turn. HardLane == "" means the subgate is advisory-only
// under the default registry policy (every registered kind here is
// SoftByDefault=true; the deliberate post-D1-G95 state).
//
// F5 (2026-07-03): this table is the declarative mirror of
// runPreEmitChecksWithContext. The registry-alignment scan test
// (pre_emit_subgate_registry_alignment_test.go) asserts:
//
//  1. every Kind is registered in types.ViolKindSpec (closing the
//     unregistered→Medium→hard-by-accident fallback lane),
//  2. the routing matches the REAL preEmitHintHardByDefault split,
//  3. the kind set equals the set actually passed to
//     appendPreEmitHints/tagPreEmitHints in the checker body
//     (go/parser scan — self-updating, no manual sync),
//  4. hard lanes exist ONLY where preEmitSameTurnHardPolicyRows has
//     a row (four tightly pinned typed signals).
//
// The table pins the CURRENT advisory routing. ViolCitation carriers
// went hard→advisory through D1-F7w→D1-G95 (documented ping-pong);
// re-hardening any advisory row here would be round three.
// Field is named ViolationKind (not Kind) on purpose: the CGEC
// producer-coverage scan treats `Kind: Viol*` composite literals as
// real producer evidence, and this table is a declarative routing
// mirror, not a violation producer.
type preEmitSubgateRouteRow struct {
	Subgate       string
	ViolationKind types.ViolationKind
	HardLane      preEmitSameTurnHardSignal // "" = advisory-only
}

func preEmitSubgateRouteTable() []preEmitSubgateRouteRow {
	return []preEmitSubgateRouteRow{
		// 0. Citation-pool carrier integrity (append-and-continue;
		// carrier repair leads the fix list but no longer skips the
		// later subgates — F5-T2).
		{Subgate: "citation_pool_integrity", ViolationKind: types.ViolCitation},
		{Subgate: "negative_citation_bounds", ViolationKind: types.ViolAbsenceScopeExceeded},
		{Subgate: "runtime_observation_repo_contamination", ViolationKind: types.ViolExternalArtifactUnderdecoded},
		{Subgate: "artifact_observed_frame_citations", ViolationKind: types.ViolCitation},
		// 1. Required block kind + count compliance.
		{Subgate: "required_blocks", ViolationKind: types.ViolBlockCoverageMissing, HardLane: preEmitHardSignalTypedRequiredBlockKind},
		{Subgate: "runtime_trace_model_principal_floor", ViolationKind: types.ViolBlockCoverageMissing, HardLane: preEmitHardSignalRuntimeTraceModelPrincipal},
		{Subgate: "summary_lead_block", ViolationKind: types.ViolFamilyMismatch},
		// 2. Principal-block claim/verdict presence.
		{Subgate: "principal_claim_use", ViolationKind: types.ViolPrincipalClaimUseMissing},
		{Subgate: "required_candidate_roles", ViolationKind: types.ViolMissingRequestedRoleUndisclosed},
		{Subgate: "call_chain_endpoints", ViolationKind: types.ViolCallChainEndpointOmitted, HardLane: preEmitHardSignalTypedCallChainEndpoints},
		{Subgate: "required_mechanism_anchors", ViolationKind: types.ViolPrincipalSupportMemberOmitted},
		{Subgate: "inactive_typed_decision_verdicts", ViolationKind: types.ViolAcceptance},
		{Subgate: "exact_receipt_bindings", ViolationKind: types.ViolAcceptance, HardLane: preEmitHardSignalExactReceiptBinding},
		{Subgate: "error_granularity_verdict", ViolationKind: types.ViolAcceptance},
		{Subgate: "current_status_verdict", ViolationKind: types.ViolCurrentStatusVerdictMissing},
		{Subgate: "trace_causal_claim_caliber", ViolationKind: types.ViolAuthorityOverreach},
		// 3. Uncertainty block presence.
		{Subgate: "uncertainty_block", ViolationKind: types.ViolUncertaintyBlockMissing},
		// 4. Required facet coverage.
		{Subgate: "facet_coverage", ViolationKind: types.ViolFacetUncovered},
		{Subgate: "call_chain_endpoint_boundary_facet_ownership", ViolationKind: types.ViolFacetUncovered, HardLane: preEmitHardSignalTypedFacetCandidateOwnership},
		// 5. Item/citation alignment + typed handoff preservation.
		{Subgate: "item_citation_alignment", ViolationKind: types.ViolCitation},
		{Subgate: "item_evidence_identity", ViolationKind: types.ViolCitation, HardLane: preEmitHardSignalTypedItemEvidenceIdentity},
		{Subgate: "source_inventory_row_identity", ViolationKind: types.ViolCitation, HardLane: preEmitHardSignalTypedSourceInventoryRowID},
		{Subgate: "source_inventory_exact_row_binding", ViolationKind: types.ViolCitation, HardLane: preEmitHardSignalTypedSourceInventoryRowID},
		{Subgate: "source_inventory_exact_row_multiplicity", ViolationKind: types.ViolCitation, HardLane: preEmitHardSignalTypedSourceInventoryRowID},
		{Subgate: "source_inventory_requested_row_location", ViolationKind: types.ViolCitation, HardLane: preEmitHardSignalTypedSourceInventoryRowID},
		{Subgate: "source_inventory_per_member_bucket_cells", ViolationKind: types.ViolCitation, HardLane: preEmitHardSignalTypedSourceInventoryRowID},
		{Subgate: "call_chain_item_citation_role_alignment", ViolationKind: types.ViolCitation},
		{Subgate: "diagram_no_arrow_ownership_direction", ViolationKind: types.ViolDiagramParticipantCoverage, HardLane: preEmitHardSignalTypedDiagramParticipantCoverage},
		{Subgate: "diagram_call_edge_evidence_alignment", ViolationKind: types.ViolDiagramCallEdgeUnproven, HardLane: preEmitHardSignalTypedCallEdgeEvidence},
		{Subgate: "diagram_participant_coverage", ViolationKind: types.ViolDiagramParticipantCoverage, HardLane: preEmitHardSignalTypedDiagramParticipantCoverage},
		{Subgate: "diagram_requested_relation_scope", ViolationKind: types.ViolDiagramParticipantCoverage, HardLane: preEmitHardSignalTypedDiagramParticipantCoverage},
		{Subgate: "principal_support_member_coverage", ViolationKind: types.ViolPrincipalSupportMemberOmitted},
		{Subgate: "inactive_scope_disclosure", ViolationKind: types.ViolInactiveScopeDisclosureMissing},
		{Subgate: "aggregate_scalar_value_coverage", ViolationKind: types.ViolAcceptance},
		{Subgate: "aggregate_member_set_coverage", ViolationKind: types.ViolExhaustiveMemberSetCoverageDrift, HardLane: preEmitHardSignalCompletePrincipalMemberSet},
		{Subgate: "source_inventory_extraneous_principal_items", ViolationKind: types.ViolExhaustiveMemberSetCoverageDrift, HardLane: preEmitHardSignalCompletePrincipalMemberSet},
		{Subgate: "target_wait_occurrence_consistency", ViolationKind: types.ViolExhaustiveMemberSetCoverageDrift},
		{Subgate: "source_inventory_candidate_universe_coverage", ViolationKind: types.ViolExhaustiveMemberSetCoverageDrift},
		{Subgate: "aggregate_cardinality_consistency", ViolationKind: types.ViolCardinalityShort},
		{Subgate: "relation_member_set_answer_shape", ViolationKind: types.ViolExhaustiveMemberSetCoverageDrift},
		{Subgate: "absence_scope_bound", ViolationKind: types.ViolAbsenceScopeExceeded},
		// 6. Enumeration item label grounding — advisory-only in
		// every branch since 78f1eb6c; F8 (2026-07-03) removed the
		// vestigial hard-gate predicate. Oracle absence is a noisy
		// signal: warning + system supplement, never a same-turn
		// reject.
		{Subgate: "enumeration_label_grounding", ViolationKind: types.ViolEnumerationLabelHallucinated},
	}
}

func tagPreEmitHints(kind types.ViolationKind, hints []emitFixHint) []emitFixHint {
	for i := range hints {
		if hints[i].Kind == "" {
			hints[i].Kind = kind
		}
	}
	return hints
}

func appendPreEmitHints(dst []emitFixHint, kind types.ViolationKind, hints []emitFixHint) []emitFixHint {
	if len(hints) == 0 {
		return dst
	}
	return append(dst, tagPreEmitHints(kind, hints)...)
}

func splitPreEmitHintsByGate(hints []emitFixHint) (hard []emitFixHint, advisory []emitFixHint) {
	for _, hint := range hints {
		if preEmitHintHardByDefault(hint) {
			hard = append(hard, hint)
		} else {
			advisory = append(advisory, hint)
		}
	}
	return hard, advisory
}

func preEmitHintHardByDefault(hint emitFixHint) bool {
	if hint.ForceAdvisoryOnly {
		return false
	}
	if hint.ForceHard {
		// F5-T4 (2026-07-03): derive the hard signal from the hint's
		// typed shape and consult preEmitSameTurnHardPolicyRows
		// uniformly, so the rows table is the single runtime source.
		// Previously this branch hardcoded the member-set signal,
		// which silently demoted any other ForceHard kind even when a
		// policy row existed for it.
		return preEmitLocalHardSignalAllowed(hint, preEmitSameTurnHardSignalForHint(hint))
	}
	if hint.Kind == "" {
		// Untagged hints have no closed violation kind, fallback locus, or
		// precision declaration. Treat them as advisory so a helper bug cannot
		// become a same-turn hard gate; production runPreEmitChecks tags every
		// checker output before this split.
		return false
	}
	if preEmitMissingBlockRequiresSameTurnRetry(hint) &&
		preEmitLocalHardSignalAllowed(hint, preEmitHardSignalTypedRequiredBlockKind) {
		// The central registry keeps this violation soft for post-emit V2
		// migration telemetry, where retry planning may choose caveat/materialize
		// fallbacks. Pre-emit is different: the model is still inside the same
		// tool call and the Required Answer Blocks contract can carry explicit
		// single-kind obligations. Letting a missing diagram, or a typed
		// no-alternative per-member table, ship loses a required surface even
		// though the correction is local. Flexible enumeration carriers remain
		// advisory because list/table/section selection is model-owned.
		// (preEmitLocalHardSignalAllowed keeps the Kind ==
		// ViolBlockCoverageMissing constraint via the policy row.)
		return true
	}
	if hint.BlockCardinalityRelation == preEmitBlockCardinalityOverMax &&
		preEmitLocalHardSignalAllowed(hint, preEmitHardSignalTypedRequiredBlockKind) {
		// This is a closed typed comparison, unlike optional richness or prose
		// coverage: an emitted block-kind count exceeded an explicit required
		// MaxCount. Repair it locally so an accepted document cannot contradict
		// the same projected schema/prompt contract.
		return true
	}
	if spec, ok := types.ViolKindSpecFor(hint.Kind); ok {
		return !spec.SoftByDefault
	}
	// F5-T4 (2026-07-03): an accidentally UNREGISTERED kind must
	// degrade to advisory, never to hard. The previous fallback
	// (ViolationProfileFor → legacy default Medium → RetryEligible)
	// turned every future unregistered kind into a hard-by-accident
	// same-turn reject — a hard gate keyed on registry ABSENCE, which
	// is a noisy signal. The registry-alignment scan test makes this
	// branch structurally unreachable for production checker kinds.
	logging.Warning("[emit_answer_document] pre-emit hint kind %q is not registered in the violation registry; routing advisory (unregistered kinds never harden)", hint.Kind)
	return false
}

// preEmitSameTurnHardSignalForHint derives the typed hard-lane signal
// from the hint's own typed shape: a hint with an explicit HardSignal uses
// that closed signal; otherwise a required block kind asserts the
// typed-required-block lane and the legacy ForceHard producer asserts the
// complete-principal-member-set lane.
func preEmitSameTurnHardSignalForHint(hint emitFixHint) preEmitSameTurnHardSignal {
	if hint.HardSignal != "" {
		return hint.HardSignal
	}
	if len(hint.ExpectedBlockKinds) > 0 {
		return preEmitHardSignalTypedRequiredBlockKind
	}
	return preEmitHardSignalCompletePrincipalMemberSet
}

func preEmitLocalHardSignalAllowed(hint emitFixHint, signal preEmitSameTurnHardSignal) bool {
	for _, row := range preEmitSameTurnHardPolicyRows() {
		if row.Kind == hint.Kind && row.Signal == signal {
			return true
		}
	}
	return false
}

func preEmitMissingBlockRequiresSameTurnRetry(hint emitFixHint) bool {
	for _, kind := range hint.ExpectedBlockKinds {
		if kind == types.BlockSummary || kind == types.BlockDiagram {
			return true
		}
	}
	// The canonical semantic view requires exactly one opening summary for
	// every answer family. Unlike a list/table/section presentation choice,
	// this is the model-authored answer-ownership carrier: accepting zero
	// summaries can leave a structurally valid evidence list with no synthesis
	// or conclusion. The signal is the closed RequiredBlocks kind/count tuple;
	// no request or answer prose is inspected and the system does not author
	// the missing summary.
	// A table becomes hard here only when the compiled semantic view exposes
	// it as the sole accepted carrier. In particular, ordinary enumeration
	// requirements include table among list/bullet/section alternatives and
	// must not be promoted merely because that word appears in the kind set.
	return len(hint.ExpectedBlockKinds) == 1 && hint.ExpectedBlockKinds[0] == types.BlockTable
}

func preEmitCitationHintRequiresSameTurnRetry(hint emitFixHint) bool {
	// Citation carriers are presentation-layer anchors. The content path
	// already has validated evidence items and principal member/count gates;
	// finalization should repair, detach, or disclose citation drift instead
	// of forcing another answer rewrite solely because a file:line suffix was
	// missing or misaligned.
	return false
}

func logSoftPreEmitAdvisory(toolName, label string, hints []emitFixHint) {
	if len(hints) == 0 {
		return
	}
	toolName = strings.TrimSpace(toolName)
	if toolName == "" {
		toolName = "emit_answer_document"
	}
	label = strings.TrimSpace(label)
	if label == "" {
		label = "pre-emit"
	}
	logging.Debug("[%s] %s accepted as soft advisory; no retry requested: %s",
		toolName, label, formatEmitAdvisoryHints(hints))
}

// runPreEmitChecks runs chokepoint checks on the just-built
// (but-not-yet-persisted) document. Returns nil when the shape is
// compliant; otherwise a non-empty list of typed fix hints. The executor
// decides whether each hint is hard or advisory from the central
// ViolationKind registry. view nil → returns nil (no view, no expected
// shape — pre-emit silently passes through and the post-emit chain takes
// over).
//
// oracle is OPTIONAL — when nil, the enum-label grounding check
// (P1 2026-05-10) silently passes; the post-emit chain still
// catches hallucinations via validateEnumerationItemLabelHallucination.
// Non-nil oracle activates the same gate at the chokepoint to avoid
// burning a full repair-loop round on a fixable label hallucination.
func runPreEmitChecks(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, oracle types.SymbolOracle, ctxOpt ...*types.BusContext) []emitFixHint {
	return runPreEmitChecksWithContext(doc, view, oracle, newPreEmitCheckContext(ctxOpt...))
}

func runPreEmitChecksWithContext(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, oracle types.SymbolOracle, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || view == nil {
		return nil
	}
	var hints []emitFixHint
	ctxOpt := pctx.ctxArgs()
	hints = append(hints, preCheckNativeDiagramParticipants(doc, pctx.ctx)...)
	hints = append(hints, preCheckNativeDiagramNotes(doc, view, pctx.ctx)...)

	// 0. Citation-pool carrier integrity. Run these FIRST and append
	// their hints at the head of the list so a retry that dropped
	// citations[] or references an out-of-range index sees the direct
	// schema repair before any semantic member diagnosis.
	//
	// F5-T2 (2026-07-03): append-and-continue, not early-return. The
	// carrier kinds are advisory since D1-G95, so an early return here
	// silently skipped subgates 1-6 — including the same-turn hard
	// lanes (required diagram block, complete member set, complete typed
	// target-wait roster) — for
	// any emit that carried a citation-pool advisory. Carrier repair
	// still leads the fix-list ordering because these hints are
	// appended first.
	if h := preCheckCitationPoolIntegrity(doc); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}
	if h := preCheckNegativeCitationBounds(doc); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolAbsenceScopeExceeded, h)
	}
	if h := preCheckRuntimeObservationRepoContamination(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolExternalArtifactUnderdecoded, h)
	}
	if h := preCheckArtifactObservedFrameCitations(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}
	// Carrier visibility is governed by LLM-facing schema/prompt wording and
	// typed row roles, not by post-hoc keyword matching over RawRequest or the
	// model-rendered answer text.

	// 1. Required block kind + count compliance.
	if h := preCheckRequiredBlocks(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolBlockCoverageMissing, h)
	}
	if h := preCheckRuntimeTraceModelPrincipalFloor(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolBlockCoverageMissing, h)
	}
	if h := preCheckSummaryLeadBlock(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolFamilyMismatch, h)
	}

	// 2. Principal-block claim_use presence.
	if h := preCheckPrincipalClaimUse(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolPrincipalClaimUseMissing, h)
	}
	if h := preCheckRequiredCandidateRoles(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolMissingRequestedRoleUndisclosed, h)
	}
	if h := preCheckCallChainEndpoints(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCallChainEndpointOmitted, h)
	}
	if h := preCheckRequiredMechanismAnchors(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolPrincipalSupportMemberOmitted, h)
	}
	if h := preCheckInactiveTypedDecisionVerdicts(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolAcceptance, h)
	}
	if h := preCheckExactReceiptBindings(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolAcceptance, h)
	}
	if h := preCheckErrorGranularityVerdict(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolAcceptance, h)
	}
	if h := preCheckCurrentStatusVerdict(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCurrentStatusVerdictMissing, h)
	}
	if h := preCheckTraceCausalClaimCaliber(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolAuthorityOverreach, h)
	}

	// 3. Uncertainty block presence (when contract requires it).
	if h := preCheckUncertaintyBlock(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolUncertaintyBlockMissing, h)
	}

	// 4. Required facet coverage.
	if h := preCheckFacetCoverage(doc, view); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolFacetUncovered, h)
	}
	if h := preCheckCallChainEndpointBoundaryFacetOwnership(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolFacetUncovered, h)
	}

	// 5. Per-item label/citation alignment. A symbol-like list label with
	// a citation must name the same cited evidence endpoint; otherwise the
	// rendered answer silently shifts file:line proof across adjacent hops.
	if h := preCheckItemEvidenceIdentity(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}
	if h := preCheckItemCitationAlignmentWithContext(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}
	if h := preCheckSourceInventoryPrincipalRowCarrierVisibility(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}
	if h := preCheckSourceInventoryRowIDBindings(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}
	if h := preCheckSourceInventoryExactRowBinding(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}
	if h := preCheckSourceInventoryExactRowMultiplicity(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}
	if h := preCheckSourceInventoryRequestedRowLocation(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}
	if h := preCheckSourceInventoryPerMemberBucketCells(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}

	// 5b. Typed item/citation role alignment. An item that explicitly
	// asserts a typed evidence role must cite that same role, not a
	// nearby definition / guard / adjacent item that happens to share
	// one endpoint. The projection lives in types so new role shapes
	// (import/path/span/route/etc.) extend the central contract instead
	// of adding validator-specific patches.
	if h := preCheckCallChainItemCitationRoleAlignmentWithContext(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCitation, h)
	}

	// 5b.1. Structured diagram call-edge authority. Unlike the legacy item
	// surface alignment above, this check does not interpret model prose: the
	// edge_anchors relation enum, Mermaid participant declarations, and
	// EvidenceItem Subject/Object direction are the complete input. Every
	// explicit typed call edge is checked; QFCallChain also receives strict body
	// and principal-path coverage. A function definition cannot prove a call.
	if h := preCheckDiagramVisibleLabelConsistency(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolDiagramCallEdgeUnproven, h)
	}
	if h := preCheckDiagramNoArrowOwnershipDirection(doc, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolDiagramParticipantCoverage, h)
	}
	if h := preCheckDiagramCallEdgeEvidenceAlignment(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolDiagramCallEdgeUnproven, h)
	}
	if h := preCheckDiagramParticipantCoverage(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolDiagramParticipantCoverage, h)
	}
	if h := preCheckDiagramRequestedRelationScope(doc, view, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolDiagramParticipantCoverage, h)
	}

	// 5c. Principal support member coverage. For enumeration answers,
	// every answer-grade member already selected into the principal
	// support lane must be rendered as a cited item/row; the finalizer
	// should not compress away explorer-emitted members.
	if h := preCheckPrincipalSupportMemberCoverage(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolPrincipalSupportMemberOmitted, h)
	}

	// 2026-05-16 (Fix 1) — multi-repo inactive-scope disclosure.
	// When typed BusContext.PendingSubRepos is non-empty AND the
	// answer is bounded (absent exact target, empty role-locate
	// slate, or scope-limited enumeration), the answer MUST
	// disclose the inactive scope. Pre-emit catches this same
	// dispatch so the model rewrites with disclosure instead of
	// burning a retry round.
	if h := preCheckInactiveScopeDisclosure(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolInactiveScopeDisclosureMissing, h)
	}

	// 5d. Model-authored scalar aggregate preservation. A scalar_value
	// aggregate fact is an explicit typed handoff from exploration, not
	// scratchpad prose; the finalizer must carry the value into visible
	// answer blocks instead of remembering it only in thinking.
	if h := preCheckAggregateScalarValueCoverage(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolAcceptance, h)
	}
	if h := preCheckAggregateMemberSetCoverage(doc, ctxOpt...); len(h) > 0 {
		if preEmitAggregateMemberSetCoverageHardGate(ctxOpt...) {
			hints = appendPreEmitHints(hints, types.ViolExhaustiveMemberSetCoverageDrift, h)
		} else {
			logSoftPreEmitAdvisory("emit_answer_document", "aggregate member_set coverage", h)
		}
	}
	if h := preCheckSourceInventoryExtraneousPrincipalItems(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolExhaustiveMemberSetCoverageDrift, h)
	}
	if h := preCheckTargetWaitOccurrenceConsistency(doc, pctx); len(h) > 0 {
		// A visible model block can contain an analysis window, one or more
		// occurrence windows, and several duration tokens. Their relation is
		// not represented in free text, so this regex-based comparison is a
		// noisy diagnostic rather than a precise hard signal. The persisted
		// system-owned principal-value card publishes the complete typed
		// roster without asking the model to repair its prose.
		logSoftPreEmitAdvisory("emit_answer_document", "target wait occurrence consistency", h)
	}
	if h := preCheckSourceInventoryCandidateUniverseCoverage(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolExhaustiveMemberSetCoverageDrift, h)
	}
	if h := preCheckAggregateCardinalityConsistency(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolCardinalityShort, h)
	}
	if h := preCheckRelationMemberSetAnswerShape(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolExhaustiveMemberSetCoverageDrift, h)
	}

	// 5e. Bounded exact absence. Keep the same typed check inside the
	// emit dispatch, but route it through the soft/hard split so the
	// default path can ship with a bounded-scope caveat.
	if h := preCheckAbsenceScopeBound(doc, ctxOpt...); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolAbsenceScopeExceeded, h)
	}
	// Multi-repo absence disclosure is prompted from typed PendingSubRepos /
	// exact_resolution state. This pre-emit chokepoint must not inspect the
	// model's rendered prose for path-name keywords to decide control flow.

	// 6. Enumeration item label grounding (P1 2026-05-10; F8
	// 2026-07-03). Catches the hallucinated identifier-shape labels
	// that drove 70% of post-emit repair-loop violations in the
	// 2026-05-10 sweep digest. Mirrors
	// validateEnumerationItemLabelHallucination at the chokepoint so
	// the LLM sees the label list inside the SAME dispatch.
	//
	// Always routed through the standard advisory split: since
	// 78f1eb6c the appended hints demoted to advisory in BOTH
	// branches of the old preEmitEnumerationLabelGroundingHardGate
	// predicate (kind SoftByDefault=true, no ForceHard, no policy
	// row), so the "hard gate" was dead and only fragmented the
	// advisory logging. Oracle absence is a noisy signal (index
	// coverage / tier / flat-form heuristics): warning + system
	// supplement, never a same-turn reject. The ratchet tests in
	// pre_emit_enum_label_test.go pin that the three enum-label kinds
	// can never split hard again.
	if h := preCheckEnumerationLabelGroundingWithContext(doc, oracle, pctx); len(h) > 0 {
		hints = appendPreEmitHints(hints, types.ViolEnumerationLabelHallucinated, h)
	}

	return hints
}

// Report the existing persistence checks alongside other draft errors, not
// after the model has finished repairing unrelated relations. Bind copies:
// checking a pair must not stamp the draft or select a different conclusion.
// Nil receipts remain outside this check (no new presence obligation).
func preCheckExactReceiptBindings(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if doc == nil {
		return nil
	}
	var hints []emitFixHint
	hints = append(hints, preCheckRuntimeMeasurementBindings(doc, view)...)
	if view == nil {
		return hints
	}
	appendFailure := func(i int, field string, active bool) {
		target := fmt.Sprintf("blocks[%d]", i)
		if id := strings.TrimSpace(doc.Blocks[i].ID); id != "" {
			target = "blocks[id=" + id + "]"
		}
		action := "This receipt field is inactive in the current schema; omit it from an otherwise unchanged full block using the replacement operation permitted by the current tool schema."
		if active {
			action = "Select one complete native receipt object from this field's current schema choices, including the no-evidence form only when published; choose the conclusion yourself. When the current patch schema publishes this block/field, use block_receipt_edits_v1 with the exact block_id, field and native object value (not a scalar or block_field_edits_v1). Otherwise follow the current schema's permitted repair operations; do not invent a patch branch. Preserve unrelated prose, relations and fields."
		}
		hints = append(hints, emitFixHint{
			Field: target + "." + field, ExpectedShape: action,
			Reason:    "The supplied receipt is not one of the exact choices in this dispatch's schema. Choose the evidence and conclusion yourself; prose is not used to validate this field.",
			ForceHard: true, HardSignal: preEmitHardSignalExactReceiptBinding,
		})
	}
	for i, block := range doc.Blocks {
		if block.RuntimeWorkRelation != nil {
			copy := *block.RuntimeWorkRelation
			if !types.BindRuntimeWorkRelationReceipt(&copy, view.RuntimeWorkRelationContract) {
				appendFailure(i, "runtime_work_relation", view.RuntimeWorkRelationContract.Active())
			}
		}
		if block.ConceptualTerminalResolution != nil {
			copy := *block.ConceptualTerminalResolution
			if !types.BindConceptualTerminalResolutionReceipt(&copy, view.ConceptualTerminalResolutionContract) {
				appendFailure(i, "conceptual_terminal_resolution", view.ConceptualTerminalResolutionContract.Active())
			}
		}
	}
	return hints
}

func preCheckTargetWaitOccurrenceConsistency(doc *types.AnswerDocumentV2, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || pctx == nil || pctx.ctx == nil ||
		pctx.ctx.AnalysisIR == nil || pctx.ctx.Mutable == nil {
		return nil
	}
	ledger := types.CompileObservationLedger(types.ObservationLedgerInputFromBusContext(
		pctx.ctx,
		types.ObservationExtractLedgerEvidenceLimit,
	))
	authorities := types.BuildTargetWaitOccurrenceAuthorities(
		ledger,
		&pctx.ctx.AnalysisIR.RequestModel,
	)
	issues := types.CheckTargetWaitOccurrencePrincipalConsistency(authorities, doc)
	if len(issues) == 0 {
		return nil
	}
	hints := make([]emitFixHint, 0, len(issues))
	for _, issue := range issues {
		rows := make([]string, 0, len(issue.Authority.Rows))
		for _, row := range issue.Authority.Rows {
			rows = append(rows, row.CanonicalLine())
		}
		reason := fmt.Sprintf(
			"principal occurrence rows for typed target %q conflict with or omit the engine-paired complete roster",
			issue.Authority.Subject,
		)
		if len(issue.Conflicts) > 0 {
			reason += "; conflicting relation(s): " + strings.Join(issue.Conflicts, ", ")
		}
		hint := emitFixHint{
			Field:         "blocks[].items[].text",
			ExpectedShape: fmt.Sprintf("preserve exactly %d occurrence row(s), count=%d, sum_ms=%.3f: %s", len(rows), issue.Authority.Count, issue.Authority.SumMS, strings.Join(rows, " | ")),
			Reason:        reason,
			Kind:          types.ViolExhaustiveMemberSetCoverageDrift,
		}
		hints = append(hints, hint)
	}
	return hints
}

func preCheckCitationPoolIntegrity(doc *types.AnswerDocumentV2) []emitFixHint {
	if doc == nil {
		return nil
	}
	maxRef := -1
	refCount := 0
	for _, block := range doc.Blocks {
		for _, item := range block.Items {
			for _, ref := range types.AnswerBlockItemCitationRefs(item) {
				refCount++
				if ref > maxRef {
					maxRef = ref
				}
			}
		}
	}
	if refCount == 0 {
		return nil
	}
	if len(doc.Citations) > maxRef {
		return nil
	}
	expected := "preserve / emit a top-level citations[] pool with at least " +
		fmt.Sprintf("%d entries so every non-negative blocks[].items[].citation_ref/citation_refs value resolves to an existing citation object", maxRef+1)
	if len(doc.Citations) == 0 {
		expected = "preserve / emit the top-level citations[] pool; this payload contains cited items but no citations[] entries"
	}
	return []emitFixHint{{
		Field:         "citations[]",
		ExpectedShape: expected,
		Reason:        "citation_ref and citation_refs values are indexes into the model-emitted citations[] array; semantic coverage checks cannot run correctly until the carrier's citation pool is structurally complete.",
	}}
}

func preCheckNegativeCitationBounds(doc *types.AnswerDocumentV2) []emitFixHint {
	if doc == nil {
		return nil
	}
	for _, c := range doc.Citations {
		if c.Scope != types.ScopeNegative {
			continue
		}
		if strings.TrimSpace(c.NegativePattern) != "" {
			continue
		}
		return []emitFixHint{{
			Field:         "citations[]",
			ExpectedShape: "remove negative-scope citations that are not bounded absence proofs, or add `negative_pattern` naming the exact query whose zero matches prove the absence",
			Reason:        "a citation rendered as an absence proof must be reproducible; attached log / trace observations belong in the runtime-observation lane rather than fake current-repo absence citations.",
		}}
	}
	return nil
}

func preCheckRuntimeObservationRepoContamination(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil {
		return nil
	}
	ctx := ctxOpt[0]
	plan := answerSurfacePlan(ctx)
	if plan == nil || !plan.RuntimeGroundingDisposition.IsActive() ||
		plan.CurrentStatusDiagnosticRequired ||
		plan.CurrentSourceEvidenceOrigin ||
		answerDocumentHasLoadBearingCurrentSourceLane(ctx) ||
		answerDocumentHasCurrentSourceObservationSupport(ctx) {
		return nil
	}
	if len(doc.Citations) > 0 {
		return []emitFixHint{{
			Field:         "citations[]",
			ExpectedShape: "for an observation-only external runtime artifact answer, omit current-repo citations and keep visible provenance as attached-log / attached-trace observations",
			Reason:        "this request asks what the attached log / trace observed; current-repo citations would imply the checkout produced or proves the external artifact.",
		}}
	}
	return nil
}

func preCheckArtifactObservedFrameCitations(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(doc.Citations) == 0 || len(ctxOpt) == 0 || ctxOpt[0] == nil {
		return nil
	}
	plan := types.BuildAnswerSurfacePlanForBusContext(ctxOpt[0])
	if plan == nil || !plan.IsCrashSourcedRootCause() {
		return nil
	}
	for i, cit := range doc.Citations {
		observed, current, ok := citationMatchesDriftedArtifactFrame(plan, cit)
		if !ok {
			continue
		}
		expected := "runtime artifact frame coordinates should stay in observed-artifact rows without current-repo citations"
		if current != "" {
			expected += "; cite the current grounded source anchor instead: " + current
		}
		return []emitFixHint{{
			Field:         fmt.Sprintf("citations[%d]", i),
			ExpectedShape: expected,
			Reason:        fmt.Sprintf("the citation points at observed artifact coordinate %s, which is not the current source proof for this checkout.", observed),
		}}
	}
	return nil
}

func citationMatchesDriftedArtifactFrame(plan *types.AnswerSurfacePlan, cit types.Citation) (observed string, current string, ok bool) {
	file := normalizeArtifactCitationPath(cit.File)
	if plan == nil || file == "" || cit.Line <= 0 {
		return "", "", false
	}
	for _, seed := range plan.ExternalObservationSeeds {
		if !types.ExternalObservationSeedIsFrame(seed) {
			continue
		}
		seedFile := normalizeArtifactCitationPath(seed.File)
		if seedFile == "" || seed.Line <= 0 || seedFile != file || seed.Line != cit.Line {
			continue
		}
		observed = fmt.Sprintf("%s:%d", seedFile, seed.Line)
		anchoredFile := normalizeArtifactCitationPath(seed.AnchoredFile)
		if anchoredFile == "" || seed.AnchoredLine <= 0 {
			continue
		}
		current = fmt.Sprintf("%s:%d", anchoredFile, seed.AnchoredLine)
		if anchoredFile == file && seed.AnchoredLine == cit.Line {
			return "", "", false
		}
		return observed, current, true
	}
	for _, anchor := range append(append([]types.LogSourceDriftAnchor(nil), plan.LogObservedAnchors...), plan.LogSourceDriftAnchors...) {
		anchorFile := normalizeArtifactCitationPath(anchor.File)
		if anchorFile == "" || anchor.ObservedLine <= 0 || anchorFile != file || anchor.ObservedLine != cit.Line {
			continue
		}
		if anchor.AnchoredLine > 0 {
			current = fmt.Sprintf("%s:%d", anchorFile, anchor.AnchoredLine)
			if anchor.AnchoredLine == cit.Line {
				return "", "", false
			}
		}
		return fmt.Sprintf("%s:%d", anchorFile, anchor.ObservedLine), current, true
	}
	return "", "", false
}

func normalizeArtifactCitationPath(path string) string {
	return strings.TrimSpace(strings.ReplaceAll(path, `\`, `/`))
}

func answerDocumentVisibleText(doc *types.AnswerDocumentV2) string {
	if doc == nil {
		return ""
	}
	var b strings.Builder
	for _, block := range doc.Blocks {
		b.WriteString(types.AnswerBlockVisibleSurface(block))
		b.WriteByte('\n')
	}
	for _, caveat := range doc.Caveats {
		b.WriteString(caveat)
		b.WriteByte('\n')
	}
	return b.String()
}

func normalizeCurrentSourceCitationSupplement(doc *types.AnswerDocumentV2, ctx *types.BusContext, pctx *preEmitCheckContext) int {
	if doc == nil || ctx == nil || ctx.AnalysisIR == nil {
		return 0
	}
	// Cap headroom guard (same pattern as
	// normalizeAggregateNegativeProofSupplement): this supplement is
	// system-fabricated and runs before the maxBlocksPerDoc hard gate
	// — appending to an at-cap doc would reject the emit with a count
	// the model never produced.
	if len(doc.Blocks) >= maxBlocksPerDoc {
		logging.Warning("[answer_document] current-source citation supplement skipped: document already at the %d-block cap", maxBlocksPerDoc)
		return 0
	}
	plan := answerSurfacePlan(ctx)
	if plan == nil || !plan.CurrentSourceEvidenceOrigin || answerDocumentRuntimeObservationOnly(ctx) {
		return 0
	}
	if answerDocumentHasCurrentSourceCitation(doc) {
		return 0
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	rows := currentSourceCitationSupplementRows(doc, ctx, pctx, 6)
	if len(rows) == 0 {
		return 0
	}
	zh := principalEnumerationPrefersZH(ctx)
	block := types.AnswerBlock{
		ID:                  nextCurrentSourceCitationSupplementBlockID(doc),
		Kind:                types.BlockTable,
		Title:               currentSourceCitationSupplementTitle(zh, len(rows)),
		SystemGeneratedKind: types.AnswerSystemGeneratedEvidenceSupplement,
		FacetIDs:            []string{string(types.FacetCurrentCodePath)},
		Columns:             currentSourceCitationSupplementColumns(zh),
		ClaimUses: []types.RenderedClaimUse{{
			FacetID:   string(types.FacetCurrentCodePath),
			ClaimForm: types.ClaimDefinitionFact,
		}},
	}
	for i, row := range rows {
		ref := appendOrReusePreEmitCitation(doc, types.Citation{
			File:    row.ev.Source,
			Line:    row.ev.LineStart,
			LineEnd: row.ev.LineEnd,
			Scope:   row.ev.Scope,
		})
		if ref < 0 {
			continue
		}
		block.Items = append(block.Items, types.AnswerBlockItem{
			ID:          fmt.Sprintf("source_anchor_%d", i+1),
			Cells:       currentSourceCitationSupplementCells(row.ev, zh),
			CitationRef: ref,
		})
	}
	if len(block.Items) == 0 {
		return 0
	}
	doc.Blocks = append(doc.Blocks, block)
	return len(block.Items)
}

func answerDocumentHasCurrentSourceCitation(doc *types.AnswerDocumentV2) bool {
	if doc == nil {
		return false
	}
	for _, cit := range doc.Citations {
		file := strings.TrimSpace(cit.File)
		if file != "" && cit.Line > 0 && cit.Scope != types.ScopeNegative {
			return true
		}
	}
	return false
}

type currentSourceCitationSupplementRow struct {
	ev    types.EvidenceItem
	score int
	seq   int
}

func currentSourceCitationSupplementRows(doc *types.AnswerDocumentV2, ctx *types.BusContext, pctx *preEmitCheckContext, limit int) []currentSourceCitationSupplementRow {
	if limit <= 0 {
		limit = 6
	}
	visible := answerDocumentVisibleText(doc)
	required := currentSourceRequiredFileSet(ctx)
	droppedCitationPool := answerDocumentHasOutOfRangeCitationRefs(doc)
	var rows []currentSourceCitationSupplementRow
	seen := map[string]bool{}
	for seq, ev := range pctx.evidenceItems() {
		if !currentSourceEvidenceCitable(ev) {
			continue
		}
		key := strings.ToLower(fmt.Sprintf("%s:%d", strings.TrimSpace(ev.Source), ev.LineStart))
		if seen[key] {
			continue
		}
		if !droppedCitationPool && currentSourceCitationSupplementVisibleLocationHit(ev, visible) {
			continue
		}
		if !droppedCitationPool && !currentSourceCitationSupplementVisibleHit(ev, visible) {
			continue
		}
		score := currentSourceCitationSupplementScore(ev, visible, required)
		if score <= 0 {
			continue
		}
		seen[key] = true
		rows = append(rows, currentSourceCitationSupplementRow{ev: ev, score: score, seq: seq})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].score != rows[j].score {
			return rows[i].score > rows[j].score
		}
		return rows[i].seq < rows[j].seq
	})
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

func currentSourceCitationSupplementVisibleLocationHit(ev types.EvidenceItem, visible string) bool {
	location := currentSourceEvidenceLocation(ev)
	if preEmitDisplaySurfaceAppears(location, visible) {
		return true
	}
	file := strings.TrimSpace(strings.ReplaceAll(ev.Source, `\`, `/`))
	if file == "" || ev.LineStart <= 0 {
		return false
	}
	base := filepath.Base(file)
	if base == "" || base == "." || base == "/" {
		return false
	}
	short := fmt.Sprintf("%s:%d", base, ev.LineStart)
	if ev.LineEnd > ev.LineStart {
		short = fmt.Sprintf("%s:%d-%d", base, ev.LineStart, ev.LineEnd)
	}
	if short == location || !preEmitDisplaySurfaceAppears(short, visible) {
		return false
	}
	label := currentSourceCitationSupplementLabel(ev)
	return label == "" || preEmitDisplaySurfaceAppears(label, visible)
}

func answerDocumentHasOutOfRangeCitationRefs(doc *types.AnswerDocumentV2) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		for _, item := range block.Items {
			for _, ref := range types.AnswerBlockItemCitationRefs(item) {
				if ref >= len(doc.Citations) {
					return true
				}
			}
		}
	}
	return false
}

func currentSourceCitationSupplementVisibleHit(ev types.EvidenceItem, visible string) bool {
	// This document-wide supplement is allowed to recover a specifically
	// mentioned evidence identity, not every row from a mentioned file. The
	// ordinary item matcher also treats an exact source filename as a useful
	// local row-selection signal; applying that rule to the whole document
	// makes one `cmd/root.go` mention authorize unrelated functions from the
	// same file. Keep only producer-stamped identities and surface terms here.
	for _, endpoint := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
		if preEmitCodeSurfaceAppearsVerbatim(endpoint, visible) {
			return true
		}
	}
	if preEmitItemSurfaceMentionsEvidenceSurfaceTerm("", visible, ev) {
		return true
	}
	note := currentSourceCitationSupplementNote(ev)
	if note != "" && types.AnswerCodeSurfaceAppearsInText(visible, note) {
		return true
	}
	return ev.LoadBearingSummary &&
		strings.TrimSpace(ev.Summary) != "" &&
		types.AnswerCodeSurfaceAppearsInText(visible, ev.Summary)
}

func currentSourceEvidenceCitable(ev types.EvidenceItem) bool {
	if ev.GroundingStatus == types.GroundingUngrounded ||
		strings.TrimSpace(ev.Source) == "" ||
		ev.LineStart <= 0 {
		return false
	}
	switch ev.Origin {
	case types.ClaimOriginLog, types.ClaimOriginPerf:
		return false
	}
	switch ev.Scope {
	case types.ScopeLine, types.ScopeLineRange, types.ScopeSection:
		return true
	default:
		return false
	}
}

func currentSourceRequiredFileSet(ctx *types.BusContext) map[string]bool {
	out := map[string]bool{}
	if ctx == nil || ctx.AnalysisIR == nil {
		return out
	}
	for _, hint := range ctx.AnalysisIR.RequestModel.AnalyzerHints.RequiredFileHints {
		path := strings.TrimSpace(strings.ReplaceAll(hint.Path, `\`, `/`))
		if path == "" {
			continue
		}
		out[strings.ToLower(path)] = true
	}
	return out
}

func currentSourceCitationSupplementScore(ev types.EvidenceItem, visible string, required map[string]bool) int {
	score := 0
	if currentSourceCitationSupplementVisibleHit(ev, visible) {
		score += 100
	}
	source := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(ev.Source, `\`, `/`)))
	if required[source] {
		score += 70
	}
	switch ev.Salience {
	case types.SalienceLoadBearing:
		score += 40
	case types.SalienceExhaustListed:
		score += 30
	case types.SalienceSupporting:
		score += 15
	}
	switch ev.Kind {
	case types.EvidenceDirect, types.EvidenceMechanism, types.EvidenceConditional:
		score += 12
	case types.EvidenceRegistration, types.EvidenceRelationship:
		score += 8
	}
	switch ev.AnchorKind {
	case types.AnchorDefinition, types.AnchorInitializer, types.AnchorAssignment:
		score += 8
	case types.AnchorCall, types.AnchorCondition, types.AnchorReturn:
		score += 5
	}
	if currentSourceCitationSupplementNote(ev) != "" {
		score += 5
	}
	return score
}

func currentSourceCitationSupplementTitle(zh bool, n int) string {
	if zh {
		return fmt.Sprintf("系统按已验证证据补充关键源码锚点（%d）", n)
	}
	return fmt.Sprintf("System-verified source anchor supplement (%d)", n)
}

func currentSourceCitationSupplementColumns(zh bool) []string {
	if zh {
		return []string{"位置", "源码锚点"}
	}
	return []string{"Location", "Source anchor"}
}

func currentSourceCitationSupplementCells(ev types.EvidenceItem, zh bool) []string {
	return []string{
		currentSourceEvidenceLocation(ev),
		currentSourceCitationSupplementLabel(ev),
	}
}

func currentSourceCitationSupplementNote(ev types.EvidenceItem) string {
	return strings.TrimSpace(types.EvidenceAuthoritativeSurfaceText(ev, false))
}

func currentSourceEvidenceLocation(ev types.EvidenceItem) string {
	file := strings.TrimSpace(ev.Source)
	if file == "" || ev.LineStart <= 0 {
		return ""
	}
	if ev.LineEnd > ev.LineStart {
		return fmt.Sprintf("%s:%d-%d", file, ev.LineStart, ev.LineEnd)
	}
	return fmt.Sprintf("%s:%d", file, ev.LineStart)
}

func currentSourceCitationSupplementLabel(ev types.EvidenceItem) string {
	for _, s := range []string{ev.AnchorSymbol, ev.Subject, ev.Object, ev.OwnerSymbol} {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return currentSourceEvidenceLocation(ev)
}

func nextCurrentSourceCitationSupplementBlockID(doc *types.AnswerDocumentV2) string {
	base := "current-source-anchor-supplement"
	used := make(map[string]bool, len(doc.Blocks))
	for _, block := range doc.Blocks {
		if id := strings.TrimSpace(block.ID); id != "" {
			used[id] = true
		}
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		id := fmt.Sprintf("%s-%d", base, i)
		if !used[id] {
			return id
		}
	}
}

func preCheckSummaryLeadBlock(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if doc == nil || view == nil || !viewRequiresSummaryBlock(view) || len(doc.Blocks) == 0 {
		return nil
	}
	firstRenderable := -1
	summaryAt := -1
	for i, block := range doc.Blocks {
		if !answerBlockHasRenderableSurface(block) {
			continue
		}
		if firstRenderable < 0 {
			firstRenderable = i
		}
		if block.Kind == types.BlockSummary && summaryAt < 0 {
			summaryAt = i
		}
	}
	if summaryAt < 0 || firstRenderable < 0 || summaryAt == firstRenderable {
		return nil
	}
	return []emitFixHint{{
		Field:         "blocks[]",
		ExpectedShape: "place the required summary block first in blocks[] before principal lists, tables, sections, diagrams, or caveats",
		Reason:        "the summary block is the answer lead-in; rendering it after detail blocks makes the user-facing answer read backwards even when the facts and citations are correct.",
	}}
}

func viewRequiresSummaryBlock(view *types.AnswerSemanticView) bool {
	if view == nil {
		return false
	}
	for _, req := range view.RequiredBlocks {
		if req.Kind == types.BlockSummary && req.Required {
			return true
		}
	}
	return false
}

func answerBlockHasRenderableSurface(block types.AnswerBlock) bool {
	if strings.TrimSpace(block.Text) != "" ||
		strings.TrimSpace(block.Title) != "" ||
		len(block.Columns) > 0 ||
		len(block.Items) > 0 ||
		block.Diagram != nil {
		return true
	}
	return false
}

func preCheckItemCitationAlignment(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctxOpt ...*types.BusContext) []emitFixHint {
	return preCheckItemCitationAlignmentWithContext(doc, view, newPreEmitCheckContext(ctxOpt...))
}

func preCheckItemCitationAlignmentWithContext(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return nil
	}
	type mismatch struct {
		blockID    string
		itemID     string
		label      string
		cite       string
		candidates []string
	}
	var mismatches []mismatch
	for _, b := range doc.Blocks {
		if !preEmitBlockRendersItemSurface(b.Kind) {
			continue
		}
		if preEmitBlockUsesNonSymbolLabelSurface(b, view) {
			continue
		}
		for _, item := range b.Items {
			label := strings.TrimSpace(item.Label)
			if label == "" {
				continue
			}
			text := preEmitItemNonLabelSurface(item)
			if !preEmitLabelNeedsCitationAlignment(label) &&
				!preEmitItemMatchesPrincipalAggregateMemberWithContext(pctx, label, text) {
				continue
			}
			if item.CitationRef < 0 || item.CitationRef >= len(doc.Citations) {
				continue
			}
			cit := pctx.canonicalCitation(doc.Citations[item.CitationRef])
			if callable, line, ok := preEmitCallableLineLabelParts(label); ok &&
				cit.Line == line && preEmitCallableSurfaceOwnsCitationWithContext(pctx, callable, cit) {
				continue
			}
			if types.AnswerLocationLabelMatchesCitation(label, cit) {
				continue
			}
			if preEmitEnumerationDirectoryLabelCitationScoped(b, label, cit) {
				continue
			}
			if preEmitCitationEnclosingFunctionSupportsLabel(label, cit) {
				continue
			}
			if preEmitCitationEnclosingFunctionConflictsWithQualifiedLabel(label, cit) {
				mismatches = append(mismatches, mismatch{
					blockID:    b.ID,
					itemID:     item.ID,
					label:      label,
					cite:       fmt.Sprintf("%s:%d", strings.TrimSpace(cit.File), cit.Line),
					candidates: preEmitAlignedCandidateCitationLocationsForLabelWithContext(pctx, label, text, 4),
				})
				continue
			}
			if preEmitCitationSupportsAggregateItemWithContext(pctx, label, text, cit) {
				continue
			}
			if surface, ok := types.ParseAnswerSourceLocationSurface(label); ok {
				if types.AnswerSourceLocationSurfaceMatchesCitation(surface, cit) {
					continue
				}
				mismatches = append(mismatches, mismatch{
					blockID:    b.ID,
					itemID:     item.ID,
					label:      label,
					cite:       fmt.Sprintf("%s:%d", strings.TrimSpace(cit.File), cit.Line),
					candidates: preEmitAlignedCandidateCitationLocationsForLabelWithContext(pctx, label, text, 4),
				})
				continue
			}
			evidence, found := pctx.citedEvidenceItems(cit)
			if !found {
				candidates := preEmitAlignedCandidateCitationLocationsForAggregateItemWithContext(pctx, label, text, 4)
				if len(candidates) == 0 && !preEmitItemMatchesPrincipalAggregateMemberWithContext(pctx, label, text) {
					continue
				}
				mismatches = append(mismatches, mismatch{
					blockID:    b.ID,
					itemID:     item.ID,
					label:      label,
					cite:       fmt.Sprintf("%s:%d", strings.TrimSpace(cit.File), cit.Line),
					candidates: candidates,
				})
				continue
			}
			if preEmitDecoratedItemLabelMatchesAnyEvidenceEndpoint(label, text, evidence) ||
				preEmitLabelMatchesAnyEvidenceEndpoint(label, evidence) {
				continue
			}
			if candidates := preEmitAlignedCandidateCitationLocationsForAggregateItemWithContext(pctx, label, text, 4); len(candidates) > 0 {
				mismatches = append(mismatches, mismatch{
					blockID:    b.ID,
					itemID:     item.ID,
					label:      label,
					cite:       fmt.Sprintf("%s:%d", strings.TrimSpace(cit.File), cit.Line),
					candidates: candidates,
				})
				continue
			}
			mismatches = append(mismatches, mismatch{
				blockID:    b.ID,
				itemID:     item.ID,
				label:      label,
				cite:       fmt.Sprintf("%s:%d", strings.TrimSpace(cit.File), cit.Line),
				candidates: preEmitAlignedCandidateCitationLocationsForLabelWithContext(pctx, label, text, 4),
			})
		}
	}
	if len(mismatches) == 0 {
		return nil
	}
	parts := make([]string, 0, len(mismatches))
	for _, m := range mismatches {
		part := fmt.Sprintf("block=%q item=%q label=%q current_citation=%s", m.blockID, m.itemID, m.label, m.cite)
		if len(m.candidates) > 0 {
			part += " candidate_citations=[" + strings.Join(m.candidates, ", ") + "]"
		} else {
			part += " candidate_citations=[]"
		}
		if candidates := preEmitItemCitationCandidateEvidenceRows(pctx, m.candidates, 8); len(candidates) > 0 {
			if raw, err := json.Marshal(candidates); err == nil {
				part += " candidate_evidence=" + string(raw)
			}
		} else {
			part += " candidate_evidence=[]"
		}
		parts = append(parts, part)
	}
	return []emitFixHint{{
		Field:          "blocks[].items[].citation_ref",
		RetryCompanion: true,
		ExpectedShape: "each symbol-like item label must cite the evidence line whose subject/object/anchor names that same label; each source-location label must cite that exact file:line. current_citation is INVALID, not a target. candidate_evidence entries pair an executable accepted evidence_id with its exact candidate citation; when one supports the item, replace evidence_ids with the model-selected ID and omit manual citation indexes. Otherwise use a candidate_citations entry when present, or change the label to an endpoint actually present at current_citation: " +
			strings.Join(parts, "; "),
		Reason: "list item labels and citation_ref values must stay aligned; adjacent call-chain hops or nearby source locations cannot borrow each other's citations.",
	}}
}

// preEmitItemCitationCandidateEvidenceRows turns already-selected soft
// candidate locations into executable, stable evidence choices. The location
// producer remains authoritative for candidate selection; this helper merely
// joins those exact locations back to citable current-source EvidenceItems.
// It neither scores nor chooses a candidate and never reads request prose.
type preEmitItemCitationCandidateEvidence struct {
	EvidenceID   string           `json:"evidence_id"`
	Citation     string           `json:"citation"`
	ClaimForm    types.ClaimForm  `json:"claim_form,omitempty"`
	AnchorKind   types.AnchorKind `json:"anchor_kind,omitempty"`
	Subject      string           `json:"subject,omitempty"`
	Object       string           `json:"object,omitempty"`
	AnchorSymbol string           `json:"anchor_symbol,omitempty"`
	OwnerSymbol  string           `json:"owner_symbol,omitempty"`
}

func preEmitItemCitationCandidateEvidenceRows(pctx *preEmitCheckContext, locations []string, limit int) []preEmitItemCitationCandidateEvidence {
	if pctx == nil || len(locations) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 8
	}
	locationOrder := make(map[string]int, len(locations))
	canonicalLocation := make(map[string]string, len(locations))
	for _, raw := range locations {
		surface, ok := types.ParseAnswerSourceLocationSurface(raw)
		if !ok || surface.File == "" || surface.LineStart <= 0 {
			continue
		}
		cit := pctx.canonicalCitation(types.Citation{File: surface.File, Line: surface.LineStart, LineEnd: surface.LineEnd})
		key := preEmitCitationLocationKey(cit)
		if key == "" {
			continue
		}
		if _, exists := locationOrder[key]; exists {
			continue
		}
		locationOrder[key] = len(locationOrder)
		canonicalLocation[key] = fmt.Sprintf("%s:%d", strings.TrimSpace(cit.File), cit.Line)
	}
	if len(locationOrder) == 0 {
		return nil
	}

	byID := preEmitCurrentSourceEvidenceByID(pctx)
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	buckets := make([][]preEmitItemCitationCandidateEvidence, len(locationOrder))
	for _, id := range ids {
		ev := byID[id]
		cit, ok := preEmitCitationForItemEvidence(ev, pctx)
		if !ok {
			continue
		}
		key := preEmitCitationLocationKey(cit)
		order, selected := locationOrder[key]
		if !selected {
			continue
		}
		buckets[order] = append(buckets[order], preEmitItemCitationCandidateEvidence{
			EvidenceID:   id,
			Citation:     canonicalLocation[key],
			ClaimForm:    types.ClaimFormOf(ev),
			AnchorKind:   ev.AnchorKind,
			Subject:      strings.TrimSpace(ev.Subject),
			Object:       strings.TrimSpace(ev.Object),
			AnchorSymbol: strings.TrimSpace(ev.AnchorSymbol),
			OwnerSymbol:  strings.TrimSpace(ev.OwnerSymbol),
		})
	}
	out := make([]preEmitItemCitationCandidateEvidence, 0, min(limit, len(ids)))
	// Round-robin by candidate location so several corroborating rows at the
	// first location cannot consume the bound and hide later exact locations.
	for depth := 0; ; depth++ {
		added := false
		for _, bucket := range buckets {
			if depth >= len(bucket) {
				continue
			}
			out = append(out, bucket[depth])
			added = true
			if len(out) >= limit {
				return out
			}
		}
		if !added {
			break
		}
	}
	return out
}

func preEmitBlockRendersItemSurface(kind types.AnswerBlockKind) bool {
	return types.AnswerBlockKindRendersStructuredItems(kind)
}

// normalizeScalarCodeIdentityCitationRefsWithContext aligns the hidden
// citation carrier of a scalar block with the scalar's exact typed code
// identity. Scalar blocks render block.Text, not item.Label, so the ordinary
// structured-item alignment pass cannot see this surface. The repair is
// intentionally narrow: it requires a source-code claim form plus a single
// ASCII code-identity token. Numeric/literal, external-observation,
// precedence, absence and free-text scalars remain outside this lane.
func normalizeScalarCodeIdentityCitationRefsWithContext(doc *types.AnswerDocumentV2, ctx *types.BusContext, pctx *preEmitCheckContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		surface, ok := preEmitScalarCodeIdentitySurface(*block)
		if !ok {
			continue
		}
		candidate, candidateOK := preEmitUniqueCandidateCitationForItemWithContext(pctx, surface, "")
		candidateRef := -1
		if candidateOK {
			candidateRef = appendOrReusePreEmitCitation(doc, candidate)
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			if item.CitationRef < 0 || item.CitationRef >= len(doc.Citations) {
				continue
			}
			current := pctx.canonicalCitation(doc.Citations[item.CitationRef])
			if preEmitScalarCodeIdentityCitationAligned(pctx, surface, current) {
				continue
			}
			if candidateRef >= 0 {
				if item.CitationRef != candidateRef {
					item.CitationRef = candidateRef
					fixed++
				}
				continue
			}
			// Detach only when typed evidence makes the mismatch provable:
			// either the current location resolves to a different endpoint, or
			// the requested scalar has multiple grounded candidates and no
			// unique safe rebind. Unknown/unindexed citations remain fail-open.
			_, currentKnown := pctx.citedEvidenceItems(current)
			ambiguousCandidates := len(preEmitCandidateCitationLocationsForLabelWithContext(pctx, surface, 2)) > 0
			if !currentKnown && !ambiguousCandidates {
				continue
			}
			item.CitationRef = -1
			pctx.recordDetachedCitationItem(block.ID, item.ID, surface)
			fixed++
		}
	}
	return fixed
}

func preEmitItemHasValidEvidenceIdentity(item types.AnswerBlockItem, pctx *preEmitCheckContext) bool {
	ids := normalizeAnswerItemEvidenceIDs(item.EvidenceIDs)
	if len(ids) == 0 || strings.TrimSpace(item.SourceInventoryRowID) != "" {
		return false
	}
	byID := preEmitCurrentSourceEvidenceByID(pctx)
	for _, id := range ids {
		ev, ok := byID[id]
		if !ok {
			return false
		}
		if _, ok := preEmitCitationForItemEvidence(ev, pctx); !ok {
			return false
		}
	}
	return true
}

func preEmitScalarCodeIdentitySurface(block types.AnswerBlock) (string, bool) {
	if block.Kind != types.BlockScalar || !preEmitScalarHasSourceCodeClaim(block) {
		return "", false
	}
	surface := strings.TrimSpace(block.Text)
	if !types.IsCodeIdentitySurface(surface) {
		return "", false
	}
	hasASCIIAlpha := false
	for _, r := range surface {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasASCIIAlpha = true
			break
		}
	}
	if !hasASCIIAlpha {
		return "", false
	}
	return surface, true
}

func preEmitScalarHasSourceCodeClaim(block types.AnswerBlock) bool {
	for _, use := range block.ClaimUses {
		switch use.ClaimForm {
		case types.ClaimDefinitionFact,
			types.ClaimCallEdge,
			types.ClaimGuardCondition,
			types.ClaimAssignmentFact,
			types.ClaimReturnFact,
			types.ClaimImportEdge:
			return true
		}
	}
	return false
}

func preEmitScalarCodeIdentityCitationAligned(pctx *preEmitCheckContext, surface string, cit types.Citation) bool {
	if preEmitItemCitationAlignedWithContext(pctx, surface, "", cit) {
		return true
	}
	return preEmitCodeSurfaceAppearsVerbatim(surface, cit.Quote)
}

// normalizeScalarLiteralCitationRefsWithContext binds an atomic scalar value
// to a source citation whose exact line visibly carries that value. This is the
// literal-value companion to normalizeScalarCodeIdentityCitationRefsWithContext:
// the latter resolves symbol identities, while this lane handles values such as
// 50, false, "debug", or 4.6ms. It consumes only typed block kind/claim forms,
// exact citation quotes, and grounded EvidenceItem fields; it never reads the
// request or model-authored prose outside the scalar block's typed value slot.
//
// Derived aggregates and external observations deliberately stay outside this
// lane: their value may be correct without appearing in any source line, and
// their own typed carriers are the authority.
func normalizeScalarLiteralCitationRefsWithContext(doc *types.AnswerDocumentV2, ctx *types.BusContext, pctx *preEmitCheckContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		value, ok := preEmitAtomicScalarLiteralSurface(*block)
		if !ok {
			continue
		}
		// A principal aggregate value is derived from the investigator's
		// accepted structured handoff. It is not a source literal merely
		// because an unrelated evidence line happens to contain the same
		// number or token. Keep that typed authority lane out of the global
		// source-literal search; aggregate support validation remains
		// responsible for the model-selected citation.
		if preEmitScalarLiteralIsPrincipalAggregateValue(pctx, value) {
			continue
		}
		candidate, candidateOK := preEmitPreferredScalarLiteralCitation(doc, pctx, *block, value)
		candidateRef := -1
		if candidateOK {
			candidateRef = appendOrReusePreEmitCitation(doc, candidate)
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			if item.CitationRef < 0 || item.CitationRef >= len(doc.Citations) {
				continue
			}
			current := pctx.canonicalCitation(doc.Citations[item.CitationRef])
			if preEmitScalarLiteralAppearsOnCitation(value, current) {
				continue
			}
			if candidateRef >= 0 {
				if item.CitationRef != candidateRef {
					item.CitationRef = candidateRef
					fixed++
				}
				continue
			}
			// Only detach a mismatch that the typed evidence index can prove.
			// An unreadable/unindexed current-source citation remains fail-open.
			if _, currentKnown := pctx.citedEvidenceItems(current); !currentKnown {
				continue
			}
			item.CitationRef = -1
			pctx.recordDetachedCitationItem(block.ID, item.ID, value)
			fixed++
		}
	}
	return fixed
}

func preEmitScalarLiteralIsPrincipalAggregateValue(pctx *preEmitCheckContext, value string) bool {
	if pctx == nil || pctx.ctx == nil {
		return false
	}
	facts := pctx.stableAggregateFactsForCheck()
	if len(facts) == 0 {
		return false
	}
	var rm *types.RequestModel
	if pctx.ctx.AnalysisIR != nil {
		rm = &pctx.ctx.AnalysisIR.RequestModel
		facts = types.NormalizeAggregateFactRolesForRequest(facts, rm)
	}
	for idx, fact := range facts {
		// The effective aggregate role is request-aware. Completion may retain an
		// omitted raw role while exact typed relation/source-inventory authority
		// makes the fact principal for this request. Every other aggregate
		// consumer uses this derivation; checking the raw role here alone would
		// reinterpret a derived count as a source literal and bind an unrelated
		// line that merely contains the same number.
		role := types.NormalizeAnswerAggregateRole(fact.Role)
		if rm != nil {
			role = types.AnswerAggregateFactRoleForRequest(fact, rm)
		}
		if role != types.AnswerAggregateRolePrincipalAnswer ||
			!preEmitScalarLiteralMatchesAggregateFact(value, fact) {
			continue
		}
		effectiveFact := fact
		effectiveFact.Role = role
		if !preEmitAggregateFactRequiresVisibleValue(pctx.ctx, facts, idx, effectiveFact) {
			continue
		}
		// This is a retention boundary, not principal-contract admission. An
		// unproved derived value is still not a source literal: withholding
		// source authority must not rebind its model-selected citation to an
		// unrelated line containing the same value. Aggregate validators retain
		// responsibility for the proposed value and its evidence.
		return true
	}
	return false
}

func preEmitScalarLiteralMatchesAggregateFact(value string, fact types.AnswerAggregateFact) bool {
	value = strings.TrimSpace(value)
	factValue := strings.TrimSpace(fact.Value)
	if value == "" || factValue == "" {
		return false
	}
	if value == factValue {
		return true
	}
	unit := strings.TrimSpace(fact.Unit)
	return unit != "" && (value == factValue+unit || value == factValue+" "+unit)
}

func preEmitAtomicScalarLiteralSurface(block types.AnswerBlock) (string, bool) {
	if block.Kind != types.BlockScalar || !preEmitScalarHasLiteralSourceClaim(block) {
		return "", false
	}
	value := strings.TrimSpace(block.Text)
	if len(value) >= 2 && strings.HasPrefix(value, "`") && strings.HasSuffix(value, "`") && !strings.HasPrefix(value, "```") {
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(value, "`"), "`"))
	}
	if value == "" || strings.ContainsAny(value, "\r\n") || len(value) > 256 {
		return "", false
	}
	// Unquoted whitespace means the scalar block contains explanatory prose,
	// not one atomic value. Quoted source literals may legitimately contain it.
	quoted := len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') ||
		(value[0] == '\'' && value[len(value)-1] == '\''))
	if !quoted && strings.IndexFunc(value, func(r rune) bool { return r == ' ' || r == '\t' }) >= 0 {
		return "", false
	}
	return value, true
}

func preEmitScalarHasLiteralSourceClaim(block types.AnswerBlock) bool {
	for _, use := range block.ClaimUses {
		switch use.ClaimForm {
		case types.ClaimDefinitionFact,
			types.ClaimAssignmentFact,
			types.ClaimReturnFact,
			types.ClaimLiteralValueFact:
			return true
		case types.ClaimExternalObservation,
			types.ClaimAbsenceFact:
			return false
		}
	}
	return false
}

func preEmitScalarLiteralAppearsOnCitation(value string, cit types.Citation) bool {
	return preEmitAggregateScalarValueAppears(value, strings.TrimSpace(cit.Quote))
}

// preEmitPreferredScalarLiteralCitation selects one value-bearing source by
// typed authority, not raw token cardinality. The same literal can legitimately
// occur at a definition, a config example, and a registration note; lower-
// authority corroboration must not make the source definition unusable. Equal
// highest-authority candidates remain fail-closed.
func preEmitPreferredScalarLiteralCitation(doc *types.AnswerDocumentV2, pctx *preEmitCheckContext, block types.AnswerBlock, value string) (types.Citation, bool) {
	type rankedCitation struct {
		cit   types.Citation
		score int
	}
	seen := map[string]rankedCitation{}
	add := func(cit types.Citation, score int) {
		cit = pctx.canonicalCitation(cit)
		key := preEmitCitationLocationKey(cit)
		if key == "" {
			return
		}
		if current, ok := seen[key]; !ok || score > current.score {
			seen[key] = rankedCitation{cit: cit, score: score}
		}
	}
	if doc != nil {
		for _, cit := range doc.Citations {
			canonical := pctx.canonicalCitation(cit)
			if preEmitScalarLiteralAppearsOnCitation(value, canonical) {
				add(canonical, 10)
			}
		}
	}
	for _, ev := range pctx.evidenceItems() {
		if ev.GroundingStatus == types.GroundingUngrounded || strings.TrimSpace(ev.Source) == "" || ev.LineStart <= 0 {
			continue
		}
		claim := types.ClaimFormOf(ev)
		if claim == types.ClaimExternalObservation || claim == types.ClaimAbsenceFact {
			continue
		}
		typedSurfaces := []string{
			ev.Snippet,
			types.EvidenceAuthoritativeSurfaceText(ev, false),
			ev.Subject,
			ev.Object,
			ev.Condition,
		}
		typedMatch := false
		for _, surface := range typedSurfaces {
			if preEmitAggregateScalarValueAppears(value, surface) {
				typedMatch = true
				break
			}
		}
		summaryMatch := ev.LoadBearingSummary && preEmitAggregateScalarValueAppears(value, ev.Summary)
		cit := pctx.canonicalCitation(types.Citation{File: ev.Source, Line: ev.LineStart, LineEnd: ev.LineEnd})
		lineMatch := preEmitScalarLiteralAppearsOnCitation(value, cit)
		if !typedMatch && !summaryMatch && !lineMatch {
			continue
		}
		add(cit, preEmitScalarLiteralEvidenceAuthorityScore(block, ev, claim, lineMatch, typedMatch, summaryMatch))
	}
	bestScore := -1
	var best types.Citation
	ties := 0
	for _, candidate := range seen {
		switch {
		case candidate.score > bestScore:
			bestScore = candidate.score
			best = candidate.cit
			ties = 1
		case candidate.score == bestScore:
			ties++
		}
	}
	if bestScore < 0 || ties != 1 {
		return types.Citation{}, false
	}
	return best, true
}

func preEmitScalarLiteralEvidenceAuthorityScore(block types.AnswerBlock, ev types.EvidenceItem, claim types.ClaimForm, lineMatch, typedMatch, summaryMatch bool) int {
	score := 20
	if lineMatch {
		score += 100
	}
	if typedMatch {
		score += 40
	}
	if summaryMatch {
		score += 5
	}
	switch claim {
	case types.ClaimLiteralValueFact:
		score += 90
	case types.ClaimDefinitionFact, types.ClaimAssignmentFact, types.ClaimReturnFact:
		score += 70
	case types.ClaimPrecedenceRole:
		score += 20
	case types.ClaimTextReferenceFact:
		score += 10
	}
	for _, use := range block.ClaimUses {
		if use.ClaimForm == claim {
			score += 15
			break
		}
	}
	switch ev.AnchorKind {
	case types.AnchorStringLiteral:
		score += 20
	case types.AnchorDefinition, types.AnchorAssignment, types.AnchorInitializer, types.AnchorReturn:
		score += 10
	}
	switch ev.Salience {
	case types.SalienceLoadBearing:
		score += 6
	case types.SalienceExhaustListed:
		score += 4
	case types.SalienceSupporting:
		score += 2
	}
	return score
}

func normalizeItemCitationRefsByUniqueLabelCitation(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext) int {
	return normalizeItemCitationRefsByUniqueLabelCitationWithContext(doc, view, ctx, newPreEmitCheckContext(ctx))
}

// normalizeItemCitationRefsBySourceInventoryRowIDWithContext binds the
// model's exact typed row identity to its compiler-owned citation. It never
// reads the block title, item prose, request text, or language-specific
// keywords. Later generic citation repair passes see the resulting exact
// source row as already aligned and therefore cannot move it to a same-name
// sibling declaration.
func normalizeItemCitationRefsBySourceInventoryRowIDWithContext(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || ctx == nil || ctx.AnalysisIR == nil || !sourceInventoryPrincipalAnswerIsModelOwned(ctx) {
		return 0
	}
	rows := preEmitSourceInventoryRowsByID(ctx)
	if len(rows) == 0 {
		return 0
	}
	return normalizeItemCitationRefsBySourceInventoryRows(doc, rows)
}

func normalizeItemCitationRefsBySourceInventoryRows(doc *types.AnswerDocumentV2, rows map[string]types.EnumerationDisplayRow) int {
	if doc == nil || len(rows) == 0 {
		return 0
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if block.SurfaceRole != types.SurfacePrincipal || !principalEnumerationBlockCanCarryRows(*block) {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			rowID := strings.TrimSpace(item.SourceInventoryRowID)
			if rowID == "" {
				continue
			}
			row, ok := rows[rowID]
			if !ok {
				continue
			}
			if !row.HasCitation || strings.TrimSpace(row.Source) == "" || row.LineStart <= 0 {
				if len(types.AnswerBlockItemCitationRefs(*item)) > 0 {
					types.SetAnswerBlockItemCitationRefs(item, nil)
					fixed++
				}
				continue
			}
			ref := appendOrReusePreEmitCitation(doc, types.Citation{File: row.Source, Line: row.LineStart, LineEnd: row.LineEnd})
			if ref >= 0 && ref != item.CitationRef {
				item.CitationRef = ref
				fixed++
			}
		}
	}
	return fixed
}

// normalizeItemCitationRefsByEvidenceIDWithContext maps the model-selected
// stable current-source evidence identities to citation indexes. It is a
// carrier-only repair: the item text, label, cells, role, ordering, and block
// ownership remain untouched, and no evidence identity is inferred from any
// visible prose.
func normalizeItemCitationRefsByEvidenceIDWithContext(doc *types.AnswerDocumentV2, pctx *preEmitCheckContext) int {
	if doc == nil || pctx == nil {
		return 0
	}
	byID := preEmitCurrentSourceEvidenceByID(pctx)
	if len(byID) == 0 {
		return 0
	}
	fixed := 0
	for bi := range doc.Blocks {
		for ii := range doc.Blocks[bi].Items {
			item := &doc.Blocks[bi].Items[ii]
			ids := normalizeAnswerItemEvidenceIDs(item.EvidenceIDs)
			if len(ids) == 0 || strings.TrimSpace(item.SourceInventoryRowID) != "" {
				continue
			}
			refs := make([]int, 0, len(ids))
			valid := true
			for _, id := range ids {
				ev, ok := byID[id]
				if !ok {
					valid = false
					break
				}
				cit, ok := preEmitCitationForItemEvidence(ev, pctx)
				if !ok {
					valid = false
					break
				}
				if ref := appendOrReusePreEmitCitation(doc, cit); ref >= 0 {
					refs = append(refs, ref)
				}
			}
			if !valid || len(refs) == 0 {
				continue
			}
			refs = dedupPreEmitCitationRefs(refs)
			if preEmitCitationRefSetsEqual(types.AnswerBlockItemCitationRefs(*item), refs) {
				continue
			}
			types.SetAnswerBlockItemCitationRefs(item, refs)
			fixed++
		}
	}
	return fixed
}

// normalizeSingleItemEvidenceIDByUniqueTypedLabelCandidate keeps an explicit
// item evidence carrier on the same typed code identity as the model-authored
// structured label. It repairs only the narrow case where one selected,
// citable current-source evidence ID names a different endpoint and exactly
// one other accepted evidence row names the label's code identity. Composite
// evidence sets, prose/display labels, ambiguous same-name rows, unknown IDs,
// and non-citable origins remain untouched. The visible item and its wording
// are never changed.
func normalizeSingleItemEvidenceIDByUniqueTypedLabelCandidate(doc *types.AnswerDocumentV2, pctx *preEmitCheckContext) int {
	if doc == nil || pctx == nil {
		return 0
	}
	byID := preEmitCurrentSourceEvidenceByID(pctx)
	if len(byID) == 0 {
		return 0
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	fixed := 0
	for bi := range doc.Blocks {
		for ii := range doc.Blocks[bi].Items {
			item := &doc.Blocks[bi].Items[ii]
			selected := normalizeAnswerItemEvidenceIDs(item.EvidenceIDs)
			label := strings.TrimSpace(item.Label)
			if len(selected) != 1 || strings.TrimSpace(item.SourceInventoryRowID) != "" ||
				!types.IsCodeIdentitySurface(label) {
				continue
			}
			current, ok := byID[selected[0]]
			if !ok {
				continue
			}
			if _, citable := preEmitCitationForItemEvidence(current, pctx); !citable {
				continue
			}
			if preEmitStructuredLabelMatchesTypedEvidenceIdentity(label, current) {
				continue
			}

			candidateID := ""
			ambiguous := false
			for _, id := range ids {
				ev := byID[id]
				if _, citable := preEmitCitationForItemEvidence(ev, pctx); !citable ||
					!preEmitStructuredLabelMatchesTypedEvidenceIdentity(label, ev) {
					continue
				}
				if candidateID != "" {
					ambiguous = true
					break
				}
				candidateID = id
			}
			if ambiguous || candidateID == "" || candidateID == selected[0] {
				continue
			}
			item.EvidenceIDs = []string{candidateID}
			fixed++
		}
	}
	return fixed
}

func preEmitStructuredLabelMatchesTypedEvidenceIdentity(label string, ev types.EvidenceItem) bool {
	label = strings.TrimSpace(label)
	if label == "" || !types.IsCodeIdentitySurface(label) {
		return false
	}
	if _, _, qualified := preEmitQualifiedCodeSurfaceParts(label); qualified {
		matched, handled := preEmitQualifiedCodeSurfaceMatchesEvidence(label, ev)
		return handled && matched
	}
	for _, endpoint := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
		if preEmitCodeSurfaceMatches(label, endpoint) {
			return true
		}
	}
	return false
}

// preCheckItemEvidenceIdentity rejects explicit, schema-validated ID carriers
// that cannot be resolved to citable current-source evidence. It also enforces
// B1224 only for an item whose pre-normalize model-owned citation indexes were
// all proven replaceable by accepted evidence identities. An uncited item, an
// unsupported aggregate/source-inventory carrier, or a citation introduced by
// deterministic repair never creates this obligation.
func preCheckItemEvidenceIdentity(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil {
		return nil
	}
	byID := preEmitCurrentSourceEvidenceByID(pctx)
	var out []emitFixHint
	for bi := range doc.Blocks {
		for ii := range doc.Blocks[bi].Items {
			item := doc.Blocks[bi].Items[ii]
			ids := normalizeAnswerItemEvidenceIDs(item.EvidenceIDs)
			field := fmt.Sprintf("blocks[%d].items[%d].evidence_ids", bi, ii)
			if len(ids) == 0 && view != nil && view.ItemEvidenceIdentityAvailable &&
				strings.TrimSpace(item.SourceInventoryRowID) == "" &&
				item.CitationRefsEvidenceIDAdoptionRequired {
				out = append(out, preEmitTypedItemEvidenceIdentityHint(
					field,
					"copy the exact accepted current-source evidence= ID(s) supporting this item and omit manual citation_ref/citation_refs; if the item is intentionally unsupported, remove its citation indexes instead of guessing an ID",
					"a model-submitted item citation index is pool-position arithmetic, not stable evidence identity; current-source item citations must name the accepted evidence rows the model selected",
				))
				continue
			}
			if len(ids) == 0 {
				continue
			}
			if strings.TrimSpace(item.SourceInventoryRowID) != "" {
				out = append(out, preEmitTypedItemEvidenceIdentityHint(
					field,
					"use source_inventory_row_id alone for an item copied from Principal Enumeration Rows; otherwise remove source_inventory_row_id and retain only exact accepted current-source evidence IDs",
					"source_inventory_row_id and evidence_ids are two independent exact citation owners and cannot both select the same item",
				))
				continue
			}
			for _, id := range ids {
				ev, ok := byID[id]
				if ok {
					_, ok = preEmitCitationForItemEvidence(ev, pctx)
				}
				if ok {
					continue
				}
				out = append(out, preEmitTypedItemEvidenceIdentityHint(
					field,
					fmt.Sprintf("remove %q or replace it with an exact evidence= ID from a citable current-source handoff row supporting this item", id),
					"an explicit item evidence identity must resolve to one grounded current-source file:line row; runtime artifacts, ungrounded rows, and unknown IDs cannot become repository citations",
				))
				break
			}
		}
	}
	return out
}

func preEmitTypedItemEvidenceIdentityHint(field, expectedShape, reason string) emitFixHint {
	return emitFixHint{
		Field:         field,
		ExpectedShape: expectedShape,
		Reason:        reason,
		ForceHard:     true,
		HardSignal:    preEmitHardSignalTypedItemEvidenceIdentity,
	}
}

func preEmitCurrentSourceEvidenceByID(pctx *preEmitCheckContext) map[string]types.EvidenceItem {
	out := map[string]types.EvidenceItem{}
	if pctx == nil {
		return out
	}
	for _, ev := range pctx.evidenceItems() {
		id := strings.TrimSpace(ev.ID)
		if id == "" {
			id = strings.TrimSpace(types.StableEvidenceID(ev))
		}
		if id == "" {
			continue
		}
		if _, exists := out[id]; !exists {
			out[id] = ev
		}
	}
	return out
}

func preEmitCitationForItemEvidence(ev types.EvidenceItem, pctx *preEmitCheckContext) (types.Citation, bool) {
	if !ev.IsCitable() || !ev.Scope.IsLineShaped() || ev.LineStart <= 0 ||
		strings.TrimSpace(ev.Source) == "" || ev.Origin.IsLogDerived() ||
		types.RuntimeArtifactPathKind(ev.Source) != "" {
		return types.Citation{}, false
	}
	cit := types.Citation{
		File:    ev.Source,
		Line:    ev.LineStart,
		LineEnd: ev.LineEnd,
		Quote:   strings.TrimSpace(ev.Snippet),
	}
	if ev.Scope == types.ScopeLineRange && ev.LineEnd > ev.LineStart {
		cit.Scope = types.ScopeLineRange
	}
	if pctx != nil {
		cit = pctx.canonicalCitation(cit)
	}
	if strings.TrimSpace(cit.File) == "" || cit.Line <= 0 {
		return types.Citation{}, false
	}
	return cit, true
}

func preEmitSourceInventoryRowsByID(ctx *types.BusContext) map[string]types.EnumerationDisplayRow {
	return preEmitSourceInventoryRowsByIDFromSets(preEmitSourceInventoryTypedPrincipalSets(ctx))
}

func preEmitSourceInventoryRowsByIDFromSets(sets []types.EnumerationDisplaySet) map[string]types.EnumerationDisplayRow {
	out := map[string]types.EnumerationDisplayRow{}
	ambiguous := map[string]bool{}
	for _, set := range sets {
		for _, row := range set.Rows {
			id := strings.TrimSpace(row.RowID)
			if id == "" || ambiguous[id] {
				continue
			}
			if existing, ok := out[id]; ok && principalEnumerationRowIdentityKey(existing) != principalEnumerationRowIdentityKey(row) {
				delete(out, id)
				ambiguous[id] = true
				continue
			}
			out[id] = row
		}
	}
	return out
}

// preEmitSourceInventoryTypedPrincipalSets keeps the exact row IDs shown to the
// finalizer and the synthetic global roster in one registry. Prompt rows are
// admitted only when their typed source location/family equals a row in the
// synthetic roster, an exact observed repo-lens row, OR an exact grounded
// evidence identity at that source row. The observation arm is intentionally
// role-independent: a multi-syntax request can yield exact rows in sibling
// parser roles even when the analyzer's coarse target-role projection keeps
// only one role principal (for example Cangjie `foreign func` beside types, or
// ArkTS decorator-marked types beside functions). The aggregate row still has
// to pass the principal display-set compiler; this arm only corroborates its
// file/line/family identity. Model labels, request prose, block titles, and
// answer text never mint aliases. The synthetic set remains present to
// disambiguate equal labels across accepted partitions.
func preEmitSourceInventoryTypedPrincipalSets(ctx *types.BusContext) []types.EnumerationDisplaySet {
	if ctx == nil || ctx.Mutable == nil || ctx.AnalysisIR == nil {
		return nil
	}
	canonical := preEmitSourceInventoryCanonicalPrincipalSets(ctx)
	canonicalKeys := map[string]bool{}
	for _, set := range canonical {
		for _, row := range set.Rows {
			for _, key := range preEmitSourceInventoryRowAdmissionIdentityKeys(row) {
				canonicalKeys[key] = true
			}
		}
	}
	observedKeys := preEmitSourceInventoryObservedRowAdmissionIdentityKeys(ctx.Mutable.SourceInventoryObservation())
	observedDeclarationKeys := preEmitSourceInventoryObservedDeclarationIdentityKeys(ctx.Mutable.SourceInventoryObservation())
	var out []types.EnumerationDisplaySet
	pctx := newPreEmitCheckContext(ctx)
	if plan := answerSurfacePlan(ctx); plan != nil {
		for _, set := range types.CompileEnumerationDisplaySets(&ctx.AnalysisIR.RequestModel, plan) {
			filtered := set
			filtered.Rows = nil
			for _, row := range set.Rows {
				if preEmitSourceInventoryRowHasAdmissionIdentity(row, canonicalKeys) ||
					preEmitSourceInventoryRowHasAdmissionIdentity(row, observedKeys) ||
					observedDeclarationKeys[preEmitSourceInventoryDeclarationIdentityKey(row.Source, row.Member, row.SurfaceTerms)] ||
					preEmitSourceInventoryPromptRowHasExactGroundedEvidence(row, pctx) {
					filtered.Rows = append(filtered.Rows, row)
				}
			}
			if len(filtered.Rows) > 0 {
				out = append(out, filtered)
			}
		}
	}
	hasGlobal := false
	for _, set := range out {
		if principalEnumerationSetIsSourceInventoryPrincipalRows(set) {
			hasGlobal = true
			break
		}
	}
	if !hasGlobal {
		out = append(out, canonical...)
	}
	authority := BuildSourceInventoryAnswerPreEmitAuthority(ctx, preEmitStableAggregateFacts(ctx))
	return preEmitSourceInventoryProjectSyntheticRowBuckets(out, authority.View.PrincipalRows)
}

// preEmitSourceInventoryProjectSyntheticRowBuckets keeps a synthetic global
// roster's internal set label from becoming a reader-visible per-row bucket.
// A row may carry one exact construct family from parser/lens SurfaceTerms
// (for example "public class", "foreign func", or "extend"). In that narrow
// case the row-local typed family is the bucket authority. Rows with no family
// or more than one independent family remain on the global label so this path
// cannot guess how a multi-marker declaration should be partitioned.
//
// This projection reads neither request/model prose nor rendered table text.
// The set-level label and stable row IDs remain unchanged; only the row-local
// bucket used by exact source_inventory_row_id contracts is refined.
func preEmitSourceInventoryProjectSyntheticRowBuckets(sets []types.EnumerationDisplaySet, principalRows []types.SourceInventoryRow) []types.EnumerationDisplaySet {
	authoritativeFamilies := map[string]string{}
	for _, row := range principalRows {
		family := strings.TrimSpace(row.SurfaceFamily)
		file := strings.TrimSpace(row.Member.File)
		line := row.Member.Line
		if (file == "" || line <= 0) && strings.TrimSpace(row.Member.SupportRef) != "" {
			if _, location, ok := types.ParseAnswerSupportRefMemberLocation(row.Member.SupportRef); ok {
				file = location.File
				line = location.LineStart
			}
		}
		if family == "" || file == "" || line <= 0 {
			continue
		}
		key := preEmitNormalizeLocation(fmt.Sprintf("%s:%d", file, line)) + "\x00" +
			types.SourceInventorySurfaceTermKey(family)
		authoritativeFamilies[key] = family
	}
	for si := range sets {
		if strings.TrimSpace(sets[si].Label) != "source inventory principal rows" {
			continue
		}
		for ri := range sets[si].Rows {
			row := sets[si].Rows[ri]
			family := types.SourceInventorySurfaceFamilyKey(row.SurfaceTerms)
			key := preEmitNormalizeLocation(row.Location) + "\x00" + types.SourceInventorySurfaceTermKey(family)
			if exact := strings.TrimSpace(authoritativeFamilies[key]); exact != "" {
				sets[si].Rows[ri].SetLabel = exact
			}
		}
	}
	return sets
}

// preEmitSourceInventoryDeclarationIdentityKey is the line-independent
// companion to the exact source-coordinate key. Decorator-based languages
// commonly report the marker line in the repo lens while grounded evidence
// cites the declaration line (for example @Entry followed by struct two lines
// later). File + exact member + exact typed surface family remains a precise
// declaration identity only when it is unique in the observed lens; prose,
// block titles, request text, and nearby line distance are deliberately absent.
func preEmitSourceInventoryDeclarationIdentityKey(source, member string, surfaceTerms []string) string {
	path := preEmitNormalizePath(source)
	name := normalizeEnumerationDisplayTableKey(member)
	family := types.SourceInventorySurfaceFamilyKey(surfaceTerms)
	if path == "" || name == "" || family == "" {
		return ""
	}
	return path + "\x00" + name + "\x00" + types.SourceInventorySurfaceTermKey(family)
}

// preEmitSourceInventoryObservedDeclarationIdentityKeys admits only unique,
// positively observed declarations. If a file contains two same-name members
// in the same typed family, neither gains a line-independent alias and the
// existing exact-coordinate/evidence lanes remain fail-closed.
func preEmitSourceInventoryObservedDeclarationIdentityKeys(observation types.SourceInventoryObservation) map[string]bool {
	out := map[string]bool{}
	if !observation.Active {
		return out
	}
	counts := map[string]int{}
	for _, set := range observation.Sets {
		for _, member := range set.Members {
			if member.CoverageState != types.SourceInventoryCoverageObserved {
				continue
			}
			key := preEmitSourceInventoryDeclarationIdentityKey(member.File, member.Name, member.SurfaceTerms)
			if key != "" {
				counts[key]++
			}
		}
	}
	for key, count := range counts {
		if count == 1 {
			out[key] = true
		}
	}
	return out
}

// preEmitSourceInventoryObservedRowAdmissionIdentityKeys projects only exact,
// positively observed repo-lens declaration identities into the shared row
// registry. Location and family alone are not enough: otherwise a model row
// that renames Dog@line22 to Cat@line22 is promoted into typed authority even
// though the mechanical observation still names Dog.
// SourceInventoryObservation is structural navigation evidence rather than
// final-answer authority, so this key does not itself promote a row. It merely
// corroborates the identity of a row already accepted by the principal
// aggregate compiler. Ambiguous/needs-read/no-index rows and rows without an
// exact source coordinate, typed surface family, or member identity cannot
// widen the registry.
func preEmitSourceInventoryObservedRowAdmissionIdentityKeys(observation types.SourceInventoryObservation) map[string]bool {
	out := map[string]bool{}
	if !observation.Active {
		return out
	}
	for _, set := range observation.Sets {
		for _, member := range set.Members {
			if member.CoverageState != types.SourceInventoryCoverageObserved ||
				strings.TrimSpace(member.File) == "" || member.Line <= 0 {
				continue
			}
			row := types.EnumerationDisplayRow{
				Member:       member.Name,
				DisplayLabel: member.Name,
				Location:     preEmitCitationLocationKey(types.Citation{File: member.File, Line: member.Line}),
				Source:       member.File,
				LineStart:    member.Line,
				SurfaceTerms: append([]string(nil), member.SurfaceTerms...),
			}
			for _, key := range preEmitSourceInventoryRowAdmissionIdentityKeys(row) {
				out[key] = true
			}
		}
	}
	return out
}

// preEmitSourceInventoryRowAdmissionIdentityKeys is deliberately stronger
// than preEmitSourceInventoryRowAliasIdentityKey. The latter is a
// post-admission declaration-coordinate alias used for row-id preference and
// citation binding; using it as an authority admission credential dropped the
// member axis and let a wrong model name borrow a real declaration's location.
// Admission therefore requires exact location + canonical family + one exact
// typed member/display identity. Parenthesized display decoration may expose
// its exact base, but surface-family terms, prose, titles, and nearby rows never
// mint member aliases.
func preEmitSourceInventoryRowAdmissionIdentityKeys(row types.EnumerationDisplayRow) []string {
	location := preEmitNormalizeLocation(row.Location)
	if location == "" && strings.TrimSpace(row.Source) != "" && row.LineStart > 0 {
		location = preEmitCitationLocationKey(types.Citation{File: row.Source, Line: row.LineStart})
	}
	family := types.SourceInventorySurfaceTermKey(types.SourceInventorySurfaceFamilyKey(row.SurfaceTerms))
	if location == "" || family == "" {
		return nil
	}
	var identities []string
	add := func(raw string) {
		key := normalizeEnumerationDisplayTableKey(raw)
		if key != "" {
			identities = append(identities, key)
		}
		if base, _, ok := types.AnswerAggregateDecoratedLabelParts(raw); ok {
			if key := normalizeEnumerationDisplayTableKey(base); key != "" {
				identities = append(identities, key)
			}
		}
		if label, _, ok := types.ParseAnswerSupportRefMemberLocation(raw); ok {
			if key := normalizeEnumerationDisplayTableKey(label); key != "" {
				identities = append(identities, key)
			}
		}
	}
	add(row.Member)
	add(row.DisplayLabel)
	identities = dedupStringsPreserveOrder(identities)
	out := make([]string, 0, len(identities))
	for _, identity := range identities {
		out = append(out, strings.Join([]string{location, family, identity}, "\x00"))
	}
	return out
}

func preEmitSourceInventoryRowHasAdmissionIdentity(row types.EnumerationDisplayRow, accepted map[string]bool) bool {
	for _, key := range preEmitSourceInventoryRowAdmissionIdentityKeys(row) {
		if accepted[key] {
			return true
		}
	}
	return false
}

// preEmitSourceInventoryPromptRowHasExactGroundedEvidence is the narrow
// admission lane for a typed aggregate row that belongs to a sibling source
// inventory family absent from the parser-owned global roster. It requires all
// three precise coordinates to agree: current-source file, cited line, and an
// exact structured evidence identity (subject/object/anchor_symbol). Summary,
// detail, user request, block title, and final answer prose are never read.
func preEmitSourceInventoryPromptRowHasExactGroundedEvidence(row types.EnumerationDisplayRow, pctx *preEmitCheckContext) bool {
	if pctx == nil || strings.TrimSpace(row.Source) == "" || row.LineStart <= 0 {
		return false
	}
	items, ok := pctx.citedEvidenceItems(types.Citation{
		File: row.Source,
		Line: row.LineStart,
	})
	if !ok || len(items) == 0 {
		return false
	}
	rowKeys := principalEnumerationRowKeySet(row)
	for _, item := range items {
		if item.GroundingStatus != types.GroundingGrounded {
			continue
		}
		for _, identity := range []string{item.Subject, item.Object, item.AnchorSymbol} {
			key := normalizeEnumerationDisplayTableKey(identity)
			if key != "" && rowKeys[key] {
				return true
			}
		}
	}
	return false
}

func preEmitSourceInventoryCanonicalPrincipalSets(ctx *types.BusContext) []types.EnumerationDisplaySet {
	if ctx == nil || ctx.Mutable == nil || ctx.AnalysisIR == nil {
		return nil
	}
	rm := ctx.AnalysisIR.RequestModel
	observation := ctx.Mutable.SourceInventoryObservation()
	rowSet := types.BuildSourceInventoryPrincipalRowSet(types.SourceInventoryPrincipalRowSetInput{
		Observation:  observation,
		RequestModel: rm,
	})
	fact, ok := types.SourceInventoryPrincipalRowSetAggregateFact(rowSet)
	if !ok {
		return nil
	}
	return types.CompileEnumerationDisplaySets(&rm, &types.AnswerSurfacePlan{
		StableAggregateFacts:       []types.AnswerAggregateFact{fact},
		SourceInventoryObservation: observation,
	})
}

func preEmitSourceInventoryRowAliasIdentityKey(row types.EnumerationDisplayRow) string {
	location := preEmitNormalizeLocation(row.Location)
	if location == "" && strings.TrimSpace(row.Source) != "" && row.LineStart > 0 {
		location = preEmitCitationLocationKey(types.Citation{File: row.Source, Line: row.LineStart})
	}
	if location == "" {
		return ""
	}
	family := types.SourceInventorySurfaceFamilyKey(row.SurfaceTerms)
	return location + "\x00" + types.SourceInventorySurfaceTermKey(family)
}

func preEmitSourceInventoryPreferredRowIDsByIdentity(sets []types.EnumerationDisplaySet) map[string]string {
	out := map[string]string{}
	for _, set := range sets {
		for _, row := range set.Rows {
			key := preEmitSourceInventoryRowAliasIdentityKey(row)
			id := strings.TrimSpace(row.RowID)
			if key == "" || id == "" || out[key] != "" {
				continue
			}
			out[key] = id
		}
	}
	return out
}

// preCheckSourceInventoryRowIDBindings requires one exact row carrier for every
// structured principal source-inventory item. The row id is the single typed
// identity for member/family/location/citation; requiring it even for a unique
// label prevents two neighboring rows from exchanging payloads or lets a
// display decorator hide a duplicate declaration. Once that exact row id is
// present, its member/display identity may occupy item.label or any exact
// structured cells[] value: table column order is presentation, not identity
// authority. Free-form item text, request text, titles, and substrings never
// participate.
func preCheckSourceInventoryRowIDBindings(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil ||
		!sourceInventoryPrincipalAnswerIsModelOwned(ctxOpt[0]) {
		return nil
	}
	ctx := ctxOpt[0]
	sets := preEmitSourceInventoryTypedPrincipalSets(ctx)
	rowsByID := preEmitSourceInventoryRowsByIDFromSets(sets)
	if len(rowsByID) == 0 {
		return nil
	}
	preferredRowIDs := preEmitSourceInventoryPreferredRowIDsByIdentity(sets)
	var hints []emitFixHint
	for bi, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal ||
			!principalEnumerationBlockCanCarryRows(block) ||
			!principalEnumerationBlockHasEnumerationFacet(block) {
			continue
		}
		allowedRows, invalidFamily := preEmitSourceInventoryBindingRowsForBlock(block, sets)
		if invalidFamily || len(allowedRows) == 0 {
			continue
		}
		for ii, item := range block.Items {
			identity := principalEnumerationItemPrimaryIdentity(item)
			rowID := strings.TrimSpace(item.SourceInventoryRowID)
			if rowID != "" {
				row, ok := rowsByID[rowID]
				if !ok || !principalEnumerationItemExactRowIDDisplayMatchesRow(item, row) ||
					!preEmitSourceInventoryRowsContainAliasIdentity(allowedRows, row) {
					expected := "copy the exact row_id for this item from Principal Enumeration Rows; remove the field only when this is not a source-inventory row"
					reason := "the submitted typed row id is unknown or lies outside this block's typed source_inventory_family partition; titles and prose cannot repair row identity."
					if ok && preEmitSourceInventoryRowsContainAliasIdentity(allowedRows, row) {
						expected = fmt.Sprintf("keep source_inventory_row_id=%q and make one exact structured visible value identify that row (item.label or one cells[] value equal to member/display_label %q, or its exact parenthesized base %q)", rowID, principalEnumerationPreferredRowDisplay(row), principalEnumerationParenthesizedRowBase(row))
						reason = fmt.Sprintf("the row_id is valid and selects member %q, but no exact structured label/cell identifies it (the first visible value is %q); repair the visible member cell rather than changing or removing the exact row_id.", principalEnumerationPreferredRowDisplay(row), identity)
						if block.Kind == types.BlockTable &&
							preEmitBlockSharesFacet(block, []string{string(types.FacetBucketLabel)}) &&
							strings.TrimSpace(row.SetLabel) != "" {
							expected = fmt.Sprintf("keep source_inventory_row_id=%q; keep one exact member/display_label value %q in item.label or cells[], and keep the exact bucket label %q as a separate visible cells value with a matching table column; either member-first or category-first column order is valid", rowID, principalEnumerationPreferredRowDisplay(row), strings.TrimSpace(row.SetLabel))
							reason = fmt.Sprintf("the exact row id selects member %q in typed bucket %q, but this row exposes the bucket without any exact member label/cell. Member identity and visible bucket are two independent required axes; preserve both rather than changing the row id.", principalEnumerationPreferredRowDisplay(row), strings.TrimSpace(row.SetLabel))
						}
					}
					hints = append(hints, sourceInventoryRowIDHardHint(
						bi,
						ii,
						expected,
						reason,
					))
				}
				continue
			}
			if identity == "" {
				continue
			}
			matches := preEmitSourceInventoryExactLabelRows(item, allowedRows)
			if len(matches) == 0 {
				continue
			}
			choices := make([]string, 0, len(matches))
			for _, row := range matches {
				rowID := strings.TrimSpace(preferredRowIDs[preEmitSourceInventoryRowAliasIdentityKey(row)])
				if rowID == "" {
					rowID = row.RowID
				}
				choices = append(choices, fmt.Sprintf("%s (%s)", rowID, row.Location))
			}
			hints = append(hints, sourceInventoryRowIDHardHint(
				bi,
				ii,
				"copy exactly one matching row_id from Principal Enumeration Rows: "+strings.Join(choices, ", ")+"; citation_ref is then bound from that exact row and may be omitted",
				"every structured principal source-inventory item carries its exact typed row identity; a label, display decorator, shared attribute, or citation-pool position is not a stable member/family/location/citation key.",
			))
		}
	}
	return hints
}

// preCheckSourceInventoryExactRowMultiplicity keeps the typed principal roster
// a set instead of a bag. A source_inventory_row_id already selects one exact
// member/family/location tuple, so a second principal enumeration carrier with
// the same id is a deterministic duplicate rather than a new category member.
// Only structured row ids participate; block titles, item prose, request text,
// language keywords, and citations are deliberately absent from the decision.
func preCheckSourceInventoryExactRowMultiplicity(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil ||
		!sourceInventoryPrincipalAnswerIsModelOwned(ctxOpt[0]) {
		return nil
	}
	rowsByID := preEmitSourceInventoryRowsByIDFromSets(preEmitSourceInventoryTypedPrincipalSets(ctxOpt[0]))
	if len(rowsByID) == 0 {
		return nil
	}
	seenAt := map[string]string{}
	var hints []emitFixHint
	for bi, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal ||
			!principalEnumerationBlockCanCarryRows(block) ||
			!principalEnumerationBlockHasEnumerationFacet(block) ||
			preEmitSystemEnumerationRowSupplementBlock(block) {
			continue
		}
		for ii, item := range block.Items {
			rowID := strings.TrimSpace(item.SourceInventoryRowID)
			if rowID == "" {
				continue
			}
			row, ok := rowsByID[rowID]
			if !ok {
				// The row-identity subgate owns unknown ids.
				continue
			}
			where := fmt.Sprintf("blocks[%d].items[%d]", bi, ii)
			if first, duplicate := seenAt[rowID]; duplicate {
				hints = append(hints, sourceInventoryRowIDHardHint(
					bi,
					ii,
					fmt.Sprintf("render exact typed row_id=%q once in the principal inventory; keep the first carrier at %s and remove this duplicate (or replace it with an omitted typed roster row)", rowID, first),
					fmt.Sprintf("row_id=%q already identifies member %q at %s; repeating that exact identity in another principal enumeration item duplicates one typed row and can displace a different requested declaration.", rowID, principalEnumerationPreferredRowDisplay(row), row.Location),
				))
				continue
			}
			seenAt[rowID] = where
		}
	}
	return hints
}

// preCheckSourceInventoryPrincipalRowCarrierVisibility keeps typed row
// identity and row-local visible fields on the same renderer-visible carrier.
// A complete Markdown table makes Items citation-only sidecars, so their row
// ids, labels, text, and cells are hidden even though the surrounding table is
// visible. Principal Enumeration Rows therefore use structured items whenever
// the block declares an exact source-inventory family or row id. The decision
// is based only on typed block metadata and renderer shape; it never parses the
// Markdown table, request prose, model reasoning, or answer wording.
func preCheckSourceInventoryPrincipalRowCarrierVisibility(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil ||
		!sourceInventoryPrincipalAnswerIsModelOwned(ctxOpt[0]) {
		return nil
	}
	var hints []emitFixHint
	for bi, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal ||
			!principalEnumerationBlockCanCarryRows(block) ||
			!principalEnumerationBlockHasEnumerationFacet(block) ||
			types.AnswerBlockRendersStructuredItems(block) ||
			preEmitSystemEnumerationRowSupplementBlock(block) ||
			!sourceInventoryBlockDeclaresExactTypedRows(block) {
			continue
		}
		hints = append(hints, sourceInventoryTypedRowHardHint(
			fmt.Sprintf("blocks[%d].text/columns/items", bi),
			"replace this one table block as a visible structured table: preserve its id/title and unrelated typed metadata; clear the complete Markdown table from block.text; copy the authored headers to columns[] and every authored row to one visible items[] row using cells[] (or label plus remaining cells); keep each exact source_inventory_row_id on the row it identifies and put every requested row-local field such as path/package in that same visible row; do not add hidden citation-only sidecars or a duplicate table",
			"this principal source-inventory block declares exact typed rows, but its complete Markdown table causes items[] to become hidden citation sidecars; hidden fields cannot carry row identity or satisfy a requested visible row field.",
		))
	}
	return hints
}

func sourceInventoryBlockDeclaresExactTypedRows(block types.AnswerBlock) bool {
	if strings.TrimSpace(block.SourceInventoryFamily) != "" {
		return true
	}
	for _, item := range block.Items {
		if strings.TrimSpace(item.SourceInventoryRowID) != "" {
			return true
		}
	}
	return false
}

// preCheckSourceInventoryRequestedRowLocation enforces an explicit typed
// request for the file location on the same visible row that carries the exact
// source-inventory identity. The citation remains proof metadata, not a
// substitute for a user-requested table/list field. The comparison is an exact
// typed source path/location match over structured item fields; it never scans
// raw user input, model thoughts, final prose, titles, or language keywords.
func preCheckSourceInventoryRequestedRowLocation(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil ||
		!sourceInventoryPrincipalAnswerIsModelOwned(ctxOpt[0]) ||
		ctxOpt[0].AnalysisIR.RequestModel.SourceInventoryProfile == nil ||
		!ctxOpt[0].AnalysisIR.RequestModel.SourceInventoryProfile.RequestsField(types.SourceInventoryFieldLocation) {
		return nil
	}
	rowsByID := preEmitSourceInventoryRowsByIDFromSets(preEmitSourceInventoryTypedPrincipalSets(ctxOpt[0]))
	if len(rowsByID) == 0 {
		return nil
	}
	var hints []emitFixHint
	for bi, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal ||
			!principalEnumerationBlockCanCarryRows(block) ||
			!principalEnumerationBlockHasEnumerationFacet(block) ||
			preEmitSystemEnumerationRowSupplementBlock(block) {
			continue
		}
		// A complete Markdown table hides every item field. The carrier-shape
		// gate above owns that one structural repair; do not emit misleading
		// per-sidecar "visible text/cells" hints for fields the renderer drops.
		if !types.AnswerBlockRendersStructuredItems(block) {
			continue
		}
		for ii, item := range block.Items {
			rowID := strings.TrimSpace(item.SourceInventoryRowID)
			row, ok := rowsByID[rowID]
			if rowID == "" || !ok || strings.TrimSpace(row.Source) == "" {
				// Missing/unknown row ids are repaired by the identity subgate.
				continue
			}
			if principalEnumerationItemSurfaceHasRowLocation(types.AnswerBlockItemVisibleSurface(item), row) {
				continue
			}
			hints = append(hints, sourceInventoryTypedRowHardHint(
				fmt.Sprintf("blocks[%d].items[%d].text/cells", bi, ii),
				fmt.Sprintf("keep source_inventory_row_id=%q and copy its exact requested file path %q into this same item's text/cells (a citation_ref alone is not the requested visible field)", rowID, row.Source),
				"the typed source-inventory request explicitly includes location, but this exact row's visible structured fields omit its typed file path.",
			))
		}
	}
	return hints
}

// preCheckSourceInventoryPerMemberBucketCells preserves the second axis of a
// typed comparison table. SourceInventoryRowID selects one exact member row,
// while FacetBucketLabel requires that row's user-visible partition to remain
// separately readable. A table item therefore cannot spend its sole identity
// field on the bucket and cannot silently drop the bucket after repairing the
// member identity. The gate reads only closed request predicates, typed row
// sets, block facets, exact row ids, and structured cells; it never inspects
// user/model prose.
func preCheckSourceInventoryPerMemberBucketCells(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil || ctxOpt[0].AnalysisIR == nil ||
		!sourceInventoryPrincipalAnswerIsModelOwned(ctxOpt[0]) {
		return nil
	}
	rm := ctxOpt[0].AnalysisIR.RequestModel
	if !rm.Predicates.HasPerMemberTable || types.ResolveQuestionFamily(rm) != types.QFComparison {
		return nil
	}
	sets := preEmitSourceInventoryTypedPrincipalSets(ctxOpt[0])
	rowsByID := preEmitSourceInventoryRowsByIDFromSets(sets)
	if len(rowsByID) == 0 {
		return nil
	}
	var hints []emitFixHint
	for bi, block := range doc.Blocks {
		if block.Kind != types.BlockTable || block.SurfaceRole != types.SurfacePrincipal ||
			!principalEnumerationBlockHasEnumerationFacet(block) ||
			!preEmitBlockSharesFacet(block, []string{string(types.FacetBucketLabel)}) {
			continue
		}
		type missingBucket struct {
			rowID  string
			member string
			bucket string
		}
		var missing []missingBucket
		for _, item := range block.Items {
			rowID := strings.TrimSpace(item.SourceInventoryRowID)
			row, ok := rowsByID[rowID]
			bucket := strings.TrimSpace(row.SetLabel)
			if rowID == "" || !ok || bucket == "" || preEmitStructuredItemContainsExactValue(item, bucket) {
				continue
			}
			missing = append(missing, missingBucket{
				rowID:  rowID,
				member: principalEnumerationPreferredRowDisplay(row),
				bucket: bucket,
			})
		}
		if len(missing) == 0 {
			continue
		}
		parts := make([]string, 0, len(missing))
		for _, row := range missing {
			parts = append(parts, fmt.Sprintf("row_id=%q member=%q bucket=%q", row.rowID, row.member, row.bucket))
		}
		hints = append(hints, sourceInventoryTypedRowHardHint(
			fmt.Sprintf("blocks[%d].items[].cells", bi),
			"keep every source_inventory_row_id and exact member identity unchanged; add each row's exact typed bucket as a separate structured visible value and add/align the corresponding table column. Member-first and category-first column order are both valid; do not replace or drop either axis, and do not collapse the bucket only into the summary. Missing per-row bucket values: "+strings.Join(parts, "; "),
			"this typed comparison requires one per-member table carrying both independent axes: exact source-inventory member identity and that member's user-visible bucket. A block-level bucket_label facet or summary mention cannot recover row-to-bucket membership after the row cell is omitted.",
		))
	}
	return hints
}

func preEmitStructuredCellsContainExactValue(cells []string, want string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return false
	}
	for _, cell := range cells {
		if strings.TrimSpace(cell) == want {
			return true
		}
	}
	return false
}

func preEmitStructuredItemContainsExactValue(item types.AnswerBlockItem, want string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return false
	}
	if strings.TrimSpace(item.Label) == want {
		return true
	}
	return preEmitStructuredCellsContainExactValue(item.Cells, want)
}

// principalEnumerationItemExactRowIDDisplayMatchesRow validates only exact
// structured visible values attached to an already exact row-id selection.
// Column order is reader presentation: a category may precede the member, so
// item.label and each cells[] value are equal candidates. The typed row may
// expose a language-kind qualifier such as "Index (struct)" while the visible
// table uses its exact base "Index". Once row_id has selected that one
// member/family/location tuple, accepting the base does not guess or merge
// rows; duplicate bases remain disambiguated by the row id. Arbitrary
// substrings and free-form item text are deliberately excluded.
func principalEnumerationItemExactRowIDDisplayMatchesRow(item types.AnswerBlockItem, row types.EnumerationDisplayRow) bool {
	keys := principalEnumerationVisibleMemberKeySet(row)
	baseKey := normalizeEnumerationDisplayTableKey(principalEnumerationParenthesizedRowBase(row))
	candidates := make([]string, 0, len(item.Cells)+1)
	candidates = append(candidates, item.Label)
	candidates = append(candidates, item.Cells...)
	for _, raw := range candidates {
		identityKey := normalizeEnumerationDisplayTableKey(raw)
		if identityKey == "" {
			continue
		}
		if keys[identityKey] || (baseKey != "" && identityKey == baseKey) {
			return true
		}
		if base, _, ok := types.AnswerAggregateDecoratedLabelParts(raw); ok &&
			keys[normalizeEnumerationDisplayTableKey(base)] {
			return true
		}
	}
	return false
}

func principalEnumerationVisibleMemberKeySet(row types.EnumerationDisplayRow) map[string]bool {
	keys := map[string]bool{}
	add := func(raw string) {
		if key := normalizeEnumerationDisplayTableKey(raw); key != "" {
			keys[key] = true
		}
		if base, _, ok := types.AnswerAggregateDecoratedLabelParts(raw); ok {
			if key := normalizeEnumerationDisplayTableKey(base); key != "" {
				keys[key] = true
			}
		}
		if member, _, ok := types.ParseAnswerSupportRefMemberLocation(raw); ok {
			if key := normalizeEnumerationDisplayTableKey(member); key != "" {
				keys[key] = true
			}
		}
	}
	add(row.Member)
	add(row.DisplayLabel)
	return keys
}

func principalEnumerationParenthesizedRowBase(row types.EnumerationDisplayRow) string {
	for _, raw := range []string{row.DisplayLabel, row.Member} {
		if base, _, ok := types.AnswerAggregateDecoratedLabelParts(raw); ok && strings.TrimSpace(base) != "" {
			return strings.TrimSpace(base)
		}
	}
	return ""
}

func principalEnumerationPreferredRowDisplay(row types.EnumerationDisplayRow) string {
	if display := strings.TrimSpace(row.DisplayLabel); display != "" {
		return display
	}
	return strings.TrimSpace(row.Member)
}

func sourceInventoryRowIDHardHint(blockIndex, itemIndex int, expectedShape, reason string) emitFixHint {
	return sourceInventoryTypedRowHardHint(
		fmt.Sprintf("blocks[%d].items[%d].source_inventory_row_id", blockIndex, itemIndex),
		expectedShape,
		reason,
	)
}

func sourceInventoryTypedRowHardHint(field, expectedShape, reason string) emitFixHint {
	return emitFixHint{
		Field:         field,
		ExpectedShape: expectedShape,
		Reason:        reason,
		ForceHard:     true,
		HardSignal:    preEmitHardSignalTypedSourceInventoryRowID,
	}
}

func preEmitSourceInventoryExactLabelRows(item types.AnswerBlockItem, rows []types.EnumerationDisplayRow) []types.EnumerationDisplayRow {
	var out []types.EnumerationDisplayRow
	seen := map[string]bool{}
	for _, row := range rows {
		if !principalEnumerationItemExactLabelMatchesRow(item, row) {
			continue
		}
		key := preEmitSourceInventoryRowAliasIdentityKey(row)
		if key == "" {
			key = principalEnumerationRowIdentityKey(row)
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, row)
	}
	return out
}

// normalizePrincipalEnumerationRowIDsByExactIdentityAndCitationWithContext
// removes a mechanical retry when the model has already selected one exact
// typed Principal Enumeration Row by structured primary identity plus
// citation. This applies to source inventories and to conceptual principal
// member sets (for example pipeline stages), and to unique, duplicate-label,
// and cells-only rows. SourceInventoryRowID is the historical wire-field name;
// its authority is the exact compiled Principal Enumeration Row, not a prose
// inference that the request is a source inventory.
// An explicitly selected evidence_ids owner is left to its own validator;
// availability of a row carrier must not create a conflicting second owner.
// The repair reads only item.label or item.cells[0], citation_ref, and typed
// source coordinates. It never reads later cells, request, title, or answer
// prose, and it refuses to guess unless the citation selects one alias identity
// exactly.
func normalizePrincipalEnumerationRowIDsByExactIdentityAndCitationWithContext(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || ctx == nil {
		return 0
	}
	sets := preEmitSourceInventoryTypedPrincipalSets(ctx)
	if len(sets) == 0 {
		return 0
	}
	preferredRowIDs := preEmitSourceInventoryPreferredRowIDsByIdentity(sets)
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if block.SurfaceRole != types.SurfacePrincipal ||
			!principalEnumerationBlockCanCarryRows(*block) ||
			!principalEnumerationBlockHasEnumerationFacet(*block) {
			continue
		}
		rows, invalidFamily := preEmitSourceInventoryBindingRowsForBlock(*block, sets)
		if invalidFamily || len(rows) == 0 {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			if strings.TrimSpace(item.SourceInventoryRowID) != "" ||
				len(normalizeAnswerItemEvidenceIDs(item.EvidenceIDs)) > 0 ||
				item.CitationRef < 0 || item.CitationRef >= len(doc.Citations) {
				continue
			}
			citation := doc.Citations[item.CitationRef]
			if strings.TrimSpace(block.SourceInventoryFamily) == "" &&
				preEmitSourceInventoryCitationHasMultipleObservedFamilies(ctx, citation) {
				continue
			}
			matches := preEmitSourceInventoryExactLabelRows(*item, rows)
			if len(matches) == 0 {
				continue
			}
			var selected types.EnumerationDisplayRow
			selectedKey := ""
			ambiguous := false
			for _, row := range matches {
				if !row.HasCitation || !preEmitCitationSameLocation(citation, types.Citation{File: row.Source, Line: row.LineStart}) {
					continue
				}
				key := preEmitSourceInventoryRowAliasIdentityKey(row)
				if key == "" {
					key = principalEnumerationRowIdentityKey(row)
				}
				if key == "" {
					continue
				}
				if selectedKey != "" && selectedKey != key {
					ambiguous = true
					break
				}
				selected = row
				selectedKey = key
			}
			if ambiguous || selectedKey == "" {
				continue
			}
			rowID := strings.TrimSpace(preferredRowIDs[selectedKey])
			if rowID == "" {
				rowID = strings.TrimSpace(selected.RowID)
			}
			if rowID == "" {
				continue
			}
			item.SourceInventoryRowID = rowID
			fixed++
		}
	}
	return fixed
}

// normalizeSourceInventoryRowIDsByExactLabelAndCitationWithContext preserves
// the narrower helper contract used by source-inventory-specific checks and
// tests. Production normalization uses the generic Principal Enumeration Row
// binder above so conceptual member rows do not fall into the evidence_ids
// lane and then collide with the row-id lane on the following retry.
func normalizeSourceInventoryRowIDsByExactLabelAndCitationWithContext(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if !sourceInventoryPrincipalAnswerIsModelOwned(ctx) {
		return 0
	}
	return normalizePrincipalEnumerationRowIDsByExactIdentityAndCitationWithContext(doc, ctx)
}

// preEmitSourceInventoryCitationHasMultipleObservedFamilies preserves the
// family boundary when two exact declarations share one file/line coordinate.
// A family-less block cannot use that coordinate alone to choose between them;
// source_inventory_family or an explicit row id is required. This reads only
// the typed source-inventory observation and citation coordinates.
func preEmitSourceInventoryCitationHasMultipleObservedFamilies(ctx *types.BusContext, citation types.Citation) bool {
	if ctx == nil || ctx.Mutable == nil || strings.TrimSpace(citation.File) == "" || citation.Line <= 0 {
		return false
	}
	want := preEmitCitationLocationKey(citation)
	if want == "" {
		return false
	}
	families := map[string]bool{}
	for _, set := range ctx.Mutable.SourceInventoryObservation().Sets {
		for _, member := range set.Members {
			if member.CoverageState != types.SourceInventoryCoverageObserved || member.Line <= 0 ||
				preEmitCitationLocationKey(types.Citation{File: member.File, Line: member.Line}) != want {
				continue
			}
			memberFamilies := types.SourceInventorySurfaceFamilyKeys(member.SurfaceTerms)
			if len(memberFamilies) == 0 {
				// A singleton parser term such as "extend" is already an exact
				// typed construct discriminator even though it has no longer
				// symbol-qualified phrase from which to derive a family.
				memberFamilies = types.SourceInventorySurfaceTermKeys(member.SurfaceTerms)
			}
			for _, family := range memberFamilies {
				if family == "" {
					continue
				}
				families[family] = true
				if len(families) > 1 {
					return true
				}
			}
		}
	}
	return false
}

func preEmitSourceInventoryRowsContainAliasIdentity(rows []types.EnumerationDisplayRow, want types.EnumerationDisplayRow) bool {
	wantKey := preEmitSourceInventoryRowAliasIdentityKey(want)
	if wantKey == "" {
		return principalEnumerationRowsContainIdentity(rows, want)
	}
	for _, row := range rows {
		if preEmitSourceInventoryRowAliasIdentityKey(row) == wantKey {
			return true
		}
	}
	return false
}

// normalizeItemCitationRefsByUniqueSourceInventoryDisplayRowWithContext binds
// the invisible citation carrier from the exact typed rows shown to the
// finalizer. SourceInventoryObservation stores a declaration's base name while
// the compiled answer row may intentionally expose a language construct such
// as "extend String" or "public sealed class Animal". Matching the observation
// alone therefore loses the row-local display identity and can leave swapped
// citation indexes untouched.
//
// This repair uses only the principal structured-item carrier plus the
// compiled typed row registry. It intentionally does not require the
// enumeration_item facet: a source-inventory answer may use typed bucket
// facets on its per-family sections, while the item label still names exactly
// one prompt-visible row. Alias rows are deduplicated by source location +
// surface family. A genuinely duplicated visible label across locations
// remains ambiguous and is never guessed; source_inventory_row_id is its only
// exact selection carrier.
func normalizeItemCitationRefsByUniqueSourceInventoryDisplayRowWithContext(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || ctx == nil || !sourceInventoryPrincipalAnswerIsModelOwned(ctx) {
		return 0
	}
	sets := preEmitSourceInventoryTypedPrincipalSets(ctx)
	if len(sets) == 0 {
		return 0
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if block.SurfaceRole != types.SurfacePrincipal ||
			!principalEnumerationBlockCanCarryRows(*block) {
			continue
		}
		rows, invalidFamily := preEmitSourceInventoryBindingRowsForBlock(*block, sets)
		if invalidFamily || len(rows) == 0 {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			if strings.TrimSpace(item.SourceInventoryRowID) != "" {
				continue
			}
			matches := preEmitSourceInventoryExactLabelRows(*item, rows)
			if len(matches) != 1 {
				continue
			}
			row := matches[0]
			if !row.HasCitation || strings.TrimSpace(row.Source) == "" || row.LineStart <= 0 {
				continue
			}
			ref := appendOrReusePreEmitCitation(doc, types.Citation{
				File: row.Source, Line: row.LineStart, LineEnd: row.LineEnd,
			})
			if ref < 0 || ref == item.CitationRef {
				continue
			}
			item.CitationRef = ref
			fixed++
		}
	}
	return fixed
}

func principalEnumerationRowsContainIdentity(rows []types.EnumerationDisplayRow, want types.EnumerationDisplayRow) bool {
	key := principalEnumerationRowIdentityKey(want)
	for _, row := range rows {
		if principalEnumerationRowIdentityKey(row) == key {
			return true
		}
	}
	return false
}

func normalizeItemCitationRefsByTypedCandidateRoleWithContext(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext, pctx *preEmitCheckContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if !preEmitBlockRendersItemSurface(block.Kind) {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			label := strings.TrimSpace(item.Label)
			text := preEmitItemNonLabelSurface(*item)
			if label == "" && strings.TrimSpace(text) == "" {
				continue
			}
			role := item.CandidateRole
			// Citation repair is monotone: an already selected citation that
			// belongs to the best typed row set for this exact item must not be
			// replaced by a different, merely unique candidate. Besides keeping
			// model ownership intact, this prevents a detail term in item.Text
			// from moving an exact member-label citation onto a supporting row.
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationMatchesAnySourceInventoryCandidate(pctx, doc.Citations[item.CitationRef], label, text) {
				continue
			}
			var cit types.Citation
			var ok bool
			if role == types.AnswerCandidateRoleUnknown || role == types.AnswerCandidateRoleOther {
				cit, ok = preEmitUniqueSourceInventoryCitationForItemAnyRole(pctx, label, text)
				if !ok {
					if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
						preEmitSourceInventoryItemHasTypedCandidatesAnyRole(pctx, label, text) &&
						!preEmitCitationMatchesAnySourceInventoryCandidate(pctx, doc.Citations[item.CitationRef], label, text) {
						item.CitationRef = -1
						fixed++
					}
					continue
				}
			} else {
				cit, ok = preEmitUniqueSourceInventoryCandidateRoleCitationForItem(pctx, role, label, text)
			}
			if !ok {
				continue
			}
			target := appendOrReusePreEmitCitation(doc, cit)
			if target < 0 || target == item.CitationRef {
				continue
			}
			item.CitationRef = target
			fixed++
		}
	}
	return fixed
}

func preEmitUniqueSourceInventoryCitationForItemAnyRole(pctx *preEmitCheckContext, label, text string) (types.Citation, bool) {
	out := preEmitSourceInventoryCandidateCitationsForItemAnyRole(pctx, label, text)
	if len(out) != 1 {
		return types.Citation{}, false
	}
	return out[0], true
}

func preEmitSourceInventoryItemHasTypedCandidatesAnyRole(pctx *preEmitCheckContext, label, text string) bool {
	return len(preEmitSourceInventoryCandidateCitationsForItemAnyRole(pctx, label, text)) > 0
}

func preEmitCitationMatchesAnySourceInventoryCandidate(pctx *preEmitCheckContext, cit types.Citation, label, text string) bool {
	if pctx != nil {
		cit = pctx.canonicalCitation(cit)
	}
	want := preEmitCitationLocationKey(cit)
	if want == "" {
		return false
	}
	for _, candidate := range preEmitSourceInventoryCandidateCitationsForItemAnyRole(pctx, label, text) {
		if preEmitCitationLocationKey(candidate) == want || preEmitCitationSameLocation(candidate, cit) {
			return true
		}
	}
	return false
}

func preEmitSourceInventoryCandidateCitationsForItemAnyRole(pctx *preEmitCheckContext, label, text string) []types.Citation {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return nil
	}
	rows := pctx.sourceInventoryAnswerAuthority().View.PrincipalRows
	if len(rows) == 0 {
		return nil
	}
	var exactStrong []types.Citation
	var exactFallback []types.Citation
	var strong []types.Citation
	var fallback []types.Citation
	seenExactStrong := map[string]bool{}
	seenExactFallback := map[string]bool{}
	seenStrong := map[string]bool{}
	seenFallback := map[string]bool{}
	surface := strings.TrimSpace(strings.Join([]string{label, text}, "\n"))
	for _, row := range rows {
		attrMatch := preEmitSourceInventoryRowAttributeMatchesItem(row.Member, label, text, surface)
		exactMatch := preEmitSourceInventoryRowExactLabelMatchesItem(row, label)
		if !attrMatch && !exactMatch && !preEmitSourceInventoryRowMatchesItem(row, label, text) {
			continue
		}
		cit, ok := preEmitSourceInventoryRowCitation(row)
		if !ok {
			continue
		}
		cit = pctx.canonicalCitation(cit)
		key := preEmitCitationLocationKey(cit)
		if key == "" {
			continue
		}
		if exactMatch && attrMatch {
			if seenExactStrong[key] {
				continue
			}
			seenExactStrong[key] = true
			exactStrong = append(exactStrong, cit)
			continue
		}
		if exactMatch {
			if seenExactFallback[key] {
				continue
			}
			seenExactFallback[key] = true
			exactFallback = append(exactFallback, cit)
			continue
		}
		if attrMatch {
			if seenStrong[key] {
				continue
			}
			seenStrong[key] = true
			strong = append(strong, cit)
			continue
		}
		if seenFallback[key] {
			continue
		}
		seenFallback[key] = true
		fallback = append(fallback, cit)
	}
	if len(exactStrong) > 0 {
		return exactStrong
	}
	if len(exactFallback) > 0 {
		return exactFallback
	}
	if len(strong) > 0 {
		return strong
	}
	return fallback
}

func preEmitUniqueSourceInventoryCandidateRoleCitationForItem(pctx *preEmitCheckContext, role types.AnswerCandidateRole, label, text string) (types.Citation, bool) {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil ||
		role == types.AnswerCandidateRoleUnknown || role == types.AnswerCandidateRoleOther {
		return types.Citation{}, false
	}
	rows := pctx.sourceInventoryAnswerAuthority().View.PrincipalRows
	if len(rows) == 0 {
		return types.Citation{}, false
	}
	var exactStrong []types.Citation
	var exactFallback []types.Citation
	var strong []types.Citation
	var fallback []types.Citation
	seen := map[string]bool{}
	for _, row := range rows {
		if row.Role != role {
			continue
		}
		surface := strings.TrimSpace(strings.Join([]string{label, text}, "\n"))
		attrMatch := preEmitSourceInventoryRowAttributeMatchesItem(row.Member, label, text, surface)
		exactMatch := preEmitSourceInventoryRowExactLabelMatchesItem(row, label)
		if !attrMatch && !exactMatch && !preEmitSourceInventoryRowMatchesItem(row, label, text) {
			continue
		}
		cit, ok := preEmitSourceInventoryRowCitation(row)
		if !ok {
			continue
		}
		cit = pctx.canonicalCitation(cit)
		key := preEmitCitationLocationKey(cit)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if exactMatch && attrMatch {
			exactStrong = append(exactStrong, cit)
		} else if exactMatch {
			exactFallback = append(exactFallback, cit)
		} else if attrMatch {
			strong = append(strong, cit)
		} else {
			fallback = append(fallback, cit)
		}
	}
	out := fallback
	switch {
	case len(exactStrong) > 0:
		out = exactStrong
	case len(exactFallback) > 0:
		out = exactFallback
	case len(strong) > 0:
		out = strong
	}
	if len(out) != 1 {
		return types.Citation{}, false
	}
	return out[0], true
}

func preEmitSourceInventoryRowExactLabelMatchesItem(row types.SourceInventoryRow, label string) bool {
	label = strings.TrimSpace(label)
	if label == "" {
		return false
	}
	member := row.Member
	for _, candidate := range []string{
		member.Name,
		member.Key,
		preEmitSourceInventorySupportRefLabel(member.SupportRef),
	} {
		candidate = strings.TrimSpace(candidate)
		if candidate != "" && strings.EqualFold(candidate, label) {
			return true
		}
	}
	return false
}

func preEmitSourceInventoryRowMatchesItem(row types.SourceInventoryRow, label, text string) bool {
	surface := strings.TrimSpace(strings.Join([]string{label, text}, "\n"))
	if surface == "" {
		return false
	}
	member := row.Member
	for _, candidate := range []string{
		member.Name,
		member.Key,
		preEmitSourceInventorySupportRefLabel(member.SupportRef),
	} {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if preEmitAggregateMemberLabelTextMatches(label, text, candidate) ||
			preEmitTypedLabelTokenSupportsLabel(candidate, label) ||
			preEmitTypedLabelTokenSupportsLabel(label, candidate) ||
			types.CodeSurfaceAppearsAsToken(candidate, surface) {
			return true
		}
	}
	for _, term := range member.SurfaceTerms {
		term = strings.TrimSpace(term)
		if term != "" && preEmitCodeSurfaceAppearsVerbatim(term, surface) {
			return true
		}
	}
	return false
}

func preEmitSourceInventoryRowAttributeMatchesItem(member types.SourceInventoryObservationMember, label, text, surface string) bool {
	for _, attr := range member.Attributes {
		if preEmitSourceInventoryAttributeMatchesItem(attr, label, text, surface) {
			return true
		}
	}
	return false
}

func preEmitSourceInventoryAttributeMatchesItem(attr types.SourceInventoryObservationAttribute, label, text, surface string) bool {
	for _, candidate := range []string{
		attr.Name,
		attr.Key,
		preEmitSourceInventorySupportRefLabel(attr.SupportRef),
	} {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if preEmitAggregateMemberLabelTextMatches(label, text, candidate) ||
			types.CodeSurfaceAppearsAsToken(candidate, surface) {
			return true
		}
	}
	for _, term := range attr.SurfaceTerms {
		term = strings.TrimSpace(term)
		if term != "" && preEmitCodeSurfaceAppearsVerbatim(term, surface) {
			return true
		}
	}
	return false
}

func preEmitSourceInventorySupportRefLabel(raw string) string {
	label, _, ok := types.ParseAnswerSupportRefMemberLocation(raw)
	if !ok {
		return ""
	}
	return strings.TrimSpace(label)
}

func preEmitSourceInventoryRowCitation(row types.SourceInventoryRow) (types.Citation, bool) {
	member := row.Member
	if _, loc, ok := types.ParseAnswerSupportRefMemberLocation(member.SupportRef); ok {
		if loc.File != "" && loc.LineStart > 0 {
			return types.Citation{File: loc.File, Line: loc.LineStart, LineEnd: loc.LineEnd}, true
		}
	}
	file := strings.TrimSpace(strings.ReplaceAll(member.File, `\`, `/`))
	if file == "" || member.Line <= 0 {
		return types.Citation{}, false
	}
	return types.Citation{File: file, Line: member.Line}, true
}

func normalizeItemCitationRefsByUniqueLabelCitationWithContext(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext, pctx *preEmitCheckContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if !preEmitBlockRendersItemSurface(block.Kind) {
			continue
		}
		if preEmitBlockUsesNonSymbolLabelSurface(*block, view) {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			label := strings.TrimSpace(item.Label)
			if label == "" || !preEmitLabelNeedsCitationAlignment(label) {
				continue
			}
			text := preEmitItemNonLabelSurface(*item)
			// A model-authored citation already corroborated by an explicit
			// backtick code surface in this structured item is a monotone,
			// item-local binding. Do not later replace it with a label-only
			// declaration merely because the enclosing block also carries a
			// definition claim. Mixed comparison/mechanism sections legitimately
			// contain definition, guard, and routing rows. The earlier dedicated
			// backtick normalizer still repairs absent or genuinely mismatched
			// refs; this branch only prevents a weaker second pass from undoing a
			// precise match.
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationQuoteMatchesAnyCodeSurface(
					doc.Citations[item.CitationRef],
					preEmitExplicitCodeSurfacesFromItem(*item),
				) {
				continue
			}
			// A unique typed definition is stronger than every later
			// label-only or context alignment candidate. In particular, a
			// method implementation row may share its member token with a
			// nearby invocation. Once the model has selected the unique
			// definition coordinate for that qualified label, citation repair
			// must be monotone: never rewrite it to the invocation merely
			// because the enclosing block also carries call-edge claims. This
			// consumes only typed definition evidence plus source coordinates;
			// it neither interprets item prose nor invents a citation.
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationOwnsUniqueTypedDefinitionForLabel(pctx, label, doc.Citations[item.CitationRef]) {
				continue
			}
			if match, ok := preEmitUniqueCallableLineLabelCitationIndex(doc, pctx, label); ok {
				if item.CitationRef != match {
					item.CitationRef = match
					fixed++
				}
				continue
			}
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitEnumerationDirectoryLabelCitationScoped(*block, label, doc.Citations[item.CitationRef]) {
				continue
			}
			if match, ok := preEmitUniqueExplicitSurfaceCitationIndex(doc, pctx, label, text); ok {
				if item.CitationRef != match {
					item.CitationRef = match
					fixed++
				}
				continue
			}
			// Exact-definition lookup below is a fallback repair. Do not move
			// a citation already owned by the best typed row for this item onto
			// a declaration that may prove only its visible label.
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationMatchesAnySourceInventoryCandidate(pctx, doc.Citations[item.CitationRef], label, text) {
				continue
			}
			// A model-selected relation/attribute citation that already aligns
			// with both the member and a second visible item axis is
			// higher-authority than a label-only definition fallback.
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitItemCitationAlignedWithContext(pctx, label, text, doc.Citations[item.CitationRef]) &&
				preEmitCitationSupportsVisibleItemAttributeWithContext(pctx, label, text, doc.Citations[item.CitationRef]) {
				continue
			}
			// Citation repair is monotone for exact source syntax. A model may
			// deliberately cite the application site of a decorator, annotation,
			// attribute, macro, or other syntactically rich label. If the current
			// source quote (or a typed endpoint at that exact coordinate) carries
			// the complete label, a later label-only definition fallback is
			// strictly weaker and must not replace it. This reads the item label,
			// citation and typed evidence only; item prose is not an authority.
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationDirectlySupportsExactRichLabelWithContext(pctx, label, doc.Citations[item.CitationRef]) {
				continue
			}
			if preEmitBlockPrefersExactDefinitionCitation(*block) {
				if cit, ok := preEmitUniqueExactEndpointDefinitionCitationForLabelWithContext(pctx, label); ok {
					ref := appendOrReusePreEmitCitation(doc, cit)
					if ref >= 0 && item.CitationRef != ref {
						item.CitationRef = ref
						fixed++
					}
					continue
				}
			}
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitItemCitationAlignedWithContext(pctx, label, text, doc.Citations[item.CitationRef]) {
				continue
			}
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationMatchesAnySourceInventoryCandidate(pctx, doc.Citations[item.CitationRef], label, text) {
				continue
			}
			// A location shared by several directed roles is not one selected
			// relation. After the stronger source/definition selectors above,
			// a label-only fallback must not undo the endpoint ambiguity guard
			// merely because those roles collapse to one citation-pool index.
			if preEmitEndpointOnlyCitationRoleAmbiguous(pctx, label, text, preEmitBlockCitationRoleForms(*block, view)) {
				continue
			}
			// Existing model selections above retain their compatibility rules.
			// Selecting a new source citation cannot use a model aggregate's
			// own support_ref as proof of the member written beside it.
			autoCtx := pctx.forAutomaticSourceCitation()
			match := preEmitUniqueCitationIndex(doc.Citations, item.CitationRef, func(cit types.Citation) bool {
				if preEmitEnumerationDirectoryLabelCitationScoped(*block, label, cit) {
					return true
				}
				return preEmitItemCitationStrictlyAlignedWithContext(autoCtx, label, text, cit)
			})
			if match < 0 {
				match = preEmitUniqueCitationIndex(doc.Citations, item.CitationRef, func(cit types.Citation) bool {
					if preEmitEnumerationDirectoryLabelCitationScoped(*block, label, cit) {
						return true
					}
					return preEmitItemCitationAlignedWithContext(autoCtx, label, text, cit)
				})
			}
			if match >= 0 {
				item.CitationRef = match
				fixed++
				continue
			}
			if cit, ok := preEmitUniqueCandidateCitationForItemWithContext(autoCtx, label, text); ok {
				item.CitationRef = appendOrReusePreEmitCitation(doc, cit)
				fixed++
			}
		}
	}
	return fixed
}

func preEmitCitationDirectlySupportsExactRichLabelWithContext(pctx *preEmitCheckContext, label string, cit types.Citation) bool {
	label = strings.Trim(strings.TrimSpace(label), "`")
	if !preEmitRichSourceSyntaxLabel(label) {
		return false
	}
	if quote := strings.TrimSpace(cit.Quote); preEmitExactRichSourceSyntaxAppears(label, quote) {
		return true
	}
	if pctx == nil {
		return false
	}
	evidence, found := pctx.citedEvidenceItems(cit)
	if !found {
		return false
	}
	for _, ev := range evidence {
		for _, surface := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
			if strings.EqualFold(strings.Trim(strings.TrimSpace(surface), "`"), label) {
				return true
			}
		}
		for _, surface := range ev.SurfaceTerms {
			if strings.EqualFold(strings.Trim(strings.TrimSpace(surface), "`"), label) {
				return true
			}
		}
		if snippet := strings.TrimSpace(ev.Snippet); preEmitExactRichSourceSyntaxAppears(label, snippet) {
			return true
		}
	}
	return false
}

func preEmitExactRichSourceSyntaxAppears(label, source string) bool {
	label = strings.Trim(strings.TrimSpace(label), "`")
	source = strings.TrimSpace(source)
	if label == "" || source == "" {
		return false
	}
	if types.IsCodeIdentitySurface(label) {
		return types.CodeSurfaceAppearsAsToken(label, source)
	}
	return strings.Contains(source, label)
}

func preEmitRichSourceSyntaxLabel(label string) bool {
	label = strings.Trim(strings.TrimSpace(label), "`")
	if label == "" {
		return false
	}
	if strings.HasPrefix(label, "@") || strings.HasPrefix(label, "#") ||
		strings.HasPrefix(label, "[[") || strings.HasPrefix(label, "__attribute") {
		return true
	}
	return strings.ContainsAny(label, "()[]\"'")
}

func normalizeItemCitationRefsByUniquePreEmitCandidateWithContext(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext, pctx *preEmitCheckContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if !preEmitBlockRendersItemSurface(block.Kind) {
			continue
		}
		if preEmitBlockUsesNonSymbolLabelSurface(*block, view) {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			// A standalone relation carrier already owns an exact typed edge
			// identity in edge_anchors[]. Bind its visible row to that same edge
			// before falling back to label-only claim-role matching. This closes
			// the common branching-path failure where the model emits the right
			// relations but assigns citation_ref values in visible path order while
			// citations[] remains in source/evidence order. The repair is allowed
			// only when one model-authored row surface selects one model-authored
			// anchor and that anchor selects one grounded evidence location.
			// Ambiguous aliases or duplicate callsites remain untouched.
			if cit, ok := preEmitUniqueTypedEdgeAnchorCitationForItemWithContext(
				pctx, *block, *item, preEmitBlockCitationRoleForms(*block, view)); ok {
				target := appendOrReusePreEmitCitation(doc, cit)
				if target >= 0 && target != item.CitationRef {
					item.CitationRef = target
					fixed++
				}
				continue
			}
			// A typed relation carried by the block's claim_uses is more
			// specific than a symbol-label lookup. Repair it first so a sibling
			// edge sharing the same caller cannot make the correct citation look
			// ambiguous. The answer relation is not inferred or rewritten: the
			// candidate must already exist as one unique grounded claim role.
			if cit, ok := preEmitUniqueTypedClaimRoleCitationForItemWithContext(
				pctx, *item, preEmitBlockCitationRoleForms(*block, view)); ok {
				target := appendOrReusePreEmitCitation(doc, cit)
				if target >= 0 && target != item.CitationRef {
					item.CitationRef = target
					fixed++
				}
				continue
			}
			surfaces := preEmitItemCitationCandidateSurfaces(*item)
			if len(surfaces) == 0 {
				continue
			}
			ambiguousEndpoint := false
			for _, surface := range surfaces {
				if preEmitEndpointOnlyCitationRoleAmbiguous(pctx, surface.label, surface.text, preEmitBlockCitationRoleForms(*block, view)) {
					ambiguousEndpoint = true
					break
				}
			}
			if ambiguousEndpoint {
				continue
			}
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitItemCitationAlreadyAlignedForAnySurface(pctx, *block, surfaces, doc.Citations[item.CitationRef]) {
				continue
			}
			cit, ok := preEmitUniqueCandidateCitationForItemSurfacesWithContext(pctx.forAutomaticSourceCitation(), surfaces)
			if !ok {
				continue
			}
			target := appendOrReusePreEmitCitation(doc, cit)
			if target < 0 || target == item.CitationRef {
				continue
			}
			item.CitationRef = target
			fixed++
		}
	}
	return fixed
}

func preEmitUniqueTypedEdgeAnchorCitationForItemWithContext(
	pctx *preEmitCheckContext,
	block types.AnswerBlock,
	item types.AnswerBlockItem,
	forms []types.ClaimForm,
) (types.Citation, bool) {
	if pctx == nil || len(block.EdgeAnchors) == 0 || len(forms) == 0 {
		return types.Citation{}, false
	}
	allowed := make(map[types.ClaimForm]bool, len(forms))
	for _, form := range forms {
		if form.SupportsCitationRoleAlignment() {
			allowed[form] = true
		}
	}
	if len(allowed) == 0 {
		return types.Citation{}, false
	}

	type candidate struct {
		anchorKey string
		citation  types.Citation
	}
	seen := map[string]bool{}
	var candidates []candidate
	for _, anchor := range block.EdgeAnchors {
		form := types.ClaimFormForRelation(anchor.RelationKind)
		if !allowed[form] || !preEmitItemSurfaceSelectsTypedEdgeAnchor(item, anchor, form) {
			continue
		}
		anchorKey := strings.Join([]string{
			string(form), strings.TrimSpace(anchor.FromIdentity), strings.TrimSpace(anchor.ToIdentity),
		}, "\x00")
		for _, ev := range pctx.evidenceItems() {
			if !ev.IsCitable() || types.ClaimFormOf(ev) != form ||
				!preEmitEvidenceMatchesTypedEdgeAnchor(ev, anchor) {
				continue
			}
			cit := pctx.canonicalCitation(types.Citation{
				File:          ev.Source,
				Line:          ev.LineStart,
				LineEnd:       ev.LineEnd,
				Scope:         ev.Scope,
				SectionPath:   ev.SectionPath,
				FileRoleLabel: ev.FileRoleLabel,
			})
			locationKey := preEmitCitationLocationKey(cit)
			if locationKey == "" {
				continue
			}
			key := anchorKey + "\x00" + locationKey
			if seen[key] {
				continue
			}
			seen[key] = true
			candidates = append(candidates, candidate{anchorKey: anchorKey, citation: cit})
		}
	}
	if len(candidates) != 1 {
		return types.Citation{}, false
	}
	return candidates[0].citation, true
}

func preEmitItemSurfaceSelectsTypedEdgeAnchor(
	item types.AnswerBlockItem,
	anchor types.DiagramEdgeAnchor,
	form types.ClaimForm,
) bool {
	from := strings.TrimSpace(anchor.FromNode)
	to := strings.TrimSpace(anchor.ToNode)
	if from == "" || to == "" {
		return false
	}
	probe := types.EvidenceItem{
		GroundingStatus: types.GroundingGrounded,
		Subject:         from,
		Object:          to,
	}
	switch form {
	case types.ClaimCallEdge:
		probe.AnchorKind = types.AnchorCall
	case types.ClaimCallbackHandoff:
		probe.AnchorKind = types.AnchorCallback
	case types.ClaimArgumentFlow:
		probe.AnchorKind = types.AnchorArgument
	case types.ClaimImportEdge:
		probe.AnchorKind = types.AnchorImport
	case types.ClaimRegistrationEdge:
		probe.Kind = types.EvidenceRegistration
	default:
		return false
	}
	return types.EvidenceClaimRoleAssertedByAnswerSurface(
		probe, []types.ClaimForm{form}, item.Label, preEmitItemNonLabelSurface(item),
	)
}

func preEmitEvidenceMatchesTypedEdgeAnchor(ev types.EvidenceItem, anchor types.DiagramEdgeAnchor) bool {
	from := strings.TrimSpace(anchor.FromIdentity)
	to := strings.TrimSpace(anchor.ToIdentity)
	if from == "" || to == "" {
		return false
	}
	return diagramRelationEndpointCandidateMatches(ev.Subject, from) &&
		(diagramRelationEndpointCandidateMatches(ev.Object, to) ||
			diagramRelationEndpointCandidateMatches(ev.AnchorSymbol, to))
}

// Ambiguity only prevents a weaker automatic citation substitution. It does
// not reject a document, certify its current citation, or select a relation.
// An explicit supported role surface still uses the existing precise path.
func preEmitEndpointOnlyCitationRoleAmbiguous(pctx *preEmitCheckContext, label, text string, forms []types.ClaimForm) bool {
	if pctx == nil || !types.HasAmbiguousGroundedClaimRoleForExactEndpoint(pctx.evidenceItems(), forms, label) {
		return false
	}
	for _, ev := range pctx.evidenceItems() {
		if types.EvidenceClaimRoleAssertedByAnswerSurface(ev, forms, label, text) {
			return false
		}
	}
	return true
}

func preEmitUniqueTypedClaimRoleCitationForItemWithContext(pctx *preEmitCheckContext, item types.AnswerBlockItem, forms []types.ClaimForm) (types.Citation, bool) {
	if pctx == nil || len(forms) == 0 {
		return types.Citation{}, false
	}
	label := strings.TrimSpace(item.Label)
	if label == "" {
		for _, cell := range item.Cells {
			if strings.TrimSpace(cell) != "" {
				label = strings.TrimSpace(cell)
				break
			}
		}
	}
	text := preEmitItemNonLabelSurface(item)
	if label == "" && text == "" {
		return types.Citation{}, false
	}
	var candidates []types.Citation
	seen := map[string]bool{}
	for _, ev := range pctx.evidenceItems() {
		if ev.GroundingStatus == types.GroundingUngrounded || ev.Source == "" || ev.LineStart <= 0 ||
			!types.EvidenceClaimRoleAssertedByAnswerSurface(ev, forms, label, text) {
			continue
		}
		cit := pctx.canonicalCitation(types.Citation{
			File:          ev.Source,
			Line:          ev.LineStart,
			LineEnd:       ev.LineEnd,
			Scope:         ev.Scope,
			SectionPath:   ev.SectionPath,
			FileRoleLabel: ev.FileRoleLabel,
		})
		key := preEmitCitationLocationKey(cit)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		candidates = append(candidates, cit)
	}
	if len(candidates) != 1 {
		// A row-local endpoint label plus one unique grounded directed relation
		// is still precise even when the model omitted the recommended arrow in
		// visible text. This fallback consumes only the structured label and typed
		// evidence; it never infers a call/import relation from prose.
		if ev, ok := types.UniqueGroundedClaimRoleForExactEndpoint(pctx.evidenceItems(), forms, label); ok {
			return pctx.canonicalCitation(types.Citation{
				File:          ev.Source,
				Line:          ev.LineStart,
				LineEnd:       ev.LineEnd,
				Scope:         ev.Scope,
				SectionPath:   ev.SectionPath,
				FileRoleLabel: ev.FileRoleLabel,
			}), true
		}
		return types.Citation{}, false
	}
	return candidates[0], true
}

type preEmitItemCitationCandidateSurface struct {
	label string
	text  string
}

func preEmitItemCitationCandidateSurfaces(item types.AnswerBlockItem) []preEmitItemCitationCandidateSurface {
	label := strings.TrimSpace(item.Label)
	text := preEmitItemNonLabelSurface(item)
	if label != "" {
		return []preEmitItemCitationCandidateSurface{{label: label, text: text}}
	}
	var out []preEmitItemCitationCandidateSurface
	seen := map[string]bool{}
	add := func(candidate string) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			return
		}
		key := preEmitCodeIdentityKey(candidate)
		if key == "" {
			key = strings.ToLower(candidate)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, preEmitItemCitationCandidateSurface{label: candidate, text: text})
	}
	for _, cell := range item.Cells {
		add(cell)
	}
	add(item.Text)
	return out
}

func preEmitItemCitationAlreadyAlignedForAnySurface(pctx *preEmitCheckContext, block types.AnswerBlock, surfaces []preEmitItemCitationCandidateSurface, cit types.Citation) bool {
	for _, surface := range surfaces {
		if !preEmitItemCitationAlignmentAppliesWithContext(pctx, surface.label, surface.text) {
			continue
		}
		if preEmitItemCitationAlreadyAlignedWithContext(pctx, block, surface.label, surface.text, cit) {
			return true
		}
	}
	return false
}

func preEmitUniqueCandidateCitationForItemSurfacesWithContext(pctx *preEmitCheckContext, surfaces []preEmitItemCitationCandidateSurface) (types.Citation, bool) {
	var out []types.Citation
	seen := map[string]bool{}
	for _, surface := range surfaces {
		if !preEmitItemCitationAlignmentAppliesWithContext(pctx, surface.label, surface.text) {
			continue
		}
		cit, ok := preEmitUniqueCandidateCitationForItemWithContext(pctx, surface.label, surface.text)
		if !ok {
			continue
		}
		key := preEmitCitationLocationKey(cit)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cit)
	}
	if len(out) != 1 {
		return types.Citation{}, false
	}
	return out[0], true
}

func preEmitItemCitationAlignmentAppliesWithContext(pctx *preEmitCheckContext, label, text string) bool {
	return preEmitLabelNeedsCitationAlignment(label) ||
		preEmitItemMatchesPrincipalAggregateMemberWithContext(pctx, label, text)
}

func preEmitItemCitationAlreadyAlignedWithContext(pctx *preEmitCheckContext, block types.AnswerBlock, label, text string, cit types.Citation) bool {
	return preEmitItemCitationAlignedWithContext(pctx, label, text, cit) ||
		preEmitCitationDirectlySupportsExactRichLabelWithContext(pctx, label, cit) ||
		preEmitEnumerationDirectoryLabelCitationScoped(block, label, cit) ||
		preEmitCitationMatchesAnySourceInventoryCandidate(pctx, cit, label, text)
}

func detachInvalidItemCitationRefsWithoutSafeCandidateWithContext(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext, pctx *preEmitCheckContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if !preEmitBlockRendersItemSurface(block.Kind) {
			continue
		}
		if preEmitBlockUsesNonSymbolLabelSurface(*block, view) {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			// An exact accepted evidence identity outranks the older
			// label/surface heuristic. The late evidence-ID binder will restore
			// its citation set; do not detach and schedule a false degradation
			// disclosure first.
			if preEmitItemHasValidEvidenceIdentity(*item, pctx) {
				continue
			}
			if item.CitationRef < 0 || item.CitationRef >= len(doc.Citations) {
				continue
			}
			label := strings.TrimSpace(item.Label)
			if label == "" {
				continue
			}
			text := preEmitItemNonLabelSurface(*item)
			if !preEmitLabelNeedsCitationAlignment(label) &&
				!preEmitItemMatchesPrincipalAggregateMemberWithContext(pctx, label, text) {
				continue
			}
			cit := pctx.canonicalCitation(doc.Citations[item.CitationRef])
			callableLineAligned := false
			if callable, line, ok := preEmitCallableLineLabelParts(label); ok && cit.Line == line {
				callableLineAligned = preEmitCallableSurfaceOwnsCitationWithContext(pctx, callable, cit)
			}
			if callableLineAligned ||
				types.AnswerLocationLabelMatchesCitation(label, cit) ||
				preEmitItemHasAlignedUniqueExplicitSourceLocation(*item, cit) ||
				preEmitEnumerationDirectoryLabelCitationScoped(*block, label, cit) ||
				preEmitCitationEnclosingFunctionSupportsLabel(label, cit) ||
				preEmitCitationSupportsAggregateItemWithContext(pctx, label, text, cit) ||
				preEmitCitationMatchesAnyMemberSetExplicitSupportRef(pctx, label, cit) {
				continue
			}
			if surface, ok := types.ParseAnswerSourceLocationSurface(label); ok &&
				types.AnswerSourceLocationSurfaceMatchesCitation(surface, cit) {
				continue
			}
			evidence, found := pctx.citedEvidenceItems(cit)
			if found && (preEmitDecoratedItemLabelMatchesAnyEvidenceEndpoint(label, text, evidence) ||
				preEmitLabelMatchesAnyEvidenceEndpoint(label, evidence)) {
				continue
			}
			if !found {
				continue
			}
			if len(preEmitCandidateCitationLocationsForAggregateItemWithContext(pctx, label, text, 1)) > 0 ||
				len(preEmitCandidateCitationLocationsForLabelWithContext(pctx, label, 1)) > 0 {
				continue
			}
			item.CitationRef = -1
			pctx.recordDetachedCitationItem(block.ID, item.ID, label)
			fixed++
		}
	}
	return fixed
}

func preEmitUniqueExplicitSurfaceCitationIndex(doc *types.AnswerDocumentV2, pctx *preEmitCheckContext, label, text string) (int, bool) {
	if doc == nil || len(doc.Citations) == 0 {
		return -1, false
	}
	surfaces := preEmitExplicitSourceLocationSurfaces(label, text)
	if len(surfaces) != 1 {
		return -1, false
	}
	surface := surfaces[0]
	matches := make([]int, 0, 1)
	seen := map[string]bool{}
	for idx, cit := range doc.Citations {
		if pctx != nil {
			cit = pctx.canonicalCitation(cit)
		}
		if !types.AnswerSourceLocationSurfaceMatchesCitation(surface, cit) {
			continue
		}
		key := preEmitCitationLocationKey(cit)
		if key == "" {
			continue
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		matches = append(matches, idx)
	}
	if len(matches) != 1 {
		return -1, false
	}
	return matches[0], true
}

func preEmitUniqueCallableLineLabelCitationIndex(doc *types.AnswerDocumentV2, pctx *preEmitCheckContext, label string) (int, bool) {
	if doc == nil || pctx == nil || len(doc.Citations) == 0 {
		return -1, false
	}
	callable, line, ok := preEmitCallableLineLabelParts(label)
	if !ok {
		return -1, false
	}
	matches := make([]int, 0, 1)
	seen := map[string]bool{}
	for idx, candidate := range doc.Citations {
		cit := pctx.canonicalCitation(candidate)
		if cit.Line != line || !preEmitCallableSurfaceOwnsCitationWithContext(pctx, callable, cit) {
			continue
		}
		key := preEmitCitationLocationKey(cit)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		matches = append(matches, idx)
	}
	if len(matches) != 1 {
		return -1, false
	}
	return matches[0], true
}

func preEmitCallableLineLabelParts(label string) (string, int, bool) {
	label = strings.Trim(strings.TrimSpace(label), "`'\" ")
	if base, _, ok := types.AnswerAggregateDecoratedLabelParts(label); ok {
		label = strings.TrimSpace(base)
	}
	if label == "" {
		return "", 0, false
	}
	if _, ok := types.ParseAnswerSourceLocationSurface(label); ok {
		return "", 0, false
	}
	colon := strings.LastIndex(label, ":")
	if colon <= 0 || colon >= len(label)-1 {
		return "", 0, false
	}
	line, err := strconv.Atoi(strings.TrimSpace(label[colon+1:]))
	callable := strings.TrimSpace(label[:colon])
	if err != nil || line <= 0 || !types.IsCodeIdentitySurface(callable) {
		return "", 0, false
	}
	return callable, line, true
}

func preEmitCallableSurfaceOwnsCitationWithContext(pctx *preEmitCheckContext, callable string, cit types.Citation) bool {
	if pctx == nil || strings.TrimSpace(callable) == "" || cit.Line <= 0 {
		return false
	}
	for _, ev := range pctx.evidenceItems() {
		if ev.LineStart != cit.Line || !preEmitPathMatches(ev.Source, cit.File) {
			continue
		}
		for _, owner := range []string{ev.Subject, ev.OwnerSymbol} {
			if preEmitEnclosingFunctionSurfaceMatches(callable, owner) {
				return true
			}
		}
	}
	if preEmitEnclosingFunctionSurfaceMatches(callable, cit.EnclosingFunction) {
		return true
	}
	_, member, qualified := preEmitQualifiedCodeSurfaceParts(callable)
	if qualified {
		// A qualified callable explicitly selects its owner. The exact typed
		// evidence/enclosing-function lanes above are the only authorities that
		// may prove it; stripping the owner here would let A.create:N claim a
		// same-line citation owned by B.create.
		return false
	}
	member = callable
	_, enclosingMember, enclosingQualified := preEmitQualifiedCodeSurfaceParts(cit.EnclosingFunction)
	if !enclosingQualified {
		enclosingMember = preEmitNormalizeCallableSurface(cit.EnclosingFunction)
	}
	return preEmitCodeIdentityKey(member) != "" &&
		preEmitCodeIdentityKey(member) == preEmitCodeIdentityKey(enclosingMember)
}

func preEmitExplicitSourceLocationSurfaces(parts ...string) []types.AnswerSourceLocationSurface {
	seen := map[string]bool{}
	var out []types.AnswerSourceLocationSurface
	add := func(surface types.AnswerSourceLocationSurface) {
		if surface.File == "" || surface.LineStart <= 0 {
			return
		}
		key := strings.ToLower(strings.ReplaceAll(surface.File, `\`, `/`)) + ":" + strconv.Itoa(surface.LineStart)
		if surface.LineEnd > 0 && surface.LineEnd != surface.LineStart {
			key += "-" + strconv.Itoa(surface.LineEnd)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, surface)
	}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, loc, ok := types.ParseAnswerSupportRefMemberLocation(part); ok {
			add(loc)
		}
		for _, token := range preEmitSourceLocationSurfaceTokens(part) {
			if loc, ok := types.ParseAnswerSourceLocationSurface(token); ok {
				add(loc)
			}
		}
	}
	return out
}

func preEmitSourceLocationSurfaceTokens(text string) []string {
	text = strings.ReplaceAll(text, `\`, `/`)
	fields := strings.FieldsFunc(text, func(r rune) bool {
		if r == '/' || r == '.' || r == ':' || r == '_' || r == '-' || r == '+' || r == '@' {
			return false
		}
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, field := range fields {
		token := strings.Trim(field, "`'\"()[]{}<>，,。;；")
		if token == "" || !strings.Contains(token, ":") {
			continue
		}
		key := strings.ToLower(token)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, token)
	}
	return out
}

func preEmitEnumerationDirectoryLabelCitationScoped(block types.AnswerBlock, label string, cit types.Citation) bool {
	if !preEmitBlockSharesFacet(block, []string{string(types.FacetEnumerationItem)}) {
		return false
	}
	labelKey := preEmitCodeIdentityKey(label)
	if len(labelKey) < 3 || strings.TrimSpace(cit.File) == "" || cit.Line <= 0 {
		return false
	}
	file := strings.Trim(strings.ReplaceAll(cit.File, `\`, `/`), "/")
	parts := strings.Split(file, "/")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts[:len(parts)-1] {
		if preEmitCodeIdentityKey(part) == labelKey {
			return true
		}
	}
	return false
}

func preEmitBlockPrefersExactDefinitionCitation(block types.AnswerBlock) bool {
	for _, claim := range block.ClaimUses {
		if claim.ClaimForm == types.ClaimDefinitionFact {
			return true
		}
		switch claim.FacetID {
		case string(types.FacetEnumerationItem),
			string(types.FacetResolvedLiteralOrSymbol),
			string(types.FacetCurrentCodePath):
			return true
		}
	}
	for _, facet := range block.FacetIDs {
		switch facet {
		case string(types.FacetEnumerationItem),
			string(types.FacetResolvedLiteralOrSymbol),
			string(types.FacetCurrentCodePath):
			return true
		}
	}
	return false
}

func normalizeOutOfRangeItemCitationRefsByEvidenceSurfaceWithContext(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext, pctx *preEmitCheckContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if !preEmitBlockRendersItemSurface(block.Kind) {
			continue
		}
		if preEmitBlockUsesNonSymbolLabelSurface(*block, view) {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			if item.CitationRef < len(doc.Citations) {
				continue
			}
			label := strings.TrimSpace(item.Label)
			text := preEmitItemNonLabelSurface(*item)
			if label == "" && strings.TrimSpace(text) == "" {
				continue
			}
			if cit, ok := preEmitPreferredCandidateCitationForItemWithContext(pctx, label, text); ok {
				item.CitationRef = appendOrReusePreEmitCitation(doc, cit)
				fixed++
				continue
			}
			if cit, ok := preEmitUniqueEvidenceCitationForItemSurfaceWithContext(pctx, label, text); ok {
				item.CitationRef = appendOrReusePreEmitCitation(doc, cit)
				fixed++
			}
		}
	}
	return fixed
}

func preEmitUniqueEvidenceCitationForItemSurfaceWithContext(pctx *preEmitCheckContext, label, text string) (types.Citation, bool) {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return types.Citation{}, false
	}
	label = strings.TrimSpace(label)
	text = strings.TrimSpace(text)
	if label == "" && text == "" {
		return types.Citation{}, false
	}
	if cit, ok := preEmitUniqueSurfaceTermEvidenceCitationForItemSurfaceWithContext(pctx, label, text); ok {
		return cit, true
	}
	var out []types.Citation
	seen := make(map[string]bool)
	for _, ev := range pctx.evidenceItems() {
		if ev.GroundingStatus == types.GroundingUngrounded ||
			strings.TrimSpace(ev.Source) == "" ||
			ev.LineStart <= 0 {
			continue
		}
		if !preEmitItemSurfaceMentionsEvidence(label, text, ev) {
			continue
		}
		cit := pctx.canonicalCitation(types.Citation{
			File:          ev.Source,
			Line:          ev.LineStart,
			LineEnd:       ev.LineEnd,
			Scope:         ev.Scope,
			SectionPath:   ev.SectionPath,
			FileRoleLabel: ev.FileRoleLabel,
		})
		if cit.File == "" || cit.Line <= 0 {
			continue
		}
		key := preEmitCitationLocationKey(cit)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cit)
	}
	if len(out) != 1 {
		return types.Citation{}, false
	}
	return out[0], true
}

func preEmitUniqueSurfaceTermEvidenceCitationForItemSurfaceWithContext(pctx *preEmitCheckContext, label, text string) (types.Citation, bool) {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return types.Citation{}, false
	}
	var out []types.Citation
	seen := make(map[string]bool)
	for _, ev := range pctx.evidenceItems() {
		if ev.GroundingStatus == types.GroundingUngrounded ||
			strings.TrimSpace(ev.Source) == "" ||
			ev.LineStart <= 0 ||
			!preEmitItemSurfaceMentionsEvidenceSurfaceTerm(label, text, ev) {
			continue
		}
		cit := pctx.canonicalCitation(types.Citation{
			File:          ev.Source,
			Line:          ev.LineStart,
			LineEnd:       ev.LineEnd,
			Scope:         ev.Scope,
			SectionPath:   ev.SectionPath,
			FileRoleLabel: ev.FileRoleLabel,
		})
		if cit.File == "" || cit.Line <= 0 {
			continue
		}
		key := preEmitCitationLocationKey(cit)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cit)
	}
	if len(out) != 1 {
		return types.Citation{}, false
	}
	return out[0], true
}

func preEmitItemSurfaceMentionsEvidence(label, text string, ev types.EvidenceItem) bool {
	surface := strings.TrimSpace(strings.Join([]string{label, text}, "\n"))
	if surface == "" {
		return false
	}
	for _, endpoint := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
		if preEmitCodeSurfaceAppearsVerbatim(endpoint, surface) {
			return true
		}
	}
	if preEmitItemSurfaceMentionsEvidenceSurfaceTerm(label, text, ev) {
		return true
	}
	if preEmitSourceSurfaceMatchesLabel(label, ev.Source) {
		return true
	}
	return false
}

func preEmitItemSurfaceMentionsEvidenceSurfaceTerm(label, text string, ev types.EvidenceItem) bool {
	surface := strings.TrimSpace(strings.Join([]string{label, text}, "\n"))
	if surface == "" {
		return false
	}
	for _, term := range ev.SurfaceTerms {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		if preEmitCodeSurfaceAppearsVerbatim(term, surface) ||
			preEmitTextContainsLoose(surface, term) {
			return true
		}
	}
	return false
}

func preEmitSourceSurfaceMatchesLabel(label, source string) bool {
	label = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(label, `\`, `/`)))
	source = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(source, `\`, `/`)))
	if label == "" || source == "" {
		return false
	}
	if source == label || strings.HasSuffix(source, "/"+label) {
		return true
	}
	base := filepath.Base(label)
	if base == "." || base == "/" || base == "" {
		return false
	}
	return strings.Contains(base, ".") && filepath.Base(source) == base
}

func preEmitUniqueCitationIndex(citations []types.Citation, exclude int, matches func(types.Citation) bool) int {
	if len(citations) == 0 || matches == nil {
		return -1
	}
	match := -1
	for i, cit := range citations {
		if i == exclude {
			continue
		}
		if !matches(cit) {
			continue
		}
		if match >= 0 {
			return -1
		}
		match = i
	}
	return match
}

func preEmitUniqueCandidateCitationForItem(ctx *types.BusContext, label, text string) (types.Citation, bool) {
	return preEmitUniqueCandidateCitationForItemWithContext(newPreEmitCheckContext(ctx), label, text)
}

func preEmitUniqueCandidateCitationForItemWithContext(pctx *preEmitCheckContext, label, text string) (types.Citation, bool) {
	var out []types.Citation
	seen := make(map[string]bool)
	add := func(cit types.Citation) {
		cit = pctx.canonicalCitation(cit)
		if cit.File == "" || cit.Line <= 0 {
			return
		}
		// Candidate collection is deliberately broad: a hop label such as
		// `caller -> callee` can surface every edge that shares caller. Before
		// deciding uniqueness, apply the same typed role/direction alignment as
		// the pre-emit checker. Otherwise a uniquely correct edge is hidden by
		// its siblings and an already-computed citation repair is left as a soft
		// advisory. This reads grounded evidence only; it does not infer a
		// relation from answer prose.
		if !preEmitItemCitationAlignedWithContext(pctx, label, text, cit) {
			return
		}
		key := preEmitCitationLocationKey(cit)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, cit)
	}
	for _, loc := range preEmitCandidateCitationLocationsForAggregateItemWithContext(pctx, label, text, 8) {
		if cit, ok := parsePreEmitCitationLocation(loc); ok {
			add(cit)
		}
	}
	for _, loc := range preEmitCandidateCitationLocationsForLabelWithContext(pctx, label, 8) {
		if cit, ok := parsePreEmitCitationLocation(loc); ok {
			add(cit)
		}
	}
	if len(out) != 1 {
		return types.Citation{}, false
	}
	return out[0], true
}

func preEmitPreferredCandidateCitationForItemWithContext(pctx *preEmitCheckContext, label, text string) (types.Citation, bool) {
	if cit, ok := preEmitUniqueCandidateCitationForItemWithContext(pctx, label, text); ok {
		return cit, true
	}
	for _, loc := range preEmitCandidateCitationLocationsForAggregateItemWithContext(pctx, label, text, 1) {
		if cit, ok := parsePreEmitCitationLocation(loc); ok {
			return cit, true
		}
	}
	for _, loc := range preEmitCandidateCitationLocationsForLabelWithContext(pctx, label, 1) {
		if cit, ok := parsePreEmitCitationLocation(loc); ok {
			return cit, true
		}
	}
	return types.Citation{}, false
}

func appendOrReusePreEmitCitation(doc *types.AnswerDocumentV2, cit types.Citation) int {
	if doc == nil {
		return -1
	}
	if ref := findPreEmitCitation(doc.Citations, cit); ref >= 0 {
		return ref
	}
	doc.Citations = append(doc.Citations, cit)
	return len(doc.Citations) - 1
}

func parsePreEmitCitationLocation(loc string) (types.Citation, bool) {
	loc = strings.TrimSpace(loc)
	idx := strings.LastIndex(loc, ":")
	if idx <= 0 || idx >= len(loc)-1 {
		return types.Citation{}, false
	}
	line, err := strconv.Atoi(strings.TrimSpace(loc[idx+1:]))
	if err != nil || line <= 0 {
		return types.Citation{}, false
	}
	file := strings.TrimSpace(loc[:idx])
	if file == "" {
		return types.Citation{}, false
	}
	return types.Citation{File: file, Line: line}, true
}

func preEmitItemCitationAligned(ctx *types.BusContext, label, text string, cit types.Citation) bool {
	return preEmitItemCitationAlignedWithContext(newPreEmitCheckContext(ctx), label, text, cit)
}

func preEmitItemCitationAlignedWithContext(pctx *preEmitCheckContext, label, text string, cit types.Citation) bool {
	if callable, line, ok := preEmitCallableLineLabelParts(label); ok &&
		cit.Line == line && preEmitCallableSurfaceOwnsCitationWithContext(pctx, callable, pctx.canonicalCitation(cit)) {
		return true
	}
	if preEmitItemCitationStrictlyAlignedWithContext(pctx, label, text, cit) {
		return true
	}
	evidence, found := pctx.citedEvidenceItems(cit)
	return found && preEmitDecoratedItemLabelMatchesAnyEvidenceEndpoint(label, text, evidence)
}

// preEmitCitationSupportsVisibleItemAttributeWithContext reports whether the
// selected evidence line grounds not only the item's principal member label,
// but also a second typed axis visibly carried by the item (for example a
// route, owner, default, registration target, or other relation endpoint).
// Such a line is more specific to a two-axis row than the member's declaration
// and must not be replaced by the label-only definition fallback.
func preEmitCitationSupportsVisibleItemAttributeWithContext(pctx *preEmitCheckContext, label, text string, cit types.Citation) bool {
	if pctx == nil {
		return false
	}
	evidence, found := pctx.citedEvidenceItems(cit)
	if !found {
		return false
	}
	baseKey := preEmitCodeIdentityKey(preEmitDefinitionCitationLabelBase(label))
	if baseKey == "" {
		return false
	}
	surface := strings.TrimSpace(strings.Join([]string{label, text}, "\n"))
	for _, ev := range evidence {
		if !preEmitEvidenceExactEndpointKeyMatches(ev, baseKey) {
			continue
		}
		if preEmitItemSurfaceMentionsEvidenceSurfaceTerm(label, text, ev) {
			return true
		}
		for _, attribute := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
			attribute = strings.TrimSpace(attribute)
			if attribute == "" || preEmitCodeIdentityKey(attribute) == baseKey {
				continue
			}
			if preEmitCodeSurfaceAppearsVerbatim(attribute, surface) || preEmitTextContainsLoose(surface, attribute) {
				return true
			}
		}
	}
	return false
}

func preEmitItemCitationStrictlyAlignedWithContext(pctx *preEmitCheckContext, label, text string, cit types.Citation) bool {
	cit = pctx.canonicalCitation(cit)
	if types.AnswerLocationLabelMatchesCitation(label, cit) {
		return true
	}
	if preEmitCitationEnclosingFunctionSupportsLabel(label, cit) {
		return true
	}
	if preEmitCitationEnclosingFunctionConflictsWithQualifiedLabel(label, cit) {
		return false
	}
	if preEmitCitationSupportsAggregateItemWithContext(pctx, label, text, cit) {
		return true
	}
	if surface, ok := types.ParseAnswerSourceLocationSurface(label); ok {
		return types.AnswerSourceLocationSurfaceMatchesCitation(surface, cit)
	}
	evidence, found := pctx.citedEvidenceItems(cit)
	return found && preEmitLabelMatchesAnyEvidenceEndpoint(label, evidence)
}

func preCheckCallChainItemCitationRoleAlignment(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctxOpt ...*types.BusContext) []emitFixHint {
	return preCheckCallChainItemCitationRoleAlignmentWithContext(doc, view, newPreEmitCheckContext(ctxOpt...))
}

func preCheckCallChainItemCitationRoleAlignmentWithContext(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return nil
	}
	ctx := pctx.ctx
	allEvidence := pctx.evidenceItems()
	if len(allEvidence) == 0 {
		return nil
	}
	type mismatch struct {
		blockID string
		itemID  string
		edge    string
		got     string
		want    string
	}
	var mismatches []mismatch
	for _, b := range doc.Blocks {
		forms := preEmitBlockCitationRoleForms(b, view)
		if len(forms) == 0 {
			continue
		}
		for _, item := range b.Items {
			var cit types.Citation
			var cited []types.EvidenceItem
			hasCitation := false
			for _, ref := range types.AnswerBlockItemCitationRefs(item) {
				if ref < 0 || ref >= len(doc.Citations) {
					continue
				}
				if !hasCitation {
					cit, hasCitation = doc.Citations[ref], true
				}
				if items, found := pctx.citedEvidenceItems(doc.Citations[ref]); found {
					cited = append(cited, items...)
				}
			}
			if !hasCitation {
				continue
			}
			if preEmitItemUsesRequestedSourceLocationShape(ctx, b, item, cit) {
				continue
			}
			expected, ok := preEmitClaimRoleMentionedByItemSurface(item, forms, allEvidence, cited)
			if !ok {
				continue
			}
			if types.EvidenceSetContainsSameClaimRole(cited, expected) {
				continue
			}
			mismatches = append(mismatches, mismatch{
				blockID: b.ID,
				itemID:  item.ID,
				edge:    types.EvidenceClaimRoleName(expected),
				got:     fmt.Sprintf("%s:%d", strings.TrimSpace(cit.File), cit.Line),
				want:    types.EvidenceClaimRoleLocation(expected),
			})
		}
	}
	if len(mismatches) == 0 {
		return nil
	}
	parts := make([]string, 0, len(mismatches))
	for _, m := range mismatches {
		parts = append(parts, fmt.Sprintf("block=%q item=%q asserts %s but cites %s; cite %s", m.blockID, m.itemID, m.edge, m.got, m.want))
	}
	return []emitFixHint{{
		Field: "blocks[].items[].citation_ref",
		ExpectedShape: "each item whose visible label/text/cells name a typed evidence role must cite the evidence line for that same role: " +
			strings.Join(parts, "; "),
		Reason: "item citations must support the typed role asserted by the item; definition lines or adjacent items cannot stand in for a different role named in the item surface.",
	}}
}

const diagramRelationSurgicalRepairInstruction = " Only edge pairs listed by the relation-gate hints for this draft failed this relation gate; preserve every visible edge and anchor not listed by any of those hints. Correct or remove only the listed edge pairs."

// diagramStaleAnchorBoundaryTeaching is the single model-facing teaching
// sentence for typed_anchor_without_visible_edge (colleague_merge_audit §40.57
// 合流复核收编). It used to be always-on prose of the relation-gate hint, so a
// reversed anchor — which is never reported as stale — still read "restore
// the arrow or remove stale metadata" beside the alignment teaching. It is now
// issue-keyed like every other boundary sentence: appended only when a stale
// anchor is actually in the mismatch list.
const diagramStaleAnchorBoundaryTeaching = " A typed_anchor_without_visible_edge mismatch means one diagram-local edge_anchors entry owns no matching visible body edge: restore the one matching evidence-backed arrow or remove that stale anchor instead of keeping a hidden metadata-only graph; never manufacture a self-loop or a new bridge to satisfy metadata."

// diagramReversedAnchorBoundaryTeaching is the single model-facing teaching
// sentence for typed_anchor_reversed_against_visible_edge (colleague_merge_audit
// §40.57). It is issue-keyed like the occurrence/operator boundaries above and
// appended only when that issue is present. The pre-emit gate reports the
// contradiction; the model owns both the anchor and the arrow and chooses the
// alignment. The system never swaps the anchor on the model's behalf.
const diagramReversedAnchorBoundaryTeaching = " A typed_anchor_reversed_against_visible_edge mismatch means one edge_anchors entry and its own visible arrow point in opposite directions on the same endpoint pair. Both are yours: keep the diagram and align them, either by swapping from_node/to_node (and from_identity/to_identity together) on that anchor, or by reversing the arrow. For relation_kind=type_relation the honest direction is subtype / implementing type / embedded type -> superclass / interface / trait / protocol, so in class syntax the anchor's to_node is the endpoint the arrowhead points at (Base <|.. Impl is Impl -> Base). Do not delete the diagram or the anchor merely to satisfy this mismatch."

func preCheckDiagramCallEdgeEvidenceAlignment(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) []emitFixHint {
	var standaloneHints []emitFixHint
	standaloneHints = append(standaloneHints, preCheckRequiredRuntimeDiagramRelation(doc, view, pctx)...)
	standaloneHints = append(standaloneHints, preCheckStandaloneCallChainRelationAnchorPresence(doc, view, pctx)...)
	standaloneHints = append(standaloneHints, preCheckStandaloneTypedRelationVisibility(doc)...)
	if pctx == nil {
		return standaloneHints
	}
	if hints := preCheckPrincipalTypedRelationDiagramMembership(doc, pctx); len(hints) > 0 {
		return append(standaloneHints, hints...)
	}
	if hints := preCheckStandaloneCallChainSemanticHandoffCoverage(doc, view, pctx); len(hints) > 0 {
		return append(standaloneHints, hints...)
	}
	// Runtime temporal frame diagrams and source-code relation diagrams may
	// coexist in one answer. Route only the blocks whose visible endpoint
	// multiset is proved by one complete report-local trace result to the
	// runtime authority; all sibling blocks continue through the source gate.
	// This is independent of QF family: a bounded trace state/flow question can
	// legitimately have Family=generic + AxisFlow without becoming source code.
	runtimeOwned, runtimeHints := preCheckReportLocalRuntimeTemporalDiagramAuthority(doc, pctx)
	if len(runtimeHints) > 0 {
		return append(standaloneHints, runtimeHints...)
	}
	if len(runtimeOwned) > 0 {
		copyDoc := *doc
		copyDoc.Blocks = make([]types.AnswerBlock, 0, len(doc.Blocks)-len(runtimeOwned))
		for i, block := range doc.Blocks {
			if !runtimeOwned[i] {
				copyDoc.Blocks = append(copyDoc.Blocks, block)
			}
		}
		doc = &copyDoc
	}
	if hints := preCheckRuntimeTraceTemporalDiagramAuthority(doc, view, pctx); len(hints) > 0 {
		return append(standaloneHints, hints...)
	}
	// Exact registered-export handoffs are non-call semantic bindings. When the
	// model copies one into a standalone principal relation carrier, the typed
	// dispatch receipt is its authority. Remove only those exact rows from the
	// ordinary source-edge pass so it does not incorrectly demand that a
	// cross-file semantic join appear as one physical registration statement.
	// Mermaid blocks never enter this exception.
	doc = preEmitDocumentWithoutStandaloneSemanticHandoffAnchors(doc, pctx)
	evidence := pctx.evidenceItems()
	if view != nil && view.RelationAxis == types.AxisFlow {
		if pctx.groundCtx == nil && pctx.ctx != nil {
			pctx.groundCtx = ground.BuildContext(pctx.ctx)
		}
		evidence = preEmitEvidenceWithGroundedDiagramPrecedence(doc, view, evidence, pctx.groundCtx)
	}
	// The relation member-set gate and the diagram relation gate must consume
	// the same exact provider rows. In particular, Go interface satisfaction is
	// represented by Graph.ImplementersOf rather than an explicit source
	// declaration, so a valid implementer roster can exist without an explorer-
	// emitted relationship EvidenceItem. Project only coverage-gate-eligible
	// typed candidates, and only when the model has explicitly authored a
	// type_relation anchor. This authorizes that exact direction; it does not
	// add an edge, choose a member, or inspect labels/request/prose.
	evidence = preEmitEvidenceWithExactTypedDiagramRelations(doc, pctx.ctx, evidence)
	stagePrecedence := diagramVerifiedReadModeStagePrecedence(pctx.ctx, view)
	stageEdgeAuthority := diagramVerifiedReadModeStageEdgeAuthority(pctx.ctx, view)
	var requestModel *types.RequestModel
	if pctx.ctx != nil && pctx.ctx.AnalysisIR != nil {
		requestModel = &pctx.ctx.AnalysisIR.RequestModel
	}
	mismatches := diagramCallEdgeEvidenceMismatchesWithRequestModel(
		doc, view, evidence, stageEdgeAuthority, requestModel, runtimeDiagramRelationsForContext(pctx.ctx),
	)
	var semanticHandoffs []types.DiagramEdgeAnchor
	if pctx.ctx != nil && pctx.ctx.Mutable != nil {
		semanticHandoffs = pctx.ctx.Mutable.FinalizerTypedRelationSemanticHandoffAnchors()
	}
	mismatches = diagramMismatchesWithoutExactSemanticHandoffReceipts(
		doc, mismatches, semanticHandoffs,
	)
	if len(mismatches) == 0 {
		mismatches = DiagramRequestedStagePrecedenceSpineMismatches(doc, view, stagePrecedence)
	}
	if len(mismatches) == 0 {
		return standaloneHints
	}
	failurePairs := diagramRelationFailurePairFingerprints(mismatches)
	failureIssues := diagramRelationFailureIssueValues(mismatches)
	groundedAnchorPatchJSON := diagramGroundedAnchorPatchJSON(doc, mismatches)
	relationRepairDelta := diagramRelationRepairDeltaJSON(
		doc, pctx.ctx, mismatches, evidence, stagePrecedence,
	)
	if mismatches[0].Issue == diagramNativeSequenceEventOrderConflict || mismatches[0].Issue == diagramNativeNoteBindingUnavailable {
		parts := make([]string, 0, len(mismatches))
		for _, mismatch := range mismatches {
			parts = append(parts, mismatch.nativeSequenceOrderDetail)
		}
		expected := "Use emit_answer_document_patch replace_blocks for the named diagram: move the existing event statements into the exact native order below, keeping their labels, endpoint tuples and other block fields. Move repeated-pair edge_anchors in the same occurrence order. Update runtime_notes_v1.body_line when moving a selected note. Preserve siblings with unchanged_block_ids. Do not use diagram_edge_edits removal/addition to repair time order. If an older atomic lease still blocks replacement, use full emit_answer_document with the same preserved siblings. Alternatively choose a genuinely nonsequential relation graph (omit sequence-only runtime_notes_v1), or omit an optional diagram; no new causal bridge is authorized. "
		var delta types.AnswerDiagramRelationRepairDelta
		if json.Unmarshal([]byte(relationRepairDelta), &delta) == nil && types.NewAnswerDiagramRelationRepairLease(doc, delta.Failures, delta.AllowedAdditions) != nil {
			expected = "Use the current diagram_edge_edits refs in one transaction: remove the selected out-of-order statement by failure_ref, then add that exact same event by addition_ref at a current placement_ref. Preserve every event tuple and count; remove-only, duplicate events and stale positions are rejected. Preserve siblings with unchanged_block_ids. Positions grant no relation or causal authority. "
		}
		reason := "The exact native source/window/clock tuples prove the selected event/note points, but the model placed an earlier point below a later point in one linear sequence region. No label timestamp, prose, source-call ordering or cross-branch total order was inferred."
		if mismatches[0].Issue == diagramNativeNoteBindingUnavailable {
			expected = "Use replace_blocks for the named diagram to correct runtime_notes_v1 selector/point/node_id/body_line against current published native choices, preserving its other fields and sibling blocks. If the owner/span is unavailable, omit the optional selector and retain an honest unproven note. If an older atomic lease blocks replacement, use full emit_answer_document with preserved siblings. "
			reason = "A selected native note lacks a current exact owner/span/source binding or no longer addresses its selected statement; readable names and note text do not grant identity."
		}
		return append(standaloneHints, emitFixHint{
			Field:                          "blocks[kind=diagram].diagram.body AND blocks[].edge_anchors[]",
			HardSignal:                     preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds:            preEmitDiagramMismatchBlockKinds(doc, mismatches),
			ExpectedShape:                  expected + strings.Join(parts, "; "),
			Reason:                         reason,
			DiagramRelationFailurePairs:    failurePairs,
			DiagramRelationFailureIssues:   failureIssues,
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
	}
	if mismatches[0].Issue == diagramRequestedStageSpineIncomplete {
		parts := make([]string, 0, len(mismatches))
		for _, mismatch := range mismatches {
			parts = append(parts, fmt.Sprintf("%s -> %s", mismatch.FromSymbol, mismatch.ToSymbol))
		}
		return append(standaloneHints, emitFixHint{
			Field:               "blocks[kind=diagram].diagram.body AND blocks[].edge_anchors[relation_kind=precedence]",
			HardSignal:          preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds: preEmitDiagramMismatchBlockKinds(doc, mismatches),
			ExpectedShape: "preserve supporting grounded diagrams if useful, and make at least one model-authored diagram contain the complete connected requested precedence spine using visible edges plus relation_kind=precedence owners. Missing from the best current diagram: " +
				strings.Join(parts, "; "),
			Reason:                         "checkout-verified requested stage relations are principal answer scope. Supporting call or implementation-detail diagrams may accompany that scope but cannot replace it; this check reads only the model-authored visible relation spine and never inserts or rewrites an edge.",
			DiagramRelationFailurePairs:    failurePairs,
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
	}
	if mismatches[0].Issue == diagramCallEdgeIssueDuplicateParticipant {
		parts := make([]string, 0, len(mismatches))
		for _, mismatch := range mismatches {
			parts = append(parts, fmt.Sprintf(
				"block=%q identity=%s aliases=%s,%s",
				mismatch.BlockID, mismatch.FromSymbol, mismatch.FromNode, mismatch.ToNode,
			))
		}
		return append(standaloneHints, emitFixHint{
			Field:               "blocks[kind=diagram].diagram.body AND blocks[].edge_anchors[]",
			HardSignal:          preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds: preEmitDiagramMismatchBlockKinds(doc, mismatches),
			ExpectedShape: "declare each exact typed call endpoint under one Mermaid alias; reuse that one alias on every body edge, and set edge_anchors[].from_node/to_node to the verbatim alias IDs used by the body. Remove the duplicate participant declaration rather than renaming the typed endpoint: " +
				strings.Join(parts, "; ") + diagramRelationSurgicalRepairInstruction,
			Reason:                         "multiple aliases for one exact typed call endpoint make body-edge identity ambiguous and can disguise valid calls as missing anchors. Owner/class presentation participants remain legal when exact message operations distinguish their typed call edges.",
			DiagramRelationFailurePairs:    failurePairs,
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
	}
	standaloneMismatches, diagramMismatches := preEmitPartitionStandaloneStructuredRelationMismatches(doc, mismatches)
	hints := make([]emitFixHint, 0, len(standaloneHints)+6)
	hints = append(hints, standaloneHints...)
	if len(standaloneMismatches) > 0 {
		parts := make([]string, 0, len(standaloneMismatches))
		for _, mismatch := range standaloneMismatches {
			parts = append(parts, fmt.Sprintf(
				"block=%q issue=%s relation_kind=%s identity=%s -> %s",
				mismatch.BlockID, mismatch.Issue, mismatch.Relation,
				mismatch.FromSymbol, mismatch.ToSymbol,
			))
		}
		localCandidates := preEmitStandaloneRelationRepairCandidateGuidance(standaloneMismatches, evidence, 6)
		expectedShape := "a principal structured relation list/table may carry edge_anchors without a Mermaid block, but every row must preserve the exact typed relation and include both from_identity and to_identity from one citable recipe. " + types.AnswerDocumentStandaloneRelationLabelTeaching + " Correct/remove only unsupported rows. No diagram is required. Mismatches: " + strings.Join(parts, "; ")
		if localCandidates != "" {
			expectedShape += ". Exact citable relation alternatives for the same endpoint pair(s), supplied only as optional local repair choices: " + localCandidates + ". Select a row only when it expresses the relation you intend; otherwise remove the unsupported anchor."
		}
		hints = append(hints, emitFixHint{
			Field:                          "blocks[kind=ordered_list|bullet_list|table].edge_anchors[]",
			HardSignal:                     preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds:            preEmitDiagramMismatchBlockKinds(doc, standaloneMismatches),
			ExpectedShape:                  expectedShape,
			Reason:                         "the model explicitly attached schema-valid typed relations to a principal structured carrier. Those assertions must use the same source authority as a diagram; silently dropping their metadata would let block kind change relation truth. This check reads only claim_uses, edge_anchors, and citable typed evidence, never list prose, labels, request text, or rendered output.",
			DiagramRelationFailurePairs:    diagramRelationFailurePairFingerprints(standaloneMismatches),
			DiagramRelationFailureIssues:   diagramRelationFailureIssueValues(standaloneMismatches),
			RelationRepairOrdinaryBlockIDs: preEmitDiagramMismatchBlockIDs(standaloneMismatches),
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
	}
	mismatches = diagramMismatches
	if len(mismatches) == 0 {
		return hints
	}
	runtimeRepairTeaching := runtimeDiagramRelationRepairTeaching(pctx.ctx)
	typeRelationParts := make([]string, 0, len(mismatches))
	valueFlowParts := make([]string, 0, len(mismatches))
	logicalRelationParts := make([]string, 0, len(mismatches))
	collapsedEndpointParts := make([]string, 0, len(mismatches))
	nodeIdentityConflictParts := make([]string, 0, len(mismatches))
	otherParts := make([]string, 0, len(mismatches))
	typeRelationMismatches := make([]DiagramCallEdgeEvidenceMismatch, 0, len(mismatches))
	valueFlowMismatches := make([]DiagramCallEdgeEvidenceMismatch, 0, len(mismatches))
	logicalRelationMismatches := make([]DiagramCallEdgeEvidenceMismatch, 0, len(mismatches))
	collapsedEndpointMismatches := make([]DiagramCallEdgeEvidenceMismatch, 0, len(mismatches))
	nodeIdentityConflictMismatches := make([]DiagramCallEdgeEvidenceMismatch, 0, len(mismatches))
	otherMismatches := make([]DiagramCallEdgeEvidenceMismatch, 0, len(mismatches))
	var runtimeLifelineParts []string
	var runtimeLifelineMismatches []DiagramCallEdgeEvidenceMismatch
	for _, mismatch := range mismatches {
		part := fmt.Sprintf(
			"block=%q issue=%s edge=%s(%s) -> %s(%s)",
			mismatch.BlockID,
			mismatch.Issue,
			mismatch.FromNode, mismatch.FromSymbol,
			mismatch.ToNode, mismatch.ToSymbol,
		)
		if mismatch.Issue == diagramTypedEndpointsCollapsedToSelfEdge {
			collapsedEndpointParts = append(collapsedEndpointParts, part+" relation_kind="+string(mismatch.Relation))
			collapsedEndpointMismatches = append(collapsedEndpointMismatches, mismatch)
		} else if mismatch.Issue == diagramRuntimeLifelineHostsTwoThreads {
			// Reader words only: the long instance ids stay in the patch
			// schema, where the failure_ref already selects this exact arrow.
			runtimeLifelineParts = append(runtimeLifelineParts, fmt.Sprintf("block=%q issue=%s: %s", mismatch.BlockID, mismatch.Issue, mismatch.runtimeLifelineDetail))
			runtimeLifelineMismatches = append(runtimeLifelineMismatches, mismatch)
		} else if mismatch.Issue == diagramEdgeAnchorNodeIdentityConflict {
			nodePart := part + " relation_kind=" + string(mismatch.Relation)
			if mismatch.FromNodeSymbol != "" || mismatch.ToNodeSymbol != "" {
				nodePart += fmt.Sprintf(
					" resolved_visible_identity=%s -> %s",
					mismatch.FromNodeSymbol, mismatch.ToNodeSymbol,
				)
			}
			nodeIdentityConflictParts = append(nodeIdentityConflictParts, nodePart)
			nodeIdentityConflictMismatches = append(nodeIdentityConflictMismatches, mismatch)
		} else if mismatch.Issue == diagramTypeRelationEdgeIssueNoEvidence {
			typeRelationParts = append(typeRelationParts, part)
			typeRelationMismatches = append(typeRelationMismatches, mismatch)
		} else if mismatch.Issue == diagramAssignmentEdgeIssueNoEvidence || mismatch.Issue == diagramDataFlowEdgeIssueNoEvidence || mismatch.Issue == diagramReturnEdgeIssueNoEvidence || mismatch.Issue == diagramArgumentFlowEdgeIssueNoEvidence {
			valueFlowParts = append(valueFlowParts, part)
			valueFlowMismatches = append(valueFlowMismatches, mismatch)
		} else if mismatch.Issue == diagramSemanticRelationIssueNoEvidence {
			logicalRelationParts = append(logicalRelationParts, part+" relation_kind="+string(mismatch.Relation))
			logicalRelationMismatches = append(logicalRelationMismatches, mismatch)
		} else {
			otherParts = append(otherParts, part)
			otherMismatches = append(otherMismatches, mismatch)
		}
	}
	if len(collapsedEndpointParts) > 0 {
		hints = append(hints, emitFixHint{
			Field:                          "blocks[kind=diagram].diagram.body AND blocks[].edge_anchors[].from_node/to_node",
			HardSignal:                     preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds:            preEmitDiagramMismatchBlockKinds(doc, collapsedEndpointMismatches),
			ExpectedShape:                  "preserve each distinct typed endpoint identity under a distinct Mermaid node/participant alias, then draw the existing evidence-backed relation in its declared direction and keep edge_anchors[].from_node/to_node aligned to those two body aliases. Do not render a cross-object value, binding, type, or logical relation as a self-loop: " + strings.Join(collapsedEndpointParts, "; ") + diagramRelationSurgicalRepairInstruction,
			Reason:                         "the structured anchor proves two non-equivalent endpoints while the model-authored body collapses both onto one visible alias. That changes a typed A-to-B relation into a reader-visible A-to-A loop. Invocation actor self-messages retain their separate ordered-operation contract; this check reads no diagram message, request text, reasoning, or answer prose.",
			DiagramRelationFailurePairs:    failurePairs,
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
	}
	if len(runtimeLifelineParts) > 0 {
		hints = append(hints, emitFixHint{
			Field:                          "blocks[kind=diagram].diagram.body AND blocks[].edge_anchors[].from_node/to_node",
			HardSignal:                     preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds:            preEmitDiagramMismatchBlockKinds(doc, runtimeLifelineMismatches),
			ExpectedShape:                  runtimeDiagramLifelineRepairTeaching + strings.Join(runtimeLifelineParts, "; ") + ".",
			Reason:                         "Each named arrow is one recorded event between two recorded threads, and it sits on the lifeline of another thread. Threads are told apart by their recorded thread number in the capture, never by a name or label. Nothing in the diagram was rewritten.",
			DiagramRelationFailurePairs:    diagramRelationFailurePairFingerprints(runtimeLifelineMismatches),
			DiagramRelationFailureIssues:   diagramRelationFailureIssueValues(runtimeLifelineMismatches),
			DiagramRelationRepairDeltaJSON: diagramRelationRepairDeltaJSON(doc, pctx.ctx, runtimeLifelineMismatches, evidence, stagePrecedence),
		})
	}
	if len(nodeIdentityConflictParts) > 0 {
		hints = append(hints, emitFixHint{
			Field:                          "blocks[kind=diagram].diagram.body AND blocks[].edge_anchors[].from_node/to_node/from_identity/to_identity",
			HardSignal:                     preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds:            preEmitDiagramMismatchBlockKinds(doc, nodeIdentityConflictMismatches),
			ExpectedShape:                  "keep every visible arrow, from_node/to_node, and from_identity/to_identity in one direction: from_node must denote from_identity and to_node must denote to_identity. Align the existing model-authored body and anchor metadata with the same evidence-backed endpoint pair; do not merely swap identity fields to preserve a reversed visible relation: " + strings.Join(nodeIdentityConflictParts, "; ") + diagramRelationSurgicalRepairInstruction,
			Reason:                         "a parsed Mermaid node declaration resolves to one unique citable code identity, but that visible entity is bound to a different typed endpoint on the same anchor. The typed pair may prove a relation while this contradiction reverses or misroutes what the reader sees. Business-only labels and unresolved aliases do not enter this gate; it reads no request text, edge message, reasoning, or answer prose and does not rewrite the graph.",
			DiagramRelationFailurePairs:    diagramRelationFailurePairFingerprints(nodeIdentityConflictMismatches),
			DiagramRelationFailureIssues:   diagramRelationFailureIssueValues(nodeIdentityConflictMismatches),
			DiagramRelationRepairDeltaJSON: diagramRelationRepairDeltaJSON(doc, pctx.ctx, nodeIdentityConflictMismatches, evidence, stagePrecedence),
		})
	}
	if len(typeRelationParts) > 0 {
		hints = append(hints, emitFixHint{
			Field:                          "blocks[].edge_anchors[relation_kind=type_relation] AND blocks[kind=diagram].diagram.body",
			HardSignal:                     preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds:            preEmitDiagramMismatchBlockKinds(doc, typeRelationMismatches),
			ExpectedShape:                  "every explicit relation_kind=type_relation edge in a non-runtime-trace answer must preserve one exact parser-authored declared-type relationship in this direction: subtype / implementing type / embedded type -> superclass / interface / trait / protocol / embedded contract. Correct the edge direction/endpoints or remove an unsupported edge; do not relabel it as call or contain: " + strings.Join(typeRelationParts, "; ") + diagramRelationSurgicalRepairInstruction,
			Reason:                         "inheritance, implementation, conformance, and embedding are cross-language declared-type relations, not invocations or containment. The typed relation enum is precise enough to gate only when a same-direction parser relationship is present; rendered labels and prose never create that authority.",
			DiagramRelationFailurePairs:    failurePairs,
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
	}
	if len(valueFlowParts) > 0 {
		hints = append(hints, emitFixHint{
			Field:                          "blocks[].edge_anchors[relation_kind=assignment|data_flow|return] AND blocks[kind=diagram].diagram.body",
			HardSignal:                     preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds:            preEmitDiagramMismatchBlockKinds(doc, valueFlowMismatches),
			ExpectedShape:                  "every explicit assignment/data_flow/return edge in a non-runtime-trace answer must preserve one citable typed fact in its declared direction: assignment is LHS receiver -> bound RHS value/type; data_flow is the same exact source tuple reversed into execution direction, RHS value/source -> LHS receiver; return is returning function -> returned value/type. Correct the endpoints/direction or remove the unsupported edge; never relabel a factory/data-binding edge as call: " + strings.Join(valueFlowParts, "; ") + diagramRelationSurgicalRepairInstruction,
			Reason:                         "assignment, execution-direction data flow, initialization, and factory return are distinct value-flow views rather than source invocations. Their typed relation kinds preserve exact source direction without inventing a call or conceptual bridge; labels and prose never create this authority.",
			DiagramRelationFailurePairs:    failurePairs,
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
	}
	if len(logicalRelationParts) > 0 {
		hints = append(hints, emitFixHint{
			Field:               "blocks[].edge_anchors[relation_kind=guard|control_flow|import|precedence|contain|observe] AND blocks[kind=diagram].diagram.body",
			HardSignal:          preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds: preEmitDiagramMismatchBlockKinds(doc, logicalRelationMismatches),
			ExpectedShape: types.GroundedSourceDiagramRelationEvidenceContract + " Do not relabel an unproved call, dispatch, binding, or value-flow edge as a logical relation: " +
				strings.Join(logicalRelationParts, "; ") + diagramRelationSurgicalRepairInstruction,
			Reason:                         "relation_kind is a model-authored typed assertion, not supporting evidence. Requiring its matching structured evidence closes enum relabel escapes without reading edge labels, request text, model reasoning, or rendered answer prose; runtime/root-cause trace diagrams remain on their independent causal authority.",
			DiagramRelationFailurePairs:    failurePairs,
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
		if runtimeRepairTeaching != "" {
			hints[len(hints)-1].ExpectedShape = runtimeRepairTeaching + " Mismatches: " + strings.Join(logicalRelationParts, "; ") + diagramRelationSurgicalRepairInstruction
			hints[len(hints)-1].Reason = "The declared relation must have its own exact source or runtime authority. Runtime observations select this repair guidance only; they do not authorize any failed edge or replace the ordinary source, scope, identity, and relation checks."
		}
	}
	if len(otherParts) > 0 {
		occurrenceBoundary := ""
		sequenceOperatorBoundary := ""
		staleAnchorBoundary := ""
		reversedAnchorBoundary := ""
		for _, mismatch := range otherMismatches {
			if mismatch.Issue == diagramCallEdgeIssueAnchorWithoutBodyEdge {
				staleAnchorBoundary = diagramStaleAnchorBoundaryTeaching
			}
			if mismatch.Issue == diagramCallEdgeIssueAnchorReversedAgainstVisibleEdge {
				reversedAnchorBoundary = diagramReversedAnchorBoundaryTeaching
			}
			if mismatch.Issue == diagramTypedRelationTupleEndpointReused {
				occurrenceBoundary = " One exact typed relation tuple may map to only one distinct reader-visible endpoint pair inside a diagram. If that tuple has independent evidence, keep at most one existing mapping; otherwise remove it. Other visible edges need genuinely different typed endpoint identities. Do not clone one tuple across several business/component destinations."
			}
			if mismatch.Issue == diagramCallEdgeIssueReplyOperatorConflict || mismatch.Issue == diagramSequenceRelationReplyConflict {
				sequenceOperatorBoundary = " In a sequenceDiagram, -->> is a response/return operator. An edge owned by relation_kind=" + string(mismatch.Relation) + " must use a compatible forward operator such as ->> (or, for an invocation, a Mermaid async/lost invocation operator); only relation_kind=return or an unanchored reverse reply structurally paired with a visible forward invocation may use -->>. Change the operator, not the evidence-backed endpoints or relation."
			}
		}
		hints = append(hints, emitFixHint{
			Field:               "blocks[].edge_anchors[] AND blocks[kind=diagram].diagram.body",
			HardSignal:          preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds: preEmitDiagramMismatchBlockKinds(doc, otherMismatches),
			ExpectedShape: "every explicit relation_kind=call edge in a non-runtime-trace answer must preserve the exact direction of one citable typed call-edge EvidenceItem; " + types.GroundedSourceDiagramEdgeOwnershipContract + " Every diagram-local edge_anchors entry must also own a matching visible body edge. An optional diagram may show a faithful typed subset of relations already covered by sibling prose/list blocks; do not add unproved edges merely to make the visual exhaustive. Sequence async/lost operators -)/--)/-x/--x and activation suffixes remain visible typed edges, while a -->> reverse edge structurally paired with its forward invocation is a response/return and needs no reverse call anchor; method-qualified endpoint labels are exact, while class/actor participant labels require an exact message operation that resolves to one unique typed call edge; when an arrow expresses an explicitly typed non-call relation such as callback, register, branch control_flow, assignment, data_flow, return, declared type, guard, observation, containment, or ordering, keep that honest relation_kind and its matching evidence instead of inventing call authority; add missing anchors or remove/correct unsupported visible edges." + occurrenceBoundary + " Mismatches: " +
				strings.Join(otherParts, "; ") + sequenceOperatorBoundary + staleAnchorBoundary + reversedAnchorBoundary + diagramRelationSurgicalRepairInstruction,
			Reason:                         "a semantic call_dag and a typed source call-chain family are precise enough to require relation ownership for every visible body edge without scanning labels or prose. Conversely, a diagram-local typed anchor with no visible body edge makes the user-facing graph contradict its structured relation carrier. An explicit call declaration cannot bypass typed authority merely because the answer was classified as a generic explanation, architecture, comparison, or another non-call-chain family; a function definition proves that a symbol exists, but only a grounded call-site EvidenceItem can authorize caller-to-callee direction. Logical workflow arrows remain available through honest non-call relations. Diagram omission is not a relation claim, so sibling principal calls do not create visual completeness pressure. Sequence responses preserve temporal readability without inventing a reverse source-code call.",
			DiagramRelationFailurePairs:    failurePairs,
			DiagramRelationFailureIssues:   failureIssues,
			DiagramGroundedAnchorPatchJSON: groundedAnchorPatchJSON,
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
		if runtimeRepairTeaching != "" {
			hints[len(hints)-1].ExpectedShape = runtimeRepairTeaching + occurrenceBoundary + " Mismatches: " + strings.Join(otherParts, "; ") + sequenceOperatorBoundary + staleAnchorBoundary + reversedAnchorBoundary + diagramRelationSurgicalRepairInstruction
			hints[len(hints)-1].Reason = "A missing or invalid anchor is an evidence/ownership failure, not a requirement to label a runtime event as a source call. Only the published exact relation pairs can repair it. Ordinary validation remains unchanged for all source and runtime relations."
		}
	}
	return hints
}

type preEmitStandaloneRelationRepairCandidate struct {
	relation   types.DiagramRelationKind
	from       string
	to         string
	evidenceID string
	source     string
	rank       int
	blockIDs   []string
}

// preEmitStandaloneRelationRepairCandidateGuidance re-projects a small set of
// already-citable typed relations next to a local list/table repair. It is
// deliberately guidance-only: the model still chooses whether to keep,
// replace, or remove an anchor, and ordinary relation authority validates the
// next draft. Only exact endpoint pairs (in either direction) participate;
// request text, item prose, visible labels, Mermaid messages, and error prose
// never enter the candidate set.
func preEmitStandaloneRelationRepairCandidateGuidance(
	mismatches []DiagramCallEdgeEvidenceMismatch,
	evidence []types.EvidenceItem,
	limit int,
) string {
	return preEmitFormatStandaloneRelationRepairCandidates(
		preEmitStandaloneRelationRepairCandidates(mismatches, evidence, limit), limit,
	)
}

// preEmitStandaloneRelationRepairCandidates is the single structured
// candidate provider shared by reader guidance and executable repair
// permissions. It binds every candidate to the exact mismatch block(s) whose
// endpoint pair selected it. Consumers must not reconstruct this authority by
// parsing the rendered guidance string.
func preEmitStandaloneRelationRepairCandidates(
	mismatches []DiagramCallEdgeEvidenceMismatch,
	evidence []types.EvidenceItem,
	limit int,
) []preEmitStandaloneRelationRepairCandidate {
	if len(mismatches) == 0 || len(evidence) == 0 || limit <= 0 {
		return nil
	}
	candidates := make([]preEmitStandaloneRelationRepairCandidate, 0, limit)
	seen := make(map[string]int)
	for _, ev := range evidence {
		if !ev.IsCitable() {
			continue
		}
		for _, candidate := range preEmitStandaloneRelationCandidatesFromEvidence(ev) {
			rank, blockIDs, ok := preEmitStandaloneRelationCandidateMismatchSelection(candidate, mismatches)
			if !ok || !preEmitStandaloneRelationCandidateHasAuthority(candidate, evidence) {
				continue
			}
			candidate.rank = rank
			candidate.blockIDs = blockIDs
			key := strings.Join([]string{
				string(candidate.relation), strings.TrimSpace(candidate.from), strings.TrimSpace(candidate.to),
				strings.TrimSpace(candidate.evidenceID), strings.TrimSpace(candidate.source),
			}, "\x00")
			if index, exists := seen[key]; exists {
				candidates[index].blockIDs = preEmitAppendUniqueSortedFold(candidates[index].blockIDs, blockIDs...)
				continue
			}
			seen[key] = len(candidates)
			candidates = append(candidates, candidate)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].rank < candidates[j].rank })
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

func preEmitAppendUniqueSortedFold(values []string, additions ...string) []string {
	seen := make(map[string]bool, len(values)+len(additions))
	out := make([]string, 0, len(values)+len(additions))
	for _, value := range append(append([]string(nil), values...), additions...) {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if value == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// preEmitStandaloneRelationRepairCandidateGuidanceForClaimForms gives a
// zero-anchor structured block a bounded set of recipes that match relation
// families the model already selected in claim_uses. Model-selected item
// evidence identities receive the same local priority as claim-use evidence
// identities, then the accepted evidence-ledger order is preserved. It does
// not infer a path, choose a recipe, or read any reader-visible text.
func preEmitStandaloneRelationRepairCandidateGuidanceForClaimForms(
	block types.AnswerBlock,
	evidence []types.EvidenceItem,
	limit int,
) string {
	return preEmitFormatStandaloneRelationRepairCandidates(
		preEmitStandaloneRelationRepairCandidatesForClaimForms(block, evidence, limit, false), limit,
	)
}

// preEmitStandaloneRelationRepairCandidatesForClaimForms projects relation
// recipes only from the model-owned structured claim/evidence selection.  The
// selectedOnly form is executable repair authority: it requires an exact
// evidence id already present on the block and never promotes a merely
// same-kind candidate from the wider evidence ledger.
func preEmitStandaloneRelationRepairCandidatesForClaimForms(
	block types.AnswerBlock,
	evidence []types.EvidenceItem,
	limit int,
	selectedOnly bool,
) []preEmitStandaloneRelationRepairCandidate {
	if len(evidence) == 0 || limit <= 0 {
		return nil
	}
	allowed := make(map[types.DiagramRelationKind]bool)
	selectedEvidence := make(map[string]bool)
	for _, use := range block.ClaimUses {
		if !types.IsCallChainPrincipalRelationClaimForm(use.ClaimForm) {
			continue
		}
		if relation := types.RelationForClaimForm(use.ClaimForm); relation.IsValid() {
			allowed[relation] = true
		}
		if id := strings.TrimSpace(use.EvidenceID); id != "" {
			selectedEvidence[id] = true
		}
	}
	for _, item := range block.Items {
		for _, id := range normalizeAnswerItemEvidenceIDs(item.EvidenceIDs) {
			selectedEvidence[id] = true
		}
	}
	if len(allowed) == 0 {
		return nil
	}
	if selectedOnly && len(selectedEvidence) == 0 {
		return nil
	}
	candidates := make([]preEmitStandaloneRelationRepairCandidate, 0, limit)
	seen := make(map[string]bool)
	for _, ev := range evidence {
		if !ev.IsCitable() {
			continue
		}
		for _, candidate := range preEmitStandaloneRelationCandidatesFromEvidence(ev) {
			if !allowed[candidate.relation] || !preEmitStandaloneRelationCandidateHasAuthority(candidate, evidence) {
				continue
			}
			selected := selectedEvidence[strings.TrimSpace(candidate.evidenceID)]
			if selectedOnly && !selected {
				continue
			}
			if !selected {
				candidate.rank = 1
			}
			candidate.blockIDs = []string{strings.TrimSpace(block.ID)}
			key := strings.Join([]string{
				string(candidate.relation), strings.TrimSpace(candidate.from), strings.TrimSpace(candidate.to),
				strings.TrimSpace(candidate.evidenceID), strings.TrimSpace(candidate.source),
			}, "\x00")
			if seen[key] {
				continue
			}
			seen[key] = true
			candidates = append(candidates, candidate)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].rank < candidates[j].rank })
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

// preEmitStandaloneRelationClaimRepairDeltaJSON turns only the exact
// relations the model already selected through claim_uses/items evidence ids
// into addition refs. The later patch still requires the model to choose each
// ref and author reader-facing endpoint labels plus relation wording. Unlike a
// Mermaid carrier, a list/table renders those labels directly: do not publish
// syntax-only node aliases as suggested reader text. No wording is inferred.
func preEmitStandaloneRelationClaimRepairDeltaJSON(
	doc *types.AnswerDocumentV2,
	block types.AnswerBlock,
	evidence []types.EvidenceItem,
) string {
	candidates := preEmitStandaloneRelationRepairCandidatesForClaimForms(block, evidence, 8, true)
	if doc == nil || len(candidates) == 0 {
		return ""
	}
	allowed := make([]types.AnswerDiagramRelationRepairCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		row := types.AnswerDiagramRelationRepairCandidate{
			BlockID: strings.TrimSpace(block.ID), RelationKind: candidate.relation,
			FromIdentity: strings.TrimSpace(candidate.from), ToIdentity: strings.TrimSpace(candidate.to),
			EvidenceID: strings.TrimSpace(candidate.evidenceID), Source: strings.TrimSpace(candidate.source),
		}
		allowed = append(allowed, row)
	}
	raw, err := json.Marshal(diagramRelationRepairDelta{
		Version:               types.AnswerDiagramRelationRepairDeltaVersion,
		PreserveUnlistedEdges: true,
		AllowedAdditions:      allowed,
	})
	if err != nil || len(raw) > types.AnswerDiagramRelationRepairDeltaMaxJSONBytes {
		return ""
	}
	return string(raw)
}

func preEmitFormatStandaloneRelationRepairCandidates(
	candidates []preEmitStandaloneRelationRepairCandidate,
	limit int,
) string {
	if len(candidates) == 0 || limit <= 0 {
		return ""
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		return left.rank < right.rank
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	rows := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		row := fmt.Sprintf("{relation_kind:%s,from_identity:%s,to_identity:%s",
			strconv.Quote(string(candidate.relation)), strconv.Quote(candidate.from), strconv.Quote(candidate.to))
		if candidate.evidenceID != "" {
			row += ",evidence_id:" + strconv.Quote(candidate.evidenceID)
		}
		if candidate.source != "" {
			row += ",source:" + strconv.Quote(candidate.source)
		}
		rows = append(rows, row+"}")
	}
	return strings.Join(rows, "; ")
}

func preEmitStandaloneRelationCandidatesFromEvidence(ev types.EvidenceItem) []preEmitStandaloneRelationRepairCandidate {
	from, to := strings.TrimSpace(ev.Subject), strings.TrimSpace(ev.Object)
	relation := types.RelationForClaimForm(types.ClaimFormOf(ev))
	if types.IsRepoMapTypeRelationEvidence(ev) {
		relation = types.DiagramRelTypeRelation
	}
	switch relation {
	case types.DiagramRelCall:
		if to == "" {
			to = strings.TrimSpace(ev.AnchorSymbol)
		}
	case types.DiagramRelGuard:
		if owner := strings.TrimSpace(ev.OwnerSymbol); owner != "" {
			from = owner
		}
		if to == "" {
			to = strings.TrimSpace(ev.AnchorSymbol)
		}
	case types.DiagramRelAssignment:
		if lhs, rhs, ok := types.AssignmentEvidenceEndpoints(ev); ok {
			from, to = strings.TrimSpace(lhs), strings.TrimSpace(rhs)
		}
	}
	if !relation.IsValid() || from == "" || to == "" {
		return nil
	}
	id := strings.TrimSpace(ev.ID)
	source := currentSourceEvidenceLocation(ev)
	base := preEmitStandaloneRelationRepairCandidate{
		relation: relation, from: from, to: to, evidenceID: id, source: source,
	}
	if relation == types.DiagramRelAssignment &&
		diagramValueFlowEdgeHasTypedEvidence([]types.EvidenceItem{ev}, to, from, types.DiagramRelDataFlow) {
		return []preEmitStandaloneRelationRepairCandidate{
			base,
			{relation: types.DiagramRelDataFlow, from: to, to: from, evidenceID: id, source: source},
		}
	}
	return []preEmitStandaloneRelationRepairCandidate{base}
}

func preEmitStandaloneRelationCandidateMismatchSelection(
	candidate preEmitStandaloneRelationRepairCandidate,
	mismatches []DiagramCallEdgeEvidenceMismatch,
) (int, []string, bool) {
	rank := 2
	blockIDs := make([]string, 0, 1)
	for _, mismatch := range mismatches {
		if mismatch.matchesCallRepairCandidate(candidate) {
			rank = 0
			blockIDs = preEmitAppendUniqueSortedFold(blockIDs, mismatch.BlockID)
			continue
		}
		from, to := strings.TrimSpace(mismatch.FromSymbol), strings.TrimSpace(mismatch.ToSymbol)
		if from == "" {
			from = strings.TrimSpace(mismatch.FromNode)
		}
		if to == "" {
			to = strings.TrimSpace(mismatch.ToNode)
		}
		if types.AnswerCodeIdentitySurfacesEquivalent(candidate.from, from) &&
			types.AnswerCodeIdentitySurfacesEquivalent(candidate.to, to) {
			rank = 0
			blockIDs = preEmitAppendUniqueSortedFold(blockIDs, mismatch.BlockID)
			continue
		}
		if types.AnswerCodeIdentitySurfacesEquivalent(candidate.from, to) &&
			types.AnswerCodeIdentitySurfacesEquivalent(candidate.to, from) {
			if rank > 1 {
				rank = 1
			}
			blockIDs = preEmitAppendUniqueSortedFold(blockIDs, mismatch.BlockID)
		}
	}
	return rank, blockIDs, len(blockIDs) > 0
}

func preEmitStandaloneRelationCandidateHasAuthority(
	candidate preEmitStandaloneRelationRepairCandidate,
	evidence []types.EvidenceItem,
) bool {
	switch candidate.relation {
	case types.DiagramRelCall:
		return diagramCallEdgeHasTypedEvidence(evidence, nil, candidate.from, candidate.to, "")
	case types.DiagramRelCallback:
		return diagramCallbackEdgeHasTypedEvidence(evidence, candidate.from, candidate.to)
	case types.DiagramRelArgumentFlow:
		return diagramArgumentFlowEdgeHasTypedEvidence(evidence, candidate.from, candidate.to)
	case types.DiagramRelTypeRelation:
		return diagramTypeRelationEdgeHasTypedEvidence(evidence, candidate.from, candidate.to)
	case types.DiagramRelRegister:
		return diagramRegistrationEdgeHasTypedEvidence(evidence, candidate.from, candidate.to)
	case types.DiagramRelAssignment, types.DiagramRelDataFlow, types.DiagramRelReturn:
		return diagramValueFlowEdgeHasTypedEvidence(evidence, candidate.from, candidate.to, candidate.relation)
	case types.DiagramRelGuard, types.DiagramRelControlFlow, types.DiagramRelImport,
		types.DiagramRelPrecedence, types.DiagramRelObserve, types.DiagramRelTemporal:
		return diagramLogicalRelationEdgeHasTypedEvidence(evidence, candidate.from, candidate.to, candidate.relation)
	default:
		return false
	}
}

// preCheckPrincipalTypedRelationDiagramMembership keeps a model-authored
// principal declared-type diagram on the same exact member boundary as the
// completion-verified principal table/list. A broader typed source roster is
// still valid evidence for a separately bounded support diagram, but cannot be
// smuggled into the principal graph during a repair.
//
// The check consumes only block surface_role, relation_kind, exact endpoint
// identity, and the system-marked aggregate member carrier. It never reads
// Mermaid labels/body, request text, reasoning, or answer prose, and it never
// adds/removes/rewrites an edge for the model.
func preCheckPrincipalTypedRelationDiagramMembership(doc *types.AnswerDocumentV2, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || pctx == nil || pctx.ctx == nil || pctx.ctx.AnalysisIR == nil {
		return nil
	}
	rm := &pctx.ctx.AnalysisIR.RequestModel
	members := types.PrincipalTypedRelationMemberNamesForRequest(
		pctx.stableAggregateFactsForCheck(), rm,
	)
	if len(members) == 0 {
		return nil
	}
	var outside []string
	for _, block := range doc.Blocks {
		if block.Kind != types.BlockDiagram || block.SurfaceRole != types.SurfacePrincipal {
			continue
		}
		for _, anchor := range block.EdgeAnchors {
			if anchor.RelationKind != types.DiagramRelTypeRelation {
				continue
			}
			identity := strings.TrimSpace(anchor.FromIdentity)
			if identity == "" || types.PrincipalTypedRelationMemberMatches(identity, members) {
				continue
			}
			outside = append(outside, fmt.Sprintf("block=%q member=%q edge=%s->%s",
				block.ID, identity, strings.TrimSpace(anchor.FromNode), strings.TrimSpace(anchor.ToNode)))
		}
	}
	if len(outside) == 0 {
		return nil
	}
	return []emitFixHint{{
		Field:               "blocks[kind=diagram,surface_role=principal].edge_anchors[relation_kind=type_relation].from_identity",
		HardSignal:          preEmitHardSignalCompletePrincipalMemberSet,
		OffendingBlockKinds: []types.AnswerBlockKind{types.BlockDiagram},
		ExpectedShape: "keep the principal declared-type diagram on the completion-verified principal member set already used by the principal table/list; remove only these outside-member edges from this principal block, or move them to a separately labelled support/audit diagram without surface_role=principal: " +
			strings.Join(outside, "; "),
		Reason: "a broader grounded typed-relation roster proves those structural relations may exist, but it cannot expand the exact principal answer membership after completion verified a narrower principal relation set. This check preserves model ownership of the visible graph and reads no wording.",
	}}
}

// diagramMismatchesWithoutExactSemanticHandoffReceipts accepts only the
// model-authored visible registration edge that exactly matches a typed
// registered-export handoff delivered in this finalizer dispatch. The receipt
// was derived from citable call + registration + callable-owner evidence; it
// is not a source-level call. Missing/reversed/collapsed anchors and hidden
// metadata continue through the ordinary validator unchanged.
func diagramMismatchesWithoutExactSemanticHandoffReceipts(
	doc *types.AnswerDocumentV2,
	mismatches []DiagramCallEdgeEvidenceMismatch,
	receipts []types.DiagramEdgeAnchor,
) []DiagramCallEdgeEvidenceMismatch {
	if doc == nil || len(mismatches) == 0 || len(receipts) == 0 {
		return mismatches
	}
	owned := make(map[string]bool)
	for _, block := range doc.Blocks {
		if block.Diagram == nil || block.Kind != types.BlockDiagram {
			continue
		}
		visible := make(map[string]bool)
		for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
			visible[diagramEvidenceEdgeKey(edge.From, edge.To)] = true
		}
		for _, anchor := range block.EdgeAnchors {
			if !visible[diagramEvidenceEdgeKey(anchor.FromNode, anchor.ToNode)] {
				continue
			}
			for _, receipt := range receipts {
				if standaloneSemanticHandoffAnchorMatches(anchor, receipt) {
					owned[strings.TrimSpace(block.ID)+"\x00"+
						diagramEvidenceEdgeKey(anchor.FromNode, anchor.ToNode)+"\x00"+
						strings.TrimSpace(anchor.FromIdentity)+"\x00"+strings.TrimSpace(anchor.ToIdentity)] = true
				}
			}
		}
	}
	if len(owned) == 0 {
		return mismatches
	}
	kept := make([]DiagramCallEdgeEvidenceMismatch, 0, len(mismatches))
	for _, mismatch := range mismatches {
		if mismatch.Issue == diagramRegistrationEdgeIssueNoEvidence ||
			(mismatch.Issue == diagramSemanticRelationIssueNoEvidence && mismatch.Relation == types.DiagramRelRegister) {
			key := strings.TrimSpace(mismatch.BlockID) + "\x00" +
				diagramEvidenceEdgeKey(mismatch.FromNode, mismatch.ToNode) + "\x00" +
				strings.TrimSpace(mismatch.FromSymbol) + "\x00" + strings.TrimSpace(mismatch.ToSymbol)
			if owned[key] {
				continue
			}
		}
		kept = append(kept, mismatch)
	}
	return kept
}

const (
	diagramStandalonePrincipalPathMissingOwner   = "standalone_principal_path_missing_relation_owner"
	diagramStandaloneRelationClaimHasNoAnchor    = "standalone_relation_claim_has_no_anchor"
	diagramStandaloneRelationAnchorHasNoClaim    = "standalone_relation_anchor_has_no_claim"
	diagramStandaloneRelationMissingVisibleLabel = "standalone_relation_missing_visible_label"
	diagramStandaloneSemanticHandoffMissing      = "standalone_semantic_handoff_missing"
	diagramTypedRecipeMissingVisibleLabel        = "diagram_typed_recipe_missing_visible_label"
	diagramVisibleLabelMismatch                  = "diagram_visible_label_mismatch"
	diagramVisibleLabelRawRelationKind           = "diagram_visible_label_raw_relation_kind"
)

// preCheckDiagramVisibleLabelConsistency compares only two model-authored
// structured display surfaces: a diagram anchor's visible_label and the parsed
// Mermaid edge/message label for the same occurrence. It produces presentation-
// only advisory guidance: a mismatch never rejects an otherwise structurally
// valid answer and can only accompany an independently required retry. It never
// reads request/final prose, derives wording from relation_kind, or rewrites a
// diagram. Typed relation authority, direction, endpoint identity, Mermaid
// syntax, and runtime root-cause projection keep their independent contracts.
// Ambiguous compound/repeated pairings fail open.
func preCheckDiagramVisibleLabelConsistency(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || view == nil || view.Family == types.QFRootCauseTrace {
		return nil
	}
	var hints []emitFixHint
	for _, block := range doc.Blocks {
		if block.Kind != types.BlockDiagram || block.Diagram == nil {
			continue
		}
		edgesByPair := make(map[string][]mermaidcompat.Edge)
		for _, edge := range mermaidcompat.ParseEdges(block.Diagram.Body) {
			key := diagramEvidenceEdgeKey(edge.From, edge.To)
			edgesByPair[key] = append(edgesByPair[key], edge)
		}
		anchorsByPair := make(map[string][]types.DiagramEdgeAnchor)
		for _, anchor := range block.EdgeAnchors {
			key := diagramEvidenceEdgeKey(anchor.FromNode, anchor.ToNode)
			anchorsByPair[key] = append(anchorsByPair[key], anchor)
		}
		var mismatches []string
		var relationFailures []types.AnswerDiagramRelationRepairFailure
		issues := make(map[string]bool)
		pairKeys := make([]string, 0, len(anchorsByPair))
		for key := range anchorsByPair {
			pairKeys = append(pairKeys, key)
		}
		sort.Strings(pairKeys)
		for _, key := range pairKeys {
			anchors := anchorsByPair[key]
			edges := edgesByPair[key]
			// Multiple semantic owners may intentionally share one visible edge.
			// Without a one-to-one occurrence join there is no precise display row
			// to compare, so retain the existing relation validator's authority.
			if len(edges) == 0 || len(edges) != len(anchors) {
				continue
			}
			for i, anchor := range anchors {
				want := strings.TrimSpace(anchor.VisibleLabel)
				if want == "" {
					if diagramAnchorMatchesDeliveredTypedRecipe(anchor, pctx) {
						got := diagramParsedVisibleLabel(edges[i].Label)
						mismatches = append(mismatches, fmt.Sprintf(
							"%s -> %s occurrence=%d typed_recipe_present=true diagram_label=%q visible_label=<missing>",
							strings.TrimSpace(anchor.FromNode), strings.TrimSpace(anchor.ToNode), i+1, got,
						))
						issues[diagramTypedRecipeMissingVisibleLabel] = true
						relationFailures = append(relationFailures, diagramVisibleLabelRepairFailure(
							block.ID, anchor, i+1, diagramTypedRecipeMissingVisibleLabel,
						))
					}
					continue
				}
				got := diagramParsedVisibleLabel(edges[i].Label)
				if got != want {
					mismatches = append(mismatches, fmt.Sprintf(
						"%s -> %s occurrence=%d diagram_label=%q visible_label=%q",
						strings.TrimSpace(anchor.FromNode), strings.TrimSpace(anchor.ToNode), i+1, got, want,
					))
					issues[diagramVisibleLabelMismatch] = true
					relationFailures = append(relationFailures, diagramVisibleLabelRepairFailure(
						block.ID, anchor, i+1, diagramVisibleLabelMismatch,
					))
					continue
				}
				if want == string(anchor.RelationKind) {
					lang := ""
					if pctx != nil && pctx.ctx != nil && pctx.ctx.AnalysisIR != nil {
						lang = pctx.ctx.AnalysisIR.RequestModel.Language
					}
					suggested := diagramParticipantReaderArrowLabel(anchor.RelationKind, lang)
					mismatches = append(mismatches, fmt.Sprintf(
						"%s -> %s occurrence=%d visible_label repeats raw relation_kind=%q suggested_reader_label=%q",
						strings.TrimSpace(anchor.FromNode), strings.TrimSpace(anchor.ToNode), i+1, want, suggested,
					))
					issues[diagramVisibleLabelRawRelationKind] = true
					relationFailures = append(relationFailures, diagramVisibleLabelRepairFailure(
						block.ID, anchor, i+1, diagramVisibleLabelRawRelationKind,
					))
				}
			}
		}
		if len(mismatches) == 0 {
			continue
		}
		failureIssues := make([]string, 0, len(issues))
		for _, issue := range []string{diagramTypedRecipeMissingVisibleLabel, diagramVisibleLabelMismatch, diagramVisibleLabelRawRelationKind} {
			if issues[issue] {
				failureIssues = append(failureIssues, issue)
			}
		}
		hints = append(hints, emitFixHint{
			Field:                        fmt.Sprintf("blocks[id=%q].diagram.body AND edge_anchors[].visible_label", block.ID),
			ForceAdvisoryOnly:            true,
			RetryCompanion:               true,
			OffendingBlockKinds:          []types.AnswerBlockKind{types.BlockDiagram},
			ExpectedShape:                types.DiagramVisibleLabelConsistencyContract + " Mismatches: " + strings.Join(mismatches, "; "),
			Reason:                       "the two model-authored display surfaces differ. This is advisory presentation guidance only: it does not inspect request or answer prose, choose final wording, translate relation_kind, rewrite or remove the diagram, change relation authority, or independently require a retry.",
			DiagramRelationFailureIssues: failureIssues,
			DiagramRelationRepairDeltaJSON: diagramVisibleLabelRepairDeltaJSON(
				doc, relationFailures,
			),
		})
	}
	return hints
}

func diagramVisibleLabelRepairFailure(
	blockID string,
	anchor types.DiagramEdgeAnchor,
	bodyOccurrence int,
	issue string,
) types.AnswerDiagramRelationRepairFailure {
	return types.AnswerDiagramRelationRepairFailure{
		BlockID:        strings.TrimSpace(blockID),
		Issue:          strings.TrimSpace(issue),
		FromNode:       strings.TrimSpace(anchor.FromNode),
		ToNode:         strings.TrimSpace(anchor.ToNode),
		FromIdentity:   strings.TrimSpace(anchor.FromIdentity),
		ToIdentity:     strings.TrimSpace(anchor.ToIdentity),
		RelationKind:   anchor.RelationKind,
		BodyOccurrence: bodyOccurrence,
	}
}

// diagramVisibleLabelRepairDeltaJSON turns the same exact one-to-one
// anchor/body join used by the hard check into an executable retry-local
// relabel capability. It carries no suggested or system-authored wording: the
// model still supplies visible_label. Any ambiguous carrier suppresses the
// whole delta and leaves the ordinary diagnostic in place.
func diagramVisibleLabelRepairDeltaJSON(
	doc *types.AnswerDocumentV2,
	failures []types.AnswerDiagramRelationRepairFailure,
) string {
	if doc == nil || len(failures) == 0 || len(failures) > types.AnswerDiagramRelationRepairDeltaMaxEntries {
		return ""
	}
	assigned := types.AssignAnswerDiagramRelationRepairFailureRefs(doc, failures)
	for _, failure := range assigned {
		if failure.TargetCarrier != types.AnswerDiagramRelationRepairCarrierLabelPair ||
			!failure.AllowsAction(string(types.AnswerDiagramRelationRepairActionRelabel)) ||
			strings.TrimSpace(failure.FailureRef) == "" {
			return ""
		}
	}
	raw, err := json.Marshal(types.AnswerDiagramRelationRepairDelta{
		Version:               types.AnswerDiagramRelationRepairDeltaVersion,
		Failures:              assigned,
		PreserveUnlistedEdges: true,
	})
	if err != nil || len(raw) > types.AnswerDiagramRelationRepairDeltaMaxJSONBytes {
		return ""
	}
	return string(raw)
}

// diagramAnchorMatchesDeliveredTypedRecipe is deliberately narrower than
// general relation-evidence validation. It consumes only the immutable recipe
// receipt from the current finalizer dispatch and the model-authored anchor's
// exact technical identities plus relation kind. Node aliases and visible
// labels are excluded: changing presentation cannot manufacture a match, and
// no recipe means no new display-field obligation.
func diagramAnchorMatchesDeliveredTypedRecipe(anchor types.DiagramEdgeAnchor, pctx *preEmitCheckContext) bool {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil ||
		strings.TrimSpace(anchor.FromIdentity) == "" || strings.TrimSpace(anchor.ToIdentity) == "" ||
		anchor.RelationKind == types.DiagramRelUnknown {
		return false
	}
	recipes := pctx.ctx.Mutable.FinalizerTypedRelationRecipeAnchors()
	recipes = append(recipes, pctx.ctx.Mutable.FinalizerTypedRelationSemanticHandoffAnchors()...)
	for _, recipe := range recipes {
		if anchor.RelationKind == recipe.RelationKind &&
			strings.TrimSpace(anchor.FromIdentity) == strings.TrimSpace(recipe.FromIdentity) &&
			strings.TrimSpace(anchor.ToIdentity) == strings.TrimSpace(recipe.ToIdentity) {
			return true
		}
	}
	return false
}

// diagramParsedVisibleLabel removes only Mermaid's balanced outer quote
// delimiters from a parsed flowchart label. The renderability normalizer may
// turn |reader wording| into |"reader wording"| without changing what the
// reader sees; comparing the parser's raw syntax bytes to visible_label would
// otherwise reject two identical model-authored display surfaces and pressure
// the model to delete useful relationship labels. This is presentation syntax
// normalization only: it does not translate, invent, or rewrite wording.
func diagramParsedVisibleLabel(label string) string {
	label = strings.TrimSpace(label)
	if len(label) < 2 {
		return label
	}
	if (label[0] == '"' && label[len(label)-1] == '"') ||
		(label[0] == '\'' && label[len(label)-1] == '\'') {
		return strings.TrimSpace(label[1 : len(label)-1])
	}
	return label
}

// preCheckStandaloneTypedRelationVisibility keeps a model-authored relation
// visible when no Mermaid block exists. It checks only structured carrier
// presence: principal block kind, typed relation claim, existing anchor, and a
// non-empty model-authored visible_label. It never scans list text, labels,
// request prose, or rendered output, and it does not derive wording from the
// relation enum.
func preCheckStandaloneTypedRelationVisibility(doc *types.AnswerDocumentV2) []emitFixHint {
	if doc == nil {
		return nil
	}
	var hints []emitFixHint
	for _, block := range doc.Blocks {
		if !answerBlockCanCarryStandaloneTypedRelations(block) ||
			len(answerBlockStandaloneRelationClaimForms(block)) == 0 {
			continue
		}
		var missing []string
		for i, anchor := range block.EdgeAnchors {
			if _, _, visibleInDiagram := diagramUniqueVisibleAliasPair(doc, anchor.FromNode, anchor.ToNode); visibleInDiagram {
				continue
			}
			if strings.TrimSpace(anchor.VisibleLabel) != "" {
				continue
			}
			missing = append(missing, fmt.Sprintf(
				"edge_anchors[%d]=%s -> %s (%s)", i,
				strings.TrimSpace(anchor.FromIdentity), strings.TrimSpace(anchor.ToIdentity), anchor.RelationKind,
			))
		}
		if len(missing) == 0 {
			continue
		}
		hints = append(hints, emitFixHint{
			Field:               fmt.Sprintf("blocks[id=%q].edge_anchors[].visible_label", block.ID),
			HardSignal:          preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds: []types.AnswerBlockKind{block.Kind},
			ExpectedShape: fmt.Sprintf(
				"block=%q keeps typed relation anchors without a diagram. For every kept anchor, add visible_label with concise reader-facing wording in the answer language; the renderer will show the model-authored from_node -> to_node plus this label. If an anchor is not part of the intended visible relation graph, remove that anchor and its matching relation claim instead. Missing: %s",
				block.ID, strings.Join(missing, "; "),
			),
			Reason:                         "typed relation metadata is not itself user-visible. This presence check reads only block kind/role, typed claim forms, anchors, and visible_label emptiness; it never inspects or rewrites item prose, chooses an endpoint, translates relation_kind, or authors a relation.",
			DiagramRelationFailureIssues:   []string{diagramStandaloneRelationMissingVisibleLabel},
			RelationRepairOrdinaryBlockIDs: []string{block.ID},
		})
	}
	return hints
}

// preCheckStandaloneCallChainRelationAnchorPresence closes the empty-set
// escape in the shared relation authority. B929 validates every submitted
// standalone anchor, but an explicitly relational principal list with zero
// anchors previously supplied no pair for that validator to inspect. This
// gate consumes only schema-validated family/block/role/claim-form fields. It
// never reads request text, list labels/items, model prose, or rendered output,
// and it never synthesizes a relation on the model's behalf.
func preCheckStandaloneCallChainRelationAnchorPresence(
	doc *types.AnswerDocumentV2,
	view *types.AnswerSemanticView,
	contexts ...*preEmitCheckContext,
) []emitFixHint {
	if doc == nil || view == nil || view.Family != types.QFCallChain {
		return nil
	}
	var evidence []types.EvidenceItem
	if len(contexts) > 0 && contexts[0] != nil {
		evidence = contexts[0].evidenceItems()
	}
	var hints []emitFixHint
	for _, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal {
			continue
		}
		switch block.Kind {
		case types.BlockOrderedList, types.BlockBulletList, types.BlockTable:
		default:
			continue
		}
		var relationForms []string
		explicitClaimForms := make(map[types.ClaimForm]bool)
		for _, use := range block.ClaimUses {
			// Principal path eligibility is narrower than same-block ownership:
			// a path can also explicitly own guards, returns, or other relations.
			// The existing relation-to-claim mapping below decides their owner.
			explicitClaimForms[use.ClaimForm] = true
			if types.IsCallChainPrincipalRelationClaimForm(use.ClaimForm) {
				relationForms = append(relationForms, string(use.ClaimForm))
			}
		}
		// principal_path_edge is itself a typed assertion that this block owns
		// the answer's directed path. A retry patch must not be able to preserve
		// that facet while clearing both relation claim_uses and edge_anchors:
		// doing so leaves the visible hop list in place but removes the only
		// machine-checkable relation ownership. This conjunction is entirely
		// schema-derived; item text, labels, request text and final prose never
		// participate. Do not auto-inherit stale relation metadata from the
		// previous draft — require the model to re-author the relation it keeps.
		if containsBlockFacet(block, types.FacetPrincipalPathEdge) && len(relationForms) == 0 {
			hints = append(hints, emitFixHint{
				Field:               fmt.Sprintf("blocks[id=%q].claim_uses AND blocks[id=%q].edge_anchors", block.ID, block.ID),
				HardSignal:          preEmitHardSignalTypedCallEdgeEvidence,
				OffendingBlockKinds: []types.AnswerBlockKind{block.Kind},
				ExpectedShape: fmt.Sprintf(
					"block=%q declares facet_id=%q, so preserve at least one model-authored directed claim_use (call_edge, callback_handoff, or registration_edge) and the matching complete edge_anchors row(s). If this block is descriptive rather than a directed path, remove facet_id=%q instead of inventing a relation. No Mermaid block is required",
					block.ID, types.FacetPrincipalPathEdge, types.FacetPrincipalPathEdge,
				),
				Reason:                         "a principal_path_edge facet cannot outlive the same block's model-authored directed relation ownership. The check reads only schema-validated family, block kind, surface role, facet ids, claim forms, and anchors; it never infers or writes a relation.",
				DiagramRelationFailureIssues:   []string{diagramStandalonePrincipalPathMissingOwner},
				RelationRepairOrdinaryBlockIDs: []string{block.ID},
			})
			continue
		}
		if len(relationForms) == 0 {
			continue
		}
		var unownedAnchorForms []string
		for _, anchor := range block.EdgeAnchors {
			form := types.ClaimFormForRelation(anchor.RelationKind)
			if form == types.ClaimUnknown || explicitClaimForms[form] {
				continue
			}
			unownedAnchorForms = append(unownedAnchorForms, string(form))
		}
		if len(unownedAnchorForms) > 0 {
			sort.Strings(unownedAnchorForms)
			unownedAnchorForms = dedupPreEmitStringCandidates(unownedAnchorForms)
			hints = append(hints, emitFixHint{
				Field:               fmt.Sprintf("blocks[id=%q].claim_uses AND blocks[id=%q].edge_anchors", block.ID, block.ID),
				HardSignal:          preEmitHardSignalTypedCallEdgeEvidence,
				OffendingBlockKinds: []types.AnswerBlockKind{block.Kind},
				ExpectedShape: fmt.Sprintf(
					"block=%q carries relation anchor kind(s) [%s] without the matching typed claim_use. If each relation remains part of the model-selected visible relation graph, add its matching claim_form; otherwise remove only that unselected anchor. Preserve the other model-authored anchors. No Mermaid block is required",
					block.ID, strings.Join(unownedAnchorForms, ", "),
				),
				Reason:                         "a standalone relation anchor and its visible claim must have the same model-authored typed owner. The check reads only schema-validated block role, claim form, and relation kind; it neither deletes nor creates a relation.",
				DiagramRelationFailureIssues:   []string{diagramStandaloneRelationAnchorHasNoClaim},
				RelationRepairOrdinaryBlockIDs: []string{block.ID},
			})
			continue
		}
		if len(block.EdgeAnchors) > 0 {
			continue
		}
		sort.Strings(relationForms)
		relationForms = dedupPreEmitStringCandidates(relationForms)
		localCandidates := preEmitStandaloneRelationRepairCandidateGuidanceForClaimForms(block, evidence, 6)
		relationRepairDelta := preEmitStandaloneRelationClaimRepairDeltaJSON(doc, block, evidence)
		var expectedShape string
		if relationRepairDelta != "" {
			expectedShape = fmt.Sprintf(
				"block=%q declares directed relation claim_form(s) [%s] but edge_anchors is empty. Follow the current tool schema: when it publishes addition_ref row(s) for this block, preserve the model-selected relation with diagram_edge_edits action=add. %sIf the current schema instead delegates this exact block id to replace_blocks, replace that complete block with its corrected relation metadata. Do not combine atomic and whole-block edits for the same block. Preserve the block's visible title, text, items, and wording. Add one row for each relation the block intends to assert; no Mermaid block is required. If the block is actually descriptive rather than relational, remove the directed relation claim form instead of inventing an endpoint pair",
				block.ID, strings.Join(relationForms, ", "), types.AnswerDocumentPatchRelationShapeTeaching,
			)
		} else {
			expectedShape = fmt.Sprintf(
				"block=%q declares directed relation claim_form(s) [%s] but edge_anchors is empty. Preserve the model-selected relation and copy at least one complete same-direction typed recipe into edge_anchors with from_node, to_node, relation_kind, from_identity, to_identity, and visible_label. When no sibling diagram renders that edge, visible_label must be a concise model-authored business phrase for the relation described by the list/table content, in the answer language; the renderer shows it beside from_node -> to_node. The wording grants no relation authority. Add one row for each relation the block intends to assert; no Mermaid block is required. If the block is actually descriptive rather than relational, remove the directed relation claim form instead of inventing an endpoint pair",
				block.ID, strings.Join(relationForms, ", "),
			)
		}
		if localCandidates != "" {
			expectedShape += ". Exact citable relation candidates matching this block's model-selected claim_form(s), supplied only as optional local repair choices: " + localCandidates + ". Select only the row(s) the block intends to assert; these candidates do not require the block to render every available relation."
		}
		hints = append(hints, emitFixHint{
			Field:                          fmt.Sprintf("blocks[id=%q].edge_anchors", block.ID),
			HardSignal:                     preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds:            []types.AnswerBlockKind{block.Kind},
			ExpectedShape:                  expectedShape,
			Reason:                         types.GroundedStandaloneCallChainRelationOwnershipContract + " The check reads no item text, label, request text, reasoning, or final prose. No relation is created or chosen on the model's behalf.",
			DiagramRelationFailureIssues:   []string{diagramStandaloneRelationClaimHasNoAnchor},
			RelationRepairOrdinaryBlockIDs: []string{block.ID},
			DiagramRelationRepairDeltaJSON: relationRepairDelta,
		})
	}
	return hints
}

// preCheckStandaloneCallChainSemanticHandoffCoverage closes a selected-graph
// bridge gap without asking the system to choose the graph. It fires only when
// one model-authored principal structured relation block already selected both
// exact endpoints of a registered-export handoff delivered in this finalizer
// dispatch. The model may keep real disconnected components in separate
// blocks, omit an optional diagram, or select a smaller grounded graph. No
// request/final prose, item label, Mermaid text, or language name participates.
func preCheckStandaloneCallChainSemanticHandoffCoverage(
	doc *types.AnswerDocumentV2,
	view *types.AnswerSemanticView,
	pctx *preEmitCheckContext,
) []emitFixHint {
	if doc == nil || view == nil || view.Family != types.QFCallChain || pctx == nil ||
		pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return nil
	}
	required := pctx.ctx.Mutable.FinalizerTypedRelationSemanticHandoffAnchors()
	if len(required) == 0 {
		return nil
	}
	var hints []emitFixHint
	for _, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal || block.Diagram != nil {
			continue
		}
		switch block.Kind {
		case types.BlockOrderedList, types.BlockBulletList, types.BlockTable:
		default:
			continue
		}
		hasRelationClaim := false
		for _, use := range block.ClaimUses {
			if types.IsCallChainPrincipalRelationClaimForm(use.ClaimForm) {
				hasRelationClaim = true
				break
			}
		}
		if !hasRelationClaim || len(block.EdgeAnchors) == 0 {
			continue
		}
		var missing []types.DiagramEdgeAnchor
		for _, handoff := range required {
			if !standaloneRelationBlockSelectsIdentity(block, handoff.FromIdentity) ||
				!standaloneRelationBlockSelectsIdentity(block, handoff.ToIdentity) ||
				standaloneRelationBlockHasExactHandoff(block, handoff) {
				continue
			}
			missing = append(missing, handoff)
		}
		if len(missing) == 0 {
			continue
		}
		parts := make([]string, 0, len(missing))
		for _, handoff := range missing {
			parts = append(parts, fmt.Sprintf("%s -> %s", handoff.FromIdentity, handoff.ToIdentity))
		}
		hints = append(hints, emitFixHint{
			Field:               fmt.Sprintf("blocks[id=%q].claim_uses AND blocks[id=%q].edge_anchors", block.ID, block.ID),
			HardSignal:          preEmitHardSignalTypedCallEdgeEvidence,
			OffendingBlockKinds: []types.AnswerBlockKind{block.Kind},
			ExpectedShape: fmt.Sprintf(
				"block=%q already selects both endpoints of exact registered-export handoff(s) [%s]. Keep the selected principal relation graph honest by adding claim_form=registration_edge and copying each matching edge_anchor_json from the typed authoring capsule. This is a non-call binding row on the existing ordered_list/bullet_list/table; no Mermaid block is required. Alternatively, keep genuinely disconnected components in separate bounded supporting carriers instead of presenting both endpoint components as one principal relation graph",
				block.ID, strings.Join(parts, "; "),
			),
			Reason:                         "the model selected both exact endpoint identities in one principal structured relation graph, and the current dispatch supplied their exact typed registered-export handoff. Requiring that already-selected bridge prevents a silent hole between two chosen components without reading or rewriting answer prose, forcing a diagram, or creating an edge on the model's behalf.",
			DiagramRelationFailureIssues:   []string{diagramStandaloneSemanticHandoffMissing},
			RelationRepairOrdinaryBlockIDs: []string{block.ID},
		})
	}
	return hints
}

func standaloneRelationBlockSelectsIdentity(block types.AnswerBlock, identity string) bool {
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return false
	}
	for _, anchor := range block.EdgeAnchors {
		for _, candidate := range []string{anchor.FromIdentity, anchor.ToIdentity} {
			if types.AnswerCodeIdentitySurfacesEquivalent(strings.TrimSpace(candidate), identity) {
				return true
			}
		}
	}
	return false
}

func standaloneRelationBlockHasExactHandoff(block types.AnswerBlock, required types.DiagramEdgeAnchor) bool {
	for _, anchor := range block.EdgeAnchors {
		if standaloneSemanticHandoffAnchorMatches(anchor, required) {
			return true
		}
	}
	return false
}

func standaloneSemanticHandoffAnchorMatches(anchor, required types.DiagramEdgeAnchor) bool {
	fromNode := strings.TrimSpace(anchor.FromNode)
	toNode := strings.TrimSpace(anchor.ToNode)
	return fromNode != "" && toNode != "" && fromNode != toNode &&
		anchor.RelationKind == types.DiagramRelRegister &&
		types.AnswerCodeIdentitySurfacesEquivalent(strings.TrimSpace(anchor.FromIdentity), strings.TrimSpace(required.FromIdentity)) &&
		types.AnswerCodeIdentitySurfacesEquivalent(strings.TrimSpace(anchor.ToIdentity), strings.TrimSpace(required.ToIdentity))
}

func preEmitDocumentWithoutStandaloneSemanticHandoffAnchors(
	doc *types.AnswerDocumentV2,
	pctx *preEmitCheckContext,
) *types.AnswerDocumentV2 {
	if pctx == nil {
		return doc
	}
	return documentWithoutStandaloneSemanticHandoffAnchors(doc, pctx.ctx)
}

// documentWithoutStandaloneSemanticHandoffAnchors returns the common
// validation view for exact model-authored registered-export bridges. Both
// pre-emit and post-finalizer contract validation must consume this same view;
// otherwise one validator accepts the dispatch receipt and the next rejects
// the identical draft. It removes only a complete, distinct-node standalone
// registration anchor that exactly matches the current dispatch receipt.
func documentWithoutStandaloneSemanticHandoffAnchors(
	doc *types.AnswerDocumentV2,
	ctx *types.BusContext,
) *types.AnswerDocumentV2 {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return doc
	}
	required := ctx.Mutable.FinalizerTypedRelationSemanticHandoffAnchors()
	if len(required) == 0 {
		return doc
	}
	copyDoc := *doc
	copyDoc.Blocks = append([]types.AnswerBlock(nil), doc.Blocks...)
	changed := false
	for i := range copyDoc.Blocks {
		block := &copyDoc.Blocks[i]
		if block.Diagram != nil || block.Kind == types.BlockDiagram || len(block.EdgeAnchors) == 0 ||
			!answerBlockCarriesStandaloneTypedRelations(*block) {
			continue
		}
		kept := make([]types.DiagramEdgeAnchor, 0, len(block.EdgeAnchors))
		for _, anchor := range block.EdgeAnchors {
			matched := false
			for _, handoff := range required {
				if standaloneSemanticHandoffAnchorMatches(anchor, handoff) {
					matched = true
					break
				}
			}
			if matched {
				changed = true
				continue
			}
			kept = append(kept, anchor)
		}
		if len(kept) != len(block.EdgeAnchors) {
			block.EdgeAnchors = kept
		}
	}
	if !changed {
		return doc
	}
	return &copyDoc
}

func preEmitPartitionStandaloneStructuredRelationMismatches(
	doc *types.AnswerDocumentV2,
	mismatches []DiagramCallEdgeEvidenceMismatch,
) (standalone, diagram []DiagramCallEdgeEvidenceMismatch) {
	if doc == nil {
		return nil, mismatches
	}
	standaloneBlocks := make(map[string]bool)
	for _, block := range doc.Blocks {
		if block.Kind != types.BlockDiagram && block.Diagram == nil && answerBlockCarriesStandaloneTypedRelations(block) {
			standaloneBlocks[strings.TrimSpace(block.ID)] = true
		}
	}
	for _, mismatch := range mismatches {
		if standaloneBlocks[strings.TrimSpace(mismatch.BlockID)] {
			standalone = append(standalone, mismatch)
		} else {
			diagram = append(diagram, mismatch)
		}
	}
	return standalone, diagram
}

// preEmitEvidenceWithExactTypedDiagramRelations bridges the shared exact
// relation provider into the diagram evidence gate. TypedRelationHints remain
// prompt-only: this helper deliberately re-queries the coverage-gate provider
// and accepts only CoverageGateEligible candidates. That preserves the
// precise-signal hard-gate boundary and avoids upgrading prompt/name-only rows.
func preEmitEvidenceWithExactTypedDiagramRelations(
	doc *types.AnswerDocumentV2,
	ctx *types.BusContext,
	evidence []types.EvidenceItem,
) []types.EvidenceItem {
	if doc == nil || ctx == nil || ctx.AnalysisIR == nil || ctx.Mutable == nil ||
		!answerDocumentHasTypedRelationAnchor(doc) {
		return evidence
	}
	exact := exactTypedRelationEvidenceForRequestAllSourceRoles(ctx, ctx.AnalysisIR.RequestModel)
	if len(exact) == 0 {
		return evidence
	}
	out := append([]types.EvidenceItem(nil), evidence...)
	seen := make(map[string]bool, len(out)+len(exact))
	for _, item := range out {
		if !types.IsRepoMapTypeRelationEvidence(item) {
			continue
		}
		seen[typedDiagramRelationEvidenceKey(item.Subject, item.Predicate, item.Object, item.Source, item.LineStart)] = true
	}
	for _, item := range exact {
		key := typedDiagramRelationEvidenceKey(item.Subject, item.Predicate, item.Object, item.Source, item.LineStart)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, item)
	}
	return out
}

// ExactTypedRelationEvidenceForRequest projects the request-scoped rows from
// the shared exact typed-relation provider into the same citable EvidenceItem
// shape consumed by the diagram validator. Finalizer prompt construction uses
// this exported boundary so it cannot claim that no carrier exists while the
// hard gate independently knows the exact direction. The provider's typed
// request model and CoverageGateEligible precision remain the only selectors;
// no request or answer prose participates.
func ExactTypedRelationEvidenceForRequest(ctx *types.BusContext, rm types.RequestModel) []types.EvidenceItem {
	if ctx == nil || ctx.Mutable == nil {
		return nil
	}
	return exactTypedRelationEvidenceFromCandidates(relationCandidatesForRequest(ctx, rm))
}

func exactTypedRelationEvidenceForRequestAllSourceRoles(ctx *types.BusContext, rm types.RequestModel) []types.EvidenceItem {
	if ctx == nil || ctx.Mutable == nil {
		return nil
	}
	return exactTypedRelationEvidenceFromCandidates(relationCandidatesForRequestAllSourceRoles(ctx, rm))
}

func exactTypedRelationEvidenceFromCandidates(candidates []types.TypedRelationCandidate) []types.EvidenceItem {
	out := make([]types.EvidenceItem, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		predicate, producer, ok := typedDiagramRelationCandidateEvidenceShape(candidate.Relation)
		if !ok || !candidate.CoverageGateEligible() {
			continue
		}
		subject := strings.TrimSpace(candidate.Member.Name)
		object := strings.TrimSpace(candidate.SourceName)
		source := canonicalRelationSourcePath(candidate.Member.File)
		line := candidate.Member.Line
		if subject == "" || object == "" || source == "" || line <= 0 {
			continue
		}
		key := typedDiagramRelationEvidenceKey(subject, predicate, object, source, line)
		if seen[key] {
			continue
		}
		seen[key] = true
		item := types.EvidenceItem{
			Kind:            types.EvidenceRelationship,
			Subject:         subject,
			Predicate:       predicate,
			Object:          object,
			Summary:         fmt.Sprintf("typed %s relation: `%s` -> `%s`", predicate, subject, object),
			Source:          source,
			LineStart:       line,
			LineEnd:         line,
			Confidence:      1,
			Producer:        producer,
			ContextRole:     types.EvidenceContextRoleDefining,
			AnchorKind:      types.AnchorDefinition,
			AnchorSymbol:    subject,
			GroundingStatus: types.GroundingGrounded,
			Scope:           types.ScopeLine,
		}
		item.ID = types.StableEvidenceID(item)
		out = append(out, item)
	}
	return out
}

func answerDocumentHasTypedRelationAnchor(doc *types.AnswerDocumentV2) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		for _, anchor := range block.EdgeAnchors {
			if anchor.RelationKind == types.DiagramRelTypeRelation {
				return true
			}
		}
	}
	return false
}

func typedDiagramRelationCandidateEvidenceShape(kind types.TypedRelationKind) (predicate, producer string, ok bool) {
	switch kind {
	case types.TypedRelationImplements:
		return "implements", types.EvidenceProducerRepoMapImplementerRelation, true
	case types.TypedRelationExtends:
		return "inheritance", types.EvidenceProducerRepoMapStructuralRelation, true
	case types.TypedRelationOverrides:
		return "overrides", types.EvidenceProducerRepoMapStructuralRelation, true
	default:
		return "", "", false
	}
}

func typedDiagramRelationEvidenceKey(subject, predicate, object, source string, line int) string {
	return strings.ToLower(strings.TrimSpace(subject)) + "\x00" +
		strings.ToLower(strings.TrimSpace(predicate)) + "\x00" +
		strings.ToLower(strings.TrimSpace(object)) + "\x00" +
		canonicalRelationSourcePath(source) + "\x00" + strconv.Itoa(line)
}

func diagramRelationFailurePairFingerprints(mismatches []DiagramCallEdgeEvidenceMismatch) []string {
	seen := make(map[string]struct{}, len(mismatches)*2)
	keys := make([]string, 0, len(mismatches)*2)
	for _, mismatch := range mismatches {
		blockID := strings.TrimSpace(mismatch.BlockID)
		identities := []string{
			"symbol\x00" + blockID + "\x00" + strings.TrimSpace(mismatch.FromSymbol) + "\x00" + strings.TrimSpace(mismatch.ToSymbol),
			"alias\x00" + blockID + "\x00" + strings.TrimSpace(mismatch.FromNode) + "\x00" + strings.TrimSpace(mismatch.ToNode),
		}
		for _, identity := range identities {
			if _, ok := seen[identity]; ok {
				continue
			}
			seen[identity] = struct{}{}
			sum := sha256.Sum256([]byte(identity))
			keys = append(keys, hex.EncodeToString(sum[:8]))
		}
	}
	sort.Strings(keys)
	return keys
}

func diagramRelationFailureIssueValues(mismatches []DiagramCallEdgeEvidenceMismatch) []string {
	seen := make(map[string]bool, len(mismatches))
	issues := make([]string, 0, len(mismatches))
	for _, mismatch := range mismatches {
		issue := strings.TrimSpace(mismatch.Issue)
		if issue == "" || seen[issue] {
			continue
		}
		seen[issue] = true
		issues = append(issues, issue)
	}
	sort.Strings(issues)
	return issues
}

type diagramRelationRepairDelta = types.AnswerDiagramRelationRepairDelta
type diagramRelationRepairDeltaFailure = types.AnswerDiagramRelationRepairFailure

// normalizeDiagramRelationRepairFailureLocator keeps a relation failure
// executable when the evidence resolver produced only one technical endpoint.
// A complete node pair plus one unique same-node/same-relation base anchor is
// already an exact structural carrier: bind the optional identity pair to that
// immutable anchor (or omit it when the anchor itself has no complete pair).
// This gives the model a remove-only prior-anchor capability without treating
// a partially resolved display identity as relation authority. When there is
// no prior anchor, the complete body pair remains an exact remove-only carrier;
// ambiguous prior anchors stay malformed and fail closed. This helper never
// reads Mermaid labels, request text, model prose, or final-answer wording.
func normalizeDiagramRelationRepairFailureLocator(
	doc *types.AnswerDocumentV2,
	failure diagramRelationRepairDeltaFailure,
) diagramRelationRepairDeltaFailure {
	fromNode := strings.TrimSpace(failure.FromNode)
	toNode := strings.TrimSpace(failure.ToNode)
	fromIdentity := strings.TrimSpace(failure.FromIdentity)
	toIdentity := strings.TrimSpace(failure.ToIdentity)
	identityPartial := (fromIdentity == "") != (toIdentity == "")
	if fromNode == "" || toNode == "" || !identityPartial {
		return failure
	}
	candidates := types.AnswerDiagramRelationRepairFailureBaseAnchorCandidates(doc, failure)
	if len(candidates) > 1 {
		return failure
	}
	if len(candidates) == 1 && candidates[0].HasEndpointIdentityPair() {
		failure.FromIdentity = strings.TrimSpace(candidates[0].FromIdentity)
		failure.ToIdentity = strings.TrimSpace(candidates[0].ToIdentity)
		return failure
	}
	failure.FromIdentity = ""
	failure.ToIdentity = ""
	return failure
}

// bindDiagramRelationRepairAnchorBodyCarrier closes the locator contract for
// one exact prior anchor before capabilities are published. A single visible
// pair is occurrence 1; repeated pairs may be bound only by the existing
// one-anchor-per-body-edge structural order. Visible labels and message text
// never participate. When one aggregate anchor cannot be mapped to any one
// repeated visible message, mark
// it as metadata-only so remove means exactly "remove this anchor" and never
// asks the model or executor to guess which body edge it represented.
func bindDiagramRelationRepairAnchorBodyCarrier(
	doc *types.AnswerDocumentV2,
	failure diagramRelationRepairDeltaFailure,
) diagramRelationRepairDeltaFailure {
	if doc == nil || failure.BodyOccurrence > 0 ||
		failure.TargetCarrier == types.AnswerDiagramRelationRepairCarrierVisibleBodyEdge ||
		failure.TargetCarrier == types.AnswerDiagramRelationRepairCarrierStaleAnchor {
		return failure
	}
	candidates := types.AnswerDiagramRelationRepairFailureBaseAnchorCandidates(doc, failure)
	if len(candidates) != 1 {
		return failure
	}
	anchor := candidates[0]
	var block *types.AnswerBlock
	for i := range doc.Blocks {
		if strings.TrimSpace(doc.Blocks[i].ID) != strings.TrimSpace(failure.BlockID) {
			continue
		}
		if block != nil {
			return failure
		}
		block = &doc.Blocks[i]
	}
	if block == nil {
		return failure
	}
	if block.Kind != types.BlockDiagram || block.Diagram == nil {
		// A relation anchor attached to a non-diagram block has no visible
		// Mermaid occurrence. Publish only the exact metadata removal
		// capability; never ask the model to invent or replace a diagram body.
		failure.TargetCarrier = types.AnswerDiagramRelationRepairCarrierPriorAnchorMetadata
		return failure
	}
	edges := mermaidcompat.ParseEdges(block.Diagram.Body)
	pairCount := 0
	for _, edge := range edges {
		if strings.TrimSpace(edge.From) != strings.TrimSpace(anchor.FromNode) ||
			strings.TrimSpace(edge.To) != strings.TrimSpace(anchor.ToNode) {
			continue
		}
		pairCount++
	}
	if pairCount == 0 {
		return failure
	}
	if pairCount == 1 {
		failure.BodyOccurrence = 1
		return failure
	}
	pairAnchorCount := 0
	selectedCount := 0
	selectedPairOccurrence := 0
	for _, candidate := range block.EdgeAnchors {
		if strings.TrimSpace(candidate.FromNode) != strings.TrimSpace(anchor.FromNode) ||
			strings.TrimSpace(candidate.ToNode) != strings.TrimSpace(anchor.ToNode) {
			continue
		}
		pairAnchorCount++
		if atomicDiagramAnchorSameTuple(candidate, anchor) {
			selectedCount++
			selectedPairOccurrence = pairAnchorCount
		}
	}
	if pairAnchorCount == pairCount && selectedCount == 1 {
		failure.BodyOccurrence = selectedPairOccurrence
		return failure
	}
	failure.TargetCarrier = types.AnswerDiagramRelationRepairCarrierPriorAnchorMetadata
	return failure
}

// diagramRelationRepairDeltaJSON projects only the exact source-diagram edge
// tuples that failed the current typed authority gate. It deliberately omits
// the full relation recipe catalog. A small optional roster of already-grounded
// local participant operations helps the model retain useful facts without
// claiming that those operations close the requested multi-participant flow.
// Runtime/trace diagrams are filtered before this source-code helper is called.
func diagramRelationRepairDeltaJSON(
	doc *types.AnswerDocumentV2,
	ctx *types.BusContext,
	mismatches []DiagramCallEdgeEvidenceMismatch,
	evidence []types.EvidenceItem,
	stagePrecedence []stageauthority.PrecedenceRelation,
) string {
	if doc == nil || len(mismatches) == 0 {
		return ""
	}
	failures := make([]diagramRelationRepairDeltaFailure, 0, len(mismatches))
	seen := make(map[string]bool, len(mismatches))
	for _, mismatch := range mismatches {
		failure := diagramRelationRepairDeltaFailure{
			BlockID:          strings.TrimSpace(mismatch.BlockID),
			Issue:            strings.TrimSpace(mismatch.Issue),
			RelationKind:     mismatch.Relation,
			FromNode:         strings.TrimSpace(mismatch.FromNode),
			ToNode:           strings.TrimSpace(mismatch.ToNode),
			FromIdentity:     strings.TrimSpace(mismatch.FromSymbol),
			ToIdentity:       strings.TrimSpace(mismatch.ToSymbol),
			BodyOccurrence:   mismatch.BodyOccurrence,
			AnchorOccurrence: mismatch.AnchorOccurrence,
		}
		if from, to, ok := mismatch.uniqueCallRepairPair(); ok {
			failure.FromIdentity, failure.ToIdentity = from, to
		}
		failure = bindDiagramRelationRepairEquivalentTupleCarrier(doc, failure)
		failure = normalizeDiagramRelationRepairFailureLocator(doc, failure)
		failure = bindDiagramRelationRepairAnchorBodyCarrier(doc, failure)
		if failure.BlockID == "" || failure.Issue == "" ||
			!types.AnswerDiagramRelationRepairFailureHasCompleteLocator(failure) {
			return ""
		}
		key := strings.ToLower(failure.BlockID + "\x00" + failure.Issue + "\x00" +
			string(failure.RelationKind) + "\x00" + failure.FromNode + "\x00" + failure.ToNode + "\x00" +
			failure.FromIdentity + "\x00" + failure.ToIdentity + "\x00" + strconv.Itoa(failure.BodyOccurrence) + "\x00" + strconv.Itoa(failure.AnchorOccurrence))
		if seen[key] {
			continue
		}
		seen[key] = true
		failures = append(failures, failure)
	}
	if len(failures) == 0 {
		return ""
	}
	sort.SliceStable(failures, func(i, j int) bool {
		left, right := failures[i], failures[j]
		if left.BlockID != right.BlockID {
			return left.BlockID < right.BlockID
		}
		if left.FromNode != right.FromNode {
			return left.FromNode < right.FromNode
		}
		if left.ToNode != right.ToNode {
			return left.ToNode < right.ToNode
		}
		if left.RelationKind != right.RelationKind {
			return left.RelationKind < right.RelationKind
		}
		return left.Issue < right.Issue
	})
	failures = types.AssignAnswerDiagramRelationRepairFailureRefs(doc, failures)
	for _, failure := range failures {
		if failure.FailureRef == "" {
			return ""
		}
	}
	if mismatches[0].Issue == diagramNativeSequenceEventOrderConflict || mismatches[0].Issue == diagramNativeNoteBindingUnavailable {
		// Reinsert only the exact current native event selected by an executable
		// order failure. Unbound notes retain their non-executable fallback.
		allowed := nativeSequenceOrderRepairCandidates(ctx, failures)
		raw, err := json.Marshal(diagramRelationRepairDelta{Version: types.AnswerDiagramRelationRepairDeltaVersion, Failures: failures, AllowedAdditions: allowed, PreserveUnlistedEdges: true})
		if err != nil || len(raw) > types.AnswerDiagramRelationRepairDeltaMaxJSONBytes {
			return ""
		}
		return string(raw)
	}
	candidates := ""
	var allowedAdditions []types.AnswerDiagramRelationRepairCandidate
	if ctx != nil && ctx.AnalysisIR != nil {
		standaloneCandidates := preEmitStandaloneRelationRepairCandidates(mismatches, evidence, 8)
		candidates = diagramRelationRepairLocalCandidateGuidance(
			ctx.AnalysisIR.RequestModel, evidence, stagePrecedence, 4,
		)
		blockIDs := diagramRelationRepairAdditionTargetBlockIDs(doc, failures)
		allowedAdditions = diagramRelationRepairAllowedAdditions(
			doc, ctx.AnalysisIR.RequestModel, evidence, stagePrecedence, blockIDs, standaloneCandidates, 8,
		)
		allowedAdditions = appendRuntimeDiagramRepairCandidates(allowedAdditions, runtimeDiagramRelationsForContext(ctx), blockIDs, 8)
		if ctx.Mutable != nil {
			receipts := ctx.Mutable.FinalizerTypedRelationRecipeAnchors()
			receipts = append(receipts, ctx.Mutable.FinalizerTypedRelationSemanticHandoffAnchors()...)
			allowedAdditions = diagramRelationRepairAllowedAdditionsWithTypedReceipts(
				allowedAdditions, receipts, doc, 8,
			)
		}
	}
	raw, err := json.Marshal(diagramRelationRepairDelta{
		Version:  types.AnswerDiagramRelationRepairDeltaVersion,
		Failures: failures, PreserveUnlistedEdges: true,
		AllowedAdditions:      standaloneRelationRepairReaderCandidates(doc, allowedAdditions),
		CandidateAlternatives: strings.TrimSpace(candidates),
	})
	if err != nil || len(raw) > types.AnswerDiagramRelationRepairDeltaMaxJSONBytes {
		return ""
	}
	return string(raw)
}

// bindDiagramRelationRepairEquivalentTupleCarrier prevents a contradictory
// retry contract when the requested typed tuple already exists under an
// equivalent identity dialect but is mapped to the wrong visible pair. The
// existing exact base anchor becomes the repair target; the producer therefore
// offers replace/remove instead of also authorizing a duplicate add. This reads
// only block ownership, relation kind, and typed endpoint equivalence.
func bindDiagramRelationRepairEquivalentTupleCarrier(
	doc *types.AnswerDocumentV2,
	failure diagramRelationRepairDeltaFailure,
) diagramRelationRepairDeltaFailure {
	if doc == nil || failure.Issue != diagramRequestedStageSpineIncomplete ||
		!failure.RelationKind.IsValid() || strings.TrimSpace(failure.FromIdentity) == "" ||
		strings.TrimSpace(failure.ToIdentity) == "" {
		return failure
	}
	var matched *types.DiagramEdgeAnchor
	for _, block := range doc.Blocks {
		if strings.TrimSpace(block.ID) != strings.TrimSpace(failure.BlockID) {
			continue
		}
		for i := range block.EdgeAnchors {
			anchor := block.EdgeAnchors[i]
			if anchor.RelationKind != failure.RelationKind || !anchor.HasEndpointIdentityPair() ||
				!types.AnswerCodeIdentitySurfacesEquivalent(anchor.FromIdentity, failure.FromIdentity) ||
				!types.AnswerCodeIdentitySurfacesEquivalent(anchor.ToIdentity, failure.ToIdentity) {
				continue
			}
			if matched != nil {
				return failure
			}
			copyAnchor := anchor
			matched = &copyAnchor
		}
	}
	if matched == nil {
		return failure
	}
	failure.FromNode = strings.TrimSpace(matched.FromNode)
	failure.ToNode = strings.TrimSpace(matched.ToNode)
	failure.FromIdentity = strings.TrimSpace(matched.FromIdentity)
	failure.ToIdentity = strings.TrimSpace(matched.ToIdentity)
	return failure
}

// diagramRelationRepairAdditionTargetBlockIDs returns exact existing Mermaid
// carriers plus the one supported standalone-relation metadata shape. A
// non-diagram block is eligible only when one exact prior-anchor-metadata row
// is missing both endpoint identities; a later failure_ref+addition_ref pair
// can then rebind that hidden tuple while preserving every reader-visible
// field. Other non-diagram failures remain remove-only/whole-block compatible.
func diagramRelationRepairAdditionTargetBlockIDs(
	doc *types.AnswerDocumentV2,
	failures []diagramRelationRepairDeltaFailure,
) []string {
	if doc == nil || len(failures) == 0 {
		return nil
	}
	targeted := make(map[string]bool, len(failures))
	for _, failure := range failures {
		if id := strings.TrimSpace(failure.BlockID); id != "" {
			targeted[id] = true
		}
	}
	type carrierState struct {
		count              int
		diagram            bool
		standaloneRebindOK bool
	}
	states := make(map[string]carrierState, len(targeted))
	for _, block := range doc.Blocks {
		id := strings.TrimSpace(block.ID)
		if !targeted[id] {
			continue
		}
		state := states[id]
		state.count++
		state.diagram = state.diagram || (block.Kind == types.BlockDiagram && block.Diagram != nil && strings.TrimSpace(block.Diagram.Body) != "")
		if block.Kind != types.BlockDiagram && block.Diagram == nil {
			for _, failure := range failures {
				if strings.TrimSpace(failure.BlockID) != id ||
					failure.TargetCarrier != types.AnswerDiagramRelationRepairCarrierPriorAnchorMetadata ||
					strings.TrimSpace(failure.Issue) != diagramStandaloneRelationIdentityMissing ||
					strings.TrimSpace(failure.FromNode) == "" || strings.TrimSpace(failure.ToNode) == "" ||
					strings.TrimSpace(failure.FromIdentity) != "" || strings.TrimSpace(failure.ToIdentity) != "" {
					continue
				}
				state.standaloneRebindOK = true
				break
			}
		}
		states[id] = state
	}
	out := make([]string, 0, len(states))
	for id, state := range states {
		if state.count == 1 && (state.diagram || state.standaloneRebindOK) {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

type diagramGroundedAnchorPatchRow struct {
	BlockID     string                    `json:"block_id"`
	EdgeAnchors []types.DiagramEdgeAnchor `json:"edge_anchors"`
}

// diagramGroundedAnchorPatchJSON returns a complete block-local anchor array
// only when every failed diagram relation is an already-grounded visible call
// edge whose sole defect is missing metadata. The model-authored Mermaid body,
// labels, messages, ordering, prose, and conclusions are deliberately absent.
func diagramGroundedAnchorPatchJSON(doc *types.AnswerDocumentV2, mismatches []DiagramCallEdgeEvidenceMismatch) string {
	if doc == nil || len(mismatches) == 0 {
		return ""
	}
	missingByBlock := make(map[string][]types.DiagramEdgeAnchor)
	for _, mismatch := range mismatches {
		if mismatch.Issue != diagramCallEdgeIssueMissingGroundedAnchor {
			return ""
		}
		blockID := strings.TrimSpace(mismatch.BlockID)
		fromNode := strings.TrimSpace(mismatch.FromNode)
		toNode := strings.TrimSpace(mismatch.ToNode)
		fromIdentity := strings.TrimSpace(mismatch.FromSymbol)
		toIdentity := strings.TrimSpace(mismatch.ToSymbol)
		if blockID == "" || fromNode == "" || toNode == "" || fromIdentity == "" || toIdentity == "" {
			return ""
		}
		missingByBlock[blockID] = append(missingByBlock[blockID], types.DiagramEdgeAnchor{
			FromNode: fromNode, ToNode: toNode,
			FromIdentity: fromIdentity, ToIdentity: toIdentity,
			RelationKind: types.DiagramRelCall,
		})
	}
	rows := make([]diagramGroundedAnchorPatchRow, 0, len(missingByBlock))
	for _, block := range doc.Blocks {
		missing := missingByBlock[block.ID]
		if len(missing) == 0 {
			continue
		}
		anchors := append([]types.DiagramEdgeAnchor(nil), block.EdgeAnchors...)
		seen := make(map[string]bool, len(anchors)+len(missing))
		for _, anchor := range anchors {
			seen[diagramGroundedAnchorPatchKey(anchor)] = true
		}
		for _, anchor := range missing {
			key := diagramGroundedAnchorPatchKey(anchor)
			if seen[key] {
				continue
			}
			seen[key] = true
			anchors = append(anchors, anchor)
		}
		rows = append(rows, diagramGroundedAnchorPatchRow{BlockID: block.ID, EdgeAnchors: anchors})
		delete(missingByBlock, block.ID)
	}
	if len(rows) == 0 || len(missingByBlock) != 0 {
		return ""
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return ""
	}
	return string(payload)
}

func diagramGroundedAnchorPatchKey(anchor types.DiagramEdgeAnchor) string {
	return strings.TrimSpace(anchor.FromNode) + "\x00" + strings.TrimSpace(anchor.ToNode) + "\x00" +
		strings.TrimSpace(anchor.FromIdentity) + "\x00" + strings.TrimSpace(anchor.ToIdentity) + "\x00" +
		string(anchor.RelationKind)
}

// preEmitEvidenceWithGroundedDiagramPrecedence closes the evidence-authoring
// handoff for an explicit typed flow without manufacturing an answer or a
// relation. The model must first declare relation_kind=precedence on a visible
// diagram edge. Only then may this helper test that exact endpoint pair against
// an already accepted, bounded source range. The normal grounder remains the
// sole authority: both endpoints must occur in source order inside one
// comma-separated source carrier. Request text, model reasoning, rendered
// prose, and Mermaid labels beyond the structured endpoint identity are never
// scanned for authority.
//
// The derived row is local to one validation invocation. It is not written to
// MutableState, the evidence ledger, or the answer document, so it cannot
// become a system-authored conclusion or outlive the exact draft it validates.
// Post-finalizer validation must call DiagramEvidenceForValidation below with
// the persisted draft so the same deterministic authority is re-derived rather
// than silently losing a relation that this pre-emit pass already accepted.
func preEmitEvidenceWithGroundedDiagramPrecedence(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, evidence []types.EvidenceItem, gc *ground.Context) []types.EvidenceItem {
	if doc == nil || view == nil || view.Family == types.QFRootCauseTrace ||
		view.RelationAxis != types.AxisFlow || gc == nil {
		return evidence
	}
	mismatches := DiagramCallEdgeEvidenceMismatches(doc, view, evidence)
	if len(mismatches) == 0 {
		return evidence
	}
	type sourceRange struct {
		source string
		start  int
		end    int
	}
	ranges := make([]sourceRange, 0, len(evidence))
	seenRanges := make(map[string]bool)
	addRange := func(candidate sourceRange) {
		if candidate.source == "" || candidate.start <= 0 || candidate.end <= candidate.start ||
			candidate.end-candidate.start > 64 {
			return
		}
		key := fmt.Sprintf("%s\x00%d\x00%d", candidate.source, candidate.start, candidate.end)
		if seenRanges[key] {
			return
		}
		seenRanges[key] = true
		ranges = append(ranges, candidate)
	}
	for _, item := range evidence {
		if !item.IsCitable() || strings.TrimSpace(item.Source) == "" || item.LineStart <= 0 {
			continue
		}
		base := sourceRange{
			source: strings.TrimSpace(item.Source),
			start:  item.LineStart,
			end:    item.LineEnd,
		}
		if item.LineEnd > item.LineStart {
			addRange(base)
			continue
		}
		// A definition/initializer evidence row commonly cites only its
		// signature or binding line while the ordered returned/bound value
		// starts on the following line. Expand forward only within the already
		// read source map and the same 64-line grounding bound. The grounder
		// still requires both exact endpoints inside one ordered VALUE carrier;
		// const/enum groups and sibling statement order cannot pass.
		if item.AnchorKind != types.AnchorDefinition && item.AnchorKind != types.AnchorInitializer &&
			item.AnchorKind != types.AnchorPrecedence {
			continue
		}
		fileLines := gc.LineIndex[base.source]
		for end := base.start + 1; end <= base.start+64; end++ {
			if _, ok := fileLines[end]; !ok {
				break
			}
			addRange(sourceRange{source: base.source, start: base.start, end: end})
		}
	}
	sort.SliceStable(ranges, func(i, j int) bool {
		leftWidth := ranges[i].end - ranges[i].start
		rightWidth := ranges[j].end - ranges[j].start
		if leftWidth != rightWidth {
			return leftWidth < rightWidth
		}
		if ranges[i].source != ranges[j].source {
			return ranges[i].source < ranges[j].source
		}
		return ranges[i].start < ranges[j].start
	})
	if len(ranges) == 0 {
		return evidence
	}

	out := append([]types.EvidenceItem(nil), evidence...)
	seenPairs := make(map[string]bool)
	for _, mismatch := range mismatches {
		if mismatch.Issue != diagramSemanticRelationIssueNoEvidence ||
			mismatch.Relation != types.DiagramRelPrecedence {
			continue
		}
		from := strings.TrimSpace(mismatch.FromSymbol)
		to := strings.TrimSpace(mismatch.ToSymbol)
		pairKey := from + "\x00" + to
		if from == "" || to == "" || seenPairs[pairKey] {
			continue
		}
		seenPairs[pairKey] = true
		for _, span := range ranges {
			item := types.EvidenceItem{
				ID:           "preemit-precedence-" + types.StableEvidenceID(types.EvidenceItem{Subject: from, Object: to, Source: span.source, LineStart: span.start, LineEnd: span.end}),
				Kind:         types.EvidenceRelationship,
				Subject:      from,
				Predicate:    "precedes",
				Object:       to,
				Source:       span.source,
				LineStart:    span.start,
				LineEnd:      span.end,
				Producer:     "answer.pre_emit.source_precedence",
				AnchorKind:   types.AnchorPrecedence,
				AnchorSymbol: from,
				Scope:        types.ScopeLineRange,
			}
			ground.GroundItem(&item, gc)
			if item.GroundingStatus != types.GroundingGrounded || types.ClaimFormOf(item) != types.ClaimPrecedenceRole {
				continue
			}
			out = append(out, item)
			break
		}
	}
	return out
}

// DiagramEvidenceForValidation returns the complete evidence pool for
// validating the exact diagram relations declared by doc. It deliberately
// re-derives bounded source precedence from the same strict model-visible read
// context used by pre-emit validation instead of persisting system-authored
// evidence. This keeps pre-emit and post-finalizer contracts in parity while
// binding every derived row to the document passed to this invocation.
//
// Runtime/root-cause Trace is excluded inside the shared helper and keeps its
// independent typed causal projection authority.
func DiagramEvidenceForValidation(ctx *types.BusContext, doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, evidence []types.EvidenceItem) []types.EvidenceItem {
	if ctx == nil {
		return evidence
	}
	// Use the same lossless typed pool as preEmitCheckContext.evidenceItems.
	// The caller-provided slice may be only Mutable.EmittedEvidence (the
	// post-finalizer path) or an already-composed pool (the emit-time path).
	// Rebuilding the union here makes both validation stages monotone and keeps
	// the 24-row TurnA prompt cap from changing relation truth.
	var raw []types.EvidenceItem
	if len(ctx.EvidenceItems) > 0 {
		raw = append(raw, ctx.EvidenceItems...)
	}
	if ctx.Mutable != nil {
		if artifacts := ctx.Mutable.TurnAArtifacts(); artifacts != nil && len(artifacts.EvidenceItems) > 0 {
			raw = append(raw, artifacts.EvidenceItems...)
		}
		if emitted := ctx.Mutable.EmittedEvidence(); len(emitted) > 0 {
			raw = append(raw, emitted...)
		}
	}
	raw = append(raw, evidence...)
	combined := make([]types.EvidenceItem, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		key := strings.TrimSpace(item.ID)
		if key == "" {
			key = types.StableEvidenceID(item)
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		combined = append(combined, item)
	}
	return preEmitEvidenceWithGroundedDiagramPrecedence(doc, view, combined, ground.BuildContext(ctx))
}

func preEmitDiagramMismatchBlockKinds(doc *types.AnswerDocumentV2, mismatches []DiagramCallEdgeEvidenceMismatch) []types.AnswerBlockKind {
	if doc == nil || len(mismatches) == 0 {
		return nil
	}
	offendingIDs := make(map[string]struct{}, len(mismatches))
	for _, mismatch := range mismatches {
		if id := strings.TrimSpace(mismatch.BlockID); id != "" {
			offendingIDs[id] = struct{}{}
		}
	}
	seenKinds := make(map[types.AnswerBlockKind]struct{})
	out := make([]types.AnswerBlockKind, 0, len(offendingIDs))
	for _, block := range doc.Blocks {
		if _, ok := offendingIDs[strings.TrimSpace(block.ID)]; !ok {
			continue
		}
		if _, ok := seenKinds[block.Kind]; ok || strings.TrimSpace(string(block.Kind)) == "" {
			continue
		}
		seenKinds[block.Kind] = struct{}{}
		out = append(out, block.Kind)
	}
	return out
}

func preEmitDiagramMismatchBlockIDs(mismatches []DiagramCallEdgeEvidenceMismatch) []string {
	seen := make(map[string]bool, len(mismatches))
	out := make([]string, 0, len(mismatches))
	for _, mismatch := range mismatches {
		id := strings.TrimSpace(mismatch.BlockID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func preCheckPrincipalSupportMemberCoverage(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil {
		return nil
	}
	supportPlan := types.BuildAnswerSupportPlanForBusContext(ctxOpt[0])
	if labelDrift := types.ChangeImpactFileOutputLabelDrift(doc, supportPlan); labelDrift != nil {
		return []emitFixHint{{
			Field: "blocks[].items[].label",
			ExpectedShape: "this change-impact answer requested files as the principal output, so each principal item label must be the file path, not a file:line site. Use exactly " +
				changeImpactFileLabelsForHint(labelDrift),
			Reason: "file:line anchors are supporting evidence for each file member; rendering sites as the principal labels changes the user's requested output surface and lets stale prose counts drift from the typed file set.",
		}}
	}
	if narrowing := types.ChangeImpactPrincipalNarrowing(doc, supportPlan); narrowing != nil {
		return []emitFixHint{{
			Field: "blocks[].items[]",
			ExpectedShape: "the current request is a change-impact affected-site question for " +
				changeImpactTargetForHint(narrowing) +
				"; principal list/table items cannot be narrowed to direct assignment evidence only. Include typed affected-site members for non-assignment roles already present in the support lane, citing matching file:line anchors: " +
				changeImpactMissingMembersForHint(narrowing),
			Reason: "direct assignments are only one affected-site role; the investigation emitted non-assignment affected sites as principal evidence, so the final answer must preserve them instead of shrinking the user's affected-site criterion.",
		}}
	}
	missing := types.MissingPrincipalSupportMembers(doc, supportPlan)
	if len(missing) == 0 {
		return nil
	}
	parts := make([]string, 0, len(missing))
	for _, m := range missing {
		label := strings.TrimSpace(m.Label)
		if label == "" {
			label = m.Location
		}
		parts = append(parts, fmt.Sprintf("%q at %s", label, m.LocationHint()))
		if len(parts) >= 6 {
			break
		}
	}
	return []emitFixHint{{
		Field: "blocks[].items[].citation_ref",
		ExpectedShape: "include one principal structured item for each principal support evidence member, citing a matching typed file:line: " +
			strings.Join(parts, "; "),
		Reason: "the investigation already emitted these as answer-grade principal evidence; the final answer must preserve the members or add a cited caveat item for a real exclusion instead of relying on system-added caveats.",
	}}
}

func normalizePrincipalSupportMemberCarriers(doc *types.AnswerDocumentV2, supportPlan *types.AnswerSupportPlan) int {
	if doc == nil || supportPlan == nil {
		return 0
	}
	missing := types.MissingPrincipalSupportMembers(doc, supportPlan)
	if len(missing) == 0 {
		return 0
	}
	fixed := 0
	for _, ob := range missing {
		if !principalSupportMemberVisibleForCarrierNormalization(doc, ob) {
			continue
		}
		cit, ok := citationForPrincipalSupportMember(ob)
		if !ok {
			continue
		}
		ref := appendOrReusePreEmitCitation(doc, cit)
		if ref < 0 {
			continue
		}
		if normalizeExistingPrincipalSupportMemberItem(doc, ob, ref) {
			fixed++
			continue
		}
		if appendHiddenPrincipalSupportMemberItem(doc, ob, ref) {
			fixed++
		}
	}
	return fixed
}

func principalSupportMemberVisibleForCarrierNormalization(doc *types.AnswerDocumentV2, ob types.AnswerSupportMemberObligation) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		if !preEmitBlockCanCarryPrincipalSupportMember(block) {
			continue
		}
		for _, item := range block.Items {
			if types.AnswerTextMentionsSupportMember(types.AnswerBlockItemVisibleSurface(item), ob) {
				return true
			}
		}
		if strings.TrimSpace(block.Text) != "" &&
			types.AnswerTextMentionsSupportMember(types.AnswerBlockVisibleSurface(block), ob) {
			return true
		}
	}
	return false
}

func normalizeAggregateMemberSetCarriers(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil || ctx.AnalysisIR == nil ||
		!preEmitAggregateMemberSetCoverageHardGate(ctx) {
		return 0
	}
	if answerDocumentRuntimeObservationOnly(ctx) {
		return 0
	}
	if types.CompileCallChainEndpointBoundary(
		ctx.AnalysisIR.RequestModel, ctx.Mutable.PrincipalSpanWaiver()) != nil {
		return 0
	}
	refs := preEmitPrincipalAggregateMemberSetFactRefs(ctx, preEmitStableAggregateFacts(ctx))
	if len(refs) == 0 {
		return 0
	}
	visibleSurface := preEmitVisibleAnswerSurface(doc)
	displayRows := aggregateMemberSetDisplayRowsByFactIndex(ctx)
	relationLabelRefs := preEmitRelationMemberSetLabelCarrierRefs(ctx, preEmitStableAggregateFacts(ctx))
	zh := principalEnumerationPrefersZH(ctx)
	fixed := 0
	for _, ref := range refs {
		fact := ref.Fact
		// A pure system_inference fact is a retained model claim with soft /
		// illustrative authority.  It may guide the finalizer and participate in
		// model-owned completeness checks, but it cannot authorize the runtime to
		// mint a principal answer block.  Doing so would turn an ungrounded model
		// relation into a system-authored conclusion and then amplify it again when
		// this normalizer runs at the persist boundary.  This gate consumes only
		// the typed evidence-origin projection; it never scans user or answer prose.
		if !preEmitAggregateMemberSetCanAuthorizeSystemCarrier(ctx, fact) {
			continue
		}
		rows := displayRows[ref.Index]
		covered := preEmitAnswerDocumentCoversAggregateMemberSetFact(doc, ctx, fact, visibleSurface) ||
			preEmitAnswerDocumentCoversEnumerationDisplayRows(doc, rows) ||
			preEmitAnswerDocumentHasAuthoredEnumerationCarrier(doc, rows)
		if preEmitAggregateMemberSetIsScalarCountSupport(ctx, fact) ||
			len(fact.Members) == 0 ||
			covered {
			// One complete model-owned structured carrier already gives a
			// single relation set an unambiguous principal surface. Appending a
			// second list merely to repeat the aggregate label duplicates every
			// row, and rejected patch drafts can accumulate that duplicate on
			// every retry. Multiple relation sets still need their typed labels
			// to disambiguate dimensions; a set spread across prose/blocks still
			// needs a dedicated carrier as well. This decision uses structured
			// block/member identity only, never answer-prose keywords.
			singleStructuredCarrier := len(relationLabelRefs) == 1 &&
				preEmitPrimaryMemberCarrierIndex(doc, fact, rows) >= 0
			if covered && relationLabelRefs[ref.Index] && !singleStructuredCarrier &&
				!preEmitPrincipalStructuredBlockClaimsAggregateCategory(doc, fact) {
				fixed += appendAggregateMemberSetCarrier(doc, ctx, ref.Index, fact, rows, aggregateMemberSetLabelCarrierTitle(fact, zh), aggregateMemberSetLabelCarrierText(fact.Label, zh))
			}
			continue
		}
		if len(fact.Members) == 1 && preEmitPrincipalStructuredBlockClaimsAggregateCategory(doc, fact) {
			continue
		}
		fixed += appendAggregateMemberSetCarrier(doc, ctx, ref.Index, fact, rows, aggregateMemberSetCarrierTitle(fact, zh), aggregateMemberSetCarrierText(fact.Label, zh))
	}
	return fixed
}

func preEmitAggregateMemberSetCanAuthorizeSystemCarrier(ctx *types.BusContext, fact types.AnswerAggregateFact) bool {
	var rm *types.RequestModel
	if ctx != nil && ctx.AnalysisIR != nil {
		rm = &ctx.AnalysisIR.RequestModel
	}
	return types.AnswerAggregateFactAuthorizesSourceMemberCarrier(fact, rm, types.AnswerAggregateSourceContextFromBusContext(ctx))
}

// preEmitPrimaryMemberCarrierIndex returns one model-authored primary block
// whose rows cover the complete accepted member set. Structured carriers use
// item labels as row keys. Markdown tables additionally need typed principal /
// enumeration annotations and exact accepted display-row coverage; a relation
// dimension that merely appears in an unrelated detail column still needs its
// own carrier.
func preEmitPrimaryMemberCarrierIndex(doc *types.AnswerDocumentV2, fact types.AnswerAggregateFact, rows []types.EnumerationDisplayRow) int {
	if doc == nil || len(fact.Members) == 0 {
		return -1
	}
	for blockIdx, block := range doc.Blocks {
		if preEmitSystemEnumerationRowSupplementBlock(block) ||
			!preEmitStructuredMemberSetBlockCanCarry(block) {
			continue
		}
		// A model-authored markdown table is a first-class carrier even
		// though its rows live in Text rather than Items. Recognise it only
		// through the typed principal/enumeration annotations and exact
		// accepted display-row coverage. This is a presentation choice after
		// coverage has already been established, not a prose-derived gate:
		// the table is annotated in place instead of gaining a second,
		// system-authored list with the same members.
		if block.Kind == types.BlockTable && strings.TrimSpace(block.Text) != "" {
			if block.SurfaceRole != types.SurfacePrincipal ||
				!principalEnumerationBlockHasEnumerationFacet(block) ||
				len(rows) == 0 {
				continue
			}
			if preEmitMarkdownTablePrimaryAxisCoversRows(block, rows) {
				return blockIdx
			}
			continue
		}
		if len(block.Items) < len(fact.Members) {
			continue
		}
		used := make([]bool, len(block.Items))
		allMatched := true
		for _, member := range fact.Members {
			match := -1
			for itemIdx, item := range block.Items {
				if used[itemIdx] || strings.TrimSpace(item.Label) == "" {
					continue
				}
				if preEmitAggregateMemberAppearsInText(member, item.Label) {
					match = itemIdx
					break
				}
			}
			if match < 0 {
				allMatched = false
				break
			}
			used[match] = true
		}
		if allMatched {
			return blockIdx
		}
	}
	return -1
}

func preEmitMarkdownTablePrimaryAxisCoversRows(block types.AnswerBlock, rows []types.EnumerationDisplayRow) bool {
	if block.Kind != types.BlockTable || len(rows) == 0 {
		return false
	}
	tableRows := principalEnumerationMarkdownTableRows(block.Text)
	if len(tableRows) < len(rows) {
		return false
	}
	used := make([]bool, len(tableRows))
	for _, row := range rows {
		match := -1
		for rowIdx, cells := range tableRows {
			if used[rowIdx] || len(cells) == 0 {
				continue
			}
			// The first column is the row identity axis. A member that only
			// appears in a detail/package column belongs to another relation
			// dimension and must not borrow this table as its primary carrier.
			if !principalEnumerationAnySurfaceMatchesRow([]string{cells[0]}, row) ||
				!principalEnumerationMarkdownRowCoversRow(cells, row) {
				continue
			}
			match = rowIdx
			break
		}
		if match < 0 {
			return false
		}
		used[match] = true
	}
	return true
}

func annotateAggregateMemberSetCarrier(block *types.AnswerBlock, fact types.AnswerAggregateFact, zh bool) {
	if block == nil {
		return
	}
	if strings.TrimSpace(block.Title) == "" {
		block.Title = aggregateMemberSetLabelCarrierTitle(fact, zh)
	}
	block.SurfaceRole = types.SurfacePrincipal
	block.FacetIDs = mergeStringSet(block.FacetIDs, []string{string(types.FacetEnumerationItem)})
	hasEnumerationClaim := false
	for _, use := range block.ClaimUses {
		if use.FacetID == string(types.FacetEnumerationItem) {
			hasEnumerationClaim = true
			break
		}
	}
	if !hasEnumerationClaim {
		block.ClaimUses = append(block.ClaimUses, types.RenderedClaimUse{
			FacetID:   string(types.FacetEnumerationItem),
			ClaimForm: types.ClaimDefinitionFact,
		})
	}
}

func preEmitRelationMemberSetLabelCarrierRefs(ctx *types.BusContext, facts []types.AnswerAggregateFact) map[int]bool {
	out := map[int]bool{}
	for _, ref := range preEmitPrincipalRelationShapeMemberSetFactRefs(ctx, facts) {
		out[ref.Index] = true
	}
	return out
}

func appendAggregateMemberSetCarrier(
	doc *types.AnswerDocumentV2,
	ctx *types.BusContext,
	factIdx int,
	fact types.AnswerAggregateFact,
	rows []types.EnumerationDisplayRow,
	title string,
	text string,
) int {
	blockIdx := appendAggregateMemberSetCarrierBlock(doc, factIdx, title)
	if blockIdx < 0 || blockIdx >= len(doc.Blocks) {
		return 0
	}
	block := &doc.Blocks[blockIdx]
	block.SurfaceRole = types.SurfacePrincipal
	block.FacetIDs = mergeStringSet(block.FacetIDs, []string{string(types.FacetEnumerationItem)})
	block.ClaimUses = append(block.ClaimUses, types.RenderedClaimUse{
		FacetID:   string(types.FacetEnumerationItem),
		ClaimForm: types.ClaimDefinitionFact,
	})
	block.Text = text
	fixed := 0
	for memberIdx, member := range fact.Members {
		member = strings.TrimSpace(member)
		if member == "" {
			continue
		}
		var row types.EnumerationDisplayRow
		if memberIdx < len(rows) {
			row = rows[memberIdx]
		}
		citationRef := -1
		if row.HasCitation && strings.TrimSpace(row.Source) != "" && row.LineStart > 0 {
			citationRef = appendOrReusePreEmitCitation(doc, types.Citation{File: row.Source, Line: row.LineStart})
		} else if cit, ok := citationForAggregateMemberSetMember(fact, memberIdx, member, ctx); ok {
			citationRef = appendOrReusePreEmitCitation(doc, cit)
		}
		itemText := ""
		// Current-source references attest to the typed member facts, never
		// to every proposition in a model summary. Do not copy a candidate
		// explanation into the system voice, including via the fallback.
		if principalEnumerationPrimaryOrigin(row) != types.AnswerEvidenceOriginCurrentSource ||
			principalEnumerationRowHasOrigin(row, types.AnswerEvidenceOriginRuntimeArtifact) {
			if strings.TrimSpace(row.Note) != "" {
				itemText = strings.TrimSpace(row.Note)
			} else if ev, ok := evidenceForAggregateMemberSetMember(fact, memberIdx, member, ctx); ok {
				itemText = aggregateMemberSetEvidenceSummaryText(ev)
			}
		}
		itemLabel := aggregateMemberSetCarrierLabel(member)
		if strings.TrimSpace(row.DisplayLabel) != "" {
			itemLabel = strings.TrimSpace(row.DisplayLabel)
		}
		block.Items = append(block.Items, types.AnswerBlockItem{
			ID:          aggregateMemberSetCarrierItemID(block.ID, memberIdx, member),
			Label:       itemLabel,
			Text:        itemText,
			CitationRef: citationRef,
		})
		fixed++
	}
	return fixed
}

func preEmitAnswerDocumentCoversEnumerationDisplayRows(doc *types.AnswerDocumentV2, rows []types.EnumerationDisplayRow) bool {
	if doc == nil || len(rows) == 0 {
		return false
	}
	for _, row := range rows {
		covered := false
		for _, block := range doc.Blocks {
			if !principalEnumerationBlockCanCarryRows(block) {
				continue
			}
			if principalEnumerationBlockCoversRow(block, doc, row) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

func preEmitAnswerDocumentHasAuthoredEnumerationCarrier(doc *types.AnswerDocumentV2, rows []types.EnumerationDisplayRow) bool {
	if doc == nil || len(rows) == 0 {
		return false
	}
	for _, block := range doc.Blocks {
		if preEmitSystemEnumerationRowSupplementBlock(block) || !principalEnumerationBlockCanCarryRows(block) {
			continue
		}
		surface := strings.TrimSpace(types.AnswerBlockVisibleSurface(block))
		if surface == "" && len(block.Items) == 0 {
			continue
		}
		if principalEnumerationBlockHasEnumerationFacet(block) || block.SurfaceRole == types.SurfacePrincipal {
			return true
		}
		for _, row := range rows {
			if principalEnumerationBlockCoversRow(block, doc, row) ||
				principalEnumerationVisibleSurfaceCoversRow(surface, row) {
				return true
			}
		}
	}
	return false
}

func preEmitAnswerDocumentCoversAggregateMemberSetFact(doc *types.AnswerDocumentV2, ctx *types.BusContext, fact types.AnswerAggregateFact, surface string) bool {
	if preEmitStructuredMemberBlockCoversFact(doc, fact) {
		return true
	}
	if doc == nil || len(fact.Members) == 0 || strings.TrimSpace(surface) == "" {
		return false
	}
	for idx, member := range fact.Members {
		if !preEmitAggregateMemberAppearsInDocument(member, doc, surface) {
			return false
		}
		if !preEmitAggregateMemberLocationAppearsInSurface(fact, idx, member, ctx, surface) {
			return false
		}
	}
	return true
}

func preEmitAggregateMemberLocationAppearsInSurface(fact types.AnswerAggregateFact, memberIdx int, member string, ctx *types.BusContext, surface string) bool {
	cit, ok := citationForAggregateMemberSetMember(fact, memberIdx, member, ctx)
	if !ok {
		return preEmitAggregateFactHasOriginSpecificSupport(fact, ctx)
	}
	file := strings.TrimSpace(cit.File)
	if file == "" || cit.Line <= 0 {
		return preEmitAggregateFactHasOriginSpecificSupport(fact, ctx)
	}
	if strings.Contains(surface, fmt.Sprintf("%s:%d", file, cit.Line)) {
		return true
	}
	return preEmitAggregateFactAllowsPathOnlyLocation(fact, ctx) && strings.Contains(surface, file)
}

func preEmitAggregateFactAllowsPathOnlyLocation(fact types.AnswerAggregateFact, ctx *types.BusContext) bool {
	if ctx == nil || ctx.AnalysisIR == nil || ctx.AnalysisIR.RequestModel.SourceInventoryProfile == nil {
		return false
	}
	return ctx.AnalysisIR.RequestModel.SourceInventoryProfile.Active() &&
		types.AnswerAggregateFactCarriesCompleteMemberSet(fact)
}

func preEmitAggregateFactHasOriginSpecificSupport(fact types.AnswerAggregateFact, ctx *types.BusContext) bool {
	var rm *types.RequestModel
	if ctx != nil && ctx.AnalysisIR != nil {
		rm = &ctx.AnalysisIR.RequestModel
	}
	for _, origin := range types.AnswerAggregateFactEvidenceOrigins(fact, rm) {
		if types.AnswerEvidenceOriginCarriesOriginSpecificSupport(origin) {
			return true
		}
	}
	return false
}

func preEmitPrincipalStructuredBlockClaimsAggregateCategory(doc *types.AnswerDocumentV2, fact types.AnswerAggregateFact) bool {
	if doc == nil {
		return false
	}
	label := strings.TrimSpace(fact.Label)
	if label == "" {
		return false
	}
	for _, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal {
			continue
		}
		if len(block.Items) == 0 && strings.TrimSpace(block.Text) == "" {
			continue
		}
		combinedSurface := strings.TrimSpace(block.Title + "\n" + block.Text)
		if combinedSurface == "" {
			continue
		}
		if preEmitPrincipalStructuredBlockCategoryAppears(label, block) &&
			preEmitPrincipalStructuredBlockMentionsAnyAggregateMember(block, fact, combinedSurface) {
			return true
		}
	}
	return false
}

func preEmitPrincipalStructuredBlockCategoryAppears(label string, block types.AnswerBlock) bool {
	for _, surface := range []string{block.Title, block.Text, block.Title + "\n" + block.Text} {
		if preEmitAggregateLabelAppearsInSurface(label, surface) {
			return true
		}
	}
	return false
}

func preEmitPrincipalStructuredBlockMentionsAnyAggregateMember(block types.AnswerBlock, fact types.AnswerAggregateFact, surface string) bool {
	if len(fact.Members) == 0 {
		return true
	}
	for _, member := range fact.Members {
		if preEmitAggregateMemberAppearsInText(member, surface) {
			return true
		}
	}
	for _, item := range block.Items {
		itemSurface := types.AnswerBlockItemVisibleSurface(item)
		for _, member := range fact.Members {
			if preEmitAggregateMemberAppearsInText(member, itemSurface) {
				return true
			}
		}
	}
	return false
}

func preEmitAggregateLabelAppearsInSurface(label, surface string) bool {
	label = strings.TrimSpace(label)
	surface = strings.TrimSpace(surface)
	if label == "" || surface == "" {
		return false
	}
	surfaceKey := principalEnumerationLabelKey(surface)
	if surfaceKey == "" {
		return false
	}
	candidates := []string{label}
	appendCandidate := func(candidate string) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			return
		}
		for _, existing := range candidates {
			if existing == candidate {
				return
			}
		}
		candidates = append(candidates, candidate)
	}
	for _, sep := range []string{" ", "\t", "：", ":", "—", "-", "->", "→"} {
		if idx := strings.LastIndex(label, sep); idx >= 0 && idx+len(sep) < len(label) {
			appendCandidate(label[idx+len(sep):])
		}
	}
	for _, candidate := range candidates {
		key := principalEnumerationLabelKey(candidate)
		if key == "" {
			continue
		}
		if surfaceKey == key || strings.HasSuffix(surfaceKey, key) || strings.HasSuffix(key, surfaceKey) {
			return true
		}
	}
	return false
}

func aggregateMemberSetDisplayRowsByFactIndex(ctx *types.BusContext) map[int][]types.EnumerationDisplayRow {
	if ctx == nil || ctx.AnalysisIR == nil {
		return nil
	}
	plan := answerSurfacePlan(ctx)
	if plan == nil {
		return nil
	}
	sets := types.CompileEnumerationDisplaySets(&ctx.AnalysisIR.RequestModel, plan)
	if len(sets) == 0 {
		return nil
	}
	out := make(map[int][]types.EnumerationDisplayRow, len(sets))
	for _, set := range sets {
		if len(set.Rows) > 0 {
			out[set.FactIndex] = set.Rows
		}
	}
	return out
}

func appendAggregateMemberSetCarrierBlock(doc *types.AnswerDocumentV2, factIdx int, label string) int {
	if doc == nil {
		return -1
	}
	// Cap headroom guard: system-fabricated carrier blocks must not
	// push an at-cap doc into the maxBlocksPerDoc hard reject (the
	// caller loop can append several). Callers treat -1 as "skip".
	if len(doc.Blocks) >= maxBlocksPerDoc {
		logging.Warning("[answer_document] aggregate member-set carrier skipped: document already at the %d-block cap", maxBlocksPerDoc)
		return -1
	}
	title := strings.TrimSpace(label)
	if title == "" {
		title = "Principal member set"
	}
	doc.Blocks = append(doc.Blocks, types.AnswerBlock{
		ID:                  nextAggregateMemberSetBlockID(doc, factIdx, title),
		Kind:                types.BlockOrderedList,
		Title:               title,
		SystemGeneratedKind: types.AnswerSystemGeneratedPrincipalEnumerationRows,
	})
	return len(doc.Blocks) - 1
}

func aggregateMemberSetCarrierTitle(fact types.AnswerAggregateFact, zh bool) string {
	label := strings.TrimSpace(fact.Label)
	if label == "" {
		if zh {
			label = "成员清单"
		} else {
			label = "principal member set"
		}
	}
	n := len(fact.Members)
	if zh {
		if n > 0 && !strings.Contains(label, strconv.Itoa(n)) {
			label = fmt.Sprintf("%s（%d）", label, n)
		}
		return "成员清单补充：" + label
	}
	if n > 0 && !strings.Contains(label, strconv.Itoa(n)) {
		label = fmt.Sprintf("%s (%d)", label, n)
	}
	return "Member list supplement: " + label
}

func aggregateMemberSetLabelCarrierTitle(fact types.AnswerAggregateFact, zh bool) string {
	label := strings.TrimSpace(fact.Label)
	if label == "" {
		if zh {
			label = "成员维度"
		} else {
			label = "member dimension"
		}
	}
	n := len(fact.Members)
	if n > 0 && !strings.Contains(label, strconv.Itoa(n)) {
		if zh {
			label = fmt.Sprintf("%s（%d）", label, n)
		} else {
			label = fmt.Sprintf("%s (%d)", label, n)
		}
	}
	return label
}

func aggregateMemberSetCarrierItemID(blockID string, idx int, member string) string {
	base := strings.TrimSpace(blockID)
	if base == "" {
		base = "aggregate-member-set"
	}
	if suffix := sanitizeRequiredMechanismAnchorID(member); suffix != "" {
		return base + "-" + suffix
	}
	return fmt.Sprintf("%s-%d", base, idx+1)
}

func nextAggregateMemberSetBlockID(doc *types.AnswerDocumentV2, factIdx int, label string) string {
	base := "aggregate-member-set"
	if suffix := sanitizeRequiredMechanismAnchorID(label); suffix != "" {
		base += "-" + suffix
	} else if factIdx >= 0 {
		base += fmt.Sprintf("-%d", factIdx+1)
	}
	used := make(map[string]bool, len(doc.Blocks))
	for _, block := range doc.Blocks {
		if id := strings.TrimSpace(block.ID); id != "" {
			used[id] = true
		}
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		id := fmt.Sprintf("%s-%d", base, i)
		if !used[id] {
			return id
		}
	}
}

func nextAggregateMemberSetItemID(block types.AnswerBlock, label string) string {
	base := "member-" + sanitizeRequiredMechanismAnchorID(label)
	if base == "member-" {
		base = "member"
	}
	used := make(map[string]bool, len(block.Items))
	for _, item := range block.Items {
		if id := strings.TrimSpace(item.ID); id != "" {
			used[id] = true
		}
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		id := fmt.Sprintf("%s-%d", base, i)
		if !used[id] {
			return id
		}
	}
}

func aggregateMemberSetCarrierLabel(member string) string {
	candidates := preEmitAggregateMemberDisplayCandidates(member)
	if len(candidates) > 0 {
		return strings.TrimSpace(candidates[0])
	}
	return strings.TrimSpace(member)
}

func aggregateMemberSetCarrierText(factLabel string, zh bool) string {
	factLabel = strings.TrimSpace(factLabel)
	if !zh {
		if factLabel == "" {
			return "The following rows come from the accepted structured investigation checklist. The system keeps this supplement separate to preserve a complete enumeration."
		}
		return "The following rows come from the accepted structured investigation checklist for " + factLabel + ". The system keeps this supplement separate to preserve a complete enumeration."
	}
	if factLabel == "" {
		return "以下成员来自已验收的结构化调查清单；系统保留该清单以确保完整枚举。"
	}
	return "以下成员来自已验收的结构化调查清单，分组为：" + factLabel + "；系统保留该清单以确保完整枚举。"
}

func aggregateMemberSetLabelCarrierText(factLabel string, zh bool) string {
	factLabel = strings.TrimSpace(factLabel)
	if !zh {
		if factLabel == "" {
			return "This dimension comes from the accepted structured investigation checklist."
		}
		return factLabel + " comes from the accepted structured investigation checklist."
	}
	if factLabel == "" {
		return "该维度来自已验收的结构化调查清单。"
	}
	return factLabel + " 来自已验收的结构化调查清单。"
}

func citationForAggregateMemberSetMember(fact types.AnswerAggregateFact, memberIdx int, member string, ctx *types.BusContext) (types.Citation, bool) {
	if aggregateFactSuppressesCurrentSourceLocationFallbacks(fact, ctx) {
		return types.Citation{}, false
	}
	member = strings.TrimSpace(member)
	if member == "" {
		return types.Citation{}, false
	}
	if _, location, ok := types.ParseAnswerSupportRefMemberLocation(member); ok && location.File != "" && location.LineStart > 0 {
		return types.Citation{File: location.File, Line: location.LineStart}, true
	}
	if location, ok := types.ParseAnswerSourceLocationSurface(member); ok && location.File != "" && location.LineStart > 0 {
		return types.Citation{File: location.File, Line: location.LineStart}, true
	}
	if cit, ok := citationForAggregateMemberSetSupportRef(fact, memberIdx, member); ok {
		return cit, true
	}
	if cit, ok := citationForAggregateMemberSetEvidence(member, ctx); ok {
		return cit, true
	}
	return types.Citation{}, false
}

func citationForAggregateMemberSetSupportRef(fact types.AnswerAggregateFact, memberIdx int, member string) (types.Citation, bool) {
	if len(fact.SupportRefs) == 0 {
		return types.Citation{}, false
	}
	memberKey := strings.ToLower(strings.TrimSpace(member))
	var bare []types.AnswerSourceLocationSurface
	var generic []types.AnswerSourceLocationSurface
	for _, ref := range fact.SupportRefs {
		refMember, location, ok := types.ParseAnswerSupportRefMemberLocation(ref)
		if !ok || location.File == "" || location.LineStart <= 0 {
			continue
		}
		if strings.TrimSpace(refMember) == "" {
			bare = append(bare, location)
			continue
		}
		if types.AnswerSupportRefLabelIsGeneric(refMember) {
			generic = append(generic, location)
			continue
		}
		if strings.EqualFold(strings.TrimSpace(refMember), memberKey) ||
			aggregateSupportRefLabelMatchesMember(refMember, member) {
			return types.Citation{File: location.File, Line: location.LineStart}, true
		}
	}
	if len(generic) == len(fact.Members) && memberIdx >= 0 && memberIdx < len(generic) {
		location := generic[memberIdx]
		return types.Citation{File: location.File, Line: location.LineStart}, true
	}
	if len(generic) == 1 && len(fact.Members) == 1 {
		location := generic[0]
		return types.Citation{File: location.File, Line: location.LineStart}, true
	}
	if len(bare) == len(fact.Members) && memberIdx >= 0 && memberIdx < len(bare) {
		location := bare[memberIdx]
		return types.Citation{File: location.File, Line: location.LineStart}, true
	}
	if len(bare) == 1 && len(fact.Members) == 1 {
		location := bare[0]
		return types.Citation{File: location.File, Line: location.LineStart}, true
	}
	return types.Citation{}, false
}

func aggregateSupportRefLabelMatchesMember(refMember, member string) bool {
	refMember = strings.TrimSpace(refMember)
	member = strings.TrimSpace(member)
	if refMember == "" || member == "" {
		return false
	}
	for _, candidate := range preEmitAggregateMemberDisplayCandidates(member) {
		if strings.EqualFold(refMember, candidate) {
			return true
		}
	}
	if tail := types.NormalizedSurfaceSymbolTail(member); tail != "" {
		return strings.EqualFold(types.NormalizedSurfaceSymbolTail(refMember), tail)
	}
	return false
}

func citationForAggregateMemberSetEvidence(member string, ctx *types.BusContext) (types.Citation, bool) {
	evidence := aggregateMemberSetEvidencePool(ctx)
	if len(evidence) == 0 {
		return types.Citation{}, false
	}
	if file := aggregateMemberSetMemberFilePrefix(member); file != "" {
		for _, ev := range evidence {
			if aggregateMemberSetEvidenceLocationUsable(ev) && aggregateMemberSetPathMatches(file, ev.Source) {
				return types.Citation{File: ev.Source, Line: ev.LineStart}, true
			}
		}
	}
	candidates := aggregateMemberSetEvidenceCandidates(member)
	for _, ev := range evidence {
		if !aggregateMemberSetEvidenceLocationUsable(ev) {
			continue
		}
		if aggregateMemberSetEvidenceMatchesAny(ev, candidates) {
			return types.Citation{File: ev.Source, Line: ev.LineStart}, true
		}
	}
	return types.Citation{}, false
}

func evidenceForAggregateMemberSetMember(fact types.AnswerAggregateFact, memberIdx int, member string, ctx *types.BusContext) (types.EvidenceItem, bool) {
	if aggregateFactSuppressesCurrentSourceLocationFallbacks(fact, ctx) {
		return types.EvidenceItem{}, false
	}
	evidence := aggregateMemberSetEvidencePool(ctx)
	if len(evidence) == 0 {
		return types.EvidenceItem{}, false
	}
	candidates := aggregateMemberSetEvidenceCandidates(member)
	if file := aggregateMemberSetMemberFilePrefix(member); file != "" {
		for _, ev := range evidence {
			if !aggregateMemberSetEvidenceLocationUsable(ev) || !aggregateMemberSetPathMatches(file, ev.Source) {
				continue
			}
			if aggregateMemberSetEvidenceMatchesAny(ev, candidates) {
				return ev, true
			}
		}
	}
	if cit, ok := citationForAggregateMemberSetSupportRef(fact, memberIdx, member); ok {
		for _, ev := range evidence {
			if !aggregateMemberSetEvidenceLocationUsable(ev) || !aggregateMemberSetEvidenceMatchesCitation(ev, cit) {
				continue
			}
			if aggregateMemberSetEvidenceMatchesAny(ev, candidates) {
				return ev, true
			}
		}
		for _, ev := range evidence {
			if aggregateMemberSetEvidenceLocationUsable(ev) && aggregateMemberSetEvidenceMatchesCitation(ev, cit) {
				return ev, true
			}
		}
	}
	for _, ev := range evidence {
		if !aggregateMemberSetEvidenceLocationUsable(ev) {
			continue
		}
		if aggregateMemberSetEvidenceMatchesAny(ev, candidates) {
			return ev, true
		}
	}
	return types.EvidenceItem{}, false
}

func aggregateFactSuppressesCurrentSourceLocationFallbacks(fact types.AnswerAggregateFact, ctx *types.BusContext) bool {
	var rm *types.RequestModel
	if ctx != nil && ctx.AnalysisIR != nil {
		rm = &ctx.AnalysisIR.RequestModel
	}
	origins := types.AnswerAggregateFactEvidenceOrigins(fact, rm)
	if len(origins) == 0 {
		return false
	}
	return types.AnswerEvidenceOriginsAreOriginSpecificOnly(origins)
}

func aggregateMemberSetEvidenceMatchesCitation(ev types.EvidenceItem, cit types.Citation) bool {
	if strings.TrimSpace(cit.File) == "" || cit.Line <= 0 {
		return false
	}
	if !aggregateMemberSetPathMatches(cit.File, ev.Source) {
		return false
	}
	if ev.LineStart == cit.Line {
		return true
	}
	return ev.LineStart > 0 && ev.LineEnd >= ev.LineStart &&
		cit.Line >= ev.LineStart && cit.Line <= ev.LineEnd
}

func aggregateMemberSetEvidenceSummaryText(ev types.EvidenceItem) string {
	return strings.Join(strings.Fields(strings.TrimSpace(ev.Summary)), " ")
}

func aggregateMemberSetEvidencePool(ctx *types.BusContext) []types.EvidenceItem {
	if ctx == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []types.EvidenceItem
	appendItems := func(items []types.EvidenceItem) {
		for _, item := range items {
			key := fmt.Sprintf("%s:%d:%s", strings.TrimSpace(item.Source), item.LineStart, strings.TrimSpace(item.ID))
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, item)
		}
	}
	if plan := types.BuildAnswerSurfacePlanForBusContext(ctx); plan != nil {
		appendItems(plan.SurfaceEvidence)
	}
	if ctx.Mutable != nil {
		appendItems(ctx.Mutable.EmittedEvidence())
	}
	appendItems(ctx.EvidenceItems)
	return out
}

func aggregateMemberSetEvidenceLocationUsable(ev types.EvidenceItem) bool {
	return strings.TrimSpace(ev.Source) != "" &&
		ev.LineStart > 0 &&
		ev.GroundingStatus != types.GroundingUngrounded
}

func aggregateMemberSetMemberFilePrefix(member string) string {
	member = strings.TrimSpace(member)
	if base, _, ok := types.AnswerAggregateDecoratedLabelParts(member); ok {
		base = strings.TrimSpace(base)
		if ext := filepath.Ext(base); base != "" && ext != "" &&
			(types.IsCodeOrConfigPathExtension(ext) || strings.Contains(base, "/")) {
			return strings.ReplaceAll(base, `\`, `/`)
		}
	}
	idx := strings.Index(member, ": ")
	if idx <= 0 {
		return ""
	}
	file := strings.TrimSpace(member[:idx])
	ext := filepath.Ext(file)
	if file == "" || ext == "" {
		return ""
	}
	if !types.IsCodeOrConfigPathExtension(ext) && !strings.Contains(file, "/") {
		return ""
	}
	return strings.ReplaceAll(file, `\`, `/`)
}

func aggregateMemberSetPathMatches(memberFile, evidenceFile string) bool {
	memberFile = strings.Trim(strings.TrimSpace(strings.ReplaceAll(memberFile, `\`, `/`)), "./")
	evidenceFile = strings.Trim(strings.TrimSpace(strings.ReplaceAll(evidenceFile, `\`, `/`)), "./")
	if memberFile == "" || evidenceFile == "" {
		return false
	}
	return memberFile == evidenceFile || strings.HasSuffix(evidenceFile, "/"+memberFile)
}

func aggregateMemberSetEvidenceCandidates(member string) []string {
	var out []string
	out = append(out, preEmitAggregateMemberDisplayCandidates(member)...)
	if idx := strings.Index(member, ": "); idx > 0 {
		right := strings.TrimSpace(member[idx+2:])
		if right != "" {
			out = append(out, right)
			if paren := strings.IndexAny(right, "（("); paren > 0 {
				out = append(out, strings.TrimSpace(right[:paren]))
			}
		}
	}
	if label, _, ok := types.ParseAnswerSupportRefMemberLocation(member); ok && strings.TrimSpace(label) != "" {
		out = append(out, label)
	}
	if tail := types.NormalizedSurfaceSymbolTail(member); tail != "" {
		out = append(out, tail)
	}
	return dedupPreEmitStringCandidates(out)
}

func aggregateMemberSetEvidenceMatchesAny(ev types.EvidenceItem, candidates []string) bool {
	if len(candidates) == 0 {
		return false
	}
	hay := aggregateMemberSetEvidenceSupportText(ev)
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if types.AnswerCodeSurfaceAppearsInText(hay, candidate) || strings.EqualFold(candidate, strings.TrimSpace(ev.AnchorSymbol)) {
			return true
		}
	}
	return false
}

func aggregateMemberSetEvidenceSupportText(ev types.EvidenceItem) string {
	parts := []string{
		ev.AnchorSymbol,
		ev.Subject,
		ev.Object,
		ev.OwnerSymbol,
		strings.Join(ev.SurfaceTerms, "\n"),
		ev.Snippet,
	}
	if ev.LoadBearingSummary {
		parts = append(parts, ev.Summary)
	}
	return strings.Join(parts, "\n")
}

func principalSupportMemberCarrierBlockIndex(doc *types.AnswerDocumentV2) int {
	if doc == nil {
		return -1
	}
	for i, block := range doc.Blocks {
		if !preEmitBlockCanCarryPrincipalSupportMember(block) {
			continue
		}
		if block.SurfaceRole == types.SurfacePrincipal || len(block.Items) > 0 {
			return i
		}
	}
	for i, block := range doc.Blocks {
		if preEmitBlockCanCarryPrincipalSupportMember(block) {
			return i
		}
	}
	return -1
}

func appendPrincipalSupportMemberCarrierBlock(doc *types.AnswerDocumentV2) int {
	if doc == nil {
		return -1
	}
	doc.Blocks = append(doc.Blocks, types.AnswerBlock{
		ID:       nextPrincipalSupportMemberBlockID(doc),
		Kind:     types.BlockBulletList,
		FacetIDs: []string{string(types.FacetEnumerationItem)},
	})
	return len(doc.Blocks) - 1
}

func normalizeExistingPrincipalSupportMemberItem(doc *types.AnswerDocumentV2, ob types.AnswerSupportMemberObligation, citationRef int) bool {
	if doc == nil || citationRef < 0 {
		return false
	}
	for bi := range doc.Blocks {
		if !preEmitBlockCanCarryPrincipalSupportMember(doc.Blocks[bi]) {
			continue
		}
		for ii := range doc.Blocks[bi].Items {
			item := &doc.Blocks[bi].Items[ii]
			if !types.AnswerTextMentionsSupportMember(types.AnswerBlockItemVisibleSurface(*item), ob) {
				continue
			}
			changed := false
			if item.CitationRef != citationRef {
				item.CitationRef = citationRef
				changed = true
			}
			if strings.TrimSpace(item.ID) == "" {
				item.ID = nextPrincipalSupportMemberItemID(doc.Blocks[bi], ob)
				changed = true
			}
			return changed
		}
	}
	return false
}

func appendHiddenPrincipalSupportMemberItem(doc *types.AnswerDocumentV2, ob types.AnswerSupportMemberObligation, citationRef int) bool {
	if doc == nil || citationRef < 0 {
		return false
	}
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if !preEmitBlockCanCarryPrincipalSupportMember(*block) {
			continue
		}
		// When a table/list block has an authored markdown/table text
		// surface, the renderer treats block.Text as authoritative and
		// does not render items[] as a second table. Adding an item here is
		// therefore a hidden citation sidecar for already-visible content,
		// not a new user-facing claim.
		if strings.TrimSpace(block.Text) == "" {
			continue
		}
		if !types.AnswerTextMentionsSupportMember(types.AnswerBlockVisibleSurface(*block), ob) {
			continue
		}
		block.Items = append(block.Items, types.AnswerBlockItem{
			ID:          nextPrincipalSupportMemberItemID(*block, ob),
			Label:       principalSupportMemberItemLabel(ob),
			CitationRef: citationRef,
		})
		return true
	}
	return false
}

type principalSupportSurfaceTermRow struct {
	label       string
	terms       []string
	location    string
	citationRef int
}

func normalizePrincipalSupportSurfaceTermSupplement(doc *types.AnswerDocumentV2, supportPlan *types.AnswerSupportPlan, ctx *types.BusContext) int {
	if doc == nil || supportPlan == nil || ctx == nil {
		return 0
	}
	if !principalSupportSurfaceTermSupplementRequested(ctx) {
		return 0
	}
	evidence := modelSurfaceTermEvidenceForDocument(ctx, doc)
	if len(evidence) == 0 {
		return 0
	}
	visibleSurface := preEmitVisibleAnswerSurface(doc)
	if strings.TrimSpace(visibleSurface) == "" {
		return 0
	}
	rows := principalSupportSurfaceTermRows(doc, supportPlan, ctx, evidence, visibleSurface)
	if len(rows) == 0 {
		return 0
	}
	if len(doc.Blocks) >= maxBlocksPerDoc {
		logging.Warning("[answer_document] principal support surface-term supplement skipped: document already at the %d-block cap", maxBlocksPerDoc)
		return 0
	}
	zh := principalEnumerationPrefersZH(ctx)
	block := types.AnswerBlock{
		ID:                  nextPrincipalSupportSurfaceTermBlockID(doc),
		Kind:                types.BlockTable,
		Title:               principalSupportSurfaceTermTitle(zh, len(rows)),
		Text:                principalSupportSurfaceTermText(zh),
		SurfaceRole:         types.SurfacePrincipal,
		SystemGeneratedKind: types.AnswerSystemGeneratedPrincipalEnumerationFields,
		FacetIDs:            []string{string(types.FacetEnumerationItem)},
		Columns:             principalSupportSurfaceTermColumns(zh),
		Items:               make([]types.AnswerBlockItem, 0, len(rows)),
	}
	for i, row := range rows {
		block.Items = append(block.Items, types.AnswerBlockItem{
			ID:          principalSupportSurfaceTermItemID(block.ID, i, row.label),
			Label:       row.label,
			Cells:       []string{row.label, strings.Join(row.terms, ", "), row.location},
			CitationRef: row.citationRef,
		})
	}
	doc.Blocks = append(doc.Blocks, block)
	return len(rows)
}

func principalSupportSurfaceTermSupplementRequested(ctx *types.BusContext) bool {
	if ctx == nil || ctx.AnalysisIR == nil {
		return true
	}
	profile := ctx.AnalysisIR.RequestModel.SourceInventoryProfile
	if profile == nil || !profile.Active() {
		return true
	}
	if len(profile.RequestedFields) == 0 {
		return true
	}
	for _, field := range profile.RequestedFields {
		switch field {
		case types.SourceInventoryFieldSummary, types.SourceInventoryFieldValues:
			return true
		}
	}
	return false
}

func principalSupportSurfaceTermRows(
	doc *types.AnswerDocumentV2,
	supportPlan *types.AnswerSupportPlan,
	ctx *types.BusContext,
	evidence []types.EvidenceItem,
	visibleSurface string,
) []principalSupportSurfaceTermRow {
	obligations := types.PrincipalSupportMemberObligations(supportPlan)
	if len(obligations) == 0 {
		return nil
	}
	const maxRows = 16
	seen := make(map[string]bool)
	var rows []principalSupportSurfaceTermRow
	for _, ob := range obligations {
		if principalSupportSurfaceTermCoveredByPrimarySourceInventoryRow(doc, ctx, ob) {
			continue
		}
		if !principalSupportMemberIdentityVisibleForSurfaceTerms(visibleSurface, ob) {
			continue
		}
		cit, ok := citationForPrincipalSupportMember(ob)
		if !ok {
			continue
		}
		missing := missingSurfaceTermsForSupportObligation(ob, evidence, visibleSurface)
		if len(missing) == 0 {
			continue
		}
		ref := appendOrReusePreEmitCitation(doc, cit)
		if ref < 0 {
			continue
		}
		label := principalSupportMemberItemLabel(ob)
		location := principalSupportSurfaceTermDisplayLocation(ob, cit)
		key := strings.ToLower(strings.TrimSpace(label)) + "\x00" + strings.ToLower(strings.TrimSpace(location)) + "\x00" + strings.ToLower(strings.Join(missing, "\x00"))
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, principalSupportSurfaceTermRow{
			label:       label,
			terms:       missing,
			location:    location,
			citationRef: ref,
		})
		if len(rows) >= maxRows {
			break
		}
	}
	return rows
}

func principalSupportSurfaceTermCoveredByPrimarySourceInventoryRow(doc *types.AnswerDocumentV2, ctx *types.BusContext, ob types.AnswerSupportMemberObligation) bool {
	if doc == nil || ctx == nil || ctx.AnalysisIR == nil {
		return false
	}
	profile := ctx.AnalysisIR.RequestModel.SourceInventoryProfile
	if profile == nil || !profile.Active() {
		return false
	}
	return types.AnswerDocumentCoversSupportMember(doc, ob)
}

func principalSupportSurfaceTermDisplayLocation(ob types.AnswerSupportMemberObligation, cit types.Citation) string {
	if location := strings.TrimSpace(ob.StableCitationKey()); location != "" {
		return location
	}
	file := strings.TrimSpace(cit.File)
	if file != "" && cit.Line > 0 {
		return fmt.Sprintf("%s:%d", file, cit.Line)
	}
	return strings.TrimSpace(ob.Location)
}

func missingSurfaceTermsForSupportObligation(ob types.AnswerSupportMemberObligation, evidence []types.EvidenceItem, visibleSurface string) []string {
	if len(evidence) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var missing []string
	for _, ev := range evidence {
		if !surfaceTermEvidenceMatchesSupportObligation(ev, ob) {
			continue
		}
		for _, term := range ev.SurfaceTerms {
			term = strings.TrimSpace(term)
			if term == "" || principalSupportSurfaceTermAppears(term, visibleSurface) {
				continue
			}
			if !types.SurfaceTermShouldBeRequiredForEvidence(term, ev, ob.Label) {
				continue
			}
			key := strings.ToLower(term)
			if seen[key] {
				continue
			}
			seen[key] = true
			missing = append(missing, term)
		}
	}
	return missing
}

func surfaceTermEvidenceMatchesSupportObligation(ev types.EvidenceItem, ob types.AnswerSupportMemberObligation) bool {
	cit, ok := citationForPrincipalSupportMember(ob)
	if ok {
		if strings.TrimSpace(cit.File) != "" && !sameSurfaceTermSource(ev.Source, cit.File) {
			return false
		}
		if !surfaceTermLineClose(ev, cit) {
			return false
		}
	}
	label := strings.TrimSpace(ob.Label)
	if label == "" {
		return true
	}
	for _, candidate := range []string{ev.Subject, ev.AnchorSymbol, ev.Object, ev.OwnerSymbol} {
		if principalSupportSurfacesOverlap(candidate, label) {
			return true
		}
	}
	for _, term := range ev.SurfaceTerms {
		if principalSupportSurfacesOverlap(term, label) {
			return true
		}
	}
	return false
}

func principalSupportMemberIdentityVisibleForSurfaceTerms(visibleSurface string, ob types.AnswerSupportMemberObligation) bool {
	if principalSupportSurfaceTermAppears(ob.Label, visibleSurface) {
		return true
	}
	for _, location := range append([]string{ob.Location}, ob.EquivalentLocations...) {
		location = strings.TrimSpace(location)
		if location != "" && principalSupportSurfaceTermAppears(location, visibleSurface) {
			return true
		}
		if cit, ok := parsePreEmitCitationLocation(location); ok && principalSupportCitationSurfaceVisible(cit, visibleSurface) {
			return true
		}
	}
	if source := strings.TrimSpace(ob.Source); source != "" {
		if principalSupportCitationSurfaceVisible(types.Citation{File: source, Line: ob.LineStart}, visibleSurface) {
			return true
		}
	}
	return false
}

func principalSupportCitationSurfaceVisible(cit types.Citation, visibleSurface string) bool {
	file := strings.TrimSpace(cit.File)
	if file == "" || !principalSupportSurfaceTermAppears(file, visibleSurface) {
		return false
	}
	if cit.Line <= 0 {
		return true
	}
	return principalSupportSurfaceTermAppears(strconv.Itoa(cit.Line), visibleSurface)
}

func principalSupportSurfacesOverlap(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	return preEmitCodeSurfaceMatches(a, b) ||
		principalSupportSurfaceTermAppears(a, b) ||
		principalSupportSurfaceTermAppears(b, a)
}

func principalSupportSurfaceTermAppears(term, surface string) bool {
	term = strings.TrimSpace(term)
	surface = strings.TrimSpace(surface)
	if term == "" || surface == "" {
		return false
	}
	if types.CodeSurfaceAppearsAsToken(term, surface) || preEmitDisplaySurfaceAppears(term, surface) {
		return true
	}
	if principalSupportSurfaceTermStructurallyCovered(term, surface) {
		return true
	}
	return strings.Contains(surface, term)
}

func principalSupportSurfaceTermStructurallyCovered(term, surface string) bool {
	if surfaceTermLooksLikePathOrFilename(term) {
		return false
	}
	tokens := principalSupportSurfaceTermTokens(term)
	if len(tokens) < 2 {
		return false
	}
	surfaceTokens := principalSupportSurfaceTermTokenSet(surface)
	if len(surfaceTokens) == 0 {
		return false
	}
	covered := 0
	for _, token := range tokens {
		if surfaceTokens[token] {
			covered++
		}
	}
	if covered == len(tokens) {
		return true
	}
	return len(tokens) >= 3 && covered >= len(tokens)-1 && covered >= 2
}

func principalSupportSurfaceTermTokenSet(surface string) map[string]bool {
	tokens := principalSupportSurfaceTermTokens(surface)
	out := make(map[string]bool, len(tokens))
	for _, token := range tokens {
		out[token] = true
	}
	return out
}

func principalSupportSurfaceTermTokens(s string) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return nil
	}
	var out []string
	var b strings.Builder
	flush := func() {
		token := strings.TrimSpace(b.String())
		b.Reset()
		if len([]rune(token)) < 2 {
			return
		}
		out = append(out, token)
	}
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '_':
			b.WriteRune(r)
		default:
			flush()
		}
	}
	flush()
	if len(out) < 2 {
		return out
	}
	seen := map[string]bool{}
	deduped := out[:0]
	for _, token := range out {
		if seen[token] {
			continue
		}
		seen[token] = true
		deduped = append(deduped, token)
	}
	return deduped
}

func principalSupportSurfaceTermTitle(zh bool, n int) string {
	if zh {
		return fmt.Sprintf("系统按已验证证据补充可见标签（%d）", n)
	}
	return fmt.Sprintf("System-verified surface-label supplement (%d)", n)
}

func principalSupportSurfaceTermText(zh bool) string {
	if zh {
		return "以下标签来自已验收的结构化证据 surface_terms；系统仅补充答案中已列出成员缺失的源码可见标签。"
	}
	return "The following labels come from accepted structured evidence surface_terms; the system only supplements source-visible labels missing from already listed members."
}

func principalSupportSurfaceTermColumns(zh bool) []string {
	if zh {
		return []string{"成员", "已验证标签", "位置"}
	}
	return []string{"Member", "Verified labels", "Location"}
}

func nextPrincipalSupportSurfaceTermBlockID(doc *types.AnswerDocumentV2) string {
	base := "principal-support-surface-terms"
	used := make(map[string]bool, len(doc.Blocks))
	for _, block := range doc.Blocks {
		if id := strings.TrimSpace(block.ID); id != "" {
			used[id] = true
		}
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		id := fmt.Sprintf("%s-%d", base, i)
		if !used[id] {
			return id
		}
	}
}

func principalSupportSurfaceTermItemID(blockID string, idx int, label string) string {
	base := strings.TrimSpace(blockID)
	if base == "" {
		base = "principal-support-surface-terms"
	}
	if suffix := sanitizeRequiredMechanismAnchorID(label); suffix != "" {
		return base + "-" + suffix
	}
	return fmt.Sprintf("%s-%d", base, idx+1)
}

func preEmitBlockCanCarryPrincipalSupportMember(block types.AnswerBlock) bool {
	switch block.Kind {
	case types.BlockOrderedList, types.BlockBulletList, types.BlockTable:
		return true
	default:
		return false
	}
}

func citationForPrincipalSupportMember(ob types.AnswerSupportMemberObligation) (types.Citation, bool) {
	if source := strings.TrimSpace(ob.Source); source != "" && ob.LineStart > 0 {
		return types.Citation{File: source, Line: ob.LineStart}, true
	}
	for _, location := range append([]string{ob.Location}, ob.EquivalentLocations...) {
		if cit, ok := parsePreEmitCitationLocation(location); ok {
			return cit, true
		}
	}
	return types.Citation{}, false
}

func principalSupportMemberItemLabel(ob types.AnswerSupportMemberObligation) string {
	if label := strings.TrimSpace(ob.Label); label != "" {
		return label
	}
	if len(ob.SurfaceTerms) > 0 {
		if term := strings.TrimSpace(ob.SurfaceTerms[0]); term != "" {
			return term
		}
	}
	return strings.TrimSpace(ob.Location)
}

func principalSupportMemberItemText(ob types.AnswerSupportMemberObligation) string {
	return strings.TrimSpace(ob.LocationHint())
}

func nextPrincipalSupportMemberBlockID(doc *types.AnswerDocumentV2) string {
	base := "principal-support-members"
	used := make(map[string]bool, len(doc.Blocks))
	for _, block := range doc.Blocks {
		if id := strings.TrimSpace(block.ID); id != "" {
			used[id] = true
		}
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		id := fmt.Sprintf("%s-%d", base, i)
		if !used[id] {
			return id
		}
	}
}

func nextPrincipalSupportMemberItemID(block types.AnswerBlock, ob types.AnswerSupportMemberObligation) string {
	base := strings.TrimSpace(ob.StableItemID())
	if base == "" || base == "support-" {
		base = "support-member"
	}
	used := make(map[string]bool, len(block.Items))
	for _, item := range block.Items {
		if id := strings.TrimSpace(item.ID); id != "" {
			used[id] = true
		}
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		id := fmt.Sprintf("%s-%d", base, i)
		if !used[id] {
			return id
		}
	}
}

// preCheckInactiveScopeDisclosure observes the same typed inactive-scope
// obligation as the orchestrator but does not reject. The boundary is a
// system/runtime fact, not a model-authored answer claim; when missing, the
// orchestrator appends a system-channel supplemental note after the answer.
func preCheckInactiveScopeDisclosure(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil {
		return nil
	}
	obligation := types.BuildInactiveScopeDisclosureObligationFromBus(ctxOpt[0], doc)
	if !obligation.Active() {
		return nil
	}
	if types.AnswerDocumentDisclosesInactiveScope(doc, obligation) {
		return nil
	}
	logging.Info("[emit_answer_document] inactive-scope disclosure deferred to system caveat: pending=%q reason=%s",
		strings.Join(obligation.PendingRootRels, ","), obligation.Reason)
	return nil
}

func preCheckAggregateScalarValueCoverage(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil || ctxOpt[0].Mutable == nil {
		return nil
	}
	facts := preEmitStableAggregateFacts(ctxOpt[0])
	if len(facts) == 0 {
		return nil
	}
	facts = preEmitAggregateFactsWithTypedSourceInventoryPrincipalRoster(ctxOpt[0], facts)
	if ctxOpt[0].AnalysisIR != nil {
		facts = types.NormalizeAggregateFactRolesForRequest(facts, &ctxOpt[0].AnalysisIR.RequestModel)
	}
	surface := preEmitVisibleAnswerSurface(doc)
	if strings.TrimSpace(surface) == "" {
		return nil
	}
	type missingScalar struct {
		kind  types.AnswerAggregateKind
		label string
		value string
		unit  string
		dims  []types.AnswerAggregateDimension
	}
	var missing []missingScalar
	seen := make(map[string]bool)
	for idx, fact := range facts {
		// A member_set retained from model inference is useful advisory context,
		// but its numeric Value must not reopen a hard principal-contract path
		// after the member roster itself was correctly kept soft. Count questions
		// still receive exact member-set values when the set has typed authority.
		if fact.Kind == types.AnswerAggregateMemberSet {
			var rm *types.RequestModel
			if ctxOpt[0].AnalysisIR != nil {
				rm = &ctxOpt[0].AnalysisIR.RequestModel
			}
			if !types.AnswerAggregateFactAuthorizesPrincipalContractWithSourceContext(fact, rm, types.AnswerAggregateSourceContextFromBusContext(ctxOpt[0])) {
				continue
			}
		}
		if !preEmitAggregateFactRequiresVisibleValue(ctxOpt[0], facts, idx, fact) {
			continue
		}
		if fact.Kind == types.AnswerAggregateMemberSet &&
			preEmitStructuredMemberBlockCoversFact(doc, fact) &&
			!preEmitAggregateRequestWantsCountValue(ctxOpt[0]) {
			continue
		}
		value := strings.TrimSpace(fact.Value)
		if value == "" || preEmitAggregateFactValueAppears(fact, surface) {
			continue
		}
		key := preEmitAggregateFactVisibilityKey(fact)
		if seen[key] {
			continue
		}
		seen[key] = true
		missing = append(missing, missingScalar{
			kind:  fact.Kind,
			label: strings.TrimSpace(fact.Label),
			value: value,
			unit:  strings.TrimSpace(fact.Unit),
			dims:  fact.Dimensions,
		})
	}
	if len(missing) == 0 {
		return nil
	}
	parts := make([]string, 0, len(missing))
	for _, m := range missing {
		parts = append(parts, preEmitAggregateFactExpectedShape(m.kind, m.label, m.value, m.unit, m.dims))
	}
	return []emitFixHint{{
		Field: "blocks[].text OR blocks[].items[].label/text/cells",
		ExpectedShape: "include every principal model-emitted aggregate value in the visible answer surface: " +
			strings.Join(parts, "; "),
		Reason: "the investigation already handed these scalar/count/no-hit values to the final answer as structured data; leaving them only in thinking, citations, or closure notes drops the user's requested literal or boundary.",
	}}
}

func preEmitAggregateFactRequiresVisibleValue(ctx *types.BusContext, facts []types.AnswerAggregateFact, idx int, fact types.AnswerAggregateFact) bool {
	if ctx != nil && ctx.AnalysisIR != nil &&
		types.AggregateFactConflictsWithPrincipalMemberSetCounts(facts, &ctx.AnalysisIR.RequestModel, idx) {
		return false
	}
	if preEmitAggregateFactIsNonExactOriginSupport(ctx, fact) {
		return false
	}
	role := types.NormalizeAnswerAggregateRole(fact.Role)
	switch role {
	case types.AnswerAggregateRolePrincipalAnswer:
		return true
	case types.AnswerAggregateRoleSupportingCoverage, types.AnswerAggregateRoleAuditLedger:
		return false
	}
	switch fact.Kind {
	case types.AnswerAggregateScalar:
		return true
	case types.AnswerAggregateNegativeSearch:
		return ctx != nil && ctx.Mutable != nil &&
			strings.EqualFold(strings.TrimSpace(ctx.Mutable.StableInvestigationResultKind()), "absence")
	case types.AnswerAggregateTotalCount,
		types.AnswerAggregateUniqueCount,
		types.AnswerAggregateGroupedCount,
		types.AnswerAggregateBucketCount,
		types.AnswerAggregateExcluded:
		return preEmitAggregateRequestWantsCountValue(ctx)
	default:
		return false
	}
}

func preEmitAggregateFactIsNonExactOriginSupport(ctx *types.BusContext, fact types.AnswerAggregateFact) bool {
	if ctx == nil || ctx.AnalysisIR == nil {
		return false
	}
	bindings := types.CompileAnswerClaimBindingsFromAggregateFacts(
		[]types.AnswerAggregateFact{fact},
		&ctx.AnalysisIR.RequestModel,
		&ctx.AnalysisIR.AnswerContract,
	)
	if len(bindings) == 0 {
		return false
	}
	return types.AnswerClaimBindingsHaveOnlyOriginSpecificSupport(bindings) &&
		!types.AnswerClaimBindingsRequestExactOutput(bindings)
}

func preEmitAggregateRequestWantsCountValue(ctx *types.BusContext) bool {
	if ctx == nil || ctx.AnalysisIR == nil {
		return false
	}
	rm := ctx.AnalysisIR.RequestModel
	return rm.Predicates.IsCountQuestion || rm.Predicates.IsScalarAnswer || rm.Intent == types.IntentReturnValue
}

func preEmitAggregateFactValueAppears(fact types.AnswerAggregateFact, surface string) bool {
	value := strings.TrimSpace(fact.Value)
	if value == "" || !preEmitAggregateScalarValueAppears(value, surface) {
		return false
	}
	if fact.Kind != types.AnswerAggregateNegativeSearch && fact.Kind != types.AnswerAggregateNegativeObservation {
		return true
	}
	return preEmitNegativeSearchFactDimensionsAppear(fact, surface)
}

func preEmitNegativeSearchFactDimensionsAppear(fact types.AnswerAggregateFact, surface string) bool {
	dims := preEmitAggregateDimensionMap(fact.Dimensions)
	repo := dims["repo"]
	if repo != "" && !preEmitAggregateDisplayPartAppears(repo, surface) {
		return false
	}
	query := dims["query"]
	if query == "" {
		query = dims["pattern"]
	}
	if query == "" {
		query = firstNonEmptyPreEmitDim(dims, "target", "predicate")
	}
	if query != "" && !preEmitAggregateSearchPatternAppears(query, surface) {
		return false
	}
	scope := dims["scope"]
	if scope != "" && !strings.EqualFold(scope, repo) && !preEmitAggregateDisplayPartAppears(scope, surface) {
		return false
	}
	return repo != "" || query != "" || scope != ""
}

type aggregateNegativeProofSupplementRow struct {
	kind      types.AnswerAggregateKind
	origin    string
	target    string
	query     string
	scope     string
	searched  string
	details   []aggregateNegativeProofDetail
	citation  types.Citation
	hasCite   bool
	claimForm types.ClaimForm
}

type aggregateNegativeProofDetail struct {
	name  string
	value string
}

func normalizeAggregateNegativeProofSupplement(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil || len(doc.Blocks) >= maxBlocksPerDoc {
		return 0
	}
	facts := preEmitStableAggregateFacts(ctx)
	if len(facts) == 0 {
		return 0
	}
	surface := preEmitVisibleAnswerSurface(doc)
	rows := make([]aggregateNegativeProofSupplementRow, 0)
	seen := map[string]bool{}
	for idx, fact := range facts {
		if fact.Kind != types.AnswerAggregateNegativeSearch && fact.Kind != types.AnswerAggregateNegativeObservation {
			continue
		}
		if types.AnswerAggregateHasUnverifiedNegativeObservation(fact) {
			// A model's kind/role/ref cannot authorize system-written zero
			// proof. Native scoped empty results keep their own observation
			// presentation; do not copy their authority onto a model claim.
			continue
		}
		if !preEmitNegativeAggregateFactRequiresVisibleProof(ctx, facts, idx, fact) {
			continue
		}
		if value := strings.TrimSpace(fact.Value); value != "" && value != "0" {
			continue
		}
		if preEmitNegativeAggregateFactCoveredByStructuredAbsence(doc, fact, surface) {
			continue
		}
		if preEmitAggregateFactValueAppears(fact, surface) {
			continue
		}
		row, ok := aggregateNegativeProofSupplementRowFromFact(fact)
		if !ok {
			continue
		}
		key := strings.Join([]string{string(row.kind), row.origin, row.target, row.query, row.scope}, "\x00")
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, row)
		if len(rows) >= 6 {
			break
		}
	}
	if len(rows) == 0 {
		return 0
	}
	zh := principalEnumerationPrefersZH(ctx)
	block := types.AnswerBlock{
		ID:                  uniqueAnswerBlockID(doc, "negative-proof-supplement"),
		Kind:                types.BlockCaveat,
		Title:               aggregateNegativeProofSupplementTitle(zh),
		Text:                aggregateNegativeProofSupplementText(rows, zh),
		SystemGeneratedKind: types.AnswerSystemGeneratedEvidenceSupplement,
	}
	claimForms := map[types.ClaimForm]bool{}
	for _, row := range rows {
		if row.claimForm != "" && !claimForms[row.claimForm] {
			block.ClaimUses = append(block.ClaimUses, types.RenderedClaimUse{ClaimForm: row.claimForm})
			claimForms[row.claimForm] = true
		}
		if row.hasCite {
			appendOrReuseNegativePreEmitCitation(doc, row.citation)
		}
	}
	doc.Blocks = append(doc.Blocks, block)
	return len(rows)
}

func preEmitNegativeAggregateFactCoveredByStructuredAbsence(doc *types.AnswerDocumentV2, fact types.AnswerAggregateFact, surface string) bool {
	if doc == nil || doc.ExactResolution == nil ||
		doc.ExactResolution.Status != types.AnswerExactResolutionAbsent {
		return false
	}
	if fact.Kind != types.AnswerAggregateNegativeSearch &&
		fact.Kind != types.AnswerAggregateNegativeObservation {
		return false
	}
	return preEmitNegativeAggregateFactScopeAndTargetAppear(fact, surface)
}

func preEmitNegativeAggregateFactScopeAndTargetAppear(fact types.AnswerAggregateFact, surface string) bool {
	dims := preEmitAggregateDimensionMap(fact.Dimensions)
	target := firstNonEmptyPreEmitDim(dims, "target", "query", "pattern", "predicate")
	if target == "" {
		target = strings.TrimSpace(fact.Label)
	}
	query := firstNonEmptyPreEmitDim(dims, "query", "pattern", "predicate", "target")
	scope := firstNonEmptyPreEmitDim(dims, "scope", "commit_range", "artifact_id", "trace_window", "tool_result", "source_ref")
	if scope == "" && fact.Kind == types.AnswerAggregateNegativeSearch {
		scope = firstNonEmptyPreEmitDim(dims, "repo")
	}
	seen := false
	if target != "" {
		if !preEmitAggregateSearchPatternAppears(target, surface) {
			return false
		}
		seen = true
	}
	if query != "" && query != target {
		if !preEmitAggregateSearchPatternAppears(query, surface) {
			return false
		}
		seen = true
	}
	if scope != "" {
		if !preEmitAggregateDisplayPartAppears(scope, surface) {
			return false
		}
		seen = true
	}
	return seen
}

func preEmitNegativeAggregateFactRequiresVisibleProof(ctx *types.BusContext, facts []types.AnswerAggregateFact, idx int, fact types.AnswerAggregateFact) bool {
	if ctx != nil && ctx.AnalysisIR != nil &&
		types.AggregateFactConflictsWithPrincipalMemberSetCounts(facts, &ctx.AnalysisIR.RequestModel, idx) {
		return false
	}
	if types.NormalizeAnswerAggregateRole(fact.Role) == types.AnswerAggregateRolePrincipalAnswer {
		return true
	}
	if fact.Kind == types.AnswerAggregateNegativeSearch && ctx != nil && ctx.Mutable != nil &&
		strings.EqualFold(strings.TrimSpace(ctx.Mutable.StableInvestigationResultKind()), "absence") {
		return true
	}
	if ctx != nil && ctx.AnalysisIR != nil {
		contract := types.CompileAnswerIntentContract(ctx.AnalysisIR.RequestModel, &ctx.AnalysisIR.AnswerContract)
		return contract.HasOutput(types.AnswerRequestedOutputAbsence)
	}
	return false
}

func aggregateNegativeProofSupplementRowFromFact(fact types.AnswerAggregateFact) (aggregateNegativeProofSupplementRow, bool) {
	dims := preEmitAggregateDimensionMap(fact.Dimensions)
	row := aggregateNegativeProofSupplementRow{
		kind:     fact.Kind,
		origin:   firstNonEmptyPreEmitDim(dims, "origin", "evidence_origin", "source_ref"),
		target:   firstNonEmptyPreEmitDim(dims, "target", "query", "pattern", "predicate"),
		query:    firstNonEmptyPreEmitDim(dims, "query", "pattern", "predicate", "target"),
		scope:    firstNonEmptyPreEmitDim(dims, "scope", "commit_range", "artifact_id", "trace_window", "tool_result", "source_ref"),
		searched: firstNonEmptyPreEmitDim(dims, "searched_at", "time"),
		details:  aggregateNegativeProofDetails(dims),
	}
	if row.target == "" && strings.TrimSpace(fact.Label) != "" {
		row.target = strings.TrimSpace(fact.Label)
	}
	if row.query == "" {
		row.query = row.target
	}
	if row.scope == "" {
		return aggregateNegativeProofSupplementRow{}, false
	}
	switch fact.Kind {
	case types.AnswerAggregateNegativeSearch:
		repo := firstNonEmptyPreEmitDim(dims, "repo")
		if repo != "" && row.origin == "" {
			row.origin = repo
		}
		if row.query == "" {
			return aggregateNegativeProofSupplementRow{}, false
		}
		row.claimForm = types.ClaimAbsenceFact
		row.citation = types.Citation{
			File:            row.scope,
			Scope:           types.ScopeNegative,
			NegativePattern: row.query,
		}
		row.hasCite = strings.TrimSpace(row.citation.File) != "" && strings.TrimSpace(row.citation.NegativePattern) != ""
	case types.AnswerAggregateNegativeObservation:
		if row.origin == "" || row.target == "" {
			return aggregateNegativeProofSupplementRow{}, false
		}
		row.claimForm = types.ClaimExternalObservation
	default:
		return aggregateNegativeProofSupplementRow{}, false
	}
	if row.searched == "" {
		row.searched = "current_investigation"
	}
	return row, true
}

func aggregateNegativeProofDetails(dims map[string]string) []aggregateNegativeProofDetail {
	if len(dims) == 0 {
		return nil
	}
	names := []string{
		"window_count",
		"window_size",
		"unmatched",
		"order",
		"window_path",
		"diff_path",
		"path",
		"source_ref",
		"tool_result",
		"payload_ref",
		"row_set_ref",
	}
	out := make([]aggregateNegativeProofDetail, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		value := strings.TrimSpace(dims[name])
		if value == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, aggregateNegativeProofDetail{name: name, value: value})
	}
	return out
}

func firstNonEmptyPreEmitDim(dims map[string]string, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(dims[name]); value != "" {
			return value
		}
	}
	return ""
}

func aggregateNegativeProofSupplementTitle(zh bool) string {
	if zh {
		return "系统按已验证证据补充未命中范围"
	}
	return "System-verified no-hit scope supplement"
}

func aggregateNegativeProofSupplementText(rows []aggregateNegativeProofSupplementRow, zh bool) string {
	var b strings.Builder
	if zh {
		b.WriteString("以下内容来自已验收的结构化零结果证据，仅补充上方回答未显示的检索/观察范围，不替换模型回答：\n")
	} else {
		b.WriteString("The following lines come from accepted structured zero-result evidence and only supplement no-hit scopes not already visible above; they do not replace the model answer:\n")
	}
	for _, row := range rows {
		if zh {
			if row.kind == types.AnswerAggregateNegativeSearch {
				fmt.Fprintf(&b, "- 仓库/范围 `%s` 中检索 `%s`：0 个匹配（%s）%s。\n",
					row.scope, row.query, row.searched, aggregateNegativeProofDetailSuffix(row.details, zh))
			} else {
				fmt.Fprintf(&b, "- `%s` 在 `%s` 中观察 `%s`：0 个匹配（%s）%s。\n",
					aggregateNegativeProofOriginLabel(row.origin, zh), row.scope, row.target, row.searched, aggregateNegativeProofDetailSuffix(row.details, zh))
			}
			continue
		}
		if row.kind == types.AnswerAggregateNegativeSearch {
			fmt.Fprintf(&b, "- Search `%s` in `%s`: 0 matches (%s)%s.\n", row.query, row.scope, row.searched, aggregateNegativeProofDetailSuffix(row.details, zh))
		} else {
			fmt.Fprintf(&b, "- `%s` observed `%s` in `%s`: 0 matches (%s)%s.\n",
				aggregateNegativeProofOriginLabel(row.origin, zh), row.target, row.scope, row.searched, aggregateNegativeProofDetailSuffix(row.details, zh))
		}
	}
	return strings.TrimSpace(b.String())
}

func aggregateNegativeProofDetailSuffix(details []aggregateNegativeProofDetail, zh bool) string {
	if len(details) == 0 {
		return ""
	}
	parts := make([]string, 0, len(details))
	for _, detail := range details {
		if strings.TrimSpace(detail.name) == "" || strings.TrimSpace(detail.value) == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%s", aggregateNegativeProofDetailLabel(detail.name, zh), detail.value))
	}
	if len(parts) == 0 {
		return ""
	}
	if zh {
		return "；范围细节：" + strings.Join(parts, "，")
	}
	return "; scope details: " + strings.Join(parts, ", ")
}

func aggregateNegativeProofDetailLabel(name string, zh bool) string {
	name = strings.TrimSpace(name)
	if !zh {
		switch name {
		case "window_count", "window_size":
			return "window"
		case "unmatched":
			return "unmatched"
		case "order":
			return "order"
		case "window_path":
			return "history path"
		case "diff_path":
			return "diff path"
		case "path":
			return "path"
		case "source_ref":
			return "source"
		case "tool_result":
			return "tool result"
		case "payload_ref":
			return "payload"
		case "row_set_ref":
			return "row set"
		default:
			return name
		}
	}
	switch name {
	case "window_count", "window_size":
		return "检索窗口"
	case "unmatched":
		return "未命中项"
	case "order":
		return "顺序"
	case "window_path":
		return "历史路径"
	case "diff_path":
		return "diff 路径"
	case "path":
		return "路径"
	case "source_ref":
		return "来源"
	case "tool_result":
		return "工具结果"
	case "payload_ref":
		return "载荷"
	case "row_set_ref":
		return "行集"
	default:
		return name
	}
}

func aggregateNegativeProofOriginLabel(origin string, zh bool) string {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		if zh {
			return "外部观察"
		}
		return "observation"
	}
	switch types.AnswerEvidenceOrigin(origin) {
	case types.AnswerEvidenceOriginVCSMetadata:
		if zh {
			return "版本历史"
		}
		return "VCS history"
	case types.AnswerEvidenceOriginVCSDiff:
		if zh {
			return "版本差异"
		}
		return "VCS diff"
	case types.AnswerEvidenceOriginRuntimeArtifact:
		if zh {
			return "运行时附件"
		}
		return "runtime artifact"
	case types.AnswerEvidenceOriginCommandMeasurement:
		if zh {
			return "命令输出"
		}
		return "command output"
	case types.AnswerEvidenceOriginCrossRepoIndex:
		if zh {
			return "多仓索引"
		}
		return "cross-repo index"
	case types.AnswerEvidenceOriginExternalDocument:
		if zh {
			return "外部文档"
		}
		return "external document"
	case types.AnswerEvidenceOriginWebPage:
		if zh {
			return "网页"
		}
		return "web page"
	case types.AnswerEvidenceOriginMCPResource:
		if zh {
			return "MCP 资源"
		}
		return "MCP resource"
	case types.AnswerEvidenceOriginConnectorResource:
		if zh {
			return "连接器资源"
		}
		return "connector resource"
	}
	return origin
}

func appendOrReuseNegativePreEmitCitation(doc *types.AnswerDocumentV2, cit types.Citation) int {
	if doc == nil || cit.Scope != types.ScopeNegative || strings.TrimSpace(cit.NegativePattern) == "" {
		return -1
	}
	file := preEmitNormalizePath(cit.File)
	pattern := strings.TrimSpace(cit.NegativePattern)
	for i, existing := range doc.Citations {
		if existing.Scope == types.ScopeNegative &&
			preEmitNormalizePath(existing.File) == file &&
			strings.TrimSpace(existing.NegativePattern) == pattern {
			return i
		}
	}
	doc.Citations = append(doc.Citations, cit)
	return len(doc.Citations) - 1
}

func preEmitAggregateSearchPatternAppears(pattern, surface string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return true
	}
	if preEmitAggregateDisplayPartAppears(pattern, surface) {
		return true
	}
	for _, token := range strings.FieldsFunc(pattern, func(r rune) bool {
		switch r {
		case '|', ',', '，', ';', '；', '/', '\\', '(', ')', '[', ']', '{', '}', '^', '$', '*', '+', '?':
			return true
		default:
			return unicode.IsSpace(r)
		}
	}) {
		token = strings.TrimSpace(token)
		if len([]rune(token)) < 3 {
			continue
		}
		if preEmitAggregateDisplayPartAppears(token, surface) {
			return true
		}
	}
	return false
}

func preEmitAggregateDimensionMap(dims []types.AnswerAggregateDimension) map[string]string {
	out := make(map[string]string, len(dims))
	for _, dim := range dims {
		name := strings.ToLower(strings.TrimSpace(dim.Name))
		value := strings.TrimSpace(dim.Value)
		if name == "" || value == "" || out[name] != "" {
			continue
		}
		out[name] = value
	}
	return out
}

func preEmitAggregateFactVisibilityKey(fact types.AnswerAggregateFact) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(strings.TrimSpace(string(fact.Kind))))
	b.WriteByte('\x00')
	b.WriteString(strings.ToLower(strings.TrimSpace(fact.Label)))
	b.WriteByte('\x00')
	b.WriteString(strings.ToLower(strings.TrimSpace(fact.Value)))
	b.WriteByte('\x00')
	b.WriteString(strings.ToLower(preEmitAggregateDimensionSummary(fact.Dimensions)))
	return b.String()
}

func preEmitAggregateFactExpectedShape(kind types.AnswerAggregateKind, label, value, unit string, dims []types.AnswerAggregateDimension) string {
	parts := []string{fmt.Sprintf("kind=%q", string(kind)), fmt.Sprintf("value=%q", value)}
	if label != "" {
		parts = append(parts, fmt.Sprintf("label=%q", label))
	}
	if unit != "" {
		parts = append(parts, fmt.Sprintf("unit=%q", unit))
	}
	if dimText := preEmitAggregateDimensionSummary(dims); dimText != "" {
		parts = append(parts, "dimensions=["+dimText+"]")
	}
	return strings.Join(parts, " ")
}

func preEmitAggregateDimensionSummary(dims []types.AnswerAggregateDimension) string {
	if len(dims) == 0 {
		return ""
	}
	parts := make([]string, 0, len(dims))
	for _, dim := range dims {
		name := strings.TrimSpace(dim.Name)
		value := strings.TrimSpace(dim.Value)
		if name == "" || value == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%q", name, value))
	}
	return strings.Join(parts, ", ")
}

func preCheckAggregateMemberSetCoverage(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil || ctxOpt[0].Mutable == nil {
		return nil
	}
	ctx := ctxOpt[0]
	if answerDocumentRuntimeObservationOnly(ctx) {
		return nil
	}
	facts := preEmitStableAggregateFacts(ctx)
	if len(facts) == 0 {
		return nil
	}
	forceHard := preEmitAggregateMemberSetCoverageHardGate(ctxOpt...)
	// This checker emits a complete-principal-roster repair recipe. Keep that
	// contract evidence-authorized even when its eventual gate would be soft;
	// retained model inference is rendered once in the advisory prompt lane and
	// must not acquire a second, contradictory "preserve every member" voice.
	structuredPrincipalCarrierRequired := forceHard && sourceInventoryPrincipalAnswerIsModelOwned(ctx)
	principalRefs := preEmitAuthoritativePrincipalAggregateMemberSetFactRefs(ctx, facts)
	// The finalizer receives source-inventory rows from the admitted typed row
	// registry, after exact declaration coordinates have collapsed overlapping
	// explorer aliases. The hard checker must consume that same registry. Reading
	// raw merged member_sets here creates two simultaneous authorities: a correct
	// typed prompt roster and a stale/wrong retry roster. This replacement is
	// limited to the precise structured source-inventory lane; ordinary and
	// relation member sets keep their existing model-owned contracts.
	if structuredPrincipalCarrierRequired {
		if typedRefs := preEmitTypedSourceInventoryPrincipalMemberSetFactRefs(ctx, facts); len(typedRefs) > 0 {
			principalRefs = typedRefs
		}
	}
	if len(principalRefs) == 0 {
		return nil
	}
	// Source-inventory principal rows have a typed, row-shaped contract. The
	// finalizer prompt tells the model to render those rows as items/cells, and
	// the deterministic post-emit reviewer consumes the same carrier. Do not
	// let free-form block text satisfy this hard gate: doing so makes pre-emit
	// accept a document that the next typed reviewer must reject, and turns a
	// presentation-carrier gap into a misleading "weak evidence" caveat.
	//
	// This branch reads only RequestModel + aggregate facts + structured answer
	// item identity fields. Narrative/advisory member sets retain the legacy
	// soft visible-surface behavior below.
	selectionFamilies := preEmitPrincipalSelectionFamiliesByFactIndex(ctx)
	surface := preEmitVisibleAnswerSurface(doc)
	if strings.TrimSpace(surface) == "" {
		return nil
	}
	var roster []preEmitMemberSetRosterEntry
	missingTotal := 0
	seen := make(map[string]bool)
	for _, ref := range principalRefs {
		fact := ref.Fact
		if preEmitAggregateMemberSetIsScalarCountSupport(ctx, fact) {
			continue
		}
		factMissing := false
		selectionFamily := strings.TrimSpace(selectionFamilies[ref.Index])
		factRoster := make([]preEmitMemberSetRosterEntry, 0, len(fact.Members))
		for memberIdx, member := range fact.Members {
			candidates := preEmitAggregateMemberDisplayCandidates(member)
			if len(candidates) == 0 {
				continue
			}
			present := false
			if structuredPrincipalCarrierRequired {
				present = preEmitAggregateMemberAppearsInStructuredPrincipalIdentity(fact, memberIdx, member, doc)
			} else {
				present = preEmitAggregateMemberAppearsInDocument(member, doc, surface) ||
					preEmitAggregateMemberAppearsInDocumentWithCategory(fact, member, doc) ||
					preEmitAggregateMemberIndexedSupportRefAppearsInDocument(fact, memberIdx, member, doc) ||
					preEmitAggregateMemberIndexedSourceInventorySurfaceAppearsInDocument(ctx, fact, memberIdx, doc) ||
					preEmitAggregateMemberIndexedSupportSurfaceAppearsInDocument(fact, memberIdx, member, doc)
			}
			if !present {
				key := strings.ToLower(candidates[0])
				if seen[key] {
					continue
				}
				seen[key] = true
				factMissing = true
				missingTotal++
			}
			factRoster = append(factRoster, preEmitMemberSetRosterEntry{
				label:           strings.TrimSpace(fact.Label),
				selectionFamily: selectionFamily,
				member:          candidates[0],
				present:         present,
			})
		}
		// XGAP-FIX ② (§29.104.8): the hint carries the FULL obligation
		// roster of every violating fact — not just the missing diff — so
		// the model can see that already-present rows and missing rows
		// coexist and that ADDING (never replacing) satisfies everything.
		if factMissing {
			roster = append(roster, factRoster...)
		}
	}
	if missingTotal == 0 {
		return nil
	}
	parts := make([]string, 0, len(roster))
	if len(roster) <= preEmitMemberSetObligationRosterCap {
		for _, m := range roster {
			mark := "✗ MISSING"
			if m.present {
				mark = "✓ present"
			}
			if m.selectionFamily != "" {
				parts = append(parts, fmt.Sprintf("[%s] selection_family=%q display_group=%q member=%q", mark, m.selectionFamily, m.label, m.member))
			} else if m.label != "" {
				parts = append(parts, fmt.Sprintf("[%s] set_label=%q member=%q", mark, m.label, m.member))
			} else {
				parts = append(parts, fmt.Sprintf("[%s] member=%q", mark, m.member))
			}
		}
	} else {
		// Oversized roster: keep the prompt bounded — list every missing
		// member (capped, honest omission note) plus a present-count
		// summary instead of the full per-member roster.
		presentTotal := 0
		for _, m := range roster {
			if m.present {
				presentTotal++
				continue
			}
			if len(parts) < preEmitMemberSetObligationRosterCap {
				if m.selectionFamily != "" {
					parts = append(parts, fmt.Sprintf("[✗ MISSING] selection_family=%q display_group=%q member=%q", m.selectionFamily, m.label, m.member))
				} else if m.label != "" {
					parts = append(parts, fmt.Sprintf("[✗ MISSING] set_label=%q member=%q", m.label, m.member))
				} else {
					parts = append(parts, fmt.Sprintf("[✗ MISSING] member=%q", m.member))
				}
			}
		}
		if missingTotal > len(parts) {
			parts = append(parts, fmt.Sprintf("... %d more omitted missing member(s)", missingTotal-len(parts)))
		}
		if presentTotal > 0 {
			parts = append(parts, fmt.Sprintf("plus %d member(s) already present (✓) — keep them unchanged", presentTotal))
		}
	}
	field := "blocks[].items[].label/text/cells OR blocks[].text"
	expectedPrefix := "include every model-emitted principal member_set member in the visible answer. "
	if structuredPrincipalCarrierRequired {
		field = "blocks[].surface_role/facet_ids/claim_uses + blocks[].items[].label/cells/citation_ref"
		expectedPrefix = preEmitStructuredPrincipalMemberRepairRecipe() +
			preEmitStructuredPrincipalMarkdownRepairTargets(doc, roster)
	}
	return []emitFixHint{{
		Field: field,
		ExpectedShape: expectedPrefix +
			"ADD each ✗ MISSING row verbatim (copy the member string character-for-character as a new item/row); " +
			"do NOT replace, reword, or renumber the ✓ present rows — presence is judged by verbatim match, so editing a present row breaks it. " +
			"Obligation roster: " + strings.Join(parts, "; "),
		Reason:               "the investigation handed off this complete principal member set as structured data; finalization must preserve those model-authored members even when the request family was routed as architecture, scalar, relation, or generic prose.",
		ForceHard:            forceHard,
		SameCauseFingerprint: preEmitMemberSetMissingFingerprint(roster),
	}}
}

// preEmitTypedSourceInventoryPrincipalMemberSetFactRefs converts the exact
// answer-facing row registry into the legacy member-set coverage shape. It is
// an adapter, not a second compiler: membership, family, source coordinate and
// display identity all come from preEmitSourceInventoryTypedPrincipalSets,
// which is also used by row-id, citation and extraneous-row validation.
// Duplicate views of one declaration coordinate collapse here so a model alias
// cannot regain authority merely because it survived in a raw merged fact.
func preEmitTypedSourceInventoryPrincipalMemberSetFactRefs(ctx *types.BusContext, facts []types.AnswerAggregateFact) []types.AnswerAggregateFactRef {
	if ctx == nil || ctx.AnalysisIR == nil {
		return nil
	}
	plan := answerSurfacePlan(ctx)
	if plan == nil {
		return nil
	}
	sets := types.CompileEnumerationDisplaySets(&ctx.AnalysisIR.RequestModel, plan)
	principalSets := sets[:0]
	for _, set := range sets {
		if set.FactIndex < 0 || set.FactIndex >= len(plan.StableAggregateFacts) {
			continue
		}
		if types.EnumerationDisplaySetAuthorizesPrincipalContractWithSourceContext(
			&ctx.AnalysisIR.RequestModel,
			plan.StableAggregateFacts[set.FactIndex],
			set,
			types.AnswerAggregateSourceContextFromBusContext(ctx),
		) {
			principalSets = append(principalSets, set)
		}
	}
	authority := BuildSourceInventoryAnswerPreEmitAuthority(ctx, facts)
	if !authority.View.PrincipalAuthority || len(authority.View.PrincipalRows) == 0 {
		return nil
	}
	sets = types.CanonicalizeSourceInventoryPrincipalEnumerationSets(principalSets, authority.View.PrincipalRows)
	if len(sets) == 0 {
		return nil
	}
	type factRows struct {
		factIndex       int
		label           string
		selectionFamily string
		members         []string
		refs            []string
		rowIDs          []string
	}
	groups := make([]factRows, 0, len(sets))
	groupByLabel := map[string]int{}
	seen := map[string]bool{}
	for _, set := range sets {
		for _, row := range set.Rows {
			identity := preEmitSourceInventoryRowAliasIdentityKey(row)
			if identity == "" {
				identity = principalEnumerationRowIdentityKey(row)
			}
			if identity == "" || seen[identity] {
				continue
			}
			member := strings.TrimSpace(row.Member)
			if member == "" {
				member = strings.TrimSpace(row.DisplayLabel)
			}
			if member == "" {
				continue
			}
			seen[identity] = true
			label := strings.TrimSpace(row.SetLabel)
			if label == "" || label == "source inventory principal rows" {
				label = strings.TrimSpace(set.SelectionFamily)
			}
			if label == "" {
				label = strings.TrimSpace(set.Label)
			}
			selectionFamily := strings.TrimSpace(set.SelectionFamily)
			key := strings.ToLower(selectionFamily) + "\x00" + strings.ToLower(label)
			idx, ok := groupByLabel[key]
			if !ok {
				idx = len(groups)
				groupByLabel[key] = idx
				groups = append(groups, factRows{
					factIndex:       set.FactIndex,
					label:           label,
					selectionFamily: selectionFamily,
				})
			}
			groups[idx].members = append(groups[idx].members, member)
			location := strings.TrimSpace(row.Location)
			if location == "" && strings.TrimSpace(row.Source) != "" && row.LineStart > 0 {
				location = preEmitCitationLocationKey(types.Citation{File: row.Source, Line: row.LineStart, LineEnd: row.LineEnd})
			}
			if location != "" {
				groups[idx].refs = append(groups[idx].refs, member+" @ "+location)
			} else {
				groups[idx].refs = append(groups[idx].refs, "")
			}
			groups[idx].rowIDs = append(groups[idx].rowIDs, preEmitTypedSourceInventoryRowIDNotePrefix+strings.TrimSpace(row.RowID))
		}
	}
	out := make([]types.AnswerAggregateFactRef, 0, len(groups))
	for _, group := range groups {
		if len(group.members) == 0 {
			continue
		}
		out = append(out, types.AnswerAggregateFactRef{
			// Preserve the originating fact index so the existing selection-family
			// map stays aligned with this canonical projection. Synthetic ordinal
			// indices can accidentally borrow another bucket's family.
			Index: group.factIndex,
			Fact: types.AnswerAggregateFact{
				Kind:        types.AnswerAggregateMemberSet,
				Label:       group.label,
				Value:       strconv.Itoa(len(group.members)),
				Role:        types.AnswerAggregateRolePrincipalAnswer,
				Provenance:  types.SourceInventoryPrincipalRowSetAggregateProvenance,
				Members:     group.members,
				SupportRefs: group.refs,
				MemberNotes: group.rowIDs,
			},
		})
	}
	return out
}

const preEmitTypedSourceInventoryRowIDNotePrefix = "typed_source_inventory_row_id:"

// preEmitAggregateFactsWithTypedSourceInventoryPrincipalRoster replaces only
// the principal member-set roster axis with the exact answer-facing typed
// projection. Scalar facts, relation evidence, supporting coverage and audit
// facts remain untouched. Count/cardinality validators use this view so they
// cannot reintroduce a stale 4/11 model count after completeness has correctly
// selected a 2/8 typed roster.
func preEmitAggregateFactsWithTypedSourceInventoryPrincipalRoster(
	ctx *types.BusContext,
	facts []types.AnswerAggregateFact,
) []types.AnswerAggregateFact {
	if ctx == nil || ctx.AnalysisIR == nil ||
		!preEmitAggregateMemberSetCoverageHardGate(ctx) ||
		!sourceInventoryPrincipalAnswerIsModelOwned(ctx) {
		return facts
	}
	typedRefs := preEmitTypedSourceInventoryPrincipalMemberSetFactRefs(ctx, facts)
	if len(typedRefs) == 0 {
		return facts
	}
	rm := &ctx.AnalysisIR.RequestModel
	out := make([]types.AnswerAggregateFact, 0, len(facts)+len(typedRefs))
	for _, fact := range facts {
		if fact.Kind == types.AnswerAggregateMemberSet &&
			types.AnswerAggregateFactRoleForRequest(fact, rm) == types.AnswerAggregateRolePrincipalAnswer {
			continue
		}
		out = append(out, fact)
	}
	for _, ref := range typedRefs {
		out = append(out, ref.Fact)
	}
	return out
}

// preEmitStructuredPrincipalMarkdownRepairTargets turns an already-visible
// authored Markdown table into an exact patch target when the typed
// source-inventory contract requires renderer-visible structured rows. The
// table classifier and first-column identity matcher are the same precise
// structural signals used by the coverage gate; no request or answer prose
// classifier participates. This is repair guidance only: the model still
// chooses and emits the replacement block.
func preEmitStructuredPrincipalMarkdownRepairTargets(doc *types.AnswerDocumentV2, roster []preEmitMemberSetRosterEntry) string {
	if doc == nil || len(roster) == 0 {
		return ""
	}
	type target struct {
		id      string
		visible int
	}
	var targets []target
	for _, block := range doc.Blocks {
		id := strings.TrimSpace(block.ID)
		if id == "" || block.Kind != types.BlockTable || block.SurfaceRole != types.SurfacePrincipal ||
			!principalEnumerationBlockHasEnumerationFacet(block) ||
			!types.AnswerTextLooksLikeMarkdownTable(block.Text) {
			continue
		}
		visible := 0
		for _, row := range roster {
			if row.present || strings.TrimSpace(row.member) == "" {
				continue
			}
			if preEmitMarkdownTablePrimaryAxisContainsAggregateMember(block, row.member) {
				visible++
			}
		}
		if visible > 0 {
			targets = append(targets, target{id: id, visible: visible})
		}
	}
	if len(targets) == 0 {
		return ""
	}
	parts := make([]string, 0, len(targets))
	for _, target := range targets {
		parts = append(parts, fmt.Sprintf("%q (%d visible obligation row(s))", target.id, target.visible))
	}
	return "Existing authored Markdown table carrier(s) already render obligation identities on their visible first-column axis: " +
		strings.Join(parts, ", ") + ". On a patch retry, use replace_blocks for those existing block ids and convert each one into the same single visible structured table; do not use add_blocks to create a second copy of that roster. A replace_blocks entry is the FULL replacement, not a field merge: preserve the previous id/title and every unrelated typed field, copy the authored headers into columns[], copy every authored row into one items[].cells[]/label row with its exact source_inventory_row_id and row-local fields, and clear the complete Markdown table from text. Hidden citation sidecars cannot satisfy this typed row contract. "
}

// preEmitStructuredPrincipalMemberRepairRecipe describes every schema field
// that participates in the source-inventory row contract before the bounded
// obligation roster. It is repair context only: the validator continues to
// decide coverage from typed document fields and never parses this prose.
func preEmitStructuredPrincipalMemberRepairRecipe() string {
	return fmt.Sprintf(
		"apply this exact structured source-inventory row recipe: "+
			"(1) use a section/ordered_list/bullet_list/table carrying block with surface_role=%q; "+
			"(2) keep the contract's enumeration metadata: facet_ids includes %q and claim_uses contains a contract-allowed claim_form; "+
			"(3) when source_inventory_row_id is present, expose its exact roster member in item.label or one exact cells[] value; table column order is presentation, so a category-first row may keep the member in its dedicated member/symbol cell. Without an exact row id, item.label (or cells[0] when label is omitted) remains the conservative identity selector; item.text never selects row identity; "+
			"(4) roster set_label is the row's visible aggregate/category value; when the principal table carries bucket_label, copy it to a separate structured value with a matching column while keeping the exact member visible in label or cells. selection_family remains the exact typed membership boundary, while display_group/set_label is presentation only and cannot add exclusions, subtract rows, or change the typed count — if they conflict, preserve the roster and rewrite the display wording yourself; never replace the exact member value with a group label and never discard the group while repairing identity; "+
			"(5) when rows expose one exact surface_family and this block is deliberately family-specific, copy it to blocks[].source_inventory_family; omit that field for a global/mixed-family block and never infer it from title/prose; "+
			"(6) when the handoff provides row-local support/citation, set that item's citation_ref to the same member's compatible citation and never borrow another row's citation; "+
			"(7) ADD means add item rows inside the chosen carrier, not necessarily add_blocks; repair an existing carrier in place when it already renders the roster. ",
		types.SurfacePrincipal,
		types.FacetEnumerationItem,
	)
}

// preEmitAggregateMemberAppearsInStructuredPrincipalIdentity checks only the
// identity-bearing fields of model-authored principal rows. Item explanatory
// text and block prose are deliberately excluded: they are not schema-stable
// member identities and must not drive a hard source-inventory gate.
func preEmitAggregateMemberAppearsInStructuredPrincipalIdentity(fact types.AnswerAggregateFact, memberIdx int, member string, doc *types.AnswerDocumentV2) bool {
	if doc == nil {
		return false
	}
	blocks := make([]types.AnswerBlock, 0, len(doc.Blocks))
	for _, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal ||
			!types.AnswerBlockKindRendersStructuredItems(block.Kind) ||
			len(block.Items) == 0 {
			continue
		}
		blocks = append(blocks, block)
	}
	if len(blocks) == 0 {
		return false
	}
	// The typed adapter carries the exact row id in an audit-only positional
	// note. Prefer that identity over presentation aliases. A Markdown-text
	// table still needs byte-for-byte visible sidecar parity; a rendered
	// structured table exposes its items directly.
	if memberIdx >= 0 && memberIdx < len(fact.MemberNotes) {
		note := strings.TrimSpace(fact.MemberNotes[memberIdx])
		rowID := strings.TrimPrefix(note, preEmitTypedSourceInventoryRowIDNotePrefix)
		if rowID != "" && rowID != note {
			for _, block := range blocks {
				for _, item := range block.Items {
					if strings.TrimSpace(item.SourceInventoryRowID) != rowID {
						continue
					}
					if block.Kind == types.BlockTable && types.AnswerTextLooksLikeMarkdownTable(block.Text) &&
						!preEmitMarkdownTableHasExactStructuredSidecarRow(block.Text, item) {
						continue
					}
					return true
				}
			}
			// Equivalent typed views may assign different stable row IDs to the
			// same admitted family+location. Let the exact structured member and
			// coordinate fallback below decide; the independent row-id gate still
			// rejects an actually invalid selector.
		}
	}

	// Prefer the block carrying the aggregate's typed label when one exists.
	// This prevents an identically named type/function/constant in a sibling
	// category from borrowing the other category's row. A single-set answer or
	// a table without a category title falls back to all principal row blocks.
	var labelled []types.AnswerBlock
	if label := strings.TrimSpace(fact.Label); label != "" {
		for _, block := range blocks {
			if preEmitAggregateLabelAppearsInSurface(label, block.Title+"\n"+block.ID) ||
				preEmitAggregateDisplayPartAppears(label, block.Title+"\n"+block.ID) {
				labelled = append(labelled, block)
			}
		}
	}
	if len(labelled) > 0 {
		blocks = labelled
	}
	for _, block := range blocks {
		// A model-authored Markdown table renders block.Text and treats Items as
		// hidden typed sidecars. Its visible column order is presentation: a
		// category/bucket may legitimately precede the member column. When one
		// sidecar carries an exact source_inventory_row_id, names this aggregate
		// member in its structured identity, and its complete Cells tuple is
		// byte-for-byte present as one visible Markdown row, count that row as
		// visible coverage. The separate row-id gate validates the id against the
		// typed registry, so an invented id or swapped member still fails loud.
		// This is structural row parity, not a scan of request or answer prose.
		if block.Kind == types.BlockTable && types.AnswerTextLooksLikeMarkdownTable(block.Text) {
			for _, item := range block.Items {
				if strings.TrimSpace(item.SourceInventoryRowID) == "" ||
					!preEmitStructuredSidecarMatchesAggregateMember(fact, memberIdx, member, item) ||
					!preEmitMarkdownTableHasExactStructuredSidecarRow(block.Text, item) {
					continue
				}
				return true
			}
		}
		memberVisibleOnMarkdownPrimaryAxis := types.AnswerBlockRendersStructuredItems(block) ||
			preEmitMarkdownTablePrimaryAxisContainsAggregateMember(block, member)
		if !memberVisibleOnMarkdownPrimaryAxis {
			continue
		}
		for _, item := range block.Items {
			identity := strings.TrimSpace(item.Label)
			if identity == "" && len(item.Cells) > 0 {
				identity = strings.TrimSpace(item.Cells[0])
			}
			if identity != "" && preEmitAggregateMemberAppearsInText(member, identity) {
				return true
			}
		}
	}
	return false
}

// preEmitStructuredSidecarMatchesAggregateMember binds a renderer-hidden
// Markdown sidecar to one exact typed aggregate member. The member identity
// must occupy the sidecar's schema-defined identity field (Label, or Cells[0]
// for a cells-only row). When the aggregate carries an index-aligned source
// location, that exact location must also occur in the structured row. This
// prevents duplicate labels in different files/lines from borrowing one
// another while still allowing presentation columns such as category/bucket
// to precede the member in the visible Markdown table.
func preEmitStructuredSidecarMatchesAggregateMember(fact types.AnswerAggregateFact, memberIdx int, member string, item types.AnswerBlockItem) bool {
	identity := strings.TrimSpace(item.Label)
	if identity == "" && len(item.Cells) > 0 {
		identity = strings.TrimSpace(item.Cells[0])
	}
	if identity == "" || !preEmitAggregateMemberAppearsInText(member, identity) {
		return false
	}

	_, location, hasLocation := types.ParseAnswerSupportRefMemberLocation(member)
	if !hasLocation && memberIdx >= 0 && memberIdx < len(fact.SupportRefs) {
		_, location, hasLocation = types.ParseAnswerSupportRefMemberLocation(fact.SupportRefs[memberIdx])
	}
	if !hasLocation || strings.TrimSpace(location.File) == "" || location.LineStart <= 0 {
		return true
	}
	for _, cell := range item.Cells {
		candidate, ok := types.ParseAnswerSourceLocationSurface(strings.TrimSpace(cell))
		if !ok {
			continue
		}
		if preEmitPathMatches(candidate.File, location.File) &&
			candidate.LineStart == location.LineStart &&
			candidate.LineEnd == location.LineEnd {
			return true
		}
	}
	return false
}

func preEmitMarkdownTableHasExactStructuredSidecarRow(markdown string, item types.AnswerBlockItem) bool {
	if len(item.Cells) == 0 {
		return false
	}
	for _, cells := range principalEnumerationMarkdownTableRows(markdown) {
		if len(cells) != len(item.Cells) {
			continue
		}
		equal := true
		for i := range cells {
			if strings.TrimSpace(cells[i]) != strings.TrimSpace(item.Cells[i]) {
				equal = false
				break
			}
		}
		if equal {
			return true
		}
	}
	return false
}

// preCheckSourceInventoryExtraneousPrincipalItems is the non-mutating twin of
// the legacy source-inventory row pruner. The complete typed row set may reject
// a structured principal item that belongs only to supporting coverage, but it
// must never delete that item behind the model's back. Matching is restricted
// to structured labels/cells/citations and exact typed rows; free-form answer
// prose is not a control signal.
func preCheckSourceInventoryExtraneousPrincipalItems(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil ||
		!sourceInventoryPrincipalAnswerIsModelOwned(ctxOpt[0]) {
		return nil
	}
	ctx := ctxOpt[0]
	// Use the same admitted typed row registry that drives row-id validation
	// and deterministic citation binding. Recompiling the raw surface plan here
	// creates a second authority domain: completeness can require a
	// prompt-visible alias while this gate judges only a sibling synthetic row.
	sets := preEmitSourceInventoryTypedPrincipalSets(ctx)
	if len(sets) == 0 {
		// Legacy typed handoffs may carry the synthetic principal-row fact
		// without the newer SourceInventoryObservation carrier. Preserve that
		// closed roster as a compatibility authority; supporting member sets
		// still cannot widen it.
		if plan := answerSurfacePlan(ctx); plan != nil {
			sets = types.CompileEnumerationDisplaySets(&ctx.AnalysisIR.RequestModel, plan)
		}
	}
	if len(sets) == 0 {
		return nil
	}
	var hints []emitFixHint
	for blockIdx, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal || len(block.Items) == 0 ||
			!principalEnumerationBlockCanCarryRows(block) ||
			preEmitSystemEnumerationRowSupplementBlock(block) {
			continue
		}
		rows, strict, allowedFamilies, invalidFamily := preEmitSourceInventoryHardRowsForBlock(block, sets)
		if invalidFamily {
			hints = append(hints, emitFixHint{
				Field:         fmt.Sprintf("blocks[%d].source_inventory_family", blockIdx),
				ExpectedShape: sourceInventoryFamilyRepairExpectedShape(allowedFamilies),
				Reason:        "source_inventory_family is a structured partition key; block titles and prose are presentation only and cannot repair or replace it.",
				ForceHard:     true,
			})
			continue
		}
		if !strict || len(rows) == 0 {
			continue
		}
		comparisonMatrix := preEmitSourceInventoryComparisonMatrixAllowsDimensionRows(ctx, block)
		var extra []string
		for _, item := range block.Items {
			if principalEnumerationItemCoversAnySourceInventoryScopedRow(item, doc, rows) {
				continue
			}
			// A matching typed member with a wrong/missing citation is an
			// identity-binding defect, not an extraneous member. Calling it
			// extraneous produces an impossible ADD/REMOVE contract when the
			// completeness gate correctly requires the same row. Keep the row and
			// ask only for its exact typed selector.
			if identityRows := preEmitSourceInventoryIdentityRows(item, rows); len(identityRows) > 0 {
				continue
			}
			// Compound source inventories may have an accepted grounded
			// principal bucket outside the coarse parser role that produced
			// the synthetic source-inventory roster. That sibling authority
			// is precise and must not be rejected; supporting coverage remains
			// unable to widen this hard gate.
			if !principalEnumerationItemConflictsWithTypedSourceInventoryCoordinate(item, doc, rows) &&
				principalEnumerationItemBackedByAcceptedPrincipalMemberSetMember(ctx, item) {
				continue
			}
			// A typed per-member comparison table has two orthogonal axes:
			// principal entities and comparison dimensions. The closed source
			// roster governs the entity axis, but labels such as lifecycle,
			// output shape, or timing are legitimate dimension rows rather than
			// extra source members. This exemption requires both the typed table
			// demand and the compiled comparison output; it never scans request,
			// title, item prose, or final-answer text. Completeness and exact-row
			// binding still validate every real principal member elsewhere.
			if comparisonMatrix {
				continue
			}
			label := strings.TrimSpace(item.Label)
			if label == "" {
				label = strings.TrimSpace(strings.Join(item.Cells, " | "))
			}
			if label != "" {
				extra = append(extra, label)
			}
		}
		if len(extra) == 0 {
			continue
		}
		hints = append(hints, emitFixHint{
			Field:         fmt.Sprintf("blocks[%d].items", blockIdx),
			ExpectedShape: "remove or move out of the principal inventory carrier these item(s), because they are not in the complete typed principal row set: " + strings.Join(extra, ", "),
			Reason:        "the item(s) are supported context or a different declaration family. The system will not silently prune model-authored rows; re-emit the corrected principal carrier yourself.",
			ForceHard:     true,
		})
	}
	return hints
}

func sourceInventoryFamilyRepairExpectedShape(allowedFamilies []string) string {
	return "copy one exact typed surface_family value from Principal Enumeration Rows, or omit source_inventory_family for a global/mixed-family block; allowed values: " +
		strings.Join(allowedFamilies, ", ") +
		". On a patch retry, do not send source_inventory_family through block_field_edits_v1 unless the current schema publishes that exact branch. Otherwise use replace_blocks with the complete previous id/kind/title/text/columns/items/diagram/facet_ids/claim_uses/surface_role payload and change or omit only source_inventory_family; replace_blocks is not a field merge"
}

// preEmitSourceInventoryComparisonMatrixAllowsDimensionRows separates the
// entity and dimension axes of a typed comparison matrix. HasPerMemberTable by
// itself also describes ordinary inventory tables, while comparison output by
// itself may be prose-led; requiring both prevents either signal from silently
// weakening the complete source-member roster. Both inputs are closed schema
// fields. Free-form request/model/answer text is intentionally absent.
func preEmitSourceInventoryComparisonMatrixAllowsDimensionRows(ctx *types.BusContext, block types.AnswerBlock) bool {
	if ctx == nil || ctx.AnalysisIR == nil || block.Kind != types.BlockTable ||
		!ctx.AnalysisIR.RequestModel.Predicates.HasPerMemberTable {
		return false
	}
	contract := types.CompileAnswerIntentContract(
		ctx.AnalysisIR.RequestModel,
		&ctx.AnalysisIR.AnswerContract,
	)
	return contract.HasOutput(types.AnswerRequestedOutputComparison)
}

// preCheckSourceInventoryExactRowBinding is the precise hard lane for a known
// source-inventory member whose citation/row-id points elsewhere. It is kept
// separate from the extraneous-row checker so the same typed member can never
// yield both a content removal instruction and an identity-binding repair.
func preCheckSourceInventoryExactRowBinding(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil ||
		!sourceInventoryPrincipalAnswerIsModelOwned(ctxOpt[0]) {
		return nil
	}
	ctx := ctxOpt[0]
	sets := preEmitSourceInventoryTypedPrincipalSets(ctx)
	if len(sets) == 0 {
		if plan := answerSurfacePlan(ctx); plan != nil {
			sets = types.CompileEnumerationDisplaySets(&ctx.AnalysisIR.RequestModel, plan)
		}
	}
	if len(sets) == 0 {
		return nil
	}
	var hints []emitFixHint
	for blockIdx, block := range doc.Blocks {
		if block.SurfaceRole != types.SurfacePrincipal || len(block.Items) == 0 ||
			!principalEnumerationBlockCanCarryRows(block) ||
			preEmitSystemEnumerationRowSupplementBlock(block) {
			continue
		}
		rows, strict, _, invalidFamily := preEmitSourceInventoryHardRowsForBlock(block, sets)
		if invalidFamily || !strict || len(rows) == 0 {
			continue
		}
		for itemIdx, item := range block.Items {
			if principalEnumerationItemCoversAnySourceInventoryScopedRow(item, doc, rows) {
				continue
			}
			identityRows := preEmitSourceInventoryIdentityRows(item, rows)
			if len(identityRows) == 0 {
				continue
			}
			hints = append(hints, preEmitSourceInventoryIdentityBindingHint(blockIdx, itemIdx, identityRows))
		}
	}
	return hints
}

// preEmitSourceInventoryIdentityRows returns typed rows named by the item's
// structured identity fields while deliberately ignoring citation_ref. It is
// used only to distinguish "known row, wrong binding" from "not in roster";
// free-form block/item prose is not an authority input.
func preEmitSourceInventoryIdentityRows(item types.AnswerBlockItem, rows []types.EnumerationDisplayRow) []types.EnumerationDisplayRow {
	var out []types.EnumerationDisplayRow
	seen := map[string]bool{}
	for _, row := range rows {
		// Location alone cannot turn an unknown name into a known typed row.
		// This helper distinguishes "right member, wrong binding" from a truly
		// extraneous member, so the structured primary identity must match first.
		if !principalEnumerationItemStructuredIdentityMatchesRow(item, row) {
			continue
		}
		key := preEmitSourceInventoryRowAliasIdentityKey(row)
		if key == "" {
			key = principalEnumerationRowIdentityKey(row)
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, row)
	}
	return out
}

func preEmitSourceInventoryIdentityBindingHint(blockIdx, itemIdx int, rows []types.EnumerationDisplayRow) emitFixHint {
	choices := make([]string, 0, len(rows))
	for _, row := range rows {
		parts := make([]string, 0, 2)
		if id := strings.TrimSpace(row.RowID); id != "" {
			parts = append(parts, "source_inventory_row_id="+strconv.Quote(id))
		}
		if location := strings.TrimSpace(row.Location); location != "" {
			parts = append(parts, "citation="+strconv.Quote(location))
		}
		if len(parts) > 0 {
			choices = append(choices, strings.Join(parts, " "))
		}
	}
	expected := "keep this existing item and bind it to its matching typed Principal Enumeration Row"
	if len(choices) > 0 {
		expected += ": " + strings.Join(choices, " OR ")
	}
	hint := sourceInventoryRowIDHardHint(
		blockIdx,
		itemIdx,
		expected,
		"the structured member identity exists in this block's complete typed family, but its row selector or citation does not identify that row; only the binding needs correction.",
	)
	hint.Field = fmt.Sprintf("blocks[%d].items[%d].source_inventory_row_id/citation_ref", blockIdx, itemIdx)
	return hint
}

// preEmitSourceInventoryHardRowsForBlock is the only family-partition input
// used by the shipping extraneous-row hard gate. A block may either carry an
// exact source_inventory_family copied from typed row-local SurfaceTerms, or
// omit it and be checked only against the global synthetic source-inventory
// roster. Block title/id/text and item prose never select a family.
func preEmitSourceInventoryHardRowsForBlock(
	block types.AnswerBlock,
	sets []types.EnumerationDisplaySet,
) (rows []types.EnumerationDisplayRow, strict bool, allowedFamilies []string, invalidFamily bool) {
	wantFamily := types.SourceInventorySurfaceTermKey(block.SourceInventoryFamily)
	allowed := map[string]bool{}
	seenRows := map[string]bool{}
	appendRow := func(row types.EnumerationDisplayRow) {
		key := preEmitSourceInventoryRowAliasIdentityKey(row)
		if key == "" {
			key = principalEnumerationRowIdentityKey(row)
		}
		if key == "" || seenRows[key] {
			return
		}
		seenRows[key] = true
		rows = append(rows, row)
	}
	for _, set := range sets {
		for _, row := range set.Rows {
			families := types.SourceInventorySurfaceFamilyKeys(row.SurfaceTerms)
			for _, family := range families {
				family = types.SourceInventorySurfaceTermKey(family)
				if family == "" {
					continue
				}
				allowed[family] = true
				if wantFamily != "" && family == wantFamily {
					appendRow(row)
				}
			}
		}
	}
	for family := range allowed {
		allowedFamilies = append(allowedFamilies, family)
	}
	sort.Strings(allowedFamilies)
	if wantFamily != "" {
		if len(rows) == 0 {
			return nil, false, allowedFamilies, true
		}
		return rows, true, allowedFamilies, false
	}

	// With no explicit family carrier, keep the hard check global over the same
	// admitted typed registry used by completeness, row-id validation, and
	// citation binding. Admission has already required either a canonical
	// source-inventory row identity or an exact grounded evidence identity at
	// that source coordinate. Restricting this lane to the synthetic roster
	// alone creates two authority domains: completeness may require an admitted
	// decorated/sibling row while the extraneous checker rejects that exact row.
	// Supporting aggregates still cannot widen the universe because they never
	// enter this principal registry, and model labels/titles remain non-inputs.
	for _, set := range sets {
		for _, row := range set.Rows {
			appendRow(row)
		}
	}
	return rows, len(rows) > 0, allowedFamilies, false
}

// preEmitSourceInventoryBindingRowsForBlock selects the typed identity domain
// used only by row-id validation and deterministic citation binding. An
// explicit family remains closed to that exact partition. A family-less mixed
// carrier may bind any row that was safely admitted to the typed registry,
// including evidence-grounded sibling partitions. This does not widen the
// extraneous-row authority: preEmitSourceInventoryHardRowsForBlock remains the
// sole input to that content gate and keeps its global synthetic roster.
func preEmitSourceInventoryBindingRowsForBlock(
	block types.AnswerBlock,
	sets []types.EnumerationDisplaySet,
) (rows []types.EnumerationDisplayRow, invalidFamily bool) {
	if types.SourceInventorySurfaceTermKey(block.SourceInventoryFamily) != "" {
		rows, _, _, invalidFamily = preEmitSourceInventoryHardRowsForBlock(block, sets)
		return rows, invalidFamily
	}
	seen := map[string]bool{}
	for _, set := range sets {
		for _, row := range set.Rows {
			key := preEmitSourceInventoryRowAliasIdentityKey(row)
			if key == "" {
				key = principalEnumerationRowIdentityKey(row)
			}
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			rows = append(rows, row)
		}
	}
	return rows, false
}

// preEmitMemberSetObligationRosterCap bounds the ✓/✗ obligation roster in
// the member-set coverage hint. Most principal member sets are well under
// this; beyond it the hint falls back to missing-only listing plus a
// present-count summary so one hint cannot flood the retry prompt.
const preEmitMemberSetObligationRosterCap = 40

// preEmitMemberSetRosterEntry is one ✓/✗ obligation roster row of the
// member-set coverage hint (XGAP-FIX ②).
type preEmitMemberSetRosterEntry struct {
	label           string
	selectionFamily string
	member          string
	present         bool
}

func preEmitPrincipalSelectionFamiliesByFactIndex(ctx *types.BusContext) map[int]string {
	out := map[int]string{}
	ambiguous := map[int]bool{}
	if ctx == nil || ctx.AnalysisIR == nil {
		return out
	}
	plan := answerSurfacePlan(ctx)
	if plan == nil {
		return out
	}
	// Compile only the retained investigation facts here. The broader typed
	// row registry also contains a synthetic canonical roster whose local
	// FactIndex starts at zero; mixing that independent index space with the
	// investigation plan would make family authority traversal-order dependent.
	for _, set := range types.CompileEnumerationDisplaySets(&ctx.AnalysisIR.RequestModel, plan) {
		family := strings.TrimSpace(set.SelectionFamily)
		if set.FactIndex < 0 || family == "" || ambiguous[set.FactIndex] {
			continue
		}
		if existing := out[set.FactIndex]; existing != "" && !strings.EqualFold(existing, family) {
			delete(out, set.FactIndex)
			ambiguous[set.FactIndex] = true
			continue
		}
		out[set.FactIndex] = family
	}
	return out
}

// preEmitMemberSetMissingFingerprint hashes the MISSING obligation identity
// for the F8-T4 same-cause breaker (XGAP-FIX ②, §29.104.8). Inputs are ONLY
// the sorted (label, member) pairs still missing from the document — values
// the model controls by making progress. Deliberately excluded: retry
// counters, escalation text, hint wording, and patch-target block ids — all
// values the reject handler itself varies per round (the 2026-07-02
// blockerKey self-churn lesson: a fingerprint the handler mutates never
// accumulates and the breaker goes dead).
func preEmitMemberSetMissingFingerprint(roster []preEmitMemberSetRosterEntry) string {
	keys := make([]string, 0, len(roster))
	for _, m := range roster {
		if m.present {
			continue
		}
		group := strings.TrimSpace(m.selectionFamily)
		if group == "" {
			group = strings.TrimSpace(m.label)
		}
		keys = append(keys, strings.ToLower(group)+"\x00"+strings.ToLower(strings.TrimSpace(m.member)))
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	sum := sha256.Sum256([]byte(strings.Join(keys, "\x1f")))
	return hex.EncodeToString(sum[:8])
}

func preCheckSourceInventoryCandidateUniverseCoverage(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil || ctxOpt[0].Mutable == nil {
		return nil
	}
	ctx := ctxOpt[0]
	if answerDocumentRuntimeObservationOnly(ctx) {
		return nil
	}
	if ctx.AnalysisIR == nil || !types.RequiresExhaustiveEnumerationMemberSetHandoff(ctx.AnalysisIR.RequestModel) {
		return nil
	}
	view := types.BuildAnswerSemanticViewForBusContext(ctx)
	if view == nil || view.Family != types.QFEnumeration || !view.NeedsEnumerationSlate() {
		return nil
	}
	facts := preEmitStableAggregateFacts(ctx)
	authority := BuildSourceInventoryAnswerPreEmitAuthority(ctx, facts, doc)
	gap := authority.BestUniverseGap
	if !gap.Blocking {
		return nil
	}
	if preEmitDocumentHasExplicitCaveat(doc) {
		return nil
	}
	surface := preEmitVisibleAnswerSurface(doc)
	locationStrict := strings.HasPrefix(gap.Scope, "duplicate_location:") || strings.HasPrefix(gap.Scope, "surface_family:")
	var missing []string
	for _, member := range gap.Missing {
		if locationStrict && preEmitSourceInventoryUniverseMemberLocationAppearsInDocument(member, surface) {
			continue
		}
		if !locationStrict && preEmitSourceInventoryUniverseMemberAppearsInDocument(member, doc, surface) {
			continue
		}
		name := strings.TrimSpace(member.Name)
		if name == "" {
			name = strings.TrimSpace(member.Key)
		}
		if name == "" {
			name = strings.TrimSpace(member.File)
		}
		if name != "" {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if len(missing) > SourceInventoryCandidateUniverseSummaryLimit {
		missing = append(missing[:SourceInventoryCandidateUniverseSummaryLimit], fmt.Sprintf("... %d more omitted candidate(s)", len(gap.Missing)-SourceInventoryCandidateUniverseSummaryLimit))
	}
	return []emitFixHint{{
		Field:         "aggregate_facts.member_set/excluded OR blocks[].kind=caveat",
		ExpectedShape: "preserve the exact candidate-universe contract before presenting a complete enumeration: " + gap.Summary(SourceInventoryCandidateUniverseSummaryLimit),
		Reason:        "structured navigation observed an exact candidate universe, but the accepted investigation handoff did not cover or exclude every observed candidate. The system will not add those candidates to the answer; the model must either include verified principal members, explicitly exclude non-answer candidates, or disclose the remaining scope boundary in a caveat.",
	}}
}

func preEmitSourceInventoryUniverseMemberLocationAppearsInDocument(member types.SourceInventoryObservationMember, surface string) bool {
	for _, raw := range []string{member.SupportRef, member.File} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if loc, ok := types.ParseAnswerSourceLocationSurface(raw); ok {
			if preEmitTextContainsLoose(surface, preEmitSourceInventoryLocationSurface(loc)) {
				return true
			}
		}
		if _, loc, ok := types.ParseAnswerSupportRefMemberLocation(raw); ok {
			if preEmitTextContainsLoose(surface, preEmitSourceInventoryLocationSurface(loc)) {
				return true
			}
		}
	}
	if member.File == "" || member.Line <= 0 {
		return false
	}
	loc := types.AnswerSourceLocationSurface{File: member.File, LineStart: member.Line}
	return preEmitTextContainsLoose(surface, preEmitSourceInventoryLocationSurface(loc))
}

func preEmitSourceInventoryLocationSurface(loc types.AnswerSourceLocationSurface) string {
	file := strings.Trim(strings.ReplaceAll(strings.TrimSpace(loc.File), `\`, `/`), "/")
	if file == "" || loc.LineStart <= 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d", file, loc.LineStart)
}

func preEmitSourceInventoryUniverseMemberAppearsInDocument(member types.SourceInventoryObservationMember, doc *types.AnswerDocumentV2, surface string) bool {
	for _, candidate := range sourceInventoryUniverseMemberVisibleCandidates(member) {
		if preEmitAggregateMemberAppearsInDocument(candidate, doc, surface) {
			return true
		}
	}
	return false
}

func sourceInventoryUniverseMemberVisibleCandidates(member types.SourceInventoryObservationMember) []string {
	var out []string
	for _, raw := range []string{member.Name, member.Key, member.SupportRef, member.File} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		out = append(out, raw)
		if label, _, ok := types.ParseAnswerSupportRefMemberLocation(raw); ok && strings.TrimSpace(label) != "" {
			out = append(out, label)
		}
		normalizedPath := strings.Trim(strings.ReplaceAll(raw, `\`, `/`), "/")
		if normalizedPath != "" && strings.Contains(normalizedPath, "/") {
			out = append(out, path.Base(normalizedPath))
		}
	}
	return dedupPreEmitStringCandidates(out)
}

func preEmitDocumentHasExplicitCaveat(doc *types.AnswerDocumentV2) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		if block.Kind == types.BlockCaveat && strings.TrimSpace(types.AnswerBlockVisibleSurface(block)) != "" {
			return true
		}
	}
	for _, caveat := range doc.Caveats {
		if strings.TrimSpace(caveat) != "" {
			return true
		}
	}
	return false
}

func preEmitStableAggregateFacts(ctx *types.BusContext) []types.AnswerAggregateFact {
	if ctx == nil {
		return nil
	}
	if plan := answerSurfacePlan(ctx); plan != nil {
		return plan.StableAggregateFacts
	}
	if ctx.Mutable == nil {
		return nil
	}
	return ctx.Mutable.StableInvestigationAggregateFacts()
}

func preEmitAggregateMemberSetIsScalarCountSupport(ctx *types.BusContext, fact types.AnswerAggregateFact) bool {
	if ctx == nil || ctx.AnalysisIR == nil {
		return false
	}
	rm := ctx.AnalysisIR.RequestModel
	return types.AggregateMemberSetIsScalarCountSupport(&rm, fact)
}

// F8-T4 audit (2026-07-03): the member-set hard lane keeps its
// same-turn reject (precise signal — model-authored typed
// fact.Members verbatim presence under typed request predicates).
// Repeat-reject bounding audit result: within one finalize dispatch,
// repeated identical member-set rejects are bounded by the dispatch's
// tool-iteration budget (each reject consumes a loop iteration) and,
// across dispatches, by the finalize retry round caps; the model also
// has typed escape lanes (scalar-count support facts, indexed
// support-ref / source-inventory surfaces, category rendering, and
// excluded members). The completion side additionally has
// DowngradeLanePrincipalMemberSetHandoff. A same-cause
// blockID+missing-member-hash N-strike breaker was deliberately NOT
// added in this batch because a bound exists; if eval shows budget
// burn on identical rejects, mirror the F7 empty-blocks breaker
// (fingerprint must exclude values the reject handler itself mutates
// per round — 2026-07-02 blockerKey self-churn lesson).
// Status update (XGAP-FIX ②, §29.104.8, 2026-07-15): that breaker now
// EXISTS — memberSetCoverageRejectBreakerSignal in
// internal/agent/answer_document_evaluator.go, fed by the
// preEmitMemberSetMissingFingerprint repair metadata minted on this
// reject path (witness 20260715-202022.323-89609 was the budget-burn
// run this note anticipated).
func preEmitAggregateMemberSetCoverageHardGate(ctxOpt ...*types.BusContext) bool {
	if len(ctxOpt) == 0 || ctxOpt[0] == nil || ctxOpt[0].AnalysisIR == nil {
		return true
	}
	ctx := ctxOpt[0]
	rm := ctx.AnalysisIR.RequestModel
	if principalEnumerationNarrativeHistorySupplementSuppressed(rm) {
		return false
	}
	if ctx.Mutable != nil {
		facts := preEmitStableAggregateFacts(ctx)
		if preEmitHasExplicitPrincipalMemberSetForRequest(ctx, facts) {
			return true
		}
		if types.HasPrincipalOriginSpecificMemberSetForRequest(&rm, facts) {
			return true
		}
		// A request shape cannot promote an already-retained illustrative model
		// set into a hard contract. If principal facts exist but none has typed
		// authority, their coverage remains advisory.
		if len(preEmitPrincipalAggregateMemberSetFactRefs(ctx, facts)) > 0 {
			return false
		}
	}
	return types.RequiresExhaustiveEnumerationMemberSetHandoff(rm) ||
		types.RequiresRelationMemberSetHandoff(rm)
}

func preEmitHasExplicitPrincipalMemberSetForRequest(ctx *types.BusContext, facts []types.AnswerAggregateFact) bool {
	if len(facts) == 0 {
		return false
	}
	refs := preEmitAuthoritativePrincipalAggregateMemberSetFactRefs(ctx, facts)
	for _, ref := range refs {
		if types.NormalizeAnswerAggregateRole(ref.Fact.Role) == types.AnswerAggregateRolePrincipalAnswer {
			return true
		}
	}
	return false
}

func preEmitPrincipalAggregateMemberSetFactRefs(ctx *types.BusContext, facts []types.AnswerAggregateFact) []types.AnswerAggregateFactRef {
	facts = normalizeAggregateFactsForTypedExclusion(ctx, facts)
	facts = types.PruneAggregateMemberSetsByStructuredExclusions(facts)
	if ctx == nil || ctx.AnalysisIR == nil {
		return types.PrincipalAggregateMemberSetFactRefs(facts)
	}
	return types.PrincipalAggregateMemberSetFactRefsForRequest(facts, &ctx.AnalysisIR.RequestModel)
}

func preEmitAuthoritativePrincipalAggregateMemberSetFactRefs(ctx *types.BusContext, facts []types.AnswerAggregateFact) []types.AnswerAggregateFactRef {
	source := types.AnswerAggregateSourceContextFromBusContext(ctx)
	refs := preEmitPrincipalAggregateMemberSetFactRefs(ctx, facts)
	if len(refs) == 0 {
		return nil
	}
	var rm *types.RequestModel
	sets := map[int]types.EnumerationDisplaySet{}
	if ctx != nil && ctx.AnalysisIR != nil {
		rm = &ctx.AnalysisIR.RequestModel
		if plan := answerSurfacePlan(ctx); plan != nil {
			for _, set := range types.CompileEnumerationDisplaySets(rm, plan) {
				sets[set.FactIndex] = set
			}
		}
	}
	out := make([]types.AnswerAggregateFactRef, 0, len(refs))
	for _, ref := range refs {
		if types.AnswerAggregateFactAuthorizesPrincipalContractWithSourceContext(ref.Fact, rm, source) ||
			types.EnumerationDisplaySetAuthorizesPrincipalContractWithSourceContext(rm, ref.Fact, sets[ref.Index], source) {
			out = append(out, ref)
		}
	}
	return out
}

func preEmitPrincipalRelationMemberSetFactRefs(ctx *types.BusContext, facts []types.AnswerAggregateFact) []types.AnswerAggregateFactRef {
	facts = normalizeAggregateFactsForTypedExclusion(ctx, facts)
	facts = types.PruneAggregateMemberSetsByStructuredExclusions(facts)
	if ctx == nil || ctx.AnalysisIR == nil {
		return types.PrincipalRelationMemberSetFactRefs(facts)
	}
	return types.PrincipalRelationMemberSetFactRefsForRequest(facts, &ctx.AnalysisIR.RequestModel)
}

func preCheckAggregateCardinalityConsistency(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil || ctxOpt[0].Mutable == nil {
		return nil
	}
	ctx := ctxOpt[0]
	if answerDocumentRuntimeObservationOnly(ctx) {
		return nil
	}
	facts := preEmitAggregateFactsWithTypedSourceInventoryPrincipalRoster(ctx, preEmitStableAggregateFacts(ctx))
	refs := preEmitAggregateCardinalityFactRefs(ctx, facts)
	if len(refs) == 0 {
		return nil
	}
	type mismatch struct {
		label    string
		expected int
		got      int
		blockID  string
	}
	var mismatches []mismatch
	for _, ref := range refs {
		fact := ref.Fact
		expected := len(fact.Members)
		if expected == 0 {
			continue
		}
		if declared, ok := preEmitParseAggregateFactCount(fact.Value); ok && declared != expected {
			mismatches = append(mismatches, mismatch{
				label:    strings.TrimSpace(fact.Label),
				expected: expected,
				got:      declared,
				blockID:  fmt.Sprintf("aggregate_facts[%d].value", ref.Index),
			})
			continue
		}
		for _, claim := range preEmitAggregateScopedCountClaims(doc, fact, ref.MemberBindingMin, ref.ScalarBlockBinding, refs) {
			if claim.value == expected {
				continue
			}
			mismatches = append(mismatches, mismatch{
				label:    strings.TrimSpace(fact.Label),
				expected: expected,
				got:      claim.value,
				blockID:  claim.blockID,
			})
		}
	}
	if len(mismatches) == 0 {
		return nil
	}
	parts := make([]string, 0, len(mismatches))
	seen := map[string]bool{}
	for _, m := range mismatches {
		key := fmt.Sprintf("%s\x00%d\x00%d\x00%s", strings.ToLower(m.label), m.expected, m.got, m.blockID)
		if seen[key] {
			continue
		}
		seen[key] = true
		label := m.label
		if label == "" {
			label = "principal member_set"
		}
		parts = append(parts, fmt.Sprintf("label=%q expected_count=%d visible_count=%d surface=%s", label, m.expected, m.got, m.blockID))
		if len(parts) >= 8 {
			break
		}
	}
	return []emitFixHint{{
		Field: "blocks[].text/count claims",
		ExpectedShape: "make every visible count claim for a model-emitted aggregate member list equal the aggregate cardinality: " +
			strings.Join(parts, "; "),
		Reason: "aggregate_facts carries the authoritative model-authored member cardinality; final text may display it, but visible prose/table count parsing is advisory and should not override an otherwise grounded answer.",
	}}
}

type preEmitAggregateCardinalityRef struct {
	Index            int
	Fact             types.AnswerAggregateFact
	MemberBindingMin int
	// ScalarBlockBinding is true only when the typed request and aggregate
	// fact jointly declare that a scalar answer is this member set's count.
	// A scalar block is otherwise an independent literal/value surface and
	// must not be captured merely because one principal member set exists.
	ScalarBlockBinding bool
}

func preEmitAggregateCardinalityFactRefs(ctx *types.BusContext, facts []types.AnswerAggregateFact) []preEmitAggregateCardinalityRef {
	if len(facts) == 0 {
		return nil
	}
	principalRefs := preEmitPrincipalAggregateMemberSetFactRefs(ctx, facts)
	out := make([]preEmitAggregateCardinalityRef, 0, len(principalRefs))
	principalByIndex := make(map[int]bool, len(principalRefs))
	uniquePrincipalSet := len(principalRefs) == 1
	implicitScalarBinding := preEmitImplicitMemberCountBindingUnambiguous(facts)
	for _, ref := range principalRefs {
		principalByIndex[ref.Index] = true
		min := 0
		if uniquePrincipalSet {
			min = 1
		}
		scalarBlockBinding := false
		if ctx != nil && ctx.AnalysisIR != nil {
			rm := ctx.AnalysisIR.RequestModel
			scalarBlockBinding = implicitScalarBinding && types.AggregateMemberSetIsScalarCountSupport(&rm, ref.Fact)
		}
		out = append(out, preEmitAggregateCardinalityRef{
			Index:              ref.Index,
			Fact:               ref.Fact,
			MemberBindingMin:   min,
			ScalarBlockBinding: scalarBlockBinding,
		})
	}
	if ctx == nil || ctx.AnalysisIR == nil {
		return out
	}
	rm := ctx.AnalysisIR.RequestModel
	for idx, fact := range facts {
		if principalByIndex[idx] || !types.AggregateMemberSetIsScalarCountSupport(&rm, fact) {
			continue
		}
		out = append(out, preEmitAggregateCardinalityRef{
			Index:              idx,
			Fact:               fact,
			MemberBindingMin:   0,
			ScalarBlockBinding: implicitScalarBinding,
		})
	}
	for _, ref := range types.PrincipalAggregateMemberSetFactRefs(facts) {
		if principalByIndex[ref.Index] || !preEmitNarrativeAggregateCountCanBindByMembers(ref.Fact) {
			continue
		}
		min := 2
		if len(ref.Fact.Members) < min {
			min = len(ref.Fact.Members)
		}
		out = append(out, preEmitAggregateCardinalityRef{
			Index:            ref.Index,
			Fact:             ref.Fact,
			MemberBindingMin: min,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func preEmitNarrativeAggregateCountCanBindByMembers(fact types.AnswerAggregateFact) bool {
	switch fact.Kind {
	case types.AnswerAggregateGroupedCount, types.AnswerAggregateBucketCount:
	default:
		return false
	}
	if len(fact.Members) == 0 {
		return false
	}
	for _, member := range fact.Members {
		member = strings.TrimSpace(member)
		if member == "" {
			return false
		}
		if _, ok := types.ParseAnswerFilePathSurface(member); ok {
			continue
		}
		if _, ok := types.ParseAnswerSourceLocationSurface(member); ok {
			continue
		}
		return true
	}
	return false
}

func preCheckRelationMemberSetAnswerShape(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || len(ctxOpt) == 0 || ctxOpt[0] == nil || ctxOpt[0].Mutable == nil {
		return nil
	}
	ctx := ctxOpt[0]
	refs := preEmitPrincipalRelationShapeMemberSetFactRefs(ctx, preEmitStableAggregateFacts(ctx))
	if len(refs) == 0 {
		return nil
	}
	var missing []string
	for _, ref := range refs {
		fact := ref.Fact
		if preEmitStructuredMemberBlockCoversFact(doc, fact) {
			continue
		}
		label := strings.TrimSpace(fact.Label)
		if label == "" {
			label = fmt.Sprintf("aggregate_facts[%d]", ref.Index)
		}
		missing = append(missing, fmt.Sprintf("label=%q members=%d", label, len(fact.Members)))
	}
	if len(missing) == 0 {
		return nil
	}
	return []emitFixHint{{
		Field: "blocks[].items[]",
		ExpectedShape: "render every principal relation member_set as direct structured rows before mechanism explanation: " +
			strings.Join(missing, "; "),
		Reason: "relation lookups ask for qualifying members plus proof; a mechanism-only paragraph or compressed prose can hide members and recreate the original off-topic architecture answer.",
	}}
}

func preEmitPrincipalRelationShapeMemberSetFactRefs(ctx *types.BusContext, facts []types.AnswerAggregateFact) []types.AnswerAggregateFactRef {
	if len(facts) == 0 {
		return nil
	}
	// Typed-only boundary: set-valued relation requests may use plain member
	// labels, while relation-surface aggregate members carry their own structural
	// relation shape. Do not inspect aggregate labels, raw requests, or prose.
	if ctx != nil && ctx.AnalysisIR != nil && types.RequiresRelationMemberSetHandoff(ctx.AnalysisIR.RequestModel) {
		return preEmitAuthoritativePrincipalAggregateMemberSetFactRefs(ctx, facts)
	}
	refs := preEmitPrincipalRelationMemberSetFactRefs(ctx, facts)
	if len(refs) == 0 {
		return nil
	}
	var rm *types.RequestModel
	if ctx != nil && ctx.AnalysisIR != nil {
		rm = &ctx.AnalysisIR.RequestModel
	}
	out := refs[:0]
	for _, ref := range refs {
		if types.AnswerAggregateFactAuthorizesPrincipalContractWithSourceContext(ref.Fact, rm, types.AnswerAggregateSourceContextFromBusContext(ctx)) {
			out = append(out, ref)
		}
	}
	return out
}

type preEmitAggregateCountClaim struct {
	value   int
	blockID string
}

func preEmitParseAggregateFactCount(value string) (int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func preEmitAggregateScopedCountClaims(doc *types.AnswerDocumentV2, fact types.AnswerAggregateFact, memberBindingMin int, scalarBlockBinding bool, refs []preEmitAggregateCardinalityRef) []preEmitAggregateCountClaim {
	if doc == nil {
		return nil
	}
	expected := len(fact.Members)
	if expected == 0 {
		return nil
	}
	// Once a structured principal carrier already covers the complete member
	// set, individual member mentions no longer identify an aggregate-count
	// claim. Their nearby numbers commonly describe member-local facts (for
	// example a two-level inheritance chain, one file, or three retries).
	// Keep checking statements that explicitly name the aggregate label, but
	// do not turn those local details into noisy cardinality advice.
	if preEmitStructuredMemberBlockCoversFact(doc, fact) {
		memberBindingMin = 0
	}
	var out []preEmitAggregateCountClaim
	for _, block := range doc.Blocks {
		if preEmitSystemMissingMemberSupplementBlock(block) {
			continue
		}
		surface := strings.TrimSpace(block.Title + "\n" + block.Text)
		if surface == "" {
			continue
		}
		for _, scopedSurface := range preEmitAggregateCountClaimSurfaces(block, surface, fact, memberBindingMin, scalarBlockBinding, refs) {
			for _, value := range preEmitScopedCountValues(scopedSurface, expected) {
				out = append(out, preEmitAggregateCountClaim{
					value:   value,
					blockID: preEmitBlockCountSurfaceID(block),
				})
			}
		}
	}
	return out
}

func preEmitSystemMissingMemberSupplementBlock(block types.AnswerBlock) bool {
	return block.SystemGeneratedKind == types.AnswerSystemGeneratedPrincipalEnumerationMissing
}

func preEmitSystemEnumerationRowSupplementBlock(block types.AnswerBlock) bool {
	return block.SystemGeneratedKind.IsPrincipalEnumerationSupplement()
}

func preEmitBlockBindsToAggregateCount(block types.AnswerBlock, surface string, fact types.AnswerAggregateFact, memberBindingMin int, scalarBlockBinding bool) bool {
	if preEmitAggregateDisplayPartAppears(strings.TrimSpace(fact.Label), surface) {
		return true
	}
	if memberBindingMin > 0 {
		matched := 0
		for _, member := range fact.Members {
			if preEmitAggregateMemberAppearsInText(member, surface) {
				matched++
				if matched >= memberBindingMin {
					return true
				}
			}
		}
	}
	switch block.Kind {
	case types.BlockScalar:
		return scalarBlockBinding
	default:
		return false
	}
}

func preEmitAggregateCountClaimSurfaces(block types.AnswerBlock, surface string, fact types.AnswerAggregateFact, memberBindingMin int, scalarBlockBinding bool, refs []preEmitAggregateCardinalityRef) []string {
	var out []string
	for _, segment := range preEmitAggregateCountLocalSegments(surface) {
		if preEmitAggregateCountSegmentMentionsMultipleAggregateLabels(segment, fact, refs) {
			continue
		}
		if preEmitBlockBindsToAggregateCount(block, segment, fact, memberBindingMin, scalarBlockBinding) {
			out = append(out, segment)
		}
	}
	return out
}

func preEmitAggregateCountSegmentMentionsMultipleAggregateLabels(surface string, fact types.AnswerAggregateFact, refs []preEmitAggregateCardinalityRef) bool {
	if strings.TrimSpace(fact.Label) == "" || !preEmitAggregateDisplayPartAppears(fact.Label, surface) {
		return false
	}
	matched := 0
	for _, ref := range refs {
		label := strings.TrimSpace(ref.Fact.Label)
		if label == "" {
			continue
		}
		if preEmitAggregateDisplayPartAppears(label, surface) {
			matched++
			if matched > 1 {
				return true
			}
		}
	}
	return false
}

func preEmitAggregateCountLocalSegments(surface string) []string {
	surface = strings.TrimSpace(surface)
	if surface == "" {
		return nil
	}
	parts := strings.FieldsFunc(surface, func(r rune) bool {
		switch r {
		case '\n', '\r', '。', '；', ';', '！', '!', '？', '?', ',', '，':
			return true
		default:
			return false
		}
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func preEmitBlockCountSurfaceID(block types.AnswerBlock) string {
	id := strings.TrimSpace(block.ID)
	if id == "" {
		id = string(block.Kind)
	}
	return fmt.Sprintf("blocks[id=%q kind=%q]", id, block.Kind)
}

func preEmitScopedCountValues(surface string, expected int) []int {
	values := preEmitCountLikeIntegers(surface)
	if len(values) == 0 {
		return nil
	}
	if len(values) == 1 {
		return values
	}
	for _, value := range values {
		if value == expected {
			return nil
		}
	}
	return []int{values[0]}
}

func preEmitCountLikeIntegers(surface string) []int {
	var out []int
	for i := 0; i < len(surface); {
		if surface[i] < '0' || surface[i] > '9' {
			i++
			continue
		}
		start := i
		for i < len(surface) && surface[i] >= '0' && surface[i] <= '9' {
			i++
		}
		end := i
		if preEmitIntegerLooksLikeSourceOrIdentifier(surface, start, end) {
			continue
		}
		value, err := strconv.Atoi(surface[start:end])
		if err != nil {
			continue
		}
		out = append(out, value)
	}
	out = append(out, preEmitChineseCountLikeIntegers(surface)...)
	return out
}

func preEmitChineseCountLikeIntegers(surface string) []int {
	runes := []rune(surface)
	var out []int
	for i := 0; i < len(runes); {
		if !preEmitIsChineseCountRune(runes[i]) {
			i++
			continue
		}
		start := i
		for i < len(runes) && preEmitIsChineseCountRune(runes[i]) {
			i++
		}
		end := i
		j := end
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			j++
		}
		if j >= len(runes) || !preEmitIsChineseCountClassifier(runes[j]) {
			continue
		}
		if start > 0 && (preEmitIsASCIIAlnum(runes[start-1]) || runes[start-1] == '_' || runes[start-1] == '/' || runes[start-1] == '.') {
			continue
		}
		value, ok := preEmitParseChineseCountToken(string(runes[start:end]))
		if !ok {
			continue
		}
		out = append(out, value)
	}
	return out
}

func preEmitIsChineseCountRune(r rune) bool {
	switch r {
	case '零', '〇', '一', '二', '两', '三', '四', '五', '六', '七', '八', '九', '十':
		return true
	default:
		return false
	}
}

func preEmitIsChineseCountClassifier(r rune) bool {
	switch r {
	case '层', '个', '项', '类', '种', '条', '组', '段', '轮', '次', '处', '份':
		return true
	default:
		return false
	}
}

func preEmitParseChineseCountToken(token string) (int, bool) {
	runes := []rune(strings.TrimSpace(token))
	if len(runes) == 0 || len(runes) > 3 {
		return 0, false
	}
	if len(runes) == 1 {
		return preEmitChineseDigitValue(runes[0])
	}
	tenAt := -1
	for i, r := range runes {
		if r == '十' {
			tenAt = i
			break
		}
	}
	if tenAt < 0 {
		return 0, false
	}
	left := 1
	if tenAt > 0 {
		var ok bool
		left, ok = preEmitChineseDigitValue(runes[tenAt-1])
		if !ok || left == 0 {
			return 0, false
		}
	}
	right := 0
	if tenAt+1 < len(runes) {
		var ok bool
		right, ok = preEmitChineseDigitValue(runes[tenAt+1])
		if !ok {
			return 0, false
		}
	}
	return left*10 + right, true
}

func preEmitChineseDigitValue(r rune) (int, bool) {
	switch r {
	case '零', '〇':
		return 0, true
	case '一':
		return 1, true
	case '二', '两':
		return 2, true
	case '三':
		return 3, true
	case '四':
		return 4, true
	case '五':
		return 5, true
	case '六':
		return 6, true
	case '七':
		return 7, true
	case '八':
		return 8, true
	case '九':
		return 9, true
	case '十':
		return 10, true
	default:
		return 0, false
	}
}

func preEmitIntegerLooksLikeSourceOrIdentifier(surface string, start, end int) bool {
	if start > 0 {
		prev := surface[start-1]
		if prev == ':' || prev == '/' || prev == '\\' || prev == '.' || prev == '-' || prev == '#' ||
			prev == '_' || prev >= 'A' && prev <= 'Z' || prev >= 'a' && prev <= 'z' {
			return true
		}
	}
	if end < len(surface) {
		next := surface[end]
		if next == ':' || next == '/' || next == '\\' || next == '.' || next == '-' ||
			next == '_' || next >= 'A' && next <= 'Z' || next >= 'a' && next <= 'z' {
			return true
		}
	}
	if strings.HasPrefix(surface[end:], "行") {
		return true
	}
	prefix := strings.ToLower(strings.TrimSpace(surface[:start]))
	last := ""
	for i := len(prefix) - 1; i >= 0; i-- {
		ch := prefix[i]
		if ch >= 'a' && ch <= 'z' {
			continue
		}
		last = prefix[i+1:]
		break
	}
	if last == "" {
		last = prefix
	}
	switch last {
	case "line", "lines", "ln", "l":
		return true
	default:
		return false
	}
}

func preEmitStructuredMemberBlockCoversFact(doc *types.AnswerDocumentV2, fact types.AnswerAggregateFact) bool {
	if doc == nil || len(fact.Members) == 0 {
		return false
	}
	matched := make(map[int]bool, len(fact.Members))
	for _, block := range doc.Blocks {
		if !preEmitStructuredMemberSetBlockCanCarry(block) {
			continue
		}
		for idx, member := range fact.Members {
			if matched[idx] {
				continue
			}
			if preEmitStructuredBlockCoversAggregateMember(block, member) {
				matched[idx] = true
			}
		}
		if len(matched) == len(fact.Members) {
			return true
		}
	}
	return false
}

func preEmitStructuredMemberSetBlockCanCarry(block types.AnswerBlock) bool {
	if !types.AnswerBlockKindRendersStructuredItems(block.Kind) {
		return false
	}
	if block.Kind != types.BlockSection {
		return true
	}
	if block.SurfaceRole == types.SurfacePrincipal {
		return true
	}
	return preEmitBlockSharesFacet(block, []string{string(types.FacetEnumerationItem)})
}

func preEmitStructuredBlockCoversAggregateMember(block types.AnswerBlock, member string) bool {
	if types.AnswerBlockRendersStructuredItems(block) {
		for _, item := range block.Items {
			itemSurface := types.AnswerBlockItemVisibleSurface(item)
			if itemSurface == "" {
				continue
			}
			if preEmitAggregateMemberAppearsInText(member, itemSurface) {
				return true
			}
		}
	}
	if preEmitMarkdownTablePrimaryAxisContainsAggregateMember(block, member) {
		return true
	}
	return preEmitMultiTargetRelationCoveredByStructuredBlock(member, block)
}

// preEmitMarkdownTablePrimaryAxisContainsAggregateMember recognizes a member
// only on the renderer-visible row identity axis. Hidden Items may carry
// citation refs for those rows, but they cannot introduce a row that the
// authored Markdown table does not display.
func preEmitMarkdownTablePrimaryAxisContainsAggregateMember(block types.AnswerBlock, member string) bool {
	if block.Kind != types.BlockTable || !types.AnswerTextLooksLikeMarkdownTable(block.Text) {
		return false
	}
	for _, cells := range principalEnumerationMarkdownTableRows(block.Text) {
		if len(cells) > 0 && preEmitAggregateMemberAppearsInText(member, cells[0]) {
			return true
		}
	}
	return false
}

func preEmitAggregateMemberAppearsInText(member string, surface string) bool {
	candidates := preEmitAggregateMemberDisplayCandidates(member)
	if len(candidates) == 0 {
		return true
	}
	if preEmitDecoratedAggregateMemberAppearsInText(member, surface) {
		return true
	}
	if preEmitAggregateCommitMemberAppears(member, surface) {
		return true
	}
	if preEmitAnyAggregateMemberAppears(candidates, surface) {
		return true
	}
	if preEmitAggregateMemberCodeTokenProjectionAppearsInText(member, surface) {
		return true
	}
	for _, relationSurface := range preEmitAggregateMemberRelationSurfaces(member) {
		left, right, ok := types.AnswerAggregateMemberRelationParts(relationSurface)
		if !ok {
			continue
		}
		if preEmitTextContainsAllAggregateParts(surface, left, right) {
			return true
		}
	}
	if preEmitMultiTargetRelationAppearsInText(member, surface) {
		return true
	}
	return false
}

func preEmitAggregateMemberAppearsInDocument(member string, doc *types.AnswerDocumentV2, surface string) bool {
	candidates := preEmitAggregateMemberDisplayCandidates(member)
	if len(candidates) == 0 {
		return true
	}
	if preEmitDecoratedAggregateMemberAppearsInText(member, surface) {
		return true
	}
	if preEmitAnyAggregateMemberAppears(candidates, surface) {
		return true
	}
	if preEmitAggregateMemberCodeTokenProjectionAppearsInDocument(member, doc) {
		return true
	}
	for _, relationSurface := range preEmitAggregateMemberRelationSurfaces(member) {
		left, right, ok := types.AnswerAggregateMemberRelationParts(relationSurface)
		if !ok {
			continue
		}
		if preEmitRelationPartsAppearInSameAnswerUnit(left, right, doc) {
			return true
		}
	}
	if preEmitMultiTargetRelationAppearsInStructuredDocument(member, doc) {
		return true
	}
	return false
}

func preEmitAggregateMemberAppearsInDocumentWithCategory(fact types.AnswerAggregateFact, member string, doc *types.AnswerDocumentV2) bool {
	if doc == nil || strings.TrimSpace(fact.Label) == "" {
		return false
	}
	for _, block := range doc.Blocks {
		if preEmitAggregateMemberAppearsInCategorySurface(fact.Label, member, block.Title+"\n"+block.Text) {
			return true
		}
		if types.AnswerBlockRendersStructuredItems(block) {
			for _, item := range block.Items {
				if preEmitAggregateMemberAppearsInCategorySurface(fact.Label, member, types.AnswerBlockItemVisibleSurface(item)) {
					return true
				}
			}
		}
		if block.Diagram != nil && preEmitAggregateMemberAppearsInCategorySurface(fact.Label, member, block.Diagram.Body) {
			return true
		}
	}
	for _, caveat := range doc.Caveats {
		if preEmitAggregateMemberAppearsInCategorySurface(fact.Label, member, caveat) {
			return true
		}
	}
	return false
}

func preEmitAggregateMemberAppearsInCategorySurface(label, member, surface string) bool {
	if !preEmitAggregateLabelAppearsInSurface(label, surface) &&
		!preEmitAggregateDisplayPartAppears(label, surface) {
		return false
	}
	for _, candidate := range preEmitAggregateMemberCoreCandidates(member, label) {
		if preEmitAggregateDisplayPartAppears(candidate, surface) {
			return true
		}
	}
	return false
}

func preEmitAggregateMemberCoreCandidates(member, label string) []string {
	var out []string
	add := func(candidate string) {
		candidate = strings.TrimSpace(candidate)
		if candidate != "" {
			out = append(out, candidate)
		}
	}
	for _, surface := range preEmitAggregateMemberDisplayCandidates(member) {
		core := preEmitAggregateMemberCoreSurface(surface)
		add(core)
		labelAtoms := preEmitCodeIdentityAtomSet(label)
		for _, atom := range preEmitCodeIdentityAtoms(core) {
			atom = strings.TrimSpace(atom)
			if atom == "" || len(atom) < 2 || labelAtoms[strings.ToLower(atom)] {
				continue
			}
			add(atom)
		}
	}
	return dedupPreEmitStringCandidates(out)
}

func preEmitAggregateMemberCoreSurface(member string) string {
	member = strings.TrimSpace(member)
	if member == "" {
		return ""
	}
	if label, _, ok := types.ParseAnswerSupportRefMemberLocation(member); ok && strings.TrimSpace(label) != "" {
		member = strings.TrimSpace(label)
	}
	if idx := strings.Index(member, " @ "); idx > 0 {
		member = strings.TrimSpace(member[:idx])
	}
	if idx := strings.LastIndex(member, " ("); idx > 0 && strings.Contains(member[idx:], ":") {
		member = strings.TrimSpace(member[:idx])
	}
	return member
}

func preEmitAggregateMemberIndexedSupportRefAppearsInDocument(fact types.AnswerAggregateFact, memberIdx int, member string, doc *types.AnswerDocumentV2) bool {
	if doc == nil || memberIdx < 0 || memberIdx >= len(fact.SupportRefs) {
		return false
	}
	refMember, loc, ok := preEmitAggregateSupportRefMemberLocation(fact.SupportRefs[memberIdx])
	if !ok || strings.TrimSpace(loc.File) == "" || loc.LineStart <= 0 {
		return false
	}
	for _, block := range doc.Blocks {
		itemsVisible := types.AnswerBlockRendersStructuredItems(block)
		for _, item := range block.Items {
			if !itemsVisible && !preEmitMarkdownTablePrimaryAxisContainsAggregateMember(block, member) {
				continue
			}
			if item.CitationRef < 0 || item.CitationRef >= len(doc.Citations) {
				continue
			}
			if !preEmitCitationMatchesSourceLocation(doc.Citations[item.CitationRef], loc) {
				continue
			}
			itemSurface := types.AnswerBlockItemVisibleSurface(item)
			if strings.TrimSpace(itemSurface) == "" {
				continue
			}
			if refMember != "" && preEmitAggregateMemberSurfaceAppearsInText(refMember, itemSurface) {
				return true
			}
			if preEmitAggregateMemberCodeTokenProjectionAppearsInText(member, itemSurface) {
				return true
			}
		}
	}
	return false
}

func preEmitAggregateMemberIndexedSourceInventorySurfaceAppearsInDocument(ctx *types.BusContext, fact types.AnswerAggregateFact, memberIdx int, doc *types.AnswerDocumentV2) bool {
	if ctx == nil || ctx.Mutable == nil || doc == nil || memberIdx < 0 || memberIdx >= len(fact.SupportRefs) {
		return false
	}
	refMember, loc, ok := preEmitAggregateSupportRefMemberLocation(fact.SupportRefs[memberIdx])
	if !ok || strings.TrimSpace(loc.File) == "" || loc.LineStart <= 0 {
		return false
	}
	terms := preEmitSourceInventorySurfaceTermsForLocation(types.SourceInventoryObservationFromMutable(ctx.Mutable), loc, refMember)
	if len(terms) == 0 {
		return false
	}
	fileCandidates := preEmitAggregateSupportRefFileCandidates(loc.File)
	visibleMember := refMember
	if strings.TrimSpace(visibleMember) == "" && memberIdx < len(fact.Members) {
		visibleMember = fact.Members[memberIdx]
	}
	for _, block := range doc.Blocks {
		if preEmitSourceInventoryTermsAndLocationAppearInSurface(block.Title+"\n"+block.Text, terms, fileCandidates) {
			return true
		}
		itemsVisible := types.AnswerBlockRendersStructuredItems(block)
		for _, item := range block.Items {
			if !itemsVisible && !preEmitMarkdownTablePrimaryAxisContainsAggregateMember(block, visibleMember) {
				continue
			}
			itemSurface := types.AnswerBlockItemVisibleSurface(item)
			if strings.TrimSpace(itemSurface) == "" {
				continue
			}
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationMatchesSourceLocation(doc.Citations[item.CitationRef], loc) &&
				preEmitAnySourceInventorySurfaceTermAppears(terms, itemSurface) {
				return true
			}
			if preEmitSourceInventoryTermsAndLocationAppearInSurface(itemSurface, terms, fileCandidates) {
				return true
			}
		}
		if block.Diagram != nil && preEmitSourceInventoryTermsAndLocationAppearInSurface(block.Diagram.Body, terms, fileCandidates) {
			return true
		}
	}
	for _, caveat := range doc.Caveats {
		if preEmitSourceInventoryTermsAndLocationAppearInSurface(caveat, terms, fileCandidates) {
			return true
		}
	}
	return false
}

func preEmitSourceInventorySurfaceTermsForLocation(observation types.SourceInventoryObservation, loc types.AnswerSourceLocationSurface, refMember string) []string {
	if strings.TrimSpace(loc.File) == "" || loc.LineStart <= 0 {
		return nil
	}
	var out []string
	add := func(values ...string) {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value != "" {
				out = append(out, value)
			}
		}
	}
	for _, set := range observation.Sets {
		for _, member := range set.Members {
			if preEmitSourceInventoryMemberMatchesLocation(member.File, member.Line, member.SupportRef, loc) {
				add(member.SurfaceTerms...)
				add(member.Name, member.Key)
				if strings.TrimSpace(refMember) != "" {
					add(refMember)
				}
			}
			for _, attr := range member.Attributes {
				if preEmitSourceInventoryMemberMatchesLocation(attr.File, attr.Line, attr.SupportRef, loc) {
					add(attr.SurfaceTerms...)
					add(attr.Name, attr.Key)
					if strings.TrimSpace(refMember) != "" {
						add(refMember)
					}
				}
			}
		}
	}
	return dedupPreEmitStringCandidates(out)
}

func preEmitSourceInventoryMemberMatchesLocation(file string, line int, supportRef string, loc types.AnswerSourceLocationSurface) bool {
	if strings.TrimSpace(file) != "" && line > 0 &&
		preEmitCitationMatchesSourceLocation(types.Citation{File: file, Line: line}, loc) {
		return true
	}
	if _, refLoc, ok := preEmitAggregateSupportRefMemberLocation(supportRef); ok &&
		preEmitCitationMatchesSourceLocation(types.Citation{File: refLoc.File, Line: refLoc.LineStart}, loc) {
		return true
	}
	return false
}

func preEmitSourceInventoryTermsAndLocationAppearInSurface(surface string, terms, fileCandidates []string) bool {
	if strings.TrimSpace(surface) == "" || len(terms) == 0 || len(fileCandidates) == 0 {
		return false
	}
	if !preEmitAnySourceInventorySurfaceTermAppears(terms, surface) {
		return false
	}
	for _, file := range fileCandidates {
		if preEmitAggregateDisplayPartAppears(file, surface) {
			return true
		}
	}
	return false
}

func preEmitAnySourceInventorySurfaceTermAppears(terms []string, surface string) bool {
	for _, term := range terms {
		if preEmitAggregateMemberSurfaceAppearsInText(term, surface) {
			return true
		}
	}
	return false
}

func preEmitAggregateMemberIndexedSupportSurfaceAppearsInDocument(fact types.AnswerAggregateFact, memberIdx int, member string, doc *types.AnswerDocumentV2) bool {
	if doc == nil || memberIdx < 0 || memberIdx >= len(fact.SupportRefs) {
		return false
	}
	refMember, loc, ok := preEmitAggregateSupportRefMemberLocation(fact.SupportRefs[memberIdx])
	if !ok || strings.TrimSpace(loc.File) == "" || loc.LineStart <= 0 {
		return false
	}
	memberCandidates := preEmitAggregateMemberDisplayCandidates(member)
	if refMember != "" {
		memberCandidates = append(memberCandidates, preEmitAggregateMemberDisplayCandidates(refMember)...)
	}
	memberCandidates = dedupPreEmitStringCandidates(memberCandidates)
	fileCandidates := preEmitAggregateSupportRefFileCandidates(loc.File)
	if len(memberCandidates) == 0 || len(fileCandidates) == 0 {
		return false
	}
	for _, block := range doc.Blocks {
		if preEmitSupportRefMemberAndFileAppearInSameSurface(block.Title+"\n"+block.Text, memberCandidates, fileCandidates) {
			return true
		}
		if types.AnswerBlockRendersStructuredItems(block) || preEmitMarkdownTablePrimaryAxisContainsAggregateMember(block, member) {
			for _, item := range block.Items {
				if preEmitSupportRefMemberAndFileAppearInSameSurface(types.AnswerBlockItemVisibleSurface(item), memberCandidates, fileCandidates) {
					return true
				}
			}
		}
		if block.Diagram != nil && preEmitSupportRefMemberAndFileAppearInSameSurface(block.Diagram.Body, memberCandidates, fileCandidates) {
			return true
		}
	}
	return false
}

func preEmitAggregateSupportRefFileCandidates(file string) []string {
	file = strings.TrimSpace(strings.ReplaceAll(file, `\`, `/`))
	if file == "" {
		return nil
	}
	out := []string{file}
	if base := path.Base(file); base != "." && base != "/" && base != "" {
		out = append(out, base)
	}
	return dedupPreEmitStringCandidates(out)
}

func preEmitSupportRefMemberAndFileAppearInSameSurface(surface string, memberCandidates, fileCandidates []string) bool {
	surface = strings.TrimSpace(surface)
	if surface == "" {
		return false
	}
	memberOK := false
	for _, member := range memberCandidates {
		if preEmitAggregateMemberSurfaceAppearsInText(member, surface) {
			memberOK = true
			break
		}
	}
	if !memberOK {
		return false
	}
	for _, file := range fileCandidates {
		if preEmitAggregateDisplayPartAppears(file, surface) {
			return true
		}
	}
	return false
}

func preEmitAggregateMemberSurfaceAppearsInText(member, surface string) bool {
	if strings.TrimSpace(member) == "" || strings.TrimSpace(surface) == "" {
		return false
	}
	if preEmitDecoratedAggregateMemberAppearsInText(member, surface) {
		return true
	}
	if preEmitAnyAggregateMemberAppears(preEmitAggregateMemberDisplayCandidates(member), surface) {
		return true
	}
	return preEmitAggregateMemberCodeTokenProjectionAppearsInText(member, surface)
}

func preEmitAggregateMemberCodeTokenProjectionAppearsInDocument(member string, doc *types.AnswerDocumentV2) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		if preEmitAggregateMemberCodeTokenProjectionAppearsInText(member, block.Title+"\n"+block.Text) {
			return true
		}
		if types.AnswerBlockRendersStructuredItems(block) {
			for _, item := range block.Items {
				if preEmitAggregateMemberCodeTokenProjectionAppearsInText(member, types.AnswerBlockItemVisibleSurface(item)) {
					return true
				}
			}
		}
		if block.Diagram != nil && preEmitAggregateMemberCodeTokenProjectionAppearsInText(member, block.Diagram.Body) {
			return true
		}
	}
	for _, caveat := range doc.Caveats {
		if preEmitAggregateMemberCodeTokenProjectionAppearsInText(member, caveat) {
			return true
		}
	}
	return false
}

func preEmitAggregateMemberCodeTokenProjectionAppearsInText(member, surface string) bool {
	need := preEmitAggregateMemberCodeIdentityAtoms(member)
	if len(need) < 2 {
		return false
	}
	have := preEmitCodeIdentityAtomSet(surface)
	if len(have) == 0 {
		return false
	}
	for _, token := range need {
		if !have[strings.ToLower(token)] {
			return false
		}
	}
	return true
}

func preEmitAggregateMemberCodeIdentityAtoms(member string) []string {
	var out []string
	for _, surface := range preEmitAggregateMemberDisplayCandidates(member) {
		for _, token := range preEmitCodeIdentityAtoms(surface) {
			if !preEmitCodeIdentityAtomIsLoadBearing(token) {
				continue
			}
			out = append(out, token)
		}
	}
	return dedupPreEmitStringCandidates(out)
}

func preEmitCodeIdentityAtomSet(surface string) map[string]bool {
	tokens := preEmitCodeIdentityAtoms(surface)
	if len(tokens) == 0 {
		return nil
	}
	out := make(map[string]bool, len(tokens))
	for _, token := range tokens {
		token = strings.ToLower(strings.TrimSpace(token))
		if token != "" {
			out[token] = true
		}
	}
	return out
}

func preEmitCodeIdentityAtoms(surface string) []string {
	surface = strings.TrimSpace(surface)
	if surface == "" {
		return nil
	}
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		token := b.String()
		out = append(out, token)
		out = append(out, preEmitCamelCaseIdentityAtoms(token)...)
		b.Reset()
	}
	for _, r := range surface {
		switch {
		case r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		default:
			flush()
		}
	}
	flush()
	return dedupPreEmitStringCandidates(out)
}

func preEmitCamelCaseIdentityAtoms(token string) []string {
	token = strings.Trim(token, "_")
	if token == "" {
		return nil
	}
	runes := []rune(token)
	if len(runes) < 2 {
		return nil
	}
	var parts []string
	start := 0
	for i := 1; i < len(runes); i++ {
		prev := runes[i-1]
		cur := runes[i]
		nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
		if unicode.IsUpper(cur) && (unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower)) {
			if part := strings.TrimSpace(string(runes[start:i])); len(part) >= 2 {
				parts = append(parts, part)
			}
			start = i
		}
	}
	if part := strings.TrimSpace(string(runes[start:])); len(part) >= 2 {
		parts = append(parts, part)
	}
	if len(parts) <= 1 {
		return nil
	}
	return parts
}

func preEmitCodeIdentityAtomIsLoadBearing(token string) bool {
	token = strings.TrimSpace(token)
	if len(token) < 2 {
		return false
	}
	hasLetter := false
	hasUpper := false
	for _, r := range token {
		switch {
		case r >= 'A' && r <= 'Z':
			hasLetter = true
			hasUpper = true
		case r >= 'a' && r <= 'z':
			hasLetter = true
		case r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return hasLetter && hasUpper
}

func preEmitAggregateCommitMemberAppears(member, surface string) bool {
	memberHash := principalEnumerationLeadingCommitHash(member)
	if memberHash == "" {
		return false
	}
	for _, token := range principalEnumerationCodeTokens(surface) {
		if principalEnumerationCommitHashPrefixMatch(token, memberHash) {
			return true
		}
	}
	return false
}

func preEmitMultiTargetRelationAppearsInStructuredDocument(member string, doc *types.AnswerDocumentV2) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		switch block.Kind {
		case types.BlockOrderedList, types.BlockBulletList, types.BlockTable:
		default:
			continue
		}
		if preEmitMultiTargetRelationCoveredByStructuredBlock(member, block) {
			return true
		}
	}
	return false
}

func preEmitMultiTargetRelationCoveredByStructuredBlock(member string, block types.AnswerBlock) bool {
	left, targets, ok := preEmitAggregateMemberMultiTargetRelationParts(member)
	if !ok {
		return false
	}
	if !types.AnswerBlockRendersStructuredItems(block) {
		return preEmitMultiTargetRelationAppearsInText(member, types.AnswerBlockVisibleSurface(block))
	}
	for _, target := range targets {
		covered := false
		for _, item := range block.Items {
			itemSurface := types.AnswerBlockItemVisibleSurface(item)
			if preEmitTextContainsAllAggregateParts(itemSurface, left, target) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

func preEmitMultiTargetRelationAppearsInText(member string, surface string) bool {
	left, targets, ok := preEmitAggregateMemberMultiTargetRelationParts(member)
	if !ok {
		return false
	}
	if !preEmitAggregateDisplayPartAppears(left, surface) {
		return false
	}
	for _, target := range targets {
		if !preEmitAggregateDisplayPartAppears(target, surface) {
			return false
		}
	}
	return true
}

func preEmitAggregateMemberMultiTargetRelationParts(member string) (left string, targets []string, ok bool) {
	for _, surface := range preEmitAggregateMemberRelationSurfaces(member) {
		left, targets, ok = preEmitMultiTargetRelationPartsFromSurface(surface)
		if ok {
			return left, targets, true
		}
	}
	return "", nil, false
}

func preEmitMultiTargetRelationPartsFromSurface(surface string) (left string, targets []string, ok bool) {
	surface = strings.TrimSpace(surface)
	if surface == "" {
		return "", nil, false
	}
	if _, _, parsed := types.AnswerAggregateMemberRelationParts(surface); parsed {
		return "", nil, false
	}
	left, right, ok := preEmitRawRelationSurfaceSplit(surface)
	if !ok {
		return "", nil, false
	}
	rawTargets := preEmitSplitMultiRelationTargets(right)
	if len(rawTargets) < 2 {
		return "", nil, false
	}
	for _, target := range rawTargets {
		target = strings.Trim(target, "` ")
		if target == "" {
			continue
		}
		_, _, parsed := types.AnswerAggregateMemberRelationParts(left + " → " + target)
		if !parsed {
			return "", nil, false
		}
		targets = append(targets, target)
	}
	if len(targets) < 2 {
		return "", nil, false
	}
	return left, dedupPreEmitStringCandidates(targets), true
}

func preEmitRawRelationSurfaceSplit(surface string) (left, right string, ok bool) {
	for _, sep := range []string{"→", "->", "=>"} {
		if strings.Count(surface, sep) != 1 {
			continue
		}
		idx := strings.Index(surface, sep)
		left = strings.TrimSpace(surface[:idx])
		right = strings.TrimSpace(surface[idx+len(sep):])
		if left != "" && right != "" {
			return left, right, true
		}
	}
	if strings.Count(surface, ":") == 1 {
		idx := strings.Index(surface, ":")
		if idx > 0 && idx < len(surface)-1 {
			before := rune(surface[idx-1])
			after := rune(surface[idx+1])
			if unicode.IsSpace(before) || unicode.IsSpace(after) {
				left = strings.TrimSpace(surface[:idx])
				right = strings.TrimSpace(surface[idx+1:])
				if left != "" && right != "" {
					return left, right, true
				}
			}
		}
	}
	return "", "", false
}

func preEmitSplitMultiRelationTargets(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	replacer := strings.NewReplacer(
		"+", "\x00",
		"&", "\x00",
		",", "\x00",
		"，", "\x00",
		"、", "\x00",
		"/", "\x00",
		" 和 ", "\x00",
		" 与 ", "\x00",
		" and ", "\x00",
		" AND ", "\x00",
	)
	parts := strings.Split(replacer.Replace(raw), "\x00")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func preEmitAggregateMemberRelationSurfaces(member string) []string {
	member = strings.TrimSpace(member)
	if member == "" {
		return nil
	}
	var out []string
	add := func(surface string) {
		surface = strings.TrimSpace(surface)
		if surface == "" {
			return
		}
		out = append(out, surface)
		for _, candidate := range types.AnswerAggregateMemberDisplayCandidates(surface) {
			out = append(out, candidate)
		}
	}
	add(member)
	if label, _, ok := types.ParseAnswerSupportRefMemberLocation(member); ok && strings.TrimSpace(label) != "" {
		add(label)
	}
	for _, sep := range []string{" @ ", "\t", " | "} {
		if idx := strings.Index(member, sep); idx > 0 {
			prefix := strings.TrimSpace(member[:idx])
			if prefix != "" {
				add(prefix)
			}
		}
	}
	return dedupPreEmitStringCandidates(out)
}

func preEmitRelationPartsAppearInSameAnswerUnit(left, right string, doc *types.AnswerDocumentV2) bool {
	if doc == nil || strings.TrimSpace(left) == "" || strings.TrimSpace(right) == "" {
		return false
	}
	for _, block := range doc.Blocks {
		if preEmitTextContainsAllAggregateParts(block.Title+"\n"+block.Text, left, right) {
			return true
		}
		for _, item := range block.Items {
			if preEmitTextContainsAllAggregateParts(types.AnswerBlockItemVisibleSurface(item), left, right) {
				return true
			}
		}
		if block.Diagram != nil && preEmitTextContainsAllAggregateParts(block.Diagram.Body, left, right) {
			return true
		}
	}
	for _, caveat := range doc.Caveats {
		if preEmitTextContainsAllAggregateParts(caveat, left, right) {
			return true
		}
	}
	return false
}

func preEmitTextContainsAllAggregateParts(text, left, right string) bool {
	return preEmitAggregateDisplayPartAppears(left, text) &&
		preEmitAggregateDisplayPartAppears(right, text)
}

func preEmitVisibleAnswerSurface(doc *types.AnswerDocumentV2) string {
	if doc == nil {
		return ""
	}
	var b strings.Builder
	for _, block := range doc.Blocks {
		appendPreEmitSurface(&b, types.AnswerBlockVisibleSurface(block))
	}
	for _, caveat := range doc.Caveats {
		appendPreEmitSurface(&b, caveat)
	}
	return b.String()
}

func preEmitAggregateMemberDisplayCandidates(member string) []string {
	member = strings.TrimSpace(member)
	if member == "" {
		return nil
	}
	out := types.AnswerAggregateMemberDisplayCandidates(member)
	if len(out) == 0 {
		out = []string{member}
	}
	if label, _, ok := types.ParseAnswerSupportRefMemberLocation(member); ok && strings.TrimSpace(label) != "" {
		out = append(out, types.AnswerAggregateMemberDisplayCandidates(label)...)
	}
	for _, sep := range []string{" @ ", "\t", " | "} {
		if idx := strings.Index(member, sep); idx > 0 {
			prefix := strings.TrimSpace(member[:idx])
			if prefix != "" {
				out = append(out, types.AnswerAggregateMemberDisplayCandidates(prefix)...)
			}
		}
	}
	return dedupPreEmitStringCandidates(out)
}

func dedupPreEmitStringCandidates(in []string) []string {
	seen := make(map[string]bool, len(in))
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		key := strings.ToLower(s)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}

func preEmitAnyAggregateMemberAppears(candidates []string, surface string) bool {
	for _, candidate := range candidates {
		if preEmitAggregateScalarValueAppears(candidate, surface) {
			return true
		}
	}
	return false
}

func appendPreEmitSurface(b *strings.Builder, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	b.WriteString(text)
}

func preEmitAggregateScalarValueAppears(value, surface string) bool {
	value = strings.TrimSpace(value)
	surface = strings.TrimSpace(surface)
	if value == "" || surface == "" {
		return false
	}
	if types.CodeSurfaceAppearsAsToken(value, surface) {
		return true
	}
	return preEmitDisplaySurfaceAppears(value, surface)
}

func preEmitAggregateDisplayPartAppears(value, surface string) bool {
	if preEmitAggregateScalarValueAppears(value, surface) {
		return true
	}
	return preEmitDisplaySurfaceAppearsFold(value, surface)
}

func preEmitDisplaySurfaceAppears(value, surface string) bool {
	if preEmitDisplaySurfaceAppearsStrict(value, surface) {
		return true
	}
	// Fallback for typographic style variance only — full-width
	// punctuation ↔ half-width and ASCII-letter|digit ↔ CJK boundary
	// whitespace. Member identity tokens still must appear in the
	// surface (no substring-search relaxation). Per
	// docs/design/post_phase2a_forensic_followups.md §2.3.
	nv := preEmitNormalizeForMixedCJK(value)
	ns := preEmitNormalizeForMixedCJK(surface)
	if nv == value && ns == surface {
		return false
	}
	return preEmitDisplaySurfaceAppearsStrict(nv, ns)
}

func preEmitDisplaySurfaceAppearsStrict(value, surface string) bool {
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	surface = strings.Join(strings.Fields(strings.TrimSpace(surface)), " ")
	if value == "" || surface == "" {
		return false
	}
	start := 0
	for {
		idx := strings.Index(surface[start:], value)
		if idx < 0 {
			return false
		}
		pos := start + idx
		if preEmitDisplaySurfaceBoundary(surface, pos-1) &&
			preEmitDisplaySurfaceBoundary(surface, pos+len(value)) {
			return true
		}
		start = pos + len(value)
		if start >= len(surface) {
			return false
		}
	}
}

func preEmitDisplaySurfaceAppearsFold(value, surface string) bool {
	value = strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
	surface = strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(surface)), " "))
	if value == "" || surface == "" {
		return false
	}
	start := 0
	for {
		idx := strings.Index(surface[start:], value)
		if idx < 0 {
			return false
		}
		pos := start + idx
		if preEmitDisplaySurfaceBoundary(surface, pos-1) &&
			preEmitDisplaySurfaceBoundary(surface, pos+len(value)) {
			return true
		}
		start = pos + len(value)
		if start >= len(surface) {
			return false
		}
	}
}

func preEmitDisplaySurfaceBoundary(s string, idx int) bool {
	if idx < 0 || idx >= len(s) {
		return true
	}
	r := rune(s[idx])
	return !(r == '_' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z')
}

// preEmitNormalizeForMixedCJK relaxes the strict member-surface
// oracle for typographic variance that arises when an investigator
// emits a member with EN punctuation + ASCII-style spacing while the
// finalizer renders the same identity in zh prose. The rewrite is
// closed-set — no token is dropped, no substring relaxation, only
// display-style folding. Pure-ASCII identifiers (e.g. gate.RunWith)
// pass through byte-identical so the strict comparator semantics
// remain unchanged on that surface.
//
// Mappings:
//   - full-width punctuation → half-width: （）：！，。
//   - optional whitespace between an ASCII letter|digit and a CJK
//     letter → removed (so "vs 正文" ≡ "vs正文")
//   - optional whitespace between an identifier-char (ASCII alnum or
//     CJK letter) and an opening '(' → removed; required for
//     "Foo (qualifier)" ≡ "Foo（qualifier）" after zh-paren strip,
//     since EN typography puts a space before '(' while zh does not.
//     '(' is the only opening paren in the closed punctuation set
//     above; ')' is NOT included on either side to avoid eroding
//     external word boundaries.
//   - multi-space collapsed; leading/trailing trimmed
//
// docs/design/post_phase2a_forensic_followups.md §2.3 (2026-05-17).
func preEmitNormalizeForMixedCJK(s string) string {
	if s == "" {
		return s
	}
	var pb strings.Builder
	pb.Grow(len(s))
	for _, r := range s {
		switch r {
		case '（':
			pb.WriteByte('(')
		case '）':
			pb.WriteByte(')')
		case '：':
			pb.WriteByte(':')
		case '！':
			pb.WriteByte('!')
		case '，':
			pb.WriteByte(',')
		case '。':
			pb.WriteByte('.')
		default:
			pb.WriteRune(r)
		}
	}
	runes := []rune(pb.String())
	out := make([]rune, 0, len(runes))
	i := 0
	for i < len(runes) {
		r := runes[i]
		if !unicode.IsSpace(r) {
			out = append(out, r)
			i++
			continue
		}
		j := i
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			j++
		}
		hasPrev := len(out) > 0
		hasNext := j < len(runes)
		if hasPrev && hasNext {
			prev := out[len(out)-1]
			next := runes[j]
			if !preEmitIsTypographicFoldBoundary(prev, next) {
				out = append(out, ' ')
			}
		}
		i = j
	}
	return string(out)
}

func preEmitIsTypographicFoldBoundary(a, b rune) bool {
	// ASCII letter|digit ↔ CJK letter (per spec).
	if (preEmitIsASCIIAlnum(a) && preEmitIsCJKLetter(b)) ||
		(preEmitIsCJKLetter(a) && preEmitIsASCIIAlnum(b)) {
		return true
	}
	// identifier-char ↔ '(' — EN-vs-zh paren-spacing asymmetry.
	// Asymmetric on close-paren side to preserve external word
	// boundary "(foo) bar" so a substring search for "(foo)" still
	// has ' ' as the right-side boundary char.
	if a == '(' && (preEmitIsASCIIAlnum(b) || preEmitIsCJKLetter(b)) {
		return true
	}
	if b == '(' && (preEmitIsASCIIAlnum(a) || preEmitIsCJKLetter(a)) {
		return true
	}
	return false
}

func preEmitIsASCIIAlnum(r rune) bool {
	return (r >= '0' && r <= '9') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= 'a' && r <= 'z')
}

func preEmitIsCJKLetter(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func changeImpactFileLabelsForHint(diag *types.ChangeImpactFileOutputLabelDiagnostic) string {
	if diag == nil || len(diag.MissingLabels) == 0 {
		return "one file-path label per typed file obligation"
	}
	parts := make([]string, 0, len(diag.MissingLabels))
	for _, member := range diag.MissingLabels {
		label := strings.TrimSpace(member.Source)
		if label == "" {
			label = strings.TrimSpace(member.Label)
		}
		if label == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%q", label))
		if len(parts) >= 8 {
			break
		}
	}
	if len(parts) == 0 {
		return "one file-path label per typed file obligation"
	}
	if diag.ExpectedCount > len(parts) {
		parts = append(parts, fmt.Sprintf("... (%d typed file members total)", diag.ExpectedCount))
	}
	return strings.Join(parts, ", ")
}

func changeImpactTargetForHint(diag *types.ChangeImpactNarrowingDiagnostic) string {
	if diag == nil || strings.TrimSpace(diag.Target) == "" {
		return "the requested target"
	}
	return diag.Target
}

func changeImpactMissingMembersForHint(diag *types.ChangeImpactNarrowingDiagnostic) string {
	if diag == nil {
		return ""
	}
	parts := make([]string, 0, len(diag.MissingMembers))
	for _, m := range diag.MissingMembers {
		label := strings.TrimSpace(m.Label)
		if label == "" {
			label = m.Location
		}
		form := string(m.ClaimForm)
		if form == "" {
			form = "principal_evidence"
		}
		parts = append(parts, fmt.Sprintf("%q (%s at %s)", label, form, m.LocationHint()))
		if len(parts) >= 6 {
			break
		}
	}
	return strings.Join(parts, "; ")
}

func preCheckAbsenceScopeBound(doc *types.AnswerDocumentV2, ctxOpt ...*types.BusContext) []emitFixHint {
	if doc == nil || doc.ExactResolution == nil || doc.ExactResolution.Status != types.AnswerExactResolutionAbsent {
		return nil
	}
	bounded := false
	for _, c := range doc.Citations {
		if c.Scope == types.ScopeNegative && strings.TrimSpace(c.NegativePattern) != "" {
			bounded = true
			break
		}
	}
	if !bounded {
		return []emitFixHint{{
			Field:         "citations[]",
			ExpectedShape: "when exact_resolution.status is absent, include at least one citation with scope=\"negative\" and a non-empty negative_pattern that names the bounded search/query proving absence.",
			Reason:        "an exact absence answer needs a typed negative-scope proof; a normal file:line citation or vague prose cannot bound what was searched.",
		}}
	}
	if summary, ok := preCheckSourceInventoryExactAbsenceBound(ctxOpt...); ok {
		return []emitFixHint{{
			Field: "exact_resolution.status OR aggregate_facts.member_set/repo_map(source_inventory)",
			ExpectedShape: "do not finalize source-inventory absence from a generic no-hit query while the repo source-class universe is still open; " +
				"emit/consume a complete empty source_inventory member_set for the requested principal roles, or change the exact resolution to unknown/caveated if the universe was not fully covered.",
			Reason: "typed source-inventory class coverage is still open (" + summary + "); source-family absence must be proven by the source-inventory universe, not only by a negative search citation.",
		}}
	}
	return nil
}

func preCheckSourceInventoryExactAbsenceBound(ctxOpt ...*types.BusContext) (string, bool) {
	if len(ctxOpt) == 0 || ctxOpt[0] == nil || ctxOpt[0].AnalysisIR == nil || ctxOpt[0].Mutable == nil {
		return "", false
	}
	ctx := ctxOpt[0]
	authority := BuildSourceInventoryAnswerPreEmitAuthority(ctx, preEmitStableAggregateFacts(ctx))
	return authority.ExactAbsenceSummary, authority.ExactAbsenceBlocking
}

func preEmitBlockCitationRoleForms(b types.AnswerBlock, view *types.AnswerSemanticView) []types.ClaimForm {
	switch b.Kind {
	case types.BlockOrderedList, types.BlockBulletList, types.BlockTable:
	default:
		return nil
	}
	var forms []types.ClaimForm
	if view != nil {
		for _, req := range append(append([]types.BlockRequirement(nil), view.RequiredBlocks...), view.OptionalBlocks...) {
			if !req.AcceptsKind(b.Kind) || len(req.AcceptableClaimForms) == 0 {
				continue
			}
			if len(req.FacetIDs) > 0 && !preEmitBlockSharesFacet(b, req.FacetIDs) {
				continue
			}
			forms = append(forms, req.AcceptableClaimForms...)
		}
	}
	if containsBlockFacet(b, types.FacetPrincipalPathEdge) {
		forms = append(forms, types.ClaimCallEdge)
	}
	if view != nil && (view.Family == types.QFCallChain || view.Family == types.QFRootCauseTrace) &&
		containsBlockFacet(b, types.FacetCurrentCodePath) {
		forms = append(forms, types.ClaimCallEdge)
	}
	return types.SelectedCitationRoleClaimForms(b.ClaimUses, forms)
}

func preEmitItemUsesRequestedSourceLocationShape(ctx *types.BusContext, block types.AnswerBlock, item types.AnswerBlockItem, cit types.Citation) bool {
	if ctx == nil || ctx.AnalysisIR == nil {
		return false
	}
	// Only inherited view roles can be skipped for a file/site-shaped row.
	// Explicit block claim forms and path facets still select their own role
	// validation, independently of whether the file member has source proof.
	if len(block.ClaimUses) > 0 || containsBlockFacet(block, types.FacetPrincipalPathEdge) || containsBlockFacet(block, types.FacetCurrentCodePath) {
		return false
	}
	rm := ctx.AnalysisIR.RequestModel
	if !types.RequestWantsSourceLocationMemberSurface(rm) {
		return false
	}
	switch rm.ChangeImpactProfile.RequestedOutput {
	case types.ImpactOutputFiles:
		return types.AnswerFilePathLabelMatchesCitation(item.Label, cit)
	case types.ImpactOutputSites:
		return types.AnswerSourceLocationLabelMatchesCitation(item.Label, cit)
	default:
		return false
	}
}

func preEmitCitationLocationKey(cit types.Citation) string {
	file := preEmitNormalizePath(cit.File)
	if file == "" || cit.Line <= 0 {
		return ""
	}
	return file + ":" + fmt.Sprintf("%d", cit.Line)
}

func preEmitNormalizeLocation(location string) string {
	return strings.ToLower(strings.TrimSpace(strings.ReplaceAll(location, `\`, `/`)))
}

func preEmitNormalizePath(path string) string {
	return strings.ToLower(strings.TrimSpace(strings.ReplaceAll(path, `\`, `/`)))
}

func preEmitPathMatches(a, b string) bool {
	a = preEmitNormalizePath(strings.TrimPrefix(strings.TrimSpace(a), "./"))
	b = preEmitNormalizePath(strings.TrimPrefix(strings.TrimSpace(b), "./"))
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasSuffix(a, "/"+b) || strings.HasSuffix(b, "/"+a)
}

func preEmitCitationSameLocation(a, b types.Citation) bool {
	return a.Line > 0 && a.Line == b.Line && preEmitPathMatches(a.File, b.File)
}

func preEmitLocationMatchesCitation(location string, cit types.Citation) bool {
	location = strings.TrimSpace(location)
	if location == "" || cit.Line <= 0 {
		return false
	}
	idx := strings.LastIndex(location, ":")
	if idx <= 0 || idx >= len(location)-1 {
		return false
	}
	line, err := strconv.Atoi(strings.TrimSpace(location[idx+1:]))
	if err != nil || line != cit.Line {
		return false
	}
	return preEmitPathMatches(location[:idx], cit.File)
}

func preEmitAnswerEvidenceItems(ctx *types.BusContext) []types.EvidenceItem {
	return newPreEmitCheckContext(ctx).evidenceItems()
}

func preEmitBlockSharesFacet(b types.AnswerBlock, facets []string) bool {
	if len(facets) == 0 {
		return false
	}
	for _, facet := range facets {
		facet = strings.TrimSpace(facet)
		if facet == "" {
			continue
		}
		for _, id := range b.FacetIDs {
			if strings.TrimSpace(id) == facet {
				return true
			}
		}
		for _, cu := range b.ClaimUses {
			if strings.TrimSpace(cu.FacetID) == facet {
				return true
			}
		}
	}
	return false
}

func preEmitClaimRoleMentionedByItemSurface(item types.AnswerBlockItem, forms []types.ClaimForm, evidence, cited []types.EvidenceItem) (types.EvidenceItem, bool) {
	label := strings.TrimSpace(item.Label)
	if label == "" {
		for _, cell := range item.Cells {
			if strings.TrimSpace(cell) != "" {
				label = strings.TrimSpace(cell)
				break
			}
		}
	}
	text := preEmitItemNonLabelSurface(item)
	if label == "" && text == "" {
		return types.EvidenceItem{}, false
	}
	return types.SelectAnswerItemCitationRole(evidence, cited, forms, label, text)
}

func preEmitItemNonLabelSurface(item types.AnswerBlockItem) string {
	var parts []string
	if text := strings.TrimSpace(item.Text); text != "" {
		parts = append(parts, text)
	}
	for _, cell := range item.Cells {
		cell = strings.TrimSpace(cell)
		if cell != "" {
			parts = append(parts, cell)
		}
	}
	return strings.Join(parts, "\n")
}

func preEmitBlockUsesNonSymbolLabelSurface(b types.AnswerBlock, view *types.AnswerSemanticView) bool {
	for _, cu := range b.ClaimUses {
		if cu.ClaimForm.UsesNonSymbolLabelSurface() {
			return true
		}
	}
	return view != nil && view.Family == types.QFConfigPrecedence &&
		containsBlockFacet(b, types.FacetConfigPrecedenceRole)
}

func normalizeItemCitationRefsByUniqueBacktickCitationQuote(doc *types.AnswerDocumentV2) int {
	return normalizeItemCitationRefsByUniqueBacktickCitationQuoteWithContext(doc, nil)
}

func normalizeItemCitationRefsByUniqueBacktickCitationQuoteWithContext(doc *types.AnswerDocumentV2, pctx *preEmitCheckContext) int {
	if doc == nil || len(doc.Citations) == 0 {
		return 0
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if !preEmitBlockRendersItemSurface(block.Kind) {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			// A prose/quote match can help repair an existing citation, but
			// cannot establish one. Source examples and external observations
			// often share literal protocol text; that overlap does not select
			// source evidence for this item. Exact evidence-ID/row-ID binders
			// remain independent and may attach the model's typed selections.
			if len(types.AnswerBlockItemCitationRefs(*item)) == 0 {
				continue
			}
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationOwnsUniqueTypedDefinitionForLabel(pctx, item.Label, doc.Citations[item.CitationRef]) {
				continue
			}
			// The structured label is the row's primary identity. If the current
			// quote or typed evidence at the current coordinate already carries
			// that exact code surface, body backticks naming helpers/callees/peers
			// must not move the row elsewhere. The evidence arm handles qualified
			// labels whose literal source declaration uses only the local name
			// (for example label gate.Run at `func Run`). When the label is a
			// prose/umbrella surface (or its current citation does not prove it),
			// the established explicit-body-token repair remains available; this
			// preserves legitimate guard/routing detail anchors.
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationQuoteMatchesAnyCodeSurface(doc.Citations[item.CitationRef], []string{item.Label}) {
				continue
			}
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				pctx != nil &&
				preEmitItemCitationAlignedWithContext(pctx, item.Label, "", doc.Citations[item.CitationRef]) {
				continue
			}
			surfaces := preEmitExplicitCodeSurfacesFromItem(*item)
			if len(surfaces) == 0 {
				continue
			}
			// A unique visible path:line is a more precise source identity than
			// a code token that may occur at several nearby phases in the same
			// function. Once the model-authored citation already matches that
			// exact location, this lower-authority quote heuristic must not move
			// it to another occurrence merely because another backtick token is
			// unique there. Mismatched, absent, and ambiguous location carriers
			// remain eligible for the ordinary soft repair below.
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitItemHasAlignedUniqueExplicitSourceLocation(*item, doc.Citations[item.CitationRef]) {
				continue
			}
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) &&
				preEmitCitationQuoteMatchesAnyCodeSurface(doc.Citations[item.CitationRef], surfaces) {
				continue
			}
			ref, ok := preEmitUniqueCitationRefForCodeSurfaces(doc.Citations, surfaces)
			if !ok || ref < 0 || ref == item.CitationRef {
				continue
			}
			item.CitationRef = ref
			fixed++
		}
	}
	return fixed
}

func preEmitItemHasAlignedUniqueExplicitSourceLocation(item types.AnswerBlockItem, cit types.Citation) bool {
	parts := []string{item.Label, item.Text}
	parts = append(parts, item.Cells...)
	surfaces := preEmitExplicitSourceLocationSurfaces(parts...)
	return len(surfaces) == 1 && types.AnswerSourceLocationSurfaceMatchesCitation(surfaces[0], cit)
}

// normalizeItemCitationRefsByExactStructuredSourceLocationCells keeps a
// model-authored table/list row's explicit source-location cell and its
// citation set on one identity. A row such as `src/clock.c:15, 17` already
// selects two exact coordinates; reducing it to one citation or moving it to
// a nearby definition/guard line weakens the model's own evidence choice.
//
// This is deliberately a presentation-binding repair, not a claim checker:
// it reads only cells whose ENTIRE value parses as a source location or a
// same-file location list, and it can select only citations already present
// in the current document pool. It never scans request/prose, opens source,
// appends a citation, or infers a fact from a path. When the pool is partial,
// exact matches survive and mechanically guessed non-matching refs are
// removed; ordinary validation may then leave the row honestly uncited.
func normalizeItemCitationRefsByExactStructuredSourceLocationCells(doc *types.AnswerDocumentV2) int {
	if doc == nil || len(doc.Citations) == 0 {
		return 0
	}
	fixed := 0
	for bi := range doc.Blocks {
		for ii := range doc.Blocks[bi].Items {
			item := &doc.Blocks[bi].Items[ii]
			surfaces := preEmitExactStructuredSourceLocationCellSurfaces(*item)
			if len(surfaces) == 0 {
				continue
			}
			refs := make([]int, 0, len(surfaces))
			for _, surface := range surfaces {
				if ref, ok := preEmitUniqueCitationRefForSourceLocationSurface(doc.Citations, surface); ok {
					refs = append(refs, ref)
				}
			}
			refs = dedupPreEmitCitationRefs(refs)
			if preEmitCitationRefSetsEqual(types.AnswerBlockItemCitationRefs(*item), refs) {
				continue
			}
			types.SetAnswerBlockItemCitationRefs(item, refs)
			fixed++
		}
	}
	return fixed
}

func preEmitExactStructuredSourceLocationCellSurfaces(item types.AnswerBlockItem) []types.AnswerSourceLocationSurface {
	var out []types.AnswerSourceLocationSurface
	seen := map[string]bool{}
	for _, cell := range item.Cells {
		for _, surface := range preEmitExactSourceLocationCellList(cell) {
			key := strings.ToLower(strings.ReplaceAll(surface.File, `\`, `/`)) + ":" + strconv.Itoa(surface.LineStart)
			if surface.LineEnd > 0 && surface.LineEnd != surface.LineStart {
				key += "-" + strconv.Itoa(surface.LineEnd)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, surface)
		}
	}
	return out
}

func preEmitExactSourceLocationCellList(raw string) []types.AnswerSourceLocationSurface {
	raw = strings.Trim(strings.TrimSpace(raw), "`'\"")
	if raw == "" || strings.ContainsAny(raw, "\n\r") {
		return nil
	}
	// Parse a comma/semicolon list before the legacy single-surface parser.
	// That parser intentionally compresses a non-contiguous line list to its
	// first coordinate for backward-compatible display matching; citation-set
	// binding must retain every explicitly selected coordinate instead.
	if !strings.ContainsAny(raw, ",，、;；") {
		if surface, ok := types.ParseAnswerSourceLocationSurface(raw); ok {
			return []types.AnswerSourceLocationSurface{surface}
		}
		return nil
	}
	normalized := strings.ReplaceAll(raw, `\`, `/`)
	colon := strings.LastIndex(normalized, ":")
	if colon <= 0 || colon >= len(normalized)-1 {
		return nil
	}
	file := strings.TrimSpace(normalized[:colon])
	if !types.HasCodeOrConfigPathSuffix(file) {
		return nil
	}
	parts := strings.FieldsFunc(normalized[colon+1:], func(r rune) bool {
		return r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
	})
	if len(parts) < 2 {
		return nil
	}
	out := make([]types.AnswerSourceLocationSurface, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil
		}
		surface, ok := types.ParseAnswerSourceLocationSurface(file + ":" + part)
		if !ok {
			return nil
		}
		out = append(out, surface)
	}
	return out
}

func preEmitUniqueCitationRefForSourceLocationSurface(citations []types.Citation, surface types.AnswerSourceLocationSurface) (int, bool) {
	match := -1
	matchKey := ""
	for i, cit := range citations {
		if !types.AnswerSourceLocationSurfaceMatchesCitation(surface, cit) {
			continue
		}
		key := preEmitCitationLocationKey(cit)
		if key == "" {
			continue
		}
		if match >= 0 && key != matchKey {
			return -1, false
		}
		if match < 0 {
			match = i
			matchKey = key
		}
	}
	return match, match >= 0
}

func dedupPreEmitCitationRefs(refs []int) []int {
	out := make([]int, 0, len(refs))
	seen := map[int]bool{}
	for _, ref := range refs {
		if ref < 0 || seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	return out
}

func preEmitCitationRefSetsEqual(a, b []int) bool {
	a = dedupPreEmitCitationRefs(a)
	b = dedupPreEmitCitationRefs(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func preEmitExplicitCodeSurfacesFromItem(item types.AnswerBlockItem) []string {
	var out []string
	for _, surface := range []string{item.Label, item.Text} {
		out = append(out, preEmitBacktickCodeSurfaces(surface)...)
	}
	for _, cell := range item.Cells {
		out = append(out, preEmitBacktickCodeSurfaces(cell)...)
	}
	return dedupPreEmitStringCandidates(out)
}

func preEmitUniqueCitationRefForCodeSurfaces(citations []types.Citation, surfaces []string) (int, bool) {
	seen := -1
	for i, cit := range citations {
		if !preEmitCitationQuoteMatchesAnyCodeSurface(cit, surfaces) {
			continue
		}
		if seen >= 0 && seen != i {
			return -1, false
		}
		seen = i
	}
	return seen, seen >= 0
}

func preEmitCitationQuoteMatchesAnyCodeSurface(cit types.Citation, surfaces []string) bool {
	quote := strings.TrimSpace(cit.Quote)
	if quote == "" {
		return false
	}
	for _, surface := range surfaces {
		if preEmitCodeSurfaceAppearsVerbatim(surface, quote) ||
			types.CodeSurfaceAppearsAsToken(surface, quote) {
			return true
		}
	}
	return false
}

func containsBlockFacet(b types.AnswerBlock, facet types.AnswerFacetKind) bool {
	want := string(facet)
	for _, id := range b.FacetIDs {
		if strings.TrimSpace(id) == want {
			return true
		}
	}
	for _, cu := range b.ClaimUses {
		if strings.TrimSpace(cu.FacetID) == want {
			return true
		}
	}
	return false
}

func preEmitCitedEvidenceItems(ctx *types.BusContext, cit types.Citation) ([]types.EvidenceItem, bool) {
	return newPreEmitCheckContext(ctx).citedEvidenceItems(cit)
}

func preEmitCitedEvidenceFromPool(items []types.EvidenceItem, file string, line int) []types.EvidenceItem {
	var out []types.EvidenceItem
	for _, ev := range items {
		if ev.GroundingStatus == types.GroundingUngrounded {
			continue
		}
		if strings.TrimSpace(ev.Source) != file {
			continue
		}
		if line < ev.LineStart {
			continue
		}
		lineEnd := ev.LineEnd
		if lineEnd <= 0 {
			lineEnd = ev.LineStart
		}
		if line > lineEnd {
			continue
		}
		out = append(out, ev)
	}
	return out
}

func preEmitLabelMatchesAnyEvidenceEndpoint(label string, evidence []types.EvidenceItem) bool {
	for _, ev := range evidence {
		if preEmitLabelMatchesEvidenceEndpoint(label, ev) {
			return true
		}
	}
	return false
}

func preEmitDecoratedItemLabelMatchesAnyEvidenceEndpoint(label, text string, evidence []types.EvidenceItem) bool {
	for _, ev := range evidence {
		if preEmitDecoratedItemLabelMatchesEvidence(label, text, ev) {
			return true
		}
	}
	return false
}

func preEmitCandidateCitationLocationsForLabel(ctx *types.BusContext, label string, limit int) []string {
	return preEmitCandidateCitationLocationsForLabelWithContext(newPreEmitCheckContext(ctx), label, limit)
}

func preEmitCandidateCitationLocationsForLabelWithContext(pctx *preEmitCheckContext, label string, limit int) []string {
	if limit <= 0 {
		limit = 4
	}
	var out []string
	seen := make(map[string]bool)
	for _, ev := range pctx.evidenceItems() {
		if ev.GroundingStatus == types.GroundingUngrounded {
			continue
		}
		if !preEmitLabelMatchesEvidenceEndpoint(label, ev) {
			continue
		}
		file := strings.TrimSpace(ev.Source)
		if file == "" || ev.LineStart <= 0 {
			continue
		}
		loc := fmt.Sprintf("%s:%d", file, ev.LineStart)
		if seen[loc] {
			continue
		}
		seen[loc] = true
		out = append(out, loc)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func preEmitAlignedCandidateCitationLocationsForLabelWithContext(pctx *preEmitCheckContext, label, text string, limit int) []string {
	return preEmitFilterAlignedCandidateCitationLocations(pctx, label, text,
		preEmitCandidateCitationLocationsForLabelWithContext(pctx, label, limit), limit)
}

func preEmitAlignedCandidateCitationLocationsForAggregateItemWithContext(pctx *preEmitCheckContext, label, text string, limit int) []string {
	return preEmitFilterAlignedCandidateCitationLocations(pctx, label, text,
		preEmitCandidateCitationLocationsForAggregateItemWithContext(pctx, label, text, limit), limit)
}

func preEmitFilterAlignedCandidateCitationLocations(pctx *preEmitCheckContext, label, text string, locs []string, limit int) []string {
	if pctx == nil || len(locs) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 4
	}
	out := make([]string, 0, len(locs))
	seen := make(map[string]bool, len(locs))
	for _, loc := range locs {
		surface, ok := types.ParseAnswerSourceLocationSurface(loc)
		if !ok || surface.File == "" || surface.LineStart <= 0 {
			continue
		}
		cit := pctx.canonicalCitation(types.Citation{
			File:    surface.File,
			Line:    surface.LineStart,
			LineEnd: surface.LineEnd,
		})
		if !preEmitItemCitationAlignedWithContext(pctx, label, text, cit) {
			continue
		}
		key := preEmitCitationLocationKey(cit)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, loc)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func preEmitUniqueExactEndpointDefinitionCitationForLabelWithContext(pctx *preEmitCheckContext, label string) (types.Citation, bool) {
	if pctx == nil {
		return types.Citation{}, false
	}
	labelSurface := preEmitDefinitionCitationLabelBase(label)
	if preEmitCodeIdentityKey(labelSurface) == "" {
		return types.Citation{}, false
	}
	type candidate struct {
		cit   types.Citation
		score int
	}
	var candidates []candidate
	seen := map[string]bool{}
	for _, ev := range pctx.evidenceItems() {
		if ev.GroundingStatus == types.GroundingUngrounded || ev.Source == "" || ev.LineStart <= 0 {
			continue
		}
		if !preEmitEvidenceEndpointMatchesDefinitionLabel(ev, labelSurface) {
			continue
		}
		score := preEmitExactEndpointDefinitionScore(ev)
		if score <= 0 {
			continue
		}
		cit := pctx.canonicalCitation(types.Citation{File: ev.Source, Line: ev.LineStart})
		if cit.File == "" || cit.Line <= 0 {
			continue
		}
		key := preEmitCitationLocationKey(cit)
		if seen[key] {
			continue
		}
		seen[key] = true
		candidates = append(candidates, candidate{cit: cit, score: score})
	}
	if len(candidates) == 0 {
		return types.Citation{}, false
	}
	bestScore := 0
	for _, c := range candidates {
		if c.score > bestScore {
			bestScore = c.score
		}
	}
	var best []types.Citation
	for _, c := range candidates {
		if c.score == bestScore {
			best = append(best, c.cit)
		}
	}
	if len(best) != 1 {
		return types.Citation{}, false
	}
	return best[0], true
}

// preEmitCitationOwnsUniqueTypedDefinitionForLabel protects a stronger,
// model-selected definition coordinate from two weaker mechanical repair
// passes: body-token quote matching and label-only endpoint alignment. The
// fully-qualified lookup is preferred. When an evidence producer did not
// stamp the owner, a qualified display label may fall back to its member only
// if the evidence pool contains exactly one grounded definition start for
// that member and the current citation names that exact start. This is a
// monotone preservation rule: it never selects a new citation or concludes
// that an unproved owner exists.
func preEmitCitationOwnsUniqueTypedDefinitionForLabel(pctx *preEmitCheckContext, label string, cit types.Citation) bool {
	if pctx == nil || strings.TrimSpace(label) == "" || strings.TrimSpace(cit.File) == "" || cit.Line <= 0 {
		return false
	}
	if definition, ok := preEmitUniqueExactEndpointDefinitionCitationForLabelWithContext(pctx, label); ok &&
		preEmitCitationSameLocation(cit, definition) {
		return true
	}
	_, member, qualified := preEmitQualifiedCodeSurfaceParts(preEmitDefinitionCitationLabelBase(label))
	if !qualified || preEmitCodeIdentityKey(member) == "" {
		return false
	}
	type location struct {
		cit types.Citation
	}
	var candidates []location
	seen := map[string]bool{}
	for _, ev := range pctx.evidenceItems() {
		if ev.GroundingStatus == types.GroundingUngrounded || ev.AnchorKind != types.AnchorDefinition ||
			ev.Source == "" || ev.LineStart <= 0 || !preEmitEvidenceEndpointSupportsToken(ev, member) {
			continue
		}
		candidate := pctx.canonicalCitation(types.Citation{File: ev.Source, Line: ev.LineStart})
		key := preEmitCitationLocationKey(candidate)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		candidates = append(candidates, location{cit: candidate})
	}
	return len(candidates) == 1 && preEmitCitationSameLocation(cit, candidates[0].cit)
}

// preEmitEvidenceEndpointMatchesDefinitionLabel compares already-typed code
// identities using the shared cross-language segment contract. A source
// evidence row may name Rust `collect_files` while the answer presents
// `walker::collect_files`, or may use the corresponding Java/C++/ArkTS/
// Cangjie qualified spelling. Qualified labels additionally require their
// owner to be present in typed evidence, the source path, or an exact source
// surface; a bare same-name tail cannot prove an arbitrary owner. The
// definition score and uniqueness check above still fail closed on overloads
// or same-name declarations.
func preEmitEvidenceEndpointMatchesDefinitionLabel(ev types.EvidenceItem, label string) bool {
	label = strings.TrimSpace(label)
	if label == "" {
		return false
	}
	if matched, handled := preEmitQualifiedCodeSurfaceMatchesEvidence(label, ev); handled {
		return matched
	}
	for _, endpoint := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
		endpoint = strings.TrimSpace(endpoint)
		if endpoint != "" && types.AnswerCodeIdentitySurfacesCompatible(label, endpoint) {
			return true
		}
	}
	return false
}

func preEmitDefinitionCitationLabelBase(label string) string {
	label = strings.TrimSpace(label)
	if base, _, ok := types.AnswerAggregateDecoratedLabelParts(label); ok {
		return strings.TrimSpace(base)
	}
	return label
}

func preEmitEvidenceExactEndpointKeyMatches(ev types.EvidenceItem, labelKey string) bool {
	if labelKey == "" {
		return false
	}
	for _, endpoint := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
		if preEmitCodeIdentityKey(endpoint) == labelKey {
			return true
		}
	}
	return false
}

func preEmitExactEndpointDefinitionScore(ev types.EvidenceItem) int {
	switch ev.AnchorKind {
	case types.AnchorDefinition:
		if ev.Kind == types.EvidenceDirect || ev.Kind == types.EvidenceRegistration {
			return 100
		}
		return 90
	case types.AnchorInitializer, types.AnchorAssignment, types.AnchorImport:
		if ev.Kind == types.EvidenceDirect || ev.Kind == types.EvidenceRegistration {
			return 70
		}
		return 60
	default:
		if ev.Kind == types.EvidenceDirect || ev.Kind == types.EvidenceRegistration {
			return 40
		}
		return 0
	}
}

func preEmitCandidateCitationLocationsForAggregateItem(ctx *types.BusContext, label, text string, limit int) []string {
	return preEmitCandidateCitationLocationsForAggregateItemWithContext(newPreEmitCheckContext(ctx), label, text, limit)
}

func preEmitCandidateCitationLocationsForAggregateItemWithContext(pctx *preEmitCheckContext, label, text string, limit int) []string {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return nil
	}
	pctx = pctx.forAutomaticSourceCitation()
	if limit <= 0 {
		limit = 4
	}
	var out []string
	seen := make(map[string]bool)
	add := func(file string, line int) {
		file = pctx.canonicalPath(file)
		if file == "" || line <= 0 || len(out) >= limit {
			return
		}
		loc := fmt.Sprintf("%s:%d", file, line)
		key := strings.ToLower(strings.ReplaceAll(loc, `\`, `/`))
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, loc)
	}
	for _, ref := range pctx.principalAggregateMemberSetFactRefsForCheck() {
		fact := ref.Fact
		for idx, member := range fact.Members {
			if !preEmitAggregateMemberLabelTextMatches(label, text, member) {
				continue
			}
			if source, line, kind, ok := preEmitAggregateMemberSupportLocationClassified(fact, idx, member); ok {
				if kind != preEmitAggregateSupportExplicit &&
					!preEmitAggregateMemberCanUseInferredSupportRef(member) &&
					!preEmitCitationLocationHasAggregateMemberEvidenceSupport(pctx, member, source, line) {
					continue
				}
				add(source, line)
			}
			for _, ev := range pctx.evidenceItems() {
				if ev.GroundingStatus == types.GroundingUngrounded || ev.Source == "" || ev.LineStart <= 0 {
					continue
				}
				if preEmitEvidenceSupportsAggregateMemberCitation(ev, member) {
					add(ev.Source, ev.LineStart)
				}
			}
		}
	}
	return out
}

func preEmitCitationSupportsAggregateItem(ctx *types.BusContext, label, text string, cit types.Citation) bool {
	return preEmitCitationSupportsAggregateItemWithContext(newPreEmitCheckContext(ctx), label, text, cit)
}

func preEmitCitationSupportsAggregateItemWithContext(pctx *preEmitCheckContext, label, text string, cit types.Citation) bool {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return false
	}
	cit = pctx.canonicalCitation(cit)
	label = strings.TrimSpace(label)
	text = strings.TrimSpace(text)
	if label == "" && text == "" {
		return false
	}
	for _, ref := range pctx.principalAggregateMemberSetFactRefsForCheck() {
		fact := ref.Fact
		for idx, member := range fact.Members {
			if !preEmitAggregateMemberLabelTextMatches(label, text, member) {
				continue
			}
			if preEmitAggregateMemberCitationMatchesExplicit(fact, idx, member, cit) {
				return true
			}
			aggregateCitationMatches := preEmitAggregateMemberCitationMatches(fact, idx, member, cit)
			evidence, found := pctx.citedEvidenceItems(cit)
			if aggregateCitationMatches && !found {
				return true
			}
			if !found {
				continue
			}
			if aggregateCitationMatches {
				if preEmitAggregateMemberCanUseInferredSupportRef(member) {
					return true
				}
				for _, ev := range evidence {
					if preEmitEvidenceSupportsAggregateMemberCitation(ev, member) {
						return true
					}
				}
				continue
			}
			for _, ev := range evidence {
				if preEmitEvidenceSupportsAggregateMemberCitation(ev, member) {
					return true
				}
			}
		}
	}
	return false
}

func preEmitLabelMatchesEvidenceEndpoint(label string, ev types.EvidenceItem) bool {
	if preEmitDecoratedLabelMatchesEvidence(label, ev) {
		return true
	}
	if matched, handled := preEmitDisplayLabelCodeSurfacesMatchEvidence(label, ev); handled {
		return matched
	}
	if matched, handled := preEmitQualifiedCodeSurfaceMatchesEvidence(label, ev); handled {
		return matched
	}
	if _, _, ok := types.AnswerAggregateDecoratedLabelParts(label); ok {
		return false
	}
	for _, endpoint := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
		if preEmitCodeSurfaceMatches(label, endpoint) {
			return true
		}
	}
	for _, term := range ev.SurfaceTerms {
		if preEmitCodeSurfaceAppearsVerbatim(label, term) {
			return true
		}
	}
	if preEmitCodeSurfaceAppearsVerbatim(label, ev.Snippet) {
		return true
	}
	return false
}

func preEmitLabelNeedsCitationAlignment(label string) bool {
	label = strings.TrimSpace(label)
	if label == "" {
		return false
	}
	if types.IsCodeIdentitySurface(label) {
		return true
	}
	base, _, ok := types.AnswerAggregateDecoratedLabelParts(label)
	if ok && types.IsCodeIdentitySurface(base) {
		return true
	}
	return len(preEmitExplicitDisplayCodeSurfaces(label)) > 0
}

func preEmitDecoratedLabelMatchesEvidence(label string, ev types.EvidenceItem) bool {
	base, qualifier, ok := types.AnswerAggregateDecoratedLabelParts(label)
	if !ok {
		return false
	}
	if !preEmitEvidenceEndpointSupportsToken(ev, base) {
		return false
	}
	return preEmitEvidenceSupportsDecoratorQualifier(ev, qualifier)
}

func preEmitDecoratedItemLabelMatchesEvidence(label, text string, ev types.EvidenceItem) bool {
	base, qualifier, ok := types.AnswerAggregateDecoratedLabelParts(label)
	if !ok {
		return false
	}
	if !preEmitEvidenceEndpointSupportsToken(ev, base) {
		return false
	}
	if preEmitEvidenceSupportsDecoratorQualifier(ev, qualifier) {
		return true
	}
	// Parenthetical qualifiers on ordered-list/table item labels are
	// often reader-facing disambiguators ("fast path", "retry", "slow
	// path"), not source-code identifiers. Once the code identity before
	// the parenthesis is grounded by the cited evidence, treat non-code
	// qualifiers as display context instead of forcing an LLM retry just
	// because the exact prose is not present on the source line. Code-like
	// qualifiers ("subject", "SubExplorer", "Foo.Bar") still need evidence
	// support so scoped same-name symbols do not drift.
	if types.IsCodeIdentitySurface(qualifier) || len(preEmitExplicitDisplayCodeSurfaces(qualifier)) > 0 {
		return false
	}
	return true
}

func preEmitEvidenceSupportsDecoratorQualifier(ev types.EvidenceItem, qualifier string) bool {
	parts := preEmitDecoratorQualifierParts(qualifier)
	if len(parts) == 0 {
		return false
	}
	// A single qualifier is usually a package/type/scope disambiguator
	// ("Score (subject)", "New (Classifier)") and must be grounded by the
	// cited line or source path. Multi-part qualifiers often describe method
	// families ("Engine (New + Submit/Apply)") and are enforced by relation
	// left-scope matching when present, not by requiring all siblings on one
	// definition line.
	if len(parts) > 1 {
		for _, part := range parts {
			if preEmitEvidenceEndpointSupportsToken(ev, part) ||
				preEmitPathSegmentsSupportToken(ev.Source, part) ||
				preEmitEvidenceTextContainsQualifier(ev, part) {
				return true
			}
		}
		return true
	}
	part := parts[0]
	return preEmitEvidenceEndpointSupportsToken(ev, part) ||
		preEmitPathSegmentsSupportToken(ev.Source, part) ||
		preEmitEvidenceTextContainsQualifier(ev, part)
}

func preEmitEvidenceTextContainsQualifier(ev types.EvidenceItem, qualifier string) bool {
	qualifier = strings.TrimSpace(qualifier)
	if qualifier == "" {
		return false
	}
	if preEmitCodeSurfaceAppearsVerbatim(qualifier, ev.Snippet) ||
		preEmitEvidenceLoadBearingSummaryContainsCodeSurface(ev, qualifier) {
		return true
	}
	if preEmitTextContainsLoose(ev.Snippet, qualifier) ||
		preEmitEvidenceLoadBearingSummaryContainsLoose(ev, qualifier) {
		return true
	}
	return preEmitSurfaceTermsSupportToken(ev.SurfaceTerms, qualifier)
}

func preEmitEvidenceLoadBearingSummaryContainsCodeSurface(ev types.EvidenceItem, surface string) bool {
	return ev.LoadBearingSummary && preEmitCodeSurfaceAppearsVerbatim(surface, ev.Summary)
}

func preEmitEvidenceLoadBearingSummaryContainsLoose(ev types.EvidenceItem, needle string) bool {
	return ev.LoadBearingSummary && preEmitTextContainsLoose(ev.Summary, needle)
}

func preEmitSurfaceTermsSupportToken(terms []string, token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	for _, term := range terms {
		if preEmitCodeSurfaceAppearsVerbatim(token, term) || preEmitTextContainsLoose(term, token) {
			return true
		}
	}
	return false
}

func preEmitTextContainsLoose(text, needle string) bool {
	text = strings.TrimSpace(text)
	needle = strings.TrimSpace(needle)
	if text == "" || needle == "" {
		return false
	}
	if strings.Contains(text, needle) {
		return true
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(needle))
}

func preEmitDecoratorQualifierParts(qualifier string) []string {
	qualifier = strings.TrimSpace(qualifier)
	if qualifier == "" {
		return nil
	}
	raw := strings.FieldsFunc(qualifier, func(r rune) bool {
		switch r {
		case '/', '+', ',', '，', '、', '&', '|':
			return true
		default:
			return false
		}
	})
	var out []string
	for _, part := range raw {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func preEmitDisplayLabelCodeSurfacesMatchEvidence(label string, ev types.EvidenceItem) (bool, bool) {
	if types.IsCodeIdentitySurface(strings.TrimSpace(label)) {
		return false, false
	}
	surfaces := preEmitExplicitDisplayCodeSurfaces(label)
	if len(surfaces) == 0 {
		return false, false
	}
	for _, surface := range surfaces {
		if preEmitCodeSurfaceMatchesEvidence(surface, ev) {
			return true, true
		}
	}
	return false, true
}

func preEmitExplicitDisplayCodeSurfaces(label string) []string {
	label = strings.TrimSpace(label)
	if label == "" {
		return nil
	}
	var out []string
	if base, qualifier, ok := types.AnswerAggregateDecoratedLabelParts(label); ok &&
		(!types.IsCodeIdentitySurface(base) || preEmitDecoratedBaseLooksDisplayProse(base)) {
		out = appendCodeIdentitySurface(out, qualifier)
		for _, part := range preEmitDecoratorQualifierParts(qualifier) {
			out = appendCodeIdentitySurface(out, part)
		}
	}
	for _, surface := range preEmitBacktickCodeSurfaces(label) {
		out = appendCodeIdentitySurface(out, surface)
	}
	return out
}

func preEmitBacktickCodeSurfaces(label string) []string {
	var out []string
	for {
		start := strings.Index(label, "`")
		if start < 0 {
			return out
		}
		rest := label[start+1:]
		end := strings.Index(rest, "`")
		if end < 0 {
			return out
		}
		out = append(out, rest[:end])
		label = rest[end+1:]
	}
}

func appendCodeIdentitySurface(out []string, surface string) []string {
	surface = strings.Trim(strings.TrimSpace(surface), "`'\" ")
	if surface == "" || !types.IsCodeIdentitySurface(surface) {
		return out
	}
	key := strings.ToLower(surface)
	for _, existing := range out {
		if strings.ToLower(existing) == key {
			return out
		}
	}
	return append(out, surface)
}

func preEmitDecoratedBaseLooksDisplayProse(base string) bool {
	base = strings.TrimSpace(base)
	if base == "" {
		return false
	}
	for _, r := range base {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return true
		}
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func preEmitCodeSurfaceMatchesEvidence(surface string, ev types.EvidenceItem) bool {
	if matched, handled := preEmitQualifiedCodeSurfaceMatchesEvidence(surface, ev); handled {
		return matched
	}
	for _, endpoint := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
		if preEmitCodeSurfaceMatches(surface, endpoint) {
			return true
		}
	}
	for _, term := range ev.SurfaceTerms {
		if preEmitCodeSurfaceAppearsVerbatim(surface, term) {
			return true
		}
	}
	return preEmitCodeSurfaceAppearsVerbatim(surface, ev.Snippet)
}

func preEmitQualifiedCodeSurfaceMatchesEvidence(surface string, ev types.EvidenceItem) (bool, bool) {
	owner, member, ok := preEmitQualifiedCodeSurfaceParts(surface)
	if !ok {
		return false, false
	}
	if preEmitEvidenceEndpointSupportsExactSurface(ev, surface) {
		return true, true
	}
	if preEmitEvidenceLoadBearingSummaryContainsCodeSurface(ev, surface) &&
		preEmitEvidenceEndpointSupportsToken(ev, member) &&
		preEmitQualifiedOwnerSupportedByEvidence(ev, owner, member) {
		return true, true
	}
	ownerOK := preEmitQualifiedOwnerSupportedByEvidence(ev, owner, member)
	memberOK := preEmitEvidenceEndpointSupportsToken(ev, member) ||
		preEmitCodeSurfaceAppearsVerbatim(member, ev.Snippet) ||
		preEmitPathSegmentsSupportToken(ev.Source, member)
	return ownerOK && memberOK, true
}

func preEmitQualifiedOwnerSupportedByEvidence(ev types.EvidenceItem, owner, member string) bool {
	if preEmitEvidenceEndpointSupportsToken(ev, owner) ||
		preEmitCodeSurfaceAppearsVerbatim(owner, ev.Snippet) {
		return true
	}
	if !preEmitPathSegmentsSupportToken(ev.Source, owner) {
		return false
	}
	return !preEmitEvidenceSnippetConflictsWithQualifiedOwner(ev.Snippet, owner, member)
}

func preEmitEvidenceSnippetConflictsWithQualifiedOwner(snippet, owner, member string) bool {
	snippet = strings.TrimSpace(snippet)
	if snippet == "" || !preEmitCodeSurfaceAppearsVerbatim(member, snippet) ||
		preEmitCodeSurfaceAppearsVerbatim(owner, snippet) {
		return false
	}
	recvOwner := preEmitGoReceiverOwnerForMethodSnippet(snippet, member)
	return recvOwner != "" && preEmitCodeIdentityKey(recvOwner) != preEmitCodeIdentityKey(owner)
}

func preEmitGoReceiverOwnerForMethodSnippet(snippet, member string) string {
	snippet = strings.TrimSpace(snippet)
	member = strings.Trim(strings.TrimSpace(member), "`'\" ")
	if snippet == "" || member == "" || !strings.HasPrefix(snippet, "func (") {
		return ""
	}
	closeIdx := strings.Index(snippet, ")")
	if closeIdx <= len("func (") {
		return ""
	}
	receiver := strings.TrimSpace(snippet[len("func ("):closeIdx])
	fields := strings.Fields(receiver)
	if len(fields) == 0 {
		return ""
	}
	owner := strings.Trim(strings.TrimSpace(fields[len(fields)-1]), "*")
	rest := strings.TrimSpace(snippet[closeIdx+1:])
	if !strings.HasPrefix(rest, member) {
		return ""
	}
	return owner
}

func preEmitCitationEnclosingFunctionSupportsLabel(label string, cit types.Citation) bool {
	fn := strings.TrimSpace(cit.EnclosingFunction)
	if fn == "" {
		return false
	}
	if preEmitEnclosingFunctionSurfaceMatches(label, fn) {
		return true
	}
	for _, surface := range preEmitExplicitDisplayCodeSurfaces(label) {
		if preEmitEnclosingFunctionSurfaceMatches(surface, fn) {
			return true
		}
	}
	return false
}

func preEmitCitationEnclosingFunctionConflictsWithQualifiedLabel(label string, cit types.Citation) bool {
	_, member, qualified := preEmitQualifiedCodeSurfaceParts(label)
	if !qualified {
		return false
	}
	fn := preEmitNormalizeCallableSurface(cit.EnclosingFunction)
	if fn == "" || preEmitEnclosingFunctionSurfaceMatches(label, fn) {
		return false
	}
	_, fnMember, fnQualified := preEmitQualifiedCodeSurfaceParts(fn)
	return fnQualified && preEmitCodeIdentityKey(fnMember) == preEmitCodeIdentityKey(member)
}

func preEmitEnclosingFunctionSurfaceMatches(surface, fn string) bool {
	surface = preEmitNormalizeCallableSurface(surface)
	fn = preEmitNormalizeCallableSurface(fn)
	if surface == "" || fn == "" || !types.IsCodeIdentitySurface(surface) || !types.IsCodeIdentitySurface(fn) {
		return false
	}
	if strings.EqualFold(surface, fn) {
		return true
	}
	owner, member, qualified := preEmitQualifiedCodeSurfaceParts(surface)
	fnOwner, fnMember, fnQualified := preEmitQualifiedCodeSurfaceParts(fn)
	if qualified {
		return fnQualified &&
			preEmitCodeIdentityKey(owner) == preEmitCodeIdentityKey(fnOwner) &&
			preEmitCodeIdentityKey(member) == preEmitCodeIdentityKey(fnMember)
	}
	if fnQualified {
		return preEmitCodeIdentityKey(surface) == preEmitCodeIdentityKey(fnMember)
	}
	return preEmitCodeIdentityKey(surface) == preEmitCodeIdentityKey(fn)
}

func preEmitNormalizeCallableSurface(surface string) string {
	surface = strings.Trim(strings.TrimSpace(surface), "`'\" ")
	if surface == "" {
		return ""
	}
	if strings.HasPrefix(surface, "(*") {
		if idx := strings.Index(surface, ")."); idx > 0 {
			recv := strings.Trim(strings.TrimSpace(surface[1:idx]), "* ")
			if recv != "" {
				return recv + surface[idx+1:]
			}
		}
	}
	if strings.HasPrefix(surface, "(") {
		if idx := strings.Index(surface, ")."); idx > 0 {
			recv := strings.TrimSpace(surface[1:idx])
			if recv != "" {
				return recv + surface[idx+1:]
			}
		}
	}
	return strings.TrimPrefix(surface, "*")
}

func preEmitEvidenceEndpointSupportsExactSurface(ev types.EvidenceItem, surface string) bool {
	surface = strings.TrimSpace(surface)
	if surface == "" {
		return false
	}
	for _, endpoint := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
		if strings.EqualFold(strings.TrimSpace(endpoint), surface) {
			return true
		}
	}
	for _, term := range ev.SurfaceTerms {
		if preEmitCodeSurfaceAppearsVerbatim(surface, term) {
			return true
		}
	}
	return preEmitCodeSurfaceAppearsVerbatim(surface, ev.Snippet)
}

func preEmitQualifiedCodeSurfaceParts(surface string) (owner string, member string, ok bool) {
	surface = strings.Trim(strings.TrimSpace(surface), "`'\" ")
	if surface == "" || !types.IsCodeIdentitySurface(surface) {
		return "", "", false
	}
	if _, ok := types.ParseAnswerSourceLocationSurface(surface); ok {
		return "", "", false
	}
	if _, ok := types.ParseAnswerFilePathSurface(surface); ok {
		return "", "", false
	}
	if strings.Count(surface, "::") == 1 && !strings.Contains(surface, "/") {
		parts := strings.Split(surface, "::")
		owner = strings.TrimSpace(parts[0])
		member = strings.TrimSpace(parts[1])
	} else if strings.Count(surface, ".") == 1 && !strings.Contains(surface, "/") {
		parts := strings.Split(surface, ".")
		owner = strings.TrimSpace(parts[0])
		member = strings.TrimSpace(parts[1])
	} else {
		return "", "", false
	}
	if owner == "" || member == "" || !types.IsCodeIdentitySurface(owner) || !types.IsCodeIdentitySurface(member) {
		return "", "", false
	}
	return owner, member, true
}

func preEmitCodeSurfaceAppearsVerbatim(label, text string) bool {
	label = strings.TrimSpace(label)
	text = strings.TrimSpace(text)
	if label == "" || text == "" || !types.IsCodeIdentitySurface(label) {
		return false
	}
	return types.CodeSurfaceAppearsAsToken(label, text)
}

func preEmitCodeSurfaceMatches(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if strings.EqualFold(a, b) {
		return true
	}
	aTail := types.NormalizedSurfaceSymbolTail(a)
	bTail := types.NormalizedSurfaceSymbolTail(b)
	return aTail != "" && bTail != "" && strings.EqualFold(aTail, bTail)
}

func preCheckModelSurfaceTerms(doc *types.AnswerDocumentV2, ctx *types.BusContext) []emitFixHint {
	if doc == nil || ctx == nil {
		return nil
	}
	evidence := modelSurfaceTermEvidenceForDocument(ctx, doc)
	if len(evidence) == 0 {
		return nil
	}
	var hints []emitFixHint
	for _, b := range doc.Blocks {
		if b.Kind != types.BlockOrderedList && b.Kind != types.BlockBulletList && b.Kind != types.BlockTable {
			continue
		}
		for _, it := range b.Items {
			if it.CitationRef < 0 || it.CitationRef >= len(doc.Citations) {
				continue
			}
			cite := doc.Citations[it.CitationRef]
			missing := missingSurfaceTermsForItem(it, cite, evidence)
			if b.Kind == types.BlockTable && strings.TrimSpace(b.Text) != "" {
				missing = removeSurfaceTermsVisibleInText(missing, b.Text)
			}
			if len(missing) == 0 {
				continue
			}
			field := fmt.Sprintf("blocks[id=%q].items[id=%q].label/text/cells", b.ID, it.ID)
			if strings.TrimSpace(it.ID) == "" {
				field = fmt.Sprintf("blocks[id=%q].items[].label/text/cells", b.ID)
			}
			hints = append(hints, emitFixHint{
				Field: field,
				ExpectedShape: "include these model-emitted surface_terms in the cited item label, text, or table cells: " +
					strings.Join(missing, ", "),
				Reason: "the investigation explicitly structured these source-visible labels; preserve them when they are relevant to the visible answer instead of relying on final answer synthesis to infer them.",
			})
		}
	}
	return hints
}

func materializeRequiredModelSurfaceTerms(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	// Compatibility no-op. Missing terms remain typed advisories from
	// preCheckModelSurfaceTerms; inserting them into item text or a markdown
	// table would edit the model's visible answer.
	return 0
}

func removeSurfaceTermsVisibleInText(terms []string, text string) []string {
	if len(terms) == 0 {
		return nil
	}
	out := make([]string, 0, len(terms))
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if term == "" || principalSupportSurfaceTermAppears(term, text) {
			continue
		}
		out = appendMissingSurfaceTerms(out, []string{term})
	}
	return out
}

func materializeRequiredModelSurfaceTermsIntoMarkdownTable(
	block *types.AnswerBlock,
	doc *types.AnswerDocumentV2,
	ctx *types.BusContext,
	evidence []types.EvidenceItem,
) int {
	if block == nil || doc == nil || len(evidence) == 0 || len(block.Items) == 0 {
		return 0
	}
	table, ok := parsePreEmitMarkdownTable(block.Text)
	if !ok {
		return 0
	}
	patchesByLine := make(map[int][]string)
	for _, item := range block.Items {
		if item.CitationRef < 0 || item.CitationRef >= len(doc.Citations) {
			continue
		}
		cite := doc.Citations[item.CitationRef]
		missing := requiredVisibleSurfaceTermsForItem(missingSurfaceTermsForItem(item, cite, evidence))
		if len(missing) == 0 {
			continue
		}
		lineIdx, ok := markdownTableUniqueRowForSurfaceTermItem(table, item)
		if !ok {
			continue
		}
		patchesByLine[lineIdx] = appendMissingSurfaceTerms(patchesByLine[lineIdx], missing)
	}
	if len(patchesByLine) == 0 {
		return 0
	}
	label := "Verified labels"
	if principalEnumerationPrefersZH(ctx) {
		label = "已验证标签"
	}
	changed, patched := materializeSurfaceTermsIntoMarkdownTableText(table, label, patchesByLine)
	if !changed {
		return 0
	}
	block.Text = patched
	return len(patchesByLine)
}

type preEmitMarkdownTable struct {
	lines     []string
	headerIdx int
	separator int
	rows      map[int][]string
}

func parsePreEmitMarkdownTable(text string) (preEmitMarkdownTable, bool) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i+1 < len(lines); i++ {
		header := principalEnumerationMarkdownTableCells(lines[i])
		if len(header) < 2 {
			continue
		}
		if !isPreEmitMarkdownTableSeparatorLine(lines[i+1]) {
			continue
		}
		rows := make(map[int][]string)
		for j := i + 2; j < len(lines); j++ {
			cells := principalEnumerationMarkdownTableCells(lines[j])
			if len(cells) < 2 {
				continue
			}
			rows[j] = cells
		}
		if len(rows) == 0 {
			continue
		}
		return preEmitMarkdownTable{
			lines:     lines,
			headerIdx: i,
			separator: i + 1,
			rows:      rows,
		}, true
	}
	return preEmitMarkdownTable{}, false
}

func isPreEmitMarkdownTableSeparatorLine(line string) bool {
	cells := principalEnumerationMarkdownTableCells(line)
	if len(cells) < 2 {
		return false
	}
	return principalEnumerationMarkdownSeparatorRow(cells)
}

func markdownTableUniqueRowForSurfaceTermItem(table preEmitMarkdownTable, item types.AnswerBlockItem) (int, bool) {
	label := strings.TrimSpace(item.Label)
	if label == "" {
		return 0, false
	}
	matched := -1
	for idx, cells := range table.rows {
		if !markdownTableRowMatchesSurfaceTermItem(cells, label) {
			continue
		}
		if matched >= 0 {
			return 0, false
		}
		matched = idx
	}
	return matched, matched >= 0
}

func markdownTableRowMatchesSurfaceTermItem(cells []string, label string) bool {
	label = strings.TrimSpace(label)
	if label == "" {
		return false
	}
	for _, cell := range cells {
		if principalSupportSurfacesOverlap(label, cell) ||
			preEmitAggregateScalarValueAppears(label, cell) ||
			preEmitAggregateScalarValueAppears(cell, label) {
			return true
		}
	}
	return false
}

func materializeSurfaceTermsIntoMarkdownTableText(table preEmitMarkdownTable, columnLabel string, patchesByLine map[int][]string) (bool, string) {
	if len(patchesByLine) == 0 || len(table.lines) == 0 {
		return false, ""
	}
	header := principalEnumerationMarkdownTableCells(table.lines[table.headerIdx])
	if len(header) < 2 {
		return false, ""
	}
	targetCol := preEmitMarkdownTableColumnIndex(header, columnLabel)
	if targetCol < 0 {
		header = append(header, columnLabel)
		targetCol = len(header) - 1
		table.lines[table.headerIdx] = formatPreEmitMarkdownTableRow(header)
		table.lines[table.separator] = formatPreEmitMarkdownTableSeparator(len(header))
	}
	changed := false
	for idx, cells := range table.rows {
		terms := patchesByLine[idx]
		if len(terms) == 0 {
			continue
		}
		for len(cells) < len(header) {
			cells = append(cells, "")
		}
		next := appendMissingMarkdownCellTerms(cells[targetCol], terms)
		if next == cells[targetCol] {
			continue
		}
		cells[targetCol] = next
		table.lines[idx] = formatPreEmitMarkdownTableRow(cells)
		changed = true
	}
	if !changed && targetCol == len(header)-1 {
		return false, ""
	}
	return changed, strings.Join(table.lines, "\n")
}

func preEmitMarkdownTableColumnIndex(header []string, label string) int {
	want := strings.ToLower(strings.TrimSpace(label))
	for idx, raw := range header {
		if strings.ToLower(strings.TrimSpace(raw)) == want {
			return idx
		}
	}
	return -1
}

func formatPreEmitMarkdownTableRow(cells []string) string {
	out := make([]string, len(cells))
	for i, cell := range cells {
		out[i] = strings.TrimSpace(cell)
	}
	return "| " + strings.Join(out, " | ") + " |"
}

func formatPreEmitMarkdownTableSeparator(cols int) string {
	if cols <= 0 {
		return ""
	}
	parts := make([]string, cols)
	for i := range parts {
		parts[i] = "---"
	}
	return "|" + strings.Join(parts, "|") + "|"
}

func appendMissingMarkdownCellTerms(cell string, terms []string) string {
	cell = strings.TrimSpace(cell)
	missing := make([]string, 0, len(terms))
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if term == "" || principalSupportSurfaceTermAppears(term, cell) {
			continue
		}
		missing = appendMissingSurfaceTerms(missing, []string{term})
	}
	if len(missing) == 0 {
		return cell
	}
	if cell == "" {
		return strings.Join(missing, ", ")
	}
	return cell + "; " + strings.Join(missing, ", ")
}

func appendMissingSurfaceTerms(dst []string, src []string) []string {
	seen := make(map[string]bool, len(dst)+len(src))
	out := make([]string, 0, len(dst)+len(src))
	for _, term := range append(dst, src...) {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		key := strings.ToLower(term)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, term)
	}
	return out
}

func requiredVisibleSurfaceTermsForItem(terms []string) []string {
	if len(terms) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, raw := range terms {
		term := strings.TrimSpace(raw)
		if term == "" || surfaceTermLooksLikePathOrFilename(term) {
			continue
		}
		key := strings.ToLower(term)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, term)
	}
	return out
}

func surfaceTermLooksLikePathOrFilename(term string) bool {
	term = strings.TrimSpace(strings.Trim(term, "`'\""))
	if term == "" {
		return false
	}
	if types.SurfaceTermLooksLikeSourcePathReference(term) {
		return true
	}
	term = strings.ReplaceAll(term, `\`, `/`)
	if strings.Contains(term, "/") {
		return filepath.Ext(term) != ""
	}
	ext := filepath.Ext(term)
	return ext != "" && types.IsCodeOrConfigPathExtension(ext)
}

func materializeSurfaceTermsIntoItem(item *types.AnswerBlockItem, terms []string) bool {
	if item == nil || len(terms) == 0 {
		return false
	}
	suffix := strings.Join(terms, ", ")
	if len(item.Cells) > 0 {
		idx := len(item.Cells) - 1
		item.Cells[idx] = appendSurfaceTermSuffix(item.Cells[idx], suffix)
		return true
	}
	item.Text = appendSurfaceTermSuffix(item.Text, suffix)
	return true
}

func appendSurfaceTermSuffix(text, suffix string) string {
	text = strings.TrimSpace(text)
	suffix = strings.TrimSpace(suffix)
	if suffix == "" {
		return text
	}
	if text == "" {
		return suffix
	}
	trimmed := strings.TrimRight(text, " \t\r\n.")
	if strings.Contains(strings.ToLower(trimmed), strings.ToLower(suffix)) {
		return text
	}
	return trimmed + "; " + suffix
}

func modelSurfaceTermEvidence(ctx *types.BusContext) []types.EvidenceItem {
	var pool []types.EvidenceItem
	if ctx != nil && ctx.Mutable != nil {
		pool = append(pool, ctx.Mutable.EmittedEvidence()...)
		pool = append(pool, sourceInventorySurfaceTermEvidence(types.SourceInventoryObservationFromMutable(ctx.Mutable))...)
	}
	if ctx != nil {
		pool = append(pool, ctx.EvidenceItems...)
	}
	return dedupeModelSurfaceTermEvidence(pool)
}

func modelSurfaceTermEvidenceForDocument(ctx *types.BusContext, doc *types.AnswerDocumentV2) []types.EvidenceItem {
	pool := modelSurfaceTermEvidence(ctx)
	pool = append(pool, currentSourceMetadataSurfaceTermEvidence(ctx, doc)...)
	return dedupeModelSurfaceTermEvidence(pool)
}

func dedupeModelSurfaceTermEvidence(pool []types.EvidenceItem) []types.EvidenceItem {
	out := make([]types.EvidenceItem, 0, len(pool))
	seen := make(map[string]bool, len(pool))
	for _, ev := range pool {
		if len(ev.SurfaceTerms) == 0 {
			continue
		}
		if ev.Producer != EmitEvidenceProducer &&
			ev.Producer != "source_inventory_observation" &&
			ev.Producer != "current_source_metadata" {
			continue
		}
		key := ev.ID
		if key == "" {
			key = ev.Source + "\x00" + fmt.Sprint(ev.LineStart) + "\x00" + strings.Join(ev.SurfaceTerms, "\x00")
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ev)
	}
	return out
}

func currentSourceMetadataSurfaceTermEvidence(ctx *types.BusContext, doc *types.AnswerDocumentV2) []types.EvidenceItem {
	if ctx == nil || doc == nil || len(doc.Citations) == 0 {
		return nil
	}
	// Same gates as the citation-quote normalizer: observation-only runs
	// never read current source, and runtime-artifact citations are
	// provenance rather than source files (customer OOM 2026-07-03).
	if ctx.AnalysisIR != nil && ctx.AnalysisIR.RequestModel.ExternalObservationPolicy.ExcludesCurrentSource() {
		return nil
	}
	repoRoot := strings.TrimSpace(ctx.RepoRoot)
	if repoRoot == "" && ctx.Mutable != nil {
		repoRoot = strings.TrimSpace(ctx.Mutable.RepoRoot())
	}
	if repoRoot == "" {
		return nil
	}
	artifactPaths := runtimeArtifactCitationPathSet(ctx)
	// Shares the bounded, cached reader with the citation-quote
	// normalizer: a citation file naming a multi-GiB runtime artifact
	// must not be slurped here either (customer OOM 2026-07-03).
	lineCache := map[string][]string{}
	var out []types.EvidenceItem
	for idx, cite := range doc.Citations {
		if strings.TrimSpace(cite.File) == "" || cite.Line <= 0 || strings.TrimSpace(cite.NegativePattern) != "" {
			continue
		}
		if citationFileIsRuntimeArtifact(artifactPaths, cite.ValidationFile()) {
			continue
		}
		lines, ok := currentSourceCitationLines(repoRoot, cite.ValidationFile(), lineCache)
		if !ok {
			continue
		}
		terms, start, end := citationAttachedMetadataSurfaceTerms(lines, cite.Line)
		if len(terms) == 0 {
			continue
		}
		out = append(out, types.EvidenceItem{
			ID:           fmt.Sprintf("citation:%d:current_source_metadata", idx),
			Producer:     "current_source_metadata",
			Kind:         types.EvidenceDirect,
			Source:       cite.ValidationFile(),
			LineStart:    start,
			LineEnd:      end,
			SurfaceTerms: terms,
		})
	}
	return out
}

func citationAttachedMetadataSurfaceTerms(lines []string, lineNo int) ([]string, int, int) {
	if lineNo <= 0 || lineNo > len(lines) {
		return nil, 0, 0
	}
	idx := lineNo - 1
	start, end := -1, -1
	if preEmitAttachedMetadataLine(lines[idx]) {
		start, end = idx, idx
		for i := idx - 1; i >= 0 && idx-i <= preEmitAttachedMetadataMaxLines; i-- {
			if !preEmitAttachedMetadataLine(lines[i]) {
				break
			}
			start = i
		}
		for i := idx + 1; i < len(lines) && i-idx <= preEmitAttachedMetadataMaxLines; i++ {
			if !preEmitAttachedMetadataLine(lines[i]) {
				break
			}
			end = i
		}
	} else {
		end = idx - 1
		for i := idx - 1; i >= 0 && idx-i <= preEmitAttachedMetadataMaxLines; i-- {
			if !preEmitAttachedMetadataLine(lines[i]) {
				break
			}
			start = i
		}
		if start < 0 {
			return nil, 0, 0
		}
	}
	var terms []string
	for i := start; i <= end; i++ {
		terms = appendMissingSurfaceTerms(terms, preEmitMetadataSurfaceTerms(lines[i]))
	}
	if len(terms) == 0 {
		return nil, 0, 0
	}
	return terms, start + 1, end + 1
}

func preEmitAttachedMetadataLine(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	switch {
	case strings.HasPrefix(trimmed, "@"):
		return true
	case strings.HasPrefix(trimmed, "#[") || strings.HasPrefix(trimmed, "#!["):
		return true
	case strings.HasPrefix(trimmed, "[["):
		return true
	case strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"):
		return true
	case strings.HasPrefix(trimmed, "__attribute__") ||
		strings.HasPrefix(trimmed, "__declspec") ||
		strings.HasPrefix(trimmed, "alignas("):
		return true
	default:
		return false
	}
}

func preEmitMetadataSurfaceTerms(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "@") {
		return decoratorSurfaceTermRe.FindAllString(trimmed, -1)
	}
	return []string{trimmed}
}

func sourceInventorySurfaceTermEvidence(observation types.SourceInventoryObservation) []types.EvidenceItem {
	if !observation.IsActive() {
		return nil
	}
	var out []types.EvidenceItem
	add := func(id string, memberName string, source string, line int, terms []string) {
		source = strings.TrimSpace(source)
		if source == "" || len(terms) == 0 {
			return
		}
		surfaceTerms := requiredVisibleSurfaceTermsForItem(terms)
		if len(surfaceTerms) == 0 {
			return
		}
		memberName = strings.TrimSpace(memberName)
		out = append(out, types.EvidenceItem{
			ID:           id,
			Producer:     "source_inventory_observation",
			Kind:         types.EvidenceDirect,
			Source:       source,
			LineStart:    line,
			LineEnd:      line,
			Subject:      memberName,
			AnchorSymbol: memberName,
			SurfaceTerms: surfaceTerms,
		})
	}
	for setIdx, set := range observation.Sets {
		for memberIdx, member := range set.Members {
			add(
				fmt.Sprintf("source_inventory:%d:%d", setIdx, memberIdx),
				member.Name,
				member.File,
				member.Line,
				member.SurfaceTerms,
			)
			for attrIdx, attr := range member.Attributes {
				add(
					fmt.Sprintf("source_inventory:%d:%d:attr:%d", setIdx, memberIdx, attrIdx),
					attr.Name,
					attr.File,
					attr.Line,
					attr.SurfaceTerms,
				)
			}
		}
	}
	return out
}

func missingSurfaceTermsForItem(item types.AnswerBlockItem, cite types.Citation, evidence []types.EvidenceItem) []string {
	if strings.TrimSpace(cite.File) == "" {
		return nil
	}
	hay := types.AnswerBlockItemVisibleSurface(item)
	seen := make(map[string]bool)
	var missing []string
	for _, ev := range evidence {
		if !sameSurfaceTermSource(ev.Source, cite.File) {
			continue
		}
		if !surfaceTermLineClose(ev, cite) {
			continue
		}
		if !surfaceTermEvidenceAppliesToItem(ev, item) {
			continue
		}
		for _, term := range ev.SurfaceTerms {
			term = strings.TrimSpace(term)
			if term == "" || principalSupportSurfaceTermAppears(term, hay) {
				continue
			}
			if !types.SurfaceTermShouldBeRequiredForEvidence(term, ev, item.Label) {
				continue
			}
			key := strings.ToLower(term)
			if seen[key] {
				continue
			}
			seen[key] = true
			missing = append(missing, term)
		}
	}
	return missing
}

func sameSurfaceTermSource(a, b string) bool {
	return preEmitPathMatches(a, b)
}

func surfaceTermLineClose(ev types.EvidenceItem, cite types.Citation) bool {
	if cite.Line <= 0 || ev.LineStart <= 0 {
		return true
	}
	end := ev.LineEnd
	if end < ev.LineStart {
		end = ev.LineStart
	}
	return cite.Line >= ev.LineStart-8 && cite.Line <= end+8
}

func surfaceTermEvidenceAppliesToItem(ev types.EvidenceItem, item types.AnswerBlockItem) bool {
	hay := types.AnswerBlockItemVisibleSurface(item)
	for _, key := range []string{ev.Subject, ev.AnchorSymbol, ev.Object, ev.OwnerSymbol} {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if surfaceTermEvidenceKeyAppearsInItem(key, hay) {
			return true
		}
	}
	return strings.TrimSpace(ev.Subject) == "" && strings.TrimSpace(ev.AnchorSymbol) == ""
}

func surfaceTermEvidenceKeyAppearsInItem(key, surface string) bool {
	key = strings.TrimSpace(key)
	surface = strings.TrimSpace(surface)
	if key == "" || surface == "" {
		return false
	}
	if !contract.IsIdentifierShaped(key) {
		return strings.Contains(strings.ToLower(surface), strings.ToLower(key))
	}
	hay := strings.ToLower(surface)
	needle := strings.ToLower(key)
	start := 0
	for {
		rel := strings.Index(hay[start:], needle)
		if rel < 0 {
			return false
		}
		idx := start + rel
		end := idx + len(needle)
		if surfaceTermIdentifierBoundary(hay, idx-1) && surfaceTermIdentifierBoundary(hay, end) {
			return true
		}
		start = end
	}
}

func surfaceTermIdentifierBoundary(surface string, idx int) bool {
	if idx < 0 || idx >= len(surface) {
		return true
	}
	c := surface[idx]
	return !((c >= 'a' && c <= 'z') ||
		(c >= '0' && c <= '9') ||
		c == '_' ||
		c == '-')
}

// preCheckEnumerationLabelGrounding mirrors the post-emit
// validateEnumerationItemLabelHallucination check at the chokepoint:
// every list-item's leading identifier must resolve to a Tier 1-2
// codebase symbol via the typed graph SymbolOracle. When the
// validator finds hallucinated labels, it returns one fix hint per
// affected block so the LLM can revise within the same dispatch
// instead of paying a full repair-loop round downstream.
//
// Trigger conditions (mirror the post-emit gate to keep precision
// contracts identical):
//
//   - oracle != nil (caller-side gate; nil → silently no-op so
//     unit-test paths and no-graph runs keep working)
//   - block kind ∈ { ordered_list, bullet_list, table } — only
//     surfaces with "named symbol list" semantics
//   - leading identifier shape (labelLeadingSymbolIdentifier mirror)
//     length ≥ 10 chars to avoid stdlib-helper false positives
//   - oracle returns Tier=0 (not found) OR Tier ≥ 3 (low-confidence
//     parse) — same gate as contract.must_include / extractor_match
//
// Cross-language: the SymbolOracle is populated by repomap which
// covers all 12+ languages; this check is language-agnostic at
// the typed-API level.
//
// 2026-05-10 P1.
func preCheckEnumerationLabelGrounding(doc *types.AnswerDocumentV2, oracle types.SymbolOracle, ctxOpt ...*types.BusContext) []emitFixHint {
	return preCheckEnumerationLabelGroundingWithContext(doc, oracle, newPreEmitCheckContext(ctxOpt...))
}

// preEmitEnumerationLabelGroundingHardGate was deleted in F8
// (2026-07-03): since 78f1eb6c closed the ForceHard allowlist, both
// branches of the predicate routed advisory, so it only fragmented
// the advisory logging. The truly-hard precise subset (complete typed
// member sets) is covered by the ForceHard member-set lane; the
// oracle-miss lane stays advisory (noisy signal). Do not reintroduce
// a typed-lane predicate here — the enum-label ratchet tests pin the
// advisory-only routing.

func preCheckEnumerationLabelGroundingWithContext(doc *types.AnswerDocumentV2, oracle types.SymbolOracle, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || oracle == nil {
		return nil
	}
	var ctx *types.BusContext
	if pctx != nil {
		ctx = pctx.ctx
	}
	var hints []emitFixHint
	for _, b := range doc.Blocks {
		if b.Kind != types.BlockOrderedList && b.Kind != types.BlockBulletList && b.Kind != types.BlockTable {
			continue
		}
		var hallucinatedIdents []string
		seen := make(map[string]bool)
		for _, it := range b.Items {
			label := strings.TrimSpace(it.Label)
			if label == "" {
				continue
			}
			if ctx != nil && it.CitationRef >= 0 && it.CitationRef < len(doc.Citations) &&
				types.AnswerLocationLabelMatchesCitation(label, pctx.canonicalCitation(doc.Citations[it.CitationRef])) {
				continue
			}
			ident := preEmitLabelLeadingIdentifier(label)
			if len(ident) < preEmitLabelLengthFloor {
				continue
			}
			if !contract.IsIdentifierShaped(ident) {
				continue
			}
			if preEmitLabelSupportedByQuestionBucket(label, ctx) {
				continue
			}
			if preEmitLabelSupportedByRuntimeArtifact(label, ctx) {
				continue
			}
			if preEmitLabelSupportedByAggregateMemberSet(label, it, types.Citation{}, ctx) {
				continue
			}
			if ctx != nil && it.CitationRef >= 0 && it.CitationRef < len(doc.Citations) {
				if evidence, found := pctx.citedEvidenceItems(doc.Citations[it.CitationRef]); found &&
					preEmitLabelMatchesAnyEvidenceEndpoint(label, evidence) {
					continue
				}
			}
			if preEmitLabelStartsWithQualifiedCodeIdentity(label) {
				continue
			}
			found, tier := oracle.SymbolExistsFlat(ident)
			if found && tier < 3 {
				continue
			}
			if seen[ident] {
				continue
			}
			seen[ident] = true
			hallucinatedIdents = append(hallucinatedIdents, ident)
		}
		if len(hallucinatedIdents) == 0 {
			continue
		}
		// Shape: one fix hint per affected block carrying every
		// hallucinated identifier so the LLM sees the full repair
		// scope without separate hint lines per item.
		hints = append(hints, emitFixHint{
			Field: fmt.Sprintf("blocks[id=%q].items[].label", b.ID),
			ExpectedShape: fmt.Sprintf(
				"replace these item label leading identifiers with names that exist in the codebase OR drop the items: %s",
				strings.Join(hallucinatedIdents, ", "),
			),
			Reason: "enumeration item labels should lead with identifiers that can be verified against the codebase; names that cannot be verified ship with a user-visible verification note, so prefer copying identifiers verbatim from grounded evidence.",
		})
	}
	return hints
}

func preEmitLabelSupportedByAggregateMemberSet(label string, item types.AnswerBlockItem, cit types.Citation, ctx *types.BusContext) bool {
	if ctx == nil || ctx.Mutable == nil {
		return false
	}
	label = strings.TrimSpace(label)
	if label == "" {
		return false
	}
	facts := preEmitStableAggregateFacts(ctx)
	if len(facts) == 0 {
		return false
	}
	for _, ref := range preEmitAuthoritativePrincipalAggregateMemberSetFactRefs(ctx, facts) {
		fact := ref.Fact
		for _, member := range fact.Members {
			if preEmitAggregateMemberLabelMatches(label, member) {
				return true
			}
			if surface := preEmitItemNonLabelSurface(item); surface != "" &&
				preEmitAggregateMemberLabelTextMatches(label, surface, member) {
				return true
			}
		}
	}
	return false
}

func preEmitAggregateMemberLabelMatches(label, member string) bool {
	label = strings.TrimSpace(label)
	member = strings.TrimSpace(member)
	if label == "" || member == "" {
		return false
	}
	for _, surface := range preEmitAggregateMemberDisplayCandidates(member) {
		if preEmitTypedLabelTokenSupportsLabel(surface, label) ||
			preEmitTypedLabelTokenSupportsLabel(label, surface) {
			return true
		}
	}
	for _, surface := range preEmitAggregateMemberRelationSurfaces(member) {
		left, right, ok := preEmitAggregateMemberLabelRelationParts(surface)
		if !ok {
			continue
		}
		if preEmitTypedLabelTokenSupportsLabel(left, label) ||
			preEmitTypedLabelTokenSupportsLabel(right, label) {
			return true
		}
		for _, rightDisplay := range preEmitAggregateMemberDisplayCandidates(right) {
			if preEmitTypedLabelTokenSupportsLabel(rightDisplay, label) ||
				preEmitTypedLabelTokenSupportsLabel(label, rightDisplay) {
				return true
			}
		}
	}
	return false
}

func preEmitAggregateMemberLabelTextMatches(label, text, member string) bool {
	member = strings.TrimSpace(member)
	if member == "" {
		return false
	}
	if preEmitDecoratedAggregateMemberAppearsInText(member, strings.Join([]string{label, text}, "\n")) {
		return true
	}
	for _, candidate := range preEmitAggregateMemberDisplayCandidates(member) {
		if preEmitTypedLabelTokenSupportsLabel(candidate, label) ||
			preEmitTypedLabelTokenSupportsLabel(label, candidate) {
			return true
		}
	}
	for _, surface := range preEmitAggregateMemberRelationSurfaces(member) {
		left, right, ok := preEmitAggregateMemberLabelRelationParts(surface)
		if !ok {
			continue
		}
		if !preEmitTypedLabelTokenSupportsLabel(left, label) {
			for _, rightDisplay := range preEmitAggregateMemberDisplayCandidates(right) {
				if preEmitTypedLabelTokenSupportsLabel(rightDisplay, label) &&
					preEmitAggregateDisplayPartAppears(left, text) {
					return true
				}
			}
			continue
		}
		for _, rightDisplay := range preEmitAggregateMemberDisplayCandidates(right) {
			if preEmitAggregateDisplayPartAppears(rightDisplay, text) {
				return true
			}
		}
	}
	return false
}

func preEmitItemMatchesPrincipalAggregateMemberWithContext(pctx *preEmitCheckContext, label, text string) bool {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return false
	}
	for _, ref := range pctx.principalAggregateMemberSetFactRefsForCheck() {
		for _, member := range ref.Fact.Members {
			if preEmitAggregateMemberLabelTextMatches(label, text, member) {
				return true
			}
		}
	}
	return false
}

func preEmitDecoratedAggregateMemberAppearsInText(member, surface string) bool {
	base, qualifier, ok := types.AnswerAggregateDecoratedLabelParts(member)
	if !ok {
		return false
	}
	if !preEmitAggregateDisplayPartAppears(base, surface) &&
		!types.CodeSurfaceAppearsAsToken(base, surface) {
		return false
	}
	return preEmitDecoratedQualifierAppearsInText(qualifier, surface)
}

func preEmitDecoratedQualifierAppearsInText(qualifier, surface string) bool {
	qualifier = strings.TrimSpace(qualifier)
	if qualifier == "" {
		return true
	}
	if preEmitAggregateDisplayPartAppears(qualifier, surface) ||
		types.CodeSurfaceAppearsAsToken(qualifier, surface) {
		return true
	}
	parts := preEmitDecoratedQualifierParts(qualifier)
	if len(parts) <= 1 {
		return false
	}
	for _, part := range parts {
		if !preEmitAggregateDisplayPartAppears(part, surface) &&
			!types.CodeSurfaceAppearsAsToken(part, surface) {
			return false
		}
	}
	return true
}

func preEmitDecoratedQualifierParts(qualifier string) []string {
	fields := strings.FieldsFunc(qualifier, func(r rune) bool {
		switch r {
		case '/', '|', ',', '，', ';', '；':
			return true
		default:
			return false
		}
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field != "" {
			out = append(out, field)
		}
	}
	return out
}

func preEmitAggregateMemberLabelRelationParts(member string) (left string, right string, ok bool) {
	return types.AnswerAggregateMemberRelationParts(member)
}

// preEmitNamedSupportRefBindsMember reports whether a NAMED support_ref
// label binds to this member of this fact. Binding legs, tightest first:
//  1. full decorated member surface, case-insensitive verbatim;
//  2. member naming via the shared cross-package authority
//     (types.AnswerAggregateNamedSupportRefLabelDescribesMember — the same
//     aggregateSupportRefCanDescribeMember/aggregateMemberSupportSurfaceLabel
//     pair the positional binding in internal/types resolves through), BUT
//     only when the ref label names exactly ONE member of the fact —
//     same-base siblings ("Foo (a)" + "Foo (b)") must not all bind the
//     first "Foo:"-named ref (QCE review 2026-07-05 finding 7).
//
// The emit-side member_set contract requires decorated members to carry one
// named `file:line` support_ref per member; the ref label names the code
// identity (base), not the display decoration, so base binding is part of
// the typed handshake — previously decorated members never bound to their
// own named refs and the explicit-support lane was dead for them (QCE GAP-A
// 2026-07-05).
func preEmitNamedSupportRefBindsMember(fact types.AnswerAggregateFact, member, refMember string) bool {
	member = strings.TrimSpace(member)
	refMember = strings.TrimSpace(refMember)
	if member == "" || refMember == "" {
		return false
	}
	if strings.EqualFold(refMember, member) {
		return true
	}
	if !types.AnswerAggregateNamedSupportRefLabelDescribesMember(refMember, member) {
		return false
	}
	described := 0
	for _, other := range fact.Members {
		if strings.EqualFold(refMember, strings.TrimSpace(other)) ||
			types.AnswerAggregateNamedSupportRefLabelDescribesMember(refMember, other) {
			described++
		}
	}
	return described == 1
}

// preEmitContentBearingMemberSetFact reports whether this aggregate fact is
// a member_set whose members are content-bearing answer rows: role in the
// typed principal_answer / supporting_coverage whitelist. Coverage/audit
// ledgers (audit_ledger) and role-less sets are NOT protection sources for
// the keep-gates below — an audit trail naming a symbol does not make a
// visible answer row about that symbol slate-backed (QCE review 2026-07-05
// finding 2).
func preEmitContentBearingMemberSetFact(fact types.AnswerAggregateFact) bool {
	if fact.Kind != types.AnswerAggregateMemberSet || len(fact.Members) == 0 {
		return false
	}
	switch types.NormalizeAnswerAggregateRole(fact.Role) {
	case types.AnswerAggregateRolePrincipalAnswer, types.AnswerAggregateRoleSupportingCoverage:
		return true
	default:
		return false
	}
}

// preEmitItemLabelNamesAggregateMember reports whether the item LABEL names
// this member: case-insensitive verbatim on the full surface, or — with the
// decorated-base extraction preserved on both sides — base-level naming via
// the shared cross-package authority. Item TEXT is deliberately NOT
// consulted: a hallucinated row whose prose merely name-drops a real member
// must not inherit that member's protection (QCE review 2026-07-05
// finding 1, P1).
func preEmitItemLabelNamesAggregateMember(label, member string) bool {
	label = strings.TrimSpace(label)
	member = strings.TrimSpace(member)
	if label == "" || member == "" {
		return false
	}
	if strings.EqualFold(label, member) {
		return true
	}
	if types.AnswerAggregateNamedSupportRefLabelDescribesMember(label, member) {
		return true
	}
	if base, _, ok := types.AnswerAggregateDecoratedLabelParts(label); ok {
		return types.AnswerAggregateNamedSupportRefLabelDescribesMember(base, member)
	}
	return false
}

// preEmitCitationMatchesAnyMemberSetExplicitSupportRef reports whether the
// item LABEL names a member of an accepted content-bearing member_set fact
// (principal_answer or supporting_coverage) whose explicit per-member
// support_ref names the same location the item's citation points at.
//
// Precision comes from two verbatim legs: (1) label↔member naming (full
// surface or decorated base, never item prose text), and (2) exact
// citation↔support_ref location match. What this attests is that the
// citation REPRODUCES the accepted typed investigation handoff — emit-time
// acceptance does not independently re-resolve every support_ref against
// the source tree, so this is handoff fidelity, not fresh source
// verification. That is still a precise typed signal, safe as a hard
// keep-gate in front of destructive detach handling; the principal-only
// aggregate gates keep their narrower answer-slate scope. (QCE GAP-A
// 2026-07-05: three isomorphic correct pre-stage refs got 2 detached / 1
// kept purely on agent-name spelling luck in noisy evidence-text matching.)
func preEmitCitationMatchesAnyMemberSetExplicitSupportRef(pctx *preEmitCheckContext, label string, cit types.Citation) bool {
	if pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return false
	}
	if strings.TrimSpace(label) == "" {
		return false
	}
	cit = pctx.canonicalCitation(cit)
	for _, fact := range pctx.stableAggregateFactsForCheck() {
		if !preEmitContentBearingMemberSetFact(fact) {
			continue
		}
		for idx, member := range fact.Members {
			if !preEmitItemLabelNamesAggregateMember(label, member) {
				continue
			}
			if preEmitAggregateMemberCitationMatchesExplicit(fact, idx, member, cit) {
				return true
			}
		}
	}
	return false
}

// normalizeContentBearingAggregateItemCitationRefsByUniqueExplicitSupportWithContext
// repairs citation metadata for a model-authored item whose exact label names
// one member of an accepted principal_answer or supporting_coverage member_set.
// The target must resolve to exactly one explicit typed member location across
// the entire stable fact set. Audit-only facts, positional/generic inferred
// refs, duplicate labels with different locations, and prose-expanded labels
// stand down. The visible item and its conclusion remain model-authored.
func normalizeContentBearingAggregateItemCitationRefsByUniqueExplicitSupportWithContext(doc *types.AnswerDocumentV2, ctx *types.BusContext, pctx *preEmitCheckContext) int {
	if doc == nil || ctx == nil || ctx.Mutable == nil {
		return 0
	}
	if pctx == nil {
		pctx = newPreEmitCheckContext(ctx)
	}
	fixed := 0
	for bi := range doc.Blocks {
		block := &doc.Blocks[bi]
		if !preEmitBlockRendersItemSurface(block.Kind) {
			continue
		}
		for ii := range block.Items {
			item := &block.Items[ii]
			label := strings.TrimSpace(item.Label)
			if label == "" {
				continue
			}
			// A model-selected citation that identifies exactly one admitted
			// source-inventory row is stronger than a content-bearing aggregate
			// member support. The latter can legitimately be compacted to one
			// same-name declaration while the principal inventory still contains
			// several declarations in different files or families. Rewriting the
			// citation here would destroy the file/line identity before the exact
			// row-id binder below can preserve it. This keep gate reads only the
			// typed principal-row registry, item label, and citation coordinates;
			// request, title, prose, and language-specific spellings are excluded.
			if preEmitSourceInventoryItemCitationSelectsExactRow(doc, ctx, *block, *item) {
				continue
			}
			target, ok := preEmitUniqueExplicitContentBearingAggregateMemberCitation(pctx.forAutomaticSourceCitation(), label)
			if !ok {
				continue
			}
			if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) {
				current := pctx.canonicalCitation(doc.Citations[item.CitationRef])
				if preEmitCitationLocationKey(current) == preEmitCitationLocationKey(target) {
					continue
				}
				text := preEmitItemNonLabelSurface(*item)
				if preEmitCitationDirectlySupportsExactRichLabelWithContext(pctx, label, current) ||
					(preEmitItemCitationAlignedWithContext(pctx, label, text, current) &&
						preEmitCitationSupportsVisibleItemAttributeWithContext(pctx, label, text, current)) {
					// Preserve a model-selected citation that proves both the exact
					// label and a second visible item axis. A one-coordinate member
					// support ref must not weaken richer direct evidence.
					continue
				}
			}
			ref := appendOrReusePreEmitCitation(doc, target)
			if ref < 0 || ref == item.CitationRef {
				continue
			}
			item.CitationRef = ref
			fixed++
		}
	}
	return fixed
}

// preEmitSourceInventoryItemCitationSelectsExactRow reports whether the
// item's current citation selects exactly one typed source-inventory row among
// the rows whose structured display label matches the item. It deliberately
// fails closed when one location still names multiple row identities.
func preEmitSourceInventoryItemCitationSelectsExactRow(
	doc *types.AnswerDocumentV2,
	ctx *types.BusContext,
	block types.AnswerBlock,
	item types.AnswerBlockItem,
) bool {
	if doc == nil || ctx == nil || !sourceInventoryPrincipalAnswerIsModelOwned(ctx) ||
		block.SurfaceRole != types.SurfacePrincipal ||
		!principalEnumerationBlockCanCarryRows(block) ||
		item.CitationRef < 0 || item.CitationRef >= len(doc.Citations) {
		return false
	}
	rows, invalidFamily := preEmitSourceInventoryBindingRowsForBlock(block, preEmitSourceInventoryTypedPrincipalSets(ctx))
	if invalidFamily || len(rows) == 0 {
		return false
	}
	matches := preEmitSourceInventoryExactLabelRows(item, rows)
	if len(matches) == 0 {
		return false
	}
	citation := doc.Citations[item.CitationRef]
	selectedKey := ""
	for _, row := range matches {
		if !row.HasCitation || !preEmitCitationSameLocation(citation, types.Citation{File: row.Source, Line: row.LineStart}) {
			continue
		}
		key := preEmitSourceInventoryRowAliasIdentityKey(row)
		if key == "" {
			key = principalEnumerationRowIdentityKey(row)
		}
		if key == "" {
			continue
		}
		if selectedKey != "" && selectedKey != key {
			return false
		}
		selectedKey = key
	}
	return selectedKey != ""
}

func preEmitUniqueExplicitContentBearingAggregateMemberCitation(pctx *preEmitCheckContext, label string) (types.Citation, bool) {
	if pctx == nil || strings.TrimSpace(label) == "" {
		return types.Citation{}, false
	}
	seen := map[string]bool{}
	var candidates []types.Citation
	for _, fact := range pctx.stableAggregateFactsForCheck() {
		if !preEmitContentBearingMemberSetFact(fact) {
			continue
		}
		for memberIdx, member := range fact.Members {
			if !preEmitItemLabelNamesAggregateMember(label, member) {
				continue
			}
			source, line, kind, ok := preEmitAggregateMemberSupportLocationClassified(fact, memberIdx, member)
			if !ok || kind != preEmitAggregateSupportExplicit || strings.TrimSpace(source) == "" || line <= 0 {
				continue
			}
			cit := pctx.canonicalCitation(types.Citation{File: source, Line: line})
			key := preEmitCitationLocationKey(cit)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			candidates = append(candidates, cit)
		}
	}
	if len(candidates) != 1 {
		return types.Citation{}, false
	}
	return candidates[0], true
}

func preEmitAggregateMemberCitationMatches(fact types.AnswerAggregateFact, memberIdx int, member string, cit types.Citation) bool {
	if strings.TrimSpace(cit.File) == "" || cit.Line <= 0 {
		return false
	}
	if surface, ok := types.ParseAnswerSourceLocationSurface(member); ok {
		return preEmitCitationMatchesSourceLocation(cit, surface)
	}
	if label, loc, ok := preEmitAggregateSupportRefMemberLocation(member); ok && strings.TrimSpace(label) != "" {
		return preEmitCitationMatchesSourceLocation(cit, loc)
	}
	var bareRefs []types.AnswerSourceLocationSurface
	var genericRefs []types.AnswerSourceLocationSurface
	for _, ref := range fact.SupportRefs {
		refMember, loc, ok := preEmitAggregateSupportRefMemberLocation(ref)
		if !ok {
			continue
		}
		if refMember == "" {
			bareRefs = append(bareRefs, loc)
			continue
		}
		if types.AnswerSupportRefLabelIsGeneric(refMember) {
			genericRefs = append(genericRefs, loc)
			if preEmitCitationMatchesSourceLocation(cit, loc) {
				return true
			}
			continue
		}
		if preEmitNamedSupportRefBindsMember(fact, member, refMember) && preEmitCitationMatchesSourceLocation(cit, loc) {
			return true
		}
	}
	if len(genericRefs) == len(fact.Members) && memberIdx >= 0 && memberIdx < len(genericRefs) {
		return preEmitCitationMatchesSourceLocation(cit, genericRefs[memberIdx])
	}
	if len(genericRefs) == 1 && len(fact.Members) == 1 {
		return preEmitCitationMatchesSourceLocation(cit, genericRefs[0])
	}
	if len(bareRefs) == len(fact.Members) && memberIdx >= 0 && memberIdx < len(bareRefs) {
		return preEmitCitationMatchesSourceLocation(cit, bareRefs[memberIdx])
	}
	if len(bareRefs) == 1 {
		return preEmitCitationMatchesSourceLocation(cit, bareRefs[0])
	}
	return false
}

func preEmitAggregateMemberCitationMatchesExplicit(fact types.AnswerAggregateFact, memberIdx int, member string, cit types.Citation) bool {
	source, line, kind, ok := preEmitAggregateMemberSupportLocationClassified(fact, memberIdx, member)
	if !ok || kind != preEmitAggregateSupportExplicit {
		return false
	}
	return preEmitCitationMatchesSourceLocation(cit, types.AnswerSourceLocationSurface{
		File:      source,
		LineStart: line,
	})
}

func preEmitAggregateMemberCanUseInferredSupportRef(member string) bool {
	member = strings.TrimSpace(strings.Trim(member, "`\"' "))
	if member == "" {
		return false
	}
	if types.IsCodeIdentitySurface(member) {
		return true
	}
	if left, right, ok := preEmitAggregateMemberLabelRelationParts(member); ok {
		return types.IsCodeIdentitySurface(left) && types.IsCodeIdentitySurface(right)
	}
	if base, _, ok := types.AnswerAggregateDecoratedLabelParts(member); ok {
		return types.IsCodeIdentitySurface(base)
	}
	return false
}

type preEmitAggregateSupportKind int

const (
	preEmitAggregateSupportUnknown preEmitAggregateSupportKind = iota
	preEmitAggregateSupportExplicit
	preEmitAggregateSupportInferredPosition
)

func preEmitAggregateMemberSupportLocation(fact types.AnswerAggregateFact, memberIdx int, member string) (source string, line int, ok bool) {
	source, line, _, ok = preEmitAggregateMemberSupportLocationClassified(fact, memberIdx, member)
	return source, line, ok
}

func preEmitAggregateMemberSupportLocationClassified(fact types.AnswerAggregateFact, memberIdx int, member string) (source string, line int, kind preEmitAggregateSupportKind, ok bool) {
	if surface, parsed := types.ParseAnswerSourceLocationSurface(member); parsed {
		return surface.File, surface.LineStart, preEmitAggregateSupportExplicit, true
	}
	if label, loc, parsed := preEmitAggregateSupportRefMemberLocation(member); parsed && strings.TrimSpace(label) != "" {
		return loc.File, loc.LineStart, preEmitAggregateSupportExplicit, true
	}
	var bareRefs []types.AnswerSourceLocationSurface
	var genericRefs []types.AnswerSourceLocationSurface
	for _, ref := range fact.SupportRefs {
		refMember, loc, parsed := preEmitAggregateSupportRefMemberLocation(ref)
		if !parsed {
			continue
		}
		if strings.TrimSpace(refMember) == "" {
			bareRefs = append(bareRefs, loc)
			continue
		}
		if types.AnswerSupportRefLabelIsGeneric(refMember) {
			genericRefs = append(genericRefs, loc)
			continue
		}
		if preEmitNamedSupportRefBindsMember(fact, member, refMember) {
			return loc.File, loc.LineStart, preEmitAggregateSupportExplicit, true
		}
	}
	if len(genericRefs) == len(fact.Members) && memberIdx >= 0 && memberIdx < len(genericRefs) {
		loc := genericRefs[memberIdx]
		return loc.File, loc.LineStart, preEmitAggregateSupportInferredPosition, true
	}
	if len(genericRefs) == 1 && len(fact.Members) == 1 {
		loc := genericRefs[0]
		return loc.File, loc.LineStart, preEmitAggregateSupportInferredPosition, true
	}
	if len(bareRefs) == len(fact.Members) && memberIdx >= 0 && memberIdx < len(bareRefs) {
		loc := bareRefs[memberIdx]
		return loc.File, loc.LineStart, preEmitAggregateSupportInferredPosition, true
	}
	if len(bareRefs) == 1 {
		loc := bareRefs[0]
		return loc.File, loc.LineStart, preEmitAggregateSupportInferredPosition, true
	}
	return "", 0, preEmitAggregateSupportUnknown, false
}

func preEmitCitationMatchesAggregateEvidence(ctx *types.BusContext, member string, cit types.Citation) bool {
	return preEmitCitationMatchesAggregateEvidenceWithContext(newPreEmitCheckContext(ctx), member, cit)
}

func preEmitCitationMatchesAggregateEvidenceWithContext(pctx *preEmitCheckContext, member string, cit types.Citation) bool {
	evidence, found := pctx.citedEvidenceItems(cit)
	if !found {
		return false
	}
	for _, ev := range evidence {
		if preEmitEvidenceSupportsAggregateMemberCitation(ev, member) {
			return true
		}
	}
	return false
}

func preEmitCitationLocationHasAggregateMemberEvidenceSupport(pctx *preEmitCheckContext, member, source string, line int) bool {
	if pctx == nil || strings.TrimSpace(source) == "" || line <= 0 {
		return false
	}
	evidence, found := pctx.citedEvidenceItems(types.Citation{File: source, Line: line})
	if !found {
		return false
	}
	for _, ev := range evidence {
		if preEmitEvidenceSupportsAggregateMemberCitation(ev, member) {
			return true
		}
	}
	return false
}

func preEmitEvidenceSupportsAggregateMemberCitation(ev types.EvidenceItem, member string) bool {
	if left, right, ok := preEmitAggregateMemberLabelRelationParts(member); ok {
		return preEmitEvidenceEndpointSupportsAnyAggregateCandidate(ev, right) &&
			preEmitEvidenceOrSourceSupportsRelationLeft(ev, left)
	}
	if preEmitDecoratedLabelMatchesEvidence(member, ev) {
		return true
	}
	return preEmitEvidenceSupportsAggregateMember(ev, member)
}

func preEmitEvidenceSupportsAggregateMember(ev types.EvidenceItem, member string) bool {
	if left, right, ok := preEmitAggregateMemberLabelRelationParts(member); ok {
		return preEmitEvidenceEndpointSupportsAnyAggregateCandidate(ev, left) &&
			preEmitEvidenceEndpointSupportsAnyAggregateCandidate(ev, right)
	}
	if preEmitDecoratedLabelMatchesEvidence(member, ev) {
		return true
	}
	for _, candidate := range preEmitAggregateMemberDisplayCandidates(member) {
		if preEmitLabelMatchesEvidenceEndpoint(candidate, ev) {
			return true
		}
	}
	return false
}

func preEmitEvidenceEndpointSupportsAnyAggregateCandidate(ev types.EvidenceItem, member string) bool {
	for _, candidate := range preEmitAggregateMemberDisplayCandidates(member) {
		if preEmitEvidenceEndpointSupportsToken(ev, candidate) {
			return true
		}
	}
	return false
}

func preEmitEvidenceOrSourceSupportsRelationLeft(ev types.EvidenceItem, left string) bool {
	left = strings.TrimSpace(left)
	if left == "" {
		return false
	}
	if preEmitEvidenceEndpointSupportsToken(ev, left) {
		return true
	}
	return preEmitPathSegmentsSupportToken(ev.Source, left)
}

func preEmitPathSegmentsSupportToken(path string, token string) bool {
	path = strings.TrimSpace(strings.ReplaceAll(path, `\`, `/`))
	token = strings.TrimSpace(token)
	if path == "" || token == "" {
		return false
	}
	want := strings.ToLower(strings.Trim(token, "`\"' "))
	wantKey := preEmitCodeIdentityKey(token)
	for _, segment := range strings.Split(path, "/") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		base := segment
		if dot := strings.LastIndex(base, "."); dot > 0 {
			base = base[:dot]
		}
		for _, candidate := range []string{segment, base} {
			if strings.ToLower(candidate) == want {
				return true
			}
			if wantKey != "" && preEmitCodeIdentityKey(candidate) == wantKey {
				return true
			}
		}
	}
	return false
}

func preEmitCodeIdentityKey(surface string) string {
	surface = strings.Trim(strings.TrimSpace(surface), "`\"' ")
	if surface == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(surface))
	for _, r := range surface {
		switch {
		case r == '_' || r == '-':
			continue
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func preEmitEvidenceEndpointSupportsToken(ev types.EvidenceItem, token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	for _, endpoint := range []string{ev.Subject, ev.Object, ev.AnchorSymbol, ev.OwnerSymbol} {
		if preEmitTypedLabelTokenSupportsLabel(endpoint, token) ||
			preEmitTypedLabelTokenSupportsLabel(token, endpoint) {
			return true
		}
	}
	for _, term := range ev.SurfaceTerms {
		if preEmitTypedLabelTokenSupportsLabel(term, token) ||
			preEmitTypedLabelTokenSupportsLabel(token, term) {
			return true
		}
	}
	return preEmitCodeSurfaceAppearsVerbatim(token, ev.Snippet)
}

func preEmitAggregateSupportRefMemberLocation(ref string) (member string, location types.AnswerSourceLocationSurface, ok bool) {
	return types.ParseAnswerSupportRefMemberLocation(ref)
}

func preEmitCitationMatchesSourceLocation(cit types.Citation, loc types.AnswerSourceLocationSurface) bool {
	return cit.Line == loc.LineStart && preEmitPathMatches(cit.File, loc.File)
}

func preEmitLabelSupportedByQuestionBucket(label string, ctx *types.BusContext) bool {
	if ctx == nil || ctx.AnalysisIR == nil {
		return false
	}
	for _, bucket := range ctx.AnalysisIR.RequestModel.QuestionStructure().Buckets {
		if preEmitTypedLabelTokenSupportsLabel(bucket.Label, label) {
			return true
		}
	}
	return false
}

func preEmitLabelSupportedByRuntimeArtifact(label string, ctx *types.BusContext) bool {
	if ctx == nil || ctx.Mutable == nil {
		return false
	}
	if bundle := ctx.Mutable.LogTriage(); bundle != nil {
		if preEmitRuntimeLabelSupportedByLogBundle(label, bundle) {
			return true
		}
	}
	if perf := ctx.Mutable.PerfTrace(); perf != nil {
		for _, frame := range perf.LogFrames() {
			if preEmitRuntimeLabelSupportedByFrame(label, frame) {
				return true
			}
		}
	}
	return false
}

func preEmitRuntimeLabelSupportedByLogBundle(label string, bundle *types.LogBundle) bool {
	if bundle == nil {
		return false
	}
	for _, signal := range bundle.Meta.Signals {
		if preEmitTypedLabelTokenSupportsLabel(string(signal), label) {
			return true
		}
	}
	matched := false
	types.WalkLogErrors(bundle, func(err *types.LogError) {
		if matched || err == nil {
			return
		}
		if preEmitTypedLabelTokenSupportsLabel(err.ObservedTypeLiteral(), label) ||
			preEmitTypedLabelTokenSupportsLabel(err.Message, label) {
			matched = true
		}
	})
	if matched {
		return true
	}
	types.WalkLogFrames(bundle, func(frame types.LogFrame) {
		if matched {
			return
		}
		if preEmitRuntimeLabelSupportedByFrame(label, frame) {
			matched = true
		}
	})
	return matched
}

func preEmitRuntimeLabelSupportedByFrame(label string, frame types.LogFrame) bool {
	return preEmitTypedLabelTokenSupportsLabel(frame.Lang, label) ||
		preEmitTypedLabelTokenSupportsLabel(frame.Func, label) ||
		preEmitTypedLabelTokenSupportsLabel(frame.Pkg, label) ||
		preEmitTypedLabelTokenSupportsLabel(frame.File, label) ||
		preEmitTypedLabelTokenSupportsLabel(frame.Raw, label)
}

func preEmitTypedLabelTokenSupportsLabel(token, label string) bool {
	token = strings.TrimSpace(token)
	label = strings.TrimSpace(label)
	if token == "" || label == "" {
		return false
	}
	t := strings.ToLower(token)
	l := strings.ToLower(label)
	if l == t {
		return true
	}
	if strings.HasPrefix(l, t) && preEmitLabelBoundaryAfter(l, len(t)) {
		return true
	}
	if strings.HasPrefix(t, l) && preEmitLabelBoundaryAfter(t, len(l)) {
		return true
	}
	return false
}

func preEmitLabelBoundaryAfter(s string, n int) bool {
	if n >= len(s) {
		return true
	}
	if s[n] >= 0x80 {
		return true
	}
	switch s[n] {
	case ' ', '\t', '\r', '\n', '.', ':', '/', '\\', '-', '_', '(', ')', '[', ']', '{', '}', ',', ';':
		return true
	}
	return false
}

// preEmitLabelLeadingIdentifier extracts the leading
// identifier-shape token from a label, mirroring
// labelLeadingSymbolIdentifier at internal/orchestrator/contract_check_block.go:1782.
// Kept local to avoid an internal/orchestrator dependency in the
// internal/tool package (would create an import cycle).
//
// Behaviour parity (verbatim mirror, see post-emit comment for
// rationale): returns "" when the label is prose ("Step 1: ..."),
// when the leading run is too short, or when no identifier prefix
// is present.
func preEmitLabelLeadingIdentifier(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return ""
	}
	// Identifier scan: collect leading [A-Za-z_][A-Za-z0-9_.]* run.
	end := 0
	for i, r := range label {
		if i == 0 {
			if !(r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')) {
				return ""
			}
			end = 1
			continue
		}
		if r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' {
			end = i + 1
			continue
		}
		break
	}
	if end == 0 {
		return ""
	}
	return label[:end]
}

// preEmitLabelStartsWithQualifiedCodeIdentity mirrors the post-emit
// contract checker's qualified-identity bypass. Package/module/
// namespace-qualified labels are validated through citation alignment
// and evidence endpoints; the declaration oracle is only precise for
// standalone identifiers.
func preEmitLabelStartsWithQualifiedCodeIdentity(label string) bool {
	token := preEmitLeadingCodeIdentityToken(label)
	if token == "" {
		return false
	}
	if strings.HasPrefix(token, "@") {
		return true
	}
	return strings.Contains(token, ".") ||
		strings.Contains(token, "::") ||
		strings.Contains(token, "/") ||
		strings.Contains(token, `\`)
}

func preEmitLeadingCodeIdentityToken(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return ""
	}
	end := 0
	for end < len(label) {
		c := label[end]
		switch {
		case c >= 'a' && c <= 'z',
			c >= 'A' && c <= 'Z',
			c >= '0' && c <= '9',
			c == '_', c == '.', c == ':', c == '/', c == '\\', c == '-', c == '@':
			end++
			continue
		default:
			goto done
		}
	}
done:
	if end == 0 {
		return ""
	}
	token := strings.Trim(label[:end], ":-")
	if token == "" || !types.IsCodeIdentitySurface(token) {
		return ""
	}
	return token
}

// preEmitLabelLengthFloor mirrors labelHallucinationGateLengthFloor
// at internal/orchestrator/contract_check_block.go:1825. Identifiers
// shorter than this are stdlib-helper false positives (Sprintf,
// Println, New, Get) — too noisy to gate on. Kept local for the same
// import-cycle reason as preEmitLabelLeadingIdentifier.
const preEmitLabelLengthFloor = 10

// preCheckRequiredBlocks mirrors the post-emit
// validateRequiredBlockCoverage core logic (block kind+count) but
// emits user-vocab fix-list entries instead of types.Violation.
func preCheckRequiredBlocks(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if len(view.RequiredBlocks) == 0 {
		return nil
	}
	var out []emitFixHint
	for _, req := range view.RequiredBlocks {
		if !req.Required {
			continue
		}
		got := types.CountAnswerBlocksForRequirement(doc.Blocks, req)
		repair := types.NewAnswerBlockCountRepair(req, got)
		if got < req.MinCount {
			out = append(out, emitFixHint{
				Field:                    fmt.Sprintf("blocks[].kind=%s", req.Kind),
				ExpectedBlockKinds:       req.AcceptedKinds(),
				ExpectedShape:            repair.Instruction(),
				Reason:                   strings.TrimSpace(req.Rationale),
				BlockCardinalityRelation: preEmitBlockCardinalityUnderMin,
			})
			continue
		}
		if req.MaxCount > 0 && got > req.MaxCount {
			out = append(out, emitFixHint{
				Field:                    fmt.Sprintf("blocks[].kind=%s", req.Kind),
				ExpectedBlockKinds:       req.AcceptedKinds(),
				ExpectedShape:            repair.Instruction(),
				Reason:                   strings.TrimSpace(req.Rationale),
				OffendingBlockKinds:      answerBlockKindsPresentForRequirement(doc.Blocks, req),
				BlockCardinalityRelation: preEmitBlockCardinalityOverMax,
			})
		}
	}
	return out
}

func answerBlockKindsPresentForRequirement(blocks []types.AnswerBlock, req types.BlockRequirement) []types.AnswerBlockKind {
	seen := map[types.AnswerBlockKind]bool{}
	var out []types.AnswerBlockKind
	for _, block := range blocks {
		if !types.AnswerBlockCountsForRequirement(block, req) || seen[block.Kind] {
			continue
		}
		seen[block.Kind] = true
		out = append(out, block.Kind)
	}
	return out
}

// preCheckRuntimeTraceModelPrincipalFloor protects answer ownership at the
// exact point before deterministic trace report materializers run. A full
// trace report may add measured tables, projections, and evidence appendices,
// but it must not become the whole visible answer merely because malformed
// model JSON was quarantined down to a caveat/diagram-only document.
//
// The gate is intentionally narrow and structural: a successful typed
// trace_query result, full-report shape authority, and the semantic view's
// required principal block kinds are the only inputs. It never reads request,
// reasoning, block text, or rendered answer prose. Meeting any one required
// principal block requirement is enough for this ownership floor; the normal
// advisory required-block checks continue to describe the complete shape.
func preCheckRuntimeTraceModelPrincipalFloor(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || view == nil || pctx == nil || pctx.ctx == nil ||
		!runtimeTraceFullReportMaterializationAllowed(pctx.ctx) ||
		!preEmitHasSuccessfulTraceQuery(pctx.ctx) {
		return nil
	}
	principalRequirements := make([]types.BlockRequirement, 0, len(view.RequiredBlocks))
	for _, req := range view.RequiredBlocks {
		if req.Required && req.MinCount > 0 && req.SurfaceRoleHint == types.SurfacePrincipal {
			principalRequirements = append(principalRequirements, req)
		}
	}
	if len(principalRequirements) == 0 {
		return nil
	}
	for _, req := range principalRequirements {
		if types.CountAnswerBlocksForRequirementKinds(doc.Blocks, req) > 0 {
			return nil
		}
	}
	kinds := make([]types.AnswerBlockKind, 0, len(principalRequirements))
	for _, req := range principalRequirements {
		kinds = append(kinds, req.AcceptedKinds()...)
	}
	return []emitFixHint{{
		Field:              "blocks[]",
		ExpectedBlockKinds: kinds,
		ExpectedShape:      "preserve at least one model-authored principal answer block required by the current answer contract before deterministic trace facts are supplemented",
		Reason:             "The trace report may supplement measured facts, but the diagnosis, prioritization, and conclusion must remain in a model-authored principal block; a caveat or diagram alone is not the answer.",
		ForceHard:          true,
		HardSignal:         preEmitHardSignalRuntimeTraceModelPrincipal,
	}}
}

func preEmitHasSuccessfulTraceQuery(ctx *types.BusContext) bool {
	if ctx == nil {
		return false
	}
	input := types.ObservationLedgerInputFromBusContext(ctx, types.ObservationExtractLedgerEvidenceLimit)
	for _, results := range [][]types.ToolResult{input.ToolResults, input.SystemTraceSupplementResults} {
		for _, result := range results {
			if result.Success && strings.EqualFold(strings.TrimSpace(result.ToolName), "trace_query") {
				return true
			}
		}
	}
	return false
}

// preCheckPrincipalClaimUse mirrors validatePrincipalClaimUse's
// "principal block lacks claim_use annotation" branch + the
// 2026-05-04 single-AcceptableClaimForm relaxation that lets blocks
// with structural grounding (facet_ids non-empty + at least one
// item with citation_ref >= 0) skip the explicit claim_uses
// annotation. Returning a fix hint here directs the LLM to emit
// claim_uses[] before persist; without this the LLM ships and we
// pay a full orchestrator retry round.
func preCheckPrincipalClaimUse(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	reqByKind := make(map[types.AnswerBlockKind]types.BlockRequirement, len(view.RequiredBlocks))
	for _, r := range view.RequiredBlocks {
		for _, kind := range r.AcceptedKinds() {
			if _, ok := reqByKind[kind]; !ok {
				reqByKind[kind] = r
			}
		}
	}
	var out []emitFixHint
	for _, b := range doc.Blocks {
		req, ok := reqByKind[b.Kind]
		if !ok {
			continue
		}
		if len(req.AcceptableClaimForms) == 0 {
			continue
		}
		isPrincipal := b.SurfaceRole == types.SurfacePrincipal ||
			(b.SurfaceRole == "" && req.SurfaceRoleHint == types.SurfacePrincipal)
		if !isPrincipal {
			continue
		}
		if hasAnyClaimUse(b) {
			continue
		}
		if types.AnswerBlockHasActiveTypedDecisionCarrier(b, view) {
			continue
		}
		// Single-form relaxation: when the contract declares exactly
		// one AcceptableClaimForm AND the block already carries
		// structural grounding, the LLM's emit is unambiguously
		// correct even without the explicit claim_uses[]. Skip
		// the fix hint in that path.
		if len(req.AcceptableClaimForms) == 1 && hasStructuralGrounding(b) {
			continue
		}
		formNames := make([]string, 0, len(req.AcceptableClaimForms))
		for _, f := range req.AcceptableClaimForms {
			formNames = append(formNames, fmt.Sprintf("%q", string(f)))
		}
		out = append(out, emitFixHint{
			Field: fmt.Sprintf("blocks[id=%q].claim_uses", b.ID),
			ExpectedShape: fmt.Sprintf(
				"add a one-element claim_uses[] array on this principal block; claim_form must be one of [%s]",
				strings.Join(formNames, ", ")),
			Reason: "principal blocks need a claim annotation so the answer's typed payload can be matched to its evidence shape",
		})
	}
	return out
}

// normalizeViewCompatibleAnswerDocument intentionally does not mutate the
// model-authored document. AnswerSemanticView is an input contract for typed
// guidance and validation, not authority to merge, delete, reorder, or stamp
// fields onto the model's answer so that the same contract later accepts it.
// Keep the function as a compatibility chokepoint for callers and old recovery
// payloads; incompatible fields must be reported by the validators instead.
func normalizeViewCompatibleAnswerDocument(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) int {
	if doc == nil || view == nil {
		return 0
	}
	return 0
}

// normalizeSuppressedExactResolutionAnswerSurface removes legacy/recovery
// metadata from a lane the current typed schema does not expose. Normal model
// emits cannot populate this field because BuildAnswerDocumentParametersFor
// omits it; this is only a fail-closed compatibility guard for preserved or
// older documents and never edits model-authored prose blocks.
func normalizeSuppressedExactResolutionAnswerSurface(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) int {
	if doc == nil || view == nil || !view.SuppressExactResolutionAnswerSurface || doc.ExactResolution == nil {
		return 0
	}
	doc.ExactResolution = nil
	return 1
}

// normalizeAmbiguousMultiTargetAbsentExactResolution drops a document-wide
// absence verdict when the typed contract names more than one distinct target.
// AnswerExactResolution has no target_ref, so one absent status cannot say
// which member is absent and would render as a false all-target banner for a
// mixed present/absent request. The visible answer blocks and scoped negative
// authority remain intact; a future per-target carrier can replace this
// fail-closed compatibility repair.
func normalizeAmbiguousMultiTargetAbsentExactResolution(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) int {
	if doc == nil || doc.ExactResolution == nil ||
		doc.ExactResolution.Status != types.AnswerExactResolutionAbsent ||
		view == nil || view.ExactResolution == nil {
		return 0
	}
	seen := make(map[string]struct{}, len(view.ExactResolution.Targets))
	for _, target := range view.ExactResolution.Targets {
		target = strings.TrimSpace(target)
		if target != "" {
			seen[target] = struct{}{}
		}
	}
	if len(seen) <= 1 {
		return 0
	}
	doc.ExactResolution = nil
	return 1
}

// normalizeObservedArtifactClaimUseCarriers repairs the non-visible typed
// carrier for runtime/log/trace observations. If the typed bus contract says an
// observed-artifact lane is required and the model already marked a visible
// block with facet_id=observed_artifact_fact, adding
// claim_form=external_observation is schema metadata over existing content. It
// does not author a new answer fact, does not inspect user/model prose, and
// avoids turning a local carrier omission into a generic user-facing acceptance
// caveat.
func normalizeObservedArtifactClaimUseCarriers(doc *types.AnswerDocumentV2, ctx *types.BusContext) int {
	if doc == nil || !types.AnswerRequiresObservedArtifactCarrier(ctx) {
		return 0
	}
	const facet = string(types.FacetObservedArtifactFact)
	fixed := 0
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if !preEmitBlockHasVisiblePayload(*block) {
			continue
		}
		if !preEmitBlockSharesFacet(*block, []string{facet}) {
			continue
		}
		if blockHasObservedArtifactClaimUse(*block) {
			continue
		}
		block.ClaimUses = append(block.ClaimUses, types.RenderedClaimUse{
			ClaimForm: types.ClaimExternalObservation,
			FacetID:   facet,
		})
		fixed++
	}
	return fixed
}

func blockHasObservedArtifactClaimUse(block types.AnswerBlock) bool {
	const facet = string(types.FacetObservedArtifactFact)
	blockDeclaresFacet := false
	for _, id := range block.FacetIDs {
		if strings.TrimSpace(id) == facet {
			blockDeclaresFacet = true
			break
		}
	}
	for _, cu := range block.ClaimUses {
		if cu.ClaimForm != types.ClaimExternalObservation {
			continue
		}
		if strings.TrimSpace(cu.FacetID) == facet || blockDeclaresFacet {
			return true
		}
	}
	return false
}

func normalizeCitationBackedPrincipalClaimUses(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) int {
	if doc == nil || view == nil || pctx == nil || pctx.ctx == nil || pctx.ctx.Mutable == nil {
		return 0
	}
	fixed := 0
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if hasAnyClaimUse(*block) || types.AnswerBlockHasActiveTypedDecisionCarrier(*block, view) {
			continue
		}
		if !preEmitBlockRendersItemSurface(block.Kind) || len(block.Items) == 0 {
			continue
		}
		if !preEmitBlockIsPrincipalForView(*block, view) {
			continue
		}
		allowed := preEmitAllowedClaimFormsForBlock(*block, view)
		if len(allowed) == 0 {
			continue
		}
		forms := citationBackedClaimFormsForBlock(*block, doc, pctx, allowed)
		if len(forms) == 0 {
			continue
		}
		facetID := ""
		if len(block.FacetIDs) == 1 {
			facetID = strings.TrimSpace(block.FacetIDs[0])
		}
		for _, form := range forms {
			block.ClaimUses = append(block.ClaimUses, types.RenderedClaimUse{
				FacetID:   facetID,
				ClaimForm: form,
			})
		}
		fixed++
	}
	return fixed
}

func preEmitBlockIsPrincipalForView(block types.AnswerBlock, view *types.AnswerSemanticView) bool {
	if block.SurfaceRole == types.SurfacePrincipal {
		return true
	}
	if block.SurfaceRole != "" || view == nil {
		return false
	}
	for _, req := range append(append([]types.BlockRequirement(nil), view.RequiredBlocks...), view.OptionalBlocks...) {
		if req.SurfaceRoleHint != types.SurfacePrincipal || !req.AcceptsKind(block.Kind) {
			continue
		}
		if len(req.FacetIDs) > 0 && !preEmitBlockSharesFacet(block, req.FacetIDs) {
			continue
		}
		return true
	}
	return false
}

func preEmitAllowedClaimFormsForBlock(block types.AnswerBlock, view *types.AnswerSemanticView) []types.ClaimForm {
	if view == nil {
		return nil
	}
	var out []types.ClaimForm
	seen := map[types.ClaimForm]bool{}
	for _, req := range append(append([]types.BlockRequirement(nil), view.RequiredBlocks...), view.OptionalBlocks...) {
		if !req.AcceptsKind(block.Kind) || len(req.AcceptableClaimForms) == 0 {
			continue
		}
		if len(req.FacetIDs) > 0 && !preEmitBlockSharesFacet(block, req.FacetIDs) {
			continue
		}
		for _, form := range req.AcceptableClaimForms {
			if form == "" || seen[form] {
				continue
			}
			seen[form] = true
			out = append(out, form)
		}
	}
	return out
}

func citationBackedClaimFormsForBlock(block types.AnswerBlock, doc *types.AnswerDocumentV2, pctx *preEmitCheckContext, allowed []types.ClaimForm) []types.ClaimForm {
	if doc == nil || pctx == nil || len(allowed) == 0 {
		return nil
	}
	allowedSet := make(map[types.ClaimForm]bool, len(allowed))
	for _, form := range allowed {
		if form != "" {
			allowedSet[form] = true
		}
	}
	seen := map[types.ClaimForm]bool{}
	var out []types.ClaimForm
	for _, item := range block.Items {
		if item.CitationRef < 0 || item.CitationRef >= len(doc.Citations) {
			continue
		}
		cited, found := pctx.citedEvidenceItems(doc.Citations[item.CitationRef])
		if !found {
			continue
		}
		for _, ev := range cited {
			form := types.ClaimFormOf(ev)
			if form == "" || form == types.ClaimUnknown || !allowedSet[form] || seen[form] {
				continue
			}
			seen[form] = true
			out = append(out, form)
		}
	}
	return out
}

func normalizeAbsentExactResolutionScalarBlocks(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) int {
	if doc == nil || doc.ExactResolution == nil || doc.ExactResolution.Status != types.AnswerExactResolutionAbsent {
		return 0
	}
	if view == nil || view.ExactResolution == nil || len(view.ExactResolution.Targets) != 1 {
		return 0
	}
	if len(doc.Blocks) == 0 {
		return 0
	}
	filtered := doc.Blocks[:0]
	removed := 0
	for _, block := range doc.Blocks {
		if block.Kind == types.BlockScalar {
			removed++
			continue
		}
		filtered = append(filtered, block)
	}
	if removed == 0 {
		return 0
	}
	doc.Blocks = filtered
	return removed
}

// NormalizeAnswerDocumentForRecovery applies the same deterministic
// compatibility repairs used by emit_answer_document, then re-runs the
// pre-emit checks through the same hard/advisory split. It is intentionally
// exported for orchestrator's transient-failure salvage path: a rejected draft
// may be shown to users when it has no currently-hard structural blocker.
func NormalizeAnswerDocumentForRecovery(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext) (changed bool, ok bool) {
	if doc == nil || view == nil {
		return false, false
	}
	before, _ := json.Marshal(doc)
	pctx := newPreEmitCheckContext(ctx)
	normalizeAnswerDocumentForPreEmit("answer_document_recovery", doc, view, ctx, pctx)
	after, _ := json.Marshal(doc)
	hints := runPreEmitChecksWithContext(doc, view, preEmitOracleFromCtx(ctx), pctx)
	hardHints, _ := splitPreEmitHintsByGate(hints)
	return !bytes.Equal(before, after), len(hardHints) == 0
}

func normalizeAutoRepairableRequiredFacetIDs(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) int {
	if doc == nil || view == nil || view.FacetCoverage == nil || len(view.FacetCoverage.Required) == 0 {
		return 0
	}
	genericTarget := -1
	fixed := 0
	for _, req := range view.FacetCoverage.Required {
		facet := strings.TrimSpace(string(req.Kind))
		if facet == "" || !req.RequiresHardDeclaration() || !preEmitAutoRepairableFacetID(facet) {
			continue
		}
		if answerDocumentDeclaresFacetID(doc, facet) {
			continue
		}
		target := -1
		if types.AnswerFacetKind(facet) == types.FacetEnumerationItem {
			target = preEmitAutoRepairEnumerationFacetTarget(doc)
		} else {
			if genericTarget < 0 {
				genericTarget = preEmitAutoRepairFacetTarget(doc)
			}
			target = genericTarget
		}
		if target < 0 {
			continue
		}
		doc.Blocks[target].FacetIDs = mergeStringSet(doc.Blocks[target].FacetIDs, []string{facet})
		fixed++
	}
	return fixed
}

func preEmitAutoRepairableFacetID(facet string) bool {
	switch types.AnswerFacetKind(strings.TrimSpace(facet)) {
	case types.FacetCurrentCodePath, types.FacetResolvedLiteralOrSymbol, types.FacetEnumerationItem:
		// These are carrier metadata over already-rendered code paths /
		// symbols. Adding the missing facet_id to a visible principal
		// block does not invent a user-visible claim or change the answer
		// shape, and avoids a full finalizer rewrite for non-visible JSON
		// metadata.
		//
		// enumeration_item is accepted only when
		// preEmitAutoRepairEnumerationFacetTarget finds an existing
		// visible, cited principal item carrier; plain prose never
		// qualifies.
		return true
	default:
		// Shape-bearing facets (diagram_spine, bucket labels, path edges,
		// guards, etc.) stay with the normal typed gate:
		// auto-declaring them could hide a genuinely missing block, row, or
		// diagram.
		return false
	}
}

func answerDocumentDeclaresFacetID(doc *types.AnswerDocumentV2, facet string) bool {
	if doc == nil || facet == "" {
		return false
	}
	for i := range doc.Blocks {
		for _, fid := range doc.Blocks[i].FacetIDs {
			if strings.TrimSpace(fid) == facet {
				return true
			}
		}
		for _, claim := range doc.Blocks[i].ClaimUses {
			if strings.TrimSpace(claim.FacetID) == facet {
				return true
			}
		}
	}
	return false
}

func preEmitAutoRepairFacetTarget(doc *types.AnswerDocumentV2) int {
	if doc == nil || len(doc.Blocks) == 0 {
		return -1
	}
	for i, block := range doc.Blocks {
		if block.Kind == types.BlockCaveat || block.SurfaceRole != types.SurfacePrincipal {
			continue
		}
		if preEmitBlockCanCarryAutoFacet(doc, block) {
			return i
		}
	}
	for i, block := range doc.Blocks {
		if block.Kind == types.BlockCaveat {
			continue
		}
		if preEmitBlockCanCarryAutoFacet(doc, block) {
			return i
		}
	}
	return -1
}

func preEmitAutoRepairEnumerationFacetTarget(doc *types.AnswerDocumentV2) int {
	if doc == nil {
		return -1
	}
	for i, block := range doc.Blocks {
		if types.AnswerBlockHasStructuralPrincipalEnumerationCarrier(doc, block) {
			return i
		}
	}
	return -1
}

func preEmitBlockCanCarryAutoFacet(doc *types.AnswerDocumentV2, block types.AnswerBlock) bool {
	if !preEmitBlockHasVisiblePayload(block) {
		return false
	}
	if preEmitBlockHasCitationSurface(block) {
		return true
	}
	return doc != nil && len(doc.Citations) > 0
}

func preEmitBlockHasVisiblePayload(block types.AnswerBlock) bool {
	if strings.TrimSpace(block.Title) != "" || strings.TrimSpace(block.Text) != "" || len(block.Items) > 0 {
		return true
	}
	return block.Diagram != nil && strings.TrimSpace(block.Diagram.Body) != ""
}

func preEmitBlockHasCitationSurface(block types.AnswerBlock) bool {
	for _, item := range block.Items {
		if item.CitationRef >= 0 {
			return true
		}
	}
	return false
}

func normalizeImplicitDefinitionClaimUses(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) int {
	if doc == nil || view == nil {
		return 0
	}
	reqByKind := make(map[types.AnswerBlockKind]types.BlockRequirement, len(view.RequiredBlocks))
	for _, r := range view.RequiredBlocks {
		for _, kind := range r.AcceptedKinds() {
			if _, ok := reqByKind[kind]; !ok {
				reqByKind[kind] = r
			}
		}
	}
	fixed := 0
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		req, ok := reqByKind[b.Kind]
		if !ok || len(req.AcceptableClaimForms) == 0 {
			continue
		}
		isPrincipal := b.SurfaceRole == types.SurfacePrincipal ||
			(b.SurfaceRole == "" && req.SurfaceRoleHint == types.SurfacePrincipal)
		if !isPrincipal || hasAnyClaimUse(*b) || types.AnswerBlockHasActiveTypedDecisionCarrier(*b, view) {
			continue
		}
		if !claimFormAllowed(req.AcceptableClaimForms, types.ClaimDefinitionFact) {
			continue
		}
		switch b.Kind {
		case types.BlockSummary, types.BlockSection:
		default:
			continue
		}
		claim := types.RenderedClaimUse{ClaimForm: types.ClaimDefinitionFact}
		if len(b.FacetIDs) == 1 {
			claim.FacetID = strings.TrimSpace(b.FacetIDs[0])
		}
		b.ClaimUses = append(b.ClaimUses, claim)
		fixed++
	}
	return fixed
}

func claimFormAllowed(forms []types.ClaimForm, want types.ClaimForm) bool {
	for _, form := range forms {
		if form == want {
			return true
		}
	}
	return false
}

func normalizeInactiveTypedDecisionVerdictFields(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) int {
	if doc == nil || view == nil {
		return 0
	}
	errorGranularityActive := view.ErrorGranularityProfile != nil && view.ErrorGranularityProfile.Active()
	currentStatusActive := view.CurrentStatusDiagnostic != nil && view.CurrentStatusDiagnostic.Required
	fixed := 0
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind != types.BlockDecision {
			continue
		}
		if !errorGranularityActive && doc.Blocks[i].ErrorGranularityVerdict != "" {
			doc.Blocks[i].ErrorGranularityVerdict = ""
			fixed++
		}
		if !currentStatusActive && doc.Blocks[i].CurrentStatusVerdict != "" {
			doc.Blocks[i].CurrentStatusVerdict = ""
			fixed++
		}
	}
	return fixed
}

func normalizeExcessRequiredSummaryBlocks(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) int {
	if doc == nil || view == nil || !viewRequiresSingleSummaryBlock(view) {
		return 0
	}
	lead := -1
	fixed := 0
	for i := 0; i < len(doc.Blocks); i++ {
		if doc.Blocks[i].Kind != types.BlockSummary {
			continue
		}
		if lead < 0 {
			lead = i
			continue
		}
		mergeSummaryBlock(&doc.Blocks[lead], doc.Blocks[i])
		doc.Blocks = append(doc.Blocks[:i], doc.Blocks[i+1:]...)
		i--
		fixed++
	}
	return fixed
}

func viewRequiresSingleSummaryBlock(view *types.AnswerSemanticView) bool {
	if view == nil {
		return false
	}
	for _, req := range view.RequiredBlocks {
		if req.Required && req.Kind == types.BlockSummary && req.MaxCount == 1 {
			return true
		}
	}
	return false
}

func mergeSummaryBlock(dst *types.AnswerBlock, src types.AnswerBlock) {
	if dst == nil {
		return
	}
	if strings.TrimSpace(dst.Title) == "" {
		dst.Title = src.Title
	}
	dst.Text = mergeSummaryText(dst.Text, src.Text)
	dst.Items = append(dst.Items, src.Items...)
	dst.FacetIDs = mergeStringSet(dst.FacetIDs, src.FacetIDs)
	dst.ClaimUses = mergeRenderedClaimUses(dst.ClaimUses, src.ClaimUses)
	dst.EdgeAnchors = mergeDiagramEdgeAnchors(dst.EdgeAnchors, src.EdgeAnchors)
	if dst.SurfaceRole == "" {
		dst.SurfaceRole = src.SurfaceRole
	}
	if dst.TraceCausalClaimCaliber == "" {
		dst.TraceCausalClaimCaliber = src.TraceCausalClaimCaliber
	}
}

func mergeSummaryText(a, b string) string {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	switch {
	case a == "":
		return b
	case b == "":
		return a
	case a == b:
		return a
	default:
		return a + "\n\n" + b
	}
}

func mergeStringSet(dst, src []string) []string {
	seen := make(map[string]bool, len(dst)+len(src))
	out := make([]string, 0, len(dst)+len(src))
	for _, value := range append(append([]string(nil), dst...), src...) {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func mergeRenderedClaimUses(dst, src []types.RenderedClaimUse) []types.RenderedClaimUse {
	seen := make(map[types.RenderedClaimUse]bool, len(dst)+len(src))
	out := make([]types.RenderedClaimUse, 0, len(dst)+len(src))
	for _, value := range append(append([]types.RenderedClaimUse(nil), dst...), src...) {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func mergeDiagramEdgeAnchors(dst, src []types.DiagramEdgeAnchor) []types.DiagramEdgeAnchor {
	seen := make(map[types.DiagramEdgeAnchor]bool, len(dst)+len(src))
	out := make([]types.DiagramEdgeAnchor, 0, len(dst)+len(src))
	for _, value := range append(append([]types.DiagramEdgeAnchor(nil), dst...), src...) {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func preCheckRequiredCandidateRoles(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if doc == nil || view == nil || len(view.RequiredCandidateRoles) == 0 {
		return nil
	}
	missing := types.MissingRequiredCandidateRoles(doc, view.RequiredCandidateRoles)
	if len(missing) == 0 {
		return nil
	}
	roles := make([]string, 0, len(missing))
	for _, role := range missing {
		roles = append(roles, string(role))
	}
	return []emitFixHint{{
		Field: "blocks[].items[].candidate_role",
		ExpectedShape: "principal scalar/list/table item(s) must carry `candidate_role` for the requested answer role(s): " +
			strings.Join(roles, ", "),
		Reason: "the typed request contract requires these positive answer roles; prose-only wording or adjacent roles cannot satisfy a structural role-binding request.",
	}}
}

func preCheckRequiredMechanismAnchors(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if view != nil && view.Family == types.QFCallChain {
		return nil
	}
	return preCheckRequiredMechanismAnchorSet(doc, view)
}

func preCheckCallChainEndpoints(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if view == nil || view.Family != types.QFCallChain {
		return nil
	}
	hints := preCheckRequiredMechanismAnchorSet(doc, view)
	for i := range hints {
		hints[i].HardSignal = preEmitHardSignalTypedCallChainEndpoints
	}
	return hints
}

func preCheckRequiredMechanismAnchorSet(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if doc == nil || view == nil || len(view.RequiredMechanismAnchors) == 0 {
		return nil
	}
	missing := types.MissingRequiredMechanismAnchors(doc, view.RequiredMechanismAnchors)
	if len(missing) == 0 {
		return nil
	}
	labels := make([]string, 0, len(missing))
	for _, anchor := range missing {
		labels = append(labels, anchor.Text)
	}
	return []emitFixHint{{
		Field:         "blocks[].items[].label",
		ExpectedShape: requiredMechanismAnchorRepairShape(view, labels),
		Reason:        "the typed mechanism-anchor contract requires exact endpoint anchors in structured fields; summary prose alone cannot satisfy this boundary.",
	}}
}

func requiredMechanismAnchorRepairShape(view *types.AnswerSemanticView, labels []string) string {
	shape := "structured answer anchor label(s) must preserve: " + strings.Join(labels, ", ") + ". Preserve each missing anchor as one of: an exact standalone ordered_list/table label; an exact endpoint in a single-edge label whose block claim_uses declares the matching typed identity relation; or the visible node identity declared for an endpoint of a typed diagram edge. Sequence message text/parameters are not endpoint identity. Use a matching citation_ref when available. If collected typed evidence proves only a sibling/nearby symbol or does not prove a path to the exact endpoint, keep the exact requested label and disclose that evidence boundary in the item text instead of substituting the nearby symbol."
	if view != nil && view.CallChainEndpointBoundary != nil && view.CallChainEndpointBoundary.Active() {
		shape += " This call-chain has a typed no_directed_path endpoint boundary: place the requested sink in a separate supporting boundary item/block, not as the last hop of the principal directed ordered_list. Definition-only endpoint visibility does not make it a reachable path member."
	}
	return shape
}

func sanitizeRequiredMechanismAnchorID(label string) string {
	label = strings.ToLower(strings.TrimSpace(label))
	var b strings.Builder
	lastUnderscore := false
	for _, r := range label {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		if ok {
			b.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func parsePreEmitLocation(loc string) (string, int, bool) {
	loc = strings.TrimSpace(loc)
	if loc == "" {
		return "", 0, false
	}
	idx := strings.LastIndex(loc, ":")
	if idx <= 0 || idx == len(loc)-1 {
		return "", 0, false
	}
	file := strings.TrimSpace(loc[:idx])
	lineRaw := strings.TrimSpace(loc[idx+1:])
	line, err := strconv.Atoi(lineRaw)
	if err != nil || line <= 0 || file == "" {
		return "", 0, false
	}
	return file, line, true
}

func preCheckInactiveTypedDecisionVerdicts(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if doc == nil || view == nil {
		return nil
	}
	errorGranularityActive := view.ErrorGranularityProfile != nil && view.ErrorGranularityProfile.Active()
	currentStatusActive := view.CurrentStatusDiagnostic != nil && view.CurrentStatusDiagnostic.Required
	for _, block := range doc.Blocks {
		if block.Kind != types.BlockDecision {
			continue
		}
		id := strings.TrimSpace(block.ID)
		if !errorGranularityActive && block.ErrorGranularityVerdict != "" {
			field := "blocks[kind=decision].error_granularity_verdict"
			if id != "" {
				field = fmt.Sprintf("blocks[id=%q].error_granularity_verdict", id)
			}
			return []emitFixHint{{
				Field:         field,
				ExpectedShape: "omit `error_granularity_verdict` unless the typed error-granularity contract is active for this request",
				Reason:        "typed decision verdict fields are lane-specific; an inactive failure-scope verdict must not share the current-status decision surface.",
			}}
		}
		if !currentStatusActive && block.CurrentStatusVerdict != "" {
			field := "blocks[kind=decision].current_status_verdict"
			if id != "" {
				field = fmt.Sprintf("blocks[id=%q].current_status_verdict", id)
			}
			return []emitFixHint{{
				Field:         field,
				ExpectedShape: "omit `current_status_verdict` unless the typed current-status diagnostic contract is active for this request",
				Reason:        "typed decision verdict fields are lane-specific; an inactive current-status verdict must not share unrelated decision surfaces.",
			}}
		}
	}
	return nil
}

func preCheckErrorGranularityVerdict(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if doc == nil || view == nil || view.ErrorGranularityProfile == nil || !view.ErrorGranularityProfile.Active() {
		return nil
	}
	if !types.MissingErrorGranularityVerdict(doc, view.ErrorGranularityProfile) {
		if verdict, mismatch := types.ErrorGranularityVerdictOptionMismatch(doc, view.ErrorGranularityProfile); mismatch {
			options := make([]string, 0, len(view.ErrorGranularityProfile.RequestedVerdictOptions))
			for _, option := range view.ErrorGranularityProfile.RequestedVerdictOptions {
				options = append(options, string(option))
			}
			options = append(options, string(types.ErrorGranularityNotEnoughEvidence))
			return []emitFixHint{{
				Field: "blocks[].error_granularity_verdict",
				ExpectedShape: fmt.Sprintf(
					"replace `error_granularity_verdict=%s` with one of the request's typed verdict options: %s",
					verdict, strings.Join(options, ", ")),
				Reason: "the typed failure-scope request contract listed explicit verdict alternatives; use the most specific supported option instead of a broader umbrella verdict.",
			}}
		}
		return nil
	}
	return []emitFixHint{{
		Field: "blocks[].error_granularity_verdict",
		ExpectedShape: "principal `decision` block must set `error_granularity_verdict` to one of: " +
			strings.Join(errorGranularityVerdictValues(), ", "),
		Reason: "the typed failure-scope request contract requires a canonical decision verdict enum; prose-only wording does not satisfy it.",
	}}
}

func preCheckCurrentStatusVerdict(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || view == nil || view.CurrentStatusDiagnostic == nil || !view.CurrentStatusDiagnostic.Required {
		return nil
	}
	if !types.MissingCurrentStatusVerdict(doc, view.CurrentStatusDiagnostic) {
		return nil
	}
	// SPR #72 (RTC §8.3): when the origin-lane observation ledger carries
	// zero current_source evidence for this run, the current-status
	// obligation is not evaluable — do not force the model to side-pick a
	// verdict enum it has no source evidence for. Precise signal (lane
	// record count), demand-waiver only; runs WITH source evidence keep
	// the demand byte-identical.
	if pctx != nil && pctx.ctx != nil && !types.BusContextHasCurrentSourceObservationEvidence(pctx.ctx) {
		return nil
	}
	return []emitFixHint{{
		Field: "blocks[].current_status_verdict",
		ExpectedShape: "principal `decision` block must set `current_status_verdict` to one of: " +
			strings.Join(currentStatusVerdictValues(view.CurrentStatusDiagnostic), ", "),
		Reason: "the typed current-status diagnostic contract requires a canonical decision verdict enum; prose-only wording does not satisfy it.",
	}}
}

func preCheckTraceCausalClaimCaliber(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if doc == nil || view == nil || !view.TraceCausalClaimContract.Active() {
		return nil
	}
	allowed := make([]string, 0, len(view.TraceCausalClaimContract.Allowed))
	for _, caliber := range view.TraceCausalClaimContract.Allowed {
		allowed = append(allowed, string(caliber))
	}
	for _, block := range doc.Blocks {
		if block.Kind != types.BlockSummary || block.SurfaceRole != types.SurfacePrincipal {
			continue
		}
		if view.TraceCausalClaimContract.Allows(block.TraceCausalClaimCaliber) {
			return nil
		}
		return []emitFixHint{traceCausalClaimCaliberHint(
			fmt.Sprintf("blocks[id=%q].trace_causal_claim_caliber", block.ID),
			"set the principal Trace summary's `trace_causal_claim_caliber` to one of the typed evidence ceiling values: "+strings.Join(allowed, ", ")+"; `unproven` is an evidence status, not a caliber; use `bounded_window_candidate` when the summary names/ranks bounded candidates and `no_causal_conclusion` only when it makes no cause/candidate attribution",
			"this model-authored field declares the causal strength of the summary; only the typed Trace evidence ceiling is validated, with no prose inference or conclusion replacement",
		)}
	}
	return []emitFixHint{traceCausalClaimCaliberHint(
		"blocks[] (missing kind=summary,surface_role=principal block)",
		"use `add_blocks` to "+TraceCausalClaimPrincipalSummaryShape(view.TraceCausalClaimContract.Allowed)+" `unproven` is an evidence status, not a caliber; use `bounded_window_candidate` when the summary names/ranks bounded candidates and `no_causal_conclusion` only when it makes no cause/candidate attribution",
		"the target block does not exist, so setting the field on an existing `section` cannot satisfy the Trace summary contract; the lead text and conclusion remain model-authored",
	)}
}

func traceCausalClaimCaliberHint(field, expected, reason string) emitFixHint {
	return emitFixHint{
		Field:              field,
		ExpectedShape:      expected,
		Reason:             reason,
		ForceHard:          true,
		HardSignal:         preEmitHardSignalTypedTraceCausalClaimCaliber,
		ExpectedBlockKinds: []types.AnswerBlockKind{types.BlockSummary},
	}
}

func currentStatusVerdictValues(contract *types.CurrentStatusDiagnosticContract) []string {
	allowed := types.CurrentStatusAllowedVerdicts(contract)
	out := make([]string, 0, len(allowed))
	for _, verdict := range allowed {
		out = append(out, string(verdict))
	}
	return out
}

// preCheckUncertaintyBlock checks the contract's uncertainty rules.
// Mirrors validateUncertaintyBlockPresence's load-bearing path:
// when an UncertaintyRule fires (resolved fact: a layer the user
// asked about has no grounded binding) and no caveat block sits in
// the doc, surface a fix hint.
//
// Pre-emit and post-emit share AnswerSemanticView.ActiveUncertaintyRules so an
// unpromoted advisory facet cannot mint a generic caveat on the accepted path.
func preCheckUncertaintyBlock(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if len(view.ActiveUncertaintyRules()) == 0 {
		return nil
	}
	hasCaveat := false
	for _, b := range doc.Blocks {
		if b.Kind == types.BlockCaveat {
			hasCaveat = true
			break
		}
	}
	if hasCaveat {
		return nil
	}
	return []emitFixHint{{
		Field:         "blocks[].kind=caveat",
		ExpectedShape: "emit a caveat block disclosing what was searched and what remained uncertain",
		Reason:        "the question's contract carries uncertainty rules that require explicit boundary disclosure",
	}}
}

// preCheckFacetCoverage mirrors the emit-time hard subset of the
// post-emit facet coverage check. Only facets that are hard by template
// are checked here and then routed through the central hard/advisory split:
// their absence may be recorded later, but it must not burn a finalizer
// retry when the answer already cites the underlying code.
func preCheckFacetCoverage(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView) []emitFixHint {
	if view.FacetCoverage == nil || len(view.FacetCoverage.Required) == 0 {
		return nil
	}
	covered := make(map[string]bool, 8)
	for _, b := range doc.Blocks {
		for _, fid := range b.FacetIDs {
			covered[strings.TrimSpace(fid)] = true
		}
		for _, cu := range b.ClaimUses {
			if cu.FacetID != "" {
				covered[strings.TrimSpace(cu.FacetID)] = true
			}
		}
	}
	var out []emitFixHint
	for _, req := range view.FacetCoverage.Required {
		if !req.RequiresHardDeclaration() {
			continue
		}
		kind := strings.TrimSpace(string(req.Kind))
		if kind == "" || covered[kind] {
			continue
		}
		if types.AnswerFacetKind(kind) == types.FacetEnumerationItem && preEmitDocumentHasStructuralEnumerationFacetCarrier(doc) {
			continue
		}
		out = append(out, emitFixHint{
			Field: "blocks[].facet_ids OR blocks[].claim_uses[].facet_id",
			ExpectedShape: fmt.Sprintf(
				"declare facet_id=%q on at least one block whose payload covers this facet",
				kind),
			Reason: "the question's contract requires this facet to be anchored on the answer surface",
		})
	}
	return out
}

// preCheckCallChainEndpointBoundaryFacetOwnership closes the structured
// ownership seam between a typed no-directed-path endpoint capsule and the
// block that declares principal_path_edge. SourceCandidate has already been
// narrowed to the exact endpoint-boundary subgraph, but a block-level facet
// annotation can otherwise cover an arbitrary roster of sibling calls because
// items intentionally do not carry their own claim annotations.
//
// The check reads only the typed boundary disposition, typed call-edge evidence
// IDs, structured facet annotations, and citation refs. It does not inspect the
// user's request or any visible model prose. Independent grounded calls remain
// legal in sibling support blocks; they simply cannot borrow the principal
// endpoint facet.
func preCheckCallChainEndpointBoundaryFacetOwnership(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, pctx *preEmitCheckContext) []emitFixHint {
	if doc == nil || view == nil || pctx == nil || pctx.ctx == nil ||
		view.Family != types.QFCallChain || view.CallChainEndpointBoundary == nil ||
		!view.CallChainEndpointBoundary.Active() ||
		view.CallChainEndpointBoundary.Disposition != types.CallChainEndpointNoDirectedPath ||
		view.CallChainEndpointBoundary.EvidenceCapsule == nil {
		return nil
	}
	edges := types.CallChainEndpointBoundaryPrincipalEdges(view.CallChainEndpointBoundary.EvidenceCapsule)
	if len(edges) == 0 {
		// With no endpoint-boundary edge, the facet may carry only the typed
		// uncertainty/boundary shape described by the prompt. There is no exact
		// candidate set against which item citations can be compared here.
		return nil
	}
	allowedIDs := make(map[string]bool, len(edges))
	shapeByID := make(map[string]string, len(edges))
	allowedShapes := make([]string, 0, len(edges))
	for _, edge := range edges {
		shape := fmt.Sprintf("%s -> %s", strings.TrimSpace(edge.From), strings.TrimSpace(edge.To))
		if source := strings.TrimSpace(edge.Source); source != "" && edge.LineStart > 0 {
			shape += fmt.Sprintf(" at %s:%d", source, edge.LineStart)
		}
		if id := strings.TrimSpace(edge.EvidenceID); id != "" {
			allowedIDs[id] = true
			shapeByID[id] = shape
		}
		allowedShapes = append(allowedShapes, shape)
	}
	if len(allowedIDs) == 0 {
		return nil
	}
	coveredIDs := make(map[string]bool, len(allowedIDs))
	var mismatches []string
	for _, block := range doc.Blocks {
		if !containsBlockFacet(block, types.FacetPrincipalPathEdge) {
			continue
		}
		switch block.Kind {
		case types.BlockOrderedList, types.BlockBulletList, types.BlockTable:
		default:
			continue
		}
		for _, item := range block.Items {
			matchedIDs := make(map[string]bool)
			citation := "missing"
			for _, rawEvidenceID := range item.EvidenceIDs {
				if id := strings.TrimSpace(rawEvidenceID); allowedIDs[id] {
					matchedIDs[id] = true
				}
			}
			if len(matchedIDs) > 0 {
				citation = fmt.Sprintf("evidence_ids=%v", item.EvidenceIDs)
			} else if item.CitationRef >= 0 && item.CitationRef < len(doc.Citations) {
				cit := doc.Citations[item.CitationRef]
				citation = fmt.Sprintf("%s:%d", strings.TrimSpace(cit.File), cit.Line)
				if evidence, found := pctx.citedEvidenceItems(cit); found {
					for _, ev := range evidence {
						id := strings.TrimSpace(ev.ID)
						if id == "" {
							id = types.StableEvidenceID(ev)
						}
						if allowedIDs[id] {
							matchedIDs[id] = true
						}
					}
				}
			}
			if len(matchedIDs) > 0 {
				// A citation that resolves to exactly one allowed edge proves one
				// coverage seat. If one source line contains multiple allowed
				// edges, ownership is still valid but the item is ambiguous for
				// completeness; keep those seats missing until the model supplies
				// individually citable carriers.
				if len(matchedIDs) == 1 {
					for id := range matchedIDs {
						coveredIDs[id] = true
					}
				}
				continue
			}
			itemID := strings.TrimSpace(item.ID)
			if itemID == "" {
				itemID = "<unnamed>"
			}
			mismatches = append(mismatches, fmt.Sprintf("block=%q item=%q citation=%s", strings.TrimSpace(block.ID), itemID, citation))
		}
	}
	missingShapes := make([]string, 0, len(allowedIDs))
	for _, edge := range edges {
		id := strings.TrimSpace(edge.EvidenceID)
		if id == "" || coveredIDs[id] {
			continue
		}
		shape := shapeByID[id]
		if shape == "" {
			shape = fmt.Sprintf("%s -> %s", strings.TrimSpace(edge.From), strings.TrimSpace(edge.To))
		}
		shape += fmt.Sprintf(" (use evidence_ids=[%s])", strconv.Quote(id))
		missingShapes = append(missingShapes, shape)
	}
	if len(mismatches) == 0 && len(missingShapes) == 0 {
		return nil
	}
	const maxShown = 8
	if len(mismatches) > maxShown {
		mismatches = append(mismatches[:maxShown], fmt.Sprintf("+%d more", len(mismatches)-maxShown))
	}
	detail := "Endpoint-boundary edges: " + strings.Join(allowedShapes, "; ") + "."
	if len(mismatches) > 0 {
		detail += " Off-facet items: " + strings.Join(mismatches, "; ") + "."
	}
	if len(missingShapes) > 0 {
		detail += " Missing endpoint-boundary edges: " + strings.Join(missingShapes, "; ") + "."
		if candidates := answerDocumentPrincipalPathFacetAdditionCandidateBlockIDs(doc, view); len(candidates) > 0 {
			detail += " Exact edge carrier(s) already present but missing only ownership metadata: " +
				strings.Join(candidates, ", ") +
				". On a patch retry, use the projected block_field_edits_v1 add_facet_id=principal_path_edge branch on the chosen existing carrier; do not copy the relation into another block."
		}
	}
	return []emitFixHint{{
		Field:         "blocks[facet_id=principal_path_edge].items[].evidence_ids / blocks[].facet_ids",
		ExpectedShape: "cover every exact endpoint-boundary edge once or more with stable items[].evidence_ids, keep only items backed by that edge set in blocks declaring `principal_path_edge`, and move other grounded local calls to a separate supporting block without that facet. Do not use citation_ref pool-position arithmetic for current-source edge ownership. " + detail,
		Reason:        "a principal endpoint-path facet must cover the complete typed endpoint-boundary subgraph and cannot authorize sibling calls outside it; stable evidence identity survives citation-pool append/remap while independent calls remain available as supporting facts.",
		ForceHard:     true,
		HardSignal:    preEmitHardSignalTypedFacetCandidateOwnership,
	}}
}

func preEmitDocumentHasStructuralEnumerationFacetCarrier(doc *types.AnswerDocumentV2) bool {
	if doc == nil {
		return false
	}
	for _, block := range doc.Blocks {
		if types.AnswerBlockHasStructuralPrincipalEnumerationCarrier(doc, block) {
			return true
		}
	}
	return false
}

// hasAnyClaimUse reports whether the block carries at least one
// block-level claim_uses[] entry. Mirrors the post-emit
// blockHasClaimUse helper but stays package-local in tool/.
func hasAnyClaimUse(b types.AnswerBlock) bool {
	return len(b.ClaimUses) > 0
}

// hasStructuralGrounding reports whether the block already carries
// the structural grounding the single-AcceptableClaimForm relaxation
// recognises (facet_ids non-empty + at least one item with
// citation_ref >= 0). Mirrors hasGroundedCoverage in
// internal/orchestrator/contract_check_block.go.
func hasStructuralGrounding(b types.AnswerBlock) bool {
	if len(b.FacetIDs) == 0 {
		return false
	}
	for _, item := range b.Items {
		if item.CitationRef >= 0 {
			return true
		}
	}
	return false
}

// formatEmitFixHints renders a fix-hint list as a human-readable
// numbered list embedded in the failEmit rejection prose. The LLM
// reads it inside the tool-result and re-emits within the same
// dispatch (BaseAgent's emit-rejection signal handling, see
// emitAnswerDocumentRejectSignal in internal/agent).
//
// Red-line audit (R3/R4/R5/R6/R7/SST/CN+EN-only):
//   - R3 typed: each Field is a schema field name the LLM emits;
//     ExpectedShape names a concrete action; Reason gives the
//     structural why
//   - R4 generic: no project / case names; templated
//   - R5: rejection envelope, never writes answer body
//   - R6 no internal vocab: schema field names + user-vocab prose;
//     "the answer document" is the user-visible carrier name (already
//     in skill prompt); no ViolKind / ClusterKey / SuspectedRoot /
//     "orchestrator" / "pre-emit" architectural terms surface
//   - R7: actionable next steps defer to the current tool schema; this shared
//     envelope cannot choose a tool that a patch-only dispatch has removed or
//     promise retry-budget behavior owned by the caller
//   - SST: matches the existing failEmit message shape (e.g.
//     "blocks[3]: id is required ...")
//   - CN+EN-only: prompt is English, matches the surrounding
//     failEmit envelopes used by NormalizeEmitAnswerBlock
func formatEmitFixHints(hints []emitFixHint) string {
	if len(hints) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("The answer document does not yet meet the structural contract for this question. Apply the corrections below through the current tool schema. When the dispatch provides only a patch tool, submit a patch rather than a full document. Preserve unrelated model-authored content and follow the reported patch transaction state:\n\n")
	for i, h := range hints {
		fmt.Fprintf(&b, "  %d. Field: `%s`\n", i+1, h.Field)
		fmt.Fprintf(&b, "     Action: %s\n", h.ExpectedShape)
		if reason := strings.TrimSpace(h.Reason); reason != "" {
			fmt.Fprintf(&b, "     Why: %s\n", reason)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// formatEmitFixHintsWithRetryCompanions keeps advisory hints advisory while
// making bounded repair choices visible during a retry that a separate precise
// contract has already required. Companion hints are omitted on the accepted
// path and are not included in ToolRepair metadata, so they cannot create or
// prolong a retry loop.
func formatEmitFixHintsWithRetryCompanions(hardHints, advisoryHints []emitFixHint) string {
	base := formatEmitFixHints(hardHints)
	if base == "" {
		return ""
	}
	companions := make([]emitFixHint, 0, len(advisoryHints))
	for _, hint := range advisoryHints {
		if hint.RetryCompanion {
			companions = append(companions, hint)
		}
	}
	if len(companions) == 0 {
		return base
	}
	var b strings.Builder
	b.WriteString(base)
	b.WriteString("\n\nOptional repair context for this already-required retry (this section does not reject an otherwise acceptable answer and must not cause another retry):\n")
	const maxCompanions = 2
	for i, hint := range companions {
		if i >= maxCompanions {
			fmt.Fprintf(&b, "  - +%d more optional hint(s)\n", len(companions)-maxCompanions)
			break
		}
		fmt.Fprintf(&b, "  - Field `%s`: %s\n", strings.TrimSpace(hint.Field), strings.TrimSpace(hint.ExpectedShape))
	}
	return strings.TrimRight(b.String(), "\n")
}

func emitFixHintsRepair(hints []emitFixHint) *types.ToolRepair {
	if len(hints) == 0 {
		return nil
	}
	fields := make([]string, 0, len(hints))
	kinds := make([]string, 0, len(hints))
	shapes := make([]string, 0, len(hints))
	blockKinds := make([]string, 0, len(hints))
	offendingBlockKinds := make([]string, 0, len(hints))
	seenFields := map[string]struct{}{}
	seenKinds := map[string]struct{}{}
	seenBlockKinds := map[string]struct{}{}
	seenOffendingBlockKinds := map[string]struct{}{}
	cardinalityRelations := map[preEmitBlockCardinalityRelation]struct{}{}
	diagramRelationFailurePairs := map[string]struct{}{}
	diagramRelationFailureIssues := map[string]struct{}{}
	relationRepairOrdinaryBlockIDs := map[string]struct{}{}
	diagramGroundedAnchorPatchJSON := ""
	diagramParticipantRepairDeltaJSON := ""
	var diagramRelationRepairDeltaJSONs []string
	for _, h := range hints {
		if field := strings.TrimSpace(h.Field); field != "" {
			if _, ok := seenFields[field]; !ok {
				seenFields[field] = struct{}{}
				fields = append(fields, field)
			}
		}
		if h.Kind != "" {
			kind := string(h.Kind)
			if _, ok := seenKinds[kind]; !ok {
				seenKinds[kind] = struct{}{}
				kinds = append(kinds, kind)
			}
		}
		if shape := strings.TrimSpace(h.ExpectedShape); shape != "" && len(shapes) < 3 {
			shapes = append(shapes, shape)
		}
		for _, blockKind := range h.ExpectedBlockKinds {
			kind := strings.TrimSpace(string(blockKind))
			if kind == "" {
				continue
			}
			if _, ok := seenBlockKinds[kind]; ok {
				continue
			}
			seenBlockKinds[kind] = struct{}{}
			blockKinds = append(blockKinds, kind)
		}
		for _, blockKind := range h.OffendingBlockKinds {
			kind := strings.TrimSpace(string(blockKind))
			if kind == "" {
				continue
			}
			if _, ok := seenOffendingBlockKinds[kind]; ok {
				continue
			}
			seenOffendingBlockKinds[kind] = struct{}{}
			offendingBlockKinds = append(offendingBlockKinds, kind)
		}
		if h.BlockCardinalityRelation != "" {
			cardinalityRelations[h.BlockCardinalityRelation] = struct{}{}
		}
		for _, pair := range h.DiagramRelationFailurePairs {
			if pair = strings.TrimSpace(pair); pair != "" {
				diagramRelationFailurePairs[pair] = struct{}{}
			}
		}
		for _, issue := range h.DiagramRelationFailureIssues {
			if issue = strings.TrimSpace(issue); issue != "" {
				diagramRelationFailureIssues[issue] = struct{}{}
			}
		}
		for _, raw := range h.RelationRepairOrdinaryBlockIDs {
			if id := strings.TrimSpace(raw); id != "" {
				relationRepairOrdinaryBlockIDs[id] = struct{}{}
			}
		}
		if diagramGroundedAnchorPatchJSON == "" {
			diagramGroundedAnchorPatchJSON = strings.TrimSpace(h.DiagramGroundedAnchorPatchJSON)
		}
		if diagramParticipantRepairDeltaJSON == "" {
			diagramParticipantRepairDeltaJSON = strings.TrimSpace(h.DiagramParticipantRepairDeltaJSON)
		}
		if raw := strings.TrimSpace(h.DiagramRelationRepairDeltaJSON); raw != "" {
			diagramRelationRepairDeltaJSONs = append(diagramRelationRepairDeltaJSONs, raw)
		}
	}
	diagramRelationRepairDeltaJSON := types.MergeAnswerDiagramRelationRepairDeltaJSON(
		diagramRelationRepairDeltaJSONs,
	)
	meta := map[string]string{
		"hint_count": strconv.Itoa(len(hints)),
	}
	if diagramGroundedAnchorPatchJSON != "" {
		meta[types.ToolRepairMetaDiagramGroundedAnchorPatchJSON] = diagramGroundedAnchorPatchJSON
	}
	if diagramParticipantRepairDeltaJSON != "" {
		meta[types.ToolRepairMetaDiagramParticipantRepairDeltaJSON] = diagramParticipantRepairDeltaJSON
	}
	if diagramRelationRepairDeltaJSON != "" {
		meta[types.ToolRepairMetaDiagramRelationRepairDeltaJSON] = diagramRelationRepairDeltaJSON
	}
	if len(relationRepairOrdinaryBlockIDs) > 0 &&
		len(relationRepairOrdinaryBlockIDs) <= types.AnswerDiagramRelationRepairOrdinaryValidationMaxEntries {
		ids := make([]string, 0, len(relationRepairOrdinaryBlockIDs))
		for id := range relationRepairOrdinaryBlockIDs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		if raw, err := json.Marshal(ids); err == nil {
			meta[types.ToolRepairMetaRelationRepairOrdinaryBlockIDsJSON] = string(raw)
		}
	}
	for _, h := range hints {
		if fp := strings.TrimSpace(h.SameCauseFingerprint); fp != "" {
			// XGAP-FIX ②: ferry the member-set missing-obligation
			// fingerprint to the evaluator-side F8-T4 breaker. First
			// producer wins (one member-set coverage hint per reject).
			meta[types.ToolRepairMetaMemberSetMissingFingerprint] = fp
			break
		}
	}
	if len(kinds) > 0 {
		meta["violation_kinds"] = strings.Join(kinds, ",")
	}
	if len(shapes) > 0 {
		meta["expected_shapes"] = strings.Join(shapes, " | ")
	}
	if len(blockKinds) > 0 {
		meta["expected_block_kinds"] = strings.Join(blockKinds, ",")
	}
	if len(offendingBlockKinds) > 0 {
		meta[types.ToolRepairMetaOffendingBlockKinds] = strings.Join(offendingBlockKinds, ",")
	}
	if len(cardinalityRelations) == 1 {
		for relation := range cardinalityRelations {
			meta[types.ToolRepairMetaBlockCardinalityRelation] = string(relation)
		}
	}
	if len(diagramRelationFailurePairs) > 0 {
		pairs := make([]string, 0, len(diagramRelationFailurePairs))
		for pair := range diagramRelationFailurePairs {
			pairs = append(pairs, pair)
		}
		sort.Strings(pairs)
		meta[types.ToolRepairMetaDiagramRelationFailurePairs] = strings.Join(pairs, ",")
	}
	if len(diagramRelationFailureIssues) > 0 {
		issues := make([]string, 0, len(diagramRelationFailureIssues))
		for issue := range diagramRelationFailureIssues {
			issues = append(issues, issue)
		}
		sort.Strings(issues)
		meta[types.ToolRepairMetaDiagramRelationFailureIssues] = strings.Join(issues, ",")
	}
	return &types.ToolRepair{
		Code:     "answer_doc_pre_emit_contract",
		Fields:   fields,
		Hint:     "Apply these typed answer-document schema corrections and re-emit the same tool call. Preserve existing answer facts and change only the listed fields or missing block carriers.",
		Metadata: meta,
	}
}

func formatEmitAdvisoryHints(hints []emitFixHint) string {
	if len(hints) == 0 {
		return ""
	}
	const maxHints = 4
	parts := make([]string, 0, min(len(hints), maxHints)+1)
	for i, h := range hints {
		if i >= maxHints {
			parts = append(parts, fmt.Sprintf("+%d more", len(hints)-maxHints))
			break
		}
		field := strings.TrimSpace(h.Field)
		if field == "" {
			field = "answer field"
		}
		action := strings.TrimSpace(h.ExpectedShape)
		if action == "" {
			parts = append(parts, field)
			continue
		}
		parts = append(parts, field+": "+action)
	}
	return strings.Join(parts, "; ")
}
