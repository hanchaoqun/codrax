package tracequery

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// WorkbenchFunctionScope identifies the owners whose complete marker trees and
// scheduler records are consumed by a selected frame's exclusive CPU calculation.
// The original parser still audits every source row before retaining this subset.
type WorkbenchFunctionScope struct {
	MainTID, RenderTID, ProcessID int
	FrameID                       uint64
}

var ErrWorkbenchRenderScope = errors.New("additional render thread for selected Workbench frame")

func (s *WorkbenchFunctionScope) keep(ev Event) (bool, error) {
	owner := func(tid int) bool { return tid == s.MainTID || tid == s.RenderTID }
	switch ev.Type {
	case EventTraceMark:
		if owner(ev.PID) {
			return true, nil
		}
		// A catalogue handoff is a hint. Let the complete tree resolve any
		// additional physical emitter (including ambiguous draw ownership).
		if ev.TGID == s.ProcessID && ev.SpanAction == "B" {
			if match := frameCatalogDrawID.FindStringSubmatch(ev.SpanName); len(match) == 2 {
				if id, err := strconv.ParseUint(match[1], 10, 64); err == nil && id == s.FrameID {
					return false, ErrWorkbenchRenderScope
				}
			}
		}
	case EventSchedSwitch:
		return owner(ev.PrevPID) || owner(ev.NextPID), nil
	case EventSchedWakeup, EventSchedWaking, EventSchedBlockedReason:
		return owner(ev.WakeePID), nil
	}
	return false, nil
}

var workbenchFunctionNumber = regexp.MustCompile(`[-+]?(?:0[xX][[:xdigit:]]+|[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?)`)

// Statistical keys follow PerfSage function_load_identity.h. Subtraction uses
// original call instances and their actual children, before grouping by key.
func workbenchFunctionKey(name string) string {
	for _, prefix := range []string{"lcom", "lx"} {
		if len(name) > len(prefix) && name[len(prefix)] == '/' && strings.EqualFold(name[:len(prefix)], prefix) {
			return prefix
		}
	}
	return workbenchFunctionNumber.ReplaceAllString(name, "<number>")
}

type WorkbenchFunctionCall struct {
	TID     int   `json:"tid"`
	Begin   int   `json:"begin_line"`
	End     int   `json:"end_line"`
	StartNS int64 `json:"measured_start_ns"`
	EndNS   int64 `json:"measured_end_ns"`
}

type WorkbenchFunctionMeasure struct {
	ExclusiveRunningNS int64                       `json:"exclusive_running_ns"`
	InclusiveWallNS    int64                       `json:"inclusive_wall_ns"`
	Calls              []WorkbenchFunctionCall     `json:"calls,omitempty"`
	Breakdown          *WorkbenchFunctionBreakdown `json:"breakdown,omitempty"`
	Reason             string                      `json:"reason,omitempty"`
}

// Counts describe physical marker instances, including when a delegated wait
// splits one call into several measured fragments. Ranking uses exclusive CPU.
type WorkbenchFunctionBreakdown struct {
	CallCount        int                       `json:"call_count"`
	BeforeFrame      int                       `json:"before_frame"`
	OverlappingFrame int                       `json:"overlapping_frame"`
	AfterFrame       int                       `json:"after_frame"`
	DistinctSymbols  int                       `json:"distinct_symbols"`
	TopSymbols       []WorkbenchFunctionSymbol `json:"top_symbols"`
}

type WorkbenchQueryFunctionBreakdown struct {
	Frame  types.TraceFrameAnchor                 `json:"frame"`
	Groups map[string]*WorkbenchFunctionBreakdown `json:"groups"`
}

type WorkbenchFunctionSymbol struct {
	Name               string `json:"name"`
	CallCount          int    `json:"call_count"`
	ExclusiveRunningNS int64  `json:"exclusive_running_ns"`
	ExampleTID         int    `json:"example_tid"`
	BeginLine          int    `json:"begin_line"`
	EndLine            int    `json:"end_line"`
}

func (d *WorkbenchFunctionBreakdown) CompactText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d physical marker calls, %d distinct symbols; relative to the closed frame: %d before, %d overlapping, %d after. Top symbols by accumulated exclusive CPU:", d.CallCount, d.DistinctSymbols, d.BeforeFrame, d.OverlappingFrame, d.AfterFrame)
	for _, symbol := range d.TopSymbols {
		fmt.Fprintf(&b, " %s %.3f ms (%d calls, example TID %d L%d–%d);", symbol.Name, float64(symbol.ExclusiveRunningNS)/1e6, symbol.CallCount, symbol.ExampleTID, symbol.BeginLine, symbol.EndLine)
	}
	return strings.TrimSuffix(b.String(), ";")
}

