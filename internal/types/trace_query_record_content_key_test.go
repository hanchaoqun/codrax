package types

import "testing"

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
