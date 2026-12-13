package agent

import (
	"encoding/json"
	"strings"
	"testing"

	promptctx "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameReviewWireKeysDoNotTransferAcrossQueries(t *testing.T) {
	const pub = "trace_query:publication-12345"
	const first = pub + "#row:1"
	const tenth = pub + "#row:10"
	const other = "trace_query:publication-23456#row:1"
	r := &frameEvidenceReview{}
	r.bindObservationIDs(pub, []types.ObservationRecord{{ID: first}, {ID: tenth}, {ID: other}})
	before := `{"enum":[{"observation_id":"` + first + `"},{"observation_id":"` + tenth + `"},{"observation_id":"` + other + `"}]}`
	tools := []llm.ToolSchema{{Name: "emit_answer_document", Parameters: json.RawMessage(before)}}
	wire := r.projectSchemas(tools)
	if string(wire[0].Parameters) != strings.ReplaceAll(before, pub+"#", "frame#") || string(tools[0].Parameters) != before {
		t.Fatal(string(wire[0].Parameters))
	}
	call := llm.ToolCall{Params: wire[0].Parameters}
	r.restoreReceipt(&call)
	if string(call.Params) != before {
		t.Fatal(string(call.Params))
	}
	call.Params = json.RawMessage(`{"text":"frame#row:1","blocks":[{"runtime_measurement":{"observation_id": "frame#row:10", "view":"summary"}},{"observation_id":"frame#row:11"}]}`)
	r.restoreReceipt(&call)
	if string(call.Params) != `{"text":"frame#row:1","blocks":[{"runtime_measurement":{"observation_id":"`+tenth+`","view":"summary"}},{"observation_id":"frame#row:11"}]}` {
		t.Fatal(string(call.Params))
	}
}

func TestFrameFollowupUsesCanonicalUserSections(t *testing.T) {
	raw := strings.Repeat("head only", 100)
	question := "Keep this question with ## " + promptctx.SectionAttachedPerfTrace
	pc := &types.PromptContext{UserSections: []types.PromptSection{
		{Title: "Request", Content: question},
		{Title: promptctx.SectionAttachedRuntimeLog, Content: "saved facts"},
		{Title: promptctx.SectionAttachedPerfTrace, Content: raw},
		{Title: "Scope", Content: "selected window"},
	}}
	messages := (defaultPromptAssembler{}).RenderMessages(pc)
	messages = append(messages, llm.Message{Role: "tool", ToolCallID: "fresh", Content: raw})
	var h frameBundleHistory
	h.prepareFollowup(pc, messages)
	out := h.projectFollowup(messages)
	if strings.Contains(out[0].Content, raw) || !strings.Contains(out[0].Content, question) || !strings.Contains(out[0].Content, "saved facts") || !strings.Contains(out[0].Content, "selected window") || out[1].Content != raw || !strings.Contains(messages[0].Content, raw) || pc.UserSections[2].Content != raw {
		t.Fatal("changed request, evidence or durable history")
	}
}

func TestFrameDecisionRecallBoundToFamily(t *testing.T) {
	n := types.TraceCausalProjectionNode{Subject: "render", EvidenceID: "accepted-row", SemanticClass: "class_verification", ImpactMS: 5, FamilyMemberCount: 2, FamilyMemberRoster: []string{"first", "second"}, FamilyMemberLineRanges: [][2]int{{2, 4}, {6, 8}}, FamilyMemberWallMS: []float64{3, 2}}
	var full, brief, other, small strings.Builder
	traceDecisionWriteSemanticInventoryRow(&full, n)
	r := &frameEvidenceReview{optional: map[string]bool{n.EvidenceID: true}, limit: 4096}
	traceDecisionWriteSemanticRowForReview(&brief, n, r)
	if len(r.details) != 1 {
		t.Fatal("missing family continuation")
	}
	if !strings.Contains(brief.String(), "member_1") || strings.Contains(brief.String(), "member_2") || !strings.Contains(brief.String(), "family-1") || !strings.Contains(r.details[0].text, "family-1 continued") || !strings.Contains(r.details[0].text, "member_2") || strings.Contains(r.details[0].text, "member_1") {
		t.Fatalf("summary=%s detail=%s", brief.String(), r.details[0].text)
	}
	traceDecisionWriteSemanticRowForReview(&other, n, &frameEvidenceReview{limit: 4096})
	traceDecisionWriteSemanticRowForReview(&small, n, &frameEvidenceReview{optional: r.optional, limit: 1})
	if full.String() != other.String() || full.String() != small.String() {
		t.Fatal("changed pinned or over-budget evidence")
	}
}
