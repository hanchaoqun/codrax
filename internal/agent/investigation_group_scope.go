package agent

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/hanchaoqun/codrax/internal/types"
)

// This applies equally to legacy reason, structured interpretation, prose
// and diagrams. It describes a producer's rows, never a model input field.
const investigationGroupScopeTeaching = "Indices describe the original retained table, not preview positions. Within one source/window/view, zero-based rows before detail_rows are details; later rows are overlapping subtotals. detail_by/subtotal_by name the grouping columns. subtotal_matches maps a subtotal to retained details matching ALL its keys, not a sum. Explain the exact row and its coverage; don't duplicate a selected table in aggregate_facts or prose."

// Derive navigation only from a current, whole producer table. The keys
// surviving a roll-up are producer coordinates, not subtotal captions or
// translated operation names. A preview omission cannot mean a zero.
func investigationSubtotalMatches(t types.RuntimeMeasurementTable, shown int) map[int][]int {
	g := t.Grouping
	if g == nil || len(g.SubtotalBy) == 0 || shown != len(t.Rows) || shown > 128 || !t.IsValid() {
		return nil
	}
	if _, current := t.NativeSourceTitleBasis(); !current {
		return nil
	}
	out := make(map[int][]int)
	for i := g.DetailRows; i < len(t.Rows); i++ {
	details:
		for j := 0; j < g.DetailRows; j++ {
			for _, col := range g.SubtotalBy {
				if t.Rows[i][col] == "" || t.Rows[i][col] != t.Rows[j][col] {
					continue details
				}
			}
			out[i] = append(out[i], j)
		}
	}
	return out
}

func investigationGroupNavigation(t types.RuntimeMeasurementTable, shown int, role string) string {
	if t.Grouping == nil || !t.IsValid() {
		return ""
	}
	if _, current := t.NativeSourceTitleBasis(); !current {
		return ""
	}
	span := func(start, end int) string {
		switch end - start {
		case 0:
			return "none"
		case 1:
			return strconv.Itoa(start)
		default:
			return fmt.Sprintf("%d..%d", start, end-1)
		}
	}
	n := t.Grouping.DetailRows
	text := "; detail_indices=" + span(0, n) + "; subtotal_indices=" + span(n, len(t.Rows))
	if matches := investigationSubtotalMatches(t, shown); len(matches) > 0 {
		b, _ := json.Marshal(matches)
		text += "; subtotal_matches=" + string(b)
	}
	if role != "" {
		text += "; checked_as=" + role
	}
	return text
}

func explorerGroupLegend(rows []explorerNativeRowChoice, visible []int, remaining int) string {
	var text string
	for i, row := range rows {
		if row.scope.Grouping == nil {
			continue
		}
		t := row.table
		if matches := investigationSubtotalMatches(*t, visible[i]); len(matches) > 0 {
			b, _ := json.Marshal(matches)
			entry := fmt.Sprintf(" observation_id=%q view=%q subtotal_matches=%s.", t.ObservationID, t.View, b)
			quoted, _ := json.Marshal(entry)
			if len(quoted) <= remaining {
				text += entry
				remaining -= len(quoted)
			}
		}
	}
	return text
}
