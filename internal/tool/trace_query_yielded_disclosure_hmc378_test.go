package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A row of work that only the platform vocabulary classifies, off the chain,
// yields its board seat at the cap. It is published on a bounded side lane
// without an ordinal and takes the last record positions, behind the board's
// rows and behind its lossless detail rows: no record that is published
// without it changes position, subject, predicate, object or value, and the
// record limit downstream reaches these rows first. Public entry: the
// trace_query tool on a capture written to a temporary directory.

// hmc378ToolYieldCapture: the analysed thread app-20 alternates with rival-30
// on one CPU (its runnable seat and the fragmented-churn row that seat
// absorbs as lossless detail); verifiers threads record one class-verification
// span each; yielded threads record one collection wait each, longer than
// every verification span.
func hmc378ToolYieldCapture(t *testing.T, yielded, verifiers int) string {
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
	return path
}

func hmc378ToolYieldQuery(t *testing.T, yielded int) (types.ToolResult, tracequery.Result) {
	t.Helper()
	return hmc376QueryTarget(t, hmc378ToolYieldCapture(t, yielded, 15), "root_cause_rank", map[string]any{"pid": 20, "target_scope": "thread"}, 11.0, 11.008)
}

var hmc378RankRecordPosition = regexp.MustCompile(`#root_cause_rank:(\d+)$`)

// hmc378RankRecords: the rank records of one result by record position, each
// as its subject, predicate, object, value and unit.
func hmc378RankRecords(t *testing.T, result types.ToolResult) (map[int]string, map[int]types.ObservationRecord) {
	t.Helper()
	text, records := map[int]string{}, map[int]types.ObservationRecord{}
	for _, record := range result.Observations {
		m := hmc378RankRecordPosition.FindStringSubmatch(record.ID)
		if m == nil {
			continue
		}
		pos, _ := strconv.Atoi(m[1])
		if _, dup := records[pos]; dup {
			t.Fatalf("two rank records at position %d", pos)
		}
		records[pos] = record
		text[pos] = fmt.Sprintf("subject=%s predicate=%s object=%s value=%v unit=%s", record.Subject, record.Predicate, record.Object, record.Value, record.Unit)
	}
	return text, records
}

func hmc378SortedPositions(m map[int]string) []int {
	var out []int
	for pos := range m {
		out = append(out, pos)
	}
	sort.Ints(out)
	return out
}

// Every rank record of the board without yielded rows keeps its position,
// subject, predicate, object and value on the board with them; the yielded
// rows take the positions after every one of them, the lossless detail row
// included.
func TestHMC378DisclosedRowsTakeTheLastRecordPositions(t *testing.T) {
	controlResult, control := hmc378ToolYieldQuery(t, 0)
	denseResult, dense := hmc378ToolYieldQuery(t, 9)
	if len(control.RootCauseRank.AbsorbedItems) == 0 {
		t.Fatal("the fixture must keep a lossless detail row: it is the record a disclosed row could displace")
	}
	before, _ := hmc378RankRecords(t, controlResult)
	after, records := hmc378RankRecords(t, denseResult)
	positions := hmc378SortedPositions(before)
	if len(positions) != len(control.RootCauseRank.Items)+len(control.RootCauseRank.AbsorbedItems) {
		t.Fatalf("every row of the control board publishes a record, got %d", len(positions))
	}
	for _, pos := range positions {
		if after[pos] != before[pos] {
			t.Fatalf("rank record %d changed:\nwithout yielded rows: %s\nwith yielded rows:    %s", pos, before[pos], after[pos])
		}
	}
	last := positions[len(positions)-1]
	var disclosed []int
	for _, pos := range hmc378SortedPositions(after) {
		if _, kept := before[pos]; !kept {
			disclosed = append(disclosed, pos)
		}
	}
	if len(disclosed) != 8 {
		t.Fatalf("eight yielded rows are published, got %d records: %v", len(disclosed), disclosed)
	}
	for i, pos := range disclosed {
		if pos != last+1+i {
			t.Fatalf("the yielded rows take the positions after every other record: %v after %d", disclosed, last)
		}
		record := records[pos]
		if want := fmt.Sprintf("gcwait%d-%d", i, 1100+i); !strings.Contains(record.Subject, want) {
			t.Fatalf("record %d is %s, want %s (board order)", pos, record.Subject, want)
		}
		if got := hmc376RecordNote(record, types.TraceNoteKeyRank); got != "" && got != "0" {
			t.Fatalf("a yielded row publishes no ordinal: rank=%q %v", got, record.RichNotes)
		}
		if hmc376RecordNote(record, types.TraceNoteKeyChainRelevance) != "background" || record.Role == types.AnswerAggregateRolePrincipalAnswer {
			t.Fatalf("a yielded row is a supporting background row, never a principal cause: %s %v", record.Role, record.RichNotes)
		}
	}
	if len(dense.RootCauseRank.Items) != len(control.RootCauseRank.Items)+8 {
		t.Fatalf("the board grows by the eight disclosed rows only: %d -> %d", len(control.RootCauseRank.Items), len(dense.RootCauseRank.Items))
	}
}

