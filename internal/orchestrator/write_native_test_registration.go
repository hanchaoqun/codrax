package orchestrator

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Resolve the retained source from the live apply ledger, never from the new
// registration's self-described source. Restore must still find the original
// source artifact; an imported registration JSON alone is not authority.
func (o *Orchestrator) nativeTestRegistrationSource(prior *types.ChangePlan) (types.VerificationDeliverySnapshot, []types.WriteBehaviorContract, []string, error) {
	mu := o.busCtx.Mutable
	run := mu.WriteWorkflowRun()
	ids := o.writeFinalReportAppliedPlanIDs(run)
	if !activeBatchProofFollowupPurpose(run) || len(ids) != 1 {
		return types.VerificationDeliverySnapshot{}, nil, nil, fmt.Errorf("read-only registration requires exactly one live applied source")
	}
	active := writeflow.CurrentProofPlanningBatch(run, false)
	owner := workflowReportOwningBatch(run, ids[0])
	if active == nil || owner == nil || owner.ID == "" || owner.ID == active.ID {
		return types.VerificationDeliverySnapshot{}, nil, nil, fmt.Errorf("missing source for the current registration follow-up")
	}
	if sourceID, issued := writeflow.ProofFollowupSource(run, *active); !issued || sourceID != owner.ID {
		return types.VerificationDeliverySnapshot{}, nil, nil, fmt.Errorf("registration follow-up does not belong to the applied source")
	}
	source := o.loadDurablePlanArtifact(ids[0])
	if source == nil && prior != nil && prior.ID == ids[0] {
		source = prior
	}
	delivery, ok := verificationSourcePlanDelivery(source)
	if !ok {
		return delivery, nil, nil, fmt.Errorf("original applied source artifact is unavailable")
	}
	if prior != nil && prior.ID == ids[0] {
		other, valid := verificationSourcePlanDelivery(prior)
		if !valid || !verificationDeliveriesEqual(delivery, other) {
			return delivery, nil, nil, fmt.Errorf("source delivery identities conflict")
		}
	}
	retired := map[string]bool{}
	for _, row := range mu.BehaviorContractTombstoneLedger() {
		retired[row.ID] = true
	}
	var contracts []types.WriteBehaviorContract
	byID := map[string]string{}
	for _, contract := range types.ChangePlanVerificationBehaviorContracts(source) {
		if retired[contract.ID] {
			continue
		}
		body, _ := json.Marshal(contract)
		byID[contract.ID] = string(body)
		contracts = append(contracts, contract)
	}
	// A new/rebased requirement needs ordinary planning, not a read-only
	// registration against old source requirements that happen to share IDs.
	for _, contract := range mu.ProjectBehaviorContractGeneration(nil, nil).Contracts {
		body, _ := json.Marshal(contract)
		if byID[contract.ID] != string(body) {
			return delivery, nil, nil, fmt.Errorf("active contract definition differs from retained source")
		}
	}
	if len(contracts) == 0 {
		return delivery, nil, nil, fmt.Errorf("no active retained source contracts")
	}
	return delivery, contracts, types.ChangePlanVerificationTargetPaths(source, run), nil
}

func (o *Orchestrator) nativeTestRegistrationRoot() (string, error) {
	root, err := filepath.EvalSymlinks(o.busCtx.RepoRoot)
	if err != nil {
		return "", err
	}
	return filepath.Abs(root)
}

func (o *Orchestrator) prepareNativeTestRegistration(prior *types.ChangePlan) {
	mu := o.busCtx.Mutable
	mu.RevokeNativeTestRegistrationAuthorization()
	delivery, contracts, targets, err := o.nativeTestRegistrationSource(prior)
	if err != nil {
		return
	}
	root, err := o.nativeTestRegistrationRoot()
	if err != nil {
		return
	}
	if mu.AuthorizeNativeTestRegistration(root, delivery, contracts, targets) != nil {
		return
	}
	report := mu.ChangeReport()
	retry := prior == nil && report == nil
	if retry {
		prior, report = o.pendingRegistrationReview(delivery.SourcePlanID)
	}
	restrict := o.reviewExecutedAllTargets(prior, report, targets, retry)
	if report == nil || report.PlanID != delivery.SourcePlanID || retry && !restrict {
		report = o.loadWriteFinalReportChangeReport(delivery.SourcePlanID)
	}
	if grant := mu.NativeTestRegistrationAuthorization(); grant != nil {
		mu.InstallNativeTestRegistrationIdentity(grant.ID, report)
		if restrict {
			mu.RestrictToNativeAssertionRepair(grant.ID, prior, report)
		}
	}
}

// An empty planning round clears both inputs. Reopen only the selected
// verify-only predecessor of the still-unplanned batch, not the source's
// earlier passing report. The ordinary execution checks still apply.
func (o *Orchestrator) pendingRegistrationReview(sourceID string) (*types.ChangePlan, *types.ChangeReport) {
	mu := o.busCtx.Mutable
	run := mu.WriteWorkflowRun()
	active := writeflow.PendingControllerProofPlanBatch(run)
	if active == nil || len(active.DependsOn) != 1 || activeBatchHasVerifyFailureHandoff(mu, active.ID) ||
		writeWorkflowActiveBatchHasFailedVerify(run) {
		return nil, nil
	}
	review := activeWorkflowBatchForUpdate(run, active.DependsOn[0])
	if review == nil || len(review.Attempts) == 0 {
		return nil, nil
	}
	attempt := review.Attempts[len(review.Attempts)-1]
	if attempt.Kind != "verify" || attempt.PlanID != sourceID || !isExactReportRef(attempt.ReportID) || attempt.ReportID != review.VerifyRef {
		return nil, nil
	}
	report, _ := o.loadWorkflowAttemptReport(attempt)
	return o.loadDurablePlanArtifact(sourceID), report
}

