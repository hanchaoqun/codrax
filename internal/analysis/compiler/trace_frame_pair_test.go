package compiler

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/analysis/budget"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestTraceFramePairKeepsIndependentQuestion(t *testing.T) {
	rm := types.RequestModel{
		RawRequest: "目标帧 doFrame 1689：线程号 56888，时间范围 [2494620186000, 2495035388000) ns。\n基线帧 Choreographer#doFrame 1812：线程号 64884，时间范围 [2669830907000, 2670160437000) ns。",
		Scenario:   types.ScenarioRootCause,
		RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{Comparison: &types.RuntimeArtifactComparisonScope{
			Baseline: types.RuntimeArtifactComparisonSide{Path: "baseline.ftrace", RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: "baseline.ftrace"}},
			Current:  types.RuntimeArtifactComparisonSide{Path: "target.ftrace", RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: "target.ftrace"}},
		}},
		ExternalObservationPolicy: &types.ExternalObservationPolicy{
			CurrentSourceMode: types.ExternalObservationCurrentSourceExclude,
			ExclusionKind:     types.ExternalObservationSourceExclusionExplicitUserBoundary,
			SourceQuotes:      []string{"Trace only"},
		},
		SubTopics: []types.SubTopic{
			{Summary: "current behavior", FramePairRole: "current"},
			{Summary: "baseline behavior", FramePairRole: "baseline"},
			{Summary: "blocking time difference", FramePairRole: "difference"},
			{Summary: "supported relations and remaining unknowns"},
			{Summary: "independent question about another frame", Scopes: []string{"target.ftrace"}},
		},
	}
	var evidence []types.TaskNode
	for _, n := range Compile(rm, budget.BudgetSignals{}).TaskGraph.Nodes {
		if n.Type == types.NodeEvidence {
			evidence = append(evidence, n)
		}
	}
	if len(evidence) != 2 || !evidence[0].TraceFramePair || evidence[1].TraceFramePair || evidence[1].Objective != rm.SubTopics[4].Summary {
		t.Fatalf("evidence nodes = %+v", evidence)
	}
	for _, topic := range rm.SubTopics[:4] {
		if !strings.Contains(evidence[0].Objective, topic.Summary) {
			t.Fatalf("lost paired question %q", topic.Summary)
		}
	}
}
