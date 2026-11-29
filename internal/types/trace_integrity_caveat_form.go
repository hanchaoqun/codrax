package types

import "strings"

// TraceIntegrityCaveatKind names one family of per-marker integrity caveats
// the trace engine publishes: one caveat per malformed source row, the same
// statement each time but for the row's coordinates. It is a Go-side key; no
// request prints it.
type TraceIntegrityCaveatKind string

const (
	// TraceIntegrityCaveatBlockedReasonFieldWithdrawn is one malformed
	// sched_blocked_reason marker whose malformed field projection alone was
	// withdrawn (D/IO/caller refinement of other fields stays available).
	TraceIntegrityCaveatBlockedReasonFieldWithdrawn TraceIntegrityCaveatKind = "blocked_reason_field_projection_withdrawn"
	// TraceIntegrityCaveatBlockedReasonCandidateSetTruncated is one malformed
	// marker whose canonical PID candidate set exceeded its bound, so D/IO/
	// caller interval refinement fails closed for every PID.
	TraceIntegrityCaveatBlockedReasonCandidateSetTruncated TraceIntegrityCaveatKind = "blocked_reason_pid_candidate_set_truncated"
)

// TraceIntegrityCaveatGroup is the typed key of a caveat's shared content:
// its family, the engine's typed field issues (in the engine's order and
// spelling) and the physical source. Caveats with equal keys say the same
// thing about different markers.
type TraceIntegrityCaveatGroup struct {
	Kind          TraceIntegrityCaveatKind
	InvalidFields string
	SourcePath    string
}

// TraceIntegrityCaveatMarker is the typed coordinate of the one marker a
// caveat is about.
type TraceIntegrityCaveatMarker struct {
	Ts        float64
	CPU       int
	Line      int
	LocalLine int
}

// TraceIntegrityCaveatForm is the engine's typed form of one caveat it
// published verbatim: its group key, its marker, and the spans its text is
// written from, Text == Lead + MarkerText + Source + Locus + Tail. The spans
// are declared by the producer when it writes the caveat; a consumer never
// derives them from rendered text. It rides only the in-process record whose
// own published caveat list holds Text (TraceIntegrityCaveatFormsPublishedBy;
// never serialized), so a request can state the caveats of one group once,
// with every marker listed (RuntimeMeasurementContract.NoteEntries). The
// published caveats, the tool output, the stored result and the reader's
// notes are unchanged by it.
type TraceIntegrityCaveatForm struct {
	Text   string
	Group  TraceIntegrityCaveatGroup
	Marker TraceIntegrityCaveatMarker
	// Lead is the shared text before the marker coordinates; MarkerText the
	// marker's coordinates; Source the shared source clause (empty when the
	// engine has no source path); Locus the marker's source-local line clause
	// (empty when it equals the line); Tail the shared text after them.
	Lead, MarkerText, Source, Locus, Tail string
}

func (f TraceIntegrityCaveatForm) consistent() bool {
	return f.Text != "" && f.Group.Kind != "" && f.MarkerText != "" &&
		f.Text == f.Lead+f.MarkerText+f.Source+f.Locus+f.Tail
}

// foldable reports whether the caveat can be one member of a written group.
// A marker with a source-local line is not: its single caveat says
// "source=P local_line=M", and a group states the source once after every
// marker, so the line would be written in an order no single caveat uses.
// Such a caveat is always written as it stands.
func (f TraceIntegrityCaveatForm) foldable() bool {
	return f.consistent() && f.Locus == ""
}

func (f TraceIntegrityCaveatForm) sharesSpansWith(o TraceIntegrityCaveatForm) bool {
	return f.Group == o.Group && f.Lead == o.Lead && f.Source == o.Source && f.Tail == o.Tail
}

// TraceIntegrityCaveatGroupText writes the caveats of one group once: the
// shared lead, every member's marker in the given order separated by ", ",
// then the shared source clause and tail. It uses no word the single caveats
// do not use. Members must share one group key and its spans and carry no
// source-local line; one member is written exactly as its own caveat.
func TraceIntegrityCaveatGroupText(members []TraceIntegrityCaveatForm) (string, bool) {
	if len(members) == 0 {
		return "", false
	}
	first := members[0]
	if len(members) == 1 {
		return first.Text, first.consistent()
	}
	markers := make([]string, len(members))
	for i, member := range members {
		if !member.foldable() || !member.sharesSpansWith(first) {
			return "", false
		}
		markers[i] = member.MarkerText
	}
	return first.Lead + strings.Join(markers, ", ") + first.Source + first.Tail, true
}
