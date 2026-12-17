package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A comparison of two layers can have several independent findings. Each
// still needs both member identities and the original detail/subtotal rows.
func TestHMC400RepeatedGroupReferences(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, members := hmc364RefsFor(t, ctx, "io_inflight", types.RuntimeMeasurementMembers)
	groups, totals := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	sel = append(sel[:2:2], groups[0])
	subtotal := totals[0]
	subtotal.RowIndices = []int{4, 0}
	detail := subtotal
	detail.RowIndices = []int{0, 4}
	units := []types.InvestigationInterpretationUnit{
		{Text: "分别比对两组的成员和各自的小计。", NativeRefs: []types.InvestigationNativeRowReference{members[0], members[1], subtotal}},
		{Text: "比较请求在途区间在窗口内的交叠。", NativeRefs: []types.InvestigationNativeRowReference{members[1], members[0], subtotal}, Boundaries: []string{"不能推出设备排队时间。"}},
		{Text: "比较各层的发起和结束计数。", NativeRefs: []types.InvestigationNativeRowReference{subtotal, members[0], members[1]}, SupportRefs: []string{"related.go:42"}},
		{Text: "读操作明细与小计应分开。", NativeRefs: []types.InvestigationNativeRowReference{detail, members[1], members[0]}},
		{Text: "业务侧仍需核实请求来源。", SupportRefs: []string{"caller.go:23"}},
	}
	raw, err := json.Marshal(map[string]any{"reason": "Native facts are ready.", "confidence": "high", "result_kind": "resolved", "native_fact_handoff": map[string]any{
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
	for _, unit := range units {
		if !strings.Contains(msg, unit.Text) {
			_, tail, _ := strings.Cut(msg, "Interpretation is partial:")
			t.Fatalf("lost finding %q, preview: %.190s", unit.Text, tail)
		}
	}
	_, tail, _ := strings.Cut(msg, "observation_ids=")
	ids, tail, _ := strings.Cut(tail, "\n\n")
	body, _, _ := strings.Cut(tail, "\n")
	var sources []string
	var index struct {
		Refs  [][]json.RawMessage
		Units [][]json.RawMessage
	}
	if json.Unmarshal([]byte(ids), &sources) != nil || json.Unmarshal([]byte(body), &index) != nil || len(body) > 1800 || len(index.Refs) != 4 || len(index.Units) != len(units) {
		t.Fatalf("missing or overspent reference dictionary: %d bytes, %d sources, %d refs, %d units", len(body), len(sources), len(index.Refs), len(index.Units))
	}
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	contexts := investigationNativeReferenceContexts(h, c)
	for i, unit := range units {
		entry := index.Units[i]
		var refs []int
		if len(entry) < 3 || json.Unmarshal(entry[1], &refs) != nil || len(refs) != len(unit.NativeRefs) {
			t.Fatalf("lost operand in unit %d", i)
		}
		want := []any{i, refs, unit.Text}
		if len(unit.Boundaries) > 0 || len(unit.SupportRefs) > 0 {
			want = append(want, unit.Boundaries, unit.SupportRefs)
		}
		expected, _ := json.Marshal(want)
		got, _ := json.Marshal(entry)
		if string(got) != string(expected) {
			t.Fatalf("changed advisory fields: %s want %s", got, expected)
		}
		for j, r := range unit.NativeRefs {
			want, _ := json.Marshal([]any{slices.Index(sources, r.ObservationID), r.View, r.RowIndices, contexts[i][j].investigationGroupOwnership})
			got, _ := json.Marshal(index.Refs[refs[j]])
			if !slices.Contains(sources, r.ObservationID) || string(got) != string(want) {
				t.Fatalf("misbound source, row order or group in %d/%d: %s want %s", i, j, got, want)
			}
		}
	}
	full := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, full)
	projection := answerDocSeparatedNativeFactHandoff(ctx, full)
	if !projection.nativeViewsComplete() || projection.publishedInterpretationBytes > 1800 || !strings.Contains(projection.text, body) {
		t.Fatal("missing publication or budget violation")
	}
	t.Logf("retained %d findings, %d distinct addresses, %d charged bytes", len(index.Units), len(index.Refs), projection.publishedInterpretationBytes)
	// The budget includes any source dictionary carried in the body.
	published := investigationViewPublications{}
	for _, s := range sel {
		published[investigationOfferedView{s.ObservationID, s.View}] = true
	}
	header, payload, ok := investigationPublishedRowIndex(h, contexts, nil, nil, published, 520, 1800)
	if !ok || !strings.HasSuffix(payload, body) {
		t.Fatal("could not reproduce the public encoding")
	}
	for _, delta := range [][2]int{{-1, 0}, {0, -1}} {
		if a, b, ok := investigationPublishedRowIndex(h, contexts, nil, nil, published, len(header)+delta[0], len(payload)+delta[1]); ok || a != "" || b != "" {
			t.Fatal("indexed units were split or overspent")
		}
	}
	if !types.BindRuntimeMeasurementReceipt(&sel[0], c) {
		t.Fatal("unbound member")
	}
	for _, rowsComplete := range []bool{true, false} {
		partial := cloneNativePresentationReceipt(full)
		partial.observeMeasurementViewDetails(*sel[0].BoundTable, rowsComplete, !rowsComplete)
		got := answerDocSeparatedNativeFactHandoff(ctx, partial)
		if got.nativeViewsComplete() || !strings.Contains(got.text, "1 of 5 declared units shown whole (source indices [4])") {
			t.Fatal("incomplete operand certified a comparison")
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed trace causal projection")
	}
}
