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

// Replay §460's selectors and byte sizes through the public producer and
// actual first finalizer request. The sibling query has the same 23 rows.
func TestHMC461RealPacketWholeAndExceptions(t *testing.T) {
	ctx, results := packetRowPartitionContext(t,
		`{"view":"packet_inventory","source":"attached_trace"}`,
		`{"view":"packet_tcp_handshakes","source":"attached_trace"}`,
		`{"view":"packet_tcp_first_byte","source":"attached_trace","limit":64}`,
		`{"view":"packet_tcp_first_byte","source":"attached_trace"}`,
	)
	id := func(i int) string { return results[i].Observations[0].ID }
	const summary, members = types.RuntimeMeasurementSummary, types.RuntimeMeasurementMembers
	sel := []types.AnswerRuntimeMeasurementReceipt{
		{ObservationID: id(0), View: summary}, {ObservationID: id(0), View: types.RuntimeMeasurementDistribution},
		{ObservationID: id(1), View: summary}, {ObservationID: id(1), View: members},
		{ObservationID: id(3), View: summary}, {ObservationID: id(3), View: members},
	}
	ref := func(i int, rows ...int) types.InvestigationNativeRowReference {
		return types.InvestigationNativeRowReference{ObservationID: sel[i].ObservationID, View: sel[i].View, RowIndices: rows}
	}
	all := make([]int, 23)
	for i := range all {
		all[i] = i
	}
	units := []types.InvestigationInterpretationUnit{
		{NativeRefs: []types.InvestigationNativeRowReference{ref(0, 0), ref(1, 0, 1, 2)}},
		{NativeRefs: []types.InvestigationNativeRowReference{ref(2, 0), ref(4, 0)}},
		{NativeRefs: []types.InvestigationNativeRowReference{ref(5, all...)}},
		{NativeRefs: []types.InvestigationNativeRowReference{ref(5, 13, 16)}},
		{},
	}
	for i, size := range []int{229, 214, 280, 333, 240} {
		pre := fmt.Sprintf("观察 %d. ", i)
		units[i].Text = pre + strings.Repeat("x", size-len(pre))
	}
	raw, err := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Measured rows.", "native_fact_handoff": map[string]any{
		"runtime_measurements": sel, "interpretation_role": "independent_analysis", "interpretation_units": units,
	}})
	if err != nil {
		t.Fatal(err)
	}
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatal(err, done.Summary)
	}
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	before := string(hmc218CausalProjection(t, ctx))
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	bound, ok := types.BindInvestigationNativeFactHandoff(h, contract)
	if !ok || len(bound) != len(sel) || len(investigationFactSources(ctx, bound)) != 0 {
		t.Fatal("expected current raw measurements, not native facts")
	}
	p := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, p)
	got := answerDocSeparatedNativeFactHandoff(ctx, p)
	messages, _ := hmc377CaptureFirstRequest(t, ctx.ShallowClone())
	var prompt strings.Builder
	for _, m := range messages {
		prompt.WriteString(m.Content)
	}
	if !got.nativeViewsComplete() || got.publishedInterpretationBytes > 1800 || !strings.Contains(prompt.String(), got.text) {
		t.Fatalf("publication=%d/%d, body=%d; check actual prompt", got.completeViews, got.selectedViews, got.publishedInterpretationBytes)
	}
	for i, u := range units {
		if !strings.Contains(got.text, u.Text) {
			t.Errorf("missing unit %d in actual first request, body=%d", i, got.publishedInterpretationBytes)
		}
	}
	ids, _ := json.Marshal([]string{id(0), id(1), id(3)})
	if !strings.Contains(got.text, "observation_ids="+string(ids)) || !strings.Contains(got.text, investigationIndexLimits) {
		t.Error("missing exact offered sources or advisory limits")
	}
	for _, i := range []int{2, 3} {
		row, _ := json.Marshal([]any{i, [][]any{{2, members, units[i].NativeRefs[0].RowIndices}}, units[i].Text})
		if !strings.Contains(got.text, string(row)) {
			t.Errorf("lost independent source/row linkage for unit %d", i)
		}
	}
	// An expanded finding carrying its own row context may already fit.
	// Withhold the publication receipt and require exactly that baseline.
	standalone := answerDocSeparatedNativeFactHandoff(ctx, nil)
	baseline, _, _ := strings.Cut(standalone.text, "Native reference publication:")
	for _, rows := range []bool{true, false} {
		partial := cloneNativePresentationReceipt(p)
		for _, r := range bound {
			if r.ObservationID == id(3) && r.View == members {
				partial.observeMeasurementViewDetails(*r.BoundTable, rows, !rows)
			}
		}
		limited := answerDocSeparatedNativeFactHandoff(ctx, partial)
		body, _, _ := strings.Cut(limited.text, "Native reference publication:")
		if limited.completeViews != 5 || body != baseline || strings.Contains(body, "observation_ids=") {
			t.Fatal("sibling selector lent publication to missing rows or notes")
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) || !slices.Equal(h.InterpretationUnits[3].NativeRefs[0].RowIndices, []int{13, 16}) {
		t.Fatal("presentation changed evidence or original addresses")
	}
	t.Logf("published bytes=%d", got.publishedInterpretationBytes)
}

