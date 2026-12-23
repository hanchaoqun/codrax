package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC431ConditionalWindowAndIndependentIntervals(t *testing.T) {
	set := types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{ArtifactLabel: "sample", WindowStartTs: 1, WindowEndTs: 1.05}}}
	for _, tc := range []struct{ lang, conditional, independent string }{
		{"zh", "若仅见窗后切入", "连续性另看实测区间"},
		{"en", "If only a later switch-in", "Independent intervals"},
	} {
		got := renderTraceFinalReaderDecisionCards(nil, set, nil, tc.lang, nil, types.TraceWakeupTargetCPUIntegrity{}, false)
		if !strings.Contains(got, tc.conditional) || !strings.Contains(got, tc.independent) {
			t.Errorf("%s: missing conditional dispatch or independent-interval guidance: %s", tc.lang, got)
		}
	}
}
