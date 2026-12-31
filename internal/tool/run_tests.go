package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// RunTests executes the project's test suite inside the active
// worktree and stores a structured ChangeReport on Mutable. The
// B1.3 implementation covers four runners deterministically:
//
//   - Go:     `go test -json ./...` — native JSONL output
//   - Node:   `npm test -- --json` (jest) / `vitest --reporter=json`
//   - Python: `pytest --json-report --json-report-file=...`
//     (requires the pytest-json-report plugin; falls back
//     to fail-loud error on missing plugin so the operator
//     knows to install it)
//   - Rust:   `cargo test` (stable text output; parser extracts
//     pass/fail counts + failed test names via regex)
//
// The runner is detected by sniffing the worktree root for
// language-tagged manifest files (go.mod / package.json /
// pyproject.toml or pytest.ini / Cargo.toml). Detection is purely
// filesystem-based — no LLM judgment, no git blame.
//
// L3 red line: Execute MUST NOT invoke ground.BuildContext or
// ground.GroundItem. Test outputs are structured pass/fail data,
// not citations. Enforced by write_mode_red_lines_test.go.
//
// Classified ReadOnly + NonEvidenceTool. Tests read the repo and
// produce verdicts but do not mutate the worktree — the file I/O
// tests do happen through run_tests, but only under test-framework
// control (e.g. tmpdir fixtures) which the runner owns, not codrax.
type RunTests struct {
	ReadOnly
	NonEvidenceTool
}

type runnerPlan struct {
	Runner    string
	Root      string
	Manifest  string
	Priority  int
	Framework string
	Suite     string
}

const maxTestSurfaceEscalations = 3

const (
	verificationProbeContinuationPlanTouchesTestPath       = "plan_touches_test_path"
	verificationProbeContinuationMissingChangedSymbolRef   = "verification_probe_missing_changed_symbol_ref"
	verificationProbeContinuationImpactRelatedTestSurface  = "impact_related_test_surface"
	verificationProbeContinuationChangedPathUncovered      = "verification_probe_changed_path_uncovered"
	verificationProbeContinuationMissingPlanContractRef    = "verification_probe_missing_plan_contract_ref"
	verificationProbeContinuationCumulativeScope           = "cumulative_verification_scope"
	verificationProbeContinuationSourceImpactTestSurface   = "impact_test_surface"
	verificationProbeContinuationSourceDeclaredCoverage    = "declared_coverage_test_surface"
	verificationProbeContinuationSourceProbeSuiteContinued = "probe_primary_suite_continued"
	verificationProbeBaselineSource                        = "verification_probe_main_snapshot_baseline"
	// The baseline row's OWN reason lane (fold-in round five, finding BB;
	// fold-in round six documents the full four-code family in one place):
	// observed / not_observed / unavailable pair one-to-one with the
	// baseline Outcome members, and snapshot_unavailable also rides the
	// baseline_unavailable member — it marks the row minted WITHOUT running
	// the inner probe because no main snapshot existed (MainRepoRoot unset,
	// missing, or equal to the active worktree), so that row's
	// BaselineProbeReasonCode stays empty. The inner probe's reason is the
	// typed ExecutedCommand.BaselineProbeReasonCode detail, never
	// ReasonCode. not_run is NOT a row code: it is the probe_baseline
	// confidence lane's reason when a probe expected a baseline failure but
	// no baseline row is attached at all.
	verificationProbeBaselineObservedReasonCode            = "verification_probe_baseline_expected_failure_observed"
	verificationProbeBaselineNotObservedReasonCode         = "verification_probe_baseline_expected_failure_not_observed"
	verificationProbeBaselineUnavailableReasonCode         = "verification_probe_baseline_unavailable"
	verificationProbeBaselineSnapshotUnavailableReasonCode = "verification_probe_baseline_snapshot_unavailable"
	verificationProbeBaselineNotRunReasonCode              = "verification_probe_baseline_not_run"
)

type pytestTextFallbackResult struct {
	InvocationID string
	Report       *types.ChangeReport
	ParseErr     error
	Output       string
	Command      string
	ExitCode     int
	Duration     time.Duration
}

type runnerManifest struct {
	File     string
	Runner   string
	Priority int
}

