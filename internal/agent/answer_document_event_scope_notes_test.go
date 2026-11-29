package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// sixtyFourMarkerCapture is one thread with 64 sched_blocked_reason markers
// whose delay field is malformed, 100 µs apart from 1.000100 s: one typed
// group of 64 per-marker caveats (the engine's ledger holds 64).
func sixtyFourMarkerCapture() (string, []float64) {
	lines := []string{
		"idle-0 (0) [004] .... 0.999000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=writer next_pid=101 next_prio=120",
		"writer-101 (101) [004] .... 1.000000: tracing_mark_write: B|101|compose",
	}
	var at []float64
	for k := 0; k < 64; k++ {
		ts := 1.0001 + float64(k)*0.0001
		at = append(at, ts)
		lines = append(lines, fmt.Sprintf("kworker-%d (%d) [00%d] .... %.6f: sched_blocked_reason: pid=101 iowait=1 caller=f2fs_wait_on_block delay=-1", 20+k, 20+k, k%8, ts))
	}
	lines = append(lines, "writer-101 (101) [004] .... 1.006900: tracing_mark_write: E|101")
	return strings.Join(lines, "\n") + "\n", at
}

// eventScopeWindowContext runs one public event_search per window over one
// capture file and hands every result to the finalizer.
func eventScopeWindowContext(t *testing.T, capture string, windows [][2]float64) (*types.AgentContext, []types.ToolResult) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "markers.trace")
	if err := os.WriteFile(path, []byte(capture), 0o600); err != nil {
		t.Fatal(err)
	}
	var results []types.ToolResult
	for _, w := range windows {
		results = append(results, integrityCaveatEventSearch(t, dir, path, w[0], w[1]))
	}
	ctx := traceEventInventoryPublicContext(results)
	ctx.Stage, ctx.AgentName = types.StageFinalize, types.AgentFinalizer
	ctx.AnalysisIR.RequestModel.RuntimeTargets = []types.RuntimeTarget{{Kind: types.RuntimeTargetKindThread, PID: 101, Thread: "writer-101", Source: "user_explicit"}}
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{
		Scope:        types.RuntimeQuestionScopeBoundedFactSet,
		FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOccurrenceTime},
	}
	return ctx, results
}

// eventScopeSizes measures both renderings of the event scope notes on the
// contract and roster the finalizer's measurement tables read.
func eventScopeSizes(t *testing.T, ctx *types.AgentContext) (grouped, today answerDocEventScopeSize) {
	t.Helper()
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	if view == nil || !view.RuntimeMeasurementContract.HasTraceIntegrityCaveatForms() {
		t.Fatal("the contract carries no typed caveat form")
	}
	choices, _ := runtimeMeasurementHandoffRoster(view.RuntimeMeasurementContract.Choices(), 32)
	return answerDocEventScopeSizeOf(view.RuntimeMeasurementContract, choices, true), answerDocEventScopeSizeOf(view.RuntimeMeasurementContract, choices, false)
}

