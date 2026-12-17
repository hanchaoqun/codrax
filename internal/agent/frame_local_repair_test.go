package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameLocalDecisionOnlyExplicitDeletes(t *testing.T) {
	ctx := &types.AgentContext{Objective: "both frames"}
	call := llm.ToolCall{Name: "emit_analysis", Params: json.RawMessage(`{"intent":"explain","runtime_targets":[1],"runtime_target_profile":{},"id":9007199254740993}`)}
	result := types.ToolResult{ToolName: call.Name, Repair: &types.ToolRepair{Code: tool.EmitAnalysisFrameDecisions, Fields: []string{"runtime_target_profile", "runtime_targets"}}}
	patch := newAnalyzerDecisionPatch(ctx, call, result)
	if patch == nil || !strings.Contains(patch.message.Content, ctx.Objective) {
		t.Fatal("no original task")
	}
	if _, ok := patch.project([]llm.ToolSchema{{Name: call.Name, Parameters: (&tool.EmitAnalysis{}).Parameters()}}); !ok {
		t.Fatal("canonical schema does not support this patch")
	}
	for _, bad := range []string{`{"intent":"changed"}`, `{"remove":["intent"]}`, `{"runtime_targets":null}`, `{"remove":["runtime_targets"],"runtime_targets":[]}`} {
		if got := string(patch.expand([]byte(bad))); got != "{}" {
			t.Fatal(got)
		}
	}
	if got := string(patch.expand([]byte(`{"runtime_target_profile":{"x":1},"remove":["runtime_targets"]}`))); got != `{"id":9007199254740993,"intent":"explain","runtime_target_profile":{"x":1}}` {
		t.Fatal(got)
	}
	if got := string(patch.expand([]byte(`{"runtime_target_profile":{"x":1}}`))); !strings.Contains(got, `"runtime_targets":[1]`) {
		t.Fatal(got)
	}
	call.Params = []byte("{")
	if newAnalyzerDecisionPatch(ctx, call, result) != nil {
		t.Fatal("cannot repair malformed draft")
	}
}

