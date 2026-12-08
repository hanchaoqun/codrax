package types

import (
	"reflect"
	"strings"
	"testing"
)

func windowTableTestRecord(scope, member, face string, value string) ObservationRecord {
	r := ObservationRecord{
		ID: "trace_query:" + scope + "#" + member, Origin: AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query",
		GroundingPolicy: ClaimGroundingHard, ProvenanceLane: ObservationProvenanceArtifactSpan,
		SourceRef: ObservationSourceRef{Kind: ObservationSourceRuntimeArtifact, Path: "/c/trace.ftrace", PayloadRef: "/p/" + scope + ".json",
			RawRef: "/r/" + scope, QueryScopeID: scope + ".json:query=" + scope + ":query_lines=0..0", QueryWindowKnown: true,
			QueryWindowStartTs: 1, QueryWindowEndTs: 2, QueryTargetPID: 7},
		Predicate: strings.SplitN(member, ":", 2)[0], Value: value, ObservedAt: "2026-12-06T00:00:0" + scope[len(scope)-1:] + "Z",
		SupportRefs: []string{"trace_query:" + scope + "#other"},
	}
	recs := MarkTraceWindowTableFace([]ObservationRecord{r}, face)
	SealTraceWindowTableIdentities(recs, TraceWindowIndexSlice{})
	return recs[0]
}

// windowTableTestTable is the table one record publishes, keyed as the
// provider keys it (the record's identity and the call's two locators).
func windowTableTestTable(r ObservationRecord, rows string) RuntimeMeasurementTable {
	scope, _, _ := traceWindowTablePublicationCoordinate(r.ID)
	return RuntimeMeasurementTable{ObservationID: r.ID, View: RuntimeMeasurementSummary, Label: "x", Columns: []string{"a"}, Rows: [][]string{{rows}},
		Notes: []string{"query " + r.SourceRef.QueryScopeID}, traceWindowTable: r.TraceWindowTableIdentity(), traceWindowTableCalls: [2]string{scope, r.SourceRef.QueryScopeID}}
}

func windowTableTestInput(calls ...[]ObservationRecord) ObservationLedgerInput {
	var input ObservationLedgerInput
	for _, records := range calls {
		input.ToolResults = append(input.ToolResults, ToolResult{ToolName: "trace_query", Success: true, Observations: records})
	}
	return input
}

func windowTableTestContract(input ObservationLedgerInput, tables ...RuntimeMeasurementTable) *RuntimeMeasurementContract {
	c := &RuntimeMeasurementContract{Tables: tables}
	c.windowTableTwins = decideTraceWindowTableTwins(input, c.Tables)
	return c
}

// The identity is computed from the producer's inputs: one face member on one
// window and index slice shares one identity across calls; another face,
// member, window or slice, or an unkeyed record, never does.
func TestTraceWindowTableIdentityKeysProducerInputs(t *testing.T) {
	a := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
	b := windowTableTestRecord("publication-b2", "top_running:1", "face-1", "5")
	if a.TraceWindowTableIdentity() == "" || a.TraceWindowTableIdentity() != b.TraceWindowTableIdentity() {
		t.Fatalf("one face member must share one identity: %q %q", a.TraceWindowTableIdentity(), b.TraceWindowTableIdentity())
	}
	otherFace := windowTableTestRecord("publication-d4", "top_running:1", "face-2", "5")
	otherMember := windowTableTestRecord("publication-e5", "top_running:2", "face-1", "5")
	window := windowTableTestRecord("publication-f6", "top_running:1", "face-1", "5")
	window.SourceRef.QueryWindowEndTs = 3
	recs := MarkTraceWindowTableFace([]ObservationRecord{window}, "face-1")
	SealTraceWindowTableIdentities(recs, TraceWindowIndexSlice{})
	window = recs[0]
	slice := windowTableTestRecord("publication-h8", "top_running:1", "face-1", "5")
	recs = MarkTraceWindowTableFace([]ObservationRecord{slice}, "face-1")
	SealTraceWindowTableIdentities(recs, TraceWindowIndexSlice{Windowed: true, TimeStart: 1, TimeEnd: 2})
	slice = recs[0]
	// Fix-up N-5 (c19): the producer's predicate is an input of its own: the
	// same member suffix under another predicate is another identity.
	predicate := windowTableTestRecord("publication-i9", "top_running:1", "face-1", "5")
	predicate.Predicate = "top_running_other"
	recs = MarkTraceWindowTableFace([]ObservationRecord{predicate}, "face-1")
	SealTraceWindowTableIdentities(recs, TraceWindowIndexSlice{})
	predicate = recs[0]
	for name, r := range map[string]ObservationRecord{"face": otherFace, "member": otherMember, "window": window, "slice": slice, "predicate": predicate} {
		if r.TraceWindowTableIdentity() == a.TraceWindowTableIdentity() {
			t.Fatalf("another %s is another identity", name)
		}
	}
	unmarked := []ObservationRecord{a}
	unmarked[0].traceWindowTable = nil
	SealTraceWindowTableIdentities(unmarked, TraceWindowIndexSlice{})
	if unmarked[0].TraceWindowTableIdentity() != "" {
		t.Fatalf("a record the producer did not mark stays unkeyed")
	}
}

