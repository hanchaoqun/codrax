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
const IOGroupInterpretationTeaching = "IO: excluded starts include in-scope unpaired or ambiguity-suppressed starts. Never add or allocate family counts. Paired starts omit carry-in. peak = maximum simultaneous count (no denominator); mean = cumulative request time / window duration. Full union may join successive requests. Gaps are local. Use published subtotal, if any. RQ and BIO: link/independence unproven. Even at low depth: " + IORequestStateBoundary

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
