package agent

import (
	"reflect"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// §391 increment 1 integration fix-up pins.

// t12LedgerInput is the observation ledger input the agent context reads now
// (after any dispatch-buffer reset), the input a test hands the gate
// instrument when it checks a request it built itself.
func t12LedgerInput(ctx *types.AgentContext) types.ObservationLedgerInput {
	return types.ObservationLedgerInputFromAgentContext(ctx, types.ObservationPromptRecordLimit)
}

func i1Contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// FACES-2 / BYTES-1 / CR-2 (R-391-3 ②(a)): the gate instrument's per-call
// column reads the set the request was built from. A capacity-truncated
// trace_query result that reaches the request only through the dispatch
// buffer (Turn A kept the untruncated call; the truncated one is still in the
// buffer when the messages are built, and the dispatch resets the buffer
// before its schema and observer run — the F-P1 divergence registered for
// increment 3) is presented with its call fact on its query line, and the
// observed column lists it as stamped and line-stated. The same check over
// the input read after the reset does not see that call: that is the shape
// the observer must not read.
func TestI1ObservedCallCapacityColumnReadsTheSetTheRequestWasBuiltFrom(t *testing.T) {
	ctx, results := hmc302MeasurementContextFromParams(t, hmc302Trace(t), t12TruncatedRankQueries)
	var truncated string
	for _, r := range results[1].Observations {
		if r.TraceQueryCallCapacityStamped() {
			truncated = "trace_query:" + t12PublicationScope(r.ID)
			break
		}
	}
	for _, r := range results[0].Observations {
		if r.TraceQueryCallCapacityStamped() {
			t.Fatal("fixture: the first call must not be capacity-truncated")
		}
	}
	if truncated == "" {
		t.Fatal("fixture: the rank call must be capacity-truncated")
	}
	// The production order: the explorer's dispatch appends both results to
	// its buffer; Turn A's bound then keeps the first one, which withdraws
	// the dropped result's native copy; the buffer still holds it when the
	// finalizer builds its first request.
	ctx.Mutable.ResetDispatchToolResults()
	ctx.Mutable.AppendDispatchToolResult(results[0])
	ctx.Mutable.AppendDispatchToolResult(results[1])
	kept := results[:1]
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: kept, HandoffCarriers: types.ToolHandoffCarriersFromTurnAInputs(kept, nil, nil)})
	ctx = ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize)
	if before := answerRequestCallCapacityStamps(t12LedgerInput(ctx), nil); !i1Contains(before.Stamped, truncated) {
		t.Fatalf("fixture: before the dispatch the input must hold the buffered truncated call: %+v", before)
	}

	seen, _, err := observedFinalizerRequestOn(t, ctx, nil, 2000000, nil)
	if err == nil || len(seen) != 1 {
		t.Fatalf("expected one observed first request: %d (%v)", len(seen), err)
	}
	var messages strings.Builder
	for _, m := range seen[0].Messages {
		messages.WriteString(m.Content)
		messages.WriteByte('\n')
	}
	stated := false
	for _, line := range strings.Split(messages.String(), "\n") {
		if strings.HasPrefix(line, "- query_record=`"+truncated+"`") {
			stated = strings.HasSuffix(line, "; "+types.TraceQueryCallCapacityStampNote)
		}
	}
	if !stated {
		t.Fatal("fixture: the request must present the buffered truncated call with its call fact on its query line")
	}
	check := seen[0].CallCapacityStamps
	if !i1Contains(check.Stamped, truncated) || !i1Contains(check.LineStated, truncated) || len(check.NamedNotVisible) != 0 {
		t.Fatalf("the observed per-call column misses a call the request presents: %+v", check)
	}
	after := answerRequestCallCapacityStamps(t12LedgerInput(ctx), seen[0].Messages)
	if i1Contains(after.Stamped, truncated) {
		t.Fatalf("fixture: the input read after the dispatch must no longer hold the buffered call (the reset this pin guards against): %+v", after)
	}
	// The measurement-table side reads the same set: the buffered call's
	// tables are among the table ids the check knows. A table of the
	// buffered call that the request names while the schema, built after the
	// reset, does not offer it is the F-P1 divergence itself (registered for
	// increment 3); the check now reports it instead of not seeing it. No
	// table of the kept call is shown without being offered, and no
	// repeated publication's own id is named.
	bufferedScope := strings.TrimPrefix(truncated, "trace_query:")
	tables := seen[0].MeasurementTables
	buffered := 0
	for _, id := range tables.TableIDs {
		if t12PublicationScope(id) == bufferedScope {
			buffered++
		}
	}
	if buffered == 0 {
		t.Fatalf("the observed measurement-table check does not know the buffered call's tables: %+v", tables.TableIDs)
	}
	for _, id := range tables.ShownNotOffered {
		if t12PublicationScope(id) != bufferedScope {
			t.Errorf("a table of a kept call is shown without being offered: %s", id)
		}
	}
	if len(tables.NamedTwins) != 0 {
		t.Errorf("the request names repeated publications: %v", tables.NamedTwins)
	}
}

