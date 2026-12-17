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
	for _, want := range []string{"| 整帧 | 105.000 | 100.000 | +5.000", "| 视图测量 | 15.000 | 11.000 | +4.000", "Service:3 调用期间的等待 | 3.000 | 1.000 | +2.000", "着色器缓存命中路径", "平均每次", "视图加载 | 18.000（1 次） | 未观测 | —"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "这两份 Trace 的主要差异是") {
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
	report := RenderAnswerDocument(&types.AnswerDocumentV2{VerifiedTraceComparison: e, Blocks: []types.AnswerBlock{{ID: "summary", Kind: types.BlockSummary, Text: "尚不能把差异归给某次调用。"}, {ID: "pair_cause", Kind: types.BlockSection, Text: "等待集中在一次调用内。"}}}, "zh")
	body, _, _ := strings.Cut(report, "## 附录")
	for _, part := range []string{"等待集中在一次调用内。", "两侧各有 1 个包含等待的打点", "基线 1 段、目标 2 段", "外层单次平均从 0.500 ms 变为 0.800 ms"} {
		if !strings.Contains(body, part) {
			t.Fatal(body)
		}
	}
	e.CurrentJoint.PhaseWaits = e.CurrentJoint.PhaseWaits[:1]
	if !strings.HasPrefix(report, "尚不能把差异归给某次调用。") || !strings.Contains(report, "附录 · 双帧") || !strings.Contains(report, "基线帧 51 ·") {
		t.Fatal(report)
	}
	d = -d
	e.CurrentJoint, e.BaselineJoint = e.BaselineJoint, e.CurrentJoint
	if got := RenderFrameCostDifference(e); !strings.Contains(got, "| 整帧 | 100.000 | 105.000 | -5.000") || !strings.Contains(got, "视图加载 | 未观测 | 18.000（1 次） | —") {
		t.Fatal(got)
	}
	e.CurrentJoint.AnalysisWindow.EndTs += .01
	if RenderFrameCostDifference(e) != "" {
		t.Fatal("wide window used as selected frame")
	}
}

func TestPairedFrameUnmatchedWaitAndParentScope(t *testing.T) {
	a, b := &types.TraceFrameJointAnalysis{}, &types.TraceFrameJointAnalysis{}
	w := types.TracePhaseWait{Phase: "measure", Kind: "lock", Object: "worker", State: "s_sleep", Wait: types.ObservationSpan{StartTs: 1, EndTs: 1.03}}
	b.PhaseWaits = []types.TracePhaseWait{w}
	w.Phase = "layout"
	a.PhaseWaits = []types.TracePhaseWait{w}
	rows := pairedPhaseWaits(a, b)
	if len(rows) != 2 || rows[0].matched() || rows[1].matched() {
		t.Fatal(rows)
	}
	ops := pairedOperations([]types.TraceFrameOperation{{Kind: "draw", Within: "a", Count: 1}}, []types.TraceFrameOperation{{Kind: "draw", Within: "b", Count: 1}})
	if len(ops) != 2 || ops[0].matched() || ops[1].matched() {
		t.Fatal(ops)
	}
}
