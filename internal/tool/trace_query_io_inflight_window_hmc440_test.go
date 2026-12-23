package tool

import (
	"math"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC440LayoutOutsideEndpointsDoNotDetermineResidence(t *testing.T) {
	// Neither pair has an endpoint in [1,1.01). One spans the window;
	// the other only touches its exclusive right edge.
	const body = "io-40 (40) [001] .... 0.990000: block_rq_issue: 8,0 R 4096 () 8 + 8 [io]\n" +
		"io-40 (40) [001] .... 1.010000: block_rq_issue: 8,0 R 4096 () 16 + 8 [io]\n" +
		"irq-2 (2) [001] .... 1.015000: block_rq_complete: 8,0 R () 16 + 8 [0]\n" +
		"irq-2 (2) [001] .... 1.020000: block_rq_complete: 8,0 R () 8 + 8 [0]\n"
	result, stats, row, _ := ioInFlightPrecisionPublicQuery(t, body, 1, 1.01, 0, 0)
	g := stats.Groups[0]
	if g.AcceptedPairCount != 2 || g.EndpointWindowCounts == nil || g.EndpointWindowCounts.NeitherInside != 2 ||
		g.Values == nil || g.Values.PeakRequests != 1 || math.Abs(g.Values.RequestMs-10) > 1e-8 || len(g.Members) != 2 {
		t.Fatalf("expected two outside-endpoint pairs but only one positive intersection: %+v", g)
	}
	for i, want := range []float64{10, 0} {
		if got := g.Members[i].WindowContributionMs; got == nil || math.Abs(*got-want) > 1e-8 {
			t.Fatalf("wrong contribution for endpoint pair %d: %v", i, got)
		}
	}
	pub, ok := types.DecodeRuntimeMeasurementPublication(row)
	if !ok || len(pub.Tables) == 0 || pub.Tables[0].View != types.RuntimeMeasurementSummary {
		t.Fatal("missing native group summary")
	}
	for face, text := range map[string]string{"investigation": result.Summary, "summary": strings.Join(pub.Tables[0].Notes, " ")} {
		if strings.Count(text, "跨全窗计满，仅触边计零") != 1 {
			t.Errorf("%s must distinguish full overlap from endpoint contact once", face)
		}
	}
}