// runTestsParams is the wire-level payload. All fields optional.
type runTestsParams struct {
	// Suite is a language-specific selector. Empty = all tests.
	// Semantics:
	//   Go:     package pattern (default "./...")
	//   Node:   test name / path pattern
	//   Python: pytest node-id or file path
	//   Rust:   test name filter passed after --
	Suite string `json:"suite,omitempty"`

	// TimeoutSeconds overrides the default per-suite timeout
	// (default 900 = 15 minutes). Operators bump for large suites.
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`

	// Runner is an optional typed verifier override. Empty = let the
	// system select from the deterministic TestSurface queue, biased
	// by plan-touched file language when there is exactly one. That
	// default covers bare source directories and missing pytest-style
	// environments by using syntax/no-tests fallbacks without requiring
	// the verifier model to inspect the repo first.
	//
	// Non-empty MUST be one of the whitelisted runners
	// (allowedRunners). The system then short-circuits default
	// selection, validates the choice against the whitelist, and dispatches the
	// canonical command template — same template the auto-detect
	// path uses, so safety + determinism are preserved while runner
	// SELECTION moves from a hard-coded keyword table to LLM
	// reasoning. Symmetric to log_triage / perf_triage: LLM
	// extracts, system validates + executes.
	Runner string `json:"runner,omitempty"`

	// Framework refines a runner when the runner has multiple common
	// test frameworks behind the same language command. Currently
	// only meaningful for runner=python, where empty means the system
	// selects pytest vs unittest from typed repo/test-surface signals.
	// A non-empty framework with an empty runner is treated as an
	// explicit python runner choice, because the framework enum is
	// already a typed verifier decision and must bypass manifest
	// auto-detect just like runner=python does.
	Framework string `json:"framework,omitempty"`

	// WorkingDir is the LLM-decided test root, repo-relative. Empty
	// or "." means RepoRoot. A nested module path (e.g. "backend/")
	// scopes the run to a sub-project. Validated to be inside
	// RepoRoot (no escapes via ".." or absolute paths) before any
	// command runs.
	WorkingDir string `json:"working_dir,omitempty"`

	// DryRun is the plan-stage bounded-probe flag. When true during
	// StagePlan, the call must include VerificationProbe; the tool runs only
	// that small typed behavior probe and stores the resulting ChangeReport on
	// Mutable.PlanStageProbeReports rather than Mutable.ChangeReport. Suite or
	// runner dry-runs are intentionally rejected in the planning lane so the
	// planner cannot use project tests as an interactive debugger.
	//
	// Outside plan stage the flag is ignored (the verify stage
	// always wants the result on the main ChangeReport channel).
	// run_tests is a read-only operation by nature — it never
	// writes files — so dry_run is a CHANNEL choice, not a safety
	// gate.
	DryRun bool `json:"dry_run,omitempty"`

	// VerificationProbe is a bounded one-off behaviour probe for
	// planning dry-runs. It uses the same typed execution path as
	// ChangePlan.VerificationProbes, but stores the report in the
	// planner_probe channel instead of requiring a ChangePlan first.
	VerificationProbe *types.VerificationProbe `json:"verification_probe,omitempty"`
}

// allowedRunners is the whitelist of runner identifiers the LLM may
// supply via runTestsParams.Runner. Mirrors the cases handled in
// buildRunCommand — adding a new runner requires touching both
// places (and the verifier skill prompt) so the contract stays
// explicit.
var allowedRunners = map[string]struct{}{
	"go":     {},
	"node":   {},
	"python": {},
	"rust":   {},
	"java":   {},
	"ruby":   {},
	"swift":  {},
	"cmake":  {},
	"meson":  {},
	"make":   {},
	"hvigor": {},
	"cjpm":   {},
}

const (
	pythonFrameworkPytest   = "pytest"
	pythonFrameworkUnittest = "unittest"
	pythonFrameworkDjango   = "django"
	nodeFrameworkExitStatus = "npm_script_exit_status"
	javaFrameworkDirectMain = "direct_main"
)

// allowedRunnerList returns the sorted runner whitelist for prompt /
// rejection text. Computed once on demand; tiny enough to skip
// caching.
func allowedRunnerList() []string {
	out := make([]string, 0, len(allowedRunners))
	for r := range allowedRunners {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// Name returns the stable tool identifier.
func (t *RunTests) Name() string { return "run_tests" }

// Description is one sentence + the supported-runner list so
// operators reading logs know the scope without reading code.
func (t *RunTests) Description() string {
	return "Run the detected project test suites inside the active worktree and emit a structured ChangeReport. " +
		"Supports Go (go test -json), Node (jest/vitest --json), Python (pytest --json-report or standard-library unittest), Rust (cargo test text), Java (Maven/Gradle JUnit XML), Kotlin (via the Java Gradle path — build.gradle.kts recognised), Ruby (RSpec --format json), CMake (ctest --output-junit; requires pre-configured build dir), Meson (meson test --xunit-file), raw Makefile (make check/test; pass/fail from exit code), HarmonyOS ArkTS via hvigor (hvigorw test → JUnit XML), and HarmonyOS Cangjie via cjpm (cjpm test → cargo-style text)."
}

// Parameters returns the JSON schema.
func (t *RunTests) Parameters() json.RawMessage {
	return injectVerificationProbeLanguageSchema(`{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "suite": {
      "type": "string",
      "description": "Language-specific test selector. Go: package pattern (default ./...). Node: test name/path pattern. Python: pytest node-id. Rust: filter string. Empty = run all tests."
    },
    "timeout_seconds": {
      "type": "integer",
      "description": "Per-suite timeout override (default 900)."
    },
    "runner": {
      "type": "string",
      "enum": ["go", "node", "python", "rust", "java", "ruby", "swift", "cmake", "meson", "make", "hvigor", "cjpm"],
      "description": "Optional test runner override. Empty lets the system select from the typed test-surface queue, biased by plan-touched file language, with syntax/no-tests fallbacks and dead-end escalation. Supply only when you need to force a specific runner."
    },
    "framework": {
      "type": "string",
      "enum": ["pytest", "unittest", "django"],
      "description": "Optional Python framework refinement. If set without runner, codrax treats it as runner=python and skips manifest auto-detect. Empty lets codrax select from typed repository signals. Use unittest for Python standard-library unittest suites; use pytest for pytest suites; use django for Django source trees with tests/runtests.py."
    },
    "working_dir": {
      "type": "string",
      "description": "Test root, repo-relative path. Empty or \".\" = repo root. Use to scope the run to a sub-project / module dir. Must be inside the worktree."
    },
    "dry_run": {
      "type": "boolean",
      "description": "Planning probe mode. When true while preparing a change plan, verification_probe is required and only that bounded typed probe may run. Suite/runner dry-runs are rejected in the planning lane. Outside change planning the flag is ignored."
    },
    "verification_probe": {
      "type": "object",
      "additionalProperties": false,
      "description": "Optional bounded behaviour probe for dry_run planning. Use this instead of putting python -c or other runner flags in suite. The probe runs through the same typed verification_probe executor used by ChangePlan verification and records a planner_probe report.",
      "properties": {
        "id": {"type": "string", "description": "Stable probe id for the report row."},
        "language": {"type": "string", "enum": __VERIFICATION_PROBE_LANGUAGE_ENUM__, "description": "Probe language. Supported inline runtimes: __VERIFICATION_PROBE_LANGUAGE_DESCRIPTION__. __VERIFICATION_PROBE_AUTHORING_BOUNDARY__"},
        "working_dir": {"type": "string", "description": "Repo-relative working directory. Empty or . means repo root."},
        "code": {"type": "string", "description": "Inline probe code. Raise AssertionError or a non-zero SystemExit for an expected behaviour failure."},
        "timeout_seconds": {"type": "integer", "description": "Probe timeout in seconds, capped by the executor."},
        "expected_stdout": {"type": "array", "items": {"type": "string"}, "description": __VERIFICATION_PROBE_STDOUT_DESCRIPTION__},
        "contract_refs": {"type": "array", "items": {"type": "string"}, "description": "Optional behavior contract ids this probe intends to check; declaration alone is not assertion proof."},
        "placement_refs": {"type": "array", "items": {"type": "string"}, "description": "` + types.WritePlacementRefsTeaching + `"},
        "changed_symbol_refs": {"type": "array", "items": {"type": "string"}, "description": "Optional changed identities exercised by this probe. Use a language-level symbol name for symbols and path:<repo-relative-file> for files/modules."}
      },
      "required": ["code"]
    }
  }
}`)
}

// Execute runs the 3-step flow: detect runner → run command →
// parse output → install Mutable.ChangeReport. On any step-level
// failure, returns a descriptive ToolResult.Summary so the verify
// stage surfaces the reason cleanly.
func (t *RunTests) Execute(ctx *types.BusContext, params json.RawMessage) (types.ToolResult, error) {
	if ctx == nil || ctx.Mutable == nil {
		return errResult(t.Name(), "run_tests requires a writable run context (the orchestrator did not provide one)"), nil
	}
	if nativeAssertionRepairOnly(ctx) {
		return rejectAssertionRepairProbe(t.Name()), nil
	}
	ctx = nativeRegistrationPhysicalExecutionContext(ctx)

	var p runTestsParams
	if len(params) > 0 {
		if _, decodeFailure, err := decodeStrictToolParams(t.Name(), params, t.Parameters(), &p, nil); err != nil {
			return *decodeFailure, err
		}
	}
	// Module E: plan-stage dry-run probes run against MainRepoRoot
	// (no worktree provisioned in plan-only mode); reports flow to a
	// separate probe channel so the verify stage's authoritative
	// outcome is never polluted. Controller apply workflows also run
	// a StagePlan dispatch while ctx.Mode==ModeApply, so the hard
	// channel boundary must read the typed pipeline stage, not the
	// user-facing write mode.
	dryRunProbe := isRunTestsDryRunProbe(ctx, p)
	if dryRunProbe && p.VerificationProbe == nil {
		return plannerRunTestsProbeRequiredResult(t.Name()), nil
	}
	if rej := validateRunTestsSuiteSelector(p.Suite); rej != "" {
		return errResult(t.Name(), rej), nil
	}
	var handoffInheritance verifyHandoffInheritance
	if !dryRunProbe {
		handoffInheritance = inheritRunTestsScopeFromVerifyFailureHandoff(ctx, &p)
	}
	if handoffInheritance.Changed {
		logging.Info("[run_tests] inherited scoped verify target from typed verify-failure handoff: runner=%s framework=%s working_dir=%s suite=%q",
			strings.TrimSpace(p.Runner), strings.TrimSpace(p.Framework), strings.TrimSpace(p.WorkingDir), strings.TrimSpace(p.Suite))
		if rej := validateRunTestsSuiteSelector(p.Suite); rej != "" {
			return errResult(t.Name(), rej), nil
		}
	}

	if ctx.RepoRoot == "" {
		// In dry-run probe mode the planner has no worktree to swap
		// to; fall back to MainRepoRoot if available so the probe
		// can still execute. Outside dry-run we keep the strict
		// requirement so a misconfigured Run can't quietly run
		// tests against the wrong directory.
		if dryRunProbe && ctx.MainRepoRoot != "" {
			ctx.RepoRoot = ctx.MainRepoRoot
		} else {
			return errResult(t.Name(),
				"run_tests requires ctx.RepoRoot — orchestrator must have swapped to a worktree before verify"), nil
		}
	}

	timeout := runTestsDefaultTimeout()
	if p.TimeoutSeconds > 0 {
		timeout = time.Duration(p.TimeoutSeconds) * time.Second
	}

	// Two paths to a runner plan list:
	//   (1) Typed verifier choice (`runner`, or Python `framework`
	//       without runner) — short-circuit default selection. The
	//       verifier agent has committed to a test lane; the
	//       system validates the choice against the whitelist +
	//       working_dir against the worktree boundary, then dispatches.
	//   (2) Empty typed choice — use the deterministic TestSurface queue,
	//       biased by the plan-touched runner when it is unambiguous. This
	//       is the verifier default: the model can call run_tests with {}
	//       on the first turn and let the system own runner selection.
	// Multi-repo: confine manifest discovery to ActiveSubRepo's
	// root only when that root is inside the active verification
	// tree. Repo-scoped write mode rewrites RepoRoot to the selected
	// sub-repo, and apply/verify later rewrites RepoRoot again to the
	// worktree. In those phases ActiveSubRepo.RootAbs can still point
	// at the original scratch directory; using it would verify stale
	// files. The containment check keeps discovery anchored to the
	// current worktree while preserving the multi-repo parent case.
	walkRoot := activeSubRepoWalkRoot(ctx)

	// Typed test surface: the runnable-candidate inventory for this
	// verification root. Computed once per Execute from filesystem
	// signals only; attached to every outgoing ChangeReport for audit,
	// and consulted by the typed dead-end escalation below (a zero-test
	// or runner-missing outcome must not stand as verification while an
	// unexecuted candidate with real test work exists).
	surface := BuildTestSurface(ctx.RepoRoot, walkRoot)
	if rej := normalizeRunTestsCandidateSuiteSelector(&p, surface); rej != "" {
		return errResult(t.Name(), rej), nil
	}
	if rej := validateRunTestsSuiteSelectorAgainstSurface(p.Suite, surface); rej != "" {
		return errResult(t.Name(), rej), nil
	}

	// Verification can mutate a repository even when every test passes (for
	// example a Make target leaving a compiled binary in the retained
	// worktree). Capture a structure-owned baseline before any probe, dependency
	// link, or runner executes. Planner dry-run probes keep their existing lane;
	// post-apply verification owns the durable audit.
	var worktreeAuditBaseline verificationWorktreeSnapshot
	if !dryRunProbe {
		worktreeAuditBaseline = captureVerificationWorktreeSnapshot(context.Background(), ctx.RepoRoot)
	}

	// planSources tags each queued plan with its typed provenance for
	// the ExecutedCommands audit rows; scheduledKeys feeds the
	// escalation picker and includes both already-executed and not-yet-run
	// queue entries. surfaceEscalations bounds dead-end recovery without
	// assuming only one runner can be unavailable or empty.
	planSources := map[string]string{}
	scheduledKeys := map[string]bool{}
	surfaceEscalations := 0
	var executedCmds []types.ExecutedCommand
	var existingTestExecutions []types.ExistingTestExecutionReceipt
	var carriedVerificationDiagnostics []types.VerificationDiagnostic
	var carriedProbeExecutionObservations []types.VerificationProbeExecutionObservation
	var combinedOutputs []string

	// finishReport attaches the typed execution evidence (surface +
	// command rows + timestamp) to an outgoing ChangeReport before it
	// is installed. Every install site in this Execute goes through it
	// so early-return reports (timeout / OOM / runner missing / parser
	// error) carry the same durable evidence as the aggregate path.
	//
	// auditWorktree: only a report that is about to be INSTALLED runs the
	// before/after worktree audit (git snapshots + drift gate + locked
	// re-verify). The mid-loop provisional ledger (consulted solely by
	// changeReportHasExecutionCapabilityDebt and then discarded) must not —
	// otherwise the locked suite runs once per passing plan plus once at
	// the end.
	finishReportForPlan := func(report *types.ChangeReport, authorityPlan *types.ChangePlan, enforceCompleteCoverage, auditWorktree bool) *types.ChangeReport {
		if report == nil {
			return nil
		}
		// Early exits (e.g. a missing project runner after a successful
		// preflight) own the same invocation/plan as the aggregate exit.
		// Bind before any effective-view consumer; never rebind another plan.
		if report.PlanID == "" && authorityPlan != nil {
			report.PlanID = authorityPlan.ID
		}
		report = scopeBuildFailureReportToChangedLines(ctx, report)
		markVerificationInterrupted(ctx.Context().Err(), report)
		// Attach the exact filesystem-derived surface before changed-path
		// coverage is evaluated. Its declared-input roster remains selection
		// and audit context; it cannot promote a meta runner across language
		// families into source execution authority.
		surfaceCopy := surface
		surfaceCopy.Candidates = append([]types.TestSurfaceCandidate(nil), surface.Candidates...)
		report.TestSurface = &surfaceCopy
		report.ExecutedCommands = append([]types.ExecutedCommand(nil), executedCmds...)
		retainCallerBudgetGap(report)
		report.ExistingTestExecutions = append([]types.ExistingTestExecutionReceipt(nil), existingTestExecutions...)
		// Native method citations use the full current-execution receipt
		// join while building confidence, before the usual final channel stamp.
		// Do not relabel dry-run probes or a report owned by another channel.
		if !dryRunProbe && report.Channel == "" &&
			(types.IsPersistedNativeTestRegistrationPlan(authorityPlan) || len(report.ExistingTestExecutions) != 0) {
			report.Channel = types.ChangeReportChannelPostApplyVerify
		}
		report.VerificationDiagnostics = mergeVerificationDiagnostics(
			report.VerificationDiagnostics,
			carriedVerificationDiagnostics,
		)
		report.VerificationDiagnostics = mergeVerificationDiagnostics(
			report.VerificationDiagnostics,
			verificationDiagnosticsFromExecutedCommands(report.ExecutedCommands),
		)
		attachVerificationProbeExecutionObservations(report, carriedProbeExecutionObservations)
		report.VerificationConfidence = mergeVerificationConfidenceRecords(
			report.VerificationConfidence,
			verificationConfidenceRecordsFromReport(authorityPlan, report),
		)
		if !dryRunProbe && ctx.Context().Err() == nil {
			var retained map[string]types.RegisteredSourceFile
			if authorityPlan != nil && authorityPlan.NativeTestRegistration != nil &&
				ctx.Mutable.NativeTestRegistrationExecutionAuthorized(authorityPlan, repositoryReadPhysicalIdentity(ctx.RepoRoot)) {
				retained = types.SuccessfulRegisteredSourceFiles(authorityPlan, report)
			}
			report.VerificationConfidence = mergeVerificationConfidenceRecords(
				report.VerificationConfidence,
				postApplySourceContractRecords(ctx.RepoRoot, ctx.WorktreeBaseSHA, ctx.WorktreeBaseDirtyPaths, authorityPlan, retained, report),
			)
			report.VerificationConfidence = mergeVerificationConfidenceRecords(report.VerificationConfidence, types.RegisteredSourceComparisonConfidence(authorityPlan, report))
		}
		if !report.Passed && strings.TrimSpace(report.FailureReasonCode) == "" {
			report.FailureReasonCode = failureReasonCodeFromExecutedCommandsForKind(report.ExecutedCommands, report.FailureKind)
		}
		applyChangedPathVerificationCoverageForPlan(ctx, authorityPlan, report, enforceCompleteCoverage)
		if !dryRunProbe && auditWorktree {
			if ctx.PipelineStage == types.StageVerify {
				if report.Channel == "" {
					report.Channel = types.ChangeReportChannelPostApplyVerify
				}
				if report.GeneratedAt.IsZero() {
					report.GeneratedAt = time.Now()
				}
				observeReviewedCommand(ctx, authorityPlan, report, timeout)
			}
			// The locked re-verify inherits the caller's timeout_seconds:
			// a slow suite that passed under it must not be killed under
			// the default in its locked re-run.
			attachVerificationWorktreeAudit(context.Background(), report, worktreeAuditBaseline, ctx.RepoRoot, verificationWorktreeDriftInput{
				plan: authorityPlan, executed: report.ExecutedCommands, repoRoot: ctx.RepoRoot, mainRoot: ctx.MainRepoRoot,
				caps: verifyResourceCaps(), timeout: timeout, executionContext: ctx.Context(),
			})
		}
		if report.GeneratedAt.IsZero() {
			report.GeneratedAt = time.Now()
		}
		// Audit remains unconditional, but cannot turn a caller interruption
		// into a product failure or restore an earlier partial green verdict.
		markVerificationInterrupted(ctx.Context().Err(), report)
		report.EnsureVerificationStatus()
		if !dryRunProbe && auditWorktree && ctx.PipelineStage == types.StageVerify {
			if report.Channel == "" {
				report.Channel = types.ChangeReportChannelPostApplyVerify
			}
			report = types.EffectiveExistingTestExecutionReport(authorityPlan, report)
			observeFunctionRelations(ctx, authorityPlan, report)
			if report.IndependentExecution != nil || len(report.FunctionRelations) != 0 {
				report.VerificationConfidence = types.EffectiveVerificationConfidence(authorityPlan, report)
			}
		}
		return report
	}
	finishReport := func(report *types.ChangeReport) *types.ChangeReport {
		return finishReportForPlan(report, ctx.Mutable.ChangePlan(), true, true)
	}
	// installFinishedReport is the ONE exit choke point of this Execute
	// (F-run-tests round three, finding D): every path that installs a
	// finished report goes through it, and it builds the tool summary the
	// caller returns — the base wording of that exit plus the worktree
	// audit sentence (lockfile / untracked lanes). Early exits (timeout /
	// memory cap / CPU cap without a passed probe, runner missing, parser
	// error, syntax preflight, probe verdicts) therefore disclose the same
	// audit facts the aggregate exit does; the installed report already
	// carried them, only the summary used to drop them.
	installFinishedReport := func(report *types.ChangeReport, base string) string {
		// Short output must remain recoverable too: StoreBlob returns it
		// inline, but this tool builds its own summary. Persistence is advisory
		// and never changes the report verdict if writing the artifact fails.
		if report != nil && !report.Passed && report.FailureSummaryBlobRef == "" {
			report.FailureSummaryBlobRef = StoreBlobArtifact(ctx.WorkDir, t.Name(), "run-tests-failure-output.txt", runTestsCombinedOutput(combinedOutputs))
		}
		installRunTestsReport(ctx, report, dryRunProbe)
		if !dryRunProbe && report != nil {
			recordProbeReviewSource(ctx, report)
			for _, cmd := range report.ExecutedCommands {
				if note := reviewedProbeSummary(cmd); note != "" {
					base += "\n" + note
				}
			}
		}
		if plan := ctx.Mutable.ChangePlan(); plan != nil {
			if cmdResult := types.RenderIndependentCommandResult(plan, report, false); cmdResult != "" {
				base += "\n\n" + cmdResult
			}
			if identities := types.RenderCurrentNativeTestIdentitySnapshot(plan.ID, report); identities != "" {
				base += "\n\n" + identities
			}
		}
		return base + renderRunTestsWorktreeAuditSummary(report) + renderRunTestsProbeGranularitySummary(report) + renderRunTestsFailureContextSummary(report)
	}
	// provisionalReport is the mid-loop changed-path ledger: same typed
	// evidence, no worktree audit (see finishReportForPlan).
	provisionalReport := func(report *types.ChangeReport) *types.ChangeReport {
		return finishReportForPlan(report, ctx.Mutable.ChangePlan(), true, false)
	}
	carryVerificationDiagnostics := func(report *types.ChangeReport) {
		if report == nil || len(report.VerificationDiagnostics) == 0 {
			return
		}
		carriedVerificationDiagnostics = mergeVerificationDiagnostics(
			carriedVerificationDiagnostics,
			report.VerificationDiagnostics,
		)
	}

	if dryRunProbe && p.VerificationProbe != nil {
		probes, rej := normalizePlannerDryRunVerificationProbe([]types.VerificationProbe{*p.VerificationProbe})
		if rej != "" {
			return errResult(t.Name(), "run_tests rejected: "+rej), nil
		}
		if len(probes) != 1 {
			return errResult(t.Name(), "run_tests rejected: verification_probe.code is required for dry_run planner probes"), nil
		}
		probe := runSingleVerificationProbe(ctx, probes[0], "planner_probe_verification_probe")
		executedCmds = append(executedCmds, probe.Commands...)
		authorityPlan := plannerProbeAuthorityPlan(ctx.Mutable.ChangePlan(), probes[0])
		if authorityPlan != nil {
			retainVerificationProbeExecutionOutput(ctx, authorityPlan.ID, probes[0], &probe)
			carriedProbeExecutionObservations = types.MergeVerificationProbeExecutionObservations(carriedProbeExecutionObservations, probe.ExecutionObservations)
		}
		// Bind this actual dispatch before its evidence is projected. The
		// installation step is too late for receipt validation; never replace
		// a nonempty (possibly mismatched) identity supplied by the producer.
		if probe.Report != nil && probe.Report.PlanID == "" && authorityPlan != nil {
			probe.Report.PlanID = authorityPlan.ID
		}
		report := finishReportForPlan(probe.Report, authorityPlan, false, true)
		_, ref := StoreBlob(ctx, t.Name()+"-planner-verification-probe", probe.Output)
		summary := installFinishedReport(report, renderPlannerVerificationProbeSummary(report, surface))
		if report != nil && report.Passed {
			if excerpt := verificationProbeInlineOutputExcerpt(probe.Output); excerpt != "" {
				summary += "\nProbe output:\n" + excerpt
			}
			if qualification := qualifyNoChangeReplanForCurrentState(ctx); qualification.Allowed {
				summary += "\nTyped replan disposition: this probe passed against the already-applied worktree. Emit changes: [] to record status=" + types.PlanStatusNoChangeRequired + "; do not re-edit paths from the applied plan unless a newer typed probe demonstrates a distinct remaining failure on that path."
			}
		}
		return types.ToolResult{
			ToolName:   t.Name(),
			Success:    report != nil && report.Passed,
			Summary:    summary,
			RawRef:     ref,
			Refinement: runTestsRefinement(p, nil, ctx.RepoRoot, "", len(probe.Output)),
			Timestamp:  time.Now(),
		}, nil
	}

	var plans []runnerPlan
	selectedRunner := strings.TrimSpace(p.Runner)
	selectedSource := "llm_choice"
	if handoffInheritance.RunnerInherited {
		// The runner came from the typed verify-failure handoff, not
		// from the model's own params — record honest provenance so
		// the diagnostics face never attributes a system-side
		// injection to the LLM (eval-audit 20260719 GAP-1 companion).
		selectedSource = "verify_failure_handoff"
	}
	if selectedRunner == "" && strings.TrimSpace(p.Framework) != "" {
		selectedRunner = "python"
		selectedSource = "llm_framework_choice"
	}
	if selectedRunner != "" {
		choice, rej := resolveLLMRunnerChoice(ctx.RepoRoot, selectedRunner, p.Framework, p.WorkingDir)
		if rej != "" {
			return errResult(t.Name(), rej), nil
		}
		choice.Suite = strings.TrimSpace(p.Suite)
		if scoped := scopedRunnerPlansForExplicitChoice(ctx.RepoRoot, surface, ctx.Mutable.ChangePlan(), choice, p); len(scoped) > 0 {
			plans = scoped
			for _, plan := range plans {
				planSources[testSurfaceCandidateKey(plan.Runner, plan.Framework, runnerPlanRel(ctx.RepoRoot, plan))] = "impact_scoped_" + selectedSource
			}
			logging.Info("[run_tests] typed-selected runner=%s framework=%s working_dir=%s source=%s narrowed to %d impact-scoped suite(s)",
				choice.Runner, choice.Framework, runnerPlanRel(ctx.RepoRoot, choice), selectedSource, len(plans))
		} else {
			plans = []runnerPlan{choice}
			planSources[testSurfaceCandidateKey(choice.Runner, choice.Framework, runnerPlanRel(ctx.RepoRoot, choice))] = selectedSource
			logging.Info("[run_tests] typed-selected runner=%s framework=%s working_dir=%s source=%s (manifest auto-detect bypassed)",
				choice.Runner, choice.Framework, runnerPlanRel(ctx.RepoRoot, choice), selectedSource)
		}
	} else {
		preferredRunner := preferredRunnerFromChangePlan(ctx)
		declaredCoveragePlans := declaredCoverageRunnerPlansFromChangePlan(ctx.RepoRoot, surface, ctx.Mutable.ChangePlan())
		impactPlans := impactRunnerPlansFromChangePlan(ctx.RepoRoot, surface, ctx.Mutable.ChangePlan())
		priorityPlans := append(append([]runnerPlan(nil), declaredCoveragePlans...), impactPlans...)
		impactPlanKeys := map[string]bool{}
		for _, plan := range impactPlans {
			impactPlanKeys[testSurfaceCandidateKey(plan.Runner, plan.Framework, runnerPlanRel(ctx.RepoRoot, plan))] = true
		}
		declaredCoveragePlanKeys := map[string]bool{}
		for _, plan := range declaredCoveragePlans {
			declaredCoveragePlanKeys[testSurfaceCandidateKey(plan.Runner, plan.Framework, runnerPlanRel(ctx.RepoRoot, plan))] = true
		}
		plans = defaultRunnerPlansFromTestSurface(ctx.RepoRoot, surface, preferredRunner, priorityPlans...)
		if len(plans) == 0 {
			return errResult(t.Name(),
				"run_tests: no supported test surface detected in "+ctx.RepoRoot+
					" — no manifest, test-file convention, Makefile target, configured native build dir, or plan-touched source language produced a runnable candidate. "+
					"Supported runners are: "+strings.Join(allowedRunnerList(), ", ")+"."), nil
		}
		for _, plan := range plans {
			key := testSurfaceCandidateKey(plan.Runner, plan.Framework, runnerPlanRel(ctx.RepoRoot, plan))
			if impactPlanKeys[key] {
				planSources[key] = "impact_test_surface"
				continue
			}
			if declaredCoveragePlanKeys[key] {
				planSources[key] = verificationProbeContinuationSourceDeclaredCoverage
				continue
			}
			planSources[key] = types.TestExecutionSourceSurfaceDefault
		}
		logging.Info("[run_tests] test-surface default selected %d runnable project(s) in %s (preferred_runner=%s declared_coverage=%d impact_targets=%d)",
			len(plans), ctx.RepoRoot, preferredRunner, len(declaredCoveragePlans), len(impactPlans))
	}

	var projectReports []*types.ChangeReport
	var preSuiteProbe *verificationProbeRunResult
	preSuiteProbeConsumed := false
	preSuiteProbeNonAuthoritative := false
	preSuiteProbeContinuationReason := ""
	if shouldRunPreSuiteVerificationProbes(ctx, dryRunProbe) {
		if probe, ok := runPlanVerificationProbes(ctx, "pre_suite_verification_probe"); ok {
			preSuiteProbe = probe
			carryVerificationDiagnostics(probe.Report)
			carriedProbeExecutionObservations = types.MergeVerificationProbeExecutionObservations(carriedProbeExecutionObservations, probe.ExecutionObservations)
			executedCmds = append(executedCmds, probe.Commands...)
			if strings.TrimSpace(probe.Output) != "" {
				combinedOutputs = append(combinedOutputs, probe.Output)
			}
			probeStatus := probe.Report.NormalizeVerificationStatus()
			switch probeStatus {
			case types.VerificationStatusPassed:
				if reasonCode := verificationProbePassProjectSuiteContinuationReason(ctx, probe.Report, surface, plans, planSources); reasonCode != "" {
					preSuiteProbeContinuationReason = reasonCode
					if reasonCode == verificationProbeContinuationImpactRelatedTestSurface {
						plans = filterRunnerPlansBySource(ctx.RepoRoot, plans, planSources, verificationProbeContinuationSourceImpactTestSurface)
					}
					if len(plans) > 0 {
						for _, plan := range plans {
							cmdPreview, _ := buildRunCommandForPlan(plan, plan.Suite, ctx.MainRepoRoot)
							executedCmds = append(executedCmds, types.ExecutedCommand{
								Runner:     plan.Runner,
								Framework:  plan.Framework,
								WorkingDir: runnerPlanRel(ctx.RepoRoot, plan),
								Suite:      strings.TrimSpace(plan.Suite),
								Command:    cmdPreview,
								Source:     verificationProbeContinuationSourceProbeSuiteContinued,
								Outcome:    types.ExecutedCommandOutcomeSuiteContinued,
								ReasonCode: reasonCode,
							})
						}
					} else if cand := selectedSurfaceCandidate(surface); cand != nil && cand.HasTestSignal {
						executedCmds = append(executedCmds, types.ExecutedCommand{
							Runner:     cand.Runner,
							Framework:  cand.Framework,
							WorkingDir: cand.WorkingDir,
							Command:    cand.Command,
							Source:     verificationProbeContinuationSourceProbeSuiteContinued,
							Outcome:    types.ExecutedCommandOutcomeSuiteContinued,
							ReasonCode: reasonCode,
						})
					}
					logging.Info("[run_tests] pre-suite verification_probe passed; continuing to project suite reason=%s", reasonCode)
					break
				}
				if cand := selectedSurfaceCandidate(surface); cand != nil && cand.HasTestSignal {
					executedCmds = append(executedCmds, types.ExecutedCommand{
						Runner:     cand.Runner,
						Framework:  cand.Framework,
						WorkingDir: cand.WorkingDir,
						Command:    cand.Command,
						Source:     "probe_primary_suite_skipped",
						Outcome:    types.ExecutedCommandOutcomeSuiteSkipped,
					})
				}
				report := finishReport(probe.Report)
				payload := runTestsCombinedOutput(combinedOutputs)
				_, ref := StoreBlob(ctx, t.Name()+"-verification-probes", payload)
				summary := installFinishedReport(report, renderVerificationProbePrimarySummary(report, surface))
				return types.ToolResult{
					ToolName:   t.Name(),
					Success:    report != nil && report.Passed,
					Summary:    summary,
					RawRef:     ref,
					Refinement: runTestsRefinement(p, nil, ctx.RepoRoot, "", len(payload)),
					Timestamp:  time.Now(),
				}, nil
			case types.VerificationStatusFailed:
				if verificationProbeFailureAllowsProjectSuiteContinuation(probe.Report, surface, plans) {
					preSuiteProbeConsumed = true
					preSuiteProbeNonAuthoritative = true
					for _, plan := range plans {
						cmdPreview, _ := buildRunCommandForPlan(plan, plan.Suite, ctx.MainRepoRoot)
						executedCmds = append(executedCmds, types.ExecutedCommand{
							Runner:     plan.Runner,
							Framework:  plan.Framework,
							WorkingDir: runnerPlanRel(ctx.RepoRoot, plan),
							Suite:      strings.TrimSpace(plan.Suite),
							Command:    cmdPreview,
							Source:     verificationProbeContinuationSourceProbeSuiteContinued,
							Outcome:    types.ExecutedCommandOutcomeSuiteContinued,
							ReasonCode: "probe_non_authoritative",
						})
					}
					logging.Warning("[run_tests] pre-suite verification_probe produced non-authoritative diagnostics; continuing to project suite")
					break
				}
				report := finishReport(probe.Report)
				payload := runTestsCombinedOutput(combinedOutputs)
				_, ref := StoreBlob(ctx, t.Name()+"-verification-probes", payload)
				summary := installFinishedReport(report, renderVerificationProbePrimarySummary(report, surface))
				return types.ToolResult{
					ToolName:   t.Name(),
					Success:    false,
					Summary:    summary,
					RawRef:     ref,
					Refinement: runTestsRefinement(p, nil, ctx.RepoRoot, "", len(payload)),
					Timestamp:  time.Now(),
				}, nil
			case types.VerificationStatusUnavailable:
				if !verificationProbeUnavailableAllowsProjectSuiteContinuation(probe.Report, surface, plans) {
					report := finishReport(probe.Report)
					payload := runTestsCombinedOutput(combinedOutputs)
					_, ref := StoreBlob(ctx, t.Name()+"-verification-probes", payload)
					summary := installFinishedReport(report, renderVerificationProbePrimarySummary(report, surface))
					return types.ToolResult{
						ToolName:   t.Name(),
						Success:    false,
						Summary:    summary,
						RawRef:     ref,
						Refinement: runTestsRefinement(p, nil, ctx.RepoRoot, "", len(payload)),
						Timestamp:  time.Now(),
					}, nil
				}
				// An unavailable bounded probe is diagnostic evidence about that
				// probe lane, not a verdict on an independently discovered project
				// suite. Mark it consumed so the no-test preflight below cannot
				// reinsert the unavailable report as the sole project result, and
				// suppress the duplicate no-tests probe. The typed diagnostics and
				// command row were already carried above; the project surface now
				// gets an honest chance to execute or escalate to another candidate.
				preSuiteProbeConsumed = true
				preSuiteProbeNonAuthoritative = true
				for _, plan := range plans {
					cmdPreview, _ := buildRunCommandForPlan(plan, plan.Suite, ctx.MainRepoRoot)
					executedCmds = append(executedCmds, types.ExecutedCommand{
						Runner:     plan.Runner,
						Framework:  plan.Framework,
						WorkingDir: runnerPlanRel(ctx.RepoRoot, plan),
						Suite:      strings.TrimSpace(plan.Suite),
						Command:    cmdPreview,
						Source:     verificationProbeContinuationSourceProbeSuiteContinued,
						Outcome:    types.ExecutedCommandOutcomeSuiteContinued,
						ReasonCode: "probe_unavailable",
					})
				}
				logging.Warning("[run_tests] pre-suite verification_probe unavailable; continuing to typed project test surface")
			}
		}
	}
	probePrimarySuiteInfraReport := func(kind types.FailureKind, detail string) (*types.ChangeReport, bool) {
		if ctx.Context().Err() != nil {
			return nil, false
		}
		if preSuiteProbe == nil || preSuiteProbe.Report == nil {
			return nil, false
		}
		if preSuiteProbe.Report.NormalizeVerificationStatus() != types.VerificationStatusPassed {
			return nil, false
		}
		if !verificationProbeContinuationAllowsInfraDowngrade(preSuiteProbeContinuationReason) {
			return nil, false
		}
		reasonCode := "project_suite_" + strings.TrimSpace(string(kind)) + "_after_probe_pass"
		report := *preSuiteProbe.Report
		report.TestResults = append([]types.TestResult(nil), preSuiteProbe.Report.TestResults...)
		report.MetricDeltas = cloneMetricDeltas(preSuiteProbe.Report.MetricDeltas)
		report.RegressionAssertions = append([]string(nil), preSuiteProbe.Report.RegressionAssertions...)
		report.PreexistingAssertions = append([]string(nil), preSuiteProbe.Report.PreexistingAssertions...)
		report.FixedAssertions = append([]string(nil), preSuiteProbe.Report.FixedAssertions...)
		report.NoTestsRunners = nil
		report.Passed = true
		report.BuildFailed = false
		report.FailureKind = ""
		report.FailureReasonCode = ""
		report.FailureSummary = ""
		report.FailureSummaryBlobRef = ""
		report.VerificationStatus = ""
		report.VerificationConfidence = mergeVerificationConfidenceRecords(
			report.VerificationConfidence,
			[]types.VerificationConfidenceRecord{{
				Source:     "probe_primary_suite_continued",
				Category:   "project_runner",
				Status:     "unavailable",
				Severity:   "warning",
				ReasonCode: reasonCode,
				Detail:     "project suite continuation after a passed verification probe was unavailable: " + strings.TrimSpace(detail),
			}},
		)
		report.EnsureVerificationStatus()
		return &report, true
	}
	// escalateToSurfaceCandidate appends the highest-ranked unexecuted
	// candidate with typed test work to the plan queue, bounded by
	// maxTestSurfaceEscalations. Trigger sites are typed dead ends:
	// zero test work, parser-confirmed zero tests despite a typed test
	// signal, or a missing runner binary while test work exists
	// elsewhere. The model's explicit runner choice always runs first;
	// this only adds candidates after prior choices produced no real
	// verification.
	for _, plan := range plans {
		scheduledKeys[testSurfaceCandidateKey(plan.Runner, plan.Framework, runnerPlanRel(ctx.RepoRoot, plan))] = true
	}
	escalateToSurfaceCandidate := func(source string, priorPlans ...runnerPlan) *runnerPlan {
		if surfaceEscalations >= maxTestSurfaceEscalations {
			return nil
		}
		preferredRunner := ""
		if source == "zero_tests_escalation" || source == "execution_capability_escalation" {
			preferredRunner = preferredRunnerFromChangePlan(ctx)
		}
		cand := nextTestSurfaceEscalationForRunner(surface, scheduledKeys, preferredRunner)
		if cand == nil {
			return nil
		}
		surfaceEscalations++
		next := runnerPlanFromSurfaceCandidate(ctx.RepoRoot, *cand)
		if len(priorPlans) == 1 {
			if suite := scopedSuiteForSurfaceEscalation(
				ctx.RepoRoot, surface, ctx.Mutable.ChangePlan(), priorPlans[0], *cand,
			); suite != "" {
				next.Suite = suite
			}
		}
		key := testSurfaceCandidateKey(next.Runner, next.Framework, runnerPlanRel(ctx.RepoRoot, next))
		scheduledKeys[key] = true
		planSources[key] = source
		logging.Info("[run_tests] test-surface escalation (%s): queueing %s suite=%q after current candidate produced no real verification",
			source, cand.ID, next.Suite)
		return &next
	}
	planSourceFor := func(plan runnerPlan) string {
		if src, ok := planSources[testSurfaceCandidateKey(plan.Runner, plan.Framework, runnerPlanRel(ctx.RepoRoot, plan))]; ok {
			return src
		}
		return "auto_detect"
	}
	syntaxPreflightDone := map[string]bool{}
	for planIdx := 0; planIdx < len(plans); planIdx++ {
		if ctx.Context().Err() != nil {
			break
		}
		plan := plans[planIdx]
		runnerRoot := plan.Root
		runner := plan.Runner

		if runner == "cmake" || runner == "meson" {
			if detectNativeBuildDir(runnerRoot) == "" {
				msg := fmt.Sprintf("%s project detected at %s but no configured build directory found "+
					"(looked for build/, Build/, builddir/, out/, cmake-build-debug/, cmake-build-release/). "+
					"Configure the project first (e.g. `cmake -S . -B build` or `meson setup builddir`) and build it, "+
					"then re-run verify.", runner, runnerRoot)
				projectReports = append(projectReports, qualifyChangeReport(makeExecutionFailureReport("build", msg, true), plan, ctx.RepoRoot))
				combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan, msg))
				executedCmds = append(executedCmds, types.ExecutedCommand{
					Runner:     runner,
					Framework:  plan.Framework,
					WorkingDir: runnerPlanRel(ctx.RepoRoot, plan),
					Suite:      strings.TrimSpace(plan.Suite),
					Source:     planSourceFor(plan),
					Outcome:    types.ExecutedCommandOutcomeNotConfigured,
				})
				continue
			}
		}

		if runner == "java" && plan.Framework == javaFrameworkDirectMain {
			direct := runManifestlessJavaMainTests(ctx, plan, planSourceFor(plan))
			executedCmds = append(executedCmds, direct.Commands...)
			combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan, direct.Output))
			projectReports = append(projectReports, qualifyChangeReport(direct.Report, plan, ctx.RepoRoot))
			if direct.Report != nil && direct.Report.FailureKind == types.FailureKindRunnerMissing {
				if next := escalateToSurfaceCandidate("runner_missing_escalation", plan); next != nil {
					plans = append(plans, *next)
				}
			}
			continue
		}

		// Pre-flight: when the runner has nothing to run, don't run it.
		// Unified flow per language:
		//
		//   1. Detect "is there test work for this runner under root?"
		//      Python uses the broader signal (test files + pytest.ini
		//      / pyproject.toml / setup.cfg / tox.ini / noxfile.py).
		//      Other runners use file-name discovery conventions.
		//   2. If test work exists → fall through to runner invoke.
		//   3. If absent AND a syntax-check fallback exists for this
		//      runner (python: py_compile, node: node --check,
		//      ruby: ruby -wc) → run the fallback on plan-touched
		//      files of the right extension. Pass means the plan's
		//      newly-added code parses; fail means real syntax errors
		//      that block any test runner anyway.
		//   4. If absent AND no fallback applies (or no plan files
		//      match) → emit synthetic Passed with NoTestsRunners.
		//
		// This was the customer-reported scenario: `guess_number.py`
		// added in a repo with zero pytest infrastructure. Pre-fix we
		// invoked pytest, which failed because pytest was not
		// installed on this host's python3. Post-fix we run
		// py_compile on the plan file → succeeds → verify passes.
		if runnerHasNoTestWork(runner, runnerRoot) {
			label := runnerPlanLabel(ctx.RepoRoot, plan)
			if preSuiteProbe != nil && !preSuiteProbeConsumed {
				preSuiteProbeConsumed = true
				projectReports = append(projectReports, qualifyChangeReport(preSuiteProbe.Report, plan, ctx.RepoRoot))
				continue
			}
			if !preSuiteProbeNonAuthoritative {
				if probe, ok := runPlanVerificationProbes(ctx, "no_tests_verification_probe"); ok {
					carryVerificationDiagnostics(probe.Report)
					carriedProbeExecutionObservations = types.MergeVerificationProbeExecutionObservations(carriedProbeExecutionObservations, probe.ExecutionObservations)
					executedCmds = append(executedCmds, probe.Commands...)
					projectReports = append(projectReports, qualifyChangeReport(probe.Report, plan, ctx.RepoRoot))
					combinedOutputs = append(combinedOutputs, probe.Output)
					continue
				}
			}
			exts := sourceCheckExtensionsForNoTestWork(runner)
			if len(exts) > 0 {
				files := planFilesByExt(ctx, runnerRoot, exts)
				if len(files) > 0 {
					logging.Info("[run_tests] %s pre-flight: no %s test infrastructure under %s — running %s syntax-check fallback on %d plan file(s)",
						label, runner, runnerRoot, runner, len(files))
					report, syntaxOutput, ok := runSyntaxCheckFallback(ctx, label, runnerRoot, runner, files)
					if ok {
						projectReports = append(projectReports, qualifyChangeReport(report, plan, ctx.RepoRoot))
						combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan, syntaxOutput))
						executedCmds = append(executedCmds, sourceCheckCommandsForReport(ctx.RepoRoot, plan, planSourceFor(plan), types.ExecutedCommandOutcomeSyntaxCheckFallback, report)...)
						// Syntax fallback proves the changed files parse,
						// but it is not a full verification contract when
						// the typed surface still has an unexecuted runnable
						// candidate (for example Makefile check). Queue that
						// candidate so fallback success cannot prematurely
						// stand in for package/test verification.
						if report != nil && report.Passed {
							if next := escalateToSurfaceCandidate("syntax_check_fallback_escalation", plan); next != nil {
								combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan,
									fmt.Sprintf("[run_tests: %s] source-check fallback ended without a reported source error; typed test surface still has runnable work — continuing with %s",
										label, runnerPlanLabel(ctx.RepoRoot, *next))))
								plans = append(plans, *next)
							}
						}
						continue
					}
				}
			}
			logging.Info("[run_tests] %s pre-flight: no %s test work under %s — emitting synthetic Passed (NoTestsRunners) without invoking runner",
				label, runner, runnerRoot)
			synthetic := &types.ChangeReport{
				Passed:         true,
				NoTestsRunners: []string{runner},
			}
			projectReports = append(projectReports, qualifyChangeReport(synthetic, plan, ctx.RepoRoot))
			combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan,
				fmt.Sprintf("[run_tests: %s] no %s test work in %s; runner not invoked",
					label, runner, runnerRoot)))
			executedCmds = append(executedCmds, types.ExecutedCommand{
				Runner:     runner,
				Framework:  plan.Framework,
				WorkingDir: runnerPlanRel(ctx.RepoRoot, plan),
				Suite:      strings.TrimSpace(plan.Suite),
				Source:     planSourceFor(plan),
				Outcome:    types.ExecutedCommandOutcomeSyntheticNoTests,
			})
			// Typed dead end: this candidate had zero test work. When the
			// surface still holds an unexecuted candidate with real test
			// work, queue it so a zero-test outcome never stands as the
			// whole verification while a runnable contract exists.
			if next := escalateToSurfaceCandidate("no_tests_escalation", plan); next != nil {
				plans = append(plans, *next)
			}
			continue
		}

		if syntaxCheckBeforeProjectRunner(runner) {
			if report, syntaxOutput, ok := runSyntaxPreflightForPlan(ctx, runnerPlanLabel(ctx.RepoRoot, plan), runnerRoot, runner, syntaxPreflightDone); ok {
				combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan, syntaxOutput))
				executedCmds = append(executedCmds, sourceCheckCommandsForReport(ctx.RepoRoot, plan, planSourceFor(plan), types.ExecutedCommandOutcomeSyntaxPreflight, report)...)
				if report != nil && !report.Passed {
					finished := finishReport(qualifyChangeReport(report, plan, ctx.RepoRoot))
					payload := runTestsCombinedOutput(combinedOutputs)
					_, ref := StoreBlob(ctx, t.Name()+"-syntax-preflight", payload)
					summary := installFinishedReport(finished, fmt.Sprintf("[run_tests: %s] syntax preflight failed before project tests; raw output stored for inspection", runnerPlanLabel(ctx.RepoRoot, plan)))
					return types.ToolResult{
						ToolName:   t.Name(),
						Success:    false,
						Summary:    summary,
						RawRef:     ref,
						Refinement: runTestsRefinement(p, &plan, ctx.RepoRoot, "", len(payload)),
						Timestamp:  time.Now(),
					}, nil
				}
			}
		}

		// MainRepoRoot is threaded through for python venv probing:
		// during verify the worktree is a detached-HEAD checkout that
		// excludes gitignored paths (`.venv/` typically is), so the
		// venv lives at the user's main repo root, not under the
		// worktree. pythonInterpreter probes both roots in order.
		if plan.Runner == "python" && plan.Framework == pythonFrameworkDjango && strings.TrimSpace(plan.Suite) == "" {
			if inferred := inferDjangoSuiteFromChangePlan(ctx, ctx.RepoRoot); inferred != "" {
				plan.Suite = inferred
				logging.Info("[run_tests] python/django@%s inferred scoped suite %q from typed change paths",
					runnerPlanRel(ctx.RepoRoot, plan), inferred)
			}
		}
		cmdStr, extraFile := buildRunCommandForPlan(plan, plan.Suite, ctx.MainRepoRoot)
		existingTestRun, observedCommand := prepareExistingTestUnittestInvocation(ctx, plan)
		if existingTestRun != nil {
			defer existingTestRun.cleanup()
			cmdStr = observedCommand
		}
		junitRun, boundCommand, boundExtraFile, bindingErr := prepareJUnitRunnerInvocation(plan, cmdStr, extraFile)
		if bindingErr != nil {
			executedCmds = append(executedCmds, types.ExecutedCommand{
				Runner: runner, Framework: plan.Framework, WorkingDir: runnerPlanRel(ctx.RepoRoot, plan),
				Suite: strings.TrimSpace(plan.Suite), Command: cmdStr, Source: planSourceFor(plan),
				Outcome: types.ExecutedCommandOutcomeNotConfigured, ReasonCode: "junit_invocation_prepare_failed",
			})
			projectReports = append(projectReports, qualifyChangeReport(junitInvocationUnavailableReport("junit_invocation_prepare_failed", bindingErr), plan, ctx.RepoRoot))
			continue
		}
		cmdStr, extraFile = boundCommand, boundExtraFile
		if junitRun != nil {
			defer junitRun.Cleanup()
		}
		pytestRun, boundCommand, boundExtraFile, bindingErr := preparePytestRunnerInvocation(plan, cmdStr, extraFile)
		if bindingErr != nil {
			executedCmds = append(executedCmds, types.ExecutedCommand{
				Runner: runner, Framework: plan.Framework, WorkingDir: runnerPlanRel(ctx.RepoRoot, plan),
				Suite: strings.TrimSpace(plan.Suite), Command: cmdStr, Source: planSourceFor(plan),
				Outcome: types.ExecutedCommandOutcomeNotConfigured, ReasonCode: "pytest_invocation_prepare_failed",
			})
			projectReports = append(projectReports, qualifyChangeReport(junitInvocationUnavailableReport("pytest_invocation_prepare_failed", bindingErr), plan, ctx.RepoRoot))
			continue
		}
		cmdStr, extraFile = boundCommand, boundExtraFile
		if pytestRun != nil {
			defer pytestRun.cleanup()
		}

		// Same root cause as the python venv lookup — but for runners
		// where the dep is consumed by name from cwd (Node's
		// node_modules, Ruby's vendor, hvigor's oh_modules), we have
		// to put the dep AT cwd (= worktree). linkProjectDeps probes
		// the main repo for these gitignored dirs and symlinks them
		// into the worktree before exec. Best-effort — failures log
		// at warning and the runner's native "missing deps" error
		// still surfaces.
		linkProjectDeps(ctx.MainRepoRoot, runnerRoot, runner)
		if extraFile != "" && junitRun == nil && pytestRun == nil {
			defer os.Remove(extraFile)
		}

		// Wrap command with platform-appropriate resource caps + run
		// under the cross-platform process supervisor. Together these
		// guarantee:
		//   - context cancel kills the entire descendant tree (Unix:
		//     SIGKILL on negative pgid; Windows: TerminateJobObject)
		//   - memory cap (Unix: ulimit -v; Windows: JobMemoryLimit)
		//     so a runaway test can't OOM the host
		//   - CPU-time cap (Unix: ulimit -t; Windows:
		//     PerJobUserTimeLimit) so a CPU burner can't ignore the
		//     wall-clock timeout on multi-core hosts
		caps := verifyResourceCaps()
		invocationID := newNativeTestInvocationID()
		callerObserver, executionCommand := observeUnittestCalls(ctx, plan, existingTestRun, cmdStr, invocationID)
		wrappedCmd := wrapShellCommandWithCaps(executionCommand, caps)
		// Pre-exec diagnostic: surface the resolved subprocess command
		// + cwd so the operator can reproduce the failing run manually.
		// Without this the only "what was actually executed" record was
		// in the parser-output blob (compressed and not labelled by
		// command line). Customer reports of "verify says X is missing
		// but I just installed it" become tractable once the exact
		// invocation is in the log.
		logging.Info("[run_tests] %s exec: %s (cwd=%s timeout=%v)",
			runnerPlanLabel(ctx.RepoRoot, plan), cmdStr, runnerRoot, timeout)
		execCtx, cancel := context.WithTimeout(ctx.Context(), timeout)
		cmd := NewShellCommandContext(execCtx, wrappedCmd)
		cmd.Dir = runnerRoot
		cmd.Env = runnerExecutionEnv(runner, ctx.RepoRoot, runnerRoot, ctx.MainRepoRoot)
		if callerObserver != nil {
			cmd.Env = append(cmd.Env, callerObserver.environment())
		}
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		execStart := time.Now()
		supRes := SupervisedRun(execCtx, cmd, caps)
		execDuration := time.Since(execStart)
		cancel()
		runErr := supRes.Err
		output := buf.String()
		// Post-exec diagnostic: exit code + output size + stderr-ish
		// excerpt. The 300-byte head is enough to spot "command not
		// found" / "ModuleNotFoundError" / "BUILD FAILED" without
		// flooding the log; the full output is still in the blob.
		execExit := extractExitCode(runErr)
		logging.Info("[run_tests] %s exit=%d duration=%v output_bytes=%d excerpt=%q",
			runnerPlanLabel(ctx.RepoRoot, plan), execExit, execDuration, len(output),
			truncateForLog(output, 300))
		combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan, output))
		executedCmds = append(executedCmds, types.ExecutedCommand{
			InvocationID: invocationID,
			CallerCounts: finishUnittestCalls(callerObserver, invocationID),
			Runner:       runner,
			Framework:    plan.Framework,
			WorkingDir:   runnerPlanRel(ctx.RepoRoot, plan),
			Suite:        strings.TrimSpace(plan.Suite),
			Command:      cmdStr,
			ExitCode:     execExit,
			DurationMS:   execDuration.Milliseconds(),
			Source:       planSourceFor(plan),
			Outcome:      types.ExecutedCommandOutcomeExecuted,
		})
		setLastExecOutcome := func(outcome string) {
			if len(executedCmds) > 0 {
				executedCmds[len(executedCmds)-1].Outcome = outcome
			}
		}
		setLastExecReasonCode := func(reasonCode string) {
			reasonCode = strings.TrimSpace(reasonCode)
			if reasonCode != "" && len(executedCmds) > 0 {
				executedCmds[len(executedCmds)-1].ReasonCode = reasonCode
			}
		}
		// A caller cancellation/deadline is not a suite verdict. Stop before
		// parsing partial green output or borrowing an earlier probe's pass.
		// Actual command/output receipts above remain available for audit.
		if err := ctx.Context().Err(); err != nil {
			interrupted := &types.ChangeReport{}
			markVerificationInterrupted(err, interrupted)
			setLastExecReasonCode(interrupted.FailureReasonCode)
			projectReports = append(projectReports, qualifyChangeReport(interrupted, plan, ctx.RepoRoot))
			break
		}

		// Resource-exhaustion exits get classified explicitly so the
		// verify→plan retry hint surfaces "OOM" / "CPU limit" / "wall
		// timeout" — not the generic "tests failed" the planner would
		// otherwise see and re-derive a wrong corrective direction
		// from. The clearForReplan path consumes ChangeReport.FailureKind
		// in the heuristic hint.
		switch supRes.ExitKind {
		case SupervisedExitTimeout:
			setLastExecOutcome(types.ExecutedCommandOutcomeTimeout)
			payload := runTestsCombinedOutput(combinedOutputs)
			_, ref := StoreBlob(ctx, t.Name()+"-timeout", payload)
			refinement := runTestsRefinement(p, &plan, ctx.RepoRoot, "run_tests_timeout", len(payload))
			report := makeResourceExhaustionReport(types.ExecutedCommandOutcomeTimeout, fmt.Sprintf(
				"command timed out after %v (set timeout_seconds to bump)", timeout))
			if ref != "" {
				report.FailureSummaryBlobRef = ref
			}
			if adjusted, ok := probePrimarySuiteInfraReport(report.FailureKind, report.FailureSummary); ok {
				adjusted = finishReport(adjusted)
				summary := installFinishedReport(adjusted, finishedReportSummary(adjusted, fmt.Sprintf("[run_tests: %s] project suite timed out after verification_probe passed; local behavior verdict is passed with confidence warning", runnerPlanLabel(ctx.RepoRoot, plan))))
				return types.ToolResult{
					ToolName:   t.Name(),
					Success:    adjusted != nil && adjusted.Passed,
					Summary:    summary,
					RawRef:     ref,
					Refinement: refinement,
					Timestamp:  time.Now(),
				}, nil
			}
			summary := installFinishedReport(finishReport(qualifyChangeReport(report, plan, ctx.RepoRoot)),
				fmt.Sprintf("[run_tests: %s] command timed out after %v (set timeout_seconds to bump)", runnerPlanLabel(ctx.RepoRoot, plan), timeout))
			return types.ToolResult{
				ToolName:   t.Name(),
				Success:    false,
				Summary:    summary,
				RawRef:     ref,
				Refinement: refinement,
				Timestamp:  time.Now(),
			}, nil
		case SupervisedExitOOM:
			setLastExecOutcome(types.ExecutedCommandOutcomeOOM)
			payload := runTestsCombinedOutput(combinedOutputs)
			_, ref := StoreBlob(ctx, t.Name()+"-oom", payload)
			refinement := runTestsRefinement(p, &plan, ctx.RepoRoot, "run_tests_oom", len(payload))
			// Neutral structural label — no prescribed-cause list.
			// The model reads ChangeReport.FailureDetail (raw stderr)
			// and decides the fix. Pre-2026-04-30 this string carried
			// a "Either ... or ... or ..." prescription which is
			// system-side classification masquerading as context.
			report := makeResourceExhaustionReport(types.ExecutedCommandOutcomeOOM, fmt.Sprintf(
				"command killed by memory cap (limit=%d MiB).",
				caps.MemoryLimitBytes/(1024*1024)))
			if ref != "" {
				report.FailureSummaryBlobRef = ref
			}
			if adjusted, ok := probePrimarySuiteInfraReport(report.FailureKind, report.FailureSummary); ok {
				adjusted = finishReport(adjusted)
				summary := installFinishedReport(adjusted, finishedReportSummary(adjusted, fmt.Sprintf("[run_tests: %s] project suite hit memory cap after verification_probe passed; local behavior verdict is passed with confidence warning", runnerPlanLabel(ctx.RepoRoot, plan))))
				return types.ToolResult{
					ToolName:   t.Name(),
					Success:    adjusted != nil && adjusted.Passed,
					Summary:    summary,
					RawRef:     ref,
					Refinement: refinement,
					Timestamp:  time.Now(),
				}, nil
			}
			summary := installFinishedReport(finishReport(qualifyChangeReport(report, plan, ctx.RepoRoot)),
				fmt.Sprintf("[run_tests: %s] killed by memory cap (limit=%d MiB) — see ChangeReport.FailureSummary for retry guidance", runnerPlanLabel(ctx.RepoRoot, plan), caps.MemoryLimitBytes/(1024*1024)))
			return types.ToolResult{
				ToolName:   t.Name(),
				Success:    false,
				Summary:    summary,
				RawRef:     ref,
				Refinement: refinement,
				Timestamp:  time.Now(),
			}, nil
		case SupervisedExitCPULimit:
			setLastExecOutcome(types.ExecutedCommandOutcomeCPULimit)
			payload := runTestsCombinedOutput(combinedOutputs)
			_, ref := StoreBlob(ctx, t.Name()+"-cpu", payload)
			refinement := runTestsRefinement(p, &plan, ctx.RepoRoot, "run_tests_cpu_limit", len(payload))
			// Neutral structural label — see OOM branch above for
			// the rationale. Raw stderr is in FailureDetail.
			report := makeResourceExhaustionReport(types.ExecutedCommandOutcomeCPULimit, fmt.Sprintf(
				"command killed by CPU-time cap (limit=%ds).", caps.CPULimitSeconds))
			if ref != "" {
				report.FailureSummaryBlobRef = ref
			}
			if adjusted, ok := probePrimarySuiteInfraReport(report.FailureKind, report.FailureSummary); ok {
				adjusted = finishReport(adjusted)
				summary := installFinishedReport(adjusted, finishedReportSummary(adjusted, fmt.Sprintf("[run_tests: %s] project suite hit CPU cap after verification_probe passed; local behavior verdict is passed with confidence warning", runnerPlanLabel(ctx.RepoRoot, plan))))
				return types.ToolResult{
					ToolName:   t.Name(),
					Success:    adjusted != nil && adjusted.Passed,
					Summary:    summary,
					RawRef:     ref,
					Refinement: refinement,
					Timestamp:  time.Now(),
				}, nil
			}
			summary := installFinishedReport(finishReport(qualifyChangeReport(report, plan, ctx.RepoRoot)),
				fmt.Sprintf("[run_tests: %s] killed by CPU-time cap (limit=%ds) — see ChangeReport.FailureSummary for retry guidance", runnerPlanLabel(ctx.RepoRoot, plan), caps.CPULimitSeconds))
			return types.ToolResult{
				ToolName:   t.Name(),
				Success:    false,
				Summary:    summary,
				RawRef:     ref,
				Refinement: refinement,
				Timestamp:  time.Now(),
			}, nil
		}

		// Runner-binary-missing detection. Distinct from build failure
		// (compiler ran but project didn't compile) and tests-failed
		// (runner ran tests that reported red): the runner BINARY
		// itself isn't on PATH (`pytest: command not found`, exit 127,
		// stderr "executable file not found"). Re-running the planner
		// can't install software — fail-loud with a clean install hint
		// and let the verify→plan retry loop short-circuit on the new
		// FailureKindRunnerMissing tag.
		if missing, missingBinary, missingReason := detectRunnerMissingForPlan(plan, runErr, output); missing {
			// Surface which detection signal fired so operators (and
			// support engineers triaging "but pytest IS installed!"
			// reports) can tell apart the three failure modes —
			// shell exit 127, Go's exec.ErrNotFound, or output-pattern
			// match — and inspect the matching pattern when it's #3.
			label := runnerPlanLabel(ctx.RepoRoot, plan)
			logging.Info("[run_tests] %s runner_missing detected: binary=%q reason=%s exit=%d",
				label, missingBinary, missingReason, execExit)
			// Tier on tests_exist (matches the user's design fix C):
			// runner_missing + no tests in repo → downgrade to a
			// warning Pass, NOT a verify_failed. The plan didn't need
			// the runner to begin with (e.g. plan creates a bare
			// script in a repo with no test infrastructure); blocking
			// on a missing binary is a false negative.
			testsExist := !runnerHasNoTestWork(runner, runnerRoot)
			if !testsExist {
				logging.Warning("[run_tests] %s runner_missing AND no test work present (binary=%q) — downgrading to synthetic Passed with warning; install %s to enable real test execution",
					label, missingBinary, missingBinary)
				_, ref := StoreBlob(ctx, t.Name()+"-runner-missing-no-tests", strings.Join(combinedOutputs, "\n\n"))
				warning := warningPassedReport(runner, missingBinary, missingReason, execExit, output, ctx.Language)
				projectReports = append(projectReports, qualifyChangeReport(warning, plan, ctx.RepoRoot))
				combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan,
					fmt.Sprintf("[run_tests: %s] runner_missing %q, but no test work to do — verify pass-with-warning",
						label, missingBinary)))
				_ = ref
				// A missing binary with zero test work is also a typed
				// dead end — queue the next runnable candidate when the
				// surface has one, so the warning pass never stands
				// alone while a real test contract exists elsewhere.
				if next := escalateToSurfaceCandidate("runner_missing_escalation", plan); next != nil {
					plans = append(plans, *next)
				}
				continue
			}
			// Typed dead end with test work present: the runner binary is
			// missing but the surface may hold a different runnable
			// candidate (e.g. a Makefile check target when mvn is not
			// installed). Record the missing-runner outcome as command
			// evidence and continue with the escalation candidate instead
			// of failing the whole verification on an uninstallable tool.
			setLastExecOutcome(types.ExecutedCommandOutcomeRunnerMissing)
			if next := escalateToSurfaceCandidate("runner_missing_escalation", plan); next != nil {
				combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan,
					fmt.Sprintf("[run_tests: %s] runner binary %q missing (%s, exit=%d) — continuing with %s",
						label, missingBinary, missingReason, execExit, next.Runner)))
				plans = append(plans, *next)
				continue
			}
			if probe, ok := runPlanVerificationProbes(ctx, "runner_missing_verification_probe"); ok {
				carryVerificationDiagnostics(probe.Report)
				carriedProbeExecutionObservations = types.MergeVerificationProbeExecutionObservations(carriedProbeExecutionObservations, probe.ExecutionObservations)
				executedCmds = append(executedCmds, probe.Commands...)
				projectReports = append(projectReports, qualifyChangeReport(probe.Report, plan, ctx.RepoRoot))
				combinedOutputs = append(combinedOutputs, probe.Output)
				continue
			}
			payload := runTestsCombinedOutput(combinedOutputs)
			_, ref := StoreBlob(ctx, t.Name()+"-runner-missing", payload)
			report := makeRunnerMissingReport(runner, missingBinary, output, ctx.Language, missingReason, execExit)
			// env_recommend integration: when enabled, replace the
			// hardcoded hint with the new pipeline's diagnose +
			// recommend output. Falls through to the legacy hint on
			// disable / error so behaviour is byte-identical with
			// env_recommend_enabled=false.
			hint := runnerInstallHintForPlan(plan, missingBinary, ctx.Language)
			if envRec := envRecommendOutput(ctx, runner, output); envRec != "" {
				hint = envRec
			}
			report.FailureSummary = updateFailureSummaryWithHint(report.FailureSummary, hint)
			summary := installFinishedReport(finishReport(qualifyChangeReport(report, plan, ctx.RepoRoot)), runnerMissingToolResultSummary(
				ctx.Language, label,
				missingBinary, hint,
				missingReason, execExit, output))
			return types.ToolResult{
				ToolName:   t.Name(),
				Success:    false,
				Summary:    summary,
				RawRef:     ref,
				Refinement: runTestsRefinement(p, &plan, ctx.RepoRoot, "run_tests_runner_missing", len(payload)),
				Timestamp:  time.Now(),
			}, nil
		}

		if runner == "java" && junitRun == nil {
			reportDir := locateJUnitReportDir(runnerRoot)
			if reportDir == "" {
				projectReports = append(projectReports, qualifyChangeReport(makeBuildFailureReport("Java", output), plan, ctx.RepoRoot))
				continue
			}
			extraFile = reportDir
		}
		if runner == "hvigor" {
			reportDir := locateJUnitReportDir(runnerRoot)
			if reportDir == "" {
				projectReports = append(projectReports, qualifyChangeReport(makeBuildFailureReport("hvigor", output), plan, ctx.RepoRoot))
				continue
			}
			extraFile = reportDir
		}
		if (runner == "cmake" || runner == "meson") && junitRun == nil {
			produced := false
			if extraFile != "" {
				if info, err := os.Stat(extraFile); err == nil && info.Size() > 0 {
					produced = true
				}
			}
			if !produced {
				label := "CMake"
				if runner == "meson" {
					label = "Meson"
				}
				projectReports = append(projectReports, qualifyChangeReport(makeBuildFailureReport(label, output), plan, ctx.RepoRoot))
				continue
			}
		}

		var report *types.ChangeReport
		var err error
		if existingTestRun != nil {
			report, err = existingTestRun.readReport(ctx, execExit, output, runErr)
			if err != nil {
				// An optional observer failure cannot erase the native verdict or
				// route a real test failure through the probe fallback. Retain the
				// established parser result without publishing an execution receipt.
				existingTestRun.rows = nil
				report, err = parseRunnerOutputForPlan(plan, output, extraFile, cmdStr, runErr)
				if report != nil {
					report.VerificationDiagnostics = append(report.VerificationDiagnostics, types.VerificationDiagnostic{Source: types.WriteConstraintRunExistingTest, Category: "report_binding", Severity: "warning", Runner: runner, Framework: plan.Framework, WorkingDir: runnerPlanRel(ctx.RepoRoot, plan), ReasonCode: "existing_test_observation_unavailable", Detail: "Native unittest output is retained; current file-execution observation is unavailable and grants no execution receipt."})
				}
			}
		} else if pytestRun != nil {
			var digest string
			report, digest, err = pytestRun.readReport(output, cmdStr, runErr)
			if err == nil {
				report.VerificationDiagnostics = append(report.VerificationDiagnostics, types.VerificationDiagnostic{
					Source: "pytest_invocation_report", Category: "report_binding", Severity: "info",
					Runner: runner, Framework: plan.Framework, WorkingDir: runnerPlanRel(ctx.RepoRoot, plan),
					Command: cmdStr, ReasonCode: "pytest_current_report_bytes",
					Detail: fmt.Sprintf("report_path=%q sha256=%s; this receipt records current parsed bytes, not additional assertion coverage", pytestRun.reportPath, digest),
				})
			}
			// Keep errors on the established pytest text rerun path below.
			// Missing current JSON never falls back to the legacy report file.
		} else if junitRun != nil {
			var reportFiles []junitInvocationReportFile
			report, reportFiles, err = junitRun.ReadReport()
			if err != nil {
				// A successful command without a current bound report is not a
				// successful assertion, and an old red XML is not a current failure.
				report = junitInvocationUnavailableReport("junit_current_report_unavailable", err)
				err = nil
			} else if runErr != nil && report.Passed {
				// Preserve actual testcase rows, but do not let green XML mask a
				// nonzero current command. No synthetic failing assertion is added.
				report.Passed = false
				report.FailureKind = types.FailureKindVerificationIncomplete
				report.FailureReasonCode = "junit_current_command_failed"
				report.FailureSummary = fmt.Sprintf("current test command exited %d; its reported testcase results do not establish successful completion", execExit)
			}
			for _, file := range reportFiles {
				report.VerificationDiagnostics = append(report.VerificationDiagnostics, types.VerificationDiagnostic{
					Source: "junit_invocation_report", Category: "report_binding", Severity: "info",
					Runner: runner, Framework: plan.Framework, WorkingDir: runnerPlanRel(ctx.RepoRoot, plan),
					Command: cmdStr, ReasonCode: "junit_current_report_bytes",
					Detail: fmt.Sprintf("report_path=%q sha256=%s reporting_nonce=%q ambiguous_assertions=%q; this receipt records parsed bytes, not additional assertion coverage", file.Path, file.SHA256, file.Nonce, file.AmbiguousAssertions),
				})
			}
		} else {
			report, err = parseRunnerOutputForPlan(plan, output, extraFile, cmdStr, runErr)
		}
		if err != nil {
			reasonCode := parserErrorReasonCodeForPlan(plan, output, err)
			setLastExecOutcome(types.ExecutedCommandOutcomeParserError)
			setLastExecReasonCode(reasonCode)
			logging.Warning("[run_tests] parser error for %s reason=%s: %v", runnerPlanLabel(ctx.RepoRoot, plan), reasonCode, err)
			if shouldAttemptPytestTextFallback(plan) {
				fallback := runPytestTextFallback(ctx, plan, timeout, caps)
				if fallback != nil {
					fallbackReasonCode := ""
					fallbackOutcome := types.ExecutedCommandOutcomeExecuted
					if fallback.ParseErr != nil {
						fallbackOutcome = types.ExecutedCommandOutcomeParserError
						fallbackReasonCode = parserErrorReasonCodeForPlan(plan, fallback.Output, fallback.ParseErr)
						if fallbackReasonCode != "" && fallbackReasonCode != reasonCode {
							reasonCode = reasonCode + "," + fallbackReasonCode
						}
					}
					executedCmds = append(executedCmds, types.ExecutedCommand{
						InvocationID: fallback.InvocationID,
						Runner:       runner,
						Framework:    plan.Framework,
						WorkingDir:   runnerPlanRel(ctx.RepoRoot, plan),
						Suite:        strings.TrimSpace(plan.Suite),
						Command:      fallback.Command,
						ExitCode:     fallback.ExitCode,
						DurationMS:   fallback.Duration.Milliseconds(),
						Source:       "parser_error_fallback",
						Outcome:      fallbackOutcome,
						ReasonCode:   fallbackReasonCode,
					})
					combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan, fallback.Output))
					if fallback.ParseErr == nil && fallback.Report != nil {
						logging.Info("[run_tests] %s pytest text fallback parsed verdict passed=%v total=%d",
							runnerPlanLabel(ctx.RepoRoot, plan), fallback.Report.Passed, len(fallback.Report.TestResults))
						projectReports = append(projectReports, qualifyChangeReport(fallback.Report, plan, ctx.RepoRoot))
						continue
					}
					if fallback.ParseErr != nil {
						err = fmt.Errorf("%v; pytest text fallback parser failed: %v", err, fallback.ParseErr)
					}
				}
			}
			if probe, ok := runPlanVerificationProbes(ctx, "parser_error_verification_probe"); ok {
				carryVerificationDiagnostics(probe.Report)
				carriedProbeExecutionObservations = types.MergeVerificationProbeExecutionObservations(carriedProbeExecutionObservations, probe.ExecutionObservations)
				executedCmds = append(executedCmds, probe.Commands...)
				projectReports = append(projectReports, qualifyChangeReport(probe.Report, plan, ctx.RepoRoot))
				combinedOutputs = append(combinedOutputs, probe.Output)
				continue
			}
			payload := runTestsCombinedOutput(combinedOutputs)
			_, ref := StoreBlob(ctx, t.Name()+"-unparsed", payload)
			// A parser error must still leave a typed, durable report —
			// the audit chain and the verify state machine read reports,
			// not tool summaries. It is not authoritative evidence of a
			// code regression, so classify it separately from red tests.
			parserReport := &types.ChangeReport{
				Passed:            false,
				FailureKind:       types.FailureKindParserError,
				FailureReasonCode: strings.TrimSpace(reasonCode),
				FailureSummary:    fmt.Sprintf("runner output parser failed (reason_code=%s): %v", reasonCode, err),
			}
			if ref != "" {
				parserReport.FailureSummaryBlobRef = ref
			}
			summary := installFinishedReport(finishReport(qualifyChangeReport(parserReport, plan, ctx.RepoRoot)),
				fmt.Sprintf("[run_tests: %s] output parser failed: %v — raw output stored for inspection", runnerPlanLabel(ctx.RepoRoot, plan), err))
			return types.ToolResult{
				ToolName:   t.Name(),
				Success:    false,
				Summary:    summary,
				RawRef:     ref,
				Refinement: runTestsRefinement(p, &plan, ctx.RepoRoot, "run_tests_unparsed_output", len(payload)),
				Timestamp:  time.Now(),
			}, nil
		}
		bindNativeTestResultInvocation(report, invocationID)
		if report != nil && report.NormalizeVerificationStatus() == types.VerificationStatusUnavailable {
			if report.FailureKind == types.FailureKindParserError {
				setLastExecOutcome(types.ExecutedCommandOutcomeParserError)
			}
			if strings.TrimSpace(report.FailureReasonCode) != "" {
				setLastExecReasonCode(report.FailureReasonCode)
			}
		}
		if reportHasNoExecutedTests(report) && runnerPlanHasTypedTestSignal(surface, plan, ctx.RepoRoot) {
			setLastExecOutcome(types.ExecutedCommandOutcomeZeroTests)
			label := runnerPlanLabel(ctx.RepoRoot, plan)
			logging.Info("[run_tests] %s parser reported zero executed tests despite typed test signal", label)
			if shouldPreservePythonPytestZeroTests(plan) {
				logging.Info("[run_tests] %s zero-test outcome is from an explicit pytest surface; preserving NoTestsRunners instead of escalating to unittest", label)
				projectReports = append(projectReports, qualifyChangeReport(report, plan, ctx.RepoRoot))
				continue
			}
			if next := escalateToSurfaceCandidate("zero_tests_escalation", plan); next != nil {
				projectReports = append(projectReports, qualifyChangeReport(report, plan, ctx.RepoRoot))
				combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan,
					fmt.Sprintf("[run_tests: %s] runner reported zero tests despite typed test signal — continuing with %s",
						label, runnerPlanLabel(ctx.RepoRoot, *next))))
				plans = append(plans, *next)
				continue
			}
			logging.Info("[run_tests] %s zero-test outcome has no remaining typed escalation candidate — preserving as NoTestsRunners", label)
			projectReports = append(projectReports, qualifyChangeReport(report, plan, ctx.RepoRoot))
			continue
		}
		report = qualifyChangeReport(report, plan, ctx.RepoRoot)
		existingTestExecutions = appendExistingTestExecutionReceipts(existingTestExecutions, existingTestExecutionReceipts(ctx, plan, report, surface, executedCmds, existingTestRun))
		projectReports = append(projectReports, report)
		// A passing syntax/static check is useful evidence, but it cannot
		// stand in for an independently discovered behavior-capable suite.
		// Recompute the provisional changed-path ledger from typed command
		// rows and queue the plan-touched runner when execution capability is
		// still missing. No command/prose inspection participates here.
		provisional := provisionalReport(mergeChangeReports(projectReports))
		if changeReportHasExecutionCapabilityDebt(provisional) {
			if next := escalateToSurfaceCandidate("execution_capability_escalation", plan); next != nil {
				combinedOutputs = append(combinedOutputs, renderRunnerOutputSection(plan,
					fmt.Sprintf("[run_tests: %s] target execution has not been established by current changed-path evidence; continuing with independent %s verification surface",
						runnerPlanLabel(ctx.RepoRoot, plan), runnerPlanLabel(ctx.RepoRoot, *next))))
				plans = append(plans, *next)
			}
		}
	}

	// A pre-suite probe and an independently executed project suite are two
	// complementary verification lanes. Keep the passed probe report in the
	// aggregate after the project runner executes; otherwise its typed changed
	// identity and contract evidence vanish exactly when the real suite is
	// available, leaving cross-language meta-runners unable to close source-path
	// coverage. Commands were already recorded above, so this only preserves the
	// structured TestResults/diagnostics once.
	report := mergeChangeReports(projectReports)
	if preSuiteProbe != nil && preSuiteProbe.Report != nil && !preSuiteProbeConsumed &&
		preSuiteProbe.Report.NormalizeVerificationStatus() == types.VerificationStatusPassed {
		preSuiteProbeConsumed = true
		report = mergeChangeReports([]*types.ChangeReport{preSuiteProbe.Report, report})
	}
	if plan := ctx.Mutable.ChangePlan(); plan != nil {
		report.PlanID = plan.ID
	}
	report.GeneratedAt = time.Now()

	payload := runTestsCombinedOutput(combinedOutputs)
	_, ref := StoreBlob(ctx, t.Name(), payload)
	// Module D: propagate the blob ref onto the report so the
	// planner's iteration-history section + retry hint can point
	// the next attempt at the FULL stderr (paged via read_file
	// offset/limit) when the summary alone isn't enough to decide.
	if ref != "" {
		report.FailureSummaryBlobRef = ref
	}
	report = finishReport(report)
	summary := installFinishedReport(report, finishedReportSummary(report, renderAggregateTestSummary(ctx.RepoRoot, plans, projectReports, report)))
	if ref == "" {
		ref = report.FailureSummaryBlobRef
	}
	success := report.Passed
	logging.Info("[run_tests] projects=%d passed=%v total=%d failed=%d",
		len(projectReports), report.Passed, len(report.TestResults), countFailed(report.TestResults))

	return types.ToolResult{
		ToolName:   t.Name(),
		Success:    success,
		Summary:    summary,
		RawRef:     ref,
		Refinement: runTestsRefinement(p, singleRunTestsPlanForRefinement(plans), ctx.RepoRoot, "", len(payload)),
		Timestamp:  time.Now(),
	}, nil
}

func runTestsCombinedOutput(outputs []string) string {
	return strings.Join(outputs, "\n\n")
}

func singleRunTestsPlanForRefinement(plans []runnerPlan) *runnerPlan {
	if len(plans) != 1 {
		return nil
	}
	return &plans[0]
}

func runTestsRefinement(params runTestsParams, plan *runnerPlan, repoRoot, reason string, payloadBytes int) *types.ToolRefinementHint {
	reason = strings.TrimSpace(reason)
	if reason == "" && payloadBytes <= MaxInlineBytes {
		return nil
	}
	if reason == "" {
		reason = "run_tests_output_truncated"
	}
	hint := types.ToolRefinementHint{
		ReasonCode:        reason,
		ResultTruncated:   payloadBytes > MaxInlineBytes,
		PreferredNextTool: "run_tests",
		PreferredParams:   runTestsRefinementPreferredParams(params, plan, repoRoot, reason),
		RequiredFields:    runTestsRefinementRequiredFields(params, plan, repoRoot, reason),
	}
	normalized := types.NormalizeToolRefinementHint(hint)
	if normalized.Empty() {
		return nil
	}
	return &normalized
}

func runTestsRefinementPreferredParams(params runTestsParams, plan *runnerPlan, repoRoot, reason string) map[string]string {
	preferred := map[string]string{}
	set := func(key, value string) {
		value = strings.TrimSpace(value)
		if value != "" {
			preferred[key] = value
		}
	}
	if plan != nil {
		set("runner", plan.Runner)
		set("framework", plan.Framework)
		set("working_dir", runnerPlanRel(repoRoot, *plan))
		set("suite", plan.Suite)
	} else {
		set("runner", params.Runner)
		set("framework", params.Framework)
		set("working_dir", params.WorkingDir)
		set("suite", params.Suite)
	}
	if params.TimeoutSeconds > 0 {
		set("timeout_seconds", fmt.Sprintf("%d", params.TimeoutSeconds))
	} else if reason == "run_tests_timeout" {
		set("timeout_seconds", fmt.Sprintf("%d", RunTestsDefaultTimeoutSeconds()))
	}
	if params.DryRun {
		set("dry_run", "true")
	}
	if len(preferred) == 0 {
		return nil
	}
	return preferred
}

func runTestsRefinementRequiredFields(params runTestsParams, plan *runnerPlan, repoRoot, reason string) []string {
	hasRunner := strings.TrimSpace(params.Runner) != ""
	hasWorkingDir := strings.TrimSpace(params.WorkingDir) != ""
	hasSuite := strings.TrimSpace(params.Suite) != ""
	if plan != nil {
		hasRunner = hasRunner || strings.TrimSpace(plan.Runner) != ""
		hasWorkingDir = hasWorkingDir || strings.TrimSpace(runnerPlanRel(repoRoot, *plan)) != ""
		hasSuite = hasSuite || strings.TrimSpace(plan.Suite) != ""
	}
	var required []string
	add := func(field string) {
		for _, existing := range required {
			if existing == field {
				return
			}
		}
		required = append(required, field)
	}
	switch reason {
	case "run_tests_timeout", "run_tests_oom", "run_tests_cpu_limit":
		if !hasSuite {
			add("suite")
		}
		if !hasWorkingDir {
			add("working_dir")
		}
	case "run_tests_runner_missing":
		if !hasRunner {
			add("runner")
		}
		add("verification_probe")
	case "run_tests_unparsed_output":
		if !hasRunner {
			add("runner")
		}
		if !hasSuite {
			add("suite")
		}
	case "run_tests_output_truncated":
		if !hasSuite {
			add("suite")
		}
		if !hasWorkingDir {
			add("working_dir")
		}
	}
	return required
}

func validateRunTestsSuiteSelector(suite string) string {
	selector := strings.TrimSpace(suite)
	if selector == "" {
		return ""
	}
	for _, tok := range strings.Fields(selector) {
		if strings.HasPrefix(tok, "-") {
			return fmt.Sprintf("run_tests rejected: suite=%q contains CLI option token %q. The `suite` field is a test selector only; remove runner flags from `suite` so the executor can build the command from typed parameters.", suite, tok)
		}
	}
	return ""
}

func normalizeRunTestsCandidateSuiteSelector(p *runTestsParams, surface types.TestSurface) string {
	if p == nil {
		return ""
	}
	selector := strings.TrimSpace(p.Suite)
	candidateID, suite, ok := strings.Cut(selector, "::")
	if !ok || strings.TrimSpace(candidateID) == "" || strings.TrimSpace(suite) == "" {
		return ""
	}
	candidateID = strings.TrimSpace(candidateID)
	suite = strings.TrimSpace(suite)
	for _, cand := range surface.Candidates {
		if strings.TrimSpace(cand.ID) != candidateID {
			continue
		}
		if existing := strings.TrimSpace(p.Runner); existing != "" && existing != strings.TrimSpace(cand.Runner) {
			return fmt.Sprintf("run_tests rejected: suite=%q selects %s but runner=%q was also provided; use runner=%q or leave runner empty", selector, candidateID, existing, strings.TrimSpace(cand.Runner))
		}
		if existing := strings.TrimSpace(p.Framework); existing != "" && existing != strings.TrimSpace(cand.Framework) {
			return fmt.Sprintf("run_tests rejected: suite=%q selects %s but framework=%q was also provided; use framework=%q or leave framework empty", selector, candidateID, existing, strings.TrimSpace(cand.Framework))
		}
		if existing := normalizeSuiteWorkingDirForCompare(p.WorkingDir); strings.TrimSpace(p.WorkingDir) != "" && existing != normalizeSuiteWorkingDirForCompare(cand.WorkingDir) {
			return fmt.Sprintf("run_tests rejected: suite=%q selects %s but working_dir=%q was also provided; use working_dir=%q or leave working_dir empty", selector, candidateID, strings.TrimSpace(p.WorkingDir), strings.TrimSpace(cand.WorkingDir))
		}
		p.Runner = strings.TrimSpace(cand.Runner)
		p.Framework = strings.TrimSpace(cand.Framework)
		p.WorkingDir = normalizeSuiteWorkingDirForCompare(cand.WorkingDir)
		p.Suite = suite
		return ""
	}
	return ""
}

func normalizeSuiteWorkingDirForCompare(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "."
	}
	return filepath.ToSlash(filepath.Clean(value))
}

func validateRunTestsSuiteSelectorAgainstSurface(suite string, surface types.TestSurface) string {
	selector := strings.TrimSpace(suite)
	if selector == "" {
		return ""
	}
	for _, cand := range surface.Candidates {
		id := strings.TrimSpace(cand.ID)
		if id == "" || selector != id {
			continue
		}
		framework := strings.TrimSpace(cand.Framework)
		if framework == "" {
			framework = "(empty)"
		}
		workingDir := strings.TrimSpace(cand.WorkingDir)
		if workingDir == "" {
			workingDir = "."
		}
		return fmt.Sprintf("run_tests rejected: suite=%q is a typed TestSurface candidate id, not a language test selector. Select that candidate with runner=%q, framework=%q, working_dir=%q and leave suite empty, or set suite to a real test file/node-id/filter.", suite, strings.TrimSpace(cand.Runner), framework, workingDir)
	}
	return ""
}

func shouldRunPreSuiteVerificationProbes(ctx *types.BusContext, dryRunProbe bool) bool {
	return ctx != nil && ctx.PipelineStage == types.StageVerify && !dryRunProbe
}

// runExpectedFailureVerificationProbeBaselines executes only probes that ask
// for a pre-change failure against the immutable main-repository snapshot.
// This is deliberately narrower than full baseline-suite capture: the same
// bounded probe is compared before and after the change, so the model cannot
// obtain regression authority merely by asserting expects_baseline_failure.
// The returned commands are evidence records only; an unavailable or
// unexpectedly passing baseline weakens proof but cannot turn a passing
// post-change behavior check into a fabricated code failure.
func runExpectedFailureVerificationProbeBaselines(ctx *types.BusContext, source string) []types.ExecutedCommand {
	return runProbeBaselines(ctx, nil)
}

func runProbeBaselines(ctx *types.BusContext, reviewed map[string]types.ExecutedCommand) []types.ExecutedCommand {
	if ctx == nil || ctx.Mutable == nil {
		return nil
	}
	plan := ctx.Mutable.ChangePlan()
	if plan == nil {
		return nil
	}
	mainRoot := strings.TrimSpace(ctx.MainRepoRoot)
	activeRoot := strings.TrimSpace(ctx.RepoRoot)
	mainAbs := verificationProbeCanonicalAbs(mainRoot)
	activeAbs := verificationProbeCanonicalAbs(activeRoot)
	baselineAvailable := mainRoot != "" && activeRoot != "" && filepath.Clean(mainAbs) != filepath.Clean(activeAbs)
	if baselineAvailable {
		if info, err := os.Stat(mainAbs); err != nil || !info.IsDir() {
			baselineAvailable = false
		}
	}

	var commands []types.ExecutedCommand
	for _, probe := range types.ChangePlanVerificationProbes(plan) {
		if !probe.ExpectsBaselineFailure {
			continue
		}
		if command, ok := reviewed[probe.ID]; ok {
			commands = append(commands, command)
			continue
		}
		id := strings.TrimSpace(probe.ID)
		if id == "" {
			id = "probe"
		}
		if !baselineAvailable {
			// No main snapshot to probe: the row carries the fourth code of
			// the baseline reason family, and BaselineProbeReasonCode stays
			// empty — no inner probe ran, so there is no inner reason
			// (fold-in round six; pinned by run_tests_fold_in6_test.go).
			commands = append(commands, types.ExecutedCommand{
				Runner:     "verification_probe",
				Framework:  strings.TrimSpace(probe.Language),
				WorkingDir: strings.TrimSpace(probe.WorkingDir),
				Command:    "verification_probe_baseline:" + id,
				Source:     verificationProbeBaselineSource,
				Outcome:    types.ExecutedCommandOutcomeBaselineUnavailable,
				ReasonCode: verificationProbeBaselineSnapshotUnavailableReasonCode,
			})
			continue
		}

		baselineCtx := ctx.ShallowClone()
		baselineCtx.RepoRoot = mainAbs
		baselineCtx.MainRepoRoot = mainAbs
		command := verificationProbeBaselineCommand(id, runSingleVerificationProbe(baselineCtx, probe, verificationProbeBaselineSource))
		if command.Framework == "" {
			command.Framework = strings.TrimSpace(probe.Language)
		}
		if command.WorkingDir == "" {
			command.WorkingDir = strings.TrimSpace(probe.WorkingDir)
		}
		logging.Info("[run_tests] verification_probe baseline id=%s root=%s outcome=%s reason=%s probe_reason=%s",
			id, mainAbs, command.Outcome, command.ReasonCode, command.BaselineProbeReasonCode)
		commands = append(commands, command)
	}
	return commands
}

// verificationProbeBaselineCommand projects the inner probe run against the
// immutable main snapshot into the baseline evidence row (fold-in round
// five, finding BB): the row keeps the inner probe's identity fields (exit
// code, duration, framework, working dir), but its Outcome is one of the
// three baseline members and its ReasonCode is that member's baseline
// family code — never the inner probe's reason, which is kept as the typed
// BaselineProbeReasonCode detail for the probe_baseline confidence lane. A
// baseline row therefore never enters the unavailable-reason lane through
// its ReasonCode (the round-four producer copied the inner row and only
// overwrote an EMPTY ReasonCode, so verification_probe_module_not_found
// stayed on the reason lane of a baseline_unavailable row).
func verificationProbeBaselineCommand(id string, result verificationProbeRunResult) types.ExecutedCommand {
	command := types.ExecutedCommand{
		Runner:  "verification_probe",
		Outcome: types.ExecutedCommandOutcomeBaselineUnavailable,
	}
	if len(result.Commands) > 0 {
		command = result.Commands[0]
	}
	command.Runner = "verification_probe"
	command.Source = verificationProbeBaselineSource
	command.Command = "verification_probe_baseline:" + id
	command.BaselineProbeReasonCode = strings.TrimSpace(command.ReasonCode)
	switch {
	case result.Report != nil && result.Report.NormalizeVerificationStatus() == types.VerificationStatusFailed && result.Report.FailureKind == types.FailureKindTestsFailed:
		command.Outcome = types.ExecutedCommandOutcomeExpectedFailureObserved
		command.ReasonCode = verificationProbeBaselineObservedReasonCode
	case result.Report != nil && result.Report.NormalizeVerificationStatus() == types.VerificationStatusPassed:
		command.Outcome = types.ExecutedCommandOutcomeExpectedFailureNotObserved
		command.ReasonCode = verificationProbeBaselineNotObservedReasonCode
	default:
		command.Outcome = types.ExecutedCommandOutcomeBaselineUnavailable
		command.ReasonCode = verificationProbeBaselineUnavailableReasonCode
	}
	return command
}

func verificationProbePassProjectSuiteContinuationReason(ctx *types.BusContext, probeReport *types.ChangeReport, surface types.TestSurface, plans []runnerPlan, planSources map[string]string) string {
	if cand := selectedSurfaceCandidate(surface); cand == nil || !cand.HasTestSignal {
		return ""
	}
	var plan *types.ChangePlan
	if ctx != nil && ctx.Mutable != nil {
		plan = ctx.Mutable.ChangePlan()
	}
	if len(types.RequiredExistingTestPaths(plan)) > 0 {
		return requiredExistingTestContinuation
	}
	// A cumulative replan is verifying changes that remain applied from one or
	// more earlier plans. A passing bounded probe for the active repair cannot
	// supersede an earlier exact project-suite failure, even when it covers the
	// active changed path and contract. Continue into the already-detected
	// project suite so the proof ledger receives an independently executable
	// result for the whole retained scope. SourcePlanIDs are controller-owned
	// typed provenance; no plan prose or failure text is inspected here.
	if changePlanHasCumulativeVerificationProvenance(plan) {
		return verificationProbeContinuationCumulativeScope
	}
	if hasRunnerPlanWithSource(ctxRepoRoot(ctx), plans, planSources, verificationProbeContinuationSourceImpactTestSurface) {
		return verificationProbeContinuationImpactRelatedTestSurface
	}
	// A passed bounded probe is authoritative only for the changed source
	// paths it actually covers. Evaluate that typed coverage before deciding
	// to skip an already-detected project suite; finishReport used to discover
	// the mismatch only after the suite had been discarded.
	if verificationProbeHasUncoveredChangedPathWithMatchingRunner(ctx, probeReport, plans) {
		return verificationProbeContinuationChangedPathUncovered
	}
	// A bounded probe may skip a detected project suite only when it covers every
	// required typed contract, including fallback contracts. The downstream
	// proof ledger treats missing fallback refs as an open soft obligation; if a
	// deterministic project suite is already available, skipping it here creates
	// an impossible follow-up that can only rerun the same bounded probe. Running
	// the suite gives that obligation independent concrete coverage without
	// promoting noisy fallback text into a hard validation gate.
	if len(verificationProbeMissingObservedContractRefs(plan, probeReport)) > 0 {
		return verificationProbeContinuationMissingPlanContractRef
	}
	if changePlanTouchesTestOrSpecPath(plan) {
		return verificationProbeContinuationPlanTouchesTestPath
	}
	if verificationProbeMissingChangedSymbolRefs(plan) {
		return verificationProbeContinuationMissingChangedSymbolRef
	}
	return ""
}

func changePlanHasCumulativeVerificationProvenance(plan *types.ChangePlan) bool {
	if plan == nil || plan.CumulativeVerificationScope == nil {
		return false
	}
	for _, id := range plan.CumulativeVerificationScope.SourcePlanIDs {
		if strings.TrimSpace(id) != "" {
			return true
		}
	}
	return false
}

func verificationProbeHasUncoveredChangedPathWithMatchingRunner(ctx *types.BusContext, probeReport *types.ChangeReport, plans []runnerPlan) bool {
	if ctx == nil || ctx.Mutable == nil || probeReport == nil || len(plans) == 0 {
		return false
	}
	plan := ctx.Mutable.ChangePlan()
	if plan == nil {
		return false
	}
	targetPaths := types.ChangePlanVerificationTargetPaths(plan, ctx.Mutable.WriteWorkflowRun())
	targets, targetFamilies := recognizedChangedSourcePaths(targetPaths)
	if len(targets) == 0 {
		return false
	}
	covered := changedPathCoverageFromPassedProbes(plan, probeReport, targets, targetFamilies)
	for _, path := range targets {
		if _, ok := covered[path]; ok {
			continue
		}
		for _, runnerPlan := range plans {
			runnerFamilies := sourceVerificationLanguageFamilies(
				types.VerificationLanguageFamiliesFromRunner(runnerPlan.Runner, runnerPlan.Framework),
			)
			if verificationLanguageFamiliesIntersect(targetFamilies[path], runnerFamilies) &&
				repoPathWithinWorkingDir(path, runnerPlanRel(ctx.RepoRoot, runnerPlan)) {
				return true
			}
		}
	}
	return false
}

func hasRunnerPlanWithSource(repoRoot string, plans []runnerPlan, planSources map[string]string, source string) bool {
	return len(filterRunnerPlansBySource(repoRoot, plans, planSources, source)) > 0
}

func filterRunnerPlansBySource(repoRoot string, plans []runnerPlan, planSources map[string]string, source string) []runnerPlan {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil
	}
	var out []runnerPlan
	for _, plan := range plans {
		key := testSurfaceCandidateKey(plan.Runner, plan.Framework, runnerPlanRel(repoRoot, plan))
		if strings.TrimSpace(planSources[key]) == source {
			out = append(out, plan)
		}
	}
	return out
}

func verificationProbeContinuationAllowsInfraDowngrade(reason string) bool {
	switch strings.TrimSpace(reason) {
	case verificationProbeContinuationPlanTouchesTestPath,
		verificationProbeContinuationImpactRelatedTestSurface:
		return true
	default:
		return false
	}
}

func verificationProbeFailureAllowsProjectSuiteContinuation(report *types.ChangeReport, surface types.TestSurface, plans []runnerPlan) bool {
	if report == nil || report.Passed || len(plans) == 0 {
		return false
	}
	cand := selectedSurfaceCandidate(surface)
	if cand == nil || !cand.HasTestSignal {
		return false
	}
	failed := countFailed(report.TestResults)
	if failed == 0 || len(report.VerificationDiagnostics) < failed {
		return false
	}
	return verificationProbeDiagnosticsAreNonAuthoritative(report)
}

func verificationProbeUnavailableAllowsProjectSuiteContinuation(report *types.ChangeReport, surface types.TestSurface, plans []runnerPlan) bool {
	if report == nil || report.Passed || len(plans) == 0 {
		return false
	}
	cand := selectedSurfaceCandidate(surface)
	if cand == nil || !cand.HasTestSignal {
		return false
	}
	if report.FailureKind == types.FailureKindRunnerMissing {
		return true
	}
	return report.NormalizeVerificationStatus() == types.VerificationStatusUnavailable &&
		verificationProbeDiagnosticsAreNonAuthoritative(report)
}

func verificationProbeDiagnosticsAreNonAuthoritative(report *types.ChangeReport) bool {
	if report == nil {
		return false
	}
	// runPlanVerificationProbes carries language-specific diagnostics on the
	// provisional report, while some generic probe-authoring classifications
	// (for example a Python top-level exception) are minted from the typed
	// ExecutedCommand only when finishReport runs.  The continuation decision
	// necessarily happens before finishReport, so evaluate the same typed
	// command rows here as well.  Otherwise an authoring-broken bounded probe
	// can suppress an independently discovered project suite even though the
	// final report would later classify that probe as non-authoritative.
	diagnostics := mergeVerificationDiagnostics(
		report.VerificationDiagnostics,
		verificationDiagnosticsFromExecutedCommands(report.ExecutedCommands),
	)
	failed := countFailed(report.TestResults)
	if failed == 0 || len(diagnostics) < failed {
		return false
	}
	seen := false
	for _, diag := range diagnostics {
		if strings.EqualFold(strings.TrimSpace(diag.Severity), "error") {
			return false
		}
		switch strings.TrimSpace(diag.Category) {
		case "probe_authoring", "probe_import_or_environment", "probe_unavailable", "probe_comparator_authority":
			seen = true
		default:
			return false
		}
	}
	return seen
}

func verificationProbeMissingRequiredContractRefs(plan *types.ChangePlan) []string {
	if plan == nil {
		return nil
	}
	required := types.HardRequiredWriteBehaviorContractIDs(types.ChangePlanVerificationBehaviorContracts(plan))
	if len(required) == 0 {
		return nil
	}
	covered := map[string]struct{}{}
	for _, probe := range types.ChangePlanVerificationProbes(plan) {
		for _, ref := range probe.ContractRefs {
			ref = strings.TrimSpace(ref)
			if ref != "" {
				covered[ref] = struct{}{}
			}
		}
	}
	return sortedStringSet(subtractStringSet(required, covered))
}

func verificationProbeMissingRequiredIncludingFallbackContractRefs(plan *types.ChangePlan) []string {
	if plan == nil {
		return nil
	}
	required := types.RequiredWriteBehaviorContractIDs(types.ChangePlanVerificationBehaviorContracts(plan), true)
	if len(required) == 0 {
		return nil
	}
	covered := map[string]struct{}{}
	for _, probe := range types.ChangePlanVerificationProbes(plan) {
		for _, ref := range probe.ContractRefs {
			ref = strings.TrimSpace(ref)
			if ref != "" {
				covered[ref] = struct{}{}
			}
		}
	}
	return sortedStringSet(subtractStringSet(required, covered))
}

// Suite continuation reads successful, admitted observations, not the plan's
// list of intended checks. In particular, Python target execution cannot
// substitute for per-contract assertions or suppress an available native suite.
func verificationProbeMissingObservedContractRefs(plan *types.ChangePlan, report *types.ChangeReport) []string {
	if plan == nil {
		return nil
	}
	contracts := types.ChangePlanVerificationBehaviorContracts(plan)
	required := types.RequiredWriteBehaviorContractIDs(contracts, true)
	covered := types.CoveredWriteBehaviorContractIDs(contracts, verificationConfidenceRecords(plan, report, nil))
	return sortedStringSet(subtractStringSet(required, covered))
}

func verificationProbeMissingChangedSymbolRefs(plan *types.ChangePlan) bool {
	if plan == nil || len(types.HardRequiredWriteBehaviorContractIDs(types.ChangePlanVerificationBehaviorContracts(plan))) == 0 {
		return false
	}
	for _, probe := range types.ChangePlanVerificationProbes(plan) {
		for _, ref := range probe.ChangedSymbolRefs {
			if strings.TrimSpace(ref) != "" {
				return false
			}
		}
	}
	return true
}

func changePlanTouchesTestOrSpecPath(plan *types.ChangePlan) bool {
	if plan == nil {
		return false
	}
	for _, p := range types.ChangePlanVerificationTargetPaths(plan, nil) {
		if types.LooksLikeTestFilePath(p) {
			return true
		}
	}
	for _, change := range plan.Changes {
		if types.LooksLikeTestFilePath(change.Path) {
			return true
		}
	}
	return false
}

func selectedSurfaceCandidate(surface types.TestSurface) *types.TestSurfaceCandidate {
	if strings.TrimSpace(surface.SelectedID) != "" {
		for i := range surface.Candidates {
			if surface.Candidates[i].ID == surface.SelectedID {
				cand := surface.Candidates[i]
				return &cand
			}
		}
	}
	if len(surface.Candidates) == 0 {
		return nil
	}
	cand := surface.Candidates[0]
	return &cand
}

// plannerProbeAuthorityPlan preserves the active target/contract scope while
// replacing its probe roster with the one-off probe that actually ran. Without
// this snapshot, a planner dry-run can accidentally borrow coverage from a
// stored plan probe that happens to share an assertion id.
func plannerProbeAuthorityPlan(active *types.ChangePlan, probe types.VerificationProbe) *types.ChangePlan {
	if active == nil {
		return nil
	}
	copyPlan := *active
	copyPlan.VerificationProbes = []types.VerificationProbe{probe}
	if active.CumulativeVerificationScope != nil {
		copyScope := *active.CumulativeVerificationScope
		copyScope.VerificationProbes = nil
		copyPlan.CumulativeVerificationScope = &copyScope
	}
	return &copyPlan
}

// renderRunTestsProbeGranularitySummary is a pure display projection. All
// installed-report exits compose it with, never instead of, the worktree audit.
func renderRunTestsProbeGranularitySummary(report *types.ChangeReport) string {
	if report != nil {
		for _, record := range report.VerificationConfidence {
			if note := types.VerificationProbeExecutionGranularityNote(record); note != "" {
				return "\n" + note // one boundary disclosure, not one per reference
			}
		}
	}
	return ""
}

func renderPlannerVerificationProbeSummary(report *types.ChangeReport, surface types.TestSurface) string {
	status := report.NormalizeVerificationStatus()
	passed, total := report.Score()
	if total < 0 {
		total = 0
	}
	if passed < 0 {
		passed = 0
	}
	verdict := "UNAVAILABLE"
	switch status {
	case types.VerificationStatusPassed:
		verdict = "PASSED"
	case types.VerificationStatusFailed:
		verdict = "FAILED"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[run_tests: planner_probe verdict=%s] bounded planner observation: %d/%d passed.", verdict, passed, total)
	if cand := selectedSurfaceCandidate(surface); cand != nil && cand.HasTestSignal {
		fmt.Fprintf(&b, " Default project suite candidate %s was detected but was not executed by this planner probe; this observation does not replace a project-suite verdict.", cand.ID)
	}
	if prefix := plannerProbeProjectScopePrefix(report); prefix != "" {
		fmt.Fprintf(&b, " If declaring an assertion from the unexecuted candidate in the probe directory, prefix both assertion_suite and assertion_id once with %q.", prefix)
	}
	if status == types.VerificationStatusPassed {
		if report.HasTargetExecutionCoverage() {
			b.WriteString(" Typed authority: the executor reported execution/behavior coverage for at least one changed target; a pass does not independently prove each declared contract or no-change eligibility.")
		} else {
			b.WriteString(" Typed authority: observation_only; no compatible changed-target execution/behavior coverage was established, so this result cannot authorize changes: [].")
		}
	} else if strings.TrimSpace(report.FailureSummary) != "" {
		fmt.Fprintf(&b, " %s", strings.TrimSpace(report.FailureSummary))
	}
	return b.String()
}

func renderVerificationProbePrimarySummary(report *types.ChangeReport, surface types.TestSurface) string {
	status := report.NormalizeVerificationStatus()
	passed, total := report.Score()
	if total < 0 {
		total = 0
	}
	if passed < 0 {
		passed = 0
	}
	verdict := "UNAVAILABLE"
	switch status {
	case types.VerificationStatusPassed:
		verdict = "PASSED"
	case types.VerificationStatusFailed:
		verdict = "FAILED"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[run_tests: verification_probes verdict=%s] bounded verification probes: %d/%d passed.",
		verdict, passed, total)
	if cand := selectedSurfaceCandidate(surface); cand != nil && cand.HasTestSignal {
		if status == types.VerificationStatusPassed {
			fmt.Fprintf(&b, " Project suite candidate %s was recorded in TestSurface and skipped as a hard gate because the plan supplied passing bounded probes.", cand.ID)
		} else {
			fmt.Fprintf(&b, " Project suite candidate %s remains available in TestSurface for follow-up diagnostics.", cand.ID)
		}
	}
	if status != types.VerificationStatusPassed && strings.TrimSpace(report.FailureSummary) != "" {
		fmt.Fprintf(&b, " %s", strings.TrimSpace(report.FailureSummary))
	}
	return b.String()
}

func verificationProbeInlineOutputExcerpt(output string) string {
	output = strings.TrimSpace(output)
	if output == "" {
		return ""
	}
	return strings.TrimSpace(stdoutHead(output, 1200))
}

// verifyHandoffInheritance records which runTestsParams fields the typed
// verify-failure handoff filled in. RunnerInherited drives the truthful
// ExecutedCommand.Source provenance ("verify_failure_handoff", not
// "llm_choice") — the model never chose the runner when the system
// injected it from handoff evidence (eval-audit 20260719 GAP-1 companion:
// the diagnostics face claimed llm_choice for a system-side injection).
type verifyHandoffInheritance struct {
	Changed         bool
	RunnerInherited bool
}

func inheritRunTestsScopeFromVerifyFailureHandoff(ctx *types.BusContext, p *runTestsParams) verifyHandoffInheritance {
	var inherited verifyHandoffInheritance
	if ctx == nil || ctx.Mutable == nil || p == nil || ctx.PipelineStage != types.StageVerify {
		return inherited
	}
	handoff := ctx.Mutable.VerifyFailureHandoff()
	if handoff == nil {
		return inherited
	}
	cmd, ok := latestExecutedCommandForVerifyScope(handoff.Executed, p)
	if !ok {
		return inherited
	}
	if strings.TrimSpace(p.Runner) == "" {
		p.Runner = strings.TrimSpace(cmd.Runner)
		inherited.Changed = true
		inherited.RunnerInherited = p.Runner != ""
	}
	if strings.TrimSpace(p.Framework) == "" && strings.TrimSpace(cmd.Framework) != "" {
		p.Framework = strings.TrimSpace(cmd.Framework)
		inherited.Changed = true
	}
	if strings.TrimSpace(p.WorkingDir) == "" && strings.TrimSpace(cmd.WorkingDir) != "" {
		p.WorkingDir = strings.TrimSpace(cmd.WorkingDir)
		inherited.Changed = true
	}
	if strings.TrimSpace(p.Suite) == "" {
		if suite := uniqueVerifyFailureSuite(handoff.FailingTests); suite != "" {
			p.Suite = suite
			inherited.Changed = true
		} else if suite := inheritedCommandSuiteSelector(cmd); suite != "" {
			p.Suite = suite
			inherited.Changed = true
		}
	}
	return inherited
}

func latestExecutedCommandForVerifyScope(commands []types.ExecutedCommand, p *runTestsParams) (types.ExecutedCommand, bool) {
	wantRunner := ""
	wantFramework := ""
	wantWorkingDir := ""
	if p != nil {
		wantRunner = strings.TrimSpace(p.Runner)
		wantFramework = strings.TrimSpace(p.Framework)
		if strings.TrimSpace(p.WorkingDir) != "" {
			wantWorkingDir = normalizeRunTestsWorkingDir(p.WorkingDir)
		}
	}
	selectedKey := ""
	var selected types.ExecutedCommand
	for i := len(commands) - 1; i >= 0; i-- {
		cmd := commands[i]
		runner := strings.TrimSpace(cmd.Runner)
		if _, ok := allowedRunners[runner]; !ok {
			continue
		}
		if strings.TrimSpace(cmd.Outcome) != "" && strings.TrimSpace(cmd.Outcome) != types.ExecutedCommandOutcomeExecuted {
			continue
		}
		if wantRunner != "" && wantRunner != runner {
			continue
		}
		if wantFramework != "" && strings.TrimSpace(cmd.Framework) != "" && wantFramework != strings.TrimSpace(cmd.Framework) {
			continue
		}
		if wantWorkingDir != "" && normalizeRunTestsWorkingDir(cmd.WorkingDir) != wantWorkingDir {
			continue
		}
		key := runner + "\x00" + strings.TrimSpace(cmd.Framework) + "\x00" + normalizeRunTestsWorkingDir(cmd.WorkingDir)
		if selectedKey == "" {
			selectedKey = key
			selected = cmd
			continue
		}
		if selectedKey != key {
			return types.ExecutedCommand{}, false
		}
	}
	if selectedKey == "" {
		return types.ExecutedCommand{}, false
	}
	return selected, true
}

func inheritedCommandSuiteSelector(cmd types.ExecutedCommand) string {
	suite := strings.TrimSpace(cmd.Suite)
	if suite == "" || !verifyFailureSuiteReusableAsSelector(suite) {
		return ""
	}
	return suite
}

func uniqueVerifyFailureSuite(results []types.TestResult) string {
	unique := ""
	for _, result := range results {
		if result.Passed || result.Kind == types.TestResultKindBuildError {
			continue
		}
		suite := strings.TrimSpace(result.Suite)
		if suite == "" {
			continue
		}
		if !verifyFailureSuiteReusableAsSelector(suite) {
			continue
		}
		if unique == "" {
			unique = suite
			continue
		}
		if unique != suite {
			return ""
		}
	}
	return unique
}

func verifyFailureSuiteReusableAsSelector(suite string) bool {
	suite = strings.TrimSpace(suite)
	if suite == "" {
		return false
	}
	// Runner identifiers are never re-runnable selectors: several parsers
	// synthesize composite TestResult rows whose Suite is the runner (or
	// runner-tool) name, not a suite/target the runner accepts as a scope
	// argument. Inheriting one re-scopes the next run to a fabricated
	// selector — the eval-audit 20260719 GAP-1 shape was Suite="make"
	// (parseMakeOutput's composite row) flowing back into the make lane
	// as a target: `make make` → "No rule to make target" → the entire
	// verification was condemned as unavailable while the surface's real
	// `make check` candidate sat untried. Precise signal (verbatim
	// equality against the closed runner whitelist), so it is safe as a
	// hard reject here; rejection only widens the re-run back to the
	// typed surface default, never blocks it.
	if _, isRunnerName := allowedRunners[suite]; isRunnerName {
		return false
	}
	switch suite {
	case "unittest", "py_compile", "node_check", "ruby_check", "runner_missing", "build", "make-test",
		// Runner-synthesized composite suite labels from the text
		// parsers (parseCargoTestText / parsePytestTextOutput fallback
		// row) — same family as the runner names above.
		"cargo", "pytest":
		return false
	}
	if strings.HasPrefix(suite, "unittest.loader._FailedTest") {
		return false
	}
	if strings.HasPrefix(suite, "verification_probe/") {
		return false
	}
	return true
}

func normalizeRunTestsWorkingDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" || dir == "." {
		return "."
	}
	return filepath.ToSlash(filepath.Clean(dir))
}

func shouldAttemptPytestTextFallback(plan runnerPlan) bool {
	if plan.Runner != "python" {
		return false
	}
	return plan.Framework != pythonFrameworkUnittest && plan.Framework != pythonFrameworkDjango
}

func runPytestTextFallback(ctx *types.BusContext, plan runnerPlan, timeout time.Duration, caps SupervisedRunOptions) *pytestTextFallbackResult {
	if ctx == nil {
		return nil
	}
	commands := buildPlainPytestFallbackCommandsForPlan(plan, plan.Suite, ctx.MainRepoRoot)
	if len(commands) == 0 {
		return nil
	}
	var last *pytestTextFallbackResult
	for i, cmdStr := range commands {
		result := runPytestTextFallbackCommand(ctx, plan, timeout, caps, cmdStr, i+1, len(commands))
		if result == nil {
			continue
		}
		if result.ParseErr == nil && result.Report != nil {
			return result
		}
		last = result
	}
	return last
}

func runPytestTextFallbackCommand(ctx *types.BusContext, plan runnerPlan, timeout time.Duration, caps SupervisedRunOptions, cmdStr string, attempt, total int) *pytestTextFallbackResult {
	if strings.TrimSpace(cmdStr) == "" {
		return nil
	}
	label := runnerPlanLabel(ctx.RepoRoot, plan)
	if total > 1 {
		logging.Info("[run_tests] %s parser_error fallback exec[%d/%d]: %s (cwd=%s timeout=%v)",
			label, attempt, total, cmdStr, plan.Root, timeout)
	} else {
		logging.Info("[run_tests] %s parser_error fallback exec: %s (cwd=%s timeout=%v)",
			label, cmdStr, plan.Root, timeout)
	}
	execCtx, cancel := context.WithTimeout(ctx.Context(), timeout)
	defer cancel()
	cmd := NewShellCommandContext(execCtx, wrapShellCommandWithCaps(cmdStr, caps))
	cmd.Dir = plan.Root
	cmd.Env = runnerExecutionEnv(plan.Runner, ctx.RepoRoot, plan.Root, ctx.MainRepoRoot)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	invocationID := newNativeTestInvocationID()
	execStart := time.Now()
	supRes := SupervisedRun(execCtx, cmd, caps)
	duration := time.Since(execStart)
	output := buf.String()
	exitCode := extractExitCode(supRes.Err)
	logging.Info("[run_tests] %s parser_error fallback exit=%d duration=%v output_bytes=%d excerpt=%q",
		label, exitCode, duration, len(output), truncateForLog(output, 300))
	report, parseErr := parsePytestTextOutput(output, cmdStr, supRes.Err)
	if err := ctx.Context().Err(); err != nil {
		report = &types.ChangeReport{}
		markVerificationInterrupted(err, report)
		parseErr = nil
	}
	bindNativeTestResultInvocation(report, invocationID)
	return &pytestTextFallbackResult{
		InvocationID: invocationID,
		Report:       report,
		ParseErr:     parseErr,
		Output:       output,
		Command:      cmdStr,
		ExitCode:     exitCode,
		Duration:     duration,
	}
}

// detectRunner returns the first runnable project discovered under the
// repo. Retained as a thin convenience wrapper for unit tests; Execute
// uses detectRunnerPlans so multi-project repos are verified end-to-end.
func detectRunner(repoRoot string) string {
	plans := detectRunnerPlans(repoRoot, "")
	if len(plans) == 0 {
		return ""
	}
	return plans[0].Runner
}

// resolveLLMRunnerChoice validates an LLM-supplied (runner,
// working_dir) pair and turns it into a runnerPlan. Returns a
// non-empty rejection string on any of:
//   - runner not in the whitelist
//   - working_dir contains a `..` traversal segment after Clean
//   - working_dir resolved absolute path falls outside RepoRoot
//   - working_dir does not exist or is not a directory
//
// The rejection text is operator-readable so the verifier's retry
// can correct course (same pattern as the emit_change_plan
// validators). Manifest existence is NOT checked — that's the whole
// point of the LLM path: the LLM may run pytest on a bare directory
// even when `pyproject.toml` is missing.
func resolveLLMRunnerChoice(repoRoot, runner, framework, workingDir string) (runnerPlan, string) {
	runner = strings.ToLower(strings.TrimSpace(runner))
	if _, ok := allowedRunners[runner]; !ok {
		return runnerPlan{}, fmt.Sprintf(
			"run_tests rejected: runner=%q is not one of the supported runners (%s)",
			runner, strings.Join(allowedRunnerList(), ", "))
	}
	framework = strings.ToLower(strings.TrimSpace(framework))
	if framework != "" {
		if runner != "python" {
			return runnerPlan{}, fmt.Sprintf(
				"run_tests rejected: framework=%q is only supported with runner=python", framework)
		}
		switch framework {
		case pythonFrameworkPytest, pythonFrameworkUnittest, pythonFrameworkDjango:
		default:
			return runnerPlan{}, fmt.Sprintf(
				"run_tests rejected: framework=%q is not one of the supported python frameworks (pytest, unittest, django)", framework)
		}
	}

	dir := strings.TrimSpace(workingDir)
	if dir == "" {
		dir = "."
	}
	cleaned := filepath.Clean(dir)
	if filepath.IsAbs(cleaned) {
		return runnerPlan{}, fmt.Sprintf(
			"run_tests rejected: working_dir=%q must be repo-relative, not absolute", workingDir)
	}
	for _, seg := range strings.Split(filepath.ToSlash(cleaned), "/") {
		if seg == ".." {
			return runnerPlan{}, fmt.Sprintf(
				"run_tests rejected: working_dir=%q escapes the repository (contains \"..\")", workingDir)
		}
	}

	rootAbs, err := filepath.Abs(repoRoot)
	if err != nil {
		rootAbs = repoRoot
	}
	target := filepath.Join(rootAbs, cleaned)
	rel, err := filepath.Rel(rootAbs, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		return runnerPlan{}, fmt.Sprintf(
			"run_tests rejected: working_dir=%q resolves outside the repository (%s)", workingDir, target)
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return runnerPlan{}, fmt.Sprintf(
			"run_tests rejected: working_dir=%q does not exist or is not a directory", workingDir)
	}

	if runner == "python" {
		framework = normalizePythonFrameworkChoice(target, framework)
	} else if runner == "node" {
		framework = detectNodeTestFramework(target)
	}

	return runnerPlan{
		Runner:    runner,
		Root:      target,
		Manifest:  "(LLM-selected)",
		Priority:  0, // LLM choice always wins over auto-detect priorities
		Framework: framework,
	}, ""
}

// detectRunnerPlans walks `walkRoot` (or `repoRoot` when walkRoot is
// empty / equal) discovering manifest files, and returns runnerPlans
// labelled relative to `repoRoot`. Multi-repo callers (BusContext.
// ActiveSubRepo non-nil) pass the active sub-repo's RootAbs as
// walkRoot so the walk is confined to that sub-tree — preventing the
// MEDIUM-HIGH leak where a sibling sub-repo's manifest hijacks
// runner detection (design §2 / §4.6 Phase 5).
//
// repoRoot stays the LABEL anchor (runnerPlanRel computes paths
// relative to it). Single-repo / non-multi-repo callers pass walkRoot
// = "" and behaviour is byte-identical to the pre-multi-repo signature.
func detectRunnerPlans(repoRoot, walkRoot string) []runnerPlan {
	candidates := detectRunnerPlanCandidates(repoRoot, walkRoot)
	plansByRoot := make(map[string]runnerPlan)
	for _, plan := range candidates {
		if prev, ok := plansByRoot[plan.Root]; !ok || plan.Priority < prev.Priority || (plan.Priority == prev.Priority && plan.Manifest < prev.Manifest) {
			plansByRoot[plan.Root] = plan
		}
	}
	plans := make([]runnerPlan, 0, len(plansByRoot))
	for _, plan := range plansByRoot {
		plans = append(plans, plan)
	}
	sortRunnerPlans(repoRoot, plans)
	return plans
}

// detectRunnerPlanCandidates returns every manifest hit without the
// one-runner-per-root collapse detectRunnerPlans applies for execution. The
// typed TestSurface needs the full inventory: an alternative runnable
// contract at the same root (e.g. a Makefile next to a pom.xml) is exactly
// what the zero-test / missing-runner escalation has to see. Within one root
// the candidates are deduped per runner (lowest manifest priority wins) so
// Makefile/makefile/GNUmakefile do not produce three make entries.
func detectRunnerPlanCandidates(repoRoot, walkRoot string) []runnerPlan {
	if walkRoot == "" {
		walkRoot = repoRoot
	}
	rootAbs, err := filepath.Abs(walkRoot)
	if err != nil {
		rootAbs = walkRoot
	}
	manifests := supportedRunnerManifests()
	manifestIndex := make(map[string]runnerManifest, len(manifests))
	for _, m := range manifests {
		manifestIndex[strings.ToLower(m.File)] = m
	}

	plansByRootRunner := make(map[string]runnerPlan)
	_ = filepath.Walk(rootAbs, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if info != nil && info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info.IsDir() {
			if shouldSkipRunnerDir(rootAbs, path, info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		manifest, ok := manifestIndex[strings.ToLower(info.Name())]
		if !ok {
			return nil
		}
		root := filepath.Dir(path)
		plan := runnerPlan{Runner: manifest.Runner, Root: root, Manifest: info.Name(), Priority: manifest.Priority}
		if plan.Runner == "python" {
			plan.Framework = detectPythonTestFramework(root)
		} else if plan.Runner == "node" {
			plan.Framework = detectNodeTestFramework(root)
		}
		key := root + "\x00" + plan.Runner
		if prev, ok := plansByRootRunner[key]; !ok || plan.Priority < prev.Priority || (plan.Priority == prev.Priority && plan.Manifest < prev.Manifest) {
			plansByRootRunner[key] = plan
		}
		return nil
	})

	plans := make([]runnerPlan, 0, len(plansByRootRunner))
	for _, plan := range plansByRootRunner {
		plans = append(plans, plan)
	}
	sortRunnerPlans(repoRoot, plans)
	return plans
}

// sortRunnerPlans orders plans by manifest priority, then depth relative to
// repoRoot, then path — the pre-existing detection order.
func sortRunnerPlans(repoRoot string, plans []runnerPlan) {
	sort.Slice(plans, func(i, j int) bool {
		relI := runnerPlanRel(repoRoot, plans[i])
		relJ := runnerPlanRel(repoRoot, plans[j])
		if plans[i].Priority != plans[j].Priority {
			return plans[i].Priority < plans[j].Priority
		}
		depthI := strings.Count(relI, "/")
		depthJ := strings.Count(relJ, "/")
		if relI == "." {
			depthI = -1
		}
		if relJ == "." {
			depthJ = -1
		}
		if depthI != depthJ {
			return depthI < depthJ
		}
		if relI != relJ {
			return relI < relJ
		}
		return plans[i].Runner < plans[j].Runner
	})
}

func supportedRunnerManifests() []runnerManifest {
	return []runnerManifest{
		{File: "go.mod", Runner: "go", Priority: 1},
		{File: "oh-package.json5", Runner: "hvigor", Priority: 2},
		{File: "build-profile.json5", Runner: "hvigor", Priority: 3},
		{File: "hvigorfile.ts", Runner: "hvigor", Priority: 4},
		{File: "cjpm.toml", Runner: "cjpm", Priority: 5},
		{File: "package.json", Runner: "node", Priority: 6},
		{File: "pyproject.toml", Runner: "python", Priority: 7},
		{File: "pytest.ini", Runner: "python", Priority: 8},
		{File: "setup.py", Runner: "python", Priority: 9},
		{File: "Cargo.toml", Runner: "rust", Priority: 10},
		{File: "Package.swift", Runner: "swift", Priority: 11},
		{File: "pom.xml", Runner: "java", Priority: 12},
		{File: "build.gradle", Runner: "java", Priority: 13},
		{File: "build.gradle.kts", Runner: "java", Priority: 14},
		{File: "Gemfile", Runner: "ruby", Priority: 15},
		{File: "CMakeLists.txt", Runner: "cmake", Priority: 16},
		{File: "meson.build", Runner: "meson", Priority: 17},
		{File: "Makefile", Runner: "make", Priority: 18},
		{File: "makefile", Runner: "make", Priority: 19},
		{File: "GNUmakefile", Runner: "make", Priority: 20},
	}
}

func shouldSkipRunnerDir(rootAbs, path, name string) bool {
	if samePath(path, rootAbs) {
		return false
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "node_modules", "vendor", "dist", "target", "out", "build", "builddir",
		"cmake-build-debug", "cmake-build-release", ".gradle", ".idea", ".vscode":
		return true
	}
	return false
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func activeSubRepoWalkRoot(ctx *types.BusContext) string {
	if ctx == nil || ctx.ActiveSubRepo == nil || strings.TrimSpace(ctx.ActiveSubRepo.RootAbs) == "" {
		return ""
	}
	repoRoot, err := filepath.Abs(ctx.RepoRoot)
	if err != nil {
		repoRoot = ctx.RepoRoot
	}
	activeRoot, err := filepath.Abs(ctx.ActiveSubRepo.RootAbs)
	if err != nil {
		activeRoot = ctx.ActiveSubRepo.RootAbs
	}
	if !pathWithinRoot(repoRoot, activeRoot) {
		return ""
	}
	return activeRoot
}

func pathWithinRoot(root, target string) bool {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	if samePath(root, target) {
		return true
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || rel == "" {
		return err == nil
	}
	if filepath.IsAbs(rel) {
		return false
	}
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func runnerPlanRel(repoRoot string, plan runnerPlan) string {
	rootAbs, err := filepath.Abs(repoRoot)
	if err != nil {
		rootAbs = repoRoot
	}
	rel, err := filepath.Rel(rootAbs, plan.Root)
	if err != nil || rel == "" {
		return "."
	}
	return filepath.ToSlash(rel)
}

func runnerPlanLabel(repoRoot string, plan runnerPlan) string {
	return runnerResultScopeLabel(plan.Runner, plan.Framework, runnerPlanRel(repoRoot, plan))
}

func renderRunnerOutputSection(plan runnerPlan, output string) string {
	var b strings.Builder
	runner := plan.Runner
	if (plan.Runner == "python" || plan.Runner == "java") && strings.TrimSpace(plan.Framework) != "" {
		runner += "/" + strings.TrimSpace(plan.Framework)
	}
	fmt.Fprintf(&b, "### %s (%s)\n", runner, filepath.ToSlash(plan.Root))
	b.WriteString(output)
	return b.String()
}

func reportHasNoExecutedTests(report *types.ChangeReport) bool {
	return report != nil && len(report.NoTestsRunners) > 0 && len(report.TestResults) == 0
}

func runnerPlanHasTypedTestSignal(surface types.TestSurface, plan runnerPlan, repoRoot string) bool {
	key := testSurfaceCandidateKey(plan.Runner, plan.Framework, runnerPlanRel(repoRoot, plan))
	for _, cand := range surface.Candidates {
		if !cand.HasTestSignal {
			continue
		}
		if testSurfaceCandidateKey(cand.Runner, cand.Framework, cand.WorkingDir) == key {
			return true
		}
	}
	return false
}

func shouldPreservePythonPytestZeroTests(plan runnerPlan) bool {
	return plan.Runner == "python" &&
		plan.Framework == pythonFrameworkPytest &&
		hasPythonPytestConfig(plan.Root)
}

func makeZeroTestsFailureReport(plan runnerPlan, output string) *types.ChangeReport {
	label := strings.TrimSpace(plan.Runner)
	if label == "" {
		label = "test runner"
	}
	detail := fmt.Sprintf("%s reported zero executed tests even though the typed test surface showed runnable test work.", label)
	if strings.TrimSpace(output) != "" {
		detail += "\n\n" + stdoutHead(output, 4000)
	}
	return &types.ChangeReport{
		TestResults: []types.TestResult{{
			Kind:          types.TestResultKindBuildError,
			AssertionID:   "zero_tests",
			Suite:         label,
			Passed:        false,
			FailureDetail: detail,
		}},
		Passed:         false,
		FailureSummary: detail,
		FailureKind:    types.FailureKindTestsFailed,
		NoTestsRunners: []string{label},
	}
}

// isMoreSevereFailureKind orders FailureKind values for the merge
// rule: a resource-exhaustion exit on any single project should
// dominate the aggregate FailureKind so the verifier's retry hint
// calls it out, even when other projects in the same run reported
// only normal red tests.
//
// Order (most → least severe): oom > cpu_limit > timeout > crash >
// build_failure > tests_failed > "".
func isMoreSevereFailureKind(candidate, current types.FailureKind) bool {
	severity := func(k types.FailureKind) int {
		switch k {
		case types.FailureKindOOM:
			return 6
		case types.FailureKindCPULimit:
			return 5
		case types.FailureKindTimeout:
			return 4
		case types.FailureKindCrash:
			return 3
		case types.FailureKindVerificationSideEffect:
			return 3
		case types.FailureKindBuildFailure:
			return 2
		case types.FailureKindTestsFailed:
			return 1
		}
		return 0
	}
	return severity(candidate) > severity(current)
}

// installRunTestsReport routes a finished ChangeReport to the right
// Mutable channel based on whether this is a plan-stage dry-run
// probe (Module E) or a real verify-stage run. Probe reports go to
// PlanStageProbeReports so the verify-stage's authoritative
// outcome is never polluted; verify reports go to ChangeReport as
// always. Single seam keeps the dry_run plumbing localised.
func installRunTestsReport(ctx *types.BusContext, report *types.ChangeReport, dryRunProbe bool) {
	if ctx == nil || ctx.Mutable == nil || report == nil {
		return
	}
	if report.GeneratedAt.IsZero() {
		report.GeneratedAt = time.Now()
	}
	if dryRunProbe {
		report.Channel = types.ChangeReportChannelPlannerProbe
		if strings.TrimSpace(report.PlanID) == "" {
			if plan := ctx.Mutable.ChangePlan(); plan != nil {
				report.PlanID = strings.TrimSpace(plan.ID)
			}
		}
		ctx.Mutable.AppendPlanStageProbeReport(report)
		return
	}
	report.Channel = types.ChangeReportChannelPostApplyVerify
	ctx.Mutable.SetChangeReport(report)
}

func plannerRunTestsProbeRequiredResult(toolName string) types.ToolResult {
	return types.ToolResult{
		ToolName:  toolName,
		Success:   false,
		Summary:   "run_tests rejected: write planning probes must use dry_run=true with a typed verification_probe object. Suite/runner dry-runs execute project tests and belong to the verify stage; use read tools plus existing typed failure evidence, or provide verification_probe.code for a small behavior probe.",
		Timestamp: time.Now(),
		Repair: &types.ToolRepair{
			Code: "write_planner_run_tests_requires_verification_probe",
			Hint: "Provide dry_run=true with verification_probe.code for a bounded planner probe, or emit a ChangePlan from the typed handoff/failure evidence without running tests.",
			Metadata: map[string]string{
				"tool":   "run_tests",
				"stage":  string(types.StagePlan),
				"policy": "write_planner_typed_verification_probe_only",
			},
		},
	}
}

func isRunTestsDryRunProbe(ctx *types.BusContext, params runTestsParams) bool {
	if ctx == nil || !params.DryRun {
		return false
	}
	if ctx.PipelineStage == types.StagePlan {
		return true
	}
	return ctx.PipelineStage == "" && ctx.Mode == types.ModePlan
}

func qualifyChangeReport(report *types.ChangeReport, plan runnerPlan, repoRoot string) *types.ChangeReport {
	if report == nil {
		return nil
	}
	label := runnerPlanLabel(repoRoot, plan)
	if runnerPlanRel(repoRoot, plan) == "." {
		label = plan.Runner
	}
	if runnerPlanRel(repoRoot, plan) != "." {
		for i := range report.TestResults {
			if report.TestResults[i].AssertionID != "" {
				report.TestResults[i].AssertionID = label + "::" + report.TestResults[i].AssertionID
			}
			if report.TestResults[i].Suite != "" {
				report.TestResults[i].Suite = label + "::" + report.TestResults[i].Suite
			}
			for j := range report.TestResults[i].BuildErrors {
				report.TestResults[i].BuildErrors[j].File = qualifyBuildErrorPath(report.TestResults[i].BuildErrors[j].File, runnerPlanRel(repoRoot, plan))
			}
		}
	}
	if report.FailureSummary != "" {
		report.FailureSummary = "[" + label + "] " + report.FailureSummary
	}
	// Backfill FailureKind for parser-produced reports that didn't
	// classify themselves. Resource-exhaustion reports already set it
	// (makeResourceExhaustionReport); this branch covers the
	// "ordinary red test" / "build failure" cases the per-language
	// parsers produce.
	if !report.Passed && report.FailureKind == "" {
		if report.BuildFailed {
			report.FailureKind = types.FailureKindBuildFailure
		} else {
			report.FailureKind = types.FailureKindTestsFailed
		}
	}
	return report
}

const preexistingBuildFailureReasonCode = "preexisting_build_failure_outside_changed_lines"

func scopeBuildFailureReportToChangedLines(ctx *types.BusContext, report *types.ChangeReport) *types.ChangeReport {
	if ctx == nil || ctx.Mutable == nil || report == nil || !report.BuildFailed {
		return report
	}
	if report.FailureKind != "" && report.FailureKind != types.FailureKindBuildFailure {
		return report
	}
	plan := ctx.Mutable.ChangePlan()
	if plan == nil {
		return report
	}
	total := 0
	for _, result := range report.TestResults {
		if result.Kind != types.TestResultKindBuildError {
			continue
		}
		for _, buildErr := range result.BuildErrors {
			total++
			diag, ok := buildErrorPreflightDiagnostic(ctx.RepoRoot, buildErr)
			if !ok {
				return report
			}
			changed, precise := writeflow.ChangedLinesForPlanPath(plan, diag.Path, buildErrorCurrentContent(ctx.RepoRoot, diag.Path))
			if !precise || len(changed) == 0 {
				return report
			}
			if _, intersects := changed[diag.Line]; intersects {
				return report
			}
		}
	}
	if total == 0 {
		return report
	}
	report.BuildFailed = false
	report.FailureKind = types.FailureKindPreexistingBuildFailure
	report.FailureReasonCode = preexistingBuildFailureReasonCode
	report.VerificationStatus = types.VerificationStatusUnavailable
	report.FailureSummary = fmt.Sprintf(
		"build failed only on %d structured diagnostic(s) outside current ChangePlan changed lines; treating local verification as unavailable rather than a code failure",
		total)
	report.VerificationDiagnostics = mergeVerificationDiagnostics(report.VerificationDiagnostics, []types.VerificationDiagnostic{{
		Source:     "build_error_changed_line_scope",
		Category:   "preexisting_build_failure",
		Severity:   "warning",
		ReasonCode: preexistingBuildFailureReasonCode,
		Detail:     report.FailureSummary,
	}})
	return report
}

func buildErrorPreflightDiagnostic(repoRoot string, buildErr types.BuildError) (writeflow.PreflightDiagnostic, bool) {
	path := strings.TrimSpace(strings.TrimPrefix(buildErr.File, "file://"))
	if path == "" || buildErr.Line <= 0 {
		return writeflow.PreflightDiagnostic{}, false
	}
	if filepath.IsAbs(path) {
		if strings.TrimSpace(repoRoot) == "" {
			return writeflow.PreflightDiagnostic{}, false
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return writeflow.PreflightDiagnostic{}, false
		}
		path = rel
	}
	path = filepath.ToSlash(filepath.Clean(path))
	path = strings.TrimPrefix(path, "./")
	if path == "." || path == "" || strings.HasPrefix(path, "../") {
		return writeflow.PreflightDiagnostic{}, false
	}
	code := strings.TrimSpace(buildErr.Symbol)
	if code == "" {
		code = "build_error"
	}
	return writeflow.PreflightDiagnostic{
		Path:    path,
		Line:    buildErr.Line,
		Column:  buildErr.Column,
		Code:    code,
		Message: strings.TrimSpace(buildErr.Message),
	}, true
}

func buildErrorCurrentContent(repoRoot, relPath string) string {
	if strings.TrimSpace(repoRoot) == "" || strings.TrimSpace(relPath) == "" || filepath.IsAbs(relPath) {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return ""
	}
	return string(data)
}

func qualifyBuildErrorPath(file, runnerRel string) string {
	file = strings.TrimSpace(file)
	runnerRel = filepath.ToSlash(strings.Trim(strings.TrimSpace(runnerRel), "/"))
	if file == "" || runnerRel == "" || runnerRel == "." || filepath.IsAbs(file) {
		return file
	}
	fileSlash := filepath.ToSlash(file)
	if fileSlash == runnerRel || strings.HasPrefix(fileSlash, runnerRel+"/") {
		return file
	}
	return filepath.ToSlash(filepath.Join(runnerRel, fileSlash))
}

func mergeChangeReports(reports []*types.ChangeReport) *types.ChangeReport {
	out := &types.ChangeReport{Passed: true}
	var failureSummaries []string
	var failureReasonCandidates []failureReasonCandidate
	for _, report := range reports {
		if report == nil {
			continue
		}
		out.TestResults = append(out.TestResults, report.TestResults...)
		out.VerificationDiagnostics = mergeVerificationDiagnostics(out.VerificationDiagnostics, report.VerificationDiagnostics)
		out.VerificationConfidence = mergeVerificationConfidenceRecords(out.VerificationConfidence, report.VerificationConfidence)
		if len(report.MetricDeltas) > 0 {
			if out.MetricDeltas == nil {
				out.MetricDeltas = make(map[string]types.MetricDelta, len(report.MetricDeltas))
			}
			for k, v := range report.MetricDeltas {
				out.MetricDeltas[k] = v
			}
		}
		out.RegressionAssertions = append(out.RegressionAssertions, report.RegressionAssertions...)
		out.PreexistingAssertions = append(out.PreexistingAssertions, report.PreexistingAssertions...)
		out.FixedAssertions = append(out.FixedAssertions, report.FixedAssertions...)
		out.NoTestsRunners = append(out.NoTestsRunners, report.NoTestsRunners...)
		if !report.Passed {
			out.Passed = false
		}
		if report.BuildFailed {
			out.BuildFailed = true
		}
		if report.FailureSummary != "" {
			failureSummaries = append(failureSummaries, report.FailureSummary)
		}
		if reasonCode := strings.TrimSpace(report.FailureReasonCode); reasonCode != "" {
			if codes := splitFailureReasonCodes(reasonCode); len(codes) > 0 {
				failureReasonCandidates = append(failureReasonCandidates, failureReasonCandidate{
					Kind:  report.FailureKind,
					Codes: codes,
				})
			}
		} else if candidates := failureReasonCandidatesFromExecutedCommands(report.ExecutedCommands); len(candidates) > 0 {
			failureReasonCandidates = append(failureReasonCandidates, candidates...)
		}
		// FailureKind precedence: resource-exhaustion kinds (oom,
		// cpu_limit, timeout) win over build_failure / tests_failed
		// because they describe a more specific failure mode the
		// retry hint must call out. First-set-wins below that, so
		// build_failure on project A doesn't get masked by
		// tests_failed on project B.
		// A clean leaf's computed no-tests category is local, just like its
		// runner census. The final Ensure call classifies the combined report;
		// do not let this leaf erase independent native assertion results.
		localNoTests := report.Passed && report.FailureKind == types.FailureKindNoTests && report.NoTestsWithoutAssertionVerdict()
		if !localNoTests && (out.FailureKind == "" || isMoreSevereFailureKind(report.FailureKind, out.FailureKind)) {
			if report.FailureKind != "" {
				out.FailureKind = report.FailureKind
			}
		}
	}
	out.RegressionAssertions = dedupStrings(out.RegressionAssertions)
	out.PreexistingAssertions = dedupStrings(out.PreexistingAssertions)
	out.FixedAssertions = dedupStrings(out.FixedAssertions)
	out.NoTestsRunners = dedupStrings(out.NoTestsRunners)
	if len(failureSummaries) > 0 {
		out.FailureSummary = strings.Join(failureSummaries, " | ")
	}
	failureReasonCodes := primaryFailureReasonCodesForKind(failureReasonCandidates, out.FailureKind)
	if len(failureReasonCodes) > 0 {
		out.FailureReasonCode = strings.Join(failureReasonCodes, ",")
	}
	out.EnsureVerificationStatus()
	return out
}

type failureReasonCandidate struct {
	Kind  types.FailureKind
	Codes []string
}

func failureReasonCandidatesFromExecutedCommands(commands []types.ExecutedCommand) []failureReasonCandidate {
	var out []failureReasonCandidate
	for _, cmd := range commands {
		codes := splitFailureReasonCodes(cmd.ReasonCode)
		if len(codes) == 0 {
			continue
		}
		out = append(out, failureReasonCandidate{
			Kind:  failureKindFromExecutedCommand(cmd),
			Codes: codes,
		})
	}
	return out
}

// failureKindFromExecutedCommand is total over the closed
// ExecutedCommandOutcome set (consumer census): verdict-override labels
// name their kind directly; launched labels defer to the probe reason code
// for probe rows; the main-snapshot baseline evidence rows never name a
// report failure kind (their reason codes belong to the probe_baseline
// confidence lane, not to the report's failure reason).
func failureKindFromExecutedCommand(cmd types.ExecutedCommand) types.FailureKind {
	switch strings.TrimSpace(cmd.Outcome) {
	case types.ExecutedCommandOutcomeTimeout:
		return types.FailureKindTimeout
	case types.ExecutedCommandOutcomeOOM:
		return types.FailureKindOOM
	case types.ExecutedCommandOutcomeCPULimit:
		return types.FailureKindCPULimit
	case types.ExecutedCommandOutcomeRunnerMissing, types.ExecutedCommandOutcomeNotConfigured:
		return types.FailureKindRunnerMissing
	case types.ExecutedCommandOutcomeParserError, types.ExecutedCommandOutcomeProbeConfigError:
		return types.FailureKindParserError
	case types.ExecutedCommandOutcomeZeroTests, types.ExecutedCommandOutcomeSyntheticNoTests, types.ExecutedCommandOutcomeSuiteSkipped:
		return types.FailureKindNoTests
	case types.ExecutedCommandOutcomeExpectedStdoutMissing:
		return types.FailureKindTestsFailed
	case types.ExecutedCommandOutcomeExpectedFailureObserved, types.ExecutedCommandOutcomeExpectedFailureNotObserved,
		types.ExecutedCommandOutcomeBaselineUnavailable:
		return ""
	case types.ExecutedCommandOutcomeFailed:
		// Patch-review lane (fold-in round five, finding CC): the report
		// carries its own failure kind; the row names none.
		return ""
	case "", types.ExecutedCommandOutcomeExecuted, types.ExecutedCommandOutcomeSyntaxCheckFallback,
		types.ExecutedCommandOutcomeSyntaxPreflight, types.ExecutedCommandOutcomeSuiteContinued:
		// Launched rows: the kind comes from the probe reason code below.
	default:
		// Unknown label (not a member; the census pins every member above):
		// treated like a launched row.
	}
	if strings.TrimSpace(cmd.Runner) == "verification_probe" {
		return failureKindFromVerificationProbeReasonCode(cmd.ReasonCode)
	}
	return ""
}

func failureKindFromVerificationProbeReasonCode(reasonCode string) types.FailureKind {
	switch strings.TrimSpace(reasonCode) {
	case "verification_probe_exception", "verification_probe_expected_stdout_missing":
		return types.FailureKindTestsFailed
	case "verification_probe_name_error", "verification_probe_syntax_error",
		"verification_probe_top_level_exception", "verification_probe_unclassified", "verification_probe_module_not_found",
		"verification_probe_import_error":
		return types.FailureKindParserError
	}
	return types.FailureKindTestsFailed
}

func cloneMetricDeltas(in map[string]types.MetricDelta) map[string]types.MetricDelta {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]types.MetricDelta, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func appendFailureReasonCodes(dst []string, raw string) []string {
	return append(dst, splitFailureReasonCodes(raw)...)
}

func splitFailureReasonCodes(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func primaryFailureReasonCodesForKind(candidates []failureReasonCandidate, primary types.FailureKind) []string {
	var selected []string
	if primary != "" {
		for _, candidate := range candidates {
			if candidate.Kind == primary {
				selected = append(selected, candidate.Codes...)
			}
		}
		if len(selected) == 0 && primary == types.FailureKindBuildFailure {
			var fallback []string
			allUnavailable := true
			for _, candidate := range candidates {
				for _, code := range candidate.Codes {
					if strings.TrimSpace(code) == "" {
						continue
					}
					fallback = append(fallback, code)
					if !types.FailureReasonCodeIndicatesVerificationUnavailable(code) {
						allUnavailable = false
					}
				}
			}
			if allUnavailable && len(fallback) > 0 {
				selected = append(selected, fallback...)
			}
		}
		return dedupStrings(selected)
	}
	for _, candidate := range candidates {
		if candidate.Kind == "" {
			selected = append(selected, candidate.Codes...)
		}
	}
	if len(selected) > 0 {
		return dedupStrings(selected)
	}
	for _, candidate := range candidates {
		selected = append(selected, candidate.Codes...)
	}
	return dedupStrings(selected)
}

func failureReasonCodeFromExecutedCommandsForKind(commands []types.ExecutedCommand, primary types.FailureKind) string {
	codes := primaryFailureReasonCodesForKind(failureReasonCandidatesFromExecutedCommands(commands), primary)
	if len(codes) == 0 {
		return ""
	}
	return strings.Join(codes, ",")
}

func verificationDiagnosticsFromExecutedCommands(commands []types.ExecutedCommand) []types.VerificationDiagnostic {
	out := make([]types.VerificationDiagnostic, 0, len(commands))
	for _, cmd := range commands {
		if diag, ok := verificationDiagnosticFromExecutedCommand(cmd); ok {
			out = append(out, diag)
		}
	}
	return out
}

func verificationDiagnosticFromExecutedCommand(cmd types.ExecutedCommand) (types.VerificationDiagnostic, bool) {
	outcome := strings.TrimSpace(cmd.Outcome)
	reasonCode := strings.TrimSpace(cmd.ReasonCode)
	if outcome == "" && reasonCode == "" {
		return types.VerificationDiagnostic{}, false
	}
	category, severity := verificationDiagnosticClass(cmd.Runner, outcome, reasonCode)
	if category == "" {
		return types.VerificationDiagnostic{}, false
	}
	detail := strings.TrimSpace(reasonCode)
	if detail == "" {
		detail = outcome
	}
	return types.VerificationDiagnostic{
		Source:     strings.TrimSpace(cmd.Source),
		Category:   category,
		Severity:   severity,
		ReasonCode: reasonCode,
		Runner:     strings.TrimSpace(cmd.Runner),
		Framework:  strings.TrimSpace(cmd.Framework),
		WorkingDir: strings.TrimSpace(cmd.WorkingDir),
		Command:    strings.TrimSpace(cmd.Command),
		Outcome:    outcome,
		ExitCode:   cmd.ExitCode,
		Detail:     detail,
	}, true
}

func verificationDiagnosticClass(runner, outcome, reasonCode string) (category, severity string) {
	runner = strings.TrimSpace(runner)
	outcome = strings.TrimSpace(outcome)
	reasonCode = strings.TrimSpace(reasonCode)
	// Total over the closed ExecutedCommandOutcome set (consumer census).
	// The main-snapshot baseline evidence rows never become a diagnostic
	// here: their reason codes are read by the probe_baseline confidence
	// lane (an error-severity "probe runtime failure" for the probe's
	// DESIRED baseline failure was the default-arm mislabel of fold-in
	// round four, finding K).
	switch outcome {
	case types.ExecutedCommandOutcomeRunnerMissing, types.ExecutedCommandOutcomeNotConfigured:
		return "environment", "warning"
	case types.ExecutedCommandOutcomeParserError:
		if runner == "verification_probe" {
			switch reasonCode {
			case "verification_probe_name_error", "verification_probe_syntax_error",
				"verification_probe_top_level_exception",
				verificationProbeExceptionOutsideChangedLinesReasonCode:
				return "probe_authoring", "warning"
			case "verification_probe_module_not_found", "verification_probe_import_error":
				return "probe_import_or_environment", "warning"
			default:
				return "probe_unavailable", "warning"
			}
		}
		return "parser_or_startup", "warning"
	case types.ExecutedCommandOutcomeTimeout, types.ExecutedCommandOutcomeOOM, types.ExecutedCommandOutcomeCPULimit:
		return "resource_limit", "warning"
	case types.ExecutedCommandOutcomeProbeConfigError:
		return "probe_authoring", "warning"
	case types.ExecutedCommandOutcomeExpectedStdoutMissing:
		return "probe_contract", "error"
	case types.ExecutedCommandOutcomeZeroTests, types.ExecutedCommandOutcomeSyntheticNoTests:
		return "no_tests", "warning"
	case types.ExecutedCommandOutcomeExpectedFailureObserved, types.ExecutedCommandOutcomeExpectedFailureNotObserved,
		types.ExecutedCommandOutcomeBaselineUnavailable:
		return "", ""
	case types.ExecutedCommandOutcomeFailed:
		// Patch-review lane (fold-in round five, finding CC): the review's
		// own category, error severity.
		return string(types.PatchReviewCategoryStructural), "error"
	case "", types.ExecutedCommandOutcomeExecuted, types.ExecutedCommandOutcomeSyntaxCheckFallback,
		types.ExecutedCommandOutcomeSyntaxPreflight, types.ExecutedCommandOutcomeSuiteSkipped,
		types.ExecutedCommandOutcomeSuiteContinued:
		// Launched / skipped rows: classified by the reason code below.
	default:
		// Unknown label (not a member; the census pins every member above):
		// classified by the reason code below.
	}
	if runner == "verification_probe" && reasonCode != "" {
		switch reasonCode {
		case "verification_probe_name_error", "verification_probe_syntax_error",
			"verification_probe_top_level_exception", "verification_probe_unclassified":
			return "probe_authoring", "warning"
		case "verification_probe_module_not_found", "verification_probe_import_error":
			return "probe_import_or_environment", "warning"
		default:
			return "probe_runtime_failure", "error"
		}
	}
	if reasonCode != "" {
		return "verification_signal", "warning"
	}
	return "", ""
}

func mergeVerificationDiagnostics(existing, next []types.VerificationDiagnostic) []types.VerificationDiagnostic {
	if len(existing) == 0 && len(next) == 0 {
		return nil
	}
	out := make([]types.VerificationDiagnostic, 0, len(existing)+len(next))
	seen := map[string]int{}
	add := func(diag types.VerificationDiagnostic) {
		diag.Source = strings.TrimSpace(diag.Source)
		diag.Category = strings.TrimSpace(diag.Category)
		diag.Severity = strings.TrimSpace(diag.Severity)
		diag.ReasonCode = strings.TrimSpace(diag.ReasonCode)
		diag.Runner = strings.TrimSpace(diag.Runner)
		diag.Framework = strings.TrimSpace(diag.Framework)
		diag.WorkingDir = strings.TrimSpace(diag.WorkingDir)
		diag.Command = strings.TrimSpace(diag.Command)
		diag.Outcome = strings.TrimSpace(diag.Outcome)
		diag.Detail = strings.TrimSpace(diag.Detail)
		if diag.Category == "" && diag.ReasonCode == "" && diag.Outcome == "" {
			return
		}
		key := strings.Join([]string{
			diag.Source,
			diag.Category,
			diag.Severity,
			diag.ReasonCode,
			diag.Runner,
			diag.Framework,
			diag.WorkingDir,
			diag.Command,
			diag.Outcome,
			fmt.Sprintf("%d", diag.ExitCode),
		}, "\x00")
		if receiptID := types.VerificationDiagnosticReceiptIdentity(diag); receiptID != "" {
			key += "\x00" + receiptID
		}
		if index, ok := seen[key]; ok {
			// Diagnostic count/classification participates in the existing
			// suite-continuation decision. Merge only the nested observations;
			// do not manufacture another diagnostic or widen its identity key.
			out[index].FailureObservations = types.MergeVerificationFailureObservations(out[index].FailureObservations, diag.FailureObservations)
			out[index].ProbeExecutionObservations = types.MergeVerificationProbeExecutionObservations(out[index].ProbeExecutionObservations, diag.ProbeExecutionObservations)
			return
		}
		seen[key] = len(out)
		diag.FailureObservations = types.MergeVerificationFailureObservations(diag.FailureObservations)
		diag.ProbeExecutionObservations = types.MergeVerificationProbeExecutionObservations(diag.ProbeExecutionObservations)
		out = append(out, diag)
	}
	for _, diag := range existing {
		add(diag)
	}
	for _, diag := range next {
		add(diag)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func verificationConfidenceRecordsFromReport(plan *types.ChangePlan, report *types.ChangeReport) []types.VerificationConfidenceRecord {
	return verificationConfidenceRecords(plan, report, projectTestObservationConfidenceRecords(plan, report))
}

// Probe-only reports have no project execution to assess yet. Only the
// assembled report (including early exits) supplies project observations;
// these still pass through the same independent-command authority check.
func verificationConfidenceRecords(plan *types.ChangePlan, report *types.ChangeReport, projectObservations []types.VerificationConfidenceRecord) []types.VerificationConfidenceRecord {
	if report == nil {
		return nil
	}
	var out []types.VerificationConfidenceRecord
	status := report.NormalizeVerificationStatus()
	if status == types.VerificationStatusUnavailable {
		reason := strings.TrimSpace(report.FailureReasonCode)
		if reason == "" && report.FailureKind != "" {
			reason = string(report.FailureKind)
		}
		out = append(out, types.VerificationConfidenceRecord{
			Source:     "run_tests",
			Category:   "project_runner",
			Status:     "unavailable",
			Severity:   "warning",
			ReasonCode: firstNonEmptyRunTests(reason, "project_runner_unavailable"),
			Detail:     "local project verification was unavailable; delivery may continue but local confidence is not high",
		})
	}
	for _, cmd := range report.ExecutedCommands {
		out = append(out, verificationConfidenceFromCommand(cmd, status)...)
	}
	out = append(out, projectObservations...)
	if plan != nil && reportHasPassedVerificationProbeObservation(report) {
		contracts := types.ChangePlanVerificationBehaviorContracts(plan)
		required := types.HardRequiredWriteBehaviorContractIDs(contracts)
		placementRequired := types.PlacementRequiredWriteBehaviorContractIDs(contracts)
		softRequired := softRequiredWriteBehaviorContractIDs(contracts)
		targetPaths := types.ChangePlanVerificationTargetPaths(plan, nil)
		targets, targetFamilies := recognizedChangedSourcePaths(targetPaths)
		passedIDs := passedVerificationProbeIDs(report)
		covered := map[string]struct{}{}
		placementCovered := map[string]struct{}{}
		changed := map[string]struct{}{}
		declaredChanged := map[string]struct{}{}
		executionTargets := map[string]struct{}{}
		executedTargets := map[string]struct{}{}
		executionReceiptRequired := false
		baselineExpected := false
		for _, probe := range types.ChangePlanVerificationProbes(plan) {
			if !passedIDs[strings.TrimSpace(probe.ID)] {
				continue
			}
			for _, ref := range probe.ChangedSymbolRefs {
				ref = strings.TrimSpace(ref)
				if ref != "" {
					declaredChanged[ref] = struct{}{}
				}
			}
			if probe.ExpectsBaselineFailure {
				baselineExpected = true
			}
			boundPaths := verificationProbeChangedTargetPaths(probe, targets, targetFamilies)
			if len(boundPaths) == 0 {
				continue
			}
			observed := types.ResolveVerificationProbeTargetExecution(plan, probe, report)
			if observed.Applies {
				executionReceiptRequired = true
				for _, path := range boundPaths {
					ref := "path:" + path
					declared := slices.Contains(probe.ChangedSymbolRefs, ref)
					if declared {
						executionTargets[ref] = struct{}{}
					}
					if exactVerificationProbePathObserved(path, observed.Paths) {
						changed[ref] = struct{}{}
						if declared {
							executedTargets[ref] = struct{}{}
						}
					}
				}
				// The observer proves execution, not the relationship between
				// a returned value and each declared assertion. Keep original
				// contract/placement declarations in the plan without promoting
				// them into satisfied observations. Native project tests and the
				// separate source-text contract channel remain available.
				continue
			}
			for _, ref := range probe.ContractRefs {
				ref = strings.TrimSpace(ref)
				if ref != "" {
					covered[ref] = struct{}{}
				}
			}
			for _, ref := range probe.PlacementRefs {
				ref = strings.TrimSpace(ref)
				if ref != "" {
					placementCovered[ref] = struct{}{}
				}
			}
			for _, ref := range probe.ChangedSymbolRefs {
				ref = strings.TrimSpace(ref)
				if ref != "" {
					changed[ref] = struct{}{}
				}
			}
		}
		if len(required) > 0 {
			matched := intersectStringSets(required, covered)
			missing := sortedStringSet(subtractStringSet(required, covered))
			if len(missing) > 0 {
				out = append(out, types.VerificationConfidenceRecord{
					Source:       "verification_probe",
					Category:     "probe_contract_refs",
					Status:       "missing",
					Severity:     "warning",
					ReasonCode:   types.VerificationProbeMissingRequiredContractReasonCode,
					ContractRefs: missing,
					Detail:       "passed verification probes did not supply admissible observations for every required behavior contract; declared refs alone are not assertion evidence",
				})
			}
			if len(matched) > 0 {
				out = append(out, types.VerificationConfidenceRecord{
					Source:       "verification_probe",
					Category:     "probe_contract_refs",
					Status:       "satisfied",
					Severity:     "info",
					ReasonCode:   "verification_probe_contract_ref_covered",
					ContractRefs: matched,
					WitnessKind:  types.WriteBehaviorWitnessVerificationProbe,
					Detail:       "passed identity-coupled verification probes covered required behavior contracts",
				})
			}
		}
		if len(required) > 0 || len(placementRequired) > 0 || len(softRequired) > 0 {
			// Only a receipt for the same explicitly bound target can close
			// its execution debt. A sibling path or an unrelated probe's
			// declaration cannot, even if the overall process passed.
			unobserved := subtractStringSet(executionTargets, executedTargets)
			for ref := range unobserved {
				delete(changed, ref)
			}
			changedRefs := sortedStringSet(changed)
			if len(changedRefs) == 0 || len(unobserved) > 0 {
				declaredRefs := sortedStringSet(declaredChanged)
				reasonCode := "verification_probe_missing_changed_symbol_ref"
				detail := "passed verification probes did not name changed symbols"
				if len(declaredRefs) > 0 {
					reasonCode = "verification_probe_changed_symbol_uncoupled"
					detail = "passed verification probes named changed symbols but none resolved to a compatible active changed source target"
				}
				if executionReceiptRequired {
					reasonCode = "verification_probe_target_execution_unobserved"
					detail = "passed verification probes named changed targets but no complete current-invocation execution observation covered their changed code owners"
					if len(changedRefs) > 0 {
						declaredRefs = sortedStringSet(unobserved)
					}
				}
				out = append(out, types.VerificationConfidenceRecord{
					Source:            "verification_probe",
					Category:          "probe_changed_symbol",
					Status:            "missing",
					Severity:          "warning",
					ReasonCode:        reasonCode,
					ChangedSymbolRefs: declaredRefs,
					Detail:            detail,
				})
			}
			if len(changedRefs) > 0 {
				out = append(out, types.VerificationConfidenceRecord{
					Source:            "verification_probe",
					Category:          "probe_changed_symbol",
					Status:            "satisfied",
					Severity:          "info",
					ReasonCode:        "verification_probe_changed_symbol_coupled",
					ChangedSymbolRefs: changedRefs,
					Detail:            "passed verification probes resolved changed symbols to compatible active source targets",
				})
			}
		}
		if len(placementRequired) > 0 {
			matched := intersectStringSets(placementRequired, placementCovered)
			missing := sortedStringSet(subtractStringSet(placementRequired, placementCovered))
			if len(missing) > 0 {
				out = append(out, types.VerificationConfidenceRecord{
					Source:       "verification_probe",
					Category:     "probe_placement_refs",
					Status:       "missing",
					Severity:     "warning",
					ReasonCode:   "verification_probe_missing_required_placement_ref",
					ContractRefs: missing,
					Detail:       "passed verification probes did not supply admissible observations for every required rendered-text placement contract",
				})
			}
			if len(matched) > 0 {
				out = append(out, types.VerificationConfidenceRecord{
					Source:       "verification_probe",
					Category:     "probe_placement_refs",
					Status:       "satisfied",
					Severity:     "info",
					ReasonCode:   "verification_probe_placement_ref_covered",
					ContractRefs: matched,
					WitnessKind:  types.WriteBehaviorWitnessVerificationProbe,
					Detail:       "passed identity-coupled verification probes bound rendered-text placement contracts",
				})
			}
		}
		if len(softRequired) > 0 {
			matched := intersectStringSets(softRequired, covered)
			missing := sortedStringSet(subtractStringSet(softRequired, covered))
			if len(missing) > 0 {
				out = append(out, types.VerificationConfidenceRecord{
					Source:       "verification_probe",
					Category:     "probe_soft_contract_refs",
					Status:       "missing",
					Severity:     "warning",
					ReasonCode:   "verification_probe_missing_soft_contract_ref",
					ContractRefs: missing,
					Detail:       "passed probes supplied no admissible witness for these required behavior contracts; soft_required still needs compatible evidence for a verified close",
				})
			}
			if len(matched) > 0 {
				out = append(out, types.VerificationConfidenceRecord{
					Source:       "verification_probe",
					Category:     "probe_soft_contract_refs",
					Status:       "satisfied",
					Severity:     "info",
					ReasonCode:   "verification_probe_soft_contract_ref_covered",
					ContractRefs: matched,
					WitnessKind:  types.WriteBehaviorWitnessVerificationProbe,
					Detail:       "passed identity-coupled verification probes supplied observations for these required behavior contracts (soft_required)",
				})
			}
		}
		if baselineExpected {
			expected, observed, unexpectedPass, unavailable := verificationProbeBaselineCommandCounts(plan, report)
			switch {
			case expected > 0 && observed == expected:
				out = append(out, types.VerificationConfidenceRecord{
					Source:     "verification_probe",
					Category:   "probe_baseline",
					Status:     "satisfied",
					Severity:   "info",
					ReasonCode: verificationProbeBaselineObservedReasonCode,
					Detail:     fmt.Sprintf("the same bounded probe failed on the immutable main snapshot and passed after the change (%d/%d)", observed, expected),
				})
			case unexpectedPass > 0:
				out = append(out, types.VerificationConfidenceRecord{
					Source:     "verification_probe",
					Category:   "probe_baseline",
					Status:     "missing",
					Severity:   "warning",
					ReasonCode: verificationProbeBaselineNotObservedReasonCode,
					Detail:     "a probe declared expects_baseline_failure but also passed on the immutable main snapshot; regression authority was not minted",
				})
			case unavailable > 0:
				out = append(out, types.VerificationConfidenceRecord{
					Source:     "verification_probe",
					Category:   "probe_baseline",
					Status:     "unavailable",
					Severity:   "warning",
					ReasonCode: verificationProbeBaselineUnavailableReasonCode,
					Detail:     verificationProbeBaselineUnavailableDetail(report),
				})
			default:
				out = append(out, types.VerificationConfidenceRecord{
					Source:     "verification_probe",
					Category:   "probe_baseline",
					Status:     "missing",
					Severity:   "warning",
					ReasonCode: verificationProbeBaselineNotRunReasonCode,
					Detail:     "probe expected a baseline failure but no baseline probe result is attached",
				})
			}
		}
	}
	return mergeVerificationConfidenceRecords(nil, types.IndependentCommandConfidence(plan, out))
}

func projectTestObservationConfidenceRecords(plan *types.ChangePlan, report *types.ChangeReport) []types.VerificationConfidenceRecord {
	if plan == nil || report == nil {
		return nil
	}
	observations := types.ChangePlanVerificationProjectTestObservations(plan)
	if len(observations) == 0 {
		return nil
	}
	contracts := types.ChangePlanVerificationBehaviorContracts(plan)
	required := types.RequiredWriteBehaviorContractIDs(contracts, true)
	// A validated production plan always has a typed contract domain. Keep the
	// legacy unrestricted shape only for old/imported fixtures that contain no
	// contracts at all. Once a domain exists, planning-only contract refs remain
	// planner guidance and cannot mint verifier debt merely because the declared
	// project assertion was not observed.
	restrictToRequired := len(contracts) > 0
	declared := map[string]struct{}{}
	observed := map[string]struct{}{}
	for _, observation := range observations {
		for _, raw := range observation.ContractRefs {
			if ref := strings.TrimSpace(raw); ref != "" && (!restrictToRequired || stringSetContains(required, ref)) {
				declared[ref] = struct{}{}
			}
		}
		for _, match := range projectTestObservationExecutionMatches(observation, report, true) {
			for _, raw := range types.NativeTestRegistrationContractRefs(plan, report, observation, match.CommandIndex, match.ResultIndex) {
				if ref := strings.TrimSpace(raw); ref != "" && (!restrictToRequired || stringSetContains(required, ref)) {
					observed[ref] = struct{}{}
				}
			}
		}
	}
	var out []types.VerificationConfidenceRecord
	if refs := sortedStringSet(observed); len(refs) > 0 {
		out = append(out, types.VerificationConfidenceRecord{
			Source:       "project_test_observation",
			Category:     "project_test_contract_refs",
			Status:       "satisfied",
			Severity:     "info",
			ReasonCode:   "project_test_contract_ref_observed",
			ContractRefs: refs,
			WitnessKind:  types.WriteBehaviorWitnessProjectTest,
			Detail:       "successful exact typed project-test candidates observed the listed behavior contracts",
		})
	}
	if refs := sortedStringSet(subtractStringSet(declared, observed)); len(refs) > 0 {
		detail := "declared project-test observations lacked a successful exact candidate, the same passed assertion identity, or applicable cited test-method evidence"
		if plan.NativeTestRegistration != nil || plan.PersistenceKind == types.PlanPersistenceNativeTestRegistration {
			detail = "registered test observations lacked a successful exact candidate, the same passed assertion identity, or applicable cited test-method evidence"
		}
		out = append(out, types.VerificationConfidenceRecord{
			Source:       "project_test_observation",
			Category:     "project_test_contract_refs",
			Status:       "missing",
			Severity:     "warning",
			ReasonCode:   types.VerificationProjectTestAssertionNotObservedReasonCode,
			ContractRefs: refs,
			Detail:       detail,
		})
	}
	return out
}

func stringSetContains(set map[string]struct{}, key string) bool {
	_, ok := set[key]
	return ok
}

func projectTestObservationExecuted(observation types.ProjectTestObservation, report *types.ChangeReport) bool {
	return len(projectTestObservationExecutionMatches(observation, report, true)) > 0
}

// projectTestObservationExecutionMatches is the shared success/failure
// identity join. Verdict changes the required command and assertion outcome,
// never the candidate, source path or suite authority.
func projectTestObservationExecutionMatches(observation types.ProjectTestObservation, report *types.ChangeReport, passed bool) []projectTestObservationExecutionMatch {
	if report == nil || report.TestSurface == nil {
		return nil
	}
	testPath := cleanRepoRelPath(observation.TestPath)
	if testPath == "" {
		return nil
	}
	assertionSuite := strings.TrimSpace(observation.AssertionSuite)
	assertionID := strings.TrimSpace(observation.AssertionID)
	if assertionSuite == "" || assertionID == "" {
		return nil
	}
	var matches []projectTestObservationExecutionMatch
	resultScopes := projectTestResultScopeCatalog(report)
	invocations := types.NewNativeTestInvocationIndex(report)
	for candidateIndex, candidate := range report.TestSurface.Candidates {
		expectedSuite, ok := projectTestObservationCandidateSuite(candidate, testPath)
		if !ok {
			continue
		}
		candidateKey := testSurfaceCandidateKey(candidate.Runner, candidate.Framework, candidate.WorkingDir)
		for resultIndex, result := range report.TestResults {
			localSuite, scopeMatches := projectTestResultSuiteForCandidate(candidate, result, resultScopes)
			if result.Kind == types.TestResultKindBuildError || result.Passed != passed ||
				result.ObservationScope != types.TestObservationScopeAssertion ||
				!scopeMatches ||
				strings.TrimSpace(result.AssertionID) != assertionID ||
				!projectTestAssertionSuiteMatches(strings.TrimSpace(result.Suite), assertionSuite) ||
				!projectTestResultSuiteBelongsToPath(candidate, testPath, expectedSuite, localSuite) {
				continue
			}
			for commandIndex, cmd := range report.ExecutedCommands {
				if strings.TrimSpace(cmd.Outcome) != types.ExecutedCommandOutcomeExecuted ||
					(cmd.ExitCode == 0) != passed || strings.TrimSpace(cmd.Runner) == "verification_probe" ||
					testSurfaceCandidateKey(cmd.Runner, cmd.Framework, cmd.WorkingDir) != candidateKey ||
					strings.TrimSpace(cmd.Suite) != expectedSuite || !invocations.Matches(commandIndex, resultIndex) {
					continue
				}
				matches = append(matches, projectTestObservationExecutionMatch{
					CandidateIndex: candidateIndex, CommandIndex: commandIndex, ResultIndex: resultIndex,
				})
				break
			}
		}
	}
	return matches
}

func projectTestObservationCandidateSuite(candidate types.TestSurfaceCandidate, testPath string) (string, bool) {
	if !candidate.HasTestSignal {
		return "", false
	}
	if target := strings.TrimSpace(candidate.MakeTarget); candidate.Runner == "make" || target != "" {
		if target == "" || !declaredCoveragePathContains(candidate.DeclaredCoveragePaths, strings.ToLower(testPath)) {
			return "", false
		}
		return target, true
	}
	if !impactCandidateSupportsSuite(candidate) || !testSurfaceWorkingDirContainsPath(candidate.WorkingDir, testPath) {
		return "", false
	}
	suite := impactSuiteForVerificationTarget(candidate, types.ImpactVerificationTarget{
		Source: "project_test_observation",
	}, testPath)
	if suite == "" || validateRunTestsSuiteSelector(suite) != "" {
		return "", false
	}
	return suite, true
}

// projectTestAssertionSuiteMatches delegates to the one types-level suite
// authority so the satisfied lane (here) and the verify-failure relevance
// lane (BuildVerifyFailureContractRelevance) can never diverge.
func projectTestAssertionSuiteMatches(observed, declared string) bool {
	return types.ProjectTestAssertionSuiteMatches(observed, declared)
}

func projectTestResultSuiteBelongsToPath(
	candidate types.TestSurfaceCandidate,
	testPath string,
	executedSuite string,
	observedSuite string,
) bool {
	if candidate.Runner == "make" {
		// The bounded Make roster is the path-membership proof. Its parser may
		// expose a nested framework suite or only the target-local identity.
		return true
	}
	rel := relatedPathInsideWorkingDir(candidate.WorkingDir, testPath)
	if rel == "" || observedSuite == "" {
		return false
	}
	switch candidate.Runner {
	case "python":
		switch candidate.Framework {
		case pythonFrameworkPytest, "":
			return observedSuite == rel || strings.HasPrefix(observedSuite, rel+"::")
		case pythonFrameworkUnittest:
			module := strings.TrimSuffix(strings.ReplaceAll(rel, "/", "."), ".py")
			baseModule := strings.TrimSuffix(path.Base(rel), ".py")
			return observedSuite == module || strings.HasPrefix(observedSuite, module+".") ||
				observedSuite == baseModule || strings.HasPrefix(observedSuite, baseModule+".")
		case pythonFrameworkDjango:
			selector := djangoSuiteSelector(rel)
			return selector != "" && (observedSuite == selector || strings.HasPrefix(observedSuite, selector+"."))
		}
	case "go":
		want := strings.TrimPrefix(executedSuite, "./")
		return want == "." || want == "" || observedSuite == want || strings.HasSuffix(observedSuite, "/"+want)
	case "java":
		return observedSuite == executedSuite || strings.HasSuffix(observedSuite, "."+executedSuite)
	}
	// These runners already execute the file/class/filter selector derived
	// from testPath. Their structured result formats do not all repeat the
	// source path, so the exact successful command is the membership proof.
	return true
}

func declaredCoveragePathContains(paths []string, wantLower string) bool {
	for _, raw := range paths {
		if strings.ToLower(cleanRepoRelPath(raw)) == wantLower {
			return true
		}
	}
	return false
}

// verificationProbeBaselineUnavailableDetail is the probe_baseline lane's
// detail for an unavailable baseline: the fixed sentence plus the typed
// inner probe reasons of the unavailable baseline rows
// (ExecutedCommand.BaselineProbeReasonCode — fold-in round five, finding
// BB: the confidence lane is where the inner reason is read, the report's
// unavailable-reason lane never sees it).
func verificationProbeBaselineUnavailableDetail(report *types.ChangeReport) string {
	detail := "the immutable main snapshot could not produce a typed baseline verdict for every probe that required one"
	if report == nil {
		return detail
	}
	var reasons []string
	for _, cmd := range report.ExecutedCommands {
		if strings.TrimSpace(cmd.Source) != verificationProbeBaselineSource ||
			strings.TrimSpace(cmd.Outcome) != types.ExecutedCommandOutcomeBaselineUnavailable {
			continue
		}
		if reason := strings.TrimSpace(cmd.BaselineProbeReasonCode); reason != "" {
			reasons = append(reasons, reason)
		}
	}
	if len(reasons) == 0 {
		return detail
	}
	return detail + "; main-snapshot probe reasons: " + strings.Join(dedupStrings(reasons), ",")
}

func verificationProbeBaselineCommandCounts(plan *types.ChangePlan, report *types.ChangeReport) (expected, observed, unexpectedPass, unavailable int) {
	for _, probe := range types.ChangePlanVerificationProbes(plan) {
		if probe.ExpectsBaselineFailure {
			expected++
		}
	}
	if report == nil {
		return expected, 0, 0, 0
	}
	for _, cmd := range report.ExecutedCommands {
		if strings.TrimSpace(cmd.Source) != verificationProbeBaselineSource {
			continue
		}
		// Total over the closed ExecutedCommandOutcome set (consumer census):
		// a baseline-source row carries one of the three baseline labels;
		// any other member on a baseline row is a producer defect and is
		// counted conservatively as unavailable.
		switch strings.TrimSpace(cmd.Outcome) {
		case types.ExecutedCommandOutcomeExpectedFailureObserved:
			observed++
		case types.ExecutedCommandOutcomeExpectedFailureNotObserved:
			unexpectedPass++
		case types.ExecutedCommandOutcomeBaselineUnavailable:
			unavailable++
		case "", types.ExecutedCommandOutcomeExecuted, types.ExecutedCommandOutcomeSyntheticNoTests,
			types.ExecutedCommandOutcomeSyntaxCheckFallback, types.ExecutedCommandOutcomeSyntaxPreflight,
			types.ExecutedCommandOutcomeSuiteSkipped, types.ExecutedCommandOutcomeSuiteContinued,
			types.ExecutedCommandOutcomeRunnerMissing, types.ExecutedCommandOutcomeTimeout, types.ExecutedCommandOutcomeOOM,
			types.ExecutedCommandOutcomeCPULimit, types.ExecutedCommandOutcomeParserError, types.ExecutedCommandOutcomeZeroTests,
			types.ExecutedCommandOutcomeNotConfigured, types.ExecutedCommandOutcomeProbeConfigError,
			types.ExecutedCommandOutcomeExpectedStdoutMissing, types.ExecutedCommandOutcomeFailed:
			unavailable++
		default:
			// Unknown label (not a member; the census pins every member above).
			unavailable++
		}
	}
	return expected, observed, unexpectedPass, unavailable
}

func softRequiredWriteBehaviorContractIDs(contracts []types.WriteBehaviorContract) map[string]struct{} {
	required := types.RequiredWriteBehaviorContractIDs(contracts, true)
	if len(required) == 0 {
		return nil
	}
	for id := range types.HardRequiredWriteBehaviorContractIDs(contracts) {
		delete(required, id)
	}
	if len(required) == 0 {
		return nil
	}
	return required
}

func verificationConfidenceFromCommand(cmd types.ExecutedCommand, status types.VerificationStatus) []types.VerificationConfidenceRecord {
	outcome := strings.TrimSpace(cmd.Outcome)
	runner := strings.TrimSpace(cmd.Runner)
	reason := strings.TrimSpace(cmd.ReasonCode)
	var out []types.VerificationConfidenceRecord
	if types.SourceCheckCommandSucceeded(cmd) {
		var paths []string
		for _, path := range cmd.CoveredPaths {
			paths = append(paths, "path:"+path)
		}
		out = append(out, types.VerificationConfidenceRecord{
			Source:            firstNonEmptyRunTests(strings.TrimSpace(cmd.Source), "syntax_preflight"),
			Category:          "source_compile",
			Status:            "satisfied",
			Severity:          "info",
			ReasonCode:        "source_compile_ok",
			Detail:            "source checker completed successfully for exact input path(s): " + strings.Join(cmd.CoveredPaths, ", "),
			ChangedSymbolRefs: paths,
		})
	}
	if runner == "verification_probe" {
		// Total over the closed ExecutedCommandOutcome set (consumer census).
		switch outcome {
		case types.ExecutedCommandOutcomeParserError, types.ExecutedCommandOutcomeRunnerMissing, types.ExecutedCommandOutcomeTimeout,
			types.ExecutedCommandOutcomeOOM, types.ExecutedCommandOutcomeCPULimit, types.ExecutedCommandOutcomeProbeConfigError:
			out = append(out, types.VerificationConfidenceRecord{
				Source:     firstNonEmptyRunTests(strings.TrimSpace(cmd.Source), "verification_probe"),
				Category:   "probe_execution",
				Status:     "unavailable",
				Severity:   "warning",
				ReasonCode: firstNonEmptyRunTests(reason, "verification_probe_unavailable"),
				Detail:     "verification probe did not produce a behavior verdict",
			})
		case types.ExecutedCommandOutcomeExpectedStdoutMissing:
			out = append(out, types.VerificationConfidenceRecord{
				Source:     firstNonEmptyRunTests(strings.TrimSpace(cmd.Source), "verification_probe"),
				Category:   "probe_contract",
				Status:     "missing",
				Severity:   "error",
				ReasonCode: "verification_probe_expected_stdout_missing",
				Detail:     "verification probe passed execution but missed expected stdout fragments",
			})
		case "", types.ExecutedCommandOutcomeExecuted, types.ExecutedCommandOutcomeSyntheticNoTests,
			types.ExecutedCommandOutcomeSyntaxCheckFallback, types.ExecutedCommandOutcomeSyntaxPreflight,
			types.ExecutedCommandOutcomeSuiteSkipped, types.ExecutedCommandOutcomeSuiteContinued,
			types.ExecutedCommandOutcomeZeroTests, types.ExecutedCommandOutcomeNotConfigured,
			types.ExecutedCommandOutcomeExpectedFailureObserved, types.ExecutedCommandOutcomeExpectedFailureNotObserved,
			types.ExecutedCommandOutcomeBaselineUnavailable, types.ExecutedCommandOutcomeFailed:
			// No per-command confidence record: the baseline rows are read by
			// the probe_baseline lane, the launched rows by the verdict, the
			// patch-review row by the report.
		default:
			// Unknown label (not a member; the census pins every member above).
		}
	}
	return out
}

// reportHasPassedVerificationProbeObservation is deliberately broader than
// the former probe-only gate: an exact contract-ref receipt does not become
// less authoritative merely because run_tests also executed an independent
// project suite in the same report, even if that independent suite fails. This
// retains bounded observations, not overall success: the report's failure and
// the proof profile still control aggregate verification. It reads only typed
// command and TestResult identities, never runner output or model prose.
func reportHasPassedVerificationProbeObservation(report *types.ChangeReport) bool {
	if report == nil {
		return false
	}
	passedResult := false
	for _, row := range report.TestResults {
		if row.Passed && strings.HasPrefix(strings.TrimSpace(row.Suite), "verification_probe/") &&
			strings.TrimSpace(row.AssertionID) != "" {
			passedResult = true
			break
		}
	}
	if !passedResult {
		return false
	}
	for _, cmd := range report.ExecutedCommands {
		if strings.TrimSpace(cmd.Runner) == "verification_probe" &&
			strings.TrimSpace(cmd.Outcome) == types.ExecutedCommandOutcomeExecuted && cmd.ExitCode == 0 {
			return true
		}
	}
	return false
}

func mergeVerificationConfidenceRecords(existing, next []types.VerificationConfidenceRecord) []types.VerificationConfidenceRecord {
	if len(existing) == 0 && len(next) == 0 {
		return nil
	}
	out := make([]types.VerificationConfidenceRecord, 0, len(existing)+len(next))
	seen := map[string]bool{}
	add := func(rec types.VerificationConfidenceRecord) {
		rec.Source = strings.TrimSpace(rec.Source)
		rec.Category = strings.TrimSpace(rec.Category)
		rec.Status = strings.TrimSpace(rec.Status)
		rec.Severity = strings.TrimSpace(rec.Severity)
		rec.ReasonCode = strings.TrimSpace(rec.ReasonCode)
		rec.ContractRefs = dedupStrings(rec.ContractRefs)
		rec.ChangedSymbolRefs = dedupStrings(rec.ChangedSymbolRefs)
		rec.Detail = strings.TrimSpace(rec.Detail)
		rec.WitnessKind = types.WriteBehaviorWitnessKind(strings.TrimSpace(string(rec.WitnessKind)))
		if rec.Category == "" && rec.ReasonCode == "" && rec.Status == "" {
			return
		}
		key := strings.Join([]string{
			rec.Source,
			rec.Category,
			rec.Status,
			rec.Severity,
			rec.ReasonCode,
			strings.Join(rec.ContractRefs, ","),
			strings.Join(rec.ChangedSymbolRefs, ","),
			rec.Detail,
			string(rec.WitnessKind),
		}, "\x00")
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, rec)
	}
	for _, rec := range existing {
		add(rec)
	}
	for _, rec := range next {
		add(rec)
	}
	return out
}

func intersectStringSets(a, b map[string]struct{}) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	out := make([]string, 0)
	for k := range a {
		if _, ok := b[k]; ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return dedupStrings(out)
}

func sortedStringSet(in map[string]struct{}) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for k := range in {
		out = append(out, k)
	}
	sort.Strings(out)
	return dedupStrings(out)
}

func firstNonEmptyRunTests(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func renderAggregateTestSummary(repoRoot string, plans []runnerPlan, reports []*types.ChangeReport, aggregate *types.ChangeReport) string {
	if len(plans) == 1 && len(reports) == 1 {
		return renderTestSummary(plans[0].Runner, reports[0])
	}
	passedProjects := 0
	for _, report := range reports {
		if report != nil && report.Passed {
			passedProjects++
		}
	}
	var b strings.Builder
	status := aggregate.NormalizeVerificationStatus()
	totalAssertions, failedAssertions := countAvailableReportAssertions(reports)
	if status == types.VerificationStatusUnavailable {
		fmt.Fprintf(&b, "[run_tests: projects=%d verdict=UNAVAILABLE] local verification unavailable; %d/%d project(s) produced a usable pass signal; %d diagnostic row(s), %d real assertion(s).",
			len(plans), passedProjects, len(plans), len(aggregate.TestResults), totalAssertions)
	} else {
		fmt.Fprintf(&b, "[run_tests: projects=%d] %d/%d project(s) passed; %d assertion(s), %d failed.",
			len(plans), passedProjects, len(plans), totalAssertions, failedAssertions)
	}
	failedShown := 0
	for idx, report := range reports {
		if report == nil || report.Passed || failedShown >= 3 {
			continue
		}
		fmt.Fprintf(&b, " %s", runnerPlanLabel(repoRoot, plans[idx]))
		if report.FailureSummary != "" {
			fmt.Fprintf(&b, ": %s", report.FailureSummary)
		}
		failedShown++
	}
	b.WriteString(renderNoTestsInvocationSummary(aggregate))
	return b.String()
}

func makeExecutionFailureReport(suite, detail string, buildFailed bool) *types.ChangeReport {
	return &types.ChangeReport{
		TestResults: []types.TestResult{{
			Kind:          types.TestResultKindBuildError,
			AssertionID:   suite,
			Suite:         suite,
			Passed:        false,
			FailureDetail: detail,
		}},
		Passed:         false,
		BuildFailed:    buildFailed,
		FailureSummary: detail,
	}
}

// makeResourceExhaustionReport builds a ChangeReport for a
// supervisor-classified resource-exhaustion exit (timeout / OOM /
// cpu_limit). The verifier's heuristic hint (clearForReplan) reads
// FailureKind to switch the retry narrative away from "tests failed"
// to a kind-specific corrective direction the planner can act on.
//
// Why a synthetic TestResult: ChangeReport consumers (the
// best-known-good latch + score-based selectFinalReport) iterate over
// TestResults; an empty slice would let a regression-with-resource-
// exhaustion silently lose to a previous iteration that had at least
// one passing test. The synthetic build_error row participates in
// counts but is intentionally never confused with a unit test
// (Kind=TestResultKindBuildError).
func makeResourceExhaustionReport(kind, detail string) *types.ChangeReport {
	var fk types.FailureKind
	// Total over the closed ExecutedCommandOutcome set (consumer census):
	// only the three infrastructure labels are resource kinds; every other
	// member (never passed by a producer — the infra roster census pins the
	// callers) and an unknown label degrade to a crash.
	switch kind {
	case types.ExecutedCommandOutcomeTimeout:
		fk = types.FailureKindTimeout
	case types.ExecutedCommandOutcomeOOM:
		fk = types.FailureKindOOM
	case types.ExecutedCommandOutcomeCPULimit:
		fk = types.FailureKindCPULimit
	case "", types.ExecutedCommandOutcomeExecuted, types.ExecutedCommandOutcomeSyntheticNoTests,
		types.ExecutedCommandOutcomeSyntaxCheckFallback, types.ExecutedCommandOutcomeSyntaxPreflight,
		types.ExecutedCommandOutcomeSuiteSkipped, types.ExecutedCommandOutcomeSuiteContinued,
		types.ExecutedCommandOutcomeRunnerMissing, types.ExecutedCommandOutcomeParserError, types.ExecutedCommandOutcomeZeroTests,
		types.ExecutedCommandOutcomeNotConfigured, types.ExecutedCommandOutcomeProbeConfigError,
		types.ExecutedCommandOutcomeExpectedStdoutMissing, types.ExecutedCommandOutcomeExpectedFailureObserved,
		types.ExecutedCommandOutcomeExpectedFailureNotObserved, types.ExecutedCommandOutcomeBaselineUnavailable,
		types.ExecutedCommandOutcomeFailed:
		fk = types.FailureKindCrash
	default:
		fk = types.FailureKindCrash
	}
	return &types.ChangeReport{
		TestResults: []types.TestResult{{
			Kind:          types.TestResultKindBuildError,
			AssertionID:   string(fk),
			Suite:         string(fk),
			Passed:        false,
			FailureDetail: detail,
		}},
		Passed:         false,
		BuildFailed:    fk == types.FailureKindOOM || fk == types.FailureKindTimeout || fk == types.FailureKindCPULimit,
		FailureSummary: detail,
		FailureKind:    fk,
	}
}

// detectRunnerMissing classifies whether the runner's primary binary
// is absent from the execution environment. Returns (true, binaryName)
// when the failure mode is "tool not installed" rather than "tool ran
// and reported red". Three signals trigger detection:
//
//  1. Exit code 127 — POSIX convention for "command not found" set
//     by sh / bash when invoking an unknown binary. Both Linux and
//     macOS shells produce this.
//  2. Go's os/exec returns exec.ErrNotFound when LookPath fails on
//     a direct (non-shell-wrapped) invocation. We unwrap runErr's
//     chain to spot it.
//  3. Output (stderr captured via combined buffer) contains the
//     shell-emitted "command not found" / "not found" / "executable
//     file not found" patterns. Matched defensively against the
//     runner's primary binary name so a test's literal "X not found"
//     output doesn't false-positive.
//
// runnerPrimaryBinary maps each runner identifier to its expected
// CLI binary so we know which substring to anchor detection on. The
// shell wrapper inside Execute does `sh -c "<cmdStr>"`; we look at
// runErr's exit code first (cheapest), then fall back to output
// pattern matching for environments where the supervisor swallowed
// the exit code.
func detectRunnerMissing(runner string, runErr error, output string) (bool, string, string) {
	bin := runnerPrimaryBinary(runner)
	if bin == "" {
		return false, "", ""
	}
	// 1. Exit code 127 from the shell wrapper.
	if runErr != nil {
		if exitCode := extractExitCode(runErr); exitCode == 127 {
			return true, bin, "exit_code_127"
		}
		// 2. Direct exec.ErrNotFound (rare with shell wrapper but
		//    cheap to check; covers future direct-Cmd refactors).
		if errors.Is(runErr, exec.ErrNotFound) {
			return true, bin, "exec.ErrNotFound"
		}
	}
	// 3. Stderr/stdout patterns. We anchor on bin to keep false-
	//    positive rate low — a test that prints "foo not found" in
	//    its assertion message must NOT trip detection. The patterns
	//    cover sh / bash / dash / zsh / Windows cmd shapes.
	patterns := []string{
		bin + ": command not found",
		bin + ": not found",
		bin + " not found",
		"executable file not found",
		"is not recognized as an internal or external command", // Windows cmd
		"No such file or directory: '" + bin + "'",
	}
	if runner == "python" {
		// pythonInterpreter resolves to `python3` / `python` / a
		// venv path, NOT bare `pytest`. The shell can therefore
		// fail with the interpreter name in its missing-binary
		// message, AND Python itself can fail with a distinct
		// "No module named pytest" error when the interpreter
		// resolves but pytest isn't installed for it. Both shapes
		// indicate operator-fixable env issues that re-running
		// the planner can't address.
		patterns = append(patterns,
			"python: command not found",
			"python: not found",
			"python3: command not found",
			"python3: not found",
			"No module named pytest",
			"No module named 'pytest'",
		)
	}
	lower := strings.ToLower(output)
	for _, p := range patterns {
		if strings.Contains(lower, strings.ToLower(p)) {
			return true, bin, "pattern: " + p
		}
	}
	return false, "", ""
}

func detectRunnerMissingForPlan(plan runnerPlan, runErr error, output string) (bool, string, string) {
	bin := runnerPrimaryBinaryForPlan(plan)
	if bin == "" {
		return false, "", ""
	}
	if missing, missingBin, reason := detectRunnerMissing(plan.Runner, runErr, output); missing {
		if plan.Runner == "python" && plan.Framework == pythonFrameworkUnittest && missingBin == "pytest" {
			return false, "", ""
		}
		return true, missingBin, reason
	}
	if exitCode := extractExitCode(runErr); exitCode == 127 || exitCode == 126 {
		return true, bin, fmt.Sprintf("exit_code_%d", exitCode)
	}
	if outputIndicatesMissingBinary(output, bin) {
		return true, bin, "output_pattern"
	}
	return false, "", ""
}

func outputIndicatesMissingBinary(output, bin string) bool {
	bin = strings.TrimSpace(bin)
	if bin == "" {
		return false
	}
	patterns := []string{
		bin + ": command not found",
		bin + ": not found",
		bin + " not found",
		"executable file not found",
		"is not recognized as an internal or external command",
		"No such file or directory: '" + bin + "'",
	}
	lower := strings.ToLower(output)
	for _, p := range patterns {
		if strings.Contains(lower, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

// extractExitCode best-effort pulls the process exit code out of an
// exec error chain. *exec.ExitError is the typical wrapper; other
// shapes return -1.
func extractExitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ee.ProcessState != nil {
			return ee.ProcessState.ExitCode()
		}
	}
	return -1
}

// truncateForLog returns a single-line excerpt suitable for embedding
// in an INFO log line or a model-facing summary: trims surrounding
// whitespace, replaces interior newlines + carriage returns with the
// pilcrow visible-marker so multi-line output stays readable on one
// log line, and caps to maxBytes (UTF-8 safe — backs up to a rune
// boundary instead of slicing mid-rune).
func truncateForLog(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", " ¶ ")
	// HYG-2 G18: the former hand-rolled rune-boundary backoff moved to
	// the shared primitive — behavior-identical, including the
	// maxBytes<=0 pass-through above.
	return types.TruncateBytesEllipsis(s, maxBytes)
}

// runnerPrimaryBinary returns the CLI binary name we expect the
// runner to invoke (i.e. the first token of the canonical command
// template in buildRunCommand). Empty when the runner uses a
// project-local launcher we can't predict (e.g. `npm test` calls
// whatever package.json's "test" script defines).
func runnerPrimaryBinary(runner string) string {
	switch runner {
	case "go":
		return "go"
	case "python":
		return "pytest"
	case "rust":
		return "cargo"
	case "java":
		// Maven first, then Gradle wrapper. We can't know which
		// without inspecting the project; default to mvn since
		// `pom.xml` is the more common project shape, and the
		// Gradle wrapper (`./gradlew`) is a project-local script
		// that almost always exists when build.gradle is present.
		return "mvn"
	case "ruby":
		return "bundle"
	case "swift":
		return "swift"
	case "cmake":
		return "ctest"
	case "meson":
		return "meson"
	case "make":
		return "make"
	case "hvigor":
		return "hvigorw"
	case "cjpm":
		return "cjpm"
	case "node":
		// `npm test` — npm is the binary; the test script is
		// project-defined. If npm is missing we want to detect.
		return "npm"
	}
	return ""
}

func runnerPrimaryBinaryForPlan(plan runnerPlan) string {
	if plan.Runner == "java" && plan.Framework == javaFrameworkDirectMain {
		return "javac"
	}
	if plan.Runner == "python" && (plan.Framework == pythonFrameworkUnittest || plan.Framework == pythonFrameworkDjango) {
		return "python"
	}
	return runnerPrimaryBinary(plan.Runner)
}

// hasPythonTestInfrastructure returns true when the given root
// contains any signal that this project intends to run Python tests.
// The detector is a superset of file-name discovery (per fix B in
// the user's design spec): test source files (test_*.py / *_test.py /
// conftest.py) AND project configuration hints (pytest.ini /
// pyproject.toml / setup.cfg / tox.ini / noxfile.py) all count. Any
// one signal flips the result to true.
//
// Rationale: a pyproject.toml without test files still implies the
// operator has a pytest workflow they expect to drive — bare
// scaffolding repos rarely have one. Conversely, a repo with only
// a single .py file and no manifests is almost always a "throwaway
// script" plan; running pytest there is wasted work and on hosts
// without pytest installed produces a false-negative verify_failed.
func hasPythonTestInfrastructure(root string) bool {
	if root == "" {
		return false
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return false
	}
	// Top-level config files take precedence — cheaper to stat than
	// to walk. Walk is the fallback for nested test sources.
	configFiles := []string{
		"pytest.ini", "pyproject.toml", "setup.cfg",
		"tox.ini", "noxfile.py", "conftest.py", "runtests.py",
	}
	for _, name := range configFiles {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			return true
		}
	}
	stop := errors.New("found-test-infra")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path == root {
				return nil
			}
			switch name {
			case ".git", ".hg", ".svn",
				"node_modules", "vendor", "target",
				"dist", "build", "out", ".tox",
				".venv", "venv", "env", ".virtualenv",
				"__pycache__", ".pytest_cache", ".mypy_cache",
				".idea", ".vscode", ".gradle", ".mvn",
				".codrax":
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case name == "conftest.py":
			return stop
		case strings.HasPrefix(name, "test_") && strings.HasSuffix(name, ".py"):
			return stop
		case strings.HasSuffix(name, "_test.py"):
			return stop
		case name == "runtests.py":
			return stop
		case name == "pytest.ini" || name == "pyproject.toml" ||
			name == "setup.cfg" || name == "tox.ini" || name == "noxfile.py":
			return stop
		}
		return nil
	})
	return errors.Is(err, stop)
}

func detectPythonTestFramework(root string) string {
	if hasDjangoTestRunner(root) {
		return pythonFrameworkDjango
	}
	if hasPythonPytestConfig(root) {
		return pythonFrameworkPytest
	}
	if hasPythonUnittestSignal(root) {
		return pythonFrameworkUnittest
	}
	return pythonFrameworkPytest
}

// detectNodeTestFramework distinguishes structured Jest/Vitest reporter
// contracts from arbitrary repository-owned npm test scripts. Unknown scripts
// still execute, but their honest authority is the process exit status rather
// than JSON fields the script never promised to emit.
func detectNodeTestFramework(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return nodeFrameworkExitStatus
	}
	var manifest struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &manifest) != nil {
		return nodeFrameworkExitStatus
	}
	if nodeTestScriptUsesStructuredJSON(manifest.Scripts["test"]) {
		return ""
	}
	return nodeFrameworkExitStatus
}

func nodeTestScriptUsesStructuredJSON(script string) bool {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(script)))
	if len(fields) == 0 {
		return false
	}
	nextExecutable := func(start int) string {
		for start < len(fields) && strings.Contains(fields[start], "=") && !strings.HasPrefix(fields[start], "=") {
			start++
		}
		if start >= len(fields) {
			return ""
		}
		return filepath.Base(strings.Trim(fields[start], `"'`))
	}
	executable := nextExecutable(0)
	switch executable {
	case "npx", "bunx", "yarn":
		executable = nextExecutable(1)
	case "pnpm":
		start := 1
		if start < len(fields) && fields[start] == "exec" {
			start++
		}
		executable = nextExecutable(start)
	case "cross-env", "cross-env-shell":
		executable = nextExecutable(1)
	}
	return executable == "jest" || executable == "vitest" || strings.HasPrefix(executable, "vitest.")
}

