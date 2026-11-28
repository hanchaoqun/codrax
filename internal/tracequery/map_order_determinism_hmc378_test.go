package tracequery

// R-378-7 §6 (instrument finding F2): identical runs of one query must publish
// identical bytes. Float sums taken in Go map iteration order printed
// different last digits from run to run, and the payload digest (the
// publication id) changed with them; equal values left to a stable sort kept
// map order and moved rows. These pins rebuild the index for every run (the
// maps are walked anew each time) and compare the published bytes, then pin
// each summing site on its own to the one fixed order: ascending map key.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

type hmc378MapOrderThread struct {
	pid, tgid, prio, cpu int
	comm                 string
}

// hmc378MapOrderCapture writes a four-CPU round-robin schedule of 40 threads
// in two processes with nanosecond timestamps just above one second, so the
// durations carry full float mantissas and a sum over many buckets rounds
// differently in different orders. uniform=true gives every slice the same
// length, so equal bucket totals are everywhere.
func hmc378MapOrderCapture(uniform bool) string {
	var threads []hmc378MapOrderThread
	for i := 0; i < 24; i++ {
		threads = append(threads, hmc378MapOrderThread{pid: 1001 + i, tgid: 1000, prio: 120, cpu: i % 4, comm: fmt.Sprintf("wa%02d", i)})
	}
	for i := 0; i < 16; i++ {
		threads = append(threads, hmc378MapOrderThread{pid: 2001 + i, tgid: 2000, prio: 110, cpu: i % 4, comm: fmt.Sprintf("wb%02d", i)})
	}
	type line struct {
		ns   int64
		cpu  int
		text string
	}
	var lines []line
	prefix := func(t hmc378MapOrderThread) string { return fmt.Sprintf("%16s-%-5d (%5d)", t.comm, t.pid, t.tgid) }
	stamp := func(ns int64) string { return fmt.Sprintf("%d.%09d", ns/1_000_000_000, ns%1_000_000_000) }
	seed := uint64(7)
	next := func(n int64) int64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int64(seed>>33) % n
	}
	for cpu := 0; cpu < 4; cpu++ {
		var mine []hmc378MapOrderThread
		for _, t := range threads {
			if t.cpu == cpu {
				mine = append(mine, t)
			}
		}
		ns := int64(1_200_000_000 + cpu*3_017)
		leftIn := map[int]string{}
		var current *hmc378MapOrderThread
		for round := 0; round < 6; round++ {
			for i := range mine {
				incoming := mine[i]
				run := int64(100_000)
				if !uniform {
					run = 37_000 + next(211_000)
				}
				if current == nil {
					lines = append(lines, line{ns, cpu, fmt.Sprintf("%16s-%-5d (-----) [%03d] .... %s: sched_switch: prev_comm=swapper/%d prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=%s next_pid=%d next_prio=%d",
						"<idle>", 0, cpu, stamp(ns), cpu, incoming.comm, incoming.pid, incoming.prio)})
				} else {
					if state := leftIn[incoming.pid]; state == "D" || state == "S" {
						lead := int64(7_000)
						if !uniform {
							lead = 1_000 + next(30_000)
						}
						lines = append(lines, line{ns - lead, cpu, fmt.Sprintf("%s [%03d] .... %s: sched_wakeup: comm=%s pid=%d prio=%d target_cpu=%03d",
							prefix(*current), cpu, stamp(ns-lead), incoming.comm, incoming.pid, incoming.prio, cpu)})
					}
					state := []string{"D", "R", "S"}[(i+round)%3]
					leftIn[current.pid] = state
					lines = append(lines, line{ns, cpu, fmt.Sprintf("%s [%03d] .... %s: sched_switch: prev_comm=%s prev_pid=%d prev_prio=%d prev_state=%s ==> next_comm=%s next_pid=%d next_prio=%d",
						prefix(*current), cpu, stamp(ns), current.comm, current.pid, current.prio, state, incoming.comm, incoming.pid, incoming.prio)})
				}
				picked := incoming
				current = &picked
				ns += run
			}
		}
		lines = append(lines, line{ns, cpu, fmt.Sprintf("%s [%03d] .... %s: sched_switch: prev_comm=%s prev_pid=%d prev_prio=%d prev_state=S ==> next_comm=swapper/%d next_pid=0 next_prio=120",
			prefix(*current), cpu, stamp(ns), current.comm, current.pid, current.prio, cpu)})
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].ns != lines[j].ns {
			return lines[i].ns < lines[j].ns
		}
		return lines[i].cpu < lines[j].cpu
	})
	var b strings.Builder
	b.WriteString("# tracer: nop\n")
	for _, l := range lines {
		b.WriteString(l.text + "\n")
	}
	return b.String()
}

