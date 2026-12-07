package tracequery

import (
	"context"
	"strings"
	"testing"
)

// NS-COLL-1 (HMC-04.3 slice 1) public pins: process-scope admission reads the
// row-header host identity first; a container payload pid that collides with
// a host TGID never mixes the two processes; async owners carry their host.
// Synthetic text written for these tests (no capture bytes).

// ueventd (host 461) and a container system server (host 7731) whose payload
// pid is also 461. The container also emits a payload-only async pair.
const nsCollisionTrace = `# tracer: nop
ueventd-461 (461) [000] .... 10.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=ueventd next_pid=461 next_prio=120
binder:461_7-8465 (7731) [001] .... 10.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=binder:461_7 next_pid=8465 next_prio=120
ueventd-461 (461) [000] .... 10.001000: tracing_mark_write: B|461|HostDaemonWork
binder:461_7-8465 (7731) [001] .... 10.002000: tracing_mark_write: B|461|ContainerServerWork
binder:461_7-8465 (7731) [001] .... 10.004000: tracing_mark_write: E|461
ueventd-461 (461) [000] .... 10.010000: tracing_mark_write: E|461
binder:461_7-8465 (7731) [001] .... 10.011000: tracing_mark_write: S|461|ContainerAsync|42
binder:461_7-8465 (7731) [001] .... 10.015000: tracing_mark_write: F|461|ContainerAsync|42
ueventd-461 (461) [000] .... 10.020000: sched_switch: prev_comm=ueventd prev_pid=461 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
`

func nsCollisionSpanNames(spans []TraceSpanSummary) string {
	var out []string
	for _, s := range spans {
		out = append(out, s.Name+"@"+itoaNSColl(s.Thread.TGID)+"/"+s.ProcessMembershipSource)
	}
	return strings.Join(out, ",")
}

