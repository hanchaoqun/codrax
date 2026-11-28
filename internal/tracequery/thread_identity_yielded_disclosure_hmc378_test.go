package tracequery

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The result lists the identity of every renamed thread it names, bounded
// (threadDisplayIdentityCap), in face-class then TID order. A row that yielded
// its board seat is published behind every other row; the identity list keeps
// that promise: the identities listed without the yielded rows come first, in
// their own order, and a thread only a yielded row names takes a place left
// over (HMC378 R1, user ruling U-378-1; lane review of R1, finding B1: every
// bounded consumer of the board).

// hmc378RenamedYieldCapture is hmc378YieldCapture with every span thread
// recorded under a second name on the row that ends its span, so each has an
// identity to disclose.
func hmc378RenamedYieldCapture(t *testing.T, yielded, verifiers int) *Index {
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
	span := func(comm, renamed string, tid, cpu, begin, end int, name string) {
		add(begin, "%16s-%d   (    700) [%03d] ....  %s: tracing_mark_write: B|700|%s", comm, tid, cpu, stamp(begin), name)
		add(end, "%16s-%d   (    700) [%03d] ....  %s: tracing_mark_write: E|700", renamed, tid, cpu, stamp(end))
	}
	for i := 0; i < verifiers; i++ {
		span(fmt.Sprintf("ver%d", i), fmt.Sprintf("verifier%d", i), 1300+i, 2, 100+i*3, 7100-i*97, fmt.Sprintf("VerifyClass com.example.Lock%d", i))
	}
	for i := 0; i < yielded; i++ {
		span(fmt.Sprintf("gcwait%d", i), fmt.Sprintf("collector%d", i), 1100+i, 3, 150+i*3, 7750-i*13, "GC: Wait For Completion Alloc")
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
	path := filepath.Join(t.TempDir(), "renamed-yield.systrace")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

// hmc378IdentityRow: an identity without its line numbers (the two captures
// compared differ in their number of lines).
func hmc378IdentityRow(id ThreadDisplayIdentity) string {
	var names []string
	for _, n := range id.Names {
		names = append(names, n.Comm)
	}
	return fmt.Sprintf("%d %s %s", id.TID, id.DisplayComm, strings.Join(names, "|"))
}

// The yielded row's thread is also named by the window statistics and the
// evidence pack (a later face class), so before R1 its identity stood in that
// class; the yielded row must not lift it ahead of the threads the board names.
// The reference list is the identity publication of the same result with the
// yielded rows taken off its board.
func TestHMC378YieldedRowsThreadIdentityStandsBehindEveryIdentityListedWithoutIt(t *testing.T) {
	idx := hmc378RenamedYieldCapture(t, 1, 15)
	query := Query{View: "root_cause_rank", PID: 20, TimeStart: 11.0, TimeEnd: 11.008}
	with := Run(idx, query)
	board := *with.RootCauseRank
	board.Items = nil
	yielded := 0
	for _, item := range with.RootCauseRank.Items {
		if item.yieldedSeatDisclosure {
			yielded++
			continue
		}
		board.Items = append(board.Items, item)
	}
	if yielded != 1 {
		t.Fatalf("fixture: one yielded row, got %d", yielded)
	}
	reference := with
	reference.RootCauseRank = &board
	reference = publishThreadDisplayIdentity(idx, query, reference)
	if len(reference.ThreadIdentities) == 0 {
		t.Fatal("fixture: identities to disclose")
	}
	if len(with.ThreadIdentities) < len(reference.ThreadIdentities) {
		t.Fatalf("the yielded row cost an identity: %d -> %d", len(reference.ThreadIdentities), len(with.ThreadIdentities))
	}
	for i, id := range reference.ThreadIdentities {
		if got, want := hmc378IdentityRow(with.ThreadIdentities[i]), hmc378IdentityRow(id); got != want {
			t.Fatalf("identity %d moved or changed with the yielded row: %q, want %q\nreference: %v\nwith:      %v", i, got, want, reference.ThreadIdentities, with.ThreadIdentities)
		}
	}
	listed := map[int]bool{}
	for _, id := range reference.ThreadIdentities {
		listed[id.TID] = true
	}
	for _, id := range with.ThreadIdentities[len(reference.ThreadIdentities):] {
		if listed[id.TID] {
			t.Fatalf("an identity is listed twice: %q", hmc378IdentityRow(id))
		}
	}
}

// At the cap, a thread only a yielded row names takes no place of a thread
// the result names without it.
func TestHMC378IdentityOrderKeepsTheListWithoutYieldedRowsAtTheCap(t *testing.T) {
	listed, referenced := map[int]int{}, map[int]int{}
	for tid := 200; tid < 232; tid++ {
		listed[tid], referenced[tid] = 2, 2
	}
	referenced[100] = 2 // only a yielded row names it; lower TID, same class
	got := threadDisplayIdentityOrderKeeping(referenced, listed, nil, 32)
	want := threadDisplayIdentityOrder(listed, nil, 32)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("at the cap the list is the list without the yielded row:\n got %v\nwant %v", got, want)
	}
	got = threadDisplayIdentityOrderKeeping(referenced, listed, nil, 33)
	if len(got) != 33 || got[32] != 100 || fmt.Sprint(got[:32]) != fmt.Sprint(want) {
		t.Fatalf("with room the yielded row's thread takes the place left over: %v", got)
	}
}
