package tool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchFrameWindowChangeRetainsIndependentRootCauses(t *testing.T) {
	original := types.WorkbenchFrameWindow{
		WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1_000_000_000, EndNS: 1_100_000_000},
		Rule:                types.WorkbenchJankMarkerWindowRule, Coverage: "complete",
	}
	side := types.WorkbenchFrameSide{
		Frame: &types.TraceFrameAnchor{ID: 9, TID: 7}, Window: &original,
		Facts: map[string]json.RawMessage{"conclusions": json.RawMessage(`[
			{"root_cause_id":"priority_inversion","root_cause":"优先级反转","status":"supported","rank":1,"impact_duration_ns":20000000,"evidence_ref":"saved#conclusions/0"},
			{"root_cause_id":"network_wait","root_cause":"网络等待","status":"supported","rank":2,"impact_duration_ns":8000000,"evidence_ref":"saved#conclusions/1"},
			{"root_cause_id":"unknown","root_cause":"未确认候选","status":"candidate","rank":3,"impact_duration_ns":7000000,"evidence_ref":"saved#conclusions/2"}
		]`)},
	}
	newWindow := types.WorkbenchFrameWindow{
		WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1_080_000_000, EndNS: 1_100_000_000},
		Rule:                "previous_do_frame_end_to_do_frame_end", Coverage: "complete",
	}
	setWorkbenchMeasuredWindow(&side, &newWindow)
	if side.Facts["conclusions"] != nil || side.Facts["local_causes_by_window"] == nil {
		t.Fatalf("expected original roots to retain their original window, facts=%v", side.Facts)
	}
	frame := &types.WorkbenchFrameResult{Target: side, Selection: types.WorkbenchFrameReceipt{
		Target: types.WorkbenchFrameIdentity{Verified: true},
	}}
	evidence := WorkbenchFrameAnswerEvidence(frame, nil)
	primary, secondary := strings.Index(evidence, "priority_inversion"), strings.Index(evidence, "network_wait")
	if primary < 0 || secondary < primary || !strings.Contains(evidence, "[1.000000000, 1.100000000)") ||
		!strings.Contains(evidence, "saved#conclusions/0") || strings.Contains(evidence, "未确认候选") {
		t.Fatalf("original roots were not projected in their saved order and scope:\n%s", evidence)
	}
	frame.Target.Facts = nil
	frame.Baseline = &side
	frame.Selection.Baseline = &types.WorkbenchFrameIdentity{Verified: true}
	if evidence := WorkbenchFrameAnswerEvidence(frame, nil); !strings.Contains(evidence, "diagnosis for baseline frame 9") {
		t.Fatalf("expected an independent baseline diagnosis:\n%s", evidence)
	}
	frame.Selection.Baseline.Verified = false
	if evidence := WorkbenchFrameAnswerEvidence(frame, nil); strings.Contains(evidence, "priority_inversion") {
		t.Fatalf("an unverified baseline exposed its saved roots:\n%s", evidence)
	}
}

func TestWorkbenchFrameWindowRenderOwner(t *testing.T) {
	for _, owner := range []int{7, 2202} {
		t.Run(fmt.Sprint(owner), func(t *testing.T) {
			trace := fmt.Sprintf("app-7 (7) [000] .... 1.000000: tracing_mark_write: B|%d|Choreographer#doFrame 9\n"+
				"app-7 (7) [000] .... 1.001000: tracing_mark_write: B|%d|postAndWait\n"+
				"RenderThread-8 (7) [001] .... 1.002000: tracing_mark_write: B|%d|DrawFrames 9\n"+
				"app-7 (7) [000] .... 1.003000: tracing_mark_write: E|%d\n"+
				"app-7 (7) [000] .... 1.004000: tracing_mark_write: E|%d\n"+
				"RenderThread-8 (7) [001] .... 1.007000: tracing_mark_write: E|%d\n", owner, owner, owner, owner, owner, owner)
			path := filepath.Join(t.TempDir(), "guest.ftrace")
			if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
				t.Fatal(err)
			}
			cat, err := tracequery.StreamWorkbenchFrameCatalog(t.Context(), path, tracequery.Query{PID: 7}, "aosp")
			if err != nil {
				t.Fatal(err)
			}
			frame, err := tracequery.FrameCatalogTarget(cat, 9)
			if err != nil {
				t.Fatal(err)
			}
			if len(frame.PostAndWait) != 1 || (frame.LinkedRenderEndNS != 0) != (owner == 7) ||
				frame.WorkbenchDraw == nil || frame.WorkbenchDraw.TID != 8 || frame.WorkbenchDraw.EndNS != 1_007_000_000 || frame.WorkbenchDraw.EndLine != 6 {
				t.Fatalf("owner=%d frame=%+v", owner, frame)
			}
		})
	}
}