// The tool's text summary lists the board's rows in the same order as their
// records: board rows, the lossless detail rows, then the yielded rows (the
// summary fallback reader keys a record's identity on that order).
func TestHMC378SummaryListsDisclosedRowsInRecordOrder(t *testing.T) {
	result, _ := hmc378ToolYieldQuery(t, 1)
	summary := result.Summary
	if raw, err := os.ReadFile(traceQueryHMC378FullSummaryPath(result)); err == nil {
		summary = string(raw)
	}
	at := strings.Index(summary, "## Root cause rank\n")
	if at < 0 {
		t.Fatalf("the summary has no rank section:\n%s", summary)
	}
	section := summary[at:]
	if next := strings.Index(section[1:], "\n## "); next >= 0 {
		section = section[:next+1]
	}
	detail, disclosed, rows := -1, -1, 0
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "- rank=") {
			continue
		}
		if strings.Contains(line, " type=fragmented_runnable_wait ") {
			detail = rows
		}
		if strings.Contains(line, " thread=gcwait0-1100 ") {
			disclosed = rows
		}
		rows++
	}
	if detail < 0 || disclosed != rows-1 || disclosed < detail {
		t.Fatalf("the yielded row is the last rank row, after the lossless detail row (detail row %d, yielded row %d of %d):\n%s", detail, disclosed, rows, section)
	}
}

// traceQueryHMC378FullSummaryPath: where the tool stored a summary it cut
// (empty when it kept the whole text inline).
func traceQueryHMC378FullSummaryPath(result types.ToolResult) string {
	const marker = "Full content at "
	at := strings.Index(result.Summary, marker)
	if at < 0 {
		return ""
	}
	rest := result.Summary[at+len(marker):]
	if end := strings.IndexAny(rest, " \n"); end >= 0 {
		rest = rest[:end]
	}
	return strings.TrimSpace(rest)
}

// hmc378EngineYieldedRow returns a row the engine published because it
// yielded its seat (it carries the engine's own mark, which no typed field
// reproduces).
func hmc378EngineYieldedRow(t *testing.T) tracequery.RootCauseRankItem {
	t.Helper()
	idx, err := tracequery.BuildIndex(t.Context(), hmc378ToolYieldCapture(t, 1, 15))
	if err != nil {
		t.Fatal(err)
	}
	rank := tracequery.Run(idx, tracequery.Query{View: "root_cause_rank", PID: 20, TimeStart: 11.0, TimeEnd: 11.008}).RootCauseRank
	if rank == nil || len(rank.Items) == 0 || rank.Items[len(rank.Items)-1].SpanName != "GC: Wait For Completion Alloc" {
		t.Fatalf("the engine must publish the yielded row last: %+v", rank)
	}
	return rank.Items[len(rank.Items)-1]
}

