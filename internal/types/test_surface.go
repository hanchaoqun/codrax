package types

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	TestSurfaceSourceFileConvention   = "test-file convention"
	TestExecutionSourceSurfaceDefault = "test_surface_default"
)

// TestSurfaceCandidate is one runnable verification entry detected from typed
// repository signals: manifest files, test-file naming conventions, declared
// Makefile targets, configured native build directories, and python test
// infrastructure. It records WHAT could run, from WHERE, and whether typed
// detection saw actual test work behind it. No field is derived from user
// prose or model output.
type TestSurfaceCandidate struct {
	// ID is the stable label "<runner>[/<framework>]@<rel-dir>".
	ID string `json:"id"`

	// Runner is one of the run_tests whitelist runner identifiers.
	Runner string `json:"runner"`

	// Framework refines a runner's execution protocol (for example Python
	// pytest/unittest or Java direct_main); empty when no refinement is needed.
	Framework string `json:"framework,omitempty"`

	// WorkingDir is the candidate root relative to the verification repo
	// root; "." means the root itself.
	WorkingDir string `json:"working_dir"`

	// Command is the canonical command template this candidate would run,
	// rendered for display and audit. Executors re-render at run time.
	Command string `json:"command,omitempty"`

	// Source is the repo-relative manifest path that justified this
	// candidate (e.g. "Makefile", "backend/pom.xml").
	Source string `json:"source,omitempty"`

	// MakeTarget is the detected Makefile test target for runner=make.
	MakeTarget string `json:"make_target,omitempty"`

	// DeclaredCoveragePaths are exact repo-relative files read or named by the
	// candidate's typed test entry. For Make this is a bounded static
	// expansion of the selected target's direct file prerequisites and
	// exact existing recipe arguments. Script-body string literals are not
	// declarations and are excluded.
	// The roster has no authority by itself. A successful command matching the
	// exact candidate and MakeTarget may use an exact member as bounded
	// declared-project-check evidence; it never grants directory- or
	// language-wide project-runner coverage.
	DeclaredCoveragePaths []string `json:"declared_coverage_paths,omitempty"`

	// DeclaredExecutionLanguageFamilies identifies the concrete language
	// runtime(s) invoked by a meta-runner candidate's selected test entry.
	// For example, a Make `check` target that directly invokes
	// `python3 tests/check_client.py` carries python here. The value is
	// compiled from the exact repository declaration, never from task/model
	// prose. It has no authority on its own: changed-path coverage requires a
	// successful matching command plus an exact DeclaredCoveragePaths member.
	DeclaredExecutionLanguageFamilies []VerificationLanguageFamily `json:"declared_execution_language_families,omitempty"`

	// HasTestSignal is the typed "this candidate has actual test work"
	// bit. Detection per runner family:
	//   - convention-scanning runners (go/python/node/ruby/swift/java):
	//     test-file conventions or python test infrastructure;
	//   - make: a declared check/test/tests target in the Makefile;
	//   - cmake/meson: a configured build directory;
	//   - runners without a convention scanner (rust/hvigor/cjpm): true,
	//     matching the executor's behaviour of always invoking them.
	HasTestSignal bool `json:"has_test_signal"`

	// Priority is the manifest priority from the detection table (lower
	// ranks earlier). Only a tiebreaker below HasTestSignal.
	Priority int `json:"priority"`
}

// TestSurface is the typed inventory of runnable verification candidates for
// one repository root. Candidates are ordered by the selection rule "runnable
// test work dominates manifest priority": HasTestSignal first, then manifest
// priority, then path depth, then path, then runner. SelectedID names the
// top-ranked candidate. The surface is computed deterministically from
// filesystem signals only and is safe input for hard gates.
type TestSurface struct {
	Candidates  []TestSurfaceCandidate `json:"candidates,omitempty"`
	SelectedID  string                 `json:"selected_id,omitempty"`
	GeneratedAt time.Time              `json:"generated_at"`
}

