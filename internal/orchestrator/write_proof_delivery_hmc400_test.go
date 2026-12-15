package orchestrator

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Neither the registration nor the probe plan gets a test-authored worktree
// or a synthetic command receipt. Inspect the first verify, before sync can
// backfill lifecycle metadata and hide a broken handoff.
func TestHMC400ProofDelivery(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		registration, observed bool
	}{
		{"probes", false, true},
		{"registration", true, true},
		{"missing-invocation", false, false},
		{"registration-missing-invocation", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registration := tc.registration
			f := newControllerRegistrationFixtureForDelivery(t, "slice-1")
			ctx := f.o.busCtx
			ctx.WorktreePath = ctx.RepoRoot
			argv := []string{"python3", "-c", "from value import increment; print(increment(7))"}
			wire, _ := json.Marshal(append([]string{"."}, argv...))
			auth, err := tool.ParseReviewedCommand(string(wire))
			if err != nil {
				t.Fatal(err)
			}
			ctx.Ctx = auth.Bind(context.Background())
			for _, ch := range []string{types.WriteCommandStdout, types.WriteCommandExitCode} {
				c := types.WriteBehaviorContract{ID: ch, Kind: types.WriteBehaviorCommandResult,
					Required: true, Polarity: types.WriteBehaviorPolarityExpected, Operator: types.WriteBehaviorOpSatisfies, Source: "write_analyzer",
					CommandObservation: &types.WriteCommandObservation{Channel: ch, WorkingDir: ".", Argv: argv}}
				if ch == types.WriteCommandStdout {
					c.Operator, c.Expected = types.WriteBehaviorOpEquals, "8" // Actual output has LF.
				}
				f.source.BehaviorContracts = append(f.source.BehaviorContracts, c)
			}
			f.ir.Request.BehaviorContracts = f.source.BehaviorContracts
			ctx.Mutable.SetWriteAnalysisIR(f.ir)
			ctx.Mutable.SetChangePlan(f.source)
			if err := types.WritePlanToFile(f.source, f.sourceRef); err != nil {
				t.Fatal(err)
			}
			var original *types.IndependentExecutionReceipt
			if tc.observed {
				controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
				original = ctx.Mutable.ChangeReport().IndependentExecution
				if original == nil || string(original.Stdout) != "8\n" || original.ExitCode != 0 {
					t.Fatal("missing real source execution")
				}
			}
			if registration {
				f.register(t, "emit_change_plan")
			} else {
				emitProof400(t, f)
			}
			p := f.reload(t)
			if p.PatchEffect != nil || p.AppliedCommitSHA != "" || len(p.Changes) != 0 ||
				types.IsPersistedNativeTestRegistrationPlan(p) != registration ||
				types.IsPersistedProofProbeOnlyPlan(p) == registration {
				t.Fatal("wrong follow-up shape")
			}
			if p.WorktreePath != ctx.RepoRoot {
				t.Errorf("before verify: worktree=%q, want %q", p.WorktreePath, ctx.RepoRoot)
			}
			ctx.PipelineStage = types.StageVerify
			f.o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
				if stage != types.StageVerify || ctx.Mutable.NativeTestRegistrationExecutionAuthorized(p, ctx.RepoRoot) != registration {
					t.Fatal("wrong verification authority")
				}
				*steps++
				result := controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
				return &agent.StageOutput{ToolResults: []types.ToolResult{result}}, nil
			}
			steps := 0
			if err := f.o.runControllerVerifyBatch(&steps); err != nil {
				t.Fatal(err)
			}
			r := ctx.Mutable.ChangeReport()
			if steps != 1 || r == nil || !r.Passed {
				t.Fatal("missing follow-up execution")
			}
			got := r.IndependentExecution
			if original == nil {
				if got != nil {
					t.Fatal("proof plan started a new independent command")
				}
				return
			}
			if got == nil || got.InvocationID != original.InvocationID || got.ExecutionPlanID != f.source.ID ||
				got.PlanID != p.ID || got.AppliedCommitSHA != f.head || !got.ObservedAt.Equal(original.ObservedAt) ||
				got.Seal == original.Seal || string(got.Stdout) != "8\n" || got.ExitCode != 0 {
				t.Fatal("lost or relabelled original observation")
			}
			out := types.RenderIndependentCommandResult(p, r, false)
			if !strings.Contains(out, `stdout="8\n"`) || !strings.Contains(out, "exit_code=0") || !strings.Contains(out, "not rerun") ||
				types.BehaviorContractRefHasVerificationWitness(p, r, types.WriteCommandStdout) ||
				!types.BehaviorContractRefHasVerificationWitness(p, r, types.WriteCommandExitCode) {
				t.Fatalf("observation and assertion mixed: %s", out)
			}
			if registration {
				if len(r.ExistingTestExecutions) != 1 || r.ExecutedCommands[r.ExistingTestExecutions[0].CommandIndex].InvocationID == f.oldInvocation {
					t.Fatal("native method not freshly verified")
				}
			} else if len(types.ResolveVerificationProbeTargetExecution(p, p.VerificationProbes[0], r).Paths) != 1 {
				t.Fatal("missing target probe execution")
			}
			if data, err := os.ReadFile(filepath.Join(ctx.RepoRoot, "test_value.py")); err != nil || string(data) != controllerRegistrationTestSource {
				t.Fatal("existing test changed")
			}
		})
	}
}

