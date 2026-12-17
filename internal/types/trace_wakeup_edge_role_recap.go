package types

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strconv"
)

// These are presentation coordinates, never a query identity or a new
// permission. Distinct native rulers, carriers and endpoint evidence must
// not be mistaken for interchangeable witnesses just because their display
// basename, timestamp or thread names collide.
type traceWakeupRecapRow struct {
	edge       TraceWakeupEdgeRoleAuthority
	comparable bool
	pointKnown bool
	at         float64
	line       int
	capture    string
	ruler      string
	fields     string
	call       string
}

func newTraceWakeupRecapRow(edge TraceWakeupEdgeRoleAuthority, fields string, record ObservationRecord) traceWakeupRecapRow {
	ref, span := record.SourceRef, record.Span
	at, err := strconv.ParseFloat(edge.WakeupTimestamp, 64)
	if err != nil || math.IsNaN(at) || math.IsInf(at, 0) {
		at = math.Inf(1) // missing is not t=0
	}
	// Published wakeup_ts is rounded for text. Use the native event point
	// when present so two lines in the same printed microsecond still sort.
	if span.StartTs == span.EndTs && span.StartTs != 0 && !math.IsInf(span.StartTs, 0) {
		at = span.StartTs
	}
	comparable := false
	switch edge.PriorityRelation { // already validated by traceWakeupEdgeRolePriorityRelation
	case "lower_priority_waker", "higher_priority_waker", "same_priority":
		comparable = true
	}
	ruler, rulerErr := json.Marshal([]any{ref.Path, ref.TraceExcerptScope,
		ref.QueryWindowKnown, ref.QueryWindowStartTs, ref.QueryWindowEndTs, ref.QueryLineRangeKnown, ref.QueryLineStart, ref.QueryLineEnd,
		ref.QueryTargetPID, ref.QueryTargetThread, ref.QueryTargetScope, edge.WindowScope.RequestedWindowOrdinal,
		ref.TimeDomain, ref.CanonicalTimeDomain, ref.ClockAlignment, ref.ClockCalibrated, ref.ClockOffsetSec, ref.ClockSlope})
	// An unknown ruler or an event envelope is not an exact repeated point.
	pointKnown := rulerErr == nil && ref.Path != "" && ref.QueryWindowKnown && traceQueryScopeWindowPresent(ref.QueryWindowStartTs, ref.QueryWindowEndTs) &&
		ref.QueryLineRangeKnown && span.LineStart > 0 && span.LineStart == span.LineEnd && span.StartTs == span.EndTs && at == span.StartTs && !math.IsInf(at, 0)
	return traceWakeupRecapRow{edge: edge, comparable: comparable, at: at, line: span.LineStart,
		pointKnown: pointKnown, capture: RuntimeArtifactCaptureIdentityPath(ref), ruler: string(ruler), fields: fields, call: ref.ToolCallID}
}

func selectTraceWakeupRecapRows(rows []traceWakeupRecapRow, limit int) []TraceWakeupEdgeRoleAuthority {
	slices.SortStableFunc(rows, func(a, b traceWakeupRecapRow) int {
		if a.comparable != b.comparable {
			if a.comparable {
				return -1
			}
			return 1
		}
		// No direction or estimated benefit outranks an earlier eligible
		// event. A call breaks ties only for otherwise equivalent facts.
		return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.edge.Waker, b.edge.Waker), cmp.Compare(a.edge.Wakee, b.edge.Wakee),
			cmp.Compare(a.line, b.line), cmp.Compare(a.capture, b.capture), cmp.Compare(a.ruler, b.ruler),
			cmp.Compare(a.fields, b.fields), cmp.Compare(a.call, b.call))
	})
	// A repeated witness is not another event. Defer it only for an exact
	// physical point, native ruler AND role facts. Keep the original row
	// intact, including its source link, if there is room after distinct rows.
	type witnessed struct {
		capture, ruler, fields string
		at                     float64
		line                   int
	}
	seen := map[witnessed]bool{}
	selected := make([]int, 0, limit)
	var repeated []int
	for index, r := range rows {
		key := witnessed{r.capture, r.ruler, r.fields, r.at, r.line}
		if r.pointKnown {
			if seen[key] {
				if len(repeated) < limit {
					repeated = append(repeated, index)
				}
				continue
			}
			seen[key] = true
		}
		selected = append(selected, index)
		if len(selected) == limit {
			break
		}
	}
	if len(selected) < limit {
		// Fill with the best repeated witnesses, then restore the display
		// order. Repetition affects membership, not relation tier or time.
		selected = append(selected, repeated[:limit-len(selected)]...)
		slices.Sort(selected)
	}
	out := make([]TraceWakeupEdgeRoleAuthority, 0, len(selected))
	for _, index := range selected {
		out = append(out, rows[index].edge)
	}
	return out
}