func MeasureWorkbenchFrameFunctions(ctx context.Context, idx *Index, side *types.WorkbenchFrameSide, names []string, sleeps []TimeWindow) (map[string]*WorkbenchFunctionMeasure, error) {
	out := make(map[string]*WorkbenchFunctionMeasure, len(names))
	symbols := make(map[string]map[string]*WorkbenchFunctionSymbol, len(names))
	for _, name := range names {
		out[name] = &WorkbenchFunctionMeasure{}
		symbols[name] = make(map[string]*WorkbenchFunctionSymbol)
	}
	if len(out) == 0 {
		return out, nil
	}
	pending := func(reason string) (map[string]*WorkbenchFunctionMeasure, error) {
		for _, m := range out {
			m.Reason = reason
		}
		return out, ctx.Err()
	}
	window := TimeWindow{StartTs: float64(side.Window.StartNS) / 1e9, EndTs: float64(side.Window.EndNS) / 1e9}
	q := Query{TimeStart: window.StartTs, TimeEnd: window.EndTs, TimeStartSet: true, TimeEndSet: true, runCancel: newRunCancelState(ctx)}
	if idx.RelationScoped || durationOrderFailureForFamily(idx, q, durationOrderTraceSpan) != nil {
		return pending("function_marker_topology_unavailable")
	}
	tree := newTraceMarkerTreeCollector(idx)
	computeTraceMarksWithTree(idx, q, 1, tree)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if tree.invalid {
		return pending("function_marker_topology_unavailable")
	}
	type participant struct {
		tid  int
		span TimeWindow
	}
	participants := []participant{{side.Frame.TID, window}}
	var delegated []TimeWindow
	switch strings.ToLower(side.Platform) {
	case "aosp", "android", "guest", "all", "":
		var processID int
		for _, e := range tree.entries {
			n := &e.node
			if n.ActualEndTs != nil && side.Frame.MatchesWindow(n.Thread.PID, jointTimeNS(n.ActualStartTs), jointTimeNS(*n.ActualEndTs)) {
				processID = n.Thread.TGID
				break
			}
		}
		if processID <= 0 {
			return pending("function_frame_process_unavailable")
		}
		var render *TraceMarkerTreeNode
		for i := range tree.entries {
			n := &tree.entries[i].node
			if n.Thread.TGID != processID || n.Thread.PID == side.Frame.TID || n.ActualEndTs == nil ||
				jointTimeNS(*n.ActualEndTs) <= side.Frame.StartNS || n.ActualStartTs >= window.EndTs {
				continue
			}
			id := frameCatalogDrawID.FindStringSubmatch(n.Name)
			if len(id) != 2 {
				continue
			}
			vsync, err := strconv.ParseUint(id[1], 10, 64)
			if err != nil || vsync != side.Frame.ID {
				continue
			}
			if j := side.JankEvent; side.Window.Rule == types.WorkbenchJankMarkerWindowRule && j != nil &&
				(n.Thread.PID != j.RenderTID || n.StartLine != j.RenderStartLine || n.EndLine != j.RenderEndLine) {
				continue
			}
			if render != nil {
				return pending("function_render_participant_ambiguous")
			}
			render = n
		}
		if side.Window.Rule == types.WorkbenchJankMarkerWindowRule && render == nil {
			return pending("function_render_window_not_covered")
		}
		if render != nil {
			a, b := jointTimeNS(render.ActualStartTs), jointTimeNS(*render.ActualEndTs)
			if !side.Search.Contains(a, b) || !side.Coverage.Contains(a, b) {
				return pending("function_render_window_not_covered")
			}
			renderWindow := TimeWindow{StartTs: render.ActualStartTs, EndTs: *render.ActualEndTs}
			if side.Window.Rule == types.WorkbenchJankMarkerWindowRule {
				renderWindow.StartTs = max(renderWindow.StartTs, window.StartTs)
				renderWindow.EndTs = min(renderWindow.EndTs, window.EndTs)
			}
			participants = append(participants, participant{render.Thread.PID, renderWindow})
			for i := range tree.entries {
				n := &tree.entries[i].node
				if n.Thread.PID != side.Frame.TID || n.ActualEndTs == nil || !postAndWaitMarker.MatchString(n.Name) {
					continue
				}
				waitStart := max(n.ActualStartTs, render.ActualStartTs, float64(side.Frame.StartNS)/1e9)
				waitEnd := min(*n.ActualEndTs, *render.ActualEndTs, window.EndTs)
				if waitEnd <= waitStart {
					continue
				}
				for _, sleep := range sleeps {
					if a, b := max(sleep.StartTs, waitStart), min(sleep.EndTs, waitEnd); a < b {
						delegated = append(delegated, TimeWindow{StartTs: a, EndTs: b})
					}
				}
			}
		}
	}
	for _, part := range participants {
		tid, span := part.tid, part.span
		owner := q
		owner.PID, owner.TimeStart, owner.TimeEnd = tid, span.StartTs, span.EndTs
		cache := newTraceMarkerTreeStateCache(idx, owner, true)
		for i := range tree.entries {
			if q.runCancel.tick() {
				return nil, ctx.Err()
			}
			e := &tree.entries[i]
			if e.node.Thread.PID != tid || !traceMarkerTreeEntryVisible(e, owner) {
				continue
			}
			key := workbenchFunctionKey(e.node.Name)
			m := out[key]
			if m == nil {
				continue
			}
			if e.node.Closure != "closed" || e.node.ActualEndTs == nil {
				m.Reason = "function_coverage_incomplete"
				continue
			}
			whole, _ := traceMarkerTreeClip(e.node, owner)
			children := make([]TimeWindow, 0, len(e.children))
			for _, i := range e.children {
				child := tree.entries[i].node
				if child.ActualEndTs == nil {
					m.Reason = "function_coverage_incomplete"
					continue
				}
				children = append(children, TimeWindow{StartTs: child.ActualStartTs, EndTs: *child.ActualEndTs})
			}
			ranges := []TimeWindow{whole}
			if tid == side.Frame.TID && len(delegated) > 0 {
				// The native Workbench measures each retained fragment separately.
				// Both fragments keep the same physical call identity.
				ranges = traceMarkerTreeSubtractChildren(whole, delegated)
			}
			var call *WorkbenchFunctionSymbol
			for _, span := range ranges {
				inclusive := cache.account(e.node, []TimeWindow{span})
				exclusive := cache.account(e.node, traceMarkerTreeSubtractChildren(span, children))
				if inclusive.States.Coverage != "complete" || exclusive.States.Coverage != "complete" {
					m.Reason = "function_coverage_incomplete"
					continue
				}
				if call == nil {
					if m.Breakdown == nil {
						m.Breakdown = &WorkbenchFunctionBreakdown{}
					}
					d := m.Breakdown
					d.CallCount++
					switch {
					case jointTimeNS(*e.node.ActualEndTs) <= side.Frame.StartNS:
						d.BeforeFrame++
					case jointTimeNS(e.node.ActualStartTs) >= side.Frame.EndNS:
						d.AfterFrame++
					default:
						d.OverlappingFrame++
					}
					call = symbols[key][e.node.Name]
					if call == nil {
						call = &WorkbenchFunctionSymbol{Name: e.node.Name, ExampleTID: tid, BeginLine: e.node.StartLine, EndLine: e.node.EndLine}
						symbols[key][e.node.Name] = call
					}
					call.CallCount++
				}
				selfNS := int64(math.Round(exclusive.States.Values.RunningMs * 1e6))
				call.ExclusiveRunningNS += selfNS
				m.ExclusiveRunningNS += selfNS
				m.InclusiveWallNS += jointTimeNS(span.EndTs) - jointTimeNS(span.StartTs)
				m.Calls = append(m.Calls, WorkbenchFunctionCall{TID: tid, Begin: e.node.StartLine, End: e.node.EndLine,
					StartNS: jointTimeNS(span.StartTs), EndNS: jointTimeNS(span.EndTs)})
			}
		}
	}
	for name, m := range out {
		if len(m.Calls) == 0 && m.Reason == "" {
			m.Reason = "function_not_observed"
		}
		if m.Reason != "" {
			m.Breakdown = nil
			continue
		}
		d := m.Breakdown
		d.DistinctSymbols = len(symbols[name])
		for _, symbol := range symbols[name] {
			d.TopSymbols = append(d.TopSymbols, *symbol)
		}
		sort.Slice(d.TopSymbols, func(i, j int) bool {
			a, b := d.TopSymbols[i], d.TopSymbols[j]
			if a.ExclusiveRunningNS != b.ExclusiveRunningNS {
				return a.ExclusiveRunningNS > b.ExclusiveRunningNS
			}
			return a.Name < b.Name
		})
		d.TopSymbols = d.TopSymbols[:min(5, len(d.TopSymbols))]
	}
	return out, ctx.Err()
}
