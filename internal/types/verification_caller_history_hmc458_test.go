package types

import "testing"

func TestHMC458CallerAttempts(t *testing.T) {
	const target = "pkg/client.py::client(2)"
	source := func(process string, count int, success bool) VerificationProofArtifact {
		p, _, r := b1575TargetFixture(t)
		p.WriteAnalysisIR = &WriteAnalysisIR{Request: WriteRequestModel{RawRequest: target, Constraints: []WriteConstraint{{Kind: "observe_call", Target: target, Note: target}}}}
		p.PatchEffect.Files[0].AddedLines = 2
		e := r.ExecutedCommands[0].ProbeExecution
		e.ExecutionID = process
		value := int64(7)
		e.TargetExecution.Targets[0].Owners[0].Caller = &VerificationCallerReceipt{Target: target, Count: count, Matched: true, Value: &value}
		e.TargetExecution.InvocationBindingSHA256 = VerificationProbeTargetInvocationSHA256(e)
		e.TargetExecution.ManifestSHA256 = VerificationProbeTargetManifestSHA256(e.TargetExecution)
		if !success {
			r.TestResults[0].Passed = false
			r.ExecutedCommands[0].ExitCode = 1
			r.Passed, r.VerificationStatus = false, VerificationStatusFailed
		}
		return VerificationProofArtifact{Plan: p, Report: r}
	}
	ok := source("original", 1, true)
	failed := source("failed", 2, false)
	stale := source("different", 1, true)
	stale.Plan.PatchEffect.RecordID += "-old"
	other := source("other", 1, true)
	unknown := source("unknown", 1, false)
	unknown.Report.ExecutedCommands[0].ProbeExecution.TargetExecution.Status = "unknown"
	lost := source("lost", 1, false)
	lost.Report.ExecutedCommands[0].ProbeExecution.TargetExecution = nil
	for _, tc := range []struct {
		name    string
		current VerificationProofArtifact
		prior   []VerificationProofArtifact
		count   int
		covered bool
	}{
		{"same-process", ok, []VerificationProofArtifact{ok, ok}, 1, true},
		{"never-authorize-from-failure", failed, nil, 2, false},
		{"failed-then-retried", ok, []VerificationProofArtifact{failed}, 3, false},
		{"hook-lost", ok, []VerificationProofArtifact{unknown}, 0, false},
		{"target-missing", ok, []VerificationProofArtifact{lost}, 0, false},
		{"known-zero-before-retry", ok, []VerificationProofArtifact{source("zero", 0, false)}, 1, true},
		{"different-execution", ok, []VerificationProofArtifact{other}, 2, false},
		{"different-delivery", ok, []VerificationProofArtifact{stale}, 1, true},
		{"prior-not-selected", source("none", 0, true), []VerificationProofArtifact{ok}, 1, false},
		{"conflicting-process", ok, []VerificationProofArtifact{source("original", 2, true)}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger := BuildVerificationProofLedgerWithCallers(tc.current.Plan, tc.current.Report, nil, VerificationCallerHistory{Attempts: tc.prior})
			for _, row := range ledger.Obligations {
				if row.Kind == "caller_observation" {
					if row.ObservedCalls != tc.count || (row.Status == VerificationProofLedgerItemCovered) != tc.covered || row.Status == VerificationProofLedgerItemMissing {
						t.Fatalf("bad caller accounting %+v", row)
					}
					return
				}
			}
			t.Fatal("caller obligation dropped")
		})
	}
}
