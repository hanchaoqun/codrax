package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The plan of the first request reads the input its byte guard's request is
// built from. A finalizer dispatch builds its messages while the running
// tool-result buffer still holds what the previous dispatch left in it, and
// its loop builds the first request's tool schemas after the dispatch has
// reset that buffer. A result that only the buffer carries therefore reaches
// the messages and not the schema; the plan measures the schema of the
// request it chose where the loop builds it, so its account is the guard's
// (I1, I2) whatever the previous dispatch left. The request itself is not
// changed by where the plan measures. These tests drive the public finalizer
// entry, NewFinalizerAgent(...).Execute, and read the request its adapter
// receives and the receipt its request observer is handed.

// planInputLeftover is a trace_query result the previous dispatch left in
// the running buffer that no other lane of the answer stage carries: the
// Turn A handoff does not hold it, and native-fact retention never holds a
// repeated call the run memo answered. It is the shape of the scripted w01
// and w05 states, where an explorer result reached the finalizer's
// construction only through that buffer.
func planInputLeftover(t *testing.T, ctx *types.AgentContext, path string) types.ToolResult {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"source": "path", "path": path, "view": "thread_timeline", "pid": 700, "time_start": 5.0, "time_end": 5.012})
	if err != nil {
		t.Fatal(err)
	}
	var reuse types.ToolResult
	for range 2 {
		reuse, err = (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
		if err != nil || !reuse.Success {
			t.Fatalf("public query %s: %v %+v", raw, err, reuse)
		}
	}
	if !reuse.ReusedFromRunMemo || len(reuse.Observations) == 0 {
		t.Fatalf("fixture: the repeated call must be answered by the run memo and publish observations: reused=%v observations=%d", reuse.ReusedFromRunMemo, len(reuse.Observations))
	}
	ctx.Mutable.AppendDispatchToolResult(reuse)
	return reuse
}

// planInputDispatch is one finalizer dispatch of the HMC320 trace state, with
// or without the previous dispatch's leftover in the running buffer.
type planInputDispatch struct {
	ctx      *types.AgentContext
	leftover types.ToolResult
	capture  *sizingCapture
	seen     []FinalizerRequest
	err      error
	log      string
}

// planInputState is the HMC320 trace state for one dispatch, on the capture
// file of base, so dispatches of one test name the same publications.
func planInputState(t *testing.T, base *types.AgentContext) *types.AgentContext {
	t.Helper()
	ctx := &types.AgentContext{RepoRoot: base.RepoRoot, WorkDir: base.WorkDir, Language: base.Language, AgentName: base.AgentName,
		Stage: base.Stage, Mutable: types.NewMutableState(base.Mutable.Objective()), AnalysisIR: base.AnalysisIR}
	ctx.Mutable.SetRequestModel(base.AnalysisIR.RequestModel)
	return ctx
}

func planInputFinalizer(t *testing.T, base *types.AgentContext, path string, leftover bool, dispatch context.Context) planInputDispatch {
	t.Helper()
	logs := withTempDebugLogger(t)
	var run planInputDispatch
	ctx := planInputState(t, base)
	hmc320BusinessQuery(t, ctx, path, map[string]any{"pid": 700})
	if leftover {
		run.leftover = planInputLeftover(t, ctx, path)
	}
	if dispatch != nil {
		ctx.Ctx = dispatch
	}
	run.ctx = ctx
	run.capture = newSizingCapture([]int{2000000}, []int{0})
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	finalizer := NewFinalizerAgent(&Dependencies{LLM: run.capture, Tools: registry, MaxIterations: 1,
		AgentSettings:            types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
		FinalizerRequestObserver: func(request FinalizerRequest) { run.seen = append(run.seen, request) }})
	_, run.err = finalizer.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
	run.log = logs()
	return run
}

// planInputPublication is the publication id one of the leftover's
// observations carries (the part before its row suffix).
func planInputPublication(t *testing.T, result types.ToolResult) string {
	t.Helper()
	for _, observation := range result.Observations {
		if i := strings.Index(observation.ID, "#"); i > 0 && strings.Contains(observation.ID[:i], "publication-") {
			return observation.ID[:i]
		}
	}
	t.Fatal("fixture: the leftover publishes no observation id")
	return ""
}

