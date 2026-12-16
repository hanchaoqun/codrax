package tool

import (
	"encoding/json"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestInvestigationCompletionObjectSchemaAndRequiredFields(t *testing.T) {
	emit := &EmitInvestigationComplete{}
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(emit.Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	if string(schema["type"]) != "\"object\"" || schema["anyOf"] != nil || schema["oneOf"] != nil || schema["allOf"] != nil {
		t.Fatalf("incompatible root schema")
	}
	for _, raw := range []string{`{"confidence":"high","result_kind":"resolved"}`, `{"reason":"filled","result_kind":"resolved"}`, `{"reason":"filled","confidence":"high"}`, `{"repair_patch":{"/reason":"filled"}}`} {
		ctx := &types.BusContext{Mutable: types.NewMutableState("frame"), PipelineStage: types.StageExplore}
		result, err := emit.Execute(ctx, json.RawMessage(raw))
		if err != nil || result.Success {
			t.Fatalf("accepted incomplete completion %s: %v %v", raw, result, err)
		}
	}
}
