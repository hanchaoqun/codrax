package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/analysis/tracefinding"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchClosedFrameWorkSelector(t *testing.T) {
	const trace = `idle-0 (0) [000] .... 1.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
app-7 (7) [000] .... 1.002000: tracing_mark_write: B|7|Choreographer#doFrame 9
app-7 (7) [000] .... 1.003000: tracing_mark_write: B|7|measure
app-7 (7) [000] .... 1.025000: tracing_mark_write: E|7
app-7 (7) [000] .... 1.026000: tracing_mark_write: E|7
app-7 (7) [000] .... 1.027000: sched_switch: prev_comm=app prev_pid=7 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
`
	for _, tc := range []struct {
		name, platform string
		want           bool
	}{
		{"android", "aosp", true}, {"guest", "guest", true}, {"harmony", "harmony", true},
		{"before callback", "aosp", false}, {"wrong thread", "aosp", false}, {"short CPU", "aosp", false},
		{"unsupported domain", "donghu", false}, {"no causal question", "aosp", false},
		{"saved only", "aosp", false}, {"missing CPU", "aosp", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := trace
			switch tc.name {
			case "harmony":
				raw = strings.Replace(raw, "Choreographer#doFrame 9", "H:ReceiveVsync name:WM_app vsyncId:9", 1)
			case "before callback":
				raw = strings.Replace(raw, "app-7 (7) [000] .... 1.002000:", "app-7 (7) [000] .... 1.000100: tracing_mark_write: B|7|measure\napp-7 (7) [000] .... 1.001000: tracing_mark_write: E|7\napp-7 (7) [000] .... 1.002000:", 1)
			case "wrong thread":
				raw = strings.NewReplacer("app-7 (7) [000] .... 1.003", "other-8 (8) [000] .... 1.003", "app-7 (7) [000] .... 1.025", "other-8 (8) [000] .... 1.025").Replace(raw)
			case "short CPU":
				raw = strings.Replace(raw, "1.025000", "1.007000", 1)
			case "missing CPU":
				raw = raw[:strings.LastIndex(raw, "app-7")]
			case "saved only":
				raw = strings.Replace(raw, "|measure", "|draw", 1)
			}
			path := filepath.Join(t.TempDir(), "target.ftrace")
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			bounds := types.WorkbenchFrameRange{StartNS: 1e9, EndNS: 1027e6}
			req := types.WorkbenchFrameRequest{Schema: types.WorkbenchFrameSchema, InvestigationID: "native-single", JankFramePeriodMS: 16.6,
				RequiredMetrics: []string{"main.running", "function.measure"},
				Target: types.WorkbenchFrameSide{SourceID: "A", SourceVersion: "v1", Platform: tc.platform, Path: path, Search: bounds, Coverage: bounds,
					Frame:  &types.TraceFrameAnchor{ID: 9, TID: 7, StartNS: 1002e6, EndNS: 1026e6},
					Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: bounds, Rule: "previous_do_frame_end_to_do_frame_end", Coverage: "complete"},
					Facts:  map[string]json.RawMessage{"function_candidates": json.RawMessage(`[{"function":"measure","exclusive_running_ns":999999999,"evidence_ref":"saved"}]`)}}}
			if err := tool.ValidateWorkbenchFrameRequest(req); err != nil {
				t.Fatal(err)
			}
			selected, err := tool.PrepareWorkbenchFrame(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			verifyWorkbenchSelector(t, selected, tc.name != "no causal question", tc.want)
			if tc.want {
				verifyParallelFrameWork(t, selected.Workbench)
			}
		})
	}
}

