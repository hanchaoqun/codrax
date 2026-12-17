package tool

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/analysis/tracefinding"
	"github.com/hanchaoqun/codrax/internal/outputdump"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestARTAppImageUpdatePublishesMarkdownHTMLAndSidecar(t *testing.T) {
	assertMeasuredMarkerPublication(t, types.TraceARTAppImageUpdateCPU, "AppImage:Updating", "ART 应用镜像更新", "实测 Running", "实测 Running 并集", types.TraceRootCausePhaseHighLoad, 9)
}

func TestMeasuredMarkerMechanismsPublishMarkdownHTMLAndSidecar(t *testing.T) {
	t.Run("FFRT CPU execution", func(t *testing.T) {
		assertMeasuredMarkerPublication(t, types.TraceFFRTExecutorCPU, "H:FFRTwork|123", "FFRT 任务 CPU 执行", "实测 Running", "完整 FFRT 执行点位内的实测 Running 并集", types.TraceRootCausePhaseHighLoad, 9)
	})
	t.Run("image decode", func(t *testing.T) {
		assertMeasuredMarkerPublication(t, types.TraceImageDecode, "ImageDecoder_nDecodeBitmap", "图片解码", "实测 Running", "实测 Running 并集", types.TraceRootCausePhaseHighLoad, 9)
	})
	t.Run("JSON parse", func(t *testing.T) {
		assertMeasuredMarkerPublication(t, types.TraceJSONParse, "JSON.parse", "JSON 解析", "实测排他 Running", "实测排他 Running", types.TraceRootCausePhaseHighLoad, 9)
	})
	t.Run("storage synchronization", func(t *testing.T) {
		assertMeasuredMarkerPublication(t, types.TraceStorageSync, "fsync", "文件持久化等待", "实测同步等待", "实测 Sleep、D 和 I/O 等待并集", types.TraceRootCauseSleepBlocking, 5)
	})
}

func TestNetworkMechanismsPublishMarkdownHTMLAndSidecar(t *testing.T) {
	for _, tc := range []struct{ token, marker, label string }{
		{types.TraceNetworkConnect, "Socket.connect", "网络连接建立等待"},
		{types.TraceNetworkDNS, "getaddrinfo", "DNS 解析等待"},
		{types.TraceNetworkResponseWait, "SSL_read", "网络响应等待"},
		{types.TraceNetworkTLS, "SSL_do_handshake", "TLS 握手等待"},
	} {
		t.Run(tc.token, func(t *testing.T) {
			assertMeasuredMarkerPublication(t, tc.token, tc.marker, tc.label, "实测线程等待", "完整网络阶段调用内实测 Sleep、D 和 I/O 等待并集", types.TraceRootCauseSleepBlocking, 5)
		})
	}
	t.Run(types.TraceNetworkProcessing, func(t *testing.T) {
		assertMeasuredMarkerPublication(t, types.TraceNetworkProcessing, "HttpExec::RequestCallback", "HTTP 回调处理", "实测 Running", "HTTP 回调处理调用内实测 Running 并集", types.TraceRootCausePhaseHighLoad, 9)
	})
}

func TestDatabaseMechanismsPublishMarkdownHTMLAndSidecar(t *testing.T) {
	for _, tc := range []struct {
		token, marker, label, caliber, evidence string
		category                                types.TraceRootCauseCategory
		ms                                      float64
	}{
		{types.TraceDatabaseQuery, "sqlite3_step", "数据库执行耗时", "实测 Running", "数据库查询或执行点位内的实测 Running 并集", types.TraceRootCausePhaseHighLoad, 9},
		{types.TraceDatabaseLock, "SQLiteConnectionPool.waitForConnection", "数据库连接或锁等待", "实测线程等待", "持有者需单独取证", types.TraceRootCauseSleepBlocking, 5},
		{types.TraceDatabaseCommit, "SQLiteSession.endTransaction", "数据库事务提交耗时", "实测事务阶段耗时", "提交结果与持久化需单独取证", types.TraceRootCausePhaseHighLoad, 15},
	} {
		t.Run(tc.token, func(t *testing.T) {
			assertMeasuredMarkerPublication(t, tc.token, tc.marker, tc.label, tc.caliber, tc.evidence, tc.category, tc.ms)
		})
	}
}

