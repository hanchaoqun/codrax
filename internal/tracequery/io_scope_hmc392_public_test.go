package tracequery

import (
	"encoding/json"
	"math"
	"testing"
)

// Both extremes are outside the retained witness prefix. In particular the
// longest accepted request runs far beyond the right edge of the window.
func TestHMC392PublicResidenceBeforePreview(t *testing.T) {
	var pairs []ioInflightPublicPair
	for i := 0; i < IOInFlightMemberLimit; i++ {
		pairs = append(pairs, ioInflightPublicPair{1, 1.002})
	}
	pairs = append(pairs, ioInflightPublicPair{1.003, 1.003}, ioInflightPublicPair{1.004, 1.024})
	g := ioInflightPublicStats(t, ioInflightPublicRQ(pairs...), 1, 1.01).IOInFlight.Groups[0]
	if g.OmittedMembers != 2 || g.AcceptedPairCount != len(pairs) || g.Values == nil || math.Abs(g.Values.BusyMs-8) > 1e-7 {
		t.Fatal("invalid public premise")
	}
	data, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Residence map[string]float64 `json:"full_residence_ms"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	min, ok := got.Residence["min"]
	if !ok || min != 0 || math.Abs(got.Residence["max"]-20) > 1e-7 {
		t.Fatalf("unclipped range missing or from preview: %v", got.Residence)
	}
}
