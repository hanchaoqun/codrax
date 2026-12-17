package tracequery

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameJointAnalysisKeepsWaitAndRendererWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "handoff.ftrace")
	const trace = `idle-0 (0) [000] .... 0.999: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
app-7 (7) [000] .... 1.000: tracing_mark_write: B|7|Choreographer#doFrame 9
app-7 (7) [000] .... 1.002: tracing_mark_write: B|7|postAndWait
idle-0 (0) [001] .... 1.0025: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=render next_pid=17 next_prio=120
render-17 (7) [001] .... 1.003: tracing_mark_write: B|7|DrawFrames 9
app-7 (7) [000] .... 1.004: sched_switch: prev_comm=app prev_pid=7 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
render-17 (7) [001] .... 1.005: tracing_mark_write: B|7|shader_compile
render-17 (7) [001] .... 1.006: tracing_mark_write: E|7
render-17 (7) [001] .... 1.007: sched_wakeup: comm=app pid=7 prio=120 target_cpu=000
idle-0 (0) [000] .... 1.008: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
app-7 (7) [000] .... 1.009: tracing_mark_write: E|7
app-7 (7) [000] .... 1.010: tracing_mark_write: E|7
render-17 (7) [001] .... 1.012: tracing_mark_write: E|7
render-17 (7) [001] .... 1.013: sched_switch: prev_comm=render prev_pid=17 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
`
	if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	q := Query{View: "frame_root_cause_bundle", PID: 7, TimeStart: 1, TimeEnd: 1.010, TimeStartSet: true, TimeEndSet: true}
	result := Run(idx, q)
	frame := MeasureFrameJointAnalysis(idx, q, result, nil)
	if frame == nil || len(frame.Handoffs) != 1 || frame.RenderTask.EndTs != 1.012 || frame.RenderTID != 17 {
		t.Fatalf("same-frame handoff or full renderer range missing: %+v", frame)
	}
	if frame.DelegatedSleepNS != 3_000_000 || frame.MainStatesNS["s_sleep"] != 3_000_000 ||
		frame.MainStatesNS["runnable"] != 1_000_000 || frame.RenderStatesNS["running"] != 9_000_000 ||
		frame.EffectiveStatesNS["s_sleep"] != 0 {
		t.Fatalf("incorrect accounting: %+v", frame)
	}
	wrong := uint64(10)
	if MeasureFrameJointAnalysis(idx, q, result, &wrong) != nil {
		t.Fatal("a different VSync acquired this frame's measurements")
	}
	q.View = "window_stats"
	q.TimeEnd = 1.008
	identity := uint64(9)
	windowResult := Run(idx, q)
	frame = MeasureFrameJointAnalysis(idx, q, windowResult, &identity)
	if frame == nil || len(frame.Handoffs) != 1 || frame.Frame.EndNS != 1_010_000_000 || frame.RenderTask.EndTs != 1.012 ||
		frame.Handoffs[0].Overlap.EndTs != q.TimeEnd || frame.RenderStatesNS["running"] != 9_000_000 || frame.DelegatedSleepNS != 3_000_000 {
		t.Fatalf("the selected window should clip only the main account and handoff: %+v", frame)
	}
	if MeasureFrameJointAnalysis(idx, q, windowResult, nil) != nil {
		t.Fatal("without an explicit ID, a callback outside the selected window must not elect a frame")
	}
}

func TestFrameJointSleepIntersectsAndUnionsOnlySleep(t *testing.T) {
	intervals := []Interval{
		{State: StateSSleep, StartTs: 1, EndTs: 2},
		{State: StateRunnable, StartTs: 2, EndTs: 3},
		{State: StateIOWait, StartTs: 3, EndTs: 4},
	}
	handoffs := []types.TraceFrameWaitHandoff{
		{Overlap: types.ObservationSpan{StartTs: 1.25, EndTs: 1.75}},
		{Overlap: types.ObservationSpan{StartTs: 1.5, EndTs: 4}},
	}
	ranges, ns := frameDelegatedSleep(intervals, handoffs)
	if len(ranges) != 1 || ranges[0].StartTs != 1.25 || ranges[0].EndTs != 2 || ns != 750_000_000 {
		t.Fatalf("delegated sleep = %+v, %d ns", ranges, ns)
	}
}
