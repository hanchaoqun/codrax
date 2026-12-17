package tracequery

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// TestCausalTokenRegistryGoldenSnapshot pins the ENTIRE causal-token registry
// (RN-16 §7.9, modeled on the 69-kind analysis golden): every token with its
// lane / additivity / subject / row-token flag / zh-label ref, one line each,
// sorted. Any registry edit — adding a token, moving a lane, changing
// additivity or subject — shows up as a golden diff and forces a conscious
// review against the §7.4 demand/supply ruling and the §7.5 supply_pressure
// final ruling (read the registry header before updating this list).
func TestCausalTokenRegistryGoldenSnapshot(t *testing.T) {
	golden := []string{
		"android_repeated_traversal|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"android_rv_bind|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"android_rv_create|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"android_rv_prefetch|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"aosp_render_state_sync|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"aosp_render_sync_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"art_app_image_update_cpu|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"audio_processing|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"binder_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"block_io_by_inode|io_blocking|wall_clock_per_thread|either|row|runtimeTraceRootCauseTypeZHLabel",
		"blocked_reason|io_blocking|count|per_thread|row|",
		// EVOLUTION RECORD (2026-07-08, PTV8-RCR-B UXA 域A #1/域D S1,
		// docs/design/real_trace_campaign_20260705.md §24.5): blocking_span
		// gains zh 持锁阻塞 via runtimeTraceRootCauseTypeZHLabel — LabelZhRef
		// column ONLY moved (was ""); lane bytes identical.
		"blocking_span|lock_contention|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"bufferqueue_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"class_loading|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"class_verification|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"compose_layout|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"compose_recomposition|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"compression|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"compute_supply|compute_delivery|cross_thread_cpu_ms|aggregate_only|row|runtimeTraceRootCauseTypeZHLabel",
		"compute_supply_balance|compute_delivery|cross_thread_cpu_ms|aggregate_only|observation_only|",
		"cpu_affinity_capacity_restriction|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"cpu_affinity_or_cpuset|scheduling_demand|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"cpu_frequency_limit|compute_delivery|cross_thread_cpu_ms|aggregate_only|row|runtimeTraceRootCauseTypeZHLabel",
		"cpu_higher_capacity_occupied|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"cpu_not_migrated_to_higher_capacity|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"cpu_pressure|scheduling_demand|cross_thread_cpu_ms|aggregate_only|row|runtimeTraceRootCauseTypeZHLabel",
		"crypto|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"d_state_or_io_wait|io_blocking|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"data_serialize|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"data_sort|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"database_commit|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"database_lock|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"database_query|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"dma_fence_activity|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"file_io_hot_inode|io_blocking|count|either|row|runtimeTraceRootCauseTypeZHLabel",
		"fragmented_d_state_or_io_wait|io_blocking|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"fragmented_runnable_wait|scheduling_demand|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"fragmented_running|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"fragmented_sleep_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		// Explicit paired GC trace spans are per-thread CPU work; keep them
		// distinct from the aggregate count-only memory_gc event family.
		"frequency_ramp_delay|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"gc_completion_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"gc_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"gc_pause|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"gpu_completion_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"graphics_api_work|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"graphics_buffer_work|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"graphics_capture|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"graphics_context_creation|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"graphics_readback_cpu|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"graphics_readback_fence_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"graphics_readback_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"harmony_animation|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"harmony_buffer_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"harmony_custom_build|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"harmony_dirty_layout|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"harmony_ffrt_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"harmony_lazy_build|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"harmony_page_load|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"harmony_rs_marshal|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"harmony_text_measure|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"image_decode|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"image_encode|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"input_input_handler|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"io_burst_episode|io_blocking|wall_clock_per_thread|either|row|runtimeTraceRootCauseTypeZHLabel",
		"io_latency|io_blocking|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"io_pressure|io_blocking|cross_thread_cpu_ms|either|row|runtimeTraceRootCauseTypeZHLabel",
		"io_wait|io_blocking|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"ipi_activity|irq_aggregate|cross_thread_cpu_ms|aggregate_only|row|runtimeTraceRootCauseTypeZHLabel",
		"irq_activity|irq_aggregate|cross_thread_cpu_ms|aggregate_only|row|runtimeTraceRootCauseTypeZHLabel",
		"irq_burst|irq_aggregate|cross_thread_cpu_ms|aggregate_only|row|runtimeTraceRootCauseTypeZHLabel",
		"jit_compile|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"jit_compile_measured|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"json_parse|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"kernel_irq_running_overlap|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"lock_contention|lock_contention|wall_clock_per_thread|per_thread|observation_only|",
		"low_frequency|compute_delivery|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"media_codec|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"memory_direct_reclaim|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"memory_gc|memory_pressure|count|aggregate_only|row|",
		"memory_page_fault|memory_pressure|count|aggregate_only|row|",
		"memory_page_fault_duration|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"memory_reclaim|memory_pressure|count|aggregate_only|row|",
		// EVOLUTION RECORD (2026-07-08, PTV8-RCR-B UXA 域A #22/域D #7 任务令
		// 终词 无唤醒记录, ledger §24.5): LabelZhRef column ONLY moved (was
		// ""); the wakeup_chain lane bytes are identical (红线 §7.4/§7.5).
		"missing_wakeup|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"monitor_contention|lock_contention|wall_clock_per_thread|per_thread|observation_only|",
		"network_connect|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"network_dns|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"network_processing|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"network_response_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"network_tls|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"object_allocation|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_ffrt_executor_cpu|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_hardware_commit_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_animation_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_cache_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_cache_execution_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_command_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_direct_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_draw_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_handoff_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_handoff_execution_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_occlusion_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_output_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_output_execution_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_prepare_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_skip_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_sync_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_sync_execution_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_rs_transaction_handling|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_ui_animation_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_ui_build_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_ui_input_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_ui_layout_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_ui_render_task_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		// P9 arm c (§29.42 案1 BINDER-MISATTR, 2026-07-12): frame-pacing idle
		// sleep — a written-off binder candidate segment re-minted on its own
		// semantic lane. Wakeup-chain lane (waiting for the next frame tick),
		// per-thread wall clock like its sibling sleep tokens; rank rows carry
		// RootCauseTierContextOnly via a dedicated type arm (never a
		// contender). zh 帧间空闲(等待下一帧).
		"oh_ui_transaction_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"oh_ui_update_execution|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"pacing_idle|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"page_cache_churn|memory_pressure|count|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		// GAP-B2 (2026-07-25): periodic_idle registered — the P2-1 generic-
		// periodic sibling of pacing_idle, latent until the §13.3(a) pacing
		// decoupling made binder-free minting real (construction guard fired
		// on the rank face). Same lane/additivity/subject/label ref.
		"periodic_idle|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"priority_inversion_candidate|scheduling_demand|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"priority_inversion_runnable_wait|scheduling_demand|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"resource_frequency_cap|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"runnable_occupancy|scheduling_demand|wall_clock_per_thread|per_thread|observation_only|",
		"runnable_wait|scheduling_demand|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"running|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"runtime_compile|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"runtime_pause|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"sched_stat_accounting|diagnostic|wall_clock_per_thread|per_thread|row|",
		"scheduler_latency|scheduling_demand|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"shader_cache_cpu|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"shader_compile|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"sleep_wait|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"state_churn|diagnostic|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"storage_sync|wakeup_chain|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		// VS-2 §7.10: per-thread wall-clock decomposition of the subject's OWN
		// running time — the delivery lane's legal per-thread form, distinct
		// from the compute_supply aggregate ledger (§7.10 (5)).
		"supply_fold_deficit|compute_delivery|wall_clock_per_thread|per_thread|observation_only|",
		"supply_pressure|scheduling_demand|cross_thread_cpu_ms|aggregate_only|row|runtimeTraceSupplyPressureDisplayLabel",
		// TEX (§28.1 user ruling 2026-07-09, real_trace_campaign_20260705.md):
		// texture_upload joins as the FIFTH semantic span class — same
		// cpu_work|wall_clock_per_thread|per_thread|row|label shape as the
		// other four. Evolution 2026-07-10: its Chinese UX label is 纹理上传;
		// raw span names and this wire-token row remain verbatim.
		"text_layout|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"texture_upload|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"texture_upload_measured|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		// EVOLUTION RECORD (2026-07-07, §22 PTV7-SPN F5 用户措辞裁定,
		// docs/design/real_trace_campaign_20260705.md): trace_gap gains its zh
		// display word 数据盲区 via runtimeTraceRootCauseTypeZHLabel — the
		// LabelZhRef column ONLY moved (was ""); Lane/Additivity/Subject/
		// RowToken are byte-identical (diagnostic|count|per_thread|row).
		"trace_gap|diagnostic|count|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"trace_span|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
		"unknown_state|diagnostic|wall_clock_per_thread|per_thread|row|",
		"workqueue_activity|cpu_work|wall_clock_per_thread|per_thread|row|runtimeTraceRootCauseTypeZHLabel",
	}

	var got []string
	for _, token := range CausalTokenUniverse() {
		spec, _ := CausalTokenSpecFor(token)
		row := "row"
		if !spec.RowToken {
			row = "observation_only"
		}
		got = append(got, fmt.Sprintf("%s|%s|%s|%s|%s|%s", token, spec.Lane, spec.Additivity, spec.Subject, row, spec.LabelZhRef))
	}

	if len(got) != len(golden) {
		t.Errorf("registry has %d token(s), golden has %d — full current registry:\n%s", len(got), len(golden), strings.Join(got, "\n"))
	}
	for i := 0; i < len(got) && i < len(golden); i++ {
		if got[i] != golden[i] {
			t.Errorf("registry line %d drifted:\n  got:    %s\n  golden: %s", i, got[i], golden[i])
		}
	}
	if t.Failed() {
		t.Fatalf("causal-token registry golden mismatch — if the change is INTENDED, re-read the §7.4 demand/supply ruling and the §7.5 supply_pressure final ruling in docs/design/customer_dead_session_audit_20260703.md (see the registry file header), then update this golden")
	}
}

// TestObservationUnitCompositeScoreTokenMirrorsRegistry pins the cross-package
// token-value identity behind 终判⑧ (§29.96.2, 2026-07-15): the digest Unit
// caliber token declared in types (types cannot import tracequery) must stay
// byte-equal to the registry's composite-score caliber-side class — the
// registry remains the single CLASSIFICATION source (CausalTokenCaliberSideClass),
// and this pin is what makes the mirrored constant safe.
func TestObservationUnitCompositeScoreTokenMirrorsRegistry(t *testing.T) {
	if string(CausalCaliberSideCompositeScore) != types.TraceObservationUnitCompositeScore {
		t.Fatalf("composite-score caliber tokens diverged: registry %q vs types %q",
			CausalCaliberSideCompositeScore, types.TraceObservationUnitCompositeScore)
	}
	if CausalTokenCaliberSideClass("block_io_by_inode") != CausalCaliberSideCompositeScore {
		t.Fatalf("block_io_by_inode must classify composite_score (终判⑧ producer gate)")
	}
}
