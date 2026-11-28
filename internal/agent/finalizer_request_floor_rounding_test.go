package agent

import "testing"

// The floor the receipt states is the gate's floor (R-378-7 §1): three percent
// of the allocation rounded up, never less than 16 KiB. The receipt's figure
// is checked against the gate's only at an allocation of 700,000 bytes, where
// three percent is a whole number, so the rounding is pinned here at the
// allocations where it decides the figure.
func TestFinalizerRequestFloorRoundsTheShareUpAndKeepsTheAbsoluteTerm(t *testing.T) {
	for allocation, want := range map[int]int{
		700000: 21000, // a whole share
		667232: 20017, // 20,016.96 rounds up (a 200,000-token window under an 8,192-token output cap)
		700001: 21001, // 21,000.03 rounds up
		546134: 16385, // the share just above the absolute term, rounded up
		546133: 16384, // the absolute term takes over
		500000: 16384,
		0:      16384,
		-1:     16384,
	} {
		if got := finalizerRequestFloorBytes(allocation); got != want {
			t.Errorf("the floor of an allocation of %d bytes is %d, got %d", allocation, want, got)
		}
	}
}
