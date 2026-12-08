package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/types"
)

// §391 R-391-4 (second integration fix-up). The loss windows' shape (n11w,
// n24w, w59w2, zc05, w14w1): four public queries of one window — the window
// table, the wakeup chain, and two row-limited views whose carriers are
// capacity-truncated. A record of one call is content-identical to a record
// of another call (equal but for the call's locators) without being its twin
// (another typed identity), the fact/coverage sections present the other
// call's record, and the first call's carrier has more refs than its bounded
// preview shows.
var i2ContentElsewhereQueries = []map[string]any{{"view": "window_stats"}, {"view": "wakeup_chain"}, {"view": "root_cause_rank", "limit": 3}, {"view": "critical_blocking_calls", "limit": 3}}

// i2ContentElsewhereQueriesNoTable is the same request without the window
// table. In the compact handoff of the four-query request every content-
// identical ref is a window-table twin or a twin's first witness, whose
// removal would change how its twins are counted; without the table the
// compact handoff holds a plain content-identical ref.
var i2ContentElsewhereQueriesNoTable = i2ContentElsewhereQueries[1:]

// i2RecordContent is this test's own content oracle, written apart from the
// product's record guard: the record as serialized with the publication
// coordinate reduced to its member, the call's locator fields blanked, every
// occurrence of the call's locators masked, and the call's capacity stamp
// note dropped. "" for a record that is no trace_query publication.
func i2RecordContent(t *testing.T, r types.ObservationRecord) string {
	t.Helper()
	coordinate, member, ok := strings.Cut(strings.TrimSpace(r.ID), "#")
	scope, isQuery := strings.CutPrefix(coordinate, "trace_query:")
	if !ok || !isQuery || scope == "" || member == "" {
		return ""
	}
	c := r
	c.ID = member
	c.RichNotes = nil
	for _, note := range r.RichNotes {
		if note != types.TraceNoteKeyCapacityTruncated+"=true" {
			c.RichNotes = append(c.RichNotes, note)
		}
	}
	locators := []string{r.SourceRef.QueryScopeID, r.SourceRef.PayloadRef, r.SourceRef.RawRef, scope}
	c.SourceRef.RawRef, c.SourceRef.PayloadRef, c.SourceRef.QueryScopeID, c.SourceRef.ToolCallID, c.SourceRef.RowSetRef, c.SourceRef.PageRef = "", "", "", "", "", ""
	c.ObservedAt = ""
	c.SystemSupplement = false
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, locator := range locators {
		if locator != "" {
			text = strings.ReplaceAll(text, locator, "\x00")
		}
	}
	return text
}

// i2HandoffFixture reads what the request's typed handoff is built from.
type i2HandoffFixture struct {
	ctx       *types.AgentContext
	presented map[string]bool
	twins     map[string]string
	details   map[string]types.ObservationPromptRecord
	carriers  []types.ToolHandoffCarrier
	records   map[string]types.ObservationRecord
	// elsewhere: a carrier ref whose own id is not presented, mapped to a
	// presented record of another id with the same content (the oracle).
	elsewhere map[string]string
	section   string
	bound     int
	// call numbers each trace_query call in ledger order: a call's
	// publication id differs between two builds of one request.
	call map[string]int
}

// canon names an observation by its call's ledger position and its member,
// so the ids of two builds of one request compare.
func (f i2HandoffFixture) canon(ids ...string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		coordinate, member, _ := strings.Cut(id, "#")
		n, ok := f.call[coordinate]
		if !ok {
			out = append(out, id)
			continue
		}
		out = append(out, fmt.Sprintf("call%d#%s", n, member))
	}
	return out
}

func i2ReadHandoff(t *testing.T, ctx *types.AgentContext) i2HandoffFixture {
	t.Helper()
	f := i2HandoffFixture{ctx: ctx, presented: answerDocPresentedNativeObservationIDs(ctx), twins: types.TraceWindowTableRecordTwinsForAgentContext(ctx),
		carriers: answerDocToolHandoffCarriersForFinalizer(ctx, ctx.Mutable.TurnAArtifacts().HandoffCarriers), records: map[string]types.ObservationRecord{}, elsewhere: map[string]string{},
		section: renderAnswerDocToolHandoffCarriers(ctx), bound: 12}
	if answerDocRuntimeSourceAuthorityUsesCompactToolHandoff(ctx) {
		f.bound = 6
	}
	f.details = answerDocToolHandoffObservationDetails(ctx, f.carriers, f.twins)
	shown := map[string]string{}
	f.call = map[string]int{}
	for _, record := range answerDocObservationLedger(ctx).Records {
		id := strings.TrimSpace(record.ID)
		f.records[id] = record
		if coordinate, _, _ := strings.Cut(id, "#"); strings.HasPrefix(coordinate, "trace_query:") {
			if _, known := f.call[coordinate]; !known {
				f.call[coordinate] = len(f.call)
			}
		}
		if content := i2RecordContent(t, record); content != "" && f.presented[id] {
			if _, known := shown[content]; !known {
				shown[content] = id
			}
		}
	}
	for _, carrier := range f.carriers {
		for _, ref := range carrier.ObservationRefs {
			id := strings.TrimSpace(ref.ID)
			if f.presented[id] {
				continue
			}
			if other, ok := shown[i2RecordContent(t, f.records[id])]; ok && i2RecordContent(t, f.records[id]) != "" {
				f.elsewhere[id] = other
			}
		}
	}
	return f
}

