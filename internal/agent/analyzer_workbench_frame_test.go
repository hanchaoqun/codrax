package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchFrameInvestigationPlanAtAnalyzerEntryAndEvidenceNode(t *testing.T) {
	value, zero := int64(2_000_000), int64(0)
	side := types.WorkbenchFrameSide{
		Frame:  &types.TraceFrameAnchor{ID: 41, TID: 70, StartNS: 10_000_000, EndNS: 12_000_000},
		Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1_000_000, EndNS: 12_000_000}, Coverage: "complete"},
		Metrics: map[string]types.WorkbenchFrameMetric{
			"main.io":                     {ValueNS: &value, Coverage: "complete", Caliber: "workbench_main_scheduler", EvidenceRef: "target/io-total"},
			"function.classes":            {ValueNS: &value, Coverage: "complete", Caliber: "exclusive_running"},
			"cpu_supply.limit_saved_ns":   {ValueNS: &zero, Coverage: "complete", Caliber: "workbench_frame_supply"},
			"cpu_supply.compute_saved_ns": {ValueNS: &value, Coverage: "partial", Caliber: "workbench_frame_supply"},
		},
		Facts: map[string]json.RawMessage{"codrax_functions": json.RawMessage(`{"classes":{"calls":[{"instance_detail":"private-instance-list"}]}}`)},
	}
	frame := &types.WorkbenchFrameResult{Target: side, Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}}}
	frame.Candidates = []types.WorkbenchFrameCandidate{{Mechanism: "io_blocking", Admission: "admitted", MechanismProven: true, CriticalPath: true,
		EvidenceRef: "target/io-wait", ResourceID: "request-73", StartEvidenceRef: "target/issue", EndEvidenceRef: "target/complete"}}
	request := "Explain the jank in the selected frame"
	run := func(t *testing.T, selection *types.NativeFrameSelection, want, absent []string) {
		t.Helper()
		mutable := types.NewMutableState(request)
		mutable.SetPreparedNativeFrameSelection(selection)
		mutable.SetRequestModel(types.RequestModel{RawRequest: request, Intent: types.IntentRootCause, Scenario: types.ScenarioRootCause, Complexity: types.ComplexityModerate, NativeFrameSelection: selection})
		ctx := &types.AgentContext{Objective: request, Stage: types.StageAnalyze, Mutable: mutable}
		instruction := (&analyzerEvaluator{}).BuildInitialInstruction(ctx, nil)
		ir, err := buildAnalysisIR(ctx)
		if err != nil {
			t.Fatal(err)
		}
		surfaces := []string{instruction}
		for _, node := range ir.TaskGraph.Nodes {
			if node.Type == types.NodeEvidence {
				surfaces = append(surfaces, node.Objective)
			}
		}
		if len(surfaces) < 2 {
			t.Fatal("missing investigation node")
		}
		for _, s := range surfaces {
			for _, key := range want {
				if !strings.Contains(s, key) {
					t.Errorf("missing %q in %s", key, s)
				}
			}
			for _, key := range absent {
				if strings.Contains(s, key) {
					t.Errorf("unexpected %q in %s", key, s)
				}
			}
		}
	}
	t.Run("single", func(t *testing.T) {
		run(t, &types.NativeFrameSelection{Workbench: frame},
			[]string{"target frame 41 TID 70", "main.io=2000000 ns", "target/io-total", "target/io-wait", "resource=request-73 endpoints=[target/issue, target/complete]", "linked to critical path=true", "limit_saved_ns=0 ns", "Business work:", "I/O ownership:"},
			[]string{"private-instance-list", "compute_saved_ns=", "CPU supply:", "baseline frame"})
	})
	t.Run("paired", func(t *testing.T) {
		pair := *frame
		pair.Baseline = &types.WorkbenchFrameSide{
			Frame:      &types.TraceFrameAnchor{ID: 52, TID: 81, StartNS: 80_000_000, EndNS: 82_000_000},
			Window:     &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 76_000_000, EndNS: 82_000_000}, Coverage: "complete"},
			Metrics:    map[string]types.WorkbenchFrameMetric{"cpu_supply.compute_saved_ns": {ValueNS: &value, Coverage: "complete"}},
			Candidates: []types.WorkbenchFrameCandidate{{Mechanism: "buffer_wait", EvidenceRef: "baseline/wait", ResourceID: "baseline-fence"}},
		}
		pair.Selection.Baseline = &types.WorkbenchFrameIdentity{Verified: true}
		pair.Selection.Grade, pair.Comparison = "reference_only", "descriptive"
		pair.Missing = map[string]string{"baseline.main.io": "missing"}
		run(t, &types.NativeFrameSelection{Workbench: &pair},
			[]string{"target frame 41 TID 70", "baseline frame 52 TID 81", "baseline/wait resource=baseline-fence", "descriptive (reference_only)", "baseline.main.io", "Aligned closed callbacks", "Rank observed same-stage excess"}, nil)
		pair.Selection.Baseline.Verified = false
		run(t, &types.NativeFrameSelection{Workbench: &pair}, []string{"baseline: frame identity unresolved"}, []string{"baseline frame 52", "baseline-fence", "CPU supply:"})
	})
	t.Run("ordinary", func(t *testing.T) {
		run(t, nil, nil, []string{"Accepted:", "I/O ownership:", "CPU supply:", "Business work:"})
	})
}