func TestWorkbenchFrameObservedWindows(t *testing.T) {
	anchor := &types.TraceFrameAnchor{ID: 9, TID: 7, StartNS: 100e6, EndNS: 110e6}
	cat := tracequery.FrameCatalog{
		Frames: []tracequery.FrameCatalogEntry{
			{Vsync: 8, TID: 7, ProcessID: 7, StartLine: 10, StartNS: 45e6, EndNS: 50e6},
			{Vsync: 9, TID: 7, ProcessID: 7, StartLine: 20, StartNS: 100e6, EndNS: 110e6, LinkedRenderEndNS: 113e6,
				WorkbenchDraw: &tracequery.FrameCatalogPoint{TID: 8, StartNS: 108e6, EndNS: 113e6, StartLine: 27, EndLine: 42},
				JankMarkers:   []tracequery.FrameCatalogPoint{{TID: 7, FrameLine: 20, StartLine: 24, Name: "jank_event_sync: start_ts=81000001, end_ts=109000005, jank_frames=3, appid=20", StartNS: 101e6}}},
		},
	}
	r := types.WorkbenchFrameRange{StartNS: 1, EndNS: 120e6}
	side := types.WorkbenchFrameSide{Platform: "aosp", Search: r, Coverage: r}
	w := workbenchObservedWindows(cat, side, anchor)
	if w.jankEvent == nil || w.jankEvent.StartNS != 81000001 || w.jankEvent.EndNS != 109000005 || w.jankEvent.Frames != 3 || w.jankEvent.Line != 24 ||
		w.jankEvent.MarkerNS != 101e6 || w.jankEvent.RenderTID != 8 || w.jankEvent.RenderEndLine != 42 {
		t.Fatalf("missing jank event payload: %+v", w.jankEvent)
	}
	if w.original == nil || w.original.StartNS != 51_200_000 || w.original.EndNS != 113e6 || w.original.Rule != types.WorkbenchJankMarkerWindowRule ||
		w.common == nil || w.common.StartNS != 50e6 || w.common.EndNS != 113e6 {
		t.Fatalf("windows %+v %+v", w.original, w.common)
	}
	draw := cat.Frames[1].WorkbenchDraw
	cat.Frames[1].WorkbenchDraw = nil
	w = workbenchObservedWindows(cat, side, anchor)
	if w.original != nil || w.missing != "same_frame_render_end_unavailable" {
		t.Fatalf("missing render endpoint published an explicit jank window: %+v", w)
	}
	cat.Frames[1].WorkbenchDraw = draw
	cat.Frames[0].JankMarkers, cat.Frames[1].JankMarkers = cat.Frames[1].JankMarkers, nil
	w = workbenchObservedWindows(cat, side, anchor)
	if w.original != w.common || w.jankEvent != nil {
		t.Fatal("used previous frame's jank marker")
	}
	side.Coverage.EndNS = 111e6
	if w = workbenchObservedWindows(cat, side, anchor); w.original != nil || w.common != nil {
		t.Fatal("published window with uncovered render tail")
	}
}

