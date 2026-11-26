package tool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// referenceSchemaEvaluator is a JSON Schema 2020-12 evaluator written from the
// specification (JSON Schema Core 2020-12 §4, §7–§10; JSON Schema Validation
// 2020-12 §6–§9) for tests only. The product's executable validator,
// internal/toolparam, implements a subset and ignores every keyword outside
// it; a test that compares two schema forms under toolparam alone would miss
// a difference toolparam cannot see. This evaluator is the standard judge.
//
// It implements every applicator and assertion keyword listed in
// referenceSchemaApplicators and referenceSchemaAssertions, treats the
// annotation keywords of referenceSchemaAnnotations as annotations, and FAILS
// LOUDLY on anything else: an unknown keyword, a URI-scoping keyword ($id,
// $anchor, $dynamicRef, $dynamicAnchor), the unevaluated* keywords (whose
// annotation collection it does not model), a $ref that is not a local JSON
// pointer or does not resolve, a malformed keyword argument, and a $schema
// other than the 2020-12 meta-schema are errors, never verdicts. The whole
// schema is checked when the evaluator is built, so a keyword in a branch no
// instance reaches cannot hide.
//
// No third-party validator is used or downloaded (R-378-7a 5).
type referenceSchemaEvaluator struct {
	root any
}

const referenceSchemaMetaSchema = "https://json-schema.org/draft/2020-12/schema"

// Keywords whose arguments are subschemas, by the shape of the argument.
var (
	referenceSchemaSingle = map[string]bool{"not": true, "if": true, "then": true, "else": true, "items": true,
		"contains": true, "additionalProperties": true, "propertyNames": true}
	referenceSchemaList = map[string]bool{"allOf": true, "anyOf": true, "oneOf": true, "prefixItems": true}
	referenceSchemaMap  = map[string]bool{"properties": true, "patternProperties": true, "dependentSchemas": true, "$defs": true}
)

// referenceSchemaAssertions are the validation keywords whose arguments are
// data, not schemas.
var referenceSchemaAssertions = map[string]bool{
	"type": true, "enum": true, "const": true,
	"multipleOf": true, "maximum": true, "exclusiveMaximum": true, "minimum": true, "exclusiveMinimum": true,
	"maxLength": true, "minLength": true, "pattern": true,
	"maxItems": true, "minItems": true, "uniqueItems": true, "maxContains": true, "minContains": true,
	"maxProperties": true, "minProperties": true, "required": true, "dependentRequired": true,
	"$ref": true,
}

// referenceSchemaAnnotations assert nothing (Validation §7–§9; format is an
// annotation in the 2020-12 default vocabulary, Validation §7.2.1). The x-
// entries are the product's own normalisation hints for internal/toolparam;
// a standard validator ignores them, and they are listed one by one so that
// an unknown extension keyword still fails.
var referenceSchemaAnnotations = map[string]bool{
	"$schema": true, "$comment": true, "title": true, "description": true, "default": true, "examples": true,
	"deprecated": true, "readOnly": true, "writeOnly": true, "format": true,
	"contentEncoding": true, "contentMediaType": true, "contentSchema": true,
	"x-codrax-split-string-array": true, "x-codrax-enum-style-alias": true, "x-codrax-enum-aliases": true,
	"x-codrax-clamp-range": true, "x-codrax-action-kind": true,
	"x-codrax-native-validation-required": true, "x-codrax-native-validation-properties": true,
}

var referenceSchemaTypes = map[string]bool{"null": true, "boolean": true, "object": true, "array": true, "number": true, "string": true, "integer": true}

func referenceDecode(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after the JSON value")
	}
	return v, nil
}

func newReferenceSchemaEvaluator(raw []byte) (*referenceSchemaEvaluator, error) {
	root, err := referenceDecode(raw)
	if err != nil {
		return nil, fmt.Errorf("schema is not JSON: %w", err)
	}
	e := &referenceSchemaEvaluator{root: root}
	if err := e.check(root, "#", nil); err != nil {
		return nil, err
	}
	return e, nil
}

