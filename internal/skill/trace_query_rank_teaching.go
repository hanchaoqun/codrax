package skill

// TraceRootCauseRankOrderTeaching is the short ordering contract shared by
// view discovery, tool schemas, investigation and answer handoff. The full
// effective-impact matrix stays on the tool; this sentence must not become a
// second copy of its row-family pricing rules.
const TraceRootCauseRankOrderTeaching = "Preserve the emitted chain_relevance, channel, and tier. Within each eligible causal lane, compare authorized positive contenders by effective_impact_ms before score. Only rank #1 is primary on the elected causal ladder; an adjacent channel's rank=1 is not a primary cause, and later positive contenders are secondary/tertiary. Raw occupancy does not authorize re-ranking or promotion of context_only/background rows."

// TraceWakeupDependencyCreditTeaching is the one source of the rule that
// prices a thread other than the analysed one by its wakeup of the analysed
// thread (HMC377 E2, owner ruling 2026-11-18). Tool description, trace skill
// and answer boundary note all quote this sentence instead of restating it.
const TraceWakeupDependencyCreditTeaching = "A thread that woke the analysed thread counts as a cause only for its own time (ready, blocked, or deterministic work) inside the wait of the analysed thread that this wakeup ended; its time before that wait began or after the wakeup is supporting context, and a wakeup that found the analysed thread not waiting counts nothing."

// TraceBlockingDiagnosisTeaching keeps investigation and publication on the same
// evidence standard for blocking diagnoses, regardless of the scheduler state.
const TraceBlockingDiagnosisTeaching = "For each material blocking interval or recurring wait on the critical path, identify the waiter, wait bounds and wall time, then join the wait entry and completion through the recorded object, transaction, owner, resource, or handoff. For Sleep and D-state, inspect the events immediately before switch-out and wakeup. A contention marker that closed before switch-out is context, not the measured sleep. For locks, I/O, IPC and other sync waits, use matching holder/release, request/completion, transaction/reply or fence/signal identities. Explain each peer in the exact downstream wait window: name the work and its deduplicated marker coverage while Running, state any running time outside paired markers, identify CPU competition while Runnable, or follow the next material upstream wait. For a broad wrapper such as DrawFrames, draw or flush commands, inspect nested slices on the same thread and frame, using a bounded event search if needed. Report the costliest concrete operations and their measured durations in the main explanation. Link shader work to the enclosing draw operation and check cache hit versus actual compilation. Identify uploaded texture dimensions or layer names when recorded. Keep nested times non-additive and leave unobserved UI content unnamed. Use the native diagnosis for exact-window values. Lead with measured wait, specific peer work and its evidence; label placement-only and placement-plus-frequency estimates separately, never add them or quote either as measured wait savings. If the wakeup is known and the wait object or completion link is missing, say which link is missing. Keep intake verification out of the report. Reuse matching native evidence and batch independent checks."

// TraceRecordedWaitTeaching is the one source of the investigation-side rule
// for a semantic span whose marker records a wait: it is waiting time of the
// thread that records it, not work that thread executed. The tool's
// root-cause matrix, the trace skill and the explorer's work-relation note
// quote it instead of restating it. Its second sentence states only bases the
// engine can give such a row on a thread other than the analysed one.
const TraceRecordedWaitTeaching = "A semantic span whose marker records that its thread is waiting for work another thread performs is a recorded wait, not work its own thread executed: its duration is that thread's waiting time. On a thread other than the analysed one such a row never takes host_wakeup_edge_pre_span and is on-chain only as a semantic_chain_interval_relation row. Report it as a wait with its own duration and look for the awaited work on the thread whose wakeup ended the wait; the optimization-point statements about semantic work do not apply to it."

// TraceFrameFlowEvidenceTeaching preserves the frame-flow capability without
// mistaking the current sorted-span adjacency producer for a causal connector.
const TraceFrameFlowEvidenceTeaching = "temporal-sequence edges linking one frame's UI/RS/GPU stage spans; latency_ms is a clamped nonnegative gap between temporally ordered spans (overlap may report zero), not measured communication latency. Stage labels do not prove the owning thread's role. Current adjacent-span edges carry causal_conclusion=unproven and are not cross-thread causal proof without an explicit typed connector such as an async cookie, scheduler/IPC edge, or official flow identifier"
