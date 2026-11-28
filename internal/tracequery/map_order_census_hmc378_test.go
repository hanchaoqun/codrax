package tracequery

// R-378-7 §6 census: the other float sums, first-wins choices and ties over a
// map range that reach a published value or a row order. Each pin repeats the
// call (every call walks the maps anew) and asserts the one fixed outcome:
// ascending map key, or the order a row's own typed coordinate gives.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestHMC378RSPACensusSumsTakeTheKeyOrder(t *testing.T) {
	census := map[string]ThreadDuration{}
	values := []float64{0.1, 0.2, 0.3}
	for cpu, ms := range values {
		thread := ThreadRef{PID: 41, Comm: "worker"}
		census[threadCPUKey(thread, cpu)] = ThreadDuration{Thread: thread, CPU: cpu, DurationMs: ms, anchoredMs: ms}
	}
	other := ThreadRef{PID: 42, Comm: "other"}
	census[threadCPUKey(other, 0)] = ThreadDuration{Thread: other, CPU: 0, DurationMs: 5}
	want := (values[0] + values[1]) + values[2]
	if want == (values[2]+values[1])+values[0] {
		t.Fatal("premise: the three buckets must sum differently in another order")
	}
	for call := 0; call < 64; call++ {
		sums := censusAnchorSumsByPID(census)
		if got := sums[41]; got.fullMs != want || got.anchoredMs != want {
			t.Fatalf("call %d: pid 41 sums %+v, want full and anchored %v (key order)", call, got, want)
		}
	}
}

// Two derived clusters trip the co-movement floor with different reasons;
// the first cluster by label decides the published reason.
func TestHMC378ComoveFloorReasonComesFromTheFirstClusterByLabel(t *testing.T) {
	domains := clusterFreqDomains{
		source:  ClusterFreqSourceDerived,
		members: map[string][]int{"a": {0, 2}, "b": {4, 5}, "c": {8, 10}, "d": {12, 13}},
	}
	timelines := map[int][]freqSample{
		0: {{ts: 1.0, khz: 1500000}}, 2: {{ts: 1.000001, khz: 1500000}},
		4: {{ts: 1.0, khz: 1800000}}, 5: {{ts: 1.000001, khz: 1800000}},
		8: {{ts: 1.0, khz: 2000000}}, 10: {{ts: 1.000001, khz: 2000000}},
		12: {{ts: 1.0, khz: 2200000}}, 13: {{ts: 1.000001, khz: 2200000}},
	}
	if comoveFloorSingleBurstWitness(domains.members["a"], timelines) || !comoveFloorSingleBurstWitness(domains.members["b"], timelines) {
		t.Fatal("premise: cluster a is not a single burst, cluster b is")
	}
	for call := 0; call < 64; call++ {
		out := resolveCoreCapabilityEvidence(domains, timelines, nil, nil)
		if !out.comoveFloorTripped || out.freqOnlyReason != CoreCapabilityFreqOnlyReasonComoveFloor {
			t.Fatalf("call %d: tripped=%v reason=%q, want the first cluster's (a) reason %q", call, out.comoveFloorTripped, out.freqOnlyReason, CoreCapabilityFreqOnlyReasonComoveFloor)
		}
	}
}

