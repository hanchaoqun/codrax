package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// answerDocEventScopeNotes writes the notes of a request's native event
// tables: each distinct note is defined once as event-scope-N, and every
// event table lists its notes as scope_refs. When the engine declared typed
// forms for its per-marker integrity caveats, the caveats of one typed group
// can be written as one note that lists every marker
// (types.RuntimeMeasurementContract.NoteEntries). Both renderings state every
// caveat of every table; the request writes the grouped one only when what it
// writes from the notes is strictly smaller than today's rendering, in content
// bytes and in its JSON string encoding, decided once per request over every
// event table it writes. A request is never larger for it.
type answerDocEventScopeNotes struct {
	contract *types.RuntimeMeasurementContract
	grouped  bool
	refs     map[string]string
}

func newAnswerDocEventScopeNotes(contract *types.RuntimeMeasurementContract, choices []types.RuntimeMeasurementTable) *answerDocEventScopeNotes {
	notes := &answerDocEventScopeNotes{contract: contract, refs: map[string]string{}}
	if contract.HasTraceIntegrityCaveatForms() {
		notes.grouped = answerDocEventScopeSizeOf(contract, choices, true).smallerThan(answerDocEventScopeSizeOf(contract, choices, false))
	}
	return notes
}

// answerDocWritesEventScopeNotes reports whether the measurement roster
// writes table in its event branch (a sampling table is written by its own
// branch before it).
func answerDocWritesEventScopeNotes(table types.RuntimeMeasurementTable) bool {
	return table.EventData != nil && !table.HasNativeSamplingFacts()
}

// texts is one table's notes as this request writes them.
func (n *answerDocEventScopeNotes) texts(notes []string) []string {
	if !n.grouped {
		return notes
	}
	entries := n.contract.NoteEntries(notes)
	out := make([]string, len(entries))
	for i, entry := range entries {
		out[i] = entry.Text
	}
	return out
}

// write defines, before the table that first uses it, every note of the
// table not defined yet and returns the table's scope_refs value.
func (n *answerDocEventScopeNotes) write(b *strings.Builder, notes []string) string {
	var scopeRefs []string
	for _, note := range n.texts(notes) {
		ref := n.refs[note]
		if ref == "" {
			ref = fmt.Sprintf("event-scope-%d", len(n.refs)+1)
			n.refs[note] = ref
			fmt.Fprintf(b, "- %s: %s\n", ref, note)
		}
		scopeRefs = append(scopeRefs, ref)
	}
	return strings.Join(scopeRefs, ",")
}

// answerDocEventScopeSize is the size of what a request's event tables write
// from their notes: content bytes, and the bytes the same text takes in a
// JSON string (the wire encoding of a message).
type answerDocEventScopeSize struct {
	content, encoded int
}

func (s answerDocEventScopeSize) smallerThan(o answerDocEventScopeSize) bool {
	return s.content < o.content && s.encoded < o.encoded
}

// answerDocEventScopeSizeOf measures one rendering over the event tables of
// choices in roster order, with the writer the roster uses: the definitions
// and the scope_refs values. Every other byte of an event table's line is the
// same in both renderings.
func answerDocEventScopeSizeOf(contract *types.RuntimeMeasurementContract, choices []types.RuntimeMeasurementTable, grouped bool) answerDocEventScopeSize {
	notes := &answerDocEventScopeNotes{contract: contract, grouped: grouped, refs: map[string]string{}}
	var size answerDocEventScopeSize
	for _, table := range choices {
		if !answerDocWritesEventScopeNotes(table) {
			continue
		}
		var b strings.Builder
		refs := notes.write(&b, table.Notes)
		for _, part := range []string{b.String(), refs} {
			raw, _ := json.Marshal(part)
			size.content += len(part)
			size.encoded += len(raw) - len(`""`)
		}
	}
	return size
}
