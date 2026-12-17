package tracequery

import (
	"fmt"
	"math"
	"testing"
)

func TestIOResidenceAcrossOmittedOperationsAndMissingWitnesses(t *testing.T) {
	var storage storagePairingResult
	for i := 0; i <= ioInFlightGroupLimit; i++ {
		key := ioInFlightGroupKey{"a", "storage", "transfer", "dev", fmt.Sprint(i)}
		// Same clipped occupancy for every operation, different full
		// durations. There are no physical member line witnesses here.
		storage.intervals = append(storage.intervals, ioInFlightInterval{key: key, start: 1, end: 2 + float64(i)})
	}
	got := buildIOInFlightStats(Query{TimeStart: 1, TimeEnd: 2}, blockPairingResult{}, storage)
	if got == nil || got.OmittedGroups != 1 || len(got.OperationRollups) != 1 {
		t.Fatal("expected a full operation rollup before the visible group cap")
	}
	roll := got.OperationRollups[0]
	if roll.FullResidenceMs == nil || roll.FullResidenceMs.Min != 1000 || roll.FullResidenceMs.Max != 1000*(1+ioInFlightGroupLimit) ||
		roll.Values == nil || roll.Values.BusyMs != 1000 || roll.Values.RequestMs != 1000*(1+ioInFlightGroupLimit) {
		t.Fatalf("mixed interval and population scopes: %+v", roll)
	}
	for _, g := range got.Groups {
		if g.MemberWitnessUnavailableCount != 1 || g.FullResidenceMs == nil || g.FullResidenceMs.Min != g.FullResidenceMs.Max {
			t.Fatal("full measurement depends on display or aliases the rollup")
		}
	}
	// One duration overflows on conversion to ms. Keep occupancy and
	// counts, but do not silently compute a known-only range, in either
	// traversal order.
	first, second := storage.intervals[0], storage.intervals[1]
	overflow := first
	overflow.end = math.MaxFloat64
	for _, items := range [][]ioInFlightInterval{{first, overflow}, {overflow, first}} {
		storage.intervals = append(items, second)
		s := buildIOInFlightStats(Query{TimeStart: 1, TimeEnd: 2}, blockPairingResult{}, storage)
		if len(s.OperationRollups) != 1 || s.OperationRollups[0].FullResidenceMs != nil || s.OperationRollups[0].AcceptedPairCount != 3 {
			t.Fatal("partial range presented as a complete domain")
		}
	}
}
