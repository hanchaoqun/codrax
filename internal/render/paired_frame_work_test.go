package render

import (
	"github.com/hanchaoqun/codrax/internal/types"
	"strings"
	"testing"
)

func TestPairedFrameWorkComparison(t *testing.T) {
	frame := func(id uint64, ms int64, work, wait float64) *types.TraceFrameJointAnalysis {
		return &types.TraceFrameJointAnalysis{Frame: types.TraceFrameAnchor{ID: id, TID: 9, StartNS: 1e9, EndNS: 1e9 + ms*1e6}, AnalysisWindow: types.ObservationSpan{StartTs: 1, EndTs: float64(1e9+ms*1e6) / 1e9},
			RenderTask: types.ObservationSpan{StartTs: 1.07, EndTs: 1.09}, MainStatesNS: map[string]int64{"running": 40000000},
			MainWork:   []types.TraceFrameOperation{{Kind: "measure", Count: 2, WallMs: work, SleepMs: wait, RunningMs: work - wait}},
			RenderWork: []types.TraceFrameOperation{{Kind: "cache_hit", Count: 3, WallMs: work / 10}},
			PhaseWaits: []types.TracePhaseWait{{Phase: "measure", Kind: "transact", Object: "app.Service:3", State: "s_sleep", Wait: types.ObservationSpan{StartTs: 1.002, EndTs: 1.002 + wait/1000}}}}
	}
	d := int64(5e6)
	e := &types.TraceFrameComparisonEvidence{Window: &types.TraceComparisonFact{Delta: &d}, BaselineJoint: frame(51, 100, 11, 1), CurrentJoint: frame(72, 105, 15, 3)}
	e.CurrentJoint.MainWork = append(e.CurrentJoint.MainWork, types.TraceFrameOperation{Kind: "inflate", WallMs: 18, Count: 1})
	got := RenderFrameCostDifference(e)
	for _, want := range []string{"比基线帧 51 慢 5.000 ms", "视图测量耗时增加 4.000 ms", "Service:3 调用期间的等待增加 2.000 ms", "占视图测量睡眠变化的 100.0%", "着色器缓存命中路径", "平均每次"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	if strings.Contains(got, "视图加载") || strings.Contains(got, "着色器编译") {
		t.Fatal(got)
	}
	baseNS, targetNS := int64(100e6), int64(105e6)
	e.Window.Baseline = &types.TraceComparisonMeasurement{Value: &baseNS}
	e.Window.Current = &types.TraceComparisonMeasurement{Value: &targetNS}
	e.Pair.Baseline, e.Pair.Current = e.BaselineJoint.Frame, e.CurrentJoint.Frame
	e.BaselineJoint.PhaseWaits[0].MarkerLine = 31
	e.CurrentJoint.PhaseWaits[0].MarkerLine = 45
	e.CurrentJoint.PhaseWaits = append(e.CurrentJoint.PhaseWaits, types.TracePhaseWait{Phase: "measure", Kind: "transact", Object: "app.Service:3", State: "s_sleep", MarkerLine: 45, Wait: types.ObservationSpan{StartTs: 1.006, EndTs: 1.007}})
	e.BaselineJoint.RenderWork = append(e.BaselineJoint.RenderWork, types.TraceFrameOperation{Kind: "shader_cache_hit", Count: 3, WallMs: 1.5})
	e.CurrentJoint.RenderWork = append(e.CurrentJoint.RenderWork, types.TraceFrameOperation{Kind: "shader_cache_hit", Count: 3, WallMs: 2.4})
	report := RenderAnswerDocument(&types.AnswerDocumentV2{VerifiedTraceComparison: e, Blocks: []types.AnswerBlock{{ID: "pair_cause", Kind: types.BlockSection, Text: "等待集中在一次调用内。"}}}, "zh")
	body, _, _ := strings.Cut(report, "## 附录")
	for _, part := range []string{"等待集中在一次调用内。", "两侧各有 1 个包含等待的打点", "基线 1 段、目标 2 段", "外层单次平均从 0.500 ms 变为 0.800 ms"} {
		if !strings.Contains(body, part) {
			t.Fatal(body)
		}
	}
	e.CurrentJoint.PhaseWaits = e.CurrentJoint.PhaseWaits[:1]
	if !strings.HasPrefix(report, "这两份 Trace") || !strings.Contains(report, "附录 · 双帧") || !strings.Contains(report, "基线帧 51 ·") {
		t.Fatal(report)
	}
	d = -d
	e.CurrentJoint, e.BaselineJoint = e.BaselineJoint, e.CurrentJoint
	if got := RenderFrameCostDifference(e); !strings.Contains(got, "快 5.000 ms") || !strings.Contains(got, "减少 2.000 ms") {
		t.Fatal(got)
	}
	e.CurrentJoint.AnalysisWindow.EndTs += .01
	if RenderFrameCostDifference(e) != "" {
		t.Fatal("wide window used as selected frame")
	}
}
