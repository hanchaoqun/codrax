package tool

import (
	"context"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Pair reuse is narrower than ordinary reporting. An identical exit code
// is not a substitute for the runner's classified outcome or stdout check.
func TestHMC447PairCaptureRequiresClassifiedPythonResult(t *testing.T) {
	root := t.TempDir()
	if !VerificationProbeRuntimeAvailable("python", root) {
		t.Skip("Python unavailable")
	}
	b1575FixtureGit(t, root, "init", "-q")
	b1575FixtureGit(t, root, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "start")
	capture, _ := WithProbeReviewSource(context.Background())
	ctx := &types.BusContext{Ctx: capture, RepoRoot: root, MainRepoRoot: root, Mutable: types.NewMutableState("capture")}
	const current = "pre_suite_verification_probe"
	for _, tc := range []struct {
		name, source, code, stdout string
		exit                       int
		passed, eligible           bool
	}{
		{"stdout", current, "print('done')", "done", 0, true, true},
		{"stdout-mismatch", current, "print('other')", "done", 0, false, false},
		{"current-assertion", current, "assert False", "", 1, false, false},
		{"old-assertion", verificationProbeBaselineSource, "assert False", "", 1, false, true},
		{"old-exit", verificationProbeBaselineSource, "raise SystemExit(1)", "", 1, false, false},
		{"old-exception", verificationProbeBaselineSource, "raise ValueError('no')", "", 1, false, false},
		{"old-pass", verificationProbeBaselineSource, "assert True", "", 0, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := types.VerificationProbe{ID: "p", Language: "python", Code: tc.code, ExpectsBaselineFailure: true}
			if tc.stdout != "" {
				probe.ExpectedStdout = []string{tc.stdout}
			}
			r := runSingleVerificationProbe(ctx, probe, tc.source)
			if len(r.Commands) != 1 || r.Commands[0].ProbeExecution == nil || r.Report == nil || r.Report.Passed != tc.passed || r.Commands[0].ExitCode != tc.exit {
				t.Fatalf("unexpected run: %+v", r)
			}
			snapshot := r.Commands[0].ProbeExecution.ProcessTree
			if (snapshot != nil) != tc.eligible || snapshot != nil && snapshot.AssertionFailed != (tc.source == verificationProbeBaselineSource) {
				t.Fatalf("invalid pair eligibility: %+v", snapshot)
			}
		})
	}
}
