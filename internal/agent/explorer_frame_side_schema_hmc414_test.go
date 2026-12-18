package agent

import (
	"encoding/json"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC414FrameSideSchemaTracksTheCompletionRequest(t *testing.T) {
	const field = "missing_frame_measurement_sides"
	side := func(path string) types.RuntimeArtifactComparisonSide {
		return types.RuntimeArtifactComparisonSide{Path: path, RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: path}}
	}
	compare := types.RequestModel{RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{
		Comparison: &types.RuntimeArtifactComparisonScope{Baseline: side("a"), Current: side("b")},
	}}
	pair := compare
	pair.NativeFrameSelection = &types.NativeFrameSelection{Pair: &types.TraceFramePair{
		Current: types.TraceFrameAnchor{ID: 17}, NativeSelectionRequested: true,
	}}
	original := explorerCompletionSchemaForTest()
	for _, tc := range []struct {
		name string
		rm   *types.RequestModel
		want bool
	}{
		{"ordinary", &types.RequestModel{}, false},
		{"comparison_without_frames", &compare, false},
		{"pending_frame_baseline", &pair, true},
		{"unknown_request", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &types.AgentContext{Stage: types.StageExplore, Mutable: types.NewMutableState("review")}
			if tc.rm != nil {
				ctx.AnalysisIR = &types.AnalysisIR{RequestModel: *tc.rm}
				ctx.Mutable.SetRequestModel(*tc.rm)
			}
			for _, retry := range []int{0, 1} {
				ctx.EmitStageRetryAttempt = retry
				got := (&explorerEvaluator{}).FilterToolSchemas(ctx, []llm.ToolSchema{original})[0]
				if explorerSchemaTopLevelPropertyForTest(t, got, field) != tc.want {
					t.Fatalf("retry %d: want frame-side field visible=%t", retry, tc.want)
				}
				if tc.want {
					for _, name := range []string{"baseline", "current", "other"} {
						raw, _ := json.Marshal(map[string][]string{field: {name}})
						if err := toolparam.Validate(raw, got.Parameters); (err == nil) != (name != "other") {
							t.Fatalf("retry %d: unexpected validation for %q: %v", retry, name, err)
						}
					}
				}
			}
		})
	}
}