func TestWorkbenchJankWindowReplacesLegacyMeasurements(t *testing.T) {
	const draw = "RenderThread-8 (7) [001] .... 1.020000: tracing_mark_write: B|2205|DrawFrames 9\n" +
		"RenderThread-8 (7) [001] .... 1.023000: tracing_mark_write: E|2205\n"
	for _, tc := range []struct {
		name, draw string
		ok         bool
	}{
		{"render_ends_before_doFrame", draw, true},
		{"missing_end", strings.SplitAfterN(draw, "\n", 2)[0], false},
		{"different_process", strings.ReplaceAll(draw, "(7)", "(19)"), false},
		{"worker_draw", strings.ReplaceAll(draw, "RenderThread-8", "worker-8"), false},
		{"different_frame", strings.Replace(draw, "DrawFrames 9", "DrawFrames 10", 1), false},
		{"sync_wrapper", strings.Replace(draw, "DrawFrames 9", "syncAndDrawFrame 9", 1), false},
		{"two_closed_draws", draw + strings.ReplaceAll(draw, "RenderThread-8", "RenderThread-11"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "trace.ftrace")
			data := "main-7 (7) [000] .... 1.000000: tracing_mark_write: B|2205|Choreographer#doFrame 9\n" +
				tc.draw + "main-7 (7) [000] .... 1.024000: tracing_mark_write: B|2205|jank_event_sync: jank_frames=1, appid=2205\n" +
				"main-7 (7) [000] .... 1.024000: tracing_mark_write: E|2205\n" +
				"main-7 (7) [000] .... 1.030000: tracing_mark_write: E|2205\n"
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			scope := types.WorkbenchFrameRange{StartNS: 900e6, EndNS: 1100e6}
			v := int64(23)
			req := types.WorkbenchFrameRequest{Schema: types.WorkbenchFrameSchema, InvestigationID: "legacy", JankFramePeriodMS: 16,
				Target: types.WorkbenchFrameSide{Path: path, Platform: "guest", SourceID: "s", SourceVersion: "1", Search: scope, Coverage: scope,
					Frame:   &types.TraceFrameAnchor{ID: 9, TID: 7, StartNS: 1000e6, EndNS: 1030e6},
					Window:  &types.WorkbenchFrameWindow{WorkbenchFrameRange: scope, Rule: "severity_fixed_periods_ending_at_do_frame_end", Coverage: "complete"},
					Metrics: map[string]types.WorkbenchFrameMetric{"main.running": {ValueNS: &v, Caliber: "workbench_main_scheduler", Coverage: "complete", EvidenceRef: "old"}},
					Facts:   map[string]json.RawMessage{"stale": json.RawMessage("1")}}}
			if err := ValidateWorkbenchFrameRequest(req); err != nil {
				t.Fatal(err)
			}
			s, err := PrepareWorkbenchFrame(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			side := s.Workbench.Target
			if !s.Workbench.Selection.Target.Verified || side.Frame.EndNS != 1030e6 || side.Metrics["main.running"].ValueNS == &v || len(side.Facts["stale"]) != 0 {
				t.Fatalf("legacy evidence or identity: %+v", side)
			}
			if tc.ok {
				if side.Window == nil || side.Window.StartNS != 1007400000 || side.Window.EndNS != 1023e6 || side.Window.Rule != types.WorkbenchJankMarkerWindowRule || side.JankEvent == nil || side.JankEvent.MarkerNS != 1024e6 || side.JankEvent.RenderTID != 8 {
					t.Fatalf("unexpected jank window: %+v", side)
				}
				req.Target = side
				req.Target.Metrics = nil
				if err := ValidateWorkbenchFrameRequest(req); err != nil {
					t.Fatal(err)
				}
			} else if side.Window != nil || side.WindowMissing != "same_frame_render_end_unavailable" {
				t.Fatalf("unproven render endpoint: %+v", side)
			}
		})
	}
}

