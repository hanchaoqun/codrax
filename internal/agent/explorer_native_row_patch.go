package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A slot names one rejected index, not an entire group of operands.
// Slots are emitted in (unit, ref, position) order by the row binder.
type explorerNativeRowSlot struct {
	unit, ref, position int
	table               string
}

type explorerNativeRowRepair struct {
	units  []types.InvestigationInterpretationUnit
	slots  []explorerNativeRowSlot
	tables map[string]types.RuntimeMeasurementTable
}

func prepareExplorerNativeRowRepair(p *explorerMeasurementPatch, name string, repair *types.ToolRepair, receipts []types.AnswerRuntimeMeasurementReceipt, contract *types.RuntimeMeasurementContract) *explorerMeasurementPatch {
	r := &explorerNativeRowRepair{tables: map[string]types.RuntimeMeasurementTable{}}
	var report types.InvestigationNativeRowRepairs
	if json.Unmarshal([]byte(repair.Metadata["native_row_repairs"]), &report) != nil ||
		json.Unmarshal([]byte(repair.Metadata["current_interpretation_units"]), &r.units) != nil {
		return nil
	}
	// Selection errors, stale sources and duplicate views need a complete
	// retry: replacing a row cannot change which tables the draft selected.
	properties := map[string]any{}
	var required []string
	var targets []map[string]any
	issues := report.IndexEdits(r.units)
	if len(issues) == 0 {
		return nil
	}
	for i, issue := range issues {
		u, j := issue.UnitIndex, issue.RefIndex
		ref := r.units[u].NativeRefs[j]
		pos, n := *issue.RowPosition, *issue.RowCount
		k := slices.IndexFunc(receipts, func(x types.AnswerRuntimeMeasurementReceipt) bool {
			return x.ObservationID == ref.ObservationID && x.View == ref.View
		})
		if k < 0 {
			return nil
		}
		id := fmt.Sprintf("r%d", k+1)
		if _, found := r.tables[id]; !found {
			receipt := receipts[k]
			if !types.BindRuntimeMeasurementReceipt(&receipt, contract) || !receipt.IsBound() {
				return nil
			}
			if _, current := receipt.BoundTable.NativeSourceTitleBasis(); !current {
				return nil
			}
			r.tables[id] = *receipt.BoundTable
		}
		if len(r.tables[id].Rows) != n {
			return nil
		}
		r.slots = append(r.slots, explorerNativeRowSlot{u, j, pos, id})
		key := fmt.Sprintf("s%d", i+1)
		required = append(required, key)
		properties[key] = map[string]any{"oneOf": []any{
			map[string]any{"type": "object", "properties": map[string]any{"ref": map[string]any{"const": id}, "row": map[string]any{"type": "integer", "minimum": 0, "maximum": n - 1}}, "required": []string{"ref", "row"}, "additionalProperties": false},
			map[string]any{"type": "object", "properties": map[string]any{"ref": map[string]any{"const": "no_match"}}, "required": []string{"ref"}, "additionalProperties": false},
		}}
		targets = append(targets, map[string]any{"slot": key, "ref": id, "unit": u, "observation_id": ref.ObservationID, "view": ref.View, "row_count": n, "row_indices": ref.RowIndices, "replace_position": pos})
	}
	params, _ := json.Marshal(map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false})
	invalid, _ := json.Marshal(targets)
	p.rowRepair = r
	p.keepHistory = true
	p.schema = llm.ToolSchema{Name: name, Description: "Replace only rejected indices in their original tables.", Parameters: params}
	p.message = llm.Message{Role: "user", Content: "For each slot replace only the zero-based position named in row_indices. Use the original table and a distinct row supporting that finding, not a related event or a different view. Use no_match if unsupported. Other indices and findings stay unchanged.\n" + string(invalid)}
	return p
}

func (r *explorerNativeRowRepair) expand(p *explorerMeasurementPatch, raw json.RawMessage) json.RawMessage {
	var values map[string]struct {
		Ref string `json:"ref"`
		Row *int   `json:"row"`
	}
	if json.Unmarshal(raw, &values) != nil || len(values) != len(r.slots) {
		return raw
	}
	// Multiple model calls can propose edits to the same rejected draft.
	// Each proposal gets a deep copy, including its operand and boundary arrays.
	units := (&types.InvestigationNativeFactHandoff{InterpretationUnits: r.units}).Clone().InterpretationUnits
	for i := len(r.slots) - 1; i >= 0; i-- {
		slot := r.slots[i]
		edit := values[fmt.Sprintf("s%d", i+1)]
		unit := &units[slot.unit]
		ref := &unit.NativeRefs[slot.ref]
		if edit.Ref == "no_match" && edit.Row == nil {
			ref.RowIndices = slices.Delete(ref.RowIndices, slot.position, slot.position+1)
			if len(ref.RowIndices) == 0 {
				unit.NativeRefs = slices.Delete(unit.NativeRefs, slot.ref, slot.ref+1)
			}
			const limit = "One requested evidence row had no verified current match."
			if !slices.Contains(unit.Boundaries, limit) {
				unit.Boundaries = append(unit.Boundaries, limit)
			}
			continue
		}
		if edit.Ref != slot.table || edit.Row == nil || *edit.Row < 0 || *edit.Row >= len(r.tables[slot.table].Rows) {
			return raw
		}
		ref.RowIndices[slot.position] = *edit.Row
	}
	handoff := maps.Clone(p.handoff)
	draft := maps.Clone(p.draft)
	handoff["interpretation_units"], _ = json.Marshal(units)
	draft["native_fact_handoff"], _ = json.Marshal(handoff)
	out, _ := json.Marshal(draft)
	return out
}
