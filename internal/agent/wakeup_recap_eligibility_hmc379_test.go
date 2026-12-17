package agent

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Compare the actual bounded renderer and the whole authority ledger: selecting
// a witness must not lose another query result, invent an ordering, or change
// the uncapped, audit-facing publication order.
func TestHMC379WakeupRecapPrefersProvenEventsNotDirectionsOrWitnessCount(t *testing.T) {
	type spec struct {
		time              float64
		waker             int
		relation, caliber string
		source            int
	}
	specs := []spec{
		{2, 202, "same_priority", "exact_at_point", 0},
		{2, 202, "same_priority", "exact_at_point", 1}, // same physical fact, independent query
		{3, 203, "higher_priority_waker", "closed_range_stable", 1},
		{4, 204, "lower_priority_waker", "closed_range_stable", 1},
		{5, 205, "higher_priority_waker", "exact_at_point", 1},
		{6, 206, "same_priority", "closed_range_stable", 0},
		{10, 210, "lower_priority_waker", "exact_at_point", 1},
		{1, 201, "lower_priority_waker", "advisory_nearest", 0}, // requested direction, no authority
		{7, 207, "", "", 1},
		{8, 208, "raw_priority_uninterpreted", "exact_at_point", 0},
	}
	trial := func(renamed, reversed bool) {
		t.Helper()
		var rows []types.ObservationRecord
		bySource := map[string]map[int]bool{}
		for _, s := range specs {
			token := s.source
			if renamed {
				token = 1 - token
			}
			pub := "trace_query:publication-" + strings.Repeat([]string{"a", "b"}[token], 64)
			if bySource[pub] == nil {
				bySource[pub] = map[int]bool{}
			}
			bySource[pub][s.waker] = true
			r := types.ObservationRecord{ID: fmt.Sprintf("%s#wakeup_chain_edge:%d", pub, s.waker),
				Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard,
				SourceRef: types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: "/capture/same.ftrace",
					ToolCallID: fmt.Sprintf("call-%d", s.source), QueryScopeID: fmt.Sprintf("result-%d", s.source), PayloadRef: fmt.Sprintf("/payload/%d", s.source),
					QueryWindowKnown: true, QueryWindowStartTs: 0, QueryWindowEndTs: 20, QueryTargetPID: 100, QueryTargetScope: "thread", QueryLineRangeKnown: true},
				Span:    types.ObservationSpan{StartTs: s.time, EndTs: s.time, LineStart: s.waker, LineEnd: s.waker},
				Subject: fmt.Sprintf("worker-%d", s.waker), Object: "ui-100", Predicate: "wakeup_chain_edge",
				RichNotes: []string{fmt.Sprintf("wakeup_ts=%.6f", s.time), "waker_priority=20/ohos_cfs", "wakee_priority=52/ohos_rt",
					"priority_relation=" + s.relation, "priority_relation_caliber=" + s.caliber, "waker_priority_source=" + s.caliber,
					"wakee_priority_authority=exact_at_point", "waker_priority_artifact_source=artifact:0", "wakee_priority_artifact_source=artifact:0"}}
			rows = append(rows, r)
		}
		if reversed {
			for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
		ctx := tracePrincipalValueAuthorityTestContext("ui-100", 100, rows)
		rm := &ctx.AnalysisIR.RequestModel
		rm.Intent = types.IntentExplain
		rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactDirectWaker}}
		ctx.Mutable.SetRequestModel(*rm)
		full := types.BuildTraceWakeupEdgeRoleAuthorities(types.ObservationLedger{Records: rows}, rm)
		if len(full) != len(rows) || !sort.SliceIsSorted(full, func(i, j int) bool { return full[i].Scope < full[j].Scope }) {
			t.Fatal("full query-specific audit roster was reordered or abbreviated")
		}
		got := renderAnswerDocTracePrincipalValueAuthority(ctx)
		var shown []int
		for _, line := range strings.Split(got, "\n") {
			if !strings.HasPrefix(line, "- principal_wakeup_edge_roles:") {
				continue
			}
			var waker int
			_, tail, _ := strings.Cut(line, "waker=`worker-")
			if _, err := fmt.Sscanf(tail, "%d", &waker); err != nil {
				t.Fatal(err)
			}
			_, scope, _ := strings.Cut(line, "; scope=`")
			scope, _, _ = strings.Cut(scope, "`")
			if !bySource[scope][waker] {
				t.Fatalf("visible row acquired another query's source: %s", line)
			}
			if waker == 201 && strings.Contains(line, "; priority_relation=`") {
				t.Fatal("advisory nearest acquired ordering authority")
			}
			shown = append(shown, waker)
		}
		// Six independent directly comparable facts (all directions), two
		// remaining physical facts by numeric time, no repeated-publication seat.
		want := []int{202, 203, 204, 205, 206, 210, 201, 207}
		if !reflect.DeepEqual(want, shown) || !strings.Contains(got, "emitted=8; total=10; complete=false") {
			t.Fatalf("rename=%v reverse=%v: physical roster=%v want=%v or wrong disclosed bound", renamed, reversed, shown, want)
		}
	}
	for _, renamed := range []bool{false, true} {
		for _, reversed := range []bool{false, true} {
			trial(renamed, reversed)
		}
	}
}
