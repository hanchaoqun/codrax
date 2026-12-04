package agent

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Real in-flight query with four strata, including RQ and BIO for the same
// device/operation. A pair roster can describe one of them, never all four.
func TestRuntimeRosterScopePublic(t *testing.T) {
	file, err := filepath.Abs("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	file, err = filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	start, end := 1.0, 1.01
	parent := func(family string) *types.RuntimeRosterRequest {
		return &types.RuntimeRosterRequest{Level: "group_members", PopulationID: "accepted_io_pairs", ParentGroup: map[string]string{"layer": "block", "endpoint_family": family, "device": "8,0", "operation": "R"}}
	}
	groups := &types.RuntimeRosterRequest{Level: "query_groups", PopulationID: "io_inflight_groups"}
	for _, tc := range []struct {
		name string
		dims []*types.RuntimeRosterRequest
		pick []string
		want bool
	}{
		{"untyped child cannot sign groups", []*types.RuntimeRosterRequest{nil}, []string{"block_bio"}, false},
		{"complete groups cannot be replaced by child", []*types.RuntimeRosterRequest{groups}, []string{"block_bio"}, false},
		{"wrong parent", []*types.RuntimeRosterRequest{parent("block_rq")}, []string{"block_bio"}, false},
		{"specified parent", []*types.RuntimeRosterRequest{parent("block_bio")}, []string{"block_bio"}, true},
		{"one seat cannot pay twice", []*types.RuntimeRosterRequest{parent("block_rq"), parent("block_bio")}, []string{"block_rq", "block_rq"}, false},
		{"two independent parents", []*types.RuntimeRosterRequest{parent("block_rq"), parent("block_bio")}, []string{"block_bio", "block_rq"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Confidence: 1}
			for i, d := range tc.dims {
				profile.Dimensions = append(profile.Dimensions, types.RequestedAnswerDimension{Index: i + 1, Role: types.RequestedAnswerDimensionMemberSet, Required: true, Label: "roster", RuntimeRoster: d})
			}
			rm := types.RequestModel{Intent: types.IntentExplain, PerfTrace: &types.PerfBundle{}, Predicates: types.SemanticPredicates{HasPerMemberTable: true}, RequestedAnswerDimensions: profile, RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet}, ExternalObservationPolicy: &types.ExternalObservationPolicy{CurrentSourceMode: types.ExternalObservationCurrentSourceExclude, ExclusionKind: types.ExternalObservationSourceExclusionExplicitUserBoundary, SourceQuotes: []string{"no source"}}, RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "1..1.01"}}
			mu := types.NewMutableState("native roster scope")
			mu.SetRequestModel(rm)
			ctx := &types.AgentContext{RepoRoot: filepath.Dir(file), WorkDir: t.TempDir(), Mutable: mu, AnalysisIR: &types.AnalysisIR{RequestModel: rm}, RuntimeArtifactPreflight: types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: file, Carrier: "attachment"}}}}
			bus := types.ToolBusContext(ctx, types.AgentExplorer)
			q, _ := json.Marshal(map[string]any{"source": "path", "path": file, "time_start": start, "time_end": end, "view": "window_stats"})
			r, e := (&tool.TraceQuery{}).Execute(bus, q)
			if e != nil || !r.Success {
				t.Fatal(e, r.Summary)
			}
			mu.AppendDispatchToolResult(r)
			mu.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: mu.DispatchToolResults()})
			c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
			choices := map[string]types.AnswerRuntimeMeasurementReceipt{}
			for _, v := range c.Choices() {
				p := v.MemberSet
				if p == nil || p.PopulationID != "accepted_io_pairs" || p.ParentGroup["operation"] != "R" || p.ParentGroup["device"] != "8,0" {
					continue
				}
				family := p.ParentGroup["endpoint_family"]
				choices[family] = types.AnswerRuntimeMeasurementReceipt{ObservationID: v.ObservationID, View: v.View}
				for j, dim := range tc.dims {
					sel := choices[family]
					_, got := types.BoundNativeDisplayDimensions(types.AnswerBlock{Kind: types.BlockTable, RuntimeMeasurement: &sel, RequestedDimensionIndices: []int{j + 1}}, c)
					want := dim != nil && dim.ParentGroup["endpoint_family"] == family
					if got != want {
						t.Fatalf("%s display dimension %d: got %t want %t", family, j+1, got, want)
					}
				}
			}
			if len(choices) != 2 {
				t.Fatalf("expected RQ and BIO on same device: %#v", choices)
			}
			var selected []types.AnswerRuntimeMeasurementReceipt
			for _, family := range tc.pick {
				selected = append(selected, choices[family])
			}
			data, _ := json.Marshal(map[string]any{"reason": "verified data", "confidence": "high", "result_kind": "resolved", "runtime_measurement_member_sets": selected})
			result, e := (&tool.EmitInvestigationComplete{}).Execute(bus, data)
			if e != nil || mu.IsInvestigationComplete() != tc.want {
				t.Fatalf("completion=%t want %t: %v %s", mu.IsInvestigationComplete(), tc.want, e, result.Summary)
			}
		})
	}
}