func verifyParallelFrameWork(t *testing.T, frame *types.WorkbenchFrameResult) {
	t.Helper()
	ledger := types.ObservationLedger{Records: []types.ObservationRecord{{ID: "wide-query"}}}
	query := types.TraceCausalProjection{
		ArtifactPath: frame.Target.Path, WindowStartTs: 1, WindowEndTs: 1.027,
		RankedSeats: []types.TraceCausalProjectionNode{{
			EvidenceID: "wide-query", Rank: 1, TypeToken: "scheduler_latency", Subject: "app-7",
			ImpactMS: .5, ChainRelevance: "on_chain", StartTs: 1, EndTs: 1.0005,
		}},
	}
	compile := func(unproven bool, boards ...types.TraceCausalProjection) *types.TraceFindingContract {
		t.Helper()
		authority := tracefinding.SeatFrameCausalityAuthority{Applicable: true, Index: tracefinding.SeatFrameCausalityIndex{"wide-query": unproven}}
		contract, err := tracefinding.CompileCandidateContract(ledger, types.TraceCausalProjectionSet{Projections: boards}, authority)
		if err != nil {
			t.Fatal(err)
		}
		return contract
	}
	if _, ok := supplementalFrameWork(frame, compile(false, query)); !ok {
		t.Fatal("a proven delay before the callback blocked independent work")
	}
	original := compile(true, query)
	board, ok := supplementalFrameWork(frame, original)
	if !ok {
		t.Fatal("unproven query blocked independent callback work")
	}
	merged := compile(true, query, board)
	choices := tracefinding.SelectableRootCauseCandidates(merged)
	if len(choices) != 2 {
		t.Fatalf("missing parallel candidates: %+v", choices)
	}
	schedulerID := original.Candidates[0].Decision.CandidateID
	workID := choices[0].Decision.CandidateID
	if workID == schedulerID {
		workID = choices[1].Decision.CandidateID
	}
	merged.RootCauseReportEnabled = true
	for _, ids := range [][2]string{{workID, schedulerID}, {schedulerID, workID}} {
		report, err := tracefinding.BindRootCauseReportSelection(&types.TraceRootCauseReportV2{
			SchemaVersion: types.TraceRootCauseReportSchemaVersion,
			RootCauses:    []*types.TraceRootCauseItemV2{{CandidateID: ids[0]}, {CandidateID: ids[1]}},
		}, merged)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.RootCauses) != len(ids) {
			t.Fatalf("lost one of the selections: %+v", report)
		}
		for i, root := range report.RootCauses {
			if root.Rank != i+1 {
				t.Fatalf("selector order changed: %+v", root)
			}
			if ids[i] == schedulerID {
				if root.CausalQualifier != types.TraceCausalQualifierFrameUnproven || root.Category != types.TraceRootCauseCPUSchedulingDelay {
					t.Fatalf("upgraded query: %+v", root)
				}
			} else if root.CausalQualifier != types.TraceCausalQualifierProven || root.PhaseName != "measure" {
				t.Fatalf("lost callback evidence: %+v", root)
			}
		}
	}
	board.RankedSeats[0].EvidenceID = "wide-query"
	if _, ok := supplementalFrameWork(frame, compile(true, board)); ok {
		t.Fatal("duplicated an identical measured function under another observation ID")
	}
	paired := *frame
	paired.Comparison = "paired"
	if _, ok := supplementalFrameWork(&paired, original); ok {
		t.Fatal("supplemented a paired request")
	}
	// Keep the same typed principal board and change just the query seat.
	seat := &board.RankedSeats[0]
	seat.TypeToken, seat.SpanName = "scheduler_latency", ""
	seat.StartTs, seat.EndTs = 1.003, 1.0035
	bound := compile(false, board)
	if _, ok := supplementalFrameWork(frame, bound); ok {
		t.Fatal("supplemented a proven, in-frame, requested-thread cause")
	}
	facts := bound.Candidates[0].Decision.EvidenceFacts
	facts.SubjectScope.Binding = types.TraceRankRequestUnbound
	if _, ok := supplementalFrameWork(frame, bound); !ok {
		t.Fatal("an unbound query blocked callback work")
	}
	facts.SubjectScope.Binding = types.TraceRankRequestedThreadID
	facts.WindowScope.Role = types.TraceQueryWindowScopeElectedQueryWindow
	if _, ok := supplementalFrameWork(frame, bound); !ok {
		t.Fatal("an elected window blocked callback work")
	}
	facts.WindowScope.Role = types.TraceQueryWindowScopeRequestedPrincipal
	facts.SeatStartTs, facts.SeatEndTs = 1, 1.0005
	if _, ok := supplementalFrameWork(frame, bound); !ok {
		t.Fatal("a pre-callback event in the principal window blocked callback work")
	}
}

func verifyWorkbenchSelector(t *testing.T, selected *types.NativeFrameSelection, causal, want bool) {
	t.Helper()
	ctx := traceRootCauseTestContext("Diagnose a single frame")
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: causal}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = selected
	if err := prepareTraceFindingContract(ctx); err != nil {
		t.Fatal(err)
	}
	contract := ctx.Mutable.TraceFindingContract()
	if contract == nil || contract.RootCauseReportEnabled != want {
		t.Fatalf("selector=%v want=%v missing=%v measured=%v", contract, want, selected.Workbench.Missing, selected.Workbench.Target.MeasuredFrameWork)
	}
	if !want {
		return
	}
	if ctx.Mutable.TraceRootCauseReport() != nil {
		t.Fatal("workbench populated a cause without selection")
	}
	choices := tracefinding.SelectableRootCauseCandidates(contract)
	if len(choices) != 1 || !strings.Contains(renderTraceFindingContract(ctx), choices[0].Decision.CandidateID) {
		t.Fatalf("selector missing: %+v", choices)
	}
	pick := &types.TraceRootCauseItemV2{CandidateID: "invented"}
	input := &types.TraceRootCauseReportV2{SchemaVersion: types.TraceRootCauseReportSchemaVersion, RootCauses: []*types.TraceRootCauseItemV2{pick}}
	if _, err := tracefinding.BindRootCauseReportSelection(input, contract); err == nil {
		t.Fatal("accepted invented selector")
	}
	pick.CandidateID = choices[0].Decision.CandidateID
	report, err := tracefinding.BindRootCauseReportSelection(input, contract)
	if err != nil {
		t.Fatal(err)
	}
	root := report.RootCauses[0]
	metric := selected.Workbench.Target.Metrics["function.measure"]
	if root.Rank != 1 || root.Category != types.TraceRootCausePhaseHighLoad || root.PhaseName != "measure" || root.CausalQualifier != types.TraceCausalQualifierProven ||
		root.SubjectScope == nil || root.SubjectScope.Binding != types.TraceRankRequestedThreadID || root.SubjectScope.Target.TID != selected.Workbench.Target.Frame.TID ||
		root.WindowScope == nil || root.WindowScope.Role != types.TraceQueryWindowScopeRequestedPrincipal || root.WindowScope.QueryWindowStartTs != float64(selected.Workbench.Target.Window.StartNS)/1e9 ||
		root.WindowScope.QueryWindowEndTs != float64(selected.Workbench.Target.Window.EndNS)/1e9 || len(root.Evidence) == 0 ||
		root.ImpactSeconds == nil || int64(*root.ImpactSeconds*1e9+.5) != *metric.ValueNS || *metric.ValueNS == 999999999 {
		t.Fatalf("incorrect binding: %+v,%+v", root, metric)
	}
}
