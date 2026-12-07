package tool

import (
	"strings"
	"testing"
)

// §391 T1: the typed window-table identity keys the index slice a call read.
// Two calls of one window face that read different index slices (a full
// index and a padded windowed index) publish different identities; two calls
// that read the same slice publish one identity per face member.
func TestT12TraceQueryIndexSliceKeysTheWindowTableIdentity(t *testing.T) {
	ctx, path := businessRefTestContext(t, `# tracer: nop
app-20 (20) [000] .... 5.000000: sched_switch: prev_comm=app prev_pid=20 prev_prio=120 prev_state=S ==> next_comm=swapper next_pid=0 next_prio=120
app-20 (20) [000] .... 5.000000: tracing_mark_write: B|20|Work
app-20 (20) [000] .... 5.020000: tracing_mark_write: E|20
<idle>-0 (0) [000] .... 5.030000: sched_switch: prev_comm=swapper prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=20 next_prio=120
app-20 (20) [000] .... 5.040000: tracing_mark_write: B|20|Work
app-20 (20) [000] .... 5.060000: tracing_mark_write: E|20
app-20 (20) [000] .... 5.070000: sched_switch: prev_comm=app prev_pid=20 prev_prio=120 prev_state=S ==> next_comm=swapper next_pid=0 next_prio=120
`)
	identities := func(p map[string]any) map[string]string {
		t.Helper()
		r := businessRefTestQuery(t, ctx, p)
		if !r.Success {
			t.Fatal(r.Summary)
		}
		out := map[string]string{}
		for _, obs := range r.Observations {
			if id := obs.TraceWindowTableIdentity(); id != "" {
				_, member, _ := strings.Cut(obs.ID, "#")
				out[member] = id
			}
		}
		return out
	}
	query := func(extra map[string]any) map[string]any {
		p := map[string]any{"path": path, "view": "window_stats", "time_start": 4.99, "time_end": 5.08, "pid": 20}
		for k, v := range extra {
			p[k] = v
		}
		return p
	}
	full := identities(query(nil))
	if len(full) == 0 {
		t.Fatal("fixture: the window_stats call must publish keyed window tables")
	}
	// max_depth is not part of the window face; it only keeps the run memo
	// from serving the earlier call.
	again := identities(query(map[string]any{"max_depth": 4}))
	old := traceQueryWindowedIndexMinBytes
	traceQueryWindowedIndexMinBytes = 1
	windowed := identities(query(map[string]any{"max_depth": 3}))
	traceQueryWindowedIndexMinBytes = old
	shared := 0
	for member, id := range full {
		if again[member] != id {
			t.Fatalf("one index slice, one identity for %s: %q vs %q", member, id, again[member])
		}
		if w, ok := windowed[member]; ok {
			shared++
			if w == id {
				t.Fatalf("a windowed index slice must key another identity for %s", member)
			}
		}
	}
	if shared == 0 {
		t.Fatalf("fixture: the windowed call must publish the same face members: full=%v windowed=%v", full, windowed)
	}
}

// The in-flight IO census is keyed by its view: window_stats may read a
// block-in-flight projection no other view reads, so the census of another
// view on the same window and lane is another table identity.
func TestT12TraceQueryInFlightIOCensusIsKeyedByItsView(t *testing.T) {
	ctx, path := businessRefTestContext(t, "# tracer: nop\n"+
		"io-40 (40) [003] .... 1.001000: block_rq_issue: 8,0 R 4096 () 8 + 8 [io]\n"+
		"irq-2 (2) [003] .... 1.003000: block_rq_complete: 8,0 R () 8 + 8 [0]\n"+
		"io-40 (40) [003] .... 1.006000: block_rq_issue: 8,0 R 4096 () 16 + 8 [io]\n"+
		"irq-2 (2) [003] .... 1.008000: block_rq_complete: 8,0 R () 16 + 8 [0]\n")
	census := func(view string, extra map[string]any) map[string]string {
		t.Helper()
		p := map[string]any{"path": path, "view": view, "time_start": 1, "time_end": 1.01}
		for k, v := range extra {
			p[k] = v
		}
		r := businessRefTestQuery(t, ctx, p)
		if !r.Success {
			t.Fatal(r.Summary)
		}
		out := map[string]string{}
		for _, obs := range r.Observations {
			if obs.Predicate == "io_inflight" {
				_, member, _ := strings.Cut(obs.ID, "#")
				out[member] = obs.TraceWindowTableIdentity()
			}
		}
		if len(out) == 0 {
			t.Fatalf("fixture: %s must publish the in-flight IO census", view)
		}
		return out
	}
	stats, again, other := census("window_stats", nil), census("window_stats", map[string]any{"max_depth": 3}), census("root_cause_rank", nil)
	for member, id := range stats {
		if id == "" || again[member] != id {
			t.Fatalf("one view, one census identity for %s: %q vs %q", member, id, again[member])
		}
		if other[member] == id {
			t.Fatalf("another view's census shares the identity of %s", member)
		}
	}
}

// The target account families (the account, its sleep and Binder-wait
// inventories) are keyed by the target face: two calls of one face publish
// one identity per member.
func TestT12TraceQueryTargetAccountFamiliesShareOneIdentityPerFace(t *testing.T) {
	ctx, path := businessRefTestContext(t, `# tracer: nop
app-20 (20) [000] .... 5.000000: sched_switch: prev_comm=app prev_pid=20 prev_prio=120 prev_state=S ==> next_comm=swapper next_pid=0 next_prio=120
<idle>-0 (0) [000] .... 5.030000: sched_switch: prev_comm=swapper prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=20 next_prio=120
app-20 (20) [000] .... 5.070000: sched_switch: prev_comm=app prev_pid=20 prev_prio=120 prev_state=S ==> next_comm=swapper next_pid=0 next_prio=120
`)
	families := func(depth int) map[string]string {
		t.Helper()
		r := businessRefTestQuery(t, ctx, map[string]any{"path": path, "view": "window_stats", "pid": 20, "time_start": 4.99, "time_end": 5.08, "max_depth": depth})
		if !r.Success {
			t.Fatal(r.Summary)
		}
		out := map[string]string{}
		for _, obs := range r.Observations {
			switch obs.Predicate {
			case "target_window_states", "target_sleep_inventory", "target_binder_wait_inventory":
				_, member, _ := strings.Cut(obs.ID, "#")
				out[member] = obs.TraceWindowTableIdentity()
			}
		}
		return out
	}
	first, second := families(3), families(4)
	for _, member := range []string{"target_sleep_inventory", "target_binder_wait_inventory"} {
		if _, ok := first[member]; !ok {
			t.Fatalf("fixture: the call must publish %s: %v", member, first)
		}
	}
	for member, id := range first {
		if id == "" || second[member] != id {
			t.Fatalf("one target face, one identity for %s: %q vs %q", member, id, second[member])
		}
	}
}
