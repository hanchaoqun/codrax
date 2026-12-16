package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
)

const frameQueryDescription = "Investigate a specific gap in the selected Trace. Reuse covered frame_root_cause_bundle results for the same capture, thread, window and filters. For incomplete evidence use window_stats for thread states, wakeup_chain for observed wake edges, critical_blocking_calls for waits and dependencies, root_cause_rank for candidates. Batch independent sides. Keep frame markers, closed callbacks and wider analysis windows distinct. Preserve coverage and source lines. A candidate, wake edge or overlap alone does not prove a cause. Keep measured occupancy distinct from estimated savings and shader cache hits separate from misses. See view and field contracts below. Use trace_capabilities(view, detail=true) for other measurement contracts and trace_catalog for recorded availability."

func frameAnalysisSchemas(tools []llm.ToolSchema, bound []string) []llm.ToolSchema {
	for i, t := range tools {
		if t.Name != "emit_analysis" {
			continue
		}
		var root map[string]json.RawMessage
		var fields map[string]json.RawMessage
		var required []string
		if json.Unmarshal(t.Parameters, &root) != nil || json.Unmarshal(root["properties"], &fields) != nil ||
			json.Unmarshal(root["required"], &required) != nil {
			return tools
		}
		for _, key := range bound {
			delete(fields, key)
		}
		required = slices.DeleteFunc(required, func(key string) bool { return slices.Contains(bound, key) })
		root["properties"], _ = json.Marshal(fields)
		root["required"], _ = json.Marshal(required)
		out := slices.Clone(tools)
		out[i].Parameters, _ = json.Marshal(root)
		return out
	}
	return tools
}

// Compare actual projected tool and message segments. This is a local
// fingerprint, not a provider cache hit or a token estimate.
func frameRequestPrefix(previous [][32]byte, messages []llm.Message, tools []llm.ToolSchema) ([][32]byte, string) {
	raw, _ := json.Marshal(tools)
	current := make([][32]byte, len(messages)+1)
	current[0] = sha256.Sum256(raw)
	for i, m := range messages {
		raw, _ = json.Marshal(m)
		current[i+1] = sha256.Sum256(raw)
	}
	switch {
	case len(previous) == 0:
		return current, "initial"
	case previous[0] != current[0]:
		return current, "tools"
	}
	for i := 1; i < min(len(previous), len(current)); i++ {
		if previous[i] != current[i] {
			return current, fmt.Sprintf("message[%d]", i-1)
		}
	}
	if len(previous) != len(current) {
		return current, fmt.Sprintf("length[%d]", min(len(previous), len(current))-1)
	}
	return current, "unchanged"
}

// Number retained trace_query calls in order, including those whose results
// were pruned. Only point to a result still present in this request. Match the
// replay ticket's encoding, including the actual path and window.
func compactFrameQueryHistory(messages []llm.Message) ([]llm.Message, map[string]int) {
	type query struct {
		params string
		number int
	}
	type output struct{ params, text string }
	calls := make(map[string]query)
	visible := make(map[string]int)
	first := make(map[output]int)
	var out []llm.Message
	number := 0
	for i, m := range messages {
		if m.Role == "assistant" {
			for _, call := range m.ToolCalls {
				if call.Name != "trace_query" {
					continue
				}
				number++
				var args map[string]json.RawMessage
				if call.ID != "" && json.Unmarshal(call.Params, &args) == nil {
					params, _ := json.Marshal(args)
					calls[call.ID] = query{string(params), number}
				}
			}
		}
		q, ok := calls[m.ToolCallID]
		if !ok || m.Role != "tool" || m.Content == "" || len(m.ContentParts) != 0 || strings.HasPrefix(m.Content, "[earlier tool result elided") {
			continue
		}
		key := output{q.params, m.Content}
		if first[key] == 0 {
			first[key] = q.number
			visible[q.params] = q.number
			continue
		}
		link := fmt.Sprintf("[Identical parameters and result as trace_query #%d above.]", first[key])
		if len(link) < len(m.Content) {
			if out == nil {
				out = slices.Clone(messages)
			}
			out[i].Content = link
		}
	}
	if out == nil {
		out = messages
	}
	return out, visible
}

// Only the provider's descriptions change. Keep the static system message
// first, then the tool overview, then field-specific instructions. Never use
// user content, tool output or a previous request as the surviving copy.
func compactFrameToolTeaching(messages []llm.Message, tools []llm.ToolSchema, frameViewHelp bool) []llm.ToolSchema {
	if len(messages) == 0 || messages[0].Role != "system" {
		return tools
	}
	system := frameTeachingSentences(messages[0].Content)
	out := slices.Clone(tools)
	for i := range out {
		t := &out[i]
		if t.Name != "trace_query" && t.Name != "emit_analysis" {
			continue
		}
		var root map[string]any
		decoder := json.NewDecoder(bytes.NewReader(t.Parameters))
		decoder.UseNumber()
		if decoder.Decode(&root) != nil {
			continue
		}
		// Workbench receipts and follow-up guidance precede the static overview.
		start := strings.LastIndexByte(t.Description, '\n') + 1
		t.Description = t.Description[:start] + uniqueFrameTeaching(t.Description[start:], system, nil)
		overview := frameTeachingSentences(t.Description[start:])
		var visit func(map[string]any)
		visit = func(node map[string]any) {
			if text, ok := node["description"].(string); ok {
				node["description"] = uniqueFrameTeaching(text, system, overview)
			}
			// Only descend through schema positions, never enum/default data.
			properties, _ := node["properties"].(map[string]any)
			for _, value := range properties {
				if field, ok := value.(map[string]any); ok {
					visit(field)
				}
			}
			if items, ok := node["items"].(map[string]any); ok {
				visit(items)
			}
		}
		if frameViewHelp && t.Name == "trace_query" {
			if view := frameSchemaObject(root, "properties", "view"); view != nil {
				view["description"] = "Select a view for an unresolved frame question. Inspect the frame bundle coverage first. Use span_window for matched spans, thread_timeline for state intervals, interaction_stats for peer counts, cpu_state_frequency for supply, event_search for raw lines. Keep filters, time domain, target thread and requested scope explicit. Preserve missing coverage and distinguish state, dependency, and causal proof. Consult trace_capabilities(view, detail=true) before using unfamiliar views or field combinations."
			}
		}
		visit(root)
		if compact, err := json.Marshal(root); err == nil && len(compact) < len(t.Parameters) {
			t.Parameters = compact
		}
	}
	return out
}

// Drop only complete, substantial sentences copied verbatim. A short
// condition or an unfinished sentence stays next to the field it qualifies.
func frameTeachingSentences(text string) map[string]bool {
	lines := make(map[string]bool)
	for paragraph := range strings.SplitSeq(text, "\n") {
		for sentence := range strings.SplitAfterSeq(paragraph, ". ") {
			line := strings.TrimSpace(sentence)
			if len(line) >= 80 && strings.HasSuffix(line, ".") {
				lines[line] = true
			}
		}
	}
	return lines
}

func uniqueFrameTeaching(text string, system, overview map[string]bool) string {
	var b strings.Builder
	for sentence := range strings.SplitAfterSeq(text, ". ") {
		line := strings.TrimSpace(sentence)
		if system[line] || overview[line] {
			continue
		}
		b.WriteString(sentence)
	}
	if b.Len() == len(text) {
		return text
	}
	if b.Len() == 0 {
		return "See the system and tool instructions for this field."
	}
	return strings.TrimSpace(b.String())
}
