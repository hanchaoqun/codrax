package tool

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/types"
)

type verificationProbeRunResult struct {
	Report   *types.ChangeReport
	Output   string
	Commands []types.ExecutedCommand
	// Producer-owned output origin. Single-process results use index zero;
	// composed runners adjust it when adding prerequisite command receipts.
	OutputCommandIndex int
	// Private, per-invocation carry until the existing diagnostic producer
	// has run; never adds a diagnostic or changes a continuation decision.
	ExecutionObservations []types.VerificationProbeExecutionObservation
}

type pythonVerificationProbeStatus struct {
	Outcome           string `json:"outcome,omitempty"`
	Exception         string `json:"exception,omitempty"`
	ExitCode          int    `json:"exit_code,omitempty"`
	ProbeTopLevel     bool   `json:"probe_top_level,omitempty"`
	MissingExecutable string `json:"missing_executable,omitempty"`
}

type inlineVerificationProbeStatus struct {
	Outcome   string `json:"outcome,omitempty"`
	Exception string `json:"exception,omitempty"`
	ExitCode  int    `json:"exit_code,omitempty"`
}

const verificationProbeExceptionOutsideChangedLinesReasonCode = "verification_probe_exception_outside_changed_lines"
const verificationProbeLanguageTargetMismatchReasonCode = "verification_probe_language_target_mismatch"

var pythonTracebackFrameRE = regexp.MustCompile(`^\s*File "([^"]+)", line ([0-9]+), in .*$`)
var pythonModuleNotFoundRE = regexp.MustCompile(`(?m)ModuleNotFoundError:\s+No module named ['"]([^'"]+)['"]`)
var pythonCannotImportNameRE = regexp.MustCompile(`(?m)ImportError:\s+cannot import name ['"]([^'"]+)['"] from ['"]([^'"]+)['"]`)
var javascriptStackFrameRE = regexp.MustCompile(`(?m)(?:^|\s)at\s+(?:[^\s(]+\s+\()?([^()\s]+):([0-9]+):[0-9]+\)?`)
var rubyStackFrameRE = regexp.MustCompile(`(?m)^\s*([^:\n]+\.rb):([0-9]+):in\b`)
var goStackFrameRE = regexp.MustCompile(`(?m)^\s*([^:\n]+\.go):([0-9]+)(?:\s|\+)`)

const pythonVerificationProbeWrapper = `
import base64
import json
import os
import sys
import traceback

result_path = os.environ.get("CODRAX_VERIFICATION_PROBE_RESULT", "")
encoded = os.environ.get("CODRAX_VERIFICATION_PROBE_CODE", "")

def probe_top_level_exception(exc):
    frames = traceback.extract_tb(exc.__traceback__)
    if not frames:
        return False
    has_probe_frame = any(frame.filename == "<codrax_verification_probe>" for frame in frames)
    has_product_frame = any(frame.filename not in ("<string>", "<codrax_verification_probe>") for frame in frames)
    return bool(has_probe_frame and not has_product_frame)

def missing_subprocess_executable(exc):
    if not isinstance(exc, FileNotFoundError) or getattr(exc, "errno", None) != 2:
        return ""
    filename = getattr(exc, "filename", "")
    if not isinstance(filename, str) or not filename:
        return ""
    frames = traceback.extract_tb(exc.__traceback__)
    if not any(os.path.basename(frame.filename) == "subprocess.py" and frame.name == "_execute_child" for frame in frames):
        return ""
    return filename

def write_result(outcome, exception="", exit_code=0, probe_top_level=False, missing_executable=""):
    _codrax_target_observer.finish()
    if not result_path:
        return
    with open(result_path, "w", encoding="utf-8") as handle:
        json.dump({
            "outcome": outcome,
            "exception": exception,
            "exit_code": int(exit_code or 0),
            "probe_top_level": bool(probe_top_level),
            "missing_executable": missing_executable,
        }, handle, sort_keys=True)

try:
    source = base64.b64decode(encoded.encode("ascii")).decode("utf-8")
    ns = {"__name__": "__main__", "__file__": "<codrax_verification_probe>"}
    probe_code = compile(source, "<codrax_verification_probe>", "exec")
    _codrax_target_observer.probe_code = probe_code
    exec(probe_code, ns, ns)
except AssertionError as exc:
    traceback.print_exc()
    write_result("assertion_failed", exc.__class__.__name__, 1)
    sys.exit(1)
except SystemExit as exc:
    code = exc.code
    exit_code = code if isinstance(code, int) else (0 if code is None else 1)
    write_result("passed" if exit_code == 0 else "system_exit", exc.__class__.__name__, exit_code)
    raise
except (ImportError, ModuleNotFoundError) as exc:
    traceback.print_exc()
    write_result("import_error", exc.__class__.__name__, 1)
    sys.exit(1)
except SyntaxError as exc:
    traceback.print_exc()
    write_result("syntax_error", exc.__class__.__name__, 1)
    sys.exit(1)
except FileNotFoundError as exc:
    traceback.print_exc()
    missing_executable = missing_subprocess_executable(exc)
    if missing_executable:
        write_result("dependency_unavailable", exc.__class__.__name__, 1, probe_top_level_exception(exc), missing_executable)
    else:
        write_result("exception", exc.__class__.__name__, 1, probe_top_level_exception(exc))
    sys.exit(1)
except BaseException as exc:
    traceback.print_exc()
    write_result("exception", exc.__class__.__name__, 1, probe_top_level_exception(exc))
    sys.exit(1)
else:
    write_result("passed", "", 0)
`

const javascriptVerificationProbeWrapper = `
(() => {
const fs = require("fs");
const vm = require("vm");
// Keep runner bindings private, including globals used after the probe runs.
// The probe still executes as a script and may declare these same names.
const { Buffer, console, process, JSON, Number, String } = globalThis;

const resultPath = process.env.CODRAX_VERIFICATION_PROBE_RESULT || "";
const encoded = process.env.CODRAX_VERIFICATION_PROBE_CODE || "";

function writeResult(outcome, exception, exitCode) {
  if (!resultPath) return;
  fs.writeFileSync(resultPath, JSON.stringify({
    outcome: outcome || "",
    exception: exception || "",
    exit_code: Number(exitCode || 0)
  }));
}

try {
  const source = Buffer.from(encoded, "base64").toString("utf8");
  vm.runInThisContext(source, {filename: "<codrax_verification_probe>"});
  writeResult("passed", "", 0);
} catch (err) {
  if (err && err.stack) {
    console.error(err.stack);
  } else {
    console.error(String(err));
  }
  const name = err && err.name ? String(err.name) : "Error";
  if (name === "AssertionError") {
    writeResult("assertion_failed", name, 1);
  } else if (name === "SyntaxError") {
    writeResult("syntax_error", name, 1);
  } else if (name === "ReferenceError") {
    writeResult("reference_error", name, 1);
  } else if (err && err.code === "MODULE_NOT_FOUND") {
    writeResult("import_error", name, 1);
  } else {
    writeResult("exception", name, 1);
  }
  process.exit(1);
}
})();
`

const rubyVerificationProbeWrapper = `
# Runner locals and its writer stay private; probe code keeps the main binding.
-> do
require "base64"
require "json"

result_path = ENV.fetch("CODRAX_VERIFICATION_PROBE_RESULT", "")
encoded = ENV.fetch("CODRAX_VERIFICATION_PROBE_CODE", "")
write_file = File.method(:write)
encode_json = JSON.method(:generate)
report_warning = Kernel.method(:warn)
exit_runner = Kernel.method(:exit)
reraise = Kernel.method(:raise)

write_result = ->(outcome, exception="", exit_code=0) do
  next if result_path.empty?
  write_file.call(result_path, encode_json.call({
    "outcome" => outcome.to_s,
    "exception" => exception.to_s,
    "exit_code" => exit_code.to_i,
  }))
end

begin
  source = Base64.decode64(encoded)
  eval(source, TOPLEVEL_BINDING, "<codrax_verification_probe>")
rescue SystemExit => e
  write_result.call(e.status.to_i == 0 ? "passed" : "system_exit", e.class.name, e.status.to_i)
  reraise.call(e)
rescue SyntaxError => e
  report_warning.call(e.full_message)
  write_result.call("syntax_error", e.class.name, 1)
  exit_runner.call(1)
rescue LoadError => e
  report_warning.call(e.full_message)
  write_result.call("import_error", e.class.name, 1)
  exit_runner.call(1)
rescue Exception => e
  report_warning.call(e.full_message)
  outcome = e.class.name == "AssertionError" ? "assertion_failed" : "exception"
  write_result.call(outcome, e.class.name, 1)
  exit_runner.call(1)
else
  write_result.call("passed", "", 0)
end
end.call
`

