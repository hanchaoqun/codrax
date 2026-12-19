package tool

import (
	"math"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC438IOCrossOperationOnly(t *testing.T) {
	const body = "reader-40 (40) [001] .... 1.001000: block_rq_issue: 8,0 R 4096 () 1000 + 8 [reader]\n" +
		"irq-80 (2) [001] .... 1.002000001: block_rq_complete: 8,0 R () 1000 + 8 [0]\n" +
		"writer-60 (60) [003] .... 1.002000001: block_rq_issue: 8,0 W 4096 () 6000 + 8 [writer]\n" +
		"irq-83 (2) [003] .... 1.003000: block_rq_complete: 8,0 W () 6000 + 8 [0]\n"
	bus, _, _ := ioActivityPublicQuery(t, body, map[string]any{"time_start": 1, "time_end": 1.01})
	for _, table := range types.BuildAnswerSemanticViewForBusContext(bus).RuntimeMeasurementContract.Choices() {
		if table.View != types.RuntimeMeasurementDistribution || !strings.HasSuffix(table.ObservationID, "#"+types.RuntimeIOInFlightGroupsPredicate) {
			continue
		}
		rows := table.RowDetails()
		if len(rows) != 3 || !strings.Contains(rows[0], "发起完成同刻0处") || !strings.Contains(rows[1], "发起完成同刻0处") ||
			!strings.Contains(rows[2], "发起完成同刻1处，首处1.002000001s（发1完1）") {
			t.Fatalf("subtotal must not borrow a detail event or lose precision: %v", rows)
		}
		return
	}
	t.Fatal("missing cross-operation distribution")
}

func TestHMC438IOOptionalEndpointEvidence(t *testing.T) {
	s := &tracequery.IOInFlightStats{Window: &tracequery.IOInFlightWindow{StartTs: 0, EndTs: 1}}
	g := tracequery.IOInFlightGroup{AcceptedPairCount: 2, IssueCount: 1,
		EndpointWindowCounts: &tracequery.IOInFlightEndpointWindowCounts{IssueOnly: 1, CompleteOnly: 1}}
	first := &tracequery.IOInFlightSimultaneousPoint{Ts: 0, Issues: 1, Completions: 1}
	for _, bad := range []*tracequery.IOInFlightSimultaneousEndpoints{
		nil, {}, {Count: -1}, {Count: 0, First: first}, {Count: 1}, {Count: 2, First: first},
	} {
		g.SimultaneousEndpoints = bad
		note := ioInFlightEndpointNote(s, g)
		if note == "" || strings.Contains(note, "同刻") != (bad != nil && bad.Count == 0 && bad.First == nil) {
			t.Errorf("legacy, empty or inconsistent endpoint evidence: %s", note)
		}
	}
	g.SimultaneousEndpoints = &tracequery.IOInFlightSimultaneousEndpoints{Count: 1, First: first}
	if !strings.Contains(ioInFlightEndpointNote(s, g), "首处0.000000s") {
		t.Fatal("lost a true zero timestamp")
	}
	for _, ts := range []float64{-1, 1, math.Inf(1), math.NaN()} {
		first.Ts = ts
		if strings.Contains(ioInFlightEndpointNote(s, g), "同刻") {
			t.Errorf("out-of-window endpoint %g acquired a witness", ts)
		}
	}
	first.Ts = 0
	for _, p := range []tracequery.IOInFlightSimultaneousPoint{{Issues: 2, Completions: 1}, {Issues: 1, Completions: 0}} {
		g.SimultaneousEndpoints.First = &p
		if strings.Contains(ioInFlightEndpointNote(s, g), "同刻") {
			t.Error("inconsistent point counts acquired a witness")
		}
	}
	g.SimultaneousEndpoints.First = first
	g.EndpointWindowCounts = &tracequery.IOInFlightEndpointWindowCounts{BothInside: 1, NeitherInside: 1}
	if strings.Contains(ioInFlightEndpointNote(s, g), "同刻") {
		t.Error("the two sides cannot be the same positive-duration pair")
	}
}
