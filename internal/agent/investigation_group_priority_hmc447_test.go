package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC447GroupPriorityPublic(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	members, rows := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	distribution, totals := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	events, starts := hmc364RefsFor(t, ctx, "io_activity", types.RuntimeMeasurementSummary)
	if len(rows) != 1 || len(totals) != 1 || len(starts) != 5 {
		t.Fatal("missing original measurement views")
	}
	rows[0].RowIndices = []int{0, 1, 2, 3}
	totals[0].RowIndices = []int{0, 1, 2, 3, 4}
	// Exact reference shapes, text and boundary byte sizes from the public
	// five-unit handoff. No stored model text or claim classification.
	units := []types.InvestigationInterpretationUnit{
		{NativeRefs: rows}, {NativeRefs: totals},
		{NativeRefs: []types.InvestigationNativeRowReference{starts[3], starts[4], starts[0]}}, {}, {},
	}
	for i, sizes := range [][]int{{351, 83, 47}, {297, 76, 62}, {313, 57, 51}, {461, 75, 46}, {410, 61, 51, 54}} {
		units[i].Text = strings.Repeat(string(rune('a'+i)), sizes[0])
		for j, n := range sizes[1:] {
			units[i].Boundaries = append(units[i].Boundaries, strings.Repeat(string(rune('A'+3*i+j)), n))
		}
	}
	selected := append([]types.AnswerRuntimeMeasurementReceipt{members[0], distribution[0]}, events...)
	display := []types.AnswerRuntimeMeasurementReceipt{members[0], distribution[0], events[3], events[4], events[0]}
	raw, _ := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Facts ready.", "native_fact_handoff": map[string]any{
		"runtime_measurements": selected, "answer_display": display, "interpretation_role": "independent_analysis", "interpretation_units": units,
	}})
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatalf("public completion: %v %s", err, done.Summary)
	}
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	original, _ := json.Marshal(h)
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	contexts := investigationNativeReferenceContexts(h, c)
	expanded := previewInvestigationInterpretationWithReferenceContexts(h, 1800, sanitizePriorDraftForSummary, true, contexts)
	if !slices.Equal(expanded.shown, []int{3, 4}) || len(expanded.unitBytes) != 5 {
		t.Fatalf("unexpected expanded budget: %v", expanded.shown)
	}
	full := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, full)
	got := answerDocSeparatedNativeFactHandoff(ctx, full)
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	omitted := expanded.unitBytes[2] + expanded.unitBytes[3] + expanded.unitBytes[4]
	want := fmt.Sprintf("2 of 5 declared units shown whole (source indices [0 1]); %d bytes omitted.", omitted)
	if !got.nativeViewsComplete() || !strings.Contains(msg, got.text) || !strings.Contains(got.text, want) {
		_, tail, _ := strings.Cut(got.text, "Interpretation is partial:")
		t.Fatalf("missing cited groups; expected %s; got %.145s", want, tail)
	}
	_, after, _ := strings.Cut(got.text, "observation_ids=")
	ids, after, _ := strings.Cut(after, "\n\n")
	body, _, _ := strings.Cut(after, "\n")
	var sources []string
	var data struct{ Units []json.RawMessage }
	if json.Unmarshal([]byte(ids), &sources) != nil || !slices.Equal(sources, []string{members[0].ObservationID}) ||
		json.Unmarshal([]byte(body), &data) != nil || len(data.Units) != 2 || got.publishedInterpretationBytes != len(body) || len(body) > 1800 ||
		!strings.Contains(got.text, "cannot prove or rule out") || !strings.Contains(got.text, "1.0 detail=4/4 subtotal=1/1") {
		t.Fatal("lost source, permission, subtotal citation or budget")
	}
	for i, unit := range units {
		if i < 2 {
			ref := unit.NativeRefs[0]
			roles := []string{"detail", "detail", "detail", "detail", "subtotal"}
			addr := []any{0, ref.View, ref.RowIndices, map[string]any{"row_roles": roles[:len(ref.RowIndices)]}}
			b, _ := json.Marshal([]any{i, []any{addr}, unit.Text, unit.Boundaries, nil})
			if string(data.Units[i]) != string(b) {
				t.Fatalf("changed address or limits of unit %d", i)
			}
		}
		for _, part := range append([]string{unit.Text}, unit.Boundaries...) {
			if strings.Contains(got.text, part) != (i < 2) {
				t.Fatalf("split unit %d", i)
			}
		}
	}
	// Missing notes on a cited view (even one outside the proposed subset)
	// prohibit reusing the published index as a shortcut.
	for _, choice := range display {
		if !types.BindRuntimeMeasurementReceipt(&choice, c) {
			t.Fatal("missing current selector")
		}
		partial := cloneNativePresentationReceipt(full)
		partial.observeMeasurementViewDetails(*choice.BoundTable, true, false)
		if fallback := answerDocSeparatedNativeFactHandoff(ctx, partial); fallback.nativeViewsComplete() || !strings.Contains(fallback.text, "source indices [3 4]") {
			t.Fatal("partial publication acquired a compact group index")
		}
	}
	afterRaw, _ := json.Marshal(ctx.Mutable.AcceptedInvestigationNativeFactHandoff())
	if string(afterRaw) != string(original) || before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed stored handoff or causal projection")
	}
	t.Logf("two intact findings, %d charged bytes, %d omitted", len(body), omitted)
}

// A group fits by itself, but replacing two retained units with just one
// would lose context. No rebudgeting on nongrouped or unpublished rows.
func TestHMC447GroupPriorityDoesNotShrink(t *testing.T) {
	ref := types.InvestigationNativeRowReference{ObservationID: "sample", View: types.RuntimeMeasurementMembers, RowIndices: []int{0}}
	h := &types.InvestigationNativeFactHandoff{
		InterpretationRole: types.InvestigationIndependentAnalysis,
		InterpretationUnits: []types.InvestigationInterpretationUnit{
			{Text: strings.Repeat("a", 600), NativeRefs: []types.InvestigationNativeRowReference{ref}},
			{Text: strings.Repeat("b", 300)}, {Text: strings.Repeat("c", 300)},
		},
	}
	c := investigationNativeReferenceContext{Rows: [][]string{{"value"}}, UseLimit: "scope", requireCitedRows: true, publishedInRequest: true}
	c.RowGroups = []investigationRowGroup{{Role: "detail"}}
	contexts := map[int][]investigationNativeReferenceContext{0: {c}}
	published := investigationViewPublications{{"sample", ref.View}: true}
	facts := boundedInvestigationFactSources{"sample": true}
	set := bindPublishedInvestigationRows(h, contexts, facts, nil, published)
	_, body, ok := set.encodeRows([]int{0}, 500, 1800, true)
	if !ok || len(body) > 900 {
		t.Fatal("expected one published group to fit")
	}
	preview := investigationInterpretationPreview{shown: []int{1, 2}, unitBytes: []int{1200, 380, 380}, totalBytes: 1960, publishedBytes: 760, partial: true, text: "original"}
	header, got := extendInvestigationPreview(preview, h, contexts, facts, nil, published, 500, len(body))
	if header != "" || got.text != preview.text || !slices.Equal(got.shown, preview.shown) || got.publishedBytes != preview.publishedBytes {
		t.Fatal("shorter candidate displaced the original units")
	}
}
