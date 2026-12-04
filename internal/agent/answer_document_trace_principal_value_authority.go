package agent

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// renderAnswerDocTracePrincipalValueAuthority is the final, compact typed
// numeric handoff shown immediately before the submission checklist. The same
// target resolver and authority builders feed the post-finalize deterministic
// leading cards, so the model sees their principal values before composing its
// prose instead of learning them only after emit.
//
// This is deliberately soft guidance. It reads no raw request, model thinking,
// or draft answer text and does not reject or rewrite the answer.
func renderAnswerDocTracePrincipalValueAuthority(ctx *types.AgentContext) string {
	if ctx == nil {
		return ""
	}
	authorityRM := tool.RuntimeTraceAuthorityRequestModelForAgentContext(ctx)
	if authorityRM == nil {
		return ""
	}
	ledger := answerDocObservationLedger(ctx)
	wakeupTargetCPUIntegrity := types.BuildTraceWakeupTargetCPUIntegrity(ledger)
	projectionSet := types.CompileTraceCausalProjectionSet(ledger)
	stateAllowed := types.RuntimeTraceTargetStateMaterializationAllowed(authorityRM, projectionSet)
	waitAllowed := types.RuntimeTraceTargetWaitMaterializationAllowed(authorityRM, projectionSet)
	wakeupAllowed := types.RuntimeTraceWakeupEdgeMaterializationAllowed(authorityRM, projectionSet)
	if !stateAllowed && !waitAllowed && !wakeupAllowed {
		return ""
	}
	var states []types.TraceTargetStateScopeAuthority
	if stateAllowed {
		states = types.BuildTraceTargetStateScopeAuthorities(projectionSet)
	}
	var waits []types.TraceTargetWaitSummaryAuthority
	var blocking []types.TraceBlockingWallClockAuthority
	var binderInventories []types.ObservationRecord
	var binderRecap string
	if waitAllowed {
		waits = types.BuildTraceTargetWaitSummaryAuthorities(ledger, authorityRM)
		blocking = types.BuildTraceBlockingWallClockAuthorities(ledger, authorityRM)
		binderLedger := ledger
		binderLedger.Records, _ = answerDocSelectedWindowObservationRecords(ctx, ledger.Records)
		binderInventories = traceBinderInventoryRecords(binderLedger, authorityRM)
		binderRecap = renderAnswerDocBinderInventoryWithIdentity(binderLedger, authorityRM, extractAnswerDocLang(ctx), ctx.AnswerRequestIdentity)
	}
	var wakeupEdges []types.TraceWakeupEdgeRoleAuthority
	var wakeupEdgeTotal int
	if wakeupAllowed {
		wakeupEdges, wakeupEdgeTotal = types.BuildTraceWakeupEdgeRoleRecap(ledger, authorityRM)
	}
	wakeupTargetCPUDegradedRecord := make(map[string]bool)
	for _, record := range ledger.Records {
		if wakeupTargetCPUIntegrity.AffectsWakeupRecord(record) {
			wakeupTargetCPUDegradedRecord[strings.TrimSpace(record.ID)] = true
		}
	}
	stateRosterTruncated := stateAllowed && len(projectionSet.OmittedArtifactLabels) > 0
	if len(states) == 0 && len(waits) == 0 && len(blocking) == 0 && len(wakeupEdges) == 0 && !stateRosterTruncated && binderRecap == "" {
		return ""
	}

	var b strings.Builder
	zh := strings.HasPrefix(strings.ToLower(strings.TrimSpace(extractAnswerDocLang(ctx))), "zh")
	b.WriteString("## Runtime Trace Principal Values — Final Typed Recap\n\n")
	b.WriteString("- Use these typed rows only within their displayed query scope. A `supporting_state` row preserves a supplementary query's measurements, not the requested-window total; keep its values and scope separate. The rows recap the same authority used by the deterministic answer lead; later blocked-reason records, IPC request counts, transport latency, capped exploration rows, per-CPU aggregate groups, or narrative estimates cannot replace their caliber.\n")
	b.WriteString("- `principal_state` is the selected-window authority for a target thread's running/runnable/sleep/D-state totals. A perf-triage `time_semantics` duration is the whole attachment's first-to-last timestamp extent; it is unit/provenance context only and must never replace a `principal_state` value or be emitted as the target's selected-window state total. If an earlier narrative or model-authored aggregate used the attachment extent for that purpose, keep the model's diagnosis but correct the numeric caliber from `principal_state`.\n")
	b.WriteString("- Within a `principal_state` row, `head_carry` or `tail_open` marked `already_included=true` is selected-window wall clock already contained in its named state and in `accounted_total`; never add it again, call it outside the selected window, or combine it with `unaccounted`. Only `unaccounted` is the separate uncovered remainder, and insufficient boundary evidence means its state is unknown. If an earlier model aggregate/completion note conflicts, use this final typed accounting while keeping the conclusion model-authored.\n")
	b.WriteString("- state_account_observation_id binds each recap to its own query evidence. tail_open is query-local: that account did not observe a closing event; it does not say every independent query lacks one. Retain each native selector's own witness scope and actual endpoints. A later query's observed closure does not rewrite this account or its selected-window totals; a clipped interval duration is not the full interval duration.\n")
	b.WriteString("- A complete D/IO-state wait roster row authorizes its exact roster count and wall-clock sum, not all target waits. A capacity-truncated blocking row authorizes only the displayed observed lower bound (`>=`); never turn it into an exact total, a unique/only occurrence, or a claim that every other request caused no blocking.\n\n")
	b.WriteString("- Complete target-wait rows below are compiled from the uncapped typed per-occurrence leaves. An earlier `target_wait_occurrence_prompt=status=incomplete,emitted=N,total=M` row describes only that compact prompt preview, not an incomplete engine roster. When this recap publishes `permission=exact_complete_rowset`, use its full count/sum/rows and never call the underlying roster incomplete or reconcile its preview-prefix sum with another measurement.\n\n")
	b.WriteString("- " + types.FormatTargetStateAccountCaliber(extractAnswerDocLang(ctx)) + "\n\n")
	b.WriteString("- " + types.TraceSchedulerWaitPartitionTeaching + "\n\n")
	if zh {
		b.WriteString("- 缺失边界：若完整的 D/IO 状态等待清单报告为零，仅表示该清单内没有匹配的 D/io_wait 或带 IO 等待标记的 S 状态区间；不表示阻塞原因记录、Binder 等待清单或独立 IO 完成闭合等待清单为空。清单缺失或不可用不等于零。不能据此把 S 状态判成主动休眠，不能证明 sleep/nanosleep 调用，也不能排除系统调用或外部依赖。只有独立的系统调用、业务片段、阻塞原因、唤醒或依赖关系证据才能命名具体等待机制。\n\n")
	} else {
		b.WriteString("- Absence boundary: If a complete D/IO-state wait roster reports zero, that means only no matching D/io_wait or S-with-IO-marker intervals in that roster; it does not imply an empty blocked-reason census, Binder wait inventory, or independently completion-closed IO wait inventory. Missing or unavailable rosters are not zero. It does not classify an S interval as cooperative or voluntary sleep, prove a sleep/nanosleep syscall, rule out a syscall or dependency, or establish the wait mechanism. Name a mechanism only from separate syscall, span, blocked-reason, wakeup, or dependency evidence.\n\n")
	}
	b.WriteString("- `sched_blocked_reason.caller` is the kernel-reported wait call-site/symbol associated with that target interval. It can describe where the target blocked, but it is not a typed resource identity, lock owner, or holder thread. Only a separate typed holder/owner relation may authorize holder language.\n\n")
	b.WriteString("- Wakeup endpoint values are role-bound. Never swap a waker's priority/class/CPU with the wakee's values, and do not compare or strengthen the relation beyond its row-local caliber. Reuse the native priority_relation with its priority_relation_caliber and endpoint artifact sources; raw_priority_uninterpreted supplies no priority ordering, and an absent relation is unknown rather than equality. A lower-priority waker alone establishes neither priority inversion nor a root cause.\n\n")
	if len(wakeupTargetCPUDegradedRecord) > 0 {
		fmt.Fprintf(&b, "- Wakeup target-CPU integrity boundary: %d valid target_cpu values in the affected query window are all zero while wakeups originate on %d CPUs. Keep the raw waker CPU and every endpoint/priority/dependency fact, but do not use affected target_cpu values or their derived same/cross-CPU labels as strong placement authority; this advisory changes no chain, rank, or arithmetic.\n\n", wakeupTargetCPUIntegrity.ObservedCount, wakeupTargetCPUIntegrity.EmitterCPUCount)
	}
	if zh {
		b.WriteString("- 不同 authority 行的数值差本身不是关系证据；除非另有 explicit typed relation 证明，不得把 record/occurrence/partition 的差值解释成窗口边界、重叠、精度误差或缺失闭合。\n\n")
	} else {
		b.WriteString("- A numeric delta between authority rows is not relation evidence. Unless a separate explicit typed relation proves it, do not explain record/occurrence/partition differences as window-boundary effects, overlap, precision drift, or missing closure.\n\n")
	}

	if stateRosterTruncated {
		fmt.Fprintf(&b,
			"- principal_state_roster_coverage: visible_accounts=%d; additional_artifact_partitions_omitted=%d; status=`capacity_truncated`; complete=false; omitted_state_accounts=`not_evaluated`\n",
			len(states),
			len(projectionSet.OmittedArtifactLabels),
		)
	}
	for _, state := range states {
		role := "principal_state"
		if state.WindowScope.IsSupportingExploration() {
			role = "supporting_state"
		}
		fmt.Fprintf(&b,
			"- %s: artifact=`%s`; target=`%s`; window=`%.6f..%.6f`; running=%.3fms; runnable=%.3fms; sleep=%.3fms; d_state=%.3fms; io_wait=%.3fms; accounted_total=%.3fms; window_ms=%.3fms; coverage_status=`%s`",
			role,
			state.ArtifactLabel,
			state.Subject,
			state.WindowStartTs,
			state.WindowEndTs,
			state.RunningMS,
			state.RunnableMS,
			state.SleepMS,
			state.DStateMS,
			state.IOWaitMS,
			state.TotalMS,
			state.WindowMS,
			state.CoverageStatus,
		)
		fmt.Fprintf(&b, "; state_account_observation_id=%q", state.EvidenceID)
		if scope := state.WindowScope.Format(extractAnswerDocLang(ctx)); scope != "" {
			fmt.Fprintf(&b, "; scope_note=%q", scope)
		}
		if state.UnaccountedMS > 0 {
			fmt.Fprintf(&b, "; unaccounted=%.3fms (typed boundary evidence is insufficient to assign this remainder to any state)", state.UnaccountedMS)
		}
		if state.HeadCarryMS > 0 && state.HeadCarryState != "" {
			fmt.Fprintf(&b, "; head_carry=%.3fms state=`%s` already_included=true", state.HeadCarryMS, state.HeadCarryState)
		}
		if state.TailOpenMS > 0 && state.TailOpenState != "" {
			fmt.Fprintf(&b, "; tail_open=%.3fms state=`%s` already_included=true", state.TailOpenMS, state.TailOpenState)
		}
		b.WriteByte('\n')
	}
	for _, wait := range waits {
		queryScope := wait.WindowScope.ForWindow(wait.WindowStartTs, wait.WindowEndTs)
		scopeRole := strings.TrimSpace(string(wait.RequestedScopeRole))
		if scopeRole == "" {
			scopeRole = "unclassified"
		}
		fmt.Fprintf(&b,
			"- principal_wait_occurrences: artifact=`%s`; target=`%s`; window=`%s`; scope_role=`%s`; permission=`exact_complete_rowset`; occurrence_count=%d; d_state_occurrences=%d; io_wait_occurrences=%d; sleep_iowait_occurrences=%d; other_wait_occurrences=%d; wall_clock_sum=%.3fms",
			wait.ArtifactLabel,
			wait.Subject,
			types.FormatTraceRuntimeAccountWindow(wait.WindowStartTs, wait.WindowEndTs, extractAnswerDocLang(ctx)),
			scopeRole,
			wait.Count,
			wait.DStateOccurrences,
			wait.IOWaitOccurrences,
			wait.SleepIOWaitOccurrences,
			wait.OtherWaitOccurrences,
			wait.WallClockMS,
		)
		if queryScope.Role == types.TraceQueryWindowScopeUnknownQueryWindow {
			fmt.Fprintf(&b, "; query_scope_note=`%s`", queryScope.Format(extractAnswerDocLang(ctx)))
		}
		if len(wait.Callers) > 0 {
			fmt.Fprintf(&b, "; blocked_reason_callers=`%s`; caller_role=`kernel_reported_wait_callsite`; holder_authority=`not_provided_by_caller`", strings.Join(wait.Callers, "`, `"))
		}
		b.WriteString("; use this occurrence count rather than blocked_reason record count or aggregate-group count\n")
		if answerDocWaitHasRequestedPrincipalInSameTarget(waits, wait) && !wait.IsRequestedScopePrincipal() {
			b.WriteString("  - scope_boundary=`supporting exploration window only; do not use this row's count, total, or occurrence roster as the answer for the requested artifact scope.`\n")
			continue
		}
		for _, occurrence := range wait.Occurrences {
			fmt.Fprintf(&b, "  - principal_occurrence=`%s`\n", occurrence.DisplayLine())
		}
		if zh {
			window := fmt.Sprintf("在 %.6f..%.6f 窗内", wait.WindowStartTs, wait.WindowEndTs)
			if queryScope.Role == types.TraceQueryWindowScopeUnknownQueryWindow {
				window = "在实际查询范围未明确的这份清单中"
			}
			fmt.Fprintf(&b,
				"  - principal_conclusion_zh=`%s %s的 D/IO 状态等待清单共 %d 段，墙钟合计 %.3fms",
				wait.Subject,
				window,
				wait.Count,
				wait.WallClockMS,
			)
			if len(wait.Callers) > 0 {
				fmt.Fprintf(&b, "，内核报告的等待调用点/符号为 %s（不据此推断资源持有者）", strings.Join(wait.Callers, "、"))
			}
			b.WriteString("。本清单统计 D/io_wait 及内核 IO 等待标记确认的 S 态，不统计未带 IO 等待标记的 S 态睡眠或可运行等待；清单为零不排除独立 Binder 等待或 IO 完成唤醒证明的线程阻塞，各清单可能重叠，不可直接相加。`\n")
		} else {
			window := fmt.Sprintf("In %.6f..%.6f", wait.WindowStartTs, wait.WindowEndTs)
			if queryScope.Role == types.TraceQueryWindowScopeUnknownQueryWindow {
				window = "For this roster whose actual query window is unknown"
			}
			fmt.Fprintf(&b,
				"  - principal_conclusion_en=`%s, %s's D/IO-state wait roster contains exactly %d interval(s), totaling %.3fms",
				window,
				wait.Subject,
				wait.Count,
				wait.WallClockMS,
			)
			if len(wait.Callers) > 0 {
				fmt.Fprintf(&b, ", with kernel-reported wait call-site/symbol(s) %s (not holder identity)", strings.Join(wait.Callers, ", "))
			}
			b.WriteString(". This roster counts D/io_wait and S-state waits confirmed by kernel IO-wait markers; it does not count unmarked S-state sleep or runnable time. A zero roster does not rule out independent Binder waits or blocking proven by an IO-completion wakeup; these accounts may overlap and must not be added directly.`\n")
		}
	}
	for _, block := range blocking {
		permission := "bounded_observation"
		occurrenceToken := fmt.Sprintf("%d", len(block.Occurrences))
		wallClockToken := fmt.Sprintf("%.3fms", block.ObservedMS)
		if block.CoverageStatus == "complete" {
			permission = "exact_complete"
		} else if block.CoverageStatus == "lower_bound_capacity_truncated" {
			permission = "lower_bound_only"
			occurrenceToken = fmt.Sprintf(">=%d", len(block.Occurrences))
			wallClockToken = fmt.Sprintf(">=%.3fms", block.ObservedMS)
		}
		fmt.Fprintf(&b,
			"- principal_blocking: artifact=`%s`; target=`%s`; selected_window=`%s`; blocking_type=`%s`; permission=`%s`; observed_occurrences=%s; observed_wall_clock=%s; coverage_status=`%s`\n",
			block.ArtifactLabel,
			block.Subject,
			block.SelectedWindow,
			block.Type,
			permission,
			occurrenceToken,
			wallClockToken,
			block.CoverageStatus,
		)
		if traceBinderInventoryMatchesBlocking(binderInventories, block, ledger) {
			// Keep the measured legacy row intact, but don't teach that its
			// selected/capped population is the independent inventory's total.
			fmt.Fprintf(&b, "  - selected blocking-view scope: %s\n", traceBinderInventoryScopeNote(zh))
			continue
		}
		switch {
		case block.CoverageStatus == "complete" && zh:
			fmt.Fprintf(&b,
				"  - principal_conclusion_zh=`关于 %s，%s 在窗 %s 内确切发生 %d 次，目标阻塞墙钟合计 %.3fms。`\n",
				block.Type, block.Subject, block.SelectedWindow, len(block.Occurrences), block.ObservedMS)
		case block.CoverageStatus == "complete":
			fmt.Fprintf(&b,
				"  - principal_conclusion_en=`For %s, %s has exactly %d occurrence(s) in %s, totaling %.3fms of target blocking wall clock.`\n",
				block.Type, block.Subject, len(block.Occurrences), block.SelectedWindow, block.ObservedMS)
		case block.CoverageStatus == "lower_bound_capacity_truncated" && zh:
			fmt.Fprintf(&b,
				"  - principal_conclusion_zh=`关于 %s，当前只确认 %s 在窗 %s 内至少 %d 次、至少 %.3fms；由于查询结果容量受限，全窗总次数和总量未知，不能表述为只有、唯一或总计，也不能断言其他请求没有阻塞。%s`\n",
				block.Type, block.Subject, block.SelectedWindow, len(block.Occurrences), block.ObservedMS,
				traceBlockingCapacityScopeNote(block.CoverageStatus, zh))
		case block.CoverageStatus == "lower_bound_capacity_truncated":
			fmt.Fprintf(&b,
				"  - principal_conclusion_en=`For %s, the current evidence confirms at least %d occurrence(s) and at least %.3fms for %s in %s. The published query result is capacity-limited, so the full-window count and total are unknown; do not say only/unique/total or claim that every other request caused no blocking. %s`\n",
				block.Type, len(block.Occurrences), block.ObservedMS, block.Subject, block.SelectedWindow,
				traceBlockingCapacityScopeNote(block.CoverageStatus, zh))
		}
	}
	b.WriteString(binderRecap)
	dispatchScopes, scopeAliases, dispatchEnds := traceFirstDispatchRecap(ledger, wakeupEdges)
	b.WriteString(dispatchScopes)
	for _, edge := range wakeupEdges {
		scope := edge.Scope
		if alias := scopeAliases[scope]; alias != "" {
			scope = alias
		}
		fmt.Fprintf(&b,
			"- principal_wakeup_edge_roles: artifact=`%s`; scope=`%s`; waker=`%s`; wakee=`%s`",
			edge.ArtifactLabel, scope, edge.Waker, edge.Wakee,
		)
		if edge.WakeupTimestamp != "" {
			fmt.Fprintf(&b, "; wakeup_ts=%s", edge.WakeupTimestamp)
		}
		if edge.WakerPriority != "" {
			fmt.Fprintf(&b, "; waker_priority=`%s`", edge.WakerPriority)
			if edge.WakerPrioritySource != "" {
				fmt.Fprintf(&b, "; waker_priority_source=`%s`", edge.WakerPrioritySource)
			}
		}
		if edge.WakeePriority != "" {
			fmt.Fprintf(&b, "; wakee_priority=`%s`", edge.WakeePriority)
			if edge.WakeePrioritySource != "" {
				fmt.Fprintf(&b, "; wakee_priority_source=`%s`", edge.WakeePrioritySource)
			}
			if edge.WakeePriorityAuthority != "" {
				fmt.Fprintf(&b, "; wakee_priority_authority=`%s`", edge.WakeePriorityAuthority)
			}
		}
		if edge.WakerPriorityArtifactSource != "" {
			fmt.Fprintf(&b, "; "+types.TraceNoteKeyWakerPriorityArtifactSource+"=`%s`", edge.WakerPriorityArtifactSource)
		}
		if edge.WakeePriorityArtifactSource != "" {
			fmt.Fprintf(&b, "; "+types.TraceNoteKeyWakeePriorityArtifactSource+"=`%s`", edge.WakeePriorityArtifactSource)
		}
		if edge.PriorityRelation != "" {
			fmt.Fprintf(&b, "; "+types.TraceNoteKeyPriorityRelation+"=`%s`", edge.PriorityRelation)
		}
		if edge.PriorityRelationCaliber != "" {
			fmt.Fprintf(&b, "; priority_relation_caliber=`%s`", edge.PriorityRelationCaliber)
		}
		if edge.WakerCPU != "" {
			fmt.Fprintf(&b, "; waker_cpu=%s", edge.WakerCPU)
		}
		targetCPUDegraded := wakeupTargetCPUDegradedRecord[strings.TrimSpace(edge.SourceRecordID)]
		if edge.WakeeTargetCPU != "" && !targetCPUDegraded {
			fmt.Fprintf(&b, "; wakee_target_cpu=%s", edge.WakeeTargetCPU)
		}
		if edge.CPURelation != "" && !targetCPUDegraded {
			fmt.Fprintf(&b, "; cpu_relation=`%s`", edge.CPURelation)
		}
		if targetCPUDegraded {
			b.WriteString("; target_cpu_placement_authority=`withheld_by_window_scoped_integrity_advisory`")
		}
		b.WriteString(dispatchEnds[edge.SourceRecordID])
		b.WriteString("; role_binding=`exact_row_local`; conclusion_owner=`model`\n")
	}
	if wakeupEdgeTotal > len(wakeupEdges) {
		fmt.Fprintf(&b, "- principal_wakeup_edge_role_coverage: emitted=%d; total=%d; complete=false; omitted_rows=`not_evaluated_in_this_compact_recap`\n", len(wakeupEdges), wakeupEdgeTotal)
	}
	b.WriteByte('\n')
	return b.String()
}
