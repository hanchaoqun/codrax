package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC432BusinessSegmentsPublicLongTimestamps(t *testing.T) {
	ctx, path := businessRefTestContext(t, `# tracer: nop
idle-0 (0) [000] .... 7012.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=task next_pid=7 next_prio=120
task-7 (7) [000] .... 7012.001001: tracing_mark_write: B|7|LongClock
task-7 (7) [000] .... 7012.002002: sched_switch: prev_comm=task prev_pid=7 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
irq-9 (2) [000] .... 7012.003003: sched_wakeup: comm=task pid=7 prio=120 target_cpu=000
idle-0 (0) [000] .... 7012.004004: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=task next_pid=7 next_prio=120
task-7 (7) [000] .... 7012.005005: tracing_mark_write: E|7
`)
	result := businessRefTestQuery(t, ctx, map[string]any{"path": path, "view": "window_stats", "time_start": 7012, "time_end": 7012.005005})
	if !strings.Contains(result.Summary, "clips(s):7012.001001 run 7012.002002 S 7012.003003 ready 7012.004004 run 7012.005005 open") {
		t.Fatalf("long timestamps rounded or cropped: %s", result.Summary[:min(1200, len(result.Summary))])
	}
}

func TestHMC432BusinessSegmentsPublicPartialSample(t *testing.T) {
	ctx, path := businessRefTestContext(t, `# tracer: nop
task-7 (7) [000] .... 9.000000: tracing_mark_write: B|7|LateStart
irq-9 (2) [000] .... 9.001000: sched_wakeup: comm=task pid=7 prio=120 target_cpu=000
idle-0 (0) [000] .... 9.002000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=task next_pid=7 next_prio=120
task-7 (7) [000] .... 9.003000: sched_switch: prev_comm=task prev_pid=7 prev_prio=120 prev_state=R ==> next_comm=idle next_pid=0 next_prio=120
idle-0 (0) [000] .... 9.004000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=task next_pid=7 next_prio=120
task-7 (7) [000] .... 9.005000: sched_switch: prev_comm=task prev_pid=7 prev_prio=120 prev_state=R ==> next_comm=idle next_pid=0 next_prio=120
idle-0 (0) [000] .... 9.006000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=task next_pid=7 next_prio=120
task-7 (7) [000] .... 9.007000: tracing_mark_write: E|7
`)
	result := businessRefTestQuery(t, ctx, map[string]any{"path": path, "view": "window_stats", "time_start": 9, "time_end": 9.007})
	for _, r := range result.Observations {
		if r.Predicate != types.TraceBusinessSpanPredicate {
			continue
		}
		var note businessSpanSegmentNote
		var raw string
		for _, entry := range r.RichNotes {
			if v, ok := strings.CutPrefix(entry, types.TraceNoteKeyBusinessSpanSchedulerStates+"="); ok {
				raw = v
			}
		}
		if err := json.Unmarshal([]byte(raw), &note); err != nil || note.Coverage != "partial" || note.Segments.Count != 6 {
			t.Fatalf("missing partial sample: %v %s", err, raw)
		}
		want := "4/6 ready[9.001,9.002) run[9.002,9.003) ready[9.005,9.006) run[9.006,9.007) open"
		if !strings.Contains(result.Summary, want) || !strings.Contains(result.Summary, "unobserved or unclassified time is not zero") {
			t.Errorf("preview lost sample or partial boundary: %s", result.Summary[:min(1000, len(result.Summary))])
		}
		for budget := 0; budget <= len(want); budget++ {
			got := TraceBusinessSpanSegmentPreview(r, note.TraceSpanSchedulerStates, raw, budget)
			if len(got) > budget || budget == len(want) && got != want || got != "" && (!strings.Contains(got, "/6 ") || !strings.HasSuffix(got, ")") && !strings.HasSuffix(got, ") open")) {
				t.Fatalf("budget=%d bad sample: %q", budget, got)
			}
		}
		return
	}
	t.Fatal("no public span")
}
