package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A unit the dispatch may leave unpublished is optional, and the only thing
// that leaves it unpublished is the byte decision, never the clock. The one
// optional unit is the native event preview of the ledger. With it not
// published, these tests pin, whatever the clock reads: the producer's own
// not-published form stands where the unit would have been; none of the
// unit's lists, row references or display rows appears anywhere else in the
// request, messages or schema; none of the selector ids it aligns with its
// rows appears in a message; the receipt commits nothing of the unit; and the
// unit that reads the unit's receipt, the narrative, does not count it as
// shown.
//
// And the whole request is closed over its messages and its schema, with the
// preview published and not published: every identity the answer schema
// accepts occurs in a message (AnswerRequestIdentityClosure). The decision to
// leave the preview out is a typed input of the two units that refer into
// it: the answer schema offers the native table's row ids only in the closed
// empty form, and the measurement tables' selector teaching takes its
// not-listed form, which names no section the request does not carry.

const (
	optionalPreviewHeading             = "### Trace Event Search Inventories\n"
	optionalPreviewNotPublishedHeading = "### Native event preview dependency group not published\n"
	optionalPreviewQueryNavigation     = "- original_query_navigation="
)

// optionalPreviewEntries are the identifiers a published preview defines for
// the rest of the request: one reference per listed member, the selector id
// aligned with each reference, and the id of each display row.
type optionalPreviewEntries struct {
	queries        int
	rowRefs        []string
	selectorRowIDs []string
	displayRowIDs  []string
}

// publishedPreviewEntries reads the entries out of a request that publishes
// the preview.
func publishedPreviewEntries(t *testing.T, dynamic string) optionalPreviewEntries {
	t.Helper()
	var entries optionalPreviewEntries
	for _, line := range strings.Split(dynamic, "\n") {
		raw, ok := strings.CutPrefix(line, "- ")
		if !ok || !strings.HasPrefix(raw, "{") {
			continue
		}
		var object struct {
			Inventory *struct {
				RowRefs        []string `json:"row_refs"`
				SelectorRowIDs []string `json:"selector_row_ids"`
			} `json:"inventory"`
			DisplayRows []struct {
				ID string `json:"id"`
			} `json:"display_rows"`
		}
		if err := json.Unmarshal([]byte(raw), &object); err != nil {
			continue
		}
		if object.Inventory != nil {
			entries.queries++
			entries.rowRefs = append(entries.rowRefs, object.Inventory.RowRefs...)
			entries.selectorRowIDs = append(entries.selectorRowIDs, object.Inventory.SelectorRowIDs...)
		}
		for _, row := range object.DisplayRows {
			entries.displayRowIDs = append(entries.displayRowIDs, row.ID)
		}
	}
	return entries
}

// requestTexts returns everything the adapter was handed, as the text of all
// messages and as the compiled tool schemas.
func requestTexts(t *testing.T, run dynamicContextDispatch) (messages, schema string) {
	t.Helper()
	var text strings.Builder
	for _, message := range run.messages {
		text.WriteString(message.Content)
		text.WriteByte('\n')
	}
	compiled, err := json.Marshal(run.tools)
	if err != nil {
		t.Fatal(err)
	}
	return text.String(), string(compiled)
}

