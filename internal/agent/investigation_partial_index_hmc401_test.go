package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC401PartialPublishedFindings(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	total, detail := refs[0], refs[0]
	total.RowIndices, detail.RowIndices = []int{4, 0}, []int{0, 4}
	units := []types.InvestigationInterpretationUnit{
		{Text: "零头不能单独交付", Boundaries: []string{strings.Repeat("限", 700)}, NativeRefs: refs},
		{Text: "核对小计与其中的明细。", NativeRefs: []types.InvestigationNativeRowReference{total}, Boundaries: []string{"在途不能确认或排除设备排队。"}},
		{Text: "核对明细的计数口径。", NativeRefs: []types.InvestigationNativeRowReference{detail}},
		{Text: "仍需独立核实调用方。", SupportRefs: []string{"source.go:9"}},
	}
	raw, err := json.Marshal(map[string]any{"reason": "Ready.", "confidence": "high", "result_kind": "resolved", "native_fact_handoff": map[string]any{
		"runtime_measurements": sel, "interpretation_role": "independent_analysis", "interpretation_units": units,
	}})
	if err != nil {
		t.Fatal(err)
	}
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatalf("public completion: %v %s", err, done.Summary)
	}
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	contexts := investigationNativeReferenceContexts(h, c)
	first := *h
	first.InterpretationUnits = h.InterpretationUnits[:1]
	omitted := previewInvestigationInterpretationWithReferenceContexts(&first, 1800, sanitizePriorDraftForSummary, true, contexts).totalBytes
	full := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, full)
	p := answerDocSeparatedNativeFactHandoff(ctx, full)
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	disclosure := fmt.Sprintf("Interpretation is partial: 3 of 4 declared units shown whole (source indices [1 2 3]); %d bytes omitted.", omitted)
	if !strings.Contains(p.text, disclosure) || !strings.Contains(msg, disclosure) {
		_, tail, _ := strings.Cut(p.text, "Interpretation is partial:")
		t.Fatalf("expected %s got %.170s", disclosure, tail)
	}
	if !p.nativeViewsComplete() || p.publishedInterpretationBytes > 1800 || strings.Contains(p.text, units[0].Text) || strings.Contains(p.text, "限限") {
		t.Fatal("over budget or split unit")
	}
	pos := -1
	for i := 1; i < len(units); i++ {
		addresses := [][]any{}
		for j, ref := range units[i].NativeRefs {
			addresses = append(addresses, []any{0, ref.View, ref.RowIndices, contexts[i][j].investigationGroupOwnership})
		}
		want := []any{i, addresses, units[i].Text}
		if len(units[i].Boundaries) != 0 || len(units[i].SupportRefs) != 0 {
			want = append(want, units[i].Boundaries, units[i].SupportRefs)
		}
		entry, _ := json.Marshal(want)
		next := strings.Index(msg, string(entry))
		if next <= pos {
			t.Fatalf("lost original unit, order, group, or limits: %s", entry)
		}
		pos = next
	}
	if !types.BindRuntimeMeasurementReceipt(&sel[0], c) {
		t.Fatal("unbound")
	}
	for _, rows := range []bool{true, false} {
		incomplete := cloneNativePresentationReceipt(full)
		incomplete.observeMeasurementViewDetails(*sel[0].BoundTable, rows, !rows)
		got := answerDocSeparatedNativeFactHandoff(ctx, incomplete)
		if !strings.Contains(got.text, "1 of 4 declared units shown whole (source indices [2])") || got.nativeViewsComplete() {
			t.Fatal("incomplete publication acquired a compact index")
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("causal projection changed")
	}
	t.Logf("%s %d charged bytes", disclosure, p.publishedInterpretationBytes)
}

func TestHMC401PartialIndexOriginalOrdinals(t *testing.T) {
	refs := []types.InvestigationNativeRowReference{{ObservationID: "source", View: types.RuntimeMeasurementSummary, RowIndices: []int{0}}}
	units := []types.InvestigationInterpretationUnit{
		{Text: "zero", NativeRefs: refs},
		{Text: "one", NativeRefs: refs},
		{Text: "two", NativeRefs: refs},
	}
	c := []investigationNativeReferenceContext{{Rows: [][]string{{"cell"}}, UseLimit: "summary only", requireCitedRows: true}}
	set := publishedInvestigationRows{units: units, contexts: map[int][]investigationNativeReferenceContext{0: c, 1: c, 2: c}}
	header, body, ok := set.encode([]int{0, 2}, 520, 29)
	if !ok || body != `[["zero",null],["two",null]]` || !strings.Contains(header, "source_indices=[0,2]\n") {
		t.Fatal("columnar encoding lost original source indices", header, body)
	}
	for _, delta := range [][2]int{{-1, 0}, {0, -1}} {
		if _, _, ok := set.encode([]int{0, 2}, len(header)+delta[0], len(body)+delta[1]); ok {
			t.Fatal("overspent header or body")
		}
	}
}
