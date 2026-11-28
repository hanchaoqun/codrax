package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC §378 RE-B1 (P), R-378-7 §3 and design 1.9(ii): with the event preview
// published, a native event table's selector row ids are listed only for the
// rows the preview shows. The preview shows at most 32 display objects, spread
// round-robin over its queries, so a table of 40 rows lists 16 of them when two
// queries share the preview. The answer schema offers, per table, exactly the
// selector ids the preview lists for that table's observation_id: a row id no
// message shows is not offered, and a table whose rows the preview lists none
// of takes the closed empty form.

// eventRowsPartlyListedState is a finalizer state with one event_search query
// per window over a capture of 400 marker events one millisecond apart, each
// query returning at most limit rows.
func eventRowsPartlyListedState(t *testing.T, limit int, windows ...[2]float64) *types.AgentContext {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "listed-rows.trace")
	var lines strings.Builder
	for i := 0; i < 400; i++ {
		pid := strconv.Itoa(11 + i%7)
		lines.WriteString("main-" + pid + " (" + pid + ") [000] .... " + strconv.FormatFloat(1.0+0.001*float64(i), 'f', 6, 64) +
			": tracing_mark_write: B|" + pid + "|jank_event_sync: start_ts=" + strconv.Itoa(900000000+i*1000000) + ", end_ts=" + strconv.Itoa(950000000+i*1000000) +
			", jank_frames=" + strconv.Itoa(i%9+1) + ", appid=" + pid + "\n")
	}
	if err := os.WriteFile(path, []byte(lines.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	var results []types.ToolResult
	for _, window := range windows {
		wire, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search",
			"time_start": strconv.FormatFloat(window[0], 'f', 6, 64), "time_end": strconv.FormatFloat(window[1], 'f', 6, 64), "limit": limit})
		result, err := (&tool.TraceQuery{}).Execute(&types.BusContext{RepoRoot: dir, WorkDir: dir}, wire)
		if err != nil || !result.Success {
			t.Fatalf("public event_search failed: %v / %s", err, result.Summary)
		}
		results = append(results, result)
	}
	ctx := traceEventInventoryPublicContext(results)
	ctx.Stage, ctx.AgentName = types.StageFinalize, types.AgentFinalizer
	start, end := 1.0, 1.5
	ctx.AnalysisIR.RequestModel.Intent = types.IntentReturnValue
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet,
		FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOccurrenceTime}}
	ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow,
		TimeStart: &start, TimeEnd: &end, SourceQuote: "[1,1.5) seconds"}
	return ctx.ShallowClone()
}

// previewListedSelectorRows reads, per observation_id, the selector row ids
// the published preview's query objects list.
func previewListedSelectorRows(t *testing.T, dynamic string) map[string][]string {
	t.Helper()
	listed := map[string][]string{}
	for _, line := range strings.Split(dynamic, "\n") {
		raw, ok := strings.CutPrefix(line, "- ")
		if !ok || !strings.HasPrefix(raw, "{") {
			continue
		}
		var object struct {
			ObservationID string `json:"observation_id"`
			Inventory     *struct {
				SelectorRowIDs []string `json:"selector_row_ids"`
			} `json:"inventory"`
		}
		if json.Unmarshal([]byte(raw), &object) != nil || object.Inventory == nil || object.ObservationID == "" {
			continue
		}
		listed[object.ObservationID] = append(listed[object.ObservationID], object.Inventory.SelectorRowIDs...)
	}
	return listed
}

