package types

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	writeContextPackMaxItems = 96
	writeContextPackTextLen  = 240
)

// WriteContextPriority is the stable priority lane for write workflow context.
// Lower-numbered priorities are rendered first by consumer views.
type WriteContextPriority string

const (
	WriteContextP0 WriteContextPriority = "p0"
	WriteContextP1 WriteContextPriority = "p1"
	WriteContextP2 WriteContextPriority = "p2"
	WriteContextP3 WriteContextPriority = "p3"
)

// WriteContextConsumer names the stage/controller that intends to consume a
// context item. Empty item Consumers means the item is visible to every view.
type WriteContextConsumer string

const (
	WriteConsumerController WriteContextConsumer = "controller"
	WriteConsumerPlanner    WriteContextConsumer = "planner"
	WriteConsumerVerifier   WriteContextConsumer = "verifier"
	WriteConsumerApproval   WriteContextConsumer = "approval"
)

// WriteContextItem is one prioritized, typed handoff fact. Text is advisory
// prompt material; hard gates must continue to read the underlying typed
// artifacts such as ChangePlan, ChangeReport, Approval, and EvidenceRef fields.
type WriteContextItem struct {
	ID                 string                       `json:"id,omitempty"`
	BatchID            string                       `json:"batch_id,omitempty"`
	SliceID            string                       `json:"slice_id,omitempty"`
	Priority           WriteContextPriority         `json:"priority"`
	Kind               string                       `json:"kind"`
	Text               string                       `json:"text"`
	SourceStage        string                       `json:"source_stage,omitempty"`
	SourceID           string                       `json:"source_id,omitempty"`
	EvidenceRef        *WriteExplorationEvidenceRef `json:"evidence_ref,omitempty"`
	LocalizationAnchor *SourceLocalizationAnchor    `json:"localization_anchor,omitempty"`
	NavigationCoverage *RepoMapNavigationCoverage   `json:"navigation_coverage,omitempty"`
	Consumers          []WriteContextConsumer       `json:"consumers,omitempty"`
	Stale              bool                         `json:"stale,omitempty"`
	StaleReason        string                       `json:"stale_reason,omitempty"`
	ExpiresWithBatchID string                       `json:"expires_with_batch_id,omitempty"`
	ExpiresWithSliceID string                       `json:"expires_with_slice_id,omitempty"`
	CostUnits          int                          `json:"cost_units,omitempty"`
	Fingerprint        string                       `json:"fingerprint,omitempty"`
}

// WriteContextPack is the bounded handoff artifact shared across the write
// workflow. It keeps rich exploration / planning / verification signals
// persisted as typed items while allowing each consumer to render only its
// relevant Top-N view.
type WriteContextPack struct {
	PackID string `json:"pack_id,omitempty"`
	// ArtifactID locates a persisted content revision. It is not the logical
	// pack identity, a source proof, or an authorization to reuse old results.
	ArtifactID  string             `json:"artifact_id,omitempty"`
	BatchID     string             `json:"batch_id,omitempty"`
	Goal        string             `json:"goal,omitempty"`
	SourceStage string             `json:"source_stage,omitempty"`
	Items       []WriteContextItem `json:"items,omitempty"`
}

// WriteContextView is the consumer-filtered Top-N projection of a pack.
type WriteContextView struct {
	Consumer     WriteContextConsumer `json:"consumer,omitempty"`
	Items        []WriteContextItem   `json:"items,omitempty"`
	TotalItems   int                  `json:"total_items,omitempty"`
	VisibleItems int                  `json:"visible_items,omitempty"`
	DroppedItems int                  `json:"dropped_items,omitempty"`
	CostUnits    int                  `json:"cost_units,omitempty"`
	BudgetUnits  int                  `json:"budget_units,omitempty"`
	Truncated    bool                 `json:"truncated,omitempty"`
}

func NormalizeWriteContextPack(in WriteContextPack) WriteContextPack {
	in.PackID = normalizeWriteContextIdentity(in.PackID)
	in.ArtifactID = normalizeWriteContextIdentity(in.ArtifactID)
	in.BatchID = normalizeWriteContextScopeID(in.BatchID)
	in.Goal = trimWriteContextText(in.Goal)
	in.SourceStage = normalizeWriteContextIdentity(in.SourceStage)
	seenIndex := map[string]int{}
	items := make([]WriteContextItem, 0, len(in.Items))
	for _, item := range in.Items {
		item = normalizeWriteContextItem(item)
		if item.BatchID == "" {
			item.BatchID = in.BatchID
		}
		item = normalizeWriteContextItemScopeExpiry(item)
		item.Fingerprint = writeContextItemFingerprint(item)
		if item.Text == "" && item.EvidenceRef == nil && item.LocalizationAnchor == nil && item.NavigationCoverage == nil {
			continue
		}
		key := writeContextItemKey(item)
		if idx, ok := seenIndex[key]; ok {
			items[idx] = mergeWriteContextDuplicateItem(items[idx], item)
			continue
		}
		seenIndex[key] = len(items)
		items = append(items, item)
	}
	if len(items) > writeContextPackMaxItems {
		items = writeContextBoundedPackItems(items, writeContextPackMaxItems)
	}
	in.Items = items
	return in
}

func MergeWriteContextPacks(batchID, goal string, packs ...WriteContextPack) WriteContextPack {
	out := WriteContextPack{
		PackID:  "merged",
		BatchID: normalizeWriteContextScopeID(batchID),
		Goal:    trimWriteContextText(goal),
	}
	rebasedPlanContracts := false
	latestPlanGeneration := ""
	for _, pack := range packs {
		pack = NormalizeWriteContextPack(pack)
		if generation := WriteContextPackPlanGeneration(pack); generation != "" {
			latestPlanGeneration = generation
		}
		for _, item := range pack.Items {
			if item.Kind == "behavior_contract_generation" && item.SourceStage == "plan" {
				rebasedPlanContracts = true
				break
			}
		}
		if rebasedPlanContracts {
			break
		}
	}
	for _, pack := range packs {
		pack = NormalizeWriteContextPack(pack)
		packPlanGeneration := WriteContextPackPlanGeneration(pack)
		if out.BatchID == "" {
			out.BatchID = pack.BatchID
		}
		if out.Goal == "" {
			out.Goal = pack.Goal
		}
		for _, item := range pack.Items {
			if latestPlanGeneration != "" && packPlanGeneration != "" && packPlanGeneration != latestPlanGeneration && item.SourceStage == "plan" {
				continue
			}
			// A typed verify-failure replan publishes the complete active
			// contract generation in its plan pack. Do not also show the
			// analyzer's older success/fallback projection: the explicit
			// contracts are carried by the active plan and its fallback rows
			// have been replaced. This is generation precedence, not prose
			// comparison.
			if rebasedPlanContracts && item.SourceStage == "write_analysis" {
				switch item.Kind {
				case "success_criterion", "behavior_contract", "behavior_transition_step":
					continue
				}
			}
			out.Items = append(out.Items, item)
		}
	}
	return NormalizeWriteContextPack(out)
}

// renderWriteBehaviorContractRetiredContext is the one wording of a retired
// contract id in a context pack (plan packs and the ledger projection).
func renderWriteBehaviorContractRetiredContext(tombstone WriteBehaviorContractTombstone) string {
	text := "id=" + strings.TrimSpace(tombstone.ID)
	if tombstone.Reason != "" {
		text += " reason=" + string(tombstone.Reason)
	}
	if len(tombstone.EvidenceRefs) > 0 {
		text += " evidence=" + strings.Join(tombstone.EvidenceRefs, ",")
	}
	if tombstone.PlanID != "" {
		text += " failed_plan_id=" + tombstone.PlanID
	}
	if tombstone.Attempt > 0 {
		text += " attempt=" + strconv.Itoa(tombstone.Attempt)
	}
	return text
}

// ProjectWriteContextPackBehaviorContractRetirement is the pack face of the
// contract-generation projection (§40.46 C1): every `behavior_contract` /
// `behavior_transition_step` item whose contract id is tombstoned — from any
// source stage, on any round — is replaced by one `behavior_contract_retired`
// item carrying the typed reason and evidence, unless the pack already
// carries a retired item for that id (a rebased plan pack). With no
// tombstones the pack is returned unchanged.
func ProjectWriteContextPackBehaviorContractRetirement(in WriteContextPack, tombstones []WriteBehaviorContractTombstone) WriteContextPack {
	if len(tombstones) == 0 || len(in.Items) == 0 {
		return in
	}
	retired := map[string]WriteBehaviorContractTombstone{}
	for _, tombstone := range tombstones {
		if id := strings.TrimSpace(tombstone.ID); id != "" {
			if _, ok := retired[id]; !ok {
				retired[id] = tombstone
			}
		}
	}
	alreadyRendered := map[string]bool{}
	for _, item := range in.Items {
		if item.Kind == "behavior_contract_retired" {
			alreadyRendered[strings.TrimSpace(item.SourceID)] = true
		}
	}
	changed := false
	items := make([]WriteContextItem, 0, len(in.Items))
	for _, item := range in.Items {
		switch item.Kind {
		case "behavior_contract", "behavior_transition_step":
		default:
			items = append(items, item)
			continue
		}
		id := strings.TrimSpace(item.SourceID)
		tombstone, ok := retired[id]
		if !ok {
			items = append(items, item)
			continue
		}
		changed = true
		if alreadyRendered[id] {
			continue
		}
		alreadyRendered[id] = true
		retiredItem := writeContextItem("behavior_contract_retired", WriteContextP1, renderWriteBehaviorContractRetiredContext(tombstone), item.SourceStage,
			WriteConsumerController, WriteConsumerPlanner)
		retiredItem.SourceID = id
		retiredItem.BatchID = item.BatchID
		retiredItem.SliceID = item.SliceID
		retiredItem.ID = writeContextStableID("behavior_contract_retired", item.SourceStage, id, string(tombstone.Reason))
		items = append(items, retiredItem)
	}
	if !changed {
		return in
	}
	in.Items = items
	return NormalizeWriteContextPack(in)
}

// WriteContextPackPlanGeneration returns the exact plan generation carried by
// a plan or merged context pack. It never infers identity from goal/summary
// text. When a legacy merged pack somehow contains multiple generation rows,
// the last normalized row wins, matching append-order merge precedence.
func WriteContextPackPlanGeneration(in WriteContextPack) string {
	in = NormalizeWriteContextPack(in)
	generation := ""
	for _, item := range in.Items {
		if item.Kind == "plan_generation" && item.SourceStage == "plan" {
			if id := strings.TrimSpace(item.SourceID); id != "" {
				generation = id
			}
		}
	}
	return generation
}

func (p WriteContextPack) View(consumer WriteContextConsumer, limit int) WriteContextView {
	return p.ViewForScope(consumer, limit, "", "")
}

func (p WriteContextPack) ViewForScope(consumer WriteContextConsumer, limit int, batchID, sliceID string) WriteContextView {
	return p.ViewForScopeWithBudget(consumer, limit, batchID, sliceID, 0)
}

func (p WriteContextPack) ViewForScopeWithBudget(consumer WriteContextConsumer, limit int, batchID, sliceID string, costBudget int) WriteContextView {
	p = NormalizeWriteContextPack(p)
	batchID = normalizeWriteContextScopeID(batchID)
	sliceID = normalizeWriteContextScopeID(sliceID)
	items := make([]WriteContextItem, 0, len(p.Items))
	for _, item := range p.Items {
		if writeContextItemVisibleTo(item, consumer) && writeContextItemVisibleInScope(item, batchID, sliceID) {
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		ri := writeContextViewRank(items[i], consumer)
		rj := writeContextViewRank(items[j], consumer)
		if ri != rj {
			return ri < rj
		}
		return writeContextPriorityRank(items[i].Priority) < writeContextPriorityRank(items[j].Priority)
	})
	visibleCount := len(items)
	if costBudget > 0 && len(items) > 0 {
		items = writeContextBudgetedViewItems(items, consumer, costBudget)
	}
	if limit > 0 && len(items) > limit {
		items = writeContextLimitedViewItems(items, consumer, limit)
	}
	items = cloneWriteContextItems(items)
	dropped := visibleCount - len(items)
	if dropped < 0 {
		dropped = 0
	}
	return WriteContextView{
		Consumer:     consumer,
		Items:        items,
		TotalItems:   len(p.Items),
		VisibleItems: visibleCount,
		DroppedItems: dropped,
		CostUnits:    writeContextItemsCostUnits(items),
		BudgetUnits:  maxInt(0, costBudget),
		Truncated:    dropped > 0,
	}
}

func (p WriteContextPack) ForScope(batchID, sliceID string) WriteContextPack {
	p = NormalizeWriteContextPack(p)
	batchID = normalizeWriteContextScopeID(batchID)
	sliceID = normalizeWriteContextScopeID(sliceID)
	out := WriteContextPack{
		PackID:      p.PackID,
		BatchID:     batchID,
		Goal:        p.Goal,
		SourceStage: p.SourceStage,
	}
	if out.BatchID == "" {
		out.BatchID = p.BatchID
	}
	for _, item := range p.Items {
		if writeContextItemVisibleInScope(item, batchID, sliceID) {
			out.Items = append(out.Items, item)
		}
	}
	return NormalizeWriteContextPack(out)
}

func (p WriteContextPack) WithScope(batchID, sliceID string) WriteContextPack {
	originalBatchID := normalizeWriteContextScopeID(p.BatchID)
	p = NormalizeWriteContextPack(p)
	batchID = normalizeWriteContextScopeID(batchID)
	sliceID = normalizeWriteContextScopeID(sliceID)
	if batchID != "" {
		p.BatchID = batchID
	}
	for i := range p.Items {
		if batchID != "" && (p.Items[i].BatchID == "" || p.Items[i].BatchID == originalBatchID) {
			p.Items[i].BatchID = batchID
		}
		if batchID != "" && (p.Items[i].ExpiresWithBatchID == "" || p.Items[i].ExpiresWithBatchID == originalBatchID) {
			p.Items[i].ExpiresWithBatchID = batchID
		}
		if sliceID != "" && p.Items[i].SliceID == "" {
			p.Items[i].SliceID = sliceID
		}
		if sliceID != "" && p.Items[i].ExpiresWithSliceID == "" {
			p.Items[i].ExpiresWithSliceID = sliceID
		}
	}
	return NormalizeWriteContextPack(p)
}

