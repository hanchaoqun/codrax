package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC456PeakOnlyOnSubtotal(t *testing.T) {
	const body = "io-40 (40) [003] .... 1.000000: block_rq_issue: 8,0 R 4096 () 0 + 8 [io]\n" +
		"io-40 (40) [003] .... 1.001000: block_rq_issue: 8,0 R 4096 () 8 + 8 [io]\n" +
		"irq-2 (2) [003] .... 1.003000: block_rq_complete: 8,0 R () 8 + 8 [0]\n" +
		"io-40 (40) [003] .... 1.003000: block_rq_issue: 8,0 W 4096 () 16 + 8 [io]\n" +
		"irq-2 (2) [003] .... 1.006000: block_rq_complete: 8,0 W () 16 + 8 [0]\n" +
		"irq-2 (2) [003] .... 1.009000: block_rq_complete: 8,0 R () 0 + 8 [0]\n"
	result, native := ioInFlightPresencePublicQuery(t, body, "window_stats")
	s := native.WindowStats.IOInFlight
	if len(s.Groups) != 2 || len(s.OperationRollups) != 1 {
		t.Fatal("missing domain")
	}
	const want = "合并峰值持续5 ms：仅一种操作在途2 ms，多种操作同时在途3 ms。"
	if got := ioInFlightRollupSummary(s, s.OperationRollups[0]); !strings.Contains(got, want) {
		t.Errorf("missing peak composition in subtotal preview: %s", got)
	}
	roll := s.OperationRollups[0]
	if roll.PeakComposition == nil {
		t.Fatal("missing peak partition")
	}
	mix := *roll.PeakComposition
	roll.PeakComposition = nil
	if ioMergedPeakNote(roll) != "" {
		t.Fatal("missing partition rendered as measured zero")
	}
	mix.MultipleOperationsMs++
	roll.PeakComposition = &mix
	if ioMergedPeakNote(roll) != "" {
		t.Fatal("composition does not add up to this peak")
	}
	for _, r := range result.Observations {
		if r.Predicate != types.RuntimeIOInFlightGroupsPredicate {
			continue
		}
		p, ok := types.DecodeRuntimeMeasurementPublication(r)
		if !ok || len(p.Tables) != 2 {
			t.Fatal("lost grouped publication")
		}
		if strings.Contains(strings.Join(p.Tables[0].Notes, ""), want) {
			t.Fatal("merged peak attached to a detail row")
		}
		rows := p.Tables[1]
		if rows.Grouping == nil || rows.Grouping.DetailRows != 2 || len(rows.Rows) != 3 || len(rows.RowDetailOffsets) < 3 {
			t.Fatal("missing subtotal address")
		}
		if details := rows.RowDetails(); len(details) != 3 || !strings.Contains(details[2], want) ||
			strings.Count(strings.Join(rows.Notes, ""), want) != 1 {
			t.Fatal("native distribution did not bind a single peak explanation")
		}
		return
	}
	t.Fatal("missing grouped observation")
}