var i2NamedRef = regexp.MustCompile("observation=`([^`]+)`")

// block returns the rendered block of the carrier (matched by its reason and
// ref count, which the fixture keeps unique) and the ids it names, in order.
func (f i2HandoffFixture) block(t *testing.T, carrier types.ToolHandoffCarrier) (string, []string) {
	t.Helper()
	head := fmt.Sprintf("- tool=`%s` · reason=`%s` · observation_refs=%d", carrier.ToolName, carrier.ReasonCode, len(carrier.ObservationRefs))
	parts := strings.Split(f.section, "\n- tool=`")
	found := ""
	for _, part := range parts[1:] {
		if strings.HasPrefix("- tool=`"+part, head) {
			if found != "" {
				t.Fatalf("fixture: two blocks start %q", head)
			}
			found = "- tool=`" + part
		}
	}
	if found == "" {
		t.Fatalf("fixture: no block %q in\n%s", head, f.section)
	}
	var named []string
	for _, m := range i2NamedRef.FindAllStringSubmatch(found, -1) {
		named = append(named, m[1])
	}
	return found, named
}

var i2CountLines = map[string]*regexp.Regexp{
	"published": regexp.MustCompile(`(?m)^  - (\d+) observation\(s\) already published in the fact/coverage sections; duplicate identity listings omitted\.$`),
	"content":   regexp.MustCompile(`(?m)^  - (\d+) observation\(s\) repeat the content of another observation published in the fact/coverage sections; duplicate identity listings omitted\.$`),
	"repeat":    regexp.MustCompile(`(?m)^  - (\d+) observation\(s\) repeat a window measurement that another observation in this handoff published first; duplicate listings omitted\.$`),
	"omitted":   regexp.MustCompile(`(?m)^  - Additional observation identities omitted from this bounded carrier preview: (\d+) \(not absent facts\)\.$`),
}

// i2Counts reads a block's count lines (0 when a line is absent).
func i2Counts(t *testing.T, block string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for name, rx := range i2CountLines {
		ms := rx.FindAllStringSubmatch(block, -1)
		if len(ms) > 1 {
			t.Fatalf("two %s lines in one carrier:\n%s", name, block)
		}
		if len(ms) == 1 {
			n := 0
			fmt.Sscan(ms[0][1], &n)
			out[name] = n
		}
	}
	return out
}

// i2ContentElsewhereTaker returns the first carrier ref that is no window-
// table twin and no twin's first witness, carries no dedicated values, and
// whose content the fact/coverage sections present under another call's
// observation id only (by this test's oracle).
func i2ContentElsewhereTaker(t *testing.T, f i2HandoffFixture) (types.ToolHandoffCarrier, string) {
	t.Helper()
	reps := map[string]bool{}
	for _, rep := range f.twins {
		reps[rep] = true
	}
	for _, carrier := range f.carriers {
		for _, ref := range carrier.ObservationRefs {
			id := strings.TrimSpace(ref.ID)
			other, ok := f.elsewhere[id]
			if _, detailed := f.details[id]; !ok || detailed || f.twins[id] != "" || reps[id] {
				continue
			}
			if f.presented[id] || strings.SplitN(id, "#", 2)[0] == strings.SplitN(other, "#", 2)[0] {
				t.Fatalf("fixture: %s is presented or of the presented record's call", id)
			}
			return carrier, id
		}
	}
	t.Fatal("fixture: no carrier holds a content-identical, non-twin ref of another call's presented observation")
	return types.ToolHandoffCarrier{}, ""
}

