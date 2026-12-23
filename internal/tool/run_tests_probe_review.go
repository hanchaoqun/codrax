package tool

import (
	"context"
	"os/exec"
	"reflect"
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
	used     atomic.Bool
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
	return context.WithValue(ctx, probeReviewKey{}, &probeReview{binding: b, reportID: reportID, report: report})
}

// Consume the grant once per dispatch, not once per probe or once per stage.
func claimProbeReview(ctx *types.BusContext, source string) *probeReview {
	r, _ := ctx.Context().Value(probeReviewKey{}).(*probeReview)
	if r == nil || source != "pre_suite_verification_probe" || r.used.Swap(true) {
		return nil
	}
	return r
}

// Reuse only a unique successful Python process whose changed owners were
// actually observed. A requested regression check travels as an indivisible
// pair. No previous aggregate verdict, native test or assertion authority crosses.
func (r *probeReview) execution(ctx *types.BusContext, plan *types.ChangePlan, probe types.VerificationProbe, source string, baselines map[string]types.ExecutedCommand) (verificationProbeRunResult, bool) {
	var empty verificationProbeRunResult
	if r == nil || ctx.Mode != types.ModeApply || ctx.PipelineStage != types.StageVerify || ctx.Context().Err() != nil ||
		source != "pre_suite_verification_probe" || probe.Language != "python" ||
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
		if probe.ExpectsBaselineFailure {
			old, ok := pairedBaseline(ctx, plan, probe, e, r.report)
			if !ok {
				return empty, false
			}
			old.ReviewedProbeReportID = r.reportID
			baselines[probe.ID] = old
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

// ProbeReviewMatchesSource is a consistency check, not a replay grant.
// The controller has selected both attempts and resolved target execution
// against each plan. A baseline has no changed-target receipt: join both
// processes by definition and recheck both physical trees before narrowing
// the remaining work to native assertions.
func ProbeReviewMatchesSource(ctx *types.BusContext, plan *types.ChangePlan, probe types.VerificationProbe, original, review *types.ChangeReport, sourceID string) bool {
	if ctx == nil || plan == nil || probe.Language != "python" || probe.ID == "" || sourceID == "" ||
		original == nil || review == nil || original.PlanID != plan.ID || review.PlanID != plan.ID {
		return false
	}
	definition := verificationProbeExecutionDigest(probe)
	type executions struct{ current, baseline types.ExecutedCommand }
	selectRows := func(report *types.ChangeReport, ref string) (executions, bool) {
		var out executions
		for _, cmd := range report.ExecutedCommands {
			e := cmd.ProbeExecution
			if e == nil {
				continue
			}
			if e.DefinitionSHA256 != definition {
				if e.TargetExecution != nil && e.TargetExecution.ProbeID == probe.ID {
					return out, false
				}
				continue
			}
			if cmd.ReviewedProbeReportID != ref || cmd.Runner != "verification_probe" || cmd.Framework != probe.Language {
				return out, false
			}
			cmd.ReviewedProbeReportID = ""
			switch cmd.Source {
			case "pre_suite_verification_probe":
				if out.current.ProbeExecution != nil || e.TargetExecution == nil || e.TargetExecution.ProbeID != probe.ID {
					return out, false
				}
				out.current = cmd
			case verificationProbeBaselineSource:
				if out.baseline.ProbeExecution != nil || e.TargetExecution != nil {
					return out, false
				}
				out.baseline = cmd
			default:
				return out, false
			}
		}
		return out, out.current.ProbeExecution != nil && (out.baseline.ProbeExecution != nil) == probe.ExpectsBaselineFailure
	}
	first, ok := selectRows(original, "")
	reviewed, matched := selectRows(review, sourceID)
	if !ok || !matched || !reflect.DeepEqual(first, reviewed) {
		return false
	}
	if probe.ExpectsBaselineFailure {
		_, ok = pairedBaseline(ctx, plan, probe, first.current.ProbeExecution, original)
	}
	return ok
}

func reviewedProbeSummary(cmd types.ExecutedCommand) string {
	if cmd.ReviewedProbeReportID == "" || cmd.ProbeExecution == nil {
		return ""
	}
	return "Reviewed prior probe execution " + cmd.ProbeExecution.ExecutionID + " from " + cmd.ReviewedProbeReportID + " (not rerun)."
}
