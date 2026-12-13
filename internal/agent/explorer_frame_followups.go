package agent

import (
	"encoding/json"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/textfmt"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Keep read_file's path, gutter and feedback, and the original tool result
// for grounding. Only reference a complete row still present in this prompt.
func toolHistorySummary(ctx *types.AgentContext, history []llm.Message, result *types.ToolResult) string {
	if result.ToolName != "read_file" || !result.Success || ctx == nil || ctx.Stage != types.StageExplore {
		return result.Summary
	}
	fact, ok := ctx.AttachedLogCatalog.PreparedFrameFact()
	if !ok {
		return result.Summary
	}
	before, after, found := strings.Cut(result.Summary, fact.Text)
	// PhysicalLines removes LF but retains CR on Windows attachments.
	end := strings.TrimPrefix(after, "\r")
	if !found || !strings.HasSuffix(before, textfmt.LineGutter([]string{""}, 1)) || (end != "" && !strings.HasPrefix(end, "\n")) {
		return result.Summary
	}
	for _, m := range history {
		if m.Role == "user" && strings.Contains(m.Content, "record_ref="+fact.RecordRef) && strings.Contains(m.Content, fact.Text) {
			return before + "[Same complete row as attached record_ref=" + fact.RecordRef + "]" + after
		}
	}
	return result.Summary
}

func frameAnalysisRequest(rm *types.RequestModel) bool {
	if rm == nil {
		return false
	}
	if types.FrameCausalityQualifierApplicable(rm) || rm.NativeFrameSelection.HasVerifiedWorkbenchFrame() {
		return true
	}
	_, paired := rm.RequestedTraceFramePair()
	return paired
}

const frameSubmissionTeaching = "Frame completion: investigate all material gaps first. Call tools directly without narrating routine plans. Explain new conflicts, changes of direction or blockers. The program retains the original observations and comparison tables. Cite their IDs instead of transcribing frame metrics, per-thread state rows or both operands into aggregate_facts. Keep newly derived findings, requested counts and member sets, negative evidence and exact scope. A comparison of measurements is scalar_value; grouped_count is for one integer. Use the current completion schema. With native evidence, diagnose once in interpretation_units. Each unit should be a reusable single-paragraph section in the answer language. Give the deciding observation, its interpretation and scope once. Put inseparable limitations in boundaries and locators in support_refs. Avoid re-listing raw rows or repeating other units. Preserve disconfirming evidence, alternative explanations and unresolved links. Do not draft a second report. Follow the current schema for reason. Without a native handoff preserve findings and boundaries in reason."

const explorerFrameFollowupTeaching = "The first frame bundle is already available. Use its published values, source lines and evidence IDs directly for covered facts. Identify only evidence gaps that can change the answer. Send all independent trace_query calls whose selectors are already known together in this tool-call batch (up to eight); this includes distinct business-span references already returned by the bundle. Wait for a result only when it supplies a selector or a decision needed by the next query. When no material gap remains, submit the completion with current evidence."

func explorerFrameBundleFollowups(ctx *types.AgentContext) bool {
	if ctx == nil || ctx.Stage != types.StageExplore || ctx.ExploreDispatchKind == types.NodeValidate ||
		ctx.Mutable == nil || !ctx.AttachedTraceMaterial.SinglePhysicalSource() {
		return false
	}
	if _, _, _, ok := types.KnownSingleFrameTraceTarget(ctx.Mutable.RequestModel()); !ok {
		return false
	}
	for _, result := range ctx.Mutable.DispatchToolResults() {
		if len(result.TraceFrameBundleCoveredViews) > 0 {
			return true
		}
	}
	return false
}

// Exploration and reporting must agree on the exact saved frame.
func preparedSingleFrameTarget(ctx *types.AgentContext) (int, float64, float64, bool) {
	saved, prepared := ctx.AttachedLogCatalog.PreparedFrameFact()
	if !prepared || !ctx.AttachedTraceMaterial.SinglePhysicalSource() {
		return 0, 0, 0, false
	}
	pid, start, end, known := types.KnownSingleFrameTraceTarget(requestModelFromContext(ctx))
	startNS, startOK := types.TraceComparisonTimeNS(start)
	endNS, endOK := types.TraceComparisonTimeNS(end)
	if !known || !startOK || !endOK || pid != saved.TID || startNS != saved.StartNS || endNS != saved.EndNS {
		return 0, 0, 0, false
	}
	return pid, start, end, true
}

// The saved row has already been read into the initial request. The first
// exact query has no model-selected parameters. Keep the normal tool surface,
// budget, result and history so follow-ups see the same source-bound evidence.
func (b *BaseAgent) preparedFrameBundle(ctx *types.AgentContext, surface map[string]bool) (llm.ToolCall, *types.ToolResult) {
	if ctx.Stage != types.StageExplore || ctx.Mode.IsWrite() || ctx.ExploreDispatchKind == types.NodeValidate ||
		ctx.CompletionOnlySurface || !surface["trace_query"] || ctx.Mutable.TurnAArtifacts() != nil {
		return llm.ToolCall{}, nil
	}
	pid, start, end, known := preparedSingleFrameTarget(ctx)
	if !known {
		return llm.ToolCall{}, nil
	}
	params, _ := json.Marshal(map[string]any{"source": "attached_trace", "view": "frame_root_cause_bundle",
		"pid": pid, "time_start": start, "time_end": end})
	call := ensureToolInvocationID(llm.ToolCall{Name: "trace_query", Params: params})
	result, _ := b.executeTool(ctx, call, surface)
	return call, result
}