// Validate evaluates instance against the subschema at a JSON pointer of the
// root ("" is the root itself, "/properties/blocks/items" a block item).
func (e *referenceSchemaEvaluator) Validate(pointer string, instance []byte) (bool, error) {
	schema, ok := e.resolve("#" + pointer)
	if !ok {
		return false, fmt.Errorf("pointer %q names no subschema", pointer)
	}
	value, err := referenceDecode(instance)
	if err != nil {
		return false, fmt.Errorf("instance is not JSON: %w", err)
	}
	return e.valid(schema, value, 0)
}

// check walks every subschema once, statically, and refuses what the
// evaluator does not implement.
func (e *referenceSchemaEvaluator) check(schema any, at string, keywords map[string]bool) error {
	switch s := schema.(type) {
	case bool:
		return nil
	case map[string]any:
		names := make([]string, 0, len(s))
		for k := range s {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			arg := s[k]
			where := at + "/" + k
			if keywords != nil {
				keywords[k] = true
			}
			switch {
			case referenceSchemaSingle[k]:
				if err := e.check(arg, where, keywords); err != nil {
					return err
				}
			case referenceSchemaList[k]:
				list, ok := arg.([]any)
				if !ok || len(list) == 0 {
					return fmt.Errorf("%s: %s must be a non-empty array of schemas", where, k)
				}
				for i, sub := range list {
					if err := e.check(sub, where+"/"+strconv.Itoa(i), keywords); err != nil {
						return err
					}
				}
			case referenceSchemaMap[k]:
				m, ok := arg.(map[string]any)
				if !ok {
					return fmt.Errorf("%s: %s must be an object of schemas", where, k)
				}
				for _, name := range referenceSortedKeys(m) {
					if k == "patternProperties" {
						if _, err := regexp.Compile(name); err != nil {
							return fmt.Errorf("%s: pattern %q: %v", where, name, err)
						}
					}
					if err := e.check(m[name], where+"/"+name, keywords); err != nil {
						return err
					}
				}
			case referenceSchemaAssertions[k]:
				if err := e.checkAssertion(k, arg, where); err != nil {
					return err
				}
			case referenceSchemaAnnotations[k]:
				if k == "$schema" && arg != referenceSchemaMetaSchema {
					return fmt.Errorf("%s: only the 2020-12 meta-schema is implemented, not %v", where, arg)
				}
			default:
				return fmt.Errorf("%s: keyword %q is not implemented by the reference evaluator", where, k)
			}
		}
		return nil
	default:
		return fmt.Errorf("%s: a schema must be an object or a boolean, not %T", at, schema)
	}
}

func (e *referenceSchemaEvaluator) checkAssertion(k string, arg any, where string) error {
	switch k {
	case "type":
		switch t := arg.(type) {
		case string:
			if !referenceSchemaTypes[t] {
				return fmt.Errorf("%s: unknown type %q", where, t)
			}
		case []any:
			if len(t) == 0 {
				return fmt.Errorf("%s: empty type list", where)
			}
			for _, one := range t {
				if name, ok := one.(string); !ok || !referenceSchemaTypes[name] {
					return fmt.Errorf("%s: unknown type %v", where, one)
				}
			}
		default:
			return fmt.Errorf("%s: type must be a string or an array", where)
		}
	case "enum":
		if _, ok := arg.([]any); !ok {
			return fmt.Errorf("%s: enum must be an array", where)
		}
	case "const":
	case "multipleOf":
		if r, ok := referenceNumber(arg); !ok || r.Sign() <= 0 {
			return fmt.Errorf("%s: multipleOf must be a number above zero", where)
		}
	case "maximum", "exclusiveMaximum", "minimum", "exclusiveMinimum":
		if _, ok := referenceNumber(arg); !ok {
			return fmt.Errorf("%s: %s must be a number", where, k)
		}
	case "maxLength", "minLength", "maxItems", "minItems", "maxContains", "minContains", "maxProperties", "minProperties":
		if n, ok := referenceCount(arg); !ok || n < 0 {
			return fmt.Errorf("%s: %s must be a non-negative integer", where, k)
		}
	case "pattern":
		p, ok := arg.(string)
		if !ok {
			return fmt.Errorf("%s: pattern must be a string", where)
		}
		if _, err := regexp.Compile(p); err != nil {
			return fmt.Errorf("%s: pattern %q: %v", where, p, err)
		}
	case "uniqueItems":
		if _, ok := arg.(bool); !ok {
			return fmt.Errorf("%s: uniqueItems must be a boolean", where)
		}
	case "required":
		if _, ok := referenceStrings(arg); !ok {
			return fmt.Errorf("%s: required must be an array of strings", where)
		}
	case "dependentRequired":
		m, ok := arg.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: dependentRequired must be an object", where)
		}
		for name, deps := range m {
			if _, ok := referenceStrings(deps); !ok {
				return fmt.Errorf("%s/%s: must be an array of strings", where, name)
			}
		}
	case "$ref":
		ref, ok := arg.(string)
		if !ok || !strings.HasPrefix(ref, "#") {
			return fmt.Errorf("%s: only a local JSON-pointer $ref is implemented, not %v", where, arg)
		}
		if _, found := e.resolve(ref); !found {
			return fmt.Errorf("%s: $ref %q does not resolve", where, ref)
		}
	}
	return nil
}

