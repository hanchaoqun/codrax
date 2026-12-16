package tool

import (
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestDependencyMechanismsPublishReports(t *testing.T) {
	base, err := os.ReadFile("../tracequery/testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("producer BufferQueue", func(t *testing.T) {
		trace := strings.ReplaceAll(string(base), "AppImage:Updating", "dequeueBuffer")
		assertTraceMarkerPublication(t, trace, "app", 100, 5, 5.020,
			types.TraceBufferQueueWait, "dequeueBuffer", "BufferQueue 等待阻塞提交", "实测线程等待",
			"Buffer 提交或请求点位内实测 Sleep、D 和 I/O 等待并集", types.TraceRootCauseSleepBlocking, 5)
	})
	t.Run("Harmony Fence", func(t *testing.T) {
		trace := strings.ReplaceAll(string(base), "AppImage:Updating", "H:WaitFence")
		trace = strings.Replace(trace, "        app-100 (100) [001] .... 5.002000:",
			"        app-100 (100) [001] .... 5.001000: tracing_mark_write: B|100|H:RSMainThread::DoComposition\n        app-100 (100) [001] .... 5.002000:", 1)
		trace = strings.Replace(trace, "        app-100 (100) [001] .... 5.019000:",
			"        app-100 (100) [001] .... 5.018000: tracing_mark_write: E|100\n        app-100 (100) [001] .... 5.019000:", 1)
		assertTraceMarkerPublication(t, trace, "app", 100, 5, 5.020,
			types.TraceHarmonyBufferWait, "H:WaitFence", "Buffer/Fence 等待阻塞合成", "实测线程等待",
			"鸿蒙 Buffer 或 Fence 调用内实测 Sleep、D 和 I/O 等待并集", types.TraceRootCauseSleepBlocking, 5)
	})
	t.Run("target GC CPU", func(t *testing.T) {
		trace := strings.Replace(string(base), "AppImage:Updating", "Alloc young concurrent copying GC", 1)
		trace = strings.Replace(trace, "AppImage:Updating", "ProcessMarkStack", 1)
		assertTraceMarkerPublication(t, trace, "app", 100, 5, 5.020,
			types.TraceGCExecution, "Alloc young concurrent copying GC", "GC 执行耗时", "实测排他 Running",
			"GC 执行点位内的实测排他 Running", types.TraceRootCausePhaseHighLoad, 7)
	})
	t.Run("dependency GC CPU", func(t *testing.T) {
		trace, err := os.ReadFile("../tracequery/testdata/gc_dependency_execution.ftrace")
		if err != nil {
			t.Fatal(err)
		}
		assertTraceMarkerPublication(t, string(trace), "app", 100, 5, 5.020,
			types.TraceGCExecution, "Alloc young concurrent copying GC", "GC 执行耗时", "GC 执行耗时",
			"GC 执行点位内的实测排他 Running", types.TraceRootCausePhaseHighLoad, 3.5)
	})
}
