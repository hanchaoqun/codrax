package types

import (
	"reflect"
	"strings"
	"testing"
)

// One typed group's caveats are one entry at the first member's place, every
// member in table order, the shared lead, source clause and tail once. A
// caveat whose marker carries a source-local line keeps its own entry, in its
// own place and spelling ("source=P local_line=M"); the other members of its
// key still group.
func TestNoteEntriesStateOneTypedGroupOnceWithEveryMarkerListed(t *testing.T) {
	const src, other = "/captures/a.ftrace", "/captures/b.ftrace"
	field := TraceIntegrityCaveatBlockedReasonFieldWithdrawn
	d1 := testIntegrityCaveatForm(field, "delay_invalid", src, 2493.203186, 7, 102360, 102360)
	d2 := testIntegrityCaveatForm(field, "delay_invalid", src, 2493.210853, 2, 104059, 0)
	d3 := testIntegrityCaveatForm(field, "delay_invalid", src, 2493.288880, 6, 114635, 635)
	d4 := testIntegrityCaveatForm(field, "delay_invalid", src, 2493.29, 6, 114700, 0)
	io := testIntegrityCaveatForm(field, "iowait_invalid", src, 2493.3, 1, 120000, 0)
	b1 := testIntegrityCaveatForm(field, "delay_invalid", other, 2493.4, 1, 130000, 0)
	tr := testIntegrityCaveatForm(TraceIntegrityCaveatBlockedReasonCandidateSetTruncated, "delay_invalid", src, 2493.5, 3, 140000, 0)
	if d3.Locus == "" || !strings.Contains(d3.Text, " source="+src+" local_line=635; ") {
		t.Fatalf("fixture d3 must carry a source-local line: %q", d3.Text)
	}
	truncated := "blocked_reason_integrity_degraded=true; blocked_reason_integrity_audit_truncated=true; truncated audit details remain represented by per-event typed known/unknown fields; no additional D/IO withdrawal is required"
	notes := []string{"来源：" + src, d1.Text, d2.Text, io.Text, d3.Text, b1.Text, tr.Text, truncated, d4.Text, d2.Text, "本视图：40 条"}
	table := RuntimeMeasurementTable{Notes: notes}
	contract := testCaveatFormContract(d1, d2, d3, d4, io, b1, tr)

	entries := contract.NoteEntries(table.Notes)
	var texts []string
	for _, entry := range entries {
		texts = append(texts, entry.Text)
	}
	wantGroup := d1.Lead + d1.MarkerText + ", " + d2.MarkerText + ", " + d4.MarkerText + d1.Source + d1.Tail
	want := []string{notes[0], wantGroup, io.Text, d3.Text, b1.Text, tr.Text, truncated, notes[10]}
	if !reflect.DeepEqual(texts, want) {
		t.Fatalf("entries\n%q\nwant\n%q", texts, want)
	}
	if !reflect.DeepEqual(entries[1].Members, []string{d1.Text, d2.Text, d4.Text}) || !reflect.DeepEqual(entries[3].Members, []string{d3.Text}) {
		t.Fatalf("group members %q / single %q", entries[1].Members, entries[3].Members)
	}
	if strings.Count(wantGroup, src) != 1 || strings.Count(wantGroup, "only the affected blocked-reason field projection was withdrawn") != 1 || strings.Contains(wantGroup, "local_line") {
		t.Fatalf("group states its shared content more than once or holds a source-local line: %q", wantGroup)
	}
	// Round trip: every entry read back with the declared spans gives the
	// table's notes, once each: ordinary notes keep their order, a group sits
	// at its first member's place with its members in table order.
	var back []string
	for _, entry := range entries {
		back = append(back, expandGroupNote(t, entry.Text)...)
	}
	distinct := []string{notes[0], d1.Text, d2.Text, d4.Text, io.Text, d3.Text, b1.Text, tr.Text, truncated, notes[10]}
	if !reflect.DeepEqual(back, distinct) {
		t.Fatalf("round trip\n%q\nwant\n%q", back, distinct)
	}
	// The table's own notes, the reader's, never move.
	if !reflect.DeepEqual(table.Notes, notes) {
		t.Fatal("grouping changed the table's notes")
	}
	// A key whose only foldable member stands alone, beside a source-local
	// one, writes both caveats as published.
	if got := contract.NoteEntries([]string{d3.Text, d1.Text}); len(got) != 2 || got[0].Text != d3.Text || got[1].Text != d1.Text {
		t.Fatalf("a group of one or a source-local caveat is not written as published: %q", got)
	}
	if text, ok := TraceIntegrityCaveatGroupText([]TraceIntegrityCaveatForm{d1, d3}); ok {
		t.Fatalf("a source-local member was folded into a group: %q", text)
	}
}

