package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tracebundle"
	"github.com/hanchaoqun/codrax/internal/types"
)

// integrityCaveatGroupCapture is one trace thread with three sched_blocked_reason
// markers whose delay field is malformed and one whose iowait field is: the
// engine publishes one caveat per marker (D/IO integrity facts).
const integrityCaveatGroupCapture = "idle-0 (0) [004] .... 0.999000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=writer next_pid=101 next_prio=120\n" +
	"writer-101 (101) [004] .... 1.000100: tracing_mark_write: B|101|compose\n" +
	"kworker-20 (20) [004] .... 1.000200: sched_blocked_reason: pid=101 iowait=1 caller=f2fs_wait_on_block delay=-1\n" +
	"kworker-21 (21) [002] .... 1.000300: sched_blocked_reason: pid=101 iowait=0 caller=f2fs_wait_on_block delay=-1\n" +
	"kworker-22 (22) [001] .... 1.000400: sched_blocked_reason: pid=101 iowait=1 caller=f2fs_wait_on_block delay=-1\n" +
	"kworker-23 (23) [003] .... 1.000500: sched_blocked_reason: pid=101 iowait=9 caller=f2fs_wait_on_block delay=7\n" +
	"writer-101 (101) [004] .... 1.000900: tracing_mark_write: E|101\n"

// At the real answer entry, from a real trace_query result: the per-marker
// caveats of one typed group (same malformed field, same capture) are one
// event scope note that states the shared text and the capture path once and
// lists every marker; the single caveat of the other field is written as it
// stands. Read back with the producer's spans, the notes the table references
// are exactly the caveats the engine published, and the table's own notes
// (what the reader is shown) are untouched.
func TestFinalizerRequestStatesOneBlockedReasonCaveatGroupOnceWithEveryMarker(t *testing.T) {
	result := traceInventoryScopePublicQuery(t, integrityCaveatGroupCapture, 1, 1.001, map[string]any{"pid": 101})
	published := integrityCaveatsPublishedBy(t, result)
	if len(published) != 4 {
		t.Fatalf("fixture must publish four per-marker caveats, got %d", len(published))
	}
	ctx := traceInventoryScopeContext(result, 1, 1.001)
	request := integrityCaveatFinalizerRequest(t, ctx)
	tables := integrityCaveatEventTableNotes(t, request)
	if len(tables) != 1 {
		t.Fatalf("want one native event table, got %d", len(tables))
	}
	groupNotes := integrityCaveatNotesOf(tables[0])
	if len(groupNotes) != 2 {
		t.Fatalf("want one delay group and the single iowait caveat, got %d notes: %q", len(groupNotes), groupNotes)
	}
	delay := groupNotes[0]
	if !strings.Contains(delay, "invalid=delay_invalid") || strings.Count(delay, "ts=") != 3 || strings.Count(delay, "source=") != 1 ||
		strings.Count(delay, "only the affected blocked-reason field projection was withdrawn") != 1 || strings.Count(delay, "blocked_reason_integrity_degraded=true") != 1 {
		t.Fatalf("delay group does not state its shared content once with three markers: %q", delay)
	}
	if groupNotes[1] != published[3] {
		t.Fatalf("a group of one must be its caveat as published:\n%q\n%q", groupNotes[1], published[3])
	}
	if got := integrityCaveatExpandAll(t, groupNotes); strings.Join(got, "\n") != strings.Join(published, "\n") {
		t.Fatalf("round trip\n%q\nis not the published caveats\n%q", got, published)
	}
	integrityCaveatNoMemberWrittenAlone(t, request, published[:3])
	integrityCaveatTableNotesUntouched(t, ctx, published)
}

