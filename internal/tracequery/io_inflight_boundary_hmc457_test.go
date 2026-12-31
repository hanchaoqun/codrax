package tracequery

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestHMC457BoundaryBeforeCaps(t *testing.T) {
	var storage storagePairingResult
	add := func(op string, start, end float64) {
		key := ioInFlightGroupKey{"one", "scsi", "transfer", "8,0", op}
		storage.intervals = append(storage.intervals, ioInFlightInterval{key: key, start: start, end: end})
	}
	for i := 0; i < ioInFlightGroupLimit; i++ {
		add(fmt.Sprint(i), .1, .7)
		add(fmt.Sprint(i), .2, .8)
	}
	add("tail", .99, 1)
	add("head", -.01, 0)
	add("both-outside", -.05, 1.05)
	run := func() string {
		t.Helper()
		s := buildIOInFlightStats(Query{TimeStartSet: true, TimeEnd: 1}, blockPairingResult{}, storage)
		if s.OmittedGroups < 3 || len(s.OperationRollups) != 1 {
			t.Fatal("expected truncated roster")
		}
		for _, g := range s.Groups {
			if g.AcceptedPairCount < 2 {
				t.Fatal("fixture should omit boundary owners")
			}
		}
		raw, err := json.Marshal(s.OperationRollups[0])
		var row struct {
			Owners json.RawMessage `json:"boundary_operations"`
		}
		if err != nil || json.Unmarshal(raw, &row) != nil {
			t.Fatal("rollup JSON failed")
		}
		return string(row.Owners)
	}
	if got := run(); got != `[{"operation":"both-outside","neither_inside":1},{"operation":"head","complete_only":1},{"operation":"tail","issue_only":1}]` {
		t.Errorf("incomplete or unstable ownership: %q", got)
	}
	for i := 0; i < ioInFlightGroupLimit; i++ {
		add(fmt.Sprintf("other-%d", i), .99, 1)
	}
	if got := run(); got != "" {
		t.Fatalf("published partial attribution: %s", got)
	}
}
