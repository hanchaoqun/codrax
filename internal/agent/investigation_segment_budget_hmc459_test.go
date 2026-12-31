package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Reproduce the public six-unit handoff with the original byte sizes, not
// prior interpretations or saved credentials. Inspect the actual request.
func TestHMC459RealPacketSegmentDelivery(t *testing.T) {
	ctx, results := packetRowPartitionContext(t,
		`{"view":"packet_inventory","source":"attached_trace","limit":32}`,
		`{"view":"packet_tcp_overlaps","source":"attached_trace","limit":64}`,
		`{"view":"packet_tcp_handshakes","source":"attached_trace","limit":64}`,
	)
	id := results[1].Observations[0].ID
	query := &tool.TraceQuery{}
	schemas := (&explorerEvaluator{}).FilterToolSchemas(ctx, []llm.ToolSchema{{Name: query.Name(), Description: query.Description(), Parameters: query.Parameters()}})
	if len(schemas) != 1 || !strings.Contains(string(schemas[0].Parameters), `"packet_duration_unit"`) {
		t.Fatal("explorer lost the producer's display unit selection")
	}
	rows := func(start, end int) []int {
		out := make([]int, end-start)
		for i := range out {
			out[i] = start + i
		}
		return out
	}
	var sel []types.AnswerRuntimeMeasurementReceipt
	ref := func(n int, v types.RuntimeMeasurementView, start, end int) types.InvestigationNativeRowReference {
		key := results[n].Observations[0].ID
		if !slices.ContainsFunc(sel, func(s types.AnswerRuntimeMeasurementReceipt) bool { return s.ObservationID == key && s.View == v }) {
			sel = append(sel, types.AnswerRuntimeMeasurementReceipt{ObservationID: key, View: v})
		}
		return types.InvestigationNativeRowReference{ObservationID: key, View: v, RowIndices: rows(start, end)}
	}
	const summary, members = types.RuntimeMeasurementSummary, types.RuntimeMeasurementMembers
	var units []types.InvestigationInterpretationUnit
	unit := func(size int, refs ...types.InvestigationNativeRowReference) {
		pre := fmt.Sprintf("Observation %d. ", len(units))
		limit := fmt.Sprintf("Limit for finding %d.", len(units))
		units = append(units, types.InvestigationInterpretationUnit{Text: pre + strings.Repeat("x", size-len(limit)-len(pre)), Boundaries: []string{limit}, NativeRefs: refs})
	}
	unit(371, ref(0, summary, 0, 1), ref(0, types.RuntimeMeasurementDistribution, 0, 7))
	unit(271, ref(1, summary, 0, 1))
	unit(333, ref(1, members, 0, 32))
	unit(291, ref(1, members, 32, 35))
	unit(412, ref(2, summary, 0, 1), ref(2, members, 0, 23))
	unit(678, ref(1, summary, 0, 1))
	raw, err := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Measured rows.", "native_fact_handoff": map[string]any{"runtime_measurements": sel, "interpretation_role": "independent_analysis", "interpretation_units": units}})
	if err != nil {
		t.Fatal(err)
	}
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatalf("%s %v", done.Summary, err)
	}
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	bound, ok := types.BindInvestigationNativeFactHandoff(h, c)
	if !ok || len(bound) != 6 || len(investigationFactSources(ctx, bound)) != 0 {
		t.Fatal("raw table acquired native fact authority")
	}
	before := string(hmc218CausalProjection(t, ctx))
	p := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, p)
	projection := answerDocSeparatedNativeFactHandoff(ctx, p)
	if projection.publishedInterpretationBytes > 1800 || !projection.nativeViewsComplete() {
		t.Fatalf("invalid budget or publication: %d %d", projection.publishedInterpretationBytes, projection.completeViews)
	}
	messages, _ := hmc377CaptureFirstRequest(t, ctx.ShallowClone())
	var prompt strings.Builder
	for _, m := range messages {
		prompt.WriteString(m.Content)
	}
	for _, i := range []int{1, 2, 3} {
		u := units[i]
		if !strings.Contains(prompt.String(), u.Text) || !strings.Contains(prompt.String(), u.Boundaries[0]) {
			t.Errorf("unit %d or its limit missing from real request", i)
		}
	}
	for _, i := range []int{2, 3} {
		ix, _ := json.Marshal(units[i].NativeRefs[0].RowIndices)
		if !strings.Contains(projection.text, id) || !strings.Contains(projection.text, `"members",`+string(ix)) {
			t.Errorf("missing original coordinates %s", ix)
		}
	}
	if string(hmc218CausalProjection(t, ctx)) != before {
		t.Fatal("changed causal projection")
	}
	for _, rowsComplete := range []bool{true, false} {
		incomplete := cloneNativePresentationReceipt(p)
		for _, r := range bound {
			if r.ObservationID == id && r.View == members {
				incomplete.observeMeasurementViewDetails(*r.BoundTable, rowsComplete, !rowsComplete)
			}
		}
		got := answerDocSeparatedNativeFactHandoff(ctx, incomplete)
		if got.nativeViewsComplete() || strings.Contains(got.text, units[2].Text) || strings.Contains(got.text, units[3].Text) {
			t.Fatal("incomplete table acquired a segmented index")
		}
	}
	t.Logf("published bytes=%d", projection.publishedInterpretationBytes)
}

