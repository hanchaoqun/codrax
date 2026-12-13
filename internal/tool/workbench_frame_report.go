package tool

import (
	"maps"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// WorkbenchFrameReportMeasurements projects the selected sides at their own
// measurement windows. A missing symbol in one top list has no measured delta.
func WorkbenchFrameReportMeasurements(frame *types.WorkbenchFrameResult) *types.AnswerFrameMeasurements {
	if frame == nil || !frame.Selection.Target.Verified {
		return nil
	}
	out := &types.AnswerFrameMeasurements{ReferenceOnly: frame.Selection.Grade == "reference_only", PairedPriority: frame.PairedPriority, PairedDifferences: frame.PairedDifferences}
	positions := make(map[types.AnswerFrameMeasurementKey]int)
	compareTarget, compareBase := -1, -1
	matched := frame.Comparison == "descriptive" || frame.Comparison == "attribution_allowed"
	sides := []struct {
		role string
		s    *types.WorkbenchFrameSide
	}{{"target", &frame.Target}, {"paired_target", frame.PairedTarget}, {"baseline", frame.Baseline}}
	for _, side := range sides {
		s := side.s
		if !workbenchWindowReady(s) || s.Frame == nil || side.role == "baseline" && (frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified) {
			continue
		}
		col := len(out.Scopes)
		scope := types.AnswerFrameMeasurementScope{Role: side.role, Frame: *s.Frame, Window: s.Window.WorkbenchFrameRange, WindowRule: s.Window.Rule, OriginalJankWindow: s.OriginalJankWindow, JankEvent: s.JankEvent, ClosedRunningNS: s.ClosedRunningNS}
		if cpu := s.Metrics["main.running"]; cpu.Coverage == "complete" {
			scope.MainRunningNS = cpu.ValueNS
		}
		out.Scopes = append(out.Scopes, scope)
		if side.role == "baseline" {
			compareBase = col
		} else if side.role == "paired_target" || frame.PairedTarget == nil {
			compareTarget = col
		}
		set := func(key types.AnswerFrameMeasurementKey, cell types.AnswerFrameMeasurementCell) {
			pos, ok := positions[key]
			if !ok {
				pos = len(out.Rows)
				positions[key] = pos
				out.Rows = append(out.Rows, types.AnswerFrameMeasurementRow{AnswerFrameMeasurementKey: key, Cells: make([]*types.AnswerFrameMeasurementCell, len(sides))})
			}
			out.Rows[pos].Cells[col] = &cell
		}
		if d := s.IOIntervalBreakdown(); d != nil && d.Coverage == "complete" {
			total := types.AnswerFrameMeasurementCell{TotalNS: d.TotalNS}
			for _, kind := range []string{types.WorkbenchIOIRQSleep, types.WorkbenchIOMarkedD} {
				summary := d.SummarizeKind(kind, s.Frame.StartNS, s.Frame.EndNS)
				set(types.AnswerFrameMeasurementKey{Kind: kind}, types.AnswerFrameMeasurementCell{Count: summary.Count, TotalNS: summary.TotalNS, OverlapNS: summary.OverlapNS, Sources: summary.Sources})
				total.Count += summary.Count
				total.OverlapNS += summary.OverlapNS
			}
			set(types.AnswerFrameMeasurementKey{Kind: "main.io"}, total)
		}
		groups := workbenchKnownFunctionBreakdowns(s)
		for _, name := range slices.Sorted(maps.Keys(s.Metrics)) {
			group, ok := strings.CutPrefix(name, "function.")
			m := s.Metrics[name]
			if !ok || m.ValueNS == nil || m.Coverage != "complete" || m.Caliber != "exclusive_running" {
				continue
			}
			groupCell := types.AnswerFrameMeasurementCell{TotalNS: *m.ValueNS}
			if breakdown := groups[group].Breakdown; breakdown != nil {
				groupCell.BusinessCalls = &types.AnswerFrameBusinessCalls{Total: breakdown.CallCount, Before: breakdown.BeforeFrame, Overlapping: breakdown.OverlappingFrame, After: breakdown.AfterFrame}
			}
			set(types.AnswerFrameMeasurementKey{Kind: "function", Group: group}, groupCell)
			if breakdown := groups[group].Breakdown; breakdown != nil {
				for _, sym := range breakdown.TopSymbols {
					set(types.AnswerFrameMeasurementKey{Kind: "symbol", Group: group, Symbol: sym.Name}, types.AnswerFrameMeasurementCell{TotalNS: sym.ExclusiveRunningNS})
				}
			}
		}
	}
	if out.PairedPriority == nil && len(out.PairedDifferences) == 0 && len(out.Rows) == 0 && !slices.ContainsFunc(out.Scopes, func(s types.AnswerFrameMeasurementScope) bool {
		return s.WindowRule == types.WorkbenchJankMarkerWindowRule || s.OriginalJankWindow != nil
	}) {
		return nil
	}
	for i := range out.Rows {
		row := &out.Rows[i]
		row.Cells = row.Cells[:len(out.Scopes)]
		if !matched || compareTarget < 0 || compareBase < 0 {
			continue
		}
		left, right := row.Cells[compareTarget], row.Cells[compareBase]
		metric := "main.io"
		if row.Group != "" {
			metric = "function." + row.Group
		}
		d, ok := frame.Deltas[metric]
		if !ok || d.BaselineStatus != "measured" || left == nil || right == nil {
			continue
		}
		row.Delta = &types.AnswerFrameMeasurementCell{Count: left.Count - right.Count, TotalNS: left.TotalNS - right.TotalNS, OverlapNS: left.OverlapNS - right.OverlapNS}
		if l, r := left.BusinessCalls, right.BusinessCalls; l != nil && r != nil {
			row.Delta.BusinessCalls = &types.AnswerFrameBusinessCalls{Total: l.Total - r.Total, Before: l.Before - r.Before, Overlapping: l.Overlapping - r.Overlapping, After: l.After - r.After}
		}
		out.Difference = true
	}
	return out
}
