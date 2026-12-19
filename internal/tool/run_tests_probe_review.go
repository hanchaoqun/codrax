package tool

import (
	"context"
	"os/exec"
	"slices"
	"sync/atomic"

	"github.com/hanchaoqun/codrax/internal/types"
)

// ProbeReviewSource is a one-hop capability, not a persisted execution cache.
// Only the run_tests producer can populate it. A report loaded from disk,
// even one with internally consistent execution hashes, cannot create it.
type ProbeReviewSource struct {
	last atomic.Pointer[probeReviewBinding]
}

type probeReviewBinding struct {
	run, batch, scope, report string
}

type probeCaptureKey struct{}
type probeReviewKey struct{}

type probeReview struct {
	binding  *probeReviewBinding
	reportID string
	report   *types.ChangeReport
}

func WithProbeReviewSource(ctx context.Context) (context.Context, *ProbeReviewSource) {
	s := new(ProbeReviewSource)
	return context.WithValue(ctx, probeCaptureKey{}, s), s
}

func probeReviewScope(ctx *types.BusContext, plan *types.ChangePlan) string {
	d, ok := types.ResolveVerificationDelivery(plan)
	fingerprint := types.PlanFingerprint(plan)
	if !ok || fingerprint == "" || d.SourcePlanID != plan.ID || !d.Valid() {
		return ""
	}
	return verificationProbeExecutionDigest([]any{
		fingerprint, d, ctx.RepoRoot, ctx.MainRepoRoot, types.ChangePlanVerificationTargetPaths(plan, ctx.Mutable.WriteWorkflowRun()),
		types.ChangePlanVerificationBehaviorContracts(plan), types.ChangePlanVerificationProjectTestObservations(plan),
		types.ChangePlanVerificationProbes(plan),
	})
}

func recordProbeReviewSource(ctx *types.BusContext, report *types.ChangeReport) {
	s, _ := ctx.Context().Value(probeCaptureKey{}).(*ProbeReviewSource)
	if s == nil {
		return
	}
	s.last.Store(nil)
	plan, run := ctx.Mutable.ChangePlan(), ctx.Mutable.WriteWorkflowRun()
	if ctx.Mode != types.ModeApply || ctx.PipelineStage != types.StageVerify || ctx.Context().Err() != nil ||
		plan == nil || run == nil || run.RunID == "" || run.ActiveBatchID == "" || report == nil ||
		report.PlanID != plan.ID || report.Channel != types.ChangeReportChannelPostApplyVerify ||
		!report.Passed || report.VerificationStatus != types.VerificationStatusPassed || report.FailureKind != "" ||
		report.WorktreeAudit == nil || report.WorktreeAudit.Status != types.VerificationWorktreeAuditClean {
		return
	}
	s.last.Store(&probeReviewBinding{run.RunID, run.ActiveBatchID, probeReviewScope(ctx, plan), verificationProbeExecutionDigest(report)})
}

func (s *ProbeReviewSource) Review(ctx context.Context, runID, batchID, reportID string, report *types.ChangeReport) context.Context {
	b := s.last.Swap(nil)
	if b == nil || b.run != runID || b.batch != batchID || b.scope == "" || b.report == "" ||
		reportID == "" || report == nil || b.report != verificationProbeExecutionDigest(report) {
		return ctx
	}
	return context.WithValue(ctx, probeReviewKey{}, probeReview{b, reportID, report})
}

// Reuse only a unique successful Python process whose changed owners were
// actually observed. No previous verdict, native test, output, baseline or
// assertion authority crosses into the new verification.
func reviewedProbeExecution(ctx *types.BusContext, plan *types.ChangePlan, probe types.VerificationProbe, source string) (verificationProbeRunResult, bool) {
	var empty verificationProbeRunResult
	r, ok := ctx.Context().Value(probeReviewKey{}).(probeReview)
	if !ok || ctx.Mode != types.ModeApply || ctx.PipelineStage != types.StageVerify || ctx.Context().Err() != nil ||
		source != "pre_suite_verification_probe" || probe.ExpectsBaselineFailure || probe.Language != "python" ||
		r.binding.scope != probeReviewScope(ctx, plan) || r.binding.report != verificationProbeExecutionDigest(r.report) {
		return empty, false
	}
	targets, families := recognizedChangedSourcePaths(types.ChangePlanVerificationTargetPaths(plan, ctx.Mutable.WriteWorkflowRun()))
	paths := verificationProbeChangedTargetPaths(probe, targets, families)
	slices.Sort(paths)
	if len(paths) == 0 || !slices.Equal(paths, types.ResolveVerificationProbeTargetExecution(plan, probe, r.report).Paths) {
		return empty, false
	}
	var rows []types.TestResult
	for _, row := range r.report.TestResults {
		if row.Suite == "verification_probe/python" && row.AssertionID == probe.ID {
			rows = append(rows, row)
		}
	}
	if len(rows) != 1 || !rows[0].Passed {
		return empty, false
	}
	for _, cmd := range r.report.ExecutedCommands {
		e := cmd.ProbeExecution
		if cmd.Source != source || cmd.Runner != "verification_probe" || cmd.Framework != probe.Language ||
			cmd.Outcome != types.ExecutedCommandOutcomeExecuted || cmd.ExitCode != 0 || cmd.ReviewedProbeReportID != "" || e == nil ||
			e.TargetExecution == nil || e.TargetExecution.ProbeID != probe.ID {
			continue
		}
		wd, _, err := resolveVerificationProbeWorkingDir(ctx.RepoRoot, probe.WorkingDir, probe.Language)
		if err != nil || wd != e.WorkingDir {
			return empty, false
		}
		executable, err := exec.LookPath(pythonRuntimeInterpreter(ctx.RepoRoot, ctx.MainRepoRoot, wd))
		d, ok := types.ResolveVerificationDelivery(plan)
		if err != nil || executable != e.Executable || !ok || e.TargetExecution.SourceCommitSHA != d.AppliedCommitSHA ||
			!CurrentVerificationDeliveryMatches(ctx, plan.ID, d) {
			return empty, false
		}
		cmd.ReviewedProbeReportID = r.reportID
		return verificationProbeRunResult{
			Report:   &types.ChangeReport{TestResults: rows, Passed: true},
			Commands: []types.ExecutedCommand{cmd},
			Output:   reviewedProbeSummary(cmd),
		}, true
	}
	return empty, false
}

func reviewedProbeSummary(cmd types.ExecutedCommand) string {
	if cmd.ReviewedProbeReportID == "" || cmd.ProbeExecution == nil {
		return ""
	}
	return "Reviewed prior probe execution " + cmd.ProbeExecution.ExecutionID + " from " + cmd.ReviewedProbeReportID + " (not rerun)."
}
