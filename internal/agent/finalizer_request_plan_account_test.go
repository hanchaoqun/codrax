package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The plan accounts for every unit of the first request: the receipt lists
// the units in the order they stand, each once, with the form the request
// carries it in and its bytes there; with what lies between them they add
// up to the dynamic message, and the expanded request is the planned one
// with every unit in its expanded form.

type planAccountReceipt struct {
	firstRequestReceipt
	EquivalentGroups     int                    `json:"equivalent_groups_compacted"`
	EquivalentSaved      int                    `json:"equivalent_bytes_saved"`
	ExpandedRequestBytes *int                   `json:"expanded_request_bytes"`
	Units                []finalizerUnitAccount `json:"units"`
	BytesOutsideUnits    *int                   `json:"bytes_outside_units"`
}

func decodePlanAccount(t *testing.T, raw []byte) planAccountReceipt {
	t.Helper()
	var receipt planAccountReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatalf("receipt %s: %v", raw, err)
	}
	if err := json.Unmarshal(raw, &receipt.firstRequestReceipt); err != nil {
		t.Fatalf("receipt %s: %v", raw, err)
	}
	return receipt
}

// checkPlanAccount holds one observed request's receipt to its units.
func checkPlanAccount(t *testing.T, request FinalizerRequest) planAccountReceipt {
	t.Helper()
	receipt := decodePlanAccount(t, request.Receipt)
	var want []finalizerUnitAccount
	for _, unit := range request.DynamicUnits {
		account := finalizerUnitAccount{Unit: dynamicContextUnitID(unit.Unit), Class: finalizerUnitClassRequired, Form: finalizerUnitFormExpanded, Bytes: len(unit.Text)}
		switch {
		case unit.NotBuilt:
			account.Form = finalizerUnitFormNotBuilt
		case unit.Expanded != "":
			account.Form, account.ExpandedBytes = finalizerUnitFormShorter, len(unit.Expanded)
		case unit.Text == "":
			continue
		}
		want = append(want, account)
	}
	if len(receipt.Units) != len(want) {
		t.Fatalf("the receipt lists %d units, the request carries %d: %+v", len(receipt.Units), len(want), receipt.Units)
	}
	sum, seen, last := 0, map[dynamicContextUnitID]bool{}, -1
	for i, got := range receipt.Units {
		if got != want[i] {
			t.Fatalf("unit %d on the receipt %+v, in the request %+v", i, got, want[i])
		}
		// I8: every unit once, in registration order, second-pass units in
		// the position they were registered at. The plan's trace-file unit,
		// assembled last, stands first.
		position := dynamicContextUnitPosition(dynamicContextUnit{ID: got.Unit})
		if got.Unit == dynamicUnitTraceFilesAndQueryRecords.ID && i == 0 {
			seen[got.Unit] = true
			sum += got.Bytes
			continue
		}
		if seen[got.Unit] || position <= last || position == len(answerDocDynamicContextUnits) {
			t.Fatalf("unit %s stands out of registration order or twice: %+v", got.Unit, receipt.Units)
		}
		seen[got.Unit], last = true, position
		sum += got.Bytes
	}
	if sum+intField(t, "bytes_outside_units", receipt.BytesOutsideUnits) != receipt.PublishedBytes || receipt.PublishedBytes != len(request.DynamicContext) {
		t.Fatalf("units %d + outside %v must be the dynamic message's %d bytes (%d)", sum, receipt.BytesOutsideUnits, receipt.PublishedBytes, len(request.DynamicContext))
	}
	shorterSaved := 0
	for _, unit := range receipt.Units {
		if unit.Form == finalizerUnitFormShorter {
			shorterSaved += unit.ExpandedBytes - unit.Bytes
		}
	}
	planned := intField(t, "planned_request_bytes", receipt.PlannedRequestBytes)
	if intField(t, "expanded_request_bytes", receipt.ExpandedRequestBytes) != planned+receipt.EquivalentSaved || shorterSaved != receipt.EquivalentSaved {
		t.Fatalf("expanded %v must be planned %d + the savings of the units carried shorter (%d, receipt %d)", receipt.ExpandedRequestBytes, planned, shorterSaved, receipt.EquivalentSaved)
	}
	return receipt
}

