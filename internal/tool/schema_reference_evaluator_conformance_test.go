package tool

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The reference evaluator is the second judge of the answer schemas: the
// product's executable validator (internal/toolparam) implements a subset of
// JSON Schema and ignores the rest, so equivalence of two schema forms must
// also hold under the standard semantics. These tests hold the evaluator to
// the 2020-12 specification, keyword by keyword, with cases read from the
// specification's text (Core §10, Validation §6), and they hold it to its
// refusal: a keyword it does not implement is an error, never a verdict.

type referenceEvaluatorCase struct {
	name     string
	schema   string
	instance string
	want     bool
}

func runReferenceEvaluatorCases(t *testing.T, cases []referenceEvaluatorCase) {
	t.Helper()
	for _, tc := range cases {
		evaluator, err := newReferenceSchemaEvaluator([]byte(tc.schema))
		if err != nil {
			t.Errorf("%s: schema %s refused: %v", tc.name, tc.schema, err)
			continue
		}
		got, err := evaluator.Validate("", []byte(tc.instance))
		if err != nil {
			t.Errorf("%s: %s against %s: %v", tc.name, tc.instance, tc.schema, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: %s against %s = %t, want %t", tc.name, tc.instance, tc.schema, got, tc.want)
		}
	}
}

func TestReferenceSchemaEvaluatorFollowsJSONSchema2020_12(t *testing.T) {
	runReferenceEvaluatorCases(t, []referenceEvaluatorCase{
		// Boolean schemas (Core §4.3.2).
		{"true schema", `true`, `{"a":1}`, true},
		{"false schema", `false`, `null`, false},
		{"empty object schema", `{}`, `[1,"x"]`, true},

		// type (Validation §6.1.1); integer is any number with a zero
		// fractional part (Core §4.2.2).
		{"type string", `{"type":"string"}`, `"x"`, true},
		{"type string rejects number", `{"type":"string"}`, `1`, false},
		{"type integer accepts 1.0", `{"type":"integer"}`, `1.0`, true},
		{"type integer rejects 1.5", `{"type":"integer"}`, `1.5`, false},
		{"type number accepts integer", `{"type":"number"}`, `3`, true},
		{"type null", `{"type":"null"}`, `null`, true},
		{"type boolean rejects null", `{"type":"boolean"}`, `null`, false},
		{"type array of types", `{"type":["string","null"]}`, `null`, true},
		{"type array of types rejects", `{"type":["string","null"]}`, `{}`, false},
		{"type object rejects array", `{"type":"object"}`, `[]`, false},

		// enum and const compare by JSON equality (Validation §6.1.2,
		// §6.1.3; Core §4.2.2): numbers by value, objects without order.
		{"enum string", `{"enum":["a","b"]}`, `"b"`, true},
		{"enum miss", `{"enum":["a","b"]}`, `"c"`, false},
		{"enum number by value", `{"enum":[1]}`, `1.0`, true},
		{"enum object order free", `{"enum":[{"a":1,"b":2}]}`, `{"b":2,"a":1}`, true},
		{"enum object extra member", `{"enum":[{"a":1}]}`, `{"a":1,"b":2}`, false},
		{"enum empty matches nothing", `{"enum":[]}`, `"a"`, false},
		{"enum null member", `{"enum":[null]}`, `null`, true},
		{"enum array member", `{"enum":[[1,2]]}`, `[1,2]`, true},
		{"enum array order matters", `{"enum":[[1,2]]}`, `[2,1]`, false},
		{"const", `{"const":"x"}`, `"x"`, true},
		{"const false is not 0", `{"const":false}`, `0`, false},
		{"const null", `{"const":null}`, `null`, true},

		// Numeric bounds (Validation §6.2).
		{"multipleOf", `{"multipleOf":0.5}`, `1.5`, true},
		{"multipleOf miss", `{"multipleOf":2}`, `3`, false},
		{"maximum inclusive", `{"maximum":3}`, `3`, true},
		{"exclusiveMaximum", `{"exclusiveMaximum":3}`, `3`, false},
		{"minimum", `{"minimum":1}`, `0.5`, false},
		{"exclusiveMinimum", `{"exclusiveMinimum":1}`, `1.5`, true},
		{"bounds ignore non-numbers", `{"minimum":5}`, `"x"`, true},

		// Strings count code points (Validation §6.3).
		{"maxLength zero accepts empty", `{"maxLength":0}`, `""`, true},
		{"maxLength zero rejects one", `{"maxLength":0}`, `"x"`, false},
		{"maxLength counts code points", `{"maxLength":1}`, `"汉"`, true},
		{"maxLength zero rejects zero-width space", `{"maxLength":0}`, `"​"`, false},
		{"minLength", `{"minLength":2}`, `"a"`, false},
		{"pattern is unanchored", `{"pattern":"b"}`, `"abc"`, true},
		{"pattern miss", `{"pattern":"^b"}`, `"abc"`, false},
		{"string keywords ignore non-strings", `{"maxLength":0}`, `5`, true},

		// Arrays (Validation §6.4, Core §10.3.1).
		{"items", `{"items":{"type":"string"}}`, `["a","b"]`, true},
		{"items reject", `{"items":{"type":"string"}}`, `["a",1]`, false},
		{"prefixItems then items", `{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}`, `[1,"a"]`, true},
		{"items after prefixItems only", `{"prefixItems":[{"type":"integer"}],"items":{"type":"string"}}`, `[1,2]`, false},
		{"items false after prefix", `{"prefixItems":[true],"items":false}`, `[1]`, true},
		{"items false rejects more", `{"prefixItems":[true],"items":false}`, `[1,2]`, false},
		{"maxItems", `{"maxItems":0}`, `[]`, true},
		{"maxItems reject", `{"maxItems":0}`, `[1]`, false},
		{"minItems", `{"minItems":1}`, `[]`, false},
		{"uniqueItems", `{"uniqueItems":true}`, `[1,2]`, true},
		{"uniqueItems by value", `{"uniqueItems":true}`, `[1,1.0]`, false},
		{"uniqueItems objects", `{"uniqueItems":true}`, `[{"a":1},{"a":1}]`, false},
		{"uniqueItems false", `{"uniqueItems":false}`, `[1,1]`, true},
		{"contains", `{"contains":{"const":"x"}}`, `["a","x"]`, true},
		{"contains none", `{"contains":{"const":"x"}}`, `["a"]`, false},
		{"contains empty array", `{"contains":true}`, `[]`, false},
		{"minContains zero", `{"contains":{"const":"x"},"minContains":0}`, `[]`, true},
		{"minContains two", `{"contains":{"const":"x"},"minContains":2}`, `["x","a"]`, false},
		{"maxContains", `{"contains":{"const":"x"},"maxContains":1}`, `["x","x"]`, false},
		{"maxContains without contains ignored", `{"maxContains":0}`, `["x"]`, true},
		{"array keywords ignore non-arrays", `{"minItems":3}`, `{}`, true},

		// Objects (Validation §6.5, Core §10.3.2).
		{"required", `{"required":["a"]}`, `{"a":null}`, true},
		{"required missing", `{"required":["a"]}`, `{"b":1}`, false},
		{"required ignores non-objects", `{"required":["a"]}`, `"a"`, true},
		{"properties", `{"properties":{"a":{"type":"string"}}}`, `{"a":"x","b":1}`, true},
		{"properties reject", `{"properties":{"a":{"type":"string"}}}`, `{"a":1}`, false},
		{"property false", `{"properties":{"a":false}}`, `{"a":1}`, false},
		{"property false absent", `{"properties":{"a":false}}`, `{}`, true},
		{"additionalProperties false", `{"properties":{"a":true},"additionalProperties":false}`, `{"a":1,"b":2}`, false},
		{"additionalProperties false declared only", `{"properties":{"a":true},"additionalProperties":false}`, `{"a":1}`, true},
		{"additionalProperties schema", `{"additionalProperties":{"type":"integer"}}`, `{"x":1,"y":"z"}`, false},
		{"patternProperties", `{"patternProperties":{"^x_":{"type":"integer"}}}`, `{"x_a":"s"}`, false},
		{"additionalProperties skips pattern matches", `{"patternProperties":{"^x_":true},"additionalProperties":false}`, `{"x_a":1}`, true},
		{"propertyNames", `{"propertyNames":{"maxLength":2}}`, `{"abc":1}`, false},
		{"maxProperties", `{"maxProperties":1}`, `{"a":1,"b":2}`, false},
		{"minProperties", `{"minProperties":1}`, `{}`, false},
		{"dependentRequired", `{"dependentRequired":{"a":["b"]}}`, `{"a":1}`, false},
		{"dependentRequired met", `{"dependentRequired":{"a":["b"]}}`, `{"a":1,"b":2}`, true},
		{"dependentSchemas", `{"dependentSchemas":{"a":{"required":["c"]}}}`, `{"a":1}`, false},
		{"dependentSchemas absent", `{"dependentSchemas":{"a":{"required":["c"]}}}`, `{"b":1}`, true},

		// In-place applicators (Core §10.2).
		{"allOf", `{"allOf":[{"type":"string"},{"maxLength":1}]}`, `"ab"`, false},
		{"anyOf", `{"anyOf":[{"type":"string"},{"type":"null"}]}`, `null`, true},
		{"anyOf none", `{"anyOf":[{"type":"string"},{"type":"null"}]}`, `1`, false},
		{"oneOf exactly one", `{"oneOf":[{"type":"integer"},{"minimum":2}]}`, `1`, true},
		{"oneOf two", `{"oneOf":[{"type":"integer"},{"minimum":2}]}`, `3`, false},
		{"not", `{"not":{"type":"string"}}`, `"x"`, false},
		{"if then", `{"if":{"required":["a"]},"then":{"required":["b"]}}`, `{"a":1}`, false},
		{"if then met", `{"if":{"required":["a"]},"then":{"required":["b"]}}`, `{"a":1,"b":1}`, true},
		{"if else", `{"if":{"required":["a"]},"else":{"required":["c"]}}`, `{}`, false},
		{"if without then passes", `{"if":{"required":["a"]}}`, `{"a":1}`, true},
		{"if without else passes", `{"if":{"required":["a"]},"then":false}`, `{}`, true},
		{"then without if is not evaluated", `{"then":false}`, `1`, true},
		{"else without if is not evaluated", `{"else":false}`, `1`, true},
		{"if false then false", `{"if":{"enum":["a"]},"then":false}`, `"a"`, false},

		// $ref and $defs (Core §8.2.3.1, §8.2.4): a local pointer is
		// evaluated in place beside its sibling keywords.
		{"ref to defs", `{"$defs":{"s":{"type":"string"}},"properties":{"a":{"$ref":"#/$defs/s"}}}`, `{"a":1}`, false},
		{"ref to defs met", `{"$defs":{"s":{"type":"string"}},"properties":{"a":{"$ref":"#/$defs/s"}}}`, `{"a":"x"}`, true},
		{"ref beside siblings", `{"$defs":{"s":{"type":"string"}},"$ref":"#/$defs/s","maxLength":1}`, `"ab"`, false},
		{"ref escaped pointer", `{"$defs":{"a/b":{"const":1}},"$ref":"#/$defs/a~1b"}`, `1`, true},
		{"defs are not evaluated", `{"$defs":{"never":false}}`, `1`, true},

		// Annotations assert nothing (Validation §7–§9; format is an
		// annotation by default in 2020-12, Validation §7.2.1).
		{"annotations", `{"title":"t","description":"d","default":1,"examples":[2],"deprecated":true,"readOnly":true,"writeOnly":false,"$comment":"c","format":"date"}`, `"not a date"`, true},
		{"product extension annotation", `{"x-codrax-split-string-array":true,"type":"array"}`, `[]`, true},
	})
}

func TestReferenceSchemaEvaluatorRefusesKeywordsItDoesNotImplement(t *testing.T) {
	for _, schema := range []string{
		`{"unevaluatedProperties":false}`,
		`{"unevaluatedItems":false}`,
		`{"$id":"https://example.invalid/s"}`,
		`{"$anchor":"a"}`,
		`{"$dynamicRef":"#a"}`,
		`{"$dynamicAnchor":"a"}`,
		`{"$recursiveRef":"#"}`,
		`{"$vocabulary":{}}`,
		`{"$ref":"https://example.invalid/s"}`,
		`{"$ref":"#/$defs/missing"}`,
		`{"definitions":{}}`,
		`{"dependencies":{}}`,
		`{"x-unknown-extension":1}`,
		`{"maxlength":1}`,
		`{"properties":{"a":{"if":{"nonsense":true}}}}`,
		`{"allOf":[{"items":[{"type":"string"}]}]}`,
		`{"allOf":[]}`,
		`{"prefixItems":[]}`,
		`{"$schema":"http://json-schema.org/draft-07/schema#"}`,
		`{"type":"text"}`,
		`{"required":"a"}`,
		`{"enum":"a"}`,
		`7`,
	} {
		if _, err := newReferenceSchemaEvaluator([]byte(schema)); err == nil {
			t.Errorf("schema %s was accepted; the evaluator must refuse what it does not implement", schema)
		}
	}
	evaluator, err := newReferenceSchemaEvaluator([]byte(`{"type":"object"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evaluator.Validate("/properties/missing", []byte(`{}`)); err == nil {
		t.Error("a pointer that names no subschema was evaluated")
	}
	if _, err := evaluator.Validate("", []byte(`{"a":`)); err == nil {
		t.Error("an instance that is not JSON was evaluated")
	}
	if got, err := evaluator.Validate("", []byte(`{"a":1}`)); err != nil || !got {
		t.Errorf("a valid instance: %t %v", got, err)
	}
}

// Every keyword of the answer schemas the product builds, canonical and as
// the wire compaction sends them, is one the evaluator implements.
func TestReferenceSchemaEvaluatorReadsEveryKeywordOfTheAnswerSchemas(t *testing.T) {
	current, _, _ := rawReviewContextHMC268(t, "current")
	owned := types.BuildAnswerSemanticViewForBusContext(current)
	eventsBus, _ := eventDisplayPublicContext236(t)
	_, sampling, _ := samplingMeasurementContextHMC243(t)
	views := map[string]*types.AnswerSemanticView{
		"canonical":                 nil,
		"source_owned_measurements": owned,
		"legacy_measurements":       runtimeMeasurementTestView(),
		"event_inventory":           types.BuildAnswerSemanticViewForBusContext(eventsBus),
		"fixed_fact_sampling":       sampling,
	}
	names := make([]string, 0, len(views))
	for name := range views {
		names = append(names, name)
	}
	sort.Strings(names)
	keywords := map[string]bool{}
	for _, name := range names {
		view := views[name]
		for _, tool := range []llm.ToolSchema{
			{Name: "emit_answer_document", Parameters: BuildAnswerDocumentParametersFor(view)},
			{Name: "emit_answer_document_patch", Parameters: BuildAnswerDocumentPatchParametersFor(view)},
		} {
			wire := llm.CompactToolSchemas([]llm.ToolSchema{tool})[0].Parameters
			for form, raw := range map[string]json.RawMessage{"canonical": tool.Parameters, "wire": wire} {
				if _, err := newReferenceSchemaEvaluator(raw); err != nil {
					t.Errorf("%s %s (%s): %v", name, tool.Name, form, err)
				}
				for _, keyword := range referenceSchemaKeywordsUsed(t, raw) {
					keywords[keyword] = true
				}
			}
		}
	}
	used := make([]string, 0, len(keywords))
	for keyword := range keywords {
		used = append(used, keyword)
	}
	sort.Strings(used)
	t.Logf("keywords of the answer schemas: %s", strings.Join(used, " "))
	for _, keyword := range []string{"$ref", "$defs", "if", "then", "else", "allOf", "enum", "const", "maxLength", "additionalProperties", "required"} {
		if !keywords[keyword] {
			t.Errorf("fixture schemas no longer use %s; the census no longer covers what the rung tests rely on", keyword)
		}
	}
}
