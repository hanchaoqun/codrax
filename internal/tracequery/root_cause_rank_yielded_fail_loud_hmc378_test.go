package tracequery

import (
	"fmt"
	"strings"
	"testing"
)

// A row that yielded its board seat is published as a disclosure row without
// an ordinal (rootCauseRankYieldedSideCap); it is not a ranked row. The
// fail-loud on deterministic semantic work (semanticSpanRankFailLoudCaveat)
// is decided from the ranked rows alone, so it stands exactly where it stood
// before such rows were published, and where disclosure rows stand beside the
// ranked rows its words say so. Without a disclosure row its words are the
// words it had before.

const hmc378SemanticFailLoudPrefix = "window_stats.trace_spans holds "

func hmc378SemanticFailLoudCaveats(rank *RootCauseRankResult) []string {
	var out []string
	for _, caveat := range rank.Caveats {
		if strings.HasPrefix(caveat, hmc378SemanticFailLoudPrefix) {
			out = append(out, caveat)
		}
	}
	return out
}

// The only semantic rows of the board yielded their seats: the ranked rows
// carry no semantic row, so the fail-loud stands, counts the ranked rows as
// it did before the disclosure rows were published, and names the disclosure
// rows. The second case has many more classified families than disclosure
// rows (the cap lets one ranked row in; the built-in classified rows did not
// enter the board).
func TestHMC378SemanticFailLoudStandsWhenTheOnlySemanticRowsYield(t *testing.T) {
	cases := []struct {
		name               string
		yielded, verifiers int
		limit              int
		disclosed, ranked  int
		spans, families    int
	}{
		{name: "one yielded row", yielded: 1, verifiers: 0, limit: 2, disclosed: 1, ranked: 4, spans: 1, families: 1},
		{name: "families beyond the disclosure rows", yielded: 3, verifiers: 15, limit: 1, disclosed: 3, ranked: 3, spans: 18, families: 18},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Run(hmc378YieldCapture(t, tc.yielded, tc.verifiers), Query{View: "root_cause_rank", PID: 20, TimeStart: 11.0, TimeEnd: 11.008, Limit: tc.limit})
			rank := res.RootCauseRank
			if rank == nil {
				t.Fatal("the view must publish its board")
			}
			disclosed, ranked := 0, 0
			for _, item := range rank.Items {
				switch {
				case item.yieldedSeatDisclosure:
					if !rootCauseItemIsSemanticSpanWork(item) {
						t.Fatalf("fixture: every disclosure row must be semantic work:\n%s", hmc378ItemsText(rank.Items))
					}
					disclosed++
				case rootCauseItemIsSemanticSpanWork(item):
					t.Fatalf("fixture: the ranked rows must carry no semantic row:\n%s", hmc378ItemsText(rank.Items))
				default:
					ranked++
				}
			}
			if disclosed != tc.disclosed || ranked != tc.ranked {
				t.Fatalf("fixture: %d disclosure and %d ranked rows, want %d and %d:\n%s", disclosed, ranked, tc.disclosed, tc.ranked, hmc378ItemsText(rank.Items))
			}
			want := fmt.Sprintf("window_stats.trace_spans holds %d classified semantic optimization span(s) across %d same-thread famil(ies) but root_cause_rank published 0 semantic rows besides %d disclosure row(s) without an ordinal (%d row(s) published in total besides them); the ranked causes are incomplete for deterministic-optimization accounting — inspect window_stats.trace_spans directly", tc.spans, tc.families, tc.disclosed, tc.ranked)
			got := hmc378SemanticFailLoudCaveats(rank)
			if len(got) != 1 || got[0] != want {
				t.Fatalf("the ranked rows carry no semantic row, so the fail-loud must stand once and name the disclosure rows:\n got %q\nwant %q\nboard:\n%s", got, want, hmc378ItemsText(rank.Items))
			}
		})
	}
}

// A ranked semantic row beside disclosure rows silences the fail-loud, as any
// published semantic row did before.
func TestHMC378SemanticFailLoudStaysSilentBesideARankedSemanticRow(t *testing.T) {
	rank := hmc378YieldBoard(t, 3)
	ranked, disclosed := false, 0
	for _, item := range rank.Items {
		if item.yieldedSeatDisclosure {
			disclosed++
		} else if rootCauseItemIsSemanticSpanWork(item) {
			ranked = true
		}
	}
	if !ranked || disclosed == 0 {
		t.Fatalf("fixture: a ranked semantic row beside disclosure rows:\n%s", hmc378ItemsText(rank.Items))
	}
	if got := hmc378SemanticFailLoudCaveats(rank); len(got) != 0 {
		t.Fatalf("a ranked semantic row must silence the fail-loud: %q", got)
	}
}

