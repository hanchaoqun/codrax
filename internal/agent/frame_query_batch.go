package agent

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

func frameQueryLimit(ctx *types.AgentContext) int {
	if ctx.ExploreDispatchKind == types.NodeValidate {
		return exploreValidateTraceQueryBatchCap
	}
	if explorerFrameBundleFollowups(ctx) {
		return exploreFrameTraceQueryBatchCap
	}
	return exploreDefaultTraceQueryBatchCap
}

var frameBatchViews = []string{"window_stats", "wakeup_chain", "critical_blocking_calls", "thread_timeline", "interaction_stats", "root_cause_rank"}

func offerFrameQueryBatch(ctx *types.AgentContext, tools []llm.ToolSchema) ([]llm.ToolSchema, int) {
	limit := frameQueryLimit(ctx)
	if policy := types.NormalizeReadDispatchPolicy(ctx.ReadDispatchPolicy); policy.Active && policy.MaxToolCalls > 0 {
		limit = min(limit, policy.MaxToolCalls)
	}
	limit = min(limit, ctx.Mutable.BudgetRemaining("trace_query"))
	if limit < 2 {
		return tools, 0
	}
	for i, t := range tools {
		if t.Name != "trace_query" {
			continue
		}
		var root, fields map[string]json.RawMessage
		if json.Unmarshal(t.Parameters, &root) != nil || json.Unmarshal(root["properties"], &fields) != nil || fields["view"] == nil {
			break
		}
		fields["additional_frame_views"], _ = json.Marshal(map[string]any{
			"description": fmt.Sprintf("Send independent queries together now (up to %d views total across all calls). For the same explicit source/path, pid, time_start/end and platform, add independent views here, e.g. critical_blocking_calls alongside wakeup_chain when both are needed. No other options inherited. Use separate calls in this reply for different scopes or filters. Wait only for evidence that determines the next query. Do not add speculative views.", limit),
			"type":        "array", "minItems": 1, "maxItems": limit - 1,
			"items": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"view"},
				"properties": map[string]any{"view": map[string]any{"type": "string", "enum": frameBatchViews}, "limit": map[string]string{"type": "integer"}, "max_depth": map[string]string{"type": "integer"}, "include_window_stats": map[string]string{"type": "boolean"}, "interaction_direction": map[string]string{"type": "string"}}},
		})
		root["properties"], _ = json.Marshal(fields)
		out := slices.Clone(tools)
		out[i].Parameters, _ = json.Marshal(root)
		return out, limit
	}
	return tools, 0
}

// Expand before the normal schema, batch, budget and history paths. Never
// inherit a parent filter or allow a sibling to change the selected scope.
func expandFrameQueries(calls []llm.ToolCall, limit int) []llm.ToolCall {
	var out []llm.ToolCall
	for _, c := range calls {
		var main map[string]json.RawMessage
		if c.Name != "trace_query" || json.Unmarshal(c.Params, &main) != nil || main["additional_frame_views"] == nil {
			out = append(out, c)
			continue
		}
		var extra []map[string]json.RawMessage
		valid := json.Unmarshal(main["additional_frame_views"], &extra) == nil && len(extra) > 0 && len(extra) < limit
		delete(main, "additional_frame_views")
		scope := map[string]json.RawMessage{}
		for _, k := range []string{"source", "path", "pid", "time_start", "time_end", "platform"} {
			if v := main[k]; v != nil {
				scope[k] = v
				delete(main, k)
			}
		}
		var pid int
		var source, path string
		json.Unmarshal(scope["source"], &source)
		json.Unmarshal(scope["path"], &path)
		valid = valid && (source == "attached_trace" || source == "path" && path != "") && json.Unmarshal(scope["pid"], &pid) == nil && pid > 0
		for _, k := range []string{"time_start", "time_end"} {
			var timestamp json.Number
			valid = valid && json.Unmarshal(scope[k], &timestamp) == nil && timestamp != ""
		}
		group := append([]map[string]json.RawMessage{main}, extra...)
		for _, view := range group {
			var name string
			valid = valid && json.Unmarshal(view["view"], &name) == nil && slices.Contains(frameBatchViews, name)
			for k := range view {
				switch k {
				case "view", "limit", "max_depth", "include_window_stats", "interaction_direction":
				default:
					valid = false
				}
			}
		}
		if !valid {
			c.ParamSchemaValidationError = "additional_frame_views requires supported views sharing explicit source, pid and window. Send filtered queries separately."
			out = append(out, c)
			continue
		}
		for i, v := range group {
			for k, value := range scope {
				v[k] = value
			}
			if i > 0 {
				c = ensureToolInvocationID(llm.ToolCall{Name: "trace_query"})
			}
			c.Params, _ = json.Marshal(v)
			out = append(out, c)
		}
	}
	return out
}