// One decision (§391 B2): a later witness leaves the listings exactly when all
// its tables leave the offer. Equal records with an unequal table, unequal
// records with equal tables, or a witness whose record publishes no table
// where the first's does, stay listed and offered.
func TestTraceWindowTableDecisionFoldsRecordAndTablesTogether(t *testing.T) {
	a := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
	b := windowTableTestRecord("publication-b2", "top_running:1", "face-1", "5")
	input := windowTableTestInput([]ObservationRecord{a}, []ObservationRecord{b})
	c := windowTableTestContract(input, windowTableTestTable(a, "1"), windowTableTestTable(b, "1"))
	if twins := c.TraceWindowTableRecordTwins(); len(twins) != 1 || twins[b.ID] != a.ID {
		t.Fatalf("record twins = %v", twins)
	}
	if offer := c.Offer(); len(offer) != 1 || offer[0].ObservationID != a.ID {
		t.Fatalf("offer = %v", offer)
	}
	if kept := ObservationRecordsWithoutTraceWindowTableTwins([]ObservationRecord{a, b}, c.TraceWindowTableRecordTwins()); len(kept) != 1 || kept[0].ID != a.ID {
		t.Fatalf("the first witness represents the table: %v", kept)
	}

	// Equal records, unequal tables: neither side folds.
	c = windowTableTestContract(input, windowTableTestTable(a, "1"), windowTableTestTable(b, "2"))
	if twins, offer := c.TraceWindowTableRecordTwins(), c.Offer(); len(twins) != 0 || len(offer) != 2 {
		t.Fatalf("an unequal table keeps both witnesses: twins=%v offer=%d", twins, len(offer))
	}
	// Unequal records, equal tables: neither side folds.
	conflict := windowTableTestRecord("publication-c3", "top_running:1", "face-1", "6")
	c = windowTableTestContract(windowTableTestInput([]ObservationRecord{a}, []ObservationRecord{conflict}), windowTableTestTable(a, "1"), windowTableTestTable(conflict, "1"))
	if twins, offer := c.TraceWindowTableRecordTwins(), c.Offer(); len(twins) != 0 || len(offer) != 2 {
		t.Fatalf("an unequal record keeps both witnesses: twins=%v offer=%d", twins, len(offer))
	}
	// The later witness publishes no table where the first does.
	c = windowTableTestContract(input, windowTableTestTable(a, "1"))
	if twins := c.TraceWindowTableRecordTwins(); len(twins) != 0 {
		t.Fatalf("a witness without the table is not a twin: %v", twins)
	}
	// Records without any table are decided by the record guard alone.
	if twins := TraceWindowTableRecordTwinsFor(input); len(twins) != 1 || twins[b.ID] != a.ID {
		t.Fatalf("records without tables: %v", twins)
	}
	// A memo-served copy of the first witness (same id) is not a twin of it.
	memo := input
	memo.ToolResults = append(memo.ToolResults, ToolResult{ToolName: "trace_query", Success: true, ReusedFromRunMemo: true, Observations: []ObservationRecord{a}})
	if twins := TraceWindowTableRecordTwinsFor(memo); len(twins) != 1 || twins[b.ID] != a.ID {
		t.Fatalf("a memo copy of the representative: %v", twins)
	}
}