func TestHMC461PublishedDictionaryBudget(t *testing.T) {
	h := &types.InvestigationNativeFactHandoff{InterpretationRole: types.InvestigationIndependentAnalysis}
	contexts := map[int][]investigationNativeReferenceContext{}
	published := investigationViewPublications{}
	for i, prefix := range []string{"a", "b", "c"} {
		id := strings.Repeat(prefix, 104)
		ref := types.InvestigationNativeRowReference{ObservationID: id, View: types.RuntimeMeasurementSummary, RowIndices: []int{0}}
		published[investigationOfferedView{id, ref.View}] = true
		contexts[i] = []investigationNativeReferenceContext{{Rows: [][]string{{"1"}}, retainedRowCount: 1, publishedInRequest: true, requireCitedRows: true, UseLimit: "Review separately."}}
		h.InterpretationUnits = append(h.InterpretationUnits, types.InvestigationInterpretationUnit{
			Text: strings.Repeat("量", 150), NativeRefs: []types.InvestigationNativeRowReference{ref}, Boundaries: []string{"limit"}, SupportRefs: []string{"proposed"},
		})
	}
	index := func(facts boundedInvestigationFactSources, head, body int) (string, string, bool) {
		return investigationPublishedRowIndex(h, contexts, facts, nil, published, head, body)
	}
	facts := boundedInvestigationFactSources{}
	header, body, ok := index(facts, 552, 1800)
	if !ok || !strings.Contains(header, strings.Repeat("c", 104)) || strings.Contains(header, "量") ||
		!strings.Contains(body, investigationIndexLimits) || strings.Count(body, `["limit"],["proposed"]`) != 3 || strings.Count(body, "量") != 3*150 {
		t.Fatal("dictionary, advisory limits and complete findings do not fit")
	}
	if _, _, ok := index(nil, 552, 1800); ok {
		t.Fatal("bounded dictionary reuse crossed scope")
	}
	for _, delta := range [][2]int{{0, 0}, {-1, 0}, {0, -1}} {
		_, _, ok := index(facts, len(header)+delta[0], len(body)+delta[1])
		if ok != (delta == [2]int{}) {
			t.Fatalf("incorrect header or body budget at %v", delta)
		}
	}
}

// When the full handoff cannot fit, don't import a subset in place of its
// table-wide context, or silently withdraw an already visible finding.
func TestHMC461TableAndSubsetShareOnlyPublishedRows(t *testing.T) {
	const view = types.RuntimeMeasurementDistribution
	for _, tc := range []string{"reordered", "other_id", "other_view", "wrong_size", "two_subsets", "two_whole", "out_of_range", "duplicate", "stale", "causal", "sanitized", "short"} {
		t.Run(tc, func(t *testing.T) {
			h := &types.InvestigationNativeFactHandoff{InterpretationRole: types.InvestigationIndependentAnalysis}
			ctx := map[int][]investigationNativeReferenceContext{}
			published := investigationViewPublications{}
			for i, rows := range [][]int{{2, 0}, {2, 1, 0}} {
				c := investigationNativeReferenceContext{retainedRowCount: 3, publishedInRequest: true, requireCitedRows: true, UseLimit: "Not causal."}
				ref := types.InvestigationNativeRowReference{ObservationID: "table", View: view, RowIndices: rows}
				if i == 0 {
					switch tc {
					case "other_id":
						ref.ObservationID = "sibling"
					case "other_view":
						ref.View = types.RuntimeMeasurementMembers
					case "wrong_size":
						c.retainedRowCount++
					case "two_whole":
						ref.RowIndices = append(rows, 1)
					case "out_of_range":
						ref.RowIndices[0] = 3
					case "duplicate":
						ref.RowIndices[0] = 0
					case "stale":
						c.publishedInRequest = false
					}
				} else if tc == "two_subsets" {
					ref.RowIndices = rows[1:]
				}
				c.Rows = make([][]string, len(ref.RowIndices))
				ctx[i] = []investigationNativeReferenceContext{c}
				published[investigationOfferedView{ref.ObservationID, ref.View}] = true
				h.InterpretationUnits = append(h.InterpretationUnits, types.InvestigationInterpretationUnit{
					Text: fmt.Sprintf("finding %d", i), Boundaries: []string{"limited"}, SupportRefs: []string{"proposed"}, NativeRefs: []types.InvestigationNativeRowReference{ref},
				})
			}
			h.InterpretationUnits = append(h.InterpretationUnits, types.InvestigationInterpretationUnit{Text: "visible"}, types.InvestigationInterpretationUnit{Text: strings.Repeat("z", 2000)})
			facts := boundedInvestigationFactSources{}
			if tc == "causal" {
				facts = nil
			}
			p := investigationInterpretationPreview{partial: true, text: "visible", shown: []int{2}, unitBytes: []int{1000, 1200, 100, 2100}, totalBytes: 4400, publishedBytes: 100, sanitized: tc == "sanitized"}
			body, _ := json.Marshal([][]any{
				{"finding 0", []string{"proposed"}, []string{"limited"}},
				{"finding 1", []string{"proposed"}, []string{"limited"}},
				{"visible", nil},
			})
			budget := len(body)
			if tc == "short" {
				budget--
			}
			head, got := extendInvestigationPreview(p, h, ctx, facts, nil, published, 530, budget)
			if tc != "reordered" {
				if head != "" || got.text != p.text {
					t.Fatalf("ineligible extension: %s", got.text)
				}
				return
			}
			if !got.partial || !slices.Equal(got.shown, []int{0, 1, 2}) || got.publishedBytes != len(body) || !strings.HasPrefix(got.text, string(body)) || !strings.Contains(got.text, "2100 bytes omitted") ||
				!strings.Contains(head, `unit_refs=[[[0,"distribution",[2,0]]],[[0,"distribution",[2,1,0]]],[]]`) {
				t.Fatalf("lost original coordinates, limits or disclosure: %s %s", head, got.text)
			}
		})
	}
}
