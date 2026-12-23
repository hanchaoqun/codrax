package types

import "testing"

func TestHMC448QueryNotesRequireIndependentSealsAndSamePublication(t *testing.T) {
	makeTable := func(id, family string) RuntimeMeasurementTable {
		table := RuntimeMeasurementTable{
			ObservationID: id, View: RuntimeMeasurementSummary, Columns: []string{"Starts"}, Rows: [][]string{{"2"}},
			Notes: []string{"local"}, traceWindowTable: id, traceWindowTableCalls: [2]string{"publication", "call"},
			nativeSourcePresentation: &runtimeMeasurementSourcePresentation{
				original: "a", queryPath: "b", generation: "1", referenceUse: runtimeMeasurementReferenceInFlight,
				window: runtimeMeasurementSourceWindow{known: true, end: 1, endBound: runtimeMeasurementQueryEndExcluded},
			},
		}
		table.AppendIOPairingNotes(family, []string{"endpoints", "pairing"})
		table.Notes = append(table.Notes, "local limitation")
		return table
	}
	seal := func(table *RuntimeMeasurementTable) {
		table.nativeMeasurementFactsDigest = runtimeSamplingDigest(*table)
		table.nativeSourcePresentation.digest = table.nativeMeasurementFactsDigest
	}
	a, b := makeTable("a", "block"), makeTable("b", "block")
	seal(&a)
	seal(&b)
	if s, n, ok := b.SharedQueryNoteRangeAfter(a); !ok || s != 1 || n != 2 {
		t.Fatalf("distinct groups within one publication should share only query notes: %d %d %v", s, n, ok)
	}
	for name, change := range map[string]func(*RuntimeMeasurementTable){
		"source":     func(c *RuntimeMeasurementTable) { c.nativeSourcePresentation.original = "other" },
		"generation": func(c *RuntimeMeasurementTable) { c.nativeSourcePresentation.generation = "2" },
		"role":       func(c *RuntimeMeasurementTable) { c.nativeSourcePresentation.role = "before" },
		"window":     func(c *RuntimeMeasurementTable) { c.nativeSourcePresentation.window.end = 2 },
		"endpoint": func(c *RuntimeMeasurementTable) {
			c.nativeSourcePresentation.window.endBound = runtimeMeasurementQueryEndUnknown
		},
		"publication": func(c *RuntimeMeasurementTable) { c.traceWindowTableCalls[0] = "another" },
		"call":        func(c *RuntimeMeasurementTable) { c.traceWindowTableCalls[1] = "another" },
		"family":      func(c *RuntimeMeasurementTable) { c.SharedQueryNotes.Family = "storage" },
		"legacy":      func(c *RuntimeMeasurementTable) { c.SharedQueryNotes = nil },
		"short":       func(c *RuntimeMeasurementTable) { c.Notes = c.Notes[:2] },
		"row slot":    func(c *RuntimeMeasurementTable) { c.RowNoteIndices = []int{1} },
		"row detail":  func(c *RuntimeMeasurementTable) { c.AppendRowDetails("", []string{"row"}) },
		"incomplete": func(c *RuntimeMeasurementTable) {
			c.View = RuntimeMeasurementMembers
			c.MemberSet = &RuntimeMeasurementMemberSet{PopulationID: "accepted_io_pairs", RowIDs: []string{"id"}, TotalRows: 2}
		},
		"shift":          func(c *RuntimeMeasurementTable) { c.SharedQueryNotes.Start = 2 },
		"invalid offset": func(c *RuntimeMeasurementTable) { c.SharedQueryNotes.Start = -1 },
		"edited": func(c *RuntimeMeasurementTable) {
			c.Notes[1] += " "
			c.SharedQueryNotes.Digest = runtimeSamplingDigest(c.Notes[1:3])
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := makeTable("other", "block")
			change(&c)
			seal(&c)
			if !c.IsValid() {
				t.Fatal("display-only hint may not invalidate the original table")
			}
			if _, _, ok := c.SharedQueryNoteRangeAfter(a); ok {
				t.Fatal("matched unrelated query notes")
			}
			if _, _, ok := a.SharedQueryNoteRangeAfter(c); ok {
				t.Fatal("matched unrelated prior notes")
			}
		})
	}
	c := b.Clone()
	c.SharedQueryNotes.Start = 0
	if b.SharedQueryNotes.Start != 1 || c.HasNativeMeasurementFacts() {
		t.Fatal("marker aliases original or escapes native seal")
	}
	for name, change := range map[string]func(*RuntimeMeasurementTable){
		"missing source":   func(c *RuntimeMeasurementTable) { c.nativeSourcePresentation = nil },
		"missing facts":    func(c *RuntimeMeasurementTable) { c.nativeMeasurementFactsDigest = "" },
		"modified content": func(c *RuntimeMeasurementTable) { c.Rows[0][0] = "3" },
	} {
		t.Run(name, func(t *testing.T) {
			c := b.Clone()
			change(&c)
			if _, _, ok := a.SharedQueryNoteRangeAfter(c); ok {
				t.Fatal("reused unauthenticated prior")
			}
			if _, _, ok := c.SharedQueryNoteRangeAfter(a); ok {
				t.Fatal("reused unauthenticated current table")
			}
		})
	}
}