func normalizePythonFrameworkChoice(root, framework string) string {
	framework = strings.ToLower(strings.TrimSpace(framework))
	if hasDjangoTestRunner(root) {
		return pythonFrameworkDjango
	}
	if framework != "" {
		return framework
	}
	return detectPythonTestFramework(root)
}

func hasDjangoTestRunner(root string) bool {
	if root == "" {
		return false
	}
	for _, candidate := range []string{
		filepath.Join(root, "runtests.py"),
		filepath.Join(root, "tests", "runtests.py"),
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func hasPythonPytestConfig(root string) bool {
	if root == "" {
		return false
	}
	stop := errors.New("found pytest config")
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if info != nil && info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		name := info.Name()
		if info.IsDir() {
			if shouldSkipPythonProbeDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		switch name {
		case "pytest.ini", "pyproject.toml", "setup.cfg", "tox.ini", "noxfile.py", "conftest.py":
			return stop
		}
		return nil
	})
	return errors.Is(err, stop)
}

func hasPythonUnittestSignal(root string) bool {
	if root == "" {
		return false
	}
	stop := errors.New("found unittest signal")
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if info != nil && info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		name := info.Name()
		if info.IsDir() {
			if shouldSkipPythonProbeDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if !(strings.HasPrefix(name, "test_") && strings.HasSuffix(name, ".py")) && !strings.HasSuffix(name, "_test.py") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if len(data) > 64*1024 {
			data = data[:64*1024]
		}
		text := string(data)
		if strings.Contains(text, "unittest.TestCase") ||
			strings.Contains(text, "import unittest") ||
			strings.Contains(text, "from unittest") {
			return stop
		}
		return nil
	})
	return errors.Is(err, stop)
}

