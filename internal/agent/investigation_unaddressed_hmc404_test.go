package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC404UnaddressedPreview(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	choices := tool.NativeFactAnswerDisplayChoices(bus)
	if len(choices) < 16 {
		t.Fatalf("expected at least 16 available views, got %d", len(choices))
	}
	// Replay the measured UTF-8 byte counts of each text and its own
	// boundaries from the §403 A handoff, without teaching the model prose.
	var units []types.InvestigationInterpretationUnit
	for i, sizes := range [][]int{{525, 63, 75}, {461, 57, 45}, {394, 87, 88}, {601, 45, 92, 64}, {352, 65, 54}} {
		field := func(n int) string {
			return strings.Repeat(string(rune('甲'+i)), n/3) + strings.Repeat("x", n%3)
		}
		unit := types.InvestigationInterpretationUnit{Text: field(sizes[0])}
		for _, size := range sizes[1:] {
			unit.Boundaries = append(unit.Boundaries, field(size))
		}
		units = append(units, unit)
	}
	raw, err := json.Marshal(map[string]any{"reason": "Ready.", "confidence": "high", "result_kind": "resolved",
		"native_fact_handoff": map[string]any{"runtime_measurements": choices[:16], "answer_display": choices[:2],
			"interpretation_role": "independent_analysis", "interpretation_units": units}})
	if err != nil {
		t.Fatal(err)
	}
	done, err := (&tool.EmitInvestigationComplete{}).Execute(bus, raw)
	if err != nil || !done.Success {
		t.Fatalf("public completion: %v %s", err, done.Summary)
	}
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	original, _ := json.Marshal(h)
	if len(h.AnswerDisplay) != 2 || len(h.RuntimeMeasurements) != 16 {
		t.Fatal("inspection and final display intent were conflated")
	}
	expanded := previewInvestigationInterpretation(h, 1800, sanitizePriorDraftForSummary)
	if !strings.Contains(expanded.text, "2 of 5 declared units shown whole (source indices [0 1]); 2127 bytes omitted.") {
		t.Fatalf("missed original envelope: %.200s", expanded.text)
	}
	receipt := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, receipt)
	p := answerDocSeparatedNativeFactHandoff(ctx, receipt)
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	var entries [][]any
	for _, i := range []int{0, 1, 4} {
		entries = append(entries, []any{i, []any{}, units[i].Text, units[i].Boundaries, nil})
	}
	body, _ := json.Marshal(entries)
	want := fmt.Sprintf("%s\nInterpretation is partial: 3 of 5 declared units shown whole (source indices [0 1 4]); 1562 bytes omitted.", body)
	if !strings.Contains(p.text, want) || !strings.Contains(msg, want) || !strings.Contains(p.text, "no_native_row_address") {
		_, tail, _ := strings.Cut(p.text, "Interpretation is partial:")
		t.Fatalf("lost intact unaddressed units in final request: %.200s", tail)
	}
	if p.publishedInterpretationBytes != len(body) || len(body) > 1800 || strings.Contains(p.text, units[2].Boundaries[0]) || strings.Contains(p.text, units[3].Text) {
		t.Fatal("split unit or incorrect body charge")
	}
	after, _ := json.Marshal(ctx.Mutable.AcceptedInvestigationNativeFactHandoff())
	if string(original) != string(after) || before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed handoff, display selection or causal projection")
	}
	t.Logf("unaddressed preview: 3/5, %d charged bytes, 1562 omitted", len(body))
}

func TestHMC404UnaddressedIndexBoundaries(t *testing.T) {
	set := publishedInvestigationRows{units: []types.InvestigationInterpretationUnit{
		{Text: "Compare", SupportRefs: []string{"app.go:1"}},
		{Text: "Check", Boundaries: []string{"No evidence of cause."}},
	}}
	ids := []int{0, 1}
	header, body, ok := set.encode(ids, 530, 1800)
	if !ok || body != `[[0,[],"Compare",null,["app.go:1"]],[1,[],"Check",["No evidence of cause."],null]]` ||
		!strings.Contains(header, "unverified support_refs") || strings.Contains(header, "observation_ids=") {
		t.Fatalf("locator changed status or boundary: %s %s", header, body)
	}
	for _, delta := range [][2]int{{-1, 0}, {0, -1}} {
		if lead, content, ok := set.encode(ids, len(header)+delta[0], len(body)+delta[1]); ok || lead != "" || content != "" {
			t.Fatal("overspent budget or delivered partial content")
		}
	}
	set.units[1].NativeRefs = []types.InvestigationNativeRowReference{{ObservationID: "other", View: types.RuntimeMeasurementSummary, RowIndices: []int{0}}}
	if _, _, ok := set.encode(ids[:1], 530, 1800); ok {
		t.Fatal("an unaddressed subset erased an addressed handoff")
	}
}

func TestHMC404UnaddressedFiltering(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	sel, _ := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	units := []types.InvestigationInterpretationUnit{
		{Text: "PRIVATE_UNIT", Boundaries: []string{"<think>PRIVATE_BOUNDARY</think>"}},
		{Text: strings.Repeat("a", 810)},
		{Text: strings.Repeat("b", 810)},
	}
	raw, err := json.Marshal(map[string]any{"reason": "Ready.", "confidence": "high", "result_kind": "resolved",
		"native_fact_handoff": map[string]any{"runtime_measurements": sel, "interpretation_role": "independent_analysis", "interpretation_units": units}})
	if err != nil {
		t.Fatal(err)
	}
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatalf("public completion: %v %s", err, done.Summary)
	}
	p := answerDocSeparatedNativeFactHandoff(ctx, nil)
	if !p.sanitized || strings.Contains(p.text, "PRIVATE_") || !strings.Contains(p.text, "2 of 3 declared units shown whole (source indices [1 2])") {
		t.Fatal("compaction restored sanitized text or displaced intact units")
	}
}