func TestFrameLocalCaliberOnly(t *testing.T) {
	c := &types.TraceCausalClaimContract{Allowed: []types.TraceCausalClaimCaliber{types.TraceCausalClaimNoConclusion, types.TraceCausalClaimBoundedWindow}, Ceiling: types.TraceCausalClaimBoundedWindow}
	raw := json.RawMessage(`{"blocks":[{"kind":"table","id":9007199254740993},{"kind":"summary","text":"wait","trace_causal_claim_caliber":"bounded_candidate"}]}`)
	p := projectFrameCaliberPatch(raw, 1, c)
	if p == nil || projectFrameCaliberPatch(raw, 0, c) != nil || projectFrameCaliberPatch([]byte("{"), 1, c) != nil {
		t.Fatal("bad scope")
	}
	if got := string(p.expand([]byte(`{"trace_causal_claim_caliber":"bounded_window_candidate"}`))); got != strings.Replace(string(raw), "bounded_candidate", "bounded_window_candidate", 1) {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"trace_causal_claim_caliber":"typed_frame_cause"}`, `{"trace_causal_claim_caliber":"no_causal_conclusion","text":"changed"}`} {
		if got := string(p.expand([]byte(bad))); got != "{}" {
			t.Fatal(got)
		}
	}
}

func TestFrameLocalNativeReceipts(t *testing.T) {
	ctx := nativeFactHandoffContextHMC247(t, true)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FrameCausalityRequested = true
	ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
	ctx.Stage = types.StageExplore
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	choices := tool.NativeFactHandoffChoices(bus)
	if len(choices) == 0 {
		t.Fatal("missing current choices")
	}
	raw, _ := json.Marshal(choices)
	result := types.ToolResult{ToolName: explorerCompletionToolName, Repair: &types.ToolRepair{Code: "native_fact_handoff", Metadata: map[string]string{"current_runtime_measurements": string(raw)}}}
	for _, selection := range []string{`[]`, `[{"observation_id":"obsolete","view":"obsolete"}]`} {
		call := llm.ToolCall{Name: explorerCompletionToolName, Params: json.RawMessage(`{"native_fact_handoff":{"interpretation":"saved","runtime_measurements":` + selection + `}}`)}
		issue := `[{"field":"native_fact_handoff.runtime_measurements","code":"empty_selection"}]`
		if selection != "[]" {
			issue = `[{"field":"native_fact_handoff.runtime_measurements[0]","code":"unknown_id"}]`
		}
		result.Repair.Metadata["native_fact_handoff_violations"] = issue
		patch := newExplorerMeasurementPatch(bus, call, result)
		if patch == nil {
			t.Fatalf("no patch for %s", selection)
		}
		full := string(patch.expand([]byte(`{"measurement_refs":["r1"]}`)))
		if strings.Contains(full, "measurement_refs") || !strings.Contains(full, "runtime_measurements") || !strings.Contains(full, "saved") || strings.Contains(full, "obsolete") || !strings.Contains(full, choices[0].ObservationID) {
			t.Fatal(full)
		}
	}
}

func TestFrameTokenRequestPrefix(t *testing.T) {
	m := []llm.Message{{Role: "user", Content: "task"}, {Role: "user", Content: "receipt"}}
	tools := []llm.ToolSchema{{Name: "trace_query"}}
	prev, _ := frameRequestPrefix(nil, m, tools)
	m[1].Content = "next receipt"
	if _, diff := frameRequestPrefix(prev, m, tools); diff != "message[1]" {
		t.Fatal(diff)
	}
	tools[0].Description = "changed"
	if _, diff := frameRequestPrefix(prev, m, tools); diff != "tools" {
		t.Fatal(diff)
	}
}

func TestFrameTokenPresentationScope(t *testing.T) {
	pub := "trace_query:publication-" + strings.Repeat("a", 64)
	id := pub + "#thread_state:1"
	r := types.ObservationRecord{ID: id, Origin: types.AnswerEvidenceOriginRuntimeArtifact, SourceRef: types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, ToolCallID: "trace_query[0]", PayloadRef: "/blob/result.json", QueryScopeID: "scope-a"}}
	s := types.NewAnswerRequestIdentity([]types.ObservationRecord{r}, nil)
	s.EnableFramePresentation()
	uses := s.Record(func() { s.RowRef(id, r.SourceRef) })
	if short := s.FrameObservationLabel(id, &uses); short != "Q1#thread_state:1" {
		t.Fatal(short)
	}
	if got := s.Statement(uses); !strings.Contains(got, pub) || !strings.Contains(got, "Q1#") {
		t.Fatal(got)
	}
	other := r.SourceRef
	other.QueryScopeID = "scope-b"
	mismatch := s.Record(func() { s.RowRef(id, other) })
	if s.FrameObservationLabel(id, &mismatch) != id {
		t.Fatal("cross-window alias")
	}
	ctx := tracePrincipalValueAuthorityTestContext("client-100", 100, b1607BinderPromptRecords())
	ctx.AnswerRequestIdentity = s
	var principal, ledger string
	s.Commit(s.Record(func() { principal = renderAnswerDocTracePrincipalValueAuthority(ctx) }))
	s.Commit(s.Record(func() { ledger = renderAnswerDocObservationLedger(ctx) }))
	all := principal + ledger
	if strings.Count(all, "### Independently verified target Binder waits") != 1 || !strings.Contains(all, "Reuse the independently verified") || !strings.Contains(all, "3.094ms") || !strings.Contains(all, "1.409ms") {
		t.Fatalf("missing shared Binder inventories or accounts: %d %d", len(principal), len(ledger))
	}
	ctx.AnswerRequestIdentity = nil
	t.Logf("Binder before=%d after=%d", len(renderAnswerDocTracePrincipalValueAuthority(ctx))+len(renderAnswerDocObservationLedger(ctx)), len(all))
	var first, second, baseline, changed string
	body := strings.Repeat("identical row ", 30)
	s.Commit(s.Record(func() {
		first = s.FrameInventory("directions:0:trace", "ref", func() string { return body })
		second = s.FrameInventory("directions:0:trace", "ref", func() string { return body })
		baseline = s.FrameInventory("directions:1:trace", "ref", func() string { return body })
		changed = s.FrameInventory("directions:0:trace", "ref", func() string { return body + "changed" })
	}))
	if first != body || second != "ref" || baseline != body || changed != body+"changed" {
		t.Fatal("direction sharing crossed scopes")
	}
}

func TestFrameLocalWorkRelationMultipleReceipts(t *testing.T) {
	ctx := hmosBusinessIOFinalizerContext(t)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FrameCausalityRequested = true
	ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
	ctx.Objective = "explain the two observed spans"
	ctx.Mutable.SetAnswerDocumentV2WithMutation(types.MutationReplaceAll, &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{
		{ID: "sec-main", Kind: types.BlockSection, Text: "OpenDocument"},
		{ID: "sec-impact", Kind: types.BlockSection, Text: "LoadDocumentIndex"},
	}})
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	if !view.RuntimeWorkRelationContract.Active() || len(view.RuntimeWorkRelationContract.Rows) < 2 {
		t.Fatal("no work contract")
	}
	var choices []any
	for _, row := range view.RuntimeWorkRelationContract.Rows[:2] {
		choices = append(choices, map[string]any{"properties": map[string]any{
			"observation_id": map[string]string{"const": row.ObservationID}, "conclusion": map[string]string{"const": string(row.AllowedConclusions[0])},
		}})
	}
	values, _ := json.Marshal(choices)
	toolSchema := llm.ToolSchema{Name: "emit_answer_document_patch", Parameters: json.RawMessage(`{"properties":{"block_receipt_edits_v1":{"items":{"oneOf":[{"properties":{"block_id":{"enum":["sec-main","sec-impact"]},"field":{"const":"runtime_work_relation"},"value":{"oneOf":` + string(values) + `}}}]}}}}`)}
	result := types.ToolResult{ToolName: "emit_answer_document", Repair: &types.ToolRepair{Fields: []string{"blocks[id=sec-main].runtime_work_relation", "blocks[id=sec-impact].runtime_work_relation"}}}
	call := llm.ToolCall{Name: result.ToolName}
	p := newFinalizerRuntimeReceiptPatch(result, call)
	if p == nil {
		t.Fatal("not projected")
	}
	schema, m, byID := p.project(ctx, toolSchema)
	if len(byID) != 2 || !strings.Contains(m.Content, "sec-main") || !strings.Contains(m.Content, "sec-impact") || !strings.Contains(m.Content, ctx.Objective) {
		t.Fatalf("missing context: %s", m.Content)
	}
	if got := string(p.expand([]byte(`{"receipt1":"r1"}`), byID)); got != "{}" {
		t.Fatal(got)
	}
	full := p.expand([]byte(`{"receipt1":"r2","receipt2":"r1"}`), byID)
	var decoded struct {
		Edits []struct {
			ID    string          `json:"block_id"`
			Value json.RawMessage `json:"value"`
		} `json:"block_receipt_edits_v1"`
	}
	if json.Unmarshal(full, &decoded) != nil || len(decoded.Edits) != 2 || decoded.Edits[0].ID != "sec-main" || decoded.Edits[1].ID != "sec-impact" || string(decoded.Edits[0].Value) != string(byID["r2"]) || string(decoded.Edits[1].Value) != string(byID["r1"]) {
		t.Fatal(string(full))
	}
	var patch types.AnswerDocumentV2Patch
	if err := json.Unmarshal(full, &patch); err != nil {
		t.Fatal(err)
	}
	base := ctx.Mutable.AnswerDocumentV2()
	updated, err := types.ApplyAnswerDocumentV2Patch(base, &patch)
	if err != nil {
		t.Fatal(err)
	}
	for i, expected := range []int{1, 0} {
		original, got := base.Blocks[i], updated.Blocks[i]
		if got.ID != original.ID || got.Text != original.Text || original.RuntimeWorkRelation != nil || got.RuntimeWorkRelation == nil ||
			got.RuntimeWorkRelation.ObservationID != view.RuntimeWorkRelationContract.Rows[expected].ObservationID ||
			got.RuntimeWorkRelation.Conclusion != view.RuntimeWorkRelationContract.Rows[expected].AllowedConclusions[0] {
			t.Fatalf("receipt changed the prose or used the wrong choice: %+v", got)
		}
	}
	t.Logf("two receipts input=%d", llm.EstimateRequestBytes([]llm.Message{m}, []llm.ToolSchema{schema}))
	result.Repair.Fields[1] = "blocks[id=sec-impact].text"
	if newFinalizerRuntimeReceiptPatch(result, call) != nil {
		t.Fatal("unrelated error narrowed to receipt repair")
	}
}
