package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// NS-COLL-1 at the public tool entry (§391 p1e fix-up, critic B1): a process
// pid that is a host TGID present only outside the queried window (through
// scheduler rows alone) keeps its host identity on the windowed-index path
// and on the streamed path; a container that reuses the integer as its
// namespace pid inside the window is disclosed as a collision, never
// admitted, and no whole-trace fact is asserted from the loaded slice.
func TestHMC391TraceQueryProcessScopeIdentityIsWholeArtifactOnEveryPath(t *testing.T) {
	oldThreshold := traceQueryWindowedIndexMinBytes
	traceQueryWindowedIndexMinBytes = 1
	t.Cleanup(func() { traceQueryWindowedIndexMinBytes = oldThreshold })

	dir := t.TempDir()
	path := filepath.Join(dir, "ns_identity.systrace")
	if err := os.WriteFile(path, []byte(strings.Join([]string{
		`# tracer: nop`,
		`ueventd-461 (461) [000] .... 1.000000: sched_wakeup: comm=kworker pid=30 prio=120 target_cpu=000`,
		`ueventd-461 (461) [000] .... 1.001000: sched_switch: prev_comm=ueventd prev_pid=461 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120`,
		`binder:461_7-8465 (7731) [001] .... 10.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=binder:461_7 next_pid=8465 next_prio=120`,
		`binder:461_7-8465 (7731) [001] .... 10.002000: tracing_mark_write: B|461|ContainerServerWork`,
		`binder:461_7-8465 (7731) [001] .... 10.004000: tracing_mark_write: E|461`,
		`binder:461_7-8465 (7731) [001] .... 10.020000: sched_switch: prev_comm=binder:461_7 prev_pid=8465 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120`,
	}, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, extra map[string]any) string {
		t.Helper()
		params := map[string]any{
			"source": "path", "path": path, "view": "span_window",
			"pid": 461, "target_scope": "process", "time_start": 9.999, "time_end": 10.021,
		}
		for k, v := range extra {
			params[k] = v
		}
		blob, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		result, err := (&TraceQuery{}).Execute(&types.BusContext{RepoRoot: dir, WorkDir: dir}, blob)
		if err != nil {
			t.Fatal(err)
		}
		if !result.Success {
			t.Fatalf("query failed: %s", result.Summary)
		}
		return result.Summary
	}
	const collision = "caveat=process_scope_namespace_collision=true; process_id=461 foreign_host_tgids=7731 foreign_rows=2"
	for _, tc := range []struct {
		name     string
		extra    map[string]any
		windowed bool
	}{
		{name: "windowed_index", extra: nil, windowed: true},
		{name: "streamed_locate", extra: map[string]any{"span_name": "Work"}, windowed: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			summary := run(t, tc.extra)
			if got := strings.Contains(summary, "index_windowed=true"); got != tc.windowed {
				t.Fatalf("fixture must exercise the %s path (index_windowed=%v):\n%s", tc.name, got, summary)
			}
			if !strings.Contains(summary, collision) {
				t.Fatalf("the host basis must disclose the collision from whole-trace facts:\n%s", summary)
			}
			if strings.Contains(summary, "ContainerServerWork") || strings.Contains(summary, "process_scope_namespace_pid_resolved") ||
				strings.Contains(summary, "is not a host process id") {
				t.Fatalf("a container row was admitted to host process 461 or a false whole-trace claim was published:\n%s", summary)
			}
			if tc.windowed && !strings.Contains(summary, "membership_authority=host_tgid matched_member_tids=") {
				t.Fatalf("the membership authority must name the typed basis:\n%s", summary)
			}
		})
	}
}
