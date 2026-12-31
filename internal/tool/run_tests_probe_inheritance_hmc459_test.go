package tool

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/reportartifact"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/worktree"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Keep two mapped files in every process receipt, but give the retained
// probe only the right-hand call and the new probe only the left-hand call.
func TestHMC459MultiFileReviewPublic(t *testing.T) {
	ctx, owner, follow := existingTestDeliveryPublicFixture(t)
	ctx.WorkDir = t.TempDir()
	root := ctx.RepoRoot
	const right = "right_widget.py"
	for path, body := range map[string]string{
		"widget.py": "def increment(value):\n    return 1 + value\n",
		right:       "def previous(value):\n    return value - 1\n",
	} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	b1575FixtureGit(t, root, "add", "--all")
	b1575FixtureGit(t, root, "-c", "user.name=Codrax Test", "-c", "user.email=codrax-test@example.invalid", "-c", "core.hooksPath=/dev/null", "commit", "-qm", "both")
	head := strings.TrimSpace(b1575FixtureGit(t, root, "rev-parse", "HEAD"))
	diff, err := worktree.CaptureCommitPatch(root, head)
	if err != nil {
		t.Fatal(err)
	}
	effect := writeflow.PatchEffectRecordFromUnifiedDiff(owner.ID, "", "applied_commit", head+"^", head, diff)
	owner.AppliedCommitSHA, owner.PatchEffect = head, &effect
	owner.TargetPaths = []string{"widget.py", right}
	owner.Changes = append(owner.Changes, types.FileChange{Path: right, Kind: "create"})
	const note = "call previous(-5) once"
	ir := &types.WriteAnalysisIR{Request: types.WriteRequestModel{RawRequest: note, Constraints: []types.WriteConstraint{{Kind: "observe_call", Target: right + "::previous(-5)", Note: note}}}}
	owner.WriteAnalysisIR, follow.WriteAnalysisIR = ir, ir
	retained := types.VerificationProbe{ID: "other", Language: "python", ChangedSymbolRefs: []string{"path:" + right}, Code: "from right_widget import previous\nresult = previous(-5)\n"}
	owner.VerificationProbes = []types.VerificationProbe{retained}
	verifyPartialProcessReview(t, ctx, owner, follow, retained, func(before *types.ChangeReport, x *types.VerificationProbeTargetExecutionReceipt) {
		if !before.Passed || len(x.Targets) != 2 || !slices.Equal(types.ResolveVerificationProbeTargetExecution(owner, retained, before).Paths, []string{right}) {
			t.Fatalf("invalid source: %s %+v", before.FailureSummary, x)
		}
	})
}

func verifyPartialProcessReview(t *testing.T, ctx *types.BusContext, owner, follow *types.ChangePlan, retained types.VerificationProbe, check func(*types.ChangeReport, *types.VerificationProbeTargetExecutionReceipt)) {
	t.Helper()
	d, ok := types.VerificationDeliverySnapshotFromAppliedPlan(owner)
	if !ok {
		t.Fatal("invalid applied fixture")
	}
	follow.TargetPaths = owner.TargetPaths
	follow.CumulativeVerificationScope = &types.CumulativeVerificationScope{
		SourcePlanIDs: []string{owner.ID}, AppliedSources: []types.VerificationDeliverySnapshot{d},
		TargetPaths: owner.TargetPaths, VerificationProbes: owner.VerificationProbes,
	}
	run := &types.WriteWorkflowRun{RunID: "r", Status: types.WriteWorkflowRunInProgress, ActiveBatchID: "origin", Batches: []types.WriteWorkflowBatch{
		{ID: "origin", PlanID: owner.ID},
		{ID: "review", ExecutionMode: types.WriteWorkflowBatchExecutionVerifyOnly, Purpose: "verification_proof_followup"},
		{ID: "proof", PlanID: follow.ID, ExecutionMode: types.WriteWorkflowBatchExecutionVerifyOnly, Purpose: "verification_proof_followup", DependsOn: []string{"review"}},
	}, ProgressLedger: []types.WriteWorkflowProgress{
		{Stage: string(types.StageWriteController), Status: "progress", BatchID: "origin", FollowupBatchID: "review", ReasonCode: "verification_proof_followup_requested"},
		{Stage: string(types.StageWriteController), Status: "progress", BatchID: "review", FollowupBatchID: "proof", ReasonCode: "verification_proof_probe_plan_requested"},
	}}
	verify := func(batch string, p *types.ChangePlan, c context.Context) *types.ChangeReport {
		t.Helper()
		ctx.Ctx, run.ActiveBatchID = c, batch
		ctx.Mutable.SetWriteWorkflowRun(run)
		ctx.Mutable.SetChangePlan(p)
		ctx.Mutable.ResetChangeReport()
		return existingTestDeliveryPublicRun(t, ctx)
	}
	find := func(r *types.ChangeReport, id string) types.ExecutedCommand {
		t.Helper()
		var commands []types.ExecutedCommand
		for _, cmd := range r.ExecutedCommands {
			if e := cmd.ProbeExecution; e != nil && e.TargetExecution != nil && e.TargetExecution.ProbeID == id {
				commands = append(commands, cmd)
			}
		}
		if len(commands) != 1 {
			t.Fatalf("want one %s in %s, got %d", id, r.PlanID, len(commands))
		}
		return commands[0]
	}
	capture, grant := WithProbeReviewSource(context.Background())
	before := verify("origin", owner, capture)
	first := find(before, retained.ID)
	check(before, first.ProbeExecution.TargetExecution)
	published, err := reportartifact.PublishSnapshot(t.TempDir(), before)
	if err != nil {
		t.Fatal(err)
	}
	ref := published.ReportID
	run.Batches[0].VerifyRef = ref
	inherited := grant.Inheritance()
	if inherited == nil {
		t.Fatal("no active grant")
	}
	middle := verify("review", owner, grant.Review(context.Background(), "r", "origin", ref, before))
	after := verify("proof", follow, inherited.ReviewInherited(context.Background(), "r", "origin", ref, owner, before))
	for phase, report := range map[string]*types.ChangeReport{"review": middle, "proof": after} {
		cmd := find(report, retained.ID)
		if cmd.ReviewedProbeReportID != ref || !reflect.DeepEqual(first.ProbeExecution, cmd.ProbeExecution) {
			t.Errorf("%s reran retained probe: %s -> %s", phase, first.ProbeExecution.ExecutionID, cmd.ProbeExecution.ExecutionID)
		}
	}
	fresh := find(after, follow.VerificationProbes[0].ID)
	if fresh.ReviewedProbeReportID != "" || fresh.ProbeExecution.TargetExecution.PlanID != follow.ID || fresh.ProbeExecution.ExecutionID == first.ProbeExecution.ExecutionID {
		t.Error("fresh probe was not independently executed")
	}
	history := types.VerificationCallerHistory{
		Selected: []types.VerificationProofArtifact{{Plan: owner, Report: before}},
		Attempts: []types.VerificationProofArtifact{{Plan: owner, Report: middle}},
	}
	if got := types.RenderWorkflowCallerObservations(follow, after, history, true); !strings.Contains(got, "previous(-5) = -6") {
		t.Errorf("single observed call lost: %s", got)
	}
	if len(types.ResolveVerificationProbeTargetExecution(follow, retained, after).Paths) != 0 {
		t.Error("inherited process acquired fresh coverage")
	}
}
