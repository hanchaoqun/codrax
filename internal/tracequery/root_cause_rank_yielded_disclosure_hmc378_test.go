package tracequery

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// A row of work that only the platform vocabulary classifies, off the chain,
// yields its board seat at the cap (rootCauseItemYieldsBoardSeat). The row it
// yields is still published: on a bounded side lane, with rank 0, behind every
// other row of the board, so no row published without it moves. Every test
// below enters through Run on a capture written to a temporary directory.

// hmc378YieldCapture: the analysed thread app-20 alternates with rival-30 on
// one CPU (its runnable seat and the fragmented-churn row it absorbs);
// verifiers threads record one class-verification span each (built-in
// classified, background); yielded threads record one collection wait each,
// longer than every verification span (classified by the vocabulary alone).
func hmc378YieldCapture(t *testing.T, yielded, verifiers int) *Index {
	t.Helper()
	type line struct {
		us, order int
		text      string
	}
	var lines []line
	add := func(us int, format string, args ...any) {
		lines = append(lines, line{us, len(lines), fmt.Sprintf(format, args...)})
	}
	stamp := func(us int) string { return fmt.Sprintf("11.%06d", us) }
	add(0, "        app-20   (   20) [001] .... %s: sched_switch: prev_comm=idle/1 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=20 next_prio=53", stamp(0))
	for i := 0; i < 10; i++ {
		preempted, back, state := i*800+300, i*800+800, "R+"
		if i == 9 {
			state = "S"
		}
		add(preempted, "        app-20   (   20) [001] .... %s: sched_switch: prev_comm=app prev_pid=20 prev_prio=53 prev_state=R+ ==> next_comm=rival next_pid=30 next_prio=53", stamp(preempted))
		add(back, "      rival-30   (   30) [001] .... %s: sched_switch: prev_comm=rival prev_pid=30 prev_prio=53 prev_state=%s ==> next_comm=app next_pid=20 next_prio=53", stamp(back), state)
	}
	span := func(comm string, tid, cpu, begin, end int, name string) {
		add(begin, "%16s-%d   (    700) [%03d] ....  %s: tracing_mark_write: B|700|%s", comm, tid, cpu, stamp(begin), name)
		add(end, "%16s-%d   (    700) [%03d] ....  %s: tracing_mark_write: E|700", comm, tid, cpu, stamp(end))
	}
	for i := 0; i < verifiers; i++ {
		span(fmt.Sprintf("ver%d", i), 1300+i, 2, 100+i*3, 7100-i*97, fmt.Sprintf("VerifyClass com.example.Lock%d", i))
	}
	for i := 0; i < yielded; i++ {
		span(fmt.Sprintf("gcwait%d", i), 1100+i, 3, 150+i*3, 7750-i*13, "GC: Wait For Completion Alloc")
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].us != lines[j].us {
			return lines[i].us < lines[j].us
		}
		return lines[i].order < lines[j].order
	})
	var b strings.Builder
	b.WriteString("# tracer: nop\n")
	for _, l := range lines {
		b.WriteString(l.text + "\n")
	}
	path := filepath.Join(t.TempDir(), "yield.systrace")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func hmc378YieldBoard(t *testing.T, yielded int) *RootCauseRankResult {
	t.Helper()
	res := Run(hmc378YieldCapture(t, yielded, 15), Query{View: "root_cause_rank", PID: 20, TimeStart: 11.0, TimeEnd: 11.008})
	if res.RootCauseRank == nil || len(res.RootCauseRank.Items) == 0 {
		t.Fatal("the view must publish its board")
	}
	return res.RootCauseRank
}

func hmc378IsCollectionWait(item RootCauseRankItem) bool {
	return item.SpanName == "GC: Wait For Completion Alloc"
}

// hmc378YieldRow: the row's identity and published values. Line numbers are
// left out (also inside the detail row's family key): the two captures
// compared differ in their number of lines.
func hmc378YieldRow(item RootCauseRankItem) string {
	family := hmc378FamilyLines.ReplaceAllString(item.AbsorbedIntoFamily, "")
	return fmt.Sprintf("%s %s rank=%d tier=%s relevance=%s background_rank=%d effective=%.3f impact=%.3f cumulative=%.3f family=%q",
		item.Type, threadLabel(item.Thread), item.Rank, item.Tier, item.ChainRelevance, item.BackgroundRank,
		item.EffectiveImpactMs, item.ImpactMs, item.CumulativeImpactMs, family)
}

