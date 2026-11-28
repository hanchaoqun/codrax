package agent

import (
	"encoding/json"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
)

// Row IDs are local to their table (every event table numbers its rows
// event-1, event-2, ...): an ID a message lists for one table does not show
// the same ID of another table. A request whose preview lists the rows of
// table A only, while the schema offers the rows of tables A and B, is not
// closed: B's event-2 is in no message. The check must key a row ID by the
// observation_id branch that offers it.
func TestAnswerRequestIdentityClosureKeysTableLocalRowIDsByTheirTable(t *testing.T) {
	branch := func(id string, rows ...string) map[string]any {
		return map[string]any{
			"if": map[string]any{"properties": map[string]any{"observation_id": map[string]any{"const": id}}},
			"then": map[string]any{"properties": map[string]any{"event_selection": map[string]any{"properties": map[string]any{
				"row_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": rows}}}}}},
		}
	}
	schema, _ := json.Marshal(map[string]any{"type": "object", "properties": map[string]any{"runtime_measurement": map[string]any{
		"then": map[string]any{"allOf": []any{branch("table-A#event_search_inventory", "event-1", "event-2"), branch("table-B#event_search_inventory", "event-1", "event-2")}},
	}}})
	tools := []llm.ToolSchema{{Name: "emit_answer_document", Parameters: json.RawMessage(schema)}}
	messages := []llm.Message{{Role: "user", Content: `- {"inventory":{"selector_row_ids":["event-1","event-2"]},"observation_id":"table-A#event_search_inventory"}` + "\n" +
		`- observation_id="table-B#event_search_inventory" (its rows are not listed)`}}
	if unshown := AnswerRequestIdentityClosure(messages, tools); len(unshown) == 0 {
		t.Fatal("table B's row IDs are listed by no message, yet the closure check finds every identity shown")
	}
}

// A table-local row ID is shown by a line that names its table and carries
// the ID as a whole token, and by nothing else: not by the same ID listed
// for another table, not by a longer ID that starts or ends with it, not by
// a line that does not name the table. A branch whose row IDs a
// wire-compacted schema keeps under $defs is keyed the same way. What the
// check reports names the table, once per table.
func TestAnswerRequestIdentityClosureShowsATableLocalRowIDOnlyAsAWholeTokenOnItsTablesLine(t *testing.T) {
	branch := func(id string, rows ...string) map[string]any {
		return map[string]any{
			"if": map[string]any{"properties": map[string]any{"observation_id": map[string]any{"const": id}}},
			"then": map[string]any{"properties": map[string]any{"event_selection": map[string]any{"properties": map[string]any{
				"row_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": rows}}}}}},
		}
	}
	referred := map[string]any{
		"if": map[string]any{"properties": map[string]any{"observation_id": map[string]any{"const": "table-D"}}},
		"then": map[string]any{"properties": map[string]any{"event_selection": map[string]any{"properties": map[string]any{
			"row_ids": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/rows"}}}}}},
	}
	schema, _ := json.Marshal(map[string]any{"type": "object", "$defs": map[string]any{"rows": map[string]any{"type": "string", "enum": []string{"event-1"}}},
		"properties": map[string]any{"runtime_measurement": map[string]any{
			"then": map[string]any{"allOf": []any{
				branch("table-A", "event-1", "event-2"),
				branch("table-B", "event-1", "event-2"),
				branch("table-C", "event-3"),
				referred,
			}},
		}}})
	tools := []llm.ToolSchema{{Name: "emit_answer_document", Parameters: json.RawMessage(schema)}}
	messages := []llm.Message{
		{Role: "user", Content: `- {"inventory":{"selector_row_ids":["event-1","event-2"]},"observation_id":"table-A"}`},
		{Role: "user", Content: `- {"inventory":{"selector_row_ids":["event-21","sub-event-1"]},"observation_id":"table-B"}` + "\n" + `- observation_id="table-C"` + "\n" + `- rows event-3 of another listing` + "\n" + `- observation_id="table-D" (its rows are not listed)`},
	}
	got := AnswerRequestIdentityClosure(messages, tools)
	want := []AnswerRequestUnshownIdentity{
		{Tool: "emit_answer_document", Property: "row_ids", Value: "event-1", Table: "table-B"},
		{Tool: "emit_answer_document", Property: "row_ids", Value: "event-2", Table: "table-B"},
		{Tool: "emit_answer_document", Property: "row_ids", Value: "event-3", Table: "table-C"},
		{Tool: "emit_answer_document", Property: "row_ids", Value: "event-1", Table: "table-D"},
	}
	if len(got) != len(want) {
		t.Fatalf("unshown identities:\n got %+v\nwant %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("unshown identities:\n got %+v\nwant %+v", got, want)
		}
	}
	// The observation ids themselves are identities of the whole request,
	// shown anywhere in the messages; the row IDs of table A are shown.
	messages = append(messages, llm.Message{Role: "user", Content: `- {"inventory":{"selector_row_ids":["event-1","event-2"]},"observation_id":"table-B"}` + "\n" + `- observation_id="table-C" lists event-3.` + "\n" + `- observation_id="table-D" lists event-1`})
	if unshown := AnswerRequestIdentityClosure(messages, tools); len(unshown) != 0 {
		t.Fatalf("every table's rows are listed on its own line, got %+v", unshown)
	}
}
