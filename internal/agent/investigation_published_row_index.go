package agent

import (
	"encoding/json"
	"slices"

	"github.com/hanchaoqun/codrax/internal/types"
)

// An alternative to dropping whole units when their rows, rulers and notes
// were already supplied in this request. It is all-or-nothing: only intern
// the exact offered selectors. Do not spend any unused header space on prose.
func investigationPublishedRowIndex(h *types.InvestigationNativeFactHandoff, contexts map[int][]investigationNativeReferenceContext, facts boundedInvestigationFactSources, twins map[string]string, headerBudget, bodyBudget int) (string, string, bool) {
	var sources []string
	var units [][]any
	for i, unit := range h.InterpretationUnits {
		if !unit.Valid() || facts.wholeViewOnly(unit) || len(contexts[i]) != len(unit.NativeRefs) {
			return "", "", false
		}
		u := investigationUnitWithOfferedSelectors(unit, twins)
		refs := [][]any{}
		for j, r := range u.NativeRefs {
			c := contexts[i][j]
			if !c.requireCitedRows || c.UseLimit == "" || len(c.Rows) != len(r.RowIndices) {
				return "", "", false
			}
			index := slices.Index(sources, r.ObservationID)
			if index < 0 {
				index = len(sources)
				sources = append(sources, r.ObservationID)
			}
			ref := []any{index, r.View, r.RowIndices}
			if len(c.ParentGroup) != 0 || len(c.RowGroups) != 0 {
				ref = append(ref, c.investigationGroupOwnership)
			}
			refs = append(refs, ref)
		}
		entry := []any{i, refs, u.Text}
		if len(u.Boundaries) > 0 || len(u.SupportRefs) > 0 {
			entry = append(entry, u.Boundaries, u.SupportRefs)
		}
		units = append(units, entry)
	}
	if len(sources) == 0 {
		return "", "", false
	}
	ids, _ := json.Marshal(sources)
	lead := "## Independent Investigation Interpretation\n\nAdvisory only. [unit, refs, text, boundaries?, unverified support_refs?]. Refs [source, view, rows, group?] index supplied tables (zero-based); [] has no native address. Use each table's limits, groups and units; a difference of counts alone does not identify excluded members. Addresses do not verify claims or causes. observation_ids="
	encoded, err := json.Marshal(units)
	body := string(encoded)
	dictionary := string(ids) + "\n\n"
	// A long ID list can share the body allowance, never the reverse.
	if len(lead)+len(dictionary) <= headerBudget {
		lead += dictionary
	} else {
		body = dictionary + body
	}
	if err != nil || len(lead) > headerBudget || len(body) > bodyBudget {
		return "", "", false
	}
	return lead, body, true
}
