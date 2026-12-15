package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Replay the measured unit and locator sizes, not saved model prose.
// Include the original cross-table operands and an unaddressed limitation.
func TestHMC397PacketReferencePolicy(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("requires reference PCAP")
	}
	m, err := traceinput.Prepare(t.Context(), traceinput.Options{InputPath: path, PreviewBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &types.AgentContext{RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Language: "zh", AgentName: types.AgentFinalizer, Stage: types.StageFinalize,
		Mutable: types.NewMutableState("capture"), AttachedTraceMaterial: m, AttachedHitrace: m.Preview(), AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{Language: "zh", PerfTrace: &types.PerfBundle{}, RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet}}}}
	reg := tool.NewRegistry()
	tool.RegisterDefaults(reg)
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	var results []types.ToolResult
	for _, query := range []string{`{"view":"packet_inventory","source":"attached_trace","limit":2}`, `{"view":"packet_flows","source":"attached_trace","packet_target_ip":"192.0.2.253"}`} {
		r, err := reg.Execute(bus, "trace_query", json.RawMessage(query))
		if err != nil || !r.Success || len(r.Observations) != 1 {
			t.Fatal(err, r.Summary)
		}
		ctx.Mutable.AppendDispatchToolResult(r)
		results = append(results, r)
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
	schema := string(captureExplorerNativeReferenceItems(t, ctx.ShallowClone()))
	inv, flows := results[0].Observations[0].ID, results[1].Observations[0].ID
	refs := []types.InvestigationNativeRowReference{
		{ObservationID: inv, View: types.RuntimeMeasurementSummary, RowIndices: []int{0}},
		{ObservationID: inv, View: types.RuntimeMeasurementDistribution, RowIndices: []int{2, 0, 1}},
		{ObservationID: flows, View: types.RuntimeMeasurementSummary, RowIndices: []int{0}},
	}
	var selectors []types.AnswerRuntimeMeasurementReceipt
	v := types.BuildAnswerSemanticViewForAgentContext(ctx)
	limits := map[string]bool{}
	for _, ref := range refs {
		selector := types.AnswerRuntimeMeasurementReceipt{ObservationID: ref.ObservationID, View: ref.View}
		selectors = append(selectors, selector)
		if !types.BindRuntimeMeasurementReceipt(&selector, v.RuntimeMeasurementContract) || !selector.IsBound() {
			t.Fatal("unbound", ref)
		}
		basis, ok := selector.BoundTable.NativeSourceTitleBasis()
		if !ok || !basis.RequireCitedRows || basis.ReferenceLimit == "" || limits[basis.ReferenceLimit] || !strings.Contains(schema, basis.ReferenceLimit) {
			t.Errorf("missing or ambiguous row use: %s %q", ref.View, basis.ReferenceLimit)
		}
		limits[basis.ReferenceLimit] = true
		if selector.BoundTable.HasNativeMeasurementFacts() {
			t.Fatal("navigation upgraded raw packets")
		}
		if ref.View == types.RuntimeMeasurementDistribution {
			for i, row := range selector.BoundTable.Rows {
				label := row[0] + " / " + row[1]
				if !strings.Contains(schema, label) {
					t.Errorf("missing row locator %d %q", i, label)
				}
				if row[0] == "协议" && !strings.Contains(results[0].Summary, fmt.Sprintf("distribution[%d] Protocol %s: %s records.", i, row[1], row[2])) {
					t.Errorf("protocol has no native address: %v", row)
				}
			}
		}
	}
	var units []types.InvestigationInterpretationUnit
	for i, size := range []int{275, 316, 248, 522} {
		u := types.InvestigationInterpretationUnit{Text: strings.Repeat(string(rune('a'+i)), size)}
		if i == 0 {
			u.NativeRefs = refs[:2]
		} else if i < 3 {
			u.NativeRefs = refs[2:]
		}
		for _, n := range [][]int{{55, 40}, {66}, {114}, {73, 40}}[i] {
			u.SupportRefs = append(u.SupportRefs, strings.Repeat("x", n))
		}
		units = append(units, u)
	}
	raw, _ := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Native facts ready.", "native_fact_handoff": map[string]any{"runtime_measurements": selectors, "interpretation_role": "independent_analysis", "interpretation_units": units}})
	done, err := (&tool.EmitInvestigationComplete{}).Execute(bus, raw)
	if err != nil || !done.Success {
		t.Fatalf("completion failed %v %s", err, done.Summary)
	}
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	for l := range limits {
		if !strings.Contains(msg, l) {
			t.Errorf("missing finalizer limit %q", l)
		}
	}
	_, tail, ok := strings.Cut(msg, "observation_ids=")
	ids, tail, _ := strings.Cut(tail, "\nunit_refs=")
	coords, tail, _ := strings.Cut(tail, "\n\n")
	body, _, _ := strings.Cut(tail, "\n")
	want, _ := json.Marshal([]string{inv, flows})
	if !ok || ids != string(want) || coords != `[[[0,"summary",[0]],[0,"distribution",[2,0,1]]],[[1,"summary",[0]]],[[1,"summary",[0]]],[]]` {
		t.Fatalf("lost view or row address: %.220s %.220s", ids, coords)
	}
	var expected [][]any
	for _, u := range units {
		expected = append(expected, []any{u.Text, u.SupportRefs})
	}
	encoded, _ := json.Marshal(expected)
	if len(body) != 1796 || string(encoded) != body {
		t.Fatalf("changed text or unverified locators: %d bytes", len(body))
	}
}

func TestHMC397IndexedBudgetIsAtomic(t *testing.T) {
	const view = types.RuntimeMeasurementMembers
	h := &types.InvestigationNativeFactHandoff{InterpretationUnits: []types.InvestigationInterpretationUnit{
		{Text: "α", SupportRefs: []string{"alias"}, Boundaries: []string{"not causal"}, NativeRefs: []types.InvestigationNativeRowReference{{ObservationID: "alias", View: view, RowIndices: []int{3}}}},
		{Text: "β", SupportRefs: []string{"locator"}},
	}}
	contexts := map[int][]investigationNativeReferenceContext{0: {{Rows: [][]string{{"row"}}, requireCitedRows: true, UseLimit: "preview", investigationGroupOwnership: investigationGroupOwnership{ParentGroup: map[string]string{"device": "1"}}}}}
	pub := investigationViewPublications{{"current", view}: true}
	indexed := func(header, body int) (string, string, bool) {
		return investigationPublishedRowIndex(h, contexts, nil, map[string]string{"alias": "current"}, pub, header, body)
	}
	const expected = `[["α",["current"],["not causal"]],["β",["locator"]]]`
	header, body, ok := indexed(550, len(expected))
	if !ok || body != expected || !strings.Contains(header, `observation_ids=["current"]`) || !strings.Contains(header, `unit_refs=[[[0,"members",[3],{"parent_group":{"device":"1"}}]],[]]`) {
		t.Fatal(header, body)
	}
	for _, delta := range [][2]int{{-1, 0}, {0, -1}} {
		if l, b, ok := indexed(len(header)+delta[0], len(body)+delta[1]); ok || l != "" || b != "" {
			t.Fatal("split or overspent index", l, b)
		}
	}
	if h.InterpretationUnits[0].SupportRefs[0] != "alias" {
		t.Fatal("mutated the original handoff")
	}
}
