package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

type workbenchFrameWindows struct {
	original, common   *types.WorkbenchFrameWindow
	functionScope      *tracequery.WorkbenchFunctionScope
	jankEvent          *types.WorkbenchFrameJankEvent
	closedPhaseWallNS  map[string]int64
	closedPhaseWindows map[string]types.WorkbenchFrameRange
	missing            string
	observed           bool
}

var workbenchVsyncCallback = regexp.MustCompile(`(?i)^\s*(?:H:)?(?:Choreographer[#.]onVsync|onVsync)\s+([0-9]+)\b`)
var workbenchJankCount = regexp.MustCompile(`(?i)(?:[:,]\s*)jank_frames\s*=\s*([0-9]+)\s*(?:,|$)`)
var workbenchJankBounds = regexp.MustCompile(`(?i)\bstart_ts\s*=\s*([0-9]+)\s*,\s*end_ts\s*=\s*([0-9]+)\b`)

// Reuse the same catalog that identified the frame. A marker on another
// thread or in the next frame cannot establish this frame's severity window.
func workbenchObservedWindows(cat tracequery.FrameCatalog, side types.WorkbenchFrameSide, anchor *types.TraceFrameAnchor) workbenchFrameWindows {
	var windows workbenchFrameWindows
	if anchor == nil || strings.EqualFold(side.Platform, "harmony") || strings.EqualFold(side.Platform, "openharmony") {
		return windows
	}
	frame, err := tracequery.FrameCatalogTarget(cat, anchor.ID)
	if err != nil || !anchor.MatchesWindow(frame.TID, int64(frame.StartNS), int64(frame.EndNS)) {
		return windows
	}
	windows.observed = true
	totals, unique := cat.ClosedPhaseWallNS(frame)
	windows.closedPhaseWallNS = totals
	windows.closedPhaseWindows = make(map[string]types.WorkbenchFrameRange, len(unique))
	for name, point := range unique {
		windows.closedPhaseWindows[name] = types.WorkbenchFrameRange{StartNS: int64(point.StartNS), EndNS: int64(point.EndNS)}
	}
	if frame.ProcessID > 0 && len(frame.PostAndWait) > 0 {
		windows.functionScope = &tracequery.WorkbenchFunctionScope{MainTID: frame.TID,
			RenderTID: frame.PostAndWait[0].RenderTask.TID, ProcessID: frame.ProcessID, FrameID: frame.Vsync}
	}
	end := int64(max(frame.EndNS, frame.LinkedRenderEndNS))
	window := func(start int64, rule string) *types.WorkbenchFrameWindow {
		if !side.Search.Contains(start, end) || !side.Coverage.Contains(start, end) {
			return nil
		}
		return &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: start, EndNS: end}, Rule: rule, Coverage: "complete"}
	}
	var previous int64
	for _, prior := range cat.Frames {
		if prior.TID == frame.TID && prior.ProcessID == frame.ProcessID && prior.EndNS <= frame.StartNS && int64(prior.EndNS) > previous {
			previous = int64(prior.EndNS)
		}
	}
	if previous > 0 && previous < anchor.StartNS {
		windows.common = window(previous, "previous_do_frame_end_to_do_frame_end")
	}
	for _, point := range frame.JankMarkers {
		match := workbenchJankCount.FindStringSubmatch(point.Name)
		if len(match) != 2 {
			continue
		}
		count, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || count <= 0 {
			continue
		}
		if windows.jankEvent != nil {
			windows.original, windows.jankEvent, windows.missing = nil, nil, "ambiguous_jank_marker"
			return windows
		}
		event := &types.WorkbenchFrameJankEvent{Frames: count, Line: point.StartLine, MarkerNS: int64(point.StartNS)}
		windows.jankEvent = event
		if bounds := workbenchJankBounds.FindStringSubmatch(point.Name); len(bounds) == 3 {
			lo, loErr := strconv.ParseInt(bounds[1], 10, 64)
			hi, hiErr := strconv.ParseInt(bounds[2], 10, 64)
			if loErr == nil && hiErr == nil && hi > lo {
				event.StartNS, event.EndNS = lo, hi
			}
		}
		draw := frame.WorkbenchDraw
		if draw == nil {
			windows.missing = "same_frame_render_end_unavailable"
			continue
		}
		event.RenderTID, event.RenderStartNS, event.RenderEndNS = draw.TID, int64(draw.StartNS), int64(draw.EndNS)
		event.RenderStartLine, event.RenderEndLine = draw.StartLine, draw.EndLine
		const jankPeriodNS = 16_600_000
		if count > event.MarkerNS/jankPeriodNS {
			windows.missing = "jank_marker_window_not_covered"
			continue
		}
		lo, hi := event.MarkerNS-count*jankPeriodNS, event.RenderEndNS
		if !side.Search.Contains(lo, hi) || !side.Coverage.Contains(lo, hi) {
			windows.missing = "jank_marker_window_not_covered"
			continue
		}
		windows.original = &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: lo, EndNS: hi}, Rule: types.WorkbenchJankMarkerWindowRule, Coverage: "complete"}
	}
	if windows.jankEvent != nil {
		return windows
	}
	var callbacks int
	var callbackNS int64
	for _, point := range cat.PointSpans {
		if point.TID != anchor.TID || point.EndNS <= point.StartNS {
			continue
		}
		if int64(point.StartNS) >= previous && point.StartNS <= frame.StartNS {
			if m := workbenchVsyncCallback.FindStringSubmatch(point.Name); len(m) == 2 && m[1] == strconv.FormatUint(anchor.ID, 10) {
				callbacks++
				callbackNS = int64(point.StartNS)
			}
		}
	}
	if callbacks == 1 {
		windows.original = window(callbackNS, "on_vsync_to_do_frame_end")
	} else {
		windows.original = windows.common
	}
	return windows
}