// A prepared bundle names its systrace child, not the bundle, as the source of
// each caveat. Its caveats group by their typed family: the field-withdrawn
// markers in one note, the markers whose PID candidate set was truncated in
// another, each family's statement and the child's path once; neither family
// absorbs the other. The bundle's primary systrace child always owns the first
// lines of its line space (the manifest's systrace reference is declared
// first), so none of these caveats carries a source-local line; a caveat that
// does ("source=P local_line=M") is never folded and is written as it stands
// (pinned on the typed forms, internal/types).
func TestFinalizerRequestGroupsABundleCapturesCaveatsByFamilyWithTheChildAsSource(t *testing.T) {
	var truncated []string
	for pid := 300; pid < 334; pid++ {
		truncated = append(truncated, fmt.Sprintf("pid=%d", pid))
	}
	systrace := strings.Join([]string{
		"idle-0 (0) [004] .... 0.999000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=writer next_pid=101 next_prio=120",
		"writer-101 (101) [004] .... 1.000100: tracing_mark_write: B|101|compose",
		"kworker-20 (20) [004] .... 1.000200: sched_blocked_reason: pid=101 iowait=1 caller=f2fs_wait_on_block delay=-1",
		"kworker-21 (21) [002] .... 1.000300: sched_blocked_reason: pid=101 iowait=0 caller=f2fs_wait_on_block delay=-1",
		"kworker-22 (22) [001] .... 1.000400: sched_blocked_reason: pid=101 iowait=1 caller=f2fs_wait_on_block delay=-1",
		"kworker-23 (23) [003] .... 1.000500: sched_blocked_reason: pid=101 " + strings.Join(truncated, " ") + " iowait=1 caller=f2fs_wait_on_block delay=4",
		"kworker-24 (24) [005] .... 1.000600: sched_blocked_reason: pid=101 " + strings.Join(truncated, " ") + " iowait=0 caller=f2fs_wait_on_block delay=5",
		"writer-101 (101) [004] .... 1.000900: tracing_mark_write: E|101",
	}, "\n") + "\n"
	dir := t.TempDir()
	bundle, child := integrityCaveatBundleCapture(t, dir, systrace)
	result := integrityCaveatEventSearch(t, dir, bundle, 1, 1.001)
	published := integrityCaveatsPublishedBy(t, result)
	if len(published) != 5 {
		t.Fatalf("fixture must publish five per-marker caveats, got %d: %q", len(published), published)
	}
	for i, caveat := range published {
		if strings.Count(caveat, " source="+child+"; ") != 1 || strings.Contains(caveat, bundle) {
			t.Fatalf("caveat %d does not name the systrace child as its source: %q", i, caveat)
		}
		if truncatedRow := strings.Contains(caveat, "blocked_reason_pid_candidate_set_truncated=true"); truncatedRow != (i >= 3) {
			t.Fatalf("caveat %d is not the fixture's family: %q", i, caveat)
		}
	}
	ctx := traceInventoryScopeContext(result, 1, 1.001)
	request := integrityCaveatFinalizerRequest(t, ctx)
	tables := integrityCaveatEventTableNotes(t, request)
	if len(tables) != 1 {
		t.Fatalf("want one native event table, got %d", len(tables))
	}
	notes := integrityCaveatNotesOf(tables[0])
	if len(notes) != 2 {
		t.Fatalf("want one note per typed family, got %d: %q", len(notes), notes)
	}
	delay, cut := notes[0], notes[1]
	if !strings.Contains(delay, "invalid=delay_invalid ") || strings.Count(delay, "ts=") != 3 || strings.Count(delay, " source="+child+"; ") != 1 ||
		strings.Count(delay, "only the affected blocked-reason field projection was withdrawn") != 1 || strings.Contains(delay, "candidate_set_truncated") {
		t.Fatalf("field-withdrawn family not stated once with its three markers: %q", delay)
	}
	if !strings.Contains(cut, "invalid=pid_duplicate ") || strings.Count(cut, "ts=") != 2 || strings.Count(cut, " source="+child+"; ") != 1 ||
		strings.Count(cut, "blocked_reason_pid_candidate_set_truncated=true affected_pid_scope=all") != 1 || strings.Contains(cut, "only the affected blocked-reason field projection") {
		t.Fatalf("candidate-truncated family not stated once with its two markers: %q", cut)
	}
	if got := integrityCaveatExpandAll(t, notes); strings.Join(got, "\n") != strings.Join(published, "\n") {
		t.Fatalf("round trip\n%q\nis not the published caveats\n%q", got, published)
	}
	integrityCaveatNoMemberWrittenAlone(t, request, published)
	integrityCaveatTableNotesUntouched(t, ctx, published)
}