func shouldSkipPythonProbeDir(name string) bool {
	switch name {
	case ".git", ".hg", ".svn",
		"node_modules", "vendor", "target",
		"dist", "build", "out", ".tox",
		".venv", "venv", "env", ".virtualenv",
		"__pycache__", ".pytest_cache", ".mypy_cache",
		".idea", ".vscode", ".gradle", ".mvn",
		".codrax":
		return true
	}
	return false
}

// runnerHasNoTestWork is the unified "is there test work for this
// runner under root?" predicate used by both the pre-flight skip
// and the runner_missing tier (fix C). For python it consults
// hasPythonTestInfrastructure (then a separate typed framework
// decision chooses pytest or unittest); for other runners it falls
// through to hasNoTestSources's file-name walk. Returns true when
// there is NO test work.
func runnerHasNoTestWork(runner, root string) bool {
	if runner == "python" {
		return !hasPythonTestInfrastructure(root)
	}
	return hasNoTestSources(runner, root)
}

func preferredRunnerFromChangePlan(ctx *types.BusContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	plan := ctx.Mutable.ChangePlan()
	if plan == nil {
		return ""
	}
	seen := map[string]bool{}
	for _, p := range types.ChangePlanVerificationTargetPaths(plan, ctx.Mutable.WriteWorkflowRun()) {
		runner := runnerForPath(p)
		if runner != "" {
			seen[runner] = true
		}
	}
	if len(seen) != 1 {
		return ""
	}
	for runner := range seen {
		return runner
	}
	return ""
}

