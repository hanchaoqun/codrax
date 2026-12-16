package types

import (
	"fmt"
	"math"
	"strings"
)

// Native interval measures shared by the producer and answer surfaces.
const (
	TraceFamilyFoldSumDisjoint     = "sum_disjoint"
	TraceFamilyFoldIntervalUnion   = "interval_union"
	TraceARTAppImageUpdateCPU      = "art_app_image_update_cpu"
	TraceImageDecode               = "image_decode"
	TraceJSONParse                 = "json_parse"
	TraceStorageSync               = "storage_sync"
	TraceFFRTExecutorCPU           = "oh_ffrt_executor_cpu"
	TraceNetworkConnect            = "network_connect"
	TraceNetworkDNS                = "network_dns"
	TraceNetworkProcessing         = "network_processing"
	TraceNetworkResponseWait       = "network_response_wait"
	TraceDatabaseCommit            = "database_commit"
	TraceDatabaseLock              = "database_lock"
	TraceMeasuredJITCompile        = "jit_compile_measured"
	TraceMeasuredTextureUpload     = "texture_upload_measured"
	TraceRuntimePause              = "runtime_pause"
	TraceGCCompletionWait          = "gc_completion_wait"
	TraceMemoryPageFaultDuration   = "memory_page_fault_duration"
	TraceMemoryDirectReclaim       = "memory_direct_reclaim"
	TraceMediaCodec                = "media_codec"
	TraceGraphicsAPIWork           = "graphics_api_work"
	TraceGraphicsBufferWork        = "graphics_buffer_work"
	TraceAudioProcessing           = "audio_processing"
	TraceDataSerialize             = "data_serialize"
	TraceCompression               = "compression"
	TraceCrypto                    = "crypto"
	TraceDataSort                  = "data_sort"
	TraceObjectAllocation          = "object_allocation"
	TraceDatabaseQuery             = "database_query"
	TraceAOSPRenderWait            = "aosp_render_sync_wait"
	TraceAOSPRenderState           = "aosp_render_state_sync"
	TraceOHUIUpdate                = "oh_ui_update_execution"
	TraceOHUIInput                 = "oh_ui_input_execution"
	TraceOHUITransaction           = "oh_ui_transaction_execution"
	TraceOHRSTransaction           = "oh_rs_transaction_handling"
	TraceOHRSSync                  = "oh_rs_sync_execution"
	TraceOHRSCache                 = "oh_rs_cache_execution"
	TraceOHRSHandoff               = "oh_rs_handoff_execution"
	TraceOHRSOutput                = "oh_rs_output_execution"
	TraceOHRSDirect                = "oh_rs_direct_execution"
	TraceOHRSSkip                  = "oh_rs_skip_execution"
	TraceOHCustomBuild             = "harmony_custom_build"
	TraceOHLazyBuild               = "harmony_lazy_build"
	TraceOHTextMeasure             = "harmony_text_measure"
	TraceOHDirtyLayout             = "harmony_dirty_layout"
	TraceOHActiveAnimation         = "harmony_animation"
	TraceOHRSSyncWait              = "oh_rs_sync_execution_wait"
	TraceOHRSCacheWait             = "oh_rs_cache_execution_wait"
	TraceOHRSHandoffWait           = "oh_rs_handoff_execution_wait"
	TraceOHRSOutputWait            = "oh_rs_output_execution_wait"
	TraceOHUIBuild                 = "oh_ui_build_execution"
	TraceOHUIAnimation             = "oh_ui_animation_execution"
	TraceOHRSAnimation             = "oh_rs_animation_execution"
	TraceOHRSOcclusion             = "oh_rs_occlusion_execution"
	TraceOHRSPrepare               = "oh_rs_prepare_execution"
	TraceOHRSDraw                  = "oh_rs_draw_execution"
	TraceOHUILayout                = "oh_ui_layout_execution"
	TraceOHUIRenderTask            = "oh_ui_render_task_execution"
	TraceOHRSCommand               = "oh_rs_command_execution"
	TraceOHHardwareCommit          = "oh_hardware_commit_execution"
	TraceGraphicsReadbackCPU       = "graphics_readback_cpu"
	TraceGraphicsReadbackWait      = "graphics_readback_wait"
	TraceGraphicsReadbackFenceWait = "graphics_readback_fence_wait"
	TraceGPUCompletionWait         = "gpu_completion_wait"
	TraceTextLayout                = "text_layout"
	TraceAndroidRVPrefetch         = "android_rv_prefetch"
	TraceComposeLayout             = "compose_layout"
	TraceGraphicsContextCreation   = "graphics_context_creation"
	TraceGraphicsCapture           = "graphics_capture"
	TraceInputHandler              = "input_input_handler"
	TraceShaderCacheCPU            = "shader_cache_cpu"
	TraceAndroidRepeatedTraversal  = "android_repeated_traversal"
	TraceComposeRecomposition      = "compose_recomposition"
	TraceAndroidRVBind             = "android_rv_bind"
	TraceAndroidRVCreate           = "android_rv_create"
	TraceClassLoading              = "class_loading"
	TraceImageEncode               = "image_encode"
	TraceOHPageLoad                = "harmony_page_load"
	TraceOHRSMarshal               = "harmony_rs_marshal"
	TraceOHFFRTWait                = "harmony_ffrt_wait"
	TraceGCExecution               = "gc_execution"
	TraceBufferQueueWait           = "bufferqueue_wait"
	TraceHarmonyBufferWait         = "harmony_buffer_wait"
	TraceIRQRunningOverlap         = "kernel_irq_running_overlap"
	TraceResourceFrequencyCap      = "resource_frequency_cap"
	TraceFrequencyRampDelay        = "frequency_ramp_delay"
	TraceCapacityRestrictedRunning = "cpu_affinity_capacity_restriction"
	TraceHigherCapacityIdle        = "cpu_not_migrated_to_higher_capacity"
	TraceHigherCapacityOccupied    = "cpu_higher_capacity_occupied"
	TraceNetworkTLS                = "network_tls"
)

