package tool

import (
	"encoding/json"

	"github.com/hanchaoqun/codrax/internal/types"
)

// runtimeSelectorUniverse is the exact set of runtime_measurement values the
// block property built by projectRuntimeMeasurementField admits:
//
//   - every current choice as the closed object {observation_id, view} (an
//     object enum under additionalProperties=false), and
//   - when an event inventory is published, objects that carry
//     event_selection, whose observation_id is one of eventIDs and whose view
//     is "members" (runtimeEventSelectorSchema).
//
// The property rejects every other value, and a block-level allOf entry is a
// conjunct of the block's verdict, so a condition placed there decides
// membership for these values only: two conditions that agree on them give
// every instance the same verdict, under JSON Schema and under toolparam.
type runtimeSelectorUniverse struct {
	choices  []types.RuntimeMeasurementTable
	eventIDs []string
}

func runtimeSelectorUniverseOf(choices, eventTables []types.RuntimeMeasurementTable) runtimeSelectorUniverse {
	u := runtimeSelectorUniverse{choices: choices}
	for _, table := range eventTables {
		u.eventIDs = append(u.eventIDs, table.ObservationID)
	}
	return u
}

// condition returns one block-level schema that holds, for an admitted
// runtime_measurement value, exactly when the value belongs to the typed
// subset: a plain value when inPlain holds for its choice, a value carrying
// event_selection when inSelected holds for its observation id. ok is false
// for the empty subset.
//
// Only positive forms are written; each names the subset's own members, and
// none uses a boolean schema or a complement list:
//
//   - every admitted value is in the subset: presence of runtime_measurement;
//   - no event selection is in it: the bare object enum of its plain pairs,
//     which a value carrying event_selection never equals;
//   - every event selection is in it: if event_selection is present nothing
//     more, else the plain enum;
//   - some event selections are: if event_selection is present the
//     observation_id enum of those, else the plain enum;
//   - no plain pair is in it: event_selection is required, with the
//     observation_id enum of the selected ids unless they are all of them.
func (u runtimeSelectorUniverse) condition(inPlain func(types.RuntimeMeasurementTable) bool, inSelected func(string) bool) (map[string]any, bool) {
	var plain []any
	for _, table := range u.choices {
		if inPlain(table) {
			plain = append(plain, map[string]any{"observation_id": table.ObservationID, "view": string(table.View)})
		}
	}
	var selected []string
	for _, id := range u.eventIDs {
		if inSelected(id) {
			selected = append(selected, id)
		}
	}
	if len(plain) == 0 && len(selected) == 0 {
		return nil, false
	}
	allPlain, allSelected := len(plain) == len(u.choices), len(selected) == len(u.eventIDs)
	selectionPresent := func() map[string]any { return map[string]any{"required": []string{"event_selection"}} }
	selectedIDs := func() map[string]any {
		return map[string]any{"observation_id": map[string]any{"enum": append([]string(nil), selected...)}}
	}
	var value map[string]any
	switch {
	case allPlain && allSelected:
	case len(selected) == 0:
		value = map[string]any{"enum": plain}
	case len(plain) == 0:
		value = selectionPresent()
		if !allSelected {
			value["properties"] = selectedIDs()
		}
	default:
		value = map[string]any{"if": selectionPresent(), "else": map[string]any{"enum": plain}}
		if !allSelected {
			value["then"] = map[string]any{"properties": selectedIDs()}
		}
	}
	cond := map[string]any{"required": []string{"runtime_measurement"}}
	if value != nil {
		cond["properties"] = map[string]any{"runtime_measurement": value}
	}
	return cond, true
}

// schemaEncodedLen is the number of bytes v takes in an encoded schema,
// written by the encoder the projected schema is written with.
func schemaEncodedLen(v any) (int, bool) {
	raw, err := json.Marshal(v)
	return len(raw), err == nil
}
