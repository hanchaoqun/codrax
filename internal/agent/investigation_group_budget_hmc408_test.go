package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Replay the three finding sizes, boundaries and repeated operands from
// the public request. The findings alone (without coordinates) cannot all
// fit. No model text is saved or needed to decide which rows add coverage.
func TestHMC408PublishedGroupCoverage(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, depth := hmc364RefsFor(t, ctx, "io_inflight", types.RuntimeMeasurementSummary)
	members, rows := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	totals, dist := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	events, phases := hmc364RefsFor(t, ctx, "io_activity", types.RuntimeMeasurementSummary)
	rows[0].RowIndices = []int{0, 1, 2, 3}
	dist[0].RowIndices = []int{0, 1, 2, 3, 4}
	sel = append(append(sel, members[0], totals[0]), events...)
	units := []types.InvestigationInterpretationUnit{
		{NativeRefs: []types.InvestigationNativeRowReference{dist[0], depth[0]}},
		{NativeRefs: []types.InvestigationNativeRowReference{depth[0], rows[0]}},
		{NativeRefs: []types.InvestigationNativeRowReference{rows[0], phases[3]}},
	}
	for i, sizes := range [][3]int{{553, 73, 60}, {476, 63, 77}, {527, 98, 53}} {
		units[i].Text = strings.Repeat(string(rune('a'+i)), sizes[0])
		units[i].Boundaries = []string{strings.Repeat(string(rune('d'+i)), sizes[1]), strings.Repeat(string(rune('g'+i)), sizes[2])}
	}
	raw, err := json.Marshal(map[string]any{"reason": "Native facts ready.", "confidence": "high", "result_kind": "resolved", "native_fact_handoff": map[string]any{
		"runtime_measurements": sel, "interpretation_role": "independent_analysis", "interpretation_units": units,
	}})
	if err != nil {
		t.Fatal(err)
	}
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatalf("public completion: %v %s", err, done.Summary)
	}
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	full := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, full)
	p := answerDocSeparatedNativeFactHandoff(ctx, full)
	const want = "2 of 3 declared units shown whole (source indices [0 2]);"
	if !strings.Contains(msg, want) || !strings.Contains(msg, p.text) {
		_, tail, _ := strings.Cut(p.text, "Interpretation is partial:")
		t.Fatalf("lost coverage: expected %s got %.150s", want, tail)
	}
	for i, u := range units {
		for _, s := range append([]string{u.Text}, u.Boundaries...) {
			if strings.Contains(p.text, s) != (i != 1) {
				t.Fatalf("split or lost unit %d", i)
			}
		}
	}
	if p.publishedInterpretationBytes > 1800 || !strings.Contains(p.text, "cannot prove or rule out") ||
		!strings.Contains(msg, "peak = maximum simultaneous count (no denominator); mean = cumulative request time / window duration") {
		t.Fatal("advisory exceeded budget or lost its authority boundary")
	}
	_, tail, _ := strings.Cut(p.text, "observation_ids=")
	ids, tail, _ := strings.Cut(tail, "\n\n")
	body, _, _ := strings.Cut(tail, "\n")
	var sources []string
	var data struct{ Units []json.RawMessage }
	if json.Unmarshal([]byte(ids), &sources) != nil || json.Unmarshal([]byte(body), &data) != nil ||
		len(body) != p.publishedInterpretationBytes || len(data.Units) != 2 || len(sources) != 3 {
		t.Fatal("incomplete or uncharged address index")
	}
	for pos, i := range []int{0, 2} {
		u := units[i]
		var refs [][]any
		for _, ref := range u.NativeRefs {
			src := slices.Index(sources, ref.ObservationID)
			if src < 0 {
				t.Fatal("lost original source")
			}
			addr := []any{src, ref.View, ref.RowIndices}
			if ref.View != types.RuntimeMeasurementSummary {
				roles := []string{"detail", "detail", "detail", "detail", "subtotal"}
				addr = append(addr, map[string]any{"row_roles": roles[:len(ref.RowIndices)]})
			}
			refs = append(refs, addr)
		}
		want, _ := json.Marshal([]any{i, refs, u.Text, u.Boundaries, u.SupportRefs})
		if string(want) != string(data.Units[pos]) {
			t.Fatalf("changed original address, order, role or limit for unit %d", i)
		}
	}
	for _, sel := range []types.AnswerRuntimeMeasurementReceipt{members[0], totals[0]} {
		if !types.BindRuntimeMeasurementReceipt(&sel, types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract) {
			t.Fatal("unbound grouped table")
		}
		for _, rows := range []bool{true, false} {
			present := cloneNativePresentationReceipt(full)
			present.observeMeasurementViewDetails(*sel.BoundTable, rows, !rows)
			got := answerDocSeparatedNativeFactHandoff(ctx, present)
			if strings.Contains(got.text, want) || got.nativeViewsComplete() {
				t.Fatal("incomplete rows or notes acquired a published group index")
			}
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed trace causal projection")
	}
	t.Logf("kept full row coverage and two atomic findings; charged %d bytes", p.publishedInterpretationBytes)
}

func TestHMC408PublishedGroupIndexBoundaries(t *testing.T) {
	u := types.InvestigationInterpretationUnit{
		Text: "Compare exact rows.", SupportRefs: []string{"unverified:42"},
		NativeRefs: []types.InvestigationNativeRowReference{{ObservationID: "b", View: types.RuntimeMeasurementDistribution, RowIndices: []int{4, 0}}},
	}
	c := investigationNativeReferenceContext{publishedInRequest: true, investigationGroupOwnership: investigationGroupOwnership{
		ParentGroup: map[string]string{"device": "1"},
		RowGroups:   []investigationRowGroup{{Role: "subtotal"}, {Role: "detail"}},
	}}
	set := publishedInvestigationRows{units: []types.InvestigationInterpretationUnit{u}, contexts: map[int][]investigationNativeReferenceContext{0: {c}}}
	encode := func(header, body int) (string, string, bool) {
		return set.encodeRows([]int{0}, header, body, true)
	}
	head, body, ok := encode(550, 1800)
	if !ok || !strings.Contains(body, `[0,"distribution",[4,0],{"parent_group":{"device":"1"},"row_roles":["subtotal","detail"]}]`) || !strings.Contains(body, `null,["unverified:42"]`) {
		t.Fatal("lost group, order or unverified support")
	}
	for _, limits := range [][2]int{{len(head) - 1, len(body)}, {len(head), len(body) - 1}} {
		if h, b, ok := encode(limits[0], limits[1]); ok || h != "" || b != "" {
			t.Fatal("overspent index or split an advisory")
		}
	}
	set.contexts[0][0].publishedInRequest = false
	if _, _, ok := encode(550, 1800); ok {
		t.Fatal("detached group lost its keys")
	}
	set.contexts[0][0].publishedInRequest = true
	set.contexts[0][0].RowGroups = c.RowGroups[:1]
	if _, _, ok := encode(550, 1800); ok {
		t.Fatal("partial roles treated as aligned")
	}
}
