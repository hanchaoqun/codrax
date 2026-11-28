package tracequery

// R-378-7 §6 (lane reb1d, a site its first census missed): window_stats.
// thread_drifts sorts on LineStart alone, and a drift row's LineStart is the
// first line that names the thread in any role (the task of the line, the
// thread switched out, the one switched in, the wakee), so two threads named
// by one sched_switch line tie on the only sort key. The tie, and which rows
// the cap of 8 keeps, are decided by the thread id, never by the walk of the
// per-thread map.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two threads whose identity drifts (two process numbers each) first appear
// on the same sched_switch line: the line names both the thread switched out
// and the one switched in, so their drift rows open on one line.
func TestHMC378ThreadDriftRowsOpeningOnOneLineKeepPIDOrder(t *testing.T) {
	lines := []string{
		"a-20 (200) [000] .... 1.000000: sched_switch: prev_comm=a prev_pid=20 prev_prio=120 prev_state=S ==> next_comm=b next_pid=10 next_prio=120",
		"b-10 (100) [000] .... 1.001000: sched_switch: prev_comm=b prev_pid=10 prev_prio=120 prev_state=S ==> next_comm=a next_pid=20 next_prio=120",
		"a-20 (201) [000] .... 1.002000: sched_switch: prev_comm=a prev_pid=20 prev_prio=120 prev_state=S ==> next_comm=b next_pid=10 next_prio=120",
		"b-10 (101) [000] .... 1.003000: sched_switch: prev_comm=b prev_pid=10 prev_prio=120 prev_state=S ==> next_comm=a next_pid=20 next_prio=120",
	}
	path := filepath.Join(t.TempDir(), "drift-ties.systrace")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 64; run++ {
		idx := hmc378FreshIndex(t, path)
		stats := Run(idx, Query{View: "window_stats"}).WindowStats
		if stats == nil || len(stats.ThreadDrifts) != 2 || stats.ThreadDrifts[0].LineStart != stats.ThreadDrifts[1].LineStart {
			t.Fatalf("run %d: premise: two drift rows opening on one line, got %+v", run, stats)
		}
		if got := []int{stats.ThreadDrifts[0].PID, stats.ThreadDrifts[1].PID}; got[0] != 10 || got[1] != 20 {
			t.Fatalf("run %d: drift rows %v, want thread order [10 20]", run, got)
		}
		// The rows' caveats are published in the rows' order.
		var caveats []string
		for _, caveat := range stats.Caveats {
			if strings.Contains(caveat, "has multiple names/TGIDs") {
				caveats = append(caveats, caveat)
			}
		}
		if len(caveats) != 2 || !strings.HasPrefix(caveats[0], "pid=10 ") || !strings.HasPrefix(caveats[1], "pid=20 ") {
			t.Fatalf("run %d: drift caveats %q, want pid=10 then pid=20", run, caveats)
		}
	}
}
