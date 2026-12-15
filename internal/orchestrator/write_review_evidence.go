package orchestrator

import (
	"reflect"

	"github.com/hanchaoqun/codrax/internal/reportartifact"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A cumulative diff is not an execution plan. Resolve only the missing
// command rows against their original owner; never rebind the report to the
// synthetic ID, transfer a receipt, or replace unrelated cumulative findings.
func (o *Orchestrator) reconcileCumulativeCommandRows(run *types.WriteWorkflowRun, view *types.ChangePlan, report *types.ChangeReport, items []impactRepairQueueItem) []impactRepairQueueItem {
	source := o.busCtx.Mutable.ChangePlan()
	if source == nil || report == nil || report.IndependentExecution == nil || source.ID != report.PlanID ||
		!report.Passed || types.BehaviorContractVerificationStateConflict(source, report) {
		return items
	}
	// A valid seal alone does not identify the active attempt after a retry.
	active, ok := activeWorkflowBatch(run)
	if !ok || !isExactReportRef(active.VerifyRef) {
		return items
	}
	var attempt types.WriteWorkflowAttempt
	for i := len(active.Attempts) - 1; i >= 0; i-- {
		if active.Attempts[i].Kind == "verify" {
			attempt = active.Attempts[i]
			break
		}
	}
	if attempt.PlanID != source.ID || attempt.ReportID != active.VerifyRef || attempt.Status != "passed" {
		return items
	}
	receipt, _ := o.loadWorkflowAttemptReceipt(attempt)
	if !reportartifact.ReceiptMatchesReport(receipt, report) {
		return items
	}
	d, ok := types.ResolveVerificationDelivery(source)
	ids := o.writeFinalReportAppliedPlanIDs(run)
	root := verificationPhysicalRoot(o.busCtx.WorktreePath)
	if !ok || !d.Valid() || len(ids) != 1 || ids[0] != d.SourcePlanID || root == "" ||
		verificationPhysicalRoot(source.WorktreePath) != root || verificationPhysicalRoot(o.busCtx.RepoRoot) != root {
		return items
	}
	applied := o.loadDurablePlanArtifact(d.SourcePlanID)
	durable, ok := verificationSourcePlanDelivery(applied)
	if !ok || !verificationDeliveriesEqual(d, durable) || verificationPhysicalRoot(applied.WorktreePath) != root ||
		!tool.CurrentVerificationDeliveryMatches(o.busCtx, source.ID, d) {
		return items
	}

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
	out := make([]impactRepairQueueItem, 0, len(items))
	for _, item := range items {
		if item.Source == "verification_proof_ledger" && item.Kind == "behavior_contract" && item.Code == "independent_command_execution_not_observed" {
			r := rows[item.ContractRef]
			if r.Status == "satisfied" && r.ReasonCode == "independent_command_observed" {
				continue
			}
			if r.Status == "missing" && r.ReasonCode == "independent_command_assertion_unverified" {
				item.Code = r.ReasonCode
			}
		}
		out = append(out, item)
	}
	return out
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
			return contract.CommandObservation == nil && !types.BehaviorContractRefHasVerificationWitness(plan, report, c.Ref)
		}
	}
	return true
}
