package agent

import (
	"encoding/json"
	"maps"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Publish only exact available choices. The model chooses their relevance;
// neither schema projection nor completion creates a population from prose.
func projectExplorerMeasurementMemberSchema(ctx *types.AgentContext, schemas []llm.ToolSchema) []llm.ToolSchema {
	const field = "runtime_measurement_member_sets"
	choices := tool.RuntimeMemberSetChoices(types.ToolBusContext(ctx, types.AgentExplorer))
	out := append([]llm.ToolSchema(nil), schemas...)
	for i, schema := range out {
		if schema.Name != explorerCompletionToolName {
			continue
		}
		if ctx != nil && !ctx.Mode.IsWrite() {
			if slot := tool.MemberAppendSlot(ctx.Mutable); slot != "" {
				schema.Parameters = memberAppendSchema(schema.Parameters, slot)
				out[i].Parameters = schema.Parameters
			}
		}
		if len(choices) == 0 {
			if projected, ok := omitJSONSchemaTopLevelProperty(schema.Parameters, field); ok {
				out[i].Parameters = projected
			}
			continue
		}
		var root map[string]json.RawMessage
		var properties map[string]json.RawMessage
		if json.Unmarshal(schema.Parameters, &root) != nil || json.Unmarshal(root["properties"], &properties) != nil {
			continue
		}
		var property map[string]json.RawMessage
		var items map[string]json.RawMessage
		if json.Unmarshal(properties[field], &property) != nil || json.Unmarshal(property["items"], &items) != nil {
			continue
		}
		items["enum"], _ = json.Marshal(choices)
		if ctx.AnalysisIR.RequestModel.Predicates.HasPerMemberTable {
			property["description"], _ = json.Marshal("Top-level roster selection for completion; native_fact_handoff.runtime_measurements alone does not satisfy it. " + types.RuntimeMeasurementMemberSetTeaching)
		}
		property["items"], _ = json.Marshal(items)
		properties[field], _ = json.Marshal(property)
		root["properties"], _ = json.Marshal(properties)
		out[i].Parameters, _ = json.Marshal(root)
	}
	return projectExplorerNativeFactHandoffSchema(ctx, out)
}

// Specialize the existing item schema, preserving its field constraints.
// The completion tool still validates the entire draft after the edit.
func memberAppendSchema(raw json.RawMessage, slot string) json.RawMessage {
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return raw
	}
	props, _ := root["properties"].(map[string]any)
	facts, _ := props["aggregate_facts"].(map[string]any)
	item, _ := facts["items"].(map[string]any)
	fields, _ := item["properties"].(map[string]any)
	if props["repair_patch"] == nil || fields["kind"] == nil || fields["members"] == nil || fields["label"] == nil {
		return raw
	}
	copyFields := maps.Clone(fields)
	for key, prop := range fields {
		// Keep the wire constraints without repeating the aggregate catalog.
		if schema, ok := prop.(map[string]any); ok {
			f := maps.Clone(schema)
			delete(f, "description")
			copyFields[key] = f
		}
	}
	copyFields["kind"] = map[string]any{"type": "string", "enum": []string{"member_set"}}
	object := maps.Clone(item)
	object["properties"] = copyFields
	required, _ := item["required"].([]any)
	object["required"] = append(required, "members")
	props["repair_patch"] = map[string]any{"type": "object", "description": tool.MemberAppendTeaching, "properties": map[string]any{slot: object}, "required": []string{slot}, "additionalProperties": false}
	result, err := json.Marshal(root)
	if err != nil {
		return raw
	}
	return result
}
