package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/worktree"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// A module import and a named hit are not coverage of the second owner.
func TestHMC462NamedPartialReviewPublic(t *testing.T) {
	for _, body := range []string{"return 1 + value", "previous = value; return previous + 1"} {
		t.Run(body, func(t *testing.T) { verifyNamedPartialReview(t, body) })
	}
}

func verifyNamedPartialReview(t *testing.T, body string) {
	t.Helper()
	ctx, owner, follow := existingTestDeliveryPublicFixture(t)
	ctx.WorkDir = t.TempDir()
	root := ctx.RepoRoot
	const target = "widget.py"
	source := "def increment(value):\n    " + body + "\ndef previous(value):\n    return value - 1\n"
	if err := os.WriteFile(filepath.Join(root, target), []byte(source), 0644); err != nil {
		t.Fatal(err)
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
	const note = "call previous(-5) once"
	ir := &types.WriteAnalysisIR{Request: types.WriteRequestModel{RawRequest: note, Constraints: []types.WriteConstraint{{Kind: "observe_call", Target: target + "::previous(-5)", Note: note}}}}
	owner.WriteAnalysisIR, follow.WriteAnalysisIR = ir, ir
	retained := types.VerificationProbe{ID: "other", Language: "python", ChangedSymbolRefs: []string{"previous", "path:" + target}, Code: "from widget import previous\nresult = previous(-5)\n"}
	owner.VerificationProbes = []types.VerificationProbe{retained}
	verifyPartialProcessReview(t, ctx, owner, follow, retained, func(before *types.ChangeReport, x *types.VerificationProbeTargetExecutionReceipt) {
		if !before.Passed || len(x.Targets) != 1 || len(x.Targets[0].Owners) != 2 || len(types.ResolveVerificationProbeTargetExecution(owner, retained, before).Paths) != 0 {
			t.Fatalf("invalid source: %s %+v", before.FailureSummary, x)
		}
	})
}

func TestHMC462NamedSourceInventory(t *testing.T) {
	for _, tc := range []struct {
		name, extra, body string
		want              bool
	}{
		{"unique", "", "", true},
		{"local", "def worker(): compute=2; return compute\n", "", true},
		{"class-member", "class Service:\n    def compute(self): return 0\n", "", true},
		{"global", "def worker():\n    global compute\n    compute=2\n", "", false},
		{"comprehension", "values = [compute for compute in ()]\n", "", true},
		{"same-name", "def compute(v): return v\n", "", false},
		{"conditional", "if False:\n    def compute(v): return v\n", "", false},
		{"import", "from math import floor as compute\n", "", false},
		{"rebinding", "compute = 2\n", "", false},
		{"decorated", "def keep(f): return f\n@keep\n", "", false},
		{"method", "class Service:\n    @staticmethod\n    ", "Service.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "def other(v):\n    return v\n" + tc.extra + "def compute(v):\n        return v - 2\n"
			code := "import widget\nassert widget." + tc.body + "compute(44) == 42"
			ctx, p := b1575PythonExecutionSourceContext(t, src, code, []int{2, strings.Count(src, "\n")})
			probe := p.VerificationProbes[0]
			probe.ChangedSymbolRefs = []string{"path:widget.py", "compute"}
			p.VerificationProbes[0] = probe
			ctx.Mutable.SetChangePlan(p)
			r := b1575PublicPythonReport(t, ctx)
			if got := types.VerificationProbeProcessMatchesTargets(p, probe, r, p.TargetPaths); got != tc.want {
				t.Fatalf("dispatch-only match=%v, want %v", got, tc.want)
			}
			if len(types.ResolveVerificationProbeTargetExecution(p, probe, r).Paths) != 0 {
				t.Fatal("a partial hit became coverage")
			}
		})
	}
}