func TestWorkbenchJankWindowPreservesOriginalBaselineRunning(t *testing.T) {
	anchor := &types.TraceFrameAnchor{ID: 9, TID: 7, StartNS: 1_020_000_000, EndNS: 1_030_000_000}
	full := &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1_000_000_000, EndNS: 1_050_000_000}, Rule: types.WorkbenchJankMarkerWindowRule, Coverage: "complete"}
	common := &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1_010_000_000, EndNS: 1_030_000_000}, Rule: "previous_do_frame_end_to_do_frame_end", Coverage: "complete"}
	running := int64(40_000_000)
	side := types.WorkbenchFrameSide{Frame: anchor, Window: full, Metrics: map[string]types.WorkbenchFrameMetric{"main.running": {ValueNS: &running, Caliber: "workbench_main_scheduler", Coverage: "complete", EvidenceRef: "original"}}}
	paired := side
	paired.Window, paired.Metrics = common, nil
	baseline := side
	req := types.WorkbenchFrameRequest{Target: side, Baseline: &baseline, PairedTarget: &paired}
	id := types.WorkbenchFrameIdentity{Frame: anchor, Verified: true}
	r := types.WorkbenchFrameReceipt{Target: id, Baseline: &id, Grade: "reference_only", Needed: map[string][]string{}}
	w := workbenchFrameWindows{observed: true, original: full, common: common, jankEvent: &types.WorkbenchFrameJankEvent{Frames: 3}}
	windows := [2]workbenchFrameWindows{w, w}
	bindWorkbenchSelectedSources(&req, &r, windows)
	if err := completeWorkbenchFrameGaps(t.Context(), &req, r, windows); err != nil {
		t.Fatal(err)
	}
	original := req.Baseline.OriginalJankWindow
	if original == nil || original.Window != *full || original.MainRunningNS == nil || *original.MainRunningNS != running || *req.Baseline.Window != *common || req.Baseline.Metrics["main.running"].ValueNS != nil {
		t.Fatalf("original baseline and comparison evidence mixed: %+v", req.Baseline)
	}
	for _, reason := range []string{"legacy_jank_window_requires_remeasurement", "jank_marker_or_unique_same_frame_render_end_unavailable"} {
		s := types.WorkbenchFrameRequest{Target: types.WorkbenchFrameSide{Frame: anchor, WindowMissing: reason}}
		single := types.WorkbenchFrameReceipt{Target: id, Needed: map[string][]string{}}
		bindWorkbenchSelectedSources(&s, &single, [2]workbenchFrameWindows{{observed: true, original: common, common: common}, {}})
		if s.Target.Window != nil || s.Target.WindowMissing != reason {
			t.Fatalf("lost explicit absence: %+v", s.Target)
		}
	}
}

func TestWorkbenchFrameSchedulerCoverage(t *testing.T) {
	// The first waking closes S, even when a second sched_wakeup follows.
	idx := &tracequery.Index{Events: []tracequery.Event{
		{Ts: 1, Type: tracequery.EventSchedSwitch, NextPID: 7},
		{Ts: 1.001, Type: tracequery.EventSchedSwitch, PrevPID: 7, PrevState: "S"},
		{Ts: 1.004, Type: tracequery.EventSchedWaking, WakeePID: 7, Comm: "udk-irq-12"},
		{Ts: 1.005, Type: tracequery.EventSchedWakeup, WakeePID: 7, Comm: "udk-irq-12"},
		{Ts: 1.007, Type: tracequery.EventSchedSwitch, NextPID: 7},
		{Ts: 1.008, Type: tracequery.EventSchedSwitch, PrevPID: 7, PrevState: "D"},
		{Ts: 1.0082, Type: tracequery.EventSchedBlockedReason, WakeePID: 7, IOWait: 1, BlockedReasonIOWaitKnown: true},
		{Ts: 1.010, Type: tracequery.EventSchedWakeup, WakeePID: 7},
	}}
	bounds := types.WorkbenchFrameRange{StartNS: 1e9, EndNS: 1_010_000_000}
	got := workbenchSchedulerStates(idx.Events, 7, bounds, nil)
	if got["running"] != 2e6 || got["io"] != 5e6 || got["runnable"] != 3e6 {
		t.Fatalf("wrong partition: %v", got)
	}
	idx.Events = idx.Events[:len(idx.Events)-1]
	if got := workbenchSchedulerStates(idx.Events, 7, bounds, nil); got != nil {
		t.Fatalf("open wait accounted as complete: %v", got)
	}
}

