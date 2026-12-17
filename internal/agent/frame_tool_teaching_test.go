package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
)

func TestFramePromptSharesOnlyIdenticalInstructions(t *testing.T) {
	repeated := strings.Repeat("Keep these exact scope limits on the selected frame. ", 2)
	repeated = strings.ReplaceAll(strings.TrimSpace(repeated), ". Keep", ", keep")
	overview := strings.Repeat("preserve the evidence ", 5) + "."
	dynamic := "Completed queries for " + repeated + "\n"
	p, _ := json.Marshal(map[string]any{"properties": map[string]any{
		"view": map[string]any{"description": repeated + " " + overview + " Keep row 2.", "enum": []any{map[string]any{"description": repeated}}, "maximum": json.Number("9007199254740993")},
	}, "required": []string{"view"}})
	tools := []llm.ToolSchema{{Name: "trace_query", Description: dynamic + overview + " " + repeated, Parameters: p}}
	before, _ := json.Marshal(tools)
	messages := []llm.Message{{Role: "system", Content: "Important. " + repeated}, {Role: "user", Content: overview}}
	got := compactFrameToolTeaching(messages, tools, false)
	after, _ := json.Marshal(tools)
	if string(after) != string(before) || got[0].Description != dynamic+overview || string(got[0].Parameters) != strings.Replace(string(p), repeated+" "+overview+" Keep row 2.", "Keep row 2.", 1) {
		t.Fatalf("unexpected schema or lost constraints: %+v %s", got[0].Description, got[0].Parameters)
	}
	if !reflect.DeepEqual(compactFrameToolTeaching(messages[1:], tools, false), tools) || uniqueFrameTeaching(repeated, frameTeachingSentences("Do not "+repeated), nil) != repeated {
		t.Fatal("matched user text or part of a different instruction")
	}
}

func TestFramePromptQueryHistoryRequiresFullMatch(t *testing.T) {
	const target = `{"path":"target","time_start":3,"view":"events"}`
	const baseline = `{"path":"baseline","time_start":3,"view":"events"}`
	text := strings.Repeat("observed 45ms with scope limits\n", 12)
	var m []llm.Message
	for i, p := range []string{target, baseline, target, target, strings.Replace(target, "3", "4", 1)} {
		id := string(rune('a' + i))
		m = append(m, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: id, Name: "trace_query", Params: json.RawMessage(p)}}}, llm.Message{Role: "tool", ToolCallID: id, Content: text})
	}
	m[7].Content += "different"
	got, visible := compactFrameQueryHistory(m)
	if visible[baseline] != 2 || visible[target] != 4 || m[5].Content != text || !strings.Contains(got[5].Content, "#1") {
		t.Fatalf("bad reference: %v %s", visible, got[5].Content)
	}
	got[5] = m[5]
	if !reflect.DeepEqual(got, m) {
		t.Fatal("changed another source, time, result or argument")
	}
	m[1].Content = "[earlier tool result elided — 1000 bytes.]"
	got, _ = compactFrameQueryHistory(m)
	if !reflect.DeepEqual(got, m) {
		t.Fatal("dangling reference to pruned history")
	}
}

func TestFramePromptRowAliasesBoundToView(t *testing.T) {
	fields := map[string]any{
		"runtime_measurements": map[string]any{"items": map[string]any{"enum": []any{
			map[string]string{"observation_id": "target", "view": "summary"}, map[string]string{"observation_id": "base", "view": "summary"}}}},
	}
	var units any
	if err := json.Unmarshal([]byte(`{"items":{"properties":{"native_refs":{"items":{"oneOf":[{"description":"base scope","properties":{"observation_id":{"enum":["base"]},"view":{"enum":["summary"]},"row_indices":{"items":{"maximum":3}}}}]}}}}}`), &units); err != nil {
		t.Fatal(err)
	}
	fields["interpretation_units"] = units
	raw, _ := json.Marshal(map[string]any{"properties": map[string]any{"native_fact_handoff": map[string]any{"properties": fields}}})
	tools := []llm.ToolSchema{{Name: explorerCompletionToolName, Parameters: raw}}
	wire, keys := shortFrameMeasurementRefs(tools)
	if keys["m2"] != "base|summary" || !strings.Contains(string(wire[0].Parameters), `"enum":["m2"]`) || !strings.Contains(string(wire[0].Parameters), `"maximum":3`) || !strings.Contains(string(tools[0].Parameters), `"enum":["base"]`) {
		t.Fatal(string(wire[0].Parameters))
	}
	draft := `{"native_fact_handoff":{"interpretation_units":[{"native_refs":[{"observation_id":"m2","row_indices":[0,3],"view":"summary"},{"observation_id":"m1","view":"timeline"}],"text":"m2"}],"runtime_measurements":[{"observation_id":"m1","view":"summary"}]},"reason":"m1","value":9007199254740993}`
	want := strings.Replace(strings.Replace(draft, `"m2"`, `"base"`, 1), `"m1","view":"summary"`, `"target","view":"summary"`, 1)
	if got := string(expandFrameMeasurementRefs([]byte(draft), keys)); got != want {
		t.Fatal(got)
	}
}