func runnerForPath(path string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	switch ext {
	case ".py":
		return "python"
	case ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs":
		return "node"
	case ".go":
		return "go"
	case ".rs":
		return "rust"
	case ".java", ".kt", ".kts":
		return "java"
	case ".rb":
		return "ruby"
	case ".swift":
		return "swift"
	case ".c", ".cc", ".cpp", ".cxx", ".h", ".hpp":
		return "cmake"
	}
	return ""
}

func runnerExecutionEnv(runner, repoRoot, runnerRoot, mainRoot string) []string {
	return runnerExecutionEnvForBase(os.Environ(), runner, repoRoot, runnerRoot, mainRoot)
}

func runnerExecutionEnvForBase(base []string, runner, repoRoot, runnerRoot, mainRoot string) []string {
	env := append([]string(nil), base...)
	if runnerRoot != "" {
		env = withEnvValue(env, "PWD", runnerRoot)
	}
	if runner != "python" {
		return env
	}
	pythonPath := pythonWorktreePythonPath(envValue(env, "PYTHONPATH"), repoRoot, runnerRoot, mainRoot)
	env = withEnvValue(env, "PYTHONPATH", pythonPath)
	return env
}

func pythonWorktreePythonPath(existing, repoRoot, runnerRoot, mainRoot string) string {
	var out []string
	seen := make(map[string]bool)
	mainKey := cleanAbsPathKey(mainRoot)
	add := func(path string, dropMain bool) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		key := cleanAbsPathKey(path)
		if key == "" {
			key = path
		}
		if dropMain && mainKey != "" && key == mainKey {
			return
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, path)
	}

	for _, root := range pythonWorktreeImportRoots(repoRoot, runnerRoot) {
		add(root, false)
	}
	for _, entry := range filepath.SplitList(existing) {
		add(entry, true)
	}
	return strings.Join(out, string(os.PathListSeparator))
}

