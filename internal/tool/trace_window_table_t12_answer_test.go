package tool

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// t12TwinTimelineContext runs two window_stats calls of one window face (they
// differ only in a chain-only parameter) and returns the bus, the contract and
// the two witnesses of the target thread timeline, first one first.
func t12TwinTimelineContext(t *testing.T) (*types.BusContext, types.RequestModel, *types.RuntimeMeasurementContract, types.RuntimeMeasurementTable, types.RuntimeMeasurementTable) {
	t.Helper()
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_business_io_chain/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	bus, path := businessRefTestContext(t, string(body))
	rm := nativeFactDisplayRequest(types.RequestedAnswerDimensionObservedValue)
	bus.AnalysisIR = &types.AnalysisIR{RequestModel: rm, AnswerContract: types.AnswerContract{Language: "zh"}}
	bus.Mutable.SetRequestModel(rm)
	for _, depth := range []int{3, 4} {
		if r := businessRefTestQuery(t, bus, map[string]any{"path": path, "view": "window_stats", "pid": 100, "time_start": .999, "time_end": 1.051, "max_depth": depth}); !r.Success {
			t.Fatal(r.Summary)
		}
	}
	contract := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
	var timelines []types.RuntimeMeasurementTable
	for _, table := range contract.Choices() {
		if table.View == types.RuntimeMeasurementTimeline && strings.HasSuffix(table.ObservationID, "#"+TraceThreadTimelinePredicate) {
			timelines = append(timelines, table)
		}
	}
	if len(timelines) != 2 {
		t.Fatalf("fixture: two witnesses of the target timeline, got %d", len(timelines))
	}
	if id, _ := contract.OfferedSelector(timelines[1].ObservationID, timelines[1].View); id != timelines[0].ObservationID || len(contract.Offer()) >= len(contract.Choices()) {
		t.Fatalf("fixture: the later witness must be a twin of the first")
	}
	return bus, rm, contract, timelines[0], timelines[1]
}

// §391 B1 at the answer: an accepted answer display naming a later witness is
// materialized through the offered selector of its identity, and witnesses of
// one identity display once.
func TestT12AcceptedAnswerDisplayOfALaterWitnessUsesTheOfferedSelector(t *testing.T) {
	for _, both := range []bool{false, true} {
		t12AcceptedAnswerDisplay(t, both)
	}
}

func t12AcceptedAnswerDisplay(t *testing.T, both bool) {
	bus, rm, contract, first, later := t12TwinTimelineContext(t)
	selectors := []types.AnswerRuntimeMeasurementReceipt{{ObservationID: later.ObservationID, View: types.RuntimeMeasurementTimeline}}
	if both {
		selectors = append(selectors, types.AnswerRuntimeMeasurementReceipt{ObservationID: first.ObservationID, View: types.RuntimeMeasurementTimeline})
	}
	handoff := &types.InvestigationNativeFactHandoff{RuntimeMeasurements: selectors, AnswerDisplay: selectors}
	if !types.SealInvestigationNativeAnswerDisplay(handoff, &rm, contract) {
		t.Fatal("the later witness's selector must be accepted (Choices stays the binding universe)")
	}
	bus.Mutable.SetInvestigationComplete("native query receipt display")
	bus.Mutable.AcceptInvestigationNativeFactHandoff(handoff)
	result := b1659bExecuteAnswer(t, bus, map[string]any{"blocks": []any{map[string]any{"id": "lead", "kind": "summary", "text": "The selected timeline is shown below."}}}, false)
	if !result.Success {
		t.Fatal(result.Summary)
	}
	var shown []string
	for _, block := range bus.Mutable.AnswerDocumentV2().Blocks {
		if block.RuntimeMeasurement != nil && strings.HasSuffix(block.RuntimeMeasurement.ObservationID, "#"+TraceThreadTimelinePredicate) {
			shown = append(shown, block.RuntimeMeasurement.ObservationID)
		}
	}
	if len(shown) != 1 || shown[0] != first.ObservationID {
		t.Fatalf("displayed selectors %v (both witnesses selected: %v), want the offered %s once", shown, both, first.ObservationID)
	}
}

// §391 T2 at the repair: the pairs a diagnostic lists are the offered ones; a
// later witness's own unpublished view lists its identity's offered pairs.
func TestT12PairDiagnosticListsTheOfferedPairs(t *testing.T) {
	_, _, contract, first, later := t12TwinTimelineContext(t)
	view := &types.AnswerSemanticView{RuntimeMeasurementContract: contract}
	unknown := runtimeMeasurementPairDiagnostic(types.AnswerBlock{RuntimeMeasurement: &types.AnswerRuntimeMeasurementReceipt{ObservationID: "trace_query:unknown#x", View: types.RuntimeMeasurementSummary}}, view, "blocks[0].runtime_measurement")
	if unknown == nil || unknown.PairCount != len(contract.Offer()) {
		t.Fatalf("an unknown id lists the offered pairs: %+v (offer %d, choices %d)", unknown, len(contract.Offer()), len(contract.Choices()))
	}
	for _, pair := range unknown.CurrentPairs {
		if pair.ObservationID == later.ObservationID {
			t.Fatalf("a twin selector is never listed: %+v", pair)
		}
	}
	missing := types.RuntimeMeasurementDistribution
	for _, table := range contract.Choices() {
		if table.ObservationID == later.ObservationID && table.View == missing {
			t.Fatal("fixture: the twin must not publish the distribution view")
		}
	}
	d := runtimeMeasurementPairDiagnostic(types.AnswerBlock{RuntimeMeasurement: &types.AnswerRuntimeMeasurementReceipt{ObservationID: later.ObservationID, View: missing}}, view, "blocks[0].runtime_measurement")
	if d == nil || d.Problem != "unpublished_observation_view_pair" || d.PairCount == 0 {
		t.Fatalf("a twin's unpublished view lists its identity's offered pairs: %+v", d)
	}
	for _, pair := range d.CurrentPairs {
		if pair.ObservationID != first.ObservationID {
			t.Fatalf("listed pair %+v is not the offered selector %s", pair, first.ObservationID)
		}
	}
}

// §391 B3 at the recovery: a recovered answer argument is checked against the
// dispatched blocks schema, which offers one selector per typed table
// identity; a block naming a later witness of that identity passes the check
// as the offered selector it resolves to, while a selector no witness has
// still fails.
func TestT12RecoveredAnswerBlocksCheckTwinSelectorsAsOffered(t *testing.T) {
	bus, _, _, first, later := t12TwinTimelineContext(t)
	recovered := func(id string) json.RawMessage {
		raw, err := json.Marshal(map[string]any{"blocks": []any{map[string]any{"id": "timeline", "kind": "table",
			"runtime_measurement": map[string]any{"observation_id": id, "view": string(types.RuntimeMeasurementTimeline)}}}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for name, id := range map[string]string{"first witness": first.ObservationID, "later witness": later.ObservationID} {
		if err := validateRecoveredAnswerBlocksAgainstDispatchSchema(bus, recovered(id)); err != nil {
			t.Errorf("%s: the recovered block fails the dispatched schema: %v", name, err)
		}
	}
	unknown := strings.TrimSuffix(later.ObservationID, "#"+TraceThreadTimelinePredicate) + "#" + TraceThreadTimelinePredicate + "_unpublished"
	if err := validateRecoveredAnswerBlocksAgainstDispatchSchema(bus, recovered(unknown)); err == nil {
		t.Error("a selector no witness has passed the recovered check")
	}
}
