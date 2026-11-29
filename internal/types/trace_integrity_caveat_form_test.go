package types

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// testIntegrityCaveatForm builds a form the way the engine declares its
// spans (tracequery's blockedReasonIntegrityFailure.caveatForm).
func testIntegrityCaveatForm(kind TraceIntegrityCaveatKind, fields, source string, ts float64, cpu, line, local int) TraceIntegrityCaveatForm {
	f := TraceIntegrityCaveatForm{
		Group:      TraceIntegrityCaveatGroup{Kind: kind, InvalidFields: fields, SourcePath: source},
		Marker:     TraceIntegrityCaveatMarker{Ts: ts, CPU: cpu, Line: line, LocalLine: local},
		Lead:       "blocked_reason_integrity_degraded=true; blocked_reason_projection_incomplete invalid=" + fields + " ",
		MarkerText: fmt.Sprintf("ts=%.6f cpu=%d line=%d", ts, cpu, line),
		Tail:       "; only the affected blocked-reason field projection was withdrawn",
	}
	if kind == TraceIntegrityCaveatBlockedReasonCandidateSetTruncated {
		f.Tail = "; blocked_reason_pid_candidate_set_truncated=true affected_pid_scope=all; canonical PID candidate inventory exceeded its deterministic bound, so D/IO/caller interval refinement fails closed while base scheduler states remain available"
	}
	if source != "" {
		f.Source = " source=" + source
		if local > 0 && local != line {
			f.Locus = fmt.Sprintf(" local_line=%d", local)
		}
	}
	f.Text = f.Lead + f.MarkerText + f.Source + f.Locus + f.Tail
	return f
}

// groupNotePattern reads a written group back into its members with the
// spans the forms declare. It is the measurement checker's round trip, kept
// here so the written form stays mechanically reversible. A group's markers
// carry no source-local line; a single caveat may (" source=P local_line=M").
var groupNotePattern = regexp.MustCompile(`^(blocked_reason_integrity_degraded=true; blocked_reason_projection_incomplete invalid=\S+ )((?:ts=\S+ cpu=-?\d+ line=\d+)(?:, ts=\S+ cpu=-?\d+ line=\d+)*)((?: source=.+?)?(?: local_line=\d+)?)(; .*)$`)

func expandGroupNote(t *testing.T, note string) []string {
	t.Helper()
	m := groupNotePattern.FindStringSubmatch(note)
	if m == nil {
		return []string{note}
	}
	var out []string
	for _, marker := range strings.Split(m[2], ", ") {
		out = append(out, m[1]+marker+m[3]+m[4])
	}
	return out
}

// One group's text is the shared lead, every member's marker in the given
// order separated by ", ", then the shared source clause and tail; a group of
// one is that caveat as published. Members that do not share the producer's
// spans, whose spans do not compose their text, or whose marker carries a
// source-local line are not one statement.
func TestTraceIntegrityCaveatGroupTextStatesTheSharedSpansOnce(t *testing.T) {
	field := TraceIntegrityCaveatBlockedReasonFieldWithdrawn
	a := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 1, 1, 10, 0)
	b := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 2, 2, 20, 20)
	c := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 3, 3, 30, 0)
	text, ok := TraceIntegrityCaveatGroupText([]TraceIntegrityCaveatForm{a, b, c})
	want := a.Lead + a.MarkerText + ", " + b.MarkerText + ", " + c.MarkerText + a.Source + a.Tail
	if !ok || text != want {
		t.Fatalf("group text %q (%t), want %q", text, ok, want)
	}
	if got := expandGroupNote(t, text); strings.Join(got, "\n") != strings.Join([]string{a.Text, b.Text, c.Text}, "\n") {
		t.Fatalf("round trip %q", got)
	}
	if text, ok := TraceIntegrityCaveatGroupText([]TraceIntegrityCaveatForm{b}); !ok || text != b.Text {
		t.Fatalf("a group of one is not its caveat: %q %t", text, ok)
	}
	local := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", 4, 4, 40, 4)
	otherSource := testIntegrityCaveatForm(field, "delay_invalid", "/d.ftrace", 5, 5, 50, 0)
	otherField := testIntegrityCaveatForm(field, "iowait_invalid", "/c.ftrace", 6, 6, 60, 0)
	truncated := testIntegrityCaveatForm(TraceIntegrityCaveatBlockedReasonCandidateSetTruncated, "delay_invalid", "/c.ftrace", 7, 7, 70, 0)
	broken := c
	broken.Tail = "; other"
	sameKeyOtherTail := c
	sameKeyOtherTail.Tail = "; other"
	sameKeyOtherTail.Text = sameKeyOtherTail.Lead + sameKeyOtherTail.MarkerText + sameKeyOtherTail.Source + sameKeyOtherTail.Locus + sameKeyOtherTail.Tail
	recompose := func(f TraceIntegrityCaveatForm) TraceIntegrityCaveatForm {
		f.Text = f.Lead + f.MarkerText + f.Source + f.Locus + f.Tail
		return f
	}
	noFamilyA, noFamilyB := a, c
	noFamilyA.Group.Kind, noFamilyB.Group.Kind = "", ""
	noMarkerA, noMarkerB := a, c
	noMarkerA.MarkerText, noMarkerB.MarkerText = "", ""
	noMarkerA, noMarkerB = recompose(noMarkerA), recompose(noMarkerB)
	otherKey := c
	otherKey.Group.Kind = TraceIntegrityCaveatBlockedReasonCandidateSetTruncated
	otherLead := c
	otherLead.Lead = "blocked_reason_integrity_degraded=true; blocked_reason_projection_incomplete invalid=delay_invalid  "
	otherLead = recompose(otherLead)
	otherClause := c
	otherClause.Source = " source=/c.ftrace "
	otherClause = recompose(otherClause)
	for name, members := range map[string][]TraceIntegrityCaveatForm{
		"no family":                       {noFamilyA, noFamilyB},
		"no marker":                       {noMarkerA, noMarkerB},
		"equal spans, another family key": {a, otherKey},
		"one key with two leads":          {a, otherLead},
		"one key with two source clauses": {a, otherClause},
		"none":                            nil,
		"a source-local line":             {a, local},
		"another source":                  {a, otherSource},
		"another field list":              {a, otherField},
		"another family":                  {a, truncated},
		"spans not composing text":        {a, broken},
		"one key with two tails":          {a, sameKeyOtherTail},
		"a lone inconsistent caveat":      {broken},
	} {
		if text, ok := TraceIntegrityCaveatGroupText(members); ok {
			t.Errorf("%s: written as one group: %q", name, text)
		}
	}
	if local.Locus != fmt.Sprintf(" local_line=%d", 4) {
		t.Fatalf("fixture locus %q", local.Locus)
	}
}
