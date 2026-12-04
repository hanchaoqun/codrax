package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Independent of role ordering: the selected role list is a fixed input.
// Every extra endpoint must have its own valid producer receipt in that same
// query; a visible census/foreign source cannot stand in for the second wake.
func TestFirstDispatchRecapReusesSelectedRolesAndTheirByteBudget(t *testing.T) {
	scope := "trace_query:publication-" + strings.Repeat("a", 64)
	ledger := types.ObservationLedger{}
	var roles []types.TraceWakeupEdgeRoleAuthority
	add := func(n, actor int, query string, selected bool) {
		ref := types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: "a.ftrace", ArtifactID: "trace_query", ArtifactKind: "trace", RawRef: "raw", PayloadRef: "payload-" + query, QueryScopeID: query,
			QueryWindowKnown: true, QueryLineRangeKnown: true, QueryWindowStartTs: 1, QueryWindowEndTs: 3, QueryTargetScope: "thread", QueryTargetPID: 41, TimeDomain: "trace_seconds", CanonicalTimeDomain: "trace_seconds", ClockAlignment: "identity"}
		wake := 1 + float64(n)/10
		line := 10 * n
		e := types.RuntimeWakeupEvent{IndexPath: ref.Path, From: "n1", To: "n2", Waker: types.RuntimeWakeupThread{PID: actor, TGID: 2, Comm: "worker"}, Wakee: types.RuntimeWakeupThread{PID: 41, TGID: 41, Comm: "app"}, Timestamp: wake, Line: line}
		w := types.TraceWakeupMeasuredWait{StartTs: wake - .004, EndTs: wake, SegmentEndTs: wake, StartLine: line - 1, SegmentState: "s_sleep"}
		d := types.TraceWakeupFirstDispatch{Line: line + 1, Timestamp: wake + .001, CPU: 0}
		d.Binding = d.Receipt(ref, e, w)
		toJSON := func(v any) []byte {
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		p := types.TraceWakeupMeasuredWaitPublication{Path: ref.Path, QueryScopeID: ref.QueryScopeID, PayloadRef: ref.PayloadRef, Wakee: e.Wakee, WakeupLine: line, Wait: w, QueryStartTs: 1, QueryEndTs: 3, FirstDispatch: toJSON(d)}
		a, b := types.RuntimeWakeupThreadLabel(e.Waker), types.RuntimeWakeupThreadLabel(e.Wakee)
		r := types.ObservationRecord{ID: fmt.Sprintf("%s#wakeup_chain_edge:%d", scope, n), Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", Role: types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard, ProvenanceLane: types.ObservationProvenanceObservedDirectCause, SourceRef: ref, Span: types.ObservationSpan{LineStart: line, LineEnd: line, StartTs: wake, EndTs: wake},
			ClaimKey: "wakeup_chain_edge:" + a + "->" + b, Subject: a, Object: b, Predicate: "wakeup_chain_edge", Value: "4.000", Unit: "ms",
			SupportRefs: []string{fmt.Sprintf("%s:%d", ref.Path, line)}, RichNotes: []string{types.TraceNoteKeyWakeupEventInstance + "=" + string(toJSON(e)), types.TraceNoteKeyWakeupMeasuredWait + "=" + string(toJSON(p)), types.TraceNoteKeyWakeupLatencyCaliber + "=sleep_start_to_sched_wakeup"}}
		ledger.Records = append(ledger.Records, r)
		if selected {
			roles = append(roles, types.TraceWakeupEdgeRoleAuthority{SourceRecordID: r.ID, Scope: scope, Waker: a, Wakee: b})
		}
	}
	for n := 1; n <= 8; n++ {
		add(n, 50+n, "A", true)
	}
	add(9, 54, "A", false)
	add(10, 54, "B", false)
	head, aliases, ends := traceFirstDispatchRecap(ledger, roles)
	current := ends[roles[3].SourceRecordID]
	if !strings.Contains(current, "L40@1.4→L41@") || !strings.Contains(current, "separate_wake (dispatch only; no inherited sleep/priority)=L90@1.9→L91@") || strings.Contains(current, "L100@") {
		t.Fatalf("missing or crossed repeated physical wake: %s", current)
	}
	size, before := len(head), 0
	for _, r := range roles {
		size += len(aliases[scope]) + len(ends[r.SourceRecordID])
		before += len(scope)
	}
	if aliases[scope] == "" || !strings.Contains(head, scope) || size > before {
		t.Fatalf("lost query ID or exceeded section budget: %d>%d: %s", size, before, head)
	}
	if h, _, es := traceFirstDispatchRecap(ledger, roles[:1]); h != "" || len(es) != 0 {
		t.Fatal("single-seat scope added new content")
	}
}
