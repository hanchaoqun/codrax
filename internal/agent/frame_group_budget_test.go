package agent

import (
	"errors"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameGroupedDependencies(t *testing.T) {
	contract := &types.TraceFindingContract{}
	for _, d := range []types.TraceCauseDecision{
		{ArtifactLabel: "target", SubjectName: "main", EvidenceRefs: []string{"main-event"}, EvidenceFacts: &types.TraceCauseEvidenceFacts{WakeupPath: []string{"worker", "main"}}},
		{ArtifactLabel: "target", SubjectName: "worker", EvidenceRefs: []string{"other"}},
		{ArtifactLabel: "target", SubjectName: "render", EvidenceRefs: []string{"other"}, NormalizedEventKey: "pair"},
		{ArtifactLabel: "baseline", SubjectName: "render", EvidenceRefs: []string{"base"}, NormalizedEventKey: "pair"},
		{ArtifactLabel: "baseline", SubjectName: "main", EvidenceRefs: []string{"separate"}},
	} {
		contract.Candidates = append(contract.Candidates, types.TraceFindingCandidateV1{Decision: d})
	}
	got := assessFrameGroups(contract, true, 2)
	if got.Groups != 2 || got.Candidates != 5 || got.LargestGroup != 4 || got.MinimumRequests != 3 || got.Reason != "iteration_budget" {
		t.Fatalf("%+v", got)
	}
	if next := assessFrameGroups(contract, true, 3); next.Reason != "cross_frame_review_required" {
		t.Fatalf("%+v", next)
	}
	contract.Candidates[4].Decision.EvidenceRefs = nil
	if missing := assessFrameGroups(contract, false, 3); missing.MissingEvidence != 1 || missing.Reason != "unbound_evidence" {
		t.Fatalf("%+v", missing)
	}
}

func TestFrameBudgetBoardlessTeachingAndGuard(t *testing.T) {
	for _, scope := range []types.RuntimeQuestionScope{types.RuntimeQuestionScopeRelationAnalysis, types.RuntimeQuestionScopeSystemOverview} {
		for _, custom := range []bool{false, true} {
			ctx := traceRootCauseTestContext("Explain this frame without analyzing source code.")
			ctx.Stage, ctx.AgentName, ctx.Language = types.StageFinalize, types.AgentFinalizer, "en"
			rm := &ctx.AnalysisIR.RequestModel
			rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: scope, FrameCausalityRequested: true}
			rm.ExternalObservationPolicy = &types.ExternalObservationPolicy{CurrentSourceMode: types.ExternalObservationCurrentSourceExclude, ExclusionKind: types.ExternalObservationSourceExclusionExplicitUserBoundary, SourceQuotes: []string{"without analyzing source code"}, Confidence: 1}
			ctx.Mutable.SetRequestModel(*rm)
			sk := traceTeachingSkill(t, "answer-document-skill")
			if custom {
				sk.Workflow = append(sk.Workflow, "Keep my custom workflow verbatim.")
			}
			capture := &hmc376Adapter{window: 200000, script: func(int) (llm.Response, error) { return llm.Response{}, errors.New("local adapter stop") }}
			registry := tool.NewRegistry()
			registry.Register(&tool.EmitAnswerDocument{})
			registry.Register(&tool.EmitAnswerDocumentPatch{})
			agent := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1, AgentSettings: types.ResolvedAgentSettings(types.AgentSettings{})})
			_, err := agent.Execute(ctx, sk)
			if len(capture.messages) != 1 {
				t.Fatalf("calls=%d err=%v", len(capture.messages), err)
			}
			system := capture.messages[0][0].Content
			t.Logf("scope=%s custom=%v system=%d", scope, custom, len(system))
			if ctx.TraceRootCauseBoard != "" || custom != strings.Contains(system, "Keep my custom workflow verbatim.") || custom == strings.Contains(system, "Answer the requested Trace diagnosis from its typed evidence and declared scope.") {
				t.Fatal("wrong boardless teaching")
			}
			if !custom {
				small := &hmc376Adapter{window: 16000, script: func(int) (llm.Response, error) { t.Fatal("over-budget request sent"); return llm.Response{}, nil }}
				ctx.Objective += strings.Repeat(" evidence", 12000)
				ctx.Mutable = types.NewMutableState(ctx.Objective)
				ctx.Mutable.SetRequestModel(*rm)
				agent = NewFinalizerAgent(&Dependencies{LLM: small, Tools: registry, MaxIterations: 1, AgentSettings: types.ResolvedAgentSettings(types.AgentSettings{})})
				_, err = agent.Execute(ctx, sk)
				var over *AnswerContextByteBudgetError
				if !errors.As(err, &over) || over.FrameGroups == nil || over.RequestsSent != 0 || over.ActualBytes <= over.AllocatedBytes {
					t.Fatalf("refusal assessment missing: %v", err)
				}
			}
		}
	}
}
