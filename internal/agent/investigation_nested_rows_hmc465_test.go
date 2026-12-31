package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Replay the complete selector population from §464. Another request has
// the very same cells, but neither its address nor its publication counts.
func TestHMC465PublicNestedRowDelivery(t *testing.T) {
	raw := sealedInvestigationArgs(t, "CODRAX_HMC465_PCAP_LOG", "d3e0dceefcb22b8755eb7d053e94b8b5c82aa5f960bd6117ed1a18e623ec1853")
	ctx, results := packetRowPartitionContext(t,
		`{"source":"attached_trace","view":"packet_inventory","limit":10}`,
		`{"source":"attached_trace","view":"packet_tcp_handshakes","limit":64}`,
		`{"limit":64,"source":"attached_trace","view":"packet_tcp_first_byte"}`,
		`{"source":"attached_trace","view":"packet_inventory","limit":64}`,
		`{"packet_duration_unit":"ms","source":"attached_trace","view":"packet_tcp_handshakes"}`,
		`{"packet_duration_unit":"ms","source":"attached_trace","view":"packet_tcp_first_byte"}`,
		`{"source":"attached_trace","view":"packet_inventory"}`,
		`{"source":"attached_trace","view":"packet_tcp_handshakes"}`,
		`{"source":"attached_trace","view":"packet_tcp_first_byte"}`,
		`{"source":"attached_trace","view":"packet_flows","limit":64}`,
	)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FactFamilies = []types.RuntimeQuestionFactFamily{
		types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOccurrenceTime, types.RuntimeQuestionFactOtherObservedValue,
	}
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatal("could not bind original completion", err)
	}
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	bound, ok := types.BindInvestigationNativeFactHandoff(h, c)
	if !ok || len(bound) != 6 || len(h.InterpretationUnits) != 6 || len(investigationFactSources(ctx, bound)) != 0 {
		t.Fatal("actor changed raw view or narrative authority")
	}
	original, _ := json.Marshal(h)
	baseline := string(hmc218CausalProjection(t, ctx))
	p := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, p)
	got := answerDocSeparatedNativeFactHandoff(ctx, p)
	t.Logf("complete=%d/%d expanded=%d body=%d total=%d", got.completeViews, got.selectedViews, got.interpretationBytes, got.publishedInterpretationBytes, len(got.text))
	if !got.nativeViewsComplete() || got.publishedInterpretationBytes > 1800 {
		t.Fatal("missing publication or overspent original budget")
	}
	messages, _ := hmc377CaptureFirstRequest(t, ctx.ShallowClone())
	var prompt strings.Builder
	for _, m := range messages {
		prompt.WriteString(m.Content)
	}
	if !strings.Contains(prompt.String(), got.text) {
		t.Fatal("projection did not reach actual request")
	}
	for i, unit := range h.InterpretationUnits {
		visible := i >= 2 && i <= 4
		for _, part := range slices.Concat([]string{unit.Text}, unit.Boundaries, unit.SupportRefs) {
			encoded, _ := json.Marshal(part)
			if strings.Contains(got.text, string(encoded)) != visible {
				t.Errorf("incorrect whole-unit delivery at %d", i)
			}
		}
	}
	id := results[5].Observations[0].ID
	if id == results[2].Observations[0].ID || strings.Contains(got.text, results[2].Observations[0].ID) || !strings.Contains(got.text, id) {
		t.Error("wrong or missing selector for the nested citations")
	}
	for _, token := range []string{
		`[0,"summary",[0]]`, `[0,"members",[0,6,13,16]]`, `[0,"members",[6]]`, `[0,"members",[13,16]]`,
		"3 of 6 declared units shown whole (source indices [2 3 4])", "2.0=1/1 2.1=4/23 3.0=1/23 4.0=2/23",
		"omitted indices [0 1 5]", "not additive",
	} {
		if !strings.Contains(got.text, token) {
			t.Errorf("missing address or limitation: %s", token)
		}
	}
	for _, view := range []types.RuntimeMeasurementView{types.RuntimeMeasurementSummary, types.RuntimeMeasurementMembers} {
		for _, rows := range []bool{true, false} {
			partial := cloneNativePresentationReceipt(p)
			for _, r := range bound {
				if r.ObservationID == id && r.View == view {
					partial.observeMeasurementViewDetails(*r.BoundTable, rows, !rows)
				}
			}
			if limited := answerDocSeparatedNativeFactHandoff(ctx, partial); limited.completeViews != 5 || limited.publishedInterpretationBytes != 0 {
				t.Fatal("sibling or partial publication supplied the missing rows or notes")
			}
		}
	}
	current, _ := json.Marshal(ctx.Mutable.AcceptedInvestigationNativeFactHandoff())
	if string(current) != string(original) || string(hmc218CausalProjection(t, ctx)) != baseline {
		t.Fatal("changed accepted handoff or causal projection")
	}
}

