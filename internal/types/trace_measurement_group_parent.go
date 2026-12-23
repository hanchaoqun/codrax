package types

import "maps"

// NativeGroupParent is navigation only. A producer's single-group summary
// and timeline have no membership authority. Read their coordinates from
// the unique authenticated sibling in that same publication, never another
// observation, an adjacent result, a display label or an offered twin.
func (c *RuntimeMeasurementContract) NativeGroupParent(t RuntimeMeasurementTable) map[string]string {
	if c == nil || t.Grouping != nil || t.MemberSet != nil ||
		(t.View != RuntimeMeasurementSummary && t.View != RuntimeMeasurementTimeline) ||
		t.traceWindowTable == "" || t.traceWindowTableCalls[0] == "" || t.traceWindowTableCalls[1] == "" ||
		t.nativeSourcePresentation == nil {
		return nil
	}
	p := *t.nativeSourcePresentation
	if !p.window.known || p.generation == "" ||
		(p.referenceUse != runtimeMeasurementReferenceInFlight && p.referenceUse != runtimeMeasurementReferenceEndpoints) {
		return nil
	}
	if _, current := t.NativeSourceTitleBasis(); !current {
		return nil
	}
	p.digest = ""
	var parent map[string]string
	found := false
	for _, sibling := range c.Tables {
		if sibling.ObservationID != t.ObservationID {
			continue
		}
		if sibling.View == t.View {
			if found || sibling.nativeSourcePresentation == nil || *sibling.nativeSourcePresentation != *t.nativeSourcePresentation ||
				t.traceWindowTable != sibling.traceWindowTable || t.traceWindowTableCalls != sibling.traceWindowTableCalls {
				return nil
			}
			_, found = sibling.NativeSourceTitleBasis()
			if !found {
				return nil
			}
			continue
		}
		m := sibling.MemberSet
		if m == nil || len(m.ParentGroup) == 0 {
			continue
		}
		if parent != nil || !m.valid(len(sibling.Rows)) ||
			t.traceWindowTable != sibling.traceWindowTable || t.traceWindowTableCalls != sibling.traceWindowTableCalls {
			return nil
		}
		if _, current := sibling.NativeSourceTitleBasis(); !current {
			return nil
		}
		q := *sibling.nativeSourcePresentation
		q.digest = ""
		if p != q {
			return nil
		}
		parent = m.ParentGroup
	}
	if !found {
		return nil
	}
	return maps.Clone(parent)
}