// The rank summary's restricted-ready fields name rows by record positions:
// a yielded row standing ahead of the rows that hold restricted time (in any
// order the board's rows arrive) leaves every field on the row that holds it,
// with the seat's own constraint judgment.
func TestHMC378RestrictedReadyFieldsReadTheRecordOrder(t *testing.T) {
	result := hmc377R16TwoSeatResult(
		hmc377R16Claim(tracequery.RootCauseShareClaimAnchored, tracequery.RootCauseShareHolderChainSeat, 8.000, "seat-walked"),
		hmc377R16Claim(tracequery.RootCauseShareClaimUnwalked, tracequery.RootCauseShareHolderUnwalkedSeat, 3.364, "seat-unwalked"))
	rank := *result.RootCauseRank
	rank.Items = append([]tracequery.RootCauseRankItem{hmc378EngineYieldedRow(t)}, rank.Items...)
	result.RootCauseRank = &rank
	got := hmc377R17PreviewFields(hmc377R16Run(t, result).preview)
	want := map[string]string{
		"board_order=3": " cpu_restricted_ready_inside_this_row=8.000ms restricted_ready_account_ms=18.308" + hmc377R17Judgment,
		"board_order=4": " cpu_restricted_ready_inside_this_row=3.364ms restricted_ready_account_ms=18.308",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("the restricted-ready fields moved with a yielded row ahead of them:\ngot  %v\nwant %v", got, want)
	}
}

// At the record limit. The board without its yielded row publishes exactly as
// many rank records as the limit allows, its lossless detail row last; with
// the yielded row every one of those records keeps its position, subject,
// predicate, object and value, and the limit cuts the yielded row — never a
// record that was published without it.
func TestHMC378RecordLimitCutsTheDisclosedRowFirst(t *testing.T) {
	_, control := hmc378ToolYieldQuery(t, 0)
	rank := *control.RootCauseRank
	limit := traceQueryWidthTypedFamilyRowCap()
	if len(rank.AbsorbedItems) == 0 || len(rank.Items)+len(rank.AbsorbedItems) >= limit {
		t.Fatalf("the fixture keeps a lossless detail row below the record limit %d: %d + %d", limit, len(rank.Items), len(rank.AbsorbedItems))
	}
	// Rank-0 context rows of distinct threads fill the board up to the limit.
	pad := rank.Items[len(rank.Items)-1]
	if pad.Rank != 0 || pad.Tier != tracequery.RootCauseTierContextOnly {
		t.Fatalf("the padding row is a rank-0 context row: %s", hmc376RowLabel(pad))
	}
	items := append([]tracequery.RootCauseRankItem(nil), rank.Items...)
	for pid := 5000; len(items)+len(rank.AbsorbedItems) < limit; pid++ {
		row := pad
		row.Thread.PID, row.Thread.Comm = pid, fmt.Sprintf("ctx%d", pid)
		items = append(items, row)
	}
	records := func(board []tracequery.RootCauseRankItem) (map[int]string, map[int]types.ObservationRecord) {
		result := control
		published := rank
		published.Items = board
		result.RootCauseRank = &published
		return hmc378RankRecords(t, types.ToolResult{Observations: traceQueryTypedObservations(result, "capture.ftrace", "payload", "raw", "", time.Unix(0, 0).UTC())})
	}
	before, _ := records(items)
	if len(before) != limit {
		t.Fatalf("the board without the yielded row fills the record limit: %d records, limit %d", len(before), limit)
	}
	after, published := records(append(append([]tracequery.RootCauseRankItem(nil), items...), hmc378EngineYieldedRow(t)))
	for pos, record := range before {
		if after[pos] != record {
			t.Fatalf("rank record %d changed at the record limit:\nwithout the yielded row: %s\nwith the yielded row:    %s", pos, record, after[pos])
		}
	}
	for pos, record := range published {
		if _, kept := before[pos]; !kept || strings.Contains(record.Subject, "gcwait") {
			t.Fatalf("the record limit cuts the yielded row first; record %d is %s %s", pos, record.Subject, record.Object)
		}
	}
}