// schemaOfferedEventRows reads, per observation_id branch of a tool schema,
// the row ids its event_selection offers (nil for the closed empty form),
// following references into the schema's $defs.
func schemaOfferedEventRows(t *testing.T, parameters json.RawMessage) map[string][]string {
	t.Helper()
	var root map[string]any
	if err := json.Unmarshal(parameters, &root); err != nil {
		t.Fatal(err)
	}
	definitions, _ := root["$defs"].(map[string]any)
	resolve := func(node any) map[string]any {
		for {
			object, _ := node.(map[string]any)
			ref, _ := object["$ref"].(string)
			if !strings.HasPrefix(ref, "#/$defs/") {
				return object
			}
			node = definitions[strings.TrimPrefix(ref, "#/$defs/")]
		}
	}
	offered := map[string][]string{}
	var walk func(node any)
	walk = func(node any) {
		switch v := node.(type) {
		case map[string]any:
			if table := answerRequestBranchTable(v); table != "" {
				then := resolve(v["then"])
				properties := resolve(then["properties"])
				selection := resolve(properties["event_selection"])
				rows := resolve(resolve(selection["properties"])["row_ids"])
				var ids []string
				if items := resolve(rows["items"]); items != nil {
					for _, id := range items["enum"].([]any) {
						ids = append(ids, id.(string))
					}
				}
				offered[table] = ids
			}
			for key, child := range v {
				if key != "$defs" {
					walk(child)
				}
			}
			if ref, _ := v["$ref"].(string); strings.HasPrefix(ref, "#/$defs/") {
				walk(definitions[strings.TrimPrefix(ref, "#/$defs/")])
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(root)
	return offered
}

func TestFinalizerSchemaOffersEachEventTableOnlyTheRowIDsThePublishedPreviewLists(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	ctx := eventRowsPartlyListedState(t, 40, [2]float64{1.0, 1.05}, [2]float64{1.1, 1.13})
	run := dispatchFinalizer(t, ctx, sk, dynamicContextRoomyWindow, nil)
	if run.sent != 1 || !errors.Is(run.err, errDynamicContextRequestCaptured) {
		t.Fatalf("fixture: the request was not captured: sent=%d err=%v", run.sent, run.err)
	}
	if plan := run.eval.promptBudget.NativeLedgerPlan; plan == nil || !plan.InventoryPublished {
		t.Fatalf("fixture: the preview must be published: %+v", plan)
	}
	listed := previewListedSelectorRows(t, run.dynamic)
	if len(listed) != 2 {
		t.Fatalf("fixture: the preview lists selector ids for %d queries, want 2: %v", len(listed), listed)
	}
	checked, partial := 0, 0
	for _, schema := range run.tools {
		offered := schemaOfferedEventRows(t, schema.Parameters)
		for table, ids := range listed {
			want := ids
			if len(want) == 0 {
				want = nil
			}
			got, found := offered[table]
			if !found {
				t.Fatalf("%s: no event_selection branch for %s", schema.Name, table)
			}
			// The schema keeps the table's row order; the preview lists
			// its rows in the same order.
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: table %s offers row ids %v, the preview lists %v", schema.Name, table, got, want)
			}
			checked++
		}
	}
	for _, ids := range listed {
		if len(ids) < 40 {
			partial++
		}
	}
	if checked == 0 || partial == 0 {
		t.Fatalf("fixture: no table whose rows the preview lists only in part (checked %d, partial %d)", checked, partial)
	}
	assertRequestClosed(t, "preview published, rows listed in part", run)
}

// The rows a rendered preview lists belong to the receipt it was rendered
// into: a clone of the receipt keeps them, and rows listed into the clone do
// not reach the receipt it was cloned from.
func TestNativePresentationReceiptCloneKeepsItsOwnListedEventRows(t *testing.T) {
	receipt := &answerDocNativePresentationReceipt{}
	receipt.listEventSelectorRows("table-A", []string{"event-1"})
	clone := cloneNativePresentationReceipt(receipt)
	clone.listEventSelectorRows("table-A", []string{"event-2"})
	clone.listEventSelectorRows("table-B", []string{"event-1"})
	if got := receipt.eventSelectorRows; !reflect.DeepEqual(got, map[string][]string{"table-A": {"event-1"}}) {
		t.Fatalf("rows listed into a clone reached the receipt it was cloned from: %v", got)
	}
	if got := clone.eventSelectorRows; !reflect.DeepEqual(got, map[string][]string{"table-A": {"event-1", "event-2"}, "table-B": {"event-1"}}) {
		t.Fatalf("the clone does not keep the rows listed before and into it: %v", got)
	}
}