func TestWorkbenchFrameReplay(t *testing.T) {
	raw := `idle-0 (0) [000] .... 1.000000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
app-7 (7) [000] .... 1.001000: tracing_mark_write: B|7|Choreographer#doFrame 9
app-7 (7) [000] .... 1.002000: sched_switch: prev_comm=app prev_pid=7 prev_prio=120 prev_state=R+ ==> next_comm=idle next_pid=0 next_prio=120
idle-0 (0) [000] .... 1.007000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
app-7 (7) [000] .... 1.009000: tracing_mark_write: E|7
app-7 (7) [000] .... 1.010000: sched_switch: prev_comm=app prev_pid=7 prev_prio=120 prev_state=R ==> next_comm=idle next_pid=0 next_prio=120
`
	for _, tc := range []struct {
		name                     string
		id                       uint64
		scopeEnd, threshold      int64
		platform, status, reason string
	}{
		{"inclusive_equal", 9, 1010e6, 5e6, "aosp", "confirmed", ""},
		{"guest_callback", 9, 1010e6, 5e6, "guest", "confirmed", ""},
		{"harmony_callback", 9, 1010e6, 5e6, "harmony", "confirmed", ""},
		{"below_threshold", 9, 1010e6, 5e6 + 1, "aosp", "excluded", ""},
		{"unclosed_scheduler_tail", 9, 1009e6, 5e6, "aosp", "insufficient", "scheduler_coverage_incomplete"},
		{"cross_cpu_after_callback", 9, 1010e6, 5e6, "aosp", "insufficient", "scheduler_coverage_incomplete"},
		{"wrong_id", 10, 1010e6, 5e6, "aosp", "insufficient", "frame_identity_unverified"},
		{"unspecified_guest_domain", 9, 1010e6, 5e6, "donghu", "insufficient", "unsupported_frame_platform_or_domain"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := raw
			if tc.platform == "harmony" {
				trace = strings.Replace(raw, "Choreographer#doFrame 9", "H:ReceiveVsync name:WM_app vsyncId:9", 1)
			}
			if tc.name == "cross_cpu_after_callback" {
				trace = strings.Replace(raw, "app-7 (7) [000] .... 1.010000:",
					"idle-0 (0) [001] .... 1.009500: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120\napp-7 (7) [000] .... 1.010000:", 1)
			}
			path := filepath.Join(t.TempDir(), "seed.ftrace")
			if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
				t.Fatal(err)
			}
			scope := types.WorkbenchFrameRange{StartNS: 1e9, EndNS: tc.scopeEnd}
			req := types.WorkbenchFrameRequest{
				Schema: types.WorkbenchFrameSchema, InvestigationID: "replay",
				ReplayRule: &types.WorkbenchReplayRule{Kind: types.FrameThreadRunnableAtLeast, ThresholdNS: tc.threshold},
				Target: types.WorkbenchFrameSide{SourceID: "A", SourceVersion: "v1", Platform: tc.platform, Path: path,
					Search: scope, Coverage: scope,
					Frame: &types.TraceFrameAnchor{ID: tc.id, TID: 7, StartNS: 1001e6, EndNS: 1009e6},
				},
			}
			if err := ValidateWorkbenchFrameRequest(req); err != nil {
				t.Fatal(err)
			}
			sel, err := PrepareWorkbenchFrame(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			r := sel.Workbench.Replay
			if r == nil || r.Schema != "frame-issue-replay/1" || r.Status != tc.status || r.Reason != tc.reason || r.ThresholdNS != tc.threshold ||
				r.Seed.FrameID != tc.id || r.Seed.ThreadID != 7 || r.Seed.StartNS != 1001e6 || r.Seed.EndNS != 1009e6 {
				t.Fatalf("unexpected replay: %+v", r)
			}
			if tc.status == "insufficient" {
				if r.MeasuredNS != nil || r.EvidenceRef != "" {
					t.Fatalf("unverified measurement: %+v", r)
				}
			} else if r.MeasuredNS == nil || *r.MeasuredNS != 5e6 || !strings.HasPrefix(r.EvidenceRef, "A@v1#") {
				t.Fatalf("invalid seed evidence: %+v", r)
			}
			req.ReplayRule = nil
			automatic, err := PrepareWorkbenchFrame(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			found := automatic.Workbench.Replay
			if tc.status == "insufficient" {
				if found != nil {
					t.Fatalf("registered issue discovered without proof: %+v", found)
				}
			} else if found == nil || found.Status != "confirmed" || found.ThresholdNS != 4e6 {
				t.Fatalf("missing registered issue: %+v", found)
			}
		})
	}
}

