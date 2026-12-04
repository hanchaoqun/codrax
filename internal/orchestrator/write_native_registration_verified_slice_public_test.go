package orchestrator

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/loopkernel"
	"github.com/hanchaoqun/codrax/internal/reportartifact"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/worktree"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Real isolated git delivery, public source edit, native test execution and
// registered read-only plan. Independently persisted workflow shapes below
// describe the same commit / exact report, not fresh executions or authority.
func TestNativeRegistrationVerifiedSliceScopePublic(t *testing.T) {
	const sliceID = "increment-slice"
	f := newControllerRegistrationFixtureForDelivery(t, sliceID)
	bus := f.o.busCtx
	mainRoot, executionRoot := bus.MainRepoRoot, bus.RepoRoot
	base := strings.TrimSpace(runGitForWorkflowRestoreTest(t, mainRoot, "rev-parse", "HEAD"))
	if mainRoot == executionRoot || base == f.head {
		t.Fatal("not an isolated applied source")
	}
	recovery, err := worktree.TagAppliedCommit(mainRoot, f.source.ID, f.head)
	if err != nil {
		t.Fatal(err)
	}
	report := bus.Mutable.ChangeReport()
	if report == nil || !report.Passed {
		t.Fatal("no passing original source report")
	}
	publication, err := reportartifact.PublishSnapshot(t.TempDir(), report)
	if err != nil {
		t.Fatal(err)
	}
	reportID := publication.ReportID
	p := f.register(t, "emit_change_plan", true)
	p.WorktreePath, p.WorktreeBaseSHA = executionRoot, base
	r := bus.Mutable.WriteWorkflowRun()
	r.Identity = &types.WriteWorkflowRepoIdentity{IdentitySchema: types.WriteWorkflowRepoIdentitySchemaVersion, CanonicalRepoRoot: mainRoot, BaseHeadSHA: base, RepoFingerprint: types.ReadRunRepoFingerprint{Kind: "git_head", Available: true, Head: base}}
	source := &r.Batches[0]
	if source.PlanID != f.source.ID {
		t.Fatal("wrong source generation")
	}
	makeTerminal := func() *types.WriteWorkflowCompletion {
		return &types.WriteWorkflowCompletion{Verdict: types.WriteWorkflowCompletionVerified, Source: "slice_observe", ReasonCode: "tests_passed"}
	}
	app := types.WriteWorkflowAttempt{Kind: "apply", Status: "applied", PlanID: source.PlanID, ArtifactRef: recovery}
	verify := types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: source.PlanID, ArtifactRef: reportID, ReportID: reportID}
	observe := verify
	observe.Kind = "observe"
	start := app
	start.Status, start.ArtifactRef = "started", ""
	source.ExpectedPaths, source.Attempts = []string{"value.py"}, []types.WriteWorkflowAttempt{app, verify}
	source.ActiveSliceID, source.ApplyRef, source.VerifyRef, source.Completion = sliceID, recovery, reportID, makeTerminal()
	source.Slices = []types.WriteWorkflowSlice{{ID: sliceID, PlanID: source.PlanID, Status: types.ChangePlanSliceVerified, Paths: []string{"value.py"}, ApplyRef: recovery, VerifyRef: reportID, ObserveRef: reportID, Completion: makeTerminal(), Attempts: []types.WriteWorkflowAttempt{start, app, observe}, Checkpoint: &types.WriteWorkflowCheckpoint{Source: "slice_apply", Ref: recovery, CommitSHA: f.head, WorktreePath: executionRoot}}}
	type input struct {
		Run  types.WriteWorkflowRun
		Plan types.ChangePlan
	}
	b, err := json.Marshal(input{Run: *r, Plan: *p})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"matched", "earlier_failed_observe_retried", "missing_source_terminal", "missing_slice_terminal", "wrong_checkpoint_version", "unbound_recovery_ref", "wrong_worktree", "wrong_main_root", "swapped_main_and_worktree", "wrong_base", "different_parent", "additional_slice", "missing_completed_apply", "reapply_after_observe", "failed_latest_verify", "mismatched_report", "different_report_owner", "active_source_target", "stale_registration", "source_effect_changed"} {
		t.Run(mode, func(t *testing.T) {
			var in input
			if err := json.Unmarshal(b, &in); err != nil {
				t.Fatal(err)
			}
			run, plan := &in.Run, &in.Plan
			bat := &run.Batches[0]
			s := &bat.Slices[0]
			switch mode {
			case "earlier_failed_observe_retried":
				bad := observe
				bad.Status = "failed"
				bad.ReportID = "prior"
				s.Attempts = append(append(append([]types.WriteWorkflowAttempt{}, s.Attempts[:2]...), bad), observe)
			case "missing_source_terminal":
				bat.Completion = nil
			case "missing_slice_terminal":
				s.Completion = nil
			case "wrong_checkpoint_version":
				s.Checkpoint.CommitSHA = base
			case "unbound_recovery_ref":
				s.Checkpoint.Ref, bat.ApplyRef, s.ApplyRef = "foreign-ref", "foreign-ref", "foreign-ref"
				s.Attempts[1].ArtifactRef, bat.Attempts[0].ArtifactRef = "foreign-ref", "foreign-ref"
			case "wrong_worktree":
				s.Checkpoint.WorktreePath = filepath.Join(mainRoot, ".codrax", "worktrees", "other")
			case "wrong_main_root":
				run.Identity.CanonicalRepoRoot = filepath.Dir(mainRoot)
			case "swapped_main_and_worktree":
				run.Identity.CanonicalRepoRoot = executionRoot
			case "wrong_base":
				run.Identity.BaseHeadSHA = f.head
			case "different_parent":
				s.PlanID = "different-plan"
			case "additional_slice":
				bat.Slices = append(bat.Slices, *s)
			case "missing_completed_apply":
				s.Attempts = []types.WriteWorkflowAttempt{start, observe}
			case "reapply_after_observe":
				s.Attempts = append(s.Attempts, app)
			case "failed_latest_verify":
				bad := verify
				bad.Status = "unverified"
				bat.Attempts = append(bat.Attempts, bad)
			case "mismatched_report":
				s.VerifyRef = "previous-report"
			case "different_report_owner":
				wrong := "another-plan." + strings.Repeat("a", 64) + ".report.json"
				s.VerifyRef, s.ObserveRef, bat.VerifyRef = wrong, wrong, wrong
				s.Attempts[2].ReportID, s.Attempts[2].ArtifactRef, bat.Attempts[1].ReportID, bat.Attempts[1].ArtifactRef = wrong, wrong, wrong, wrong
			case "active_source_target":
				run.Batches[1].ExpectedPaths = append(run.Batches[1].ExpectedPaths, "unrelated.py")
			case "stale_registration":
				run.NativeTestRegistrations[0].Digest = "outdated"
			case "source_effect_changed":
				plan.CumulativeVerificationScope.AppliedSources[0].PatchEffect.SliceID = "other"
			}
			want := mode == "matched" || mode == "earlier_failed_observe_retried"
			before, _ := json.Marshal(in)
			if got := loopkernel.WorkflowRegistrationHasNoNewSourceOwnerObligation(*run, plan); got != want {
				t.Fatalf("scope=%t want %t, independent seal=%t history=%t", got, want, types.NativeTestRegistrationMatchesRun(plan, run, executionRoot), loopkernel.WorkflowLocalizationAppliedHistoryCovered(*run, plan))
			}
			if loopkernel.WorkflowRegistrationReusesVerifiedSource(*run, plan) {
				t.Fatal("broadened separate reuse API")
			}
			v := writeflow.DeriveWorkflowExecutionView(types.ModeApply, *run, plan)
			if want && v.LocalizationGateEligible {
				t.Fatalf("still localized verified source: %+v", v.Localization)
			}
			after, _ := json.Marshal(in)
			if string(before) != string(after) {
				t.Fatal("classification mutated persisted input")
			}
		})
	}
}
