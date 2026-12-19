package agent

import (
	"encoding/json"
	"fmt"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Display navigation only: row IDs are local to the shared preview, never
// query member IDs or population counts. Do not spend bytes reserved for rows.
func resourceSubtypeIndex(rows []types.TraceEventSearchInventoryRow, remaining int) string {
	if remaining <= 0 {
		return ""
	}
	index := make(map[string][]string)
	for n, row := range rows {
		if key := resourceSubtypeStatus(row.Semantics); key != "" {
			index[key] = append(index[key], fmt.Sprintf("row-%d", n+1))
		}
	}
	if len(index) == 0 {
		return ""
	}
	data, _ := json.Marshal(index)
	note := "- Resource subtype field states by display ID only (not counts or missingness causes): " + string(data) + "\n"
	if len(note) > min(remaining, 512) {
		return ""
	}
	return note
}

func resourceSubtypeStatus(s *types.TraceEventSemantics) string {
	if s == nil || traceEventSemanticKnownText(s, "resource.operation") == "" || !types.ValidateTraceEventSemantics(s) {
		return ""
	}
	var id, name types.TraceEventSemanticField
	for _, field := range s.Fields {
		switch field.Key {
		case "resource.sub_type_id":
			id = field
		case "resource.sub_type_name":
			name = field
		}
	}
	// A NULL reference is not an unresolved integer. A known empty TEXT is
	// not a NULL, unpublished field, invalid value or clipped name.
	if name.Status == "unavailable" && name.IssueReason == "not_published" {
		if id.Status == "unavailable" && id.IssueReason == "source_null" {
			return "id_null_name_unpublished"
		}
		if id.Status == "known" {
			return "id_present_name_unpublished"
		}
	}
	if id.Status == "known" {
		if name.Status == "unavailable" && name.IssueReason == "source_null" {
			return "id_present_name_null"
		}
		if name.Status == "known" {
			if *name.Value == "" {
				return "id_present_name_empty"
			}
			return "id_present_name_text"
		}
	}
	return ""
}
