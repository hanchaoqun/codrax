package orchestrator

import (
	"context"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// A follow-up may review the original producer's live grant once, never a
// cache reconstructed from a persisted report. The intervening review is
// not itself the owner, and a new verification must not inherit via a retry.
func (o *Orchestrator) inheritedProbeContext(ctx context.Context, run *types.WriteWorkflowRun, active types.WriteWorkflowBatch, plan *types.ChangePlan, grant *tool.ProbeReviewSource) context.Context {
	if grant == nil || active.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly ||
		active.PlanID != plan.ID || !types.IsPersistedProofProbeOnlyPlan(plan) || len(active.DependsOn) != 1 {
		return ctx
	}
	d, ok := types.ResolveVerificationDelivery(plan)
	if !ok || !d.Valid() {
		return ctx
	}
	id, issued := writeflow.ProofFollowupSource(run, active)
	owner := workflowReportOwningBatch(run, d.SourcePlanID)
	if !issued || owner == nil || owner.ID != id || owner.Status != types.WriteWorkflowBatchComplete {
		return ctx
	}
	attempt, ok := selectedWorkflowReportAttempt(run, d.SourcePlanID)
	if !ok || attempt.Kind != "verify" || attempt.Status != "passed" {
		return ctx
	}
	source := o.loadDurablePlanArtifact(d.SourcePlanID)
	report, _ := o.loadWorkflowAttemptReport(attempt)
	if source == nil || report == nil || !o.selectedReviewReport(*owner, source.ID, "passed", report) {
		return ctx
	}
	return grant.ReviewInherited(ctx, run.RunID, owner.ID, attempt.ReportID, source, report)
}

// The ordinary proof profile deliberately selects one report per plan.
// "Called once" is different: every actual attempt in this delivery counts,
// including earlier failures and review batches without a batch PlanID.
// Load only typed references, never the mutable latest-report alias.
func (o *Orchestrator) callerHistory(run *types.WriteWorkflowRun, plan *types.ChangePlan) types.VerificationCallerHistory {
	var history types.VerificationCallerHistory
	if o == nil || o.busCtx == nil || run == nil || plan == nil || plan.WriteAnalysisIR == nil {
		return history
	}
	if selected, _ := types.RequestedCallerObservations(plan.WriteAnalysisIR.Request); len(selected) == 0 {
		return history
	}
	d, ok := types.ResolveVerificationDelivery(plan)
	if !ok {
		return history
	}
	plans := map[string]*types.ChangePlan{plan.ID: plan}
	for _, batch := range run.Batches {
		for _, a := range batch.Attempts {
			if a.Kind != "verify" {
				continue
			}
			p, found := plans[a.PlanID]
			if !found && a.PlanID != "" {
				p = o.loadDurablePlanArtifact(a.PlanID)
				plans[a.PlanID] = p
			}
			if p == nil {
				history.Incomplete = true
				continue
			}
			candidate, valid := types.ResolveVerificationDelivery(p)
			if !valid || !verificationDeliveriesEqual(candidate, d) {
				continue
			}
			r, _ := o.loadWorkflowAttemptReport(a)
			if r == nil {
				history.Incomplete = true
				continue
			}
			item := types.VerificationProofArtifact{Plan: p, Report: r}
			if p.ID == d.SourcePlanID && p.ID != plan.ID && batch.PlanID == p.ID &&
				batch.Status == types.WriteWorkflowBatchComplete && a.Status == "passed" &&
				o.selectedReviewReport(batch, p.ID, "passed", r) {
				history.Selected = append(history.Selected, item)
			} else {
				history.Attempts = append(history.Attempts, item)
			}
		}
	}
	return history
}
