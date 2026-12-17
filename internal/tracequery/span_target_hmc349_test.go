package tracequery

import "testing"

func TestHMC349SharedSpanTargetMembershipKeepsEngineSemantics(t *testing.T) {
	span := TraceSpanSummary{Thread: ThreadRef{PID: 7, TGID: 100, Comm: "worker"}, SpanPID: 200, Name: "arbitrary work", StartTs: 1, EndTs: 2}
	for _, tc := range []struct {
		name   string
		target ThreadRef
		query  Query
		want   bool
	}{
		{"broad", ThreadRef{}, Query{}, true},
		{"exact_tid", ThreadRef{PID: 7}, Query{PID: 7}, true},
		{"tgid_is_not_tid", ThreadRef{PID: 100}, Query{PID: 100}, false},
		{"marker_pid_is_not_tid", ThreadRef{PID: 200}, Query{PID: 200}, false},
		{"process_tgid", ThreadRef{}, Query{PID: 100, TargetScope: TargetScopeProcess}, true},
		// NS-COLL-1: without trace context the requested pid is a host process
		// id; a row of known host 100 is never admitted to process 200 through
		// its trace-mark payload pid (another pid namespace may reuse 200).
		{"process_marker_namespace_foreign_host", ThreadRef{}, Query{PID: 200, TargetScope: TargetScopeProcess}, false},
		{"tid_is_not_process", ThreadRef{}, Query{PID: 7, TargetScope: TargetScopeProcess}, false},
		{"process_missing", ThreadRef{}, Query{TargetScope: TargetScopeProcess}, false},
		{"unknown_tid", ThreadRef{PID: 99}, Query{PID: 99}, false},
		{"engine_exact_name_unchanged", ThreadRef{Comm: "worker"}, Query{Thread: "worker"}, true},
		{"partial_name_is_not_identity", ThreadRef{Comm: "work"}, Query{Thread: "work"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := TraceSpanMatchesTarget(span, tc.target, tc.query); got != tc.want {
				t.Fatalf("shared membership=%v want %v", got, tc.want)
			}
			if got := traceSpanMatchesQuery(span, tc.target, tc.query); got != tc.want {
				t.Fatal("native query target rule changed")
			}
		})
	}
	// The payload pid stays the process identity when the host is unknown, and
	// the engine's own typed namespace admission (resolved with the trace) is
	// honored by the shared rule.
	unknownHost := span
	unknownHost.Thread.TGID = 0
	engineResolved := span
	engineResolved.TargetScope, engineResolved.ProcessMembershipSource = TargetScopeProcess, "trace_mark_span_pid"
	foreignLabel := engineResolved
	foreignLabel.ProcessMembershipSource = "thread_tgid"
	processQuery := Query{PID: 200, TargetScope: TargetScopeProcess}
	for _, tc := range []struct {
		name string
		span TraceSpanSummary
		want bool
	}{
		{"unknown_host_payload_pid", unknownHost, true},
		{"engine_resolved_namespace_member", engineResolved, true},
		{"non_namespace_label_is_not_resolution", foreignLabel, false},
	} {
		if got := TraceSpanMatchesTarget(tc.span, ThreadRef{}, processQuery); got != tc.want {
			t.Fatalf("%s: shared membership=%v want %v", tc.name, got, tc.want)
		}
		if got := traceSpanMatchesQuery(tc.span, ThreadRef{}, processQuery); got != tc.want {
			t.Fatalf("%s: native query target rule changed", tc.name)
		}
	}
	if TraceSpanMatchesTarget(engineResolved, ThreadRef{}, Query{PID: 201, TargetScope: TargetScopeProcess}) {
		t.Fatal("engine namespace admission for pid 200 leaked to another requested pid")
	}
	q := Query{PID: 7, SpanName: "not this business", TimeStart: 3, TimeEnd: 4}
	if !TraceSpanMatchesTarget(span, ThreadRef{PID: 7}, q) || traceSpanMatchesQuery(span, ThreadRef{PID: 7}, q) {
		t.Fatal("identity matching absorbed window/name filters")
	}
}
