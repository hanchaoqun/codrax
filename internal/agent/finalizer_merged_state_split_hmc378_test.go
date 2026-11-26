package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/analysis/tracefinding"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The first finalizer request states a ×N merged row's D-state / IO-wait split
// as the merge decided it from its members. Before, the merged row printed its
// first member's split under the members' Σ (Douyin device-reboot cold start 5,
// TID 11105: a ×15 D row of 24.612 ms with `d_state:22.326ms`). A plain split
// keeps today's clause; a partial Σ says how many of the merged observations it
// covers; a value that is not a member sum says that no breakdown is derivable
// — the breakdown never leaves the request silently.

func TestHMC378HandoffStatesTheMergedRowSplitBasis(t *testing.T) {
	inside := true
	row := func(id string, d, io float64, basis string, members int) types.TraceCausalProjectionNode {
		return types.TraceCausalProjectionNode{EvidenceID: id, Subject: "app-100", StateKind: "d_state_or_io_wait",
			TypeToken: "d_state_or_io_wait", Object: "d_state_or_io_wait", ImpactMS: 7.3, EffectiveImpactMS: 7.3, Rank: 2,
			MergedCount: 5, DStateSplitMS: d, IOWaitSplitMS: io, MergedStateSplitBasis: basis, MergedStateSplitMembers: members,
			WithinRequestedWindow: &inside}
	}
	for _, tc := range []struct {
		name      string
		node      types.TraceCausalProjectionNode
		want      string
		forbidden []string
	}{
		{"plain", row("plain-row", 7.3, 0, "", 0),
			"; row_state_breakdown=`d_state:7.300ms,io_wait:0.000ms`; state_breakdown_scope=`this_observation_only`; cross_row_relation_authority=`not_provided_by_state_breakdown`",
			[]string{"merged_observations", "not_derivable"}},
		{"partial", row("partial-row", 4, 0.5, types.TraceMergedStateSplitMemberSumPartial, 3),
			"; row_state_breakdown=`d_state:4.000ms,io_wait:0.500ms`; state_breakdown_scope=`3_of_5_merged_observations`; cross_row_relation_authority=`not_provided_by_state_breakdown`",
			[]string{"this_observation_only", "not_derivable"}},
		{"not_derivable", row("union-row", 0, 0, types.TraceMergedStateSplitNotDerivable, 0),
			"; row_state_breakdown=`not_derivable`; state_breakdown_scope=`merged_value_is_not_a_member_sum`; cross_row_relation_authority=`not_provided_by_state_breakdown`",
			[]string{"this_observation_only", "d_state:0.000ms"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projection := types.TraceCausalProjection{OnChainCauses: []types.TraceCausalProjectionNode{tc.node},
				RankedSeats: []types.TraceCausalProjectionNode{tc.node}}
			got := renderAnswerDocTraceDecisionHandoffSet(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}, runtimeTraceGuidanceView{})
			if !strings.Contains(got, tc.want) {
				t.Fatalf("handoff must carry %q:\n%s", tc.want, got)
			}
			if !strings.Contains(got, "A `row_state_breakdown` describes only that observation's own state accounting") {
				t.Fatalf("the relation teaching rides every request that prints a row_state_breakdown:\n%s", got)
			}
			for _, forbidden := range tc.forbidden {
				if strings.Contains(got, forbidden) {
					t.Fatalf("handoff must not carry %q:\n%s", forbidden, got)
				}
			}
		})
	}
}

