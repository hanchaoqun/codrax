package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestHMC450ResidenceOwners(t *testing.T) {
	group := func(op string, lo, hi float64) tracequery.IOInFlightGroup {
		return tracequery.IOInFlightGroup{
			SourcePath: "a", Layer: "block", EndpointFamily: "block_rq", Dev: "dev", Operation: op,
			AcceptedPairCount: 2, FullResidenceMs: &tracequery.IOInFlightResidenceRange{Min: lo, Max: hi},
		}
	}
	roll := tracequery.IOInFlightOperationRollup{
		SourcePath: "a", Layer: "block", EndpointFamily: "block_rq", Dev: "dev", OperationCount: 2,
		AcceptedPairCount: 4, FullResidenceMs: &tracequery.IOInFlightResidenceRange{Min: 1, Max: 3},
	}
	other := group("B", 0.5, 8)
	other.EndpointFamily = "block_bio"
	stats := &tracequery.IOInFlightStats{Window: &tracequery.IOInFlightWindow{EndTs: 1},
		Groups:           []tracequery.IOInFlightGroup{group("A", 1, 3), other, group("B", 1, 2)},
		OperationRollups: []tracequery.IOInFlightOperationRollup{roll},
	}
	if got := ioResidenceOwners(stats, roll); got != "单笔完整驻留最短见明细第1、3行，最长见明细第1行（1=A、3=B）。" {
		t.Fatal(got)
	}
	for _, bad := range []tracequery.IOInFlightGroup{
		group("A", 1, 3), group("B", 0, 2), group("B", 1, 4), other, {},
	} {
		stats.Groups[2] = bad
		if got := ioResidenceOwners(stats, roll); got != "" {
			t.Fatalf("inconsistent detail projected an owner: %s", got)
		}
	}
	stats.Groups = stats.Groups[:2]
	if got := ioResidenceOwners(stats, roll); got != "" {
		t.Fatal("picked one winner from a partial population")
	}
	stats.Groups = append(stats.Groups, group("B", 1, 2))
	roll.IssueCount = 4
	roll.EndpointWindowCounts = &tracequery.IOInFlightEndpointWindowCounts{BothInside: 4}
	stats.OperationRollups = []tracequery.IOInFlightOperationRollup{roll}
	var b strings.Builder
	if tail := writeIOResidencePreview(&b, stats); tail != "" || !strings.Contains(b.String(), "最短见明细第1、3行") {
		t.Fatal("subtotal lost its tied owners")
	}
	first := b.String()
	b.Reset()
	roll.SourcePath = strings.Repeat("source", 500)
	// Each displayed field is independently capped before line budgeting.
	roll.Layer, roll.EndpointFamily, roll.Dev = roll.SourcePath, roll.SourcePath, roll.SourcePath
	stats.OperationRollups = append(stats.OperationRollups, roll)
	tail := writeIOResidencePreview(&b, stats)
	if b.String() != first || strings.Count(tail, "种操作小计") != 1 || !strings.HasSuffix(tail, "不能据此判断设备排队。\n") {
		t.Fatal("large subtotal split or duplicated")
	}
}