func planInputMessages(capture *sizingCapture) string {
	var b strings.Builder
	for _, m := range capture.messages {
		b.WriteString(m.Role)
		b.WriteString("\n")
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	return b.String()
}

func planInputSchema(t *testing.T, capture *sizingCapture) string {
	t.Helper()
	raw, err := json.Marshal(capture.tools)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestFinalizerPlanMeasuresTheFirstRequestOnTheInputItsGuardReads(t *testing.T) {
	base, path := hmc320BusinessFinalizer(t)
	clean, stale := planInputFinalizer(t, base, path, false, nil), planInputFinalizer(t, base, path, true, nil)
	for name, run := range map[string]planInputDispatch{"without a leftover": clean, "with a leftover": stale} {
		if run.capture.calls != 1 || !errors.Is(run.err, run.capture.stop) || len(run.seen) != 1 || run.seen[0].Refused {
			t.Fatalf("%s: the first request was not sent once: calls=%d err=%v observed=%d", name, run.capture.calls, run.err, len(run.seen))
		}
	}
	publication := planInputPublication(t, stale.leftover)

	// The request is the one the dispatch builds today: its messages were
	// built while the buffer held the leftover, and the loop built its tool
	// schemas after the reset, so the schema is the one of the dispatch
	// that found nothing left over.
	staleMessages, cleanMessages := planInputMessages(stale.capture), planInputMessages(clean.capture)
	if !strings.Contains(staleMessages, publication) || strings.Contains(cleanMessages, publication) {
		t.Fatalf("fixture: the leftover's publication %s must reach the messages built while the buffer held it, and only there", publication)
	}
	staleSchema, cleanSchema := planInputSchema(t, stale.capture), planInputSchema(t, clean.capture)
	if staleSchema != cleanSchema || strings.Contains(staleSchema, publication) {
		t.Fatalf("the first request's tool schemas are not the ones its loop builds after the reset (%d bytes; %d without the leftover)", len(staleSchema), len(cleanSchema))
	}

	// I1 and I2: the plan's account of that request is the guard's.
	request := stale.seen[0]
	receipt := decodeFirstRequestReceipt(t, request.Receipt)
	sent, sentSchema := llm.EstimateRequestBytes(stale.capture.messages, stale.capture.tools), llm.EstimateToolSchemasBytes(stale.capture.tools)
	planned, guard, post := intField(t, "planned_request_bytes", receipt.PlannedRequestBytes), intField(t, "guard_request_bytes", receipt.GuardRequestBytes), intField(t, "post_plan_bytes", receipt.PostPlanBytes)
	plannedSchema, guardSchema := intField(t, "planned_schema_bytes", receipt.PlannedSchemaBytes), intField(t, "guard_schema_bytes", receipt.GuardSchemaBytes)
	if planned != guard || guard != sent || request.ContentBytes != sent || post != 0 ||
		plannedSchema != guardSchema || guardSchema != sentSchema {
		t.Fatalf("I1: planned %d, guard %d, post-plan %d, observed %d, sent %d bytes; I2: planned schema %d, guard schema %d, sent schema %d bytes",
			planned, guard, post, request.ContentBytes, sent, plannedSchema, guardSchema, sentSchema)
	}
	// The allocation the plan's decisions read is not moved by where the
	// plan measures its request: it was computed while the dynamic context
	// was built, with the schema of the construction's input, which reads
	// the leftover.
	if receipt.SchemaBytes <= sentSchema {
		t.Fatalf("the allocation charged %d schema bytes; the construction's input, which holds the leftover, gives more than the %d the request carries", receipt.SchemaBytes, sentSchema)
	}
	assertReceiptLines(t, stale.log, request.Receipt)
}

// The plan's other figures of the first request are figures of the request
// its guard measures too, not only planned and planned schema: whatever the
// previous dispatch left in the running buffer, the expanded request is the
// request sent plus the savings of the shorter forms it carries, its smallest
// form is the request sent less the savings of the shorter forms it does not
// carry, and the headroom is the allocation less that smallest form. The
// HMC320 state registers no shorter form, so both savings are zero here; the
// roster state holds them where they are not
// (TestFinalizerReceiptStatesTheSmallestFormAndTheFloorItIsHeldTo).
func TestFinalizerPlanDerivesItsSmallestFormAndHeadroomFromTheRequestItsGuardMeasures(t *testing.T) {
	base, path := hmc320BusinessFinalizer(t)
	for _, tc := range []struct {
		name     string
		leftover bool
	}{{"without a leftover", false}, {"with a leftover", true}} {
		run := planInputFinalizer(t, base, path, tc.leftover, nil)
		if run.capture.calls != 1 || !errors.Is(run.err, run.capture.stop) || len(run.seen) != 1 || run.seen[0].Refused {
			t.Fatalf("%s: the first request was not sent once: calls=%d err=%v observed=%d", tc.name, run.capture.calls, run.err, len(run.seen))
		}
		request := run.seen[0]
		var receipt struct {
			Schema     int  `json:"schema_bytes"`
			Allocation int  `json:"request_allocation_bytes"`
			Saved      int  `json:"equivalent_bytes_saved"`
			Expanded   *int `json:"expanded_request_bytes"`
			Minimal    *int `json:"minimal_request_bytes"`
			Headroom   *int `json:"headroom_bytes"`
		}
		if err := json.Unmarshal(request.Receipt, &receipt); err != nil {
			t.Fatalf("%s: receipt %s: %v", tc.name, request.Receipt, err)
		}
		sent, sentSchema := llm.EstimateRequestBytes(run.capture.messages, run.capture.tools), llm.EstimateToolSchemasBytes(run.capture.tools)
		// With the leftover, the schema the allocation charged is not the one
		// the request carries; otherwise the two accounts could not differ.
		if tc.leftover && receipt.Schema <= sentSchema {
			t.Fatalf("fixture: the allocation charged %d schema bytes, the request carries %d; the leftover must give the construction's input more", receipt.Schema, sentSchema)
		}
		unused := 0
		for _, unit := range request.DynamicUnits {
			if unit.Shorter != "" {
				unused += len(unit.Text) - len(unit.Shorter)
			}
		}
		expanded := intField(t, "expanded_request_bytes", receipt.Expanded)
		minimal := intField(t, "minimal_request_bytes", receipt.Minimal)
		headroom := intField(t, "headroom_bytes", receipt.Headroom)
		if expanded != sent+receipt.Saved || minimal != sent-unused || headroom != receipt.Allocation-minimal {
			t.Fatalf("%s: sent %d bytes; expanded %d (want %d), smallest form %d (want %d), headroom %d (want %d)",
				tc.name, sent, expanded, sent+receipt.Saved, minimal, sent-unused, headroom, receipt.Allocation-minimal)
		}
	}
}

// A dispatch withdrawn while it built its dynamic context never reaches its
// loop: it leaves the running buffer as the previous dispatch left it, and
// it still writes its plan's receipt once, with no guard figure.
func TestFinalizerDispatchWithdrawnDuringConstructionLeavesTheRunningBufferAsItFoundIt(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	base, path := hmc320BusinessFinalizer(t)
	run := planInputFinalizer(t, base, path, true, cancelled)
	if !errors.Is(run.err, context.Canceled) || run.capture.calls != 0 || len(run.seen) != 0 {
		t.Fatalf("a withdrawn dispatch sends and measures nothing: err=%v calls=%d observed=%d", run.err, run.capture.calls, len(run.seen))
	}
	buffer := run.ctx.Mutable.DispatchToolResults()
	if len(buffer) != 2 || buffer[1].RawRef != run.leftover.RawRef || !buffer[1].ReusedFromRunMemo {
		t.Fatalf("the withdrawn dispatch changed the running buffer it found: %d results", len(buffer))
	}
	logged := loggedFirstRequestReceipts(run.log)
	if len(logged) != 1 || len(loggedClosedReceipts(run.log)) != 0 {
		t.Fatalf("a withdrawn dispatch writes its plan receipt once and closes none, got %d and %d", len(logged), len(loggedClosedReceipts(run.log)))
	}
	receipt := decodeFirstRequestReceipt(t, []byte(logged[0]))
	if len(receipt.NotExecuted) == 0 || receipt.GuardRequestBytes != nil || intField(t, "planned_request_bytes", receipt.PlannedRequestBytes) <= 0 {
		t.Fatalf("the receipt names the units not built, states the plan and no guard figure: %s", logged[0])
	}
}