// §391 B2/N1: the call-level capacity stamp is typed producer provenance and
// a locator; the record-level fact written with the same key is content.
func TestTraceWindowTableCallCapacityStampIsATypedLocator(t *testing.T) {
	a := windowTableTestRecord("publication-a1", "io_latency:1", "face-1", "5")
	stamped := func(r ObservationRecord) ObservationRecord {
		recs := []ObservationRecord{r}
		StampTraceQueryCallCapacityTruncated(recs)
		return recs[0]
	}
	// The later call also publishes a record of its own (no identity) that
	// carries its stamp, so the once-per-call rule never decides below.
	keep := windowTableTestRecord("publication-b2", "rank:1", "", "9")
	decide := func(first, later ObservationRecord) map[string]string {
		return TraceWindowTableRecordTwinsFor(windowTableTestInput([]ObservationRecord{first}, []ObservationRecord{later, stamped(keep)}))
	}
	b := windowTableTestRecord("publication-b2", "io_latency:1", "face-1", "5")
	if twins := decide(a, stamped(b)); len(twins) != 1 || twins[b.ID] != a.ID {
		t.Fatalf("the call's stamp is a locator: %v", twins)
	}
	if notes, ok := stamped(b).RichNotesWithoutTraceQueryCallCapacityStamp(); !ok || len(notes) != 0 {
		t.Fatalf("stamp removal = %v %v", notes, ok)
	}

	// The record-level fact is content: with it only on one side, no twin.
	overflow := b
	overflow.RichNotes = []string{TraceNoteKeyCapacityTruncated + "=true"}
	if twins := decide(a, overflow); len(twins) != 0 {
		t.Fatalf("a record-level capacity fact is content: %v", twins)
	}
	// Both: the content fact stays, only the typed stamp is a locator.
	contentA := a
	contentA.RichNotes = []string{TraceNoteKeyCapacityTruncated + "=true"}
	if twins := decide(contentA, stamped(overflow)); len(twins) != 1 {
		t.Fatalf("content fact + stamp vs content fact: %v", twins)
	}
	if notes, ok := stamped(overflow).RichNotesWithoutTraceQueryCallCapacityStamp(); !ok || len(notes) != 1 || notes[0] != TraceNoteKeyCapacityTruncated+"=true" {
		t.Fatalf("only the stamp is removed, never the record-level fact: %v", notes)
	}
	// The stamp's text without typed provenance (a restored record) is content.
	if twins := decide(a, overflow); len(twins) != 0 {
		t.Fatalf("untyped stamp text is content: %v", twins)
	}
	// A record whose recorded position no longer holds the stamp is refused.
	moved := stamped(b)
	moved.RichNotes = append([]string{"other=1"}, moved.RichNotes...)
	if _, ok := moved.RichNotesWithoutTraceQueryCallCapacityStamp(); ok {
		t.Fatalf("a displaced stamp must be reported inconsistent")
	}
	if twins := decide(a, moved); len(twins) != 0 {
		t.Fatalf("an inconsistent record is never a twin: %v", twins)
	}
	// A decoration that dropped every note leaves nothing to remove.
	dropped := stamped(b)
	dropped.RichNotes = nil
	if notes, ok := dropped.RichNotesWithoutTraceQueryCallCapacityStamp(); !ok || notes != nil {
		t.Fatalf("dropped notes: %v %v", notes, ok)
	}
}

