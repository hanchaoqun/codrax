package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC §378 RE-B1 rung (unit), R-378-7 §3 with design R4: a byte budget inside
// a producer is charged the expanded spelling, so the rows it shows are
// today's whatever the identity table shortens.

// The enumeration scope locators: the shared locator budget admits the same
// exact query sources, and omits the same count, with the identity table as
// without it, also where the compact spelling would leave room for more.
func TestEnumerationScopeLocatorShowsTodaysSourcesWithTheIdentityTable(t *testing.T) {
	capture := "/captures/" + strings.Repeat("device-a/", 16) + "cold-start.ftrace"
	var records []types.ObservationRecord
	var refs []types.ObservationSourceRef
	for i := 0; i < 4; i++ {
		ref := types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: capture, ToolCallID: fmt.Sprintf("trace_query[%d]", i),
			PayloadRef:   fmt.Sprintf("/blob/%s/trace-query-result-%d.json", strings.Repeat("r", 120), i),
			RawRef:       fmt.Sprintf("/blob/%s/trace-query-summary-%d.txt", strings.Repeat("s", 120), i),
			QueryScopeID: fmt.Sprintf("trace-query-result-%d.json:query=%064x:query_lines=0..0", i, i+1)}
		records = append(records, types.ObservationRecord{ID: fmt.Sprintf("trace_query:publication-%064x#window_stats:1", i+1),
			Origin: types.AnswerEvidenceOriginRuntimeArtifact, SourceRef: ref})
		refs = append(refs, ref)
	}
	entry := types.RuntimeEnumerationBoundary{CoverageKind: "complete", SourceRefs: refs}
	render := func(identity *types.AnswerRequestIdentity, budget int) (string, int) {
		var b strings.Builder
		identity.Commit(identity.Record(func() { renderRuntimeEnumerationScopeLocatorWithIdentity(&b, entry, &budget, identity) }))
		return b.String(), budget
	}
	full, _ := render(nil, 1<<20)
	one := len(full) / 4
	for _, budget := range []int{one + one/2, 2*one + one/2, 3 * one} {
		expanded, left := render(nil, budget)
		table := types.NewAnswerRequestIdentity(records, nil)
		compacted, compactLeft := render(table, budget)
		shown, compactShown := strings.Count(expanded, "exact_query_source="), strings.Count(compacted, "exact_query_source=")
		if shown == 0 || shown == len(refs) {
			t.Fatalf("fixture: a budget of %d B must bind (shown %d of %d)", budget, shown, len(refs))
		}
		if compactShown != shown || left != compactLeft || !strings.Contains(compacted, fmt.Sprintf("exact_source_locators_omitted=%d;", len(refs)-shown)) {
			t.Errorf("budget %d B: today %d sources shown (%d B left), with the table %d (%d B left):\n%s", budget, shown, left, compactShown, compactLeft, compacted)
		}
		if !strings.Contains(compacted, `"query_record":"trace_query:publication-`) || strings.Contains(compacted, capture) {
			t.Errorf("fixture: the table does not shorten the sources it shows:\n%s", compacted)
		}
	}
}

// The context rows: a repeated row is written as a reference to its first
// writing exactly where today's request writes the reference, with the
// identity table as without it, for rows on either side of the size at which
// the reference is shorter than the row.
func TestRuntimeContextRowReferenceIsChosenOnTodaysRowWithTheIdentityTable(t *testing.T) {
	capture := "/captures/" + strings.Repeat("device-a/", 16) + "cold-start.ftrace"
	ref := types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: capture, ToolCallID: "trace_query[0]",
		PayloadRef:       "/blob/" + strings.Repeat("r", 120) + "/trace-query-result-0.json",
		RawRef:           "/blob/" + strings.Repeat("s", 120) + "/trace-query-summary-0.txt",
		QueryScopeID:     fmt.Sprintf("trace-query-result-0.json:query=%064x:query_lines=0..0", 1),
		QueryWindowKnown: true, QueryWindowStartTs: 1, QueryWindowEndTs: 2}
	choices := map[bool]int{}
	for size := 0; size <= 600; size += 4 {
		record := types.ObservationRecord{ID: fmt.Sprintf("trace_query:publication-%064x#thread_state:1", 1), Origin: types.AnswerEvidenceOriginRuntimeArtifact,
			Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard, Predicate: "thread_state",
			Value: strings.Repeat("7", size+1), Unit: "ms", SourceRef: ref}
		write := func(identity *types.AnswerRequestIdentity) (string, bool) {
			p := &runtimeContextRowPresentation{identity: identity}
			var b strings.Builder
			identity.Commit(identity.Record(func() {
				p.write(&b, record, &types.RequestModel{}, "en", true)
				b.WriteString("\x00")
				p.write(&b, record, &types.RequestModel{}, "en", false)
			}))
			_, second, _ := strings.Cut(b.String(), "\x00")
			return second, strings.Contains(second, "context_row_ref=")
		}
		expanded, today := write(nil)
		compacted, withTable := write(types.NewAnswerRequestIdentity([]types.ObservationRecord{record}, nil))
		if strings.Contains(compacted, capture) {
			t.Fatalf("fixture: the table does not shorten the row's source:\n%s", compacted)
		}
		if withTable != today {
			t.Errorf("value of %d B: today the repeated row is written as %s, with the table as %s:\n  today: %.300s\n  table: %.300s",
				size+1, map[bool]string{true: "a reference", false: "the row"}[today], map[bool]string{true: "a reference", false: "the row"}[withTable], expanded, compacted)
		}
		choices[today]++
	}
	if choices[true] == 0 || choices[false] == 0 {
		t.Fatalf("fixture: the sizes must lie on both sides of the reference's size: %v", choices)
	}
}
