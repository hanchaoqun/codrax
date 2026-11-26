package tool

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"testing"

	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The algebra of the written-once condition, on random universes and random
// typed subsets (R-378-7a 4). The block property is built here from the same
// shape projectRuntimeMeasurementField gives it, so the admitted set is known
// exactly; the condition must
//
//  1. hold on every admitted value exactly when the value is in the subset,
//     under toolparam and under the reference evaluator;
//  2. give every instance (admitted values and their perturbations, with
//     each title) the verdict an independent per-member expansion of the
//     subset gives, and, for the title rule's own subsets (an event
//     selection is in it exactly when its plain pair is), the verdict
//     today's per-selector branches give;
//  3. take only the five positive forms, with no boolean schema and no
//     empty enum;
//  4. be written only when it is shorter than the per-selector branches,
//     its selection part included.
//
// The subsets are drawn independently of each other, so every form occurs,
// including the one a real contract cannot hold (a selected event id whose
// plain pair is not in the subset).

// algebraAdmission is the block property over pairs and event ids.
func algebraAdmission(pairs []any, eventIDs []string) map[string]any {
	base := map[string]any{"type": "object", "enum": pairs,
		"properties": map[string]any{"observation_id": map[string]any{"type": "string"}, "view": map[string]any{"type": "string"}},
		"required":   []string{"observation_id", "view"}, "additionalProperties": false}
	if len(eventIDs) == 0 {
		return base
	}
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"observation_id", "view"},
		"properties": map[string]any{"observation_id": map[string]any{"type": "string"}, "view": map[string]any{"type": "string"}, "event_selection": map[string]any{"type": "object"}},
		"if":         map[string]any{"required": []string{"event_selection"}},
		"then": map[string]any{"properties": map[string]any{
			"observation_id": map[string]any{"enum": eventIDs}, "view": map[string]any{"const": "members"},
			"event_selection": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
				"row_ids": map[string]any{"type": "array", "uniqueItems": true, "items": map[string]any{"type": "string", "enum": []string{"event-1", "event-2"}}},
			}},
		}},
		"else": base}
}

// algebraPerMember states the subset with one branch per member: a plain
// pair as a one-member object enum (a value carrying event_selection never
// equals it), a selected id by its required event_selection and its const.
// It is the independent reference the written-once condition is judged by.
func algebraPerMember(choices []types.RuntimeMeasurementTable, eventIDs []string, inPlain func(types.RuntimeMeasurementTable) bool, inSelected func(string) bool) []any {
	var branches []any
	for _, table := range choices {
		if inPlain(table) {
			branches = append(branches, map[string]any{"if": map[string]any{"required": []string{"runtime_measurement"},
				"properties": map[string]any{"runtime_measurement": map[string]any{"enum": []any{map[string]any{"observation_id": table.ObservationID, "view": string(table.View)}}}}},
				"then": runtimeMeasurementSourceTitleThen()})
		}
	}
	for _, id := range eventIDs {
		if inSelected(id) {
			branches = append(branches, map[string]any{"if": map[string]any{"required": []string{"runtime_measurement"},
				"properties": map[string]any{"runtime_measurement": map[string]any{"required": []string{"event_selection"},
					"properties": map[string]any{"observation_id": map[string]any{"const": id}}}}},
				"then": runtimeMeasurementSourceTitleThen()})
		}
	}
	return branches
}

func algebraItem(admission map[string]any, branches []any) json.RawMessage {
	s := map[string]any{"type": "object", "additionalProperties": false,
		"properties": map[string]any{"title": map[string]any{"type": "string"}, "kind": map[string]any{"type": "string"}, "runtime_measurement": admission}}
	if len(branches) > 0 {
		s["allOf"] = branches
	}
	raw, _ := json.Marshal(s)
	return raw
}

func algebraAdmitted(v any, choices []types.RuntimeMeasurementTable, eventIDs []string) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	id, _ := m["observation_id"].(string)
	view, _ := m["view"].(string)
	if selection, has := m["event_selection"]; has {
		if _, object := selection.(map[string]any); !object || len(m) != 3 || view != "members" {
			return false
		}
		for _, e := range eventIDs {
			if e == id {
				return true
			}
		}
		return false
	}
	if len(m) != 2 {
		return false
	}
	for _, c := range choices {
		if c.ObservationID == id && string(c.View) == view {
			return true
		}
	}
	return false
}

func algebraFormOf(t *testing.T, cond map[string]any) string {
	t.Helper()
	rm := sourceTitleMap(sourceTitleMap(cond["properties"])["runtime_measurement"])
	switch {
	case rm == nil:
		return "presence"
	case rm["enum"] != nil && len(rm) == 1:
		return "plain_enum"
	case rm["if"] != nil && rm["else"] != nil && rm["then"] == nil:
		return "selection_all_in"
	case rm["if"] != nil && rm["else"] != nil && rm["then"] != nil:
		return "selection_partly_in"
	case rm["required"] != nil && rm["if"] == nil:
		return "selection_only"
	}
	t.Errorf("a condition of none of the five positive forms: %s", sourceTitleMarshal(t, cond))
	return "other"
}

