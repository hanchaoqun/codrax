package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Only shorten the provider's copy. The per-turn roster is authoritative:
// normal validation and durable history always see the original IDs.
func shortFrameMeasurementRefs(tools []llm.ToolSchema) ([]llm.ToolSchema, map[string]string) {
	return frameMeasurementChoices(tools, false)
}

func frameMeasurementChoices(tools []llm.ToolSchema, bundle bool) ([]llm.ToolSchema, map[string]string) {
	for i, schema := range tools {
		if schema.Name != explorerCompletionToolName {
			continue
		}
		var root map[string]any
		decoder := json.NewDecoder(bytes.NewReader(schema.Parameters))
		decoder.UseNumber()
		if decoder.Decode(&root) != nil {
			break
		}
		fields := frameSchemaObject(root, "properties", "native_fact_handoff", "properties")
		selection := frameSchemaObject(fields, "measurement_refs")
		refs, _ := frameSchemaObject(selection, "items")["enum"].([]any)
		whole := frameSchemaObject(fields, "runtime_measurements")
		receipts, _ := frameSchemaObject(whole, "items")["enum"].([]any)
		if len(refs)+len(receipts) == 0 {
			break
		}

		// Use one key per observation/view, even when multiple views share an ID.
		aliases, keys := make(map[string]string), make(map[string]string)
		var roster strings.Builder
		publications := make(map[string]string)
		roster.WriteString("Current observation|view keys (retain view and row indices):\n")
		add := func(ref string) string {
			if key := keys[ref]; key != "" {
				return key
			}
			key := "m" + strconv.Itoa(len(keys)+1)
			keys[ref], aliases[key] = key, ref
			if prefix, suffix, ok := strings.Cut(ref, "#"); bundle && ok && strings.HasPrefix(prefix, "trace_query:publication-") {
				if publications[prefix] == "" {
					publications[prefix] = "P" + strconv.Itoa(len(publications)+1)
					fmt.Fprintf(&roster, "%s = %s\n", publications[prefix], prefix)
				}
				ref = publications[prefix] + "#" + suffix
			}
			fmt.Fprintf(&roster, "%s = %s\n", key, ref)
			return key
		}
		for j, ref := range refs {
			refs[j] = add(ref.(string))
		}
		for _, value := range receipts {
			receipt := value.(map[string]any)
			receipt["observation_id"] = add(receipt["observation_id"].(string) + "|" + receipt["view"].(string))
		}
		rows := frameSchemaObject(fields, "interpretation_units", "items", "properties", "native_refs", "items")
		branches, _ := rows["oneOf"].([]any)
		for _, branch := range branches {
			props := frameSchemaObject(branch.(map[string]any), "properties")
			ids := frameSchemaObject(props, "observation_id")["enum"].([]any)
			views := frameSchemaObject(props, "view")["enum"].([]any)
			if key := keys[ids[0].(string)+"|"+views[0].(string)]; key != "" {
				ids[0] = key
			}
		}
		if len(refs) != 0 {
			selection["description"] = "Row citations already select their tables. " + roster.String()
		} else {
			description, _ := whole["description"].(string)
			whole["description"] = description + "\n" + roster.String()
		}
		// The provider rejects object-valued enums. Keep each allowed receipt
		// as a pair, not separate ID/view lists that admit cross-products.
		// The original object enum still validates the expanded tool call.
		for _, table := range []map[string]any{whole, frameSchemaObject(fields, "answer_display"), frameSchemaObject(root, "properties", "runtime_measurement_member_sets")} {
			items := frameSchemaObject(table, "items")
			pairs, _ := items["enum"].([]any)
			if len(pairs) == 0 {
				continue
			}
			branches := make([]any, 0, len(pairs))
			for _, pair := range pairs {
				receipt := pair.(map[string]any)
				// Display and member-set choices can share an existing key
				// only for the identical publication, observation and view.
				id := receipt["observation_id"].(string)
				if key := keys[id+"|"+receipt["view"].(string)]; bundle && key != "" && strings.HasPrefix(id, "trace_query:publication-") {
					receipt["observation_id"] = key
				}
				branches = append(branches, map[string]any{"properties": map[string]any{
					"observation_id": map[string]any{"type": "string", "enum": []any{receipt["observation_id"]}},
					"view":           map[string]any{"type": "string", "enum": []any{receipt["view"]}},
				}})
			}
			delete(items, "enum")
			items["oneOf"] = branches
		}
		tools = slices.Clone(tools)
		tools[i].Parameters, _ = json.Marshal(root)
		return tools, aliases
	}
	return tools, nil
}

