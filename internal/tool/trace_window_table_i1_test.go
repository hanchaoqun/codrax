package tool

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// §391 increment 1 integration fix-up pins (tool side).

// CR-5 (mutant t01): the offered-selector mapping walks objects as well as
// arrays — an answer or patch argument nests its blocks under an object
// ({"blocks":[…]}, a patch op's block), and a later witness's selector there
// is read as its identity's offered selector.
func TestI1OfferedSelectorsMapNestedBlocks(t *testing.T) {
	_, _, contract, first, later := t12TwinTimelineContext(t)
	selector := func(id string) map[string]any {
		return map[string]any{"id": "timeline", "kind": "table", "runtime_measurement": map[string]any{"observation_id": id, "view": string(types.RuntimeMeasurementTimeline)}}
	}
	for name, args := range map[string]any{
		"answer": map[string]any{"blocks": []any{selector(later.ObservationID)}},
		"patch":  map[string]any{"operations": []any{map[string]any{"op": "replace", "block": selector(later.ObservationID)}}},
	} {
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		mapped := string(RuntimeMeasurementOfferedSelectors(raw, contract))
		if strings.Contains(mapped, later.ObservationID) || !strings.Contains(mapped, first.ObservationID) {
			t.Errorf("%s: a nested later-witness selector is not mapped to the offered one: %s", name, mapped)
		}
	}
}

// FACES-5: Choices() stays the binding universe by ruling (R-391-1). The
// producer-default display never selects a repeated publication, and the
// answer schema never offers one; an answer that nevertheless names a later
// witness explicitly binds that witness's own table, which the decision has
// proved equal to the first witness's by the table guard — the same rows
// under the witness's own receipt (§29.21: each witness keeps its own
// deterministic receipt; nothing is re-attributed to another call).
func TestI1ExplicitTwinSelectorBindsItsOwnEqualTable(t *testing.T) {
	bus, rm, contract, first, later := t12TwinTimelineContext(t)
	twins := contract.TraceWindowTableRecordTwins()
	if twins[later.ObservationID] != first.ObservationID {
		t.Fatalf("fixture: the later witness must be decided a twin of the first: %v", twins)
	}
	defaults := types.RuntimeNativeFactDisplaySelections(&rm, contract)
	if len(defaults) == 0 {
		t.Fatal("fixture: the request must select producer-default displays")
	}
	for _, receipt := range defaults {
		if _, twin := twins[receipt.ObservationID]; twin {
			t.Errorf("the producer-default display selects a repeated publication: %s/%s", receipt.ObservationID, receipt.View)
		}
	}
	if !reflect.DeepEqual(first.Rows, later.Rows) || !reflect.DeepEqual(first.Columns, later.Columns) {
		t.Fatal("fixture: twins carry equal tables")
	}
	result := b1659bExecuteAnswer(t, bus, map[string]any{"blocks": []any{
		map[string]any{"id": "lead", "kind": "summary", "text": "The selected timeline is shown below."},
		map[string]any{"id": "timeline", "kind": "table", "runtime_measurement": map[string]any{"observation_id": later.ObservationID, "view": string(types.RuntimeMeasurementTimeline)}},
	}}, false)
	if !result.Success {
		t.Fatal(result.Summary)
	}
	bound := 0
	for _, block := range bus.Mutable.AnswerDocumentV2().Blocks {
		if block.RuntimeMeasurement == nil || !strings.HasSuffix(block.RuntimeMeasurement.ObservationID, "#"+TraceThreadTimelinePredicate) {
			continue
		}
		bound++
		receipt := block.RuntimeMeasurement
		if receipt.ObservationID != later.ObservationID || !receipt.IsBound() {
			t.Fatalf("the explicit selector is not bound under the witness's own receipt: %+v", receipt)
		}
		if !reflect.DeepEqual(receipt.BoundTable.Rows, first.Rows) {
			t.Fatal("the bound twin table's rows differ from the first witness's")
		}
	}
	if bound != 1 {
		t.Fatalf("one timeline block expected, got %d", bound)
	}
}
