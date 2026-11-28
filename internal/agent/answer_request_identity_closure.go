package agent

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
)

// AnswerRequestUnshownIdentity is one string an answer tool's schema accepts
// as an identity that no message of the same request shows: the model could
// only guess it.
type AnswerRequestUnshownIdentity struct {
	Tool     string
	Property string
	Value    string
	// Table is the observation_id of the table a table-local identity
	// belongs to; empty for an identity of the whole request.
	Table string `json:",omitempty"`
}

// answerRequestOpaqueVocabulary are the schema properties whose accepted
// strings need no message to be chosen: the answer contract's own closed
// vocabulary (block kinds, views, claim forms, relation and disclosure words,
// the typed decision's machine conclusion tokens), whose meaning the schema
// states beside it, and the native diagram participants, each offered as a
// schema branch of its own whose description names the observed thread it
// stands for. Every other enum or const string is an identity a producer of
// the request published, and a message must show it.
var answerRequestOpaqueVocabulary = map[string]bool{
	"kind": true, "view": true, "claim_form": true, "surface_role": true,
	"trace_causal_claim_caliber": true, "addition": true, "candidate_role": true,
	"physical_relation": true, "scope_disclosure": true, "conclusion": true,
	"native_participant": true,
}

// answerRequestTableLocalVocabulary are the schema properties whose accepted
// strings are local to the table that a schema branch keyed by observation_id
// offers them for: every native event table numbers its rows event-1,
// event-2, ..., so the same string names another row in another table. Such
// an identity is shown only on a message line that names its table, as a
// whole token there; event-2 inside event-21, or in another table's list,
// does not show it.
var answerRequestTableLocalVocabulary = map[string]bool{"row_ids": true}

// AnswerRequestIdentityClosure checks that a request is closed over its
// messages and its schema: every string an answer tool's schema accepts by
// enum or const, outside the declared closed vocabulary, occurs in a message
// of the request, and a table-local one as a whole token on a message line
// that names the table whose branch offers it. It returns what does not,
// ordered. It is a check for the
// gate and the tests that hold a request to the property; nothing in a
// request depends on it.
func AnswerRequestIdentityClosure(messages []llm.Message, tools []llm.ToolSchema) []AnswerRequestUnshownIdentity {
	var text strings.Builder
	for _, message := range messages {
		text.WriteString(message.Content)
		text.WriteByte('\n')
	}
	shown := text.String()
	lines := strings.Split(shown, "\n")
	tableLines := map[string][]string{}
	shownInTable := func(value, table string) bool {
		named, found := tableLines[table]
		if !found {
			for _, line := range lines {
				if strings.Contains(line, table) {
					named = append(named, line)
				}
			}
			tableLines[table] = named
		}
		for _, line := range named {
			if answerRequestContainsToken(line, value) {
				return true
			}
		}
		return false
	}
	seen := map[AnswerRequestUnshownIdentity]bool{}
	var out []AnswerRequestUnshownIdentity
	for _, tool := range tools {
		var root any
		if err := json.Unmarshal(tool.Parameters, &root); err != nil {
			continue
		}
		// A wire-compacted schema keeps repeated nodes once under $defs and
		// refers to them; a definition stands under the property that refers
		// to it.
		definitions, _ := root.(map[string]any)["$defs"].(map[string]any)
		answerRequestSchemaIdentities(root, "", "", definitions, func(property, value, table string) {
			id := AnswerRequestUnshownIdentity{Tool: tool.Name, Property: property, Value: value}
			local := answerRequestTableLocalVocabulary[property] && table != ""
			if local {
				id.Table = table
			}
			if answerRequestOpaqueVocabulary[property] || seen[id] || !local && strings.Contains(shown, value) || local && shownInTable(value, table) {
				return
			}
			seen[id] = true
			out = append(out, id)
		})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Tool != b.Tool {
			return a.Tool < b.Tool
		}
		if a.Property != b.Property {
			return a.Property < b.Property
		}
		if a.Table != b.Table {
			return a.Table < b.Table
		}
		return a.Value < b.Value
	})
	return out
}

// answerRequestContainsToken reports whether value occurs in line as a whole
// token: neither neighbour of the occurrence is a letter, a digit, '_' or
// '-'.
func answerRequestContainsToken(line, value string) bool {
	if value == "" {
		return false
	}
	word := func(c byte) bool {
		return c == '_' || c == '-' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
	}
	for from := 0; ; {
		at := strings.Index(line[from:], value)
		if at < 0 {
			return false
		}
		start, end := from+at, from+at+len(value)
		if (start == 0 || !word(line[start-1])) && (end == len(line) || !word(line[end])) {
			return true
		}
		from = start + 1
	}
}

// answerRequestBranchTable is the observation_id a schema node's if/then
// branch is keyed by: the const of its condition's observation_id property,
// or empty.
func answerRequestBranchTable(node map[string]any) string {
	condition, _ := node["if"].(map[string]any)
	properties, _ := condition["properties"].(map[string]any)
	observation, _ := properties["observation_id"].(map[string]any)
	table, _ := observation["const"].(string)
	return table
}

// answerRequestSchemaIdentities visits every string a schema node accepts by
// enum or const, with the property it stands under and the table whose
// observation_id branch offers it (empty outside every such branch); an
// object accepted by an enum contributes each of its string fields under
// that field's name.
func answerRequestSchemaIdentities(node any, property, table string, definitions map[string]any, visit func(property, value, table string)) {
	switch v := node.(type) {
	case map[string]any:
		branch := answerRequestBranchTable(v)
		for key, child := range v {
			within := table
			if key == "then" && branch != "" {
				within = branch
			}
			switch key {
			case "$defs":
			case "$ref":
				if ref, ok := child.(string); ok {
					if definition, found := definitions[strings.TrimPrefix(ref, "#/$defs/")]; found && strings.HasPrefix(ref, "#/$defs/") {
						answerRequestSchemaIdentities(definition, property, within, definitions, visit)
					}
				}
			case "enum":
				if values, ok := child.([]any); ok {
					for _, value := range values {
						answerRequestSchemaValue(value, property, within, visit)
					}
				}
			case "const":
				answerRequestSchemaValue(child, property, within, visit)
			case "properties":
				if properties, ok := child.(map[string]any); ok {
					for name, schema := range properties {
						answerRequestSchemaIdentities(schema, name, within, definitions, visit)
					}
				}
			default:
				answerRequestSchemaIdentities(child, property, within, definitions, visit)
			}
		}
	case []any:
		for _, child := range v {
			answerRequestSchemaIdentities(child, property, table, definitions, visit)
		}
	}
}

func answerRequestSchemaValue(value any, property, table string, visit func(property, value, table string)) {
	switch v := value.(type) {
	case string:
		visit(property, v, table)
	case map[string]any:
		for name, field := range v {
			answerRequestSchemaValue(field, name, table, visit)
		}
	}
}