// The call-level truncation fact stays visible once per call: when every
// stamped record of a call would fold, its first stamped record stays.
func TestTraceWindowTableCallCapacityStampStaysVisibleOncePerCall(t *testing.T) {
	a1 := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
	a2 := windowTableTestRecord("publication-a1", "top_running:2", "face-1", "6")
	later := []ObservationRecord{
		windowTableTestRecord("publication-b2", "top_running:1", "face-1", "5"),
		windowTableTestRecord("publication-b2", "top_running:2", "face-1", "6"),
	}
	StampTraceQueryCallCapacityTruncated(later)
	twins := TraceWindowTableRecordTwinsFor(windowTableTestInput([]ObservationRecord{a1, a2}, later))
	if len(twins) != 1 || twins[later[1].ID] != a2.ID {
		t.Fatalf("the call's first stamped record must stay listed: %v", twins)
	}
	// An unstamped call folds entirely.
	unstamped := []ObservationRecord{
		windowTableTestRecord("publication-c3", "top_running:1", "face-1", "5"),
		windowTableTestRecord("publication-c3", "top_running:2", "face-1", "6"),
	}
	if twins := TraceWindowTableRecordTwinsFor(windowTableTestInput([]ObservationRecord{a1, a2}, unstamped)); len(twins) != 2 {
		t.Fatalf("unstamped twins: %v", twins)
	}
}

// §391 N3: the table guard compares every private presentation qualification
// by content, with only the witnessing call's locators removed.
func TestTraceWindowTableTableGuardComparesQualificationContent(t *testing.T) {
	a := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
	b := windowTableTestRecord("publication-b2", "top_running:1", "face-1", "5")
	input := windowTableTestInput([]ObservationRecord{a}, []ObservationRecord{b})
	folds := func(ta, tb RuntimeMeasurementTable) bool {
		return len(windowTableTestContract(input, ta, tb).TraceWindowTableRecordTwins()) == 1
	}
	base := func(r ObservationRecord) RuntimeMeasurementTable { return windowTableTestTable(r, "1") }
	if !folds(base(a), base(b)) {
		t.Fatal("equal tables fold")
	}
	coverage := func(r ObservationRecord, claim string) RuntimeMeasurementTable {
		t := base(r)
		t.coverageScope = &runtimeMeasurementCoverageScope{predicate: "top_running", query: r.SourceRef.QueryScopeID, claimKey: claim, path: "/c/trace.ftrace", windowStart: 1, windowEnd: 2, windowKnown: true, targetPID: 7}
		return t
	}
	if !folds(coverage(a, "k"), coverage(b, "k")) {
		t.Fatal("coverage scopes differing only by their own query scope fold")
	}
	if folds(coverage(a, "k"), coverage(b, "other")) {
		t.Fatal("a coverage scope differing in content is refused")
	}
	if folds(coverage(a, "k"), base(b)) {
		t.Fatal("coverage on one side only is refused")
	}
	foreign := coverage(b, "k")
	foreign.coverageScope.query = "another-call:query=x"
	if folds(coverage(a, "k"), foreign) {
		t.Fatal("a coverage scope naming another call's query is content")
	}
	source := func(r ObservationRecord, role string, sealed bool) RuntimeMeasurementTable {
		t := base(r)
		t.nativeSourcePresentation = &runtimeMeasurementSourcePresentation{original: "/c/trace.ftrace", queryPath: "/c/trace.ftrace", generation: "g1", role: role}
		if sealed {
			t.nativeSourcePresentation.digest = runtimeSamplingDigest(t)
		} else {
			t.nativeSourcePresentation.digest = "stale"
		}
		return t
	}
	if !folds(source(a, "primary", true), source(b, "primary", true)) {
		t.Fatal("source presentations sealing their own tables fold")
	}
	if folds(source(a, "primary", true), source(b, "comparison", true)) {
		t.Fatal("a source presentation differing in role is refused")
	}
	if folds(source(a, "primary", true), source(b, "primary", false)) {
		t.Fatal("a seal that does not seal its table is refused")
	}
	sealed := func(r ObservationRecord, ok bool) RuntimeMeasurementTable {
		t := base(r)
		t.nativeResourceFactsDigest = runtimeSamplingDigest(t)
		if !ok {
			t.nativeResourceFactsDigest = "stale"
		}
		return t
	}
	if !folds(sealed(a, true), sealed(b, true)) || folds(sealed(a, true), sealed(b, false)) || folds(sealed(a, true), base(b)) {
		t.Fatal("fact seals compare as sealing their own table")
	}
	identity := func(r ObservationRecord, key string) RuntimeMeasurementTable {
		t := base(r)
		t.nativeFactIdentity = key
		return t
	}
	if !folds(identity(a, "measurement:1"), identity(b, "measurement:1")) || folds(identity(a, "measurement:1"), identity(b, "measurement:2")) {
		t.Fatal("fact identities compare verbatim")
	}
	population := func(r ObservationRecord, query string) RuntimeMeasurementTable {
		t := base(r)
		t.View = RuntimeMeasurementMembers
		t.DisplayPopulation = &RuntimeMeasurementDisplayPopulation{QueryScopeID: query, RowIDs: []string{"r1"}, MatchedRows: 1}
		t.nativeTraceDisplayPopulation = true
		return t
	}
	if !folds(population(a, a.SourceRef.QueryScopeID), population(b, b.SourceRef.QueryScopeID)) {
		t.Fatal("display populations scoped to their own query fold")
	}
	if folds(population(a, a.SourceRef.QueryScopeID), population(b, "another-call:query=x")) {
		t.Fatal("a display population naming another query is content")
	}
	event := func(r ObservationRecord, excluded int) RuntimeMeasurementTable {
		t := base(r)
		t.nativeEventRequestExcluded = excluded
		return t
	}
	if folds(event(a, 1), event(b, 2)) {
		t.Fatal("event exclusion counts are content")
	}
}

