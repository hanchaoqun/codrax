package agent

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// This applies equally to legacy reason, structured interpretation, prose
// and diagrams. It describes a producer's rows, never a model input field.
const investigationGroupScopeTeaching = "Per finding cite every compared row (source/window/view; zero-based originals, not preview). A group summary covers only its group. Before detail_rows use detail_by; cite subtotals separately (ONLY subtotal_by). subtotal_matches joins on ALL subtotal keys, not addition. Peaks, ranges and gaps stay local. IO depth counts requests at an instant, not union time. Explain differences; don't copy rows into aggregate_facts or prose."

// Count distinct producer row addresses within this reference only.
// A subtotal neither supplies its operands nor follows from their presence.
func investigationGroupCitation(t types.RuntimeMeasurementTable, indices []int) string {
	g := t.Grouping
	if g == nil || len(indices) == 0 || !t.IsValid() {
		return ""
	}
	seen := make(map[int]bool)
	details := 0
	for _, i := range indices {
		if i < 0 || i >= len(t.Rows) {
			return ""
		}
		if !seen[i] && i < g.DetailRows {
			details++
		}
		seen[i] = true
	}
	line := fmt.Sprintf("detail=%d/%d", details, g.DetailRows)
	if n := len(t.Rows) - g.DetailRows; n > 0 {
		line += fmt.Sprintf(" subtotal=%d/%d", len(seen)-details, n)
	}
	return line
}

// Supply the scope of the addresses actually delivered, including compact
// indices. Never spend a finding's or a row's bytes on this optional legend.
func investigationCitationLegend(contexts map[int][]investigationNativeReferenceContext, shown []int, spare int) string {
	const prefix = "Unit.ref (zero-based), cited/retained rows only; no other groups implied: "
	if spare <= len(prefix) {
		return ""
	}
	var lines, parents, compared []string
	for _, i := range shown {
		start := len(lines)
		for j, c := range contexts[i] {
			if c.groupCitation != "" {
				lines = append(lines, fmt.Sprintf("%d.%d %s", i, j, c.groupCitation))
			}
		}
		for j, c := range contexts[i] {
			if len(c.singleGroup) > 0 {
				raw, _ := json.Marshal(c.singleGroup)
				line := fmt.Sprintf("%d.%d parent_group=%s", i, j, raw)
				parents = append(parents, line)
				if start != len(lines) {
					compared = append(compared, line)
				}
			}
		}
	}
	// If every parent is too expensive, retain those compared directly
	// with a grouped view first. Never truncate an identity or a range.
	for _, extra := range [][]string{parents, compared, nil} {
		entries := append(lines, extra...)
		if len(entries) > 0 {
			if legend := prefix + strings.Join(entries, "; ") + "\n"; len(legend) <= spare {
				return legend
			}
		}
	}
	return ""
}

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
	// A summary already has its own label but not the producer coordinates.
	// Publish an optional link to its single group; never add JSON inputs
	// or displace a row address, annotation or subtotal match.
	for _, row := range rows {
		if row.table.View != types.RuntimeMeasurementSummary || len(row.scope.singleGroup) == 0 {
			continue
		}
		group, _ := json.Marshal(row.scope.singleGroup)
		entry := fmt.Sprintf(" observation_id=%q summary parent_group=%s.", row.table.ObservationID, group)
		if quoted, _ := json.Marshal(entry); len(quoted) <= remaining {
			text += entry
			remaining -= len(quoted)
		}
	}
	return text
}
