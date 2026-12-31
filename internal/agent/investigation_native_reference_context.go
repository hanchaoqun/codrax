package agent

import (
	"maps"

	"github.com/hanchaoqun/codrax/internal/types"
)

type investigationRowGroup struct {
	Role string            `json:"role"`
	By   map[string]string `json:"by"`
}

type investigationGroupOwnership struct {
	ParentGroup map[string]string       `json:"parent_group,omitempty"`
	RowGroups   []investigationRowGroup `json:"row_groups,omitempty"`
}

// A compact navigation descriptor, not a new measurement or source credential.
// The unit still carries its exact observation/query address. Full source path,
// version and producer notes remain in the native table, not inferred here.
type investigationNativeReferenceContext struct {
	RowRoles       []string                          `json:"row_roles,omitempty"`
	ReferenceIndex *int                              `json:"reference_index,omitempty"`
	Label          string                            `json:"label,omitempty"`
	Columns        []string                          `json:"columns,omitempty"`
	ColumnsInView  bool                              `json:"columns_in_referenced_view,omitempty"`
	Grouping       *types.RuntimeMeasurementGrouping `json:"grouping,omitempty"`
	Rows           [][]string                        `json:"rows,omitempty"`        // in the reference's row_indices order
	RowNotes       []string                          `json:"row_notes,omitempty"`   // aligned with rows, not display ordinals
	RowDetails     []string                          `json:"row_details,omitempty"` // optional excerpts of the shared note
	investigationGroupOwnership
	OriginalSource      string `json:"original_source,omitempty"`
	QueryWindow         string `json:"query_window,omitempty"`
	QuerySelection      string `json:"query_selection,omitempty"`
	Role                string `json:"role,omitempty"`
	RoleBasis           string `json:"role_basis,omitempty"`
	UseLimit            string `json:"use_limit,omitempty"`
	ThreadTID           int    `json:"tid,omitempty"`
	ScopeDetailsOmitted bool   `json:"scope_details_omitted,omitempty"`
	requireCitedRows    bool
	publishedInRequest  bool
	retainedRowCount    int // producer's table before projecting the cited subset
	// Optional whole producer-authored cores, never guessed from prose.
	// Kept in exactly the reference's row order, like RowDetails.
	rowDetailCores []string
	// Navigation is computed before reducing a table to its cited rows.
	// This is neither a new selector nor a membership credential.
	groupCitation string
	singleGroup   map[string]string
}

func investigationNativeTableContext(table types.RuntimeMeasurementTable) (investigationNativeReferenceContext, bool) {
	source, current := table.NativeSourceTitleBasis()
	if !current {
		return investigationNativeReferenceContext{}, false
	}
	return investigationNativeReferenceContext{
		Label: table.Label, Columns: append([]string(nil), table.Columns...), Grouping: table.Grouping,
		OriginalSource: source.OriginalSource, QueryWindow: source.QueryWindow,
		QuerySelection: source.QuerySelection, Role: source.Role, RoleBasis: source.RoleBasis,
		UseLimit: source.ReferenceLimit, ThreadTID: source.ReferenceTID,
		requireCitedRows: source.RequireCitedRows || len(table.RowNoteIndices) > 0,
	}, true
}

type investigationNativeReferenceLimit struct {
	Refs []int `json:"refs"`
	investigationNativeReferenceLimitBasis
}

type investigationNativeReferenceLimitBasis struct {
	QueryWindow    string `json:"query_window,omitempty"`
	QuerySelection string `json:"query_selection,omitempty"`
	ThreadTID      int    `json:"tid,omitempty"`
	UseLimit       string `json:"use_limit"`
}

// Share identical teaching within a unit, not source identities or data. A
// different exact query window or thread always retains its own limit. The
// reference positions resolve to the unit's original native_refs entries.
func investigationNativeReferenceLimits(in []investigationNativeReferenceContext) []investigationNativeReferenceLimit {
	var out []investigationNativeReferenceLimit
	positions := map[investigationNativeReferenceLimitBasis]int{}
	for _, context := range in {
		if context.ReferenceIndex == nil || context.UseLimit == "" {
			continue
		}
		basis := investigationNativeReferenceLimitBasis{context.QueryWindow, context.QuerySelection, context.ThreadTID, context.UseLimit}
		index, found := positions[basis]
		if !found {
			index = len(out)
			positions[basis] = index
			out = append(out, investigationNativeReferenceLimit{investigationNativeReferenceLimitBasis: basis})
		}
		out[index].Refs = append(out[index].Refs, *context.ReferenceIndex)
	}
	return out
}

