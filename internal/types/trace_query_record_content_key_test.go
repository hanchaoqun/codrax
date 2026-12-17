package types

import (
	"reflect"
	"testing"
)

// §391 R-391-4: the content key the typed handoff compares is the record
// guard itself. Two calls' records of different faces (two typed identities,
// so never twins) with equal content have equal keys; a different value, a
// different member or a record that is no trace_query publication does not.
func TestTraceQueryRecordContentKeyIsTheRecordGuard(t *testing.T) {
	a := windowTableTestRecord("publication-a1", "target_cpu_running:3", "face-1", "5")
	b := windowTableTestRecord("publication-b2", "target_cpu_running:3", "face-2", "5")
	if a.TraceWindowTableIdentity() == b.TraceWindowTableIdentity() || windowTableI1Twins(a, b) {
		t.Fatal("fixture: two faces are two identities, never twins")
	}
	for _, r := range []ObservationRecord{a, b} {
		if got := TraceQueryRecordContentKey(r); got == "" || got != traceWindowTableRecordGuard(r) {
			t.Fatalf("the content key is not the record guard of %s: %q", r.ID, got)
		}
	}
	if TraceQueryRecordContentKey(a) != TraceQueryRecordContentKey(b) {
		t.Fatal("equal content under two calls' locators has two keys")
	}
	for name, other := range map[string]ObservationRecord{
		"value":  windowTableTestRecord("publication-b2", "target_cpu_running:3", "face-2", "6"),
		"member": windowTableTestRecord("publication-b2", "target_cpu_running:4", "face-2", "5"),
	} {
		if TraceQueryRecordContentKey(other) == TraceQueryRecordContentKey(a) {
			t.Fatalf("a different %s has the same key", name)
		}
	}
	plain := a
	plain.ID = "runtime:other#target_cpu_running:3"
	if TraceQueryRecordContentKey(plain) != "" {
		t.Fatal("a record that is no trace_query publication has a key")
	}
}

// contentKeyFullRecord is one call's record with its span and each of the
// producer's five in-process typed carriers populated (fresh carriers on
// every call, so changing one record never changes another).
func contentKeyFullRecord(scope, face string) ObservationRecord {
	r := windowTableTestRecord(scope, "evidence_fact:5", face, "12.5")
	r.Span = ObservationSpan{LineStart: 40630, LineEnd: 40632, OldLine: 1, NewLine: 2, HunkHeader: "h", Paragraph: 3, Selector: "row=5", JSONPointer: "/rows/5",
		Row: 5, TextStart: 4, TextEnd: 9, StartTs: 10.5, EndTs: 10.625, StartTsMs: 10500, EndTsMs: 10625}
	r.TraceIntegrityCaveatForms = []TraceIntegrityCaveatForm{{Text: "lost events at 10.1 on cpu 2", Group: TraceIntegrityCaveatGroup{Kind: "lost_events", InvalidFields: "f", SourcePath: "/c/trace.ftrace"},
		Marker: TraceIntegrityCaveatMarker{Ts: 10.1, CPU: 2, Line: 77, LocalLine: 7}, Lead: "lost events at ", MarkerText: "10.1", Source: " on cpu 2", Locus: "l", Tail: "t"}}
	r.IORequestEndpoints = &TraceIORequestEndpoints{Family: "block_rq", IssueLine: 11, CompleteLine: 12, IssueTs: 10.51, CompleteTs: 10.62, Device: "8,0", Operation: "R", Sector: "100", Length: "8"}
	r.TraceRankSubjects = &TraceRankSubjects{Target: TraceThreadCoordinate{TID: 7, TGID: 7, Comm: "main"}, Member: TraceThreadCoordinate{TID: 9, TGID: 7, Comm: "worker"}}
	r.TracePriorityOverlap = &TraceRunnablePriorityOverlap{SourcePath: "/c/trace.ftrace", Ready: TraceThreadCoordinate{TID: 9, TGID: 7, Comm: "worker"},
		Running: TraceThreadCoordinate{TID: 4, TGID: 4, Comm: "other"}, CPU: 2, StartTs: 10.52, EndTs: 10.58, ReadyStartLine: 21, ReadyEndLine: 22,
		RunningStartLine: 23, RunningEndLine: 24, RecordedWakeup: true}
	r.TraceOwnWorkAccount = &TraceOwnWorkAccountRef{Account: "account-1", Part: "own"}
	return r
}

// contentKeyLeaves lists the path of every exported leaf field under v (a
// struct, or a pointer to one, or a slice of them: its first element), with
// its printable name.
func contentKeyLeaves(v reflect.Value, name string, path []int, out *[]contentKeyLeaf) {
	switch v.Kind() {
	case reflect.Pointer:
		contentKeyLeaves(v.Elem(), name, path, out)
	case reflect.Slice:
		contentKeyLeaves(v.Index(0), name+"[0]", path, out)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if f := v.Type().Field(i); f.IsExported() {
				contentKeyLeaves(v.Field(i), name+"."+f.Name, append(append([]int{}, path...), i), out)
			}
		}
	default:
		*out = append(*out, contentKeyLeaf{name, append([]int{}, path...)})
	}
}

