package types

import (
	"strings"
	"testing"
)

func TestHMC462TerminalRepeatedReturns(t *testing.T) {
	const target = "pkg/client.py::client(2)"
	run := func(id string, value int64) VerificationProofArtifact {
		p, _, r := b1575TargetFixture(t)
		p.WriteAnalysisIR = &WriteAnalysisIR{Request: WriteRequestModel{RawRequest: target, Constraints: []WriteConstraint{{Kind: "observe_call", Target: target, Note: target}}}}
		p.PatchEffect.Files[0].AddedLines = 2
		r.Channel = ChangeReportChannelPostApplyVerify
		e := r.ExecutedCommands[0].ProbeExecution
		e.ExecutionID = id
		x := e.TargetExecution
		p.AppliedCommitSHA = x.SourceCommitSHA
		x.SourcePlanID = p.ID
		x.HeadRef, p.PatchEffect.HeadRef = p.AppliedCommitSHA, p.AppliedCommitSHA
		x.DiffFingerprint = strings.Repeat("b", 64)
		p.PatchEffect.Source, p.PatchEffect.DiffFingerprint = "applied_commit", x.DiffFingerprint
		x.Targets[0].Owners[0].Caller = &VerificationCallerReceipt{Target: target, Count: 1, Matched: true, Value: &value}
		x.InvocationBindingSHA256 = VerificationProbeTargetInvocationSHA256(e)
		x.ManifestSHA256 = VerificationProbeTargetManifestSHA256(x)
		return VerificationProofArtifact{Plan: p, Report: r}
	}
	for _, scenario := range []string{"same", "different", "failed", "mismatch", "unknown", "no-history", "two-in-one", "count-only", "not-selected"} {
		t.Run(scenario, func(t *testing.T) {
			current, prior := run("current", 0), run("prior", 0)
			x := prior.Report.ExecutedCommands[0].ProbeExecution.TargetExecution
			c := x.Targets[0].Owners[0].Caller
			h := VerificationCallerHistory{Attempts: []VerificationProofArtifact{prior, prior}}
			switch scenario {
			case "different":
				*c.Value = 2
			case "failed":
				prior.Report.Passed = false
			case "mismatch":
				c.Matched = false
			case "unknown":
				c.Value = nil
			case "no-history":
				h.Incomplete = true
			case "two-in-one":
				c.Count = 2
			case "count-only":
				prior.Report.ExecutedCommands[0].Source = "runner_missing_verification_probe"
			case "not-selected":
				h.Attempts = append(h.Attempts, current)
				current.Report = nil
			}
			x.ManifestSHA256 = VerificationProbeTargetManifestSHA256(x)
			got := RenderWorkflowCallerObservations(current.Plan, current.Report, h, false)
			if strings.Contains(got, "all returned 0") != (scenario == "same") || strings.Contains(got, "Observed return (") {
				t.Fatalf("wrong disclosure: %s", got)
			}
			rows := callerObservationItems(current.Plan, []VerificationProofArtifact{current}, h)
			if len(rows) != 1 || rows[0].Status != VerificationProofLedgerItemUnverified || rows[0].EvidenceRef != "" {
				t.Fatalf("repeat upgraded to a witness: %+v", rows)
			}
		})
	}
}

func TestHMC462TerminalNativeResults(t *testing.T) {
	for _, scenario := range []string{"pass", "fail", "unknown", "stale", "ambiguous", "foreign", "unbound", "forged", "extra"} {
		t.Run(scenario, func(t *testing.T) {
			p, r := existingIntentConsumerFixture()
			ex := &r.ExistingTestExecutions[0]
			p.PatchEffect.Source = "applied_commit"
			p.PatchEffect.HeadRef = strings.Repeat("a", 40)
			p.AppliedCommitSHA, ex.AppliedCommitSHA = p.PatchEffect.HeadRef, p.PatchEffect.HeadRef
			p.PatchEffect.DiffFingerprint = strings.Repeat("d", 64)
			ex.DiffFingerprint, ex.SourcePlanID = p.PatchEffect.DiffFingerprint, p.ID
			r.ExecutedCommands[0].InvocationID, r.TestResults[0].InvocationID = "native", "native"
			switch scenario {
			case "fail":
				r.Passed, r.TestResults[0].Passed = false, false
				ex.FailedAssertionCount, r.ExecutedCommands[0].ExitCode = 1, 1
				ex.AssertionDigests[0] = ExistingTestAssertionDigest(r.TestResults[0])
			case "unknown":
				r.ExecutedCommands[0].InvocationID, r.TestResults[0].InvocationID = "", ""
			case "stale":
				ex.AppliedCommitSHA = strings.Repeat("b", 40)
			case "ambiguous":
				r.ExecutedCommands = append(r.ExecutedCommands, r.ExecutedCommands[0])
			case "foreign":
				r.TestResults[0].InvocationID = "other"
			case "unbound":
				r.ExistingTestExecutions = nil
			case "forged":
				r.TestResults[0].Passed = false
			case "extra":
				extra := r.TestResults[0]
				extra.AssertionID = "unrecorded"
				r.TestResults = append(r.TestResults, extra)
			}
			before := existingIntentConsumerBytes(t, r)
			got := RenderNativeTestMethodResults(p, r, false)
			switch scenario {
			case "pass", "extra":
				if !strings.Contains(got, "test_value") || !strings.Contains(got, ": passed") || strings.Contains(got, "unrecorded") {
					t.Fatal(got)
				}
			case "fail":
				if !strings.Contains(got, ": failed") {
					t.Fatal(got)
				}
			default:
				if got != "" {
					t.Fatal(got)
				}
			}
			if existingIntentConsumerBytes(t, r) != before {
				t.Fatal("mutated report")
			}
		})
	}
}
