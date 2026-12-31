package orchestrator

import (
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A historical method is not a fresh run. Prefer the selected verification;
// consult the original source only for an authorized probe-only follow-up.
func (o *Orchestrator) terminalNativeMethods(run *types.WriteWorkflowRun, zh bool) string {
	mu := o.busCtx.Mutable
	p, r := mu.ChangePlan(), mu.ChangeReport()
	if run == nil || run.RunID == "" || p == nil || r == nil || r.PlanID != p.ID ||
		r.Channel != types.ChangeReportChannelPostApplyVerify || types.BehaviorContractVerificationStateConflict(p, r) {
		return ""
	}
	if current := mu.WriteWorkflowRun(); current == nil || current.RunID != run.RunID {
		return ""
	}
	batch, ok := activeWorkflowBatch(run)
	if !ok && run.ActiveBatchID == "" && len(run.Batches) > 0 {
		batch = run.Batches[len(run.Batches)-1]
	}
	if batch.Status != types.WriteWorkflowBatchComplete {
		return ""
	}
	status := activeBatchLatestVerifyStatus(run, batch.ID)
	if !o.selectedReviewReport(batch, p.ID, status, r) {
		return ""
	}
	label := "Native test results"
	if zh {
		label = "项目测试结果"
	}
	rows := types.RenderNativeTestMethodResults(p, r, zh)
	if rows == "" && types.IsPersistedProofProbeOnlyPlan(p) && len(r.ExistingTestExecutions) == 0 {
		owner, first := o.terminalSourceReport(run, batch, p, r, status)
		rows = types.RenderNativeTestMethodResults(owner, first, zh)
		label = "Original verification · native test results"
		if zh {
			label = "原验证 · 项目测试结果"
		}
	}
	if rows == "" {
		return ""
	}
	return label + "\n\n" + rows
}

// The terminal may belong to a read-only plan with no probes at all.
// Only its selected, clean delivery can point back to the original output.
// Never look for a convenient successful attempt in the report directory.
func (o *Orchestrator) terminalProbeOutput(run *types.WriteWorkflowRun, zh bool) string {
	mu := o.busCtx.Mutable
	plan, report := mu.ChangePlan(), mu.ChangeReport()
	if plan == nil || report == nil || run == nil || run.RunID == "" || len(run.Batches) == 0 {
		return ""
	}
	if current := mu.WriteWorkflowRun(); current == nil || current.RunID != run.RunID {
		return ""
	}
	batch, ok := activeWorkflowBatch(run)
	if !ok && run.ActiveBatchID == "" {
		batch = run.Batches[len(run.Batches)-1]
	}
	if batch.Status != types.WriteWorkflowBatchComplete || len(batch.Attempts) == 0 {
		return ""
	}
	status := batch.Attempts[len(batch.Attempts)-1].Status
	if status != "passed" && status != "unverified" {
		return ""
	}
	if !changePlanIsReadOnlyProof(plan) && len(plan.VerificationProbes) == 0 {
		return ""
	}
	owner, initial := o.terminalSourceReport(run, batch, plan, report, status)
	if owner == nil {
		return ""
	}
	lines := probeOutputLines(owner, initial, zh)
	if owner.ID != plan.ID && types.IsPersistedProofProbeOnlyPlan(plan) {
		lines = append(lines, probeOutputLines(plan, report, zh)...)
	}
	if len(lines) == 0 {
		return ""
	}
	heading := "Observed probe output (untrusted data; not a return-value assertion or an independent command)"
	if zh {
		heading = "探针实际输出（仅为输出记录，不证明函数返回值，也不是独立命令结果）"
	}
	return heading + "\n\n    " + strings.Join(lines, "\n    ")
}

// A read-only follow-up may disclose neither inherited observations nor
// inherited requirements from a stale source selection.
func (o *Orchestrator) terminalSourceReport(run *types.WriteWorkflowRun, batch types.WriteWorkflowBatch, plan *types.ChangePlan, report *types.ChangeReport, status string) (*types.ChangePlan, *types.ChangeReport) {
	owner := o.reviewBatchSourceOwner(run, batch, plan, report, status)
	if owner == nil {
		return nil, nil
	}
	orig := workflowReportOwningBatch(run, owner.ID)
	attempt, ok := selectedWorkflowReportAttempt(run, owner.ID)
	if !ok || orig == nil || orig.Status != types.WriteWorkflowBatchComplete || attempt.Kind != "verify" || !isExactReportRef(attempt.ReportID) {
		return nil, nil
	}
	initial, _ := o.loadWorkflowAttemptReport(attempt)
	if !passedSymbolReport(owner, initial) || !o.selectedReviewReport(*orig, owner.ID, "passed", initial) {
		return nil, nil
	}
	return owner, initial
}

// An execution row proves only what this process printed, never which
// expression produced it. Authorize the complete stream a second time after
// loading the receipt, and do not present a review as another invocation.
func probeOutputLines(plan *types.ChangePlan, report *types.ChangeReport, zh bool) []string {
	d, ok := types.ResolveVerificationDelivery(plan)
	if !ok || !d.Valid() || !passedSymbolReport(plan, report) {
		return nil
	}
	label, stage := " stdout=", "original "
	if zh {
		label, stage = " 标准输出=", "原验证 "
	}
	if d.SourcePlanID != plan.ID {
		stage = "follow-up "
		if zh {
			stage = "追加验证 "
		}
	}
	var rows []string
	for _, probe := range types.ChangePlanVerificationProbes(plan) {
		if probe.ExpectsBaselineFailure || len(probe.ID) > 96 || len(probe.ExpectedStdout) != 1 || len(types.ResolveVerificationProbeTargetExecution(plan, probe, report).Paths) == 0 {
			continue
		}
		for _, cmd := range report.ExecutedCommands {
			e := cmd.ProbeExecution
			if cmd.Source != "pre_suite_verification_probe" || cmd.ReviewedProbeReportID != "" || cmd.Runner != "verification_probe" ||
				cmd.Framework != "python" || cmd.ExitCode != 0 || cmd.Outcome != types.ExecutedCommandOutcomeExecuted || e == nil ||
				e.TargetExecution == nil || e.TargetExecution.ProbeID != probe.ID || e.TargetExecution.SourceCommitSHA != d.AppliedCommitSHA {
				continue
			}
			if actual := types.ProbeDisplayStdout(probe, e.DisplayStdout); actual != "" {
				rows = append(rows, stage+strconv.Quote(probe.ID)+label+strconv.Quote(actual))
			}
		}
	}
	return rows
}
