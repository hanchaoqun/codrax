package types

import "strings"

// VerificationCommandNonExecutionDisplay is display-only. A review cites the
// original outcome, not another execution. A suite skip has no measured exit.
// Neither display changes receipt validation or proof classification.
func VerificationCommandNonExecutionDisplay(cmd ExecutedCommand) string {
	if cmd.ReviewedProbeReportID != "" && cmd.ProbeExecution != nil && cmd.ProbeExecution.ExecutionID != "" &&
		cmd.Source == "verification_probe_main_snapshot_baseline" && cmd.Outcome == ExecutedCommandOutcomeExpectedFailureObserved &&
		cmd.ExitCode == 1 && cmd.ProbeExecution.ProcessTree != nil && cmd.ProbeExecution.ProcessTree.AssertionFailed {
		return "execution=reviewed (prior baseline assertion failure; not rerun; no new assertion)"
	}
	if cmd.ReviewedProbeReportID != "" && cmd.ProbeExecution != nil && cmd.ProbeExecution.ExecutionID != "" &&
		cmd.Source == "pre_suite_verification_probe" && cmd.Outcome == ExecutedCommandOutcomeExecuted && cmd.ExitCode == 0 {
		return "execution=reviewed (prior probe result only; not rerun; no new assertion)"
	}
	if strings.TrimSpace(cmd.Outcome) != ExecutedCommandOutcomeSuiteSkipped {
		return ""
	}
	if strings.TrimSpace(cmd.Source) == "probe_primary_suite_skipped" {
		return "execution=not_run (verification policy: bounded probes passed; not evidence of a missing environment; verifier labels are not customer-source search targets)"
	}
	return "execution=not_run (suite skipped; source does not establish why)"
}
