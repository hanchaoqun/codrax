package tracefinding

import (
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC414FrameScopeOnlyWithholdsOnOwnEvidence(t *testing.T) {
	row := func(id, path, status string, start float64) types.ToolResult {
		return types.ToolResult{ToolName: "trace_query", Success: true,
			TraceEvidenceAuthority: &types.TraceEvidenceAuthority{TypedCausalRowCount: 1, FrameEvidenceStatus: status},
			Observations: []types.ObservationRecord{{ID: id, Origin: types.AnswerEvidenceOriginRuntimeArtifact,
				SourceRef: types.ObservationSourceRef{Path: path, QueryWindowKnown: true,
					QueryWindowStartTs: start, QueryWindowEndTs: start + 1, QueryTargetPID: 42}}}}
	}
	rm := &types.RequestModel{RuntimeQuestionProfile: &types.RuntimeQuestionProfile{
		Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: true}}
	input := types.ObservationLedgerInput{RequestModel: rm, ToolResults: []types.ToolResult{
		row("absent", "a", "absent", 1), row("rank", "a", "", 1),
		row("other-frame", "a", "present", 2), row("other-source", "b", "", 1),
	}}
	a := BuildSeatFrameCausalityAuthority(input)
	if !a.SeatFrameUnproven("rank") {
		t.Fatal("a different frame must not cancel a missing frame in the selected window")
	}
	node := sidecarQualifierSet(true).Projections[0].RankedSeats[0]
	node.EvidenceID = "other-source"
	candidate, ok := compileCandidate(types.TraceCausalProjection{}, node, "registry", a)
	if !ok || candidate.Decision.CausalQualifier != types.TraceCausalQualifierProven ||
		candidate.Decision.Status != types.TraceCausalSupportedCandidate {
		t.Fatalf("rank-only chain keeps the legacy bare qualifier but gives no causal proof: %+v", candidate)
	}
	node.MergedEvidenceIDs = []string{"other-frame"}
	if a.NodeQualifier(node) != types.TraceCausalQualifierFrameUnproven {
		t.Fatal("seeing a frame does not prove a wakeup caused it")
	}
	node.MergedEvidenceIDs = nil
	rm.NativeFrameSelection = &types.NativeFrameSelection{Pair: &types.TraceFramePair{}}
	if BuildSeatFrameCausalityAuthority(input).NodeQualifier(node) != types.TraceCausalQualifierFrameUnproven {
		t.Fatal("a targeted frame needs separate mechanism evidence even without an evaluator")
	}
}
