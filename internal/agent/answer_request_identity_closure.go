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

// AnswerRequestIdentityClosure checks that a request is closed over its
// messages and its schema: every string an answer tool's schema accepts by
// enum or const, outside the declared closed vocabulary, occurs in a message
// of the request. It returns what does not, ordered. It is a check for the
// gate and the tests that hold a request to the property; nothing in a
// request depends on it.
func AnswerRequestIdentityClosure(messages []llm.Message, tools []llm.ToolSchema) []AnswerRequestUnshownIdentity {
	var text strings.Builder
	for _, message := range messages {
		text.WriteString(message.Content)
		text.WriteByte('\n')
	}
	shown := text.String()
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
		answerRequestSchemaIdentities(root, "", definitions, func(property, value string) {
			id := AnswerRequestUnshownIdentity{Tool: tool.Name, Property: property, Value: value}
			if answerRequestOpaqueVocabulary[property] || seen[id] || strings.Contains(shown, value) {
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
		return a.Value < b.Value
	})
	return out
}

// answerRequestSchemaIdentities visits every string a schema node accepts by
// enum or const, with the property it stands under; an object accepted by an
// enum contributes each of its string fields under that field's name.
func answerRequestSchemaIdentities(node any, property string, definitions map[string]any, visit func(property, value string)) {
	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			switch key {
			case "$defs":
			case "$ref":
				if ref, ok := child.(string); ok {
					if definition, found := definitions[strings.TrimPrefix(ref, "#/$defs/")]; found && strings.HasPrefix(ref, "#/$defs/") {
						answerRequestSchemaIdentities(definition, property, definitions, visit)
					}
				}
			case "enum":
				if values, ok := child.([]any); ok {
					for _, value := range values {
						answerRequestSchemaValue(value, property, visit)
					}
				}
			case "const":
				answerRequestSchemaValue(child, property, visit)
			case "properties":
				if properties, ok := child.(map[string]any); ok {
					for name, schema := range properties {
						answerRequestSchemaIdentities(schema, name, definitions, visit)
					}
				}
			default:
				answerRequestSchemaIdentities(child, property, definitions, visit)
			}
		}
	case []any:
		for _, child := range v {
			answerRequestSchemaIdentities(child, property, definitions, visit)
		}
	}
}

func answerRequestSchemaValue(value any, property string, visit func(property, value string)) {
	switch v := value.(type) {
	case string:
		visit(property, v)
	case map[string]any:
		for name, field := range v {
			answerRequestSchemaValue(field, name, visit)
		}
	}
}