// Only narrow the second, explicitly issued hop after a completed review.
// A missing report, a stale reference or a real execution gap keeps the
// normal probe and registration choices. The review is not a new verdict.
func (o *Orchestrator) reviewExecutedAllTargets(plan *types.ChangePlan, report *types.ChangeReport, targets []string, retry bool) bool {
	run := o.busCtx.Mutable.WriteWorkflowRun()
	active := writeflow.CurrentProofPlanningBatch(run, false)
	if active == nil || len(active.DependsOn) != 1 || plan == nil || plan.PatchEffect == nil ||
		report == nil || len(targets) == 0 || len(plan.VerificationProbes) == 0 ||
		!slices.Equal(targets, active.ExpectedPaths) || !slices.Equal(targets, planSourceRepairPaths(plan, 0)) {
		return false
	}
	review := activeWorkflowBatchForUpdate(run, active.DependsOn[0])
	if review == nil || review.PlanID != "" || review.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly ||
		review.Status != types.WriteWorkflowBatchComplete || !slices.Equal(review.ExpectedPaths, targets) ||
		len(review.Attempts) == 0 || review.Attempts[len(review.Attempts)-1].ReasonCode != "verification_proof_incomplete" {
		return false
	}
	matches := tool.CurrentVerificationDeliveryMatches
	if retry {
		matches = tool.PendingRegistrationDeliveryMatches
	}
	owner := o.reviewBatchSourceOwnerWithDelivery(run, *review, plan, report, "unverified", matches)
	if !sameReviewDeclarations(owner, plan) || owner.ID != plan.ID {
		return false
	}
	// A reviewed row alone is not an original execution. Rejoin it to
	// the exact selected source attempt before restricting a later dispatch.
	batch := workflowReportOwningBatch(run, owner.ID)
	attempt, ok := selectedWorkflowReportAttempt(run, owner.ID)
	if !ok || batch == nil || !isExactReportRef(attempt.ReportID) {
		return false
	}
	original, _ := o.loadWorkflowAttemptReport(attempt)
	if original == nil || !original.Passed || !o.selectedReviewReport(*batch, owner.ID, "passed", original) {
		return false
	}
	for _, probe := range types.ChangePlanVerificationProbes(plan) {
		if !types.VerificationProbeUsesExecutionOnlyWitness(probe.Language) || probe.ExpectsBaselineFailure ||
			len(types.ResolveVerificationProbeTargetExecution(plan, probe, report).Paths) == 0 ||
			len(types.ResolveVerificationProbeTargetExecution(owner, probe, original).Paths) == 0 {
			return false
		}
		for _, cmd := range report.ExecutedCommands {
			e := cmd.ProbeExecution
			if e == nil || e.TargetExecution == nil || e.TargetExecution.ProbeID != probe.ID {
				continue
			}
			if cmd.ReviewedProbeReportID != attempt.ReportID || !slices.ContainsFunc(original.ExecutedCommands, func(c types.ExecutedCommand) bool {
				return c.ReviewedProbeReportID == "" && reflect.DeepEqual(c.ProbeExecution, e)
			}) {
				return false
			}
		}
	}
	for _, path := range targets {
		if reviewExecutedTarget(owner, report, "path:"+path, path, "", "") == nil {
			return false
		}
	}
	return true
}

func (o *Orchestrator) authorizeNativeTestRegistrationVerification(plan *types.ChangePlan) error {
	mu := o.busCtx.Mutable
	mu.RevokeNativeTestRegistrationExecution()
	if plan == nil || (plan.NativeTestRegistration == nil && plan.PersistenceKind != types.PlanPersistenceNativeTestRegistration) {
		return nil
	}
	if o.skipVerify {
		return fmt.Errorf("read-only test registration cannot be completed with verification skipped")
	}
	delivery, contracts, _, err := o.nativeTestRegistrationSource(nil)
	if err != nil {
		return err
	}
	root, err := o.nativeTestRegistrationRoot()
	if err != nil {
		return err
	}
	return mu.AuthorizeNativeTestRegistrationExecution(plan, root, delivery, contracts)
}

func changePlanIsReadOnlyProof(plan *types.ChangePlan) bool {
	return changePlanIsProofProbeOnly(plan) || types.IsPersistedNativeTestRegistrationPlan(plan)
}

// A missing native declaration does not make assertion proof impossible when
// the controller can offer the existing read-only registration lane. This only
// routes bounded planning; the planning dispatch still mints a fresh grant,
// requires delivered reads, and execution revalidates source bytes and identity.
func (o *Orchestrator) verificationProofPlanningFollowupDecision(run *types.WriteWorkflowRun, plan *types.ChangePlan, report *types.ChangeReport) (*writeflow.WriteBatchPlan, bool) {
	registrationAvailable := false
	if o != nil && o.busCtx != nil && o.busCtx.Mutable != nil {
		if delivery, _, _, err := o.nativeTestRegistrationSource(plan); err == nil {
			registrationAvailable = types.NativeTestRegistrationSourceIdentitiesAvailable(delivery.SourcePlanID, report)
		}
	}
	return verificationProofProbePlanningFollowupDecisionWithCapability(run, plan, report, func(language string) bool {
		return plan != nil && tool.VerificationProbeRuntimeAvailable(language, plan.WorktreePath)
	}, registrationAvailable, o)
}
