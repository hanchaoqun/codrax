package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameQueryBatchPreservesScopeAndBudget(t *testing.T) {
	ctx := &types.AgentContext{Stage: types.StageExplore, Mutable: types.NewMutableState("pair")}
	tools := []llm.ToolSchema{{Name: "trace_query", Parameters: json.RawMessage(`{"properties":{"view":{"type":"string"}}}`)}}
	ctx.Mutable.SetExploreBudget(&types.ExploreBudget{PerToolCap: map[string]int{"trace_query": 1}, OverallCap: 5})
	if _, n := offerFrameQueryBatch(ctx, tools); n != 0 {
		t.Fatal("only one query remains")
	}
	ctx.Mutable.SetExploreBudget(&types.ExploreBudget{PerToolCap: map[string]int{"trace_query": 4}, OverallCap: 5})
	wire, n := offerFrameQueryBatch(ctx, tools)
	if n != 4 || !strings.Contains(string(wire[0].Parameters), "additional_frame_views") || strings.Contains(string(tools[0].Parameters), "additional_frame_views") {
		t.Fatal("wrong wire surface")
	}
	const input = `{"source":"path","path":"target","pid":33474,"platform":"android_atrace","time_start":"15461.263530","time_end":15461.385999,"view":"wakeup_chain","max_depth":6,"include_window_stats":false,"additional_frame_views":[{"view":"critical_blocking_calls","limit":20}]}`
	calls := []llm.ToolCall{{ID: "first", Name: "trace_query", Params: json.RawMessage(input)}, {ID: "other", Name: "trace_query", Params: json.RawMessage(strings.NewReplacer("target", "baseline", "33474", "38526").Replace(input))}}
	got := expandFrameQueries(calls, n)
	if len(got) != 4 || got[0].ID != "first" || got[2].ID != "other" || got[1].ID == "" || got[1].ID == got[3].ID {
		t.Fatalf("invocations: %+v", got)
	}
	for i, c := range got {
		var v map[string]json.RawMessage
		if err := json.Unmarshal(c.Params, &v); err != nil {
			t.Fatal(err)
		}
		if string(v["path"]) != []string{`"target"`, `"baseline"`}[i/2] || string(v["pid"]) != []string{"33474", "38526"}[i/2] || string(v["time_start"]) != `"15461.263530"` || string(v["time_end"]) != "15461.385999" || string(v["platform"]) != `"android_atrace"` || v["additional_frame_views"] != nil || (i%2 == 1) != (v["limit"] != nil) || (i%2 == 0) != (v["max_depth"] != nil && string(v["include_window_stats"]) == "false") {
			t.Fatal(string(c.Params))
		}
	}
	for _, bad := range []string{strings.Replace(input, `"limit":20`, `"pid":99`, 1), strings.Replace(input, `"max_depth":6`, `"event_types":["irq"]`, 1), strings.Replace(input, `"pid":33474,`, "", 1), strings.Replace(input, "critical_blocking_calls", "unknown", 1)} {
		rejected := expandFrameQueries([]llm.ToolCall{{Name: "trace_query", Params: json.RawMessage(bad)}}, n)
		if len(rejected) != 1 || rejected[0].ParamSchemaValidationError == "" {
			t.Fatal("silently changed scope", bad)
		}
	}
}

func TestFrameFindingReviewUsesOnlyShownUnits(t *testing.T) {
	ctx, selected := hmc303BusinessReference(t)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FrameCausalityRequested = true
	ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
	units := make([]types.InvestigationInterpretationUnit, 8)
	for i := range units {
		units[i] = types.InvestigationInterpretationUnit{Text: fmt.Sprintf("Finding %d. ", i) + strings.Repeat("A source observation. ", 18), Boundaries: []string{"No causal edge.", "Separate window."}, SupportRefs: []string{"trace:11"}}
	}
	units[6].Text += "\n\nThis paragraph could be moved to the appendix."
	raw, _ := json.Marshal(map[string]any{"reason": "Complete", "confidence": "high", "result_kind": "resolved", "native_fact_handoff": map[string]any{"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{selected}, "interpretation_role": "independent_analysis", "interpretation_units": units}})
	r, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !r.Success {
		t.Fatalf("completion: %v %s", err, r.Summary)
	}
	p := &answerDocNativePresentationReceipt{promptBudget: &finalizerPromptBudget{}}
	reduced := answerDocSeparatedNativeFactHandoff(ctx, p)
	if !strings.Contains(reduced.text, "Interpretation is partial") || len(p.frameUnits) >= 8 {
		t.Fatal("tight budget lost", reduced.text)
	}
	p.promptBudget.frameInterpretationSpare = 8192
	all := answerDocSeparatedNativeFactHandoff(ctx, p)
	if len(p.frameUnits) != 7 || p.frameUnits[6] != "" || !strings.Contains(all.text, "unit[6]") || !strings.Contains(all.text, "unit[7]") || !strings.Contains(all.text, "advisory only") {
		t.Fatal(all.text)
	}
	const doc = `{"blocks":[{"kind":"section","id":"s","claim_uses":[{"id":"c"}],"text":{"investigation_unit":7}},{"kind":"summary","text":"Lead."}]}`
	call := llm.ToolCall{Params: json.RawMessage(doc)}
	expandFrameFindings(&call, p.frameUnits)
	var result struct {
		Blocks []struct {
			Text   string
			Claims []any `json:"claim_uses"`
		}
	}
	if json.Unmarshal(call.Params, &result) != nil || result.Blocks[0].Text != units[7].Text+" No causal edge. Separate window." || len(result.Blocks[0].Claims) != 1 || result.Blocks[1].Text != "Lead." {
		t.Fatal(string(call.Params))
	}
	for _, bad := range []string{strings.Replace(doc, "section", "summary", 1), strings.Replace(doc, "7", "8", 1), strings.Replace(doc, "7", "null", 1), strings.Replace(doc, "7", `7,"omit_boundaries":true`, 1)} {
		c := llm.ToolCall{Params: json.RawMessage(bad)}
		expandFrameFindings(&c, p.frameUnits)
		if c.ParamSchemaValidationError == "" || string(c.Params) != bad {
			t.Fatal("invalid reference accepted", bad)
		}
	}
	ctx.Mutable.SetInvestigationComplete("reset")
	restored := &answerDocNativePresentationReceipt{}
	answerDocSeparatedNativeFactHandoff(ctx, restored)
	if len(restored.frameUnits) != 0 {
		t.Fatal("stale draft remained selectable")
	}
}
