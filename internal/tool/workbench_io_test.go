package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchIOIntervalsReconcileWithoutReplacingAcceptedTotal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "io.ftrace")
	const raw = `idle-0 (0) [000] .... 1.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
app-7 (7) [000] .... 1.001000: sched_switch: prev_comm=app prev_pid=7 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
udk-irq-2-45 (45) [001] .... 1.004000: sched_waking: comm=app pid=7 prio=120 target_cpu=0
udk-irq-2-45 (45) [001] .... 1.005000: sched_wakeup: comm=app pid=7 prio=120 target_cpu=0
idle-0 (0) [000] .... 1.006000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
app-7 (7) [000] .... 1.007000: sched_switch: prev_comm=app prev_pid=7 prev_prio=120 prev_state=D ==> next_comm=idle next_pid=0 next_prio=120
worker-9 (9) [001] .... 1.007100: sched_blocked_reason: pid=7 iowait=1 caller=sync_test_read+0x2/0x6
worker-9 (9) [001] .... 1.010000: sched_waking: comm=app pid=7 prio=120 target_cpu=0
`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	outer := types.WorkbenchFrameRange{StartNS: 1e9, EndNS: 1_010_000_000}
	window := types.WorkbenchFrameRange{StartNS: 1_002_000_000, EndNS: 1_009_000_000}
	accepted := int64(4_002_000)
	target := types.WorkbenchFrameSide{Path: path, Frame: &types.TraceFrameAnchor{ID: 12, TID: 7, StartNS: 1_008_000_000, EndNS: window.EndNS}, Search: outer, Coverage: outer, Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: window, Coverage: "complete"},
		Metrics: map[string]types.WorkbenchFrameMetric{"main.io": {ValueNS: &accepted, Coverage: "complete", Caliber: "workbench_main_scheduler", EvidenceRef: "provided-total"}}}
	baseline := target
	baseline.Metrics = nil
	req := types.WorkbenchFrameRequest{Target: target, Baseline: &baseline, RequiredMetrics: []string{"main.io"}}
	receipt := types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{Verified: true}}
	if err := completeWorkbenchFrameGaps(t.Context(), &req, receipt, [2]workbenchFrameWindows{}); err != nil {
		t.Fatal(err)
	}
	for _, side := range []*types.WorkbenchFrameSide{&req.Target, req.Baseline} {
		d := side.IOIntervalBreakdown()
		if d == nil || d.Coverage != "complete" || d.TotalNS != 4e6 || d.TID != 7 || d.IRQSleepNS != 2e6 || d.MarkedDNS != 2e6 || len(d.Intervals) != 2 || d.WorkbenchFrameRange != window {
			t.Fatalf("detail=%+v, raw=%s", d, side.Facts[types.WorkbenchIOWaitBreakdownFact])
		}
		s, disk := d.Intervals[0], d.Intervals[1]
		if s.Kind != types.WorkbenchIOIRQSleep || s.StartLine != 2 || s.EndLine != 3 || s.Waker != "udk-irq-2" || s.WakerTID != 45 || s.StartNS != window.StartNS || s.EpisodeStartNS != 1_001_000_000 {
			t.Fatalf("S: %+v", s)
		}
		if disk.Kind != types.WorkbenchIOMarkedD || disk.BlockedReasonLine != 7 || disk.StartLine != 6 || disk.EndLine != 8 || disk.EndNS != window.EndNS || disk.EpisodeEndNS != 1_010_000_000 || disk.Caller != "sync_test_read+0x2/0x6" {
			t.Fatalf("D: %+v", disk)
		}
	}
	if got := req.Target.Metrics["main.io"]; *got.ValueNS != accepted || got.EvidenceRef != "provided-total" {
		t.Fatalf("accepted total replaced: %+v", got)
	}
	if got := req.Baseline.Metrics["main.io"]; got.ValueNS == nil || *got.ValueNS != 4e6 {
		t.Fatalf("missing baseline total: %+v", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := completeWorkbenchFrameGaps(t.Context(), &req, receipt, [2]workbenchFrameWindows{}); err != nil {
		t.Fatal(err)
	}
	if d := req.Target.IOIntervalBreakdown(); d == nil || d.Coverage != "complete" {
		t.Fatal("complete prior roster wasn't reused")
	}
}

func TestWorkbenchIORecordedSelectedWindows(t *testing.T) {
	p := os.Getenv("CODRAX_TEST_WORKBENCH_4179")
	if p == "" {
		t.Skip("recorded 4179 and 4201 traces")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var req types.WorkbenchFrameRequest
	if err := json.Unmarshal(data, &req); err != nil {
		t.Fatal(err)
	}
	result, err := PrepareWorkbenchFrame(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*types.WorkbenchFrameSide{&result.Workbench.Target, result.Workbench.Baseline} {
		d := s.IOIntervalBreakdown()
		if d == nil || d.Coverage != "complete" || len(d.Intervals) == 0 {
			t.Fatalf("frame %v detail=%+v", s.Frame, d)
		}
		value := s.Metrics["main.io"].ValueNS
		if value == nil || max(*value-d.TotalNS, d.TotalNS-*value) > max(200_000, *value/100) {
			t.Fatalf("frame %v accepted %v detail=%+v", s.Frame, value, d)
		}
		t.Logf("frame %d, IRQ S %d ns, marked D %d ns, total %d ns; %d intervals", s.Frame.ID, d.IRQSleepNS, d.MarkedDNS, d.TotalNS, len(d.Intervals))
	}
}

func TestWorkbenchIOAcceptedZeroNeedsNoTrace(t *testing.T) {
	var zero int64
	scope := types.WorkbenchFrameRange{StartNS: 100, EndNS: 500}
	side := types.WorkbenchFrameSide{SourceID: "A", SourceVersion: "v1", Path: filepath.Join(t.TempDir(), "absent.ftrace"),
		Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: scope, Coverage: "complete"}, Frame: &types.TraceFrameAnchor{ID: 57, TID: 70},
		Metrics: map[string]types.WorkbenchFrameMetric{"main.io": {ValueNS: &zero, Caliber: "workbench_main_scheduler", Coverage: "complete", EvidenceRef: "ref/zero"}}}
	other := side
	other.SourceID = "B"
	other.Metrics = map[string]types.WorkbenchFrameMetric{"main.io": {ValueNS: &zero, Caliber: "workbench_main_scheduler", Coverage: "partial"}}
	req := types.WorkbenchFrameRequest{Target: side, Baseline: &other}
	receipt := types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{Verified: true}}
	if err := completeWorkbenchFrameGaps(t.Context(), &req, receipt, [2]workbenchFrameWindows{}); err != nil {
		t.Fatal(err)
	}
	d := req.Target.IOIntervalBreakdown()
	if d == nil || d.TID != 70 || d.SourceID != "A" || d.SourceVersion != "v1" || d.WorkbenchFrameRange != scope || d.Coverage != "complete" ||
		d.Basis != "accepted_zero_total" || d.EvidenceRef != "ref/zero" || d.IRQSleepNS+d.MarkedDNS != 0 || len(d.Intervals) != 0 {
		t.Fatalf("accepted zero lacks an empty source-bound roster: %+v", d)
	}
	if got := req.Baseline.IOIntervalBreakdown(); got != nil {
		t.Fatalf("partial zero was admitted: %+v", got)
	}
	other.Facts = map[string]json.RawMessage{types.WorkbenchIOWaitBreakdownFact: req.Target.Facts[types.WorkbenchIOWaitBreakdownFact]}
	other.BindIOIntervalBreakdown()
	if other.IOIntervalBreakdown() != nil {
		t.Fatal("inherited an unrelated source's roster")
	}
}
