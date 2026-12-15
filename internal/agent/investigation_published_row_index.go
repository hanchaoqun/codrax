package agent

import (
	"encoding/json"
	"slices"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Keys refer to offered selectors in one dispatch, not every witnessing
// call. Presence means selected; true requires the exact bound table, all
// retained rows and all notes to have been supplied in this same request.
type investigationOfferedView struct {
	observation string
	view        types.RuntimeMeasurementView
}

type investigationViewPublications map[investigationOfferedView]bool

// An alternative to dropping whole units when their rows, rulers and notes
// were already supplied in this request. It is all-or-nothing: only intern
// the exact offered selectors. Do not spend any unused header space on prose.
func investigationPublishedRowIndex(h *types.InvestigationNativeFactHandoff, contexts map[int][]investigationNativeReferenceContext, facts boundedInvestigationFactSources, twins map[string]string, published investigationViewPublications, headerBudget, bodyBudget int) (string, string, bool) {
	var sources []string
	var units [][]any
	var addresses [][][]any
	var offered []types.InvestigationInterpretationUnit
	for i, unit := range h.InterpretationUnits {
		if !unit.Valid() || facts.wholeViewOnly(unit) || len(contexts[i]) != len(unit.NativeRefs) {
			return "", "", false
		}
		u := investigationUnitWithOfferedSelectors(unit, twins)
		refs := [][]any{}
		for j, r := range u.NativeRefs {
			c := contexts[i][j]
			if !published[investigationOfferedView{r.ObservationID, r.View}] ||
				!c.requireCitedRows || c.UseLimit == "" || len(c.Rows) != len(r.RowIndices) {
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
		units = append(units, investigationIndexedUnit(i, refs, u))
		addresses = append(addresses, refs)
		offered = append(offered, u)
	}
	if len(sources) == 0 {
		return "", "", false
	}
	ids, _ := json.Marshal(sources)
	const inline = "[unit, refs, text, boundaries?, unverified support_refs?]. Refs"
	if header, body, ok := investigationInlineIndex(inline, ids, units, headerBudget, bodyBudget); ok {
		return header, body, true
	}

	// Keep the same validated coordinates, including group ownership. If
	// inline references do not fit, transpose only the navigation into
	// the header. Both arrays are total and aligned by original ordinal.
	if header, body, ok := investigationColumnarIndex(offered, ids, addresses, headerBudget, bodyBudget); ok {
		return header, body, true
	}
	return investigationSharedAddressIndex(offered, ids, addresses, headerBudget, bodyBudget)
}

func investigationInlineIndex(schema string, ids []byte, entries any, headerBudget, bodyBudget int) (string, string, bool) {
	header := "## Independent Investigation Interpretation\n\nAdvisory only. " + schema + " [source, view, rows, group?] index supplied tables (zero-based); [] has no native address. Use each table's limits, groups and units; a difference of counts alone does not identify excluded members. Addresses do not verify claims or causes. observation_ids="
	encoded, err := json.Marshal(entries)
	body := string(encoded)
	dictionary := string(ids) + "\n\n"
	// A long ID list can share the body allowance, never the reverse.
	if len(header)+len(dictionary) <= headerBudget {
		header += dictionary
	} else {
		body = dictionary + body
	}
	if err != nil || len(header) > headerBudget || len(body) > bodyBudget {
		return "", "", false
	}
	return header, body, true
}

func investigationIndexedUnit(i int, refs any, u types.InvestigationInterpretationUnit) []any {
	entry := []any{i, refs, u.Text}
	if len(u.Boundaries) > 0 || len(u.SupportRefs) > 0 {
		entry = append(entry, u.Boundaries, u.SupportRefs)
	}
	return entry
}

// Several findings may cite the same operands in different orders. Intern
// only the complete, already validated address (including row order and
// group ownership) within this request. Never share text or support refs.
func investigationSharedAddressIndex(units []types.InvestigationInterpretationUnit, ids []byte, addresses [][][]any, headerBudget, bodyBudget int) (string, string, bool) {
	if len(units) < 2 || len(units) != len(addresses) {
		return "", "", false
	}
	var refs []json.RawMessage
	seen := make(map[string]int)
	entries := make([][]any, len(units))
	repeated := false
	for i, unit := range units {
		indices := make([]int, len(addresses[i]))
		for j, address := range addresses[i] {
			key, err := json.Marshal(address)
			if err != nil {
				return "", "", false
			}
			index, found := seen[string(key)]
			if !found {
				index = len(refs)
				refs = append(refs, key)
				seen[string(key)] = index
			} else {
				repeated = true
			}
			indices[j] = index
		}
		entries[i] = investigationIndexedUnit(i, indices, unit)
	}
	if !repeated {
		return "", "", false
	}
	const shared = "units: [unit, zero-based indices into refs, text, boundaries?, unverified support_refs?]. refs:"
	return investigationInlineIndex(shared, ids, map[string]any{"refs": refs, "units": entries}, headerBudget, bodyBudget)
}

func investigationColumnarIndex(units []types.InvestigationInterpretationUnit, ids []byte, addresses [][][]any, headerBudget, bodyBudget int) (string, string, bool) {
	refs, err := json.Marshal(addresses)
	header := "## Independent Investigation Interpretation\n\nAdvisory [text, unverified support_refs, boundaries?] in unit_refs order. [source,view,rows,group?] zero-based; [] unaddressed. Table limits apply. No proof of claims or causes.\nobservation_ids=" + string(ids) + "\nunit_refs=" + string(refs) + "\n\n"
	if err != nil || len(header) > headerBudget || len(addresses) != len(units) {
		return "", "", false
	}
	content := make([][]any, len(units))
	for i, u := range units {
		content[i] = []any{u.Text, u.SupportRefs}
		if len(u.Boundaries) > 0 {
			content[i] = append(content[i], u.Boundaries)
		}
	}
	body, err := json.Marshal(content)
	if err != nil || len(body) > bodyBudget {
		return "", "", false
	}
	return header, string(body), true
}
