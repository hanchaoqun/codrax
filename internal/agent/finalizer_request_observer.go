package agent

import (
	"encoding/json"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// DynamicContextUnit is one unit of a finalizer dispatch's dynamic context,
// as its producer rendered it for that dispatch.
type DynamicContextUnit struct {
	// Unit is the name the unit is registered under.
	Unit string
	// Deferred is true for a unit the first pass only positions and the
	// second pass renders.
	Deferred bool
	// Paged means Expanded remains available through read_frame_evidence.
	Paged bool
	// Text is the unit as the request carries it: what its producer returned,
	// or what a unit that writes for itself wrote. It is empty when the
	// producer had nothing to say for this dispatch.
	Text string
	// Expanded is set only when the request carries the shorter of two forms
	// holding the same evidence; it is the longer form.
	Expanded string
	// Shorter is set only when the request carries the longer of two forms
	// holding the same evidence; it is the shorter form, the one the
	// request's smallest form would carry.
	Shorter string
	// NotBuilt is true for a second-pass unit that was given its position
	// but never rendered. Only a cancelled dispatch leaves a unit so, and a
	// dispatch cancelled before its first request (during construction, or
	// after it while the first iteration builds its tool list) hands no
	// request to its guard, so no observed request lists one.
	NotBuilt bool
}

// FinalizerRequest is one request of a finalizer dispatch as its byte guard
// measured it, whether the guard let it through or refused it.
type FinalizerRequest struct {
	// Messages and Tools are the request itself, shared with the dispatch:
	// an observer reads them and changes nothing.
	Messages []llm.Message
	Tools    []llm.ToolSchema
	// ContentBytes is the guard's measure of Messages and Tools, and
	// AllocationBytes what the dispatch may spend; the latter is zero for a
	// dispatch that plans no allocation.
	ContentBytes    int
	AllocationBytes int
	// Refused is true when the guard refused the request, so no model
	// received it.
	Refused bool
	// Receipt is the dispatch's byte receipt as it logs it, nil for a
	// dispatch that plans no allocation.
	Receipt json.RawMessage
	// DynamicContext is the dynamic instruction this dispatch built, and
	// DynamicUnits its units in the order they stand in it.
	DynamicContext string
	DynamicUnits   []DynamicContextUnit
	// MeasurementTables is the §391 B2 instrument check of the request
	// (answerRequestMeasurementTables), computed only for an observer.
	MeasurementTables AnswerRequestMeasurementTables
	// CallCapacityStamps is the §391 B2 instrument check of the call-level
	// truncation fact (answerRequestCallCapacityStamps), computed only for an
	// observer.
	CallCapacityStamps AnswerRequestCallCapacityStamps
}

// FinalizerRequestObserver receives every request a finalizer dispatch hands
// to its byte guard, after the guard has measured it.
type FinalizerRequestObserver func(FinalizerRequest)

// observedRequestLedgerInput is the ledger input the current dispatch's
// dynamic context was built from, kept only for an observed dispatch.
func (e *answerDocumentEvaluator) observedRequestLedgerInput() (types.ObservationLedgerInput, bool) {
	if e == nil {
		return types.ObservationLedgerInput{}, false
	}
	return e.requestLedgerInput, e.requestLedgerInputKept
}

// finalizerRequestObservation describes one guarded request of the current
// dispatch. guardErr is what the guard returned for it.
func (e *answerDocumentEvaluator) finalizerRequestObservation(messages []llm.Message, tools []llm.ToolSchema, guardErr error) FinalizerRequest {
	request := FinalizerRequest{Messages: messages, Tools: tools, ContentBytes: llm.EstimateRequestBytes(messages, tools), Refused: guardErr != nil}
	if e == nil {
		return request
	}
	request.DynamicContext, request.DynamicUnits = e.dynamicContext, e.dynamicUnits
	if e.promptBudget != nil {
		request.AllocationBytes = e.promptBudget.RequestAllocationBytes
		request.Receipt, _ = json.Marshal(e.promptBudget)
	}
	return request
}

// finalizerFirstRequestPlan is the evaluator's side of the plan's account of
// the dispatch's first request: closeFirstRequestPlan measures the tool
// schema of the request the plan chose and writes the plan's receipt. The
// dispatch calls it once, after it has built its dynamic context and, when
// its loop is to run, reset its running tool-result buffer.
type finalizerFirstRequestPlan interface {
	closeFirstRequestPlan()
}

func (e *answerDocumentEvaluator) closeFirstRequestPlan() {
	if e == nil {
		return
	}
	e.promptBudget.closeFirstRequest()
}

// finalizerFirstRequestReceipt is the evaluator's side of the dispatch's byte
// receipt: closeFirstRequestReceipt records the guard's figures for the first
// request and writes the closed receipt.
type finalizerFirstRequestReceipt interface {
	closeFirstRequestReceipt(messages []llm.Message, tools []llm.ToolSchema, wireBodyBytes *int)
}

func (e *answerDocumentEvaluator) closeFirstRequestReceipt(messages []llm.Message, tools []llm.ToolSchema, wireBodyBytes *int) {
	if e == nil || e.promptBudget == nil {
		return
	}
	e.promptBudget.recordFirstRequestGuard(messages, tools)
	e.promptBudget.WireBodyBytes = wireBodyBytes
	e.promptBudget.writeFirstRequestReceipt()
}
