package types

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// HMC §378 RE-B1 (R-378-7 §3 (cap), (unit)): the answer request's identity
// table names a capture by its trace file's name only where the record's
// addressable Path is that capture, states each trace file and query record
// once, and spells nothing outside a recorded render or after the stated set.

const (
	identityTestCapture = "/captures/device-a/cold-start.ftrace"
	identityTestLabel   = "cold-start.ftrace"
	identityTestPubA    = "trace_query:publication-aaaa"
	identityTestPubB    = "trace_query:publication-bbbb"
)

func identityTestRecord(id, path, identity string, payload, raw, scope string) ObservationRecord {
	return ObservationRecord{ID: id, Origin: AnswerEvidenceOriginRuntimeArtifact, SourceRef: ObservationSourceRef{
		Kind: ObservationSourceRuntimeArtifact, Path: path, CaptureIdentityPath: identity, ToolCallID: "trace_query[0]",
		PayloadRef: payload, RawRef: raw, QueryScopeID: scope,
	}}
}

func identityTestLedger() []ObservationRecord {
	return []ObservationRecord{
		identityTestRecord(identityTestPubA+"#root_cause_rank:1", identityTestCapture, identityTestCapture, "/blob/result-a.json", "/blob/summary-a.txt", "result-a.json:query=1"),
		identityTestRecord(identityTestPubA+"#root_cause_rank:2", identityTestCapture, "", "/blob/result-a.json", "/blob/summary-a.txt", "result-a.json:query=1"),
		identityTestRecord(identityTestPubB+"#thread_state:1", identityTestCapture, identityTestCapture, "/blob/result-b.json", "/blob/result-b.json", "result-b.json:query=2"),
	}
}

func TestAnswerRequestIdentityNamesACaptureByItsFileNameOnlyWhereThePathIsThatCapture(t *testing.T) {
	cases := []struct {
		name    string
		records []ObservationRecord
		names   func(string, string) bool
		want    bool
	}{
		{"path is its own capture", identityTestLedger(), nil, true},
		{"identity empty", []ObservationRecord{identityTestRecord(identityTestPubA+"#x:1", identityTestCapture, "", "", "", "")}, nil, true},
		{"materialised attachment: the path is a blob of another capture", []ObservationRecord{
			identityTestRecord(identityTestPubA+"#x:1", "/work/attached_trace.txt", identityTestCapture, "", "", "")}, nil, false},
		{"one path behind two captures (bundle)", []ObservationRecord{
			identityTestRecord(identityTestPubA+"#x:1", "/captures/bundle.tracebundle.json", "/captures/one.ftrace", "", "", ""),
			identityTestRecord(identityTestPubA+"#x:2", "/captures/bundle.tracebundle.json", "/captures/two.ftrace", "", "", "")}, nil, false},
		{"two captures with one file name", []ObservationRecord{
			identityTestRecord(identityTestPubA+"#x:1", identityTestCapture, "", "", "", ""),
			identityTestRecord(identityTestPubB+"#x:1", "/captures/device-b/cold-start.ftrace", "", "", "", "")}, nil, false},
		{"the file name also names another file", identityTestLedger(), func(name, _ string) bool { return name == identityTestLabel }, false},
		{"a reserved artifact name", []ObservationRecord{identityTestRecord(identityTestPubA+"#x:1", "/captures/attached_trace.txt", "", "", "", "")}, nil, false},
		{"a bare file name saves nothing", []ObservationRecord{identityTestRecord(identityTestPubA+"#x:1", identityTestLabel, "", "", "", "")}, nil, false},
		{"one capture written two ways", []ObservationRecord{
			identityTestRecord(identityTestPubA+"#x:1", identityTestCapture, "", "", "", ""),
			identityTestRecord(identityTestPubB+"#x:1", "/captures/device-a/../device-a/cold-start.ftrace", "", "", "", "")}, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewAnswerRequestIdentity(tc.records, tc.names)
			var got string
			uses := s.Record(func() { got = s.Capture(tc.records[0].SourceRef.Path) })
			if compacted := got != tc.records[0].SourceRef.Path; compacted != tc.want {
				t.Fatalf("Capture(%q) = %q; compacted=%t, want %t", tc.records[0].SourceRef.Path, got, compacted, tc.want)
			}
			if tc.want && (got != identityTestLabel || uses.Labels[identityTestLabel] != 1 || uses.CaptureFields != 1) {
				t.Fatalf("compacted to %q with uses %+v", got, uses)
			}
			if !tc.want && !uses.Empty() {
				t.Fatalf("a kept path recorded uses %+v", uses)
			}
		})
	}
}

