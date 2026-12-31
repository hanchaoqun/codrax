package orchestrator

import (
	"slices"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tool/repomap"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

func passedSymbolReport(plan *types.ChangePlan, report *types.ChangeReport) bool {
	return report != nil && report.Passed && report.PlanID == plan.ID && report.Channel == types.ChangeReportChannelPostApplyVerify && report.NormalizeVerificationStatus() == types.VerificationStatusPassed && !types.BehaviorContractVerificationStateConflict(plan, report)
}

// The selected follow-up executed the changed function on the original
// delivery. Project *only* the matching execution obligations for the final
// ledger. Do not restamp the original report or grant behavior coverage.
func (o *Orchestrator) projectProbeSymbolExecution(run *types.WriteWorkflowRun, plan *types.ChangePlan, report *types.ChangeReport, artifacts []types.VerificationProofArtifact) {
	if !types.IsPersistedProofProbeOnlyPlan(plan) || plan.Status != types.PlanStatusApplied || o.busCtx == nil || !activeBatchProofFollowupPurpose(run) {
		return
	}
	active, ok := activeWorkflowBatch(run)
	if !ok || active.PlanID != plan.ID || active.Status != types.WriteWorkflowBatchComplete || active.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly ||
		!passedSymbolReport(plan, report) {
		return
	}
	// The latest selected proof must still be authoritative on this worktree.
	status := "passed"
	if attempt, ok := selectedWorkflowReportAttempt(run, plan.ID); ok && attempt.Status == "unverified" && attempt.ReasonCode == "verification_proof_incomplete" {
		status = attempt.Status
	}
	applied := o.reviewSourceOwner(run, plan, report, status)
	o.projectSelectedExecutions(run, plan, report, artifacts, applied)
}

// During verification there is no persisted selection for this attempt yet.
// Only use the current runner's receipt here, not a prior successful retry.
func (o *Orchestrator) currentJoinedProof(run *types.WriteWorkflowRun, plan *types.ChangePlan, report *types.ChangeReport) []types.VerificationProofArtifact {
	active, ok := activeWorkflowBatch(run)
	if !ok || !types.IsPersistedProofProbeOnlyPlan(plan) || active.Status != types.WriteWorkflowBatchVerifying || active.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly || active.PlanID != plan.ID || !passedSymbolReport(plan, report) {
		return nil
	}
	applied := o.liveReviewOwner(run, plan, tool.CurrentVerificationDeliveryMatches)
	if applied == nil {
		return nil
	}
	a, ok := selectedWorkflowReportAttempt(run, applied.ID)
	if !ok {
		return nil
	}
	original, _ := o.loadWorkflowAttemptReport(a)
	arts := []types.VerificationProofArtifact{{Plan: applied, Report: original}}
	if !o.projectSelectedExecutions(run, plan, report, arts, applied) {
		return nil
	}
	return arts
}

func (o *Orchestrator) projectSelectedExecutions(run *types.WriteWorkflowRun, plan *types.ChangePlan, report *types.ChangeReport, artifacts []types.VerificationProofArtifact, applied *types.ChangePlan) (joined bool) {
	if applied == nil {
		return
	}
	var source *types.VerificationProofArtifact
	for i, a := range artifacts {
		if a.Plan != nil && a.Plan.ID == applied.ID {
			if source != nil {
				return
			}
			source = &artifacts[i]
		}
	}
	if source == nil || !passedSymbolReport(source.Plan, source.Report) {
		return
	}
	owner := source.Plan
	batch := workflowReportOwningBatch(run, owner.ID)
	if batch == nil || batch.Status != types.WriteWorkflowBatchComplete || !o.selectedReviewReport(*batch, owner.ID, "passed", source.Report) {
		return
	}
	delivery, ok := types.ResolveVerificationDelivery(plan)
	original, valid := verificationSourcePlanDelivery(owner)
	if !ok || !valid || !verificationDeliveriesEqual(original, delivery) || owner.WorktreePath != plan.WorktreePath {
		return
	}
	impact, review := owner.ImpactAnalysis, owner.PatchReview
	if review == nil || review.HardBlock || review.Status == "failed" || impact == nil || impact.PlanID != owner.ID || review.PlanID != owner.ID ||
		impact.PatchEffectID != owner.PatchEffect.RecordID || review.PatchEffectID != owner.PatchEffect.RecordID || review.DiffFingerprint != owner.PatchEffect.DiffFingerprint {
		return
	}
	active, _ := activeWorkflowBatch(run)
	if id, ok := writeflow.AddressedProofSource(run, active); ok && id == batch.ID {
		joined = source.BindJoinedProbeExecution(plan, report, func(path, sha string) bool { return sha != "" && reviewSourceDigest(owner, path, sha) == sha })
	}

	// Both producers must identify a single matching row. Preserve the
	// original warning and all unrelated findings on the historical plan.
	a, r := *impact, *review
	a.VerificationTargets = slices.Clone(impact.VerificationTargets)
	r.Findings = slices.Clone(review.Findings)
	changed := false
	aliases := make(map[string]string)
	files := map[string]*repomap.FileInfo{}
	targets := map[string]*types.VerificationProbeTargetExecutionTarget{}
	for i, f := range review.Findings {
		if f.Relation != "patch_hunk" || f.Strength != "precise" {
			continue
		}
		j := pendingSymbolTarget(impact, review, f, "impact_engine")
		if j < 0 || impact.VerificationTargets[j].ProbeID != "" {
			continue
		}
		if _, seen := files[f.Path]; !seen {
			files[f.Path], targets[f.Path] = reviewExecutionFile(plan, report, f.Path)
		}
		fn := reviewProofFunction(plan, report, f, files[f.Path], targets[f.Path])
		if fn == nil && joined {
			fn = reviewProofFunction(owner, source.Report, f, files[f.Path], nil)
			if fn != nil && !source.JoinedSourceFunction(f.Path, fn.Name) {
				continue
			}
		}
		if fn == nil {
			continue
		}
		a.VerificationTargets[j].CoverageStatus = impactCoverageVerified
		r.Findings[i].CoverageStatus = types.PatchReviewCoverageVerified
		changed = true
		resolveExecutedAlias(owner, plan, files[f.Path], fn, &a, &r, aliases)
	}
	if !changed {
		return
	}
	summary := types.SummarizePatchReviewCoverage(r)
	r.CoverageSummary = &summary
	projected := *owner
	projected.ImpactAnalysis, projected.PatchReview = &a, &r
	source.Plan = &projected
	source.ExecutedAliases = aliases
	return
}

func reviewProofFunction(plan *types.ChangePlan, report *types.ChangeReport, f types.PatchReviewFinding, file *repomap.FileInfo, whole *types.VerificationProbeTargetExecutionTarget) *repomap.Symbol {
	if file == nil {
		return nil
	}
	if whole != nil {
		return executedReviewFunction(f, file, whole)
	}
	// Two independent probes may have exercised disjoint functions. Recheck
	// the exact declaration and current bytes, never synthesize a file hit.
	fn := declaredReviewFunction(f, file)
	if fn == nil || fn.Kind != "function" || file.RelPath != f.Path || file.Hash == "" {
		return nil
	}
	hash := reviewSourceDigest(plan, f.Path, file.Hash)
	if hash == "" || !types.NamedProbeFunctionExecuted(plan, report, f.Path, hash, fn.Name, fn.Line, fn.EndLine) {
		return nil
	}
	return fn
}

// A bare declaration has no source address. Transfer it only as a unique
// alias of an independently witnessed graph target. Both probes must have
// declared that same path/name pair; neither probe ID replaces the other.
func resolveExecutedAlias(source, plan *types.ChangePlan, file *repomap.FileInfo, fn *repomap.Symbol, a *types.ImpactAnalysisResult, r *types.PatchReviewRecord, aliases map[string]string) {
	for _, p := range []*types.ChangePlan{source, plan} {
		if !slices.Equal(planSourceRepairPaths(p, 0), []string{file.RelPath}) {
			return
		}
	}
	for i := range file.Symbols {
		if file.Symbols[i].Name == fn.Name && &file.Symbols[i] != fn {
			return
		}
	}
	old := uniqueAliasProbe(source, fn)
	if old == "" || uniqueAliasProbe(plan, fn) == "" {
		return
	}
	for i, f := range r.Findings {
		if f.Relation != "symbol_ref" || f.Strength != "declared" || f.Path != "" || f.SubjectSymbol != fn.Name || f.EvidenceRef != fn.Name {
			continue
		}
		j := pendingSymbolTarget(a, r, f, "verification_probe")
		if j >= 0 && a.VerificationTargets[j].ProbeID == old {
			aliases[fn.Name] = file.RelPath
			r.Findings[i].CoverageStatus = types.PatchReviewCoverageVerified
			a.VerificationTargets[j].CoverageStatus = impactCoverageVerified
		}
	}
}

func uniqueAliasProbe(plan *types.ChangePlan, fn *repomap.Symbol) string {
	var id string
	for _, probe := range plan.VerificationProbes {
		for _, ref := range probe.ChangedSymbolRefs {
			if ref != fn.Name {
				continue
			}
			if id != "" || probe.ID == "" || !types.VerificationProbeLanguageIsPython(probe.Language) || !slices.Contains(probe.ChangedSymbolRefs, "path:"+fn.File) {
				return ""
			}
			id = probe.ID
		}
	}
	return id
}

func pendingSymbolTarget(impact *types.ImpactAnalysisResult, review *types.PatchReviewRecord, f types.PatchReviewFinding, producer string) int {
	if f.Code != "changed_symbol_without_probe_coverage" || f.Category != types.PatchReviewCategorySemanticCoverage || f.ImpactKind != "changed_symbol" || f.SubjectSymbol == "" || f.RelatedPath != "" || f.CoverageStatus != types.PatchReviewCoverageUnverified || (f.SourceStage != "" && f.SourceStage != "patch_review") {
		return -1
	}
	count := 0
	for _, other := range review.Findings {
		if other.ImpactKind == f.ImpactKind && other.Path == f.Path && other.SubjectSymbol == f.SubjectSymbol {
			count++
		}
	}
	if count != 1 {
		return -1
	}
	index := -1
	for i, t := range impact.VerificationTargets {
		if t.Kind != f.ImpactKind || t.Path != f.Path || t.Symbol != f.SubjectSymbol {
			continue
		}
		if index != -1 || t.Source != producer || t.Strength != f.Strength || t.EvidenceRef != f.EvidenceRef || t.CoverageStatus != impactCoverageUnverified || t.RelatedPath != "" || t.ContractRef != "" {
			return -1
		}
		index = i
	}
	return index
}
