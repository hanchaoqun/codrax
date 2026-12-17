package tracequery

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestDependencyGCExecutionRequiresClosingWorker(t *testing.T) {
	raw, err := os.ReadFile("testdata/gc_dependency_execution.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	base := string(raw)
	for _, tc := range []struct {
		name, trace string
		want        bool
	}{
		{"collector owns the GC completion wakeup", base, true},
		{"other process GC", strings.ReplaceAll(base, "worker-200 (100)", "worker-200 (200)"), false},
		{"generic wait", strings.ReplaceAll(base, "WaitForGcToComplete", "OtherWait"), false},
		{"unrelated worker activity", strings.ReplaceAll(base, "Alloc young concurrent copying GC", "OrdinaryWork"), false},
		{"worker wake is not for the waiter", strings.ReplaceAll(base, "comm=app pid=100 prio=120 target_cpu=001", "comm=other pid=300 prio=120 target_cpu=001"), false},
		{"collector is Runnable rather than Running", strings.ReplaceAll(base, "5.006000: sched_switch: prev_comm=app prev_pid=100 prev_prio=120 prev_state=S ==> next_comm=worker next_pid=200", "5.006000: sched_switch: prev_comm=app prev_pid=100 prev_prio=120 prev_state=S ==> next_comm=other next_pid=300"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := buildTraceIndex(t, "gc-dependency.ftrace", tc.trace)
			q := Query{PID: 100, TimeStart: 5, TimeEnd: 5.020, MinDurationMs: .05, Limit: 32}
			rank := BuildRootCauseRank(idx, q)
			found := false
			keptWait := false
			for _, item := range rank.Items {
				if item.Type == types.TraceGCCompletionWait && item.Thread.PID == 100 && item.SleepMs == 5 {
					keptWait = true
				}
				if item.Type != types.TraceGCExecution {
					continue
				}
				found = true
				if item.Thread.PID != 200 || item.OnChainBasis != RootCauseOnChainBasisHostWakeupEdge ||
					item.RunningMs != 3.5 || item.EffectiveImpactMs != 3.5 || item.Rank <= 0 ||
					item.HostWakeupEdgeAnchorTs != 5.011 {
					t.Fatalf("GC computation not bounded by its own closing wakeup: %+v", item)
				}
			}
			if found != tc.want {
				t.Fatalf("dependency GC present=%v want=%v", found, tc.want)
			}
			if tc.want && !keptWait {
				t.Fatal("local GC completion wait was lost when the dependency worker was measured")
			}
		})
	}
}

func TestDependencyBufferRankUsesSchedulerBlockAndQueueIdentity(t *testing.T) {
	q := Query{PID: 100, TimeStart: 1, TimeEnd: 1.003, MinDurationMs: .05, Limit: 32}
	for _, tc := range []struct {
		name, trace        string
		wantLink, wantRank bool
	}{
		{"HiTrace same queue", strings.ReplaceAll(strings.ReplaceAll(shortBufferWaitTrace, "RequestBuffer name:", "H:RequestBuffer name:"), "ReleaseBuffer name:", "H:ReleaseBuffer name:"), true, true},
		{"different queue keeps measured wait only", strings.ReplaceAll(shortBufferWaitTrace, "ReleaseBuffer name: surface queueId:7", "ReleaseBuffer name: surface queueId:8"), false, true},
		{"unrelated call", strings.ReplaceAll(shortBufferWaitTrace, "RequestBuffer name:", "RequestBufferWrapper name:"), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := buildTraceIndex(t, "dependency-buffer.ftrace", tc.trace)
			stats := ComputeWindowStats(idx, q)
			hasLink := stats.BufferWait != nil && len(stats.BufferWait.Links) == 2
			if hasLink != tc.wantLink {
				t.Fatalf("typed queue identity link=%v, want=%v", hasLink, tc.wantLink)
			}
			found := false
			for _, item := range BuildRootCauseRank(idx, q).Items {
				if item.Type == types.TraceBufferQueueWait {
					found = true
					if item.Rank <= 0 || math.Abs(item.SleepMs-1.2) > 1e-6 || item.RunningMs != 0 ||
						strings.Contains(item.Summary, "2 matching same-queue") != tc.wantLink {
						t.Fatalf("Buffer wait not measured or incorrectly linked: %+v", item)
					}
				}
			}
			if found != tc.wantRank {
				t.Fatalf("queue rank=%v, want=%v", found, tc.wantRank)
			}
		})
	}
}

func TestGCExecutionCountsOnlyItsOwnExclusiveRunning(t *testing.T) {
	raw, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	trace := strings.Replace(string(raw), "AppImage:Updating", "H:FullGC::RunPhases;foreground", 1)
	trace = strings.Replace(trace, "AppImage:Updating", "H:OtherPhase", 1)
	idx := buildTraceIndex(t, "gc-local.htrace", trace)
	q := Query{View: "window_stats", PID: 100, TimeStart: 5, TimeEnd: 5.020, Limit: 32}
	account := Run(idx, q).TargetWindowStates
	if account == nil || math.Abs(account.DeterministicRunningMs-7) > 1e-6 {
		t.Fatalf("local Ark GC Running account should contain the exclusive 7 ms: %+v", account)
	}
	found := false
	for _, item := range BuildRootCauseRank(idx, q).Items {
		if item.Type == "gc_pause" && strings.Contains(item.SpanName, "FullGC::RunPhases") {
			t.Fatal("a reviewed exclusive GC marker was also published as a legacy pause")
		}
		if item.Type == types.TraceGCExecution && item.Thread.PID == 100 && item.RunningMs == 7 &&
			item.OnChainBasis == RootCauseOnChainBasisSelfDeterministicSpan {
			found = true
		}
	}
	if !found {
		t.Fatal("local GC did not keep its own-thread rank basis")
	}
}
