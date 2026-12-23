package tracequery

import (
	"encoding/json"
	"math"
	"testing"
)

// These are spans of positive (or zero) contribution, not peak plateaus.
// Run the same public query the agent uses, including its JSON projection.
func TestHMC452CoverageBeforePreview(t *testing.T) {
	var many []ioInflightPublicPair
	for i := 0; i < IOInFlightMemberLimit+20; i++ {
		start := 1 + float64(i)*.01
		many = append(many, ioInflightPublicPair{start, start + .002})
	}
	last := 1 + float64(len(many))*.01
	many = append(many, ioInflightPublicPair{last, last + .01}, ioInflightPublicPair{last + .003, last + .018})
	for _, tc := range []struct {
		name           string
		pairs          []ioInflightPublicPair
		end            float64
		positive, zero int
		longest        float64
	}{
		{"adjacent", []ioInflightPublicPair{{1, 1.2}, {1.2, 1.4}, {1.3, 1.5}}, 1.5, 1, 0, 500},
		{"point", []ioInflightPublicPair{{1.01, 1.01}}, 1.07, 0, 1, 0},
		{"nanosecond_gap", []ioInflightPublicPair{{1, 1.01}, {1.010000001, 1.07}}, 1.07, 2, 1, 59.999999},
		{"carry_and_gaps", []ioInflightPublicPair{{.95, 1.1}, {1.4, 1.7}, {1.9, 2.1}}, 2, 3, 2, 300},
		{"edge_gaps", []ioInflightPublicPair{{1.1, 1.2}, {1.4, 1.5}}, 2, 2, 3, 100},
		{"truncated", many, last + .020, len(many) - 1, len(many) - 1, 18},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := ioInflightPublicDecode(t, ioInflightPublicStats(t, ioInflightPublicRQ(tc.pairs...), 1, tc.end)).Groups[0]
			if tc.name == "truncated" && (g.OmittedSegments == 0 || g.OmittedMembers == 0) {
				t.Fatal("missing truncation")
			}
			b, err := json.Marshal(g.DepthDuration)
			var observed struct {
				Positive int     `json:"positive_spans"`
				Zero     int     `json:"zero_spans"`
				Longest  float64 `json:"longest_positive_ms"`
			}
			if err != nil || json.Unmarshal(b, &observed) != nil || observed.Positive != tc.positive || observed.Zero != tc.zero || math.Abs(observed.Longest-tc.longest) > 1e-7 {
				t.Errorf("incorrect coverage runs: %s", b)
			}
		})
	}
}
