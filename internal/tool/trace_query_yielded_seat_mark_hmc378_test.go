package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// The engine's decision that a row yielded its board seat travels with that
// row's record as one typed mark, so every bounded consumer of the ledger
// reads the same decision. Exactly the published yielded rows carry it.
func TestHMC378YieldedRowRecordsCarryTheEngineMarkAndNoOtherRecordDoes(t *testing.T) {
	mark := types.TraceNoteKeyRankSeatYielded + "=true"
	for _, yielded := range []int{0, 1, 8} {
		// On this capture every collection-wait thread (gcwait*) is a row
		// that only the vocabulary classifies, off the chain, and yields its
		// seat to the fifteen verification rows.
		result, native := hmc378ToolYieldQuery(t, yielded)
		if native.RootCauseRank == nil {
			t.Fatalf("yielded=%d: the view must publish its board", yielded)
		}
		published := 0
		for _, item := range native.RootCauseRank.Items {
			if strings.HasPrefix(item.Thread.Comm, "gcwait") {
				if item.Rank != 0 {
					t.Fatalf("yielded=%d: fixture: %s holds ordinal %d", yielded, item.Thread.Comm, item.Rank)
				}
				published++
			}
		}
		if published != yielded {
			t.Fatalf("yielded=%d: fixture: %d published yielded rows", yielded, published)
		}
		_, records := hmc378RankRecords(t, result)
		marked := 0
		for pos, record := range records {
			n := 0
			for _, note := range record.RichNotes {
				if strings.HasPrefix(strings.TrimSpace(note), types.TraceNoteKeyRankSeatYielded+"=") {
					n++
					if strings.TrimSpace(note) != mark {
						t.Fatalf("yielded=%d: record %d carries the mark with another value: %q", yielded, pos, note)
					}
				}
			}
			if n > 1 {
				t.Fatalf("yielded=%d: record %d carries the mark %d times", yielded, pos, n)
			}
			is := types.TraceObservationRankSeatYielded(record)
			if is != (n == 1) {
				t.Fatalf("yielded=%d: record %d: the typed predicate (%v) disagrees with its note", yielded, pos, is)
			}
			if is {
				marked++
				if !strings.HasPrefix(record.Subject, "gcwait") {
					t.Fatalf("yielded=%d: record %d of %s carries the mark, but it is not a yielded row", yielded, pos, record.Subject)
				}
			}
		}
		// Rows beyond the record limit have no record; every record of a
		// published yielded row is marked.
		want := 0
		for _, record := range records {
			if strings.HasPrefix(record.Subject, "gcwait") {
				want++
			}
		}
		if marked != want {
			t.Fatalf("yielded=%d: %d records of yielded rows, %d marked", yielded, want, marked)
		}
	}
}
