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

func TestHMC448GroupPublicAddressedCompetition(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	group, totals := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	events, starts := hmc364RefsFor(t, ctx, "io_activity", types.RuntimeMeasurementSummary)
	individual, depth := hmc364RefsFor(t, ctx, "io_inflight", types.RuntimeMeasurementSummary)
	totals[0].RowIndices = []int{0, 1, 2, 3, 4}
	// Public five-unit replay: preserve each field's byte cost and exact
	// source reuse, including a subtotal and repeated summary rows.
	units := []types.InvestigationInterpretationUnit{
		{NativeRefs: totals},
		{NativeRefs: []types.InvestigationNativeRowReference{starts[3], starts[0]}},
		{NativeRefs: []types.InvestigationNativeRowReference{depth[0]}},
		{NativeRefs: []types.InvestigationNativeRowReference{starts[0]}},
		{NativeRefs: []types.InvestigationNativeRowReference{depth[0]}},
	}
	for i, sizes := range [][]int{{592, 78, 86}, {337, 64, 83}, {425, 117, 78}, {394, 96, 80}, {365, 99, 61}} {
		units[i].Text = strings.Repeat(string(rune('a'+i)), sizes[0])
		for j, n := range sizes[1:] {
			units[i].Boundaries = append(units[i].Boundaries, strings.Repeat(string(rune('A'+3*i+j)), n))
		}
	}
	selected := append(append(group, individual...), events[3], events[0], events[1])
	raw, _ := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Facts ready.", "native_fact_handoff": map[string]any{
		"runtime_measurements": selected, "interpretation_role": "independent_analysis", "interpretation_units": units,
	}})
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatalf("public completion: %v %s", err, done.Summary)
	}
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	contexts := investigationNativeReferenceContexts(h, c)
	expanded := previewInvestigationInterpretationWithReferenceContexts(h, 1800, sanitizePriorDraftForSummary, true, contexts)
	full := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, full)
	got := answerDocSeparatedNativeFactHandoff(ctx, full)
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	omitted := expanded.unitBytes[2] + expanded.unitBytes[3] + expanded.unitBytes[4]
	want := fmt.Sprintf("2 of 5 declared units shown whole (source indices [0 1]); %d bytes omitted.", omitted)
	if !got.nativeViewsComplete() || !strings.Contains(msg, got.text) || !strings.Contains(got.text, want) {
		_, tail, _ := strings.Cut(got.text, "Interpretation is partial:")
		t.Fatalf("expected %s; got %.145s", want, tail)
	}
	_, section, _ := strings.Cut(got.text, investigationIndexHeading)
	head, after, _ := strings.Cut(section, "observation_ids=")
	ids, after, _ := strings.Cut(after, "\n\n")
	body, _, _ := strings.Cut(after, "\n")
	var sources []string
	var data struct{ Units []json.RawMessage }
	if json.Unmarshal([]byte(ids), &sources) != nil || !slices.Equal(sources, []string{group[0].ObservationID, events[3].ObservationID, events[0].ObservationID}) ||
		json.Unmarshal([]byte(body), &data) != nil || len(data.Units) != 2 || got.publishedInterpretationBytes != len(body) || len(body) > 1800 ||
		!strings.Contains(head, "0.0 detail=4/4 subtotal=1/1") || !strings.Contains(body, investigationIndexLimits) {
		t.Fatalf("lost addresses, permission, citation or budget: %s %d", head, len(body))
	}
	_, scope, _ := strings.Cut(head, "scope_by_source=")
	line, _, _ := strings.Cut(scope, "\n")
	var labels map[int]string
	if json.Unmarshal([]byte(line), &labels) != nil || len(labels) != 2 || labels[1] != contexts[1][0].Label || labels[2] != contexts[1][1].Label {
		t.Fatalf("lost or misassigned single-group scopes: %s", head)
	}
	for i, unit := range units {
		for _, part := range append([]string{unit.Text}, unit.Boundaries...) {
			if strings.Contains(got.text, part) != (i < 2) {
				t.Fatalf("split unit %d", i)
			}
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed causal projection")
	}
	// Even an omitted reference depends on its original notes.
	missing := individual[0]
	if !types.BindRuntimeMeasurementReceipt(&missing, c) {
		t.Fatal("unbound omitted reference")
	}
	partial := cloneNativePresentationReceipt(full)
	partial.observeMeasurementViewDetails(*missing.BoundTable, true, false)
	if fallback := answerDocSeparatedNativeFactHandoff(ctx, partial); fallback.nativeViewsComplete() || strings.Contains(fallback.text, want) {
		t.Fatal("unpublished notes allowed rebudgeting")
	}
}

func TestHMC448GroupCoverageRequiresStrictImprovement(t *testing.T) {
	var set publishedInvestigationRows
	set.contexts = map[int][]investigationNativeReferenceContext{}
	for i, indices := range [][]int{{0}, {0}, {0, 1}, {0, 1, 2}} {
		ref := types.InvestigationNativeRowReference{ObservationID: "obs", View: types.RuntimeMeasurementSummary, RowIndices: indices}
		c := investigationNativeReferenceContext{publishedInRequest: true}
		if i >= 2 {
			ref.View = types.RuntimeMeasurementDistribution
			c.RowGroups = make([]investigationRowGroup, len(indices))
		}
		set.units = append(set.units, types.InvestigationInterpretationUnit{NativeRefs: []types.InvestigationNativeRowReference{ref}})
		set.contexts[i] = []investigationNativeReferenceContext{c}
	}
	set.units = append(set.units, types.InvestigationInterpretationUnit{})
	current := set.coverage([]int{0, 1})
	if len(current.rows) != 1 || current.addressed != 2 {
		t.Fatal("repeated address was counted twice or finding dropped")
	}
	more := set.coverage([]int{0, 2})
	if len(more.rows) != 3 || !more.improves(current) || more.improves(more) ||
		set.coverage([]int{3, 4}).improves(current) || more.improves(set.coverage([]int{0, 1, 4})) {
		t.Fatal("tie, cross-view identity, addressed or whole count broken")
	}
}
