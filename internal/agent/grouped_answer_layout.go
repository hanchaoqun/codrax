package agent

import (
	"slices"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Investigation intent stores only selectors. Rebind the whole selection
// (including independent rosters) before either listing it or using it for
// layout. Neither the offered population nor a past selection is sufficient.
func investigationRosterSelections(ctx *types.AgentContext, view *types.AnswerSemanticView) []types.AnswerRuntimeMeasurementReceipt {
	if ctx == nil || ctx.Mutable == nil || ctx.AnalysisIR == nil || view == nil {
		return nil
	}
	requested := ctx.Mutable.InvestigationMeasurementMemberSets()
	rm := &ctx.AnalysisIR.RequestModel
	if len(requested) == 0 || !types.RuntimeMeasurementMemberSetDomain(rm, types.BuildRuntimeSourceAnswerAuthoritySnapshotForAgentContext(ctx, types.ObservationLedger{})) {
		return nil
	}
	selected, ok := types.RuntimeMeasurementMemberSetSelections(requested, view.RuntimeMeasurementContract, rm)
	if !ok {
		return nil
	}
	return selected
}

// A group key is a tuple, not a list of independently reportable populations.
// Use the offered producer rows for layout only. A label/axis cannot select
// evidence or pay for a requested dimension. Use the same decision on repair,
// even when only a value (not its grouping axes) was reported missing.
func groupedAnswerLayout(ctx *types.AgentContext, view *types.AnswerSemanticView, zh bool) string {
	if !groupCountSingleWindow(ctx) || view == nil {
		return ""
	}
	rm := &ctx.AnalysisIR.RequestModel
	if !types.RuntimeNativeFactDisplayDomain(rm) || !rm.RequestedAnswerDimensions.Active() {
		return ""
	}
	var key, roster, measure bool
	var untyped []int
	for _, d := range rm.RequestedAnswerDimensions.Dimensions {
		if !d.Required {
			continue
		}
		switch d.Role {
		case types.RequestedAnswerDimensionComparisonAxis:
			key = true
		case types.RequestedAnswerDimensionMemberSet:
			roster = true
			if d.RuntimeRoster == nil {
				untyped = append(untyped, d.Index)
			} else if d.RuntimeRoster.Level == "query_groups" {
				key = true
			}
		case types.RequestedAnswerDimensionObservedValue, types.RequestedAnswerDimensionCount:
			measure = true
		}
	}
	if !measure {
		return ""
	}
	// A per-member table can ask for measurements and limits without
	// naming the grouping key as a separate dimension. In that case only
	// a single current, selected group roster can identify the layout.
	if !key && !roster && rm.Predicates.HasPerMemberTable {
		selected := investigationRosterSelections(ctx, view)
		if len(selected) == 1 && selected[0].BoundTable.SupportsGroupedLayout(rm) {
			return jointTableTeaching(zh)
		}
	}
	if !key && len(untyped) > 0 {
		// Both lanes record explicit table choices. An inspection can
		// suggest layout, not discharge an investigation roster. Keep the
		// bindings independent and never combine their evidence receipts.
		c := view.RuntimeMeasurementContract
		inspected, _ := types.BindInvestigationNativeFactHandoff(ctx.Mutable.AcceptedInvestigationNativeFactHandoff(), c)
		for _, r := range append(investigationRosterSelections(ctx, view), inspected...) {
			if !r.BoundTable.SupportsGroupedLayout(rm) {
				continue
			}
			for _, index := range c.NativeDisplayDimensionsForSelector(r.ObservationID, r.View) {
				if slices.Contains(untyped, index) {
					return jointTableTeaching(zh)
				}
			}
		}
	}
	if key {
		for _, t := range view.RuntimeMeasurementContract.Offer() {
			if t.SupportsGroupedLayout(rm) {
				return jointTableTeaching(zh)
			}
		}
	}
	return ""
}

// A required summary is not necessarily the only visible answer. A
// bounded, observation-only request may also have native detail tables.
// Use this for authoring guidance only, never for choosing a table,
// satisfying a dimension, or changing a patch or evidence authority.
func nativeDetailLayout(ctx *types.AgentContext, view *types.AnswerSemanticView) bool {
	if ctx == nil || ctx.AnalysisIR == nil || view == nil || view.Family != types.QFGeneric || view.RuntimeMeasurementContract == nil {
		return false
	}
	rm := &ctx.AnalysisIR.RequestModel
	if rm.RuntimeQuestionProfile == nil || rm.RuntimeQuestionProfile.Scope != types.RuntimeQuestionScopeBoundedFactSet ||
		!types.RuntimeNativeFactDisplayDomain(rm) || !runtimeObservationOnlyForAnswerDoc(ctx) {
		return false
	}
	for _, t := range view.RuntimeMeasurementContract.Offer() {
		if len(t.Rows) > 0 && t.View.IsValid() && t.View != types.RuntimeMeasurementSummary {
			return true
		}
	}
	return false
}

func jointTableTeaching(zh bool) string {
	if zh {
		return "同一来源、同一窗口内，用同一张分组表（kind=table，runtime_measurement）一次展示联合分组键和对应量值，不按各轴拆节复抄。摘要只写有范围的简短结论，不重列数值。逐组解释只补差异、依据和局限，保留完整组名；一行的空档或小计不代表全局，字段相同不能判断是否为同一对象。图、清单等独立要求仍分别作答。\n"
	}
	return "For one source and window, use one grouped table (kind=table, runtime_measurement) for joint keys and values. Do not repeat rows per axis. Keep the summary brief and scoped, without relisting numbers. Explain differences, evidence and limits by full group key. A local gap or subtotal is not global; shared fields prove neither identity nor independence. Preserve separate requests for diagrams and lists.\n"
}