// The offer lists one selector per identity and view; the binding universe
// keeps every witness, so a citation of either call's selector still binds,
// and an explorer-selected later witness resolves to the offered receipt.
func TestRuntimeMeasurementOfferListsOneSelectorPerTableIdentity(t *testing.T) {
	a := windowTableTestRecord("publication-a1", "scheduler_concurrency:1", "face-1", "5")
	b := windowTableTestRecord("publication-b2", "scheduler_concurrency:1", "face-1", "5")
	d := windowTableTestRecord("publication-d4", "scheduler_concurrency:1", "face-1", "6")
	input := windowTableTestInput([]ObservationRecord{a}, []ObservationRecord{b}, []ObservationRecord{d})
	first, second, different := windowTableTestTable(a, "1"), windowTableTestTable(b, "1"), windowTableTestTable(d, "2")
	c := windowTableTestContract(input, first, second, different)
	offer := c.Offer()
	if len(offer) != 2 || offer[0].ObservationID != a.ID || offer[1].ObservationID != d.ID {
		t.Fatalf("offer = %v", offer)
	}
	if len(c.Choices()) != 3 {
		t.Fatalf("Choices keeps every witness")
	}
	receipt := AnswerRuntimeMeasurementReceipt{ObservationID: b.ID, View: RuntimeMeasurementSummary}
	if !BindRuntimeMeasurementReceipt(&receipt, c) || receipt.BoundTable.ObservationID != b.ID {
		t.Fatalf("a twin's own selector must still bind to its own table")
	}
	if id, view := c.OfferedSelector(b.ID, RuntimeMeasurementSummary); id != a.ID || view != RuntimeMeasurementSummary {
		t.Fatalf("offered selector = %s %s", id, view)
	}
	if id, _ := c.OfferedSelector(d.ID, RuntimeMeasurementSummary); id != d.ID {
		t.Fatalf("an offered selector maps to itself")
	}
	offered, ok := c.OfferedReceipt(receipt)
	if !ok || offered.ObservationID != a.ID || offered.BoundTable == nil || offered.BoundTable.ObservationID != a.ID {
		t.Fatalf("offered receipt = %+v %v", offered, ok)
	}
	if clone := c.Clone(); len(clone.Offer()) != 2 {
		t.Fatalf("a clone keeps the decision")
	}
}

