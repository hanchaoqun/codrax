package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The first request's byte receipt states the sizing the allocation came
// from and closes at the byte guard: what the plan expected the guard to
// measure, what the guard measured, and the difference. These tests drive
// the public finalizer entry and read the receipt the dispatch logs and the
// one its request observer is handed.

// firstRequestReceipt is the part of the receipt these tests read.
type firstRequestReceipt struct {
	WindowDerivedBytes  int                             `json:"window_derived_bytes"`
	OutputKnown         bool                            `json:"output_known"`
	OutputReserveBytes  *int                            `json:"output_reserve_bytes"`
	StaticBytes         int                             `json:"static_bytes"`
	SchemaBytes         int                             `json:"schema_bytes"`
	TailBytes           int                             `json:"tail_bytes"`
	AllocationBytes     int                             `json:"request_allocation_bytes"`
	PublishedBytes      int                             `json:"dynamic_published_bytes"`
	NotExecuted         []dynamicContextUnitNotExecuted `json:"units_not_executed"`
	WindowTokens        *int                            `json:"window_tokens"`
	OutputTokens        *int                            `json:"output_tokens"`
	BytesPerToken       *int                            `json:"bytes_per_token"`
	PlannedRequestBytes *int                            `json:"planned_request_bytes"`
	GuardRequestBytes   *int                            `json:"guard_request_bytes"`
	GuardSchemaBytes    *int                            `json:"guard_schema_bytes"`
	PostPlanBytes       *int                            `json:"post_plan_bytes"`
	PlannedSchemaBytes  *int                            `json:"planned_schema_bytes"`
}

var (
	planReceiptLine         = regexp.MustCompile(`\[diag finalizer\] phase=prompt_byte_budget receipt=(\{.*\})\n`)
	closedFirstReceiptLine  = regexp.MustCompile(`\[diag finalizer\] phase=first_request_receipt receipt=(\{.*\})\n`)
	firstRequestGuardFields = []string{"guard_request_bytes", "guard_schema_bytes", "post_plan_bytes", "wire_body_bytes"}
)

// loggedFirstRequestReceipts returns every plan receipt in the log (written
// where a dispatch has built its dynamic context), raw.
func loggedFirstRequestReceipts(log string) []string {
	var out []string
	for _, m := range planReceiptLine.FindAllStringSubmatch(log, -1) {
		out = append(out, m[1])
	}
	return out
}

// loggedClosedReceipts returns every receipt closed on a first request in
// the log, raw.
func loggedClosedReceipts(log string) []string {
	var out []string
	for _, m := range closedFirstReceiptLine.FindAllStringSubmatch(log, -1) {
		out = append(out, m[1])
	}
	return out
}

// assertReceiptLines holds a log of one dispatch to its two receipt lines:
// the plan's receipt once, where the dynamic context was built, and the
// receipt closed on the first request once, equal to what the request's
// observer was handed; the two are one receipt but for the guard's figures.
func assertReceiptLines(t *testing.T, log string, observed []byte) {
	t.Helper()
	plan, closed := loggedFirstRequestReceipts(log), loggedClosedReceipts(log)
	if len(plan) != 1 || len(closed) != 1 || closed[0] != string(observed) {
		t.Fatalf("one plan receipt and one closed receipt equal to the observed one; logged %d and %d", len(plan), len(closed))
	}
	var a, b map[string]any
	if err := json.Unmarshal([]byte(plan[0]), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(observed, &b); err != nil {
		t.Fatal(err)
	}
	for _, key := range firstRequestGuardFields {
		if _, written := a[key]; written {
			t.Fatalf("the plan receipt states %s, a figure of the guard that had not measured anything yet", key)
		}
		delete(b, key)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("the plan receipt and the closed receipt must be one receipt but for the guard's figures:\nplan   %s\nclosed %s", plan[0], observed)
	}
}

func decodeFirstRequestReceipt(t *testing.T, raw []byte) firstRequestReceipt {
	t.Helper()
	var receipt firstRequestReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatalf("receipt %s: %v", raw, err)
	}
	return receipt
}

func intField(t *testing.T, name string, v *int) int {
	t.Helper()
	if v == nil {
		t.Fatalf("the receipt does not state %s", name)
	}
	return *v
}

