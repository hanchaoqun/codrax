package tracequery

import (
	"encoding/json"
	"math"
	"testing"
)

// Count connected spans, not requests, timestamps, or retained segments.
// The final, higher peak starts beyond both witness and timeline previews.
func TestHMC410PeakSpansBeforePreview(t *testing.T) {
	var pairs []ioInflightPublicPair
	for i := 0; i < IOInFlightMemberLimit+20; i++ {
		start := 1 + float64(i)*.01
		pairs = append(pairs, ioInflightPublicPair{start, start + .002})
	}
	end := 2 + float64(len(pairs))*.01
	pairs = append(pairs, ioInflightPublicPair{end, end + .01}, ioInflightPublicPair{end, end + .002},
		ioInflightPublicPair{end + .002, end + .004}, ioInflightPublicPair{end + .007, end + .011})
	s := ioInflightPublicStats(t, ioInflightPublicRQ(pairs...), 1, end+.02)
	g := ioInflightPublicDecode(t, s).Groups[0]
	if g.OmittedMembers == 0 || g.OmittedSegments == 0 || g.Segments[len(g.Segments)-1].EndTs >= end ||
		g.DepthDuration == nil || g.DepthDuration.PeakDepth != 2 || math.Abs(g.DepthDuration.PeakDurationMs-7) > 1e-7 {
		t.Fatalf("incomplete fixture: %+v", g.DepthDuration)
	}
	raw, err := json.Marshal(g.DepthDuration)
	var wire struct {
		Spans int `json:"peak_spans"`
	}
	if err != nil || json.Unmarshal(raw, &wire) != nil || wire.Spans != 2 {
		t.Errorf("expected two disconnected spans (4ms then 3ms), not a single 7ms stretch or three starts: %s", raw)
	}
}