func hmc378MapOrderCaptureFile(t *testing.T, uniform bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "map-order.systrace")
	if err := os.WriteFile(path, []byte(hmc378MapOrderCapture(uniform)), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func hmc378MapOrderQuery(view string) Query {
	return Query{View: view, PID: 1001, TimeStart: 1.2, TimeEnd: 1.3}
}

// hmc378FreshIndex builds a new index from the file. BuildIndex serves a
// small complete build from the package's index cache, so the cache is
// replaced first (as the anchor and baseline tests do): state memoized on the
// index (the thread display ledger and its kin) is then built anew too, and a
// map walk inside it is repeated like every other. The tests that call this
// are not parallel, so no other test sees the cache change under it.
func hmc378FreshIndex(t *testing.T, path string) *Index {
	t.Helper()
	indexCache = newTraceIndexCache(traceIndexCacheBudgetBytes)
	idx, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

// hmc378FreshRun builds a new index from the file and runs one view; nothing
// is shared between two calls but the file.
func hmc378FreshRun(t *testing.T, path, view string) (Result, []byte) {
	t.Helper()
	idx := hmc378FreshIndex(t, path)
	result := Run(idx, hmc378MapOrderQuery(view))
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return result, raw
}

func hmc378FlatLeaves(prefix string, v any, out map[string]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			hmc378FlatLeaves(prefix+"."+k, child, out)
		}
	case []any:
		for i, child := range x {
			hmc378FlatLeaves(fmt.Sprintf("%s[%d]", prefix, i), child, out)
		}
	default:
		encoded, _ := json.Marshal(x)
		out[prefix] = string(encoded)
	}
}

// hmc378FirstDifferences names up to n leaves where two payloads differ.
func hmc378FirstDifferences(a, b []byte, n int) []string {
	var va, vb any
	_ = json.Unmarshal(a, &va)
	_ = json.Unmarshal(b, &vb)
	la, lb := map[string]string{}, map[string]string{}
	hmc378FlatLeaves("$", va, la)
	hmc378FlatLeaves("$", vb, lb)
	keys := map[string]bool{}
	for k := range la {
		keys[k] = true
	}
	for k := range lb {
		keys[k] = true
	}
	var out []string
	for _, k := range sortedKeys(keys) {
		if la[k] != lb[k] {
			out = append(out, fmt.Sprintf("%s: %s / %s", k, la[k], lb[k]))
			if len(out) == n {
				break
			}
		}
	}
	return out
}

func TestHMC378RepeatedRunsOverFreshIndexesPublishIdenticalBytes(t *testing.T) {
	for _, uniform := range []bool{false, true} {
		path := hmc378MapOrderCaptureFile(t, uniform)
		if hmc378FreshIndex(t, path) == hmc378FreshIndex(t, path) {
			t.Fatal("premise: every run builds its own index")
		}
		for _, view := range []string{"window_stats", "root_cause_rank", "wakeup_chain"} {
			t.Run(fmt.Sprintf("uniform=%v/%s", uniform, view), func(t *testing.T) {
				_, first := hmc378FreshRun(t, path, view)
				for run := 2; run <= 8; run++ {
					_, again := hmc378FreshRun(t, path, view)
					if string(again) != string(first) {
						t.Fatalf("run %d published other bytes than run 1 (%d vs %d B); first differing leaves:\n  %s",
							run, len(again), len(first), strings.Join(hmc378FirstDifferences(first, again, 8), "\n  "))
					}
				}
			})
		}
	}
}

