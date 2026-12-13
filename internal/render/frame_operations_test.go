package render

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameWorkOpeningTracksMeasuredCost(t *testing.T) {
	f := &types.TraceFrameJointAnalysis{Frame: types.TraceFrameAnchor{ID: 52, StartNS: 1e9, EndNS: 1100000000}, AnalysisWindow: types.ObservationSpan{StartTs: 1, EndTs: 1.1}, MainStatesNS: map[string]int64{"running": 80000000}, MainWork: []types.TraceFrameOperation{{Kind: "measure", WallMs: 47, RunningMs: 43}}, RenderWork: []types.TraceFrameOperation{{Kind: "shader_cache_hit", Count: 2, WallMs: 12, RunningMs: 10}}}
	doc := &types.AnswerDocumentV2{VerifiedFrameJoint: f, Blocks: []types.AnswerBlock{{Kind: types.BlockSummary, Text: "这帧的主要问题是旧结论。\n\n旧结论的重复判断。"}}}
	got := RenderAnswerDocument(doc, "zh")
	if !strings.HasPrefix(got, "这帧的主要问题是主线程视图测量耗时过长，累计 47.000 ms，占整帧 100.000 ms 的 47.00%。") || strings.Contains(got, "旧结论") || !strings.Contains(got, "均有缓存命中证据") || strings.Index(got, "附录") > strings.Index(got, "均有缓存命中证据") {
		t.Fatal(got)
	}
	f.MainStatesNS["running"] = 20000000
	f.MainWork[0].RunningMs = 10
	if FrameWorkOpening(f) != "" {
		t.Fatal("waiting time attributed to computation")
	}
}

func TestFrameNarrativeProseAndEvidence(t *testing.T) {
	ex := types.ObservationSpan{StartTs: 5.012345, EndTs: 5.068345, LineStart: 4532, LineEnd: 6257}
	f := &types.TraceFrameJointAnalysis{Frame: types.TraceFrameAnchor{ID: 93, StartNS: 5e9, EndNS: 5100000000}, AnalysisWindow: types.ObservationSpan{StartTs: 5, EndTs: 5.1}, MainStatesNS: map[string]int64{"running": 80000000}, MainWork: []types.TraceFrameOperation{{Kind: "animation", WallMs: 56, RunningMs: 52, SelfRunningMs: 41, Example: ex, Count: 1}}, RenderWork: []types.TraceFrameOperation{{Kind: "draw", WallMs: 8}, {Kind: "CircleOp", Count: 4, WallMs: 6}}}
	d := &types.AnswerDocumentV2{VerifiedFrameJoint: f, Blocks: []types.AnswerBlock{
		{ID: "frame-main", Kind: types.BlockSection, Text: "动画更新成本集中在 5.4532–5.6257 秒。"},
		{ID: "extra", Kind: types.BlockOrderedList, Items: []types.AnswerBlockItem{{Text: "区间 5.4532-5.6257 秒。其他 5.4532–5.6266 秒。"}}},
		{ID: "custom-drawing", Kind: types.BlockSection, Text: "圆形绘制最突出，6.000 ms。\n\n详细阶段。", Items: []types.AnswerBlockItem{{Text: "补充证据。"}}},
	}}
	got := RenderAnswerDocumentSurfaces(d, "zh")
	body, appendix, ok := strings.Cut(got.Answer, "## 附录")
	if !ok || !strings.Contains(body, "实际运行 52.000 ms") || !strings.Contains(body, "自身仍占用 41.000 ms") || strings.Contains(body, "补充证据") || !strings.Contains(appendix, "详细阶段。") || !strings.Contains(appendix, "补充证据。") || !strings.Contains(body, "动画更新成本集中在 5.012345–5.068345") || !strings.Contains(body, "圆形绘制最突出") || !strings.Contains(body, "| 圆形绘制 | 4 |") || strings.Contains(body, "| 绘制阶段 |") || !strings.Contains(appendix, "区间 5.012345–5.068345 秒。其他 5.4532–5.6266") || !strings.Contains(appendix, "L4532–6257") || !strings.Contains(d.Blocks[1].Items[0].Text, "5.4532-5.6257") {
		t.Fatal(got.Answer)
	}
}

func TestFrameWorkCacheResidual(t *testing.T) {
	ops := []types.TraceFrameOperation{{Kind: "shader_cache_hit", Count: 8, WallMs: 11}, {Kind: "cache_hit", Count: 8, WallMs: 9}, {Kind: "driver_compile_shader", Count: 1, WallMs: 0.5}}
	got := frameCacheAccount(ops)
	if !strings.Contains(got, "余下 2.000 ms") || !strings.Contains(got, "1 次、0.500 ms") || frameCacheAccount(ops[1:]) != "" {
		t.Fatal(got)
	}
}

func TestFrameNarrativePreservesMeasuredWake(t *testing.T) {
	f := &types.TraceFrameJointAnalysis{RenderTID: 98}
	peer := types.RuntimeWakeupThread{PID: 98}
	d := &types.TraceBlockingDiagnosis{Waits: []types.TraceBlockingWait{{Wait: types.ObservationSpan{StartTs: 2, EndTs: 2.044}, Waker: peer, Peer: &types.TraceBlockingPeer{Thread: peer, RunningMs: 37, MarkedRunningMs: 33}}}}
	got := frameWaitNarrative(f, d, "等待对象未证实")
	for _, part := range []string{"44.000 ms", "37.000 ms", "33.000 ms", "无法确定"} {
		if !strings.Contains(got, part) {
			t.Fatal(got)
		}
	}
	if frameWaitNarrative(f, d, got+"原文") != got+"原文" {
		t.Fatal("lost supported diagnosis")
	}
	d.Waits[0].Lock = &types.TraceBlockingLock{}
	if frameWaitNarrative(f, d, "锁持有者") != "锁持有者" {
		t.Fatal("lost lock attribution")
	}
}

func TestFrameWorkMixedSection(t *testing.T) {
	f := &types.TraceFrameJointAnalysis{MainWork: []types.TraceFrameOperation{{Kind: "inflate", WallMs: 7}}, RenderWork: []types.TraceFrameOperation{{Kind: "CircleOp", WallMs: 4}}}
	blk := types.AnswerBlock{ID: "mechanism", Text: "视图加载 7.000 ms。圆形绘制 4.000 ms。着色器处理另计。"}
	slot := frameProseSlot(blk, f, nil)
	lead, extra := frameWorkProse(slot, blk.Text)
	if slot != "frame-render" || lead != "视图加载 7.000 ms。圆形绘制 4.000 ms。" || extra != "着色器处理另计。" {
		t.Fatal(slot, lead, extra)
	}
	if !strings.Contains(frameDrawFindings(f, ""), "圆形绘制 4.000 ms") {
		t.Fatal("missing drawing work")
	}
}
