package agent

import (
	"encoding/json"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestComparisonScopeRepairStaysCompact(t *testing.T) {
	const request = "Compare baseline /a.trace and current /b.trace"
	const draft = `{
 "intent":"explain","scenario":"generic","complexity":"moderate","keywords":["trace","operation","wait"],"entities":["trace"],"question_kind":"mechanism",
 "intent_confidence":0.9,"complexity_confidence":0.9,"kind_confidence":0.9,
 "predicates":{"is_scalar_answer":false,"is_role_locate_lookup":false,"is_count_question":false,"is_cross_component":false,"is_relational_lookup":false,"is_category_enumeration":false,"is_history_lookup":false,"is_diagnostic_question":false,"has_per_member_table":false},
 "diagnostic_profile":{"is_diagnostic":false,"current_risk":false,"historical_regression":false,"current_version_check":false,"confidence":0.9},
 "answer_role_profile":{"is_role_binding_requested":false,"confidence":0.9},
 "error_granularity_profile":{"is_granularity_question":false,"confidence":0.9},
 "history_selection_profile":{"mode":"not_applicable","item_kind":"not_applicable","confidence":0.9},
 "completeness_obligation":{"required":false,"source_quote":""},"predicate_axis":"",
 "call_chain_endpoints":{"source":"","sink":"","sink_mode":"exact","runtime_selection_required":false,"runtime_selection_source_quote":""},
 "runtime_selection_profile":{"is_selection_question":false,"source_quote":"","confidence":0.9},
 "requested_answer_dimensions":{"is_dimensioned_answer":false,"confidence":0.9},
 "runtime_target_profile":{"declaration":"no_named_target","confidence":0.9},
 "runtime_question_profile":{"scope":"unspecified","runtime_work_relation_requested":false,"frame_causality_requested":false,"confidence":0.9},
 "rationale":"saved-classification",`
	const scope = `"runtime_artifact_scope_profile":{"requested_scope":"unspecified","confidence":1,"comparison":{"baseline":{"path":"/a.trace","source_quote":"baseline"},"current":{"path":"/b.trace","source_quote":"current"}}}`
	firstFix := strings.Replace(scope, `"source_quote":"baseline"`, `"source_quote":"/a.trace"`, 1)
	finalFix := strings.Replace(firstFix, `"source_quote":"current"`, `"source_quote":"/b.trace"`, 1)
	replies := []string{draft + scope + "}", "{" + firstFix + "}", "{" + finalFix + "}"}
	capture := &hmc376Adapter{window: 200000, script: func(n int) (llm.Response, error) {
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: []string{"initial", "baseline", "current"}[n-1], Name: "emit_analysis", Params: json.RawMessage(replies[n-1])}}}, nil
	}}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnalysis{})
	bus := &types.BusContext{Mutable: types.NewMutableState(request)}
	ctx := ctxbuilder.BuildAgentContext(bus, types.AgentAnalyzer, types.StageAnalyze)
	out, err := NewAnalyzerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 3}).Execute(ctx, traceTeachingSkill(t, "analysis-skill"))
	for i := range capture.messages {
		t.Logf("request %d estimated bytes %d", i+1, capture.size(i))
		if i == 0 {
			continue
		}
		if len(capture.messages[i]) != 1 || len(capture.tools[i]) != 1 || capture.tools[i][0].Name != "emit_analysis" || strings.Contains(string(capture.tools[i][0].Parameters), "runtime_target_profile") {
			t.Fatalf("round %d lost scope-only projection", i+1)
		}
		body := capture.messages[i][0].Content
		if !strings.Contains(body, request) || !strings.Contains(body, []string{"", "comparison.baseline.source_quote", "comparison.current.source_quote"}[i]) || strings.Contains(body, "saved-classification") {
			t.Fatalf("round %d wrong repair context: %s", i+1, body)
		}
	}
	if err != nil || out == nil || out.Error != "" || out.AnalysisIR == nil || len(capture.messages) != 3 {
		t.Fatalf("failed correction: %v %+v", err, out)
	}
	got := out.AnalysisIR.RequestModel
	pair := got.RuntimeArtifactScopeProfile.Comparison
	if got.Intent != types.IntentExplain || pair.Baseline.SourceQuote != "/a.trace" || pair.Current.SourceQuote != "/b.trace" {
		t.Fatal("lost original decisions or corrected sources")
	}
}

func TestComparisonScopeRepairCannotDropComparison(t *testing.T) {
	call := llm.ToolCall{Name: "emit_analysis", Params: json.RawMessage(`{"intent":"explain","runtime_artifact_scope_profile":{"requested_scope":"unspecified","comparison":{"baseline":{"path":"a","source_quote":"old"},"current":{"path":"b","source_quote":"new"}}}}`)}
	result := types.ToolResult{ToolName: call.Name, Repair: &types.ToolRepair{Code: tool.EmitAnalysisComparisonScope, Fields: []string{"runtime_artifact_scope_profile"}}}
	patch := newAnalyzerDecisionPatch(&types.AgentContext{Objective: "old a and new b"}, call, result)
	for _, raw := range []string{
		`{"runtime_artifact_scope_profile":{"requested_scope":"unspecified","confidence":1}}`,
		`{"runtime_artifact_scope_profile":{"requested_scope":"unspecified","comparison":null,"confidence":1}}`,
		`{"intent":"trace","runtime_artifact_scope_profile":{"comparison":{}}}`,
	} {
		var kept map[string]json.RawMessage
		if err := json.Unmarshal(patch.expand([]byte(raw)), &kept); err != nil || string(kept["intent"]) != `"explain"` || !strings.Contains(string(kept["runtime_artifact_scope_profile"]), `"baseline"`) {
			t.Fatalf("lost comparison draft on %s", raw)
		}
	}
}