// integrityCaveatOrderCapture puts five malformed-delay markers of one thread
// in an order that is neither their text order nor their time order: a
// timestamp gains a digit (9.999990, then 10.000010), one instant has a
// marker on cpu 9 and then on cpu 10, and the last row is earlier in time
// than the one before it (a capture that is not strictly time-ordered).
const integrityCaveatOrderCapture = "idle-0 (0) [004] .... 9.999000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=writer next_pid=101 next_prio=120\n" +
	"writer-101 (101) [004] .... 9.999100: tracing_mark_write: B|101|compose\n" +
	"kworker-20 (20) [003] .... 9.999990: sched_blocked_reason: pid=101 iowait=1 caller=f2fs_wait_on_block delay=-1\n" +
	"kworker-21 (21) [003] .... 10.000010: sched_blocked_reason: pid=101 iowait=0 caller=f2fs_wait_on_block delay=-1\n" +
	"kworker-22 (22) [009] .... 10.000020: sched_blocked_reason: pid=101 iowait=1 caller=f2fs_wait_on_block delay=-1\n" +
	"kworker-23 (23) [010] .... 10.000020: sched_blocked_reason: pid=101 iowait=1 caller=f2fs_wait_on_block delay=-1\n" +
	"kworker-24 (24) [002] .... 10.000015: sched_blocked_reason: pid=101 iowait=0 caller=f2fs_wait_on_block delay=-1\n" +
	"writer-101 (101) [004] .... 10.000900: tracing_mark_write: E|101\n"

var integrityCaveatMarkerCoordinates = regexp.MustCompile(`ts=(\S+) cpu=(-?\d+) line=(\d+)`)

// At the real answer entry, from a real trace_query result: a group lists its
// markers in the order the engine published them (its ledger's line order,
// the order of the table's notes), not in the order of their text or their
// time, and the group reads back into the published caveats in that order.
func TestFinalizerRequestListsAGroupsMarkersInTheEnginesOrderNotTheirTextOrTime(t *testing.T) {
	result := traceInventoryScopePublicQuery(t, integrityCaveatOrderCapture, 9.999, 10.001, map[string]any{"pid": 101})
	published := integrityCaveatsPublishedBy(t, result)
	if len(published) != 5 {
		t.Fatalf("fixture must publish five per-marker caveats, got %d: %q", len(published), published)
	}
	var lead, source, tail string
	var markers []string
	var times []float64
	for i, caveat := range published {
		m := integrityCaveatGroup.FindStringSubmatch(caveat)
		if m == nil || strings.Contains(m[2], ", ") {
			t.Fatalf("published caveat %d is not one marker's caveat: %q", i, caveat)
		}
		if i == 0 {
			lead, source, tail = m[1], m[3], m[4]
		} else if m[1] != lead || m[3] != source || m[4] != tail {
			t.Fatalf("fixture: caveat %d is not of the first caveat's group: %q", i, caveat)
		}
		c := integrityCaveatMarkerCoordinates.FindStringSubmatch(m[2])
		if c == nil || c[3] != fmt.Sprint(i+3) {
			t.Fatalf("fixture: the engine must publish in its ledger's line order (rows 3..7), caveat %d: %q", i, m[2])
		}
		ts, err := strconv.ParseFloat(c[1], 64)
		if err != nil {
			t.Fatal(err)
		}
		markers, times = append(markers, m[2]), append(times, ts)
	}
	if !strings.Contains(lead, "invalid=delay_invalid ") || slices.IsSorted(markers) || sort.Float64sAreSorted(times) ||
		!strings.Contains(markers[2], " cpu=9 ") || !strings.Contains(markers[3], " cpu=10 ") {
		t.Fatalf("fixture: the engine's order must differ from the text order and from the time order: %q", markers)
	}
	ctx := traceInventoryScopeContext(result, 9.999, 10.001)
	request := integrityCaveatFinalizerRequest(t, ctx)
	tables := integrityCaveatEventTableNotes(t, request)
	if len(tables) != 1 {
		t.Fatalf("want one native event table, got %d", len(tables))
	}
	notes := integrityCaveatNotesOf(tables[0])
	if want := lead + strings.Join(markers, ", ") + source + tail; len(notes) != 1 || notes[0] != want {
		t.Fatalf("the group does not list its markers in the engine's order:\n%q\nwant\n%q", notes, want)
	}
	if got := integrityCaveatExpandAll(t, notes); !reflect.DeepEqual(got, published) {
		t.Fatalf("round trip\n%q\nis not the published caveats in their order\n%q", got, published)
	}
	integrityCaveatNoMemberWrittenAlone(t, request, published)
	integrityCaveatTableNotesUntouched(t, ctx, published)
}

