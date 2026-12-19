package types

import (
	"maps"
	"slices"
)

// A grouped view lists detail rows first, then optional subtotals. Subtotals
// name only dimensions they retain. Display labels and subtotal captions
// (including a caption in a rolled-up column) are never parsed as identities.
type RuntimeMeasurementGrouping struct {
	DetailRows int            `json:"detail_rows"`
	DetailBy   map[string]int `json:"detail_by"`
	SubtotalBy map[string]int `json:"subtotal_by,omitempty"`
}

// DistributionNotesAfter returns a display copy only. Two views of one
// native publication can repeat the complete detail explanations before
// the distribution's subtotals. Keep both tables and every row annotation;
// there is no cross-query, population or column-coverage equivalence here.
func (t RuntimeMeasurementTable) DistributionNotesAfter(roster RuntimeMeasurementTable) ([]string, bool) {
	n := len(roster.Rows)
	if n == 0 || roster.View != RuntimeMeasurementMembers || t.View != RuntimeMeasurementDistribution ||
		roster.ObservationID != t.ObservationID || t.traceWindowTable == "" || t.traceWindowTable != roster.traceWindowTable ||
		t.traceWindowTableCalls != roster.traceWindowTableCalls || !roster.MemberSet.valid(n) || !roster.MemberSet.Complete ||
		roster.Grouping == nil || t.Grouping == nil || roster.Grouping.DetailRows != n || t.Grouping.DetailRows != n ||
		len(t.Grouping.DetailBy) != len(roster.Grouping.DetailBy) ||
		!roster.HasNativeMeasurementFacts() || !t.HasNativeMeasurementFacts() || !roster.IsValid() || !t.IsValid() ||
		roster.nativeSourcePresentation == nil || t.nativeSourcePresentation == nil {
		return nil, false
	}
	a, b := *roster.nativeSourcePresentation, *t.nativeSourcePresentation
	if a.digest != roster.nativeMeasurementFactsDigest || b.digest != t.nativeMeasurementFactsDigest ||
		!a.window.known || a.generation == "" {
		return nil, false
	}
	a.digest, b.digest = "", ""
	if a != b {
		return nil, false
	}
	for axis, col := range roster.Grouping.DetailBy {
		other, ok := t.Grouping.DetailBy[axis]
		if !ok {
			return nil, false
		}
		for i, row := range roster.Rows {
			if row[col] != t.Rows[i][other] {
				return nil, false
			}
		}
	}
	prior, _ := roster.rowDetailSlot()
	rows, slot := t.rowDetailSlot()
	if prior == nil || len(roster.SharedRowDetailBytes) != n || slot < 0 || slices.Contains(t.RowNoteIndices, slot) {
		return nil, false
	}
	// Each *entire* producer-addressed explanation must already be
	// present verbatim at the same row. A roster may append extra facts
	// (e.g. endpoint counts) after that explanation. Never trim a row.
	for i, detail := range rows[:n] {
		if detail == "" || prior[i][:roster.SharedRowDetailBytes[i]] != detail {
			return nil, false
		}
	}
	notes := slices.Clone(t.Notes)
	notes[slot] = notes[slot][:t.RowDetailOffsets[0]] + notes[slot][t.RowDetailOffsets[n]:]
	if notes[slot] == "" {
		notes = slices.Delete(notes, slot, slot+1)
	}
	return notes, true
}

// SupportsGroupedLayout is a presentation hint, never an admission or
// dimension receipt. Axes can share a table even when the question did not
// request a census. An explicit roster still has to match its population.
func (t RuntimeMeasurementTable) SupportsGroupedLayout(rm *RequestModel) bool {
	if rm == nil || t.Grouping == nil || t.Grouping.DetailRows != len(t.Rows) ||
		!t.MemberSet.valid(len(t.Rows)) || !t.MemberSet.Complete || !t.HasNativeMeasurementFacts() {
		return false
	}
	if len(runtimeRequestedRosterDimensions(rm)) != 0 {
		return t.CoversMemberSet(rm)
	}
	// Non-roster questions need not have a membership proof. Use only the
	// producer's current display scope, never headings or observation text.
	def, ok := queryRosterDefinitions[t.MemberSet.PopulationID]
	if !ok || def.view != t.View || rm.RuntimeTargetProfile.NamedTarget() {
		return false
	}
	for _, target := range rm.RuntimeTargets {
		if target.Source == "user_explicit" && target.Active() {
			return false
		}
	}
	if _, current := t.NativeSourceTitleBasis(); !current {
		return false
	}
	w := t.nativeSourcePresentation.window
	_, matched := rm.RuntimeArtifactScopeProfile.matchMeasurementWindow(w.start, w.end)
	return w.known && matched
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

// In-scope exclusions are a margin of the group's starts. Pairing
// diagnostics belong to the entire family, not an extra group operand.
// A union measures coverage; only individual intervals identify requests.
const IOGroupInterpretationTeaching = "IO: excluded starts include in-scope unpaired or ambiguity-suppressed starts; no bias direction or lower bound follows. Never add or allocate family counts. peak = maximum simultaneous count (no denominator); mean = cumulative request time / window duration. Full union may join successive requests. Use published subtotal, if any. RQ and BIO link or independence unknown. Even at low depth: " + IORequestStateBoundary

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
