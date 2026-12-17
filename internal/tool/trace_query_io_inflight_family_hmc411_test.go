package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A request touching the exclusive end stays in the original query cohort.
// It is neither an in-window start nor positive in-window residence.
func TestHMC411TouchingPairDisclosure(t *testing.T) {
	const events = "# tracer: nop\n" +
		"i-41 (41) [001] .... 1.007000: block_rq_issue: 8,0 R 4096 () 2000 + 8 [i]\n" +
		"j-83 (2) [003] .... 1.011000: block_rq_complete: 8,0 R () 2000 + 8 [0]\n"
	result, _ := ioInFlightPresencePublicQuery(t, events, "window_stats")
	if !strings.Contains(result.Summary, "并集 busy_ms=0 ms;面积 request_ms=0 request·ms") {
		t.Fatalf("touching pair gained residence or vanished: %s", result.Summary)
	}
	var seen int
	for _, obs := range result.Observations {
		if obs.Predicate != "io_inflight" {
			continue
		}
		p, ok := types.DecodeRuntimeMeasurementPublication(obs)
		if !ok {
			t.Fatal("missing bound child")
		}
		for _, table := range p.Tables {
			seen++
			for _, want := range []string{"窗内发起事件 0，其中获配 0；相交配对 1（含窗外发起 1）", "仅触边或零时长不贡献在途时间"} {
				if !strings.Contains(result.Summary, want) || !strings.Contains(strings.Join(table.Notes, "\n"), want) {
					t.Errorf("%s missing boundary: %s", table.View, want)
				}
			}
		}
	}
	if seen != 3 {
		t.Fatalf("missing child summary, members or timeline: %d", seen)
	}
}

func TestHMC411CoverageFollowsDisplayedLayers(t *testing.T) {
	s := &tracequery.IOInFlightStats{
		Window:     &tracequery.IOInFlightWindow{StartTs: 1, EndTs: 2},
		GroupCount: 3, OmittedGroups: 2,
		Groups: []tracequery.IOInFlightGroup{{Layer: "storage", SourcePath: "test", IssueCount: 1,
			AcceptedPairCount: 1, EndpointWindowCounts: &tracequery.IOInFlightEndpointWindowCounts{BothInside: 1}}},
		OperationRollups: []tracequery.IOInFlightOperationRollup{{Layer: "block", SourcePath: "test", IssueCount: 2, OperationCount: 2,
			AcceptedPairCount: 2, EndpointWindowCounts: &tracequery.IOInFlightEndpointWindowCounts{BothInside: 2}}},
		Coverage: []tracequery.IOInFlightPairingCoverage{
			{Family: "storage", Status: tracequery.IOInFlightCoverageAvailable, AcceptedPairCount: 1},
			{Family: "block", Status: tracequery.IOInFlightCoverageAvailable, AcceptedPairCount: 2,
				WindowStarts: &tracequery.IOInFlightWindowStarts{IssueCount: 2, PairedStartsInWindow: 2}},
		},
	}
	r := types.ObservationRecord{SourceRef: types.ObservationSourceRef{Path: "test"}}
	d, ok := ioInFlightEndpointDistribution(r, s)
	if !ok || len(d.Rows) != 2 {
		t.Fatal("missing detail or subtotal")
	}
	body := strings.Join(d.Notes, "\n")
	for _, want := range []string{"块层全族配对", "存储层（非块层）全族配对", "全族窗内发起事件 2，其中获配 2"} {
		if strings.Count(body, want) != 1 {
			t.Errorf("distribution lost or duplicated %s", want)
		}
	}
	if strings.Contains(ioInFlightCoverageNote(s, s.Groups...), "块层全族配对") {
		t.Fatal("hidden block detail leaked into member view")
	}
}
