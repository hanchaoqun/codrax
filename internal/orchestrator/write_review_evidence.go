package orchestrator

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/hanchaoqun/codrax/internal/reportartifact"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Return the durable owner of this exact physical delivery and latest report.
// The original verification passed; a later verify-only attempt can have a
// passing report but be unverified because assertion evidence is incomplete.
func (o *Orchestrator) reviewSourceOwner(run *types.WriteWorkflowRun, source *types.ChangePlan, report *types.ChangeReport, status string) *types.ChangePlan {
	active, ok := activeWorkflowBatch(run)
	if !ok {
		return nil
	}
	return o.reviewBatchSourceOwner(run, active, source, report, status)
}

func (o *Orchestrator) reviewBatchSourceOwner(run *types.WriteWorkflowRun, batch types.WriteWorkflowBatch, source *types.ChangePlan, report *types.ChangeReport, status string) *types.ChangePlan {
	return o.reviewBatchSourceOwnerWithDelivery(run, batch, source, report, status, tool.CurrentVerificationDeliveryMatches)
}

func (o *Orchestrator) reviewBatchSourceOwnerWithDelivery(run *types.WriteWorkflowRun, batch types.WriteWorkflowBatch, source *types.ChangePlan, report *types.ChangeReport, status string, matches func(*types.BusContext, string, types.VerificationDeliverySnapshot) bool) *types.ChangePlan {
	if source == nil || report == nil || source.ID != report.PlanID ||
		!report.Passed || types.BehaviorContractVerificationStateConflict(source, report) {
		return nil
	}
	// A valid seal alone does not identify the active attempt after a retry.
	if !o.selectedReviewReport(batch, source.ID, status, report) {
		return nil
	}
	return o.liveReviewOwner(run, source, matches)
}

func (o *Orchestrator) liveReviewOwner(run *types.WriteWorkflowRun, source *types.ChangePlan, matches func(*types.BusContext, string, types.VerificationDeliverySnapshot) bool) *types.ChangePlan {
	d, ok := types.ResolveVerificationDelivery(source)
	ids := o.writeFinalReportAppliedPlanIDs(run)
	root := verificationPhysicalRoot(o.busCtx.WorktreePath)
	if !ok || !d.Valid() || len(ids) != 1 || ids[0] != d.SourcePlanID || root == "" ||
		verificationPhysicalRoot(source.WorktreePath) != root || verificationPhysicalRoot(o.busCtx.RepoRoot) != root {
		return nil
	}
	applied := o.loadDurablePlanArtifact(d.SourcePlanID)
	durable, ok := verificationSourcePlanDelivery(applied)
	if !ok || !verificationDeliveriesEqual(d, durable) || verificationPhysicalRoot(applied.WorktreePath) != root ||
		!matches(o.busCtx, source.ID, d) {
		return nil
	}
	return applied
}

func (o *Orchestrator) selectedReviewReport(batch types.WriteWorkflowBatch, planID, status string, report *types.ChangeReport) bool {
	if !isExactReportRef(batch.VerifyRef) {
		return false
	}
	for i := len(batch.Attempts) - 1; i >= 0; i-- {
		attempt := batch.Attempts[i]
		if attempt.Kind != "verify" {
			continue
		}
		if attempt.PlanID != planID || attempt.ReportID != batch.VerifyRef || attempt.Status != status {
			return false
		}
		receipt, _ := o.loadWorkflowAttemptReceipt(attempt)
		return reportartifact.ReceiptMatchesReport(receipt, report)
	}
	return false
}

// A verify-only pass can either run the probe itself or review the exact
// command in the selected source report. An earlier hit alone is never a
// fallback for a fresh miss. Return an original report, not a rewritten
// current command with its review marker erased.
func (first originalReview) namedExecutionSource(current *types.ChangeReport, id string) *types.ChangeReport {
	var cmd *types.ExecutedCommand
	passes := 0
	for _, result := range current.TestResults {
		if result.Suite == "verification_probe/python" && result.AssertionID == id {
			if !result.Passed {
				return nil
			}
			passes++
		}
	}
	for i := range current.ExecutedCommands {
		c := &current.ExecutedCommands[i]
		if c.ProbeExecution == nil || c.ProbeExecution.TargetExecution == nil ||
			c.ProbeExecution.TargetExecution.ProbeID != id || c.Source == "verification_probe_main_snapshot_baseline" {
			continue
		}
		if cmd != nil {
			return nil
		}
		cmd = c
	}
	if cmd == nil || passes != 1 {
		return nil
	}
	if cmd.ReviewedProbeReportID == "" {
		return current
	}
	if first.report != nil && first.id == cmd.ReviewedProbeReportID {
		for _, source := range first.report.ExecutedCommands {
			if source.ProbeExecution == nil || source.ReviewedProbeReportID != "" {
				continue
			}
			source.ReviewedProbeReportID = first.id
			if reflect.DeepEqual(source, *cmd) {
				return first.report
			}
		}
	}
	return nil
}

