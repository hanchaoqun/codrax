package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC455IOGroupPopulationsPublic(t *testing.T) {
	var node any
	if err := json.Unmarshal((&tool.EmitAnalysis{}).Parameters(), &node); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"properties", "requested_answer_dimensions", "properties", "dimensions", "items", "properties", "runtime_group_metric"} {
		node = node.(map[string]any)[key]
	}
	field := node.(map[string]any)
	enum := field["properties"].(map[string]any)["metric"].(map[string]any)["enum"].([]any)
	if !slices.Equal(enum, []any{"issue_count", "paired_starts_in_window", "accepted_pair_count"}) {
		t.Errorf("count choices disagree with population order: %v", enum)
	}
	catalog, err := tracequery.TraceCapabilities("window_stats", true)
	if err != nil {
		t.Fatal(err)
	}
	var group string
	for _, m := range catalog.Metrics {
		for _, o := range m.Outputs {
			if slices.Contains(o.Fields, "paired_starts_in_window") {
				if o.Section != "window_stats.io_inflight.groups" || o.Unit != "count" {
					t.Fatalf("matched starts assigned to wrong population: %v", o)
				}
				group = o.Caliber
			}
		}
	}
	for name, text := range map[string]string{"catalog": group, "analysis": field["description"].(string), "skill": skill.RenderTraceQueryViewMatrix(), "tool": (&tool.TraceQuery{}).Description()} {
		if !strings.Contains(text, "both_inside + issue_only") || !strings.Contains(text, "[start,end)") {
			t.Errorf("%s: lacks matched subset or window policy", name)
		}
	}
}

func TestHMC455IOGroupLegendIndependentOfDimensionOrder(t *testing.T) {
	ctx := queryMembersHMC402(t, "")
	rm := &ctx.AnalysisIR.RequestModel
	dims := []types.RequestedAnswerDimension{{Index: 7, Label: "groups", Required: true, Role: types.RequestedAnswerDimensionMemberSet,
		RuntimeRoster: &types.RuntimeRosterRequest{Level: "query_groups", PopulationID: types.RuntimeIOInFlightGroupsPredicate}}}
	for i, name := range []string{types.RuntimeAcceptedPairCount, types.RuntimePairedStartsInWindow, types.RuntimeIssueCount} {
		dims = append(dims, types.RequestedAnswerDimension{Index: 8 + i, Label: "quantity", Required: true, Role: types.RequestedAnswerDimensionCount,
			RuntimeGroupMetric: &types.RuntimeGroupMetricRequest{RosterIndex: 7, Metric: name}})
	}
	rm.RequestedAnswerDimensions = &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Confidence: 1, Dimensions: dims}
	ctx.Mutable.SetRequestModel(*rm)
	for lang, terms := range map[string][]string{"en": {"all starts inside", "matched starts inside", "intersecting pairs"}, "zh": {"窗内全部发起", "窗内发起且获配", "与窗口相交的配对"}} {
		ctx.Language = lang
		for stage, msg := range map[string]string{"first": renderAnswerDocRequestedAnswerDimensions(ctx), "repair": requestedAnswerDimensionCoverageHint(ctx, dims[1:2], lang)} {
			last := -1
			for _, term := range terms {
				if strings.Count(msg, term) != 1 || strings.Index(msg, term) <= last {
					t.Errorf("%s/%s: missing, repeated or label-ordered %s", lang, stage, term)
				}
				last = strings.Index(msg, term)
			}
		}
	}
}
