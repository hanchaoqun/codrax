package tool

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

const missingMemberAppendPath = "/aggregate_facts/-"

// A downgrade retains a complete draft with one append capability. Expose
// exactly the same path in the next request; a complete resubmission
// (including a native roster or absence) stays available independently.
const MemberAppendTeaching = "To keep the saved findings, call emit_investigation_complete with repair_patch alone. Its only key is " + missingMemberAppendPath + ". The value is one member_set object with label and the complete verified members array, not an array of facts. The saved draft is rechecked. Otherwise submit a full replacement, including an absence justification if needed."

func MemberAppendSlot(m *types.MutableState) string {
	if m == nil {
		return ""
	}
	draft, fields := m.InvestigationCompletionDraft()
	if len(draft) > 0 && len(fields) == 1 && fields[0] == missingMemberAppendPath {
		return fields[0]
	}
	return ""
}

// Unmarshalling a null unit into a value struct yields the same zero
// value as {}. Never offer a leaf edit unless the containing object is
// present in the retained JSON, and every other obligation is intact.
func (e managedDeliveryNativeHandoffError) findingEdits(params json.RawMessage) ([]string, bool) {
	hasText := false
	for _, v := range e.violations {
		if v.Code == "invalid_unit_shape" && strings.HasSuffix(v.Field, ".text") {
			hasText = true
			break
		}
	}
	if !hasText {
		return nil, false
	}
	var input struct {
		Handoff struct {
			Units []*types.InvestigationInterpretationUnit `json:"interpretation_units"`
		} `json:"native_fact_handoff"`
	}
	if len(e.rows.Entries) != 0 || json.Unmarshal(params, &input) != nil || len(input.Handoff.Units) > types.MaxInvestigationInterpretationUnits {
		return nil, true
	}
	var fields []string
	for i, u := range input.Handoff.Units {
		if u == nil {
			return nil, true
		}
		if u.MissingTextOnly() {
			k := len(fields)
			field := fmt.Sprintf("native_fact_handoff.interpretation_units[%d].text", i)
			if k >= len(e.violations) || e.violations[k].Field != field {
				return nil, true
			}
			fields = append(fields, completionPatchPath(field))
		}
	}
	if len(fields) != len(e.violations) {
		return nil, true
	}
	return fields, true
}

// A second, independent member obligation must not force a rewrite of
// already valid findings. Offer one append slot on an existing native
// array only. A full submission (including absence or a native roster)
// remains available and every repair faces the original gates again.
func retainMissingMemberDraft(ctx *types.BusContext, params json.RawMessage, h *types.InvestigationNativeFactHandoff) string {
	if h == nil || len(h.InterpretationUnits) == 0 || ctx.PipelineStage != types.StageExplore || ctx.Mode.IsWrite() {
		return ""
	}
	var input struct {
		Facts []json.RawMessage `json:"aggregate_facts"`
	}
	if json.Unmarshal(params, &input) != nil || input.Facts == nil || len(input.Facts) >= types.MaxAnswerAggregateFacts {
		return ""
	}
	ctx.Mutable.SetInvestigationCompletionDraft(params, []string{missingMemberAppendPath})
	return " " + MemberAppendTeaching
}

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
		if field == missingMemberAppendPath {
			var entry struct{ Kind string }
			if json.Unmarshal(value, &entry) != nil || entry.Kind != string(types.AnswerAggregateMemberSet) {
				return nil, fmt.Errorf("repair_patch %q: expected one member_set object", field)
			}
		}
		// JSON null decodes to zero in a fresh []int. It is not row zero.
		if strings.HasPrefix(field, "/native_fact_handoff/interpretation_units/") && strings.Contains(field, "/row_indices/") && string(value) == "null" {
			return nil, fmt.Errorf("repair_patch %q: expected a zero-based integer row index", field)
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
	if len(path) == 1 && path[0] == "-" && json.Unmarshal(document, &array) == nil && array != nil {
		return json.Marshal(append(array, value))
	}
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

// Only an unchanged native array has the same addresses as the validator.
// Compaction and legacy string-encoded arrays keep the full correction path.
func retainFrameAggregateRepair(ctx *types.BusContext, params json.RawMessage, rows []int, facts []types.AnswerAggregateFact, repair *types.ToolRepair) *types.ToolRepair {
	if len(rows) == 0 || ctx == nil || ctx.PipelineStage != types.StageExplore || ctx.AnalysisIR == nil || ctx.Mode.IsWrite() {
		return repair
	}
	rm := &ctx.AnalysisIR.RequestModel
	if _, paired := rm.RequestedTraceFramePair(); !paired && !types.FrameCausalityQualifierApplicable(rm) && !rm.NativeFrameSelection.HasVerifiedWorkbenchFrame() {
		return repair
	}
	var draft struct {
		Facts []json.RawMessage `json:"aggregate_facts"`
	}
	if json.Unmarshal(params, &draft) != nil || len(draft.Facts) > types.MaxAnswerAggregateFacts || facts != nil && len(draft.Facts) != len(facts) {
		return repair
	}
	rejected := make(map[string]json.RawMessage, len(rows))
	var paths []string
	verifyMembers := false
	for _, i := range rows {
		if i >= len(draft.Facts) {
			return repair
		}
		path := "/aggregate_facts/" + strconv.Itoa(i)
		// A comparison tuple cannot be a grouped count. Keep its operands,
		// dimensions and source bindings immutable during the type correction.
		if facts != nil && facts[i].Kind == types.AnswerAggregateGroupedCount && strings.Contains(facts[i].Value, "/") {
			path += "/kind"
		} else if facts != nil && facts[i].Kind == types.AnswerAggregateMemberSet {
			verifyMembers = true
		}
		paths = append(paths, path)
		rejected[path] = draft.Facts[i]
	}
	values, _ := json.Marshal(rejected)
	if repair == nil {
		repair = &types.ToolRepair{Code: "frame_aggregate_repair"}
	}
	if repair.Metadata == nil {
		repair.Metadata = make(map[string]string)
	}
	repair.Metadata["rejected_rows"] = string(values)
	if verifyMembers {
		repair.Metadata["verify_members"] = "true"
	}
	return retainCompletionRepair(ctx, params, repair, paths)
}