func TestAnswerRequestIdentityWritesNothingCompactOutsideARecordedRenderOrBeyondWhatWasStated(t *testing.T) {
	other := identityTestRecord("trace_query:publication-cccc#x:1", "/captures/device-b/warm-start.ftrace", "", "", "", "")
	s := NewAnswerRequestIdentity(append(identityTestLedger(), other), nil)
	if got := s.Capture(identityTestCapture); got != identityTestCapture {
		t.Fatalf("outside a recorded render the path must stay whole, got %q", got)
	}
	if ref := s.RowRef(identityTestPubA+"#root_cause_rank:1", identityTestLedger()[0].SourceRef); ref.PayloadRef == "" {
		t.Fatal("outside a recorded render a row keeps its stored result")
	}
	var nilTable *AnswerRequestIdentity
	if nilTable.Capture(identityTestCapture) != identityTestCapture || nilTable.Selector("artifact_spans="+identityTestCapture+":1-2[trace_seconds]") == "" {
		t.Fatal("a nil table returns every value unchanged")
	}
	// The plan states only the capture; the query records stay unstated.
	stated := s.Record(func() { s.Capture(identityTestCapture) })
	s.Freeze(stated)
	if got := s.Capture(identityTestCapture); got != identityTestLabel {
		t.Fatalf("after the freeze a stated capture is named by its file name everywhere, got %q", got)
	}
	if got := s.Capture(other.SourceRef.Path); got != other.SourceRef.Path {
		t.Fatalf("after the freeze an unstated capture keeps its path, got %q", got)
	}
	ref := s.RowRef(identityTestPubA+"#root_cause_rank:1", identityTestLedger()[0].SourceRef)
	if ref.PayloadRef == "" || ref.QueryScopeID == "" || ref.Path != identityTestLabel {
		t.Fatalf("after the freeze an unstated query record keeps its fields, a stated capture its name: %+v", ref)
	}
	if after := s.Record(func() { s.Capture(identityTestCapture) }); !after.Empty() {
		t.Fatalf("a frozen table records nothing more: %+v", after)
	}
	if files := s.StatedTraceFiles(); !reflect.DeepEqual(files, map[string]string{identityTestLabel: identityTestCapture}) {
		t.Fatalf("stated trace files = %v", files)
	}
}

func TestAnswerRequestIdentityLeavesAStoredRecordOnlyToTheRecordTheRowBelongsTo(t *testing.T) {
	records := identityTestLedger()
	s := NewAnswerRequestIdentity(records, nil)
	var row, foreign, idless, ambiguous ObservationSourceRef
	var named, ambiguousNamed string
	uses := s.Record(func() {
		row = s.RowRef(records[0].ID, records[0].SourceRef)
		// The id names publication A but the reference is B's record.
		foreign = s.RowRef(records[0].ID, records[2].SourceRef)
		idless, named = s.IdlessRef(records[2].SourceRef)
	})
	if row.PayloadRef != "" || row.RawRef != "" || row.QueryScopeID != "" || row.ToolCallID != "trace_query[0]" || row.Path != identityTestLabel {
		t.Fatalf("own row: %+v", row)
	}
	if foreign.PayloadRef == "" || foreign.QueryScopeID == "" {
		t.Fatalf("a row whose reference is not its own record keeps it: %+v", foreign)
	}
	if named != identityTestPubB || idless.PayloadRef != "" {
		t.Fatalf("an id-less row names the one record it equals: %q %+v", named, idless)
	}
	if uses.Queries[identityTestPubA] != 1 || uses.Queries[identityTestPubB] != 1 || uses.IdlessRows != 1 {
		t.Fatalf("uses %+v", uses)
	}
	// Two publications with one stored record: an id-less row cannot say which.
	twin := identityTestRecord(identityTestPubB+"#thread_state:1", identityTestCapture, "", "/blob/result-a.json", "/blob/summary-a.txt", "result-a.json:query=1")
	s2 := NewAnswerRequestIdentity(append(identityTestLedger()[:2], twin), nil)
	s2.Record(func() { ambiguous, ambiguousNamed = s2.IdlessRef(twin.SourceRef) })
	if ambiguousNamed != "" || ambiguous.PayloadRef == "" {
		t.Fatalf("an ambiguous id-less row keeps its stored record: %q %+v", ambiguousNamed, ambiguous)
	}
	// A publication whose records disagree is not stated at all.
	split := identityTestRecord(identityTestPubA+"#root_cause_rank:3", identityTestCapture, "", "/blob/other.json", "/blob/summary-a.txt", "result-a.json:query=1")
	s3 := NewAnswerRequestIdentity(append(identityTestLedger(), split), nil)
	var kept ObservationSourceRef
	s3.Record(func() { kept = s3.RowRef(records[0].ID, records[0].SourceRef) })
	if kept.PayloadRef == "" {
		t.Fatal("a publication whose records carry different stored records keeps every row's fields")
	}
	if receipt := s3.Receipt(AnswerRequestIdentityUses{}, 0); receipt.QueryRecordsNotUniform != 1 || receipt.QueryRecordsTotal != 2 {
		t.Fatalf("receipt %+v", receipt)
	}
}