// TraceMeasuredMarkerMechanism identifies work measured within a closed marker.
// Its phase and scheduler evidence do not establish a frame deadline dependency.
func TraceMeasuredMarkerMechanism(token string) bool {
	if TraceSchedulerEstimateMechanism(token) || TraceSchedulerOverlapMechanism(token) {
		return true
	}
	switch token {
	case TraceARTAppImageUpdateCPU, TraceImageDecode, TraceFFRTExecutorCPU, TraceNetworkProcessing, TraceDatabaseQuery,
		TraceAOSPRenderState, TraceOHUILayout, TraceOHUIRenderTask, TraceOHRSCommand, TraceOHHardwareCommit, TraceOHDirtyLayout, TraceOHActiveAnimation:
		return true
	}
	return TraceMeasuredMarkerExclusiveRunningMechanism(token) || TraceMeasuredMarkerWallClockMechanism(token)
}

func TraceSchedulerEstimateMechanism(token string) bool {
	return token == TraceResourceFrequencyCap || token == TraceFrequencyRampDelay
}

func TraceSchedulerOverlapMechanism(token string) bool {
	switch token {
	case TraceIRQRunningOverlap, TraceCapacityRestrictedRunning, TraceHigherCapacityIdle, TraceHigherCapacityOccupied:
		return true
	}
	return false
}