// sizingCapture is a capture adapter whose declared sizing can change between
// readings: the readings after the first report later.
type sizingCapture struct {
	*hmc326BudgetCapture
	windows, outputs         []int
	windowReads, outputReads int
}

func (a *sizingCapture) MaxContextTokens() int {
	n := a.windows[min(a.windowReads, len(a.windows)-1)]
	a.windowReads++
	return n
}

func (a *sizingCapture) MaxOutputTokens() int {
	n := a.outputs[min(a.outputReads, len(a.outputs)-1)]
	a.outputReads++
	return n
}

// firstFinalizerRequest runs the HMC320 trace finalizer once against the
// adapter and returns what its request observer saw.
func firstFinalizerRequest(t *testing.T, adapter llm.Adapter, settings types.AgentSettings, dispatch context.Context) ([]FinalizerRequest, error) {
	t.Helper()
	ctx, path := hmc320BusinessFinalizer(t)
	hmc320BusinessQuery(t, ctx, path, map[string]any{"pid": 700})
	if dispatch != nil {
		ctx.Ctx = dispatch
	}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	settings.FinalizerRequestBytePolicy = types.FinalizerRequestByteEnforce
	var seen []FinalizerRequest
	finalizer := NewFinalizerAgent(&Dependencies{LLM: adapter, Tools: registry, MaxIterations: 1, AgentSettings: settings,
		FinalizerRequestObserver: func(request FinalizerRequest) { seen = append(seen, request) }})
	_, err := finalizer.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
	return seen, err
}

func newSizingCapture(windows, outputs []int) *sizingCapture {
	return &sizingCapture{hmc326BudgetCapture: &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("captured first request")}},
		windows: windows, outputs: outputs}
}

func TestFinalizerExplicitFrameFirstRequestReceiptIncludesEvidenceAndLanguageTail(t *testing.T) {
	ctx, _ := hmc320BusinessFinalizer(t)
	ctx.Language = "zh"
	ctx.Objective = "分析目标帧的根因"
	capture := newSizingCapture([]int{2000000}, []int{8192})
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	var observed FinalizerRequest
	finalizer := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
		AgentSettings:            types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
		FinalizerRequestObserver: func(request FinalizerRequest) { observed = request }})
	cards := []llm.Message{{Role: "system", Content: "Use the supplied frame evidence."}, {Role: "user", Content: "Frame 42 waited 6 ms."}}
	_, err := finalizer.(*BaseAgent).execute(ctx, traceTeachingSkill(t, "answer-document-skill"), func() ([]llm.Message, []llm.ToolSchema, error) {
		return cards, []llm.ToolSchema{{Name: "emit_answer_document", Parameters: json.RawMessage(`{"type":"object"}`)}}, nil
	})
	if !errors.Is(err, capture.stop) || capture.calls != 1 || len(capture.messages) <= len(cards) {
		t.Fatalf("expected one captured request with its language tail: calls=%d messages=%d err=%v", capture.calls, len(capture.messages), err)
	}
	receipt := decodeFirstRequestReceipt(t, observed.Receipt)
	sent := llm.EstimateRequestBytes(capture.messages, capture.tools)
	if receipt.StaticBytes != llm.EstimateMessagesBytes(cards) || receipt.TailBytes != llm.EstimateMessagesBytes(capture.messages[len(cards):]) ||
		intField(t, "planned_request_bytes", receipt.PlannedRequestBytes) != sent || intField(t, "guard_request_bytes", receipt.GuardRequestBytes) != sent {
		t.Fatalf("planned frame evidence and tails must account for all %d sent bytes: %s", sent, observed.Receipt)
	}
}

