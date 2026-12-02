package types

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// The native sources collide on basename, row ordinal and per-member time.
// Only the display selection, not who's qualified or bound to a source, may change.
func TestHMC379RecapEqualTimeAndMemberScopeInvariance(t *testing.T) {
	profile := b1626ProjectionProfile()
	rm := &RequestModel{RuntimeArtifactScopeProfile: profile, RuntimeTargets: []RuntimeTarget{
		{Kind: RuntimeTargetKindThread, PID: 100, Thread: "ui-100", Source: "user_explicit"},
	}}
	trial := func(rename, reverse bool) []string {
		var records []ObservationRecord
		expected := map[string]string{}
		for i := 0; i < 10; i++ {
			side := i % 2
			token := side
			if rename {
				token = 1 - side
			}
			publication := "trace_query:publication-" + strings.Repeat([]string{"a", "b"}[token], 64)
			start, end := 10.0, 10.01
			if side == 1 {
				start, end = 10.02, 10.05
			}
			r := hmc273PriorityRoleRecord()
			r.ID = fmt.Sprintf("%s#wakeup_chain_edge:%d", publication, i/2+1)
			r.Subject, r.Object = fmt.Sprintf("worker-%d", 201+i), "ui-100"
			r.SourceRef = b1626ProjectionRows([]string{"first", "second"}[side], start, end, 1, false)[0].SourceRef
			r.SourceRef.Path = []string{"/one/trace.ftrace", "/two/trace.ftrace"}[side]
			r.Span = ObservationSpan{StartTs: start + .001, EndTs: start + .001, LineStart: i/2 + 1, LineEnd: i/2 + 1}
			hmc273SetPriorityNote(&r, TraceNoteKeyWakeupTs, fmt.Sprintf("%.6f", start+.001))
			relation := []string{"higher_priority_waker", "same_priority", "lower_priority_waker", "raw_priority_uninterpreted", ""}[i/2]
			hmc273SetPriorityNote(&r, TraceNoteKeyPriorityRelation, relation)
			expected[r.ID] = fmt.Sprintf("%s/%d/%s", r.Subject, side+1, relation)
			records = append(records, r)
		}
		extra := records[0]
		extra.ID = "trace_query:filtered#wakeup_chain_edge:1"
		extra.SourceRef.QueryLineStart = 5
		extra.SourceRef.QueryLineEnd = 16
		records = append(records, extra)
		extra = records[0]
		extra.ID, extra.Object = "trace_query:wrong-target#wakeup_chain_edge:1", "other-500"
		records = append(records, extra, records[1]) // identical duplicate, not an extra seat
		extra = records[0]
		extra.ID, extra.Subject = "trace_query:conflict#wakeup_chain_edge:1", "other-301"
		other := extra
		other.RichNotes = append([]string(nil), extra.RichNotes...)
		hmc273SetPriorityNote(&other, TraceNoteKeyWakerPriority, "21/ohos_cfs")
		records = append(records, extra, other)
		if reverse {
			for i, j := 0, len(records)-1; i < j; i, j = i+1, j-1 {
				records[i], records[j] = records[j], records[i]
			}
		}
		ledger := ObservationLedger{Records: records}
		edges := BuildTraceWakeupEdgeRoleAuthorities(ledger, rm)
		if len(edges) != len(expected) {
			t.Fatalf("membership, duplicate or conflict gate changed: got %d", len(edges))
		}
		var seats []string
		for _, edge := range edges {
			label := fmt.Sprintf("%s/%d/%s", edge.Waker, edge.WindowScope.RequestedWindowOrdinal, edge.PriorityRelation)
			if expected[edge.SourceRecordID] != label || !strings.HasPrefix(edge.SourceRecordID, edge.Scope+"#") {
				t.Fatalf("wrong provenance/member/authority: %+v", edge)
			}
		}
		shown, total := BuildTraceWakeupEdgeRoleRecap(ledger, rm)
		if len(shown) != 8 || total != len(edges) {
			t.Fatalf("shown=%d total=%d", len(shown), total)
		}
		for _, edge := range shown {
			label := fmt.Sprintf("%s/%d/%s", edge.Waker, edge.WindowScope.RequestedWindowOrdinal, edge.PriorityRelation)
			if label != expected[edge.SourceRecordID] || !strings.HasPrefix(edge.SourceRecordID, edge.Scope+"#") {
				t.Fatalf("visible role stole provenance: %+v", edge)
			}
			seats = append(seats, label)
		}
		sort.Strings(seats)
		return seats
	}
	old := trial(false, false)
	for _, v := range [][2]bool{{false, true}, {true, false}, {true, true}} {
		got := trial(v[0], v[1])
		if !reflect.DeepEqual(old, got) {
			t.Errorf("rename=%t reverse=%t changed physical seats: %v != %v", v[0], v[1], old, got)
		}
	}
}