// ExecutedCommand records one verification command execution (or a typed
// non-execution outcome such as a synthetic no-tests pass) with provenance.
// Stored on ChangeReport so every attempt keeps durable command evidence for
// audit and replan handoff.
type ExecutedCommand struct {
	// InvocationID is assigned by the native executor, never by model input.
	// It joins this command to its leaf results without interpreting names.
	InvocationID string `json:"invocation_id,omitempty"`

	// Count-only observations do not grant any assertion or probe coverage.
	CallerCounts []CallerProcessCount `json:"caller_counts,omitempty"`

	Runner     string `json:"runner"`
	Framework  string `json:"framework,omitempty"`
	WorkingDir string `json:"working_dir,omitempty"`
	Suite      string `json:"suite,omitempty"`
	Command    string `json:"command,omitempty"`
	ExitCode   int    `json:"exit_code"`
	DurationMS int64  `json:"duration_ms,omitempty"`

	// ProbeExecution is a runner-produced terminal execution receipt. It is
	// absent from planner input and legacy reports; Command is display-only
	// for probes and must never substitute for this identity.
	ProbeExecution *VerificationProbeExecutionReceipt `json:"probe_execution,omitempty"`
	// ReviewedProbeReportID marks a reference to an earlier execution,
	// never a second process. The original receipt remains unchanged.
	ReviewedProbeReportID string `json:"reviewed_probe_report_id,omitempty"`

	// SourceCheckExecution is the source-check executor's receipt, separate
	// from synthetic aggregate verdicts. Missing/legacy receipts cannot prove
	// that any source path was checked. It is not part of planner input.
	SourceCheckExecution *SourceCheckExecutionReceipt `json:"source_check_execution,omitempty"`

	// CoveredPaths names the repo-relative changed source paths this
	// successful command authoritatively exercised. Ordinary project runners
	// derive it from the runner's typed language family plus WorkingDir. A
	// repository-declared meta runner may add only exact members of its bounded
	// DeclaredCoveragePaths roster after the exact candidate/target succeeds;
	// its driver language never authorizes other target paths. Source checks
	// and verification probes must also bind exact paths. It is produced by
	// Codrax and is never inferred from user text or model prose.
	CoveredPaths []string `json:"covered_paths,omitempty"`

	// Source is the typed provenance of the execution decision:
	// llm_choice | llm_framework_choice | verify_failure_handoff |
	// auto_detect | no_tests_escalation | runner_missing_escalation |
	// parser_error_fallback | *_verification_probe.
	// An impact-scoped narrowing of an explicit choice prefixes the
	// base value with "impact_scoped_" (impact_scoped_llm_choice |
	// impact_scoped_llm_framework_choice |
	// impact_scoped_verify_failure_handoff) — the scope narrowing is
	// system-side, the base provenance is preserved verbatim.
	// verify_failure_handoff marks a runner the system inherited from
	// the typed verify-failure handoff — never attribute it to the LLM.
	Source string `json:"source,omitempty"`

	// Outcome is the typed coarse result of this entry — one of the
	// ExecutedCommandOutcome* labels below (executed | synthetic_no_tests |
	// syntax_check_fallback | syntax_preflight | suite_skipped |
	// suite_continued | runner_missing | timeout | oom | cpu_limit |
	// parser_error | zero_tests | not_configured | probe_config_error |
	// expected_stdout_missing | expected_failure_observed |
	// expected_failure_not_observed | baseline_unavailable | failed). The set is
	// closed and total: producers write the constants through local data
	// flow only (census: internal/tool run_tests_outcome_census_test.go)
	// and every consumer switch enumerates every member explicitly
	// (census: executed_command_outcome_consumer_census_test.go).
	Outcome string `json:"outcome,omitempty"`

	// ReasonCode is a bounded typed subreason for the outcome, when the
	// coarse outcome needs more precise handoff evidence. It is populated
	// from runner/parser structured signals, never from model prose. A
	// main-snapshot baseline row (the three baseline Outcome members)
	// carries ONLY a code of the FOUR-member baseline family here —
	// verification_probe_baseline_expected_failure_observed |
	// verification_probe_baseline_expected_failure_not_observed |
	// verification_probe_baseline_unavailable (the inner probe ran on the
	// snapshot but produced no typed verdict) |
	// verification_probe_baseline_snapshot_unavailable (no main snapshot
	// existed to probe, fold-in round six — the last two both ride the
	// baseline_unavailable Outcome member). The family constants are
	// single-sourced in one const block of internal/tool/run_tests.go; the
	// inner probe's reason lives in BaselineProbeReasonCode (fold-in round
	// five, finding BB).
	ReasonCode string `json:"reason_code,omitempty"`

	// BaselineProbeReasonCode (fold-in round five, finding BB; append-only)
	// is the typed reason the inner probe reported when it ran against the
	// immutable main snapshot (verification_probe_module_not_found,
	// verification_probe_dependency_missing, verification_probe_exception,
	// …). It is a detail for the probe_baseline confidence lane only: it is
	// never read by the unavailable-reason, failed-command, failure-kind or
	// diagnostic classifiers, which read Outcome first. Empty on every
	// non-baseline row, and empty on a snapshot-unavailable baseline row
	// too — when no snapshot existed no inner probe ran, so there is no
	// inner reason to record (fold-in round six).
	BaselineProbeReasonCode string `json:"baseline_probe_reason_code,omitempty"`
}