// Empty optional lists disappear on persistence, including expected_stdout
// for an assertion-only probe. Compare copies so neither declaration changes.
// Keep order, bytes and every other field (including future fields) exact.
func sameReviewProbes(a, b []types.VerificationProbe) bool {
	optional := func(values []string) []string {
		if len(values) == 0 {
			return nil
		}
		return values
	}
	wire := func(p types.VerificationProbe) types.VerificationProbe {
		p.ExpectedStdout = optional(p.ExpectedStdout)
		p.ContractRefs = optional(p.ContractRefs)
		p.PlacementRefs = optional(p.PlacementRefs)
		p.ChangedSymbolRefs = optional(p.ChangedSymbolRefs)
		return p
	}
	return slices.EqualFunc(a, b, func(x, y types.VerificationProbe) bool {
		return reflect.DeepEqual(wire(x), wire(y))
	})
}

// A synthetic plan has no native assertion receipts. Compare the complete
// verification declarations, not just behavior IDs or passing test names.
func sameReviewDeclarations(owner, plan *types.ChangePlan) bool {
	return owner != nil && plan != nil &&
		reflect.DeepEqual(types.ChangePlanVerificationBehaviorContracts(owner), types.ChangePlanVerificationBehaviorContracts(plan)) &&
		reflect.DeepEqual(types.ChangePlanVerificationProjectTestObservations(owner), types.ChangePlanVerificationProjectTestObservations(plan)) &&
		sameReviewProbes(owner.VerificationProbes, plan.VerificationProbes) &&
		slices.Equal(planSourceRepairPaths(owner, 0), planSourceRepairPaths(plan, 0))
}

func (o *Orchestrator) cumulativeReviewWork(run *types.WriteWorkflowRun, view *types.ChangePlan, report *types.ChangeReport, items []impactRepairQueueItem) []impactRepairQueueItem {
	source := o.busCtx.Mutable.ChangePlan()
	// A synthetic cumulative diff has neither the original request nor the
	// authority to replay calls. Carry only still-missing observations from
	// the durable owner of this exact applied tree and selected report.
	if source != nil && source.WriteAnalysisIR != nil {
		if selected, _ := types.RequestedCallerObservations(source.WriteAnalysisIR.Request); len(selected) != 0 {
			owner := o.reviewSourceOwner(run, source, report, "passed")
			if owner != nil && owner.ID == source.ID && reflect.DeepEqual(owner.WriteAnalysisIR, source.WriteAnalysisIR) {
				ledger := types.BuildVerificationProofLedgerWithCallers(owner, report, nil, o.callerHistory(run, owner))
				for _, item := range repairItemsForLedger(owner, ledger) {
					if item.Kind == "caller_observation" && impactRepairQueueItemRequiresFollowup(item) && slices.Contains(view.TargetPaths, item.Path) {
						items = append(items, item)
					}
				}
			}
		}
	}
	if len(types.ChangePlanVerificationProjectTestObservations(source)) == 0 {
		return o.reconcileCumulativeCommandRows(run, view, report, items)
	}
	owner := o.reviewSourceOwner(run, source, report, "passed")
	if owner == nil {
		return items
	}
	if report.IndependentExecution != nil {
		items = reconcileCommandWork(source, view, report, items)
	}
	if owner.ID != source.ID || !sameReviewDeclarations(owner, source) || !sameReviewDeclarations(source, view) {
		return items
	}
	refs := types.NativeAssertionReviewRefs(source, report)
	if len(refs) == 0 {
		return items
	}
	scope := planSourceRepairPaths(view, 4)
	return slices.DeleteFunc(slices.Clone(items), func(item impactRepairQueueItem) bool {
		if item.CoverageStatus != impactCoverageUnverified {
			return false
		}
		// The synthetic view may also lose a cited method's join. This
		// producer is not interchangeable with a missing command or probe.
		if item.Code == types.VerificationProjectTestAssertionNotObservedReasonCode &&
			(item.Source == "verification_proof_ledger" || item.Source == "verification_confidence") &&
			item.EvidenceRef == "project_test_observation:project_test_contract_refs" {
			return reviewContractScope(item, scope) && refs[item.ContractRef]
		}
		return refs[reviewBehaviorRef(item, scope)]
	})
}