func TestHMC459WholePartitionOrNoExtension(t *testing.T) {
	const view = types.RuntimeMeasurementDistribution
	const count = types.MaxInvestigationNativeRowIndices + 3
	for _, which := range []string{"reordered", "different_source", "different_view", "stale", "overlap", "gap", "different_size", "outside_scope", "budget"} {
		t.Run(which, func(t *testing.T) {
			h := &types.InvestigationNativeFactHandoff{InterpretationRole: types.InvestigationIndependentAnalysis}
			contexts := map[int][]investigationNativeReferenceContext{}
			published := investigationViewPublications{}
			for i := 0; i < 2; i++ {
				c := investigationNativeReferenceContext{retainedRowCount: count, publishedInRequest: true, requireCitedRows: true, UseLimit: "Not causal."}
				ref := types.InvestigationNativeRowReference{ObservationID: "table", View: view}
				for row := count - 1 - i; row >= 0; row -= 2 {
					ref.RowIndices = append(ref.RowIndices, row)
				}
				if i == 1 {
					switch which {
					case "different_source":
						ref.ObservationID = "other"
					case "different_view":
						ref.View = types.RuntimeMeasurementMembers
					case "stale":
						c.publishedInRequest = false
					case "overlap":
						ref.RowIndices = append(ref.RowIndices, 0)
					case "gap":
						ref.RowIndices = ref.RowIndices[1:]
					case "different_size":
						c.retainedRowCount++
					}
				}
				c.Rows = make([][]string, len(ref.RowIndices))
				contexts[i] = []investigationNativeReferenceContext{c}
				published[investigationOfferedView{ref.ObservationID, ref.View}] = true
				h.InterpretationUnits = append(h.InterpretationUnits, types.InvestigationInterpretationUnit{Text: fmt.Sprintf("finding %d", i), Boundaries: []string{"retain limit"}, NativeRefs: []types.InvestigationNativeRowReference{ref}})
			}
			facts := boundedInvestigationFactSources{}
			if which == "outside_scope" {
				facts = nil
			}
			p := investigationInterpretationPreview{partial: true, text: "keep", unitBytes: []int{1200, 1300}, totalBytes: 2500}
			budget := 1800
			if which == "budget" {
				// A columnar index can move the addresses into the header.
				// Test its exact body floor and one byte under, not an
				// assumed size for the inline encoding.
				body, _ := json.Marshal([][]any{{"finding 0", nil, []string{"retain limit"}}, {"finding 1", nil, []string{"retain limit"}}})
				lead, exact := extendInvestigationPreview(p, h, contexts, facts, nil, published, 530, len(body))
				if len(lead) > 530 || !strings.Contains(lead, "unit_refs=") || exact.text != string(body) || exact.partial {
					t.Fatalf("lost exact-fit references: %s %s", lead, exact.text)
				}
				budget = len(body) - 1
			}
			header, got := extendInvestigationPreview(p, h, contexts, facts, nil, published, 530, budget)
			if which != "reordered" {
				if header != "" || got.text != p.text {
					t.Fatalf("ineligible subset replaced preview: %s", got.text)
				}
			} else if header == "" || got.partial || !slices.Equal(got.shown, []int{0, 1}) || strings.Count(got.text, "retain limit") != 2 || !strings.Contains(got.text, "34,32,30") {
				t.Fatalf("lost complete original references or limits: %s", got.text)
			}
		})
	}
}