// hmc378MergedSplitTrace: the analysed thread app-100 waits in D five times
// inside bindApplication — four waits each with its own blocked_reason
// caller (3, 2, 1 and 0.5 ms) and one 0.8 ms wait with none — beside a 20 ms
// runnable wait that holds rank #1. The engine publishes one D seat per cause
// and the remainder; the projection merges them into one ×5 row of 7.300 ms.
func hmc378MergedSplitTrace() string {
	type event struct {
		ts   float64
		line string
	}
	var events []event
	add := func(ts float64, format string, args ...any) {
		events = append(events, event{ts, fmt.Sprintf(format, args...) + "\n"})
	}
	sw := func(ts float64, prevComm string, prevPID int, prevState, nextComm string, nextPID int) {
		add(ts, " %s-%d (%d) [001] .... %.6f: sched_switch: prev_comm=%s prev_pid=%d prev_prio=120 prev_state=%s ==> next_comm=%s next_pid=%d next_prio=120",
			prevComm, prevPID, prevPID, ts, prevComm, prevPID, prevState, nextComm, nextPID)
	}
	add(9.9999, " app-100 (100) [001] .... 9.999900: tracing_mark_write: B|100|bindApplication")
	sw(10.000, "idle/1", 0, "R", "app", 100)
	sw(10.002, "app", 100, "R", "hog", 500)
	sw(10.022, "hog", 500, "S", "app", 100)
	for _, w := range []struct {
		start, end float64
		caller     string
	}{
		{10.030, 10.033, "alpha_wait+0x10/0x20[sysmgr.elf]"},
		{10.040, 10.042, "beta_wait+0x10/0x20[sysmgr.elf]"},
		{10.050, 10.051, "gamma_wait+0x10/0x20[sysmgr.elf]"},
		{10.060, 10.0605, "delta_wait+0x10/0x20[sysmgr.elf]"},
		{10.070, 10.0708, ""},
	} {
		sw(w.start, "app", 100, "D", "idle/1", 0)
		if w.caller != "" {
			add(w.end, " kworker-400 (400) [000] .... %.6f: sched_blocked_reason: pid=100 iowait=0 caller=%s", w.end, w.caller)
		}
		add(w.end, " kworker-400 (400) [000] .... %.6f: sched_wakeup: comm=app pid=100 prio=120 target_cpu=001", w.end)
		sw(w.end+0.00001, "idle/1", 0, "R", "app", 100)
	}
	sw(10.080, "app", 100, "S", "idle/1", 0)
	add(10.0799, " idle/2-0 (0) [002] .... 10.079900: sched_switch: prev_comm=idle/2 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=worker next_pid=200 next_prio=120")
	add(10.0900, " worker-200 (200) [002] .... 10.090000: sched_wakeup: comm=app pid=100 prio=120 target_cpu=001")
	add(10.0901, " worker-200 (200) [002] .... 10.090100: sched_switch: prev_comm=worker prev_pid=200 prev_prio=120 prev_state=S ==> next_comm=idle/2 next_pid=0 next_prio=120")
	sw(10.09001, "idle/1", 0, "R", "app", 100)
	add(10.0989, " app-100 (100) [001] .... 10.098900: tracing_mark_write: E|100")
	sw(10.099, "app", 100, "S", "idle/1", 0)
	sort.SliceStable(events, func(i, j int) bool { return events[i].ts < events[j].ts })
	var b strings.Builder
	for _, e := range events {
		b.WriteString(e.line)
	}
	return b.String()
}

// Public entry: the explorer's trace_query views on a synthetic capture, the
// finalizer's first request through a capturing adapter, and the side file the
// selection binds to. The merged ×5 D row's breakdown is its members' Σ
// (7.300 ms of D) on every face; at the base it was the seed's 3.000 ms.
func TestHMC378FirstRequestStatesTheMergedRowSplitFromItsMembers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hmc378_merged_split.systrace")
	if err := os.WriteFile(path, []byte(hmc378MergedSplitTrace()), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := hmc377CaptureFinalizerContext(t, hmc377Capture{name: "hmc378_merged_split", tid: 100, start: 10.000, end: 10.100}, path)
	messages, _ := hmc377CaptureFirstRequest(t, ctx)
	var request strings.Builder
	for _, message := range messages {
		request.WriteString(message.Content)
		request.WriteString("\n")
	}
	text := request.String()
	// The merged row's lines: the ×5 occurrence line of the actual-occupancy
	// axis and its rank seat (the one alpha wait of 3.000 ms keeps its own
	// unmerged wakeup-chain row, which is not this row).
	const breakdown = "row_state_breakdown=`d_state:7.300ms,io_wait:0.000ms`; state_breakdown_scope=`this_observation_only`"
	mergedLines := 0
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, "row_state_breakdown=") ||
			!(strings.Contains(line, "occurrences=5;") || strings.Contains(line, "effective_attribution=7.300ms")) {
			continue
		}
		mergedLines++
		if !strings.Contains(line, breakdown) {
			t.Errorf("the merged D row's breakdown must be its members' Σ (%s):\n%s", breakdown, line)
		}
	}
	if mergedLines < 2 {
		t.Fatalf("premise: the merged row's occurrence line and rank seat carry a breakdown, found %d:\n%s", mergedLines, traceSplitLines(text))
	}
	const composition = "等待组成：D 状态（未标记为 IO 等待） 7.300 ms，I/O 等待 0.000 ms；不是可直接消除的承诺"
	if !strings.Contains(text, composition) {
		t.Fatalf("the first request's roster must state the merged row's wait composition %q:\n%s", composition, traceSplitLines(text))
	}
	contract := ctx.Mutable.TraceFindingContract()
	if contract == nil || !contract.RootCauseReportEnabled {
		t.Fatalf("no root-cause roster: %+v", contract)
	}
	in := &types.TraceRootCauseReportV2{SchemaVersion: types.TraceRootCauseReportSchemaVersion}
	for _, c := range tracefinding.SelectableRootCauseCandidates(contract) {
		in.RootCauses = append(in.RootCauses, &types.TraceRootCauseItemV2{CandidateID: c.Decision.CandidateID})
	}
	report, err := tracefinding.BindRootCauseReportSelection(in, contract)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range report.RootCauses {
		evidence := strings.Join(item.Evidence, " ")
		if strings.Contains(evidence, "3.000 ms，I/O 等待") {
			t.Fatalf("the side file still states the seed's split: %s", evidence)
		}
		found = found || strings.Contains(evidence, composition)
	}
	if !found {
		t.Fatalf("the side file must state the merged row's wait composition %q: %+v", composition, report.RootCauses)
	}
}

func traceSplitLines(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "row_state_breakdown") || strings.Contains(line, "等待组成") || strings.Contains(line, "wait composition") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
