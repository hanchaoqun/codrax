package agent

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

type explorerNativeRowChoice struct {
	table       *types.RuntimeMeasurementTable
	scope       investigationNativeReferenceContext
	columnScope string
}

type explorerNativeRowNotes struct {
	Notes  map[int]string `json:"row_notes_by_zero_based_index,omitempty"`
	Labels []string       `json:"row_labels_zero_based,omitempty"`
}

func (row explorerNativeRowChoice) description(extra explorerNativeRowNotes) string {
	if row.columnScope == "" {
		raw, _ := json.Marshal(struct {
			investigationNativeReferenceContext
			explorerNativeRowNotes
		}{row.scope, extra})
		return string(raw)
	}
	var parent map[string]string
	if row.table.MemberSet != nil {
		parent = row.table.MemberSet.ParentGroup
	}
	raw, _ := json.Marshal(struct {
		Label       string            `json:"label"`
		ColumnScope string            `json:"column_scope"`
		Parent      map[string]string `json:"parent_group,omitempty"`
		explorerNativeRowNotes
	}{row.scope.Label, row.columnScope, parent, extra})
	return string(raw)
}

// Share only the description of a ruler, never the selectable pair, label,
// parent group or row bounds. The key includes every other field, including
// the source, window, selection, role, thread and limits, not just columns.
func explorerSharedRowScopes(rows []explorerNativeRowChoice) ([]explorerNativeRowChoice, string) {
	keys := make([]string, len(rows))
	counts := make(map[string]int)
	for i, row := range rows {
		raw, _ := json.Marshal(row.scope)
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			return nil, ""
		}
		delete(fields, "label")
		key, _ := json.Marshal(fields)
		keys[i] = string(key)
		counts[keys[i]]++
	}
	shared := slices.Clone(rows)
	scopes := make(map[string]json.RawMessage)
	ids := make(map[string]string)
	for i, key := range keys {
		if counts[key] == 1 {
			continue
		}
		if ids[key] == "" {
			ids[key] = "s" + strconv.Itoa(len(ids))
			scopes[ids[key]] = json.RawMessage(key)
		}
		shared[i].columnScope = ids[key]
	}
	if len(scopes) == 0 {
		return nil, ""
	}
	raw, _ := json.Marshal(scopes)
	return shared, "column_scope keys describe columns and limits only; use each branch's own observation_id, view and row_indices. " + string(raw)
}

// Reuse the completion roster, rather than inventing a second source catalog.
// Each whole branch identifies one exact pair and its original row range. This
// schema-only bound does not reserve or expand any prompt-publication budget.
func projectExplorerNativeRowReferenceSchema(ctx *types.AgentContext, fields map[string]json.RawMessage, choices []types.AnswerRuntimeMeasurementReceipt) string {
	var units, item, properties, refs, refItem map[string]json.RawMessage
	if json.Unmarshal(fields["interpretation_units"], &units) != nil || json.Unmarshal(units["items"], &item) != nil || json.Unmarshal(item["properties"], &properties) != nil || json.Unmarshal(properties["native_refs"], &refs) != nil || json.Unmarshal(refs["items"], &refItem) != nil {
		return ""
	}
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	var rows []explorerNativeRowChoice
	var groupTeaching string
	if view != nil {
		for _, receipt := range choices {
			if !types.BindRuntimeMeasurementReceipt(&receipt, view.RuntimeMeasurementContract) || !receipt.IsBound() || len(receipt.BoundTable.Rows) == 0 {
				continue
			}
			if context, current := investigationNativeTableContext(*receipt.BoundTable); current {
				context.singleGroup = view.RuntimeMeasurementContract.NativeGroupParent(*receipt.BoundTable)
				rows = append(rows, explorerNativeRowChoice{table: receipt.BoundTable, scope: context})
				if context.Grouping != nil && groupTeaching == "" {
					groupTeaching = receipt.BoundTable.GroupInterpretationTeaching()
				}
			}
		}
	}
	encoded := explorerNativeRowItemsWithScope(refItem, rows, nativePresentationNavigationByteLimit, &groupTeaching)
	if len(encoded) == 0 {
		delete(properties, "native_refs")
	} else {
		refs["items"] = encoded
		properties["native_refs"], _ = json.Marshal(refs)
	}
	item["properties"], _ = json.Marshal(properties)
	units["items"], _ = json.Marshal(item)
	fields["interpretation_units"], _ = json.Marshal(units)
	return groupTeaching
}

func explorerNativeRowItems(base map[string]json.RawMessage, rows []explorerNativeRowChoice, limit int) json.RawMessage {
	return explorerNativeRowItemsWithScope(base, rows, limit, nil)
}

