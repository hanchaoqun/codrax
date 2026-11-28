package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// HMC378 L8 fix-up (R-378-9 item 3, R-378-8 ③): in the first finalizer
// request a row states each cross-direction partner ONCE, with the pair total
// the reader's mutual sentences and the model's relation roster read from the
// one pair-total helper. The parts of a pair whose entries have different
// support bases (Douyin device-reboot cold start 5, TID 11105: 9.830 ms of D
// segments and 0.072 ms of one single-segment member toward one ×15 D row,
// 9.902 ms in all) stay in the typed projection; a part printed as a row
// clause beside the "not additive" teaching reads as the overlap.
//
// hmc378PairTotalTrace is the synthetic capture of the tool package's
// own-work × D fixture (internal/tool/trace_query_own_work_dio_overlap_hmc378_test.go,
// variant "fold"), rebuilt here because test helpers do not cross packages.
// app-100 verifies three classes (A, B, C: 80 ms each). Inside them it waits
// in D 40 times for 0.4 ms with no blocked reason, once per class for 1 ms on
// alpha_wait, once in A on beta_wait and once in B on gamma_wait (1 ms each),
// and once in C for 0.6 ms on delta_wait (a single wait: the single-segment
// shape). Outside the classes it waits three more times without a reason and
// on alpha_wait (twice), beta_wait and gamma_wait. worker-200 ends the
// thread's last sleep, so the thread is on its own chain. Four D seats are
// one ×4 row on the projection; its pair with the own-work row is 20 ms of
// D-segment support and 0.6 ms of single-segment support: 20.600 ms.
func hmc378PairTotalTrace() string {
	type event struct {
		ts   float64
		line string
	}
	var events []event
	add := func(ts float64, format string, args ...any) {
		events = append(events, event{ts, fmt.Sprintf(format, args...) + "\n"})
	}
	sw := func(ts float64, prevComm string, prevPID int, prevState, nextComm string, nextPID int) {
		add(ts, " %s-%d (%d) [001] .... %.6f: sched_switch: prev_comm=%s prev_pid=%d prev_prio=120 prev_state=%s ==> next_comm=%s next_pid=%d next_prio=120",
			prevComm, prevPID, prevPID, ts, prevComm, prevPID, prevState, nextComm, nextPID)
	}
	dWait := func(start, ms float64, caller string) {
		end := start + ms/1000
		sw(start, "app", 100, "D", "idle/1", 0)
		if caller != "" {
			add(end, " kworker-400 (400) [000] .... %.6f: sched_blocked_reason: pid=100 iowait=0 caller=%s", end, caller)
		}
		add(end, " kworker-400 (400) [000] .... %.6f: sched_wakeup: comm=app pid=100 prio=120 target_cpu=001", end)
		sw(end+0.00001, "idle/1", 0, "R", "app", 100)
	}
	sw(10.000, "idle/1", 0, "R", "app", 100)
	classes := []struct {
		start  float64
		name   string
		caller string
		ms     float64
	}{
		{10.010, "A", "beta_wait+0x10/0x20[sysmgr.elf]", 1.0},
		{10.110, "B", "gamma_wait+0x10/0x20[sysmgr.elf]", 1.0},
		{10.210, "C", "delta_wait+0x10/0x20[sysmgr.elf]", 0.6},
	}
	remainderInside := []int{14, 13, 13}
	for i, class := range classes {
		add(class.start, " app-100 (100) [001] .... %.6f: tracing_mark_write: B|100|VerifyClass com.example.%s", class.start, class.name)
		add(class.start+0.080, " app-100 (100) [001] .... %.6f: tracing_mark_write: E|100", class.start+0.080)
		at := class.start + 0.001
		for n := 0; n < remainderInside[i]; n++ {
			dWait(at, 0.4, "")
			at += 0.002
		}
		dWait(class.start+0.050, 1.0, "alpha_wait+0x10/0x20[sysmgr.elf]")
		dWait(class.start+0.060, class.ms, class.caller)
	}
	for _, at := range []float64{10.095, 10.195, 10.295} {
		dWait(at, 1.0, "")
	}
	dWait(10.300, 1.0, "alpha_wait+0x10/0x20[sysmgr.elf]")
	dWait(10.310, 1.0, "alpha_wait+0x10/0x20[sysmgr.elf]")
	dWait(10.320, 1.0, "beta_wait+0x10/0x20[sysmgr.elf]")
	dWait(10.330, 1.0, "gamma_wait+0x10/0x20[sysmgr.elf]")
	sw(10.350, "app", 100, "S", "idle/1", 0)
	add(10.3799, " idle/2-0 (0) [002] .... 10.379900: sched_switch: prev_comm=idle/2 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=worker next_pid=200 next_prio=120")
	add(10.3800, " worker-200 (200) [002] .... 10.380000: sched_wakeup: comm=app pid=100 prio=120 target_cpu=001")
	add(10.3801, " worker-200 (200) [002] .... 10.380100: sched_switch: prev_comm=worker prev_pid=200 prev_prio=120 prev_state=S ==> next_comm=idle/2 next_pid=0 next_prio=120")
	sw(10.38001, "idle/1", 0, "R", "app", 100)
	sw(10.399, "app", 100, "S", "idle/1", 0)
	sort.SliceStable(events, func(i, j int) bool { return events[i].ts < events[j].ts })
	var b strings.Builder
	for _, e := range events {
		b.WriteString(e.line)
	}
	return b.String()
}

