package types

import (
	"reflect"
	"strings"
	"testing"
)

func TestFrameStateDifferencesRankContributorsBeforeOffsets(t *testing.T) {
	for _, tc := range []struct {
		window int64
		want   []int64
	}{{5, []int64{7, 5, -8, -2, 0}}, {-5, []int64{-8, -2, 7, 5, 0}}, {0, []int64{-8, 7, 5, -2, 0}}} {
		var states []*TraceComparisonFact
		for _, delta := range []int64{0, 5, -2, 7, -8} {
			states = append(states, &TraceComparisonFact{Delta: &delta})
		}
		rankFrameStateDifferences(states, tc.window)
		for i, want := range tc.want {
			if got := *states[i].Delta; got != want {
				t.Fatalf("window delta %d, state %d: got %d, want %d", tc.window, i, got, want)
			}
		}
	}
}

func TestBoundFrameClaimsUsePhysicalFrameAndComparison(t *testing.T) {
	base, current := TraceFrameAnchor{ID: 91, TID: 128, StartNS: 1_000_000_000, EndNS: 1_007_000_000}, TraceFrameAnchor{ID: 94, TID: 327, StartNS: 2_000_000_000, EndNS: 2_004_000_000}
	baseNS, currentNS := base.EndNS-base.StartNS, current.EndNS-current.StartNS
	b := &TraceComparisonMeasurement{Source: "baseline", ThreadID: base.TID, Metric: "frame.window_duration", Value: &baseNS}
	c := &TraceComparisonMeasurement{Source: "current", ThreadID: current.TID, Metric: b.Metric, Value: &currentNS}
	fact := (&RuntimeComparisonCatalog{}).buildTraceComparisonFact("window", "", b.Metric, b, c)
	doc := &AnswerDocumentV2{VerifiedTraceComparison: &TraceFrameComparisonEvidence{Pair: TraceFramePair{Baseline: base, Current: current}, Window: fact}, Blocks: []AnswerBlock{
		{Kind: BlockSummary, Text: "目标帧 94（线程 128，[2001000000, 2005000000) ns）5.000 ms。基线参考帧 doFrame 91（线程 327）7.000 ms。基线 327 为 4.000 ms；目标 128 为 7.000 ms。"},
		{Kind: BlockSection, Text: "整帧窗口差值 -2.900 ms。", RuntimeComparison: &AnswerRuntimeComparisonReceipt{Bound: fact}},
		{Kind: BlockTable, Columns: []string{"指标", "基线 327 窗口 7.000 ms", "目标 128 窗口 4.000 ms"}},
	}}
	reconcileBoundFrameClaims(doc)
	for _, want := range []string{"目标帧 94（线程 327", "基线参考帧 doFrame 91（线程 128）", "[2000000000, 2004000000)", "目标 327 为 4.000 ms", "基线 128 为 7.000 ms"} {
		if !strings.Contains(doc.Blocks[0].Text, want) {
			t.Errorf("missing %q in %q", want, doc.Blocks[0].Text)
		}
	}
	if fact.Explanation != "整帧窗口差值 -3.000 ms。" || doc.Blocks[2].Columns[1] != "基线 128 窗口 7.000 ms" || doc.Blocks[2].Columns[2] != "目标 327 窗口 4.000 ms" {
		t.Fatalf("bound comparison or table left inconsistent: %+v, %+v", fact, doc.Blocks[2].Columns)
	}
}

func TestPairedFrameWindowMarkersAreReferenceOnly(t *testing.T) {
	for _, marker := range []string{"frame.window_duration", "Choreographer#doFrame 12", "DrawFrames 12", "H:ReceiveVsync name:rs_receiver", "RSMainThread::ReceiveVsync name:WM"} {
		if !isPairedFrameWindowReference(marker) {
			t.Errorf("%q must be treated as a window reference", marker)
		}
	}
	if isPairedFrameWindowReference("measure") {
		t.Fatal("internal work must remain eligible for phase comparison")
	}
}

func TestPairedFrameSnapshotPreservesAcceptedSectionsAndTableOrder(t *testing.T) {
	doc := &AnswerDocumentV2{Blocks: []AnswerBlock{
		{ID: "lead", Kind: BlockSummary, Text: "两侧共同阶段的耗时差异"},
		{ID: "states", Kind: BlockSection, Title: "差异构成", Text: "主线程运行时间增加"},
		{ID: "uncertainty", Kind: BlockCaveat, Text: "等待依赖未证实"},
		{ID: "table", Kind: BlockTable, Columns: []string{"阶段", "差值"}},
	}}
	request := RequestModel{
		RuntimeArtifactScopeProfile: &RuntimeArtifactScopeProfile{Comparison: &RuntimeArtifactComparisonScope{
			Baseline: RuntimeArtifactComparisonSide{Path: "baseline.ftrace", RuntimeArtifactTimeWindow: RuntimeArtifactTimeWindow{SourceQuote: "baseline.ftrace"}},
			Current:  RuntimeArtifactComparisonSide{Path: "current.ftrace", RuntimeArtifactTimeWindow: RuntimeArtifactTimeWindow{SourceQuote: "current.ftrace"}},
		}},
		NativeFrameSelection: &NativeFrameSelection{Pair: &TraceFramePair{}},
	}
	bus := &BusContext{Language: "zh", AnalysisIR: &AnalysisIR{RequestModel: request}}
	if _, ok := request.RequestedTraceFramePair(); !ok {
		t.Fatal("expected paired-frame request")
	}
	got := AnswerRuntimeComparisonSnapshot(doc, bus)
	if !reflect.DeepEqual(got.Blocks, doc.Blocks) {
		t.Fatalf("snapshot replaced the accepted report: %+v", got.Blocks)
	}
}