// assertLeavesOutOptionalPreview checks one request that reached the adapter
// with the preview not published. entries are those the preview defines when
// the same state publishes it.
func assertLeavesOutOptionalPreview(t *testing.T, name string, entries optionalPreviewEntries, run dynamicContextDispatch) {
	t.Helper()
	messages, schema := requestTexts(t, run)

	// The producer's not-published form stands in for the preview, once, with
	// one navigation receipt per query of the preview.
	if got := strings.Count(messages, optionalPreviewNotPublishedHeading); got != 1 {
		t.Errorf("%s: the not-published form appears %d times, want once", name, got)
	}
	if strings.Contains(messages, optionalPreviewHeading) {
		t.Errorf("%s: the preview is published beside its not-published form", name)
	}
	if got := strings.Count(messages, optionalPreviewQueryNavigation); got != entries.queries {
		t.Errorf("%s: the not-published form keeps %d query receipts, want %d", name, got, entries.queries)
	}

	// Neither one of the preview's lists nor a single reference or display
	// row out of them is left, in the messages or in the schema.
	for part, text := range map[string]string{"messages": messages, "schema": schema} {
		for _, list := range []string{`"row_refs":[`, `"selector_row_ids":[`, `"display_rows":[`, "row_refs=[", "selector_row_ids="} {
			if strings.Contains(text, list) {
				t.Errorf("%s: the %s keep a list of the unpublished preview: %s", name, part, list)
			}
		}
		for _, id := range append(append([]string(nil), entries.rowRefs...), entries.displayRowIDs...) {
			if strings.Contains(text, `"`+id+`"`) {
				t.Errorf("%s: the %s keep %q, a row of the unpublished preview", name, part, id)
			}
		}
	}
	// The selector ids the preview aligns with its rows are in no message and
	// no schema: the schema offers row_ids only in the closed empty form.
	for _, id := range entries.selectorRowIDs {
		for part, text := range map[string]string{"messages": messages, "schema": schema} {
			if strings.Contains(text, `"`+id+`"`) {
				t.Errorf("%s: the %s keep %q, a selector id only the unpublished preview explains", name, part, id)
			}
		}
	}
	if !strings.Contains(schema, `"row_ids":{"description":"JSON array of published string identifiers (for example []), never an item/items wrapper object.","maxItems":0,"type":"array"}`) {
		t.Errorf("%s: the schema does not offer row_ids in the closed empty form", name)
	}
	// The selector teaching names no section the request does not carry and
	// says how to select without row ids.
	if strings.Contains(messages, "Trace Event Search Inventories") || strings.Contains(messages, answerDocEventSelectorTeaching(true)) ||
		strings.Count(messages, answerDocEventSelectorTeaching(false)) != 1 {
		t.Errorf("%s: the measurement tables keep the selector teaching of a request that lists event rows", name)
	}
	assertRequestClosed(t, name, run)
	// I2 for this alternative: the plan measured the schema of the request it
	// chose, smaller than the one it charged before deciding, and that is the
	// schema the guard measured.
	if budget := run.eval.promptBudget; budget == nil || budget.PlannedSchemaBytes != llm.EstimateToolSchemasBytes(run.tools) || budget.SchemaBytes <= budget.PlannedSchemaBytes {
		t.Errorf("%s: the plan does not state the schema of the request it chose (charged %v, planned %v, sent %d)", name, budget.SchemaBytes, budget.PlannedSchemaBytes, llm.EstimateToolSchemasBytes(run.tools))
	}

	// The receipt records the decision and commits nothing of the preview.
	receipt := run.eval.promptBudget
	if receipt == nil || receipt.NativeLedgerPlan == nil {
		t.Errorf("%s: the dispatch has no receipt of its byte decision", name)
		return
	}
	plan := receipt.NativeLedgerPlan
	if plan.InventoryPublished || plan.PublishedLedgerBytes != plan.WithoutInventoryBytes || plan.WithoutInventoryBytes <= 0 {
		t.Errorf("%s: the receipt does not record the ledger without its preview: %+v", name, *plan)
	}
	if receipt.PreviewOmittedGroups != 1 || receipt.PreviewOmittedBytes <= 0 {
		t.Errorf("%s: the receipt does not account for the unpublished preview: groups=%d bytes=%d", name, receipt.PreviewOmittedGroups, receipt.PreviewOmittedBytes)
	}
	// What the dispatch committed is what the units after the ledger read. A
	// published preview presents the facts the current synthesis restates, so
	// the narrative unit leaves the synthesis out; an unpublished preview
	// presents nothing, and the synthesis stays.
	if got := strings.Count(messages, dynamicContextRuleSynthesis); got != 1 {
		t.Errorf("%s: the current synthesis appears %d times, want once: the narrative counted the unpublished preview as shown", name, got)
	}
	if got := strings.Count(messages, dynamicContextRuleNote); got != 1 {
		t.Errorf("%s: the independent note appears %d times, want once", name, got)
	}
}

// assertRequestClosed holds a request that reached the adapter to its closure
// over messages and schema.
func assertRequestClosed(t *testing.T, name string, run dynamicContextDispatch) {
	t.Helper()
	if unshown := AnswerRequestIdentityClosure(run.messages, run.tools); len(unshown) != 0 {
		t.Errorf("%s: the schema accepts %d identities no message shows: %+v", name, len(unshown), unshown)
	}
}