// i2LossShape builds the request state of the loss windows: the public
// queries' own results and carriers, with the slot-taker standing first in
// its carrier (as the target rows stand before the evidence rows in the
// critical-blocking carrier of n11w, n24w, w59w2, zc05 and w14w1; the
// renderer keeps a carrier's ref order) or last, past the preview's bound.
// The fixture moves the ref and never removes it: the request derives its
// carriers from the tool results as well, so a ref removed from its Turn A
// carrier comes back at the carrier's end. A change (i2Change) is made to the
// slot-taker's record first. With compact, the request also asks to check the
// current code, so the finalizer renders the compact handoff (4 carriers, 6
// refs).
func i2LossShape(t *testing.T, first bool, change i2Change, compact bool) (i2HandoffFixture, types.ToolHandoffCarrier, string, string) {
	t.Helper()
	queries := i2ContentElsewhereQueries
	if compact {
		queries = i2ContentElsewhereQueriesNoTable
	}
	ctx, results := hmc302MeasurementContextFromParams(t, hmc302Trace(t), queries)
	if compact {
		rm := ctx.AnalysisIR.RequestModel
		rm.DiagnosticProfile.CurrentVersionCheck = true
		ctx.AnalysisIR.RequestModel = rm
		ctx.Mutable.SetRequestModel(rm)
		ctx = ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize)
	}
	f := i2ReadHandoff(t, ctx)
	carrier, taker := i2ContentElsewhereTaker(t, f)
	presentedTwin := f.elsewhere[taker]
	if change != i2Unchanged {
		n := 0
		for i := range results {
			for j := range results[i].Observations {
				record := &results[i].Observations[j]
				if strings.TrimSpace(record.ID) != taker {
					continue
				}
				other := f.records[presentedTwin]
				if record.ClaimKey != other.ClaimKey || record.SourceRef.Path != other.SourceRef.Path || record.Span != other.Span || record.Value != other.Value {
					t.Fatalf("fixture: %s does not share claim, value and anchor with %s", taker, presentedTwin)
				}
				change.apply(t, record)
				n++
			}
		}
		if n != 1 {
			t.Fatalf("fixture: changed %d records", n)
		}
	}
	carriers := types.ToolHandoffCarriersFromTurnAInputs(results, nil, nil)
	var want []string
	moved := 0
	for i := range carriers {
		if carriers[i].ReasonCode != carrier.ReasonCode {
			continue
		}
		for j, ref := range carriers[i].ObservationRefs {
			if strings.TrimSpace(ref.ID) != taker {
				continue
			}
			rest := append(append([]types.ToolObservationRef{}, carriers[i].ObservationRefs[:j]...), carriers[i].ObservationRefs[j+1:]...)
			if first {
				carriers[i].ObservationRefs = append([]types.ToolObservationRef{ref}, rest...)
			} else {
				carriers[i].ObservationRefs = append(rest, ref)
			}
			for _, r := range carriers[i].ObservationRefs {
				want = append(want, strings.TrimSpace(r.ID))
			}
			moved++
			break
		}
	}
	if moved != 1 {
		t.Fatalf("fixture: the slot-taker stands in %d carriers", moved)
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results, HandoffCarriers: carriers})
	g := i2ReadHandoff(t, ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize))
	// The finalizer's carrier of that reason (it may hold fewer refs than
	// Turn A's: refs of calls it does not hand off are dropped, order kept).
	found := 0
	for _, c := range g.carriers {
		if c.ReasonCode != carrier.ReasonCode {
			continue
		}
		carrier = c
		found++
	}
	if found != 1 {
		t.Fatalf("fixture: %d rendered carriers of reason %s", found, carrier.ReasonCode)
	}
	var ids []string
	for _, r := range carrier.ObservationRefs {
		ids = append(ids, strings.TrimSpace(r.ID))
	}
	if !i2Subsequence(ids, want) {
		t.Fatalf("fixture: the rendered carrier's refs are not those of the shaped carrier, in order\n got %d %v\nwant %d %v", len(ids), ids, len(want), want)
	}
	if at := map[bool]string{true: ids[0], false: ids[len(ids)-1]}[first]; at != taker || len(ids) <= g.bound {
		t.Fatalf("fixture: the rendered carrier does not hold the slot-taker as shaped (%s at the shaped end, %d refs)", at, len(ids))
	}
	if g.presented[taker] || g.twins[taker] != "" || !g.presented[presentedTwin] {
		t.Fatalf("fixture: the slot-taker is presented or a twin, or %s is not presented", presentedTwin)
	}
	if answerDocRuntimeSourceAuthorityUsesCompactToolHandoff(g.ctx) != compact || compact != (g.bound == 6) {
		t.Fatalf("fixture: compact handoff %t, preview bound %d", compact, g.bound)
	}
	return g, carrier, taker, presentedTwin
}

