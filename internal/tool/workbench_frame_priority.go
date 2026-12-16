package tool

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func workbenchPairTarget(req *types.WorkbenchFrameRequest) *types.WorkbenchFrameSide {
	if workbenchWindowReady(req.PairedTarget) && workbenchWindowReady(req.Baseline) &&
		req.PairedTarget.Window.Rule == req.Baseline.Window.Rule {
		return req.PairedTarget
	}
	return &req.Target
}

func workbenchPairedPrioritySemantics(platform string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "aosp":
		return "linux_sched_lower_number_is_higher"
	case "guest":
		return "higher_number_is_higher"
	}
	switch tracequery.NormalizeTracePlatform(platform) {
	case tracequery.TracePlatformAndroid:
		return "linux_sched_lower_number_is_higher"
	case tracequery.TracePlatformHarmony, tracequery.TracePlatformDonghu:
		return "higher_number_is_higher"
	}
	return ""
}

func measureWorkbenchFramePriority(side *types.WorkbenchFrameSide, semantics string, runnableNS int64, runnable []types.WorkbenchFrameRange, events []tracequery.Event) *types.WorkbenchFramePrioritySide {
	type point struct {
		ns          int64
		value, line int
		known       bool
	}
	var points []point
	for _, ev := range events {
		ns := int64(math.Round(ev.Ts * 1e9))
		switch {
		case ev.Type == tracequery.EventSchedSwitch && ev.NextPID == side.Frame.TID:
			points = append(points, point{ns, ev.NextPrio, ev.Line, true})
		case ev.Type == tracequery.EventSchedSwitch && ev.PrevPID == side.Frame.TID:
			points = append(points, point{ns, ev.PrevPrio, ev.Line, true})
		case ev.Type == tracequery.EventPriorityMutation:
			points = append(points, point{ns, ev.WakeePrio, ev.Line, !ev.WakeePrioUnknown})
		}
	}
	type bucket struct {
		duration int64
		lines    map[int]struct{}
	}
	byPriority := make(map[int]bucket)
	var current point
	i := 0
	for _, segment := range runnable {
		for i < len(points) && points[i].ns <= segment.StartNS {
			current = points[i]
			i++
		}
		left := segment.StartNS
		for left < segment.EndNS {
			right := segment.EndNS
			if i < len(points) {
				right = min(right, points[i].ns)
			}
			if current.known && right > left {
				b := byPriority[current.value]
				if b.lines == nil {
					b.lines = make(map[int]struct{})
				}
				b.duration += right - left
				b.lines[current.line] = struct{}{}
				byPriority[current.value] = b
			}
			if right == segment.EndNS {
				break
			}
			left, current = right, points[i]
			i++
		}
	}
	var selected int
	var best bucket
	for value, b := range byPriority {
		if b.duration > best.duration || b.duration == best.duration && value < selected {
			selected, best = value, b
		}
	}
	if best.duration == 0 {
		return nil
	}
	return &types.WorkbenchFramePrioritySide{
		Semantics: semantics, SelectedPriority: selected, SelectedNS: best.duration, RunnableNS: runnableNS,
		TID: side.Frame.TID, Window: side.Window.WorkbenchFrameRange, SourcePath: side.Path, Lines: slices.Sorted(maps.Keys(best.lines)),
	}
}

func workbenchPairedPriorityDifference(target, baseline *types.WorkbenchFrameSide) *types.WorkbenchFramePriorityDifference {
	t, b := target.MeasuredPairedPriority(), baseline.MeasuredPairedPriority()
	if t == nil || b == nil || t.Semantics != b.Semantics || t.SelectedPriority == b.SelectedPriority || t.RunnableNS <= b.RunnableNS {
		return nil
	}
	return &types.WorkbenchFramePriorityDifference{Mechanism: "priority_insufficiency", Target: *t, Baseline: *b, ImpactNS: t.RunnableNS - b.RunnableNS}
}

func workbenchPairedPriorityEvidence(p *types.WorkbenchFramePriorityDifference) string {
	return fmt.Sprintf("Paired window priority_insufficiency: target selected scheduler priority %d, baseline %d, shared encoding %s. Target Runnable %.3f ms minus baseline %.3f ms = +%.3f ms. The selected value on each side is the one observed for the longest Runnable time. This comparison measures an associated difference; a counterfactual saving or a lock owner requires separate evidence.",
		p.Target.SelectedPriority, p.Baseline.SelectedPriority, p.Target.Semantics, float64(p.Target.RunnableNS)/1e6, float64(p.Baseline.RunnableNS)/1e6, float64(p.ImpactNS)/1e6)
}