func TestSourceTitleConditionAlgebraAgreesWithPerMemberAndPerSelectorForms(t *testing.T) {
	r := rand.New(rand.NewSource(378))
	views := []types.RuntimeMeasurementView{types.RuntimeMeasurementSummary, types.RuntimeMeasurementMembers, types.RuntimeMeasurementDistribution, types.RuntimeMeasurementTimeline}
	forms := map[string]int{}
	chosen := map[string]int{}
	instances := 0
	for trial := 0; trial < 700; trial++ {
		var choices []types.RuntimeMeasurementTable
		seen := map[string]bool{}
		for m := 1 + r.Intn(8); len(choices) < m; {
			id := fmt.Sprintf("trace_query:publication-%02d#obs", r.Intn(6))
			view := views[r.Intn(len(views))]
			if seen[id+string(view)] {
				continue
			}
			seen[id+string(view)] = true
			choices = append(choices, types.RuntimeMeasurementTable{ObservationID: id, View: view})
		}
		var eventIDs []string
		for _, c := range choices {
			if c.View == types.RuntimeMeasurementMembers && r.Intn(2) == 0 {
				eventIDs = append(eventIDs, c.ObservationID)
			}
		}
		u := runtimeSelectorUniverse{choices: choices, eventIDs: eventIDs}
		inPlainSet, inSelectedSet := map[string]bool{}, map[string]bool{}
		for _, c := range choices {
			if r.Intn(3) > 0 {
				inPlainSet[c.ObservationID+"\x00"+string(c.View)] = true
			}
		}
		for _, id := range eventIDs {
			if r.Intn(3) > 0 {
				inSelectedSet[id] = true
			}
		}
		inPlain := func(c types.RuntimeMeasurementTable) bool { return inPlainSet[c.ObservationID+"\x00"+string(c.View)] }
		titleSelected := func(id string) bool { return inPlainSet[id+"\x00members"] }
		for _, style := range []string{"independent", "title"} {
			inSelected := func(id string) bool { return inSelectedSet[id] }
			if style == "title" {
				inSelected = titleSelected
			}
			cond, ok := u.condition(inPlain, inSelected)
			reference := algebraPerMember(choices, eventIDs, inPlain, inSelected)
			if ok != (len(reference) > 0) {
				t.Fatalf("trial %d %s: the condition exists=%t for a subset of %d members", trial, style, ok, len(reference))
			}
			if !ok {
				forms[style+":empty"]++
				continue
			}
			sourceTitleNoBoolean(t, fmt.Sprintf("trial %d %s", trial, style), cond)
			sourceTitleNoEmptyEnum(t, fmt.Sprintf("trial %d %s", trial, style), cond)
			forms[style+":"+algebraFormOf(t, cond)]++
			var pairs []any
			for _, c := range choices {
				pairs = append(pairs, map[string]any{"observation_id": c.ObservationID, "view": string(c.View)})
			}
			admission := algebraAdmission(pairs, eventIDs)
			once := algebraItem(admission, []any{map[string]any{"if": cond, "then": runtimeMeasurementSourceTitleThen()}})
			judges := map[string]json.RawMessage{"per_member": algebraItem(admission, reference)}
			if style == "title" {
				// today's per-selector branches, verbatim, for the same owned set
				var today []any
				for _, branch := range runtimeMeasurementSourceTitlePerSelector(choices, inPlain) {
					today = append(today, branch)
				}
				judges["per_selector"] = algebraItem(admission, today)
				// the product's choice between the two forms
				branches := runtimeMeasurementSourceTitleBranches(u, inPlain)
				onceLen, _ := schemaEncodedLen([]map[string]any{{"if": cond, "then": runtimeMeasurementSourceTitleThen()}})
				todayLen, _ := schemaEncodedLen(today)
				gotLen, _ := schemaEncodedLen(branches)
				if gotLen > todayLen {
					t.Fatalf("trial %d: the title rule is %d B, today's per-selector form %d B", trial, gotLen, todayLen)
				}
				want := sourceTitleMarshal(t, today)
				if onceLen < todayLen {
					want = sourceTitleMarshal(t, []map[string]any{{"if": cond, "then": runtimeMeasurementSourceTitleThen()}})
				}
				if got := sourceTitleMarshal(t, branches); string(got) != string(want) {
					t.Fatalf("trial %d: written once %d B, per selector %d B; chose %s", trial, onceLen, todayLen, got)
				}
				if onceLen < todayLen {
					chosen["written_once"]++
				} else {
					chosen["per_selector"]++
				}
				judges["chosen"] = algebraItem(admission, func() []any {
					var out []any
					for _, b := range branches {
						out = append(out, b)
					}
					return out
				}())
			}
			condRaw := sourceTitleMarshal(t, cond)
			condRef, err := newReferenceSchemaEvaluator(condRaw)
			if err != nil {
				t.Fatal(err)
			}
			onceRef, err := newReferenceSchemaEvaluator(once)
			if err != nil {
				t.Fatal(err)
			}
			refs := map[string]*referenceSchemaEvaluator{}
			for name, raw := range judges {
				if refs[name], err = newReferenceSchemaEvaluator(raw); err != nil {
					t.Fatal(err)
				}
			}
			var values []any
			for _, c := range choices {
				values = append(values,
					map[string]any{"observation_id": c.ObservationID, "view": string(c.View)},
					map[string]any{"observation_id": c.ObservationID, "view": string(c.View), "event_selection": map[string]any{}},
					map[string]any{"observation_id": c.ObservationID, "view": string(c.View), "event_selection": map[string]any{"row_ids": []any{"event-1", "event-1"}}},
					map[string]any{"observation_id": c.ObservationID, "view": string(c.View), "extra": 1},
					map[string]any{"observation_id": c.ObservationID, "view": "changes"},
					map[string]any{"observation_id": c.ObservationID},
					map[string]any{"observation_id": c.ObservationID, "view": nil})
			}
			for _, id := range eventIDs {
				values = append(values,
					map[string]any{"observation_id": id, "view": "members", "event_selection": map[string]any{"row_ids": []any{"event-2"}}},
					map[string]any{"observation_id": id, "view": "members", "event_selection": map[string]any{"row_ids": []any{"event-9"}}},
					map[string]any{"observation_id": id, "view": "summary", "event_selection": map[string]any{}},
					map[string]any{"observation_id": id, "view": "members", "event_selection": nil})
			}
			values = append(values, map[string]any{"observation_id": "trace_query:publication-99#obs", "view": "members"}, "str", nil, []any{}, json.Number("1"), map[string]any{}, true)
			for _, v := range values {
				block := sourceTitleMarshal(t, map[string]any{"runtime_measurement": v})
				if algebraAdmitted(v, choices, eventIDs) {
					m := v.(map[string]any)
					id, _ := m["observation_id"].(string)
					want := inPlainSet[id+"\x00"+fmt.Sprint(m["view"])]
					if _, has := m["event_selection"]; has {
						want = inSelected(id)
					}
					gotRef, err := condRef.Validate("", block)
					if err != nil {
						t.Fatal(err)
					}
					gotTP := toolparam.Validate(block, condRaw) == nil
					if gotRef != want || gotTP != want {
						t.Fatalf("trial %d %s: condition on %v: want %t, reference %t, toolparam %t; condition %s", trial, style, v, want, gotRef, gotTP, condRaw)
					}
				}
				for _, title := range []any{sourceTitleAbsent, "", "x"} {
					inst := map[string]any{"kind": "table", "runtime_measurement": v}
					if title != sourceTitleAbsent {
						inst["title"] = title
					}
					raw := sourceTitleMarshal(t, inst)
					instances++
					onceTP := toolparam.Validate(raw, once) == nil
					onceStd, err := onceRef.Validate("", raw)
					if err != nil {
						t.Fatal(err)
					}
					for name, judge := range judges {
						tp := toolparam.Validate(raw, judge) == nil
						std, err := refs[name].Validate("", raw)
						if err != nil {
							t.Fatal(err)
						}
						if tp != onceTP || std != onceStd {
							t.Fatalf("trial %d %s: %s: written once toolparam=%t reference=%t, %s toolparam=%t reference=%t\nwritten once %s\n%s %s", trial, style, raw, onceTP, onceStd, name, tp, std, once, name, judge)
						}
					}
				}
			}
		}
	}
	t.Logf("instances=%d forms=%v chosen=%v", instances, forms, chosen)
	for _, form := range []string{"presence", "plain_enum", "selection_all_in", "selection_partly_in", "selection_only"} {
		if forms["independent:"+form] == 0 {
			t.Errorf("the independent subsets never produced the %s form", form)
		}
	}
	for _, form := range []string{"presence", "plain_enum", "selection_all_in", "selection_partly_in"} {
		if forms["title:"+form] == 0 {
			t.Errorf("the title rule's subsets never produced the %s form", form)
		}
	}
	if forms["title:selection_only"] != 0 {
		t.Errorf("the title rule's own subsets produced the selection-only form %d times; a selected inventory's plain pair is always owned", forms["title:selection_only"])
	}
	if chosen["written_once"] == 0 || chosen["per_selector"] == 0 {
		t.Errorf("the form choice was never exercised both ways: %v", chosen)
	}
}
