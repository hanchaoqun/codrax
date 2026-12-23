package tool

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/worktree"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// One real invocation can observe a strict subset of its declared targets.
// A passing independent suite keeps project verification separate from that debt.
func TestHMC451MixedPythonTargets(t *testing.T) {
	if _, ok := resolvePythonDryBuildRunner(); !ok {
		t.Skip("no usable Python")
	}
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(message string) {
		t.Helper()
		b1575FixtureGit(t, root, "add", "--all")
		b1575FixtureGit(t, root, "-c", "user.name=Codrax Test", "-c", "user.email=codrax-test@example.invalid", "-c", "core.hooksPath=/dev/null", "commit", "-qm", message)
	}
	b1575FixtureGit(t, root, "init", "-q")
	paths := []string{"left_widget.py", "right_widget.py"}
	for _, path := range paths {
		write(path, "def value():\n    return 0\n")
	}
	write("test_widgets.py", "import unittest, left_widget, right_widget\nclass Widgets(unittest.TestCase):\n    def test_load(self):\n        self.assertTrue(callable(left_widget.value) and callable(right_widget.value))\n")
	commit("before")
	write(paths[0], "def value():\n    return 1\n")
	write(paths[1], "def value():\n    return 2\n")
	commit("applied")
	head := strings.TrimSpace(b1575FixtureGit(t, root, "rev-parse", "HEAD"))
	diff, err := worktree.CaptureCommitPatch(root, head)
	if err != nil {
		t.Fatal(err)
	}
	effect := writeflow.PatchEffectRecordFromUnifiedDiff("mixed", "", "applied_commit", head+"^", head, diff)
	const left, right = "path:left_widget.py", "path:right_widget.py"
	const callLeft, callRight = "assert left_widget.value() == 1\n", "assert right_widget.value() == 2\n"
	both := []string{left, right}
	for _, tc := range []struct {
		name, code              string
		refs, observed, missing []string
		supplement              bool
	}{
		{"left-only", callLeft, both, []string{left}, []string{right}, false},
		{"right-only", callRight, []string{right, left}, []string{right}, []string{left}, false},
		{"both", callRight + callLeft, both, both, nil, false},
		{"neither", "assert callable(left_widget.value)\n", both, nil, both, false},
		{"second-probe", callLeft, both, both, nil, true},
		{"non-targets", callLeft, []string{left, "value", "path:absent.py", "path:RIGHT_widget.py"}, []string{left}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := &types.ChangePlan{
				ID: "mixed", Status: types.PlanStatusApplied, WorktreePath: root, TargetPaths: paths,
				AppliedCommitSHA: head, PatchEffect: &effect,
				BehaviorContracts: []types.WriteBehaviorContract{{ID: "result", Kind: types.WriteBehaviorObservable, Required: true, Operator: types.WriteBehaviorOpEquals, Expected: "1", Source: "write_analyzer"}},
				VerificationProbes: []types.VerificationProbe{{ID: "target-probe", Language: "python", ChangedSymbolRefs: tc.refs,
					ContractRefs: []string{"result"}, Code: "import left_widget, right_widget\n" + tc.code}},
			}
			if tc.supplement {
				plan.VerificationProbes = append(plan.VerificationProbes, types.VerificationProbe{ID: "other", Language: "python", ChangedSymbolRefs: []string{right}, Code: "import right_widget\n" + callRight})
			}
			ctx := &types.BusContext{Mutable: types.NewMutableState("mixed paths"), Mode: types.ModeApply, PipelineStage: types.StageVerify, RepoRoot: root, MainRepoRoot: root}
			ctx.Mutable.SetChangePlan(plan)
			report := b1575PublicPythonReport(t, ctx)
			if !report.Passed || types.BehaviorContractRefHasVerificationWitness(plan, report, "result") {
				t.Fatalf("project pass or assertion boundary changed: %s", report.FailureSummary)
			}
			var executed []string
			for _, probe := range plan.VerificationProbes {
				for _, path := range types.ResolveVerificationProbeTargetExecution(plan, probe, report).Paths {
					executed = append(executed, "path:"+path)
				}
			}
			if !slices.Equal(executed, tc.observed) {
				t.Fatalf("wrong actual executions: %v", executed)
			}
			for _, rows := range [][]types.VerificationConfidenceRecord{report.VerificationConfidence, types.EffectiveVerificationConfidence(plan, report)} {
				var observed, missing []string
				for _, r := range rows {
					if r.Source != "verification_probe" || r.Category != "probe_changed_symbol" {
						continue
					}
					switch {
					case r.Status == "satisfied" && r.ReasonCode == "verification_probe_changed_symbol_coupled":
						observed = append(observed, r.ChangedSymbolRefs...)
					case r.Status == "missing" && r.ReasonCode == "verification_probe_target_execution_unobserved":
						missing = append(missing, r.ChangedSymbolRefs...)
					default:
						t.Fatalf("unexpected changed-symbol record: %+v", r)
					}
				}
				if !slices.Equal(observed, tc.observed) || !slices.Equal(missing, tc.missing) {
					t.Fatalf("observed=%v missing=%v, want observed=%v missing=%v", observed, missing, tc.observed, tc.missing)
				}
			}
			var debt []string
			for _, item := range types.BuildVerificationProofLedger(plan, report, nil).Obligations {
				if item.Category == "probe_changed_symbol" && item.Status == types.VerificationProofLedgerItemMissing {
					debt = append(debt, item.Symbol)
				}
			}
			slices.Sort(debt)
			if !slices.Equal(debt, tc.missing) {
				t.Fatalf("ledger debt=%v, want %v", debt, tc.missing)
			}
		})
	}
}