// A cumulative diff is not an execution plan. Resolve only the missing
// command rows against their original owner; never rebind the report to the
// synthetic ID, transfer a receipt, or replace unrelated cumulative findings.
func (o *Orchestrator) reconcileCumulativeCommandRows(run *types.WriteWorkflowRun, view *types.ChangePlan, report *types.ChangeReport, items []impactRepairQueueItem) []impactRepairQueueItem {
	source := o.busCtx.Mutable.ChangePlan()
	if report == nil || report.IndependentExecution == nil || o.reviewSourceOwner(run, source, report, "passed") == nil {
		return items
	}
	return reconcileCommandWork(source, view, report, items)
}

func reconcileCommandWork(source, view *types.ChangePlan, report *types.ChangeReport, items []impactRepairQueueItem) []impactRepairQueueItem {
	owners := map[string]types.WriteBehaviorContract{}
	for _, c := range types.ChangePlanVerificationBehaviorContracts(source) {
		if c.CommandObservation != nil && types.IsHardRequiredWriteBehaviorContract(c) {
			owners[c.ID] = c
		}
	}
	matching := map[string]bool{}
	for _, c := range types.ChangePlanVerificationBehaviorContracts(view) {
		if owner, ok := owners[c.ID]; ok && reflect.DeepEqual(c, owner) {
			matching[c.ID] = true
		}
	}
	// Effective confidence regenerates this category from the sealed receipt
	// and evaluates each exact assertion separately, ignoring persisted labels.
	rows := map[string]types.VerificationConfidenceRecord{}
	for _, r := range types.EffectiveVerificationConfidence(source, report) {
		if r.Source == "command_observation" && r.Category == "independent_command_observations" &&
			len(r.ContractRefs) == 1 && matching[r.ContractRefs[0]] {
			rows[r.ContractRefs[0]] = r
		}
	}
	scope := planSourceRepairPaths(view, 4)
	out := make([]impactRepairQueueItem, 0, len(items))
	for _, item := range items {
		if ref := reviewBehaviorRef(item, scope); ref != "" && item.Code != types.VerificationProbeMissingRequiredContractReasonCode {
			r := rows[ref]
			if r.Status == "satisfied" && r.ReasonCode == "independent_command_observed" {
				continue
			}
			if item.Code == "independent_command_execution_not_observed" && r.Status == "missing" && r.ReasonCode == "independent_command_assertion_unverified" {
				item.Code = r.ReasonCode
			}
		}
		out = append(out, item)
	}
	return out
}

// Only the contract-level coverage producers use these wire shapes. In
// particular EvidenceRef is NOT a general fallback for a missing ContractRef.
// Preserve path/symbol/probe-specific findings and unfamiliar diagnostics.
func reviewContractScope(item impactRepairQueueItem, scope []string) bool {
	return item.Kind == "behavior_contract" && item.Path == "" && item.RelatedPath == "" &&
		item.Symbol == "" && item.ProbeLanguage == "" &&
		(len(item.Paths) == 0 || slices.Equal(item.Paths, scope))
}

func reviewBehaviorRef(item impactRepairQueueItem, scope []string) string {
	if !reviewContractScope(item, scope) {
		return ""
	}
	if item.Code == types.VerificationProbeMissingRequiredContractReasonCode &&
		(item.Source == "verification_proof_ledger" || item.Source == "verification_confidence") &&
		item.EvidenceRef == "verification_probe:probe_contract_refs" {
		return item.ContractRef
	}
	switch item.Source {
	case "patch_review":
		if item.Code == "behavior_contract_without_verify_coverage" && item.ContractRef == "" {
			return item.EvidenceRef
		}
	case "verification_probe", "change_plan_slice":
		if item.Code == "behavior_contract_coverage_unverified" && item.ContractRef == item.EvidenceRef {
			return item.ContractRef
		}
	case "verification_proof_ledger":
		switch item.Code {
		case "derived_behavior_contract_witness_missing":
			if item.ContractRef == item.EvidenceRef {
				return item.ContractRef
			}
		case "independent_command_execution_not_observed", "independent_command_assertion_unverified", "behavior_contract_observation_missing", "function_relation_unverified":
			if item.EvidenceRef == "" || item.EvidenceRef == "change_plan_behavior_contract" {
				return item.ContractRef
			}
		}
	}
	return ""
}