// Native retention keeps the live row's identity and its typed call stamp;
// JSON never carries either.
func TestTraceWindowTableIdentitySurvivesNativeRetentionOnly(t *testing.T) {
	recs := []ObservationRecord{windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")}
	StampTraceQueryCallCapacityTruncated(recs)
	a := recs[0]
	frozen := freezeNativeFact(ToolResult{ToolName: "trace_query", Success: true, Observations: []ObservationRecord{a}}, &runtimeCurrentQueryCensus{})
	if frozen == nil {
		t.Fatal("not frozen")
	}
	restored, ok := frozen.result()
	if !ok || restored.Observations[0].TraceWindowTableIdentity() != a.TraceWindowTableIdentity() || !restored.Observations[0].TraceQueryCallCapacityStamped() {
		t.Fatalf("native retention dropped the identity or the call stamp")
	}
	if strings.Contains(frozen.encoded, a.TraceWindowTableIdentity()) {
		t.Fatalf("the identity must not be serialized")
	}
}

// Fix-up N-3: the typed window-table identity is decision input, not a
// published fact. Two publications of one observation that agree on every
// fact coalesce as one — whichever carries the seal (a live result and a copy
// of it without the private identity, in either order), and also under two
// different seals — so a sealed window table is neither withheld nor listed
// twice.
func TestTraceWindowTableIdentityIsNotACoalescedFact(t *testing.T) {
	r := windowTableTestRecord("publication-a1", "scheduler_concurrency:1", "face-1", "5")
	live := RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef, Tables: []RuntimeMeasurementTable{windowTableTestTable(r, "5")}}
	if live.Tables[0].traceWindowTable == "" {
		t.Fatal("fixture: the live table is not sealed")
	}
	copied := live
	copied.Tables = []RuntimeMeasurementTable{live.Tables[0].Clone()}
	copied.Tables[0].traceWindowTable, copied.Tables[0].traceWindowTableCalls = "", [2]string{}
	resealed := live
	resealed.Tables = []RuntimeMeasurementTable{live.Tables[0].Clone()}
	resealed.Tables[0].traceWindowTable = "window-table:other"
	for name, pair := range map[string][2]RuntimeMeasurementPublication{"live+copy": {live, copied}, "copy+live": {copied, live}, "two seals": {live, resealed}} {
		got := coalesceRuntimeMeasurementPublications(pair[:])
		if len(got) != 1 || got[0].ObservationID != r.ID || !reflect.DeepEqual(got[0].Rows, live.Tables[0].Rows) {
			t.Fatalf("%s: one publication's identical facts are withheld or duplicated: %d tables", name, len(got))
		}
	}
	other := copied
	other.Tables = []RuntimeMeasurementTable{copied.Tables[0].Clone()}
	other.Tables[0].Rows = [][]string{{"6"}}
	if got := coalesceRuntimeMeasurementPublications([]RuntimeMeasurementPublication{live, other}); len(got) != 0 {
		t.Fatalf("a conflicting fact must still withhold the observation: %d tables", len(got))
	}
}

