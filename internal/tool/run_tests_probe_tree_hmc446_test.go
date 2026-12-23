package tool

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/worktree"
)

func TestHMC446PhysicalProbeSnapshot(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) { b1575FixtureGit(t, root, args...) }
	path := filepath.Join(root, ".gitignore")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("*.pyc\n")
	git("init", "-q")
	git("add", ".gitignore")
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "commit", "-qm", "baseline")
	ctx := context.Background()
	clean := probeTreeAt(ctx, root, false)
	if clean == nil {
		t.Fatal("missing clean checkout")
	}
	if err := worktree.EnsureCodraxGitignore(root); err != nil {
		t.Fatal(err)
	}
	updated := probeTreeAt(ctx, root, true)
	if updated == nil || updated.RuntimeIgnoreSHA256 == "" || clean.Tree != updated.Tree || clean.Commit != updated.Commit ||
		probeTreeAt(ctx, root, false) != nil {
		t.Fatal("only baseline may carry exact runtime addition")
	}
	git("add", ".gitignore")
	if probeTreeAt(ctx, root, true) != nil {
		t.Fatal("staged addition reused")
	}
	git("restore", "--staged", ".gitignore")
	write("*.pyc\n.codrax/\nother\n")
	if probeTreeAt(ctx, root, true) != nil {
		t.Fatal("foreign rules allowed")
	}
}

func TestHMC446ReviewGrantSingleDispatch(t *testing.T) {
	ctx := &types.BusContext{Ctx: context.WithValue(context.Background(), probeReviewKey{}, &probeReview{})}
	if claimProbeReview(ctx, "other") != nil || claimProbeReview(ctx, "pre_suite_verification_probe") == nil || claimProbeReview(ctx, "pre_suite_verification_probe") != nil {
		t.Fatal("review is a single pre-suite dispatch")
	}
}