// A capped counter issue keeps the samples of the series whose last sample
// comes first in the capture.
func TestHMC378CounterIssueSamplesComeFromTheEarliestSeries(t *testing.T) {
	var lines []string
	names := []string{"q7", "q3", "q5", "q0", "q6", "q1", "q4", "q2"}
	for i, name := range names {
		lines = append(lines, fmt.Sprintf("writer-10 (10) [000] .... 1.%06d: print: C|42|%s|1|I38", 100+i, name))
	}
	for i, name := range names {
		lines = append(lines, fmt.Sprintf("writer-10 (10) [000] .... 1.%06d: print: C|42|%s|4|M0538", 200+i, name))
	}
	path := filepath.Join(t.TempDir(), "counter-issue-order.systrace")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 24; run++ {
		idx, err := BuildIndex(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		stats := ComputeWindowStats(idx, Query{})
		if stats.CounterQuality == nil {
			t.Fatal("counter quality missing")
		}
		var got []string
		for _, issue := range stats.CounterQuality.Issues {
			if issue.Reason != "counter_metadata_changed" {
				continue
			}
			if issue.Count != len(names) {
				t.Fatalf("run %d: issue count %d, want %d", run, issue.Count, len(names))
			}
			for _, sample := range issue.Samples {
				got = append(got, sample.Name)
			}
		}
		if want := []string{"q7", "q3", "q5"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("run %d: kept samples %v, want the series last seen first %v", run, got, want)
		}
	}
}

// Equal thread loads that start on the same line (one thread preempted
// where the other is switched in) keep the thread key order.
func TestHMC378ThreadLoadTiesKeepKeyOrder(t *testing.T) {
	running := []ThreadDuration{
		{Thread: ThreadRef{PID: 7, Comm: "a"}, CPU: 0, DurationMs: 2, LineStart: 5, LineEnd: 9},
		{Thread: ThreadRef{PID: 30, Comm: "b"}, CPU: 1, DurationMs: 2, LineStart: 5, LineEnd: 9},
		{Thread: ThreadRef{PID: 400, Comm: "c"}, CPU: 2, DurationMs: 2, LineStart: 5, LineEnd: 9},
		{Thread: ThreadRef{PID: 5000, Comm: "d"}, CPU: 3, DurationMs: 2, LineStart: 5, LineEnd: 9},
	}
	want := []int{30, 400, 5000, 7} // "pid:30" < "pid:400" < "pid:5000" < "pid:7"
	for call := 0; call < 64; call++ {
		out := computeThreadCPULoad(Query{}, running, nil, nil, nil, 8)
		var got []int
		for _, row := range out {
			got = append(got, row.Thread.PID)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("call %d: thread loads %v, want key order %v", call, got, want)
		}
	}
}

func TestHMC378ProcessLoadTiesKeepKeyOrder(t *testing.T) {
	catalog := map[int]ThreadRef{}
	var loads []ThreadCPULoadSummary
	for i, tgid := range []int{7, 30, 400, 5000} {
		pid := tgid + 1
		catalog[tgid] = ThreadRef{PID: tgid, TGID: tgid, Comm: fmt.Sprintf("p%d", i)}
		catalog[pid] = ThreadRef{PID: pid, TGID: tgid, Comm: fmt.Sprintf("t%d", i)}
		loads = append(loads, ThreadCPULoadSummary{Thread: ThreadRef{PID: pid, TGID: tgid, Comm: fmt.Sprintf("t%d", i)}, CPU: i, RunningMs: 3, LineStart: 5, LineEnd: 9})
	}
	want := []int{30, 400, 5000, 7}
	for call := 0; call < 64; call++ {
		out := computeProcessCPULoad(catalog, loads, nil, 8, false)
		var got []int
		for _, row := range out {
			got = append(got, row.Process.PID)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("call %d: process loads %v, want key order %v", call, got, want)
		}
	}
}

func TestHMC378StreamStateClusterTiesKeepKeyOrder(t *testing.T) {
	newAcc := func(pid int) *stateChurnAcc {
		return &stateChurnAcc{
			thread: ThreadRef{PID: pid, Comm: fmt.Sprintf("t%d", pid)}, runnableMs: 40, runningMs: 10,
			fragmentCount: 4, stateSwitches: 6, maxSegmentMs: 10, segments: []float64{10, 10, 10, 10},
			lineStart: 5, lineEnd: 50, lastState: StateRunnable,
		}
	}
	accs := map[string]*stateChurnAcc{}
	for _, pid := range []int{7, 30, 400, 5000} {
		accs[fmt.Sprintf("pid:%d", pid)] = newAcc(pid)
	}
	want := []int{30, 400, 5000, 7}
	for call := 0; call < 64; call++ {
		out := streamStateClusterSummaries(accs, 8)
		var got []int
		for _, row := range out {
			got = append(got, row.Thread.PID)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("call %d: clusters %v, want key order %v", call, got, want)
		}
	}
}

// Two threads ping-pong on one CPU from the same first line with exact
// binary durations, so their churn summaries tie on every sort key.
func TestHMC378StateChurnTiesKeepKeyOrder(t *testing.T) {
	stamp := func(step int) string { return fmt.Sprintf("%.6f", 1.0+float64(step)*0.015625) }
	var lines []string
	prev, next := []string{"a", "10"}, []string{"b", "20"}
	for step := 0; step < 9; step++ {
		lines = append(lines, fmt.Sprintf("%s-%s (%s) [000] .... %s: sched_switch: prev_comm=%s prev_pid=%s prev_prio=120 prev_state=R ==> next_comm=%s next_pid=%s next_prio=120",
			prev[0], prev[1], prev[1], stamp(step), prev[0], prev[1], next[0], next[1]))
		prev, next = next, prev
	}
	path := filepath.Join(t.TempDir(), "churn-ties.systrace")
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
		first[0].StateSwitches != first[1].StateSwitches || first[0].LineStart != first[1].LineStart {
		t.Fatalf("premise: two churn rows tied on every sort key, got %+v", first)
	}
	for call := 0; call < 64; call++ {
		out := computeStateChurnSummaries(idx, q, 8)
		if out[0].Thread.PID != 10 || out[1].Thread.PID != 20 {
			t.Fatalf("call %d: churn rows %d, %d, want key order 10, 20", call, out[0].Thread.PID, out[1].Thread.PID)
		}
	}
}

// The target-window running account adds the per-CPU running totals in
// ascending CPU order.
func TestHMC378TargetWindowKnownCPURunningSumsInCPUOrder(t *testing.T) {
	var intervals []Interval
	perCPU := []float64{0.1, 0.2, 0.3, 0.7, 1.1}
	for cpu, ms := range perCPU {
		intervals = append(intervals, Interval{State: StateRunning, DurationMs: ms, CPU: cpu, CPUKnown: true, StartTs: 1 + float64(cpu), EndTs: 1.5 + float64(cpu), StartLine: 10 + cpu, EndLine: 20 + cpu})
	}
	want := 0.0
	for _, ms := range perCPU {
		want += ms
	}
	if !hmc378SomeOrderSumsOtherwise(perCPU, want) {
		t.Fatal("premise: the per-CPU totals must sum differently in another order")
	}
	for call := 0; call < 64; call++ {
		account := &TargetWindowStateAccount{RunningMs: 2.4}
		stampTargetWindowCPURunningRoster(account, intervals)
		if account.RunningCPUKnownMs != want {
			t.Fatalf("call %d: running on known CPUs %v, want the CPU-order sum %v", call, account.RunningCPUKnownMs, want)
		}
	}
}

// Several threads carry a malformed blocked-reason marker into the window
// from before it: their carry-in caveats follow ascending pid.
func TestHMC378BlockedReasonCarryCaveatsFollowPIDOrder(t *testing.T) {
	var lines []string
	pids := []int{106, 102, 105, 101, 104, 103}
	for i, pid := range pids {
		lines = append(lines,
			fmt.Sprintf("t-%d (%d) [%03d] .... 1.%06d: sched_switch: prev_comm=t-%d prev_pid=%d prev_prio=120 prev_state=D ==> next_comm=idle next_pid=0 next_prio=120", pid, pid, i, 100000+10*i, pid, pid),
			fmt.Sprintf("t-%d (%d) [%03d] .... 1.%06d: sched_blocked_reason: pid=%d iowait=4294967297 caller=f2fs_wait_on_block delay=7", pid, pid, i, 100000+10*i+1, pid))
	}
	lines = append(lines, "idle-0 (0) [007] .... 3.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=worker next_pid=20 next_prio=120")
	path := filepath.Join(t.TempDir(), "carry-caveats.systrace")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	q := Query{TimeStart: 2.5, TimeEnd: 3.1}
	var first []string
	for run := 0; run < 24; run++ {
		idx, err := BuildIndex(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		caveats := blockedReasonHeadCarryCaveats(idx, q, 0)
		var order []int
		for _, caveat := range caveats {
			var pid int
			if _, err := fmt.Sscanf(caveat[strings.Index(caveat, "pid=")+4:], "%d", &pid); err == nil {
				order = append(order, pid)
			}
		}
		if len(order) != len(pids) {
			t.Fatalf("run %d: premise: one carry caveat per degraded thread, got %d: %v", run, len(order), caveats)
		}
		for i := 1; i < len(order); i++ {
			if order[i-1] > order[i] {
				t.Fatalf("run %d: carry caveats out of pid order: %v", run, order)
			}
		}
		if first == nil {
			first = caveats
		} else if !reflect.DeepEqual(first, caveats) {
			t.Fatalf("run %d: other caveats than run 0", run)
		}
	}
}
