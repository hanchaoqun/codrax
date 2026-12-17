package tool

import (
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHarmonyRemainingStagesPublishReports(t *testing.T) {
	raw, err := os.ReadFile("../tracequery/testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, label, marker, context, thread string
		wait, inclusive                       bool
	}{
		{types.TraceOHPageLoad, "页面路由／代码加载", "PageRouterManager::LoadPage", "", "app", false, false},
		{types.TraceOHRSMarshal, "渲染指令打包／发送", "MarshRSTransferData", "", "app", false, false},
		{types.TraceOHFFRTWait, "FFRT 任务等待", "ffrt::task_wait", "", "app", true, false},
		{types.TraceOHUIUpdate, "UI 状态更新 CPU 执行", "FlushDirtyNodeUpdate", "", "app", false, false},
		{types.TraceOHUIInput, "UI 输入处理 CPU 执行", "FlushTouchEvents", "", "app", false, false},
		{types.TraceOHUITransaction, "UI 事务提交 CPU 执行", "FlushMessages", "", "app", false, false},
		{types.TraceOHRSTransaction, "RS 事务处理 CPU 执行", "[pid:200, index:9]", "RSMainThread::ProcessCommandUni [200,9]", "UniRender", false, false},
		{types.TraceOHRSSync, "RS 参数同步 CPU 执行", "Sync", "RenderFrame", "UniRender", false, false},
		{types.TraceOHRSCache, "RS 缓存工作 CPU 执行", "RSSubThread::DrawableCache [surface]", "", "UniRender", false, false},
		{types.TraceOHRSHandoff, "RS 线程交接 CPU 执行", "PostAndWait", "", "UniRender", false, false},
		{types.TraceOHRSOutput, "RS 输出调用 CPU 执行", "SwapBuffers", "", "UniRender", false, false},
		{types.TraceOHRSDirect, "RS 直接合成 CPU 执行", "DoDirectComposition PostProcess", "", "UniRender", false, false},
		{types.TraceOHRSSkip, "RS 节点跳过检查 CPU 执行", "RSSurfaceRenderNodeDrawable::OnDraw[hidden] SkipDraw", "", "UniRender", false, false},
		{types.TraceOHCustomBuild, "自定义组件构建", "CustomNode:BuildItem Example", "", "app", false, false},
		{types.TraceOHLazyBuild, "列表项构建／测量", "ListLayoutAlgorithm::MeasureListItem", "", "app", false, false},
		{types.TraceOHTextMeasure, "文本测量", "TextLayoutAlgorithm::MeasureContent", "", "app", false, false},
		{types.TraceOHDirtyLayout, "脏节点刷新及布局", "FlushLayoutTask", "dirty", "app", false, true},
		{types.TraceOHActiveAnimation, "动画计算", "FlushAnimation", "active", "app", false, true},
		{types.TraceOHRSSyncWait, "RS 参数同步阻塞等待", "Sync", "RenderFrame", "UniRender", true, false},
		{types.TraceOHRSCacheWait, "RS 缓存工作阻塞等待", "RSSubThread::DrawableCache [surface]", "", "UniRender", true, false},
		{types.TraceOHRSHandoffWait, "RS 线程交接阻塞等待", "PostAndWait", "", "UniRender", true, false},
		{types.TraceOHRSOutputWait, "RS 输出调用阻塞等待", "SwapBuffers", "", "UniRender", true, false},
	} {
		t.Run(tc.token, func(t *testing.T) {
			trace := strings.Replace(string(raw), "AppImage:Updating", "H:"+tc.marker, 1)
			trace = strings.Replace(trace, "AppImage:Updating", "H:OtherWork", 1)
			switch tc.context {
			case "dirty":
				trace = strings.Replace(trace, "        app-100 (100) [001] .... 5.002000:", "        app-100 (100) [001] .... 5.000100: tracing_mark_write: B|100|H:FlushDirtyNodeUpdate\n        app-100 (100) [001] .... 5.000200: tracing_mark_write: B|100|H:AddDirtyLayoutNode name:Example\n        app-100 (100) [001] .... 5.000300: tracing_mark_write: E\n        app-100 (100) [001] .... 5.000400: tracing_mark_write: E\n        app-100 (100) [001] .... 5.002000:", 1)
			case "active":
				trace = strings.Replace(trace, "        app-100 (100) [001] .... 5.002000:", "        app-100 (100) [001] .... 5.000100: tracing_mark_write: B|100|H:RunningCustomAnimation num:[2]\n        app-100 (100) [001] .... 5.000400: tracing_mark_write: E\n        app-100 (100) [001] .... 5.002000:", 1)
			case "":
			default:
				trace = strings.Replace(trace, "        app-100 (100) [001] .... 5.002000:", "        app-100 (100) [001] .... 5.001000: tracing_mark_write: B|100|H:"+tc.context+"\n        app-100 (100) [001] .... 5.002000:", 1)
				trace = strings.Replace(trace, "        app-100 (100) [001] .... 5.019000:", "        app-100 (100) [001] .... 5.018000: tracing_mark_write: E\n        app-100 (100) [001] .... 5.019000:", 1)
			}
			if tc.thread != "app" {
				trace = strings.ReplaceAll(trace, "app-100", tc.thread+"-100")
				trace = strings.ReplaceAll(trace, "comm=app", "comm="+tc.thread)
			}
			quantity, evidence := "实测排他 Running", "同一线程完整鸿蒙阶段点位内的实测排他 Running"
			category, ms := types.TraceRootCausePhaseHighLoad, 7.0
			if tc.wait {
				quantity, evidence = "实测线程等待", "实测 Sleep、D 和 I/O 等待计量"
				category, ms = types.TraceRootCauseSleepBlocking, 5
			} else if tc.inclusive {
				quantity, evidence = "实测 Running", "匹配点位内的实测 Running 并集"
				ms = 9
			}
			switch tc.token {
			case types.TraceOHPageLoad, types.TraceOHRSMarshal:
				evidence = "完整点位内的实测排他 Running"
			case types.TraceOHFFRTWait:
				evidence = "完整点位内的实测 Sleep、D 和 I/O 等待并集"
			}
			assertTraceMarkerPublication(t, trace, tc.thread, 100, 5, 5.020, tc.token, "H:"+tc.marker, tc.label, quantity, evidence, category, ms)
		})
	}
}