// An off-chain vocabulary row that keeps its seat is a ranked semantic row,
// not a disclosure row: only the engine's yieldedSeatDisclosure mark makes a
// disclosure row. Such a row silences the fail-loud exactly as it did before
// disclosure rows were published, alone on the board and beside a vocabulary
// row of the same kind that yielded its seat. No built-in classified row is
// ranked in either case, so the seated vocabulary row is the only one that
// can silence it.
func TestHMC378SemanticFailLoudStaysSilentBesideASeatedVocabularyRow(t *testing.T) {
	cases := []struct {
		name              string
		yielded, limit    int
		seated, disclosed int
	}{
		{name: "the only semantic row keeps its seat", yielded: 1, limit: 0, seated: 1, disclosed: 0},
		{name: "one vocabulary row keeps its seat and another yields", yielded: 2, limit: 3, seated: 1, disclosed: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Run(hmc378YieldCapture(t, tc.yielded, 0), Query{View: "root_cause_rank", PID: 20, TimeStart: 11.0, TimeEnd: 11.008, Limit: tc.limit})
			rank := res.RootCauseRank
			if rank == nil {
				t.Fatal("the view must publish its board")
			}
			seated, disclosed := 0, 0
			for _, item := range rank.Items {
				switch {
				case item.yieldedSeatDisclosure:
					disclosed++
				case rootCauseItemYieldsBoardSeat(item):
					seated++
				case rootCauseItemIsSemanticSpanWork(item):
					t.Fatalf("fixture: no built-in classified semantic row may be ranked:\n%s", hmc378ItemsText(rank.Items))
				}
			}
			if seated != tc.seated || disclosed != tc.disclosed {
				t.Fatalf("fixture: %d seated vocabulary and %d disclosure rows, want %d and %d:\n%s", seated, disclosed, tc.seated, tc.disclosed, hmc378ItemsText(rank.Items))
			}
			if got := hmc378SemanticFailLoudCaveats(rank); len(got) != 0 {
				t.Fatalf("a seated vocabulary row is a ranked semantic row and must silence the fail-loud: %q\nboard:\n%s", got, hmc378ItemsText(rank.Items))
			}
		})
	}
}

// The words of the fail-loud: without a disclosure row they are the words it
// had before disclosure rows existed, byte for byte; with them the ranked
// rows are counted alone and the disclosure rows are named; a disclosure row
// never silences it and a ranked semantic row always does.
func TestHMC378SemanticFailLoudWordsAndCounts(t *testing.T) {
	stats := WindowStats{TraceSpans: []TraceSpanSummary{
		{Name: "JIT compiling x", SemanticClass: "jit_compile", DurationMs: 5, Thread: ThreadRef{Comm: "w", PID: 7}},
		{Name: "VerifyClass y", SemanticClass: "class_verification", DurationMs: 3, Thread: ThreadRef{Comm: "w", PID: 7}},
		{Name: "Choreographer#doFrame", DurationMs: 9},
	}}
	ranked := []RootCauseRankItem{{Type: "runnable_wait"}, {Type: "supply_pressure"}}
	caveat, ok := semanticSpanRankFailLoudCaveat(stats, ranked)
	const before = "window_stats.trace_spans holds 2 classified semantic optimization span(s) across 2 same-thread famil(ies) but root_cause_rank published 0 semantic rows (2 row(s) published in total); the ranked causes are incomplete for deterministic-optimization accounting — inspect window_stats.trace_spans directly"
	if !ok || caveat != before {
		t.Fatalf("without a disclosure row the fail-loud keeps its words:\n got %q (%v)\nwant %q", caveat, ok, before)
	}
	withDisclosures := append(append([]RootCauseRankItem(nil), ranked...),
		RootCauseRankItem{Type: "gc_pause", yieldedSeatDisclosure: true},
		RootCauseRankItem{Type: "jit_compile", yieldedSeatDisclosure: true})
	caveat, ok = semanticSpanRankFailLoudCaveat(stats, withDisclosures)
	const beside = "window_stats.trace_spans holds 2 classified semantic optimization span(s) across 2 same-thread famil(ies) but root_cause_rank published 0 semantic rows besides 2 disclosure row(s) without an ordinal (2 row(s) published in total besides them); the ranked causes are incomplete for deterministic-optimization accounting — inspect window_stats.trace_spans directly"
	if !ok || caveat != beside {
		t.Fatalf("disclosure rows neither silence the fail-loud nor count among the ranked rows:\n got %q (%v)\nwant %q", caveat, ok, beside)
	}
	withRankedSemantic := append(append([]RootCauseRankItem(nil), withDisclosures...), RootCauseRankItem{Type: "class_verification"})
	if caveat, ok := semanticSpanRankFailLoudCaveat(stats, withRankedSemantic); ok {
		t.Fatalf("a ranked semantic row silences the fail-loud beside disclosure rows: %q", caveat)
	}
}
