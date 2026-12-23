package orchestrator

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

func registrationProbe441() json.RawMessage {
	probe := types.VerificationProbe{ID: "new", Language: "python", Code: "from value import increment\nassert increment(4) == 5", ChangedSymbolRefs: []string{"path:value.py"}, ContractRefs: []string{"caller"}}
	params, _ := json.Marshal(map[string]any{"request": "verify", "summary": "Check applied behavior", "changes": []any{}, "verification_probes": []types.VerificationProbe{probe}})
	return params
}

type registrationSibling441 struct {
	controllerRegistrationLLM
	sibling string
}

func (l *registrationSibling441) Chat(ctx context.Context, messages []llm.Message, schemas []llm.ToolSchema, opts llm.ChatOptions) (llm.Response, error) {
	if l.round == 0 {
		l.round++
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "read-native", Name: "read_file", Params: json.RawMessage(`{"path":"test_value.py"}`)}}}, nil
	}
	resp, err := l.controllerRegistrationLLM.Chat(ctx, messages, schemas, opts)
	resp.ToolCalls = append(resp.ToolCalls, llm.ToolCall{ID: "overwrite", Name: l.sibling, Params: registrationProbe441()})
	return resp, err
}

func TestHMC441RegistrationSibling(t *testing.T) {
	for _, sibling := range []string{"emit_change_plan", "emit_plan_skeleton"} {
		t.Run(sibling, func(t *testing.T) {
			f := registrationRoute441(t, "assertions")
			ctx := f.o.busCtx
			mu := ctx.Mutable
			registry := tool.NewRegistry()
			registry.Register(&tool.ReadFile{})
			registry.Register(&tool.EmitChangePlan{})
			registry.Register(&tool.EmitPlanSkeleton{})
			model := &registrationSibling441{controllerRegistrationLLM{t: t, entry: "emit_change_plan"}, sibling}
			planner := agent.NewPlannerAgent(&agent.Dependencies{Tools: registry, LLM: model, MaxIterations: 2, AgentSettings: types.DefaultAgentSettings(), Emit: func(render.Event) {}})
			agentCtx := &types.AgentContext{RepoRoot: ctx.RepoRoot, WorkDir: ctx.WorkDir, MainRepoRoot: ctx.MainRepoRoot, Mode: types.ModeApply, Stage: types.StagePlan, AgentName: types.AgentPlanner, Mutable: mu}
			_, err := planner.Execute(agentCtx, &skill.Config{ToolSuggestions: []string{"read_file", "emit_change_plan", "emit_plan_skeleton"}})
			results := mu.DispatchToolResults()
			if err != nil || len(results) != 3 || !results[1].Success || results[2].ToolName != sibling {
				t.Fatalf("expected registration and probe in one response: %v (%d tools)", err, len(results))
			}
			if results[2].Success || !types.IsPersistedNativeTestRegistrationPlan(mu.ChangePlan()) || mu.NativeTestRegistrationAuthorization() != nil {
				t.Fatalf("registration displaced or authorization reusable: %s", results[2].Summary)
			}
		})
	}
}

func TestHMC441RegistrationRedispatch(t *testing.T) {
	installTransientBackoffCapture(t)
	for _, scenario := range []string{"empty", "transient", "missing-owner", "stale", "failed", "dirty", "silent-wire", "paired-wire"} {
		t.Run(scenario, func(t *testing.T) {
			f := issuedRegistrationRoute441(t, scenario)
			o, mu := f.o, f.o.busCtx.Mutable
			batch := writeflow.PendingControllerProofPlanBatch(mu.WriteWorkflowRun())
			if batch == nil {
				t.Fatal("missing controller-issued proof batch")
			}
			expected := scenario == "empty" || scenario == "transient" || scenario == "silent-wire" || scenario == "paired-wire"
			last := ""
			o.transientRetryBudget = 1
			o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
				*steps++
				g := mu.NativeTestRegistrationAuthorization()
				if g == nil || g.ID == last || mu.ChangeReport() != nil || mu.ChangePlan() != nil {
					t.Fatal("dispatch reused authority or installed historical state")
				}
				last = g.ID
				if *steps == 1 {
					if tool.PendingRegistrationDeliveryMatches(nil, f.source.ID, g.Delivery) ||
						tool.PendingRegistrationDeliveryMatches(&types.BusContext{}, f.source.ID, g.Delivery) ||
						tool.PendingRegistrationDeliveryMatches(o.busCtx, f.source.ID, types.VerificationDeliverySnapshot{}) {
						t.Fatal("missing context or invalid delivery accepted")
					}
					if scenario == "transient" {
						return nil, io.EOF
					}
					if scenario == "dirty" {
						if err := os.WriteFile(filepath.Join(o.busCtx.RepoRoot, "value.py"), []byte("def increment(value): return value\n"), 0600); err != nil {
							t.Fatal(err)
						}
					}
					if scenario == "failed" {
						run := mu.WriteWorkflowRun()
						active := activeWorkflowBatchForUpdate(run, batch.ID)
						active.Attempts = append(active.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "failed"})
						mu.SetWriteWorkflowRun(run)
					}
					return &agent.StageOutput{}, nil
				}
				o.busCtx.PipelineStage = stage
				r, err := (&tool.EmitChangePlan{}).Execute(o.busCtx, registrationProbe441())
				if err != nil || g.AssertionRepairOnly() != expected || r.Success == expected {
					t.Fatalf("wrong redispatch admission: restricted=%v, error=%v, %s", g.AssertionRepairOnly(), err, r.Summary)
				}
				return nil, context.Canceled
			}
			steps := 0
			want := 2
			if scenario == "transient" {
				want++ // The empty-round retry is separate from the stream retry.
			}
			if err := o.runControllerPlanBatch(batch, &steps); err != context.Canceled || steps != want || mu.NativeTestRegistrationAuthorization() != nil {
				t.Fatalf("unexpected redispatch outcome: %v (%d steps)", err, steps)
			}
		})
	}
}