var hmc378FamilyLines = regexp.MustCompile(`\|lines:\d+-\d+`)

func hmc378LastCompaction(t *testing.T, rank *RootCauseRankResult) ViewCompaction {
	t.Helper()
	if len(rank.Compactions) == 0 {
		t.Fatalf("the board was compacted, it must say so: %+v", rank.Caveats)
	}
	return rank.Compactions[len(rank.Compactions)-1]
}

func hmc378CompactionCaveats(rank *RootCauseRankResult) []string {
	var out []string
	for _, caveat := range rank.Caveats {
		if strings.HasPrefix(caveat, "root_cause_rank compacted") {
			out = append(out, caveat)
		}
	}
	return out
}

// The row that yields keeps no seat and no ordinal, and it is published.
func TestHMC378YieldedRowIsPublishedWithoutAnOrdinal(t *testing.T) {
	rank := hmc378YieldBoard(t, 1)
	last := rank.Items[len(rank.Items)-1]
	if !hmc378IsCollectionWait(last) {
		t.Fatalf("the row that yielded its seat must stand last on the board:\n%s", hmc378YieldBoardText(rank))
	}
	if last.Rank != 0 || last.Tier != "tertiary" || last.ChainRelevance != "background" || last.EffectiveImpactMs <= 0 {
		t.Fatalf("a yielded row is a supporting row with its own value and no ordinal: %s", hmc378YieldRow(last))
	}
	compaction := hmc378LastCompaction(t, rank)
	if compaction.Emitted != 12 {
		t.Fatalf("the yielded row takes no candidate seat: emitted=%d", compaction.Emitted)
	}
	// The build cap: 12 seated + 5 verification rows that did not enter + the
	// yielded row. The enrichment cap: 12 seated + the yielded row.
	if len(rank.Compactions) != 2 || rank.Compactions[0].Total != 18 || compaction.Total != 13 {
		t.Fatalf("each candidate total counts the disclosed row: %+v", rank.Compactions)
	}
	for i := 0; i < compaction.Emitted; i++ {
		if hmc378IsCollectionWait(rank.Items[i]) {
			t.Fatalf("the yielded row holds a candidate seat at %d:\n%s", i, hmc378YieldBoardText(rank))
		}
	}
	for _, caveat := range hmc378CompactionCaveats(rank) {
		if !strings.Contains(caveat, "; 1 off-chain semantic row(s) below the cap are published as disclosure rows without an ordinal (另 1 行链外语义行以无序数披露行发布)") {
			t.Fatalf("each compaction counts the published yielded row: %s", caveat)
		}
		if strings.Contains(caveat, "gcwait") {
			t.Fatalf("a published row is not counted among the rows that did not enter: %s", caveat)
		}
	}
}