// resolve follows a local JSON pointer (RFC 6901) from the root.
func (e *referenceSchemaEvaluator) resolve(ref string) (any, bool) {
	pointer := strings.TrimPrefix(ref, "#")
	node := e.root
	if pointer == "" {
		return node, true
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, false
	}
	for _, token := range strings.Split(pointer[1:], "/") {
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		switch n := node.(type) {
		case map[string]any:
			child, ok := n[token]
			if !ok {
				return nil, false
			}
			node = child
		case []any:
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(n) {
				return nil, false
			}
			node = n[i]
		default:
			return nil, false
		}
	}
	return node, true
}

const referenceSchemaMaxDepth = 512

// valid is the conjunction of every keyword of the schema (Core §7.6).
func (e *referenceSchemaEvaluator) valid(schema any, v any, depth int) (bool, error) {
	if depth > referenceSchemaMaxDepth {
		return false, fmt.Errorf("evaluation deeper than %d schemas: a $ref cycle", referenceSchemaMaxDepth)
	}
	switch s := schema.(type) {
	case bool:
		return s, nil
	case map[string]any:
		ok := true
		for _, k := range referenceSortedKeys(s) {
			one, err := e.keyword(s, k, v, depth)
			if err != nil {
				return false, err
			}
			ok = ok && one
		}
		return ok, nil
	}
	return false, fmt.Errorf("not a schema: %T", schema)
}

func (e *referenceSchemaEvaluator) keyword(s map[string]any, k string, v any, depth int) (bool, error) {
	arg := s[k]
	switch k {
	case "$ref":
		target, _ := e.resolve(arg.(string))
		return e.valid(target, v, depth+1)
	case "$defs", "then", "else", "minContains", "maxContains":
		// $defs only holds schemas for $ref; then/else belong to if;
		// min/maxContains to contains.
		return true, nil
	case "type":
		if name, ok := arg.(string); ok {
			return referenceHasType(name, v), nil
		}
		for _, name := range arg.([]any) {
			if referenceHasType(name.(string), v) {
				return true, nil
			}
		}
		return false, nil
	case "enum":
		for _, member := range arg.([]any) {
			if referenceEqual(member, v) {
				return true, nil
			}
		}
		return false, nil
	case "const":
		return referenceEqual(arg, v), nil
	case "allOf", "anyOf", "oneOf":
		matched := 0
		list := arg.([]any)
		for _, sub := range list {
			ok, err := e.valid(sub, v, depth+1)
			if err != nil {
				return false, err
			}
			if ok {
				matched++
			}
		}
		switch k {
		case "allOf":
			return matched == len(list), nil
		case "anyOf":
			return matched > 0, nil
		}
		return matched == 1, nil
	case "not":
		ok, err := e.valid(arg, v, depth+1)
		return !ok, err
	case "if":
		ok, err := e.valid(arg, v, depth+1)
		if err != nil {
			return false, err
		}
		branch, present := s["else"]
		if ok {
			branch, present = s["then"]
		}
		if !present {
			return true, nil
		}
		return e.valid(branch, v, depth+1)
	}
	if referenceSchemaAnnotations[k] {
		return true, nil
	}
	switch value := v.(type) {
	case map[string]any:
		return e.objectKeyword(s, k, value, depth)
	case []any:
		return e.arrayKeyword(s, k, value, depth)
	case string:
		return referenceStringKeyword(k, arg, value)
	case json.Number:
		return referenceNumberKeyword(k, arg, value)
	}
	// Every other keyword constrains one instance type only (Validation §6:
	// "If the instance is not a ..., validation succeeds").
	return true, nil
}