// hmc378FullMantissaRunning builds running buckets whose sums depend on the
// order they are added in: process 100 has twelve threads, each on three
// CPUs, process 200 has one thread whose three buckets are 0.1, 0.2 and
// 0.3 ms ((0.1+0.2)+0.3 and (0.3+0.2)+0.1 differ in the last bit).
func hmc378FullMantissaRunning() (map[string]ThreadDuration, map[int]ThreadRef) {
	running := map[string]ThreadDuration{}
	catalog := map[int]ThreadRef{100: {PID: 100, TGID: 100, Comm: "proc100"}, 200: {PID: 200, TGID: 200, Comm: "proc200"}}
	line := 10
	add := func(pid, tgid, cpu int, ms float64) {
		thread := ThreadRef{PID: pid, Comm: fmt.Sprintf("task%d", pid)}
		catalog[pid] = ThreadRef{PID: pid, TGID: tgid, Comm: thread.Comm}
		line++
		running[threadCPUKey(thread, cpu)] = ThreadDuration{Thread: thread, CPU: cpu, DurationMs: ms, LineStart: line, LineEnd: line + 100, Priority: 120, PriorityClass: "raw_scheduler_prio"}
	}
	seed := uint64(11)
	for pid := 101; pid <= 112; pid++ {
		for cpu := 0; cpu < 3; cpu++ {
			seed = seed*6364136223846793005 + 1442695040888963407
			add(pid, 100, (pid+cpu)%4, float64(seed>>20)/7.0e9)
		}
	}
	add(201, 200, 0, 0.1)
	add(201, 200, 1, 0.2)
	add(201, 200, 2, 0.3)
	return running, catalog
}

