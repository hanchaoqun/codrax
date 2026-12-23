package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestHMC449MissingFamilyCountersAreNotMeasurements(t *testing.T) {
	c := tracequery.IOInFlightPairingCoverage{
		Family: "block", RejectedEndpointRows: 3, UnresolvedSources: 1,
		WindowStarts: &tracequery.IOInFlightWindowStarts{IssueCount: 5},
	}
	stats := &tracequery.IOInFlightStats{Window: &tracequery.IOInFlightWindow{StartTs: 1, EndTs: 2}}
	for _, status := range []string{"", "future"} {
		c.Status = status
		got := traceQueryIOInFlightCoverageSummary(stats, c)
		if !strings.Contains(got, "未知") || strings.Contains(got, "=") {
			t.Fatalf("unknown family status supplied measurements: %s", got)
		}
	}
	c.Status = tracequery.IOInFlightCoverageUnavailable
	stats.Coverage = []tracequery.IOInFlightPairingCoverage{c}
	var b strings.Builder
	writeIOPairingDiagnostics(&b, stats, false)
	writeTraceIOInFlight(&b, stats)
	if got := b.String(); strings.Count(got, "仅诊断，非实测") != 1 ||
		!strings.Contains(got, "rejected=3 unresolved=1") || strings.Contains(got, "窗内发起事件") {
		t.Fatalf("lost exclusions, repeated diagnostics or issued false margin: %s", got)
	}
}