// Twenty-eight event tables whose caveat member sets are 28 distinct, nearly
// complete subsets of 64 markers (prefixes and suffixes of the marker run):
// grouped, every table needs its own long group note, while today's rendering
// defines each caveat once and lists short references. The grouped rendering is larger here, so the request
// writes today's: every caveat its own definition, every table its own
// references, nothing folded. With two of those tables the grouped rendering
// is smaller and is written. Either way every table reads back its own caveats.
func TestFinalizerRequestWritesTodaysEventScopesWhereGroupingWouldGrowThem(t *testing.T) {
	capture, at := sixtyFourMarkerCapture()
	var windows [][2]float64
	for k := 0; k < 14; k++ { // [1.0, after marker 63-k]
		windows = append(windows, [2]float64{1.0, at[63-k] + 0.00005})
	}
	for k := 1; k <= 14; k++ { // [before marker k, 1.007]
		windows = append(windows, [2]float64{at[k] - 0.00005, 1.007})
	}
	for _, tc := range []struct {
		name    string
		windows [][2]float64
		grouped bool
	}{
		{"twenty-eight near-complete member sets", windows, false},
		{"two member sets", windows[:2], true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, results := eventScopeWindowContext(t, capture, tc.windows)
			grouped, today := eventScopeSizes(t, ctx)
			t.Logf("event scope bytes: grouped %+v, today %+v", grouped, today)
			if grouped.smallerThan(today) != tc.grouped || today.smallerThan(grouped) == tc.grouped {
				t.Fatalf("fixture is not the case it names: grouped %+v, today %+v", grouped, today)
			}
			request := integrityCaveatFinalizerRequest(t, ctx)
			tables := integrityCaveatEventTableNotes(t, request)
			if len(tables) != len(tc.windows) {
				t.Fatalf("want %d native event tables, got %d", len(tc.windows), len(tables))
			}
			published := map[string]bool{}
			var want [][]string
			for _, result := range results {
				caveats := integrityCaveatsPublishedBy(t, result)
				want = append(want, caveats)
				for _, caveat := range caveats {
					published[caveat] = true
				}
			}
			for i, table := range tables {
				notes := integrityCaveatNotesOf(table)
				folded := len(notes) < len(want[i])
				if folded != tc.grouped {
					t.Fatalf("table %d: %d caveat notes for %d caveats (grouped=%t)", i, len(notes), len(want[i]), tc.grouped)
				}
				// Tables are written in the roster's order; match each to the
				// result whose caveats it reads back.
				got := strings.Join(integrityCaveatExpandAll(t, notes), "\n")
				matched := false
				for _, caveats := range want {
					matched = matched || got == strings.Join(caveats, "\n")
				}
				if !matched {
					t.Fatalf("table %d does not read back the caveats of any one query", i)
				}
			}
			defined := 0
			for _, line := range strings.Split(request, "\n") {
				if m := integrityCaveatScopeLine.FindStringSubmatch(line); m != nil && strings.HasPrefix(m[2], "blocked_reason_integrity_degraded=true; blocked_reason_projection_incomplete ") {
					defined++
					if !tc.grouped && !published[m[2]] {
						t.Fatalf("today's rendering defines a note that is not one published caveat: %.200s", m[2])
					}
				}
			}
			if !tc.grouped && defined != len(published) {
				t.Fatalf("today's rendering defines %d caveat notes for %d published caveats", defined, len(published))
			}
		})
	}
}

// The request writes the grouped rendering only when it is strictly smaller
// in content bytes and in its JSON string encoding; a tie, or a rendering
// smaller by one measure only, keeps today's.
func TestEventScopeGroupingIsChosenOnlyWhenStrictlySmallerByBothMeasures(t *testing.T) {
	today := answerDocEventScopeSize{content: 100, encoded: 110}
	for _, tc := range []struct {
		grouped answerDocEventScopeSize
		want    bool
	}{
		{answerDocEventScopeSize{99, 109}, true},
		{answerDocEventScopeSize{100, 110}, false},
		{answerDocEventScopeSize{100, 109}, false},
		{answerDocEventScopeSize{99, 110}, false},
		{answerDocEventScopeSize{101, 109}, false},
		{answerDocEventScopeSize{99, 111}, false},
	} {
		if got := tc.grouped.smallerThan(today); got != tc.want {
			t.Errorf("grouped %+v vs today %+v: smaller=%t, want %t", tc.grouped, today, got, tc.want)
		}
	}
}

// The size of a rendering is what the roster's own writer writes from the
// notes of the event tables it writes, and the encoded measure counts the
// escapes a JSON string adds.
func TestEventScopeSizeIsTheWritersOwnOutputOverTheEventTablesItWrites(t *testing.T) {
	event := func(notes ...string) types.RuntimeMeasurementTable {
		return types.RuntimeMeasurementTable{EventData: &types.RuntimeEventData{}, Notes: notes}
	}
	choices := []types.RuntimeMeasurementTable{
		event(`a "quoted" note`, "b"),
		{Notes: []string{"not an event table"}},
		event("b", "c\\d"),
	}
	got := answerDocEventScopeSizeOf(nil, choices, false)
	var b strings.Builder
	notes := &answerDocEventScopeNotes{refs: map[string]string{}}
	content, encoded := 0, 0
	for _, table := range []types.RuntimeMeasurementTable{choices[0], choices[2]} {
		b.Reset()
		refs := notes.write(&b, table.Notes)
		content += b.Len() + len(refs)
		encoded += b.Len() + len(refs)
	}
	encoded += 2 + 1 + 3 // two escaped quotes, one escaped backslash, three escaped newlines
	if got.content != content || got.encoded != encoded {
		t.Fatalf("size %+v, want content=%d encoded=%d", got, content, encoded)
	}
}