var integrityCaveatScopeLine = regexp.MustCompile(`^- (event-scope-\d+): (.*)$`)

// integrityCaveatFinalizerRequest is the text of the one request the real
// finalizer entry sends for ctx.
func integrityCaveatFinalizerRequest(t *testing.T, ctx *types.AgentContext) string {
	t.Helper()
	reg := tool.NewRegistry()
	reg.Register(&tool.EmitAnswerDocument{})
	capture := &traceTeachingCaptureLLM{stop: errors.New("captured answer request")}
	if _, err := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: reg, MaxIterations: 1}).Execute(ctx, traceTeachingSkill(t, "answer-document-skill")); !errors.Is(err, capture.stop) || capture.calls != 1 {
		t.Fatalf("expected exactly one real adapter request: calls=%d err=%v", capture.calls, err)
	}
	var request strings.Builder
	for _, m := range capture.messages {
		request.WriteString(m.Content)
		request.WriteByte('\n')
	}
	return request.String()
}

// integrityCaveatEventTableNotes resolves, for every native event table line
// of the request in order, its scope_refs through the event scope definitions.
func integrityCaveatEventTableNotes(t *testing.T, request string) [][]string {
	t.Helper()
	defs := map[string]string{}
	var tables [][]string
	for _, line := range strings.Split(request, "\n") {
		if m := integrityCaveatScopeLine.FindStringSubmatch(line); m != nil {
			defs[m[1]] = m[2]
			continue
		}
		if !strings.HasPrefix(line, "- observation_id=") || !strings.Contains(line, "; field_catalog=") {
			continue
		}
		_, refs, ok := strings.Cut(line, "; scope_refs=")
		if !ok {
			t.Fatalf("event table without scope refs: %s", line)
		}
		refs, _, _ = strings.Cut(refs, ";")
		var notes []string
		for _, ref := range strings.Split(refs, ",") {
			note, ok := defs[ref]
			if !ok {
				t.Fatalf("scope ref %s is not defined before its table", ref)
			}
			notes = append(notes, note)
		}
		tables = append(tables, notes)
	}
	return tables
}

func integrityCaveatNotesOf(notes []string) []string {
	var out []string
	for _, note := range notes {
		if strings.HasPrefix(note, "blocked_reason_integrity_degraded=true; blocked_reason_projection_incomplete ") {
			out = append(out, note)
		}
	}
	return out
}

// The test's own mechanical inverse of a written group: split the marker run
// on ", " and put each marker back between the shared lead and the source
// clause. A single caveat (with or without a source-local line) reads back as
// itself.
var integrityCaveatGroup = regexp.MustCompile(`^(blocked_reason_integrity_degraded=true; blocked_reason_projection_incomplete invalid=\S+ )((?:ts=\S+ cpu=-?\d+ line=\d+)(?:, ts=\S+ cpu=-?\d+ line=\d+)*)((?: source=.+?)?(?: local_line=\d+)?)(; .*)$`)

func integrityCaveatExpandAll(t *testing.T, notes []string) []string {
	t.Helper()
	var out []string
	for _, note := range notes {
		m := integrityCaveatGroup.FindStringSubmatch(note)
		if m == nil {
			t.Fatalf("not a reversible caveat note: %q", note)
		}
		for _, marker := range strings.Split(m[2], ", ") {
			out = append(out, m[1]+marker+m[3]+m[4])
		}
	}
	return out
}

