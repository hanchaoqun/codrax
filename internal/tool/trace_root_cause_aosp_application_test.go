package tool

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestAOSPApplicationMechanismsPublishReports(t *testing.T) {
	raw, err := os.ReadFile("../tracequery/testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, label, marker, parent, thread string
		wait                                 bool
	}{
		{types.TraceGraphicsReadbackCPU, "图形读回 CPU 执行", "copySurfaceInto", "DrawFrames 44", "RenderThread", false},
		{types.TraceGraphicsReadbackWait, "图形读回同步等待", "RenderProxy#copyImageInto readback", "Choreographer#doFrame 44", "app", true},
		{types.TraceGraphicsReadbackFenceWait, "图形读回等待源 Buffer", "sync_wait", "copySurfaceInto", "RenderThread", true},
		{types.TraceGPUCompletionWait, "强制等待 GPU 完成", "Finishing GPU work", "DrawFrames 44", "RenderThread", true},
		{types.TraceTextLayout, "文本排版", "Constructing StaticLayout", "Choreographer#doFrame 44", "app", false},
		{types.TraceAndroidRVPrefetch, "列表预取", "RV Nested Prefetch forced - needed next frame", "Choreographer#doFrame 44", "app", false},
		{types.TraceComposeLayout, "Compose 测量布局", "AndroidOwner:measureAndLayout", "Choreographer#doFrame 44", "app", false},
		{types.TraceGraphicsContextCreation, "图形上下文创建", "Creating EGLContext", "DrawFrames 44", "RenderThread", false},
		{types.TraceGraphicsCapture, "绘制调试捕获", "endCapture", "DrawFrames 44", "RenderThread", false},
		{types.TraceInputHandler, "输入事件处理", "deliverInputEvent src=0x1002 eventTimeNano=1000 id=0x6", "Choreographer#doFrame 44", "app", false},
		{types.TraceShaderCacheCPU, "Shader 缓存处理", "ShaderCache::store", "DrawFrames 44", "RenderThread", false},
		{types.TraceAndroidRepeatedTraversal, "重复布局遍历", "traversal", "Choreographer#doFrame 44", "app", false},
		{types.TraceComposeRecomposition, "Compose 重组", "Recomposer:recompose", "Choreographer#doFrame 44", "app", false},
		{types.TraceAndroidRVBind, "RecyclerView 列表项绑定", "RV OnBindView", "Choreographer#doFrame 44", "app", false},
		{types.TraceAndroidRVCreate, "视图创建／布局膨胀", "LayoutInflater#inflate", "Choreographer#doFrame 44", "app", false},
		{types.TraceClassLoading, "类加载", "ClassLinker::FindClass", "Choreographer#doFrame 44", "app", false},
		{types.TraceImageEncode, "图片编码", "SkPngEncoder::Encode", "H:UIVsyncTask", "app", false},
	} {
		t.Run(tc.token, func(t *testing.T) {
			trace := strings.Replace(string(raw), "AppImage:Updating", tc.marker, 1)
			trace = strings.Replace(trace, "AppImage:Updating", "unclassified nested work", 1)
			first := "        app-100 (100) [001] .... 5.002000:"
			last := "        app-100 (100) [001] .... 5.019000:"
			prefix := fmt.Sprintf("        app-100 (100) [001] .... 5.001000: tracing_mark_write: B|100|%s\n", tc.parent)
			if tc.token == types.TraceAndroidRepeatedTraversal {
				prefix += "        app-100 (100) [001] .... 5.001500: tracing_mark_write: B|100|requestLayout\n        app-100 (100) [001] .... 5.001800: tracing_mark_write: E|100\n"
			}
			trace = strings.Replace(trace, first, prefix+first, 1)
			trace = strings.Replace(trace, last, "        app-100 (100) [001] .... 5.018000: tracing_mark_write: E|100\n"+last, 1)
			trace = strings.ReplaceAll(trace, "app-100", tc.thread+"-100")
			trace = strings.ReplaceAll(trace, "comm=app", "comm="+tc.thread)
			quantity, evidence := "实测排他 Running", "完整点位内的实测排他 Running"
			category, ms := types.TraceRootCausePhaseHighLoad, 7.0
			if tc.wait {
				quantity, evidence = "实测线程等待", "完整点位内的实测 Sleep、D 和 I/O 等待并集"
				category, ms = types.TraceRootCauseSleepBlocking, 5
			}
			assertTraceMarkerPublication(t, trace, tc.thread, 100, 5, 5.020, tc.token, tc.marker, tc.label, quantity, evidence, category, ms)
		})
	}
}
