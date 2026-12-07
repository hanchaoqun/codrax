package tool

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A completion gate owns the exact frame coordinates. Acquire any still
// missing full-frame accounts through the same sealed pair producer that the
// gate consumes, so the model does not have to vary window_stats parameters.
func acquireMissingFrameCompletionCoverage(ctx *types.BusContext) {
	if ctx.PipelineStage != types.StageExplore || ctx.AnalysisIR == nil || contextFromBus(ctx).Err() != nil {
		return
	}
	request := &ctx.AnalysisIR.RequestModel
	if _, paired := request.RequestedTraceFramePair(); !paired {
		return
	}
	catalog := types.BuildRuntimeComparisonCatalog(ctx)
	pair, unavailable, active := catalog.FramePairState()
	if !active {
		return
	}
	operands := catalog.FrameWindowOperands(pair)
	sides := map[string]any{}
	for i, side := range request.RuntimeArtifactScopeProfile.Comparison.Sides() {
		anchor := [2]types.TraceFrameAnchor{pair.Baseline, pair.Current}[i]
		if operands[i] != "" || unavailable[i] || !anchor.HasWindow() {
			continue
		}
		lo, hi := anchor.Seconds()
		sides[[2]string{"baseline", "current"}[i]] = map[string]any{
			"source": "path", "path": side.Path, "view": "window_stats",
			"pid": anchor.TID, "time_start": lo, "time_end": hi,
		}
	}
	if len(sides) == 0 {
		return
	}
	params, _ := json.Marshal(map[string]any{"comparison": sides})
	const memo = "frame_completion_coverage_attempt"
	if _, attempted := ctx.Mutable.ToolResultMemo(memo, string(params)); attempted {
		return
	}
	query := &TraceQuery{}
	result, err := query.Execute(ctx, params)
	if err == nil && contextFromBus(ctx).Err() == nil {
		ctx.Mutable.StoreToolResultMemo(memo, string(params), result)
		if result.Success {
			ctx.Mutable.AppendDispatchToolResult(result)
		}
	}
}

// Only producer-bound frame state measurements elect the automatic handoff.
// Additional model addresses survive only when they seal against the same
// current frame's native table. An invalid address supplies no support.
func bindFrameCompletionHandoff(h *types.InvestigationNativeFactHandoff, catalog *types.RuntimeComparisonCatalog, ids [2]string, contract *types.RuntimeMeasurementContract, request *types.RequestModel) bool {
	tables := make(map[string]types.RuntimeMeasurementTable)
	choices := contract.Choices()
	for _, table := range choices {
		if table.EventData == nil && catalog.HasFramePairObservation(table.ObservationID) {
			tables[table.ObservationID+"|"+string(table.View)] = table
		}
	}
	var receipts []types.AnswerRuntimeMeasurementReceipt
	seen := make(map[string]bool)
	for _, id := range ids {
		var selected types.AnswerRuntimeMeasurementReceipt
		for _, table := range choices {
			r := types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View}
			if _, ok := tables[NativeFactMeasurementRef(r)]; !ok || !catalog.SameFrameObservationQuery(id, table.ObservationID) {
				continue
			}
			if selected.ObservationID == "" || selected.ObservationID != id && table.ObservationID == id ||
				(selected.ObservationID == id) == (table.ObservationID == id) && table.View == types.RuntimeMeasurementSummary && selected.View != table.View {
				selected = r
			}
		}
		if selected.ObservationID == "" {
			return false
		}
		receipts = append(receipts, selected)
		seen[NativeFactMeasurementRef(selected)] = true
	}
	bound := h.Clone()
	bound.RuntimeMeasurements = receipts
	for i := range bound.InterpretationUnits {
		unit := &bound.InterpretationUnits[i]
		original := len(unit.NativeRefs)
		unitRefs := make(map[string]bool)
		unit.NativeRefs = slices.DeleteFunc(unit.NativeRefs, func(ref types.InvestigationNativeRowReference) bool {
			key := ref.ObservationID + "|" + string(ref.View)
			table, found := tables[key]
			_, native := table.NativeSourceTitleBasis()
			if !found || !native || unitRefs[key] || slices.ContainsFunc(ref.RowIndices, func(row int) bool { return row < 0 || row >= len(table.Rows) }) {
				return true
			}
			if !seen[key] && len(bound.RuntimeMeasurements) == 16 {
				return true
			}
			if !seen[key] {
				bound.RuntimeMeasurements = append(bound.RuntimeMeasurements, types.AnswerRuntimeMeasurementReceipt{ObservationID: ref.ObservationID, View: ref.View})
				seen[key] = true
			}
			unitRefs[key] = true
			return false
		})
		unit.SupportRefs = slices.DeleteFunc(unit.SupportRefs, catalog.IsOutsideFramePair)
		if len(unit.NativeRefs) < original && len(unit.Boundaries) < 8 {
			unit.Boundaries = append(unit.Boundaries, "An unverified row reference was omitted.")
		}
	}
	if ok, _ := types.SealInvestigationNativeRowReferences(bound, contract); !ok {
		return false
	}
	if !types.SealPreparedFrameAnswerDisplay(bound, request, contract) {
		return false
	}
	*h = *bound
	return true
}

