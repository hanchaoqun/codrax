package tool

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/hanchaoqun/codrax/internal/reportartifact"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC458ReplayPublic(t *testing.T) {
	ctx, owner, follow := existingTestDeliveryPublicFixture(t)
	ctx.WorkDir = t.TempDir()
	original := follow.VerificationProbes[0]
	original.ID = "original"
	owner.BehaviorContracts = follow.BehaviorContracts
	owner.VerificationProbes = []types.VerificationProbe{original}
	follow.CumulativeVerificationScope.VerificationProbes = []types.VerificationProbe{original}
	run := &types.WriteWorkflowRun{RunID: "r", Status: types.WriteWorkflowRunInProgress, ActiveBatchID: "origin", Batches: []types.WriteWorkflowBatch{
		{ID: "origin", PlanID: owner.ID},
		{ID: "review", ExecutionMode: types.WriteWorkflowBatchExecutionVerifyOnly, Purpose: "verification_proof_followup"},
		{ID: "proof", PlanID: follow.ID, ExecutionMode: types.WriteWorkflowBatchExecutionVerifyOnly, Purpose: "verification_proof_followup", DependsOn: []string{"review"}},
	}, ProgressLedger: []types.WriteWorkflowProgress{
		{Stage: string(types.StageWriteController), Status: "progress", BatchID: "origin", FollowupBatchID: "review", ReasonCode: "verification_proof_followup_requested"},
		{Stage: string(types.StageWriteController), Status: "progress", BatchID: "review", FollowupBatchID: "proof", ReasonCode: "verification_proof_probe_plan_requested"},
	}}
	ctx.Mutable.SetWriteWorkflowRun(run)
	ctx.Mutable.SetChangePlan(owner)
	capture, grant := WithProbeReviewSource(context.Background())
	ctx.Ctx = capture
	before := existingTestDeliveryPublicRun(t, ctx)
	if !before.Passed || grant.last.Load() == nil {
		t.Fatalf("source not captured: %s %v", before.VerificationStatus, before.WorktreeAudit)
	}
	probe := func(report *types.ChangeReport, id string) types.ExecutedCommand {
		t.Helper()
		var matches []types.ExecutedCommand
		for _, cmd := range report.ExecutedCommands {
			if e := cmd.ProbeExecution; e != nil && e.TargetExecution != nil && e.TargetExecution.ProbeID == id {
				matches = append(matches, cmd)
			}
		}
		if len(matches) != 1 {
			t.Fatalf("want one command for %s, got %d", id, len(matches))
		}
		return matches[0]
	}
	first := probe(before, original.ID)
	published, err := reportartifact.PublishSnapshot(t.TempDir(), before)
	if err != nil {
		t.Fatal(err)
	}
	ref := published.ReportID
	run.Batches[0].VerifyRef = ref
	run.ActiveBatchID = "review"
	ctx.Mutable.SetWriteWorkflowRun(run)
	inheritedGrant := grant.Inheritance()
	if inheritedGrant == nil || grant.Inheritance() != nil || inheritedGrant.Inheritance() != nil {
		t.Fatal("the producer can transfer inheritance exactly once")
	}
	ctx.Ctx = grant.Review(context.Background(), "r", "origin", ref, before)
	intermediate := existingTestDeliveryPublicRun(t, ctx)
	if probe(intermediate, original.ID).ReviewedProbeReportID != ref {
		t.Fatal("ordinary single-hop review lost")
	}
	run.ActiveBatchID = "proof"
	ctx.Mutable.SetWriteWorkflowRun(run)
	ctx.Mutable.SetChangePlan(follow)
	ctx.Ctx = inheritedGrant.ReviewInherited(context.Background(), "r", "origin", ref, owner, before)
	after := existingTestDeliveryPublicRun(t, ctx)
	inherited := probe(after, original.ID)
	if inherited.ReviewedProbeReportID != ref || !reflect.DeepEqual(first.ProbeExecution, inherited.ProbeExecution) {
		t.Errorf("retained probe rerun or rebound: %s -> %s", first.ProbeExecution.ExecutionID, inherited.ProbeExecution.ExecutionID)
	}
	fresh := probe(after, follow.VerificationProbes[0].ID)
	if fresh.ReviewedProbeReportID != "" || fresh.ProbeExecution.ExecutionID == first.ProbeExecution.ExecutionID || fresh.ProbeExecution.TargetExecution.PlanID != follow.ID {
		t.Fatal("new probe must run even with identical code")
	}
	if len(types.ResolveVerificationProbeTargetExecution(follow, original, after).Paths) != 0 ||
		len(types.ResolveVerificationProbeTargetExecution(owner, original, before).Paths) != 1 {
		t.Fatal("execution evidence must remain owned by the source")
	}
	if claimProbeReview(ctx, "pre_suite_verification_probe") != nil ||
		inheritedGrant.ReviewInherited(context.Background(), "r", "origin", ref, owner, before).Value(probeReviewKey{}) != nil {
		t.Fatal("grant reused")
	}
	review := ctx.Ctx.Value(probeReviewKey{}).(*probeReview)
	for _, name := range []string{"shadow", "definition", "duplicate", "generation", "archived", "not-issued", "wrong-report", "different-run"} {
		t.Run(name, func(t *testing.T) {
			p, scope, workflow := *follow, *follow.CumulativeVerificationScope, *run
			p.CumulativeVerificationScope = &scope
			switch name {
			case "shadow":
				p.VerificationProbes = []types.VerificationProbe{original}
			case "definition":
				changed := original
				changed.TimeoutSeconds++
				scope.VerificationProbes = []types.VerificationProbe{changed}
			case "duplicate":
				scope.VerificationProbes = []types.VerificationProbe{original, original}
			case "generation":
				d := types.CloneVerificationDeliverySnapshot(scope.AppliedSources[0])
				d.PatchEffect.RecordID += "-new"
				scope.AppliedSources = []types.VerificationDeliverySnapshot{d}
			case "archived":
				p.Status = types.PlanStatusMerged
			case "not-issued":
				workflow.ProgressLedger = run.ProgressLedger[:1]
			case "wrong-report":
				workflow.Batches = append([]types.WriteWorkflowBatch(nil), run.Batches...)
				workflow.Batches[0].VerifyRef = "other"
			case "different-run":
				workflow.RunID += "-other"
			}
			ctx.Mutable.SetWriteWorkflowRun(&workflow)
			defer ctx.Mutable.SetWriteWorkflowRun(run)
			if _, ok := review.inheritedProbe(ctx, &p, original); ok {
				t.Fatal("ineligible inheritance")
			}
		})
	}
	if _, ok := review.inheritedProbe(ctx, follow, original); !ok {
		t.Fatal("negative controls damaged the valid declaration")
	}
	if err := os.WriteFile(filepath.Join(ctx.RepoRoot, "widget.py"), []byte("# drift"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, ok := review.execution(ctx, follow, original, "pre_suite_verification_probe", nil); ok {
		t.Fatal("dirty source accepted")
	}
}
