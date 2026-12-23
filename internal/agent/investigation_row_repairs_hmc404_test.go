package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Exercise public trace_query → emit_investigation_complete. In this source,
// row 4 is a subtotal in distribution but not a member in the adjacent view.
func TestHMC404PublicNativeRowRepairs(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	projection := string(hmc218CausalProjection(t, ctx))
	ms, members := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	ds, distribution := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	if len(ms) != 1 || len(ds) != 1 || ms[0].ObservationID != ds[0].ObservationID {
		t.Fatal("missing paired native views")
	}
	member, subtotal := members[0], distribution[0]
	member.RowIndices, subtotal.RowIndices = []int{0, 3}, []int{4}
	bad := member
	bad.RowIndices = []int{0, 4}
	unit := func(refs ...types.InvestigationNativeRowReference) types.InvestigationInterpretationUnit {
		return types.InvestigationInterpretationUnit{Text: "比较各组明细和独立小计。", NativeRefs: refs}
	}
	both := append(ms, ds...)
	initial := hmc364CompleteUnit(t, ctx, both, unit(subtotal, member))
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	submit := func(selection []types.AnswerRuntimeMeasurementReceipt, units ...types.InvestigationInterpretationUnit) types.ToolResult {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"reason": "Native facts ready.", "confidence": "high", "result_kind": "resolved",
			"native_fact_handoff": map[string]any{"runtime_measurements": selection, "interpretation_units": units}})
		if err != nil {
			t.Fatal(err)
		}
		result, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	type issue struct {
		Unit     int                          `json:"unit_index"`
		Ref      int                          `json:"ref_index"`
		View     types.RuntimeMeasurementView `json:"view"`
		Code     string                       `json:"code"`
		Length   *int                         `json:"row_count"`
		Position *int                         `json:"row_position"`
	}
	reject := func(result types.ToolResult, legacy string, omitted int, issues ...issue) {
		t.Helper()
		if result.Success || result.Repair == nil || result.Repair.Code != "native_fact_handoff" || !strings.Contains(result.Summary, legacy) {
			t.Fatalf("invalid address accepted or original rejection lost: %s", result.Summary)
		}
		accepted := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
		if !reflect.DeepEqual(accepted, initial) || !types.InvestigationNativeRowReferencesCurrent(accepted, contract) {
			t.Fatal("repair invalidated or rewrote the prior accepted binding")
		}
		raw := result.Repair.Metadata["native_row_repairs"]
		var report struct {
			Entries []issue `json:"entries"`
			Omitted int     `json:"omitted"`
		}
		if json.Unmarshal([]byte(raw), &report) != nil || !reflect.DeepEqual(report.Entries, issues) || report.Omitted != omitted || len(raw) > 2048 {
			t.Fatalf("missing, misplaced or over-budget native row repair for %s: %q", legacy, raw)
		}
		if !strings.Contains(result.Repair.Hint, raw) || !strings.Contains(result.Summary, raw) ||
			strings.Contains(result.Summary, "Copy selected whole objects from these current pairs") || strings.Contains(result.Summary, "unknown-coordinate") {
			t.Fatal("model missed the focused diagnostic or received unrelated/unchecked coordinates")
		}
	}
	const legacy = "not_current_selected_native_row_address"
	four, one := 4, 1
	missing := issue{0, 0, member.View, "not_selected", &four, nil}
	reject(submit(ds, unit(member)), legacy, 0, missing)
	over := issue{1, 1, member.View, "row_out_of_range", &four, &one}
	duplicate := issue{2, 1, member.View, "duplicate_view", &four, nil}
	reject(submit(both, unit(member), unit(subtotal, bad), unit(member, member)), legacy, 0, over, duplicate)
	repeated := member
	repeated.RowIndices = []int{3, 3}
	reject(submit(both, unit(subtotal, repeated)), "invalid_unit_shape", 0, issue{0, 1, member.View, "duplicate_row", &four, &one})
	repeated.RowIndices = []int{3, -1}
	reject(submit(both, unit(subtotal, repeated)), "invalid_unit_shape", 0, issue{0, 1, member.View, "row_out_of_range", &four, &one})
	// The budget applies after collecting errors within a single reference.
	compound := member
	compound.RowIndices = []int{0, 4, 0, -1, 4}
	two, three := 2, 3
	reject(submit(ds, unit(compound)), "invalid_unit_shape", 0, missing,
		issue{0, 0, member.View, "row_out_of_range", &four, &one},
		issue{0, 0, member.View, "duplicate_row", &four, &two},
		issue{0, 0, member.View, "row_out_of_range", &four, &three},
		issue{0, 0, member.View, "row_out_of_range", &four, &four},
		issue{0, 0, member.View, "duplicate_row", &four, &four})
	compound.RowIndices = make([]int, types.MaxInvestigationNativeRowIndices)
	var first []issue
	for i := 1; i <= 8; i++ {
		first = append(first, issue{0, 0, member.View, "duplicate_row", &four, &i})
	}
	reject(submit(both, unit(compound)), "invalid_unit_shape", len(compound.RowIndices)-1-len(first), first...)
	// The address space belongs to the source, not the citation budget.
	// A shape error must explain the independent bound even on a short view.
	for _, n := range []int{0, types.MaxInvestigationNativeRowIndices + 3} {
		compound.RowIndices = make([]int, n)
		result := submit(both, unit(compound))
		reject(result, "invalid_unit_shape", 0, issue{0, 0, member.View, "invalid_ref_shape", &four, nil})
		var report struct {
			Entries []struct {
				Submitted *int `json:"submitted_count"`
				Max       int  `json:"max_indices"`
			} `json:"entries"`
		}
		raw := result.Repair.Metadata["native_row_repairs"]
		if json.Unmarshal([]byte(raw), &report) != nil || len(report.Entries) != 1 ||
			report.Entries[0].Submitted == nil || *report.Entries[0].Submitted != n ||
			report.Entries[0].Max != types.MaxInvestigationNativeRowIndices ||
			!strings.Contains(result.Repair.Hint, "1..max_indices") {
			t.Errorf("missing per-address count repair: %s", result.Repair.Hint)
		}
	}
	unknown := member
	unknown.ObservationID = strings.Repeat("unknown-coordinate", 1024)
	reject(submit(both, unit(unknown)), legacy, 0, issue{0, 0, member.View, "source_not_current", nil, nil})
	var many []types.InvestigationInterpretationUnit
	var shown []issue
	for i := 0; i < types.MaxInvestigationInterpretationUnits; i++ {
		many = append(many, unit(member))
		if i < 8 {
			missing.Unit = i
			shown = append(shown, missing)
		}
	}
	reject(submit(ds, many...), legacy, len(many)-len(shown), shown...)
	fixed := []types.InvestigationInterpretationUnit{unit(subtotal, member), unit(member)}
	if r := submit(both, fixed...); !r.Success {
		t.Fatal(r.Summary)
	}
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	if !types.InvestigationNativeRowReferencesCurrent(h, contract) || !reflect.DeepEqual(h.InterpretationUnits, fixed) ||
		string(hmc218CausalProjection(t, ctx)) != projection {
		t.Fatal("valid retry changed the source, address, causal projection or independent analysis")
	}
}

