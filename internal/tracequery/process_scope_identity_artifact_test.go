package tracequery

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// NS-COLL-1 whole-artifact identity (§391 p1e fix-up, critic B1/B3-i): the
// facts behind process-scope admission ("P is a host TGID of this trace",
// "payload P is emitted by exactly one host") are read from the whole
// artifact on every path, never from the slice a windowed index loaded.
// Synthetic text written for these tests (no capture bytes).

// Host 461 is present only through scheduler rows (a sched_switch it is
// switched out by and a sched_wakeup it emits) and only outside the query
// window; container host 7731 emits B|461| inside the window. This is the
// real shape (网易云 9.15.20: native host 1371 has 17 scheduler/binder rows
// and zero trace-mark rows; container host 8924 writes B|1371|).
const nsSchedulerOnlyHostTrace = `# tracer: nop
ueventd-461 (461) [000] .... 1.000000: sched_wakeup: comm=kworker pid=30 prio=120 target_cpu=000
ueventd-461 (461) [000] .... 1.001000: sched_switch: prev_comm=ueventd prev_pid=461 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
binder:461_7-8465 (7731) [001] .... 10.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=binder:461_7 next_pid=8465 next_prio=120
binder:461_7-8465 (7731) [001] .... 10.002000: tracing_mark_write: B|461|ContainerServerWork
binder:461_7-8465 (7731) [001] .... 10.004000: tracing_mark_write: E|461
binder:461_7-8465 (7731) [001] .... 10.020000: sched_switch: prev_comm=binder:461_7 prev_pid=8465 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
`

const nsSchedulerOnlyHostCollision = "process_scope_namespace_collision=true; process_id=461 foreign_host_tgids=7731 foreign_rows=2"

func nsWindowedQuery(view string) Query {
	return Query{View: view, PID: 461, TargetScope: TargetScopeProcess,
		TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true, Limit: 16}
}

func nsAssertHostBasisWithCollision(t *testing.T, path string, spans []TraceSpanSummary, caveats []string) {
	t.Helper()
	if len(spans) != 0 {
		t.Fatalf("%s: a container row was admitted to host process 461: %s caveats=%v", path, nsCollisionSpanNames(spans), caveats)
	}
	if !containsSubstring(caveats, nsSchedulerOnlyHostCollision) {
		t.Fatalf("%s: the host basis must disclose the collision with whole-trace facts: %v", path, caveats)
	}
	if containsSubstring(caveats, "process_scope_namespace_pid_resolved") || containsSubstring(caveats, "is not a host process id") {
		t.Fatalf("%s: pid 461 is a host process of this trace, but a namespace resolution was published: %v", path, caveats)
	}
}