func TestNoteEntriesWriteEveryNoteAsItStandsWithoutAnExactlyBoundForm(t *testing.T) {
	field := TraceIntegrityCaveatBlockedReasonFieldWithdrawn
	a := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 1, 1, 10, 0)
	b := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 2, 2, 20, 0)
	plain := func(notes ...string) []RuntimeMeasurementNoteEntry {
		var out []RuntimeMeasurementNoteEntry
		for _, note := range notes {
			out = append(out, RuntimeMeasurementNoteEntry{Text: note, Members: []string{note}})
		}
		return out
	}
	for name, tc := range map[string]struct {
		forms []TraceIntegrityCaveatForm
		notes []string
	}{
		"no forms":                {nil, []string{a.Text, b.Text}},
		"one member is that note": {[]TraceIntegrityCaveatForm{a, b}, []string{a.Text, "x"}},
		// A note that differs from the form's own text by one byte is not
		// that caveat: it is never bound, so it is never folded.
		"text differs": {[]TraceIntegrityCaveatForm{a, b}, []string{a.Text, b.Text + " "}},
	} {
		if got := testCaveatFormContract(tc.forms...).NoteEntries(tc.notes); !reflect.DeepEqual(got, plain(tc.notes...)) {
			t.Errorf("%s: %q", name, got)
		}
	}
	// Forms whose declared spans do not compose their text bind nothing;
	// forms of one key that disagree on a shared span leave the list as it is.
	broken := b
	broken.Tail = "; other"
	if got := testCaveatFormContract(a, broken).NoteEntries([]string{a.Text, broken.Text}); !reflect.DeepEqual(got, plain(a.Text, broken.Text)) {
		t.Errorf("inconsistent form bound: %q", got)
	}
	mismatched := b
	mismatched.Tail = "; other"
	mismatched.Text = mismatched.Lead + mismatched.MarkerText + mismatched.Source + mismatched.Locus + mismatched.Tail
	if got := testCaveatFormContract(a, mismatched).NoteEntries([]string{a.Text, mismatched.Text}); !reflect.DeepEqual(got, plain(a.Text, mismatched.Text)) {
		t.Errorf("one key with two tails folded: %q", got)
	}
}

// testCaveatFormContract indexes forms the way the contract builder does, from
// one trace_query result's records.
func testCaveatFormContract(forms ...TraceIntegrityCaveatForm) *RuntimeMeasurementContract {
	return &RuntimeMeasurementContract{integrityCaveatForms: traceIntegrityCaveatFormIndex(ObservationLedgerInput{ToolResults: []ToolResult{
		{ToolName: "trace_query", Success: true, Observations: []ObservationRecord{{ID: "r", TraceIntegrityCaveatForms: forms}}},
	}})}
}

// Only a successful native trace result can carry the engine's forms: the
// records of another tool or of a failed call never bind a note.
func TestTraceIntegrityCaveatFormIndexReadsOnlySuccessfulTraceResults(t *testing.T) {
	field := TraceIntegrityCaveatBlockedReasonFieldWithdrawn
	a := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 1, 1, 10, 0)
	b := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 2, 2, 20, 0)
	for name, result := range map[string]ToolResult{
		"other tool":   {ToolName: "read_file", Success: true, Observations: []ObservationRecord{{ID: "x", TraceIntegrityCaveatForms: []TraceIntegrityCaveatForm{a, b}}}},
		"failed query": {ToolName: "trace_query", Success: false, Observations: []ObservationRecord{{ID: "x", TraceIntegrityCaveatForms: []TraceIntegrityCaveatForm{a, b}}}},
	} {
		contract := &RuntimeMeasurementContract{integrityCaveatForms: traceIntegrityCaveatFormIndex(ObservationLedgerInput{ToolResults: []ToolResult{result}})}
		if got := contract.NoteEntries([]string{a.Text, b.Text}); len(got) != 2 {
			t.Errorf("%s: forms bound notes: %q", name, got)
		}
	}
	// A record that carries a form inconsistent with its own text never
	// displaces the consistent form of that text, in either order.
	broken := b
	broken.Tail = "; other"
	for name, carried := range map[string][]TraceIntegrityCaveatForm{"consistent first": {a, b, broken}, "inconsistent first": {broken, a, b}} {
		contract := &RuntimeMeasurementContract{integrityCaveatForms: traceIntegrityCaveatFormIndex(ObservationLedgerInput{ToolResults: []ToolResult{
			{ToolName: "trace_query", Success: true, Observations: []ObservationRecord{{ID: "x", TraceIntegrityCaveatForms: carried[:1]}, {ID: "y", TraceIntegrityCaveatForms: carried[1:]}}},
		}})}
		if got := contract.NoteEntries([]string{a.Text, b.Text}); len(got) != 1 {
			t.Errorf("%s: an inconsistent form displaced the consistent one: %q", name, got)
		}
	}
	supplement := ObservationLedgerInput{SystemTraceSupplementResults: []ToolResult{{ToolName: "trace_query", Success: true, Observations: []ObservationRecord{{ID: "s", TraceIntegrityCaveatForms: []TraceIntegrityCaveatForm{a, b}}}}}}
	if got := (&RuntimeMeasurementContract{integrityCaveatForms: traceIntegrityCaveatFormIndex(supplement)}).NoteEntries([]string{a.Text, b.Text}); len(got) != 1 {
		t.Errorf("the system supplement's native results lost their forms: %q", got)
	}
}