func frameSchemaObject(node map[string]any, path ...string) map[string]any {
	for _, key := range path {
		node, _ = node[key].(map[string]any)
	}
	return node
}

func expandFrameMeasurementRefs(raw json.RawMessage, aliases map[string]string) json.RawMessage {
	var draft map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&draft) != nil || len(bytes.TrimSpace(raw[decoder.InputOffset():])) != 0 {
		return raw
	}
	handoff, _ := draft["native_fact_handoff"].(map[string]any)
	refs, _ := handoff["measurement_refs"].([]any)
	changed := false
	for i, value := range refs {
		key, _ := value.(string)
		if ref, ok := aliases[key]; ok {
			refs[i] = ref
			changed = true
		}
	}
	expand := func(value any) {
		receipts, _ := value.([]any)
		for _, item := range receipts {
			receipt, _ := item.(map[string]any)
			key, _ := receipt["observation_id"].(string)
			view, _ := receipt["view"].(string)
			if id, ok := strings.CutSuffix(aliases[key], "|"+view); ok {
				receipt["observation_id"] = id
				changed = true
			}
		}
	}
	expand(handoff["runtime_measurements"])
	expand(handoff["answer_display"])
	expand(draft["runtime_measurement_member_sets"])
	units, _ := handoff["interpretation_units"].([]any)
	// The wire form can omit lifecycle prose when the investigator has
	// explicitly submitted its analysis. Keep the canonical completion gates,
	// including receipt binding and validation of the units themselves.
	if _, supplied := draft["reason"]; !supplied && draft["result_kind"] == "resolved" &&
		handoff["interpretation_role"] == string(types.InvestigationIndependentAnalysis) && len(units) > 0 {
		draft["reason"] = "Complete"
		changed = true
	}
	for _, item := range units {
		unit, _ := item.(map[string]any)
		expand(unit["native_refs"])
		support, _ := unit["support_refs"].([]any)
		for i, value := range support {
			key, _ := value.(string)
			if id, _, found := strings.Cut(aliases[key], "|"); found {
				support[i] = id
				changed = true
			}
		}
	}
	if !changed {
		return raw
	}
	out, _ := json.Marshal(draft)
	return out
}

type explorerMeasurementPatch struct {
	draft, handoff map[string]json.RawMessage
	schema         llm.ToolSchema
	message        llm.Message
	refs           map[string]string
	selectedRefs   []string
	rejectedRefs   []int
	rowRepair      *explorerNativeRowRepair
	traceBatch     []llm.ToolCall
	retainedFields bool
	keepHistory    bool
	receipts       map[string]json.RawMessage
}