func TestAnswerRequestIdentitySelectorKeepsAnyShapeOtherThanTheExactSpanGrammar(t *testing.T) {
	s := NewAnswerRequestIdentity(identityTestLedger(), nil)
	exact := "artifact_spans=" + identityTestCapture + ":10-20[trace_seconds]," + identityTestCapture + ":30-40[trace_seconds];thread=1"
	for _, keep := range []string{
		"artifact_spans=" + identityTestCapture + "[trace_seconds]",
		"artifact_spans=" + identityTestCapture + ":10-20",
		"artifact_spans=/other/file.ftrace:10-20[trace_seconds]",
		"artifact_spans=" + identityTestCapture + ":10-20[trace_seconds],/other/file.ftrace:1-2[trace_seconds]",
		"thread=" + identityTestCapture,
	} {
		var got string
		s.Record(func() { got = s.Selector(keep) })
		if got != keep {
			t.Fatalf("Selector(%q) = %q, want it unchanged", keep, got)
		}
	}
	var got string
	uses := s.Record(func() { got = s.Selector(exact) })
	want := "artifact_spans=" + identityTestLabel + ":10-20[trace_seconds]," + identityTestLabel + ":30-40[trace_seconds];thread=1"
	if got != want || uses.SelectorFields != 1 || uses.CaptureFields != 2 {
		t.Fatalf("Selector = %q (uses %+v), want %q", got, uses, want)
	}
}

func TestAnswerRequestIdentityStatementStatesExactlyWhatWasUsedInLedgerOrder(t *testing.T) {
	records := identityTestLedger()
	s := NewAnswerRequestIdentity(records, nil)
	uses := s.Record(func() {
		s.RowRef(records[2].ID, records[2].SourceRef)
		s.CaptureSpan(identityTestCapture + ":12-14")
	})
	statement := s.Statement(uses)
	lines := strings.Split(strings.TrimSpace(statement), "\n")
	if len(lines) != 5 || lines[0] != AnswerRequestIdentityStatementHeading ||
		lines[3] != "- trace_file=`"+identityTestLabel+"`; path=`"+identityTestCapture+"`" ||
		lines[4] != "- query_record=`"+identityTestPubB+"`; tool_call_id=`trace_query[0]`; query_scope=`result-b.json:query=2`; payload_ref=`/blob/result-b.json`; raw_ref=`/blob/result-b.json`" {
		t.Fatalf("statement:\n%s", statement)
	}
	if s.Statement(AnswerRequestIdentityUses{}) != "" {
		t.Fatal("nothing used, nothing stated")
	}
}

