package types

import (
	"reflect"
	"testing"
)

// HMC §378 RE-B1 (P): the answer request's event-row decision keeps the rows
// it lists per table only while it lists them. A request that does not list
// them, or has not decided, carries no rows of an earlier decision, and the
// rows kept are a copy of what the request was given.
func TestFinalizerEventRowDecisionKeepsRowsOnlyForARequestThatListsThem(t *testing.T) {
	m := NewMutableState("q")
	rows := []string{"event-1", "event-3"}
	m.SetFinalizerEventRowListing(FinalizerEventRowsListed, map[string][]string{"table-A": rows, "table-B": nil})
	rows[0] = "event-9"
	listing, listed := m.finalizerEventRowDecision()
	if want := map[string]map[string]bool{"table-A": {"event-1": true, "event-3": true}, "table-B": {}}; listing != FinalizerEventRowsListed || !reflect.DeepEqual(listed, want) {
		t.Fatalf("listed decision: %v %v, want %v", listing, listed, want)
	}
	for _, next := range []FinalizerEventRowListing{FinalizerEventRowsNotListed, FinalizerEventRowsUndecided} {
		m.SetFinalizerEventRowListing(FinalizerEventRowsListed, map[string][]string{"table-A": {"event-1"}})
		m.SetFinalizerEventRowListing(next, map[string][]string{"table-A": {"event-2"}})
		if listing, listed := m.finalizerEventRowDecision(); listing != next || listed != nil {
			t.Fatalf("decision %v keeps rows %v", listing, listed)
		}
	}
}