func TraceMeasuredMarkerExclusiveRunningMechanism(token string) bool {
	switch token {
	case TraceGCExecution, TraceGraphicsReadbackCPU, TraceTextLayout, TraceAndroidRVPrefetch, TraceComposeLayout,
		TraceGraphicsContextCreation, TraceGraphicsCapture, TraceInputHandler, TraceShaderCacheCPU,
		TraceAndroidRepeatedTraversal, TraceComposeRecomposition, TraceAndroidRVBind, TraceAndroidRVCreate,
		TraceClassLoading, TraceImageEncode, TraceOHPageLoad, TraceOHRSMarshal,
		TraceJSONParse, TraceDataSerialize, TraceCompression, TraceCrypto, TraceDataSort, TraceObjectAllocation,
		TraceMediaCodec, TraceGraphicsAPIWork, TraceGraphicsBufferWork, TraceAudioProcessing,
		TraceMemoryPageFaultDuration, TraceMemoryDirectReclaim, TraceMeasuredJITCompile, TraceMeasuredTextureUpload,
		TraceOHUIBuild, TraceOHUIAnimation, TraceOHRSAnimation, TraceOHRSOcclusion, TraceOHRSPrepare, TraceOHRSDraw,
		TraceOHUIUpdate, TraceOHUIInput, TraceOHUITransaction, TraceOHRSTransaction,
		TraceOHRSSync, TraceOHRSCache, TraceOHRSHandoff, TraceOHRSOutput,
		TraceOHRSDirect, TraceOHRSSkip, TraceOHCustomBuild, TraceOHLazyBuild,
		TraceOHTextMeasure:
		return true
	}
	return false
}

func TraceMeasuredMarkerWallClockMechanism(token string) bool {
	return token == TraceDatabaseCommit || TraceMeasuredMarkerWaitMechanism(token)
}

func TraceMeasuredMarkerWaitMechanism(token string) bool {
	switch token {
	case TraceBufferQueueWait, TraceHarmonyBufferWait, TraceGraphicsReadbackWait, TraceGraphicsReadbackFenceWait, TraceGPUCompletionWait, TraceOHFFRTWait,
		TraceRuntimePause, TraceGCCompletionWait, TraceStorageSync, TraceDatabaseLock, TraceAOSPRenderWait, TraceNetworkConnect, TraceNetworkDNS, TraceNetworkResponseWait, TraceNetworkTLS,
		TraceOHRSSyncWait, TraceOHRSCacheWait, TraceOHRSHandoffWait, TraceOHRSOutputWait:
		return true
	}
	return false
}

