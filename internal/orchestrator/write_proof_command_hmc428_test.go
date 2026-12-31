package orchestrator

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/repl"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tool/repomap"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Only the initial verify and a request to finish are scripted. The scheduler
// must discover the execution gap and dispatch its own proof-only follow-up.
func TestHMC428ProbeOnlyCommand(t *testing.T) {
	for _, tc := range []struct {
		name string
		refs []string
	}{
		{"path", []string{"path:value.py"}},
		{"graph", []string{"path:value.py"}},
		{"symbol", []string{"path:value.py", "increment"}},
		{"stdout", []string{"path:value.py", "increment"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newControllerRegistrationFixtureForDelivery(t, "slice-1")
			o, p := f.o, f.source
			ctx := o.busCtx
			if tc.name == "stdout" {
				ctx.Language = "en"
			}
			ctx.WorktreePath = ctx.RepoRoot
			mu := ctx.Mutable
			counter := filepath.Join(t.TempDir(), "calls")
			argv := []string{"python3", "-c", "import sys; open(sys.argv[1], 'a').write('x'); from value import increment; print(increment(7))", counter}
			wire, _ := json.Marshal(append([]string{"."}, argv...))
			auth, err := tool.ParseReviewedCommand(string(wire))
			if err != nil {
				t.Fatal(err)
			}
			ctx.Ctx = auth.Bind(context.Background())
			p.BehaviorContracts[0].Operator = types.WriteBehaviorOpSatisfies
			p.BehaviorContracts[0].EvidenceRef = "test_value.py:4"
			for _, channel := range []string{types.WriteCommandStdout, types.WriteCommandExitCode} {
				c := types.WriteBehaviorContract{ID: channel, Kind: types.WriteBehaviorCommandResult,
					Required: true, Polarity: types.WriteBehaviorPolarityExpected, Operator: types.WriteBehaviorOpSatisfies, Source: "write_analyzer",
					CommandObservation: &types.WriteCommandObservation{Channel: channel, WorkingDir: ".", Argv: argv}}
				if channel == types.WriteCommandStdout {
					c.Operator, c.Expected = types.WriteBehaviorOpEquals, "8\n"
				}
				p.BehaviorContracts = append(p.BehaviorContracts, c)
			}
			p.ProjectTestObservations = []types.ProjectTestObservation{{ID: "existing", TestPath: "test_value.py",
				AssertionSuite: "test_value.ValueTest", AssertionID: "test_increment", ContractRefs: []string{"increment-result"}}}
			p.VerificationProbes = []types.VerificationProbe{{ID: "caller", Language: "python", WorkingDir: ".",
				Code: "from value import increment\nassert callable(increment)\n", ContractRefs: []string{"increment-result"}, ChangedSymbolRefs: tc.refs}}
			run := prepareProofCommand(t, f, tc.name != "path")
			var original *types.IndependentExecutionReceipt
			var terminal *types.ChangeReport
			o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
				*steps++
				switch stage {
				case types.StagePlan:
					probe := types.VerificationProbe{ID: "increment-proof", Language: "python", Code: "from value import increment\nassert increment(4) == 5\n", ChangedSymbolRefs: tc.refs, ContractRefs: []string{"increment-result"}}
					if tc.name == "stdout" {
						probe.Code = "from value import increment\nresult = increment(4)\nassert result == 5\nprint(result)"
						probe.ExpectedStdout = []string{"5"}
					}
					res := controllerRegistrationTool(t, ctx, (&tool.EmitChangePlan{}).Execute, map[string]any{
						"summary": "Execute the changed function and assert its result", "changes": []any{},
						"verification_probes": []types.VerificationProbe{probe},
					})
					out := &agent.StageOutput{ToolResults: []types.ToolResult{res}}
					return out, planPostHook(o, out)
				case types.StageVerify:
					res := controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
					plan, report := mu.ChangePlan(), mu.ChangeReport()
					if report == nil || !report.Passed || report.IndependentExecution == nil {
						t.Fatalf("missing passing verification or command receipt for %s", plan.ID)
					}
					got := report.IndependentExecution
					if len(plan.VerificationProbes) != 1 {
						t.Fatalf("expected one probe for %s", plan.ID)
					}
					paths := types.ResolveVerificationProbeTargetExecution(plan, plan.VerificationProbes[0], report).Paths
					t.Logf("verify %s paths=%v invocation=%s", plan.ID, paths, got.InvocationID)
					if original == nil {
						if plan.ID != p.ID || len(paths) != 0 || len(report.ExistingTestExecutions) != 1 {
							t.Fatal("source did not isolate the changed-code proof gap")
						}
						for _, c := range p.BehaviorContracts {
							if !types.BehaviorContractRefHasVerificationWitness(p, report, c.ID) {
								t.Fatalf("missing source witness: %s", c.ID)
							}
						}
						original = got
					}
					if got.InvocationID == "" || got.InvocationID != original.InvocationID || got.ExecutionPlanID != p.ID || got.PlanID != plan.ID ||
						got.AppliedCommitSHA != f.head || !got.ObservedAt.Equal(original.ObservedAt) || got.SpecID != original.SpecID ||
						got.DeliveryDigest != original.DeliveryDigest || string(got.Stdout) != "8\n" || got.ExitCode != 0 {
						t.Fatal("original independent execution lost or rerun")
					}
					if plan.ID != p.ID {
						if !types.IsPersistedProofProbeOnlyPlan(plan) || !slices.Equal(paths, []string{"value.py"}) || got.Seal == original.Seal {
							t.Fatal("missing proof-only target execution")
						}
						for _, id := range []string{types.WriteCommandStdout, types.WriteCommandExitCode} {
							if !types.BehaviorContractRefHasVerificationWitness(plan, report, id) {
								t.Fatalf("missing proof-plan command witness: %s", id)
							}
						}
						terminal = report
					}
					out := &agent.StageOutput{ToolResults: []types.ToolResult{res}}
					return out, verifyPostHook(o, out)
				}
				t.Fatalf("unexpected stage %s", stage)
				return nil, nil
			}
			err = o.runWriteControllerWorkflow(new(int))
			if got, readErr := os.ReadFile(counter); readErr != nil || string(got) != "x" {
				t.Fatalf("independent process count=%d err=%v", len(got), readErr)
			}
			run = mu.WriteWorkflowRun()
			if err != nil || terminal == nil {
				t.Fatalf("no terminal proof: err=%v completion=%+v progress=%+v", err, run.Completion, run.ProgressLedger)
			}
			plan := mu.ChangePlan()
			artifacts := o.writeFinalReportProofArtifacts(run, plan, terminal)
			sourceDelivery, sourceOK := types.ResolveVerificationDelivery(p)
			proofDelivery, proofOK := types.ResolveVerificationDelivery(plan)
			if !sourceOK || !proofOK || !reflect.DeepEqual(sourceDelivery, proofDelivery) || p.WorktreePath != plan.WorktreePath {
				t.Fatal("source and proof must verify the same delivery")
			}
			ledger := types.BuildVerificationProofLedger(plan, terminal, artifacts)
			if !ledger.Cumulative || run.Status != types.WriteWorkflowRunComplete || run.Completion == nil {
				t.Fatalf("missing cumulative terminal: ledger=%s completion=%+v", ledger.State, run.Completion)
			}
			t.Logf("independent executions=1 ledger=%s verdict=%s", ledger.State, run.Completion.Verdict)
			if ledger.State != types.VerificationProofLedgerVerified || run.Completion.Verdict != types.WriteWorkflowCompletionVerified {
				for _, item := range ledger.Obligations {
					if item.Status != types.VerificationProofLedgerItemCovered {
						t.Logf("remaining: source=%s kind=%s status=%s symbol=%s", item.Source, item.Kind, item.Status, item.Symbol)
					}
				}
				t.Fatalf("ledger=%s cumulative=%t completion=%+v", ledger.State, ledger.Cumulative, run.Completion)
			}
			if tc.name == "symbol" {
				checkProbeReplays428(t, o, run, plan, terminal, p.ID)
			}
			if tc.name == "stdout" {
				result := mu.Result()
				if strings.Count(result, `stdout="5\n"`) != 1 || strings.Count(result, `stdout="8\n"`) != 1 ||
					!strings.Contains(result, "exit_code=0") || !strings.Contains(result, "not a return-value assertion") {
					t.Fatalf("independent and probe output not separately reported: %s", result)
				}
			}
		})
	}
}