func pythonWorktreeImportRoots(repoRoot, runnerRoot string) []string {
	var roots []string
	seen := make(map[string]bool)
	add := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		key := cleanAbsPathKey(path)
		if key == "" {
			key = path
		}
		if seen[key] {
			return
		}
		seen[key] = true
		roots = append(roots, path)
	}
	addSourceLayoutRoot := func(root string) {
		root = strings.TrimSpace(root)
		if root == "" {
			return
		}
		for _, child := range []string{"src", "lib"} {
			candidate := filepath.Join(root, child)
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				add(candidate)
			}
		}
		add(root)
	}

	addSourceLayoutRoot(repoRoot)
	if cleanAbsPathKey(runnerRoot) != cleanAbsPathKey(repoRoot) {
		addSourceLayoutRoot(runnerRoot)
	}
	return roots
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for _, item := range env {
		if strings.HasPrefix(item, prefix) {
			return strings.TrimPrefix(item, prefix)
		}
	}
	return ""
}

func withEnvValue(env []string, key, value string) []string {
	prefix := key + "="
	next := make([]string, 0, len(env)+1)
	replaced := false
	for _, item := range env {
		if strings.HasPrefix(item, prefix) {
			if !replaced {
				next = append(next, prefix+value)
				replaced = true
			}
			continue
		}
		next = append(next, item)
	}
	if !replaced {
		next = append(next, prefix+value)
	}
	return next
}

func cleanAbsPathKey(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(abs)
}

func inferDjangoSuiteFromChangePlan(ctx *types.BusContext, repoRoot string) string {
	if ctx == nil || ctx.Mutable == nil || strings.TrimSpace(repoRoot) == "" {
		return ""
	}
	plan := ctx.Mutable.ChangePlan()
	if plan == nil {
		return ""
	}
	paths := types.ChangePlanVerificationTargetPaths(plan, ctx.Mutable.WriteWorkflowRun())
	for _, raw := range dedupeStringsPreserveOrder(paths) {
		rel := cleanRepoRelPath(raw)
		if rel == "" || !strings.HasSuffix(strings.ToLower(rel), ".py") {
			continue
		}
		if strings.HasPrefix(rel, "tests/") {
			return djangoSuiteSelector(rel)
		}
	}
	for _, raw := range dedupeStringsPreserveOrder(paths) {
		rel := cleanRepoRelPath(raw)
		if rel == "" || !strings.HasSuffix(strings.ToLower(rel), ".py") || strings.HasPrefix(rel, "tests/") {
			continue
		}
		base := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
		if suite := findUniqueDjangoTestFileSuite(repoRoot, rel, base); suite != "" {
			return suite
		}
		if suite := findUniqueDjangoTestLabelSuite(repoRoot, rel, base); suite != "" {
			return suite
		}
	}
	return ""
}

func findUniqueDjangoTestFileSuite(repoRoot, rel, sourceBase string) string {
	sourceBase = strings.TrimSpace(sourceBase)
	if sourceBase == "" {
		return ""
	}
	testsRoot := filepath.Join(repoRoot, "tests")
	names := map[string]bool{
		"test_" + sourceBase + ".py": true,
		sourceBase + "_tests.py":     true,
	}
	var matches []string
	_ = filepath.WalkDir(testsRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".codrax", "__pycache__":
				return filepath.SkipDir
			}
			return nil
		}
		if !names[d.Name()] {
			return nil
		}
		testRelNative, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return nil
		}
		testRel := filepath.ToSlash(testRelNative)
		if !djangoTestFileLabelMatchesSource(testRel, rel, sourceBase) {
			return nil
		}
		matches = append(matches, testRel)
		return nil
	})
	if len(matches) != 1 {
		return ""
	}
	return djangoSuiteSelector(matches[0])
}

func djangoTestFileLabelMatchesSource(testRel, sourceRel, sourceBase string) bool {
	label := djangoImmediateTestLabel(testRel)
	if label == "" {
		return true
	}
	return djangoSuiteTargetTokens(sourceRel, sourceBase)[djangoSuiteToken(label)]
}

func djangoImmediateTestLabel(testRel string) string {
	rel := cleanRepoRelPath(testRel)
	if !strings.HasPrefix(rel, "tests/") {
		return ""
	}
	rest := strings.TrimPrefix(rel, "tests/")
	parts := strings.Split(rest, "/")
	if len(parts) <= 1 {
		return ""
	}
	return parts[0]
}

func findUniqueDjangoTestLabelSuite(repoRoot, rel, sourceBase string) string {
	testsRoot := filepath.Join(repoRoot, "tests")
	entries, err := os.ReadDir(testsRoot)
	if err != nil {
		return ""
	}
	targets := djangoSuiteTargetTokens(rel, sourceBase)
	var matches []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == "__pycache__" {
			continue
		}
		if targets[djangoSuiteToken(name)] {
			matches = append(matches, name)
		}
	}
	if len(matches) != 1 {
		return ""
	}
	return matches[0]
}

func djangoSuiteTargetTokens(rel, sourceBase string) map[string]bool {
	targets := make(map[string]bool)
	add := func(s string) {
		token := djangoSuiteToken(s)
		if token != "" {
			targets[token] = true
		}
	}
	add(sourceBase)
	for _, part := range strings.Split(cleanRepoRelPath(rel), "/") {
		part = strings.TrimSuffix(part, filepath.Ext(part))
		switch part {
		case "", "django", "contrib":
			continue
		default:
			add(part)
		}
	}
	return targets
}

func djangoSuiteToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "test_")
	s = strings.TrimSuffix(s, "_tests")
	s = strings.TrimSuffix(s, "_test")
	s = strings.TrimSuffix(s, "tests")
	s = strings.TrimSuffix(s, "test")
	if len(s) > 3 && strings.HasSuffix(s, "s") {
		s = strings.TrimSuffix(s, "s")
	}
	return strings.Trim(s, "_-. ")
}

func cleanRepoRelPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = filepath.ToSlash(path)
	path = strings.TrimPrefix(path, "./")
	path = strings.TrimPrefix(path, "/")
	for strings.Contains(path, "//") {
		path = strings.ReplaceAll(path, "//", "/")
	}
	return path
}

func dedupeStringsPreserveOrder(values []string) []string {
	seen := make(map[string]bool, len(values))
	var out []string
	for _, value := range values {
		key := strings.TrimSpace(value)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	return out
}

// planFilesByExt returns the absolute paths of every plan TargetPath
// whose lowercased basename ends in one of the supplied extensions
// (each ext is matched as a suffix, so callers pass ".py", ".js",
// etc.) AND whose path resolves inside `root` (typically the
// worktree). Used by the per-runner syntax-check fallbacks to pick
// files for the alternate verification when no test infrastructure
// exists.
func planFilesByExt(ctx *types.BusContext, root string, exts []string) []string {
	if ctx == nil || ctx.Mutable == nil {
		return nil
	}
	plan := ctx.Mutable.ChangePlan()
	if plan == nil {
		return nil
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		rootAbs = root
	}
	var out []string
	verificationPaths := types.ChangePlanVerificationTargetPaths(plan, ctx.Mutable.WriteWorkflowRun())
	seen := make(map[string]bool, len(verificationPaths))
	for _, p := range verificationPaths {
		p = strings.TrimSpace(p)
		lower := strings.ToLower(p)
		matched := false
		for _, ext := range exts {
			if strings.HasSuffix(lower, ext) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		var abs string
		if filepath.IsAbs(p) {
			abs = filepath.Clean(p)
		} else {
			abs = filepath.Clean(filepath.Join(rootAbs, p))
		}
		// Reject anything that resolves outside the worktree —
		// belt-and-braces, since plan validation already enforces
		// repo-relative + no-escape.
		if rel, err := filepath.Rel(rootAbs, abs); err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if info, err := os.Stat(abs); err != nil || info.IsDir() {
			continue
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		out = append(out, abs)
	}
	return out
}

// planPythonFilesUnder is the python-specific shorthand for
// planFilesByExt(ctx, root, []string{".py"}). Kept named so
// runPyCompileFallback's intent reads cleanly.
func planPythonFilesUnder(ctx *types.BusContext, root string) []string {
	return planFilesByExt(ctx, root, []string{".py"})
}

type sourceCheckProvider struct {
	Runner              string
	PreflightExtensions []string
	NoTestExtensions    []string
	BeforeProjectRunner bool
	Run                 func(ctx *types.BusContext, label, runnerRoot string, files []string) (*types.ChangeReport, string)
}

var sourceCheckProviderRegistry = []sourceCheckProvider{
	{
		Runner:              "python",
		PreflightExtensions: []string{".py"},
		NoTestExtensions:    []string{".py"},
		BeforeProjectRunner: true,
		Run:                 runPyCompileFallback,
	},
	{
		Runner:              "node",
		PreflightExtensions: nodeJavaScriptExtensions(),
		NoTestExtensions:    append(append([]string{}, nodeJavaScriptExtensions()...), nodeTypeScriptExtensions()...),
		BeforeProjectRunner: true,
		Run:                 runNodeCheckFallback,
	},
	{
		Runner:              "ruby",
		PreflightExtensions: []string{".rb"},
		NoTestExtensions:    []string{".rb"},
		BeforeProjectRunner: true,
		Run:                 runRubyCheckFallback,
	},
	{
		Runner:              "go",
		PreflightExtensions: []string{".go"},
		NoTestExtensions:    []string{".go"},
		BeforeProjectRunner: false,
		Run:                 runGoCompileFallback,
	},
	{
		Runner:              "java",
		NoTestExtensions:    []string{".java", ".kt"},
		BeforeProjectRunner: false,
		Run:                 runJavaCompileFallback,
	},
	{
		Runner:              "swift",
		NoTestExtensions:    []string{".swift"},
		BeforeProjectRunner: false,
		Run:                 runSwiftCompileFallback,
	},
}

func nodeJavaScriptExtensions() []string {
	return []string{".js", ".jsx", ".mjs", ".cjs"}
}

func nodeTypeScriptExtensions() []string {
	return []string{".ts", ".tsx", ".mts", ".cts"}
}

func sourceCheckProviderForRunner(runner string) (*sourceCheckProvider, bool) {
	runner = strings.TrimSpace(runner)
	for i := range sourceCheckProviderRegistry {
		if sourceCheckProviderRegistry[i].Runner == runner {
			return &sourceCheckProviderRegistry[i], true
		}
	}
	return nil, false
}

// syntaxCheckExtensions returns the file extensions (with leading
// dot, lowercase) whose source we know how to parse with the
// runner's pre-project source checker. Empty result = no fallback for this
// runner.
func syntaxCheckExtensions(runner string) []string {
	provider, ok := sourceCheckProviderForRunner(runner)
	if !ok {
		return nil
	}
	return append([]string{}, provider.PreflightExtensions...)
}

func sourceCheckExtensionsForNoTestWork(runner string) []string {
	provider, ok := sourceCheckProviderForRunner(runner)
	if !ok {
		return nil
	}
	if len(provider.NoTestExtensions) > 0 {
		return append([]string{}, provider.NoTestExtensions...)
	}
	return append([]string{}, provider.PreflightExtensions...)
}

func syntaxCheckBeforeProjectRunner(runner string) bool {
	provider, ok := sourceCheckProviderForRunner(runner)
	if !ok {
		return true
	}
	return provider.BeforeProjectRunner
}

// runSyntaxCheckFallback dispatches to the runner-specific source
// checker (py_compile / node --check / ruby -c / go test compile). Returns
// (report, output, ok) — ok=false means this runner has no syntax-
// check fallback (the caller emits synthetic Passed).
func runSyntaxCheckFallback(ctx *types.BusContext, label, runnerRoot, runner string, files []string) (*types.ChangeReport, string, bool) {
	provider, ok := sourceCheckProviderForRunner(runner)
	if !ok || provider.Run == nil {
		return nil, "", false
	}
	report, output := provider.Run(ctx, label, runnerRoot, files)
	return report, output, true
}

// Source checks share the caller's execution lifetime, without changing their
// parser arguments, environment, or existing timeout/resource policy. Cleanup
// and worktree audit remain separate from this new-process boundary.
func runSourceCheckCommand(ctx *types.BusContext, dir string, env []string, binary string, args ...string) ([]byte, error) {
	output, err, _ := executeSourceCheckCommand(ctx, dir, env, binary, args...)
	return output, err
}

// Retain earlier completed observations, but do not parse an interrupted
// command's partial output into a new source error or compile-success witness.
func interruptedSourceCheckReport(ctx *types.BusContext, completed ...*types.ChangeReport) *types.ChangeReport {
	if err := ctx.Context().Err(); err != nil {
		report := mergeChangeReports(completed)
		markVerificationInterrupted(err, report)
		report.EnsureVerificationStatus()
		return report
	}
	return nil
}

func sourceCheckCompletedFailures(failures []types.TestResult) *types.ChangeReport {
	return &types.ChangeReport{TestResults: failures, BuildFailed: len(failures) > 0}
}

func runSyntaxPreflightForPlan(ctx *types.BusContext, label, runnerRoot, runner string, done map[string]bool) (*types.ChangeReport, string, bool) {
	exts := syntaxCheckExtensions(runner)
	if len(exts) == 0 {
		return nil, "", false
	}
	files := planFilesByExt(ctx, runnerRoot, exts)
	if len(files) == 0 {
		return nil, "", false
	}
	key := runner + "\x00" + runnerRoot + "\x00" + strings.Join(files, "\x00")
	if done != nil {
		if done[key] {
			return nil, "", false
		}
		done[key] = true
	}
	report, output, ok := runSyntaxCheckFallback(ctx, label, runnerRoot, runner, files)
	if !ok {
		return nil, "", false
	}
	output = strings.Replace(output,
		"fallback (no test infrastructure detected; runner not invoked)",
		"syntax preflight (before project test runner)",
		1)
	if report != nil && !report.Passed && report.BuildFailed && ctx.Context().Err() == nil {
		lang := ""
		if ctx != nil {
			lang = ctx.Language
		}
		if isZh(lang) {
			report.FailureSummary = fmt.Sprintf("%s 语法预检在 %d 个 plan 文件中发现 %d 处语法/解析错误 —— 项目测试尚未运行;请先修复列出的源文件。",
				runner, len(files), len(report.TestResults))
		} else {
			report.FailureSummary = fmt.Sprintf("%s syntax preflight found %d syntax/parse error(s) across %d plan file(s) before project tests were run; fix the listed source files first.",
				runner, len(report.TestResults), len(files))
		}
	}
	return report, output, true
}

// runNodeCheckFallback runs bounded source checks for plan-touched Node
// sources when the repo has no Jest/Vitest-style test work. JavaScript uses
// `node --check`; TypeScript uses `tsc --noEmit --pretty false` when available.
func runNodeCheckFallback(ctx *types.BusContext, label, runnerRoot string, files []string) (result *types.ChangeReport, text string) {
	var commands []types.ExecutedCommand
	defer attachSourceCheckCommands(&result, &commands)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		return report, ""
	}
	lang := ""
	if ctx != nil {
		lang = ctx.Language
	}
	var (
		failures         []types.TestResult
		warningSummaries []string
		output           strings.Builder
	)
	output.WriteString(fmt.Sprintf("[run_tests: %s] node source-check fallback (no node test infrastructure detected; runner not invoked)\n", label))

	jsFiles, tsFiles := splitNodeSourceCheckFiles(files)
	if len(jsFiles) > 0 {
		if _, err := exec.LookPath("node"); err != nil {
			if isZh(lang) {
				warningSummaries = append(warningSummaries, "JS 语法检查未执行：没有找到 Node.js，当前也没有可运行的 JS 测试。相关文件尚未验证；请先安装 Node.js。")
			} else {
				warningSummaries = append(warningSummaries, "node --check fallback skipped: node binary not on PATH; no node test infrastructure either. These JS files remain unverified; install Node.js to check them.")
			}
			output.WriteString(fmt.Sprintf("  skip  node --check: node binary not on PATH (%d JS file(s))\n", len(jsFiles)))
		} else {
			for _, f := range jsFiles {
				out, err := runRecordedSourceCheckCommand(&commands, ctx, runnerRoot, nil, []string{f}, "node", "--check", f)
				if report := interruptedSourceCheckReport(ctx, sourceCheckCompletedFailures(failures)); report != nil {
					output.Write(out)
					return report, output.String()
				}
				rel, relErr := filepath.Rel(runnerRoot, f)
				if relErr != nil {
					rel = f
				}
				if err == nil {
					output.WriteString(fmt.Sprintf("  ok    %s\n", rel))
					continue
				}
				detail := strings.TrimSpace(string(out))
				failures = append(failures, types.TestResult{
					Kind:          types.TestResultKindBuildError,
					Suite:         "node_check",
					AssertionID:   rel,
					Passed:        false,
					FailureDetail: detail,
					BuildErrors:   parseBuildErrors(detail),
				})
				output.WriteString(fmt.Sprintf("  FAIL  %s: %v\n%s\n", rel, err,
					truncateForLog(string(out), 300)))
			}
		}
	}

	if len(tsFiles) > 0 {
		tsReport, tsOutput := runTypeScriptCompileFallback(ctx, label, runnerRoot, tsFiles)
		if tsReport != nil {
			commands = append(commands, tsReport.ExecutedCommands...)
		}
		output.WriteString(tsOutput)
		if tsReport != nil && !tsReport.Passed {
			failures = append(failures, tsReport.TestResults...)
		} else if tsReport != nil && strings.TrimSpace(tsReport.FailureSummary) != "" {
			warningSummaries = append(warningSummaries, tsReport.FailureSummary)
		}
	}
	if report := interruptedSourceCheckReport(ctx, sourceCheckCompletedFailures(failures)); report != nil {
		return report, output.String()
	}

	if len(failures) == 0 {
		return &types.ChangeReport{
			Passed:         true,
			NoTestsRunners: []string{"node"},
			FailureSummary: strings.Join(dedupStrings(warningSummaries), " | "),
		}, output.String()
	}
	var summary string
	if isZh(lang) {
		summary = fmt.Sprintf("node source-check 兜底在 %d 个 plan 文件中发现 %d 处语法/编译错误;由于仓内无 node 测试基础设施,本次未跑 jest/vitest。",
			len(files), len(failures))
	} else {
		summary = fmt.Sprintf("node source-check fallback found %d syntax/compile error(s) across %d plan file(s); jest/vitest was not run because no node test infrastructure exists in the repo.",
			len(failures), len(files))
	}
	reason := "node_syntax_check_failed"
	for _, failure := range failures {
		if failure.Suite == "typescript_compile_check" {
			reason = "typescript_compile_check_failed"
			break
		}
	}
	return &types.ChangeReport{
		Passed:            false,
		BuildFailed:       true,
		FailureSummary:    summary,
		FailureKind:       types.FailureKindBuildFailure,
		FailureReasonCode: reason,
		TestResults:       failures,
	}, output.String()
}

func splitNodeSourceCheckFiles(files []string) (jsFiles, tsFiles []string) {
	jsExts := stringSliceSet(nodeJavaScriptExtensions())
	tsExts := stringSliceSet(nodeTypeScriptExtensions())
	for _, file := range files {
		ext := strings.ToLower(filepath.Ext(file))
		if jsExts[ext] {
			jsFiles = append(jsFiles, file)
			continue
		}
		if tsExts[ext] {
			tsFiles = append(tsFiles, file)
		}
	}
	return jsFiles, tsFiles
}

func runTypeScriptCompileFallback(ctx *types.BusContext, label, runnerRoot string, files []string) (result *types.ChangeReport, text string) {
	var commands []types.ExecutedCommand
	defer attachSourceCheckCommands(&result, &commands)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		return report, ""
	}
	lang := ""
	if ctx != nil {
		lang = ctx.Language
	}
	var output strings.Builder
	output.WriteString(fmt.Sprintf("[run_tests: %s] tsc --noEmit fallback (no node test infrastructure detected; runner not invoked)\n", label))
	tsc, ok := resolveTypeScriptCompiler(runnerRoot)
	if !ok {
		var skipSummary string
		if isZh(lang) {
			skipSummary = "TypeScript 编译检查未执行：项目及系统中都没有找到 tsc，当前也没有可运行的 Node 测试；相关文件尚未验证。"
		} else {
			skipSummary = "TypeScript compile fallback skipped: no repo-local node_modules/.bin/tsc or tsc on PATH; no node test infrastructure either. These TypeScript files remain unverified."
		}
		output.WriteString(fmt.Sprintf("  skip  tsc --noEmit: compiler not found (%d TypeScript file(s))\n", len(files)))
		return &types.ChangeReport{
			Passed:         true,
			NoTestsRunners: []string{"node"},
			FailureSummary: skipSummary,
		}, output.String()
	}
	args := []string{"--noEmit", "--pretty", "false"}
	var exactFiles []string
	if !runTestsFileExists(filepath.Join(runnerRoot, "tsconfig.json")) {
		args = append(args, files...)
		exactFiles = files
	}
	out, err := runRecordedSourceCheckCommand(&commands, ctx, runnerRoot, nil, exactFiles, tsc, args...)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		output.Write(out)
		return report, output.String()
	}
	detail := strings.TrimSpace(string(out))
	if err == nil {
		output.WriteString("  ok    TypeScript compile check\n")
		return &types.ChangeReport{
			Passed:         true,
			NoTestsRunners: []string{"node"},
		}, output.String()
	}
	if detail == "" {
		detail = err.Error()
	}
	buildErrs := parseBuildErrors(detail)
	output.WriteString(fmt.Sprintf("  FAIL  TypeScript compile check: %v\n%s\n", err,
		truncateForLog(detail, 500)))
	summary := renderBuildFailureSummary("TypeScript", buildErrs, strings.SplitN(detail, "\n", 2)[0])
	return &types.ChangeReport{
		Passed:            false,
		BuildFailed:       true,
		FailureKind:       types.FailureKindBuildFailure,
		FailureReasonCode: "typescript_compile_check_failed",
		FailureSummary:    summary,
		TestResults: []types.TestResult{{
			Kind:          types.TestResultKindBuildError,
			Suite:         "typescript_compile_check",
			AssertionID:   firstBuildErrorAssertionID(buildErrs),
			Passed:        false,
			FailureDetail: detail,
			BuildErrors:   buildErrs,
		}},
	}, output.String()
}

func resolveTypeScriptCompiler(root string) (string, bool) {
	for _, rel := range []string{
		filepath.Join("node_modules", ".bin", "tsc"),
		filepath.Join("node_modules", ".bin", "tsc.cmd"),
	} {
		candidate := filepath.Join(root, rel)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	if path, err := exec.LookPath("tsc"); err == nil {
		return path, true
	}
	return "", false
}

func runTestsFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func stringSliceSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

// runRubyCheckFallback runs `ruby -wc <file>` per .rb file. Same
// rationale as runNodeCheckFallback: when no rspec/minitest layout
// exists but the plan added .rb sources, the meaningful
// verification is "does this Ruby parse" — that's what -c does.
func runRubyCheckFallback(ctx *types.BusContext, label, runnerRoot string, files []string) (result *types.ChangeReport, text string) {
	var commands []types.ExecutedCommand
	defer attachSourceCheckCommands(&result, &commands)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		return report, ""
	}
	lang := ""
	if ctx != nil {
		lang = ctx.Language
	}
	bin := "ruby"
	if _, err := exec.LookPath(bin); err != nil {
		var skipSummary string
		if isZh(lang) {
			skipSummary = "Ruby 语法检查未执行：没有找到 Ruby，当前也没有可运行的 Ruby 测试；相关文件尚未验证，请先安装 Ruby。"
		} else {
			skipSummary = "ruby -c fallback skipped: ruby binary not on PATH; no ruby test infrastructure either. These Ruby files remain unverified; install Ruby to check them."
		}
		return &types.ChangeReport{
				Passed:         true,
				NoTestsRunners: []string{"ruby"},
				FailureSummary: skipSummary,
			},
			fmt.Sprintf("[run_tests: %s] ruby -c fallback skipped: ruby binary not on PATH\n", label)
	}
	var (
		failures []types.TestResult
		output   strings.Builder
	)
	output.WriteString(fmt.Sprintf("[run_tests: %s] ruby -wc fallback (no ruby test infrastructure detected; runner not invoked)\n", label))
	for _, f := range files {
		out, err := runRecordedSourceCheckCommand(&commands, ctx, runnerRoot, nil, []string{f}, bin, "-wc", f)
		if report := interruptedSourceCheckReport(ctx, sourceCheckCompletedFailures(failures)); report != nil {
			output.Write(out)
			return report, output.String()
		}
		rel, relErr := filepath.Rel(runnerRoot, f)
		if relErr != nil {
			rel = f
		}
		if err == nil {
			output.WriteString(fmt.Sprintf("  ok    %s\n", rel))
			continue
		}
		detail := strings.TrimSpace(string(out))
		failures = append(failures, types.TestResult{
			Kind:          types.TestResultKindBuildError,
			Suite:         "ruby_check",
			AssertionID:   rel,
			Passed:        false,
			FailureDetail: detail,
			BuildErrors:   parseBuildErrors(detail),
		})
		output.WriteString(fmt.Sprintf("  FAIL  %s: %v\n%s\n", rel, err,
			truncateForLog(string(out), 300)))
	}
	if len(failures) == 0 {
		return &types.ChangeReport{
			Passed:         true,
			NoTestsRunners: []string{"ruby"},
		}, output.String()
	}
	var summary string
	if isZh(lang) {
		summary = fmt.Sprintf("ruby -wc 兜底在 %d 个 plan 文件中发现 %d 处语法错误;由于仓内无 ruby 测试基础设施,本次未跑 rspec/minitest。",
			len(files), len(failures))
	} else {
		summary = fmt.Sprintf("ruby -wc fallback found %d syntax error(s) across %d plan file(s); rspec/minitest was not run because no ruby test infrastructure exists in the repo.",
			len(failures), len(files))
	}
	return &types.ChangeReport{
		Passed:            false,
		BuildFailed:       true,
		FailureSummary:    summary,
		FailureKind:       types.FailureKindBuildFailure,
		FailureReasonCode: "ruby_syntax_check_failed",
		TestResults:       failures,
	}, output.String()
}

// runGoCompileFallback runs `go test -json` in the package directories touched
// by plan .go files when no *_test.go work exists. Go's test harness still
// compiles packages in this case, so this is the smallest reliable proof that
// a no-test Go change builds.
func runGoCompileFallback(ctx *types.BusContext, label, runnerRoot string, files []string) (result *types.ChangeReport, text string) {
	var commands []types.ExecutedCommand
	defer attachSourceCheckCommands(&result, &commands)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		return report, ""
	}
	lang := ""
	if ctx != nil {
		lang = ctx.Language
	}
	if _, err := exec.LookPath("go"); err != nil {
		var skipSummary string
		if isZh(lang) {
			skipSummary = "Go 编译检查未执行：没有找到 Go，当前也没有 Go 测试文件；相关源码尚未验证，请先安装 Go。"
		} else {
			skipSummary = "go test compile fallback skipped: go binary not on PATH; no Go test files either. These Go files remain unverified; install Go to check them."
		}
		return &types.ChangeReport{
				Passed:         true,
				NoTestsRunners: []string{"go"},
				FailureSummary: skipSummary,
			},
			fmt.Sprintf("[run_tests: %s] go test compile fallback skipped: go binary not on PATH\n", label)
	}
	dirs := goCompilePackageDirs(runnerRoot, files)
	var output strings.Builder
	output.WriteString(fmt.Sprintf("[run_tests: %s] go test compile fallback (no Go test files detected)\n", label))
	if len(dirs) == 0 {
		return &types.ChangeReport{
			Passed:         true,
			NoTestsRunners: []string{"go"},
		}, output.String()
	}
	reports := make([]*types.ChangeReport, 0, len(dirs))
	for _, dir := range dirs {
		rel, relErr := filepath.Rel(runnerRoot, dir)
		if relErr != nil || rel == "" {
			rel = dir
		}
		rel = filepath.ToSlash(rel)
		out, err := runRecordedSourceCheckCommand(&commands, ctx, dir, nil, nil, "go", "test", "-json")
		if report := interruptedSourceCheckReport(ctx, reports...); report != nil {
			output.Write(out)
			return report, output.String()
		}
		text := string(out)
		report, parseErr := parseGoTestJSONLines(text)
		if parseErr != nil {
			report = makeBuildFailureReport("Go", text)
		}
		if err != nil && (report == nil || report.Passed) {
			report = makeBuildFailureReport("Go", text)
		}
		if report == nil {
			report = &types.ChangeReport{Passed: true, NoTestsRunners: []string{"go"}}
		}
		reports = append(reports, report)
		if report.Passed {
			output.WriteString(fmt.Sprintf("  ok    %s\n", rel))
			continue
		}
		output.WriteString(fmt.Sprintf("  FAIL  %s: %v\n%s\n", rel, err,
			truncateForLog(text, 500)))
	}
	merged := mergeChangeReports(reports)
	if merged == nil {
		merged = &types.ChangeReport{Passed: true, NoTestsRunners: []string{"go"}}
	}
	if merged.Passed {
		merged.NoTestsRunners = dedupStrings(append(merged.NoTestsRunners, "go"))
		return merged, output.String()
	}
	if merged.BuildFailed {
		merged.FailureKind = types.FailureKindBuildFailure
		if strings.TrimSpace(merged.FailureReasonCode) == "" {
			merged.FailureReasonCode = "go_compile_check_failed"
		}
	}
	if strings.TrimSpace(merged.FailureSummary) == "" {
		if isZh(lang) {
			merged.FailureSummary = fmt.Sprintf("go test 编译兜底在 %d 个 plan package 中发现编译错误;由于仓内无 Go 测试文件,本次只做编译验证。", len(dirs))
		} else {
			merged.FailureSummary = fmt.Sprintf("go test compile fallback found compile error(s) across %d plan package(s); no Go test files were present, so only package compilation was verified.", len(dirs))
		}
	}
	return merged, output.String()
}