func TestFinalizerRequestLeavesOutTheRowsOfItsUnpublishedOptionalPreviewWhateverTheClockReads(t *testing.T) {
	ctx := dynamicContextRuleState(t)
	sk := traceTeachingSkill(t, "answer-document-skill")

	// The same state with room for the preview shows what the preview defines
	// and what its publication changes later in the request.
	published := dispatchFinalizer(t, ctx, sk, dynamicContextRoomyWindow, nil)
	if published.sent != 1 || !errors.Is(published.err, errDynamicContextRequestCaptured) {
		t.Fatalf("fixture: the request with room for the preview was not captured: sent=%d err=%v", published.sent, published.err)
	}
	publishedMessages, _ := requestTexts(t, published)
	entries := publishedPreviewEntries(t, published.dynamic)
	if !strings.Contains(publishedMessages, optionalPreviewHeading) || strings.Contains(publishedMessages, optionalPreviewNotPublishedHeading) ||
		entries.queries != 1 || len(entries.rowRefs) == 0 || len(entries.selectorRowIDs) != len(entries.rowRefs) || len(entries.displayRowIDs) == 0 {
		t.Fatalf("fixture: the roomy request must publish one preview with aligned row references and selector ids: %+v", entries)
	}
	if plan := published.eval.promptBudget.NativeLedgerPlan; plan == nil || !plan.InventoryPublished || plan.WithoutInventoryBytes >= plan.WithInventoryBytes {
		t.Fatalf("fixture: the preview must be the larger of the two ledger plans and be published with room: %+v", plan)
	}
	if strings.Contains(publishedMessages, dynamicContextRuleSynthesis) || strings.Count(publishedMessages, dynamicContextRuleNote) != 1 {
		t.Fatal("fixture: a published preview must replace the current synthesis and keep the independent note")
	}
	// With the preview published, the request lists the selector ids, the
	// schema offers exactly them, the teaching points at the preview, and
	// the request is closed as well.
	_, publishedSchema := requestTexts(t, published)
	for _, id := range entries.selectorRowIDs {
		if !strings.Contains(publishedSchema, `"`+id+`"`) {
			t.Errorf("published: the schema does not offer %q, a selector id the preview lists", id)
		}
	}
	if strings.Count(publishedMessages, answerDocEventSelectorTeaching(true)) != 1 || strings.Contains(publishedMessages, answerDocEventSelectorTeaching(false)) {
		t.Error("published: the measurement tables must carry the selector teaching of a request that lists event rows")
	}
	assertRequestClosed(t, "published", published)
	if budget := published.eval.promptBudget; budget.PlannedSchemaBytes != llm.EstimateToolSchemasBytes(published.tools) || budget.SchemaBytes != budget.PlannedSchemaBytes {
		t.Errorf("published: the request that lists its rows carries the schema the plan charged (charged %d, planned %d)", budget.SchemaBytes, budget.PlannedSchemaBytes)
	}

	// The byte decision: the allocation still holds the request, too tightly
	// to prefer the preview.
	window := dynamicContextPressuredWindow(published)
	complete := dispatchFinalizer(t, ctx, sk, window, nil)
	if complete.sent != 1 || !errors.Is(complete.err, errDynamicContextRequestCaptured) {
		t.Fatalf("the request without the preview was not captured: sent=%d err=%v", complete.sent, complete.err)
	}
	assertLeavesOutOptionalPreview(t, "clock never reports any time", entries, complete)
	assertSentComplete(t, "clock never reports any time", complete)

	// None of this depends on how long the host took: with the clock past the
	// threshold from any checkpoint on, the same request is sent, byte for
	// byte, with the same receipt.
	for n := range complete.checkpoints {
		at := complete.checkpoints[n]
		name := fmt.Sprintf("clock passes the threshold at checkpoint %d (%s, second pass %v)", n, at.Unit, at.Deferred)
		run := dispatchFinalizer(t, ctx, sk, window, expiredFrom(n))
		if run.sent != 1 || !errors.Is(run.err, errDynamicContextRequestCaptured) {
			t.Errorf("%s: the request did not reach the adapter: sent=%d err=%v", name, run.sent, run.err)
			continue
		}
		assertLeavesOutOptionalPreview(t, name, entries, run)
		assertSentComplete(t, name, run)
		if !bytes.Equal(run.request, complete.request) {
			t.Errorf("%s: the request changed: %d bytes instead of %d", name, run.requestSize, complete.requestSize)
		}
	}
}

// The decision belongs to one request: every construction starts undecided,
// so a later dispatch of the same state charges the schema of a request that
// has not decided yet, and a decision recorded while the answer surface is
// cached reaches the next schema compiled from it.
func TestFinalizerEventRowDecisionBelongsToTheRequestThatMadeIt(t *testing.T) {
	ctx := dynamicContextRuleState(t)
	sk := traceTeachingSkill(t, "answer-document-skill")
	alone := dispatchFinalizer(t, dynamicContextRuleState(t), sk, dynamicContextRoomyWindow, nil)
	pressured := dispatchFinalizer(t, ctx, sk, dynamicContextPressuredWindow(alone), nil)
	if plan := pressured.eval.promptBudget.NativeLedgerPlan; plan == nil || plan.InventoryPublished {
		t.Fatalf("fixture: the pressured dispatch must leave its preview out: %+v", plan)
	}
	later := dispatchFinalizer(t, ctx, sk, dynamicContextRoomyWindow, nil)
	if later.eval.promptBudget.SchemaBytes != alone.eval.promptBudget.SchemaBytes || !later.eval.promptBudget.NativeLedgerPlan.InventoryPublished {
		t.Fatalf("a later dispatch inherited the earlier request's decision: charged schema %d, alone %d", later.eval.promptBudget.SchemaBytes, alone.eval.promptBudget.SchemaBytes)
	}

	state := dynamicContextRuleState(t)
	if view := types.BuildAnswerSemanticViewForAgentContext(state); !view.RuntimeMeasurementContract.EventRowsListed() {
		t.Fatal("fixture: an undecided request offers its event rows")
	}
	state.Mutable.SetFinalizerEventRowListing(types.FinalizerEventRowsNotListed, nil)
	if view := types.BuildAnswerSemanticViewForAgentContext(state); view.RuntimeMeasurementContract.EventRowsListed() {
		t.Fatal("the answer surface compiled after the decision must not offer the rows")
	}
}