func prepareProofCommand(t *testing.T, f controllerRegistrationFixture, graph bool) *types.WriteWorkflowRun {
	t.Helper()
	o, p := f.o, f.source
	ctx := o.busCtx
	mu := ctx.Mutable
	f.ir.Request.BehaviorContracts = p.BehaviorContracts
	mu.SetWriteAnalysisIR(f.ir)
	if graph {
		files := repomap.ParseFiles([]repomap.FileEntry{{RelPath: "value.py", AbsPath: filepath.Join(ctx.RepoRoot, "value.py"), Language: repomap.LangPython}}, ctx.RepoRoot)
		mu.SetSearchGraph(repomap.BuildGraph(ctx.RepoRoot, files))
	}
	stampChangePlanImpactObligations(p, o.writeImpactGraphProvider())
	r := writeflow.ReviewAppliedPatchSemantic(writeflow.SemanticPatchReviewInput{
		Plan: p, ImpactAnalysis: p.ImpactAnalysis, ImpactObligations: p.ImpactObligations,
		ActiveSlice: types.ChangePlanSlice{ID: "slice-1", Paths: []string{"value.py"}},
	})
	p.PatchReview = &r
	mu.SetChangePlan(p)
	if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
		t.Fatal(err)
	}
	mu.ResetChangeReport()
	o.reportDir = filepath.Dir(f.sourceRef)
	run := &types.WriteWorkflowRun{RunID: "probe-command", Status: types.WriteWorkflowRunInProgress, ActiveBatchID: "source", Batches: []types.WriteWorkflowBatch{{
		ID: "source", PlanID: p.ID, Status: types.WriteWorkflowBatchVerifying, ApplyRef: f.head,
		Attempts: []types.WriteWorkflowAttempt{{Kind: "apply", Status: "applied", PlanID: p.ID, ArtifactRef: f.head}},
	}}}
	identity := o.currentWriteWorkflowRepoIdentity(o.currentWriteWorkflowGoalHashSource())
	run.Identity = &identity
	o.writeWorkflowRunStore = repl.NewWriteWorkflowRunStore(o.ensureChangeReportDir())
	if _, err := o.writeWorkflowRunStore.Save(run); err != nil {
		t.Fatal(err)
	}
	mu.SetWriteWorkflowRun(run)
	calls := 0
	o.agents, o.skills, _ = buildRegistries(map[types.AgentName]func(*types.AgentContext, *skill.Config) (*agent.StageOutput, error){
		types.AgentWriteController: func(*types.AgentContext, *skill.Config) (*agent.StageOutput, error) {
			calls++
			if calls > 12 {
				t.Fatal("controller did not converge")
			}
			action := writeflow.ActionFinish
			if calls == 1 {
				action = writeflow.ActionVerifyBatch
			}
			res := controllerRegistrationTool(t, ctx, (&tool.EmitWriteWorkflowDecision{}).Execute, map[string]any{"action": action})
			return &agent.StageOutput{ToolResults: []types.ToolResult{res}}, nil
		},
	})
	o.readExplorationRunner = readExplorationRunnerFunc(func(o *Orchestrator) (int, error) {
		controllerRegistrationTool(t, ctx, (&tool.ReadFile{}).Execute, map[string]any{"path": "value.py"})
		controllerRegistrationTool(t, ctx, (&tool.EmitEvidence{}).Execute, map[string]any{"items": []map[string]any{{
			"kind": "direct", "subject": "increment", "source": "value.py", "line_start": 1, "line_end": 2,
			"summary": "increment returns the next integer", "anchor_kind": "definition", "anchor_symbol": "increment",
			"snippet": "def increment(value):\n    return value + 1",
		}}})
		o.projectWriteExplorationHandoffFromTurnA()
		return 2, nil
	})
	return run
}

