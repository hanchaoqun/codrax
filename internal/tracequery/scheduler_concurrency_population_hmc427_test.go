package tracequery

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHMC427PositiveTIDAndCPUSupplyAreSeparateScopes(t *testing.T) {
	for _, tc := range []struct {
		name string
		tid  int
		idle bool
	}{
		{"network-Idle", 7, false},
		{"idle_inject/0", 7, true},
		{"idle_inject/1", 7, false},
		{"idle_inject/0x", 7, false},
		{"preidle_inject/0", 7, false},
		{"unrelated", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enter := strings.Replace(concurrencyPublicSwitch(1, 0, 0, tc.tid, "S"), "next_comm=worker", "next_comm="+tc.name, 1)
			leave := strings.Replace(concurrencyPublicSwitch(1.1, 0, tc.tid, 0, "S"), "prev_comm=worker", "prev_comm="+tc.name, 1)
			idx := buildTraceIndex(t, "named.systrace", concurrencyPublicTrace(concurrencyPublicWake(1, 301), enter, leave))
			q := cmpSupplyWindowQuery()
			q.View = "window_stats"
			q.TimeStartSet, q.TimeEndSet = true, true
			stats := Run(idx, q).WindowStats
			if stats == nil || len(stats.CPU) != 1 || stats.CPU[0].CPU != 0 || stats.ComputeSupplyBalance == nil || stats.SchedulerConcurrency == nil {
				t.Fatalf("missing CPU or scheduling measurements for %s", tc.name)
			}
			wantIdle := 0.0
			if tc.idle {
				wantIdle = 100
			}
			approxEq(t, "busy", stats.CPU[0].BusyMs, 100-wantIdle)
			approxEq(t, "idle", stats.CPU[0].IdleMs, wantIdle)
			approxEq(t, "idle mismatch", stats.ComputeSupplyBalance.IdleMismatchMs, wantIdle)
			running := 0
			for _, g := range stats.SchedulerConcurrency.Groups {
				if g.State != SchedulerConcurrencyStateRunning || g.AcceptedIntervalCount == 0 {
					continue
				}
				running += g.AcceptedIntervalCount
				if g.ThreadCount != 1 || g.Values == nil || g.Values.PeakThreads != 1 || len(g.Members) != 1 || g.Members[0].Thread.PID != tc.tid {
					t.Fatalf("wrong running population: %+v", g)
				}
				approxEq(t, "scheduled thread ms", g.Values.ThreadMs, 100)
			}
			if tc.tid == 0 && running != 0 || tc.tid > 0 && running != 1 {
				t.Errorf("TID %d: %d closed running intervals", tc.tid, running)
			}
		})
	}
}

func TestHMC427DonghuNamedWorkerOccupancy(t *testing.T) {
	path := filepath.Join("..", "..", "eval", "fixtures", "real_traces", "donghu.ftrace")
	idx, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	// CPU 2, lines 2898 and 2908: next_pid 9514 switches in, then out.
	// The second query clips the same interval without changing its identity.
	for _, start := range []float64{13762.819010, 13762.819030} {
		end := 13762.819068
		stats := Run(idx, Query{View: "window_stats", TimeStart: start, TimeEnd: end, TimeStartSet: true, TimeEndSet: true}).WindowStats
		if stats == nil || stats.SchedulerConcurrency == nil {
			t.Fatal("missing window measurements")
		}
		var lane, member bool
		for _, cpu := range stats.CPU {
			if cpu.CPU == 2 {
				lane = true
				approxEq(t, "busy", cpu.BusyMs, (end-start)*1000)
				approxEq(t, "idle", cpu.IdleMs, 0)
			}
		}
		for _, g := range stats.SchedulerConcurrency.Groups {
			if g.State != SchedulerConcurrencyStateRunning {
				continue
			}
			for _, m := range g.Members {
				if m.Thread.PID == 9514 && m.Thread.Comm == "RegSampIdle" && m.CPU != nil && *m.CPU == 2 {
					member = true
				}
			}
		}
		if !lane || !member {
			t.Errorf("start %.6f: lane=%v running worker=%v", start, lane, member)
		}
	}
}

func TestHMC427OriginalPositiveTIDAccount(t *testing.T) {
	path := os.Getenv("CODRAX_HMC427_REAL_TRACE")
	if path == "" {
		t.Skip("requires the Donghu v105 NetEase Music cold start original")
	}
	const start, end = 5969.994941, 5970.622586
	// The pinned original has 559,592 lines. Keep both physical endpoints
	// even for intervals starting well before the measurement window.
	idx, err := BuildIndexWithOptions(context.Background(), path, BuildOptions{MaxEvents: 600000})
	if err != nil {
		t.Fatal(err)
	}
	stats := Run(idx, Query{View: "window_stats", TimeStart: start, TimeEnd: end, TimeStartSet: true, TimeEndSet: true}).WindowStats
	if stats == nil || stats.SchedulerConcurrency == nil || len(stats.SchedulerConcurrency.Groups) != 2 {
		t.Fatal("expected running and runnable observations")
	}
	// Integer-microsecond sweep of the original endpoints, merging overlaps
	// per TID before counting concurrent threads. Includes all positive TIDs.
	type account struct {
		intervals, threads, peak int
		area, peakMs             float64
	}
	want := map[string]account{
		SchedulerConcurrencyStateRunning:  {17497, 719, 8, 3929.116, 338.802},
		SchedulerConcurrencyStateRunnable: {17432, 721, 70, 7707.112, .049},
	}
	for _, g := range stats.SchedulerConcurrency.Groups {
		x, ok := want[g.State]
		if !ok || g.ThreadCount != x.threads || g.AcceptedIntervalCount != x.intervals || g.Values == nil || g.DepthDuration == nil || g.Values.PeakThreads != x.peak {
			t.Fatalf("%s: %d intervals, %d threads, %+v", g.State, g.AcceptedIntervalCount, g.ThreadCount, g.Values)
		}
		approxEq(t, g.State+" area", g.Values.ThreadMs, x.area)
		approxEq(t, g.State+" peak duration", g.DepthDuration.PeakDurationMs, x.peakMs)
		delete(want, g.State)
	}
}