func TestHMC404PublicNativeRowSourceGeneration(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "eval", "fixtures", "hmosperf_io_inflight", "events.systrace"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "events.systrace")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, path)
	selection, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	h := hmc364CompleteUnit(t, ctx, selection, types.InvestigationInterpretationUnit{Text: "仅核对本组。", NativeRefs: refs})
	if err := os.WriteFile(path, append(b, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	// The retained publication still has a valid selector but has lost the
	// live source credential required separately for row references.
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	bound, ok := types.BindInvestigationNativeFactHandoff(h, contract)
	if !ok || len(bound) != 1 {
		t.Fatal("fixture lost the retained selector before checking its source")
	}
	if _, current := bound[0].BoundTable.NativeSourceTitleBasis(); current {
		t.Fatal("source replacement did not retire the native witness")
	}
	r := hmc303Complete(t, ctx, selection[0], map[string]any{"observation_id": refs[0].ObservationID, "view": refs[0].View, "row_indices": []int{0}})
	if r.Success || r.Repair == nil || !strings.Contains(r.Summary, "not_current_selected_native_row_address") {
		t.Fatalf("source replacement lost the original row rejection: %t %s", r.Success, r.Summary)
	}
	var report types.InvestigationNativeRowRepairs
	if json.Unmarshal([]byte(r.Repair.Metadata["native_row_repairs"]), &report) != nil || len(report.Entries) != 1 ||
		report.Entries[0].Code != "source_not_current" || report.Entries[0].RowCount != nil ||
		types.InvestigationNativeRowReferencesCurrent(h, contract) {
		t.Fatal("source replacement retained a row range or binding")
	}
}