func runJavaCompileFallback(ctx *types.BusContext, label, runnerRoot string, files []string) (result *types.ChangeReport, text string) {
	var commands []types.ExecutedCommand
	defer attachSourceCheckCommands(&result, &commands)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		return report, ""
	}
	lang := ""
	if ctx != nil {
		lang = ctx.Language
	}
	javaFiles, kotlinFiles := splitJavaSourceCheckFiles(files)
	var reports []*types.ChangeReport
	var output strings.Builder
	output.WriteString(fmt.Sprintf("[run_tests: %s] java source-compile fallback (no Java/Kotlin test files detected; runner not invoked)\n", label))
	if len(javaFiles) > 0 {
		report, section := runJavaProjectCompileFallback(ctx, label, runnerRoot, javaFiles)
		if report != nil {
			commands = append(commands, report.ExecutedCommands...)
		}
		reports = append(reports, report)
		output.WriteString(section)
	}
	if report := interruptedSourceCheckReport(ctx, reports...); report != nil {
		return report, output.String()
	}
	if len(kotlinFiles) > 0 {
		report, section := runKotlinFileCompileFallback(ctx, label, runnerRoot, kotlinFiles)
		if report != nil {
			commands = append(commands, report.ExecutedCommands...)
		}
		reports = append(reports, report)
		output.WriteString(section)
	}
	if report := interruptedSourceCheckReport(ctx, reports...); report != nil {
		return report, output.String()
	}
	if len(reports) == 0 {
		return &types.ChangeReport{Passed: true, NoTestsRunners: []string{"java"}}, output.String()
	}
	merged := mergeChangeReports(reports)
	if merged == nil {
		merged = &types.ChangeReport{Passed: true, NoTestsRunners: []string{"java"}}
	}
	if merged.Passed {
		merged.NoTestsRunners = dedupStrings(append(merged.NoTestsRunners, "java"))
		return merged, output.String()
	}
	if strings.TrimSpace(merged.FailureSummary) == "" {
		if isZh(lang) {
			merged.FailureSummary = "Java/Kotlin 编译兜底发现可归因的 build error;由于仓内无 Java/Kotlin 测试文件,本次只做编译验证。"
		} else {
			merged.FailureSummary = "Java/Kotlin compile fallback found attributable build error(s); no Java/Kotlin test files were present, so only source compilation was verified."
		}
	}
	return merged, output.String()
}

func splitJavaSourceCheckFiles(files []string) (javaFiles, kotlinFiles []string) {
	for _, file := range files {
		switch strings.ToLower(filepath.Ext(file)) {
		case ".java":
			javaFiles = append(javaFiles, file)
		case ".kt":
			kotlinFiles = append(kotlinFiles, file)
		}
	}
	return javaFiles, kotlinFiles
}

func runJavaProjectCompileFallback(ctx *types.BusContext, label, runnerRoot string, files []string) (result *types.ChangeReport, text string) {
	var commands []types.ExecutedCommand
	defer attachSourceCheckCommands(&result, &commands)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		return report, ""
	}
	lang := ""
	if ctx != nil {
		lang = ctx.Language
	}
	var output strings.Builder
	spec, unavailable := javaCompileCommandSpec(runnerRoot)
	output.WriteString(fmt.Sprintf("[run_tests: %s] Java compile fallback on %d plan file(s)\n", label, len(files)))
	if unavailable != "" || spec.Name == "" {
		summary := sourceCompileUnavailableSummary(lang, "Java", unavailableOrDefault(unavailable, "no Maven/Gradle manifest detected"))
		output.WriteString("  skip  Java compile fallback: " + unavailableOrDefault(unavailable, "no Maven/Gradle manifest detected") + "\n")
		return sourceCompileWarningReport("java", summary), output.String()
	}
	out, err := runRecordedSourceCheckCommand(&commands, ctx, runnerRoot, nil, nil, spec.Name, spec.Args...)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		output.Write(out)
		return report, output.String()
	}
	detail := strings.TrimSpace(string(out))
	if err == nil {
		output.WriteString("  ok    " + spec.Label + "\n")
		return &types.ChangeReport{Passed: true, NoTestsRunners: []string{"java"}}, output.String()
	}
	if detail == "" {
		detail = err.Error()
	}
	buildErrs := parseBuildErrors(detail)
	output.WriteString(fmt.Sprintf("  FAIL  %s: %v\n%s\n", spec.Label, err, truncateForLog(detail, 500)))
	if len(buildErrs) == 0 {
		return sourceCompileExecutionUnavailableReport("java", detail), output.String()
	}
	return sourceCompileFailureReport("Java", "java_compile_check", "java_compile_check_failed", detail, buildErrs), output.String()
}

func runKotlinFileCompileFallback(ctx *types.BusContext, label, runnerRoot string, files []string) (result *types.ChangeReport, text string) {
	var commands []types.ExecutedCommand
	var unavailable []*types.ChangeReport
	defer attachSourceCheckCommands(&result, &commands)
	defer func() {
		if len(unavailable) > 0 {
			result = mergeChangeReports(append(unavailable, result))
		}
	}()
	if report := interruptedSourceCheckReport(ctx); report != nil {
		return report, ""
	}
	lang := ""
	if ctx != nil {
		lang = ctx.Language
	}
	var output strings.Builder
	output.WriteString(fmt.Sprintf("[run_tests: %s] Kotlin kotlinc fallback on %d plan file(s)\n", label, len(files)))
	if _, err := exec.LookPath("kotlinc"); err != nil {
		summary := sourceCompileUnavailableSummary(lang, "Kotlin", "kotlinc not in PATH")
		output.WriteString("  skip  kotlinc: binary not on PATH\n")
		return sourceCompileWarningReport("java", summary), output.String()
	}
	outDir, err := os.MkdirTemp("", "codrax-kotlinc-*")
	if err != nil {
		summary := sourceCompileUnavailableSummary(lang, "Kotlin", "temporary output directory could not be created")
		output.WriteString("  skip  kotlinc: " + err.Error() + "\n")
		return sourceCompileWarningReport("java", summary), output.String()
	}
	defer os.RemoveAll(outDir)
	var failures []types.TestResult
	for _, file := range files {
		out, err := runRecordedSourceCheckCommand(&commands, ctx, runnerRoot, nil, []string{file}, "kotlinc", "-d", outDir, "-nowarn", file)
		if report := interruptedSourceCheckReport(ctx, sourceCheckCompletedFailures(failures)); report != nil {
			output.Write(out)
			return report, output.String()
		}
		rel, relErr := filepath.Rel(runnerRoot, file)
		if relErr != nil {
			rel = file
		}
		detail := strings.TrimSpace(string(out))
		if err == nil {
			output.WriteString(fmt.Sprintf("  ok    %s\n", filepath.ToSlash(rel)))
			continue
		}
		if detail == "" {
			detail = err.Error()
		}
		buildErrs := parseBuildErrors(detail)
		output.WriteString(fmt.Sprintf("  FAIL  %s: %v\n%s\n", filepath.ToSlash(rel), err, truncateForLog(detail, 500)))
		if len(buildErrs) == 0 {
			unavailable = append(unavailable, sourceCompileExecutionUnavailableReport("java", detail))
			continue
		}
		failures = append(failures, types.TestResult{
			Kind:          types.TestResultKindBuildError,
			Suite:         "kotlin_compile_check",
			AssertionID:   firstBuildErrorAssertionID(buildErrs),
			Passed:        false,
			FailureDetail: detail,
			BuildErrors:   buildErrs,
		})
	}
	if len(failures) == 0 {
		return &types.ChangeReport{Passed: true, NoTestsRunners: []string{"java"}}, output.String()
	}
	return &types.ChangeReport{
		Passed:            false,
		BuildFailed:       true,
		FailureKind:       types.FailureKindBuildFailure,
		FailureReasonCode: "kotlin_compile_check_failed",
		FailureSummary:    renderBuildFailureSummary("Kotlin", failures[0].BuildErrors, strings.SplitN(failures[0].FailureDetail, "\n", 2)[0]),
		TestResults:       failures,
	}, output.String()
}

func runSwiftCompileFallback(ctx *types.BusContext, label, runnerRoot string, files []string) (result *types.ChangeReport, text string) {
	var commands []types.ExecutedCommand
	defer attachSourceCheckCommands(&result, &commands)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		return report, ""
	}
	lang := ""
	if ctx != nil {
		lang = ctx.Language
	}
	var output strings.Builder
	output.WriteString(fmt.Sprintf("[run_tests: %s] swift build fallback (no Swift test files detected; runner not invoked)\n", label))
	if !runTestsFileExists(filepath.Join(runnerRoot, "Package.swift")) {
		summary := sourceCompileUnavailableSummary(lang, "Swift", "Package.swift not detected")
		output.WriteString("  skip  swift build: Package.swift not detected\n")
		return sourceCompileWarningReport("swift", summary), output.String()
	}
	if _, err := exec.LookPath("swift"); err != nil {
		summary := sourceCompileUnavailableSummary(lang, "Swift", "swift binary not in PATH")
		output.WriteString("  skip  swift build: binary not on PATH\n")
		return sourceCompileWarningReport("swift", summary), output.String()
	}
	out, err := runRecordedSourceCheckCommand(&commands, ctx, runnerRoot, nil, nil, "swift", "build")
	if report := interruptedSourceCheckReport(ctx); report != nil {
		output.Write(out)
		return report, output.String()
	}
	detail := strings.TrimSpace(string(out))
	if err == nil {
		output.WriteString("  ok    swift package build (exact checked input paths unavailable)\n")
		return &types.ChangeReport{Passed: true, NoTestsRunners: []string{"swift"}}, output.String()
	}
	if detail == "" {
		detail = err.Error()
	}
	buildErrs := parseBuildErrors(detail)
	output.WriteString(fmt.Sprintf("  FAIL  swift build: %v\n%s\n", err, truncateForLog(detail, 500)))
	if len(buildErrs) == 0 {
		return sourceCompileExecutionUnavailableReport("swift", detail), output.String()
	}
	return sourceCompileFailureReport("Swift", "swift_compile_check", "swift_compile_check_failed", detail, buildErrs), output.String()
}

func sourceCompileWarningReport(runner, summary string) *types.ChangeReport {
	return &types.ChangeReport{
		Passed:         true,
		NoTestsRunners: []string{runner},
		FailureSummary: summary,
	}
}

func sourceCompileUnavailableSummary(lang, name, reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "tooling unavailable"
	}
	if isZh(lang) {
		return fmt.Sprintf("%s 编译检查不可用：%s；当前也无对应测试文件，相关源码尚未验证。", name, reason)
	}
	return fmt.Sprintf("%s compile fallback unavailable: %s; no matching test files exist either. The source remains unverified.", name, reason)
}

func unavailableOrDefault(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func sourceCompileFailureReport(langName, suite, reason, detail string, buildErrs []types.BuildError) *types.ChangeReport {
	return &types.ChangeReport{
		Passed:            false,
		BuildFailed:       true,
		FailureKind:       types.FailureKindBuildFailure,
		FailureReasonCode: reason,
		FailureSummary:    renderBuildFailureSummary(langName, buildErrs, strings.SplitN(detail, "\n", 2)[0]),
		TestResults: []types.TestResult{{
			Kind:          types.TestResultKindBuildError,
			Suite:         suite,
			AssertionID:   firstBuildErrorAssertionID(buildErrs),
			Passed:        false,
			FailureDetail: detail,
			BuildErrors:   buildErrs,
		}},
	}
}

func goCompilePackageDirs(runnerRoot string, files []string) []string {
	rootAbs, err := filepath.Abs(runnerRoot)
	if err != nil {
		rootAbs = runnerRoot
	}
	seen := map[string]bool{}
	var dirs []string
	for _, file := range files {
		if strings.TrimSpace(file) == "" {
			continue
		}
		abs := file
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(rootAbs, file)
		}
		abs = filepath.Clean(abs)
		if rel, err := filepath.Rel(rootAbs, abs); err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		base := filepath.Base(abs)
		if strings.HasSuffix(base, "_test.go") {
			continue
		}
		dir := filepath.Dir(abs)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	return dirs
}

// runPyCompileFallback runs `python3 -m py_compile <file>` for each
// supplied python file under the worktree, then synthesises a
// ChangeReport reflecting compile success/failure. Used when the
// plan creates a bare python script in a repo with no test
// infrastructure — pytest would fail (no tests + maybe not even
// installed) but py_compile is the syntax-level "did this code parse"
// check that maps onto the operator's actual intent.
//
// Returns (report, output-text) where output-text is the human-
// readable section appended to combinedOutputs. The interpreter is
// resolved via pythonInterpreter so the venv probe + Fix A interleaved
// order applies here too — the operator's main-repo .venv with pytest
// installed will also have py_compile (every venv does).
func runPyCompileFallback(ctx *types.BusContext, label, runnerRoot string, pyFiles []string) (result *types.ChangeReport, text string) {
	var commands []types.ExecutedCommand
	defer attachSourceCheckCommands(&result, &commands)
	if report := interruptedSourceCheckReport(ctx); report != nil {
		return report, ""
	}
	mainRoot := ""
	lang := ""
	if ctx != nil {
		mainRoot = ctx.MainRepoRoot
		lang = ctx.Language
	}
	interp, asModule := pythonInterpreter(runnerRoot, mainRoot)
	exePath := interp
	fixedArgs := []string(nil)
	if asModule && interp != "" && interp != "python3" && interp != "python" {
		// Project venv path (or another concrete interpreter path) already
		// won the pythonInterpreter probe; keep it so py_compile runs in the
		// same environment as the repo's tests would.
		exePath = interp
	} else if runner, ok := resolvePythonDryBuildRunnerWithContext(ctx.Context()); ok {
		// Reuse the dry-build probe so Windows PATH shims like
		// WindowsApps/python3 don't get mistaken for a usable interpreter.
		exePath = runner.ExePath
		fixedArgs = append([]string{}, runner.FixedArgs...)
	} else {
		// Bare `pytest` resolution as the python-interpreter implies the
		// host has no python3/python at all. py_compile cannot run on
		// pytest. Fall back to literal python3 and let it fail loudly if
		// it's also missing — the operator needs the env fix either way.
		if strings.TrimSpace(exePath) == "" || exePath == "pytest" {
			exePath = "python3"
		}
	}
	var (
		failures []types.TestResult
		output   strings.Builder
	)
	output.WriteString(fmt.Sprintf("[run_tests: %s] py_compile fallback (no test infrastructure detected; runner not invoked)\n",
		label))
	for _, f := range pyFiles {
		args := append(append([]string{}, fixedArgs...), "-m", "py_compile", f)
		out, err := runRecordedSourceCheckCommand(&commands, ctx, runnerRoot, pythonPreflightEnv(), []string{f}, exePath, args...)
		if report := interruptedSourceCheckReport(ctx, sourceCheckCompletedFailures(failures)); report != nil {
			output.Write(out)
			return report, output.String()
		}
		rel, relErr := filepath.Rel(runnerRoot, f)
		if relErr != nil {
			rel = f
		}
		if err == nil {
			staticDetail, staticOK := runPythonStaticNameCheck(ctx, exePath, fixedArgs, runnerRoot, f)
			if report := interruptedSourceCheckReport(ctx, sourceCheckCompletedFailures(failures)); report != nil {
				output.WriteString(staticDetail)
				return report, output.String()
			}
			if staticOK {
				output.WriteString(fmt.Sprintf("  ok    %s\n", rel))
				continue
			}
			failures = append(failures, types.TestResult{
				Kind:          types.TestResultKindBuildError,
				Suite:         "python_static_name_check",
				AssertionID:   rel,
				Passed:        false,
				FailureDetail: staticDetail,
				BuildErrors:   pythonStaticNameBuildErrors(rel, staticDetail),
			})
			output.WriteString(fmt.Sprintf("  FAIL  %s: python static name check\n%s\n", rel,
				truncateForLog(staticDetail, 300)))
			continue
		}
		failureDetail := strings.TrimSpace(string(out))
		if failureDetail == "" {
			failureDetail = err.Error()
		}
		failures = append(failures, types.TestResult{
			Kind:          types.TestResultKindBuildError,
			Suite:         "py_compile",
			AssertionID:   rel,
			Passed:        false,
			FailureDetail: failureDetail,
		})
		logText := strings.TrimSpace(string(out))
		if logText == "" {
			logText = failureDetail
		}
		output.WriteString(fmt.Sprintf("  FAIL  %s: %v\n%s\n", rel, err,
			truncateForLog(logText, 300)))
	}
	if len(failures) == 0 {
		return &types.ChangeReport{
			Passed:         true,
			NoTestsRunners: []string{"python"},
		}, output.String()
	}
	var summary string
	if isZh(lang) {
		summary = fmt.Sprintf("py_compile 兜底在 %d 个 plan 文件中发现 %d 处语法/导入错误 —— 请修复列出的 Python 文件;由于仓内无 pytest 基础设施,本次未跑 pytest。",
			len(pyFiles), len(failures))
	} else {
		summary = fmt.Sprintf("py_compile fallback found %d syntax/import error(s) across %d plan file(s) — fix the listed Python files; pytest was not run because no test infrastructure exists in the repo.",
			len(failures), len(pyFiles))
	}
	return &types.ChangeReport{
		Passed:            false,
		BuildFailed:       true,
		FailureSummary:    summary,
		FailureKind:       types.FailureKindBuildFailure,
		FailureReasonCode: pythonStaticNameFailureReason(failures),
		TestResults:       failures,
	}, output.String()
}

func pythonStaticNameFailureReason(failures []types.TestResult) string {
	for _, failure := range failures {
		if failure.Suite == "python_static_name_check" {
			return "python_static_undefined_name"
		}
	}
	return ""
}

const pythonStaticNameCheckScript = `
import ast
import builtins
import json
import pathlib
import symtable
import sys

path = pathlib.Path(sys.argv[1])
source = path.read_text(encoding="utf-8")
table = symtable.symtable(source, str(path), "exec")
builtin_names = set(dir(builtins))
name_positions = {}
try:
    tree = ast.parse(source, filename=str(path))
except SyntaxError:
    tree = None

if tree is not None:
    class LoadVisitor(ast.NodeVisitor):
        def visit_Name(self, node):
            if isinstance(node.ctx, ast.Load):
                name_positions.setdefault(node.id, []).append((int(getattr(node, "lineno", 0) or 0), int(getattr(node, "col_offset", 0) or 0) + 1))
            self.generic_visit(node)
    LoadVisitor().visit(tree)

def first_position(name):
    positions = sorted(p for p in name_positions.get(name, []) if p[0] > 0)
    if not positions:
        return (0, 0)
    return positions[0]

def defs_for(tbl):
    out = set()
    for sym in tbl.get_symbols():
        if sym.is_assigned() or sym.is_imported() or sym.is_parameter() or sym.is_namespace():
            out.add(sym.get_name())
    return out

# Preflight checks a file-backed module. Its loader sets __file__ in module
# globals; the -c interpreter running this checker has no such builtin.
module_defs = defs_for(table) | {"__file__"}
issues = []

def walk(tbl, visible, qualname):
    local_defs = defs_for(tbl)
    current_visible = set(visible) | local_defs
    for sym in tbl.get_symbols():
        name = sym.get_name()
        if not sym.is_referenced():
            continue
        if name in builtin_names or name in local_defs:
            continue
        if sym.is_free() or sym.is_nonlocal():
            continue
        if sym.is_global():
            if name in module_defs or name in builtin_names:
                continue
            line, column = first_position(name)
            issues.append({
                "line": line,
                "column": column,
                "scope": qualname,
                "name": name,
                "code": "undefined_global_name",
                "message": f"{qualname}: undefined global name {name!r}",
            })
            continue
        if name in current_visible:
            continue
        line, column = first_position(name)
        issues.append({
            "line": line,
            "column": column,
            "scope": qualname,
            "name": name,
            "code": "undefined_name",
            "message": f"{qualname}: undefined name {name!r}",
        })
    for child in tbl.get_children():
        walk(child, current_visible, child.get_name())

walk(table, module_defs | builtin_names, "<module>")
if issues:
    seen = set()
    for issue in sorted(issues, key=lambda item: (item.get("line", 0), item.get("column", 0), item.get("code", ""), item.get("name", ""), item.get("scope", ""))):
        key = (issue.get("line", 0), issue.get("column", 0), issue.get("code", ""), issue.get("name", ""), issue.get("scope", ""))
        if key in seen:
            continue
        seen.add(key)
        print(json.dumps(issue, sort_keys=True))
    sys.exit(1)
`

func runPythonStaticNameCheck(ctx *types.BusContext, exePath string, fixedArgs []string, runnerRoot, file string) (string, bool) {
	args := append(append([]string{}, fixedArgs...), "-c", pythonStaticNameCheckScript, file)
	out, err := runSourceCheckCommand(ctx, runnerRoot, pythonPreflightEnv(), exePath, args...)
	detail := strings.TrimSpace(string(out))
	if ctx.Context().Err() != nil {
		return detail, false
	}
	if err == nil {
		return detail, true
	}
	if detail == "" {
		detail = err.Error()
	}
	diagnostics := parsePythonStaticNameDiagnostics(detail, file)
	if len(diagnostics) == 0 || ctx == nil || ctx.Mutable == nil {
		return detail, false
	}
	rel := file
	if r, relErr := filepath.Rel(runnerRoot, file); relErr == nil {
		rel = r
	}
	newBytes, readErr := os.ReadFile(file)
	if readErr != nil {
		return detail, false
	}
	scoped := writeflow.FilterPreflightDiagnosticsToChangedLines(ctx.Mutable.ChangePlan(), rel, string(newBytes), diagnostics)
	if len(scoped) == 0 {
		logging.Info("[run_tests] python static name check ignored %d pre-existing diagnostic(s) outside changed lines for %s", len(diagnostics), rel)
		return detail, true
	}
	return renderPreflightDiagnostics(scoped), false
}

type pythonStaticNameDiagnostic struct {
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func parsePythonStaticNameDiagnostics(detail, path string) []writeflow.PreflightDiagnostic {
	var out []writeflow.PreflightDiagnostic
	for _, line := range strings.Split(detail, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var diag pythonStaticNameDiagnostic
		if err := json.Unmarshal([]byte(line), &diag); err != nil {
			return nil
		}
		out = append(out, writeflow.PreflightDiagnostic{
			Path:    path,
			Line:    diag.Line,
			Column:  diag.Column,
			Code:    diag.Code,
			Message: diag.Message,
		})
	}
	return out
}

func renderPreflightDiagnostics(diagnostics []writeflow.PreflightDiagnostic) string {
	var lines []string
	for _, diag := range diagnostics {
		payload := pythonStaticNameDiagnostic{
			Line:    diag.Line,
			Column:  diag.Column,
			Code:    diag.Code,
			Message: strings.TrimSpace(diag.Message),
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			lines = append(lines, strings.TrimSpace(diag.Message))
			continue
		}
		lines = append(lines, string(raw))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func pythonStaticNameBuildErrors(path, detail string) []types.BuildError {
	diagnostics := parsePythonStaticNameDiagnostics(detail, path)
	if len(diagnostics) == 0 {
		return nil
	}
	out := make([]types.BuildError, 0, len(diagnostics))
	for _, diag := range diagnostics {
		out = append(out, types.BuildError{
			File:    path,
			Line:    diag.Line,
			Column:  diag.Column,
			Symbol:  diag.Code,
			Message: strings.TrimSpace(diag.Message),
		})
	}
	return out
}

func pythonPreflightEnv() []string {
	env := os.Environ()
	if strings.TrimSpace(os.Getenv("PYTHONPYCACHEPREFIX")) == "" {
		env = append(env, "PYTHONPYCACHEPREFIX="+filepath.Join(os.TempDir(), "codrax-pycache"))
	}
	return env
}

// warningPassedReport synthesises a Passed=true ChangeReport that
// also carries an advisory FailureSummary noting the runner was
// missing but no test work was needed. Used by the fix-C tier path:
// runner_missing + tests_exist=false → don't fail verify, but DO
// warn the operator so they can install the runner if they intended
// to add tests later.
func warningPassedReport(runner, missingBinary, reason string, exitCode int, output, lang string) *types.ChangeReport {
	excerpt := truncateForLog(output, 200)
	var summary string
	if isZh(lang) {
		summary = fmt.Sprintf(
			"runner %q 的主二进制 %q 不在 PATH(子进程 exit=%d, 信号=%s),但工作目录无 %s 测试基础设施 —— 无测试任务可跑,verify 标记 pass-with-warning。如果后续要加测试,请安装 %s。实际输出片段: %s",
			runner, missingBinary, exitCode, reason, runner, missingBinary, excerpt)
	} else {
		summary = fmt.Sprintf(
			"runner %q's primary binary %q not on PATH (subprocess exit=%d, trigger=%s), but the working dir has no %s test infrastructure — no test work to do, verify pass-with-warning. Install %s if you plan to add tests later. Actual output excerpt: %s",
			runner, missingBinary, exitCode, reason, runner, missingBinary, excerpt)
	}
	return &types.ChangeReport{
		Passed:         true,
		NoTestsRunners: []string{runner},
		FailureSummary: summary,
	}
}

// hasNoTestSources returns true when a recursive scan of root finds
// zero files matching the runner's standard test-file discovery
// conventions. Used as a pre-flight before invoking the runner: if
// the repo has nothing to test, there is no point in launching the
// runner — and on hosts where the runner binary is missing the
// invocation would falsely fail verify with FailureKindRunnerMissing,
// which is the customer-reported scenario this gates against.
//
// Returns false (the safe default — invoke the runner) for runners
// whose discovery is too project-shape-dependent to reliably pre-check:
// rust (#[test] inline annotations), cmake (CMakeLists.txt-driven),
// meson (meson.build-driven), make (target-driven), hvigor / cjpm
// (HarmonyOS / Cangjie project conventions vary).
//
// The walk skips well-known irrelevant directories (.git, build
// caches, dependency vendors) so it stays cheap on large monorepos.
// Total cost on a clean source tree is one or two stat passes — the
// happy path bails early on the first matching file.
func hasNoTestSources(runner, root string) bool {
	matcher := testFileMatcher(runner)
	if matcher == nil {
		return false
	}
	if root == "" {
		return false
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return false
	}
	stop := errors.New("found-test-file")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path == root {
				return nil
			}
			switch name {
			case ".git", ".hg", ".svn",
				"node_modules", "vendor", "target",
				"dist", "build", "out", ".tox",
				".venv", "venv", "env", ".virtualenv",
				"__pycache__", ".pytest_cache", ".mypy_cache",
				".idea", ".vscode", ".gradle", ".mvn",
				".codrax":
				return filepath.SkipDir
			}
			return nil
		}
		if matcher(path, name) {
			return stop
		}
		return nil
	})
	if errors.Is(err, stop) {
		return false
	}
	return true
}

// testFileMatcher returns the per-runner predicate used by
// hasNoTestSources. Returning nil signals "this runner does not opt
// into pre-flight skip" — the caller falls through to invoking the
// runner. Conventions are deliberately conservative: a false-positive
// (matcher fires on a non-test file) produces a wasted runner exec;
// a false-negative (matcher misses a real test) produces an incorrect
// pre-flight pass. The latter is the worse failure mode, so the
// matchers err on the side of NOT firing.
func testFileMatcher(runner string) func(path, name string) bool {
	switch runner {
	case "go":
		return func(_, name string) bool {
			return strings.HasSuffix(name, "_test.go")
		}
	case "python":
		return func(_, name string) bool {
			if name == "conftest.py" {
				return true
			}
			if strings.HasSuffix(name, ".py") &&
				(strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py")) {
				return true
			}
			return false
		}
	case "node":
		return func(path, name string) bool {
			lower := strings.ToLower(name)
			for _, frag := range []string{".test.", ".spec."} {
				if strings.Contains(lower, frag) && (strings.HasSuffix(lower, ".js") ||
					strings.HasSuffix(lower, ".jsx") ||
					strings.HasSuffix(lower, ".ts") ||
					strings.HasSuffix(lower, ".tsx") ||
					strings.HasSuffix(lower, ".mjs") ||
					strings.HasSuffix(lower, ".cjs")) {
					return true
				}
			}
			// jest's __tests__/ directory: any JS/TS file inside
			// counts as a test by convention. Walk up the path looking
			// for the dir component.
			for _, comp := range strings.Split(filepath.ToSlash(path), "/") {
				if comp == "__tests__" {
					return strings.HasSuffix(lower, ".js") ||
						strings.HasSuffix(lower, ".jsx") ||
						strings.HasSuffix(lower, ".ts") ||
						strings.HasSuffix(lower, ".tsx") ||
						strings.HasSuffix(lower, ".mjs") ||
						strings.HasSuffix(lower, ".cjs")
				}
			}
			return false
		}
	case "ruby":
		return func(_, name string) bool {
			return strings.HasSuffix(name, "_spec.rb") || strings.HasSuffix(name, "_test.rb")
		}
	case "swift":
		return func(_, name string) bool {
			return strings.HasSuffix(name, "Tests.swift") || strings.HasSuffix(name, "Test.swift")
		}
	case "java":
		return func(_, name string) bool {
			ext := strings.ToLower(filepath.Ext(name))
			if ext != ".java" && ext != ".kt" {
				return false
			}
			base := strings.TrimSuffix(name, ext)
			return strings.HasPrefix(base, "Test") ||
				strings.HasSuffix(base, "Test") ||
				strings.HasSuffix(base, "Tests") ||
				strings.HasSuffix(base, "IT") || // Maven Failsafe integration test
				strings.HasSuffix(base, "ITCase") ||
				strings.HasSuffix(base, "TestCase")
		}
	}
	return nil
}

func javaTestSelectorFromSuite(suite string) string {
	suite = strings.TrimSpace(strings.TrimPrefix(strings.ReplaceAll(suite, "\\", "/"), "./"))
	if suite == "" || strings.HasPrefix(suite, "../") || strings.Contains(suite, "/../") {
		return strings.TrimSpace(suite)
	}
	if javaTestPathExtension(suite) {
		return javaTestSelectorFromPath(suite)
	}
	return suite
}

func rustIntegrationTestNameFromSuite(suite string) string {
	rel := rustIntegrationTestSelectorFromPath(suite)
	if rel == "" {
		return ""
	}
	name := strings.TrimSuffix(path.Base(rel), ".rs")
	if name == "" || strings.HasPrefix(name, ".") {
		return ""
	}
	return name
}

// pythonInterpreter resolves the Python invocation to use for the
// repository under test. Returns (path-or-name, asModule) where
// asModule tells the caller whether to invoke as
// `<interp> -m pytest` (the recommended pytest documentation form;
// works for any python+pytest install and adds CWD to sys.path) or
// to fall back to a bare `pytest` invocation.
//
// roots is the ordered list of repo paths to probe for a venv —
// caller typically passes (worktreeRoot, mainRepoRoot). The first
// root with a recognised venv layout wins. Empty / duplicate roots
// are tolerated. Why both roots: during verify the worktree is a
// detached-HEAD checkout that excludes gitignored paths (`.venv/`
// is conventionally gitignored), so the venv exists only at the
// user's main repo. The pre-fix code probed the worktree and missed
// it; threading mainRepoRoot through fixes the customer-reported
// "I just installed pytest in .venv but codrax says runner_missing".
//
// Priority order:
//
//  1. Project venv binaries (per root, in roots order):
//     `.venv/bin/python` (Unix) / `.venv\Scripts\python.exe`
//     (Windows), then `venv/`, `env/`, `.virtualenv/` variants. When
//     a venv exists, its python sees the project's installed
//     dependencies; running pytest from outside the venv would
//     either miss the project's deps or use a different interpreter
//     than `pip install` populated.
//  2. Standalone `pytest` on PATH — preferred over `python3 -m pytest`
//     because the pytest entry-point script's shebang already points
//     at the python interpreter that pip installed pytest under, so
//     `import pytest` is guaranteed to succeed. The earlier order
//     (python3 -m pytest first) silently fails on hosts where the
//     resolved python3 is a different build from the one pip used —
//     e.g. customer-reported `/opt/python/bin/python3 -m pytest` →
//     "No module named pytest" when pytest itself was installed via
//     the system python (`apt install python3-pytest` /
//     `pip install --user pytest` on a different python). The
//     "python -m" CWD-on-sys.path benefit is preserved because pytest
//     adds rootdir / conftest dirs to sys.path during its own
//     rootdir discovery, so source-only repos still resolve their
//     own packages without `pip install -e .`.
//  3. `python3` from PATH — fallback when standalone pytest is
//     missing. Modern Linux/macOS distros ship `python3` only (the
//     `python` symlink to Python 2 was removed). asModule=true so
//     the caller invokes `python3 -m pytest`.
//  4. `python` from PATH — older systems / Windows.
//  5. Bare `pytest` (asModule=false) — last resort, only when no
//     python interpreter at all resolves. The runner_missing detector
//     catches this if pytest is also absent.
//
// Cross-platform: filepath.Join uses the OS separator, so on
// Windows the venv probe produces backslash paths. filepath.ToSlash
// normalises to forward slashes for shell consumption — both the
// codrax-default sh wrapper (Git for Windows) and cmd.exe accept
// forward-slash paths on Windows, and avoiding backslashes
// sidesteps shell-escape ambiguity (`\v`, `\t` etc as escape codes
// in some sh implementations).
func pythonInterpreter(roots ...string) (string, bool) {
	venvDirs := []string{".venv", "venv", "env", ".virtualenv"}
	venvSubpaths := []string{
		filepath.Join("bin", "python"),
		filepath.Join("bin", "python3"),
		filepath.Join("Scripts", "python.exe"),
	}
	seen := make(map[string]bool, len(roots))
	dedupedRoots := make([]string, 0, len(roots))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		dedupedRoots = append(dedupedRoots, root)
	}
	// Interleaved probe order (fix A in the user design spec): all
	// roots probed for `.venv` first, then all roots probed for
	// `venv`, then `env`, then `.virtualenv`. This ensures that when
	// the user has a `.venv` at the main repo root AND a stray
	// `venv` at the worktree (or vice versa), the more conventional
	// `.venv` wins regardless of which root it lives in. The
	// pre-fix order (all dirs of root[0], then all dirs of root[1])
	// would prefer worktree's `venv` over mainRepo's `.venv` — which
	// is wrong: `.venv` is the modern convention, mainRepo is where
	// the user typed `pip install pytest`.
	for _, dir := range venvDirs {
		for _, root := range dedupedRoots {
			for _, sub := range venvSubpaths {
				candidate := filepath.Join(root, dir, sub)
				if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
					logging.Info("[run_tests/python] interpreter resolved: venv=%q (root=%q dir=%q sub=%q; probed roots=%v interleaved)",
						filepath.ToSlash(candidate), root, dir, sub, dedupedRoots)
					return filepath.ToSlash(candidate), true
				}
			}
		}
	}
	// Standalone `pytest` wins over `<python> -m pytest` because its
	// shebang resolves to the python pip installed it under.
	if path, err := exec.LookPath("pytest"); err == nil {
		logging.Info("[run_tests/python] interpreter resolved: PATH pytest=%q (no venv at: %v; preferred over `python -m pytest` because pytest's shebang knows its own python)",
			path, dedupedRoots)
		return "pytest", false
	}
	if path, err := exec.LookPath("python3"); err == nil {
		logging.Info("[run_tests/python] interpreter resolved: PATH python3=%q (no venv at: %v; standalone pytest absent)",
			path, dedupedRoots)
		return "python3", true
	}
	if path, err := exec.LookPath("python"); err == nil {
		logging.Info("[run_tests/python] interpreter resolved: PATH python=%q (no venv at: %v; standalone pytest + python3 absent)",
			path, dedupedRoots)
		return "python", true
	}
	logging.Warning("[run_tests/python] no python interpreter found (probed venv at: %v; pytest / python3 / python all absent from PATH); falling back to bare pytest invocation which will fail loudly",
		dedupedRoots)
	return "pytest", false
}

func pythonRuntimeInterpreter(roots ...string) string {
	venvDirs := []string{".venv", "venv", "env", ".virtualenv"}
	venvSubpaths := []string{
		filepath.Join("bin", "python"),
		filepath.Join("bin", "python3"),
		filepath.Join("Scripts", "python.exe"),
	}
	seen := make(map[string]bool, len(roots))
	dedupedRoots := make([]string, 0, len(roots))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		dedupedRoots = append(dedupedRoots, root)
	}
	for _, dir := range venvDirs {
		for _, root := range dedupedRoots {
			for _, sub := range venvSubpaths {
				candidate := filepath.Join(root, dir, sub)
				if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
					logging.Info("[run_tests/python] runtime resolved: venv=%q (root=%q dir=%q sub=%q; probed roots=%v interleaved)",
						filepath.ToSlash(candidate), root, dir, sub, dedupedRoots)
					return filepath.ToSlash(candidate)
				}
			}
		}
	}
	if path, err := exec.LookPath("python3"); err == nil {
		logging.Info("[run_tests/python] runtime resolved: PATH python3=%q (no venv at: %v)", path, dedupedRoots)
		return "python3"
	}
	if path, err := exec.LookPath("python"); err == nil {
		logging.Info("[run_tests/python] runtime resolved: PATH python=%q (no venv/python3 at: %v)", path, dedupedRoots)
		return "python"
	}
	logging.Warning("[run_tests/python] no python runtime found (probed venv at: %v; python3 / python absent from PATH); falling back to python3 which will fail loudly",
		dedupedRoots)
	return "python3"
}