func TestWorkbenchFrameFunctionBreakdownFromAcceptedTotal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "business.ftrace")
	raw := `idle-0 (0) [000] .... 0.999000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=app next_pid=7 next_prio=120
app-7 (7) [000] .... 1.001000: tracing_mark_write: B|7|Lcom/shop/Checkout;
app-7 (7) [000] .... 1.003000: tracing_mark_write: E|7
app-7 (7) [000] .... 1.004000: tracing_mark_write: B|7|Choreographer#doFrame 9
app-7 (7) [000] .... 1.005000: tracing_mark_write: B|7|Lcom/shop/Paint;
app-7 (7) [000] .... 1.006000: tracing_mark_write: E|7
app-7 (7) [000] .... 1.009000: tracing_mark_write: E|7
app-7 (7) [000] .... 1.011000: sched_switch: prev_comm=app prev_pid=7 prev_prio=120 prev_state=S ==> next_comm=idle next_pid=0 next_prio=120
`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	idx, err := tracequery.BuildIndex(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	bounds := types.WorkbenchFrameRange{StartNS: 1e9, EndNS: 1_009_000_000}
	metric := int64(3_002_000)
	f := &types.WorkbenchFrameResult{Target: types.WorkbenchFrameSide{Platform: "aosp", Path: path, Search: bounds, Coverage: bounds,
		Frame:   &types.TraceFrameAnchor{ID: 9, TID: 7, StartNS: 1_004_000_000, EndNS: 1_009_000_000},
		Window:  &types.WorkbenchFrameWindow{WorkbenchFrameRange: bounds, Coverage: "complete"},
		Metrics: map[string]types.WorkbenchFrameMetric{"function.lcom": {ValueNS: &metric, Coverage: "complete", Caliber: "exclusive_running"}},
	}}
	f.Selection.Target.Verified = true
	bus := &types.BusContext{Ctx: t.Context(), AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{NativeFrameSelection: &types.NativeFrameSelection{Workbench: f}}}}
	q := tracequery.Query{View: "window_stats", PID: 7, TimeStart: 1, TimeEnd: 1.009}
	d, err := workbenchQueryFunctionBreakdown(bus, idx, path, q)
	if err != nil || d == nil {
		t.Fatalf("detail=%+v error=%v", d, err)
	}
	g := d.Groups["lcom"]
	if g == nil || g.CallCount != 2 || g.BeforeFrame != 1 || g.OverlappingFrame != 1 || g.DistinctSymbols != 2 ||
		g.TopSymbols[0].Name != "Lcom/shop/Checkout;" || g.TopSymbols[0].ExclusiveRunningNS != 2_000_000 ||
		*f.Target.Metrics["function.lcom"].ValueNS != 3_002_000 {
		t.Fatalf("detail=%+v metric=%d", g, metric)
	}
	result := tracequery.Result{FrameFunctionBreakdown: d, TimeStart: q.TimeStart, TimeEnd: q.TimeEnd}
	rows := workbenchFunctionBreakdownObservations(result, types.ObservationSourceRef{Path: path, PayloadRef: "blob:src"}, "scope", "now")
	if len(rows) != 1 || rows[0].Subject != "frame 9, TID 7" || !strings.Contains(rows[0].Summary, "Checkout; 2.000 ms") ||
		!strings.Contains(rows[0].Value, `"before_frame":1`) || len(rows[0].SupportRefs) != 3 {
		t.Fatalf("rows=%+v", rows)
	}
	other := q
	other.PID = 9
	if d, _ := workbenchQueryFunctionBreakdown(bus, nil, path, other); d != nil {
		t.Fatal("detail crossed thread")
	}
	delete(f.Target.Metrics, "function.lcom")
	f.Target.Facts = map[string]json.RawMessage{"function_candidates": json.RawMessage(`[{"function":"lcom","evidence_ref":"saved#candidate/1","exclusive_running_ns":9000000,"call_count":45}]`)}
	fromCandidate, err := workbenchQueryFunctionBreakdown(bus, idx, path, q)
	if err != nil || fromCandidate == nil || fromCandidate.Groups["lcom"] == nil || fromCandidate.Groups["lcom"].CallCount != 2 ||
		fromCandidate.Groups["lcom"].TopSymbols[0].ExclusiveRunningNS != 2_000_000 || len(f.Target.Metrics) != 0 {
		t.Fatalf("candidate label did not produce independent observations: detail=%+v, metrics=%v, err=%v", fromCandidate, f.Target.Metrics, err)
	}
	f.Target.Metrics["function.lcom"] = types.WorkbenchFrameMetric{Caliber: "exclusive_running", Coverage: "complete", ValueNS: &metric}
	f.Target.Facts = map[string]json.RawMessage{"codrax_functions": json.RawMessage(`{"lcom":{"breakdown":{"call_count":2}}}`)}
	if d, _ := workbenchQueryFunctionBreakdown(bus, nil, path, q); d != nil {
		t.Fatal("existing breakdown was requeried")
	}
}

