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

// Replay §461's seven distinct queries, selectors and UTF-8 byte sizes.
// The same rows are also published under sibling queries. Only the accepted
// selectors can supply the table for these findings.
func TestHMC462RealPacketExceptionBudget(t *testing.T) {
	ctx, results := packetRowPartitionContext(t,
		`{"view":"packet_inventory","source":"attached_trace"}`,
		`{"view":"packet_tcp_handshakes","source":"attached_trace"}`,
		`{"view":"packet_tcp_first_byte","source":"attached_trace"}`,
		`{"view":"packet_inventory","source":"attached_trace","limit":64}`,
		`{"view":"packet_tcp_handshakes","source":"attached_trace","limit":64}`,
		`{"view":"packet_tcp_first_byte","source":"attached_trace","limit":64}`,
		`{"view":"packet_inventory","source":"attached_trace","limit":40}`,
	)
	const summary, members = types.RuntimeMeasurementSummary, types.RuntimeMeasurementMembers
	var selected []types.AnswerRuntimeMeasurementReceipt
	for i, detail := range []types.RuntimeMeasurementView{types.RuntimeMeasurementDistribution, members, members} {
		for _, view := range []types.RuntimeMeasurementView{summary, detail} {
			selected = append(selected, types.AnswerRuntimeMeasurementReceipt{ObservationID: results[3+i].Observations[0].ID, View: view})
		}
	}
	ref := func(i int, rows ...int) types.InvestigationNativeRowReference {
		return types.InvestigationNativeRowReference{ObservationID: selected[i].ObservationID, View: selected[i].View, RowIndices: rows}
	}
	all := make([]int, 23)
	for i := range all {
		all[i] = i
	}
	var units []types.InvestigationInterpretationUnit
	unit := func(text int, refs, limits []int, native ...types.InvestigationNativeRowReference) {
		fill := func(kind string, sizes ...int) []string {
			var fields []string
			for j, n := range sizes {
				prefix := fmt.Sprintf("%s %d.%d ", kind, len(units), j)
				fields = append(fields, prefix+strings.Repeat("x", n-len(prefix)))
			}
			return fields
		}
		units = append(units, types.InvestigationInterpretationUnit{
			Text: fill("观察", text)[0], Boundaries: fill("限制", limits...), SupportRefs: fill("线索", refs...), NativeRefs: native,
		})
	}
	unit(279, []int{24}, []int{51, 78}, ref(0, 0), ref(1, 0, 1, 2))
	unit(530, []int{29}, []int{69, 36}, ref(2, 0), ref(3, all...))
	unit(490, []int{29, 39}, []int{86, 63, 21}, ref(4, 0), ref(5, all...))
	unit(416, []int{35}, []int{51, 54}, ref(5, 6))
	unit(467, []int{44}, []int{69, 75}, ref(5, 13, 16))
	unit(467, []int{44}, []int{24, 63}, ref(4, 0))
	raw, err := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Measured rows.", "native_fact_handoff": map[string]any{
		"runtime_measurements": selected, "interpretation_role": "independent_analysis", "interpretation_units": units,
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
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	bound, ok := types.BindInvestigationNativeFactHandoff(h, c)
	if !ok || len(bound) != len(selected) || len(investigationFactSources(ctx, bound)) != 0 {
		t.Fatal("raw table missing or granted fact authority")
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
	if !strings.Contains(got.text, "2 of 6 declared units shown whole (source indices [2 4])") {
		_, disclosure, _ := strings.Cut(got.text, "Interpretation is partial:")
		t.Fatalf("whole table and largest exception missing, body=%d; %.110s", got.publishedInterpretationBytes, disclosure)
	}
	for i, u := range units {
		for _, field := range slices.Concat([]string{u.Text}, u.Boundaries, u.SupportRefs) {
			if strings.Contains(got.text, field) != (i == 2 || i == 4) {
				t.Fatalf("split or lost unit %d", i)
			}
		}
	}
	if !strings.Contains(got.text, selected[5].ObservationID) || strings.Contains(got.text, results[2].Observations[0].ID) ||
		!strings.Contains(got.text, `"members",[13,16]`) || !strings.Contains(got.text, `"members",[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22]`) {
		t.Fatal("lost source identity or original coordinates")
	}
	if before != string(hmc218CausalProjection(t, ctx)) || !slices.Equal(h.InterpretationUnits[3].NativeRefs[0].RowIndices, []int{6}) {
		t.Fatal("presentation changed evidence or omitted row addresses")
	}
	for _, rows := range []bool{true, false} {
		partial := cloneNativePresentationReceipt(p)
		for _, r := range bound {
			if r.ObservationID == selected[5].ObservationID && r.View == members {
				partial.observeMeasurementViewDetails(*r.BoundTable, rows, !rows)
			}
		}
		limited := answerDocSeparatedNativeFactHandoff(ctx, partial)
		if limited.completeViews != 5 || limited.publishedInterpretationBytes != 0 {
			t.Fatal("sibling rows or notes authorized the exception index")
		}
	}
	t.Logf("published bytes=%d", got.publishedInterpretationBytes)
}

func TestHMC462ExceptionsKeepWholeAndVisible(t *testing.T) {
	for _, tc := range []string{"exact", "short", "tie", "largest_too_long", "stale", "mixed_partition", "outside_scope"} {
		t.Run(tc, func(t *testing.T) {
			h := &types.InvestigationNativeFactHandoff{InterpretationRole: types.InvestigationIndependentAnalysis}
			ctx := map[int][]investigationNativeReferenceContext{}
			pub := investigationViewPublications{}
			cite := func(i int, id string, size int, rows ...int) {
				const view = types.RuntimeMeasurementDistribution
				u := &h.InterpretationUnits[i]
				u.NativeRefs = append(u.NativeRefs, types.InvestigationNativeRowReference{ObservationID: id, View: view, RowIndices: rows})
				ctx[i] = append(ctx[i], investigationNativeReferenceContext{
					Rows: make([][]string, len(rows)), retainedRowCount: size, publishedInRequest: true, requireCitedRows: true, UseLimit: "Not causal.",
				})
				pub[investigationOfferedView{id, view}] = true
			}
			for _, name := range []string{"first", "whole", "wider", "prior"} {
				h.InterpretationUnits = append(h.InterpretationUnits, types.InvestigationInterpretationUnit{
					Text: name, Boundaries: []string{"limit " + name}, SupportRefs: []string{"ref " + name},
				})
			}
			cite(0, "table", 3, 2)
			cite(1, "table", 3, 1, 2, 0)
			if tc == "tie" {
				cite(2, "table", 3, 1)
			} else {
				cite(2, "table", 3, 0, 1)
			}
			facts := boundedInvestigationFactSources{}
			want := []int{1, 2, 3}
			switch tc {
			case "stale":
				ctx[0][0].publishedInRequest = false
			case "mixed_partition":
				cite(1, "other", 35, 32, 33, 34)
			case "outside_scope":
				facts = nil
			case "tie", "largest_too_long":
				want = []int{0, 1, 3}
				if tc == "largest_too_long" {
					h.InterpretationUnits[2].Boundaries[0] = strings.Repeat("long", 100)
				}
			}
			var entries [][]any
			for _, i := range want {
				u := h.InterpretationUnits[i]
				entries = append(entries, []any{u.Text, u.SupportRefs, u.Boundaries})
			}
			body, _ := json.Marshal(entries)
			budget := len(body)
			if tc == "short" {
				budget--
			}
			p := investigationInterpretationPreview{partial: true, text: "prior", shown: []int{3}, unitBytes: []int{500, 500, 500, 100}, totalBytes: 1600, publishedBytes: 100}
			head, got := extendInvestigationPreview(p, h, ctx, facts, nil, pub, 530, budget)
			switch tc {
			case "exact", "tie", "largest_too_long":
				if !slices.Equal(got.shown, want) || !got.partial || !strings.HasPrefix(got.text, string(body)) ||
					!strings.Contains(got.text, "500 bytes omitted.") || got.publishedBytes != budget || !strings.Contains(head, `"distribution",[1,2,0]`) {
					t.Fatalf("lost earlier finding, limits, order or disclosure: %s %s", head, got.text)
				}
			default:
				if head != "" || got.text != p.text || !slices.Equal(got.shown, p.shown) {
					t.Fatalf("ineligible extension: %s %s", head, got.text)
				}
			}
		})
	}
}

func TestHMC462LinkedPartitionsUseOneBudget(t *testing.T) {
	h := &types.InvestigationNativeFactHandoff{InterpretationRole: types.InvestigationIndependentAnalysis}
	for _, s := range []string{"first", "bridge", "last"} {
		h.InterpretationUnits = append(h.InterpretationUnits, types.InvestigationInterpretationUnit{Text: s, Boundaries: []string{"retain " + s}})
	}
	contexts := map[int][]investigationNativeReferenceContext{}
	const n = types.MaxInvestigationNativeRowIndices + 1
	cite := func(i int, id string, from, to int) {
		var rows []int
		for j := from; j < to; j++ {
			rows = append(rows, j)
		}
		u := &h.InterpretationUnits[i]
		index := len(u.NativeRefs)
		u.NativeRefs = append(u.NativeRefs, types.InvestigationNativeRowReference{ObservationID: id, View: types.RuntimeMeasurementMembers, RowIndices: rows})
		contexts[i] = append(contexts[i], investigationNativeReferenceContext{
			ReferenceIndex: &index, Label: "per record", Columns: []string{"value"}, Rows: make([][]string, len(rows)), retainedRowCount: n, requireCitedRows: true, UseLimit: "local only", OriginalSource: strings.Repeat("source", 2000),
		})
	}
	cite(0, "a", 0, n-1)
	cite(1, "a", n-1, n)
	cite(1, "b", 0, 1)
	cite(2, "b", 1, n)
	render := func(limit int) investigationInterpretationPreview {
		return previewInvestigationFactNarrative(h, limit, func(s string) string { return s }, true, contexts, boundedInvestigationFactSources{})
	}
	full := render(9000)
	if !slices.Equal(full.shown, []int{0, 1, 2}) || full.publishedBytes == 0 {
		t.Fatalf("missing partition: %v", full.shown)
	}
	if exact := render(full.publishedBytes); !slices.Equal(exact.shown, full.shown) || exact.publishedBytes != full.publishedBytes {
		t.Fatal("exact fit dropped rows")
	}
	if short := render(full.publishedBytes - 1); len(short.shown) != 0 || !short.partial {
		t.Fatalf("orphaned a cross-table segment: %v", short.shown)
	}
}
