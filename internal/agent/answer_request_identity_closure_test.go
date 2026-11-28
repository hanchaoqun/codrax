package agent

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
)

// The closure check reads every identity a schema accepts by enum or const:
// plain values, the string fields of an object enum, values behind a
// reference into the compacted definitions, nested properties; it leaves
// the declared vocabulary alone and reports what no message shows, once.
func TestAnswerRequestIdentityClosureReportsWhatNoMessageShows(t *testing.T) {
	schema := `{
	  "type": "object",
	  "$defs": {"shared": {"type": "string", "enum": ["field-shown", "field-unshown"]}},
	  "properties": {
	    "kind": {"enum": ["table", "nowhere-kind"]},
	    "verdict": {"oneOf": [{"properties": {"conclusion": {"const": "machine_token"}, "native_participant": {"enum": ["rt_thread_described_in_its_branch"]}}}]},
	    "runtime_measurement": {"type": "object", "enum": [{"observation_id": "obs-shown", "view": "members"}, {"observation_id": "obs-unshown", "view": "summary"}],
	      "properties": {"event_selection": {"type": "object", "properties": {
	        "row_ids": {"type": "array", "items": {"type": "string", "enum": ["row-shown", "row-unshown"]}},
	        "field_keys": {"type": "array", "items": {"$ref": "#/$defs/shared"}},
	        "group_by": {"type": "array", "items": {"$ref": "#/$defs/shared"}}}}}},
	    "evidence_id": {"const": "evidence-unshown"},
	    "allOf": [{"if": {"properties": {"observation_id": {"const": "obs-in-branch"}}}}]
	  }
	}`
	tools := []llm.ToolSchema{{Name: "answer", Parameters: json.RawMessage(schema)}, {Name: "other", Parameters: json.RawMessage(`{"properties":{"x":{"const":"row-shown"}}}`)}}
	messages := []llm.Message{{Role: "system", Content: "rows: row-shown"}, {Role: "user", Content: "obs-shown field-shown"}}
	got := AnswerRequestIdentityClosure(messages, tools)
	want := []AnswerRequestUnshownIdentity{
		{Tool: "answer", Property: "evidence_id", Value: "evidence-unshown"},
		{Tool: "answer", Property: "field_keys", Value: "field-unshown"},
		{Tool: "answer", Property: "group_by", Value: "field-unshown"},
		{Tool: "answer", Property: "observation_id", Value: "obs-in-branch"},
		{Tool: "answer", Property: "observation_id", Value: "obs-unshown"},
		{Tool: "answer", Property: "row_ids", Value: "row-unshown"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unshown identities:\n got %+v\nwant %+v", got, want)
	}
	if unshown := AnswerRequestIdentityClosure(append(messages, llm.Message{Role: "user", Content: "evidence-unshown field-unshown obs-in-branch obs-unshown row-unshown"}), tools); len(unshown) != 0 {
		t.Fatalf("a request that shows every identity is closed, got %+v", unshown)
	}
}