func TestRenderMechanismsPublishMarkdownHTMLAndSidecar(t *testing.T) {
	android, err := os.ReadFile("../tracequery/testdata/render_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	t.Run(types.TraceAOSPRenderWait, func(t *testing.T) {
		assertTraceMarkerPublication(t, string(android), "app", 7, 1, 1.010, types.TraceAOSPRenderWait, "postAndWait",
			"UI 与渲染线程同步等待", "实测线程等待", "完整 postAndWait 点位内实测 Sleep 并集", types.TraceRootCauseSleepBlocking, 3)
	})
	t.Run(types.TraceAOSPRenderState, func(t *testing.T) {
		assertTraceMarkerPublication(t, string(android), "render", 17, 1.003, 1.012, types.TraceAOSPRenderState, "syncFrameState",
			"UI 与渲染线程状态同步执行", "实测 Running", "完整 syncFrameState 点位内实测 Running 并集", types.TraceRootCausePhaseHighLoad, 2.5)
	})
	base, err := os.ReadFile("../tracequery/testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, outer, marker, label, evidence string
		ms                                    float64
	}{
		{types.TraceOHUILayout, "H:UITaskScheduler::FlushTask", "H:FlushLayoutTask", "UI 布局任务 CPU 执行", "UITaskScheduler 范围内完整阶段的实测 Running 并集", 2},
		{types.TraceOHUIRenderTask, "H:UITaskScheduler::FlushTask", "H:FlushRenderTask", "UI 渲染更新任务 CPU 执行", "UITaskScheduler 范围内完整阶段的实测 Running 并集", 2},
		{types.TraceOHRSCommand, "H:RSMainThread::ProcessCommandUni", "H:RSMainThread::ProcessCommandUni", "RS 渲染指令 CPU 执行", "应用事务归属需单独取证", 9},
		{types.TraceOHHardwareCommit, "H:CommitLayers rate:60", "H:CommitLayers rate:60", "Hardware 提交 CPU 执行", "送显完成需单独取证", 9},
	} {
		t.Run(tc.token, func(t *testing.T) {
			trace := strings.Replace(string(base), "AppImage:Updating", tc.outer, 1)
			trace = strings.Replace(trace, "AppImage:Updating", tc.marker, 1)
			assertTraceMarkerPublication(t, trace, "app", 100, 5, 5.020, tc.token, tc.marker, tc.label, "实测 Running", tc.evidence, types.TraceRootCausePhaseHighLoad, tc.ms)
		})
	}
}

func TestSupplementaryCPUWorkPublishesMarkdownHTMLAndSidecar(t *testing.T) {
	base, err := os.ReadFile("../tracequery/testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ token, marker, label string }{
		{types.TraceDataSerialize, "JSON.stringify", "数据序列化耗时"},
		{types.TraceCompression, "ZSTD_decompress", "数据压缩或解压耗时"},
		{types.TraceCrypto, "EVP_DecryptFinal_ex", "加解密计算耗时"},
		{types.TraceDataSort, "Arrays.sort", "数据排序耗时"},
		{types.TraceObjectAllocation, "ObjectFactory::NewJSObject", "对象分配耗时"},
	} {
		t.Run(tc.token, func(t *testing.T) {
			trace := strings.Replace(string(base), "AppImage:Updating", tc.marker, 1)
			trace = strings.Replace(trace, "AppImage:Updating", "unrelated child", 1)
			assertTraceMarkerPublication(t, trace, "app", 100, 5, 5.020, tc.token, tc.marker, tc.label,
				"实测排他 Running", "实测排他 Running，扣除子调用", types.TraceRootCausePhaseHighLoad, 7)
		})
	}
}

func TestNativeAPIWorkPublishesMarkdownHTMLAndSidecar(t *testing.T) {
	base, err := os.ReadFile("../tracequery/testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ token, marker, label string }{
		{types.TraceMediaCodec, "MediaCodec::dequeueOutputBuffer", "音视频编解码执行耗时"},
		{types.TraceGraphicsAPIWork, "vkQueueSubmit2", "图形接口执行耗时"},
		{types.TraceGraphicsBufferWork, "dequeueBuffer", "图形缓冲区处理耗时"},
		{types.TraceAudioProcessing, "OH_AudioRenderer_Start", "音频处理耗时"},
	} {
		t.Run(tc.token, func(t *testing.T) {
			trace := strings.Replace(string(base), "AppImage:Updating", tc.marker, 1)
			trace = strings.Replace(trace, "AppImage:Updating", "unrelated child", 1)
			assertTraceMarkerPublication(t, trace, "app", 100, 5, 5.020, tc.token, tc.marker, tc.label,
				"实测排他 Running", "CPU 侧实测排他 Running，扣除子调用", types.TraceRootCausePhaseHighLoad, 7)
		})
	}
}

