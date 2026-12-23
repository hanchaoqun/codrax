package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC420GroupedAnswerLayout(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			ctx, _, _ := ioInFlightPublicContext(t, lang, types.RuntimeQuestionScopeBoundedFactSet, "")
			rm := &ctx.AnalysisIR.RequestModel
			dims := []types.RequestedAnswerDimension{
				{Index: 1, Label: "Which group", Role: types.RequestedAnswerDimensionComparisonAxis, Required: true},
				{Index: 2, Label: "Quantity", Role: types.RequestedAnswerDimensionObservedValue, Required: true},
				{Index: 3, Label: "Meaning", Role: types.RequestedAnswerDimensionOther, Required: true},
			}
			rm.RequestedAnswerDimensions = &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Dimensions: dims}
			before := string(hmc218CausalProjection(t, ctx))
			want := "one grouped table"
			if lang == "zh" {
				want = "同一张分组表"
			}
			for stage, msg := range map[string]string{"initial": renderAnswerDocRequestedAnswerDimensions(ctx), "repair": requestedAnswerDimensionCoverageHint(ctx, dims[1:], lang)} {
				if strings.Count(msg, want) != 1 || !strings.Contains(msg, "Quantity") || !strings.Contains(msg, "Meaning") || strings.Contains(msg, "每个维度都是独立的可见输出面") || strings.Contains(msg, "Every dimension is an independent visible output surface") {
					t.Errorf("%s: conflicting grouped layout: %s", stage, msg)
				}
			}
			if got := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract.NativeDisplayDimensionChoices(); len(got) > 0 {
				t.Fatal("presentation gave coverage", got)
			}
			if string(hmc218CausalProjection(t, ctx)) != before {
				t.Fatal("projection changed")
			}
			view := types.BuildAnswerSemanticViewForAgentContext(ctx)
			for _, tb := range view.RuntimeMeasurementContract.Offer() {
				if !tb.SupportsGroupedLayout(rm) {
					continue
				}
				tb.Rows[0][0] = "another family"
				if tb.SupportsGroupedLayout(rm) {
					t.Fatal("changed rows retained native display permission")
				}
			}
			end := 1.011
			rm.RuntimeArtifactScopeProfile.TimeEnd = &end
			if groupedAnswerLayout(ctx, view, true) != "" {
				t.Fatal("overlapping but unequal window inherited grouped layout")
			}
			rm.RuntimeArtifactScopeProfile = nil
			if strings.Contains(renderAnswerDocRequestedAnswerDimensions(ctx), want) {
				t.Fatal("stale window inherited grouped handoff")
			}
		})
	}
}
