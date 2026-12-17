package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameShortRefsRestoreOnlyCurrentMeasurements(t *testing.T) {
	const original = `{"properties":{"native_fact_handoff":{"properties":{"measurement_refs":{"items":{"type":"string","enum":["target#row|summary","base#row|timeline"]}}}}}}`
	tools := []llm.ToolSchema{{Name: explorerCompletionToolName, Parameters: json.RawMessage(original)}}
	wire, aliases := shortFrameMeasurementRefs(tools)
	if string(tools[0].Parameters) != original || !strings.Contains(string(wire[0].Parameters), `"enum":["m1","m2"]`) {
		t.Fatalf("wire projection changed canonical schema or did not shorten references: %s", wire[0].Parameters)
	}
	raw := json.RawMessage(`{"reason":"m1","native_fact_handoff":{"measurement_refs":["m2","m1","m9"],"interpretation":"m2"}}`)
	got := expandFrameMeasurementRefs(raw, aliases)
	want := `{"native_fact_handoff":{"interpretation":"m2","measurement_refs":["base#row|timeline","target#row|summary","m9"]},"reason":"m1"}`
	if string(got) != want {
		t.Fatalf("wrong identity or changed text: %s", got)
	}
}

func TestFrameAggregatePatchUsesOnlyRejectedRows(t *testing.T) {
	ctx := &types.BusContext{Mutable: types.NewMutableState("frame"), PipelineStage: types.StageExplore}
	ctx.Mutable.SetInvestigationCompletionDraft([]byte(`{"reason":"other evidence"}`), []string{"/aggregate_facts/1/kind"})
	call := llm.ToolCall{Name: explorerCompletionToolName}
	result := types.ToolResult{ToolName: call.Name, Repair: &types.ToolRepair{
		Code: "frame_aggregate_repair", Metadata: map[string]string{"rejected_rows": `{"/aggregate_facts/1/kind":{"value":"1 / 2"}}`},
	}}
	p := newExplorerMeasurementPatch(ctx, call, result)
	if p == nil || !strings.Contains(p.message.Content, "1 / 2") || strings.Contains(p.message.Content, "other evidence") {
		t.Fatal("repair must request only the rejected rows")
	}
	raw := p.expand(json.RawMessage(`{"/aggregate_facts/1/kind":"scalar_value"}`))
	if string(raw) != `{"repair_patch":{"/aggregate_facts/1/kind":"scalar_value"}}` {
		t.Fatalf("wrong patch envelope: %s", raw)
	}
}

func TestFrameStrictDecodeRepairsOnlyInvalidFacts(t *testing.T) {
	ctx := nativeFactHandoffContextHMC247(t, true)
	ctx.Stage = types.StageExplore
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FrameCausalityRequested = true
	ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	call := llm.ToolCall{Name: explorerCompletionToolName, Params: json.RawMessage(`{
		"confidence":"medium","result_kind":"resolved","reason":"keep the independent finding",
		"aggregate_facts":[
			{"kind":"scalar_value","label":"frame","value":"122.469","unit":"ms","role":"principal_answer"},
			{"kind":"scalar_value","label":"layout","value_target":"36.896","value":"2.426","unit":"ms","role":"principal_answer"},
			{"kind":"grouped_count","label":"states","value":"48.424 / 47.145","role":"principal_answer"}]}`)}
	emit := &tool.EmitInvestigationComplete{}
	result, err := emit.Execute(bus, call.Params)
	if err == nil || result.Success || result.Repair == nil || result.Repair.Code != "tool_param_unknown_field" {
		t.Fatalf("strict rejection lost: %+v %v", result, err)
	}
	patch := newExplorerMeasurementPatch(bus, call, result)
	if patch == nil || strings.Contains(patch.message.Content, "122.469") ||
		!strings.Contains(patch.message.Content, "value_target") || !strings.Contains(patch.message.Content, "48.424") {
		t.Fatal("repair should include both broken rows and omit the valid row")
	}
	partial := patch.expand([]byte(`{"/aggregate_facts/1":{"kind":"scalar_value","label":"layout","value":"2.426","unit":"ms","role":"principal_answer"}}`))
	rechecked, err := emit.Execute(bus, partial)
	draft, paths := bus.Mutable.InvestigationCompletionDraft()
	if err != nil || rechecked.Success || len(paths) != 1 || paths[0] != "/aggregate_facts/2/kind" ||
		!strings.Contains(string(draft), "122.469") || !strings.Contains(string(draft), "keep the independent finding") {
		t.Fatalf("full recheck lost a finding or missed the remaining violation: %v %s %s", paths, draft, rechecked.Summary)
	}
}

