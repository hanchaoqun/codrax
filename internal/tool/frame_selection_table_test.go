package tool

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameSelectionTableFullEmit(t *testing.T) {
	m := types.NewMutableState("compare frames")
	m.SetRequestModel(types.RequestModel{RuntimeQuestionProfile: &types.RuntimeQuestionProfile{
		Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: true,
	}})
	m.SetTraceFindingContract(testSelectableTraceRootCauseContract())
	ctx := &types.BusContext{Mutable: m, Language: "zh"}
	raw := json.RawMessage(`{
		"blocks":[{"id":"lead","kind":"summary","text":"检查线程调度。"},{"id":"ordered","kind":"table","title":"候选项"}],
		"frame_selection_table_block_id":"ordered",
		"trace_root_causes":{"schema_version":2,"root_causes":[{"candidate_id":"candidate-sched","description":"线程等待调度。"}]}
	}`)
	res, err := executeAnswerDocumentV2("emit_answer_document", ctx, raw, time.Now())
	if err != nil || !res.Success {
		t.Fatalf("emit: %v %s", err, res.Summary)
	}
	doc := m.AnswerDocumentV2()
	if len(doc.Blocks) < 2 || !doc.Blocks[1].FrameSelectionTable || len(doc.Blocks[1].Items) != 1 {
		t.Fatalf("missing table: %+v", doc.Blocks)
	}
	cause := m.TraceRootCauseReport().RootCauses[0]
	cells := doc.Blocks[1].Items[0].Cells
	if cells[0] != "1" || cells[3] != cause.Summary || cells[5] != cause.Description {
		t.Fatalf("table and sidecar disagree: %v %+v", cells, cause)
	}
}

func TestFrameSelectionTableUsesBoundOrderAndUpdates(t *testing.T) {
	value := 0.004151
	report := &types.TraceRootCauseReportV2{RootCauses: []*types.TraceRootCauseItemV2{{
		Rank: 1, ThreadName: "worker-23", ArtifactLabel: "target", Category: types.TraceRootCauseComputeSupplyShortage,
		Summary: "供给不足（帧因果未证）", ImpactSeconds: &value, ImpactCaliber: types.TraceImpactCaliberEffectiveAttribution,
		WindowScope: &types.TraceQueryWindowScope{QueryWindowStartTs: 4, QueryWindowEndTs: 4.128},
		Description: "独立估算",
	}}}
	columns, rows := frameSelectionRows(report, "zh")
	if len(columns) != len(rows[0].Cells) || !slices.Equal(rows[0].Cells, []string{
		"1", "target [4, 4.128)", "worker-23", "供给不足（帧因果未证）", "供给折算估算下界 4.151 ms", "独立估算",
	}) {
		t.Fatalf("derived table: %+v", rows)
	}
	prev := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "order", Kind: types.BlockTable, FrameSelectionTable: true}, {ID: "custom", Kind: types.BlockTable}}}
	patch := &types.AnswerDocumentV2Patch{UnchangedBlockIDs: []string{"custom", "order"}}
	refreshFrameSelectionTable(prev, patch, report, "zh")
	if !slices.Equal(patch.UnchangedBlockIDs, []string{"custom"}) || len(patch.ReplaceBlocks) != 1 || !slices.Equal(patch.ReplaceBlocks[0].Items[0].Cells, rows[0].Cells) {
		t.Fatalf("wrong patch %+v", patch)
	}
	patch = &types.AnswerDocumentV2Patch{ModelBlockOrder: []string{"order", "custom"}}
	refreshFrameSelectionTable(prev, patch, &types.TraceRootCauseReportV2{}, "zh")
	if !slices.Equal(patch.RemoveBlockIDs, []string{"order"}) || !slices.Equal(patch.ModelBlockOrder, []string{"custom"}) {
		t.Fatalf("stale selection %+v", patch)
	}
}

func TestFrameEvidenceIndexKeepsSidesAndMissingLinks(t *testing.T) {
	var b strings.Builder
	writeFrameEvidenceIndex(&b, &traceFrameComparisonEvidence{
		Phases:    []*types.TraceComparisonFact{{Metric: "layout", Baseline: &types.TraceComparisonMeasurement{StartLine: 4, EndLine: 9}, Current: &types.TraceComparisonMeasurement{StartLine: 12, EndLine: 19}}},
		LockWaits: []types.TraceFrameLockWaitComparison{{Current: []types.TraceFrameLockWait{{WaiterTID: 5, Span: types.ObservationSpan{LineStart: 12, LineEnd: 15}}}}},
		Missing:   []string{"baseline: wakeup"},
	})
	for _, want := range []string{"layout baseline=4-9 current=12-19", "current waiter=5", "marker=12-15", "baseline: wakeup"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("missing %q in %s", want, b.String())
		}
	}
}
