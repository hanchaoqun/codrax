package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Every agent's dispatch starts its loop on an empty running tool-result
// buffer. What the previous dispatch left there is not this dispatch's
// history, and the buffer is read as that history: by the explorer's
// trace-query attempt and event-selection repair checks, the analyzer's
// source-inventory prescan, emit_evidence's grounder and the plan stage's
// read-only progress count. The dispatch resets it after its initial
// messages and before its loop sends the first request, for every agent;
// this test drives each agent's public entry and reads the buffer when its
// adapter receives that request.

// runningBufferCapture captures an agent's first request and the running
// buffer of the dispatch at the moment the adapter receives it.
type runningBufferCapture struct {
	traceTeachingCaptureLLM
	mutable        *types.MutableState
	atFirstRequest []types.ToolResult
}

func (c *runningBufferCapture) Chat(ctx context.Context, messages []llm.Message, tools []llm.ToolSchema, opts llm.ChatOptions) (llm.Response, error) {
	if c.calls == 0 {
		c.atFirstRequest = c.mutable.DispatchToolResults()
	}
	return c.traceTeachingCaptureLLM.Chat(ctx, messages, tools, opts)
}

func TestEveryAgentDispatchStartsItsLoopOnAnEmptyRunningBuffer(t *testing.T) {
	for _, tc := range []struct {
		agent types.AgentName
		stage types.PipelineStage
		skill string
		build func(*Dependencies) Agent
	}{
		{types.AgentAnalyzer, types.StageAnalyze, "analysis-skill", NewAnalyzerAgent},
		{types.AgentExplorer, types.StageExplore, "explore-skill", NewExplorerAgent},
		{types.AgentExtractor, types.StageExtract, "extract-skill", NewExtractorAgent},
		{types.AgentFinalizer, types.StageFinalize, "answer-document-skill", NewFinalizerAgent},
		{types.AgentLogTriager, types.StageLogTriage, "log-triage-skill", func(d *Dependencies) Agent {
			return NewLogTriagerAgent(d, LogTriageSettings{Enabled: true})
		}},
		{types.AgentPerfTriager, types.StagePerfTriage, "perf-triage-skill", func(d *Dependencies) Agent {
			return NewPerfTriagerAgent(d, PerfTriageSettings{Enabled: true})
		}},
		{types.AgentMultiRepoFocus, types.StageMultiRepoFocus, "multi-repo-focus-skill", NewMultiRepoFocusAgent},
		{types.AgentWriteAnalyzer, types.StageWriteAnalyze, "write-analysis-skill", NewWriteAnalyzerAgent},
		{types.AgentWriteController, types.StageWriteController, "write-controller-skill", NewWriteControllerAgent},
		{types.AgentPlanner, types.StagePlan, "change-plan-skill", NewPlannerAgent},
		{types.AgentCoder, types.StageApply, "code-write-skill", NewCoderAgent},
		{types.AgentVerifier, types.StageVerify, "test-execute-skill", NewVerifierAgent},
	} {
		t.Run(string(tc.agent), func(t *testing.T) {
			ctx := traceTeachingRuntimeContext(tc.stage)
			ctx.AgentName = tc.agent
			ctx.AttachedLog = "2026-11-29 04:00:00.000 E app: request failed\n"
			ctx.Mutable.AppendDispatchToolResult(types.ToolResult{ToolName: "trace_query", Success: true,
				Summary: "[trace_query: view=window_stats] left by the previous dispatch"})
			reg := tool.NewRegistry()
			tool.RegisterDefaults(reg)
			capture := &runningBufferCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("captured the first request")}, mutable: ctx.Mutable}
			_, err := tc.build(&Dependencies{LLM: capture, Tools: reg, MaxIterations: 1}).Execute(ctx, traceTeachingSkill(t, tc.skill))
			if !errors.Is(err, capture.stop) || capture.calls != 1 {
				t.Fatalf("the %s's first request was not sent once: calls=%d err=%v", tc.agent, capture.calls, err)
			}
			if left := capture.atFirstRequest; len(left) != 0 {
				t.Fatalf("the %s's loop sent its first request on the previous dispatch's running buffer: %d results (%s)", tc.agent, len(left), left[0].ToolName)
			}
		})
	}
}
