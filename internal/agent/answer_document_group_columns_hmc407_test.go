package agent

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC407GroupColumnAdvisoryScope(t *testing.T) {
	count := types.RequestedAnswerDimension{Index: 1, Label: "starts", Required: true, Role: types.RequestedAnswerDimensionCount,
		RuntimeGroupMetric: &types.RuntimeGroupMetricRequest{RosterIndex: 2, Metric: types.RuntimeIssueCount}}
	roster := types.RequestedAnswerDimension{Index: 2, Label: "rows", Required: true, Role: types.RequestedAnswerDimensionMemberSet,
		RuntimeRoster: &types.RuntimeRosterRequest{Level: "query_groups", PopulationID: types.RuntimeIOInFlightGroupsPredicate}}
	start, end := 1.0, 2.0
	window := types.RuntimeArtifactTimeWindow{TimeStart: &start, TimeEnd: &end, SourceQuote: "1..2"}
	for name, scope := range map[string]*types.RuntimeArtifactScopeProfile{
		"none":       nil,
		"full":       {RequestedScope: types.RuntimeArtifactScopeFullArtifact},
		"multiple":   {RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeWindows: []types.RuntimeArtifactTimeWindow{window, window}},
		"comparison": {RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeWindows: []types.RuntimeArtifactTimeWindow{window}, Comparison: &types.RuntimeArtifactComparisonScope{}},
		"single":     {RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeWindows: []types.RuntimeArtifactTimeWindow{window}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := &types.AgentContext{Language: "en", AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
				RuntimeArtifactScopeProfile: scope,
				RequestedAnswerDimensions:   &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Dimensions: []types.RequestedAnswerDimension{count, roster}},
			}}}
			want := name == "single"
			if got := renderAnswerDocRequestedAnswerDimensions(ctx); !strings.Contains(got, "starts") || strings.Contains(got, "same-window") != want {
				t.Error("retain the request without offering an inapplicable single-window binding")
			}
			if hint := requestedAnswerDimensionCoverageHint(ctx, []types.RequestedAnswerDimension{count}, "en"); (hint != "") != want {
				t.Errorf("inapplicable patch: %s", hint)
			}
			if hint := requestedAnswerDimensionCoverageHint(ctx, []types.RequestedAnswerDimension{count, roster}, "en"); !strings.Contains(hint, "rows") {
				t.Error("lost independent roster obligation")
			}
		})
	}
}

