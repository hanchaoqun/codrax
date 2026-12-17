package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFramePrefillFromAcceptedInvestigation(t *testing.T) {
	ctx, selected := hmc303BusinessReference(t)
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	view.Family = types.QFRootCauseTrace
	params, _ := json.Marshal(map[string]any{"reason": "Review self time.", "confidence": "high", "result_kind": "resolved", "native_fact_handoff": map[string]any{
		"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{selected}, "interpretation_role": "independent_analysis",
		"interpretation_units": []types.InvestigationInterpretationUnit{{Text: "A wait.", Boundaries: []string{"No completion link."}}},
		"frame_review_groups":  []string{"segments", "members"},
	}})
	got, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), params)
	if err != nil || !got.Success {
		t.Fatalf("completion: %v %s", err, got.Summary)
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{{
		Success: true, TraceFrameBundleCoveredViews: []string{"window_stats"},
		Observations: []types.ObservationRecord{{ID: selected.ObservationID}, {ID: "extra"}},
	}}})
	r := newFrameEvidenceReview(ctx, view, 4096)
	if r == nil || strings.Join(r.requested, ",") != "segments,members" {
		t.Fatalf("review did not receive the accepted hints: %+v", r)
	}
	r.deferDetail("members", "A1\n")
	r.deferDetail("families", "siblings\n")
	r.deferDetail("segments", "self\n")
	r.deferDetail("members", "A2\n")
	if s := r.prefill(4096); !strings.HasSuffix(s, "A1\nself\nA2\n") || strings.Contains(s, "siblings") {
		t.Fatalf("incorrect prefill: %s", s)
	}
	if s := r.read(&llm.ToolCall{}); s != "siblings\n" || len(r.details) != 0 {
		t.Fatalf("unexpected outstanding detail: %s", s)
	}
}

func TestFramePrefillWholeGroupBudget(t *testing.T) {
	r := frameEvidenceReview{limit: 5000}
	r.deferDetail("members", "A\n")
	r.deferDetail("segments", "time\n")
	r.deferDetail("members", strings.Repeat("B", 1000))
	if r.prefill(5000) != "" || len(r.details) != 3 {
		t.Fatal("no demand should not spend spare context")
	}
	r.requested = []string{"members", "segments"}
	if r.prefill(1) != "" || len(r.details) != 3 {
		t.Fatal("consumed details without room")
	}
	if s := r.prefill(500); !strings.HasSuffix(s, "time\n") || strings.Contains(s, "A\n") || len(r.details) != 2 {
		t.Fatalf("split members or lost smaller group: %q", s)
	}
	if s := r.read(&llm.ToolCall{}); s != "A\n"+strings.Repeat("B", 1000) {
		t.Fatal("over-budget group was not available intact")
	}
}

func TestFrameBundleReviewAndRecall(t *testing.T) {
	h := frameBundleHistory{id: "first", full: "original wait, caveats and lines", review: "review"}
	msgs := []llm.Message{
		{Role: "tool", ToolCallID: h.id, Content: h.full},
		{Role: "tool", ToolCallID: "other", Content: h.full},
	}
	for _, prune := range []bool{false, true} {
		if prune {
			pruneToolHistory(msgs, len(h.full))
		}
		before := msgs[0].Content
		projected, offered := h.project(msgs)
		if !offered || (!prune && projected[0].Content != h.review) || (prune && !strings.Contains(projected[0].Content, readFrameEvidence.Name)) ||
			projected[1].Content != h.full || msgs[0].Content != before {
			t.Fatal(projected)
		}
		h.restore = true
		restored, offered := h.project(msgs)
		if offered || restored[0].Content != h.full || msgs[0].Content != before {
			t.Fatal(restored)
		}
		h.restore = false
	}
	msgs[0].Content = "a different window"
	if _, offered := h.project(msgs); offered {
		t.Fatal("rewrote unrelated evidence")
	}
}

func TestFrameEvidenceReviewRequiresBoundBundle(t *testing.T) {
	ctx, selected := hmc303BusinessReference(t)
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	view.Family = types.QFRootCauseTrace
	hmc364CompleteUnit(t, ctx, []types.AnswerRuntimeMeasurementReceipt{selected}, types.InvestigationInterpretationUnit{Text: "Observed activity.", SupportRefs: []string{"trace:11"}})
	bundle := types.ToolResult{ToolName: "trace_query", Success: true, TraceFrameBundleCoveredViews: []string{"window_stats"}, Observations: []types.ObservationRecord{{ID: "trace:11"}, {ID: "unused"}}}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{bundle}})
	if newFrameEvidenceReview(ctx, view, 8) != nil {
		t.Fatal("a support reference alone cannot identify the selected bundle")
	}
	bundle.Observations = append(bundle.Observations, types.ObservationRecord{ID: selected.ObservationID})
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{bundle, {Success: true, Observations: []types.ObservationRecord{{ID: "other"}}}}})
	r := newFrameEvidenceReview(ctx, view, 8)
	if r == nil || len(r.optional) != 1 || !r.optional["unused"] {
		t.Fatalf("unexpected eligible records: %+v", r)
	}
	if !r.deferDetail("members", "12345678") || r.deferDetail("members", "more") || len(r.details) != 1 || r.details[0].text != "12345678" {
		t.Fatal("partial evidence on recall")
	}
	view.RuntimeMeasurementContract = nil
	if newFrameEvidenceReview(ctx, view, 8) != nil {
		t.Fatal("stale measurement contract")
	}
}
