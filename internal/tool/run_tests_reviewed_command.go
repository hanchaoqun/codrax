package tool

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A private, one-shot operator capability, not a parameter of any model tool.
// Never populate from command_invocations, plan files, the repo or the request.
type ReviewedCommand struct {
	spec       types.WriteCommandObservation
	executable string
	used       atomic.Bool
	held       atomic.Pointer[retainedCommand]
}

type retainedCommand struct {
	root    string
	receipt *types.RetainedIndependentExecution
}
type reviewedCommandKey struct{}

func ParseReviewedCommand(raw string) (*ReviewedCommand, error) {
	// Positional JSON avoids duplicate keys. Reject nulls (Go would otherwise
	// silently decode one to the empty string, which is a valid argument).
	var words []*string
	invalid := errors.New("--observe-command requires [\"relative directory\",\"program\", ...] with exact JSON string arguments")
	if !utf8.ValidString(raw) || len(raw) > 128<<10 || json.Unmarshal([]byte(raw), &words) != nil || len(words) < 2 || len(words) > writeInvocationArgLimit+1 {
		return nil, invalid
	}
	a := &ReviewedCommand{}
	n := 0
	for i, w := range words {
		if w == nil || strings.ContainsAny(*w, "\x00\ufffd") {
			return nil, invalid
		}
		if i == 0 {
			if !fs.ValidPath(*w) || !filepath.IsLocal(*w) || strings.ContainsAny(*w, "\\:") || len(*w) > 4096 {
				return nil, invalid
			}
			a.spec.WorkingDir = *w
		} else {
			n += len(*w)
			if n > 16384 {
				return nil, invalid
			}
			a.spec.Argv = append(a.spec.Argv, *w)
		}
	}
	name := a.spec.Argv[0]
	if strings.TrimSpace(name) == "" || filepath.Base(name) != name || strings.HasPrefix(name, "-") {
		return nil, invalid
	}
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		return nil, errors.New("--observe-command needs an installed executable on an absolute PATH entry")
	}
	a.executable = path
	return a, nil
}

func (a *ReviewedCommand) Bind(ctx context.Context) context.Context {
	return context.WithValue(ctx, reviewedCommandKey{}, a)
}

// ReviewedCommandReportRequested corroborates an analyzer's channel binding
// against the current objective and the operator's separate, run-local spec.
// It neither exposes nor consumes the capability. Execution and verification
// still need the independent delivery and process checks below.
func ReviewedCommandReportRequested(bus *types.BusContext, raw string, o *types.WriteCommandObservation) bool {
	if bus == nil || bus.Mode != types.ModeApply || bus.Mutable == nil || o == nil || len(o.Argv) == 0 ||
		raw == "" || raw != strings.TrimSpace(types.StripConversationPrefix(bus.Mutable.Objective())) {
		return false
	}
	a, _ := bus.Context().Value(reviewedCommandKey{}).(*ReviewedCommand)
	if a == nil || a.spec.SpecID() != o.SpecID() {
		return false
	}
	// A standalone invocation need not share a request with an existing
	// test; in that case the mixed-declaration check may not have run.
	return o.LiteralSupport == types.WriteCommandArgvMention || o.LiteralSupport == types.WriteCommandScopedMention ||
		o.LiteralSupport == "" && legacyCommandMention(raw, o.Argv)
}

// Consume all bytes even on overflow so the child cannot block on a full
// pipe. A truncated stream cannot witness any channel.
type commandCapture struct {
	buf      bytes.Buffer
	overflow bool
}

func (b *commandCapture) Write(p []byte) (int, error) {
	n := min(len(p), 65536-b.buf.Len())
	b.overflow = b.overflow || n < len(p)
	_, _ = b.buf.Write(p[:n])
	return len(p), nil
}

// Check the physical *linked* checkout against Git's common repository. A
// string inequality with main alone would accept a symlink or unrelated clone.
func independentCommandDirectory(ctx *types.BusContext, plan *types.ChangePlan, wd string) string {
	root := repositoryReadPhysicalIdentity(ctx.RepoRoot)
	main := repositoryReadPhysicalIdentity(ctx.MainRepoRoot)
	if root == "" || main == "" || root == main || repositoryReadPhysicalIdentity(ctx.WorktreePath) != root || repositoryReadPhysicalIdentity(plan.WorktreePath) != root {
		return ""
	}
	dir := filepath.Join(root, filepath.FromSlash(wd))
	if repositoryReadPhysicalIdentity(dir) != dir {
		return ""
	}
	deadline, cancel := context.WithTimeout(ctx.Context(), 3*time.Second)
	defer cancel()
	gitPath := func(repo, flag string) string {
		path, err := pythonTargetGit(deadline, repo, 8192, "rev-parse", "--path-format=absolute", flag)
		if err != nil {
			return ""
		}
		return repositoryReadPhysicalIdentity(strings.TrimSuffix(string(path), "\n"))
	}
	common := gitPath(main, "--git-common-dir")
	if common == "" || gitPath(root, "--git-common-dir") != common || gitPath(dir, "--show-toplevel") != root {
		return ""
	}
	gitdir := gitPath(root, "--git-dir")
	if gitdir == "" || gitdir == common || gitdir == gitPath(main, "--git-dir") || repositoryReadPhysicalIdentity(filepath.Join(gitdir, "gitdir")) == "" {
		return ""
	}
	back, err := os.ReadFile(filepath.Join(gitdir, "gitdir"))
	if err != nil || repositoryReadPhysicalIdentity(strings.TrimSuffix(string(back), "\n")) != filepath.Join(root, ".git") {
		return ""
	}
	return dir
}