// No note of the request writes a grouped caveat one by one. The only other
// place the engine's caveats reach these small requests is the published
// event preview's receipt object, which carries the query's caveat list as its
// own JSON field and is not a note (it stays as it is).
func integrityCaveatNoMemberWrittenAlone(t *testing.T, request string, grouped []string) {
	t.Helper()
	for _, caveat := range grouped {
		for _, line := range strings.Split(request, "\n") {
			if !strings.Contains(line, caveat) {
				continue
			}
			if !strings.HasPrefix(line, "- {") || !strings.Contains(line, `"caveats":[`) {
				t.Fatalf("a grouped caveat is still written one by one: %.200s", line)
			}
		}
	}
}

// The table's own notes, which the reader is shown, keep every caveat.
func integrityCaveatTableNotesUntouched(t *testing.T, ctx *types.AgentContext, published []string) {
	t.Helper()
	contract := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromAgentContext(ctx, 0))
	if contract == nil {
		t.Fatal("no measurement contract")
	}
	events := 0
	for _, table := range contract.Tables {
		if table.EventData == nil {
			continue
		}
		events++
		have := map[string]bool{}
		for _, note := range table.Notes {
			have[note] = true
		}
		for _, caveat := range published {
			if !have[caveat] {
				t.Fatalf("the table's own notes lost %q", caveat)
			}
		}
	}
	if events == 0 {
		t.Fatal("no native event table in the contract")
	}
}

func integrityCaveatsPublishedBy(t *testing.T, result types.ToolResult) []string {
	t.Helper()
	for _, r := range result.Observations {
		if r.EventSearchInventory == nil {
			continue
		}
		var out []string
		for _, caveat := range r.EventSearchInventory.Caveats {
			if strings.Contains(caveat, "blocked_reason_projection_incomplete") {
				out = append(out, caveat)
			}
		}
		return out
	}
	t.Fatal("no event search inventory in the result")
	return nil
}

// integrityCaveatEventSearch is the public trace_query event_search of the
// fixture thread over [start, end) on path.
func integrityCaveatEventSearch(t *testing.T, dir, path string, start, end float64) types.ToolResult {
	t.Helper()
	wire, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search", "time_start": start, "time_end": end, "limit": 40, "pid": 101})
	result, err := (&tool.TraceQuery{}).Execute(&types.BusContext{RepoRoot: dir, WorkDir: dir}, wire)
	if err != nil || !result.Success {
		t.Fatalf("public event_search failed: %v / %s", err, result.Summary)
	}
	return result
}

// integrityCaveatBundleCapture writes a prepared trace bundle with one
// systrace child (body) and one perftrace child, and returns the bundle path
// and the systrace child as the engine names it.
func integrityCaveatBundleCapture(t *testing.T, dir, body string) (string, string) {
	t.Helper()
	write := func(name, content string) map[string]any {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256([]byte(content))
		return map[string]any{"path": name, "bytes": len(content), "sha256": hex.EncodeToString(digest[:])}
	}
	sys := write("capture.systrace", body)
	sys["type"] = "systrace"
	perf := write("capture.perftrace", "perf-20 (20) [000] .... 1.000700: perf_sample: cpu=0 pid=20 tid=20 period=1 event=cpu-cycles symbol=Warmup dso=lib.so source=test\n")
	perf["type"] = "perftrace"
	perf["perf_capability"] = map[string]any{"time_domain": "trace_seconds", "thread_identity": "sample_pid_tid_thread_comm", "cpu_identity": "sample_cpu", "trace_query_ready": true}
	artifacts := []map[string]any{perf, sys}
	var members []tracebundle.CaptureMember
	for _, a := range artifacts {
		members = append(members, tracebundle.CaptureMember{Type: a["type"].(string), Path: a["path"].(string), Bytes: int64(a["bytes"].(int)), SHA256: a["sha256"].(string)})
	}
	capture, err := tracebundle.CaptureID(members)
	if err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]any{"schema": tracebundle.SchemaV2, "capture_id": capture, "systrace": "capture.systrace", "artifacts": artifacts})
	bundle := filepath.Join(dir, "capture.tracebundle.json")
	if err := os.WriteFile(bundle, manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	child, err := filepath.EvalSymlinks(filepath.Join(dir, "capture.systrace"))
	if err != nil {
		t.Fatal(err)
	}
	return bundle, child
}