func TestHMC407GroupColumnRequiresCurrentParent(t *testing.T) {
	file, err := filepath.Abs("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	start, end := 1.0, 1.01
	file, err = filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"starts", "pairs", "untyped", "wrong_parent", "unselected", "unknown_roster", "wrong_window", "source_owned", "wire_copy", "competing_source", "distribution"} {
		t.Run(mode, func(t *testing.T) {
			var counts types.RequestedAnswerDimension
			metric := "issue_count"
			if mode == "pairs" {
				metric = "accepted_pair_count"
			}
			parent := 6
			if mode == "wrong_parent" {
				parent = 3
			}
			payload := map[string]any{"required": true, "index": 5, "role": "count", "label": "requested quantity"}
			if mode != "untyped" {
				payload["runtime_group_metric"] = map[string]any{"roster_index": parent, "metric": metric}
			}
			buf, _ := json.Marshal(payload)
			if err := json.Unmarshal(buf, &counts); err != nil {
				t.Fatal(err)
			}
			roster := types.RequestedAnswerDimension{Required: true, Index: 6, Role: types.RequestedAnswerDimensionMemberSet, Label: "rows",
				RuntimeRoster: &types.RuntimeRosterRequest{Level: "query_groups", PopulationID: types.RuntimeIOInFlightGroupsPredicate}}
			if mode == "unknown_roster" {
				roster.RuntimeRoster = nil
			}
			rm := types.RequestModel{Intent: types.IntentExplain, PerfTrace: &types.PerfBundle{},
				RequestedAnswerDimensions:   &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Confidence: 1, Dimensions: []types.RequestedAnswerDimension{counts, roster}},
				RuntimeQuestionProfile:      &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet},
				RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "1..1.01"}}
			if mode == "source_owned" {
				rm.AnalyzerHints.RequiredFileHints = []types.RequiredFileHint{{Path: "other.go", RequestedDimensionIndices: []int{5}}}
			}
			if mode == "wrong_window" {
				later := 1.02
				rm.RuntimeArtifactScopeProfile.TimeEnd = &later
			}
			mu := types.NewMutableState("group facts")
			mu.SetRequestModel(rm)
			ctx := &types.AgentContext{RepoRoot: filepath.Dir(file), WorkDir: t.TempDir(), Mutable: mu, AnalysisIR: &types.AnalysisIR{RequestModel: rm}, AgentName: types.AgentFinalizer, Stage: types.StageFinalize,
				RuntimeArtifactPreflight: types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: file, Carrier: "attachment"}}}}
			if mode == "competing_source" {
				ctx.RuntimeArtifactPreflight.Artifacts = append(ctx.RuntimeArtifactPreflight.Artifacts, types.RuntimeArtifactPreflightArtifact{Kind: "trace", Source: file + ".other", Carrier: "attachment"})
			}
			query, _ := json.Marshal(map[string]any{"source": "path", "path": file, "view": "window_stats", "time_start": start, "time_end": end})
			r, e := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), query)
			if e != nil || !r.Success {
				t.Fatal(e, r.Summary)
			}
			if mode == "wire_copy" {
				wire, _ := json.Marshal(r.Observations)
				r.Observations = nil
				if err := json.Unmarshal(wire, &r.Observations); err != nil {
					t.Fatal(err)
				}
			}
			mu.AppendDispatchToolResult(r)
			mu.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: mu.DispatchToolResults()})
			c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
			var selector types.AnswerRuntimeMeasurementReceipt
			for _, v := range c.Choices() {
				if v.MemberSet != nil && v.MemberSet.PopulationID == types.RuntimeIOInFlightGroupsPredicate {
					selector = types.AnswerRuntimeMeasurementReceipt{ObservationID: v.ObservationID, View: v.View}
					if mode == "distribution" {
						selector.View = types.RuntimeMeasurementDistribution
					}
				}
			}
			if !types.BindRuntimeMeasurementReceipt(&selector, c) {
				t.Fatal("missing native roster")
			}
			block := types.AnswerBlock{Kind: types.BlockTable, RuntimeMeasurement: &selector, RequestedDimensionIndices: []int{6}}
			if mode == "unselected" {
				block.RequestedDimensionIndices = nil
			}
			doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Kind: types.BlockSummary, Text: "Results."}, block}}
			want := mode == "starts" || mode == "pairs"
			if got := requestedDimensionCoveredByTypedDocumentShape(ctx, counts, doc); got != want {
				t.Fatalf("count coverage got %t want %t; native=%t selected=%v", got, want, selector.BoundTable.HasNativeMeasurementFacts(), c.NativeDisplayDimensionChoices())
			}
			if want && len(missingRequestedAnswerDimensionsInDocument(ctx, doc)) != 0 {
				t.Fatal("native columns still request a redundant rewrite")
			}
			if want {
				block.ID = "groups"
				orderRM := rm
				orderRM.RequestedAnswerDimensions = &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Confidence: 1,
					Dimensions: []types.RequestedAnswerDimension{counts, roster, {Index: 7, Label: "limit", Role: types.RequestedAnswerDimensionBoundary, Required: true}}}
				orderCtx := &types.AgentContext{AnalysisIR: &types.AnalysisIR{RequestModel: orderRM}}
				ordered := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{block,
					{ID: "limit", Kind: types.BlockCaveat, Text: "limit"}, {ID: "unrelated", Kind: types.BlockScalar, Text: "7"}}}
				if v, ok := requestedAnswerDimensionOrderViolationInDocument(orderCtx, ordered); ok {
					t.Errorf("unrelated scalar is not a group count: %+v", v)
				}
				column, ok := c.Clone().GroupCountColumn(&rm, counts, block)
				expected := 9 // 0-based: starts, not paired starts or completions.
				if mode == "pairs" {
					expected = 8
				}
				if !ok || column != expected {
					t.Fatalf("wrong column for %s: %d %v", mode, column, ok)
				}
				altered := block
				altered.RuntimeMeasurement = selector.Clone()
				altered.RuntimeMeasurement.BoundTable.Rows[0][column] = "999"
				if _, ok := c.GroupCountColumn(&rm, counts, altered); ok {
					t.Fatal("mutated display earned count coverage")
				}
			} else if mode != "untyped" {
				doc.Blocks = append(doc.Blocks, types.AnswerBlock{Kind: types.BlockScalar, Text: counts.Label})
				if requestedDimensionCoveredByTypedDocumentShape(ctx, counts, doc) || len(missingRequestedAnswerDimensionsInDocument(ctx, doc)) == 0 {
					t.Fatal("scalar or heading substituted for a group measurement")
				}
			}
			block.RequestedDimensionIndices = []int{5, 6}
			if _, ok := types.BoundNativeDisplayDimensions(block, c); ok {
				t.Fatal("count acquired membership authority")
			}
		})
	}
}