func TestFinalizerReceiptAccountsEveryUnitOnceInTheOrderItStands(t *testing.T) {
	seen, capture, err := observedFinalizerRequest(t, 2000000, nil)
	if capture.calls != 1 || !errors.Is(err, capture.stop) || len(seen) != 1 {
		t.Fatalf("fixture: calls=%d err=%v observed=%d", capture.calls, err, len(seen))
	}
	receipt := checkPlanAccount(t, seen[0])
	// I4: the request the adapter received names no unit as not built.
	if len(receipt.NotExecuted) != 0 {
		t.Fatalf("a request that reaches the adapter has every unit built: %+v", receipt.NotExecuted)
	}
	for _, unit := range receipt.Units {
		if unit.Form != finalizerUnitFormExpanded {
			t.Fatalf("with room to spare every unit is in its expanded form: %+v", unit)
		}
	}
	if receipt.EquivalentGroups != 0 || intField(t, "expanded_request_bytes", receipt.ExpandedRequestBytes) != intField(t, "planned_request_bytes", receipt.PlannedRequestBytes) {
		t.Fatalf("nothing was carried shorter, so expanded = planned: %s", seen[0].Receipt)
	}
	ledger := false
	for _, unit := range receipt.Units {
		ledger = ledger || unit.Unit == dynamicUnitObservationLedger.ID
	}
	if !ledger {
		t.Fatal("fixture no longer renders the second-pass ledger, so the order of second-pass units is not exercised")
	}
}

// A unit carried in its shorter equivalent form is accounted for in it, with
// its expanded bytes; the expanded request differs from the planned one by
// exactly the savings.
func TestFinalizerReceiptAccountsAUnitCarriedInItsShorterForm(t *testing.T) {
	run := func(window int) ([]FinalizerRequest, *hmc326BudgetCapture, error) {
		ctx := hmc362RosterContext(t)
		registry := tool.NewRegistry()
		registry.Register(&tool.EmitAnswerDocument{})
		registry.Register(&tool.EmitAnswerDocumentPatch{})
		capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("stop at the adapter")}, window: window}
		var seen []FinalizerRequest
		agent := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
			AgentSettings:            types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
			FinalizerRequestObserver: func(request FinalizerRequest) { seen = append(seen, request) }})
		_, err := agent.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
		return seen, capture, err
	}
	wide, capture, err := run(2_000_000)
	if capture.calls != 1 || !errors.Is(err, capture.stop) || len(wide) != 1 {
		t.Fatalf("roomy baseline: calls=%d err=%v", capture.calls, err)
	}
	full := llm.EstimateRequestBytes(capture.messages, capture.tools)
	tight, capture, err := run((full - 1500) * 2 / 7)
	if capture.calls != 1 || !errors.Is(err, capture.stop) || len(tight) != 1 {
		t.Fatalf("the equivalent compact request should be sent: calls=%d err=%v", capture.calls, err)
	}
	receipt := checkPlanAccount(t, tight[0])
	if receipt.EquivalentGroups != 1 || receipt.EquivalentSaved <= 0 {
		t.Fatalf("fixture no longer carries a unit in its shorter form: %s", tight[0].Receipt)
	}
	if expanded := intField(t, "expanded_request_bytes", receipt.ExpandedRequestBytes); expanded != full {
		t.Fatalf("the expanded request (%d) is the request with nothing carried shorter (%d)", expanded, full)
	}
}

