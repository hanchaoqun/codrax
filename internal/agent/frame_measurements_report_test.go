package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/preview"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameMeasurementsSurviveAuthoredOmission(t *testing.T) {
	side := func(id uint64, duration int64, symbols []tracequery.WorkbenchFunctionSymbol) *types.WorkbenchFrameSide {
		t.Helper()
		window := types.WorkbenchFrameRange{StartNS: 10_000_000, EndNS: 30_000_000}
		s := &types.WorkbenchFrameSide{SourceID: "capture", SourceVersion: "1", Frame: &types.TraceFrameAnchor{ID: id, TID: 88, StartNS: 23_000_000, EndNS: 26_000_000},
			Window:  &types.WorkbenchFrameWindow{WorkbenchFrameRange: window, Rule: "test_window", Coverage: "complete"},
			Metrics: map[string]types.WorkbenchFrameMetric{"function.group": {ValueNS: &duration, Coverage: "complete", Caliber: "exclusive_running"}}}
		s.SetMeasuredIOIntervalBreakdown(&types.WorkbenchIOWaitBreakdown{WorkbenchFrameRange: window, TID: 88, Coverage: "complete", TotalNS: 4_000_000, IRQSleepNS: 4_000_000,
			Intervals: []types.WorkbenchIOInterval{{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 20_000_000, EndNS: 24_000_000}, Kind: types.WorkbenchIOIRQSleep, StartLine: 1, EndLine: 2, Waker: "irq-thread"}}})
		b, err := json.Marshal(map[string]any{"group": tracequery.WorkbenchFunctionMeasure{Breakdown: &tracequery.WorkbenchFunctionBreakdown{CallCount: 2, BeforeFrame: 1, OverlappingFrame: 1, TopSymbols: symbols}}})
		if err != nil {
			t.Fatal(err)
		}
		s.Facts["codrax_functions"] = b
		return s
	}
	ctx := blobEscapeObservationOnlyContext(t, types.NewMutableState("frame"))
	measured := types.WorkbenchFrameDelta{BaselineStatus: "measured"}
	w := &types.WorkbenchFrameResult{Selection: types.WorkbenchFrameReceipt{Grade: "reference_only", Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{Verified: true}},
		Target:     *side(4179, 3_000_000, []tracequery.WorkbenchFunctionSymbol{{Name: "Shared", ExclusiveRunningNS: 900_000}}),
		Baseline:   side(4201, 2_000_000, []tracequery.WorkbenchFunctionSymbol{{Name: "Shared", ExclusiveRunningNS: 1_200_000}, {Name: "BaselineOnly", ExclusiveRunningNS: 500_000}}),
		Comparison: "descriptive", Deltas: map[string]types.WorkbenchFrameDelta{"function.group": measured, "main.io": measured}}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: w}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Kind: types.BlockSummary, Text: "正文只报告总量。"}}}
	report := RenderAnswerDocumentWithLastMileSupplements(ctx, doc, nil, "zh")
	if doc.FrameMeasurements != nil {
		t.Fatal("render modified the authored document")
	}
	for _, want := range []string{"统计窗 20.000 ms", "doFrame 3.000 ms", "1 / 4.000 ms / 1.000 ms", "irq-thread", "| Shared | 0.900 ms | 1.200 ms | -0.300 ms |", "| BaselineOnly | — | 0.500 ms | — |", "2 / 1 / 1 / 0", "参考对照"} {
		if !strings.Contains(report, want) {
			t.Errorf("missing %q in report", want)
		}
	}
	page, err := preview.RenderStandaloneMarkdownHTML("Frame", []byte(report))
	if err != nil || !strings.Contains(page, "<table") || !strings.Contains(page, "-0.300 ms") {
		t.Fatalf("HTML table: %v", err)
	}
	w.Selection.Baseline.Verified = false
	report = RenderAnswerDocumentWithLastMileSupplements(ctx, doc, nil, "zh")
	if strings.Contains(report, "BaselineOnly") || strings.Contains(report, "目标 − 参照") || !strings.Contains(report, "目标帧 4179") {
		t.Fatal("unverified side escaped the selected frame")
	}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = nil
	if strings.Contains(RenderAnswerDocumentWithLastMileSupplements(ctx, doc, nil, "zh"), "帧窗口实测明细") {
		t.Fatal("frame report appeared without a selection")
	}
}

func TestWholeFrameDenominatorInReport(t *testing.T) {
	ctx := blobEscapeObservationOnlyContext(t, types.NewMutableState("frame"))
	mainCPU, callbackCPU := int64(10_000_000), int64(2_000_000)
	side := types.WorkbenchFrameSide{
		Frame:           &types.TraceFrameAnchor{ID: 42, TID: 88, StartNS: 23_000_000, EndNS: 26_000_000},
		Window:          &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 10_000_000, EndNS: 30_000_000}, Rule: types.WorkbenchJankMarkerWindowRule, Coverage: "complete"},
		Metrics:         map[string]types.WorkbenchFrameMetric{"main.running": {ValueNS: &mainCPU, Coverage: "complete"}},
		JankEvent:       &types.WorkbenchFrameJankEvent{Frames: 1, MarkerNS: 26_600_000, RenderEndNS: 30_000_000, RenderTID: 99, Line: 10, RenderEndLine: 12},
		ClosedRunningNS: &callbackCPU,
	}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: &types.WorkbenchFrameResult{Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}}, Target: side}}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Kind: types.BlockSummary, Text: "目标帧 42。"}}}
	report := RenderAnswerDocumentWithLastMileSupplements(ctx, doc, nil, "zh")
	page, err := preview.RenderStandaloneMarkdownHTML("Frame", []byte(report))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"10.000 ms / 20.000 ms = 50.0%", "doFrame 3.000 ms", "doFrame 闭区间内主线程 CPU 运行 2.000 ms", "RenderThread TID 99", "0.030000000 s (L12)"} {
		if !strings.Contains(page, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
}
