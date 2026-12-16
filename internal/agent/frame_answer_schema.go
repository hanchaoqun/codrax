package agent

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Both the planner and the sender use this view. Execution and local repairs
// still consume the canonical, ungrouped branches.
func requestToolSchemas(ctx *types.AgentContext, tools []llm.ToolSchema) []llm.ToolSchema {
	wire := llm.CompactToolSchemas(tools)
	if ctx == nil || ctx.Stage != types.StageFinalize || ctx.Mode.IsWrite() || !frameAnalysisRequest(requestModelFromContext(ctx)) {
		return wire
	}
	for i, t := range wire {
		if t.Name != "emit_answer_document" {
			continue
		}
		h, accepted := currentInvestigationNarrativeHandoff(ctx)
		draft := accepted && h.InterpretationRole == types.InvestigationIndependentAnalysis && len(h.InterpretationUnits) > 0
		_, _, _, single := preparedSingleFrameTarget(ctx)
		compact := frameAnswerWireSchema(t.Parameters, draft, draft && single)
		if draft || len(compact) < len(t.Parameters) {
			wire = slices.Clone(wire)
			wire[i].Parameters = compact
		}
		break
	}
	return wire
}

func compactFrameAnswerSchema(raw json.RawMessage) json.RawMessage {
	return frameAnswerWireSchema(raw, false, false)
}

// Only prose is substituted. Evidence bindings and all report validation
// remain on the canonical document, including the expanded limitations.
func expandFrameFindings(call *llm.ToolCall, shown map[int]string) {
	expandFrameAnswer(call, shown, false)
}

func expandFrameAnswer(call *llm.ToolCall, shown map[int]string, single bool) {
	if !bytes.Contains(call.Params, []byte("investigation_unit")) && !bytes.Contains(call.Params, []byte(`"frame`)) {
		return
	}
	var root map[string]json.RawMessage
	var blocks []map[string]json.RawMessage
	if json.Unmarshal(call.Params, &root) != nil || json.Unmarshal(root["blocks"], &blocks) != nil {
		return
	}
	changed := false
	for _, block := range blocks {
		var kind, claim string
		json.Unmarshal(block["kind"], &kind)
		if single && json.Unmarshal(block["claim_uses"], &claim) == nil && (claim == "frame" || claim == "frame_with_limit") {
			if block["facet_ids"] != nil || block["runtime_measurement"] != nil || (kind != "section" && kind != "summary" && kind != "caveat") || block["text"] == nil {
				call.ParamSchemaValidationError = "Use frame claim shortcuts only on Trace prose without explicit facet_ids or native measurements."
				return
			}
			block["claim_uses"] = json.RawMessage(`[{"claim_form":"external_observation","facet_id":"observed_artifact_fact"}]`)
			block["facet_ids"] = json.RawMessage(`["observed_artifact_fact"]`)
			if claim == "frame_with_limit" {
				block["facet_ids"] = json.RawMessage(`["observed_artifact_fact","uncertainty_boundary"]`)
			}
			changed = true
		}
		var ref map[string]json.RawMessage
		if json.Unmarshal(block["text"], &ref) != nil || ref == nil {
			continue
		}
		var index *int
		if len(ref) != 1 || json.Unmarshal(ref["investigation_unit"], &index) != nil || index == nil || shown[*index] == "" || (kind != "section" && kind != "caveat") {
			call.ParamSchemaValidationError = "Use a shown investigation_unit index in section or caveat text only, or supply original prose."
			return
		}
		block["text"], _ = json.Marshal(shown[*index])
		changed = true
	}
	if changed {
		root["blocks"], _ = json.Marshal(blocks)
		call.Params, _ = json.Marshal(root)
	}
}

