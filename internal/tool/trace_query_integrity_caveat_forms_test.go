package tool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// integrityCaveatFormsCapture has 48 threads that run in turn and 64 malformed
// sched_blocked_reason markers for the first of them: a result with many
// records and 64 per-marker caveats.
func integrityCaveatFormsCapture(t *testing.T) (string, string) {
	t.Helper()
	lines := []string{"idle-0 (0) [004] .... 0.999000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=w100 next_pid=100 next_prio=120"}
	prev, prevPID := "w100", 100
	for i := 1; i < 48; i++ {
		pid := 100 + i
		lines = append(lines, fmt.Sprintf("%s-%d (%d) [004] .... %.6f: sched_switch: prev_comm=%s prev_pid=%d prev_prio=120 prev_state=S ==> next_comm=w%d next_pid=%d next_prio=120", prev, prevPID, prevPID, 1.0+float64(i)*0.0001, prev, prevPID, pid, pid))
		prev, prevPID = fmt.Sprintf("w%d", pid), pid
	}
	for k := 0; k < 64; k++ {
		lines = append(lines, fmt.Sprintf("kworker-20 (20) [002] .... %.6f: sched_blocked_reason: pid=100 iowait=1 caller=f2fs_wait_on_block delay=-1", 1.006+float64(k)*0.00001))
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "many-rows.systrace")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, path
}

// The trace_query choke point gives a record only the typed caveat forms of
// its own published caveats. A view whose result publishes 64 per-marker
// caveats but whose many records hold no caveat list of their own gives no
// record a form, so the ledger compile allocates exactly as it would without
// the forms; an event search gives its inventory record exactly the forms of
// the caveats it lists, and no other record any.
func TestTraceQueryGivesARecordOnlyTheCaveatFormsItPublishes(t *testing.T) {
	dir, path := integrityCaveatFormsCapture(t)
	query := func(view string) types.ToolResult {
		wire, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": view, "time_start": 0.999, "time_end": 1.01, "limit": 40})
		result, err := (&TraceQuery{}).Execute(&types.BusContext{RepoRoot: dir, WorkDir: dir}, wire)
		if err != nil || !result.Success {
			t.Fatalf("%s: %v %s", view, err, result.Summary)
		}
		return result
	}
	stats := query("window_stats")
	if len(stats.Observations) < 40 {
		t.Fatalf("fixture must give a many-record result, got %d records", len(stats.Observations))
	}
	perMarker := 0
	for _, caveat := range traceQueryResultCaveatsWire(t, stats) {
		if strings.Contains(caveat, "blocked_reason_projection_incomplete") {
			perMarker++
		}
	}
	if perMarker != 64 {
		t.Fatalf("fixture result must publish 64 per-marker caveats, got %d", perMarker)
	}
	for _, r := range stats.Observations {
		if len(r.TraceIntegrityCaveatForms) != 0 {
			t.Fatalf("record %s holds no caveat list of its own but carries %d forms", r.ID, len(r.TraceIntegrityCaveatForms))
		}
	}
	stripped := stats
	stripped.Observations = append([]types.ObservationRecord(nil), stats.Observations...)
	for i := range stripped.Observations {
		stripped.Observations[i].TraceIntegrityCaveatForms = nil
	}
	with := types.ObservationLedgerInput{ToolResults: []types.ToolResult{stats}}
	without := types.ObservationLedgerInput{ToolResults: []types.ToolResult{stripped}}
	// Race builds randomly discard sync.Pool entries used by the compile's
	// formatting paths. Three compiles sample that unrelated pool noise rather
	// than the per-record carrier cost. Average enough compiles to retain the
	// same per-record ceiling in both normal and race builds.
	records := float64(len(stats.Observations))
	if a, b := testing.AllocsPerRun(1000, func() { _ = types.CompileObservationLedger(with) }), testing.AllocsPerRun(1000, func() { _ = types.CompileObservationLedger(without) }); a > b+records/8 {
		t.Fatalf("the ledger compile of a result without caveat-bearing records allocates %.0f times, %.0f without the forms (%.0f records)", a, b, records)
	}

	events := query("event_search")
	carrying := 0
	for _, r := range events.Observations {
		if len(r.TraceIntegrityCaveatForms) == 0 {
			continue
		}
		carrying++
		if r.EventSearchInventory == nil {
			t.Fatalf("record %s carries forms without a caveat list of its own", r.ID)
		}
		own := map[string]bool{}
		for _, caveat := range r.EventSearchInventory.Caveats {
			own[caveat] = true
		}
		for _, form := range r.TraceIntegrityCaveatForms {
			if !own[form.Text] {
				t.Fatalf("record %s carries a form it does not publish: %q", r.ID, form.Text)
			}
		}
		if len(r.TraceIntegrityCaveatForms) != 64 {
			t.Fatalf("the inventory carries %d forms for its 64 per-marker caveats", len(r.TraceIntegrityCaveatForms))
		}
	}
	if carrying != 1 {
		t.Fatalf("%d records carry forms, want the event-search inventory alone", carrying)
	}
}

// traceQueryResultCaveatsWire is the set of distinct per-marker caveat
// markers (field list and coordinates) the stored tool output holds.
func traceQueryResultCaveatsWire(t *testing.T, result types.ToolResult) []string {
	t.Helper()
	raw, err := os.ReadFile(result.RawRef)
	if err != nil {
		t.Fatalf("stored output: %v", err)
	}
	seen := map[string]bool{}
	var out []string
	for _, caveat := range traceQueryPerMarkerCaveat.FindAllString(string(raw), -1) {
		if !seen[caveat] {
			seen[caveat] = true
			out = append(out, caveat)
		}
	}
	return out
}

var traceQueryPerMarkerCaveat = regexp.MustCompile(`blocked_reason_projection_incomplete invalid=\S+ ts=\S+ cpu=-?\d+ line=\d+`)
