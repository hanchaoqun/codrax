package agent

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func i2ContentRepeatLine(n int) string {
	return fmt.Sprintf("  - %d observation(s) repeat the content of another observation published in the fact/coverage sections; duplicate identity listings omitted.\n", n)
}

// §391 R-391-4 at the renderer: the order of the accounting per ref is own id
// presented (published), then content presented under another id (a content
// map hit, or a twin whose first witness is presented), then the T2 twin
// rules; refs with dedicated values keep their listing; nil keeps today's
// handoff byte for byte.
func TestTypedHandoffAccountsContentPresentedUnderAnotherID(t *testing.T) {
	carriers := func() []types.ToolHandoffCarrier {
		return []types.ToolHandoffCarrier{
			{ToolName: "trace_query", ReasonCode: "trace_query_result_compacted", ObservationRefs: []types.ToolObservationRef{
				t12HandoffRef("trace_query:d#cpu"), t12HandoffRef("trace_query:d#own"), t12HandoffRef("trace_query:d#table"), t12HandoffRef("trace_query:d#valued"),
				t12HandoffRef("trace_query:d#row1"), t12HandoffRef("trace_query:d#row2")}},
			{ToolName: "trace_query", ReasonCode: "tool_observation_handoff", ObservationRefs: []types.ToolObservationRef{t12HandoffRef("trace_query:a#table"), t12HandoffRef("trace_query:a#x")}},
		}
	}
	twins := map[string]string{"trace_query:d#table": "trace_query:a#table"}
	presented := map[string]bool{"trace_query:c#cpu": true, "trace_query:d#own": true, "trace_query:c#valued": true}
	content := map[string]string{"trace_query:d#cpu": "trace_query:c#cpu", "trace_query:d#own": "trace_query:c#own", "trace_query:d#table": "trace_query:c#table", "trace_query:d#valued": "trace_query:c#valued"}
	details := map[string]types.ObservationPromptRecord{"trace_query:d#valued": {ID: "trace_query:d#valued"}}

	out := renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{MaxRefs: 3, WindowTableTwins: twins, PresentedObservationIDs: presented, PresentedContentElsewhere: content, ObservationDetails: details})
	first, second, _ := strings.Cut(out, "reason=`tool_observation_handoff`")
	// d#own: own id presented → published (its content hit is not counted
	// twice); d#cpu, d#table: content presented under another id → one line,
	// d#table before the twin rules (no repeat line); d#valued keeps its
	// dedicated values; the freed slots go to the rows behind them.
	if !strings.Contains(first, "  - 1 observation(s) already published in the fact/coverage sections;") || !strings.Contains(first, i2ContentRepeatLine(2)) || strings.Contains(out, "repeat a window measurement") {
		t.Fatalf("own id, content and twin accounting:\n%s", out)
	}
	// The content line stands right below the own-id line it is read
	// against.
	if published := strings.Index(first, "  - 1 observation(s) already published in the fact/coverage sections;"); !strings.HasPrefix(first[strings.Index(first[published:], "\n")+published+1:], i2ContentRepeatLine(2)) {
		t.Fatalf("the content line does not follow the own-id line:\n%s", out)
	}
	for id, n := range map[string]int{"trace_query:d#cpu": 0, "trace_query:d#own": 0, "trace_query:d#table": 0, "trace_query:a#table": 0, "trace_query:d#valued": 1, "trace_query:d#row1": 1, "trace_query:d#row2": 1} {
		if got := t12HandoffNamed(first, id); got != n {
			t.Fatalf("%s named %d times in its carrier, want %d:\n%s", id, got, n, out)
		}
	}
	if strings.Contains(first, "omitted from this bounded carrier preview") || t12HandoffNamed(second, "trace_query:a#table") != 1 || strings.Contains(second, "repeat") {
		t.Fatalf("the preview holds the three remaining refs; the first witness keeps its own listing:\n%s", out)
	}

	// The first witness presented: the twin's ref is a content repeat by its
	// first witness even without a content map entry; the first witness's
	// own ref is published.
	out = renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{WindowTableTwins: twins, PresentedObservationIDs: map[string]bool{"trace_query:a#table": true}, PresentedContentElsewhere: map[string]string{}})
	first, second, _ = strings.Cut(out, "reason=`tool_observation_handoff`")
	if !strings.Contains(first, i2ContentRepeatLine(1)) || strings.Contains(first, "observation(s) already published") || !strings.Contains(second, "  - 1 observation(s) already published in the fact/coverage sections;") || strings.Contains(second, "repeat") {
		t.Fatalf("a twin of a presented first witness:\n%s", out)
	}

	// No content map: today's handoff, byte for byte.
	plain := toolHandoffRenderOptions{MaxRefs: 3, WindowTableTwins: twins, PresentedObservationIDs: presented, ObservationDetails: details}
	withEmpty := plain
	withEmpty.PresentedContentElsewhere = map[string]string{}
	if got, want := renderTypedToolHandoffCarriers("## H", carriers(), withEmpty), renderTypedToolHandoffCarriers("## H", carriers(), plain); got != want || strings.Contains(got, "repeat the content") {
		t.Fatalf("an empty content map changes the handoff:\n%s\n---\n%s", got, want)
	}
}

