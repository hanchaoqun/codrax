package types

import (
	"strings"
	"testing"
)

func TestRuntimeComparisonDisplayCorrectsConflictingBaselineLabel(t *testing.T) {
	value, relayout := int64(4_781_000), int64(7_370_000)
	measure := TraceComparisonMeasurement{
		Metric: "measure", Source: "baseline", Generation: "capture", ThreadID: 7,
		StartNS: 100_000_000, EndNS: 104_781_000, Value: &value,
	}
	observedRelayout := measure
	observedRelayout.Metric, observedRelayout.Caliber = "relayoutWindow", "closed_sync_span"
	observedRelayout.StartNS, observedRelayout.EndNS, observedRelayout.Value = 105_000_000, 112_370_000, &relayout
	frame := measure
	frame.StartNS, frame.EndNS = 99_000_000, 200_000_000
	wrong := "基线 relayoutWindow 耗时 4.781ms。"
	right := "基线 relayoutWindow 耗时 7.370 ms。"
	doc := &AnswerDocumentV2{Blocks: []AnswerBlock{
		{Kind: BlockSection, Text: wrong + right, RuntimeComparison: &AnswerRuntimeComparisonReceipt{Bound: &TraceComparisonFact{Explanation: wrong + right}}},
		{Kind: BlockTable, Items: []AnswerBlockItem{
			{Cells: []string{"relayoutWindow", "无数据", "0.100000–0.104781，4.781 ms"}},
			{Cells: []string{"relayoutWindow", "无数据", "0.105000–0.112370，7.370 ms"}},
		}},
	}}
	reconcileFrameMeasurementDisplay(doc, measure, &frame, map[string]TraceComparisonMeasurement{"relayout": observedRelayout}, "zh-CN")
	got := doc.Blocks[0]
	if strings.Contains(got.Text, wrong) || !strings.Contains(got.Text, "基线帧的 `measure` 区间耗时 4.781 ms。") ||
		!strings.Contains(got.Text, right) || got.RuntimeComparison.Bound.Explanation != got.Text {
		t.Fatalf("incorrect displayed explanation: %q", got.Text)
	}
	if items := doc.Blocks[1].Items; len(items) != 1 || !strings.Contains(items[0].Cells[2], "7.370 ms") {
		t.Fatalf("unexpected display rows: %+v", items)
	}
}

func TestPairedFrameReportUsesBoundDurationAndPreservesExplanations(t *testing.T) {
	b, c := int64(200_242_000), int64(282_418_000)
	base := TraceComparisonMeasurement{ID: "base", Source: "baseline", Metric: "measure", Caliber: "closed_sync_span", Value: &b}
	current := TraceComparisonMeasurement{ID: "current", Source: "target", Metric: "measure", Caliber: base.Caliber, Value: &c}
	catalog := &RuntimeComparisonCatalog{
		Baseline: map[string]TraceComparisonMeasurement{base.ID: base},
		Current:  map[string]TraceComparisonMeasurement{current.ID: current},
	}
	receipt := &AnswerRuntimeComparisonReceipt{
		Baseline: &RuntimeComparisonOperand{MeasurementID: base.ID},
		Current:  &RuntimeComparisonOperand{MeasurementID: current.ID},
	}
	const correct = "measure 差值 +82.18 ms，等待对象待核实。"
	const phase = "目标侧已有阶段分账，因此增量主要来自睡眠等待段的拉长；基线侧缺少该阶段分账。"
	const reconciledPhase = "目标侧已有阶段分账，该阶段的睡眠增量缺少两侧同区间量测；基线侧缺少该阶段分账。"
	original := "measure 在两侧都是帧内最长的业务子阶段，但目标侧并未变长。差值 -82.176 ms。" + correct + phase
	var err error
	receipt.Bound, err = catalog.Bind("phase", original, receipt)
	if err != nil {
		t.Fatal(err)
	}
	doc := &AnswerDocumentV2{Blocks: []AnswerBlock{
		{ID: "phase", Kind: BlockSection, Text: original, RuntimeComparison: receipt},
		{Kind: BlockTable, Columns: []string{"阶段", "基线帧", "目标帧", "差值"}, Items: []AnswerBlockItem{
			{Cells: []string{"measure", "282.418 ms", "200.242 ms", "-82.176 ms"}},
			{Cells: []string{"layout", "无", "无", "无"}},
		}},
	}}
	reconcilePairedFrameReport(doc)
	if got := doc.Blocks[0].Text; got != correct+reconciledPhase || receipt.Bound.Explanation != got {
		t.Fatalf("published explanation differs from report prose: %q", got)
	}
	if got := strings.Join(doc.Blocks[1].Items[0].Cells, " | "); got != "measure | 200.242 ms | 282.418 ms | +82.176 ms" {
		t.Fatalf("wrong table row: %q", got)
	}
	if got := doc.Blocks[1].Items[1].Cells[2]; got != "无" {
		t.Fatalf("unbound number was rewritten: %q", got)
	}
}