func TestHMC379RecapDefersOnlyAQualifiedRepeatedPoint(t *testing.T) {
	rm := hmc273PriorityRoleRequest()
	base := hmc273PriorityRoleRecord()
	base.SourceRef.QueryWindowKnown, base.SourceRef.QueryWindowStartTs, base.SourceRef.QueryWindowEndTs = true, 0, 20
	base.SourceRef.QueryLineRangeKnown = true
	rows := make([]ObservationRecord, 9)
	for i := range rows {
		r := base
		r.RichNotes = append([]string(nil), base.RichNotes...)
		point := max(i, 1)
		r.ID = fmt.Sprintf("scope-%d#wakeup_chain_edge:1", i)
		r.Span = ObservationSpan{StartTs: float64(point), EndTs: float64(point), LineStart: point + 20, LineEnd: point + 20}
		hmc273SetPriorityNote(&r, TraceNoteKeyWakeupTs, fmt.Sprintf("%.6f", float64(point)))
		rows[i] = r
	}
	for _, tc := range []struct {
		label      string
		change     func(*ObservationRecord)
		wantCopies int
	}{
		{"identical", func(r *ObservationRecord) {}, 1},
		{"same basename, other capture", func(r *ObservationRecord) { r.SourceRef.Path = "/another/customer.systrace" }, 2},
		{"same event, other native window", func(r *ObservationRecord) { r.SourceRef.QueryWindowEndTs = 19 }, 2},
		{"same event, unknown native ruler", func(r *ObservationRecord) { r.SourceRef.QueryWindowKnown = false }, 2},
		{"same event, other clock", func(r *ObservationRecord) { v := 0.1; r.SourceRef.ClockOffsetSec = &v }, 2},
		{"event envelope not a unique point", func(r *ObservationRecord) { r.Span.LineEnd++ }, 2},
		{"same event, distinct role evidence", func(r *ObservationRecord) { hmc273SetPriorityNote(r, TraceNoteKeyWakerPriority, "21/ohos_cfs") }, 2},
	} {
		t.Run(tc.label, func(t *testing.T) {
			probe := append([]ObservationRecord(nil), rows...)
			probe[1].RichNotes = append([]string(nil), rows[1].RichNotes...)
			tc.change(&probe[1])
			shown, total := BuildTraceWakeupEdgeRoleRecap(ObservationLedger{Records: probe}, rm)
			var copies int
			for _, edge := range shown {
				if edge.WakeupTimestamp == "1.000000" {
					copies++
				}
			}
			if total != 9 || len(shown) != 8 || copies != tc.wantCopies {
				t.Fatalf("total=%d shown=%d copies=%d", total, len(shown), copies)
			}
		})
	}
	uncapped := ObservationLedger{Records: rows[:8]}
	visible, total := BuildTraceWakeupEdgeRoleRecap(uncapped, rm)
	if total != 8 || !reflect.DeepEqual(visible, BuildTraceWakeupEdgeRoleAuthorities(uncapped, rm)) {
		t.Fatal("no truncation: leave the full versioned roster byte-identical")
	}
	// With less than eight distinct physical events, use unmodified
	// independently qualified witnesses for remaining seats; never underfill.
	for i := 2; i < len(rows); i++ {
		rows[i].Span = rows[0].Span
		rows[i].RichNotes = rows[0].RichNotes
	}
	visible, total = BuildTraceWakeupEdgeRoleRecap(ObservationLedger{Records: rows}, rm)
	ids := map[string]bool{}
	for _, edge := range visible {
		ids[edge.SourceRecordID] = true
	}
	if total != 9 || len(visible) != 8 || len(ids) != 8 {
		t.Fatalf("witnesses vanished: 8 of 9 wanted, got %d/%d (%d ids)", len(visible), total, len(ids))
	}
}

func TestHMC379RecapSparseFillStillPublishesByClassAndPhysicalTime(t *testing.T) {
	// Seven distinct facts, nine independent query witnesses. Filling the
	// eighth seat admits one repeat of the early directly comparable event;
	// do not print that repeat behind later events or behind raw context.
	var rows []ObservationRecord
	for i, at := range []int{2, 2, 2, 3, 4, 5, 6, 1, 7} {
		r := hmc273PriorityRoleRecord()
		r.ID = fmt.Sprintf("scope-%d#wakeup_chain_edge:1", i)
		r.Span = ObservationSpan{StartTs: float64(at), EndTs: float64(at), LineStart: at + 10, LineEnd: at + 10}
		r.SourceRef.QueryWindowKnown, r.SourceRef.QueryWindowEndTs, r.SourceRef.QueryLineRangeKnown = true, 20, true
		hmc273SetPriorityNote(&r, TraceNoteKeyWakeupTs, fmt.Sprintf("%d.000000", at))
		if at == 1 || at == 7 {
			hmc273SetPriorityNote(&r, TraceNoteKeyPriorityRelation, "raw_priority_uninterpreted")
		}
		rows = append(rows, r)
	}
	shown, total := BuildTraceWakeupEdgeRoleRecap(ObservationLedger{Records: rows}, hmc273PriorityRoleRequest())
	var ids, times []string
	for _, edge := range shown {
		ids = append(ids, edge.SourceRecordID)
		times = append(times, edge.WakeupTimestamp)
	}
	want := []string{"2.000000", "2.000000", "3.000000", "4.000000", "5.000000", "6.000000", "1.000000", "7.000000"}
	if total != 9 || !reflect.DeepEqual(times, want) {
		t.Fatalf("sparse fill reordered the displayed authorities: got %v, want %v; ids=%v total=%d", times, want, ids, total)
	}
}