// The map is built from the record guard of the ledger's records: a carrier
// ref whose own id is not presented maps to the first presented record (in
// ledger order) with an equal non-empty guard; a presented ref, a ref without
// a guard and a ref of different content map to nothing.
func TestAnswerDocToolHandoffPresentedContentElsewhereReadsTheRecordGuard(t *testing.T) {
	f, carrier, taker, presentedTwin := i2LossShape(t, true, i2Unchanged, false)
	elsewhere := answerDocToolHandoffPresentedContentElsewhere(f.ctx, f.carriers, f.presented)
	if elsewhere[taker] == "" || types.TraceQueryRecordContentKey(f.records[elsewhere[taker]]) != types.TraceQueryRecordContentKey(f.records[taker]) || !f.presented[elsewhere[taker]] {
		t.Fatalf("the slot-taker %s is not mapped to a presented record of its content (%s): %q", taker, presentedTwin, elsewhere[taker])
	}
	for id, other := range elsewhere {
		if f.presented[id] || !f.presented[other] || types.TraceQueryRecordContentKey(f.records[id]) == "" || types.TraceQueryRecordContentKey(f.records[id]) != types.TraceQueryRecordContentKey(f.records[other]) {
			t.Fatalf("%s mapped to %s: presented %t/%t", id, other, f.presented[id], f.presented[other])
		}
		for _, record := range answerDocObservationLedger(f.ctx).Records {
			if record.ID == other {
				break
			}
			if f.presented[record.ID] && types.TraceQueryRecordContentKey(record) == types.TraceQueryRecordContentKey(f.records[id]) {
				t.Fatalf("%s mapped to %s, not to the first presented record of its content %s", id, other, record.ID)
			}
		}
	}
	for id := range f.elsewhere {
		if elsewhere[id] == "" {
			t.Fatalf("the oracle's content repeat %s is not mapped", id)
		}
	}
	if len(carrier.ObservationRefs) == 0 || answerDocToolHandoffPresentedContentElsewhere(f.ctx, f.carriers, nil) != nil || answerDocToolHandoffPresentedContentElsewhere(f.ctx, nil, f.presented) != nil {
		t.Fatal("no presented set or no carrier: no map")
	}
	for _, change := range []i2Change{i2ChangeValue, i2ChangeSpan} {
		g, _, changed, _ := i2LossShape(t, true, change, false)
		if got := answerDocToolHandoffPresentedContentElsewhere(g.ctx, g.carriers, g.presented); got[changed] != "" {
			t.Fatalf("a ref of another %s at the presented record's claim is mapped to %s", change, got[changed])
		}
	}
}

