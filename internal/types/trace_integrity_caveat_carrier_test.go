package types

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// The forms ride the in-process record only: its serialized form never carries
// them; the ledger compile keeps a copy.
func TestTraceIntegrityCaveatFormsAreNeverSerialized(t *testing.T) {
	form := testIntegrityCaveatForm(TraceIntegrityCaveatBlockedReasonFieldWithdrawn, "delay_invalid", "/c.ftrace", 1, 1, 10, 0)
	record := ObservationRecord{ID: "r", TraceIntegrityCaveatForms: []TraceIntegrityCaveatForm{form}}
	for name, value := range map[string]any{"record": record} {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		wire := string(raw)
		if strings.Contains(wire, "MarkerText") || strings.Contains(wire, "Lead") || strings.Contains(wire, "Caveat") || strings.Count(wire, form.Text) > 1 {
			t.Errorf("%s serializes the typed forms: %s", name, wire)
		}
	}
	record.Origin, record.Producer = AnswerEvidenceOriginRuntimeArtifact, "trace_query"
	compiled := CompileObservationLedger(ObservationLedgerInput{ToolResults: []ToolResult{{ToolName: "trace_query", Success: true, Observations: []ObservationRecord{record}}}})
	found := false
	for _, r := range compiled.Records {
		if r.ID != "r" {
			continue
		}
		found = true
		if !reflect.DeepEqual(r.TraceIntegrityCaveatForms, record.TraceIntegrityCaveatForms) {
			t.Fatalf("ledger compile lost the in-process forms: %+v", r.TraceIntegrityCaveatForms)
		}
		r.TraceIntegrityCaveatForms[0].Text = "mutated in the compiled ledger"
		if record.TraceIntegrityCaveatForms[0].Text != form.Text {
			t.Fatal("the compiled ledger shares the live forms")
		}
	}
	if !found {
		t.Fatal("fixture record did not reach the compiled ledger")
	}
}

// A result the window bound drops reaches the answer stage as its retained
// native copy; the in-process forms survive that copy like the other private
// witnesses, so a retained event table groups its caveats as the live one does.
func TestNativeFactRetentionKeepsTheTraceIntegrityCaveatForms(t *testing.T) {
	form := testIntegrityCaveatForm(TraceIntegrityCaveatBlockedReasonFieldWithdrawn, "delay_invalid", "/c.ftrace", 1, 1, 10, 0)
	result := ToolResult{ToolName: "trace_query", Success: true, Observations: []ObservationRecord{{ID: "r", TraceIntegrityCaveatForms: []TraceIntegrityCaveatForm{form}}}}
	frozen := freezeNativeFact(result, &runtimeCurrentQueryCensus{})
	if frozen == nil {
		t.Fatal("freeze failed")
	}
	result.Observations[0].TraceIntegrityCaveatForms[0].Text = "mutated after freeze"
	restored, ok := frozen.result()
	if !ok || len(restored.Observations) != 1 || !reflect.DeepEqual(restored.Observations[0].TraceIntegrityCaveatForms, []TraceIntegrityCaveatForm{form}) {
		t.Fatalf("retained copy lost or shares the forms: %+v", restored.Observations)
	}
	// Each restore is its own copy: a consumer that changes one leaves the
	// retained witness, and so the next restore, as frozen.
	restored.Observations[0].TraceIntegrityCaveatForms[0].Text = "mutated after restore"
	again, ok := frozen.result()
	if !ok || !reflect.DeepEqual(again.Observations[0].TraceIntegrityCaveatForms, []TraceIntegrityCaveatForm{form}) {
		t.Fatalf("a restore shares the retained forms: %+v", again.Observations)
	}
}