// An empty face leaves a record unkeyed, also over an earlier mark.
func TestTraceWindowTableEmptyFaceLeavesTheRecordUnkeyed(t *testing.T) {
	if r := windowTableTestRecord("publication-a1", "top_running:1", "", "5"); r.TraceWindowTableIdentity() != "" {
		t.Fatalf("an empty face must leave the record unkeyed")
	}
	recs := MarkTraceWindowTableFace([]ObservationRecord{windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")}, "")
	SealTraceWindowTableIdentities(recs, TraceWindowIndexSlice{})
	if recs[0].TraceWindowTableIdentity() != "" {
		t.Fatalf("an empty face replaces an earlier mark")
	}
}

// The record guard refuses, never assumes: two witnesses whose stamp positions
// no longer hold the stamp are not twins even when everything else is equal.
// The dispatch lane and the capture time are the call's, not the record's.
func TestTraceWindowTableRecordGuardRefusesInconsistentWitnessesAndIgnoresTheCallsLane(t *testing.T) {
	displaced := func(r ObservationRecord) ObservationRecord {
		recs := []ObservationRecord{r}
		StampTraceQueryCallCapacityTruncated(recs)
		recs[0].RichNotes = append([]string{"other=1"}, recs[0].RichNotes...)
		return recs[0]
	}
	a := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
	b := windowTableTestRecord("publication-b2", "top_running:1", "face-1", "5")
	// Each call also publishes an unkeyed stamped record, so the
	// once-per-call rule never decides here.
	keepA := windowTableTestRecord("publication-a1", "rank:1", "", "9")
	keepB := windowTableTestRecord("publication-b2", "rank:1", "", "9")
	stamped := func(r ObservationRecord) ObservationRecord {
		recs := []ObservationRecord{r}
		StampTraceQueryCallCapacityTruncated(recs)
		return recs[0]
	}
	if twins := TraceWindowTableRecordTwinsFor(windowTableTestInput([]ObservationRecord{displaced(a), stamped(keepA)}, []ObservationRecord{displaced(b), stamped(keepB)})); len(twins) != 0 {
		t.Fatalf("inconsistent witnesses are never twins: %v", twins)
	}
	if a.ObservedAt == b.ObservedAt {
		t.Fatal("fixture: the two calls must differ in capture time")
	}
	supplement := b
	supplement.SystemSupplement = true
	input := windowTableTestInput([]ObservationRecord{a})
	input.SystemTraceSupplementResults = []ToolResult{{ToolName: "trace_query", Success: true, Observations: []ObservationRecord{supplement}}}
	if twins := TraceWindowTableRecordTwinsFor(input); len(twins) != 1 || twins[b.ID] != a.ID {
		t.Fatalf("a system supplement witness of the same table is a twin: %v", twins)
	}
}

// The tables of two witnesses compare one to one: the same count, the same
// views, the same typed table identity, equal by the table guard.
func TestTraceWindowTableDecisionComparesEveryTableOfBothWitnesses(t *testing.T) {
	a := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
	b := windowTableTestRecord("publication-b2", "top_running:1", "face-1", "5")
	input := windowTableTestInput([]ObservationRecord{a}, []ObservationRecord{b})
	folds := func(tables ...RuntimeMeasurementTable) bool {
		return len(windowTableTestContract(input, tables...).TraceWindowTableRecordTwins()) == 1
	}
	ta, tb := windowTableTestTable(a, "1"), windowTableTestTable(b, "1")
	if !folds(ta, tb) {
		t.Fatal("equal tables fold")
	}
	extra := windowTableTestTable(b, "1")
	extra.View = RuntimeMeasurementMembers
	if folds(ta, tb, extra) {
		t.Fatal("a later witness publishing one more table is not a twin")
	}
	// The view is part of the table (fix-up N-5): a witness whose table
	// differs only in its view is not a twin. The table guard encodes the
	// view; the view comparison before it is a shortcut.
	otherView := tb
	otherView.View = RuntimeMeasurementMembers
	if folds(ta, otherView) {
		t.Fatal("a table of another view is not a twin")
	}
	otherIdentity := tb
	otherIdentity.traceWindowTable = "window-table:other"
	if folds(ta, otherIdentity) {
		t.Fatal("tables of another typed identity are never twins")
	}
	unkeyedA, unkeyedB := ta, tb
	unkeyedA.traceWindowTable, unkeyedB.traceWindowTable = "", ""
	if folds(unkeyedA, unkeyedB) {
		t.Fatal("unkeyed tables are never twins")
	}
}

// The seal keys only a fresh publication coordinate with a predicate: a marked
// record whose id names no member of a call, or without a predicate, stays
// unkeyed and so never folds.
func TestTraceWindowTableSealKeysOnlyPublicationCoordinates(t *testing.T) {
	for name, id := range map[string]string{"no member": "trace_query:publication-a1", "no scope": "trace_query:#top_running:1", "other producer": "trace_catalog:publication-a1#top_running:1"} {
		r := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
		r.ID = id
		recs := MarkTraceWindowTableFace([]ObservationRecord{r}, "face-1")
		SealTraceWindowTableIdentities(recs, TraceWindowIndexSlice{})
		if recs[0].TraceWindowTableIdentity() != "" {
			t.Fatalf("%s: a record without a publication coordinate must stay unkeyed", name)
		}
	}
	r := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
	r.Predicate = ""
	recs := MarkTraceWindowTableFace([]ObservationRecord{r}, "face-1")
	SealTraceWindowTableIdentities(recs, TraceWindowIndexSlice{})
	if recs[0].TraceWindowTableIdentity() != "" {
		t.Fatal("a record without a predicate must stay unkeyed")
	}
}

// The decision reads the calls the offer reads: a failed call's records are
// no witnesses, so they never displace a later successful witness.
func TestTraceWindowTableDecisionReadsOnlySuccessfulCalls(t *testing.T) {
	a := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
	b := windowTableTestRecord("publication-b2", "top_running:1", "face-1", "5")
	input := windowTableTestInput([]ObservationRecord{a}, []ObservationRecord{b})
	input.ToolResults[0].Success = false
	// Both records carry an equal table, so only the call's failure keeps the
	// failed record from representing the successful one.
	c := windowTableTestContract(input, windowTableTestTable(a, "1"), windowTableTestTable(b, "1"))
	offeredB := false
	for _, table := range c.Offer() {
		offeredB = offeredB || table.ObservationID == b.ID
	}
	if twins := c.TraceWindowTableRecordTwins(); len(twins) != 0 || !offeredB {
		t.Fatalf("a failed call's record represented a successful one: twins=%v offer=%v", twins, c.Offer())
	}
	other := input
	other.ToolResults = append([]ToolResult(nil), input.ToolResults...)
	other.ToolResults[0] = ToolResult{ToolName: "trace_catalog", Success: true, Observations: []ObservationRecord{a}}
	if twins := TraceWindowTableRecordTwinsFor(other); len(twins) != 0 {
		t.Fatalf("another tool's records are no witnesses: %v", twins)
	}
}

// §391 T2 (R-391-2 ③ N-8): inside one request scope every read of the agent's
// twin decision is the decision the scope's first read made; the scope's end
// restores the scope it replaced, and outside a scope every read decides
// afresh. Each read is the caller's own copy.
func TestTraceWindowTableTwinsAreDecidedOncePerRequestScope(t *testing.T) {
	a := windowTableTestRecord("publication-a1", "top_running:1", "face-1", "5")
	b := windowTableTestRecord("publication-b2", "top_running:1", "face-1", "5")
	one := []ToolResult{{ToolName: "trace_query", Success: true, Observations: []ObservationRecord{a}}}
	both := append(append([]ToolResult(nil), one...), ToolResult{ToolName: "trace_query", Success: true, Observations: []ObservationRecord{b}})
	ctx := &AgentContext{Mutable: NewMutableState("t12")}
	ctx.Mutable.SetTurnAArtifacts(TurnAArtifacts{ToolResults: one})

	outerEnd := DecideTraceWindowTableTwinsOncePerRequest(ctx)
	if twins := TraceWindowTableRecordTwinsForAgentContext(ctx); len(twins) != 0 {
		t.Fatalf("one witness: %v", twins)
	}
	ctx.Mutable.SetTurnAArtifacts(TurnAArtifacts{ToolResults: both})
	if twins := TraceWindowTableRecordTwinsForAgentContext(ctx); len(twins) != 0 {
		t.Fatalf("a request scope reads its first decision: %v", twins)
	}
	innerEnd := DecideTraceWindowTableTwinsOncePerRequest(ctx)
	twins := TraceWindowTableRecordTwinsForAgentContext(ctx)
	if len(twins) != 1 || twins[b.ID] != a.ID {
		t.Fatalf("a new scope decides afresh: %v", twins)
	}
	twins[a.ID] = b.ID
	delete(twins, b.ID)
	if again := TraceWindowTableRecordTwinsForAgentContext(ctx); len(again) != 1 || again[b.ID] != a.ID {
		t.Fatalf("a read is the caller's copy: %v", again)
	}
	innerEnd()
	if twins := TraceWindowTableRecordTwinsForAgentContext(ctx); len(twins) != 0 {
		t.Fatalf("an ended scope restores the scope it replaced: %v", twins)
	}
	outerEnd()
	if ctx.traceWindowTableTwins != nil {
		t.Fatal("the outermost end leaves no scope open")
	}
	if twins := TraceWindowTableRecordTwinsForAgentContext(ctx); len(twins) != 1 || twins[b.ID] != a.ID {
		t.Fatalf("outside a scope every read decides afresh: %v", twins)
	}
	ctx.Mutable.SetTurnAArtifacts(TurnAArtifacts{ToolResults: one})
	if twins := TraceWindowTableRecordTwinsForAgentContext(ctx); len(twins) != 0 {
		t.Fatalf("outside a scope every read decides afresh: %v", twins)
	}
	DecideTraceWindowTableTwinsOncePerRequest(nil)()
	if TraceWindowTableRecordTwinsForAgentContext(nil) != nil {
		t.Fatal("no context, no decision")
	}
}