// A cloned contract (a per-round or per-view copy) states the same groups.
func TestRuntimeMeasurementContractCloneKeepsTheCaveatFormIndex(t *testing.T) {
	field := TraceIntegrityCaveatBlockedReasonFieldWithdrawn
	a := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 1, 1, 10, 0)
	b := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 2, 2, 20, 0)
	contract := testCaveatFormContract(a, b)
	if got, want := contract.Clone().NoteEntries([]string{a.Text, b.Text}), contract.NoteEntries([]string{a.Text, b.Text}); len(want) != 1 || !reflect.DeepEqual(got, want) {
		t.Fatalf("clone: %q, original: %q", got, want)
	}
}

// A written group lists its markers in the table's order, never in the order
// of their text or of their coordinates. The table's order is the engine's
// ledger (line) order; the text order differs from it whenever a timestamp
// gains a digit inside one query (9.999990 s, then 10.000010 s) or one instant
// has markers on cpu 9 then cpu 10, and the time order differs from it
// wherever the capture is not strictly time-ordered. The round trip with the
// producer's spans gives the table's notes in the table's order.
func TestNoteEntriesListAGroupsMarkersInTableOrderNotTextOrder(t *testing.T) {
	field := TraceIntegrityCaveatBlockedReasonFieldWithdrawn
	a := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 9.999990, 3, 100, 0)
	b := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 10.000010, 3, 101, 0)
	c := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 10.000020, 9, 102, 0)
	d := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 10.000020, 10, 103, 0)
	if !(b.MarkerText < a.MarkerText) || !(d.MarkerText < c.MarkerText) {
		t.Fatalf("fixture: table order must differ from text order: %q %q %q %q", a.MarkerText, b.MarkerText, c.MarkerText, d.MarkerText)
	}
	notes := []string{a.Text, b.Text, c.Text, d.Text}
	entries := testCaveatFormContract(a, b, c, d).NoteEntries(notes)
	if len(entries) != 1 {
		t.Fatalf("want one group, got %d entries", len(entries))
	}
	want := a.Lead + strings.Join([]string{a.MarkerText, b.MarkerText, c.MarkerText, d.MarkerText}, ", ") + a.Source + a.Tail
	if entries[0].Text != want {
		t.Fatalf("group does not list its markers in table order:\n%q\nwant\n%q", entries[0].Text, want)
	}
	if !reflect.DeepEqual(entries[0].Members, notes) {
		t.Fatalf("members %q", entries[0].Members)
	}
	if got := expandGroupNote(t, entries[0].Text); !reflect.DeepEqual(got, notes) {
		t.Fatalf("round trip in table order\n%q\nwant\n%q", got, notes)
	}

	// A capture that is not strictly time-ordered: the row after d is earlier
	// in time and on a lower cpu, so neither the text order nor the (time,
	// cpu) order is the table's.
	e := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 10.000015, 2, 104, 0)
	if !(e.Marker.Ts < d.Marker.Ts) || !(e.MarkerText < d.MarkerText) {
		t.Fatalf("fixture: the late row must sort before d in time and in text: %q %q", d.MarkerText, e.MarkerText)
	}
	notes = []string{a.Text, b.Text, c.Text, d.Text, e.Text}
	entries = testCaveatFormContract(e, d, c, b, a).NoteEntries(notes)
	want = a.Lead + strings.Join([]string{a.MarkerText, b.MarkerText, c.MarkerText, d.MarkerText, e.MarkerText}, ", ") + a.Source + a.Tail
	if len(entries) != 1 || entries[0].Text != want || !reflect.DeepEqual(entries[0].Members, notes) {
		t.Fatalf("a not time-ordered table's group is not in table order:\n%q\nwant\n%q", entries, want)
	}
	if got := expandGroupNote(t, entries[0].Text); !reflect.DeepEqual(got, notes) {
		t.Fatalf("round trip in table order\n%q\nwant\n%q", got, notes)
	}
}
