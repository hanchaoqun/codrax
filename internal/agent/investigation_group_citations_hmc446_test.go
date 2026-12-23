package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC446GroupCitationPublicScope(t *testing.T) {
	for _, tc := range []struct {
		name    string
		indices []int
		want    string
	}{
		{"one", []int{0}, "detail=1/4 subtotal=0/1"},
		{"rollup", []int{4}, "detail=0/4 subtotal=1/1"},
		{"mixed", []int{4, 1, 2}, "detail=2/4 subtotal=1/1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
			before := string(hmc218CausalProjection(t, ctx))
			group, rows := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
			individual, summary := hmc364RefsFor(t, ctx, "io_inflight", types.RuntimeMeasurementSummary)
			rows[0].RowIndices = tc.indices
			unit := types.InvestigationInterpretationUnit{
				Text: "A qualified comparison.", Boundaries: []string{"Only the observed scope."},
				NativeRefs: []types.InvestigationNativeRowReference{rows[0], summary[0]},
			}
			hmc364CompleteUnit(t, ctx, append(group, individual[0]), unit)
			msg := dependencyObservationMessages(t, ctx.ShallowClone())
			_, tail, _ := strings.Cut(msg, investigationIndexHeading)
			for _, want := range []string{"0.0 " + tc.want, "0.1 parent_group=", `"endpoint_family":"block_rq"`, unit.Text, unit.Boundaries[0]} {
				if !strings.Contains(tail, want) {
					t.Errorf("missing %q in finalizer: %.440s", want, tail)
				}
			}
			if before != string(hmc218CausalProjection(t, ctx)) {
				t.Fatal("group navigation changed causal projection")
			}
		})
	}
}

func TestHMC446GroupCitationPublicCompaction(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	group, rows := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	individual, summaries := hmc364RefsFor(t, ctx, "io_inflight", types.RuntimeMeasurementSummary)
	if len(summaries) != 4 || len(rows) != 1 {
		t.Fatal("expected original four groups")
	}
	// Replay the public request's exact reference shapes and UTF-8 costs;
	// neither lookup nor priority is based on the original model's prose.
	units := []types.InvestigationInterpretationUnit{
		{Text: strings.Repeat("x", 354), NativeRefs: summaries},
		{Text: strings.Repeat("y", 413), NativeRefs: append(rows, summaries[0])},
	}
	raw, _ := json.Marshal(map[string]any{"confidence": "high", "reason": "Facts ready.", "result_kind": "resolved", "native_fact_handoff": map[string]any{
		"runtime_measurements": append(individual, group...), "interpretation_role": "independent_analysis", "interpretation_units": units,
	}})
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatalf("public completion: %v %s", err, done.Summary)
	}
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	checkHMC396ReferenceIndex(t, msg, units)
	_, section, ok := strings.Cut(msg, investigationIndexHeading)
	legend, _, _ := strings.Cut(section, "observation_ids=")
	if !ok || !strings.Contains(legend, "1.0 detail=1/4 subtotal=0/1") ||
		!strings.Contains(legend, `1.1 parent_group={"device":"8,0","endpoint_family":"block_rq","layer":"block","operation":"R"}`) ||
		strings.Contains(legend, "0.0 detail=") {
		t.Fatalf("single-group citation borrowed a whole table or lost a group: %.600s", legend)
	}
}

func TestHMC446GroupParentIsNavigationOnly(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	for _, v := range []types.RuntimeMeasurementView{types.RuntimeMeasurementSummary, types.RuntimeMeasurementTimeline} {
		sel, _ := hmc364RefsFor(t, ctx, "io_inflight", v)
		if !types.BindRuntimeMeasurementReceipt(&sel[0], c) {
			t.Fatal("missing bound view")
		}
		s := *sel[0].BoundTable
		i := slices.IndexFunc(c.Tables, func(other types.RuntimeMeasurementTable) bool {
			return other.ObservationID == s.ObservationID && other.MemberSet != nil
		})
		if i < 0 {
			t.Fatal("no source member")
		}
		coords := c.NativeGroupParent(s)
		if coords["endpoint_family"] != "block_rq" || s.MemberSet != nil {
			t.Fatal("wrong group or minted roster")
		}
		coords["endpoint_family"] = "changed"
		if c.NativeGroupParent(s)["endpoint_family"] != "block_rq" {
			t.Fatal("mutated production table")
		}
		var wire types.RuntimeMeasurementTable
		raw, _ := json.Marshal(s)
		if json.Unmarshal(raw, &wire) != nil || c.NativeGroupParent(wire) != nil {
			t.Fatal("wire address acquired live identity")
		}
		other := *c
		other.Tables = []types.RuntimeMeasurementTable{c.Tables[i]}
		if other.NativeGroupParent(s) != nil {
			t.Fatal("a sibling supplied coordinates for a detached selection")
		}
		other.Tables = slices.Clone(c.Tables)
		other.Tables[i] = other.Tables[i].Clone()
		other.Tables[i].MemberSet.ParentGroup["device"] = "different"
		if other.NativeGroupParent(s) != nil {
			t.Fatal("stale sibling supplied a group")
		}
		other.Tables = slices.Delete(other.Tables, i, i+1)
		if other.NativeGroupParent(s) != nil {
			t.Fatal("borrowed a different observation's group")
		}
	}
}

func TestHMC446GroupCitationLimit(t *testing.T) {
	rows := map[int][]investigationNativeReferenceContext{
		0: {{groupCitation: "detail=4/4"}},
		2: {{singleGroup: map[string]string{"operation": "读取"}}, {groupCitation: "detail=1/4 subtotal=0/1"}},
	}
	full := investigationCitationLegend(rows, []int{2}, 500)
	short := investigationCitationLegend(rows, []int{2}, len(full)-1)
	if !strings.Contains(full, "读取") || strings.Contains(full, "4/4") || strings.Contains(short, "parent_group") || !strings.Contains(short, "2.1 detail=1/4") ||
		investigationCitationLegend(rows, []int{2}, len(short)-1) != "" {
		t.Fatalf("wrong ordinals or split group: %q %q", full, short)
	}
}