func newExplorerMeasurementPatch(ctx *types.BusContext, call llm.ToolCall, result types.ToolResult) *explorerMeasurementPatch {
	repair := result.Repair
	if !result.Success && call.Name == "trace_query" && result.ToolName == call.Name &&
		repair != nil && repair.Code == tool.TraceQueryBusinessWindowConflict {
		return newExplorerTraceScopePatch(call, repair, types.StripConversationPrefix(ctx.Mutable.Objective()))
	}
	if result.Success || result.ToolName != explorerCompletionToolName || call.Name != explorerCompletionToolName || repair == nil {
		return nil
	}
	if repair.Code == "completion_field_repair" && ctx.AnalysisIR != nil && !ctx.Mode.IsWrite() && frameAnalysisRequest(&ctx.AnalysisIR.RequestModel) {
		_, paths := ctx.Mutable.InvestigationCompletionDraft()
		if len(paths) != 1 || !slices.Contains([]string{"/confidence", "/result_kind", "/reason"}, paths[0]) {
			return nil
		}
		// Reuse the canonical enum and meaning. A conclusion or confidence
		// decision still needs the original evidence, unlike a row type fix.
		var original struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if json.Unmarshal((&tool.EmitInvestigationComplete{}).Parameters(), &original) != nil {
			return nil
		}
		path := paths[0]
		params, _ := json.Marshal(map[string]any{
			"type": "object", "required": paths, "additionalProperties": false,
			"properties": map[string]json.RawMessage{path: original.Properties[path[1:]]},
		})
		return &explorerMeasurementPatch{
			retainedFields: true, keepHistory: true,
			schema:  llm.ToolSchema{Name: call.Name, Description: "Return only the replacement value keyed by the specified JSON pointer. The complete saved draft will be checked again.", Parameters: params},
			message: llm.Message{Role: "user", Content: result.Summary + "\nReturn only " + path + " in the tool arguments. Keep the other fields unchanged."},
		}
	}
	if repair.Metadata["rejected_rows"] != "" {
		_, paths := ctx.Mutable.InvestigationCompletionDraft()
		fields := make(map[string]any, len(paths))
		for _, path := range paths {
			typ := "object"
			if strings.HasSuffix(path, "/kind") {
				typ = "string"
			}
			fields[path] = map[string]string{"type": typ}
		}
		params, _ := json.Marshal(map[string]any{
			"type": "object", "properties": fields, "required": paths, "additionalProperties": false,
		})
		return &explorerMeasurementPatch{
			retainedFields: true,
			keepHistory:    repair.Metadata["verify_members"] == "true",
			schema:         llm.ToolSchema{Name: call.Name, Description: "Return replacements keyed by the supplied JSON pointers. For /kind return only the kind string. A measured comparison tuple uses scalar_value.", Parameters: params},
			message: llm.Message{Role: "user", Content: "Return only the named fields. For paths ending in /kind supply a string, for other paths supply the corrected row. Preserve operands, deltas, units, definitions, provenance and references. Use scalar_value for comparison measurements, with each operand in dimensions as {name,value}. Counts require one integer. Resolve membership against the evidence, never discard members to fit a count. All other fields are retained.\n" +
				result.Summary + "\nRows to correct: " + repair.Metadata["rejected_rows"]},
		}
	}
	var issues []struct {
		Field string `json:"field"`
		Code  string `json:"code"`
	}
	schemaRejection := repair.Code == toolRepairCodeToolParamsSchemaInvalid
	if !schemaRejection {
		if repair.Code != "native_fact_handoff" && repair.Code != "managed_delivery_native_handoff" {
			return nil
		}
		if json.Unmarshal([]byte(repair.Metadata["native_fact_handoff_violations"]), &issues) != nil || len(issues) == 0 {
			return nil
		}
	}
	patch := &explorerMeasurementPatch{refs: make(map[string]string)}
	if json.Unmarshal(call.Params, &patch.draft) != nil ||
		json.Unmarshal(patch.draft["native_fact_handoff"], &patch.handoff) != nil ||
		patch.handoff == nil {
		return nil
	}
	// Keep the original observations and the rejected draft in history:
	// deciding the finding is model work, not a row lookup or an automatic
	// conversion of boundaries into a diagnosis.
	if !schemaRejection && !ctx.Mode.IsWrite() && issues[0].Code == "invalid_unit_shape" && repair.Metadata["native_row_repairs"] == "" {
		draft, paths := ctx.Mutable.InvestigationCompletionDraft()
		if len(paths) != len(issues) || !bytes.Equal(draft, call.Params) {
			return nil
		}
		fields := make(map[string]any)
		for i, path := range paths {
			if !strings.HasPrefix(path, "/native_fact_handoff/interpretation_units/") || !strings.HasSuffix(path, "/text") || issues[i].Code != "invalid_unit_shape" {
				return nil
			}
			fields[path] = map[string]any{"type": "string", "minLength": 1}
		}
		params, _ := json.Marshal(map[string]any{
			"type": "object", "properties": fields, "required": paths, "additionalProperties": false,
		})
		return &explorerMeasurementPatch{
			retainedFields: true, keepHistory: true,
			schema:  llm.ToolSchema{Name: call.Name, Description: "Return only the missing findings keyed by the listed JSON pointers. The saved submission is rechecked.", Parameters: params},
			message: llm.Message{Role: "user", Content: "Give one concise, evidence-based finding per missing text field. The existing boundaries, references and other fields are retained. Return no wrapper or legacy interpretation."},
		}
	}
	const whole = "native_fact_handoff.runtime_measurements"
	if !tool.UsesCompactNativeFactHandoff(ctx) && ctx.AnalysisIR != nil && !ctx.Mode.IsWrite() &&
		frameAnalysisRequest(&ctx.AnalysisIR.RequestModel) && patch.handoff["measurement_refs"] == nil {
		if schemaRejection && strings.HasPrefix(strings.TrimPrefix(call.ParamSchemaValidationPath, "$."), whole+"[") ||
			!schemaRejection && (issues[0].Field == whole && issues[0].Code == "empty_selection" || strings.HasPrefix(issues[0].Field, whole+"[")) {
			for _, issue := range issues {
				if !(issue.Field == whole && issue.Code == "empty_selection" ||
					strings.HasPrefix(issue.Field, whole+"[") && (issue.Code == "unknown_id" || issue.Code == "wrong_view")) {
					return nil
				}
			}
			patch.receipts = make(map[string]json.RawMessage)
		}
	}
	if len(issues) > 1 && patch.receipts == nil {
		// The roster below resolves every stale reference in original order.
		for _, issue := range issues {
			if issue.Code != "unknown_current_ref" || !strings.HasPrefix(issue.Field, "native_fact_handoff.measurement_refs[") {
				return nil
			}
		}
	}
	var choices []types.AnswerRuntimeMeasurementReceipt
	if schemaRejection {
		choices = tool.NativeFactHandoffChoices(ctx)
	} else if json.Unmarshal([]byte(repair.Metadata["current_runtime_measurements"]), &choices) != nil {
		return nil
	}
	if len(choices) == 0 {
		return nil
	}
	view := types.BuildAnswerSemanticViewForBusContext(ctx)
	if view == nil {
		return nil
	}
	if !schemaRejection && issues[0].Field == "native_fact_handoff.interpretation_units.native_refs" && issues[0].Code == "not_current_selected_native_row_address" {
		return prepareExplorerNativeRowRepair(patch, call.Name, repair, choices, view.RuntimeMeasurementContract)
	}
	const field = "native_fact_handoff.measurement_refs"
	reportedIndex := -1
	if patch.receipts != nil {
		var originals []json.RawMessage
		if raw := patch.handoff["runtime_measurements"]; raw != nil && json.Unmarshal(raw, &originals) != nil || len(originals) > 16 {
			return nil
		}
		for _, raw := range originals {
			var receipt types.AnswerRuntimeMeasurementReceipt
			if json.Unmarshal(raw, &receipt) != nil || receipt.EventSelection != nil {
				return nil
			}
			ref := tool.NativeFactMeasurementRef(receipt)
			patch.selectedRefs = append(patch.selectedRefs, ref)
			patch.receipts[ref] = raw
		}
	} else if schemaRejection || issues[0].Code == "unknown_current_ref" {
		path := strings.TrimPrefix(call.ParamSchemaValidationPath, "$.")
		if !schemaRejection {
			path = issues[0].Field
		}
		indexText, indexed := strings.CutPrefix(path, field+"[")
		index, err := strconv.Atoi(strings.TrimSuffix(indexText, "]"))
		if !indexed || !strings.HasSuffix(indexText, "]") || err != nil ||
			json.Unmarshal(patch.handoff["measurement_refs"], &patch.selectedRefs) != nil ||
			index < 0 || index >= len(patch.selectedRefs) || len(patch.selectedRefs) > 16 {
			return nil
		}
		reportedIndex = index
	} else if issues[0].Field != field || issues[0].Code != "select_current_refs_or_native_rows" ||
		len(patch.handoff["measurement_refs"]) != 0 {
		return nil
	}
	if len(patch.selectedRefs) > 0 {
		current := make(map[string]bool, len(choices))
		for _, choice := range choices {
			ref := tool.NativeFactMeasurementRef(choice)
			current[ref] = true
		}
		if reportedIndex >= 0 && current[patch.selectedRefs[reportedIndex]] {
			return nil
		}
		seen := make(map[string]bool, len(patch.selectedRefs))
		for i, ref := range patch.selectedRefs {
			if !current[ref] {
				patch.rejectedRefs = append(patch.rejectedRefs, i)
				continue
			}
			if seen[ref] {
				return nil
			}
			seen[ref] = true
		}
		if len(patch.rejectedRefs) == 0 {
			return nil
		}
		choices = slices.DeleteFunc(choices, func(choice types.AnswerRuntimeMeasurementReceipt) bool {
			return seen[tool.NativeFactMeasurementRef(choice)]
		})
	}
	tables := view.RuntimeMeasurementContract.Choices()
	var roster []map[string]any
	var aliases []string
	publications := map[string]int{}
	for _, choice := range choices {
		for _, table := range tables {
			if table.ObservationID != choice.ObservationID || table.View != choice.View {
				continue
			}
			alias := fmt.Sprintf("r%d", len(aliases)+1)
			aliases = append(aliases, alias)
			patch.refs[alias] = tool.NativeFactMeasurementRef(choice)
			if patch.receipts != nil {
				patch.receipts[patch.refs[alias]], _ = json.Marshal(choice)
			}
			publication, kind, _ := strings.Cut(choice.ObservationID, "#")
			if publications[publication] == 0 {
				publications[publication] = len(publications) + 1
			}
			item := map[string]any{"ref": alias, "query": publications[publication], "observation": kind, "view": choice.View, "label": table.Label, "default": table.DefaultPresentation}
			for _, note := range table.Notes {
				if strings.HasPrefix(note, "时间窗口") || strings.HasPrefix(note, "Time window") {
					item["window"] = note
					break
				}
			}
			roster = append(roster, item)
			break
		}
	}
	if len(aliases) == 0 {
		return nil
	}
	minItems, maxItems := 1, 16
	instruction := "The investigation completion was rejected because native_fact_handoff.measurement_refs is missing. Select the whole-frame anchors that support the saved findings: the target thread timeline, one summary per applicable scheduling measurement, and the business marker whose identity matches the requested frame. When a summary is available, do not select its other views as duplicates. The original interpretation keeps its detailed phase and other thread citations, so do not add their tables unless an independent principal finding depends on that table. Preserve exact subject, window and scope. Return only the short refs."
	if patch.receipts != nil {
		instruction = strings.Replace(instruction, "measurement_refs", "runtime_measurements", 1)
	}
	if len(patch.rejectedRefs) > 0 {
		minItems, maxItems = len(patch.rejectedRefs), len(patch.rejectedRefs)
		rejected := make([]string, 0, len(patch.rejectedRefs))
		for _, index := range patch.rejectedRefs {
			rejected = append(rejected, patch.selectedRefs[index])
		}
		values, _ := json.Marshal(rejected)
		instruction = "Replace only these rejected measurement references, in order: " + string(values) +
			". Keep the existing findings, exact subject and window. Select one current view per rejected reference when it supports the saved finding. If the evidence cannot be matched, leave this patch unresolved rather than selecting unrelated evidence. Return only the short refs."
	}
	if patch.receipts != nil {
		instruction += "\nCurrent request:\n" + types.StripConversationPrefix(ctx.Mutable.Objective())
	}
	param, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{"measurement_refs": map[string]any{
			"type": "array", "minItems": minItems, "maxItems": maxItems, "uniqueItems": true,
			"items": map[string]any{"type": "string", "enum": aliases},
		}},
		"required":             []string{"measurement_refs"},
		"additionalProperties": false,
	})
	patch.schema = llm.ToolSchema{Name: call.Name, Description: "Supply only the missing or rejected measurement references for the existing investigation.", Parameters: param}
	evidence, _ := json.Marshal(roster)
	patch.message = llm.Message{Role: "user", Content: instruction + "\nSaved interpretation units: " +
		string(patch.handoff["interpretation_units"]) + "\nSaved interpretation: " + string(patch.handoff["interpretation"]) + "\nCurrent typed views: " + string(evidence)}
	return patch
}

