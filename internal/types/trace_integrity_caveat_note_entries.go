package types

// RuntimeMeasurementNoteEntry is one entry of a table's notes as a request
// writes them: an ordinary note (Members holds the note itself), or the
// notes of one typed caveat group written once (Members holds every note it
// states, in table order).
type RuntimeMeasurementNoteEntry struct {
	Text    string
	Members []string
}

// traceIntegrityCaveatFormIndex indexes, by exact text, the consistent forms
// the native trace results of one request carry (the same results the
// measurement contract reads). Two results that publish the same caveat text
// publish the same failure, so one form per text is exact.
func traceIntegrityCaveatFormIndex(input ObservationLedgerInput) map[string]TraceIntegrityCaveatForm {
	var out map[string]TraceIntegrityCaveatForm
	for _, results := range [][]ToolResult{input.ToolResults, input.SystemTraceSupplementResults} {
		for _, result := range results {
			if !result.Success || result.ToolName != "trace_query" {
				continue
			}
			for _, r := range result.Observations {
				for _, form := range r.TraceIntegrityCaveatForms {
					if !form.consistent() {
						continue
					}
					if out == nil {
						out = map[string]TraceIntegrityCaveatForm{}
					}
					out[form.Text] = form
				}
			}
		}
	}
	return out
}

// HasTraceIntegrityCaveatForms reports whether the request's native results
// declared any typed caveat form, i.e. whether NoteEntries can write a note
// other than as it stands.
func (c *RuntimeMeasurementContract) HasTraceIntegrityCaveatForms() bool {
	return c != nil && len(c.integrityCaveatForms) > 0
}

// NoteEntries lists notes (one table's notes or a slice of them) as a request
// writes them. A note is bound to a typed form only when its bytes are that
// form's own Text (an exact identity, never a parse); notes bound to foldable
// forms with one group key are written as one entry at the first member's
// place, every member listed in table order. Every other note is its own
// entry, unchanged (a caveat whose marker carries a source-local line
// included); a group of one is that note's own text. A note repeated in the
// slice is stated once by its group.
func (c *RuntimeMeasurementContract) NoteEntries(notes []string) []RuntimeMeasurementNoteEntry {
	plain := func() []RuntimeMeasurementNoteEntry {
		out := make([]RuntimeMeasurementNoteEntry, 0, len(notes))
		for _, note := range notes {
			out = append(out, RuntimeMeasurementNoteEntry{Text: note, Members: []string{note}})
		}
		return out
	}
	if !c.HasTraceIntegrityCaveatForms() {
		return plain()
	}
	type group struct {
		entry   int
		members []TraceIntegrityCaveatForm
		seen    map[string]bool
	}
	groups := map[TraceIntegrityCaveatGroup]*group{}
	var order []*group
	out := make([]RuntimeMeasurementNoteEntry, 0, len(notes))
	for _, note := range notes {
		form, bound := c.integrityCaveatForms[note]
		if !bound || !form.foldable() {
			out = append(out, RuntimeMeasurementNoteEntry{Text: note, Members: []string{note}})
			continue
		}
		g := groups[form.Group]
		if g == nil {
			g = &group{entry: len(out), seen: map[string]bool{}}
			groups[form.Group] = g
			order = append(order, g)
			out = append(out, RuntimeMeasurementNoteEntry{})
		}
		if g.seen[note] {
			continue
		}
		g.seen[note] = true
		g.members = append(g.members, form)
	}
	for _, g := range order {
		text, ok := TraceIntegrityCaveatGroupText(g.members)
		if !ok {
			// A key whose members do not share the producer's spans is not
			// one statement: the whole list is written as today.
			return plain()
		}
		members := make([]string, len(g.members))
		for i, member := range g.members {
			members[i] = member.Text
		}
		out[g.entry] = RuntimeMeasurementNoteEntry{Text: text, Members: members}
	}
	return out
}
