package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestHMC457BoundaryAllocationIsAtomic(t *testing.T) {
	type owner = tracequery.IOInFlightBoundaryOperation
	op := owner{Operation: "R", CompleteOnly: 2, NeitherInside: 1}
	g := tracequery.IOInFlightOperationRollup{OperationCount: 2, AcceptedPairCount: 3,
		SourcePath: "one", Layer: "block", EndpointFamily: "block_rq", Dev: "8,0",
		EndpointWindowCounts: &tracequery.IOInFlightEndpointWindowCounts{CompleteOnly: 2, NeitherInside: 1},
		BoundaryOperations:   []owner{op},
	}
	s := &tracequery.IOInFlightStats{Window: &tracequery.IOInFlightWindow{EndTs: 1}}
	got := ioInFlightRollupSummary(s, g)
	if !strings.Contains(got, "窗前发起→窗内完成：R×2；两端在窗外：R×1。") || strings.Contains(got, "全获配") || !strings.Contains(got, "窗内发起 0，获配 0") {
		t.Errorf("zero starts are not a successful pairing census: %s", got)
	}
	unbound := g
	unbound.Dev = "unknown"
	if strings.Contains(ioInFlightRollupSummary(s, unbound), "×") {
		t.Error("unbound device named boundary operations")
	}
	for _, allocation := range [][]owner{
		nil, {{Operation: "R", CompleteOnly: 2}},
		{{Operation: "R", IssueOnly: 2, NeitherInside: 1}},
		{{Operation: "R", CompleteOnly: 1}, {Operation: "R", CompleteOnly: 1, NeitherInside: 1}},
		{{Operation: "R", CompleteOnly: -1}, {Operation: "W", CompleteOnly: 3, NeitherInside: 1}},
		{{Operation: "unknown", CompleteOnly: 2, NeitherInside: 1}},
		{{Operation: "R\nW", CompleteOnly: 2, NeitherInside: 1}},
		{{Operation: strings.Repeat("x", 300), CompleteOnly: 2, NeitherInside: 1}},
	} {
		g.BoundaryOperations = allocation
		got := ioInFlightRollupSummary(s, g)
		if strings.Contains(got, "×") || !strings.Contains(got, "仅完成 2、两端在窗外 1") {
			t.Errorf("malformed attribution leaked or changed counts: %s", got)
		}
	}
}
