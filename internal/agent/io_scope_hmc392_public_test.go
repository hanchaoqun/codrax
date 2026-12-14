package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Public investigation acceptance -> actual Extractor and Finalizer requests.
// A valid address is not a permit to borrow a subtotal or an adjacent endpoint.
func TestHMC392PublicCitedPopulationIsAtomic(t *testing.T) {
	for _, tc := range []struct {
		predicate string
		view      types.RuntimeMeasurementView
		limit     string
	}{
		{"io_activity", types.RuntimeMeasurementSummary, "endpoint"},
		{types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution, "device"},
		{"io_inflight", types.RuntimeMeasurementSummary, "device"},
	} {
		t.Run(tc.predicate, func(t *testing.T) {
			ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
			before := string(hmc218CausalProjection(t, ctx))
			selectors, refs := hmc364RefsFor(t, ctx, tc.predicate, tc.view)
			if len(refs) == 0 {
				t.Fatal("missing real native table")
			}
			r := selectors[0]
			contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
			if !types.BindRuntimeMeasurementReceipt(&r, contract) {
				t.Fatal("unbound source")
			}
			table := r.BoundTable
			if len(table.Rows) > 1 {
				refs[0].RowIndices = []int{1}
			}
			unit := types.InvestigationInterpretationUnit{Text: "Compare this subset.", NativeRefs: refs[:1]}
			h := hmc364CompleteUnit(t, ctx, selectors[:1], unit)
			check := func(prompt string) {
				limits := hmc364UnitLimits(t, prompt, unit)
				if len(limits) != 1 || limits[0].Time != "[1,1.01) s" || !strings.Contains(limits[0].Use, tc.limit) {
					t.Fatalf("wrong population boundary: %+v", limits)
				}
				_, tail, ok := strings.Cut(prompt, "  native_reference_context=")
				line, _, _ := strings.Cut(tail, "\n")
				var contexts []struct {
					Label   string
					Columns []string
					Rows    [][]string
				}
				expected, _ := json.Marshal([][]string{table.Rows[refs[0].RowIndices[0]]})
				if !ok || json.Unmarshal([]byte(line), &contexts) != nil || len(contexts) != 1 || contexts[0].Label != table.Label || strings.Join(contexts[0].Columns, "|") != strings.Join(table.Columns, "|") {
					t.Fatalf("lost native row coordinates: %q", line)
				}
				actual, _ := json.Marshal(contexts[0].Rows)
				if string(actual) != string(expected) {
					t.Fatalf("wrong cited rows: %s want %s", actual, expected)
				}
			}
			check(dependencyObservationMessages(t, ctx.ShallowClone()))
			extractor := (&extractorEvaluator{}).BuildInitialInstruction(ctx.ShallowClone(), nil)
			if strings.Contains(extractor, "- unit[0]:") {
				check(extractor)
			} else if !strings.Contains(extractor, "0 of 1 declared units shown whole") {
				t.Fatal("silent omission")
			}
			contexts := investigationNativeReferenceContexts(h, contract)
			raw, _ := json.Marshal(unit)
			tight := previewInvestigationInterpretationWithReferenceContexts(h, len(raw)+450, func(s string) string { return s }, true, contexts)
			if strings.Contains(tight.text, "- unit[0]:") {
				check(tight.text)
			}
			if tight.publishedBytes > len(raw)+450 {
				t.Fatal("narrative budget expanded")
			}
			if before != string(hmc218CausalProjection(t, ctx)) {
				t.Fatal("causal projection changed")
			}
		})
	}
}

func TestHMC392PublicOriginalResidenceDelivery(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	p := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, want := range []string{"完整驻留 2–6 ms", "完整驻留 10–10 ms"} {
		if !strings.Contains(p, want) {
			t.Errorf("initial instruction omitted %q", want)
		}
	}
	selectors, _ := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	if len(selectors) != 1 || !types.BindRuntimeMeasurementReceipt(&selectors[0], view.RuntimeMeasurementContract) {
		t.Fatal("no public distribution")
	}
	table := selectors[0].BoundTable
	notes := strings.Join(table.Notes, "\n")
	for _, want := range []string{"完整驻留", "2–6", "10–10", "未裁窗", "设备"} {
		if !strings.Contains(notes, want) {
			t.Fatalf("native distribution missing %q: %s", want, notes)
		}
	}
}