func (e *referenceSchemaEvaluator) objectKeyword(s map[string]any, k string, obj map[string]any, depth int) (bool, error) {
	arg := s[k]
	switch k {
	case "properties", "patternProperties", "additionalProperties", "propertyNames", "dependentSchemas":
		ok := true
		for _, name := range referenceSortedKeys(obj) {
			child := obj[name]
			var subs []any
			switch k {
			case "properties":
				if sub, declared := arg.(map[string]any)[name]; declared {
					subs = append(subs, sub)
				}
			case "patternProperties":
				for _, pattern := range referenceSortedKeys(arg.(map[string]any)) {
					if regexp.MustCompile(pattern).MatchString(name) {
						subs = append(subs, arg.(map[string]any)[pattern])
					}
				}
			case "additionalProperties":
				if !referenceEvaluatedByName(s, name) {
					subs = append(subs, arg)
				}
			case "propertyNames":
				one, err := e.valid(arg, name, depth+1)
				if err != nil {
					return false, err
				}
				ok = ok && one
			case "dependentSchemas":
				if sub, declared := arg.(map[string]any)[name]; declared {
					one, err := e.valid(sub, obj, depth+1)
					if err != nil {
						return false, err
					}
					ok = ok && one
				}
			}
			for _, sub := range subs {
				one, err := e.valid(sub, child, depth+1)
				if err != nil {
					return false, err
				}
				ok = ok && one
			}
		}
		return ok, nil
	case "required":
		names, _ := referenceStrings(arg)
		for _, name := range names {
			if _, present := obj[name]; !present {
				return false, nil
			}
		}
		return true, nil
	case "dependentRequired":
		for name, deps := range arg.(map[string]any) {
			if _, present := obj[name]; !present {
				continue
			}
			list, _ := referenceStrings(deps)
			for _, dep := range list {
				if _, present := obj[dep]; !present {
					return false, nil
				}
			}
		}
		return true, nil
	case "maxProperties", "minProperties":
		n, _ := referenceCount(arg)
		if k == "maxProperties" {
			return len(obj) <= n, nil
		}
		return len(obj) >= n, nil
	}
	return true, nil
}

// referenceEvaluatedByName reports whether properties or patternProperties of
// the same schema object apply to a member name (Core §10.3.2.3).
func referenceEvaluatedByName(s map[string]any, name string) bool {
	if props, ok := s["properties"].(map[string]any); ok {
		if _, declared := props[name]; declared {
			return true
		}
	}
	if patterns, ok := s["patternProperties"].(map[string]any); ok {
		for pattern := range patterns {
			if regexp.MustCompile(pattern).MatchString(name) {
				return true
			}
		}
	}
	return false
}