func traceFramePairCompletionFailure(ctx *types.BusContext, handoff *types.InvestigationNativeFactHandoff, absenceJustification string, missingSides ...string) *types.ToolResult {
	if ctx == nil || ctx.AnalysisIR == nil {
		return nil
	}
	if _, paired := ctx.AnalysisIR.RequestModel.RequestedTraceFramePair(); !paired {
		return nil
	}
	catalog := types.BuildRuntimeComparisonCatalog(ctx)
	pair, unavailable, active := catalog.FramePairState()
	if !active {
		return nil
	}
	operands := catalog.FrameWindowOperands(pair)
	var gaps []string
	var targets []types.ToolRepairTarget
	for i, side := range ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile.Comparison.Sides() {
		role := [...]string{"baseline", "current"}[i]
		if operands[i] != "" || unavailable[i] && absenceJustification != "" && slices.Contains(missingSides, role) {
			continue
		}
		anchor := [...]types.TraceFrameAnchor{pair.Baseline, pair.Current}[i]
		action := "Resolve the native frame selector before measuring this side."
		if unavailable[i] {
			action = fmt.Sprintf("The exact scheduler-state account for %s is unavailable. Name this side in missing_frame_measurement_sides and disclose the gap in absence_justification.", anchor)
		} else if anchor.HasWindow() {
			action = fmt.Sprintf("No complete scheduler-state account is registered for %s on this capture. Use these exact bounds for window_stats. Marker or business-span coverage is a separate measurement.", anchor)
		}
		gaps = append(gaps, role+": "+action)
		targets = append(targets, types.ToolRepairTarget{File: side.Path, Action: action})
	}
	if handoff != nil {
		invalid := make(map[string]bool)
		for _, measurement := range handoff.RuntimeMeasurements {
			if !catalog.HasFramePairObservation(measurement.ObservationID) {
				invalid[measurement.ObservationID] = true
			}
		}
		for _, measurement := range handoff.AnswerDisplay {
			if !catalog.HasFramePairObservation(measurement.ObservationID) {
				invalid[measurement.ObservationID] = true
			}
		}
		for _, unit := range handoff.InterpretationUnits {
			for _, id := range unit.SupportRefs {
				if catalog.IsOutsideFramePair(id) {
					invalid[id] = true
				}
			}
		}
		for _, id := range slices.Sorted(maps.Keys(invalid)) {
			gaps = append(gaps, "Evidence reference outside the locked frame windows: "+id+". Select a same-side, in-window reference.")
		}
	}
	if len(gaps) == 0 {
		return nil
	}
	hint := "Frame pair closure is missing native coverage. Keep covered evidence and repair only the listed side(s). " + strings.Join(gaps, " ")
	return &types.ToolResult{ToolName: "emit_investigation_complete", Summary: hint, Timestamp: time.Now(),
		Repair: &types.ToolRepair{Code: "trace_frame_pair_coverage", Hint: hint, Targets: targets}}
}