func WriteContextPackFromWriteAnalysisIR(ir *WriteAnalysisIR) WriteContextPack {
	if ir == nil {
		return WriteContextPack{}
	}
	goal := trimWriteContextText(ir.Request.Task.Summary)
	if goal == "" {
		goal = trimWriteContextText(ir.Request.RawRequest)
	}
	pack := WriteContextPack{
		PackID:      "write-analysis",
		BatchID:     "batch-1",
		Goal:        goal,
		SourceStage: "write_analysis",
	}
	for _, c := range ir.Request.Constraints {
		text := renderWriteConstraintContext(c)
		pack.Items = append(pack.Items, writeContextItem("constraint", WriteContextP0, text, "write_analysis",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier, WriteConsumerApproval))
	}
	if text := renderWriteRiskContext(ir.Request.Risk); text != "" {
		priority := WriteContextP1
		if ir.Request.Risk.Overall == RiskBandHigh || ir.Request.Risk.AffectsPublicAPI || ir.Request.Risk.ChangesPersistence || ir.Request.Risk.ChangesBuildSystem {
			priority = WriteContextP0
		}
		pack.Items = append(pack.Items, writeContextItem("risk_profile", priority, text, "write_analysis",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier, WriteConsumerApproval))
	}
	for _, path := range ir.Request.ScopeAnchors {
		pack.Items = append(pack.Items, writeContextItem("scope_anchor", WriteContextP1, path, "write_analysis",
			WriteConsumerController, WriteConsumerPlanner))
	}
	for _, outcome := range ir.Request.ExpectedOutcomes {
		pack.Items = append(pack.Items, writeContextItem("proposed_success_criterion", WriteContextP1, outcome, "write_analysis",
			WriteConsumerController, WriteConsumerPlanner))
	}
	for _, contract := range ir.Request.BehaviorContracts {
		text := renderWriteBehaviorContractContext(contract)
		if text == "" {
			continue
		}
		priority := WriteContextP1
		if IsHardRequiredWriteBehaviorContract(contract) {
			priority = WriteContextP0
		}
		consumers := []WriteContextConsumer{WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier}
		if IsPlanningOnlyWriteBehaviorContract(contract) {
			consumers = []WriteContextConsumer{WriteConsumerController, WriteConsumerPlanner}
		}
		item := writeContextItem("behavior_contract", priority, text, "write_analysis", consumers...)
		item.SourceID = contract.ID
		item.ID = writeContextStableID("behavior_contract", contract.ID, string(contract.Kind), contract.Subject, contract.Expected)
		if o := contract.CommandObservation; o != nil {
			item.ID = writeContextStableID(item.ID, o.SpecID(), o.Channel)
		}
		pack.Items = append(pack.Items, item)
		if contract.Transition != nil {
			for i, step := range contract.Transition.Steps {
				stepText := renderWriteBehaviorTransitionStepContext(contract.ID, i, step)
				if stepText == "" {
					continue
				}
				stepItem := writeContextItem("behavior_transition_step", WriteContextP1, stepText, "write_analysis",
					WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
				stepItem.SourceID = contract.ID
				stepItem.ID = writeContextStableID("behavior_transition_step", contract.ID, strconv.Itoa(i+1), string(step.Phase), step.Operation, step.Expected)
				pack.Items = append(pack.Items, stepItem)
			}
		}
	}
	for _, manifest := range ir.RepoFacts.Manifests {
		pack.Items = append(pack.Items, writeContextItem("manifest", WriteContextP2, manifest, "write_analysis",
			WriteConsumerPlanner, WriteConsumerVerifier))
	}
	if ir.RepoFacts.TestRunner != "" {
		pack.Items = append(pack.Items, writeContextItem("test_runner", WriteContextP2, ir.RepoFacts.TestRunner, "write_analysis",
			WriteConsumerPlanner, WriteConsumerVerifier))
	}
	for i, phase := range ir.PhaseProposal.Phases {
		for _, path := range phase.RoughTargetPaths {
			item := writeContextItem("phase_target", WriteContextP1, fmt.Sprintf("batch-%d: %s", i+1, path), "write_analysis",
				WriteConsumerController, WriteConsumerPlanner)
			item.SourceID = fmt.Sprintf("batch-%d", i+1)
			pack.Items = append(pack.Items, item)
		}
	}
	return NormalizeWriteContextPack(pack)
}

func WriteContextPackFromExplorationHandoff(h WriteExplorationHandoff) WriteContextPack {
	h = NormalizeWriteExplorationHandoff(h)
	pack := WriteContextPack{
		PackID:      "exploration-handoff",
		BatchID:     h.BatchID,
		Goal:        h.Goal,
		SourceStage: "explore",
	}
	for _, note := range h.RiskNotes {
		pack.Items = append(pack.Items, writeContextItem("risk_note", WriteContextP0, note, "explore",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier, WriteConsumerApproval))
	}
	for _, q := range h.ExplorationQuestions {
		pack.Items = append(pack.Items, writeContextItem("exploration_question", WriteContextP2, q, "explore",
			WriteConsumerController, WriteConsumerPlanner))
	}
	for _, file := range h.TargetFiles {
		pack.Items = append(pack.Items, writeContextItem("target_file", WriteContextP1, file, "explore",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
	}
	for _, symbol := range h.RelevantSymbols {
		pack.Items = append(pack.Items, writeContextItem("symbol", WriteContextP1, symbol, "explore",
			WriteConsumerController, WriteConsumerPlanner))
	}
	for _, invariant := range h.Invariants {
		pack.Items = append(pack.Items, writeContextItem("invariant", WriteContextP1, invariant, "explore",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
	}
	for _, ref := range h.EvidenceRefs {
		item := writeContextItem("evidence_ref", WriteContextP1, renderWriteEvidenceRefText(ref), "explore",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
		refCopy := normalizeWriteExplorationEvidenceRef(ref)
		item.EvidenceRef = &refCopy
		pack.Items = append(pack.Items, item)
	}
	if h.SourceLocalization != nil {
		review := CloneSourceLocalizationReview(*h.SourceLocalization)
		for _, anchor := range review.Anchors {
			anchor = normalizeSourceLocalizationAnchor(anchor)
			if anchor.Path == "" {
				continue
			}
			priority := WriteContextP2
			if sourceLocalizationAnchorSatisfiesPriorContext(anchor) {
				priority = WriteContextP1
			}
			text := renderSourceLocalizationAnchorContext(anchor)
			if text == "" {
				text = anchor.Path
			}
			item := writeContextItem("localization_anchor", priority, text, "explore",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
			item.SourceID = string(anchor.Strength)
			anchorCopy := anchor
			item.LocalizationAnchor = &anchorCopy
			if anchor.EvidenceRef != nil {
				refCopy := normalizeWriteExplorationEvidenceRef(*anchor.EvidenceRef)
				item.EvidenceRef = &refCopy
			}
			item.ID = writeContextStableID("localization_anchor", anchor.Path, string(anchor.Kind), string(anchor.Strength), anchor.OwnerSymbol, anchor.AnchorSymbol)
			pack.Items = append(pack.Items, item)
		}
	}
	for _, test := range h.TestSurface {
		pack.Items = append(pack.Items, writeContextItem("test_surface", WriteContextP2, test, "explore",
			WriteConsumerPlanner, WriteConsumerVerifier))
	}
	for _, unknown := range h.Unknowns {
		pack.Items = append(pack.Items, writeContextItem("unknown", WriteContextP2, unknown, "explore",
			WriteConsumerController, WriteConsumerPlanner))
	}
	for _, pattern := range h.ExistingPatterns {
		pack.Items = append(pack.Items, writeContextItem("pattern_hint", WriteContextP3, pattern, "explore",
			WriteConsumerPlanner))
	}
	graph := h.ConventionGraph
	if graph == nil {
		derived := ConventionGraphFromExplorationHandoff(h)
		graph = &derived
	}
	for _, node := range graph.Nodes {
		if text := renderConventionContext(node); text != "" {
			pack.Items = append(pack.Items, writeContextItem("convention", WriteContextP3, text, "explore",
				WriteConsumerPlanner, WriteConsumerVerifier))
		}
	}
	return NormalizeWriteContextPack(pack)
}

func WriteContextPackFromApprovalRecord(batchID, goal string, approval *WriteApprovalRecord) WriteContextPack {
	if approval == nil {
		return WriteContextPack{}
	}
	pack := WriteContextPack{
		PackID:      "approval",
		BatchID:     normalizeWriteContextScopeID(batchID),
		Goal:        trimWriteContextText(goal),
		SourceStage: "approval",
	}
	text := fmt.Sprintf("policy=%s risk=%s action=%s decision=%s reason=%s",
		approval.Policy, approval.RiskLevel, approval.Action, approval.UserDecision, approval.ReasonCode)
	pack.Items = append(pack.Items, writeContextItem("approval", WriteContextP0, text, "approval",
		WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier, WriteConsumerApproval))
	for _, reason := range approval.Reasons {
		detail := strings.TrimSpace(reason.Detail)
		if reason.Path != "" {
			detail = strings.TrimSpace(detail + " path=" + reason.Path)
		}
		if detail == "" {
			detail = reason.Code
		}
		pack.Items = append(pack.Items, writeContextItem("approval_reason", WriteContextP0, detail, "approval",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier, WriteConsumerApproval))
	}
	return NormalizeWriteContextPack(pack)
}

func WriteContextPackFromChangePlan(plan *ChangePlan) WriteContextPack {
	if plan == nil {
		return WriteContextPack{}
	}
	pack := WriteContextPack{
		PackID:      "change-plan",
		BatchID:     plan.ID,
		Goal:        plan.Summary,
		SourceStage: "plan",
	}
	if strings.TrimSpace(plan.ID) != "" {
		item := writeContextItem("plan_generation", WriteContextP1, "plan_id="+strings.TrimSpace(plan.ID), "plan",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
		item.SourceID = strings.TrimSpace(plan.ID)
		item.ID = writeContextStableID("plan_generation", plan.ID)
		pack.Items = append(pack.Items, item)
	}
	for _, path := range plan.TargetPaths {
		pack.Items = append(pack.Items, writeContextItem("target_file", WriteContextP1, path, "plan",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
	}
	if plan.Summary != "" {
		pack.Items = append(pack.Items, writeContextItem("plan_summary", WriteContextP2, plan.Summary, "plan",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
	}
	for _, test := range plan.AcceptanceTests {
		item := writeContextItem("acceptance_test", WriteContextP2, test, "plan",
			WriteConsumerPlanner, WriteConsumerVerifier)
		item.SourceID = strings.TrimSpace(plan.ID)
		item.ID = writeContextStableID("acceptance_test", plan.ID, test)
		pack.Items = append(pack.Items, item)
	}
	for _, observation := range ChangePlanVerificationProjectTestObservations(plan) {
		text := fmt.Sprintf("id=%s test_path=%s contract_refs=%s",
			strings.TrimSpace(observation.ID),
			strings.TrimSpace(observation.TestPath),
			strings.Join(dedupTrimWriteWorkflowRunStrings(observation.ContractRefs), ","))
		item := writeContextItem("project_test_observation", WriteContextP1, text, "plan",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
		item.SourceID = strings.TrimSpace(plan.ID)
		item.ID = writeContextStableID("project_test_observation", plan.ID, observation.ID, observation.TestPath)
		pack.Items = append(pack.Items, item)
	}
	rebasedFallbacks := plan.BehaviorContractGeneration == WriteBehaviorContractGenerationPlanAcceptanceRebase
	if rebasedFallbacks {
		// Ordinary plans already receive the analyzer contract pack. Republish
		// the complete set only for a typed replan generation, where it replaces
		// that older projection and therefore reduces rather than duplicates
		// model context.
		for _, contract := range plan.BehaviorContracts {
			text := renderWriteBehaviorContractContext(contract)
			if text == "" {
				continue
			}
			priority := WriteContextP1
			if IsHardRequiredWriteBehaviorContract(contract) {
				priority = WriteContextP0
			}
			item := writeContextItem("behavior_contract", priority, text, "plan",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
			item.SourceID = contract.ID
			item.ID = writeContextStableID("plan_behavior_contract", plan.ID, contract.ID, string(contract.Kind), contract.Subject, contract.Expected)
			if o := contract.CommandObservation; o != nil {
				item.ID = writeContextStableID(item.ID, o.SpecID(), o.Channel)
			}
			pack.Items = append(pack.Items, item)
			if contract.Transition != nil {
				for i, step := range contract.Transition.Steps {
					stepText := renderWriteBehaviorTransitionStepContext(contract.ID, i, step)
					if stepText == "" {
						continue
					}
					stepItem := writeContextItem("behavior_transition_step", WriteContextP1, stepText, "plan",
						WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
					stepItem.SourceID = contract.ID
					stepItem.ID = writeContextStableID("plan_behavior_transition_step", plan.ID, contract.ID, strconv.Itoa(i+1), string(step.Phase), step.Operation, step.Expected)
					pack.Items = append(pack.Items, stepItem)
				}
			}
		}
		item := writeContextItem("behavior_contract_generation", WriteContextP1,
			"plan_id="+strings.TrimSpace(plan.ID)+" source="+WriteBehaviorContractSourcePlanAcceptanceFallback+" supersedes_stage=write_analysis",
			"plan", WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
		item.SourceID = strings.TrimSpace(plan.ID)
		item.ID = writeContextStableID("behavior_contract_generation", plan.ID, WriteBehaviorContractSourcePlanAcceptanceFallback)
		pack.Items = append(pack.Items, item)
		// §40.23 item 3: every retired id travels with its typed reason and
		// evidence ids so the controller/planner see WHY it is closed.
		for _, tombstone := range ResolveChangePlanBehaviorContractIDs(plan).Tombstones {
			retiredItem := writeContextItem("behavior_contract_retired", WriteContextP1, renderWriteBehaviorContractRetiredContext(tombstone), "plan",
				WriteConsumerController, WriteConsumerPlanner)
			retiredItem.SourceID = tombstone.ID
			retiredItem.ID = writeContextStableID("behavior_contract_retired", plan.ID, tombstone.ID, string(tombstone.Reason))
			pack.Items = append(pack.Items, retiredItem)
		}
	}
	for _, reason := range plan.UnvalidatedReasons {
		pack.Items = append(pack.Items, writeContextItem("unvalidated_reason", WriteContextP2, reason, "plan",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
	}
	if SourceLocalizationReviewHasSignal(plan.LocalizationReview) {
		review := CloneSourceLocalizationReview(*plan.LocalizationReview)
		if text := renderSourceLocalizationReviewContext(&review); text != "" {
			priority := WriteContextP2
			if review.Status == SourceLocalizationMissing {
				priority = WriteContextP1
			}
			item := writeContextItem("source_localization_review", priority, text, "plan_localization",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
			item.SourceID = review.PlanID
			item.ID = writeContextStableID("source_localization_review", review.PlanID, string(review.Status), strings.Join(review.MissingPaths, ","))
			pack.Items = append(pack.Items, item)
		}
		for _, p := range review.MissingPaths {
			item := writeContextItem("source_localization_missing_path", WriteContextP1, p, "plan_localization",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
			item.SourceID = review.PlanID
			item.ID = writeContextStableID("source_localization_missing_path", review.PlanID, p)
			pack.Items = append(pack.Items, item)
		}
		for _, anchor := range review.Anchors {
			anchor = normalizeSourceLocalizationAnchor(anchor)
			if !sourceLocalizationAnchorSatisfiesPriorContext(anchor) {
				continue
			}
			text := renderSourceLocalizationAnchorContext(anchor)
			if text == "" {
				continue
			}
			item := writeContextItem("localization_anchor", WriteContextP1, text, "plan_localization",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
			item.SourceID = review.PlanID
			anchorCopy := anchor
			item.LocalizationAnchor = &anchorCopy
			if anchor.EvidenceRef != nil {
				refCopy := normalizeWriteExplorationEvidenceRef(*anchor.EvidenceRef)
				item.EvidenceRef = &refCopy
			}
			item.ID = writeContextStableID("source_localization_anchor", review.PlanID, anchor.Path,
				string(anchor.Kind), string(anchor.Strength), anchor.OwnerSymbol, anchor.AnchorSymbol)
			pack.Items = append(pack.Items, item)
		}
	}
	if plan.PatchEffect != nil {
		for _, file := range plan.PatchEffect.Files {
			text := renderPatchEffectFileContext(plan.PatchEffect, file)
			if text == "" {
				continue
			}
			item := writeContextItem("patch_effect", WriteContextP2, text, "patch_effect",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
			item.SourceID = plan.PatchEffect.RecordID
			item.ID = writeContextStableID("patch_effect", plan.PatchEffect.RecordID, file.OldPath, file.Path, file.Status)
			pack.Items = append(pack.Items, item)
		}
	}
	if plan.PatchReview != nil {
		for _, finding := range plan.PatchReview.Findings {
			text := renderPatchReviewFindingContext(finding)
			if text == "" {
				continue
			}
			item := writeContextItem("patch_review_finding", WriteContextP2, text, "patch_review",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
			item.ID = writeContextStableID("patch_review_finding", plan.PatchReview.ReviewID, finding.Code, finding.Path, string(finding.Severity))
			item.SourceID = plan.PatchReview.ReviewID
			pack.Items = append(pack.Items, item)
			if evidenceText := renderPatchReviewFindingEvidenceContext(finding); evidenceText != "" {
				evidence := writeContextItem("patch_review_evidence", WriteContextP2, evidenceText, "patch_review",
					WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
				evidence.ID = writeContextStableID("patch_review_evidence", plan.PatchReview.ReviewID, finding.Code, finding.Path, finding.EvidenceRef)
				evidence.SourceID = plan.PatchReview.ReviewID
				pack.Items = append(pack.Items, evidence)
			}
		}
	}
	if plan.ImpactAnalysis != nil {
		analysis := NormalizeImpactAnalysisResult(*plan.ImpactAnalysis)
		for _, surface := range analysis.ChangedSurfaces {
			if text := renderImpactChangedSurfaceContext(surface); text != "" {
				item := writeContextItem("impact_changed_surface", WriteContextP1, text, "impact_analysis",
					WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
				item.ID = writeContextStableID("impact_changed_surface", analysis.ResultID, surface.ID)
				item.SourceID = analysis.ResultID
				pack.Items = append(pack.Items, item)
			}
		}
		for _, target := range analysis.VerificationTargets {
			if text := renderImpactVerificationTargetContext(target); text != "" {
				item := writeContextItem("impact_verification_target", WriteContextP2, text, "impact_analysis",
					WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
				item.ID = writeContextStableID("impact_verification_target", analysis.ResultID, target.ID)
				item.SourceID = analysis.ResultID
				pack.Items = append(pack.Items, item)
			}
		}
	}
	obligations := plan.ImpactObligations
	if obligations == nil && plan.ImpactAnalysis != nil {
		analysis := NormalizeImpactAnalysisResult(*plan.ImpactAnalysis)
		obligations = analysis.ObligationSet
	}
	if obligations == nil {
		derived := ImpactObligationSetFromChangePlan(plan)
		obligations = &derived
	}
	for _, ob := range obligations.Obligations {
		priority := WriteContextP2
		switch ob.Kind {
		case "changed_file", "dependency":
			priority = WriteContextP1
		}
		if text := renderImpactObligationContext(ob); text != "" {
			pack.Items = append(pack.Items, writeContextItem("impact_obligation", priority, text, "impact_obligation",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		}
	}
	if plan.PlanCritique != "" {
		pack.Items = append(pack.Items, writeContextItem("plan_critique", WriteContextP2, plan.PlanCritique, "plan_critic",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerApproval))
	}
	if plan.Approval != nil {
		pack = MergeWriteContextPacks(pack.BatchID, pack.Goal, pack, WriteContextPackFromApprovalRecord(plan.ID, plan.Summary, plan.Approval))
	}
	return NormalizeWriteContextPack(pack)
}

func renderPatchEffectFileContext(effect *PatchEffectRecord, file PatchEffectFile) string {
	if effect == nil {
		return ""
	}
	parts := []string{
		"record_id=" + effect.RecordID,
		"status=" + strings.TrimSpace(file.Status),
		"path=" + strings.TrimSpace(file.Path),
		fmt.Sprintf("added=%d", file.AddedLines),
		fmt.Sprintf("removed=%d", file.RemovedLines),
	}
	if file.OldPath != "" && file.OldPath != file.Path {
		parts = append(parts, "old_path="+file.OldPath)
	}
	if file.PathRole != "" {
		parts = append(parts, "role="+string(file.PathRole))
	}
	if file.Language != "" {
		parts = append(parts, "language="+file.Language)
	}
	if len(file.Hunks) > 0 {
		parts = append(parts, fmt.Sprintf("hunks=%d", len(file.Hunks)))
	}
	if effect.DiffFingerprint != "" {
		fp := effect.DiffFingerprint
		if len(fp) > 12 {
			fp = fp[:12]
		}
		parts = append(parts, "fingerprint="+fp)
	}
	return strings.Join(parts, " ")
}

func renderPatchReviewFindingContext(finding PatchReviewFinding) string {
	finding.Code = strings.TrimSpace(finding.Code)
	finding.Path = strings.TrimSpace(finding.Path)
	if finding.Code == "" && finding.Path == "" {
		return ""
	}
	parts := []string{
		"severity=" + string(finding.Severity),
		"code=" + finding.Code,
	}
	if finding.Category != "" {
		parts = append(parts, "category="+string(finding.Category))
	}
	if finding.ImpactKind != "" {
		parts = append(parts, "impact_kind="+finding.ImpactKind)
	}
	if finding.Relation != "" {
		parts = append(parts, "relation="+finding.Relation)
	}
	if finding.Path != "" {
		parts = append(parts, "path="+finding.Path)
	}
	if finding.RelatedPath != "" {
		parts = append(parts, "related_path="+finding.RelatedPath)
	}
	if finding.SubjectSymbol != "" {
		parts = append(parts, "symbol="+finding.SubjectSymbol)
	}
	if finding.Strength != "" {
		parts = append(parts, "strength="+finding.Strength)
	}
	if finding.CoverageStatus != "" {
		parts = append(parts, "coverage_status="+string(finding.CoverageStatus))
	}
	if finding.EvidenceRef != "" {
		parts = append(parts, "evidence_ref="+finding.EvidenceRef)
	}
	return strings.Join(parts, " ")
}

func renderPatchReviewFindingEvidenceContext(finding PatchReviewFinding) string {
	finding.Code = strings.TrimSpace(finding.Code)
	finding.SourceStage = strings.TrimSpace(finding.SourceStage)
	finding.ContextSummary = strings.TrimSpace(finding.ContextSummary)
	finding.EvidenceRef = strings.TrimSpace(finding.EvidenceRef)
	if finding.SourceStage == "" && finding.ContextSummary == "" && finding.EvidenceRef == "" && finding.LineStart <= 0 && finding.LineEnd <= 0 {
		return ""
	}
	parts := []string{}
	if finding.Code != "" {
		parts = append(parts, "code="+finding.Code)
	}
	if finding.SourceStage != "" {
		parts = append(parts, "source_stage="+finding.SourceStage)
	}
	if finding.Path != "" {
		parts = append(parts, "path="+strings.TrimSpace(finding.Path))
	}
	if finding.LineStart > 0 {
		parts = append(parts, fmt.Sprintf("line_start=%d", finding.LineStart))
	}
	if finding.LineEnd > 0 {
		parts = append(parts, fmt.Sprintf("line_end=%d", finding.LineEnd))
	}
	if finding.ContextSummary != "" {
		parts = append(parts, "context_summary="+compactWriteContextValue(finding.ContextSummary, 128))
	}
	if finding.EvidenceRef != "" {
		parts = append(parts, "evidence_ref="+finding.EvidenceRef)
	}
	return strings.Join(parts, " ")
}

func renderImpactObligationContext(ob ImpactObligation) string {
	ob = impactObligation(ob)
	parts := []string{
		"id=" + ob.ID,
		"kind=" + ob.Kind,
		"obligation=" + ob.Obligation,
	}
	if ob.Relation != "" {
		parts = append(parts, "relation="+ob.Relation)
	}
	if ob.SubjectPath != "" {
		parts = append(parts, "path="+ob.SubjectPath)
	}
	if ob.RelatedPath != "" {
		parts = append(parts, "related_path="+ob.RelatedPath)
	}
	if ob.SubjectSymbol != "" {
		parts = append(parts, "symbol="+ob.SubjectSymbol)
	}
	if ob.ContractRef != "" {
		parts = append(parts, "contract_ref="+ob.ContractRef)
	}
	if ob.VerificationProbe != "" {
		parts = append(parts, "probe="+ob.VerificationProbe)
	}
	if ob.SliceID != "" {
		parts = append(parts, "slice="+ob.SliceID)
	}
	if ob.Source != "" {
		parts = append(parts, "source="+ob.Source)
	}
	if ob.Strength != "" {
		parts = append(parts, "strength="+string(ob.Strength))
	}
	return strings.Join(parts, " ")
}

func renderImpactChangedSurfaceContext(surface ImpactChangedSurface) string {
	surface = impactChangedSurface(surface)
	if surface.Kind == "" {
		return ""
	}
	parts := []string{
		"id=" + surface.ID,
		"kind=" + surface.Kind,
	}
	if surface.Path != "" {
		parts = append(parts, "path="+surface.Path)
	}
	if surface.Role != "" {
		parts = append(parts, "role="+surface.Role)
	}
	if surface.Symbol != "" {
		parts = append(parts, "symbol="+surface.Symbol)
	}
	if surface.LineStart > 0 {
		parts = append(parts, fmt.Sprintf("line_start=%d", surface.LineStart))
	}
	if surface.LineEnd > 0 {
		parts = append(parts, fmt.Sprintf("line_end=%d", surface.LineEnd))
	}
	if surface.Strength != "" {
		parts = append(parts, "strength="+surface.Strength)
	}
	if surface.EvidenceRef != "" {
		parts = append(parts, "evidence_ref="+surface.EvidenceRef)
	}
	return strings.Join(parts, " ")
}

func renderImpactVerificationTargetContext(target ImpactVerificationTarget) string {
	target = impactVerificationTarget(target)
	if target.Kind == "" {
		return ""
	}
	parts := []string{
		"id=" + target.ID,
		"kind=" + target.Kind,
	}
	if target.Path != "" {
		parts = append(parts, "path="+target.Path)
	}
	if target.RelatedPath != "" {
		parts = append(parts, "related_path="+target.RelatedPath)
	}
	if target.Symbol != "" {
		parts = append(parts, "symbol="+target.Symbol)
	}
	if target.ContractRef != "" {
		parts = append(parts, "contract_ref="+target.ContractRef)
	}
	if target.ProbeID != "" {
		parts = append(parts, "probe="+target.ProbeID)
	}
	if target.Priority > 0 {
		parts = append(parts, fmt.Sprintf("priority=%d", target.Priority))
	}
	if target.Strength != "" {
		parts = append(parts, "strength="+target.Strength)
	}
	if target.CoverageStatus != "" {
		parts = append(parts, "coverage_status="+target.CoverageStatus)
	}
	if target.EvidenceRef != "" {
		parts = append(parts, "evidence_ref="+target.EvidenceRef)
	}
	return strings.Join(parts, " ")
}

func renderConventionContext(node ConventionNode) string {
	node = normalizeConventionNode(node)
	parts := []string{
		"id=" + node.ID,
		"category=" + string(node.Category),
		"summary=" + node.Summary,
	}
	if node.Source != "" {
		loc := node.Source
		if node.LineStart > 0 {
			loc += fmt.Sprintf(":%d", node.LineStart)
		}
		parts = append(parts, "source="+loc)
	}
	if node.Subject != "" {
		parts = append(parts, "subject="+node.Subject)
	}
	if node.AnchorSymbol != "" {
		parts = append(parts, "anchor="+node.AnchorSymbol)
	}
	if node.EvidenceRefID != "" {
		parts = append(parts, "evidence_ref="+node.EvidenceRefID)
	}
	if node.Strength != "" {
		parts = append(parts, "strength="+node.Strength)
	}
	return strings.Join(parts, " ")
}

func WriteContextPackFromPlanContextCoverage(batchID, goal string, prior []WriteContextPack, plan *ChangePlan) WriteContextPack {
	if plan == nil {
		return WriteContextPack{}
	}
	contextPaths := writeContextCoveragePriorPaths(prior)
	planPaths := writeContextCoveragePlanPaths(plan)
	ownerGapPaths := WritePlanSourcePathsWithoutOwnerAnchor(prior, plan)
	requirements := LocalizationRequirementsFromWritePlanContext(batchID, "", WriteConsumerPlanner, prior, plan, 0)
	if len(contextPaths) == 0 && len(planPaths) == 0 {
		return WriteContextPack{}
	}
	planSet := map[string]struct{}{}
	for _, p := range planPaths {
		planSet[p] = struct{}{}
	}
	var covered []string
	var uncovered []string
	for _, p := range contextPaths {
		if _, ok := planSet[p]; ok {
			covered = append(covered, p)
		} else {
			uncovered = append(uncovered, p)
		}
	}
	ratio := 0.0
	if len(contextPaths) > 0 {
		ratio = float64(len(covered)) / float64(len(contextPaths))
	}
	pack := WriteContextPack{
		PackID:      "plan-context-coverage",
		BatchID:     normalizeWriteContextScopeID(batchID),
		Goal:        trimWriteContextText(goal),
		SourceStage: "plan_context",
	}
	text := fmt.Sprintf("covered=%d/%d ratio=%.4f context_paths=%s covered_paths=%s uncovered_paths=%s",
		len(covered), len(contextPaths), ratio,
		formatWriteContextCoveragePaths(contextPaths),
		formatWriteContextCoveragePaths(covered),
		formatWriteContextCoveragePaths(uncovered))
	if len(contextPaths) == 0 && len(planPaths) > 0 {
		text += " missing_source_paths=" + formatWriteContextCoveragePaths(planPaths)
	}
	pack.Items = append(pack.Items, writeContextItem("plan_context_coverage", WriteContextP2, text, "plan_context",
		WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
	for _, p := range uncovered {
		pack.Items = append(pack.Items, writeContextItem("plan_context_uncovered_path", WriteContextP2, p, "plan_context",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
	}
	if len(contextPaths) == 0 {
		for _, p := range planPaths {
			pack.Items = append(pack.Items, writeContextItem("plan_context_missing_source_path", WriteContextP2, p, "plan_context",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		}
	}
	if len(ownerGapPaths) > 0 {
		text += " owner_anchor_missing_paths=" + formatWriteContextCoveragePaths(ownerGapPaths)
		pack.Items = append(pack.Items, writeContextItem("plan_context_owner_depth", WriteContextP2, text, "plan_context",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		for _, p := range ownerGapPaths {
			pack.Items = append(pack.Items, writeContextItem("plan_context_owner_gap_path", WriteContextP1, p, "plan_context",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		}
	}
	for _, req := range requirements.Items {
		if req.Status != LocalizationRequirementOpen {
			continue
		}
		for _, row := range LocalizationRequirementEvidenceRows(LocalizationRequirementSet{Items: []LocalizationRequirement{req}}, 1) {
			item := writeContextItem("localization_requirement", WriteContextP1, row, "plan_context",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
			item.SourceID = req.ID
			item.ID = writeContextStableID("localization_requirement", req.ID, req.Path, req.ReasonCode)
			pack.Items = append(pack.Items, item)
		}
	}
	return NormalizeWriteContextPack(pack)
}

// WriteContextPackFromPlannerToolResults projects typed observations and
// structured tool handoff carriers gathered during a planner/replan dispatch
// into durable context. It consumes ToolResult.Observations and
// ToolHandoffCarrier only; tool summaries, model rationale, and user prose are
// intentionally ignored. A read_file observation records that current bytes
// were inspected, but remains observed/read-file depth rather than owner proof.
func WriteContextPackFromPlannerToolResults(batchID, goal string, results []ToolResult) WriteContextPack {
	if len(results) == 0 {
		return WriteContextPack{}
	}
	pack := WriteContextPack{
		PackID:      "planner-observations",
		BatchID:     normalizeWriteContextScopeID(batchID),
		Goal:        trimWriteContextText(goal),
		SourceStage: "planner_observation",
	}
	seen := map[string]struct{}{}
	for _, result := range results {
		result = AttachToolHandoffCarrier(result)
		if result.Handoff != nil {
			for _, item := range writeContextItemsFromToolHandoffCarrier(batchID, *result.Handoff) {
				key := writeContextItemKey(item)
				if _, exists := seen[key]; exists {
					continue
				}
				seen[key] = struct{}{}
				pack.Items = append(pack.Items, item)
			}
		}
		if !result.Success {
			continue
		}
		for _, obs := range result.Observations {
			anchor, ref, priority, ok := writePlannerObservationLocalizationAnchor(result, obs)
			if !ok {
				continue
			}
			key := sourceLocalizationAnchorKey(anchor)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			text := renderSourceLocalizationAnchorContext(anchor)
			if text == "" {
				text = anchor.Path
			}
			item := writeContextItem("localization_anchor", priority, text, "planner_observation",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier)
			item.SourceID = normalizeWriteContextIdentity(obs.ID)
			if item.SourceID == "" {
				item.SourceID = normalizeWriteContextIdentity(result.RawRef)
			}
			anchorCopy := anchor
			refCopy := ref
			item.LocalizationAnchor = &anchorCopy
			item.EvidenceRef = &refCopy
			item.ID = writeContextStableID("planner_observation_anchor", anchor.Path, string(anchor.Kind), string(anchor.Strength), anchor.OwnerSymbol, anchor.AnchorSymbol, ref.ID)
			pack.Items = append(pack.Items, item)
		}
	}
	return NormalizeWriteContextPack(pack)
}

func writeContextItemsFromToolHandoffCarrier(batchID string, carrier ToolHandoffCarrier) []WriteContextItem {
	carrier = NormalizeToolHandoffCarrier(carrier)
	if carrier.Empty() || ToolHandoffCarrierIsDocumentationOnly(carrier) {
		return nil
	}
	text := renderToolHandoffCarrierContext(carrier)
	if text == "" {
		return nil
	}
	priority := WriteContextP2
	kind := "tool_handoff"
	consumers := []WriteContextConsumer{WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier}
	if carrier.SupportedJSON != nil || carrier.PlanRepairPack != nil || carrier.Repair != nil {
		priority = WriteContextP1
		kind = "tool_json_repair"
		consumers = []WriteContextConsumer{WriteConsumerController, WriteConsumerPlanner}
	} else if carrier.Refinement != nil {
		priority = WriteContextP1
		kind = "tool_refinement"
		consumers = []WriteContextConsumer{WriteConsumerController, WriteConsumerPlanner}
	}
	item := writeContextItem(kind, priority, text, "planner_observation", consumers...)
	item.BatchID = normalizeWriteContextScopeID(batchID)
	item.SourceID = normalizeWriteContextIdentity(carrier.ToolName)
	item.ID = writeContextStableID(kind, carrier.ToolName, carrier.ReasonCode, carrier.RepairCode, strings.Join(toolHandoffContextJSONFields(carrier), ","), toolHandoffContextRefinementKey(carrier), strconv.Itoa(len(carrier.AcceptedEvidence)), strconv.Itoa(len(carrier.ObservationRefs)))
	return []WriteContextItem{item}
}

func renderToolHandoffCarrierContext(carrier ToolHandoffCarrier) string {
	parts := []string{}
	if carrier.ToolName != "" {
		parts = append(parts, "tool="+carrier.ToolName)
	}
	if carrier.ReasonCode != "" {
		parts = append(parts, "reason="+carrier.ReasonCode)
	}
	if carrier.RepairCode != "" {
		parts = append(parts, "repair="+carrier.RepairCode)
	}
	if carrier.SupportedJSON != nil {
		fields := toolHandoffContextJSONFields(carrier)
		if len(fields) > 0 {
			parts = append(parts, "json_fields="+strings.Join(fields, ","))
		}
		if len(carrier.SupportedJSON.AcceptedFieldPaths) > 0 {
			parts = append(parts, "accepted_json_fields="+strconv.Itoa(len(carrier.SupportedJSON.AcceptedFieldPaths)))
		}
		if len(carrier.SupportedJSON.AcceptedEnums) > 0 {
			parts = append(parts, "enum_fields="+strconv.Itoa(len(carrier.SupportedJSON.AcceptedEnums)))
		}
	}
	if carrier.Refinement != nil {
		refinement := NormalizeToolRefinementHint(*carrier.Refinement)
		if refinement.ResultTruncated {
			parts = append(parts, "result_truncated=true")
		}
		if refinement.CandidateBudgetTruncated {
			parts = append(parts, "candidate_budget_truncated=true")
		}
		if refinement.UniverseExcludedReason != "" {
			parts = append(parts, "universe_excluded_reason="+refinement.UniverseExcludedReason)
		}
		if len(refinement.ExcludedRoots) > 0 {
			parts = append(parts, "excluded_roots="+strconv.Itoa(len(refinement.ExcludedRoots)))
		}
		if refinement.PreferredNextTool != "" {
			parts = append(parts, "preferred_next_tool="+refinement.PreferredNextTool)
		}
		if len(refinement.PreferredParams) > 0 {
			parts = append(parts, "preferred_params="+strconv.Itoa(len(refinement.PreferredParams)))
		}
		if len(refinement.RequiredFields) > 0 {
			parts = append(parts, "required_fields="+strings.Join(refinement.RequiredFields, ","))
		}
		if len(refinement.SkippedLargeCandidates) > 0 {
			parts = append(parts, "skipped_large_candidates="+strconv.Itoa(len(refinement.SkippedLargeCandidates)))
		}
		if refinement.NextCursor != "" {
			parts = append(parts, "next_cursor=true")
		}
	}
	if len(carrier.AcceptedEvidence) > 0 {
		parts = append(parts, "accepted_evidence="+strconv.Itoa(len(carrier.AcceptedEvidence)))
	}
	if len(carrier.ObservationRefs) > 0 {
		parts = append(parts, "observation_refs="+strconv.Itoa(len(carrier.ObservationRefs)))
	}
	return trimWriteContextText(strings.Join(parts, " "))
}

func toolHandoffContextJSONFields(carrier ToolHandoffCarrier) []string {
	if carrier.SupportedJSON == nil {
		return nil
	}
	fields := append([]string(nil), carrier.SupportedJSON.FailingFieldPaths...)
	if len(fields) == 0 {
		fields = append(fields, carrier.SupportedJSON.AcceptedFieldPaths...)
	}
	if len(fields) > 6 {
		fields = fields[:6]
	}
	return fields
}

func toolHandoffContextRefinementKey(carrier ToolHandoffCarrier) string {
	if carrier.Refinement == nil {
		return ""
	}
	refinement := NormalizeToolRefinementHint(*carrier.Refinement)
	parts := []string{
		refinement.ReasonCode,
		refinement.PreferredNextTool,
		refinement.UniverseExcludedReason,
		strconv.FormatBool(refinement.ResultTruncated),
		strconv.FormatBool(refinement.CandidateBudgetTruncated),
		strconv.Itoa(len(refinement.SkippedLargeCandidates)),
		strconv.Itoa(len(refinement.ExcludedRoots)),
		strconv.Itoa(len(refinement.PreferredParams)),
		strings.Join(refinement.RequiredFields, ","),
	}
	return strings.Join(parts, ":")
}

func WriteContextPackFromRepoMapNavigationCoverage(batchID, goal string, coverage RepoMapNavigationCoverage) WriteContextPack {
	coverage = NormalizeRepoMapNavigationCoverage(coverage)
	if coverage.State == "" || coverage.State == RepoMapNavigationCoverageNotRequired {
		return WriteContextPack{}
	}
	text := renderRepoMapNavigationCoverageContext(coverage)
	if text == "" {
		return WriteContextPack{}
	}
	pack := WriteContextPack{
		PackID:      "repo-map-navigation-coverage",
		BatchID:     normalizeWriteContextScopeID(batchID),
		Goal:        trimWriteContextText(goal),
		SourceStage: "planner_observation",
		Items: []WriteContextItem{
			writeContextItem("repo_map_navigation_coverage", WriteContextP1, text, "planner_observation",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier),
		},
	}
	item := &pack.Items[0]
	item.SourceID = normalizeWriteContextIdentity(coverage.ReasonCode)
	item.ID = writeContextStableID("repo_map_navigation_coverage", string(coverage.State), strings.Join(repoMapNavigationRoutesToStrings(coverage.MissingRoutes), ","), strings.Join(repoMapNavigationRoutesToStrings(coverage.CoveredRoutes), ","))
	coverageCopy := coverage
	item.NavigationCoverage = &coverageCopy
	if ref := firstNonEmptyString(coverage.EvidenceRefs...); ref != "" {
		item.EvidenceRef = &WriteExplorationEvidenceRef{
			ID:      ref,
			Kind:    "repo_map_navigation",
			Source:  strings.Join(repoMapNavigationRoutesToStrings(coverage.ObservedRoutes), ","),
			Subject: "navigation",
			Summary: trimWriteContextText(coverage.ReasonCode),
		}
	}
	return NormalizeWriteContextPack(pack)
}

func RepoMapNavigationCoverageFromWriteContextPacks(packs []WriteContextPack, consumer WriteContextConsumer, batchID, sliceID string) RepoMapNavigationCoverage {
	var values []RepoMapNavigationCoverage
	for _, pack := range packs {
		pack = NormalizeWriteContextPack(pack)
		view := pack.ViewForScope(consumer, 0, batchID, sliceID)
		for _, item := range view.Items {
			if item.NavigationCoverage == nil {
				continue
			}
			values = append(values, *item.NavigationCoverage)
		}
	}
	if len(values) == 0 {
		return RepoMapNavigationCoverage{}
	}
	return MergeRepoMapNavigationCoverage(values...)
}

func writePlannerObservationLocalizationAnchor(result ToolResult, obs ObservationRecord) (SourceLocalizationAnchor, WriteExplorationEvidenceRef, WriteContextPriority, bool) {
	if obs.Origin != AnswerEvidenceOriginCurrentSource || obs.SourceRef.Kind != ObservationSourceCurrentSource {
		return SourceLocalizationAnchor{}, WriteExplorationEvidenceRef{}, "", false
	}
	p := sourceLocalizationPath(obs.SourceRef.Path)
	if p == "" {
		return SourceLocalizationAnchor{}, WriteExplorationEvidenceRef{}, "", false
	}
	role := ClassifySourcePathRole(p)
	ownerSymbol := sourceLocalizationOwnerSymbolFromSourceSubject(p, obs.Subject)
	if ownerSymbol == "" && sourceLocalizationLooksOwnerSymbol(obs.Subject) {
		ownerSymbol = trimSourceLocalizationText(obs.Subject)
	}
	anchorSymbol := trimSourceLocalizationText(obs.Object)
	kind := SourceLocalizationAnchorEvidence
	strength := SourceLocalizationAnchorSupporting
	reason := "planner_current_source_observation"
	priority := WriteContextP1
	if CanonicalToolName(result.ToolName) == "read_file" || strings.TrimSpace(obs.Producer) == "read_file" {
		kind = SourceLocalizationAnchorReadFile
		strength = SourceLocalizationAnchorObserved
		reason = "planner_read_file_observed"
		priority = WriteContextP2
	}
	if ownerSymbol != "" && obs.GroundingStatus == GroundingGrounded {
		kind = SourceLocalizationAnchorGroundedEvidence
		strength = SourceLocalizationAnchorOwner
		reason = "planner_observation_owner"
		priority = WriteContextP1
	}
	ref := WriteExplorationEvidenceRef{
		ID:           normalizeWriteContextIdentity(obs.ID),
		Kind:         string(obs.EvidenceKind),
		Source:       p,
		LineStart:    obs.Span.LineStart,
		LineEnd:      obs.Span.LineEnd,
		Subject:      trimWriteContextText(obs.Subject),
		OwnerSymbol:  ownerSymbol,
		AnchorSymbol: anchorSymbol,
		Summary:      trimWriteContextText(obs.Summary),
	}
	if ref.ID == "" {
		ref.ID = writeContextStableID("planner_observation_ref", p, string(kind), strconv.Itoa(ref.LineStart), strconv.Itoa(ref.LineEnd), ownerSymbol, anchorSymbol)
	}
	if ref.Kind == "" {
		ref.Kind = "observation"
	}
	anchor := SourceLocalizationAnchor{
		Path:         p,
		Role:         role,
		SourceStage:  "planner_observation",
		Kind:         kind,
		Strength:     strength,
		EvidenceRef:  &ref,
		Subject:      ref.Subject,
		OwnerSymbol:  ownerSymbol,
		AnchorSymbol: anchorSymbol,
		ReasonCode:   reason,
	}
	anchor = normalizeSourceLocalizationAnchor(anchor)
	if anchor.Path == "" {
		return SourceLocalizationAnchor{}, WriteExplorationEvidenceRef{}, "", false
	}
	return anchor, normalizeWriteExplorationEvidenceRef(ref), priority, true
}

func renderRepoMapNavigationCoverageContext(coverage RepoMapNavigationCoverage) string {
	parts := []string{
		"state=" + string(coverage.State),
		"reason=" + trimWriteContextText(coverage.ReasonCode),
	}
	if required := repoMapNavigationRoutesToStrings(coverage.RequiredRoutes); len(required) > 0 {
		parts = append(parts, "required="+strings.Join(required, ","))
	}
	if covered := repoMapNavigationRoutesToStrings(coverage.CoveredRoutes); len(covered) > 0 {
		parts = append(parts, "covered="+strings.Join(covered, ","))
	}
	if missing := repoMapNavigationRoutesToStrings(coverage.MissingRoutes); len(missing) > 0 {
		parts = append(parts, "missing="+strings.Join(missing, ","))
	}
	if observed := repoMapNavigationRoutesToStrings(coverage.ObservedRoutes); len(observed) > 0 {
		parts = append(parts, "observed="+strings.Join(observed, ","))
	}
	return strings.Join(parts, " ")
}

func repoMapNavigationRoutesToStrings(routes []RepoMapNavigationRoute) []string {
	var out []string
	for _, route := range normalizeRepoMapNavigationRoutes(routes) {
		out = append(out, string(route))
	}
	return out
}

// WritePlanSourcePathsOutsidePriorContext returns production/source-like plan
// paths that are not covered by earlier P0/P1 localization context. Empty prior
// context intentionally returns nil: without any localization evidence there is
// nothing precise enough to route on.
func WritePlanSourcePathsOutsidePriorContext(prior []WriteContextPack, plan *ChangePlan) []string {
	contextPaths, hasTypedLocalizationAnchors := writeContextCoveragePriorPathsWithAnchorSignal(prior)
	planPaths := writeContextCoveragePlanPaths(plan)
	if len(contextPaths) == 0 && !hasTypedLocalizationAnchors {
		return nil
	}
	var out []string
	for _, p := range planPaths {
		if writeContextCoveragePathCoveredByContext(p, contextPaths) {
			continue
		}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// WritePlanSourcePathsWithoutOwnerAnchor returns production source paths whose
// file path is present in prior context but whose prior context has no typed
// owner/evidence localization anchor. A broad scope path is useful context, but
// it is not equivalent to owner-localized evidence for planning. The result is
// soft guidance for one bounded replan/explore cycle and final-report risk; it
// is not an apply gate.
func WritePlanSourcePathsWithoutOwnerAnchor(prior []WriteContextPack, plan *ChangePlan) []string {
	contextPaths := writeContextCoveragePriorPaths(prior)
	planPaths := writeContextCoveragePlanPaths(plan)
	if len(contextPaths) == 0 || len(planPaths) == 0 {
		return nil
	}
	ownerPaths := writeContextCoveragePriorOwnerAnchorPaths(prior)
	var out []string
	for _, p := range planPaths {
		if !writeContextCoveragePathCoveredByContext(p, contextPaths) {
			continue
		}
		if writeContextCoveragePathCoveredByContext(p, ownerPaths) {
			continue
		}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func WriteContextPackFromChangeReport(report *ChangeReport) WriteContextPack {
	if report == nil {
		return WriteContextPack{}
	}
	pack := WriteContextPack{
		PackID:      "change-report",
		BatchID:     report.PlanID,
		SourceStage: "verify",
	}
	if !report.Passed {
		kind := "verify_failure"
		if report.BuildFailed {
			kind = "build_failure"
		}
		pack.Items = append(pack.Items, writeContextItem(kind, WriteContextP2, report.FailureSummary, "verify",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		pack.Items[len(pack.Items)-1].ID = writeVerifyFailureContextID(report, kind)
		if report.FailureSummaryBlobRef != "" {
			pack.Items = append(pack.Items, writeContextItem("failure_summary_blob_ref", WriteContextP2, report.FailureSummaryBlobRef, "verify",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
			pack.Items[len(pack.Items)-1].ID = writeContextStableID("failure_summary_blob_ref", report.PlanID, report.FailureSummaryBlobRef)
		}
		if report.FailureReasonCode != "" {
			pack.Items = append(pack.Items, writeContextItem("failure_reason_code", WriteContextP2, report.FailureReasonCode, "verify",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
			pack.Items[len(pack.Items)-1].ID = writeContextStableID("failure_reason_code", report.PlanID, report.FailureReasonCode)
		}
	}
	for _, diag := range report.VerificationDiagnostics {
		text := renderVerificationDiagnosticContext(diag)
		if text == "" {
			continue
		}
		pack.Items = append(pack.Items, writeContextItem("verification_diagnostic", WriteContextP2, text, "verify",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		pack.Items[len(pack.Items)-1].ID = writeVerificationDiagnosticContextID(diag)
	}
	pack.Items = append(pack.Items, verificationFailureObservationContextItems(report)...)
	pack.Items = append(pack.Items, verificationProbeExecutionObservationContextItems(report)...)
	for _, confidence := range EffectiveVerificationConfidence(nil, report) {
		text := renderVerificationConfidenceContext(confidence)
		if text == "" {
			continue
		}
		pack.Items = append(pack.Items, writeContextItem("verification_confidence", WriteContextP2, text, "verify",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		pack.Items[len(pack.Items)-1].ID = writeVerificationConfidenceContextID(confidence)
	}
	for _, result := range report.TestResults {
		if result.Passed {
			continue
		}
		if signal := ExtractTestFailureSignal(result, defaultFailureSignalMaxChars); renderTestFailureSignal(signal) != "" {
			pack.Items = append(pack.Items, writeContextItem("failure_signal", WriteContextP2, renderTestFailureSignal(signal), "verify",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
			pack.Items[len(pack.Items)-1].ID = writeFailureSignalContextID(signal)
		}
		text := result.AssertionID
		if text == "" {
			text = result.Suite
		}
		if result.FailureDetail != "" {
			text = strings.TrimSpace(text + " — " + result.FailureDetail)
		}
		pack.Items = append(pack.Items, writeContextItem("failed_test", WriteContextP2, text, "verify",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		pack.Items[len(pack.Items)-1].ID = writeFailedTestContextID(result)
		for _, buildErr := range result.BuildErrors {
			pack.Items = append(pack.Items, writeContextItem("build_error", WriteContextP2, renderBuildErrorContext(buildErr), "verify",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
			pack.Items[len(pack.Items)-1].ID = writeBuildErrorContextID(buildErr)
		}
	}
	for _, cmd := range report.ExecutedCommands {
		text := renderExecutedCommandContext(cmd)
		if text == "" {
			continue
		}
		pack.Items = append(pack.Items, writeContextItem("executed_command", WriteContextP2, text, "verify",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		pack.Items[len(pack.Items)-1].ID = writeExecutedCommandContextID(cmd)
	}
	if audit := report.WorktreeAudit; audit != nil {
		for _, effect := range audit.Effects {
			// Typed tokens first, the path last and fitted to the item
			// bound, so trimming never lands on a token (F-run-tests round
			// three, finding E).
			text := WriteContextWorktreeEffectText(effect)
			pack.Items = append(pack.Items, writeContextItem("verification_worktree_effect", WriteContextP1, text, "verify",
				WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
			pack.Items[len(pack.Items)-1].ID = writeContextStableID("verification_worktree_effect", report.PlanID, effect.Path, string(effect.Kind))
			// An unproven lockfile fixed point is its own P1 item so the
			// plain-words disclosure survives the per-item text bound.
			if disclosure := WriteContextLockfileFixedPointDisclosureText(effect.Path, effect.LockfileFixedPoint); disclosure != "" {
				pack.Items = append(pack.Items, writeContextItem("verification_lockfile_fixed_point", WriteContextP1, disclosure, "verify",
					WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
				pack.Items[len(pack.Items)-1].ID = writeContextStableID("verification_lockfile_fixed_point", report.PlanID, effect.Path, string(effect.LockfileFixedPoint))
			}
		}
		if audit.Status == VerificationWorktreeAuditUnavailable {
			pack.Items = append(pack.Items, writeContextItem("verification_worktree_audit_unavailable", WriteContextP1,
				"reason_code="+audit.ReasonCode, "verify", WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
			pack.Items[len(pack.Items)-1].ID = writeContextStableID("verification_worktree_audit_unavailable", report.PlanID, audit.ReasonCode)
		}
	}
	for _, assertion := range report.RegressionAssertions {
		pack.Items = append(pack.Items, writeContextItem("regression_assertion", WriteContextP2, assertion, "verify",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		pack.Items[len(pack.Items)-1].ID = writeContextStableID("regression_assertion", assertion)
	}
	for _, scope := range report.NoTestsInvocationLabels() {
		pack.Items = append(pack.Items, writeContextItem("no_tests_runner", WriteContextP2, scope+"; local observation only, other invocation results remain independent", "verify",
			WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier))
		pack.Items[len(pack.Items)-1].ID = writeContextStableID("no_tests_runner", scope)
	}
	return NormalizeWriteContextPack(pack)
}

func writeContextCoveragePriorPaths(packs []WriteContextPack) []string {
	paths, _ := writeContextCoveragePriorPathsWithAnchorSignal(packs)
	return paths
}

func writeContextCoveragePriorPathsWithAnchorSignal(packs []WriteContextPack) ([]string, bool) {
	seen := map[string]struct{}{}
	anchorSeen := map[string]struct{}{}
	scopeSeen := map[string]struct{}{}
	var legacy []string
	var anchorPaths []string
	var scopePaths []string
	hasTypedLocalizationAnchors := false
	addLegacy := func(raw string) {
		p := writeContextCoveragePath(raw)
		if p == "" || writeContextCoveragePathIsTest(p) {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		legacy = append(legacy, p)
	}
	addAnchor := func(anchor SourceLocalizationAnchor) {
		anchor = normalizeSourceLocalizationAnchor(anchor)
		if !sourceLocalizationAnchorSatisfiesPriorContext(anchor) {
			return
		}
		p := writeContextCoveragePath(anchor.Path)
		if p == "" || writeContextCoveragePathIsTest(p) {
			return
		}
		if _, ok := anchorSeen[p]; ok {
			return
		}
		anchorSeen[p] = struct{}{}
		anchorPaths = append(anchorPaths, p)
	}
	addScope := func(raw string) {
		p := writeContextCoveragePath(raw)
		if p == "" || writeContextCoveragePathIsTest(p) {
			return
		}
		if _, ok := scopeSeen[p]; ok {
			return
		}
		scopeSeen[p] = struct{}{}
		scopePaths = append(scopePaths, p)
	}
	for _, pack := range packs {
		pack = NormalizeWriteContextPack(pack)
		if pack.PackID == "change-plan" || pack.SourceStage == "plan" {
			continue
		}
		for _, item := range pack.Items {
			if item.Kind == "localization_anchor" {
				hasTypedLocalizationAnchors = true
				if (item.Priority == WriteContextP0 || item.Priority == WriteContextP1) && item.LocalizationAnchor != nil {
					addAnchor(*item.LocalizationAnchor)
				}
				continue
			}
			if item.SourceStage == "plan" || (item.Priority != WriteContextP0 && item.Priority != WriteContextP1) {
				continue
			}
			var p string
			switch item.Kind {
			case "scope_anchor":
				p = writeContextCoveragePath(item.Text)
				addScope(p)
			case "target_file":
				p = writeContextCoveragePath(item.Text)
			case "evidence_ref":
				if item.EvidenceRef != nil {
					p = writeContextCoveragePath(item.EvidenceRef.Source)
				}
			default:
				continue
			}
			addLegacy(p)
		}
	}
	if hasTypedLocalizationAnchors {
		outSeen := map[string]struct{}{}
		var out []string
		for _, p := range append(scopePaths, anchorPaths...) {
			if _, ok := outSeen[p]; ok {
				continue
			}
			outSeen[p] = struct{}{}
			out = append(out, p)
		}
		sort.Strings(out)
		return out, true
	}
	sort.Strings(legacy)
	return legacy, false
}

func writeContextCoveragePriorAnchors(packs []WriteContextPack) []SourceLocalizationAnchor {
	if len(packs) == 0 {
		return nil
	}
	var out []SourceLocalizationAnchor
	add := func(anchor SourceLocalizationAnchor) {
		anchor = normalizeSourceLocalizationAnchor(anchor)
		if !sourceLocalizationAnchorSatisfiesPriorContext(anchor) {
			return
		}
		p := writeContextCoveragePath(anchor.Path)
		if p == "" || writeContextCoveragePathIsTest(p) {
			return
		}
		anchor.Path = p
		out = append(out, anchor)
	}
	for _, pack := range packs {
		pack = NormalizeWriteContextPack(pack)
		if pack.PackID == "change-plan" || pack.SourceStage == "plan" {
			continue
		}
		for _, item := range pack.Items {
			if item.Kind == "localization_anchor" {
				if (item.Priority == WriteContextP0 || item.Priority == WriteContextP1) && item.LocalizationAnchor != nil {
					add(*item.LocalizationAnchor)
				}
				continue
			}
			if item.SourceStage == "plan" || (item.Priority != WriteContextP0 && item.Priority != WriteContextP1) {
				continue
			}
			if item.Kind != "scope_anchor" {
				continue
			}
			p := writeContextCoveragePath(item.Text)
			if p == "" || writeContextCoveragePathIsTest(p) {
				continue
			}
			stage := item.SourceStage
			if stage == "" {
				stage = pack.SourceStage
			}
			add(SourceLocalizationAnchor{
				Path:        p,
				Role:        ClassifySourcePathRole(p),
				SourceStage: stage,
				Kind:        SourceLocalizationAnchorScope,
				Strength:    SourceLocalizationAnchorSupporting,
				ReasonCode:  "scope_anchor_prior_context",
			})
		}
	}
	return normalizeSourceLocalizationAnchors(out)
}

func writeContextCoveragePriorOwnerAnchorPaths(packs []WriteContextPack) []string {
	if len(packs) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	add := func(anchor SourceLocalizationAnchor) {
		anchor = normalizeSourceLocalizationAnchor(anchor)
		if !sourceLocalizationAnchorHasOwnerDepth(anchor) {
			return
		}
		p := writeContextCoveragePath(anchor.Path)
		if p == "" || writeContextCoveragePathIsTest(p) {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	for _, pack := range packs {
		pack = NormalizeWriteContextPack(pack)
		if pack.PackID == "change-plan" || pack.SourceStage == "plan" {
			continue
		}
		for _, item := range pack.Items {
			if item.Kind != "localization_anchor" ||
				(item.Priority != WriteContextP0 && item.Priority != WriteContextP1) ||
				item.LocalizationAnchor == nil {
				continue
			}
			add(*item.LocalizationAnchor)
		}
	}
	sort.Strings(out)
	return out
}

func sourceLocalizationAnchorHasOwnerDepth(anchor SourceLocalizationAnchor) bool {
	return sourceLocalizationAnchorHasOwnerAuthority(anchor)
}

func sourceLocalizationAnchorHasOwnerAuthority(anchor SourceLocalizationAnchor) bool {
	anchor = normalizeSourceLocalizationAnchor(anchor)
	if anchor.Path == "" || SourcePathRoleIsAuxiliary(anchor.Role) || anchor.Kind == SourceLocalizationAnchorScope {
		return false
	}
	return anchor.Strength == SourceLocalizationAnchorOwner
}

func writeContextCoveragePriorAnchorsForPath(anchors []SourceLocalizationAnchor, planPath string) []SourceLocalizationAnchor {
	planPath = writeContextCoveragePath(planPath)
	if planPath == "" || len(anchors) == 0 {
		return nil
	}
	var out []SourceLocalizationAnchor
	for _, anchor := range anchors {
		anchor = normalizeSourceLocalizationAnchor(anchor)
		if !sourceLocalizationAnchorSatisfiesPriorContext(anchor) {
			continue
		}
		if !writeContextCoveragePathCoveredByContext(planPath, []string{anchor.Path}) {
			continue
		}
		out = append(out, anchor)
	}
	return normalizeSourceLocalizationAnchors(out)
}

func writeContextCoveragePlanPaths(plan *ChangePlan) []string {
	if plan == nil {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	add := func(raw string) {
		p := writeContextCoveragePath(raw)
		if p == "" || writeContextCoveragePathIsTest(p) {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	for _, p := range plan.TargetPaths {
		add(p)
	}
	for _, change := range plan.Changes {
		add(change.Path)
	}
	sort.Strings(out)
	return out
}

func writeContextCoveragePath(raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	cleaned := path.Clean(raw)
	cleaned = strings.TrimPrefix(cleaned, "./")
	if idx := strings.Index(cleaned, ":"); idx > 0 {
		head := cleaned[:idx]
		if strings.Contains(head, "/") || path.Ext(head) != "" {
			cleaned = head
		}
	}
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return ""
	}
	return cleaned
}

func writeContextCoveragePathCoveredByContext(p string, contextPaths []string) bool {
	p = writeContextCoveragePath(p)
	if p == "" {
		return false
	}
	for _, raw := range contextPaths {
		c := writeContextCoveragePath(raw)
		if c == "" {
			continue
		}
		if p == c {
			return true
		}
		if path.Ext(c) == "" && strings.HasPrefix(p, strings.TrimSuffix(c, "/")+"/") {
			return true
		}
	}
	return false
}

func writeContextCoveragePathIsTest(p string) bool {
	p = strings.Trim(strings.ToLower(strings.ReplaceAll(p, "\\", "/")), "/")
	if p == "" {
		return false
	}
	parts := strings.Split(p, "/")
	for _, part := range parts[:maxInt(0, len(parts)-1)] {
		switch part {
		case "test", "tests", "spec", "specs", "__tests__":
			return true
		}
	}
	name := parts[len(parts)-1]
	return strings.HasPrefix(name, "test_") ||
		strings.HasSuffix(name, "_test.py") ||
		strings.HasSuffix(name, "_test.go") ||
		strings.HasSuffix(name, ".test.js") ||
		strings.HasSuffix(name, ".spec.js") ||
		strings.HasSuffix(name, ".test.ts") ||
		strings.HasSuffix(name, ".spec.ts") ||
		strings.HasSuffix(name, "_spec.rb")
}

func formatWriteContextCoveragePaths(paths []string) string {
	if len(paths) == 0 {
		return "[]"
	}
	return "[" + strings.Join(paths, ",") + "]"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// writeContextItemKindKeepsWholeText names the item kinds whose text is a
// typed-token row built by this package (fold-in round four, finding M):
// the worktree effect row is fitted to the bound by
// writeContextFitTokensThenPath (basename never cut, tokens dropped whole),
// and the lockfile fixed-point disclosure item exists precisely so the
// phrase and the WHOLE path survive verbatim. Neither is ever trimmed with
// "..." — a trim would land on a typed token or inside a path basename.
// Failure-observation groups likewise use their own bounded shared renderer;
// their boundary, quoted excerpt and independent reference remain atomic.
func writeContextItemKindKeepsWholeText(kind string) bool {
	switch kind {
	case "verification_worktree_effect", "verification_lockfile_fixed_point", "verification_failure_observation", "verification_probe_execution_observation":
		return true
	default:
		return false
	}
}

// writeContextItemKindIsMustCarryDisclosure names the item kinds that are
// typed customer disclosures a cap must never drop (fold-in round five,
// finding II): the lockfile fixed-point item is the only carrier of its
// plain-words disclosure once the effect list is capped.
func writeContextItemKindIsMustCarryDisclosure(kind string) bool {
	return kind == "verification_lockfile_fixed_point"
}

func normalizeWriteContextItem(in WriteContextItem) WriteContextItem {
	in.ID = normalizeWriteContextIdentity(in.ID)
	in.BatchID = normalizeWriteContextScopeID(in.BatchID)
	in.SliceID = normalizeWriteContextScopeID(in.SliceID)
	in.Priority = normalizeWriteContextPriority(in.Priority)
	in.Kind = trimWriteContextText(in.Kind)
	if writeContextItemKindKeepsWholeText(in.Kind) {
		// Byte-for-byte (fold-in round five, finding JJ): the typed row is
		// rendered by the shared helpers, and the controller line prints the
		// same helper output verbatim — a Fields join here collapsed
		// whitespace INSIDE the path ("my  dir/Cargo.lock" → "my
		// dir/Cargo.lock"), so pack row ≠ controller line. Exempt rows keep
		// their text untouched.
	} else {
		in.Text = trimWriteContextText(in.Text)
	}
	in.SourceStage = normalizeWriteContextIdentity(in.SourceStage)
	in.SourceID = normalizeWriteContextIdentity(in.SourceID)
	in.StaleReason = trimWriteContextText(in.StaleReason)
	in.ExpiresWithBatchID = normalizeWriteContextScopeID(in.ExpiresWithBatchID)
	in.ExpiresWithSliceID = normalizeWriteContextScopeID(in.ExpiresWithSliceID)
	in.Fingerprint = normalizeWriteContextIdentity(in.Fingerprint)
	if in.EvidenceRef != nil {
		ref := normalizeWriteExplorationEvidenceRef(*in.EvidenceRef)
		in.EvidenceRef = &ref
	}
	if in.LocalizationAnchor != nil {
		anchor := normalizeSourceLocalizationAnchor(*in.LocalizationAnchor)
		if anchor.Path == "" {
			in.LocalizationAnchor = nil
		} else {
			in.LocalizationAnchor = &anchor
		}
	}
	if in.NavigationCoverage != nil {
		coverage := NormalizeRepoMapNavigationCoverage(*in.NavigationCoverage)
		if coverage.State == "" || (coverage.State == RepoMapNavigationCoverageNotRequired && len(coverage.RequiredRoutes) == 0 && len(coverage.ObservedRoutes) == 0) {
			in.NavigationCoverage = nil
		} else {
			in.NavigationCoverage = &coverage
		}
	}
	in.Consumers = normalizeWriteContextConsumers(in.Consumers)
	if in.Priority != WriteContextP0 {
		if in.ExpiresWithBatchID == "" {
			in.ExpiresWithBatchID = in.BatchID
		}
		if in.ExpiresWithSliceID == "" {
			in.ExpiresWithSliceID = in.SliceID
		}
	}
	if in.CostUnits <= 0 {
		in.CostUnits = writeContextItemCostUnits(in)
	}
	in.Fingerprint = writeContextItemFingerprint(in)
	return in
}

func normalizeWriteContextItemScopeExpiry(in WriteContextItem) WriteContextItem {
	if in.Priority == WriteContextP0 {
		return in
	}
	if in.ExpiresWithBatchID == "" {
		in.ExpiresWithBatchID = in.BatchID
	}
	if in.ExpiresWithSliceID == "" {
		in.ExpiresWithSliceID = in.SliceID
	}
	return in
}

func cloneWriteContextPack(in WriteContextPack) WriteContextPack {
	in.Items = cloneWriteContextItems(in.Items)
	return in
}

func cloneWriteContextItems(in []WriteContextItem) []WriteContextItem {
	out := make([]WriteContextItem, len(in))
	for i, item := range in {
		out[i] = item
		out[i].Consumers = append([]WriteContextConsumer(nil), item.Consumers...)
		if item.EvidenceRef != nil {
			ref := *item.EvidenceRef
			out[i].EvidenceRef = &ref
		}
		if item.LocalizationAnchor != nil {
			anchor := *item.LocalizationAnchor
			if anchor.EvidenceRef != nil {
				ref := *anchor.EvidenceRef
				anchor.EvidenceRef = &ref
			}
			out[i].LocalizationAnchor = &anchor
		}
		if item.NavigationCoverage != nil {
			coverage := *item.NavigationCoverage
			coverage.RequiredRoutes = append([]RepoMapNavigationRoute(nil), coverage.RequiredRoutes...)
			coverage.ObservedRoutes = append([]RepoMapNavigationRoute(nil), coverage.ObservedRoutes...)
			coverage.CoveredRoutes = append([]RepoMapNavigationRoute(nil), coverage.CoveredRoutes...)
			coverage.MissingRoutes = append([]RepoMapNavigationRoute(nil), coverage.MissingRoutes...)
			coverage.EvidenceRefs = append([]string(nil), coverage.EvidenceRefs...)
			out[i].NavigationCoverage = &coverage
		}
	}
	return out
}

func writeContextItem(kind string, priority WriteContextPriority, text, source string, consumers ...WriteContextConsumer) WriteContextItem {
	return WriteContextItem{
		Priority:    priority,
		Kind:        kind,
		Text:        text,
		SourceStage: source,
		Consumers:   append([]WriteContextConsumer(nil), consumers...),
	}
}

func writeContextItemVisibleTo(item WriteContextItem, consumer WriteContextConsumer) bool {
	if consumer == "" || len(item.Consumers) == 0 {
		return true
	}
	for _, c := range item.Consumers {
		if c == consumer {
			return true
		}
	}
	return false
}

func writeContextItemVisibleInScope(item WriteContextItem, batchID, sliceID string) bool {
	if item.Stale && item.Priority != WriteContextP0 {
		return false
	}
	batchID = normalizeWriteContextScopeID(batchID)
	sliceID = normalizeWriteContextScopeID(sliceID)
	if batchID == "" {
		return true
	}
	if item.ExpiresWithBatchID != "" && item.ExpiresWithBatchID != batchID && item.Priority != WriteContextP0 {
		return false
	}
	if item.BatchID != "" && item.BatchID != batchID && item.Priority != WriteContextP0 {
		return false
	}
	if sliceID != "" && item.ExpiresWithSliceID != "" && item.ExpiresWithSliceID != sliceID && item.Priority != WriteContextP0 {
		return false
	}
	if sliceID != "" && item.SliceID != "" && item.SliceID != sliceID && item.Priority != WriteContextP0 {
		return false
	}
	return true
}

func normalizeWriteContextPriority(in WriteContextPriority) WriteContextPriority {
	switch in {
	case WriteContextP0, WriteContextP1, WriteContextP2, WriteContextP3:
		return in
	default:
		return WriteContextP3
	}
}

func writeContextPriorityRank(priority WriteContextPriority) int {
	switch normalizeWriteContextPriority(priority) {
	case WriteContextP0:
		return 0
	case WriteContextP1:
		return 1
	case WriteContextP2:
		return 2
	default:
		return 3
	}
}

func normalizeWriteContextConsumers(in []WriteContextConsumer) []WriteContextConsumer {
	seen := map[WriteContextConsumer]struct{}{}
	out := make([]WriteContextConsumer, 0, len(in))
	for _, c := range in {
		switch c {
		case WriteConsumerController, WriteConsumerPlanner, WriteConsumerVerifier, WriteConsumerApproval:
		default:
			continue
		}
		if _, ok := seen[c]; ok {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	return out
}

func mergeWriteContextDuplicateItem(existing, incoming WriteContextItem) WriteContextItem {
	out := existing
	if out.ID == "" {
		out.ID = incoming.ID
	}
	if out.Text == "" {
		out.Text = incoming.Text
	} else if existing.ID != "" && incoming.ID == existing.ID && incoming.Text != "" {
		out.Text = incoming.Text
	}
	if out.SourceStage == "" {
		out.SourceStage = incoming.SourceStage
	}
	if out.SourceID == "" {
		out.SourceID = incoming.SourceID
	}
	if out.StaleReason == "" {
		out.StaleReason = incoming.StaleReason
	}
	if out.ExpiresWithBatchID == "" {
		out.ExpiresWithBatchID = incoming.ExpiresWithBatchID
	}
	if out.ExpiresWithSliceID == "" {
		out.ExpiresWithSliceID = incoming.ExpiresWithSliceID
	}
	if out.EvidenceRef == nil && incoming.EvidenceRef != nil {
		ref := *incoming.EvidenceRef
		out.EvidenceRef = &ref
	} else if out.EvidenceRef != nil && incoming.EvidenceRef != nil {
		ref := mergeWriteExplorationEvidenceRef(*out.EvidenceRef, *incoming.EvidenceRef)
		out.EvidenceRef = &ref
	}
	if out.LocalizationAnchor == nil && incoming.LocalizationAnchor != nil {
		anchor := *incoming.LocalizationAnchor
		if anchor.EvidenceRef != nil {
			ref := *anchor.EvidenceRef
			anchor.EvidenceRef = &ref
		}
		out.LocalizationAnchor = &anchor
	} else if out.LocalizationAnchor != nil && incoming.LocalizationAnchor != nil {
		anchor := mergeSourceLocalizationAnchor(*out.LocalizationAnchor, *incoming.LocalizationAnchor)
		out.LocalizationAnchor = &anchor
	}
	if out.NavigationCoverage == nil && incoming.NavigationCoverage != nil {
		coverage := NormalizeRepoMapNavigationCoverage(*incoming.NavigationCoverage)
		out.NavigationCoverage = &coverage
	} else if out.NavigationCoverage != nil && incoming.NavigationCoverage != nil {
		coverage := MergeRepoMapNavigationCoverage(*out.NavigationCoverage, *incoming.NavigationCoverage)
		out.NavigationCoverage = &coverage
	}
	out.Stale = existing.Stale && incoming.Stale
	if len(existing.Consumers) == 0 || len(incoming.Consumers) == 0 {
		out.Consumers = nil
		out.CostUnits = writeContextItemCostUnits(out)
		out.Fingerprint = writeContextItemFingerprint(out)
		return out
	}
	out.Consumers = normalizeWriteContextConsumers(append(append([]WriteContextConsumer(nil), existing.Consumers...), incoming.Consumers...))
	out.CostUnits = writeContextItemCostUnits(out)
	out.Fingerprint = writeContextItemFingerprint(out)
	return out
}

func writeContextItemKey(item WriteContextItem) string {
	ref := ""
	if item.EvidenceRef != nil {
		ref = fmt.Sprintf("%s:%d:%d:%s", item.EvidenceRef.Source, item.EvidenceRef.LineStart, item.EvidenceRef.LineEnd, item.EvidenceRef.ID)
	}
	anchor := ""
	if item.LocalizationAnchor != nil {
		a := normalizeSourceLocalizationAnchor(*item.LocalizationAnchor)
		anchor = strings.Join([]string{a.Path, string(a.Role), string(a.Kind), string(a.Strength), a.Subject, a.OwnerSymbol, a.AnchorSymbol}, ":")
	}
	navigation := ""
	if item.NavigationCoverage != nil {
		c := NormalizeRepoMapNavigationCoverage(*item.NavigationCoverage)
		navigation = strings.Join(append(repoMapNavigationRoutesToStrings(c.RequiredRoutes), repoMapNavigationRoutesToStrings(c.ObservedRoutes)...), ":")
	}
	// Items anchored to a typed evidence location dedupe on the fact, not
	// its wording: retries re-project the same file:line finding with
	// slightly different text, and re-worded duplicates of one fact must
	// not crowd consumer Top-N views.
	//
	// Consumers are intentionally excluded. The same typed fact may be
	// projected for planner in one stage and verifier in another; normalize
	// merges those consumer sets instead of preserving duplicate prompt rows.
	text := strings.ToLower(item.Text)
	if item.ID != "" || (item.EvidenceRef != nil && strings.TrimSpace(item.EvidenceRef.Source) != "" && item.EvidenceRef.LineStart > 0) {
		text = ""
	}
	return strings.Join([]string{
		string(item.Priority),
		item.Kind,
		item.ID,
		item.BatchID,
		item.SliceID,
		text,
		item.SourceStage,
		item.SourceID,
		ref,
		anchor,
		navigation,
	}, "\x00")
}

func writeContextViewRank(item WriteContextItem, consumer WriteContextConsumer) int {
	if consumer == WriteConsumerPlanner && item.SourceStage == "verify" && item.Priority == WriteContextP2 && writeContextVerifyFailureKind(item.Kind) {
		return 1
	}
	if consumer == WriteConsumerPlanner && writeContextItemHasStrongLocalizationAnchor(item) {
		return 2
	}
	rank := writeContextPriorityRank(item.Priority)
	if consumer == WriteConsumerPlanner && rank >= 1 {
		return rank + 2
	}
	return rank
}

func writeContextLimitedViewItems(items []WriteContextItem, consumer WriteContextConsumer, limit int) []WriteContextItem {
	if limit <= 0 || len(items) <= limit {
		return items
	}
	selected := cloneWriteContextItems(items[:limit])
	selectedKeys := map[string]struct{}{}
	for _, item := range selected {
		selectedKeys[writeContextItemKey(item)] = struct{}{}
	}
	for _, item := range items[limit:] {
		if !writeContextMustCarryInLimitedView(item, consumer) {
			continue
		}
		key := writeContextItemKey(item)
		if _, ok := selectedKeys[key]; ok {
			continue
		}
		replace := writeContextLimitedViewReplacementIndex(selected, consumer, limit)
		if replace < 0 {
			continue
		}
		delete(selectedKeys, writeContextItemKey(selected[replace]))
		selected[replace] = item
		selectedKeys[key] = struct{}{}
	}
	sort.SliceStable(selected, func(i, j int) bool {
		ri := writeContextViewRank(selected[i], consumer)
		rj := writeContextViewRank(selected[j], consumer)
		if ri != rj {
			return ri < rj
		}
		return writeContextPriorityRank(selected[i].Priority) < writeContextPriorityRank(selected[j].Priority)
	})
	return selected
}

func writeContextBudgetedViewItems(items []WriteContextItem, consumer WriteContextConsumer, budget int) []WriteContextItem {
	if budget <= 0 || len(items) == 0 {
		return items
	}
	selected := make([]WriteContextItem, 0, len(items))
	used := 0
	for _, item := range items {
		cost := maxInt(1, item.CostUnits)
		mustCarry := item.Priority == WriteContextP0 || writeContextMustCarryInLimitedView(item, consumer)
		if !mustCarry && used+cost > budget {
			continue
		}
		selected = append(selected, item)
		used += cost
	}
	if len(selected) == 0 {
		return items[:1]
	}
	return selected
}

func writeContextMustCarryInLimitedView(item WriteContextItem, consumer WriteContextConsumer) bool {
	// Typed customer disclosure (fold-in round five, finding II): the
	// lockfile fixed-point item is the only carrier of the
	// lockfile_fixed_point plain-words disclosure in a capped view — it is
	// must-carry for every consumer, never dropped by a limit or budget.
	if writeContextItemKindIsMustCarryDisclosure(item.Kind) {
		return true
	}
	return consumer == WriteConsumerPlanner &&
		((item.SourceStage == "verify" &&
			item.Priority == WriteContextP2 &&
			writeContextVerifyFailureKind(item.Kind)) ||
			writeContextItemHasStrongLocalizationAnchor(item))
}

func writeContextBoundedPackItems(items []WriteContextItem, limit int) []WriteContextItem {
	if limit <= 0 || len(items) <= limit {
		return items
	}
	selected := cloneWriteContextItems(items[:limit])
	selectedKeys := map[string]struct{}{}
	for _, item := range selected {
		selectedKeys[writeContextItemKey(item)] = struct{}{}
	}
	for _, item := range items[limit:] {
		if !writeContextMustCarryInPack(item) {
			continue
		}
		key := writeContextItemKey(item)
		if _, ok := selectedKeys[key]; ok {
			continue
		}
		replace := writeContextPackReplacementIndex(selected)
		if replace < 0 {
			continue
		}
		delete(selectedKeys, writeContextItemKey(selected[replace]))
		selected[replace] = item
		selectedKeys[key] = struct{}{}
	}
	return selected
}

func writeContextMustCarryInPack(item WriteContextItem) bool {
	if item.Kind == "verification_failure_observation" || item.Kind == "verification_probe_execution_observation" {
		return true
	}
	if item.Priority == WriteContextP0 {
		return true
	}
	// Typed customer disclosure (fold-in round five, finding II): survives
	// the pack bound unconditionally.
	if writeContextItemKindIsMustCarryDisclosure(item.Kind) {
		return true
	}
	if writeContextItemHasStrongLocalizationAnchor(item) {
		return true
	}
	return item.SourceStage == "verify" &&
		item.Priority == WriteContextP2 &&
		writeContextVerifyFailureKind(item.Kind)
}

func writeContextItemHasStrongLocalizationAnchor(item WriteContextItem) bool {
	if item.LocalizationAnchor == nil {
		return false
	}
	anchor := normalizeSourceLocalizationAnchor(*item.LocalizationAnchor)
	return sourceLocalizationAnchorSatisfiesPriorContext(anchor)
}

func writeContextPackReplacementIndex(selected []WriteContextItem) int {
	best := -1
	bestRank := -1
	for i, item := range selected {
		if item.Priority == WriteContextP0 || writeContextMustCarryInPack(item) {
			continue
		}
		rank := writeContextPriorityRank(item.Priority)
		if rank > bestRank || (rank == bestRank && i > best) {
			best = i
			bestRank = rank
		}
	}
	return best
}

func writeContextLimitedViewReplacementIndex(selected []WriteContextItem, consumer WriteContextConsumer, limit int) int {
	p0Count := 0
	for _, item := range selected {
		if item.Priority == WriteContextP0 {
			p0Count++
		}
	}
	minP0 := writeContextMinimumP0InLimitedView(limit)
	best := -1
	bestRank := -1
	for i, item := range selected {
		if writeContextMustCarryInLimitedView(item, consumer) {
			continue
		}
		if item.Priority == WriteContextP0 {
			continue
		}
		rank := writeContextViewRank(item, consumer)
		if rank > bestRank || (rank == bestRank && i > best) {
			best = i
			bestRank = rank
		}
	}
	if best >= 0 {
		return best
	}
	if p0Count <= minP0 {
		return -1
	}
	for i := len(selected) - 1; i >= 0; i-- {
		if selected[i].Priority == WriteContextP0 && !writeContextMustCarryInLimitedView(selected[i], consumer) {
			return i
		}
	}
	return -1
}

func writeContextMinimumP0InLimitedView(limit int) int {
	switch {
	case limit <= 0:
		return 0
	case limit == 1:
		return 1
	case limit < 4:
		return 1
	default:
		return 3
	}
}

func writeContextVerifyFailureKind(kind string) bool {
	switch kind {
	case "verify_failure", "build_failure", "failure_signal", "failed_test", "build_error", "regression_assertion", "no_tests_runner", "executed_command", "failure_summary_blob_ref", "failure_reason_code", "verification_diagnostic", "verification_confidence":
		return true
	default:
		return false
	}
}

func writeContextItemsCostUnits(items []WriteContextItem) int {
	total := 0
	for _, item := range items {
		total += maxInt(1, item.CostUnits)
	}
	return total
}

func writeContextItemCostUnits(item WriteContextItem) int {
	n := len([]rune(item.Text)) + len([]rune(item.Kind)) + len([]rune(item.SourceStage))
	if item.ID != "" {
		n += len([]rune(item.ID)) / 2
	}
	if item.SourceID != "" {
		n += len([]rune(item.SourceID)) / 2
	}
	if item.EvidenceRef != nil {
		n += len([]rune(item.EvidenceRef.Source))
		n += len([]rune(item.EvidenceRef.Subject))
		n += len([]rune(item.EvidenceRef.Summary)) / 2
	}
	if item.NavigationCoverage != nil {
		n += len(repoMapNavigationRoutesToStrings(item.NavigationCoverage.RequiredRoutes)) * 12
		n += len(repoMapNavigationRoutesToStrings(item.NavigationCoverage.MissingRoutes)) * 12
	}
	if n <= 0 {
		return 1
	}
	return maxInt(1, (n+63)/64)
}

func writeContextItemFingerprint(item WriteContextItem) string {
	sum := sha1.Sum([]byte(writeContextItemKey(item)))
	return hex.EncodeToString(sum[:])[:16]
}

// Logical pack/item identities must not inherit advisory-text truncation or
// whitespace folding. Filenames are independently bounded by the store.
func normalizeWriteContextIdentity(raw string) string { return strings.TrimSpace(raw) }

// Batch/slice coordinates share the workflow's established whitespace contract,
// but never the advisory-text length limit. Keep producers and scope readers on
// this same canonicalizer so persistence cannot orphan a pack from its batch.
func normalizeWriteContextScopeID(raw string) string { return trimWriteWorkflowRunText(raw) }

func dedupWriteContextPackRefs(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, ref := range in {
		ref = normalizeWriteContextIdentity(ref)
		if ref != "" && !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	return out
}

func trimWriteContextText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = strings.Join(strings.Fields(raw), " ")
	runes := []rune(raw)
	if len(runes) > writeContextPackTextLen {
		return string(runes[:writeContextPackTextLen]) + "..."
	}
	return raw
}

func compactWriteContextValue(raw string, limit int) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = strings.Join(strings.Fields(raw), " ")
	if limit <= 0 {
		limit = writeContextPackTextLen
	}
	runes := []rune(raw)
	if len(runes) > limit {
		return string(runes[:limit]) + "..."
	}
	return raw
}

func renderWriteConstraintContext(c WriteConstraint) string {
	parts := []string{}
	if c.Kind != "" {
		parts = append(parts, c.Kind)
	}
	if c.Target != "" {
		parts = append(parts, c.Target)
	}
	if c.Note != "" {
		parts = append(parts, c.Note)
	}
	return strings.Join(parts, ": ")
}

func renderWriteRiskContext(r WriteRiskProfile) string {
	parts := []string{}
	if r.Overall != "" {
		parts = append(parts, "overall="+string(r.Overall))
	}
	if r.AffectsPublicAPI {
		parts = append(parts, "affects_public_api=true")
	}
	if r.ChangesPersistence {
		parts = append(parts, "changes_persistence=true")
	}
	if r.ChangesBuildSystem {
		parts = append(parts, "changes_build_system=true")
	}
	return strings.Join(parts, " ")
}

func renderWriteEvidenceRefText(ref WriteExplorationEvidenceRef) string {
	label := ref.OwnerSymbol
	if label == "" {
		label = ref.Subject
	}
	if label == "" {
		label = ref.AnchorSymbol
	}
	if label == "" {
		label = ref.Kind
	}
	loc := ref.Source
	if ref.LineStart > 0 {
		loc += fmt.Sprintf(":%d", ref.LineStart)
	}
	if ref.LineEnd > ref.LineStart {
		loc += fmt.Sprintf("-%d", ref.LineEnd)
	}
	switch {
	case label != "" && loc != "":
		return trimWriteContextText(label + " @ " + loc + " — " + ref.Summary)
	case loc != "":
		return trimWriteContextText(loc + " — " + ref.Summary)
	default:
		return trimWriteContextText(label + " — " + ref.Summary)
	}
}

func renderBuildErrorContext(err BuildError) string {
	loc := err.File
	if err.Line > 0 {
		loc += fmt.Sprintf(":%d", err.Line)
	}
	if err.Column > 0 {
		loc += fmt.Sprintf(":%d", err.Column)
	}
	if err.Symbol != "" {
		return trimWriteContextText(loc + " " + err.Symbol + " " + err.Message)
	}
	return trimWriteContextText(loc + " " + err.Message)
}

func renderExecutedCommandContext(cmd ExecutedCommand) string {
	parts := []string{}
	nonExecution := VerificationCommandNonExecutionDisplay(cmd)
	if nonExecution != "" {
		// Keep non-execution meaning ahead of a possibly long command so the
		// existing per-item cap cannot turn an intentional skip into exit=0.
		parts = append(parts, nonExecution)
	}
	if cmd.Command != "" {
		parts = append(parts, "command="+cmd.Command)
	}
	if cmd.WorkingDir != "" {
		parts = append(parts, "cwd="+cmd.WorkingDir)
	}
	if cmd.Runner != "" {
		parts = append(parts, "runner="+cmd.Runner)
	}
	if cmd.Framework != "" {
		parts = append(parts, "framework="+cmd.Framework)
	}
	if nonExecution == "" {
		parts = append(parts, fmt.Sprintf("exit=%d", cmd.ExitCode))
	}
	if cmd.Outcome != "" {
		parts = append(parts, "outcome="+cmd.Outcome)
	}
	if cmd.ReasonCode != "" {
		parts = append(parts, "reason_code="+cmd.ReasonCode)
	}
	if len(parts) == 1 && parts[0] == "exit=0" {
		return ""
	}
	return trimWriteContextText(strings.Join(parts, " "))
}

func renderVerificationDiagnosticContext(diag VerificationDiagnostic) string {
	parts := []string{}
	if diag.Category != "" {
		parts = append(parts, "category="+diag.Category)
	}
	if diag.Severity != "" {
		parts = append(parts, "severity="+diag.Severity)
	}
	if diag.ReasonCode != "" {
		parts = append(parts, "reason_code="+diag.ReasonCode)
	}
	if diag.Runner != "" {
		parts = append(parts, "runner="+diag.Runner)
	}
	if diag.Framework != "" {
		parts = append(parts, "framework="+diag.Framework)
	}
	if diag.WorkingDir != "" {
		parts = append(parts, "cwd="+diag.WorkingDir)
	}
	if diag.Outcome != "" {
		parts = append(parts, "outcome="+diag.Outcome)
	}
	if diag.ExitCode != 0 {
		parts = append(parts, fmt.Sprintf("exit=%d", diag.ExitCode))
	}
	if diag.Source != "" {
		parts = append(parts, "source="+diag.Source)
	}
	if diag.Command != "" {
		parts = append(parts, "command="+diag.Command)
	}
	if diag.Detail != "" && diag.Detail != diag.ReasonCode && diag.Detail != diag.Outcome {
		parts = append(parts, "detail="+diag.Detail)
	}
	return trimWriteContextText(strings.Join(parts, " "))
}

func renderVerificationConfidenceContext(conf VerificationConfidenceRecord) string {
	parts := []string{}
	if note := VerificationProbeExecutionGranularityNote(conf); note != "" {
		// The existing per-item text budget can truncate long ref lists and
		// details. Keep the execution boundary visible within that same budget.
		parts = append(parts, note)
	}
	if conf.Category != "" {
		parts = append(parts, "category="+conf.Category)
	}
	if conf.Status != "" {
		parts = append(parts, "status="+conf.Status)
	}
	if conf.Severity != "" {
		parts = append(parts, "severity="+conf.Severity)
	}
	if conf.ReasonCode != "" {
		parts = append(parts, "reason_code="+conf.ReasonCode)
	}
	if len(conf.ContractRefs) > 0 {
		parts = append(parts, "contract_refs="+strings.Join(conf.ContractRefs, ","))
	}
	if len(conf.ChangedSymbolRefs) > 0 {
		parts = append(parts, "changed_symbol_refs="+strings.Join(conf.ChangedSymbolRefs, ","))
	}
	if conf.Source != "" {
		parts = append(parts, "source="+conf.Source)
	}
	if conf.Detail != "" {
		parts = append(parts, "detail="+conf.Detail)
	}
	return trimWriteContextText(strings.Join(parts, " "))
}

func renderWriteBehaviorContractContext(c WriteBehaviorContract) string {
	parts := []string{}
	// Authority must survive the bounded display even when a model-authored
	// identity, subject or expected value consumes the remaining text budget.
	if IsPlanningOnlyWriteBehaviorContract(c) {
		parts = append(parts, "planning_only=true")
	} else if c.Required && c.Polarity != WriteBehaviorPolarityObserved {
		if IsHardRequiredWriteBehaviorContract(c) {
			parts = append(parts, "hard_required=true")
		} else {
			parts = append(parts, "soft_required=true")
		}
	}
	if c.Polarity != "" {
		parts = append(parts, "polarity="+string(c.Polarity))
	}
	if c.Kind != "" {
		parts = append(parts, "kind="+string(c.Kind))
	}
	if c.CommandObservation != nil {
		parts = append(parts, c.CommandObservation.Framing())
	}
	if c.Operator != "" {
		parts = append(parts, "operator="+string(c.Operator))
	}
	if c.Placement != nil {
		if c.Placement.Surface != "" {
			parts = append(parts, "placement_surface="+string(c.Placement.Surface))
		}
		if c.Placement.Relation != "" {
			parts = append(parts, "placement_relation="+string(c.Placement.Relation))
		}
	}
	if c.ID != "" {
		parts = append(parts, "id="+c.ID)
	}
	if c.Subject != "" {
		parts = append(parts, "subject="+c.Subject)
	}
	if c.Expected != "" {
		parts = append(parts, "expected="+c.ExpectedForDisplay())
	}
	if c.Transition != nil && len(c.Transition.Steps) > 0 {
		phases := make([]string, 0, len(c.Transition.Steps))
		for _, step := range c.Transition.Steps {
			phases = append(phases, string(step.Phase))
		}
		parts = append(parts, fmt.Sprintf("transition_steps=%d", len(c.Transition.Steps)))
		parts = append(parts, "transition_phases="+strings.Join(phases, ">"))
	}
	if c.Placement != nil {
		if c.Placement.Anchor != "" {
			parts = append(parts, "placement_anchor="+c.Placement.Anchor)
		}
		if c.Placement.Expected != "" {
			parts = append(parts, "placement_expected="+c.Placement.Expected)
		}
		if c.Placement.Delimiter != "" {
			parts = append(parts, "placement_delimiter="+c.Placement.Delimiter)
		}
		if c.Placement.EvidenceRef != "" {
			parts = append(parts, "placement_evidence_ref="+c.Placement.EvidenceRef)
		}
	}
	if c.Comparator != nil {
		if c.Comparator.Relation != "" {
			parts = append(parts, "comparator_relation="+string(c.Comparator.Relation))
		}
		if c.Comparator.Subject != "" {
			parts = append(parts, "comparator_subject="+c.Comparator.Subject)
		}
		if c.Comparator.Operator != "" {
			parts = append(parts, "comparator_operator="+string(c.Comparator.Operator))
		}
		if c.Comparator.Expected != "" {
			parts = append(parts, "comparator_expected="+c.Comparator.Expected)
		}
		if c.Comparator.EvidenceRef != "" {
			parts = append(parts, "comparator_evidence_ref="+c.Comparator.EvidenceRef)
		}
	}
	if c.EvidenceRef != "" {
		parts = append(parts, "evidence_ref="+c.EvidenceRef)
	}
	return trimWriteContextText(strings.Join(parts, " "))
}

func renderWriteBehaviorTransitionStepContext(contractID string, index int, step WriteBehaviorTransitionStep) string {
	parts := []string{
		"contract_id=" + compactWriteContextValue(contractID, 48),
		fmt.Sprintf("ordinal=%d", index+1),
		"phase=" + string(step.Phase),
	}
	if step.Operation != "" {
		parts = append(parts, "operation="+compactWriteContextValue(step.Operation, 72))
	}
	if step.Expected != "" {
		parts = append(parts, "expected="+compactWriteContextValue(step.Expected, 88))
	}
	if step.EvidenceRef != "" {
		parts = append(parts, "evidence_ref="+compactWriteContextValue(step.EvidenceRef, 64))
	}
	return trimWriteContextText(strings.Join(parts, " "))
}

func writeVerifyFailureContextID(report *ChangeReport, kind string) string {
	if report == nil {
		return writeContextStableID(kind)
	}
	return writeContextStableID(kind, report.PlanID, string(report.FailureKind))
}

func writeFailedTestContextID(result TestResult) string {
	if strings.TrimSpace(result.Suite) == "" && strings.TrimSpace(result.AssertionID) == "" {
		return ""
	}
	return writeContextStableID("failed_test", result.Suite, result.AssertionID)
}

func writeFailureSignalContextID(signal TestFailureSignal) string {
	if strings.TrimSpace(signal.Suite) == "" && strings.TrimSpace(signal.AssertionID) == "" && strings.TrimSpace(signal.Location) == "" {
		return ""
	}
	return writeContextStableID("failure_signal", signal.Suite, signal.AssertionID, signal.Location)
}

func writeBuildErrorContextID(err BuildError) string {
	if strings.TrimSpace(err.File) == "" && err.Line == 0 && err.Column == 0 && strings.TrimSpace(err.Symbol) == "" {
		return ""
	}
	return writeContextStableID("build_error", err.File, fmt.Sprintf("%d", err.Line), fmt.Sprintf("%d", err.Column), err.Symbol)
}

func writeExecutedCommandContextID(cmd ExecutedCommand) string {
	if strings.TrimSpace(cmd.Runner) == "" && strings.TrimSpace(cmd.Framework) == "" &&
		strings.TrimSpace(cmd.WorkingDir) == "" && strings.TrimSpace(cmd.Command) == "" {
		return ""
	}
	return writeContextStableID("executed_command", cmd.Runner, cmd.Framework, cmd.WorkingDir, cmd.Command, cmd.Outcome, cmd.ReasonCode)
}

func writeVerificationDiagnosticContextID(diag VerificationDiagnostic) string {
	if strings.TrimSpace(diag.Category) == "" && strings.TrimSpace(diag.ReasonCode) == "" &&
		strings.TrimSpace(diag.Outcome) == "" && strings.TrimSpace(diag.Runner) == "" {
		return ""
	}
	// Keep the receipt discriminator ahead of potentially long command/path
	// fields so the existing context ID budget cannot erase the distinction.
	return writeContextStableID("verification_diagnostic", VerificationDiagnosticReceiptIdentity(diag), diag.Source, diag.Category, diag.Severity,
		diag.ReasonCode, diag.Runner, diag.Framework, diag.WorkingDir, diag.Command, diag.Outcome)
}

func writeVerificationConfidenceContextID(conf VerificationConfidenceRecord) string {
	if strings.TrimSpace(conf.Category) == "" && strings.TrimSpace(conf.ReasonCode) == "" &&
		strings.TrimSpace(conf.Status) == "" {
		return ""
	}
	return writeContextStableID("verification_confidence", conf.Source, conf.Category, conf.Status,
		conf.Severity, conf.ReasonCode, strings.Join(conf.ContractRefs, ","), strings.Join(conf.ChangedSymbolRefs, ","))
}

func writeContextStableID(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(strings.ToLower(part))
		if part == "" || part == "0" {
			continue
		}
		out = append(out, part)
	}
	return strings.Join(out, "|")
}

// writeContextEffectToken is one typed token of an effect row with its
// keep priority (higher survives longer when the item bound binds).
type writeContextEffectToken struct {
	key, value string
	priority   int
}

// Keep priorities of the effect-row elements when the per-item bound binds
// (fold-in round four, finding M): the path BASENAME is never cut; below it
// the typed tokens are dropped WHOLE, lowest priority first, and the
// directory prefix of the path is shrunk from the left before any token is
// dropped. Order (highest kept longest): basename > lockfile_fixed_point >
// drift_class > disposition > owner_runner > kind > ownership > action >
// directory prefix. kind / ownership / action are the descriptive tokens of
// every row; on a tracked drift row the decision tokens (fixed point, class,
// disposition, owner) carry the verdict, so they outrank them.
const (
	writeContextEffectPriorityAction = iota + 1
	writeContextEffectPriorityOwnership
	writeContextEffectPriorityKind
	writeContextEffectPriorityOwnerRunner
	writeContextEffectPriorityDisposition
	writeContextEffectPriorityDriftClass
	writeContextEffectPriorityLockfileFixedPoint
)

// writeContextWorktreeEffectTokens lists the typed tokens of one effect row
// in display order (kind, ownership, action, drift_class, disposition,
// owner_runner, lockfile_fixed_point); empty values are omitted.
func writeContextWorktreeEffectTokens(effect VerificationWorktreeEffect) []writeContextEffectToken {
	tokens := []writeContextEffectToken{
		{key: "kind", value: string(effect.Kind), priority: writeContextEffectPriorityKind},
		{key: "ownership", value: effect.Ownership, priority: writeContextEffectPriorityOwnership},
		{key: "action", value: effect.Action, priority: writeContextEffectPriorityAction},
	}
	if effect.DriftClass != "" {
		tokens = append(tokens,
			writeContextEffectToken{key: "drift_class", value: string(effect.DriftClass), priority: writeContextEffectPriorityDriftClass},
			writeContextEffectToken{key: "disposition", value: string(effect.Disposition), priority: writeContextEffectPriorityDisposition})
		if effect.OwnerRunner != "" {
			tokens = append(tokens, writeContextEffectToken{key: "owner_runner", value: effect.OwnerRunner, priority: writeContextEffectPriorityOwnerRunner})
		}
		if effect.LockfileFixedPoint != "" {
			tokens = append(tokens, writeContextEffectToken{key: "lockfile_fixed_point", value: string(effect.LockfileFixedPoint), priority: writeContextEffectPriorityLockfileFixedPoint})
		}
	}
	return tokens
}

// WriteContextWorktreeEffectText renders one worktree-audit effect row for
// the write handoff (context pack item and controller prompt line share
// it): every typed token first — kind, ownership, action, drift_class,
// disposition, owner_runner, lockfile_fixed_point — and the path as the
// LAST element, fitted to the per-item text bound by
// writeContextFitTokensThenPath: the directory prefix is shrunk from the
// left first, then whole tokens are dropped by priority; the basename and
// every rendered token are always intact.
func WriteContextWorktreeEffectText(effect VerificationWorktreeEffect) string {
	return writeContextFitTokensThenPath(writeContextWorktreeEffectTokens(effect), effect.Path)
}

// WriteContextLockfileFixedPointDisclosureText is the write-handoff form of
// the plain-words disclosure for an UNPROVEN lockfile fixed point
// ("lockfile_fixed_point=<state> (<phrase>) path=<p>"): typed token, then
// the single-sourced phrase, then the WHOLE path last — this dedicated item
// exists so the phrase and the path survive verbatim whatever the effect
// row had to drop; it is never shortened. "" when the fixed point is proven,
// disproven or not applicable. Context pack and controller prompt both
// render it, so the wording is single-sourced here.
func WriteContextLockfileFixedPointDisclosureText(path string, fp VerificationLockfileFixedPoint) string {
	phrase := VerificationLockfileFixedPointDisclosure(fp, false)
	if phrase == "" {
		return ""
	}
	return "lockfile_fixed_point=" + string(fp) + " (" + phrase + ") path=" + strings.TrimSpace(path)
}

// writeContextFitTokensThenPath renders "<tokens> path=<p>" within
// writeContextPackTextLen runes. When the bound binds it first shortens the
// DIRECTORY prefix of the path from the left (prefixing "…", keeping at
// least "/<basename>"), then drops whole tokens in ascending priority until
// the basename fits; a token is never truncated and the basename is never
// cut (a basename longer than the bound is rendered whole, over the bound —
// the reader's path is worth more than the bound). The result therefore
// passes trimWriteContextText unchanged whenever the basename fits.
func writeContextFitTokensThenPath(tokens []writeContextEffectToken, path string) string {
	path = strings.TrimSpace(path)
	active := make([]writeContextEffectToken, 0, len(tokens))
	for _, token := range tokens {
		if token.value != "" {
			active = append(active, token)
		}
	}
	pathRunes := []rune(path)
	minTail := pathRunes
	if slash := strings.LastIndex(path, "/"); slash >= 0 {
		minTail = []rune(path[slash:]) // "/<basename>"
	}
	for {
		head := writeContextEffectHead(active)
		budget := writeContextPackTextLen - len([]rune(head))
		if len(pathRunes) <= budget {
			return head + path
		}
		if len(minTail) < len(pathRunes) && 1+len(minTail) <= budget {
			// Shrink the directory prefix: "…" + the longest tail that fits
			// (always at least "/<basename>").
			return head + "…" + string(pathRunes[len(pathRunes)-(budget-1):])
		}
		if len(active) == 0 {
			return head + path
		}
		lowest := 0
		for i, token := range active {
			if token.priority < active[lowest].priority {
				lowest = i
			}
		}
		active = append(active[:lowest:lowest], active[lowest+1:]...)
	}
}

func writeContextEffectHead(tokens []writeContextEffectToken) string {
	var b strings.Builder
	for _, token := range tokens {
		b.WriteString(token.key)
		b.WriteByte('=')
		b.WriteString(token.value)
		b.WriteByte(' ')
	}
	b.WriteString("path=")
	return b.String()
}
