package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Two distinct selected executions on one revision. Neither process covers
// every owner, and a reviewed command is not a fresh observation.
func TestHMC463SelectedNamedExecutions(t *testing.T) {
	dir := os.Getenv("CODRAX_HMC463_PLANS")
	if dir == "" {
		t.Skip("requires §462 B selected plans and immutable reports")
	}
	load := func(id, digest string) VerificationProofArtifact {
		t.Helper()
		var a VerificationProofArtifact
		for file, dst := range map[string]any{id + ".json": &a.Plan, id + "." + digest + ".report.json": &a.Report} {
			b, e := os.ReadFile(filepath.Join(dir, file))
			if e != nil {
				t.Fatal(e)
			}
			if e = json.Unmarshal(b, dst); e != nil {
				t.Fatal(e)
			}
		}
		return a
	}
	for _, tc := range []string{"same", "projected", "detached", "stale", "other-invocation", "missing-owner", "other-source", "lost-reference", "wrong-reference", "failed", "duplicate", "shadowed-id", "duplicate-inherited", "owner-duplicate"} {
		t.Run(tc, func(t *testing.T) {
			owner := load("plan-1798699524949068000-36390", "2f6ceaea8913f972e41c6703022f26072eb1028138c0b3f6baca0d731110bd2d")
			next := load("plan-1798699665368256000-36390", "9c5c3a0841c0077b9154315ff456c762577e45a126450bbce344859f957f619f")
			history := []VerificationProofArtifact{owner}
			reviewed := &next.Report.ExecutedCommands[1]
			switch tc {
			case "projected":
				history[0].ExecutedAliases = map[string]string{"decrement": "packages/widget/widget.py"}
			case "detached":
				history = nil
			case "stale":
				owner.Plan.AppliedCommitSHA = "abcdef"
			case "other-invocation":
				reviewed.ProbeExecution.ExecutionID += "other"
			case "missing-owner":
				owner.Report.ExecutedCommands[0].ProbeExecution.TargetExecution.Targets[0].Owners[2].ExecutedLines = nil
			case "other-source":
				owner.Plan.WorktreePath += "/other"
			case "lost-reference":
				reviewed.ReviewedProbeReportID = ""
			case "wrong-reference":
				reviewed.ReviewedProbeReportID = owner.Plan.ID + ".587b9340379bce69dda999a3e983023af2ea9a851e01dd58eae11e9d6c280e4f.report.json"
			case "failed":
				owner.Report.Passed = false
			case "duplicate":
				next.Report.ExecutedCommands = append(next.Report.ExecutedCommands, *reviewed)
			case "shadowed-id":
				probe := owner.Plan.VerificationProbes[0]
				probe.Code += "\n# changed"
				next.Plan.VerificationProbes = append(next.Plan.VerificationProbes, probe)
			case "duplicate-inherited":
				scope := next.Plan.CumulativeVerificationScope
				scope.VerificationProbes = append(scope.VerificationProbes, scope.VerificationProbes[0])
			case "owner-duplicate":
				owner.Plan.VerificationProbes = append(owner.Plan.VerificationProbes, owner.Plan.VerificationProbes[0])
			}
			before, _ := json.Marshal([]any{next, history})
			l := BuildVerificationProofLedger(next.Plan, next.Report, history)
			after, _ := json.Marshal([]any{next, history})
			if string(before) != string(after) {
				t.Fatal("history mutated")
			}
			got := map[string]int{}
			var paths, unproved int
			for _, x := range l.Obligations {
				if x.Kind == "behavior_contract" && x.ContractRef == "bc_decrement_value" && x.Status != VerificationProofLedgerItemCovered {
					unproved++
				}
				if x.Kind != "changed_symbol" {
					continue
				}
				if x.Status == VerificationProofLedgerItemMissing && x.Symbol == "path:packages/widget/widget.py" {
					paths++
				}
				if x.Status == VerificationProofLedgerItemCovered {
					got[x.ReportPlanID+x.PlanID+":"+x.Symbol]++
				}
			}
			if got[next.Plan.ID+":increment"] != 2 || (got[next.Plan.ID+":decrement"] == 1) != (tc == "same" || tc == "projected") || paths == 0 || unproved == 0 || l.State == VerificationProofLedgerVerified {
				t.Fatalf("covered=%v path debt=%d assertion debt=%d ledger=%v", got, paths, unproved, l.State)
			}
			if tc == "same" && got[owner.Plan.ID+":decrement"] != 3 {
				t.Fatalf("missing selected origin: %v", got)
			}
		})
	}
}
