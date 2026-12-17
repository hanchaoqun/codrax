package types

import (
	"strings"
	"testing"
)

func TestNativeRegistrationHistoricalSelectorBoundaries(t *testing.T) {
	for _, tc := range []string{"exact", "discovery", "other_invocation", "ambiguous", "failed", "not_executed", "escape", "stale"} {
		t.Run(tc, func(t *testing.T) {
			plan, report := nativeRegistrationProofFixture(t)
			delivery := plan.NativeTestRegistration.Delivery
			report.PlanID = delivery.SourcePlanID
			mu := NewMutableState("register native observations")
			mu.SetWriteWorkflowRun(&WriteWorkflowRun{
				RunID: "r", ActiveBatchID: "b", Status: WriteWorkflowRunInProgress,
				Batches: []WriteWorkflowBatch{{ID: "b", Purpose: "verification_proof_followup", Status: WriteWorkflowBatchReadyToPlan}},
			})
			if err := mu.AuthorizeNativeTestRegistration("/repo", delivery, plan.BehaviorContracts, plan.TargetPaths); err != nil {
				t.Fatal(err)
			}
			token := mu.NativeTestRegistrationAuthorization().ID
			command := &report.ExecutedCommands[0]
			command.Command = "not a selector: never/borrow.py"
			report.TestResults[0].Suite = "not.a.path.Class"
			switch tc {
			case "exact":
				report.TestResults = append(report.TestResults, report.TestResults[0])
			case "discovery":
				command.Suite = "tests"
			case "other_invocation":
				command.InvocationID = "other"
			case "ambiguous":
				report.ExecutedCommands = append(report.ExecutedCommands, *command)
			case "failed":
				command.ExitCode = 1
			case "not_executed":
				command.Outcome = ExecutedCommandOutcomeSuiteContinued
			case "escape":
				command.Suite = "../other/test_widget.py"
			case "stale":
				report.PlanID = "another"
			}
			mu.InstallNativeTestRegistrationIdentity(token, report)
			got := mu.NativeTestRegistrationIdentitySnapshot("/repo")
			if tc == "exact" {
				if !strings.Contains(got, `read_candidates=["packages/widget/tests/test_widget.py"]`) ||
					strings.Count(got, "tests/test_widget.py") != 1 || strings.Contains(got, "borrow.py") {
					t.Fatalf("wrong historical read candidates: %s", got)
				}
			} else if strings.Contains(got, "read_candidates=") {
				t.Fatalf("non-authoritative selector reached planning: %s", got)
			}
			mu.RevokeNativeTestRegistrationAuthorization()
			if mu.NativeTestRegistrationIdentitySnapshot("/repo") != "" {
				t.Fatal("read hint survived revocation")
			}
		})
	}
}
