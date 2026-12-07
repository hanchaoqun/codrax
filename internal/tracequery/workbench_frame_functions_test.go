package tracequery

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchFunctionIndexDoesNotReplaceGeneralWindow(t *testing.T) {
	trace := `app-7 (7) [000] .... 1.000000: tracing_mark_write: B|7|Choreographer#doFrame 9
other-27 (27) [001] .... 1.001000: tracing_mark_write: B|27|unrelated
rt-8 (7) [001] .... 1.002000: tracing_mark_write: B|7|DrawFrames 9
other-27 (27) [001] .... 1.003000: tracing_mark_write: E|27
rt-8 (7) [001] .... 1.004000: tracing_mark_write: E|7
app-7 (7) [000] .... 1.005000: tracing_mark_write: E|7
`
	path := filepath.Join(t.TempDir(), "scope.ftrace")
	if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
		t.Fatal(err)
	}
	opts := BuildOptions{TimeStart: 1, TimeEnd: 1.005, TimeStartSet: true, TimeEndSet: true,
		AllowWindowedParse: true, ScopePID: 7}
	scoped := opts
	scoped.WorkbenchFunctions = &WorkbenchFunctionScope{MainTID: 7, RenderTID: 8, ProcessID: 7, FrameID: 9}
	if scoped.cacheKey() == opts.cacheKey() {
		t.Fatal("private window shares an index key with a public query")
	}
	request := UseIndexLimitMemo(WithIndexLimitMemo(t.Context()))
	frame := UseFrameWindowIndex(request, "frame_root_cause_bundle")
	timeline := UseFrameWindowIndex(request, "thread_timeline")
	idx, err := BuildIndexWithOptions(frame, path, scoped)
	if err != nil || len(idx.Events) != 4 {
		t.Fatalf("participant window: index=%v err=%v", idx, err)
	}
	idx, err = BuildIndexWithOptions(timeline, path, opts)
	if err != nil || len(idx.Events) != 6 {
		t.Fatalf("regular window: index=%v err=%v", idx, err)
	}
	regularFirst := filepath.Join(t.TempDir(), "regular-first.ftrace")
	if err := os.WriteFile(regularFirst, []byte(trace), 0600); err != nil {
		t.Fatal(err)
	}
	if idx, err := BuildIndexWithOptions(frame, regularFirst, opts); err != nil || len(idx.Events) != 6 {
		t.Fatalf("regular producer: index=%v err=%v", idx, err)
	}
	if idx, err := BuildIndexWithOptions(timeline, regularFirst, scoped); err != nil || len(idx.Events) != 4 {
		t.Fatalf("participant consumer: index=%v err=%v", idx, err)
	}
	withoutWindow := BuildOptions{AllowWindowedParse: true, WorkbenchFunctions: scoped.WorkbenchFunctions}
	if idx, err := BuildIndexWithOptions(request, path, withoutWindow); err != nil || len(idx.Events) != 6 {
		t.Fatalf("full build with no participant window: index=%v err=%v", idx, err)
	}
	if idx, err := BuildIndexWithOptions(request, path, BuildOptions{}); err != nil || len(idx.Events) != 6 {
		t.Fatalf("full index after a participant request: index=%v err=%v", idx, err)
	}
	ambiguous := filepath.Join(t.TempDir(), "ambiguous.ftrace")
	if err := os.WriteFile(ambiguous, []byte(strings.Replace(trace, "other-27 (27) [001] .... 1.001000: tracing_mark_write: B|27|unrelated",
		"other-27 (7) [001] .... 1.001000: tracing_mark_write: B|7|DrawFrames 9", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildIndexWithOptions(t.Context(), ambiguous, scoped); !errors.Is(err, ErrWorkbenchRenderScope) {
		t.Fatalf("unexpected same-frame renderer was hidden: %v", err)
	}
	audited := filepath.Join(t.TempDir(), "physical-rollback.ftrace")
	const prefix = "worker-26 (26) [002] .... 0.998000: sched_switch: prev_comm=worker prev_pid=26 prev_prio=120 prev_state=S ==> next_comm=other next_pid=27 next_prio=120\n" +
		"other-27 (27) [002] .... 0.997000: sched_switch: prev_comm=other prev_pid=27 prev_prio=120 prev_state=S ==> next_comm=worker next_pid=26 next_prio=120\n"
	if err := os.WriteFile(audited, []byte(prefix+trace), 0600); err != nil {
		t.Fatal(err)
	}
	private, err := BuildIndexWithOptions(t.Context(), audited, scoped)
	if err != nil {
		t.Fatal(err)
	}
	public, err := BuildIndexWithOptions(t.Context(), audited, opts)
	if err != nil || len(private.schedulerOrderFailures) == 0 || !slices.Equal(private.schedulerOrderFailures, public.schedulerOrderFailures) {
		t.Fatalf("off-window scheduler audit differs from the generic window: scoped=%+v generic=%+v err=%v", private, public, err)
	}
}

func TestWorkbenchFrameFunctionGroupingAndRender(t *testing.T) {
	for raw, want := range map[string]string{
		"LCOM/foo42": "lcom", "Lx/bar": "lx",
		"container+7: -0xCF 1.8e-3": "container<number>: <number> <number>",
	} {
		if got := workbenchFunctionKey(raw); got != want {
			t.Fatalf("key(%q) = %q, want %q", raw, got, want)
		}
	}
	idx := buildTraceIndex(t, "functions.ftrace", `idle-0 (0) [000] .... 0.999000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
idle-0 (0) [001] .... 0.999000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=RenderThread next_pid=8 next_prio=120
app-7 (7) [000] .... 1.000000: tracing_mark_write: B|7|Choreographer#doFrame 9
app-7 (7) [000] .... 1.001000: tracing_mark_write: B|7|work 17
app-7 (7) [000] .... 1.002000: tracing_mark_write: B|7|child
app-7 (7) [000] .... 1.003000: tracing_mark_write: E|7
RenderThread-8 (7) [001] .... 1.003000: tracing_mark_write: B|7|DrawFrames 9
RenderThread-8 (7) [001] .... 1.004000: tracing_mark_write: B|7|work 31
app-7 (7) [000] .... 1.004100: tracing_mark_write: B|7|RenderProxy::postAndWait
app-7 (7) [000] .... 1.004200: sched_switch: prev_comm=app prev_pid=7 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
RenderThread-8 (7) [001] .... 1.004700: sched_wakeup: comm=app pid=7 prio=120 target_cpu=000
idle-0 (0) [000] .... 1.004800: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
app-7 (7) [000] .... 1.005100: tracing_mark_write: E|7
app-7 (7) [000] .... 1.006000: tracing_mark_write: E|7
app-7 (7) [000] .... 1.007000: tracing_mark_write: E|7
RenderThread-8 (7) [001] .... 1.008000: tracing_mark_write: E|7
RenderThread-8 (7) [001] .... 1.009000: tracing_mark_write: E|7
app-7 (7) [000] .... 1.011000: sched_switch: prev_comm=app prev_pid=7 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
RenderThread-8 (7) [001] .... 1.011000: sched_switch: prev_comm=RenderThread prev_pid=8 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
`)
	scope := types.WorkbenchFrameRange{StartNS: 990_000_000, EndNS: 1_011_000_000}
	side := types.WorkbenchFrameSide{Platform: "aosp", Search: scope, Coverage: scope,
		Frame:  &types.TraceFrameAnchor{ID: 9, TID: 7, StartNS: 1_000_000_000, EndNS: 1_007_000_000},
		Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1_000_000_000, EndNS: 1_007_000_000}}}
	got, err := MeasureWorkbenchFrameFunctions(t.Context(), idx, &side, []string{"work <number>", "not recorded"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := got["work <number>"]
	if m.Reason != "" || m.ExclusiveRunningNS != 7_000_000 || m.InclusiveWallNS != 9_000_000 || len(m.Calls) != 2 ||
		m.Calls[0].TID != 7 || m.Calls[1].TID != 8 || got["not recorded"].Reason != "function_not_observed" {
		t.Fatalf("function group = %+v, missing=%+v", m, got["not recorded"])
	}
	got, err = MeasureWorkbenchFrameFunctions(t.Context(), idx, &side, []string{"work <number>"}, []TimeWindow{{StartTs: 1.0042, EndTs: 1.0047}})
	if err != nil {
		t.Fatal(err)
	}
	m = got["work <number>"]
	if m.Reason != "" || m.ExclusiveRunningNS != 7_000_000 || m.InclusiveWallNS != 8_500_000 || len(m.Calls) != 3 ||
		m.Calls[0].Begin != m.Calls[1].Begin || m.Calls[0].EndNS != 1_004_200_000 || m.Calls[1].StartNS != 1_004_700_000 {
		t.Fatalf("nondelegated call fragments = %+v", m)
	}
	d := m.Breakdown
	if d == nil || d.CallCount != 2 || d.DistinctSymbols != 2 || d.OverlappingFrame != 2 || d.BeforeFrame != 0 || d.AfterFrame != 0 ||
		len(d.TopSymbols) != 2 || d.TopSymbols[0].Name != "work 31" || d.TopSymbols[0].ExampleTID != 8 ||
		d.TopSymbols[0].CallCount != 1 || d.TopSymbols[0].ExclusiveRunningNS != 4_000_000 || d.TopSymbols[1].ExclusiveRunningNS != 3_000_000 ||
		!strings.Contains(d.CompactText(), "work 31 4.000 ms") {
		t.Fatalf("physical marker breakdown after delegation = %+v", d)
	}
	side.Window.StartNS, side.Window.EndNS, side.Window.Rule = 1_005_000_000, 1_009_000_000, types.WorkbenchJankMarkerWindowRule
	side.JankEvent = &types.WorkbenchFrameJankEvent{RenderTID: 8, RenderStartLine: 7, RenderEndLine: 17}
	got, err = MeasureWorkbenchFrameFunctions(t.Context(), idx, &side, []string{"work <number>"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m = got["work <number>"]
	if m.Reason != "" || m.InclusiveWallNS != 4_000_000 || m.ExclusiveRunningNS != 3_900_000 || len(m.Calls) != 2 {
		t.Fatalf("calls began before the marker lookback: %+v", m)
	}
}