// §391 fix-up X2: a query whose call carries the typed capacity stamp states
// that call-level fact once, on its own query_record line, with one teaching
// sentence; a query without the typed stamp — also one whose record carries
// the same text as content — and a statement naming no stamped query keep
// their bytes.
func TestAnswerRequestIdentityStatementStatesACallsCapacityStampOnItsQueryLine(t *testing.T) {
	statement := func(records []ObservationRecord, row int) string {
		s := NewAnswerRequestIdentity(records, nil)
		return s.Statement(s.Record(func() { s.RowRef(records[row].ID, records[row].SourceRef) }))
	}
	plain := identityTestLedger()
	stamped := identityTestLedger()
	StampTraceQueryCallCapacityTruncated(stamped[:2])
	content := identityTestLedger()
	content[0].RichNotes = append(content[0].RichNotes, TraceQueryCallCapacityStampNote)
	if got, want := statement(stamped, 2), statement(plain, 2); got != want {
		t.Fatalf("a statement naming no stamped query changed:\n%s\nwant\n%s", got, want)
	}
	if got, want := statement(content, 0), statement(plain, 0); got != want {
		t.Fatalf("a record's own note text was read as the call's stamp:\n%s", got)
	}
	got, base := statement(stamped, 0), statement(plain, 0)
	lineA := "- query_record=`" + identityTestPubA + "`; tool_call_id=`trace_query[0]`; query_scope=`result-a.json:query=1`; payload_ref=`/blob/result-a.json`; raw_ref=`/blob/summary-a.txt`"
	if !strings.Contains(base, lineA+"\n") {
		t.Fatalf("fixture: the plain statement:\n%s", base)
	}
	want := strings.Replace(base, lineA+"\n", lineA+"; "+TraceQueryCallCapacityStampNote+"\n", 1)
	want = strings.Replace(want, answerRequestIdentityStatementTeaching, answerRequestIdentityStatementTeaching+answerRequestIdentityStatementCapacityTeaching, 1)
	if got != want || strings.Count(got, TraceQueryCallCapacityStampNote) != 2 {
		t.Fatalf("the stamped query's statement:\n%s\nwant\n%s", got, want)
	}
	// Any record of the query holds the call's fact: a query whose first
	// record in the listing carries no typed stamp (a record the producer
	// appended after stamping, or a listing that starts later) still states
	// it, once.
	laterOnly := identityTestLedger()
	StampTraceQueryCallCapacityTruncated(laterOnly[1:2])
	if later := statement(laterOnly, 0); later != got {
		t.Fatalf("a query whose later record carries the stamp:\n%s\nwant\n%s", later, got)
	}
	// The sentence's exact bytes (model-facing; prompt red-line checklist):
	// it names itself the one exception to "locations only and add no fact".
	if teaching := "- `capacity_truncated=true` on a query_record line is the one exception: it is not a location but that query's own note, stated once here, and it holds for every row of that query, also where a row's shown notes leave it out.\n"; answerRequestIdentityStatementCapacityTeaching != teaching ||
		!strings.Contains(answerRequestIdentityStatementTeaching, "They are locations only and add no fact") {
		t.Fatalf("the capacity sentence's bytes moved: %q", answerRequestIdentityStatementCapacityTeaching)
	}
}

func TestAnswerRequestIdentityJSONRefKeepsTheBytesOfAnUncompactedSource(t *testing.T) {
	records := identityTestLedger()
	other := ObservationSourceRef{Kind: ObservationSourceRuntimeArtifact, Path: "/elsewhere/file.ftrace", PayloadRef: "/blob/x.json"}
	s := NewAnswerRequestIdentity(records, nil)
	var plain, compact any
	s.Record(func() { plain, compact = s.JSONRef(other), s.JSONRef(records[0].SourceRef) })
	want, _ := json.Marshal(other)
	if got, _ := json.Marshal(plain); string(got) != string(want) {
		t.Fatalf("uncompacted source %s, want %s", got, want)
	}
	encoded, _ := json.Marshal(compact)
	var decoded map[string]any
	_ = json.Unmarshal(encoded, &decoded)
	if decoded["query_record"] != identityTestPubA || decoded["path"] != identityTestLabel || decoded["payload_ref"] != nil {
		t.Fatalf("compacted source %s", encoded)
	}
}

// The key a source object names its query record under is new in its JSON
// family: no field of a source reference is called so.
func TestAnswerRequestIdentityQueryRecordKeyCollidesWithNoSourceReferenceKey(t *testing.T) {
	typ := reflect.TypeOf(ObservationSourceRef{})
	for i := 0; i < typ.NumField(); i++ {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if name == "query_record" || typ.Field(i).Name == "QueryRecord" {
			t.Fatalf("ObservationSourceRef field %s already uses the key query_record", typ.Field(i).Name)
		}
	}
	if got := formatObservationSourceRef(ObservationSourceRef{ToolCallID: "t", PayloadRef: "p"}, "", 0); strings.Contains(got, "query_record=") {
		t.Fatalf("the pipe form writes query_record only when asked: %q", got)
	}
}