func TestRuntimeMemoryMechanismsPublishMarkdownHTMLAndSidecar(t *testing.T) {
	base, err := os.ReadFile("../tracequery/testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, marker, label, quantity, evidence string
		category                                 types.TraceRootCauseCategory
		ms                                       float64
	}{
		{types.TraceRuntimePause, "SafepointSynchronize::begin", "运行时暂停等待", "实测线程等待", "实测 Sleep、D 状态和 I/O 等待并集", types.TraceRootCauseSleepBlocking, 5},
		{types.TraceGCCompletionWait, "GC: Wait For Completion", "等待 GC 完成", "实测线程等待", "GC 完成等待点位内的实测线程等待并集", types.TraceRootCauseSleepBlocking, 5},
		{types.TraceMemoryPageFaultDuration, "handle_mm_fault", "缺页处理耗时", "实测排他 Running", "完整内存处理点位内的实测排他 Running", types.TraceRootCausePhaseHighLoad, 7},
		{types.TraceMemoryDirectReclaim, "try_to_free_pages", "直接内存回收耗时", "实测排他 Running", "完整内存处理点位内的实测排他 Running", types.TraceRootCausePhaseHighLoad, 7},
	} {
		t.Run(tc.token, func(t *testing.T) {
			trace := strings.Replace(string(base), "AppImage:Updating", tc.marker, 1)
			trace = strings.Replace(trace, "AppImage:Updating", "unrelated child", 1)
			assertTraceMarkerPublication(t, trace, "app", 100, 5, 5.020, tc.token, tc.marker, tc.label,
				tc.quantity, tc.evidence, tc.category, tc.ms)
		})
	}
}

func TestReviewedJITAndTexturePublishMarkdownHTMLAndSidecar(t *testing.T) {
	base, err := os.ReadFile("../tracequery/testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, token, marker, label, evidence string
		category                             types.TraceRootCauseCategory
	}{
		{"ART JIT", types.TraceMeasuredJITCompile, "JIT compiling void app.draw() (kind=optimized) from /data/app/base.apk", "JIT编译", "完整 ART 或 Ark JIT 编译点位内的实测排他 Running", types.TraceRootCauseJITCompilation},
		{"Ark JIT", types.TraceMeasuredJITCompile, "H:JIT::Compiler frontend", "JIT编译", "完整 ART 或 Ark JIT 编译点位内的实测排他 Running", types.TraceRootCauseJITCompilation},
		{"native texture upload", types.TraceMeasuredTextureUpload, "glTexSubImage2D", "纹理上传耗时", "CPU 侧实测排他 Running，GPU 执行需独立证据", types.TraceRootCausePhaseHighLoad},
		{"HWUI bitmap transfer", types.TraceMeasuredTextureUpload, "CPU -> gralloc transfer (128x64)", "纹理上传耗时", "CPU 侧实测排他 Running，GPU 执行需独立证据", types.TraceRootCausePhaseHighLoad},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := strings.Replace(string(base), "AppImage:Updating", tc.marker, 1)
			trace = strings.Replace(trace, "AppImage:Updating", "unrelated child", 1)
			assertTraceMarkerPublication(t, trace, "app", 100, 5, 5.020, tc.token, tc.marker, tc.label,
				"实测排他 Running", tc.evidence, tc.category, 7)
		})
	}
}

