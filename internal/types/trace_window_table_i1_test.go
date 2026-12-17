package types

import (
	"strings"
	"testing"
)

// §391 increment 1 integration fix-up pins (types side).

// R-391-3 ②(b) (mutant own_x2first): the call-level capacity fact is stated
// on the query line of every stamped call a statement names, not only on the
// first; the capacity sentence is written once.
func TestI1IdentityStatementStatesEveryStampedCallOnItsOwnLine(t *testing.T) {
	records := identityTestLedger()
	StampTraceQueryCallCapacityTruncated(records[:2])
	StampTraceQueryCallCapacityTruncated(records[2:])
	s := NewAnswerRequestIdentity(records, nil)
	got := s.Statement(s.Record(func() {
		s.RowRef(records[0].ID, records[0].SourceRef)
		s.RowRef(records[2].ID, records[2].SourceRef)
	}))
	stated := 0
	for _, line := range strings.Split(got, "\n") {
		if !strings.HasPrefix(line, "- query_record=`") {
			continue
		}
		if !strings.HasSuffix(line, "; "+TraceQueryCallCapacityStampNote) {
			t.Errorf("a stamped call's query line does not state its fact: %s", line)
		}
		stated++
	}
	if stated != 2 {
		t.Fatalf("fixture: two stamped calls named, %d query lines:\n%s", stated, got)
	}
	if strings.Count(got, answerRequestIdentityStatementCapacityTeaching) != 1 {
		t.Fatalf("the capacity sentence must be written once:\n%s", got)
	}
}

// windowTableI1Pair returns two witnesses of one window table (two calls,
// one face member) for the guard pins.
func windowTableI1Pair() (ObservationRecord, ObservationRecord) {
	return windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5"),
		windowTableTestRecord("publication-b2", "top_running:1", "face-1", "5")
}

func windowTableI1Twins(a, b ObservationRecord) bool {
	return len(TraceWindowTableRecordTwinsFor(windowTableTestInput([]ObservationRecord{a}, []ObservationRecord{b}))) == 1
}

