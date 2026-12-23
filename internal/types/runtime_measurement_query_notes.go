package types

import "slices"

// RuntimeMeasurementQueryNotes locates two consecutive, query-wide IO
// diagnostics (endpoint counts and pairing coverage). This display hint
// confers no authority without both private native seals.
type RuntimeMeasurementQueryNotes struct {
	Family string `json:"family"`
	Start  int    `json:"start"`
	Digest string `json:"digest"`
}

const ioPairingNoteCount = 2

func (t *RuntimeMeasurementTable) AppendIOPairingNotes(family string, notes []string) {
	if len(notes) == ioPairingNoteCount && (family == "block" || family == "storage") {
		t.SharedQueryNotes = &RuntimeMeasurementQueryNotes{Family: family, Start: len(t.Notes), Digest: runtimeSamplingDigest(notes)}
	}
	t.Notes = append(t.Notes, notes...)
}

func (t RuntimeMeasurementTable) ioPairingNotes() []string {
	q, p := t.SharedQueryNotes, t.nativeSourcePresentation
	if q == nil || (q.Family != "block" && q.Family != "storage") || q.Start < 0 || q.Start > len(t.Notes)-ioPairingNoteCount ||
		t.Grouping != nil || len(t.RowNoteIndices) != 0 || len(t.RowDetailOffsets) != 0 ||
		t.traceWindowTable == "" || t.traceWindowTableCalls[0] == "" || t.traceWindowTableCalls[1] == "" ||
		p == nil || p.referenceUse != runtimeMeasurementReferenceInFlight || !p.window.known || p.window.endBound != runtimeMeasurementQueryEndExcluded ||
		p.original == "" || p.queryPath == "" || p.generation == "" ||
		p.digest == "" || p.digest != t.nativeMeasurementFactsDigest || !t.IsValid() {
		return nil
	}
	switch t.View {
	case RuntimeMeasurementSummary, RuntimeMeasurementTimeline:
		if t.MemberSet != nil {
			return nil
		}
	case RuntimeMeasurementMembers:
		if !t.MemberSet.valid(len(t.Rows)) || !t.MemberSet.Complete {
			return nil
		}
	default:
		return nil
	}
	notes := t.Notes[q.Start : q.Start+ioPairingNoteCount]
	if notes[0] == "" || notes[1] == "" || q.Digest != runtimeSamplingDigest(notes) {
		return nil
	}
	return notes
}

// SharedQueryNoteRangeAfter identifies a display-only range of query notes.
// Distinct groups have distinct table IDs, but must belong to one sealed
// publication. Never remove local notes or grant row or coverage authority.
func (t RuntimeMeasurementTable) SharedQueryNoteRangeAfter(prior RuntimeMeasurementTable) (start, count int, ok bool) {
	if t.SharedQueryNotes == nil || prior.SharedQueryNotes == nil || t.SharedQueryNotes.Family != prior.SharedQueryNotes.Family ||
		t.traceWindowTableCalls != prior.traceWindowTableCalls {
		return 0, 0, false
	}
	notes := t.ioPairingNotes()
	if notes == nil || !slices.Equal(notes, prior.ioPairingNotes()) {
		return 0, 0, false
	}
	a, b := *t.nativeSourcePresentation, *prior.nativeSourcePresentation
	a.digest, b.digest = "", ""
	if a != b {
		return 0, 0, false
	}
	return t.SharedQueryNotes.Start, len(notes), true
}
