package types

import "maps"

// A grouped view lists detail rows first, then optional subtotals. Subtotals
// name only dimensions they retain. Display labels and subtotal captions
// (including a caption in a rolled-up column) are never parsed as identities.
type RuntimeMeasurementGrouping struct {
	DetailRows int            `json:"detail_rows"`
	DetailBy   map[string]int `json:"detail_by"`
	SubtotalBy map[string]int `json:"subtotal_by,omitempty"`
}

// GroupInterpretationTeaching applies to a producer's measurements whether
// or not the model chooses a native display or a separated interpretation.
// Grouping by itself says nothing about what a row measures.
func (t RuntimeMeasurementTable) GroupInterpretationTeaching() string {
	if t.Grouping == nil || t.nativeSourcePresentation == nil || t.nativeSourcePresentation.referenceUse != runtimeMeasurementReferenceInFlight {
		return ""
	}
	if _, current := t.NativeSourceTitleBasis(); !current {
		return ""
	}
	return IOGroupInterpretationTeaching
}

const IOGroupInterpretationTeaching = "IO groups: starts are events, not pairs or depth. For accepted pairs, peak = maximum simultaneous count (no denominator); mean = cumulative request time / window duration. Neither measures device load. Zero contribution = window minus that group's interval union, not time below peak. Use only the published subtotal, if any, for that layer/device; never add details to it or combine RQ and BIO. " + IORequestStateBoundary

func (g *RuntimeMeasurementGrouping) clone() *RuntimeMeasurementGrouping {
	if g == nil {
		return nil
	}
	return &RuntimeMeasurementGrouping{g.DetailRows, maps.Clone(g.DetailBy), maps.Clone(g.SubtotalBy)}
}

func (g *RuntimeMeasurementGrouping) valid(rows, columns int) bool {
	if g == nil {
		return true
	}
	if g.DetailRows < 0 || g.DetailRows > rows || len(g.DetailBy) == 0 || len(g.SubtotalBy) >= len(g.DetailBy) ||
		(g.DetailRows < rows) != (len(g.SubtotalBy) > 0) {
		return false
	}
	seen := map[int]bool{}
	for name, column := range g.DetailBy {
		if name == "" || column < 0 || column >= columns || seen[column] {
			return false
		}
		seen[column] = true
	}
	for name, column := range g.SubtotalBy {
		if detail, ok := g.DetailBy[name]; !ok || column != detail {
			return false
		}
	}
	return true
}
