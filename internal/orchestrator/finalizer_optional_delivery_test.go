package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/agent"
	promptctx "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/outputdump"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

type optionalDeliveryAdapter struct {
	namedInputHMC223LLM
	patch func(context.Context) (llm.Response, error)
}

func (l *optionalDeliveryAdapter) Chat(ctx context.Context, _ []llm.Message, _ []llm.ToolSchema, _ llm.ChatOptions) (llm.Response, error) {
	l.calls++
	if l.calls == 1 {
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "draft", Name: "emit_answer_document", Params: json.RawMessage(`{"blocks":[{"id":"summary","kind":"summary","text":"The worker waited for 12.4 ms."}]}`)}}}, nil
	}
	return l.patch(ctx)
}

func TestOptionalFinalizerPatchDelivery(t *testing.T) {
	for _, tc := range []struct {
		name       string
		budget     time.Duration
		calls      int
		assessment string
	}{
		{"success", 3 * time.Minute, 2, "candidates_selected"},
		{"provider_402", 3 * time.Minute, 2, "candidates_unselected"},
		{"rejected_patch", 3 * time.Minute, 2, "candidates_unselected"},
		{"insufficient_budget", 90 * time.Second, 1, "candidates_unselected"},
		{"hang_until_patch_deadline", 97 * time.Second, 2, "candidates_unselected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := outputdump.ExplicitReport{
				MarkdownPath:      filepath.Join(dir, "report.md"),
				HTMLPath:          filepath.Join(dir, "report.html"),
				RootCauseJSONPath: filepath.Join(dir, "root-causes.json"),
			}
			outputdump.SetExplicitReport(paths)
			t.Cleanup(func() { outputdump.SetExplicitReport(outputdump.ExplicitReport{}) })
			stageContext, cancel := context.WithTimeout(t.Context(), tc.budget)
			defer cancel()
			model := &optionalDeliveryAdapter{patch: func(ctx context.Context) (llm.Response, error) {
				deadline, hasDeadline := ctx.Deadline()
				stageDeadline, _ := stageContext.Deadline()
				if !hasDeadline || stageDeadline.Sub(deadline) < 90*time.Second {
					t.Fatal("optional request did not reserve time for publication")
				}
				switch tc.name {
				case "provider_402":
					return llm.Response{}, errors.New("provider response: HTTP 402")
				case "hang_until_patch_deadline":
					<-ctx.Done()
					if stageContext.Err() != nil {
						t.Fatal("optional request consumed the stage deadline")
					}
					return llm.Response{}, ctx.Err()
				case "insufficient_budget":
					t.Fatal("optional request ran without publication budget")
				}
				params := json.RawMessage(`{"unchanged_block_ids":["summary"],"replace_trace_root_causes":{"schema_version":2,"root_causes":[{"candidate_id":"worker-wait"}]}}`)
				if tc.name == "rejected_patch" {
					params = json.RawMessage(`{"unchanged_block_ids":["missing"]}`)
				}
				return llm.Response{ToolCalls: []llm.ToolCall{{ID: "patch", Name: "emit_answer_document_patch", Params: params}}}, nil
			}}
			tools := tool.NewRegistry()
			tools.Register(&tool.EmitAnswerDocument{})
			tools.Register(&tool.EmitAnswerDocumentPatch{})
			finalizer := agent.NewFinalizerAgent(&agent.Dependencies{LLM: model, Tools: tools, MaxIterations: 3, Emit: func(render.Event) {}})
			bus := &types.BusContext{Ctx: stageContext, Mutable: types.NewMutableState("Explain the worker delay"), Language: "en"}
			bus.Mutable.SetTraceFindingContract(&types.TraceFindingContract{RootCauseReportEnabled: true, CandidateSetID: "optional-delivery",
				Candidates: []types.TraceFindingCandidateV1{{PrimaryEligible: true, Decision: types.TraceCauseDecision{
					CandidateID: "worker-wait", SubjectName: "worker",
					Token:           types.TraceCausalTokenSnapshot{Token: "scheduler_latency", Lane: "scheduling_demand"},
					Magnitude:       &types.TypedMagnitude{Value: 12.4, Unit: "ms", Additivity: "wall_clock_per_thread", Caliber: "effective_attribution"},
					CausalQualifier: types.TraceCausalQualifierProven, EvidenceRefs: []string{"E-wait"},
				}}}})
			ctx := promptctx.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize)
			out, err := finalizer.Execute(ctx, &skill.Config{ToolSuggestions: []string{"emit_answer_document", "emit_answer_document_patch"}})
			if err != nil || out == nil || out.Error != "" || model.calls != tc.calls {
				t.Fatalf("unexpected finalization: err=%v, model calls=%d; want %d", err, model.calls, tc.calls)
			}
			o := &Orchestrator{busCtx: bus, outputDumpDir: filepath.Join(dir, "default"), outputDumpMax: 10, emit: func(render.Event) {}}
			o.recordTaskFinalize(out)
			for _, path := range []string{paths.MarkdownPath, paths.HTMLPath} {
				body, err := os.ReadFile(path)
				if err != nil || !strings.Contains(string(body), "The worker waited for 12.4 ms.") {
					t.Fatalf("accepted answer missing from %s: %v", path, err)
				}
			}
			body, err := os.ReadFile(paths.RootCauseJSONPath)
			if err != nil {
				t.Fatal(err)
			}
			var artifact outputdump.ExplicitRootCauseArtifact
			if err := json.Unmarshal(body, &artifact); err != nil || artifact.AssessmentStatus != tc.assessment {
				t.Fatalf("expected %s: %v %s", tc.assessment, err, body)
			}
		})
	}
}