func runPlanVerificationProbes(ctx *types.BusContext, source string) (*verificationProbeRunResult, bool) {
	if ctx == nil || ctx.Mutable == nil {
		return nil, false
	}
	plan := ctx.Mutable.ChangePlan()
	probes := types.ChangePlanVerificationProbes(plan)
	if plan == nil || len(probes) == 0 {
		return nil, false
	}
	var (
		results      []types.TestResult
		outputs      []string
		commands     []types.ExecutedCommand
		diags        []types.VerificationDiagnostic
		observations []types.VerificationProbeExecutionObservation
	)
	review := claimProbeReview(ctx, source)
	reviewedBaselines := make(map[string]types.ExecutedCommand)
	blocked := 0
	for _, probe := range probes {
		res, mismatch := verificationProbeLanguageTargetMismatchResult(ctx, plan, probe, source)
		if !mismatch {
			var reviewed bool
			res, reviewed = review.execution(ctx, plan, probe, source, reviewedBaselines)
			if !reviewed {
				res = runSingleVerificationProbe(ctx, probe, source)
			}
		}
		retainVerificationProbeExecutionOutput(ctx, plan.ID, probe, &res)
		if res.Report.FailureReasonCode == callerBudgetConsumed {
			blocked++
		}
		observations = types.MergeVerificationProbeExecutionObservations(observations, res.ExecutionObservations)
		results = append(results, res.Report.TestResults...)
		diags = append(diags, res.Report.VerificationDiagnostics...)
		if strings.TrimSpace(res.Output) != "" {
			outputs = append(outputs, res.Output)
		} else if strings.TrimSpace(res.Report.FailureSummary) != "" && !res.Report.Passed {
			outputs = append(outputs, res.Report.FailureSummary)
		} else {
			outputs = append(outputs, "")
		}
		commands = append(commands, res.Commands...)
	}
	passed := true
	var failureKind types.FailureKind
	failureReasonCode := ""
	for _, result := range results {
		if !result.Passed {
			passed = false
			break
		}
	}
	if !passed {
		failureKind = types.FailureKindTestsFailed
		for _, cmd := range commands {
			// Total over the closed ExecutedCommandOutcome set (consumer
			// census): only the verdict-override labels rename the kind.
			switch cmd.Outcome {
			case types.ExecutedCommandOutcomeRunnerMissing:
				failureKind = types.FailureKindRunnerMissing
			case types.ExecutedCommandOutcomeParserError:
				failureKind = types.FailureKindParserError
			case types.ExecutedCommandOutcomeTimeout:
				failureKind = types.FailureKindTimeout
			case types.ExecutedCommandOutcomeOOM:
				failureKind = types.FailureKindOOM
			case types.ExecutedCommandOutcomeCPULimit:
				failureKind = types.FailureKindCPULimit
			case "", types.ExecutedCommandOutcomeExecuted, types.ExecutedCommandOutcomeSyntheticNoTests,
				types.ExecutedCommandOutcomeSyntaxCheckFallback, types.ExecutedCommandOutcomeSyntaxPreflight,
				types.ExecutedCommandOutcomeSuiteSkipped, types.ExecutedCommandOutcomeSuiteContinued,
				types.ExecutedCommandOutcomeZeroTests, types.ExecutedCommandOutcomeNotConfigured,
				types.ExecutedCommandOutcomeProbeConfigError, types.ExecutedCommandOutcomeExpectedStdoutMissing,
				types.ExecutedCommandOutcomeExpectedFailureObserved, types.ExecutedCommandOutcomeExpectedFailureNotObserved,
				types.ExecutedCommandOutcomeBaselineUnavailable, types.ExecutedCommandOutcomeFailed:
				// The kind stays tests_failed (or the reason code decides).
			default:
				// Unknown label (not a member; the census pins every member above).
			}
			if failureReasonCode == "" && strings.TrimSpace(cmd.ReasonCode) != "" {
				failureReasonCode = strings.TrimSpace(cmd.ReasonCode)
			}
			if failureKind != types.FailureKindTestsFailed {
				break
			}
		}
	}
	if blocked > 0 && blocked == countFailed(results) && failureKind == types.FailureKindTestsFailed {
		// No comparator ran for a blocked probe. Preserve real failures,
		// but don't invent an assertion failure on a no-suite worktree.
		failureKind, failureReasonCode = types.FailureKindVerificationIncomplete, callerBudgetConsumed
	}
	if !passed && failureKind == types.FailureKindTestsFailed {
		observed := modelProbeComparatorDiagnostics(results, source)
		// This is an auxiliary evidence artifact, not an inline-preview
		// optimization. Small failures need a durable reference too, and a
		// failed artifact write must never change the actual test verdict.
		if len(observed) > 0 {
			ref := StoreBlobArtifact(ctx.WorkDir, "run_tests", "verification-probe-failure-"+plan.ID+".txt", renderVerificationProbeOutput(probes, outputs))
			for i := range observed {
				for j := range observed[i].FailureObservations {
					observed[i].FailureObservations[j].OutputRef = ref
				}
			}
		}
		diags = append(diags, observed...)
	}
	commands = append(commands, runProbeBaselines(ctx, reviewedBaselines)...)
	summary := ""
	if !passed {
		summary = strings.TrimSpace(strings.Join(outputs, "\n\n"))
		if summary == "" {
			summary = "verification probe failed"
		}
	}
	report := &types.ChangeReport{
		PlanID:                  plan.ID,
		TestResults:             results,
		Passed:                  passed,
		FailureKind:             failureKind,
		FailureReasonCode:       failureReasonCode,
		FailureSummary:          summary,
		ExecutedCommands:        append([]types.ExecutedCommand(nil), commands...),
		VerificationDiagnostics: append([]types.VerificationDiagnostic(nil), diags...),
	}
	// Canceled probes have no completed assertion row. Do not turn an empty
	// (or previously successful) aggregate into a new passing verification.
	markVerificationInterrupted(ctx.Context().Err(), report)
	report.EnsureVerificationStatus()
	// This report can be merged into a later suite run. Don't persist a
	// missing project witness before that suite has had a chance to run.
	report.VerificationConfidence = verificationConfidenceRecords(plan, report, nil)
	return &verificationProbeRunResult{
		Report:                report,
		Output:                renderVerificationProbeOutput(probes, outputs),
		Commands:              commands,
		ExecutionObservations: observations,
	}, true
}

func modelProbeComparatorDiagnostics(results []types.TestResult, source string) []types.VerificationDiagnostic {
	var out []types.VerificationDiagnostic
	for _, result := range results {
		if result.Passed || !strings.HasPrefix(strings.TrimSpace(result.Suite), "verification_probe/") {
			continue
		}
		out = append(out, types.VerificationDiagnostic{
			Source:     strings.TrimSpace(source),
			Category:   "probe_comparator_authority",
			Severity:   "warning",
			ReasonCode: "model_authored_probe_comparator_unverified",
			Runner:     "verification_probe",
			Framework:  strings.TrimPrefix(strings.TrimSpace(result.Suite), "verification_probe/"),
			Outcome:    "observed_failure",
			Detail:     "probe execution failure was observed; its model-authored expected comparator requires typed-contract or existing-test corroboration before it can prove a production defect",
			FailureObservations: []types.VerificationFailureObservation{{
				AssertionID: result.AssertionID, Suite: result.Suite, FailureDetail: result.FailureDetail,
			}},
		})
	}
	return out
}

// verificationProbeLanguageTargetMismatchResult keeps an inline probe from
// executing under a runtime that cannot exercise the exact changed source
// path it claims. The decision uses only schema-typed language, exact path:
// refs and extension-derived source families. Bare symbols remain ambiguous
// and are deliberately left to the ordinary executor/coverage rules.
//
// This is a non-authoritative probe-authoring diagnostic, not evidence that
// changed production failed. run_tests may therefore continue to an
// independently discovered typed project test surface.
func verificationProbeLanguageTargetMismatchResult(
	ctx *types.BusContext,
	plan *types.ChangePlan,
	probe types.VerificationProbe,
	source string,
) (verificationProbeRunResult, bool) {
	if ctx == nil || plan == nil {
		return verificationProbeRunResult{}, false
	}
	probeFamilies := sourceVerificationLanguageFamilies(
		types.VerificationProbeDirectSourceFamilies(probe.Language),
	)
	if len(probeFamilies) == 0 {
		return verificationProbeRunResult{}, false
	}
	targets, targetFamilies := recognizedChangedSourcePaths(
		types.ChangePlanVerificationTargetPaths(plan, ctx.Mutable.WriteWorkflowRun()),
	)
	if len(targets) == 0 {
		return verificationProbeRunResult{}, false
	}
	targetSet := repoPathKeySet(targets)
	var matchedExact []string
	for _, ref := range probe.ChangedSymbolRefs {
		ref = strings.TrimSpace(ref)
		if !strings.HasPrefix(ref, "path:") {
			continue
		}
		path := cleanRepoRelPath(strings.TrimPrefix(ref, "path:"))
		canonical, ok := targetSet[strings.ToLower(path)]
		if !ok {
			continue
		}
		matchedExact = appendUniqueRepoPath(matchedExact, canonical)
		if verificationLanguageFamiliesIntersect(targetFamilies[canonical], probeFamilies) {
			return verificationProbeRunResult{}, false
		}
	}
	if len(matchedExact) == 0 {
		return verificationProbeRunResult{}, false
	}

	id := strings.TrimSpace(probe.ID)
	if id == "" {
		id = "probe"
	}
	lang, ok := normalizeVerificationProbeLanguage(probe.Language)
	if !ok {
		lang = strings.ToLower(strings.TrimSpace(probe.Language))
	}
	if lang == "" {
		lang = defaultVerificationProbeLanguage
	}
	workingDir := filepath.ToSlash(filepath.Clean(strings.TrimSpace(probe.WorkingDir)))
	if workingDir == "" {
		workingDir = "."
	}
	detail := fmt.Sprintf(
		"verification probe %q declares language %q but its exact changed path refs %s have incompatible source language families; the probe was not executed and cannot sign target behavior",
		id, lang, strings.Join(matchedExact, ", "),
	)
	command := types.ExecutedCommand{
		Runner:     "verification_probe",
		Framework:  lang,
		WorkingDir: workingDir,
		Source:     source,
		Outcome:    types.ExecutedCommandOutcomeProbeConfigError,
		ReasonCode: verificationProbeLanguageTargetMismatchReasonCode,
	}
	diagnostic := types.VerificationDiagnostic{
		Source:     source,
		Category:   "probe_authoring",
		Severity:   "warning",
		ReasonCode: verificationProbeLanguageTargetMismatchReasonCode,
		Runner:     command.Runner,
		Framework:  lang,
		WorkingDir: workingDir,
		Outcome:    command.Outcome,
		Detail:     detail,
	}
	return verificationProbeRunResult{
		Report: &types.ChangeReport{
			TestResults: []types.TestResult{{
				Kind:          types.TestResultKindUnit,
				AssertionID:   id,
				Suite:         "verification_probe/" + lang,
				Passed:        false,
				FailureDetail: detail,
			}},
			Passed:                  false,
			FailureKind:             types.FailureKindParserError,
			FailureReasonCode:       verificationProbeLanguageTargetMismatchReasonCode,
			FailureSummary:          detail,
			ExecutedCommands:        []types.ExecutedCommand{command},
			VerificationDiagnostics: []types.VerificationDiagnostic{diagnostic},
		},
		Output:   detail,
		Commands: []types.ExecutedCommand{command},
	}, true
}

