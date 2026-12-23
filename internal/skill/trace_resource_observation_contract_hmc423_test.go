package skill

import (
	"strings"
	"testing"
)

func TestTraceResourceObservationBoundariesHMC423(t *testing.T) {
	// Keep the new interpretation guidance within the previous shared text size.
	if n := len(TraceResourceObservationContract); n > 1781 {
		t.Errorf("resource teaching grew to %d bytes", n)
	}
	for _, want := range []string{
		"Signed int64 extrema are in range",
		"bits alone cannot establish a sentinel, placeholder or capture corruption",
		"NULL affects only that field on that row; report other known values",
		"later minus earlier readings for the same owner and series",
		"never invent an initial zero",
		"Matching times, counts or deltas do not pair I and C",
		"infer neither bytes nor equal or different dimensions",
	} {
		if !strings.Contains(TraceResourceObservationContract, want) {
			t.Errorf("resource interpretation boundary missing: %q", want)
		}
	}
}