// TraceSemanticWorkLabel is the reader label for a typed semantic class.
// Callers can keep a generic label for a class they do not recognize.
func TraceSemanticWorkLabel(class string, zh bool) string {
	var en, cn string
	switch class {
	case "class_verification":
		en, cn = "class verification", "类校验"
	case "jit_compile", TraceMeasuredJITCompile:
		en, cn = "JIT compilation", "JIT编译"
	case TraceARTAppImageUpdateCPU:
		en, cn = "ART application image update CPU work", "ART 应用镜像更新 CPU 开销"
	case TraceImageDecode:
		en, cn = "image decoding", "图片解码"
	case TraceJSONParse:
		en, cn = "JSON parsing", "JSON 解析"
	case TraceStorageSync:
		en, cn = "storage synchronization wait", "文件持久化等待"
	case TraceDatabaseCommit:
		en, cn = "database transaction commit", "数据库事务提交耗时"
	case TraceDatabaseLock:
		en, cn = "database connection or lock wait", "数据库连接或锁等待"
	case TraceRuntimePause:
		en, cn = "runtime pause wait", "运行时暂停等待"
	case TraceGCCompletionWait:
		en, cn = "GC completion wait", "等待 GC 完成"
	case TraceMemoryPageFaultDuration:
		en, cn = "page fault handling CPU work", "缺页处理耗时"
	case TraceMemoryDirectReclaim:
		en, cn = "direct memory reclaim CPU work", "直接内存回收耗时"
	case TraceMediaCodec:
		en, cn = "audio/video codec CPU work", "音视频编解码执行耗时"
	case TraceGraphicsAPIWork:
		en, cn = "graphics API CPU work", "图形接口执行耗时"
	case TraceGraphicsBufferWork:
		en, cn = "graphics buffer CPU work", "图形缓冲区处理耗时"
	case TraceAudioProcessing:
		en, cn = "audio processing CPU work", "音频处理耗时"
	case TraceDataSerialize:
		en, cn = "data serialization", "数据序列化耗时"
	case TraceCompression:
		en, cn = "compression or decompression", "数据压缩或解压耗时"
	case TraceCrypto:
		en, cn = "encryption or decryption CPU work", "加解密计算耗时"
	case TraceDataSort:
		en, cn = "data sorting", "数据排序耗时"
	case TraceObjectAllocation:
		en, cn = "object allocation", "对象分配耗时"
	case TraceDatabaseQuery:
		en, cn = "database execution", "数据库执行耗时"
	case TraceAOSPRenderWait:
		en, cn = "UI / RenderThread synchronization wait", "UI 与渲染线程同步等待"
	case TraceAOSPRenderState:
		en, cn = "RenderThread state synchronization", "UI 与渲染线程状态同步执行"
	case TraceOHUIUpdate:
		en, cn = "UI state update CPU execution", "UI 状态更新 CPU 执行"
	case TraceOHUIInput:
		en, cn = "UI input CPU execution", "UI 输入处理 CPU 执行"
	case TraceOHUITransaction:
		en, cn = "UI transaction submission CPU execution", "UI 事务提交 CPU 执行"
	case TraceOHRSTransaction:
		en, cn = "RS transaction processing CPU execution", "RS 事务处理 CPU 执行"
	case TraceOHRSSync:
		en, cn = "RS parameter synchronization CPU execution", "RS 参数同步 CPU 执行"
	case TraceOHRSCache:
		en, cn = "RS cache work CPU execution", "RS 缓存工作 CPU 执行"
	case TraceOHRSHandoff:
		en, cn = "RS thread handoff CPU execution", "RS 线程交接 CPU 执行"
	case TraceOHRSOutput:
		en, cn = "RS output call CPU execution", "RS 输出调用 CPU 执行"
	case TraceOHRSDirect:
		en, cn = "RS direct composition CPU execution", "RS 直接合成 CPU 执行"
	case TraceOHRSSkip:
		en, cn = "RS drawable skip check CPU execution", "RS 节点跳过检查 CPU 执行"
	case TraceOHCustomBuild:
		en, cn = "custom component build", "自定义组件构建"
	case TraceOHLazyBuild:
		en, cn = "list item build or measurement", "列表项构建／测量"
	case TraceOHTextMeasure:
		en, cn = "text measurement", "文本测量"
	case TraceOHDirtyLayout:
		en, cn = "dirty node refresh and layout", "脏节点刷新及布局"
	case TraceOHActiveAnimation:
		en, cn = "active animation calculation", "动画计算"
	case TraceOHRSSyncWait:
		en, cn = "RS parameter synchronization blocked wait", "RS 参数同步阻塞等待"
	case TraceOHRSCacheWait:
		en, cn = "RS cache work blocked wait", "RS 缓存工作阻塞等待"
	case TraceOHRSHandoffWait:
		en, cn = "RS thread handoff blocked wait", "RS 线程交接阻塞等待"
	case TraceOHRSOutputWait:
		en, cn = "RS output call blocked wait", "RS 输出调用阻塞等待"
	case TraceGraphicsReadbackCPU:
		en, cn = "graphics readback CPU", "图形读回 CPU 执行"
	case TraceGraphicsReadbackWait:
		en, cn = "graphics readback synchronization wait", "图形读回同步等待"
	case TraceGraphicsReadbackFenceWait:
		en, cn = "graphics readback source buffer wait", "图形读回等待源 Buffer"
	case TraceGPUCompletionWait:
		en, cn = "forced GPU completion wait", "强制等待 GPU 完成"
	case TraceTextLayout:
		en, cn = "text layout", "文本排版"
	case TraceAndroidRVPrefetch:
		en, cn = "RecyclerView prefetch", "列表预取"
	case TraceComposeLayout:
		en, cn = "Compose measurement and layout", "Compose 测量布局"
	case TraceGraphicsContextCreation:
		en, cn = "graphics context creation", "图形上下文创建"
	case TraceGraphicsCapture:
		en, cn = "drawing debug capture", "绘制调试捕获"
	case TraceInputHandler:
		en, cn = "input event processing", "输入事件处理"
	case TraceShaderCacheCPU:
		en, cn = "shader cache work", "Shader 缓存处理"
	case TraceAndroidRepeatedTraversal:
		en, cn = "repeated traversal", "重复布局遍历"
	case TraceComposeRecomposition:
		en, cn = "Compose recomposition", "Compose 重组"
	case TraceAndroidRVBind:
		en, cn = "RecyclerView item binding", "RecyclerView 列表项绑定"
	case TraceAndroidRVCreate:
		en, cn = "view creation or layout inflation", "视图创建／布局膨胀"
	case TraceClassLoading:
		en, cn = "class loading", "类加载"
	case TraceImageEncode:
		en, cn = "image encoding", "图片编码"
	case TraceOHPageLoad:
		en, cn = "page routing or code loading", "页面路由／代码加载"
	case TraceOHRSMarshal:
		en, cn = "render command packaging or sending", "渲染指令打包／发送"
	case TraceOHFFRTWait:
		en, cn = "FFRT task wait", "FFRT 任务等待"
	case TraceGCExecution:
		en, cn = "GC execution", "GC 执行耗时"
	case TraceBufferQueueWait:
		en, cn = "BufferQueue submission wait", "BufferQueue 等待阻塞提交"
	case TraceHarmonyBufferWait:
		en, cn = "Buffer/Fence composition wait", "Buffer/Fence 等待阻塞合成"
	case TraceIRQRunningOverlap:
		en, cn = "interrupt overlap on scheduled CPU", "中断占用所在 CPU"
	case TraceResourceFrequencyCap:
		en, cn = "frequency cap", "限频"
	case TraceFrequencyRampDelay:
		en, cn = "frequency ramp delay", "提频慢"
	case TraceCapacityRestrictedRunning:
		en, cn = "low-capacity execution under CPU affinity", "CPU 亲和限制下的低容量核运行"
	case TraceHigherCapacityIdle:
		en, cn = "allowed higher-capacity CPU idle", "未迁大核"
	case TraceHigherCapacityOccupied:
		en, cn = "allowed higher-capacity CPUs occupied", "高算力核被占用"
	case TraceOHUIBuild:
		en, cn = "UI component build CPU execution", "UI 组件构建 CPU 执行"
	case TraceOHUIAnimation:
		en, cn = "UI animation CPU execution", "UI 动画 CPU 执行"
	case TraceOHRSAnimation:
		en, cn = "Render Service animation CPU execution", "RS 动画 CPU 执行"
	case TraceOHRSOcclusion:
		en, cn = "Render Service occlusion CPU execution", "RS 遮挡计算 CPU 执行"
	case TraceOHRSPrepare:
		en, cn = "Render Service scene preparation CPU execution", "RS 场景准备 CPU 执行"
	case TraceOHRSDraw:
		en, cn = "Render Service draw CPU execution", "RS 绘制调用 CPU 执行"
	case TraceOHUILayout:
		en, cn = "UI layout CPU execution", "UI 布局任务 CPU 执行"
	case TraceOHUIRenderTask:
		en, cn = "UI render update CPU execution", "UI 渲染更新任务 CPU 执行"
	case TraceOHRSCommand:
		en, cn = "Render Service command CPU execution", "RS 渲染指令 CPU 执行"
	case TraceOHHardwareCommit:
		en, cn = "hardware layer commit CPU execution", "Hardware 提交 CPU 执行"
	case TraceFFRTExecutorCPU:
		en, cn = "FFRT task CPU execution", "FFRT 任务 CPU 执行"
	case TraceNetworkConnect:
		en, cn = "network connection wait", "网络连接建立等待"
	case TraceNetworkDNS:
		en, cn = "DNS resolution wait", "DNS 解析等待"
	case TraceNetworkProcessing:
		en, cn = "HTTP callback processing", "HTTP 回调处理"
	case TraceNetworkResponseWait:
		en, cn = "network response wait", "网络响应等待"
	case TraceNetworkTLS:
		en, cn = "TLS handshake wait", "TLS 握手等待"
	case "shader_compile":
		en, cn = "shader processing", "着色器处理"
	case "runtime_compile":
		en, cn = "runtime compilation", "运行时编译"
	case "texture_upload":
		en, cn = "texture upload", "纹理上传"
	case TraceMeasuredTextureUpload:
		en, cn = "texture upload CPU work", "纹理上传耗时"
	case "gc_pause":
		en, cn = "GC pause", "GC暂停"
	}
	if zh {
		return cn
	}
	return en
}

