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
	for _, record := range answerDocObservationLedger(ctx).Records {
		id := strings.TrimSpace(record.ID)
		f.records[id] = record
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

// i2ContentElsewhereTaker returns the first carrier that holds a non-twin
// ref whose content the fact/coverage sections present under another call's
// observation id only, and that ref.
func i2ContentElsewhereTaker(t *testing.T, f i2HandoffFixture) (types.ToolHandoffCarrier, string) {
	t.Helper()
	for _, carrier := range f.carriers {
		twin := false
		for _, ref := range carrier.ObservationRefs {
			if _, ok := f.twins[strings.TrimSpace(ref.ID)]; ok {
				twin = true
			}
		}
		for _, ref := range carrier.ObservationRefs {
			id := strings.TrimSpace(ref.ID)
			other, ok := f.elsewhere[id]
			if _, detailed := f.details[id]; !ok || detailed || twin {
				continue
			}
			if f.presented[id] || f.twins[other] == id || strings.SplitN(id, "#", 2)[0] == strings.SplitN(other, "#", 2)[0] {
				t.Fatalf("fixture: %s is presented, a twin, or of the presented record's call", id)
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
// renderer keeps a carrier's ref order). With changed, the slot-taker's value
// is changed first: its claim key, source and line stay those of the
// presented record.
func i2LossShape(t *testing.T, changed bool) (i2HandoffFixture, types.ToolHandoffCarrier, string, string) {
	t.Helper()
	ctx, results := hmc302MeasurementContextFromParams(t, hmc302Trace(t), i2ContentElsewhereQueries)
	f := i2ReadHandoff(t, ctx)
	carrier, taker := i2ContentElsewhereTaker(t, f)
	presentedTwin := f.elsewhere[taker]
	if changed {
		n := 0
		for i := range results {
			for j := range results[i].Observations {
				record := &results[i].Observations[j]
				if strings.TrimSpace(record.ID) != taker {
					continue
				}
				other := f.records[presentedTwin]
				if record.ClaimKey != other.ClaimKey || record.SourceRef.Path != other.SourceRef.Path || record.Span != other.Span {
					t.Fatalf("fixture: %s does not share claim and anchor with %s", taker, presentedTwin)
				}
				record.Value += " (changed)"
				n++
			}
		}
		if n != 1 {
			t.Fatalf("fixture: changed %d records", n)
		}
	}
	carriers := types.ToolHandoffCarriersFromTurnAInputs(results, nil, nil)
	moved := 0
	for i := range carriers {
		if carriers[i].ReasonCode != carrier.ReasonCode {
			continue
		}
		for j, ref := range carriers[i].ObservationRefs {
			if strings.TrimSpace(ref.ID) == taker {
				refs := append([]types.ToolObservationRef{ref}, carriers[i].ObservationRefs[:j]...)
				carriers[i].ObservationRefs = append(refs, carriers[i].ObservationRefs[j+1:]...)
				moved++
			}
		}
	}
	if moved != 1 {
		t.Fatalf("fixture: the slot-taker stands in %d carriers", moved)
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results, HandoffCarriers: carriers})
	g := i2ReadHandoff(t, ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize))
	found := 0
	for _, c := range g.carriers {
		if c.ReasonCode == carrier.ReasonCode && len(c.ObservationRefs) > 0 && strings.TrimSpace(c.ObservationRefs[0].ID) == taker {
			carrier = c
			found++
		}
	}
	if found != 1 {
		t.Fatalf("fixture: the slot-taker does not stand first in its carrier")
	}
	if g.presented[taker] || g.twins[taker] != "" || !g.presented[presentedTwin] {
		t.Fatalf("fixture: the slot-taker is presented or a twin, or %s is not presented", presentedTwin)
	}
	return g, carrier, taker, presentedTwin
}

// i2Eligible lists the carrier's refs whose content the fact/coverage
// sections do not present (by own id, or under another id by the oracle),
// in carrier order; refs with dedicated values always stay.
func i2Eligible(f i2HandoffFixture, carrier types.ToolHandoffCarrier) (eligible []string, published, elsewhere int) {
	for _, ref := range carrier.ObservationRefs {
		id := strings.TrimSpace(ref.ID)
		_, detailed := f.details[id]
		switch {
		case f.presented[id] && !detailed:
			published++
		case f.elsewhere[id] != "" && !detailed:
			elsewhere++
		default:
			eligible = append(eligible, id)
		}
	}
	return eligible, published, elsewhere
}

// The n11w shape: a ref of one call whose content the fact/coverage sections
// present under another call's observation id (content-identical, not its
// twin) stands before its carrier's bound. It takes no preview slot and is
// counted on its own line; the preview lists the carrier's first refs whose
// content the sections do not present, so the row the slot-taker pushed past
// the bound — presented nowhere else in the request — stays listed.
func TestTypedHandoffContentPresentedUnderAnotherIDTakesNoPreviewSlot(t *testing.T) {
	f, carrier, taker, presentedTwin := i2LossShape(t, false)
	if f.elsewhere[taker] != presentedTwin {
		t.Fatalf("fixture: %s is not content-identical to %s", taker, presentedTwin)
	}
	eligible, published, elsewhere := i2Eligible(f, carrier)
	if elsewhere == 0 || len(eligible) <= f.bound {
		t.Fatalf("fixture: %d content repeats, %d eligible refs for %d preview slots", elsewhere, len(eligible), f.bound)
	}
	block, named := f.block(t, carrier)
	if want := eligible[:f.bound]; fmt.Sprint(named) != fmt.Sprint(want) {
		t.Errorf("the preview does not list the carrier's first refs whose content the sections do not present:\n got %v\nwant %v\n%s", named, want, block)
	}
	if strings.Contains(f.section, "observation=`"+taker+"`") {
		t.Errorf("a ref whose content the sections present under %s takes a preview slot: %s", presentedTwin, taker)
	}
	if line := fmt.Sprintf("  - %d observation(s) repeat the content of another observation published in the fact/coverage sections; duplicate identity listings omitted.\n", elsewhere); !strings.Contains(block, line) {
		t.Errorf("the content repeats are not counted on their own line (want %q):\n%s", line, block)
	}
	if line := fmt.Sprintf("  - %d observation(s) already published in the fact/coverage sections;", published); published > 0 && !strings.Contains(block, line) {
		t.Errorf("the own-id count changed (want %q):\n%s", line, block)
	}
	if line := fmt.Sprintf("  - Additional observation identities omitted from this bounded carrier preview: %d (not absent facts).", len(eligible)-f.bound); !strings.Contains(block, line) {
		t.Errorf("the omitted count does not count the refs past the bound (want %q):\n%s", line, block)
	}
	// The row the slot-taker would push out is presented nowhere else: no
	// fact/coverage row carries its id or its content. It is in the request,
	// listed in this preview.
	last := eligible[f.bound-1]
	if f.presented[last] || f.elsewhere[last] != "" {
		t.Fatalf("fixture: the row %s is presented in the fact/coverage sections", last)
	}
	if messages := dependencyObservationMessages(t, f.ctx); !strings.Contains(messages, "observation=`"+last+"`") {
		t.Errorf("a row the request presents nowhere else left the request: %s", last)
	}
}

// Content, not claim and anchor, decides. The same state with the slot-
// taker's value changed (its claim key, source and line unchanged): its
// record no longer equals the presented one, so it keeps its place at the
// head of the preview and no line counts it as a repeat.
func TestTypedHandoffEqualClaimAndAnchorWithDifferentContentIsNotPresented(t *testing.T) {
	f, carrier, taker, presentedTwin := i2LossShape(t, true)
	if f.elsewhere[taker] != "" {
		t.Fatalf("fixture: the changed %s is still content-identical to a presented record", taker)
	}
	other, mine := f.records[presentedTwin], f.records[taker]
	if other.ClaimKey != mine.ClaimKey || other.SourceRef.Path != mine.SourceRef.Path || other.Span != mine.Span {
		t.Fatalf("fixture: %s and %s no longer share claim and anchor", taker, presentedTwin)
	}
	block, named := f.block(t, carrier)
	if strings.Contains(block, "repeat the content of another observation") {
		t.Errorf("a ref equal by claim and anchor only is counted as a content repeat:\n%s", block)
	}
	eligible, _, _ := i2Eligible(f, carrier)
	if len(named) == 0 || named[0] != taker || fmt.Sprint(named) != fmt.Sprint(eligible[:f.bound]) {
		t.Errorf("a ref equal by claim and anchor only lost its preview slot:\n got %v\nwant %v\n%s", named, eligible[:f.bound], block)
	}
}
