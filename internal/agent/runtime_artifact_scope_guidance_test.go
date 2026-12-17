package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

func runtimeArtifactScopeGuidanceContext() *types.AgentContext {
	mut := types.NewMutableState("只分析这份 trace")
	mut.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{{
		ToolName: "trace_query",
		Success:  true,
		Observations: []types.ObservationRecord{{
			ID:              "trace_query:local#state_churn",
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			GroundingPolicy: types.ClaimGroundingHard,
			Predicate:       "state_churn",
			ClaimKey:        "state_churn:worker-200",
			Subject:         "worker-200",
		}},
	}}})
	return &types.AgentContext{
		Mutable: mut,
		AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
			RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{
				RequestedScope: types.RuntimeArtifactScopeFullArtifact,
				SourceQuote:    "这份 trace",
				Confidence:     1,
			},
		}},
	}
}

func TestBlockingDiagnosisDepthFollowsCausalScopeAcrossStages(t *testing.T) {
	ctx := runtimeArtifactScopeGuidanceContext()
	ctx.AttachedHitrace = "trace.ftrace"
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{}
	for _, test := range []struct {
		scope types.RuntimeQuestionScope
		want  int
	}{
		{types.RuntimeQuestionScopeCausalDiagnosis, 1},
		{types.RuntimeQuestionScopeBoundedFactSet, 0},
		{types.RuntimeQuestionScopeRelationAnalysis, 0},
	} {
		t.Run(string(test.scope), func(t *testing.T) {
			ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.Scope = test.scope
			prompts := map[string]string{
				"explorer":  (&explorerEvaluator{}).BuildInitialInstruction(ctx, nil),
				"finalizer": renderAnswerDocRuntimeTraceAnswerGuidance(ctx),
			}
			for stage, prompt := range prompts {
				if count := strings.Count(prompt, skill.TraceBlockingDiagnosisTeaching); count != test.want {
					t.Errorf("%s blocking guidance count = %d, want %d", stage, count, test.want)
				}
			}
		})
	}
}

func TestTraceAnswerStartsWithOneUntitledConclusion(t *testing.T) {
	ctx := runtimeArtifactScopeGuidanceContext()
	ctx.AttachedHitrace = "trace.ftrace"
	rm := &ctx.AnalysisIR.RequestModel
	const frame = "这帧的主要问题是"
	const comparison = "Choose the strongest supported comparison in your own words"
	for _, test := range []struct {
		name       string
		frame      bool
		comparison *types.RuntimeArtifactComparisonScope
		want       string
	}{
		{name: "general trace lookup"},
		{name: "single frame", frame: true, want: frame},
		{name: "paired frame", frame: true, want: comparison, comparison: &types.RuntimeArtifactComparisonScope{
			Baseline: types.RuntimeArtifactComparisonSide{Path: "baseline.ftrace", RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: "baseline"}},
			Current:  types.RuntimeArtifactComparisonSide{Path: "target.ftrace", RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: "target"}},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{FrameCausalityRequested: test.frame}
			rm.RuntimeArtifactScopeProfile.Comparison = test.comparison
			got := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
			for _, phrase := range []string{frame, comparison, "这两份 Trace 的主要差异是"} {
				if strings.Contains(got, phrase) != (phrase == test.want) {
					t.Fatalf("opening guidance %q: %s", phrase, got)
				}
			}
			if test.want != "" && !strings.Contains(got, "untitled summary block containing exactly one short sentence") {
				t.Fatalf("missing one-sentence opening contract: %s", got)
			}
			if test.want == frame {
				for _, phrase := range []string{
					"Name the most specific measured operation, stage, or wait",
					"state what took too long or held up the frame and quantify its cost",
					"replace generic 绘制工作 with the measured operation and its own duration",
					"keep any wakeup distinct from a verified dependency",
				} {
					if !strings.Contains(got, phrase) {
						t.Fatalf("missing single-frame opening guidance %q: %s", phrase, got)
					}
				}
			}
		})
	}
}

func TestRuntimeTraceGuidanceSeparatesFullArtifactScopeFromModelWindows(t *testing.T) {
	ctx := runtimeArtifactScopeGuidanceContext()
	withoutCensus := renderAnswerDocRuntimeTraceAnswerGuidance(ctx)
	for _, want := range []string{
		"`requested_scope=full_artifact`",
		"local witness only",
		"do not claim artifact-wide",
	} {
		if !strings.Contains(withoutCensus, want) {
			t.Fatalf("missing unavailable whole-artifact guidance %q:\n%s", want, withoutCensus)
		}
	}

	ctx.Mutable.SetSystemTraceSupplement(types.SystemTraceSupplementMeta{
		Views:                   []string{"window_stats"},
		RequestedArtifactScope:  types.RuntimeArtifactScopeFullArtifact,
		ViewValueObservations:   []int{1},
		ViewObservationFamilies: []types.TraceSupplementViewFamilyCensus{{TargetStateRows: 1}},
	}, nil)
	withCensus := renderAnswerDocRuntimeTraceAnswerGuidance(ctx)
	for _, want := range []string{
		"typed whole-artifact query coverage is present",
		"Scope coverage alone does not prove",
		"separate typed enumeration authority",
	} {
		if !strings.Contains(withCensus, want) {
			t.Fatalf("missing available whole-artifact guidance %q:\n%s", want, withCensus)
		}
	}
	if strings.Contains(withCensus, "whole-artifact account is unavailable") {
		t.Fatalf("available whole-artifact census retained the unavailable warning:\n%s", withCensus)
	}
}

func TestRuntimeTraceGuidanceAcceptsTypedUnboundedModelQueryCoverage(t *testing.T) {
	ctx := runtimeArtifactScopeGuidanceContext()
	artifacts := ctx.Mutable.TurnAArtifacts()
	artifacts.ToolResults[0].Observations = append(artifacts.ToolResults[0].Observations, types.ObservationRecord{
		ID:              "trace_query:full#runtime_artifact_scope_coverage",
		Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		GroundingPolicy: types.ClaimGroundingHard,
		SourceRef: types.ObservationSourceRef{
			Kind:         types.ObservationSourceRuntimeArtifact,
			ArtifactID:   "runtime_artifact:full",
			ArtifactKind: "trace",
		},
		Predicate: types.RuntimeArtifactScopeCoveragePredicate,
		Object:    string(types.RuntimeArtifactScopeFullArtifact),
		Value:     "thread_timeline",
		Scope:     string(types.RuntimeArtifactScopeFullArtifact),
	})
	ctx.Mutable.SetTurnAArtifacts(*artifacts)

	got := renderAnswerDocRuntimeTraceAnswerGuidance(ctx)
	for _, want := range []string{
		"typed whole-artifact query coverage is present",
		"Scope coverage alone does not prove",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing unified model-query coverage guidance %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "whole-artifact account is unavailable") {
		t.Fatalf("unbounded typed model query retained unavailable warning:\n%s", got)
	}
}
