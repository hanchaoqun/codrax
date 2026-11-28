package tracequery

// R-378-7 §6 (lane reb1d, from its adversarial review): a tie between rows of
// threads that share a display name is decided by the typed row key, never by
// the name. The first tie fixtures gave every thread its own name, so an order
// by display name passed them; threads of one name (thread pools, one name per
// process) tie in real captures whenever two of them run the same time. The
// last two pins tell the ascending sums apart from the descending one and the
// every-other-CPU idle sum apart from a higher-CPUs-only one.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Two threads named "pool" run the whole window on CPUs 0 and 1 (equal
// running buckets); a third thread of another name runs less.
func hmc378SameNameTieCapture(t *testing.T) string {
	t.Helper()
	lines := []string{
		"idle-0 (0) [000] .... 1.000000: sched_switch: prev_comm=swapper/0 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=pool next_pid=3002 next_prio=120",
		"idle-0 (0) [001] .... 1.000000: sched_switch: prev_comm=swapper/1 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=pool next_pid=3001 next_prio=120",
		"idle-0 (0) [002] .... 1.000000: sched_switch: prev_comm=swapper/2 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=other next_pid=3003 next_prio=120",
		"other-3003 (3003) [002] .... 1.125000: sched_switch: prev_comm=other prev_pid=3003 prev_prio=120 prev_state=S ==> next_comm=swapper/2 next_pid=0 next_prio=120",
		"pool-3002 (3000) [000] .... 1.250000: sched_switch: prev_comm=pool prev_pid=3002 prev_prio=120 prev_state=S ==> next_comm=swapper/0 next_pid=0 next_prio=120",
		"pool-3001 (3000) [001] .... 1.250000: sched_switch: prev_comm=pool prev_pid=3001 prev_prio=120 prev_state=S ==> next_comm=swapper/1 next_pid=0 next_prio=120",
	}
	path := filepath.Join(t.TempDir(), "same-name-ties.systrace")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHMC378TopRunningTiesOfSameNamedThreadsKeepKeyOrder(t *testing.T) {
	path := hmc378SameNameTieCapture(t)
	var first []ThreadDuration
	for run := 0; run < 32; run++ {
		idx := hmc378FreshIndex(t, path)
		stats := Run(idx, Query{View: "window_stats"}).WindowStats
		if stats == nil {
			t.Fatal("window stats missing")
		}
		var pool []ThreadDuration
		for _, td := range stats.TopRunning {
			if td.Thread.Comm == "pool" {
				pool = append(pool, td)
			}
		}
		if len(pool) != 2 || pool[0].DurationMs != pool[1].DurationMs {
			t.Fatalf("run %d: premise: two equal running buckets of threads named pool, got %+v", run, stats.TopRunning)
		}
		if a, b := threadCPUKey(pool[0].Thread, pool[0].CPU), threadCPUKey(pool[1].Thread, pool[1].CPU); a > b {
			t.Fatalf("run %d: equal totals of same-named threads out of key order: %s before %s", run, a, b)
		}
		if first == nil {
			first = stats.TopRunning
		} else if !reflect.DeepEqual(first, stats.TopRunning) {
			t.Fatalf("run %d: other top running rows than run 0", run)
		}
	}
}

func TestHMC378StreamStateClusterTiesOfSameNamedThreadsKeepKeyOrder(t *testing.T) {
	accs := map[string]*stateChurnAcc{}
	for _, pid := range []int{7, 30, 400, 5000} {
		accs[fmt.Sprintf("pid:%d", pid)] = &stateChurnAcc{
			thread: ThreadRef{PID: pid, Comm: "pool"}, runnableMs: 40, runningMs: 10,
			fragmentCount: 4, stateSwitches: 6, maxSegmentMs: 10, segments: []float64{10, 10, 10, 10},
			lineStart: 5, lineEnd: 50, lastState: StateRunnable,
		}
	}
	want := []int{30, 400, 5000, 7} // "pid:30" < "pid:400" < "pid:5000" < "pid:7"
	for call := 0; call < 64; call++ {
		var got []int
		for _, row := range streamStateClusterSummaries(accs, 8) {
			got = append(got, row.Thread.PID)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("call %d: clusters %v, want key order %v", call, got, want)
		}
	}
}

// Two threads of one name ping-pong on one CPU from the same first line with
// exact binary durations: their churn rows tie on every sort key.
func TestHMC378StateChurnTiesOfSameNamedThreadsKeepKeyOrder(t *testing.T) {
	stamp := func(step int) string { return fmt.Sprintf("%.6f", 1.0+float64(step)*0.015625) }
	var lines []string
	prev, next := "10", "20"
	for step := 0; step < 9; step++ {
		lines = append(lines, fmt.Sprintf("pool-%s (%s) [000] .... %s: sched_switch: prev_comm=pool prev_pid=%s prev_prio=120 prev_state=R ==> next_comm=pool next_pid=%s next_prio=120",
			prev, prev, stamp(step), prev, next))
		prev, next = next, prev
	}
	path := filepath.Join(t.TempDir(), "churn-same-name-ties.systrace")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	q := normalizeQuery(idx, Query{View: "window_stats", TimeStart: 1.0, TimeEnd: 1.0 + 8*0.015625})
	first := computeStateChurnSummaries(idx, q, 8)
	if len(first) != 2 || first[0].DominantImpactMs*first[0].Confidence != first[1].DominantImpactMs*first[1].Confidence ||
		first[0].StateSwitches != first[1].StateSwitches || first[0].LineStart != first[1].LineStart || first[0].Thread.Comm != first[1].Thread.Comm {
		t.Fatalf("premise: two churn rows of one name tied on every sort key, got %+v", first)
	}
	for call := 0; call < 64; call++ {
		out := computeStateChurnSummaries(idx, q, 8)
		if out[0].Thread.PID != 10 || out[1].Thread.PID != 20 {
			t.Fatalf("call %d: churn rows %d, %d, want key order 10, 20", call, out[0].Thread.PID, out[1].Thread.PID)
		}
	}
}

// The known-CPU running total is the ascending-CPU sum, told apart from the
// descending one: 0.1, 0.2 and 0.3 sum to 0.6000000000000001 from CPU 0 up
// and to 0.6 from CPU 2 down. The lane's five-CPU fixture sums to the same
// value in both directions, so a reversed walk passed it.
func TestHMC378TargetWindowKnownCPURunningSumIsAscendingNotDescending(t *testing.T) {
	perCPU := []float64{0.1, 0.2, 0.3}
	var intervals []Interval
	for cpu, ms := range perCPU {
		intervals = append(intervals, Interval{State: StateRunning, DurationMs: ms, CPU: cpu, CPUKnown: true, StartTs: 1 + float64(cpu), EndTs: 1.5 + float64(cpu), StartLine: 10 + cpu, EndLine: 20 + cpu})
	}
	ascending := (perCPU[0] + perCPU[1]) + perCPU[2]
	descending := (perCPU[2] + perCPU[1]) + perCPU[0]
	if ascending == descending {
		t.Fatalf("premise: ascending %v and descending %v sums must differ", ascending, descending)
	}
	for call := 0; call < 64; call++ {
		account := &TargetWindowStateAccount{RunningMs: 0.6}
		stampTargetWindowCPURunningRoster(account, intervals)
		if account.RunningCPUKnownMs != ascending {
			t.Fatalf("call %d: running on known CPUs %v, want the ascending-CPU sum %v (descending gives %v)", call, account.RunningCPUKnownMs, ascending, descending)
		}
	}
}

// other_cpu_idle_ms adds the idle time of EVERY other CPU, the lower-numbered
// ones too: the target here runs on CPU 2 of four. The lane's fixture puts its
// target on CPU 0, where "every other CPU" and "every higher CPU" coincide.
func TestHMC378OtherCPUIdleCountsEveryOtherCPUForATargetAboveCPU0(t *testing.T) {
	path := hmc378MapOrderCaptureFile(t, false)
	for run := 0; run < 8; run++ {
		idx := hmc378FreshIndex(t, path)
		stats := Run(idx, Query{View: "window_stats", PID: 1003, TimeStart: 1.2, TimeEnd: 1.3}).WindowStats
		if stats == nil {
			t.Fatal("window stats missing")
		}
		idle := map[int]float64{}
		for _, cpu := range stats.CPU {
			idle[cpu.CPU] = cpu.IdleMs
		}
		checked := 0
		for _, row := range stats.RunnableContext {
			if row.CPU <= 0 {
				continue
			}
			want := 0.0
			for _, cpu := range hmc378OracleAscendingKeys(idle) {
				if cpu != row.CPU {
					want += idle[cpu]
				}
			}
			if row.OtherCPUIdleMs != want {
				t.Fatalf("run %d: %s on CPU %d: other_cpu_idle_ms %v, want every other CPU's idle %v", run, threadLabel(row.Thread), row.CPU, row.OtherCPUIdleMs, want)
			}
			checked++
		}
		if checked == 0 {
			t.Fatalf("run %d: premise: a runnable-context row on a CPU above 0, got %+v", run, stats.RunnableContext)
		}
	}
}
