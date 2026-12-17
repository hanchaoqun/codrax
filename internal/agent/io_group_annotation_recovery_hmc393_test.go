package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC393DeletedRowNoteNeverShiftsCitedFacts(t *testing.T) {
	ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	var notes []string
	for i := range result.Observations {
		r := &result.Observations[i]
		if r.Predicate != types.RuntimeIOInFlightGroupsPredicate {
			continue
		}
		p, ok := types.DecodeRuntimeMeasurementPublication(*r)
		if !ok {
			t.Fatal("missing original publication")
		}
		for j := range p.Tables {
			table := &p.Tables[j]
			if table.View != types.RuntimeMeasurementDistribution {
				continue
			}
			notes = table.Notes
			if len(notes) != 9 {
				t.Fatal("missing original annotations")
			}
			// Drop a scope note and a row, leaving all original positions
			// in range. Bounds checks alone cannot catch this.
			table.Notes = append([]string{notes[1], notes[2]}, notes[4:]...)
		}
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		for j, note := range r.RichNotes {
			if strings.HasPrefix(note, types.TraceNoteKeyRuntimeMeasurement+"=") {
				r.RichNotes[j] = types.TraceNoteKeyRuntimeMeasurement + "=" + string(data)
			}
		}
	}
	ctx.Mutable.ResetDispatchToolResults()
	ctx.Mutable.AppendDispatchToolResult(result)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{result}})
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	if len(sel) != 1 || len(refs) != 1 {
		t.Fatal("optional deletion changed the table population")
	}
	refs[0].RowIndices = []int{4, 1, 0}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare only these groups.", NativeRefs: refs})
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	got := investigationNativeReferenceContexts(h, contract)[0]
	if len(got) != 1 || len(got[0].Rows) != 3 || !slices.Equal(got[0].RowNotes, []string{notes[6], "", notes[2]}) {
		t.Fatalf("shifted or restored a deleted row note: %+v", got)
	}
}

func TestHMC393GroupBalanceFromSameDomain(t *testing.T) {
	ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	const read = "窗内发起 6＝配对 3＋未纳入 3；相交配对 4＝窗内发起 3＋窗外发起 1。"
	const all = "窗内发起 8＝配对 5＋未纳入 3；相交配对 6＝窗内发起 5＋窗外发起 1。"
	for _, want := range []string{read, all, "峰值 3 请求，平均 2 请求"} {
		if !strings.Contains(result.Summary, want) {
			t.Errorf("early evidence missing %q", want)
		}
	}
	views := map[types.RuntimeMeasurementView]int{}
	for _, table := range types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract.Choices() {
		notes := strings.Join(table.Notes, "\n")
		if strings.Contains(notes, read) {
			views[table.View]++
		}
		if strings.Contains(notes, all) != (table.View == types.RuntimeMeasurementDistribution && len(table.RowNoteIndices) > 0) {
			t.Errorf("subtotal attached to wrong population: %s/%s", table.ObservationID, table.View)
		}
	}
	if len(views) != 3 || views[types.RuntimeMeasurementMembers] != 1 || views[types.RuntimeMeasurementSummary] != 1 || views[types.RuntimeMeasurementDistribution] != 1 {
		t.Errorf("wrong read populations: %v", views)
	}
}

func TestHMC393RowAnnotationDeletionBudget(t *testing.T) {
	table := types.RuntimeMeasurementTable{ObservationID: "test", View: types.RuntimeMeasurementTimeline, Columns: []string{"value"}, Rows: [][]string{{"a"}, {"b"}, {"c"}}, Notes: []string{"source", "scope"}}
	table.AppendRowNotes([]string{"first", "middle", "last"})
	table.Notes = append(table.Notes, "boundary")
	modified := table.Clone()
	modified.Notes = []string{"middle", "last", "boundary"}
	if !modified.IsValid() || !slices.Equal(modified.RowAnnotations(), []string{"", "middle", "last"}) || !slices.Equal(measurementGeneralNotes(modified), []string{"boundary"}) {
		t.Fatal("a shortened note list shifted rows or promoted annotations into the scope")
	}
	var b strings.Builder
	dict := runtimeMeasurementNoteNavigation{"middle": "earlier"}
	p := &answerDocNativePresentationReceipt{}
	shown := dict.publishRowNotes(&b, modified, runtimeMeasurementHandoffPreview(modified, 2), nil, p)
	if !slices.Equal(shown, []string{"last"}) || strings.Contains(b.String(), "earlier") {
		t.Fatalf("preview published notes from another row: %q", b.String())
	}
	modified.RowNoteKeys[modified.RowNoteIndices[1]] = "unknown"
	if modified.IsValid() || !table.IsValid() || !slices.Equal(table.RowAnnotations(), []string{"first", "middle", "last"}) {
		t.Fatal("bad annotation key or clone aliasing")
	}
}