// runnerInstallHint maps a runner to a short install suggestion the
// user-facing error embeds. Bilingual zh (default) / en. Drift-guard
// test TestRunnerInstallHint_AllRunnersCovered asserts every
// allowedRunners entry has a non-empty hint in zh.
//
// Inline shell commands are prefixed with `!` so the operator can
// copy-paste them directly into the codrax REPL prompt — the bang
// shell-out runs the command in REPL's CWD, which is the main repo
// for the typical /approve flow. Pure URLs / package-manager hints
// without a runnable command stay plain prose.
func runnerInstallHint(runner, lang string) string {
	zh := isZh(lang)
	switch runner {
	case "go":
		if zh {
			return "从 https://go.dev/dl/ 安装 Go(或用发行版包管理器)"
		}
		return "install Go from https://go.dev/dl/ (or your distro's package manager)"
	case "python":
		if zh {
			return "在项目 venv 里装(`!python3 -m venv .venv && .venv/bin/pip install pytest pytest-json-report`)或用系统 python(`!pip install pytest pytest-json-report`);codrax 会自动识别仓根的 .venv / venv / env / .virtualenv 目录(`!` 前缀让 codrax 直接执行系统命令)"
		}
		return "install pytest in the project venv (`!python3 -m venv .venv && .venv/bin/pip install pytest pytest-json-report`) or for the system python (`!pip install pytest pytest-json-report`); codrax auto-detects .venv / venv / env / .virtualenv directories at the repo root (the `!` prefix runs commands directly from the codrax prompt)"
	case "rust":
		if zh {
			return "从 https://rustup.rs/ 安装 Rust + Cargo"
		}
		return "install Rust + Cargo from https://rustup.rs/"
	case "java":
		if zh {
			return "安装 Maven(`mvn`)或使用项目自带的 Gradle wrapper(`!./gradlew test`)"
		}
		return "install Maven (`mvn`) or use the project's Gradle wrapper (`!./gradlew test`)"
	case "ruby":
		if zh {
			return "在 codrax 提示符执行 `!gem install bundler` 装 Bundler,然后 `!bundle install`(`!` 前缀让 codrax 直接执行系统命令)"
		}
		return "from the codrax prompt run `!gem install bundler` and then `!bundle install` (the `!` prefix shells out directly)"
	case "swift":
		if zh {
			return "从 https://swift.org/download/ 安装 Swift 工具链"
		}
		return "install the Swift toolchain from https://swift.org/download/"
	case "cmake":
		if zh {
			return "从 https://cmake.org/download/ 安装 CMake(自带 ctest),并先配置好 build 目录(`!cmake -S . -B build`)"
		}
		return "install CMake (provides ctest) from https://cmake.org/download/ and configure a build dir first (`!cmake -S . -B build`)"
	case "meson":
		if zh {
			return "用 `!pip install meson` 安装 Meson(并装 ninja),再配置 build 目录(`!meson setup builddir`)"
		}
		return "install Meson with `!pip install meson` (and ninja) and configure a build dir first (`!meson setup builddir`)"
	case "make":
		if zh {
			return "用发行版包管理器装 GNU make"
		}
		return "install GNU make from your distro's package manager"
	case "hvigor":
		if zh {
			return "安装 HarmonyOS DevEco 命令行工具(自带 hvigorw)"
		}
		return "install the HarmonyOS DevEco command-line tools (provides hvigorw)"
	case "cjpm":
		if zh {
			return "安装 Cangjie 工具链(自带 cjpm)"
		}
		return "install the Cangjie toolchain (provides cjpm)"
	case "node":
		if zh {
			return "从 https://nodejs.org/ 安装 Node.js(自带 npm)"
		}
		return "install Node.js (https://nodejs.org/) which bundles npm"
	}
	if zh {
		return "安装该 runner 的 CLI 二进制"
	}
	return "install the runner's CLI binary"
}

func runnerInstallHintForPlan(plan runnerPlan, missingBinary, lang string) string {
	if plan.Runner == "python" && plan.Framework == pythonFrameworkUnittest {
		if isZh(lang) {
			return "安装 Python 3 或确保项目 venv 里的 python 可执行；unittest 是 Python 标准库，不需要安装 pytest"
		}
		return "install Python 3 or ensure the project venv python is executable; unittest is in the Python standard library and does not require pytest"
	}
	if plan.Runner == "python" && strings.TrimSpace(missingBinary) != "" && strings.TrimSpace(missingBinary) != "pytest" {
		if isZh(lang) {
			return "安装 Python 3 或修复项目 venv；pytest 项目还需要 pytest 与 pytest-json-report"
		}
		return "install Python 3 or repair the project venv; pytest projects also need pytest and pytest-json-report"
	}
	return runnerInstallHint(plan.Runner, lang)
}

// runnerMissingToolResultSummary builds the bilingual ToolResult.
// Summary text rendered to the user's terminal when a runner
// binary is missing. Mirrors the makeRunnerMissingReport prose
// (which is what gets stored on ChangeReport) so the user sees
// consistent wording in both surfaces.
//
// reason / exitCode / output are diagnostic context — the trigger
// signal that fired (exit_code_127 / exec.ErrNotFound / "pattern: …"),
// the actual subprocess exit code, and a short stderr excerpt. Without
// these the only signal the LLM and user got was a generic install
// hint, which masked cases like "python3 -m pytest exits 1 with
// 'No module named pytest' under a different python than the one
// pip installed pytest into" — diagnosable only with the actual
// exit code + stderr in front of the operator.
func runnerMissingToolResultSummary(lang, label, missingBinary, hint, reason string, exitCode int, output string) string {
	excerpt := truncateForLog(output, 300)
	if isZh(lang) {
		return fmt.Sprintf(
			"[run_tests: %s] 子进程退出码=%d, 触发信号=%s, 主二进制=%q 在本环境不可调用 —— 重新跑 verify 之前请先安装;%s\n实际输出片段: %s",
			label, exitCode, reason, missingBinary, hint, excerpt)
	}
	return fmt.Sprintf(
		"[run_tests: %s] subprocess exit=%d trigger=%s runner binary %q not invokable in this env — install it before re-running verify; %s\nactual output excerpt: %s",
		label, exitCode, reason, missingBinary, hint, excerpt)
}

// isZh mirrors the REPL helper of the same name. Duplicated rather
// than imported to avoid an internal/tool → internal/repl edge.
func isZh(lang string) bool {
	return !strings.EqualFold(strings.TrimSpace(lang), "en")
}

// makeRunnerMissingReport produces a ChangeReport tagged with
// FailureKindRunnerMissing so downstream consumers (the verify→plan
// retry suppressor in particular) can route on a single field. The
// failure is BuildFailed=true because the runner never reached test
// execution — same lifecycle slot as a compile error.
//
// Bilingual: lang=zh (default) renders the FailureSummary in
// Simplified Chinese; lang=en renders English. This text reaches
// the user's terminal via the verify-failure renderer, so it must
// match the rest of the REPL chrome's language.
func makeRunnerMissingReport(runner, binary, output, lang, reason string, exitCode int) *types.ChangeReport {
	excerpt := strings.TrimSpace(output)
	if len(excerpt) > 600 {
		excerpt = types.CutPrefixRuneSafe(excerpt, 600) + "\n…[output truncated]"
	}
	hint := runnerInstallHint(runner, lang)
	var summary string
	if isZh(lang) {
		summary = fmt.Sprintf(
			"runner %q 的主二进制 %q 未在本环境安装(子进程 exit=%d, 触发信号=%s) —— %s。安装后重新跑 verify;planner 无法修复缺失的依赖。",
			runner, binary, exitCode, reason, hint)
	} else {
		summary = fmt.Sprintf(
			"runner %q's primary binary %q is not installed in this environment "+
				"(subprocess exit=%d, trigger=%s) — %s. "+
				"Re-run verify after installing the tool; the planner cannot fix a missing dependency.",
			runner, binary, exitCode, reason, hint)
	}
	return &types.ChangeReport{
		TestResults: []types.TestResult{{
			Kind:          types.TestResultKindBuildError,
			AssertionID:   string(types.FailureKindRunnerMissing),
			Suite:         "runner_missing",
			Passed:        false,
			FailureDetail: excerpt,
		}},
		Passed:         false,
		BuildFailed:    true,
		FailureSummary: summary,
		FailureKind:    types.FailureKindRunnerMissing,
	}
}

func makeBuildFailureReport(label, output string) *types.ChangeReport {
	excerpt := narrativeBuildErrorExcerpt(output)
	buildErrs := parseBuildErrors(output)
	snippet := ""
	if excerpt != "" {
		snippet = strings.SplitN(excerpt, "\n", 2)[0]
	}
	failSummary := renderBuildFailureSummary(label, buildErrs, snippet)
	if excerpt == "" {
		excerpt = failSummary
	}
	return &types.ChangeReport{
		TestResults: []types.TestResult{{
			Kind:          types.TestResultKindBuildError,
			AssertionID:   firstBuildErrorAssertionID(buildErrs),
			Suite:         "build",
			Passed:        false,
			FailureDetail: excerpt,
			BuildErrors:   buildErrs,
		}},
		Passed:         false,
		BuildFailed:    true,
		FailureSummary: failSummary,
	}
}

// detectNativeBuildDir locates a pre-configured build directory for
// a CMake or Meson project. Both tools require an out-of-tree build
// dir with their generator artifacts (Ninja files / Makefiles /
// CTestTestfile.cmake for CMake; meson-info/ for Meson); run_tests
// does NOT run the configure step itself (too slow, too many knobs).
// Returns the first match from the candidates list, or "" if the
// project hasn't been configured yet.
//
// Candidates cover the common in-repo layouts:
//
//   - "build" / "Build"        —cmake -S . -B build convention
//   - "builddir"               —meson default
//   - "out"                    —Google/Android-style
//   - "cmake-build-debug" and
//     "cmake-build-release"    —CLion IDE defaults
//
// Operators using a non-standard layout (e.g. sibling build dirs
// outside the repo root) can't be auto-detected; they must invoke
// tests via a project-specific script and fall through to the
// make runner.
func detectNativeBuildDir(repoRoot string) string {
	candidates := []string{
		"build", "Build",
		"builddir",
		"out",
		"cmake-build-debug",
		"cmake-build-release",
	}
	for _, name := range candidates {
		abs := filepath.Join(repoRoot, name)
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			continue
		}
		// Peek for a generator sentinel so an empty dir left over from
		// a failed configure doesn't count. CMake drops
		// CMakeCache.txt; Meson drops meson-info/. We accept either —
		// the parser step tolerates whichever output shape the command
		// produces.
		if _, err := os.Stat(filepath.Join(abs, "CMakeCache.txt")); err == nil {
			return abs
		}
		if _, err := os.Stat(filepath.Join(abs, "meson-info")); err == nil {
			return abs
		}
	}
	return ""
}

// detectJavaBuildSystem returns "maven" when pom.xml exists, else
// "gradle" when build.gradle[.kts] exists. Called by
// buildRunCommand when runner=="java" so the command and the
// post-exec report locator both know which layout to target.
func detectJavaBuildSystem(repoRoot string) string {
	if _, err := os.Stat(filepath.Join(repoRoot, "pom.xml")); err == nil {
		return "maven"
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "build.gradle")); err == nil {
		return "gradle"
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "build.gradle.kts")); err == nil {
		return "gradle"
	}
	return ""
}

// locateJUnitReportDir walks well-known JUnit XML output locations
// and returns the FIRST non-empty directory it finds. Returns ""
// when no candidate directory carries XML (build failed before tests
// ran; caller surfaces a clear error).
//
// Priority order:
//
//  1. Maven's target/surefire-reports (Maven projects with a stale
//     Gradle build/ dir from an earlier toolchain switch shouldn't
//     accidentally point us there).
//  2. Gradle's build/test-results/test.
//  3. HarmonyOS hvigor commonly drops JUnit XML under one of:
//     `entry/build/default/intermediates/test/test-results/`
//     `<module>/build/intermediates/test/test-results/`
//     The candidate list covers the documented Stage Model layouts
//     plus a generic fallback at .codrax/test-results/.
//  4. Final fallback: bounded walk of the worktree looking for any
//     directory whose name ends in `test-results` / `test-result` /
//     `surefire-reports` and contains `.xml` files. Walk depth is
//     capped at 6 levels so we don't traverse node_modules / .git.
//
// Multi-module caveat: polyglot Java/Gradle repos may have multiple
// surefire-reports directories under submodules. The parser's XML
// walk handles that —we return the highest non-empty match and let
// parseJUnitXMLDir recurse.
func locateJUnitReportDir(repoRoot string) string {
	candidates := []string{
		filepath.Join(repoRoot, "target", "surefire-reports"),
		filepath.Join(repoRoot, "build", "test-results", "test"),
		// HarmonyOS hvigor —Stage Model entry module.
		filepath.Join(repoRoot, "entry", "build", "default", "intermediates", "test", "test-results"),
		filepath.Join(repoRoot, "entry", "build", "intermediates", "test", "test-results"),
		filepath.Join(repoRoot, "build", "intermediates", "test", "test-results"),
		filepath.Join(repoRoot, ".codrax", "test-results"),
	}
	for _, dir := range candidates {
		if dirHasXML(dir) {
			return dir
		}
	}
	// Bounded fallback walk. Catches non-standard hvigor layouts and
	// custom test-runner configurations without hardcoding every
	// possible output dir. Depth-cap 6 keeps the walk cheap on large
	// monorepos; skip-list excludes common large/unrelated dirs.
	if found := walkJUnitDir(repoRoot, 6); found != "" {
		return found
	}
	return ""
}

// dirHasXML reports whether dir exists and contains at least one
// `*.xml` file at its top level (we don't recurse —a directory with
// only nested .xml is a hint we're at the wrong level and should
// keep walking).
func dirHasXML(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".xml") {
			return true
		}
	}
	return false
}

// walkJUnitDir descends from root looking for a directory whose
// basename matches the JUnit-output convention (`test-results`,
// `surefire-reports`, `test-report`) AND that contains at least one
// .xml file. Returns the first match, or "" on no match.
//
// Skip list excludes common large dirs that won't carry test
// reports (node_modules, .git, vendor, dist, etc.) so the walk stays
// cheap even on monorepos.
func walkJUnitDir(root string, maxDepth int) string {
	skip := map[string]struct{}{
		"node_modules": {},
		".git":         {},
		"vendor":       {},
		"dist":         {},
		"out":          {},
		".gradle":      {},
		".idea":        {},
		".vscode":      {},
	}
	matchNames := []string{"test-results", "surefire-reports", "test-report"}
	var found string
	var walk func(dir string, depth int) bool
	walk = func(dir string, depth int) bool {
		if depth > maxDepth || found != "" {
			return false
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return false
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if _, skipped := skip[e.Name()]; skipped {
				continue
			}
			full := filepath.Join(dir, e.Name())
			for _, m := range matchNames {
				if strings.HasSuffix(e.Name(), m) {
					if dirHasXML(full) {
						found = full
						return true
					}
					// Sometimes the XML is one level deeper (Gradle
					// puts files under <suite>/ TEST-*.xml). Peek a
					// single child level for any .xml.
					if firstXMLDescendant(full, 2) {
						found = full
						return true
					}
				}
			}
			if walk(full, depth+1) {
				return true
			}
		}
		return false
	}
	walk(root, 0)
	return found
}

// firstXMLDescendant returns true if any .xml file lives within
// the given dir, walking up to maxDepth levels (1 = direct children
// only). Used by walkJUnitDir to detect Gradle-style nested layouts
// where the test-results dir contains a `test/` subfolder before the
// XML files.
func firstXMLDescendant(dir string, maxDepth int) bool {
	if maxDepth < 0 {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			if strings.HasSuffix(strings.ToLower(e.Name()), ".xml") {
				return true
			}
			continue
		}
		if firstXMLDescendant(filepath.Join(dir, e.Name()), maxDepth-1) {
			return true
		}
	}
	return false
}

// buildRunCommand assembles the shell command string for a runner.
// Returns (command, extraFile) —extraFile is a temp file path
// the runner writes its JSON output to (pytest-json-report uses
// a file argument; other runners print to stdout). Empty extraFile
// means parse from stdout.
// buildRunCommand assembles the shell command string for a runner.
// repoRoot is the runner's working dir (worktree during verify);
// mainRoot is the original repo path (BusContext.MainRepoRoot)
// — only used by the python branch, where the user's venv often
// lives at mainRoot/.venv/ but never reaches the worktree because
// .venv/ is gitignored.
func buildRunCommandForPlan(plan runnerPlan, suite, mainRoot string) (string, string) {
	return buildRunCommandWithFramework(plan.Runner, plan.Framework, suite, plan.Root, mainRoot)
}

func buildPlainPytestFallbackCommandForPlan(plan runnerPlan, suite, mainRoot string) string {
	commands := buildPlainPytestFallbackCommandsForPlan(plan, suite, mainRoot)
	if len(commands) == 0 {
		return ""
	}
	return commands[0]
}

func buildPlainPytestFallbackCommandsForPlan(plan runnerPlan, suite, mainRoot string) []string {
	interp, asModule := pythonInterpreter(plan.Root, mainRoot)
	filter := shellQuotePytestSelectorsForRoot(suite, plan.Root)
	prefix := "PYTEST_DISABLE_PLUGIN_AUTOLOAD=1 "
	var commands []string
	if asModule {
		if filter == "" {
			return []string{prefix + fmt.Sprintf("%s -m pytest -v", interp)}
		}
		return []string{prefix + fmt.Sprintf("%s -m pytest -v %s", interp, filter)}
	}
	if filter == "" {
		commands = append(commands, prefix+fmt.Sprintf("%s -v", interp))
	} else {
		commands = append(commands, prefix+fmt.Sprintf("%s -v %s", interp, filter))
	}
	moduleInterp := pythonRuntimeInterpreter(plan.Root, mainRoot)
	var moduleCmd string
	if filter == "" {
		moduleCmd = prefix + fmt.Sprintf("%s -m pytest -v", moduleInterp)
	} else {
		moduleCmd = prefix + fmt.Sprintf("%s -m pytest -v %s", moduleInterp, filter)
	}
	duplicate := false
	for _, cmd := range commands {
		if cmd == moduleCmd {
			duplicate = true
			break
		}
	}
	if !duplicate {
		commands = append(commands, moduleCmd)
	}
	return commands
}

func shellQuotePytestSelectors(suite string) string {
	return shellQuotePytestSelectorsForRoot(suite, "")
}

func shellQuotePytestSelectorsForRoot(suite, repoRoot string) string {
	selectors := splitPytestSuiteSelectors(suite)
	if len(selectors) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(selectors))
	for _, selector := range selectors {
		selector = normalizePytestSelectorForRoot(selector, repoRoot)
		quoted = append(quoted, shellQuoteWord(selector))
	}
	return strings.Join(quoted, " ")
}

func normalizePytestSelectorForRoot(selector, repoRoot string) string {
	selector = strings.TrimSpace(selector)
	repoRoot = strings.TrimSpace(repoRoot)
	if selector == "" || repoRoot == "" {
		return selector
	}
	pathPart, suffix, ok := splitPytestSelectorPath(selector)
	if !ok || pathPart == "" || filepath.IsAbs(pathPart) {
		return selector
	}
	pathPart = filepath.ToSlash(filepath.Clean(pathPart))
	if pathPart == "." || strings.HasPrefix(pathPart, "../") || strings.Contains(pathPart, "/../") {
		return selector
	}
	if pytestSelectorFileExists(filepath.Join(repoRoot, filepath.FromSlash(pathPart))) {
		return selector
	}
	parts := strings.Split(pathPart, "/")
	for i := 1; i < len(parts); i++ {
		candidate := strings.Join(parts[i:], "/")
		if candidate == "" || !pytestSelectorFileExists(filepath.Join(repoRoot, filepath.FromSlash(candidate))) {
			continue
		}
		return candidate + suffix
	}
	return selector
}

func splitPytestSelectorPath(selector string) (pathPart, suffix string, ok bool) {
	selector = strings.TrimSpace(selector)
	if selector == "" || strings.ContainsAny(selector, " \t\r\n") {
		return "", "", false
	}
	pathPart = selector
	if idx := strings.Index(selector, "::"); idx >= 0 {
		pathPart = selector[:idx]
		suffix = selector[idx:]
	}
	if !strings.Contains(filepath.ToSlash(pathPart), ".py") {
		return "", "", false
	}
	return pathPart, suffix, true
}

func pytestSelectorFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func splitPytestSuiteSelectors(suite string) []string {
	selector := strings.TrimSpace(suite)
	if selector == "" {
		return nil
	}
	fields := strings.Fields(selector)
	if len(fields) <= 1 {
		return []string{selector}
	}
	for _, field := range fields {
		if !looksLikePytestSelectorToken(field) {
			return []string{selector}
		}
	}
	return fields
}

func looksLikePytestSelectorToken(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "-") {
		return false
	}
	return strings.Contains(s, "::") || strings.Contains(filepath.ToSlash(s), ".py")
}

func buildRunCommand(runner, suite, repoRoot, mainRoot string) (string, string) {
	framework := ""
	if runner == "python" {
		framework = detectPythonTestFramework(repoRoot)
	}
	return buildRunCommandWithFramework(runner, framework, suite, repoRoot, mainRoot)
}

func buildRunCommandWithFramework(runner, framework, suite, repoRoot, mainRoot string) (string, string) {
	switch runner {
	case "go":
		pkg := strings.TrimSpace(suite)
		if pkg == "" {
			pkg = "./..."
		}
		return fmt.Sprintf("go test -json %s", pkg), ""
	case "node":
		if framework == nodeFrameworkExitStatus {
			return "npm test --", ""
		}
		// Prefer project's npm script when it exists (respects
		// monorepo / workspace config). Add --json to whatever
		// the script runs; jest and vitest both accept it.
		filter := strings.TrimSpace(suite)
		if filter == "" {
			return "npm test -- --json --silent", ""
		}
		if nodeSuiteSelectorPath(filter) {
			return fmt.Sprintf("npm test -- --json --silent %s", shellQuoteWord(filter)), ""
		}
		return fmt.Sprintf("npm test -- --json --silent -t %q", filter), ""
	case "python":
		if framework == pythonFrameworkDjango {
			interp := pythonRuntimeInterpreter(repoRoot, mainRoot)
			script := "runtests.py"
			if _, err := os.Stat(filepath.Join(repoRoot, script)); err != nil {
				script = filepath.Join("tests", "runtests.py")
			}
			filter := djangoSuiteSelector(suite)
			if filter == "" {
				return fmt.Sprintf("%s %s -v 1", interp, shellQuoteWord(script)), ""
			}
			return fmt.Sprintf("%s %s %s -v 1", interp, shellQuoteWord(script), shellQuoteWord(filter)), ""
		}
		if framework == pythonFrameworkUnittest {
			interp := pythonRuntimeInterpreter(repoRoot, mainRoot)
			filter := strings.TrimSpace(suite)
			// A root-level impacted unittest file is represented by the typed
			// TestSurface as suite=".". In unittest CLI syntax, however, "."
			// is an empty module name, not repository-root discovery. Preserve
			// the impact scope while rendering the same canonical discovery
			// command as the root candidate. Subdirectories continue through
			// the filesystem-verified `discover -s` branch below.
			if filter == "" || filter == "." || filter == "./" || filter == ".\\" {
				return fmt.Sprintf("%s -m unittest discover -v", interp), ""
			}
			if pythonUnittestSuiteIsDirectory(repoRoot, filter) {
				return fmt.Sprintf("%s -m unittest discover -s %q -v", interp, filter), ""
			}
			// An exact observation target is a concrete test file. unittest
			// accepts repo-relative .py paths as an exact module selector; using
			// `discover -s <file>` is invalid because -s requires a directory.
			if strings.HasSuffix(filter, ".py") {
				return fmt.Sprintf("%s -m unittest %q -v", interp, filter), ""
			}
			if strings.Contains(filter, "/") {
				return fmt.Sprintf("%s -m unittest discover -s %q -v", interp, filter), ""
			}
			return fmt.Sprintf("%s -m unittest %q -v", interp, filter), ""
		}
		// pytest-json-report writes to a file specified by
		// --json-report-file. This deterministic path is for command previews;
		// Execute replaces it with a private per-invocation worktree path.
		tmpFile := filepath.Join(repoRoot, ".codrax-pytest-report.json")
		// Resolve interpreter: prefer the project's venv when one
		// exists (so pytest runs against the project's installed
		// deps, not whatever is on PATH); fall back to system
		// python3 / python; last resort bare pytest. The python -m
		// pytest form is preferred over bare pytest because (1) it
		// adds CWD to sys.path so source-only repos can import
		// their own package without `pip install -e .`, and (2)
		// it works regardless of whether the pytest entry-point
		// script is on PATH (only the module needs to be importable).
		//
		// Probe order: worktree first (rare — venv tracked in git),
		// main repo root second (typical — .venv/ gitignored, lives
		// at mainRoot only). Caller passes both so verify-stage code
		// running inside the worktree still finds the venv at the
		// user's mainRoot.
		interp, asModule := pythonInterpreter(repoRoot, mainRoot)
		filterArgs := shellQuotePytestSelectorsForRoot(suite, repoRoot)
		if asModule {
			if filterArgs == "" {
				return fmt.Sprintf("%s -m pytest --json-report --json-report-file=%q", interp, tmpFile), tmpFile
			}
			return fmt.Sprintf("%s -m pytest %s --json-report --json-report-file=%q", interp, filterArgs, tmpFile), tmpFile
		}
		// Bare pytest fallback (no python interpreter resolvable).
		if filterArgs == "" {
			return fmt.Sprintf("%s --json-report --json-report-file=%q", interp, tmpFile), tmpFile
		}
		return fmt.Sprintf("%s %s --json-report --json-report-file=%q", interp, filterArgs, tmpFile), tmpFile
	case "rust":
		filter := strings.TrimSpace(suite)
		if filter == "" {
			return "cargo test", ""
		}
		if integration := rustIntegrationTestNameFromSuite(filter); integration != "" {
			return fmt.Sprintf("cargo test --test %s", shellQuoteWord(integration)), ""
		}
		return fmt.Sprintf("cargo test %q", filter), ""
	case "swift":
		// Swift Package Manager. `swift test` emits text output that
		// the cargo-style parser handles cleanly because both follow
		// the `test result: ok. N passed; N failed` footer convention.
		// `--parallel` would break parsing; intentionally omitted.
		filter := strings.TrimSpace(suite)
		if normalized := swiftTestFilterFromSuite(filter); normalized != "" {
			filter = normalized
		}
		if filter == "" {
			return "swift test", ""
		}
		return fmt.Sprintf("swift test --filter %q", filter), ""
	case "java":
		if framework == javaFrameworkDirectMain {
			// Execution is argv-based in runManifestlessJavaMainTests;
			// this string is a non-executable inventory description only.
			return "javac <manifestless-java-main-sources> && java -ea <manifestless-java-main-test>", ""
		}
		// This is the base command, also used for inventory. At actual
		// execution Maven gets a fresh reporting namespace before any XML
		// can supply results. Gradle retains its legacy directory adapter
		// pending a live test-event receipt (cache replay is not execution).
		filter := javaTestSelectorFromSuite(suite)
		build := detectJavaBuildSystem(repoRoot)
		switch build {
		case "maven":
			if filter == "" {
				// -Dsurefire.useFile=true is the Maven default;
				// we rely on target/surefire-reports/*.xml.
				return "mvn -B -q test", ""
			}
			return fmt.Sprintf("mvn -B -q -Dtest=%q test", filter), ""
		case "gradle":
			if filter == "" {
				return "./gradlew --no-daemon --console=plain test", ""
			}
			return fmt.Sprintf("./gradlew --no-daemon --console=plain test --tests %q", filter), ""
		}
		// Unknown Java layout —let command fail and the parser
		// surface a clear error. Shouldn't happen because
		// detectRunner matched one of pom.xml / build.gradle[.kts].
		return "mvn -B -q test", ""
	case "ruby":
		// RSpec with --format json prints a single top-level
		// JSON object to stdout. `bundle exec` ensures the
		// project's Gemfile-pinned rspec version is used.
		filter := strings.TrimSpace(suite)
		if filter == "" {
			return "bundle exec rspec --format json", ""
		}
		return fmt.Sprintf("bundle exec rspec --format json %q", filter), ""
	case "cmake":
		// ctest emits JUnit XML via --output-junit (CMake >= 3.21).
		// The build dir must already be configured + built; Execute
		// falls back to a clear error when detectNativeBuildDir
		// returns "". Filter maps to -R <regex> which ctest treats as
		// a POSIX ERE applied to the test name.
		buildDir := detectNativeBuildDir(repoRoot)
		if buildDir == "" {
			// Command will not be built; Execute refuses before
			// reaching this path. Keep a harmless no-op here so a
			// caller bypassing Execute sees a clear failure.
			return "", ""
		}
		// Inventory placeholder only: the actual executor replaces this
		// declared argument with a private .codrax/tmp invocation path.
		tmpFile := filepath.Join(repoRoot, ".codrax-ctest-report.xml")
		filter := strings.TrimSpace(suite)
		if filter == "" {
			return fmt.Sprintf("ctest --test-dir %q --output-junit %q --output-on-failure", buildDir, tmpFile), tmpFile
		}
		return fmt.Sprintf("ctest --test-dir %q --output-junit %q --output-on-failure -R %q",
			buildDir, tmpFile, filter), tmpFile
	case "meson":
		// meson test writes JUnit XML when --xunit-file is set. The
		// command runs from the build dir via -C. Filter maps to a
		// trailing positional arg (test name substring).
		buildDir := detectNativeBuildDir(repoRoot)
		if buildDir == "" {
			return "", ""
		}
		tmpFile := filepath.Join(repoRoot, ".codrax-meson-report.xml")
		filter := strings.TrimSpace(suite)
		if filter == "" {
			return fmt.Sprintf("meson test -C %q --xunit-file %q --print-errorlogs", buildDir, tmpFile), tmpFile
		}
		return fmt.Sprintf("meson test -C %q --xunit-file %q --print-errorlogs %q",
			buildDir, tmpFile, filter), tmpFile
	case "make":
		// Raw Makefile projects have no structured test output.
		// Prefer `make check` (GNU convention) over `make test` by
		// peeking at the Makefile for the target name; if neither is
		// obvious, default to `check` since it's the autotools /
		// GNU-ism most mature Makefile test suites follow. Parser
		// uses exit code for pass/fail and stdout for failure detail.
		target := detectMakeTestTarget(repoRoot)
		filter := strings.TrimSpace(suite)
		if filter != "" {
			// User supplied a specific target name.
			target = filter
		}
		return fmt.Sprintf("make %s", target), ""
	case "hvigor":
		// HarmonyOS ArkTS projects use hvigorw (wrapper for hvigor,
		// analogous to ./gradlew). `test` task runs unit + component
		// tests and emits JUnit XML into test results dirs that the
		// Java parser's post-exec JUnit walker already picks up.
		//
		// Unlike Java's pom.xml/build.gradle, hvigor sometimes only
		// ships the wrapper at repo root; a missing hvigorw falls
		// through to `hvigor` directly (PATH). Both are accepted; a
		// test environment without either still reaches the tool via
		// exit-code-only failure in Execute.
		filter := strings.TrimSpace(suite)
		wrapper := "hvigorw"
		if _, err := os.Stat(filepath.Join(repoRoot, "hvigorw")); err != nil {
			wrapper = "hvigor"
		}
		if filter == "" {
			return fmt.Sprintf("%s --no-daemon test", wrapper), ""
		}
		return fmt.Sprintf("%s --no-daemon test --tests %q", wrapper, filter), ""
	case "cjpm":
		// Cangjie's package manager. cjpm 1.0.0 LTS does not document
		// a stable `--json` reporter flag, so the runner uses the
		// default text output; parseCjpmText parses the `test result:
		// ok. N passed; N failed` footer (reused from cargo parser).
		// A future cjpm release that adds `--json` can be probed by
		// parsing `cjpm test --help` at runtime; for now the text
		// path is the single source of truth.
		filter := strings.TrimSpace(suite)
		if filter == "" {
			return "cjpm test", ""
		}
		return fmt.Sprintf("cjpm test --filter %q", filter), ""
	}
	return "", ""
}

func pythonUnittestSuiteIsDirectory(repoRoot, suite string) bool {
	suite = strings.TrimSpace(suite)
	if suite == "" || strings.HasPrefix(suite, "-") || filepath.IsAbs(suite) {
		return false
	}
	cleaned := filepath.Clean(filepath.FromSlash(strings.TrimPrefix(suite, "./")))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return false
	}
	info, err := os.Stat(filepath.Join(repoRoot, cleaned))
	return err == nil && info.IsDir()
}

func djangoSuiteSelector(suite string) string {
	s := strings.TrimSpace(suite)
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimPrefix(s, ".\\")
	s = strings.ReplaceAll(s, "\\", "/")
	s = strings.ReplaceAll(s, "::", ".")
	if strings.HasSuffix(s, ".py") {
		s = strings.TrimSuffix(s, ".py")
	}
	if idx := strings.Index(s, ".py."); idx >= 0 {
		s = s[:idx] + s[idx+3:]
	}
	s = strings.TrimPrefix(s, "tests/")
	s = strings.TrimPrefix(s, "tests.")
	s = strings.ReplaceAll(s, "/", ".")
	for strings.Contains(s, "..") {
		s = strings.ReplaceAll(s, "..", ".")
	}
	return strings.Trim(s, ".")
}

// detectMakeTestTarget reads the Makefile head and returns the test
// target name the project uses. Preference order: "check" (GNU /
// autotools convention) > "test" (CMake-generated / npm-style) >
// "tests" (occasional plural). Defaults to "check" when neither
// target is present —`make check` is the widely-accepted standard
// and a missing target surfaces a clean "No rule to make target
// 'check'" error the parser can relay.
//
// Note: this is a best-effort grep for `^<target>:`. A Makefile that
// builds its test target dynamically (via included fragments or
// $(eval)) may hide the target from this scan; those projects can
// override via the Suite parameter.
func detectMakeTestTarget(repoRoot string) string {
	target, _ := detectMakeTestTargetFound(repoRoot)
	return target
}

// detectMakeTestTargetFound is detectMakeTestTarget plus the typed
// found-signal: found=true only when the Makefile declares one of the
// conventional test targets as a top-level rule. The TestSurface uses the
// signal to rank a Makefile with a real check/test target above manifests
// whose trees carry no test work; the default-"check" fallback keeps the
// executor behaviour unchanged.
func detectMakeTestTargetFound(repoRoot string) (string, bool) {
	candidates := []string{"Makefile", "makefile", "GNUmakefile"}
	var makefilePath string
	for _, name := range candidates {
		p := filepath.Join(repoRoot, name)
		if _, err := os.Stat(p); err == nil {
			makefilePath = p
			break
		}
	}
	if makefilePath == "" {
		return "check", false
	}
	data, err := os.ReadFile(makefilePath)
	if err != nil {
		return "check", false
	}
	// Scan for the first target named "check", "test", or "tests"
	// that appears as a top-level rule line (starts at column 0).
	preference := []string{"check", "test", "tests"}
	lines := strings.Split(string(data), "\n")
	found := map[string]bool{}
	for _, ln := range lines {
		if len(ln) == 0 || ln[0] == ' ' || ln[0] == '\t' || ln[0] == '#' {
			continue
		}
		for _, target := range preference {
			// "<target>:" at line start —Makefile target definition.
			if strings.HasPrefix(ln, target+":") || strings.HasPrefix(ln, target+" :") {
				found[target] = true
			}
		}
	}
	for _, target := range preference {
		if found[target] {
			return target, true
		}
	}
	return "check", false
}

// renderTestSummary builds the one-paragraph string for the
// tool-result Summary. Shows aggregate counts + failed test names
// (if any, cap 10 so the Summary stays under a reasonable length).
// Consumed by the verifier agent's LLM turn as context; full
// per-test detail lives in Mutable.ChangeReport.TestResults.
func renderTestSummary(runner string, report *types.ChangeReport) string {
	total, failed := countTestAssertions(report.TestResults)
	passed := total - failed
	verdict := "PASSED"
	if !report.Passed {
		verdict = "FAILED"
	}
	if report.NormalizeVerificationStatus() == types.VerificationStatusUnavailable {
		verdict = "UNAVAILABLE"
		total = 0
		failed = 0
		passed = 0
	}
	var b strings.Builder
	if verdict == "UNAVAILABLE" {
		fmt.Fprintf(&b, "[run_tests: runner=%s verdict=%s] local verification unavailable; %d diagnostic row(s), %d real assertion(s)",
			runner, verdict, len(report.TestResults), total)
	} else {
		fmt.Fprintf(&b, "[run_tests: runner=%s verdict=%s] %d total, %d passed, %d failed",
			runner, verdict, total, passed, failed)
	}
	b.WriteString(renderNoTestsInvocationSummary(report))
	if verdict == "UNAVAILABLE" {
		if report.FailureSummary != "" {
			fmt.Fprintf(&b, "\n\nDiagnostic: %s", report.FailureSummary)
		}
		return b.String()
	}
	if failed > 0 {
		b.WriteString("\n\nFailed tests:")
		shown := 0
		for _, r := range report.TestResults {
			kind := r.Kind
			if kind == "" {
				kind = types.TestResultKindUnit
			}
			if r.Passed || kind != types.TestResultKindUnit {
				continue
			}
			shown++
			if shown > 10 {
				fmt.Fprintf(&b, "\n  ... (+%d more)", failed-10)
				break
			}
			fmt.Fprintf(&b, "\n  - %s (%s)", r.AssertionID, r.Suite)
			// Details are rendered once from the installed report by the
			// shared, globally bounded failure observation view.
		}
	}
	return b.String()
}

// countFailed returns how many TestResult entries have Passed=false.
func countFailed(results []types.TestResult) int {
	n := 0
	for _, r := range results {
		if !r.Passed {
			n++
		}
	}
	return n
}

func countTestAssertions(results []types.TestResult) (total, failed int) {
	for _, r := range results {
		kind := r.Kind
		if kind == "" {
			kind = types.TestResultKindUnit
		}
		if kind != types.TestResultKindUnit {
			continue
		}
		total++
		if !r.Passed {
			failed++
		}
	}
	return total, failed
}

func countAvailableReportAssertions(reports []*types.ChangeReport) (total, failed int) {
	for _, report := range reports {
		if report == nil || report.NormalizeVerificationStatus() == types.VerificationStatusUnavailable {
			continue
		}
		t, f := countTestAssertions(report.TestResults)
		total += t
		failed += f
	}
	return total, failed
}

// synthesizeBuildFailureReport installs a single-TestResult
// ChangeReport describing a build/configure failure that short-
// circuited test execution. Shared by java / hvigor / cmake / meson
// branches when their expected XML artifact never materialised.
//
// The TestResult carries Kind=TestResultKindBuildError and structured
// BuildErrors[] parsed from stdout via parseBuildErrors (handles
// Maven javac, Kotlin, generic javac, TypeScript, Cangjie). When
// no patterns match, BuildErrors is nil but FailureDetail still
// holds a human-readable excerpt via narrativeBuildErrorExcerpt.
// ChangeReport.BuildFailed is set so evalTestsPass surfaces a clean
// "build failed before tests ran" message instead of "1 of 1 tests
// failed: <synthetic-id>".
//
// label is the human-readable toolchain name ("Java", "hvigor",
// "CMake", "Meson") for the user-facing failure summary. The
// returned ToolResult is what run_tests.Execute returns directly;
// caller does not call parseRunnerOutput when we short out here.
func synthesizeBuildFailureReport(
	ctx *types.BusContext,
	toolName, runner, label, output string,
) (types.ToolResult, error) {
	excerpt := narrativeBuildErrorExcerpt(output)
	buildErrs := parseBuildErrors(output)
	_, ref := StoreBlob(ctx, toolName+"-no-reports", output)
	failSummary := renderBuildFailureSummary(label, buildErrs,
		strings.SplitN(excerpt, "\n", 2)[0])
	report := &types.ChangeReport{
		TestResults: []types.TestResult{{
			Kind:          types.TestResultKindBuildError,
			AssertionID:   firstBuildErrorAssertionID(buildErrs),
			Suite:         "build",
			Passed:        false,
			FailureDetail: excerpt,
			BuildErrors:   buildErrs,
		}},
		Passed:         false,
		BuildFailed:    true,
		FailureSummary: failSummary,
		GeneratedAt:    time.Now(),
	}
	if plan := ctx.Mutable.ChangePlan(); plan != nil {
		report.PlanID = plan.ID
	}
	ctx.Mutable.SetChangeReport(report)
	return types.ToolResult{
		ToolName:   toolName,
		Success:    false,
		Summary:    fmt.Sprintf("[run_tests: runner=%s] %s", runner, failSummary),
		RawRef:     ref,
		Refinement: runTestsRefinement(runTestsParams{Runner: runner}, nil, "", "", len(output)),
		Timestamp:  time.Now(),
	}, nil
}
