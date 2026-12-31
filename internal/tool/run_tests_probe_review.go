package tool

import (
	"context"
	"os/exec"
	"reflect"
	"strings"
	"sync/atomic"

	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// ProbeReviewSource is a one-hop capability, not a persisted execution cache.
// Only the run_tests producer can populate it. A report loaded from disk,
// even one with internally consistent execution hashes, cannot create it.
type ProbeReviewSource struct {
	last        atomic.Pointer[probeReviewBinding]
	inheritance atomic.Pointer[probeReviewBinding]
	inherited   bool
}

type probeReviewBinding struct {
	run, batch, scope, report string
}

type probeCaptureKey struct{}
type probeReviewKey struct{}

type probeReview struct {
	binding  *probeReviewBinding
	owner    *types.ChangePlan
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
	s.inheritance.Store(nil)
	plan, run := ctx.Mutable.ChangePlan(), ctx.Mutable.WriteWorkflowRun()
	if ctx.Mode != types.ModeApply || ctx.PipelineStage != types.StageVerify || ctx.Context().Err() != nil ||
		plan == nil || run == nil || run.RunID == "" || run.ActiveBatchID == "" || report == nil ||
		report.PlanID != plan.ID || report.Channel != types.ChangeReportChannelPostApplyVerify ||
		!report.Passed || report.VerificationStatus != types.VerificationStatusPassed || report.FailureKind != "" ||
		report.WorktreeAudit == nil || report.WorktreeAudit.Status != types.VerificationWorktreeAuditClean {
		return
	}
	b := &probeReviewBinding{run.RunID, run.ActiveBatchID, probeReviewScope(ctx, plan), verificationProbeExecutionDigest(report)}
	s.last.Store(b)
	s.inheritance.Store(b)
}

func (s *ProbeReviewSource) Review(ctx context.Context, runID, batchID, reportID string, report *types.ChangeReport) context.Context {
	if s == nil || s.inherited {
		return ctx
	}
	return s.review(ctx, runID, batchID, reportID, nil, report)
}

// Inheritance transfers the producer's separate, single-use proof-only
// capability. Neither a persisted report nor the intermediate verify-only
// dispatch can mint it or pass it on again.
func (s *ProbeReviewSource) Inheritance() *ProbeReviewSource {
	if s == nil || s.inherited {
		return nil
	}
	b := s.inheritance.Swap(nil)
	if b == nil || b.scope == "" || b.report == "" {
		return nil
	}
	child := &ProbeReviewSource{inherited: true}
	child.last.Store(b)
	return child
}

// ReviewInherited refers directly to the selected applied owner's report,
// never to a subsequent review of it. Only inherited declarations qualify.
func (s *ProbeReviewSource) ReviewInherited(ctx context.Context, runID, batchID, reportID string, owner *types.ChangePlan, report *types.ChangeReport) context.Context {
	if s == nil || !s.inherited || owner == nil {
		return ctx
	}
	return s.review(ctx, runID, batchID, reportID, owner, report)
}

func (s *ProbeReviewSource) review(ctx context.Context, runID, batchID, reportID string, owner *types.ChangePlan, report *types.ChangeReport) context.Context {
	b := s.last.Swap(nil)
	if b == nil || b.run != runID || b.batch != batchID || b.scope == "" || b.report == "" ||
		reportID == "" || report == nil || b.report != verificationProbeExecutionDigest(report) {
		return ctx
	}
	return context.WithValue(ctx, probeReviewKey{}, &probeReview{binding: b, owner: owner, reportID: reportID, report: report})
}

// Consume the grant once per dispatch, not once per probe or once per stage.
func claimProbeReview(ctx *types.BusContext, source string) *probeReview {
	r, _ := ctx.Context().Value(probeReviewKey{}).(*probeReview)
	if r == nil || source != "pre_suite_verification_probe" || r.used.Swap(true) {
		return nil
	}
	return r
}

// Bind the consuming batch to the exact physical source without transferring
// execution ownership. The current plan owns all its own probes, even where
// the ID, code or symbol happens to overlap an earlier declaration.
func (r *probeReview) inheritedProbe(ctx *types.BusContext, plan *types.ChangePlan, probe types.VerificationProbe) (types.VerificationProbe, bool) {
	var none types.VerificationProbe
	run := ctx.Mutable.WriteWorkflowRun()
	if run == nil || run.RunID != r.binding.run || run.ActiveBatchID == "" ||
		!types.IsPersistedProofProbeOnlyPlan(plan) || plan.Status == types.PlanStatusRejected || plan.Status == types.PlanStatusMerged ||
		plan.PatchEffect != nil || plan.WorktreePath == "" || plan.WorktreePath != r.owner.WorktreePath {
		return none, false
	}
	var active, origin *types.WriteWorkflowBatch
	for i := range run.Batches {
		b := &run.Batches[i]
		if b.ID == r.binding.batch {
			if origin != nil || b.PlanID != r.owner.ID || b.VerifyRef != r.reportID {
				return none, false
			}
			origin = b
		}
		if b.ID == run.ActiveBatchID {
			if active != nil || b.PlanID != plan.ID {
				return none, false
			}
			active = b
		}
	}
	if active == nil || origin == nil || active.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly {
		return none, false
	}
	source, issued := writeflow.ProofFollowupSource(run, *active)
	old, valid := types.VerificationDeliverySnapshotFromAppliedPlan(r.owner)
	now, ok := types.ResolveVerificationDelivery(plan)
	if !issued || source != r.binding.batch || !valid || !ok || !now.Equal(old) {
		return none, false
	}
	for _, p := range plan.VerificationProbes {
		if strings.TrimSpace(p.ID) == probe.ID {
			return none, false
		}
	}
	// Compare the wire definition (empty optional slices disappear on disk),
	// but resolve target evidence against the original declaration itself.
	unique := func(list []types.VerificationProbe) (types.VerificationProbe, bool) {
		var found types.VerificationProbe
		for _, p := range list {
			if strings.TrimSpace(p.ID) == probe.ID {
				if found.ID != "" || verificationProbeExecutionDigest(p) != verificationProbeExecutionDigest(probe) {
					return none, false
				}
				found = p
			}
		}
		return found, found.ID != ""
	}
	if _, ok := unique(plan.CumulativeVerificationScope.VerificationProbes); !ok {
		return none, false
	}
	return unique(r.owner.VerificationProbes)
}

// Review only a unique successful Python process with target execution.
// Leave its original (possibly partial) owner receipt intact. A requested
// regression check travels as an indivisible pair. No previous aggregate
// verdict, native test or assertion authority crosses.
func (r *probeReview) execution(ctx *types.BusContext, plan *types.ChangePlan, probe types.VerificationProbe, source string, baselines map[string]types.ExecutedCommand) (verificationProbeRunResult, bool) {
	var empty verificationProbeRunResult
	if r == nil || ctx.Mode != types.ModeApply || ctx.PipelineStage != types.StageVerify || ctx.Context().Err() != nil ||
		source != "pre_suite_verification_probe" || probe.Language != "python" ||
		r.binding == nil || r.binding.report != verificationProbeExecutionDigest(r.report) {
		return empty, false
	}
	owner := plan
	if r.owner != nil {
		var ok bool
		probe, ok = r.inheritedProbe(ctx, plan, probe)
		if !ok {
			return empty, false
		}
		owner = r.owner
	}
	if r.binding.scope != probeReviewScope(ctx, owner) {
		return empty, false
	}
	targets, families := recognizedChangedSourcePaths(types.ChangePlanVerificationTargetPaths(plan, ctx.Mutable.WriteWorkflowRun()))
	paths := verificationProbeChangedTargetPaths(probe, targets, families)
	if !types.VerificationProbeProcessMatchesTargets(owner, probe, r.report, paths) {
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
			old, ok := pairedBaseline(ctx, owner, probe, e, r.report)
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
