package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// §391 T2: a table admitted to the roster only because a repeated publication
// left the witness-positional bound takes only the preview rows the tables that
// bound already admitted leave unused; those tables keep exactly the rows they
// would get without the newcomer. With every table admitted by position the
// allocation is today's.
func TestMeasurementPreviewRowsKeepTheShareOfPositionallyAdmittedTables(t *testing.T) {
	table := func(id string, rows int) types.RuntimeMeasurementTable {
		out := types.RuntimeMeasurementTable{ObservationID: id, View: types.RuntimeMeasurementMembers}
		for i := 0; i < rows; i++ {
			out.Rows = append(out.Rows, []string{fmt.Sprint(i)})
		}
		return out
	}
	head := []types.RuntimeMeasurementTable{table("a", 100), table("b", 100)}
	tables := append(append([]types.RuntimeMeasurementTable(nil), head...), table("newcomer", 100))
	keys := []string{"", "", ""}
	alone := runtimeMeasurementHandoffPreviewRows(head)
	got := runtimeMeasurementDistinctPreviewRowsTiered(tables, keys, map[string]bool{"a": true, "b": true})
	if got[0] != alone[0] || got[1] != alone[1] {
		t.Fatalf("positionally admitted tables lost rows: %v vs %v", got, alone)
	}
	if got[0]+got[1]+got[2] > 128 || got[2] != 128-alone[0]-alone[1] {
		t.Fatalf("the newcomer takes exactly the unused rows: %v", got)
	}
	small := []types.RuntimeMeasurementTable{table("a", 3), table("b", 4), table("newcomer", 200)}
	got = runtimeMeasurementDistinctPreviewRowsTiered(small, keys, map[string]bool{"a": true, "b": true})
	if got[0] != 3 || got[1] != 4 || got[2] != 121 {
		t.Fatalf("leftover rows go to the newcomer: %v", got)
	}
	all := map[string]bool{"a": true, "b": true, "newcomer": true}
	if want, got := runtimeMeasurementDistinctPreviewRows(tables, keys), runtimeMeasurementDistinctPreviewRowsTiered(tables, keys, all); fmt.Sprint(want) != fmt.Sprint(got) {
		t.Fatalf("without a newcomer the allocation is today's: %v vs %v", got, want)
	}
}

// §391 T2: the witnessing call's own compaction stamp (typed producer
// provenance) does not make another query's copy of a shown business account
// new information for the slot preference; the same text written as a
// record-level fact, and any other note, still does (TestHMC350… keeps every
// other field).
func TestBusinessAccountNoveltyIgnoresOnlyTheCallCompactionStamp(t *testing.T) {
	ctx, path := hmc323BusinessBudgetContext(t)
	hmc320BusinessQuery(t, ctx, path, map[string]any{"pid": 700, "time_start": 5.0, "time_end": 5.111487})
	a := hmc325FullAccounts(answerDocObservationLedger(ctx))[0]
	a.key = traceEventPublicationRecordKey(a.record)
	want := answerDocBusinessAccountNoveltyKey(a)
	stamped := a
	records := []types.ObservationRecord{a.record}
	records[0].RichNotes = append([]string(nil), a.record.RichNotes...)
	types.StampTraceQueryCallCapacityTruncated(records)
	stamped.record = records[0]
	if !stamped.record.TraceQueryCallCapacityStamped() || answerDocBusinessAccountNoveltyKey(stamped) != want {
		t.Fatal("the call's compaction stamp changed the account's slot preference")
	}
	fact := a
	fact.record.RichNotes = append(append([]string(nil), a.record.RichNotes...), types.TraceNoteKeyCapacityTruncated+"=true")
	if answerDocBusinessAccountNoveltyKey(fact) == want {
		t.Fatal("a record-level capacity fact must still separate accounts")
	}
	other := a
	other.record.RichNotes = append(append([]string(nil), a.record.RichNotes...), "unshown precision/coverage note")
	if answerDocBusinessAccountNoveltyKey(other) == want {
		t.Fatal("another note must still separate accounts")
	}
}

// §391 N9: the business account count wording says that another query's
// verbatim repeat of a window-scoped account was not counted only when the
// records the listing read lack such a repeat; otherwise it is today's.
func TestT12BusinessAccountCountWordingSaysWhenRepeatsAreLeftOut(t *testing.T) {
	const today, repeats = "这是保留各查询身份的记录数", "另一查询对同一窗口测量的逐字重复发布（仅查询定位不同）不另计"
	ctx, path := hmc323BusinessBudgetContext(t)
	window := map[string]any{"pid": 700, "time_start": 5.0, "time_end": 5.111487}
	hmc320BusinessQuery(t, ctx, path, window)
	single := planAnswerDocBusinessTreeFacts(ctx, answerDocObservationLedger(ctx))
	if text := renderAnswerDocBusinessAccountPlan(single); single.repeatsOmitted || !strings.Contains(text, today) || strings.Contains(text, repeats) {
		t.Fatalf("one query: today's wording expected:\n%s", text)
	}
	again := map[string]any{"max_depth": 3}
	for k, v := range window {
		again[k] = v
	}
	hmc320BusinessQuery(t, ctx, path, again)
	twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	full := answerDocObservationLedger(ctx)
	repeated := 0
	for _, r := range full.Records {
		if _, twin := twins[r.ID]; twin {
			if _, ok := tool.DecodeTraceBusinessTreeFact(r); ok {
				repeated++
			}
		}
	}
	if repeated == 0 {
		t.Fatal("fixture: the second query must repeat the first one's business accounts")
	}
	principal := full
	principal.Records = types.ObservationRecordsWithoutTraceWindowTableTwins(full.Records, twins)
	plan := planAnswerDocBusinessTreeFacts(ctx, principal)
	if text := renderAnswerDocBusinessAccountPlan(plan); !plan.repeatsOmitted || !strings.Contains(text, repeats) || strings.Contains(text, today) {
		t.Fatalf("repeats left out of the listing: the wording must say so:\n%s", text)
	}
	whole := planAnswerDocBusinessTreeFacts(ctx, full)
	if text := renderAnswerDocBusinessAccountPlan(whole); whole.repeatsOmitted || !strings.Contains(text, today) {
		t.Fatalf("a listing that read every repeat keeps today's wording:\n%s", text)
	}
}