func explorerNativeRowItemsWithScope(base map[string]json.RawMessage, rows []explorerNativeRowChoice, limit int, teaching *string) json.RawMessage {
	branch := func(row explorerNativeRowChoice) map[string]any {
		return map[string]any{
			"description": row.description(explorerNativeRowNotes{}),
			"properties": map[string]any{
				"observation_id": map[string]any{"enum": []string{row.table.ObservationID}},
				"view":           map[string]any{"enum": []types.RuntimeMeasurementView{row.table.View}},
				"row_indices":    map[string]any{"items": map[string]any{"maximum": len(row.table.Rows) - 1}},
			},
		}
	}
	encode := func(branches []map[string]any) json.RawMessage {
		base["oneOf"], _ = json.Marshal(branches)
		raw, _ := json.Marshal(base)
		return raw
	}
	var branches []map[string]any
	var retained []explorerNativeRowChoice
	var encoded json.RawMessage
	for _, row := range rows {
		next := append(branches, branch(row))
		if candidate := encode(next); len(candidate) <= limit {
			retained = append(retained, row)
			branches, encoded = next, candidate
		}
	}
	// Keep ordinary schemas byte-for-byte. Replace a partial roster only
	// with a complete one, and charge the entire legend to the same budget.
	if len(retained) < len(rows) && base["description"] == nil {
		if shared, legend := explorerSharedRowScopes(rows); legend != "" {
			all := make([]map[string]any, len(shared))
			for i, row := range shared {
				all[i] = branch(row)
			}
			base["description"], _ = json.Marshal(legend)
			if compact := encode(all); len(compact) <= limit {
				retained, branches, encoded = shared, all, compact
			} else {
				delete(base, "description")
			}
		}
	}
	// Group coordinates are navigation, not authority. If they crowd out
	// any branch, fall back to the original address-first projection.
	if len(retained) < len(rows) {
		for _, row := range rows {
			if row.scope.Grouping != nil {
				plain := slices.Clone(rows)
				for i := range plain {
					plain[i].scope.Grouping = nil
				}
				return explorerNativeRowItems(base, plain, limit)
			}
		}
	}
	// Only spare bytes can buy a whole table's navigation. Never displace a
	// later address, move a surviving note into a gap or add a model field.
	visible := make([]int, len(retained))
	for i, row := range retained {
		try := func(extra explorerNativeRowNotes) bool {
			old := branches[i]["description"]
			branches[i]["description"] = row.description(extra)
			candidate := encode(branches)
			if len(candidate) > limit {
				branches[i]["description"] = old
				return false
			}
			encoded = candidate
			return true
		}
		notes := make(map[int]string)
		for index, note := range row.table.RowAnnotations() {
			if note != "" {
				notes[index] = note
			}
		}
		if len(notes) > 0 && try(explorerNativeRowNotes{Notes: notes}) {
			visible[i] = len(notes)
			continue
		}
		if len(row.table.RowLabels) > 0 && try(explorerNativeRowNotes{Labels: row.table.RowLabels}) && !slices.Contains(row.table.RowLabels, "") {
			visible[i] = len(row.table.RowLabels)
		}
	}
	// The exact per-row schema is an existing wire contract. Spend only
	// bytes left over after its final notes on an optional teaching legend.
	if teaching != nil && *teaching != "" {
		if legend := explorerGroupLegend(retained, visible, limit-len(encoded)); legend != "" {
			*teaching += legend
			quoted, _ := json.Marshal(legend)
			limit -= len(quoted)
		}
	}
	// Keep the ranges attached to their own selector. An unlabelled table
	// still has addressable rows; neither query limits nor annotation counts
	// describe that range. Drop the entire suggestion before any evidence.
	for i, row := range retained {
		hint := explorerRowPartitionHint(len(row.table.Rows))
		if hint == "" || len(hint) > limit-len(encoded) {
			continue
		}
		indices := branches[i]["properties"].(map[string]any)["row_indices"].(map[string]any)
		indices["description"] = hint
		if candidate := encode(branches); len(candidate) <= limit {
			encoded = candidate
		} else {
			delete(indices, "description")
		}
	}
	return encoded
}

func explorerRowPartitionHint(n int) string {
	const width = types.MaxInvestigationNativeRowIndices
	if n <= width || n > width*types.MaxInvestigationInterpretationUnits {
		return ""
	}
	indices := make([]int, n)
	for i := range indices {
		indices[i] = i
	}
	var parts []string
	for rows := range slices.Chunk(indices, width) {
		list, _ := json.Marshal(rows)
		parts = append(parts, string(list))
	}
	return "Cite only checked rows. For independent findings covering all retained rows, put each row_indices list in a separate interpretation_units entry: " + strings.Join(parts, "; ")
}