// Shell source is fixed. Neither executable nor arguments are interpolated.
// Exit 126/127 is ambiguous with a launcher failure and is never certified.
func (a *ReviewedCommand) run(ctx context.Context, dir string) ([]byte, []byte, int, bool) {
	caps := verifyResourceCaps()
	args := append([]string{"-c", wrapShellCommandWithCaps("exec \"$@\"", caps), "codrax-verify", a.executable}, a.spec.Argv[1:]...)
	cmd := exec.Command("/bin/sh", args...)
	if runtime.GOOS == "windows" {
		cmd = exec.Command(a.executable, a.spec.Argv[1:]...)
	}
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PWD=" + dir, "PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1", "LC_ALL=C"}
	var stdout, stderr commandCapture
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	result := SupervisedRun(ctx, cmd, caps)
	if ctx.Err() != nil || result.ExitKind != SupervisedExitNormal || cmd.ProcessState == nil || !cmd.ProcessState.Exited() || stdout.overflow || stderr.overflow {
		return nil, nil, 0, false
	}
	code := cmd.ProcessState.ExitCode()
	if code < 0 || code == 126 || code == 127 || !commandExitOnly(result.Err, cmd.ProcessState) {
		return nil, nil, 0, false
	}
	return stdout.buf.Bytes(), stderr.buf.Bytes(), code, true
}

// Darwin joins the wait error and any guardian error. A child exit joined
// with a cleanup failure is not a complete receipt.
func commandExitOnly(err error, state *os.ProcessState) bool {
	if err == nil {
		return state.Success()
	}
	for {
		joined, ok := err.(interface{ Unwrap() []error })
		if !ok {
			break
		}
		if len(joined.Unwrap()) != 1 {
			return false
		}
		err = joined.Unwrap()[0]
	}
	exit, ok := err.(*exec.ExitError)
	return ok && exit.ProcessState == state
}

func observeReviewedCommand(ctx *types.BusContext, plan *types.ChangePlan, report *types.ChangeReport, timeout time.Duration) {
	a, _ := ctx.Context().Value(reviewedCommandKey{}).(*ReviewedCommand)
	if a == nil || ctx.Mode != types.ModeApply || ctx.PipelineStage != types.StageVerify || plan == nil || ctx.Context().Err() != nil ||
		plan.Status == types.PlanStatusRejected || plan.Status == types.PlanStatusMerged ||
		report.PlanID != plan.ID || report.Channel != types.ChangeReportChannelPostApplyVerify || report.IndependentExecution != nil {
		return
	}
	spec := a.spec.SpecID()
	matched := false
	for _, c := range types.ChangePlanVerificationBehaviorContracts(plan) {
		if types.IsHardRequiredWriteBehaviorContract(c) && c.CommandObservation.SpecID() == spec {
			matched = true
			break
		}
	}
	if !matched {
		return
	}
	b, ok := bindVerificationDelivery(ctx)
	fp := types.PlanFingerprint(plan)
	if !ok || b.planID != plan.ID || !b.snapshot.Valid() || fp == "" || types.PlanFingerprint(ctx.Mutable.ChangePlan()) != fp {
		return
	}
	dir := independentCommandDirectory(ctx, plan, a.spec.WorkingDir)
	if dir == "" {
		return
	}
	if _, err := b.currentCommit(ctx, true); err != nil {
		return
	}
	// Only the applied source can consume the one-shot authorization.
	// A follow-up can review its retained observation, never create the
	// missing original by starting a process under another plan ID.
	if b.snapshot.SourcePlanID != plan.ID || a.used.Load() {
		if held := a.held.Load(); held != nil && held.root == dir {
			held.receipt.AttachToFollowup(ctx.Context(), plan, report)
		}
		return
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil || !a.used.CompareAndSwap(false, true) {
		return
	}
	if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	deadline, cancel := context.WithTimeout(ctx.Context(), timeout)
	defer cancel()
	stdout, stderr, code, ok := a.run(deadline, dir)
	if !ok || types.PlanFingerprint(plan) != fp || types.PlanFingerprint(ctx.Mutable.ChangePlan()) != fp ||
		independentCommandDirectory(ctx, plan, a.spec.WorkingDir) != dir {
		return
	}
	if _, err := b.currentCommit(ctx, true); err != nil || ctx.Context().Err() != nil {
		return
	}
	receipt := types.RecordIndependentExecution(plan, report, b.snapshot, hex.EncodeToString(id[:]), spec, a.executable, stdout, stderr, code)
	a.held.Store(&retainedCommand{root: dir, receipt: receipt})
}