func checkProbeReplays428(t *testing.T, o *Orchestrator, run *types.WriteWorkflowRun, plan *types.ChangePlan, report *types.ChangeReport, sourceID string) {
	t.Helper()
	src, err := o.loadWriteFinalReportChangePlan(sourceID)
	if err != nil || src == nil {
		t.Fatal("missing source plan")
	}
	attempts := o.writeFinalReportProofArtifacts(run, plan, report)
	var hist *types.ChangeReport
	for _, a := range attempts {
		if a.Plan != nil && a.Plan.ID == sourceID {
			batch := workflowReportOwningBatch(run, sourceID)
			if batch == nil {
				t.Fatal("missing source batch")
			}
			att, ok := selectedWorkflowReportAttempt(run, sourceID)
			receipt, _ := o.loadWorkflowAttemptReceipt(att)
			if !ok || receipt == nil {
				t.Fatal("missing source receipt")
			}
			hist = receipt.Report
		}
	}
	if hist == nil {
		t.Fatal("missing historical report")
	}
	before, _ := json.Marshal([]any{src, hist})
	project := func(r *types.WriteWorkflowRun, orig *types.ChangePlan, current *types.ChangeReport) *types.ChangePlan {
		items := []types.VerificationProofArtifact{{Plan: orig, Report: hist}, {Plan: plan, Report: current}}
		o.projectProbeSymbolExecution(r, plan, current, items)
		return items[0].Plan
	}
	if project(run, src, report) == src {
		t.Fatal("control: no symbol projected")
	}
	after, _ := json.Marshal([]any{src, hist})
	if string(before) != string(after) {
		t.Fatal("projection rewrote history")
	}
	for _, name := range []string{"stale-source", "failed-retry", "different-owner", "not-followup", "wrong-channel", "duplicate-impact", "different-effect", "failed-review"} {
		t.Run(name, func(t *testing.T) {
			r := types.CloneWriteWorkflowRun(*run)
			batch := workflowReportOwningBatch(&r, plan.ID)
			p := *src
			current := *report
			a, review := *src.ImpactAnalysis, *src.PatchReview
			p.ImpactAnalysis, p.PatchReview = &a, &review
			switch name {
			case "stale-source":
				workflowReportOwningBatch(&r, sourceID).VerifyRef = ""
			case "failed-retry":
				batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", PlanID: plan.ID, Status: "failed", ReportID: batch.VerifyRef})
			case "different-owner":
				batch.PlanID = "another"
			case "not-followup":
				batch.Purpose = ""
			case "wrong-channel":
				current.Channel = ""
			case "duplicate-impact":
				a.VerificationTargets = append(slices.Clone(a.VerificationTargets), a.VerificationTargets...)
			case "different-effect":
				review.PatchEffectID = "other"
			case "failed-review":
				review.HardBlock = true
			}
			if project(&r, &p, &current) != &p {
				t.Fatal("unrelated or ambiguous receipt retired a debt")
			}
		})
	}
	t.Run("duplicate-name", func(t *testing.T) {
		file, target := reviewExecutionFile(plan, report, "value.py")
		if file == nil || target == nil || len(file.Symbols) == 0 {
			t.Fatal("no declaration")
		}
		file.Symbols = append(slices.Clone(file.Symbols), file.Symbols...)
		aliases := map[string]string{}
		resolveExecutedAlias(src, plan, file, &file.Symbols[0], src.ImpactAnalysis, src.PatchReview, aliases)
		if len(aliases) != 0 {
			t.Fatal("duplicate name was treated as unique")
		}
	})
	// This is the fixture's disposable worktree; keep the function itself
	// identical so a declaration-only check would still pass.
	if err := os.WriteFile(filepath.Join(plan.WorktreePath, "test_value.py"), []byte("# changed after verification\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if project(run, src, report) != src {
		t.Fatal("dirty delivery borrowed a previous receipt")
	}
}