// I4 in the other direction: a dispatch cancelled while its second pass
// renders the ledger (the dispatch's clock cancels it at the ledger's
// checkpoint, so the ledger is built and the unit after it is not) sends
// nothing, and its receipt names that unit as not built, in its registration
// position.
func TestFinalizerReceiptOfACancelledSecondPassNamesTheUnitNotBuilt(t *testing.T) {
	logs := withTempDebugLogger(t)
	dispatch, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := func(at DynamicContextCheckpoint) (elapsed time.Duration) {
		if at.Unit == string(dynamicUnitObservationLedger.ID) && at.Deferred {
			cancel()
		}
		return 0
	}
	seen, capture, err := observedFinalizerRequestUnder(t, dispatch, 2000000, func(at DynamicContextCheckpoint) time.Duration { return clock(at) })
	if !errors.Is(err, context.Canceled) || capture.calls != 0 || len(seen) != 0 {
		t.Fatalf("a dispatch cancelled in its second pass sends and measures nothing: err=%v calls=%d observed=%d", err, capture.calls, len(seen))
	}
	text := logs()
	logged := loggedFirstRequestReceipts(text)
	if len(logged) != 1 || len(loggedClosedReceipts(text)) != 0 {
		t.Fatalf("one plan receipt and none closed, got %d and %d", len(logged), len(loggedClosedReceipts(text)))
	}
	receipt := decodePlanAccount(t, []byte(logged[0]))
	var notBuilt []dynamicContextUnitID
	for _, unit := range receipt.Units {
		if unit.Form == finalizerUnitFormNotBuilt {
			if unit.Bytes != 0 {
				t.Fatalf("a unit not built carries no bytes: %+v", unit)
			}
			notBuilt = append(notBuilt, unit.Unit)
		}
	}
	want := dynamicUnitInvestigationNarrativeHandoff.ID
	if len(notBuilt) != 1 || notBuilt[0] != want || len(receipt.NotExecuted) != 1 || receipt.NotExecuted[0].Unit != want {
		t.Fatalf("the receipt names %s, the second-pass unit after the cancellation, as not built: %s", want, logged[0])
	}
	ledgerBuilt := false
	for _, unit := range receipt.Units {
		ledgerBuilt = ledgerBuilt || unit.Unit == dynamicUnitObservationLedger.ID && unit.Form == finalizerUnitFormExpanded && unit.Bytes > 0
	}
	if !ledgerBuilt {
		t.Fatalf("the ledger rendered before the cancellation was seen and is accounted as built: %s", logged[0])
	}
}

// The account is the plan's, not the observer's: a dispatch nobody observes
// writes the same account of the same request. Both dispatches run on one
// finalizer state, after a first dispatch that settles what a dispatch
// records on it: two fixture instances name their queries by different
// publications, which some units order by.
func TestFinalizerReceiptAccountIsWrittenWithoutAnObserver(t *testing.T) {
	logs := withTempDebugLogger(t)
	ctx, path := hmc320BusinessFinalizer(t)
	hmc320BusinessQuery(t, ctx, path, map[string]any{"pid": 700})
	unobservedDispatch := func(name string) {
		plain := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("captured first request")}, window: 2000000}
		registry := tool.NewRegistry()
		registry.Register(&tool.EmitAnswerDocument{})
		registry.Register(&tool.EmitAnswerDocumentPatch{})
		finalizer := NewFinalizerAgent(&Dependencies{LLM: plain, Tools: registry, MaxIterations: 1,
			AgentSettings: types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce}})
		if _, err := finalizer.Execute(ctx, traceTeachingSkill(t, "answer-document-skill")); plain.calls != 1 || !errors.Is(err, plain.stop) {
			t.Fatalf("%s fixture: calls=%d err=%v", name, plain.calls, err)
		}
	}
	unobservedDispatch("settling")
	seen, capture, err := observedFinalizerRequestOn(t, ctx, nil, 2000000, nil)
	if capture.calls != 1 || !errors.Is(err, capture.stop) || len(seen) != 1 {
		t.Fatalf("observed fixture: calls=%d err=%v", capture.calls, err)
	}
	observed := checkPlanAccount(t, seen[0])
	unobservedDispatch("unobserved")
	text := logs()
	logged, closed := loggedFirstRequestReceipts(text), loggedClosedReceipts(text)
	if len(logged) != 3 || len(closed) != 3 || closed[1] != string(seen[0].Receipt) {
		t.Fatalf("three dispatches, three plan and three closed receipts, the second closed one the observed one; logged %d and %d", len(logged), len(closed))
	}
	logged = logged[1:]
	unobserved := decodePlanAccount(t, []byte(logged[1]))
	if len(unobserved.Units) == 0 || len(unobserved.Units) != len(observed.Units) {
		t.Fatalf("the unobserved dispatch accounts for %d units, the observed one for %d", len(unobserved.Units), len(observed.Units))
	}
	for i := range observed.Units {
		if unobserved.Units[i] != observed.Units[i] {
			t.Fatalf("unit %d: observed %+v, unobserved %+v", i, observed.Units[i], unobserved.Units[i])
		}
	}
	if *unobserved.BytesOutsideUnits != *observed.BytesOutsideUnits || unobserved.PublishedBytes != observed.PublishedBytes {
		t.Fatalf("the two accounts of one request differ: %s / %s", logged[0], logged[1])
	}
}

