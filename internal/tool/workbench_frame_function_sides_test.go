package tool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchCandidateFunctionSideMeasurements(t *testing.T) {
	side := func(name string, second, tid int) types.WorkbenchFrameSide {
		path := filepath.Join(t.TempDir(), name+".ftrace")
		scale := int64(second) * 1_000_000_000
		w := types.WorkbenchFrameRange{StartNS: scale + 1_000_000, EndNS: scale + 9_000_000}
		trace := fmt.Sprintf(`idle-0 (0) [000] .... %[1]d.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=%[2]d next_prio=120
app-%[2]d (%[2]d) [000] .... %[1]d.001000: tracing_mark_write: B|%[2]d|Lcom/shop/%[3]s;
app-%[2]d (%[2]d) [000] .... %[1]d.003000: tracing_mark_write: E|%[2]d
app-%[2]d (%[2]d) [000] .... %[1]d.004000: tracing_mark_write: B|%[2]d|Choreographer#doFrame 9
app-%[2]d (%[2]d) [000] .... %[1]d.005000: tracing_mark_write: B|%[2]d|%[3]s_work
app-%[2]d (%[2]d) [000] .... %[1]d.006000: tracing_mark_write: E|%[2]d
app-%[2]d (%[2]d) [000] .... %[1]d.009000: tracing_mark_write: E|%[2]d
app-%[2]d (%[2]d) [000] .... %[1]d.011000: sched_switch: prev_comm=app prev_pid=%[2]d prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
`, second, tid, name)
		if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
			t.Fatal(err)
		}
		return types.WorkbenchFrameSide{Path: path, Platform: "aosp", Search: w, Coverage: w, Frame: &types.TraceFrameAnchor{ID: 9, TID: tid, StartNS: scale + 4_000_000, EndNS: w.EndNS},
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: w, Coverage: "complete", Rule: "wide"}}
	}
	target, baseline := side("target", 1, 7), side("baseline", 2, 17)
	target.Facts = map[string]json.RawMessage{
		"function_candidates": json.RawMessage(`[{"function":"lcom","evidence_ref":"target#class"},{"function":"target_work","evidence_ref":"target#work"}]`),
		"codrax_functions":    json.RawMessage(`{"another":{"existing_note":"preserve"}}`),
	}
	approved := int64(2_002_000)
	target.Metrics = map[string]types.WorkbenchFrameMetric{"function.lcom": {Producer: "workbench", ValueNS: &approved, Coverage: "complete", Caliber: "exclusive_running", EvidenceRef: "accepted"}}
	req := types.WorkbenchFrameRequest{Target: target, Baseline: &baseline}
	receipt := types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true, Frame: target.Frame}, Baseline: &types.WorkbenchFrameIdentity{Verified: true, Frame: baseline.Frame}, Grade: "reference_only"}
	if err := completeWorkbenchFrameGaps(t.Context(), &req, receipt, [2]workbenchFrameWindows{}); err != nil {
		t.Fatal(err)
	}
	f := analyzeWorkbenchFrame(req, receipt)
	for i, s := range []*types.WorkbenchFrameSide{&f.Target, f.Baseline} {
		var details map[string]tracequery.WorkbenchFunctionMeasure
		if err := json.Unmarshal(s.Facts["codrax_functions"], &details); err != nil {
			t.Fatal(err)
		}
		d := details["lcom"].Breakdown
		if d == nil || d.CallCount != 1 || d.BeforeFrame != 1 || d.TopSymbols[0].Name != ([]string{"Lcom/shop/target;", "Lcom/shop/baseline;"})[i] ||
			d.TopSymbols[0].ExampleTID != s.Frame.TID || d.TopSymbols[0].ExclusiveRunningNS != 2_000_000 {
			t.Fatalf("side %d breakdown %+v", i, d)
		}
		if i == 0 {
			if _, ok := details["another"]; !ok {
				t.Fatal("other saved group lost")
			}
		}
	}
	metric := f.Target.Metrics["function.lcom"]
	if metric.Producer != "workbench" || metric.EvidenceRef != "accepted" || *metric.ValueNS != approved || f.Deltas["function.lcom"].BaselineStatus != "measured" || f.Deltas["function.lcom"].DeltaNS != 2_000 {
		t.Fatalf("accepted total or measured difference changed: %+v %+v", metric, f.Deltas)
	}
	delta := f.Deltas["function.target_work"]
	if delta.BaselineStatus != "assumed_zero" || delta.BaselineReason != "function_not_observed" ||
		delta.BaselineNS != 0 || delta.DeltaNS != 1_000_000 || delta.Caliber != "exclusive_running" ||
		f.Missing["baseline.function.target_work"] != delta.BaselineReason || f.Baseline.Metrics["function.target_work"].ValueNS != nil {
		t.Fatalf("function difference lost its assumed baseline or reason: %+v missing=%+v", delta, f.Missing)
	}
}