func (p *explorerMeasurementPatch) expand(raw json.RawMessage) json.RawMessage {
	if p.retainedFields {
		out, _ := json.Marshal(map[string]json.RawMessage{"repair_patch": raw})
		return out
	}
	if p.schema.Name == "trace_query" {
		return p.expandTraceScope(raw)
	}
	if p.rowRepair != nil {
		return p.rowRepair.expand(p, raw)
	}
	var response struct {
		Refs []string `json:"measurement_refs"`
	}
	if json.Unmarshal(raw, &response) != nil || len(response.Refs) == 0 || len(response.Refs) > 16 {
		return json.RawMessage(`{"measurement_refs":null}`)
	}
	refs := make([]string, 0, len(response.Refs))
	for _, alias := range response.Refs {
		ref := p.refs[alias]
		if ref == "" || slices.Contains(refs, ref) {
			return json.RawMessage(`{"measurement_refs":null}`)
		}
		refs = append(refs, ref)
	}
	if len(p.rejectedRefs) > 0 {
		if len(refs) != len(p.rejectedRefs) {
			return json.RawMessage(`{"measurement_refs":null}`)
		}
		merged := slices.Clone(p.selectedRefs)
		for i, index := range p.rejectedRefs {
			merged[index] = refs[i]
		}
		refs = merged
	}
	handoff := maps.Clone(p.handoff)
	draft := maps.Clone(p.draft)
	if p.receipts != nil {
		receipts := make([]json.RawMessage, len(refs))
		for i, ref := range refs {
			receipts[i] = p.receipts[ref]
		}
		handoff["runtime_measurements"], _ = json.Marshal(receipts)
	} else {
		handoff["measurement_refs"], _ = json.Marshal(refs)
	}
	draft["native_fact_handoff"], _ = json.Marshal(handoff)
	out, _ := json.Marshal(draft)
	return out
}

