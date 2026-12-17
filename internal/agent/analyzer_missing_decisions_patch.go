package agent

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

type analyzerDecisionPatch struct {
	draft     map[string]json.RawMessage
	fields    []string
	message   llm.Message
	correct   bool
	removable []string
}

func newAnalyzerDecisionPatch(ctx *types.AgentContext, call llm.ToolCall, result types.ToolResult) *analyzerDecisionPatch {
	if call.Name != "emit_analysis" || result.ToolName != call.Name || result.Success ||
		result.Repair == nil || len(result.Repair.Fields) == 0 {
		return nil
	}
	correct := result.Repair.Code == tool.EmitAnalysisFrameDecisions
	if !correct && result.Repair.Code != tool.EmitAnalysisMissingDecisions {
		return nil
	}
	patch := &analyzerDecisionPatch{fields: result.Repair.Fields, correct: correct}
	if json.Unmarshal(call.Params, &patch.draft) != nil || patch.draft == nil {
		return nil
	}
	if correct {
		// Keep all unrelated decisions local. The role and classifier tuple
		// constrains which profile changes will pass the original gate.
		saved := map[string]json.RawMessage{}
		for _, key := range []string{"intent", "scenario", "predicates", "diagnostic_profile", "runtime_artifact_scope_profile", "runtime_target_profile", "runtime_targets", "runtime_question_profile", "requested_answer_dimensions", "rationale"} {
			if value, ok := patch.draft[key]; ok {
				saved[key] = value
			}
		}
		if saved["runtime_targets"] != nil && slices.Contains(patch.fields, "runtime_targets") {
			patch.removable = append(patch.removable, "runtime_targets")
		}
		if saved["rationale"] != nil {
			patch.removable = append(patch.removable, "rationale")
		}
		values, _ := json.Marshal(saved)
		patch.message = llm.Message{Role: "user", Content: "Correct only the rejected frame decisions and their dependencies. Return complete changed fields. Omission preserves a field. Use remove only for explicitly obsolete optional fields. Preserve the two sources, requested roles and literal quotes. The merged object will be revalidated.\n" + result.Summary + "\nSaved decisions: " + string(values) + "\nCurrent request:\n" + types.StripConversationPrefix(ctx.Objective)}
		return patch
	}
	for _, field := range patch.fields {
		if current := patch.draft[field]; len(current) != 0 && !bytes.Equal(bytes.TrimSpace(current), []byte("null")) {
			return nil
		}
	}
	prompt := "Complete the missing analysis decisions only. Decide from the current request and use its literal wording for source_quote. The existing analysis stays as submitted. For runtime_question_profile, use fact_families only with bounded_fact_set or bounded_effect_verdict. Omit fact_families for causal_diagnosis and other scopes. The two relation booleans are independent decisions. Call emit_analysis with only the fields in the provided schema."
	if len(patch.draft["requested_answer_dimensions"]) != 0 {
		prompt += "\nExisting answer dimensions to preserve:\n" + string(patch.draft["requested_answer_dimensions"])
	}
	patch.message = llm.Message{Role: "user", Content: prompt + "\nCurrent request:\n" + types.StripConversationPrefix(ctx.Objective)}
	return patch
}

func (p *analyzerDecisionPatch) project(schemas []llm.ToolSchema) (llm.ToolSchema, bool) {
	for _, schema := range schemas {
		if schema.Name != "emit_analysis" {
			continue
		}
		var full struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if json.Unmarshal(schema.Parameters, &full) != nil {
			return llm.ToolSchema{}, false
		}
		properties := make(map[string]json.RawMessage, len(p.fields))
		for _, field := range p.fields {
			if len(full.Properties[field]) == 0 {
				return llm.ToolSchema{}, false
			}
			properties[field] = full.Properties[field]
		}
		root := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		description := "Supply only the missing analyzer decisions."
		if p.correct {
			description = "Return only the changed frame fields. Do not repeat the full analysis."
			root["minProperties"] = 1
			if len(p.removable) > 0 {
				properties["remove"], _ = json.Marshal(map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": p.removable}})
			}
		} else {
			root["required"] = p.fields
		}
		params, _ := json.Marshal(root)
		return llm.ToolSchema{Name: schema.Name, Description: description, Parameters: params}, true
	}
	return llm.ToolSchema{}, false
}

func (p *analyzerDecisionPatch) expand(raw json.RawMessage) json.RawMessage {
	var patch map[string]json.RawMessage
	if json.Unmarshal(raw, &patch) != nil || len(patch) == 0 || !p.correct && len(patch) != len(p.fields) {
		return json.RawMessage("{}")
	}
	draft := maps.Clone(p.draft)
	if p.correct && patch["remove"] != nil {
		var keys []string
		if json.Unmarshal(patch["remove"], &keys) != nil || len(keys) == 0 {
			return json.RawMessage("{}")
		}
		for _, key := range keys {
			if !slices.Contains(p.removable, key) || patch[key] != nil || draft[key] == nil {
				return json.RawMessage("{}")
			}
			delete(draft, key)
		}
		delete(patch, "remove")
	}
	for field, value := range patch {
		if !slices.Contains(p.fields, field) || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return json.RawMessage("{}")
		}
		draft[field] = value
	}
	out, _ := json.Marshal(draft)
	return out
}