// The receipt states the request's smallest registered form, the floor the
// batch gate holds that form to, and the headroom it leaves: reporting only,
// so the request the plan sends is the same with them as without.
func TestFinalizerReceiptStatesTheSmallestFormAndTheFloorItIsHeldTo(t *testing.T) {
	type floorReceipt struct {
		planAccountReceipt
		Minimal  *int `json:"minimal_request_bytes"`
		Floor    *int `json:"floor_bytes"`
		Headroom *int `json:"headroom_bytes"`
	}
	run := func(window int) (FinalizerRequest, floorReceipt, *hmc326BudgetCapture) {
		ctx := hmc362RosterContext(t)
		registry := tool.NewRegistry()
		registry.Register(&tool.EmitAnswerDocument{})
		registry.Register(&tool.EmitAnswerDocumentPatch{})
		capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("stop at the adapter")}, window: window}
		var seen []FinalizerRequest
		agent := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
			AgentSettings:            types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
			FinalizerRequestObserver: func(request FinalizerRequest) { seen = append(seen, request) }})
		_, _ = agent.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
		if len(seen) != 1 {
			t.Fatalf("window %d: observed %d requests", window, len(seen))
		}
		var receipt floorReceipt
		if err := json.Unmarshal(seen[0].Receipt, &receipt); err != nil {
			t.Fatal(err)
		}
		receipt.planAccountReceipt = checkPlanAccount(t, seen[0])
		return seen[0], receipt, capture
	}
	for _, tc := range []struct {
		name   string
		window func(full int) int
		taken  bool
	}{
		{"with room, the longer form is carried and the shorter one is its smallest form", func(int) int { return 2_000_000 }, false},
		{"under pressure, the request already is its smallest form", func(full int) int { return (full - 1500) * 2 / 7 }, true},
		{"refused, the floor is the absolute share", func(full int) int { return 20000 }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, wide, capture := run(2_000_000)
			full := llm.EstimateRequestBytes(capture.messages, capture.tools)
			if intField(t, "planned_request_bytes", wide.PlannedRequestBytes) != full {
				t.Fatalf("fixture: planned %v, sent %d", wide.PlannedRequestBytes, full)
			}
			request, receipt, _ := run(tc.window(full))
			planned := intField(t, "planned_request_bytes", receipt.PlannedRequestBytes)
			minimal := intField(t, "minimal_request_bytes", receipt.Minimal)
			unused := 0
			for _, unit := range request.DynamicUnits {
				if unit.Shorter != "" {
					unused += len(unit.Text) - len(unit.Shorter)
					if unit.Expanded != "" || len(unit.Shorter) >= len(unit.Text) {
						t.Fatalf("a unit carries its longer form and names a shorter one: %s", unit.Unit)
					}
				}
			}
			if tc.taken != (receipt.EquivalentGroups == 1) || tc.taken != (unused == 0) || planned-minimal != unused {
				t.Fatalf("planned %d less the smallest form %d must be the %d bytes the unused shorter forms save (compacted %d)", planned, minimal, unused, receipt.EquivalentGroups)
			}
			if !tc.taken && minimal >= planned {
				t.Fatal("with room the roster is carried in its longer form, so the smallest form is smaller")
			}
			if tc.taken && minimal != planned {
				t.Fatalf("a request already in its shorter forms is its own smallest form: %d / %d", minimal, planned)
			}
			allocation := receipt.AllocationBytes
			wantFloor := max((allocation*30+999)/1000, 16384)
			if intField(t, "floor_bytes", receipt.Floor) != wantFloor || intField(t, "headroom_bytes", receipt.Headroom) != allocation-minimal {
				t.Fatalf("floor %v (want %d) and headroom %v (want %d) of an allocation of %d", receipt.Floor, wantFloor, receipt.Headroom, allocation-minimal, allocation)
			}
		})
	}
}
