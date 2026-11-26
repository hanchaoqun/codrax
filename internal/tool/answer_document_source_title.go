package tool

import (
	"fmt"

	"github.com/hanchaoqun/codrax/internal/types"
)

// appendRuntimeMeasurementSourceTitleSchema states the source-owned title
// rule: a block whose selector's current source owns the heading has an
// empty title. The rule is written at the position of today's first title
// branch, with today's then-body, in the smaller of two equivalent forms:
// one condition for the whole source-owned subset (runtimeSelectorUniverse
// condition), or one branch per source-owned selector. Both forms hold for
// exactly the same admitted selectors, so every verdict, under JSON Schema
// and under toolparam, is the same; the per-selector form is kept wherever
// the written-once form is not smaller.
func appendRuntimeMeasurementSourceTitleSchema(conditions []map[string]any, properties map[string]any, universe runtimeSelectorUniverse) []map[string]any {
	branches := runtimeMeasurementSourceTitleBranches(universe, runtimeMeasurementSourceOwned)
	if len(branches) == 0 {
		return conditions
	}
	conditions = append(conditions, branches...)
	if title, ok := properties["title"].(map[string]any); ok {
		title["description"] = fmt.Sprint(title["description"]) + " " + types.RuntimeMeasurementSourceTitleTeaching
	}
	return conditions
}

func runtimeMeasurementSourceOwned(table types.RuntimeMeasurementTable) bool {
	_, _, ok := table.NativeSourcePresentation("")
	return ok
}

func runtimeMeasurementSourceTitleThen() map[string]any {
	return map[string]any{"properties": map[string]any{"title": map[string]any{"maxLength": 0}}}
}

// runtimeMeasurementSourceTitleBranches returns the title rule for the choices
// owned selects, or nothing when none is owned. An event selection binds the
// same table as its plain pair, so it is in the subset exactly when its
// (observation_id, members) choice is. The written-once form is taken only
// when its encoding, selection part included, is shorter than the
// per-selector branches it replaces.
func runtimeMeasurementSourceTitleBranches(universe runtimeSelectorUniverse, owned func(types.RuntimeMeasurementTable) bool) []map[string]any {
	perSelector := runtimeMeasurementSourceTitlePerSelector(universe.choices, owned)
	if len(perSelector) == 0 {
		return nil
	}
	type pair struct {
		id   string
		view types.RuntimeMeasurementView
	}
	ownedPairs := map[pair]bool{}
	for _, table := range universe.choices {
		if owned(table) {
			ownedPairs[pair{table.ObservationID, table.View}] = true
		}
	}
	cond, ok := universe.condition(
		func(table types.RuntimeMeasurementTable) bool {
			return ownedPairs[pair{table.ObservationID, table.View}]
		},
		func(id string) bool { return ownedPairs[pair{id, types.RuntimeMeasurementMembers}] })
	if !ok {
		return perSelector
	}
	once := []map[string]any{{"if": cond, "then": runtimeMeasurementSourceTitleThen()}}
	onceLen, onceOK := schemaEncodedLen(once)
	perSelectorLen, perSelectorOK := schemaEncodedLen(perSelector)
	if onceOK && perSelectorOK && onceLen < perSelectorLen {
		return once
	}
	return perSelector
}

// runtimeMeasurementSourceTitlePerSelector is the rule with one branch per
// owned choice. It matches the id/view fields, not an entire object enum: a
// native event selection legitimately carries its additional exact subset.
func runtimeMeasurementSourceTitlePerSelector(choices []types.RuntimeMeasurementTable, owned func(types.RuntimeMeasurementTable) bool) []map[string]any {
	var conditions []map[string]any
	for _, table := range choices {
		if !owned(table) {
			continue
		}
		selector := map[string]any{
			"required": []string{"observation_id", "view"},
			"properties": map[string]any{
				"observation_id": map[string]any{"const": table.ObservationID},
				"view":           map[string]any{"const": string(table.View)},
			},
		}
		// The executable validator supports allOf/if, not anyOf.
		conditions = append(conditions, map[string]any{
			"if": map[string]any{"required": []string{"runtime_measurement"},
				"properties": map[string]any{"runtime_measurement": selector}},
			"then": runtimeMeasurementSourceTitleThen(),
		})
	}
	return conditions
}

func runtimeMeasurementSourceTitleHint(block types.AnswerBlock, view *types.AnswerSemanticView, index int) (emitFixHint, bool) {
	if block.RuntimeMeasurement == nil || block.Title == "" || view == nil {
		return emitFixHint{}, false
	}
	receipt := *block.RuntimeMeasurement
	if !types.BindRuntimeMeasurementReceipt(&receipt, view.RuntimeMeasurementContract) {
		return emitFixHint{}, false
	}
	if _, _, owned := receipt.BoundTable.NativeSourcePresentation(""); !owned {
		return emitFixHint{}, false
	}
	return emitFixHint{
		Field: fmt.Sprintf("blocks[%d].title", index),
		ExpectedShape: fmt.Sprintf("Omit title; keep runtime_measurement.observation_id=%q and view=%q (and its event_selection, if present). The current source binding supplies the heading. For a patch, replace only this complete block without title; preserve unrelated blocks.",
			receipt.ObservationID, receipt.View),
		Reason:    "A model title competes with this native selector's current source-owned heading; title text is not interpreted.",
		ForceHard: true, HardSignal: preEmitHardSignalExactReceiptBinding,
	}, true
}