type contentKeyLeaf struct {
	name string
	path []int
}

// change gives the leaf at the path another value of its kind.
func (l contentKeyLeaf) change(t *testing.T, v reflect.Value) {
	t.Helper()
	for _, i := range l.path {
		for v.Kind() == reflect.Pointer || v.Kind() == reflect.Slice {
			if v.Kind() == reflect.Pointer {
				v = v.Elem()
			} else {
				v = v.Index(0)
			}
		}
		v = v.Field(i)
	}
	switch v.Kind() {
	case reflect.Int:
		v.SetInt(v.Int() + 1)
	case reflect.Float64:
		v.SetFloat(v.Float() + 0.25)
	case reflect.String:
		v.SetString(v.String() + "-other")
	case reflect.Bool:
		v.SetBool(!v.Bool())
	default:
		t.Fatalf("fixture: leaf %s of kind %s", l.name, v.Kind())
	}
}

// §391 R-391-4 (critic CRIT2-1): besides the serialized value, the span and
// each of the producer's five in-process typed carriers are content. Two
// records of two calls (two typed identities, never twins) with all of them
// equal have one key; a record that differs from the other in nothing but one
// field of its span (line start or end, start or end time, selector, any
// other field), one field of one typed carrier (an IO request's sector only,
// a rank member, a priority overlap's CPU, an own-work account part, a
// caveat's marker ...) or one carrier's presence has another key, so the
// handoff never counts its content as presented by the other record.
func TestTraceQueryRecordContentKeyComparesTheSpanAndEveryTypedCarrier(t *testing.T) {
	a := contentKeyFullRecord("publication-a1", "face-1")
	b := contentKeyFullRecord("publication-b2", "face-2")
	if a.TraceWindowTableIdentity() == b.TraceWindowTableIdentity() || windowTableI1Twins(a, b) {
		t.Fatal("fixture: two faces are two identities, never twins")
	}
	key := TraceQueryRecordContentKey(a)
	if key == "" || key != TraceQueryRecordContentKey(b) {
		t.Fatalf("equal content with the span and every typed carrier populated has two keys:\n%q\n%q", key, TraceQueryRecordContentKey(b))
	}
	var leaves []contentKeyLeaf
	record := reflect.ValueOf(a)
	recordType := record.Type()
	for _, field := range []string{"Span", "TraceIntegrityCaveatForms", "IORequestEndpoints", "TraceRankSubjects", "TracePriorityOverlap", "TraceOwnWorkAccount"} {
		f, ok := recordType.FieldByName(field)
		if !ok {
			t.Fatalf("fixture: no field %s", field)
		}
		contentKeyLeaves(record.FieldByIndex(f.Index), field, f.Index, &leaves)
	}
	named := map[string]bool{}
	for _, leaf := range leaves {
		named[leaf.name] = true
		changed := contentKeyFullRecord("publication-b2", "face-2")
		leaf.change(t, reflect.ValueOf(&changed).Elem())
		if got := TraceQueryRecordContentKey(changed); got == "" || got == key {
			t.Errorf("a record that differs only in %s has the same content key", leaf.name)
		}
	}
	// The dimensions the critic named are among the leaves (the walk is
	// complete, not a sample).
	for _, want := range []string{"Span.LineStart", "Span.LineEnd", "Span.StartTs", "Span.EndTs", "Span.Selector", "IORequestEndpoints.Sector",
		"TraceIntegrityCaveatForms[0].Marker.Line", "TraceRankSubjects.Member.TID", "TracePriorityOverlap.CPU", "TraceOwnWorkAccount.Part"} {
		if !named[want] {
			t.Fatalf("fixture: the walk misses %s (%d leaves)", want, len(leaves))
		}
	}
	for name, drop := range map[string]func(*ObservationRecord){
		"integrity caveats": func(r *ObservationRecord) { r.TraceIntegrityCaveatForms = nil },
		"IO endpoints":      func(r *ObservationRecord) { r.IORequestEndpoints = nil },
		"rank subjects":     func(r *ObservationRecord) { r.TraceRankSubjects = nil },
		"priority overlap":  func(r *ObservationRecord) { r.TracePriorityOverlap = nil },
		"own-work account":  func(r *ObservationRecord) { r.TraceOwnWorkAccount = nil },
		"span":              func(r *ObservationRecord) { r.Span = ObservationSpan{} },
	} {
		changed := contentKeyFullRecord("publication-b2", "face-2")
		drop(&changed)
		if got := TraceQueryRecordContentKey(changed); got == "" || got == key {
			t.Errorf("a record without the other's %s has the same content key", name)
		}
	}
	if t.Failed() {
		t.Logf("%d leaves walked", len(leaves))
	}
}