// The summary and the containing citation must belong to the same unit
// and selector. Neither the order of findings nor row order defines rank.
func TestHMC465NestedRowCoverage(t *testing.T) {
	const summary, detail = types.RuntimeMeasurementSummary, types.RuntimeMeasurementTimeline
	for _, tc := range []string{
		"exact", "short", "no_summary", "summary_elsewhere", "sibling_summary", "partial_summary", "other_view",
		"outside_parent", "intersecting_children", "second_parent", "alias_in_unit", "duplicate_index",
		"stale_summary", "stale_details", "wrong_size", "grouped", "oversized", "filtered", "causal", "other_table_short", "prior_parent",
	} {
		t.Run(tc, func(t *testing.T) {
			h := &types.InvestigationNativeFactHandoff{InterpretationRole: types.InvestigationIndependentAnalysis}
			for _, name := range []string{"first", "shown", "other", "overview", "second"} {
				h.InterpretationUnits = append(h.InterpretationUnits, types.InvestigationInterpretationUnit{
					Text: name, Boundaries: []string{"scope " + name}, SupportRefs: []string{"advice " + name},
				})
			}
			contexts := map[int][]investigationNativeReferenceContext{}
			pub := investigationViewPublications{}
			cite := func(i int, id string, view types.RuntimeMeasurementView, size int, indices ...int) {
				u := &h.InterpretationUnits[i]
				u.NativeRefs = append(u.NativeRefs, types.InvestigationNativeRowReference{ObservationID: id, View: view, RowIndices: indices})
				contexts[i] = append(contexts[i], investigationNativeReferenceContext{
					retainedRowCount: size, publishedInRequest: true, requireCitedRows: true, UseLimit: "Limited.", Rows: make([][]string, len(indices)),
				})
				pub[investigationOfferedView{id, view}] = true
			}
			const id = "source A"
			size := 8
			if tc == "oversized" {
				size = types.MaxInvestigationNativeRowIndices + 1
			}
			cite(0, id, detail, size, 5)
			cite(3, id, detail, size, 6, 5, 4, 2)
			cite(4, id, detail, size, 2, 6)
			switch tc {
			case "no_summary":
			case "summary_elsewhere":
				cite(0, id, summary, 1, 0)
			case "sibling_summary":
				cite(3, "source B", summary, 1, 0)
			case "partial_summary":
				cite(3, id, summary, 2, 0)
			case "other_view":
				cite(3, id, types.RuntimeMeasurementDistribution, 1, 0)
			default:
				cite(3, id, summary, 1, 0)
			}
			preview := investigationInterpretationPreview{
				partial: true, text: "prior", shown: []int{1}, unitBytes: []int{900, 100, 2000, 1100, 900}, totalBytes: 5000, publishedBytes: 100,
			}
			facts := boundedInvestigationFactSources{}
			switch tc {
			case "outside_parent":
				h.InterpretationUnits[4].NativeRefs[0].RowIndices[1] = 7
			case "intersecting_children":
				h.InterpretationUnits[4].NativeRefs[0].RowIndices[1] = 5
			case "second_parent":
				cite(2, id, detail, size, 2, 4, 5, 6)
			case "alias_in_unit":
				cite(3, id, detail, size, 4)
			case "duplicate_index":
				h.InterpretationUnits[3].NativeRefs[0].RowIndices[2] = 5
			case "stale_summary":
				contexts[3][1].publishedInRequest = false
			case "stale_details":
				delete(pub, investigationOfferedView{id, detail})
			case "wrong_size":
				contexts[4][0].retainedRowCount++
			case "grouped":
				contexts[0][0].RowGroups = []investigationRowGroup{{Role: "detail"}}
			case "filtered":
				preview.sanitized = true
			case "causal":
				facts = nil
			case "other_table_short":
				// The same parent is also a complete operand in another
				// view. Its ordinary whole+detail proposal fits without
				// the children; it must not bypass their group budget.
				cite(3, "source B", types.RuntimeMeasurementDistribution, 2, 1, 0)
				cite(2, "source B", types.RuntimeMeasurementDistribution, 2, 0)
			case "prior_parent":
				// Re-encoding an already expanded finding also borrows
				// published rows, even if the new proposal is unrelated.
				preview.shown, preview.publishedBytes = []int{3}, 1100
				cite(1, "source B", types.RuntimeMeasurementDistribution, 2, 1, 0)
				cite(2, "source B", types.RuntimeMeasurementDistribution, 2, 0)
			}
			want := []int{0, 1, 3, 4}
			if tc == "prior_parent" {
				want = []int{0, 3, 4}
			}
			var fields [][]any
			for _, i := range want {
				u := h.InterpretationUnits[i]
				fields = append(fields, []any{u.Text, u.SupportRefs, u.Boundaries})
			}
			body, _ := json.Marshal(fields)
			budget := len(body)
			if tc == "short" || tc == "other_table_short" || tc == "prior_parent" {
				budget--
			}
			const heading = 552
			head, got := extendInvestigationPreview(preview, h, contexts, facts, nil, pub, heading, budget)
			if tc != "exact" {
				if head != "" || got.text != preview.text || !slices.Equal(got.shown, preview.shown) {
					t.Fatalf("ineligible group displaced original findings: %v", got.shown)
				}
				return
			}
			limit := heading + len(investigationOmissionNotice("declared units", 5, preview.shown, 4900)) + budget
			if len(head) > heading || len(head)+len(got.text) > limit || got.publishedBytes != budget ||
				!got.partial || !slices.Equal(got.shown, want) || !strings.HasPrefix(got.text, string(body)) ||
				!strings.Contains(got.text, "2000 bytes omitted.") || !strings.Contains(got.text, "0.0=1/8 3.0=4/8 3.1=1/1 4.0=2/8") ||
				!strings.Contains(head, `[0,"timeline",[6,5,4,2]]`) || !strings.Contains(head, `[0,"timeline",[2,6]]`) {
				t.Fatalf("missing parent, limits, prior finding, or budget: %s %s", head, got.text)
			}
		})
	}
}
