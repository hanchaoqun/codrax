package tool

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// The complete original Honeybird reboot capture (no evaluation case reads
// this window): its board yields one seat, and the row that yielded is
// published last, without an ordinal, behind 38 board rows and 7 lossless
// detail rows. The record limit reaches it first: its record would take
// position 46 and is not emitted, so no record published without it moves.
// Opt-in: requires CODRAX_HMC377_HONEYBIRD_REBOOT.
func TestHMC378WholeOriginalRecordLimitReachesTheDisclosedRowFirst(t *testing.T) {
	path := hmc376Original(t, "CODRAX_HMC377_HONEYBIRD_REBOOT",
		"54405241db707b901057b41a5c94e69a3fc233425fdf7a1f745e43585cf248d4", 124269104)
	result, native := hmc376QueryTarget(t, path, "root_cause_rank", map[string]any{"pid": 10566, "target_scope": "thread"}, 162.372184, 163.616645)
	rank := native.RootCauseRank
	if rank == nil || len(rank.Items) != 39 || len(rank.AbsorbedItems) != 7 {
		t.Fatalf("board of 38 rows, one disclosed row and 7 detail rows expected: %+v", rank)
	}
	last := rank.Items[38]
	if last.Rank != 0 || last.Tier != "tertiary" || last.ChainRelevance != "background" || last.Type != "gc_pause" ||
		fmt.Sprintf("%s-%d", last.Thread.Comm, last.Thread.PID) != "OS_FFRT_2_1-10714" || math.Abs(last.ImpactMs-21.887) > 0.0015 ||
		!strings.HasPrefix(last.SpanName, "H:PartialGC::RunPhases") {
		t.Fatalf("the yielded collection row is published last without an ordinal: %s", hmc376RowLabel(last))
	}
	for i, item := range rank.Items[:38] {
		if strings.HasPrefix(item.SpanName, "H:PartialGC::RunPhases") && item.Thread.PID == 10714 {
			t.Fatalf("the yielded row holds a board place at %d", i)
		}
	}
	if len(rank.Compactions) != 2 || rank.Compactions[0].Total != 602 || rank.Compactions[1].Total != 260 || rank.Compactions[1].Emitted != 12 {
		t.Fatalf("the candidate totals count the disclosed row (602 at the build cap, 260 at the enrichment cap): %+v", rank.Compactions)
	}
	_, records := hmc378RankRecords(t, result)
	if _, ok := records[46]; ok {
		t.Fatalf("the disclosed row's record (position 46) is beyond the record limit and must not be emitted")
	}
	for pos, record := range records {
		if pos > 45 || (strings.HasSuffix(record.Subject, "-10714") && record.Object == "gc_pause") {
			t.Fatalf("record %d: no record follows the 45 published without the disclosed row, and none is the disclosed row: %s %s", pos, record.Subject, record.Object)
		}
	}
}