func runSingleVerificationProbe(ctx *types.BusContext, probe types.VerificationProbe, source string) (result verificationProbeRunResult) {
	defer func() {
		if err := ctx.Context().Err(); err != nil {
			if result.Report == nil {
				result.Report = &types.ChangeReport{}
			}
			// This invocation did not complete under an active caller. Preserve
			// actual process receipts/output, but do not mint an assertion or a
			// baseline defect witness from interruption (including a canceled
			// process whose wrapper had already written a partial status file).
			result.Report.TestResults = nil
			markVerificationInterrupted(err, result.Report)
			result.Report.EnsureVerificationStatus()
		}
	}()
	if ctx.Context().Err() != nil {
		return result
	}
	id := strings.TrimSpace(probe.ID)
	if id == "" {
		id = "probe"
	}
	lang, ok := normalizeVerificationProbeLanguage(probe.Language)
	if !ok {
		lang = strings.ToLower(strings.TrimSpace(probe.Language))
		if lang == "" {
			lang = defaultVerificationProbeLanguage
		}
	}
	wd, rel, dirErr := resolveVerificationProbeWorkingDir(ctx.RepoRoot, probe.WorkingDir, lang)
	if dirErr != nil {
		detail := dirErr.Error()
		return verificationProbeRunResult{
			Report: &types.ChangeReport{
				TestResults: []types.TestResult{{
					Kind:          types.TestResultKindUnit,
					AssertionID:   id,
					Suite:         "verification_probe/" + lang,
					Passed:        false,
					FailureDetail: detail,
				}},
				Passed:         false,
				FailureKind:    types.FailureKindTestsFailed,
				FailureSummary: detail,
			},
			Output: detail,
			Commands: []types.ExecutedCommand{{
				Runner:     "verification_probe",
				Framework:  lang,
				WorkingDir: rel,
				Source:     source,
				Outcome:    types.ExecutedCommandOutcomeProbeConfigError,
			}},
		}
	}
	switch lang {
	case "python":
		if source != verificationProbeBaselineSource {
			if detail := spentCallerConflict(ctx, probe); detail != "" {
				blocked := verificationProbeConfigError(id, lang, rel, source, detail)
				blocked.Commands[0].ReasonCode = callerBudgetConsumed
				blocked.Report.FailureKind = types.FailureKindVerificationIncomplete
				blocked.Report.FailureReasonCode = callerBudgetConsumed
				return blocked
			}
		}
		return runPythonVerificationProbe(ctx, probe, id, wd, rel, source)
	case "javascript":
		return runJavaScriptVerificationProbe(ctx, probe, id, wd, rel, source)
	case "ruby":
		return runRubyVerificationProbe(ctx, probe, id, wd, rel, source)
	case "java":
		return runJavaVerificationProbe(ctx, probe, id, wd, rel, source)
	case "go":
		return runGoVerificationProbe(ctx, probe, id, wd, rel, source)
	default:
		detail := fmt.Sprintf("verification probe %q has unsupported language %q", id, probe.Language)
		return verificationProbeRunResult{
			Report: &types.ChangeReport{
				TestResults: []types.TestResult{{
					Kind:          types.TestResultKindUnit,
					AssertionID:   id,
					Suite:         "verification_probe/" + lang,
					Passed:        false,
					FailureDetail: detail,
				}},
				Passed:         false,
				FailureKind:    types.FailureKindTestsFailed,
				FailureSummary: detail,
			},
			Output: detail,
			Commands: []types.ExecutedCommand{{
				Runner:     "verification_probe",
				Framework:  lang,
				WorkingDir: rel,
				Source:     source,
				Outcome:    types.ExecutedCommandOutcomeProbeConfigError,
			}},
		}
	}
}

// The caller context is a typed execution boundary, not a diagnosis of the
// product. Existing unavailable/timeout categories suffice; no new assertion,
// command outcome, or model-authored field is introduced.
func markVerificationInterrupted(err error, report *types.ChangeReport) {
	if err == nil || report == nil {
		return
	}
	report.Passed = false
	report.FailureKind = types.FailureKindVerificationIncomplete
	report.FailureReasonCode = "verification_canceled"
	report.FailureSummary = "Verification was canceled by its caller; the interrupted execution establishes neither a successful check nor a reproduced product defect."
	if errors.Is(err, context.DeadlineExceeded) {
		report.FailureKind = types.FailureKindTimeout
		report.FailureReasonCode = "verification_deadline_exceeded"
		report.FailureSummary = "The caller deadline interrupted verification before a complete result was available."
	}
}

func runJavaScriptVerificationProbe(ctx *types.BusContext, probe types.VerificationProbe, id, wd, rel, source string) verificationProbeRunResult {
	statusPath := newVerificationProbeStatusPath()
	if statusPath != "" {
		defer os.Remove(statusPath)
	}
	execCtx, cmd, timeout, cancel := newVerificationProbeCommand("node", []string{"-e", javascriptVerificationProbeWrapper}, wd, "node", ctx, probe, statusPath)
	defer cancel()
	return runExternalVerificationProbe(ctx, probe, externalVerificationProbeInput{
		ID:          id,
		Language:    "javascript",
		Command:     cmd,
		ExecCtx:     execCtx,
		Timeout:     timeout,
		StatusPath:  statusPath,
		WorkingDir:  rel,
		Source:      source,
		CommandText: "node -e <verification_probe:" + id + ">",
	})
}

func runRubyVerificationProbe(ctx *types.BusContext, probe types.VerificationProbe, id, wd, rel, source string) verificationProbeRunResult {
	statusPath := newVerificationProbeStatusPath()
	if statusPath != "" {
		defer os.Remove(statusPath)
	}
	execCtx, cmd, timeout, cancel := newVerificationProbeCommand("ruby", []string{"-e", rubyVerificationProbeWrapper}, wd, "ruby", ctx, probe, statusPath)
	defer cancel()
	return runExternalVerificationProbe(ctx, probe, externalVerificationProbeInput{
		ID:          id,
		Language:    "ruby",
		Command:     cmd,
		ExecCtx:     execCtx,
		Timeout:     timeout,
		StatusPath:  statusPath,
		WorkingDir:  rel,
		Source:      source,
		CommandText: "ruby -e <verification_probe:" + id + ">",
	})
}

func runJavaVerificationProbe(ctx *types.BusContext, probe types.VerificationProbe, id, wd, rel, source string) verificationProbeRunResult {
	tmpDir, err := createVerificationProbeTempDir(ctx.RepoRoot, "java")
	if err != nil {
		detail := fmt.Sprintf("verification probe %q could not create temp Java source directory: %v", id, err)
		return verificationProbeConfigError(id, "java", rel, source, detail)
	}
	defer os.RemoveAll(tmpDir)
	unit := prepareJavaProbeSourceUnit(ctx.Context(), probe.Code)
	sourcePath := filepath.Join(tmpDir, unit.FileName)
	sourceCode := unit.Source
	generatedSourceDigest := verificationProbeExecutionDigest(sourceCode)
	mainClass := unit.MainClass
	if err := os.WriteFile(sourcePath, []byte(sourceCode), 0o600); err != nil {
		detail := fmt.Sprintf("verification probe %q could not write temp Java source: %v", id, err)
		return verificationProbeConfigError(id, "java", rel, source, detail)
	}

	classPath := javaVerificationProbeClassPath(ctx.RepoRoot, wd, tmpDir)
	sourcePathArg := javaVerificationProbeSourcePath(ctx.RepoRoot, wd)
	javacArgs := []string{"-encoding", "UTF-8", "-cp", classPath, "-sourcepath", sourcePathArg, "-d", tmpDir, sourcePath}
	compileCtx, compileCmd, compileTimeout, compileCancel := newVerificationProbeCommand("javac", javacArgs, wd, "java", ctx, probe, "")
	compileStart := time.Now()
	compileOutput, compileExit, compileDuration, compileExitKind, compileErr := runVerificationProbeCommand(compileCtx, compileCmd, compileTimeout)
	compileReceipt := verificationProbeExecutionReceipt(ctx, probe, compileCmd, compileTimeout, compileStart, compileErr, verificationProbeInvocationRoles{
		Paths: map[string]string{tmpDir: "probe_output", sourcePath: "probe_source"}, PathListArgs: map[int]bool{4: true, 6: true}, GeneratedSourceSHA256: generatedSourceDigest,
	})
	compileCancel()
	if compileErr != nil {
		outcome := types.ExecutedCommandOutcomeParserError
		failureKind := types.FailureKindParserError
		reasonCode := "verification_probe_java_compile_error"
		if verificationProbeRunnerMissing("javac", compileErr, compileOutput) || javaRuntimeMissingOutput(compileOutput) {
			outcome = types.ExecutedCommandOutcomeRunnerMissing
			failureKind = types.FailureKindRunnerMissing
			reasonCode = "verification_probe_runner_missing"
		}
		switch compileExitKind {
		case SupervisedExitTimeout:
			outcome = types.ExecutedCommandOutcomeTimeout
			failureKind = types.FailureKindTimeout
			reasonCode = ""
		case SupervisedExitOOM:
			outcome = types.ExecutedCommandOutcomeOOM
			failureKind = types.FailureKindOOM
			reasonCode = ""
		case SupervisedExitCPULimit:
			outcome = types.ExecutedCommandOutcomeCPULimit
			failureKind = types.FailureKindCPULimit
			reasonCode = ""
		}
		detail := strings.TrimSpace(compileOutput)
		if detail == "" {
			detail = fmt.Sprintf("verification probe %q javac exited with code %d", id, compileExit)
		}
		detail = stdoutHead(detail, 4000)
		logging.Info("[run_tests] verification_probe id=%s lang=java cwd=%s compile_outcome=%s exit=%d duration=%v",
			id, rel, outcome, compileExit, compileDuration)
		return verificationProbeRunResult{
			Report: &types.ChangeReport{
				TestResults: []types.TestResult{{
					Kind:          types.TestResultKindUnit,
					AssertionID:   id,
					Suite:         "verification_probe/java",
					Passed:        false,
					Duration:      compileDuration,
					FailureDetail: detail,
				}},
				Passed:            false,
				FailureKind:       failureKind,
				FailureReasonCode: reasonCode,
				FailureSummary:    detail,
			},
			Output: compileOutput,
			Commands: []types.ExecutedCommand{{
				Runner:         "verification_probe",
				Framework:      "java",
				WorkingDir:     rel,
				Command:        "javac <verification_probe:" + id + ">",
				ExitCode:       compileExit,
				DurationMS:     compileDuration.Milliseconds(),
				Source:         source,
				Outcome:        outcome,
				ReasonCode:     reasonCode,
				ProbeExecution: compileReceipt,
			}},
		}
	}

	if mainClass == "" {
		// javac owns compilation validity; entry-point ambiguity is a separate
		// execution configuration observation, never an emit-time syntax gate.
		res := verificationProbeConfigError(id, "java", rel, source, unit.Issue)
		res.Commands = append([]types.ExecutedCommand{{
			Runner: "verification_probe", Framework: "java", WorkingDir: rel,
			Command: "javac <verification_probe:" + id + ">", ExitCode: compileExit,
			DurationMS: compileDuration.Milliseconds(), Source: source,
			Outcome: types.ExecutedCommandOutcomeExecuted, ProbeExecution: compileReceipt,
		}}, res.Commands...)
		res.OutputCommandIndex++
		return res
	}
	runCtx, runCmd, timeout, runCancel := newVerificationProbeCommand("java", []string{"-ea", "-cp", classPath, mainClass}, wd, "java", ctx, probe, "")
	defer runCancel()
	res := runExternalVerificationProbe(ctx, probe, externalVerificationProbeInput{
		ID:            id,
		Language:      "java",
		Command:       runCmd,
		ExecCtx:       runCtx,
		Timeout:       timeout,
		WorkingDir:    rel,
		Source:        source,
		CommandText:   "java -ea <verification_probe:" + id + ">",
		IdentityRoles: verificationProbeInvocationRoles{Paths: map[string]string{tmpDir: "probe_output"}, PathListArgs: map[int]bool{3: true}, GeneratedSourceSHA256: generatedSourceDigest},
	})
	res.Commands = append([]types.ExecutedCommand{{
		Runner:         "verification_probe",
		Framework:      "java",
		WorkingDir:     rel,
		Command:        "javac <verification_probe:" + id + ">",
		ExitCode:       compileExit,
		DurationMS:     compileDuration.Milliseconds(),
		Source:         source,
		Outcome:        types.ExecutedCommandOutcomeExecuted,
		ProbeExecution: compileReceipt,
	}}, res.Commands...)
	res.OutputCommandIndex++ // Output still belongs to java, not the prepended javac.
	return res
}