// I1, I2 and the sizing: the guard measures the request the plan planned,
// with the schema the plan charged, and the receipt is written once.
func TestFinalizerFirstRequestReceiptClosesAtTheGuardOnThePlannedRequest(t *testing.T) {
	for _, tc := range []struct {
		name           string
		output         int
		wantAllocation int
	}{
		{"output cap undeclared", 0, 2000000*types.BytesPerToken - 2000000*types.BytesPerToken/8},
		{"output cap declared", 8192, 2000000*types.BytesPerToken - 2000000*types.BytesPerToken/8 - 8192*types.BytesPerToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := withTempDebugLogger(t)
			capture := newSizingCapture([]int{2000000}, []int{tc.output})
			seen, err := firstFinalizerRequest(t, capture, types.AgentSettings{}, nil)
			if capture.calls != 1 || !errors.Is(err, capture.stop) || len(seen) != 1 || seen[0].Refused {
				t.Fatalf("the first request was not sent once: calls=%d err=%v observed=%d", capture.calls, err, len(seen))
			}
			request := seen[0]
			receipt := decodeFirstRequestReceipt(t, request.Receipt)
			if intField(t, "window_tokens", receipt.WindowTokens) != 2000000 || intField(t, "output_tokens", receipt.OutputTokens) != tc.output ||
				receipt.OutputKnown != (tc.output > 0) || intField(t, "bytes_per_token", receipt.BytesPerToken) != types.BytesPerToken {
				t.Fatalf("the receipt does not state the adapter's sizing: %s", request.Receipt)
			}
			if receipt.AllocationBytes != tc.wantAllocation || request.AllocationBytes != tc.wantAllocation ||
				receipt.WindowDerivedBytes != intField(t, "window_tokens", receipt.WindowTokens)*intField(t, "bytes_per_token", receipt.BytesPerToken) {
				t.Fatalf("allocation %d (observed %d) is not the arithmetic of the stated sizing, want %d", receipt.AllocationBytes, request.AllocationBytes, tc.wantAllocation)
			}
			sent := llm.EstimateRequestBytes(capture.messages, capture.tools)
			planned, guard, post := intField(t, "planned_request_bytes", receipt.PlannedRequestBytes), intField(t, "guard_request_bytes", receipt.GuardRequestBytes), intField(t, "post_plan_bytes", receipt.PostPlanBytes)
			if planned != guard || guard != sent || request.ContentBytes != sent || post != 0 {
				t.Fatalf("I1: planned %d, guard %d, post-plan %d, observed %d, sent %d bytes", planned, guard, post, request.ContentBytes, sent)
			}
			if planned != receipt.StaticBytes+receipt.SchemaBytes+receipt.TailBytes+len("user")+receipt.PublishedBytes {
				t.Fatalf("planned %d is not static %d + schema %d + tails %d + the dynamic message %d", planned, receipt.StaticBytes, receipt.SchemaBytes, receipt.TailBytes, receipt.PublishedBytes)
			}
			if schema := llm.EstimateToolSchemasBytes(capture.tools); receipt.SchemaBytes != schema || intField(t, "planned_schema_bytes", receipt.PlannedSchemaBytes) != schema ||
				intField(t, "guard_schema_bytes", receipt.GuardSchemaBytes) != schema {
				t.Fatalf("I2: charged schema %d, planned schema %v, guard schema %v, sent schema %d", receipt.SchemaBytes, receipt.PlannedSchemaBytes, receipt.GuardSchemaBytes, schema)
			}
			assertReceiptLines(t, logs(), request.Receipt)
		})
	}
}

// I9: the allocation is computed once per dispatch, from one reading of the
// adapter, and the guard enforces that allocation even when a later reading
// would give another.
func TestFinalizerFirstRequestGuardEnforcesTheAllocationOfThePlansOneSizingReading(t *testing.T) {
	logs := withTempDebugLogger(t)
	// The second and later readings report a window in which the request
	// would be refused at once.
	capture := newSizingCapture([]int{2000000, 20000}, []int{0, 0})
	seen, err := firstFinalizerRequest(t, capture, types.AgentSettings{}, nil)
	if capture.calls != 1 || !errors.Is(err, capture.stop) || len(seen) != 1 || seen[0].Refused {
		t.Fatalf("the guard must admit the request against the plan's allocation: calls=%d err=%v observed=%d", capture.calls, err, len(seen))
	}
	receipt := decodeFirstRequestReceipt(t, seen[0].Receipt)
	want := 2000000*types.BytesPerToken - 2000000*types.BytesPerToken/8
	if receipt.AllocationBytes != want || seen[0].AllocationBytes != want || intField(t, "window_tokens", receipt.WindowTokens) != 2000000 {
		t.Fatalf("the plan's one reading gives %d; receipt %d, guard %d, window %v", want, receipt.AllocationBytes, seen[0].AllocationBytes, receipt.WindowTokens)
	}
	assertReceiptLines(t, logs(), seen[0].Receipt)
}

