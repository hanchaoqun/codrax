package agent

import (
	"encoding/json"

	"github.com/hanchaoqun/codrax/internal/types"
)

type explorerNativeRowNoteOffer struct {
	branch      int
	scope       investigationNativeReferenceContext
	annotations []string
	labels      []string
}

type explorerNativeRowDescription struct {
	investigationNativeReferenceContext
	Notes  map[int]string `json:"row_notes_by_zero_based_index,omitempty"`
	Labels []string       `json:"row_labels_zero_based,omitempty"`
}

// Reuse the completion roster, rather than inventing a second source catalog.
// Each whole branch identifies one exact pair and its original row range. This
// schema-only bound does not reserve or expand any prompt-publication budget.
func projectExplorerNativeRowReferenceSchema(ctx *types.AgentContext, fields map[string]json.RawMessage, choices []types.AnswerRuntimeMeasurementReceipt) {
	var units, item, properties, refs, refItem map[string]json.RawMessage
	if json.Unmarshal(fields["interpretation_units"], &units) != nil || json.Unmarshal(units["items"], &item) != nil || json.Unmarshal(item["properties"], &properties) != nil || json.Unmarshal(properties["native_refs"], &refs) != nil || json.Unmarshal(refs["items"], &refItem) != nil {
		return
	}
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	encode := func(branches []map[string]any) json.RawMessage {
		refItem["oneOf"], _ = json.Marshal(branches)
		raw, _ := json.Marshal(refItem)
		return raw
	}
	var branches []map[string]any
	var offers []explorerNativeRowNoteOffer
	var encoded json.RawMessage
	if view != nil {
		for _, receipt := range choices {
			if !types.BindRuntimeMeasurementReceipt(&receipt, view.RuntimeMeasurementContract) || !receipt.IsBound() || len(receipt.BoundTable.Rows) == 0 {
				continue
			}
			context, current := investigationNativeTableContext(*receipt.BoundTable)
			if !current {
				continue
			}
			description, _ := json.Marshal(context)
			branch := map[string]any{
				"description": string(description),
				"properties": map[string]any{
					"observation_id": map[string]any{"enum": []string{receipt.ObservationID}},
					"view":           map[string]any{"enum": []types.RuntimeMeasurementView{receipt.View}},
					"row_indices":    map[string]any{"items": map[string]any{"maximum": len(receipt.BoundTable.Rows) - 1}},
				},
			}
			// Share the base shape; reserve the complete serialized item schema,
			// including its type/required/range declarations and separators.
			next := append(branches, branch)
			candidate := encode(next)
			if len(candidate) > nativePresentationNavigationByteLimit {
				continue
			}
			table := receipt.BoundTable
			if notes := table.RowAnnotations(); len(notes) > 0 || len(table.RowLabels) > 0 {
				offers = append(offers, explorerNativeRowNoteOffer{len(branches), context, notes, table.RowLabels})
			}
			branches = next
			encoded = candidate
		}
	}
	// Only spare bytes can buy a whole table's navigation. Never displace a
	// later address, move a surviving note into a gap or add a model field.
	for _, offer := range offers {
		try := func(description explorerNativeRowDescription) bool {
			raw, _ := json.Marshal(description)
			branch := branches[offer.branch]
			base := branch["description"]
			branch["description"] = string(raw)
			candidate := encode(branches)
			if len(candidate) > nativePresentationNavigationByteLimit {
				branch["description"] = base
				return false
			}
			encoded = candidate
			return true
		}
		notes := make(map[int]string)
		for row, note := range offer.annotations {
			if note != "" {
				notes[row] = note
			}
		}
		if len(notes) > 0 && try(explorerNativeRowDescription{investigationNativeReferenceContext: offer.scope, Notes: notes}) {
			continue
		}
		if len(offer.labels) > 0 {
			try(explorerNativeRowDescription{investigationNativeReferenceContext: offer.scope, Labels: offer.labels})
		}
	}
	if len(branches) == 0 {
		delete(properties, "native_refs")
	} else {
		refs["items"] = encoded
		properties["native_refs"], _ = json.Marshal(refs)
	}
	item["properties"], _ = json.Marshal(properties)
	units["items"], _ = json.Marshal(item)
	fields["interpretation_units"], _ = json.Marshal(units)
}
