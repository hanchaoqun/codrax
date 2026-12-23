package types

import "testing"

func TestHMC453AnswerPlanDimensionSnapshot(t *testing.T) {
	for _, entry := range []string{"agent", "bus"} {
		t.Run(entry, func(t *testing.T) {
			p := &RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Dimensions: []RequestedAnswerDimension{
				{Index: 1, Label: "group", Required: true, Role: RequestedAnswerDimensionMemberSet,
					RuntimeRoster: &RuntimeRosterRequest{ParentGroup: map[string]string{"layer": "rq"}}},
				{Index: 2, Label: "count", Required: true, Role: RequestedAnswerDimensionCount,
					RuntimeGroupMetric: &RuntimeGroupMetricRequest{Metric: RuntimeIssueCount, RosterIndex: 1}},
			}}
			ir := &AnalysisIR{RequestModel: RequestModel{RequestedAnswerDimensions: p}}
			a, b := &AgentContext{AnalysisIR: ir}, &BusContext{AnalysisIR: ir}
			read := func() [][]RequestedAnswerDimension {
				if entry == "agent" {
					return [][]RequestedAnswerDimension{BuildAnswerSurfacePlanForAgentContext(a).RequestedAnswerDimensions,
						BuildAnswerSemanticViewForAgentContext(a).Presentation.RequestedDimensions}
				}
				return [][]RequestedAnswerDimension{BuildAnswerSurfacePlanForBusContext(b).RequestedAnswerDimensions,
					BuildAnswerSemanticViewForBusContext(b).Presentation.RequestedDimensions}
			}
			for _, d := range read() {
				d[0].RuntimeRoster.ParentGroup["layer"] = "other"
				d[1].RuntimeGroupMetric.Metric = "other"
				d[1].Label = "other"
			}
			for _, d := range append(read(), p.Dimensions) {
				if d[0].RuntimeRoster.ParentGroup["layer"] != "rq" || d[1].RuntimeGroupMetric.Metric != RuntimeIssueCount || d[1].Label != "count" {
					t.Fatal("caller mutated the request or cached dimensions")
				}
			}
			first := read()
			p.Dimensions[1].RuntimeGroupMetric.Metric = RuntimeAcceptedPairCount
			for i, d := range read() {
				if first[i][1].RuntimeGroupMetric.Metric != RuntimeIssueCount || d[1].RuntimeGroupMetric.Metric != RuntimeAcceptedPairCount {
					t.Fatal("old and current requests shared a metric")
				}
			}
			p.IsDimensionedAnswer = false
			for _, d := range read() {
				if len(d) != 0 {
					t.Fatal("withdrawn dimensions survived")
				}
			}
		})
	}
}