func frameAnswerWireSchema(raw json.RawMessage, draft, single bool) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root map[string]any
	if dec.Decode(&root) != nil {
		return raw
	}
	props, _ := root["properties"].(map[string]any)
	blocks, _ := props["blocks"].(map[string]any)
	item, _ := blocks["items"].(map[string]any)
	fields, _ := item["properties"].(map[string]any)
	binding, _ := props["runtime_work_binding"].(map[string]any)
	relation, _ := fields["runtime_work_relation"].(map[string]any)
	groupFrameWorkChoices(binding)
	groupFrameWorkChoices(relation)

	// Reuse an exact measurement subset already published by schema compaction.
	// Each enum entry remains an indivisible (observation, view) object.
	measurement, _ := fields["runtime_measurement"].(map[string]any)
	target, _ := measurement["else"].(map[string]any)
	whole, _ := target["enum"].([]any)
	defs, _ := root["$defs"].(map[string]any)
	if len(whole) > 0 && target["anyOf"] == nil && len(defs) > 0 {
		keys := make([]string, len(whole))
		for i, row := range whole {
			val, _ := json.Marshal(row)
			keys[i] = string(val)
		}
		var best []any
		bestSize := len(raw)
		names := make([]string, 0, len(defs))
		for name := range defs {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if !strings.HasPrefix(name, "shared_schema_") {
				continue
			}
			def, _ := defs[name].(map[string]any)
			properties, _ := def["properties"].(map[string]any)
			source, _ := properties["runtime_measurement"].(map[string]any)
			rows, _ := source["enum"].([]any)
			if len(source) != 1 || len(rows) == 0 || len(rows) > len(whole) {
				continue
			}
			subset := make(map[string]bool, len(rows))
			for _, row := range rows {
				val, _ := json.Marshal(row)
				subset[string(val)] = true
			}
			var extra []any
			for i, key := range keys {
				if !subset[key] {
					extra = append(extra, whole[i])
				}
			}
			if len(whole)-len(extra) != len(subset) {
				continue
			}
			branches := []any{map[string]any{"$ref": "#/$defs/" + name + "/properties/runtime_measurement"}}
			if len(extra) > 0 {
				branches = append(branches, map[string]any{"enum": extra})
			}
			encoded, _ := json.Marshal(branches)
			if len(encoded) < bestSize {
				best, bestSize = branches, len(encoded)
			}
		}
		current, _ := json.Marshal(whole)
		if best != nil && bestSize+1 < len(current) {
			delete(target, "enum")
			target["anyOf"] = best
		}
	}
	if claims, ok := fields["claim_uses"]; ok && single {
		fields["claim_uses"] = map[string]any{"oneOf": []any{claims, map[string]any{
			"type": "string", "enum": []string{"frame", "frame_with_limit"},
			"description": "For verified attached Trace prose only (summary, section, caveat), prefer frame to bind observed_artifact_fact and external_observation. frame_with_limit also declares uncertainty_boundary. Omit facet_ids with these shortcuts. Keep principal role and causal strength explicit. Use the full array for other claims.",
		}}}
	}
	if body, ok := fields["text"]; ok && draft {
		fields["text"] = map[string]any{"oneOf": []any{body, map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"investigation_unit"},
			"properties":  map[string]any{"investigation_unit": map[string]any{"type": "integer", "minimum": 0}},
			"description": "Section or caveat only. Select a shown single-line unit index to reuse its text and ALL boundaries verbatim after verifying evidence, scope and language. Keep required claim bindings. Use prose for revisions, conflicts or missing evidence.",
		}}}
	}
	out, _ := json.Marshal(root)
	if draft || len(out) < len(raw) {
		return out
	}
	return raw
}

// Group observations only if their entire sets of allowed conclusions match.
// The row template includes block_id, required keys and every other constraint.
func groupFrameWorkChoices(field map[string]any) {
	choices, _ := field["oneOf"].([]any)
	if len(choices) < 2 {
		return
	}
	var template []byte
	var ids []string
	allowed := make(map[string][]string)
	for _, choice := range choices {
		row, _ := choice.(map[string]any)
		props, _ := row["properties"].(map[string]any)
		obs, _ := props["observation_id"].(map[string]any)
		conclusion, _ := props["conclusion"].(map[string]any)
		id, ok := obs["const"].(string)
		verdict, valid := conclusion["const"].(string)
		if !ok || !valid || len(obs) != 1 || len(conclusion) != 1 || slices.Contains(allowed[id], verdict) {
			return
		}
		delete(props, "observation_id")
		delete(props, "conclusion")
		shape, _ := json.Marshal(row)
		props["observation_id"], props["conclusion"] = obs, conclusion
		if template == nil {
			template = shape
		} else if !bytes.Equal(template, shape) {
			return
		}
		if allowed[id] == nil {
			ids = append(ids, id)
		}
		allowed[id] = append(allowed[id], verdict)
	}
	groups := map[string][]string{}
	var ordered []string
	for _, id := range ids {
		sort.Strings(allowed[id])
		values, _ := json.Marshal(allowed[id])
		key := string(values)
		if groups[key] == nil {
			ordered = append(ordered, key)
		}
		groups[key] = append(groups[key], id)
	}
	if len(ordered) >= len(choices) {
		return
	}
	grouped := make([]any, 0, len(ordered))
	for _, key := range ordered {
		var row map[string]any
		dec := json.NewDecoder(bytes.NewReader(template))
		dec.UseNumber()
		_ = dec.Decode(&row)
		props := row["properties"].(map[string]any)
		props["observation_id"] = map[string]any{"enum": groups[key]}
		props["conclusion"] = map[string]any{"enum": allowed[groups[key][0]]}
		if len(allowed[groups[key][0]]) == 1 {
			props["conclusion"] = map[string]any{"const": allowed[groups[key][0]][0]}
		}
		grouped = append(grouped, row)
	}
	field["oneOf"] = grouped
}
