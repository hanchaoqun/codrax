package writeflow

import (
	"github.com/hanchaoqun/codrax/internal/types"
	"testing"
)

func TestHMC417ProofProgressAuthority(t *testing.T) {
	for _, tc := range []struct {
		name, owner, stage, status string
		want                       bool
	}{
		{"old_direct", "applied", "", "", true},
		{"old_other", "unrelated", "", "", false},
		{"direct", "applied", string(types.StageWriteController), "progress", true},
		{"wrong_source", "unrelated", string(types.StageWriteController), "progress", false},
		{"decision_echo", "applied", "controller", string(ActionAppendBatch), false},
		{"partial", "applied", "", "progress", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := pendingProofIdentityFixture()
			p := &run.ProgressLedger[0]
			p.BatchID, p.Stage, p.Status = tc.owner, tc.stage, tc.status
			if got := PendingControllerProofPlanBatch(&run) != nil; got != tc.want {
				t.Errorf("scheduling authority %t, want %t", got, tc.want)
			}
			if got := CurrentProofPlanningBatch(&run, false) != nil; got != tc.want {
				t.Errorf("planning scope %t, want %t", got, tc.want)
			}
		})
	}
}

func TestHMC417WrongTargetDoesNotUnlockWrites(t *testing.T) {
	run := pendingProofIdentityFixture()
	e := &run.ProgressLedger[0]
	e.Stage, e.Status, e.FollowupBatchID = string(types.StageWriteController), "progress", "other"
	got, err := ApplyWorkflowDecisionToRun(run, WriteWorkflowDecision{
		Action: ActionPlanBatch, Batch: &WriteBatchPlan{ID: "proof", Goal: "new", Purpose: "ordinary", ExpectedPaths: []string{"other.py"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	b := got.Batches[0]
	if b.Purpose != "verification_proof_followup" || len(b.ExpectedPaths) != 1 || b.ExpectedPaths[0] != "pkg/target.py" || CurrentProofPlanningBatch(&got, false) != nil {
		t.Fatalf("stale request unlocked writes or granted proof: %+v", b)
	}
}

func TestHMC417FollowupTargetAndProbeParent(t *testing.T) {
	for _, mode := range []string{"direct", "two_hops", "wrong_target", "wrong_child", "wrong_parent", "legacy_fallback", "untrusted", "not_review", "missing_issuer", "unbound_parent", "old_two_hops"} {
		t.Run(mode, func(t *testing.T) {
			run := pendingProofIdentityFixture()
			issue := run.ProgressLedger[0]
			issue.Stage, issue.Status, issue.FollowupBatchID = string(types.StageWriteController), "progress", "proof"
			if mode == "direct" || mode == "wrong_target" || mode == "legacy_fallback" {
				if mode != "direct" {
					issue.FollowupBatchID = "other"
				}
				if mode != "legacy_fallback" {
					run.ProgressLedger = nil
				}
				run.ProgressLedger = append(run.ProgressLedger, issue)
			} else {
				issue.FollowupBatchID = "review"
				run.Batches[0].DependsOn = []string{"review"}
				run.Batches = append(run.Batches, types.WriteWorkflowBatch{ID: "review", Purpose: "verification_proof_followup", ExecutionMode: types.WriteWorkflowBatchExecutionVerifyOnly})
				probe := issue
				probe.BatchID, probe.ReasonCode, probe.FollowupBatchID = "review", "verification_proof_probe_plan_requested", "proof"
				switch mode {
				case "wrong_child":
					probe.FollowupBatchID = "other"
				case "wrong_parent":
					probe.BatchID = "unrelated"
				case "untrusted":
					probe.Stage = "controller"
				case "not_review":
					run.Batches[1].ExecutionMode = ""
				case "missing_issuer":
					issue.Stage = "controller"
				case "unbound_parent":
					issue.FollowupBatchID = "other"
				case "old_two_hops":
					issue.FollowupBatchID, probe.FollowupBatchID = "", ""
				}
				run.ProgressLedger = []types.WriteWorkflowProgress{issue, probe}
			}
			restored := types.CloneWriteWorkflowRun(run)
			want := mode == "direct" || mode == "two_hops" || mode == "old_two_hops"
			if (CurrentProofPlanningBatch(&restored, false) != nil) != want || (PendingControllerProofPlanBatch(&restored) != nil) != want {
				t.Fatal("planning and scheduling must use only the linked request")
			}
		})
	}
}