func assertMeasuredMarkerPublication(t *testing.T, mechanism, marker, label, quantity, evidence string, category types.TraceRootCauseCategory, ms float64) {
	t.Helper()
	trace, err := os.ReadFile("../tracequery/testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	assertTraceMarkerPublication(t, strings.ReplaceAll(string(trace), "AppImage:Updating", marker), "app", 100, 5, 5.020, mechanism, marker, label, quantity, evidence, category, ms)
}

func assertTraceMarkerPublication(t *testing.T, trace, thread string, tid int, start, end float64, mechanism, marker, label, quantity, evidence string, category types.TraceRootCauseCategory, ms float64) {
	t.Helper()
	ctx, path := optimizationCaliberPublicQuery(t, trace, tid, start, end)
	assertPublishedTraceMarker(t, ctx, path, thread, tid, start, end, mechanism, marker, label, quantity, evidence, category, ms)
}

func assertPublishedTraceMarker(t *testing.T, ctx *types.BusContext, path, thread string, tid int, start, end float64, mechanism, marker, label, quantity, evidence string, category types.TraceRootCauseCategory, ms float64) {
	t.Helper()
	optimizationCaliberPublicRequest(ctx, path, "zh-CN", thread, tid, start, end, false)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FrameCausalityRequested = true
	ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
	input := types.ObservationLedgerInputFromBusContext(ctx, types.ObservationExtractLedgerEvidenceLimit)
	ledger := types.CompileObservationLedger(input)
	set := types.CompileTraceCausalProjectionSet(ledger)
	authority := tracefinding.BuildSeatFrameCausalityAuthority(input)
	contract, err := tracefinding.CompileCandidateContract(ledger, set, authority)
	if err != nil {
		t.Fatal(err)
	}
	var candidateID string
	for _, candidate := range contract.Candidates {
		if candidate.Decision.Token.Token == mechanism && candidate.PrimaryEligible {
			candidateID = candidate.Decision.CandidateID
			break
		}
	}
	if candidateID == "" {
		t.Fatalf("missing selectable %s candidate from physical Trace: %+v", mechanism, contract.Candidates)
	}
	contract.RootCauseReportEnabled = true
	ctx.Mutable.SetTraceFindingContract(contract)
	payload, err := json.Marshal(map[string]any{
		"blocks":            []map[string]any{{"id": "summary", "kind": "summary", "text": "当前窗口的线程开销。", "surface_role": "principal", "trace_causal_claim_caliber": "no_causal_conclusion"}},
		"trace_root_causes": map[string]any{"schema_version": 2, "root_causes": []map[string]string{{"candidate_id": candidateID}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	emitted, err := (&EmitAnswerDocument{}).Execute(ctx, payload)
	if err != nil || !emitted.Success {
		t.Fatalf("answer emit failed: %v %+v", err, emitted)
	}
	answer := render.RenderAnswerDocument(ctx.Mutable.AnswerDocumentV2(), ctx.Language)
	value := strconv.FormatFloat(ms, 'f', 3, 64)
	var mechanismLine bool
	var relevant []string
	for _, line := range strings.Split(answer, "\n") {
		if strings.Contains(line, "主根因") || strings.Contains(line, label) || strings.Contains(line, mechanism) {
			relevant = append(relevant, strings.TrimSpace(line))
		}
		// The primary sentence puts the amount after the measure. Ranked
		// secondary rows put the amount first on the same line.
		if strings.Contains(line, label) && strings.Contains(line, quantity) && strings.Contains(line, value+"ms") &&
			(mechanism != types.TraceARTAppImageUpdateCPU || strings.Contains(line, "主根因") && strings.Contains(line, "帧因果未证")) {
			mechanismLine = true
			break
		}
	}
	// The frame suffix belongs to the headline seat. These scheduler
	// findings are measured overlaps or estimates and can appear beside a
	// different headline. Their own qualifier is checked in the sidecar.
	requireBodyFrameQualifier := !types.TraceSchedulerEstimateMechanism(mechanism) && !types.TraceSchedulerOverlapMechanism(mechanism)
	if !mechanismLine || requireBodyFrameQualifier && !strings.Contains(answer, "帧因果未证") {
		t.Fatalf("ranked %s missing %q with %s %sms and the frame qualifier: %s", mechanism, label, quantity, value, strings.Join(relevant, "\n"))
	}
	result := outputdump.WriteResult(outputdump.Args{
		Dir: t.TempDir(), Max: 1, Language: ctx.Language, Request: "分析 app 线程", Answer: answer,
		HasTrace: true, RootCauseReport: ctx.Mutable.TraceRootCauseReport(),
	})
	if result.RootCauseJSONError != nil {
		t.Fatal(result.RootCauseJSONError)
	}
	for _, path := range []string{result.MarkdownPath, result.HTMLPath} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), label) || !strings.Contains(string(raw), value) ||
			requireBodyFrameQualifier && !strings.Contains(string(raw), "帧因果未证") {
			t.Fatalf("published report lost %s, its amount or frame boundary: %s", mechanism, answer)
		}
	}
	encoded, err := os.ReadFile(result.RootCauseJSONPath)
	if err != nil {
		t.Fatal(err)
	}
	var report types.TraceRootCauseReportV2
	if err := json.Unmarshal(encoded, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.RootCauses) != 1 {
		t.Fatalf("expected one public %s cause: %s", mechanism, encoded)
	}
	cause := report.RootCauses[0]
	if cause.Category != category || cause.PhaseName != strings.TrimPrefix(marker, "H:") ||
		cause.ImpactSeconds == nil || *cause.ImpactSeconds != ms/1000 || cause.CausalQualifier != types.TraceCausalQualifierFrameUnproven ||
		!strings.Contains(strings.Join(cause.Evidence, " "), evidence) {
		t.Fatalf("public sidecar lost %s phase evidence or frame boundary: %s", mechanism, encoded)
	}
}