func TestWorkbenchFrameRecordedGapParity(t *testing.T) {
	path := os.Getenv("CODRAX_TEST_WORKBENCH_4179")
	if path == "" {
		t.Skip("recorded 4179 source clips are optional")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var req types.WorkbenchFrameRequest
	if err = json.Unmarshal(data, &req); err != nil {
		t.Fatal(err)
	}
	// Both sides start without measurements. The old baseline must be replaced
	// before determining its window or collecting any of its scheduler states.
	req.Target.Metrics, req.Target.Window = nil, nil
	req.RequiredMetrics = []string{"main.io", "main.d", "main.running", "main.runnable", "main.sleep"}
	got, err := PrepareWorkbenchFrame(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	w := got.Workbench
	if w.Selection.Baseline.Frame.ID != 4201 || w.Comparison != "descriptive" {
		t.Fatalf("selection/comparison: %+v %s %s", w.Selection, w.Comparison, w.Reason)
	}
	// Cross-engine replay checks allow small measurement differences. Frame
	// identity, scope and provenance still come from the actual selection.
	closeNS := func(actual, reference int64) bool {
		return max(actual-reference, reference-actual) <= max(200_000, reference/100)
	}
	for _, tc := range []struct {
		side      *types.WorkbenchFrameSide
		width, io int64
	}{
		{&w.Target, 128e6, 20_566_000}, {w.Baseline, 112e6, 3_407_000},
	} {
		window, metric := tc.side.Window, tc.side.Metrics["main.io"]
		if window == nil || !closeNS(window.EndNS-window.StartNS, tc.width) || metric.ValueNS == nil || !closeNS(*metric.ValueNS, tc.io) || metric.Producer != "codrax_trace" {
			t.Fatalf("frame %d window=%+v metrics=%+v missing=%+v", tc.side.Frame.ID, window, tc.side.Metrics, w.Missing)
		}
	}
	d, sleep := w.Target.Metrics["main.d"].ValueNS, w.Target.Metrics["main.sleep"].ValueNS
	if !closeNS(w.Deltas["main.io"].DeltaNS, 17_159_000) || d == nil || !closeNS(*d, 1_586_000) || sleep == nil || !closeNS(*sleep, 1_078_000) {
		t.Fatalf("canonical state partition differs: %+v", w.Deltas)
	}
}