// Nine rows yield; the side lane holds eight, the ninth is counted among the
// rows that did not enter the board, never dropped silently.
func TestHMC378YieldedSideLaneHoldsItsCapAndCountsTheRest(t *testing.T) {
	if rootCauseRankYieldedSideCap != 8 {
		t.Fatalf("the side lane of yielded rows holds eight rows, got %d", rootCauseRankYieldedSideCap)
	}
	rank := hmc378YieldBoard(t, rootCauseRankYieldedSideCap+1)
	var disclosed []RootCauseRankItem
	for _, item := range rank.Items {
		if hmc378IsCollectionWait(item) {
			disclosed = append(disclosed, item)
		}
	}
	if len(disclosed) != rootCauseRankYieldedSideCap {
		t.Fatalf("the side lane holds %d yielded rows, got %d:\n%s", rootCauseRankYieldedSideCap, len(disclosed), hmc378YieldBoardText(rank))
	}
	tail := rank.Items[len(rank.Items)-len(disclosed):]
	for i, item := range tail {
		if !hmc378IsCollectionWait(item) || item.Rank != 0 {
			t.Fatalf("the yielded rows stand last, without an ordinal (%d):\n%s", i, hmc378YieldBoardText(rank))
		}
		// Board order: the longest wait first; the shortest one is cut.
		if want := fmt.Sprintf("gcwait%d-%d", i, 1100+i); threadLabel(item.Thread) != want {
			t.Fatalf("yielded row %d is %s, want %s (board order)", i, threadLabel(item.Thread), want)
		}
	}
	caveats := hmc378CompactionCaveats(rank)
	if len(caveats) == 0 {
		t.Fatal("the compaction must be disclosed")
	}
	for _, caveat := range caveats {
		if !strings.Contains(caveat, "; 8 off-chain semantic row(s) below the cap are published as disclosure rows without an ordinal (另 8 行链外语义行以无序数披露行发布)") {
			t.Fatalf("the compaction counts the eight published yielded rows: %s", caveat)
		}
	}
	// The build cap counts the five verification rows and the ninth wait
	// among the rows that did not enter; the enrichment cap sees the twelve
	// seated rows and the eight disclosed ones.
	if got := caveats[0]; !strings.Contains(got, "; 6 valued candidate row(s) did not enter the published board (on_chain=0/adjacent=0/background=6), largest gc_pause gcwait8-1108") {
		t.Fatalf("the ninth yielded row is counted among the rows that did not enter: %s", got)
	}
	if len(rank.Compactions) != 2 || rank.Compactions[0].Total != 26 || rank.Compactions[1].Total != 20 || rank.Compactions[1].Emitted != 12 {
		t.Fatalf("build: 12 seated + 6 not entered + 8 disclosed = 26; enrichment: 12 + 8 = 20; got %+v", rank.Compactions)
	}
}

// Append only: the board with yielded rows publishes every row of the board
// without them, at the same place, with the same values; the yielded rows
// follow. The lossless detail rows are untouched.
func TestHMC378YieldedRowsLeaveEveryOtherRowInPlace(t *testing.T) {
	control := hmc378YieldBoard(t, 0)
	dense := hmc378YieldBoard(t, rootCauseRankYieldedSideCap+1)
	if len(dense.Items) != len(control.Items)+rootCauseRankYieldedSideCap {
		t.Fatalf("the dense board adds exactly the side lane:\ncontrol:\n%s\ndense:\n%s", hmc378YieldBoardText(control), hmc378YieldBoardText(dense))
	}
	for i, item := range control.Items {
		if got := hmc378YieldRow(dense.Items[i]); got != hmc378YieldRow(item) {
			t.Fatalf("row %d moved:\ncontrol: %s\ndense:   %s", i, hmc378YieldRow(item), got)
		}
	}
	if len(control.AbsorbedItems) == 0 || len(dense.AbsorbedItems) != len(control.AbsorbedItems) {
		t.Fatalf("the fixture keeps one lossless detail row: control=%d dense=%d", len(control.AbsorbedItems), len(dense.AbsorbedItems))
	}
	for i, item := range control.AbsorbedItems {
		if got := hmc378YieldRow(dense.AbsorbedItems[i]); got != hmc378YieldRow(item) {
			t.Fatalf("detail row %d moved:\ncontrol: %s\ndense:   %s", i, hmc378YieldRow(item), got)
		}
	}
}

func hmc378YieldBoardText(rank *RootCauseRankResult) string {
	var b strings.Builder
	for i, item := range rank.Items {
		fmt.Fprintf(&b, "%2d %s lines=%d-%d\n", i, hmc378YieldRow(item), item.LineStart, item.LineEnd)
	}
	for i, item := range rank.AbsorbedItems {
		fmt.Fprintf(&b, "detail %2d %s lines=%d-%d\n", i, hmc378YieldRow(item), item.LineStart, item.LineEnd)
	}
	return b.String()
}