func runGoVerificationProbe(ctx *types.BusContext, probe types.VerificationProbe, id, wd, rel, source string) verificationProbeRunResult {
	if _, testNames, ok := goSamePackageTestProbe(probe.Code); ok {
		return runGoSamePackageTestVerificationProbe(ctx, probe, id, testNames, wd, rel, source)
	}
	tmp, cleanup, err := createGoVerificationProbeTemp(ctx.RepoRoot)
	if err != nil {
		detail := fmt.Sprintf("verification probe %q could not create temp Go source: %v", id, err)
		return verificationProbeConfigError(id, "go", rel, source, detail)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.WriteString(probe.Code); err != nil {
		_ = tmp.Close()
		cleanup()
		detail := fmt.Sprintf("verification probe %q could not write temp Go source: %v", id, err)
		return verificationProbeConfigError(id, "go", rel, source, detail)
	}
	_ = tmp.Close()
	defer cleanup()
	execCtx, cmd, timeout, cancel := newVerificationProbeCommand("go", []string{"run", tmpPath}, wd, "go", ctx, probe, "")
	defer cancel()
	return runExternalVerificationProbe(ctx, probe, externalVerificationProbeInput{
		ID:            id,
		Language:      "go",
		Command:       cmd,
		ExecCtx:       execCtx,
		Timeout:       timeout,
		WorkingDir:    rel,
		Source:        source,
		CommandText:   "go run <verification_probe:" + id + ">",
		IdentityRoles: verificationProbeInvocationRoles{Paths: map[string]string{tmpPath: "probe_source"}},
	})
}

func runGoSamePackageTestVerificationProbe(ctx *types.BusContext, probe types.VerificationProbe, id string, testNames []string, wd, rel, source string) verificationProbeRunResult {
	overlayPath, cleanup, err := createGoSamePackageTestProbeOverlay(ctx.RepoRoot, wd, probe.Code)
	if err != nil {
		detail := fmt.Sprintf("verification probe %q could not create Go same-package test overlay: %v", id, err)
		return verificationProbeConfigError(id, "go", rel, source, detail)
	}
	defer cleanup()
	testPatterns := make([]string, 0, len(testNames))
	for _, name := range testNames {
		testPatterns = append(testPatterns, regexp.QuoteMeta(name))
	}
	execCtx, cmd, timeout, cancel := newVerificationProbeCommand(
		"go",
		[]string{"test", "-v", "-count=1", "-overlay", overlayPath, "-run", "^(?:" + strings.Join(testPatterns, "|") + ")$", "."},
		wd,
		"go",
		ctx,
		probe,
		"",
	)
	defer cancel()
	return runExternalVerificationProbe(ctx, probe, externalVerificationProbeInput{
		ID:            id,
		Language:      "go",
		Command:       cmd,
		ExecCtx:       execCtx,
		Timeout:       timeout,
		WorkingDir:    rel,
		Source:        source,
		CommandText:   "go test <same-package-verification_probe:" + id + ">",
		IdentityRoles: verificationProbeInvocationRoles{Paths: map[string]string{overlayPath: "probe_overlay"}},
	})
}

func createGoSamePackageTestProbeOverlay(repoRoot, wd, code string) (string, func(), error) {
	base := ""
	if strings.TrimSpace(repoRoot) != "" {
		base = filepath.Join(repoRoot, ".codrax", "tmp", "verification-probes")
		if err := os.MkdirAll(base, 0o700); err != nil {
			base = ""
		}
	}
	backing, err := os.CreateTemp(base, "same-package-probe-*.go")
	if err != nil {
		return "", func() {}, err
	}
	cleanupPaths := []string{backing.Name()}
	cleanup := func() {
		for _, path := range cleanupPaths {
			_ = os.Remove(path)
		}
	}
	if _, err := backing.WriteString(code); err != nil {
		_ = backing.Close()
		cleanup()
		return "", func() {}, err
	}
	if err := backing.Close(); err != nil {
		cleanup()
		return "", func() {}, err
	}
	wdAbs, err := filepath.Abs(wd)
	if err != nil {
		cleanup()
		return "", func() {}, err
	}
	virtualName := "zz_codrax_" + strings.TrimSuffix(filepath.Base(backing.Name()), ".go") + "_test.go"
	virtualPath := filepath.Join(wdAbs, virtualName)
	overlay, err := os.CreateTemp(base, "same-package-overlay-*.json")
	if err != nil {
		cleanup()
		return "", func() {}, err
	}
	cleanupPaths = append(cleanupPaths, overlay.Name())
	payload, err := json.Marshal(struct {
		Replace map[string]string `json:"Replace"`
	}{Replace: map[string]string{virtualPath: backing.Name()}})
	if err != nil {
		_ = overlay.Close()
		cleanup()
		return "", func() {}, err
	}
	if _, err := overlay.Write(payload); err != nil {
		_ = overlay.Close()
		cleanup()
		return "", func() {}, err
	}
	if err := overlay.Close(); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return overlay.Name(), cleanup, nil
}

func createGoVerificationProbeTemp(repoRoot string) (*os.File, func(), error) {
	base := ""
	if strings.TrimSpace(repoRoot) != "" {
		base = filepath.Join(repoRoot, ".codrax", "tmp", "verification-probes")
		if err := os.MkdirAll(base, 0o700); err != nil {
			base = ""
		}
	}
	if base == "" {
		f, err := os.CreateTemp("", "codrax-verification-probe-*.go")
		if err != nil {
			return nil, func() {}, err
		}
		return f, func() { _ = os.Remove(f.Name()) }, nil
	}
	f, err := os.CreateTemp(base, "probe-*.go")
	if err != nil {
		return nil, func() {}, err
	}
	return f, func() { _ = os.Remove(f.Name()) }, nil
}

func createVerificationProbeTempDir(repoRoot, language string) (string, error) {
	language = strings.TrimSpace(language)
	if language == "" {
		language = "probe"
	}
	base := ""
	if strings.TrimSpace(repoRoot) != "" {
		base = filepath.Join(repoRoot, ".codrax", "tmp", "verification-probes")
		if err := os.MkdirAll(base, 0o700); err != nil {
			base = ""
		}
	}
	if base == "" {
		return os.MkdirTemp("", "codrax-verification-probe-"+language+"-*")
	}
	return os.MkdirTemp(base, language+"-*")
}

func runPythonVerificationProbe(ctx *types.BusContext, probe types.VerificationProbe, id, wd, rel, source string) verificationProbeRunResult {
	before := beginProbeTree(ctx, probe, source)
	// A baseline runs on the old tree, not on the applied new-side lines.
	var targetObservation *pythonTargetObservation
	if source != verificationProbeBaselineSource {
		targetObservation = preparePythonTargetObservation(ctx, probe)
	}
	defer targetObservation.cleanup()
	timeout := time.Duration(probe.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	interp := pythonRuntimeInterpreter(ctx.RepoRoot, ctx.MainRepoRoot, wd)
	statusPath := ""
	if f, err := os.CreateTemp("", "codrax-verification-probe-*.json"); err == nil {
		statusPath = f.Name()
		_ = f.Close()
		defer os.Remove(statusPath)
	}
	execCtx, cancel := context.WithTimeout(ctx.Context(), timeout)
	defer cancel()
	cmd := exec.CommandContext(execCtx, interp, "-c", pythonTargetExecutionObserver+"\n"+pythonVerificationProbeWrapper)
	cmd.Dir = wd
	cmd.Env = append(runnerExecutionEnv("python", ctx.RepoRoot, wd, ctx.MainRepoRoot),
		"CODRAX_VERIFICATION_PROBE_CODE="+base64.StdEncoding.EncodeToString([]byte(probe.Code)),
		"CODRAX_VERIFICATION_PROBE_RESULT="+statusPath,
		targetObservation.environment(),
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	start := time.Now()
	caps := verifyResourceCaps()
	if timeoutSeconds := uint64(timeout.Seconds()); timeoutSeconds > 0 && caps.CPULimitSeconds > timeoutSeconds {
		caps.CPULimitSeconds = timeoutSeconds
	}
	supRes := SupervisedRun(execCtx, cmd, caps)
	duration := time.Since(start)
	actualStdout := stdout.String()
	output := actualStdout
	if stderr.Len() > 0 {
		if output != "" {
			output += "\n"
		}
		output += stderr.String()
	}
	exitCode := extractExitCode(supRes.Err)
	probeStatus := readPythonVerificationProbeStatus(statusPath)
	outcome := types.ExecutedCommandOutcomeExecuted
	failureKind := types.FailureKindTestsFailed
	switch supRes.ExitKind {
	case SupervisedExitTimeout:
		outcome = types.ExecutedCommandOutcomeTimeout
		failureKind = types.FailureKindTimeout
	case SupervisedExitOOM:
		outcome = types.ExecutedCommandOutcomeOOM
		failureKind = types.FailureKindOOM
	case SupervisedExitCPULimit:
		outcome = types.ExecutedCommandOutcomeCPULimit
		failureKind = types.FailureKindCPULimit
	default:
		if missing, _, _ := detectRunnerMissing("python", supRes.Err, output); missing {
			outcome = types.ExecutedCommandOutcomeRunnerMissing
			failureKind = types.FailureKindRunnerMissing
		}
	}
	passed := supRes.Err == nil
	reasonCode := ""
	// Only the structured Python status can identify a regression pair.
	// SystemExit, exceptions and missing stdout may also be tests_failed.
	pairCandidate := false
	if outcome == types.ExecutedCommandOutcomeExecuted && probeStatus.Outcome != "" {
		switch probeStatus.Outcome {
		case "passed":
			passed = passed && probeStatus.ExitCode == 0
			pairCandidate = passed && exitCode == 0 && source == "pre_suite_verification_probe"
		case "assertion_failed":
			passed = false
			if assertionImportReason := pythonVerificationProbeAssertionImportReason(ctx, output); assertionImportReason != "" {
				outcome = types.ExecutedCommandOutcomeParserError
				failureKind = types.FailureKindParserError
				reasonCode = assertionImportReason
			} else {
				failureKind = types.FailureKindTestsFailed
				pairCandidate = source == verificationProbeBaselineSource && probeStatus.ExitCode == 1 && exitCode == 1
			}
		case "system_exit":
			passed = false
			if systemExitImportReason := pythonVerificationProbeSystemExitImportReason(output); systemExitImportReason != "" {
				outcome = types.ExecutedCommandOutcomeParserError
				failureKind = types.FailureKindParserError
				reasonCode = systemExitImportReason
			} else {
				failureKind = types.FailureKindTestsFailed
			}
		case "import_error", "syntax_error":
			passed = false
			outcome = types.ExecutedCommandOutcomeParserError
			failureKind = types.FailureKindParserError
			reasonCode = pythonVerificationProbeReasonCode(probeStatus)
		case "dependency_unavailable":
			passed = false
			outcome = types.ExecutedCommandOutcomeRunnerMissing
			failureKind = types.FailureKindRunnerMissing
			reasonCode = "verification_probe_dependency_missing"
		case "exception":
			passed = false
			reasonCode = pythonVerificationProbeReasonCode(probeStatus)
			if pythonVerificationProbeExceptionIsInfrastructure(probeStatus) {
				outcome = types.ExecutedCommandOutcomeParserError
				failureKind = types.FailureKindParserError
			} else if pythonVerificationProbeExceptionOutsideChangedLines(ctx, output) {
				outcome = types.ExecutedCommandOutcomeParserError
				failureKind = types.FailureKindParserError
				reasonCode = verificationProbeExceptionOutsideChangedLinesReasonCode
			} else {
				failureKind = types.FailureKindTestsFailed
			}
		default:
			passed = false
			outcome = types.ExecutedCommandOutcomeParserError
			failureKind = types.FailureKindParserError
			reasonCode = pythonVerificationProbeReasonCode(probeStatus)
		}
	}
	var missingExpected []string
	if passed && len(probe.ExpectedStdout) > 0 {
		for _, fragment := range probe.ExpectedStdout {
			if !strings.Contains(actualStdout, fragment) {
				missingExpected = append(missingExpected, fragment)
			}
		}
		if len(missingExpected) > 0 {
			passed = false
			outcome = types.ExecutedCommandOutcomeExpectedStdoutMissing
		}
	}
	if passed {
		failureKind = ""
	}
	detail := ""
	if !passed {
		detail = stdoutHead(output, 4000)
		if probeStatus.Outcome != "" && probeStatus.Outcome != "passed" {
			if detail != "" {
				detail += "\n"
			}
			detail += fmt.Sprintf("verification probe structured outcome: %s", probeStatus.Outcome)
			if probeStatus.Exception != "" {
				detail += " (" + probeStatus.Exception + ")"
			}
		}
		if len(missingExpected) > 0 {
			if detail != "" {
				detail += "\n"
			}
			detail += "missing expected stdout fragments: " + strings.Join(missingExpected, ", ")
		}
		if detail == "" {
			detail = fmt.Sprintf("verification probe %q exited with code %d", id, exitCode)
		}
	}
	logging.Info("[run_tests] verification_probe id=%s lang=python cwd=%s outcome=%s exit=%d duration=%v",
		id, rel, outcome, exitCode, duration)
	commandText := "python -c <verification_probe:" + id + ">"
	executionReceipt := verificationProbeExecutionReceipt(ctx, probe, cmd, timeout, start, supRes.Err, verificationProbeInvocationRoles{})
	if source == "pre_suite_verification_probe" && executionReceipt != nil && passed && exitCode == 0 && outcome == types.ExecutedCommandOutcomeExecuted {
		// Bind the isolated process stream before sealing the target observation.
		executionReceipt.DisplayStdout = types.ProbeDisplayStdout(probe, actualStdout)
	}
	if pairCandidate && (passed || source == verificationProbeBaselineSource) {
		finishProbeTree(ctx, before, executionReceipt, source == verificationProbeBaselineSource)
	}
	targetObservation.finish(executionReceipt)
	return verificationProbeRunResult{
		Report: &types.ChangeReport{
			TestResults: []types.TestResult{{
				Kind:          types.TestResultKindUnit,
				AssertionID:   id,
				Suite:         "verification_probe/python",
				Passed:        passed,
				Duration:      duration,
				FailureDetail: detail,
			}},
			Passed:                  passed,
			FailureKind:             failureKind,
			FailureReasonCode:       reasonCode,
			FailureSummary:          detail,
			VerificationDiagnostics: pythonVerificationProbeImportDiagnostics(probeStatus, output, source, rel, commandText, exitCode),
		},
		Output: output,
		Commands: []types.ExecutedCommand{{
			Runner:         "verification_probe",
			Framework:      "python",
			WorkingDir:     rel,
			Command:        commandText,
			ExitCode:       exitCode,
			DurationMS:     duration.Milliseconds(),
			Source:         source,
			Outcome:        outcome,
			ReasonCode:     reasonCode,
			ProbeExecution: executionReceipt,
		}},
	}
}

type externalVerificationProbeInput struct {
	ID            string
	Language      string
	Command       *exec.Cmd
	ExecCtx       context.Context
	Timeout       time.Duration
	StatusPath    string
	WorkingDir    string
	Source        string
	CommandText   string
	IdentityRoles verificationProbeInvocationRoles
}

func newVerificationProbeStatusPath() string {
	f, err := os.CreateTemp("", "codrax-verification-probe-*.json")
	if err != nil {
		return ""
	}
	path := f.Name()
	_ = f.Close()
	return path
}

func newVerificationProbeCommand(binary string, args []string, wd, runner string, ctx *types.BusContext, probe types.VerificationProbe, statusPath string) (context.Context, *exec.Cmd, time.Duration, context.CancelFunc) {
	timeout := verificationProbeTimeout(probe)
	execCtx, cancel := context.WithTimeout(ctx.Context(), timeout)
	cmd := exec.CommandContext(execCtx, binary, args...)
	cmd.Dir = wd
	env := runnerExecutionEnv(runner, ctx.RepoRoot, wd, ctx.MainRepoRoot)
	if statusPath != "" {
		env = append(env,
			"CODRAX_VERIFICATION_PROBE_CODE="+base64.StdEncoding.EncodeToString([]byte(probe.Code)),
			"CODRAX_VERIFICATION_PROBE_RESULT="+statusPath,
		)
	}
	cmd.Env = env
	return execCtx, cmd, timeout, cancel
}

func runVerificationProbeCommand(execCtx context.Context, cmd *exec.Cmd, timeout time.Duration) (string, int, time.Duration, SupervisedExitKind, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	start := time.Now()
	caps := verifyResourceCaps()
	if timeoutSeconds := uint64(timeout.Seconds()); timeoutSeconds > 0 && caps.CPULimitSeconds > timeoutSeconds {
		caps.CPULimitSeconds = timeoutSeconds
	}
	supRes := SupervisedRun(execCtx, cmd, caps)
	duration := time.Since(start)
	output := stdout.String()
	if stderr.Len() > 0 {
		if output != "" {
			output += "\n"
		}
		output += stderr.String()
	}
	return output, extractExitCode(supRes.Err), duration, supRes.ExitKind, supRes.Err
}

func verificationProbeTimeout(probe types.VerificationProbe) time.Duration {
	timeout := time.Duration(probe.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	return timeout
}

func runExternalVerificationProbe(ctx *types.BusContext, probe types.VerificationProbe, in externalVerificationProbeInput) verificationProbeRunResult {
	var stdout, stderr bytes.Buffer
	in.Command.Stdout = &stdout
	in.Command.Stderr = &stderr
	start := time.Now()
	caps := verifyResourceCaps()
	if timeoutSeconds := uint64(in.Timeout.Seconds()); timeoutSeconds > 0 && caps.CPULimitSeconds > timeoutSeconds {
		caps.CPULimitSeconds = timeoutSeconds
	}
	supRes := SupervisedRun(in.ExecCtx, in.Command, caps)
	duration := time.Since(start)
	output := stdout.String()
	if stderr.Len() > 0 {
		if output != "" {
			output += "\n"
		}
		output += stderr.String()
	}
	exitCode := extractExitCode(supRes.Err)
	status := readInlineVerificationProbeStatus(in.StatusPath)
	outcome := types.ExecutedCommandOutcomeExecuted
	failureKind := types.FailureKindTestsFailed
	reasonCode := ""
	switch supRes.ExitKind {
	case SupervisedExitTimeout:
		outcome = types.ExecutedCommandOutcomeTimeout
		failureKind = types.FailureKindTimeout
	case SupervisedExitOOM:
		outcome = types.ExecutedCommandOutcomeOOM
		failureKind = types.FailureKindOOM
	case SupervisedExitCPULimit:
		outcome = types.ExecutedCommandOutcomeCPULimit
		failureKind = types.FailureKindCPULimit
	default:
		if verificationProbeRunnerMissing(in.Command.Path, supRes.Err, output) {
			outcome = types.ExecutedCommandOutcomeRunnerMissing
			failureKind = types.FailureKindRunnerMissing
			reasonCode = "verification_probe_runner_missing"
		}
	}
	passed := supRes.Err == nil
	if outcome == types.ExecutedCommandOutcomeExecuted && status.Outcome != "" {
		switch status.Outcome {
		case "passed":
			passed = passed && status.ExitCode == 0
		case "assertion_failed", "system_exit":
			passed = false
			failureKind = types.FailureKindTestsFailed
		case "import_error", "syntax_error", "reference_error":
			passed = false
			outcome = types.ExecutedCommandOutcomeParserError
			failureKind = types.FailureKindParserError
			reasonCode = inlineVerificationProbeReasonCode(in.Language, status)
		case "exception":
			passed = false
			reasonCode = inlineVerificationProbeReasonCode(in.Language, status)
			if inlineVerificationProbeExceptionOutsideChangedLines(ctx, in.Language, output) {
				outcome = types.ExecutedCommandOutcomeParserError
				failureKind = types.FailureKindParserError
				reasonCode = verificationProbeExceptionOutsideChangedLinesReasonCode
			} else {
				failureKind = types.FailureKindTestsFailed
			}
		default:
			passed = false
			outcome = types.ExecutedCommandOutcomeParserError
			failureKind = types.FailureKindParserError
			reasonCode = inlineVerificationProbeReasonCode(in.Language, status)
		}
	}
	if in.Language == "go" && outcome == types.ExecutedCommandOutcomeExecuted && supRes.Err != nil && looksLikeGoProbeCompileError(output) {
		outcome = types.ExecutedCommandOutcomeParserError
		failureKind = types.FailureKindParserError
		reasonCode = "verification_probe_go_compile_error"
	}
	var missingExpected []string
	if passed && len(probe.ExpectedStdout) > 0 {
		for _, fragment := range probe.ExpectedStdout {
			if !strings.Contains(stdout.String(), fragment) {
				missingExpected = append(missingExpected, fragment)
			}
		}
		if len(missingExpected) > 0 {
			passed = false
			outcome = types.ExecutedCommandOutcomeExpectedStdoutMissing
			failureKind = types.FailureKindTestsFailed
		}
	}
	if passed {
		failureKind = ""
		reasonCode = ""
	}
	detail := ""
	if !passed {
		detail = stdoutHead(output, 4000)
		if status.Outcome != "" && status.Outcome != "passed" {
			if detail != "" {
				detail += "\n"
			}
			detail += fmt.Sprintf("verification probe structured outcome: %s", status.Outcome)
			if status.Exception != "" {
				detail += " (" + status.Exception + ")"
			}
		}
		if len(missingExpected) > 0 {
			if detail != "" {
				detail += "\n"
			}
			detail += "missing expected stdout fragments: " + strings.Join(missingExpected, ", ")
		}
		if detail == "" {
			detail = fmt.Sprintf("verification probe %q exited with code %d", in.ID, exitCode)
		}
	}
	logging.Info("[run_tests] verification_probe id=%s lang=%s cwd=%s outcome=%s exit=%d duration=%v",
		in.ID, in.Language, in.WorkingDir, outcome, exitCode, duration)
	command := types.ExecutedCommand{
		Runner:         "verification_probe",
		Framework:      in.Language,
		WorkingDir:     in.WorkingDir,
		Command:        in.CommandText,
		ExitCode:       exitCode,
		DurationMS:     duration.Milliseconds(),
		Source:         in.Source,
		Outcome:        outcome,
		ReasonCode:     reasonCode,
		ProbeExecution: verificationProbeExecutionReceipt(ctx, probe, in.Command, in.Timeout, start, supRes.Err, in.IdentityRoles),
	}
	return verificationProbeRunResult{
		Report: &types.ChangeReport{
			TestResults: []types.TestResult{{
				Kind:          types.TestResultKindUnit,
				AssertionID:   in.ID,
				Suite:         "verification_probe/" + in.Language,
				Passed:        passed,
				Duration:      duration,
				FailureDetail: detail,
			}},
			Passed:            passed,
			FailureKind:       failureKind,
			FailureReasonCode: reasonCode,
			FailureSummary:    detail,
			VerificationDiagnostics: inlineVerificationProbeDiagnostics(in.Language, inlineVerificationProbeDiagnosticInput{
				Status:  status,
				Output:  output,
				Command: command,
			}),
		},
		Output:   output,
		Commands: []types.ExecutedCommand{command},
	}
}

func verificationProbeConfigError(id, language, rel, source, detail string) verificationProbeRunResult {
	return verificationProbeRunResult{
		Report: &types.ChangeReport{
			TestResults: []types.TestResult{{
				Kind:          types.TestResultKindUnit,
				AssertionID:   id,
				Suite:         "verification_probe/" + language,
				Passed:        false,
				FailureDetail: detail,
			}},
			Passed:         false,
			FailureKind:    types.FailureKindParserError,
			FailureSummary: detail,
		},
		Output: detail,
		Commands: []types.ExecutedCommand{{
			Runner:     "verification_probe",
			Framework:  language,
			WorkingDir: rel,
			Source:     source,
			Outcome:    types.ExecutedCommandOutcomeProbeConfigError,
		}},
	}
}

func verificationProbeRunnerMissing(binary string, runErr error, output string) bool {
	binary = strings.TrimSpace(filepath.Base(binary))
	if binary == "" {
		return false
	}
	if runErr != nil {
		if errors.Is(runErr, exec.ErrNotFound) {
			return true
		}
		if exitCode := extractExitCode(runErr); exitCode == 127 || exitCode == 126 {
			return true
		}
	}
	return outputIndicatesMissingBinary(output, binary) || ((binary == "java" || binary == "javac") && javaRuntimeMissingOutput(output))
}

func javaVerificationProbeSource(code string) string {
	return prepareJavaProbeSourceUnit(context.Background(), code).Source
}

func javaVerificationProbeClassPath(repoRoot, wd, tmpDir string) string {
	var entries []string
	seen := map[string]struct{}{}
	add := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		key := cleanAbsPathKey(path)
		if key == "" {
			key = path
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		entries = append(entries, path)
	}
	add(tmpDir)
	for _, root := range []string{wd, repoRoot} {
		add(root)
		for _, rel := range []string{
			"src/main/java",
			"src/test/java",
			"target/classes",
			"target/test-classes",
			"build/classes/java/main",
			"build/classes/java/test",
			"build/classes/kotlin/main",
			"build/classes/kotlin/test",
			"out/production/classes",
			"out/test/classes",
		} {
			add(filepath.Join(root, rel))
		}
	}
	return strings.Join(entries, string(os.PathListSeparator))
}

func javaVerificationProbeSourcePath(repoRoot, wd string) string {
	var entries []string
	seen := map[string]struct{}{}
	add := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		key := cleanAbsPathKey(path)
		if key == "" {
			key = path
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		entries = append(entries, path)
	}
	for _, root := range []string{wd, repoRoot} {
		add(root)
		for _, rel := range []string{"src/main/java", "src/test/java"} {
			add(filepath.Join(root, rel))
		}
	}
	return strings.Join(entries, string(os.PathListSeparator))
}

func javaRuntimeMissingOutput(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "unable to locate a java runtime") ||
		strings.Contains(lower, "could not find java") ||
		strings.Contains(lower, "no java runtime present")
}

func readInlineVerificationProbeStatus(path string) inlineVerificationProbeStatus {
	path = strings.TrimSpace(path)
	if path == "" {
		return inlineVerificationProbeStatus{}
	}
	data, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return inlineVerificationProbeStatus{}
	}
	var status inlineVerificationProbeStatus
	if err := json.Unmarshal(data, &status); err != nil {
		return inlineVerificationProbeStatus{}
	}
	status.Outcome = strings.TrimSpace(status.Outcome)
	status.Exception = strings.TrimSpace(status.Exception)
	return status
}

func inlineVerificationProbeReasonCode(language string, status inlineVerificationProbeStatus) string {
	outcome := strings.TrimSpace(status.Outcome)
	exception := strings.TrimSpace(status.Exception)
	if outcome == "" {
		return "verification_probe_unclassified"
	}
	switch outcome {
	case "import_error":
		return "verification_probe_import_error"
	case "syntax_error":
		return "verification_probe_syntax_error"
	case "reference_error":
		return "verification_probe_reference_error"
	case "exception":
		if exception != "" {
			return "verification_probe_exception"
		}
		return "verification_probe_runtime_exception"
	default:
		return "verification_probe_" + language + "_" + strings.ReplaceAll(outcome, "-", "_")
	}
}

// inlineVerificationProbeDiagnosticInput carries the probe's typed command
// row itself (fold-in round four, finding K): the diagnostic is projected
// from the SAME types.ExecutedCommand the report publishes, so its Outcome
// is the row's closed-set label — the former parallel Outcome/ReasonCode/
// ExitCode fields re-wrote the label through a carrier and, when empty,
// fell back to the probe status envelope word (never a member).
type inlineVerificationProbeDiagnosticInput struct {
	Status  inlineVerificationProbeStatus
	Output  string
	Command types.ExecutedCommand
}

func inlineVerificationProbeDiagnostics(language string, in inlineVerificationProbeDiagnosticInput) []types.VerificationDiagnostic {
	reasonCode := strings.TrimSpace(in.Command.ReasonCode)
	nativeProcess := strings.TrimSpace(language) == "go" || strings.TrimSpace(language) == "java"
	if nativeProcess && reasonCode == "" && strings.TrimSpace(in.Command.Outcome) == types.ExecutedCommandOutcomeExecuted && in.Command.ExitCode == 0 && strings.TrimSpace(in.Status.Outcome) == "" {
		// Native probes (currently Go and Java) report success through the
		// process exit status and do not emit the wrapper status envelope used
		// by interpreted runtimes. Absence of that envelope on exit 0 is not an
		// authoring failure.
		return nil
	}
	if reasonCode == "" {
		reasonCode = inlineVerificationProbeReasonCode(language, in.Status)
	}
	cmd := in.Command
	cmd.Runner = "verification_probe"
	cmd.Framework = strings.TrimSpace(language)
	cmd.ReasonCode = reasonCode
	diag, ok := verificationDiagnosticFromExecutedCommand(cmd)
	if !ok {
		return nil
	}
	detail := inlineVerificationProbeDiagnosticDetail(language, in.Status, in.Output, reasonCode)
	if detail != "" {
		diag.Detail = detail
	}
	return []types.VerificationDiagnostic{diag}
}

func inlineVerificationProbeDiagnosticDetail(language string, status inlineVerificationProbeStatus, output, reasonCode string) string {
	payload := map[string]string{
		"language":    strings.TrimSpace(language),
		"exception":   strings.TrimSpace(status.Exception),
		"outcome":     strings.TrimSpace(status.Outcome),
		"reason_code": strings.TrimSpace(reasonCode),
	}
	switch strings.TrimSpace(language) {
	case "javascript":
		if module := javascriptProbeMissingModule(output); module != "" {
			payload["missing_module"] = module
		}
	case "ruby":
		if module := rubyProbeLoadErrorTarget(output); module != "" {
			payload["missing_module"] = module
		}
	case "go":
		if symbol := goProbeCompileUndefinedSymbol(output); symbol != "" {
			payload["undefined_symbol"] = symbol
		}
	case "java":
		if symbol := javaProbeCompileMissingSymbol(output); symbol != "" {
			payload["missing_symbol"] = symbol
		}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return payload["reason_code"]
	}
	return string(data)
}

func javascriptProbeMissingModule(output string) string {
	for _, marker := range []string{"Cannot find module '", `Cannot find module "`} {
		idx := strings.Index(output, marker)
		if idx < 0 {
			continue
		}
		start := idx + len(marker)
		end := start
		quote := marker[len(marker)-1]
		for end < len(output) && output[end] != quote {
			end++
		}
		return strings.TrimSpace(output[start:end])
	}
	return ""
}

func rubyProbeLoadErrorTarget(output string) string {
	for _, marker := range []string{"cannot load such file -- ", "LoadError: "} {
		idx := strings.Index(output, marker)
		if idx < 0 {
			continue
		}
		value := strings.TrimSpace(output[idx+len(marker):])
		if nl := strings.IndexByte(value, '\n'); nl >= 0 {
			value = strings.TrimSpace(value[:nl])
		}
		return strings.Trim(value, `"'`)
	}
	return ""
}

func goProbeCompileUndefinedSymbol(output string) string {
	idx := strings.Index(output, "undefined: ")
	if idx < 0 {
		return ""
	}
	value := strings.TrimSpace(output[idx+len("undefined: "):])
	if nl := strings.IndexByte(value, '\n'); nl >= 0 {
		value = strings.TrimSpace(value[:nl])
	}
	return value
}

func javaProbeCompileMissingSymbol(output string) string {
	for _, marker := range []string{"cannot find symbol", "package "} {
		idx := strings.Index(output, marker)
		if idx < 0 {
			continue
		}
		value := strings.TrimSpace(output[idx:])
		if nl := strings.IndexByte(value, '\n'); nl >= 0 {
			value = strings.TrimSpace(value[:nl])
		}
		return value
	}
	return ""
}

func looksLikeGoProbeCompileError(output string) bool {
	for _, marker := range []string{
		"# command-line-arguments",
		"syntax error:",
		"undefined:",
		"expected '",
		"expected operand",
		"missing import path",
	} {
		if strings.Contains(output, marker) {
			return true
		}
	}
	return false
}

func pythonVerificationProbeReasonCode(status pythonVerificationProbeStatus) string {
	outcome := strings.TrimSpace(status.Outcome)
	exception := strings.TrimSpace(status.Exception)
	switch outcome {
	case "dependency_unavailable":
		return "verification_probe_dependency_missing"
	case "import_error":
		switch exception {
		case "ModuleNotFoundError":
			return "verification_probe_module_not_found"
		case "ImportError":
			return "verification_probe_import_error"
		default:
			return "verification_probe_import_error"
		}
	case "syntax_error":
		return "verification_probe_syntax_error"
	case "exception":
		if status.ProbeTopLevel {
			switch exception {
			case "NameError":
				return "verification_probe_name_error"
			default:
				return "verification_probe_top_level_exception"
			}
		}
		switch exception {
		case "NameError":
			return "verification_probe_name_error"
		}
		if exception != "" {
			return "verification_probe_exception"
		}
		return "verification_probe_runtime_exception"
	default:
		if outcome != "" {
			return "verification_probe_unclassified_" + strings.ReplaceAll(outcome, "-", "_")
		}
		return "verification_probe_unclassified"
	}
}

func pythonVerificationProbeSystemExitImportReason(output string) string {
	if pythonModuleNotFoundRE.MatchString(output) {
		return "verification_probe_module_not_found"
	}
	if pythonCannotImportNameRE.MatchString(output) || strings.Contains(output, "ImportError:") {
		return "verification_probe_import_error"
	}
	return ""
}

func pythonVerificationProbeAssertionImportReason(ctx *types.BusContext, output string) string {
	reason := pythonVerificationProbeSystemExitImportReason(output)
	if reason == "" {
		return ""
	}
	if !pythonVerificationProbeExceptionOutsideChangedLines(ctx, output) {
		return ""
	}
	return reason
}

func pythonVerificationProbeImportDiagnostics(status pythonVerificationProbeStatus, output, source, rel, command string, exitCode int) []types.VerificationDiagnostic {
	reasonCode := pythonVerificationProbeReasonCode(status)
	outcome := types.ExecutedCommandOutcomeParserError
	switch strings.TrimSpace(status.Outcome) {
	case "import_error":
	case "dependency_unavailable":
		outcome = types.ExecutedCommandOutcomeRunnerMissing
	case "assertion_failed":
		reasonCode = pythonVerificationProbeSystemExitImportReason(output)
	default:
		reasonCode = pythonVerificationProbeSystemExitImportReason(output)
	}
	if reasonCode == "" {
		return nil
	}
	detail := pythonVerificationProbeImportDiagnosticDetail(status, output, reasonCode)
	return []types.VerificationDiagnostic{{
		Source:     strings.TrimSpace(source),
		Category:   "probe_import_or_environment",
		Severity:   "warning",
		ReasonCode: reasonCode,
		Runner:     "verification_probe",
		Framework:  "python",
		WorkingDir: strings.TrimSpace(rel),
		Command:    strings.TrimSpace(command),
		Outcome:    outcome,
		ExitCode:   exitCode,
		Detail:     detail,
	}}
}

func pythonVerificationProbeImportDiagnosticDetail(status pythonVerificationProbeStatus, output, reasonCode string) string {
	payload := map[string]string{
		"language":    "python",
		"exception":   strings.TrimSpace(status.Exception),
		"reason_code": strings.TrimSpace(reasonCode),
	}
	if status.MissingExecutable != "" {
		payload["missing_executable"] = strings.TrimSpace(status.MissingExecutable)
	}
	if match := pythonModuleNotFoundRE.FindStringSubmatch(output); len(match) == 2 {
		payload["missing_module"] = strings.TrimSpace(match[1])
	}
	if match := pythonCannotImportNameRE.FindStringSubmatch(output); len(match) == 3 {
		payload["import_name"] = strings.TrimSpace(match[1])
		payload["source_module"] = strings.TrimSpace(match[2])
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return payload["reason_code"]
	}
	return string(data)
}

func pythonVerificationProbeExceptionIsInfrastructure(status pythonVerificationProbeStatus) bool {
	if !status.ProbeTopLevel {
		return false
	}
	return true
}

type pythonTracebackPatchAttribution struct {
	HasPrecisePatchSurface bool
	HasProductFrame        bool
	HasChangedLineFrame    bool
}

func pythonVerificationProbeExceptionOutsideChangedLines(ctx *types.BusContext, output string) bool {
	attr := pythonVerificationProbeTracebackPatchAttribution(ctx, output)
	return attr.HasPrecisePatchSurface && attr.HasProductFrame && !attr.HasChangedLineFrame
}

func pythonVerificationProbeTracebackPatchAttribution(ctx *types.BusContext, output string) pythonTracebackPatchAttribution {
	changedLines, hasSurface := changePlanAddedLineSurface(ctx)
	attr := pythonTracebackPatchAttribution{HasPrecisePatchSurface: hasSurface}
	if !hasSurface {
		return attr
	}
	repoRoot := ""
	if ctx != nil {
		repoRoot = strings.TrimSpace(ctx.RepoRoot)
	}
	if repoRoot == "" {
		return attr
	}
	for _, line := range strings.Split(output, "\n") {
		match := pythonTracebackFrameRE.FindStringSubmatch(line)
		if len(match) != 3 {
			continue
		}
		framePath := strings.TrimSpace(match[1])
		if framePath == "" || strings.HasPrefix(framePath, "<") {
			continue
		}
		lineNo, err := strconv.Atoi(match[2])
		if err != nil || lineNo <= 0 {
			continue
		}
		rel, ok := verificationProbeRepoRelativeFramePath(repoRoot, framePath)
		if !ok {
			continue
		}
		attr.HasProductFrame = true
		if lines := changedLines[rel]; lines[lineNo] {
			attr.HasChangedLineFrame = true
		}
	}
	return attr
}

func inlineVerificationProbeExceptionOutsideChangedLines(ctx *types.BusContext, language, output string) bool {
	attr := inlineVerificationProbeStackPatchAttribution(ctx, language, output)
	return attr.HasPrecisePatchSurface && attr.HasProductFrame && !attr.HasChangedLineFrame
}

func inlineVerificationProbeStackPatchAttribution(ctx *types.BusContext, language, output string) pythonTracebackPatchAttribution {
	changedLines, hasSurface := changePlanAddedLineSurface(ctx)
	attr := pythonTracebackPatchAttribution{HasPrecisePatchSurface: hasSurface}
	if !hasSurface {
		return attr
	}
	repoRoot := ""
	if ctx != nil {
		repoRoot = strings.TrimSpace(ctx.RepoRoot)
	}
	if repoRoot == "" {
		return attr
	}
	for _, frame := range inlineVerificationProbeStackFrames(language, output) {
		rel, ok := verificationProbeRepoRelativeFramePath(repoRoot, frame.Path)
		if !ok {
			continue
		}
		attr.HasProductFrame = true
		if lines := changedLines[rel]; lines[frame.Line] {
			attr.HasChangedLineFrame = true
		}
	}
	return attr
}

type verificationProbeStackFrame struct {
	Path string
	Line int
}

func inlineVerificationProbeStackFrames(language, output string) []verificationProbeStackFrame {
	var re *regexp.Regexp
	switch strings.TrimSpace(language) {
	case "javascript":
		re = javascriptStackFrameRE
	case "ruby":
		re = rubyStackFrameRE
	case "go":
		re = goStackFrameRE
	default:
		return nil
	}
	matches := re.FindAllStringSubmatch(output, -1)
	frames := make([]verificationProbeStackFrame, 0, len(matches))
	for _, match := range matches {
		if len(match) != 3 {
			continue
		}
		lineNo, err := strconv.Atoi(match[2])
		if err != nil || lineNo <= 0 {
			continue
		}
		path := strings.TrimSpace(match[1])
		if path == "" || strings.HasPrefix(path, "<") {
			continue
		}
		frames = append(frames, verificationProbeStackFrame{Path: path, Line: lineNo})
	}
	return frames
}

func changePlanAddedLineSurface(ctx *types.BusContext) (map[string]map[int]bool, bool) {
	if ctx == nil || ctx.Mutable == nil {
		return nil, false
	}
	plan := ctx.Mutable.ChangePlan()
	if plan == nil || plan.PatchEffect == nil {
		return nil, false
	}
	out := map[string]map[int]bool{}
	addPathLine := func(path string, lineNo int) {
		path = normalizeVerificationProbeSurfacePath(path)
		if path == "" || lineNo <= 0 {
			return
		}
		if out[path] == nil {
			out[path] = map[int]bool{}
		}
		out[path][lineNo] = true
	}
	for _, file := range plan.PatchEffect.Files {
		paths := []string{file.Path, file.OldPath}
		for _, hunk := range file.Hunks {
			for _, lineNo := range hunk.AddedLineNumbers {
				for _, path := range paths {
					addPathLine(path, lineNo)
				}
			}
		}
	}
	return out, len(out) > 0
}

func verificationProbeRepoRelativeFramePath(repoRoot, framePath string) (string, bool) {
	repoRoot = strings.TrimSpace(repoRoot)
	framePath = strings.TrimSpace(framePath)
	if repoRoot == "" || framePath == "" || strings.HasPrefix(framePath, "<") {
		return "", false
	}
	if !filepath.IsAbs(framePath) {
		framePath = filepath.Join(repoRoot, framePath)
	}
	repoAbs := verificationProbeCanonicalAbs(repoRoot)
	frameAbs := verificationProbeCanonicalAbs(framePath)
	rel, err := filepath.Rel(repoAbs, frameAbs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return normalizeVerificationProbeSurfacePath(rel), true
}

func verificationProbeCanonicalAbs(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		return realPath
	}
	parent := filepath.Dir(abs)
	if realParent, err := filepath.EvalSymlinks(parent); err == nil {
		return filepath.Join(realParent, filepath.Base(abs))
	}
	return abs
}

func normalizeVerificationProbeSurfacePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = filepath.ToSlash(filepath.Clean(path))
	path = strings.TrimPrefix(path, "./")
	if path == "." || strings.HasPrefix(path, "../") || path == ".." {
		return ""
	}
	return path
}

func resolveVerificationProbeWorkingDir(repoRoot, workingDir, language string) (string, string, error) {
	repoRoot = strings.TrimSpace(repoRoot)
	if repoRoot == "" {
		return "", "", fmt.Errorf("verification probe requires repo root")
	}
	rootAbs, err := filepath.Abs(repoRoot)
	if err != nil {
		rootAbs = repoRoot
	}
	rel := strings.TrimSpace(workingDir)
	if rel == "" {
		rel = "."
	}
	cleaned := filepath.Clean(rel)
	if filepath.IsAbs(cleaned) {
		return "", filepath.ToSlash(cleaned), fmt.Errorf("verification probe working_dir %q must be repo-relative", workingDir)
	}
	for _, seg := range strings.Split(filepath.ToSlash(cleaned), "/") {
		if seg == ".." {
			return "", filepath.ToSlash(cleaned), fmt.Errorf("verification probe working_dir %q escapes the repository", workingDir)
		}
	}
	target := filepath.Join(rootAbs, cleaned)
	backRel, err := filepath.Rel(rootAbs, target)
	if err != nil || strings.HasPrefix(filepath.ToSlash(backRel), "../") || backRel == ".." {
		return "", filepath.ToSlash(cleaned), fmt.Errorf("verification probe working_dir %q resolves outside the repository", workingDir)
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return "", filepath.ToSlash(cleaned), fmt.Errorf("verification probe working_dir %q does not exist or is not a directory", workingDir)
	}
	if backRel == "" {
		backRel = "."
	}
	if strings.EqualFold(strings.TrimSpace(language), "python") {
		if root, ok := nearestPythonProbeProjectRoot(rootAbs, target); ok {
			rootRel, err := filepath.Rel(rootAbs, root)
			if err == nil {
				if rootRel == "" {
					rootRel = "."
				}
				rootRel = filepath.ToSlash(rootRel)
				if rootRel != filepath.ToSlash(backRel) {
					logging.Info("[run_tests] verification_probe python working_dir %q executes at project root %q to avoid package-internal cwd import shadowing",
						filepath.ToSlash(backRel), rootRel)
				}
				return root, rootRel, nil
			}
		}
	}
	return target, filepath.ToSlash(backRel), nil
}

func nearestPythonProbeProjectRoot(repoRoot, target string) (string, bool) {
	repoRoot = filepath.Clean(repoRoot)
	target = filepath.Clean(target)
	if !pathWithinRoot(repoRoot, target) {
		return "", false
	}
	for dir := target; ; dir = filepath.Dir(dir) {
		if pythonProbeProjectRootMarker(dir) {
			return dir, true
		}
		if samePath(dir, repoRoot) {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	return "", false
}

func pythonProbeProjectRootMarker(dir string) bool {
	for _, name := range []string{
		"pyproject.toml",
		"setup.py",
		"setup.cfg",
		"pytest.ini",
		"tox.ini",
		"noxfile.py",
		"manage.py",
	} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func readPythonVerificationProbeStatus(path string) pythonVerificationProbeStatus {
	path = strings.TrimSpace(path)
	if path == "" {
		return pythonVerificationProbeStatus{}
	}
	data, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return pythonVerificationProbeStatus{}
	}
	var status pythonVerificationProbeStatus
	if err := json.Unmarshal(data, &status); err != nil {
		return pythonVerificationProbeStatus{}
	}
	status.Outcome = strings.TrimSpace(status.Outcome)
	status.Exception = strings.TrimSpace(status.Exception)
	status.MissingExecutable = strings.TrimSpace(status.MissingExecutable)
	return status
}

func renderVerificationProbeOutput(probes []types.VerificationProbe, outputs []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### verification_probes (%d)\n", len(probes))
	for i, probe := range probes {
		id := strings.TrimSpace(probe.ID)
		if id == "" {
			id = fmt.Sprintf("probe-%d", i+1)
		}
		lang := strings.ToLower(strings.TrimSpace(probe.Language))
		if normalized, ok := normalizeVerificationProbeLanguage(lang); ok {
			lang = normalized
		}
		if lang == "" {
			lang = defaultVerificationProbeLanguage
		}
		workingDir := strings.TrimSpace(probe.WorkingDir)
		if workingDir == "" {
			workingDir = "."
		}
		timeout := probe.TimeoutSeconds
		if timeout <= 0 {
			timeout = 10
		}
		if timeout > 30 {
			timeout = 30
		}
		fmt.Fprintf(&b, "#### %s\n", id)
		fmt.Fprintf(&b, "language=%s working_dir=%s timeout_seconds=%d\n", lang, workingDir, timeout)
		if len(probe.ExpectedStdout) > 0 {
			fmt.Fprintf(&b, "expected_stdout=%q\n", probe.ExpectedStdout)
		}
		if len(probe.ContractRefs) > 0 {
			fmt.Fprintf(&b, "contract_refs=%q\n", probe.ContractRefs)
		}
		if len(probe.PlacementRefs) > 0 {
			fmt.Fprintf(&b, "placement_refs=%q\n", probe.PlacementRefs)
		}
		if len(probe.ChangedSymbolRefs) > 0 {
			fmt.Fprintf(&b, "changed_symbol_refs=%q\n", probe.ChangedSymbolRefs)
		}
		if probe.ExpectsBaselineFailure {
			b.WriteString("expects_baseline_failure=true\n")
		}
		code := strings.TrimRight(probe.Code, "\n")
		if code != "" {
			b.WriteString("source:\n")
			fmt.Fprintf(&b, "```%s\n", lang)
			b.WriteString(stdoutHead(code, 2000))
			if !strings.HasSuffix(code, "\n") {
				b.WriteString("\n")
			}
			b.WriteString("```\n")
		}
		b.WriteString("output:\n")
		if i < len(outputs) && strings.TrimSpace(outputs[i]) != "" {
			b.WriteString(outputs[i])
			if !strings.HasSuffix(outputs[i], "\n") {
				b.WriteString("\n")
			}
		} else {
			b.WriteString("(no output)\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
