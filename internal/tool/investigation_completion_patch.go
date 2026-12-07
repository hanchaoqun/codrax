package tool

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Apply a JSON-pointer replacement only to a field the last validation named.
// The resulting full document passes through the ordinary completion gates.
func applyInvestigationCompletionPatch(ctx *types.BusContext, params json.RawMessage) (json.RawMessage, error) {
	var input map[string]json.RawMessage
	if json.Unmarshal(params, &input) != nil || input["repair_patch"] == nil {
		return params, nil
	}
	var updates map[string]json.RawMessage
	draft, fields := ctx.Mutable.InvestigationCompletionDraft()
	if len(input) != 1 || json.Unmarshal(input["repair_patch"], &updates) != nil || len(updates) == 0 || len(draft) == 0 {
		return nil, fmt.Errorf("repair_patch must be the only field and replace at least one field in the retained completion draft")
	}
	allowed := make(map[string]bool, len(fields))
	for _, field := range fields {
		allowed[field] = true
	}
	for field, value := range updates {
		if !allowed[field] {
			return nil, fmt.Errorf("repair_patch cannot edit %q; edit only %s", field, strings.Join(fields, ", "))
		}
		var err error
		draft, err = replaceCompletionField(draft, strings.Split(strings.TrimPrefix(field, "/"), "/"), value)
		if err != nil {
			return nil, fmt.Errorf("repair_patch %q: %w", field, err)
		}
	}
	return draft, nil
}

func replaceCompletionField(document json.RawMessage, path []string, value json.RawMessage) (json.RawMessage, error) {
	if len(path) == 0 {
		return value, nil
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(document, &object) == nil && object != nil {
		if len(path) == 1 && string(value) == "null" {
			delete(object, path[0])
			return json.Marshal(object)
		}
		next, err := replaceCompletionField(object[path[0]], path[1:], value)
		if err != nil {
			return nil, err
		}
		object[path[0]] = next
		return json.Marshal(object)
	}
	var array []json.RawMessage
	index, err := strconv.Atoi(path[0])
	if err != nil || json.Unmarshal(document, &array) != nil || index < 0 || index >= len(array) {
		return nil, fmt.Errorf("field's parent is unavailable")
	}
	array[index], err = replaceCompletionField(array[index], path[1:], value)
	if err != nil {
		return nil, err
	}
	return json.Marshal(array)
}

func retainCompletionRepair(ctx *types.BusContext, params json.RawMessage, repair *types.ToolRepair, fields []string) *types.ToolRepair {
	if ctx.PipelineStage != types.StageExplore || len(fields) == 0 {
		return repair
	}
	ctx.Mutable.SetInvestigationCompletionDraft(params, fields)
	if repair == nil {
		repair = &types.ToolRepair{Code: "completion_field_repair"}
	}
	repair.Hint += " Repair the retained submission with emit_investigation_complete({\"repair_patch\":{\"<field>\":<replacement>}}). " +
		"Edit only these fields: " + strings.Join(fields, ", ") + ". All other conclusions and citations are retained. For this form correction, reuse existing evidence; additional queries cannot fix these fields."
	return repair
}

func completionPatchPath(field string) string {
	return "/" + strings.NewReplacer(".", "/", "[", "/", "]", "").Replace(field)
}
