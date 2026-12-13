package tool

import (
	"os"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHarmonyFineRenderPublishesMarkdownHTMLAndSidecar(t *testing.T) {
	raw, err := os.ReadFile("../tracequery/testdata/harmony_fine_render.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, thread, marker, label string
		tid                          int
		ms                           float64
	}{
		{types.TraceOHUIBuild, "app", "H:Build[Example]", "UI 组件构建 CPU 执行", 100, 5},
		{types.TraceOHUIAnimation, "app", "H:FlushAnimationClosure", "UI 动画 CPU 执行", 100, 4},
		{types.TraceOHRSAnimation, "render_service", "H:Animate [nodeSize, totalAnimationSize] is [1, 2]", "RS 动画 CPU 执行", 300, 2},
		{types.TraceOHRSOcclusion, "render_service", "H:RSMainThread::CalcOcclusion", "RS 遮挡计算 CPU 执行", 300, 2},
		{types.TraceOHRSPrepare, "render_service", "H:QuickPrepareSurfaceRenderNode nodeId[42]", "RS 场景准备 CPU 执行", 300, 4},
		{types.TraceOHRSDraw, "UniRender", "H:Render vsyncId: 99", "RS 绘制调用 CPU 执行", 301, 4.5},
	} {
		t.Run(tc.token, func(t *testing.T) {
			assertTraceMarkerPublication(t, string(raw), tc.thread, tc.tid, 5, 5.020, tc.token, tc.marker, tc.label,
				"实测排他 Running", "同一线程完整鸿蒙阶段点位内的实测排他 Running，已扣除嵌套调用",
				types.TraceRootCausePhaseHighLoad, tc.ms)
		})
	}
}
