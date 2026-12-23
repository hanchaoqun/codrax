package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC453GroupMetricHandoff(t *testing.T) {
	ctx := queryMembersHMC402(t, "")
	rm := &ctx.AnalysisIR.RequestModel
	parent := types.RequestedAnswerDimension{Index: 7, Label: "groups", Required: true, Role: types.RequestedAnswerDimensionMemberSet,
		RuntimeRoster: &types.RuntimeRosterRequest{Level: "query_groups", PopulationID: types.RuntimeIOInFlightGroupsPredicate}}
	metrics := []struct{ id, en, zh string }{
		{types.RuntimeIssueCount, "all starts inside", "窗内全部发起"},
		{types.RuntimePairedStartsInWindow, "matched starts inside", "窗内发起且获配"},
		{types.RuntimeAcceptedPairCount, "intersecting pairs", "与窗口相交的配对"},
	}
	for _, metric := range metrics {
		count := types.RequestedAnswerDimension{Index: 8, Label: "quantity", Required: true, Role: types.RequestedAnswerDimensionCount,
			RuntimeGroupMetric: &types.RuntimeGroupMetricRequest{RosterIndex: parent.Index, Metric: metric.id}}
		rm.RequestedAnswerDimensions = &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Confidence: 1,
			Dimensions: []types.RequestedAnswerDimension{parent, count}}
		ctx.Mutable.SetRequestModel(*rm)
		before := string(hmc218CausalProjection(t, ctx))
		for lang, want := range map[string]string{"en": metric.en, "zh": metric.zh} {
			ctx.Language = lang
			for stage, msg := range map[string]string{
				"first":  renderAnswerDocRequestedAnswerDimensions(ctx),
				"repair": requestedAnswerDimensionCoverageHint(ctx, []types.RequestedAnswerDimension{count}, lang),
			} {
				if strings.Count(msg, want) != 1 || !strings.Contains(msg, "view=members") ||
					!strings.Contains(msg, "7") || strings.Contains(msg, "requested_dimension_indices:[8]") {
					t.Errorf("%s %s %s: lost typed count or owner", stage, lang, metric.id)
				}
			}
		}
		if string(hmc218CausalProjection(t, ctx)) != before {
			t.Fatal("count guidance changed causal projection")
		}
	}
}
