package agent

import (
	"html"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestIOEndpointWindowInvestigationAndReaderSurfaces(t *testing.T) {
	ctx, query, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	var id string
	for _, obs := range query.Observations {
		if obs.Predicate == types.RuntimeIOInFlightGroupsPredicate {
			id = obs.ID
		}
	}
	sel := types.AnswerRuntimeMeasurementReceipt{ObservationID: id, View: types.RuntimeMeasurementDistribution}
	selection, ok := types.BindInvestigationNativeFactHandoff(&types.InvestigationNativeFactHandoff{
		RuntimeMeasurements: []types.AnswerRuntimeMeasurementReceipt{sel},
	}, contract)
	if !ok || len(selection) != 1 {
		t.Fatal("investigation cannot address the actual query's endpoint matrix")
	}
	table := selection[0].BoundTable
	if !table.HasNativeMeasurementFacts() || table.MemberSet != nil || len(table.Rows) != 5 {
		t.Fatal("expected display-only data for four groups and a same-device subtotal")
	}
	want := []string{"block", "block_rq", "8,0", "同层同设备 2 种操作合并", "全部已纳入操作", "3", "2", "1", "0", "6", "8", "3", "2", "10", "20"}
	if !reflect.DeepEqual(table.Rows[4], want) {
		t.Fatalf("rollup mixed devices, layers, or different counters: %v", table.Rows[4])
	}
	for _, kind := range []types.AnswerBlockKind{types.BlockSummary, types.BlockTable, types.BlockDiagram} {
		b := types.AnswerBlock{ID: "paired", Kind: kind, RuntimeMeasurement: &selection[0]}
		out := html.UnescapeString(render.RenderAnswerDocument(&types.AnswerDocumentV2{Blocks: []types.AnswerBlock{b}}, "zh"))
		for _, label := range []string{"仅发起在窗内", "两端均在窗外", "在途区间并集", "累计请求时间", "同层同设备 2 种操作合并"} {
			if !strings.Contains(out, label) {
				t.Fatalf("%s lost %s: %s", kind, label, out)
			}
		}
		if kind == types.BlockDiagram && (strings.Contains(out, "-->") || !strings.Contains(out, "flowchart")) {
			t.Fatal("an independently measured row acquired a relationship edge or lost its diagram")
		}
	}
}