// A refused first request closes the receipt too. A pressure message the
// loop appends after planning is the receipt's post-plan bytes, exactly.
func TestFinalizerRefusedFirstRequestReceiptCountsWhatWasAppendedAfterThePlan(t *testing.T) {
	logs := withTempDebugLogger(t)
	// About a quarter of the request in window tokens: over the allocation
	// and over the hard pressure ratio.
	probe := newSizingCapture([]int{2000000}, []int{0})
	seen, _ := firstFinalizerRequest(t, probe, types.AgentSettings{}, nil)
	if len(seen) != 1 {
		t.Fatalf("probe observed %d requests", len(seen))
	}
	window := seen[0].ContentBytes / 4 / types.BytesPerToken * types.BytesPerToken
	_ = logs()
	logs = withTempDebugLogger(t)
	capture := newSizingCapture([]int{window}, []int{0})
	seen, err := firstFinalizerRequest(t, capture, types.AgentSettings{ContextPressureHardRatio: .9}, nil)
	var refused *AnswerContextByteBudgetError
	if capture.calls != 0 || !errors.As(err, &refused) || len(seen) != 1 || !seen[0].Refused {
		t.Fatalf("the first request must be refused before the model: calls=%d err=%v observed=%d", capture.calls, err, len(seen))
	}
	request := seen[0]
	directive := request.Messages[len(request.Messages)-1]
	if directive.Role != "user" || !strings.Contains(directive.Content, "hard threshold") {
		t.Fatalf("fixture no longer appends the pressure message after planning: %q", directive.Content)
	}
	receipt := decodeFirstRequestReceipt(t, request.Receipt)
	planned, guard, post := intField(t, "planned_request_bytes", receipt.PlannedRequestBytes), intField(t, "guard_request_bytes", receipt.GuardRequestBytes), intField(t, "post_plan_bytes", receipt.PostPlanBytes)
	if guard != request.ContentBytes || guard != refused.ActualBytes || post != len(directive.Role)+len(directive.Content) || planned+post != guard {
		t.Fatalf("planned %d + post-plan %d must be the guard's %d (refusal %d) with the appended message %d bytes", planned, post, guard, refused.ActualBytes, len(directive.Role)+len(directive.Content))
	}
	assertReceiptLines(t, logs(), request.Receipt)
}

