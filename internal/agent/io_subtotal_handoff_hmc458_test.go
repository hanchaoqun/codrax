package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A whole table selected for inspection and all four detail rows cited in
// prose still do not select the subtotal. Exercise both interpretation lanes.
func TestHMC458IOSubtotalHandoff(t *testing.T) {
	for _, tt := range []struct {
		name     string
		indices  []int
		relation bool
		want     string
	}{
		{"all_details", []int{0, 1, 2, 3}, true, `"cited_by_units":[],"detail_only_units":[0]`},
		{"mixed", []int{4, 2}, false, `"cited_by_units":[0],"detail_only_units":[]`},
		{"unrelated_device", []int{3}, false, `"cited_by_units":[],"detail_only_units":[]`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
			ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.RuntimeWorkRelationRequested = tt.relation
			ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
			sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
			refs[0].RowIndices = tt.indices
			explore := ctx.ShallowClone()
			explore.AgentName, explore.Stage = types.AgentExplorer, types.StageExplore
			emit := &tool.EmitInvestigationComplete{}
			schema := (&explorerEvaluator{}).FilterToolSchemas(explore, []llm.ToolSchema{{Name: emit.Name(), Description: emit.Description(), Parameters: emit.Parameters()}})[0]
			before := string(hmc218CausalProjection(t, ctx))
			h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{
				Text: strings.Repeat("analysis.", 215), NativeRefs: refs, Boundaries: []string{"A limitation."},
			})
			raw, _ := json.Marshal(h)
			msg := dependencyObservationMessages(t, ctx.ShallowClone())
			key := `subtotal_sources observation_id="` + sel[0].ObservationID + `" view="distribution" `
			_, tail, found := strings.Cut(msg, key)
			line, _, _ := strings.Cut(tail, "\n")
			if !found || strings.Count(msg, key) != 1 || !strings.Contains(line, `"4":{`+tt.want) {
				t.Errorf("wrong subtotal link: %s", line)
			}
			var links map[int]struct {
				Note string `json:"note_ref"`
			}
			if json.Unmarshal([]byte(line), &links) != nil || len(links) != 1 || links[4].Note == "" ||
				!strings.Contains(msg, "native_measurement_note "+links[4].Note+`="第 5 行`) {
				t.Error("missing exact producer note for the subtotal")
			}
			for stage, text := range map[string]string{"explore": schema.Description, "final": msg} {
				for _, rule := range []string{"not evidence of an event exactly at the boundary", "device state needs separate evidence"} {
					if strings.Count(text, rule) != 1 {
						t.Errorf("%s: missing or repeated %q", stage, rule)
					}
				}
			}
			after, _ := json.Marshal(ctx.Mutable.AcceptedInvestigationNativeFactHandoff())
			if string(raw) != string(after) || before != string(hmc218CausalProjection(t, ctx)) || strings.Contains(msg, "analysis.analysis.") {
				t.Error("changed reference, causal projection or unit budget")
			}
			p := &answerDocNativePresentationReceipt{presentationLimit: 1}
			if strings.Contains(renderAnswerDocRuntimeMeasurementChoices(ctx, p), key) {
				t.Error("unpublished notes supplied a link")
			}
		})
	}
}

func TestHMC458IOSubtotalReceiptIsolation(t *testing.T) {
	ctx, first, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	raw, _ := json.Marshal(map[string]any{"source": "path", "path": first.Observations[0].SourceRef.Path,
		"time_start": 1.0, "time_end": 1.01, "view": "window_stats", "bucket_ms": 1})
	res, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !res.Success {
		t.Fatalf("second query: %v %s", err, res.Summary)
	}
	ctx.Mutable.AppendDispatchToolResult(res)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: ctx.Mutable.DispatchToolResults()})
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	if len(sel) != 2 || sel[0].ObservationID == sel[1].ObservationID {
		t.Fatal("expected two distinct distributions")
	}
	refs[0].RowIndices = []int{4}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Inspect two distinct populations.", NativeRefs: refs[:1]})
	p := &answerDocNativePresentationReceipt{}
	msg := renderAnswerDocRuntimeMeasurementChoices(ctx, p)
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	// The dictionary can exhaust the navigation quota. Keep its exact
	// public receipts and test the link projection with both budgets.
	var b strings.Builder
	full := cloneNativePresentationReceipt(p)
	full.navigationBytes = 0
	writeInvestigationSubtotalSources(&b, full, nil, h, c)
	for i, units := range []string{"[0]", "[]"} {
		key := `subtotal_sources observation_id="` + sel[i].ObservationID + `" view="distribution" `
		want := key + `{"4":{"cited_by_units":` + units
		if strings.Count(b.String(), want) != 1 || strings.Count(msg, key) != strings.Count(msg, want) {
			t.Errorf("wrong receipt %d: expected %s", i, want)
		}
	}
	var restored types.InvestigationNativeFactHandoff
	wire, _ := json.Marshal(h)
	if err := json.Unmarshal(wire, &restored); err != nil {
		t.Fatal(err)
	}
	b.Reset()
	writeInvestigationSubtotalSources(&b, full, nil, &restored, c)
	if b.Len() != 0 {
		t.Fatal("restored addresses acquired producer links")
	}
	p.navigationBytes = nativePresentationNavigationByteLimit - 1
	writeInvestigationSubtotalSources(&b, p, nil, h, c)
	if b.Len() != 0 || p.navigationBytes != nativePresentationNavigationByteLimit-1 {
		t.Fatal("partial navigation or surplus charge")
	}
}