func completeWorkbenchFrameGaps(ctx context.Context, req *types.WorkbenchFrameRequest, receipt types.WorkbenchFrameReceipt, windows [2]workbenchFrameWindows) error {
	for i, side := range []*types.WorkbenchFrameSide{&req.Target, req.Baseline} {
		if side != nil {
			side.JankEvent, side.ClosedRunningNS = windows[i].jankEvent, nil
			side.ClosedPhaseWallNS = windows[i].closedPhaseWallNS
			side.ClosedPhaseWindows = windows[i].closedPhaseWindows
		}
	}
	if req.PairedTarget != nil {
		req.PairedTarget.JankEvent, req.PairedTarget.ClosedRunningNS = windows[0].jankEvent, nil
		req.PairedTarget.OriginalJankWindow = nil
	}
	// Keep the target's original accounting when a different common rule is
	// needed for the pair. Measurements cannot travel between different windows.
	if req.Baseline != nil && receipt.Grade != "unverified" && windows[0].common != nil && windows[1].common != nil {
		pairTarget := &req.Target
		if req.PairedTarget != nil {
			pairTarget = req.PairedTarget
		}
		if !workbenchWindowReady(pairTarget) || !workbenchWindowReady(req.Baseline) || pairTarget.Window.Rule != req.Baseline.Window.Rule {
			if !workbenchWindowReady(&req.Target) || *req.Target.Window != *windows[0].common {
				side := req.Target
				setWorkbenchMeasuredWindow(&side, windows[0].common)
				req.PairedTarget = &side
			} else {
				req.PairedTarget = nil
			}
			if !workbenchWindowReady(req.Baseline) || *req.Baseline.Window != *windows[1].common {
				setWorkbenchMeasuredWindow(req.Baseline, windows[1].common)
			}
		}
	}
	if b := req.Baseline; b != nil && b.OriginalJankWindow != nil && b.Window != nil && *b.Window == b.OriginalJankWindow.Window {
		b.OriginalJankWindow = nil
	}
	priorityTarget := workbenchPairTarget(req)
	measurePairPriority := receipt.Grade == "matched" && workbenchWindowReady(priorityTarget) &&
		workbenchWindowReady(req.Baseline) && priorityTarget.Window.Rule == req.Baseline.Window.Rule
	var sides []*types.WorkbenchFrameSide
	var functionGroups []string
	for _, entry := range []struct {
		side     *types.WorkbenchFrameSide
		verified bool
	}{
		{&req.Target, receipt.Target.Verified}, {req.Baseline, receipt.Baseline != nil && receipt.Baseline.Verified}, {req.PairedTarget, receipt.Target.Verified},
	} {
		if !entry.verified || !workbenchWindowReady(entry.side) {
			continue
		}
		sides = append(sides, entry.side)
		functionGroups = append(functionGroups, workbenchFunctionGroups(entry.side)...)
	}
	slices.Sort(functionGroups)
	functionGroups = slices.Compact(functionGroups)
	measure := func(side *types.WorkbenchFrameSide) error {
		var missing, functions []string
		for _, name := range req.RequiredMetrics {
			metric := side.Metrics[name]
			if metric.ValueNS != nil && metric.Coverage == "complete" {
				continue
			}
			if _, ok := workbenchStateNames[name]; ok {
				missing = append(missing, name)
			} else if strings.HasPrefix(name, "function.") {
				functions = append(functions, name)
			}
		}
		if m := side.Metrics["main.running"]; side.Window.Rule == types.WorkbenchJankMarkerWindowRule && (m.ValueNS == nil || m.Coverage != "complete") && !slices.Contains(missing, "main.running") {
			missing = append(missing, "main.running")
		}
		known := workbenchKnownFunctionBreakdowns(side)
		for _, key := range functionGroups {
			name := "function." + key
			metric := side.Metrics[name]
			if (metric.ValueNS == nil || metric.Coverage != "complete" || known[key].Breakdown == nil) && !slices.Contains(functions, name) {
				functions = append(functions, name)
			}
		}
		ioMetric := side.Metrics["main.io"]
		needIO := slices.Contains(missing, "main.io") || ioMetric.ValueNS != nil && *ioMetric.ValueNS > 0 && ioMetric.Coverage == "complete"
		side.BindIOIntervalBreakdown()
		if prior := side.IOIntervalBreakdown(); prior != nil && prior.Coverage == "complete" {
			needIO = false
		} else if ioMetric.ValueNS != nil && *ioMetric.ValueNS == 0 && ioMetric.Coverage == "complete" && ioMetric.Caliber == "workbench_main_scheduler" && (prior == nil || prior.TotalNS == 0) {
			// Each counted interval is positive. A complete zero total proves
			// an empty contributing roster without reading the trace again.
			side.SetMeasuredIOIntervalBreakdown(&types.WorkbenchIOWaitBreakdown{TID: side.Frame.TID, WorkbenchFrameRange: side.Window.WorkbenchFrameRange,
				Coverage: "complete", Basis: "accepted_zero_total", EvidenceRef: ioMetric.EvidenceRef})
			needIO = false
		}
		original := side.OriginalJankWindow
		needOriginalRunning := original != nil && original.MainRunningNS == nil
		prioritySemantics := ""
		if measurePairPriority && (side == priorityTarget || side == req.Baseline) {
			prioritySemantics = workbenchPairedPrioritySemantics(side.Platform)
		}
		if len(missing) == 0 && len(functions) == 0 && !needIO && !needOriginalRunning && prioritySemantics == "" {
			return nil
		}
		lo, hi := float64(side.Window.StartNS)/1e9, float64(side.Window.EndNS)/1e9
		var idx *tracequery.Index
		var scheduler []tracequery.Event
		var err error
		schedulerScope := types.WorkbenchFrameRange{StartNS: max(side.Search.StartNS, side.Coverage.StartNS), EndNS: min(side.Search.EndNS, side.Coverage.EndNS)}
		if len(functions) == 0 {
			if prioritySemantics != "" {
				scheduler, err = tracequery.ReadWorkbenchSchedulerPriorityEvents(ctx, side.Path, side.Frame.TID, schedulerScope)
			} else {
				scheduler, err = tracequery.ReadWorkbenchSchedulerEvents(ctx, side.Path, side.Frame.TID, schedulerScope, false)
			}
		} else {
			p := traceQueryParams{View: "window_stats", PID: FlexInt(side.Frame.TID), TimeStart: traceSecondFromAutoWindow(lo), TimeEnd: traceSecondFromAutoWindow(hi)}
			opts := traceQueryWindowedIndexOptions(p, lo, hi)
			opts.WorkbenchFunctions = windows[0].functionScope
			if side == req.Baseline {
				opts.WorkbenchFunctions = windows[1].functionScope
			}
			idx, err = traceQueryBuildWindowedIndex(ctx, side.Path, p, lo, hi, opts)
			if errors.Is(err, tracequery.ErrWorkbenchRenderScope) {
				opts.WorkbenchFunctions = nil
				idx, err = traceQueryBuildWindowedIndex(ctx, side.Path, p, lo, hi, opts)
			}
			if err == nil {
				scheduler = idx.Events
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if side.Metrics == nil {
			side.Metrics = map[string]types.WorkbenchFrameMetric{}
		}
		var states map[string]int64
		var sleeps []tracequery.TimeWindow
		var ioDetail *types.WorkbenchIOWaitBreakdown
		if needIO {
			ioDetail = &types.WorkbenchIOWaitBreakdown{TID: side.Frame.TID, WorkbenchFrameRange: side.Window.WorkbenchFrameRange, Coverage: "incomplete", Basis: "scheduler_events"}
		}
		if err == nil {
			var collectSleep *[]tracequery.TimeWindow
			if len(functions) > 0 {
				collectSleep = &sleeps
			}
			var runnable []types.WorkbenchFrameRange
			var collectRunnable *[]types.WorkbenchFrameRange
			if prioritySemantics != "" && idx == nil {
				collectRunnable = &runnable
			}
			states = workbenchSchedulerAccount(scheduler, side.Frame.TID, side.Window.WorkbenchFrameRange, collectSleep, ioDetail, collectRunnable)
			if prioritySemantics != "" {
				priorityEvents, priorityStates := scheduler, states
				if idx != nil {
					var priorityErr error
					priorityEvents, priorityErr = tracequery.ReadWorkbenchSchedulerPriorityEvents(ctx, side.Path, side.Frame.TID, schedulerScope)
					if priorityErr == nil {
						priorityStates = workbenchSchedulerAccount(priorityEvents, side.Frame.TID, side.Window.WorkbenchFrameRange, nil, nil, &runnable)
					} else {
						priorityStates = nil
					}
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if priorityStates["runnable"] > 0 {
					side.SetMeasuredPairedPriority(measureWorkbenchFramePriority(side, prioritySemantics, priorityStates["runnable"], runnable, priorityEvents))
				}
			}
			if needOriginalRunning {
				events := scheduler
				bounds := original.Window.WorkbenchFrameRange
				if idx != nil && (float64(bounds.StartNS)/1e9 < idx.IndexTimeStart || float64(bounds.EndNS)/1e9 > idx.IndexTimeEnd) {
					scope := types.WorkbenchFrameRange{StartNS: max(side.Search.StartNS, side.Coverage.StartNS), EndNS: min(side.Search.EndNS, side.Coverage.EndNS)}
					events, _ = tracequery.ReadWorkbenchSchedulerEvents(ctx, side.Path, side.Frame.TID, scope, false)
					if ctx.Err() != nil {
						return ctx.Err()
					}
				}
				if exact := workbenchSchedulerStates(events, side.Frame.TID, bounds, nil); exact != nil {
					running := exact["running"]
					original.MainRunningNS = &running
				}
			}
			closed := types.WorkbenchFrameRange{StartNS: side.Frame.StartNS, EndNS: side.Frame.EndNS}
			if side.Window.Rule == types.WorkbenchJankMarkerWindowRule || side.Window.Contains(closed.StartNS, closed.EndNS) {
				if exact := workbenchSchedulerStates(scheduler, side.Frame.TID, closed, nil); exact != nil {
					running := exact["running"]
					side.ClosedRunningNS = &running
				}
			}
		}
		if ioDetail != nil {
			side.SetMeasuredIOIntervalBreakdown(ioDetail)
		}
		if len(functions) > 0 {
			if err == nil {
				if measureErr := measureWorkbenchFunctions(ctx, idx, side, functions, sleeps, req.JankFramePeriodMS); measureErr != nil {
					return measureErr
				}
			} else {
				for _, name := range functions {
					if metric := side.Metrics[name]; metric.ValueNS == nil || metric.Coverage != "complete" {
						side.Metrics[name] = types.WorkbenchFrameMetric{Producer: "codrax_trace", Caliber: "exclusive_running", Reason: fmt.Sprintf("native_index_unavailable: %v", err)}
					}
				}
			}
		}
		for _, name := range missing {
			metric := types.WorkbenchFrameMetric{Producer: "codrax_trace", Caliber: "workbench_main_scheduler"}
			if states == nil {
				metric.Reason = "scheduler_coverage_incomplete"
				if err != nil {
					metric.Reason = fmt.Sprintf("native_index_unavailable: %v", err)
				}
			} else {
				ns := states[workbenchStateNames[name]]
				metric.ValueNS, metric.Coverage = &ns, "complete"
				metric.EvidenceRef = fmt.Sprintf("%s#tid=%d,window_ns=%d-%d,%s", side.Path, side.Frame.TID, side.Window.StartNS, side.Window.EndNS, name)
			}
			side.Metrics[name] = metric
		}
		return nil
	}
	// The original and common target windows share a capture and function
	// scope. Only the independently verified baseline can run alongside them.
	var wg sync.WaitGroup
	var targetErr, baselineErr error
	parallel := len(sides) > 1 && slices.Contains(sides, req.Baseline)
	if parallel {
		wg.Go(func() { baselineErr = measure(req.Baseline) })
	}
	for _, side := range sides {
		if parallel && side == req.Baseline {
			continue
		}
		if targetErr = measure(side); targetErr != nil {
			break
		}
	}
	wg.Wait()
	if targetErr != nil {
		return targetErr
	}
	return baselineErr
}

func setWorkbenchMeasuredWindow(side *types.WorkbenchFrameSide, window *types.WorkbenchFrameWindow) {
	// A partial receipt may already contain independently measured facts on
	// these exact bounds. Retain them when the new catalog confirms its window.
	if window == nil || side.Window == nil || side.Window.WorkbenchFrameRange != window.WorkbenchFrameRange || side.Window.Rule != window.Rule {
		var scoped map[string]json.RawMessage
		for _, key := range []string{"clip_frequency_caps", "original_frame_supply", "local_causes_by_window"} {
			if raw := side.Facts[key]; raw != nil {
				if scoped == nil {
					scoped = make(map[string]json.RawMessage)
				}
				scoped[key] = raw
			}
		}
		// Keep the independent diagnosis under the window that produced it.
		if conclusions := side.Facts["conclusions"]; scoped["local_causes_by_window"] == nil && side.Window != nil && conclusions != nil {
			if scoped == nil {
				scoped = make(map[string]json.RawMessage)
			}
			scoped["local_causes_by_window"], _ = json.Marshal(struct {
				Window      types.WorkbenchFrameRange `json:"window"`
				Conclusions json.RawMessage           `json:"conclusions"`
			}{side.Window.WorkbenchFrameRange, conclusions})
		}
		side.Metrics, side.UnacceptedMetrics, side.Facts, side.Candidates = nil, nil, scoped, nil
		side.ClosedRunningNS = nil
	}
	side.Window, side.WindowMissing = window, ""
}

var workbenchStateNames = map[string]string{
	"main.running": "running", "main.runnable": "runnable", "main.sleep": "sleep", "main.d": "d", "main.io": "io",
}

// Workbench starts Runnable on the first successful waking/wakeup and counts
// a closed S episode woken by udk-irq-N as IO. The general Codrax scheduler
// timeline has a different wake policy and is kept independent.
func workbenchSchedulerStates(events []tracequery.Event, tid int, bounds types.WorkbenchFrameRange, sleeps *[]tracequery.TimeWindow) map[string]int64 {
	return workbenchSchedulerAccount(events, tid, bounds, sleeps, nil, nil)
}

func workbenchSchedulerAccount(events []tracequery.Event, tid int, bounds types.WorkbenchFrameRange, sleeps *[]tracequery.TimeWindow, ioDetail *types.WorkbenchIOWaitBreakdown, runnable *[]types.WorkbenchFrameRange) map[string]int64 {
	type episode struct {
		start, end                    int64
		line                          int
		state                         string
		endLine, wakerTID, reasonLine int
		waker, caller                 string
	}
	var blocked []episode
	var reasons []tracequery.Event
	totals := map[string]int64{}
	var opened int64
	var line int
	state := ""
	add := func(ep episode) {
		end := ep.end
		if end > bounds.EndNS {
			end = bounds.EndNS
		}
		start := max(ep.start, bounds.StartNS)
		if start < end {
			totals[ep.state] += end - start
			if runnable != nil && ep.state == "runnable" {
				*runnable = append(*runnable, types.WorkbenchFrameRange{StartNS: start, EndNS: end})
			}
			if ioDetail != nil && ep.state == "io" {
				segment := types.WorkbenchIOInterval{
					WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: start, EndNS: end},
					StartLine:           ep.line, EndLine: ep.endLine, Waker: ep.waker, WakerTID: ep.wakerTID,
					BlockedReasonLine: ep.reasonLine, Caller: ep.caller,
				}
				if ep.start != start || ep.end != end {
					segment.EpisodeStartNS, segment.EpisodeEndNS = ep.start, ep.end
				}
				if ep.reasonLine != 0 {
					segment.Kind = types.WorkbenchIOMarkedD
					ioDetail.MarkedDNS += end - start
				} else {
					segment.Kind = types.WorkbenchIOIRQSleep
					ioDetail.IRQSleepNS += end - start
				}
				ioDetail.Intervals = append(ioDetail.Intervals, segment)
			}
			if sleeps != nil && ep.state == "sleep" {
				*sleeps = append(*sleeps, tracequery.TimeWindow{StartTs: float64(start) / 1e9, EndTs: float64(end) / 1e9})
			}
		}
	}
	irqWaker := func(comm string) bool {
		digits, ok := strings.CutPrefix(strings.ToLower(comm), "udk-irq-")
		return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
	}
	for i := range events {
		ev := &events[i]
		ns := int64(math.Round(ev.Ts * 1e9))
		next := ""
		switch ev.Type {
		case tracequery.WorkbenchSchedulerGap:
			state = ""
			continue
		case tracequery.EventSchedBlockedReason:
			if ev.WakeePID == tid && ev.BlockedReasonIOWaitKnown {
				reasons = append(reasons, *ev)
			}
			continue
		case tracequery.EventSchedSwitch:
			if ev.NextPID == tid {
				next = "running"
				if state == "sleep" || state == "d" {
					state = ""
				} // missing wake
			} else if ev.PrevPID == tid {
				if state != "running" {
					state = ""
				}
				switch ev.PrevState {
				case "S":
					next = "sleep"
				case "D":
					next = "d"
				case "R", "R+":
					next = "runnable"
				}
			} else {
				continue
			}
		case tracequery.EventSchedWaking, tracequery.EventSchedWakeup:
			if ev.WakeePID != tid || state == "running" || state == "runnable" {
				continue
			}
			if state == "sleep" && irqWaker(ev.Comm) {
				state = "io"
			}
			next = "runnable"
		default:
			continue
		}
		if state != "" && ns > opened {
			ep := episode{start: opened, end: ns, line: line, endLine: ev.Line, state: state}
			if state == "d" || state == "io" {
				ep.wakerTID, ep.waker = ev.PID, ev.Comm
			}
			if state == "d" {
				blocked = append(blocked, ep)
			} else {
				add(ep)
			}
		}
		state, opened, line = next, ns, ev.Line
	}
	// Associate each blocked_reason with one D episode. PerfSage gives
	// containment priority, then closest start within 1 ms, then source line.
	used := make([]bool, len(blocked))
	for _, ev := range reasons {
		ns := int64(math.Round(ev.Ts * 1e9))
		best := -1
		var bestOutside bool
		var bestDelta int64
		var bestLines int
		for i, ep := range blocked {
			outside := ns < ep.start || ns >= ep.end
			delta := max(ns-ep.start, ep.start-ns)
			lines := max(ev.Line-ep.line, ep.line-ev.Line)
			if used[i] || outside && delta > 1_000_000 {
				continue
			}
			if best < 0 || bestOutside && !outside || bestOutside == outside && (delta < bestDelta || delta == bestDelta && lines < bestLines) {
				best, bestOutside, bestDelta, bestLines = i, outside, delta, lines
			}
		}
		if best >= 0 {
			used[best] = true
			if ev.IOWait == 1 {
				blocked[best].state = "io"
				blocked[best].reasonLine, blocked[best].caller = ev.Line, ev.Reason
			}
		}
	}
	for _, ep := range blocked {
		add(ep)
	}
	var covered int64
	for _, n := range totals {
		covered += n
	}
	if ioDetail != nil {
		sort.Slice(ioDetail.Intervals, func(i, j int) bool { return ioDetail.Intervals[i].StartNS < ioDetail.Intervals[j].StartNS })
		ioDetail.TotalNS = totals["io"]
		if covered == bounds.EndNS-bounds.StartNS {
			ioDetail.Coverage = "complete"
		}
	}
	if covered != bounds.EndNS-bounds.StartNS {
		return nil
	}
	return totals
}