// Use the same current contract as completion and finalization. These bounded
// choices teach existing identities, not publication, population or causal
// authority. Event inventory uses another publication lane and is not offered.
func projectExplorerNativeFactHandoffSchema(ctx *types.AgentContext, schemas []llm.ToolSchema) []llm.ToolSchema {
	const field = "native_fact_handoff"
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	choices, displayChoices, required, boundPair := tool.NativeFactHandoffSchemaChoices(bus)
	compactSelection := tool.UsesCompactNativeFactHandoff(bus)
	out := append([]llm.ToolSchema(nil), schemas...)
	for i, schema := range out {
		if schema.Name != explorerCompletionToolName {
			continue
		}
		if len(choices) == 0 {
			if projected, ok := omitJSONSchemaTopLevelProperty(schema.Parameters, field); ok {
				out[i].Parameters = projected
			}
			continue
		}
		var root, properties, handoff, fields, selections, items map[string]json.RawMessage
		if json.Unmarshal(schema.Parameters, &root) != nil || json.Unmarshal(root["properties"], &properties) != nil ||
			json.Unmarshal(properties[field], &handoff) != nil || json.Unmarshal(handoff["properties"], &fields) != nil ||
			json.Unmarshal(fields["runtime_measurements"], &selections) != nil || json.Unmarshal(selections["items"], &items) != nil {
			continue
		}
		items["enum"], _ = json.Marshal(choices)
		selections["items"], _ = json.Marshal(items)
		fields["runtime_measurements"], _ = json.Marshal(selections)
		groupTeaching := projectExplorerNativeRowReferenceSchema(ctx, fields, choices)
		if len(displayChoices) == 0 {
			delete(fields, "answer_display")
		} else {
			var display map[string]json.RawMessage
			if json.Unmarshal(fields["answer_display"], &display) == nil {
				items["enum"], _ = json.Marshal(displayChoices)
				display["items"], _ = json.Marshal(items)
				display["description"], _ = json.Marshal(types.NativeAnswerDisplayTeaching)
				fields["answer_display"], _ = json.Marshal(display)
			}
		}
		// New model calls declare the lane explicitly. The wire validator keeps
		// accepting older persisted calls without a role as legacy advisory.
		var handoffRequired []string
		if json.Unmarshal(handoff["required"], &handoffRequired) != nil {
			continue
		}
		if !slices.Contains(handoffRequired, "interpretation_role") {
			handoffRequired = append(handoffRequired, "interpretation_role")
		}
		if compactSelection {
			out[i].Description = "Complete the prepared-frame investigation with one JSON object. In native_fact_handoff select current measurement_refs or native_refs, then write concise independent findings and evidence limits once. reason is one short lifecycle sentence. Use aggregate_facts only for unique required facts that are not already carried by the accepted Trace observations. Use only fields listed for this tool. Use Chinese quotation marks or escaped double quotes in text; JSON arguments cannot contain string operations. " + schema.Description
			refs := make([]string, 0, len(choices))
			for _, choice := range choices {
				refs = append(refs, tool.NativeFactMeasurementRef(choice))
			}
			fields["measurement_refs"], _ = json.Marshal(map[string]any{
				"type": "array", "minItems": 1, "maxItems": 16, "uniqueItems": true,
				"description": "Select existing measurement reference strings exactly as shown for any additional whole tables. Each native_refs row citation already selects its verified table. Supply measurement_refs when no row is cited. Do not add row indices or values to these strings.",
				"items":       map[string]any{"type": "string", "enum": refs, "x-codrax-bind-observation-view": true},
			})
			delete(fields, "runtime_measurements")
			handoffRequired = slices.DeleteFunc(handoffRequired, func(name string) bool { return name == "runtime_measurements" })
			// A handoff must select a whole table or a row in a current table.
			handoff["allOf"] = json.RawMessage(`[{"anyOf":[
				{"required":["measurement_refs"]},
				{"required":["interpretation_units"],"properties":{"interpretation_units":{"contains":{"required":["native_refs"],"properties":{"native_refs":{"minItems":1}}}}}}
			]}]`)
		}
		// Keep the general completion contract until there are current
		// measurements for the selected frame. A partial pair still needs
		// explicit side selection and the usual missing-side checks.
		rm := requestModelFromContext(ctx)
		frameHandoff := false
		if !required && ctx.Stage == types.StageExplore && ctx.ExploreDispatchKind != types.NodeValidate && !ctx.Mode.IsWrite() && frameAnalysisRequest(rm) {
			_, pair := rm.RequestedTraceFramePair()
			workbench := rm.NativeFrameSelection.HasVerifiedWorkbenchFrame()
			frameHandoff = boundPair || workbench || !pair && (compactSelection || explorerFrameBundleFollowups(ctx))
			if !pair && explorerFrameBundleFollowups(ctx) {
				fields["frame_review_groups"] = json.RawMessage(`{"type":"array","uniqueItems":true,"minItems":1,"maxItems":4,"items":{"type":"string","enum":["members","segments","families","relations"]},"description":"Only if independent findings need extra existing detail at final review, request all needed groups now: measurement rows (members), self-time endpoints (segments), span siblings (families), diagram anchors (relations). Omit otherwise. Query missing evidence before completion."}`)
			}
			if boundPair || workbench {
				handoffRequired = slices.DeleteFunc(handoffRequired, func(name string) bool { return name == "runtime_measurements" })
			}
		}
		handoff["required"], _ = json.Marshal(handoffRequired)
		if required {
			handoff["description"], _ = json.Marshal(tool.ManagedDeliveryNativeFactHandoffTeaching)
			var fieldsRequired []string
			_ = json.Unmarshal(root["required"], &fieldsRequired)
			found := false
			for _, name := range fieldsRequired {
				found = found || name == field
			}
			if !found {
				fieldsRequired = append(fieldsRequired, field)
			}
			root["required"], _ = json.Marshal(fieldsRequired)
		}
		if compactSelection {
			handoff["description"], _ = json.Marshal("Before the first completion submission, include at least one current measurement_refs string or a nonempty interpretation_units[].native_refs row citation. answer_display controls presentation only and does not select measurements. The program verifies the selected receipts. Keep independent causal interpretation and scope limits in interpretation or interpretation_units. To choose a business instance, use the separate top-level business_span_ref field.")
		}
		if frameHandoff {
			root["description"], _ = json.Marshal("Submit confidence and result_kind. For resolved independent analysis with native_fact_handoff.interpretation_units omit reason; the runtime records completion. Other submissions require reason. Use repair_patch alone for a retained draft.")
			// The report is written once, in finalization. The empty string is
			// the existing explicit no-analysis value for a tables-only handoff.
			out[i].Description = "Finish the frame investigation after checking all requested axes. Hand off current evidence and only new findings. The report is written separately. Keep required counts, derivations, members, absence and scope fields."
			fields["interpretation"] = json.RawMessage(`{"type":"string","enum":[""],"description":"Only for tables alone with native_fact_restatement. Use interpretation_units for independent analysis."}`)
			var units map[string]json.RawMessage
			_ = json.Unmarshal(fields["interpretation_units"], &units)
			units["description"], _ = json.Marshal(types.InvestigationFindingTeaching + " One inference, conflict or unresolved link per unit. State decisive quantities once. Cite exact native_refs rows or support_refs.")
			fields["interpretation_units"], _ = json.Marshal(units)
			if boundPair {
				handoff["description"], _ = json.Marshal("Both exact frame windows are selected automatically. Omit runtime_measurements. Use native_refs for row-level support. Keep target costs separate from comparable changes.")
			} else if !compactSelection {
				handoff["description"], _ = json.Marshal("Use current native_refs for decisive rows. Select other necessary tables with runtime_measurements. Keep evidence limits with the finding.")
			}
		}
		handoff["properties"], _ = json.Marshal(fields)
		properties[field], _ = json.Marshal(handoff)
		var reason map[string]json.RawMessage
		var description string
		if json.Unmarshal(properties["reason"], &reason) == nil && json.Unmarshal(reason["description"], &description) == nil {
			if required {
				reason["description"], _ = json.Marshal("Lifecycle rationale only. Keep independent analysis in native_fact_handoff.interpretation_units or its legacy interpretation, not in reason. Delivery status and links belong to the terminal component.")
			} else {
				reason["description"], _ = json.Marshal("When native_fact_handoff is selected, reason is lifecycle rationale only; put every independent conclusion, diagnosis and scope boundary in its interpretation_units or legacy interpretation. Otherwise use the following legacy reason contract: " + description)
			}
			if frameHandoff {
				reason["description"], _ = json.Marshal("Omit for resolved independent_analysis with interpretation_units. Otherwise state the blocker, gap or completion rationale. Without a native handoff include the findings and boundaries here.")
			} else if compactSelection || frameAnalysisRequest(rm) && !ctx.Mode.IsWrite() {
				reason["description"], _ = json.Marshal("With independent native_fact_handoff, use just 'Complete' (已完成) for resolved or name only the open gap. Put causes, quantities, evidence and limits in interpretation_units. Without independent analysis retain the full conclusion and caveats here.")
			}
			properties["reason"], _ = json.Marshal(reason)
		}
		root["properties"], _ = json.Marshal(properties)
		out[i].Parameters, _ = json.Marshal(root)
		if groupTeaching != "" {
			// Apply once to all narratives, including legacy reason. A row
			// reference or a display choice does not grant extra authority.
			out[i].Description += " " + investigationGroupScopeTeaching + " " + groupTeaching
		}
	}
	return out
}
