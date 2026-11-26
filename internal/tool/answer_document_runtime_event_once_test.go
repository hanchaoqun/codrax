package tool

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// The rung finds the event-selection choices once per schema build and hands
// the one list to the block property's event branch and to the title rule
// (critic-equiv N5). The two functions below are the code of f558c681e,
// copied verbatim (internal/tool/answer_document_runtime_event.go), which
// bound every choice separately for the flag and for the branch, with the
// per-table row listing of 25ccae405 that the branch carries since. They are
// the reference the refactor is pinned against, so the pin does not depend on
// the product functions it judges.

func runtimeEventChoicesAvailableBeforeTheRung(view *types.AnswerSemanticView) bool {
	if view == nil {
		return false
	}
	for _, table := range view.RuntimeMeasurementContract.Choices() {
		ref := &types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View, EventSelection: &types.RuntimeEventSelection{}}
		if types.BindRuntimeMeasurementReceipt(ref, view.RuntimeMeasurementContract) {
			return true
		}
	}
	return false
}

func runtimeEventSelectorSchemaBeforeTheRung(base map[string]any, choices []types.RuntimeMeasurementTable, contract *types.RuntimeMeasurementContract) map[string]any {
	var eventIDs []string
	var conditions []any
	for _, table := range choices {
		ref := &types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View, EventSelection: &types.RuntimeEventSelection{}}
		if !types.BindRuntimeMeasurementReceipt(ref, contract) || table.EventData == nil {
			continue
		}
		var rowIDs, fieldKeys []string
		for _, row := range table.EventData.Rows {
			if contract.EventRowListed(table.ObservationID, row.ID) {
				rowIDs = append(rowIDs, row.ID)
			}
		}
		for _, field := range table.EventData.Fields {
			fieldKeys = append(fieldKeys, field.Key)
		}
		selection := map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"row_ids":    runtimeEventChoiceArray(rowIDs, types.TraceEventSearchInventoryRowLimit),
			"field_keys": runtimeEventChoiceArray(fieldKeys, 128),
			"group_by":   runtimeEventChoiceArray(fieldKeys, 4),
		}}
		selection["if"] = map[string]any{"required": []string{"group_by"}, "properties": map[string]any{"group_by": map[string]any{"minItems": 1}}}
		selection["then"] = map[string]any{"properties": map[string]any{"field_keys": map[string]any{"maxItems": 0}}}
		eventIDs = append(eventIDs, table.ObservationID)
		conditions = append(conditions, map[string]any{
			"if":   map[string]any{"properties": map[string]any{"observation_id": map[string]any{"const": table.ObservationID}}},
			"then": map[string]any{"properties": map[string]any{"event_selection": selection}},
		})
	}
	return map[string]any{
		"description": runtimeMeasurementTeaching + " " + runtimeEventSelectionTeaching,
		"type":        "object", "additionalProperties": false, "required": []string{"observation_id", "view"},
		"properties": map[string]any{"observation_id": map[string]any{"type": "string"}, "view": map[string]any{"type": "string"}, "event_selection": map[string]any{"type": "object"}},
		"if":         map[string]any{"required": []string{"event_selection"}},
		"then": map[string]any{"allOf": conditions, "properties": map[string]any{
			"observation_id": map[string]any{"enum": eventIDs}, "view": map[string]any{"const": "members"},
		}}, "else": base,
	}
}

// TestSourceTitleRungFindsTheEventChoicesOnceAndMovesNothingElse pins the
// refactor on every mixed contract, the universes where the written-once form
// would be larger included: the flag that gates the event-selection surfaces
// and the event branch of the block property are byte-identical to what
// f558c681e computed, and the title rule's selection ids are exactly the ids
// the published event branch admits. The rest of the projection is the
// parent's code unchanged, so the runtime_measurement property and every
// allOf entry other than the title rule cannot move.
func TestSourceTitleRungFindsTheEventChoicesOnceAndMovesNothingElse(t *testing.T) {
	type universe struct {
		name string
		view *types.AnswerSemanticView
	}
	var universes []universe
	for _, variant := range sourceTitleVariants {
		universes = append(universes, universe{variant.Name, types.BuildAnswerSemanticViewForBusContext(sourceTitleRungBus(t, variant.Publications...))})
	}
	all := types.BuildAnswerSemanticViewForBusContext(sourceTitleRungBus(t, sourceTitleRungPublications...))
	var inventories []types.RuntimeMeasurementTable
	for _, table := range all.RuntimeMeasurementContract.Tables {
		if table.EventData != nil {
			inventories = append(inventories, table)
		}
	}
	for _, tables := range []struct {
		name   string
		tables []types.RuntimeMeasurementTable
	}{
		{"one_owned_one_unowned_inventory", inventories},
		{"ten_legacy_tables_and_the_two_inventories", append(sourceTitleLegacyTables(10), inventories...)},
		{"legacy_tables_only", sourceTitleLegacyTables(4)},
	} {
		c := all.RuntimeMeasurementContract.Clone()
		c.Tables = append([]types.RuntimeMeasurementTable(nil), tables.tables...)
		v := *all
		v.RuntimeMeasurementContract = c
		universes = append(universes, universe{tables.name, &v})
	}
	withEvents := 0
	for _, u := range universes {
		t.Run(u.name, func(t *testing.T) {
			contract := u.view.RuntimeMeasurementContract
			choices := contract.Choices()
			eventTables := runtimeEventSelectableTables(choices, contract)
			want := runtimeEventChoicesAvailableBeforeTheRung(u.view)
			if got := len(eventTables) > 0; got != want || runtimeEventChoicesAvailable(u.view) != want {
				t.Fatalf("event choices available: one list %t, runtimeEventChoicesAvailable %t, f558c681e %t", got, runtimeEventChoicesAvailable(u.view), want)
			}
			if want {
				withEvents++
			}
			base := func() map[string]any {
				var pairs []any
				for _, table := range choices {
					pairs = append(pairs, map[string]any{"observation_id": table.ObservationID, "view": string(table.View)})
				}
				return map[string]any{"type": "object", "enum": pairs, "required": []string{"observation_id", "view"}, "additionalProperties": false}
			}
			got := sourceTitleMarshal(t, runtimeEventSelectorSchema(base(), eventTables, contract))
			before := sourceTitleMarshal(t, runtimeEventSelectorSchemaBeforeTheRung(base(), choices, contract))
			if !bytes.Equal(got, before) {
				t.Fatalf("the event branch moved:\n got %s\nwant %s", got, before)
			}
			// The title rule reads the ids the published branch admits.
			full := sourceTitleMap(sourceTitleDecode(t, BuildAnswerDocumentParametersFor(u.view)))
			rm := sourceTitleMap(sourceTitleMap(sourceTitleMap(sourceTitleMap(sourceTitleMap(full["properties"])["blocks"])["items"])["properties"])["runtime_measurement"])
			published := sourceTitleStrings(sourceTitleMap(sourceTitleMap(sourceTitleMap(rm["then"])["properties"])["observation_id"])["enum"])
			if fmt.Sprint(published) != fmt.Sprint(runtimeSelectorUniverseOf(choices, eventTables).eventIDs) {
				t.Fatalf("the title rule's selection ids %v are not the ids the block property admits %v", runtimeSelectorUniverseOf(choices, eventTables).eventIDs, published)
			}
		})
	}
	if withEvents == 0 || withEvents == len(universes) {
		t.Fatalf("%d of %d universes publish event inventories; the pin needs both kinds", withEvents, len(universes))
	}
}
