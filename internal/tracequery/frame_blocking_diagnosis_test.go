package tracequery

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestFrameBlockingDiagnosisFollowsRelayAndClipsPeerTime(t *testing.T) {
	idx := buildTraceIndex(t, "relay.ftrace", `
       app-100 (100) [007] .... 1.000000: sched_switch: prev_comm=idle/7 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=100 next_prio=53
     relay-200 (100) [004] .... 1.001000: sched_switch: prev_comm=idle/4 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=relay next_pid=200 next_prio=20
    worker-300 (100) [002] .... 1.002000: sched_switch: prev_comm=idle/2 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=worker next_pid=300 next_prio=20
       app-100 (100) [007] .... 1.003000: sched_switch: prev_comm=app prev_pid=100 prev_prio=53 prev_state=S ==> next_comm=idle/7 next_pid=0 next_prio=120
     relay-200 (100) [004] .... 1.005000: sched_switch: prev_comm=relay prev_pid=200 prev_prio=20 prev_state=S ==> next_comm=idle/4 next_pid=0 next_prio=120
    worker-300 (100) [002] .... 1.006000: tracing_mark_write: B|100|shader_compile
    worker-300 (100) [002] .... 1.014000: tracing_mark_write: E|100
    worker-300 (100) [002] .... 1.016000: sched_wakeup: comm=relay pid=200 prio=20 target_cpu=004
     relay-200 (100) [004] .... 1.017000: sched_switch: prev_comm=idle/4 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=relay next_pid=200 next_prio=20
     relay-200 (100) [004] .... 1.018000: sched_wakeup: comm=app pid=100 prio=53 target_cpu=007
       app-100 (100) [007] .... 1.020000: sched_switch: prev_comm=idle/7 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=100 next_prio=53
`)
	query := Query{PID: 100, TimeStart: 1.004, TimeEnd: 1.020, CoreTopology: "small=2,middle=4,big=7"}
	got := MeasureFrameBlockingDiagnosis(idx, query, Result{})
	if got == nil || len(got.Waits) != 1 {
		t.Fatalf("missing measured wait: %+v", got)
	}
	first := got.Waits[0]
	if first.Wait.StartTs != 1.004 || first.Wait.EndTs != 1.018 || first.Peer == nil || first.Peer.Thread.PID != 200 ||
		first.Upstream == nil || first.Binder != nil || first.Lock != nil {
		t.Fatalf("expected a clipped, unresolved relay: %+v", first)
	}
	worker := first.Upstream.Peer
	if worker == nil || worker.Thread.PID != 300 || math.Abs(worker.RunningMs-11) > 1e-6 ||
		len(worker.CPUTime) != 1 || worker.CPUTime[0].Class != "small" ||
		len(worker.WorkGroups) != 1 || worker.WorkGroups[0].Example.Name != "shader_compile" ||
		math.Abs(worker.WorkGroups[0].RunningMs-8) > 1e-6 || math.Abs(worker.MarkedRunningMs-8) > 1e-6 {
		t.Fatalf("incorrect same-window placement or work: %+v", worker)
	}
}

func TestFrameBlockingDiagnosisCountsAllClosedPeerSpansWithoutDoubleCounting(t *testing.T) {
	const workloadStart = 1.003
	text := []string{
		"app-100 (100) [007] .... 1.000000: sched_switch: prev_comm=idle/7 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=100 next_prio=53",
		"worker-200 (100) [004] .... 1.001000: sched_switch: prev_comm=idle/4 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=worker next_pid=200 next_prio=20",
		"app-100 (100) [007] .... 1.001998: tracing_mark_write: B|100|Lock contention on ClassLinker classes lock (owner tid: 200)",
		"app-100 (100) [007] .... 1.001999: tracing_mark_write: E|100",
		"app-100 (100) [007] .... 1.002000: sched_switch: prev_comm=app prev_pid=100 prev_prio=53 prev_state=S ==> next_comm=idle/7 next_pid=0 next_prio=120",
		"worker-200 (100) [004] .... 1.003000: tracing_mark_write: B|100|LoadPlugins",
		"worker-200 (100) [004] .... 1.003000: tracing_mark_write: B|100|Transfer",
		"worker-200 (100) [004] .... 1.003000: tracing_mark_write: B|100|ResolveClasses",
		"worker-200 (100) [004] .... 1.003000: tracing_mark_write: B|100|LoadComponents",
	}
	for i := range 120 {
		ts := workloadStart + float64(i)*0.0001
		text = append(text,
			fmt.Sprintf("worker-200 (100) [004] .... %.6f: tracing_mark_write: B|100|Lexample/plugin/Plugin%d;", ts, i),
			fmt.Sprintf("worker-200 (100) [004] .... %.6f: tracing_mark_write: E|100", ts+0.00003),
		)
	}
	text = append(text,
		"worker-200 (100) [004] .... 1.015000: tracing_mark_write: E|100",
		"worker-200 (100) [004] .... 1.015000: tracing_mark_write: E|100",
		"worker-200 (100) [004] .... 1.015000: tracing_mark_write: E|100",
		"worker-200 (100) [004] .... 1.015000: tracing_mark_write: E|100",
		"worker-200 (100) [004] .... 1.018000: sched_wakeup: comm=app pid=100 prio=53 target_cpu=007",
		"app-100 (100) [007] .... 1.019000: sched_switch: prev_comm=idle/7 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=100 next_prio=53",
		"worker-200 (100) [004] .... 1.019100: sched_switch: prev_comm=worker prev_pid=200 prev_prio=20 prev_state=S ==> next_comm=idle/4 next_pid=0 next_prio=120",
	)
	idx := buildTraceIndex(t, "peer-work.ftrace", strings.Join(text, "\n"))
	got := MeasureFrameBlockingDiagnosis(idx, Query{PID: 100, TimeStart: 1.000, TimeEnd: 1.0191}, Result{})
	if got == nil || len(got.Waits) != 1 {
		t.Fatalf("missing measured wait: %+v", got)
	}
	wait := got.Waits[0]
	if wait.Lock != nil || wait.PrecedingLock == nil || wait.PrecedingLock.OwnerID != 200 || wait.Waker.PID != 200 {
		t.Fatalf("the preceding lock should remain context: %+v", wait)
	}
	peer := wait.Peer
	if peer == nil || math.Abs(peer.RunningMs-16) > 1e-6 || math.Abs(peer.MarkedRunningMs-12) > 1e-6 ||
		peer.LongestRunCPU == nil || *peer.LongestRunCPU != 4 || len(peer.WorkGroups) != 4 {
		t.Fatalf("incorrect marked/scheduled CPU time: %+v", peer)
	}
	classes := peer.WorkGroups[2]
	if classes.Kind != "class_definition" || classes.Count != 120 || math.Abs(classes.RunningMs-3.6) > 1e-6 ||
		classes.FirstNamed == nil || classes.LastNamed == nil || classes.FirstNamed.Name != "Lexample/plugin/Plugin0;" ||
		classes.LastNamed.Name != "Lexample/plugin/Plugin119;" {
		t.Fatalf("missing full class census: %+v", classes)
	}
}