// One presented record is enough (critic CRIT2-3): the map has no threshold
// on the size of the presented set. With the presented record of the slot-
// taker's content as the only presented id, the request's map names it for
// the slot-taker (and for nothing of other content), and the renderer counts
// the slot-taker on the content line instead of listing it: one more than the
// same render without that entry, where it heads the preview.
func TestAnswerDocToolHandoffMapsAContentRepeatOfTheOnlyPresentedRecord(t *testing.T) {
	f, carrier, taker, presentedTwin := i2LossShape(t, true, i2Unchanged, false)
	single := map[string]bool{presentedTwin: true}
	one := answerDocToolHandoffPresentedContentElsewhere(f.ctx, f.carriers, single)
	if one[taker] != presentedTwin {
		t.Fatalf("with one presented record the slot-taker %s is not mapped to it (%s): %v", taker, presentedTwin, one)
	}
	for id, other := range one {
		if other != presentedTwin || types.TraceQueryRecordContentKey(f.records[id]) != types.TraceQueryRecordContentKey(f.records[presentedTwin]) {
			t.Fatalf("with one presented record %s is mapped to %s", id, other)
		}
	}
	rest := map[string]string{}
	for id, other := range one {
		if id != taker {
			rest[id] = other
		}
	}
	opts := toolHandoffRenderOptions{MaxRefs: f.bound, WindowTableTwins: f.twins, ObservationDetails: f.details, PresentedObservationIDs: single, PresentedContentElsewhere: one}
	without := opts
	without.PresentedContentElsewhere = rest
	with, plain := f, f
	with.section = renderTypedToolHandoffCarriers("## Typed Repair And Evidence Handoff", f.carriers, opts)
	plain.section = renderTypedToolHandoffCarriers("## Typed Repair And Evidence Handoff", f.carriers, without)
	block, _ := with.block(t, carrier)
	pblock, pnamed := plain.block(t, carrier)
	if len(pnamed) == 0 || pnamed[0] != taker {
		t.Fatalf("fixture: without its map entry the slot-taker does not head the preview: %v\n%s", pnamed, pblock)
	}
	if got, want := i2Counts(t, block)["content"], i2Counts(t, pblock)["content"]+1; got != want || t12HandoffNamed(block, taker) != 0 {
		t.Fatalf("the slot-taker is not counted as a content repeat of the only presented record (content line %d, want %d; listed %d):\n%s", got, want, t12HandoffNamed(block, taker), block)
	}
}