// CR-4: the record guard removes a witnessing call's locators structurally.
// A locator repeated inside another field is removed only as a whole
// occurrence; the tool-call, row-set and page refs are fields only and never
// erase content that spells them; refs that coincide in one witness and
// differ in the other are still locators; and the producer's typed carriers
// that serialization skips are compared.
func TestI1RecordGuardRemovesLocatorsStructurally(t *testing.T) {
	a, b := windowTableI1Pair()
	if !windowTableI1Twins(a, b) {
		t.Fatal("fixture: equal witnesses are twins")
	}
	// The publication scope as a whole token inside a field is a locator.
	wa, wb := a, b
	wa.Summary, wb.Summary = "seen in publication-a1", "seen in publication-b2"
	if !windowTableI1Twins(wa, wb) {
		t.Fatal("a field naming the witness's own publication is a locator difference only")
	}
	// Inside a longer word it is content.
	for _, spelled := range [][2]string{{"xpublication-a1", "xpublication-b2"}, {"publication-a1z", "publication-b2z"}} {
		la, lb := a, b
		la.Summary, lb.Summary = spelled[0], spelled[1]
		if windowTableI1Twins(la, lb) {
			t.Fatalf("a locator spelled inside a longer word (%q) was removed as a locator", spelled[0])
		}
	}
	// Short tool-call ids never erase content that spells them.
	for _, ids := range [][2]string{{"1", "2"}, {"q-left", "q-right"}} {
		ca, cb := a, b
		ca.SourceRef.ToolCallID, cb.SourceRef.ToolCallID = ids[0], ids[1]
		ca.Value, cb.Value = ids[0], ids[1]
		if windowTableI1Twins(ca, cb) {
			t.Fatalf("witnesses whose values differ (%q/%q) were twins because the values spell their tool-call ids", ids[0], ids[1])
		}
		ca.Value, cb.Value = a.Value, b.Value
		if !windowTableI1Twins(ca, cb) {
			t.Fatalf("witnesses differing only in their tool-call ids (%q/%q) are twins", ids[0], ids[1])
		}
	}
	// One witness's raw ref equals its payload ref; the other's differ.
	ra, rb := a, b
	ra.SourceRef.RawRef = ra.SourceRef.PayloadRef
	ra.Summary = "payload " + ra.SourceRef.PayloadRef + " raw " + ra.SourceRef.RawRef
	rb.Summary = "payload " + rb.SourceRef.PayloadRef + " raw " + rb.SourceRef.RawRef
	if ra.SourceRef.RawRef == rb.SourceRef.RawRef || rb.SourceRef.RawRef == rb.SourceRef.PayloadRef {
		t.Fatal("fixture: the refs must coincide in one witness only")
	}
	if !windowTableI1Twins(ra, rb) {
		t.Fatal("refs that coincide in one witness are still locators")
	}
	// Typed carriers that serialization skips are compared.
	subjects := func(r ObservationRecord, tid int) ObservationRecord {
		r.TraceRankSubjects = &TraceRankSubjects{Target: TraceThreadCoordinate{TID: 7}, Member: TraceThreadCoordinate{TID: tid}}
		return r
	}
	if !windowTableI1Twins(subjects(a, 11), subjects(b, 11)) {
		t.Fatal("equal rank subjects fold")
	}
	if windowTableI1Twins(subjects(a, 11), subjects(b, 12)) {
		t.Fatal("witnesses whose rank subjects differ were twins")
	}
	own := func(r ObservationRecord, account string) ObservationRecord {
		r.TraceOwnWorkAccount = &TraceOwnWorkAccountRef{Account: account, Part: "self"}
		return r
	}
	if windowTableI1Twins(own(a, "x"), own(b, "y")) {
		t.Fatal("witnesses whose own-work accounts differ were twins")
	}
	overlap := func(r ObservationRecord, cpu int) ObservationRecord {
		r.TracePriorityOverlap = &TraceRunnablePriorityOverlap{CPU: cpu}
		return r
	}
	if windowTableI1Twins(overlap(a, 1), overlap(b, 2)) {
		t.Fatal("witnesses whose priority overlaps differ were twins")
	}
	io := func(r ObservationRecord, line int) ObservationRecord {
		r.IORequestEndpoints = &TraceIORequestEndpoints{Family: "block", IssueLine: line}
		return r
	}
	if windowTableI1Twins(io(a, 1), io(b, 2)) {
		t.Fatal("witnesses whose IO request endpoints differ were twins")
	}
	caveat := func(r ObservationRecord, form TraceIntegrityCaveatForm) ObservationRecord {
		r.TraceIntegrityCaveatForms = []TraceIntegrityCaveatForm{form}
		return r
	}
	if windowTableI1Twins(caveat(a, TraceIntegrityCaveatForm{Text: "gap one"}), caveat(b, TraceIntegrityCaveatForm{Text: "gap two"})) {
		t.Fatal("witnesses whose integrity caveat forms differ were twins")
	}
}

// CR-5 (o08b): the table guard removes the witnessing call's publication
// scope where a table field repeats it, as a whole occurrence only.
func TestI1TableGuardRemovesThePublicationScopeAsAWholeOccurrence(t *testing.T) {
	a, b := windowTableI1Pair()
	input := windowTableTestInput([]ObservationRecord{a}, []ObservationRecord{b})
	folds := func(ta, tb RuntimeMeasurementTable) bool {
		return len(windowTableTestContract(input, ta, tb).TraceWindowTableRecordTwins()) == 1
	}
	ta, tb := windowTableTestTable(a, "1"), windowTableTestTable(b, "1")
	ta.Label, tb.Label = "rows of publication-a1", "rows of publication-b2"
	if !folds(ta, tb) {
		t.Fatal("a table field naming its own publication is a locator difference only")
	}
	for _, spelled := range [][2]string{{"xpublication-a1", "xpublication-b2"}, {"publication-a1z", "publication-b2z"}} {
		ta.Label, tb.Label = spelled[0], spelled[1]
		if folds(ta, tb) {
			t.Fatalf("a publication spelled inside a longer word (%q) was removed as a locator", spelled[0])
		}
	}
}
