package agent

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/hanchaoqun/codrax/internal/types"
)

// This applies equally to legacy reason, structured interpretation, prose
// and diagrams. It describes a producer's rows, never a model input field.
const investigationGroupScopeTeaching = "Per source/window/view use original zero-based indices, not preview positions. Before detail_rows use detail_by; subtotals retain ONLY subtotal_by, never a dropped label. subtotal_matches links retained details by ALL subtotal keys, not addition. Keep keys even in summaries: row peaks, ranges and gaps are not global. Explain differences; don't copy rows into aggregate_facts or prose."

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

// Roles belong to selectors, not shared bodies. Keep the roster fallback
// until the complete navigation entry actually reaches the model.
type measurementGroupNavigation struct {
	roles map[investigationOfferedView]string
	reuse map[investigationOfferedView]string
}

func (g measurementGroupNavigation) suffix(t types.RuntimeMeasurementTable, shown int) string {
	k := investigationOfferedView{t.ObservationID, t.View}
	if scope := investigationGroupNavigation(t, shown, g.roles[k]); scope != "" {
		return scope + g.reuse[k]
	}
	return ""
}

func (g measurementGroupNavigation) published(t types.RuntimeMeasurementTable) {
	delete(g.reuse, investigationOfferedView{t.ObservationID, t.View})
}

// Allocate rows in the original producer order. Only after that, give
// explicitly checked groups first access to the shared navigation budget.
// A referenced preview and all its aliases stay in their original relative
// order: the first definition owns the allocation even if selected later.
func (g measurementGroupNavigation) order(tables []types.RuntimeMeasurementTable, keys []string) []int {
	selected := make(map[string]bool)
	for i, t := range tables {
		if keys[i] != "" && g.roles[investigationOfferedView{t.ObservationID, t.View}] != "" {
			selected[keys[i]] = true
		}
	}
	order := make([]int, 0, len(tables))
	for _, first := range []bool{true, false} {
		for i, key := range keys {
			if selected[key] == first {
				order = append(order, i)
			}
		}
	}
	return order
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