func hmc378SemanticRow(pid int, ms float64, relevance string, vocabulary bool) RootCauseRankItem {
	causality := "background"
	if relevance == "adjacent" {
		causality = "adjacent_to_wakeup_chain"
	}
	return RootCauseRankItem{Type: "gc_pause", Source: "window_stats.trace_spans.semantic", SpanName: fmt.Sprintf("span %d", pid),
		Thread: ThreadRef{Comm: "w", PID: pid, TGID: 700}, ImpactMs: ms, CumulativeImpactMs: ms, EffectiveImpactMs: ms,
		ChainRelevance: relevance, Causality: causality, Confidence: 0.7, platformVocabularyMinted: vocabulary,
		LineStart: pid, LineEnd: pid + 1}
}

// A row that yielded at the build cap stays a disclosure at the enrichment
// cap of the same board, even where that cap has room: it does not come back
// between the rows that were published without it.
func TestHMC378RowThatYieldedStaysADisclosureAtTheNextCap(t *testing.T) {
	context := RootCauseRankItem{Type: "supply_pressure", Source: "window_stats", Thread: ThreadRef{Comm: "ctx", PID: 50}, ImpactMs: 4, CumulativeImpactMs: 4, ChainRelevance: "background", Causality: "background"}
	build := []RootCauseRankItem{hmc378SemanticRow(1100, 9, "background", true), hmc378SemanticRow(1300, 7, "background", false),
		hmc378SemanticRow(1301, 6, "background", false), hmc378SemanticRow(1302, 5, "background", false), context}
	sortRootCauseRankItems(build, true)
	board, _, _, total, emitted, _, _ := truncateRootCauseRankCandidatesAndSideRows(build, 3)
	if total != 4 || emitted != 3 || board[len(board)-1].Thread.PID != 1100 {
		t.Fatalf("the build cap: the vocabulary row yields and is published last (total=%d emitted=%d):\n%s", total, emitted, hmc378ItemsText(board))
	}
	// A later pass folds one seated row away: the next cap has room.
	enrich := append([]RootCauseRankItem(nil), board[1:]...)
	sortRootCauseRankItems(enrich, true)
	again, capDead, _, total, emitted, _, _ := truncateRootCauseRankCandidatesAndSideRows(enrich, 3)
	if total != 3 || emitted != 2 || len(capDead) != 0 {
		t.Fatalf("the disclosure counts among the candidates and takes no seat: total=%d emitted=%d dead=%d", total, emitted, len(capDead))
	}
	last := again[len(again)-1]
	if last.Thread.PID != 1100 || again[len(again)-2].Type != "supply_pressure" {
		t.Fatalf("the yielded row stays behind every row published without it:\n%s", hmc378ItemsText(again))
	}
	assignRootCauseRankOrdinalsAndTiers(again)
	if again[len(again)-1].Rank != 0 {
		t.Fatalf("the disclosure takes no ordinal: %s", hmc378YieldRow(again[len(again)-1]))
	}
}

// An adjacent row that yields takes no adjacent ordinal; the adjacent rows
// that keep their seats keep their ordinals.
func TestHMC378AdjacentYieldedRowTakesNoOrdinal(t *testing.T) {
	items := []RootCauseRankItem{hmc378SemanticRow(1100, 9, "adjacent", true), hmc378SemanticRow(1300, 7, "adjacent", false),
		hmc378SemanticRow(1301, 6, "adjacent", false), hmc378SemanticRow(1302, 5, "adjacent", false)}
	sortRootCauseRankItems(items, true)
	board, _, _, _, emitted, _, _ := truncateRootCauseRankCandidatesAndSideRows(items, 3)
	assignRootCauseRankOrdinalsAndTiers(board)
	if emitted != 3 || len(board) != 4 {
		t.Fatalf("three seats and one disclosure:\n%s", hmc378ItemsText(board))
	}
	for i, want := range []int{1, 2, 3, 0} {
		if board[i].Rank != want {
			t.Fatalf("row %d: rank %d, want %d:\n%s", i, board[i].Rank, want, hmc378ItemsText(board))
		}
	}
	if board[3].Thread.PID != 1100 || board[3].Tier != "tertiary" {
		t.Fatalf("the yielded adjacent row is the last row, supporting tier: %s", hmc378YieldRow(board[3]))
	}
}