// ExecutedCommand.Outcome labels — the single source for every producer in
// the run_tests tool (Execute's command rows, the supervisor overrides, the
// verification probes and their main-snapshot baselines) and for the
// consumers that key on them (ExecutedCommandFailed, the unavailable reason
// classifier, the proof ledger, the worktree-drift launched/infra rosters,
// makeResourceExhaustionReport, the render arms). Untyped string constants
// so the field and its cross-package comparisons keep their shape; the
// producer census binds the tool's writers to these names by local data
// flow, the consumer census binds every switch over Outcome to the full
// member list (AllExecutedCommandOutcomes).
const (
	ExecutedCommandOutcomeExecuted              = "executed"
	ExecutedCommandOutcomeSyntheticNoTests      = "synthetic_no_tests"
	ExecutedCommandOutcomeSyntaxCheckFallback   = "syntax_check_fallback"
	ExecutedCommandOutcomeSyntaxPreflight       = "syntax_preflight"
	ExecutedCommandOutcomeSuiteSkipped          = "suite_skipped"
	ExecutedCommandOutcomeSuiteContinued        = "suite_continued"
	ExecutedCommandOutcomeRunnerMissing         = "runner_missing"
	ExecutedCommandOutcomeTimeout               = "timeout"
	ExecutedCommandOutcomeOOM                   = "oom"
	ExecutedCommandOutcomeCPULimit              = "cpu_limit"
	ExecutedCommandOutcomeParserError           = "parser_error"
	ExecutedCommandOutcomeZeroTests             = "zero_tests"
	ExecutedCommandOutcomeNotConfigured         = "not_configured"
	ExecutedCommandOutcomeProbeConfigError      = "probe_config_error"
	ExecutedCommandOutcomeExpectedStdoutMissing = "expected_stdout_missing"
	// Main-snapshot baseline rows of an expects_baseline_failure probe
	// (fold-in round four, finding K): evidence records about the immutable
	// main snapshot, Source verification_probe_main_snapshot_baseline. They
	// are never a failed command (ExecutedCommandFailed is false for all
	// three) and never name a report failure kind or a diagnostic — their
	// meaning is carried by the probe_baseline verification-confidence lane
	// (observed ⇒ satisfied, not_observed ⇒ missing/warning, unavailable ⇒
	// missing/warning).
	//   - ExpectedFailureObserved: the probe failed on main as declared —
	//     the probe's DESIRED baseline result.
	//   - ExpectedFailureNotObserved: the probe also passed on main, so no
	//     regression authority was minted.
	//   - BaselineUnavailable: the main snapshot could not be probed.
	ExecutedCommandOutcomeExpectedFailureObserved    = "expected_failure_observed"
	ExecutedCommandOutcomeExpectedFailureNotObserved = "expected_failure_not_observed"
	ExecutedCommandOutcomeBaselineUnavailable        = "baseline_unavailable"
	// Failed (fold-in round five, finding CC): the patch-review lane. The
	// post-apply semantic patch review (orchestrator
	// patchReviewStructuralFailureReport) publishes one ExecutedCommand row
	// per structural hard block with this label — no process was launched,
	// the review itself is the failed verification step. It is always a
	// failed command, never an unavailable reason, never names a report
	// failure kind of its own (the report carries tests_failed), and its
	// diagnostic class is the patch-review category. Published wire bytes:
	// the label predates the closed set.
	ExecutedCommandOutcomeFailed = "failed"
)

