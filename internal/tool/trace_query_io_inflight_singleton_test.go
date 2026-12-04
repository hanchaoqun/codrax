package tool

import (
	"html"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestIOInFlightSingletonEndpointSummaryHandoffAndFactSurfaces(t *testing.T) {
	const body = "io-40 (40) [000] .... 0.950000: block_rq_issue: 8,0 R 4096 () 8 + 8 [io]\n" +
		"io-40 (40) [000] .... 1.010000: block_rq_issue: 8,0 R 4096 () 16 + 8 [io]\n" +
		"irq-2 (2) [000] .... 1.020000: block_rq_complete: 8,0 R () 16 + 8 [0]\n" +
		"io-40 (40) [000] .... 1.040000: block_rq_issue: 8,0 R 4096 () 24 + 8 [io]\n" +
		"irq-2 (2) [000] .... 1.050000: block_rq_complete: 8,0 R () 24 + 8 [0]\n" +
		"io-40 (40) [000] .... 1.070000: block_rq_issue: 8,0 R 4096 () 32 + 8 [io]\n" +
		"io-40 (40) [000] .... 1.080000: block_rq_issue: 8,0 R 4096 () 40 + 8 [io]\n" + // genuinely unpaired
		"irq-2 (2) [000] .... 1.100000: block_rq_complete: 8,0 R () 32 + 8 [0]\n" + // right edge
		"irq-2 (2) [000] .... 1.150000: block_rq_complete: 8,0 R () 8 + 8 [0]\n"
	bus, result, _ := ioActivityPublicQuery(t, body, map[string]any{"time_start": 1, "time_end": 1.1})
	input := types.ObservationLedgerInputFromBusContext(bus, types.ObservationPromptRecordLimit)
	input.ToolResults = []types.ToolResult{result}
	contract := types.BuildRuntimeMeasurementContract(input)
	var summary, roster types.RuntimeMeasurementTable
	for _, r := range result.Observations {
		if r.Predicate != "io_inflight" && r.Predicate != types.RuntimeIOInFlightGroupsPredicate {
			continue
		}
		for _, table := range contract.Choices() {
			if table.ObservationID != r.ID {
				continue
			}
			switch {
			case r.Predicate == "io_inflight" && table.View == types.RuntimeMeasurementSummary:
				summary = table
			case r.Predicate == types.RuntimeIOInFlightGroupsPredicate && table.View == types.RuntimeMeasurementMembers:
				roster = table
			case r.Predicate == types.RuntimeIOInFlightGroupsPredicate && table.View == types.RuntimeMeasurementDistribution:
				t.Fatal("a complete singleton gained a duplicate selection")
			}
		}
	}
	wantCols := []string{"两端均在窗内", "仅发起在窗内", "仅完成在窗内", "两端均在窗外"}
	wantCells := []string{"2", "1", "0", "1"}
	if len(summary.Columns) != 10 || len(summary.Rows) != 1 || !reflect.DeepEqual(summary.Columns[:6], ioInFlightSummaryColumns()) ||
		!reflect.DeepEqual(summary.Columns[6:], wantCols) || !reflect.DeepEqual(summary.Rows[0][6:], wantCells) ||
		len(roster.Columns) != 11 || len(roster.Rows) != 1 || !reflect.DeepEqual(roster.Rows[0][4:10], summary.Rows[0][:6]) ||
		!reflect.DeepEqual(roster.Rows[0][8:], []string{"4", "4", "3"}) || summary.MemberSet != nil || !summary.HasNativeMeasurementFacts() {
		t.Fatalf("singleton lost its typed cells, original marginal, source or roster: %+v / %+v", summary, roster)
	}
	selection := types.AnswerRuntimeMeasurementReceipt{ObservationID: summary.ObservationID, View: types.RuntimeMeasurementSummary}
	handoff := &types.InvestigationNativeFactHandoff{RuntimeMeasurements: []types.AnswerRuntimeMeasurementReceipt{selection}}
	refs, ok := types.BindInvestigationNativeFactHandoff(handoff, contract)
	if !ok || len(refs) != 1 || !reflect.DeepEqual(refs[0].BoundTable.Rows, summary.Rows) {
		t.Fatal("the investigation did not bind the same request/endpoint partition")
	}
	for _, kind := range []types.AnswerBlockKind{types.BlockTable, types.BlockSummary, types.BlockDiagram} {
		block := types.AnswerBlock{ID: "single", Kind: kind, RuntimeMeasurement: &refs[0]}
		doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{block}}
		visible := html.UnescapeString(render.RenderAnswerDocument(doc, "zh"))
		for i, col := range wantCols {
			needle := col + ": " + wantCells[i]
			if kind == types.BlockTable {
				needle = col
			}
			if !strings.Contains(visible, needle) {
				t.Fatalf("%s lost same-generation endpoint cell %q: %s", kind, needle, visible)
			}
		}
		if kind == types.BlockDiagram && (!strings.Contains(visible, "flowchart") || strings.Contains(visible, "-->")) {
			t.Fatal("a partition count should be a fact node without causal edges")
		}
	}
}

func TestIOInFlightSingletonNotATruncatedQuery(t *testing.T) {
	g := tracequery.IOInFlightGroup{SourcePath: "one", Layer: "block", EndpointFamily: "block_rq", Dev: "8,0", Operation: "R",
		EndpointWindowCounts: &tracequery.IOInFlightEndpointWindowCounts{}}
	s := tracequery.IOInFlightStats{Window: &tracequery.IOInFlightWindow{StartTs: 1, EndTs: 2}, Groups: []tracequery.IOInFlightGroup{g}, GroupCount: 2, OmittedGroups: 1}
	r := types.ObservationRecord{ID: "q", SourceRef: types.ObservationSourceRef{Path: "one"}}
	if t0, ok := ioInFlightEndpointDistribution(r, &s); !ok || len(t0.Rows) != 1 || t0.MemberSet != nil {
		t.Fatal("one retained row of a larger census lost its correctly scoped distribution")
	}
}