// Over synthetic records: a record without a guard (no trace_query
// publication) is equal to nothing, even beside another unguarded presented
// record; of two presented records with the ref's content the first in ledger
// order is named; a presented ref, a ref of other content and a record no
// carrier holds are not mapped.
func TestToolHandoffPresentedContentElsewhereOverRecords(t *testing.T) {
	record := func(id, value string) types.ObservationRecord {
		scope := strings.SplitN(id, "#", 2)[0]
		return types.ObservationRecord{ID: id, Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", Predicate: "cpu", Value: value,
			SourceRef: types.ObservationSourceRef{Path: "/c/trace.ftrace", QueryScopeID: scope + ".json:query"}}
	}
	records := []types.ObservationRecord{
		record("trace_query:publication-a#cpu:1", "5"), record("trace_query:publication-b#cpu:1", "5"), record("trace_query:publication-c#cpu:1", "5"),
		record("trace_query:publication-c#cpu:2", "6"), record("trace_query:publication-d#cpu:2", "7"), record("trace_query:publication-e#cpu:1", "5"),
		{ID: "log:error:0", Producer: "log_query", Value: "x"}, {ID: "log:error:1", Producer: "log_query", Value: "x"},
	}
	for _, r := range records[:6] {
		if types.TraceQueryRecordContentKey(r) == "" {
			t.Fatalf("fixture: %s has no content key", r.ID)
		}
	}
	if types.TraceQueryRecordContentKey(records[0]) != types.TraceQueryRecordContentKey(records[2]) || types.TraceQueryRecordContentKey(records[6]) != "" {
		t.Fatal("fixture: content keys")
	}
	presented := map[string]bool{"trace_query:publication-a#cpu:1": true, "trace_query:publication-b#cpu:1": true, "trace_query:publication-c#cpu:2": true, "log:error:0": true}
	carriers := []types.ToolHandoffCarrier{{ToolName: "trace_query", ObservationRefs: []types.ToolObservationRef{
		t12HandoffRef("trace_query:publication-c#cpu:1"), t12HandoffRef("trace_query:publication-d#cpu:2"), t12HandoffRef("trace_query:publication-b#cpu:1")}},
		{ToolName: "log_query", ObservationRefs: []types.ToolObservationRef{{ID: "log:error:1", Producer: "log_query"}}}}
	got := toolHandoffPresentedContentElsewhere(records, carriers, presented)
	if fmt.Sprint(got) != fmt.Sprint(map[string]string{"trace_query:publication-c#cpu:1": "trace_query:publication-a#cpu:1"}) {
		t.Fatalf("content map: %v", got)
	}
	if got := toolHandoffPresentedContentElsewhere(records, carriers, map[string]bool{"log:error:0": true}); got != nil {
		t.Fatalf("with no guarded record presented nothing maps: %v", got)
	}
	// Ids are compared trimmed, as the renderer looks a ref up.
	spaced := []types.ToolHandoffCarrier{{ToolName: "trace_query", ObservationRefs: []types.ToolObservationRef{{ID: " trace_query:publication-c#cpu:1 "}}}}
	if got := toolHandoffPresentedContentElsewhere(records, spaced, presented); fmt.Sprint(got) != fmt.Sprint(map[string]string{"trace_query:publication-c#cpu:1": "trace_query:publication-a#cpu:1"}) {
		t.Fatalf("a ref id with surrounding space: %v", got)
	}
	spacedRecord := append([]types.ObservationRecord{}, records...)
	spacedRecord[0].ID += " "
	spacedRecord[2].ID += " "
	if got := toolHandoffPresentedContentElsewhere(spacedRecord, carriers, presented); fmt.Sprint(got) != fmt.Sprint(map[string]string{"trace_query:publication-c#cpu:1": "trace_query:publication-a#cpu:1"}) {
		t.Fatalf("a record id with surrounding space: %v", got)
	}
}

// The two handoff forms are rendered from one options value (§391 R-391-4):
// both name a capture as the request's identity table names it, so a row's
// anchor is the table's short capture name, not the capture's path.
func TestRenderAnswerDocToolHandoffCarriersNamesCapturesByTheRequestIdentityInBothForms(t *testing.T) {
	for _, form := range i2HandoffForms {
		t.Run(form.name, func(t *testing.T) {
			f, _, _, _ := i2LossShape(t, true, i2Unchanged, form.compact)
			ctx := f.ctx
			ctx.AnswerRequestIdentity = types.NewAnswerRequestIdentity(answerDocObservationLedger(ctx).Records, answerRequestTraceFileNamesake(ctx), answerRequestMaterialisedAttachmentPaths(ctx)...)
			// The table names a capture inside a recorded render, as the
			// request's own construction renders its sections.
			var section string
			uses := ctx.AnswerRequestIdentity.Record(func() { section = renderAnswerDocToolHandoffCarriers(ctx) })
			if len(uses.Labels) == 0 {
				t.Errorf("the handoff named no capture through the request's identity table")
			}
			rows := 0
			for _, line := range strings.Split(section, "\n") {
				m := i2RowAnchor.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				id, anchor := m[1], m[2]
				record, ok := f.records[id]
				if !ok || record.SourceRef.Path == "" {
					continue
				}
				var short string
				ctx.AnswerRequestIdentity.Record(func() { short = ctx.AnswerRequestIdentity.Capture(record.SourceRef.Path) })
				if short == record.SourceRef.Path {
					t.Fatalf("fixture: the identity table has no short name for %s", record.SourceRef.Path)
				}
				if path, _, _ := strings.Cut(anchor, ":"); path != short {
					t.Fatalf("row %s is anchored at %q, not at the identity table's capture name %q", id, anchor, short)
				}
				rows++
			}
			if rows == 0 {
				t.Fatalf("fixture: no anchored row in\n%s", section)
			}
		})
	}
}

var i2RowAnchor = regexp.MustCompile("^  - observation=`([^`]+)` @ `([^`]+)`")