func investigationNativeReferenceNavigation(in []investigationNativeReferenceContext) []investigationNativeReferenceContext {
	out := append([]investigationNativeReferenceContext(nil), in...)
	for i := range out {
		// Inline rows already include all grouping columns. Keep the producer's
		// role next to each row without charging a second copy of its cells.
		for _, g := range out[i].RowGroups {
			out[i].RowRoles = append(out[i].RowRoles, g.Role)
		}
		out[i].RowGroups = nil
		if out[i].ReferenceIndex != nil && out[i].UseLimit != "" {
			// Already delivered with the unit, not a second scope description.
			out[i].QueryWindow, out[i].QuerySelection, out[i].UseLimit, out[i].ThreadTID = "", "", "", 0
		}
	}
	return out
}

// Current accepted ownership is checked by the caller; private row/source/table
// binding is independently rechecked here. A restored JSON address, stale source
// or another unit's selector cannot mint a current scope descriptor.
func investigationNativeReferenceContexts(h *types.InvestigationNativeFactHandoff, contract *types.RuntimeMeasurementContract) map[int][]investigationNativeReferenceContext {
	if !types.InvestigationNativeRowReferencesCurrent(h, contract) {
		return nil
	}
	selected, ok := types.BindInvestigationNativeFactHandoff(h, contract)
	if !ok {
		return nil
	}
	tables := map[string]types.RuntimeMeasurementTable{}
	for _, receipt := range selected {
		tables[receipt.ObservationID+"\x00"+string(receipt.View)] = *receipt.BoundTable
	}
	out := map[int][]investigationNativeReferenceContext{}
	for i, unit := range h.InterpretationUnits {
		var contexts []investigationNativeReferenceContext
		for j, ref := range unit.NativeRefs {
			table := tables[ref.ObservationID+"\x00"+string(ref.View)]
			context, current := investigationNativeTableContext(table)
			if !current {
				return nil
			}
			index := j
			context.ReferenceIndex = &index
			context.retainedRowCount = len(table.Rows)
			// A citation can reorder or omit rows. Only its original indices
			// determine the row roles; never apply the table split to a subset.
			context.Grouping = nil
			if table.MemberSet != nil {
				context.ParentGroup = maps.Clone(table.MemberSet.ParentGroup)
			} else {
				context.singleGroup = contract.NativeGroupParent(table)
			}
			if context.requireCitedRows {
				annotations := table.RowAnnotations()
				details := table.RowDetails()
				cores := table.RowDetailCores()
				hasNote := false
				for _, pos := range ref.RowIndices {
					if pos < 0 || pos >= len(table.Rows) {
						return nil
					}
					context.Rows = append(context.Rows, table.Rows[pos])
					if grouping := table.Grouping; grouping != nil {
						role, columns := "detail", grouping.DetailBy
						if pos >= grouping.DetailRows {
							role, columns = "subtotal", grouping.SubtotalBy
						}
						group := investigationRowGroup{Role: role, By: map[string]string{}}
						for name, col := range columns {
							group.By[name] = table.Rows[pos][col]
						}
						context.RowGroups = append(context.RowGroups, group)
					}
					if len(details) != 0 {
						context.RowDetails = append(context.RowDetails, details[pos])
					}
					if len(cores) != 0 {
						context.rowDetailCores = append(context.rowDetailCores, cores[pos])
					}
					if len(annotations) != 0 {
						context.RowNotes = append(context.RowNotes, annotations[pos])
						hasNote = hasNote || annotations[pos] != ""
					}
				}
				if !hasNote {
					context.RowNotes = nil
				}
				context.groupCitation = investigationGroupCitation(table, ref.RowIndices)
			}
			contexts = append(contexts, context)
		}
		if len(contexts) > 0 {
			out[i] = contexts
		}
	}
	return out
}

// Choose a complete optional descriptor profile, never truncate a source path,
// column label or an accepted interpretation to make navigation metadata fit.
func compactInvestigationNativeReferenceContexts(in []investigationNativeReferenceContext) []investigationNativeReferenceContext {
	out := make([]investigationNativeReferenceContext, len(in))
	for i, context := range investigationNativeReferenceNavigation(in) {
		out[i] = investigationNativeReferenceContext{ReferenceIndex: context.ReferenceIndex, Label: context.Label, Columns: context.Columns, Rows: context.Rows, RowNotes: context.RowNotes, RowRoles: context.RowRoles, investigationGroupOwnership: context.investigationGroupOwnership, ScopeDetailsOmitted: true}
	}
	return out
}