func itoaNSColl(v int) string {
	if v == 0 {
		return "0"
	}
	var b []byte
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		b = append([]byte{byte('0' + v%10)}, b...)
		v /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func TestNSColl1ProcessScopeAdmitsHostOnlyAndDisclosesCollision(t *testing.T) {
	idx := buildTraceIndex(t, "nscoll_host.systrace", nsCollisionTrace)
	spans, caveats := FindSpanWindows(idx, Query{PID: 461, TargetScope: TargetScopeProcess,
		TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true}, 16)
	if got := nsCollisionSpanNames(spans); got != "HostDaemonWork@461/thread_tgid+trace_mark_span_pid" {
		t.Fatalf("process scope pid=461 must admit only the host process: got %q caveats=%v", got, caveats)
	}
	if !containsSubstring(caveats, "matched_member_tids=461") || containsSubstring(caveats, "8465") && !containsSubstring(caveats, "foreign_host_tgids=7731") {
		t.Fatalf("member tids must not mix host and container: %v", caveats)
	}
	if !containsSubstring(caveats, "process_scope_namespace_collision=true; process_id=461 foreign_host_tgids=7731 foreign_rows=4") {
		t.Fatalf("collision must be disclosed with the foreign host and row count: %v", caveats)
	}
}

func TestNSColl1ProcessScopeHostWithoutCollisionHasNoDisclosure(t *testing.T) {
	trace := strings.Replace(nsCollisionTrace, "B|461|ContainerServerWork", "B|2100|ContainerServerWork", 1)
	trace = strings.Replace(trace, "tracing_mark_write: E|461\nueventd", "tracing_mark_write: E|2100\nueventd", 1)
	trace = strings.ReplaceAll(trace, "|461|ContainerAsync", "|2100|ContainerAsync")
	idx := buildTraceIndex(t, "nscoll_nocoll.systrace", trace)
	spans, caveats := FindSpanWindows(idx, Query{PID: 461, TargetScope: TargetScopeProcess,
		TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true}, 16)
	if got := nsCollisionSpanNames(spans); got != "HostDaemonWork@461/thread_tgid+trace_mark_span_pid" {
		t.Fatalf("got %q", got)
	}
	for _, c := range caveats {
		if strings.Contains(c, "process_scope_namespace_") {
			t.Fatalf("no collision exists, but a namespace disclosure was published: %v", caveats)
		}
	}
}

func TestNSColl1ContainerPayloadPIDResolvesToUniqueHost(t *testing.T) {
	// 2100 is no host TGID here; only host 7731 emits it as a payload pid.
	trace := strings.Replace(nsCollisionTrace, "B|461|ContainerServerWork", "B|2100|ContainerServerWork", 1)
	trace = strings.Replace(trace, "tracing_mark_write: E|461\nueventd", "tracing_mark_write: E|2100\nueventd", 1)
	trace = strings.ReplaceAll(trace, "|461|ContainerAsync", "|2100|ContainerAsync")
	idx := buildTraceIndex(t, "nscoll_resolve.systrace", trace)
	spans, caveats := FindSpanWindows(idx, Query{PID: 2100, TargetScope: TargetScopeProcess,
		TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true}, 16)
	if got := nsCollisionSpanNames(spans); got != "ContainerServerWork@7731/trace_mark_span_pid,ContainerAsync@7731/trace_mark_span_pid" {
		t.Fatalf("a unique container payload pid must resolve to its host process: got %q caveats=%v", got, caveats)
	}
	if !containsSubstring(caveats, "process_scope_namespace_pid_resolved=true; requested_pid=2100 host_tgid=7731") {
		t.Fatalf("resolution must be disclosed: %v", caveats)
	}
}

func TestNSColl1ResolvedHostAdmitsOnlyItsOwnPayloadRows(t *testing.T) {
	// 2100 resolves to host 7731 by its B/E emission pairs; host 7800 carries
	// payload pid 2100 only on an async pair, which never votes for a mapping
	// and is never admitted.
	trace := strings.Replace(nsCollisionTrace, "B|461|ContainerServerWork", "B|2100|ContainerServerWork", 1)
	trace = strings.Replace(trace, "tracing_mark_write: E|461\nueventd", "tracing_mark_write: E|2100\nueventd", 1)
	trace = strings.ReplaceAll(trace, "|461|ContainerAsync", "|2100|ContainerAsync")
	trace = strings.Replace(trace, "ueventd-461 (461) [000] .... 10.020000", "other-7801 (7800) [002] .... 10.016000: tracing_mark_write: S|2100|OtherAsync|7\nother-7801 (7800) [002] .... 10.017000: tracing_mark_write: F|2100|OtherAsync|7\nueventd-461 (461) [000] .... 10.020000", 1)
	idx := buildTraceIndex(t, "nscoll_resolve_foreign.systrace", trace)
	spans, caveats := FindSpanWindows(idx, Query{PID: 2100, TargetScope: TargetScopeProcess,
		TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true}, 16)
	if got := nsCollisionSpanNames(spans); got != "ContainerServerWork@7731/trace_mark_span_pid,ContainerAsync@7731/trace_mark_span_pid" {
		t.Fatalf("only the resolved host's rows may be admitted: got %q caveats=%v", got, caveats)
	}
	if !containsSubstring(caveats, "process_scope_namespace_pid_resolved=true; requested_pid=2100 host_tgid=7731") ||
		!containsSubstring(caveats, "foreign_host_tgids=7800 foreign_rows=2 in this trace carry the same payload pid") {
		t.Fatalf("resolution and the foreign rows must be disclosed: %v", caveats)
	}
}

func TestNSColl1AmbiguousContainerPayloadPIDAdmitsNothing(t *testing.T) {
	// Two host processes (7731, 7800) both emit payload pid 2100.
	trace := strings.Replace(nsCollisionTrace, "B|461|ContainerServerWork", "B|2100|ContainerServerWork", 1)
	trace = strings.Replace(trace, "tracing_mark_write: E|461\nueventd", "tracing_mark_write: E|2100\nueventd", 1)
	trace = strings.ReplaceAll(trace, "|461|ContainerAsync", "|2100|ContainerAsync")
	trace = strings.Replace(trace, "ueventd-461 (461) [000] .... 10.020000", "other-7801 (7800) [002] .... 10.016000: tracing_mark_write: B|2100|OtherContainerWork\nother-7801 (7800) [002] .... 10.017000: tracing_mark_write: E|2100\nueventd-461 (461) [000] .... 10.020000", 1)
	idx := buildTraceIndex(t, "nscoll_ambiguous.systrace", trace)
	spans, caveats := FindSpanWindows(idx, Query{PID: 2100, TargetScope: TargetScopeProcess,
		TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true}, 16)
	if len(spans) != 0 {
		t.Fatalf("an ambiguous container payload pid must admit no host row: %q", nsCollisionSpanNames(spans))
	}
	if !containsSubstring(caveats, "process_scope_namespace_pid_ambiguous=true; requested_pid=2100 host_tgids=7731,7800") {
		t.Fatalf("ambiguity must be disclosed: %v", caveats)
	}
}

func TestNSColl1UnknownHostRowsKeepPayloadIdentity(t *testing.T) {
	// "(-----)" rows carry no host TGID: the payload pid is the only identity.
	trace := `# tracer: nop
worker-501 (-----) [000] .... 2.000000: tracing_mark_write: B|42|payload only span
worker-501 (-----) [000] .... 2.500000: tracing_mark_write: E|42
`
	idx := buildTraceIndex(t, "nscoll_unknown_host.systrace", trace)
	spans, caveats := FindSpanWindows(idx, Query{PID: 42, TargetScope: TargetScopeProcess,
		TimeStart: 1.9, TimeEnd: 2.6, TimeStartSet: true, TimeEndSet: true}, 16)
	if got := nsCollisionSpanNames(spans); got != "payload only span@0/trace_mark_span_pid" {
		t.Fatalf("unknown host rows lost payload identity: %q %v", got, caveats)
	}
}

func TestNSColl1PureTargetRuleNeverAdmitsForeignPayload(t *testing.T) {
	span := TraceSpanSummary{Thread: ThreadRef{PID: 8465, TGID: 7731}, SpanPID: 461, Name: "x"}
	if TraceSpanMatchesTarget(span, ThreadRef{}, Query{PID: 461, TargetScope: TargetScopeProcess}) {
		t.Fatal("a span of host 7731 was admitted to process 461 through its container payload pid")
	}
	if !TraceSpanMatchesTarget(span, ThreadRef{}, Query{PID: 7731, TargetScope: TargetScopeProcess}) {
		t.Fatal("the host process lost its own span")
	}
	unknown := TraceSpanSummary{Thread: ThreadRef{PID: 8465}, SpanPID: 461, Name: "x"}
	if !TraceSpanMatchesTarget(unknown, ThreadRef{}, Query{PID: 461, TargetScope: TargetScopeProcess}) {
		t.Fatal("a row without host TGID lost its payload identity")
	}
}

func TestNSColl1StreamSpanLocateUsesHostIdentity(t *testing.T) {
	path := writeWindowDiscoveryTrace(t, nsCollisionTrace)
	res, err := StreamSpanLocate(context.Background(), path, TraceFlavorAuto, Query{
		View: "span_window", SpanName: "Work", PID: 461, TargetScope: TargetScopeProcess,
		TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := nsCollisionSpanNames(res.SpanWindows); got != "HostDaemonWork@461/thread_tgid+trace_mark_span_pid" {
		t.Fatalf("streaming locate mixed processes: %q caveats=%v", got, res.Caveats)
	}
	if !containsSubstring(res.Caveats, "process_scope_namespace_collision=true; process_id=461 foreign_host_tgids=7731") {
		t.Fatalf("streaming locate did not disclose the collision: %v", res.Caveats)
	}
}

// Async owner key: an S from container host 7731 (payload 461) and an F from
// host 461 (payload 461) with the same name+cookie are different owners.
func TestNSColl1AsyncOwnerKeyIncludesNamespaceHost(t *testing.T) {
	trace := `# tracer: nop
binder:461_7-8465 (7731) [001] .... 10.000000: tracing_mark_write: S|461|SharedAsync|9
ueventd-461 (461) [000] .... 10.005000: tracing_mark_write: F|461|SharedAsync|9
binder:461_7-8466 (7731) [002] .... 10.006000: tracing_mark_write: S|461|SameHostAsync|5
binder:461_7-8467 (7731) [003] .... 10.009000: tracing_mark_write: F|461|SameHostAsync|5
`
	idx := buildTraceIndex(t, "nscoll_async.systrace", trace)
	spans, caveats := FindSpanWindows(idx, Query{TimeStart: 9.9, TimeEnd: 10.1, TimeStartSet: true, TimeEndSet: true}, 16)
	var names []string
	for _, s := range spans {
		names = append(names, s.Name)
	}
	if strings.Join(names, ",") != "SameHostAsync" {
		t.Fatalf("async pairing crossed host processes or lost a same-host pair: %v caveats=%v", names, caveats)
	}
	if !containsSubstring(caveats, "incomplete_begins=1 orphan_ends=1") {
		t.Fatalf("the cross-host endpoints must stay disclosed as incomplete: %v", caveats)
	}
}

// A host task whose TID equals a container payload pid is created mid-span:
// it must not cut the container's async lane; the container host's own leader
// lifecycle must.
func TestNSColl1AsyncLifecycleFollowsHostProcess(t *testing.T) {
	trace := `# tracer: nop
binder:461_7-8465 (7731) [001] .... 10.000000: tracing_mark_write: S|461|ContainerAsync|9
creator-20 (20) [000] .... 10.001000: sched_wakeup_new: comm=newtask pid=461 prio=120 target_cpu=000
binder:461_7-8465 (7731) [001] .... 10.005000: tracing_mark_write: F|461|ContainerAsync|9
`
	idx := buildTraceIndex(t, "nscoll_async_life.systrace", trace)
	spans, caveats := FindSpanWindows(idx, Query{TimeStart: 9.9, TimeEnd: 10.1, TimeStartSet: true, TimeEndSet: true}, 16)
	if len(spans) != 1 || spans[0].Name != "ContainerAsync" {
		t.Fatalf("a foreign-namespace host task lifecycle cut the container async lane: %+v %v", spans, caveats)
	}
	cut := `# tracer: nop
app-7731 (7731) [001] .... 9.000000: tracing_mark_write: B|461|leader seen
app-7731 (7731) [001] .... 9.001000: tracing_mark_write: E|461
binder:461_7-8465 (7731) [001] .... 10.000000: tracing_mark_write: S|461|ContainerAsync|9
creator-20 (20) [000] .... 10.001000: sched_wakeup_new: comm=reused pid=7731 prio=120 target_cpu=000
binder:461_7-8465 (7731) [001] .... 10.005000: tracing_mark_write: F|461|ContainerAsync|9
`
	idx = buildTraceIndex(t, "nscoll_async_life_cut.systrace", cut)
	spans, caveats = FindSpanWindows(idx, Query{TimeStart: 9.9, TimeEnd: 10.1, TimeStartSet: true, TimeEndSet: true}, 16)
	if len(spans) != 0 || !containsSubstring(caveats, "lifecycle_cuts=1") {
		t.Fatalf("the container host's leader reuse must cut its async lane: %+v %v", spans, caveats)
	}
}

// The index-side async audit lane (duration order) is keyed like the pairer:
// a container payload pid carries its host; one namespace and unknown hosts
// keep the payload-pid key.
func TestNSColl1DurationOrderAsyncLaneIncludesNamespaceHost(t *testing.T) {
	ev := func(tid, tgid int, action string, ts float64) Event {
		return Event{Type: EventTraceMark, PID: tid, TGID: tgid, Ts: ts, SpanAction: action, SpanPID: 500, SpanName: "shared", SpanValue: "c"}
	}
	if a, b := traceAsyncSpanKey(ev(601, 600, "S", 1)), traceAsyncSpanKey(ev(701, 700, "S", 1)); a == b || a != "500@600/shared/c" {
		t.Fatalf("container async keys must carry their host: %q / %q", a, b)
	}
	for _, same := range []Event{ev(501, 500, "S", 1), ev(9, 0, "S", 1)} {
		if got := traceAsyncSpanKey(same); got != "500/shared/c" {
			t.Fatalf("one-namespace or unknown-host key changed: %q", got)
		}
	}
	// A begin on one host and an earlier-stamped end on another host are two
	// lanes: no ordering violation is reported between them.
	tracker := newDurationOrderTracker()
	tracker.observeAll(ev(601, 600, "S", 3.0))
	if v := tracker.observeAll(ev(701, 700, "F", 2.5)); len(v) != 0 {
		t.Fatalf("cross-host async rows audited as one lane: %+v", v)
	}
}

// An unpaired begin is witnessed for the process only when its row belongs
// to it: the host's own open begin is listed, a foreign host's open begin
// with the colliding payload pid is not.
func TestNSColl1UnpairedBeginWitnessFollowsHostIdentity(t *testing.T) {
	trace := strings.Replace(nsCollisionTrace, "ueventd-461 (461) [000] .... 10.020000",
		"binder:461_7-8465 (7731) [001] .... 10.016000: tracing_mark_write: B|461|ContainerUnclosed\nueventd-461 (461) [000] .... 10.017000: tracing_mark_write: B|461|HostUnclosed\nueventd-461 (461) [000] .... 10.020000", 1)
	idx := buildTraceIndex(t, "nscoll_unpaired.systrace", trace)
	_, caveats := FindSpanWindows(idx, Query{PID: 461, TargetScope: TargetScopeProcess, SpanName: "Unclosed",
		TimeStart: 9.999, TimeEnd: 10.021, TimeStartSet: true, TimeEndSet: true}, 16)
	if !containsSubstring(caveats, `trace_span_begin_unpaired=true; span_name="HostUnclosed"`) {
		t.Fatalf("the host's own unpaired begin must be witnessed: %v", caveats)
	}
	if containsSubstring(caveats, `span_name="ContainerUnclosed"`) {
		t.Fatalf("a foreign host's unpaired begin was witnessed for process 461: %v", caveats)
	}
}

// Window discovery's async carry cohorts follow the pairer: one owner is a
// payload pid together with its namespace host, and that host's lifecycle
// (not a host task whose id equals the payload pid) cuts it.
func TestNSColl1CarryDiscoveryAsyncCohortsKeepNamespaceHost(t *testing.T) {
	discover := func(t *testing.T, start, end float64, lines ...string) WindowDiscoveryResult {
		t.Helper()
		path := writeWindowDiscoveryTrace(t, strings.Join(lines, "\n"))
		result, err := DiscoverWindows(context.Background(), path, TraceFlavorAuto,
			traceMarkCarryRequest(start, end, 4, WindowDiscoveryFamilyTraceAsync))
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	t.Run("cross_host_never_pairs", func(t *testing.T) {
		result := discover(t, 4.99, 5.05,
			traceMarkTestThreadLine("w", 601, 600, 5.000, "S|500|work|1"),
			traceMarkTestThreadLine("w", 701, 700, 5.010, "F|500|work|1"))
		if n := len(traceMarkCarryCandidatesByStatus(result, WindowDiscoveryPairingCompleteExact)); n != 0 || len(result.Windows) != 0 {
			t.Fatalf("async endpoints of two hosts paired: %+v", result)
		}
	})
	t.Run("same_host_pairs", func(t *testing.T) {
		result := discover(t, 4.99, 5.05,
			traceMarkTestThreadLine("w", 601, 600, 5.000, "S|500|work|1"),
			traceMarkTestThreadLine("w", 602, 600, 5.010, "F|500|work|1"))
		if n := len(traceMarkCarryCandidatesByStatus(result, WindowDiscoveryPairingCompleteExact)); n != 1 {
			t.Fatalf("one host's async endpoints did not pair: %+v", result)
		}
	})
	t.Run("host_lifecycle_cuts_container_owner", func(t *testing.T) {
		result := discover(t, 4.99, 5.05,
			traceMarkTestThreadLine("w", 601, 600, 5.000, "S|500|old|1"),
			` creator-20 (20) [000] .... 5.010000: sched_wakeup_new: comm=reused pid=600 prio=120 target_cpu=000`,
			traceMarkTestThreadLine("w", 602, 600, 5.020, "F|500|old|1"),
			traceMarkTestThreadLine("w", 603, 600, 5.030, "S|500|new|2"),
			traceMarkTestThreadLine("w", 604, 600, 5.040, "F|500|new|2"))
		if len(traceMarkCarryCandidatesByStatus(result, WindowDiscoveryPairingLifecycleCut)) != 1 || len(result.Windows) != 1 || result.Windows[0].StartEndpoint.Name != "new" {
			t.Fatalf("host process reuse did not cut the container owner: %+v", result)
		}
	})
	t.Run("host_task_with_payload_id_does_not_cut", func(t *testing.T) {
		result := discover(t, 4.99, 5.05,
			traceMarkTestThreadLine("h", 500, 500, 4.995, "B|500|host-work"),
			traceMarkTestThreadLine("h", 500, 500, 4.996, "E|500"),
			traceMarkTestThreadLine("w", 601, 600, 5.000, "S|500|keep|1"),
			` creator-20 (20) [000] .... 5.010000: sched_wakeup_new: comm=reused pid=500 prio=120 target_cpu=000`,
			traceMarkTestThreadLine("w", 602, 600, 5.020, "F|500|keep|1"))
		if len(traceMarkCarryCandidatesByStatus(result, WindowDiscoveryPairingLifecycleCut)) != 0 {
			t.Fatalf("a host task with the payload's integer cut the container owner: %+v", result)
		}
		found := false
		for _, w := range result.Windows {
			if w.StartEndpoint.Name == "keep" {
				found = true
			}
		}
		if !found {
			t.Fatalf("container pair missing: %+v", result.Windows)
		}
	})
}