func TestNSColl1SchedulerOnlyHostOutsideWindowKeepsHostBasisOnEveryPath(t *testing.T) {
	path := writeWindowDiscoveryTrace(t, nsSchedulerOnlyHostTrace)
	ctx := context.Background()

	full, err := BuildIndex(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if full.Windowed {
		t.Fatal("fixture must exercise the full index")
	}
	res := Run(full, nsWindowedQuery("span_window"))
	nsAssertHostBasisWithCollision(t, "full index Run", res.SpanWindows, res.Caveats)
	if !containsSubstring(res.Caveats, "membership_authority=host_tgid matched_member_tids=") {
		t.Fatalf("full index: membership authority must name the typed basis: %v", res.Caveats)
	}

	win, err := BuildIndexWithOptions(ctx, path, BuildOptions{TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true, AllowWindowedParse: true})
	if err != nil {
		t.Fatal(err)
	}
	if !win.Windowed {
		t.Fatal("fixture must exercise the windowed index")
	}
	for _, ev := range win.Events {
		if ev.TGID == 461 {
			t.Fatalf("fixture invalid: the host appears inside the loaded slice: %+v", ev)
		}
	}
	res = Run(win, nsWindowedQuery("span_window"))
	nsAssertHostBasisWithCollision(t, "windowed index Run", res.SpanWindows, res.Caveats)
	if !containsSubstring(res.Caveats, "membership_authority=host_tgid matched_member_tids=") {
		t.Fatalf("windowed index: membership authority must name the typed basis: %v", res.Caveats)
	}
	spans, caveats := FindSpanWindows(win, nsWindowedQuery(""), 16)
	nsAssertHostBasisWithCollision(t, "windowed index FindSpanWindows", spans, caveats)

	sq := nsWindowedQuery("span_window")
	sq.SpanName = "Work"
	streamed, err := StreamSpanLocate(ctx, path, TraceFlavorAuto, sq)
	if err != nil {
		t.Fatal(err)
	}
	nsAssertHostBasisWithCollision(t, "stream span locate", streamed.SpanWindows, streamed.Caveats)
}

func TestNSColl1WindowedIndexResolvesNamespacePIDFromWholeArtifact(t *testing.T) {
	// 2100 is no host TGID anywhere in the trace and the payload pid of
	// exactly one host's emission pairs: the windowed path resolves it, and
	// the statement "not a host process id in this trace" is true. A host
	// TGID present only outside the window is never resolved away.
	trace := strings.Replace(nsSchedulerOnlyHostTrace, "binder:461_7-8465 (7731) [001] .... 10.020000",
		"binder:461_7-8465 (7731) [001] .... 10.005000: tracing_mark_write: B|2100|ResolvedWork\n"+
			"binder:461_7-8465 (7731) [001] .... 10.006000: tracing_mark_write: E|2100\n"+
			"binder:461_7-8465 (7731) [001] .... 10.020000", 1)
	path := writeWindowDiscoveryTrace(t, trace)
	win, err := BuildIndexWithOptions(context.Background(), path, BuildOptions{TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true, AllowWindowedParse: true})
	if err != nil {
		t.Fatal(err)
	}
	q := nsWindowedQuery("span_window")
	q.PID = 2100
	res := Run(win, q)
	if got := nsCollisionSpanNames(res.SpanWindows); got != "ResolvedWork@7731/trace_mark_span_pid" {
		t.Fatalf("windowed namespace resolution: got %q caveats=%v", got, res.Caveats)
	}
	if !containsSubstring(res.Caveats, "process_scope_namespace_pid_resolved=true; requested_pid=2100 host_tgid=7731; pid 2100 is not a host process id in this trace") ||
		!containsSubstring(res.Caveats, "membership_authority=namespace_pid_unique_emission_pair matched_member_tids=8465") {
		t.Fatalf("windowed namespace resolution must be disclosed with its typed basis: %v", res.Caveats)
	}
}

func TestNSColl1ArtifactCensusIsScannedOncePerGeneration(t *testing.T) {
	path := writeWindowDiscoveryTrace(t, nsSchedulerOnlyHostTrace)
	scansBefore, _ := processIdentityCache.counters()
	for _, window := range [][2]float64{{9.999, 10.021}, {9.999, 10.010}, {10.001, 10.021}} {
		win, err := BuildIndexWithOptions(context.Background(), path, BuildOptions{TimeStart: window[0], TimeEnd: window[1], TimeStartSet: true, TimeEndSet: true, AllowWindowedParse: true})
		if err != nil {
			t.Fatal(err)
		}
		q := nsWindowedQuery("")
		q.TimeStart, q.TimeEnd = window[0], window[1]
		spans, caveats := FindSpanWindows(win, q, 16)
		nsAssertHostBasisWithCollision(t, "window", spans, caveats)
	}
	scansAfter, _ := processIdentityCache.counters()
	if scansAfter-scansBefore != 1 {
		t.Fatalf("three windows of one artifact generation must share one census scan, got %d", scansAfter-scansBefore)
	}
}

func TestNSColl1WithoutWholeArtifactFactsFailsClosedToHostBasis(t *testing.T) {
	// A windowed index with no scannable artifact: the container payload pid
	// is never resolved from the slice, the host's own rows still are
	// admitted, and the disclosure names the slice instead of asserting a
	// whole-trace fact.
	idx := &Index{
		Windowed: true, IndexTimeStart: 9.5, IndexTimeEnd: 10.5,
		Events: []Event{
			{Line: 3, Ts: 10.002, Type: EventTraceMark, Comm: "binder", PID: 8465, TGID: 7731, SpanPID: 2100, SpanAction: "B", SpanName: "ContainerOnly"},
			{Line: 4, Ts: 10.004, Type: EventTraceMark, Comm: "binder", PID: 8465, TGID: 7731, SpanPID: 2100, SpanAction: "E"},
			{Line: 5, Ts: 10.005, Type: EventTraceMark, Comm: "host", PID: 4610, TGID: 461, SpanPID: 461, SpanAction: "B", SpanName: "HostOwn"},
			{Line: 6, Ts: 10.006, Type: EventTraceMark, Comm: "host", PID: 4610, TGID: 461, SpanPID: 461, SpanAction: "E"},
			{Line: 7, Ts: 10.007, Type: EventTraceMark, Comm: "binder", PID: 8465, TGID: 7731, SpanPID: 461, SpanAction: "B", SpanName: "ContainerCollide"},
			{Line: 8, Ts: 10.008, Type: EventTraceMark, Comm: "binder", PID: 8465, TGID: 7731, SpanPID: 461, SpanAction: "E"},
		},
		FirstTs: 10.002, LastTs: 10.008,
	}
	q := Query{PID: 2100, TargetScope: TargetScopeProcess, TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true}
	spans, caveats := FindSpanWindows(idx, q, 16)
	if len(spans) != 0 {
		t.Fatalf("a slice-only identity resolved a container pid: %s", nsCollisionSpanNames(spans))
	}
	if !containsSubstring(caveats, "process_scope_identity_slice_only=true; process_id=2100; whole-trace process identity facts are unavailable (no_scannable_artifact), so the identity facts cover only the loaded slice time 9.500000..10.500000 seconds, lines 0..0") ||
		!containsSubstring(caveats, "in the loaded slice foreign_host_tgids=7731 foreign_rows=2") ||
		!containsSubstring(caveats, "membership_authority=host_tgid_slice_only") {
		t.Fatalf("the fail-closed identity must disclose its slice-only facts: %v", caveats)
	}
	if containsSubstring(caveats, "in this trace") {
		t.Fatalf("a slice-only identity asserted a whole-trace fact: %v", caveats)
	}
	q.PID = 461
	spans, caveats = FindSpanWindows(idx, q, 16)
	if got := nsCollisionSpanNames(spans); got != "HostOwn@461/thread_tgid+trace_mark_span_pid" {
		t.Fatalf("the fail-closed host basis must still admit the host's own rows only: %q %v", got, caveats)
	}
}

func TestNSColl1StreamStoppedBeforeEndFailsClosed(t *testing.T) {
	census := newProcessIdentityCensus()
	census.observe(Event{Type: EventTraceMark, PID: 8465, TGID: 7731, SpanPID: 2100, SpanAction: "B", SpanName: "w"})
	id := census.sliceOnlyIdentity(2100, processIdentityDegradeScanStopped, "lines 1..9")
	if id.Basis != processScopeBasisHostTGID || !id.SliceOnly || id.authority() != "host_tgid_slice_only" {
		t.Fatalf("a prefix census must fail closed to the host basis: %+v", id)
	}
	if _, ok := id.admits(7731, 2100); ok {
		t.Fatal("a prefix census admitted a container row by payload pid")
	}
	if c := id.caveat(); !strings.Contains(c, "(scan_stopped_before_end_of_trace)") || !strings.Contains(c, "loaded slice lines 1..9") {
		t.Fatalf("prefix disclosure: %s", c)
	}
}

// nsResolvableTrace adds a namespace pid (2100) that exactly one host emits
// as an emission pair and that is no host TGID anywhere in the trace.
func nsResolvableTrace() string {
	return strings.Replace(nsSchedulerOnlyHostTrace, "binder:461_7-8465 (7731) [001] .... 10.020000",
		"binder:461_7-8465 (7731) [001] .... 10.005000: tracing_mark_write: B|2100|ResolvedWork\n"+
			"binder:461_7-8465 (7731) [001] .... 10.006000: tracing_mark_write: E|2100\n"+
			"binder:461_7-8465 (7731) [001] .... 10.020000", 1)
}

// A streaming scan stopped by its budget holds prefix facts only: it fails
// closed to the host basis and names the scanned prefix, never resolving a
// namespace pid from the prefix.
func TestNSColl1StreamBudgetStopFailsClosedToHostBasis(t *testing.T) {
	path := writeWindowDiscoveryTrace(t, nsResolvableTrace())
	q := nsWindowedQuery("span_window")
	q.PID, q.SpanName = 2100, "ResolvedWork"
	full, err := StreamSpanLocate(context.Background(), path, TraceFlavorAuto, q)
	if err != nil {
		t.Fatal(err)
	}
	if !containsSubstring(full.Caveats, "process_scope_namespace_pid_resolved=true; requested_pid=2100 host_tgid=7731") {
		t.Fatalf("an unstopped scan resolves the namespace pid: %v", full.Caveats)
	}
	old := streamSpanLocateRequestHook
	streamSpanLocateRequestHook = func(r *WindowDiscoveryRequest) { r.EndpointLimit = 1 }
	t.Cleanup(func() { streamSpanLocateRequestHook = old })
	stopped, err := StreamSpanLocate(context.Background(), path, TraceFlavorAuto, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(stopped.SpanWindows) != 0 || containsSubstring(stopped.Caveats, "process_scope_namespace_pid_resolved") ||
		!containsSubstring(stopped.Caveats, "process_scope_identity_slice_only=true; process_id=2100; whole-trace process identity facts are unavailable (scan_stopped_before_end_of_trace), so the identity facts cover only the loaded slice lines 1..") {
		t.Fatalf("a budget-stopped scan must fail closed: spans=%s caveats=%v", nsCollisionSpanNames(stopped.SpanWindows), stopped.Caveats)
	}
}

// Past the census fact cap no whole-trace identity is asserted on any path.
func TestNSColl1IdentityFactCapFailsClosedOnEveryPath(t *testing.T) {
	old := processIdentityCensusEntryCap
	processIdentityCensusEntryCap = 2
	t.Cleanup(func() { processIdentityCensusEntryCap = old })
	path := writeWindowDiscoveryTrace(t, nsResolvableTrace())
	ctx := context.Background()
	const want = "process_scope_identity_slice_only=true; process_id=2100; whole-trace process identity facts are unavailable (identity_fact_cap_overflow)"
	check := func(name string, spans []TraceSpanSummary, caveats []string) {
		t.Helper()
		if len(spans) != 0 || containsSubstring(caveats, "process_scope_namespace_pid_resolved") || !containsSubstring(caveats, want) {
			t.Fatalf("%s: spans=%s caveats=%v", name, nsCollisionSpanNames(spans), caveats)
		}
	}
	q := nsWindowedQuery("span_window")
	q.PID = 2100
	full, err := BuildIndex(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	res := Run(full, q)
	check("full index", res.SpanWindows, res.Caveats)
	win, err := BuildIndexWithOptions(ctx, path, BuildOptions{TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true, AllowWindowedParse: true})
	if err != nil || !win.Windowed {
		t.Fatalf("windowed build: %v", err)
	}
	res = Run(win, q)
	check("windowed index", res.SpanWindows, res.Caveats)
	q.SpanName = "ResolvedWork"
	streamed, err := StreamSpanLocate(ctx, path, TraceFlavorAuto, q)
	if err != nil {
		t.Fatal(err)
	}
	check("stream", streamed.SpanWindows, streamed.Caveats)
}

// Windowed indexes whose artifacts cannot be side-scanned keep the typed
// degrade reason in their disclosure.
func TestNSColl1WindowedArtifactRosterDegradeReasons(t *testing.T) {
	path := writeWindowDiscoveryTrace(t, nsResolvableTrace())
	win, err := BuildIndexWithOptions(context.Background(), path, BuildOptions{TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true, AllowWindowedParse: true})
	if err != nil || !win.Windowed || len(win.TraceArtifacts) != 1 {
		t.Fatalf("windowed build: %v artifacts=%d", err, len(win.TraceArtifacts))
	}
	for _, c := range []struct {
		name   string
		mutate func(*TraceArtifactSource)
		reason string
	}{
		{"perf_artifact", func(s *TraceArtifactSource) { s.Kind = "perftrace" }, processIdentityDegradePerfArtifact},
		{"incompatible_artifact_only", func(s *TraceArtifactSource) { s.CausalCompatible = false }, processIdentityDegradeNoArtifact},
		{"artifact_generation_unknown", func(s *TraceArtifactSource) { s.sourceIdentity = traceFileIdentity{} }, processIdentityDegradeScanFailed},
	} {
		t.Run(c.name, func(t *testing.T) {
			idx := &Index{Windowed: true, Events: win.Events, IndexTimeStart: win.IndexTimeStart, IndexTimeEnd: win.IndexTimeEnd,
				TraceArtifacts: append([]TraceArtifactSource(nil), win.TraceArtifacts...)}
			c.mutate(&idx.TraceArtifacts[0])
			id := resolveProcessScopeIdentity(idx, 2100)
			if id.Basis != processScopeBasisHostTGID || !id.SliceOnly || id.SliceReason != c.reason {
				t.Fatalf("degrade %s: %+v", c.name, id)
			}
		})
	}
}

// The side-scan reads the generation the index was built from: an artifact
// rewritten after the build fails the scan (typed degrade), never mixing
// facts of another generation into the identity.
func TestNSColl1RewrittenArtifactFailsClosed(t *testing.T) {
	path := writeWindowDiscoveryTrace(t, nsResolvableTrace())
	win, err := BuildIndexWithOptions(context.Background(), path, BuildOptions{TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true, AllowWindowedParse: true})
	if err != nil || !win.Windowed {
		t.Fatalf("windowed build: %v", err)
	}
	if err := os.WriteFile(path, []byte(nsResolvableTrace()+"binder:461_7-8465 (7731) [001] .... 10.030000: tracing_mark_write: B|2100|Later\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id := resolveProcessScopeIdentity(win, 2100)
	if id.Basis != processScopeBasisHostTGID || !id.SliceOnly || id.SliceReason != processIdentityDegradeScanFailed {
		t.Fatalf("rewritten artifact: %+v", id)
	}
}

// Several admitted artifacts merge into one census; one overflowing artifact
// makes the merged facts unavailable (never the facts of the others alone).
func TestNSColl1MergedArtifactOverflowFailsClosed(t *testing.T) {
	small := writeWindowDiscoveryTrace(t, nsResolvableTrace())
	var big strings.Builder
	big.WriteString("# tracer: nop\n")
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&big, "w-%d (%d) [000] .... 10.%06d: sched_wakeup: comm=k pid=30 prio=120 target_cpu=000\n", 9000+i, 9000+i, 1000+i)
	}
	bigPath := filepath.Join(t.TempDir(), "big.ftrace")
	if err := os.WriteFile(bigPath, []byte(big.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	var artifacts []TraceArtifactSource
	for _, p := range []string{small, bigPath} {
		w, err := BuildIndexWithOptions(context.Background(), p, BuildOptions{TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true, AllowWindowedParse: true})
		if err != nil || len(w.TraceArtifacts) != 1 {
			t.Fatalf("build %s: %v", p, err)
		}
		artifacts = append(artifacts, w.TraceArtifacts[0])
	}
	old := processIdentityCensusEntryCap
	processIdentityCensusEntryCap = 6
	t.Cleanup(func() { processIdentityCensusEntryCap = old })
	idx := &Index{Windowed: true, TraceArtifacts: artifacts}
	id := resolveProcessScopeIdentity(idx, 2100)
	if id.Basis != processScopeBasisHostTGID || !id.SliceOnly || id.SliceReason != processIdentityDegradeOverflow {
		t.Fatalf("merged overflow: %+v", id)
	}
	idx = &Index{Windowed: true, TraceArtifacts: artifacts[:1]}
	if id := resolveProcessScopeIdentity(idx, 2100); id.Basis != processScopeBasisNamespacePID || id.HostTGID != 7731 {
		t.Fatalf("the small artifact alone resolves: %+v", id)
	}
}

// A counter row carries a process identity only with a valid owner and a
// numeric value: an unparsed counter neither resolves a namespace pid nor
// counts as a collision.
func TestNSColl1UnparsedCounterCarriesNoIdentity(t *testing.T) {
	trace := strings.Replace(nsSchedulerOnlyHostTrace, "binder:461_7-8465 (7731) [001] .... 10.020000",
		"binder:461_7-8465 (7731) [001] .... 10.005000: tracing_mark_write: C|2200|queue|not-a-number\n"+
			"binder:461_7-8465 (7731) [001] .... 10.020000", 1)
	path := writeWindowDiscoveryTrace(t, trace)
	full, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	id := resolveProcessScopeIdentity(full, 2200)
	if id.Basis != processScopeBasisHostTGID || id.ForeignRows != 0 || len(id.NamespaceHosts) != 0 {
		t.Fatalf("unparsed counter established identity facts: %+v", id)
	}
}