// hmc378OracleAscendingKeys is the tests' own ascending key order. The pins
// compute their expected sums with it rather than with the product helper
// sortedKeys, so a helper that walks in any other order (descending, by
// length) is told apart by the sum pins too, not only by the tie pins.
func hmc378OracleAscendingKeys[K int | string, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

// hmc378SumInKeyOrder adds the selected buckets in ascending key order and,
// for the non-vacuity premise, in descending key order.
func hmc378SumInKeyOrder(running map[string]ThreadDuration, keep func(ThreadDuration) bool) (ascending, descending float64) {
	keys := hmc378OracleAscendingKeys(running)
	for _, key := range keys {
		if td := running[key]; keep(td) {
			ascending += td.DurationMs
		}
	}
	for i := len(keys) - 1; i >= 0; i-- {
		if td := running[keys[i]]; keep(td) {
			descending += td.DurationMs
		}
	}
	return ascending, descending
}

func TestHMC378CPUOccupancySumsRunningBucketsInKeyOrder(t *testing.T) {
	running, catalog := hmc378FullMantissaRunning()
	proc100 := func(td ThreadDuration) bool { return td.Thread.PID >= 101 && td.Thread.PID <= 112 }
	all := func(ThreadDuration) bool { return true }
	thread201 := func(td ThreadDuration) bool { return td.Thread.PID == 201 }
	wantProc, reverseProc := hmc378SumInKeyOrder(running, proc100)
	wantBand, reverseBand := hmc378SumInKeyOrder(running, all)
	wantThread, reverseThread := hmc378SumInKeyOrder(running, thread201)
	if wantProc == reverseProc || wantBand == reverseBand || wantThread == reverseThread {
		t.Fatalf("premise: the fixture's sums must depend on the order (process %v/%v, band %v/%v, thread %v/%v)",
			wantProc, reverseProc, wantBand, reverseBand, wantThread, reverseThread)
	}
	for call := 0; call < 64; call++ {
		occ := computeCPUOccupancyStats(Query{}, 0, running, nil, nil, catalog, nil, 16, false)
		if occ == nil || len(occ.PriorityBands) != 1 {
			t.Fatalf("call %d: occupancy %+v", call, occ)
		}
		if got := occ.PriorityBands[0].RunningMs; got != wantBand {
			t.Fatalf("call %d: priority band running %v, want the key-order sum %v", call, got, wantBand)
		}
		gotProc := b1623Process(t, occ, 100).RunningMs
		if gotProc != wantProc {
			t.Fatalf("call %d: process 100 running %v, want the key-order sum %v", call, gotProc, wantProc)
		}
		found := false
		for _, row := range occ.TopThreads {
			if row.Thread.PID == 201 {
				found = true
				if row.RunningMs != wantThread {
					t.Fatalf("call %d: thread 201 running %v, want the key-order sum %v", call, row.RunningMs, wantThread)
				}
			}
		}
		if !found {
			t.Fatalf("call %d: thread 201 missing from %+v", call, occ.TopThreads)
		}
	}
}

func TestHMC378CapOverflowSumsEvictedGroupsInKeyOrder(t *testing.T) {
	running, _ := hmc378FullMantissaRunning()
	top := topThreadDurations(running, 8)
	kept := map[string]bool{}
	for _, td := range top {
		kept[threadCPUKey(td.Thread, td.CPU)] = true
	}
	evicted := func(td ThreadDuration) bool { return !kept[threadCPUKey(td.Thread, td.CPU)] }
	want, reverse := hmc378SumInKeyOrder(running, evicted)
	if want == reverse {
		t.Fatalf("premise: the evicted sum must depend on the order (%v / %v)", want, reverse)
	}
	for call := 0; call < 64; call++ {
		groups, total := threadDurationCapOverflow(running, top)
		if groups != len(running)-len(top) || total != want {
			t.Fatalf("call %d: overflow %d groups %v ms, want %d groups and the key-order sum %v", call, groups, total, len(running)-len(top), want)
		}
	}
}

func TestHMC378ProcessDomainCensusSumsRunningBucketsInKeyOrder(t *testing.T) {
	idx, err := BuildIndex(context.Background(), hmc378MapOrderCaptureFile(t, false))
	if err != nil {
		t.Fatal(err)
	}
	q := normalizeQuery(idx, hmc378MapOrderQuery("window_stats"))
	catalog := buildThreadCatalog(idx, q)
	// Buckets of the capture's process 1000 with order-dependent values; the
	// census reads membership from the capture's catalog.
	running := map[string]ThreadDuration{}
	seed := uint64(5)
	line := 10
	for pid := 1001; pid <= 1024; pid++ {
		thread := ThreadRef{PID: pid, Comm: fmt.Sprintf("wa%02d", pid-1001)}
		for cpu := 0; cpu < 3; cpu++ {
			seed = seed*6364136223846793005 + 1442695040888963407
			line++
			running[threadCPUKey(thread, cpu)] = ThreadDuration{Thread: thread, CPU: cpu, DurationMs: float64(seed>>20) / 7.0e9, LineStart: line, LineEnd: line + 1}
		}
	}
	thread := ThreadRef{PID: 1001, Comm: "wa00"}
	running[threadCPUKey(thread, 0)] = ThreadDuration{Thread: thread, CPU: 0, DurationMs: 0.1, LineStart: 1, LineEnd: 2}
	running[threadCPUKey(thread, 1)] = ThreadDuration{Thread: thread, CPU: 1, DurationMs: 0.2, LineStart: 3, LineEnd: 4}
	running[threadCPUKey(thread, 2)] = ThreadDuration{Thread: thread, CPU: 2, DurationMs: 0.3, LineStart: 5, LineEnd: 6}
	want, reverse := hmc378SumInKeyOrder(running, func(ThreadDuration) bool { return true })
	wantMember, reverseMember := hmc378SumInKeyOrder(running, func(td ThreadDuration) bool { return td.Thread.PID == 1001 })
	if want == reverse || wantMember == reverseMember {
		t.Fatalf("premise: the census sums must depend on the order (%v/%v, %v/%v)", want, reverse, wantMember, reverseMember)
	}
	var first *ProcessDomainCensus
	for call := 0; call < 64; call++ {
		census := computeProcessDomainCensus(idx, q, running, catalog, nil, 30, false)
		if census == nil {
			t.Fatal("process-domain census missing")
		}
		if census.TotalRunningMs != want {
			t.Fatalf("call %d: total running %v, want the key-order sum %v", call, census.TotalRunningMs, want)
		}
		member := false
		for _, row := range census.TopThreads {
			if row.Thread.PID == 1001 {
				member = true
				if row.RunningMs != wantMember {
					t.Fatalf("call %d: member 1001 running %v, want the key-order sum %v", call, row.RunningMs, wantMember)
				}
			}
		}
		if !member {
			t.Fatalf("call %d: member 1001 missing from the roster", call)
		}
		if first == nil {
			first = census
		} else if !reflect.DeepEqual(first, census) {
			t.Fatalf("call %d: census differs from call 0", call)
		}
	}
}

// Equal bucket totals keep the key order: the uniform capture gives many
// threads the same running time, and the capped top list must neither move
// its rows nor change which rows it keeps between runs.
func TestHMC378TopRunningTiesKeepKeyOrder(t *testing.T) {
	path := hmc378MapOrderCaptureFile(t, true)
	first, _ := hmc378FreshRun(t, path, "window_stats")
	if first.WindowStats == nil || len(first.WindowStats.TopRunning) < 2 {
		t.Fatalf("window stats missing top running: %+v", first.WindowStats)
	}
	rows := first.WindowStats.TopRunning
	ties := 0
	for i := 1; i < len(rows); i++ {
		if rows[i].DurationMs == rows[i-1].DurationMs {
			ties++
			if a, b := threadCPUKey(rows[i-1].Thread, rows[i-1].CPU), threadCPUKey(rows[i].Thread, rows[i].CPU); a > b {
				t.Fatalf("equal totals out of key order at %d: %s before %s", i, a, b)
			}
		}
	}
	if ties == 0 {
		t.Fatalf("premise: the uniform capture must tie top running rows: %+v", rows)
	}
	for run := 2; run <= 8; run++ {
		again, _ := hmc378FreshRun(t, path, "window_stats")
		if !reflect.DeepEqual(again.WindowStats.TopRunning, rows) {
			t.Fatalf("run %d keeps other top running rows", run)
		}
	}
}

// hmc378SomeOrderSumsOtherwise reports whether adding values in some other
// order than the given one gives another float sum (all permutations; the
// callers pass a handful of CPUs).
func hmc378SomeOrderSumsOtherwise(values []float64, inOrder float64) bool {
	var permute func(rest []float64, sum float64) bool
	permute = func(rest []float64, sum float64) bool {
		if len(rest) == 0 {
			return sum != inOrder
		}
		for i := range rest {
			next := append(append([]float64{}, rest[:i]...), rest[i+1:]...)
			if permute(next, sum+rest[i]) {
				return true
			}
		}
		return false
	}
	return len(values) <= 8 && permute(values, 0)
}

// other_cpu_idle_ms adds the idle time of every other CPU in ascending CPU
// order (the runnable context and the scheduler latency items share it).
func TestHMC378OtherCPUIdleSumsInCPUOrder(t *testing.T) {
	path := hmc378MapOrderCaptureFile(t, false)
	orderDependent := 0
	for run := 1; run <= 24; run++ {
		result, _ := hmc378FreshRun(t, path, "window_stats")
		stats := result.WindowStats
		if stats == nil || len(stats.RunnableContext) == 0 {
			t.Fatalf("runnable context missing: %+v", stats)
		}
		idle := map[int]float64{}
		for _, cpu := range stats.CPU {
			idle[cpu.CPU] = cpu.IdleMs
		}
		for _, row := range stats.RunnableContext {
			if row.CPU < 0 {
				continue
			}
			var others []float64
			for _, cpu := range hmc378OracleAscendingKeys(idle) {
				if cpu != row.CPU {
					others = append(others, idle[cpu])
				}
			}
			want := 0.0
			for _, ms := range others {
				want += ms
			}
			if hmc378SomeOrderSumsOtherwise(others, want) {
				orderDependent++
			}
			if row.OtherCPUIdleMs != want {
				t.Fatalf("run %d: %s other_cpu_idle_ms %v, want the CPU-order sum %v", run, threadLabel(row.Thread), row.OtherCPUIdleMs, want)
			}
		}
	}
	if orderDependent == 0 {
		t.Fatal("premise: some row's other-CPU idle sum must depend on the order")
	}
}

// A CPU-constraint row adds the idle time of every other CPU in ascending
// CPU order (nanosecond stamps just above one second give the idle totals
// full mantissas, so the order shows in the last digits).
func TestHMC378CPUConstraintOtherCPUIdleSumsInCPUOrder(t *testing.T) {
	var lines []string
	seed := uint64(3)
	next := func(n int64) int64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int64(seed>>33) % n
	}
	stamp := func(ns int64) string { return fmt.Sprintf("%d.%09d", ns/1_000_000_000, ns%1_000_000_000) }
	type entry struct {
		ns   int64
		text string
	}
	var entries []entry
	for cpu := 0; cpu < 6; cpu++ {
		comm, pid, info := fmt.Sprintf("w%d", cpu), 50+cpu, ""
		if cpu == 0 {
			comm, pid, info = "app", 100, " next_info=3,4,1,0,0 cg=top-app"
		}
		ns := int64(1_200_000_000 + cpu*3_001)
		for round := 0; round < 6; round++ {
			entries = append(entries, entry{ns, fmt.Sprintf("idle/%d-0 (0) [%03d] .... %s: sched_switch: prev_comm=idle/%d prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=%s next_pid=%d next_prio=120%s",
				cpu, cpu, stamp(ns), cpu, comm, pid, info)})
			ns += 300_000 + next(900_000)
			entries = append(entries, entry{ns, fmt.Sprintf("%s-%d (%d) [%03d] .... %s: sched_switch: prev_comm=%s prev_pid=%d prev_prio=120 prev_state=S ==> next_comm=idle/%d next_pid=0 next_prio=120",
				comm, pid, pid, cpu, stamp(ns), comm, pid, cpu)})
			ns += 300_000 + next(900_000)
		}
	}
	sortEntries := func() {
		for i := 1; i < len(entries); i++ {
			for j := i; j > 0 && entries[j].ns < entries[j-1].ns; j-- {
				entries[j], entries[j-1] = entries[j-1], entries[j]
			}
		}
	}
	sortEntries()
	for _, e := range entries {
		lines = append(lines, e.text)
	}
	path := filepath.Join(t.TempDir(), "constraint-idle.systrace")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	q := Query{PID: 100, TimeStart: 1.2, TimeEnd: 1.22, TraceFlavorHint: TraceFlavorHarmonyHitrace, MinDurationMs: 0.05, Limit: 8}
	orderDependent := false
	for run := 0; run < 24; run++ {
		idx := hmc378FreshIndex(t, path)
		stats := ComputeWindowStats(idx, q)
		var row *CPUConstraintSummary
		for i := range stats.CPUConstraints {
			if stats.CPUConstraints[i].Thread.PID == 100 {
				row = &stats.CPUConstraints[i]
			}
		}
		if row == nil || !row.ObservedCPUKnown {
			t.Fatalf("run %d: constraint row with a known observed CPU missing: %+v", run, stats.CPUConstraints)
		}
		idle := map[int]float64{}
		for _, cpu := range stats.CPU {
			idle[cpu.CPU] = cpu.IdleMs
		}
		var others []float64
		for _, cpu := range hmc378OracleAscendingKeys(idle) {
			if cpu != row.ObservedCPU {
				others = append(others, idle[cpu])
			}
		}
		want := 0.0
		for _, ms := range others {
			want += ms
		}
		orderDependent = orderDependent || hmc378SomeOrderSumsOtherwise(others, want)
		if row.OtherCPUIdleMs != want {
			t.Fatalf("run %d: other_cpu_idle_ms %v, want the CPU-order sum %v", run, row.OtherCPUIdleMs, want)
		}
	}
	if !orderDependent {
		t.Fatal("premise: the other-CPU idle sum must depend on the order")
	}
}
