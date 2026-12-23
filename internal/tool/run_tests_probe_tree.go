package tool

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/worktree"
)

// A review may cite the source pair only when both real checkouts still
// match. Never mutate an index or repair a tree to make it eligible.
func probeTreeAt(parent context.Context, root string, baseline bool) *types.ProbeProcessTree {
	if root == "" {
		return nil
	}
	root = verificationProbeCanonicalAbs(root)
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	git := func(args ...string) ([]byte, error) {
		return pythonTargetGit(ctx, root, 8192, append([]string{"--no-optional-locks"}, args...)...)
	}
	top, err := git("rev-parse", "--show-toplevel")
	if err != nil || strings.TrimSuffix(string(top), "\n") != root {
		return nil
	}
	head, err := git("show", "-s", "--format=%H %T", "--no-show-signature", "HEAD")
	fields := strings.Fields(string(head))
	if err != nil || len(fields) != 2 {
		return nil
	}
	snapshot := &types.ProbeProcessTree{Root: root, Commit: fields[0], Tree: fields[1]}
	status, err := git("status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return nil
	}
	if len(status) == 0 {
		return snapshot
	}
	// The controller can append only its runtime ignore block in the main
	// checkout. Do not exempt the path wholesale, including staged changes.
	if !baseline || !bytes.Equal(status, []byte(" M .gitignore\x00")) {
		return nil
	}
	path := filepath.Join(root, ".gitignore")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil
	}
	entry, err := git("ls-tree", snapshot.Commit, "--", ".gitignore")
	if err != nil || !(bytes.HasPrefix(entry, []byte("100644 blob ")) && info.Mode()&0111 == 0 || bytes.HasPrefix(entry, []byte("100755 blob ")) && info.Mode()&0100 != 0) {
		return nil
	}
	before, err := pythonTargetGit(ctx, root, 1<<20, "show", snapshot.Commit+":.gitignore")
	if err != nil {
		return nil
	}
	after, err := readPythonTargetRegular(path, 1<<20)
	if err != nil || !worktree.IsCodraxRuntimeIgnoreAppend(before, after) {
		return nil
	}
	snapshot.RuntimeIgnoreSHA256 = pythonTargetSHA(after)
	return snapshot
}

func (r *probeReview) pairedBaseline(ctx *types.BusContext, plan *types.ChangePlan, probe types.VerificationProbe, current *types.VerificationProbeExecutionReceipt) (types.ExecutedCommand, bool) {
	var old types.ExecutedCommand
	if current.ProcessTree == nil || current.ProcessTree.AssertionFailed || probe.ID == "" || current.DefinitionSHA256 != verificationProbeExecutionDigest(probe) {
		return old, false
	}
	count := 0
	for _, p := range types.ChangePlanVerificationProbes(plan) {
		if p.ID == probe.ID {
			count++
		}
	}
	if count != 1 {
		return old, false
	}
	for _, cmd := range r.report.ExecutedCommands {
		e := cmd.ProbeExecution
		if e == nil || e == current || e.DefinitionSHA256 != current.DefinitionSHA256 {
			continue
		}
		if old.ProbeExecution != nil || cmd.Source != verificationProbeBaselineSource || cmd.Framework != "python" || cmd.Runner != "verification_probe" ||
			cmd.ReviewedProbeReportID != "" || cmd.Outcome != types.ExecutedCommandOutcomeExpectedFailureObserved || cmd.ExitCode != 1 ||
			cmd.ReasonCode != verificationProbeBaselineObservedReasonCode || e.ProcessTree == nil || !e.ProcessTree.AssertionFailed ||
			e.InvocationSHA256 != current.InvocationSHA256 || e.ExecutionID == current.ExecutionID || types.VerificationProbeTargetInvocationSHA256(e) == "" {
			return old, false
		}
		old = cmd
	}
	e := old.ProbeExecution
	if e == nil {
		return old, false
	}
	main := verificationProbeCanonicalAbs(ctx.MainRepoRoot)
	wd, _, err := resolveVerificationProbeWorkingDir(main, probe.WorkingDir, probe.Language)
	if err != nil || wd != e.WorkingDir {
		return old, false
	}
	exe, err := exec.LookPath(pythonRuntimeInterpreter(main, main, wd))
	if err != nil || exe != e.Executable {
		return old, false
	}
	now := probeTreeAt(ctx.Context(), ctx.RepoRoot, false)
	base := probeTreeAt(ctx.Context(), ctx.MainRepoRoot, true)
	if now == nil || base == nil || now.Root == base.Root || *now != *current.ProcessTree || now.Commit != plan.AppliedCommitSHA ||
		plan.PatchEffect == nil || plan.PatchEffect.Source != "applied_commit" ||
		(plan.WorktreeBaseSHA != "" && base.Commit != plan.WorktreeBaseSHA) {
		return old, false
	}
	base.AssertionFailed = true
	if *base != *e.ProcessTree {
		return old, false
	}
	// Support only a single applied commit over this exact main snapshot.
	// A merge, a partial history or a cumulative range needs fresh execution.
	deadline, cancel := context.WithTimeout(ctx.Context(), 3*time.Second)
	defer cancel()
	parents, err := pythonTargetGit(deadline, now.Root, 256, "rev-list", "--parents", "-n", "1", now.Commit)
	return old, err == nil && strings.TrimSpace(string(parents)) == now.Commit+" "+base.Commit
}

func beginProbeTree(ctx *types.BusContext, probe types.VerificationProbe, source string) *types.ProbeProcessTree {
	if !probe.ExpectsBaselineFailure || (source != "pre_suite_verification_probe" && source != verificationProbeBaselineSource) || ctx.Context().Value(probeCaptureKey{}) == nil {
		return nil
	}
	return probeTreeAt(ctx.Context(), ctx.RepoRoot, source == verificationProbeBaselineSource)
}

func finishProbeTree(ctx *types.BusContext, before *types.ProbeProcessTree, receipt *types.VerificationProbeExecutionReceipt, source string, status pythonVerificationProbeStatus, exit int, outcome string, passed bool) {
	if before == nil || receipt == nil || outcome != types.ExecutedCommandOutcomeExecuted {
		return
	}
	baseline := source == verificationProbeBaselineSource
	if baseline {
		if passed || status.Outcome != "assertion_failed" || status.ExitCode != 1 || exit != 1 {
			return
		}
	} else if !passed || status.Outcome != "passed" || status.ExitCode != 0 || exit != 0 {
		return
	}
	after := probeTreeAt(ctx.Context(), ctx.RepoRoot, baseline)
	if after != nil && *before == *after {
		after.AssertionFailed = baseline
		receipt.ProcessTree = after
	}
}