// CR-3 (mutant a09): the business count wording says that repeats were left
// out only when a business account repeat was left out. A listing that left
// out only other repeated publications (here the scheduler tables a second
// query of the same window republishes) keeps today's wording.
func TestI1BusinessCountWordingIgnoresNonBusinessRepeats(t *testing.T) {
	const today, repeats = "这是保留各查询身份的记录数", "另一查询对同一窗口测量的重复发布不另计"
	ctx, path := hmc323BusinessBudgetContext(t)
	window := map[string]any{"pid": 700, "time_start": 5.0, "time_end": 5.111487}
	hmc320BusinessQuery(t, ctx, path, window)
	again := map[string]any{"max_depth": 3}
	for k, v := range window {
		again[k] = v
	}
	hmc320BusinessQuery(t, ctx, path, again)
	twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	full := answerDocObservationLedger(ctx)
	var kept []types.ObservationRecord
	business, other := 0, 0
	for _, r := range full.Records {
		_, twin := twins[r.ID]
		_, isBusiness := tool.DecodeTraceBusinessTreeFact(r)
		switch {
		case twin && !isBusiness:
			other++
			continue
		case twin:
			business++
		}
		kept = append(kept, r)
	}
	if other == 0 || business == 0 {
		t.Fatalf("fixture: the second query must repeat business accounts (%d) and other window tables (%d)", business, other)
	}
	ledger := full
	ledger.Records = kept
	plan := planAnswerDocBusinessTreeFacts(ctx, ledger)
	if text := renderAnswerDocBusinessAccountPlan(plan); len(plan.accounts) == 0 || plan.repeatsOmitted || !strings.Contains(text, today) || strings.Contains(text, repeats) {
		t.Fatalf("only non-business repeats left out: today's wording expected (accounts %d, repeatsOmitted %t):\n%s", len(plan.accounts), plan.repeatsOmitted, text)
	}
}

// CR-7 (T3 registration): until one ledger input serves both sides, the
// tool-side contract (answer validation, display, repair, schema offer)
// decides the same twins as the request for the same dispatch whenever Turn
// A carries the tool results — also with a result that stands only in the
// dispatch buffer, which both sides merge after Turn A's.
func TestI1ToolSideTwinDecisionEqualsTheRequestsWhenTurnACarriesTheResults(t *testing.T) {
	ctx, results := hmc302MeasurementContextFromParams(t, hmc302Trace(t), t12TruncatedThreeQueries)
	check := func(name string, ctx *types.AgentContext) {
		t.Helper()
		agent := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
		bus := types.BuildAnswerSemanticViewForBusContext(types.ToolBusContext(ctx, types.AgentFinalizer)).RuntimeMeasurementContract.TraceWindowTableRecordTwins()
		if len(agent) == 0 {
			t.Fatalf("%s: fixture has no repeated publication", name)
		}
		if !reflect.DeepEqual(agent, bus) {
			t.Fatalf("%s: tool-side decision (%d twins) differs from the request's (%d twins)", name, len(bus), len(agent))
		}
	}
	check("turn A", ctx)
	kept := results[:2]
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: kept, HandoffCarriers: types.ToolHandoffCarriersFromTurnAInputs(kept, nil, nil)})
	ctx.Mutable.ResetDispatchToolResults()
	ctx.Mutable.AppendDispatchToolResult(results[2])
	ctx = ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize)
	check("turn A and a buffered result", ctx)
}

// CR-8(a): every surface that shows rows of a capacity-truncated call either
// states the call fact (the request identity's query line) or keeps a record
// of that call that carries the stamp. The surfaces built from the finalizer
// throat without the identity (the user-facing fallback evidence panel among
// them) rely on the once-per-call rule: here every stamped record of the
// truncated call repeats an earlier call's window table, and the throat and
// the fallback panel's source still keep that call's first stamped record.
func TestI1ThroatKeepsAStampedRecordOfEveryTruncatedCall(t *testing.T) {
	ctx, results := hmc302MeasurementContextFromParams(t, hmc302Trace(t), t12TruncatedThreeQueries)
	twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	// Keep only the truncated call's records that repeat an earlier call's
	// window table: every stamped record the call keeps is then a twin.
	var onlyTwins []types.ObservationRecord
	for _, r := range results[2].Observations {
		if _, twin := twins[r.ID]; twin {
			onlyTwins = append(onlyTwins, r)
		}
	}
	if len(onlyTwins) == 0 {
		t.Fatal("fixture: the truncated call must repeat window tables")
	}
	results = append([]types.ToolResult(nil), results...)
	results[2].Observations = onlyTwins
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results, HandoffCarriers: types.ToolHandoffCarriersFromTurnAInputs(results, nil, nil)})
	ctx = ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize)
	full := answerDocObservationLedger(ctx).Records
	stampedCalls := map[string]bool{}
	for _, r := range full {
		if r.TraceQueryCallCapacityStamped() {
			stampedCalls[t12PublicationScope(r.ID)] = true
		}
	}
	if len(stampedCalls) == 0 {
		t.Fatal("fixture: no capacity-truncated call in the ledger")
	}
	throat, _ := answerDocFinalizerObservationRecords(ctx, full)
	if len(throat) == len(full) {
		t.Fatal("fixture: the throat must leave repeated publications out")
	}
	keptStamped := map[string]bool{}
	for _, r := range throat {
		if r.TraceQueryCallCapacityStamped() {
			keptStamped[t12PublicationScope(r.ID)] = true
		}
	}
	for call := range stampedCalls {
		if !keptStamped[call] {
			t.Errorf("the throat leaves out every stamped record of truncated call %s", call)
		}
	}
	stampedIDs := map[string]bool{}
	for _, r := range throat {
		if r.TraceQueryCallCapacityStamped() {
			stampedIDs[r.ID] = true
		}
	}
	shown := map[string]bool{}
	for _, record := range answerDocObservationPromptRecords(ctx, full, len(full)) {
		if stampedIDs[record.ID] {
			shown[t12PublicationScope(record.ID)] = true
		}
	}
	for call := range stampedCalls {
		if !shown[call] {
			t.Errorf("the fallback panel's source shows no stamped record of truncated call %s", call)
		}
	}
}
