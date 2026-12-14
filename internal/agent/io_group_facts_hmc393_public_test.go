package agent

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC393PublicGroupedFactsToAnswer(t *testing.T) {
	ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	// The ordinary tool return precedes any model decision to select native
	// tables. Both event counts include endpoints without an admitted pair.
	for _, want := range []string{"read=(6,600) write=(2,200)", "read=(4,400) write=(2,200)"} {
		if !strings.Contains(result.Summary, want) {
			t.Errorf("early query missing direction (events, events/s): %s", want)
		}
	}
	selectors, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	if len(selectors) != 1 {
		t.Fatal("distribution unavailable")
	}
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	bound := selectors[0]
	if !types.BindRuntimeMeasurementReceipt(&bound, contract) {
		t.Fatal("unbound")
	}
	table := bound.BoundTable
	if len(table.Rows) != 5 || len(table.Notes) != 9 || table.MemberSet != nil {
		t.Fatal("lost original display-only populations")
	}
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx.ShallowClone(), nil)
	p := &answerDocNativePresentationReceipt{}
	choices := renderAnswerDocRuntimeMeasurementChoices(ctx.ShallowClone(), p)
	resolved := hmc282SelectorNotes(t, choices)[table.ObservationID+"/"+string(table.View)]
	for _, note := range table.Notes[2:7] {
		if !strings.Contains(prompt, note) || !slices.Contains(resolved, note) {
			t.Errorf("missing row account: %s", note)
		}
	}
	if !p.measurementViewPresentation(*table).notesComplete {
		t.Fatal("full row explanations never reached the publication receipt")
	}
	tight := &answerDocNativePresentationReceipt{presentationLimit: 1}
	renderAnswerDocRuntimeMeasurementChoices(ctx.ShallowClone(), tight)
	shown := tight.measurementViewPresentation(*table)
	if !shown.rowsComplete || shown.notesComplete {
		t.Fatalf("a refused annotation batch changed row coverage or signed missing notes: %+v", shown)
	}
	changed := table.Clone()
	changed.RowNoteIndices[0], changed.RowNoteIndices[4] = changed.RowNoteIndices[4], changed.RowNoteIndices[0]
	if changed.HasNativeMeasurementFacts() || !table.HasNativeMeasurementFacts() {
		t.Fatal("reassigned annotations retained authority or changed the original")
	}
	if !strings.Contains(prompt, "neither confirm nor rule out") {
		t.Error("no two-sided evidence boundary without an accepted unit")
	}
	refs[0].RowIndices = []int{4, 0}
	unit := types.InvestigationInterpretationUnit{Text: "Compare the operation and its subtotal.", NativeRefs: refs[:1]}
	hmc364CompleteUnit(t, ctx, selectors[:1], unit)
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	_, tail, ok := strings.Cut(msg, "  native_reference_context=")
	line, _, _ := strings.Cut(tail, "\n")
	var cited []struct {
		Rows     [][]string
		RowNotes []string `json:"row_notes"`
	}
	if !ok || json.Unmarshal([]byte(line), &cited) != nil || len(cited) != 1 || !reflect.DeepEqual(cited[0].Rows, [][]string{table.Rows[4], table.Rows[0]}) || !reflect.DeepEqual(cited[0].RowNotes, []string{table.Notes[6], table.Notes[2]}) {
		t.Errorf("cited note order or scope lost: %s", line)
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("causal projection changed")
	}
}

func TestHMC393RowNotesFollowNonContiguousPreview(t *testing.T) {
	table := types.RuntimeMeasurementTable{ObservationID: "example", View: types.RuntimeMeasurementTimeline,
		Columns: []string{"x"}, Rows: [][]string{{"a"}, {"b"}, {"c"}}, Notes: []string{"last", "first", "middle"}, RowNoteIndices: []int{1, 2, 0}}
	preview := runtimeMeasurementHandoffPreview(table, 2)
	for _, budget := range []string{"detail", "navigation", "enough"} {
		var b strings.Builder
		notes := runtimeMeasurementNoteNavigation{}
		p := &answerDocNativePresentationReceipt{}
		if budget == "detail" {
			p.presentationLimit = 1
		}
		if budget == "navigation" {
			p.navigationBytes = nativePresentationNavigationByteLimit
		}
		got := notes.publishRowNotes(&b, table, preview, nil, p)
		if budget != "enough" {
			if len(got) != 0 || len(notes) != 0 || b.Len() != 0 || p.presentationBytes != 0 {
				t.Fatalf("%s leaked partial publication", budget)
			}
			continue
		}
		if !slices.Equal(got, []string{"first", "last"}) || len(notes) != 2 || strings.Contains(b.String(), "middle") || p.navigationBytes+p.presentationBytes != b.Len() {
			t.Fatalf("wrong row selection or charge: %s", b.String())
		}
	}
	for _, bad := range [][]int{{1}, {-1, 2, 0}, {1, 2, 3}} {
		table.RowNoteIndices = bad
		if table.IsValid() {
			t.Fatalf("bad row mapping accepted: %v", bad)
		}
	}
	table.RowNoteIndices = nil
	if !table.IsValid() {
		t.Fatal("legacy table rejected")
	}
}
