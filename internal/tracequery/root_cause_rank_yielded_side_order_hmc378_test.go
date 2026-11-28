package tracequery

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Two properties of the side lane of yielded rows that the boards of the
// other HMC378 tests do not reach: a target self seat that the cap displaced
// keeps its place ahead of every yielded row, and the compaction caveat counts
// exactly the rows published as disclosures when the cap falls among the
// vocabulary rows, so that some of them keep their seats while others yield.

// A board whose twelve candidate seats go to dependency rows: the analysed
// thread's own on-chain seat is displaced by the cap and kept on the self
// side lane; with yielded > 0, rows that only the vocabulary classifies, off
// the chain, die at the same cap and yield their seats.
func hmc378SelfSideAndYieldItems(yielded int) []RootCauseRankItem {
	target := ThreadRef{Comm: "app", PID: 100}
	var items []RootCauseRankItem
	for i := 0; i < 12; i++ {
		row := capfix1Row("on_chain", "dep", 300+i, 20.0-float64(i))
		row.Causality = "on_wakeup_chain"
		items = append(items, row)
	}
	self := capfix1Row("on_chain", target.Comm, target.PID, 1.0)
	self.Causality = "on_wakeup_chain"
	self.SubjectIsAnalysisTarget = true
	items = append(items, self)
	for i := 0; i < yielded; i++ {
		row := capfix1Row("background", fmt.Sprintf("gcwait%d", i), 1100+i, 30.0-float64(i))
		row.Type = "gc_pause"
		row.platformVocabularyMinted = true
		items = append(items, row)
	}
	sortRootCauseRankItems(items, true)
	return items
}

// The self seat that the cap displaced stands where it stands on the board
// without yielded rows, with the same fields; the yielded rows stand after it.
func TestHMC378CapDisplacedSelfSeatStandsAheadOfTheYieldedRows(t *testing.T) {
	without, _, selfWithout, _, _, _, _ := truncateRootCauseRankCandidatesAndSideRows(hmc378SelfSideAndYieldItems(0), 12)
	with, _, selfWith, _, _, _, sideEmitted := truncateRootCauseRankCandidatesAndSideRows(hmc378SelfSideAndYieldItems(2), 12)
	if selfWithout != 1 || selfWith != 1 {
		t.Fatalf("fixture: the cap must displace the target's own seat onto the self side lane: %d / %d", selfWithout, selfWith)
	}
	selfAt := func(items []RootCauseRankItem) int {
		for i, item := range items {
			if item.SubjectIsAnalysisTarget {
				return i
			}
		}
		return -1
	}
	at, atWith := selfAt(without), selfAt(with)
	if at < 0 || atWith != at || !reflect.DeepEqual(with[atWith], without[at]) {
		t.Fatalf("the displaced self seat moved or changed: index %d -> %d\nwithout %+v\nwith    %+v", at, atWith, without, with)
	}
	if len(with) != len(without)+2 || !reflect.DeepEqual(with[:len(without)], without) {
		t.Fatalf("every row published without the yielded rows keeps its index and fields:\nwithout %+v\nwith    %+v", without, with)
	}
	for _, item := range with[len(without):] {
		if !item.yieldedSeatDisclosure || item.SubjectIsAnalysisTarget {
			t.Fatalf("only yielded rows stand after the rows published without them: %+v", item)
		}
	}
	if sideEmitted != len(without)-12 {
		t.Fatalf("the side rows emitted before the yielded lane are the board's own: %d, want %d", sideEmitted, len(without)-12)
	}
}

// The cap falls among the vocabulary rows: three of them keep a candidate seat
// and three yield. Both compaction caveats count the three published as
// disclosures, and both candidate totals count every row.
func TestHMC378CompactionCaveatCountsOnlyTheRowsPublishedAsDisclosures(t *testing.T) {
	rank := hmc378BoardOf(t, 6, 7)
	seated, yielded := 0, 0
	emitted := hmc378LastCompaction(t, rank).Emitted
	for i, item := range rank.Items {
		if !item.platformVocabularyMinted {
			continue
		}
		switch {
		case item.yieldedSeatDisclosure:
			yielded++
			if i < emitted || item.Rank != 0 {
				t.Fatalf("a yielded row holds a candidate seat or an ordinal at %d:\n%s", i, hmc378YieldBoardText(rank))
			}
		default:
			seated++
			if i >= emitted {
				t.Fatalf("a vocabulary row that kept its seat stands outside the seats at %d:\n%s", i, hmc378YieldBoardText(rank))
			}
		}
	}
	if seated != 3 || yielded != 3 {
		t.Fatalf("fixture: the cap must fall among the vocabulary rows (seated %d, yielded %d):\n%s", seated, yielded, hmc378YieldBoardText(rank))
	}
	caveats := hmc378CompactionCaveats(rank)
	want := "; 3 off-chain semantic row(s) below the cap are published as disclosure rows without an ordinal (另 3 行链外语义行以无序数披露行发布)"
	if len(caveats) != 2 {
		t.Fatalf("both caps compact this board: %q", caveats)
	}
	for _, caveat := range caveats {
		if !strings.HasSuffix(caveat, want) {
			t.Fatalf("the caveat must count exactly the published disclosure rows:\n got %q\nwant suffix %q", caveat, want)
		}
	}
	if len(rank.Compactions) != 2 {
		t.Fatalf("both caps record their compaction: %+v", rank.Compactions)
	}
	for _, c := range rank.Compactions {
		if c.Total != 15 || c.Emitted != 12 {
			t.Fatalf("each candidate total counts every row, the seats stay twelve: %+v", rank.Compactions)
		}
	}
}

func hmc378BoardOf(t *testing.T, yielded, verifiers int) *RootCauseRankResult {
	t.Helper()
	res := Run(hmc378YieldCapture(t, yielded, verifiers), Query{View: "root_cause_rank", PID: 20, TimeStart: 11.0, TimeEnd: 11.008})
	if res.RootCauseRank == nil || len(res.RootCauseRank.Items) == 0 {
		t.Fatal("the view must publish its board")
	}
	return res.RootCauseRank
}