// i2Subsequence reports whether got lists ids of want in want's order.
func i2Subsequence(got, want []string) bool {
	j := 0
	for _, id := range got {
		for j < len(want) && want[j] != id {
			j++
		}
		if j == len(want) {
			return false
		}
		j++
	}
	return true
}

// i2Change is what the fixture changes on the slot-taker's record before the
// request is built from it.
type i2Change int

const (
	i2Unchanged i2Change = iota
	// i2ChangeValue: another value; its claim key, source and span (its
	// anchor) stay those of the presented record.
	i2ChangeValue
	// i2ChangeSpan: another span of the same capture (its line range and its
	// time each moved by one step); its claim key, value, source and query
	// window stay those of the presented record.
	i2ChangeSpan
)

func (c i2Change) String() string {
	return map[i2Change]string{i2Unchanged: "unchanged", i2ChangeValue: "value", i2ChangeSpan: "span"}[c]
}

func (c i2Change) apply(t *testing.T, record *types.ObservationRecord) {
	t.Helper()
	switch c {
	case i2ChangeValue:
		record.Value += " (changed)"
	case i2ChangeSpan:
		span := &record.Span
		if span.LineStart <= 0 || span.LineEnd < span.LineStart || span.EndTs < span.StartTs || span.StartTs <= 0 {
			t.Fatalf("fixture: the slot-taker %s has no line range and time to move: %+v", record.ID, *span)
		}
		step := (span.EndTs - span.StartTs) / 2
		if step <= 0 {
			step = 1e-6
		}
		span.LineStart, span.LineEnd = span.LineStart+1, span.LineEnd+1
		span.StartTs, span.EndTs = span.StartTs+step, span.EndTs+step
	default:
		t.Fatalf("fixture: change %d", c)
	}
}

var i2HandoffForms = []struct {
	name    string
	compact bool
}{{"full", false}, {"compact", true}}

// The n11w shape, in both handoff forms: a ref of one call whose content the
// fact/coverage sections present under another call's observation id
// (content-identical, not a twin) stands before its carrier's bound. It takes
// no preview slot: the carrier renders exactly as it does with that ref past
// the bound, and the ref is counted on its own line. So the row it pushed past
// the bound — presented nowhere else in the request — stays listed.
func TestTypedHandoffContentPresentedUnderAnotherIDTakesNoPreviewSlot(t *testing.T) {
	for _, form := range i2HandoffForms {
		t.Run(form.name, func(t *testing.T) { i2ContentPresentedUnderAnotherID(t, form.compact) })
	}
}

func i2ContentPresentedUnderAnotherID(t *testing.T, compact bool) {
	f, carrier, taker, presentedTwin := i2LossShape(t, true, i2Unchanged, compact)
	l, past, ltaker, lpresentedTwin := i2LossShape(t, false, i2Unchanged, compact)
	if fmt.Sprint(f.canon(taker, presentedTwin)) != fmt.Sprint(l.canon(ltaker, lpresentedTwin)) || f.elsewhere[taker] != presentedTwin || l.elsewhere[ltaker] != lpresentedTwin {
		t.Fatalf("fixture: %s is not content-identical to %s in both builds", taker, presentedTwin)
	}
	block, named := f.block(t, carrier)
	lblock, lnamed := l.block(t, past)
	named, lnamed = f.canon(named...), l.canon(lnamed...)
	got, want := i2Counts(t, block), i2Counts(t, lblock)
	if want["omitted"] == 0 || len(lnamed) != f.bound {
		t.Fatalf("fixture: the carrier's preview is not full with the slot-taker past the bound (%d rows, %d omitted)", len(lnamed), want["omitted"])
	}
	if fmt.Sprint(named) != fmt.Sprint(lnamed) {
		t.Errorf("the slot-taker takes a preview slot:\n got %v\nwant %v\n%s", named, lnamed, block)
	}
	if strings.Contains(f.section, "observation=`"+taker+"`") {
		t.Errorf("a ref whose content the sections present under %s is listed: %s", presentedTwin, taker)
	}
	if got["content"] == 0 || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("count lines: got %v, want those of the carrier with the ref past the bound %v, the ref counted as a content repeat:\n%s", got, want, block)
	}
	// The row the slot-taker would push out is presented nowhere else: no
	// fact/coverage row carries its id or its content. It is in the request,
	// listed in this preview.
	last := ""
	for id := range f.records {
		if f.canon(id)[0] == lnamed[len(lnamed)-1] {
			last = id
		}
	}
	if last == "" || f.presented[last] || f.elsewhere[last] != "" || f.twins[last] != "" {
		t.Fatalf("fixture: the row %s is presented in the fact/coverage sections", last)
	}
	if messages := dependencyObservationMessages(t, f.ctx); !strings.Contains(messages, "observation=`"+last+"`") {
		t.Errorf("a row the request presents nowhere else left the request: %s", last)
	}
}

