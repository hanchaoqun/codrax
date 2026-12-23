package agent

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Start at trace_query and retry through the real completion validator. The
// subtotal at index 4 is not a member, even for the same observation.
func TestHMC454RowPatch(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	bus.PipelineStage = types.StageExplore
	projection := hmc218CausalProjection(t, ctx)
	ms, members := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	ds, distribution := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	subtotal := distribution[0]
	subtotal.RowIndices = []int{4}
	rows := func(indices ...int) types.InvestigationNativeRowReference {
		r := members[0]
		r.RowIndices = indices
		return r
	}
	unit := func(refs ...types.InvestigationNativeRowReference) types.InvestigationInterpretationUnit {
		return types.InvestigationInterpretationUnit{Text: "比较操作组和独立小计。", Boundaries: []string{"仅此窗口"}, NativeRefs: refs}
	}
	both := append(ms, ds...)
	emit := &tool.EmitInvestigationComplete{}
	patch := func(t *testing.T, selection []types.AnswerRuntimeMeasurementReceipt, units ...types.InvestigationInterpretationUnit) *explorerMeasurementPatch {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"reason": "Native facts ready.", "confidence": "high", "result_kind": "resolved", "native_fact_handoff": map[string]any{"runtime_measurements": selection, "interpretation_units": units}})
		if err != nil {
			t.Fatal(err)
		}
		result, err := emit.Execute(bus, raw)
		if err != nil || result.Success || result.Repair == nil || result.Repair.Metadata["native_row_repairs"] == "" {
			t.Fatalf("expected row rejection: %v %s", err, result.Summary)
		}
		return newExplorerMeasurementPatch(bus, llm.ToolCall{Name: explorerCompletionToolName, Params: raw}, result)
	}
	check := func(t *testing.T, p *explorerMeasurementPatch, edits string, want ...types.InvestigationInterpretationUnit) {
		t.Helper()
		if p == nil {
			t.Fatal("missing patch")
		}
		alias := ""
		for k, table := range p.rowRepair.tables {
			if table.ObservationID == members[0].ObservationID && table.View == members[0].View {
				alias = k
			}
		}
		if alias == "" {
			t.Fatal("member view unavailable")
		}
		raw := p.expand([]byte(strings.ReplaceAll(edits, "r1", alias)))
		r, err := emit.Execute(bus, raw)
		if err != nil || !r.Success {
			t.Fatalf("completion rejected %v %s", err, r.Summary)
		}
		h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
		if h == nil || !reflect.DeepEqual(h.InterpretationUnits, want) {
			t.Fatalf("lost a valid operand or rewrote another finding: %+v", h)
		}
		if !types.InvestigationNativeRowReferencesCurrent(h, types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract) {
			t.Fatal("lost current table binding")
		}
	}
	t.Run("group_member", func(t *testing.T) {
		p := patch(t, both, unit(rows(0, 4, 1), subtotal))
		check(t, p, `{"s1":{"ref":"r1","row":3}}`, unit(rows(0, 3, 1), subtotal))
	})
	t.Run("retained", func(t *testing.T) {
		patch(t, both, unit(rows(0, 4, 1), subtotal))
		_, fields := bus.Mutable.InvestigationCompletionDraft()
		const path = "/native_fact_handoff/interpretation_units/0/native_refs/0"
		if !reflect.DeepEqual(fields, []string{path + "/row_indices/1"}) {
			t.Fatalf("must not authorize replacing other operands: %v", fields)
		}
		for _, key := range []string{path, path + "/row_indices/0"} {
			r, err := emit.Execute(bus, []byte(`{"repair_patch":{"`+key+`":2}}`))
			if err != nil || r.Success || !strings.Contains(r.Summary, "cannot edit") {
				t.Fatalf("unrelated edit allowed: %s", r.Summary)
			}
		}
		if r, err := emit.Execute(bus, []byte(`{"repair_patch":{"`+path+`/row_indices/1":null}}`)); err != nil || r.Success || !strings.Contains(r.Summary, "integer row index") {
			t.Fatal("null is not a row")
		}
		r, err := emit.Execute(bus, []byte(`{"repair_patch":{"`+path+`/row_indices/1":3}}`))
		if err != nil || !r.Success || !reflect.DeepEqual(ctx.Mutable.AcceptedInvestigationNativeFactHandoff().InterpretationUnits[0], unit(rows(0, 3, 1), subtotal)) {
			t.Fatalf("retained edit lost a row: %s", r.Summary)
		}
	})
	t.Run("multiple_positions", func(t *testing.T) {
		p := patch(t, both, unit(rows(4, 2, 6), subtotal))
		if p == nil || !p.keepHistory {
			t.Fatal("missing original evidence")
		}
		bad := []byte(`{"s1":{"ref":"unknown","row":0},"s2":{"ref":"no_match"}}`)
		if !bytes.Equal(p.expand(bad), bad) {
			t.Fatal("invalid edit expanded")
		}
		want := unit(rows(1, 2), subtotal)
		want.Boundaries = append(want.Boundaries, "One requested evidence row had no verified current match.")
		check(t, p, `{"s1":{"ref":"r1","row":1},"s2":{"ref":"no_match"}}`, want)
		check(t, p, `{"s1":{"ref":"r1","row":1},"s2":{"ref":"r1","row":3}}`, unit(rows(1, 2, 3), subtotal))
	})
	t.Run("replay", func(t *testing.T) {
		p := patch(t, both, unit(rows(5), subtotal))
		if p == nil {
			t.Fatal("missing patch")
		}
		saved, _ := json.Marshal(p.draft)
		first := p.expand([]byte(`{"s1":{"ref":"no_match"}}`))
		after, _ := json.Marshal(p.draft)
		if !bytes.Equal(after, saved) {
			t.Error("no_match mutated the draft")
		}
		if !bytes.Contains(first, []byte("no verified current match")) {
			t.Fatal("lost uncertainty")
		}
		check(t, p, `{"s1":{"ref":"r1","row":2}}`, unit(rows(2), subtotal))
	})
	t.Run("complete_retry", func(t *testing.T) {
		if patch(t, both, unit(rows(0), rows(3))) != nil || patch(t, ds, unit(rows(1))) != nil ||
			patch(t, both, unit(rows(4, 5, 6, 7, 8, 9, 10, 11, 12))) != nil {
			t.Fatal("a row replacement cannot repair a duplicate view, selection or incomplete diagnostic")
		}
	})
	if !bytes.Equal(hmc218CausalProjection(t, ctx), projection) {
		t.Fatal("causal projection changed")
	}
}
