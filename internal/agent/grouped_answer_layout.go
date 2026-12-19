package agent

import "github.com/hanchaoqun/codrax/internal/types"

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
	var key, measure bool
	for _, d := range rm.RequestedAnswerDimensions.Dimensions {
		if !d.Required {
			continue
		}
		switch d.Role {
		case types.RequestedAnswerDimensionComparisonAxis:
			key = true
		case types.RequestedAnswerDimensionMemberSet:
			key = key || (d.RuntimeRoster != nil && d.RuntimeRoster.Level == "query_groups")
		case types.RequestedAnswerDimensionObservedValue, types.RequestedAnswerDimensionCount:
			measure = true
		}
	}
	if !key || !measure {
		return ""
	}
	for _, t := range view.RuntimeMeasurementContract.Offer() {
		if !t.SupportsGroupedLayout(rm) {
			continue
		}
		if zh {
			return "同一来源、同一窗口内，若原生分组能回答问题，用同一张分组表（kind=table，runtime_measurement）一次展示分组键和各项量值，勿按各轴拆成多节复抄。同一行的列不可互换；解释只补差异、依据和局限，保留完整组名。仅凭一行的空档不能推断其他组或全局；相同字段不能证明同一对象。图、清单、解释等独立要求仍分别作答。\n"
		}
		return "For a matching source and window, use one grouped table (kind=table, runtime_measurement) for the joint key and measured columns. Do not repeat the rows in sections per axis or swap columns. Explain differences, evidence and limits with the full group key. A gap in one row says nothing about other groups or the whole. Shared fields do not establish identity. Preserve independent requests for diagrams, lists and explanations.\n"
	}
	return ""
}