// The carrier rule: of the forms a result declared, a record carries exactly
// those whose text is one of its own published caveats, in its list's order,
// each once. Equal published caveats give equal forms whatever else the
// result declared (a full index's result can declare more failures than a
// windowed one's) and in whatever order; a record with no caveat list of its
// own carries none and costs nothing.
func TestTraceIntegrityCaveatFormsRideOnlyTheRecordThatPublishesThem(t *testing.T) {
	field := TraceIntegrityCaveatBlockedReasonFieldWithdrawn
	var forms []TraceIntegrityCaveatForm
	for i := 0; i < 64; i++ {
		forms = append(forms, testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", float64(i), i%8, 10+i, 0))
	}
	f1, f2, f3 := forms[0], forms[1], forms[2]
	inventory := ObservationRecord{ID: "inv", EventSearchInventory: &TraceEventSearchInventory{Caveats: []string{"来源：/c.ftrace", f2.Text, f1.Text, f2.Text}}}
	got := TraceIntegrityCaveatFormsPublishedBy(inventory, []TraceIntegrityCaveatForm{f1, f2, f3})
	if !reflect.DeepEqual(got, []TraceIntegrityCaveatForm{f2, f1}) {
		t.Fatalf("the record carries %+v, want its own two caveats in its order", got)
	}
	if other := TraceIntegrityCaveatFormsPublishedBy(inventory, append([]TraceIntegrityCaveatForm{f3}, forms...)); !reflect.DeepEqual(other, got) {
		t.Fatalf("equal published caveats carry different forms: %+v vs %+v", other, got)
	}
	none := ObservationRecord{ID: "inv", EventSearchInventory: &TraceEventSearchInventory{Caveats: []string{"x"}}}
	for name, record := range map[string]ObservationRecord{
		"no caveat list of its own":  {ID: "row", Summary: f1.Text},
		"an empty caveat list":       {ID: "inv", EventSearchInventory: &TraceEventSearchInventory{}},
		"no published form's caveat": none,
	} {
		if got := TraceIntegrityCaveatFormsPublishedBy(record, forms); got != nil {
			t.Errorf("%s: carries %d forms", name, len(got))
		}
	}
	for name, record := range map[string]ObservationRecord{"no caveat list of its own": {ID: "row"}, "an empty caveat list": {ID: "inv", EventSearchInventory: &TraceEventSearchInventory{}}} {
		if allocs := testing.AllocsPerRun(20, func() { _ = TraceIntegrityCaveatFormsPublishedBy(record, forms) }); allocs != 0 {
			t.Errorf("%s: allocated %.1f times", name, allocs)
		}
	}
	if allocs := testing.AllocsPerRun(20, func() { _ = TraceIntegrityCaveatFormsPublishedBy(inventory, nil) }); allocs != 0 {
		t.Errorf("a result without forms: allocated %.1f times", allocs)
	}
}

// The ledger compile's allocations grow with the records that carry forms,
// not with the records of the result: 512 records beside one event-search
// inventory record with 64 forms allocate one copy of that record's forms.
func TestLedgerCompileAllocatesTheFormsOfTheRecordsThatCarryThemOnly(t *testing.T) {
	field := TraceIntegrityCaveatBlockedReasonFieldWithdrawn
	var forms []TraceIntegrityCaveatForm
	var caveats []string
	for i := 0; i < 64; i++ {
		form := testIntegrityCaveatForm(field, "delay_invalid", "/c.ftrace", float64(i), i%8, 10+i, 0)
		forms = append(forms, form)
		caveats = append(caveats, form.Text)
	}
	input := func(carry bool) ObservationLedgerInput {
		records := make([]ObservationRecord, 0, 513)
		// Native records already carry their query identity. Supply it here
		// too: synthesizing a missing ToolCallID formats one string per row
		// through sync.Pool, which randomly drops entries in race builds and
		// is unrelated to the private caveat carrier's allocation cost.
		source := ObservationSourceRef{ToolCallID: "trace_query[0]"}
		for i := 0; i < 512; i++ {
			records = append(records, ObservationRecord{ID: fmt.Sprintf("row-%d", i), Origin: AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", SourceRef: source, Subject: fmt.Sprintf("thread-%d", i), Value: "1"})
		}
		inventory := ObservationRecord{ID: "inv", Origin: AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", SourceRef: source, EventSearchInventory: &TraceEventSearchInventory{Caveats: caveats}}
		if carry {
			inventory.TraceIntegrityCaveatForms = TraceIntegrityCaveatFormsPublishedBy(inventory, forms)
		}
		records = append(records, inventory)
		return ObservationLedgerInput{ToolResults: []ToolResult{{ToolName: "trace_query", Success: true, Observations: records}}}
	}
	with, without := input(true), input(false)
	if n := len(with.ToolResults[0].Observations[512].TraceIntegrityCaveatForms); n != 64 {
		t.Fatalf("fixture inventory carries %d forms", n)
	}
	compiled := CompileObservationLedger(with)
	carrying := 0
	for _, r := range compiled.Records {
		if len(r.TraceIntegrityCaveatForms) > 0 {
			carrying++
		}
	}
	if carrying != 1 {
		t.Fatalf("%d compiled records carry forms, want the inventory alone", carrying)
	}
	// Race builds randomly discard formatting pool entries. Keep the same
	// two-allocation ceiling, but average enough compiles that this measures
	// the carrier's single copy rather than that unrelated pool noise.
	a := testing.AllocsPerRun(1000, func() { _ = CompileObservationLedger(with) })
	b := testing.AllocsPerRun(1000, func() { _ = CompileObservationLedger(without) })
	if a-b > 2 {
		t.Fatalf("the compile allocates %.0f times with the forms and %.0f without: more than the one record's copy", a, b)
	}
}