// AllExecutedCommandOutcomes is the closed member list in declaration order.
// The consumer census pins that it names every declared
// ExecutedCommandOutcome* constant and that every switch over
// ExecutedCommand.Outcome enumerates each member explicitly.
func AllExecutedCommandOutcomes() []string {
	return []string{
		ExecutedCommandOutcomeExecuted,
		ExecutedCommandOutcomeSyntheticNoTests,
		ExecutedCommandOutcomeSyntaxCheckFallback,
		ExecutedCommandOutcomeSyntaxPreflight,
		ExecutedCommandOutcomeSuiteSkipped,
		ExecutedCommandOutcomeSuiteContinued,
		ExecutedCommandOutcomeRunnerMissing,
		ExecutedCommandOutcomeTimeout,
		ExecutedCommandOutcomeOOM,
		ExecutedCommandOutcomeCPULimit,
		ExecutedCommandOutcomeParserError,
		ExecutedCommandOutcomeZeroTests,
		ExecutedCommandOutcomeNotConfigured,
		ExecutedCommandOutcomeProbeConfigError,
		ExecutedCommandOutcomeExpectedStdoutMissing,
		ExecutedCommandOutcomeExpectedFailureObserved,
		ExecutedCommandOutcomeExpectedFailureNotObserved,
		ExecutedCommandOutcomeBaselineUnavailable,
		ExecutedCommandOutcomeFailed,
	}
}

// SortTestSurfaceCandidates orders candidates in place by the typed selection
// rule: HasTestSignal desc, manifest priority asc, path depth asc, working
// dir asc, runner asc. Deterministic and stable.
func SortTestSurfaceCandidates(cands []TestSurfaceCandidate) {
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].HasTestSignal != cands[j].HasTestSignal {
			return cands[i].HasTestSignal
		}
		if cands[i].Priority != cands[j].Priority {
			return cands[i].Priority < cands[j].Priority
		}
		di, dj := testSurfacePathDepth(cands[i].WorkingDir), testSurfacePathDepth(cands[j].WorkingDir)
		if di != dj {
			return di < dj
		}
		if cands[i].WorkingDir != cands[j].WorkingDir {
			return cands[i].WorkingDir < cands[j].WorkingDir
		}
		return cands[i].Runner < cands[j].Runner
	})
}

// NormalizeTestSurface sorts candidates by the selection rule, stamps
// GeneratedAt when zero, and aligns SelectedID with the top-ranked candidate
// when unset or stale.
func NormalizeTestSurface(surface TestSurface) TestSurface {
	SortTestSurfaceCandidates(surface.Candidates)
	if surface.GeneratedAt.IsZero() {
		surface.GeneratedAt = time.Now()
	}
	if len(surface.Candidates) == 0 {
		surface.SelectedID = ""
		return surface
	}
	if surface.SelectedID != "" {
		for _, c := range surface.Candidates {
			if c.ID == surface.SelectedID {
				return surface
			}
		}
	}
	surface.SelectedID = surface.Candidates[0].ID
	return surface
}

func testSurfacePathDepth(rel string) int {
	rel = strings.TrimSpace(rel)
	if rel == "" || rel == "." {
		return -1
	}
	return strings.Count(rel, "/")
}

func WriteTestSurfaceToFile(surface *TestSurface, path string) error {
	if surface == nil {
		return fmt.Errorf("WriteTestSurfaceToFile: nil surface")
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("WriteTestSurfaceToFile: empty path")
	}
	normalized := NormalizeTestSurface(*surface)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("WriteTestSurfaceToFile: mkdir %s: %w", filepath.Dir(path), err)
	}
	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("WriteTestSurfaceToFile: marshal: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("WriteTestSurfaceToFile: write %s: %w", path, err)
	}
	return nil
}

func LoadTestSurfaceFromFile(path string) (*TestSurface, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var surface TestSurface
	if err := json.Unmarshal(data, &surface); err != nil {
		return nil, fmt.Errorf("parse test surface %s: %w", path, err)
	}
	normalized := NormalizeTestSurface(surface)
	return &normalized, nil
}
