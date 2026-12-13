package tracequery

import (
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func frameOperationKind(span TraceSpanSummary) string {
	switch span.Name {
	case "driver_compile_shader", "draw":
		return span.Name
	case "layout", "measure", "inflate", "animation", "input", "Record View#draw()", "flush commands", "flush layers", "FillRectOp", "AtlasTextOp", "CircularRRectOp", "CircleOp", "TextureOp", "Clear", "DrawPathOp", "DrawVerticesOp", "PathOp", "GrFillRectOp", "eglSwapBuffersWithDamageKHR":
		return span.Name
	}
	if strings.HasPrefix(span.Name, "drawLayer ") {
		return "drawLayer"
	}
	if span.SemanticClass == "shader_compile" {
		if span.Subcategory == "shader_cache_hit" || span.Subcategory == "shader_cache_miss" {
			return span.Subcategory
		}
		return "shader_compile"
	}
	return span.SemanticClass
}

// FindSpanWindows supplies closed markers in start order. Track their physical
// nesting so a cache lookup on a sibling or another thread cannot qualify.
func frameOperations(spans []TraceSpanSummary, root TraceSpanSummary, states []Interval, renderer bool) []types.TraceFrameOperation {
	type group struct {
		op                types.TraceFrameOperation
		windows, children []foldInterval
	}
	groups := map[string]*group{}
	var stack []TraceSpanSummary
	for _, s := range spans {
		if s.Kind != "sync" || s.SourcePath != root.SourcePath || s.Thread.PID != root.Thread.PID || s.StartLine <= root.StartLine || s.EndLine >= root.EndLine || s.EndTs <= s.StartTs {
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1].EndLine < s.StartLine {
			stack = stack[:len(stack)-1]
		}
		interval := foldInterval{start: s.StartTs, end: s.EndTs}
		kind := frameOperationKind(s)
		if len(stack) > 0 {
			parent := stack[len(stack)-1]
			if g := groups[frameOperationKind(parent)]; g != nil {
				g.children = append(g.children, interval)
			}
			if shaderCacheChildNameIsEvidence(s.Name) {
				if outcome, ambiguous := traceSpanShaderCacheOutcome(s.Name); !ambiguous && outcome == "cache_hit" {
					for i := len(stack) - 1; i >= 0; i-- {
						if stack[i].SemanticClass == "shader_compile" {
							if stack[i].Subcategory == "shader_cache_hit" {
								kind = "cache_hit"
							}
							break
						}
					}
				}
			}
		}
		// Report a containing operation only when it holds every occurrence.
		within := ""
		if kind != "" {
			for i := len(stack) - 1; i >= 0; i-- {
				if k := frameOperationKind(stack[i]); k != "" && k != kind {
					within = k
					break
				}
			}
		}
		stack = append(stack, s)
		if kind == "" {
			continue
		}
		g := groups[kind]
		if g == nil {
			g = &group{op: types.TraceFrameOperation{Kind: kind, Within: within}}
			groups[kind] = g
		} else if g.op.Within != within {
			g.op.Within = ""
		}
		g.windows = append(g.windows, interval)
		g.op.Count++
		if s.EndTs-s.StartTs > g.op.Example.EndTs-g.op.Example.StartTs {
			g.op.Example = jointSpan(s)
			g.op.Largest = s.Name
		}
	}
	var running, sleep, blocked []foldInterval
	for _, state := range states {
		w := foldInterval{start: state.StartTs, end: state.EndTs}
		switch state.State {
		case StateRunning:
			running = append(running, w)
		case StateSSleep:
			sleep = append(sleep, w)
		case StateDSleep, StateIOWait:
			blocked = append(blocked, w)
		}
	}
	var ops []types.TraceFrameOperation
	for _, g := range groups {
		windows := foldIntervalUnion(g.windows)
		for _, w := range windows {
			g.op.WallMs += (w.end - w.start) * 1000
		}
		g.op.RunningMs = foldIntervalIntersectionMs(windows, running)
		g.op.SleepMs = foldIntervalIntersectionMs(windows, sleep)
		g.op.BlockedMs = foldIntervalIntersectionMs(windows, blocked)
		if !renderer {
			self := foldIntervalSubtract(windows, foldIntervalUnion(g.children))
			g.op.SelfRunningMs = foldIntervalIntersectionMs(self, running)
		}
		ops = append(ops, g.op)
	}
	sort.Slice(ops, func(i, j int) bool {
		if ops[i].WallMs == ops[j].WallMs {
			return ops[i].Example.LineStart < ops[j].Example.LineStart
		}
		return ops[i].WallMs > ops[j].WallMs
	})
	return ops
}

// Include short waits that disappear from the single long-wait diagnosis.
// Spans are ordered by start. Keep only closed markers on this frame thread.
func framePhaseWaits(spans []TraceSpanSummary, frame TraceSpanSummary, renderTID int, states []Interval, wakes map[int]*Event) []types.TracePhaseWait {
	var rows []types.TracePhaseWait
	var active []TraceSpanSummary
	for _, state := range states {
		if !binderInventorySleep(state) || state.StartTs < frame.StartTs || state.EndTs > frame.EndTs || state.WindowClamped() {
			continue
		}
		for len(spans) > 0 && spans[0].StartTs <= state.StartTs {
			s := spans[0]
			spans = spans[1:]
			if s.Kind == "sync" && s.SourcePath == frame.SourcePath && s.Thread.PID == frame.Thread.PID && s.StartLine > frame.StartLine && s.EndLine < frame.EndLine && s.EndTs >= state.EndTs {
				active = append(active, s)
			}
		}
		row := types.TracePhaseWait{State: string(state.State), Wait: types.ObservationSpan{StartTs: state.StartTs, EndTs: state.EndTs, LineStart: state.StartLine, LineEnd: state.EndLine}}
		for len(active) > 0 && active[len(active)-1].EndTs < state.EndTs {
			active = active[:len(active)-1]
		}
		for _, s := range active {
			if s.EndTs < state.EndTs {
				continue
			}
			if k := frameOperationKind(s); k != "" {
				row.Phase = k
			}
			if call, ok := transactSpanInterface(s.Name); ok {
				row.Kind, row.Object, row.MarkerLine = "transact", call, s.StartLine
			} else if lock, ok := parseLockContentionPayload(s.Name); ok {
				object := firstNonEmpty(lock.WaitObject, lock.BlockingFromSite)
				if object != "" {
					row.Kind, row.Object, row.MarkerLine = "lock", object, s.StartLine
				}
			}
		}
		if ev := wakes[firstPositive(state.WakeupLine, state.EndLine)]; ev != nil && ev.Ts == state.EndTs {
			row.Waker = types.RuntimeWakeupThread{PID: ev.PID, Comm: ev.Comm, TGID: ev.TGID}
			row.Wait.LineEnd = ev.Line
			if row.Kind == "" && ev.PID == renderTID {
				row.Kind = "render_wake"
				row.Object = "RenderThread"
			}
		}
		if row.Kind != "" {
			rows = append(rows, row)
		}
	}
	return rows
}

// Match a waker's own monitor spans strictly inside the corresponding wait.
// The marker duration is not an extra component of frame wall time.
func bindFrameWakerLocks(rows []types.TracePhaseWait, spans []TraceSpanSummary, source string) {
	byThread := map[int][]int{}
	for i, r := range rows {
		if r.Waker.PID > 0 {
			byThread[r.Waker.PID] = append(byThread[r.Waker.PID], i)
		}
	}
	for _, s := range spans {
		targets := byThread[s.Thread.PID]
		if len(targets) == 0 || s.Kind != "sync" || s.SourcePath != source || s.EndTs <= s.StartTs {
			continue
		}
		lock, ok := parseLockContentionPayload(s.Name)
		if !ok || lock.Owner.Comm == "" || lock.OwnerAbsent {
			continue
		}
		for _, i := range targets {
			r := &rows[i]
			if s.StartLine > r.Wait.LineStart && s.EndLine < r.Wait.LineEnd && s.StartTs >= r.Wait.StartTs && s.EndTs <= r.Wait.EndTs {
				r.WakerLocks = append(r.WakerLocks, types.TraceWakerLock{Span: jointSpan(s), Owner: lock.Owner.Comm, Site: lock.BlockingFromSite})
				break
			}
		}
	}
}
