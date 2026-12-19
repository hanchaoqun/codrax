package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC428NativeSummaryIsNotASecondReport(t *testing.T) {
	for _, fixture := range []string{"groups", "events"} {
		t.Run(fixture, func(t *testing.T) {
			var ctx *types.AgentContext
			if fixture == "groups" {
				ctx, _, _ = ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
			} else {
				ctx = traceEventInventoryPublicContext(nil)
				ctx.RepoRoot, ctx.WorkDir = t.TempDir(), t.TempDir()
				ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
				rm := &ctx.AnalysisIR.RequestModel
				rm.Intent = ""
				rm.PerfTrace = &types.PerfBundle{}
				rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactResourcePressure}}
				start, end := .0005, .0035
				rm.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "0.0005–0.0035"}
				path, err := filepath.Abs("../../eval/fixtures/hmosperf_native_resource_metadata/events.systrace")
				if err != nil {
					t.Fatal(err)
				}
				args, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search", "time_start": start, "time_end": end})
				r, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), args)
				if err != nil || !r.Success {
					t.Fatalf("%v %s", err, r.Summary)
				}
				ctx.Mutable.AppendDispatchToolResult(r)
				ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
			}
			ctx.TurnRouteHint = types.TurnRouteHint{Route: "repo", Source: "artifact", CurrentSourceEvidenceMode: types.TurnRouteCurrentSourceEvidenceOptional}
			before := hmc218CausalProjection(t, ctx)
			reg := tool.NewRegistry()
			reg.Register(&tool.EmitAnswerDocument{})
			capture := &traceTeachingCaptureLLM{stop: errors.New("captured finalizer")}
			agent := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: reg, MaxIterations: 1})
			_, err := agent.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
			if !errors.Is(err, capture.stop) || capture.calls != 1 {
				t.Fatal(err)
			}
			var b strings.Builder
			for _, m := range capture.messages {
				if m.Role == "user" {
					b.WriteString(m.Content)
				}
			}
			if !bytes.Equal(before, hmc218CausalProjection(t, ctx)) {
				t.Fatal("answer teaching changed causal projection")
			}
			msg := b.String()
			for _, want := range []string{"Keep the summary to a short, scoped conclusion", "sibling blocks", `{"id":"measures","kind":"table","runtime_measurement":`} {
				if !strings.Contains(msg, want) {
					t.Errorf("missing native detail guidance: %q", want)
				}
			}
			if strings.Contains(msg, "Write a thorough explanation that fully addresses") || strings.Contains(msg, "is the main answer body for this dispatch") {
				t.Error("prompt still asks for a second report")
			}
		})
	}
}

func TestHMC428NativeSummaryPreservesOtherContracts(t *testing.T) {
	for _, kind := range []string{"causal", "absent", "source"} {
		t.Run(kind, func(t *testing.T) {
			ctx, _, _ := ioInFlightPublicContext(t, "en", types.RuntimeQuestionScopeBoundedFactSet, "")
			ctx.TurnRouteHint = types.TurnRouteHint{Route: "repo", Source: "artifact", CurrentSourceEvidenceMode: types.TurnRouteCurrentSourceEvidenceOptional}
			switch kind {
			case "causal":
				ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.Scope = types.RuntimeQuestionScopeCausalDiagnosis
			case "absent":
				ctx.Mutable = types.NewMutableState("Measurements")
			case "source":
				ctx.TurnRouteHint = types.TurnRouteHint{Route: "repo", Source: "mixed", NeedsRepoAccess: true, CurrentSourceEvidenceMode: types.TurnRouteCurrentSourceEvidenceRequired}
			}
			before := hmc218CausalProjection(t, ctx)
			msg := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
			if !strings.Contains(msg, "Write a thorough explanation that fully addresses") {
				t.Fatal("generic summary requirement lost")
			}
			if strings.Contains(msg, "Keep the summary to a short, scoped conclusion") || strings.Contains(msg, "Emit the required summary and any supporting tables") {
				t.Fatal("new layout leaked")
			}
			if !bytes.Equal(before, hmc218CausalProjection(t, ctx)) {
				t.Fatal("projection changed")
			}
		})
	}
}
