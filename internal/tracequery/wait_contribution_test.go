package tracequery

import (
	"math"
	"strings"
	"testing"
)

const shortBufferWaitTrace = `
    worker-200 (100) [002] .... 0.998000: sched_switch: prev_comm=idle/2 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=worker next_pid=200 next_prio=40
       app-100 (100) [001] .... 0.999000: sched_switch: prev_comm=idle/1 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=100 next_prio=40
       app-100 (100) [001] .... 1.000100: tracing_mark_write: B|100|RequestBuffer name: surface queueId:7
       app-100 (100) [001] .... 1.000200: sched_switch: prev_comm=app prev_pid=100 prev_prio=40 prev_state=S ==> next_comm=idle/1 next_pid=0 next_prio=120
    worker-200 (100) [002] .... 1.000700: tracing_mark_write: B|100|ReleaseBuffer name: surface queueId:7 seq:17
    worker-200 (100) [002] .... 1.000800: sched_wakeup: comm=app pid=100 prio=40 target_cpu=001
    worker-200 (100) [002] .... 1.000850: tracing_mark_write: E|100
       app-100 (100) [001] .... 1.000900: sched_switch: prev_comm=idle/1 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=100 next_prio=40
       app-100 (100) [001] .... 1.001000: tracing_mark_write: E|100
       app-100 (100) [001] .... 1.001100: tracing_mark_write: B|100|RequestBuffer name: surface queueId:7
       app-100 (100) [001] .... 1.001200: sched_switch: prev_comm=app prev_pid=100 prev_prio=40 prev_state=S ==> next_comm=idle/1 next_pid=0 next_prio=120
    worker-200 (100) [002] .... 1.001700: tracing_mark_write: B|100|ReleaseBuffer name: surface queueId:7 seq:18
    worker-200 (100) [002] .... 1.001800: sched_wakeup: comm=app pid=100 prio=40 target_cpu=001
    worker-200 (100) [002] .... 1.001850: tracing_mark_write: E|100
       app-100 (100) [001] .... 1.001900: sched_switch: prev_comm=idle/1 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=100 next_prio=40
       app-100 (100) [001] .... 1.002000: tracing_mark_write: E|100
    worker-200 (100) [002] .... 1.003000: sched_switch: prev_comm=worker prev_pid=200 prev_prio=40 prev_state=S ==> next_comm=idle/2 next_pid=0 next_prio=120
       app-100 (100) [001] .... 1.003100: sched_switch: prev_comm=app prev_pid=100 prev_prio=40 prev_state=R ==> next_comm=idle/1 next_pid=0 next_prio=120
`

func TestDependencyWaitAccumulatesRepeatedSubMillisecondWaits(t *testing.T) {
	idx := buildTraceIndex(t, "short-waits.htrace", shortBufferWaitTrace)
	chain := BuildWakeupChain(idx, Query{PID: 100, TimeStart: 1, TimeEnd: 1.003, MinDurationMs: 1, MaxBranches: 4})
	account := chain.DependencyWait
	if account == nil || len(account.Peers) != 1 || account.Peers[0].TID != 200 || account.Peers[0].Occurrences != 2 ||
		math.Abs(account.Peers[0].RunningMs-1.2) > 0.000001 || math.Abs(account.CoveredMs-1.2) > 0.000001 {
		t.Fatalf("unexpected short-wait account: %+v; caveats=%v", account, chain.Caveats)
	}
}

func TestBufferWaitRequiresObservedSameQueueRelease(t *testing.T) {
	for _, same := range []bool{true, false} {
		raw := shortBufferWaitTrace
		if !same {
			raw = strings.ReplaceAll(raw, "ReleaseBuffer name: surface queueId:7", "ReleaseBuffer name: surface queueId:8")
		}
		idx := buildTraceIndex(t, "buffer-waits.htrace", raw)
		stats := ComputeWindowStats(idx, Query{PID: 100, TimeStart: 1, TimeEnd: 1.003})
		wait := stats.BufferWait
		if wait == nil || math.Abs(wait.ObservedWaitMs-1.2) > 0.000001 || same && len(wait.Links) != 2 || !same && len(wait.Links) != 0 {
			t.Fatalf("same queue=%t: %+v", same, wait)
		}
	}
}

func TestFrameDelaySectionsKeepUnknownCoverage(t *testing.T) {
	result := Result{nativeTargetTimeline: &TimelineResult{
		Window: TimeWindow{StartTs: 1, EndTs: 1.008},
		Intervals: []Interval{
			{StartTs: 1.001, EndTs: 1.003, State: StateRunnable},
			{StartTs: 1.003, EndTs: 1.005, State: StateRunning},
			{StartTs: 1.005, EndTs: 1.008, State: StateSSleep},
		},
	}}
	sections := result.FrameDelaySections(1.003, 1.005)
	if len(sections) != 3 || math.Abs(sections[0].UnknownMs-1) > 0.000001 ||
		math.Abs(sections[0].RunnableMs-2) > 0.000001 || math.Abs(sections[1].RunningMs-2) > 0.000001 ||
		math.Abs(sections[2].SleepMs-3) > 0.000001 {
		t.Fatalf("unexpected frame delay section accounting: %+v", sections)
	}
}