// FormatTraceFamilyMeasurement keeps an engine family value beside its own
// record population and folding ruler on answer-writing surfaces. It consumes
// FamilyMember* only: display-fold Merged* counts and another query's physical
// occurrence inventory are different populations. Missing measurements remain
// absent; this formatter creates no fact, relation or ranking authority.
func FormatTraceFamilyMeasurement(count int, maximum float64, fold, lang string) string {
	if count <= 1 {
		return ""
	}
	zh := strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "zh")
	var parts []string
	if zh {
		parts = append(parts, fmt.Sprintf("%d 条计量记录（不是物理发生次数）", count))
	} else {
		parts = append(parts, fmt.Sprintf("%d measurement records (not physical occurrences)", count))
	}
	var ruler string
	timed := false
	switch strings.TrimSpace(fold) {
	case TraceFamilyFoldSumDisjoint:
		ruler, timed = "sum of disjoint intervals within this family", true
		if zh {
			ruler = "本组互斥区间求和"
		}
	case TraceFamilyFoldIntervalUnion:
		ruler, timed = "interval union within this family", true
		if zh {
			ruler = "本组区间去重并集"
		}
	case "max_overlap_fallback":
		ruler = "maximum-record fallback; overlap not resolved"
		if zh {
			ruler = "取记录最大值回退；重叠尚未消解"
		}
	case "count_sum":
		ruler = "count-equivalent aggregation, not wall-clock time"
		if zh {
			ruler = "计数当量聚合，不是墙钟时长"
		}
	default:
		ruler = "aggregation basis not established"
		if zh {
			ruler = "聚合口径未明确"
		}
	}
	// Preserve every positive finite maximum, but only an explicitly timed
	// fold licenses milliseconds. The fallback also admits non-interval
	// composite/advisory measures; count-equivalent and unknown rulers must
	// not acquire a guessed duration unit. Zero is the absent wire value.
	if maximum > 0 && !math.IsNaN(maximum) && !math.IsInf(maximum, 0) {
		if zh && timed {
			parts = append(parts, fmt.Sprintf("记录最大值 %.3f 毫秒（不一定是单次时长）", maximum))
		} else if timed {
			parts = append(parts, fmt.Sprintf("record maximum %.3f ms (not necessarily one occurrence)", maximum))
		} else if zh {
			parts = append(parts, fmt.Sprintf("记录最大值 %.3f（沿用本行计量口径，非单次时长）", maximum))
		} else {
			parts = append(parts, fmt.Sprintf("record maximum %.3f (in this row's measure, not a single-occurrence duration)", maximum))
		}
	}
	parts = append(parts, ruler)
	if zh {
		return strings.Join(parts, "；")
	}
	return strings.Join(parts, "; ")
}