func (e *referenceSchemaEvaluator) arrayKeyword(s map[string]any, k string, arr []any, depth int) (bool, error) {
	arg := s[k]
	switch k {
	case "prefixItems", "items":
		start, end := 0, len(arr)
		if k == "prefixItems" {
			if n := len(arg.([]any)); n < end {
				end = n
			}
		} else if prefix, ok := s["prefixItems"].([]any); ok {
			start = len(prefix)
		}
		for i := start; i < end; i++ {
			sub := arg
			if k == "prefixItems" {
				sub = arg.([]any)[i]
			}
			ok, err := e.valid(sub, arr[i], depth+1)
			if err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	case "contains":
		matched := 0
		for _, item := range arr {
			ok, err := e.valid(arg, item, depth+1)
			if err != nil {
				return false, err
			}
			if ok {
				matched++
			}
		}
		minimum := 1
		if m, ok := s["minContains"]; ok {
			minimum, _ = referenceCount(m)
		}
		if matched < minimum {
			return false, nil
		}
		if m, ok := s["maxContains"]; ok {
			maximum, _ := referenceCount(m)
			return matched <= maximum, nil
		}
		return true, nil
	case "maxItems", "minItems":
		n, _ := referenceCount(arg)
		if k == "maxItems" {
			return len(arr) <= n, nil
		}
		return len(arr) >= n, nil
	case "uniqueItems":
		if unique, _ := arg.(bool); !unique {
			return true, nil
		}
		for i := range arr {
			for j := i + 1; j < len(arr); j++ {
				if referenceEqual(arr[i], arr[j]) {
					return false, nil
				}
			}
		}
		return true, nil
	}
	return true, nil
}

func referenceStringKeyword(k string, arg any, s string) (bool, error) {
	switch k {
	case "maxLength", "minLength":
		n, _ := referenceCount(arg)
		length := utf8.RuneCountInString(s)
		if k == "maxLength" {
			return length <= n, nil
		}
		return length >= n, nil
	case "pattern":
		return regexp.MustCompile(arg.(string)).MatchString(s), nil
	}
	return true, nil
}

func referenceNumberKeyword(k string, arg any, n json.Number) (bool, error) {
	value, ok := referenceNumber(n)
	if !ok {
		return false, fmt.Errorf("number %s cannot be read", n)
	}
	bound, _ := referenceNumber(arg)
	switch k {
	case "multipleOf":
		return new(big.Rat).Quo(value, bound).IsInt(), nil
	case "maximum":
		return value.Cmp(bound) <= 0, nil
	case "exclusiveMaximum":
		return value.Cmp(bound) < 0, nil
	case "minimum":
		return value.Cmp(bound) >= 0, nil
	case "exclusiveMinimum":
		return value.Cmp(bound) > 0, nil
	}
	return true, nil
}

func referenceHasType(name string, v any) bool {
	switch name {
	case "null":
		return v == nil
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "number":
		_, ok := v.(json.Number)
		return ok
	case "integer":
		r, ok := referenceNumber(v)
		return ok && r.IsInt()
	}
	return false
}

// referenceEqual is equality in the JSON data model (Core §4.2.2): numbers by
// mathematical value, arrays item by item, objects by member set.
func referenceEqual(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case json.Number:
		ra, ok1 := referenceNumber(x)
		rb, ok2 := referenceNumber(b)
		return ok1 && ok2 && ra.Cmp(rb) == 0
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !referenceEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, xv := range x {
			yv, present := y[k]
			if !present || !referenceEqual(xv, yv) {
				return false
			}
		}
		return true
	}
	return false
}

func referenceNumber(v any) (*big.Rat, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return nil, false
	}
	return new(big.Rat).SetString(n.String())
}

func referenceCount(v any) (int, bool) {
	r, ok := referenceNumber(v)
	if !ok || !r.IsInt() || !r.Num().IsInt64() {
		return 0, false
	}
	return int(r.Num().Int64()), true
}

func referenceStrings(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func referenceSortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// referenceSchemaKeywordsUsed lists every keyword at a schema position of raw
// (property names and enum data are not keywords). It fails the test when
// the evaluator would refuse the schema.
func referenceSchemaKeywordsUsed(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	root, err := referenceDecode(raw)
	if err != nil {
		t.Fatal(err)
	}
	e := &referenceSchemaEvaluator{root: root}
	keywords := map[string]bool{}
	if err := e.check(root, "#", keywords); err != nil {
		t.Fatal(err)
	}
	return referenceSortedKeys(keywords)
}