// The record order: the board's rows, the lossless detail rows, then the
// yielded rows; positions are 1-based.
func TestHMC378RecordOrderPutsYieldedRowsLast(t *testing.T) {
	a, b := hmc378SemanticRow(1, 1, "background", false), hmc378SemanticRow(2, 1, "background", false)
	y1, y2 := hmc378SemanticRow(3, 1, "background", true), hmc378SemanticRow(4, 1, "background", true)
	y1.yieldedSeatDisclosure, y2.yieldedSeatDisclosure = true, true
	d := hmc378SemanticRow(5, 1, "background", false)
	rows, positions := RootCauseRankRecordOrder([]RootCauseRankItem{a, y1, b, y2}, []RootCauseRankItem{d})
	var got []int
	for _, row := range rows {
		got = append(got, row.Thread.PID)
	}
	if fmt.Sprint(got) != "[1 2 5 3 4]" || fmt.Sprint(positions) != "[1 4 2 5]" {
		t.Fatalf("record order %v positions %v", got, positions)
	}
	rows, positions = RootCauseRankRecordOrder([]RootCauseRankItem{a, b}, []RootCauseRankItem{d})
	if len(rows) != 3 || rows[2].Thread.PID != 5 || fmt.Sprint(positions) != "[1 2]" {
		t.Fatalf("without a yielded row the order is items then detail: %v", positions)
	}
}

func hmc378ItemsText(items []RootCauseRankItem) string {
	var b strings.Builder
	for i, item := range items {
		fmt.Fprintf(&b, "%2d %s\n", i, hmc378YieldRow(item))
	}
	return b.String()
}

// The enrichment cap of a board whose only candidate left is a row carried
// as a disclosure from the build cap: no seat is published, the disclosure
// is, and the compaction is still counted.
func TestHMC378EnrichmentCapWithOnlyACarriedDisclosure(t *testing.T) {
	carried := hmc378SemanticRow(1100, 9, "background", true)
	carried.yieldedSeatDisclosure = true
	q := Query{PID: 20, TimeStart: 11.0, TimeEnd: 11.008, Limit: 3}
	rank := enrichRootCauseRankWithScheduler(q, RootCauseRankResult{Target: ThreadRef{Comm: "app", PID: 20, TGID: 20}, Items: []RootCauseRankItem{carried}}, SchedulerLatencyResult{}, WindowStats{}, ChainResult{})
	if len(rank.Items) != 1 || rank.Items[0].Thread.PID != 1100 || rank.Items[0].Rank != 0 {
		t.Fatalf("the carried disclosure stays published without an ordinal:\n%s", hmc378ItemsText(rank.Items))
	}
	if len(rank.Compactions) != 1 || rank.Compactions[0].Total != 1 || rank.Compactions[0].Emitted != 0 {
		t.Fatalf("the cap counts the disclosure among its candidates: %+v", rank.Compactions)
	}
}

// The board's evidence facts (bounded list) keep every fact of the board
// without yielded rows, in place: the yielded rows come after the lossless
// detail row, so the fact limit reaches them first.
func TestHMC378EvidenceFactsKeepEveryFactPublishedWithoutTheYieldedRows(t *testing.T) {
	query := Query{View: "root_cause_rank", PID: 20, TimeStart: 11.0, TimeEnd: 11.008}
	control := Run(hmc378YieldCapture(t, 0, 15), query).EvidencePack
	dense := Run(hmc378YieldCapture(t, rootCauseRankYieldedSideCap+1, 15), query).EvidencePack
	fact := func(f EvidenceFact) string {
		return fmt.Sprintf("%s|%s|%s|%.2f", f.Subject, f.Predicate, f.Object, f.Confidence)
	}
	var detail bool
	for i, f := range control {
		detail = detail || f.Object == "fragmented_runnable_wait"
		if i >= len(dense) || fact(dense[i]) != fact(f) {
			t.Fatalf("evidence fact %d moved or left: %s", i, fact(f))
		}
	}
	if !detail || len(control) >= 16 {
		t.Fatalf("the fixture keeps the detail row's fact below the fact limit: %d facts", len(control))
	}
	for _, f := range dense[len(control):] {
		if f.Subject[:6] != "gcwait" || f.Predicate != "root_cause_tertiary" {
			t.Fatalf("only yielded rows follow the facts published without them: %s", fact(f))
		}
	}
}