const reviewSeatLimit = 4

// Budget review work, not producer rows. The ledger and findings remain
// intact. Keep the original priority and first position of each obligation,
// preferring its precise proof reason over a generic impact alias.
func reviewSeats(plan *types.ChangePlan, items []impactRepairQueueItem) []impactRepairQueueItem {
	const limit = reviewSeatLimit
	contracts := types.ChangePlanVerificationBehaviorContracts(plan)
	required := types.RequiredWriteBehaviorContractIDs(contracts, true)
	command := make(map[string]bool)
	for _, c := range contracts {
		command[c.ID] = c.CommandObservation != nil
	}
	paths := planSourceRepairPaths(plan, limit+1)
	scope := paths[:min(limit, len(paths))]
	// Only a matching primary obligation can share its seat with the
	// method diagnostic. Never infer equal scope from truncated paths.
	// Keep this budget rule out of reviewBehaviorRef: an observed command
	// or probe cannot discharge a missing native assertion.
	primary := make(map[string]bool)
	exactScope := func(item impactRepairQueueItem) bool {
		return len(paths) > 0 && len(paths) <= limit && item.Source == "verification_proof_ledger" &&
			item.CoverageStatus == impactCoverageUnverified && !command[item.ContractRef] &&
			len(item.Paths) == len(scope) && reviewContractScope(item, scope)
	}
	for _, item := range items {
		if item.Code == "behavior_contract_observation_missing" && item.EvidenceRef == "change_plan_behavior_contract" && exactScope(item) {
			primary[item.ContractRef] = true
		}
	}
	method := func(item impactRepairQueueItem) bool {
		return primary[item.ContractRef] && item.Code == types.VerificationProjectTestAssertionNotObservedReasonCode &&
			item.EvidenceRef == "project_test_observation:project_test_contract_refs" && exactScope(item)
	}
	seats := make([]impactRepairQueueItem, 0, len(items))
	index := make(map[string]int)
	for _, item := range items {
		ref := reviewBehaviorRef(item, scope)
		isMethod := method(item)
		if isMethod {
			ref = item.ContractRef
		}
		if _, ok := required[ref]; ok {
			if i, found := index[ref]; found {
				isContract := item.Source == "verification_proof_ledger" && item.EvidenceRef == "change_plan_behavior_contract"
				if (isMethod || isContract) && !method(seats[i]) {
					item.Priority = seats[i].Priority
					seats[i] = item
				}
				continue
			}
			index[ref] = len(seats)
		}
		seats = append(seats, item)
	}
	// A missing independent receipt still needs verification, but no probe
	// author can supply it. Break ties in favour of actionable obligations.
	if len(seats) > limit {
		slices.SortStableFunc(seats, func(a, b impactRepairQueueItem) int {
			if a.Priority != b.Priority {
				return cmp.Compare(a.Priority, b.Priority)
			}
			ac := command[reviewBehaviorRef(a, scope)]
			bc := command[reviewBehaviorRef(b, scope)]
			if ac == bc {
				return 0
			}
			if ac {
				return 1
			}
			return -1
		})
		seats = seats[:limit]
	}
	// Resolve producer-specific aliases before adding the explicit wire
	// reference. A patch finding with both fields set is not a native alias.
	for i, seat := range seats {
		if ref := reviewBehaviorRef(seat, scope); ref != "" {
			if _, ok := required[ref]; ok {
				seats[i].ContractRef = ref
			}
		}
	}
	return seats
}

// Verify-only can review an independent receipt. Neither a probe nor a
// test-file registration can produce one. Re-resolve queued rows after
// verification, including batches restored with pre-verification criteria.
func proofCriterionNeedsAuthor(row string, plan *types.ChangePlan, report *types.ChangeReport) bool {
	c, ok := types.ParseProofBehaviorCriterion(row)
	if !ok {
		return true
	}
	for _, contract := range types.ChangePlanVerificationBehaviorContracts(plan) {
		if contract.ID == c.Ref {
			return contract.CommandObservation == nil && contract.IndependentFunctions == nil && !types.BehaviorContractRefHasVerificationWitness(plan, report, c.Ref)
		}
	}
	return true
}
