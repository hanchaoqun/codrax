package agent

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameSchemaExactWorkAndMeasurementChoices(t *testing.T) {
	choices := []any{}
	for _, pair := range [][2]string{{"a", "yes"}, {"a", "no"}, {"b", "no"}, {"b", "yes"}, {"c", "no"}} {
		choices = append(choices, map[string]any{
			"type": "object", "required": []string{"observation_id", "conclusion", "block_id"}, "additionalProperties": false,
			"properties": map[string]any{"observation_id": map[string]string{"const": pair[0]}, "conclusion": map[string]string{"const": pair[1]}, "block_id": map[string]string{"type": "string"}},
		})
	}
	first := map[string]string{"observation_id": strings.Repeat("x", 110), "view": "window"}
	second := map[string]string{"observation_id": "b", "view": "thread"}
	field := map[string]any{"oneOf": choices}
	measurement := map[string]any{"else": map[string]any{"enum": []any{first, second}, "type": "object"}}
	schema := map[string]any{
		"maximum": int64(9007199254740993),
		"properties": map[string]any{
			"runtime_work_binding": field,
			"blocks":               map[string]any{"items": map[string]any{"properties": map[string]any{"runtime_work_relation": field, "runtime_measurement": measurement}}},
		},
		"$defs": map[string]any{"shared_schema_7": map[string]any{"properties": map[string]any{"runtime_measurement": map[string]any{"enum": []any{first}}}}},
	}
	raw, _ := json.Marshal(schema)
	before := bytes.Clone(raw)
	got := compactFrameAnswerSchema(raw)
	if len(got) >= len(raw) || !bytes.Equal(raw, before) || !bytes.Equal(got, compactFrameAnswerSchema(got)) || !bytes.Contains(got, []byte("9007199254740993")) {
		t.Fatalf("not a stable, smaller copy: %s", got)
	}
	var root map[string]any
	if err := json.Unmarshal(got, &root); err != nil {
		t.Fatal(err)
	}
	p := root["properties"].(map[string]any)
	fields := p["blocks"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	for _, v := range []any{p["runtime_work_binding"], fields["runtime_work_relation"]} {
		branches := v.(map[string]any)["oneOf"].([]any)
		if len(branches) != 2 {
			t.Fatal(branches)
		}
		for i, branch := range branches {
			row := branch.(map[string]any)
			props := row["properties"].(map[string]any)
			if len(row["required"].([]any)) != 3 || row["additionalProperties"] != false || props["block_id"] == nil {
				t.Fatal(row)
			}
			ids := props["observation_id"].(map[string]any)["enum"]
			conclusions := props["conclusion"].(map[string]any)
			if i == 0 && (!reflect.DeepEqual(ids, []any{"a", "b"}) || !reflect.DeepEqual(conclusions["enum"], []any{"no", "yes"})) ||
				i == 1 && (!reflect.DeepEqual(ids, []any{"c"}) || conclusions["const"] != "no") {
				t.Fatal(row)
			}
		}
	}
	sub := fields["runtime_measurement"].(map[string]any)["else"].(map[string]any)
	alternatives := sub["anyOf"].([]any)
	if len(alternatives) != 2 || sub["enum"] != nil || sub["type"] != "object" || alternatives[0].(map[string]any)["$ref"] != "#/$defs/shared_schema_7/properties/runtime_measurement" {
		t.Fatal(sub)
	}
	extra, _ := json.Marshal(alternatives[1])
	if string(extra) != "{\"enum\":[{\"observation_id\":\"b\",\"view\":\"thread\"}]}" {
		t.Fatal(string(extra))
	}
	// A different view for the same observation must not enlarge the allowed set.
	schema["$defs"] = map[string]any{"shared_schema_7": map[string]any{"properties": map[string]any{"runtime_measurement": map[string]any{"enum": []any{map[string]string{"observation_id": first["observation_id"], "view": "other"}}}}}}
	raw, _ = json.Marshal(schema)
	if bytes.Contains(compactFrameAnswerSchema(raw), []byte("anyOf")) {
		t.Fatal("foreign view admitted")
	}
	tool := []llm.ToolSchema{{Name: "emit_answer_document", Parameters: raw}}
	if !reflect.DeepEqual(requestToolSchemas(&types.AgentContext{Stage: types.StageFinalize}, tool), llm.CompactToolSchemas(tool)) {
		t.Fatal("non-frame tool changed")
	}
}

func TestFrameBudgetLedgerColumnsAndScopedRows(t *testing.T) {
	g := answerDocNativeDeferredGroups{identity: &types.AnswerRequestIdentity{}}
	g.identity.EnableFramePresentation()
	for i, src := range []string{"target.trace", "base.trace"} {
		rec := types.ObservationPromptRecord{ID: []string{"one", "two"}[i], Producer: "query", Source: src, Claim: src + " claim", Negative: i == 1, Span: "lines 8-10"}
		g.generic = append(g.generic, planAnswerDocObservationRecord(rec, "", "window"))
	}
	p := g.planGeneric(types.ObservationLedger{}, &answerDocNativePresentationReceipt{})
	p.identity = g.identity
	for _, inventory := range []bool{false, true} {
		got := p.render(inventory)
		if p.bytes(inventory) != len(got) || strings.Count(got, "producer=") != 1 || strings.Count(got, "[L1]") != 2 || strings.Count(got, "negative=true") != 1 {
			t.Fatal(got)
		}
		for _, value := range []string{"one", "two", "target.trace claim", "base.trace claim", "lines 8-10", "window"} {
			if !strings.Contains(got, value) {
				t.Fatal(got)
			}
		}
	}
	n := types.TraceCausalProjectionNode{Subject: "main", EvidenceID: "o1", EffectiveImpactMS: 5}
	rows := frameDecisionRows{0: {n}}
	if rows.reference(0, n) != "A1.1" || rows.reference(1, n) != "" {
		t.Fatal("crossed trace projections")
	}
	n.EffectiveImpactMS = 4
	if rows.reference(0, n) != "" {
		t.Fatal("merged unequal attributions")
	}
}

func TestFrameBudgetSnapshotEndsWithInstruction(t *testing.T) {
	ctx := hmosBusinessIOFinalizerContext(t)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FrameCausalityRequested = true
	ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	ctx.FinalizerPromptView = view
	cloned := types.BuildAnswerSemanticViewForAgentContext(ctx)
	cloned.RuntimeWorkRelationContract.Rows[0].ObservationID = "changed"
	if view.RuntimeWorkRelationContract.Rows[0].ObservationID == "changed" {
		t.Fatal("aliased semantic contract")
	}
	ctx.FinalizerPromptView = nil
	eval := &answerDocumentEvaluator{mu: ctx.Mutable}
	got := eval.BuildInitialInstruction(ctx, traceTeachingSkill(t, "answer-document-skill"))
	if got == "" || ctx.FinalizerPromptLedger != nil || ctx.FinalizerPromptView != nil || ctx.FinalizerPromptProjections != nil {
		t.Fatal("invalid dispatch lifetime")
	}
}
