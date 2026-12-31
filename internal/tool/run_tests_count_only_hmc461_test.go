package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func hmc461CallerFixture(t *testing.T, test string) (*types.BusContext, *types.ChangePlan, *types.ChangePlan) {
	t.Helper()
	ctx, source, follow := existingTestDeliveryPublicFixtureWithTest(t, test)
	ctx.WorkDir = t.TempDir()
	const target = "widget.py::increment(2)"
	source.WriteAnalysisIR = &types.WriteAnalysisIR{Request: types.WriteRequestModel{RawRequest: target, Constraints: []types.WriteConstraint{{Kind: "observe_call", Target: target, Note: target}}}}
	follow.WriteAnalysisIR = source.WriteAnalysisIR
	ctx.Mutable.SetChangePlan(source)
	return ctx, source, follow
}

func TestHMC461FallbackCallerCounts(t *testing.T) {
	ctx, plan, _ := hmc461CallerFixture(t, "import unittest\n")
	plan.VerificationProbes = []types.VerificationProbe{{ID: "call", Language: "python", Code: "from widget import increment\nincrement(2)", ChangedSymbolRefs: []string{"path:widget.py"}}}
	ctx.Mutable.SetChangePlan(plan)
	dispatch := func(t *testing.T, source string) *types.ChangeReport {
		t.Helper()
		res, ok := runPlanVerificationProbes(ctx, source)
		if !ok || !res.Report.Passed || len(res.Commands) != 1 || res.Commands[0].Source != source {
			t.Fatalf("missing real process for %s", source)
		}
		return res.Report
	}
	check := func(t *testing.T, r *types.ChangeReport, count int, covered bool, prior ...types.VerificationProofArtifact) {
		t.Helper()
		ledger := types.BuildVerificationProofLedgerWithCallers(plan, r, nil, types.VerificationCallerHistory{Attempts: prior})
		for _, item := range ledger.Obligations {
			if item.Kind == "caller_observation" {
				if item.ObservedCalls != count || item.Status == types.VerificationProofLedgerItemMissing || (item.Status == types.VerificationProofLedgerItemCovered) != covered {
					t.Errorf("want %d calls, covered=%v; got %+v", count, covered, item)
				}
				return
			}
		}
		t.Fatal("lost caller obligation")
	}
	official := dispatch(t, "pre_suite_verification_probe")
	check(t, official, 1, true)
	t.Run("uncounted-native-process", func(t *testing.T) {
		copy := *official
		copy.ExecutedCommands = append([]types.ExecutedCommand(nil), official.ExecutedCommands...)
		copy.ExecutedCommands = append(copy.ExecutedCommands, types.ExecutedCommand{Runner: "python", Framework: "unittest", InvocationID: "native:old"})
		check(t, &copy, 0, false)
		for _, row := range types.BuildVerificationProofLedger(plan, &copy, nil).Obligations {
			if row.Kind == "caller_observation" && row.ObservedCallsLowerBound == 1 && row.ReasonCode == "caller_history_incomplete" {
				return
			}
		}
		t.Fatal("missing native counts must preserve only a lower bound")
	})
	for _, source := range []string{"no_tests_verification_probe", "runner_missing_verification_probe", "parser_error_verification_probe"} {
		t.Run(source, func(t *testing.T) {
			fallback := dispatch(t, source)
			check(t, fallback, 1, false)
			earlier := types.VerificationProofArtifact{Plan: plan, Report: fallback}
			check(t, official, 2, false, earlier, earlier)
			fallback.ExecutedCommands[0].ProbeExecution.TargetExecution = nil
			check(t, official, 0, false, earlier)
		})
	}
}

func TestHMC461CountOnlyDelivery(t *testing.T) {
	const test = "import unittest\nclass Tests(unittest.TestCase):\n    def test_ok(self): self.assertTrue(True)\n"
	for _, tc := range []string{"current", "other_head", "other_root", "dirty_before", "dirty_after"} {
		t.Run(tc, func(t *testing.T) {
			body := test
			const edit = "with open('test_widget.py', 'a') as f: f.write('# changed\\n')"
			if tc == "dirty_after" {
				body += "    def test_update(self):\n        " + edit + "\n"
			}
			ctx, source, follow := hmc461CallerFixture(t, body)
			switch tc {
			case "other_head":
				b1575FixtureGit(t, ctx.RepoRoot, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "core.hooksPath=/dev/null", "commit", "--allow-empty", "-qm", "later")
			case "other_root":
				source.WorktreePath = t.TempDir()
				follow.WorktreePath = source.WorktreePath
			case "dirty_before":
				if err := os.WriteFile(filepath.Join(ctx.RepoRoot, "test_widget.py"), []byte(test+"# dirty\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			ctx.Mutable.SetChangePlan(source)
			r := existingTestDeliveryPublicRun(t, ctx)
			native := false
			for _, cmd := range r.ExecutedCommands {
				if cmd.Runner != "python" || cmd.InvocationID == "" {
					continue
				}
				native = true
				known := len(cmd.CallerCounts) == 1 && cmd.CallerCounts[0].Count == 0
				if known != (tc == "current") {
					t.Errorf("native zero count bound to wrong delivery: %+v", cmd.CallerCounts)
				}
			}
			if !native {
				t.Fatal("unittest did not run")
			}
			// Restore the tracked test before checking post-execution drift
			// independently in a planning process. Never alter widget.py.
			if tc == "dirty_after" {
				if err := os.WriteFile(filepath.Join(ctx.RepoRoot, "test_widget.py"), []byte(body), 0644); err != nil {
					t.Fatal(err)
				}
			}
			ctx.PipelineStage = types.StagePlan
			ctx.Mutable.SetPlannerCallerSource(follow)
			ctx.Mutable.SetChangePlan(nil)
			ctx.Mutable.SetWriteWorkflowRun(&types.WriteWorkflowRun{RunID: "planner"})
			code := "import widget\n"
			if tc == "dirty_after" {
				code += edit
			}
			raw, err := json.Marshal(map[string]any{"dry_run": true, "verification_probe": types.VerificationProbe{ID: "count", Language: "python", Code: code}})
			if err != nil {
				t.Fatal(err)
			}
			res, err := (&RunTests{}).Execute(ctx, raw)
			if err != nil || !res.Success {
				t.Fatal(err, res.Summary)
			}
			counts := ctx.Mutable.WriteWorkflowRun().PlannerCallerCounts
			if len(counts) != 1 || (counts[0].Count == 0) != (tc == "current") || (tc != "current" && counts[0].Count != -1) {
				t.Errorf("planner zero count bound to wrong delivery: %+v", counts)
			}
		})
	}
}
