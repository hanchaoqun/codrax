package tracequery

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestHMC456MergedPeakComposition(t *testing.T) {
	reads := ioInflightPublicRQ
	writes := func(pairs ...ioInflightPublicPair) string {
		return strings.ReplaceAll(reads(pairs...), "8,0 R ", "8,0 W ")
	}
	// Adjacent half-open intervals may change the active operation mix
	// without changing the number of requests or splitting a peak run.
	for _, tc := range []struct {
		name, body                      string
		depth, spans, singleUS, multiUS int
	}{
		{"exchange", reads(ioInflightPublicPair{.99, 1.008}, ioInflightPublicPair{1, 1.002}) +
			writes(ioInflightPublicPair{1.002, 1.02}), 2, 1, 2000, 6000},
		{"later_higher_peak", reads(ioInflightPublicPair{1, 1.006}, ioInflightPublicPair{1, 1.004}) +
			writes(ioInflightPublicPair{1.003, 1.009}), 3, 1, 0, 1000},
		{"disjoint_operations", reads(ioInflightPublicPair{1, 1.002}, ioInflightPublicPair{1, 1.002}) +
			writes(ioInflightPublicPair{1.003, 1.004}, ioInflightPublicPair{1.003, 1.004}), 2, 2, 3000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := ioInflightPublicDecode(t, ioInflightPublicStats(t, tc.body, 1, 1.01))
			if len(s.OperationRollups) != 1 {
				t.Fatal("missing same-device rollup")
			}
			r := s.OperationRollups[0]
			if d := r.DepthDuration; d == nil || d.PeakDepth != tc.depth || d.PeakSpans != tc.spans ||
				int(math.Round(d.PeakDurationMs*1000)) != tc.singleUS+tc.multiUS {
				t.Fatalf("changed merged peak: %+v", d)
			}
			checkPeakMix456(t, r, tc.singleUS, tc.multiUS)
		})
	}
}

func TestHMC456ExchangeWithoutOverlap(t *testing.T) {
	body := ioInflightPublicRQ(ioInflightPublicPair{1.001, 1.003}) +
		strings.ReplaceAll(ioInflightPublicRQ(ioInflightPublicPair{1.003, 1.004}), "8,0 R ", "8,0 W ")
	s := ioInflightPublicDecode(t, ioInflightPublicStats(t, body, 1, 1.01))
	if len(s.OperationRollups) != 1 {
		t.Fatal("missing same-device rollup")
	}
	r := s.OperationRollups[0]
	if r.DepthDuration == nil || r.DepthDuration.PeakDepth != 1 || r.PeakComposition != nil {
		t.Fatal("same-clock exchange created overlap")
	}
}

func checkPeakMix456(t *testing.T, r IOInFlightOperationRollup, singleUS, multiUS int) {
	t.Helper()
	raw, err := json.Marshal(r)
	var wire struct {
		Mix struct {
			Single *float64 `json:"single_operation_ms"`
			Multi  *float64 `json:"multiple_operations_ms"`
		} `json:"peak_composition"`
	}
	if err != nil || json.Unmarshal(raw, &wire) != nil || wire.Mix.Single == nil || wire.Mix.Multi == nil ||
		int(math.Round(*wire.Mix.Single*1000)) != singleUS || int(math.Round(*wire.Mix.Multi*1000)) != multiUS {
		t.Errorf("missing or incorrect partition of merged peak: want %d/%d us, got %s", singleUS, multiUS, raw)
	}
}

func TestHMC456MergedPeakBeforeCaps(t *testing.T) {
	// Entirely missing member witnesses. The one additional operation
	// still changes the classification of the second peak.
	var storage storagePairingResult
	add := func(op string, start, end float64) {
		key := ioInFlightGroupKey{"one", "scsi", "transfer", "8,0", op}
		storage.intervals = append(storage.intervals, ioInFlightInterval{key: key, start: start, end: end})
	}
	for i := 0; i < ioInFlightGroupLimit+1; i++ {
		add(fmt.Sprint(i), float64(i)/100, float64(i)/100+.005)
	}
	add("0", .001, .003)
	add("excluded", .081, .082)
	s := buildIOInFlightStats(Query{TimeStartSet: true, TimeEnd: 1}, blockPairingResult{}, storage)
	if s.OmittedGroups == 0 || len(s.OperationRollups) != 1 {
		t.Fatal("expected truncated roster")
	}
	checkPeakMix456(t, s.OperationRollups[0], 2000, 1000)
}
