package agent

import (
	"encoding/json"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
)

func TestFrameMeasurementWireSchemaKeepsExactReceiptPairs(t *testing.T) {
	const roster = `{"type":"array","items":{"type":"object","required":["observation_id","view"],"additionalProperties":false,"properties":{"observation_id":{"type":"string"},"view":{"type":"string"}},"enum":[{"observation_id":"first","view":"summary"},{"observation_id":"second","view":"timeline"}]}}`
	const raw = `{"type":"object","properties":{"native_fact_handoff":{"properties":{"runtime_measurements":` + roster + `,"answer_display":` + roster + `}},"runtime_measurement_member_sets":` + roster + `}}`
	source := []llm.ToolSchema{{Name: explorerCompletionToolName, Parameters: json.RawMessage(raw)}}
	wire, aliases := shortFrameMeasurementRefs(source)
	if string(source[0].Parameters) != raw || aliases["m1"] != "first|summary" || aliases["m2"] != "second|timeline" {
		t.Fatal("canonical validation schema or alias binding changed")
	}
	var root map[string]any
	if err := json.Unmarshal(wire[0].Parameters, &root); err != nil {
		t.Fatal(err)
	}
	props := frameSchemaObject(root, "properties")
	fields := frameSchemaObject(props, "native_fact_handoff", "properties")
	for _, tc := range []struct {
		table map[string]any
		ids   [2]string
	}{
		{frameSchemaObject(fields, "runtime_measurements"), [2]string{"m1", "m2"}},
		{frameSchemaObject(fields, "answer_display"), [2]string{"first", "second"}},
		{frameSchemaObject(props, "runtime_measurement_member_sets"), [2]string{"first", "second"}},
	} {
		item := frameSchemaObject(tc.table, "items")
		choices, _ := item["oneOf"].([]any)
		if item["enum"] != nil || len(choices) != 2 || item["additionalProperties"] != false || len(item["required"].([]any)) != 2 {
			t.Fatalf("invalid item contract: %v", item)
		}
		for i, view := range []string{"summary", "timeline"} {
			choice := frameSchemaObject(choices[i].(map[string]any), "properties")
			for k, expected := range map[string]string{"observation_id": tc.ids[i], "view": view} {
				values := frameSchemaObject(choice, k)["enum"].([]any)
				if len(values) != 1 || values[0] != expected {
					t.Fatalf("unexpected %s pairing: %v", k, values)
				}
			}
		}
	}
}