// Content, not claim and anchor, decides. The same state with the slot-
// taker's value changed (its claim key, source and line unchanged): its
// record no longer equals the presented one, so it keeps its place at the
// head of the preview, pushes the bound's last row out as any listed ref
// does, and no line counts it as a repeat.
func TestTypedHandoffEqualClaimAndAnchorWithDifferentContentIsNotPresented(t *testing.T) {
	for _, form := range i2HandoffForms {
		t.Run(form.name, func(t *testing.T) { i2DifferentContentKeepsItsSlot(t, i2ChangeValue, form.compact) })
	}
}

// The span is content too (critic CRIT2-1): the same state with only the
// slot-taker's span changed — another line range and time of the same
// capture, at the same claim key and value, from the same source and query
// window — is another fact. Its record no longer equals the presented one, so
// it keeps its place at the head of the preview, pushes the bound's last row
// out as any listed ref does, and no line counts it as a repeat.
func TestTypedHandoffEqualClaimAndValueAtAnotherSpanIsNotPresented(t *testing.T) {
	for _, form := range i2HandoffForms {
		t.Run(form.name, func(t *testing.T) { i2DifferentContentKeepsItsSlot(t, i2ChangeSpan, form.compact) })
	}
}

func i2DifferentContentKeepsItsSlot(t *testing.T, change i2Change, compact bool) {
	f, carrier, taker, presentedTwin := i2LossShape(t, true, change, compact)
	l, past, ltaker, _ := i2LossShape(t, false, change, compact)
	if f.canon(taker)[0] != l.canon(ltaker)[0] || f.elsewhere[taker] != "" || l.elsewhere[ltaker] != "" {
		t.Fatalf("fixture: the changed %s is still content-identical to a presented record", taker)
	}
	other, mine := f.records[presentedTwin], f.records[taker]
	if other.ClaimKey != mine.ClaimKey || other.SourceRef.Path != mine.SourceRef.Path {
		t.Fatalf("fixture: %s and %s no longer share claim and source", taker, presentedTwin)
	}
	sameWindow := other.SourceRef.QueryWindowKnown == mine.SourceRef.QueryWindowKnown && other.SourceRef.QueryWindowStartTs == mine.SourceRef.QueryWindowStartTs && other.SourceRef.QueryWindowEndTs == mine.SourceRef.QueryWindowEndTs
	// With the changed dimension put back, the two records are content-equal
	// by this test's own oracle: they differ in that dimension only.
	restored := mine
	switch change {
	case i2ChangeValue:
		if other.Span != mine.Span || other.Value == mine.Value {
			t.Fatalf("fixture: %s and %s do not differ by value only at one anchor", taker, presentedTwin)
		}
		restored.Value = other.Value
	case i2ChangeSpan:
		if other.Span == mine.Span || other.Value != mine.Value || !sameWindow || other.Span.LineStart == mine.Span.LineStart || other.Span.StartTs == mine.Span.StartTs {
			t.Fatalf("fixture: %s and %s do not differ by span only (%+v / %+v)", taker, presentedTwin, mine.Span, other.Span)
		}
		restored.Span = other.Span
	}
	if content := i2RecordContent(t, restored); content == "" || content != i2RecordContent(t, other) || content == i2RecordContent(t, mine) {
		t.Fatalf("fixture: %s differs from %s in more than its %s", taker, presentedTwin, change)
	}
	block, named := f.block(t, carrier)
	lblock, lnamed := l.block(t, past)
	named, lnamed = f.canon(named...), l.canon(lnamed...)
	got, want := i2Counts(t, block), i2Counts(t, lblock)
	if want["omitted"] == 0 || len(lnamed) != f.bound {
		t.Fatalf("fixture: the carrier's preview is not full with the slot-taker past the bound (%d rows, %d omitted)", len(lnamed), want["omitted"])
	}
	if len(named) == 0 || named[0] != f.canon(taker)[0] || fmt.Sprint(named[1:]) != fmt.Sprint(lnamed[:len(lnamed)-1]) {
		t.Errorf("a ref of another %s at the presented record's claim lost its preview slot:\n got %v\npast the bound %v\n%s", change, named, lnamed, block)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("count lines: got %v, want those of the carrier with the ref past the bound %v:\n%s", got, want, block)
	}
}