// Public entry: the explorer's trace_query views on the synthetic capture and
// the finalizer's first request through the capturing adapter. Every row line
// that states the own-work / ×4 D pair states it with one clause of 20.600 ms
// (the roster's figure, read from the same helper); no line states a part
// (20.000 or 0.600 ms) as a physical overlap.
func TestHMC378FirstRequestRowClausesStateThePairTotalOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hmc378_pair_total.systrace")
	if err := os.WriteFile(path, []byte(hmc378PairTotalTrace()), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := hmc377CaptureFinalizerContext(t, hmc377Capture{name: "hmc378_pair_total", tid: 100, start: 10.000, end: 10.400}, path)
	messages, _ := hmc377CaptureFirstRequest(t, ctx)
	var request strings.Builder
	for _, message := range messages {
		request.WriteString(message.Content)
		request.WriteString("\n")
	}
	text := request.String()
	if !strings.Contains(text, "physical_relation=`overlap`; addition=`forbidden`; measured_physical_overlap=20.600ms") {
		t.Fatalf("premise: the relation roster states the own-work / D pair with its total 20.600 ms:\n%s", hmc378OverlapLines(text))
	}
	clause := regexp.MustCompile("physical_overlap_[0-9]+=`([0-9.]+)ms@lines:([0-9]+\\.\\.[0-9]+)`; peer_fix_direction=`([a-z_]+)`")
	ownWorkRows := 0
	for _, line := range strings.Split(text, "\n") {
		matches := clause.FindAllStringSubmatch(line, -1)
		if len(matches) == 0 {
			continue
		}
		toward := map[string][]string{}
		for _, m := range matches {
			toward[m[2]+"@"+m[3]] = append(toward[m[2]+"@"+m[3]], m[1])
			for _, part := range []string{"20.000", "0.600"} {
				if m[1] == part {
					t.Errorf("a part (%s ms) is stated as a physical overlap:\n%s", part, line)
				}
			}
		}
		for partner, values := range toward {
			if len(values) != 1 {
				t.Errorf("one clause per partner, got %v toward %s:\n%s", values, partner, line)
			}
		}
		if !strings.Contains(line, "kind=`class_verification`") {
			continue
		}
		ownWorkRows++
		total := 0
		for partner, values := range toward {
			if strings.HasSuffix(partner, "@io_dependency") && values[0] == "20.600" {
				total++
			}
		}
		if total != 1 {
			t.Errorf("the own-work row states its pair with the ×4 D row once, with the total 20.600 ms (got %d):\n%s", total, line)
		}
	}
	if ownWorkRows == 0 {
		t.Fatalf("premise: the own-work row prints its relation clauses:\n%s", hmc378OverlapLines(text))
	}
}

func hmc378OverlapLines(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "physical_overlap") || strings.Contains(line, "measured_physical_overlap") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
