package loopkernel

import (
	"path/filepath"
	"strings"

	"github.com/hanchaoqun/codrax/internal/reportartifact"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/worktree"
)

// A source run checkpoint and its successful apply/observe receipts own the
// execution locator. Neither the registration's claimed root, nor a path
// prefix, a mutable git ref, or an unqualified slice status proves ownership.
// Classifying this read-only batch only needs the persisted relation; no git
// commands or filesystem work (including resolving a ref at *today's* HEAD).
func verifiedRegistrationSliceScope(run types.WriteWorkflowRun, p *types.ChangePlan, b *types.WriteWorkflowBatch, d types.VerificationDeliverySnapshot) bool {
	if len(b.Slices) != 1 || b.ID == run.ActiveBatchID || b.ExecutionMode == types.WriteWorkflowBatchExecutionVerifyOnly ||
		b.Status != types.WriteWorkflowBatchComplete || b.Purpose == "verification_proof_followup" || b.Purpose == "impact_and_verification_proof_followup" ||
		!verifiedObserveTerminal(b.Completion) {
		return false
	}
	s, e := b.Slices[0], d.PatchEffect
	if s.ID == "" || s.PlanID != d.SourcePlanID || s.ID != e.SliceID || s.ID != b.ActiveSliceID ||
		s.Status != types.ChangePlanSliceVerified || !verifiedObserveTerminal(s.Completion) || s.Checkpoint == nil ||
		len(s.DependsOnSlices) != 0 || s.Restore != nil || e.Source != "applied_commit" || e.HeadRef != d.AppliedCommitSHA {
		return false
	}
	c := s.Checkpoint
	if (c.Ref != d.AppliedCommitSHA && c.Ref != worktree.AppliedRef(d.SourcePlanID)) ||
		c.Ref != s.ApplyRef || c.Ref != b.ApplyRef || c.CommitSHA != d.AppliedCommitSHA ||
		c.Source != "slice_apply" || c.WorktreePath == "" || c.WorktreePath != p.WorktreePath || !registrationWorktreeOf(run.Identity, p, c.WorktreePath) ||
		!types.NativeTestRegistrationMatchesRun(p, &run, c.WorktreePath) {
		return false
	}
	if !reportartifact.IsExactID(s.VerifyRef) || !strings.HasPrefix(s.VerifyRef, d.SourcePlanID+".") ||
		s.VerifyRef != s.ObserveRef || s.VerifyRef != b.VerifyRef ||
		!verifiedRegistrationAttempts(b.Attempts, d.SourcePlanID, c.Ref, b.VerifyRef, "verify") ||
		!verifiedRegistrationAttempts(s.Attempts, d.SourcePlanID, c.Ref, s.VerifyRef, "observe") {
		return false
	}
	// A group of slices, a follow-up adding paths, or a receipt for a
	// different effect is not evidence for this one source domain.
	affected := map[string]bool{}
	for _, f := range e.Files {
		if f.Path == "" {
			return false
		}
		affected[f.Path] = true
		if f.OldPath != "" {
			affected[f.OldPath] = true
		}
	}
	for _, paths := range [][]string{p.TargetPaths, s.Paths, b.ExpectedPaths} {
		if len(paths) == 0 || len(paths) != len(affected) {
			return false
		}
		seen := map[string]bool{}
		for _, path := range paths {
			if !affected[path] || seen[path] {
				return false
			}
			seen[path] = true
		}
	}
	return true
}

func verifiedObserveTerminal(c *types.WriteWorkflowCompletion) bool {
	return c != nil && c.Verdict == types.WriteWorkflowCompletionVerified && c.Source == "slice_observe"
}

func registrationWorktreeOf(id *types.WriteWorkflowRepoIdentity, p *types.ChangePlan, worktree string) bool {
	if id == nil || !filepath.IsAbs(worktree) || filepath.Clean(worktree) != worktree ||
		id.BaseHeadSHA == "" || id.BaseHeadSHA != p.WorktreeBaseSHA || !id.RepoFingerprint.Available ||
		id.RepoFingerprint.Kind != "git_head" || id.RepoFingerprint.Head != id.BaseHeadSHA {
		return false
	}
	// Legacy checkpoints store the source worktree, not a separate mapping
	// for arbitrarily relocated runtime anchors. Restrict that old form to
	// the owned default workspace. Do not interchange the main and worktree roots.
	return filepath.IsAbs(id.CanonicalRepoRoot) && filepath.Clean(id.CanonicalRepoRoot) == id.CanonicalRepoRoot &&
		filepath.Dir(worktree) == filepath.Join(id.CanonicalRepoRoot, ".codrax", "worktrees")
}

// Inspect history in order: a new attempt after a successful observation is
// not proof of the new attempt. An earlier unverified observation can be
// retried; only the current successful receipt must match both terminals.
func verifiedRegistrationAttempts(attempts []types.WriteWorkflowAttempt, planID, ref, report, terminalKind string) bool {
	applied, verified := false, false
	for _, a := range attempts {
		switch a.Kind {
		case "apply":
			if a.PlanID != planID {
				return false
			}
			verified = false
			switch a.Status {
			case "started":
				if a.ArtifactRef != "" {
					return false
				}
				applied = false
			case "applied":
				if a.ArtifactRef != ref {
					return false
				}
				applied = true
			default:
				return false
			}
		case "observe", "verify":
			if a.Kind != terminalKind || a.PlanID != planID {
				return false
			}
			verified = applied && a.Status == "passed" && a.ReportID == report && a.ArtifactRef == report
		}
	}
	return verified
}