// A dispatch cancelled while it builds its dynamic context has no first
// request at its guard and still writes its receipt once, naming what it did
// not build and stating no guard figure.
func TestFinalizerCancelledDispatchWritesItsReceiptWithoutGuardFigures(t *testing.T) {
	logs := withTempDebugLogger(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	capture := newSizingCapture([]int{2000000}, []int{0})
	seen, err := firstFinalizerRequest(t, capture, types.AgentSettings{}, cancelled)
	if !errors.Is(err, context.Canceled) || capture.calls != 0 || len(seen) != 0 {
		t.Fatalf("a cancelled dispatch sends and measures nothing: err=%v calls=%d observed=%d", err, capture.calls, len(seen))
	}
	text := logs()
	logged := loggedFirstRequestReceipts(text)
	if len(logged) != 1 || len(loggedClosedReceipts(text)) != 0 {
		t.Fatalf("a cancelled dispatch writes its plan receipt once and closes none, got %d and %d", len(logged), len(loggedClosedReceipts(text)))
	}
	receipt := decodeFirstRequestReceipt(t, []byte(logged[0]))
	if len(receipt.NotExecuted) == 0 || receipt.GuardRequestBytes != nil || receipt.GuardSchemaBytes != nil || receipt.PostPlanBytes != nil {
		t.Fatalf("the receipt names the units not built and no guard figure: %s", logged[0])
	}
	if intField(t, "planned_request_bytes", receipt.PlannedRequestBytes) <= 0 || intField(t, "window_tokens", receipt.WindowTokens) != 2000000 {
		t.Fatalf("the receipt still states the plan and its sizing: %s", logged[0])
	}
}

// The receipt is the first request's: a repair request of the same dispatch
// is measured by the same guard and leaves the closed receipt as it was.
func TestFinalizerRepairRequestLeavesTheFirstRequestReceiptClosed(t *testing.T) {
	logs := withTempDebugLogger(t)
	stop := errors.New("dispatch stopped by the fixture")
	ctx := hmc376CallChainContext(t)
	adapter := &hmc376Adapter{window: 1_000_000}
	adapter.script = func(n int) (llm.Response, error) {
		if n == 1 {
			ctx.Mutable.SetLastRejectedAnswerDocumentV2(hmc376Draft())
			return llm.Response{ToolCalls: []llm.ToolCall{{ID: "full-1", Name: hmc376Full, Params: json.RawMessage(`{"blocks":[]}`)}}}, nil
		}
		return llm.Response{}, stop
	}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	var seen []FinalizerRequest
	base := NewFinalizerAgent(&Dependencies{LLM: adapter, Tools: registry, MaxIterations: 4,
		AgentSettings:            types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
		FinalizerRequestObserver: func(request FinalizerRequest) { seen = append(seen, request) }})
	if _, err := base.Execute(ctx, traceTeachingSkill(t, "answer-document-skill")); !errors.Is(err, stop) {
		t.Fatalf("dispatch: %v", err)
	}
	if len(seen) != 2 || len(adapter.messages) != 2 || adapter.size(0) == adapter.size(1) {
		t.Fatalf("fixture: %d observed, %d sent requests", len(seen), len(adapter.messages))
	}
	first, repair := decodeFirstRequestReceipt(t, seen[0].Receipt), decodeFirstRequestReceipt(t, seen[1].Receipt)
	if intField(t, "guard_request_bytes", first.GuardRequestBytes) != adapter.size(0) || intField(t, "guard_request_bytes", repair.GuardRequestBytes) != adapter.size(0) ||
		intField(t, "post_plan_bytes", repair.PostPlanBytes) != 0 {
		t.Fatalf("both observations carry the first request's guard figures (%d bytes; repair request %d): %s / %s", adapter.size(0), adapter.size(1), seen[0].Receipt, seen[1].Receipt)
	}
	assertReceiptLines(t, logs(), seen[0].Receipt)
}

// The receipt's wire body is the body the product's chat adapter sends for
// the first request, sized by that adapter's own marshal; a refused request
// is marshalled by no one and states none.
func TestFinalizerFirstRequestReceiptStatesTheWireBodyTheAdapterSends(t *testing.T) {
	for _, tc := range []struct {
		name    string
		window  int
		refused bool
	}{{"sent", 2000000, false}, {"refused", 20000, true}} {
		t.Run(tc.name, func(t *testing.T) {
			var bodies [][]byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				bodies = append(bodies, body)
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"the test sizes the request only"}}`)
			}))
			defer server.Close()
			adapter, err := llm.NewOpenAIAdapterWithError("key", "model-x", server.URL, llm.AdapterOptions{ContextWindow: tc.window, RequestTimeout: time.Minute, RetryMaxAttempts: 1})
			if err != nil {
				t.Fatal(err)
			}
			seen, _ := firstFinalizerRequest(t, adapter, types.AgentSettings{}, nil)
			if len(seen) != 1 || seen[0].Refused != tc.refused || len(bodies) != map[bool]int{false: 1, true: 0}[tc.refused] {
				t.Fatalf("fixture: observed %d, refused %v, bodies sent %d", len(seen), len(seen) == 1 && seen[0].Refused, len(bodies))
			}
			var receipt struct {
				Wire *int `json:"wire_body_bytes"`
			}
			if err := json.Unmarshal(seen[0].Receipt, &receipt); err != nil {
				t.Fatal(err)
			}
			if tc.refused {
				if receipt.Wire != nil {
					t.Fatalf("a refused request states no wire body: %s", seen[0].Receipt)
				}
				return
			}
			if receipt.Wire == nil || *receipt.Wire != len(bodies[0]) {
				t.Fatalf("receipt wire body %v, the adapter sent %d bytes", receipt.Wire, len(bodies[0]))
			}
		})
	}
}