func TestFrameIndependentAnalysisOwnsConclusion(t *testing.T) {
	const draft = `{"result_kind":"resolved","native_fact_handoff":{"interpretation_role":"independent_analysis","interpretation_units":[{"text":"未查到持锁方","support_refs":["t:10"]}]}}`
	refs := map[string]string{"m1": "timeline|table"}
	got := string(expandFrameMeasurementRefs([]byte(draft), refs))
	if !strings.Contains(got, `"reason":"Complete"`) || strings.Count(got, "未查到持锁方") != 1 || !strings.Contains(got, "t:10") {
		t.Fatal(got)
	}
	for _, original := range []string{
		strings.Replace(draft, "resolved", "unresolved", 1),
		strings.Replace(draft, "resolved", "absence", 1),
		strings.Replace(draft, "independent_analysis", "native_fact_restatement", 1),
		strings.Replace(draft, "{", `{"reason":"explicit",`, 1),
		`{"result_kind":"resolved","native_fact_handoff":{"interpretation_role":"independent_analysis","interpretation_units":[]}}`,
	} {
		if out := string(expandFrameMeasurementRefs([]byte(original), refs)); out != original {
			t.Fatal(out)
		}
	}
}

func TestFrameRejectedEvidenceUsesPatchWithRetainedDraft(t *testing.T) {
	for _, code := range []string{"selected_frame_evidence", "paired_frame_evidence"} {
		e := &answerDocumentEvaluator{}
		result := &types.ToolResult{
			ToolName: "emit_answer_document",
			Repair:   &types.ToolRepair{Code: code, Hint: "Use emit_answer_document_patch to fix the incorrect measurement window."},
		}
		got := e.emitAnswerDocumentRejectSignal(ctxWithAnswerPatchBase(), LoopObservation{Phase: PhaseMidLoop, LastToolResult: result})
		if !e.preferPatchNext || !got.HintRequested || !strings.Contains(got.Hint, "measurement window") || strings.Contains(got.Hint, "FULL previous payload") {
			t.Fatalf("%s should retain the diagnostic and offer a patch: %+v", code, got)
		}
	}
}

func TestFrameRejectedCompletionOnlyRequestsNamedField(t *testing.T) {
	ctx := nativeFactHandoffContextHMC247(t, true)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FrameCausalityRequested = true
	ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
	ctx.Stage = types.StageExplore
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	bus.Mutable.SetInvestigationCompletionDraft([]byte(`{"reason":"keep","confidence":"low"}`), []string{"/confidence"})
	call := llm.ToolCall{Name: explorerCompletionToolName}
	result := types.ToolResult{ToolName: call.Name, Repair: &types.ToolRepair{Code: "completion_field_repair"}}
	patch := newExplorerMeasurementPatch(bus, call, result)
	if patch == nil || !patch.keepHistory || !strings.Contains(string(patch.schema.Parameters), `"required":["/confidence"]`) || strings.Contains(string(patch.schema.Parameters), `"reason"`) {
		t.Fatal("expected only the confidence correction with evidence in context")
	}
	if got := string(patch.expand([]byte(`{"/confidence":"medium"}`))); got != `{"repair_patch":{"/confidence":"medium"}}` {
		t.Fatal(got)
	}
}