func emitProof400(t *testing.T, f controllerRegistrationFixture) {
	t.Helper()
	ctx := f.o.busCtx
	ctx.PipelineStage = types.StagePlan
	ctx.Mutable.ResetChangeReport()
	controllerRegistrationTool(t, ctx, (&tool.EmitChangePlan{}).Execute, map[string]any{
		"summary": "Recheck the already-applied implementation without editing tests or sources", "changes": []any{},
		"verification_probes": []types.VerificationProbe{{ID: "increment-proof", Language: "python", Code: "from value import increment\nassert increment(4) == 5\n", ChangedSymbolRefs: []string{"path:value.py"}, ContractRefs: []string{"increment-result"}}},
	})
	if err := planPostHook(f.o, nil); err != nil {
		t.Fatal(err)
	}
	p, run := ctx.Mutable.ChangePlan(), ctx.Mutable.WriteWorkflowRun()
	f.o.stampWorkflowPlanForActiveBatch(p, run)
	updateWorkflowRunBatchPlan(run, run.ActiveBatchID, p, f.source)
	f.o.stampCumulativeVerificationScope(p, run, f.source)
	updateWorkflowRunBatchStatus(run, run.ActiveBatchID, types.WriteWorkflowBatchPlanned)
	promoteActiveProofProbeOnlyBatchToVerifyOnly(run)
	ctx.Mutable.SetWriteWorkflowRun(run)
}

func TestHMC400ProofLocationBoundaries(t *testing.T) {
	root, main := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, repo, active, source, existing, want string }{
		{"alias", link, root, root, "", physical},
		{"foreign-source", root, root, main, "", ""},
		{"missing-active", root, "", root, "", ""},
		{"different-bus", main, root, root, "", ""},
		{"not-isolated", main, main, main, "", ""},
		{"conflict", root, root, root, main, main},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, s := verificationDeliveryProof("probe"), verificationDeliverySource()
			p.WorktreePath, s.WorktreePath = tc.existing, tc.source
			run := verificationDeliveryRun()
			run.ActiveBatchID = "probe"
			run.Batches = append(run.Batches, types.WriteWorkflowBatch{ID: "probe", Purpose: "verification_proof_followup"})
			mu := types.NewMutableState("verify")
			o := &Orchestrator{busCtx: &types.BusContext{Mode: types.ModeApply, Mutable: mu, WorkDir: t.TempDir(), RepoRoot: tc.repo, MainRepoRoot: main, WorktreePath: tc.active}}
			mu.SetChangePlan(p)
			o.stampCumulativeVerificationScope(p, run, s)
			if p.WorktreePath != tc.want {
				t.Fatalf("before verify: %q want %q", p.WorktreePath, tc.want)
			}
			// Restored original and transitive proof use the same root check.
			if tc.existing == "" {
				next := verificationDeliveryProof("next")
				o.stampCumulativeVerificationScope(next, run, p)
				if next.WorktreePath != tc.want {
					t.Fatalf("transitive location: %q want %q", next.WorktreePath, tc.want)
				}
				if err := types.WritePlanToFile(s, filepath.Join(o.busCtx.WorkDir, "plans", s.ID+".json")); err != nil {
					t.Fatal(err)
				}
				restored := verificationDeliveryProof("restored")
				o.stampCumulativeVerificationScope(restored, run)
				if restored.WorktreePath != tc.want {
					t.Fatalf("durable location: %q want %q", restored.WorktreePath, tc.want)
				}
			}
			o.syncMutablePlanStatusAfterVerify(&types.ChangeReport{PlanID: p.ID}, nil)
			if p.WorktreePath != tc.want {
				t.Fatalf("verify changed the authoritative root from %q to %q", tc.want, p.WorktreePath)
			}
		})
	}
}
