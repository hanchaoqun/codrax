package orchestrator

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Count real executions, including a planner whose draft never became a
// plan. The same immutable report is intentionally presented twice.
func TestHMC461CallerChannels(t *testing.T) {
	for _, tc := range []struct {
		name, target, dry string
		count             int
		covered           bool
	}{
		{"discovery", "increment(4)", "", 2, false},
		{"existing", "increment(4)", "", 2, false},
		{"added", "previous(4)", "", 2, false},
		{"planner", "previous(4)", "previous(4)", 2, false},
		{"zero", "previous(4)", "increment(4)", 1, true},
		{"planner-only", "previous(4)", "previous(4)", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newControllerRegistrationSource(t, "slice", "def increment(value):\n    return value + 1\n\n\ndef previous(value):\n    return value - 1\n")
			o, p, ctx := f.o, f.source, f.o.busCtx
			ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
			run := ctx.Mutable.WriteWorkflowRun()
			run.ActiveBatchID = "source"
			run.Batches[0].Attempts[0].ArtifactRef = f.head
			ctx.Mutable.SetWriteWorkflowRun(run)
			f.ir.Request.RawRequest = "call " + tc.target + " once"
			f.ir.Request.Constraints = []types.WriteConstraint{{Kind: "observe_call", Target: "value.py::" + tc.target, Note: f.ir.Request.RawRequest}}
			if tc.name == "existing" {
				f.ir.Request.Constraints = append(f.ir.Request.Constraints, types.WriteConstraint{Kind: types.WriteConstraintRunExistingTest, Target: "test_value.py"})
			}
			if tc.name == "added" {
				// A second, discovered test file is not a registered assertion.
				const extra = "import unittest\nfrom value import previous\nclass More(unittest.TestCase):\n    def test_more(self): self.assertEqual(previous(4), 3)\n"
				if err := os.WriteFile(filepath.Join(ctx.RepoRoot, "test_more.py"), []byte(extra), 0600); err != nil {
					t.Fatal(err)
				}
			}
			p.WriteAnalysisIR = f.ir
			const imports = "from value import increment, previous\n"
			if tc.name != "planner-only" {
				p.VerificationProbes = []types.VerificationProbe{{ID: "caller", Language: "python", WorkingDir: ".", ChangedSymbolRefs: []string{"path:value.py"}, Code: imports + tc.target}}
			}
			ctx.Mutable.SetChangePlan(p)
			if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
				t.Fatal(err)
			}
			ctx.Mutable.ResetChangeReport()
			report := runReview404(t, o)
			if tc.name == "existing" && len(report.ExistingTestExecutions) != 1 {
				t.Fatal("caller accounting lost native execution identity")
			}
			o.recordWorkflowVerification(run, report, "passed", "tests_passed", false)
			run.ActiveBatchID = "proof"
			ctx.Mutable.SetWriteWorkflowRun(run)
			if tc.dry != "" {
				o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
					if stage != types.StagePlan || ctx.Mutable.ChangePlan() != nil {
						t.Fatal("unexpected draft authority")
					}
					controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{"dry_run": true, "verification_probe": types.VerificationProbe{ID: "caller", Language: "python", WorkingDir: ".", Code: imports + tc.dry}})
					return nil, context.Canceled
				}
				if err := o.runControllerPlanBatch(&writeflow.WriteBatchPlan{ID: "proof"}, new(int)); err != context.Canceled {
					t.Fatalf("expected planning interruption: %v", err)
				}
				run = ctx.Mutable.WriteWorkflowRun()
			}
			path := filepath.Join(t.TempDir(), "run.json")
			if err := types.WriteWorkflowRunToFile(run, path); err != nil {
				t.Fatal(err)
			}
			restored, err := types.LoadWriteWorkflowRunFromFile(path)
			if err != nil {
				t.Fatal(err)
			}
			ledger := types.BuildVerificationProofLedgerWithCallers(p, report, nil, o.callerHistory(restored, p))
			if tc.name == "zero" {
				if ctx.Mutable.PlannerCallerSource() != nil || len(restored.PlannerCallerCounts) != 1 {
					t.Fatal("planner scope escaped or zero-count observation was discarded")
				}
				restored.PlannerCallerCounts[0].Count++
				changed := types.BuildVerificationProofLedgerWithCallers(p, report, nil, o.callerHistory(restored, p))
				if !hasCallerStatus(changed, types.VerificationProofLedgerItemUnverified) {
					t.Fatal("altered planning receipt still allowed positive proof")
				}
				copyReport := *report
				copyReport.ExecutedCommands = append([]types.ExecutedCommand(nil), report.ExecutedCommands...)
				for i := range copyReport.ExecutedCommands {
					copyReport.ExecutedCommands[i].CallerCounts = nil
				}
				if !hasCallerStatus(types.BuildVerificationProofLedger(p, &copyReport, nil), types.VerificationProofLedgerItemUnverified) {
					t.Fatal("missing native observation accepted as zero")
				}
			}
			for _, row := range ledger.Obligations {
				if row.Kind == "caller_observation" {
					if row.ObservedCalls != tc.count || (row.Status == types.VerificationProofLedgerItemCovered) != tc.covered || row.Status == types.VerificationProofLedgerItemMissing {
						t.Fatalf("want count %d covered=%v; got %+v", tc.count, tc.covered, row)
					}
					if types.BehaviorContractRefHasVerificationWitness(p, report, "increment-result") {
						t.Fatal("call became an assertion")
					}
					return
				}
			}
			t.Fatal("missing caller obligation")
		})
	}
}
