package tool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/hanchaoqun/codrax/internal/attachment"
	promptctx "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/filegeneration"
	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tracefence"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

type TraceQuery struct {
	ReadOnly
	EvidenceTool
	// Comparison may need one fresh read when the pure memo predates native
	// source receipts. This flag belongs to a call-local tool value only.
	skipNativeMeasurementMemo bool
	pairWindowStatsSelector   string
	collectFrameLockWork      bool
	// Locked comparison sides return their cursor updates to the parent.
	pairRecordQuery *func()
}

const tracePairWindowStatsMemo = "trace_query_pair_window_stats"

const traceQueryFrameCrossThreadScopeContract = "In frame_timeline/frame_flow, a thread-scope pid/thread selector chooses the anchor but member enumeration remains selected-window cross-thread; explicit target_scope=process remains a proven process-membership filter."

type traceQueryParams struct {
	SamplingDepth        FlexInt                       `json:"sampling_depth,omitempty"`
	SamplingRoot         string                        `json:"sampling_root,omitempty"`
	Comparison           *traceMeasurementPairParams   `json:"comparison,omitempty"`
	Source               string                        `json:"source,omitempty"`
	Path                 string                        `json:"path,omitempty"`
	ArchiveMember        string                        `json:"archive_member,omitempty"`
	View                 string                        `json:"view,omitempty"`
	Thread               string                        `json:"thread,omitempty"`
	PID                  FlexInt                       `json:"pid,omitempty"`
	TargetScope          string                        `json:"target_scope,omitempty"`
	TimeStart            TraceSecond                   `json:"time_start,omitempty"`
	TimeEnd              TraceSecond                   `json:"time_end,omitempty"`
	LineStart            FlexInt                       `json:"line_start,omitempty"`
	LineEnd              FlexInt                       `json:"line_end,omitempty"`
	EventTypes           TraceEventTypes               `json:"event_types,omitempty"`
	EventNames           []string                      `json:"event_names,omitempty"`
	TraceMarkActions     TraceMarkActions              `json:"trace_mark_actions,omitempty"`
	Pattern              string                        `json:"pattern,omitempty"`
	Patterns             []string                      `json:"patterns,omitempty"`
	EventFieldFilters    []tracequery.EventFieldFilter `json:"event_field_filters,omitempty"`
	SpanName             string                        `json:"span_name,omitempty"`
	BusinessSpanRef      string                        `json:"business_span_ref,omitempty"`
	InteractionDirection string                        `json:"interaction_direction,omitempty"`
	RecipeName           string                        `json:"recipe_name,omitempty"`
	MaxDepth             FlexInt                       `json:"max_depth,omitempty"`
	MaxBranches          FlexInt                       `json:"max_branches,omitempty"`
	MaxChainNodes        FlexInt                       `json:"max_chain_nodes,omitempty"`
	ViaThread            string                        `json:"via_thread,omitempty"`
	MinDurationMs        FlexFloat                     `json:"min_duration_ms,omitempty"`
	IncludeWindowStats   *FlexBool                     `json:"include_window_stats,omitempty"`
	Limit                FlexInt                       `json:"limit,omitempty"`
	PacketTargetIP       json.RawMessage               `json:"packet_target_ip,omitempty"`
	PacketDurationUnit   json.RawMessage               `json:"packet_duration_unit,omitempty"`
	BucketMs             FlexFloat                     `json:"bucket_ms,omitempty"`
	CoreTopology         string                        `json:"core_topology,omitempty"`
	TraceFlavor          string                        `json:"trace_flavor,omitempty"`
	Platform             string                        `json:"platform,omitempty"`
}

// traceQueryScopedIndexMaxBytes is the in-memory byte budget for a single,
// deliberate pid/thread-scoped heavy-view index. The effective event ceiling is
// budget / traceIndexEventSizeEstimateBytes. Kept DELIBERATELY conservative
// (512 MiB → ~262K events, barely above the shared 250K default ≈ 434 MB that is
// known-safe on constrained/large-trace customer machines): the Event struct is
// ~1.7 KiB, so a bigger budget can momentarily hold >1 GiB during append growth
// and OOM/crash trace_query — which then makes the model abandon trace_query and
// fall back to grep. Real headroom for genuinely too-dense windows comes from
// the (lazy) relation-scope pruning fallback in traceQueryBuildIndex, not from
// an ever-larger unpruned index. Unscoped / non-heavy calls keep the default
// cap. Tunable in tests.
var traceQueryScopedIndexMaxBytes int64 = 512 << 20

// traceIndexEventSizeEstimateBytes conservatively approximates the retained
// cost of one parsed tracequery.Event (the flat struct is ~1.7 KiB; the extra
// budget covers string backing arrays). Used only to translate the scoped byte
// budget into an event count, never as an exact allocator figure.
const traceIndexEventSizeEstimateBytes = 2048

var (
	traceQueryLargeRecipeDiscoveryMinBytes      int64 = 128 << 20
	traceQueryWindowedIndexMinBytes             int64 = 64 << 20
	traceQueryMicroWindowProbeSeconds                 = 0.050
	traceQueryPreferredCoverageWindowMinSeconds       = 0.080
	traceQueryPreferredCoverageWindowMaxSeconds       = 0.150
	traceQueryParentWindowStrategySeconds             = 1.000
	traceQueryObjectiveKVTokenRE                      = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_./:-]*=[^\s,，。；;"'）)]+`)
	traceQueryObjectiveFrameIDRE                      = regexp.MustCompile(`(?i)Choreographer#doFrame\D{0,32}([0-9]{3,})`)
	traceQueryObjectiveHexTokenRE                     = regexp.MustCompile(`(?i)\b0x[0-9a-f]{4,}\b`)
	traceQueryObjectiveQuotedTokenRE                  = regexp.MustCompile(`"([^"\n]{3,160})"|“([^”\n]{3,160})”|'([^'\n]{3,160})'|‘([^’\n]{3,160})’`)
	traceQueryObjectiveLabeledTokenRE                 = regexp.MustCompile(`(?i)(?:span(?:_name)?(?:\s*关键字)?|marker|label|keyword|关键字|标记|标签|span名|span名称)\s*(?:=|:|：|为|是|叫|名为)?\s*([A-Za-z0-9_#./:$@+\-]{3,160})`)
	traceQueryObjectivePreLabeledTokenRE              = regexp.MustCompile(`(?i)([A-Za-z0-9_#./:$@+\-]{3,160})\s*(?:这个|该|此)?\s*(?:span|marker|label|keyword|关键字|标记|标签)`)
	traceQueryTimestampRE                             = regexp.MustCompile(`\s([0-9]+(?:\.[0-9]+)?):\s+`)
	traceQueryRuntimeArtifactSelectionIDRE            = regexp.MustCompile(`(?i)^runtime_artifact:[0-9a-f]{16}$`)
)

func traceQueryMemoryForLog() (heapAlloc, heapSys uint64, gcCount uint32) {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc, stats.HeapSys, stats.NumGC
}

func (t *TraceQuery) Name() string { return "trace_query" }

const traceQueryRootCauseClosedMatrixContract = "Root-cause participation uses this authoritative closed typed effective-impact matrix: runnable uses the full typed runnable duration; running uses only the CAP/compute-supply deficit, and a missing or zero deficit is context_only; target-thread deterministic semantic work (VerifyClass, JIT compilation, shader compilation, texture upload, and explicit GC pauses) may enter the ordinary strict positional ranking from its typed self interval. " + skill.TraceWakeupDependencyCreditTeaching + " A non-target semantic span priced by that rule, and one intersecting a typed chain interval (priced by that exact intersection), are on-chain effective attribution under the same rule as every state family; whether the semantic completion mechanism is proven is disclosed on the row and never changes the priced value. " + skill.TraceRecordedWaitTeaching + " Semantic work must still be mentioned as a deterministic optimization point outside Top N — except that a shader row with span_subcategory=shader_cache_hit is cache-served lookup time, not compilation: mention it as shader cache-hit work with its own value, never as a compilation-cost optimization point and never as grounds to advise precompilation (span_subcategory=shader_cache_miss and plain shader rows keep the optimization-point mandate) — while off-chain semantic work is background-only; periodic sources use VS-1 effective impact; D-state and IO use a mutually exclusive typed sum; lock-contention blocking_span rows price by their converged blocked wall clock with the resolved holder as the correction lever; ordinary sleep, unknown state, generic trace spans, and aggregate CPU/IO/supply pressure are context_only. context_only zeroes the PRICED dimension only: those rows' raw occupancy lanes (running/cumulative/actual_*) remain genuine window time — root causes have TWO dimensions, the rule-priced " + tracefence.OptimizationPotentialEN + " board AND raw time occupancy that guides NEW fix directions (a thread's own over-long work, an over-long business span, a high-frequency span family): when an on-chain row's raw occupancy is significant but priced to zero, report its typed occupancy separately from the priced board (business_span_mention rows and the 未计价占用 auxiliary account are the dedicated carriers). Running or typed business/semantic work may guide an own-workload/business investigation; scheduler waiting states remain waiting occupancy: inspect their recorded waits and proven upstream dependencies, and do not infer own workload from sleep. unclassified occupancy has no default optimization lever or inferred mechanism. " + skill.TraceRootCauseRankOrderTeaching + " 'Primary root cause' (主根因) is a DEFINED term of art: the #1-elected seat, i.e. the largest single on-chain " + tracefence.OptimizationPotentialEN + " under its stated caliber — an election over credentials and effective attribution, never a mechanism-level verdict; mechanism claims (who blocked whom, which lock, which dependency) must come only from the wakeup-chain/blocking evidence, never from the crown word itself." + " " + tracefence.OptimizationMeaningEN

// traceQueryApplyRootCauseClosedMatrixContract removes retired, open-ended
// participation rules from both LLM-facing surfaces. Keep this mechanical:
// Description and Parameters are independently consumed by model adapters, so
// either one retaining the cumulative fallback or a shared-primary rule is a
// correctness regression rather than harmless documentation drift.
//
// EVOLUTION RECORD (值词库教学批 修补轮 件4, 对抗 P3-4 + K1, 2026-07-17): the
// two effective_impact_ms replacement TARGETS below used to claim "never
// falls back generically to cumulative_impact_ms" — over-claiming against
// the engine: rootCauseEffectiveImpactMsUncapped (tracequery/query.go, the
// terminal residual arm after every matrix arm and the zeroed context-type
// list) keeps a published effective and otherwise DOES fall back to
// rootCauseCumulativeImpactMs for residual row shapes outside every arm
// (K1-verified reachable, e.g. an unlisted type whose dominant state matches
// no caliber). Both faces now carry the SAME honest geometry sentence: matrix
// assignment, no generic default, residual-arm-only cumulative fallback.
// The old pre-contract wording ("for non-semantic rows ... defaults to
// cumulative_impact_ms") stays retired — it claimed the generic default for
// ALL non-semantic rows, which the matrix zeroing arms make false.
func traceQueryApplyRootCauseClosedMatrixContract(text string) string {
	replacements := [][2]string{
		{
			"When an on_chain runnable, running/compute-supply, low-frequency, affinity/cpuset, D-state, or IO dependency is tier=primary, report it as a co-primary cause instead of moving it to background, and compare same-chain primary rows by effective_impact_ms before score; ",
			"Compare authorized positive contenders by effective_impact_ms before score and assign one strict positional rank; ",
		},
		{
			"and are never the primary or co-primary root cause",
			"and are never a ranked root cause",
		},
		{
			"The target's own runnable/running/IO/D-state rows are decomposable self causes, not symptoms: they compete normally (scheduling-pressure / compute-supply / IO-blocking / D-state candidates), may carry primary or co-primary tiers, and may be reported as the root cause on the target's own thread.",
			"The target's own runnable/running/IO/D-state rows are decomposable state evidence, not wait-on-counterpart symptoms: runnable and mutually exclusive typed D-state/IO enter the strict positional ladder with their authorized effective impact, while running enters only through a positive CAP/compute-supply deficit and otherwise stays context_only.",
		},
		{
			"the target's own runnable/running/IO/D-state rows compete normally as decomposable self causes",
			"target-owned runnable and mutually exclusive typed D-state/IO use their authorized matrix values, while target-owned running requires a positive CAP/compute-supply deficit",
		},
		{
			"for non-semantic rows effective_impact_ms defaults to cumulative_impact_ms.",
			"effective_impact_ms is assigned by the closed typed matrix, never as a generic default; only a residual row outside every matrix arm and without a published effective falls back to cumulative_impact_ms.",
		},
		{
			"For frame/drop/jank windows with no single long sleep/runnable/D/IO/running segment, window_stats/root_cause_rank also report state_churn: frequent state switching with per-state cumulative impact, fragment count, max/p95 segment, and next-step guidance so the dominant cumulative state can still rank as the primary cause.",
			"For frame/drop/jank windows with no single long sleep/runnable/D/IO/running segment, window_stats/root_cause_rank also report state_churn with per-state cumulative impact, fragment count, max/p95 segment, and next-step guidance. Its dominant typed state maps through the same closed matrix: fragmented runnable and mutually exclusive typed D-state/IO may participate with their authorized exact duration, fragmented running participates only through a positive CAP/compute-supply deficit, and sleep/unknown remain context_only. When that mapped fragmented row is the same physical state account as a formal same-thread row, cross-type reconciliation absorbs it so the account occupies one rank-board seat while the churn diagnostics remain published.",
		},
		{
			"state_churn is an output section/candidate signal, not an independent view; use view=window_stats to inspect it directly or view=root_cause_rank/frame_root_cause_bundle to let it compete with other causes.",
			"state_churn is an output section/candidate signal, not an independent view; use view=window_stats to inspect it directly or view=root_cause_rank/frame_root_cause_bundle to map its dominant typed state through the closed matrix, subject to same-account one-seat reconciliation while the fragmentation diagnostics remain published.",
		},
		{
			"fragmented state_churn candidates when frequent short state switches cumulatively dominate,",
			"state_churn diagnostics plus their closed-matrix dominant-state mapping when frequent short state switches cumulatively dominate,",
		},
		{
			"and co-primary on-chain runnable/running/compute-supply/D-state/IO dependencies when they are part of the same causal chain; same-chain primary root_cause_rank rows are ordered by effective_impact_ms before score, and non-semantic rows default effective_impact_ms to cumulative_impact_ms;",
			"and strict positional root-cause ranks for authorized positive contenders; effective_impact_ms is assigned by the closed typed matrix, never as a generic default; only a residual row outside every matrix arm and without a published effective falls back to cumulative_impact_ms;",
		},
		{
			"state_churn and causal_impacts are output sections, not standalone views;",
			"state_churn and causal_impacts are typed output sections, not standalone views; state_churn keeps its diagnostics while its dominant state follows the closed matrix and same-account one-seat reconciliation;",
		},
	}
	for _, replacement := range replacements {
		text = strings.ReplaceAll(text, replacement[0], replacement[1])
	}
	return text
}

func (t *TraceQuery) Description() string {
	description := strings.Replace("Deterministically queries large runtime trace/log artifacts for scheduler timelines, scheduler latency stats, trace span/frame windows, frame timelines/flows, render pipelines, ranked root causes, wakeup chains, frame root-cause bundles, binder IPC graphs with explicit call_semantics (sync_request|oneway_request|reply|unknown), destination_hint_known/reply_known/flags_known/code_known, and receiver_source fields plus oneway/sync_like/blocking_candidate compatibility fields, critical blocking calls, interaction Top-N, same-window resource stats, recipes, structured event search, and line-backed evidence packs. frame_flow provides "+skill.TraceFrameFlowEvidenceTeaching+". Path inputs may be .ftrace/.trace/.systrace/.htrace/.atrace/.perftrace or .tracebundle.json; trace_query automatically promotes sibling .tracebundle.json and merges sibling .systrace+.perftrace pairs, so one path can carry joint trace+perf evidence. wakeup_chain/root_cause_rank/frame_root_cause_bundle publish structured wakeup_chain path records (one per expanded target segment; each path is a real waker chain that ends at the analyzed thread, and its branch/branches fields identify the segment), per-edge wakeup_chain_edge rows, causal_impact rows with depth/chain_branch identity, and chain_relevance fields (on_chain, adjacent, background); treat each path record as its own dependency chain - do not stitch different path records into one linear chain - and consume those ordered path/edge/relevance fields before paraphrasing dependency chains so upstream waker -> intermediate dependency -> target causality is not lost in prose and off-chain background load is not promoted to primary cause. wakeup_chain path/branch numbers are branch identity, not importance — never read a path or branch number as a root-cause ranking; ranked ordering lives only in root_cause_rank rows. A path record carrying side_chains=N is a branch whose N additional sleep segments were budget-expanded into sub-chains: the path shows the primary spine, each sub-chain edge publishes as its own wakeup_chain_edge row with segment_ordinal>=2 and a path note of its own leaf-to-target walk, and segment_ordinal is segment identity within one node, never a ranking. root_cause_rank rows carry projected_impact_ms for the impact projected into the selected target/wakeup-chain window, actual_impact_ms/actual_total_ms/actual_window for the underlying scheduler-state inventory that may extend outside that projection; actual_window is its all-state envelope, not the dominant state's continuous interval, plus cumulative_impact_ms, effective_impact_ms, dominant_state, and running/runnable/sleep/d_state/io_wait totals (projected_total_ms is a wakeup_chain causal_impact/aggregated_impact row field, not a rank-row JSON key; a rank observation note spelling projected_total_ms only echoes cumulative_impact_ms — one value under two names, never a second measurement); semantic span-work candidates add span_name/span_kind/span_category/span_subcategory/semantic_class/effective_impact_ms for system-classified runtime work such as JIT compilation, class verification, shader compilation, and runtime compilation: rows with chain_relevance=on_chain carry tier=deterministic_optimization and compete for the root cause on equal footing with other ranked rows: when such a row ranks highest, report it as the root cause named by its semantic class (for a merged row, the class word with its span count, never one member's span name), and ranked top or not, always also report it as a deterministic optimization point; rows without on-chain overlap stay background candidates and carry background_rank (their position among the non-on-chain rows), while generic trace_span rows remain supporting context. Same-thread rows of one cause family may arrive merged as a single ranked contender whose value is the family's combined magnitude: member_count carries the merged instance count, member_roster the per-member identities and values (inode/dev/span names), member_max_ms/member_min_ms the member range, member_fold_caliber the combining ruler (sum_disjoint, interval_union, max_overlap_fallback, count_sum), and member_sum_ms the raw member sum when the published value is a deduplicated lower bound; inode-keyed IO rows also expose typed inode/dev fields — report the merged row once with its combined value and name the member keys instead of re-listing members as separate causes. Use projected_* for current-window real-time projection, actual_* only to explain cross-window duration, and effective_impact_ms as the row's ranking-attribution value taken under its stated caliber — a runnable dependency share may count in full, a running/compute-supply share may count as the discounted supply deficit, and a priority-inversion row may publish a multi-component composite (runnable in full plus discounted running) — never as a separate elapsed-time measurement. When an on_chain runnable, running/compute-supply, low-frequency, affinity/cpuset, D-state, or IO dependency is tier=primary, report it as a co-primary cause instead of moving it to background, and compare same-chain primary rows by effective_impact_ms before score; on-chain semantic span-work rows join that comparison on equal footing — a tier=deterministic_optimization row that ranks highest may be reported as the primary root cause, and every on-chain one stays a deterministic optimization point to mention with its projected share of the window; for non-semantic rows effective_impact_ms defaults to cumulative_impact_ms. Rank rows whose subject thread is the analysis target itself AND whose type is a wait-on-counterpart symptom (sleep_wait/fragmented_sleep_wait/missing_wakeup, binder_wait, blocking_span) carry tier=target_self_state: that wait/lock-hold/sleep is the symptom under analysis, so such rows carry rank=0 (no rank-board seat — rank ordinals are contiguous over the competing rows; trace_gap rows carry rank=0 the same way) and are never the primary or co-primary root cause — report them as the target's own state and take the root cause from the other ranked rows. Rows with type=trace_gap carry tier=data_gap: a data blind spot, never a cause — their trace_gap_kind field says whether the thread timeline had no intervals at all in the window (no_sched_data) or intervals that all sit below the min-duration floor (no_eligible_wait); do not report a blind spot as a ranked cause. The target's own runnable/running/IO/D-state rows are decomposable self causes, not symptoms: they compete normally (scheduling-pressure / compute-supply / IO-blocking / D-state candidates), may carry primary or co-primary tiers, and may be reported as the root cause on the target's own thread. wakeup_chain also reports aggregated_impact rows when repeated fragmented branches share a common dependency path; these rows and the corresponding root_cause_rank candidates carry bounded occurrence_windows, so enumerate the representative repeated windows and compare the aggregate against single long intervals. Treat critical_blocking_calls as direct blocking surfaces. For an attached IPC edge, consume call_semantics and its destination/reply/flags/code known-state plus receiver_source before the oneway/sync_like/blocking_candidate compatibility fields; only sync_request with blocking_candidate=true is a blocking request. A standalone critical_blocking binder row has already passed that engine gate and exposes the compatibility fields plus peer/caveat; preserve peer, peer_state, chain_relevance, overlap, nearest_chain_thread, and then continue into peer thread state, wakeup_chain, root_cause_rank, and resource rows before naming the cause; if peer/on-chain evidence is missing, keep the wait as a bounded symptom/candidate with caveat. A critical_blocking row carrying absorbed_by_rank_family=true duplicates a same-thread merged rank family row of the same events (absorbed_into names that family, matching the rank row's rank_family_key): count it inside that family's combined value and cite the family row — never list absorbed rows as additional separate causes beside the family row. window_stats/event_search can filter or summarize scheduler, sched_stat accounting, binder transaction/received/lock/alloc/reply rows, CPU idle/frequency/frequency-limit, CPU affinity/cpuset/migration constraint evidence, block IO, IRQ/softirq/IPI, storage, filesystem, power, Ability/XPower/HiSystemEvent resource observations, workqueue, DMA fence, memory-like events, SmartPerf-style eBPF BIO/FileSystem/PageFault resource rows, and perf_sample CPU sampling rows when converted to text key/value fields. For perf samples, consume window_stats.perf_samples top_symbols/top_dso/top_callchains/top_threads and perf_quality/quality summaries as supporting code-execution evidence for running threads, runnable competitors, wakeup-chain dependencies, binder peers, or semantic span-work candidates; if a SQL-primary row has comm_source=trace_thread plus perf_thread_comm, thread_comm/pid/tid are the canonical trace-aligned identity and perf_thread_comm is raw converter provenance, not a separate thread. root_cause_rank candidates may carry interval/thread-filtered perf_context plus role-aware perf_contexts rows such as candidate_thread, target_running, on_chain_dependency, same_cpu_competitor, cpu_pressure_top_running, and compute_supply_cpu, and frame_root_cause_bundle may carry target_running_perf, on_chain_perf, binder_peer_perf, and same_cpu_competitor_perf role contexts. perf_quality reports source mix, sample_kind, weight_unit, symbolization_status, cpu_known/cpu_unknown, sample_cpu_scope, clock, clock_confidence, callchain_status, and caveats; sample_cpu_scope=unknown or cpu_unknown means the official/sample source did not expose sample CPU id and must not be attributed to any concrete CPU/core or used as absence proof, sample_kind=off_cpu must not be narrated as running CPU execution, unsymbolized/ip_only means raw fallback or IP/DSO-only evidence, assumed/unknown clock_confidence means trace/perf overlap is supporting evidence unless calibrated, and perf period/sample_weight values are event/sample weights rather than elapsed duration or expected sample density unless explicit sampling configuration plus calibrated CPU frequency are available. For perf evidence-quality questions, answer from sample_cpu_scope/sample_kind/weight_unit first; adjacent sched_switch CPU fields describe scheduler event rows, not the perf sample's CPU location, and should stay out of the perf hotspot conclusion unless the user explicitly asks for scheduler CPU placement. For running/compute-supply/semantic span-work causes, report perf_contexts as the code-execution support for where CPU time was spent, while scheduler overlap, chain relevance, CPU/core/frequency/affinity, D-state/IO, and supply pressure remain the causal basis. Do not treat samples alone as proof of a scheduling root cause. For runnable root causes, window_stats/root_cause_rank report runnable_context, thread_cpu_load, cpu_constraints, and secondary process_cpu_load: consume the concrete thread load, same-CPU competitors, CPU/core class, other-core idle, Harmony/Donghu sched_switch next_info affinity/ices_boost fields, cpuset/allowed CPU evidence, and only then the process rollup. These are output sections/candidate signals, not separate views; use view=window_stats to inspect them directly, view=root_cause_rank to let them enrich and compete with scheduler candidates, or view=frame_root_cause_bundle for frame/jank windows that need wakeup_chain + rank + blocking + IO/IRQ/IPI/workqueue/sched_stat/supply/trace-mark evidence and role-specific perf contexts in one handoff-safe result. window_stats/root_cause_rank/frame_root_cause_bundle also report inode-level IO outputs: file_io_by_inode for Android FS/F2FS/EXT4-style file read/write/sync/direct-IO rows, page_cache_by_inode for mm_filemap add/delete churn, storage_latency_by_layer for block/MMC/SCSI/F2FS/Android-FS start-done latency pairs, block_io_by_inode for inode-local activity and storage latency with producer-supplied inode/entry identity (never joined by same-thread temporal proximity; missing cross-layer identity leaves separate context, not causal proof), io_burst_episodes for D-state/iowait/storage bursts, and io_pressure_summary to relate inode IO, page-cache churn, block/storage latency, sched_blocked_reason iowait, and D-state totals. For which-inodes-have-the-most-IO ranking or enumeration questions, read the window_stats top_io_inodes section first: it folds the whole selected window per (dev,inode) across all threads and operations before any per-section row truncation, orders groups by total event count (then bytes, then largest single-event latency), decomposes reads/writes/completions and page-cache adds/deletes, reports max_latency as the largest single event plus top_threads per-thread latency totals (latency is never summed across threads), and its trailing total-groups line discloses how many (dev,inode) groups exist beyond the listed rows. For IO completion questions, preserve file_io completions/ret/example and each storage_latency example together with bytes/len/offset and max_latency, so a single 4KB completion latency is not hidden by aggregate bytes or total latency. These are output sections/candidate signals, not separate views; use view=window_stats to inspect them directly or view=root_cause_rank/frame_root_cause_bundle to let them compete with scheduler and blocking causes. When a wakeup chain exists, treat window_stats IO/D-state/CPU-pressure rows as background context unless the corresponding root_cause_rank candidate says chain_relevance=on_chain/causality=on_wakeup_chain; aggregate rows such as cpu_pressure/io_pressure/supply_pressure remain supporting context and must not be promoted into the direct root-cause chain merely because their representative thread overlaps the chain; generic trace_span rows also stay supporting unless root_cause_rank emits a dedicated semantic span-work type. Off-chain pressure can explain system load but must not become the direct root-cause chain. window_stats/frame_root_cause_bundle also report irq_activity, softirq_activity, ipi_activity, workqueue_activity, dma_fence_activity, sched_stat_accounting, supply_pressure_summary, trace_mark_categories, and async_file_work as supporting signals; use them to explain supply-side pressure and background interference without treating them as proof unless they overlap the target window or wakeup chain. sched_stat_accounting is kernel accounting corroboration and should not replace sched_switch interval timing when both exist; ipi_activity is interrupt/reschedule pressure context, with ipi_raise counted as an instant target_mask signal unless entry/exit pairs provide active_ms. For frame/drop/jank windows with no single long sleep/runnable/D/IO/running segment, window_stats/root_cause_rank also report state_churn: frequent state switching with per-state cumulative impact, fragment count, max/p95 segment, and next-step guidance so the dominant cumulative state can still rank as the primary cause. state_churn is an output section/candidate signal, not an independent view; use view=window_stats to inspect it directly or view=root_cause_rank/frame_root_cause_bundle to let it compete with other causes. For frame/span, runnable-context, inode discovery, or perf hotspot discovery, use view=event_search with pattern as a case-insensitive literal substring, not a regex; it is best for frame ids, jank ids, span labels, trace marker labels, thread labels, next_info tokens, cpuset labels, inode tokens such as 0x478e5, entry_name values, sched_stat thread/kind fields, IPI reason/target_mask fields, perf symbols/DSOs/callchains/source/sample_kind/symbolization_status/callchain_status/clock_confidence/cpu_known, or one exact timestamp/event token before broad grep. Trace markers include B/E/C/S/F rows: event_search rows expose span_action, span_pid, span_name, and span_value; span_window/window_stats trace_spans expose kind=sync|async plus category/subcategory/semantic_class. Synchronous B/E spans end with unnamed E|<pid> or bare E on the same ftrace thread stack, async S/F spans pair by marker pid + name + cookie, and searching E|<pid>|<span_name> is not a valid end-marker test. Treat entry_name as a trace file-name label, not an absolute path; do not prefix it with /, /data/, or any directory unless that full path appears in the trace or an external mapping. If multiple span windows or zero rows come back, narrow with the returned line/time windows, a shorter literal pattern, event_types=[\"trace_mark\"], event_types=[\"perf_sample\"] for CPU sample rows, event_types=[\"cpu_constraint\"] for affinity/cpuset/next_info rows, event_types=[\"sched_stat\"] for scheduler accounting rows, event_types=[\"ipi\"] for IPI rows, event_types=[\"file_io\"] or event_types=[\"page_cache\"] for inode rows, pid/thread, or span_window before running recipe/root-cause views. Once a result reports selected_window, index_windowed, or a concrete line window, keep that same time_start/time_end or line_start/line_end on every follow-up heavy scheduler/resource/root-cause view; thread/pid alone is not enough for large traces. For big/middle/small core analysis, pass core_topology like \"small=0-3,middle=4-7,big=8-11\"; if omitted the tool only infers classes from observed CPU frequencies and reports that caveat. For very large traces, an unbounded jank recipe without time_start/time_end, line_start/line_end, span_name, pid, or thread first does light marker discovery; when timestamped top jank/frame markers are found it automatically runs bounded recipe analysis for the top candidate windows, and otherwise returns marker discovery plus next-call hints instead of expanding expensive full-trace root-cause/resource views. Trace timestamps are seconds end-to-end: 928.081774 means 928 seconds + 0.081774 seconds; with six fractional digits, the fractional part is microsecond-precision (81774 us), not a separate millisecond field. Compound timestamps such as \"1s 501ms 565μs 915ns\" are accepted and normalized to seconds. Only derived durations are rendered in ms. Trace flavor is auto-detected as harmony_hitrace, android_atrace, or generic_ftrace; set trace_flavor/platform in the typed tool call when task context requires a platform override. Raw user wording is not re-parsed by this tool for platform selection. Auto detection may report platform_candidate=mixed_harmony_base when Harmony-base trace signals coexist with Android-framework process surfaces; this uses Donghu/Harmony scheduler priority semantics, not Android priority semantics. Donghu uses Harmony/OpenHarmony trace scheduler semantics with process-isolated Android-framework and Harmony-framework surfaces; priority and timestamp semantics still follow Harmony. For HarmonyOS/hitrace user-space priority, larger numeric priority means higher priority: 1-40=CFS, 41-159=RT, >159=system_or_kernel/raw. Only ohos_rt enters high-priority pressure; raw system/kernel running and displacement overlap are reported in separate typed buckets and never compared numerically for priority inversion. Android/generic ftrace keeps raw scheduler priority and does not apply Harmony ranges. Thread selectors accept pid plus common ftrace/hitrace labels such as com.tencent.mm-36379, com.tencent.mm 36379, com.tencent.mm [36379], [GT]ColdPool#5-36624, binder:486_1-10803, or pid=36379; pass pid directly when known. Use this before ad-hoc grep/awk for ftrace/systrace/hitrace time-window causality questions; a zero-event result in a bounded window is a window/filter diagnostic, not evidence that .ftrace is unsupported. Keep grep/read_file as fallback for truly unsupported formats.", "so one path can carry joint trace+perf evidence. ", "so one path can carry joint trace+perf evidence. A .ftrace/.trace/.systrace path by itself is sufficient for core event queries, including SQL-primary perf_sample rows embedded in systrace; tracebundle is recommended context, not required input. When present, tracebundle result caveats may include tracebundle_trace_provider, tracebundle_trace_db_coverage, tracebundle_trace_coverage, and tracebundle_trace_tool_gate; use them to qualify conversion engine, SQL table coverage, trace_query cross-validation completeness, clock/perf provenance, and commercial guardrail state, not as direct runtime root causes. In tracebundle_trace_db_coverage, role=resolver_index means the DB table was consumed for joins/indexes and rows_emitted=0 is expected; role=systrace_text_output, role=perftrace_text_output, and role=query_ready_export identify text rows produced for trace_query. ", 1)
	description = strings.Replace(description,
		"semantic span-work candidates add span_name/span_kind/span_category/span_subcategory/semantic_class/effective_impact_ms for system-classified runtime work such as JIT compilation, class verification, shader compilation, and runtime compilation: rows with chain_relevance=on_chain carry tier=deterministic_optimization and compete for the root cause on equal footing with other ranked rows: when such a row ranks highest, report it as the root cause named by its semantic class (for a merged row, the class word with its span count, never one member's span name), and ranked top or not, always also report it as a deterministic optimization point; rows without on-chain overlap stay background candidates and carry background_rank (their position among the non-on-chain rows), while generic trace_span rows remain supporting context.",
		"semantic span-work candidates add span_name/span_kind/span_category/span_subcategory/semantic_class/effective_impact_ms for system-classified runtime work such as JIT compilation, class verification, shader compilation, runtime compilation, texture upload, and explicit GC pauses: target-thread deterministic semantic work may enter the ordinary strict positional ranking from its typed self interval. A non-target semantic span seated by its host's wakeup of the analysed thread (host_wakeup_edge_pre_span) is priced by the wakeup-dependency rule of the root-cause matrix, and a span intersecting a typed chain interval (semantic_chain_interval_relation) prices that exact intersection, as on-chain effective attribution under the same rule as every state family; whether the semantic completion mechanism is proven is disclosed on the row and never changes the priced value. Every semantic row other than a recorded wait remains a deterministic optimization point to mention; only rows without on-chain overlap stay background candidates and carry background_rank (their position among the non-on-chain rows), while generic trace_span rows remain supporting context.",
		1)

	// SHADERCACHE-1 (customer ruling 2026-07-26): the shader cache-outcome
	// split and its per-kind on-chain mention obligation — cache_miss is the
	// actionable compilation cost, cache_hit is cache-served time, and the
	// two families are never one summed claim.
	description = strings.Replace(description,
		"while generic trace_span rows remain supporting context.",
		"while generic trace_span rows remain supporting context. Shader compilation rows additionally split by PROVEN cache outcome on the span_subcategory lane (the proof is the span's own name or a child span nested inside it): span_subcategory=shader_cache_miss is REAL compilation work and the actionable deterministic optimization point - report it as shader compilation (cache_miss) and direct the optimization at shader precompilation/cache warm-up; span_subcategory=shader_cache_hit is cache-served lookup time - report it as shader cache-hit work, never as compilation cost, and never advise precompilation from hit rows; plain shader subcategory makes no cache claim either way. The two outcomes arrive as SEPARATE ranked families with their own values: when both appear on-chain, mention each family separately with its own total and never sum cache_hit and cache_miss into one shader claim.",
		1)
	description = strings.Replace(description, "rows without on-chain overlap stay background candidates and carry background_rank", "only rows without on-chain overlap stay background candidates and carry background_rank", 1)
	description = strings.Replace(description,
		"on-chain semantic span-work rows join that comparison on equal footing — a tier=deterministic_optimization row that ranks highest may be reported as the primary root cause, and every on-chain one stays a deterministic optimization point to mention with its projected share of the window;",
		"positive-effective target-thread semantic span-work rows join that comparison through their primary/secondary/tertiary tier; semantic_chain_interval_relation and host_wakeup_edge_pre_span rows join that comparison by their priced share (mechanism-unproven is a disclosure, not a pricing verdict), while every semantic row other than a recorded wait stays a deterministic optimization point to mention with its exact raw share of the window;",
		1)
	description = strings.Replace(description, "trace_query automatically promotes sibling .tracebundle.json and merges sibling .systrace+.perftrace pairs", "trace_query promotes a validated sibling .tracebundle.json and builds a provenance-aware composite only from its admitted members (an unbound sibling .perftrace is not automatically merged): every event and derived evidence range resolves to a physical source artifact, local line, and time domain; only identical time domains or an explicit calibrated finite affine clock map enter the shared causal timeline, while incompatible artifacts are isolated with a typed caveat and remain directly queryable by their .perftrace path", 1)
	description = strings.Replace(description, "state_churn is an output section/candidate signal, not an independent view; use view=window_stats to inspect it directly or view=root_cause_rank/frame_root_cause_bundle to let it compete with other causes.", "state_churn is an output section/candidate signal, not an independent view; use view=window_stats to inspect it directly or view=root_cause_rank/frame_root_cause_bundle to let it compete with other causes. The state_drilldown rows are the state-first handoff: top_sleep is a ranked Top-N cumulative sleep surface, long top_sleep rows require wakeup_chain/root_cause_rank recursive drilldown, fragmented sleep churn stays visible but non-recursive with thread_timeline/interaction_stats/window_stats follow-up, and fragmented runnable or D/IO waits remain recursive root-cause candidates. Preserve state_drilldown source, recommended_views, chain_required, and recursive flags instead of guessing from prose. Each state_drilldown row also carries window_proportion (fraction 0..1 of the selected window that state consumed) and a significant flag: the drill_rank=1 state is always significant, and states further down the drill_rank ordering are significant only when they clear the proportion floor; rows with significant=false are kept for coverage completeness but are too small to be worth their own per-layer root-cause drilldown, so prioritize significant=true states for per-layer root-cause analysis.", 1)
	description = strings.Replace(description, "Once a result reports selected_window, index_windowed, or a concrete line window, keep that same time_start/time_end or line_start/line_end on every follow-up heavy scheduler/resource/root-cause view; thread/pid alone is not enough for large traces.", "Once a result reports selected_window, index_windowed, or a concrete line window, keep that same time_start/time_end or line_start/line_end on every follow-up heavy scheduler/resource/root-cause view; thread/pid alone is not enough for large traces. If a call supplies both a frame/span selector and explicit time_start/time_end, frame_root_cause_bundle preserves the explicit query window and unions it with the frame-derived previous-frame-end..current-frame-end window instead of shrinking to an interior vsync/frame marker; span_window/span_name does the same for a uniquely-matched named span, unioning the explicit window with the matched span's own start/end instead of narrowing to whichever is smaller. For jank/stall root-cause analysis over a broader typed period, prefer frame/span-derived windows or coverage windows around 80-150ms for recipe/root_cause_rank/frame_root_cause_bundle before shrinking further; sub-50ms windows are micro-probes and must not be treated as representative unless the selected frame/span itself is that short. If the task's typed target is a process id, thread id, or thread label, set pid/thread explicitly in the tool call and keep that typed filter on follow-up trace_query calls unless deliberately inspecting a named peer; if omitted and the structured request model exposes one unambiguous typed target after canonical identity comparison, trace_query inherits only that typed pid/thread (same-kind numeric IDs remain one target when a display name is omitted; different IDs or process/thread identities remain ambiguous) and reports trace_query_target_inherited, except cursor-only marker discovery (span_window with nonempty span_name or event_search with only normalized trace_mark types) when neither request-model copy has an active non-cursor target; explicit selectors, user/unknown-source focus, process scope and system supplementation retain their scopes, and trace_query does not infer omitted pid/thread values from raw request prose, analyzer entity strings, objective text, or prior summaries. For long transaction/lifecycle windows, preserve the full typed time window as parent coverage; use event_search/span_window/frame_window to discover phase boundaries, then drill into the heaviest phase windows. If a result reports mode=index_event_limit or selected window too dense, do not retry the same parameters; for local jank/stall root-cause views split toward 80-150ms coverage windows first, add line_start/line_end, or use event_search/span_window/event_types to narrow before rerunning the heavy view; shrink below 50ms only as a local micro-probe with a caveat.", 1)
	description = strings.Replace(description, "Trace markers include B/E/C/S/F rows: event_search rows expose span_action, span_pid, span_name, and span_value; span_window/window_stats trace_spans expose kind=sync|async plus category/subcategory/semantic_class.", "Trace markers include B/E/C/S/F/G/H/N/I rows: event_search preserves their exact raw payload plus span_action/span_pid/span_track/span_name/span_value. G/H ASYNC_FOR_TRACK pairs use payload pid + track_name + cookie and physical source/generation, publish typed track_name as trace_track_spans, and never inherit emitter-thread ownership or enter semantic/root-cause ranking. N/I publish only as zero-duration trace_instants. span_window/window_stats trace_spans remain the separate B/E/S/F kind=sync|async lane with category/subcategory/semantic_class.", 1)
	description += " " + traceQueryFrameCrossThreadScopeContract
	description += " wakeup_chain_edge/event_search wakee_prio_source is field-level authority provenance: inferred_next_sched_slice, unknown, or untrusted preserves the exact wakeup dependency but never contributes a priority class, relation, or inversion candidate. Current SQL conversion always emits this marker for non-exact wakeup priority; converted systrace artifacts created before this contract must be reconverted before their unmarked wakeup priority is used as hard inversion evidence, while unmarked native trace wakeup priority retains its producer-exact semantics."
	description += " A " + tracequery.RawPerfCaptureCompletenessCaveatToken + " advisory is global capture-quality metadata, not a sample: preserve exact:0, not_reported, and unknown(reason), keep positively observed samples, and qualify absence claims. Its census_scope=observed_perf_record_stream and device_capture_completeness=not_claimed mean exact:0 describes only records observed in that perf stream and never proves device-side capture completeness. When capture_state=inventory_only/query_ready=false, never use that inventory for CPU aggregation, clock alignment, thread attribution, or root-cause ranking."
	description += " perf_samples.cohorts and perf_timeline buckets[].cohorts are the only weighted ranking authority when more than one event identity or weight_unit is present: compare hotspots only inside the same cohort, never add or rank cycles, instructions, nanoseconds, event_count, or unweighted sample inventory against each other. weight_status=aggregate_overflow withdraws that cohort's weighted total, percent, and Top-N while retaining its sample-count inventory and healthy sibling cohorts. Legacy total_period/top_* and bucket period/top_* are compatibility mirrors only for exactly one weight_status=exact cohort."
	description = traceQueryApplyRootCauseClosedMatrixContract(description)
	description += " " + traceQueryRootCauseClosedMatrixContract
	description += " " + traceQueryInputPreparationTeaching
	description += " " + skill.TraceIORequestLatencyDistributionTeaching
	description += " " + types.TraceStateDrilldownWindowGuidance
	description += " " + skill.TraceIOInFlightTeaching
	description += " " + skill.TraceSchedulerConcurrencyTeaching
	description += " " + skill.TraceIntervalDepthDurationTeaching
	description += " " + skill.TraceBusinessTreeTeaching
	description += " " + skill.TraceIOActivityTeaching
	description += " " + traceQueryEventNameTeaching
	return description + " " + traceQueryRequestWindowTeaching
}

func (t *TraceQuery) Parameters() json.RawMessage {
	schema := `{
  "type": "object",
  "properties": {
	    "business_span_ref": {"type":"string","description":"Optional exact synchronous business-instance reference returned with a complete native paired span by a successful query in this run. Select the instance that answers the task; never pick the first/longest merely because it was listed. It binds the original physical capture generation, scheduler TID and complete paired time interval together for follow-up scheduler, IO or causal views. ` + traceQueryBusinessRefAssertionTeaching + ` ` + traceQueryBusinessRefCompletionTeaching + ` Explicit requested time windows remain authoritative: if the full instance is outside them, use ordinary explicit parameters for the requested clipped window instead. Async/track rows without an executing-thread proof, composite captures and stale/replayed references do not offer this shortcut; their existing explicit queries remain supported."},
	    "event_field_filters": __EVENT_FIELD_FILTER_SCHEMA__,
	    "source": {"type":"string","enum":["path","attached_trace"],"x-codrax-enum-style-alias":true,"description":"Use attached_trace for the current --htrace/--atrace blob; use path for an explicit workspace/repo file."},
	    "archive_member": {"type":"string","description":"` + traceQueryArchiveMemberTeaching + `"},
	    "path": {"type":"string","description":"Repo/workspace-relative or absolute trace/log path when source=path. Use the typed artifact item's source value, not its runtime_artifact:<id>. For compatibility, a copied logical id is auto-resolved only when it names a current typed trace item that maps to exactly one physical artifact; the result reports the repair and canonical next-call form. Accepts ftrace-compatible text such as .ftrace/.trace/.systrace/.htrace/.atrace, text .perftrace, and .tracebundle.json. ` + traceQueryInputPreparationTeaching + ` A converted .systrace or raw .ftrace text is sufficient for core event queries and may already contain SQL-primary perf_sample rows; .tracebundle.json adds provider/coverage/clock/caveat provenance. A validated .tracebundle.json (explicit or promoted sibling) supplies the admitted members for a provenance-aware composite index; an unbound sibling .perftrace is not automatically merged. Same-domain artifacts merge directly; different domains merge only through an explicit calibrated finite affine map, otherwise the incompatible artifact is isolated and disclosed. Pass the .perftrace path explicitly to query an isolated perf clock on its own."},
	    "trace_flavor": {"type":"string","enum":["auto","harmony_hitrace","android_atrace","generic_ftrace"],"x-codrax-enum-style-alias":true,"description":"Optional producer/platform flavor. Defaults to auto detection. Use harmony_hitrace for HarmonyOS HiTrace priority semantics: 1-40=CFS, 41-159=RT, >159=system_or_kernel/raw; only ohos_rt enters high-priority pressure and raw system/kernel tokens remain a separate typed bucket. Use android_atrace for Android/Linux atrace raw scheduler priorities, and generic_ftrace when uncertain."},
	    "platform": {"type":"string","enum":["auto","donghu","harmony","harmony_hitrace","android","android_atrace","generic","generic_ftrace"],"x-codrax-enum-style-alias":true,"description":"Optional typed platform hint. Use donghu when the typed task/tool call selects Donghu: scheduler/time/priority semantics follow Harmony/OpenHarmony, while Android-framework and Harmony-framework processes may coexist at process boundaries. harmony/harmony_hitrace selects Harmony semantics; android/android_atrace selects Android raw scheduler priority semantics."},
		    "view": {"type":"string","enum":__TRACE_VIEW_NAMES__,"x-codrax-enum-style-alias":true,"x-codrax-enum-aliases":{"state_churn":"window_stats","cpu_samples":"perf_stats","cpu_sample_stats":"perf_stats","sample_timeline":"perf_timeline","perf_sample_timeline":"perf_timeline","perf_bundle":"trace_perf_bundle","trace_perf":"trace_perf_bundle","trace_plus_perf":"trace_perf_bundle","causal_impact":"wakeup_chain","frame_bundle":"frame_root_cause_bundle","frame_rootcause_bundle":"frame_root_cause_bundle","frame_root_cause":"frame_root_cause_bundle"},"description":"The deterministic trace view to compute. Use window_sweep for a second-scale or longer dense window before heavy views: it is a streaming per-bucket coverage scan (default bucket_ms=100, clamped 50..500) that is NOT subject to the index event budget, counts sched_switch/sched_wakeup/D-state-entry/irq-entry/trace_mark rows per bucket plus target-pid sched_switch participation when pid is set, and returns advisory top-K dense sub-windows with suggested follow-up views plus a compact coverage table (folded to at most 40 rows), so drill-down windows are picked from measured density instead of blind bisection. Use span_window to turn a unique trace span into a time window: synchronous B/E spans close with unnamed E|<pid> or bare E on the same ftrace thread stack, and async S/F spans close by marker pid + name + cookie. Do not search for E|<pid>|<span_name> as an end marker. Use frame_window/render_pipeline for Choreographer/RenderFrame/VSYNC/draw/present spans; frame_timeline for Expected/Actual/Jank/GPU/RS/UI phase summaries; frame_flow for ` + skill.TraceFrameFlowEvidenceTeaching + `. ` + traceQueryFrameCrossThreadScopeContract + `; perf_stats for same-window CPU sample top_symbols/top_dso/top_callchains/top_threads, perf_timeline for bucketed sample weight over time, and trace_perf_bundle for a handoff-safe bundle that combines window/root-cause/wakeup evidence with perf sample context; scheduler_latency_stats for runnable wait p95/p99/max and CPU competition; wakeup_chain for wakeup edges and causal_impacts per chain node plus aggregated_impacts with bounded occurrence_windows when repeated fragmented branches share a common dependency path; critical_blocking_calls for futex/lock/sync/binder/IO/D-state candidates, with peer_state breakdown when the peer thread timeline is visible; root_cause_rank for primary/secondary/tertiary cause candidates (rows whose subject is the analysis target itself with a wait-on-counterpart type (sleep/binder wait/lock hold) instead carry tier=target_self_state — the target's own symptom, never the root cause; the target's own runnable/running/IO/D-state rows compete normally as decomposable self causes), including projected_impact_ms for selected-window projection, actual_impact_ms/actual_total_ms/actual_window for full scheduler-state duration, cumulative_impact_ms (a rank note may echo it as projected_total_ms — one value, two spellings), effective_impact_ms, dominant_state/running/runnable/sleep/d_state/io_wait totals, occurrence_windows for aggregate common dependency paths, candidate-level perf_context plus role-aware perf_contexts such as candidate_thread, target_running, on_chain_dependency, same_cpu_competitor, cpu_pressure_top_running, and compute_supply_cpu, fragmented state_churn candidates when frequent short state switches cumulatively dominate, wakeup_chain causal_impacts and aggregated_impacts when repeated fragmented branches share a common dependency path, semantic span-work candidates for JIT/class verification/shader/runtime compilation hidden cost (tier=deterministic_optimization when on-chain, background_rank position when not), and co-primary on-chain runnable/running/compute-supply/D-state/IO dependencies when they are part of the same causal chain; same-chain primary root_cause_rank rows are ordered by effective_impact_ms before score, and non-semantic rows default effective_impact_ms to cumulative_impact_ms; frame_root_cause_bundle returns wakeup_chain + frame_timeline + root_cause_rank + critical_blocking_calls plus IO/IRQ/workqueue/supply/trace-mark bundle fields and role-specific perf contexts target_running_perf/on_chain_perf/binder_peer_perf/same_cpu_competitor_perf for frame/jank handoff; state_churn and causal_impacts are output sections, not standalone views; view=state_churn is accepted and treated as view=window_stats, view=causal_impact is accepted as wakeup_chain, view=perf_bundle/trace_perf/trace_plus_perf is accepted as trace_perf_bundle, and view=frame_bundle/frame_rootcause_bundle is accepted as frame_root_cause_bundle; interaction_stats for target-thread wakeup/binder interaction Top-N; recipe for standard evidence packs; and ipc_graph for binder transaction send/receive causality with explicit call_semantics, destination/reply/flags/code known-state, receiver_source, and compatibility oneway/sync_like/blocking_candidate fields."},
	    "thread": {"type":"string","description":"Thread name, substring, or ftrace/hitrace task label to resolve when pid is unknown. Accepts forms like \"com.tencent.mm-36379\", \"com.tencent.mm 36379\", \"com.tencent.mm [36379]\", \"[GT]ColdPool#5-36624\", \"binder:486_1-10803\", or \"pid=36379\"; pid is preferred when known."},
    "pid": {"type":"integer","description":"Exact thread TID by default. With target_scope=process on span/frame discovery, this is instead the explicit process id and only exact TGID/trace-mark SpanPID membership is admitted. Do not combine pid/thread with event_search CPU-global state families (cpu_frequency, cpu_frequency_limits, cpu_idle, clock_set_rate): those rows are owned by CPUs, while the row-header task is only the incidental emitter. Remove the selector and keep the time/line window for those searches."},
    "target_scope": {"type":"string","enum":["thread","process"],"description":"Target identity scope for span/frame discovery. Default thread keeps pid as one exact scheduler TID. Process is explicit opt-in: pid is a process id, and only spans with an exact emitter TGID or trace-mark SpanPID match are admitted; unknown membership is never guessed. Once one frame member thread is proven, scheduler/wakeup/rank analysis returns to exact-thread scope."},
    "time_start": {"oneOf":[{"type":"number"},{"type":"string"}],"description":"Trace timestamp window start in seconds. Prefer a JSON number. Also accepts strings such as \"928.081774s\", \"928.081774 秒\", or compound forms like \"1s 501ms 565μs 915ns\" and normalizes them to seconds; six fractional digits are microsecond precision."},
    "time_end": {"oneOf":[{"type":"number"},{"type":"string"}],"description":"Trace timestamp window end in seconds. Prefer a JSON number. Also accepts strings such as \"928.081774s\", \"928.081774 秒\", or compound forms like \"3s 116ms\" and normalizes them to seconds; six fractional digits are microsecond precision."},
	    "line_start": {"type":"integer","description":"Optional original-trace line window start for bounded search. __TRACE_QUERY_INPUT_LINE_SCOPE__"},
	    "line_end": {"type":"integer","description":"Optional original-trace line window end for bounded search. __TRACE_QUERY_INPUT_LINE_SCOPE__"},
	    "event_types": {"type":"array","items":{"type":"string"},"x-codrax-split-string-array":true,"description":"Optional event filters such as trace_mark, sched_switch, sched_wakeup, sched_blocked_reason, sched_stat, cpu_idle, cpu_frequency, cpu_frequency_limits, cpu_constraint, clock_set_rate, block_rq_issue, block_rq_complete, block_bio_remap, binder_transaction, binder_transaction_received, binder_transaction_alloc_buf, binder_lock, binder_locked, binder_unlock, binder_reply, irq, softirq, ipi, storage, filesystem, file_io, page_cache, android_fs, f2fs, scsi, mmc, storage_latency, io_pressure, perf_sample, power, ability_monitor, xpower, hi_sysevent, workqueue, dma_fence. Official formatter aliases such as sched_wakeup_new, sched_stat_wait, sched_stat_sleep, sched_stat_iowait, sched_stat_blocked, sched_stat_runtime, ipi_raise, ipi_entry, ipi_exit, block_rq_insert, block_getrq, block_bio_queue, block_bio_complete, block_rq_remap, print, tracing_mark_write_xacct, and xacct_tracing_mark_write are accepted and mapped to the matching structured event type. Use trace_mark for B/E/C/S/F/G/H/N/I marker rows; G/H publish isolated trace_track_spans and N/I publish zero-duration trace_instants, while B/E end rows are unnamed E|<pid> or E, so use span_window rather than E|<pid>|<span_name> searches to prove completion. Use sched_stat/sched_stat_accounting as kernel accounting corroboration for wait/iowait/blocked/runtime, not as a replacement for sched_switch interval timing when both exist. Use ipi/ipi_activity as interrupt/scheduler-reschedule pressure context; ipi_raise target_mask is an instant signal unless paired ipi_entry/exit gives active_ms. Use perf_sample with pattern=<symbol, dso, callchain, event, thread, source, symbolization_status, callchain_status, clock_confidence, or cpu_known> for CPU sampling rows; window_stats.perf_samples summarizes top_symbols/top_dso/top_callchains/top_threads plus perf_quality as supporting execution context, not standalone root-cause proof. Raw fallback rows may have source=raw_perfdata_fallback, symbolization_status=unsymbolized, and callchain_status=ip_only; OpenHarmony hiperf proto rows may have cpu_known=false because sample CPU is unavailable. Result caveats may also carry tracebundle perf/profiler/trace conversion quality provenance such as lost_records/lost_events, lost_sample_records/lost_samples, throttle_records/unthrottle_records, aux_records/aux_bytes, ftrace-plugin structured metadata, profiler plugin metadata, dropped_events, overrun, commit_overrun, overwrite, trace_clock, clock_details, symbol_examples, tracebundle_perf_capability, tracebundle_perf_clock_alignment, tracebundle_trace_provider, tracebundle_trace_db_coverage, tracebundle_trace_coverage, and tracebundle_trace_tool_gate; use them to qualify sample/capture/conversion reliability, coverage, and converter guardrail state, not as direct runtime root causes. Use cpu_constraint/affinity/cpuset to inspect sched_setaffinity, sched_migrate_task, cpuset/cgroup attach, and Harmony/Donghu sched_switch next_info affinity/ices_boost evidence. Use file_io/page_cache with pattern=<inode or entry_name> for inode-level IO rows. This field also accepts a comma/semicolon separated string, and friendly aliases such as inode_io, pageCache, mm_filemap, cpuSample, perfSamples, topSymbols, callchain, cpuAffinity, schedMigrate, storageLayerLatency, irq_activity, softirq_activity, ipi_activity, sched_stat_accounting, and block_io_by_inode are accepted and mapped to the matching event types."},
	    "trace_mark_actions": {"type":"array","items":{"type":"string","enum":["B","E","C","S","F","G","H","N","I","source_begin","source_end"],"x-codrax-enum-aliases":{"b":"B","e":"E","c":"C","s":"S","f":"F","g":"G","h":"H","n":"N","i":"I"}},"x-codrax-split-string-array":true,"description":"For view=event_search only: exact closed filter over parser-validated actions. B/E/C/S/F/G/H/N/I are trace markers; source_begin/source_end are process-owned source interval endpoints, not thread execution. Their source.owner_pid is a verified process mapping; emitter TID and CPU remain unknown. pid/thread filters select threads, not source owners. ANDed with window/line and pattern(s). event_types may be omitted or exactly [trace_mark]; mixed types fail loud. Action matching never treats marker-name substrings or malformed raw prefixes as actions."},
	    "pattern": {"type":"string","description":"For event_search, optional single case-insensitive literal substring matched against parsed event text, span names, thread labels, scheduler roles, resource fields, and raw-like field text. Use this for one frame id such as \"1917295\", jank id such as \"jank_frames=7\", exact timestamp, or trace label such as \"Choreographer#doFrame\"; it is not a regex, and '|' remains an ordinary literal character. For alternatives, use patterns instead of joining tokens with '|'."},
	    "patterns": {"type":"array","items":{"type":"string","minLength":1},"minItems":1,"maxItems":__EVENT_SEARCH_PATTERN_LIMIT__,"description":"For view=event_search only: 1..__EVENT_SEARCH_PATTERN_LIMIT__ case-insensitive literal substrings combined with OR. Use this typed alternative carrier for searches such as [\"VerifyClass\",\"JIT\",\"Shader\",\"GC\"]; never join alternatives with '|'. If pattern is also supplied, it joins the same OR set. Every other filter (window/line, event_types, trace_mark_actions, pid/thread) remains ANDed with that set."},
    "span_name": {"type":"string","description":"Optional trace span name substring. For span_window, returns matching sync B/E or async S/F span windows; sync B/E end rows do not repeat the span name and appear as E|<pid> or bare E on the same ftrace thread stack. On a large single physical trace, a bounded parent time/line window around the named B is enough: trace_query streams the immutable artifact to find the exact remote E without treating fixed index padding as a duration ceiling. An unmatched B still proves no duration. For wakeup_chain/root_cause_rank/evidence_pack without explicit time_start/time_end, a unique matching span derives the selected window."},
    "interaction_direction": {"type":"string","enum":["both","incoming","outgoing"],"x-codrax-enum-style-alias":true,"description":"For interaction_stats: both is default; incoming counts peers waking/calling the target, outgoing counts target waking/calling peers."},
    "recipe_name": {"type":"string","enum":["auto","sleep_root_cause","jank","runnable_delay","binder_wait","io_wait","cpu_supply","span_locate"],"x-codrax-enum-style-alias":true,"description":"For view=recipe: choose a standard deterministic evidence pack. auto picks from span_name/event_types/question-shape hints; recipes remain advisory and line-backed. span_locate turns a span label (span_name or bare pattern, no event_types needed) into its start/end time and line window in one call. On a large single physical trace, pass a bounded parent time/line window around the known marker; exact endpoint pairing may safely extend beyond that parent. Use the returned exact span window before heavy views."},
	    "max_depth": {"type":"integer","maximum":__WAKEUP_MAX_DEPTH__,"description":"wakeup_chain recursion limit; default __WAKEUP_MAX_DEPTH__ and hard maximum __WAKEUP_MAX_DEPTH__. The engine also clamps legacy or schema-bypassed larger values and discloses the effective value in result caveats."},
	    "max_branches": {"type":"integer","maximum":__WAKEUP_MAX_BRANCHES__,"description":"Maximum branches to report; default __WAKEUP_MAX_BRANCHES__ and hard maximum __WAKEUP_MAX_BRANCHES__. Also caps per-node segment expansions at every chain depth (the guaranteed most-interesting segment plus budget-ranked extra sleep segments). The engine also clamps legacy or schema-bypassed larger values and discloses the effective value in result caveats."},
	    "max_chain_nodes": {"type":"integer","maximum":__WAKEUP_MAX_CHAIN_NODES__,"description":"wakeup_chain global node budget; default __WAKEUP_MAX_CHAIN_NODES__ and hard maximum __WAKEUP_MAX_CHAIN_NODES__. Beyond each node's guaranteed most-interesting segment, additional sleep segments expand in wall-clock value order only while the chain node count stays below this budget; a chain_expansion_budget_reached caveat honestly counts candidates left unexpanded. Lower it toward 1 for the minimal single-segment-per-node chain. The engine also clamps larger values and discloses the effective value in result caveats."},
    "via_thread": {"type":"string","description":"For view=wakeup_chain: optional thread selector (same forms as thread: pid, \"comm-pid\", or a full thread name; matched exactly, never by substring). Target-thread segments whose wakeup subtree contains this thread are expanded even when max_branches would drop them, and the result reports a via_thread verdict: ON a wakeup path to the target with depth and per-hop pre-wakeup wait (sleep/blocking start to sched_wakeup, never post-wakeup scheduling delay), or NOT connected by any wakeup edge in this window, meaning its influence is scheduling contention (runnable queuing) rather than a wakeup dependency. The ON verdict additionally carries typed path_complete: path_complete=true means the hop list is a complete time-consistent (non-decreasing wakeup_ts) path down to the target, while path_complete=false means the via thread IS on the chain's node set but no complete time-consistent hop sequence reaches the target, so the hop list is the reachable prefix only — still an ON verdict, never a contention verdict. Use it to test whether a runnable anchor thread sits on the user-focus thread's wakeup chain."},
    "min_duration_ms": {"type":"number","description":"Ignore intervals shorter than this; default 1ms. Legacy exception: for perf_timeline this is a compatible bucket width, not a sample-duration filter, used only when bucket_ms is absent or non-positive; prefer bucket_ms for that view."},
    "include_window_stats": {"type":"boolean","description":"For wakeup_chain, include same-window CPU/IO/binder/irq stats; default true."},
    "core_topology": {"type":"string","description":"Optional CPU core class map for compute-supply evaluation, e.g. \"small=0-3,middle=4-7,big=8-11\" or \"little=0-3,big=4-7\". If omitted, classes are inferred from observed CPU frequency tiers when possible. On devices where each CPU cluster shares one frequency point, frequency-weighted results reuse a same-cluster sampled core's cpu_frequency timeline for cluster members without their own samples (each reuse is disclosed per row/caveat together with its membership source): an explicit map is the authoritative membership, and in its absence clusters are derived from identical cpu_frequency change-point timelines with downward core-number inheritance only (cores above the highest sampled core are never extrapolated), so pass the real topology whenever known — it always overrides the derivation."},
    "limit": {"type":"integer","description":"event_search inline row cap; default __EVENT_SEARCH_DEFAULT_LIMIT__. For view=window_sweep this is the hotspot top-K; default 8. PCAP previews: __PACKET_PREVIEW_LIMIT__."},
    "packet_target_ip": {"type":"string","description":"packet_flows only: one exact IPv4 or IPv6 address on either endpoint (no port, zone or CIDR). Omit for all records. Zero matches never selects other traffic."},
    "packet_duration_unit": {"type":"string","enum":["ms","us","ns"],"description":"packet_dns and packet_tcp_* only. Select the requested table unit on the first query: us for microseconds (微秒), ns for nanoseconds, default ms. Changes all interval and offset times, not capture precision, byte offsets or rates. Use the returned native rows directly."},
    "bucket_ms": {"type":"number","description":"Bucket width in milliseconds, only for these views/faces. For perf_timeline: positive values take precedence over legacy min_duration_ms; otherwise use positive min_duration_ms, then default 1ms. The engine may increase the width to keep at most 200 buckets and reports requested_bucket_ms (resolved before that bound), bucket_width_source, and actual bucket_ms. Bucketing does not change sample membership, event-weight denominators, or the query window, and does not establish sampling frequency or execution duration. For view=window_sweep coverage: Default 100, clamped to 50..500. For window_stats.io_activity endpoint rates and scheduler_concurrency thread counts: default 100; positive values clamped to 1..60000; zero-contribution buckets and the actual short-tail width are retained, with display omissions reported. Scheduler bucket peaks are distinct from duration-weighted means/distributions; only confirmed closed intervals contribute, not unknown open tails. Other views do not consume this parameter. Accepts integers, floats, or duration strings such as \"100ms\"."}
  }
}`
	lineScope, _ := json.Marshal(types.TraceQueryInputLineScopeGuidance)
	viewNames, _ := json.Marshal(tracequery.CapabilityViewNames())
	schema = strings.ReplaceAll(schema, "__TRACE_VIEW_NAMES__", string(viewNames))
	schema = strings.ReplaceAll(schema, "__TRACE_QUERY_INPUT_LINE_SCOPE__", string(lineScope[1:len(lineScope)-1]))
	ioTeaching, _ := json.Marshal(skill.TraceIORequestLatencyDistributionTeaching + " " + skill.TraceIOInFlightTeaching + " " + skill.TraceIOActivityTeaching + " " + skill.TraceSchedulerConcurrencyTeaching + " " + skill.TraceIntervalDepthDurationTeaching + " " + skill.TraceBusinessTreeTeaching)
	schema = strings.Replace(schema, "The deterministic trace view to compute.",
		"The deterministic trace view to compute. "+string(ioTeaching[1:len(ioTeaching)-1]), 1)
	schema = strings.Replace(schema, "Use frame_window/render_pipeline", "Use frame_catalog before comparing Android frames across captures. It streams numbered Choreographer doFrame markers without building the event index, pairs real B/E rows, and returns source-local frame IDs, TIDs, nanosecond boundaries and frame points. Use an exact emitter comm or TID when known. Review omitted counts and retrieve the full JSON artifact when needed. Select a frame ID, then use its recorded bounds for detail queries. Use frame_window/render_pipeline", 1)
	schema = strings.Replace(schema,
		"semantic span-work candidates for JIT/class verification/shader/runtime compilation hidden cost (tier=deterministic_optimization when on-chain, background_rank position when not)",
		"semantic span-work candidates for JIT/class verification/shader/runtime compilation, texture upload, and explicit GC pauses (ordinary primary/secondary/tertiary election by positive target-self attribution, by the priced share of a host_wakeup_edge_pre_span seat, or by the exact semantic_chain_interval_relation intersection; background_rank only when off-chain)", 1)
	wakeupCapacity := tracequery.ViewCapacityFor("wakeup_chain")
	schema = strings.ReplaceAll(schema, "__WAKEUP_MAX_DEPTH__", strconv.Itoa(wakeupCapacity.MaxDepth))
	schema = strings.ReplaceAll(schema, "__WAKEUP_MAX_BRANCHES__", strconv.Itoa(wakeupCapacity.MaxBranches))
	schema = strings.ReplaceAll(schema, "__WAKEUP_MAX_CHAIN_NODES__", strconv.Itoa(wakeupCapacity.MaxChainNodes))
	schema = strings.ReplaceAll(schema, "__EVENT_SEARCH_DEFAULT_LIMIT__", strconv.Itoa(traceQueryWidthEventSearchDefaultLimit()))
	// The typed OR-set cap is the engine's single source (validation, this
	// schema and the tracediag script validator all read it — V11-2 §40.58).
	schema = strings.ReplaceAll(schema, "__EVENT_SEARCH_PATTERN_LIMIT__", strconv.Itoa(tracequery.EventSearchPatternLimit))
	schema = strings.ReplaceAll(schema, "__EVENT_FIELD_FILTER_SCHEMA__", traceQueryEventFieldFilterSchema())
	schema = traceQueryApplyRootCauseClosedMatrixContract(schema)
	schema = traceQueryPacketInventorySchema(schema)
	schema = strings.Replace(schema, "frame_root_cause_bundle returns", traceQueryRootCauseClosedMatrixContract+" frame_root_cause_bundle returns", 1)
	return traceQueryCatalogReferenceSchema(traceQueryPerfSamplingTreeSchema(traceQueryMeasurementPairSchema(traceQueryMeasurementsSchema(traceQueryTransactionHandoffsSchema(traceQueryPreferredFrameRateSchema(traceQueryProcessMeasurementsSchema(traceQueryLaunchInstancesSchema(traceQueryRenderingCandidatesSchema(traceQueryResourceStackSchema(traceQueryCPUStateFrequencySchema(traceQueryProcessProfileSchema(json.RawMessage(traceQueryEventNameSchema(schema))))))))))))))
}

func (t *TraceQuery) Execute(ctx *types.BusContext, params json.RawMessage) (out types.ToolResult, executeErr error) {
	if logging.IsDebug() && ctx != nil {
		ctx = ctx.ShallowClone()
		ctx.Ctx = logging.TraceTimingCall(contextFromBus(ctx))
	}
	timingCtx := contextFromBus(ctx)
	callStart := time.Now()
	view, sourceID, selector, reuse := "", "", "", ""
	origin := "tool"
	if logging.IsDebug() && ctx != nil && ctx.Mutable != nil && ctx.Mutable.SystemTraceSupplementInProgress() {
		origin = "system_supplement"
	}
	defer func() {
		if out.ReusedFromRunMemo {
			reuse = "result_memo"
		}
		logging.TraceTiming(timingCtx, "phase=query_done origin=%q view=%q attachment=%q selector=%q reuse=%q success=%t elapsed=%s",
			origin, view, sourceID, selector, reuse, out.Success && executeErr == nil, time.Since(callStart))
	}()
	var sourceAdaptation *traceQuerySourceAdaptation
	var sourceRead types.TraceQuerySourceReadRef
	var preparedMaterial *attachment.TraceMaterial
	var preparedView string
	var businessRef types.TraceBusinessSpanRef
	var recordBusinessQuery func()
	var catalogTickets []traceCatalogQueryTicket
	var windowReplayParams json.RawMessage
	var intervalNavigationParams json.RawMessage
	var eventSelectionParams json.RawMessage
	var nativeWindowMemoKey string
	var reusedNativeWindow bool
	defer func() {
		if preparedMaterial != nil {
			if err := traceQueryValidateReadyMaterial(ctx, preparedMaterial); err != nil {
				out = traceQueryPreparedMaterialFailure(preparedMaterial.QueryPath(), preparedView, err)
			}
		}
		if businessRef.Token() != "" && (ctx == nil || ctx.Mutable == nil || !ctx.Mutable.TraceBusinessSpanRefCurrent(businessRef)) {
			out = traceQueryBusinessRefFailure("the selected business instance expired or its capture changed during querying; discover the instance again")
		}
		if businessRef.Token() != "" && out.Success && !types.TraceBusinessSpanQuerySourceMatches(businessRef, sourceRead, out) {
			out = traceQueryBusinessRefFailure("the query no longer addresses the selected single physical capture; discover the instance again in the current material")
		}
		if executeErr == nil && out.Success && recordBusinessQuery != nil {
			recordBusinessQuery()
		}
		if reusedNativeWindow {
			// The existing native receipt remains sealed; the preparation
			// check above still covers this invocation's selected material.
			traceCatalogFinishQuery(ctx, catalogTickets, &out, executeErr)
			return
		}
		traceQueryAnnotateSourceAdaptation(&out, sourceAdaptation)
		if ctx != nil && ctx.Mutable != nil {
			ctx.Mutable.StampTraceQueryWindowReplay(sourceRead, &out, windowReplayParams)
			ctx.Mutable.StampTraceIntervalNavigation(contextFromBus(ctx), sourceRead, &out, intervalNavigationParams, preparedMaterial)
			ctx.Mutable.StampTraceStatistics(sourceRead, &out, windowReplayParams)
			ctx.Mutable.StampTraceQuerySourceRead(sourceRead, &out)
			ctx.Mutable.StampTraceBusinessSpanRefsForQuery(&out, params)
			traceQueryAppendBusinessRefs(ctx, &out)
		}
		traceQueryFinalizeMeasurementSources(&out)
		if ctx != nil && ctx.Mutable != nil {
			ctx.Mutable.StampRuntimeCurrentQueryPopulation(&out)
			ctx.Mutable.StampTraceEventSelectionAcquisition(sourceRead, &out, eventSelectionParams)
		}
		traceCatalogFinishQuery(ctx, catalogTickets, &out, executeErr)
		if nativeWindowMemoKey != "" && executeErr == nil && out.Success && out.TraceViewCancellation == nil {
			ctx.Mutable.StoreToolResultMemo(tracePairWindowStatsMemo, nativeWindowMemoKey, out)
		}
	}()

	schema := t.Parameters()
	params = applyStructuredPayloadCompat(t.Name(), params, schema)
	params, catalogTickets, executeErr = traceQueryResolveCatalogReference(ctx, params)
	if executeErr != nil {
		return types.ToolResult{ToolName: t.Name(), Summary: executeErr.Error(), Timestamp: time.Now()}, nil
	}
	var p traceQueryParams
	dec := json.NewDecoder(strings.NewReader(string(params)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		// LT-HYG decoder-remap hint (§29.75 立案, 2026-07-14): a fabricated
		// parameter (witness: ignore_case — a grep field the model invented
		// here) is rejected WITH the real parameter list reflected from this
		// tool's schema, so the retry re-aims instead of re-guessing.
		return failStrictDecodeWithErrorSchema(t.Name(), time.Now(), err, nil, params, schema)
	}
	packetTarget, rejectTarget := traceQueryPacketTarget(p)
	if rejectTarget != nil {
		return *rejectTarget, nil
	}
	durationUnit, rejectUnit := traceQueryPacketDurationUnit(p)
	if rejectUnit != nil {
		return *rejectUnit, nil
	}
	if p.Comparison != nil {
		view = "comparison"
		return t.executeMeasurementPair(ctx, params, p.Comparison)
	}
	if ctx != nil && ctx.AnalysisIR != nil {
		rm := &ctx.AnalysisIR.RequestModel
		if sel := rm.NativeFrameSelection; sel != nil && sel.Workbench != nil {
			params = bindWorkbenchCoreTopology(ctx, rm, sel.Workbench, &p, params)
		}
	}
	view = p.View
	if reject := traceQueryArchiveSelectionInput(p); reject != nil {
		return *reject, nil
	}
	// Keep model-owned coordinates separate from request defaults and instance
	// navigation. Derived bounds must not seed the model-call supplement lane.
	explicitCallParams := p
	if err := tracequery.ValidateViewExecution(p.View, tracequery.ExecutionEntryNativeTool); err != nil {
		return traceQueryUnknownViewRejection(p.View, err), nil
	}
	if reject := traceQueryPacketInventoryInput(params, p); reject != nil {
		return *reject, nil
	}
	if reject := traceQueryMeasurementsInput(p); reject != nil {
		return *reject, nil
	}
	if repair := traceQueryCPUStateFrequencyInputRepair(p); repair != nil {
		return *repair, nil
	}
	var processRepair *types.ToolResult
	p, processRepair = traceQueryProcessMeasurementsInput(p)
	if processRepair != nil {
		return *processRepair, nil
	}
	p, processRepair = traceQueryLaunchInstancesInput(p)
	if processRepair != nil {
		return *processRepair, nil
	}
	var businessReject *types.ToolResult
	p, businessRef, businessReject = traceQueryApplyBusinessRef(ctx, p)
	if businessReject != nil {
		return *businessReject, nil
	}
	if logging.IsDebug() && businessRef.Token() != "" {
		locator, _ := json.Marshal(businessRef.ReplayLocator())
		logging.Debug("[diag explorer] phase=business_span_locator data=%s", locator)
	}
	// Shared engine boundary (same discipline as ValidateTraceMarkActionFilter
	// below): the tracediag script validates `patterns` through the identical
	// function, so the two faces cannot drift (V11-2 §40.58).
	var patternErr error
	if err := tracequery.ValidateEventFieldFilters(p.View, p.EventFieldFilters); err != nil {
		return types.ToolResult{ToolName: t.Name(), Success: false,
			Summary: "trace_query rejected event_field_filters: " + err.Error(), Timestamp: time.Now()}, nil
	}
	p.Patterns, patternErr = tracequery.NormalizeEventSearchPatterns(p.View, p.Patterns)
	if patternErr != nil {
		return types.ToolResult{
			ToolName:  t.Name(),
			Success:   false,
			Summary:   "trace_query rejected patterns: " + patternErr.Error(),
			Timestamp: time.Now(),
		}, nil
	}
	p.EventNames, patternErr = tracequery.NormalizeEventSearchNames(p.View, p.EventNames)
	if patternErr != nil {
		return types.ToolResult{ToolName: t.Name(), Success: false,
			Summary: "trace_query rejected event_names: " + patternErr.Error(), Timestamp: time.Now()}, nil
	}
	scope := strings.ToLower(strings.TrimSpace(p.TargetScope))
	if scope != "" && scope != tracequery.TargetScopeThread && scope != tracequery.TargetScopeProcess {
		return types.ToolResult{
			ToolName:  t.Name(),
			Success:   false,
			Summary:   fmt.Sprintf("trace_query rejected invalid target_scope=%q: expected thread or process", strings.TrimSpace(p.TargetScope)),
			Timestamp: time.Now(),
		}, nil
	}
	p.TargetScope = scope
	if strings.EqualFold(strings.TrimSpace(p.TargetScope), tracequery.TargetScopeProcess) {
		view := tracequery.CanonicalViewName(p.View)
		if p.PID.Int() <= 0 && view != tracequery.ViewProcessMeasurements && view != tracequery.ViewPreferredFrameRate {
			return types.ToolResult{
				ToolName:  t.Name(),
				Success:   false,
				Summary:   "trace_query rejected target_scope=process: pass an explicit positive pid=<process_id>; process identity is never inferred from a thread name",
				Timestamp: time.Now(),
			}, nil
		}
		if !traceQueryViewSupportsProcessScope(view) {
			return types.ToolResult{
				ToolName:  t.Name(),
				Success:   false,
				Summary:   fmt.Sprintf("trace_query rejected target_scope=process for view=%q: process scope supports frame/span discovery and rendering_candidates navigation only; use span_window, frame_window/render_pipeline, frame_timeline/frame_flow, frame_root_cause_bundle, or rendering_candidates, then continue scheduler/wakeup/rank analysis with the returned exact member TID", view),
				Timestamp: time.Now(),
			}, nil
		}
	}
	if err := tracequery.ValidateTraceMarkActionFilter(
		p.View,
		parseTraceQueryEventTypes(p.EventTypes.Strings()),
		parseTraceQueryMarkActions(p.TraceMarkActions.Strings()),
	); err != nil {
		return types.ToolResult{
			ToolName:  t.Name(),
			Success:   false,
			Summary:   "trace_query rejected trace_mark_actions: " + err.Error(),
			Timestamp: time.Now(),
		}, nil
	}
	if globalTypes := traceQueryCPUGlobalEventSearchTypes(p); len(globalTypes) > 0 && (p.PID.Int() > 0 || strings.TrimSpace(p.Thread) != "") {
		return types.ToolResult{
			ToolName: t.Name(),
			Success:  false,
			Summary: fmt.Sprintf(
				"trace_query rejected pid/thread with CPU-global event_search types [%s]: a thread selector filters the task that emitted the row, not ownership of the CPU state, and can manufacture matched_events=0. Remove pid/thread and keep the time/line window plus event_types; split mixed thread-scoped and CPU-global event families into separate calls.",
				strings.Join(globalTypes, ","),
			),
			Timestamp: time.Now(),
		}, nil
	}
	// CURSORKIND (2026-07-24): the cursor lane records what the MODEL itself
	// typed. Snapshot before inheritance — an inherited request-model target
	// must not be re-recorded as a model exploration cursor (it already lives
	// on its own lane; the old re-record was masked only by the dedupe key
	// happening to collide).
	explicitTargetParams := p
	lockedFrame, frameRepair := traceQueryBindLockedFrame(ctx, &p, nil)
	if frameRepair != nil {
		return *frameRepair, nil
	}
	var targetCaveat string
	if !tracequery.IsPacketView(p.View) {
		p, targetCaveat = traceQueryApplyRequestModelTarget(ctx, p)
	}
	if reject := traceQueryRequiredTargetInputRepair(p); reject != nil {
		return *reject, nil
	}
	var sourceReject *types.ToolResult
	p, sourceAdaptation, sourceReject = traceQueryAdaptLogicalArtifactPath(ctx, p)
	if sourceReject != nil {
		return *sourceReject, nil
	}
	if len(catalogTickets) == 0 {
		catalogTickets = traceCatalogBeginQuery(ctx, p, params)
	}
	if err := traceQueryValidateAttachedInputBeforeMaterialization(ctx, p); err != nil {
		if traceQueryIsCancellation(err) {
			return traceQueryCancellationResult(p.View, "attached_trace", err), nil
		}
		return traceQueryInputAdmissionFailure("", err), nil
	}
	prepareStart := time.Now()
	path, sourceLabel, material, reject := resolveReadyTraceQuerySource(ctx, p)
	if logging.IsDebug() {
		sourceID = logging.TraceTimingAttachment(path)
		originalID := sourceID
		if material != nil {
			originalID = logging.TraceTimingAttachment(material.SourcePath())
		}
		logging.TraceTiming(timingCtx, "phase=query_source view=%q source=%q attachment=%q original_attachment=%q success=%t elapsed=%s",
			view, sourceLabel, sourceID, originalID, reject == nil, time.Since(prepareStart))
	}
	preparedMaterial, preparedView = material, p.View
	if reject == nil && ctx != nil && ctx.Mutable != nil {
		sourceRead = ctx.Mutable.PrepareTraceQuerySourceRead(path)
	}
	if reject != nil {
		return *reject, nil
	}
	if businessRef.Token() != "" {
		physical, err := filepath.EvalSymlinks(path)
		if err != nil || filepath.Clean(physical) != filepath.Clean(businessRef.Data().Path) {
			return traceQueryBusinessRefFailure("source preparation changed the selected physical capture; discover the instance again in the new material"), nil
		}
	}
	runCtx := contextFromBus(ctx)
	if tracequery.IsPacketView(p.View) {
		// Retain this executed selector in the existing prepared-source receipt,
		// without minting a scheduler-window replay or interval-navigation lane.
		intervalNavigationParams = params
		if err := traceCatalogBindQuery(ctx, catalogTickets, p, path, material); err != nil {
			return traceQueryPreparedMaterialFailure(path, p.View, err), nil
		}
		return t.packetQuery(ctx, p, path, packetTarget, durationUnit)
	}
	if traceQuerySourceIsPCAP(path) {
		return traceQueryPacketSelectionRepair("This source is a packet capture. Retry with view=packet_dns for DNS pairs and timing, view=packet_tcp_handshakes for observed TCP three-way handshakes on Linux SLL2, view=packet_tcp_overlaps for TCP sequence overlaps on Linux SLL2, view=packet_tcp_first_byte for TCP initial data in each direction on Linux SLL2, view=packet_tcp_throughput for TCP data rates on Linux SLL2, view=packet_inventory for packet records or view=packet_flows for bidirectional endpoint groups (optional packet_target_ip). Use source/path and optional limit; scheduler Trace views and coordinates do not apply."), nil
	}
	if err := tracequery.ValidateTraceInputPath(runCtx, path); err != nil {
		// Preserve the established cancellation contract: a warm canceled call
		// may return a typed, whole-face partial and a cold call mints the precise
		// canceled/deadline reason below. Admission never turns cancellation into
		// an input-format diagnosis, and the canceled engine cannot publish trace
		// evidence from the file.
		if runCtx.Err() == nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			return traceQueryInputAdmissionFailure(path, err), nil
		}
	}
	// The content gate above is deliberately before both run-scoped registries:
	// rejected binary/empty inputs must not mint an exploration-cursor target or
	// a supplement window that a later healthy trace call could accidentally
	// consume.
	var requestWindowCaveat string
	if !lockedFrame {
		lockedFrame, frameRepair = traceQueryBindLockedFrame(ctx, &p, material)
		if frameRepair != nil {
			return *frameRepair, nil
		}
	}
	if !lockedFrame {
		p, requestWindowCaveat = traceQueryApplyRequestWindow(ctx, p, path, sourceLabel)
	}
	if tracequery.CanonicalViewName(p.View) == "event_search" {
		eventSelectionParams = traceQueryEventSelectionScopeParams(p)
	}
	if repair := traceQueryEventSelectionSourceRepair(ctx, p); repair != nil {
		return *repair, nil
	}
	if err := traceCatalogBindQuery(ctx, catalogTickets, p, path, material); err != nil {
		return traceQueryPreparedMaterialFailure(path, p.View, err), nil
	}
	window := normalizedTraceQueryWindow(p)
	windowReplayParams = traceQueryWindowReplayParams(p, path, sourceLabel, params)
	if logging.IsDebug() {
		if len(windowReplayParams) != 0 {
			digest := sha256.Sum256(windowReplayParams)
			selector = fmt.Sprintf("%x", digest[:8])
		}
		logging.TraceTiming(timingCtx, "phase=query_selector view=%q attachment=%q selector=%q tid=%d start=%.9f end=%.9f line_start=%d line_end=%d",
			view, sourceID, selector, p.PID.Int(), window.RequestedStart, window.RequestedEnd, p.LineStart.Int(), p.LineEnd.Int())
	}
	if tracequery.CanonicalViewName(p.View) == tracequery.ViewFrameCatalog {
		if key, ok := traceQueryMemoKey(ctx, p, path, sourceLabel, requestWindowCaveat); ok && !t.skipNativeMeasurementMemo {
			if identity, err := filegeneration.FromPath(path); err == nil {
				return RunPureToolMemo(ctx, t.Name(), types.TraceFrameCatalogMemoPrefix+key+"\x00"+identity.CacheToken(), func() (types.ToolResult, error) {
					return t.streamFrameCatalog(ctx, p, path, window), nil
				})
			}
		}
		return t.streamFrameCatalog(ctx, p, path, window), nil
	}
	if reused, ok := reuseTraceFrameBundleView(ctx, p, path, sourceLabel, windowReplayParams); ok && t.pairWindowStatsSelector == "" && !t.skipNativeMeasurementMemo {
		reuse = "frame_bundle"
		return reused, nil
	}
	intervalNavigationParams = traceQueryIntervalNavigationParams(p, windowReplayParams, params)
	// SUPP-CORE (DISPATCH-IND 批1, 2026-07-14): register the call's explicit
	// typed window on the run-scoped registry so the post-explore
	// deterministic supplement can derive its query window from model-call
	// PARAMETERS only (precise signals; prose is never consulted).
	// GUARDREG 互斥不变式 (2026-07-24 核验): registering BEFORE the guard
	// family below is safe — the heavy-view guard fires only on calls with
	// zero time/line bounds (traceQueryHasBoundedTraceScope) while this
	// registration requires BOTH time bounds, so a guard-rejected probe can
	// never seed the supplement's window election. Both legs are pinned
	// (TestTraceQueryCallWindowRegistrationRequiresBothExplicitBounds /
	// TestTraceQueryBoundedScopeKeepsHeavyGuardOut).
	recordQuery := func() {
		traceQueryRecordExplicitRuntimeTarget(ctx, explicitTargetParams)
		traceQueryRecordCallWindow(ctx, explicitCallParams, normalizedTraceQueryWindow(explicitCallParams))
	}
	if t.pairRecordQuery != nil {
		*t.pairRecordQuery = recordQuery
	} else if businessRef.Token() == "" {
		recordQuery()
	} else {
		// A navigation receipt can expire or resolve into a composite source
		// during the engine call. Record only after the publication-tail checks;
		// rejected navigation must not seed a later automatic supplement.
		recordBusinessQuery = recordQuery
	}
	callCaveat := traceQueryJoinCallCaveats(window.NormalizationCaveat, targetCaveat, requestWindowCaveat)
	if auto, ok := t.maybeLargeRecipeAutoWindow(ctx, p, path, sourceLabel, callCaveat); ok {
		return auto, nil
	}
	if narrowed, ok := t.maybeLargePatternWindowedView(ctx, p, path, sourceLabel, callCaveat); ok {
		return narrowed, nil
	}
	if discovery, ok := t.maybeLargeRecipeDiscovery(ctx, p, path, sourceLabel); ok {
		return discovery, nil
	}
	if guard, ok := t.maybeLargeTraceHeavyViewGuard(ctx, p, path, sourceLabel); ok {
		return guard, nil
	}
	lookupCaveat := traceQueryJoinCallCaveats(callCaveat, window.LookupCaveat)
	if streamed, ok := t.maybeStreamEventSearch(ctx, p, path, sourceLabel, window, lookupCaveat); ok {
		return streamed, nil
	}
	if sweep, ok := t.maybeStreamWindowSweep(ctx, p, path, sourceLabel, window.RequestedStart, window.RequestedEnd, callCaveat); ok {
		return sweep, nil
	}
	var rawRecordBinding *attachment.RawPerfRecordBinding
	// A prepared original is an input of the shared sampling tree builder,
	// not a capability of the dedicated view. The indexed runner can return
	// the same tree as a companion. Execute's publication defer revalidates
	// all prepared members for both paths, including on a memo hit.
	if binding, ok := material.RawPerfRecordBinding(runCtx, path); ok {
		rawRecordBinding = &binding
	}
	// EVALFIX-2B 类2 (2026-07-30): everything below is the PURE core — a
	// deterministic function of (artifact bytes, effective params), pinned
	// by DET-1 (trace_query_det1_determinism_test.go). All run-scoped
	// side-effect registries (exploration cursor, SUPP-CORE call-window
	// recorder) fired ABOVE this point, and the four registry-consuming
	// lanes (auto-window / recipe discovery / heavy-view guard / stream)
	// already returned — so a memo hit is byte-equivalent to a fresh run
	// for every registry. traceQueryMemoKey's ok=false bundles the typed
	// escape lanes (kill switch / no MutableState / supplement in flight /
	// stat failure); those calls execute directly, exactly as before.
	runPureTraceQueryCore := func() (types.ToolResult, error) {
		if streamed, ok := t.streamPerfSamplingTree(ctx, p, path, sourceLabel, callCaveat, window, rawRecordBinding); ok {
			return streamed, nil
		}
		if streamed, ok := t.streamTransactionHandoffs(ctx, p, path, sourceLabel, callCaveat, window); ok {
			return streamed, nil
		}
		if streamed, ok := t.streamMeasurements(ctx, p, path, sourceLabel, callCaveat, window); ok {
			return streamed, nil
		}
		if streamed, ok := t.streamProcessMeasurements(ctx, p, path, sourceLabel, callCaveat, window); ok {
			return streamed, nil
		}
		if streamed, ok := t.streamLaunchInstances(ctx, p, path, sourceLabel, callCaveat, window); ok {
			return streamed, nil
		}
		if streamed, ok := t.streamCPUStateFrequency(ctx, p, path, sourceLabel, callCaveat, window); ok {
			return streamed, nil
		}
		if streamed, ok := t.streamResourceStack(ctx, p, path, sourceLabel, callCaveat, window); ok {
			return streamed, nil
		}
		// LSPAN-1: an explicit micro-window around a named B marker is a parent
		// selector, not a maximum-duration claim.  On large single-artifact
		// traces, resolve the remote unnamed E with the immutable whole-artifact
		// streaming state machine before the local fixed-padding index can hide
		// it.  This lane stays inside the pure/memoized core and publishes only
		// complete typed endpoint pairs; it neither runs nor modifies causal/rank
		// views.
		if streamed, ok := t.maybeStreamSpanLocate(ctx, p, path, sourceLabel, callCaveat); ok {
			return streamed, nil
		}
		buildStart := time.Now()
		logging.Debug("[trace_query] phase=build_index view=%s source=%s path=%s start time_start=%.6f time_end=%.6f line_start=%d line_end=%d",
			p.View, sourceLabel, path, window.RequestedStart, window.RequestedEnd, p.LineStart.Int(), p.LineEnd.Int())
		idx, err := traceQueryBuildIndex(traceQueryIndexContext(ctx), path, p, window.RequestedStart, window.RequestedEnd)
		if err != nil {
			logging.Debug("[trace_query] phase=build_index view=%s path=%s failed elapsed=%s err=%v", p.View, path, time.Since(buildStart), err)
			if limit, ok := t.traceQueryIndexLimitResult(ctx, p, path, sourceLabel, err); ok {
				return limit, nil
			}
			// SUPP-CANCEL: a context fire during the parse is a cancellation,
			// not a parse incompatibility — say so instead of blaming the file.
			// SUPP-HYG P3-D (§29.81 立案, 2026-07-14): the parse-phase cancellation
			// also mints the typed TraceViewCancellation record (reason from the
			// precise errors.Is class), so system callers — the supplement's
			// canceled-view accounting — read the SAME typed in-presence signal on
			// the parse-fire lane they read on the in-view lane, instead of the
			// ambient dctx.Err() whose expiry can race an ordinary engine reject.
			if traceQueryIsCancellation(err) {
				return traceQueryCancellationResult(p.View, path, err), nil
			}
			return types.ToolResult{
				ToolName:  t.Name(),
				Success:   false,
				Summary:   fmt.Sprintf("trace_query failed to parse %s: %v", path, err),
				Timestamp: time.Now(),
			}, nil
		}
		heapAlloc, heapSys, gcCount := traceQueryMemoryForLog()
		logging.Debug("[trace_query] phase=build_index view=%s path=%s done elapsed=%s events=%d lines=%d windowed=%v index_window=%.6f..%.6f line_window=%d..%d heap_alloc_bytes=%d heap_sys_bytes=%d gc_count=%d",
			p.View, path, time.Since(buildStart), len(idx.Events), idx.ScannedLineCount, idx.Windowed, idx.IndexTimeStart, idx.IndexTimeEnd, idx.IndexLineStart, idx.IndexLineEnd, heapAlloc, heapSys, gcCount)
		q := traceQueryBuildQuery(ctx, p, sourceLabel, path, window.RequestedStart, window.RequestedEnd).WithRawPerfRecordBinding(rawRecordBinding)
		q.CollectPairedFrameSpans = t.collectFrameLockWork
		var jointFrame *uint64
		if ctx != nil && ctx.AnalysisIR != nil && (q.View == "window_stats" || q.View == "frame_root_cause_bundle") {
			pid, start, end, single := types.KnownSingleFrameTraceTarget(&ctx.AnalysisIR.RequestModel)
			q.CollectPairedFrameSpans = q.CollectPairedFrameSpans || single && q.PID == pid && q.TimeStart == start && q.TimeEnd == end
			jointFrame = traceQueryJointFrameID(ctx, p, q)
		}
		if ctx != nil && ctx.Mutable != nil && ctx.PipelineStage == types.StageExplore {
			q = q.WithRunContext(traceQueryIndexContext(ctx))
		}
		runStart := time.Now()
		logging.Debug("[trace_query] phase=run_view view=%s path=%s start events=%d windowed=%v", q.View, path, len(idx.Events), idx.Windowed)
		result := tracequery.Run(idx, q)
		if q.View == "window_stats" && result.WindowStats != nil && result.ViewCancellation == nil {
			result.FrameFunctionBreakdown, err = workbenchQueryFunctionBreakdown(ctx, idx, path, q)
			if err != nil {
				return types.ToolResult{}, err
			}
		}
		if (result.FrameRootCauseBundle != nil || q.View == "window_stats" && (q.CollectPairedFrameSpans || jointFrame != nil)) && result.ViewCancellation == nil {
			result.FrameJoint = tracequery.MeasureFrameJointAnalysis(idx, q, result, jointFrame)
		}
		if (q.View == "window_stats" || q.View == "frame_root_cause_bundle") && (q.CollectPairedFrameSpans || jointFrame != nil) {
			result.FrameBlockingDiagnosis = tracequery.MeasureFrameBlockingDiagnosis(idx, q, result)
		}
		if lockedFrame && ctx != nil && ctx.AnalysisIR != nil && (q.View == "window_stats" || q.View == "frame_root_cause_bundle") {
			rm := &ctx.AnalysisIR.RequestModel
			selection := rm.NativeFrameSelection
			if selection != nil && selection.Pair != nil && q.PID == selection.AnalysisWindow.TID &&
				types.RuntimeArtifactComparisonPathEqual(p.Path, rm.RuntimeArtifactScopeProfile.Comparison.Current.Path, ctx.RepoRoot) {
				wideStart, wideEnd := selection.AnalysisWindow.Seconds()
				frameStart, frameEnd := selection.Pair.Current.Seconds()
				if q.TimeStart == wideStart && q.TimeEnd == wideEnd && (wideStart < frameStart || wideEnd > frameEnd) {
					result.FrameDelay = result.FrameDelaySections(frameStart, frameEnd)
				}
			}
		}
		logging.TraceTiming(timingCtx, "phase=view view=%q attachment=%q events=%d elapsed=%s", q.View, sourceID, len(idx.Events), time.Since(runStart))
		heapAlloc, heapSys, gcCount = traceQueryMemoryForLog()
		logging.Debug("[trace_query] phase=run_view view=%s path=%s done elapsed=%s evidence=%d caveats=%d heap_alloc_bytes=%d heap_sys_bytes=%d gc_count=%d", q.View, path, time.Since(runStart), len(result.EvidencePack), len(result.Caveats), heapAlloc, heapSys, gcCount)
		traceQueryAppendCallCaveats(&result, callCaveat)
		result.Caveats = append(result.Caveats, traceQueryObjectiveExactTokenCaveats(ctx, p, result)...)
		// RN-14b (§7.9): runnable-dominant anchor result + pinned user-focus
		// thread → soft next-step hint that reconnects the anchor to the focus
		// thread's wakeup chain (via_thread, RN-14a).
		if hint := traceQueryRunnableAnchorRecoveryHint(ctx, result); hint != "" {
			result.Caveats = append(result.Caveats, hint)
		}
		result = traceQueryPriorityResultForPublication(result)
		var frameSpans []types.TraceFrameSpanSample
		if q.CollectPairedFrameSpans {
			spanStart := time.Now()
			frameSpans = tracequery.CollectPairedFrameSpans(idx, q, result)
			if result.WindowStats != nil && !t.collectFrameLockWork {
				var total *float64
				if account := traceQueryTargetWindowStatesAccount(result); account != nil && account.TotalMs >= account.WindowMs-0.000001 {
					total = &account.RunningMs
				}
				result.WindowStats.FrameRunning = types.SummarizeFrameSpanRunning(frameSpans, total)
			}
			logging.TraceTiming(timingCtx, "phase=frame_spans view=%q attachment=%q spans=%d elapsed=%s", q.View, sourceID, len(frameSpans), time.Since(spanStart))
		}
		var lockWork []types.TraceLockWorkWindow
		if t.collectFrameLockWork && result.FrameRootCauseBundle != nil && result.ViewCancellation == nil {
			lockStart := time.Now()
			lockWork = tracequery.CollectFrameLockWork(idx, q, result.FrameRootCauseBundle)
			logging.TraceTiming(timingCtx, "phase=frame_lock_work view=%q attachment=%q windows=%d elapsed=%s", q.View, sourceID, len(lockWork), time.Since(lockStart))
		}
		storeStart := time.Now()
		payload, marshalFailure := traceQueryMarshalPayload(t.Name(), result)
		logging.TraceTiming(timingCtx, "phase=serialize view=%q attachment=%q bytes=%d elapsed=%s", q.View, sourceID, len(payload), time.Since(storeStart))
		if marshalFailure != nil {
			return *marshalFailure, nil
		}
		writeStart := time.Now()
		payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-result.json", string(payload))
		logging.TraceTiming(timingCtx, "phase=write_payload view=%q attachment=%q bytes=%d elapsed=%s", q.View, sourceID, len(payload), time.Since(writeStart))
		summaryStart := time.Now()
		summary := traceQuerySummary(result, p, sourceLabel, payloadRef)
		preview, rawRef := StoreBlob(ctx, t.Name(), summary)
		logging.TraceTiming(timingCtx, "phase=summary_and_blob view=%q attachment=%q elapsed=%s", q.View, sourceID, time.Since(summaryStart))
		if rawRef == "" {
			rawRef = payloadRef
		}
		logging.Debug("[trace_query] phase=store_result view=%s path=%s done elapsed=%s payload_ref=%s raw_ref=%s", q.View, path, time.Since(storeStart), payloadRef, rawRef)
		now := time.Now()
		observations := traceQueryTypedObservations(result, sourceLabel, payloadRef, rawRef, "", now, q)
		var review string
		if result.FrameRootCauseBundle != nil && result.ViewCancellation == nil {
			core := traceFrameBundleBusinessPreview(result, observations, payloadRef) + traceFrameBundleEvidencePreview(observations)
			preview = core + preview
			var coverage strings.Builder
			writeTraceFrameBundleCoverage(&coverage, result, p)
			review = coverage.String() + core + render.RenderFrameJointAnalysis(result.FrameJoint, "")
			if wait := traceQueryFrameWaitEvidence(result); wait != nil {
				review += render.RenderFrameWaitEvidence([]types.TraceFrameWaitEvidenceSide{{Source: sourceLabel, Wait: wait}}, "")
			}
		}
		if diagnosis := result.FrameBlockingDiagnosis; diagnosis != nil {
			blocking := render.RenderTraceBlockingDiagnosis(diagnosis, "", "")
			preview = blocking + preview
			// RenderFrameWaitEvidence already includes this diagnosis in the review.
		}
		if coverage, ok := traceQueryFullArtifactScopeCoverageObservation(result, p, sourceLabel, payloadRef, rawRef, now, q); ok {
			observations = append(observations, coverage)
		}
		return traceQuerySamplingTreeRepairResult(types.ToolResult{
			ToolName:                     t.Name(),
			Success:                      true,
			Summary:                      preview,
			RawRef:                       rawRef,
			Refinement:                   traceQueryRefinement(result, q, p, sourceLabel),
			Observations:                 observations,
			TraceQuerySourceRead:         traceQuerySourceReadCandidate(result),
			TraceQueryWindowReplay:       traceQueryIntervalNavigationCandidate(result),
			TraceFrameBundleCoveredViews: traceFrameBundleCoveredViews(result, p),
			TraceFrameBundleReview:       review,
			TraceFrameSpanSamples:        frameSpans,
			TraceFrameLockWork:           lockWork,
			TraceFrameWaitEvidence:       traceQueryFrameWaitEvidence(result),
			TraceFrameDelay:              result.FrameDelay,
			TraceStatistics:              traceQueryStatisticsCandidate(result),
			TraceBusinessSpanCandidates:  traceQueryBusinessSpanCandidates(p, result),
			TraceViewCancellation:        traceQueryToolViewCancellation(result),
			TraceEvidenceAuthority:       traceQueryEvidenceAuthorityWithSource(result, sourceLabel, payloadRef, rawRef, "", now, q),
			EnumerationAuthority:         traceQueryEnumerationAuthority(result),
			Timestamp:                    now,
		}, result, q), nil
	}
	memoParams := p
	nativeWindowScope, nativeReuse := t.pairWindowStatsSelector, "pair_native_result"
	if nativeWindowScope == "" && lockedFrame && sourceLabel == "path" && len(windowReplayParams) != 0 &&
		tracequery.CanonicalViewName(p.View) == "window_stats" && ctx.PipelineStage == types.StageExplore {
		if scope := workbenchWindowStatsMemoScope(ctx, p.Path); scope != "" {
			// An explicit path resolves identically with or without source="path".
			// Keep all other query, output and prepared-material inputs in the key.
			memoParams.Source = sourceLabel
			nativeWindowScope, nativeReuse = scope+"\x00"+material.GenerationCacheKey(), "workbench_native_result"
		}
	}
	if key, ok := traceQueryMemoKey(ctx, memoParams, path, sourceLabel, callCaveat); ok && !t.skipNativeMeasurementMemo {
		if t.collectFrameLockWork {
			key += "\x00frame-lock-work"
		}
		if rawRecordBinding != nil {
			// The same bundle opened without the original preparation must not
			// borrow cached original-byte references. This is a separate input
			// to the pure memo, not a model-visible selector or a new read.
			b := rawRecordBinding
			key += "\x00direct-raw-record\x00" + b.Source.Path + "\x00" + b.Source.SHA256 + "\x00" + b.Artifact.CacheToken()
		}
		if nativeWindowScope != "" {
			if generation := sourceRead.GenerationCacheKey(); generation != "" {
				nativeWindowMemoKey = key + "\x00" + generation + "\x00" + nativeWindowScope
				if cached, ok := ctx.Mutable.CurrentNativeTraceQueryMemo(tracePairWindowStatsMemo, nativeWindowMemoKey); ok {
					reuse, reusedNativeWindow = nativeReuse, true
					return cached, nil
				}
			}
			return runPureTraceQueryCore()
		}
		// Repeated frame ranking can replay its measured facts even if the
		// first read also published business navigation. The ordinary memo hit
		// never mints or re-publishes those read-bound navigation tokens.
		generation := sourceRead.GenerationCacheKey()
		reuseRankFacts := tracequery.CanonicalViewName(p.View) == "root_cause_rank" &&
			sourceLabel == "attached_trace" && material.SinglePhysicalSource() && generation != "" &&
			p.PID.Int() > 0 && p.TimeStart.Set() && p.TimeEnd.Set() &&
			window.RequestedEnd > window.RequestedStart && p.SpanName == "" &&
			p.LineStart.Int() == 0 && p.LineEnd.Int() == 0
		if reuseRankFacts {
			key += "\x00rank-source-generation\x00" + generation
		}
		return runPureToolMemoWithPolicy(ctx, t.Name(), key, runPureTraceQueryCore, func(result types.ToolResult) bool {
			if reuseRankFacts {
				return result.TraceViewCancellation == nil
			}
			return len(result.TraceBusinessSpanCandidates) == 0
		})
	}
	return runPureTraceQueryCore()
}

// traceQueryMemoKey mints the run-scoped pure-memo key for one trace_query
// call, or reports ok=false when the call must execute directly. Every
// ok=false lane is a PRECISE signal (typed escape lanes, §1.6):
//   - operator kill switch (pipeline_pure_tool_memo_enabled: false);
//   - no MutableState (direct callers without run state have no memo);
//   - the SUPP-CORE system supplement is in flight (its result face stays
//     byte-independent of the model lane);
//   - the run context is already dead (SUPP-CANCEL contract: a warm
//     repeat under a canceled/expired context must return the typed
//     cancellation partial, never a memoized success — pinned by
//     TestTraceQueryCancelModelLaneWarmIndexTypedPartial);
//   - os.Stat on the resolved artifact fails or names a directory (no
//     fingerprint ⇒ no purity claim);
//   - the effective params fail to re-marshal (cannot normalize ⇒ no claim).
//
// Key composition: sha256 over the strict-decoded, inheritance/adaptation-
// completed params after canonicalizing the EFFECTIVE platform/flavor hints
// and recording their provenance (so harmony_hitrace+harmony_hitrace and
// harmony+derived-harmony-hitrace share a key only when both resolve through
// the same typed source), the two TraceSecond window bounds' full fingerprints (TraceSecond
// has no exported fields, so the re-marshal alone would erase the window —
// deviation note in the design ledger 类2 §10), the resolved path + source
// label, the artifact's (size, mtime) stat fingerprint, AND the call's
// joined callCaveat (R6-0, round-6 sweep): the memoized core bakes the
// caveat into the published result via traceQueryAppendCallCaveats, and its
// targetCaveat component is a function of the PRE-inheritance params —
// an explicit-target call and a target-INHERITING call reach identical
// post-inheritance params but publish different target-provenance faces,
// so the caveat must be a key input or the two collide onto one entry.
// The purity premise (identical input ⇒ identical typed output) is
// pinned by DET-1.
func traceQueryMemoKey(ctx *types.BusContext, p traceQueryParams, path, sourceLabel, callCaveat string) (string, bool) {
	// Consuming an instance reference requires a current native read. The
	// result policy above handles producers of business navigation candidates.
	if p.BusinessSpanRef != "" {
		return "", false
	}
	if !PureToolMemoEnabled() {
		return "", false
	}
	if ctx == nil || ctx.Mutable == nil {
		return "", false
	}
	if ctx.Mutable.SystemTraceSupplementInProgress() {
		return "", false
	}
	if contextFromBus(ctx).Err() != nil {
		return "", false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", false
	}
	// B1108 (2026-08-18): platform and trace-flavor are enum-style aliases,
	// and an explicit platform also deterministically supplies its flavor.
	// Hashing their raw spellings made semantically identical read-only calls
	// rebuild the same index in separate explorer lanes.  Canonicalize exactly
	// the values consumed by traceQueryBuildQuery, but retain their typed source:
	// tool_param and attached_source can produce different confidence/caveat
	// faces and therefore must never collide.  Every capacity/filter/window
	// field remains in p unchanged; in particular explicit wakeup budgets do not
	// collapse onto engine defaults.
	platform, platformSource := tracePlatformHintForQuery(ctx, p, sourceLabel, path)
	flavor, flavorSource := traceFlavorHintForQuery(ctx, p, sourceLabel, path, platform, platformSource)
	memoParams := p
	// Empty target_scope and explicit thread are the same validated engine
	// contract: normalizeQuery defaults the former to thread.  Keep process
	// distinct; it changes target membership and is never inferred here.
	if strings.TrimSpace(memoParams.TargetScope) == "" {
		memoParams.TargetScope = tracequery.TargetScopeThread
	}
	memoParams.Platform = string(platform)
	memoParams.TraceFlavor = string(flavor)
	paramsJSON, err := json.Marshal(memoParams)
	if err != nil {
		return "", false
	}
	h := sha256.New()
	for _, part := range [][]byte{
		paramsJSON,
		[]byte(traceSecondMemoFingerprint(p.TimeStart)),
		[]byte(traceSecondMemoFingerprint(p.TimeEnd)),
		[]byte(path),
		[]byte(sourceLabel),
		[]byte(platformSource),
		[]byte(flavorSource),
		[]byte(strconv.FormatInt(info.Size(), 10)),
		[]byte(strconv.FormatInt(info.ModTime().UnixNano(), 10)),
		[]byte(callCaveat),
	} {
		h.Write(part)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

// traceSecondMemoFingerprint captures the full observable identity of one
// TraceSecond param: set flag, verbatim raw spelling, and the exact float
// bits of the normalized seconds. The type's unit/precision internals are
// pure functions of the raw spelling, so this triple fingerprints all
// engine-visible behavior (window value + lookup tolerance derivation).
func traceSecondMemoFingerprint(ts TraceSecond) string {
	return fmt.Sprintf("set=%t raw=%q bits=%x", ts.Set(), ts.Raw(), math.Float64bits(ts.Seconds()))
}

func traceQueryInputAdmissionFailure(path string, err error) types.ToolResult {
	now := time.Now()
	var admission *tracequery.TraceInputAdmissionError
	if !errors.As(err, &admission) {
		reason := "trace source could not be safely admitted"
		if err != nil && strings.TrimSpace(err.Error()) != "" {
			reason = err.Error()
		}
		admission = &tracequery.TraceInputAdmissionError{
			Code:   tracequery.TraceInputAdmissionCodeSourceUnavailable,
			Path:   strings.TrimSpace(path),
			Reason: reason,
		}
	}
	metadata := map[string]string{
		"status": types.ToolRepairStatusActionRequired,
		"path":   admission.Path,
		"reason": admission.Reason,
		"stage":  types.ToolRepairStageTraceInputAdmission,
	}
	if admission.Code == tracequery.TraceInputAdmissionCodeConversionRequired {
		metadata["command"] = "codrax trace convert --input <binary-trace-path>"
		if strings.TrimSpace(admission.Path) != "" {
			if argvJSON, marshalErr := json.Marshal([]string{"codrax", "trace", "convert", "--input", admission.Path}); marshalErr == nil {
				// Structured argv is safe for programmatic launch and keeps the raw
				// path out of a copyable shell command. Never parse this field as a
				// shell string.
				metadata["argv_json"] = string(argvJSON)
			}
		}
	}
	return types.ToolResult{
		ToolName: "trace_query",
		Success:  false,
		Summary:  admission.Error(),
		Repair: &types.ToolRepair{
			Code:     admission.Code,
			Hint:     admission.Error(),
			Fields:   []string{"path"},
			Metadata: metadata,
		},
		Timestamp: now,
	}
}

// traceQueryValidateAttachedInputBeforeMaterialization closes the one tool-side
// exception to the physical-file admission gate: a direct BusContext caller
// can provide AttachedHitrace without passing cmd/repl or Orchestrator.Run.
// Validate the immutable payload before source compatibility is allowed to
// persist it as attached_trace.txt. Ordinary explicit source=path calls do not
// inspect an unrelated sticky attachment.
func traceQueryValidateAttachedInputBeforeMaterialization(ctx *types.BusContext, p traceQueryParams) error {
	if ctx == nil || !traceQueryCallMayMaterializeAttached(ctx, p) {
		return nil
	}
	if ctx.AttachedTraceMaterial != nil {
		return traceQueryPreparedMaterialError(ctx.AttachedTraceMaterial.Validate(contextFromBus(ctx), ctx.AttachedHitrace))
	}
	if strings.TrimSpace(ctx.AttachedHitrace) == "" {
		return nil
	}
	if strings.TrimSpace(ctx.WorkDir) != "" {
		blob := filepath.Join(ctx.WorkDir, promptctx.AttachedTraceBlobName)
		if _, err := os.Stat(blob); err == nil {
			// resolveAttachedTraceQueryPath gives the existing physical blob
			// precedence; the stale in-memory payload is not consumed.
			return nil
		}
	}
	issue := attachment.CheckTextString(attachment.KindTrace, "", ctx.AttachedHitrace, false)
	if issue == nil {
		return nil
	}
	return &tracequery.TraceInputAdmissionError{
		Code:   tracequery.TraceInputAdmissionCodeForReason(issue.Reason),
		Reason: issue.Reason,
	}
}

func traceQueryCallMayMaterializeAttached(ctx *types.BusContext, p traceQueryParams) bool {
	path := strings.TrimSpace(p.Path)
	source := strings.TrimSpace(p.Source)
	if source == "attached_trace" {
		return true
	}
	if source != "" && source != "path" {
		return false
	}
	return traceQueryPathDefaultsToAttachedTrace(ctx, path)
}

// traceQueryToolViewCancellation mirrors the engine's typed in-view
// cooperative-cancellation record onto the ToolResult (SUPP-CANCEL,
// 2026-07-14) so system callers read a precise signal instead of parsing the
// Summary. nil in, nil out — the untriggered path stays byte-identical.
func traceQueryToolViewCancellation(result tracequery.Result) *types.TraceViewCancellation {
	vc := result.ViewCancellation
	if vc == nil {
		return nil
	}
	return &types.TraceViewCancellation{
		View:           vc.View,
		Reason:         vc.Reason,
		ScannedUnits:   vc.ScannedUnits,
		DiscardedFaces: append([]string(nil), vc.DiscardedFaces...),
	}
}

func traceQueryEvidenceAuthority(result tracequery.Result) *types.TraceEvidenceAuthority {
	if strings.TrimSpace(result.View) == "" {
		return nil
	}
	authority := &types.TraceEvidenceAuthority{
		View:               result.View,
		PrioritySemantics:  result.PrioritySemantics,
		SchedulerSemantics: "prev_state=S proves a sleeping/blocking transition, not preemption or voluntary yield; only R/R+ supports a still-runnable preemption candidate, and running-slice count is not wakeup count",
	}
	authority.FrequencyTransitionEventCount, authority.FrequencyClockSetRateEventCount, authority.FrequencyTypedSupplyEvidence =
		traceQueryFrequencyEvidenceAuthority(result)
	authority.FrequencyLimitWitnesses = traceQueryFrequencyLimitAuthorities(result)
	traceQueryApplyFrequencyPolicyLimitSemantics(authority)
	if authority.FrequencyTransitionEventCount > 0 || authority.FrequencyClockSetRateEventCount > 0 {
		authority.FrequencyTransitionAuthority = "background_only"
		if len(authority.FrequencyTypedSupplyEvidence) == 0 {
			authority.FrequencySupplyConclusion = "unproven_from_transition_count"
		} else {
			authority.FrequencySupplyConclusion = "bounded_by_typed_supply_evidence"
		}
	}
	for _, suppression := range result.LifecycleSuppressions {
		authority.LifecycleBoundaries = append(authority.LifecycleBoundaries, types.TraceLifecycleBoundaryAuthority{
			ConflictTID:          suppression.ConflictTID,
			Signal:               suppression.Signal,
			BoundaryLine:         suppression.BoundaryLine,
			BoundaryTs:           suppression.BoundaryTs,
			Scope:                suppression.Scope,
			AffectsTarget:        suppression.AffectsTarget,
			AffectedLanes:        append([]string(nil), suppression.AffectedLanes...),
			PreservedLanes:       append([]string(nil), suppression.PreservedLanes...),
			CandidateSelectors:   append([]string(nil), suppression.CandidateSelectors...),
			SuggestedQueries:     append([]string(nil), suppression.SuggestedQueries...),
			FrameOwnershipStatus: suppression.FrameOwnershipStatus,
		})
	}

	frameRelevant := false
	switch tracequery.CanonicalViewName(result.View) {
	case "frame_window", "render_pipeline", "frame_timeline", "frame_flow", "frame_root_cause_bundle", "recipe":
		frameRelevant = true
	}
	if result.FrameTimeline != nil {
		authority.FrameItemCount += len(result.FrameTimeline.Items)
		authority.FrameFlowEdgeCount += len(result.FrameTimeline.Flows)
		for _, edge := range result.FrameTimeline.Flows {
			if edge.CausalityConclusion == tracequery.FrameFlowCausalityUnproven {
				authority.FrameFlowRelationAuthority = tracequery.FrameFlowRelationTemporalSequence
				authority.FrameFlowCausalConclusion = tracequery.FrameFlowCausalityUnproven
			}
		}
	}
	if result.FramePipeline != nil && authority.FrameItemCount == 0 {
		authority.FrameItemCount += len(result.FramePipeline.Items)
	}
	if bundle := result.FrameRootCauseBundle; bundle != nil {
		frameRelevant = true
		if bundle.FrameTimeline != nil {
			authority.FrameItemCount = max(authority.FrameItemCount, len(bundle.FrameTimeline.Items))
		}
	}
	if frameRelevant {
		authority.FrameEvidenceStatus = "absent"
		if authority.FrameItemCount > 0 {
			authority.FrameEvidenceStatus = "present"
		} else if traceQueryResultHasAuthorityWithdrawal(result) {
			authority.FrameEvidenceStatus = "unavailable"
		}
	}

	authority.TypedCausalRowCount = traceQueryTypedCausalRowCount(result)
	causalView := false
	switch tracequery.CanonicalViewName(result.View) {
	case "wakeup_chain", "root_cause_rank", "frame_root_cause_bundle", "recipe", "evidence_pack":
		causalView = true
	}
	if authority.FrameFlowCausalConclusion == tracequery.FrameFlowCausalityUnproven ||
		(frameRelevant && authority.FrameEvidenceStatus != "present") ||
		(causalView && authority.TypedCausalRowCount == 0) {
		authority.CausalConclusion = "unproven"
	} else if authority.TypedCausalRowCount > 0 {
		authority.CausalConclusion = "bounded_by_typed_rows"
	}
	return authority
}

func traceQueryApplyFrequencyPolicyLimitSemantics(authority *types.TraceEvidenceAuthority) {
	if authority == nil || len(authority.FrequencyLimitWitnesses) == 0 {
		return
	}
	authority.FrequencyPolicyLimitStatus = "present"
	authority.FrequencyLimitBindingCaliber = "limit_row_proves_ceiling_presence;binding_impact_requires_separate_overlap_or_supply_evidence"
}

// The source-aware factory is called only at publication, when the actual
// result receipt and effective query are both available. The summary-only
// factory above deliberately cannot mint a source credential.
func traceQueryEvidenceAuthorityWithSource(result tracequery.Result, sourceLabel, payloadRef, rawRef, idScope string, observedAt time.Time, q tracequery.Query) *types.TraceEvidenceAuthority {
	authority := traceQueryEvidenceAuthority(result)
	if authority == nil {
		return nil
	}
	ref := traceQueryObservationSourceRef(result, sourceLabel, payloadRef, rawRef)
	ref.QueryScopeID = traceQueryPublicationScope(result, payloadRef, rawRef, idScope, q)
	for i := range authority.FrequencyLimitWitnesses {
		// Each witness owns its source value. Never add provenance by mutating
		// a result already stored in memo, dispatch, or the Turn A snapshot.
		source := ref
		authority.FrequencyLimitWitnesses[i].SourceRef = &source
		authority.FrequencyLimitWitnesses[i].ObservedAt = observedAt.Format("2006-01-02T15:04:05Z07:00")
	}
	return authority
}

// The complete submitted query distinguishes filters even when two executions
// publish identical content-addressed results in the same second. JSON excludes
// the engine's private cancellation/instrumentation plumbing. Query line filters
// are not the index's scan/cache bounds. This namespace also owns freshly
// published observation IDs: equal result bytes do not mean equal queries.
// The full payload/raw locator remains in SourceRef, not just its basename.
func traceQueryPublicationScope(result tracequery.Result, payloadRef, rawRef, idScope string, q tracequery.Query) string {
	encoded, err := json.Marshal(q)
	if err != nil {
		return ""
	}
	queryDigest := sha256.Sum256(encoded)
	scope := traceQueryObservationScope(result, payloadRef, rawRef)
	if strings.TrimSpace(idScope) != "" {
		scope += ":" + strings.TrimSpace(idScope)
	}
	return fmt.Sprintf("%s:query=%x:query_lines=%d..%d", scope, queryDigest, q.LineStart, q.LineEnd)
}

// All sibling publications must mint their coordinates from the same parent
// receipt. Row-specific provenance may be decorated later, but cannot repair
// a coordinate hashed before the query's target/window/line scope was stamped.
func traceQueryObservationPublicationSource(result tracequery.Result, sourceLabel, payloadRef, rawRef, idScope string, query ...tracequery.Query) types.ObservationSourceRef {
	ref := traceQueryObservationSourceRef(result, sourceLabel, payloadRef, rawRef)
	if len(query) > 0 {
		ref.QueryScopeID = traceQueryPublicationScope(result, payloadRef, rawRef, idScope, query[0])
		traceQueryStampParentQuerySource(&ref, result, query[0])
	}
	return ref
}

// Observation coordinates are opaque, bounded lookup keys, not a second copy
// of the full source/query receipt. Hash the minting receipt (including its
// complete query namespace and source owner) without truncation. Per-row
// physical clock/provenance enrichment remains separate; the final full
// receipt stays on the record. Equal display bytes never merge authority.
// Query-less legacy publications keep their existing result-only coordinates.
func traceQueryObservationPublicationScope(ref types.ObservationSourceRef) string {
	if strings.TrimSpace(ref.QueryScopeID) == "" {
		return ""
	}
	encoded, err := json.Marshal(ref)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return fmt.Sprintf("publication-%x", digest)
}

// The effective measured result owns its analysis ruler; a recursive leaf's
// span must not impersonate that parent query. Event search is a lookup, not
// a continuous measurement: its Result endpoints may be the emitted-member
// envelope or index defaults. Its precise (inclusive/one-sided/line) selector
// remains in EventSearchCoverage.ScanScope, including lookup tolerance. Even
// explicit lookup bounds must not acquire a half-open metric denominator.
func traceQueryStampParentQuerySource(ref *types.ObservationSourceRef, result tracequery.Result, q tracequery.Query) {
	if ref == nil || ref.QueryScopeID == "" {
		return
	}
	if tracequery.CanonicalViewName(result.View) == "event_search" {
		ref.QueryWindowKnown = false
		ref.QueryWindowStartTs, ref.QueryWindowEndTs = 0, 0
	} else if !math.IsInf(result.TimeStart, 0) && !math.IsInf(result.TimeEnd, 0) &&
		types.TraceCausalProjectionWindowPresent(result.TimeStart, result.TimeEnd) {
		ref.QueryWindowKnown = true
		ref.QueryWindowStartTs, ref.QueryWindowEndTs = result.TimeStart, result.TimeEnd
	}
	ref.QueryTargetPID, ref.QueryTargetThread = q.PID, q.Thread
	ref.QueryLineRangeKnown = true
	ref.QueryLineStart, ref.QueryLineEnd = q.LineStart, q.LineEnd
	ref.QueryTargetScope = strings.TrimSpace(q.TargetScope)
	if ref.QueryTargetScope == "" {
		ref.QueryTargetScope = "thread"
	}
}

func traceQueryFrequencyLimitAuthorities(result tracequery.Result) []types.TraceFrequencyLimitAuthority {
	if result.WindowStats == nil {
		return nil
	}
	out := make([]types.TraceFrequencyLimitAuthority, 0, len(result.WindowStats.CPUFrequencyLimits))
	for _, limit := range result.WindowStats.CPUFrequencyLimits {
		// CPUFrequencyLimits is already the engine's strict in-window,
		// pair-atomic policy-limit face. Require its concrete witness fields
		// again at the authority boundary so a display zero can never mint a
		// direct policy-limit claim.
		if !traceQueryFrequencyLimitValid(limit) {
			continue
		}
		out = append(out, types.TraceFrequencyLimitAuthority{
			CPU:             limit.CPU,
			MinFrequencyKHz: limit.MinFrequency,
			MaxFrequencyKHz: limit.MaxFrequency,
			LimitRowCount:   limit.Count,
			WitnessLine:     limit.Line,
			WitnessTs:       limit.Ts,
			WindowStartTs:   result.TimeStart,
			WindowEndTs:     result.TimeEnd,
			Authority:       "direct_in_window_policy_limit",
		})
	}
	return out
}

func traceQueryFrequencyLimitValid(limit tracequery.CPUFrequencyLimit) bool {
	return limit.CPU >= 0 && limit.MaxFrequency > 0 && limit.Count > 0 && limit.Line > 0
}

func traceQueryFrequencyEvidenceAuthority(result tracequery.Result) (int, int, []string) {
	frequencyRowCount := 0
	clockSetRateCount := 0
	evidence := map[string]bool{}
	addStats := func(stats *tracequery.WindowStats) {
		if stats == nil {
			return
		}
		frequencyRowCount = max(frequencyRowCount, stats.CPUFrequencySampleRowCount)
		clockSetRateCount = max(clockSetRateCount, stats.ClockSetRateEventCount)
		if supply := stats.SupplyPressureSummary; supply != nil {
			clockSetRateCount = max(clockSetRateCount, supply.ClockSetRateCount)
			if len(supply.LowFrequencyCPUs) > 0 {
				evidence["frequency_residency_low_frequency"] = true
			}
		}
		hasDirectLimit := false
		for _, limit := range stats.CPUFrequencyLimits {
			if traceQueryFrequencyLimitValid(limit) {
				hasDirectLimit = true
				break
			}
		}
		if hasDirectLimit {
			evidence["direct_in_window_policy_limit"] = true
		}
		if len(stats.ClusterFrequencyCeilings) > 0 {
			evidence["cluster_frequency_ceiling"] = true
		}
		if hasDirectLimit || len(stats.ClusterFrequencyCeilings) > 0 {
			evidence["frequency_limit_or_cluster_ceiling"] = true
		}
		if balance := stats.ComputeSupplyBalance; balance != nil && balance.LowFrequencyLossMs > 0 {
			evidence["compute_supply_low_frequency_deficit"] = true
		}
	}
	addRank := func(rank *tracequery.RootCauseRankResult) {
		if rank == nil {
			return
		}
		for _, item := range rank.Items {
			if item.EffectiveImpactMs <= 0 && item.CumulativeImpactMs <= 0 {
				continue
			}
			switch item.Type {
			case "low_frequency":
				evidence["ranked_frequency_supply_evidence"] = true
			case "compute_supply", "cpu_affinity_or_cpuset":
				evidence["ranked_cap_or_supply_deficit"] = true
			}
		}
	}
	addStats(result.WindowStats)
	addRank(result.RootCauseRank)
	if census := result.CPUFrequencyCensus; census != nil {
		frequencyRowCount = max(frequencyRowCount, census.MatchedFrequencyRows)
	}
	eventFrequencyRows := 0
	eventClockSetRateRows := 0
	for _, view := range result.Events {
		switch {
		case tracequery.IsPerCPUFrequencySample(view.Event):
			eventFrequencyRows++
		case (view.Type == tracequery.EventClockSetRate || view.Event.Name == "clock_set_rate") &&
			!view.Event.CPUInputInvalid && view.Event.Frequency >= 0 && view.Event.ClockName != "":
			eventClockSetRateRows++
		}
	}
	frequencyRowCount = max(frequencyRowCount, eventFrequencyRows)
	clockSetRateCount = max(clockSetRateCount, eventClockSetRateRows)
	if bundle := result.FrameRootCauseBundle; bundle != nil {
		addRank(bundle.RootCauseRank)
		if supply := bundle.SupplyPressureSummary; supply != nil {
			clockSetRateCount = max(clockSetRateCount, supply.ClockSetRateCount)
			if len(supply.LowFrequencyCPUs) > 0 {
				evidence["frequency_residency_low_frequency"] = true
			}
		}
	}
	out := make([]string, 0, len(evidence))
	for token := range evidence {
		out = append(out, token)
	}
	sort.Strings(out)
	return frequencyRowCount, clockSetRateCount, out
}

func traceQueryEnumerationAuthority(result tracequery.Result) *types.ToolEnumerationAuthority {
	authority := &types.ToolEnumerationAuthority{Status: "complete"}
	compactions := traceQueryResultEnumerationCompactions(result)
	if len(compactions) == 0 {
		return authority
	}
	authority.Status = "incomplete"
	seen := map[types.ToolEnumerationBoundary]bool{}
	for _, compaction := range compactions {
		boundary := types.ToolEnumerationBoundary{
			Scope:      strings.TrimSpace(compaction.View),
			Dimension:  strings.TrimSpace(compaction.Dimension),
			Emitted:    compaction.Emitted,
			Total:      compaction.Total,
			TotalKnown: compaction.Total > 0,
			Reason:     "result_compacted",
		}
		if seen[boundary] {
			continue
		}
		seen[boundary] = true
		authority.Boundaries = append(authority.Boundaries, boundary)
	}
	sort.Slice(authority.Boundaries, func(i, j int) bool {
		a, b := authority.Boundaries[i], authority.Boundaries[j]
		if a.Scope != b.Scope {
			return a.Scope < b.Scope
		}
		if a.Dimension != b.Dimension {
			return a.Dimension < b.Dimension
		}
		if a.Emitted != b.Emitted {
			return a.Emitted < b.Emitted
		}
		return a.Total < b.Total
	})
	return authority
}

func traceQueryResultHasAuthorityWithdrawal(result tracequery.Result) bool {
	typedLifecycle := len(result.LifecycleSuppressions) > 0
	for _, suppression := range result.LifecycleSuppressions {
		if suppression.AffectsTarget ||
			strings.TrimSpace(suppression.FrameOwnershipStatus) == "unavailable" {
			return true
		}
	}
	caveats := append([]string(nil), result.Caveats...)
	if result.FramePipeline != nil {
		caveats = append(caveats, result.FramePipeline.Caveats...)
	}
	if result.FrameTimeline != nil {
		caveats = append(caveats, result.FrameTimeline.Caveats...)
	}
	if result.FrameRootCauseBundle != nil {
		caveats = append(caveats, result.FrameRootCauseBundle.Caveats...)
	}
	for _, caveat := range caveats {
		lower := strings.ToLower(caveat)
		if strings.Contains(lower, "lifecycle_audit_truncated") {
			return true
		}
		if typedLifecycle {
			// NW2-03b (NG-2, §13.4): with the typed suppression roster in
			// hand, withdrawal single-sources to the roster verdict (checked
			// above), the truncation token, and the TARGET-specific fail-close
			// word. The generic fail_closed substring arm let resource/pairing
			// tokens (thread_identity_resource_fail_closed 等) flip an
			// honestly absent frame face to "unavailable" past the roster's
			// affects_target=false verdict.
			if strings.Contains(lower, "thread_identity_target_fail_closed") {
				return true
			}
			continue
		}
		if strings.Contains(lower, "fail_closed") ||
			strings.Contains(lower, "thread_incarnation_conflict") ||
			strings.Contains(lower, "thread_identity_fail_closed") {
			return true
		}
	}
	return false
}

func traceQueryTypedCausalRowCount(result tracequery.Result) int {
	countRank := func(rank *tracequery.RootCauseRankResult) int {
		if rank == nil {
			return 0
		}
		n := 0
		for _, item := range rank.Items {
			if item.Rank > 0 {
				n++
			}
		}
		return n
	}
	countChain := func(chain *tracequery.ChainResult) int {
		if chain == nil {
			return 0
		}
		return len(chain.Edges) + len(chain.CausalImpacts) + len(chain.AggregatedImpacts)
	}
	n := countRank(result.RootCauseRank) + countChain(result.WakeupChain)
	if bundle := result.FrameRootCauseBundle; bundle != nil {
		n += countRank(bundle.RootCauseRank) + countChain(bundle.WakeupChain)
	}
	return n
}

// traceQueryChainTargetRunnableDominant reports whether the chain target's
// own (depth-0) causal-impact state totals are runnable-dominant — the typed
// dominant_state==runnable condition of RN-14b (§7.9). Sums are the same
// per-state totals dominantCausalImpactState reads; runnable must strictly
// exceed every other state.
func traceQueryChainTargetRunnableDominant(chain *tracequery.ChainResult) bool {
	if chain == nil || chain.Target.PID <= 0 {
		return false
	}
	var running, runnable, sleep, dState, ioWait float64
	found := false
	for _, impact := range chain.CausalImpacts {
		if impact.ChainDepth != 0 || impact.Thread.PID != chain.Target.PID {
			continue
		}
		found = true
		running += impact.RunningMs
		runnable += impact.RunnableMs
		sleep += impact.SleepMs
		dState += impact.DStateMs
		ioWait += impact.IOWaitMs
	}
	if !found || runnable <= 0 {
		return false
	}
	return runnable > running && runnable > sleep && runnable > dState && runnable > ioWait
}

// traceQueryRunnableAnchorRecoveryHint is the RN-14b (§7.9) chain-recovery
// hint: when a wakeup_chain / root_cause_rank result's target is
// runnable-dominant (typed depth-0 state totals), an analyzer-pinned
// user-focus thread exists (typed RuntimeTargets lane, H4 channel), and the
// focus differs from the queried target (pid integer comparison), the result
// tail suggests connecting the runnable anchor to the user-focus thread's
// wakeup chain via the RN-14a via_thread parameter. Soft guidance only —
// nothing is gated on it, and any missing/ambiguous input keeps it silent.
func traceQueryRunnableAnchorRecoveryHint(ctx *types.BusContext, result tracequery.Result) string {
	switch tracequery.CanonicalViewName(result.View) {
	case "wakeup_chain", "root_cause_rank":
	default:
		return ""
	}
	if result.WakeupChain == nil || !traceQueryChainTargetRunnableDominant(result.WakeupChain) {
		return ""
	}
	focusPID, ok := analyzerPinnedFocusThreadPID(ctx)
	if !ok {
		return ""
	}
	targetPID := result.WakeupChain.Target.PID
	if targetPID <= 0 || focusPID == targetPID {
		return ""
	}
	return fmt.Sprintf("next: view=wakeup_chain pid=%d via_thread=%d — connect the runnable anchor to the user-focus thread's wakeup chain", focusPID, targetPID)
}

func traceQueryAppendCallCaveats(result *tracequery.Result, timeCaveat string) {
	if result == nil {
		return
	}
	if timeCaveat != "" {
		result.Caveats = append(result.Caveats, timeCaveat)
	}
}

// traceQueryMarshalPayload fail-closes every trace_query publication before a
// blob is created. encoding/json rejects NaN and infinities; propagating that
// failure as a typed tool result prevents an empty payload reference from
// masquerading as a successful deterministic query.
func traceQueryMarshalPayload(toolName string, value any) ([]byte, *types.ToolResult) {
	// Defense in depth for direct/test callers. Production lanes normalize a
	// Result once before all four publication consumers, but a raw Result must
	// never regain an advisory priority claim merely by calling the serializer.
	switch typed := value.(type) {
	case tracequery.Result:
		value = traceQueryPriorityResultForPublication(typed)
	case *tracequery.Result:
		if typed != nil {
			published := traceQueryPriorityResultForPublication(*typed)
			value = &published
		}
	}
	payload, err := json.MarshalIndent(value, "", "  ")
	if err == nil {
		return payload, nil
	}
	return nil, &types.ToolResult{
		ToolName:  toolName,
		Success:   false,
		Summary:   fmt.Sprintf("trace_query failed to serialize result: %v", err),
		Timestamp: time.Now(),
	}
}

func (t *TraceQuery) traceQueryIndexLimitResult(ctx *types.BusContext, p traceQueryParams, path, sourceLabel string, err error) (types.ToolResult, bool) {
	var limitErr *tracequery.IndexEventLimitError
	if !errors.As(err, &limitErr) {
		return types.ToolResult{}, false
	}
	summary := traceQueryIndexLimitSummary(path, sourceLabel, p, limitErr)
	q := traceQueryBuildQuery(ctx, p, sourceLabel, path, p.TimeStart.Seconds(), p.TimeEnd.Seconds())
	started := time.Now()
	cluster, clusterErr := tracequery.StreamStateCluster(contextFromBus(ctx), path, q, tracequery.StreamStateClusterDefaultMax)
	logging.TraceTiming(contextFromBus(ctx), "phase=view view=%q execution=stream_state_cluster_fallback success=%t elapsed=%s",
		p.View, clusterErr == nil && cluster.WindowStats != nil, time.Since(started))
	if clusterErr == nil && cluster.WindowStats != nil {
		cluster.Caveats = append([]string{
			fmt.Sprintf("index_event_limit_fallback=true; original_view=%s parsed_events=%d max_events=%d%s",
				sanitizeForBanner(firstNonEmptyTraceString(p.View, "window_stats")), limitErr.Events, limitErr.MaxEvents,
				sanitizeForBanner(limitErr.RecoveryParams())),
		}, cluster.Caveats...)
		cluster = traceQueryPriorityResultForPublication(cluster)
		serializeStarted := time.Now()
		payload, marshalFailure := traceQueryMarshalPayload(t.Name(), cluster)
		logging.TraceTiming(contextFromBus(ctx), "phase=serialize view=%q execution=stream_state_cluster_fallback bytes=%d elapsed=%s",
			p.View, len(payload), time.Since(serializeStarted))
		if marshalFailure != nil {
			return *marshalFailure, true
		}
		writeStarted := time.Now()
		payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-state-cluster.json", string(payload))
		logging.TraceTiming(contextFromBus(ctx), "phase=write_payload view=%q execution=stream_state_cluster_fallback bytes=%d elapsed=%s",
			p.View, len(payload), time.Since(writeStarted))
		summaryStarted := time.Now()
		summary += "\n" + traceQuerySummary(cluster, p, sourceLabel, payloadRef)
		preview, rawRef := StoreBlob(ctx, t.Name(), summary)
		logging.TraceTiming(contextFromBus(ctx), "phase=summary_and_blob view=%q execution=stream_state_cluster_fallback elapsed=%s",
			p.View, time.Since(summaryStarted))
		if rawRef == "" {
			rawRef = payloadRef
		}
		now := time.Now()
		return types.ToolResult{
			ToolName:             t.Name(),
			Success:              true,
			Summary:              preview,
			RawRef:               rawRef,
			Refinement:           traceQueryIndexLimitRefinement(ctx, p, sourceLabel, path),
			Observations:         traceQueryTypedObservations(cluster, sourceLabel, payloadRef, rawRef, "stream_state_cluster", now, q),
			TraceQuerySourceRead: traceQuerySourceReadCandidate(cluster),
			Timestamp:            now,
		}, true
	} else if clusterErr != nil {
		summary += fmt.Sprintf("stream_state_cluster_unavailable=%s\n", sanitizeForBanner(clusterErr.Error()))
	}
	preview, rawRef := StoreBlob(ctx, t.Name(), summary)
	now := time.Now()
	return types.ToolResult{
		ToolName:   t.Name(),
		Success:    true,
		Summary:    preview,
		RawRef:     rawRef,
		Refinement: traceQueryIndexLimitRefinement(ctx, p, sourceLabel, path),
		Timestamp:  now,
	}, true
}

func traceQueryIndexLimitSummary(path, sourceLabel string, p traceQueryParams, limitErr *tracequery.IndexEventLimitError) string {
	view := firstNonEmptyTraceString(p.View, "window_stats")
	var b strings.Builder
	fmt.Fprintf(&b, "[trace_query params: view=%s source=%s path=%s origin=runtime_artifact artifact_id=%s artifact_kind=trace mode=index_event_limit thread=%s pid=%s pattern=%s span_name=%s platform=%s trace_flavor=%s]\n",
		sanitizeForBanner(view),
		sourceLabel,
		sanitizeForBanner(path),
		traceQueryArtifactID(sourceLabel),
		sanitizeForBanner(p.Thread),
		positiveIntBannerValue(p.PID.Int()),
		sanitizeForBanner(p.Pattern),
		sanitizeForBanner(p.SpanName),
		sanitizeForBanner(p.Platform),
		sanitizeForBanner(p.TraceFlavor),
	)
	b.WriteString("# Trace Query: selected window too dense\n\n")
	fmt.Fprintf(&b, "guard=index_event_limit parsed_events=%d max_events=%d line=%d scanned_lines=%d windowed=%t\n",
		limitErr.Events, limitErr.MaxEvents, limitErr.Line, limitErr.ScannedLines, limitErr.Windowed)
	fmt.Fprintf(&b, "index_window=time %.6f..%.6f seconds lines %d..%d parsed_time=%.6f..%.6f\n",
		limitErr.IndexTimeStart, limitErr.IndexTimeEnd, limitErr.IndexLineStart, limitErr.IndexLineEnd, limitErr.FirstTs, limitErr.LastTs)
	b.WriteString("meaning=trace_query stopped before growing the in-memory Event index further; this is an OOM guard, not evidence that the trace/ftrace format is unsupported.\n")
	// CMP-8/CMP-10 (§7.1/§7.4): the runnable branch leads with the occupancy
	// side — top occupiers + compute-supply balance answer "who ate the CPU /
	// was capacity actually short" before the wait-side views.
	b.WriteString("state_first_hint=before shrinking into arbitrary micro-windows, use the stream_state_cluster/window_stats rows below to identify the target thread's dominant and secondary states, then drill down by state family: sleep->wakeup_chain, runnable->window_stats occupancy first (cpu_occupancy top occupiers + compute_supply_balance), then scheduler_latency/root_cause_rank with same CPU competitors, running->perf/compute-supply/semantic span work, D-state/IO->critical_blocking/window_stats IO resources.\n")
	// audit #55: when the failed request window ALREADY sits at or below the
	// preferred coverage band, "split toward 80-150ms" is self-referential —
	// the window that just hit the budget IS that size, so time splitting is
	// not the lever. Precise signal: the typed request-window duration only.
	// Non-time-splitting levers (pid/thread, event_types, line windows) take
	// the sentence instead; unset/longer windows keep the historical text.
	if duration := traceQueryParamWindowDurationSeconds(p); duration > 0 && duration <= traceQueryPreferredCoverageWindowMaxSeconds {
		fmt.Fprintf(&b, "next_call_hint=do not retry the same heavy view with the same dense scope. The requested window already spans %.0fms — at or below the preferred %.0f-%.0fms coverage band — so splitting the time window further is not the lever here: narrow by pid=<target pid> or thread, split by one event type family per call via event_types, or add line_start/line_end from a prior event_search/span_window result before rerunning the heavy view. Shrink below %.0fms only as a local micro-probe and do not extrapolate it to the broader requested period.\n",
			duration*1000,
			traceQueryPreferredCoverageWindowMinSeconds*1000,
			traceQueryPreferredCoverageWindowMaxSeconds*1000,
			traceQueryMicroWindowProbeSeconds*1000)
	} else {
		fmt.Fprintf(&b, "next_call_hint=do not retry the same heavy view with the same dense scope. Split toward %.0f-%.0fms coverage windows for jank/stall root-cause views, add line_start/line_end from a prior event_search/span_window result, or first run event_search with exact timestamp/span/event_types filters to locate a tighter line window. Shrink below %.0fms only as a local micro-probe and do not extrapolate it to the broader requested period.\n",
			traceQueryPreferredCoverageWindowMinSeconds*1000,
			traceQueryPreferredCoverageWindowMaxSeconds*1000,
			traceQueryMicroWindowProbeSeconds*1000)
	}
	// §4.7 W3: when the caller's explicit request window spans strictly more
	// than WindowSweepRecoveryMinWindowSeconds, the FIRST recovery
	// recommendation is window_sweep — one streaming coverage pass over the
	// same window replaces blind bisection into repeated denials. Precise
	// trigger signal: the typed request window duration only (never the
	// padded index window). The view name is the shared capacity-table token
	// so this surface cannot drift from the engine's recovery sentence.
	if duration := traceQueryParamWindowDurationSeconds(p); duration > tracequery.WindowSweepRecoveryMinWindowSeconds {
		fmt.Fprintf(&b, "window_sweep_first=requested window spans %.3fs; run trace_query(view=%q) FIRST with the SAME time_start/time_end (a streaming per-bucket coverage scan NOT subject to this index event budget) to rank dense sub-windows, then drill into its suggested sub-windows with heavy views.\n",
			duration, tracequery.ViewWindowSweep)
	}
	// C3 (§7.30.2): concrete, copy-pastable recovery parameters — the streaming
	// event_search escape hatch plus the exact window segment this index already
	// covered before hitting the budget, so the model can rerun immediately
	// instead of guessing a narrower scope. The escape-hatch view name is
	// interpolated from the capacity table's shared token (rendered text stays
	// byte-identical) so this surface cannot drift from the engine's.
	fmt.Fprintf(&b, "recovery_params=view=%s runs as a streaming scan and is NOT subject to this index event budget; use it (with pattern/event_types filters) to locate exact tokens and line windows first.", tracequery.FallbackViewEventSearch)
	if limitErr.LastTs > limitErr.FirstTs && limitErr.FirstTs > 0 {
		fmt.Fprintf(&b, " Or rerun view=%q with time_start=%.6f time_end=%.6f — the first window segment this index already covered before hitting the budget.",
			sanitizeForBanner(view), limitErr.FirstTs, limitErr.LastTs)
	}
	if p.PID.Int() <= 0 && strings.TrimSpace(p.Thread) == "" {
		b.WriteString(" Or add pid=<target pid> to scope the index.")
	}
	b.WriteString("\n")
	if hint := traceQueryParentWindowStrategyHint(p); hint != "" {
		b.WriteString(hint)
	}
	if p.PID.Int() > 0 {
		fmt.Fprintf(&b, "target_hint=keep pid=%d and rerun view=%q with a narrower time_start/time_end or line_start/line_end.\n", p.PID.Int(), sanitizeForBanner(view))
	} else if strings.TrimSpace(p.Thread) != "" {
		fmt.Fprintf(&b, "target_hint=keep thread=%q and rerun view=%q with a narrower time_start/time_end or line_start/line_end.\n", sanitizeForBanner(p.Thread), sanitizeForBanner(view))
	}
	if len(p.EventTypes.Strings()) > 0 {
		fmt.Fprintf(&b, "event_type_hint=current event_types=%s; if still dense, split by one event type family per call.\n", sanitizeForBanner(strings.Join(p.EventTypes.Strings(), ",")))
	}
	return b.String()
}

func traceQueryParentWindowStrategyHint(p traceQueryParams) string {
	duration := traceQueryParamWindowDurationSeconds(p)
	if duration < traceQueryParentWindowStrategySeconds {
		return ""
	}
	return fmt.Sprintf("parent_window_strategy=selected window is %.3fms. For long transaction/lifecycle windows, preserve this full window as parent coverage, discover phase/span/marker boundaries with event_search/span_window/frame_window/interaction_stats, then drill into the heaviest phase windows; do not treat a few arbitrary micro-windows as exhaustive coverage of the parent window.\n", duration*1000)
}

func traceQueryParamWindowDurationSeconds(p traceQueryParams) float64 {
	if !p.TimeStart.Set() || !p.TimeEnd.Set() {
		return 0
	}
	start, end := p.TimeStart.Seconds(), p.TimeEnd.Seconds()
	if end <= start {
		return 0
	}
	return end - start
}

func traceQueryIndexLimitRefinement(ctx *types.BusContext, p traceQueryParams, sourceLabel, path string) *types.ToolRefinementHint {
	// §4.7 W3: the typed refinement channel must give the same first move as
	// the prose denial banner. Identical precise signal as the banner's
	// window_sweep_first sentence — an explicit request window STRICTLY longer
	// than WindowSweepRecoveryMinWindowSeconds — steers PreferredParams to
	// view=window_sweep over the SAME window. window_sweep consumes neither
	// pattern/event_types/span_name filters nor the state-cluster
	// parent-coverage step, and its whole point is "sweep first, do not narrow
	// yet", so the event_search fallback rewrite, the
	// state_cluster_first/parent_coverage extras, and the narrowing
	// suggestions are not attached on this branch. Shorter or unset windows
	// keep the historical event_search-shaped hint unchanged.
	if traceQueryParamWindowDurationSeconds(p) > tracequery.WindowSweepRecoveryMinWindowSeconds {
		sweep := p
		sweep.View = tracequery.ViewWindowSweep
		hint := traceQueryParamsRefinement(ctx, "trace_query_index_event_limit", sweep, sourceLabel, path, true, []string{"time_start", "time_end"})
		if hint != nil {
			if hint.PreferredParams == nil {
				hint.PreferredParams = map[string]string{}
			}
			for _, param := range []string{"pattern", "event_types", "span_name"} {
				delete(hint.PreferredParams, param)
			}
			hint.PreferredParams["micro_window_policy"] = "sub_50ms_local_only"
			normalized := types.NormalizeToolRefinementHint(*hint)
			hint = &normalized
		}
		return hint
	}
	next := p
	required := []string{"time_start", "time_end", "state_cluster_first"}
	if next.LineStart.Int() <= 0 && next.LineEnd.Int() <= 0 {
		traceQueryApplyEventSearchFallback(&next, false)
		required = append(required, "line_start", "line_end")
	}
	hint := traceQueryParamsRefinement(ctx, "trace_query_index_event_limit", next, sourceLabel, path, true, required)
	if hint != nil {
		if hint.PreferredParams == nil {
			hint.PreferredParams = map[string]string{}
		}
		hint.PreferredParams["parent_coverage"] = tracequery.FallbackParentCoverageStateCluster
		hint.PreferredParams["micro_window_policy"] = "sub_50ms_local_only"
		q := traceQueryBuildQuery(ctx, next, sourceLabel, path, next.TimeStart.Seconds(), next.TimeEnd.Seconds())
		hint.ParamNarrowingSuggestions = traceQueryNarrowingSuggestions(q, types.ToolParamNarrowReasonIndexEventLimit)
		normalized := types.NormalizeToolRefinementHint(*hint)
		hint = &normalized
	}
	return hint
}

func traceQueryBuildQuery(ctx *types.BusContext, p traceQueryParams, sourceLabel, path string, timeStart, timeEnd float64) tracequery.Query {
	p, _ = traceQueryApplyRequestModelTarget(ctx, p)
	q := tracequery.Query{
		SamplingDepth:        p.SamplingDepth.Int(),
		SamplingRoot:         p.SamplingRoot,
		View:                 p.View,
		Thread:               p.Thread,
		ThreadInput:          p.Thread,
		PID:                  p.PID.Int(),
		TargetScope:          p.TargetScope,
		TimeStart:            timeStart,
		TimeEnd:              timeEnd,
		TimeStartSet:         p.TimeStart.Set(),
		TimeEndSet:           p.TimeEnd.Set(),
		LineStart:            p.LineStart.Int(),
		LineEnd:              p.LineEnd.Int(),
		EventTypes:           parseTraceQueryEventTypes(p.EventTypes.Strings()),
		EventNames:           append([]string(nil), p.EventNames...),
		TraceMarkActions:     parseTraceQueryMarkActions(p.TraceMarkActions.Strings()),
		Pattern:              p.Pattern,
		Patterns:             append([]string(nil), p.Patterns...),
		EventFieldFilters:    append([]tracequery.EventFieldFilter(nil), p.EventFieldFilters...),
		SpanName:             p.SpanName,
		InteractionDirection: p.InteractionDirection,
		RecipeName:           p.RecipeName,
		MaxDepth:             p.MaxDepth.Int(),
		MaxBranches:          p.MaxBranches.Int(),
		MaxChainNodes:        p.MaxChainNodes.Int(),
		ViaThread:            p.ViaThread,
		MinDurationMs:        p.MinDurationMs.Float64(),
		Limit:                p.Limit.Int(),
		BucketMs:             p.BucketMs.Float64(),
		CoreTopology:         p.CoreTopology,
	}
	q.TracePlatformHint, q.TracePlatformSource = tracePlatformHintForQuery(ctx, p, sourceLabel, path)
	q.TraceFlavorHint, q.TraceFlavorHintSource = traceFlavorHintForQuery(ctx, p, sourceLabel, path, q.TracePlatformHint, q.TracePlatformSource)
	if p.IncludeWindowStats != nil {
		q = q.WithWindowStats(p.IncludeWindowStats.Bool())
	} else if strings.TrimSpace(p.View) == "wakeup_chain" {
		// Keep the effective default on the pre-Run publication query too.
		q.IncludeWindowStats = true
	}
	// tool_width_trace_query_event_search_limit: the operator override for the
	// event_search default limit is applied here on the outgoing query when the
	// caller passed no explicit limit, so the engine capacity table (E4 single
	// source) stays untouched. Unset override leaves Limit<=0 and the engine
	// default applies — byte-identical default behavior.
	if q.Limit <= 0 && tracequery.CanonicalViewName(q.View) == tracequery.FallbackViewEventSearch {
		if override := traceQueryWidthEventSearchLimitOverride(); override > 0 {
			q.Limit = override
		}
	}
	// SUPP-CANCEL (2026-07-14): thread the caller's cancellation-aware
	// context into the engine query — the SINGLE injection point for all
	// tool-constructed queries. Model lane: the existing bus context chain.
	// Supplement lane: the same chain wrapped with the remaining duration-
	// budget deadline. Fixture BusContexts without a Ctx yield context.TODO()
	// here and WithRunContext ignores non-cancelable contexts (Done()==nil),
	// so those paths stay byte-identical.
	q = q.WithRunContext(contextFromBus(ctx))
	return q
}

func (t *TraceQuery) maybeLargePatternWindowedView(ctx *types.BusContext, p traceQueryParams, path, sourceLabel, timeCaveat string) (types.ToolResult, bool) {
	info, err := os.Stat(path)
	if err != nil || info.Size() < traceQueryWindowedIndexMinBytes || !traceQueryShouldAutoWindowFromPattern(p) {
		return types.ToolResult{}, false
	}
	// Auto-window discovery is a single-physical-file streaming optimization.
	// A bundle (including sibling-promoted artifacts) must fall through to the
	// normal indexed path so physical source coordinates and clock-domain
	// admission remain part of the query result.
	if tracequery.TracePathRequiresCompositeIndex(path) {
		return types.ToolResult{}, false
	}
	pattern := firstNonEmptyTraceString(p.Pattern, p.SpanName)
	searchP := p
	searchP.View = "event_search"
	searchP.Pattern = pattern
	searchQ := traceQueryBuildQuery(ctx, searchP, sourceLabel, path, 0, 0)
	if minLimit := traceQueryWidthStreamSearchMinLimit(); searchQ.Limit < minLimit {
		searchQ.Limit = minLimit
	}
	streamStart := time.Now()
	logging.Debug("[trace_query] phase=auto_window_search view=%s source=%s path=%s start pattern=%s",
		p.View, sourceLabel, path, pattern)
	searchResult, err := tracequery.StreamEventSearch(contextFromBus(ctx), path, searchQ)
	if err != nil {
		logging.Debug("[trace_query] phase=auto_window_search view=%s path=%s failed elapsed=%s err=%v", p.View, path, time.Since(streamStart), err)
		return types.ToolResult{
			ToolName:  t.Name(),
			Success:   false,
			Summary:   fmt.Sprintf("trace_query failed to locate %s in %s: %v", pattern, path, err),
			Timestamp: time.Now(),
		}, true
	}
	heapAlloc, heapSys, gcCount := traceQueryMemoryForLog()
	logging.Debug("[trace_query] phase=auto_window_search view=%s path=%s done elapsed=%s matched=%d caveats=%d heap_alloc_bytes=%d heap_sys_bytes=%d gc_count=%d",
		p.View, path, time.Since(streamStart), len(searchResult.Events), len(searchResult.Caveats), heapAlloc, heapSys, gcCount)
	candidates := traceQueryAutoWindowCandidatesFromEvents(p, searchResult.Events, traceQueryAutoWindowMaxCandidates)
	if len(candidates) == 0 {
		searchResult.Caveats = append(searchResult.Caveats,
			fmt.Sprintf("auto_window_from_pattern=false; no timestamped event matched pattern %q for view=%s", pattern, firstNonEmptyTraceString(p.View, "frame_window")))
		traceQueryAppendCallCaveats(&searchResult, timeCaveat)
		searchResult = traceQueryPriorityResultForPublication(searchResult)
		payload, marshalFailure := traceQueryMarshalPayload(t.Name(), searchResult)
		if marshalFailure != nil {
			return *marshalFailure, true
		}
		payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-result.json", string(payload))
		summary := traceQuerySummary(searchResult, searchP, sourceLabel, payloadRef)
		preview, rawRef := StoreBlob(ctx, t.Name(), summary)
		if rawRef == "" {
			rawRef = payloadRef
		}
		now := time.Now()
		return types.ToolResult{
			ToolName:               t.Name(),
			Success:                true,
			Summary:                preview,
			RawRef:                 rawRef,
			Refinement:             traceQueryRefinement(searchResult, searchQ, searchP, sourceLabel),
			Observations:           traceQueryTypedObservations(searchResult, sourceLabel, payloadRef, rawRef, "", now, searchQ),
			TraceQuerySourceRead:   traceQuerySourceReadCandidate(searchResult),
			TraceEvidenceAuthority: traceQueryEvidenceAuthorityWithSource(searchResult, sourceLabel, payloadRef, rawRef, "", now, searchQ),
			EnumerationAuthority:   traceQueryEnumerationAuthority(searchResult),
			Timestamp:              now,
		}, true
	}
	if traceQueryShouldRunMultiplePatternWindows(p, len(candidates)) {
		return t.runAutoWindowCandidates(ctx, p, path, sourceLabel, "large_trace_pattern_auto_windows", candidates, timeCaveat), true
	}
	start, end := candidates[0].Start, candidates[0].End
	boundedP := p
	boundedP.TimeStart = traceSecondFromAutoWindow(start)
	boundedP.TimeEnd = traceSecondFromAutoWindow(end)
	buildStart := time.Now()
	logging.Debug("[trace_query] phase=auto_window_build view=%s path=%s start pattern=%s time_start=%.6f time_end=%.6f matches=%d",
		p.View, path, pattern, start, end, len(searchResult.Events))
	idx, err := traceQueryBuildIndex(traceQueryIndexContext(ctx), path, boundedP, start, end)
	if err != nil {
		logging.Debug("[trace_query] phase=auto_window_build view=%s path=%s failed elapsed=%s err=%v", p.View, path, time.Since(buildStart), err)
		if limit, ok := t.traceQueryIndexLimitResult(ctx, boundedP, path, sourceLabel, err); ok {
			return limit, true
		}
		return types.ToolResult{
			ToolName:  t.Name(),
			Success:   false,
			Summary:   fmt.Sprintf("trace_query failed to parse auto-window %.6f..%.6f in %s: %v", start, end, path, err),
			Timestamp: time.Now(),
		}, true
	}
	heapAlloc, heapSys, gcCount = traceQueryMemoryForLog()
	logging.Debug("[trace_query] phase=auto_window_build view=%s path=%s done elapsed=%s events=%d lines=%d windowed=%v heap_alloc_bytes=%d heap_sys_bytes=%d gc_count=%d",
		p.View, path, time.Since(buildStart), len(idx.Events), idx.ScannedLineCount, idx.Windowed, heapAlloc, heapSys, gcCount)
	q := traceQueryBuildQuery(ctx, boundedP, sourceLabel, path, start, end)
	q.FrameWindowAutoDerived = true
	runStart := time.Now()
	result := tracequery.Run(idx, q)
	heapAlloc, heapSys, gcCount = traceQueryMemoryForLog()
	logging.Debug("[trace_query] phase=auto_window_run view=%s path=%s done elapsed=%s events=%d evidence=%d caveats=%d heap_alloc_bytes=%d heap_sys_bytes=%d gc_count=%d",
		q.View, path, time.Since(runStart), len(idx.Events), len(result.EvidencePack), len(result.Caveats), heapAlloc, heapSys, gcCount)
	result.Caveats = append(result.Caveats,
		fmt.Sprintf("auto_window_from_pattern=true; pattern %q matched %d event(s), then ran %s in %.6f..%.6f seconds without building a full trace index",
			pattern, len(searchResult.Events), firstNonEmptyTraceString(p.View, "frame_window"), start, end))
	traceQueryAppendCallCaveats(&result, timeCaveat)
	result.Caveats = append(result.Caveats, traceQueryObjectiveExactTokenCaveats(ctx, p, result)...)
	result = traceQueryPriorityResultForPublication(result)
	storeStart := time.Now()
	payload, marshalFailure := traceQueryMarshalPayload(t.Name(), result)
	if marshalFailure != nil {
		return *marshalFailure, true
	}
	payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-result.json", string(payload))
	summary := traceQuerySummary(result, boundedP, sourceLabel, payloadRef)
	preview, rawRef := StoreBlob(ctx, t.Name(), summary)
	if rawRef == "" {
		rawRef = payloadRef
	}
	logging.Debug("[trace_query] phase=store_result view=%s path=%s done elapsed=%s payload_ref=%s raw_ref=%s", q.View, path, time.Since(storeStart), payloadRef, rawRef)
	now := time.Now()
	return types.ToolResult{
		ToolName:                    t.Name(),
		Success:                     true,
		Summary:                     preview,
		RawRef:                      rawRef,
		Refinement:                  traceQueryRefinement(result, q, boundedP, sourceLabel),
		Observations:                traceQueryTypedObservations(result, sourceLabel, payloadRef, rawRef, "", now, q),
		TraceQuerySourceRead:        traceQuerySourceReadCandidate(result),
		TraceBusinessSpanCandidates: traceQueryBusinessSpanCandidates(p, result),
		TraceViewCancellation:       traceQueryToolViewCancellation(result),
		TraceEvidenceAuthority:      traceQueryEvidenceAuthorityWithSource(result, sourceLabel, payloadRef, rawRef, "", now, q),
		EnumerationAuthority:        traceQueryEnumerationAuthority(result),
		Timestamp:                   now,
	}, true
}

func traceQueryShouldAutoWindowFromPattern(p traceQueryParams) bool {
	if traceQueryHasExplicitIndexWindow(p) {
		return false
	}
	if strings.TrimSpace(firstNonEmptyTraceString(p.Pattern, p.SpanName)) == "" {
		return false
	}
	return traceQueryPatternWindowableHeavyView(p.View)
}

func traceQuerySpanLocateRecipe(p traceQueryParams) bool {
	if tracequery.CanonicalViewName(p.View) != "recipe" {
		return false
	}
	name := strings.ToLower(strings.TrimSpace(p.RecipeName))
	name = strings.ReplaceAll(name, "-", "_")
	return name == "span_locate" || name == "locate_span" || name == "span_locator"
}

func traceQueryShouldStreamSpanLocate(p traceQueryParams, path string) bool {
	view := tracequery.CanonicalViewName(p.View)
	if view != "span_window" && !traceQuerySpanLocateRecipe(p) {
		return false
	}
	if strings.TrimSpace(firstNonEmptyTraceString(p.SpanName, p.Pattern)) == "" {
		return false
	}
	boundedTime := p.TimeStart.Set() && p.TimeEnd.Set()
	boundedLines := p.LineStart.Int() > 0 && p.LineEnd.Int() > 0
	if !boundedTime && !boundedLines {
		return false
	}
	// Name-only thread selectors require the indexed lifecycle/alias resolver.
	// A numeric TID, process PID, or no target is exact in the streaming lane.
	if p.PID.Int() <= 0 && strings.TrimSpace(p.Thread) != "" {
		return false
	}
	if tracequery.TracePathRequiresCompositeIndex(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() >= traceQueryWindowedIndexMinBytes
}

func (t *TraceQuery) maybeStreamSpanLocate(ctx *types.BusContext, p traceQueryParams, path, sourceLabel, callCaveat string) (types.ToolResult, bool) {
	if !traceQueryShouldStreamSpanLocate(p, path) {
		return types.ToolResult{}, false
	}
	q := traceQueryBuildQuery(ctx, p, sourceLabel, path, p.TimeStart.Seconds(), p.TimeEnd.Seconds())
	if strings.TrimSpace(q.SpanName) == "" && traceQuerySpanLocateRecipe(p) {
		q.SpanName = strings.TrimSpace(q.Pattern)
	}
	start := time.Now()
	logging.Debug("[trace_query] phase=stream_span_locate view=%s path=%s start span_name=%q pid=%d target_scope=%s", q.View, path, q.SpanName, q.PID, q.TargetScope)
	result, err := tracequery.StreamSpanLocate(contextFromBus(ctx), path, q.TraceFlavorHint, q)
	if err != nil {
		logging.Debug("[trace_query] phase=stream_span_locate view=%s path=%s failed elapsed=%s err=%v", q.View, path, time.Since(start), err)
		return types.ToolResult{
			ToolName: t.Name(), Success: false,
			Summary:   fmt.Sprintf("trace_query failed to locate the named span across %s: %v", path, err),
			Timestamp: time.Now(),
		}, true
	}
	logging.Debug("[trace_query] phase=stream_span_locate view=%s path=%s done elapsed=%s scanned_lines=%d spans=%d", q.View, path, time.Since(start), result.ScannedLineCount, len(result.SpanWindows))
	traceQueryAppendCallCaveats(&result, callCaveat)
	result.Caveats = append(result.Caveats, traceQueryObjectiveExactTokenCaveats(ctx, p, result)...)
	result = traceQueryPriorityResultForPublication(result)
	payload, marshalFailure := traceQueryMarshalPayload(t.Name(), result)
	if marshalFailure != nil {
		return *marshalFailure, true
	}
	payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-result.json", string(payload))
	summary := traceQuerySummary(result, p, sourceLabel, payloadRef)
	preview, rawRef := StoreBlob(ctx, t.Name(), summary)
	if rawRef == "" {
		rawRef = payloadRef
	}
	now := time.Now()
	return types.ToolResult{
		ToolName: t.Name(), Success: true, Summary: preview, RawRef: rawRef,
		Refinement:                  traceQueryRefinement(result, q, p, sourceLabel),
		Observations:                traceQueryTypedObservations(result, sourceLabel, payloadRef, rawRef, "", now, q),
		TraceQuerySourceRead:        traceQuerySourceReadCandidate(result),
		TraceBusinessSpanCandidates: traceQueryBusinessSpanCandidates(p, result),
		TraceViewCancellation:       traceQueryToolViewCancellation(result),
		TraceEvidenceAuthority:      traceQueryEvidenceAuthorityWithSource(result, sourceLabel, payloadRef, rawRef, "", now, q),
		EnumerationAuthority:        traceQueryEnumerationAuthority(result),
		Timestamp:                   now,
	}, true
}

func traceQueryPatternWindowableHeavyView(view string) bool {
	switch strings.TrimSpace(view) {
	case "span_window", "frame_window", "render_pipeline", "frame_timeline", "frame_flow",
		"thread_timeline", "scheduler_latency_stats", "root_cause_rank", "window_stats", "critical_blocking_calls",
		"ipc_graph", "wakeup_chain", "frame_root_cause_bundle", "interaction_stats", "perf_stats", "perf_timeline", "trace_perf_bundle", "evidence_pack", "recipe":
		return true
	default:
		return false
	}
}

const traceQueryAutoWindowMaxCandidates = 3

type traceQueryAutoWindowCandidate struct {
	// Rank is the auto-window candidate ordinal. Wire/text word is
	// `window_rank` (RANKDIS-EXT A1, §29.104.16 ②): the bare `rank` key was
	// the third structure sharing one word with the root-cause board, and the
	// old `- rank=` candidate listing line even collided with the ledger's
	// root-cause text re-parse prefix.
	Rank    int     `json:"window_rank"`
	Source  string  `json:"source,omitempty"`
	Token   string  `json:"token,omitempty"`
	Ts      float64 `json:"ts,omitempty"`
	Line    int     `json:"line,omitempty"`
	Start   float64 `json:"time_start"`
	End     float64 `json:"time_end"`
	Primary bool    `json:"primary,omitempty"`
	Raw     string  `json:"raw,omitempty"`
}

type traceQueryAutoWindowChild struct {
	Candidate traceQueryAutoWindowCandidate `json:"candidate"`
	Result    tracequery.Result             `json:"result,omitempty"`
	Error     string                        `json:"error,omitempty"`
	// Query is publication metadata only; no engine or model schema change.
	Query tracequery.Query `json:"-"`
}

func traceQueryAutoWindowFromEvents(p traceQueryParams, events []tracequery.EventView) (float64, float64, bool) {
	candidates := traceQueryAutoWindowCandidatesFromEvents(p, events, 1)
	if len(candidates) == 0 {
		return 0, 0, false
	}
	return candidates[0].Start, candidates[0].End, true
}

func traceQueryAutoWindowCandidatesFromEvents(p traceQueryParams, events []tracequery.EventView, max int) []traceQueryAutoWindowCandidate {
	if max <= 0 {
		max = traceQueryAutoWindowMaxCandidates
	}
	token := firstNonEmptyTraceString(p.Pattern, p.SpanName)
	candidates := make([]traceQueryAutoWindowCandidate, 0, max)
	for _, ev := range events {
		candidate, ok := traceQueryAutoWindowCandidateForTimestamp(p, "event_search", token, ev.Ts, ev.Line, false, ev.Raw)
		if !ok || traceQueryAutoWindowCandidateIsDuplicate(candidates, candidate) {
			continue
		}
		candidates = append(candidates, candidate)
		if len(candidates) >= max {
			break
		}
	}
	traceQueryRankAutoWindowCandidates(candidates)
	return candidates
}

func traceQueryAutoWindowCandidatesFromMarkers(p traceQueryParams, markers []traceQueryRecipeDiscoveryMarker, max int) []traceQueryAutoWindowCandidate {
	if max <= 0 {
		max = traceQueryAutoWindowMaxCandidates
	}
	ordered := append([]traceQueryRecipeDiscoveryMarker(nil), markers...)
	hasSpecificMarker := false
	for _, marker := range ordered {
		if traceQueryRecipeMarkerPriority(marker) <= 3 {
			hasSpecificMarker = true
			break
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		pi := traceQueryRecipeMarkerPriority(ordered[i])
		pj := traceQueryRecipeMarkerPriority(ordered[j])
		if pi != pj {
			return pi < pj
		}
		if ordered[i].Line != ordered[j].Line {
			return ordered[i].Line < ordered[j].Line
		}
		return ordered[i].Ts < ordered[j].Ts
	})
	candidates := make([]traceQueryAutoWindowCandidate, 0, max)
	for _, marker := range ordered {
		if hasSpecificMarker && traceQueryRecipeMarkerPriority(marker) >= 4 {
			continue
		}
		candidate, ok := traceQueryAutoWindowCandidateForTimestamp(p, "recipe_marker", marker.Token, marker.Ts, marker.Line, marker.Primary, marker.Raw)
		if !ok || traceQueryAutoWindowCandidateIsDuplicate(candidates, candidate) {
			continue
		}
		candidates = append(candidates, candidate)
		if len(candidates) >= max {
			break
		}
	}
	traceQueryRankAutoWindowCandidates(candidates)
	return candidates
}

func traceQueryAutoWindowCandidateForTimestamp(p traceQueryParams, source, token string, ts float64, line int, primary bool, raw string) (traceQueryAutoWindowCandidate, bool) {
	if ts <= 0 {
		return traceQueryAutoWindowCandidate{}, false
	}
	before, after := traceQueryAutoWindowPadding(p.View)
	start := ts - before
	if start < 0 {
		start = 0
	}
	end := ts + after
	if end <= start {
		end = start + after
	}
	return traceQueryAutoWindowCandidate{
		Source:  source,
		Token:   token,
		Ts:      ts,
		Line:    line,
		Start:   start,
		End:     end,
		Primary: primary,
		Raw:     truncateForLog(raw, 500),
	}, true
}

func traceQueryAutoWindowCandidateIsDuplicate(existing []traceQueryAutoWindowCandidate, candidate traceQueryAutoWindowCandidate) bool {
	for _, prev := range existing {
		delta := candidate.Ts - prev.Ts
		if delta < 0 {
			delta = -delta
		}
		if delta <= 0.001 && strings.EqualFold(strings.TrimSpace(candidate.Token), strings.TrimSpace(prev.Token)) {
			return true
		}
		if candidate.Line > 0 && candidate.Line == prev.Line {
			return true
		}
	}
	return false
}

func traceQueryRankAutoWindowCandidates(candidates []traceQueryAutoWindowCandidate) {
	for i := range candidates {
		candidates[i].Rank = i + 1
	}
}

func traceQueryRecipeMarkerPriority(marker traceQueryRecipeDiscoveryMarker) int {
	token := strings.ToLower(strings.TrimSpace(marker.Token))
	raw := strings.ToLower(strings.TrimSpace(marker.Raw))
	switch {
	case marker.Primary:
		return 0
	case strings.Contains(token, "jank_frames") || strings.Contains(raw, "jank_frames"):
		return 1
	case strings.Contains(token, "actualtimeline") || strings.Contains(token, "expectedtimeline") ||
		strings.Contains(raw, "actualtimeline") || strings.Contains(raw, "expectedtimeline"):
		return 2
	case strings.Contains(token, "choreographer") || strings.Contains(token, "renderframe") ||
		strings.Contains(raw, "choreographer") || strings.Contains(raw, "renderframe"):
		return 3
	case strings.Contains(token, "jank") || strings.Contains(raw, "jank"):
		return 4
	default:
		return 5
	}
}

func traceQueryShouldRunMultiplePatternWindows(p traceQueryParams, count int) bool {
	if count <= 1 {
		return false
	}
	switch strings.TrimSpace(p.View) {
	case "span_window", "frame_window", "render_pipeline", "frame_timeline", "frame_flow",
		"thread_timeline", "ipc_graph", "wakeup_chain", "frame_root_cause_bundle", "interaction_stats", "perf_stats", "perf_timeline", "trace_perf_bundle", "recipe":
		return true
	default:
		return false
	}
}

func traceQueryAutoWindowPadding(view string) (float64, float64) {
	switch strings.TrimSpace(view) {
	case "span_window":
		return 0.250, 2.000
	case "frame_window", "render_pipeline", "frame_timeline", "frame_flow", "frame_root_cause_bundle":
		return 0.250, 2.000
	case "recipe":
		return 0.500, 2.000
	default:
		return 0.250, 1.000
	}
}

func (t *TraceQuery) runAutoWindowCandidates(ctx *types.BusContext, p traceQueryParams, path, sourceLabel, mode string, candidates []traceQueryAutoWindowCandidate, timeCaveat string) types.ToolResult {
	children := make([]traceQueryAutoWindowChild, 0, len(candidates))
	for _, candidate := range candidates {
		boundedP := p
		boundedP.TimeStart = traceSecondFromAutoWindow(candidate.Start)
		boundedP.TimeEnd = traceSecondFromAutoWindow(candidate.End)
		logging.Debug("[trace_query] phase=auto_window_candidate_build mode=%s view=%s path=%s rank=%d token=%s time_start=%.6f time_end=%.6f",
			mode, p.View, path, candidate.Rank, candidate.Token, candidate.Start, candidate.End)
		idx, err := traceQueryBuildIndex(traceQueryIndexContext(ctx), path, boundedP, candidate.Start, candidate.End)
		if err != nil {
			logging.Debug("[trace_query] phase=auto_window_candidate_build mode=%s view=%s path=%s rank=%d failed err=%v", mode, p.View, path, candidate.Rank, err)
			children = append(children, traceQueryAutoWindowChild{Candidate: candidate, Error: err.Error()})
			continue
		}
		heapAlloc, heapSys, gcCount := traceQueryMemoryForLog()
		logging.Debug("[trace_query] phase=auto_window_candidate_build mode=%s view=%s path=%s rank=%d done events=%d lines=%d windowed=%v heap_alloc_bytes=%d heap_sys_bytes=%d gc_count=%d",
			mode, p.View, path, candidate.Rank, len(idx.Events), idx.ScannedLineCount, idx.Windowed, heapAlloc, heapSys, gcCount)
		q := traceQueryBuildQuery(ctx, boundedP, sourceLabel, path, candidate.Start, candidate.End)
		q.FrameWindowAutoDerived = true
		runStart := time.Now()
		result := tracequery.Run(idx, q)
		heapAlloc, heapSys, gcCount = traceQueryMemoryForLog()
		logging.Debug("[trace_query] phase=auto_window_candidate_run mode=%s view=%s path=%s rank=%d done elapsed=%s events=%d evidence=%d caveats=%d heap_alloc_bytes=%d heap_sys_bytes=%d gc_count=%d",
			mode, q.View, path, candidate.Rank, time.Since(runStart), len(idx.Events), len(result.EvidencePack), len(result.Caveats), heapAlloc, heapSys, gcCount)
		result.Caveats = append(result.Caveats,
			fmt.Sprintf("auto_window_candidate=true; mode=%s window_rank=%d source=%s token=%q line=%d ts=%.6f window=%.6f..%.6f seconds",
				mode, candidate.Rank, candidate.Source, candidate.Token, candidate.Line, candidate.Ts, candidate.Start, candidate.End))
		traceQueryAppendCallCaveats(&result, timeCaveat)
		result = traceQueryPriorityResultForPublication(result)
		children = append(children, traceQueryAutoWindowChild{Candidate: candidate, Result: result, Query: q})
	}
	payload := map[string]any{
		"mode":           mode,
		"source_path":    path,
		"source":         sourceLabel,
		"requested_view": firstNonEmptyTraceString(p.View, "recipe"),
		"recipe_name":    p.RecipeName,
		"candidates":     candidates,
		"results":        children,
	}
	payloadBytes, marshalFailure := traceQueryMarshalPayload(t.Name(), payload)
	if marshalFailure != nil {
		return *marshalFailure
	}
	payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-auto-windows.json", string(payloadBytes))
	summary := traceQueryAutoWindowSummary(path, sourceLabel, p, mode, children, payloadRef)
	preview, rawRef := StoreBlob(ctx, t.Name(), summary)
	if rawRef == "" {
		rawRef = payloadRef
	}
	now := time.Now()
	var observations []types.ObservationRecord
	var sourceResults []tracequery.Result
	for _, child := range children {
		if child.Error != "" {
			continue
		}
		sourceResults = append(sourceResults, child.Result)
		observations = append(observations, traceQueryTypedObservations(
			child.Result, sourceLabel, payloadRef, rawRef,
			fmt.Sprintf("w%d", child.Candidate.Rank), now, child.Query)...)
	}
	return types.ToolResult{
		ToolName:                    t.Name(),
		Success:                     true,
		Summary:                     preview,
		RawRef:                      rawRef,
		Refinement:                  traceQueryAutoWindowCandidatesRefinement(ctx, p, sourceLabel, path, children),
		Observations:                observations,
		TraceQuerySourceRead:        traceQuerySourceReadCandidate(sourceResults...),
		TraceBusinessSpanCandidates: traceQueryBusinessSpanCandidates(p, sourceResults...),
		TraceEvidenceAuthority:      traceQueryAutoWindowEvidenceAuthority(children, traceQueryAuthorityPublication{sourceLabel, payloadRef, rawRef, now}),
		EnumerationAuthority:        traceQueryAutoWindowEnumerationAuthority(children),
		Timestamp:                   now,
	}
}

type traceQueryAuthorityPublication struct {
	sourceLabel, payloadRef, rawRef string
	observedAt                      time.Time
}

func traceQueryAutoWindowEvidenceAuthority(children []traceQueryAutoWindowChild, publication ...traceQueryAuthorityPublication) *types.TraceEvidenceAuthority {
	var combined *types.TraceEvidenceAuthority
	seenLifecycle := map[string]bool{}
	framePresent := false
	frameUnavailable := false
	frameRelevant := false
	for _, child := range children {
		if child.Error != "" {
			continue
		}
		current := traceQueryEvidenceAuthority(child.Result)
		if len(publication) > 0 {
			p := publication[0]
			current = traceQueryEvidenceAuthorityWithSource(child.Result, p.sourceLabel, p.payloadRef, p.rawRef,
				fmt.Sprintf("w%d", child.Candidate.Rank), p.observedAt, child.Query)
		}
		if current == nil {
			continue
		}
		if combined == nil {
			copy := *current
			copy.FrameItemCount = 0
			copy.FrameFlowEdgeCount = 0
			copy.FrameFlowRelationAuthority = ""
			copy.FrameFlowCausalConclusion = ""
			copy.TypedCausalRowCount = 0
			copy.FrequencyTransitionEventCount = 0
			copy.FrequencyClockSetRateEventCount = 0
			copy.FrequencyTypedSupplyEvidence = nil
			copy.FrequencyLimitWitnesses = nil
			copy.LifecycleBoundaries = nil
			combined = &copy
		}
		for _, boundary := range current.LifecycleBoundaries {
			key := fmt.Sprintf("%d/%d/%.6f/%s", boundary.ConflictTID, boundary.BoundaryLine, boundary.BoundaryTs, boundary.Scope)
			if seenLifecycle[key] {
				continue
			}
			seenLifecycle[key] = true
			combined.LifecycleBoundaries = append(combined.LifecycleBoundaries, boundary)
		}
		combined.FrameItemCount += current.FrameItemCount
		combined.FrameFlowEdgeCount += current.FrameFlowEdgeCount
		if current.FrameFlowCausalConclusion == tracequery.FrameFlowCausalityUnproven {
			combined.FrameFlowRelationAuthority = tracequery.FrameFlowRelationTemporalSequence
			combined.FrameFlowCausalConclusion = tracequery.FrameFlowCausalityUnproven
		}
		combined.TypedCausalRowCount += current.TypedCausalRowCount
		combined.FrequencyTransitionEventCount = max(
			combined.FrequencyTransitionEventCount,
			current.FrequencyTransitionEventCount,
		)
		combined.FrequencyClockSetRateEventCount = max(
			combined.FrequencyClockSetRateEventCount,
			current.FrequencyClockSetRateEventCount,
		)
		combined.FrequencyTypedSupplyEvidence = append(
			combined.FrequencyTypedSupplyEvidence,
			current.FrequencyTypedSupplyEvidence...,
		)
		combined.FrequencyLimitWitnesses = append(
			combined.FrequencyLimitWitnesses,
			current.FrequencyLimitWitnesses...,
		)
		if current.FrameEvidenceStatus != "" {
			frameRelevant = true
		}
		if current.FrameEvidenceStatus == "present" {
			framePresent = true
		}
		if current.FrameEvidenceStatus == "unavailable" {
			frameUnavailable = true
		}
	}
	if combined == nil {
		return nil
	}
	if frameRelevant {
		switch {
		case framePresent:
			combined.FrameEvidenceStatus = "present"
		case frameUnavailable:
			combined.FrameEvidenceStatus = "unavailable"
		default:
			combined.FrameEvidenceStatus = "absent"
		}
	}
	if combined.FrameFlowCausalConclusion == tracequery.FrameFlowCausalityUnproven ||
		(frameRelevant && !framePresent) || combined.TypedCausalRowCount == 0 {
		combined.CausalConclusion = "unproven"
	} else {
		combined.CausalConclusion = "bounded_by_typed_rows"
	}
	combined.FrequencyTypedSupplyEvidence = dedupTraceQueryStrings(combined.FrequencyTypedSupplyEvidence)
	sort.Strings(combined.FrequencyTypedSupplyEvidence)
	combined.FrequencyLimitWitnesses = dedupTraceQueryFrequencyLimitAuthorities(combined.FrequencyLimitWitnesses, 8)
	combined.FrequencyPolicyLimitStatus = ""
	combined.FrequencyLimitBindingCaliber = ""
	traceQueryApplyFrequencyPolicyLimitSemantics(combined)
	if combined.FrequencyTransitionEventCount > 0 || combined.FrequencyClockSetRateEventCount > 0 {
		combined.FrequencyTransitionAuthority = "background_only"
		if len(combined.FrequencyTypedSupplyEvidence) == 0 {
			combined.FrequencySupplyConclusion = "unproven_from_transition_count"
		} else {
			combined.FrequencySupplyConclusion = "bounded_by_typed_supply_evidence"
		}
	}
	return combined
}

func dedupTraceQueryFrequencyLimitAuthorities(in []types.TraceFrequencyLimitAuthority, limit int) []types.TraceFrequencyLimitAuthority {
	return types.DedupTraceFrequencyLimitAuthorities(in, limit)
}

func traceQueryAutoWindowEnumerationAuthority(children []traceQueryAutoWindowChild) *types.ToolEnumerationAuthority {
	combined := &types.ToolEnumerationAuthority{Status: "complete"}
	seen := map[types.ToolEnumerationBoundary]bool{}
	found := false
	for _, child := range children {
		if child.Error != "" {
			continue
		}
		current := traceQueryEnumerationAuthority(child.Result)
		if current == nil {
			continue
		}
		found = true
		if current.Status == "incomplete" {
			combined.Status = "incomplete"
		}
		for _, boundary := range current.Boundaries {
			if seen[boundary] {
				continue
			}
			seen[boundary] = true
			combined.Boundaries = append(combined.Boundaries, boundary)
		}
	}
	if !found {
		return nil
	}
	sort.Slice(combined.Boundaries, func(i, j int) bool {
		a, b := combined.Boundaries[i], combined.Boundaries[j]
		if a.Scope != b.Scope {
			return a.Scope < b.Scope
		}
		if a.Dimension != b.Dimension {
			return a.Dimension < b.Dimension
		}
		if a.Emitted != b.Emitted {
			return a.Emitted < b.Emitted
		}
		return a.Total < b.Total
	})
	return combined
}

func traceSecondFromAutoWindow(seconds float64) TraceSecond {
	return TraceSecond{
		seconds:        seconds,
		set:            true,
		raw:            fmt.Sprintf("%.6f", seconds),
		unit:           "s",
		fractionDigits: 6,
		scale:          1,
	}
}

func (t *TraceQuery) maybeStreamEventSearch(ctx *types.BusContext, p traceQueryParams, path, sourceLabel string, window traceQueryNormalizedWindow, timeCaveat string) (types.ToolResult, bool) {
	// C3 (§7.30.2): view=event_search ALWAYS prefers the streaming scan,
	// regardless of trace size. The streaming path never materializes the
	// in-memory Event index, so it cannot hit the index event budget — the
	// budget-capped indexed path silently searched a truncated event set and
	// produced zero matches (trace_query_event_search_zero_match) on dense
	// traces. Any stat/stream failure falls back to the indexed path below.
	if !traceQueryShouldStreamEventSearch(p) {
		return types.ToolResult{}, false
	}
	if _, err := os.Stat(path); err != nil {
		return types.ToolResult{}, false
	}
	q := traceQueryBuildQuery(ctx, p, sourceLabel, path, window.LookupStart, window.LookupEnd)
	streamStart := time.Now()
	logging.Debug("[trace_query] phase=stream_event_search view=%s source=%s path=%s start pattern=%s event_types=%d",
		q.View, sourceLabel, path, p.Pattern, len(q.EventTypes))
	result, err := tracequery.StreamEventSearch(contextFromBus(ctx), path, q)
	if err != nil {
		logging.Debug("[trace_query] phase=stream_event_search view=%s path=%s failed elapsed=%s err=%v; falling back to the indexed event_search path", q.View, path, time.Since(streamStart), err)
		return types.ToolResult{}, false
	}
	if len(result.Events) == 0 && len(q.EventFieldFilters) == 0 {
		// The streaming prefilter matches the RAW line text; the indexed
		// path additionally matches typed/normalized fields (e.g. the
		// canonical event type name). A zero-match stream therefore falls
		// back to the indexed search so type-only patterns keep working —
		// on budget-capped traces that path still returns the typed
		// recovery caveat instead of a silently truncated zero match.
		// Field-filter queries already bypass that raw prefilter and share
		// the indexed typed matcher, so their complete zero needs no replay.
		logging.Debug("[trace_query] phase=stream_event_search view=%s path=%s zero raw-text matches elapsed=%s; falling back to the indexed event_search path for typed-field matching", q.View, path, time.Since(streamStart))
		return types.ToolResult{}, false
	}
	heapAlloc, heapSys, gcCount := traceQueryMemoryForLog()
	logging.Debug("[trace_query] phase=stream_event_search view=%s path=%s done elapsed=%s matched=%d caveats=%d heap_alloc_bytes=%d heap_sys_bytes=%d gc_count=%d",
		q.View, path, time.Since(streamStart), len(result.Events), len(result.Caveats), heapAlloc, heapSys, gcCount)
	traceQueryAppendCallCaveats(&result, timeCaveat)
	result.Caveats = append(result.Caveats, traceQueryObjectiveExactTokenCaveats(ctx, p, result)...)
	result = traceQueryPriorityResultForPublication(result)
	storeStart := time.Now()
	payload, marshalFailure := traceQueryMarshalPayload(t.Name(), result)
	if marshalFailure != nil {
		return *marshalFailure, true
	}
	payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-result.json", string(payload))
	summary := traceQuerySummary(result, p, sourceLabel, payloadRef)
	preview, rawRef := StoreBlob(ctx, t.Name(), summary)
	if rawRef == "" {
		rawRef = payloadRef
	}
	logging.Debug("[trace_query] phase=store_result view=%s path=%s done elapsed=%s payload_ref=%s raw_ref=%s", q.View, path, time.Since(storeStart), payloadRef, rawRef)
	now := time.Now()
	observations := traceQueryTypedObservations(result, sourceLabel, payloadRef, rawRef, "", now, q)
	if coverage, ok := traceQueryFullArtifactScopeCoverageObservation(result, p, sourceLabel, payloadRef, rawRef, now, q); ok {
		observations = append(observations, coverage)
	}
	traceQueryAnnotateLookupWindowContract(observations, window)
	return types.ToolResult{
		ToolName:               t.Name(),
		Success:                true,
		Summary:                preview,
		RawRef:                 rawRef,
		Refinement:             traceQueryRefinement(result, q, p, sourceLabel),
		Observations:           observations,
		TraceQuerySourceRead:   traceQuerySourceReadCandidate(result),
		TraceQueryWindowReplay: traceQueryIntervalNavigationCandidate(result),
		TraceEvidenceAuthority: traceQueryEvidenceAuthorityWithSource(result, sourceLabel, payloadRef, rawRef, "", now, q),
		EnumerationAuthority:   traceQueryEnumerationAuthority(result),
		Timestamp:              now,
	}, true
}

// maybeStreamWindowSweep dispatches view=window_sweep (§4.7 W3) onto the
// streaming coverage engine. Unlike maybeStreamEventSearch there is no
// indexed fallback — window_sweep IS the streaming channel, so any failure is
// reported directly instead of silently falling through to an index build the
// view was designed to avoid.
func (t *TraceQuery) maybeStreamWindowSweep(ctx *types.BusContext, p traceQueryParams, path, sourceLabel string, timeStart, timeEnd float64, timeCaveat string) (types.ToolResult, bool) {
	if tracequery.CanonicalViewName(p.View) != tracequery.ViewWindowSweep {
		return types.ToolResult{}, false
	}
	q := traceQueryBuildQuery(ctx, p, sourceLabel, path, timeStart, timeEnd)
	sweepStart := time.Now()
	logging.Debug("[trace_query] phase=stream_window_sweep source=%s path=%s start time_start=%.6f time_end=%.6f bucket_ms=%.1f pid=%d",
		sourceLabel, path, timeStart, timeEnd, q.BucketMs, q.PID)
	result, err := tracequery.StreamWindowSweep(contextFromBus(ctx), path, q)
	if err != nil {
		logging.Debug("[trace_query] phase=stream_window_sweep path=%s failed elapsed=%s err=%v", path, time.Since(sweepStart), err)
		return types.ToolResult{
			ToolName:  t.Name(),
			Success:   false,
			Summary:   fmt.Sprintf("trace_query failed to sweep %s: %v", path, err),
			Timestamp: time.Now(),
		}, true
	}
	heapAlloc, heapSys, gcCount := traceQueryMemoryForLog()
	logging.Debug("[trace_query] phase=stream_window_sweep path=%s done elapsed=%s buckets=%d hotspots=%d caveats=%d heap_alloc_bytes=%d heap_sys_bytes=%d gc_count=%d",
		path, time.Since(sweepStart), traceQueryWindowSweepBucketCount(result), traceQueryWindowSweepHotspotCount(result), len(result.Caveats), heapAlloc, heapSys, gcCount)
	traceQueryAppendCallCaveats(&result, timeCaveat)
	result = traceQueryPriorityResultForPublication(result)
	payload, marshalFailure := traceQueryMarshalPayload(t.Name(), result)
	if marshalFailure != nil {
		return *marshalFailure, true
	}
	payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-result.json", string(payload))
	summary := traceQuerySummary(result, p, sourceLabel, payloadRef)
	preview, rawRef := StoreBlob(ctx, t.Name(), summary)
	if rawRef == "" {
		rawRef = payloadRef
	}
	now := time.Now()
	return types.ToolResult{
		ToolName:               t.Name(),
		Success:                true,
		Summary:                preview,
		RawRef:                 rawRef,
		Refinement:             traceQueryRefinement(result, q, p, sourceLabel),
		Observations:           traceQueryTypedObservations(result, sourceLabel, payloadRef, rawRef, "", now, q),
		TraceQuerySourceRead:   traceQuerySourceReadCandidate(result),
		TraceEvidenceAuthority: traceQueryEvidenceAuthorityWithSource(result, sourceLabel, payloadRef, rawRef, "", now, q),
		EnumerationAuthority:   traceQueryEnumerationAuthority(result),
		Timestamp:              now,
	}, true
}

func traceQueryWindowSweepBucketCount(result tracequery.Result) int {
	if result.WindowSweep == nil {
		return 0
	}
	return result.WindowSweep.BucketCount
}

func traceQueryWindowSweepHotspotCount(result tracequery.Result) int {
	if result.WindowSweep == nil {
		return 0
	}
	return len(result.WindowSweep.Hotspots)
}

func traceQueryRefinement(result tracequery.Result, q tracequery.Query, p traceQueryParams, sourceLabel string) *types.ToolRefinementHint {
	result = traceQueryPriorityResultForPublication(result)
	reasonCode := ""
	resultTruncated := false
	switch {
	case traceQueryEventSearchLimitReached(result, q):
		reasonCode = "trace_query_event_search_limit_reached"
		resultTruncated = true
	case traceQueryResultCompacted(result):
		reasonCode = "trace_query_result_compacted"
		resultTruncated = true
	case traceQueryEventSearchZeroMatch(result, q):
		reasonCode = "trace_query_event_search_zero_match"
	}
	if reasonCode == "" {
		return nil
	}
	hint := types.NormalizeToolRefinementHint(types.ToolRefinementHint{
		ReasonCode:        reasonCode,
		ResultTruncated:   resultTruncated,
		PreferredNextTool: tTraceQueryName,
		PreferredParams:   traceQueryRefinementPreferredParams(result, q, p, sourceLabel),
		RequiredFields:    traceQueryRefinementRequiredFields(result, q),
	})
	if resultTruncated {
		hint.ParamNarrowingSuggestions = traceQueryNarrowingSuggestions(q, types.ToolParamNarrowReasonEntriesOverThreshold)
		hint = types.NormalizeToolRefinementHint(hint)
	}
	if hint.Empty() {
		return nil
	}
	return &hint
}

// traceQueryNarrowingSuggestions builds the typed per-parameter narrowing
// rows for an over-wide trace_query result, from the typed query only. The
// time-window row carries the C3 coverage-window amplitude (80-150ms) rather
// than a concrete window: concrete recovery windows stay on PreferredParams
// (the E4 over-cap suggestions), which are anti-echo guarded.
func traceQueryNarrowingSuggestions(q tracequery.Query, reasonCode string) []types.ToolParamNarrowingSuggestion {
	out := []types.ToolParamNarrowingSuggestion{{
		Param:    "time_start,time_end",
		Priority: 1,
		Suggested: fmt.Sprintf("%.0f-%.0fms coverage window",
			traceQueryPreferredCoverageWindowMinSeconds*1000,
			traceQueryPreferredCoverageWindowMaxSeconds*1000),
		ReasonCode: reasonCode,
	}}
	lineWindow := ""
	if q.LineStart > 0 && q.LineEnd >= q.LineStart {
		lineWindow = fmt.Sprintf("%d-%d", q.LineStart, q.LineEnd)
	}
	out = append(out, types.ToolParamNarrowingSuggestion{
		Param:      "line_start,line_end",
		Priority:   2,
		Suggested:  lineWindow,
		ReasonCode: reasonCode,
	})
	if actions := traceQueryMarkActionsParamString(q.TraceMarkActions); actions != "" {
		out = append(out, types.ToolParamNarrowingSuggestion{
			Param:      "trace_mark_actions",
			Priority:   3,
			Suggested:  actions,
			ReasonCode: reasonCode,
		})
	}
	if filters := traceQueryEventFieldFiltersJSON(q.EventFieldFilters); filters != "" {
		out = append(out, types.ToolParamNarrowingSuggestion{Param: "event_field_filters", Priority: 3, Suggested: filters, ReasonCode: reasonCode})
	}
	eventTypes := traceQueryEventTypesParamString(q.EventTypes)
	if eventTypes == "" {
		eventTypes = string(tracequery.EventTraceMark)
	}
	out = append(out, types.ToolParamNarrowingSuggestion{
		Param:      "event_types",
		Priority:   4,
		Suggested:  eventTypes,
		ReasonCode: reasonCode,
	})
	out = append(out, types.ToolParamNarrowingSuggestion{
		Param:      "limit",
		Priority:   5,
		Suggested:  strconv.Itoa(traceQueryWidthEventSearchDefaultLimit()),
		ReasonCode: reasonCode,
	})
	return out
}

const tTraceQueryName = "trace_query"

// traceQueryApplyEventSearchFallback rewrites next to the C3 event_search
// escape-hatch call shape. View name, discovery event types, and the default
// limit are all sourced from the tracequery capacity table's shared tokens
// (E4 literal-source consolidation) so the guard/index-limit/recipe recovery
// surfaces cannot drift from the engine. forceEventTypes preserves each call
// site's historical behavior: the heavy-view guard and recipe discovery
// always pin trace_mark discovery filters, while the index-limit path keeps
// caller-provided event_types.
func traceQueryApplyEventSearchFallback(next *traceQueryParams, forceEventTypes bool) {
	fallback := tracequery.ViewCapacityFor(tracequery.FallbackViewEventSearch)
	next.View = fallback.View
	if forceEventTypes || len(next.EventTypes.Strings()) == 0 {
		next.EventTypes = TraceEventTypes{string(tracequery.EventTraceMark)}
	}
	if next.Limit.Int() <= 0 {
		// Width-governor effective default: the tracequery table value unless
		// the tool_width_trace_query_event_search_limit override is set.
		next.Limit = FlexInt(traceQueryWidthEventSearchDefaultLimit())
	}
}

func traceQueryRecipeDiscoveryRefinement(ctx *types.BusContext, p traceQueryParams, sourceLabel, path string, markers []traceQueryRecipeDiscoveryMarker, truncated bool) *types.ToolRefinementHint {
	next := p
	if len(markers) > 0 {
		first := firstPrimaryTraceQueryMarker(markers)
		start := first.Line - 200
		if start < 1 {
			start = 1
		}
		next.View = "recipe"
		next.RecipeName = firstNonEmptyTraceString(p.RecipeName, "jank")
		next.LineStart = FlexInt(start)
		next.LineEnd = FlexInt(first.Line + 200)
		return traceQueryParamsRefinement(ctx, "trace_query_recipe_discovery_marker_window", next, sourceLabel, path, truncated, nil)
	}
	traceQueryApplyEventSearchFallback(&next, true)
	return traceQueryParamsRefinement(ctx, "trace_query_recipe_discovery_needs_scope", next, sourceLabel, path, truncated, []string{"pattern"})
}

func traceQueryAutoWindowCandidatesRefinement(ctx *types.BusContext, p traceQueryParams, sourceLabel, path string, children []traceQueryAutoWindowChild) *types.ToolRefinementHint {
	for _, child := range children {
		if child.Error != "" {
			continue
		}
		next := p
		next.TimeStart = traceSecondFromAutoWindow(child.Candidate.Start)
		next.TimeEnd = traceSecondFromAutoWindow(child.Candidate.End)
		return traceQueryParamsRefinement(ctx, "trace_query_auto_window_candidate", next, sourceLabel, path, len(children) > 1, nil)
	}
	return nil
}

func traceQueryParamsRefinement(ctx *types.BusContext, reasonCode string, p traceQueryParams, sourceLabel, path string, resultTruncated bool, requiredFields []string) *types.ToolRefinementHint {
	reasonCode = strings.TrimSpace(reasonCode)
	if reasonCode == "" {
		return nil
	}
	q := traceQueryBuildQuery(ctx, p, sourceLabel, path, p.TimeStart.Seconds(), p.TimeEnd.Seconds())
	hint := types.NormalizeToolRefinementHint(types.ToolRefinementHint{
		ReasonCode:        reasonCode,
		ResultTruncated:   resultTruncated,
		PreferredNextTool: tTraceQueryName,
		PreferredParams: traceQueryRefinementPreferredParams(tracequery.Result{
			View:       firstNonEmptyTraceString(p.View, q.View),
			SourcePath: path,
		}, q, p, sourceLabel),
		RequiredFields: requiredFields,
	})
	if hint.Empty() {
		return nil
	}
	return &hint
}

func traceQueryEventSearchLimitReached(result tracequery.Result, q tracequery.Query) bool {
	if traceQueryCanonicalView(result, q) != "event_search" {
		return false
	}
	if q.Limit > 0 && len(result.Events) >= q.Limit {
		return true
	}
	return traceQueryCaveatsContain(result, "event_search_limit_reached=true")
}

func traceQueryEventSearchZeroMatch(result tracequery.Result, q tracequery.Query) bool {
	if traceQueryCanonicalView(result, q) != "event_search" || len(result.Events) != 0 {
		return false
	}
	return traceQueryCaveatsContain(result, "matched_events=0")
}

func traceQueryResultCompacted(result tracequery.Result) bool {
	// Typed-first (E4): engine truncation sites publish Result.Compactions.
	// The verbatim caveat-substring checks below remain only as a fallback
	// for paths not yet publishing typed records; "_compacted total=" is the
	// tracebundle list-compaction marker (parse.go), which the older two
	// substrings never matched.
	if len(result.Compactions) > 0 {
		return true
	}
	for _, caveat := range result.Caveats {
		lower := strings.ToLower(strings.TrimSpace(caveat))
		if strings.Contains(lower, " compacted from ") ||
			strings.Contains(lower, " compacted after ") ||
			strings.Contains(lower, "_compacted total=") {
			return true
		}
	}
	return false
}

func traceQueryCaveatsContain(result tracequery.Result, needle string) bool {
	needle = strings.ToLower(strings.TrimSpace(needle))
	if needle == "" {
		return false
	}
	for _, caveat := range result.Caveats {
		if strings.Contains(strings.ToLower(caveat), needle) {
			return true
		}
	}
	return false
}

func traceQueryCanonicalView(result tracequery.Result, q tracequery.Query) string {
	if view := strings.TrimSpace(result.View); view != "" {
		return view
	}
	return strings.TrimSpace(q.View)
}

func traceQueryRefinementPreferredParams(result tracequery.Result, q tracequery.Query, p traceQueryParams, sourceLabel string) map[string]string {
	params := map[string]string{}
	if p.ArchiveMember != "" {
		params["archive_member"] = p.ArchiveMember
	}
	if source := firstNonEmptyTraceString(p.Source, sourceLabel); source != "" {
		params["source"] = source
	}
	if path := strings.TrimSpace(p.Path); path != "" && path != "." {
		params["path"] = path
	} else if source := firstNonEmptyTraceString(p.Source, sourceLabel); source == "path" {
		if path := strings.TrimSpace(result.SourcePath); path != "" {
			params["path"] = path
		}
	}
	if view := traceQueryCanonicalView(result, q); view != "" {
		params["view"] = view
	}
	if q.PID > 0 {
		params["pid"] = strconv.Itoa(q.PID)
	}
	if scope := strings.TrimSpace(q.TargetScope); scope != "" && scope != tracequery.TargetScopeThread {
		params["target_scope"] = scope
	}
	if thread := firstNonEmptyTraceString(p.Thread, q.ThreadInput, q.Thread); thread != "" {
		params["thread"] = thread
	}
	if p.TimeStart.Set() {
		params["time_start"] = traceQuerySecondParamString(p.TimeStart)
	} else if q.TimeStart > 0 || q.TimeEnd > 0 {
		params["time_start"] = traceQueryFloatParamString(q.TimeStart)
	}
	if p.TimeEnd.Set() {
		params["time_end"] = traceQuerySecondParamString(p.TimeEnd)
	} else if q.TimeStart > 0 || q.TimeEnd > 0 {
		params["time_end"] = traceQueryFloatParamString(q.TimeEnd)
	}
	if q.LineStart > 0 {
		params["line_start"] = strconv.Itoa(q.LineStart)
	}
	if q.LineEnd > 0 {
		params["line_end"] = strconv.Itoa(q.LineEnd)
	}
	if eventTypes := traceQueryEventTypesParamString(q.EventTypes); eventTypes != "" {
		params["event_types"] = eventTypes
	}
	if actions := traceQueryMarkActionsParamString(q.TraceMarkActions); actions != "" {
		params["trace_mark_actions"] = actions
	}
	if pattern := strings.TrimSpace(q.Pattern); pattern != "" {
		params["pattern"] = pattern
	}
	if len(q.Patterns) > 0 {
		encoded, _ := json.Marshal(q.Patterns)
		params["patterns"] = string(encoded)
	}
	if len(q.EventNames) > 0 {
		encoded, _ := json.Marshal(q.EventNames)
		params["event_names"] = string(encoded)
	}
	if filters := traceQueryEventFieldFiltersJSON(q.EventFieldFilters); filters != "" {
		params["event_field_filters"] = filters
	}
	if span := strings.TrimSpace(q.SpanName); span != "" {
		params["span_name"] = span
	}
	if q.Limit > 0 {
		params["limit"] = strconv.Itoa(q.Limit)
	}
	if flavor := strings.TrimSpace(p.TraceFlavor); flavor != "" {
		params["trace_flavor"] = flavor
	}
	if platform := strings.TrimSpace(p.Platform); platform != "" {
		params["platform"] = platform
	}
	traceQueryApplyOverCapSuggestions(params, result, q)
	return params
}

// traceQueryApplyOverCapSuggestions upgrades the echoed over-capacity params
// to concrete recovery values (E4): a suggested limit bounded by the view's
// MaxLimit while raising the limit can still widen the result, otherwise a
// concrete first-segment window split derived from the last emitted row —
// the same copy-pastable style C3 established for index budget hits. All of
// this stays soft guidance; suggestions are strictly different from the
// failing call's params so repeated over-cap results present changing
// fingerprints to the same-cause no-progress breaker instead of feeding a
// suggestion→same-call→same-suggestion loop.
func traceQueryApplyOverCapSuggestions(params map[string]string, result tracequery.Result, q tracequery.Query) {
	compaction, ok := traceQueryPrimaryCompaction(result, q)
	if !ok {
		return
	}
	capacity := tracequery.ViewCapacityFor(traceQueryCanonicalView(result, q))
	// Heavy views advertise their behaviorally-established fallback view.
	// event_search never gets one: it IS the C3 streaming escape hatch
	// (133520c1) and must not be told to leave itself.
	if capacity.HeavyView && capacity.FallbackView != "" {
		params["fallback_view"] = capacity.FallbackView
	}
	// The widen-vs-split decision reads the TRUNCATING view's row, not the
	// result's: composite views (recipe, frame_root_cause_bundle, ...) have
	// MaxLimit=0 while their mirrored sub-view compactions carry hard clamps
	// a bigger limit can never satisfy — judging by the composite row would
	// suggest limit=Total forever, the exact identical-echo loop the
	// anti-echo rule forbids (adversarial-review finding on the first E4
	// cut). A clamped sub-view falls through to the window split instead.
	limitRow := capacity
	if compaction.View != "" && compaction.View != capacity.View {
		limitRow = tracequery.ViewCapacityFor(compaction.View)
	}
	effective := limitRow.ClampLimit(q.Limit)
	if compaction.Total > compaction.Emitted && (limitRow.MaxLimit == 0 || effective < limitRow.MaxLimit) {
		// The requested limit is below the truncating view's ceiling (or it
		// has none) and the true total is known: suggest the limit that
		// widens the result, never the echoed capped value.
		suggested := compaction.Total
		if limitRow.MaxLimit > 0 && suggested > limitRow.MaxLimit {
			suggested = limitRow.MaxLimit
		}
		params["limit"] = strconv.Itoa(suggested)
		return
	}
	traceQueryApplyWindowSplitSuggestion(params, result, q, compaction)
}

// traceQueryApplyWindowSplitSuggestion emits the concrete sub-window split
// for views already at their hard cap: the first segment ends at the last
// emitted row's timestamp, and next_segment names the remainder so the model
// can walk the window without guessing. Skipped unless the cut point falls
// strictly inside the current window (an out-of-window cut would echo the
// failing call or produce an empty segment).
func traceQueryApplyWindowSplitSuggestion(params map[string]string, result tracequery.Result, q tracequery.Query, compaction tracequery.ViewCompaction) {
	start := q.TimeStart
	if start == 0 {
		start = result.TimeStart
	}
	end := q.TimeEnd
	if end == 0 {
		end = result.TimeEnd
	}
	cut := compaction.LastEmittedTs
	if cut <= start || (end > 0 && cut >= end) {
		return
	}
	params["time_start"] = traceQueryFloatParamString(start)
	params["time_end"] = traceQueryFloatParamString(cut)
	if end > 0 {
		params["next_segment"] = fmt.Sprintf("time_start=%s time_end=%s", traceQueryFloatParamString(cut), traceQueryFloatParamString(end))
	} else {
		params["next_segment"] = "time_start=" + traceQueryFloatParamString(cut)
	}
}

// traceQueryPrimaryCompaction picks the typed truncation record that matches
// the result's canonical view, falling back to the first record when a
// composite view only carries sub-view compactions.
func traceQueryPrimaryCompaction(result tracequery.Result, q tracequery.Query) (tracequery.ViewCompaction, bool) {
	if len(result.Compactions) == 0 {
		return tracequery.ViewCompaction{}, false
	}
	view := traceQueryCanonicalView(result, q)
	for _, compaction := range result.Compactions {
		if compaction.View == view {
			return compaction, true
		}
	}
	return result.Compactions[0], true
}

func traceQueryRefinementRequiredFields(result tracequery.Result, q tracequery.Query) []string {
	var fields []string
	view := traceQueryCanonicalView(result, q)
	if view == "event_search" {
		if strings.TrimSpace(q.Pattern) == "" && len(q.Patterns) == 0 && len(q.EventNames) == 0 && len(q.TraceMarkActions) == 0 && len(q.EventFieldFilters) == 0 {
			fields = append(fields, "pattern")
		}
		if len(q.EventTypes) == 0 && len(q.EventNames) == 0 && len(q.TraceMarkActions) == 0 && len(q.EventFieldFilters) == 0 {
			fields = append(fields, "event_types")
		}
	}
	if (traceQueryEventSearchLimitReached(result, q) || traceQueryResultCompacted(result)) &&
		q.TimeStart == 0 && q.TimeEnd == 0 && q.LineStart == 0 && q.LineEnd == 0 {
		fields = append(fields, "time_start", "time_end")
	}
	return fields
}

func traceQuerySecondParamString(ts TraceSecond) string {
	if raw := strings.TrimSpace(ts.Raw()); raw != "" {
		return raw
	}
	return traceQueryFloatParamString(ts.Seconds())
}

func traceQueryFloatParamString(v float64) string {
	return strconv.FormatFloat(v, 'f', 6, 64)
}

func traceQueryEventTypesParamString(eventTypes []tracequery.EventType) string {
	if len(eventTypes) == 0 {
		return ""
	}
	out := make([]string, 0, len(eventTypes))
	for _, eventType := range eventTypes {
		if s := strings.TrimSpace(string(eventType)); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, ",")
}

func traceQueryMarkActionsParamString(actions []tracequery.TraceMarkAction) string {
	if len(actions) == 0 {
		return ""
	}
	out := make([]string, 0, len(actions))
	for _, action := range actions {
		if token := strings.TrimSpace(string(action)); token != "" {
			out = append(out, token)
		}
	}
	return strings.Join(out, ",")
}

func traceQueryShouldStreamEventSearch(p traceQueryParams) bool {
	view := strings.TrimSpace(p.View)
	if view != "" && view != "event_search" {
		return false
	}
	return true
}

func traceQueryBuildIndex(ctx context.Context, path string, p traceQueryParams, timeStart, timeEnd float64) (*tracequery.Index, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !traceQueryHasExplicitIndexWindow(p) {
		logging.TraceTiming(ctx, "phase=index_route view=%q policy=full reason=no_explicit_window bytes=%d", p.View, info.Size())
		return tracequery.BuildIndex(ctx, path)
	}
	opts := traceQueryWindowedIndexOptions(p, timeStart, timeEnd)
	if info.Size() < traceQueryWindowedIndexMinBytes {
		logging.TraceTiming(ctx, "phase=index_route view=%q policy=full_first reason=below_byte_threshold bytes=%d threshold=%d", p.View, info.Size(), traceQueryWindowedIndexMinBytes)
		return tracequery.BuildIndexFullFirst(ctx, path, 0, opts, func(retry tracequery.BuildOptions) (*tracequery.Index, error) {
			logging.TraceTiming(ctx, "phase=index_route view=%q policy=window_retry reason=event_limit scoped_pid=%d max_events=%d", p.View, retry.ScopePID, retry.MaxEvents)
			return traceQueryBuildWindowedIndex(ctx, path, p, timeStart, timeEnd, retry)
		})
	}
	logging.TraceTiming(ctx, "phase=index_route view=%q policy=window_first reason=at_byte_threshold bytes=%d threshold=%d", p.View, info.Size(), traceQueryWindowedIndexMinBytes)
	return traceQueryBuildWindowedIndex(ctx, path, p, timeStart, timeEnd, opts)
}

func traceQuerySoleIndexLimit(err error) *tracequery.IndexEventLimitError {
	return tracequery.SoleIndexLimit(err)
}

func traceQueryBuildWindowedIndex(ctx context.Context, path string, p traceQueryParams, timeStart, timeEnd float64, opts tracequery.BuildOptions) (*tracequery.Index, error) {
	// Relation-scope pruning is a fallback, not the default. First try the full
	// unpruned window with the caller's budget. Only a typed budget refusal on
	// a relation-scopeable causal-chain view permits pid-relation pruning.
	// Every fallback retains that same budget: the existing large-file policy
	// and the smaller full-index recovery policy remain distinct.
	wantRelationScoped := opts.RelationScoped
	opts.RelationScoped = false
	idx, buildErr := tracequery.BuildIndexWithOptions(tracequery.UseFrameWindowIndex(ctx, p.View), path, opts)
	if wantRelationScoped && traceQuerySoleIndexLimit(buildErr) != nil {
		opts.RelationScoped = true
		idx, buildErr = tracequery.BuildIndexWithOptions(ctx, path, opts)
	}
	// QF4 level 2: when the budget was exhausted BEFORE the request window
	// was covered (a denial the parse-side padding-tail degrade cannot save),
	// retry exactly once with window-proportional padding — the first build
	// keeps the historical fixed padding so healthy builds lose zero context.
	// The retry inherits whatever configuration just failed (including a
	// failed relation-scope retry above). If the retry fails too, the
	// original density denial is retained if the retry is also density-limited.
	// Physical/close/cancellation failures are never retried or hidden by it.
	if traceQuerySoleIndexLimit(buildErr) != nil {
		if retryOpts, ok := traceQueryReducedPaddingRetryOptions(p, opts, buildErr, timeStart, timeEnd); ok {
			logging.Warning("[trace_query] windowed index build exhausted its event budget before covering the request window (view=%s path=%s); retrying once with window-proportional padding before=%.6fs after=%.6fs (was before=%.6fs after=%.6fs)",
				firstNonEmptyTraceString(p.View, "window_stats"), path, retryOpts.TimePaddingBefore, retryOpts.TimePaddingAfter, opts.TimePaddingBefore, opts.TimePaddingAfter)
			if retryIdx, retryErr := tracequery.BuildIndexWithOptions(ctx, path, retryOpts); retryErr == nil {
				retryIdx.Caveats = append(retryIdx.Caveats, traceQueryReducedPaddingCaveat(retryOpts.TimePaddingBefore, retryOpts.TimePaddingAfter))
				return retryIdx, nil
			} else if traceQuerySoleIndexLimit(retryErr) == nil {
				return nil, retryErr
			}
		}
	}
	return idx, buildErr
}

// traceQueryWindowedIndexOptions builds the windowed BuildOptions for a
// large-trace heavy-view query, including the pid/thread-scoped MaxEvents raise.
// Pure and side-effect free so the scope/cap decision is unit-testable without
// materializing a multi-hundred-thousand-event fixture.
func traceQueryWindowedIndexOptions(p traceQueryParams, timeStart, timeEnd float64) tracequery.BuildOptions {
	timePadding := traceQueryWindowedIndexTimePadding(p.View)
	opts := tracequery.BuildOptions{
		TimeStart:            timeStart,
		TimeEnd:              timeEnd,
		TimeStartSet:         p.TimeStart.Set(),
		TimeEndSet:           p.TimeEnd.Set(),
		TimePaddingBefore:    timePadding,
		TimePaddingAfter:     timePadding,
		LineStart:            p.LineStart.Int(),
		LineEnd:              p.LineEnd.Int(),
		LinePaddingBefore:    200,
		LinePaddingAfter:     200,
		AllowWindowedParse:   true,
		CollectBlockInFlight: (p.View == "" || p.View == "window_stats") && p.TimeStart.Set() && p.TimeEnd.Set() && p.LineStart.Int() == 0 && p.LineEnd.Int() == 0,
	}
	// A single, deliberate pid/thread-scoped heavy view (the customer's pinned
	// pid+window root_cause_rank / wakeup_chain case) gets a larger, still
	// unpruned index from an explicit byte budget so a dense GB-trace window can
	// actually run instead of hitting the shared 250K event cap. The index stays
	// a full window (no relation pruning), so every view remains correct and the
	// higher cap cannot poison other queries — the cacheKey already encodes
	// MaxEvents. Unscoped / non-heavy calls are untouched (MaxEvents stays 0 →
	// the default cap), preserving byte-identical behavior for existing paths.
	if pid := p.PID.Int(); (pid > 0 || strings.TrimSpace(p.Thread) != "") && traceQueryIsHeavyView(p.View) {
		if scoped := traceQueryScopedIndexMaxEvents(); scoped > opts.MaxEvents {
			opts.MaxEvents = scoped
		}
		opts.ScopePID = pid
		opts.ScopeThread = strings.TrimSpace(p.Thread)
		// Gap 3 Step 2: for the two causal-chain views whose consumption is
		// provably a subset of {target pid + its scheduler wakers + binder},
		// additionally pid-relation-prune the index so even a very dense GB-trace
		// window fits. This is DELIBERATELY restricted to thread_timeline /
		// wakeup_chain — root_cause_rank / frame_root_cause_bundle / window_stats
		// consume whole-window × all-thread aggregates that pruning would
		// silently drop, so they keep the full (Step-1 byte-budgeted) index.
		// Thread-only scopes are accepted here because tracequery's discovery
		// pass prunes only after resolving the typed thread selector to a single
		// pid/tgid universe; ambiguous selectors degrade to unpruned + caveat.
		if traceQueryRelationScopedView(p.View) {
			opts.RelationScoped = true
			opts.ScopeMaxDepth = traceQueryRelationScopeMaxDepth(p)
		}
	}
	return opts
}

// traceQueryRelationScopedView reports whether a view's event consumption is a
// provable subset of the target pid's threads, their transitive scheduler
// wakers, and binder rows — the only views for which relation-scope index
// pruning is complete (verified design w9ffnwv29). Table-driven (E4): the
// flag lives on the tracequery view capacity table.
func traceQueryRelationScopedView(view string) bool {
	return tracequery.RelationScopedView(view)
}

// traceQueryRelationScopeMaxDepth returns the waker-closure depth for pass-1
// discovery: at least the wakeup-chain query's default MaxDepth (10) plus one
// buffer hop so the pruned index covers one level deeper than expandChain walks.
func traceQueryRelationScopeMaxDepth(p traceQueryParams) int {
	// Relation discovery intentionally covers one hop beyond the deepest
	// engine walk. The engine hard-clamps that walk to the wakeup-chain
	// capacity row, so the closure budget consumes the same authority instead
	// of maintaining a second literal.
	return tracequery.ViewCapacityFor("wakeup_chain").MaxDepth + 1
}

// traceQueryScopedIndexMaxEvents translates the scoped in-memory byte budget
// into an event ceiling. Returns 0 (meaning "use the default cap") if the
// budget is not configured above the default.
func traceQueryScopedIndexMaxEvents() int {
	if traceQueryScopedIndexMaxBytes <= 0 {
		return 0
	}
	return int(traceQueryScopedIndexMaxBytes / traceIndexEventSizeEstimateBytes)
}

func traceQueryHasExplicitIndexWindow(p traceQueryParams) bool {
	return p.TimeStart.Set() || p.TimeEnd.Set() || p.LineStart.Int() > 0 || p.LineEnd.Int() > 0
}

// traceQueryIndexTimePaddingFloorSeconds is the minimum context padding on
// each side of a windowed index build — enough to catch the wakeup edge /
// span-open marker immediately preceding a tight window without re-scanning
// a disproportionate tail.
const traceQueryIndexTimePaddingFloorSeconds = 0.050

// traceQueryIndexTimePaddingWindowRatio scales the padding with the request
// window so context stays proportionate: half the window on each side doubles
// the scanned range at most, regardless of how small the window is.
const traceQueryIndexTimePaddingWindowRatio = 0.5

// traceQueryWindowedIndexTimePadding returns the per-side index time padding
// for the FIRST windowed build attempt: the historical fixed per-view values,
// byte-identical to pre-2026-07-03 behavior. QF4 two-level policy: applying
// the window-proportional padding unconditionally silently shrank the
// pre-window visibility (open scheduler states, wakeup edges, span-open
// markers) for every healthy build that never came close to the event
// budget. The proportional value now lives EXCLUSIVELY on the single
// budget-exhaustion retry (traceQueryReducedIndexTimePadding), gated on a
// precise failure signal (IndexEventLimitError whose LastTs never reached
// the requested TimeEnd).
func traceQueryWindowedIndexTimePadding(view string) float64 {
	switch strings.TrimSpace(view) {
	case "event_search":
		return 0.050
	case "thread_timeline", "scheduler_latency_stats":
		return 0.250
	default:
		return 0.500
	}
}

// traceQueryReducedIndexTimePadding returns the window-proportional per-side
// padding for the single reduced-padding retry after a windowed build
// exhausted its event budget before covering the request window:
// min(viewCap, max(0.050, window*0.5)) — half the window per side, floored
// at the 50ms wakeup-context minimum, never above the per-view first-build
// value. ok=false when the call carries no complete [time_start,time_end]
// window (nothing to scale against), the window is degenerate, or the
// proportional value is not STRICTLY smaller than the current padding — a
// retry at unchanged padding would deterministically fail again.
func traceQueryReducedIndexTimePadding(p traceQueryParams, timeStart, timeEnd, current float64) (float64, bool) {
	if !p.TimeStart.Set() || !p.TimeEnd.Set() {
		return 0, false
	}
	window := timeEnd - timeStart
	if window <= 0 {
		return 0, false
	}
	padding := window * traceQueryIndexTimePaddingWindowRatio
	if padding < traceQueryIndexTimePaddingFloorSeconds {
		padding = traceQueryIndexTimePaddingFloorSeconds
	}
	if viewCap := traceQueryWindowedIndexTimePadding(p.View); padding > viewCap {
		padding = viewCap
	}
	if padding >= current {
		return 0, false
	}
	return padding, true
}

// traceQueryReducedPaddingRetryOptions decides whether a failed windowed
// build qualifies for the single reduced-padding retry (QF4) and returns the
// retry options. Precise trigger signals only: (1) the failure is a typed
// IndexEventLimitError; (2) the request window has a bounded TimeEnd the
// parse never reached (limitErr.LastTs < timeEnd — when the window WAS
// covered, the parse-side PaddingTruncated degrade already yields a usable
// index and shrinking padding adds nothing); (3) the proportional padding is
// strictly smaller than the padding that just failed. Everything except the
// paddings is preserved from the failed attempt (MaxEvents, scope, relation
// pruning), so this stays exactly one extra lever.
func traceQueryReducedPaddingRetryOptions(p traceQueryParams, opts tracequery.BuildOptions, buildErr error, timeStart, timeEnd float64) (tracequery.BuildOptions, bool) {
	limitErr := traceQuerySoleIndexLimit(buildErr)
	if limitErr == nil {
		return tracequery.BuildOptions{}, false
	}
	if !p.TimeEnd.Set() || limitErr.LastTs >= timeEnd {
		return tracequery.BuildOptions{}, false
	}
	padding, ok := traceQueryReducedIndexTimePadding(p, timeStart, timeEnd, opts.TimePaddingBefore)
	if !ok {
		return tracequery.BuildOptions{}, false
	}
	retry := opts
	retry.TimePaddingBefore = padding
	// A complete trace span needs the closing endpoint that follows its B/S
	// marker. For span-pairing views, shrinking the tail together with the
	// prefix can make the retry cover the literal request window while cutting
	// off the very E/F endpoint the view exists to resolve. Keep the original
	// after-padding for those typed views. If that tail itself exhausts the
	// budget after TimeEnd, BuildIndex's existing padding-tail truncation still
	// returns the longest verified prefix; no endpoint or duration is guessed.
	if !traceQueryNeedsSpanPairingTail(p) {
		retry.TimePaddingAfter = padding
	}
	return retry, true
}

func traceQueryNeedsSpanPairingTail(p traceQueryParams) bool {
	if strings.EqualFold(strings.TrimSpace(p.View), "span_window") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(p.View), "recipe") && strings.EqualFold(strings.TrimSpace(p.RecipeName), "span_locate")
}

// traceQueryReducedPaddingCaveat is the Result-caveat note attached (via
// Index.Caveats) to an index that was rebuilt on the reduced-padding retry,
// so the model knows the context margin around the request window is thinner
// than the per-view default.
func traceQueryReducedPaddingCaveat(before, after float64) string {
	if before == after {
		return fmt.Sprintf("index rebuilt with reduced padding ±%.4fs (window-proportional) after budget exhaustion", before)
	}
	return fmt.Sprintf("index rebuilt with reduced padding before=%.4fs after=%.4fs after budget exhaustion; the span-pairing tail was preserved to search for a closing endpoint", before, after)
}

func (t *TraceQuery) maybeLargeTraceHeavyViewGuard(ctx *types.BusContext, p traceQueryParams, path, sourceLabel string) (types.ToolResult, bool) {
	info, err := os.Stat(path)
	if err != nil || info.Size() < traceQueryWindowedIndexMinBytes || !traceQueryIsHeavyView(p.View) ||
		traceQueryHasBoundedTraceScope(p) || traceQueryHasPatternOrSpanScope(p) {
		return types.ToolResult{}, false
	}
	// Render the example and the retry hint from the same resolved call.
	next := p
	traceQueryApplyEventSearchFallback(&next, true)
	summary := traceQueryHeavyViewGuardSummary(path, sourceLabel, p, next, info.Size())
	preview, rawRef := StoreBlob(ctx, t.Name(), summary)
	return types.ToolResult{
		ToolName:   t.Name(),
		Success:    true,
		Summary:    preview,
		RawRef:     rawRef,
		Refinement: traceQueryParamsRefinement(ctx, "trace_query_heavy_view_requires_scope", next, sourceLabel, path, true, []string{"pattern"}),
		Timestamp:  time.Now(),
	}, true
}

// traceQueryIsHeavyView is table-driven (E4): every view except the two
// streaming channels (event_search, window_sweep) is heavy, and the flag
// lives on the tracequery view capacity table so the tool and engine cannot
// drift.
func traceQueryIsHeavyView(view string) bool {
	return tracequery.IsHeavyView(view)
}

// traceQueryHasPatternOrSpanScope reports whether the call carries a
// pattern/span selector a narrowing path can use (the auto-window path for
// its views, or span-derived windows inside tracequery.Run). Such calls are
// not genuinely unbounded, so the heavy-view guard must let them run.
func traceQueryHasPatternOrSpanScope(p traceQueryParams) bool {
	return strings.TrimSpace(firstNonEmptyTraceString(p.Pattern, p.SpanName)) != "" || len(p.Patterns) > 0
}

func traceQueryHasBoundedTraceScope(p traceQueryParams) bool {
	return p.TimeStart.Set() ||
		p.TimeEnd.Set() ||
		p.LineStart.Int() > 0 ||
		p.LineEnd.Int() > 0
}

// traceQueryFullArtifactScopeCoverageObservation mints physical scope
// authority only on the pure core path after the engine confirms that its
// index was not windowed. Pattern/span/recipe calls are excluded because they
// may derive a local analysis window inside a full physical scan. PID/thread,
// event-family filters, and output limits remain allowed: they constrain the
// requested relation, not the artifact's time/line boundary. Completeness of
// those filtered values remains the separate EnumerationAuthority contract.
func traceQueryFullArtifactScopeCoverageObservation(
	result tracequery.Result,
	p traceQueryParams,
	sourceLabel, payloadRef, rawRef string,
	observedAt time.Time,
	query ...tracequery.Query,
) (types.ObservationRecord, bool) {
	eventSearchProvesFullArtifact := result.EventSearchCoverage != nil &&
		result.EventSearchCoverage.ScopeKind == tracequery.EventSearchScopeArtifact &&
		result.EventSearchCoverage.ScopeComplete
	if !eventSearchProvesFullArtifact && (result.IndexWindowed ||
		traceQueryHasBoundedTraceScope(p) ||
		traceQueryHasPatternOrSpanScope(p) ||
		strings.TrimSpace(p.RecipeName) != "") {
		return types.ObservationRecord{}, false
	}
	view := strings.TrimSpace(tracequery.CanonicalViewName(result.View))
	if view == "" {
		return types.ObservationRecord{}, false
	}
	ref := traceQueryObservationPublicationSource(result, sourceLabel, payloadRef, rawRef, "", query...)
	if ref.Kind != types.ObservationSourceRuntimeArtifact {
		return types.ObservationRecord{}, false
	}
	scope := traceQueryObservationScope(result, payloadRef, rawRef)
	if publicationScope := traceQueryObservationPublicationScope(ref); publicationScope != "" {
		scope = publicationScope
	}
	return types.ObservationRecord{
		ID:              fmt.Sprintf("trace_query:%s#runtime_artifact_scope_coverage", scope),
		Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard,
		ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		ClaimKey:        types.RuntimeArtifactScopeCoveragePredicate + ":" + view,
		Subject:         ref.ArtifactID,
		Predicate:       types.RuntimeArtifactScopeCoveragePredicate,
		Object:          string(types.RuntimeArtifactScopeFullArtifact),
		Value:           view,
		Summary:         fmt.Sprintf("%s scanned the complete artifact time/line domain; relation enumeration authority remains independent", view),
		RichNotes: []string{
			"coverage_source=" + string(types.RuntimeArtifactScopeCoverageModelQuery),
			"index_windowed=false",
			"enumeration_authority=independent",
		},
		ObservedAt: observedAt.Format("2006-01-02T15:04:05Z07:00"),
		Scope:      string(types.RuntimeArtifactScopeFullArtifact),
		Confidence: 1,
	}, true
}

func traceQueryHeavyViewGuardSummary(path, sourceLabel string, p, next traceQueryParams, size int64) string {
	view := firstNonEmptyTraceString(p.View, "window_stats")
	var b strings.Builder
	fmt.Fprintf(&b, "[trace_query params: view=%s source=%s path=%s origin=runtime_artifact artifact_id=%s artifact_kind=trace mode=large_trace_heavy_view_guard thread=%s pid=%s pattern=%s span_name=%s platform=%s trace_flavor=%s]\n",
		sanitizeForBanner(view),
		sourceLabel,
		sanitizeForBanner(path),
		traceQueryArtifactID(sourceLabel),
		sanitizeForBanner(p.Thread),
		positiveIntBannerValue(p.PID.Int()),
		sanitizeForBanner(p.Pattern),
		sanitizeForBanner(p.SpanName),
		sanitizeForBanner(p.Platform),
		sanitizeForBanner(p.TraceFlavor),
	)
	b.WriteString("# Trace Query: large trace guard\n\n")
	fmt.Fprintf(&b, "source=%s size_bytes=%d requested_view=%s\n", sanitizeForBanner(path), size, sanitizeForBanner(view))
	b.WriteString("guard=heavy trace view was not expanded without a bounded time/line/span/pattern scope. A thread or pid alone can still require scanning millions of scheduler events.\n")
	fmt.Fprintf(&b, "next_call_hint=first narrow the trace with trace_query(view=%q, pattern=\"<frame id / jank id / exact timestamp / span label>\", event_types=%q, limit=%d), or trace_query(view=\"span_window\", span_name=\"<span label>\"), then rerun this same view with time_start/time_end or line_start/line_end. For jank/stall analysis, use frame/span-derived windows or roughly %.0f-%.0fms coverage windows before trying sub-%.0fms micro-probes.\n",
		next.View, next.EventTypes, next.Limit.Int(),
		traceQueryPreferredCoverageWindowMinSeconds*1000,
		traceQueryPreferredCoverageWindowMaxSeconds*1000,
		traceQueryMicroWindowProbeSeconds*1000)
	if p.PID.Int() > 0 {
		fmt.Fprintf(&b, "target_hint=after selecting a window, rerun trace_query(view=%q, pid=%d, time_start=<seconds>, time_end=<seconds>).\n", sanitizeForBanner(view), p.PID.Int())
	} else if strings.TrimSpace(p.Thread) != "" {
		fmt.Fprintf(&b, "target_hint=after selecting a window, rerun trace_query(view=%q, thread=%q, time_start=<seconds>, time_end=<seconds>).\n", sanitizeForBanner(view), sanitizeForBanner(p.Thread))
	}
	b.WriteString("window_carryover_hint=if a previous trace_query result already showed a selected_window, keep that same time_start/time_end on subsequent scheduler/root-cause/resource views.\n")
	return b.String()
}

// traceQuerySourceAdaptation records a deterministic compatibility repair
// applied before trace_query resolves its source. It is deliberately kept out
// of the engine query: the canonical Source/Path values replace the malformed
// model parameters, while this record exists only to teach the caller the
// cheaper form for subsequent calls.
type traceQuerySourceAdaptation struct {
	LogicalID       string
	CanonicalSource string
	CanonicalPath   string
}

type traceQueryLogicalArtifactCandidate struct {
	resolved string
	source   string
	attached bool
	info     os.FileInfo
}

// traceQueryAdaptLogicalArtifactPath accepts one narrow compatibility shape:
// a model copied a runtime-artifact selection id into source=path/path. A
// logical id is never sent through filesystem resolution. Instead, it must
// match exactly one item in the current typed selection view and that item must
// resolve, through typed carriers plus stat verification, to exactly one
// physical trace artifact. Zero/many candidates fail closed.
func traceQueryAdaptLogicalArtifactPath(ctx *types.BusContext, p traceQueryParams) (traceQueryParams, *traceQuerySourceAdaptation, *types.ToolResult) {
	logicalID := strings.TrimSpace(p.Path)
	if !traceQueryRuntimeArtifactSelectionIDRE.MatchString(logicalID) {
		return p, nil, nil
	}
	source := strings.TrimSpace(p.Source)
	if source != "" && source != "path" && source != "attached_trace" {
		return p, nil, traceQueryLogicalArtifactIDReject(
			"trace_query_runtime_artifact_id_invalid_source",
			fmt.Sprintf("trace_query did not treat logical path %q as a filesystem path: source=%q is not a supported trace source. Retry with source=\"attached_trace\" and no path for the current attachment, or source=\"path\" with the typed trace item's source value.", logicalID, source),
			logicalID,
		)
	}

	view := traceQueryRuntimeArtifactSelectionView(ctx)
	var matches []types.RuntimeArtifactSelectionItem
	for _, item := range view.Items {
		if strings.EqualFold(strings.TrimSpace(item.ID), logicalID) {
			matches = append(matches, item)
		}
	}
	if len(matches) != 1 {
		return p, nil, traceQueryLogicalArtifactIDReject(
			"trace_query_runtime_artifact_id_unknown",
			fmt.Sprintf("trace_query did not treat logical path %q as a filesystem path: it does not name exactly one item in the current typed runtime-artifact selection set.%s", logicalID, traceQueryRuntimeArtifactSelectionHint(view)),
			logicalID,
		)
	}
	item := matches[0]
	if item.Kind != "trace" {
		return p, nil, traceQueryLogicalArtifactIDReject(
			"trace_query_runtime_artifact_id_wrong_kind",
			fmt.Sprintf("trace_query did not treat logical path %q as a filesystem path: the current typed item has kind=%q, not trace. Use the trace item's source with trace_query; keep log artifacts on the log evidence lane.%s", logicalID, item.Kind, traceQueryRuntimeArtifactSelectionHint(view)),
			logicalID,
		)
	}

	candidates := traceQueryLogicalArtifactCandidates(ctx, item)
	if len(candidates) != 1 {
		if len(candidates) == 0 {
			return p, nil, traceQueryLogicalArtifactIDReject(
				"trace_query_runtime_artifact_id_unresolved",
				fmt.Sprintf("trace_query recognized logical id %q as the current typed trace item (source=%q, carriers=%s), but it has no stat-verified attached blob or trace path. Reattach the trace and call source=\"attached_trace\" without path, or call source=\"path\" with an existing trace file.", logicalID, item.Source, strings.Join(item.Carriers, "+")),
				logicalID,
			)
		}
		names := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			names = append(names, fmt.Sprintf("%q", candidate.resolved))
		}
		return p, nil, traceQueryLogicalArtifactIDReject(
			"trace_query_runtime_artifact_id_ambiguous",
			fmt.Sprintf("trace_query recognized logical id %q, but its typed carriers map to multiple physical trace files: %s. Auto-compatibility refuses to guess. Retry with source=\"attached_trace\" and no path for the current attachment, or source=\"path\" and one exact file path.", logicalID, strings.Join(names, ", ")),
			logicalID,
		)
	}
	// A perf_trace:<producer> item identifies a structured view of an
	// attachment, not a capture path. The mutable PerfBundle proves that it
	// came from the attached channel, but its generic producer token cannot
	// distinguish that capture from additional request-referenced trace files.
	// Keep the convenience repair only while the whole typed view resolves to
	// one physical trace. A direct attached_trace/attachment carrier remains an
	// exact channel identity and does not need this extra inventory gate.
	if candidates[0].attached && traceQuerySelectionItemIsPerfAlias(item) {
		physical := traceQueryPhysicalTraceCandidates(ctx, view)
		if len(physical) > 1 {
			names := make([]string, 0, len(physical))
			for _, candidate := range physical {
				names = append(names, fmt.Sprintf("%q", candidate.resolved))
			}
			return p, nil, traceQueryLogicalArtifactIDReject(
				"trace_query_runtime_artifact_id_ambiguous",
				fmt.Sprintf("trace_query recognized logical perf alias %q, but the current typed selection resolves to multiple physical trace files: %s. A producer alias does not identify one capture, so auto-compatibility refuses to guess. Retry with source=\"attached_trace\" and no path for the current attachment, or source=\"path\" and one exact file path.", logicalID, strings.Join(names, ", ")),
				logicalID,
			)
		}
	}

	candidate := candidates[0]
	adaptation := &traceQuerySourceAdaptation{LogicalID: logicalID}
	if candidate.attached {
		p.Source = "attached_trace"
		p.Path = ""
		adaptation.CanonicalSource = "attached_trace"
		logging.Warning("[trace_query] source=path logical typed artifact id %q auto-resolved to the single physical attached trace; canonical next call is source=attached_trace with no path", logicalID)
		return p, adaptation, nil
	}
	p.Source = "path"
	p.Path = candidate.source
	adaptation.CanonicalSource = "path"
	adaptation.CanonicalPath = candidate.source
	logging.Warning("[trace_query] source=path logical typed artifact id %q auto-resolved to the single stat-verified typed source %q", logicalID, candidate.source)
	return p, adaptation, nil
}

func traceQueryRuntimeArtifactSelectionView(ctx *types.BusContext) types.RuntimeArtifactSelectionView {
	if ctx == nil {
		return types.RuntimeArtifactSelectionViewFromAgentContext(nil)
	}
	var perf *types.PerfBundle
	if ctx.Mutable != nil {
		perf = ctx.Mutable.PerfTrace()
	}
	return types.RuntimeArtifactSelectionViewFromAgentContext(&types.AgentContext{
		Mutable:                  ctx.Mutable,
		RuntimeArtifactPreflight: ctx.RuntimeArtifactPreflight,
		AttachedLog:              ctx.AttachedLog,
		AttachedHitrace:          ctx.AttachedHitrace,
		AttachedTraceMaterial:    ctx.AttachedTraceMaterial,
		TraceInputPreparer:       ctx.TraceInputPreparer,
		AttachedHitraceSource:    ctx.AttachedHitraceSource,
		AnalysisIR:               ctx.AnalysisIR,
		PerfTrace:                perf,
	})
}

func traceQueryLogicalArtifactCandidates(ctx *types.BusContext, item types.RuntimeArtifactSelectionItem) []traceQueryLogicalArtifactCandidate {
	var out []traceQueryLogicalArtifactCandidate
	appendCandidate := func(candidate traceQueryLogicalArtifactCandidate) {
		if traceQueryPathIsWindowsNamedPipe(candidate.source, candidate.resolved) {
			return
		}
		info, err := os.Stat(candidate.resolved)
		if err != nil || info.IsDir() {
			return
		}
		candidate.info = info
		for _, prior := range out {
			if filepath.Clean(prior.resolved) == filepath.Clean(candidate.resolved) || os.SameFile(prior.info, info) {
				return
			}
		}
		out = append(out, candidate)
	}

	if traceQuerySelectionItemMapsToAttachedTrace(ctx, item) {
		if path, ok := resolveAttachedTraceQueryPath(ctx); ok {
			appendCandidate(traceQueryLogicalArtifactCandidate{resolved: path, source: "attached_trace", attached: true})
		}
	}
	if types.RuntimeArtifactPathKind(item.Source) == "trace" {
		appendCandidate(traceQueryLogicalArtifactCandidate{
			resolved: resolveToolPath(ctx, item.Source),
			source:   item.Source,
		})
	}
	return out
}

func traceQueryPhysicalTraceCandidates(ctx *types.BusContext, view types.RuntimeArtifactSelectionView) []traceQueryLogicalArtifactCandidate {
	var out []traceQueryLogicalArtifactCandidate
	for _, item := range view.Items {
		if item.Kind != "trace" {
			continue
		}
		for _, candidate := range traceQueryLogicalArtifactCandidates(ctx, item) {
			duplicate := false
			for _, prior := range out {
				if filepath.Clean(prior.resolved) == filepath.Clean(candidate.resolved) || os.SameFile(prior.info, candidate.info) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				out = append(out, candidate)
			}
		}
	}
	return out
}

func traceQuerySelectionItemIsPerfAlias(item types.RuntimeArtifactSelectionItem) bool {
	directAttachment := false
	perfAlias := false
	for _, carrier := range item.Carriers {
		switch strings.TrimSpace(carrier) {
		case "attachment", "attached_trace":
			directAttachment = true
		case "perf_trace", "mutable_perf_trace":
			perfAlias = true
		}
	}
	return perfAlias && !directAttachment
}

func traceQuerySelectionItemMapsToAttachedTrace(ctx *types.BusContext, item types.RuntimeArtifactSelectionItem) bool {
	if ctx == nil {
		return false
	}
	for _, carrier := range item.Carriers {
		switch strings.TrimSpace(carrier) {
		case "attachment", "attached_trace":
			return true
		}
	}
	var perf *types.PerfBundle
	if ctx.Mutable != nil {
		perf = ctx.Mutable.PerfTrace()
	}
	if perf == nil || traceQueryPerfArtifactSelectionSource(perf) != strings.TrimSpace(item.Source) {
		return false
	}
	for _, carrier := range item.Carriers {
		switch strings.TrimSpace(carrier) {
		case "perf_trace", "mutable_perf_trace":
			return true
		}
	}
	return false
}

func traceQueryPerfArtifactSelectionSource(perf *types.PerfBundle) string {
	if perf == nil || strings.TrimSpace(perf.Meta.Source) == "" {
		return "perf_trace"
	}
	return "perf_trace:" + strings.TrimSpace(perf.Meta.Source)
}

func traceQueryRuntimeArtifactSelectionHint(view types.RuntimeArtifactSelectionView) string {
	if len(view.Items) == 0 {
		return " No current typed runtime artifacts are available."
	}
	parts := make([]string, 0, len(view.Items))
	for i, item := range view.Items {
		if i >= 8 {
			parts = append(parts, fmt.Sprintf("... %d more", len(view.Items)-i))
			break
		}
		parts = append(parts, fmt.Sprintf("id=%s kind=%s source=%q", item.ID, item.Kind, item.Source))
	}
	return " Current typed items: " + strings.Join(parts, "; ") + "."
}

func traceQueryLogicalArtifactIDReject(code, summary, logicalID string) *types.ToolResult {
	return &types.ToolResult{
		ToolName: "trace_query",
		Success:  false,
		Summary:  summary,
		Repair: &types.ToolRepair{
			Code:   code,
			Hint:   "Use source=\"attached_trace\" with no path for the current attached trace. For a filesystem trace, use source=\"path\" with the typed item's source value, never its runtime_artifact:<id>.",
			Fields: []string{"source", "path"},
			Metadata: map[string]string{
				"logical_artifact_id": logicalID,
				"next_tool":           "trace_query",
			},
		},
		Timestamp: time.Now(),
	}
}

func traceQueryAnnotateSourceAdaptation(result *types.ToolResult, adaptation *traceQuerySourceAdaptation) {
	if result == nil || adaptation == nil || strings.TrimSpace(adaptation.LogicalID) == "" {
		return
	}
	next := `source="attached_trace" path=<omit>`
	if adaptation.CanonicalSource == "path" {
		next = fmt.Sprintf(`source="path" path=%q`, adaptation.CanonicalPath)
	}
	note := fmt.Sprintf("[trace_query source compatibility: logical_id=%s auto_resolved=true resolved_source=%s mapping=current_typed_selection+single_physical_trace canonical_next_call=%s]", adaptation.LogicalID, adaptation.CanonicalSource, next)
	if strings.Contains(result.Summary, note) {
		return
	}
	if strings.TrimSpace(result.Summary) == "" {
		result.Summary = note
		return
	}
	result.Summary = note + "\n" + result.Summary
}

func resolveTraceQuerySource(ctx *types.BusContext, p traceQueryParams) (string, string, *types.ToolResult) {
	adapted, _, reject := traceQueryAdaptLogicalArtifactPath(ctx, p)
	if reject != nil {
		return "", strings.TrimSpace(p.Source), reject
	}
	p = adapted
	source := strings.TrimSpace(p.Source)
	if source == "" {
		if strings.TrimSpace(p.Path) == "" || traceQueryPathDefaultsToAttachedTrace(ctx, p.Path) {
			source = "attached_trace"
		} else {
			source = "path"
		}
	}
	if source == "path" && traceQueryPathDefaultsToAttachedTrace(ctx, p.Path) {
		source = "attached_trace"
	}
	if source == "attached_trace" {
		if path, ok := resolveAttachedTraceQueryPath(ctx); ok {
			return path, "attached_trace", nil
		}
		// Mechanical repair (customer friction 2026-07-03): when no
		// attached blob exists but the call already names a real trace
		// FILE, the model meant the referenced-by-path artifact — fall
		// back to source=path with the model's own params instead of
		// burning a retry round teaching it to flip one enum. Purely
		// deterministic: nothing is guessed, the path is model-supplied
		// and stat-verified.
		if candidate := strings.TrimSpace(p.Path); candidate != "" {
			resolved := resolveToolPath(ctx, candidate)
			if traceQueryPathIsWindowsNamedPipe(candidate, resolved) {
				return "", source, traceQueryNamedPipePathReject(candidate)
			}
			if info, err := os.Stat(resolved); err == nil && !info.IsDir() {
				logging.Warning("[trace_query] source=attached_trace has no attached blob; auto-resolved to source=path for %q", candidate)
				source = "path"
			}
		}
		if source == "attached_trace" {
			// Adversarial-review QF1' (2026-07-03): the auto-resolve lane
			// below exists ONLY for calls that named no path at all. When the
			// model DID pass an explicit path and it failed the stat check in
			// the lane above, silently substituting a different file would
			// answer about the wrong trace (e.g. the user names a fresh
			// capture that does not exist yet and quietly gets results from
			// an old one). Reject instead; known referenced artifacts are
			// surfaced as a hint only, never auto-adopted. The gate is a
			// precise signal: a single empty-string check on the param.
			if explicit := strings.TrimSpace(p.Path); explicit != "" {
				summary := fmt.Sprintf(
					"trace_query source=attached_trace has no attached trace blob, and the explicitly provided path %q does not resolve to an existing trace file. An explicit path is never silently replaced with a different artifact.",
					explicit,
				)
				if hints := attachedTraceQueryReferencedArtifactCandidates(ctx); len(hints) > 0 {
					names := make([]string, 0, len(hints))
					for _, hint := range hints {
						names = append(names, fmt.Sprintf("%q", hint.display))
					}
					summary += " Known referenced trace artifacts (hint only): " + strings.Join(names, ", ") + "."
				}
				summary += " Re-issue trace_query with source=\"path\" and an existing trace file, or attach one via --htrace/--atrace."
				return "", source, &types.ToolResult{
					ToolName:  "trace_query",
					Success:   false,
					Summary:   summary,
					Timestamp: time.Now(),
				}
			}
			// Mechanical repair, second lane (customer friction 2026-07-03,
			// donghu session): the model called source=attached_trace WITHOUT
			// a path because the CLI's main-attachment banner presented a
			// request-referenced trace file as "attached" — but that artifact
			// is a plain file on disk, not an --htrace/--atrace blob, so the
			// branch above found nothing and the call burned a retry round.
			// Recover from typed carriers only (RuntimeArtifactPreflight and
			// AnalysisIR structured fields; RawRequest is never read) and
			// accept ONLY when exactly one stat-verified trace file remains —
			// a precise integer-count gate, nothing fuzzy decides the path.
			candidates := attachedTraceQueryReferencedArtifactCandidates(ctx)
			if len(candidates) == 1 {
				logging.Warning("[trace_query] source=attached_trace has no attached blob; auto-resolved to the single request-referenced trace artifact %q from typed analysis carriers", candidates[0].display)
				return candidates[0].resolved, "path", nil
			}
			summary := "trace_query requires an attached trace blob, but none is available. Use source=\"path\" with an explicit trace file, or attach one via --htrace/--atrace."
			if len(candidates) > 1 {
				names := make([]string, 0, len(candidates))
				for _, candidate := range candidates {
					names = append(names, fmt.Sprintf("%q", candidate.display))
				}
				summary += " Multiple referenced trace artifacts were detected: " + strings.Join(names, ", ") + ". Re-issue trace_query with source=\"path\" and path set to exactly one of them."
			}
			return "", source, &types.ToolResult{
				ToolName:  "trace_query",
				Success:   false,
				Summary:   summary,
				Timestamp: time.Now(),
			}
		}
	}
	if strings.TrimSpace(p.Path) == "" {
		return "", source, &types.ToolResult{
			ToolName:  "trace_query",
			Success:   false,
			Summary:   "trace_query source=path requires a non-empty path",
			Timestamp: time.Now(),
		}
	}
	resolved := resolveToolPath(ctx, p.Path)
	if traceQueryPathIsWindowsNamedPipe(strings.TrimSpace(p.Path), resolved) {
		return "", source, traceQueryNamedPipePathReject(strings.TrimSpace(p.Path))
	}
	info, statErr := os.Stat(resolved)
	if os.IsNotExist(statErr) && traceQueryAttachedSourceAvailable(ctx) {
		// The model selected a stale/mistyped alias while the run still owns a
		// canonical attached trace. Never silently substitute that trace, but
		// also do not turn this selector error into a run-wide physical-input
		// terminal. A typed, non-terminal repair lets the model explicitly
		// retry source=attached_trace.
		raw := strings.TrimSpace(p.Path)
		summary := fmt.Sprintf(
			"trace_query explicit path %q does not exist, while a canonical attached trace is available. The path was not silently replaced; retry with source=\"attached_trace\" or provide the exact existing path.",
			raw,
		)
		return "", source, &types.ToolResult{
			ToolName: "trace_query",
			Success:  false,
			Summary:  summary,
			Repair: &types.ToolRepair{
				Code:   tracequery.TraceInputAdmissionCodeSourceUnavailable,
				Hint:   summary,
				Fields: []string{"source", "path"},
				Metadata: map[string]string{
					"status": types.ToolRepairStatusActionRecommended,
					"stage":  types.ToolRepairStageTraceSourceSelection,
					"path":   raw,
					"source": source,
				},
			},
			Timestamp: time.Now(),
		}
	}
	if statErr == nil && info.IsDir() {
		return "", source, &types.ToolResult{
			ToolName: "trace_query",
			Success:  false,
			Summary: fmt.Sprintf(
				"trace_query source=path requires a trace file, but path %q resolves to a directory. Use source=\"attached_trace\" for the current attached --htrace/--atrace blob, or pass an explicit .systrace/.htrace/.atrace/.perftrace/.tracebundle.json file.",
				strings.TrimSpace(p.Path),
			),
			Timestamp: time.Now(),
		}
	}
	return resolved, "path", nil
}

func traceQueryPathIsWindowsNamedPipe(raw, resolved string) bool {
	return filegeneration.IsWindowsNamedPipePath(raw) || filegeneration.IsWindowsNamedPipePath(resolved)
}

func traceQueryNamedPipePathReject(path string) *types.ToolResult {
	result := traceQueryInputAdmissionFailure(path, &tracequery.TraceInputAdmissionError{
		Code:   tracequery.TraceInputAdmissionCodeSourceUnavailable,
		Path:   strings.TrimSpace(path),
		Reason: "Windows named-pipe namespace paths are not regular trace files and were rejected before filesystem probing",
	})
	return &result
}

func resolveAttachedTraceQueryPath(ctx *types.BusContext) (string, bool) {
	if ctx != nil && ctx.AttachedTraceMaterial != nil {
		return ctx.AttachedTraceMaterial.QueryPath(), true
	}
	if ctx != nil && strings.TrimSpace(ctx.WorkDir) != "" {
		blob := filepath.Join(ctx.WorkDir, promptctx.AttachedTraceBlobName)
		if _, err := os.Stat(blob); err == nil {
			return blob, true
		}
	}
	if ctx != nil && strings.TrimSpace(ctx.AttachedHitrace) != "" {
		ref := storeStableTraceBlob(ctx.WorkDir, promptctx.AttachedTraceBlobName, ctx.AttachedHitrace)
		if strings.TrimSpace(ref) != "" {
			return ref, true
		}
	}
	return "", false
}

// attachedTraceReferencedCandidate pairs the typed-carrier spelling of a
// request-referenced trace artifact (kept for the error/hint surface so the
// model can copy it into `path` verbatim) with its stat-verified resolved
// filesystem path.
type attachedTraceReferencedCandidate struct {
	display  string
	resolved string
}

// attachedTraceQueryReferencedArtifactCandidates collects trace artifacts the
// current turn REFERENCES by path rather than attaches as an --htrace/--atrace
// blob. Inputs are typed carriers only:
//
//   - BusContext.RuntimeArtifactPreflight (deterministic run-entry detector;
//     Carrier=="attachment" entries are skipped because the attached-blob lane
//     in resolveAttachedTraceQueryPath already owns them), and
//   - AnalysisIR structured fields (RequiredFileHints, ExactTargets, the
//     entity lanes, EvidencePlan.RequiredFiles).
//
// RawRequest prose is never consulted. Every candidate must be path-shaped
// with artifact family "trace" per types.RuntimeArtifactPathKind AND resolve
// (via resolveToolPath) to an existing regular file; results are deduplicated
// first by cleaned resolved-path string (fast layer) and then by os.SameFile
// physical identity (adversarial-review QF2', 2026-07-03: symlinked or
// case-variant spellings of ONE physical file must not read as two candidates
// and falsely fail the caller's exact-one gate). The caller applies the
// exact-one count gate — this function only gathers, it never picks.
func attachedTraceQueryReferencedArtifactCandidates(ctx *types.BusContext) []attachedTraceReferencedCandidate {
	return traceQueryReferencedArtifactCandidates(ctx, nil)
}

// selected is a producer-held successful selection, never a cache candidate.
// It lets the supplement recognize that exact named original without making
// an unqualified outer archive an alias for any selected member.
func traceQueryReferencedArtifactCandidates(ctx *types.BusContext, selected *attachment.TraceMaterial) []attachedTraceReferencedCandidate {
	if ctx == nil {
		return nil
	}
	var raw []string
	profile := types.NormalizeRuntimeArtifactPreflightProfile(ctx.RuntimeArtifactPreflight)
	for _, artifact := range profile.Artifacts {
		if artifact.Carrier == "attachment" {
			continue
		}
		if artifact.RuntimeArtifactKind() == "trace" {
			raw = append(raw, artifact.Source)
		}
	}
	if ir := ctx.AnalysisIR; ir != nil {
		hints := ir.RequestModel.AnalyzerHints
		for _, hint := range hints.RequiredFileHints {
			raw = append(raw, hint.Path)
		}
		raw = append(raw, hints.ExactTargets...)
		raw = append(raw, hints.MentionedEntities...)
		raw = append(raw, hints.PrimaryEntities...)
		raw = append(raw, hints.Entities...)
		raw = append(raw, ir.EvidencePlan.RequiredFiles...)
	}
	seen := map[string]bool{}
	var out []attachedTraceReferencedCandidate
	var outInfos []os.FileInfo
	for _, value := range raw {
		tokens := traceQueryReferencedTraceTokens(ctx, value)
		if selected != nil {
			named := strings.TrimSpace(value)
			if named != "" && selected.MatchesSelection(resolveToolPath(ctx, named), selected.ArchiveMember()) {
				tokens = append(tokens, named)
			}
		}
		for _, token := range tokens {
			resolved := resolveToolPath(ctx, token)
			if traceQueryPathIsWindowsNamedPipe(token, resolved) {
				continue
			}
			// Use the prepared coordinate only as a dedupe identity. Keep the
			// actual selection for Prepare to check its first-bound symlink
			// target; replacing it here could silently select another capture.
			identity := traceQueryPreparedNamedPath(ctx, resolved)
			if selected != nil && selected.MatchesSelection(resolved, selected.ArchiveMember()) {
				identity = selected.QueryPath()
			}
			info, err := os.Stat(identity)
			if err != nil || info.IsDir() {
				continue
			}
			key := filepath.Clean(identity)
			if abs, absErr := filepath.Abs(key); absErr == nil {
				key = filepath.Clean(abs)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			// Second dedupe layer: os.SameFile on the stat we already hold.
			// Distinct spellings (symlink, case-insensitive filesystem) of one
			// physical file carry distinct string keys but identical identity.
			// Candidate counts are single digits, so the pairwise scan is free.
			samePhysicalFile := false
			for _, prior := range outInfos {
				if os.SameFile(prior, info) {
					samePhysicalFile = true
					break
				}
			}
			if samePhysicalFile {
				continue
			}
			outInfos = append(outInfos, info)
			out = append(out, attachedTraceReferencedCandidate{display: token, resolved: resolved})
		}
	}
	return out
}

func traceQueryPathDefaultsToAttachedTrace(ctx *types.BusContext, rawPath string) bool {
	if !traceQueryAttachedSourceAvailable(ctx) {
		return false
	}
	raw := strings.TrimSpace(rawPath)
	if raw == "" || raw == "." || raw == "./" {
		return true
	}
	resolved := filepath.Clean(resolveToolPath(ctx, raw))
	if !filepath.IsAbs(resolved) {
		if abs, err := filepath.Abs(resolved); err == nil {
			resolved = filepath.Clean(abs)
		}
	}
	if ctx != nil && ctx.AttachedTraceMaterial != nil {
		m := ctx.AttachedTraceMaterial
		if m.MatchesPath(resolved) {
			return true
		}
	}
	// The prompt exposes the current session's immutable attachment snapshot
	// as <WorkDir>/attached_trace.txt, and models commonly pass that exact
	// address back with source=path. This is still the typed attached_trace
	// carrier, not an independent path artifact. Match the fully resolved
	// session-owned file only; a same-basename file elsewhere must remain an
	// ordinary explicit path so unrelated captures can never be aliased.
	if workDir := strings.TrimSpace(ctxWorkDir(ctx)); workDir != "" {
		attached := filepath.Clean(filepath.Join(workDir, promptctx.AttachedTraceBlobName))
		if !filepath.IsAbs(attached) {
			if abs, err := filepath.Abs(attached); err == nil {
				attached = filepath.Clean(abs)
			}
		}
		if toolPathsEqual(resolved, attached) {
			return true
		}
	}
	for _, base := range []string{ctxRepoRoot(ctx), ctxWorkDir(ctx)} {
		base = strings.TrimSpace(base)
		if base == "" {
			continue
		}
		base = filepath.Clean(base)
		if abs, err := filepath.Abs(base); err == nil {
			base = filepath.Clean(abs)
		}
		if resolved == base {
			return true
		}
	}
	return false
}

func traceQueryAttachedSourceAvailable(ctx *types.BusContext) bool {
	if ctx == nil {
		return false
	}
	if strings.TrimSpace(ctx.WorkDir) != "" {
		blob := filepath.Join(ctx.WorkDir, promptctx.AttachedTraceBlobName)
		if info, err := os.Stat(blob); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return strings.TrimSpace(ctx.AttachedHitrace) != ""
}

func parseTraceQueryEventTypes(raw []string) []tracequery.EventType {
	out := make([]tracequery.EventType, 0, len(raw))
	for _, item := range raw {
		item = normalizeTraceQueryEventTypeToken(item)
		if item == "" {
			continue
		}
		out = append(out, tracequery.EventType(item))
	}
	return out
}

func parseTraceQueryMarkActions(raw []string) []tracequery.TraceMarkAction {
	out := make([]tracequery.TraceMarkAction, 0, len(raw))
	for _, item := range raw {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, tracequery.TraceMarkAction(item))
		}
	}
	return out
}

func normalizeTraceQueryEventTypeToken(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	prevLowerOrDigit := false
	for _, r := range raw {
		switch {
		case r == '-' || r == ' ' || r == '.':
			b.WriteByte('_')
			prevLowerOrDigit = false
		case r >= 'A' && r <= 'Z':
			if prevLowerOrDigit {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
			prevLowerOrDigit = false
		default:
			b.WriteRune(r)
			prevLowerOrDigit = (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		}
	}
	token := strings.ToLower(strings.Trim(b.String(), "_"))
	switch token {
	case "sched_wakeup_new":
		return "sched_wakeup"
	case "sched_stat", "schedstat", "scheduler_accounting", "sched_stat_accounting", "sched_stat_wait", "sched_stat_sleep", "sched_stat_iowait", "sched_stat_blocked", "sched_stat_runtime":
		return "sched_stat"
	case "block_rq_insert", "block_getrq", "block_bio_queue":
		return "block_rq_issue"
	case "block_bio_complete":
		return "block_rq_complete"
	case "block_rq_remap":
		// EventBlockRemap intentionally retains its historical wire value
		// block_bio_remap; the exact source event remains available in Name.
		return "block_bio_remap"
	case "print", "tracing_mark_write_xacct", "xacct_tracing_mark_write":
		return "trace_mark"
	case "inode", "inode_io", "file_inode", "file_inode_io":
		return "file_io"
	case "pagecache", "filemap", "mm_filemap":
		return "page_cache"
	case "androidfs":
		return "android_fs"
	case "storage_layer", "storage_layer_latency":
		return "storage_latency"
	case "interrupt", "interrupts", "irq_activity":
		return "irq"
	case "soft_irq", "softirq_activity":
		return "softirq"
	case "ipi_activity", "ipi_raise", "ipi_entry", "ipi_exit":
		return "ipi"
	case "block_inode", "block_io_inode", "block_io_by_inode":
		return "storage_latency"
	case "affinity", "cpu_affinity", "cpuaffinity", "cpuset", "sched_migrate", "sched_migration", "migration", "cpu_constraint", "cpu_constraints":
		return "cpu_constraint"
	case "perf", "sample", "samples", "perf_samples", "perfsample", "perfsamples", "perf_event", "cpu_sample", "cpu_samples", "cpusample", "cpusamples", "top_symbol", "top_symbols", "callchain", "callchains":
		return "perf_sample"
	default:
		return token
	}
}

func traceFlavorHintForQuery(ctx *types.BusContext, p traceQueryParams, sourceLabel, resolvedPath string, platform tracequery.TracePlatform, platformSource string) (tracequery.TraceFlavor, string) {
	if platform != "" && platform != tracequery.TracePlatformAuto {
		if flavor := tracequery.FlavorForPlatform(platform); flavor != "" && flavor != tracequery.TraceFlavorAuto {
			return flavor, platformSource
		}
	}
	if flavor := tracequery.NormalizeTraceFlavor(p.TraceFlavor); flavor != "" && flavor != tracequery.TraceFlavorAuto {
		return flavor, "tool_param"
	}
	if ctx != nil && (strings.TrimSpace(sourceLabel) == "attached_trace" || traceQueryPathIsAttachedTraceBlob(ctx, resolvedPath)) {
		if flavor := tracequery.NormalizeTraceFlavor(ctx.AttachedHitraceSource); flavor != "" && flavor != tracequery.TraceFlavorAuto {
			return flavor, "attached_source"
		}
	}
	return tracequery.TraceFlavorAuto, ""
}

func tracePlatformHintForQuery(ctx *types.BusContext, p traceQueryParams, sourceLabel, resolvedPath string) (tracequery.TracePlatform, string) {
	if platform := tracequery.NormalizeTracePlatform(p.Platform); platform != "" && platform != tracequery.TracePlatformAuto {
		return platform, "tool_param"
	}
	if ctx != nil && (strings.TrimSpace(sourceLabel) == "attached_trace" || traceQueryPathIsAttachedTraceBlob(ctx, resolvedPath)) {
		if platform := tracequery.NormalizeTracePlatform(ctx.AttachedHitraceSource); platform != "" && platform != tracequery.TracePlatformAuto {
			return platform, "attached_source"
		}
	}
	return tracequery.TracePlatformAuto, ""
}

func traceQueryPathIsAttachedTraceBlob(ctx *types.BusContext, resolvedPath string) bool {
	if ctx == nil || strings.TrimSpace(resolvedPath) == "" || strings.TrimSpace(ctx.WorkDir) == "" {
		return false
	}
	want := filepath.Clean(filepath.Join(ctx.WorkDir, promptctx.AttachedTraceBlobName))
	got := filepath.Clean(resolvedPath)
	if !filepath.IsAbs(got) {
		got = filepath.Clean(resolveToolPath(ctx, got))
	}
	if absWant, err := filepath.Abs(want); err == nil {
		want = filepath.Clean(absWant)
	}
	if absGot, err := filepath.Abs(got); err == nil {
		got = filepath.Clean(absGot)
	}
	return got == want
}

type traceQueryRecipeDiscoveryMarker struct {
	Line    int     `json:"line"`
	Ts      float64 `json:"ts,omitempty"`
	Token   string  `json:"token,omitempty"`
	Primary bool    `json:"primary,omitempty"`
	Raw     string  `json:"raw,omitempty"`
}

type traceQueryRecipeDiscoveryToken struct {
	Text    string
	Primary bool
}

func (t *TraceQuery) maybeLargeRecipeAutoWindow(ctx *types.BusContext, p traceQueryParams, path, sourceLabel, timeCaveat string) (types.ToolResult, bool) {
	// Marker discovery is a single-physical-file streaming optimization. A
	// bundle (including a sibling-promoted artifact universe) must keep the
	// indexed path so marker timestamps, physical line coordinates, and clock
	// admission are interpreted with the same provenance as the recipe itself.
	if tracequery.TracePathRequiresCompositeIndex(path) {
		return types.ToolResult{}, false
	}
	info, err := os.Stat(path)
	if err != nil || !traceQueryShouldUseLargeRecipeDiscovery(p, info.Size()) {
		return types.ToolResult{}, false
	}
	markers, _, _, scanErr := scanTraceQueryRecipeMarkers(contextFromBus(ctx), path, traceQueryRecipeDiscoveryTokens(ctx, p), 48)
	if scanErr != nil {
		return types.ToolResult{
			ToolName:  t.Name(),
			Success:   false,
			Summary:   fmt.Sprintf("trace_query recipe auto-window discovery failed for %s: %v", path, scanErr),
			Timestamp: time.Now(),
		}, true
	}
	candidates := traceQueryAutoWindowCandidatesFromMarkers(p, markers, traceQueryAutoWindowMaxCandidates)
	if len(candidates) == 0 {
		return types.ToolResult{}, false
	}
	return t.runAutoWindowCandidates(ctx, p, path, sourceLabel, "large_trace_recipe_auto_windows", candidates, timeCaveat), true
}

func (t *TraceQuery) maybeLargeRecipeDiscovery(ctx *types.BusContext, p traceQueryParams, path, sourceLabel string) (types.ToolResult, bool) {
	// See maybeLargeRecipeAutoWindow: raw marker scanning cannot preserve a
	// composite artifact universe's virtual lines or calibrated clock mapping.
	if tracequery.TracePathRequiresCompositeIndex(path) {
		return types.ToolResult{}, false
	}
	info, err := os.Stat(path)
	if err != nil || !traceQueryShouldUseLargeRecipeDiscovery(p, info.Size()) {
		return types.ToolResult{}, false
	}
	markers, scannedLines, truncated, scanErr := scanTraceQueryRecipeMarkers(contextFromBus(ctx), path, traceQueryRecipeDiscoveryTokens(ctx, p), 48)
	if scanErr != nil {
		return types.ToolResult{
			ToolName:  t.Name(),
			Success:   false,
			Summary:   fmt.Sprintf("trace_query recipe discovery failed for %s: %v", path, scanErr),
			Timestamp: time.Now(),
		}, true
	}
	payload := map[string]any{
		"mode":          "large_trace_recipe_discovery",
		"source_path":   path,
		"source":        sourceLabel,
		"recipe_name":   firstNonEmptyTraceString(p.RecipeName, "jank"),
		"size_bytes":    info.Size(),
		"scanned_lines": scannedLines,
		"truncated":     truncated,
		"markers":       markers,
	}
	payloadBytes, marshalFailure := traceQueryMarshalPayload(t.Name(), payload)
	if marshalFailure != nil {
		return *marshalFailure, true
	}
	payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-recipe-discovery.json", string(payloadBytes))
	summary := traceQueryRecipeDiscoverySummary(path, sourceLabel, p, info.Size(), scannedLines, markers, truncated, payloadRef)
	preview, rawRef := StoreBlob(ctx, t.Name(), summary)
	if rawRef == "" {
		rawRef = payloadRef
	}
	return types.ToolResult{
		ToolName:   t.Name(),
		Success:    true,
		Summary:    preview,
		RawRef:     rawRef,
		Refinement: traceQueryRecipeDiscoveryRefinement(ctx, p, sourceLabel, path, markers, truncated),
		Timestamp:  time.Now(),
	}, true
}

func traceQueryShouldUseLargeRecipeDiscovery(p traceQueryParams, size int64) bool {
	if size < traceQueryLargeRecipeDiscoveryMinBytes {
		return false
	}
	if strings.TrimSpace(p.View) != "recipe" {
		return false
	}
	recipe := strings.ToLower(strings.TrimSpace(p.RecipeName))
	recipe = strings.ReplaceAll(recipe, "-", "_")
	if recipe != "" && recipe != "auto" && recipe != "jank" && recipe != "frame" && recipe != "frame_jank" && recipe != "render" && recipe != "render_pipeline" {
		return false
	}
	return !traceQueryHasExplicitNarrowing(p)
}

func traceQueryHasExplicitNarrowing(p traceQueryParams) bool {
	return p.TimeStart.Set() ||
		p.TimeEnd.Set() ||
		p.LineStart.Int() > 0 ||
		p.LineEnd.Int() > 0 ||
		p.PID.Int() > 0 ||
		strings.TrimSpace(p.Thread) != "" ||
		strings.TrimSpace(p.SpanName) != "" ||
		len(p.EventTypes.Strings()) > 0
}

func traceQueryRecipeDiscoveryTokens(ctx *types.BusContext, p traceQueryParams) []traceQueryRecipeDiscoveryToken {
	var tokens []traceQueryRecipeDiscoveryToken
	add := func(s string, primary bool) {
		s = strings.TrimSpace(s)
		if s != "" {
			tokens = append(tokens, traceQueryRecipeDiscoveryToken{Text: s, Primary: primary})
		}
	}
	for _, token := range traceQueryObjectiveKVTokenRE.FindAllString(traceQueryObjectiveText(ctx), 12) {
		add(token, true)
	}
	add(p.Pattern, true)
	add(p.SpanName, true)
	add("jank_frames", false)
	add("jank", false)
	add("FrameTimeline", false)
	add("ActualTimeline", false)
	add("ExpectedTimeline", false)
	add("Choreographer#doFrame", false)
	add("RenderFrame", false)
	seen := map[string]bool{}
	out := make([]traceQueryRecipeDiscoveryToken, 0, len(tokens))
	for _, token := range tokens {
		key := strings.ToLower(strings.TrimSpace(token.Text))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, token)
	}
	return out
}

func traceQueryObjectiveText(ctx *types.BusContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	return ctx.Mutable.Objective()
}

type traceQueryObjectiveExactToken struct {
	Token string
	Kind  string
}

func traceQueryObjectiveExactTokenCaveats(ctx *types.BusContext, p traceQueryParams, result tracequery.Result) []string {
	view := strings.TrimSpace(result.View)
	switch view {
	case "event_search", "span_window", "frame_window", "render_pipeline", "frame_timeline", "frame_flow":
	default:
		return nil
	}
	tokens := traceQueryObjectiveExactTokens(ctx)
	if len(tokens) == 0 {
		return nil
	}
	selectorName, selectorText, selectorSet := traceQueryObjectiveSelector(p)
	var out []string
	for _, token := range tokens {
		if traceQuerySelectorSetContainsObjectiveToken(selectorSet, token.Token) || traceQueryResultContainsObjectiveToken(result, token.Token) {
			continue
		}
		switch token.Kind {
		case "frame":
			out = append(out, fmt.Sprintf("objective_exact_frame_hint=user request names Choreographer#doFrame %s, but this %s %s %s does not include requested token %q; returned rows are not evidence that frame %s is absent. Rerun trace_query(view=\"frame_window\", pattern=%q, event_types=[\"trace_mark\"]) or trace_query(view=\"event_search\", pattern=%q, event_types=[\"trace_mark\"]) before making an absence claim",
				token.Token, firstNonEmptyTraceString(view, "event_search"), selectorName, selectorText, token.Token, token.Token, token.Token, token.Token))
		case "span", "quoted":
			out = append(out, fmt.Sprintf("objective_exact_span_hint=user request names exact span/marker token %q, but this %s %s %s does not include it and the returned rows do not contain it; do not infer absence from this broad result. Rerun trace_query(view=\"span_window\", span_name=%q) or trace_query(view=\"event_search\", pattern=%q, event_types=[\"trace_mark\"]) before making an absence claim",
				token.Token, firstNonEmptyTraceString(view, "event_search"), selectorName, selectorText, token.Token, token.Token))
		default:
			out = append(out, fmt.Sprintf("objective_exact_token_hint=user request names exact token %q (kind=%s), but this %s %s %s does not include it and the returned rows do not contain it; do not infer absence from this broad result. Rerun trace_query(view=\"event_search\", pattern=%q) or an appropriate specialized view with that exact literal token before making an absence claim",
				token.Token, token.Kind, firstNonEmptyTraceString(view, "event_search"), selectorName, selectorText, token.Token))
		}
	}
	return out
}

// traceQueryObjectiveSelector is the single reader of the call's selector
// face for the objective-exact-token caveat: the full literal OR set the
// call sent — pattern ∪ patterns (the same union the engine searches, see
// tracequery.eventSearchLiteralPatterns) ∪ span_name. The caveat must never
// tell the model that its own call omitted a token it sent (G6-tracediag
// #0, §40.58 合流复核收编): a literal carried through `patterns` or
// `span_name` is as much a selector as `pattern`. name lists the carriers
// present (`pattern`, `patterns`, `span_name`, joined by `+`); text is
// already quoted for the caveat sentence — one literal from a scalar
// carrier renders as %q (pinned wording `pattern "X"`), a set renders as a
// JSON-style list.
func traceQueryObjectiveSelector(p traceQueryParams) (name, text string, set []string) {
	var carriers []string
	add := func(carrier string, literals ...string) {
		added := false
		for _, literal := range literals {
			if literal = strings.TrimSpace(literal); literal != "" {
				set = append(set, literal)
				added = true
			}
		}
		if added {
			carriers = append(carriers, carrier)
		}
	}
	add("pattern", p.Pattern)
	add("patterns", p.Patterns...)
	add("span_name", p.SpanName)
	if len(set) == 0 {
		return "selector", `""`, nil
	}
	name = strings.Join(carriers, "+")
	if len(set) == 1 && name != "patterns" {
		return name, fmt.Sprintf("%q", set[0]), set
	}
	quoted := make([]string, 0, len(set))
	for _, literal := range set {
		quoted = append(quoted, fmt.Sprintf("%q", literal))
	}
	return name, "[" + strings.Join(quoted, ",") + "]", set
}

func traceQuerySelectorSetContainsObjectiveToken(set []string, token string) bool {
	for _, selector := range set {
		if traceQuerySelectorContainsObjectiveToken(selector, token) {
			return true
		}
	}
	return false
}

func traceQueryObjectiveExactTokens(ctx *types.BusContext) []traceQueryObjectiveExactToken {
	text := traceQueryObjectiveText(ctx)
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var out []traceQueryObjectiveExactToken
	seen := map[string]bool{}
	add := func(raw, kind string) {
		token := traceQueryNormalizeObjectiveToken(raw)
		if token == "" || !traceQueryObjectiveTokenAllowed(token) {
			return
		}
		key := strings.ToLower(token)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, traceQueryObjectiveExactToken{Token: token, Kind: kind})
	}
	for _, m := range traceQueryObjectiveFrameIDRE.FindAllStringSubmatch(text, 8) {
		if len(m) >= 2 {
			add(m[1], "frame")
		}
	}
	for _, m := range traceQueryObjectiveQuotedTokenRE.FindAllStringSubmatch(text, 12) {
		for i := 1; i < len(m); i++ {
			if strings.TrimSpace(m[i]) != "" {
				add(m[i], "quoted")
				break
			}
		}
	}
	for _, token := range traceQueryObjectiveKVTokenRE.FindAllString(text, 16) {
		add(token, "kv")
	}
	for _, token := range traceQueryObjectiveHexTokenRE.FindAllString(text, 12) {
		add(token, "hex")
	}
	for _, re := range []*regexp.Regexp{traceQueryObjectiveLabeledTokenRE, traceQueryObjectivePreLabeledTokenRE} {
		for _, m := range re.FindAllStringSubmatch(text, 12) {
			if len(m) >= 2 {
				add(m[1], "span")
			}
		}
	}
	return out
}

func traceQueryNormalizeObjectiveToken(raw string) string {
	token := strings.TrimSpace(raw)
	token = strings.Trim(token, " \t\r\n,，.。;；:：()（）[]【】{}<>《》\"'“”‘’")
	return token
}

func traceQueryObjectiveTokenAllowed(token string) bool {
	if len([]rune(token)) < 3 {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(token))
	switch lower {
	case "trace", "systrace", "hitrace", "atrace", "span", "marker", "label", "keyword", "event_search", "frame_window", "span_window":
		return false
	}
	if strings.HasSuffix(lower, ".systrace") || strings.HasSuffix(lower, ".htrace") || strings.HasSuffix(lower, ".trace") {
		return false
	}
	return true
}

func traceQuerySelectorContainsObjectiveToken(selector, token string) bool {
	selector = strings.ToLower(strings.TrimSpace(selector))
	token = strings.ToLower(strings.TrimSpace(token))
	return selector != "" && token != "" && strings.Contains(selector, token)
}

func traceQueryResultContainsObjectiveToken(result tracequery.Result, token string) bool {
	token = strings.ToLower(strings.TrimSpace(token))
	if token == "" {
		return false
	}
	contains := func(values ...string) bool {
		for _, value := range values {
			if strings.Contains(strings.ToLower(value), token) {
				return true
			}
		}
		return false
	}
	for _, ev := range result.Events {
		if contains(ev.Raw, ev.SpanName, ev.FieldText, ev.Comm, ev.PrevComm, ev.NextComm, ev.WakeeComm) {
			return true
		}
	}
	for _, span := range result.SpanWindows {
		if contains(span.Name) {
			return true
		}
	}
	if result.FramePipeline != nil {
		for _, item := range result.FramePipeline.Items {
			if contains(item.Name, item.Summary) {
				return true
			}
		}
	}
	if result.FrameTimeline != nil {
		for _, item := range result.FrameTimeline.Items {
			if contains(item.Name, item.FrameID, item.Summary) {
				return true
			}
		}
	}
	return false
}

func scanTraceQueryRecipeMarkers(ctx context.Context, path string, tokens []traceQueryRecipeDiscoveryToken, maxMarkers int) ([]traceQueryRecipeDiscoveryMarker, int, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if maxMarkers <= 0 {
		maxMarkers = 48
	}
	lowerTokens := make([]traceQueryRecipeDiscoveryToken, 0, len(tokens))
	for _, token := range tokens {
		token.Text = strings.ToLower(strings.TrimSpace(token.Text))
		if token.Text != "" {
			lowerTokens = append(lowerTokens, token)
		}
	}
	if len(lowerTokens) == 0 {
		lowerTokens = []traceQueryRecipeDiscoveryToken{{Text: "jank"}}
	}
	var markers []traceQueryRecipeDiscoveryMarker
	truncated := false
	scan, err := tracequery.StreamAdmittedTraceTextLines(ctx, path, func(line tracequery.AdmittedTraceTextLine) bool {
		if token, primary := firstTraceQueryMarkerToken(line.Text, lowerTokens); token != "" {
			marker := traceQueryRecipeDiscoveryMarker{
				Line:    line.Number,
				Ts:      traceQueryTimestampFromLine(line.Text),
				Token:   token,
				Primary: primary,
				Raw:     truncateForLog(line.Text, 500),
			}
			if len(markers) < maxMarkers {
				markers = append(markers, marker)
			} else if primary && replaceLastFallbackMarker(markers, marker) {
				truncated = true
			} else {
				truncated = true
				if primary {
					return false
				}
			}
		}
		return true
	})
	return markers, scan.ScannedLines, truncated, err
}

func firstTraceQueryMarkerToken(line string, lowerTokens []traceQueryRecipeDiscoveryToken) (string, bool) {
	lower := strings.ToLower(line)
	for _, token := range lowerTokens {
		if strings.Contains(lower, token.Text) {
			return token.Text, token.Primary
		}
	}
	return "", false
}

func replaceLastFallbackMarker(markers []traceQueryRecipeDiscoveryMarker, marker traceQueryRecipeDiscoveryMarker) bool {
	for i := len(markers) - 1; i >= 0; i-- {
		if !markers[i].Primary {
			markers[i] = marker
			return true
		}
	}
	return false
}

func traceQueryTimestampFromLine(line string) float64 {
	m := traceQueryTimestampRE.FindStringSubmatch(line)
	if len(m) < 2 {
		return 0
	}
	var ts float64
	_, _ = fmt.Sscanf(m[1], "%f", &ts)
	return ts
}

// The producer's payload is a query result, not the input capture. The former
// H17 "instead of reading this payload directly" wording contradicted the
// published-ref reader route and StoreBlob's own paging guidance. Share the
// role explanation without changing any read gate or query coordinates.
const traceQueryPayloadRefAdvisory = "(" + types.TraceQueryResultReadRoleGuidance + ")"

// writeTraceQueryPayloadRefLine is the single formatting chokepoint for the
// body-level payload_ref line of trace_query summaries. Keeping one emitter
// means the H17 advisory cannot drift across the recipe-discovery, auto-window
// and main summary surfaces.
func writeTraceQueryPayloadRefLine(b *strings.Builder, payloadRef string, trailingBlankLine bool) {
	if strings.TrimSpace(payloadRef) == "" {
		return
	}
	fmt.Fprintf(b, "payload_ref=%s %s\n", sanitizeForBanner(payloadRef), traceQueryPayloadRefAdvisory)
	b.WriteString("result_format_navigation: raw_ref is a descriptive text report; payload_ref is the structured JSON result. For JSON field names, inspect payload_ref; report headings need not use those names. Both are query results, not original captures.\n")
	if trailingBlankLine {
		b.WriteString("\n")
	}
}

func traceQueryRecipeDiscoverySummary(path, sourceLabel string, p traceQueryParams, size int64, scannedLines int, markers []traceQueryRecipeDiscoveryMarker, truncated bool, payloadRef string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[trace_query params: view=recipe source=%s path=%s origin=runtime_artifact artifact_id=%s artifact_kind=trace recipe_name=%s mode=large_trace_recipe_discovery platform=%s trace_flavor=%s payload_ref=%s]\n",
		sourceLabel,
		sanitizeForBanner(path),
		traceQueryArtifactID(sourceLabel),
		sanitizeForBanner(firstNonEmptyTraceString(p.RecipeName, "jank")),
		sanitizeForBanner(p.Platform),
		sanitizeForBanner(p.TraceFlavor),
		sanitizeForBanner(payloadRef),
	)
	b.WriteString("# Trace Query: recipe discovery\n\n")
	fmt.Fprintf(&b, "source=%s size_bytes=%d scanned_lines=%d matched_markers=%d\n", sanitizeForBanner(path), size, scannedLines, len(markers))
	writeTraceQueryPayloadRefLine(&b, payloadRef, false)
	b.WriteString("large_trace_recipe_guard=unbounded jank recipe on a large trace was not expanded into full-trace window_stats/root_cause_rank/scheduler scans. Select a marker below, then rerun trace_query with line_start/line_end or time_start/time_end.\n")
	if truncated {
		b.WriteString("discovery_compacted=true; more markers exist in the trace, see payload_ref or refine with span_name/time/line filters.\n")
	}
	if len(markers) > 0 {
		b.WriteString("\n## Candidate jank/frame markers\n")
		for _, marker := range markers {
			primary := ""
			if marker.Primary {
				primary = " primary=true"
			}
			fmt.Fprintf(&b, "- line=%d ts=%.6f token=%s%s raw=%s\n", marker.Line, marker.Ts, sanitizeForBanner(marker.Token), primary, sanitizeForBanner(marker.Raw))
		}
		first := firstPrimaryTraceQueryMarker(markers)
		start := first.Line - 200
		if start < 1 {
			start = 1
		}
		end := first.Line + 200
		fmt.Fprintf(&b, "\nnext_call_hint=rerun `trace_query` with view=\"recipe\", recipe_name=\"jank\", path=\"%s\", line_start=%d, line_end=%d; if this marker is a B/E span, alternatively use span_window around the marker then rerun with time_start/time_end.\n", sanitizeForBanner(path), start, end)
		if first.Ts > 0 {
			tsStart := first.Ts - 0.250
			if tsStart < 0 {
				tsStart = 0
			}
			fmt.Fprintf(&b, "time_window_hint=around first marker: time_start=%.6f time_end=%.6f seconds\n", tsStart, first.Ts+0.250)
		}
	} else {
		b.WriteString("\nno_marker_advisory=no jank/frame marker was found by the light discovery tokens. Provide pattern with one exact literal frame id/span label/marker token, span_name, time_start/time_end, line_start/line_end, pid/thread, or run event_search for a narrower deterministic query before requesting the full recipe.\n")
	}
	return b.String()
}

func traceQueryAutoWindowSummary(path, sourceLabel string, p traceQueryParams, mode string, children []traceQueryAutoWindowChild, payloadRef string) string {
	view := firstNonEmptyTraceString(p.View, "recipe")
	var b strings.Builder
	fmt.Fprintf(&b, "[trace_query params: view=%s source=%s path=%s origin=runtime_artifact artifact_id=%s artifact_kind=trace thread=%s pid=%s pattern=%s span_name=%s recipe_name=%s mode=%s platform=%s trace_flavor=%s payload_ref=%s]\n",
		sanitizeForBanner(view),
		sourceLabel,
		sanitizeForBanner(path),
		traceQueryArtifactID(sourceLabel),
		sanitizeForBanner(p.Thread),
		positiveIntBannerValue(p.PID.Int()),
		sanitizeForBanner(p.Pattern),
		sanitizeForBanner(p.SpanName),
		sanitizeForBanner(p.RecipeName),
		sanitizeForBanner(mode),
		sanitizeForBanner(p.Platform),
		sanitizeForBanner(p.TraceFlavor),
		sanitizeForBanner(payloadRef),
	)
	b.WriteString("# Trace Query: auto window candidates\n\n")
	fmt.Fprintf(&b, "source=%s requested_view=%s candidate_windows=%d mode=%s\n", sanitizeForBanner(path), sanitizeForBanner(view), len(children), sanitizeForBanner(mode))
	writeTraceQueryPayloadRefLine(&b, payloadRef, false)
	b.WriteString("auto_window_policy=lightweight discovery selected timestamped marker/span/frame matches, then each candidate was analyzed with a bounded time window and a windowed index.\n")
	if len(children) > 0 {
		b.WriteString("\n## Candidate windows\n")
		for _, child := range children {
			candidate := child.Candidate
			primary := ""
			if candidate.Primary {
				primary = " primary=true"
			}
			fmt.Fprintf(&b, "- window_rank=%d source=%s token=%s%s line=%d ts=%.6f time_start=%.6f time_end=%.6f raw=%s\n",
				candidate.Rank,
				sanitizeForBanner(candidate.Source),
				sanitizeForBanner(candidate.Token),
				primary,
				candidate.Line,
				candidate.Ts,
				candidate.Start,
				candidate.End,
				sanitizeForBanner(candidate.Raw),
			)
		}
		b.WriteString("\n")
	}
	for _, child := range children {
		candidate := child.Candidate
		fmt.Fprintf(&b, "## Candidate %d\n", candidate.Rank)
		fmt.Fprintf(&b, "candidate_window=%.6f..%.6f seconds token=%s line=%d ts=%.6f source=%s\n",
			candidate.Start,
			candidate.End,
			sanitizeForBanner(candidate.Token),
			candidate.Line,
			candidate.Ts,
			sanitizeForBanner(candidate.Source),
		)
		if child.Error != "" {
			fmt.Fprintf(&b, "candidate_error=%s\n\n", sanitizeForBanner(child.Error))
			continue
		}
		boundedP := p
		boundedP.TimeStart = traceSecondFromAutoWindow(candidate.Start)
		boundedP.TimeEnd = traceSecondFromAutoWindow(candidate.End)
		childSummary := traceQuerySummary(child.Result, boundedP, sourceLabel, "")
		b.WriteString(childSummary)
		if !strings.HasSuffix(childSummary, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func firstPrimaryTraceQueryMarker(markers []traceQueryRecipeDiscoveryMarker) traceQueryRecipeDiscoveryMarker {
	for _, marker := range markers {
		if marker.Primary {
			return marker
		}
	}
	if len(markers) == 0 {
		return traceQueryRecipeDiscoveryMarker{}
	}
	return markers[0]
}

// traceQueryNormalizedWindow keeps the caller's requested computation window
// physically separate from the tiny boundary-tolerance window used only by
// event_search lookup.  Causal/statistical views, their selected_window wire
// fields, durations, percentages, and final reports always consume the exact
// Requested* pair.  This prevents a lookup convenience from silently becoming
// a metric denominator.
type traceQueryNormalizedWindow struct {
	RequestedStart      float64
	RequestedEnd        float64
	RequestedStartSet   bool
	RequestedEndSet     bool
	LookupStart         float64
	LookupEnd           float64
	NormalizationCaveat string
	LookupCaveat        string
}

func normalizedTraceQueryWindow(p traceQueryParams) traceQueryNormalizedWindow {
	window := traceQueryNormalizedWindow{
		RequestedStart:    p.TimeStart.Seconds(),
		RequestedEnd:      p.TimeEnd.Seconds(),
		RequestedStartSet: p.TimeStart.Set(),
		RequestedEndSet:   p.TimeEnd.Set(),
		LookupStart:       p.TimeStart.Seconds(),
		LookupEnd:         p.TimeEnd.Seconds(),
	}
	startTol := p.TimeStart.QueryToleranceSeconds()
	endTol := p.TimeEnd.QueryToleranceSeconds()
	if p.TimeStart.Set() && startTol > 0 {
		window.LookupStart -= startTol
		if window.LookupStart < 0 {
			window.LookupStart = 0
		}
	}
	if p.TimeEnd.Set() && endTol > 0 {
		window.LookupEnd += endTol
	}
	var parts []string
	if p.TimeStart.Set() {
		parts = append(parts, fmt.Sprintf("time_start=%s normalized=%s", sanitizeForBanner(p.TimeStart.Raw()), traceQueryDisplaySeconds(window.RequestedStart)))
	}
	if p.TimeEnd.Set() {
		parts = append(parts, fmt.Sprintf("time_end=%s normalized=%s", sanitizeForBanner(p.TimeEnd.Raw()), traceQueryDisplaySeconds(window.RequestedEnd)))
	}
	if traceSecondNeedsNormalizationNote(p.TimeStart) || traceSecondNeedsNormalizationNote(p.TimeEnd) {
		window.NormalizationCaveat = "trace timestamp strings were normalized to seconds: " + strings.Join(parts, ", ")
	}
	// Line selection bypasses the search time gates entirely.
	if (startTol > 0 || endTol > 0) && p.LineStart.Int() == 0 && p.LineEnd.Int() == 0 {
		requested, matching := window.lookupWindowNotes()
		window.LookupCaveat = fmt.Sprintf(
			"trace_timestamp_lookup_window %s %s matching_window_policy=lookup_only_boundary_tolerance query_tolerance_seconds=start±%.9f/end±%.9f; event lookup has no statistical denominator. Separate causal/statistical calculations require a verified requested measurement window, never the lookup-tolerance expansion.",
			requested, matching, startTol, endTol)
	}
	return window
}

// traceQueryAnnotateLookupWindowContract mirrors the event_search lookup
// window contract onto typed observations.  Exact key/value notes let report
// and audit consumers distinguish the user's requested bounds from the wider
// matching bounds without parsing caveat prose.
func traceQueryAnnotateLookupWindowContract(records []types.ObservationRecord, window traceQueryNormalizedWindow) {
	if len(records) == 0 || window.LookupCaveat == "" {
		return
	}
	requested, matching := window.lookupWindowNotes()
	for i := range records {
		records[i].RichNotes = append(records[i].RichNotes,
			requested,
			matching,
			"matching_window_policy=lookup_only_boundary_tolerance",
			"metric_denominator_window=not_applicable_to_event_lookup",
		)
		traceQueryPublishEventInventoryDisplay(&records[i])
	}
}

func traceSecondNeedsNormalizationNote(v TraceSecond) bool {
	if !v.Set() {
		return false
	}
	raw := strings.TrimSpace(v.Raw())
	if raw == "" {
		return false
	}
	if strings.ContainsAny(raw, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ秒微毫µ") {
		return true
	}
	return false
}

// writeTraceWindowSweepSummary renders the window_sweep advisory sections:
// ranked hotspot sub-windows first, then the compact coverage table. All
// rows are drill-down guidance only (§4.7 red line: nothing here is a hard
// classification).
func writeTraceWindowSweepSummary(b *strings.Builder, sweep *tracequery.WindowSweepResult) {
	b.WriteString("## Window sweep\n")
	fmt.Fprintf(b, "window=%.6f..%.6f bucket_ms=%g bucket_count=%d rank_basis=%s hotspots=%d coverage_rows=%d",
		sweep.Window.StartTs, sweep.Window.EndTs, sweep.BucketMs, sweep.BucketCount, sanitizeForBanner(sweep.RankBasis), len(sweep.Hotspots), len(sweep.Coverage))
	if sweep.TargetPID > 0 {
		fmt.Fprintf(b, " target_pid=%d", sweep.TargetPID)
	}
	if sweep.CoverageFolded {
		fmt.Fprintf(b, " coverage_folded=true fold_span=%d", sweep.CoverageFoldSpan)
	}
	b.WriteString("\n")
	for _, hotspot := range sweep.Hotspots {
		fmt.Fprintf(b, "- hotspot density_rank=%d window=%.6f..%.6f sched_switches=%d wakeups=%d d_state_entries=%d irq_entries=%d trace_marks=%d target_pid_switches=%d suggested_views=%s\n",
			hotspot.Rank, hotspot.StartTs, hotspot.EndTs, hotspot.SchedSwitches, hotspot.SchedWakeups, hotspot.DStateEntries, hotspot.IRQEntries, hotspot.TraceMarks, hotspot.TargetPIDSwitches,
			sanitizeForBanner(strings.Join(hotspot.SuggestedViews, ",")))
	}
	for _, row := range sweep.Coverage {
		fmt.Fprintf(b, "- coverage window=%.6f..%.6f buckets=%d sched_switches=%d wakeups=%d d_state_entries=%d irq_entries=%d trace_marks=%d target_pid_switches=%d\n",
			row.StartTs, row.EndTs, row.Buckets, row.SchedSwitches, row.SchedWakeups, row.DStateEntries, row.IRQEntries, row.TraceMarks, row.TargetPIDSwitches)
	}
	for _, caveat := range sweep.Caveats {
		fmt.Fprintf(b, "- window_sweep_caveat=%s\n", sanitizeForBanner(caveat))
	}
	b.WriteString("\n")
}

// These are descriptions of the existing accumulator contract, not new
// authority signals. Count includes every qualified policy row in query scope;
// the min/max/line/ts tuple is one selected record, never a frequency histogram.
func traceQueryFrequencyPolicyCountCaliber(maxFrequency int64) string {
	selected := "strictest_positive_maximum"
	if maxFrequency <= 0 {
		selected = "first_valid_row_no_positive_maximum"
	}
	return "count_scope=all_valid_policy_rows_in_query_scope selected_row_scope=" + selected +
		" (total count is not the selected min/max pair's repetition count or duration)"
}

func traceQuerySummary(result tracequery.Result, p traceQueryParams, sourceLabel, payloadRef string) string {
	result = traceQueryPriorityResultForPublication(result)
	var b strings.Builder
	captureCompletenessCaveat := traceQueryCaptureCompletenessCaveat(result.Caveats)
	rawPerfCaptureCaveats := tracequery.RawPerfCaptureCompletenessCaveats(result.Caveats)
	fmt.Fprintf(&b, "[trace_query params: view=%s source=%s path=%s origin=runtime_artifact artifact_id=%s artifact_kind=trace thread=%s pid=%s target_scope=%s line_start=%s line_end=%s time_start=%s time_end=%s trace_mark_actions=%s pattern=%s patterns=%s span_name=%s interaction_direction=%s recipe_name=%s platform=%s platform_candidate=%s trace_flavor=%s trace_flavor_confidence=%.2f priority_rule=%s payload_ref=%s]\n",
		firstNonEmptyTraceString(result.View, p.View, "event_search"),
		sourceLabel,
		sanitizeForBanner(result.SourcePath),
		traceQueryArtifactID(sourceLabel),
		sanitizeForBanner(p.Thread),
		positiveIntBannerValue(p.PID.Int()),
		sanitizeForBanner(firstNonEmptyTraceString(result.TargetScope, p.TargetScope, tracequery.TargetScopeThread)),
		positiveIntBannerValue(p.LineStart.Int()),
		positiveIntBannerValue(p.LineEnd.Int()),
		traceSecondBannerValue(p.TimeStart, result.View),
		traceSecondBannerValue(p.TimeEnd, result.View),
		sanitizeForBanner(strings.Join(p.TraceMarkActions.Strings(), ",")),
		sanitizeForBanner(p.Pattern),
		sanitizeForBanner(strings.Join(p.Patterns, ",")),
		sanitizeForBanner(p.SpanName),
		sanitizeForBanner(p.InteractionDirection),
		sanitizeForBanner(p.RecipeName),
		sanitizeForBanner(result.Platform),
		sanitizeForBanner(result.PlatformCandidate),
		sanitizeForBanner(result.TraceFlavor),
		result.FlavorConfidence,
		traceQueryPriorityRuleBanner(result.TraceFlavor),
		sanitizeForBanner(payloadRef),
	)
	fmt.Fprintf(&b, "# Trace Query: %s\n\n", result.View)
	if filters := traceQueryEventFieldFiltersJSON(p.EventFieldFilters); filters != "" {
		fmt.Fprintf(&b, "event_field_filters=%s\n", filters)
	}
	fmt.Fprintf(&b, "source=%s lines=%d parsed_events=%d timestamp_unit=%s", result.SourcePath, result.LineCount, result.EventCount, firstNonEmptyTraceString(result.TimeUnit, "seconds"))
	showWindow := result.View != "event_search"
	if !showWindow {
		// A search may use tolerant bounds, a line selector or a normalized
		// index envelope. Only repeat a genuine, unchanged caller window.
		b.WriteString(" role=lookup_only")
		if (p.LineStart.Int() > 0 || p.LineEnd.Int() > 0) &&
			(p.TimeStart.QueryToleranceSeconds() > 0 || p.TimeEnd.QueryToleranceSeconds() > 0) {
			b.WriteString(" query_tolerance_seconds=not_applied (line selection takes precedence)")
		}
		showWindow = p.LineStart.Int() == 0 && p.LineEnd.Int() == 0 && p.TimeStart.Set() && p.TimeEnd.Set() &&
			result.TimeStart == p.TimeStart.Seconds() && result.TimeEnd == p.TimeEnd.Seconds()
	}
	if showWindow {
		fmt.Fprintf(&b, " selected_window=%s..%s seconds", traceQueryDisplaySeconds(result.TimeStart), traceQueryDisplaySeconds(result.TimeEnd))
	}
	b.WriteByte('\n')
	if coverage := result.EventSearchCoverage; coverage != nil {
		b.WriteString(types.FormatTraceEventSearchScanScope(coverage.ScanScope) + "\n")
	}
	writeTraceFrameBundleCoverage(&b, result, p)
	// Census is an exact scalar inventory of the selected records, not a
	// reconstruction from the visible cohort/Top-N details. Keep one copy
	// ahead of the preview cap, even when independent cohorts fill the tail.
	perf := result.PerfStats
	if perf == nil && result.WindowStats != nil {
		perf = result.WindowStats.PerfSamples
	}
	if perf != nil && perf.Quality != nil {
		if census := perf.Quality.BranchRecords.Compact(); census != "" {
			fmt.Fprintf(&b, "- perf_query_population %s\n", census)
		}
	}
	writeTraceMarkerQueryNavigation(&b, result)
	writeTraceNativeIntervalNavigation(&b, result)
	endpointWindow := writeTraceEventFilterAndIONavigation(&b, result, p, sourceLabel)
	if coverage := result.EventSearchCoverage; coverage != nil {
		observedTime := "unknown"
		if coverage.ScopeTimeEnd >= coverage.ScopeTimeStart &&
			(coverage.ScopeTimeStart != 0 || coverage.ScopeTimeEnd != 0 || coverage.ScopeTimestampRows > 0) {
			observedTime = traceQueryDisplaySeconds(coverage.ScopeTimeStart) + ".." + traceQueryDisplaySeconds(coverage.ScopeTimeEnd)
		}
		if coverage.ScanScope != nil {
			observedTime = "absent"
			if coverage.ScanScope.ObservedCount > 0 {
				observedTime = traceQueryDisplaySeconds(coverage.ScopeTimeStart) + ".." + traceQueryDisplaySeconds(coverage.ScopeTimeEnd)
			}
		}
		scopeTimestampRows := "unknown"
		if coverage.ScopeTimestampRows > 0 || coverage.ScanScope != nil && coverage.ScanScope.ObservedBasis == "physical_timestamp_rows" {
			scopeTimestampRows = strconv.Itoa(coverage.ScopeTimestampRows)
		}
		matchedTime := "absent"
		if coverage.MatchedTotal > 0 {
			matchedTime = traceQueryDisplaySeconds(coverage.MatchedTimeStart) + ".." + traceQueryDisplaySeconds(coverage.MatchedTimeEnd)
		}
		fmt.Fprintf(&b, "event_search_coverage scope_kind=%s scope_complete=%t observed_timestamp_envelope=%s scope_timestamp_rows=%s matched_timestamp_envelope=%s matched_total=%d emitted=%d enumeration_complete=%t\n",
			sanitizeForBanner(coverage.ScopeKind), coverage.ScopeComplete,
			observedTime,
			scopeTimestampRows, sanitizeForBanner(matchedTime),
			coverage.MatchedTotal, coverage.Emitted, coverage.EnumerationComplete)
		b.WriteString(tracequery.FormatEventSearchCoverageForReaders(coverage, nil, false) + "\n")
	}
	if selection := result.ThreadSelection; selection != nil {
		fmt.Fprintf(&b, "thread_selection status=%s requested_pid=%d requested_name=%s selected=%s name_mismatch=%t routing=%s name_candidates=%s\n",
			sanitizeForBanner(selection.Status), selection.RequestedPID, sanitizeForBanner(selection.RequestedName),
			traceThreadLabel(selection.Selected), selection.NameMismatch, sanitizeForBanner(selection.Routing),
			sanitizeForBanner(traceQueryThreadCandidateRoster(selection.NameCandidates)))
	}
	// Keep the focused account in the model preview even when a frame bundle
	// carries enough rank and resource detail to push its section past the head.
	writeTraceTargetWindowStateAccount(&b, traceQueryTargetWindowStatesAccount(result))
	if breakdown := result.FrameFunctionBreakdown; breakdown != nil {
		for _, key := range slices.Sorted(maps.Keys(breakdown.Groups)) {
			fmt.Fprintf(&b, "- frame_function_breakdown %s (frame %d, TID %d): %s\n", key, breakdown.Frame.ID, breakdown.Frame.TID, breakdown.Groups[key].CompactText())
		}
	}
	b.WriteString(render.RenderFrameDelaySections(result.FrameDelay, ""))
	b.WriteString(render.RenderFrameJointAnalysis(result.FrameJoint, ""))
	if wait := traceQueryFrameWaitEvidence(result); wait != nil {
		b.WriteString(render.RenderFrameWaitEvidence([]types.TraceFrameWaitEvidenceSide{{Source: sourceLabel, Wait: wait}}, ""))
	}
	// Keep each marker's own ruler next to the selected-window account and
	// before long rank/resource detail can fall into the blob preview gap.
	if result.WindowStats != nil {
		b.WriteString(render.RenderFrameRunningAccount(result.WindowStats.FrameRunning, ""))
		writeIOPairingDiagnostics(&b, result.WindowStats.IOInFlight, false)
		writeTraceBusinessSpanSchedulerPreview(&b, result.WindowStats.TraceSpans, payloadRef)
		if len(result.WindowStats.TopRunning)+len(result.WindowStats.RunnableTop)+len(result.WindowStats.SleepTop)+len(result.WindowStats.DStateTop)+len(result.WindowStats.IOWaitTop)+len(result.WindowStats.StateChurn)+len(result.WindowStats.StateDrilldownPlan) > 0 {
			b.WriteString("- " + types.TraceSchedulerStateAccountingSummaryGuidance + "\n")
		}
	}
	// B33-WAITPREVIEW (2026-08-01): target wait occurrences already have a
	// complete typed account, but the ordinary thread_timeline preview lists
	// only its first 12 scheduler intervals. A small wait rowset can therefore
	// sit later in the payload even though it is exactly the finite answer the
	// caller requested. Publish that typed rowset near the head of every
	// target-anchored result. This is a value carrier, not a question/answer
	// classifier: it reads no request prose and does not narrow causal views.
	// Large rowsets remain explicitly truncated and keep payload_ref as the
	// lossless continuation rather than flooding the model context.
	writeTraceTargetWaitOccurrencePreview(&b, traceQueryTargetWindowStatesAccount(result), payloadRef)
	// B46-REL3 (2026-08-02): keep exact pair/ruler and non-authority
	// boundaries before the compact board so StoreBlob's bounded head cannot
	// expose the values while truncating their arithmetic/mechanism caliber.
	// Exploration must see the comparison contract before it sees the first
	// comparable value. This remains typed transport only and never selects a
	// conclusion.
	writeTraceRootCauseRelationAuthorityPreview(&b, result)
	// B37-RANKPREVIEW (2026-08-01): root_cause_rank can share a composite
	// result with enough wakeup/resource detail that StoreBlob's bounded head
	// and tail preview hides the complete rank board in the omitted middle.
	// The model then has to page through the lossless JSON merely to recover
	// the already-bounded, already-sorted candidate roster. Publish a compact
	// typed mirror near the head. This is a transport/value carrier only: it
	// preserves engine order and values, reads no request/answer prose, and
	// neither elects a cause nor changes the full rank/projection sections.
	writeTraceRootCauseRankPreview(&b, traceQueryRootCauseRankForHeadPreview(result), payloadRef)
	writeTraceSleepInventoryPreview(&b, traceQueryTargetWindowStatesAccount(result), payloadRef)
	writeTraceBinderWaitInventoryPreview(&b, traceQueryTargetWindowStatesAccount(result), payloadRef)
	writeTraceIntervalDepthDurationHead(&b, result.WindowStats)
	var ioRollupOverflow string
	if result.WindowStats != nil {
		ioRollupOverflow = writeIOResidencePreview(&b, result.WindowStats.IOInFlight)
	}
	for _, suppression := range result.LifecycleSuppressions {
		fmt.Fprintf(&b, "lifecycle_suppression conflict_tid=%d signal=%s boundary_line=%d boundary_ts=%.6f scope=%s affects_target=%t affected_lanes=%s preserved_lanes=%s frame_ownership_status=%s candidate_selectors=%s suggested_queries=%s\n",
			suppression.ConflictTID, sanitizeForBanner(suppression.Signal), suppression.BoundaryLine, suppression.BoundaryTs,
			sanitizeForBanner(suppression.Scope), suppression.AffectsTarget,
			sanitizeForBanner(strings.Join(suppression.AffectedLanes, ",")),
			sanitizeForBanner(strings.Join(suppression.PreservedLanes, ",")),
			sanitizeForBanner(firstNonEmptyTraceString(suppression.FrameOwnershipStatus, "not_applicable")),
			sanitizeForBanner(strings.Join(suppression.CandidateSelectors, ",")),
			sanitizeForBanner(strings.Join(suppression.SuggestedQueries, "|")))
	}
	if captureCompletenessCaveat != "" {
		fmt.Fprintf(&b, "capture_completeness=%s\n", captureCompletenessCaveat)
	}
	for _, caveat := range rawPerfCaptureCaveats {
		fmt.Fprintf(&b, "raw_perf_capture_completeness=%s\n", caveat)
	}
	for i, source := range result.TraceArtifacts {
		if i >= 8 {
			fmt.Fprintf(&b, "trace_artifacts_omitted=%d see=payload_ref\n", len(result.TraceArtifacts)-i)
			break
		}
		fmt.Fprintf(&b, "trace_artifact kind=%s source=%s virtual_line_base=%d local_lines=%d events=%d time_domain=%s canonical_domain=%s alignment=%s calibrated=%t causal_compatible=%t bytes=%d isolation_reason=%s\n",
			sanitizeForBanner(source.Kind), sanitizeForBanner(filepath.Base(source.SourcePath)), source.VirtualLineBase, source.LocalLineCount, source.EventCount,
			sanitizeForBanner(source.TimeDomain), sanitizeForBanner(source.CanonicalTimeDomain), sanitizeForBanner(source.ClockAlignment), source.ClockCalibrated, source.CausalCompatible, source.SourceBytes, sanitizeForBanner(source.IsolationReason))
	}
	if result.IndexWindowed {
		fmt.Fprintf(&b, "index_windowed=true scanned_lines=%d index_time=%.6f..%.6f index_lines=%d..%d\n", result.ScannedLineCount, result.IndexTimeStart, result.IndexTimeEnd, result.IndexLineStart, result.IndexLineEnd)
	}
	if diagnostic := traceQueryIndexDiagnostic(result); diagnostic != "" {
		fmt.Fprintf(&b, "parse_diagnostic=%s\n", diagnostic)
	}
	// SUPP-CANCEL (2026-07-14): the in-view cancellation disclosure renders
	// EARLY (head-preview safe) — the sections below only ever show COMPLETE
	// faces; everything unfinished was discarded whole by the engine.
	if vc := result.ViewCancellation; vc != nil {
		fmt.Fprintf(&b, "view_cancellation=true reason=%s scanned_units=%d discarded_sections=%s (unfinished sections discarded whole, published sections are complete; narrow the time window or reduce the scope to complete the view)\n",
			sanitizeForBanner(vc.Reason), vc.ScannedUnits, sanitizeForBanner(strings.Join(vc.DiscardedFaces, ",")))
	}
	if result.UnparsedLineCount > 0 || result.ParseLinePanics > 0 || result.ClockRegressions > 0 {
		fmt.Fprintf(&b, "scanned_lines=%d parsed_events=%d unparsed_lines=%d parse_line_panics=%d clock_regressions=%d\n",
			result.ScannedLineCount, result.EventCount, result.UnparsedLineCount, result.ParseLinePanics, result.ClockRegressions)
	}
	if result.TraceFlavor != "" {
		fmt.Fprintf(&b, "trace_flavor=%s confidence=%.2f\n", result.TraceFlavor, result.FlavorConfidence)
	}
	if result.Platform != "" {
		fmt.Fprintf(&b, "platform=%s framework_mode=%s\n", result.Platform, result.FrameworkMode)
	}
	if result.PlatformCandidate != "" {
		fmt.Fprintf(&b, "platform_candidate=%s confidence=%.2f\n", result.PlatformCandidate, result.PlatformCandidateConfidence)
	}
	if len(result.FrameworkSurfaces) > 0 {
		var parts []string
		for _, surface := range result.FrameworkSurfaces {
			parts = append(parts, fmt.Sprintf("%s:%d", surface.Surface, surface.ProcessCount))
		}
		fmt.Fprintf(&b, "framework_surfaces=%s\n", sanitizeForBanner(strings.Join(parts, ",")))
	}
	if len(result.FlavorSignals) > 0 {
		fmt.Fprintf(&b, "trace_flavor_signals=%s\n", sanitizeForBanner(strings.Join(result.FlavorSignals, ",")))
	}
	if result.View == "event_search" {
		fmt.Fprintf(&b, "matched_events=%d\n", len(result.Events))
	}
	if result.PrioritySemantics != "" {
		fmt.Fprintf(&b, "priority_semantics=%s\n", result.PrioritySemantics)
	}
	if authority := traceQueryEvidenceAuthority(result); authority != nil {
		if authority.FrequencyTransitionEventCount > 0 || authority.FrequencyClockSetRateEventCount > 0 {
			fmt.Fprintf(&b, "frequency_authority cpu_frequency_rows=%d clock_set_rate_events=%d transition_authority=%s frequency_supply_conclusion=%s typed_supply_evidence=%s (the two typed counts are separate background activity and neither count by itself proves low frequency, throttling, or compute-supply shortage)\n",
				authority.FrequencyTransitionEventCount,
				authority.FrequencyClockSetRateEventCount,
				sanitizeForBanner(authority.FrequencyTransitionAuthority),
				sanitizeForBanner(authority.FrequencySupplyConclusion),
				sanitizeForBanner(strings.Join(authority.FrequencyTypedSupplyEvidence, ",")))
		}
		for _, witness := range authority.FrequencyLimitWitnesses {
			fmt.Fprintf(&b, "frequency_limit_witness cpu=%d min=%dkHz max=%dkHz limit_rows=%d witness_line=%d witness_ts=%.6f window=%.6f..%.6f authority=%s policy_limit_status=%s binding_caliber=%s %s (the row proves that a policy ceiling was present; an actual frequency below the ceiling neither negates that limit nor proves its binding performance impact)\n",
				witness.CPU,
				witness.MinFrequencyKHz,
				witness.MaxFrequencyKHz,
				witness.LimitRowCount,
				witness.WitnessLine,
				witness.WitnessTs,
				witness.WindowStartTs,
				witness.WindowEndTs,
				sanitizeForBanner(witness.Authority),
				sanitizeForBanner(authority.FrequencyPolicyLimitStatus),
				sanitizeForBanner(authority.FrequencyLimitBindingCaliber),
				traceQueryFrequencyPolicyCountCaliber(witness.MaxFrequencyKHz),
			)
		}
	}
	b.WriteString("\n")
	writeTraceQueryPayloadRefLine(&b, payloadRef, true)
	if result.WindowStats != nil && (len(result.WindowStats.StateDrilldownPlan) > 0 || result.WindowStats.IdleWholeWindowSleepers != nil) {
		// The state-first handoff is an action-bearing root-cause surface, not
		// inventory detail. Render it before the verbose wakeup/rank sections so
		// StoreBlob's bounded head preview cannot hide it in the omitted middle.
		b.WriteString("## State drilldown\n")
		writeTraceStateDrilldownSummary(&b, result.WindowStats.StateDrilldownPlan, result.WindowStats.IdleWholeWindowSleepers)
		b.WriteString("\n")
	}
	if len(result.SpanWindows) > 0 {
		b.WriteString("## Span windows\n")
		for _, span := range result.SpanWindows {
			fmt.Fprintf(&b, "- span %s %q %.6f..%.6f kind=%s duration=%.3fms source=%s lines=%d-%d\n",
				traceQueryFrameLaneIdentity(span.Thread, span.CPU, span.CPUKnown, span.CPUStatus), span.Name, span.StartTs, span.EndTs, firstNonEmptyTraceString(span.Kind, "sync"), span.DurationMs, traceQuerySourceBasename(span.SourcePath), span.StartLine, span.EndLine)
		}
		b.WriteString("\n")
	}
	if result.WindowSweep != nil {
		writeTraceWindowSweepSummary(&b, result.WindowSweep)
	}
	if result.FrameRootCauseBundle != nil {
		writeTraceFrameRootCauseBundleSummary(&b, result.FrameRootCauseBundle)
	}
	if result.WakeupChain != nil {
		b.WriteString("## Wakeup chain\n")
		// P0-E CHAIN-PATH (ledger §22.1): one line per REAL branch (each a
		// true waker chain ending at the target); the flattened cross-branch
		// walk survives only for identity-less legacy results. The line
		// prefix stays byte-identical so the legacy text-parse lane keeps
		// reconstructing one candidate per line.
		if branches := traceQueryWakeupChainBranches(*result.WakeupChain); len(branches) > 0 {
			for _, br := range branches {
				fmt.Fprintf(&b, "- wakeup_chain path=%s\n", sanitizeForBanner(br.Path))
			}
		} else if path := traceQueryWakeupChainPath(*result.WakeupChain); path != "" {
			fmt.Fprintf(&b, "- wakeup_chain path=%s\n", sanitizeForBanner(path))
		}
		// RN-14a (§7.9): the via_thread verdict is a dedicated stanza so the
		// on-chain-root-cause vs scheduling-contention ruling survives
		// paraphrase.
		if via := result.WakeupChain.ViaThread; via != nil {
			fmt.Fprintf(&b, "- %s\n", sanitizeForBanner(via.Summary))
		}
		if len(result.WakeupChain.Edges) > 0 {
			b.WriteString("- " + types.TraceWakeupPreWaitGuidance + "\n")
		}
		for _, edge := range result.WakeupChain.Edges {
			edge = traceQueryWakeupEdgeLatencyForPublication(edge)
			priorityProof := ""
			cpuProof := traceQueryWakeupEdgeCPUProof(edge)
			if edge.WakerPrioritySource != "" {
				priorityProof += " waker_prio_source=" + sanitizeForBanner(edge.WakerPrioritySource)
			}
			if edge.WakeePrioritySource != "" {
				priorityProof += " wakee_prio_source=" + sanitizeForBanner(edge.WakeePrioritySource)
			}
			if edge.WakerPriorityArtifactSource != "" {
				priorityProof += " " + types.TraceNoteKeyWakerPriorityArtifactSource + "=" + sanitizeForBanner(edge.WakerPriorityArtifactSource)
			}
			if edge.WakeePriorityArtifactSource != "" {
				priorityProof += " " + types.TraceNoteKeyWakeePriorityArtifactSource + "=" + sanitizeForBanner(edge.WakeePriorityArtifactSource)
			}
			if edge.WakeePriorityAuthority != "" {
				priorityProof += " wakee_prio_authority=" + sanitizeForBanner(edge.WakeePriorityAuthority)
			}
			if edge.PriorityRelationCaliber != "" {
				priorityProof += " priority_relation_caliber=" + sanitizeForBanner(edge.PriorityRelationCaliber)
			}
			fmt.Fprintf(&b, "- %s -> %s at %.6f line %d (%s latency_caliber=%s)%s waker_prio=%d/%s wakee_prio=%d/%s%s relation=%s priority_inversion_candidate=%t [%s]%s\n",
				traceThreadLabel(edge.Waker), traceThreadLabel(edge.Wakee), edge.WakeupTs, edge.WakeupLine,
				types.TraceWakeupPreWaitDisplay(traceThreadLabel(edge.Wakee), fmt.Sprintf("%.3f", edge.LatencyMs)),
				sanitizeForBanner(edge.LatencyCaliber),
				cpuProof,
				edge.WakerPriority, sanitizeForBanner(edge.WakerPriorityClass), edge.WakeePriority, sanitizeForBanner(edge.WakeePriorityClass),
				priorityProof,
				sanitizeForBanner(traceQueryPriorityRelationForPublication(edge.PriorityRelation, edge.PriorityRelationCaliber)),
				traceQueryPriorityInversionForPublication(edge.PriorityInversionCandidate, edge.PriorityRelationCaliber),
				types.RuntimeWakeupProcessDisplay(types.RuntimeWakeupThread(edge.Waker), types.RuntimeWakeupThread(edge.Wakee)), traceQueryWakeupMeasuredWaitSuffix(edge))
		}
		// WAKE-CENSUS (§29.58) / WAKE-CENSUS-D 2A (§29.58.4): the per-pair
		// WINDOW-TOTAL raw wakeup counts on the query-time face too
		// (blocked_reason_census banner 同构) — each count covers every raw
		// sched_wakeup row waking that chain-thread wakee across the analysis
		// window (counted independently of the chain expansion), so a reader
		// never re-counts the edge rows above. The exit split partitions the
		// count by the state the wakee left (sleep/D/other — measurement
		// facts, never causal attribution).
		for _, pair := range result.WakeupChain.WakeupEdgeCensus {
			split := tracequery.WakeupEdgeCensusExitSplitLabel(pair)
			if split != "" {
				split = " " + split
			}
			fmt.Fprintf(&b, "- wakeup_edge_census %s -> %s count=%d%s first=%.6f last=%.6f\n",
				traceThreadLabel(pair.Waker), traceThreadLabel(pair.Wakee), pair.Count, split, pair.FirstTs, pair.LastTs)
		}
		if result.WakeupChain.WakeupEdgeCensusOverflowPairs > 0 {
			fmt.Fprintf(&b, "- wakeup_edge_census_overflow pairs=%d edges=%d (beyond the census pair cap)\n",
				result.WakeupChain.WakeupEdgeCensusOverflowPairs, result.WakeupChain.WakeupEdgeCensusOverflowEdges)
		}
		if len(result.WakeupChain.CausalImpacts) > 0 || len(result.WakeupChain.AggregatedImpacts) > 0 {
			b.WriteString("- " + types.TraceDependencyAnalysisWindowGuidance + "\n")
		}
		for _, impact := range result.WakeupChain.CausalImpacts {
			impact = traceQueryPriorityCausalImpactForPublication(impact)
			projection := traceQueryProjectedActualFields(impact.ProjectedImpactMs, impact.ProjectedTotalMs, impact.ActualImpactMs, impact.ActualTotalMs, impact.ActualWindow.StartTs, impact.ActualWindow.EndTs)
			provenLower, unknownOrNonLower := traceQueryPriorityCoverageNoteValues(impact.PriorityRelationCaliber, impact.PriorityRelationProvenLowerMs, impact.PriorityRelationUnknownOrNonLowerMs)
			priorityProof := traceQueryPriorityProofBannerFields(impact.PrioritySource, impact.PriorityArtifactSource, impact.TargetPrioritySource, impact.TargetPriorityArtifactSource, impact.PriorityRelationArtifactSources, impact.PriorityRelationCaliber, provenLower, unknownOrNonLower)
			fmt.Fprintf(&b, "- causal_impact thread=%s depth=%d causality=%s dominant_state=%s impact=%.3fms total=%.3fms target_impact=%.3fms%s fragments=%d switches=%d max_segment=%.3fms p95_segment=%.3fms running=%.3fms runnable=%.3fms sleep=%.3fms d_state=%.3fms io_wait=%.3fms prio=%d/%s target_prio=%d/%s%s "+types.TraceNoteKeyPriorityRelation+"=%s priority_inversion_candidate=%t lines=%d-%d — %s\n",
				traceThreadLabel(impact.Thread), impact.ChainDepth, traceQueryCausalityLabel(impact.OnChain),
				sanitizeForBanner(impact.DominantState), impact.DominantImpactMs, impact.TotalMs, impact.TargetBlockedMs,
				projection, impact.FragmentCount, impact.StateSwitches, impact.MaxSegmentMs, impact.P95SegmentMs,
				impact.RunningMs, impact.RunnableMs, impact.SleepMs, impact.DStateMs, impact.IOWaitMs,
				impact.Priority, sanitizeForBanner(impact.PriorityClass), impact.TargetPriority, sanitizeForBanner(impact.TargetPriorityClass), priorityProof,
				sanitizeForBanner(traceQueryPriorityRelationForPublication(impact.PriorityRelation, impact.PriorityRelationCaliber)),
				traceQueryPriorityInversionForPublication(impact.PriorityInversionCandidate, impact.PriorityRelationCaliber),
				impact.LineStart, impact.LineEnd, sanitizeForBanner(impact.Summary))
		}
		for _, aggregate := range result.WakeupChain.AggregatedImpacts {
			aggregate = traceQueryPriorityCausalAggregateForPublication(aggregate)
			occurrenceWindows := traceQueryOccurrenceWindowsCompact(aggregate.OccurrenceWindows, 4)
			projection := traceQueryProjectedActualFields(aggregate.ProjectedImpactMs, aggregate.ProjectedTotalMs, aggregate.ActualImpactMs, aggregate.ActualTotalMs, aggregate.ActualFirstTs, aggregate.ActualLastTs)
			provenLower, unknownOrNonLower := traceQueryPriorityCoverageNoteValues(aggregate.PriorityRelationCaliber, aggregate.PriorityRelationProvenLowerMs, aggregate.PriorityRelationUnknownOrNonLowerMs)
			priorityProof := traceQueryPriorityProofBannerFields("", "", "", "", aggregate.PriorityRelationArtifactSources, aggregate.PriorityRelationCaliber, provenLower, unknownOrNonLower)
			fmt.Fprintf(&b, "- aggregated_impact thread=%s path=%s depth=%d occurrences=%d occurrence_windows=%s dominant_state=%s impact=%.3fms total=%.3fms target_impact=%.3fms%s fragments=%d switches=%d max_segment=%.3fms running=%.3fms runnable=%.3fms sleep=%.3fms d_state=%.3fms io_wait=%.3fms%s "+types.TraceNoteKeyPriorityRelation+"=%s priority_inversion_candidate=%t lines=%d-%d — %s\n",
				traceThreadLabel(aggregate.Thread), sanitizeForBanner(aggregate.Path), aggregate.ChainDepth, aggregate.OccurrenceCount,
				occurrenceWindows, sanitizeForBanner(aggregate.DominantState), aggregate.DominantImpactMs, aggregate.TotalMs, aggregate.TargetBlockedMs,
				projection, aggregate.FragmentCount, aggregate.StateSwitches, aggregate.MaxSegmentMs,
				aggregate.RunningMs, aggregate.RunnableMs, aggregate.SleepMs, aggregate.DStateMs, aggregate.IOWaitMs,
				priorityProof,
				sanitizeForBanner(traceQueryPriorityRelationForPublication(aggregate.PriorityRelation, aggregate.PriorityRelationCaliber)),
				traceQueryPriorityInversionForPublication(aggregate.PriorityInversion, aggregate.PriorityRelationCaliber),
				aggregate.LineStart, aggregate.LineEnd, sanitizeForBanner(aggregate.Summary))
			traceQueryWriteOccurrenceRows(&b, "aggregate_occurrence", 0, aggregate.Thread, aggregate.OccurrenceWindows)
		}
		for _, root := range result.WakeupChain.RootEvidence {
			fmt.Fprintf(&b, "- root_evidence=%s thread=%s duration=%.3fms lines=%d-%d confidence=%.2f — %s\n",
				root.Type, traceThreadLabel(root.Thread), root.DurationMs, root.LineStart, root.LineEnd, root.Confidence, root.Summary)
		}
		for _, wait := range result.WakeupChain.BinderWaits {
			fmt.Fprintf(&b, "- binder_wait transaction=%d %s -> %s duration=%.3fms flags=%s oneway=%t sync_like=%t blocking_candidate=%t send_line=%d receive_line=%d sleep_line=%d wake_line=%d confidence=%.2f — %s\n",
				wait.TransactionID, traceThreadLabel(wait.Thread), traceThreadLabel(wait.Peer), wait.DurationMs, sanitizeForBanner(wait.Flags), wait.Oneway, wait.SyncLike, wait.BlockingCandidate, wait.SendLine, wait.ReceiveLine, wait.SleepLine, wait.WakeupLine, wait.Confidence, wait.Summary)
			for _, caveat := range wait.Caveats {
				fmt.Fprintf(&b, "  binder_wait_detail=%s\n", caveat)
			}
		}
		writeTraceIPCEdges(&b, result.WakeupChain.IPCEdges)
		b.WriteString("\n")
	}
	if result.RootCauseRank != nil {
		b.WriteString("## Root cause rank\n")
		// The rows in their record order (tracequery.RootCauseRankRecordOrder):
		// the summary fallback reader keys a record's identity on it.
		rankRows, _ := tracequery.RootCauseRankRecordOrder(result.RootCauseRank.Items, result.RootCauseRank.AbsorbedItems)
		for _, item := range rankRows {
			occurrenceWindows := traceQueryOccurrenceWindowsCompact(item.OccurrenceWindows, 4)
			// QH2-A 件2 站② (§29.55 观察③ 族裁延伸, 2026-07-14): a
			// composite-score row's POSITIVE value slots never wear the ms
			// suit on this LLM-facing rank text — the published value is a
			// score over mixed units, not wall clock, and the caliber word
			// rides each slot. Zero slots and every non-composite row stay
			// byte-identical; the numbers are untouched. RANKDIS-M18
			// (§29.104.17 裁定② 2026-07-16): the wire typed field names —
			// formerly "out of scope (留裁)" — are now ruled and implemented:
			// composite rows re-key impact_ms/projected_impact_ms/
			// cumulative_impact_ms/effective_impact_ms → *_score on the JSON
			// payload (RootCauseRankItem.MarshalJSON) and the observation
			// note face (traceQueryTypedPriorityRichNotes), and io_pressure
			// joined block_io_by_inode on this word face (registry wire arm
			// CausalTokenCompositeValueWire).
			rankValue := traceQueryRankImpactValue(item.Type)
			projection := traceQueryProjectedActualFieldsValued(rankValue, item.ProjectedImpactMs, item.CumulativeImpactMs, item.ActualImpactMs, item.ActualTotalMs, item.ActualStartTs, item.ActualEndTs)
			impactValue := rankValue(item.ImpactMs)
			cumulativeValue := rankValue(item.CumulativeImpactMs)
			effectiveValue := rankValue(traceQueryRootCauseEffectiveImpact(item))
			targetValue := rankValue(item.TargetImpactMs)
			scoreField := fmt.Sprintf(" score=%.3f", item.Score)
			if strings.TrimSpace(item.Type) == "io_pressure" {
				impactValue = "not_applicable(background activity index)"
				cumulativeValue = "not_applicable(no chain account)"
				effectiveValue = "0.000ms"
				targetValue = "0.000ms"
				projection = ""
				scoreField = fmt.Sprintf(" activity_index=%.3f score_caliber=%s", item.CumulativeImpactMs, sanitizeForBanner(item.IOPressureScoreCaliber))
			}
			backgroundRank := ""
			if item.BackgroundRank > 0 && traceQueryRootCauseItemIsSemanticSpanWork(item.Type) {
				// DCS E6 (ledger §23.1 ruling ③): the typed non-chain board
				// position rides the same text face the model consumes rank
				// rows from — the mention gate reads background_rank<=3.
				backgroundRank = fmt.Sprintf(" background_rank=%d", item.BackgroundRank)
			}
			reconciliation := ""
			if item.AbsorbedRankRows > 0 && strings.TrimSpace(item.RankFamilyKey) != "" {
				reconciliation = fmt.Sprintf(" absorbed_rank_rows=%d rank_family_key=%s", item.AbsorbedRankRows, sanitizeForBanner(item.RankFamilyKey))
			} else if item.AbsorbedByRankFamily {
				reconciliation = " absorbed_by_rank_family=true absorbed_into=" + sanitizeForBanner(item.AbsorbedIntoFamily)
			}
			physicalSource := ""
			if strings.TrimSpace(item.PhysicalSourcePath) != "" {
				physicalSource = " physical_source=" + traceQuerySourceBasename(item.PhysicalSourcePath)
			}
			// Display authority is board-target-bound. The engine's historical
			// empty-relevance ordinal lane remains untouched, but is not a
			// claim that an unbound observation is a target cause.
			rankChannel := ""
			if item.Rank > 0 {
				rankChannel = " rank_channel=" + tracequery.RootCauseRankDisplayChannel(*result.RootCauseRank, item)
			}
			if ruler := tracequery.RootCauseRankIOValueDescription(item); ruler != "" {
				scoreField += " " + ruler
			}
			provenLower, unknownOrNonLower := traceQueryPriorityCoverageNoteValues(item.PriorityRelationCaliber, item.PriorityRelationProvenLowerMs, item.PriorityRelationUnknownOrNonLowerMs)
			priorityProof := traceQueryPriorityProofBannerFields("", "", "", "", item.PriorityRelationArtifactSources, item.PriorityRelationCaliber, provenLower, unknownOrNonLower)
			// row_window (RANKDIS-EXT B11, §29.104.16.1 M24): this is the
			// ROW's own segment window — one of four window= meanings that
			// shared a bare key on this surface (row segment / query
			// selected_window / first-last observation span / candidate
			// sub-window). The row-segment meaning wears its own word;
			// selected_window= / candidate_window= were already scoped and
			// the interaction first-last face wears first_last= (same batch).
			fmt.Fprintf(&b, "- rank=%d%s tier=%s%s type=%s thread=%s row_window=%.6f..%.6f occurrence_windows=%s dominant_state=%s running=%.3fms runnable=%.3fms sleep=%.3fms d_state=%.3fms io_wait=%.3fms impact=%s cumulative_impact=%s effective_impact=%s target_impact=%s%s%s confidence=%.2f lines=%d-%d source=%s%s causality=%s chain_relevance=%s chain_depth=%d%s overlap=%.3fms edge_count=%d nearest_chain=%s nearest_window=%.6f..%.6f span=%s perf_context=%s perf_contexts=%s%s — %s\n",
				item.Rank, rankChannel, item.Tier, backgroundRank, item.Type, traceThreadLabel(item.Thread), item.StartTs, item.EndTs,
				occurrenceWindows, sanitizeForBanner(item.DominantState), item.RunningMs, item.RunnableMs, item.SleepMs, item.DStateMs, item.IOWaitMs,
				impactValue, cumulativeValue, effectiveValue, targetValue, projection, scoreField, item.Confidence,
				item.LineStart, item.LineEnd, item.Source, physicalSource, sanitizeForBanner(item.Causality), sanitizeForBanner(item.ChainRelevance), item.ChainDepth, priorityProof, item.OverlapMs, item.EdgeCount,
				traceThreadLabel(item.NearestChainThread), item.NearestChainWindow.StartTs, item.NearestChainWindow.EndTs, traceQueryRootCauseSpanCompact(item), traceQueryPerfContextCompact(item.PerfContext), traceQueryPerfRoleContextsCompact(item.PerfContexts, 4), reconciliation, item.Summary)
			writeTracePerfContextCaveats(&b, "  ", fmt.Sprintf("rank_perf_context_caveat rank=%d caveat", item.Rank), item.PerfContext)
			writeTracePerfContextIdentityDetails(&b, "  ", "rank_perf_context_thread_identity", item.PerfContext)
			writeTraceRootCausePerfRoles(&b, item.Rank, item.PerfContexts)
			writeTraceRootCauseBlockingDetail(&b, item)
			traceQueryWriteOccurrenceRows(&b, "rank_occurrence", item.Rank, item.Thread, item.OccurrenceWindows)
		}
		for _, caveat := range result.RootCauseRank.Caveats {
			fmt.Fprintf(&b, "- root_cause_caveat=%s\n", caveat)
		}
		b.WriteString("\n")
	}
	if result.InteractionStats != nil {
		b.WriteString("## Interaction stats\n")
		for _, item := range result.InteractionStats.Items {
			// first_last (RANKDIS-EXT B11, §29.104.16.1 M24): this pair is
			// the FIRST and LAST observed interaction timestamps — not a
			// bounded analysis window; the bare window= word made it read as
			// one of the query/segment windows.
			fmt.Fprintf(&b, "- peer=%s total=%d wake_to_target=%d wake_from_target=%d binder_to_target=%d binder_from_target=%d lines=%d-%d first_last=%.6f..%.6f — %s\n",
				traceThreadLabel(item.Peer), item.TotalInteractions, item.WakeupsToTarget, item.WakeupsFromTarget, item.BinderToTarget, item.BinderFromTarget, item.FirstLine, item.LastLine, item.FirstTs, item.LastTs, item.Summary)
		}
		for _, caveat := range result.InteractionStats.Caveats {
			fmt.Fprintf(&b, "- interaction_caveat=%s\n", caveat)
		}
		b.WriteString("\n")
	}
	if result.IPCGraph != nil {
		b.WriteString("## IPC graph\n")
		writeTraceIPCEdges(&b, result.IPCGraph.Edges)
		writeTraceBinderEvents(&b, result.IPCGraph.BinderEvents)
		for _, caveat := range result.IPCGraph.Caveats {
			fmt.Fprintf(&b, "- ipc_caveat=%s\n", caveat)
		}
		b.WriteString("\n")
	}
	writeTraceProcessProfilePreview(&b, result.ProcessProfile)
	if result.ProcessMeasurements != nil {
		b.WriteString(TraceProcessMeasurementsText(*result.ProcessMeasurements))
	}
	if result.Measurements != nil {
		b.WriteString(TraceMeasurementsText(*result.Measurements))
	}
	if result.TransactionHandoffs != nil {
		b.WriteString(TraceTransactionHandoffsText(*result.TransactionHandoffs))
	}
	if result.PreferredFrameRate != nil {
		b.WriteString(TracePreferredFrameRateText(*result.PreferredFrameRate))
	}
	if result.CPUStateFrequency != nil {
		b.WriteString("## CPU状态与频率联合区间\n")
		b.WriteString(TraceCPUStateFrequencyText(*result.CPUStateFrequency, 8))
	}
	if result.ResourceStack != nil {
		b.WriteString(TraceResourceStackText(boundedResourceStackHandoff(*result.ResourceStack), 8))
	}
	if result.PerfSamplingTree != nil {
		b.WriteString(TracePerfSamplingTreeText(boundedPerfSamplingTree(*result.PerfSamplingTree)))
	}
	if result.RenderingCandidates != nil {
		b.WriteString(TraceRenderingCandidatesText(*result.RenderingCandidates, 12))
	}
	if result.LaunchInstances != nil {
		b.WriteString(TraceLaunchInstancesToolText(*result.LaunchInstances))
	}
	if result.Timeline != nil {
		b.WriteString("## Thread timeline\n")
		if head := result.Timeline.HeadState; head != nil {
			fmt.Fprintf(&b, "- head_state status=%s boundary=%.6f state=%s actual_start=%.6f source_line=%d reason=%s\n",
				sanitizeForBanner(head.Status), head.BoundaryTs, sanitizeForBanner(string(head.State)), head.ActualStartTs, head.SourceLine, sanitizeForBanner(head.Reason))
		}
		writeTraceTimelineStateTotals(&b, result.Timeline.Intervals)
		for i, it := range result.Timeline.Intervals {
			if i >= 12 {
				fmt.Fprintf(&b, "... omitted %d interval(s); see payload_ref (state_total rows above already sum ALL intervals)\n", len(result.Timeline.Intervals)-i)
				break
			}
			fmt.Fprintf(&b, "- %s %.6f..%.6f %.3fms lines=%d-%d wake_line=%d%s\n",
				it.State, it.StartTs, it.EndTs, it.DurationMs, it.StartLine, it.EndLine, it.WakeupLine, traceQueryIntervalActualFields(it))
		}
		b.WriteString("\n")
	}
	if result.SchedulerLatency != nil {
		b.WriteString("## Scheduler latency stats\n")
		fmt.Fprintf(&b, "- count=%d mean=%.3fms p50=%.3fms p95=%.3fms p99=%.3fms max=%.3fms\n",
			result.SchedulerLatency.Count, result.SchedulerLatency.MeanMs, result.SchedulerLatency.P50Ms, result.SchedulerLatency.P95Ms, result.SchedulerLatency.P99Ms, result.SchedulerLatency.MaxMs)
		for _, item := range result.SchedulerLatency.Items {
			fmt.Fprintf(&b, "- runnable_wait %s %.6f..%.6f duration=%.3fms cpu=%s cpu_continuity=%s core_class=%s freq=%dkHz weighted_freq=%dkHz observed_max_freq=%dkHz%s prio=%d/%s query_window_same_cpu_busy=%.3fms query_window_same_cpu_idle=%.3fms query_window_other_cpu_idle=%.3fcpu_ms query_window_high_prio_running=%.3fms high_prio_overlap=%.3fms query_window_system_or_kernel_running=%.3fms system_or_kernel_overlap=%.3fms system_or_kernel_competitors=%d lines=%d-%d — %s\n",
				traceThreadLabel(item.Thread), item.StartTs, item.EndTs, item.DurationMs, traceCPUOrUnknown(item.CPU), sanitizeForBanner(item.CPUContinuity), sanitizeForBanner(item.CoreClass), item.Frequency, item.WeightedFrequency, item.ObservedMaxFrequency, traceFrequencySampleDetail(item.FrequencySample), item.Priority, item.PriorityClass, item.SameCPUBusyMs, item.SameCPUIdleMs, item.OtherCPUIdleMs, item.HighPriorityRunningMs, item.HighPriorityRunningOverlapMs, item.SystemOrKernelRunningMs, item.SystemOrKernelRunningOverlapMs, item.SystemOrKernelCompetitorCount, item.StartLine, item.EndLine, traceQuerySchedulerContextDetail(item.ContextScope, item.Summary))
		}
		for _, caveat := range result.SchedulerLatency.Caveats {
			fmt.Fprintf(&b, "- scheduler_latency_caveat=%s\n", caveat)
		}
		b.WriteString("\n")
	}
	if result.WindowStats != nil {
		b.WriteString("## Window stats\n")
		// Keep the canonical generator census ahead of the variable-length
		// resource rows: another target-account explanation must not push
		// this independent measured period into StoreBlob's omitted middle.
		// Composite views retain the unchanged typed field in the payload.
		if strings.EqualFold(strings.TrimSpace(result.View), "window_stats") {
			writeTraceVsyncGeneratorCensus(&b, result.WindowStats.VsyncGeneratorCensus)
		}
		// Keep the bounded process census, roster fold and unit/population
		// caveats together before generic resource detail can split them at
		// StoreBlob's head cutoff. Retain the canonical-view-only display;
		// composite views still carry this unchanged account in the payload.
		if strings.EqualFold(strings.TrimSpace(result.View), "window_stats") {
			writeTraceProcessDomainCensus(&b, result.WindowStats.ProcessDomainCensus)
		}
		// WIRENOTE (P3-2 升级为真接线洞, 2026-07-25): WindowStats.Caveats was
		// rendered NOWHERE — the per-PID narrowing roster (suppressed_pids)
		// and the sibling stats-level integrity caveats never reached the
		// tool face on any WindowStats-attaching view. Single render point
		// here covers them all; the seen-set guards the composite views
		// (root_cause_rank) whose scheduler-latency face already copied
		// stats caveats into its own list.
		if len(result.WindowStats.Caveats) > 0 {
			seen := map[string]bool{}
			for _, caveat := range result.Caveats {
				seen[caveat] = true
			}
			if result.SchedulerLatency != nil {
				for _, caveat := range result.SchedulerLatency.Caveats {
					seen[caveat] = true
				}
			}
			for _, caveat := range result.WindowStats.Caveats {
				if seen[caveat] {
					continue
				}
				seen[caveat] = true
				fmt.Fprintf(&b, "- window_stats_caveat %s\n", sanitizeForBanner(caveat))
			}
		}
		if coverage := result.WindowStats.SchedulerHeadCoverage; coverage != nil {
			if coverage.SubjectCensusStatus == "not_evaluated" {
				fmt.Fprintf(&b, "- scheduler_head_coverage status=%s boundary=%.6f reason=%s subject_census=not_evaluated missing_cpus=not_evaluated missing_threads=not_evaluated\n",
					sanitizeForBanner(coverage.Status), coverage.BoundaryTs, sanitizeForBanner(coverage.Reason))
			} else {
				fmt.Fprintf(&b, "- scheduler_head_coverage status=%s boundary=%.6f reason=%s subject_census=%s missing_cpus=%d:%v missing_threads=%d:%v\n",
					sanitizeForBanner(coverage.Status), coverage.BoundaryTs, sanitizeForBanner(coverage.Reason), sanitizeForBanner(coverage.SubjectCensusStatus), coverage.MissingCPUCount, coverage.MissingCPUs, coverage.MissingThreadCount, coverage.MissingThreadPIDs)
			}
		}
		if continuity := result.WindowStats.RunnableCPUContinuity; continuity != nil {
			fmt.Fprintf(&b, "- runnable_cpu_continuity total_segments=%d sched_in_segments=%d checked_boundary_segments=%d verified_segments=%d unknown_segments=%d mismatch_segments=%d wakeup_target_conflict_segments=%d mismatch_ratio=%.6f verified=%.3fms unknown=%.3fms mismatch=%.3fms exact_migration_segments=%d open_ended_segments=%d witness_overflow=%d\n",
				continuity.TotalSegments, continuity.SchedInSegments, continuity.CheckedBoundarySegments, continuity.VerifiedSegments, continuity.UnknownSegments,
				continuity.MismatchSegments, continuity.WakeTargetConflictSegments, continuity.MismatchRatio, continuity.VerifiedMs, continuity.UnknownMs,
				continuity.MismatchMs, continuity.ExactMigrationSegments, continuity.OpenEndedSegments, continuity.WitnessOverflow)
			for _, witness := range continuity.Witnesses {
				fmt.Fprintf(&b, "  - continuity_witness thread=%s %.6f..%.6f duration=%.3fms expected_cpu=%s observed_cpu=%s reason=%s lines=%d-%d\n",
					traceThreadLabel(witness.Thread), witness.StartTs, witness.EndTs, witness.DurationMs,
					traceCPUOrUnknown(witness.ExpectedCPU), traceCPUOrUnknown(witness.ObservedCPU), sanitizeForBanner(witness.Reason), witness.StartLine, witness.EndLine)
			}
		}
		for _, cpu := range result.WindowStats.CPU {
			if cpu.BusyIdleStatus == tracequery.CPUBusyIdleStatusUnavailable {
				fmt.Fprintf(&b, "- cpu=%d core_class=%s busy=unavailable idle=unavailable busy_idle_status=unavailable busy_idle_reason=%s freq=%d%s\n",
					cpu.CPU, sanitizeForBanner(cpu.CoreClass), sanitizeForBanner(cpu.BusyIdleReason), cpu.Frequency, traceFrequencyResidencySummary(cpu.FrequencyResidency))
				continue
			}
			status := cpu.BusyIdleStatus
			if status == "" {
				status = tracequery.CPUBusyIdleStatusMeasured
			}
			// P3-SMALLS ③ (2026-07-24): measured rows carry no reason — an
			// empty busy_idle_reason= token is display noise, omit the key.
			reasonClause := ""
			if strings.TrimSpace(cpu.BusyIdleReason) != "" {
				reasonClause = " busy_idle_reason=" + sanitizeForBanner(cpu.BusyIdleReason)
			}
			fmt.Fprintf(&b, "- cpu=%d core_class=%s busy=%.3fms idle=%.3fms busy_idle_status=%s%s freq=%d%s\n",
				cpu.CPU, sanitizeForBanner(cpu.CoreClass), cpu.BusyMs, cpu.IdleMs, sanitizeForBanner(status), reasonClause, cpu.Frequency, traceFrequencyResidencySummary(cpu.FrequencyResidency))
		}
		for _, core := range result.WindowStats.CoreTopology {
			status := core.BusyIdleStatus
			if status == "" {
				status = tracequery.CPUBusyIdleStatusMeasured
			}
			if status == tracequery.CPUBusyIdleStatusUnavailable {
				fmt.Fprintf(&b, "- core_class=%s cpus=%v busy=unavailable idle=unavailable busy_idle_status=unavailable busy_idle_reason=%s runnable_wait=%.3fms high_prio_running=%.3fms system_or_kernel_running=%.3fms max_freq=%dkHz source=%s signal=%s\n",
					sanitizeForBanner(core.Class), core.CPUs, sanitizeForBanner(core.BusyIdleReason), core.RunnableWaitMs, core.HighPriorityRunMs, core.SystemOrKernelRunningMs, core.MaxFrequency, sanitizeForBanner(core.TopologySource), sanitizeForBanner(core.ComputeSupplySignal))
				continue
			}
			reasonClause := ""
			if strings.TrimSpace(core.BusyIdleReason) != "" {
				reasonClause = " busy_idle_reason=" + sanitizeForBanner(core.BusyIdleReason)
			}
			fmt.Fprintf(&b, "- core_class=%s cpus=%v busy=%.3fms idle=%.3fms busy_idle_status=%s%s runnable_wait=%.3fms high_prio_running=%.3fms system_or_kernel_running=%.3fms max_freq=%dkHz source=%s signal=%s\n",
				sanitizeForBanner(core.Class), core.CPUs, core.BusyMs, core.IdleMs, sanitizeForBanner(status), reasonClause, core.RunnableWaitMs, core.HighPriorityRunMs, core.SystemOrKernelRunningMs, core.MaxFrequency, sanitizeForBanner(core.TopologySource), sanitizeForBanner(core.ComputeSupplySignal))
		}
		for _, td := range result.WindowStats.TopRunning {
			fmt.Fprintf(&b, "- top_running %s %.3fms %s%s lines=%d-%d; %s\n", traceThreadLabel(td.Thread), td.DurationMs, tracePriorityDetail(td), traceThreadDurationLocation(td), td.LineStart, td.LineEnd, types.TraceSchedulerStateAccountingSummary(td.Accounting))
		}
		for _, td := range result.WindowStats.RunnableTop {
			fmt.Fprintf(&b, "- top_runnable %s %.3fms %s%s lines=%d-%d; %s\n", traceThreadLabel(td.Thread), td.DurationMs, tracePriorityDetail(td), traceThreadDurationLocation(td), td.LineStart, td.LineEnd, types.TraceSchedulerStateAccountingSummary(td.Accounting))
		}
		for _, td := range result.WindowStats.SleepTop {
			fmt.Fprintf(&b, "- top_sleep %s %.3fms %s%s lines=%d-%d; %s\n", traceThreadLabel(td.Thread), td.DurationMs, tracePriorityDetail(td), traceThreadDurationLocation(td), td.LineStart, td.LineEnd, types.TraceSchedulerStateAccountingSummary(td.Accounting))
		}
		for _, td := range result.WindowStats.DStateTop {
			fmt.Fprintf(&b, "- top_d_state %s %.3fms %s%s lines=%d-%d; %s\n", traceThreadLabel(td.Thread), td.DurationMs, tracePriorityDetail(td), traceThreadDurationLocation(td), td.LineStart, td.LineEnd, types.TraceSchedulerStateAccountingSummary(td.Accounting))
		}
		for _, td := range result.WindowStats.IOWaitTop {
			fmt.Fprintf(&b, "- top_io_wait %s %.3fms %s%s lines=%d-%d; %s\n", traceThreadLabel(td.Thread), td.DurationMs, tracePriorityDetail(td), traceThreadDurationLocation(td), td.LineStart, td.LineEnd, types.TraceSchedulerStateAccountingSummary(td.Accounting))
		}
		// 修复轮二 件A (2026-07-13): per-lane cap-overflow disclosure — the top
		// lists are a display cap, and the evicted remainder must be visible
		// on the same face (the family seats already carry the full account).
		if result.WindowStats.DStateTopOverflowGroups > 0 {
			fmt.Fprintf(&b, "- top_d_state_overflow groups=%d total=%.3fms (beyond the display cap; D/IO family seats carry the full per-thread account)\n", result.WindowStats.DStateTopOverflowGroups, result.WindowStats.DStateTopOverflowMs)
		}
		if result.WindowStats.IOWaitTopOverflowGroups > 0 {
			fmt.Fprintf(&b, "- top_io_wait_overflow groups=%d total=%.3fms (beyond the display cap; D/IO family seats carry the full per-thread account)\n", result.WindowStats.IOWaitTopOverflowGroups, result.WindowStats.IOWaitTopOverflowMs)
		}
		for _, br := range result.WindowStats.BlockedReasons {
			iowait := "unknown"
			if br.IOWaitKnown {
				iowait = strconv.Itoa(br.IOWait)
			}
			fmt.Fprintf(&b, "- blocked_reason %s iowait=%s count=%d line=%d caller=%s\n", traceThreadLabel(br.Thread), iowait, br.Count, br.Line, br.Reason)
		}
		// 件1 census 根修 (2026-07-13): the pid-keyed FULL census face (the
		// rows above are a top-8 display view with per-offset buckets).
		for _, c := range result.WindowStats.BlockedReasonCensus {
			fmt.Fprintf(&b, "- blocked_reason_census %s total=%d callers=%s\n", traceThreadLabel(c.Thread), c.Count, traceQueryBlockedReasonCensusValue(c))
		}
		if result.WindowStats.BlockedReasonCensusOverflow > 0 {
			fmt.Fprintf(&b, "- blocked_reason_census_overflow pids=%d (beyond the census pid cap)\n", result.WindowStats.BlockedReasonCensusOverflow)
		}
		for _, io := range result.WindowStats.IOLatencies {
			wake := ""
			if io.CompletionWokeIssuer {
				wake = fmt.Sprintf(" completion_woke_issuer=true wakeup_ts=%.6f wakeup_line=%d issuer_blocked_state=%s issuer_blocked_start=%.6f issuer_blocked_end=%.6f issuer_blocked=%.3fms issuer_blocked_clock_scope=target_blocking_elapsed_wall_clock causal_wait_caliber=%s non_additive_with_request_residence=true", io.WakeupTs, io.WakeupLine, sanitizeForBanner(io.IssuerBlockedState), io.IssuerBlockedStartTs, io.IssuerBlockedEndTs, io.IssuerBlockedMs, sanitizeForBanner(io.CausalWaitCaliber))
			}
			// Keep the two physical rulers explicit on the first face consumed by
			// explorer.  The typed observation ledger carries the same scopes for
			// finalizer; omitting them here previously let explorer mint the
			// opposite unit for request residence, which then contradicted the
			// finalizer's precise authority.  A single request's issue→complete
			// interval is elapsed wall clock even though it is not target blocking;
			// only the cross-request request·ms sum below is non-wall-clock.
			fmt.Fprintf(&b, "- io_latency family=%s dev=%s op=%s %s request_residence=%.3fms request_clock_scope=single_request_elapsed_wall_clock_not_target_blocking wait_caliber=%s issue=%s complete=%s%s%s source=%s lines=%d-%d\n",
				sanitizeForBanner(io.EndpointFamily), io.Dev, io.Op, io.SectorRangeDisplay(), io.DurationMs, sanitizeForBanner(firstNonEmpty(io.WaitCaliber, tracequery.BlockIOWaitCaliberIssueToComplete)), traceThreadLabel(io.IssueThread), traceThreadLabel(io.CompleteThread), traceQueryIORequestTimeDetail(io.IssueTs, io.CompleteTs), wake, traceQuerySourceBasename(io.SourcePath), io.IssueLine, io.CompleteLine)
		}
		if result.WindowStats.IOLatencyOverflowCount > 0 {
			fmt.Fprintf(&b, "- io_latency_overflow pairs=%d request_ms_sum=%.3frequest·ms (non-wall-clock; requests may overlap; beyond the display cap; target/chain ranking and blocking recover strict completion-to-issuer wake requests from the full census; generic evidence and other requests remain bounded context)\n",
				result.WindowStats.IOLatencyOverflowCount, result.WindowStats.IOLatencyOverflowRequestMs)
		}
		if selected, beyond := len(result.WindowStats.IOLatencies), result.WindowStats.IOLatencyOverflowCount; selected > 0 || beyond > 0 {
			total := selected + beyond
			coverage := types.TraceIODetailCoverage{AcceptedPairs: &total, SelectedDetails: &selected, BeyondDetailCap: &beyond}
			fmt.Fprintf(&b, "- io_request_detail_scope: %s\n", coverage.PromptMeaning())
		}
		for _, limit := range result.WindowStats.CPUFrequencyLimits {
			fmt.Fprintf(&b, "- cpu_frequency_limit cpu=%d min=%dkHz max=%dkHz count=%d line=%d ts=%.6f %s\n",
				limit.CPU, limit.MinFrequency, limit.MaxFrequency, limit.Count, limit.Line, limit.Ts, traceQueryFrequencyPolicyCountCaliber(limit.MaxFrequency))
		}
		for _, pressure := range result.WindowStats.CPUPressure {
			// CMP-9: the per-CPU runnable-wait sum is cross-thread cpu·ms; the
			// density (value/wall window) is the cross-window-comparable form.
			density := ""
			if pressure.RunnableWaitDensity > 0 {
				density = fmt.Sprintf(" runnable_density=%.2f", pressure.RunnableWaitDensity)
			}
			fmt.Fprintf(&b, "- cpu_pressure cpu=%d runnable_wait=%.3fms%s running=%.3fms high_prio_running=%.3fms high_prio_overlap=%.3fms system_or_kernel_running=%.3fms system_or_kernel_overlap=%.3fms system_or_kernel_competitors=%d runnable_events=%d%s\n",
				pressure.CPU, pressure.RunnableWaitMs, density, pressure.RunningMs, pressure.HighPriorityRunningMs, pressure.HighPriorityRunningOverlapMs,
				pressure.SystemOrKernelRunningMs, pressure.SystemOrKernelRunningOverlapMs, pressure.SystemOrKernelCompetitorCount,
				pressure.RunnableEvents, traceOverlapCompetitorsDetail(pressure.OverlapCompetitors))
		}
		if len(result.WindowStats.ThreadCPULoad) > 0 {
			writeTraceThreadCPULoadCaliber(&b)
		}
		for _, load := range result.WindowStats.ThreadCPULoad {
			writeTraceThreadCPULoad(&b, load)
		}
		for _, constraint := range result.WindowStats.CPUConstraints {
			writeTraceCPUConstraint(&b, constraint)
		}
		for _, ctx := range result.WindowStats.RunnableContext {
			writeTraceRunnableContext(&b, ctx)
		}
		for _, proc := range result.WindowStats.ProcessCPULoad {
			writeTraceProcessCPULoad(&b, proc)
		}
		for _, churn := range result.WindowStats.StateChurn {
			fmt.Fprintf(&b, "- state_churn %s dominant_state=%s impact=%.3fms total=%.3fms fragments=%d switches=%d max_segment=%.3fms p95_segment=%.3fms running=%.3fms runnable=%.3fms sleep=%.3fms d_state=%.3fms io_wait=%.3fms confidence=%.2f lines=%d-%d — %s\n",
				traceThreadLabel(churn.Thread), sanitizeForBanner(churn.DominantState), churn.DominantImpactMs, churn.TotalMs, churn.FragmentCount, churn.StateSwitches, churn.MaxSegmentMs, churn.P95SegmentMs, churn.RunningMs, churn.RunnableMs, churn.SleepMs, churn.DStateMs, churn.IOWaitMs, churn.Confidence, churn.LineStart, churn.LineEnd, sanitizeForBanner(churn.Summary)+"; "+types.TraceSchedulerStateAccountsSummary(churn.StateAccounting))
		}
		for _, span := range result.WindowStats.TraceSpans {
			fmt.Fprintf(&b, "- trace_span %s %q category=%s subcategory=%s semantic_class=%s kind=%s duration=%.3fms source=%s lines=%d-%d\n",
				traceQueryFrameLaneIdentity(span.Thread, span.CPU, span.CPUKnown, span.CPUStatus), span.Name, sanitizeForBanner(span.Category), sanitizeForBanner(span.Subcategory), sanitizeForBanner(span.SemanticClass), firstNonEmptyTraceString(span.Kind, "sync"), span.DurationMs, traceQuerySourceBasename(span.SourcePath), span.StartLine, span.EndLine)
		}
		for _, span := range result.WindowStats.TraceTrackSpans {
			actual := ""
			if span.ActualDurationMs > 0 {
				actual = fmt.Sprintf(" actual_duration=%.3fms actual_window=%.6f..%.6f", span.ActualDurationMs, span.ActualStartTs, span.ActualEndTs)
			}
			fmt.Fprintf(&b, "- trace_track_span owner_pid=%d track=%q name=%q cookie=%s duration=%.3fms%s source=%s lines=%d-%d begin_emitter=%s end_emitter=%s\n",
				span.OwnerPID, span.TrackName, span.Name, sanitizeForBanner(span.Cookie), span.DurationMs, actual,
				traceQuerySourceBasename(span.SourcePath), span.StartLine, span.EndLine,
				traceThreadLabel(span.BeginEmitter), traceThreadLabel(span.EndEmitter))
		}
		for _, instant := range result.WindowStats.TraceInstants {
			fmt.Fprintf(&b, "- trace_instant action=%s owner_pid=%d track=%q name=%q ts=%.6f source=%s line=%d emitter=%s payload=%q\n",
				sanitizeForBanner(instant.Action), instant.OwnerPID, instant.TrackName, instant.Name, instant.Ts,
				traceQuerySourceBasename(instant.SourcePath), instant.Line, traceThreadLabel(instant.Emitter), instant.Payload)
		}
		for _, category := range result.WindowStats.TraceMarkCategories {
			fmt.Fprintf(&b, "- trace_mark_category category=%s subcategory=%s count=%d total=%.3fms max=%.3fms top_span=%s top_thread=%s lines=%d-%d — %s\n",
				sanitizeForBanner(category.Category), sanitizeForBanner(category.Subcategory), category.Count, category.TotalMs, category.MaxDurationMs, sanitizeForBanner(category.TopSpan), traceThreadLabel(category.TopThread), category.LineStart, category.LineEnd, sanitizeForBanner(category.Summary))
		}
		for _, work := range result.WindowStats.AsyncFileWork {
			fmt.Fprintf(&b, "- async_file_work %s category=%s span=%s duration=%.3fms lines=%d-%d — %s\n",
				traceThreadLabel(work.Thread), sanitizeForBanner(work.Category), sanitizeForBanner(work.Name), work.DurationMs, work.LineStart, work.LineEnd, sanitizeForBanner(work.Summary))
		}
		for _, counter := range result.WindowStats.TraceCounters {
			metadata := ""
			if counter.TrailingTag != "" {
				metadata = fmt.Sprintf(" hitrace_metadata=%s output_level=%s tag_bits=%s",
					sanitizeForBanner(counter.TrailingTag), sanitizeForBanner(counter.OutputLevel), sanitizeForBanner(counter.TagBits))
			}
			fmt.Fprintf(&b, "- trace_counter %s %q value=%q%s count=%d line=%d\n",
				traceThreadLabel(counter.Thread), counter.Name, sanitizeForBanner(counter.Value), metadata, counter.Count, counter.Line)
		}
		for _, delta := range result.WindowStats.CounterDeltas {
			source := filepath.Base(strings.TrimSpace(delta.SourcePath))
			if source == "." || source == "" {
				source = "unknown"
			}
			metadata := ""
			if delta.TrailingTag != "" {
				metadata = fmt.Sprintf(" hitrace_metadata=%s output_level=%s tag_bits=%s",
					sanitizeForBanner(delta.TrailingTag), sanitizeForBanner(delta.OutputLevel), sanitizeForBanner(delta.TagBits))
			}
			fmt.Fprintf(&b, "- counter_delta owner_scope=%s owner_pid=%d name=%q%s metadata_status=%s source=%s baseline=%s unit=%s first=%g last=%g min=%g max=%g delta=%+g samples=%d lines=%d-%d local_lines=%d-%d emitter=%s\n",
				sanitizeForBanner(delta.OwnerScope), delta.OwnerPID, delta.Name, metadata, sanitizeForBanner(delta.MetadataStatus), sanitizeForBanner(source),
				sanitizeForBanner(delta.Baseline), sanitizeForBanner(delta.UnitStatus), delta.First, delta.Last, delta.Min, delta.Max, delta.Delta,
				delta.Samples, delta.FirstLine, delta.LastLine, delta.FirstLocalLine, delta.LastLocalLine, traceThreadLabel(delta.Thread))
		}
		if quality := result.WindowStats.CounterQuality; quality != nil {
			fmt.Fprintf(&b, "- counter_quality rows=%d valid_identity=%d numeric=%d invalid=%d non_numeric=%d derived_invalid_series=%d series=%d series_status=%s published=%d suppressed=%d truncated=%d series_budget=%d budget_exceeded=%t overflow_rows=%d baseline_policy=%s unit_policy=%s\n",
				quality.Rows, quality.ValidIdentityRows, quality.NumericRows, quality.InvalidRows, quality.NonNumericRows, quality.DerivedInvalidSeries,
				quality.TotalSeries, sanitizeForBanner(quality.TotalSeriesStatus), quality.PublishedSeries, quality.SuppressedSeries, quality.TruncatedSeries,
				quality.SeriesBudget, quality.SeriesBudgetExceeded, quality.OverflowRows,
				sanitizeForBanner(quality.BaselinePolicy), sanitizeForBanner(quality.UnitPolicy))
			for _, issue := range quality.Issues {
				var samples []string
				for _, sample := range issue.Samples {
					source := filepath.Base(strings.TrimSpace(sample.SourcePath))
					if source == "." || source == "" {
						source = "unknown"
					}
					samples = append(samples, fmt.Sprintf("%s:%d(owner=%q,name=%q,value=%q,hitrace_metadata=%s,output_level=%s,tag_bits=%s)",
						sanitizeForBanner(source), sample.LocalLine, sanitizeForBanner(sample.OwnerRaw), sample.Name, sample.Value,
						sanitizeForBanner(sample.TrailingTag), sanitizeForBanner(sample.OutputLevel), sanitizeForBanner(sample.TagBits)))
				}
				fmt.Fprintf(&b, "  counter_issue reason=%s count=%d samples=%s\n",
					sanitizeForBanner(issue.Reason), issue.Count, strings.Join(samples, ","))
			}
		}
		for _, burst := range result.WindowStats.IRQBursts {
			fmt.Fprintf(&b, "- irq_burst cpu=%d irq=%d name=%s count=%d span=%.3fms duration_basis=inventory_not_active lines=%d-%d\n",
				burst.CPU, burst.IRQ, burst.Name, burst.Count, burst.SpanMs, burst.LineStart, burst.LineEnd)
		}
		for _, mem := range result.WindowStats.MemoryKinds {
			fmt.Fprintf(&b, "- memory_kind kind=%s count=%d line=%d\n", mem.Kind, mem.Count, mem.Line)
		}
		for _, resource := range result.WindowStats.BIOResources {
			writeTraceRuntimeResource(&b, "bio", resource)
		}
		for _, resource := range result.WindowStats.FilesystemResources {
			writeTraceRuntimeResource(&b, "filesystem", resource)
		}
		for _, resource := range result.WindowStats.PageFaultResources {
			writeTraceRuntimeResource(&b, "page_fault", resource)
		}
		if result.WindowStats.PerfSamples != nil {
			writeTracePerfContext(&b, *result.WindowStats.PerfSamples)
		}
		writeTraceTopIOInodes(&b, result.WindowStats.TopIOInodes)
		for _, file := range result.WindowStats.FileIOByInode {
			writeTraceFileIO(&b, file)
		}
		for _, cache := range result.WindowStats.PageCacheByInode {
			writeTracePageCache(&b, cache)
		}
		for _, storage := range result.WindowStats.StorageLatencyByLayer {
			writeTraceStorageLatency(&b, storage)
		}
		b.WriteString(ioRollupOverflow)
		writeTraceIOInFlight(&b, result.WindowStats.IOInFlight)
		writeTraceIOActivity(&b, result.WindowStats.IOActivity)
		writeTraceSchedulerConcurrency(&b, result.WindowStats.SchedulerConcurrency)
		writeTraceBusinessTree(&b, result.WindowStats.BusinessTree, 8)
		if stats := result.WindowStats; stats.StorageLatencyOverflowGroups > 0 {
			fmt.Fprintf(&b, "- storage_latency_groups shown=%d omitted=%d omitted_complete_pairs=%d; each shown distribution covers only its own group, not all groups\n",
				len(stats.StorageLatencyByLayer), stats.StorageLatencyOverflowGroups, stats.StorageLatencyOverflowPairedCount)
		}
		if result.WindowStats.IOPressureSummary != nil {
			writeTraceIOPressure(&b, *result.WindowStats.IOPressureSummary, result.WindowStats.StorageLatencyByLayer)
		}
		for _, episode := range result.WindowStats.IOBurstEpisodes {
			fmt.Fprintf(&b, "- io_burst_episode %s chain_relevance=%s root_cause_eligibility=%s signal=%s duration=%.3fms d_state=%.3fms io_wait=%.3fms%s overlap=%.3fms nearest_chain=%s lines=%d-%d confidence=%.2f — %s\n",
				traceThreadLabel(episode.Thread), sanitizeForBanner(episode.ChainRelevance), sanitizeForBanner(episode.RootCauseEligibility), sanitizeForBanner(episode.DominantSignal), episode.DurationMs, episode.DStateMs, episode.IOWaitMs,
				traceIOBurstResourceSummarySuffix(episode), episode.OverlapMs, traceThreadLabel(episode.NearestChainThread), episode.LineStart, episode.LineEnd, episode.Confidence, sanitizeForBanner(episode.Summary))
		}
		for _, inode := range result.WindowStats.BlockIOByInode {
			fmt.Fprintf(&b, "- block_io_by_inode inode=%s dev=%s name=%s thread=%s block_dev=%s op=%s relation_status=%s file_bytes=%d page_cache_churn=%d block_max=%.3fms storage_max=%.3fms nearest_block_thread=%s line=%d-%d confidence=%.2f — %s\n",
				sanitizeForBanner(inode.Inode), sanitizeForBanner(inode.Dev), sanitizeForBanner(inode.EntryName), traceThreadLabel(inode.Thread), sanitizeForBanner(inode.BlockDev), sanitizeForBanner(inode.Operation), sanitizeForBanner(inode.RelationStatus), inode.FileIOBytes, inode.PageCacheChurn, inode.BlockMaxLatencyMs, inode.StorageMaxLatencyMs, traceThreadLabel(inode.NearestBlockThread), inode.LineStart, inode.LineEnd, inode.Confidence, sanitizeForBanner(inode.Summary))
		}
		for _, irq := range result.WindowStats.IRQActivity {
			fmt.Fprintf(&b, "- irq_activity kind=%s cpu=%d core_class=%s vector=%d name=%s count=%d paired=%d active=%.3fms max=%.3fms source=%s lines=%d-%d — %s\n",
				sanitizeForBanner(irq.Kind), irq.CPU, sanitizeForBanner(irq.CoreClass), irq.Vector, sanitizeForBanner(irq.Name), irq.Count, irq.PairedCount, irq.ActiveMs, irq.MaxActiveMs, traceQuerySourceBasename(irq.SourcePath), irq.LineStart, irq.LineEnd, sanitizeForBanner(irq.Summary))
		}
		for _, soft := range result.WindowStats.SoftIRQActivity {
			fmt.Fprintf(&b, "- softirq_activity kind=%s cpu=%d core_class=%s vector=%d name=%s count=%d paired=%d active=%.3fms max=%.3fms source=%s lines=%d-%d — %s\n",
				sanitizeForBanner(soft.Kind), soft.CPU, sanitizeForBanner(soft.CoreClass), soft.Vector, sanitizeForBanner(soft.Name), soft.Count, soft.PairedCount, soft.ActiveMs, soft.MaxActiveMs, traceQuerySourceBasename(soft.SourcePath), soft.LineStart, soft.LineEnd, sanitizeForBanner(soft.Summary))
		}
		for _, ipi := range result.WindowStats.IPIActivity {
			fmt.Fprintf(&b, "- ipi_activity kind=%s cpu=%d core_class=%s name=%s count=%d paired=%d active=%.3fms max=%.3fms target_mask=%s target_cpus=%s source=%s lines=%d-%d — %s\n",
				sanitizeForBanner(ipi.Kind), ipi.CPU, sanitizeForBanner(ipi.CoreClass), sanitizeForBanner(ipi.Name), ipi.Count, ipi.PairedCount, ipi.ActiveMs, ipi.MaxActiveMs, sanitizeForBanner(ipi.TargetMask), traceIntList(ipi.TargetCPUs), traceQuerySourceBasename(ipi.SourcePath), ipi.LineStart, ipi.LineEnd, sanitizeForBanner(ipi.Summary))
		}
		for _, work := range result.WindowStats.WorkqueueActivity {
			fmt.Fprintf(&b, "- workqueue_activity %s work=%s function=%s count=%d paired=%d unpaired_start=%d unpaired_done=%d ambiguous_cohorts=%d pairing_suppressed=%d duration=%.3fms max=%.3fms source=%s lines=%d-%d — %s\n",
				traceThreadLabel(work.Thread), sanitizeForBanner(work.Work), sanitizeForBanner(work.Function), work.Count, work.PairedCount,
				work.UnpairedStartCount, work.UnpairedDoneCount, work.AmbiguousCohortCount, work.PairingSuppressedCount,
				work.DurationMs, work.MaxLatencyMs, traceQuerySourceBasename(work.SourcePath), work.LineStart, work.LineEnd, sanitizeForBanner(work.Summary))
		}
		for _, fence := range result.WindowStats.DMAFenceActivity {
			fmt.Fprintf(&b, "- dma_fence_activity %s driver=%s timeline=%s context=%s seqno=%s count=%d paired=%d unpaired_start=%d unpaired_done=%d ambiguous_cohorts=%d pairing_suppressed=%d wait=%.3fms max=%.3fms source=%s lines=%d-%d — %s\n",
				traceThreadLabel(fence.Thread), sanitizeForBanner(fence.Driver), sanitizeForBanner(fence.Timeline), sanitizeForBanner(fence.Context), sanitizeForBanner(fence.Seqno), fence.Count, fence.PairedCount,
				fence.UnpairedStartCount, fence.UnpairedDoneCount, fence.AmbiguousCohortCount, fence.PairingSuppressedCount,
				fence.WaitMs, fence.MaxWaitMs, traceQuerySourceBasename(fence.SourcePath), fence.LineStart, fence.LineEnd, sanitizeForBanner(fence.Summary))
		}
		for _, accounting := range result.WindowStats.SchedStatAccounting {
			fmt.Fprintf(&b, "- sched_stat_accounting %s kind=%s count=%d delay=%.3fms max_delay=%.3fms runtime=%.3fms max_runtime=%.3fms lines=%d-%d — %s\n",
				traceThreadLabel(accounting.Thread), sanitizeForBanner(accounting.Kind), accounting.Count, accounting.TotalDelayMs, accounting.MaxDelayMs, accounting.TotalRuntimeMs, accounting.MaxRuntimeMs, accounting.LineStart, accounting.LineEnd, sanitizeForBanner(accounting.Summary))
		}
		if result.WindowStats.SupplyPressureSummary != nil {
			supply := result.WindowStats.SupplyPressureSummary
			// CMP-9: always carry the wall window + normalized density next to
			// the cross-thread sum (density = value/window ≈ avg queue depth).
			density := ""
			if supply.WindowMs > 0 {
				density = fmt.Sprintf(" window_ms=%.3f pressure_density=%.2f", supply.WindowMs, supply.PressureDensity)
			}
			fmt.Fprintf(&b, "- supply_pressure signal=%s cpu_pressure=%.3fms%s runnable=%.3fms cpu_attributed_runnable=%.3fms cpu_unattributed_runnable=%.3fms high_prio=%.3fms system_or_kernel_running=%.3fms system_or_kernel_overlap=%.3fms system_or_kernel_competitors=%d sched_stat_wait=%.3fms sched_stat_iowait=%.3fms sched_stat_blocked=%.3fms ipi_events=%d ipi_active=%.3fms low_freq_cpus=%v clock_set_rate=%d thermal=%d ddr=%d l3=%d throughput=%d lines=%d-%d — %s\n",
				sanitizeForBanner(supply.Signal), supply.CPUPressureMs, density, supply.RunnableWaitMs, supply.CPUAttributedRunnableWaitMs, supply.CPUUnattributedRunnableWaitMs, supply.HighPriorityRunningMs,
				supply.SystemOrKernelRunningMs, supply.SystemOrKernelRunningOverlapMs, supply.SystemOrKernelCompetitorCount,
				supply.SchedStatWaitMs, supply.SchedStatIOWaitMs, supply.SchedStatBlockedMs, supply.IPIEventCount, supply.IPIActiveMs, supply.LowFrequencyCPUs, supply.ClockSetRateCount, supply.ThermalEventCount, supply.DDREventCount, supply.L3EventCount, supply.ThroughputEventCount, supply.LineStart, supply.LineEnd, sanitizeForBanner(supply.Summary))
		}
		for _, event := range result.WindowStats.AbilityEvents {
			writeTracePluginSummary(&b, event)
		}
		for _, event := range result.WindowStats.XPowerEvents {
			writeTracePluginSummary(&b, event)
		}
		for _, event := range result.WindowStats.HiSystemEvents {
			writeTracePluginSummary(&b, event)
		}
		for _, subsystem := range result.WindowStats.SubsystemEvents {
			fmt.Fprintf(&b, "- subsystem kind=%s event_type=%s count=%d line=%d example=%s\n",
				subsystem.Kind, subsystem.EventType, subsystem.Count, subsystem.Line, sanitizeForBanner(subsystem.Example))
		}
		for _, drift := range result.WindowStats.ThreadDrifts {
			fmt.Fprintf(&b, "- thread_identity_caveat pid=%d names=%s tgids=%v lines=%d-%d\n",
				drift.PID, strings.Join(drift.Names, ","), drift.TGIDs, drift.LineStart, drift.LineEnd)
		}
		for _, supply := range result.WindowStats.ComputeSupply {
			// SUPPLYAVAIL (2026-07-24): an unavailable source CPU renders the
			// typed withdrawal, never a measured-zero masquerade (mirror of the
			// per-CPU and core_class availability faces). Empty status = legacy
			// row, numeric bytes stand.
			busyIdle := fmt.Sprintf("busy=%.3fms idle=%.3fms", supply.CPUBusyMs, supply.CPUIdleMs)
			switch supply.CPUBusyIdleStatus {
			case tracequery.CPUBusyIdleStatusUnavailable:
				busyIdle = "busy=unavailable idle=unavailable busy_idle_status=unavailable"
				if supply.CPUBusyIdleReason != "" {
					busyIdle += " busy_idle_reason=" + sanitizeForBanner(supply.CPUBusyIdleReason)
				}
			case tracequery.CPUBusyIdleStatusPartial:
				busyIdle += " busy_idle_status=partial"
			}
			fmt.Fprintf(&b, "- compute_supply %s state=%s cpu=%d core_class=%s duration=%.3fms freq=%dkHz weighted_freq=%dkHz observed_max_freq=%dkHz%s %s runnable_wait=%.3fms high_prio_running=%.3fms high_prio_overlap=%.3fms system_or_kernel_running=%.3fms system_or_kernel_overlap=%.3fms system_or_kernel_competitors=%d verdict=%s confidence=%.2f lines=%d-%d — %s\n",
				traceThreadLabel(supply.Thread), supply.State, supply.CPU, sanitizeForBanner(supply.CoreClass), supply.DurationMs, supply.Frequency, supply.WeightedFrequency, supply.ObservedMaxFrequency, traceFrequencySampleDetail(supply.FrequencySample), busyIdle, supply.RunnableWaitMs, supply.HighPriorityRunningMs, supply.HighPriorityRunningOverlapMs,
				supply.SystemOrKernelRunningMs, supply.SystemOrKernelRunningOverlapMs, supply.SystemOrKernelCompetitorCount,
				supply.Verdict, supply.Confidence, supply.LineStart, supply.LineEnd, supply.Summary)
		}
		// CMP-8/CMP-10 advisory sections render on the canonical window_stats
		// view ONLY, and LAST in the stanza: composite views
		// (root_cause_rank / frame_root_cause_bundle / trace_perf_bundle)
		// already sit at the blob-preview width cliff, and fattening them
		// pushed the pinned state-first handoff sections (state_drilldown /
		// trace_mark_category) into the truncated middle. The typed fields
		// still ride Result.WindowStats in the JSON payload for every view;
		// the guidance surfaces (state_first_hint, recommended_sections)
		// steer follow-ups to view=window_stats where these sections render.
		if strings.EqualFold(strings.TrimSpace(result.View), "window_stats") {
			writeTraceCPUOccupancy(&b, result.WindowStats.CPUOccupancy)
			writeTraceComputeSupplyBalance(&b, result.WindowStats.ComputeSupplyBalance)
			writeTraceClusterFrequencyCeilings(&b, result.WindowStats.ClusterFrequencyCeilings)
		}
		if result.WindowStats.IOActivity != nil {
			b.WriteString("- Raw retrieval inventory below may include the right endpoint. Use io_activity for selected IO endpoint counts, not these lookup hits.\n")
		}
		fmt.Fprintf(&b, "- counts block_issue=%d block_remap=%d block_complete=%d binder=%d binder_received=%d binder_aux=%d irq=%d softirq=%d memory=%d storage=%d filesystem=%d power=%d ability=%d xpower=%d hi_sysevent=%d workqueue=%d dma_fence=%d blocked_reason=%d iowait_blocked=%d\n\n",
			result.WindowStats.BlockIssueCount, result.WindowStats.BlockRemapCount, result.WindowStats.BlockCompleteCount, result.WindowStats.BinderCount, result.WindowStats.BinderReceivedCount, result.WindowStats.BinderAuxCount, result.WindowStats.IRQCount, result.WindowStats.SoftIRQCount, result.WindowStats.MemoryEventCount, result.WindowStats.StorageEventCount, result.WindowStats.FilesystemEventCount, result.WindowStats.PowerEventCount, result.WindowStats.AbilityEventCount, result.WindowStats.XPowerEventCount, result.WindowStats.HiSystemEventCount, result.WindowStats.WorkqueueEventCount, result.WindowStats.DMAFenceEventCount, result.WindowStats.BlockedReasonCount, result.WindowStats.IOWaitBlockedCount)
	}
	if result.PerfTimeline != nil {
		b.WriteString("## Perf timeline\n")
		fmt.Fprintf(&b, "- perf_timeline bucket_ms=%.3f buckets=%d window=%.6f..%.6f\n",
			result.PerfTimeline.BucketMs, len(result.PerfTimeline.Buckets), result.PerfTimeline.Window.StartTs, result.PerfTimeline.Window.EndTs)
		if result.PerfTimeline.BucketWidthSource != "" {
			fmt.Fprintf(&b, "  bucket_width_source=%s requested_bucket_ms=%g effective_bucket_ms=%g; requested width is resolved before the 200-bucket bound, not an execution duration\n", result.PerfTimeline.BucketWidthSource, result.PerfTimeline.RequestedBucketMs, result.PerfTimeline.BucketMs)
		}
		for _, bucket := range result.PerfTimeline.Buckets {
			if bucket.EndInclusive {
				fmt.Fprintf(&b, "  perf_bucket_endpoint=%.6f end_inclusive=true; includes the backfilled capture endpoint, not an extra bucket\n", bucket.EndTs)
			}
			cohorts := traceQueryPerfTimelineCohorts(bucket)
			if len(cohorts) == 1 && cohorts[0].WeightStatus == "exact" {
				fmt.Fprintf(&b, "- perf_bucket %.6f..%.6f sample_weight=%d samples=%d top_symbol=%s top_dso=%s event=%s weight_unit=%s cpus=%v threads=%s%s lines=%d-%d example=%s\n",
					bucket.StartTs, bucket.EndTs, cohorts[0].Period, bucket.SampleCount, sanitizeForBanner(cohorts[0].TopSymbol), sanitizeForBanner(cohorts[0].TopDSO), sanitizeForBanner(cohorts[0].Event), sanitizeForBanner(cohorts[0].WeightUnit), bucket.CPUs, traceQueryPerfIdentityLabelsOrLegacy(bucket.ThreadIdentities, bucket.Threads), traceQueryPerfIdentityCountFieldsWithCoverage(bucket.ThreadIdentityCount, len(bucket.ThreadIdentities), bucket.ThreadIdentityCountExact, bucket.ThreadIdentityUnknownSampleCount), bucket.LineStart, bucket.LineEnd, sanitizeForBanner(bucket.Example))
				if cohorts[0].Scope != nil {
					fmt.Fprintf(&b, "  perf_bucket_scope%s\n", traceQueryPerfScopeLabel(cohorts[0].Scope))
				}
				continue
			}
			fmt.Fprintf(&b, "- perf_bucket %.6f..%.6f samples=%d cohort_count=%d weighted_projection=cohort_only cpus=%v threads=%s%s lines=%d-%d example=%s\n",
				bucket.StartTs, bucket.EndTs, bucket.SampleCount, traceQueryPerfTimelineCohortCount(bucket, cohorts), bucket.CPUs, traceQueryPerfIdentityLabelsOrLegacy(bucket.ThreadIdentities, bucket.Threads), traceQueryPerfIdentityCountFieldsWithCoverage(bucket.ThreadIdentityCount, len(bucket.ThreadIdentities), bucket.ThreadIdentityCountExact, bucket.ThreadIdentityUnknownSampleCount), bucket.LineStart, bucket.LineEnd, sanitizeForBanner(bucket.Example))
			for _, cohort := range cohorts {
				fmt.Fprintf(&b, "  perf_bucket_cohort event=%s weight_unit=%s weight_status=%s samples=%d", sanitizeForBanner(cohort.Event), sanitizeForBanner(cohort.WeightUnit), sanitizeForBanner(cohort.WeightStatus), cohort.SampleCount)
				if cohort.WeightStatus == "exact" {
					fmt.Fprintf(&b, " sample_weight=%d top_symbol=%s top_dso=%s", cohort.Period, sanitizeForBanner(cohort.TopSymbol), sanitizeForBanner(cohort.TopDSO))
				}
				b.WriteString(traceQueryPerfScopeLabel(cohort.Scope))
				b.WriteByte('\n')
			}
		}
		writeTracePerfTimelineIdentityDetails(&b, result.PerfTimeline.Buckets)
		writeTracePerfCaveats(&b, "- ", "perf_timeline_caveat", result.PerfTimeline.Caveats)
		b.WriteString("\n")
	}
	if result.FramePipeline != nil {
		b.WriteString("## Frame/render pipeline\n")
		for _, item := range result.FramePipeline.Items {
			fmt.Fprintf(&b, "- frame_phase=%s %s %q %.6f..%.6f duration=%.3fms lines=%d-%d — %s\n",
				item.Phase, traceQueryFrameLaneIdentity(item.Thread, item.CPU, item.CPUKnown, item.CPUStatus), item.Name, item.StartTs, item.EndTs, item.DurationMs, item.StartLine, item.EndLine, item.Summary)
		}
		for _, caveat := range result.FramePipeline.Caveats {
			fmt.Fprintf(&b, "- frame_pipeline_caveat=%s\n", caveat)
		}
		b.WriteString("\n")
	}
	if result.FrameTimeline != nil {
		b.WriteString("## Frame timeline\n")
		for _, item := range result.FrameTimeline.Items {
			roleKind, roleSource, roleConfidence := traceQueryFrameRoleAuthorityFields(item.RoleAuthority)
			fmt.Fprintf(&b, "- frame_item index=%d stage_role=%s role_kind=%s role_source=%s role_confidence=%.2f owning_thread_role_authority=not_provided_by_span_name phase=%s %s frame_id=%s %.6f..%.6f duration=%.3fms lines=%d-%d — %s\n",
				item.Index, item.Role, roleKind, roleSource, roleConfidence, item.Phase, traceQueryFrameLaneIdentity(item.Thread, item.CPU, item.CPUKnown, item.CPUStatus), sanitizeForBanner(item.FrameID), item.StartTs, item.EndTs, item.DurationMs, item.StartLine, item.EndLine, sanitizeForBanner(item.Summary))
		}
		for _, flow := range result.FrameTimeline.Flows {
			fmt.Fprintf(&b, "- frame_flow %d->%d %s/%s -> %s/%s latency=%.3fms relation_kind=%s relation_source=%s causal_conclusion=%s lines=%d-%d — %s\n",
				flow.FromIndex, flow.ToIndex, traceThreadLabel(flow.From), flow.FromPhase, traceThreadLabel(flow.To), flow.ToPhase, flow.LatencyMs,
				sanitizeForBanner(flow.RelationKind), sanitizeForBanner(flow.RelationSource), sanitizeForBanner(flow.CausalityConclusion),
				flow.LineStart, flow.LineEnd, sanitizeForBanner(flow.Summary))
		}
		for _, caveat := range result.FrameTimeline.Caveats {
			fmt.Fprintf(&b, "- frame_timeline_caveat=%s\n", caveat)
		}
		b.WriteString("\n")
	}
	if result.CriticalBlocking != nil {
		b.WriteString("## Critical blocking calls\n")
		for _, item := range result.CriticalBlocking.Items {
			blockingSemantics := ""
			if item.Flags != "" || item.Oneway != nil || item.SyncLike != nil || item.BlockingCandidate != nil {
				blockingSemantics = fmt.Sprintf(" flags=%s oneway=%s sync_like=%s blocking_candidate=%s",
					sanitizeForBanner(item.Flags),
					traceQueryBoolPtrBanner(item.Oneway),
					traceQueryBoolPtrBanner(item.SyncLike),
					traceQueryBoolPtrBanner(item.BlockingCandidate))
			}
			// RCX① (§12.3 ruling 1): the typed drill-debt verdict rides the
			// blocking row text for counterpart-lane rows.
			if item.DrillStatus != "" {
				blockingSemantics += " drill_status=" + sanitizeForBanner(item.DrillStatus)
			}
			// G1 跨车道对账 (§27.2, 2026-07-09): an absorbed row tells the
			// model on the text face too — the same events already count
			// inside the named rank family row; do not re-list them as
			// separate causes. Row publication itself is unchanged (观测照发
			// 不删).
			if item.AbsorbedByRankFamily {
				blockingSemantics += " absorbed_by_rank_family=true absorbed_into=" + sanitizeForBanner(item.AbsorbedIntoFamily)
			}
			fmt.Fprintf(&b, "- blocking type=%s thread=%s peer=%s%s chain_relevance=%s overlap=%.3fms edge_count=%d nearest_chain=%s duration=%.3fms lines=%d-%d confidence=%.2f — %s\n",
				item.Type, traceThreadLabel(item.Thread), traceThreadLabel(item.Peer), blockingSemantics, sanitizeForBanner(item.ChainRelevance), item.OverlapMs, item.EdgeCount, traceThreadLabel(item.NearestChainThread), item.DurationMs, item.LineStart, item.LineEnd, item.Confidence, item.Summary)
			if item.PeerState != nil {
				fmt.Fprintf(&b, "  peer_state thread=%s window=%.6f..%.6f dominant_state=%s total=%.3fms running=%.3fms runnable=%.3fms sleep=%.3fms d_state=%.3fms io_wait=%.3fms fragments=%d max_segment=%.3fms lines=%d-%d — %s\n",
					traceThreadLabel(item.PeerState.Thread), item.PeerState.Window.StartTs, item.PeerState.Window.EndTs, sanitizeForBanner(item.PeerState.DominantState), item.PeerState.TotalMs,
					item.PeerState.RunningMs, item.PeerState.RunnableMs, item.PeerState.SleepMs, item.PeerState.DStateMs, item.PeerState.IOWaitMs,
					item.PeerState.FragmentCount, item.PeerState.MaxSegmentMs, item.PeerState.LineStart, item.PeerState.LineEnd, sanitizeForBanner(item.PeerState.Summary))
			}
		}
		for _, caveat := range result.CriticalBlocking.Caveats {
			fmt.Fprintf(&b, "- critical_blocking_caveat=%s\n", caveat)
		}
		b.WriteString("\n")
	}
	if result.Recipe != nil {
		b.WriteString("## Recipe\n")
		fmt.Fprintf(&b, "- recipe=%s included_views=%s — %s\n", result.Recipe.Name, strings.Join(result.Recipe.IncludedViews, ","), result.Recipe.Summary)
		for _, caveat := range result.Recipe.Caveats {
			fmt.Fprintf(&b, "- recipe_caveat=%s\n", caveat)
		}
		b.WriteString("\n")
	}
	if len(result.Events) > 0 {
		b.WriteString("## Events\n")
		for _, ev := range result.Events {
			raw := strings.TrimSpace(ev.Raw)
			if ev.Type == tracequery.EventPerfSample {
				raw = traceQueryPerfSampleRawForModel(raw)
			}
			ts := fmt.Sprintf("%.6f", ev.Ts)
			detail := traceEventResourceDetail(ev) + traceQueryJankEventDetail(ev.Event)
			if result.View == "event_search" {
				ts = traceQueryDisplaySeconds(ev.Ts)
				if endpointWindow != nil && (ev.Ts < endpointWindow.StartTs || ev.Ts >= endpointWindow.EndTs) && tracequery.HasIOActivityEndpoint(ev.Event) {
					detail += " outside_endpoint_window"
				}
			}
			fmt.Fprintf(&b, "- line=%d ts=%s type=%s thread=%s%s%s%s%s raw=%s\n",
				ev.Line,
				ts,
				ev.Type,
				traceThreadLabel(tracequery.ThreadRef{Comm: ev.Comm, PID: ev.PID, TGID: ev.TGID}),
				traceEventProvenanceDetail(ev),
				traceEventPriorityDetail(ev),
				traceEventSchedulerDetail(ev)+traceEventSchedulerIdentityDetail(ev.Event),
				detail,
				raw,
			)
		}
		writeTraceCPUFrequencyCensus(&b, result.CPUFrequencyCensus)
		// SA-F2 (DISPATCH-IND 批4, 2026-07-14): the matched-rows generator
		// census renders beside the truncated Events face — the tieba
		// witness's event_search display rows never surfaced the generator's
		// period print.
		writeTraceVsyncGeneratorCensus(&b, result.VsyncGeneratorCensus)
		b.WriteString("\n")
	}
	if len(result.EvidencePack) > 0 {
		b.WriteString("## Evidence pack\n")
		for i, fact := range result.EvidencePack {
			if i >= 16 {
				fmt.Fprintf(&b, "... omitted %d fact(s); see payload_ref\n", len(result.EvidencePack)-i)
				break
			}
			requestTime := ""
			if fact.Predicate == "io_latency" {
				requestTime = traceQueryIORequestTimeDetail(fact.StartTs, fact.EndTs)
			}
			fmt.Fprintf(&b, "- %s %s %s lines=%d-%d%s%s confidence=%.2f — %s\n",
				fact.Subject, fact.Predicate, fact.Object, fact.LineStart, fact.LineEnd, traceEvidenceFactProvenanceDetail(fact), requestTime, fact.Confidence, fact.Summary)
		}
	}
	for _, caveat := range result.Caveats {
		if caveat == captureCompletenessCaveat {
			continue
		}
		if tracequery.IsRawPerfCaptureCompletenessCaveat(caveat) {
			continue
		}
		fmt.Fprintf(&b, "caveat=%s\n", caveat)
	}
	return b.String()
}

func traceQueryCaptureCompletenessCaveat(caveats []string) string {
	const prefix = "tracebundle_trace_db_coverage family=capture_completeness table=stat role=capture_completeness "
	for _, caveat := range caveats {
		if strings.HasPrefix(caveat, prefix) {
			return caveat
		}
	}
	return ""
}

func traceQueryArtifactID(sourceLabel string) string {
	if strings.TrimSpace(sourceLabel) == "attached_trace" {
		return "attached_trace"
	}
	return "trace_query"
}

func traceIOBurstResourceSummarySuffix(episode tracequery.IOBurstEpisodeSummary) string {
	// Keep the existing per-field banner sanitization; a long filename must
	// not consume a shared truncation budget and hide the numeric fields.
	episode.TopInode = sanitizeForBanner(episode.TopInode)
	episode.TopDev = sanitizeForBanner(episode.TopDev)
	episode.TopEntryName = sanitizeForBanner(episode.TopEntryName)
	return tracequery.IOBurstResourceSummarySuffix(episode)
}

func traceFrameBundleCoveredViews(result tracequery.Result, p traceQueryParams) []string {
	bundle := result.FrameRootCauseBundle
	if result.View != "frame_root_cause_bundle" || bundle == nil || result.ViewCancellation != nil ||
		p.PID.Int() <= 0 || p.PID.Int() != bundle.Target.PID || !p.TimeStart.Set() || !p.TimeEnd.Set() ||
		bundle.Window.StartTs != p.TimeStart.Seconds() || bundle.Window.EndTs != p.TimeEnd.Seconds() {
		return nil
	}
	sameWindow := func(w tracequery.TimeWindow) bool {
		return w.StartTs == bundle.Window.StartTs && w.EndTs == bundle.Window.EndTs
	}
	var covered []string
	account := bundle.TargetWindowStates
	if stats := result.WindowStats; stats != nil && sameWindow(stats.Window) && account != nil &&
		account.Thread.PID == bundle.Target.PID && sameWindow(account.Window) &&
		account.TotalMs > 0 && math.Abs(account.TotalMs-account.WindowMs) < 1e-6 {
		covered = append(covered, "window_stats")
	}
	if rank := bundle.RootCauseRank; rank != nil && sameWindow(rank.Window) && rank.Target.PID == bundle.Target.PID && len(rank.Items) > 0 {
		covered = append(covered, "root_cause_rank")
	}
	if chain := bundle.WakeupChain; chain != nil && sameWindow(chain.Window) && chain.Target.PID == bundle.Target.PID && len(chain.Edges) > 0 {
		covered = append(covered, "wakeup_chain")
	}
	return covered
}

func writeTraceFrameBundleCoverage(b *strings.Builder, result tracequery.Result, p traceQueryParams) {
	covered := traceFrameBundleCoveredViews(result, p)
	if len(covered) == 0 {
		return
	}
	var missing []string
	for _, view := range []string{"window_stats", "root_cause_rank", "wakeup_chain"} {
		if !slices.Contains(covered, view) {
			missing = append(missing, view)
		}
	}
	fmt.Fprintf(b, "Bundle evidence already available for this exact source, thread and window: %s. Reuse these observations and references, including the structured sections at payload_ref. A returned wakeup chain and its Binder IPC edges cover the executed branch and depth bounds. State-drilldown suggestions below apply only to unresolved evidence.\n", strings.Join(covered, ", "))
	if len(missing) > 0 {
		fmt.Fprintf(b, "Bundle coverage gaps (follow up only if needed for the question): %s.\n", strings.Join(missing, "; "))
	}
	b.WriteString("A different thread, interval, filter, or wider chain scope may supply new evidence. When the requested evidence is sufficient, use emit_investigation_complete with the existing references.\n")
}

func writeTraceFrameRootCauseBundleSummary(b *strings.Builder, bundle *tracequery.FrameRootCauseBundle) {
	if b == nil || bundle == nil {
		return
	}
	b.WriteString("## Frame root cause bundle\n")
	fmt.Fprintf(b, "- target=%s window=%.6f..%.6f root_causes=%d blocking=%d io_bursts=%d block_inode=%d irq=%d softirq=%d workqueue=%d dma_fence=%d trace_categories=%d async_file=%d\n",
		traceThreadLabel(bundle.Target), bundle.Window.StartTs, bundle.Window.EndTs,
		traceQueryBundleRootCauseCount(bundle), traceQueryBundleBlockingCount(bundle), len(bundle.IOBurstEpisodes), len(bundle.BlockIOByInode), len(bundle.IRQActivity), len(bundle.SoftIRQActivity), len(bundle.WorkqueueActivity), len(bundle.DMAFenceActivity), len(bundle.TraceMarkCategories), len(bundle.AsyncFileWork))
	if bundle.TargetResolution != nil {
		resolution := bundle.TargetResolution
		targetRoleKind, targetRoleSource, targetRoleConfidence := traceQueryFrameRoleAuthorityFields(resolution.TargetRoleAuthority)
		fmt.Fprintf(b, "- target_resolution source=%s target_scope=%s process_id=%d membership_authority=%s target=%s target_role=%s target_role_kind=%s target_role_source=%s target_role_confidence=%.2f confidence=%.2f window_source=%s window=%.6f..%.6f candidates=%d\n",
			sanitizeForBanner(resolution.Source), sanitizeForBanner(resolution.TargetScope), resolution.ProcessID,
			sanitizeForBanner(resolution.MembershipAuthority), traceThreadLabel(resolution.Target),
			traceQueryFrameRole(resolution.TargetRoleAuthority), targetRoleKind, targetRoleSource, targetRoleConfidence, resolution.Confidence,
			sanitizeForBanner(resolution.WindowSource), resolution.Window.StartTs, resolution.Window.EndTs, len(resolution.Candidates))
		if resolution.SelectedFrame != nil {
			selected := resolution.SelectedFrame
			roleKind, roleSource, roleConfidence := traceQueryFrameRoleAuthorityFields(selected.RoleAuthority)
			fmt.Fprintf(b, "  selected_frame role=%s role_kind=%s role_source=%s role_confidence=%.2f phase=%s thread=%s target_scope=%s process_id=%d membership_authority=%s frame_id=%s %.6f..%.6f lines=%d-%d name=%s\n",
				sanitizeForBanner(selected.Role), roleKind, roleSource, roleConfidence, sanitizeForBanner(selected.Phase), traceThreadLabel(selected.Thread),
				sanitizeForBanner(selected.TargetScope), selected.ProcessID, sanitizeForBanner(selected.MembershipAuthority),
				sanitizeForBanner(selected.FrameID), selected.Window.StartTs, selected.Window.EndTs,
				selected.StartLine, selected.EndLine, sanitizeForBanner(selected.Name))
		}
	}
	if top, ok := traceQueryPriorityTopRootCauseForPublication(bundle.RootCauseRank); ok {
		fmt.Fprintf(b, "- bundle_top_cause type=%s thread=%s chain_relevance=%s dominant_state=%s impact=%.3fms d_state=%.3fms io_wait=%.3fms score=%.3f source=%s — %s\n",
			top.Type, traceThreadLabel(top.Thread), sanitizeForBanner(top.ChainRelevance), sanitizeForBanner(top.DominantState), top.ImpactMs, top.DStateMs, top.IOWaitMs, top.Score, sanitizeForBanner(top.Source), sanitizeForBanner(top.Summary))
	}
	writeTraceFrameBundleTopBlocking(b, bundle)
	// RCX③ (§12.3-1 ③): the typed causal skeleton sits in the head region,
	// adjacent to top_blocking, so the model-facing spine stays inside the
	// head-24KB anchor zone. Structure only — the model configures the prose.
	writeTraceFrameBundleSkeleton(b, bundle)
	if bundle.WakeupChain != nil {
		// P0-E CHAIN-PATH (ledger §22.1): per-branch true paths; flattened
		// walk only for identity-less legacy results.
		if branches := traceQueryWakeupChainBranches(*bundle.WakeupChain); len(branches) > 0 {
			for _, br := range branches {
				fmt.Fprintf(b, "- bundle_wakeup_chain path=%s\n", sanitizeForBanner(br.Path))
			}
		} else if path := traceQueryWakeupChainPath(*bundle.WakeupChain); path != "" {
			fmt.Fprintf(b, "- bundle_wakeup_chain path=%s\n", sanitizeForBanner(path))
		}
	}
	writeTracePerfContextRole(b, "bundle_perf_samples", bundle.PerfSamples)
	writeTracePerfContextRole(b, "bundle_target_running_perf", bundle.TargetRunningPerf)
	writeTracePerfContextRole(b, "bundle_on_chain_perf", bundle.OnChainPerf)
	writeTracePerfContextRole(b, "bundle_binder_peer_perf", bundle.BinderPeerPerf)
	writeTracePerfContextRole(b, "bundle_same_cpu_competitor_perf", bundle.SameCPUCompetitorPerf)
	for _, episode := range bundle.IOBurstEpisodes {
		fmt.Fprintf(b, "- bundle_io_burst %s chain_relevance=%s signal=%s duration=%.3fms%s overlap=%.3fms nearest_chain=%s — %s\n",
			traceThreadLabel(episode.Thread), sanitizeForBanner(episode.ChainRelevance), sanitizeForBanner(episode.DominantSignal), episode.DurationMs, traceIOBurstResourceSummarySuffix(episode), episode.OverlapMs, traceThreadLabel(episode.NearestChainThread), sanitizeForBanner(episode.Summary))
	}
	if bundle.SupplyPressureSummary != nil {
		fmt.Fprintf(b, "- bundle_supply signal=%s cpu_pressure=%.3fms low_freq_cpus=%v — %s\n",
			sanitizeForBanner(bundle.SupplyPressureSummary.Signal), bundle.SupplyPressureSummary.CPUPressureMs, bundle.SupplyPressureSummary.LowFrequencyCPUs, sanitizeForBanner(bundle.SupplyPressureSummary.Summary))
	}
	// Keep the semantic trace-mark handoff in the bundle head.  Composite
	// summaries can exceed the blob preview and lose the middle Window Stats
	// rows; counts alone are not enough for the model to recover the category
	// or async-file work identity.
	for i, category := range bundle.TraceMarkCategories {
		if i >= 2 {
			break
		}
		fmt.Fprintf(b, "- bundle_trace_mark_category category=%s subcategory=%s count=%d total=%.3fms top_span=%s lines=%d-%d\n",
			sanitizeForBanner(category.Category), sanitizeForBanner(category.Subcategory), category.Count, category.TotalMs, sanitizeForBanner(category.TopSpan), category.LineStart, category.LineEnd)
	}
	for i, work := range bundle.AsyncFileWork {
		if i >= 2 {
			break
		}
		fmt.Fprintf(b, "- bundle_async_file_work thread=%s category=%s span=%s duration=%.3fms lines=%d-%d — %s\n",
			traceThreadLabel(work.Thread), sanitizeForBanner(work.Category), sanitizeForBanner(work.Name), work.DurationMs, work.LineStart, work.LineEnd, sanitizeForBanner(work.Summary))
	}
	for _, caveat := range bundle.Caveats {
		fmt.Fprintf(b, "- bundle_caveat=%s\n", sanitizeForBanner(caveat))
	}
	b.WriteString("\n")
}

// writeTraceFrameBundleTopBlocking (Q4-K 修1 + RCX①, ledger §12.1/§12.3-1):
// the bundle HEAD region names the top blocking candidates with their typed
// contention semantics (kind / owner / holder_site / duration) instead of a
// bare blocking=%d count, so the lock evidence stays inside the head-24KB
// anchor zone even when the full blocking section falls into the blob's
// middle blind spot. Selection prefers on_chain rows whose BlockingKind is
// resolved (stable partition, top-K ≤ 3). When the LARGEST measured blocking
// impact is an undrilled-but-known counterpart, a dedicated disclosure line
// surfaces the drill debt (§12.3 ruling 1 exploration face).
func writeTraceFrameBundleTopBlocking(b *strings.Builder, bundle *tracequery.FrameRootCauseBundle) {
	if b == nil || bundle == nil || bundle.CriticalBlocking == nil || len(bundle.CriticalBlocking.Items) == 0 {
		return
	}
	items := bundle.CriticalBlocking.Items
	preferred := make([]tracequery.CriticalBlockingCandidate, 0, len(items))
	rest := make([]tracequery.CriticalBlockingCandidate, 0, len(items))
	for _, item := range items {
		if item.ChainRelevance == "on_chain" && item.BlockingKind != "" && (item.Peer.PID > 0 || strings.TrimSpace(item.Peer.Comm) != "") {
			preferred = append(preferred, item)
		} else {
			rest = append(rest, item)
		}
	}
	ordered := append(preferred, rest...)
	for i, item := range ordered {
		if i >= 3 {
			break
		}
		parts := []string{
			"type=" + sanitizeForBanner(item.Type),
			"thread=" + traceThreadLabel(item.Thread),
		}
		if item.BlockingKind != "" {
			parts = append(parts, "kind="+sanitizeForBanner(item.BlockingKind))
		}
		if item.Peer.PID > 0 || strings.TrimSpace(item.Peer.Comm) != "" {
			parts = append(parts, "owner="+traceThreadLabel(item.Peer))
		}
		if item.HolderSite != "" {
			parts = append(parts, "holder_site="+sanitizeForBanner(item.HolderSite))
		}
		// BLOCKFROM (§27.4 G13): the waiter-side call site, same shape.
		if item.BlockingFromSite != "" {
			parts = append(parts, "blocking_from_site="+sanitizeForBanner(item.BlockingFromSite))
		}
		// P0-E2a: surface the counterpart-resolution origin so the head can say
		// whether the named holder/peer came straight from the payload or from
		// the waiter's wakeup edge (and preserve the phantom payload tid).
		if src := firstNonEmpty(item.HolderSource, item.PeerSource); src != "" {
			parts = append(parts, "counterpart_source="+sanitizeForBanner(src))
		}
		if item.OwnerTidRaw > 0 {
			parts = append(parts, fmt.Sprintf("owner_tid_raw=%d(payload; not in trace)", item.OwnerTidRaw))
		}
		// LCK-2 (§18.E/§18.E.1): identity unification / process-level identity.
		if item.HolderNsUnification != "" {
			parts = append(parts, "holder_ns_unification="+sanitizeForBanner(item.HolderNsUnification))
		}
		if item.HolderHostProcess != "" {
			parts = append(parts, "holder_host_process="+sanitizeForBanner(item.HolderHostProcess))
		}
		if item.WaitObject != "" {
			parts = append(parts, "wait_object="+sanitizeForBanner(item.WaitObject))
		}
		parts = append(parts, fmt.Sprintf("duration=%.3fms", item.DurationMs))
		parts = append(parts, "chain_relevance="+sanitizeForBanner(item.ChainRelevance))
		if item.DrillStatus != "" {
			parts = append(parts, "drill_status="+sanitizeForBanner(item.DrillStatus))
		}
		fmt.Fprintf(b, "- bundle_top_blocking %s\n", strings.Join(parts, " "))
	}
	// RCX① head disclosure: largest MEASURED blocking impact left undrilled.
	var largest *tracequery.CriticalBlockingCandidate
	for i := range items {
		if items[i].DrillStatus == "" {
			continue
		}
		if largest == nil || items[i].DurationMs > largest.DurationMs {
			largest = &items[i]
		}
	}
	if largest != nil && largest.DrillStatus == tracequery.DrillStatusUndrilledPeerKnown {
		fmt.Fprintf(b, "- bundle_largest_impact_undrilled: %s %.3fms peer=%s — the biggest measured blocking impact names a counterpart this report never examined; drill the peer before concluding\n",
			traceThreadLabel(largest.Thread), largest.DurationMs, traceThreadLabel(largest.Peer))
	}
}

// writeTraceFrameBundleSkeleton (RCX③, ledger §12.1/§12.3-1 item ③): renders the
// typed model-facing causal skeleton in the bundle HEAD region — an ordered,
// layer-tagged spine (target dominant wait → direct explainer → upstream chain
// head → supply background) the model narrates. Each node carries its measured
// ms, causal layer, drill status, and counterpart source. It is a STRUCTURE the
// model configures prose over, never a system-authored verdict
// (feedback_no_system_backfill). Nodes are rendered in causal-layer order and
// MUST NOT be re-sorted by the incommensurable per-layer ms values (§12.3-1 ②).
func writeTraceFrameBundleSkeleton(b *strings.Builder, bundle *tracequery.FrameRootCauseBundle) {
	if b == nil || bundle == nil || bundle.Skeleton == nil || len(bundle.Skeleton.Nodes) == 0 {
		return
	}
	skel := bundle.Skeleton
	// Header is a single compact teaching line; per-node lines carry ONLY the
	// typed fields (no prose notes — the typed struct keeps the Note for the P0-A
	// projection consumer, but the head text stays lean so the card never evicts
	// tail window-stats content from the 24KB preview budget).
	fmt.Fprintf(b, "- bundle_causal_skeleton target=%s nodes=%d — causal spine (layer order = causal role, NOT a ranking); narrate in prose, never re-sort layers by ms\n",
		traceThreadLabel(skel.Target), len(skel.Nodes))
	for _, node := range skel.Nodes {
		parts := []string{
			"layer=" + sanitizeForBanner(string(node.Layer)),
		}
		if node.Thread.PID > 0 || strings.TrimSpace(node.Thread.Comm) != "" {
			parts = append(parts, "thread="+traceThreadLabel(node.Thread))
		}
		if node.State != "" {
			parts = append(parts, "state="+sanitizeForBanner(node.State))
		}
		parts = append(parts, fmt.Sprintf("measured=%.3fms", node.MeasuredMs))
		if node.HolderSite != "" {
			parts = append(parts, "holder_site="+sanitizeForBanner(node.HolderSite))
		}
		// BLOCKFROM (§27.4 G13): the waiter-side call site, same shape.
		if node.BlockingFromSite != "" {
			parts = append(parts, "blocking_from_site="+sanitizeForBanner(node.BlockingFromSite))
		}
		if node.DrillStatus != "" {
			parts = append(parts, "drill_status="+sanitizeForBanner(node.DrillStatus))
		}
		if node.CounterpartSource != "" {
			parts = append(parts, "counterpart_source="+sanitizeForBanner(node.CounterpartSource))
		}
		b.WriteString("  bundle_skeleton_node " + strings.Join(parts, " ") + "\n")
	}
}

func traceQueryPriorityRuleBanner(flavor string) string {
	switch tracequery.TraceFlavor(strings.TrimSpace(flavor)) {
	case tracequery.TraceFlavorHarmonyHitrace:
		return "harmony_larger_numeric_higher_1_40_CFS_41_159_RT_gt159_raw"
	case tracequery.TraceFlavorAndroidAtrace:
		return "android_raw_scheduler_priority_no_harmony_mapping"
	default:
		return "generic_raw_scheduler_priority"
	}
}

func traceQueryBundleRootCauseCount(bundle *tracequery.FrameRootCauseBundle) int {
	if bundle == nil || bundle.RootCauseRank == nil {
		return 0
	}
	count := 0
	for _, item := range bundle.RootCauseRank.Items {
		if traceQueryRootCauseCanBePrincipal(item) {
			count++
		}
	}
	return count
}

func traceQueryPriorityTopRootCauseForPublication(rank *tracequery.RootCauseRankResult) (tracequery.RootCauseRankItem, bool) {
	if rank == nil {
		return tracequery.RootCauseRankItem{}, false
	}
	for _, candidate := range rank.Items {
		item := candidate
		if !traceQueryRootCauseCanBePrincipal(item) {
			continue
		}
		return item, true
	}
	return tracequery.RootCauseRankItem{}, false
}

// traceQueryRootCauseCanBePrincipal is the single model-publication
// eligibility rule for a root-cause seat. Adjacent/background rows may retain
// measured impact and their own board ordinals, but only a positive finite
// typed on-chain row may be counted, selected or emitted with principal root
// authority. No request or answer prose participates.
func traceQueryRootCauseCanBePrincipal(item tracequery.RootCauseRankItem) bool {
	if item.Rank <= 0 || traceQueryRootCauseItemRelevance(item) != "on_chain" ||
		item.Tier == tracequery.RootCauseTierContextOnly || item.Tier == tracequery.RootCauseTierDataGap ||
		item.Tier == tracequery.RootCauseTierCaliberSide {
		return false
	}
	effective := traceQueryRootCauseEffectiveImpact(item)
	return effective > 0 && !math.IsNaN(effective) && !math.IsInf(effective, 0)
}

func traceQueryBundleBlockingCount(bundle *tracequery.FrameRootCauseBundle) int {
	if bundle == nil || bundle.CriticalBlocking == nil {
		return 0
	}
	return len(bundle.CriticalBlocking.Items)
}

func writeTracePerfContextRole(b *strings.Builder, role string, ctx *tracequery.PerfContext) {
	if b == nil || ctx == nil {
		return
	}
	cohorts := traceQueryPerfCohorts(ctx)
	if len(cohorts) == 1 && cohorts[0].WeightStatus == "exact" {
		fmt.Fprintf(b, "- %s sample_count=%d total_sample_weight=%d summary=%s\n", role, ctx.SampleCount, cohorts[0].TotalPeriod, traceQueryPerfContextCompact(ctx))
	} else {
		fmt.Fprintf(b, "- %s sample_count=%d cohort_count=%d weighted_projection=cohort_only summary=%s\n", role, ctx.SampleCount, traceQueryPerfCohortCount(ctx, cohorts), traceQueryPerfContextCompact(ctx))
	}
	writeTracePerfQuality(b, role+"_quality", ctx.Quality)
	writeTracePerfContextCaveats(b, "  ", role+"_context_caveat", ctx)
	writeTracePerfContextIdentityDetails(b, "  ", role+"_thread_identity", ctx)
	if len(cohorts) != 1 || cohorts[0].WeightStatus != "exact" {
		for _, cohort := range cohorts {
			fmt.Fprintf(b, "  %s_cohort event=%s weight_unit=%s weight_status=%s samples=%d", role, sanitizeForBanner(cohort.Event), sanitizeForBanner(cohort.WeightUnit), sanitizeForBanner(cohort.WeightStatus), cohort.SampleCount)
			if cohort.WeightStatus == "exact" {
				fmt.Fprintf(b, " sample_weight=%d", cohort.TotalPeriod)
			}
			b.WriteByte('\n')
		}
		return
	}
	if len(ctx.TopCallchains) > 0 {
		hot := ctx.TopCallchains[0]
		fmt.Fprintf(b, "  %s_top_callchain%s raw_callchain=%s symbol=%s dso=%s weight_unit=%s sample_weight=%d samples=%d lines=%d-%d\n",
			role, traceQueryPerfCallchainCaliber(hot), sanitizeForBanner(hot.Callchain), sanitizeForBanner(hot.Symbol), sanitizeForBanner(hot.DSO), sanitizeForBanner(hot.WeightUnit), hot.Period, hot.SampleCount, hot.LineStart, hot.LineEnd)
	}
	if len(ctx.TopThreads) > 0 {
		thread := ctx.TopThreads[0]
		fmt.Fprintf(b, "  %s_top_thread thread=%s sample_weight=%d samples=%d cpus=%v lines=%d-%d\n",
			role, traceQueryPerfThreadSummaryLabel(thread), thread.Period, thread.SampleCount, thread.CPUs, thread.LineStart, thread.LineEnd)
	}
}

func writeTraceRootCausePerfRoles(b *strings.Builder, rank int, contexts []tracequery.RootCausePerfRoleContext) {
	if b == nil || len(contexts) == 0 {
		return
	}
	for i, role := range contexts {
		if i >= 4 {
			fmt.Fprintf(b, "  rank_perf_contexts_omitted=%d\n", len(contexts)-i)
			break
		}
		if role.PerfContext == nil || role.PerfContext.SampleCount == 0 {
			continue
		}
		cpuField := ""
		if role.CPU >= 0 {
			cpuField = fmt.Sprintf(" cpu=%d", role.CPU)
		}
		cohorts := traceQueryPerfCohorts(role.PerfContext)
		weightField := fmt.Sprintf("cohort_count=%d weighted_projection=cohort_only", traceQueryPerfCohortCount(role.PerfContext, cohorts))
		if len(cohorts) == 1 && cohorts[0].WeightStatus == "exact" {
			weightField = fmt.Sprintf("sample_weight=%d event=%s weight_unit=%s", cohorts[0].TotalPeriod, sanitizeForBanner(cohorts[0].Event), sanitizeForBanner(cohorts[0].WeightUnit))
		}
		fmt.Fprintf(b, "  rank_perf_context rank=%d role=%s thread=%s%s window=%.6f..%.6f samples=%d %s reason=%s quality=%s summary=%s\n",
			rank,
			sanitizeForBanner(role.Role),
			traceThreadLabel(role.Thread),
			cpuField,
			role.Window.StartTs,
			role.Window.EndTs,
			role.PerfContext.SampleCount,
			weightField,
			sanitizeForBanner(role.Reason),
			traceQueryPerfQualityCompact(role.PerfContext.Quality),
			traceQueryPerfContextCompact(role.PerfContext),
		)
		writeTracePerfContextCaveats(b, "    ", "rank_perf_context_caveat role="+sanitizeForBanner(role.Role)+" caveat", role.PerfContext)
		writeTracePerfContextIdentityDetails(b, "    ", "rank_perf_context_thread_identity", role.PerfContext)
		if len(role.PerfContext.TopCallchains) > 0 {
			hot := role.PerfContext.TopCallchains[0]
			fmt.Fprintf(b, "    rank_perf_top_callchain role=%s%s raw_callchain=%s symbol=%s dso=%s weight_unit=%s source=%s symbolization_status=%s sample_weight=%d samples=%d lines=%d-%d\n",
				sanitizeForBanner(role.Role),
				traceQueryPerfCallchainCaliber(hot),
				sanitizeForBanner(hot.Callchain),
				sanitizeForBanner(hot.Symbol),
				sanitizeForBanner(hot.DSO),
				sanitizeForBanner(hot.WeightUnit),
				sanitizeForBanner(hot.Source),
				sanitizeForBanner(hot.SymbolizationStatus),
				hot.Period,
				hot.SampleCount,
				hot.LineStart,
				hot.LineEnd,
			)
		}
	}
}

// writeTraceRootCauseBlockingDetail (Q4-A 修1 + RCX① + Q4-B annotation face):
// one indented detail line under a rank row whenever the typed lock-lane /
// drill-debt / inherited-annotation fields are populated — the LLM-facing rank
// text names the contention kind, the counterpart, the holder site, the drill
// verdict, and the annotation-only inherited value without touching the
// pinned main-row format.
func writeTraceRootCauseBlockingDetail(b *strings.Builder, item tracequery.RootCauseRankItem) {
	if b == nil {
		return
	}
	if item.BlockingKind == "" && item.DrillStatus == "" && item.InheritedTargetBlockedMs <= 0 && !item.PriorityInversionLockDominated {
		return
	}
	parts := []string{fmt.Sprintf("rank_blocking_detail rank=%d", item.Rank)}
	if item.BlockingKind != "" {
		parts = append(parts, "kind="+sanitizeForBanner(item.BlockingKind))
	}
	// BLK-2 P3b: name the row's lock orientation explicitly on the text face —
	// this rank row's SUBJECT is the holder and the peer= token that follows is
	// the blocked WAITER (reading peer= as "the holder" here was the BLK 双向锁
	// misdirection entry point).
	if item.SubjectIsLockHolder {
		parts = append(parts, "subject_role=holder")
	}
	if item.BlockingPeer.PID > 0 || strings.TrimSpace(item.BlockingPeer.Comm) != "" {
		parts = append(parts, "peer="+traceThreadLabel(item.BlockingPeer))
	}
	if item.HolderSite != "" {
		parts = append(parts, "holder_site="+sanitizeForBanner(item.HolderSite))
	}
	// BLOCKFROM (§27.4 G13): the waiter-side call site, same shape.
	if item.BlockingFromSite != "" {
		parts = append(parts, "blocking_from_site="+sanitizeForBanner(item.BlockingFromSite))
	}
	if item.HolderSource != "" {
		parts = append(parts, "holder_source="+sanitizeForBanner(item.HolderSource))
	}
	if item.OwnerTidRaw > 0 {
		parts = append(parts, fmt.Sprintf("owner_tid_raw=%d(payload; not in trace)", item.OwnerTidRaw))
	}
	// LCK-2 (§18.E/§18.E.1): identity unification / process-level identity.
	if item.HolderNsUnification != "" {
		parts = append(parts, "holder_ns_unification="+sanitizeForBanner(item.HolderNsUnification))
	}
	if item.HolderHostProcess != "" {
		parts = append(parts, "holder_host_process="+sanitizeForBanner(item.HolderHostProcess))
	}
	// P0-E 锁车道修2 (§24.9-C F2): the text face names the hand-over and the
	// withdrawn-attribution witnesses next to the holder identity.
	if len(item.HolderHandoff) >= 2 {
		parts = append(parts, "holder_handoff="+sanitizeForBanner(strings.Join(item.HolderHandoff, " --> "))+"(final holder only; not whole-span)")
	}
	if item.HolderSelfContradiction != "" {
		parts = append(parts, "holder_self_contradiction="+sanitizeForBanner(item.HolderSelfContradiction))
	}
	if item.DrillStatus != "" {
		parts = append(parts, "drill_status="+sanitizeForBanner(item.DrillStatus))
	}
	if item.InheritedTargetBlockedMs > 0 {
		parts = append(parts, fmt.Sprintf("inherited_target_blocked=%.3fms(annotation_only)", item.InheritedTargetBlockedMs))
	}
	if item.PriorityInversionLockDominated {
		parts = append(parts, "priority_inversion_lock_dominated=true")
	}
	fmt.Fprintf(b, "  %s\n", strings.Join(parts, " "))
}

func writeTraceIPCEdges(b *strings.Builder, edges []tracequery.IPCEdge) {
	for i, edge := range edges {
		if i >= 12 {
			fmt.Fprintf(b, "... omitted %d IPC edge(s); see payload_ref\n", len(edges)-i)
			break
		}
		iface := ""
		if strings.TrimSpace(edge.Interface) != "" {
			iface = " interface=" + sanitizeForBanner(edge.Interface)
		}
		fmt.Fprintf(b, "- ipc transaction=%d %s -> %s send_line=%d receive_line=%d latency=%.3fms reply=%d flags=%s code=%s call_semantics=%s destination_hint_known=%t reply_known=%t flags_known=%t code_known=%t receiver_source=%s oneway=%t sync_like=%t blocking_candidate=%t confidence=%.2f%s\n",
			edge.TransactionID,
			traceThreadLabel(edge.Sender),
			traceThreadLabel(edge.Receiver),
			edge.SendLine,
			edge.ReceiveLine,
			edge.LatencyMs,
			edge.Reply,
			edge.Flags,
			edge.Code,
			edge.CallSemantics,
			edge.DestinationHintKnown,
			edge.ReplyKnown,
			edge.FlagsKnown,
			edge.CodeKnown,
			edge.ReceiverSource,
			edge.Oneway,
			edge.SyncLike,
			edge.BlockingCandidate,
			edge.Confidence,
			iface,
		)
		for _, caveat := range edge.Caveats {
			fmt.Fprintf(b, "  caveat=%s\n", caveat)
		}
	}
}

func writeTraceBinderEvents(b *strings.Builder, events []tracequery.BinderEventSummary) {
	for i, event := range events {
		if i >= 12 {
			fmt.Fprintf(b, "... omitted %d binder auxiliary event(s); see payload_ref\n", len(events)-i)
			break
		}
		fmt.Fprintf(b, "- binder_event type=%s thread=%s transaction=%d debug_id=%d data=%d offsets=%d extra=%d tag=%s line=%d — %s\n",
			event.Type,
			traceThreadLabel(event.Thread),
			event.TransactionID,
			event.DebugID,
			event.DataSize,
			event.OffsetsSize,
			event.ExtraBuffersSize,
			sanitizeForBanner(event.Tag),
			event.Line,
			sanitizeForBanner(event.Summary),
		)
	}
}

func writeTraceRuntimeResource(b *strings.Builder, label string, item tracequery.RuntimeResourceSummary) {
	fmt.Fprintf(b, "- %s_resource op=%s path=%s dev=%s address=%s thread=%s count=%d total_latency=%.3fms max_latency=%.3fms bytes=%d line=%d example=%s\n",
		label,
		sanitizeForBanner(item.Operation),
		sanitizeForBanner(item.Path),
		sanitizeForBanner(item.Dev),
		sanitizeForBanner(item.Address),
		traceThreadLabel(item.Thread),
		item.Count,
		item.TotalLatencyMs,
		item.MaxLatencyMs,
		item.Bytes,
		item.Line,
		sanitizeForBanner(item.Example),
	)
	if item.Callstack != "" {
		fmt.Fprintf(b, "  callstack=%s\n", sanitizeForBanner(item.Callstack))
	}
}

func writeTracePerfContext(b *strings.Builder, item tracequery.PerfContext) {
	cohorts := traceQueryPerfCohorts(&item)
	if len(cohorts) == 1 && cohorts[0].WeightStatus == "exact" {
		fmt.Fprintf(b, "- perf_samples sample_count=%d total_sample_weight=%d%s\n", item.SampleCount, cohorts[0].TotalPeriod, traceQueryPerfIdentityCountFieldsWithCoverage(item.ThreadIdentityCount, traceQueryPerfContextVisibleIdentityCount(&item), item.ThreadIdentityCountExact, item.ThreadIdentityUnknownSampleCount))
	} else {
		fmt.Fprintf(b, "- perf_samples sample_count=%d cohort_count=%d weighted_projection=cohort_only%s\n", item.SampleCount, traceQueryPerfCohortCount(&item, cohorts), traceQueryPerfIdentityCountFieldsWithCoverage(item.ThreadIdentityCount, traceQueryPerfContextVisibleIdentityCount(&item), item.ThreadIdentityCountExact, item.ThreadIdentityUnknownSampleCount))
	}
	writeTracePerfQuality(b, "perf_quality", item.Quality)
	writeTracePerfContextCaveats(b, "", "perf_context_caveat", &item)
	writeTracePerfContextIdentityDetails(b, "", "perf_context_thread_identity", &item)
	if len(cohorts) == 1 && cohorts[0].Scope != nil {
		fmt.Fprintf(b, "  perf_scope%s\n", traceQueryPerfScopeLabel(cohorts[0].Scope))
	}
	if len(cohorts) != 1 || cohorts[0].WeightStatus != "exact" {
		for _, cohort := range cohorts {
			writeTracePerfCohort(b, cohort)
		}
		return
	}
	for _, hot := range item.TopSymbols {
		fmt.Fprintf(b, "- perf_top_symbol symbol=%s dso=%s event=%s weight_unit=%s source=%s symbolization_status=%s sample_weight=%d samples=%d percent=%.2f cpus=%v threads=%s%s lines=%d-%d example=%s value_basis=recorded_sample_fields not_prefix_node_weight=true\n",
			sanitizeForBanner(hot.Symbol), sanitizeForBanner(hot.DSO), sanitizeForBanner(hot.Event), sanitizeForBanner(hot.WeightUnit), sanitizeForBanner(hot.Source), sanitizeForBanner(hot.SymbolizationStatus), hot.Period, hot.SampleCount, hot.Percent, hot.CPUs, traceQueryPerfIdentityLabelsOrLegacy(hot.ThreadIdentities, hot.Threads), traceQueryPerfIdentityCountFieldsWithCoverage(hot.ThreadIdentityCount, len(hot.ThreadIdentities), hot.ThreadIdentityCountExact, hot.ThreadIdentityUnknownSampleCount), hot.LineStart, hot.LineEnd, sanitizeForBanner(hot.Example))
	}
	for _, hot := range item.TopDSO {
		fmt.Fprintf(b, "- perf_top_dso dso=%s event=%s weight_unit=%s source=%s symbolization_status=%s sample_weight=%d samples=%d percent=%.2f cpus=%v threads=%s%s lines=%d-%d example=%s value_basis=recorded_sample_fields not_prefix_node_weight=true\n",
			sanitizeForBanner(hot.DSO), sanitizeForBanner(hot.Event), sanitizeForBanner(hot.WeightUnit), sanitizeForBanner(hot.Source), sanitizeForBanner(hot.SymbolizationStatus), hot.Period, hot.SampleCount, hot.Percent, hot.CPUs, traceQueryPerfIdentityLabelsOrLegacy(hot.ThreadIdentities, hot.Threads), traceQueryPerfIdentityCountFieldsWithCoverage(hot.ThreadIdentityCount, len(hot.ThreadIdentities), hot.ThreadIdentityCountExact, hot.ThreadIdentityUnknownSampleCount), hot.LineStart, hot.LineEnd, sanitizeForBanner(hot.Example))
	}
	for _, hot := range item.TopCallchains {
		fmt.Fprintf(b, "- perf_top_callchain%s raw_callchain=%s symbol=%s dso=%s event=%s weight_unit=%s source=%s symbolization_status=%s sample_weight=%d samples=%d percent=%.2f cpus=%v threads=%s%s lines=%d-%d example=%s\n",
			traceQueryPerfCallchainCaliber(hot), sanitizeForBanner(hot.Callchain), sanitizeForBanner(hot.Symbol), sanitizeForBanner(hot.DSO), sanitizeForBanner(hot.Event), sanitizeForBanner(hot.WeightUnit), sanitizeForBanner(hot.Source), sanitizeForBanner(hot.SymbolizationStatus), hot.Period, hot.SampleCount, hot.Percent, hot.CPUs, traceQueryPerfIdentityLabelsOrLegacy(hot.ThreadIdentities, hot.Threads), traceQueryPerfIdentityCountFieldsWithCoverage(hot.ThreadIdentityCount, len(hot.ThreadIdentities), hot.ThreadIdentityCountExact, hot.ThreadIdentityUnknownSampleCount), hot.LineStart, hot.LineEnd, sanitizeForBanner(hot.Example))
	}
	for _, thread := range item.TopThreads {
		fmt.Fprintf(b, "- perf_top_thread thread=%s sample_weight=%d samples=%d percent=%.2f cpus=%v lines=%d-%d example=%s\n",
			traceQueryPerfThreadSummaryLabel(thread), thread.Period, thread.SampleCount, thread.Percent, thread.CPUs, thread.LineStart, thread.LineEnd, sanitizeForBanner(thread.Example))
	}
	for _, hot := range item.TopEvents {
		fmt.Fprintf(b, "- perf_top_event event=%s weight_unit=%s sample_weight=%d samples=%d percent=%.2f cpus=%v threads=%s%s lines=%d-%d example=%s\n",
			sanitizeForBanner(hot.Event), sanitizeForBanner(hot.WeightUnit), hot.Period, hot.SampleCount, hot.Percent, hot.CPUs, traceQueryPerfIdentityLabelsOrLegacy(hot.ThreadIdentities, hot.Threads), traceQueryPerfIdentityCountFieldsWithCoverage(hot.ThreadIdentityCount, len(hot.ThreadIdentities), hot.ThreadIdentityCountExact, hot.ThreadIdentityUnknownSampleCount), hot.LineStart, hot.LineEnd, sanitizeForBanner(hot.Example))
	}
}

func writeTracePerfCohort(b *strings.Builder, cohort tracequery.PerfCohort) {
	if b == nil {
		return
	}
	fmt.Fprintf(b, "- perf_cohort event=%s weight_unit=%s weight_status=%s samples=%d", sanitizeForBanner(cohort.Event), sanitizeForBanner(cohort.WeightUnit), sanitizeForBanner(cohort.WeightStatus), cohort.SampleCount)
	if cohort.WeightStatus == "exact" {
		fmt.Fprintf(b, " total_sample_weight=%d", cohort.TotalPeriod)
	}
	b.WriteString(traceQueryPerfScopeLabel(cohort.Scope))
	b.WriteByte('\n')
	writeTracePerfCohortQuality(b, cohort)
	if cohort.WeightStatus != "exact" {
		return
	}
	for _, hot := range cohort.TopSymbols {
		fmt.Fprintf(b, "  perf_cohort_top_symbol event=%s weight_unit=%s symbol=%s dso=%s sample_weight=%d samples=%d percent=%.2f lines=%d-%d value_basis=recorded_sample_fields not_prefix_node_weight=true\n", sanitizeForBanner(cohort.Event), sanitizeForBanner(cohort.WeightUnit), sanitizeForBanner(hot.Symbol), sanitizeForBanner(hot.DSO), hot.Period, hot.SampleCount, hot.Percent, hot.LineStart, hot.LineEnd)
	}
	for _, hot := range cohort.TopDSO {
		fmt.Fprintf(b, "  perf_cohort_top_dso event=%s weight_unit=%s dso=%s sample_weight=%d samples=%d percent=%.2f lines=%d-%d value_basis=recorded_sample_fields not_prefix_node_weight=true\n", sanitizeForBanner(cohort.Event), sanitizeForBanner(cohort.WeightUnit), sanitizeForBanner(hot.DSO), hot.Period, hot.SampleCount, hot.Percent, hot.LineStart, hot.LineEnd)
	}
	for _, hot := range cohort.TopCallchains {
		fmt.Fprintf(b, "  perf_cohort_top_callchain event=%s weight_unit=%s%s raw_callchain=%s symbol=%s dso=%s sample_weight=%d samples=%d percent=%.2f lines=%d-%d\n", sanitizeForBanner(cohort.Event), sanitizeForBanner(cohort.WeightUnit), traceQueryPerfCallchainCaliber(hot), sanitizeForBanner(hot.Callchain), sanitizeForBanner(hot.Symbol), sanitizeForBanner(hot.DSO), hot.Period, hot.SampleCount, hot.Percent, hot.LineStart, hot.LineEnd)
	}
	for _, thread := range cohort.TopThreads {
		fmt.Fprintf(b, "  perf_cohort_top_thread event=%s weight_unit=%s thread=%s sample_weight=%d samples=%d percent=%.2f cpus=%v lines=%d-%d\n", sanitizeForBanner(cohort.Event), sanitizeForBanner(cohort.WeightUnit), traceQueryPerfThreadSummaryLabel(thread), thread.Period, thread.SampleCount, thread.Percent, thread.CPUs, thread.LineStart, thread.LineEnd)
	}
}

func writeTracePerfCohortQuality(b *strings.Builder, cohort tracequery.PerfCohort) {
	if b == nil || cohort.Quality == nil {
		return
	}
	quality := *cohort.Quality
	quality.Caveats = nil
	writeTracePerfQuality(b, "perf_cohort_quality event="+sanitizeForBanner(cohort.Event)+" weight_unit="+sanitizeForBanner(cohort.WeightUnit), &quality)
	for _, caveat := range cohort.Quality.Caveats {
		fmt.Fprintf(b, "  perf_cohort_quality_caveat event=%s weight_unit=%s value=%s\n", sanitizeForBanner(cohort.Event), sanitizeForBanner(cohort.WeightUnit), sanitizeForBanner(caveat))
	}
}

func traceQueryPerfCohorts(ctx *tracequery.PerfContext) []tracequery.PerfCohort {
	if ctx == nil {
		return nil
	}
	if len(ctx.Cohorts) > 0 {
		return ctx.Cohorts
	}
	if ctx.SampleCount == 0 && ctx.TotalPeriod == 0 && len(ctx.TopSymbols) == 0 && len(ctx.TopThreads) == 0 {
		return nil
	}
	event, unit := "unknown", "unknown"
	for _, lists := range [][]tracequery.PerfHotspot{ctx.TopEvents, ctx.TopSymbols, ctx.TopDSO, ctx.TopCallchains} {
		if len(lists) > 0 {
			event = firstNonEmptyTraceString(lists[0].Event, event)
			unit = firstNonEmptyTraceString(lists[0].WeightUnit, unit)
			break
		}
	}
	return []tracequery.PerfCohort{{Event: event, WeightUnit: unit, WeightStatus: "exact", SampleCount: ctx.SampleCount, TotalPeriod: ctx.TotalPeriod, Quality: ctx.Quality, TopSymbols: ctx.TopSymbols, TopDSO: ctx.TopDSO, TopCallchains: ctx.TopCallchains, TopThreads: ctx.TopThreads, TopEvents: ctx.TopEvents}}
}

func traceQueryPerfCohortCount(ctx *tracequery.PerfContext, cohorts []tracequery.PerfCohort) int {
	if ctx != nil && ctx.CohortCount > 0 {
		return ctx.CohortCount
	}
	return len(cohorts)
}

func traceQueryPerfTimelineCohorts(bucket tracequery.PerfTimelineBucket) []tracequery.PerfTimelineCohort {
	if len(bucket.Cohorts) > 0 {
		return bucket.Cohorts
	}
	if bucket.SampleCount == 0 && bucket.Period == 0 && bucket.TopSymbol == "" && bucket.TopDSO == "" && bucket.TopEvent == "" {
		return nil
	}
	return []tracequery.PerfTimelineCohort{{
		Event:        firstNonEmptyTraceString(bucket.TopEvent, "unknown"),
		WeightUnit:   "unknown",
		WeightStatus: "exact",
		SampleCount:  bucket.SampleCount,
		Period:       bucket.Period,
		TopSymbol:    bucket.TopSymbol,
		TopDSO:       bucket.TopDSO,
	}}
}

func traceQueryPerfTimelineCohortCount(bucket tracequery.PerfTimelineBucket, cohorts []tracequery.PerfTimelineCohort) int {
	if bucket.CohortCount > 0 {
		return bucket.CohortCount
	}
	return len(cohorts)
}

func traceQueryPerfContextCompact(ctx *tracequery.PerfContext) string {
	if ctx == nil || ctx.SampleCount == 0 {
		return "none"
	}
	cohorts := traceQueryPerfCohorts(ctx)
	singleExact := len(cohorts) == 1 && cohorts[0].WeightStatus == "exact"
	parts := []string{fmt.Sprintf("samples=%d", ctx.SampleCount)}
	if singleExact {
		parts = append(parts, fmt.Sprintf("sample_weight=%d", cohorts[0].TotalPeriod))
	} else {
		parts = append(parts, fmt.Sprintf("cohorts=%d", traceQueryPerfCohortCount(ctx, cohorts)))
	}
	visible := traceQueryPerfContextVisibleIdentityCount(ctx)
	if fields := strings.TrimSpace(traceQueryPerfIdentityCountFieldsWithCoverage(ctx.ThreadIdentityCount, visible, ctx.ThreadIdentityCountExact, ctx.ThreadIdentityUnknownSampleCount)); fields != "" {
		parts = append(parts, strings.Fields(fields)...)
	}
	if singleExact {
		cohort := cohorts[0]
		if len(cohort.TopSymbols) > 0 {
			hot := cohort.TopSymbols[0]
			parts = append(parts, "top_symbol="+sanitizeForBanner(firstNonEmptyTraceString(hot.Symbol, "unknown")))
			if hot.DSO != "" {
				parts = append(parts, "dso="+sanitizeForBanner(hot.DSO))
			}
			parts = append(parts, fmt.Sprintf("top_sample_weight=%d", hot.Period))
		}
		if len(cohort.TopThreads) > 0 {
			parts = append(parts, "top_thread="+traceQueryPerfThreadSummaryLabel(cohort.TopThreads[0]))
		}
		if quality := traceQueryPerfQualityCompact(ctx.Quality); quality != "" && quality != "none" {
			parts = append(parts, "quality="+quality)
		}
		return strings.Join(parts, " ")
	}
	for i, cohort := range cohorts {
		if i >= 3 {
			parts = append(parts, fmt.Sprintf("cohorts_omitted=%d", len(cohorts)-i))
			break
		}
		field := fmt.Sprintf("cohort=%s/%s:%s", sanitizeForBanner(cohort.Event), sanitizeForBanner(cohort.WeightUnit), sanitizeForBanner(cohort.WeightStatus))
		if cohort.WeightStatus == "exact" {
			field += fmt.Sprintf(":%d", cohort.TotalPeriod)
			if len(cohort.TopSymbols) > 0 {
				field += ":top=" + sanitizeForBanner(firstNonEmptyTraceString(cohort.TopSymbols[0].Symbol, "unknown"))
			}
		}
		parts = append(parts, field)
	}
	if quality := traceQueryPerfQualityCompact(ctx.Quality); quality != "" && quality != "none" {
		parts = append(parts, "quality="+quality)
	}
	return strings.Join(parts, " ")
}

func traceQueryRootCauseSpanCompact(item tracequery.RootCauseRankItem) string {
	var parts []string
	if item.SpanName != "" {
		parts = append(parts, "name="+sanitizeForBanner(item.SpanName))
	}
	if effective := traceQueryRootCauseEffectiveImpact(item); effective > 0 {
		// RANKDIS-M18 复核件1 (P2, 2026-07-17): the span= echo speaks the SAME
		// wire-arm word face as the main value slots — it used to re-dress the
		// same number in the ms suit on the same rank line (main slot
		// "(composite score, not wall clock)" beside span=effective_impact=
		// 0.369ms on a block_io row). Wall-clock rows keep the legacy form
		// byte-identically (traceQueryRankWallClockValue IS the %.3fms form).
		parts = append(parts, "effective_impact="+traceQueryRankImpactValue(item.Type)(effective))
	}
	if item.SemanticClass != "" {
		parts = append(parts, "semantic_class="+sanitizeForBanner(item.SemanticClass))
	}
	if item.SpanCategory != "" {
		parts = append(parts, "category="+sanitizeForBanner(item.SpanCategory))
	}
	if item.SpanSubcategory != "" {
		parts = append(parts, "subcategory="+sanitizeForBanner(item.SpanSubcategory))
	}
	if item.SpanKind != "" {
		parts = append(parts, "kind="+sanitizeForBanner(item.SpanKind))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, " ")
}

// traceQueryRootCauseItemIsSemanticSpanWork mirrors the engine's precise
// typed identity of a semantic span-work rank row (DCS/SEM-LEAD): these type
// tokens are minted only by the engine's semantic span lane.
func traceQueryRootCauseItemIsSemanticSpanWork(typ string) bool {
	if types.TraceMeasuredMarkerMechanism(typ) && !types.TraceMeasuredMarkerWallClockMechanism(typ) {
		return true
	}
	switch typ {
	case "jit_compile", "class_verification", "shader_compile", "runtime_compile", "texture_upload", "gc_pause":
		return true
	default:
		return false
	}
}

func traceQueryRootCauseEffectiveImpact(item tracequery.RootCauseRankItem) float64 {
	// The engine normally stamps context-only rows with a type whose closed
	// participation matrix already returns zero. Keep the publication boundary
	// authoritative even for legacy/malformed rows whose raw state fields would
	// otherwise resurrect a positive fallback after a fail-closed demotion.
	// Background rows retain their measured occupancy and internal background-
	// board ordering value in the engine, but they have no chain-authorized
	// eliminable attribution. Never publish that private ordering value as an
	// effective root-cause contribution.
	if item.Tier == tracequery.RootCauseTierContextOnly || traceQueryRootCauseItemRelevance(item) == "background" {
		return 0
	}
	return tracequery.RootCauseRankItemEffectiveImpactMs(item)
}

func traceQueryPerfRoleContextsCompact(contexts []tracequery.RootCausePerfRoleContext, max int) string {
	if len(contexts) == 0 {
		return "none"
	}
	if max <= 0 || max > len(contexts) {
		max = len(contexts)
	}
	parts := make([]string, 0, max)
	for _, role := range contexts {
		if len(parts) >= max || role.PerfContext == nil || role.PerfContext.SampleCount == 0 {
			continue
		}
		fields := []string{
			sanitizeForBanner(role.Role),
			traceQueryPerfContextCompact(role.PerfContext),
		}
		if label := traceThreadLabelOptional(role.Thread); label != "" {
			fields = append(fields, "thread="+label)
		}
		if role.CPU >= 0 {
			fields = append(fields, fmt.Sprintf("cpu=%d", role.CPU))
		}
		parts = append(parts, strings.Join(fields, " "))
	}
	if len(parts) == 0 {
		return "none"
	}
	if len(contexts) > max {
		parts = append(parts, fmt.Sprintf("omitted=%d", len(contexts)-max))
	}
	return strings.Join(parts, " | ")
}

func writeTracePerfQuality(b *strings.Builder, label string, q *tracequery.PerfQualitySummary) {
	if b == nil || q == nil {
		return
	}
	fmt.Fprintf(b, "- %s cpu_known=%d cpu_unknown=%d sample_cpu_scope=%s weight_status=%s callchain_known=%d callchain_unknown=%d frame_statuses=%s sources=%s input_integrity=%s symbolization=%s sample_kind=%s weight_unit=%s clocks=%s clock_confidence=%s callchain_status=%s\n",
		label,
		q.CPUKnownCount,
		q.CPUUnknownCount,
		perfQualitySampleCPUScope(q),
		traceQueryPerfQualityWeightStatus(q),
		q.CallchainKnownCount,
		q.CallchainUnknownCount,
		traceQueryPerfValueCountsCompact(q.FrameStatuses, q.WeightStatus),
		traceQueryPerfValueCountsCompact(q.Sources, q.WeightStatus),
		traceQueryPerfValueCountsCompact(q.InputIntegrityIssues, q.WeightStatus),
		traceQueryPerfValueCountsCompact(q.SymbolizationStatuses, q.WeightStatus),
		traceQueryPerfValueCountsCompact(q.SampleKinds, q.WeightStatus),
		traceQueryPerfValueCountsCompact(q.WeightUnits, q.WeightStatus),
		traceQueryPerfValueCountsCompact(q.Clocks, q.WeightStatus),
		traceQueryPerfValueCountsCompact(q.ClockConfidences, q.WeightStatus),
		traceQueryPerfValueCountsCompact(q.CallchainStatuses, q.WeightStatus),
	)
	for _, caveat := range q.Caveats {
		fmt.Fprintf(b, "  %s_caveat=%s\n", label, sanitizeForBanner(caveat))
	}
}

func traceQueryPerfQualityCompact(q *tracequery.PerfQualitySummary) string {
	if q == nil {
		return "none"
	}
	parts := []string{
		fmt.Sprintf("cpu_known=%d", q.CPUKnownCount),
		fmt.Sprintf("cpu_unknown=%d", q.CPUUnknownCount),
		"sample_cpu_scope=" + perfQualitySampleCPUScope(q),
		"weight_status=" + traceQueryPerfQualityWeightStatus(q),
	}
	if len(q.FrameStatuses) > 0 {
		parts = append(parts, fmt.Sprintf("exact_frames=%d,unknown_frames=%d", q.CallchainKnownCount, q.CallchainUnknownCount))
	}
	for _, dimension := range traceQueryPerfQualityDimensions(q) {
		if len(dimension.values) == 1 {
			parts = append(parts, dimension.name+"="+sanitizeForBanner(dimension.values[0].Value))
		} else if len(dimension.values) > 1 {
			parts = append(parts, dimension.name+"=mixed", dimension.name+"_distribution="+traceQueryPerfQualityDistribution(dimension.values))
		}
	}
	return strings.Join(parts, ",")
}

func perfQualitySampleCPUScope(q *tracequery.PerfQualitySummary) string {
	if q == nil {
		return "none"
	}
	switch {
	case q.CPUKnownCount > 0 && q.CPUUnknownCount > 0:
		return "partial"
	case q.CPUKnownCount > 0:
		return "known"
	case q.CPUUnknownCount > 0:
		return "unknown"
	default:
		return "none"
	}
}

func traceQueryPerfQualityWeightStatus(q *tracequery.PerfQualitySummary) string {
	if q == nil || strings.TrimSpace(q.WeightStatus) == "" {
		return "legacy_exact"
	}
	return sanitizeForBanner(q.WeightStatus)
}

func traceQueryPerfValueCountsCompact(values []tracequery.PerfValueCount, weightStatus string) string {
	if len(values) == 0 {
		return "none"
	}
	const maxValues = 3
	limit := len(values)
	if limit > maxValues {
		limit = maxValues
	}
	parts := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		value := values[i]
		if weightStatus == "sample_count_only" {
			parts = append(parts, fmt.Sprintf("%s:%d", sanitizeForBanner(value.Value), value.SampleCount))
		} else {
			parts = append(parts, fmt.Sprintf("%s:%d/%d(%.1f%%)", sanitizeForBanner(value.Value), value.SampleCount, value.Period, value.Percent))
		}
	}
	if len(values) > maxValues {
		parts = append(parts, fmt.Sprintf("+%d", len(values)-maxValues))
	}
	return strings.Join(parts, ",")
}

func perfQualityCaveatsForTraceQuery(q *tracequery.PerfQualitySummary) []string {
	if q == nil {
		return nil
	}
	return q.Caveats
}

// writeTraceTopIOInodes renders the INODE (§28.6) whole-window (dev,inode)
// IO frequency block: one line per group, count-first order, plus the
// mandatory trailing group-total disclosure line (truncation is never
// silent). Latency fields follow the wall-clock red line: max_latency is the
// largest single event, top_threads lists per-thread WITHIN-thread sums.
func writeTraceTopIOInodes(b *strings.Builder, top *tracequery.TopIOInodeStats) {
	if top == nil {
		return
	}
	for _, g := range top.Groups {
		// P3-1 (复核收尾): the banner word is events= — the same-screen legacy
		// "- file_io ... count=" line counts ACTIVITY only, while this group
		// total spans the whole IO family (activity + completions + page-cache
		// adds/deletes); same word + different caliber is the G7
		// word/value-same-source hazard family, so the banner reuses the
		// engine Summary's events= word. The typed note key stays "count"
		// (Unit=events already disambiguates the typed lane).
		fmt.Fprintf(b, "- top_io_inode dev=%s inode=%s events=%d reads=%d writes=%d completions=%d bytes=%d page_cache_adds=%d page_cache_deletes=%d max_latency=%.3fms threads=%d%s entry=%s lines=%d-%d\n",
			sanitizeForBanner(firstNonEmptyTraceString(g.Dev, "unknown")),
			sanitizeForBanner(g.Inode),
			g.Count,
			g.ReadCount,
			g.WriteCount,
			g.CompletionCount,
			g.Bytes,
			g.PageCacheAdds,
			g.PageCacheDeletes,
			g.MaxLatencyMs,
			g.ThreadCount,
			traceTopIOInodeThreadDetail(g.TopThreadLatencies),
			sanitizeForBanner(firstNonEmptyTraceString(g.EntryName, "unknown")),
			g.LineStart,
			g.LineEnd,
		)
	}
	fmt.Fprintf(b, "- top_io_inode_groups total=%d shown=%d", top.TotalGroups, len(top.Groups))
	if top.UnidentifiedEvents > 0 {
		fmt.Fprintf(b, " unidentified_io_events=%d", top.UnidentifiedEvents)
	}
	b.WriteString("\n")
}

// traceTopIOInodeThreadDetail renders the banner form of the per-thread
// latency contributor roster (" top_threads=comm-pid:1.234ms|…"); empty when
// no member carried latency.
func traceTopIOInodeThreadDetail(items []tracequery.TopIOInodeThreadLatency) string {
	roster := traceTopIOInodeThreadRoster(items)
	if roster == "" {
		return ""
	}
	return " top_threads=" + roster
}

// traceTopIOInodeThreadRoster renders the bare per-thread latency contributor
// roster ("comm-pid:1.234ms|comm-pid:0.500ms") shared by the banner line and
// the typed observation note. Each value is that ONE thread's within-thread
// latency sum — never a cross-thread aggregate.
func traceTopIOInodeThreadRoster(items []tracequery.TopIOInodeThreadLatency) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, fmt.Sprintf("%s:%.3fms", traceThreadLabel(item.Thread), item.TotalLatencyMs))
	}
	return strings.Join(parts, "|")
}

func writeTraceFileIO(b *strings.Builder, item tracequery.FileIOSummary) {
	fmt.Fprintf(b, "- file_io inode=%s dev=%s name=%s op=%s thread=%s count=%d completions=%d bytes=%d total_latency=%.3fms max_latency=%.3fms ret=%d offsets=%s example=%s lines=%d-%d — %s\n",
		sanitizeForBanner(firstNonEmptyTraceString(item.Inode, "unknown")),
		sanitizeForBanner(firstNonEmptyTraceString(item.Dev, "unknown")),
		sanitizeForBanner(firstNonEmptyTraceString(item.EntryName, "unknown")),
		sanitizeForBanner(item.Operation),
		traceThreadLabel(item.Thread),
		item.Count,
		item.CompletionCount,
		item.Bytes,
		item.TotalLatencyMs,
		item.MaxLatencyMs,
		item.Ret,
		traceOffsetRange(item.MinOffset, item.MaxOffset),
		sanitizeForBanner(item.Example),
		item.LineStart,
		item.LineEnd,
		sanitizeForBanner(item.Summary),
	)
}

func writeTracePageCache(b *strings.Builder, item tracequery.PageCacheSummary) {
	fmt.Fprintf(b, "- page_cache inode=%s dev=%s thread=%s adds=%d deletes=%d churn=%d bytes=%d offsets=%s lines=%d-%d — %s\n",
		sanitizeForBanner(firstNonEmptyTraceString(item.Inode, "unknown")),
		sanitizeForBanner(firstNonEmptyTraceString(item.Dev, "unknown")),
		traceThreadLabel(item.Thread),
		item.Adds,
		item.Deletes,
		item.Churn,
		item.Bytes,
		traceOffsetRange(item.MinOffset, item.MaxOffset),
		item.LineStart,
		item.LineEnd,
		sanitizeForBanner(item.Summary),
	)
}

func writeTraceStorageLatency(b *strings.Builder, item tracequery.StorageLatencySummary) {
	detail := item.SupplementalSummary()
	if item.RequestLatencyDistribution != nil {
		detail = traceQueryIORequestLatencySummary(item.RequestLatencyDistribution)
	} else if detail == "" {
		detail = "Request latency distribution unavailable."
	}
	fmt.Fprintf(b, "- storage_latency %s name=%s %s count=%d paired=%d unpaired_start=%d unpaired_done=%d ambiguous_cohorts=%d pairing_suppressed=%d max_latency=%.3fms avg_latency=%.3fms bytes=%d example=%s source=%s lines=%d-%d — %s\n",
		traceQueryStorageGroupDisplay(item),
		sanitizeForBanner(item.EntryName),
		item.CountBasis(),
		item.Count,
		item.PairedCount,
		item.UnpairedStartCount,
		item.UnpairedDoneCount,
		item.AmbiguousCohortCount,
		item.PairingSuppressedCount,
		item.MaxLatencyMs,
		item.AvgLatencyMs,
		item.Bytes,
		sanitizeForBanner(item.Example),
		traceQuerySourceBasename(item.SourcePath),
		item.LineStart,
		item.LineEnd,
		sanitizeForBanner(detail),
	)
}

// This is the single numeric projection for the storage row's model-facing
// summary and discrete rich notes. Values are already measured by tracequery;
// nothing here pairs events, elects a cause, or interprets prose as authority.
func traceQueryIORequestLatencyFields(d *tracequery.IORequestLatencyDistribution) [][2]string {
	if d == nil {
		return nil
	}
	return [][2]string{
		{"io_request_samples", strconv.Itoa(d.SampleCount)},
		{"io_request_min_ms", fmt.Sprintf("%.3f", d.MinMs)},
		{"io_request_mean_ms", fmt.Sprintf("%.3f", d.MeanMs)},
		{"io_request_max_ms", fmt.Sprintf("%.3f", d.MaxMs)},
		{"io_request_p50_ms", fmt.Sprintf("%.3f", d.P50Ms)},
		{"io_request_p90_ms", fmt.Sprintf("%.3f", d.P90Ms)},
		{"io_request_p95_ms", fmt.Sprintf("%.3f", d.P95Ms)},
		{"io_request_p99_ms", fmt.Sprintf("%.3f", d.P99Ms)},
		{"io_request_quantile_method", d.QuantileMethod},
		{"io_request_sample_policy", d.SamplePolicy},
		{"io_request_latency_caliber", d.LatencyCaliber},
	}
}

func traceQueryIORequestLatencySummary(d *tracequery.IORequestLatencyDistribution) string {
	fields := traceQueryIORequestLatencyFields(d)
	if len(fields) == 0 {
		return ""
	}
	parts := []string{"IO请求耗时(ms):"}
	for _, field := range fields[:8] {
		label := strings.TrimSuffix(strings.TrimPrefix(field[0], "io_request_"), "_ms")
		parts = append(parts, label+"="+field[1])
	}
	return strings.Join(parts, " ") + "; not target blocking time"
}

func traceQueryStorageGroupFields(item tracequery.StorageLatencySummary) [][2]string {
	fields := [][2]string{{"layer", item.Layer}, {"event", item.Event}, {"dev", item.Dev}, {"op", item.Operation}}
	if item.Layer == "block" {
		// Block pairing aggregates all issuers; Thread is only a representative.
		return append(fields, [2]string{"issuers", "all"})
	}
	return append(fields, [2]string{"inode", item.Inode}, [2]string{"pid", strconv.Itoa(item.Thread.PID)})
}

// Display and claim identity deliberately differ: endpoints describe the
// measurement, not a new group key. All model-facing group surfaces share this
// projection, so a representative block thread cannot become a group filter.
func traceQueryStorageGroupDisplay(item tracequery.StorageLatencySummary) string {
	var parts []string
	for _, field := range traceQueryStorageGroupFields(item) {
		parts = append(parts, field[0]+"="+sanitizeForBanner(field[1]))
	}
	if item.Layer != "block" {
		// Generic storage groups remain PID-scoped. Preserve the established
		// human thread label for legacy summary-only observation consumers.
		parts = append(parts, "thread="+traceThreadLabel(item.Thread))
	}
	if start, done := tracequery.IORequestResidenceEndpoints(item.RequestResidenceCaliber); start != "" {
		parts = append(parts, start+"→"+done)
	}
	return strings.Join(parts, " ")
}

func traceQueryStorageGroupClaim(item tracequery.StorageLatencySummary) string {
	legacy := "storage_latency:" + firstNonEmptyTraceString(item.Layer, item.Event)
	if item.RequestLatencyDistribution == nil {
		return legacy
	}
	// Keep exact physical source in the identity even when a long display path
	// is visibly truncated by prompt compaction. The digest grants no authority.
	fields := append([][2]string{{"source", item.SourcePath}}, traceQueryStorageGroupFields(item)...)
	encoded, _ := json.Marshal(fields)
	digest := sha256.Sum256(encoded)
	return legacy + ":" + hex.EncodeToString(digest[:])
}

func traceQueryStorageDistributionNotes(item tracequery.StorageLatencySummary, stats tracequery.WindowStats) []string {
	if item.RequestLatencyDistribution == nil && item.RequestResidenceCaliber == "" && stats.StorageLatencyOverflowGroups == 0 {
		return nil
	}
	// Group identity AND endpoints lead the first three notes. Some mixed-source
	// finalizer contexts retain only three notes, semantic review retains six.
	// selected_window cannot grant an anchor to this supporting predicate.
	notes := traceQueryTypedKVNotes([][2]string{
		{"storage_request_group", traceQueryStorageGroupDisplay(item)},
		{"storage_source_path", item.SourcePath},
		{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)},
		{"io_request_scope", item.CountBasis() + "；耗时仅统计本组完整配对请求，且须与查询窗相交；耗时未裁窗，毫秒，线性插值；不是目标阻塞时长或因果证明；勿平均各组分位数"},
		{"storage_group_coverage", fmt.Sprintf("omitted_groups=%d omitted_complete_pairs=%d; displayed groups only", stats.StorageLatencyOverflowGroups, stats.StorageLatencyOverflowPairedCount)},
	})
	notes = append(notes, traceQueryTypedKVNotes(traceQueryIORequestLatencyFields(item.RequestLatencyDistribution))...)
	identity := [][2]string{
		{"storage_latency_overflow_groups", strconv.Itoa(stats.StorageLatencyOverflowGroups)},
		{"storage_latency_overflow_paired_count", strconv.Itoa(stats.StorageLatencyOverflowPairedCount)},
	}
	if item.Layer != "block" {
		identity = append(identity, [2]string{"storage_group_inode", item.Inode}, [2]string{"storage_group_pid", strconv.Itoa(item.Thread.PID)})
	}
	return append(notes, traceQueryTypedKVNotes(identity)...)
}

// An EvidencePack row is another publication of the same typed measurement,
// not permission to borrow a nearby group's statistics. Require one exact
// line/time/semantic match and an independently matching physical source.
func traceQueryStorageGroupForFact(result tracequery.Result, fact tracequery.EvidenceFact) *tracequery.StorageLatencySummary {
	if result.WindowStats == nil || fact.Predicate != "storage_latency_by_layer" {
		return nil
	}
	var match *tracequery.StorageLatencySummary
	for i := range result.WindowStats.StorageLatencyByLayer {
		row := &result.WindowStats.StorageLatencyByLayer[i]
		if row.Layer != fact.Subject || row.Event != fact.Object || row.LineStart != fact.LineStart || row.LineEnd != fact.LineEnd || row.StartTs != fact.StartTs || row.EndTs != fact.EndTs {
			continue
		}
		if match != nil {
			return nil
		}
		match = row
	}
	if match == nil || (match.RequestLatencyDistribution == nil && match.RequestResidenceCaliber == "") || match.SourcePath == "" {
		return nil
	}
	if len(fact.SourceSpans) == 0 {
		if match.SourcePath != result.SourcePath {
			return nil
		}
	} else {
		for _, span := range fact.SourceSpans {
			if span.SourcePath != match.SourcePath {
				return nil
			}
		}
	}
	return match
}

func traceQuerySourceBasename(path string) string {
	source := filepath.Base(strings.TrimSpace(path))
	if source == "" || source == "." {
		source = "unknown"
	}
	return sanitizeForBanner(source)
}

func writeTraceIOPressure(b *strings.Builder, item tracequery.IOPressureSummary, groups []tracequery.StorageLatencySummary) {
	fmt.Fprintf(b, "- %s lines=%d-%d — %s\n", traceQueryIOPressureAccountText(item, "io_pressure", groups), item.LineStart, item.LineEnd, tracequery.IOActivityDurationBoundary)
}

func writeTraceThreadCPULoad(b *strings.Builder, item tracequery.ThreadCPULoadSummary) {
	fmt.Fprintf(b, "- thread_cpu_load thread=%s running=%.3fms runnable=%.3fms high_prio_running=%.3fms system_or_kernel_running=%.3fms cpu=%s cpu_scope=%s core_class=%s freq=%dkHz prio=%d/%s lines=%d-%d — %s\n",
		traceThreadLabel(item.Thread),
		item.RunningMs,
		item.RunnableWaitMs,
		item.HighPriorityRunningMs,
		item.SystemOrKernelRunningMs,
		traceCPUOrUnknown(item.CPU),
		traceThreadCPULoadCPUScope(item),
		sanitizeForBanner(item.CoreClass),
		item.Frequency,
		item.Priority,
		sanitizeForBanner(item.PriorityClass),
		item.LineStart,
		item.LineEnd,
		sanitizeForBanner(item.Summary),
	)
}

func writeTraceThreadCPULoadCaliber(b *strings.Builder) {
	fmt.Fprintf(b, "- thread_cpu_load_caliber running_scope=%s runnable_scope=%s value_scope=%s cpu_scope=%s\n",
		tracequery.ThreadCPULoadRunningScope,
		tracequery.ThreadCPULoadRunnableScope,
		tracequery.ThreadCPULoadValueScope,
		tracequery.ThreadCPULoadCPUScope,
	)
}

func writeTraceCPUConstraint(b *strings.Builder, item tracequery.CPUConstraintSummary) {
	fmt.Fprintf(b, "- cpu_constraint thread=%s kind=%s allowed_cpus=%s allowed_cpus_authority=%s restriction_proof=%s excluded_trace_cpus=%s excluded_cpu_idle=%.3fms allowed_core_classes=%s cpuset=%s policy=%s observed_cpu=%s observed_core_class=%s migrations=%d runnable=%.3fms restricted_runnable=%.3fms constraint_epochs=%d/%d epoch_status=%s epoch_roster=%s other_cpu_idle=%.3fms lines=%d-%d — %s\n",
		traceThreadLabel(item.Thread),
		sanitizeForBanner(item.Kind),
		traceIntList(item.AllowedCPUs),
		sanitizeForBanner(item.AllowedCPUsAuthority),
		sanitizeForBanner(item.RestrictionProof),
		traceIntList(item.ExcludedCPUs),
		item.ExcludedCPUIdleMs,
		sanitizeForBanner(strings.Join(item.AllowedCoreClasses, ",")),
		sanitizeForBanner(item.CPUSet),
		sanitizeForBanner(item.Policy),
		traceKnownCPU(item.ObservedCPUKnown, item.ObservedCPU),
		sanitizeForBanner(item.ObservedCoreClass),
		item.MigrationCount,
		item.RunnableWaitMs,
		item.RestrictedRunnableWaitMs,
		item.EpochEmitted,
		item.EpochTotal,
		traceCPUConstraintEpochStatus(item),
		sanitizeForBanner(tracequery.CPUConstraintEpochDigest(item.Epochs, item.EpochTotal)),
		item.OtherCPUIdleMs,
		item.LineStart,
		item.LineEnd,
		sanitizeForBanner(item.Summary),
	)
}

func traceCPUConstraintEpochStatus(item tracequery.CPUConstraintSummary) string {
	if item.EpochTotal <= 0 {
		return ""
	}
	if item.EpochComplete {
		return "complete"
	}
	return "truncated"
}

func writeTraceStateDrilldownSummary(b *strings.Builder, steps []tracequery.StateDrilldownStep, idleFold *tracequery.IdleWholeWindowSleeperFold) {
	if len(steps) > 0 {
		b.WriteString("- " + types.TraceStateDrilldownWindowGuidance + "\n")
	}
	summaryCap := traceQueryWidthStateDrilldownSummaryCap()
	for i, step := range steps {
		if i >= summaryCap {
			fmt.Fprintf(b, "- state_drilldown_omitted count=%d see payload_ref\n", len(steps)-summaryCap)
			break
		}
		// total_scope (RANKDIS-EXT B6, §29.104.16.1 M11): the total= column's
		// population word — single_state on top_* rows (total==impact, one
		// state), all_states on state_churn rows (total sums the thread's
		// five per-state window totals). Same typed-Source fork as the engine
		// Summary face (tracequery.StateDrilldownTotalScopeWord).
		totalScope := ""
		if word := tracequery.StateDrilldownTotalScopeWord(step.Source); word != "" {
			totalScope = " total_scope=" + word
		}
		fmt.Fprintf(b, "- state_drilldown drill_rank=%d thread=%s state=%s impact=%.3fms total=%.3fms%s source=%s chain_required=%t recursive=%t window_proportion=%.4f significant=%t recommended_views=%s lines=%d-%d — %s\n",
			step.Rank, traceThreadLabel(step.Thread), sanitizeForBanner(step.State), step.ImpactMs, step.TotalMs, totalScope, sanitizeForBanner(step.Source),
			step.ChainRequired, step.Recursive, step.WindowProportion, step.Significant, sanitizeForBanner(strings.Join(step.RecommendedViews, ",")), step.LineStart, step.LineEnd, sanitizeForBanner(step.Summary)+"; "+types.TraceSchedulerStateAccountingSummary(step.Accounting))
	}
	writeTraceIdleWholeWindowSleeperFold(b, idleFold)
}

// writeTraceIdleWholeWindowSleeperFold renders the one-line fold for top_sleep
// candidates the drilldown plan dropped because they slept through the whole
// selected window (typically idle service threads — audio sinks, DNS
// watchers, FFRT workers — 15+ impact=window rows drowned a customer's 101ms
// state_drilldown surface, berlin.systrace 2026-07-03). One folded line keeps
// the absence auditable. The wording is a NEUTRAL fact statement (QF2): the
// signal (sleep spanning the window) cannot distinguish a parked service
// thread from a victim blocked whole-window, so the line must not assert
// "not root-cause evidence" — the query-pinned target thread is exempted
// from the fold upstream, but unpinned victims can still land here.
func writeTraceIdleWholeWindowSleeperFold(b *strings.Builder, fold *tracequery.IdleWholeWindowSleeperFold) {
	if fold == nil || fold.Count <= 0 {
		return
	}
	fmt.Fprintf(b, "- state_drilldown_idle_folded count=%d threads=%s — whole-window sleepers (no in-window scheduling activity)\n",
		fold.Count, sanitizeForBanner(strings.Join(fold.Threads, ",")))
}

func traceKnownCPU(known bool, cpu int) string {
	if !known {
		return ""
	}
	return strconv.Itoa(cpu)
}

func traceCPUOrUnknown(cpu int) string {
	if cpu < 0 {
		return "unknown"
	}
	return strconv.Itoa(cpu)
}

// traceFrequencySampleDetail renders the R5e typed frequency-provenance marker
// (" frequency_sample=nearest_fallback") or nothing when in-segment samples
// backed the weighted frequency.
func traceFrequencySampleDetail(sample string) string {
	if strings.TrimSpace(sample) == "" {
		return ""
	}
	return " frequency_sample=" + sanitizeForBanner(sample)
}

// traceOverlapCompetitorsDetail renders the displacement-evidenced competitor
// list (§7.30.2 R5g): threads whose running overlapped another thread's
// runnable wait on the CPU, with the overlapped ms only.
func traceOverlapCompetitorsDetail(items []tracequery.ThreadDuration) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for i, td := range items {
		if i >= 4 {
			break
		}
		parts = append(parts, fmt.Sprintf("%s/%.3fms", traceThreadLabel(td.Thread), td.DurationMs))
	}
	return " overlap_competitors=" + sanitizeForBanner(strings.Join(parts, ","))
}

func writeTraceRunnableContext(b *strings.Builder, item tracequery.RunnableContextSummary) {
	var bgThreads []string
	for i, load := range item.TopBackgroundThreads {
		if i >= 4 {
			break
		}
		bgThreads = append(bgThreads, fmt.Sprintf("%s/%.3fms", traceThreadLabel(load.Thread), load.RunningMs+load.RunnableWaitMs))
	}
	constraint := "none"
	if item.CPUConstraint != nil {
		constraint = traceQueryRunnableContextConstraint(item.CPUConstraint)
	}
	process := "none"
	if item.TopBackgroundProcess != nil {
		process = fmt.Sprintf("%s/%.3fms", traceThreadLabel(item.TopBackgroundProcess.Process), item.TopBackgroundProcess.RunningMs+item.TopBackgroundProcess.RunnableWaitMs)
	}
	fmt.Fprintf(b, "- runnable_context thread=%s runnable=%.3fms cpu=%s core_class=%s freq=%dkHz query_window_same_cpu_busy=%.3fms query_window_same_cpu_idle=%.3fms query_window_other_cpu_idle=%.3fcpu_ms query_window_high_prio_running=%.3fms high_prio_overlap=%.3fms query_window_system_or_kernel_running=%.3fms system_or_kernel_overlap=%.3fms system_or_kernel_competitors=%d top_background_threads=%s top_background_process=%s constraint=%s verdict=%s confidence=%.2f lines=%d-%d — %s\n",
		traceThreadLabel(item.Thread),
		item.RunnableWaitMs,
		traceCPUOrUnknown(item.CPU),
		sanitizeForBanner(item.CoreClass),
		item.Frequency,
		item.SameCPUBusyMs,
		item.SameCPUIdleMs,
		item.OtherCPUIdleMs,
		item.HighPriorityRunningMs,
		item.HighPriorityRunningOverlapMs,
		item.SystemOrKernelRunningMs,
		item.SystemOrKernelRunningOverlapMs,
		item.SystemOrKernelCompetitorCount,
		sanitizeForBanner(strings.Join(bgThreads, ",")),
		sanitizeForBanner(process),
		sanitizeForBanner(constraint),
		sanitizeForBanner(item.Verdict),
		item.Confidence,
		item.LineStart,
		item.LineEnd,
		traceQuerySchedulerContextDetail(item.ContextScope, item.Summary),
	)
}

// writeTraceProcessDomainCensus renders the WSR §8 b3 pid-scoped
// process-domain census lane: the query target's process aggregated from the
// full pre-truncation running buckets, so threads= here is the honest census
// caliber (every thread of the process observed in the window scope), unlike
// the process_cpu_load rows whose threads= counts only the surviving display
// roster. Per-thread running is plain ms (one thread's cross-CPU segments
// never overlap in wall time); running_total is cross-thread cpu·ms (CMP-3).
// Roster overflow follows the PTS fold discipline: count + aggregate.
func writeTraceProcessDomainCensus(b *strings.Builder, census *tracequery.ProcessDomainCensus) {
	if census == nil {
		return
	}
	summary := ""
	if strings.TrimSpace(census.Summary) != "" {
		summary = " — " + sanitizeForBanner(census.Summary)
	}
	fmt.Fprintf(b, "- process_domain_census(进程域普查) process=%s threads=%d running_threads=%d running_total=%.3fcpu·ms cpus=%s core_classes=%s lines=%d-%d%s\n",
		traceThreadLabel(census.Process), census.ThreadCount, census.RunningThreadCount, census.TotalRunningMs,
		traceIntList(census.CPUs), sanitizeForBanner(strings.Join(census.CoreClasses, ",")), census.LineStart, census.LineEnd, summary)
	for _, td := range census.TopThreads {
		fmt.Fprintf(b, "- process_domain_census_thread %s running=%.3fms cpus=%s core_classes=%s prio=%d/%s lines=%d-%d\n",
			traceThreadLabel(td.Thread), td.RunningMs, traceIntList(td.CPUs), sanitizeForBanner(strings.Join(td.CoreClasses, ",")), td.Priority, sanitizeForBanner(td.PriorityClass), td.LineStart, td.LineEnd)
	}
	if census.FoldedThreadCount > 0 {
		fmt.Fprintf(b, "- process_domain_census_fold remaining_threads=%d running_total=%.3fcpu·ms — top list capped at %d threads; the other %d running threads are folded here, not dropped (其余 %d 线程合计)\n",
			census.FoldedThreadCount, census.FoldedRunningMs, len(census.TopThreads), census.FoldedThreadCount, census.FoldedThreadCount)
	}
	for _, caveat := range census.Caveats {
		fmt.Fprintf(b, "- process_domain_census_caveat=%s\n", sanitizeForBanner(caveat))
	}
}

// writeTraceCPUOccupancy renders the CMP-8 (§7.1) occupancy-side
// decomposition: who consumed the CPUs in the selected window. Every duration
// on this surface is cpu-time (cpu·ms) clipped to the wall window — the
// header line carries the unit contract so cross-CPU sums are never read as
// wall-clock elapsed time.
func writeTraceCPUOccupancy(b *strings.Builder, occ *tracequery.CPUOccupancyStats) {
	if occ == nil {
		return
	}
	fmt.Fprintf(b, "- cpu_occupancy window_ms=%.3f unit=cpu·ms (running cpu-time clipped to the wall window; cross-CPU sums may exceed window_ms)\n", occ.WindowMs)
	for _, item := range occ.TopThreads {
		fmt.Fprintf(b, "- cpu_occupancy_thread %s running=%.3fcpu·ms cpus=%s core_classes=%s prio=%d/%s lines=%d-%d\n",
			traceThreadLabel(item.Thread), item.RunningMs, traceIntList(item.CPUs), sanitizeForBanner(strings.Join(item.CoreClasses, ",")), item.Priority, sanitizeForBanner(item.PriorityClass), item.LineStart, item.LineEnd)
	}
	for _, item := range occ.TopProcesses {
		fmt.Fprintf(b, "- cpu_occupancy_process %s threads=%d running=%.3fcpu·ms top_thread=%s %.3fcpu·ms cpus=%s core_classes=%s lines=%d-%d\n",
			traceThreadLabel(item.Process), item.ThreadCount, item.RunningMs, traceThreadLabel(item.TopThread), item.TopThreadMs, traceIntList(item.CPUs), sanitizeForBanner(strings.Join(item.CoreClasses, ",")), item.LineStart, item.LineEnd)
	}
	for _, item := range occ.PerCPUTop {
		var tops []string
		for _, td := range item.Top {
			tops = append(tops, fmt.Sprintf("%s %.3fcpu·ms", traceThreadLabel(td.Thread), td.DurationMs))
		}
		fmt.Fprintf(b, "- cpu_occupancy_cpu cpu=%d core_class=%s busy=%.3fms idle=%.3fms top=[%s]\n",
			item.CPU, sanitizeForBanner(item.CoreClass), item.BusyMs, item.IdleMs, sanitizeForBanner(strings.Join(tops, "; ")))
	}
	for _, band := range occ.PriorityBands {
		fmt.Fprintf(b, "- cpu_occupancy_priority_band band=%s high_priority=%t running=%.3fcpu·ms threads=%d\n",
			sanitizeForBanner(band.Band), band.HighPriority, band.RunningMs, band.ThreadCount)
	}
	for _, caveat := range occ.Caveats {
		fmt.Fprintf(b, "- cpu_occupancy_caveat=%s\n", sanitizeForBanner(caveat))
	}
}

// writeTraceComputeSupplyBalance renders the CMP-10 (§7.4) supply-side
// ledger as its own 算力供给 (compute supply) stanza: frequency-weighted
// delivered compute vs nominal capacity plus the typed gap decomposition.
func writeTraceComputeSupplyBalance(b *strings.Builder, bal *tracequery.ComputeSupplyBalance) {
	if bal == nil {
		return
	}
	fmt.Fprintf(b, "- compute_supply_balance(算力供给) window_ms=%.3f cpus=%d nominal=%.3fcpu·ms delivered=%.3fcpu·ms supply_ratio=%.3f low_freq_loss=%.3fcpu·ms idle_mismatch=%.3fms(wall) core_limited≈%.3fcpu·ms — %s\n",
		bal.WindowMs, bal.CPUCount, bal.NominalCapacityMs, bal.DeliveredComputeMs, bal.SupplyRatio, bal.LowFrequencyLossMs, bal.IdleMismatchMs, bal.CoreLimitedMs, sanitizeForBanner(bal.Summary))
	fmt.Fprintf(b, "- compute_supply_balance_caliber=%s\n", traceComputeSupplyEstimateCaliber)
	for _, per := range bal.PerCPU {
		fmt.Fprintf(b, "- compute_supply_balance_cpu cpu=%d core_class=%s running=%.3fcpu·ms delivered=%.3fcpu·ms low_freq_loss=%.3fcpu·ms max_freq=%dkHz freq_known=%t\n",
			per.CPU, sanitizeForBanner(per.CoreClass), per.RunningMs, per.DeliveredComputeMs, per.LowFrequencyLossMs, per.MaxFrequencyKHz, per.FrequencyKnown)
		if per.FrequencyCoverageKnown {
			fmt.Fprintf(b, "- compute_supply_frequency_coverage cpu=%d known_running_ms=%g unknown_running_ms=%g (governing samples only; nearest-following estimates remain unmeasured)\n", per.CPU, per.FrequencyKnownRunningMs, per.FrequencyUnknownRunningMs)
		}
	}
	for _, caveat := range bal.Caveats {
		fmt.Fprintf(b, "- compute_supply_balance_caveat=%s\n", sanitizeForBanner(caveat))
	}
}

// writeTraceClusterFrequencyCeilings renders the CFC (§7.10 VS-2c) window
// ceilings snapshot as ONE soft display line beside the compute-supply
// stanza (F2(a) — the snapshot's only display consumer): the deduped
// per-cluster "fastest this cluster could go in this window" with its VS-2b
// ladder provenance (limit = cpufreq policy ceiling, observed = highest
// governing cpu_frequency sample). Soft display only — no gate reads it —
// and the line is omitted entirely when the window minted no ceiling. Gated
// to view=window_stats with the other CMP-8/CMP-10 stanzas (width cliff).
func writeTraceClusterFrequencyCeilings(b *strings.Builder, ceilings []tracequery.ClusterFrequencyCeiling) {
	if len(ceilings) == 0 {
		return
	}
	// Engine order is small → middle → big → unclassified; the display leads
	// with the reference (big) cluster and keeps the unclassified pool last.
	parts := make([]string, 0, len(ceilings))
	var unclassified []string
	for i := len(ceilings) - 1; i >= 0; i-- {
		c := ceilings[i]
		if c.CoreClass == "" {
			unclassified = append(unclassified, fmt.Sprintf("unclassified=%.1fGHz(%s)", float64(c.FmaxKHz)/1e6, c.Source))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%.1fGHz(%s)", c.CoreClass, float64(c.FmaxKHz)/1e6, c.Source))
	}
	parts = append(parts, unclassified...)
	fmt.Fprintf(b, "- cluster_frequency_ceilings %s\n", sanitizeForBanner(strings.Join(parts, " ")))
}

func writeTraceProcessCPULoad(b *strings.Builder, item tracequery.ProcessCPULoadSummary) {
	fmt.Fprintf(b, "- process_cpu_load process=%s threads=%d running=%.3fms runnable=%.3fms high_prio_running=%.3fms system_or_kernel_running=%.3fms top_thread=%s top_thread_ms=%.3fms cpus=%s core_classes=%s lines=%d-%d — %s\n",
		traceThreadLabel(item.Process),
		item.ThreadCount,
		item.RunningMs,
		item.RunnableWaitMs,
		item.HighPriorityRunningMs,
		item.SystemOrKernelRunningMs,
		traceThreadLabel(item.TopThread),
		item.TopThreadMs,
		traceIntList(item.CPUs),
		sanitizeForBanner(strings.Join(item.CoreClasses, ",")),
		item.LineStart,
		item.LineEnd,
		sanitizeForBanner(item.Summary),
	)
}

func traceIntList(in []int) string {
	if len(in) == 0 {
		return ""
	}
	parts := make([]string, 0, len(in))
	for _, v := range in {
		parts = append(parts, strconv.Itoa(v))
	}
	return strings.Join(parts, ",")
}

func traceOffsetRange(minOffset, maxOffset int64) string {
	if minOffset == 0 && maxOffset == 0 {
		return "unknown"
	}
	return fmt.Sprintf("%d..%d", minOffset, maxOffset)
}

func writeTracePluginSummary(b *strings.Builder, item tracequery.TracePluginSummary) {
	fmt.Fprintf(b, "- plugin_event kind=%s domain=%s event=%s metric=%s value=%s category=%s thread=%s count=%d line=%d example=%s\n",
		sanitizeForBanner(item.Kind),
		sanitizeForBanner(item.Domain),
		sanitizeForBanner(item.EventName),
		sanitizeForBanner(item.Metric),
		sanitizeForBanner(item.Value),
		sanitizeForBanner(item.Category),
		traceThreadLabel(item.Thread),
		item.Count,
		item.Line,
		sanitizeForBanner(item.Example),
	)
}

// writeTraceCPUFrequencyCensus renders the RFC #71 (§8.2 c4) pre-truncation
// frequency tier ladder next to the truncated Events face. Two short rows:
// the census header (counts, cpu set, distinct tiers, range boundary) and the
// exhaustive ascending khz×rows listing (shared formatter with the evidence
// fact — single home). Only present when the display cap actually hid
// matched cpu_frequency rows.
func writeTraceCPUFrequencyCensus(b *strings.Builder, census *tracequery.CPUFrequencyCensus) {
	if census == nil {
		return
	}
	limitRows := ""
	if census.FrequencyLimitRows > 0 {
		limitRows = fmt.Sprintf(" limit_rows=%d", census.FrequencyLimitRows)
	}
	fmt.Fprintf(b, "- cpu_frequency_census(频点普查) matched_rows=%d displayed_rows=%d%s cpus=%s distinct_khz=%d range=%d..%dkHz lines=%d-%d — census aggregated over ALL matched cpu_frequency rows in the queried window BEFORE the chronological display truncation; the tier ladder below is exhaustive for this window even though the row list above is not\n",
		census.MatchedFrequencyRows,
		census.DisplayedFrequencyRows,
		limitRows,
		traceIntList(census.CPUs),
		len(census.Tiers),
		census.MinKHz,
		census.MaxKHz,
		census.LineStart,
		census.LineEnd,
	)
	fmt.Fprintf(b, "- cpu_frequency_census_tiers khz×rows=%s\n",
		tracequery.FormatCPUFrequencyCensusTiers(census.Tiers, 24))
}

// writeTraceVsyncGeneratorCensus renders the SA-F2 (DISPATCH-IND 批4,
// 2026-07-14) vsync/frame-pacing generator census: one row per generator
// thread with its event/wakeup counts and the authoritative period parsed
// from the generator's own period print, plus a fixed caliber sentence
// distinguishing the signal period from consumer callback spacing (the tieba
// witness misread two Choreographer callbacks 124.14ms apart as the period
// while the generator's print said 16.55ms).
func writeTraceVsyncGeneratorCensus(b *strings.Builder, census *tracequery.VsyncGeneratorCensus) {
	if census == nil || len(census.Threads) == 0 {
		return
	}
	scope := "over ALL events in the queried window"
	if census.Caliber == tracequery.VsyncGeneratorCensusCaliberMatched {
		scope = "over ALL pattern-matched rows in the queried window BEFORE the chronological display truncation (thread/pid filters not applied — the generator usually lives outside the queried thread's process)"
	}
	fmt.Fprintf(b, "- vsync_generator_census(VSync/帧节拍发生器普查) generators=%d — census %s; a generator's own period print states the signal period; consumer callback spacing (e.g. Choreographer#onVsync intervals) measures frame pacing and may span skipped frames, so do not report it as the vsync period\n",
		len(census.Threads), scope)
	for _, t := range census.Threads {
		periods := ""
		if len(t.Periods) > 0 {
			periods = " " + sanitizeForBanner(tracequery.FormatVsyncGeneratorPeriods(t.Periods))
		} else if t.PeriodPrintRows == 0 {
			periods = " period_print=none(该发生器在此范围未见周期打印)"
		}
		fmt.Fprintf(b, "- vsync_generator_census_thread %s events=%d trace_marks=%d woken=%d period_prints=%d%s identified_by=%s first=%.6f last=%.6f lines=%d-%d\n",
			traceThreadLabel(t.Thread), t.EventCount, t.TraceMarkCount, t.WokenCount, t.PeriodPrintRows,
			periods, sanitizeForBanner(t.IdentifiedBy), t.FirstTs, t.LastTs, t.FirstLine, t.LastLine)
	}
}

func traceFrequencyResidencySummary(items []tracequery.CPUFrequencyResidency) string {
	if len(items) == 0 {
		return ""
	}
	var parts []string
	for i, item := range items {
		if i >= 4 {
			parts = append(parts, fmt.Sprintf("+%d", len(items)-i))
			break
		}
		parts = append(parts, fmt.Sprintf("%dkHz/%.3fms", item.Frequency, item.DurationMs))
	}
	out := " freq_residency=" + strings.Join(parts, ",")
	if len(items) > 4 {
		// RFC #71 (§8.2 c4): the "+N" fold hides N chronological residency
		// SEGMENTS — on the c4 window the 807000kHz tier lived entirely
		// inside "+26", so the folded line silently misstated the per-cpu
		// ladder boundary. Append the distinct-tier census (count + min..max)
		// computed over the FULL segment list; unfolded lines (≤4 segments)
		// stay byte-identical.
		distinct := map[int64]bool{}
		var minKHz, maxKHz int64
		for _, item := range items {
			if item.Frequency <= 0 {
				continue
			}
			distinct[item.Frequency] = true
			if minKHz == 0 || item.Frequency < minKHz {
				minKHz = item.Frequency
			}
			if item.Frequency > maxKHz {
				maxKHz = item.Frequency
			}
		}
		if len(distinct) > 0 {
			out += fmt.Sprintf(" distinct_khz=%d range=%d..%dkHz", len(distinct), minKHz, maxKHz)
		}
	}
	return out
}

func tracePriorityDetail(td tracequery.ThreadDuration) string {
	if td.Priority <= 0 {
		return ""
	}
	if strings.TrimSpace(td.PriorityClass) == "" {
		return fmt.Sprintf("prio=%d", td.Priority)
	}
	return fmt.Sprintf("prio=%d/%s", td.Priority, td.PriorityClass)
}

func traceEventProvenanceDetail(ev tracequery.EventView) string {
	if strings.TrimSpace(ev.SourcePath) == "" || ev.LocalLine <= 0 {
		return ""
	}
	parts := []string{
		"source=" + filepath.Base(ev.SourcePath),
		fmt.Sprintf("local_line=%d", ev.LocalLine),
	}
	if strings.TrimSpace(ev.TimeDomain) != "" {
		parts = append(parts, "time_domain="+sanitizeForBanner(ev.TimeDomain))
	}
	if ev.SourceTs != 0 && (ev.ClockAligned || ev.SourceTs != ev.Ts) {
		parts = append(parts, fmt.Sprintf("source_ts=%.6f", ev.SourceTs))
	}
	if ev.ClockAligned {
		parts = append(parts, "clock_aligned=true")
	}
	if ev.RawUnavailableReason != "" {
		parts = append(parts, "raw_unavailable="+sanitizeForBanner(ev.RawUnavailableReason))
	}
	return " " + strings.Join(parts, " ")
}

func traceEvidenceFactProvenanceDetail(fact tracequery.EvidenceFact) string {
	if len(fact.SourceSpans) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fact.SourceSpans))
	for _, span := range fact.SourceSpans {
		end := span.LocalLineEnd
		if end <= 0 {
			end = span.LocalLineStart
		}
		location := fmt.Sprintf("%s:%d", filepath.Base(span.SourcePath), span.LocalLineStart)
		if end != span.LocalLineStart {
			location += fmt.Sprintf("-%d", end)
		}
		if span.TimeDomain != "" {
			location += "@" + sanitizeForBanner(span.TimeDomain)
		}
		parts = append(parts, location)
	}
	return " sources=" + strings.Join(parts, ",")
}

func traceEventPriorityDetail(ev tracequery.EventView) string {
	var parts []string
	if ev.PrevPrio > 0 {
		parts = append(parts, traceEventPrioField("prev_prio", ev.PrevPrio, ev.PrevPrioClass))
	}
	if ev.NextPrio > 0 {
		parts = append(parts, traceEventPrioField("next_prio", ev.NextPrio, ev.NextPrioClass))
	}
	if ev.WakeePrio > 0 {
		parts = append(parts, traceEventPrioField("wakee_prio", ev.WakeePrio, ev.WakeePrioClass))
	}
	if ev.WakeePrioSource != "" {
		parts = append(parts, "wakee_prio_source="+sanitizeForBanner(ev.WakeePrioSource))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func traceEventSchedulerDetail(ev tracequery.EventView) string {
	var parts []string
	if ev.NextInfo != "" {
		parts = append(parts, "next_info="+ev.NextInfo)
	}
	if ev.CGroup != "" {
		parts = append(parts, "cgroup="+ev.CGroup)
	}
	if ev.NextInfoAffinity != "" {
		// AUD-05(2) (§14.6, 2026-07-25): the numeric fields are Known-gated —
		// a malformed token renders nothing instead of a pseudo-measured 0;
		// well-formed payloads keep every byte (all Knowns true). V1
		// (2026-07-26): the boost-lane claim below is ices_boost only —
		// the lying restricted token retired with the legacy fill.
		detail := "next_info_affinity=" + sanitizeForBanner(ev.NextInfoAffinity) +
			" allowed_cpus=" + traceIntList(ev.NextInfoAllowedCPUs)
		rich := ev.NextInfoRich()
		if rich.NextInfoLoadKnown {
			detail += fmt.Sprintf(" load=%d", ev.NextInfoLoad)
		}
		if rich.NextInfoGroupKnown {
			detail += fmt.Sprintf(" group=%d", ev.NextInfoGroup)
		}
		if rich.NextInfoExpelKnown {
			detail += fmt.Sprintf(" expel=%d", ev.NextInfoExpel)
		}
		parts = append(parts, detail)
		// NEXTINFO P1 (客户语义文档, 2026-07-25): the closed-set words —
		// field 3 is ices_boost (前台加速), sched_group/smt_expel/cgroup_id
		// speak their kernel meanings; Known-gated so a malformed token
		// renders nothing instead of a fake 0-meaning.
		if rich.NextInfoBoostKnown {
			parts = append(parts, fmt.Sprintf("ices_boost=%t", rich.NextInfoBoost))
		}
		if rich.NextInfoGroupKnown {
			parts = append(parts, "sched_group="+tracequery.NextInfoSchedGroupWord(int(ev.NextInfoGroup), true))
		}
		if rich.NextInfoExpelKnown {
			parts = append(parts, "smt_expel="+tracequery.NextInfoSMTExpelWord(int(ev.NextInfoExpel), true))
		}
		if rich.NextInfoCGIDKnown {
			parts = append(parts, "cgroup_name="+tracequery.NextInfoSPCGroupName(int(ev.NextInfoCGID), true))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func traceEventResourceDetail(ev tracequery.EventView) string {
	var parts []string
	if ev.FrequencyMin > 0 || ev.FrequencyMax > 0 {
		parts = append(parts, fmt.Sprintf("freq_limit=%d..%dkHz", ev.FrequencyMin, ev.FrequencyMax))
	}
	if blk := ev.BlockIOFields; blk != nil {
		if blk.Error != "" {
			parts = append(parts, "block_error="+blk.Error)
		}
		if blk.SrcDev != "" {
			parts = append(parts, fmt.Sprintf("block_src=%s/%d", sanitizeForBanner(blk.SrcDev), blk.SrcSector))
		}
	}
	if ev.SubsystemKind != "" {
		parts = append(parts, "subsystem="+ev.SubsystemKind)
	}
	if ff := ev.FileFields; ff != nil && (ff.Ino != "" || ff.Dev != "" || ff.Entry != "") {
		parts = append(parts, fmt.Sprintf("file_io dev=%s inode=%s name=%s op=%s offset=%d len=%d ret=%d",
			sanitizeForBanner(ff.Dev),
			sanitizeForBanner(ff.Ino),
			sanitizeForBanner(ff.Entry),
			sanitizeForBanner(ff.RW),
			ff.Offset,
			ff.Len,
			ff.Ret))
	}
	if pl := ev.PluginFields; pl != nil {
		if pl.SpanTrack != "" {
			parts = append(parts, "span_track="+sanitizeForBanner(pl.SpanTrack))
		}
		if pl.EventName != "" {
			parts = append(parts, "plugin_event="+sanitizeForBanner(pl.EventName))
		}
		if pl.Metric != "" || pl.Value != "" {
			parts = append(parts, fmt.Sprintf("metric=%s value=%s", sanitizeForBanner(pl.Metric), sanitizeForBanner(pl.Value)))
		}
	}
	if ev.Type == tracequery.EventPerfSample {
		pf := ev.PerfFields
		if pf == nil {
			pf = &tracequery.PerfFields{}
		}
		parts = append(parts, fmt.Sprintf("perf_sample pid=%d tid=%d sample_weight=%d event=%s symbol=%s dso=%s source=%s sample_kind=%s symbolization_status=%s cpu_known=%s clock=%s clock_confidence=%s callchain_status=%s callchain=%s",
			pf.PID,
			pf.TID,
			pf.Period,
			sanitizeForBanner(pf.EventName),
			sanitizeForBanner(pf.Symbol),
			sanitizeForBanner(pf.DSO),
			sanitizeForBanner(pf.Source),
			sanitizeForBanner(pf.SampleKind),
			sanitizeForBanner(pf.SymbolizationStatus),
			traceQueryBoolPtrBanner(pf.CPUKnown),
			sanitizeForBanner(pf.Clock),
			sanitizeForBanner(pf.ClockConfidence),
			sanitizeForBanner(pf.CallchainStatus),
			sanitizeForBanner(pf.Callchain)))
	}
	cf := ev.ConstraintFields
	if ev.Type == tracequery.EventCPUConstraint || (cf != nil && (cf.Kind != "" || cf.CPUSetName != "" || len(cf.Allowed) > 0)) {
		if cf == nil {
			cf = &tracequery.ConstraintFields{}
		}
		parts = append(parts, fmt.Sprintf("cpu_constraint target=%s-%d kind=%s allowed_cpus=%s cpuset=%s policy=%s observed_cpu=%d orig_cpu=%d dest_cpu=%d",
			sanitizeForBanner(cf.Comm),
			cf.PID,
			sanitizeForBanner(firstNonEmptyTraceString(cf.Kind, ev.Name)),
			traceIntList(cf.Allowed),
			sanitizeForBanner(cf.CPUSetName),
			sanitizeForBanner(cf.Policy),
			cf.CPU,
			cf.OrigCPU,
			cf.DestCPU))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func traceQueryPerfSampleRawForModel(raw string) string {
	raw = strings.ReplaceAll(raw, " period=", " sample_weight=")
	raw = strings.ReplaceAll(raw, " sample_period=", " sample_weight=")
	raw = strings.ReplaceAll(raw, " event_count=", " sample_weight=")
	return raw
}

func traceEventPrioField(name string, prio int, class string) string {
	if strings.TrimSpace(class) == "" {
		return fmt.Sprintf("%s=%d", name, prio)
	}
	return fmt.Sprintf("%s=%d/%s", name, prio, class)
}

func traceThreadDurationLocation(td tracequery.ThreadDuration) string {
	parts := []string{"cpu=" + traceCPUOrUnknown(td.CPU)}
	if td.CoreClass != "" {
		parts = append(parts, "core_class="+td.CoreClass)
	}
	if td.Frequency > 0 {
		parts = append(parts, fmt.Sprintf("freq=%dkHz", td.Frequency))
	}
	return " " + strings.Join(parts, " ")
}

func contextFromBus(ctx *types.BusContext) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx.Context()
}

func traceQueryIndexContext(ctx *types.BusContext) context.Context {
	queryCtx := contextFromBus(ctx)
	if ctx != nil && ctx.Mutable != nil && (ctx.PipelineStage == types.StageExplore || ctx.Mutable.SystemTraceSupplementInProgress()) {
		// Supplement views still compute their own results. Only the index
		// builder can reuse a validated window or event-limit failure.
		return tracequery.UseIndexLimitMemo(queryCtx)
	}
	return queryCtx
}

func ctxWorkDir(ctx *types.BusContext) string {
	if ctx == nil {
		return ""
	}
	return ctx.WorkDir
}

func firstNonEmptyTraceString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func floatBannerValue(v float64) string {
	if v == 0 {
		return ""
	}
	return fmt.Sprintf("%.6f", v)
}

func traceSecondBannerValue(v TraceSecond, view string) string {
	if view == "event_search" && v.Set() {
		// The legacy parameter banner uses six decimals. Keep the exact
		// input beside any rounded field, never as an applied scan bound.
		display := fmt.Sprintf("%.6f", v.Seconds())
		if exact := traceQueryDisplaySeconds(v.Seconds()); exact != display {
			return display + " (rounded; exact_input_seconds=" + exact + ")"
		}
		return display
	}
	if !v.Set() || v.Seconds() == 0 {
		return ""
	}
	return fmt.Sprintf("%.6f", v.Seconds())
}

func traceQueryIndexDiagnostic(result tracequery.Result) string {
	if result.EventCount > 0 {
		return ""
	}
	if result.IndexWindowed {
		return "zero_events_in_selected_index_window; ftrace-compatible text is supported, so verify time_start/time_end/line_start/line_end and timestamp units before concluding parser incompatibility"
	}
	if result.ScannedLineCount > 0 && result.UnparsedLineCount >= result.ScannedLineCount {
		return "zero_events_all_scanned_lines_unparsed; input may be non-ftrace text, converted incorrectly, compressed/binary, or need a converter/parser adapter"
	}
	return "zero_events_in_trace_index; verify the file contains ftrace-compatible timestamped rows or pass a converted systrace/ftrace text artifact"
}

func traceThreadLabel(t tracequery.ThreadRef) string {
	return types.RuntimeWakeupThreadLabel(types.RuntimeWakeupThread(t))
}

// traceQueryFrameLaneIdentity keeps every scheduler identity axis explicit.
// ThreadRef.PID is the exact TID selector in tracequery; it must never be
// displayed in a position a model can mistake for the ftrace header CPU.
func traceQueryFrameLaneIdentity(t tracequery.ThreadRef, cpu int, cpuKnown bool, cpuStatus string) string {
	cpuValue := "unavailable"
	if cpuKnown && strings.TrimSpace(cpuStatus) != tracequery.TraceMarkCPUStatusUnavailable {
		cpuValue = strconv.Itoa(cpu)
	}
	return fmt.Sprintf("comm=%q tid=%d tgid=%d cpu=%s", sanitizeForBanner(t.Comm), t.PID, t.TGID, cpuValue)
}

func traceThreadLabels(threads []tracequery.ThreadRef) string {
	if len(threads) == 0 {
		return "[]"
	}
	labels := make([]string, 0, len(threads))
	for _, thread := range threads {
		labels = append(labels, traceThreadLabel(thread))
	}
	return "[" + strings.Join(labels, ",") + "]"
}

func traceQueryThreadCandidateRoster(threads []tracequery.ThreadRef) string {
	if len(threads) == 0 {
		return "none_in_selected_window"
	}
	return traceThreadLabels(threads)
}

func traceQueryFrameRole(authority *tracequery.FrameRoleAuthority) string {
	if authority == nil {
		return ""
	}
	return sanitizeForBanner(authority.Role)
}

func traceQueryFrameRoleKind(authority *tracequery.FrameRoleAuthority) string {
	if authority == nil {
		return "unavailable"
	}
	return sanitizeForBanner(authority.Kind)
}

func traceQueryFrameRoleSource(authority *tracequery.FrameRoleAuthority) string {
	if authority == nil {
		return "unavailable"
	}
	return sanitizeForBanner(authority.Source)
}

func traceQueryFrameRoleConfidence(authority *tracequery.FrameRoleAuthority) string {
	if authority == nil {
		return ""
	}
	return fmt.Sprintf("%.2f", authority.Confidence)
}

func traceQueryFrameRoleAuthorityFields(authority *tracequery.FrameRoleAuthority) (kind, source string, confidence float64) {
	if authority == nil {
		return "unavailable", "unavailable", 0
	}
	return sanitizeForBanner(authority.Kind), sanitizeForBanner(authority.Source), authority.Confidence
}

func traceThreadLabelOptional(t tracequery.ThreadRef) string {
	if t.PID <= 0 && strings.TrimSpace(t.Comm) == "" {
		return ""
	}
	return traceThreadLabel(t)
}

// traceQueryPerfThreadIdentityLabel is the display face for the perf lane's
// typed hard identity. The hard key is (tid,generation); comm is display-only
// and may change inside one generation. Keeping @gN on the visible label lets
// users distinguish TID reuse without teaching the model to group by comm.
func traceQueryPerfThreadIdentityLabel(identity tracequery.PerfThreadIdentity) string {
	comm := traceQueryPerfIdentityToken(identity.DisplayComm)
	var label string
	switch {
	case comm != "" && identity.TID > 0:
		label = fmt.Sprintf("%s-%d", comm, identity.TID)
	case comm != "":
		label = comm
	case identity.TID > 0:
		label = fmt.Sprintf("tid=%d", identity.TID)
	default:
		label = "unknown-thread"
	}
	return fmt.Sprintf("%s@g%d", label, identity.Generation)
}

const traceQueryPerfIdentityTokenMaxBytes = 64
const traceQueryPerfIdentityProjectionCap = 8

// traceQueryPerfIdentityToken renders display-only comm metadata inside the
// compact identity grammar. Separators used by the surrounding key/value and
// roster syntax are escaped to '_' so a hostile or unusual comm cannot invent
// another field or another identity. The byte cap always lands on a rune
// boundary.
func traceQueryPerfIdentityToken(value string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range strings.TrimSpace(value) {
		unsafe := unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(",;|=@[](){}:", r)
		if unsafe {
			if !lastUnderscore {
				b.WriteByte('_')
				lastUnderscore = true
			}
			continue
		}
		b.WriteRune(r)
		lastUnderscore = false
	}
	token := strings.Trim(b.String(), "_")
	if len(token) > traceQueryPerfIdentityTokenMaxBytes {
		token = types.CutPrefixRuneSafe(token, traceQueryPerfIdentityTokenMaxBytes)
		token = strings.TrimRight(token, "_")
	}
	return token
}

func traceQueryPerfIdentityCountFields(total, visible int) string {
	if visible < 0 {
		visible = 0
	}
	observed := visible
	projected := observed
	if projected > traceQueryPerfIdentityProjectionCap {
		projected = traceQueryPerfIdentityProjectionCap
	}
	if total <= 0 {
		if observed == 0 {
			return ""
		}
		return fmt.Sprintf(" thread_identity_count_at_least=%d thread_identity_count_exact=false thread_identities_omitted=unknown", observed)
	}
	if total < observed {
		return fmt.Sprintf(" reported_thread_identity_count=%d thread_identity_count_at_least=%d thread_identity_count_exact=false thread_identity_count_inconsistent=true thread_identities_omitted=unknown", total, observed)
	}
	return fmt.Sprintf(" thread_identity_count=%d thread_identities_omitted=%d", total, total-projected)
}

func traceQueryPerfIdentityCountFieldsWithCoverage(total, visible int, exact *bool, unknownSamples int) string {
	if exact != nil && *exact && unknownSamples <= 0 {
		return traceQueryPerfIdentityCountFields(total, visible)
	}
	if visible < 0 {
		visible = 0
	}
	lowerBound := total
	if lowerBound < visible {
		lowerBound = visible
	}
	if lowerBound < 0 {
		lowerBound = 0
	}
	fields := fmt.Sprintf(" thread_identity_count_at_least=%d thread_identity_count_exact=false", lowerBound)
	if unknownSamples > 0 {
		fields += fmt.Sprintf(" thread_identity_unknown_sample_count=%d", unknownSamples)
	}
	if exact != nil && *exact && unknownSamples > 0 {
		fields += " thread_identity_coverage_inconsistent=true"
	}
	return fields + " thread_identities_omitted=unknown"
}

func traceQueryPerfThreadSummaryLabel(summary tracequery.PerfThreadSummary) string {
	if summary.Identity != nil {
		return traceQueryPerfThreadIdentityLabel(*summary.Identity)
	}
	return traceThreadLabel(summary.Thread)
}

func traceQueryPerfIdentityLabelsOrLegacy(identities []tracequery.PerfThreadIdentity, legacy []tracequery.ThreadRef) string {
	if len(identities) == 0 {
		return traceThreadLabels(legacy)
	}
	visible := identities
	if len(visible) > traceQueryPerfIdentityProjectionCap {
		visible = visible[:traceQueryPerfIdentityProjectionCap]
	}
	labels := make([]string, 0, len(visible))
	for _, identity := range visible {
		labels = append(labels, traceQueryPerfThreadIdentityLabel(identity))
	}
	return "[" + strings.Join(labels, ",") + "]"
}

func writeTracePerfThreadIdentityDetail(b *strings.Builder, indent, label string, identity *tracequery.PerfThreadIdentity) {
	if b == nil || identity == nil {
		return
	}
	aliases := identity.CommAliases
	visible := aliases
	if len(visible) > traceQueryPerfIdentityProjectionCap {
		visible = visible[:traceQueryPerfIdentityProjectionCap]
	}
	cleanAliases := make([]string, 0, len(visible))
	for _, alias := range visible {
		cleanAliases = append(cleanAliases, traceQueryPerfIdentityToken(alias))
	}
	fmt.Fprintf(b, "%s%s=%s tid=%d tgid=%d generation=%d",
		indent,
		label,
		traceQueryPerfThreadIdentityLabel(*identity),
		identity.TID,
		identity.TGID,
		identity.Generation,
	)
	aliasCount := identity.CommAliasCount
	switch {
	case identity.CommAliasesTruncated:
		lowerBound := identity.CommAliasCountAtLeast
		if lowerBound < len(aliases) {
			lowerBound = len(aliases)
		}
		fmt.Fprintf(b, " comm_alias_count_at_least=%d comm_alias_count_exact=false comm_aliases_truncated=true comm_aliases=[%s]", lowerBound, strings.Join(cleanAliases, ","))
		if lowerBound > len(visible) {
			fmt.Fprintf(b, " comm_aliases_omitted_at_least=%d", lowerBound-len(visible))
		}
	case aliasCount == 0 && len(aliases) > 0:
		// Additive old producers may publish the visible alias roster before
		// the exact-count field. The roster proves only a lower bound: treating
		// len(roster) as exact would silently erase aliases outside the
		// projection.
		fmt.Fprintf(b, " comm_alias_count_at_least=%d comm_alias_count_exact=false comm_aliases=[%s] comm_aliases_omitted=unknown", len(aliases), strings.Join(cleanAliases, ","))
	case aliasCount < len(aliases):
		fmt.Fprintf(b, " reported_comm_alias_count=%d comm_alias_count_at_least=%d comm_alias_count_exact=false comm_alias_count_inconsistent=true comm_aliases=[%s] comm_aliases_omitted=unknown", aliasCount, len(aliases), strings.Join(cleanAliases, ","))
	default:
		fmt.Fprintf(b, " comm_alias_count=%d comm_aliases=[%s]", aliasCount, strings.Join(cleanAliases, ","))
		if aliasCount > len(visible) {
			fmt.Fprintf(b, " comm_aliases_omitted=%d", aliasCount-len(visible))
		}
	}
	b.WriteString("\n")
}

func writeTracePerfIdentityDetails(b *strings.Builder, indent, label string, identities []tracequery.PerfThreadIdentity, total int) {
	exact := true
	writeTracePerfIdentityDetailsWithCoverage(b, indent, label, identities, total, &exact, 0)
}

func writeTracePerfIdentityDetailsWithCoverage(b *strings.Builder, indent, label string, identities []tracequery.PerfThreadIdentity, total int, exact *bool, unknownSamples int) {
	if b == nil {
		return
	}
	if total <= 0 && len(identities) == 0 && unknownSamples <= 0 {
		return
	}
	limit := len(identities)
	if limit > traceQueryPerfIdentityProjectionCap {
		limit = traceQueryPerfIdentityProjectionCap
	}
	for i := 0; i < limit; i++ {
		identity := identities[i]
		writeTracePerfThreadIdentityDetail(b, indent, label, &identity)
	}
	if exact == nil || !*exact || unknownSamples > 0 {
		lowerBound := total
		if lowerBound < len(identities) {
			lowerBound = len(identities)
		}
		fmt.Fprintf(b, "%s%s_count_at_least=%d %s_count_exact=false", indent, label, lowerBound, label)
		if unknownSamples > 0 {
			fmt.Fprintf(b, " %s_unknown_sample_count=%d", label, unknownSamples)
		}
		if exact != nil && *exact && unknownSamples > 0 {
			fmt.Fprintf(b, " %s_coverage_inconsistent=true", label)
		}
		fmt.Fprintf(b, " %s_omitted=unknown see=payload_ref\n", label)
		return
	}
	switch {
	case total <= 0:
		fmt.Fprintf(b, "%s%s_count_at_least=%d %s_count_exact=false %s_omitted=unknown see=payload_ref\n", indent, label, len(identities), label, label)
	case total < len(identities):
		fmt.Fprintf(b, "%s%s_reported_count=%d %s_count_at_least=%d %s_count_exact=false %s_count_inconsistent=true %s_omitted=unknown see=payload_ref\n", indent, label, total, label, len(identities), label, label, label)
	case total > limit:
		fmt.Fprintf(b, "%s%s_omitted=%d see=payload_ref\n", indent, label, total-limit)
	}
}

func writeTracePerfContextIdentityDetails(b *strings.Builder, indent, label string, ctx *tracequery.PerfContext) {
	if b == nil || ctx == nil {
		return
	}
	type identityKey struct {
		tid        int
		generation int
	}
	seen := make(map[identityKey]struct{})
	identities := make([]tracequery.PerfThreadIdentity, 0, ctx.ThreadIdentityCount)
	appendIdentity := func(identity tracequery.PerfThreadIdentity) {
		key := identityKey{tid: identity.TID, generation: identity.Generation}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		identities = append(identities, identity)
	}
	for _, cohort := range traceQueryPerfCohorts(ctx) {
		for _, summary := range cohort.TopThreads {
			if summary.Identity != nil {
				appendIdentity(*summary.Identity)
			}
		}
		for _, hotspots := range [][]tracequery.PerfHotspot{cohort.TopSymbols, cohort.TopDSO, cohort.TopCallchains, cohort.TopEvents} {
			for _, hotspot := range hotspots {
				for _, identity := range hotspot.ThreadIdentities {
					appendIdentity(identity)
				}
			}
		}
	}
	writeTracePerfIdentityDetailsWithCoverage(b, indent, label, identities, ctx.ThreadIdentityCount, ctx.ThreadIdentityCountExact, ctx.ThreadIdentityUnknownSampleCount)
}

func traceQueryPerfContextVisibleIdentityCount(ctx *tracequery.PerfContext) int {
	if ctx == nil {
		return 0
	}
	type identityKey struct {
		tid        int
		generation int
	}
	seen := make(map[identityKey]struct{})
	for _, cohort := range traceQueryPerfCohorts(ctx) {
		for _, summary := range cohort.TopThreads {
			if summary.Identity != nil {
				seen[identityKey{tid: summary.Identity.TID, generation: summary.Identity.Generation}] = struct{}{}
			}
		}
		for _, hotspots := range [][]tracequery.PerfHotspot{cohort.TopSymbols, cohort.TopDSO, cohort.TopCallchains, cohort.TopEvents} {
			for _, hotspot := range hotspots {
				for _, identity := range hotspot.ThreadIdentities {
					seen[identityKey{tid: identity.TID, generation: identity.Generation}] = struct{}{}
				}
			}
		}
	}
	return len(seen)
}

func writeTracePerfTimelineIdentityDetails(b *strings.Builder, buckets []tracequery.PerfTimelineBucket) {
	if b == nil || len(buckets) == 0 {
		return
	}
	type identityKey struct {
		tid        int
		generation int
	}
	seen := make(map[identityKey]struct{})
	var identities []tracequery.PerfThreadIdentity
	hasTypedProjection := false
	projectionIncomplete := false
	hasLegacyOnlyProjection := false
	globalCountLowerBound := 0
	unknownSampleCount := 0
	for _, bucket := range buckets {
		observed := len(bucket.ThreadIdentities)
		bucketHasIdentitySurface := observed > 0 || bucket.ThreadIdentityCount > 0 || len(bucket.Threads) > 0 || bucket.SampleCount > 0 || bucket.Period > 0
		if observed > 0 || bucket.ThreadIdentityCount > 0 {
			hasTypedProjection = true
		}
		if bucket.ThreadIdentityCount > globalCountLowerBound {
			globalCountLowerBound = bucket.ThreadIdentityCount
		}
		unknownSampleCount += bucket.ThreadIdentityUnknownSampleCount
		if bucket.ThreadIdentityUnknownSampleCount > 0 {
			projectionIncomplete = true
		}
		// nil is an old/unknown producer, not proof of complete coverage. Only
		// a new producer's explicit true witness may support an exact global
		// union; false and nil both fail closed. A genuinely empty synthetic
		// bucket remains neutral.
		if bucketHasIdentitySurface && (bucket.ThreadIdentityCountExact == nil || !*bucket.ThreadIdentityCountExact) {
			projectionIncomplete = true
		}
		if observed > 0 && bucket.ThreadIdentityCount != observed {
			projectionIncomplete = true
		}
		if observed == 0 && bucket.ThreadIdentityCount > 0 {
			projectionIncomplete = true
		}
		if observed == 0 && bucket.ThreadIdentityCount == 0 && len(bucket.Threads) > 0 {
			hasLegacyOnlyProjection = true
			if len(bucket.Threads) > globalCountLowerBound {
				globalCountLowerBound = len(bucket.Threads)
			}
		}
		// A non-empty anonymous/locally-withdrawn bucket proves that the typed
		// roster union is incomplete even when both typed count fields are zero.
		// Empty timeline buckets remain neutral: only actual sample weight/count
		// carries this lower-bound signal.
		if observed == 0 && bucket.ThreadIdentityCount == 0 && (bucket.SampleCount > 0 || bucket.Period > 0) {
			projectionIncomplete = true
		}
		for _, identity := range bucket.ThreadIdentities {
			key := identityKey{tid: identity.TID, generation: identity.Generation}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			identities = append(identities, identity)
		}
	}
	if !hasTypedProjection {
		return
	}
	// A mixed rollout can leave some buckets with only the legacy comm/TID
	// roster. Those entries have no generation key, so they cannot be safely
	// deduplicated into the typed global union.
	if hasLegacyOnlyProjection {
		projectionIncomplete = true
	}
	if len(identities) > globalCountLowerBound {
		globalCountLowerBound = len(identities)
	}
	projected := len(identities)
	if projected > traceQueryPerfIdentityProjectionCap {
		projected = traceQueryPerfIdentityProjectionCap
	}
	if projectionIncomplete {
		for i := 0; i < projected; i++ {
			identity := identities[i]
			writeTracePerfThreadIdentityDetail(b, "  ", "perf_timeline_thread_identity_visible_projection", &identity)
		}
		omittedAtLeast := globalCountLowerBound - projected
		if omittedAtLeast < 0 {
			omittedAtLeast = 0
		}
		fmt.Fprintf(b, "  perf_timeline_thread_identity_visible_projection_count=%d global_thread_identity_count_at_least=%d global_thread_identity_count_exact=false", len(identities), globalCountLowerBound)
		if unknownSampleCount > 0 {
			fmt.Fprintf(b, " global_thread_identity_unknown_sample_count=%d", unknownSampleCount)
		}
		fmt.Fprintf(b, " global_thread_identities_omitted_at_least=%d see=payload_ref\n", omittedAtLeast)
		return
	}
	writeTracePerfIdentityDetails(b, "  ", "perf_timeline_thread_identity", identities, len(identities))
	fmt.Fprintf(b, "  perf_timeline_thread_identity_projection=complete global_thread_identity_count=%d global_thread_identity_count_exact=true global_thread_identities_omitted=%d\n", len(identities), len(identities)-projected)
}

func writeTracePerfContextCaveats(b *strings.Builder, indent, label string, ctx *tracequery.PerfContext) {
	if b == nil || ctx == nil {
		return
	}
	writeTracePerfCaveats(b, indent, label, ctx.Caveats)
}

// writeTracePerfCaveats preserves first-seen order and removes only exact
// duplicate strings. It is a renderer-side width guard, not semantic caveat
// normalization: differently worded disclosures remain separately visible.
func writeTracePerfCaveats(b *strings.Builder, indent, label string, caveats []string) {
	if b == nil {
		return
	}
	seen := make(map[string]struct{}, len(caveats))
	for _, caveat := range caveats {
		if _, ok := seen[caveat]; ok {
			continue
		}
		seen[caveat] = struct{}{}
		fmt.Fprintf(b, "%s%s=%s\n", indent, label, sanitizeForBanner(caveat))
	}
}

// ---------------------------------------------------------------------------
// Typed observation publication.
//
// trace_query computes a fully typed tracequery.Result, but the ToolResult
// Summary is a capped prose preview (16 evidence-pack facts, blob-clipped
// previews) and the observation ledger historically re-parsed that preview
// line by line, silently losing every fact beyond the caps. The builders below
// project the typed result directly into ledger-ready ObservationRecord rows
// and attach them to the ToolResult (ToolResult.Observations), so the ledger
// compiles them without re-parsing while keeping the summary re-parse as the
// fallback for results without typed rows.
//
// Every row keeps runtime-artifact origin and the same role / grounding /
// provenance-lane classification the re-parse path assigned, so trace rows can
// never drift into the current-source citation lane. Row IDs are precise and
// payload-anchored (stored payload blob basename + family + ordinal) so the
// ledger's ID-level dedup keeps typed rows authoritative across duplicate
// copies of the same result.

// traceQueryWidthTypedEvidenceFactCap (width governor) bounds published
// evidence-pack rows — deliberately 4x the prose preview's 16-fact cap; the
// full payload remains addressable via the stored payload reference.
// traceQueryWidthTypedFamilyRowCap bounds every other per-family row list.
// Both live accessors are defined in width_governor.go over the
// internal/tool/width single-source table.

// traceQueryObservationScope identifies result content, not the query that
// produced it. Fresh query publications use traceQueryPublicationScope on top
// of this base; legacy/query-less callers retain this result-only namespace.
func traceQueryObservationScope(result tracequery.Result, payloadRef, rawRef string) string {
	if ref := strings.TrimSpace(payloadRef); ref != "" {
		return filepath.Base(ref)
	}
	if ref := strings.TrimSpace(rawRef); ref != "" {
		return filepath.Base(ref)
	}
	return fmt.Sprintf("%s@%.6f-%.6f", firstNonEmptyTraceString(result.View, "trace_query"), result.TimeStart, result.TimeEnd)
}

func traceQueryObservationSourceRef(result tracequery.Result, sourceLabel, payloadRef, rawRef string) types.ObservationSourceRef {
	return types.ObservationSourceRef{
		Kind:         types.ObservationSourceRuntimeArtifact,
		Path:         strings.TrimSpace(result.SourcePath),
		ArtifactID:   traceQueryArtifactID(sourceLabel),
		ArtifactKind: "trace",
		PayloadRef:   strings.TrimSpace(payloadRef),
		RawRef:       firstNonEmptyTraceString(rawRef, payloadRef),
	}
}

func traceQueryObservationSupportRefs(ref types.ObservationSourceRef, lineStart, lineEnd int) []string {
	if lineStart <= 0 {
		return nil
	}
	path := firstNonEmptyTraceString(ref.Path, ref.ArtifactID, "runtime_artifact")
	if lineEnd <= 0 || lineEnd == lineStart {
		return []string{fmt.Sprintf("%s:%d", path, lineStart)}
	}
	return []string{fmt.Sprintf("%s:%d-%d", path, lineStart, lineEnd)}
}

func traceQueryRootCauseTierLabel(rank int) string {
	switch rank {
	case 1:
		return "primary"
	case 2:
		return "secondary"
	case 3:
		return "tertiary"
	default:
		if rank > 0 {
			return fmt.Sprintf("rank_%d", rank)
		}
		return "ranked"
	}
}

// traceQueryRootCausePositionWord renders the summary-fallback board position
// (复核 P3-1, 2026-07-09, mirroring the engine's evidenceFromRootCauseRank
// face): a G9-demoted Rank=0 row states it holds no rank seat instead of
// fabricating a "#0" ordinal.
// UXR-1 (§29.36.2): the ordinal is channel-scoped — an adjacent row's seat
// belongs to the 邻近影响 channel, so the word names the channel (two
// channels' #1 must never read as one board).
func traceQueryRootCausePositionWord(tier string, rank int, relevance string) string {
	if rank <= 0 {
		return fmt.Sprintf("%s row (no rank seat)", tier)
	}
	if relevance == "adjacent" {
		// UXG-1 修复轮 F2 (2026-07-12): the LLM-face position word quotes the
		// SAME channel word the display chip wears (tracefence single source).
		return fmt.Sprintf("%s %s #%d", tier, tracefence.SeatChannelAdjacentEN, rank)
	}
	return fmt.Sprintf("%s cause #%d", tier, rank)
}

func traceQueryRootCauseItemRelevance(item tracequery.RootCauseRankItem) string {
	if relevance := strings.TrimSpace(item.ChainRelevance); relevance != "" {
		return relevance
	}
	switch strings.TrimSpace(item.Causality) {
	// SELF-SEM (§29.61.1) / SELF-ALL (§29.61.2): the self tokens denote
	// on-chain channel membership.
	case "on_wakeup_chain", tracequery.RootCauseCausalitySelfDeterministic,
		tracequery.RootCauseCausalitySelfWallClock:
		return "on_chain"
	case "adjacent_to_wakeup_chain":
		return "adjacent"
	case "background":
		return "background"
	default:
		return ""
	}
}

func traceQueryObservationMSValue(ms float64) string {
	if ms <= 0 {
		return ""
	}
	return fmt.Sprintf("%.3f", ms)
}

// traceQueryObservationWindowMsValue renders the CMP-9 typed window_ms rich
// note ("" when the backing window was unbounded — never an estimate).
func traceQueryObservationWindowMsValue(ms float64) string {
	return traceQueryObservationMSValue(ms)
}

// traceQueryObservationDensityValue renders the CMP-9 typed pressure_density
// rich note (value / wall window ≈ average runnable queue depth).
func traceQueryObservationDensityValue(density float64) string {
	if density <= 0 {
		return ""
	}
	return fmt.Sprintf("%.2f", density)
}

func traceQueryTimestampValue(ts float64) string {
	if ts <= 0 {
		return ""
	}
	return fmt.Sprintf("%.6f", ts)
}

func traceQueryWindowValue(start, end float64) string {
	if start <= 0 && end <= 0 {
		return ""
	}
	return types.FormatTraceTimeRange(start, end, "..")
}

// traceQuerySelectedWindowNoteValue renders the typed selected-window basis
// note value (F1, adversarial review 2026-07-04): the engine's OWN query
// window (q.TimeStart/TimeEnd as carried on the view result), emitted only
// when it is a real two-sided window. The projection compiler anchors its
// 关注窗口 fallback exclusively on this note — never on a record's Span,
// because e.g. a wakeup_causal_aggregate Span is the member-impact envelope
// (FirstTs/LastTs), not the selected window.
func traceQuerySelectedWindowNoteValue(window tracequery.TimeWindow) string {
	// §29.183 G8 boundary, EVOLUTION (WINFLAG-1 (a), §29.190④, 2026-07-21):
	// the engine result window now DOES carry the typed set-flag this comment
	// used to wait for (TimeWindow.StartSet, stamped by queryResultTimeWindow
	// from the TimeStartSet parse flag + the whole-trace backfill), so the
	// blanket 0-start suppression narrows to exactly the ambiguous unset-0
	// form: a flagged real [0,end] window (explicit time_start=0, or a
	// rebased FirstTs==0 trace's whole-trace backfill) declares itself and
	// the 「起止未采集」 false word dies for rebased runs, while a
	// line-anchored query's (0,end) pair — StartTs left at the 0=unset
	// sentinel — stays suppressed (宁漏勿假). Positive-start windows are
	// byte-identical to the legacy `<= 0` guard.
	if !window.StartDetermined() || window.EndTs <= window.StartTs {
		return ""
	}
	return traceQueryWindowValue(window.StartTs, window.EndTs)
}

// traceQueryObservationWindowSpanTs (WINFLAG-1 (b), §29.190④, 2026-07-21)
// returns the StartTs/EndTs pair an ObservationSpan may copy from an engine
// RESULT window: a determined start (positive, explicit 0, or whole-trace
// backfill) copies verbatim; the line-anchored unset form (StartTs==0
// without the flag) returns the ABSENT (0,0) pair so evidence-index window
// labels and every other Span-ts consumer stay honestly silent instead of
// claiming a whole-prefix [0,end] window the query never had (宁漏勿假指;
// the projection node window falls back to the record's own typed notes,
// and line ranges are untouched). Old artifacts minted before the flag keep
// their bytes — the branch only changes what NEW records publish.
func traceQueryObservationWindowSpanTs(window tracequery.TimeWindow) (float64, float64) {
	if window.StartTs == 0 && !window.StartDetermined() {
		return 0, 0
	}
	return window.StartTs, window.EndTs
}

// traceQueryRankWallClockValue renders a rank-row duration slot in the
// pinned wall-clock form (byte-identical to the legacy inline %.3fms).
func traceQueryRankWallClockValue(v float64) string {
	return fmt.Sprintf("%.3fms", v)
}

// traceQueryRankImpactValue (QH2-A 件2 站②, §29.55 观察③ 族裁延伸,
// 2026-07-14) picks the value-slot renderer for a rank row's impact-family
// slots. Composite-score rows render POSITIVE values without the ms suit and
// with the non-wall-clock caliber word — the same word face the report
// already teaches ("composite score, not wall clock"); zero slots and every
// other caliber class keep the legacy wall-clock form byte-identically.
// EVOLUTION RECORD (RANKDIS-M18, §29.104.17 裁定② 2026-07-16): the gate moved
// from the caliber-side CLASS arm (token 恰一 block_io_by_inode) to the
// registry composite-value WIRE arm — io_pressure joins the word face (its
// Score is the same mixed-unit composite; value#7 of the M18 census), while
// its seat/tier lanes deliberately stay on the class arm (排序零动).
func traceQueryRankImpactValue(rowType string) func(float64) string {
	if !tracequery.CausalTokenCompositeValueWire(strings.TrimSpace(rowType)) {
		return traceQueryRankWallClockValue
	}
	return func(v float64) string {
		if v <= 0 {
			return traceQueryRankWallClockValue(v)
		}
		return fmt.Sprintf("%.3f(composite score, not wall clock)", v)
	}
}

// traceQueryRankObservationUnit picks a rank observation record's Unit token
// (终判⑧ §29.96.2, 2026-07-15): composite-score rows publish the typed
// types.TraceObservationUnitCompositeScore caliber token — the digest face
// renders the non-wall-clock caliber word off it; every other caliber class
// keeps the legacy "ms" byte-identically. Same precise registry gate as
// traceQueryRankImpactValue (one classification arm, two word faces).
// EVOLUTION RECORD (RANKDIS-M18, §29.104.17 裁定② 2026-07-16): gate moved to
// the composite-value WIRE arm — io_pressure rank records now self-describe
// their value kind (the ruling's typed value_kind 自描述 rider) exactly like
// block_io_by_inode; seat/tier lanes untouched.
func traceQueryRankObservationUnit(rowType string) string {
	if tracequery.CausalTokenCompositeValueWire(strings.TrimSpace(rowType)) {
		return types.TraceObservationUnitCompositeScore
	}
	return "ms"
}

func traceQueryProjectedActualFields(projectedImpact, projectedTotal, actualImpact, actualTotal, actualStart, actualEnd float64) string {
	return traceQueryProjectedActualFieldsValued(traceQueryRankWallClockValue, projectedImpact, projectedTotal, actualImpact, actualTotal, actualStart, actualEnd)
}

// traceQueryProjectedActualFieldsValued is the value-slot-parameterized body
// of traceQueryProjectedActualFields (QH2-A 件2 站②): the rank lane threads
// its composite-aware renderer through the PROJECTED pair (mirrors of the
// row's published magnitude — the composite score on composite rows), every
// other caller keeps the wall-clock form via the wrapper above (one
// implementation, no second door). The actual_* pair is the dual-basis
// PHYSICAL wall-clock ledger on every row shape and keeps its ms suit
// unconditionally (口径分离 — a composite row never mints actual_* today,
// and if one ever does the value is wall clock by that family's definition).
func traceQueryProjectedActualFieldsValued(projectedValue func(float64) string, projectedImpact, projectedTotal, actualImpact, actualTotal, actualStart, actualEnd float64) string {
	var fields []string
	if projectedImpact > 0 {
		fields = append(fields, "projected_impact="+projectedValue(projectedImpact))
	}
	if projectedTotal > 0 {
		fields = append(fields, "projected_total="+projectedValue(projectedTotal))
	}
	if actualImpact > 0 {
		fields = append(fields, "actual_impact="+traceQueryRankWallClockValue(actualImpact))
	}
	if actualTotal > 0 {
		fields = append(fields, "actual_total="+traceQueryRankWallClockValue(actualTotal))
	}
	if actualWindow := traceQueryWindowValue(actualStart, actualEnd); actualWindow != "" {
		fields = append(fields, "actual_window="+actualWindow)
	}
	if len(fields) == 0 {
		return ""
	}
	return " " + strings.Join(fields, " ")
}

// traceQueryIntervalActualFields appends the dual-ledger actual_* tokens to a
// thread_timeline interval row when the query window cut the segment (E1-a,
// RTC-R1 e1 2026-07-05). Same token family as the root_cause_rank
// projected/actual discipline (traceQueryProjectedActualFields): the primary
// duration on the row stays the clamped in-window figure — the one the
// per-state totals sum — while actual_duration/actual_window disclose the
// full scheduler segment so a window-edge wait cannot be misread as 0ms.
// Clamp detection is the shared tracequery.Interval.WindowClamped predicate
// and the duration is the shared ActualDurationMsResolved fallback accessor —
// the same pair that drives the Summary/evidence-pack regeneration — so all
// three faces disclose (or not) in lockstep. Never read ActualDurationMs bare
// here: a bounds-only interval (actual bounds set, ActualDurationMs zero)
// would print actual_duration=0.000ms while the Summary face publishes the
// bounds-derived value (PTV4 review finding, RTC-R1 2026-07-05).
func traceQueryIntervalActualFields(it tracequery.Interval) string {
	if !it.WindowClamped() {
		return ""
	}
	return fmt.Sprintf(" actual_duration=%.3fms actual_window=%.6f..%.6f",
		it.ActualDurationMsResolved(), it.ActualStartTs, it.ActualEndTs)
}

// traceQueryTimelineActualGuardNote is display-only soft guidance appended to
// the state_totals block whenever any interval in the FULL slice is window-cut
// (RTC-R1 e1 rerun, 2026-07-05): the model summed the actual_duration= values
// of two window-cut running rows and published the sum as in-window CPU while
// the state_total row said running=0.000ms — an arithmetic self-contradiction
// in the final answer. Soft guidance only (red line: precise signals for hard
// gates, no gate on model prose); wording is a single pinned constant so the
// sentence cannot drift.
const traceQueryTimelineActualGuardNote = "- state_totals_note=actual_duration/actual_window values on interval rows measure the full segment, which extends at least partly outside this window; do not add actual_* values into in-window sums — the state_total rows above are the in-window authority\n"

// writeTraceTimelineStateTotals publishes the deterministic per-state totals
// block for the thread_timeline text face (E1-b, RTC-R1 e1 2026-07-05). The
// interval listing below it truncates at 12 rows, so the totals the model
// actually needs (per-state Σms + segment count) must be computed from the
// FULL interval slice — the same slice the JSON payload serialises —
// otherwise the model falls back to hand-pairing an equally truncated
// event_search and publishes wrong sums.
//
// Wall-clock additivity basis: a thread_timeline carries exactly one thread,
// and one thread occupies exactly one scheduler state at a time, so the
// intervals of this single timeline are non-overlapping and their per-state
// wall-clock sums are legal. Summing across threads stays forbidden (wall-
// clock red line; cross-thread layer-Σ was explicitly rejected in the
// projection v3 ruling). DurationMs is the clamped in-window ledger, matching
// both the per-row primary figures and the payload.
func writeTraceTimelineStateTotals(b *strings.Builder, intervals []tracequery.Interval) {
	if len(intervals) == 0 {
		return
	}
	totalMs := map[tracequery.ThreadState]float64{}
	segments := map[tracequery.ThreadState]int{}
	anyWindowCut := false
	for _, it := range intervals {
		totalMs[it.State] += it.DurationMs
		segments[it.State]++
		if it.WindowClamped() {
			anyWindowCut = true
		}
	}
	fmt.Fprintf(b, "- state_totals intervals=%d basis=single_thread_non_overlapping — per-state sums over ALL intervals in this window (interval rows below may be truncated; these totals are not); additive within this one thread only, never sum across threads\n", len(intervals))
	for _, state := range tracequery.ThreadStateUniverse() {
		if segments[state] == 0 {
			continue
		}
		fmt.Fprintf(b, "- state_total state=%s total=%.3fms segments=%d\n", state, totalMs[state], segments[state])
	}
	if anyWindowCut {
		// Guard decision is over the FULL slice (payload basis), not the 12
		// rendered rows: a window-cut interval past the truncation point still
		// carries actual_* tokens in the payload the model may consult. When no
		// interval is window-cut the note is omitted — noise dies at the source.
		b.WriteString(traceQueryTimelineActualGuardNote)
	}
}

const traceQueryTargetWaitOccurrencePreviewCap = 8

const (
	traceQueryRootCauseRankPreviewCap    = 12
	traceQueryRootCauseOverlapPreviewCap = 4
	// traceQueryRankPreviewHeaderPrefix opens the rank preview's header line
	// and traceQueryRankPreviewRowPrefix every row below it;
	// traceQueryRankRestrictedReadyKey opens the restricted-ready fields a
	// row may end with (traceQueryRankRestrictedReadyFields). The writer and
	// traceQuerySummaryUnchargedSpans share all three.
	traceQueryRankPreviewHeaderPrefix = "root_cause_rank_preview status="
	traceQueryRankPreviewRowPrefix    = "- root_cause_rank_preview_row "
	traceQueryRankRestrictedReadyKey  = " cpu_restricted_ready_inside_this_row="
)

// traceQuerySummaryUnchargedSpans returns the byte ranges of a trace_query
// summary that the rank preview's restricted-ready fields occupy (R-377-16 ④,
// R-377-17 ①②): on the writer's own preview rows — the rows directly below a
// rank preview header line, at most traceQueryRootCauseRankPreviewCap of them
// per header — from the fields' key to the end of the row (the writer appends
// them last). StoreBlob does not charge these bytes to its budgets, so the
// fields never move another line of the summary out of the head (the rows
// themselves sit in the head by construction, B37-RANKPREVIEW). A line that is
// no row of a preview block is never a span, whatever it carries. The
// launch_instances field legend under its view heading is one more span
// (traceLaunchInstancesLegendSpan, U-391-2 ④).
func traceQuerySummaryUnchargedSpans(summary string) []blobSpan {
	lineEnd := func(at int) int {
		if nl := strings.IndexByte(summary[at:], '\n'); nl >= 0 {
			return at + nl
		}
		return len(summary)
	}
	var spans []blobSpan
	for pos := 0; pos < len(summary); {
		at := strings.Index(summary[pos:], traceQueryRankPreviewHeaderPrefix)
		if at < 0 {
			break
		}
		at += pos
		next := lineEnd(at) + 1
		if at > 0 && summary[at-1] != '\n' {
			// The header text inside another line opens no preview block.
			pos = next
			continue
		}
		for rows := 0; rows < traceQueryRootCauseRankPreviewCap && next < len(summary) &&
			strings.HasPrefix(summary[next:], traceQueryRankPreviewRowPrefix); rows++ {
			end := lineEnd(next)
			if key := strings.Index(summary[next:end], traceQueryRankRestrictedReadyKey); key >= 0 {
				spans = append(spans, blobSpan{start: next + key, end: end})
			}
			next = end + 1
		}
		pos = next
	}
	if legend, ok := traceLaunchInstancesLegendSpan(summary); ok {
		spans = append(spans, legend)
		sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	}
	return spans
}

// traceQueryRootCauseRankForHeadPreview picks the same typed board that the
// long result body will publish. Composite frame views may carry the board on
// the bundle rather than the result envelope, so the fallback keeps that
// already-computed board visible without constructing a second one.
func traceQueryRootCauseRankForHeadPreview(result tracequery.Result) *tracequery.RootCauseRankResult {
	if result.RootCauseRank != nil {
		return result.RootCauseRank
	}
	if result.FrameRootCauseBundle != nil {
		return result.FrameRootCauseBundle.RootCauseRank
	}
	return nil
}

// writeTraceRootCauseRankPreview renders an early compact mirror of the
// engine-published root-cause board. It deliberately uses Items in their
// existing order and copies only typed fields: no re-ranking, candidate
// filtering, prose classification, or conclusion is performed here. The
// full rank section and payload remain the lossless authority for member,
// occurrence, perf and supply-fold detail.
func writeTraceRootCauseRankPreview(b *strings.Builder, rank *tracequery.RootCauseRankResult, payloadRef string) {
	if b == nil || rank == nil || len(rank.Items) == 0 {
		return
	}
	visible := min(len(rank.Items), traceQueryRootCauseRankPreviewCap)
	status := "complete"
	if visible < len(rank.Items) {
		status = "incomplete"
	}
	fmt.Fprintf(b, traceQueryRankPreviewHeaderPrefix+"%s emitted=%d published_total=%d order=engine_published_board values=typed_no_re_election principal_eligibility=resolved_board_target_and_typed_on_chain_only adjacent_role=support_only background_role=support_only board_target=%s authority_scope=this_board_target_and_window\n",
		status, visible, len(rank.Items), sanitizeForBanner(traceThreadLabel(rank.Target)))
	// HMC377 round 16 (R-377-16 ④, R-377-17 ②): a row that holds restricted
	// ready instants of a CPU-restriction seat says how much, the seat's split
	// account and, once per thread, under which constraint (every other row
	// keeps its bytes).
	restricted := traceQueryRankRestrictedReadyFields(rank, visible)
	for i := 0; i < visible; i++ {
		item := rank.Items[i]
		value := traceQueryRankImpactValue(item.Type)
		magnitudeField := "cumulative_impact=" + value(item.CumulativeImpactMs)
		if strings.TrimSpace(item.Type) == "io_pressure" {
			magnitudeField = fmt.Sprintf("activity_index=%.3f(non-wall-clock mixed-unit context)", item.CumulativeImpactMs)
		}
		channel := tracequery.RootCauseRankDisplayChannel(*rank, item)
		subject := traceThreadLabel(item.Thread)
		if item.SubjectKind == tracequery.RootCauseSubjectKindAggregateMetric && item.Thread.PID <= 0 && strings.TrimSpace(item.Thread.Comm) == "" {
			subject = item.Type
		}
		overlaps := item.CrossDirectionOverlaps
		overlapOmitted := 0
		if len(overlaps) > traceQueryRootCauseOverlapPreviewCap {
			overlapOmitted = len(overlaps) - traceQueryRootCauseOverlapPreviewCap
			overlaps = overlaps[:traceQueryRootCauseOverlapPreviewCap]
		}
		ruler := tracequery.RootCauseRankIOValueDescription(item)
		if ruler != "" {
			ruler = " " + ruler
		}
		// Own-work pricing: the roster's typed incompleteness and the own-work
		// row's on-CPU share ride the row only when present (every other row
		// keeps its bytes).
		members := strconv.Itoa(item.MemberCount)
		if item.MemberNotListedCount > 0 {
			members += fmt.Sprintf(" member_not_listed=%d", item.MemberNotListedCount)
		}
		if item.OwnWorkOnCPUMs > 0 {
			members += fmt.Sprintf(" own_work_on_cpu=%.3fms", item.OwnWorkOnCPUMs)
		}
		fmt.Fprintf(b, traceQueryRankPreviewRowPrefix+"board_order=%d rank=%d rank_channel=%s tier=%s type=%s subject=%s dominant_state=%s effective_impact=%s %s fix_direction=%s causality=%s chain_relevance=%s member_count=%s cross_direction_overlaps=%s cross_direction_overlaps_omitted=%d lines=%d-%d source=%s%s%s\n",
			i+1, item.Rank, sanitizeForBanner(channel), sanitizeForBanner(item.Tier), sanitizeForBanner(item.Type),
			sanitizeForBanner(subject), sanitizeForBanner(item.DominantState), value(traceQueryRootCauseEffectiveImpact(item)), magnitudeField,
			sanitizeForBanner(item.FixDirection), sanitizeForBanner(item.Causality), sanitizeForBanner(item.ChainRelevance), members,
			sanitizeForBanner(traceQueryCrossDirectionOverlapsNote(overlaps)), overlapOmitted,
			item.LineStart, item.LineEnd, sanitizeForBanner(item.Source), ruler, restricted[i])
	}
	if status != "complete" {
		fmt.Fprintf(b, "root_cause_rank_preview_continuation omitted=%d payload_ref=%s\n",
			len(rank.Items)-visible, sanitizeForBanner(payloadRef))
	}
}

// writeTraceRootCauseRelationAuthorityPreview publishes the small typed
// relation carriers that qualify rank rows BEFORE the long result body. The
// lossless JSON and observation ledger already preserve these facts, but a
// bounded blob preview may hide them. An explorer closing from the compact
// roster must not invent containment or addition merely because rows share a
// subject, state word, or repair direction.
//
// This is transport only: it reads engine-typed fields, never request/model
// prose; it neither rejects completion nor authors a diagnosis.
func writeTraceRootCauseRelationAuthorityPreview(b *strings.Builder, result tracequery.Result) {
	if b == nil {
		return
	}
	rank := traceQueryRootCauseRankForHeadPreview(result)
	if rank == nil || len(rank.Items) == 0 {
		return
	}
	b.WriteString("relation_authority scope=root_cause_rank policy=typed_pair_only\n")
	// B603-TRACERANKNEARCALIBER1 (2026-08-11): the rank board compares
	// independently published seats by each row's effective attribution.  A
	// shared chain, subject, state, or repair direction does not prove that two
	// seats are disjoint; only an exact typed subtotal/member-fold carrier may
	// authorize addition.  Keep this geometry beside the compact roster so a
	// bounded explorer preview cannot replace it with an attractive but
	// invalid cross-row sum.  This is data semantics only: it neither selects
	// a winner nor inspects/authors the model's conclusion.
	b.WriteString("- rank_value_comparison basis=effective_impact_per_row row_comparison=individual_effective_impact cross_row_sum=forbidden_without_exact_typed_subtotal same_chain_rows_may_overlap=true member_fold=consume_published_member_fold_caliber\n")
	b.WriteString("- rank_row_state_breakdown scope=this_row_only cross_row_containment=unproven_without_exact_pair_carrier cross_row_overlap=unproven_without_exact_pair_carrier\n")
	b.WriteString("- fix_direction role=repair_classification_only same_direction_addition=not_authorized_without_exact_typed_subtotal\n")
	for _, item := range rank.Items {
		if !tracequery.RootCauseTypeIsPriorityInversion(item.Type) {
			continue
		}
		// The inversion family proves a lower-priority on-chain dependency and
		// publishes only its gated runnable plus running compute-deficit
		// opportunity.  It does not manufacture a lock, holder, or release
		// event.  Those mechanisms need their own explicit typed relation.
		b.WriteString("- priority_inversion_candidate_authority dependency_relation=typed_lower_priority_on_chain effective_impact=gated_runnable_plus_running_compute_deficit lock_holder=unproven_without_explicit_typed_lock_holder_relation candidate_alone_proves_lock=false\n")
		break
	}

	projection := types.TraceCausalProjection{
		WindowStartTs: rank.Window.StartTs,
		WindowEndTs:   rank.Window.EndTs,
	}
	if record, ok := traceQuerySelfRunnableTwoRulerAuthority(rank); ok {
		fmt.Fprintf(b, "- self_runnable_two_ruler subject=%s self_wall_clock_seats=%s self_wall_clock_subtotal=%.3fms wakeup_edge_seats=%s wakeup_edge_subtotal=%.3fms same_ruler_addition=authorized_to_published_subtotal cross_ruler_addition=forbidden cross_ruler_physical_relation=unresolved\n",
			sanitizeForBanner(record.Subject), traceQueryRelationRulerSeats(record.WallRanks, record.WallEffsMS), record.WallSubtotalMS,
			traceQueryRelationRulerSeats(record.EdgeRanks, record.EdgeEffsMS), record.EdgeSubtotalMS)
		projection.SelfRunnableTwoRulerAccountings = []types.TraceCausalProjectionSelfRunnableTwoRuler{record}
	}
	if account := traceQueryTargetWindowStatesAccount(result); account != nil {
		projection.TargetStateAccount = &types.TraceCausalProjectionTargetStateAccount{
			Subject: traceThreadLabel(account.Thread), RunningMS: account.RunningMs,
			RunnableMS: account.RunnableMs, SleepMS: account.SleepMs,
			DStateMS: account.DStateMs, IOWaitMS: account.IOWaitMs, TotalMS: account.TotalMs,
			WindowStartTs: account.Window.StartTs, WindowEndTs: account.Window.EndTs,
		}
	}
	projection.RankedSeats = traceQueryRelationAuthorityRankedSeats(rank)
	for _, authority := range types.CompileTraceAnswerRelationAuthorities(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}}) {
		claim := types.AnswerRelationClaimForAuthority(authority)
		copyJSON, err := json.Marshal(claim)
		if err != nil {
			continue
		}
		fmt.Fprintf(b, "- relation_claim_copy=%s copy_policy=optional_prefer_omit typed_authority_auto_carried=true\n", copyJSON)
		members := claim.MemberRefs
		if authority.Kind == types.AnswerRelationAuthorityOverlappingMembers &&
			len(authority.MemberValuesMS) == len(members) {
			parts := make([]string, 0, len(members))
			for index, member := range members {
				parts = append(parts, fmt.Sprintf("%s:%.3fms", member, authority.MemberValuesMS[index]))
			}
			fmt.Fprintf(b, "  relation_diagnostic_only not_json_claim_fields=true member_values=%s fix_direction=%s chain_lane=%s members_independent=false",
				sanitizeForBanner(strings.Join(parts, ",")), sanitizeForBanner(authority.FixDirection), sanitizeForBanner(authority.ChainLane))
			if authority.MeasuredOverlapMS != nil {
				fmt.Fprintf(b, " measured_envelope_overlap=%.3fms", *authority.MeasuredOverlapMS)
			}
			if authority.ComparisonRule != "" {
				fmt.Fprintf(b, " comparison_rule=%s", sanitizeForBanner(authority.ComparisonRule))
			}
			if authority.ComparisonValueMS != nil {
				fmt.Fprintf(b, " comparison_value=%.3fms", *authority.ComparisonValueMS)
			}
			b.WriteString("\n")
		}
	}

	account := traceQueryTargetWindowStatesAccount(result)
	if account == nil || account.Thread.PID <= 0 || result.WindowStats == nil {
		return
	}
	for _, census := range result.WindowStats.BlockedReasonCensus {
		if census.Thread.PID != account.Thread.PID || census.Count <= 0 {
			continue
		}
		fmt.Fprintf(b, "- blocked_reason_census_relation subject=%s records=%d value_caliber=kernel_record_count caller_delay_caliber=vendor_reported_delay_sum state_relation_authority=census_alone_not_sufficient typed_interval_join_required=true add_or_subtract_from_state_total=not_authorized_by_census_alone\n",
			sanitizeForBanner(traceThreadLabel(census.Thread)), census.Count)
		break
	}
}

// traceQueryRelationAuthorityRankedSeats mirrors only the typed fields used by
// relation-authority compilers. It lets the compact head and the later
// observation-ledger projection run the same producer before/after Explorer
// closure. No ranking, pairing or relation is inferred here.
func traceQueryRelationAuthorityRankedSeats(rank *tracequery.RootCauseRankResult) []types.TraceCausalProjectionNode {
	if rank == nil {
		return nil
	}
	out := make([]types.TraceCausalProjectionNode, 0, len(rank.Items))
	for _, item := range rank.Items {
		if item.Rank <= 0 {
			continue
		}
		out = append(out, types.TraceCausalProjectionNode{
			Subject:     strings.TrimSpace(traceThreadLabel(item.Thread)),
			Object:      strings.TrimSpace(item.Type),
			StateKind:   strings.TrimSpace(item.DominantState),
			SubjectKind: strings.TrimSpace(item.SubjectKind),
			LineStart:   item.LineStart, LineEnd: item.LineEnd,
			Rank: item.Rank, ChainRelevance: strings.TrimSpace(item.ChainRelevance),
			EffectiveImpactMS: traceQueryRootCauseEffectiveImpact(item), EffectiveImpactPublished: true,
			FixDirection: item.FixDirection,
			StartTs:      item.StartTs, EndTs: item.EndTs,
			ChainAnchoredMS: item.ChainAnchoredMs, ChainAnchorFullMS: item.ChainAnchorFullMs,
			ChainAnchorRemainderSeat:      item.ChainAnchorRemainderSeat,
			ChainAnchorUnwalkedMS:         item.ChainAnchorUnwalkedMs,
			ChainAnchorOutsideMS:          item.ChainAnchorOutsideMs,
			ChainAnchorUnwalkedSeat:       item.ChainAnchorUnwalkedSeat,
			ChainAnchorOwnershipDivergent: item.ChainAnchorOwnershipDivergent,
			QueryWindowStartTs:            rank.Window.StartTs, QueryWindowEndTs: rank.Window.EndTs,
			RankQueryWindowStartTs: rank.Window.StartTs, RankQueryWindowEndTs: rank.Window.EndTs,
			RankBoardTarget:            traceThreadLabelOptional(rank.Target),
			RankBoardParamsFingerprint: strings.TrimSpace(rank.BoardParamsFingerprint),
		})
	}
	return out
}

func traceQuerySelfRunnableTwoRulerAuthority(rank *tracequery.RootCauseRankResult) (types.TraceCausalProjectionSelfRunnableTwoRuler, bool) {
	if rank == nil || rank.SelfRunnableTwoRuler == nil {
		return types.TraceCausalProjectionSelfRunnableTwoRuler{}, false
	}
	source := rank.SelfRunnableTwoRuler
	record := types.TraceCausalProjectionSelfRunnableTwoRuler{
		Subject:        traceThreadLabel(source.Thread),
		WallSubtotalMS: source.WallSubtotalMs,
		EdgeSubtotalMS: source.EdgeSubtotalMs,
	}
	for _, seat := range source.WallSeats {
		record.WallRanks = append(record.WallRanks, seat.Rank)
		record.WallEffsMS = append(record.WallEffsMS, seat.EffMs)
	}
	for _, seat := range source.EdgeSeats {
		record.EdgeRanks = append(record.EdgeRanks, seat.Rank)
		record.EdgeEffsMS = append(record.EdgeEffsMS, seat.EffMs)
	}
	if !types.TraceCausalProjectionSelfRunnableTwoRulerValid(record) {
		return types.TraceCausalProjectionSelfRunnableTwoRuler{}, false
	}
	return record, true
}

func traceQueryRelationRulerSeats(ranks []int, values []float64) string {
	parts := make([]string, 0, len(ranks))
	for i := range ranks {
		if i >= len(values) {
			break
		}
		parts = append(parts, fmt.Sprintf("#%d:%.3fms", ranks[i], values[i]))
	}
	return strings.Join(parts, ",")
}

// writeTraceTargetWindowStateAccount is the shared text mirror of an already
// measured target account. Missing/zero-total accounts stay absent; measured
// zero components are printed. No global, process, or nearby CPU row fills a
// missing target field, and the existing IO/boundary-fold calibers are retained.
func writeTraceTargetWindowStateAccount(b *strings.Builder, account *tracequery.TargetWindowStateAccount) {
	if b == nil || account == nil || !(account.TotalMs > 0) {
		return
	}
	_, _, work := traceQueryRunningWorkMeasurement(account)
	fmt.Fprintf(b, "- target_window_states %s running=%.3fms runnable=%.3fms sleep=%.3fms d_state=%.3fms io_wait=%.3fms sleep_io_wait=%.3fms io_wait_caliber=scheduler_marked_only io_wait_zero_scope=no_matching_scheduler_marker_only other_io_mechanisms=not_assessed_by_state_partition sleep_mechanism=unproven completion_closed_s_io_wait=separate_typed_ruler total=%.3fms %s%s window=%.6f..%.6f window_ms=%.3f lines=%d-%d\n",
		traceThreadLabel(account.Thread), account.RunningMs, account.RunnableMs, account.SleepMs, account.DStateMs, account.IOWaitMs, account.SleepIOWaitMs, account.TotalMs, work, traceQueryWindowStateBoundaryFoldSuffix(account), account.Window.StartTs, account.Window.EndTs, account.WindowMs, account.LineStart, account.LineEnd)
	writeTraceTargetCPURunningRoster(b, account)
}

// Both the direct tool text and the observation ledger state the same
// measurement boundary. The typed value retains native precision even when
// the reader-facing text rounds to the display quantum.
func traceQueryRunningWorkMeasurement(account *tracequery.TargetWindowStateAccount) (status, value, text string) {
	if ms, ok := types.TraceRunningWorkValue(account.DeterministicRunningStatus, account.DeterministicRunningMs); ok {
		return string(types.TraceRunningWorkMeasured), strconv.FormatFloat(ms, 'g', -1, 64),
			fmt.Sprintf("deterministic_running=%.3fms deterministic_running_scope=matched_paired_spans_within_running", ms)
	}
	return string(types.TraceRunningWorkNotMeasured), "", "deterministic_running=not_measured"
}

// writeTraceTargetCPURunningRoster publishes the focused thread's exact CPU
// buckets next to its full-window state account.  This face never consumes
// the global top_running list, so a small target bucket cannot disappear due
// to unrelated higher-ranked threads.  Unknown and overflow time remain
// explicit; no nearby CPU/frequency row is used to fill them.
func writeTraceTargetCPURunningRoster(b *strings.Builder, account *tracequery.TargetWindowStateAccount) {
	if b == nil || account == nil || account.RunningMs <= 0 ||
		strings.TrimSpace(account.RunningCPURosterStatus) == "" {
		return
	}
	fmt.Fprintf(b,
		"- target_cpu_running_roster %s status=%s assignment=%s emitted=%d total=%d known=%.3fms unknown=%.3fms overflow=%.3fms\n",
		traceThreadLabel(account.Thread), sanitizeForBanner(account.RunningCPURosterStatus),
		sanitizeForBanner(account.RunningCPUAssignmentStatus), account.RunningCPURosterEmitted,
		account.RunningCPURosterTotal, account.RunningCPUKnownMs, account.RunningCPUUnknownMs,
		account.RunningCPUOverflowMs)
	for _, row := range account.RunningByCPU {
		_, frequencyText := traceQueryTargetCPURepresentativeFrequency(row)
		fmt.Fprintf(b, "  target_cpu_running cpu=%d running=%.3fms segments=%d window=%.6f..%.6f lines=%d-%d%s\n",
			row.CPU, row.RunningMs, row.SegmentCount, row.StartTs, row.EndTs, row.LineStart, row.LineEnd, frequencyText)
	}
}

// traceQueryTargetCPURepresentativeFrequency publishes only the engine's
// complete, recognized representative-sample carrier. Both output faces use
// this one validation boundary; absent or inconsistent provenance stays
// unknown, and no nearby frequency record is used to repair it.
func traceQueryTargetCPURepresentativeFrequency(row tracequery.TargetWindowCPURunning) ([][2]string, string) {
	f := row.RepresentativeFrequency
	if row.CPU < 0 || f == nil || f.FrequencyKHz <= 0 || f.Caliber != tracequery.TargetWindowCPURepresentativeFrequencyCaliber {
		return nil, ""
	}
	donorText := ""
	if f.ClusterDonorCPU == nil {
		if f.ClusterDonorSource != "" {
			return nil, ""
		}
	} else {
		if *f.ClusterDonorCPU < 0 || *f.ClusterDonorCPU == row.CPU {
			return nil, ""
		}
		var source string
		switch f.ClusterDonorSource {
		case tracequery.ClusterFreqSourceExplicit:
			source = "explicit topology"
		case tracequery.ClusterFreqSourceDerived:
			source = "frequency-change-derived cluster"
		default:
			return nil, ""
		}
		donorText = fmt.Sprintf("; cluster-shared from CPU%d, %s", *f.ClusterDonorCPU, source)
	}
	notes := [][2]string{
		{types.TraceNoteKeyTargetCPURunningRepresentativeFrequencyKHz, strconv.FormatInt(f.FrequencyKHz, 10)},
		{types.TraceNoteKeyTargetCPURunningRepresentativeFrequencyCaliber, f.Caliber},
	}
	if f.ClusterDonorCPU != nil {
		notes = append(notes,
			[2]string{types.TraceNoteKeyTargetCPURunningRepresentativeFrequencyDonorCPU, strconv.Itoa(*f.ClusterDonorCPU)},
			[2]string{types.TraceNoteKeyTargetCPURunningRepresentativeFrequencyDonorSource, f.ClusterDonorSource})
	}
	return notes, fmt.Sprintf(" representative_frequency=%dkHz (last positive running-segment-start value; not constant frequency or residency%s)", f.FrequencyKHz, donorText)
}

// writeTraceTargetWaitOccurrencePreview renders the target account's exact
// small scheduler-marked D/IO-wait roster before the long per-view body. The account and its
// occurrence rows are built from one ThreadTimeline decomposition, so count,
// state kind, interval, caller and sum share one caliber. The preview never
// reconstructs an occurrence from display rows and never claims completeness
// when either the engine account or this head-preview cap omitted members. Its
// label stays deliberately narrower than the compatibility wire predicate:
// ordinary S and waits proved by other mechanisms are not members.
func writeTraceTargetWaitOccurrencePreview(b *strings.Builder, account *tracequery.TargetWindowStateAccount, payloadRef string) {
	if b == nil || account == nil || strings.TrimSpace(account.WaitOccurrenceStatus) == "" {
		return
	}
	visible := len(account.WaitOccurrences)
	if visible > traceQueryTargetWaitOccurrencePreviewCap {
		visible = traceQueryTargetWaitOccurrencePreviewCap
	}
	status := "complete"
	if account.WaitOccurrenceStatus != "complete" || visible < account.WaitOccurrenceTotal {
		status = "incomplete"
	}
	var dState, ioWait, sleepIOWait, other int
	var sumMS float64
	for _, occurrence := range account.WaitOccurrences {
		sumMS += occurrence.DurationMs
		switch {
		case occurrence.State == tracequery.StateIOWait:
			ioWait++
		case occurrence.State == tracequery.StateDSleep:
			dState++
		case occurrence.State == tracequery.StateSSleep && occurrence.IOWaitKnown && occurrence.IOWait:
			sleepIOWait++
		default:
			other++
		}
	}
	fmt.Fprintf(b, "target_d_io_wait_occurrence_roster status=%s account_status=%s emitted=%d total=%d",
		status, sanitizeForBanner(account.WaitOccurrenceStatus), visible, account.WaitOccurrenceTotal)
	if account.WaitOccurrenceStatus == "complete" {
		fmt.Fprintf(b, " d_state=%d io_wait=%d sleep_iowait=%d other=%d wall_clock_sum=%.3fms",
			dState, ioWait, sleepIOWait, other, sumMS)
	} else {
		fmt.Fprintf(b, " observed_d_state=%d observed_io_wait=%d observed_sleep_iowait=%d observed_other=%d observed_wall_clock_sum=%.3fms",
			dState, ioWait, sleepIOWait, other, sumMS)
	}
	b.WriteString(" basis=single_thread_non_overlapping_typed_intervals includes=D|io_wait|S_with_iowait_1 excludes=ordinary_S_and_other_wait_mechanisms\n")
	b.WriteString(types.TraceSchedulerWaitPartitionTeaching + "\n")
	for i := 0; i < visible; i++ {
		occurrence := account.WaitOccurrences[i]
		iowait := "unknown"
		if occurrence.IOWaitKnown {
			iowait = "0"
			if occurrence.IOWait {
				iowait = "1"
			}
		}
		fmt.Fprintf(b, "- target_d_io_wait_occurrence ordinal=%d state=%s window=%.6f..%.6f duration=%.3fms iowait=%s caller=%s lines=%d-%d reason_line=%d\n",
			occurrence.Ordinal, sanitizeForBanner(string(occurrence.State)), occurrence.StartTs, occurrence.EndTs,
			occurrence.DurationMs, iowait, sanitizeForBanner(firstNonEmptyTraceString(occurrence.Caller, "unknown")),
			occurrence.StartLine, occurrence.EndLine, occurrence.ReasonLine)
	}
	if status != "complete" {
		omitted := account.WaitOccurrenceTotal - visible
		if omitted < 0 {
			omitted = 0
		}
		fmt.Fprintf(b, "target_d_io_wait_occurrence_roster_continuation omitted=%d payload_ref=%s\n",
			omitted, sanitizeForBanner(payloadRef))
	}
}

func traceQueryOccurrenceWindowsCompact(items []tracequery.WakeupCausalOccurrence, limit int) string {
	if len(items) == 0 {
		return ""
	}
	if limit <= 0 || limit > len(items) {
		limit = len(items)
	}
	parts := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		item := items[i]
		window := traceQueryWindowValue(item.Window.StartTs, item.Window.EndTs)
		if window == "" {
			continue
		}
		fields := []string{window}
		if item.DominantState != "" {
			fields = append(fields, "state="+sanitizeForBanner(item.DominantState))
		}
		if item.DominantImpactMs > 0 {
			fields = append(fields, fmt.Sprintf("impact=%.3fms", item.DominantImpactMs))
		}
		if item.ProjectedImpactMs > 0 {
			fields = append(fields, fmt.Sprintf("projected_impact=%.3fms", item.ProjectedImpactMs))
		}
		if item.TotalMs > 0 {
			fields = append(fields, fmt.Sprintf("total=%.3fms", item.TotalMs))
		}
		if item.ProjectedTotalMs > 0 {
			fields = append(fields, fmt.Sprintf("projected_total=%.3fms", item.ProjectedTotalMs))
		}
		if item.ActualImpactMs > 0 {
			fields = append(fields, fmt.Sprintf("actual_impact=%.3fms", item.ActualImpactMs))
		}
		if item.ActualTotalMs > 0 {
			fields = append(fields, fmt.Sprintf("actual_total=%.3fms", item.ActualTotalMs))
		}
		if actualWindow := traceQueryWindowValue(item.ActualWindow.StartTs, item.ActualWindow.EndTs); actualWindow != "" {
			fields = append(fields, "actual_window="+actualWindow)
		}
		if item.TargetBlockedMs > 0 {
			fields = append(fields, fmt.Sprintf("target=%.3fms", item.TargetBlockedMs))
		}
		if item.RunningMs > 0 {
			fields = append(fields, fmt.Sprintf("running=%.3fms", item.RunningMs))
		}
		if item.RunnableMs > 0 {
			fields = append(fields, fmt.Sprintf("runnable=%.3fms", item.RunnableMs))
		}
		if item.SleepMs > 0 {
			fields = append(fields, fmt.Sprintf("sleep=%.3fms", item.SleepMs))
		}
		if item.DStateMs > 0 {
			fields = append(fields, fmt.Sprintf("d_state=%.3fms", item.DStateMs))
		}
		if item.IOWaitMs > 0 {
			fields = append(fields, fmt.Sprintf("io_wait=%.3fms", item.IOWaitMs))
		}
		if item.LineStart > 0 {
			if item.LineEnd > item.LineStart {
				fields = append(fields, fmt.Sprintf("lines=%d-%d", item.LineStart, item.LineEnd))
			} else {
				fields = append(fields, fmt.Sprintf("lines=%d", item.LineStart))
			}
		}
		parts = append(parts, strings.Join(fields, ","))
	}
	return strings.Join(parts, ";")
}

func traceQueryWriteOccurrenceRows(b *strings.Builder, label string, rank int, thread tracequery.ThreadRef, items []tracequery.WakeupCausalOccurrence) {
	if b == nil || len(items) == 0 {
		return
	}
	for _, item := range items {
		rankField := ""
		if rank > 0 {
			rankField = fmt.Sprintf(" rank=%d", rank)
		}
		projection := traceQueryProjectedActualFields(item.ProjectedImpactMs, item.ProjectedTotalMs, item.ActualImpactMs, item.ActualTotalMs, item.ActualWindow.StartTs, item.ActualWindow.EndTs)
		fmt.Fprintf(b, "  %s%s thread=%s window=%.6f..%.6f dominant_state=%s impact=%.3fms total=%.3fms target_impact=%.3fms%s fragments=%d switches=%d max_segment=%.3fms p95_segment=%.3fms running=%.3fms runnable=%.3fms sleep=%.3fms d_state=%.3fms io_wait=%.3fms lines=%d-%d — %s\n",
			label, rankField, traceThreadLabel(thread), item.Window.StartTs, item.Window.EndTs, sanitizeForBanner(item.DominantState),
			item.DominantImpactMs, item.TotalMs, item.TargetBlockedMs, projection, item.FragmentCount, item.StateSwitches, item.MaxSegmentMs, item.P95SegmentMs,
			item.RunningMs, item.RunnableMs, item.SleepMs, item.DStateMs, item.IOWaitMs, item.LineStart, item.LineEnd, sanitizeForBanner(item.Summary))
	}
}

// traceQueryTypedObservations projects the typed product of the executed view
// into ledger-ready observation rows. idScope is appended to the per-result
// namespace so multi-window results (one ToolResult carrying several bounded
// child runs) keep distinct row IDs.
// traceQueryWindowStateBoundaryFoldSuffix renders the ANSWERFACE-1 件2
// (§29.140 G6) boundary-fold disclosure tokens for a target_window_states
// text face: " head_carry=<lane>:<ms>ms" for the window-head prefix carried
// from the recovered pre-window scheduler state, " tail_open=<lane>:<ms>ms"
// for the window-tail suffix flushed from the final open interval. Empty when
// the account has no boundary-extrapolated component — the values are already
// inside the named lane totals (disclosure only, never addends).
func traceQueryWindowStateBoundaryFoldSuffix(account *tracequery.TargetWindowStateAccount) string {
	if account == nil {
		return ""
	}
	var b strings.Builder
	if account.HeadCarryMs > 0 && strings.TrimSpace(account.HeadCarryState) != "" {
		fmt.Fprintf(&b, " head_carry=%s:%.3fms", account.HeadCarryState, account.HeadCarryMs)
	}
	if account.TailOpenMs > 0 && strings.TrimSpace(account.TailOpenState) != "" {
		fmt.Fprintf(&b, " tail_open=%s:%.3fms", account.TailOpenState, account.TailOpenMs)
	}
	return b.String()
}

// traceQueryTargetWindowStatesAccount resolves the run's four-state account —
// the frame-bundle copy first (authoritative anchor-window form), else the
// §29.27② 常态发布 top-level copy (SMR-1 修复轮 引擎件①).
func traceQueryTargetWindowStatesAccount(result tracequery.Result) *tracequery.TargetWindowStateAccount {
	if result.FrameRootCauseBundle != nil && result.FrameRootCauseBundle.TargetWindowStates != nil {
		return result.FrameRootCauseBundle.TargetWindowStates
	}
	return result.TargetWindowStates
}

func traceQueryTypedObservations(result tracequery.Result, sourceLabel, payloadRef, rawRef, idScope string, observedAt time.Time, query ...tracequery.Query) []types.ObservationRecord {
	result = traceQueryPriorityResultForPublication(result)
	ref := traceQueryObservationPublicationSource(result, sourceLabel, payloadRef, rawRef, idScope, query...)
	scope := traceQueryObservationScope(result, payloadRef, rawRef)
	if strings.TrimSpace(idScope) != "" {
		scope += ":" + strings.TrimSpace(idScope)
	}
	if publicationScope := traceQueryObservationPublicationScope(ref); publicationScope != "" {
		scope = publicationScope
	}
	at := observedAt.Format("2006-01-02T15:04:05Z07:00")
	var out []types.ObservationRecord
	if joint := result.FrameJoint; joint != nil {
		out = append(out, traceQueryJointFrameObservation(joint, ref, scope, at, payloadRef))
	}
	if diagnosis := result.FrameBlockingDiagnosis; diagnosis != nil {
		out = append(out, types.ObservationRecord{ID: "trace_query:" + scope + "#frame_blocking_diagnosis",
			Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query",
			Role: types.AnswerAggregateRoleSupportingCoverage, GroundingPolicy: types.ClaimGroundingHard,
			SourceRef: ref, Span: diagnosis.Window, Subject: types.RuntimeWakeupThreadLabel(diagnosis.Target),
			Predicate: "frame_blocking_diagnosis", Summary: "Measured waiter, peer and same-interval scheduler and work evidence",
			SupportRefs: []string{payloadRef}, ObservedAt: at, Scope: scope, TraceBlockingDiagnosis: diagnosis})
	}
	out = append(out, workbenchFunctionBreakdownObservations(result, ref, scope, at)...)
	out = append(out, traceQueryEventSearchInventoryObservation(result, ref, at, query)...)
	out = append(out, traceQueryUnpositionedMeasurementsObservations(result, ref, scope, at)...)
	out = append(out, traceQuerySchedulerWakeEventObservations(result.Events, ref, scope, at, result.EventSearchCoverage)...)
	out = append(out, traceQueryProcessProfileObservations(result.ProcessProfile, ref, scope, at)...)
	out = append(out, traceQueryProcessMeasurementsObservations(result.ProcessMeasurements, ref, scope, at)...)
	out = append(out, traceQueryMeasurementsObservations(result.Measurements, ref, scope, at)...)
	out = append(out, traceQueryTransactionHandoffsObservations(result.TransactionHandoffs, ref, scope, at)...)
	out = append(out, traceQueryPreferredFrameRateObservations(result.PreferredFrameRate, ref, scope, at)...)
	out = append(out, traceQueryCPUStateFrequencyObservations(result.CPUStateFrequency, ref, scope, at)...)
	out = append(out, traceQueryMarkNativeTimelineFaces(result, traceQueryNativeTimelineObservations(result, ref, scope, at))...)
	out = append(out, traceQueryResourceStackObservations(result.ResourceStack, ref, scope, at)...)
	out = append(out, traceQueryPerfSamplingTreeObservations(result.PerfSamplingTree, ref, scope, at, result)...)
	out = append(out, traceQueryRenderingCandidatesObservations(result.RenderingCandidates, ref, scope, at)...)
	out = append(out, types.MarkTraceWindowTableFace(traceQueryLaunchInstancesObservations(result.LaunchInstances, ref, scope, at), result.WindowTableFaces().Launch)...)
	if stats := result.WindowStats; stats != nil && stats.WakeupTargetCPUIntegrity != nil {
		integrity := stats.WakeupTargetCPUIntegrity
		if integrity.Status == tracequery.WakeupTargetCPUIntegritySuspectedDegradedAllZero &&
			integrity.ObservedCount > 0 && integrity.ZeroCount == integrity.ObservedCount &&
			integrity.EmitterCPUCount >= 2 {
			out = append(out, types.ObservationRecord{
				ID:              fmt.Sprintf("trace_query:%s#wakeup_target_cpu_integrity", scope),
				Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:        "trace_query",
				Role:            types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy: types.ClaimGroundingHard,
				ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
				SourceRef:       ref,
				Span: types.ObservationSpan{
					StartTs: stats.Window.StartTs,
					EndTs:   stats.Window.EndTs,
				},
				ClaimKey:  fmt.Sprintf("wakeup_target_cpu_integrity:%.6f..%.6f", stats.Window.StartTs, stats.Window.EndTs),
				Subject:   "sched_wakeup.target_cpu",
				Predicate: "wakeup_target_cpu_integrity",
				Object:    integrity.Status,
				Value:     strconv.Itoa(integrity.ObservedCount),
				Unit:      "events",
				Summary: fmt.Sprintf("in-window wakeup target_cpu integrity advisory: %d/%d valid values are zero while events originate on %d CPUs; exact same/cross-CPU placement conclusions are not authoritative in this window",
					integrity.ZeroCount, integrity.ObservedCount, integrity.EmitterCPUCount),
				RichNotes: traceQueryTypedKVNotes([][2]string{
					{types.TraceNoteKeyWakeupTargetCPUIntegrityStatus, integrity.Status},
					{types.TraceNoteKeyWakeupTargetCPUObservedCount, strconv.Itoa(integrity.ObservedCount)},
					{types.TraceNoteKeyWakeupTargetCPUZeroCount, strconv.Itoa(integrity.ZeroCount)},
					{types.TraceNoteKeyWakeupTargetCPUEmitterCPUCount, strconv.Itoa(integrity.EmitterCPUCount)},
					{types.TraceNoteKeyWakeupTargetCPUPlacementAuthority, "advisory_suspected_degraded;raw_rows_preserved;strong_same_cross_cpu_conclusion_withheld"},
				}),
				ObservedAt: at,
				Confidence: 1,
			})
		}
	}
	if perf := traceQueryResultPrimaryPerfContext(result); perf != nil && perf.SampleCount > 0 {
		lineStart, lineEnd := traceQueryPerfContextLineRange(perf)
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#perf_sample_statistical_caliber", scope),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
			ClaimKey:        "perf_sample_statistical_caliber",
			Subject:         "perf_sample_population",
			Predicate:       "perf_sample_statistical_caliber",
			Object:          traceQueryPerfObservedRankScope(perf),
			Value:           strconv.Itoa(perf.SampleCount),
			Unit:            "samples",
			Summary:         fmt.Sprintf("observed perf sample population=%d; workload-hotspot inference and temporal coverage are not established by this population alone", perf.SampleCount),
			RichNotes: traceQueryTypedKVNotes([][2]string{{
				types.TraceNoteKeyPerfStatisticalCaliber,
				traceQueryPerfStatisticalCaliber(perf),
			}}),
			SupportRefs: traceQueryPerfContextSupportRefs(ref, perf),
			ObservedAt:  at,
			Confidence:  1,
		})
	}

	if selection := result.ThreadSelection; selection != nil && selection.NameMismatch {
		subject := traceThreadLabel(selection.Selected)
		notes := traceQueryTypedKVNotes([][2]string{
			{"selector_status", selection.Status},
			{types.TraceNoteKeyRequestedPID, traceQueryTypedCount(selection.RequestedPID)},
			{types.TraceNoteKeyRequestedName, selection.RequestedName},
			{types.TraceNoteKeySelectedThread, subject},
			{types.TraceNoteKeyRouting, selection.Routing},
			{types.TraceNoteKeyNameCandidates, traceQueryThreadCandidateRoster(selection.NameCandidates)},
			{"name_candidate_role_authority", "none"},
		})
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#thread_selector_resolution", scope),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			ClaimKey:        "thread_selector_resolution:" + subject,
			Subject:         subject,
			Predicate:       "thread_selector_exact_name_mismatch",
			Object:          selection.RequestedName,
			Summary:         fmt.Sprintf("exact TID %s remains selected; requested name %q matched diagnostic candidate(s) %s", subject, selection.RequestedName, traceQueryThreadCandidateRoster(selection.NameCandidates)),
			RichNotes:       notes,
			ObservedAt:      at,
			Confidence:      1,
		})
	}

	for i, suppression := range result.LifecycleSuppressions {
		notes := traceQueryTypedKVNotes([][2]string{
			{"conflict_tid", traceQueryTypedCount(suppression.ConflictTID)},
			{"signal", suppression.Signal},
			{"boundary_line", traceQueryTypedCount(suppression.BoundaryLine)},
			{"boundary_ts", traceQueryTypedPositiveTimestamp(suppression.BoundaryTs)},
			{"scope", suppression.Scope},
			{"affects_target", strconv.FormatBool(suppression.AffectsTarget)},
			{"affected_lanes", strings.Join(suppression.AffectedLanes, ",")},
			{"preserved_lanes", strings.Join(suppression.PreservedLanes, ",")},
			{"frame_ownership_status", suppression.FrameOwnershipStatus},
			{"candidate_selectors", strings.Join(suppression.CandidateSelectors, ",")},
			{"suggested_queries", strings.Join(suppression.SuggestedQueries, "|")},
		})
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#lifecycle_suppression:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span: types.ObservationSpan{
				LineStart: suppression.PreviousLine,
				LineEnd:   suppression.BoundaryLine,
				StartTs:   suppression.BoundaryTs,
				EndTs:     suppression.BoundaryTs,
			},
			ClaimKey:   fmt.Sprintf("thread_lifecycle_suppression:%d:%.6f", suppression.ConflictTID, suppression.BoundaryTs),
			Subject:    fmt.Sprintf("pid=%d", suppression.ConflictTID),
			Predicate:  "thread_incarnation_suppression",
			Object:     suppression.Scope,
			Summary:    fmt.Sprintf("task-incarnation boundary for tid=%d at line=%d ts=%.6f withdraws %s while preserving %s", suppression.ConflictTID, suppression.BoundaryLine, suppression.BoundaryTs, strings.Join(suppression.AffectedLanes, ","), strings.Join(suppression.PreservedLanes, ",")),
			RichNotes:  notes,
			ObservedAt: at,
			Confidence: 1,
		})
	}

	if result.FrameRootCauseBundle != nil && result.FrameRootCauseBundle.TargetResolution != nil &&
		(result.FrameRootCauseBundle.TargetResolution.Target.PID > 0 || strings.TrimSpace(result.FrameRootCauseBundle.TargetResolution.Target.Comm) != "") {
		resolution := result.FrameRootCauseBundle.TargetResolution
		lineStart, lineEnd := 0, 0
		startTs, endTs := resolution.Window.StartTs, resolution.Window.EndTs
		if resolution.SelectedFrame != nil {
			lineStart = resolution.SelectedFrame.StartLine
			lineEnd = resolution.SelectedFrame.EndLine
			if resolution.SelectedFrame.Window.StartTs > 0 {
				startTs = resolution.SelectedFrame.Window.StartTs
			}
			if resolution.SelectedFrame.Window.EndTs > resolution.SelectedFrame.Window.StartTs {
				endTs = resolution.SelectedFrame.Window.EndTs
			}
		}
		notes := traceQueryTypedKVNotes([][2]string{
			{types.TraceNoteKeySource, resolution.Source},
			{"target_scope", resolution.TargetScope},
			{"process_id", traceQueryTypedCount(resolution.ProcessID)},
			{"membership_authority", resolution.MembershipAuthority},
			{"target_role", traceQueryFrameRole(resolution.TargetRoleAuthority)},
			{"target_role_kind", traceQueryFrameRoleKind(resolution.TargetRoleAuthority)},
			{"target_role_source", traceQueryFrameRoleSource(resolution.TargetRoleAuthority)},
			{"target_role_confidence", traceQueryFrameRoleConfidence(resolution.TargetRoleAuthority)},
			{types.TraceNoteKeyWindowSource, resolution.WindowSource},
			{types.TraceNoteKeyWindow, traceQueryTypedTimeWindow(resolution.Window)},
			{"candidate_count", traceQueryTypedCount(len(resolution.Candidates))},
		})
		if resolution.SelectedFrame != nil {
			notes = append(notes, traceQueryTypedKVNotes([][2]string{
				{"selected_role", resolution.SelectedFrame.Role},
				{"selected_role_kind", traceQueryFrameRoleKind(resolution.SelectedFrame.RoleAuthority)},
				{"selected_role_source", traceQueryFrameRoleSource(resolution.SelectedFrame.RoleAuthority)},
				{"selected_role_confidence", traceQueryFrameRoleConfidence(resolution.SelectedFrame.RoleAuthority)},
				{"selected_phase", resolution.SelectedFrame.Phase},
				{"selected_target_scope", resolution.SelectedFrame.TargetScope},
				{"selected_process_id", traceQueryTypedCount(resolution.SelectedFrame.ProcessID)},
				{"selected_membership_authority", resolution.SelectedFrame.MembershipAuthority},
				{"selected_frame_id", resolution.SelectedFrame.FrameID},
				{"selected_name", resolution.SelectedFrame.Name},
			})...)
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#frame_target_resolution", scope),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span: types.ObservationSpan{
				LineStart: lineStart,
				LineEnd:   lineEnd,
				StartTs:   startTs,
				EndTs:     endTs,
			},
			ClaimKey:    "frame_target_resolution:" + firstNonEmptyTraceString(traceThreadLabel(resolution.Target), resolution.Source),
			Subject:     traceThreadLabel(resolution.Target),
			Predicate:   "frame_target_resolution",
			Object:      resolution.Source,
			Summary:     fmt.Sprintf("frame target resolved as %s from %s", traceThreadLabel(resolution.Target), resolution.Source),
			RichNotes:   notes,
			SupportRefs: traceQueryObservationSupportRefs(ref, lineStart, lineEnd),
			ObservedAt:  at,
			Confidence:  resolution.Confidence,
		})
	}

	// §29.27② (COV-4, 2026-07-11) + 常态发布 (SMR-1 修复轮 引擎件①,
	// 2026-07-13): the focused thread's full-window state partition — one
	// typed projection-level record per run (bundle copy authoritative,
	// generic target-anchored runs publish through Result.TargetWindowStates).
	// The compile admits it only when its selected_window matches the
	// resolved anchor window; the display renders the four-state account only
	// when Σ(states) balances the window (不平衡拒渲不造数).
	targetAccountFrom := len(out)
	if account := traceQueryTargetWindowStatesAccount(result); account != nil {
		subject := traceThreadLabel(account.Thread)
		if strings.TrimSpace(subject) != "" && account.TotalMs > 0 {
			workStatus, workValue, work := traceQueryRunningWorkMeasurement(account)
			notes := traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeyRunning, fmt.Sprintf("%.3f", account.RunningMs)},
				{types.TraceNoteKeyRunnable, fmt.Sprintf("%.3f", account.RunnableMs)},
				{types.TraceNoteKeySleep, fmt.Sprintf("%.3f", account.SleepMs)},
				{types.TraceNoteKeyDState, fmt.Sprintf("%.3f", account.DStateMs)},
				{types.TraceNoteKeyIOWait, fmt.Sprintf("%.3f", account.IOWaitMs)},
				{types.TraceNoteKeySleepIOWait, fmt.Sprintf("%.3f", account.SleepIOWaitMs)},
				{types.TraceNoteKeyTotal, fmt.Sprintf("%.3f", account.TotalMs)},
				// The base partition and its exact ruler lead together.
				// Optional refinement/join and carry-in disclosures cannot
				// displace the window from a bounded observation preview.
				{types.TraceNoteKeyWindowMS, fmt.Sprintf("%.3f", account.WindowMs)},
				{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(account.Window)},
				{types.TraceNoteKeyDeterministicRunning, workValue},
				{types.TraceNoteKeyDeterministicRunningStatus, workStatus},
				{types.TraceNoteKeyDeterministicRunningScopeID, account.RunningWorkScopeID},
				// ANSWERFACE-1 件2 (§29.140 G6): boundary-fold disclosure
				// quartet — zero-dropped by the typed KV builder when absent.
				{types.TraceNoteKeyHeadCarryMS, traceQueryObservationMSValue(account.HeadCarryMs)},
				{types.TraceNoteKeyHeadCarryState, account.HeadCarryState},
				{types.TraceNoteKeyTailOpenMS, traceQueryObservationMSValue(account.TailOpenMs)},
				{types.TraceNoteKeyTailOpenState, account.TailOpenState},
				{types.TraceNoteKeyTargetCPURunningRosterTotal, strconv.Itoa(account.RunningCPURosterTotal)},
				{types.TraceNoteKeyTargetCPURunningRosterEmitted, strconv.Itoa(account.RunningCPURosterEmitted)},
				{types.TraceNoteKeyTargetCPURunningRosterStatus, account.RunningCPURosterStatus},
				{types.TraceNoteKeyTargetCPURunningAssignmentStatus, account.RunningCPUAssignmentStatus},
				{types.TraceNoteKeyTargetCPURunningUnknownMS, fmt.Sprintf("%.3f", account.RunningCPUUnknownMs)},
				{types.TraceNoteKeyTargetCPURunningOverflowMS, fmt.Sprintf("%.3f", account.RunningCPUOverflowMs)},
			})
			// WINFLAG-1 (b): the state-account Span copies the q-window ts
			// pair only when its start is determined — the line-anchored
			// unset (0,end) form publishes an absent pair (helper doc).
			accountSpanStartTs, accountSpanEndTs := traceQueryObservationWindowSpanTs(account.Window)
			out = append(out, types.ObservationRecord{
				ID:                 fmt.Sprintf("trace_query:%s#target_window_states", scope),
				MeasurementSources: types.TraceSchedulerMeasurementSourcesFromDomain(account.MeasurementDomain),
				Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:           "trace_query",
				Role:               types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy:    types.ClaimGroundingHard,
				ProvenanceLane:     types.ObservationProvenanceArtifactSpan,
				SourceRef:          ref,
				Span: types.ObservationSpan{
					LineStart: account.LineStart,
					LineEnd:   account.LineEnd,
					StartTs:   accountSpanStartTs,
					EndTs:     accountSpanEndTs,
				},
				ClaimKey:  "target_window_states:" + subject,
				Subject:   subject,
				Predicate: "target_window_states",
				Object:    "state_partition",
				Value:     traceQueryObservationMSValue(account.TotalMs),
				Unit:      "ms",
				Summary: fmt.Sprintf("target_window_states %s running=%.3fms runnable=%.3fms sleep=%.3fms d_state=%.3fms io_wait=%.3fms sleep_io_wait=%.3fms io_wait_caliber=scheduler_marked_only io_wait_zero_scope=no_matching_scheduler_marker_only other_io_mechanisms=not_assessed_by_state_partition sleep_mechanism=unproven completion_closed_s_io_wait=separate_typed_ruler total=%.3fms %s%s window=%.6f..%.6f window_ms=%.3f",
					subject, account.RunningMs, account.RunnableMs, account.SleepMs, account.DStateMs, account.IOWaitMs, account.SleepIOWaitMs, account.TotalMs, work, traceQueryWindowStateBoundaryFoldSuffix(account), account.Window.StartTs, account.Window.EndTs, account.WindowMs),
				RichNotes:   notes,
				SupportRefs: traceQueryObservationSupportRefs(ref, account.LineStart, account.LineEnd),
				ObservedAt:  at,
				Confidence:  0.8,
			})
			out = append(out, traceQueryTargetCPURunningObservations(account, result.WindowStats, subject, ref, scope, at)...)
			out = append(out, traceQueryTargetWindowWaitOccurrenceObservations(account, subject, ref, scope, at)...)
		}
	}
	types.MarkTraceWindowTableFace(out[targetAccountFrom:], result.WindowTableFaces().Target)
	out = append(out, traceQueryTypedIPCRequestCensusObservations(result.IPCGraph, ref, scope, at)...)

	// BLK §15.C ①: ONE physical lock span publishes exactly ONE observation.
	// The resolved lock rank row (subject=holder) and its critical_blocking
	// row (subject=waiter) are two lane views of the SAME folded span
	// (collectBlockingSpanRows feeds both) — publishing both minted two
	// crossed-direction 112.223ms rows out of one monitor_contention span (the
	// q6 E1/E3 "双向锁" shape). The rank record is the single publication (it
	// carries rank/tier/effective/drill and the subject_is_lock_holder lane)
	// and PORTS the twin's display-exclusive note families; the twin is then
	// skipped in the critical_blocking loop below. Typed span identity only
	// (kind + exact line range + unordered thread pair); a rank lock row that
	// never emits (row cap / empty guard) marks nothing, so its twin keeps
	// publishing — the fold never loses the span entirely. The
	// critical_blocking VIEW face (result JSON / banner / peer-chain card) is
	// untouched.
	lockTwins := traceQueryLockContentionTwinIndex(result.CriticalBlocking)
	lockSpanPublishedByRank := map[string]bool{}

	if result.RootCauseRank != nil {
		publishedItems := append([]tracequery.RootCauseRankItem(nil), result.RootCauseRank.Items...)
		target := result.RootCauseRank.Target
		targetCoordinate := types.TraceThreadCoordinate{TID: target.PID, TGID: target.TGID, Comm: target.Comm}
		// Rows that yielded their seat take the last record positions, behind
		// the absorbed rows, so every other record keeps its position and its
		// identity and the position limit below reaches the yielded rows
		// first.
		rankRows, _ := tracequery.RootCauseRankRecordOrder(publishedItems, result.RootCauseRank.AbsorbedItems)
		// HMC377 fix round 5: the board position of every seat that resolves
		// a share claim (the record identity below keys on the same position).
		shareHolderPositions := traceQueryShareHolderPositions(rankRows)
		for i, item := range rankRows {
			if !traceQueryRankRecordEmitted(i, item) {
				continue
			}
			rank := item.Rank
			if rank <= 0 && strings.TrimSpace(item.Tier) == "" {
				// Positional backfill for legacy identity-less rows only
				// (hand-built fixtures / lanes that never ran
				// assignRootCauseRanksAndTiers — those carry no Tier). An
				// engine row always wears a Tier, and its Rank=0 is the
				// deliberate G9 no-board-seat signal (target_self_state /
				// data_gap rows — 复核 P1-2 restored periodic-row ordinals,
				// §28.1 user ruling 2026-07-09): resurrecting an ordinal here
				// would re-badge the
				// row on the projection face — 三面同源, the engine ordinal is
				// the only ordinal.
				rank = i + 1
			}
			tier := firstNonEmptyTraceString(item.Tier, traceQueryRootCauseTierLabel(rank))
			notes := traceQueryTypedOccurrenceWindowRichNotes(item.OccurrenceWindows)
			var valueContext []types.ObservationValueContext
			if strings.TrimSpace(item.Type) == "io_pressure" {
				notes = append(notes, traceQueryTypedIOPressureRankAuthorityNotes(rank, tier, item)...)
				valueContext = traceQueryIOActivityValueContext()
			} else {
				notes = append(notes, traceQueryTypedPriorityRichNotes(rank, tier, item.Type, item.Source, item.Causality, item.ChainDepth, item.Score, item.ImpactMs, item.CumulativeImpactMs, traceQueryRootCauseEffectiveImpact(item), item.TargetImpactMs, item.ProjectedImpactMs, item.ActualImpactMs, item.ActualTotalMs, item.ActualStartTs, item.ActualEndTs)...)
			}
			if traceQueryRootCauseItemRelevance(item) == "background" {
				if _, measured := traceQueryBackgroundPublishedMeasurement(item); measured {
					// Display-only provenance of the published value, not a new
					// causal credential or permission to add it to the target wait.
					notes = append(notes, types.TraceNoteKeyRankValueCaliber+"="+types.TraceRankValueCaliberNativeDuration)
				}
			}
			if item.BackgroundRank > 0 && traceQueryRootCauseItemIsSemanticSpanWork(item.Type) {
				// DCS E6 double gate (ledger §23.1 ruling ③, 2026-07-08): a
				// NON-CHAIN semantic compile span row publishes its typed
				// background-board position — the skill-tier mention
				// obligation reads background_rank<=3, never a prose count.
				notes = append(notes, fmt.Sprintf("%s=%d", types.TraceNoteKeyBackgroundRank, item.BackgroundRank))
			}
			if (tier == tracequery.RootCauseTierContextOnly && !item.PeriodicSource) ||
				traceQueryRootCauseItemRelevance(item) == "background" {
				// A context-only row's ZERO attribution is authoritative and must
				// survive the positive-only note filter. Raw Impact/Cumulative are
				// display evidence, never a fallback cause magnitude.
				// Background rows use the same explicit sentinel: their raw
				// occupancy remains useful context, but only an on-chain credential
				// may publish positive effective attribution.
				// RANKDIS-M18: a composite-score row (io_pressure sits in the
				// closed matrix's context_only set) publishes its sentinel on
				// the *_score twin — one row emits exactly one key family; the
				// projection's presence union reads both.
				sentinelKey := types.TraceNoteKeyEffectiveImpactMS
				if tracequery.CausalTokenCompositeValueWire(strings.TrimSpace(item.Type)) {
					sentinelKey = types.TraceNoteKeyEffectiveImpactScore
				}
				notes = append(notes, fmt.Sprintf("%s=%.3f", sentinelKey, 0.0))
			}
			notes = append(notes, traceQueryTypedRootCauseStateRichNotesForPublished(item)...)
			notes = append(notes, traceQueryShareClaimsNotes(item, shareHolderPositions)...)
			notes = append(notes, traceQueryTypedRootCauseIOPressureRichNotes(item)...)
			// CR-3 件③ P11 (2026-07-12, 冷读案8): the seat's process
			// attribution — the trace-published tgid plus the resolved owning
			// process comm (engine-stamped; absence never guesses).
			if item.Thread.TGID > 0 {
				notes = append(notes, fmt.Sprintf("%s=%d", types.TraceNoteKeyTGID, item.Thread.TGID))
				if pc := strings.TrimSpace(item.ProcessComm); pc != "" {
					notes = append(notes, types.TraceNoteKeyProcessComm+"="+sanitizeForBanner(pc))
				}
			}
			if item.RunnableBelowRTPreempted {
				// SYM-2 (§24.17 R2, 2026-07-08): the typed below-RT preemption
				// disclosure travels to the projection compile for the 行2
				// 「(优先级低于RT)」 tail — emitted only when the engine minted
				// it (absence never guesses).
				notes = append(notes, types.TraceNoteKeyRunnableBelowRTPreempted+"=true")
			}
			// VS-1 (§7.8): the rank row that carries the discounted effective
			// impact publishes the same typed periodic notes as its backing
			// wakeup_causal_aggregate, so the projection labels the row and the
			// discounted attribution never shows up unexplained.
			notes = append(notes, traceQueryTypedPeriodicSourceRichNotes(item.PeriodicSource, item.DetectedPeriodMs, item.LatenessMs, traceQueryRootCauseEffectiveImpact(item), false, item.PeriodicTimerCaller)...)
			// VS-2 (§7.10): the rank row that fronts a running-dominant
			// on-chain node carries the same typed supply-fold notes as its
			// backing causal impact/aggregate, so the projection's decision
			// table works on the lead row too.
			notes = append(notes, traceQueryTypedSupplyFoldRichNotes(item.SupplyFoldBasis, item.SupplyFoldDeficitMs, item.SupplyFoldIdealMs)...)
			// G10-EN 根修 (QH2-A, 2026-07-14): the witness component quintet
			// rides beside the legacy zh string (per-lane wording source).
			hscHolder, hscOwnerTid, hscQueuedMs, hscSpanMs, hscLines := traceQueryHolderSelfContradictionNoteValues(item.HolderSelfContradictionParts)
			notes = append(notes, traceQueryTypedKVNotes([][2]string{
				// F1: root_cause rows have no Span ts at all — the selected
				// query window (RootCauseRankResult.Window = q.TimeStart/TimeEnd)
				// travels via the same typed note as wakeup_causal_aggregate.
				// §21.1 CWD-2 ② (cmp_01 C7 产端半场): a window_stats-derived
				// rank row additionally carries its own typed stats-window
				// identity — when the result envelope has no window, the
				// row-level identity keeps the note alive on the SAME key and
				// format, so the projection's window-base lanes (density /
				// coverage / mixed-window gates) can engage instead of
				// silently projecting a window-1 stats row into a window-2
				// anchored tree. The result window wins byte-identically
				// whenever both exist; no identity anywhere → no note (the
				// display side never guesses a window base).
				{types.TraceNoteKeySelectedWindow, firstNonEmptyTraceString(
					traceQuerySelectedWindowNoteValue(result.RootCauseRank.Window),
					traceQuerySelectedWindowNoteValue(tracequery.TimeWindow{StartTs: item.StatsWindowStartTs, EndTs: item.StatsWindowEndTs}))},
				// XLANE-3 件1 (§29.104.2 定谳③, 2026-07-16): the rank BOARD
				// identity triple's other two halves — the board's own target
				// subject (the result-level typed rank target, NOT this row's
				// ranked subject) and the engine params fingerprint. Same-window
				// different-target steps fused into one projection previously
				// rendered indistinguishable #N ordinal domains (donghu 形③:
				// 根因排序#1..#3 各×2, zero disambiguation). Zero-dropped when
				// the engine minted no target/fingerprint (absence never
				// guesses; legacy persisted records stay single-board).
				{types.TraceNoteKeyRankBoardTarget, traceThreadLabelOptional(result.RootCauseRank.Target)},
				{types.TraceNoteKeyRankBoardParams, result.RootCauseRank.BoardParamsFingerprint},
				{types.TraceNoteKeySubjectKind, item.SubjectKind},
				// G2 判据 typed 化 (§27.2/§28.1, 2026-07-09): the trace_gap
				// blind-spot criterion enum (no_sched_data / no_eligible_wait)
				// — set on Type=trace_gap rows only, zero-dropped elsewhere.
				// Hard-consumer tier since Wave-3.2 收尾: the projection
				// compile keys the ◇ row wording fork on it (constant, per the
				// contract-tier change protocol).
				{types.TraceNoteKeyTraceGapKind, item.TraceGapKind},
				// §7.30.3 D3: inversion rows publish the gated composition so
				// the projection can split the composite impact.
				{types.TraceNoteKeyGatedRunnable, traceQueryObservationMSValue(item.GatedRunnableMs)},
				{types.TraceNoteKeyGatedRunningDeficit, traceQueryObservationMSValue(item.GatedRunningDeficitMs)},
				// CAP (§26 C3): the discounted component's capability caliber.
				// CAP-2: the cluster-topology source rides beside it.
				{types.TraceNoteKeyGatedCapability, item.GatedCapabilitySource},
				{types.TraceNoteKeyGatedClusterTopology, item.GatedClusterTopology},
				// DISPHYG-3 件7: the gated freq_only cause token (twin of
				// fold_capability_freq_only_reason; empty zero-drops).
				{types.TraceNoteKeyGatedFreqOnlyReason, item.GatedCapabilityFreqOnlyReason},
				// §20 E-Gap⑤ (P0-E engine half, 2026-07-07): the gated TOTAL
				// rides the rank row's own note face under the SAME registered
				// key the wakeup_causal_impact face already publishes — single
				// source: the full-precision sum of the two typed components
				// IS the engine's PriorityInversionGatedMs (their sum by
				// construction), formatted once (no round3(a)+round3(b)
				// re-add). Projection-side parsing lands in the P0-A batch.
				{"priority_inversion_gated", traceQueryObservationMSValue(item.GatedRunnableMs + item.GatedRunningDeficitMs)},
				// Q4-A 修1 (§12.3-5): lock-lane rank rows publish the typed
				// contention semantics under the SAME registered blocking-family
				// keys the critical_blocking face uses (zero new hard-consumer
				// keys), plus the RCX① drill verdict and the Q4-B inherited
				// annotation (both NKR display tier, P0-A consumes).
				{types.TraceNoteKeyBlockingKind, item.BlockingKind},
				{types.TraceNoteKeyPeer, traceThreadLabelOptional(item.BlockingPeer)},
				{types.TraceNoteKeyHolderSite, item.HolderSite},
				// BLOCKFROM (§27.4 G13): the waiter-side blocking call site
				// rides next to the holder site, same registered family.
				{types.TraceNoteKeyBlockingFromSite, item.BlockingFromSite},
				// BLK §15.C: the resolved lock rank row's subject IS the holder,
				// so the projection must render a HOLD ("持锁阻塞") and steer the
				// next-step to the holder, never the reversed lock-WAIT the
				// waiter-subject critical_blocking row already publishes for the
				// SAME physical span.
				{types.TraceNoteKeySubjectIsLockHolder, traceQueryTypedBool(item.SubjectIsLockHolder)},
				// P0-E2a: holder-resolution origin + phantom payload tid audit.
				// LOCKNS-FIX 修补 件A: the typed presence verdict rides
				// beside them (明细持有者来历 presence 分句 fork).
				{types.TraceNoteKeyHolderSource, item.HolderSource},
				{types.TraceNoteKeyOwnerTidRaw, traceQueryTypedCount(item.OwnerTidRaw)},
				{types.TraceNoteKeyOwnerTidPresence, item.OwnerTidPresence},
				// LCK-2 (§18.E/§18.E.1): the typed ②×③ identity-unification
				// declaration and the process-level ns-span identity (display
				// tier; the host tgid never rides a peer PID).
				{types.TraceNoteKeyHolderNsUnification, item.HolderNsUnification},
				{types.TraceNoteKeyHolderHostProcess, item.HolderHostProcess},
				// P0-E 锁车道修2 (§24.9-C F2): hand-off chain witness (the
				// resolved holder is the FINAL holder, never whole-span) and
				// the self-contradiction demotion witness.
				{types.TraceNoteKeyHolderHandoff, strings.Join(item.HolderHandoff, " --> ")},
				{types.TraceNoteKeyHolderSelfContradiction, item.HolderSelfContradiction},
				{types.TraceNoteKeyHolderSelfContradictionHolder, hscHolder},
				{types.TraceNoteKeyHolderSelfContradictionOwnerTid, hscOwnerTid},
				{types.TraceNoteKeyHolderSelfContradictionQueuedMs, hscQueuedMs},
				{types.TraceNoteKeyHolderSelfContradictionSpanMs, hscSpanMs},
				{types.TraceNoteKeyHolderSelfContradictionLines, hscLines},
				{"drill_status", item.DrillStatus},
				{"inherited_target_blocked_ms", traceQueryObservationMSValue(item.InheritedTargetBlockedMs)},
				{types.TraceNoteKeyChainRelevance, item.ChainRelevance},
				// SELF-SEM (§29.61.1): the typed on-chain proof basis — the
				// display 「目标自身·确定性优化」 qualifier and the enrich keep arm
				// read exactly this marker (zero-dropped on legacy overlap rows).
				{types.TraceNoteKeyOnChainBasis, item.OnChainBasis},
				// P0-E CHAIN-PATH (ledger §22.1): the owning branch ordinal of
				// the chain impact this rank row was minted from — the display
				// tree keys its depth attach to (branch, depth); zero-dropped
				// when the row has no single branch identity.
				{types.TraceNoteKeyChainBranch, traceQueryTypedCount(item.ChainBranch)},
				// ONCHAIN-FIX-1 件1 (2026-07-18): the interval-less
				// identity-inheritance admission marker — emitted only while
				// the row still rides the on-chain lane (链上面与降道面不同行
				// 共存; the engine bit is an admission-time record and a later
				// lane adjudication moves the channel without editing history).
				{types.TraceNoteKeyChainIdentityInheritance, traceQueryTypedBool(item.ChainIdentityInheritance && strings.TrimSpace(item.ChainRelevance) == "on_chain")},
				// ONCHAIN-FIX-2 件1 (包络泛化, 2026-07-18): the rank-lane
				// envelope-tier honest word (same key, legend word and
				// display arm as the critical D/IO VIEW face — 零新词);
				// emitted only on the current keep-⛓ lane.
				{types.TraceNoteKeyChainCredentialEnvelopeLevel, traceQueryTypedBool(item.ChainCredentialEnvelopeLevel && strings.TrimSpace(item.ChainRelevance) == "on_chain")},
				// CHAINGUARD-1 件2 (2026-07-22): the engine census verdict —
				// THE one emission point (single shared helper, CHAINGUARD-F5
				// anti-divergence; the census population is rank seats only,
				// so no other producer may ever mint this key).
				traceQueryChainCredentialCensusNote(item),
				{types.TraceNoteKeyOverlap, traceQueryObservationMSValue(item.OverlapMs)},
				{"edge_count", traceQueryTypedCount(item.EdgeCount)},
				{"nearest_chain_thread", traceThreadLabelOptional(item.NearestChainThread)},
				{types.TraceNoteKeyNearestChainWindow, traceQueryTypedTimeWindow(item.NearestChainWindow)},
				{types.TraceNoteKeySpanName, item.SpanName},
				{types.TraceNoteKeySpanKind, item.SpanKind},
				{types.TraceNoteKeySpanCategory, item.SpanCategory},
				{types.TraceNoteKeySpanSubcategory, item.SpanSubcategory},
				{types.TraceNoteKeySemanticClass, item.SemanticClass},
				// RCM 家族合并族 (§24.7.1/§24.10, 2026-07-08): the engine
				// same-thread family-merge accounting travels on its OWN typed
				// keys — never the folded_* cross-thread wire-cap family (the
				// projection re-materializes these into the isolated
				// FamilyMember* lane, not MergedCount/MergedMaxMS).
				// member_roster joins with " | " (member keys may contain
				// commas); member_sum_ms appears only when the engine set it
				// (published value below the raw Σ — union/max disclosure).
				{types.TraceNoteKeyMemberCount, traceQueryTypedCount(item.MemberCount)},
				{types.TraceNoteKeyMemberMaxMS, traceQueryObservationMSValue(item.MemberMaxMs)},
				{types.TraceNoteKeyMemberMinMS, traceQueryObservationMSValue(item.MemberMinMs)},
				{types.TraceNoteKeyMemberSumMS, traceQueryObservationMSValue(item.MemberSumMs)},
				{types.TraceNoteKeyMemberFoldCaliber, item.MemberFoldCaliber},
				{types.TraceNoteKeyMemberRoster, strings.Join(item.MemberRoster, " | ")},
				// HMC377 own-work pricing: the roster's typed incompleteness
				// (zero-dropped when every member is listed) and the own-work
				// row's on-CPU share (zero-dropped on every other row).
				{types.TraceNoteKeyMemberNotListed, traceQueryTypedCount(item.MemberNotListedCount)},
				{types.TraceNoteKeyOwnWorkOnCPUMS, traceQueryObservationMSValue(item.OwnWorkOnCPUMs)},
				// XLANE-2 件1: the complete typed member line-range set of a
				// semantic family seat (all-or-nothing at the mint; "" drops).
				{types.TraceNoteKeyMemberLineRanges, strings.Join(item.MemberLineRanges, "|")},
				// SPANTOP-1 件1 (§29.131): the complete typed per-member
				// wall-clock list (same order/discipline; "" drops).
				{types.TraceNoteKeyMemberWallMS, strings.Join(item.MemberWallMs, "|")},
				// XLANE-2 件2 (裁定④): the self-gap seat's semantic-overlap
				// disclosure roster ("" on every other row — zero-dropped).
				{types.TraceNoteKeySelfGapSemanticOverlaps, traceQuerySelfGapSemanticOverlapsNote(item.SelfGapSemanticOverlaps)},
				// AXIOM-V2 (2026-07-18): the registry fix-direction attribute
				// (件1, "" = unresolved — zero-dropped), the cross-direction
				// overlap pair roster (件2, symmetric 互指 carrier) and the
				// 件3 audit disclosures (undisclosed pair type tokens + the
				// conservation violation finding; 立案素材, display parses
				// nothing from the latter two).
				{types.TraceNoteKeyFixDirection, item.FixDirection},
				{types.TraceNoteKeyCrossDirectionOverlaps, traceQueryCrossDirectionOverlapsNote(item.CrossDirectionOverlaps)},
				{types.TraceNoteKeyCrossDirectionOverlapUndisclosed, strings.Join(item.CrossDirectionOverlapUndisclosed, "|")},
				{types.TraceNoteKeyDirectionConservationExcess, traceQueryDirectionConservationNote(item.DirectionConservationExcess)},
				// P3MEASURE-1 (§29.169, 2026-07-20): the silent on-chain
				// measurement audit wire — display_only carrier, NO parsing
				// or rendering consumer anywhere (双不可见 pinned by the
				// flagship A/B); zero-dropped off the closed on-chain
				// population. Coverage discloses the measured counterexample
				// families (family ② honestly excluded this round).
				{types.TraceNoteKeyP3MCounterfactualValidMS, traceQueryObservationMSValue(item.P3MCounterfactualValidMs)},
				{types.TraceNoteKeyP3MCounterfactualInvalidMS, traceQueryObservationMSValue(item.P3MCounterfactualInvalidMs)},
				{types.TraceNoteKeyP3MEdgeWitnessedMS, traceQueryObservationMSValue(item.P3MEdgeWitnessedMs)},
				{types.TraceNoteKeyP3MDisposition, item.P3MDisposition},
				{types.TraceNoteKeyP3MCoverage, traceQueryP3MeasureCoverageNote(item.P3MDisposition)},
				// G1 跨车道对账 (§27.2-G1, 2026-07-09): the family-side canonical
				// identity — stamped by the engine only on a family row that
				// absorbed same-(thread,type family,window) critical_blocking
				// rows; the projection joins absorbed rows against it verbatim.
				{types.TraceNoteKeyRankFamilyKey, item.RankFamilyKey},
				// B7-T2 exact scheduler-state account identity. The
				// projection consumes only verbatim equality.
				{types.TraceNoteKeyStateAccountKey, item.StateAccountKey},
				// The same identity for a seat's measured account when its
				// price is not that measurement; never beside the key above.
				{types.TraceNoteKeyMeasuredStateAccountKey, traceQueryMeasuredStateAccountNote(item)},
				// B4 exact cross-type rank-seat reconciliation: the absorbed
				// io_burst_episode keeps publishing as a supporting observation
				// with the same generic marker pair the projection's single G1/B4
				// fold choke point consumes. No display-side re-derivation.
				{types.TraceNoteKeyAbsorbedByRankFamily, traceQueryTypedBool(item.AbsorbedByRankFamily)},
				{types.TraceNoteKeyAbsorbedInto, item.AbsorbedIntoFamily},
				// RCM 区分键族 (§24.9-B F3): typed inode/dev identity from the
				// rank item's own fields — never a Summary re-parse.
				{types.TraceNoteKeyInode, item.Inode},
				{types.TraceNoteKeyDev, item.Dev},
				{"perf_context", traceQueryPerfContextCompact(item.PerfContext)},
				{"perf_contexts", traceQueryPerfRoleContextsCompact(item.PerfContexts, 4)},
			})...)
			// BLK §15.C ①: this rank lock row IS the single publication of its
			// physical span — mark the span so the critical_blocking twin below
			// is skipped, and port the twin's display-exclusive note families
			// (richer form survives, same discipline as the
			// collectBlockingSpanRows fold). The port re-keys the twin's
			// peer-oriented families to subject_* (BLK-2 P1 — the twin's peer
			// is THIS record's subject) and stamps the typed lock_twin_folded
			// coverage witness (BLK-2 P2).
			if item.Type == "blocking_span" && item.BlockingKind != "" {
				if key := traceQueryLockContentionSpanKey(item.BlockingKind, item.LineStart, item.LineEnd, item.Thread, item.BlockingPeer); key != "" {
					lockSpanPublishedByRank[key] = true
					if twin, ok := lockTwins[key]; ok {
						notes = append(notes, traceQueryTypedLockTwinPortNotes(twin)...)
					}
				}
			}
			if item.YieldedSeatDisclosure() {
				// HMC378 R1: the row yielded its board seat and is published
				// without an ordinal, at the last record positions. The
				// engine's decision travels with the record so every bounded
				// consumer of the ledger can keep the disclosure behind the
				// records it listed without it (never decided from a name, a
				// claim key or a value downstream).
				notes = append(notes, types.TraceNoteKeyRankSeatYielded+"=true")
			}
			role := types.AnswerAggregateRolePrincipalAnswer
			grounding := types.ClaimGroundingHard
			provenance := types.ObservationProvenanceObservedDirectCause
			claimKey := "root_cause_" + tier
			predicate := claimKey
			if item.AbsorbedByRankFamily || tier == tracequery.RootCauseTierAbsorbed {
				// One physical segment already owns the principal rank seat. The
				// duplicate observation stays hard-grounded but supporting-only;
				// projection relocation plus the family stanza keep it lossless.
				role = types.AnswerAggregateRoleSupportingCoverage
				provenance = types.ObservationProvenanceArtifactSpan
				claimKey = "root_cause_absorbed"
				predicate = "root_cause_absorbed"
			} else if strings.TrimSpace(item.Type) == "missing_wakeup" ||
				tier == tracequery.RootCauseTierDataGap || tier == tracequery.RootCauseTierContextOnly ||
				tier == tracequery.RootCauseTierCaliberSide {
				// V2-P0 (2026-07-12): a ⌗ 口径旁栏 row (count/composite-score
				// caliber) left the ranking — like the blind-spot/context arms
				// it is never a principal answer; the typed
				// root_cause_caliber_side claim/predicate identity is
				// preserved verbatim.
				// EVAL-B27-MWAUTH1: missing_wakeup is the sibling absence
				// boundary — no matching sched_wakeup row was found in the
				// selected window. It remains lossless evidence but is never a
				// principal/direct-cause observation. 复核 P3-2 (2026-07-09): a data blind spot is NEVER a
				// principal answer — the role/provenance demote UNCONDITIONALLY
				// (the background arm below requires a foreground root cause,
				// so a foregroundless result used to keep the blind spot at
				// PrincipalAnswer/ObservedDirectCause against 数据盲区非成因).
				// The typed root_cause_data_gap claim/predicate identity is
				// preserved — never blurred into root_cause_background.
				role = types.AnswerAggregateRoleSupportingCoverage
				provenance = types.ObservationProvenanceArtifactSpan
			} else if !traceQueryRootCauseCanBePrincipal(item) {
				role = types.AnswerAggregateRoleSupportingCoverage
				provenance = types.ObservationProvenanceArtifactSpan
				switch traceQueryRootCauseItemRelevance(item) {
				case "adjacent":
					claimKey = "root_cause_adjacent"
					predicate = "root_cause_adjacent"
				case "background":
					claimKey = "root_cause_background"
					predicate = "root_cause_background"
				case "on_chain":
					claimKey = "root_cause_context_only"
					predicate = "root_cause_context_only"
				default:
					claimKey = "root_cause_unattributed"
					predicate = "root_cause_unattributed"
				}
			}
			observationValue := traceQueryObservationMSValue(item.ImpactMs)
			if strings.TrimSpace(item.Type) == "io_pressure" {
				// B1241: io_pressure carries a mixed-unit activity index, not a
				// wall-clock duration.  Preserve the uncapped index in the typed
				// observation value while the dedicated note/unit keep consumers
				// out of the generic ms/window/chain-account lanes.
				observationValue = traceQueryObservationMSValue(item.CumulativeImpactMs)
			}
			out = append(out, types.ObservationRecord{
				// Record identity keys on the POSITION (i+1), not the rank
				// ordinal: G9 rows without a board seat carry Rank=0, and a
				// rank-keyed ID would collide across them. Byte-identical to
				// the pre-G9 shape whenever every row carries an ordinal
				// (there rank == i+1 held by construction).
				ID: traceQueryRankRecordID(scope, i+1),
				TraceRankSubjects: &types.TraceRankSubjects{Target: targetCoordinate, Member: types.TraceThreadCoordinate{
					TID: item.Thread.PID, TGID: item.Thread.TGID, Comm: item.Thread.Comm,
				}},
				TracePriorityOverlap: item.PriorityOverlap.Clone(),
				MeasurementSources:   types.CloneTraceSchedulerMeasurementSources(item.MeasurementSources),
				IORequestEndpoints:   item.IORequestEndpoints.WithProjectionTarget(result.RootCauseRank.Target.PID, result.RootCauseRank.Target.TGID, result.RootCauseRank.Target.Comm),
				Origin:               types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:             "trace_query",
				Role:                 role,
				GroundingPolicy:      grounding,
				ProvenanceLane:       provenance,
				SourceRef:            ref,
				// P1-1 (SMR-1 修复轮, 2026-07-13): same wall-clock span emission
				// as the critical lane above (typed item fields, no re-derivation).
				Span: types.ObservationSpan{LineStart: item.LineStart, LineEnd: item.LineEnd,
					StartTs: item.StartTs, EndTs: item.EndTs},
				ClaimKey:  claimKey,
				Subject:   traceThreadLabel(item.Thread),
				Predicate: predicate,
				Object:    item.Type,
				Value:     observationValue,
				// 终判⑧ (§29.96.2, 2026-07-15): a composite-score row's digest
				// Unit publishes the typed caliber token instead of the ms lie
				// (值=X ms on a block_io_by_inode score) — same registry gate
				// as the QH2-A 站② rank-text word face; the wire field name
				// ("unit") stays unchanged (不改名关账). Every other caliber
				// keeps "ms" byte-identically.
				Unit:         traceQueryRankObservationUnit(item.Type),
				Summary:      firstNonEmptyTraceString(item.Summary, traceQueryRootCausePositionWord(tier, rank, traceQueryRootCauseItemRelevance(item))+" ("+item.Type+")"),
				RichNotes:    notes,
				ValueContext: valueContext,
				SupportRefs:  traceQueryObservationSupportRefs(ref, item.LineStart, item.LineEnd),
				ObservedAt:   at,
				Confidence:   item.Confidence,

				// HMC377 R-377-11 ③: the own-work account identity and part
				// (nil on every row outside an own-work account).
				TraceOwnWorkAccount: traceQueryOwnWorkAccountRef(item.OwnWorkAccount, item.OwnWorkAccountPart),
			})
		}
	}

	// SPANVIS-1 (2026-07-19): the pure-advisory business-span mention face —
	// one side-channel record per admitted on-chain family (the projection
	// compile routes them past node classification; no seat/ordinal is ever
	// minted from them).
	out = append(out, traceQueryTypedBusinessSpanMentionObservations(result.RootCauseRank, ref, scope, at)...)

	// PARTSPLIT-1 (§29.150④, 2026-07-19): the R4-mirror refusal disclosure
	// side channel — one non-seat record per refused gated composite seat
	// (same side-channel routing: no node, no seat, no ordinal).
	out = append(out, traceQueryTypedGatedCompositeEdgeShareObservations(result.RootCauseRank, ref, scope, at)...)

	// RULER2-1 (§29.150②, 2026-07-19): the self runnable two-ruler accounting
	// side channel — at most one non-seat record per rank result (same
	// side-channel routing: no node, no seat, no ordinal).
	out = append(out, traceQueryTypedSelfRunnableTwoRulerObservations(result.RootCauseRank, ref, scope, at)...)

	// SELFRUN-DISC (§29.192① (b), 2026-07-21): the self supply-fold 「量不了」
	// absence disclosure side channel — at most one non-seat record per rank
	// result (same side-channel routing: no node, no seat, no ordinal).
	out = append(out, traceQueryTypedSelfRunningFoldUnmeasuredObservations(result.RootCauseRank, ref, scope, at)...)

	evidenceFactCap := traceQueryWidthTypedEvidenceFactCap()
	windowStatsStart := len(result.EvidencePack) - result.BundleWindowStatsEvidenceCount
	bundleBinderFacts := 0
	for i, fact := range result.EvidencePack {
		if i >= windowStatsStart {
			if i-windowStatsStart >= evidenceFactCap {
				break
			}
		} else if result.View == "frame_root_cause_bundle" && fact.Predicate == "binder_ipc" {
			// Retain the standalone Binder evidence budget alongside the
			// bundle's existing facts.
			if bundleBinderFacts >= evidenceFactCap {
				continue
			}
			bundleBinderFacts++
		} else if i >= evidenceFactCap {
			if result.View != "frame_root_cause_bundle" {
				break
			}
			continue
		}
		if strings.TrimSpace(fact.Subject) == "" && strings.TrimSpace(fact.Summary) == "" {
			continue
		}
		summary := fact.Summary
		claim := "evidence_fact:" + firstNonEmptyTraceString(fact.Predicate, fact.Subject)
		var notes []string
		if storage := traceQueryStorageGroupForFact(result, fact); storage != nil {
			summary = traceQueryTypedStorageLatencySummary(*storage)
			claim += ":" + traceQueryStorageGroupClaim(*storage)
			notes = traceQueryStorageDistributionNotes(*storage, *result.WindowStats)
		}
		// The mirror of a typed lock rank row carries that row's blocking
		// kind and holder role under the rank record's own note keys, so both
		// records are worded the same way. Both are empty on every other
		// fact, which gains no note.
		notes = append(notes, traceQueryTypedKVNotes([][2]string{
			{types.TraceNoteKeyBlockingKind, fact.BlockingKind},
			{types.TraceNoteKeySubjectIsLockHolder, traceQueryTypedBool(fact.SubjectIsLockHolder)},
		})...)
		out = append(out, types.ObservationRecord{
			TraceBundleWindowStat: i >= windowStatsStart,
			ID:                    fmt.Sprintf("trace_query:%s#evidence_fact:%d", scope, i+1),
			Origin:                types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:              "trace_query",
			Role:                  types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy:       types.ClaimGroundingHard,
			ProvenanceLane:        types.ObservationProvenanceArtifactSpan,
			SourceRef:             ref,
			Span: types.ObservationSpan{
				LineStart: fact.LineStart,
				LineEnd:   fact.LineEnd,
				StartTs:   fact.StartTs,
				EndTs:     fact.EndTs,
			},
			ClaimKey:    claim,
			Subject:     fact.Subject,
			Predicate:   fact.Predicate,
			Object:      fact.Object,
			Summary:     summary,
			RichNotes:   notes,
			SupportRefs: traceQueryObservationSupportRefs(ref, fact.LineStart, fact.LineEnd),
			ObservedAt:  at,
			Confidence:  fact.Confidence,
		})
	}

	if result.WakeupChain != nil {
		// P0-E CHAIN-PATH 根修 (ledger §22.1, 2026-07-09): the wakeup_chain
		// path face publishes ONE record per REAL branch (typed
		// ChainNode.Branch identity; each Object is a true linear waker chain
		// terminating at the target by construction). The retired flattened
		// walk stitched every branch into one pseudo-linear string — huadong_78
		// serialized 29 elements with an oney⇄VSync ×7 ping-pong ladder and
		// fake L26/L27 trunk depths (§24.11 A witness). The legacy record shape
		// survives ONLY for identity-less results (no branch-stamped node —
		// hand-built fixtures / degraded lanes).
		branches := traceQueryWakeupChainBranches(*result.WakeupChain)
		branchPathByID := traceQueryWakeupChainBranchPathByID(branches)
		path := ""
		if len(branches) == 0 {
			path = traceQueryWakeupChainPath(*result.WakeupChain)
		}
		// WINFLAG-1 (b): the chain-path Spans copy the q-window ts pair only
		// when its start is determined — the line-anchored unset (0,end)
		// form publishes an absent pair (helper doc; line ranges untouched).
		chainSpanStartTs, chainSpanEndTs := traceQueryObservationWindowSpanTs(result.WakeupChain.Window)
		for i, br := range branches {
			if i >= traceQueryWidthTypedFamilyRowCap() {
				break
			}
			out = append(out, types.ObservationRecord{
				ID:              fmt.Sprintf("trace_query:%s#wakeup_chain:path:%d", scope, br.Branch),
				Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:        "trace_query",
				Role:            types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy: types.ClaimGroundingHard,
				ProvenanceLane:  types.ObservationProvenanceObservedDirectCause,
				SourceRef:       ref,
				Span: types.ObservationSpan{
					LineStart: br.LineStart,
					LineEnd:   br.LineEnd,
					StartTs:   chainSpanStartTs,
					EndTs:     chainSpanEndTs,
				},
				// Distinct per-branch ClaimKeys: same-key records are the
				// duplicate-publication fold's prey — two branches are two
				// FACTS, never one measurement printed twice.
				// branch= spelling (RANKDIS-EXT A2, §29.104.16.1 M2,
				// 2026-07-16): the retired `path#N` form shared the #N ordinal
				// glyph with board-seat chips, and a customer model read the
				// rendered "wakeup path#1" as a second Rank#1 (witness
				// cust_span_vs_prio.txt). The key now wears the SAME branch=
				// word as the record's typed branch= rich note — branch
				// numbers are segment identity, never a ranking. Read-side
				// prefix consumers keep a fail-open `wakeup_chain:path` arm
				// for pre-rename artifacts (answer_document_evaluator.go
				// supplement order); the identity-less legacy record below
				// keeps the bare ordinal-free `wakeup_chain:path` key.
				ClaimKey:    fmt.Sprintf("wakeup_chain:branch=%d", br.Branch),
				Subject:     traceThreadLabel(result.WakeupChain.Target),
				Predicate:   "wakeup_chain",
				Object:      br.Path,
				Summary:     "wakeup_chain path=" + br.Path,
				RichNotes:   traceQueryTypedWakeupBranchPathRichNotes(*result.WakeupChain, br, len(branches)),
				SupportRefs: traceQueryObservationSupportRefs(ref, br.LineStart, br.LineEnd),
				ObservedAt:  at,
				Confidence:  0.82,
			})
		}
		if path != "" {
			lineStart, lineEnd := traceQueryWakeupChainLineRange(*result.WakeupChain)
			out = append(out, types.ObservationRecord{
				ID:              fmt.Sprintf("trace_query:%s#wakeup_chain:path", scope),
				Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:        "trace_query",
				Role:            types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy: types.ClaimGroundingHard,
				ProvenanceLane:  types.ObservationProvenanceObservedDirectCause,
				SourceRef:       ref,
				Span: types.ObservationSpan{
					LineStart: lineStart,
					LineEnd:   lineEnd,
					StartTs:   chainSpanStartTs,
					EndTs:     chainSpanEndTs,
				},
				ClaimKey:    "wakeup_chain:path",
				Subject:     traceThreadLabel(result.WakeupChain.Target),
				Predicate:   "wakeup_chain",
				Object:      path,
				Summary:     "wakeup_chain path=" + path,
				RichNotes:   traceQueryTypedWakeupPathRichNotes(*result.WakeupChain, path),
				SupportRefs: traceQueryObservationSupportRefs(ref, lineStart, lineEnd),
				ObservedAt:  at,
				Confidence:  0.82,
			})
		}
		edgePathFor := traceQueryWakeupChainEdgePathResolver(*result.WakeupChain, branchPathByID)
		for i, edge := range traceQuerySortedWakeupEdges(*result.WakeupChain) {
			if i >= traceQueryWidthTypedFamilyRowCap() {
				break
			}
			if strings.TrimSpace(traceThreadLabel(edge.Waker)) == "" && strings.TrimSpace(traceThreadLabel(edge.Wakee)) == "" {
				continue
			}
			// P0-E CHAIN-PATH: the per-edge path note names the OWNING
			// branch's true path — for a CHAIN-BUDGET side-chain edge that is
			// its own leaf-to-target walk, never the spine it is not on;
			// legacy identity-less edges keep the flattened-walk string.
			edgePath := path
			if p, ok := edgePathFor(edge); ok {
				edgePath = p
			}
			out = append(out, types.ObservationRecord{
				ID:              fmt.Sprintf("trace_query:%s#wakeup_chain_edge:%d", scope, i+1),
				Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:        "trace_query",
				Role:            types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy: types.ClaimGroundingHard,
				ProvenanceLane:  types.ObservationProvenanceObservedDirectCause,
				SourceRef:       ref,
				Span: types.ObservationSpan{
					LineStart: edge.WakeupLine,
					LineEnd:   edge.WakeupLine,
					StartTs:   edge.WakeupTs,
					EndTs:     edge.WakeupTs,
				},
				ClaimKey:    fmt.Sprintf("wakeup_chain_edge:%s->%s", traceThreadLabel(edge.Waker), traceThreadLabel(edge.Wakee)),
				Subject:     traceThreadLabel(edge.Waker),
				Predicate:   "wakeup_chain_edge",
				Object:      traceThreadLabel(edge.Wakee),
				Value:       traceQueryObservationMSValue(edge.LatencyMs),
				Unit:        "ms",
				Summary:     traceQueryWakeupEdgeSummary(edge),
				RichNotes:   append(append(traceQueryTypedWakeupEdgeRichNotes(edge, edgePath), traceQueryWakeupEventNote(ref, edge)), traceQueryWakeupMeasuredWaitNotes(ref, edge)...),
				SupportRefs: traceQueryObservationSupportRefs(ref, edge.WakeupLine, edge.WakeupLine),
				ObservedAt:  at,
				Confidence:  0.82,
			})
		}
		// WAKE-CENSUS (ledger §29.58, 2026-07-13): the engine's per-(waker →
		// wakee) census — counts folded over the FULL pre-cap edge set —
		// publishes one typed record per pair. The per-edge rows above stop at
		// the typed family row cap, so re-counting them yields silent lower
		// bounds (PRC-F1: the model then invented counts for pairs it never
		// saw). This face is row-capped too: pairs trimmed HERE fold into the
		// disclosed overflow so the overflow notes never under-report — and
		// (修复轮 件5, P3-2) the trim carries the SAME target-wakee immunity
		// as the engine pair cap: a config-lowered row cap otherwise
		// re-evicts the anchor's own waker pairs order-blind (the donghu
		// shape the engine immunity closed). Target pairs ALL survive (their
		// population is bounded by the branch expansion); remaining seats
		// fill in census order; evictions fold into the disclosed overflow.
		wakeCensus := result.WakeupChain.WakeupEdgeCensus
		wakeCensusListed := wakeCensus
		wakeCensusOverflowPairs := result.WakeupChain.WakeupEdgeCensusOverflowPairs
		wakeCensusOverflowEdges := result.WakeupChain.WakeupEdgeCensusOverflowEdges
		// 修复轮 件2 (2026-07-13): ONE target-pair predicate for the row-cap
		// immunity AND the per-pair target_wakee marker note (same comparator,
		// two consumers — the marker must claim exactly the immune population).
		chainTarget := result.WakeupChain.Target
		isTargetPair := func(pair tracequery.WakeupEdgeCensusPair) bool {
			if chainTarget.PID > 0 {
				return pair.Wakee.PID == chainTarget.PID
			}
			return chainTarget.Comm != "" && pair.Wakee.Comm == chainTarget.Comm
		}
		if rowCap := traceQueryWidthTypedFamilyRowCap(); len(wakeCensus) > rowCap {
			targetRows := 0
			for _, pair := range wakeCensus {
				if isTargetPair(pair) {
					targetRows++
				}
			}
			seats := rowCap
			if targetRows > seats {
				seats = targetRows
			}
			kept := make([]tracequery.WakeupEdgeCensusPair, 0, seats)
			fillSeats := seats - targetRows
			for _, pair := range wakeCensus {
				if isTargetPair(pair) {
					kept = append(kept, pair)
					continue
				}
				if fillSeats > 0 {
					kept = append(kept, pair)
					fillSeats--
					continue
				}
				wakeCensusOverflowPairs++
				wakeCensusOverflowEdges += pair.Count
			}
			wakeCensusListed = kept
		}
		for i, pair := range wakeCensusListed {
			waker := traceThreadLabel(pair.Waker)
			wakee := traceThreadLabel(pair.Wakee)
			if (strings.TrimSpace(waker) == "" && strings.TrimSpace(wakee) == "") || pair.Count <= 0 {
				continue
			}
			out = append(out, types.ObservationRecord{
				ID:              fmt.Sprintf("trace_query:%s#wakeup_edge_census:%d", scope, i+1),
				Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:        "trace_query",
				Role:            types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy: types.ClaimGroundingHard,
				ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
				SourceRef:       ref,
				Span: types.ObservationSpan{
					StartTs: pair.FirstTs, EndTs: pair.LastTs,
					LineStart: pair.FirstLine, LineEnd: pair.LastLine,
				},
				ClaimKey:  fmt.Sprintf("wakeup_edge_census:%s->%s", waker, wakee),
				Subject:   waker,
				Predicate: "wakeup_edge_census",
				Object:    wakee,
				Value:     fmt.Sprintf("%d", pair.Count),
				// WAKE-CENSUS-D 2A (§29.58.4): window-total caliber wording —
				// the count is the raw sched_wakeup row total for this pair
				// across the analysis window, counted independently of the
				// chain expansion (D exits and off-path S exits included).
				Summary: fmt.Sprintf("wakeup_edge_census %s -> %s count=%d (window-total: every raw sched_wakeup row waking this chain-thread wakee across the analysis window, counted separately from the causal-chain expansion)%s first=%.6f last=%.6f",
					waker, wakee, pair.Count, traceQueryWakeupCensusSplitSummary(pair), pair.FirstTs, pair.LastTs),
				RichNotes: traceQueryTypedKVNotes([][2]string{
					{types.TraceNoteKeyWakeupEdgeCensusFirstTs, traceQueryTimestampValue(pair.FirstTs)},
					{types.TraceNoteKeyWakeupEdgeCensusLastTs, traceQueryTimestampValue(pair.LastTs)},
					// WAKE-CENSUS-D 2A: the typed exit-state split (partitions
					// the count exactly; zero-dropped on legacy replays).
					{types.TraceNoteKeyWakeupEdgeCensusSleepExit, traceQueryTypedCount(pair.SleepExitCount)},
					{types.TraceNoteKeyWakeupEdgeCensusDExit, traceQueryTypedCount(pair.DExitCount)},
					{types.TraceNoteKeyWakeupEdgeCensusOtherExit, traceQueryTypedCount(pair.OtherExitCount)},
					// 修复轮 件2: the per-RESULT target-wakee marker — this
					// wakee's pair set is cap-immune, so its enumeration is
					// complete for this result (the context TOTAL lead's only
					// anchor authority; zero-dropped on non-target pairs).
					{types.TraceNoteKeyWakeupEdgeCensusTargetWakee, traceQueryTypedBool(isTargetPair(pair))},
					{types.TraceNoteKeyWakeupEdgeCensusOverflowPairs, traceQueryTypedCount(wakeCensusOverflowPairs)},
					{types.TraceNoteKeyWakeupEdgeCensusOverflowEdges, traceQueryTypedCount(wakeCensusOverflowEdges)},
					{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(result.WakeupChain.Window)},
				}),
				SupportRefs: traceQueryObservationSupportRefs(ref, pair.FirstLine, pair.LastLine),
				ObservedAt:  at,
				Confidence:  0.85,
			})
		}
		for i, impact := range result.WakeupChain.CausalImpacts {
			if i >= traceQueryWidthTypedFamilyRowCap() {
				break
			}
			if strings.TrimSpace(impact.DominantState) == "" && strings.TrimSpace(impact.Summary) == "" {
				continue
			}
			impact = traceQueryPriorityCausalImpactForPublication(impact)
			// B1264: a sleep/D/IO-dominant causal hop can own a separate,
			// exactly proved scheduling-supply rank seat. The hop observation is
			// the primary-state carrier; publishing the sub-seat's candidate flag
			// here relabels the full blocking duration as the smaller scheduling
			// account. Keep the raw result lossless and let root_cause_rank carry
			// the independent candidate, while this observation uses the engine's
			// single primary-account projection.
			impact = tracequery.WakeupCausalImpactPrimaryStateAccount(impact)
			out = append(out, types.ObservationRecord{
				ID:                 fmt.Sprintf("trace_query:%s#wakeup_causal_impact:%d", scope, i+1),
				MeasurementSources: types.CloneTraceSchedulerMeasurementSources(impact.MeasurementSources),
				Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:           "trace_query",
				Role:               types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy:    types.ClaimGroundingHard,
				ProvenanceLane:     types.ObservationProvenanceObservedDirectCause,
				SourceRef:          ref,
				Span: types.ObservationSpan{
					LineStart: impact.LineStart,
					LineEnd:   impact.LineEnd,
					StartTs:   impact.Window.StartTs,
					EndTs:     impact.Window.EndTs,
				},
				ClaimKey:  "wakeup_causal_impact:" + firstNonEmptyTraceString(traceThreadLabel(impact.Thread), impact.DominantState),
				Subject:   traceThreadLabel(impact.Thread),
				Predicate: "wakeup_causal_impact",
				Object:    impact.DominantState,
				Value:     traceQueryObservationMSValue(impact.DominantImpactMs),
				Unit:      "ms",
				Summary:   impact.Summary,
				// NEW-8 (账本 §7.6): per-node causal-impact rows publish
				// selected-window figures next to actual_* — the same typed
				// selected_window note as the aggregate rows below lets display
				// surfaces render the window endpoints inline instead of
				// pointing at the raw trace_query record.
				RichNotes: append(traceQueryTypedCausalImpactRichNotes(impact),
					traceQueryTypedKVNotes([][2]string{
						{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(result.WakeupChain.Window)},
					})...),
				SupportRefs: traceQueryObservationSupportRefs(ref, impact.LineStart, impact.LineEnd),
				ObservedAt:  at,
				Confidence:  0.78,
			})
		}
		// PTS (#68 用户裁定 2026-07-05, 零静默丢弃): the per-family wire cap above
		// bounds the individual rows; the ON-CHAIN overflow folds into ONE
		// counted record (typed folded_* notes) instead of vanishing.
		if rowCap := traceQueryWidthTypedFamilyRowCap(); len(result.WakeupChain.CausalImpacts) > rowCap {
			if fold, ok := traceQueryWakeupCausalImpactFoldRecord(scope, ref, at,
				result.WakeupChain.CausalImpacts[rowCap:], result.WakeupChain.Window); ok {
				out = append(out, fold)
			}
		}
		for i, aggregate := range result.WakeupChain.AggregatedImpacts {
			if i >= traceQueryWidthTypedFamilyRowCap() {
				break
			}
			if strings.TrimSpace(aggregate.DominantState) == "" && strings.TrimSpace(aggregate.Summary) == "" {
				continue
			}
			aggregate = traceQueryPriorityCausalAggregateForPublication(aggregate)
			out = append(out, types.ObservationRecord{
				ID:                 fmt.Sprintf("trace_query:%s#wakeup_causal_aggregate:%d", scope, i+1),
				MeasurementSources: types.CloneTraceSchedulerMeasurementSources(aggregate.MeasurementSources),
				Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:           "trace_query",
				Role:               types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy:    types.ClaimGroundingHard,
				ProvenanceLane:     types.ObservationProvenanceObservedDirectCause,
				SourceRef:          ref,
				Span: types.ObservationSpan{
					LineStart: aggregate.LineStart,
					LineEnd:   aggregate.LineEnd,
					StartTs:   aggregate.FirstTs,
					EndTs:     aggregate.LastTs,
				},
				ClaimKey:  "wakeup_causal_aggregate:" + firstNonEmptyTraceString(traceThreadLabel(aggregate.Thread), aggregate.DominantState),
				Subject:   traceThreadLabel(aggregate.Thread),
				Predicate: "wakeup_causal_aggregate",
				Object:    aggregate.DominantState,
				Value:     traceQueryObservationMSValue(aggregate.DominantImpactMs),
				Unit:      "ms",
				Summary:   aggregate.Summary,
				// F1: the record's Span above is the member-impact ENVELOPE
				// (FirstTs/LastTs) — the selected query window travels only via
				// this typed note, which is the projection's sole fallback anchor.
				RichNotes: append(traceQueryTypedCausalAggregateRichNotes(aggregate),
					traceQueryTypedKVNotes([][2]string{
						{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(result.WakeupChain.Window)},
					})...),
				SupportRefs: traceQueryObservationSupportRefs(ref, aggregate.LineStart, aggregate.LineEnd),
				ObservedAt:  at,
				Confidence:  0.80,
			})
		}
		// PTS-2 (#69 用户条件裁定 2026-07-06, 账本 §7.1): the ENGINE's aggregate
		// top-8 trim ships its overflow as one bounded synthetic fold member —
		// re-emit it here as ONE fold record on the same typed folded_* lane as
		// the wire-cap fold above, so the projection tree renders the
		// engine-level fold row (count + range + roster). nil on ≤8 groups →
		// zero emission (anti-noise).
		if fold := result.WakeupChain.AggregatedImpactsFold; fold != nil {
			out = append(out, traceQueryWakeupCausalAggregateFoldRecord(scope, ref, at, *fold, result.WakeupChain.Window))
		}
		for i, root := range result.WakeupChain.RootEvidence {
			if i >= traceQueryWidthTypedFamilyRowCap() {
				break
			}
			if strings.TrimSpace(root.Type) == "" && strings.TrimSpace(root.Summary) == "" {
				continue
			}
			// WO-G1 (SMR-1 批 SMR-S12a, smr_audit_report §②, 2026-07-12): the
			// typed TraceGapKind reaches the CHAIN lane too. The root_evidence
			// trace_gap copy used to drop the engine's precise criterion
			// (RootEvidence.GapKind — single mint at the expandChain
			// nil-interesting arm), so the display tree's chain-stop ◌ fell
			// back to the no_sched_data wording BESIDE a valued row (52774
			// false-claim witness). Same note key as the rank lane (G2 显示
			// 半场) — an existing signal reaching one more lane, never a second
			// mechanism. Absence stays absent (legacy replays keep fail-open).
			rootNotes := []string{
				types.TraceNoteKeyTier + "=" + tracequery.RootCauseTierContextOnly,
				types.TraceNoteKeyEffectiveImpactMS + "=0.000",
			}
			if root.Type == "trace_gap" && strings.TrimSpace(root.GapKind) != "" {
				rootNotes = append(rootNotes, types.TraceNoteKeyTraceGapKind+"="+strings.TrimSpace(root.GapKind))
			}
			rootProvenance := types.ObservationProvenanceObservedDirectCause
			if root.Type == "trace_gap" || root.Type == "missing_wakeup" {
				// EVAL-B10-Z1: a missing/insufficient scheduler interval is an
				// observation-coverage boundary, never a directly observed
				// runtime cause. Keep the reduced-shape root_evidence copy on
				// the same authority lane as its tier=data_gap rank twin.
				// EVAL-B27-MWAUTH1 extends the same rule to missing_wakeup:
				// absence of a matching row is not positive proof that a wakeup
				// or blocker physically failed.
				// The typed Type is the only gate; do not infer this from the
				// free-form summary.
				rootProvenance = types.ObservationProvenanceArtifactSpan
			}
			// v5 P1 件① B.2 (2026-07-13): the impact twin's scheduler-state
			// word rides the EXISTING dominant_state note lane — the raw
			// witness row then carries its typed state identity (StateKind)
			// like every other lane, so the engine one-seat arms can prove
			// duration-family membership without a display-side registry
			// lookup. Absence stays absent (missing_wakeup / trace_gap
			// honesty rows publish no state word and never converge).
			if state := strings.TrimSpace(root.DominantState); state != "" {
				rootNotes = append(rootNotes, types.TraceNoteKeyDominantState+"="+state)
			}
			out = append(out, types.ObservationRecord{
				ID:                 fmt.Sprintf("trace_query:%s#root_evidence:%d", scope, i+1),
				MeasurementSources: types.CloneTraceSchedulerMeasurementSources(root.MeasurementSources),
				Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:           "trace_query",
				Role:               types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy:    types.ClaimGroundingHard,
				ProvenanceLane:     rootProvenance,
				SourceRef:          ref,
				Span: types.ObservationSpan{
					LineStart: root.LineStart, LineEnd: root.LineEnd,
					StartTs: root.StartTs, EndTs: root.EndTs,
				},
				ClaimKey:  "root_evidence:" + root.Type,
				Subject:   traceThreadLabel(root.Thread),
				Predicate: root.Type,
				Value:     traceQueryObservationMSValue(root.DurationMs),
				Unit:      "ms",
				Summary:   root.Summary,
				// RootEvidence is a lossless, reduced-shape wakeup witness. It does
				// not carry CAP/gated/state-union provenance, so only the richer
				// root_cause_rank/causal-impact lanes may participate in ranking.
				RichNotes:   rootNotes,
				SupportRefs: traceQueryObservationSupportRefs(ref, root.LineStart, root.LineEnd),
				ObservedAt:  at,
				Confidence:  root.Confidence,
			})
		}
	}

	if result.CriticalBlocking != nil {
		for i, item := range result.CriticalBlocking.Items {
			if i >= traceQueryWidthTypedFamilyRowCap() {
				break
			}
			if strings.TrimSpace(item.Type) == "" && strings.TrimSpace(item.Summary) == "" {
				continue
			}
			// BLK §15.C ①: the same physical lock span already published
			// through its rank row (subject=holder) above — skipping the
			// waiter-subject twin here is what keeps ONE monitor_contention
			// span from minting two crossed-direction observations.
			if item.BlockingKind != "" {
				if key := traceQueryLockContentionSpanKey(item.BlockingKind, item.LineStart, item.LineEnd, item.Thread, item.Peer); key != "" && lockSpanPublishedByRank[key] {
					continue
				}
			}
			out = append(out, types.ObservationRecord{
				ID:                 fmt.Sprintf("trace_query:%s#critical_blocking:%d", scope, i+1),
				IORequestEndpoints: item.IORequestEndpoints,
				Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:           "trace_query",
				Role:               types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy:    types.ClaimGroundingHard,
				ProvenanceLane:     types.ObservationProvenanceObservedDirectCause,
				SourceRef:          ref,
				// P1-1 (SMR-1 修复轮, 2026-07-13): the row's own typed wall-clock
				// segment rides the span — the display-side NEW-3/G2/B1 arms
				// judge on StartTs/EndTs (行号包络连通判被禁), and the emission
				// dropping them starved every wall-clock gate in production
				// (8411/64414 形折叠面 + S9-AWEME 一席回退 + G2 marker 折).
				Span: types.ObservationSpan{LineStart: item.LineStart, LineEnd: item.LineEnd,
					StartTs: item.StartTs, EndTs: item.EndTs},
				ClaimKey:  "critical_blocking:" + item.Type,
				Subject:   traceThreadLabel(item.Thread),
				Predicate: "critical_blocking",
				Object:    firstNonEmptyTraceString(traceThreadLabel(item.Peer), item.Type),
				Value:     traceQueryObservationMSValue(item.DurationMs),
				Unit:      "ms",
				Summary:   item.Summary,
				// NEW-8 (账本 §7.6): blocking rows are selected-window surfaces
				// too — carry the typed selected_window note (view window =
				// q.TimeStart/TimeEnd) so window-basis displays can name the
				// endpoints.
				RichNotes: append(traceQueryTypedCriticalBlockingRichNotes(item),
					traceQueryTypedKVNotes([][2]string{
						{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(result.CriticalBlocking.Window)},
					})...),
				SupportRefs: traceQueryObservationSupportRefs(ref, item.LineStart, item.LineEnd),
				ObservedAt:  at,
				Confidence:  item.Confidence,
			})
		}
	}

	if result.WindowStats != nil {
		start := len(out)
		// §391 T1: each family is keyed by the engine face it projects —
		// lane-free for the scheduler/CPU accounts the anchored rank lane
		// leaves unchanged, lane-keyed for the board, business and mark
		// families, view-keyed for the window_stats-only in-flight IO census.
		// Semantic spans and span members fold the call's own wakeup chain
		// (SemanticSpanFamiliesForStats(chain, stats)): not window-scoped,
		// they keep the call's identity.
		faces := result.WindowTableFaces()
		out = append(out, types.MarkTraceWindowTableFace(traceQueryTypedWindowStatsObservations(*result.WindowStats, ref, scope, at), faces.StatsLane)...)
		out = append(out, types.MarkTraceWindowTableFace(traceQueryTypedIOInFlightObservations(result.WindowStats.IOInFlight, ref, scope, at), faces.StatsView)...)
		out = append(out, types.MarkTraceWindowTableFace(traceQueryTypedIOActivityObservations(result.WindowStats.IOActivity, ref, scope, at), faces.StatsLane)...)
		out = append(out, types.MarkTraceWindowTableFace(traceQueryTypedSchedulerConcurrencyObservations(result.WindowStats.SchedulerConcurrency, ref, scope, at), faces.Stats)...)
		out = append(out, traceQueryTypedSemanticTraceSpanObservations(result, *result.WindowStats, ref, scope, at)...)
		out = append(out, traceQuerySpanMemberMeasurementObservations(result, ref, scope, at)...)
		out = append(out, types.MarkTraceWindowTableFace(traceQueryTypedBusinessSpanObservations(*result.WindowStats, ref, scope, at), faces.StatsLane)...)
		out = append(out, types.MarkTraceWindowTableFace(traceQueryTypedBusinessTreeObservations(result.WindowStats.BusinessTree, ref, scope, at), faces.StatsLane)...)
		if result.FrameRootCauseBundle != nil {
			for i := start; i < len(out); i++ {
				out[i].TraceBundleWindowStat = true
			}
		}
	}
	out = append(out, traceQueryTypedDiscoveredSpanObservations(result, ref, scope, at)...)

	// SA-F2 (DISPATCH-IND 批4, 2026-07-14): the event_search-side generator
	// census (matched_rows caliber). The window_population twin rides
	// traceQueryTypedWindowStatsObservations; the two slots are set by
	// disjoint view paths, so no result mints the same census twice.
	out = append(out, traceQueryTypedVsyncGeneratorCensusObservations(result.VsyncGeneratorCensus, ref, scope, at)...)
	// Full target state inventory is appended after existing causal and
	// resource rows. It cannot displace their ordering or acquire D/IO-only
	// roster/chain authority merely by sharing a subject and time window.
	out = append(out, types.MarkTraceWindowTableFace(traceQuerySleepInventoryObservations(traceQueryTargetWindowStatesAccount(result), ref, scope, at), result.WindowTableFaces().Target)...)
	out = append(out, types.MarkTraceWindowTableFace(traceQueryBinderWaitInventoryObservations(traceQueryTargetWindowStatesAccount(result), ref, scope, at), result.WindowTableFaces().Target)...)
	out = appendTraceComparisonObservation(out, result, ref, scope, at)

	// NEW-9 (adversarial re-review 2026-07-04): a capacity-truncated result
	// (typed per-view compaction channel non-empty — row budgets cut the TAIL;
	// rank heads are fully kept) stamps every typed observation it publishes
	// with the precise capacity_truncated note, in ONE place. The projection
	// compile lifts it into TraceCausalProjection.CapacityTruncated and the
	// evidence-index header discloses it; nothing gates on it. §391 B2/N1:
	// the stamp is the call's, so its position is also recorded as typed
	// producer provenance (types.StampTraceQueryCallCapacityTruncated); the
	// record-level IO-latency overflow fact written with the same key below
	// (traceQueryTypedIOLatencyObservations) is content and carries none.
	if traceQueryResultCapacityTruncated(result) {
		types.StampTraceQueryCallCapacityTruncated(out)
	}

	out = traceQueryApplyArtifactProvenance(result, out)
	traceQueryBindFirstDispatches(result, out)
	out = traceQueryResourceMeasurementPublications(out)
	out = traceQueryFilteredPerfMemberReceipts(result, out)
	out = traceQuerySamplingMeasurementPublications(result, out)
	out = traceQueryBusinessMeasurementPublications(result, out)
	out = traceQueryDiscoveredSpanMeasurementPublications(result, out, query...)
	// The engine's typed forms of the integrity caveats it published ride, in
	// process only (never serialized), the record whose own caveat list holds
	// them, so a request can state the caveats of one group once
	// (types.TraceIntegrityCaveatFormsPublishedBy); every other record
	// carries none.
	if len(result.IntegrityCaveatForms) > 0 {
		for i := range out {
			out[i].TraceIntegrityCaveatForms = types.TraceIntegrityCaveatFormsPublishedBy(out[i], result.IntegrityCaveatForms)
		}
	}
	// §391 T1: seal the typed window-table identity after every source
	// decoration, with the index slice this call read.
	types.SealTraceWindowTableIdentities(out, types.TraceWindowIndexSlice{Windowed: result.IndexWindowed,
		TimeStart: result.IndexTimeStart, TimeEnd: result.IndexTimeEnd, LineStart: result.IndexLineStart, LineEnd: result.IndexLineEnd})
	return out
}

// traceQueryMarkNativeTimelineFaces keys the native timeline tables: the
// target thread timeline by the target face (the account it is published
// with, whose admission distinguishes a thread_timeline view's own returned
// timeline; a timeline published without an account stays unkeyed), the CPU
// frequency timeline by the lane-free stats face.
func traceQueryMarkNativeTimelineFaces(result tracequery.Result, records []types.ObservationRecord) []types.ObservationRecord {
	faces := result.WindowTableFaces()
	for i := range records {
		face := ""
		switch records[i].Predicate {
		case TraceThreadTimelinePredicate:
			face = faces.Target
		case TraceCPUFrequencyTimelinePredicate:
			face = faces.Stats
		}
		types.MarkTraceWindowTableFace(records[i:i+1], face)
	}
	return records
}

func traceQueryResultPrimaryPerfContext(result tracequery.Result) *tracequery.PerfContext {
	if result.PerfStats != nil && result.PerfStats.SampleCount > 0 {
		return result.PerfStats
	}
	if result.WindowStats != nil && result.WindowStats.PerfSamples != nil && result.WindowStats.PerfSamples.SampleCount > 0 {
		return result.WindowStats.PerfSamples
	}
	if result.FrameRootCauseBundle != nil {
		for _, perf := range []*tracequery.PerfContext{
			result.FrameRootCauseBundle.TargetRunningPerf,
			result.FrameRootCauseBundle.OnChainPerf,
		} {
			if perf != nil && perf.SampleCount > 0 {
				return perf
			}
		}
	}
	return nil
}

func traceQueryPerfContextLineRange(perf *tracequery.PerfContext) (int, int) {
	for _, cohort := range traceQueryPerfCohorts(perf) {
		if start, end := traceQueryPerfCohortLineRange(cohort); start > 0 {
			return start, end
		}
	}
	return 0, 0
}

// Keep a representative range per cohort, never a min/max envelope spanning
// independent physical sources. Artifact provenance resolves each range to
// its own source-local coordinates after the observation has been assembled.
func traceQueryPerfContextSupportRefs(ref types.ObservationSourceRef, perf *tracequery.PerfContext) []string {
	var refs []string
	for _, cohort := range traceQueryPerfCohorts(perf) {
		start, end := traceQueryPerfCohortLineRange(cohort)
		refs = append(refs, traceQueryObservationSupportRefs(ref, start, end)...)
	}
	return dedupTraceQueryStrings(refs)
}

func traceQueryPerfCohortLineRange(cohort tracequery.PerfCohort) (int, int) {
	for _, rows := range [][]tracequery.PerfHotspot{cohort.TopSymbols, cohort.TopDSO, cohort.TopCallchains, cohort.TopEvents} {
		for _, row := range rows {
			if row.LineStart <= 0 && row.LineEnd <= 0 {
				continue
			}
			start, end := row.LineStart, row.LineEnd
			if start <= 0 {
				start = end
			}
			if end < start {
				end = start
			}
			return start, end
		}
	}
	return 0, 0
}

func traceQueryPerfObservedRankScope(perf *tracequery.PerfContext) string {
	if perf == nil || perf.SampleCount <= 0 {
		return "no_observed_population"
	}
	if perf.SampleCount == 1 {
		return "single_observation_no_comparison"
	}
	if len(perf.Cohorts) > 1 || perf.CohortCount > 1 {
		return "partitioned_same_event_cohorts_only"
	}
	return "observed_same_event_cohort_only"
}

func traceQueryPerfStatisticalCaliber(perf *tracequery.PerfContext) string {
	if perf == nil {
		return "none"
	}
	return strings.Join([]string{
		"observed_sample_count=" + strconv.Itoa(perf.SampleCount),
		"observed_rank_scope=" + traceQueryPerfObservedRankScope(perf),
		"weight_share_scope=within_observed_same_event_unit_cohort_only_not_elapsed_time_or_cpu_utilization",
		"workload_hotspot_inference=not_established_by_perf_context_alone",
		"temporal_coverage_fraction=unavailable",
		"sampling_design_receipt=not_carried_by_perf_context",
	}, ",")
}

func traceQueryTypedIPCRequestCensusObservations(
	graph *tracequery.IPCGraphResult,
	ref types.ObservationSourceRef,
	scope string,
	at string,
) []types.ObservationRecord {
	if graph == nil || len(graph.Edges) == 0 {
		return nil
	}
	status := "complete"
	for _, compaction := range graph.Compactions {
		if compaction.Dimension == tracequery.CompactionDimensionEdges && compaction.Total > compaction.Emitted {
			status = "lower_bound_capacity_truncated"
			break
		}
	}
	type senderCensus struct {
		thread  tracequery.ThreadRef
		edges   []tracequery.IPCEdge
		sync    int
		oneway  int
		unknown int
	}
	bySender := map[string]*senderCensus{}
	for _, edge := range graph.Edges {
		if edge.CallSemantics == tracequery.BinderCallSemanticsReply {
			continue
		}
		subject := traceThreadLabel(edge.Sender)
		if strings.TrimSpace(subject) == "" {
			continue
		}
		census := bySender[subject]
		if census == nil {
			census = &senderCensus{thread: edge.Sender}
			bySender[subject] = census
		}
		census.edges = append(census.edges, edge)
		switch edge.CallSemantics {
		case tracequery.BinderCallSemanticsSyncRequest:
			census.sync++
		case tracequery.BinderCallSemanticsOnewayRequest:
			census.oneway++
		default:
			census.unknown++
		}
	}
	subjects := make([]string, 0, len(bySender))
	for subject := range bySender {
		subjects = append(subjects, subject)
	}
	sort.Strings(subjects)
	var out []types.ObservationRecord
	for _, subject := range subjects {
		census := bySender[subject]
		if census == nil || len(census.edges) == 0 {
			continue
		}
		sort.SliceStable(census.edges, func(i, j int) bool {
			if census.edges[i].SendTs != census.edges[j].SendTs {
				return census.edges[i].SendTs < census.edges[j].SendTs
			}
			return census.edges[i].SendLine < census.edges[j].SendLine
		})
		first, last := census.edges[0], census.edges[len(census.edges)-1]
		total := len(census.edges)
		notes := traceQueryTypedKVNotes([][2]string{
			{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(graph.Window)},
			{types.TraceNoteKeyIPCRequestCensusStatus, status},
			{types.TraceNoteKeyIPCSyncRequestCount, strconv.Itoa(census.sync)},
			{types.TraceNoteKeyIPCOnewayRequestCount, strconv.Itoa(census.oneway)},
			{types.TraceNoteKeyIPCUnknownRequestCount, strconv.Itoa(census.unknown)},
		})
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#ipc_request_census:%d", scope, census.thread.PID),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span: types.ObservationSpan{
				LineStart: first.SendLine,
				LineEnd:   last.ReceiveLine,
				StartTs:   graph.Window.StartTs,
				EndTs:     graph.Window.EndTs,
			},
			ClaimKey:    "ipc_request_census:" + subject,
			Subject:     subject,
			Predicate:   "ipc_request_census",
			Object:      status,
			Value:       strconv.Itoa(total),
			Unit:        "requests",
			ResultCount: &total,
			Summary: fmt.Sprintf(
				"ipc request census %s total=%d sync_request=%d oneway_request=%d unknown=%d status=%s",
				subject, total, census.sync, census.oneway, census.unknown, status,
			),
			RichNotes:   notes,
			SupportRefs: traceQueryObservationSupportRefs(ref, first.SendLine, last.ReceiveLine),
			ObservedAt:  at,
			Confidence:  0.95,
		})
		syncOrdinal := 0
		for _, edge := range census.edges {
			if edge.CallSemantics != tracequery.BinderCallSemanticsSyncRequest {
				continue
			}
			syncOrdinal++
			if syncOrdinal > traceQueryWidthTypedFamilyRowCap() {
				break
			}
			edgeNotes := traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(graph.Window)},
				{types.TraceNoteKeyIPCRequestCensusStatus, status},
				{types.TraceNoteKeyIPCTransactionID, traceQueryTypedCount(edge.TransactionID)},
				{types.TraceNoteKeyIPCCallSemantics, string(edge.CallSemantics)},
				{types.TraceNoteKeyIPCFlags, edge.Flags},
				{types.TraceNoteKeyIPCFlagsKnown, strconv.FormatBool(edge.FlagsKnown)},
				{types.TraceNoteKeyIPCCode, edge.Code},
				{types.TraceNoteKeyIPCCodeKnown, strconv.FormatBool(edge.CodeKnown)},
				{types.TraceNoteKeyIPCReceiverSource, string(edge.ReceiverSource)},
			})
			out = append(out, types.ObservationRecord{
				ID:              fmt.Sprintf("trace_query:%s#ipc_request_edge:%d:%d", scope, census.thread.PID, syncOrdinal),
				Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:        "trace_query",
				Role:            types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy: types.ClaimGroundingHard,
				ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
				SourceRef:       ref,
				Span: types.ObservationSpan{
					LineStart: edge.SendLine,
					LineEnd:   edge.ReceiveLine,
					StartTs:   edge.SendTs,
					EndTs:     edge.ReceiveTs,
				},
				ClaimKey:  fmt.Sprintf("ipc_request_edge:%s:%d", subject, edge.TransactionID),
				Subject:   subject,
				Predicate: "ipc_request_edge",
				Object:    traceThreadLabel(edge.Receiver),
				Value:     strconv.Itoa(edge.TransactionID),
				Unit:      "transaction_id",
				Summary: fmt.Sprintf(
					"%s sent sync IPC request transaction=%d flags=%s code=%s to %s at %.6f; matched receive at %.6f",
					subject, edge.TransactionID, edge.Flags, edge.Code, traceThreadLabel(edge.Receiver), edge.SendTs, edge.ReceiveTs,
				),
				RichNotes:   edgeNotes,
				SupportRefs: traceQueryObservationSupportRefs(ref, edge.SendLine, edge.ReceiveLine),
				ObservedAt:  at,
				Confidence:  edge.Confidence,
			})
		}
	}
	return out
}

func traceQueryTargetCPURunningObservations(
	account *tracequery.TargetWindowStateAccount,
	stats *tracequery.WindowStats,
	subject string,
	ref types.ObservationSourceRef,
	scope string,
	at string,
) []types.ObservationRecord {
	if account == nil || strings.TrimSpace(subject) == "" ||
		strings.TrimSpace(account.RunningCPURosterStatus) == "" {
		return nil
	}
	total := account.RunningCPURosterTotal
	commonNotes := [][2]string{
		{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(account.Window)},
		{types.TraceNoteKeyTargetCPURunningRosterTotal, strconv.Itoa(account.RunningCPURosterTotal)},
		{types.TraceNoteKeyTargetCPURunningRosterEmitted, strconv.Itoa(account.RunningCPURosterEmitted)},
		{types.TraceNoteKeyTargetCPURunningRosterStatus, account.RunningCPURosterStatus},
		{types.TraceNoteKeyTargetCPURunningAssignmentStatus, account.RunningCPUAssignmentStatus},
		{types.TraceNoteKeyTargetCPURunningUnknownMS, fmt.Sprintf("%.3f", account.RunningCPUUnknownMs)},
		{types.TraceNoteKeyTargetCPURunningOverflowMS, fmt.Sprintf("%.3f", account.RunningCPUOverflowMs)},
	}
	out := make([]types.ObservationRecord, 0, len(account.RunningByCPU))
	for i, row := range account.RunningByCPU {
		notes := append([][2]string{}, commonNotes...)
		notes = append(notes,
			[2]string{types.TraceNoteKeyTargetCPURunningCPU, strconv.Itoa(row.CPU)},
			[2]string{types.TraceNoteKeyTargetCPURunningSegments, strconv.Itoa(row.SegmentCount)},
		)
		frequencyNotes, frequencyText := traceQueryTargetCPURepresentativeFrequency(row)
		notes = append(notes, frequencyNotes...)
		var placement string
		if stats != nil {
			for _, class := range stats.CoreTopology {
				if class.Class != "" && class.TopologySource != "" && slices.Contains(class.CPUs, row.CPU) {
					placement = fmt.Sprintf(" core_class=%s topology_source=%s", class.Class, class.TopologySource)
					notes = append(notes, [2]string{"core_class", class.Class}, [2]string{"topology_source", class.TopologySource})
					break
				}
			}
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#target_cpu_running:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span: types.ObservationSpan{
				LineStart: row.LineStart,
				LineEnd:   row.LineEnd,
				StartTs:   row.StartTs,
				EndTs:     row.EndTs,
			},
			ClaimKey:    fmt.Sprintf("target_cpu_running:%s:cpu%d", subject, row.CPU),
			Subject:     subject,
			Predicate:   "target_cpu_running",
			Object:      fmt.Sprintf("cpu=%d", row.CPU),
			Value:       traceQueryObservationMSValue(row.RunningMs),
			Unit:        "ms",
			ResultCount: &total,
			Summary: fmt.Sprintf(
				"target_cpu_running %s cpu=%d running=%.3fms segments=%d roster_status=%s assignment_status=%s emitted=%d total=%d unknown=%.3fms overflow=%.3fms",
				subject, row.CPU, row.RunningMs, row.SegmentCount, account.RunningCPURosterStatus,
				account.RunningCPUAssignmentStatus, account.RunningCPURosterEmitted,
				account.RunningCPURosterTotal, account.RunningCPUUnknownMs, account.RunningCPUOverflowMs,
			) + frequencyText + placement,
			RichNotes:   traceQueryTypedKVNotes(notes),
			SupportRefs: traceQueryObservationSupportRefs(ref, row.LineStart, row.LineEnd),
			ObservedAt:  at,
			Confidence:  0.95,
		})
	}
	return out
}

func traceQueryTargetWindowWaitOccurrenceObservations(
	account *tracequery.TargetWindowStateAccount,
	subject string,
	ref types.ObservationSourceRef,
	scope string,
	at string,
) []types.ObservationRecord {
	if account == nil || strings.TrimSpace(subject) == "" ||
		strings.TrimSpace(account.WaitOccurrenceStatus) == "" {
		return nil
	}
	total := account.WaitOccurrenceTotal
	lineStart, lineEnd := account.LineStart, account.LineEnd
	if len(account.WaitOccurrences) > 0 {
		lineStart, lineEnd = account.WaitOccurrences[0].StartLine, account.WaitOccurrences[0].EndLine
		for _, occurrence := range account.WaitOccurrences {
			if lineStart <= 0 || (occurrence.StartLine > 0 && occurrence.StartLine < lineStart) {
				lineStart = occurrence.StartLine
			}
			if occurrence.EndLine > lineEnd {
				lineEnd = occurrence.EndLine
			}
			if occurrence.ReasonLine > lineEnd {
				lineEnd = occurrence.ReasonLine
			}
		}
	}
	var roster []string
	for _, occurrence := range account.WaitOccurrences {
		iowait := "unknown"
		if occurrence.IOWaitKnown {
			iowait = "0"
			if occurrence.IOWait {
				iowait = "1"
			}
		}
		roster = append(roster, fmt.Sprintf(
			"#%d state=%s %.6f..%.6f duration=%.3fms iowait=%s caller=%s lines=%d-%d reason_line=%d",
			occurrence.Ordinal, occurrence.State, occurrence.StartTs, occurrence.EndTs,
			occurrence.DurationMs, iowait, firstNonEmptyTraceString(occurrence.Caller, "unknown"),
			occurrence.StartLine, occurrence.EndLine, occurrence.ReasonLine,
		))
		if occurrence.PrevStateRaw != "" {
			roster[len(roster)-1] += " prev_state_raw=" + occurrence.PrevStateRaw
		}
	}
	summary := fmt.Sprintf(
		"target D/IO-wait occurrence roster for %s: status=%s emitted=%d total=%d; includes D, io_wait, and S only with iowait=1; ordinary S and other wait mechanisms are outside this roster; exact rows are carried by typed occurrence notes",
		subject, account.WaitOccurrenceStatus, account.WaitOccurrenceEmitted, account.WaitOccurrenceTotal,
	)
	const promptOccurrenceCap = 8
	promptOccurrenceCount := len(account.WaitOccurrences)
	if promptOccurrenceCount > promptOccurrenceCap {
		promptOccurrenceCount = promptOccurrenceCap
	}
	promptStatus := "complete"
	if account.WaitOccurrenceStatus != "complete" ||
		promptOccurrenceCount < account.WaitOccurrenceTotal {
		promptStatus = "incomplete"
	}
	selectedWindow := traceQuerySelectedWindowNoteValue(account.Window)
	notes := traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeySelectedWindow, selectedWindow},
	})
	notes = append(notes, fmt.Sprintf(
		"%s=status=%s,emitted=%d,total=%d",
		types.TraceNoteKeyTargetWaitOccurrencePrompt,
		promptStatus, promptOccurrenceCount, account.WaitOccurrenceTotal,
	))
	var promptOccurrenceSum float64
	for i := 0; i < promptOccurrenceCount; i++ {
		promptOccurrenceSum += account.WaitOccurrences[i].DurationMs
	}
	notes = append(notes, fmt.Sprintf(
		"%s=%.3f",
		types.TraceNoteKeyTargetWaitOccurrencePromptSum,
		promptOccurrenceSum,
	))
	for i := 0; i < promptOccurrenceCount; i++ {
		notes = append(notes, types.TraceNoteKeyTargetWaitOccurrence+"="+roster[i])
	}
	setRecord := types.ObservationRecord{
		ID:              fmt.Sprintf("trace_query:%s#target_window_wait_occurrences", scope),
		Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard,
		ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span: types.ObservationSpan{
			LineStart: lineStart,
			LineEnd:   lineEnd,
			StartTs:   account.Window.StartTs,
			EndTs:     account.Window.EndTs,
		},
		ClaimKey:    "target_window_wait_occurrences:" + subject,
		Subject:     subject,
		Predicate:   "target_window_wait_occurrences",
		Object:      account.WaitOccurrenceStatus,
		Value:       strconv.Itoa(account.WaitOccurrenceEmitted),
		Unit:        "occurrences",
		ResultCount: &total,
		Summary:     summary,
		RichNotes:   notes,
		SupportRefs: traceQueryObservationSupportRefs(ref, lineStart, lineEnd),
		ObservedAt:  at,
		Confidence:  0.95,
	}
	out := []types.ObservationRecord{setRecord}
	for _, occurrence := range account.WaitOccurrences {
		occurrenceEndLine := occurrence.EndLine
		if occurrence.ReasonLine > occurrenceEndLine {
			occurrenceEndLine = occurrence.ReasonLine
		}
		iowait := "unknown"
		if occurrence.IOWaitKnown {
			iowait = "0"
			if occurrence.IOWait {
				iowait = "1"
			}
		}
		object := fmt.Sprintf(
			"state=%s;iowait=%s;caller=%s;reason_line=%d",
			occurrence.State, iowait, firstNonEmptyTraceString(occurrence.Caller, "unknown"), occurrence.ReasonLine,
		)
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#target_window_wait_occurrence:%d", scope, occurrence.Ordinal),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span: types.ObservationSpan{
				LineStart: occurrence.StartLine,
				LineEnd:   occurrenceEndLine,
				StartTs:   occurrence.StartTs,
				EndTs:     occurrence.EndTs,
			},
			ClaimKey:  fmt.Sprintf("target_window_wait_occurrence:%s:%d", subject, occurrence.Ordinal),
			Subject:   subject,
			Predicate: "target_window_wait_occurrence",
			Object:    object,
			Value:     traceQueryObservationMSValue(occurrence.DurationMs),
			Unit:      "ms",
			Summary:   roster[occurrence.Ordinal-1],
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeySelectedWindow, selectedWindow},
				{types.TraceNoteKeyTargetWaitOccurrencePrevStateRaw, occurrence.PrevStateRaw},
			}),
			SupportRefs: traceQueryObservationSupportRefs(
				ref,
				occurrence.StartLine,
				occurrenceEndLine,
			),
			ObservedAt: at,
			Confidence: 0.95,
		})
	}
	return out
}

// traceQueryApplyArtifactProvenance keeps the tracebundle path as the capture
// identity (CMP-1 partitioning must not split one calibrated bundle into a
// systrace tree and a perftrace tree), while replacing ambiguous bundle-line
// support refs with physical artifact + local-line coordinates. The record's
// Span remains the index-global virtual coordinate and Selector carries the
// reversible mapping for consumers that do not inspect SupportRefs.
func traceQueryApplyArtifactProvenance(result tracequery.Result, records []types.ObservationRecord) []types.ObservationRecord {
	if len(records) == 0 || len(result.TraceArtifacts) == 0 {
		return records
	}
	for i := range records {
		spans, passthroughRefs := traceQueryRecordArtifactSpans(result, records[i])
		if len(spans) == 0 {
			if source, ok := traceQuerySingleCompatibleArtifact(result.TraceArtifacts); ok {
				records[i].SourceRef.TimeDomain = source.TimeDomain
				records[i].SourceRef.CanonicalTimeDomain = source.CanonicalTimeDomain
				traceQueryApplyObservationClockSources(&records[i].SourceRef, []tracequery.TraceArtifactSource{source})
			}
			continue
		}
		refs := append([]string(nil), passthroughRefs...)
		selectors := make([]string, 0, len(spans))
		for _, span := range spans {
			lineEnd := span.LocalLineEnd
			if lineEnd <= 0 {
				lineEnd = span.LocalLineStart
			}
			if lineEnd == span.LocalLineStart {
				refs = append(refs, fmt.Sprintf("%s:%d", span.SourcePath, span.LocalLineStart))
			} else {
				refs = append(refs, fmt.Sprintf("%s:%d-%d", span.SourcePath, span.LocalLineStart, lineEnd))
			}
			selectors = append(selectors, fmt.Sprintf("%s:%d-%d[%s]", span.SourcePath, span.LocalLineStart, lineEnd, span.TimeDomain))
		}
		records[i].SupportRefs = dedupTraceQueryStrings(refs)
		selector := "artifact_spans=" + strings.Join(selectors, ",")
		if strings.TrimSpace(records[i].Span.Selector) == "" {
			records[i].Span.Selector = selector
		} else {
			records[i].Span.Selector += ";" + selector
		}
		records[i].SourceRef.TimeDomain = spans[0].TimeDomain
		records[i].SourceRef.CanonicalTimeDomain = spans[0].CanonicalTimeDomain
		for _, span := range spans[1:] {
			if !strings.EqualFold(span.TimeDomain, records[i].SourceRef.TimeDomain) {
				records[i].SourceRef.TimeDomain = "multiple_aligned_domains"
			}
			if !strings.EqualFold(span.CanonicalTimeDomain, records[i].SourceRef.CanonicalTimeDomain) {
				records[i].SourceRef.CanonicalTimeDomain = ""
			}
		}
		traceQueryApplyObservationClockSources(&records[i].SourceRef, traceQueryArtifactSourcesForSpans(result.TraceArtifacts, spans))
	}
	return records
}

func traceQueryArtifactSourcesForSpans(artifacts []tracequery.TraceArtifactSource, spans []tracequery.TraceArtifactSpan) []tracequery.TraceArtifactSource {
	byPath := make(map[string]tracequery.TraceArtifactSource, len(artifacts))
	for _, source := range artifacts {
		byPath[source.SourcePath] = source
	}
	seen := map[string]bool{}
	out := make([]tracequery.TraceArtifactSource, 0, len(spans))
	for _, span := range spans {
		if seen[span.SourcePath] {
			continue
		}
		source, ok := byPath[span.SourcePath]
		if !ok {
			continue
		}
		seen[span.SourcePath] = true
		out = append(out, source)
	}
	return out
}

func traceQueryApplyObservationClockSources(ref *types.ObservationSourceRef, sources []tracequery.TraceArtifactSource) {
	if ref == nil || len(sources) == 0 {
		return
	}
	first := sources[0]
	sameMapping := true
	for _, source := range sources[1:] {
		if source.ClockAlignment != first.ClockAlignment || source.ClockCalibrated != first.ClockCalibrated ||
			!traceQuerySameOptionalFloat(source.ClockOffsetSec, first.ClockOffsetSec) ||
			!traceQuerySameOptionalFloat(source.ClockSlope, first.ClockSlope) {
			sameMapping = false
			break
		}
	}
	if !sameMapping {
		ref.ClockAlignment = "multiple"
		ref.ClockCalibrated = false
		ref.ClockOffsetSec = nil
		ref.ClockSlope = nil
		return
	}
	ref.ClockAlignment = first.ClockAlignment
	ref.ClockCalibrated = first.ClockCalibrated
	ref.ClockOffsetSec = traceQueryCloneOptionalFloat(first.ClockOffsetSec)
	ref.ClockSlope = traceQueryCloneOptionalFloat(first.ClockSlope)
}

func traceQuerySameOptionalFloat(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return math.Float64bits(*a) == math.Float64bits(*b)
}

func traceQueryCloneOptionalFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func traceQueryRecordArtifactSpans(result tracequery.Result, record types.ObservationRecord) ([]tracequery.TraceArtifactSpan, []string) {
	var spans []tracequery.TraceArtifactSpan
	var passthrough []string
	for _, supportRef := range record.SupportRefs {
		lineStart, lineEnd, ok := traceQueryVirtualSupportRefRange(result.SourcePath, supportRef)
		if !ok {
			passthrough = append(passthrough, supportRef)
			continue
		}
		spans = append(spans, result.ResolveArtifactSpans(lineStart, lineEnd)...)
	}
	if len(spans) == 0 {
		spans = result.ResolveArtifactSpans(record.Span.LineStart, record.Span.LineEnd)
	}
	seen := map[string]bool{}
	compacted := make([]tracequery.TraceArtifactSpan, 0, len(spans))
	for _, span := range spans {
		key := fmt.Sprintf("%s\x00%d\x00%d\x00%s", span.SourcePath, span.LocalLineStart, span.LocalLineEnd, span.TimeDomain)
		if seen[key] {
			continue
		}
		seen[key] = true
		compacted = append(compacted, span)
	}
	return compacted, passthrough
}

func traceQueryVirtualSupportRefRange(sourcePath, supportRef string) (int, int, bool) {
	sourcePath = strings.TrimSpace(sourcePath)
	supportRef = strings.TrimSpace(supportRef)
	if sourcePath == "" || !strings.HasPrefix(supportRef, sourcePath+":") {
		return 0, 0, false
	}
	raw := strings.TrimPrefix(supportRef, sourcePath+":")
	startRaw, endRaw, hasRange := strings.Cut(raw, "-")
	start, err := strconv.Atoi(startRaw)
	if err != nil || start <= 0 {
		return 0, 0, false
	}
	end := start
	if hasRange {
		end, err = strconv.Atoi(endRaw)
		if err != nil || end < start {
			return 0, 0, false
		}
	}
	return start, end, true
}

func traceQuerySingleCompatibleArtifact(sources []tracequery.TraceArtifactSource) (tracequery.TraceArtifactSource, bool) {
	var selected tracequery.TraceArtifactSource
	count := 0
	for _, source := range sources {
		if !source.CausalCompatible {
			continue
		}
		selected = source
		count++
	}
	return selected, count == 1
}

func dedupTraceQueryStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// traceQueryResultCapacityTruncated is the single NEW-9 truncation predicate:
// true iff the engine published at least one typed ViewCompaction record for
// this result (tracequery Result.Compactions — the typed channel that marks
// truncated result rows). Precise boolean on the typed channel only; caveat
// prose never participates.
func traceQueryResultCapacityTruncated(result tracequery.Result) bool {
	return len(result.Compactions) > 0
}

func traceQueryTypedPriorityRichNotes(rank int, tier, typ, source, causality string, chainDepth int, score, impact, cumulativeImpact, effectiveImpact, targetImpact, projectedImpact, actualImpact, actualTotal, actualStart, actualEnd float64) []string {
	// RANKDIS-M18 (§29.104.17 裁定② 2026-07-16): a composite-score row's value
	// slots leave the ms-semantic note keys — same registry wire arm as the
	// JSON tag fork (RootCauseRankItem.MarshalJSON) and the rank text/unit
	// word faces. One row emits exactly ONE key family; every parser reads the
	// union. target_impact_ms / actual_* keep the ms suit on every row shape
	// (physical wall-clock ledgers by family definition — QH2-A 口径分离).
	impactKey, cumulativeKey, effectiveKey := types.TraceNoteKeyImpactMS, types.TraceNoteKeyCumulativeImpactMS, types.TraceNoteKeyEffectiveImpactMS
	projectedImpactKey, projectedTotalKey := "projected_impact_ms", "projected_total_ms"
	if tracequery.CausalTokenCompositeValueWire(strings.TrimSpace(typ)) {
		impactKey, cumulativeKey, effectiveKey = types.TraceNoteKeyImpactScore, types.TraceNoteKeyCumulativeImpactScore, types.TraceNoteKeyEffectiveImpactScore
		projectedImpactKey, projectedTotalKey = "projected_impact_score", "projected_total_score"
	}
	var notes []string
	if rank > 0 {
		notes = append(notes, fmt.Sprintf("%s=%d", types.TraceNoteKeyRank, rank))
	}
	if tier != "" {
		notes = append(notes, types.TraceNoteKeyTier+"="+tier)
	}
	if typ != "" {
		notes = append(notes, types.TraceNoteKeyType+"="+typ)
	}
	if impact > 0 {
		notes = append(notes, fmt.Sprintf("%s=%.3f", impactKey, impact))
	}
	if projectedImpact > 0 {
		notes = append(notes, fmt.Sprintf("%s=%.3f", projectedImpactKey, projectedImpact))
	}
	if cumulativeImpact > 0 {
		notes = append(notes, fmt.Sprintf("%s=%.3f", cumulativeKey, cumulativeImpact))
		notes = append(notes, fmt.Sprintf("%s=%.3f", projectedTotalKey, cumulativeImpact))
	}
	if effectiveImpact > 0 {
		notes = append(notes, fmt.Sprintf("%s=%.3f", effectiveKey, effectiveImpact))
	}
	if targetImpact > 0 {
		notes = append(notes, fmt.Sprintf("target_impact_ms=%.3f", targetImpact))
	}
	if actualImpact > 0 {
		notes = append(notes, fmt.Sprintf("%s=%.3f", types.TraceNoteKeyActualImpactMS, actualImpact))
	}
	if actualTotal > 0 {
		notes = append(notes, fmt.Sprintf("%s=%.3f", types.TraceNoteKeyActualTotalMS, actualTotal))
	}
	// DIAG A2 (§28.11-3(b) D-10, 2026-07-09): both actual calibers on one row
	// and >10% apart → typed disclosure (no value judged, no value edited).
	if caliber := traceQueryActualCaliberNote(actualImpact, actualTotal); caliber != "" {
		notes = append(notes, types.TraceNoteKeyActualCaliberNote+"="+caliber)
	}
	if actualWindow := traceQueryWindowValue(actualStart, actualEnd); actualWindow != "" {
		notes = append(notes, types.TraceNoteKeyActualWindow+"="+actualWindow)
	}
	if score > 0 {
		notes = append(notes, fmt.Sprintf("score=%.3f", score))
	}
	if source != "" {
		notes = append(notes, types.TraceNoteKeySource+"="+source)
	}
	if causality != "" {
		notes = append(notes, types.TraceNoteKeyCausality+"="+causality)
	}
	if chainDepth > 0 {
		notes = append(notes, fmt.Sprintf("%s=%d", types.TraceNoteKeyChainDepth, chainDepth))
	}
	return notes
}

// traceQueryTypedIOPressureRankAuthorityNotes publishes only the aggregate's
// authoritative activity identity. The engine may retain private background
// capping/ranking scalars, but those are neither a window projection nor a
// chain cumulative amount and therefore never enter the observation contract.
func traceQueryTypedIOPressureRankAuthorityNotes(rank int, tier string, item tracequery.RootCauseRankItem) []string {
	rankValue, depthValue := "", ""
	if rank > 0 {
		rankValue = strconv.Itoa(rank)
	}
	if item.ChainDepth > 0 {
		depthValue = strconv.Itoa(item.ChainDepth)
	}
	return traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyRank, rankValue},
		{types.TraceNoteKeyTier, tier},
		{types.TraceNoteKeyType, item.Type},
		{types.TraceNoteKeyIOPressureActivityIndex, traceQueryObservationMSValue(item.CumulativeImpactMs)},
		{types.TraceNoteKeySource, item.Source},
		{types.TraceNoteKeyCausality, item.Causality},
		{types.TraceNoteKeyChainDepth, depthValue},
	})
}

// traceQueryActualCaliberNote is the single DIAG A2 divergence judgment
// (§28.11-3(b), D-10): both actual calibers present on ONE row — the
// dominant-state segment actual (actual_impact lane) and the thread-level
// actual total (actual_total lane) — and diverging by MORE than 10% of the
// larger. Returns the closed enum value; "" otherwise (the note zero-drops).
// Precise arithmetic on two typed floats; nobody guesses which caliber is
// "right" and neither value is edited (disclosure only, zero weight).
func traceQueryActualCaliberNote(actualImpact, actualTotal float64) string {
	if actualImpact <= 0 || actualTotal <= 0 {
		return ""
	}
	larger := actualImpact
	if actualTotal > larger {
		larger = actualTotal
	}
	if math.Abs(actualTotal-actualImpact) > 0.10*larger {
		return types.TraceActualCaliberStateSegmentVsThreadTotal
	}
	return ""
}

func traceQueryTypedRootCauseStateRichNotes(item tracequery.RootCauseRankItem) []string {
	return traceQueryTypedRootCauseStateRichNotesForPublished(traceQueryRootCauseForPublication(item))
}

// traceQueryTypedRootCauseStateRichNotesForPublished consumes the rank copy
// already sealed by traceQueryPriorityResultForPublication. Keeping this
// helper separate prevents a valid background priority row whose private
// effective scalar was cleared from being re-validated as if zero had come
// from the engine.
func traceQueryTypedRootCauseStateRichNotesForPublished(item tracequery.RootCauseRankItem) []string {
	provenLower, unknownOrNonLower := traceQueryPriorityCoverageNoteValues(item.PriorityRelationCaliber, item.PriorityRelationProvenLowerMs, item.PriorityRelationUnknownOrNonLowerMs)
	refined := ""
	if item.DStateAllNonIOProven {
		// DSTATE-REFINE arm a (件③): boolean note only when the engine minted
		// the coverage proof (absence never guesses).
		refined = "true"
	}
	// CR-3 件② P10 (2026-07-12): the unconsumed-marker residual rides only
	// when the engine minted it (count > 0 ⇔ unanimous lane empty AND the
	// window holds markers for this thread).
	windowCount := ""
	if item.BlockedReasonWindowCount > 0 {
		windowCount = fmt.Sprintf("%d", item.BlockedReasonWindowCount)
	}
	// §29.50.5 (v5 P1 批 件②, 2026-07-13): the proof-partition honest
	// remainder marker — boolean note only when the engine minted it.
	remainder := ""
	if item.DStateCauseUnprovenRemainder {
		remainder = "true"
	}
	// RSPA (§29.61.10, 2026-07-14): the re-anchoring bipartition decomposition
	// — emitted only when the engine minted it (ChainAnchorFullMs > 0 ⇔ the
	// seat was migrated; the ⛓ clipped half carries the same floats with the
	// remainder marker absent).
	anchored, anchorFull, remainderSeat := "", "", ""
	if item.ChainAnchorFullMs > 0 {
		anchored = traceQueryObservationMSValue(item.ChainAnchoredMs)
		if anchored == "" {
			anchored = "0.000"
		}
		anchorFull = traceQueryObservationMSValue(item.ChainAnchorFullMs)
		if item.ChainAnchorRemainderSeat {
			remainderSeat = "true"
		}
	}
	// HMC377 fix round 3: the typed three-way split rides only when the
	// engine minted it (ChainAnchorUnwalkedMs > 0 beside the trio); the
	// outside part may legitimately be 0.000 and is forced onto the wire with
	// it. The unwalked seat's role marker rides on that seat alone.
	unwalked, outside, unwalkedSeat := "", "", ""
	if item.ChainAnchorFullMs > 0 && item.ChainAnchorUnwalkedMs > 0 {
		unwalked = traceQueryObservationMSValue(item.ChainAnchorUnwalkedMs)
		outside = traceQueryObservationMSValue(item.ChainAnchorOutsideMs)
		if outside == "" {
			outside = "0.000"
		}
	}
	if item.ChainAnchorUnwalkedSeat {
		unwalkedSeat = "true"
	}
	// RNB-1 (§29.88 R2, 2026-07-14): the case-A' ownership-divergence trio —
	// emitted only when the engine minted the divergence verdict; the chain-
	// lane Σ may legitimately be 0.000 (present-but-zero account), so it is
	// forced onto the wire whenever the marker rides.
	divergent, divergentChainLane, divergentCensus := "", "", ""
	if item.ChainAnchorOwnershipDivergent {
		divergent = "true"
		divergentChainLane = traceQueryObservationMSValue(item.ChainAnchorChainLaneMs)
		if divergentChainLane == "" {
			divergentChainLane = "0.000"
		}
		divergentCensus = traceQueryObservationMSValue(item.ChainAnchorCensusMs)
		if divergentCensus == "" {
			divergentCensus = "0.000"
		}
	}
	// RNB-1 R4 (§29.88.2): the whole-seat lane-demotion marker (values
	// untouched — only the channel word/position moved).
	laneDemoted := ""
	if item.ChainCredentialLaneDemoted {
		laneDemoted = "true"
	}
	// XLANE-1 件1 (§29.104.2): the fully-anchored satellite whose anchored
	// share is represented by the chain-lane seat (values untouched; honest
	// word family, never 无链上凭证).
	representedBySeat := ""
	if item.ChainAnchorRepresentedByChainSeat {
		representedBySeat = "true"
	}
	// HMC377 round 10 (R-377-10 ③): the share a partially represented
	// satellite's resolved claims hand to holders on the published board.
	representedHeld := traceQueryObservationMSValue(item.ChainAnchorRepresentedHeldMs)
	// HMC377 round 11 (R-377-11 ①): the share a withdrawn holder's published
	// successor took back.
	shareReturned := traceQueryObservationMSValue(item.ShareReturnedMs)
	// HMC377 round 12 (R-377-12 ③): the restriction subset's typed fields —
	// a restriction seat's whole restricted account, and on every row that
	// handed carved shares over the part rows on the published board count
	// and what the row counts itself (the face prints these engine numbers,
	// never a difference of its own). The three ride together: the account
	// only beside a share counted elsewhere.
	restrictedAccount, countedElsewhere, countedHere := traceQueryRestrictedSubsetNoteValues(item)
	// LEVELMERGE-1 件2 (方案 P 区间分账, 2026-07-18): the gated-share split
	// family — emitted only when the engine minted it (GatedShareFullMs > 0
	// ⇔ the split ran on this seat pair; the overlap key rides the fail-open
	// disclosure arm exclusively; claim seats accompany either shape).
	gatedShareClaimed, gatedShareFull, gatedShareConstituent := "", "", ""
	if item.GatedShareFullMs > 0 {
		gatedShareClaimed = traceQueryObservationMSValue(item.GatedShareClaimedMs)
		if gatedShareClaimed == "" {
			gatedShareClaimed = "0.000"
		}
		gatedShareFull = traceQueryObservationMSValue(item.GatedShareFullMs)
		if item.GatedShareConstituentSeat {
			gatedShareConstituent = "true"
		}
	}
	gatedShareOverlap := traceQueryObservationMSValue(item.GatedShareOverlapDisclosureMs)
	gatedShareClaimSeats := strings.Join(item.GatedShareClaimSeats, ",")
	// HMC377 round 10 (R-377-10 ②): the publication gate withdrew every claim
	// seat of this split.
	gatedShareClaimWithdrawn := ""
	if item.GatedShareClaimWithdrawn {
		gatedShareClaimWithdrawn = "true"
	}
	// PARTSPLIT-1 (§29.150④, 2026-07-19): the R4-mirror refusal record — the
	// four fields ride together or not at all (stamped atomically at the
	// single engine refusal site; the pair presence IS the typed record).
	gatedCompositePre, gatedCompositePost, gatedCompositeAnchorTs, gatedCompositeVia := "", "", "", ""
	if item.GatedCompositeEdgePreShareMs > 0 && item.GatedCompositeEdgePostShareMs > 0 &&
		item.GatedCompositeEdgeAnchorTs > 0 {
		gatedCompositePre = traceQueryObservationMSValue(item.GatedCompositeEdgePreShareMs)
		gatedCompositePost = traceQueryObservationMSValue(item.GatedCompositeEdgePostShareMs)
		gatedCompositeAnchorTs = traceQueryTypedPositiveTimestamp(item.GatedCompositeEdgeAnchorTs)
		gatedCompositeVia = item.GatedCompositeEdgeAnchorVia
	}
	closure := ""
	if item.ResourceCompletionClosure {
		closure = "true"
	}
	dStateValue := traceQueryObservationMSValue(item.DStateMs)
	ioWaitValue := traceQueryObservationMSValue(item.IOWaitMs)
	if strings.TrimSpace(item.Type) == "io_pressure" {
		// A score input is not an independently measured state account.
		dStateValue = tracequery.IOActivityDurationContribution(item.DStateMs)
		ioWaitValue = tracequery.IOActivityDurationContribution(item.IOWaitMs)
	}
	// RNB-2 件5 AFF-EVID (§29.88.6, 2026-07-15): the affinity/cpuset judgment
	// payload — emitted only when the engine minted it (fields ride only the
	// window_stats.cpu_constraints seat; absence never guesses). HMC377 round
	// 16 (R-377-16 ④): the pairs are traceQueryCPUConstraintKVs, the one list
	// the rank preview row of a row holding the seat's time prints too.
	notes := traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyDominantState, item.DominantState},
		{types.TraceNoteKeyRunning, traceQueryObservationMSValue(item.RunningMs)},
		{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(item.RunnableMs)},
		{types.TraceNoteKeySleep, traceQueryObservationMSValue(item.SleepMs)},
		{types.TraceNoteKeyDState, dStateValue},
		{types.TraceNoteKeyIOWait, ioWaitValue},
		{types.TraceNoteKeyPriorityRelationCaliber, item.PriorityRelationCaliber},
		{types.TraceNoteKeyPriorityRelationProvenLowerMS, provenLower},
		{types.TraceNoteKeyPriorityRelationUnknownOrNonLowerMS, unknownOrNonLower},
		{types.TraceNoteKeyPriorityRelationArtifactSources, traceQueryPriorityArtifactSourcesValue(item.PriorityRelationArtifactSources)},
		{types.TraceNoteKeyDStateRefinedNonIO, refined},
		{types.TraceNoteKeyBlockedReasonCaller, sanitizeForBanner(item.BlockedReasonCaller)},
		{types.TraceNoteKeyBlockedReasonWindowCount, windowCount},
		{types.TraceNoteKeyBlockedReasonWindowCaller, sanitizeForBanner(item.BlockedReasonWindowCaller)},
		{types.TraceNoteKeyDStateCauseUnprovenRemainder, remainder},
		{types.TraceNoteKeyChainAnchored, anchored},
		{types.TraceNoteKeyChainAnchorFull, anchorFull},
		{types.TraceNoteKeyChainAnchorRemainderSeat, remainderSeat},
		{types.TraceNoteKeyChainAnchorUnwalked, unwalked},
		{types.TraceNoteKeyChainAnchorOutside, outside},
		{types.TraceNoteKeyChainAnchorUnwalkedSeat, unwalkedSeat},
		{types.TraceNoteKeyChainAnchorOwnershipDivergent, divergent},
		{types.TraceNoteKeyChainAnchorChainLane, divergentChainLane},
		{types.TraceNoteKeyChainAnchorCensus, divergentCensus},
		{types.TraceNoteKeyChainCredentialLaneDemoted, laneDemoted},
		{types.TraceNoteKeyChainAnchorRepresentedByChainSeat, representedBySeat},
		{types.TraceNoteKeyChainAnchorRepresentedHeld, representedHeld},
		{types.TraceNoteKeyShareReturned, shareReturned},
		{types.TraceNoteKeyRestrictedReadyAccount, restrictedAccount},
		{types.TraceNoteKeyShareCountedElsewhere, countedElsewhere},
		{types.TraceNoteKeyShareCountedHere, countedHere},
		{types.TraceNoteKeyGatedShareClaimed, gatedShareClaimed},
		{types.TraceNoteKeyGatedShareFull, gatedShareFull},
		{types.TraceNoteKeyGatedShareConstituentSeat, gatedShareConstituent},
		{types.TraceNoteKeyGatedShareClaimSeats, gatedShareClaimSeats},
		{types.TraceNoteKeyGatedShareOverlap, gatedShareOverlap},
		{types.TraceNoteKeyGatedShareClaimWithdrawn, gatedShareClaimWithdrawn},
		{types.TraceNoteKeyGatedCompositeEdgePreShare, gatedCompositePre},
		{types.TraceNoteKeyGatedCompositeEdgePostShare, gatedCompositePost},
		{types.TraceNoteKeyGatedCompositeEdgeAnchorTs, gatedCompositeAnchorTs},
		{types.TraceNoteKeyGatedCompositeEdgeAnchorVia, gatedCompositeVia},
		// R3-IMPL (§29.88.1, 2026-07-15): the host-edge-anchored semantic
		// seat's credential disclosure pair (boundary ts is µs-verifiable
		// against the raw wakeup line; zero-dropped on every other row).
		{types.TraceNoteKeyHostWakeupEdgeAnchorTs, traceQueryTypedPositiveTimestamp(item.HostWakeupEdgeAnchorTs)},
		{types.TraceNoteKeyHostWakeupEdgeAnchorVia, item.HostWakeupEdgeAnchorVia},
	})
	notes = append(notes, traceQueryTypedKVNotes(traceQueryCPUConstraintKVs(item))...)
	return append(notes, traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyResourceCompletionClosure, closure},
		{types.TraceNoteKeyIOValueCaliber, types.NormalizeTraceIOValueCaliber(item.IOValueCaliber)},
	})...)
}

// traceQueryShareHolderPositions maps every share-holder key the engine
// assigned to the holder's 1-based position among the emitted rank rows (the
// position the rank record identity carries).
func traceQueryShareHolderPositions(rows []tracequery.RootCauseRankItem) map[string]int {
	var out map[string]int
	for i, row := range rows {
		if key := strings.TrimSpace(row.ShareHolderKey); key != "" {
			if out == nil {
				out = map[string]int{}
			}
			if _, seen := out[key]; !seen {
				out[key] = i + 1
			}
		}
	}
	return out
}

// traceQueryShareClaimsNotes carries the engine-resolved share claims of one
// rank row (HMC377 fix round 5): typed holder references by board position —
// a holder the engine resolved but the emission cannot place rides without a
// position (it reads as compacted, never as a guessed seat).
func traceQueryShareClaimsNotes(item tracequery.RootCauseRankItem, positions map[string]int) []string {
	if len(item.ShareClaims) == 0 {
		return nil
	}
	return traceQueryTypedKVNotes([][2]string{{types.TraceNoteKeyShareClaims, types.EncodeTraceShareClaimsNote(traceQueryShareClaimNoteEntries(item, positions))}})
}

// traceQueryRestrictedSubsetNoteValues are the restriction subset's typed
// fields (HMC377 round 12, R-377-12 ③) as a rank row's record carries them:
// the account, the share counted elsewhere and the share counted here ride
// together, only beside a share counted elsewhere. The rank summary's reading
// of the row (traceQueryRankRestrictedReadySeat) reads the same values.
func traceQueryRestrictedSubsetNoteValues(item tracequery.RootCauseRankItem) (account, elsewhere, here string) {
	if item.ShareCountedElsewhereMs <= 0 {
		return "", "", ""
	}
	elsewhere = traceQueryObservationMSValue(item.ShareCountedElsewhereMs)
	here = traceQueryObservationMSValue(item.ShareCountedHereMs)
	if here == "" {
		here = "0.000"
	}
	return traceQueryObservationMSValue(item.RestrictedReadyAccountMs), elsewhere, here
}

// traceQueryShareClaimNoteEntries are the typed share-claim entries of one rank
// row as its record's share_claims note carries them (traceQueryShareClaimsNotes),
// holders named by their board positions.
func traceQueryShareClaimNoteEntries(item tracequery.RootCauseRankItem, positions map[string]int) []types.TraceShareClaimNote {
	claims := make([]types.TraceShareClaimNote, 0, len(item.ShareClaims))
	for _, c := range item.ShareClaims {
		note := types.TraceShareClaimNote{Part: string(c.Part), Role: string(c.Role), ShareMS: c.ShareMs, Resolved: c.Resolved, Exact: c.Exact, Represented: c.Represented}
		// HMC377 round 11 (R-377-11 ①): a claim resolved per held segment
		// carries its resolved / returned / successor reading when a reader
		// acts on it — a represented claim resolved in part, or a claim the
		// publication's successor rule touched. Every other claim keeps the
		// seven-field entry (holders named only when it resolves whole).
		note.Extended = c.ReturnedMs > 0 || c.Successor || (c.Represented && !c.Resolved && c.ResolvedMs > 0)
		if note.Extended {
			note.ResolvedMS, note.ReturnedMS, note.Successor = c.ResolvedMs, c.ReturnedMs, c.Successor
		}
		if c.Resolved || note.Extended {
			for _, key := range c.HolderKeys {
				if pos, ok := positions[key]; ok {
					note.HolderPositions = append(note.HolderPositions, pos)
				}
			}
		}
		claims = append(claims, note)
	}
	return claims
}

func traceQueryTypedRootCauseIOPressureRichNotes(item tracequery.RootCauseRankItem) []string {
	if strings.TrimSpace(item.Type) != "io_pressure" || strings.TrimSpace(item.IOPressureSignal) == "" {
		return nil
	}
	scoreBreakdown := ""
	comparisonScope := ""
	absoluteLevel := ""
	if strings.TrimSpace(item.IOPressureSignal) == "blocked_reason_iowait_count_only" &&
		strings.TrimSpace(item.IOPressureScoreCaliber) == tracequery.IOPressureScoreCaliberCountWeightedActivityIndex {
		scoreBreakdown = fmt.Sprintf("iowait_blocked_count(%d)*5=%.3f", item.IOPressureIOWaitBlockedCount, float64(item.IOPressureIOWaitBlockedCount)*5)
		comparisonScope = "same_score_caliber_capture_conditions_and_window_duration"
		absoluteLevel = "not_defined"
	}
	return traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyIOPressureSignal, item.IOPressureSignal},
		{types.TraceNoteKeyIOPressureEvidenceQuality, item.IOPressureEvidenceQuality},
		{types.TraceNoteKeyIOPressureScoreCaliber, item.IOPressureScoreCaliber},
		{types.TraceNoteKeyIOPressureActivityIndex, traceQueryObservationMSValue(item.CumulativeImpactMs)},
		{"score_breakdown", scoreBreakdown},
		{"comparison_scope", comparisonScope},
		{"absolute_level", absoluteLevel},
		{types.TraceNoteKeyIOPressureIOWaitBlockedCount, strconv.Itoa(item.IOPressureIOWaitBlockedCount)},
		{types.TraceNoteKeyIOPressureBlockMaxMS, tracequery.IOActivityDurationContribution(item.IOPressureBlockMaxLatencyMs)},
		{types.TraceNoteKeyIOPressureStorageMaxMS, tracequery.IOActivityDurationContribution(item.IOPressureStorageMaxLatencyMs)},
		{types.TraceNoteKeyIOPressureFileBytes, fmt.Sprintf("%d", item.IOPressureFileIOBytes)},
		{types.TraceNoteKeyIOPressureFileEvents, strconv.Itoa(item.IOPressureFileIOEvents)},
		{types.TraceNoteKeyIOPressurePageCacheChurn, strconv.Itoa(item.IOPressurePageCacheChurn)},
		{types.TraceNoteKeyIOPressureConclusion, traceQueryIOPressureConclusion(item.IOPressureEvidenceQuality)},
	})
}

// traceQuerySelfSupplyFoldSeatCapExempt (A2 件11(a), §29.192/.192.2 修正,
// 2026-07-21): the analysis target's OWN running supply-fold deficit seat
// (rank_self_running_fold mint, §29.93) is exempt from the per-family wire
// POSITION cap — a deficit seat that exists (deficit>0) must reach the causal
// TREE face even on a crowded board (the engine's §29.93.3 selfSide lane
// already preserves it past the BOARD cap; this closes the second, wire-side
// swallow point). Precise typed predicate only: the self wall-clock on-chain
// basis + the analysis-target subject stamp + a positive fold deficit. The ◎
// overview gets ZERO exemption (its TOP5 value cut competes normally — the
// §29.192.2 correction). Positive engine-ranked seats are handled by the
// publication-boundary wrapper below; ordinary rank-0 rows keep the cut.
func traceQuerySelfSupplyFoldSeatCapExempt(item tracequery.RootCauseRankItem) bool {
	return item.SupplyFoldDeficitMs > 0 && item.SubjectIsAnalysisTarget &&
		strings.TrimSpace(item.OnChainBasis) == tracequery.RootCauseOnChainBasisSelfWallClockInterval
}

// traceQueryRootCauseRankRowCapExempt preserves the engine's authoritative
// publication boundary across the observation transport.  A positive Rank is
// a precise, engine-minted board seat, so a generic per-family position cap may
// not erase it after the fact.  Rank-0 diagnostic and context rows retain the
// normal cap, except for the independently ruled self supply-fold seat.
func traceQueryRootCauseRankRowCapExempt(item tracequery.RootCauseRankItem) bool {
	return item.Rank > 0 || traceQuerySelfSupplyFoldSeatCapExempt(item)
}

// traceQueryRankRecordEmitted is THE predicate of which rank rows (Items then
// AbsorbedItems, at position i) publish an observation record: every face
// that reads the rank board through its records reads exactly these rows
// (the restricted-ready decision of the rank summary included, R-377-17 ⑥).
//
// The engine has already applied the root-cause candidate and side-row
// budgets before assigning ordinals. The transport-side position cap
// therefore applies only to unseated diagnostics: cutting a Rank>0 row would
// create an ordinal hole and silently remove an authoritative published cause
// from the projection, and the typed exemption also retains the target's own
// supply-fold deficit seat, whose historical rank may be zero. A row with
// neither a type nor a summary publishes nothing.
func traceQueryRankRecordEmitted(i int, item tracequery.RootCauseRankItem) bool {
	if i >= traceQueryWidthTypedFamilyRowCap() && !traceQueryRootCauseRankRowCapExempt(item) {
		return false
	}
	return strings.TrimSpace(item.Type) != "" || strings.TrimSpace(item.Summary) != ""
}

// traceQueryRankRecordID is the identity of the rank row at board position
// pos (1-based, Items then AbsorbedItems): it keys on the position, not the
// rank ordinal (G9 rows without a board seat carry Rank=0). Share-claim
// holder positions resolve to the same ids (types.ParseTraceShareClaimsNote).
func traceQueryRankRecordID(scope string, pos int) string {
	return fmt.Sprintf("trace_query:%s#root_cause_rank:%d", scope, pos)
}

// traceQueryWakeupCausalImpactFoldRecord builds the PTS zero-silent-drop fold
// record (#68 用户裁定 2026-07-05: 凡 on-chain 项必须提及+进树,多则折叠+计数):
// the ON-CHAIN causal-impact rows beyond the per-family wire cap fold into ONE
// counted record — count + min–max range + an up-to-8 subject roster ride the
// typed folded_* notes (projection compile re-materializes the fold row); the
// full per-row detail remains in the stored raw payload. ok=false when the
// overflow contains no on-chain row (off-chain overflow must not borrow the
// on-chain lane).
func traceQueryWakeupCausalImpactFoldRecord(scope string, ref types.ObservationSourceRef, at string,
	overflow []tracequery.WakeupCausalImpact, window tracequery.TimeWindow) (types.ObservationRecord, bool) {
	var members []tracequery.WakeupCausalImpact
	for _, impact := range overflow {
		if impact.OnChain {
			members = append(members, impact)
		}
	}
	if len(members) == 0 {
		return types.ObservationRecord{}, false
	}
	var minMS, maxMS float64
	maxSubject, maxState := "", ""
	span := types.ObservationSpan{}
	var subjects []string
	seen := map[string]bool{}
	measurementInputs := make([]*types.TraceSchedulerMeasurementSources, 0, len(members))
	for _, member := range members {
		measurementInputs = append(measurementInputs, member.MeasurementSources)
		v := member.DominantImpactMs
		if minMS == 0 || (v > 0 && v < minMS) {
			minMS = v
		}
		if v > maxMS {
			maxMS = v
			// A2 件5② (§29.179 委托, 2026-07-21): carry the max member's
			// identity so the fold row can render the RUN2FIX-A 件2
			// max-member disclosure. 宁漏勿假: the label placeholder
			// ("unknown-thread") is not a nameable witness — it clears both.
			if label := strings.TrimSpace(traceThreadLabel(member.Thread)); label != "" && label != "unknown-thread" {
				maxSubject, maxState = label, strings.TrimSpace(member.DominantState)
			} else {
				maxSubject, maxState = "", ""
			}
		}
		if member.LineStart > 0 && (span.LineStart <= 0 || member.LineStart < span.LineStart) {
			span.LineStart = member.LineStart
		}
		if member.LineEnd > span.LineEnd {
			span.LineEnd = member.LineEnd
		}
		if member.Window.StartTs > 0 && (span.StartTs <= 0 || member.Window.StartTs < span.StartTs) {
			span.StartTs = member.Window.StartTs
		}
		if member.Window.EndTs > span.EndTs {
			span.EndTs = member.Window.EndTs
		}
		if label := strings.TrimSpace(traceThreadLabel(member.Thread)); label != "" && !seen[label] && len(subjects) < 8 {
			seen[label] = true
			subjects = append(subjects, label)
		}
	}
	return types.ObservationRecord{
		ID:                 fmt.Sprintf("trace_query:%s#wakeup_causal_impact_fold", scope),
		MeasurementSources: types.MergeTraceSchedulerMeasurementSources(measurementInputs...),
		Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:           "trace_query",
		Role:               types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy:    types.ClaimGroundingHard,
		ProvenanceLane:     types.ObservationProvenanceObservedDirectCause,
		SourceRef:          ref,
		Span:               span,
		ClaimKey:           "wakeup_causal_impact:folded_overflow",
		Predicate:          "wakeup_causal_impact",
		Value:              traceQueryObservationMSValue(maxMS),
		Unit:               "ms",
		Summary: fmt.Sprintf("%d on-chain causal-impact rows beyond the typed row cap folded (max %.3fms); full rows remain in the stored trace_query payload",
			len(members), maxMS),
		RichNotes: traceQueryTypedKVNotes([][2]string{
			{types.TraceNoteKeyCausality, traceQueryCausalityLabel(true)},
			{types.TraceNoteKeyChainRelevance, "on_chain"},
			{types.TraceNoteKeyImpact, traceQueryObservationMSValue(maxMS)},
			{types.TraceNoteKeyFoldedRows, strconv.Itoa(len(members))},
			{types.TraceNoteKeyFoldedMinMS, traceQueryObservationMSValue(minMS)},
			{types.TraceNoteKeyFoldedMaxMS, traceQueryObservationMSValue(maxMS)},
			{types.TraceNoteKeyFoldedSubjects, strings.Join(subjects, ",")},
			// A2 件5②: max-member identity carriers (zero-dropped when the
			// max member had no label — typedKVNotes drops empty values).
			{types.TraceNoteKeyFoldedMaxSubject, maxSubject},
			{types.TraceNoteKeyFoldedMaxStateKind, maxState},
			// DIAG A1 (§28.11-3(a) G12, 2026-07-09): µs-tie member roster at
			// THIS wire-side take-MAX merge point (zero-dropped when <2 tie).
			{types.TraceNoteKeySameValueMembers, traceQuerySameValueMemberNote(members, maxMS)},
			{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(window)},
		}),
		SupportRefs: traceQueryObservationSupportRefs(ref, span.LineStart, span.LineEnd),
		ObservedAt:  at,
		Confidence:  0.78,
	}, true
}

// traceQuerySameValueMemberNote is the wire-side DIAG A1 tie collector
// (§28.11-3(a), same strict criterion as the projection folds —
// types.TraceCausalProjectionSameValueTieMS): members whose dominant impact
// ties the fold's published MAX to the µs are disclosed as
// "<subject>@<line_start>-<line_end>" comma-joined entries (cap 4). "" when
// fewer than two members with a NON-EMPTY thread label tie (复核 P3-1
// symmetry: a label-less member cannot be a nameable witness — the consumer
// parser discards subject-less entries, so the producer never mints them).
// The note zero-drops. Disclosure only: callers pass the already-final maxMS
// and never read anything back.
func traceQuerySameValueMemberNote(members []tracequery.WakeupCausalImpact, maxMS float64) string {
	if maxMS <= 0 {
		return ""
	}
	var entries []string
	for _, member := range members {
		label := strings.TrimSpace(traceThreadLabel(member.Thread))
		if label == "" {
			continue
		}
		v := member.DominantImpactMs
		if v <= 0 || math.Abs(v-maxMS) >= types.TraceCausalProjectionSameValueTieMS {
			continue
		}
		if len(entries) < 4 {
			entries = append(entries, fmt.Sprintf("%s@%d-%d", label, member.LineStart, member.LineEnd))
		}
	}
	if len(entries) < 2 {
		return ""
	}
	return strings.Join(entries, ",")
}

// traceQueryAggregateFoldTieNote renders the engine-computed P2-1 tie roster
// into the same "<subject>@<line_start>-<line_end>" comma-joined note form as
// traceQuerySameValueMemberNote (single parser downstream —
// traceCausalProjectionParseSameValueMembers). The engine helper already
// enforces the ≥2-labeled-ties / cap-4 / strict-band discipline, so this is a
// pure formatter; "" zero-drops the note.
func traceQueryAggregateFoldTieNote(ties []tracequery.WakeupCausalAggregateFoldTieMember) string {
	if len(ties) < 2 {
		return ""
	}
	entries := make([]string, 0, len(ties))
	for _, tie := range ties {
		label := strings.TrimSpace(tie.Label)
		if label == "" {
			continue
		}
		entries = append(entries, fmt.Sprintf("%s@%d-%d", label, tie.LineStart, tie.LineEnd))
	}
	if len(entries) < 2 {
		return ""
	}
	return strings.Join(entries, ",")
}

// traceQueryWakeupCausalAggregateFoldRecord builds the PTS-2 engine-level
// aggregate fold record (#69 用户条件裁定 2026-07-06): the engine's aggregate
// top-8 trim folded its rank>8 overflow into ONE bounded synthetic member
// (ChainResult.AggregatedImpactsFold) — this record carries that fold onto the
// SAME typed folded_* note lane as the wire-cap fold above (NKR 折叠族 reuse,
// zero new key families), so the projection compile re-materializes it through
// the existing MergedCount pipeline (caliber source / never leads / never
// badges / fold-row rendering all现成). The published value is the member MAX
// — wall clock never sums across threads. Aggregate members are on-chain by
// construction (ChainDepth>0 filter at aggregation).
func traceQueryWakeupCausalAggregateFoldRecord(scope string, ref types.ObservationSourceRef, at string,
	fold tracequery.WakeupCausalAggregateFold, window tracequery.TimeWindow) types.ObservationRecord {
	span := types.ObservationSpan{
		LineStart: fold.LineStart,
		LineEnd:   fold.LineEnd,
		StartTs:   fold.FirstTs,
		EndTs:     fold.LastTs,
	}
	return types.ObservationRecord{
		ID:              fmt.Sprintf("trace_query:%s#wakeup_causal_aggregate_fold", scope),
		Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard,
		ProvenanceLane:  types.ObservationProvenanceObservedDirectCause,
		SourceRef:       ref,
		Span:            span,
		ClaimKey:        "wakeup_causal_aggregate:folded_overflow",
		Predicate:       "wakeup_causal_aggregate",
		Value:           traceQueryObservationMSValue(fold.MaxImpactMs),
		Unit:            "ms",
		Summary: fmt.Sprintf("%d aggregated wakeup-causal pairs beyond the engine top-8 folded (max %.3fms); full per-hop causal impact rows remain in the stored trace_query payload",
			fold.Groups, fold.MaxImpactMs),
		RichNotes: traceQueryTypedKVNotes([][2]string{
			{types.TraceNoteKeyCausality, traceQueryCausalityLabel(true)},
			{types.TraceNoteKeyChainRelevance, "on_chain"},
			{types.TraceNoteKeyImpact, traceQueryObservationMSValue(fold.MaxImpactMs)},
			{types.TraceNoteKeyFoldedRows, strconv.Itoa(fold.Groups)},
			{types.TraceNoteKeyFoldedMinMS, traceQueryObservationMSValue(fold.MinImpactMs)},
			{types.TraceNoteKeyFoldedMaxMS, traceQueryObservationMSValue(fold.MaxImpactMs)},
			{types.TraceNoteKeyFoldedSubjects, strings.Join(fold.Subjects, ",")},
			// A2 件5②: engine-computed max-member identity carriers (empty
			// values drop; all-or-nothing at the engine mint).
			{types.TraceNoteKeyFoldedMaxSubject, strings.TrimSpace(fold.MaxSubject)},
			{types.TraceNoteKeyFoldedMaxStateKind, strings.TrimSpace(fold.MaxStateKind)},
			// P2-1 (DIAG A1 第四取最大点, G12-ENG batch, 2026-07-09): the
			// engine's own tie roster rides the EXISTING same_value_members
			// note (zero new keys; the projection compile re-materializes it
			// into node.SameValueMembers — consumer chain built by DIAG A1).
			{types.TraceNoteKeySameValueMembers, traceQueryAggregateFoldTieNote(fold.SameValueMembers)},
			{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(window)},
		}),
		SupportRefs: traceQueryObservationSupportRefs(ref, span.LineStart, span.LineEnd),
		ObservedAt:  at,
		Confidence:  0.80,
	}
}

func traceQueryTypedCausalImpactRichNotes(impact tracequery.WakeupCausalImpact) []string {
	impact = traceQueryPriorityCausalImpactForPublication(impact)
	views := traceQueryCausalImpactRecommendedViews(impact)
	relation := traceQueryPriorityRelationForPublication(impact.PriorityRelation, impact.PriorityRelationCaliber)
	inversion := traceQueryPriorityInversionForPublication(impact.PriorityInversionCandidate, impact.PriorityRelationCaliber)
	effectiveImpact := impact
	effectiveImpact.PriorityInversionCandidate = inversion
	effectiveMs := tracequery.WakeupCausalImpactEffectiveImpactMs(effectiveImpact)
	provenLower, unknownOrNonLower := traceQueryPriorityCoverageNoteValues(impact.PriorityRelationCaliber, impact.PriorityRelationProvenLowerMs, impact.PriorityRelationUnknownOrNonLowerMs)
	gated, gatedRunnable, gatedRunningDeficit, gatedCapability, gatedTopology, gatedFreqOnlyReason := "", "", "", "", "", ""
	if inversion {
		gated = traceQueryObservationMSValue(impact.PriorityInversionGatedMs)
		gatedRunnable = traceQueryObservationMSValue(impact.GatedRunnableMs)
		gatedRunningDeficit = traceQueryObservationMSValue(impact.GatedRunningDeficitMs)
		gatedCapability = impact.GatedCapabilitySource
		gatedTopology = impact.GatedClusterTopology
		gatedFreqOnlyReason = impact.GatedCapabilityFreqOnlyReason
	}
	tier := ""
	if effectiveMs <= 0 {
		tier = tracequery.RootCauseTierContextOnly
	}
	notes := traceQueryTypedKVNotes([][2]string{
		// F-1 mutual pin: traceQueryTypedCount zero-drops, so ChainDepth==0
		// publishes NO depth= note. RN-14c consumers in
		// emit_investigation_complete.go (traceChainObservationTargetPID /
		// traceRunnableAnchorObservationPID) key depth 0 on that ABSENCE —
		// do not switch this note to always-print without updating them.
		{types.TraceNoteKeyDepth, traceQueryTypedCount(impact.ChainDepth)},
		// P0-E CHAIN-PATH (ledger §22.1): the impact row's owning branch
		// ordinal (zero-dropped on legacy rows) — display attach domain only.
		{types.TraceNoteKeyChainBranch, traceQueryTypedCount(impact.ChainBranch)},
		{types.TraceNoteKeyCausality, traceQueryCausalityLabel(impact.OnChain)},
		{types.TraceNoteKeyTier, tier},
		{types.TraceNoteKeyDominantState, impact.DominantState},
		// B7-T2 producer-minted exact segment-inventory identity. Empty on
		// absent, incomplete, or ambiguous accounts.
		{types.TraceNoteKeyStateAccountKey, impact.StateAccountKey},
		// The key is minted from the complete dominant-state inventory inside
		// impact.Window (the observation span). Consumers must also verify
		// that their displayed value still uses this raw, unmodified account.
		{types.TraceNoteKeyStateAccountComplete, traceQueryTypedBool(impact.StateAccountKey != "")},
		{types.TraceNoteKeyMeasuredOccurrenceGroupKey, impact.MeasuredOccurrenceGroupKey},
		{types.TraceNoteKeyImpact, traceQueryObservationMSValue(impact.DominantImpactMs)},
		// PTV5 Q1 (#68 用户裁定 2026-07-05, 上游根治): every wakeup_causal_impact
		// row publishes its effective attribution with the SAME semantics as
		// the root_cause_rank lane (rootCauseEffectiveImpactMs): periodic rows
		// keep the VS-1 discounted lane (appended below, 0 included), inversion
		// candidates publish the R5d gated composite, plain rows publish the
		// raw attribution (no discount applies → effective == raw).
		{types.TraceNoteKeyEffectiveImpactMS, traceQueryCausalImpactEffectiveNoteValue(effectiveImpact)},
		{types.TraceNoteKeyProjectedImpact, traceQueryObservationMSValue(impact.ProjectedImpactMs)},
		{types.TraceNoteKeyTotal, traceQueryObservationMSValue(impact.TotalMs)},
		{"projected_total", traceQueryObservationMSValue(impact.ProjectedTotalMs)},
		{types.TraceNoteKeyActualImpact, traceQueryObservationMSValue(impact.ActualImpactMs)},
		{types.TraceNoteKeyActualTotal, traceQueryObservationMSValue(impact.ActualTotalMs)},
		// DIAG A2 (§28.11-3(b) D-10): two actual calibers >10% apart on one
		// row → typed disclosure (zero-dropped otherwise).
		{types.TraceNoteKeyActualCaliberNote, traceQueryActualCaliberNote(impact.ActualImpactMs, impact.ActualTotalMs)},
		{types.TraceNoteKeyActualWindow, traceQueryWindowValue(impact.ActualWindow.StartTs, impact.ActualWindow.EndTs)},
		{"target_impact", traceQueryObservationMSValue(impact.TargetBlockedMs)},
		{types.TraceNoteKeyFragments, traceQueryTypedCount(impact.FragmentCount)},
		{types.TraceNoteKeySwitches, traceQueryTypedCount(impact.StateSwitches)},
		{types.TraceNoteKeyMaxSegment, traceQueryObservationMSValue(impact.MaxSegmentMs)},
		{types.TraceNoteKeyP95Segment, traceQueryObservationMSValue(impact.P95SegmentMs)},
		{types.TraceNoteKeyRunning, traceQueryObservationMSValue(impact.RunningMs)},
		{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(impact.RunnableMs)},
		{types.TraceNoteKeySleep, traceQueryObservationMSValue(impact.SleepMs)},
		{types.TraceNoteKeyDState, traceQueryObservationMSValue(impact.DStateMs)},
		{types.TraceNoteKeyIOWait, traceQueryObservationMSValue(impact.IOWaitMs)},
		{types.TraceNoteKeyActualRunning, traceQueryObservationMSValue(impact.ActualRunningMs)},
		{types.TraceNoteKeyActualRunnable, traceQueryObservationMSValue(impact.ActualRunnableMs)},
		{types.TraceNoteKeyActualSleep, traceQueryObservationMSValue(impact.ActualSleepMs)},
		{types.TraceNoteKeyActualDState, traceQueryObservationMSValue(impact.ActualDStateMs)},
		{types.TraceNoteKeyActualIOWait, traceQueryObservationMSValue(impact.ActualIOWaitMs)},
		{"priority", traceQueryPriorityPair(impact.Priority, impact.PriorityClass)},
		{types.TraceNoteKeyPrioritySource, impact.PrioritySource},
		{types.TraceNoteKeyPriorityArtifactSource, impact.PriorityArtifactSource},
		{"target_priority", traceQueryPriorityPair(impact.TargetPriority, impact.TargetPriorityClass)},
		{types.TraceNoteKeyTargetPrioritySource, impact.TargetPrioritySource},
		{types.TraceNoteKeyTargetPriorityArtifactSource, impact.TargetPriorityArtifactSource},
		{types.TraceNoteKeyPriorityRelation, relation},
		{types.TraceNoteKeyPriorityRelationCaliber, impact.PriorityRelationCaliber},
		{types.TraceNoteKeyPriorityRelationProvenLowerMS, provenLower},
		{types.TraceNoteKeyPriorityRelationUnknownOrNonLowerMS, unknownOrNonLower},
		{types.TraceNoteKeyPriorityRelationArtifactSources, traceQueryPriorityArtifactSourcesValue(impact.PriorityRelationArtifactSources)},
		{types.TraceNoteKeyPriorityInversionCandidate, traceQueryTypedBool(inversion)},
		{"priority_inversion_gated", gated},
		// §7.30.3 D3: the gated composite's typed composition (runnable full
		// amount + capacity-discounted weak-core running deficit).
		{types.TraceNoteKeyGatedRunnable, gatedRunnable},
		{types.TraceNoteKeyGatedRunningDeficit, gatedRunningDeficit},
		// CAP (§26 C3): the discounted component's capability caliber.
		// CAP-2: the cluster-topology source rides beside it.
		{types.TraceNoteKeyGatedCapability, gatedCapability},
		{types.TraceNoteKeyGatedClusterTopology, gatedTopology},
		// DISPHYG-3 件7: the gated freq_only cause token rides beside it.
		{types.TraceNoteKeyGatedFreqOnlyReason, gatedFreqOnlyReason},
		{types.TraceNoteKeyRecommendedViews, strings.Join(views, ",")},
		{types.TraceNoteKeyChainRequired, traceQueryTypedBool(impact.OnChain && traceQueryCausalImpactNeedsChain(impact.DominantState))},
		{types.TraceNoteKeyRecursive, traceQueryTypedBool(impact.OnChain && traceQueryCausalImpactRecursive(impact.DominantState))},
		{types.TraceNoteKeyNextStep, impact.NextStep},
		{types.TraceNoteKeyNextStepKind, impact.NextStepKind},
	})
	impactTimerCaller := ""
	if impact.PeriodicTimerWait {
		impactTimerCaller = tracequery.TimerWaitCallerSymbol(impact.DFamilyBlockedCaller)
	}
	notes = append(notes, traceQueryTypedPeriodicSourceRichNotes(impact.PeriodicSource, impact.DetectedPeriodMs, impact.LatenessMs, impact.EffectivePeriodicImpactMs, true, impactTimerCaller)...)
	// VS-2 (§7.10): supply-fold accounting of a running-dominant on-chain node.
	return append(notes, traceQueryTypedSupplyFoldRichNotes(impact.SupplyFoldBasis, impact.SupplyFoldDeficitMs, impact.SupplyFoldIdealMs)...)
}

// traceQueryTypedPeriodicSourceRichNotes publishes the VS-1 (§7.8) periodic-
// signal-source accounting as typed notes, emitted ONLY on periodic rows.
// lateness_ms/effective_impact_ms print explicitly (0.000 included): a
// periodic row's discounted attribution being ~0 is exactly the load-bearing
// fact (the sleep was pure cadence), so the zero must survive to the display
// surfaces instead of being dropped by the positive-value note filter.
// includeEffective=false is for the root_cause_rank records whose
// positive-value priority notes already carried effective_impact_ms — the
// zero-effective note is still appended there so the discount never vanishes.
// traceQueryCausalImpactEffectiveNoteValue is the PTV5 Q1 effective-attribution
// value for one wakeup_causal_impact row (#68 用户裁定 2026-07-05): the number
// comes from the engine's exported single source
// (tracequery.WakeupCausalImpactEffectiveImpactMs — the rank lane's own
// branch chain, 复核 Med 真镜像 2026-07-06, no second implementation to
// drift); a periodic row defers to the VS-1 discounted note lane (returns ""
// so no duplicate key is emitted).
func traceQueryCausalImpactEffectiveNoteValue(impact tracequery.WakeupCausalImpact) string {
	if impact.PeriodicSource {
		return ""
	}
	value := tracequery.WakeupCausalImpactEffectiveImpactMs(impact)
	// Authoritative zero is load-bearing for every closed-matrix context lane
	// (plain running without CAP deficit, ordinary sleep, unknown), not just
	// running. Always print the scalar so projection cannot fall back to raw.
	return fmt.Sprintf("%.3f", value)
}

func traceQueryTypedPeriodicSourceRichNotes(periodic bool, periodMs, latenessMs, effectiveMs float64, includeEffective bool, timerCaller string) []string {
	if !periodic {
		return nil
	}
	notes := []string{
		types.TraceNoteKeyPeriodicSource + "=true",
		fmt.Sprintf("%s=%.3f", types.TraceNoteKeyDetectedPeriodMS, periodMs),
		fmt.Sprintf("%s=%.3f", types.TraceNoteKeyLatenessMS, latenessMs),
	}
	if includeEffective || effectiveMs <= 0 {
		notes = append(notes, fmt.Sprintf("%s=%.3f", types.TraceNoteKeyEffectiveImpactMS, effectiveMs))
	}
	// GAP-B2 复核修 (2026-07-25): the D∧timer credential rides the same typed
	// note family so the projection wording can fork (期内定时等待, never a
	// fabricated 期内睡眠 caption for a zero-sleep D row).
	if timerCaller != "" {
		notes = append(notes, types.TraceNoteKeyTimerWaitCaller+"="+timerCaller)
	}
	return notes
}

// traceQueryTypedSupplyFoldRichNotes publishes the VS-2 (§7.10) supply-fold
// accounting as typed notes, emitted ONLY when the fold ran (basis non-nil —
// the producer computes it exclusively for on-chain running-dominant nodes).
// deficit/ideal print explicitly with zeros included: "deficit 0.000 on a
// fully-known basis" IS the affirmative ran-at-full-frequency fact the §7.10
// fourth decision branch consumes, so the zero must survive to the display
// surfaces. fold_basis carries the known/unknown wall split (token
// supply_fold_deficit in the causal-token registry, ComputeDelivery lane).
func traceQueryTypedSupplyFoldRichNotes(basis *tracequery.SupplyFoldBasis, deficitMs, idealMs float64) []string {
	if basis == nil {
		return nil
	}
	notes := []string{
		fmt.Sprintf("%s=%.3f", types.TraceNoteKeySupplyFoldDeficitMS, deficitMs),
		fmt.Sprintf("%s=%.3f", types.TraceNoteKeySupplyFoldIdealMS, idealMs),
		fmt.Sprintf("%s=known=%.3fms,unknown=%.3fms", types.TraceNoteKeyFoldBasis, basis.KnownMs, basis.UnknownMs),
	}
	// CAP (§26 C3): the fold's typed capability caliber — default_table /
	// evidence_table / freq_only. Empty only on pre-CAP aggregates re-serialized
	// from stored fixtures; the engine always stamps it when the fold runs.
	if basis.CapabilitySource != "" {
		notes = append(notes, fmt.Sprintf("%s=%s", types.TraceNoteKeyFoldCapability, basis.CapabilitySource))
	}
	// CLUSTER-FIX-2 件1 (S1): the typed freq_only cause token — emitted only
	// beside a freq_only caliber (the engine sets it iff freq_only), so every
	// judged/legacy note stream stays byte-identical.
	if basis.CapabilityFreqOnlyReason != "" {
		notes = append(notes, fmt.Sprintf("%s=%s", types.TraceNoteKeyFoldCapabilityFreqOnlyReason, basis.CapabilityFreqOnlyReason))
	}
	// CAP 复核 F1: the demoted basis class — emitted ONLY when the reference
	// moved off the nominated big class, so every undemoted record's notes
	// stay byte-identical and absence precisely means the big-class basis.
	if basis.ReferenceClass != "" && basis.ReferenceClass != "big" {
		notes = append(notes, fmt.Sprintf("%s=%s", types.TraceNoteKeyFoldReferenceClass, basis.ReferenceClass))
	}
	// CAP-2 (§28.4/§28.5): the cluster-STRUCTURE source — emitted only on the
	// two evidence forms (freq_comovement / keyed_rail); absence keeps every
	// explicit-topology/legacy note stream byte-identical.
	if basis.ClusterTopologySource != "" {
		notes = append(notes, fmt.Sprintf("%s=%s", types.TraceNoteKeyFoldClusterTopology, basis.ClusterTopologySource))
	}
	// CAP-2 audit note (§28.5-T6 残洞兜底): the adopted rail family and the
	// rail-governed slice roster keep the anchor-presumption fold traceable.
	if basis.RailFamily != "" || len(basis.RailGoverned) > 0 {
		parts := make([]string, 0, len(basis.RailGoverned)+1)
		if basis.RailFamily != "" {
			parts = append(parts, "族="+basis.RailFamily)
		}
		for _, entry := range basis.RailGoverned {
			parts = append(parts, fmt.Sprintf("cpu%d 频点=簇轨 %s", entry.CPU, entry.Rail))
		}
		notes = append(notes, fmt.Sprintf("%s=%s", types.TraceNoteKeyFoldRailBasis, strings.Join(parts, ";")))
	}
	// B37-CAPAUTH: publish the neutral governance ceiling, its exact typed
	// source, and the witness for that selected value. A policy ceiling never
	// travels under a thermal key. Legacy ThermalCap fields remain a decode-
	// only compatibility lane and are intentionally not emitted by new runs.
	if basis.GovernanceCapKHz > 0 {
		notes = append(notes, fmt.Sprintf("%s=%d", types.TraceNoteKeyGovernanceCapKHz, basis.GovernanceCapKHz))
		if basis.GovernanceCapClusterClass != "" {
			notes = append(notes, fmt.Sprintf("%s=%s", types.TraceNoteKeyGovernanceCapClusterClass, basis.GovernanceCapClusterClass))
		}
		notes = append(notes, fmt.Sprintf("%s=%s", types.TraceNoteKeyGovernanceCapMechanism, basis.GovernanceCapMechanism))
		notes = append(notes, fmt.Sprintf("%s=%t", types.TraceNoteKeyGovernanceCapWitnessed, basis.GovernanceCapWitnessed))
	} else if basis.ThermalCapKHz > 0 {
		// Persisted pre-B37 fixture/record compatibility.
		notes = append(notes, fmt.Sprintf("%s=%d", types.TraceNoteKeyThermalCapKHz, basis.ThermalCapKHz))
		notes = append(notes, fmt.Sprintf("%s=%t", types.TraceNoteKeyThermalCapWitnessed, basis.ThermalCapWitnessed))
	}
	// VS-2b (§7.10): fmax ladder provenance — limits (policy authority) vs
	// observed governance fallback. Zero on aggregates (mixed member windows
	// have no single fmax) and on all-unknown folds.
	if basis.FmaxKHz > 0 && basis.FmaxSource != "" {
		notes = append(notes, fmt.Sprintf("%s=%.3fGHz,source=%s", types.TraceNoteKeyFoldFmax, float64(basis.FmaxKHz)/1e6, basis.FmaxSource))
	}
	// CFR (#75 簇共频, 客户硬件域裁定): slices folded with a same-cluster
	// sampled core's frequency disclose the donor — short typed provenance so
	// the KNOWN-basis claim stays auditable (SupplyFoldBasis.ClusterFreqReuse,
	// cluster_freq_share.go authority). CFR-2 (#80) 披露区分: the suffix
	// names the membership source; the explicit wording stays byte-identical
	// to the CFR #75 original (pinned).
	if len(basis.ClusterFreqReuse) > 0 {
		parts := make([]string, 0, len(basis.ClusterFreqReuse))
		for _, pair := range basis.ClusterFreqReuse {
			parts = append(parts, fmt.Sprintf("cpu%d 频点=同簇 cpu%d", pair.CPU, pair.DonorCPU))
		}
		suffix := "(簇共频复用,显式拓扑)"
		if basis.ClusterFreqReuseSource == tracequery.ClusterFreqSourceDerived {
			suffix = "(簇共频复用,频点变化点推导)"
		}
		notes = append(notes, fmt.Sprintf("%s=%s%s", types.TraceNoteKeyFoldClusterFreqReuse, strings.Join(parts, ";"), suffix))
	}
	// VS-2b companion finding (typed engine comparison, soft display
	// wording): the governing policy ceiling sat below frequencies the same
	// cluster demonstrably reached elsewhere in the trace.
	if basis.LimitThrottled && basis.PolicyCeilingKHz > 0 && basis.TraceObservedMaxKHz > basis.PolicyCeilingKHz {
		notes = append(notes, fmt.Sprintf("%s=大核策略频率上限 %.2f GHz 低于全程实测峰值 %.2f GHz(仅证明策略上限存在,不单独证明热机制或实际绑定影响)",
			types.TraceNoteKeyFoldFmaxFinding,
			float64(basis.PolicyCeilingKHz)/1e6, float64(basis.TraceObservedMaxKHz)/1e6))
	}
	// VS-2c(a): cluster-lane corroboration caveat, rendered ONLY on the
	// precise divergence flag (一致时不加注). Lane names AND units are
	// vendor free vocabulary — the flag means the raw sample matched the
	// fmax under NO unit hypothesis (2026-07-04 review), so the caveat
	// reports the RAW value without a unit and says the unit is unresolved
	// instead of asserting a false direction. Corroboration only, never the
	// fold basis.
	if basis.ClusterLaneDivergent && basis.ClusterLaneMaxKHz > 0 {
		notes = append(notes, fmt.Sprintf("%s=簇泳道 %s 最高原始值 %d(单位不明)在原值/千分/百万分单位假设下均与折算 fmax %.2f GHz 相差 >10%%,泳道名与单位均为厂商自由词汇仅旁证",
			types.TraceNoteKeyFoldClusterLaneCaveat,
			basis.ClusterLaneName, basis.ClusterLaneMaxKHz, float64(basis.FmaxKHz)/1e6))
	}
	return notes
}

// traceQueryCausalImpactRecommendedViews / traceQueryCausalImpactNeedsChain /
// traceQueryCausalImpactRecursive are the causal-impact twins of the
// tracequery state_drilldown drilldown-plan trio (stateDrilldownRecommendedViews /
// stateDrilldownNeedsWakeupChain / stateDrilldownNeedsRecursiveChainForSource)
// — born byte-identical in 9d4e6958, then left behind when RN-11 (§7.9,
// 7c5c236d) repointed the runnable branch at the CPU-competition surfaces.
// TSH review F2 re-synced them and put both switches (and the recursive
// comparison) under the dominant-state consumer pin
// (trace_query_dominant_state_pin_test.go) so the next member change cannot
// silently skip this copy again.
func traceQueryCausalImpactRecommendedViews(impact tracequery.WakeupCausalImpact) []string {
	switch impact.DominantState {
	case string(tracequery.StateSSleep):
		return []string{"wakeup_chain", "root_cause_rank"}
	case string(tracequery.StateRunnable):
		// RN-11 (§7.9): runnable drilldown surfaces are CPU competition ones —
		// scheduler latency, ranked competitors, and window_stats
		// (cpu_occupancy top occupiers + compute_supply_balance).
		return []string{"scheduler_latency_stats", "root_cause_rank", "window_stats"}
	case string(tracequery.StateRunning):
		return []string{"trace_perf_bundle", "perf_stats", "root_cause_rank"}
	case string(tracequery.StateDSleep), string(tracequery.StateIOWait):
		return []string{"critical_blocking_calls", "window_stats", "root_cause_rank"}
	default:
		return []string{"thread_timeline", "window_stats"}
	}
}

func traceQueryCausalImpactNeedsChain(state string) bool {
	switch state {
	// RN-11 (§7.9): StateRunnable is deliberately absent — a runnable-dominant
	// node is CPU competition, not a wakeup dependency, so chain_required must
	// not push the model into a wakeup_chain drilldown of it. This is the
	// causal-impact twin of stateDrilldownNeedsWakeupChain (tracequery); the
	// engine copy shipped with RN-11 while this one was missed (TSH review F2).
	// StateRunning never required a chain (occupancy: perf/compute-supply
	// surfaces own it). Both absences are ledgered in the pin test.
	case string(tracequery.StateSSleep), string(tracequery.StateDSleep), string(tracequery.StateIOWait):
		return true
	default:
		return false
	}
}

// traceQueryCausalImpactRecursive mirrors stateDrilldownNeedsRecursiveChainForSource:
// RN-11 drops the wakeup-chain REQUIREMENT for runnable-dominant nodes but
// keeps them recursive root-cause candidates (occupancy / scheduler-latency
// drilldown), so the recursive note must not collapse into needs-chain.
func traceQueryCausalImpactRecursive(state string) bool {
	if state == string(tracequery.StateRunnable) {
		return true
	}
	return traceQueryCausalImpactNeedsChain(state)
}

func traceQueryTypedCausalAggregateRichNotes(aggregate tracequery.WakeupCausalAggregate) []string {
	aggregate = traceQueryPriorityCausalAggregateForPublication(aggregate)
	// F2 (§20.2 absorption): the single typed rank-face determination —
	// see the gating comment at the candidate note below.
	inversionTyped := tracequery.WakeupCausalAggregateInversionTyped(aggregate) &&
		traceQueryPriorityEvidenceHard(aggregate.PriorityRelationCaliber)
	effectiveAggregate := aggregate
	effectiveAggregate.PriorityInversion = inversionTyped
	effectiveMs := tracequery.WakeupCausalAggregateEffectiveImpactMs(effectiveAggregate)
	relation := traceQueryPriorityRelationForPublication(aggregate.PriorityRelation, aggregate.PriorityRelationCaliber)
	provenLower, unknownOrNonLower := traceQueryPriorityCoverageNoteValues(aggregate.PriorityRelationCaliber, aggregate.PriorityRelationProvenLowerMs, aggregate.PriorityRelationUnknownOrNonLowerMs)
	tier := ""
	if effectiveMs <= 0 {
		tier = tracequery.RootCauseTierContextOnly
	}
	effectiveNote := ""
	if !aggregate.PeriodicSource {
		effectiveNote = fmt.Sprintf("%.3f", effectiveMs)
	}
	notes := traceQueryTypedOccurrenceWindowRichNotes(aggregate.OccurrenceWindows)
	notes = append(notes, traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyDepth, traceQueryTypedCount(aggregate.ChainDepth)},
		// P0-E CHAIN-PATH: single-branch aggregates carry their branch; a
		// cross-branch aggregate has no single identity (engine keeps 0).
		{types.TraceNoteKeyChainBranch, traceQueryTypedCount(aggregate.ChainBranch)},
		{types.TraceNoteKeyPath, aggregate.Path},
		{types.TraceNoteKeyTier, tier},
		{"occurrences", traceQueryTypedCount(aggregate.OccurrenceCount)},
		{"aggregation_caliber", aggregate.AggregationCaliber},
		{types.TraceNoteKeyDominantState, aggregate.DominantState},
		{types.TraceNoteKeyMeasuredStateAccountKey, aggregate.MeasuredStateAccountKey},
		{types.TraceNoteKeyImpact, traceQueryObservationMSValue(aggregate.DominantImpactMs)},
		{types.TraceNoteKeyEffectiveImpactMS, effectiveNote},
		{types.TraceNoteKeyProjectedImpact, traceQueryObservationMSValue(aggregate.ProjectedImpactMs)},
		{types.TraceNoteKeyTotal, traceQueryObservationMSValue(aggregate.TotalMs)},
		{"projected_total", traceQueryObservationMSValue(aggregate.ProjectedTotalMs)},
		{types.TraceNoteKeyActualImpact, traceQueryObservationMSValue(aggregate.ActualImpactMs)},
		{types.TraceNoteKeyActualTotal, traceQueryObservationMSValue(aggregate.ActualTotalMs)},
		// DIAG A2 (§28.11-3(b) D-10): same two-caliber disclosure as the
		// per-occurrence impact lane (zero-dropped otherwise).
		{types.TraceNoteKeyActualCaliberNote, traceQueryActualCaliberNote(aggregate.ActualImpactMs, aggregate.ActualTotalMs)},
		{types.TraceNoteKeyActualWindow, traceQueryWindowValue(aggregate.ActualFirstTs, aggregate.ActualLastTs)},
		{"target_impact", traceQueryObservationMSValue(aggregate.TargetBlockedMs)},
		{types.TraceNoteKeyFragments, traceQueryTypedCount(aggregate.FragmentCount)},
		{types.TraceNoteKeySwitches, traceQueryTypedCount(aggregate.StateSwitches)},
		{types.TraceNoteKeyMaxSegment, traceQueryObservationMSValue(aggregate.MaxSegmentMs)},
		{types.TraceNoteKeyRunning, traceQueryObservationMSValue(aggregate.RunningMs)},
		{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(aggregate.RunnableMs)},
		{types.TraceNoteKeySleep, traceQueryObservationMSValue(aggregate.SleepMs)},
		{types.TraceNoteKeyDState, traceQueryObservationMSValue(aggregate.DStateMs)},
		{types.TraceNoteKeyIOWait, traceQueryObservationMSValue(aggregate.IOWaitMs)},
		{types.TraceNoteKeyActualRunning, traceQueryObservationMSValue(aggregate.ActualRunningMs)},
		{types.TraceNoteKeyActualRunnable, traceQueryObservationMSValue(aggregate.ActualRunnableMs)},
		{types.TraceNoteKeyActualSleep, traceQueryObservationMSValue(aggregate.ActualSleepMs)},
		{types.TraceNoteKeyActualDState, traceQueryObservationMSValue(aggregate.ActualDStateMs)},
		{types.TraceNoteKeyActualIOWait, traceQueryObservationMSValue(aggregate.ActualIOWaitMs)},
		{types.TraceNoteKeyPriorityRelation, relation},
		{types.TraceNoteKeyPriorityRelationCaliber, aggregate.PriorityRelationCaliber},
		{types.TraceNoteKeyPriorityRelationProvenLowerMS, provenLower},
		{types.TraceNoteKeyPriorityRelationUnknownOrNonLowerMS, unknownOrNonLower},
		{types.TraceNoteKeyPriorityRelationArtifactSources, traceQueryPriorityArtifactSourcesValue(aggregate.PriorityRelationArtifactSources)},
		// F2 (§20.2 absorption, 2026-07-07): the candidate note AND the gated
		// notes below gate on the SAME typed determination the rank face uses
		// (WakeupCausalAggregateInversionTyped — F1's priority-sensitive
		// typing), never on the raw invCount>0 flag: a sleep/D/IO-dominant
		// aggregate with one inversion member must not light the inversion
		// label + gated composition prose while its bar shows the raw
		// dominant value (the contradiction row).
		{types.TraceNoteKeyPriorityInversionCandidate, traceQueryTypedBool(inversionTyped)},
	})...)
	if inversionTyped {
		notes = append(notes, traceQueryTypedKVNotes([][2]string{
			// §20 E-Gap② (2026-07-07): the aggregate face publishes its R5d
			// gated caliber under the SAME registered keys as the
			// per-occurrence face — components + total (total == components
			// sum by construction, F4; cross-occurrence value = sum over
			// disjoint occurrence windows, honest MAX fallback on overlap;
			// applyAggregateGatedInversion holds the argument).
			{types.TraceNoteKeyGatedRunnable, traceQueryObservationMSValue(aggregate.GatedRunnableMs)},
			{types.TraceNoteKeyGatedRunningDeficit, traceQueryObservationMSValue(aggregate.GatedRunningDeficitMs)},
			// CAP (§26 C3): the discounted component's capability caliber.
			// CAP-2: the cluster-topology source rides beside it.
			{types.TraceNoteKeyGatedCapability, aggregate.GatedCapabilitySource},
			{types.TraceNoteKeyGatedClusterTopology, aggregate.GatedClusterTopology},
			// DISPHYG-3 件7: the gated freq_only cause token rides beside it.
			{types.TraceNoteKeyGatedFreqOnlyReason, aggregate.GatedCapabilityFreqOnlyReason},
			{"priority_inversion_gated", traceQueryObservationMSValue(aggregate.PriorityInversionGatedMs)},
			// F3 (§20.2 absorption): the aggregation caliber is disclosed as
			// a typed note so P0-A can parse WHICH ruler produced the gated
			// total (sum_disjoint_occurrences / max_overlap_fallback).
			{"gated_aggregation_caliber", aggregate.GatedAggregationCaliber},
		})...)
	}
	// VS-1 (§7.8): periodic-source cadence + discounted attribution, typed.
	notes = append(notes, traceQueryTypedPeriodicSourceRichNotes(aggregate.PeriodicSource, aggregate.DetectedPeriodMs, aggregate.LatenessMs, aggregate.EffectivePeriodicImpactMs, true, aggregate.PeriodicTimerCaller)...)
	// VS-2 (§7.10): folded-member supply-fold sums.
	notes = append(notes, traceQueryTypedSupplyFoldRichNotes(aggregate.SupplyFoldBasis, aggregate.SupplyFoldDeficitMs, aggregate.SupplyFoldIdealMs)...)
	return notes
}

func traceQueryTypedOccurrenceWindowRichNotes(items []tracequery.WakeupCausalOccurrence) []string {
	if value := traceQueryOccurrenceWindowsCompact(items, 4); value != "" {
		return []string{types.TraceNoteKeyOccurrenceWindows + "=" + value}
	}
	return nil
}

// traceQueryLockThreadIdentity is one side of the typed lock-span pair
// identity: PID when present, exact comm otherwise, "" for a fully-unresolved
// ref. Both publication lanes read the SAME folded candidate
// (collectBlockingSpanRows), so the two sides always carry identical values —
// only their subject/peer ORIENTATION differs.
func traceQueryLockThreadIdentity(t tracequery.ThreadRef) string {
	if t.PID > 0 {
		return "pid:" + strconv.Itoa(t.PID)
	}
	if comm := strings.TrimSpace(t.Comm); comm != "" {
		return "comm:" + comm
	}
	return ""
}

// traceQueryLockContentionSpanKey (BLK §15.C ①) is the typed physical-span
// identity of one structured lock-contention observation: BlockingKind +
// exact evidence line range + the UNORDERED thread pair — orientation-free on
// purpose, so the holder-subject rank view and the waiter-subject
// critical_blocking view of one span collide on the same key. Empty when the
// kind is missing or the line range is invalid — such rows never fold.
func traceQueryLockContentionSpanKey(kind string, lineStart, lineEnd int, a, b tracequery.ThreadRef) string {
	kind = strings.TrimSpace(kind)
	if kind == "" || lineStart <= 0 || lineEnd < lineStart {
		return ""
	}
	ids := []string{traceQueryLockThreadIdentity(a), traceQueryLockThreadIdentity(b)}
	sort.Strings(ids)
	return strings.Join([]string{kind, strconv.Itoa(lineStart), strconv.Itoa(lineEnd), ids[0], ids[1]}, "\x00")
}

// traceQueryLockContentionTwinIndex (BLK §15.C ①) indexes the structured
// lock-contention critical_blocking rows by physical-span key so the rank
// loop can port a suppressed twin's display-exclusive notes. First row wins
// on a key collision (never observed — the engine folds one row per span).
func traceQueryLockContentionTwinIndex(blocking *tracequery.CriticalBlockingResult) map[string]tracequery.CriticalBlockingCandidate {
	if blocking == nil {
		return nil
	}
	var out map[string]tracequery.CriticalBlockingCandidate
	for _, item := range blocking.Items {
		if item.BlockingKind == "" {
			continue
		}
		key := traceQueryLockContentionSpanKey(item.BlockingKind, item.LineStart, item.LineEnd, item.Thread, item.Peer)
		if key == "" {
			continue
		}
		if out == nil {
			out = map[string]tracequery.CriticalBlockingCandidate{}
		}
		if _, exists := out[key]; !exists {
			out[key] = item
		}
	}
	return out
}

// traceQueryTypedLockTwinPortNotes (BLK §15.C ① + BLK-2 P1/P2) ports the
// display-exclusive note families of the suppressed critical_blocking twin
// onto the surviving rank record, RE-KEYED to the rank record's orientation
// (BLK-2 P1 指代翻转修复): on the twin those families describe the twin's
// PEER — the lock HOLDER — which on the holder-subject rank record is the
// record's OWN SUBJECT, while the rank record's peer= names the blocked
// WAITER. Porting them under the twin's original peer_* keys paired
// peer=<waiter> with peer_state_dominant=<holder state> on ONE record — the
// "等待方 running 主导" false fact the evaluator's peer↔peer_state_* pairing
// teaching then endorses. So: the state breakdown ports as subject_state_*
// and the A1 continuation as subject_chain_*; direction-neutral families
// (waiters / wait_object) keep their keys; peer_source is NOT ported at all
// (it is the twin's HOLDER-resolution origin — the same value the rank row
// already publishes as holder_source; under the original key it would
// mislabel the WAITER's resolution origin, re-keyed it would be a redundant
// duplicate). Keys the rank record already publishes (type / peer /
// blocking_kind / holder_site / holder_source / owner_tid_raw / drill_status
// / chain_relevance / …) are deliberately NOT ported — first-wins consumers
// must keep reading the rank row's own values. The typed lock_twin_folded
// marker (BLK-2 P2) is the precise fold witness: the coverage soft-missing
// scan counts marked rank records as critical_blocking coverage, so the fold
// can never fake a missing-blocking-dimension gap.
func traceQueryTypedLockTwinPortNotes(item tracequery.CriticalBlockingCandidate) []string {
	notes := traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyLockTwinFolded, "true"},
		{types.TraceNoteKeyWaiters, traceQueryTypedCount(item.Waiters)},
		{types.TraceNoteKeyWaitObject, item.WaitObject},
		// XERR1-FIX 件3: the budget-sanity trio ports with the fold — it
		// describes the WAITER's states over the span window (the rank
		// record's peer); the display arm words the holder-subject variant
		// off BlockingSubjectIsHolder. Zero-dropped when the marker never
		// minted.
		{types.TraceNoteKeyBlockingWaitBudgetExceeded, traceQueryTypedBool(item.WaitBudgetExceeded)},
		{types.TraceNoteKeyBlockingWaitBudgetNonRunningMS, traceQueryObservationMSValue(item.WaitBudgetNonRunningMs)},
		{types.TraceNoteKeyBlockingWaitBudgetRunningMS, traceQueryObservationMSValue(item.WaitBudgetRunningMs)},
		// XERR1-EXT 件2 (§29.104.17 裁定⑤, 2026-07-16): the value-basis lane
		// ports with the fold — payload-typed rows now CONVERGE their value
		// (the rank record's published impact already followed DurationMs),
		// so the detail 值口径 line and the ⚠ envelope figure need the twin's
		// typed carriage on the surviving record. Same registered keys as the
		// critical_blocking face; zero-dropped on legacy/unconverged twins.
		{types.TraceNoteKeyBlockingValueBasis, item.BlockingValueBasis},
		{types.TraceNoteKeyBlockingWaitSegmentMS, traceQueryObservationMSValue(item.WaitSegmentMs)},
		{types.TraceNoteKeyBlockingWaitSleepMS, traceQueryObservationMSValue(item.WaitSleepMs)},
		{types.TraceNoteKeyBlockingSpanEnvelopeMS, traceQueryObservationMSValue(item.SpanEnvelopeMs)},
		{types.TraceNoteKeyBlockingWaitCoveragePartial, traceQueryTypedBool(item.WaitCoveragePartial)},
		{types.TraceNoteKeyBlockingWaitAccountCoveredMS, traceQueryObservationMSValue(item.WaitAccountCoveredMs)},
	})
	notes = append(notes, traceQueryTypedLockTwinSubjectStateNotes(item.PeerState)...)
	if item.PeerChain != nil {
		notes = append(notes, traceQueryTypedLockTwinSubjectChainNotes(item.PeerChain)...)
	}
	return notes
}

// traceQueryTypedLockTwinSubjectStateNotes (BLK-2 P1) renders the folded
// twin's peer-state breakdown under subject_state_* keys: the measured
// thread — the twin's peer, i.e. the lock holder — IS the holder-subject
// rank record's own subject. Key-for-key value mirror of
// traceQueryTypedCriticalBlockingPeerStateNotes; only the referent spelling
// differs. Display tier (NKR).
func traceQueryTypedLockTwinSubjectStateNotes(state *tracequery.ThreadStateBreakdown) []string {
	if state == nil {
		return nil
	}
	return traceQueryTypedKVNotes([][2]string{
		{"subject_state_dominant", state.DominantState},
		{"subject_state_total", traceQueryObservationMSValue(state.TotalMs)},
		{"subject_state_running", traceQueryObservationMSValue(state.RunningMs)},
		{"subject_state_runnable", traceQueryObservationMSValue(state.RunnableMs)},
		{"subject_state_sleep", traceQueryObservationMSValue(state.SleepMs)},
		{"subject_state_d_state", traceQueryObservationMSValue(state.DStateMs)},
		{"subject_state_io_wait", traceQueryObservationMSValue(state.IOWaitMs)},
		{"subject_state_fragments", traceQueryTypedCount(state.FragmentCount)},
	})
}

// traceQueryTypedLockTwinSubjectChainNotes (BLK-2 P1) renders the folded
// twin's A1 bounded continuation under subject_chain_* keys: the
// continuation hangs off the twin's peer (the holder) — the rank record's
// OWN subject — so it is the SUBJECT's dominant state plus the subject's
// single direct 1-hop blocker, never the waiter's. Value mirror of
// traceQueryTypedCriticalBlockingPeerChainNotes. Display tier (NKR).
func traceQueryTypedLockTwinSubjectChainNotes(chain *tracequery.PeerChainStep) []string {
	if chain == nil || chain.State == nil {
		return nil
	}
	kv := [][2]string{
		{"subject_chain_state", chain.State.DominantState},
	}
	if chain.DirectBlocker.PID > 0 || strings.TrimSpace(chain.DirectBlocker.Comm) != "" {
		kv = append(kv,
			[2]string{"subject_chain_blocker", traceThreadLabel(chain.DirectBlocker)},
			[2]string{"subject_chain_blocker_state", chain.DirectBlockerState},
			[2]string{"subject_chain_blocker_source", chain.DirectBlockerSource},
		)
	}
	if chain.Presumptive {
		kv = append(kv, [2]string{"subject_chain_presumptive", "true"})
	}
	return traceQueryTypedKVNotes(kv)
}

func traceQueryTypedCriticalBlockingRichNotes(item tracequery.CriticalBlockingCandidate) []string {
	// G10-EN 根修 (QH2-A, 2026-07-14): the witness component quintet rides
	// beside the legacy zh string (per-lane wording source).
	hscHolder, hscOwnerTid, hscQueuedMs, hscSpanMs, hscLines := traceQueryHolderSelfContradictionNoteValues(item.HolderSelfContradictionParts)
	notes := traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyType, item.Type},
		{types.TraceNoteKeyPeer, traceThreadLabel(item.Peer)},
		{types.TraceNoteKeyIOValueCaliber, types.NormalizeTraceIOValueCaliber(item.IOValueCaliber)},
		// §7.30.3 D1: typed contention semantics parsed from the structured
		// blocking print payload; renderers key on these, never on prose.
		{types.TraceNoteKeyBlockingKind, item.BlockingKind},
		{types.TraceNoteKeyHolderSite, item.HolderSite},
		// BLOCKFROM (§27.4 G13): waiter-side blocking call site, verbatim.
		{types.TraceNoteKeyBlockingFromSite, item.BlockingFromSite},
		{types.TraceNoteKeyWaiters, traceQueryTypedCount(item.Waiters)},
		// P0-E2a (§10 A2 / §11 N8 / §12 Q4-C): the typed counterpart-resolution
		// origin, the phantom payload owner tid preserved when the wakeup-edge
		// fallback fired, and a payload-less blocking span's wait object.
		// LOCKNS-FIX 修补 件A: the typed presence verdict rides beside them.
		{types.TraceNoteKeyHolderSource, item.HolderSource},
		{types.TraceNoteKeyPeerSource, item.PeerSource},
		{types.TraceNoteKeyOwnerTidRaw, traceQueryTypedCount(item.OwnerTidRaw)},
		{types.TraceNoteKeyOwnerTidPresence, item.OwnerTidPresence},
		{types.TraceNoteKeyWaitObject, item.WaitObject},
		// XERR1-FIX 件1/件3 (§29.104.3/.4) + XERR1-EXT 裁定⑤ (§29.104.17):
		// blocking_span value basis + converged wait segments + preserved
		// envelope + the budget sanity trio — BOTH payload lanes since
		// XERR1-EXT (all zero-dropped on legacy rows — absence keeps the
		// legacy word face byte-identically).
		{types.TraceNoteKeyBlockingValueBasis, item.BlockingValueBasis},
		{types.TraceNoteKeyBlockingWaitSegmentMS, traceQueryObservationMSValue(item.WaitSegmentMs)},
		{types.TraceNoteKeyBlockingWaitSleepMS, traceQueryObservationMSValue(item.WaitSleepMs)},
		{types.TraceNoteKeyBlockingSpanEnvelopeMS, traceQueryObservationMSValue(item.SpanEnvelopeMs)},
		{types.TraceNoteKeyBlockingWaitBudgetExceeded, traceQueryTypedBool(item.WaitBudgetExceeded)},
		{types.TraceNoteKeyBlockingWaitBudgetNonRunningMS, traceQueryObservationMSValue(item.WaitBudgetNonRunningMs)},
		{types.TraceNoteKeyBlockingWaitBudgetRunningMS, traceQueryObservationMSValue(item.WaitBudgetRunningMs)},
		// 件F (冷读 P3-3, 2026-07-16): partial-coverage lower-bound pair —
		// the waiter's account did not tile span∩window, so the converged
		// value is a proven lower bound (detail 覆盖核查 line; zero-dropped
		// on full-coverage rows).
		{types.TraceNoteKeyBlockingWaitCoveragePartial, traceQueryTypedBool(item.WaitCoveragePartial)},
		{types.TraceNoteKeyBlockingWaitAccountCoveredMS, traceQueryObservationMSValue(item.WaitAccountCoveredMs)},
		// HMC377 D2: the engine's typed wake-relay verdict (zero-dropped on
		// rows without the proof — absence keeps the neutral relation words).
		{types.TraceNoteKeyBlockingWakeRelay, traceQueryTypedBool(item.WakeRelay)},
		{types.TraceNoteKeyBlockingWakeRelayUpstream, traceQueryWakeRelayUpstreamLabel(item)},
		// LOCKNS-FIX 件3 (§29.104.12, 2026-07-16): unknown-morphology
		// fail-open marker (payload-less rows only; drives the detail
		// 持有者核查 「owner 未解析(形态未注册)」 disclosure).
		{types.TraceNoteKeyBlockingOwnerKeyUnregistered, traceQueryTypedBool(item.OwnerKeyUnregistered)},
		// LCK-2 (§18.E/§18.E.1): typed ②×③ identity-unification declaration +
		// process-level ns-span identity (display tier; tgid never a peer PID).
		{types.TraceNoteKeyHolderNsUnification, item.HolderNsUnification},
		{types.TraceNoteKeyHolderHostProcess, item.HolderHostProcess},
		// P0-E 锁车道修2 (§24.9-C F2): hand-off / self-contradiction witnesses.
		{types.TraceNoteKeyHolderHandoff, strings.Join(item.HolderHandoff, " --> ")},
		{types.TraceNoteKeyHolderSelfContradiction, item.HolderSelfContradiction},
		{types.TraceNoteKeyHolderSelfContradictionHolder, hscHolder},
		{types.TraceNoteKeyHolderSelfContradictionOwnerTid, hscOwnerTid},
		{types.TraceNoteKeyHolderSelfContradictionQueuedMs, hscQueuedMs},
		{types.TraceNoteKeyHolderSelfContradictionSpanMs, hscSpanMs},
		{types.TraceNoteKeyHolderSelfContradictionLines, hscLines},
		// DCS E4 复核 F-1 (ledger §23.2): a window-clipped blocking span
		// publishes its physical B/E extent on the registered dual-basis
		// actual_* keys (zero-dropped when the span lay fully inside the
		// window) — same disclosure lane as the semantic span observations.
		{types.TraceNoteKeyActualImpactMS, traceQueryObservationMSValue(item.ActualDurationMs)},
		{types.TraceNoteKeyActualWindow, traceQueryWindowValue(item.ActualStartTs, item.ActualEndTs)},
		// RCX① (§12.3 ruling 1): typed drill-debt verdict for the row's
		// counterpart lane (NKR display tier; projection/answer-face
		// consumption is the P0-A batch).
		{"drill_status", item.DrillStatus},
		// G1 跨车道对账 (§27.2-G1, 2026-07-09): the engine's absorption
		// verdict + the canonical family identity (verbatim engine string —
		// the projection compile joins it against the family row's
		// rank_family_key and relocates this node out of the render buckets;
		// the observation itself keeps publishing, 观测照发不删).
		{types.TraceNoteKeyAbsorbedByRankFamily, traceQueryTypedBool(item.AbsorbedByRankFamily)},
		{types.TraceNoteKeyAbsorbedInto, item.AbsorbedIntoFamily},
		// 修复轮二 件B (2026-07-13): the per-group refined-D proof + unanimous
		// wait object on the chain-lane D/IO rows — the display's refined
		// word donor for rank-family-less dispatch shapes (existing
		// registered keys; absent when unproven, absence never proves).
		{types.TraceNoteKeyDStateRefinedNonIO, traceQueryTypedBool(item.DStateAllNonIOProvenGroup())},
		{types.TraceNoteKeyBlockedReasonCaller, sanitizeForBanner(item.UnanimousCauseSymbol())},
		{"flags", item.Flags},
		{"oneway", traceQueryTypedBoolPtr(item.Oneway)},
		{"sync_like", traceQueryTypedBoolPtr(item.SyncLike)},
		{"blocking_candidate", traceQueryTypedBoolPtr(item.BlockingCandidate)},
		{types.TraceNoteKeyChainRelevance, item.ChainRelevance},
		// RNB-1 B-4 (§29.88 R4, 2026-07-14): the zero-credential lane
		// demotion marker — the row's value is untouched, only the channel
		// moved; the display adds the 「无链上凭证(整席降道)」 disclosure.
		{types.TraceNoteKeyChainCredentialLaneDemoted, traceQueryTypedBool(item.ChainCredentialLaneDemoted)},
		// HULL-CRED (§29.104 终判③, 2026-07-17): the keep-⛓ per-segment
		// credential trio — the validated segment inventory (proof carriage,
		// member_line_ranges join pattern), the all-disjoint demote marker
		// (its 逐段核验 word is gated on the inventory beside it) and the
		// envelope-tier honest-word marker. Zero-dropped when unset: legacy
		// and non-adjudicated rows stay byte-identical.
		{types.TraceNoteKeyChainCredentialSegments, strings.Join(item.ChainCredentialSegments, "|")},
		{types.TraceNoteKeyChainCredentialSegmentDisjoint, traceQueryTypedBool(item.ChainCredentialSegmentDisjoint)},
		{types.TraceNoteKeyChainCredentialEnvelopeLevel, traceQueryTypedBool(item.ChainCredentialEnvelopeLevel)},
		// ONCHAIN-FIX-2 件3 (Q6, 2026-07-18): the truncated lower-bound
		// prefix marker — emitted only beside a published inventory (the
		// ≥1-true-intersection keep is the one arm that mints it).
		{types.TraceNoteKeyChainCredentialSegmentsTruncated, traceQueryTypedBool(item.ChainCredentialSegmentsTruncated && len(item.ChainCredentialSegments) > 0)},
		// SELF-ALL (§29.61.2): the typed on-chain proof basis rides the
		// critical_blocking face too (registered causal_rank-family key;
		// zero-dropped on legacy overlap rows) — a self-basis on-chain verdict
		// must never read as a chain-window overlap claim.
		{types.TraceNoteKeyOnChainBasis, item.OnChainBasis},
		// ONCHAIN-FIX-1 件1 (2026-07-18): the interval-less identity-inheritance
		// admission marker (D/IO VIEW rows were the main fabricated-overlap
		// face) — emitted only while the row still rides the on-chain lane.
		{types.TraceNoteKeyChainIdentityInheritance, traceQueryTypedBool(item.ChainIdentityInheritance && strings.TrimSpace(item.ChainRelevance) == "on_chain")},
		{types.TraceNoteKeyOverlap, traceQueryObservationMSValue(item.OverlapMs)},
		{"edge_count", traceQueryTypedCount(item.EdgeCount)},
		{"nearest_chain_thread", traceThreadLabel(item.NearestChainThread)},
	})
	notes = append(notes, traceQueryTypedCriticalBlockingPeerStateNotes(item.PeerState)...)
	// A1 bounded continuation (§12.3-5 ruling 5): ONE sub-goal hop off the
	// resolved counterpart — the peer's own dominant state + its single direct
	// 1-hop blocker (depth hard-capped at 1). peer_chain_presumptive is true when
	// the counterpart itself was only wakeup-edge-resolved. Display tier (NKR);
	// projection/answer-face consumption is the P0-A batch.
	if item.PeerChain != nil {
		notes = append(notes, traceQueryTypedCriticalBlockingPeerChainNotes(item.PeerChain)...)
	}
	return notes
}

// traceQueryTypedCriticalBlockingPeerStateNotes renders the P0-E2a peer-state
// breakdown (display tier) on critical_blocking records, where the described
// thread IS the record's peer. The BLK §15.C ① twin-port lane deliberately
// does NOT share these keys (BLK-2 P1): on the holder-subject rank record the
// same breakdown describes the record's SUBJECT, so it ports re-keyed via
// traceQueryTypedLockTwinSubjectStateNotes.
func traceQueryTypedCriticalBlockingPeerStateNotes(state *tracequery.ThreadStateBreakdown) []string {
	if state == nil {
		return nil
	}
	return traceQueryTypedKVNotes([][2]string{
		{"peer_state_dominant", state.DominantState},
		{"peer_state_total", traceQueryObservationMSValue(state.TotalMs)},
		{"peer_state_running", traceQueryObservationMSValue(state.RunningMs)},
		{"peer_state_runnable", traceQueryObservationMSValue(state.RunnableMs)},
		{"peer_state_sleep", traceQueryObservationMSValue(state.SleepMs)},
		{"peer_state_d_state", traceQueryObservationMSValue(state.DStateMs)},
		{"peer_state_io_wait", traceQueryObservationMSValue(state.IOWaitMs)},
		{"peer_state_fragments", traceQueryTypedCount(state.FragmentCount)},
	})
}

// traceQueryTypedCriticalBlockingPeerChainNotes renders the A1 bounded
// continuation as display-tier notes: the peer's own dominant state, the single
// direct 1-hop blocker (never expanded further) with its ALWAYS-inferred typed
// origin (F2: peer_chain_blocker_source=wakeup_edge whenever a blocker is
// named), and the presumptive flag when the whole continuation hangs off a
// wakeup-edge-inferred counterpart.
func traceQueryTypedCriticalBlockingPeerChainNotes(chain *tracequery.PeerChainStep) []string {
	if chain == nil || chain.State == nil {
		return nil
	}
	kv := [][2]string{
		{"peer_chain_state", chain.State.DominantState},
	}
	if chain.DirectBlocker.PID > 0 || strings.TrimSpace(chain.DirectBlocker.Comm) != "" {
		kv = append(kv,
			[2]string{"peer_chain_blocker", traceThreadLabel(chain.DirectBlocker)},
			[2]string{"peer_chain_blocker_state", chain.DirectBlockerState},
			[2]string{"peer_chain_blocker_source", chain.DirectBlockerSource},
		)
	}
	if chain.Presumptive {
		kv = append(kv, [2]string{"peer_chain_presumptive", "true"})
	}
	return traceQueryTypedKVNotes(kv)
}

func traceQuerySortedWakeupEdges(chain tracequery.ChainResult) []tracequery.WakeupEdge {
	if len(chain.Edges) == 0 {
		return nil
	}
	edges := append([]tracequery.WakeupEdge(nil), chain.Edges...)
	nodeDepth := map[string]int{}
	for _, node := range chain.Nodes {
		if node.ID == "" {
			continue
		}
		// P0-E CHAIN-PATH (ledger §22.1): branch-stamped nodes carry their
		// TRUE recursion depth (nil-impact transits included) — the pre-P0-E
		// "nil impact defaults to depth 0" artifact only survives on legacy
		// identity-less fixtures (Branch==0), where the old fallback stays.
		depth := node.Depth
		if node.Branch <= 0 && node.Impact != nil {
			depth = node.Impact.ChainDepth
		}
		nodeDepth[node.ID] = depth
	}
	sort.SliceStable(edges, func(i, j int) bool {
		// P0-E CHAIN-PATH: edges group by their REAL branch first (legacy
		// Branch==0 edges all compare equal here — order unchanged), root
		// -deepest first inside one branch.
		if edges[i].Branch != edges[j].Branch {
			return edges[i].Branch < edges[j].Branch
		}
		di := nodeDepth[edges[i].From]
		dj := nodeDepth[edges[j].From]
		if di != dj {
			return di > dj
		}
		if edges[i].WakeupTs != edges[j].WakeupTs {
			return edges[i].WakeupTs < edges[j].WakeupTs
		}
		return edges[i].WakeupLine < edges[j].WakeupLine
	})
	return edges
}

// traceQueryWakeupChainBranch is ONE top-level target-segment expansion's
// serialized TRUE parent chain (P0-E CHAIN-PATH 根修, ledger §22.1): the
// engine expands each interesting target segment into a LINEAR waker chain
// (ChainNode.Branch/Depth are typed identities), and the publication layer
// emits one path record per branch. The retired cross-branch flattened walk
// stitched every branch into one pseudo-linear string — the huadong_78
// witness serialized 29 elements with an oney⇄VSync ×7 ping-pong ladder and
// minted fake L26/L27 trunk depths downstream (§24.11 A).
type traceQueryWakeupChainBranch struct {
	Branch                 int
	Path                   string
	Nodes                  int
	Edges                  int
	PriorityInversionEdges int
	// SideChains counts this branch's CHAIN-BUDGET extra segment expansions
	// (edges with SegmentOrdinal >= 2). When present, Path serializes the
	// branch's guaranteed primary spine only — flattening a TREE branch into
	// one string would re-mint exactly the pseudo-linear huadong_78 pathology
	// this face retired — while Nodes/Edges keep the whole-branch account and
	// each side-chain edge publishes its own true leaf-to-target path note.
	SideChains int
	LineStart  int
	LineEnd    int
}

// traceQueryWakeupChainBranches derives the per-branch path serializations
// from the typed node identities. Nodes inside one branch sort by Depth
// DESCENDING (deepest root waker first … target last), so every published
// path terminates at the chain target BY CONSTRUCTION — the B1-b overshoot
// truncation is structurally unnecessary on this lane. A branch with no edges
// (single node, nothing resolved upstream) publishes no path, mirroring the
// legacy zero-edge "" behavior. Returns nil on legacy identity-less results
// (no node carries a Branch) — callers keep the legacy flattened fallback for
// that degraded shape only.
func traceQueryWakeupChainBranches(chain tracequery.ChainResult) []traceQueryWakeupChainBranch {
	byBranch := map[int][]tracequery.ChainNode{}
	var order []int
	for _, node := range chain.Nodes {
		if node.Branch <= 0 {
			continue
		}
		if _, ok := byBranch[node.Branch]; !ok {
			order = append(order, node.Branch)
		}
		byBranch[node.Branch] = append(byBranch[node.Branch], node)
	}
	if len(order) == 0 {
		return nil
	}
	sort.Ints(order)
	edgesByBranch := map[int][]tracequery.WakeupEdge{}
	for _, edge := range chain.Edges {
		if edge.Branch > 0 {
			edgesByBranch[edge.Branch] = append(edgesByBranch[edge.Branch], edge)
		}
	}
	var out []traceQueryWakeupChainBranch
	for _, branch := range order {
		nodes := byBranch[branch]
		edges := edgesByBranch[branch]
		if len(edges) == 0 {
			continue // single-node branch: no chain to publish
		}
		sideChains := 0
		for _, edge := range edges {
			if edge.SegmentOrdinal >= 2 {
				sideChains++
			}
		}
		pathNodes := nodes
		if sideChains > 0 {
			// CHAIN-BUDGET: a branch with extra segment expansions is a TREE;
			// the path record serializes its guaranteed primary spine (the
			// SegmentOrdinal<2 walk from the depth-0 segment node). The
			// zero-side-chain lane keeps the exact legacy all-node sort so
			// every pre-CHAIN-BUDGET result stays byte-identical.
			pathNodes = traceQueryWakeupChainSpineNodes(nodes, edges)
		}
		sort.SliceStable(pathNodes, func(i, j int) bool {
			return pathNodes[i].Depth > pathNodes[j].Depth
		})
		labels := make([]string, 0, len(pathNodes))
		for _, node := range pathNodes {
			labels = append(labels, traceThreadLabel(node.Thread))
		}
		br := traceQueryWakeupChainBranch{
			Branch:     branch,
			Path:       strings.Join(labels, " -> "),
			Nodes:      len(nodes),
			Edges:      len(edges),
			SideChains: sideChains,
		}
		addLine := func(line int) {
			if line <= 0 {
				return
			}
			if br.LineStart == 0 || line < br.LineStart {
				br.LineStart = line
			}
			if line > br.LineEnd {
				br.LineEnd = line
			}
		}
		for _, edge := range edges {
			publishedEdge := traceQueryPriorityWakeupEdgeForPublication(edge)
			if traceQueryPriorityInversionForPublication(publishedEdge.PriorityInversionCandidate, publishedEdge.PriorityRelationCaliber) {
				br.PriorityInversionEdges++
			}
			addLine(edge.WakeupLine)
			addLine(edge.EvidenceLine)
		}
		for _, node := range nodes {
			if node.Impact != nil {
				addLine(node.Impact.LineStart)
				addLine(node.Impact.LineEnd)
			}
		}
		out = append(out, br)
	}
	return out
}

// traceQueryWakeupChainSpineNodes walks one TREE branch's guaranteed primary
// spine (CHAIN-BUDGET, 2026-07-18): from the branch's root segment node (the
// only node that is no edge's child) down through SegmentOrdinal<2 child
// edges. Side-chain nodes (extra segment expansions) are excluded — they
// publish through their own per-edge leaf-to-target path notes.
func traceQueryWakeupChainSpineNodes(nodes []tracequery.ChainNode, edges []tracequery.WakeupEdge) []tracequery.ChainNode {
	nodeByID := make(map[string]tracequery.ChainNode, len(nodes))
	isChild := make(map[string]bool, len(edges))
	primaryChildByParent := make(map[string]string, len(edges))
	for _, node := range nodes {
		nodeByID[node.ID] = node
	}
	for _, edge := range edges {
		isChild[edge.From] = true
		if edge.SegmentOrdinal < 2 {
			if _, ok := primaryChildByParent[edge.To]; !ok {
				primaryChildByParent[edge.To] = edge.From
			}
		}
	}
	var root tracequery.ChainNode
	found := false
	for _, node := range nodes {
		if !isChild[node.ID] {
			root = node
			found = true
			break
		}
	}
	if !found {
		return nodes
	}
	spine := []tracequery.ChainNode{root}
	seen := map[string]bool{root.ID: true}
	for current := root.ID; ; {
		childID, ok := primaryChildByParent[current]
		if !ok || seen[childID] {
			break
		}
		child, ok := nodeByID[childID]
		if !ok {
			break
		}
		spine = append(spine, child)
		seen[childID] = true
		current = childID
	}
	return spine
}

// traceQueryWakeupChainEdgePathResolver returns each edge's true root-to-
// target chain path. Guaranteed-lane edges (both endpoints on their branch's
// primary spine) keep the branch path record's string verbatim; a CHAIN-BUDGET
// side-chain edge resolves its own leaf-to-target walk — descend from the
// edge's waker node through primary child edges, then ascend parent edges to
// the branch root — so the per-edge path note never claims a spine the edge
// is not on. Legacy identity-less edges (Branch 0) keep the caller's
// flattened-walk fallback.
func traceQueryWakeupChainEdgePathResolver(chain tracequery.ChainResult, branchPathByID map[int]string) func(tracequery.WakeupEdge) (string, bool) {
	sideChains := false
	for _, edge := range chain.Edges {
		if edge.SegmentOrdinal >= 2 {
			sideChains = true
			break
		}
	}
	if !sideChains {
		return func(edge tracequery.WakeupEdge) (string, bool) {
			p, ok := branchPathByID[edge.Branch]
			return p, ok
		}
	}
	nodeByID := make(map[string]tracequery.ChainNode, len(chain.Nodes))
	for _, node := range chain.Nodes {
		nodeByID[node.ID] = node
	}
	parentEdgeByChild := make(map[string]tracequery.WakeupEdge, len(chain.Edges))
	primaryChildByParent := make(map[string]string, len(chain.Edges))
	for _, edge := range chain.Edges {
		if _, ok := parentEdgeByChild[edge.From]; !ok {
			parentEdgeByChild[edge.From] = edge
		}
		if edge.SegmentOrdinal < 2 {
			if _, ok := primaryChildByParent[edge.To]; !ok {
				primaryChildByParent[edge.To] = edge.From
			}
		}
	}
	onSpine := func(edge tracequery.WakeupEdge) bool {
		if edge.SegmentOrdinal >= 2 {
			return false
		}
		// An edge hangs off the spine iff every ancestor hop above it is a
		// primary (SegmentOrdinal<2) edge.
		for current := edge.From; ; {
			parent, ok := parentEdgeByChild[current]
			if !ok {
				return true
			}
			if parent.SegmentOrdinal >= 2 {
				return false
			}
			current = parent.To
		}
	}
	return func(edge tracequery.WakeupEdge) (string, bool) {
		if edge.Branch <= 0 {
			return "", false
		}
		if onSpine(edge) {
			p, ok := branchPathByID[edge.Branch]
			return p, ok
		}
		// Leaf-to-target walk through this edge: primary descend below the
		// waker node, then parent ascend to the branch root.
		var labels []string
		seen := map[string]bool{}
		var descend []string
		for current := edge.From; ; {
			childID, ok := primaryChildByParent[current]
			if !ok || seen[childID] {
				break
			}
			seen[childID] = true
			descend = append(descend, childID)
			current = childID
		}
		for i := len(descend) - 1; i >= 0; i-- {
			if node, ok := nodeByID[descend[i]]; ok {
				labels = append(labels, traceThreadLabel(node.Thread))
			}
		}
		for current := edge.From; ; {
			if seen[current] {
				break
			}
			seen[current] = true
			if node, ok := nodeByID[current]; ok {
				labels = append(labels, traceThreadLabel(node.Thread))
			}
			parent, ok := parentEdgeByChild[current]
			if !ok {
				break
			}
			current = parent.To
		}
		if len(labels) == 0 {
			p, ok := branchPathByID[edge.Branch]
			return p, ok
		}
		return strings.Join(labels, " -> "), true
	}
}

// traceQueryWakeupChainBranchPathByID maps each branch ordinal to its
// serialized path so per-edge records can name their OWNING branch's path
// instead of the retired cross-branch flattened string.
func traceQueryWakeupChainBranchPathByID(branches []traceQueryWakeupChainBranch) map[int]string {
	if len(branches) == 0 {
		return nil
	}
	out := make(map[int]string, len(branches))
	for _, br := range branches {
		out[br.Branch] = br.Path
	}
	return out
}

// traceQueryWakeupChainPath — LEGACY FALLBACK LANE ONLY (P0-E CHAIN-PATH
// EVOLUTION, ledger §22.1, 2026-07-09). The cross-branch flattened walk is
// RETIRED from every publication face for branch-stamped engine results:
// traceQueryWakeupChainBranches serializes one TRUE path per branch instead.
// This function survives solely for identity-less ChainResults (no
// ChainNode.Branch — hand-built fixtures / degraded shapes), where the B1-b
// overshoot truncation below remains the honest trim. Do NOT route a
// branch-stamped result back through this walk: the huadong_78 witness shape
// re-serializes an oney⇄VSync ×7 ping-pong ladder with fake trunk depths
// (pinned red by TestTraceQueryWakeupChainBranchPathsHuadongShape).
func traceQueryWakeupChainPath(chain tracequery.ChainResult) string {
	edges := traceQuerySortedWakeupEdges(chain)
	if len(edges) == 0 {
		return ""
	}
	var labels []string
	for _, edge := range edges {
		waker := traceThreadLabel(edge.Waker)
		wakee := traceThreadLabel(edge.Wakee)
		if len(labels) == 0 {
			labels = append(labels, waker)
		} else if labels[len(labels)-1] != waker {
			labels = append(labels, waker)
		}
		labels = append(labels, wakee)
	}
	// §22 B1-b F1(b) (huadong_01 CHAIN-PATH audit, 2026-07-07): the flattened
	// walk above serializes the multi-branch edge set in From-depth order, and
	// nil-impact transit nodes default to depth 0 — their edges sort LAST, so
	// the walk can overshoot chain.Target and end on an artifact transit node
	// while the true target sits mid-path. A path record must terminate at its
	// typed target: truncate at the target label's LAST occurrence (earlier
	// occurrences are the legitimate ↺ cycle shape; everything after the last
	// one is overshoot). Target absent from the walk (or unset) keeps the
	// legacy full walk — fail-open, no hard gate on a noisy shape. Display/LLM
	// face only: the individual wakeup_chain_edge records still publish every
	// edge, and the tracequery rank/attribution lanes never read this string.
	if target := traceThreadLabelOptional(chain.Target); target != "" {
		for i := len(labels) - 1; i >= 0; i-- {
			if labels[i] == target {
				labels = labels[:i+1]
				break
			}
		}
	}
	return strings.Join(labels, " -> ")
}

func traceQueryWakeupChainLineRange(chain tracequery.ChainResult) (int, int) {
	minLine, maxLine := 0, 0
	add := func(line int) {
		if line <= 0 {
			return
		}
		if minLine == 0 || line < minLine {
			minLine = line
		}
		if line > maxLine {
			maxLine = line
		}
	}
	for _, edge := range chain.Edges {
		add(edge.WakeupLine)
		add(edge.EvidenceLine)
	}
	for _, impact := range chain.CausalImpacts {
		add(impact.LineStart)
		add(impact.LineEnd)
	}
	return minLine, maxLine
}

func traceQueryTypedWakeupPathRichNotes(chain tracequery.ChainResult, path string) []string {
	priorityInversions := 0
	for _, edge := range chain.Edges {
		publishedEdge := traceQueryPriorityWakeupEdgeForPublication(edge)
		if traceQueryPriorityInversionForPublication(publishedEdge.PriorityInversionCandidate, publishedEdge.PriorityRelationCaliber) {
			priorityInversions++
		}
	}
	return traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyPath, path},
		{"target", traceThreadLabel(chain.Target)},
		{"edges", traceQueryTypedCount(len(chain.Edges))},
		{"nodes", traceQueryTypedCount(len(chain.Nodes))},
		{"priority_inversion_edges", traceQueryTypedCount(priorityInversions)},
		{types.TraceNoteKeyWindow, traceQueryWindowValue(chain.Window.StartTs, chain.Window.EndTs)},
		{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(chain.Window)},
	})
}

// traceQueryTypedWakeupBranchPathRichNotes is the per-branch path record's
// typed note face (P0-E CHAIN-PATH, ledger §22.1): the same chain_path-family
// keys the retired flattened record carried, with edge/node/inversion counts
// scoped to THIS branch, plus the typed branch ordinal and the total branch
// count. The branch= note is the precise form marker the projection election
// keys its candidate-pool switch on — never a string-shape heuristic.
func traceQueryTypedWakeupBranchPathRichNotes(chain tracequery.ChainResult, br traceQueryWakeupChainBranch, branchTotal int) []string {
	pairs := [][2]string{
		{types.TraceNoteKeyPath, br.Path},
		{"target", traceThreadLabel(chain.Target)},
		{types.TraceNoteKeyChainPathBranch, traceQueryTypedCount(br.Branch)},
		{types.TraceNoteKeyChainPathBranches, traceQueryTypedCount(branchTotal)},
		{"edges", traceQueryTypedCount(br.Edges)},
		{"nodes", traceQueryTypedCount(br.Nodes)},
		{"priority_inversion_edges", traceQueryTypedCount(br.PriorityInversionEdges)},
	}
	if br.SideChains > 0 {
		// CHAIN-BUDGET disclosure: the path above is the branch's primary
		// spine; side_chains counts the branch's budget-expanded extra
		// segment sub-chains (their edges publish individually with
		// segment_ordinal >= 2 and their own leaf-to-target path notes).
		// Zero-emission when absent keeps pre-CHAIN-BUDGET notes byte-stable.
		pairs = append(pairs, [2]string{"side_chains", traceQueryTypedCount(br.SideChains)})
	}
	pairs = append(pairs, [2]string{types.TraceNoteKeyWindow, traceQueryWindowValue(chain.Window.StartTs, chain.Window.EndTs)})
	// This path's ruler is the query window, not any member occurrence span.
	pairs = append(pairs, [2]string{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(chain.Window)})
	return traceQueryTypedKVNotes(pairs)
}

func traceQueryTypedWakeupEdgeRichNotes(edge tracequery.WakeupEdge, path string) []string {
	edge = traceQueryPriorityWakeupEdgeForPublication(edge)
	edge = traceQueryWakeupEdgeLatencyForPublication(edge)
	relation := traceQueryPriorityRelationForPublication(edge.PriorityRelation, edge.PriorityRelationCaliber)
	inversion := traceQueryPriorityInversionForPublication(edge.PriorityInversionCandidate, edge.PriorityRelationCaliber)
	// CHAIN-BUDGET 返工 P3⑤: the extra-lane segment ordinal travels on the
	// observation-note face too, not only the wire payload — the note reader
	// must see the same lane identity the JSON consumer sees. Zero-emission
	// for the primary lane (ordinal 0/1) keeps pre-CHAIN-BUDGET notes
	// byte-stable, mirroring the wire's omitempty absence form.
	segmentOrdinal := ""
	if edge.SegmentOrdinal >= 2 {
		segmentOrdinal = traceQueryTypedCount(edge.SegmentOrdinal)
	}
	return traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyPath, path},
		{"segment_ordinal", segmentOrdinal},
		{types.TraceNoteKeyWakeupTs, traceQueryTimestampValue(edge.WakeupTs)},
		{"latency", traceQueryObservationMSValue(edge.LatencyMs)},
		{types.TraceNoteKeyWakeupLatencyCaliber, edge.LatencyCaliber},
		{types.TraceNoteKeyWakerPriority, traceQueryPriorityPair(edge.WakerPriority, edge.WakerPriorityClass)},
		{types.TraceNoteKeyWakeePriority, traceQueryPriorityPair(edge.WakeePriority, edge.WakeePriorityClass)},
		{types.TraceNoteKeyWakerPrioritySource, edge.WakerPrioritySource},
		{types.TraceNoteKeyWakerPriorityArtifactSource, edge.WakerPriorityArtifactSource},
		{types.TraceNoteKeyWakeePrioritySource, edge.WakeePrioritySource},
		{types.TraceNoteKeyWakeePriorityArtifactSource, edge.WakeePriorityArtifactSource},
		{types.TraceNoteKeyWakeePriorityAuthority, edge.WakeePriorityAuthority},
		{types.TraceNoteKeyWakeupWakerCPU, traceQueryTypedCPU(edge.WakerCPU, edge.WakerCPUKnown)},
		{types.TraceNoteKeyWakeupWakeeTargetCPU, traceQueryTypedCPU(edge.WakeeTargetCPU, edge.WakeeTargetCPUKnown)},
		{types.TraceNoteKeyWakeupCPURelation, edge.CPURelation},
		{types.TraceNoteKeyPriorityRelation, relation},
		{types.TraceNoteKeyPriorityRelationCaliber, edge.PriorityRelationCaliber},
		{types.TraceNoteKeyPriorityInversionCandidate, traceQueryTypedBool(inversion)},
	})
}

func traceQueryWakeupEdgeSummary(edge tracequery.WakeupEdge) string {
	edge = traceQueryPriorityWakeupEdgeForPublication(edge)
	edge = traceQueryWakeupEdgeLatencyForPublication(edge)
	relation := traceQueryPriorityRelationForPublication(edge.PriorityRelation, edge.PriorityRelationCaliber)
	inversion := traceQueryPriorityInversionForPublication(edge.PriorityInversionCandidate, edge.PriorityRelationCaliber)
	parts := []string{
		fmt.Sprintf("wakeup_chain_edge %s -> %s", traceThreadLabel(edge.Waker), traceThreadLabel(edge.Wakee)),
		fmt.Sprintf("at %.6f", edge.WakeupTs),
		fmt.Sprintf("line=%d", edge.WakeupLine),
		types.RuntimeWakeupProcessDisplay(types.RuntimeWakeupThread(edge.Waker), types.RuntimeWakeupThread(edge.Wakee)),
	}
	if edge.SegmentOrdinal >= 2 {
		// 返工 P3⑤: extra-lane identity on the text face (zero-emission for
		// the primary lane keeps legacy summaries byte-stable).
		parts = append(parts, fmt.Sprintf("segment_ordinal=%d", edge.SegmentOrdinal))
	}
	if edge.LatencyMs > 0 {
		parts = append(parts, types.TraceWakeupPreWaitDisplay(traceThreadLabel(edge.Wakee), fmt.Sprintf("%.3f", edge.LatencyMs)), "latency_caliber="+edge.LatencyCaliber)
	}
	if display := types.TraceWakeupMeasuredWaitDisplay(edge.MeasuredWait); display != "" {
		parts = append(parts, display)
	}
	if edge.WakerCPUKnown {
		parts = append(parts, fmt.Sprintf("waker_cpu=%d", edge.WakerCPU))
	}
	if edge.WakeeTargetCPUKnown {
		parts = append(parts, fmt.Sprintf("wakee_target_cpu=%d", edge.WakeeTargetCPU))
	}
	if edge.CPURelation != "" {
		parts = append(parts, "cpu_relation="+edge.CPURelation)
	}
	if priority := traceQueryPriorityPair(edge.WakerPriority, edge.WakerPriorityClass); priority != "" {
		parts = append(parts, "waker_prio="+priority)
	}
	if priority := traceQueryPriorityPair(edge.WakeePriority, edge.WakeePriorityClass); priority != "" {
		parts = append(parts, "wakee_prio="+priority)
	}
	if edge.WakerPrioritySource != "" {
		parts = append(parts, "waker_prio_source="+edge.WakerPrioritySource)
	}
	if edge.WakeePrioritySource != "" {
		parts = append(parts, "wakee_prio_source="+edge.WakeePrioritySource)
	}
	if edge.WakerPriorityArtifactSource != "" {
		parts = append(parts, types.TraceNoteKeyWakerPriorityArtifactSource+"="+edge.WakerPriorityArtifactSource)
	}
	if edge.WakeePriorityArtifactSource != "" {
		parts = append(parts, types.TraceNoteKeyWakeePriorityArtifactSource+"="+edge.WakeePriorityArtifactSource)
	}
	if edge.WakeePriorityAuthority != "" {
		parts = append(parts, "wakee_prio_authority="+edge.WakeePriorityAuthority)
	}
	if relation != "" {
		parts = append(parts, "relation="+relation)
	}
	if edge.PriorityRelationCaliber != "" {
		parts = append(parts, "priority_relation_caliber="+edge.PriorityRelationCaliber)
	}
	if inversion {
		parts = append(parts, "priority_inversion_candidate=true")
	}
	return strings.Join(parts, " ")
}

func traceQueryWakeupMeasuredWaitSuffix(edge tracequery.WakeupEdge) string {
	if display := types.TraceWakeupMeasuredWaitDisplay(edge.MeasuredWait); display != "" {
		return " [" + display + "]"
	}
	return ""
}

func traceQueryWakeupEdgeCPUProof(edge tracequery.WakeupEdge) string {
	parts := make([]string, 0, 3)
	if edge.WakerCPUKnown {
		parts = append(parts, fmt.Sprintf("waker_cpu=%d", edge.WakerCPU))
	}
	if edge.WakeeTargetCPUKnown {
		parts = append(parts, fmt.Sprintf("wakee_target_cpu=%d", edge.WakeeTargetCPU))
	}
	if edge.CPURelation != "" {
		parts = append(parts, "cpu_relation="+sanitizeForBanner(edge.CPURelation))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func traceQueryTypedCPU(cpu int, known bool) string {
	if !known {
		return ""
	}
	return strconv.Itoa(cpu)
}

// traceQueryRunnableOccupancyWindowShare is the relative arm of the RN-1
// (§7.9) significance gate: a thread's in-window runnable total is significant
// when it reaches 10% of the wall window. Precise arithmetic comparison
// against the engine's own WindowMs — never a heuristic score.
const traceQueryRunnableOccupancyWindowShare = 0.10

// traceQueryRunnableOccupancyAbsoluteFloorMs is the absolute arm of the same
// gate (§7.10 显著门二审裁定, user 2026-07-04): a pure relative threshold is
// DILUTED by wide windows — 10% of a 3.3s window is 330ms, so a 200ms
// absolute backlog (24 whole 120fps frame budgets) read as "not significant".
// Same defect family as CMP-9 cross-window dilution. The combined formula
// min(window×10%, 100ms) keeps ONE gate that only ever gets LOOSER as the
// window widens: narrow windows are governed by the relative arm, wide
// windows by the 100ms floor. The threshold drives SOFT surfaces only
// (observation publishing, wording) — never a hard structural gate.
const traceQueryRunnableOccupancyAbsoluteFloorMs = 100.0

// traceQueryRunnableSignificanceThresholdMs is THE shared RN-1/VS-2
// significance threshold (§7.10: the supply-fold decision table must stay
// 同源 with the RN-1 occupier-observation gate — one formula, no fork):
//
//	runnable_total ≥ min(windowMs × 10%, 100ms)
//
// windowMs ≤ 0 (unbounded window) returns 0 and the companion predicate
// refuses — no denominator, no significance verdict.
func traceQueryRunnableSignificanceThresholdMs(windowMs float64) float64 {
	if windowMs <= 0 {
		return 0
	}
	relative := windowMs * traceQueryRunnableOccupancyWindowShare
	if relative > traceQueryRunnableOccupancyAbsoluteFloorMs {
		return traceQueryRunnableOccupancyAbsoluteFloorMs
	}
	return relative
}

// traceQueryRunnableSignificant is the shared predicate over the threshold
// above, consumed by BOTH the RN-1 publisher and the VS-2 (§7.10) supply-fold
// decision table. Soft-face significance only.
func traceQueryRunnableSignificant(runnableMs, windowMs float64) bool {
	return windowMs > 0 && runnableMs > 0 &&
		runnableMs >= traceQueryRunnableSignificanceThresholdMs(windowMs)
}

// traceQueryRunnableOccupancyObservations publishes AT MOST ONE typed
// "runnable_occupancy" observation per result (RN-1, §7.9 cust_runnable
// 2026-07-04): when the query carried a complete two-sided time window
// (CPUOccupancy.WindowMs > 0 — queryWindowWallMs refuses to estimate) and some
// thread waited runnable for ≥ min(window×10%, 100ms) (§7.10 dual-basis
// significance gate), the CMP-8 occupancy decomposition
// already knows WHO occupied the CPUs — publish the starved thread (largest
// runnable) with its top-3 same-window occupiers (full-window cpu·ms order,
// the starved subject itself excluded) so the projection can attach the
// mechanism to the runnable row instead of a bare percentage. Multiple
// significant starved threads fold into a typed also_starved count.
func traceQueryTypedRunnableOccupancyObservations(stats tracequery.WindowStats, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	occ := stats.CPUOccupancy
	if occ == nil || occ.WindowMs <= 0 {
		return nil
	}
	var starved *tracequery.ThreadDuration
	significant := 0
	for i := range stats.RunnableTop {
		td := &stats.RunnableTop[i]
		if strings.TrimSpace(traceThreadLabel(td.Thread)) == "" || td.DurationMs <= 0 {
			continue
		}
		if traceQueryRunnableSignificant(td.DurationMs, occ.WindowMs) {
			significant++
			if starved == nil || td.DurationMs > starved.DurationMs {
				starved = td
			}
		}
	}
	if starved == nil {
		return nil
	}
	subject := traceThreadLabel(starved.Thread)
	notes := [][2]string{
		{types.TraceNoteKeyStarvedRunnableMS, fmt.Sprintf("%.3f", starved.DurationMs)},
	}
	var occupierParts []string
	occupiers := 0
	for _, top := range occ.TopThreads {
		if top.RunningMs <= 0 {
			continue
		}
		// The starved subject may also appear in the occupancy ranking; its
		// own running time is not "who kept it off the CPU" — exclude it by
		// its thread number (a renamed thread is still itself; the name is
		// display metadata). Name equality is the identity only when the
		// trace format published no positive thread number.
		if tracequery.SameThread(top.Thread, starved.Thread) {
			continue
		}
		occupiers++
		value := fmt.Sprintf("%s:%.3fms", traceThreadLabel(top.Thread), top.RunningMs)
		notes = append(notes, [2]string{fmt.Sprintf("%s%d", types.TraceNoteKeyOccupierPrefix, occupiers), value})
		occupierParts = append(occupierParts, value)
		if occupiers >= 3 {
			break
		}
	}
	if occupiers == 0 {
		// No same-window occupier besides the subject itself: the attribution
		// claim would be empty — occupancy-side silence, not a zero-value row.
		return nil
	}
	notes = append(notes, [2]string{types.TraceNoteKeyWindowMS, fmt.Sprintf("%.3f", occ.WindowMs)})
	if significant > 1 {
		notes = append(notes, [2]string{types.TraceNoteKeyAlsoStarved, strconv.Itoa(significant - 1)})
	}
	notes = append(notes, [2]string{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)})
	return []types.ObservationRecord{{
		ID:              fmt.Sprintf("trace_query:%s#runnable_occupancy:1", scope),
		Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard,
		ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            types.ObservationSpan{LineStart: starved.LineStart, LineEnd: starved.LineEnd, StartTs: starved.StartTs, EndTs: starved.EndTs},
		ClaimKey:        "runnable_occupancy",
		Subject:         subject,
		Predicate:       "runnable_occupancy",
		Object:          "runnable",
		Value:           traceQueryObservationMSValue(starved.DurationMs),
		Unit:            "ms",
		Summary: fmt.Sprintf("runnable_occupancy %s runnable=%.3fms window=%.3fms top_occupiers=%s (cpu·ms)",
			subject, starved.DurationMs, occ.WindowMs, strings.Join(occupierParts, ", ")),
		RichNotes:   traceQueryTypedKVNotes(notes),
		SupportRefs: traceQueryObservationSupportRefs(ref, starved.LineStart, starved.LineEnd),
		ObservedAt:  at,
		Confidence:  0.75,
	}}
}

// traceQueryBlockedReasonCensusValue renders one census row's per-caller
// entries: "sym×N(Σx.xxxms)" joined by "/" (Σms only when the engine
// published it — every row of that caller carried a vendor delay field).
func traceQueryBlockedReasonCensusValue(c tracequery.BlockedReasonPIDCensus) string {
	parts := make([]string, 0, len(c.Callers))
	for _, caller := range c.Callers {
		entry := fmt.Sprintf("%s×%d", sanitizeForBanner(caller.Caller), caller.Count)
		if caller.DelayTotalMs > 0 {
			entry += fmt.Sprintf("(Σ%.3fms)", caller.DelayTotalMs)
		}
		parts = append(parts, entry)
	}
	return strings.Join(parts, "/")
}

// traceQueryTypedBlockedReasonCensusObservations mints one typed record per
// census row (件1, 2026-07-13). Value = the pid's total in-window record
// count; the per-caller enumeration rides the typed census note.
// traceQueryTypedBusinessSpanMentionObservations (SPANVIS-1, user ruling
// 2026-07-19 定形原则): one observation record per admitted business-span
// mention family — the pure-advisory business-lens face. Every value is the
// engine family's verbatim typed transport (count / Σ / max single / line
// envelope / closed-set on-chain basis); the omitted-family counter rides
// every record with one value (first parsed wins). The projection compile
// treats the predicate as a side channel: no node, no seat, no ordinal.
func traceQueryTypedBusinessSpanMentionObservations(rank *tracequery.RootCauseRankResult, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	if rank == nil || rank.BusinessSpanMentions == nil {
		return nil
	}
	mentions := rank.BusinessSpanMentions
	var out []types.ObservationRecord
	for i, fam := range mentions.Families {
		subject := traceThreadLabel(fam.Thread)
		if strings.TrimSpace(subject) == "" || strings.TrimSpace(fam.Name) == "" {
			continue
		}
		basisWord := ""
		switch fam.OnChainBasis {
		case tracequery.BusinessSpanMentionBasisSelf:
			basisWord = "the analysis target's own phase"
			if fam.Phase != nil {
				basisWord += fmt.Sprintf("; self %.3fms (time not inside its named child phases)", fam.Phase.SelfMs)
			}
		case tracequery.BusinessSpanMentionBasisChainMember:
			// HMC377 E3: the total is only the part inside the waits this
			// chain member's wakeups ended; the raw span wall stays beside it.
			basisWord = fmt.Sprintf("a wakeup-chain member's spans, counted only inside the waits its wakeups ended (raw span wall %.3fms)", fam.SpanWallMs)
		case tracequery.BusinessSpanMentionBasisHostWakeupEdge:
			// Ruling R-377-1: the same counted-part rule as a chain member —
			// the part inside the target waits this thread's own wakeups
			// ended, with the raw span wall beside it.
			basisWord = fmt.Sprintf("spans counted only inside the waits of the analysis target that this thread's own wakeups ended (raw span wall %.3fms)", fam.SpanWallMs)
		default:
			// Closed set only — an unknown basis never publishes (fail-open).
			continue
		}
		selfNote, statesNote := "", ""
		if fam.Phase != nil {
			selfNote = traceQueryObservationMSValue(fam.Phase.SelfMs)
			if fam.Phase.SelfMs == 0 {
				// A pure wrapper's zero self time is a measured value: the
				// strict parser requires the key's presence, so 0 publishes
				// explicitly (traceQueryObservationMSValue would drop it).
				selfNote = "0.000"
			}
			if st := fam.Phase.States; st != nil {
				statesNote = fmt.Sprintf("running=%.3f;runnable=%.3f;sleep=%.3f;d_state=%.3f;io_wait=%.3f;unknown=%.3f",
					st.RunningMs, st.RunnableMs, st.SleepMs, st.DStateMs, st.IOWaitMs, st.UnknownMs)
			}
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#business_span_mention:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: fam.StartLine, LineEnd: fam.EndLine},
			ClaimKey:        fmt.Sprintf("business_span_mention:%s:%s:%d..%d", subject, fam.Name, fam.StartLine, fam.EndLine),
			Subject:         subject,
			Predicate:       "business_span_mention",
			Object:          fam.OnChainBasis,
			Value:           traceQueryObservationMSValue(fam.TotalMs),
			Unit:            "ms",
			Summary: fmt.Sprintf("advisory business span lead (not a ranked cause): %q ×%d, max single %.3fms, total %.3fms — %s",
				fam.Name, fam.Count, fam.MaxSingleMs, fam.TotalMs, basisWord),
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeyBusinessSpanName, fam.Name},
				{types.TraceNoteKeyBusinessSpanCount, traceQueryTypedCount(fam.Count)},
				{types.TraceNoteKeyBusinessSpanTotalMS, traceQueryObservationMSValue(fam.TotalMs)},
				{types.TraceNoteKeyBusinessSpanMaxMS, traceQueryObservationMSValue(fam.MaxSingleMs)},
				{types.TraceNoteKeyBusinessSpanLines, fmt.Sprintf("%d..%d", fam.StartLine, fam.EndLine)},
				{types.TraceNoteKeyBusinessSpanBasis, fam.OnChainBasis},
				// POOL2-1 件① (§29.160①): HiddenCount is informational 0..Count
				// — 0 (fully-visible family) must publish EXPLICITLY so the
				// strict parser can keep requiring the key's presence
				// (traceQueryTypedCount would swallow the 0 into key absence).
				{types.TraceNoteKeyBusinessSpanHidden, strconv.Itoa(fam.HiddenCount)},
				{types.TraceNoteKeyBusinessSpanWallMS, traceQueryObservationMSValue(fam.SpanWallMs)},
				{types.TraceNoteKeyBusinessSpanSelfMS, selfNote},
				{types.TraceNoteKeyBusinessSpanStates, statesNote},
				{types.TraceNoteKeyBusinessSpanOmitted, traceQueryTypedCount(mentions.OmittedFamilies)},
				{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(rank.Window)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, fam.StartLine, fam.EndLine),
			ObservedAt:  at,
			Confidence:  0.74,
		})
	}
	return out
}

// traceQueryTypedGatedCompositeEdgeShareObservations (PARTSPLIT-1, §29.150④
// user ruling 2026-07-19): one observation record per R4-mirror-refused gated
// composite seat's pre-edge-share disclosure — the NON-SEAT side channel (the
// SPANVIS mention family: the projection compile routes the predicate past
// node classification; no node, no seat, no ordinal, no census/conservation
// membership). Every value is the engine record's verbatim typed transport;
// the identity PreMs + PostMs == AccountMs (µs) travels as three independent
// typed notes the display re-validates before rendering (宁漏勿假指).
func traceQueryTypedGatedCompositeEdgeShareObservations(rank *tracequery.RootCauseRankResult, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	if rank == nil {
		return nil
	}
	var out []types.ObservationRecord
	for i, d := range rank.GatedCompositeEdgeShareDisclosures {
		subject := traceThreadLabel(d.Thread)
		if strings.TrimSpace(subject) == "" || d.PreMs <= 0 || d.PostMs <= 0 || d.BoundaryTs <= 0 {
			continue
		}
		published := "false"
		if d.SeatPublished {
			published = "true"
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#gated_composite_edge_share:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: d.LineStart, LineEnd: d.LineEnd},
			ClaimKey:        fmt.Sprintf("gated_composite_edge_share:%s:%.6f", subject, d.BoundaryTs),
			Subject:         subject,
			Predicate:       "gated_composite_edge_share",
			Object:          d.Via,
			Value:           traceQueryObservationMSValue(d.PreMs),
			Unit:            "ms",
			Summary: fmt.Sprintf("inside-wait share disclosure (indivisible inversion seat kept whole): %.3fms inside the waits of the analysis target that this thread's wakeups ended + %.3fms outside them == the seat's runnable account %.3fms; disclosure only, every published value/lane/ordinal untouched, never additive to the seat's own value",
				d.PreMs, d.PostMs, d.AccountMs),
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeyGatedCompositeEdgePreShare, traceQueryObservationMSValue(d.PreMs)},
				{types.TraceNoteKeyGatedCompositeEdgePostShare, traceQueryObservationMSValue(d.PostMs)},
				{types.TraceNoteKeyGatedCompositeEdgeAccount, traceQueryObservationMSValue(d.AccountMs)},
				{types.TraceNoteKeyGatedCompositeEdgeAnchorTs, traceQueryTypedPositiveTimestamp(d.BoundaryTs)},
				{types.TraceNoteKeyGatedCompositeEdgeAnchorVia, d.Via},
				{types.TraceNoteKeyGatedCompositeEdgeSeatPublished, published},
				{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(rank.Window)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, d.LineStart, d.LineEnd),
			ObservedAt:  at,
			Confidence:  0.74,
		})
	}
	return out
}

// traceQueryTypedSelfRunningFoldUnmeasuredObservations (SELFRUN-DISC,
// §29.192① (b) user ruling / A2 件11(b) handoff §29.194, 2026-07-21)
// serializes the rank result's self supply-fold 「量不了」 absence disclosure
// — the NON-SEAT side channel (the two-ruler/edge-share family: the
// projection compile routes the predicate past node classification; no node,
// no seat, no ordinal, no census/conservation membership). Both values are
// the engine record's verbatim "%.3f" transports; the fold identity
// running == unknown (KnownMs==0 form) travels as two independent typed
// notes the strict parser re-validates before anything renders (宁缺勿错 —
// a partially-known basis must never wear this disclosure).
func traceQueryTypedSelfRunningFoldUnmeasuredObservations(rank *tracequery.RootCauseRankResult, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	if rank == nil || rank.SelfRunningFoldUnmeasured == nil {
		return nil
	}
	d := rank.SelfRunningFoldUnmeasured
	subject := traceThreadLabel(d.Thread)
	running := traceQueryObservationMSValue(d.RunningMs)
	unknown := traceQueryObservationMSValue(d.UnknownMs)
	if strings.TrimSpace(subject) == "" || running == "" || unknown == "" {
		return nil
	}
	return []types.ObservationRecord{{
		ID:              fmt.Sprintf("trace_query:%s#self_running_fold_unmeasured:1", scope),
		Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard,
		ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            types.ObservationSpan{LineStart: d.LineStart, LineEnd: d.LineEnd},
		ClaimKey:        "self_running_fold_unmeasured:" + subject,
		Subject:         subject,
		Predicate:       "self_running_fold_unmeasured",
		Object:          "running",
		Value:           running,
		Unit:            "ms",
		Summary: fmt.Sprintf("self supply-fold unmeasurable (absence disclosure, not a loss claim): the target ran %s ms in-window with NO governed frequency coverage on any slice (unknown basis %s ms == the running wall clock), so the self down-clock fold cannot be measured; zero deficit here means unmeasurable, never ran-at-full-frequency",
			running, unknown),
		RichNotes: traceQueryTypedKVNotes([][2]string{
			{types.TraceNoteKeySelfRunningFoldUnmeasuredRunningMS, running},
			{types.TraceNoteKeySelfRunningFoldUnmeasuredUnknownMS, unknown},
			{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(rank.Window)},
		}),
		SupportRefs: traceQueryObservationSupportRefs(ref, d.LineStart, d.LineEnd),
		ObservedAt:  at,
		Confidence:  0.74,
	}}
}

// traceQueryTypedSelfRunnableTwoRulerObservations (RULER2-1, §29.150②)
// serializes the rank result's self runnable two-ruler accounting record —
// per-ruler seat values/ordinals + same-ruler subtotals, verbatim "%.3f"
// transports of the engine record. NO cross-ruler total is computed or
// emitted anywhere (M3 禁混尺); the strict projection parser re-validates
// each per-ruler Σ identity before any wording renders.
func traceQueryTypedSelfRunnableTwoRulerObservations(rank *tracequery.RootCauseRankResult, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	if rank == nil || rank.SelfRunnableTwoRuler == nil {
		return nil
	}
	record := rank.SelfRunnableTwoRuler
	subject := traceThreadLabel(record.Thread)
	if strings.TrimSpace(subject) == "" || len(record.WallSeats) == 0 || len(record.EdgeSeats) == 0 {
		return nil
	}
	joinEffs := func(seats []tracequery.SelfRunnableTwoRulerSeat) (effs, ranks string, ok bool) {
		effParts := make([]string, 0, len(seats))
		rankParts := make([]string, 0, len(seats))
		for _, seat := range seats {
			value := traceQueryObservationMSValue(seat.EffMs)
			if value == "" || seat.Rank <= 0 {
				return "", "", false
			}
			effParts = append(effParts, value)
			rankParts = append(rankParts, fmt.Sprintf("%d", seat.Rank))
		}
		return strings.Join(effParts, ","), strings.Join(rankParts, ","), true
	}
	wallEffs, wallRanks, okWall := joinEffs(record.WallSeats)
	edgeEffs, edgeRanks, okEdge := joinEffs(record.EdgeSeats)
	if !okWall || !okEdge {
		return nil
	}
	return []types.ObservationRecord{{
		ID:              fmt.Sprintf("trace_query:%s#self_runnable_two_ruler:1", scope),
		Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard,
		ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            types.ObservationSpan{LineStart: record.LineStart, LineEnd: record.LineEnd},
		ClaimKey:        "self_runnable_two_ruler:" + subject,
		Subject:         subject,
		Predicate:       "self_runnable_two_ruler",
		Object:          "runnable_wait",
		Value:           traceQueryObservationMSValue(record.WallSubtotalMs),
		Unit:            "ms",
		Summary: fmt.Sprintf("self runnable account split across two rulers: self wall-clock ruler %d seat(s) (%s ms, same-ruler subtotal %s ms) · wakeup-edge-anchored ruler %d seat(s) (%s ms, same-ruler subtotal %s ms); the rulers are different measures — never additive across rulers, no combined total",
			len(record.WallSeats), wallEffs, traceQueryObservationMSValue(record.WallSubtotalMs),
			len(record.EdgeSeats), edgeEffs, traceQueryObservationMSValue(record.EdgeSubtotalMs)),
		RichNotes: traceQueryTypedKVNotes([][2]string{
			{types.TraceNoteKeySelfTwoRulerWallEffs, wallEffs},
			{types.TraceNoteKeySelfTwoRulerWallRanks, wallRanks},
			{types.TraceNoteKeySelfTwoRulerWallSubtotal, traceQueryObservationMSValue(record.WallSubtotalMs)},
			{types.TraceNoteKeySelfTwoRulerEdgeEffs, edgeEffs},
			{types.TraceNoteKeySelfTwoRulerEdgeRanks, edgeRanks},
			{types.TraceNoteKeySelfTwoRulerEdgeSubtotal, traceQueryObservationMSValue(record.EdgeSubtotalMs)},
			{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(rank.Window)},
		}),
		SupportRefs: traceQueryObservationSupportRefs(ref, record.LineStart, record.LineEnd),
		ObservedAt:  at,
		Confidence:  0.74,
	}}
}

func traceQueryTypedBlockedReasonCensusObservations(stats tracequery.WindowStats, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	var out []types.ObservationRecord
	for i, c := range stats.BlockedReasonCensus {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		thread := traceThreadLabel(c.Thread)
		if strings.TrimSpace(thread) == "" || c.Count <= 0 {
			continue
		}
		census := traceQueryBlockedReasonCensusValue(c)
		if census == "" {
			continue
		}
		overflow := ""
		if c.CallerOverflow > 0 {
			overflow = fmt.Sprintf("%d", c.CallerOverflow)
		}
		count := c.Count
		notes := traceQueryTypedKVNotes([][2]string{
			{types.TraceNoteKeyBlockedReasonCensus, census},
			{types.TraceNoteKeyBlockedReasonCensusOverflow, overflow},
			{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)},
		})
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#blocked_reason_census:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			ClaimKey:        "blocked_reason_census:" + thread,
			Subject:         thread,
			Predicate:       "blocked_reason_census",
			Object:          "blocked_reason",
			Value:           fmt.Sprintf("%d", c.Count),
			ResultCount:     &count,
			Summary:         fmt.Sprintf("blocked_reason_census %s total=%d callers=%s", thread, c.Count, census),
			RichNotes:       notes,
			SupportRefs:     traceQueryObservationSupportRefs(ref, 0, 0),
			ObservedAt:      at,
			Confidence:      0.85,
		})
	}
	return out
}

// traceQueryTypedIOLatencyObservations publishes the exact block request
// endpoint pairs that already exist on WindowStats. Before this typed lane,
// the human-readable trace_query result showed request_residence and the
// completion-closed issuer wait, but the finalizer's structured observation
// projection could not see either value. Keep both rulers on one source-owned
// record and explicitly forbid addition: request residence describes the
// physical request; issuer_blocked describes target response impact only when
// the completion→wakeup closure is proven.
func traceQueryTypedIOLatencyObservations(stats tracequery.WindowStats, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	var out []types.ObservationRecord
	for i, io := range stats.IOLatencies {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		issuer := traceThreadLabel(io.IssueThread)
		if strings.TrimSpace(issuer) == "" || io.DurationMs <= 0 || io.CompleteTs < io.IssueTs {
			continue
		}
		caliber := firstNonEmptyTraceString(io.WaitCaliber, tracequery.BlockIOWaitCaliberIssueToComplete)
		notes := [][2]string{
			{types.TraceNoteKeyIOEndpointFamily, io.EndpointFamily},
			{types.TraceNoteKeyDev, io.Dev},
			{"op", io.Op},
			{types.TraceNoteKeyIOSector, traceQueryTypedInt64(io.Sector)},
			{types.TraceNoteKeyIOLength, traceQueryTypedInt64(io.Len)},
			{types.TraceNoteKeyIOIssueThread, issuer},
			{types.TraceNoteKeyIOCompleteThread, traceThreadLabel(io.CompleteThread)},
			{types.TraceNoteKeyIOIssueTS, traceQueryTimestampValue(io.IssueTs)},
			{types.TraceNoteKeyIOCompleteTS, traceQueryTimestampValue(io.CompleteTs)},
			{types.TraceNoteKeyIORequestResidence, traceQueryObservationMSValue(io.DurationMs)},
			{types.TraceNoteKeyIORequestResidenceCaliber, caliber},
			{types.TraceNoteKeyIORequestResidenceClock, "single_request_elapsed_wall_clock_not_target_blocking"},
			{types.TraceNoteKeyIOCompletionWokeIssuer, strconv.FormatBool(io.CompletionWokeIssuer)},
			{types.TraceNoteKeyIONonAdditiveWithBlocked, "true"},
			{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)},
		}
		if stats.IOLatencyOverflowCount > 0 {
			notes = append(notes, [2]string{types.TraceNoteKeyCapacityTruncated, "true"})
		}
		summary := fmt.Sprintf("block IO %s %s %s %s request_residence(%s)=%.3fms; issue=%s; complete=%s",
			io.EndpointFamily, io.Dev, io.Op, io.SectorRangeDisplay(), caliber, io.DurationMs,
			issuer, traceThreadLabel(io.CompleteThread))
		if io.CompletionWokeIssuer && io.IssuerBlockedMs > 0 && io.WakeupTs >= io.IssuerBlockedStartTs {
			notes = append(notes,
				[2]string{types.TraceNoteKeyIOIssuerBlockedState, io.IssuerBlockedState},
				[2]string{types.TraceNoteKeyIOIssuerBlockedStart, traceQueryTimestampValue(io.IssuerBlockedStartTs)},
				[2]string{types.TraceNoteKeyIOIssuerBlockedEnd, traceQueryTimestampValue(io.IssuerBlockedEndTs)},
				[2]string{types.TraceNoteKeyIOIssuerBlocked, traceQueryObservationMSValue(io.IssuerBlockedMs)},
				[2]string{types.TraceNoteKeyIOCausalWaitCaliber, io.CausalWaitCaliber},
				[2]string{types.TraceNoteKeyIOTargetBlockingClock, "target_blocking_elapsed_wall_clock"},
				[2]string{"wakeup_ts", traceQueryTimestampValue(io.WakeupTs)},
				[2]string{types.TraceNoteKeyIOWakeupLine, traceQueryTypedCount(io.WakeupLine)},
			)
			summary += fmt.Sprintf("; completion_woke_issuer=true; response_blocked(%s,%s)=%.3fms target-blocking wall clock; request_residence is one request's elapsed wall clock, not target blocking, and the two rulers are not additive",
				io.IssuerBlockedState, io.CausalWaitCaliber, io.IssuerBlockedMs)
		}
		out = append(out, types.ObservationRecord{
			ID:                 fmt.Sprintf("trace_query:%s#io_latency:%d", scope, i+1),
			IORequestEndpoints: io.RequestEndpoints(),
			Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:           "trace_query",
			Role:               types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy:    types.ClaimGroundingHard,
			ProvenanceLane:     types.ObservationProvenanceArtifactSpan,
			SourceRef:          ref,
			Span: types.ObservationSpan{
				LineStart: io.IssueLine,
				LineEnd:   io.CompleteLine,
				StartTs:   io.IssueTs,
				EndTs:     io.CompleteTs,
			},
			ClaimKey:    fmt.Sprintf("io_latency:%s:%s:%s:%d:%d", io.EndpointFamily, io.Dev, io.Op, io.Sector, io.Len),
			Subject:     issuer,
			Predicate:   "io_latency",
			Object:      io.EndpointFamily,
			Value:       traceQueryObservationMSValue(io.DurationMs),
			Unit:        "ms",
			Summary:     summary,
			RichNotes:   traceQueryTypedKVNotes(notes),
			SupportRefs: traceQueryObservationSupportRefs(ref, io.IssueLine, io.CompleteLine),
			ObservedAt:  at,
			Confidence:  0.86,
		})
	}

	total := len(stats.IOLatencies) + stats.IOLatencyOverflowCount
	if total > 0 {
		complete := stats.IOLatencyOverflowCount == 0
		status := "complete"
		if !complete {
			status = "capacity_truncated"
		}
		count := total
		selected, beyond := len(stats.IOLatencies), stats.IOLatencyOverflowCount
		detailCoverage := types.TraceIODetailCoverage{AcceptedPairs: &total, SelectedDetails: &selected, BeyondDetailCap: &beyond}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#io_latency_coverage", scope),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			ClaimKey:        "io_latency_coverage",
			Subject:         "block_request_pairs",
			Predicate:       "io_latency_coverage",
			Object:          status,
			Value:           strconv.Itoa(total),
			Unit:            "requests",
			ResultCount:     &count,
			Summary: detailCoverage.PromptMeaning() + fmt.Sprintf(" Overflow request residence sum=%.3f request·ms is non-wall-clock and non-additive because requests may overlap; native detail status=%s",
				stats.IOLatencyOverflowRequestMs, status),
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeyIOCoverageEmitted, strconv.Itoa(len(stats.IOLatencies))},
				{types.TraceNoteKeyTotal, strconv.Itoa(total)},
				{types.TraceNoteKeyIOCoverageComplete, strconv.FormatBool(complete)},
				{types.TraceNoteKeyIOCoverageStatus, status},
				{types.TraceNoteKeyIOOverflowPairs, strconv.Itoa(stats.IOLatencyOverflowCount)},
				{types.TraceNoteKeyIOOverflowRequestMS, traceQueryObservationMSValue(stats.IOLatencyOverflowRequestMs)},
				{types.TraceNoteKeyIOOverflowSumCaliber, "request_ms_non_wall_clock_non_additive"},
				{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)},
			}),
			ObservedAt: at,
			Confidence: 1,
		})
	}
	return out
}

// traceQueryTypedVsyncGeneratorCensusObservations mints one typed record per
// generator thread of the SA-F2 census (DISPATCH-IND 批4, 2026-07-14). Value
// carries the authoritative period (the generator's own period print) when
// exactly parseable, else the event count; the full account rides the typed
// census notes. Both calibers (window_population / matched_rows) share this
// projector — the caliber note keeps them honest.
func traceQueryTypedVsyncGeneratorCensusObservations(census *tracequery.VsyncGeneratorCensus, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	if census == nil {
		return nil
	}
	var out []types.ObservationRecord
	for i, t := range census.Threads {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		thread := traceThreadLabel(t.Thread)
		if strings.TrimSpace(thread) == "" || (t.EventCount <= 0 && t.WokenCount <= 0) {
			continue
		}
		periods := tracequery.FormatVsyncGeneratorPeriods(t.Periods)
		value := fmt.Sprintf("events=%d", t.EventCount)
		if len(t.Periods) > 0 {
			value = periods
		}
		periodNsList := make([]string, 0, len(t.Periods))
		for _, p := range t.Periods {
			periodNsList = append(periodNsList, fmt.Sprintf("%d", p.PeriodNs))
		}
		refreshRate := ""
		for _, p := range t.Periods {
			if p.RefreshRate > 0 {
				refreshRate = fmt.Sprintf("%d", p.RefreshRate)
				break
			}
		}
		summary := fmt.Sprintf("vsync_generator_census %s events=%d woken=%d period_prints=%d", thread, t.EventCount, t.WokenCount, t.PeriodPrintRows)
		if periods != "" {
			summary += " " + periods + " — the generator's own period print states the signal period; consumer callback spacing measures frame pacing, not the vsync period"
		}
		notes := traceQueryTypedKVNotes([][2]string{
			{"vsync_generator_census_caliber", census.Caliber},
			{"vsync_generator_census_events", traceQueryTypedCount(t.EventCount)},
			{"vsync_generator_census_trace_marks", traceQueryTypedCount(t.TraceMarkCount)},
			{"vsync_generator_census_woken", traceQueryTypedCount(t.WokenCount)},
			{"vsync_generator_census_period_prints", traceQueryTypedCount(t.PeriodPrintRows)},
			{"vsync_generator_census_period_ns", strings.Join(periodNsList, ",")},
			{"vsync_generator_census_refresh_rate", refreshRate},
			{"vsync_generator_census_identified_by", t.IdentifiedBy},
			{"vsync_generator_census_first_ts", traceQueryTimestampValue(t.FirstTs)},
			{"vsync_generator_census_last_ts", traceQueryTimestampValue(t.LastTs)},
		})
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#vsync_generator_census:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span: types.ObservationSpan{
				LineStart: t.FirstLine,
				LineEnd:   t.LastLine,
				StartTs:   t.FirstTs,
				EndTs:     t.LastTs,
			},
			ClaimKey:    "vsync_generator_census:" + thread,
			Subject:     thread,
			Predicate:   "vsync_generator_census",
			Object:      "vsync_generator",
			Value:       value,
			Summary:     summary,
			RichNotes:   notes,
			SupportRefs: traceQueryObservationSupportRefs(ref, t.FirstLine, t.LastLine),
			ObservedAt:  at,
			Confidence:  0.85,
		})
	}
	return out
}

func traceQueryTypedWindowStatsObservations(stats tracequery.WindowStats, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	var out []types.ObservationRecord

	out = append(out, traceQueryTypedThreadDurationObservations(stats.TopRunning, stats.Window, ref, scope, at, "top_running", "running_time", "running", "ranked selected-window running bucket (not a complete subject total)", 0.70)...)
	out = append(out, traceQueryTypedThreadDurationObservations(stats.RunnableTop, stats.Window, ref, scope, at, "top_runnable", "runnable_wait", "runnable", "ranked selected-window runnable bucket (not a complete subject total)", 0.75)...)
	out = append(out, traceQueryTypedThreadDurationObservations(stats.SleepTop, stats.Window, ref, scope, at, "top_sleep", "sleep_wait", "sleep", "ranked selected-window sleep bucket (not a complete subject total)", 0.76)...)
	out = append(out, traceQueryTypedThreadDurationObservations(stats.DStateTop, stats.Window, ref, scope, at, "top_d_state", "d_state_or_io_wait", "d_state", "ranked selected-window "+TraceStateNonIODStateWord(false)+" bucket (not a complete subject total)", 0.80)...)
	out = append(out, traceQueryTypedThreadDurationObservations(stats.IOWaitTop, stats.Window, ref, scope, at, "top_io_wait", "io_wait", "io_wait", "ranked selected-window IO-wait bucket (not a complete subject total)", 0.82)...)
	// 件1 census 根修 (2026-07-13): the pid-keyed blocked_reason census —
	// per-caller 符号×count×Σms off the FULL accumulator — reaches the
	// ledger so the model evidence feed never re-derives it from truncated
	// display faces (复核实锤: top-8 view + blob preview truncation).
	out = append(out, traceQueryTypedBlockedReasonCensusObservations(stats, ref, scope, at)...)
	// The exact endpoint pairs and their two non-additive latency calibers are
	// finite principal facts when the analyzer requests io_latency. Publishing
	// them here keeps the ledger lossless; request-scoped projection decides
	// whether they enter the model prompt.
	out = append(out, traceQueryTypedIOLatencyObservations(stats, ref, scope, at)...)
	// SA-F2 (DISPATCH-IND 批4, 2026-07-14): the window_population generator
	// census — the generator-side account (thread + authoritative period
	// print) reaches the ledger so the answer never re-derives a "period"
	// from consumer callback spacing (tieba 124.14ms witness).
	out = append(out, traceQueryTypedVsyncGeneratorCensusObservations(stats.VsyncGeneratorCensus, ref, scope, at)...)
	// RN-1 (§7.9): significant runnable starvation gets its same-window
	// occupier attribution published as a ledger observation — without it the
	// customer's runnable-dominant report (FFRT runnable 2528ms of a 3000ms
	// window) had no mechanism explanation at all.
	out = append(out, traceQueryTypedRunnableOccupancyObservations(stats, ref, scope, at)...)
	// TWODIM-2: publish the already-computed process CPU occupancy as a typed
	// cpu·ms side channel. It remains resource context, never a causal/rank
	// row, and is rendered separately from wall-clock critical-path values.
	out = append(out, traceQueryTypedCPUOccupancyProcessObservations(stats, ref, scope, at)...)

	for i, load := range stats.ThreadCPULoad {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(traceThreadLabel(load.Thread)) == "" {
			continue
		}
		total := load.RunningMs + load.RunnableWaitMs
		cpuValue := "unknown"
		if load.CPU >= 0 {
			cpuValue = strconv.Itoa(load.CPU)
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#thread_cpu_load:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: load.LineStart, LineEnd: load.LineEnd},
			ClaimKey:        "thread_cpu_load:" + traceThreadLabel(load.Thread),
			Subject:         traceThreadLabel(load.Thread),
			Predicate:       "thread_cpu_load",
			Object:          tracequery.ThreadCPULoadValueObject,
			Value:           traceQueryObservationMSValue(total),
			Unit:            "ms",
			Summary:         traceQueryTypedThreadCPULoadSummary(load),
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"thread", traceThreadLabel(load.Thread)},
				{types.TraceNoteKeyRunning, traceQueryObservationMSValue(load.RunningMs)},
				{types.TraceNoteKeyThreadCPULoadRunningScope, traceThreadCPULoadRunningScope(load)},
				{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(load.RunnableWaitMs)},
				{types.TraceNoteKeyThreadCPULoadRunnableScope, traceThreadCPULoadRunnableScope(load)},
				{"high_prio_running", traceQueryObservationMSValue(load.HighPriorityRunningMs)},
				{"system_or_kernel_running", traceQueryObservationMSValue(load.SystemOrKernelRunningMs)},
				{types.TraceNoteKeyThreadCPULoadValueScope, traceThreadCPULoadValueScope(load)},
				{"cpu", cpuValue},
				{types.TraceNoteKeyThreadCPULoadCPUScope, traceThreadCPULoadCPUScope(load)},
				{"core_class", load.CoreClass},
				{"freq", traceQueryTypedInt64(load.Frequency)},
				{"priority", traceQueryPriorityPair(load.Priority, load.PriorityClass)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, load.LineStart, load.LineEnd),
			ObservedAt:  at,
			Confidence:  0.72,
		})
	}

	for i, constraint := range stats.CPUConstraints {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(constraint.Summary) == "" && len(constraint.AllowedCPUs) == 0 && strings.TrimSpace(constraint.CPUSet) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#cpu_constraint:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: constraint.LineStart, LineEnd: constraint.LineEnd, StartTs: constraint.StartTs, EndTs: constraint.EndTs},
			ClaimKey:        "cpu_constraint:" + traceThreadLabel(constraint.Thread),
			Subject:         traceThreadLabel(constraint.Thread),
			Predicate:       "cpu_constraint",
			Object:          firstNonEmptyTraceString(constraint.CPUSet, traceIntList(constraint.AllowedCPUs), constraint.Kind),
			Value:           traceQueryObservationMSValue(constraint.RunnableWaitMs),
			Unit:            "ms",
			Summary:         traceQueryTypedCPUConstraintSummary(constraint),
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"thread", traceThreadLabel(constraint.Thread)},
				{"kind", constraint.Kind},
				{"allowed_cpus", traceIntList(constraint.AllowedCPUs)},
				{"allowed_cpus_authority", constraint.AllowedCPUsAuthority},
				{"restriction_proof", constraint.RestrictionProof},
				{"excluded_trace_cpus", traceIntList(constraint.ExcludedCPUs)},
				{"excluded_cpu_idle", traceQueryObservationMSValue(constraint.ExcludedCPUIdleMs)},
				{"allowed_core_classes", strings.Join(constraint.AllowedCoreClasses, ",")},
				{"cpuset", constraint.CPUSet},
				{"policy", constraint.Policy},
				{"observed_cpu", traceKnownCPU(constraint.ObservedCPUKnown, constraint.ObservedCPU)},
				{"observed_core_class", constraint.ObservedCoreClass},
				{"migrations", traceQueryTypedCount(constraint.MigrationCount)},
				{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(constraint.RunnableWaitMs)},
				{"restricted_runnable", traceQueryObservationMSValue(constraint.RestrictedRunnableWaitMs)},
				{"constraint_epoch_total", traceQueryTypedCount(constraint.EpochTotal)},
				{"constraint_epoch_emitted", traceQueryTypedCount(constraint.EpochEmitted)},
				{"constraint_epoch_status", traceCPUConstraintEpochStatus(constraint)},
				{"constraint_epoch_roster", tracequery.CPUConstraintEpochDigest(constraint.Epochs, constraint.EpochTotal)},
				{"other_cpu_idle", traceQueryObservationMSValue(constraint.OtherCPUIdleMs)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, constraint.LineStart, constraint.LineEnd),
			ObservedAt:  at,
			Confidence:  0.72,
		})
	}

	for i, ctx := range stats.RunnableContext {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(ctx.Summary) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#runnable_context:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: ctx.LineStart, LineEnd: ctx.LineEnd},
			ClaimKey:        "runnable_context:" + traceThreadLabel(ctx.Thread),
			Subject:         traceThreadLabel(ctx.Thread),
			Predicate:       "runnable_context",
			Object:          ctx.Verdict,
			Value:           traceQueryObservationMSValue(ctx.RunnableWaitMs),
			Unit:            "ms",
			Summary:         traceQueryTypedRunnableContextSummary(ctx),
			RichNotes:       traceQueryTypedRunnableContextNotes(ctx),
			SupportRefs:     traceQueryObservationSupportRefs(ref, ctx.LineStart, ctx.LineEnd),
			ObservedAt:      at,
			Confidence:      ctx.Confidence,
		})
	}

	for i, proc := range stats.ProcessCPULoad {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(proc.Summary) == "" {
			continue
		}
		total := proc.RunningMs + proc.RunnableWaitMs
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#process_cpu_load:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: proc.LineStart, LineEnd: proc.LineEnd},
			ClaimKey:        "process_cpu_load:" + traceThreadLabel(proc.Process),
			Subject:         traceThreadLabel(proc.Process),
			Predicate:       "process_cpu_load",
			Object:          traceThreadLabel(proc.TopThread),
			Value:           traceQueryObservationMSValue(total),
			Unit:            "ms",
			Summary:         traceQueryTypedProcessCPULoadSummary(proc),
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"process", traceThreadLabel(proc.Process)},
				{"threads", traceQueryTypedCount(proc.ThreadCount)},
				{types.TraceNoteKeyRunning, traceQueryObservationMSValue(proc.RunningMs)},
				{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(proc.RunnableWaitMs)},
				{"high_prio_running", traceQueryObservationMSValue(proc.HighPriorityRunningMs)},
				{"system_or_kernel_running", traceQueryObservationMSValue(proc.SystemOrKernelRunningMs)},
				{"top_thread", traceThreadLabel(proc.TopThread)},
				{"top_thread_ms", traceQueryObservationMSValue(proc.TopThreadMs)},
				{"cpus", traceIntList(proc.CPUs)},
				{"core_classes", strings.Join(proc.CoreClasses, ",")},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, proc.LineStart, proc.LineEnd),
			ObservedAt:  at,
			Confidence:  0.66,
		})
	}

	for i, churn := range stats.StateChurn {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(churn.DominantState) == "" && strings.TrimSpace(churn.Summary) == "" {
			continue
		}
		notes := []string{}
		appendNote := func(key, value string) {
			if strings.TrimSpace(value) != "" {
				notes = append(notes, key+"="+value)
			}
		}
		appendNote(types.TraceNoteKeyDominantState, churn.DominantState)
		appendNote(types.TraceNoteKeyStateAccountKey, churn.StateAccountKey)
		if strings.HasPrefix(strings.TrimSpace(churn.Summary), "state_cluster ") {
			appendNote("coverage_mode", "state_cluster")
		}
		if churn.FragmentCount > 0 {
			appendNote(types.TraceNoteKeyFragments, strconv.Itoa(churn.FragmentCount))
		}
		if churn.StateSwitches > 0 {
			appendNote(types.TraceNoteKeySwitches, strconv.Itoa(churn.StateSwitches))
		}
		appendNote(types.TraceNoteKeyMaxSegment, traceQueryObservationMSValue(churn.MaxSegmentMs))
		appendNote(types.TraceNoteKeyP95Segment, traceQueryObservationMSValue(churn.P95SegmentMs))
		appendNote(types.TraceNoteKeyRunning, traceQueryObservationMSValue(churn.RunningMs))
		appendNote(types.TraceNoteKeyRunnable, traceQueryObservationMSValue(churn.RunnableMs))
		appendNote(types.TraceNoteKeySleep, traceQueryObservationMSValue(churn.SleepMs))
		appendNote(types.TraceNoteKeyDState, traceQueryObservationMSValue(churn.DStateMs))
		appendNote(types.TraceNoteKeyIOWait, traceQueryObservationMSValue(churn.IOWaitMs))
		if churn.RunnableCPUKnown {
			appendNote(types.TraceNoteKeyRunnableCPU, strconv.Itoa(churn.RunnableCPU))
		}
		appendNote(types.TraceNoteKeyTopCompetitor, churn.TopCompetitor)
		appendNote("top_competitor_overlap", traceQueryObservationMSValue(churn.TopCompetitorOverlapMs))
		appendNote("top_competitor_running", traceQueryObservationMSValue(churn.TopCompetitorRunningMs))
		appendNote(types.TraceNoteKeyNextStep, churn.NextStep)
		appendNote(types.TraceNoteKeyNextStepKind, churn.NextStepKind)
		if churn.TotalMs > 0 {
			notes = append(notes, fmt.Sprintf("%s=%.3fms", types.TraceNoteKeyTotal, churn.TotalMs))
		}
		// NEW-8 (账本 §7.6): state_churn rows are the metric-snapshot source —
		// publish the typed selected-window note (stats.Window = the resolved
		// q.TimeStart/TimeEnd) so the snapshot's window-basis line can render
		// the endpoints. Emitted only for a real two-sided window, same
		// semantics as every other family.
		appendNote(types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window))
		out = append(out, types.ObservationRecord{
			ID:                 fmt.Sprintf("trace_query:%s#state_churn:%d", scope, i+1),
			MeasurementSources: types.TraceSchedulerMeasurementSourcesFromDomain(churn.MeasurementDomain),
			StateAccounting:    types.CloneTraceSchedulerStateAccounts(churn.StateAccounting),
			Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:           "trace_query",
			Role:               types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy:    types.ClaimGroundingHard,
			ProvenanceLane:     types.ObservationProvenanceArtifactSpan,
			SourceRef:          ref,
			Span:               types.ObservationSpan{LineStart: churn.LineStart, LineEnd: churn.LineEnd},
			ClaimKey:           "state_churn:" + churn.DominantState,
			Subject:            traceThreadLabel(churn.Thread),
			Predicate:          "state_churn",
			Object:             churn.DominantState,
			Value:              traceQueryObservationMSValue(churn.DominantImpactMs),
			Unit:               "ms",
			Summary:            churn.Summary,
			RichNotes:          notes,
			SupportRefs:        traceQueryObservationSupportRefs(ref, churn.LineStart, churn.LineEnd),
			ObservedAt:         at,
			Confidence:         churn.Confidence,
		})
	}

	for i, step := range stats.StateDrilldownPlan {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if step.Thread.PID <= 0 || strings.TrimSpace(step.State) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			// The ID tail is the row POSITION (i+1), never the drilldown
			// ordinal — same declaration as the root_cause_rank lanes; the
			// ledger text re-parse lane mints the identical position
			// semantics (RANKDIS-EXT C8 unification, §29.104.16.1 M23).
			ID:                 fmt.Sprintf("trace_query:%s#state_drilldown:%d", scope, i+1),
			MeasurementSources: types.CloneTraceSchedulerMeasurementSources(step.MeasurementSources),
			StateAccounting:    types.TraceSchedulerStateAccounts(step.Accounting),
			Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:           "trace_query",
			Role:               types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy:    types.ClaimGroundingHard,
			ProvenanceLane:     types.ObservationProvenanceArtifactSpan,
			SourceRef:          ref,
			Span:               types.ObservationSpan{LineStart: step.LineStart, LineEnd: step.LineEnd, StartTs: step.StartTs, EndTs: step.EndTs},
			ClaimKey:           "state_drilldown:" + traceThreadLabel(step.Thread) + ":" + step.State,
			Subject:            traceThreadLabel(step.Thread),
			Predicate:          "state_drilldown",
			Object:             step.State,
			Value:              traceQueryObservationMSValue(step.ImpactMs),
			Unit:               "ms",
			Summary:            step.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				// RANKDIS-EXT A3 (§29.104.16.1 M15): the drilldown ordinal
				// rides its DEDICATED state_rank lane (display-tier registry
				// literal) — the borrowed causal `rank` key made the
				// projection compile read a state-board ordinal as a
				// root-cause board seat.
				{"state_rank", traceQueryTypedCount(step.Rank)},
				{"state", step.State},
				{types.TraceNoteKeyImpact, traceQueryObservationMSValue(step.ImpactMs)},
				// RANKDIS-M18 (§29.104.17 裁定② 2026-07-16): the ranking-only
				// composite weight (§7.30 S1) leaves the bare-impact key —
				// `rank_impact` → `rank_impact_score`, aligned with the JSON
				// tag rename (rank_impact_ms → rank_impact_score). Display-
				// tier literal, zero parsers (census), zero-compat rename.
				{"rank_impact_score", traceQueryObservationMSValue(step.RankImpactMs)},
				{types.TraceNoteKeyTotal, traceQueryObservationMSValue(step.TotalMs)},
				{types.TraceNoteKeySource, step.Source},
				{types.TraceNoteKeyRecommendedViews, strings.Join(step.RecommendedViews, ",")},
				{types.TraceNoteKeyChainRequired, strconv.FormatBool(step.ChainRequired)},
				{types.TraceNoteKeyRecursive, strconv.FormatBool(step.Recursive)},
				{"window_proportion", strconv.FormatFloat(step.WindowProportion, 'f', 4, 64)},
				{types.TraceNoteKeySignificant, strconv.FormatBool(step.Significant)},
				{types.TraceNoteKeyWindow, traceQueryWindowValue(step.StartTs, step.EndTs)},
				// The step's own `window` bounds its cumulative state records;
				// it is not a single state occurrence. The selected QUERY
				// window travels separately through the existing typed note.
				{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, step.LineStart, step.LineEnd),
			ObservedAt:  at,
			Confidence:  0.74,
		})
	}

	// INODE (§28.6): the whole-window (dev,inode) frequency groups ride their
	// own typed observation family (claimKey prefix "top_io_inode:"). Each
	// row carries the groups_total disclosure note so the typed lane stays
	// truncation-honest like the banner tail; latency notes follow the
	// wall-clock red line (max single event + per-thread within-thread sums).
	if stats.TopIOInodes != nil {
		groupsTotal := strconv.Itoa(stats.TopIOInodes.TotalGroups)
		for i, g := range stats.TopIOInodes.Groups {
			if i >= traceQueryWidthTypedFamilyRowCap() {
				break
			}
			if strings.TrimSpace(g.Inode) == "" {
				continue
			}
			out = append(out, types.ObservationRecord{
				ID:              fmt.Sprintf("trace_query:%s#top_io_inode:%d", scope, i+1),
				Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:        "trace_query",
				Role:            types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy: types.ClaimGroundingHard,
				ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
				SourceRef:       ref,
				Span:            types.ObservationSpan{LineStart: g.LineStart, LineEnd: g.LineEnd, StartTs: g.StartTs, EndTs: g.EndTs},
				ClaimKey:        "top_io_inode:" + firstNonEmptyTraceString(g.Inode, g.EntryName),
				Subject:         firstNonEmptyTraceString(g.EntryName, "inode="+g.Inode),
				Predicate:       "top_io_inode",
				Object:          g.Dev,
				Value:           traceQueryTypedCount(g.Count),
				Unit:            "events",
				Summary:         traceQueryTypedTopIOInodeSummary(g),
				RichNotes: traceQueryTypedKVNotes([][2]string{
					{"inode", g.Inode},
					{"dev", g.Dev},
					{"name", g.EntryName},
					{"count", traceQueryTypedCount(g.Count)},
					{"reads", traceQueryTypedCount(g.ReadCount)},
					{"writes", traceQueryTypedCount(g.WriteCount)},
					{"completions", traceQueryTypedCount(g.CompletionCount)},
					{"bytes", traceQueryTypedInt64(g.Bytes)},
					{"adds", traceQueryTypedCount(g.PageCacheAdds)},
					{"deletes", traceQueryTypedCount(g.PageCacheDeletes)},
					{"max_latency", traceQueryObservationMSValue(g.MaxLatencyMs)},
					{"threads", traceQueryTypedCount(g.ThreadCount)},
					{"top_threads", traceTopIOInodeThreadRoster(g.TopThreadLatencies)},
					{"groups_total", groupsTotal},
				}),
				SupportRefs: traceQueryObservationSupportRefs(ref, g.LineStart, g.LineEnd),
				ObservedAt:  at,
				Confidence:  0.74,
			})
		}
	}

	for i, file := range stats.FileIOByInode {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(file.Inode) == "" && strings.TrimSpace(file.Summary) == "" {
			continue
		}
		value := ""
		if file.Bytes > 0 {
			value = strconv.FormatInt(file.Bytes, 10)
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#file_io:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: file.LineStart, LineEnd: file.LineEnd, StartTs: file.StartTs, EndTs: file.EndTs},
			ClaimKey:        "file_io:" + firstNonEmptyTraceString(file.Inode, file.EntryName, file.Operation),
			Subject:         firstNonEmptyTraceString(file.EntryName, "inode="+file.Inode),
			Predicate:       "file_io_by_inode",
			Object:          file.Operation,
			Value:           value,
			Unit:            "bytes",
			Summary:         traceQueryTypedFileIOSummary(file),
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"inode", file.Inode},
				{"dev", file.Dev},
				{"name", file.EntryName},
				{"op", file.Operation},
				{"thread", traceThreadLabel(file.Thread)},
				{"count", traceQueryTypedCount(file.Count)},
				{"completions", traceQueryTypedCount(file.CompletionCount)},
				{"bytes", value},
				{"total_latency", traceQueryObservationMSValue(file.TotalLatencyMs)},
				{"max_latency", traceQueryObservationMSValue(file.MaxLatencyMs)},
				{"ret", traceQueryTypedInt64(file.Ret)},
				{"offsets", traceQueryTypedOffsetRange(file.MinOffset, file.MaxOffset)},
				{"example", file.Example},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, file.LineStart, file.LineEnd),
			ObservedAt:  at,
			Confidence:  0.74,
		})
	}

	for i, cache := range stats.PageCacheByInode {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(cache.Inode) == "" && strings.TrimSpace(cache.Summary) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#page_cache:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: cache.LineStart, LineEnd: cache.LineEnd, StartTs: cache.StartTs, EndTs: cache.EndTs},
			ClaimKey:        "page_cache:" + firstNonEmptyTraceString(cache.Inode, cache.Dev),
			Subject:         "inode=" + cache.Inode,
			Predicate:       "page_cache_by_inode",
			Object:          cache.Dev,
			Value:           traceQueryTypedCount(cache.Churn),
			Unit:            "events",
			Summary:         cache.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"inode", cache.Inode},
				{"dev", cache.Dev},
				{"thread", traceThreadLabel(cache.Thread)},
				{"adds", traceQueryTypedCount(cache.Adds)},
				{"deletes", traceQueryTypedCount(cache.Deletes)},
				{"churn", traceQueryTypedCount(cache.Churn)},
				{"bytes", traceQueryTypedInt64(cache.Bytes)},
				{"offsets", traceQueryTypedOffsetRange(cache.MinOffset, cache.MaxOffset)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, cache.LineStart, cache.LineEnd),
			ObservedAt:  at,
			Confidence:  0.70,
		})
	}

	for i, storage := range stats.StorageLatencyByLayer {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(storage.Layer) == "" && strings.TrimSpace(storage.Summary) == "" {
			continue
		}
		distributionNotes := traceQueryStorageDistributionNotes(storage, stats)
		threadKey := "thread"
		if storage.Layer == "block" {
			threadKey = "representative_thread"
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#storage_latency:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: storage.LineStart, LineEnd: storage.LineEnd, StartTs: storage.StartTs, EndTs: storage.EndTs},
			ClaimKey:        traceQueryStorageGroupClaim(storage),
			Subject:         storage.Layer,
			Predicate:       "storage_latency_by_layer",
			Object:          storage.Event,
			Value:           traceQueryObservationMSValue(storage.MaxLatencyMs),
			Unit:            "ms",
			Summary:         traceQueryTypedStorageLatencySummary(storage),
			RichNotes: append(distributionNotes, traceQueryTypedKVNotes([][2]string{
				{"layer", storage.Layer},
				{"event", storage.Event},
				{"dev", storage.Dev},
				{"op", storage.Operation},
				{threadKey, traceThreadLabel(storage.Thread)},
				{"count", traceQueryTypedCount(storage.Count)},
				{"paired", traceQueryTypedCount(storage.PairedCount)},
				{"unpaired_start", traceQueryTypedCount(storage.UnpairedStartCount)},
				{"unpaired_done", traceQueryTypedCount(storage.UnpairedDoneCount)},
				{"ambiguous_cohorts", traceQueryTypedCount(storage.AmbiguousCohortCount)},
				{"pairing_suppressed", traceQueryTypedCount(storage.PairingSuppressedCount)},
				{"max_latency", traceQueryObservationMSValue(storage.MaxLatencyMs)},
				{"avg_latency", traceQueryObservationMSValue(storage.AvgLatencyMs)},
				{"bytes", traceQueryTypedInt64(storage.Bytes)},
				{"example", storage.Example},
			})...),
			SupportRefs: traceQueryObservationSupportRefs(ref, storage.LineStart, storage.LineEnd),
			ObservedAt:  at,
			Confidence:  0.72,
		})
	}

	if pressure := stats.IOPressureSummary; pressure != nil &&
		(strings.TrimSpace(pressure.Signal) != "" || strings.TrimSpace(pressure.Summary) != "") {
		value := ""
		if pressure.Score > 0 {
			value = fmt.Sprintf("%.3f", pressure.Score)
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#io_pressure:1", scope),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: pressure.LineStart, LineEnd: pressure.LineEnd},
			ClaimKey:        "io_pressure:" + pressure.Signal,
			Subject:         traceThreadLabel(tracequery.ThreadRef{}),
			Predicate:       pressure.Signal,
			Object:          pressure.TopInode,
			Value:           value,
			Unit:            types.TraceObservationUnitCompositeScore,
			Summary:         traceQueryIOPressureAccountText(*pressure, "io_pressure_summary", stats.StorageLatencyByLayer),
			ValueContext:    traceQueryIOActivityValueContext(),
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeyType, "io_pressure"},
				{types.TraceNoteKeySubjectKind, tracequery.RootCauseSubjectKindAggregateMetric},
				{types.TraceNoteKeyChainRelevance, "background"},
				{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)},
				{types.TraceNoteKeyIOPressureSignal, pressure.Signal},
				{types.TraceNoteKeyIOPressureEvidenceQuality, pressure.EvidenceQuality},
				{types.TraceNoteKeyIOPressureScoreCaliber, pressure.ScoreCaliber},
				{types.TraceNoteKeyIOPressureActivityIndex, value},
				{"score_breakdown", traceQueryIOPressureScoreBreakdown(*pressure)},
				{"comparison_scope", traceQueryIOPressureComparisonScope(*pressure)},
				{"absolute_level", traceQueryIOPressureAbsoluteLevel(*pressure)},
				{types.TraceNoteKeyIOPressureBlockMaxMS, tracequery.IOActivityDurationContribution(pressure.BlockMaxLatencyMs)},
				{types.TraceNoteKeyIOPressureStorageMaxMS, tracequery.IOActivityDurationContribution(pressure.StorageMaxLatencyMs)},
				{types.TraceNoteKeyIOPressureFileBytes, fmt.Sprintf("%d", pressure.FileIOBytes)},
				{types.TraceNoteKeyIOPressureFileEvents, strconv.Itoa(pressure.FileIOEvents)},
				{types.TraceNoteKeyIOPressurePageCacheChurn, strconv.Itoa(pressure.PageCacheChurn)},
				{types.TraceNoteKeyIOPressureIOWaitBlockedCount, strconv.Itoa(pressure.IOWaitBlockedCount)},
				{types.TraceNoteKeyDState, tracequery.IOActivityDurationContribution(pressure.DStateMs)},
				{types.TraceNoteKeyIOWait, tracequery.IOActivityDurationContribution(pressure.IOWaitMs)},
				{types.TraceNoteKeyIOPressureConclusion, traceQueryIOPressureConclusion(pressure.EvidenceQuality)},
				{"top_inode", pressure.TopInode},
				{"top_dev", pressure.TopDev},
				{"top_name", pressure.TopEntryName},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, pressure.LineStart, pressure.LineEnd),
			ObservedAt:  at,
			Confidence:  0.70,
		})
	}

	for i, episode := range stats.IOBurstEpisodes {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(episode.Summary) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#io_burst_episode:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: episode.LineStart, LineEnd: episode.LineEnd, StartTs: episode.StartTs, EndTs: episode.EndTs},
			ClaimKey:        "io_burst_episode:" + firstNonEmptyTraceString(episode.DominantSignal, episode.TopInode),
			Subject:         traceThreadLabel(episode.Thread),
			Predicate:       "io_burst_episode",
			Object:          episode.TopInode,
			Value:           traceQueryObservationMSValue(episode.DurationMs),
			Unit:            "ms",
			Summary:         episode.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeyChainRelevance, episode.ChainRelevance},
				{types.TraceNoteKeyIORootCauseEligibility, episode.RootCauseEligibility},
				// SELF-ALL (§29.61.2): typed on-chain proof basis — a self-basis
				// verdict must never read as a chain-window overlap claim.
				{types.TraceNoteKeyOnChainBasis, episode.OnChainBasis},
				{"signal", episode.DominantSignal},
				{types.TraceNoteKeyDState, traceQueryObservationMSValue(episode.DStateMs)},
				{types.TraceNoteKeyIOWait, traceQueryObservationMSValue(episode.IOWaitMs)},
				{"block_max", traceQueryObservationMSValue(episode.BlockMaxLatencyMs)},
				{"storage_max", traceQueryObservationMSValue(episode.StorageMaxLatencyMs)},
				{"inode", episode.TopInode},
				{"dev", episode.TopDev},
				{"name", episode.TopEntryName},
				{"file_bytes", traceQueryTypedInt64(episode.FileIOBytes)},
				{"page_cache_churn", traceQueryTypedCount(episode.PageCacheChurn)},
				{types.TraceNoteKeyOverlap, traceQueryObservationMSValue(episode.OverlapMs)},
				{"nearest_chain_thread", traceThreadLabelOptional(episode.NearestChainThread)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, episode.LineStart, episode.LineEnd),
			ObservedAt:  at,
			Confidence:  episode.Confidence,
		})
	}

	for i, inode := range stats.BlockIOByInode {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(inode.Inode) == "" && strings.TrimSpace(inode.Summary) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#block_io_by_inode:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: inode.LineStart, LineEnd: inode.LineEnd, StartTs: inode.StartTs, EndTs: inode.EndTs},
			ClaimKey:        "block_io_by_inode:" + firstNonEmptyTraceString(inode.Inode, inode.EntryName),
			Subject:         firstNonEmptyTraceString(inode.EntryName, "inode="+inode.Inode),
			Predicate:       "block_io_by_inode",
			Object:          inode.BlockDev,
			Value:           traceQueryObservationMSValue(firstPositiveTraceFloat(inode.BlockMaxLatencyMs, inode.StorageMaxLatencyMs)),
			Unit:            "ms",
			Summary:         inode.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"inode", inode.Inode},
				{"dev", inode.Dev},
				{"name", inode.EntryName},
				{"thread", traceThreadLabel(inode.Thread)},
				{"block_dev", inode.BlockDev},
				{"op", inode.Operation},
				{"relation_status", inode.RelationStatus},
				{"file_bytes", traceQueryTypedInt64(inode.FileIOBytes)},
				{"page_cache_churn", traceQueryTypedCount(inode.PageCacheChurn)},
				{"block_max", traceQueryObservationMSValue(inode.BlockMaxLatencyMs)},
				{"storage_max", traceQueryObservationMSValue(inode.StorageMaxLatencyMs)},
				{"nearest_block_thread", traceThreadLabelOptional(inode.NearestBlockThread)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, inode.LineStart, inode.LineEnd),
			ObservedAt:  at,
			Confidence:  inode.Confidence,
		})
	}

	out = append(out, traceQueryTypedInterruptObservations("irq_activity", stats.IRQActivity, ref, scope, at)...)
	out = append(out, traceQueryTypedInterruptObservations("softirq_activity", stats.SoftIRQActivity, ref, scope, at)...)
	out = append(out, traceQueryTypedInterruptObservations("ipi_activity", stats.IPIActivity, ref, scope, at)...)
	for i, accounting := range stats.SchedStatAccounting {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(accounting.Summary) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#sched_stat_accounting:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingSoft,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: accounting.LineStart, LineEnd: accounting.LineEnd, StartTs: accounting.StartTs, EndTs: accounting.EndTs},
			ClaimKey:        "sched_stat_accounting:" + traceThreadLabel(accounting.Thread) + ":" + accounting.Kind,
			Subject:         traceThreadLabel(accounting.Thread),
			Predicate:       "sched_stat_accounting",
			Object:          accounting.Kind,
			Value:           traceQueryObservationMSValue(firstPositiveTraceFloat(accounting.TotalDelayMs, accounting.TotalRuntimeMs)),
			Unit:            "ms",
			Summary:         accounting.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"thread", traceThreadLabel(accounting.Thread)},
				{"kind", accounting.Kind},
				{"count", traceQueryTypedCount(accounting.Count)},
				{"delay", traceQueryObservationMSValue(accounting.TotalDelayMs)},
				{"max_delay", traceQueryObservationMSValue(accounting.MaxDelayMs)},
				{"runtime", traceQueryObservationMSValue(accounting.TotalRuntimeMs)},
				{"max_runtime", traceQueryObservationMSValue(accounting.MaxRuntimeMs)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, accounting.LineStart, accounting.LineEnd),
			ObservedAt:  at,
			Confidence:  0.54,
		})
	}
	for i, work := range stats.WorkqueueActivity {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(work.Summary) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#workqueue_activity:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingSoft,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: work.LineStart, LineEnd: work.LineEnd, StartTs: work.StartTs, EndTs: work.EndTs},
			ClaimKey:        "workqueue_activity:" + firstNonEmptyTraceString(work.Function, work.Work),
			Subject:         traceThreadLabel(work.Thread),
			Predicate:       "workqueue_activity",
			Object:          firstNonEmptyTraceString(work.Function, work.Work),
			Value:           traceQueryObservationMSValue(work.DurationMs),
			Unit:            "ms",
			Summary:         work.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"work", work.Work},
				{"function", work.Function},
				{"count", traceQueryTypedCount(work.Count)},
				{"paired", traceQueryTypedCount(work.PairedCount)},
				{"unpaired_start", traceQueryTypedCount(work.UnpairedStartCount)},
				{"unpaired_done", traceQueryTypedCount(work.UnpairedDoneCount)},
				{"ambiguous_cohorts", traceQueryTypedCount(work.AmbiguousCohortCount)},
				{"pairing_suppressed", traceQueryTypedCount(work.PairingSuppressedCount)},
				{"max", traceQueryObservationMSValue(work.MaxLatencyMs)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, work.LineStart, work.LineEnd),
			ObservedAt:  at,
			Confidence:  0.64,
		})
	}
	for i, fence := range stats.DMAFenceActivity {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(fence.Summary) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#dma_fence_activity:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingSoft,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: fence.LineStart, LineEnd: fence.LineEnd, StartTs: fence.StartTs, EndTs: fence.EndTs},
			ClaimKey:        "dma_fence_activity:" + firstNonEmptyTraceString(fence.Timeline, fence.Driver, fence.Seqno),
			Subject:         traceThreadLabel(fence.Thread),
			Predicate:       "dma_fence_activity",
			Object:          firstNonEmptyTraceString(fence.Timeline, fence.Driver, fence.Seqno),
			Value:           traceQueryObservationMSValue(fence.WaitMs),
			Unit:            "ms",
			Summary:         fence.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"driver", fence.Driver},
				{"timeline", fence.Timeline},
				{"context", fence.Context},
				{"seqno", fence.Seqno},
				{"count", traceQueryTypedCount(fence.Count)},
				{"paired", traceQueryTypedCount(fence.PairedCount)},
				{"unpaired_start", traceQueryTypedCount(fence.UnpairedStartCount)},
				{"unpaired_done", traceQueryTypedCount(fence.UnpairedDoneCount)},
				{"ambiguous_cohorts", traceQueryTypedCount(fence.AmbiguousCohortCount)},
				{"pairing_suppressed", traceQueryTypedCount(fence.PairingSuppressedCount)},
				{"max", traceQueryObservationMSValue(fence.MaxWaitMs)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, fence.LineStart, fence.LineEnd),
			ObservedAt:  at,
			Confidence:  0.64,
		})
	}
	if supply := stats.SupplyPressureSummary; supply != nil && strings.TrimSpace(supply.Summary) != "" {
		value, unit := "", ""
		if supply.CPUPressureMs > 0 {
			value = traceQueryObservationMSValue(supply.CPUPressureMs)
			unit = "cpu·ms"
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#supply_pressure:1", scope),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: supply.LineStart, LineEnd: supply.LineEnd},
			ClaimKey:        "supply_pressure:" + supply.Signal,
			Subject:         traceThreadLabel(tracequery.ThreadRef{}),
			Predicate:       supply.Signal,
			Value:           value,
			Unit:            unit,
			Summary:         supply.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeyType, "supply_pressure"},
				{types.TraceNoteKeySubjectKind, tracequery.RootCauseSubjectKindAggregateMetric},
				{types.TraceNoteKeyChainRelevance, "background"},
				{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)},
				{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(supply.RunnableWaitMs)},
				{"high_prio", traceQueryObservationMSValue(supply.HighPriorityRunningMs)},
				{"system_or_kernel_running", traceQueryObservationMSValue(supply.SystemOrKernelRunningMs)},
				{"system_or_kernel_overlap", traceQueryObservationMSValue(supply.SystemOrKernelRunningOverlapMs)},
				{"system_or_kernel_competitors", traceQueryTypedCount(supply.SystemOrKernelCompetitorCount)},
				{"low_freq_cpus", traceIntList(supply.LowFrequencyCPUs)},
				{"clock_set_rate", traceQueryTypedCount(supply.ClockSetRateCount)},
				{"thermal", traceQueryTypedCount(supply.ThermalEventCount)},
				{"ddr", traceQueryTypedCount(supply.DDREventCount)},
				{"l3", traceQueryTypedCount(supply.L3EventCount)},
				{"throughput", traceQueryTypedCount(supply.ThroughputEventCount)},
				// CMP-9 (§7.3): typed window + normalized density for
				// downstream cross-trace comparison ("" when the window is
				// unbounded — the KV helper drops empty values, no estimate).
				{types.TraceNoteKeyWindowMS, traceQueryObservationWindowMsValue(supply.WindowMs)},
				{types.TraceNoteKeyPressureDensity, traceQueryObservationDensityValue(supply.PressureDensity)},
				// CMP-10 (§7.4) guidance: the demand-backlog aggregate is a
				// dead end on its own — point at the occupancy side.
				{types.TraceNoteKeyRecommendedViews, "window_stats"},
				{"recommended_sections", "cpu_occupancy,compute_supply_balance,process_cpu_load"},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, supply.LineStart, supply.LineEnd),
			ObservedAt:  at,
			Confidence:  0.62,
		})
	}
	// CMP-10 / adversarial review 2026-07-04 F5: the compute-supply ledger is
	// published as exactly ONE typed observation per window_stats result (the
	// scope-keyed ID rides the existing dedup channel), so the downstream
	// comparison lane can consume the supply ratio and its decomposition
	// without re-parsing the rendered stanza. Rich notes always carry the
	// full contract set (%.3f floats + %d cpu_count, never the ""-dropping
	// ms helper — a computed 0.000 low_freq_loss is retained, with the
	// producer's ValueContext method/coverage, not a measured absence). No
	// balance (unbounded window / no sched-observed CPU) publishes nothing.
	if bal := stats.ComputeSupplyBalance; bal != nil {
		// WINFLAG-1 (b): the window_stats balance Span copies the q-window
		// ts pair only when its start is determined (helper doc).
		balanceSpanStartTs, balanceSpanEndTs := traceQueryObservationWindowSpanTs(stats.Window)
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#compute_supply_balance:1", scope),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingSoft,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{StartTs: balanceSpanStartTs, EndTs: balanceSpanEndTs},
			ClaimKey:        "compute_supply_balance",
			Subject:         "compute_supply_balance",
			Predicate:       "compute_supply_balance",
			Value:           fmt.Sprintf("%.3f", bal.SupplyRatio),
			ValueContext:    traceQueryComputeSupplyValueContext(bal),
			Summary:         bal.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeySupplyRatio, fmt.Sprintf("%.3f", bal.SupplyRatio)},
				{"delivered_cpu_ms", fmt.Sprintf("%.3f", bal.DeliveredComputeMs)},
				{"low_freq_loss_cpu_ms", fmt.Sprintf("%.3f", bal.LowFrequencyLossMs)},
				{types.TraceNoteKeyIdleMismatchMS, fmt.Sprintf("%.3f", bal.IdleMismatchMs)},
				{"core_limited_cpu_ms", fmt.Sprintf("%.3f", bal.CoreLimitedMs)},
				{types.TraceNoteKeyWindowMS, fmt.Sprintf("%.3f", bal.WindowMs)},
				{"cpu_count", fmt.Sprintf("%d", bal.CPUCount)},
			}),
			ObservedAt: at,
			Confidence: 0.62,
		})
	}
	for i, category := range stats.TraceMarkCategories {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#trace_mark_category:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingSoft,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: category.LineStart, LineEnd: category.LineEnd},
			ClaimKey:        "trace_mark_category:" + firstNonEmptyTraceString(category.Category, category.Subcategory),
			Subject:         category.Category,
			Predicate:       "trace_mark_category",
			Object:          category.TopSpan,
			Value:           traceQueryObservationMSValue(category.TotalMs),
			Unit:            "ms",
			Summary:         category.Summary,
			SupportRefs:     traceQueryObservationSupportRefs(ref, category.LineStart, category.LineEnd),
			ObservedAt:      at,
			Confidence:      0.62,
		})
	}
	for i, work := range stats.AsyncFileWork {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#async_file_work:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingSoft,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: work.LineStart, LineEnd: work.LineEnd, StartTs: work.StartTs, EndTs: work.EndTs},
			ClaimKey:        "async_file_work:" + work.Name,
			Subject:         traceThreadLabel(work.Thread),
			Predicate:       "async_file_work",
			Object:          work.Name,
			Value:           traceQueryObservationMSValue(work.DurationMs),
			Unit:            "ms",
			Summary:         work.Summary,
			SupportRefs:     traceQueryObservationSupportRefs(ref, work.LineStart, work.LineEnd),
			ObservedAt:      at,
			Confidence:      0.64,
		})
	}

	out = append(out, traceQueryTypedResourceObservations("bio", stats.BIOResources, ref, scope, at)...)
	out = append(out, traceQueryTypedResourceObservations("filesystem", stats.FilesystemResources, ref, scope, at)...)
	out = append(out, traceQueryTypedResourceObservations("page_fault", stats.PageFaultResources, ref, scope, at)...)
	if stats.PerfSamples != nil {
		row := 0
		for _, cohort := range traceQueryPerfCohorts(stats.PerfSamples) {
			if cohort.WeightStatus != "exact" {
				continue
			}
			for _, hot := range cohort.TopSymbols {
				if row >= traceQueryWidthTypedFamilyRowCap() {
					break
				}
				row++
				out = append(out, types.ObservationRecord{
					ID:              fmt.Sprintf("trace_query:%s#perf_sample_top_symbol:%d", scope, row),
					Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
					Producer:        "trace_query",
					Role:            types.AnswerAggregateRoleSupportingCoverage,
					GroundingPolicy: types.ClaimGroundingHard,
					ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
					SourceRef:       ref,
					Span:            types.ObservationSpan{LineStart: hot.LineStart, LineEnd: hot.LineEnd},
					ClaimKey:        traceQueryPerfCohortClaimKey(cohort, hot),
					Subject:         firstNonEmptyTraceString(hot.Symbol, "perf_sample"),
					Predicate:       "perf_sample_top_symbol",
					Object:          hot.DSO,
					Value:           strconv.FormatInt(hot.Period, 10),
					Unit:            "sample_weight",
					Summary:         traceQueryPerfCohortDenominatorLabel(cohort) + fmt.Sprintf("perf samples symbol=%s dso=%s event=%s weight_unit=%s source=%s symbolization_status=%s sample_weight=%d samples=%d percent=%.2f%%", firstNonEmptyTraceString(hot.Symbol, "unknown"), firstNonEmptyTraceString(hot.DSO, "unknown"), firstNonEmptyTraceString(hot.Event, "unknown"), firstNonEmptyTraceString(hot.WeightUnit, "unknown"), firstNonEmptyTraceString(hot.Source, "unknown"), firstNonEmptyTraceString(hot.SymbolizationStatus, "unknown"), hot.Period, hot.SampleCount, hot.Percent),
					RichNotes: traceQueryTypedKVNotes([][2]string{
						{types.TraceNoteKeyPerfValueBasis, tracequery.PerfRecordedFieldsValueBasis},
						{"symbol", hot.Symbol},
						{types.TraceNoteKeyDSO, hot.DSO},
						{"event", hot.Event},
						{"weight_unit", hot.WeightUnit},
						{types.TraceNoteKeySource, hot.Source},
						{"symbolization_status", hot.SymbolizationStatus},
						{types.TraceNoteKeyPerfQuality, "scope=cohort," + traceQueryPerfQualityCompact(cohort.Quality)},
						{types.TraceNoteKeyPerfQualityCaveats, strings.Join(perfQualityCaveatsForTraceQuery(cohort.Quality), "; ")},
						{"sample_weight", strconv.FormatInt(hot.Period, 10)},
						{"samples", traceQueryTypedCount(hot.SampleCount)},
						{"percent", fmt.Sprintf("%.2f", hot.Percent)},
						{"threads", traceThreadLabels(hot.Threads)},
						{types.TraceNoteKeyPerfQualityScope, traceQueryPerfQualityScopeNote(cohort, ref)},
					}),
					SupportRefs: traceQueryObservationSupportRefs(ref, hot.LineStart, hot.LineEnd),
					ObservedAt:  at,
					Confidence:  0.72,
				})
			}
			if row >= traceQueryWidthTypedFamilyRowCap() {
				break
			}
		}
	}
	out = append(out, traceQueryTypedPluginObservations(stats, ref, scope, at)...)
	return out
}

func traceQueryTypedCPUOccupancyProcessObservations(
	stats tracequery.WindowStats,
	ref types.ObservationSourceRef,
	scope, at string,
) []types.ObservationRecord {
	if stats.CPUOccupancy == nil || len(stats.CPUOccupancy.TopProcesses) == 0 {
		return nil
	}
	selectedWindow := traceQuerySelectedWindowNoteValue(stats.Window)
	if selectedWindow == "" {
		return nil
	}
	var out []types.ObservationRecord
	for i, process := range stats.CPUOccupancy.TopProcesses {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		subject := traceThreadLabel(process.Process)
		if strings.TrimSpace(subject) == "" || process.RunningMs <= 0 || process.ThreadCount <= 0 {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#cpu_occupancy_process:%d", scope, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span: types.ObservationSpan{
				LineStart: process.LineStart,
				LineEnd:   process.LineEnd,
			},
			ClaimKey:  "cpu_occupancy_process:" + subject,
			Subject:   subject,
			Predicate: "cpu_occupancy_process",
			Object:    "running_cpu_time",
			Value:     traceQueryObservationMSValue(process.RunningMs),
			Unit:      "cpu·ms",
			Summary: fmt.Sprintf(
				"cpu_occupancy_process %s running=%.3fcpu·ms threads=%d top_thread=%s %.3fms cpus=%s core_classes=%s",
				subject,
				process.RunningMs,
				process.ThreadCount,
				traceThreadLabel(process.TopThread),
				process.TopThreadMs,
				traceIntList(process.CPUs),
				strings.Join(process.CoreClasses, ","),
			),
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeySelectedWindow, selectedWindow},
				{types.TraceNoteKeyCPUOccupancyThreadCount, traceQueryTypedCount(process.ThreadCount)},
				{types.TraceNoteKeyCPUOccupancyTopThread, traceThreadLabel(process.TopThread)},
				{types.TraceNoteKeyCPUOccupancyTopThreadMS, traceQueryObservationMSValue(process.TopThreadMs)},
				{types.TraceNoteKeyCPUOccupancyCPUs, traceIntList(process.CPUs)},
				{types.TraceNoteKeyCPUOccupancyCoreClasses, strings.Join(process.CoreClasses, ",")},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, process.LineStart, process.LineEnd),
			ObservedAt:  at,
			Confidence:  0.70,
		})
	}
	return out
}

func traceQueryTypedSemanticTraceSpanObservations(result tracequery.Result, stats tracequery.WindowStats, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	if len(stats.TraceSpans) == 0 {
		return nil
	}
	chain := traceQueryResultWakeupChain(result)
	// RCM §24.10/§24.12 (2026-07-08): the observation channel consumes the
	// SAME family fold as the rank minting loop (tracequery.
	// FoldSemanticSpanFamilies — one function, two consumers), so a
	// multi-span same-thread family publishes ONE record whose Value is the
	// family's window-projection total. A family of one keeps the pre-RCM
	// per-span record byte-identically (退化不变体).
	// Own-work pricing: the one shared entry folds the complete classified
	// inventory of the stats run, so a record's total and member count never
	// depend on how many members the window-stats listing shows.
	families := tracequery.SemanticSpanFamiliesForStats(chain, &stats)
	out := make([]types.ObservationRecord, 0, minInt(len(families), traceQueryWidthTypedFamilyRowCap()))
	ordinal := 0
	// RCM-2 复核 F-4 (2026-07-08): the channel's background-comprehensive-
	// board position. Counting mirrors the rank lane's discipline (DCS §23.1:
	// the POSITION counts every published non-on-chain row; the FIELD is
	// stamped narrowly) — here every emitted non-on-chain record counts, and
	// the field lands on multi-member FAMILY records only (single-span
	// records stay byte-identical, 单员族逐字退化 pin). Without this note the
	// ✦ observation row's BackgroundRank was unmintable in production and the
	// 行2 背景榜位#N seat could never render.
	backgroundPos := 0
	for _, fam := range families {
		if ordinal >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		// A one-member own-work family split between a wait and own work is
		// rendered as a family record: its value is not the member's duration.
		_, _, ownWorkSplit := fam.OwnWorkSplit()
		if len(fam.Members) > 1 || ownWorkSplit {
			ordinal++
			backgroundRank := 0
			if !fam.OnChain {
				backgroundPos++
				backgroundRank = backgroundPos
			}
			out = append(out, traceQuerySemanticSpanFamilyObservation(fam, chain, stats, ref, scope, at, ordinal, backgroundRank))
			continue
		}
		span := fam.Members[0]
		semanticClass := strings.TrimSpace(span.SemanticClass)
		if semanticClass == "" || span.DurationMs <= 0 {
			continue
		}
		ordinal++
		// 审计复核 R1 (§29.25 处置委托 + §29.26 待主会话落账, 2026-07-10):
		// the single-member record derives lane/depth/overlap from the SAME
		// family fold the rank mint prices (fam.OnChain/fam.ProjectedImpactMs
		// — semanticTraceSpanChainIntersectionProjection, computed for
		// single-member families too), so the observation's overlap note and
		// the rank row's published EffectiveImpactMs are ONE value source.
		// The retired traceQuerySemanticTraceSpanContext lane took the best
		// SINGLE chain-window overlap (max): a span crossing several disjoint
		// same-thread chain windows published overlap=3.000 beside the
		// engine's cross-window intersection union 5.500 — the typed twin
		// mirror then failed structurally, the ✦/➊ twin seats returned, and
		// the detail cell surfaced a value the engine never published.
		ctx := traceQuerySemanticSpanFamilyFoldContext(fam, span, chain)
		ownWorkAccount, ownWorkAccountPart := fam.OwnWorkAccount()
		if ctx.chainRelevance != "on_chain" {
			// F-4 counting: single-span records hold a board position (they
			// compete on the same board) but carry no stamped field.
			backgroundPos++
		}
		notes := traceQueryTypedKVNotes([][2]string{
			{types.TraceNoteKeySpanName, span.Name},
			{types.TraceNoteKeySpanKind, firstNonEmptyTraceString(span.Kind, "sync")},
			{types.TraceNoteKeySpanCategory, span.Category},
			{types.TraceNoteKeySpanSubcategory, span.Subcategory},
			{types.TraceNoteKeySemanticClass, semanticClass},
			{types.TraceNoteKeyChainRelevance, ctx.chainRelevance},
			{types.TraceNoteKeyCausality, ctx.causality},
			// SELF-SEM (§29.61.1): single-member records carry the family
			// fold's typed proof basis verbatim (zero-dropped otherwise).
			{types.TraceNoteKeyOnChainBasis, fam.OnChainBasis},
			// CROWNSEM-1: credentialed (host-edge / interval) semantic rows
			// publish their PRICED effective on an explicit typed lane.
			{types.TraceNoteKeyEffectiveImpactMS, traceQuerySemanticCredentialedEffectiveNote(fam)},
			// R3-IMPL (§29.88.1): the host-edge credential pair (zero-dropped
			// on every other lane; the 行2 边锚定 sentence's µs inputs).
			{types.TraceNoteKeyHostWakeupEdgeAnchorTs, traceQueryTypedPositiveTimestamp(fam.EdgeAnchorBoundaryTs)},
			{types.TraceNoteKeyHostWakeupEdgeAnchorVia, fam.EdgeAnchorVia},
			{types.TraceNoteKeyChainDepth, traceQueryTypedCount(ctx.chainDepth)},
			{types.TraceNoteKeyProjectedImpact, traceQueryObservationMSValue(ctx.rawRelationMs)},
			{types.TraceNoteKeyOverlap, traceQueryObservationMSValue(ctx.overlapMs)},
			{types.TraceNoteKeyWindow, traceQueryWindowValue(span.StartTs, span.EndTs)},
			// DCS E5 producer half (ledger §23 H2, cmp_01 E2 witness "83% 对
			// 锚窗", 2026-07-08): the row's typed SOURCE-window identity — the
			// window_stats query window these spans were computed over. The
			// display's window-share % must divide by THIS window, never by a
			// different anchor window the row happens to be rendered under.
			// Same key+format as the CWD-2 rank-row identity; the anchor
			// family whitelist does not admit trace_semantic_span rows, so
			// this can never re-anchor a projection.
			{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)},
			// DCS E4: a boundary-straddling span publishes its window-clipped
			// duration as the Value; the physical B/E extent rides the
			// registered dual-basis actual_* keys (absent when not clipped).
			{types.TraceNoteKeyActualImpactMS, traceQueryObservationMSValue(span.ActualDurationMs)},
			{types.TraceNoteKeyActualWindow, traceQueryWindowValue(span.ActualStartTs, span.ActualEndTs)},
		})
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#trace_semantic_span:%d", scope, ordinal),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span: types.ObservationSpan{
				LineStart: span.StartLine,
				LineEnd:   span.EndLine,
				StartTs:   span.StartTs,
				EndTs:     span.EndTs,
			},
			ClaimKey:    "trace_semantic_span:" + traceQueryShaderOutcomeQualifiedClass(semanticClass, span.Subcategory),
			Subject:     traceThreadLabel(span.Thread),
			Predicate:   "trace_semantic_span",
			Object:      semanticClass,
			Value:       traceQueryObservationMSValue(span.DurationMs),
			Unit:        "ms",
			Summary:     traceQuerySemanticTraceSpanSummary(span, ctx),
			RichNotes:   notes,
			SupportRefs: traceQueryObservationSupportRefs(ref, span.StartLine, span.EndLine),
			ObservedAt:  at,
			Confidence:  traceQuerySemanticTraceSpanConfidence(ctx.chainRelevance),

			// HMC377 R-377-11 ③: the record of one part of an own-work
			// account carries the account identity of the rows it records.
			TraceOwnWorkAccount: traceQueryOwnWorkAccountRef(ownWorkAccount, ownWorkAccountPart),
		})
	}
	return out
}

// traceQueryOwnWorkAccountRef is the record carrier of an engine own-work
// account identity (HMC377 R-377-11 ③); nil outside every account.
func traceQueryOwnWorkAccountRef(account, part string) *types.TraceOwnWorkAccountRef {
	if types.TraceOwnWorkAccountFact(account, part) == "" {
		return nil
	}
	return &types.TraceOwnWorkAccountRef{Account: account, Part: part}
}

// traceQuerySemanticSpanFamilyObservation renders the ONE typed record of a
// multi-member semantic span family (RCM §24.10/§24.12): Value = the family's
// complete selected-window member union (lossless observation), while an
// on-chain family's projected_impact/overlap notes carry the narrower exact
// member∩chain union that alone participates in causal ranking. Span = the
// member envelope (CMP-A precedent:
// Span is the member-impact envelope, never the window — the row's window
// identity stays on the selected_window note, DCS E5 lane unchanged), and the
// member accounting rides the member_* typed keys. The chain lane is the FOLD
// lane verbatim (two consumers, one 道别 predicate) — the record can never
// publish a lane the rank row disagrees with; a non-chain family degrades to
// adjacent/background by envelope-vs-chain-window overlap exactly like the
// single-span context tail.
// traceQueryShaderOutcomeQualifiedClass — SHADERCACHE-1 word face: the class
// token wears the PROVEN cache outcome so the two shader families are never
// byte-similar duplicate rows on the observation channel (the value red line
// 「never sum cache_hit and cache_miss into one shader claim」 needs the split
// visible on every face the model reads).
func traceQueryShaderOutcomeQualifiedClass(class, subcategory string) string {
	if strings.HasPrefix(strings.TrimSpace(subcategory), "shader_cache_") {
		return class + "(" + strings.TrimPrefix(strings.TrimSpace(subcategory), "shader_") + ")"
	}
	return class
}

func traceQuerySemanticSpanFamilyObservation(fam tracequery.SemanticSpanFamily, chain *tracequery.ChainResult, stats tracequery.WindowStats, ref types.ObservationSourceRef, scope, at string, ordinal, backgroundRank int) types.ObservationRecord {
	rep := fam.Members[0]
	ownWorkAccount, ownWorkAccountPart := fam.OwnWorkAccount()
	relevance, causality := "", ""
	chainDepth := 0
	if fam.OnChain && fam.OnChainBasis == tracequery.RootCauseOnChainBasisSelfDeterministicSpan {
		// SELF-SEM (§29.61.1): the self-basis family speaks the honest
		// causality token — on-chain channel membership without any
		// wakeup-edge claim (projected_impact/overlap notes stay absent by
		// construction: there is no chain intersection to publish).
		relevance, causality = "on_chain", tracequery.RootCauseCausalitySelfDeterministic
	} else if fam.OnChain {
		relevance, causality, chainDepth = "on_chain", "on_wakeup_chain", fam.ChainDepth
	} else if chain != nil && (len(chain.Nodes) > 0 || len(chain.CausalImpacts) > 0 || len(chain.Edges) > 0) {
		if traceQueryWindowOverlapMS(fam.StartTs, fam.EndTs, chain.Window.StartTs, chain.Window.EndTs) > 0 {
			relevance, causality = "adjacent", "adjacent_to_wakeup_chain"
		} else {
			relevance, causality = "background", "background"
		}
	}
	memberSum := ""
	if fam.TotalMs < fam.SumMs {
		memberSum = traceQueryObservationMSValue(fam.SumMs)
	}
	edgeBasis := fam.OnChain && fam.OnChainBasis == tracequery.RootCauseOnChainBasisHostWakeupEdge
	intervalRelationBasis := fam.OnChain && fam.OnChainBasis == tracequery.RootCauseOnChainBasisSemanticChainIntervalRelation
	projectedImpact, overlap := "", ""
	if fam.OnChain {
		projectedImpact = traceQueryObservationMSValue(fam.ProjectedImpactMs)
		if !edgeBasis {
			// R3-IMPL: the edge lane's participation is a pre-edge share,
			// never a chain-window overlap claim (不伪造重叠).
			overlap = projectedImpact
		}
	}
	notes := traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeySpanName, rep.Name},
		{types.TraceNoteKeySpanKind, firstNonEmptyTraceString(rep.Kind, "sync")},
		{types.TraceNoteKeySpanCategory, rep.Category},
		{types.TraceNoteKeySpanSubcategory, rep.Subcategory},
		{types.TraceNoteKeySemanticClass, fam.SemanticClass},
		{types.TraceNoteKeyChainRelevance, relevance},
		{types.TraceNoteKeyCausality, causality},
		// SELF-SEM (§29.61.1): the typed proof basis rides the family record
		// too (zero-dropped on overlap/off-chain families).
		{types.TraceNoteKeyOnChainBasis, fam.OnChainBasis},
		{types.TraceNoteKeyEffectiveImpactMS, traceQuerySemanticCredentialedEffectiveNote(fam)},
		// R3-IMPL (§29.88.1): the host-edge credential pair (zero-dropped on
		// every other lane).
		{types.TraceNoteKeyHostWakeupEdgeAnchorTs, traceQueryTypedPositiveTimestamp(fam.EdgeAnchorBoundaryTs)},
		{types.TraceNoteKeyHostWakeupEdgeAnchorVia, fam.EdgeAnchorVia},
		{types.TraceNoteKeyChainDepth, traceQueryTypedCount(chainDepth)},
		{types.TraceNoteKeyProjectedImpact, projectedImpact},
		{types.TraceNoteKeyOverlap, overlap},
		// RCM-2 复核 F-4 (2026-07-08): the family's seat on the channel's
		// background comprehensive board (registered key, DCS §23.1 lane) —
		// the display 行2 背景榜位#N consumer. 0 (on-chain families) drops the
		// note (typed-count discipline; absence never guesses a seat).
		{types.TraceNoteKeyBackgroundRank, traceQueryTypedCount(backgroundRank)},
		{types.TraceNoteKeyWindow, traceQueryWindowValue(fam.StartTs, fam.EndTs)},
		// DCS E5 producer half — unchanged at family grain: the source-window
		// identity of the stats run every member came from.
		{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(stats.Window)},
		// RCM family accounting (isolated member_* lane; see the rank-notes
		// emission for the caliber/roster wire rules).
		{types.TraceNoteKeyMemberCount, traceQueryTypedCount(len(fam.Members))},
		{types.TraceNoteKeyMemberMaxMS, traceQueryObservationMSValue(fam.MaxMs)},
		{types.TraceNoteKeyMemberMinMS, traceQueryObservationMSValue(fam.MinMs)},
		{types.TraceNoteKeyMemberSumMS, memberSum},
		{types.TraceNoteKeyMemberFoldCaliber, fam.FoldCaliber},
		{types.TraceNoteKeyMemberRoster, strings.Join(fam.MemberRosterEntries(), " | ")},
		// HMC377 own-work pricing: typed roster incompleteness ("" when every
		// member is listed — zero-dropped).
		{types.TraceNoteKeyMemberNotListed, traceQueryTypedCount(fam.MemberNotListedCount())},
		// XLANE-2 件1: complete typed member line ranges (all-or-nothing at the
		// engine renderer; empty joins to "" and the note zero-drops).
		{types.TraceNoteKeyMemberLineRanges, strings.Join(fam.MemberLineRangeEntries(), "|")},
		// SPANTOP-1 件1 (§29.131): complete typed per-member wall-clock list
		// (same order/discipline; empty joins to "" and the note zero-drops).
		{types.TraceNoteKeyMemberWallMS, strings.Join(fam.MemberWallMsEntries(), "|")},
		// DCS E4 dual basis at family grain (absent when nothing clipped).
		{types.TraceNoteKeyActualImpactMS, traceQueryObservationMSValue(fam.ActualTotalMs)},
		{types.TraceNoteKeyActualWindow, traceQueryWindowValue(fam.ActualStartTs, fam.ActualEndTs)},
	})
	var summary string
	if ownWorkMs, waitMs, split := fam.OwnWorkSplit(); split && fam.OnChain && fam.OnChainBasis == tracequery.RootCauseOnChainBasisSelfDeterministicSpan {
		summary = fmt.Sprintf("semantic trace span family class=%s x%d on the analysis target's own thread, complete selected-window union=%.3fms (largest %q %.3fms), of which %.3fms the thread spent waiting on its dependency chain (published by the wait record of the same spans) and own work=%.3fms; deterministic self work counted on-chain without any wakeup-edge claim",
			traceQueryShaderOutcomeQualifiedClass(fam.SemanticClass, rep.Subcategory), len(fam.Members), fam.TotalMs, rep.Name, fam.MaxMs, waitMs, ownWorkMs)
	} else if fam.OnChain && fam.OnChainBasis == tracequery.RootCauseOnChainBasisSelfDeterministicSpan {
		summary = fmt.Sprintf("semantic trace span family class=%s x%d on the analysis target's own thread, complete selected-window union=%.3fms (largest %q %.3fms); deterministic self work counted on-chain without any wakeup-edge claim",
			traceQueryShaderOutcomeQualifiedClass(fam.SemanticClass, rep.Subcategory), len(fam.Members), fam.TotalMs, rep.Name, fam.MaxMs)
	} else if edgeBasis {
		// R3-IMPL (§29.88.1) / CROWNSEM-1 (§40.28 ①) bounded by HMC377 E2
		// (owner ruling 2026-11-18): the share inside the target's waits that
		// the host's own wakeup ended is the priced value — never an
		// "intersection" claim on a lane that holds no chain-window overlap.
		summary = fmt.Sprintf("semantic trace span family class=%s x%d complete selected-window union=%.3fms (largest %q %.3fms); share inside the analysis target's waits that the host's own wakeup ended=%.3fms priced on-chain (the rest is supporting context; semantic completion mechanism unproven — disclosure only; effective_impact=%.3fms)",
			traceQueryShaderOutcomeQualifiedClass(fam.SemanticClass, rep.Subcategory), len(fam.Members), fam.TotalMs, rep.Name, fam.MaxMs, fam.ProjectedImpactMs, fam.ProjectedImpactMs)
	} else if intervalRelationBasis {
		summary = fmt.Sprintf("semantic trace span family class=%s x%d complete selected-window union=%.3fms (largest %q %.3fms); exact typed-chain interval overlap=%.3fms; interval-proven credential priced on-chain per R4, semantic completion mechanism unproven — disclosure only; effective_impact=%.3fms",
			traceQueryShaderOutcomeQualifiedClass(fam.SemanticClass, rep.Subcategory), len(fam.Members), fam.TotalMs, rep.Name, fam.MaxMs, fam.ProjectedImpactMs, fam.ProjectedImpactMs)
	} else if fam.OnChain {
		summary = fmt.Sprintf("semantic trace span family class=%s x%d complete selected-window union=%.3fms (largest %q %.3fms); exact target-self interval participation=%.3fms",
			traceQueryShaderOutcomeQualifiedClass(fam.SemanticClass, rep.Subcategory), len(fam.Members), fam.TotalMs, rep.Name, fam.MaxMs, fam.ProjectedImpactMs)
	} else {
		summary = fmt.Sprintf("semantic trace span family class=%s x%d same-thread span(s) totalled %.3fms (largest %q %.3fms)", traceQueryShaderOutcomeQualifiedClass(fam.SemanticClass, rep.Subcategory), len(fam.Members), fam.TotalMs, rep.Name, fam.MaxMs)
	}
	if relevance != "" {
		summary += "; chain_relevance=" + relevance
	}
	summary += "; fold_caliber=" + fam.FoldCaliber
	if fam.TotalMs < fam.SumMs {
		summary += fmt.Sprintf("; interval_union=%.3fms < member_sum=%.3fms (overlapping same-thread segments deduplicated)", fam.TotalMs, fam.SumMs)
	}
	var supportRefs []string
	for i, member := range fam.Members {
		if i >= 8 {
			break
		}
		supportRefs = append(supportRefs, traceQueryObservationSupportRefs(ref, member.StartLine, member.EndLine)...)
	}
	return types.ObservationRecord{
		ID:              fmt.Sprintf("trace_query:%s#trace_semantic_span:%d", scope, ordinal),
		Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard,
		ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span: types.ObservationSpan{
			LineStart: fam.StartLine,
			LineEnd:   fam.EndLine,
			StartTs:   fam.StartTs,
			EndTs:     fam.EndTs,
		},
		ClaimKey:    "trace_semantic_span:" + traceQueryShaderOutcomeQualifiedClass(fam.SemanticClass, rep.Subcategory),
		Subject:     traceThreadLabel(fam.Thread),
		Predicate:   "trace_semantic_span",
		Object:      fam.SemanticClass,
		Value:       traceQueryObservationMSValue(fam.TotalMs),
		Unit:        "ms",
		Summary:     summary,
		RichNotes:   notes,
		SupportRefs: supportRefs,
		ObservedAt:  at,
		Confidence:  traceQuerySemanticTraceSpanConfidence(relevance),

		// HMC377 R-377-11 ③: the record of one part of an own-work account
		// carries the account identity of the rows it records.
		TraceOwnWorkAccount: traceQueryOwnWorkAccountRef(ownWorkAccount, ownWorkAccountPart),
	}
}

type traceQuerySemanticSpanContext struct {
	chainRelevance string
	causality      string
	chainDepth     int
	overlapMs      float64
	rawRelationMs  float64
	onChainBasis   string
}

// traceQuerySemanticCredentialedEffectiveNote (CROWNSEM-1, §40.28 ①,
// restoring R3/R4): a host-edge or interval-credentialed semantic family
// publishes its PRICED effective (the pre-edge share / exact intersection)
// on an explicit typed lane so no consumer infers it from raw occupancy or
// summary prose. Zero-dropped on every other basis (their effective rides the
// rank-item lane). B829's measured-zero lane is retired.
func traceQuerySemanticCredentialedEffectiveNote(fam tracequery.SemanticSpanFamily) string {
	switch strings.TrimSpace(fam.OnChainBasis) {
	case tracequery.RootCauseOnChainBasisSemanticChainIntervalRelation,
		tracequery.RootCauseOnChainBasisHostWakeupEdge:
		// The on-chain family's participation (pre-edge share / exact
		// intersection) is its ProjectedImpactMs — the same value the rank
		// item publishes as EffectiveImpactMs (rank_family_fold).
		if fam.ProjectedImpactMs > 0 {
			return traceQueryObservationMSValue(fam.ProjectedImpactMs)
		}
		return ""
	case tracequery.RootCauseOnChainBasisSelfDeterministicSpan:
		// An own-work family split between waits and own work prices the
		// own-work share only (the rank row's EffectiveImpactMs); an unsplit
		// family keeps publishing its union as the record value.
		if ownWorkMs, _, split := fam.OwnWorkSplit(); split && ownWorkMs > 0 {
			return traceQueryObservationMSValue(ownWorkMs)
		}
		return ""
	default:
		return ""
	}
}

// traceQuerySemanticSpanFamilyFoldContext derives the single-member semantic
// observation context from the SAME family fold the rank lane consumes (审计
// 复核 R1, §29.25 处置委托 + §29.26 待主会话落账, 2026-07-10):
// fam.OnChain / fam.ProjectedImpactMs / fam.ChainDepth come from
// FoldSemanticSpanFamilies → semanticTraceSpanChainIntersectionProjection —
// the exact primitive the single-span rank mint prices participation with —
// so the overlap note mirrors the rank row's published EffectiveImpactMs by
// construction (one 道别 predicate, one value source, two consumers; the
// divergent best-single-window traceQuerySemanticTraceSpanContext lane is
// retired from this producer). The off-chain tail mirrors the family record's
// derivation verbatim: envelope-vs-chain-window overlap decides
// adjacent/background; no chain → no lane claim.
func traceQuerySemanticSpanFamilyFoldContext(fam tracequery.SemanticSpanFamily, span tracequery.TraceSpanSummary, chain *tracequery.ChainResult) traceQuerySemanticSpanContext {
	if fam.OnChain && fam.OnChainBasis == tracequery.RootCauseOnChainBasisSelfDeterministicSpan {
		// SELF-SEM (§29.61.1): self-basis lane — honest causality token, no
		// fabricated overlap/depth (the family carries no chain intersection).
		return traceQuerySemanticSpanContext{
			chainRelevance: "on_chain",
			causality:      tracequery.RootCauseCausalitySelfDeterministic,
		}
	}
	if fam.OnChain && fam.OnChainBasis == tracequery.RootCauseOnChainBasisHostWakeupEdge {
		// R3-IMPL (§29.88.1): host-edge lane — the honest edge token with NO
		// fabricated overlap (the pre-edge share is an edge relation, never a
		// chain-window overlap claim) and no fabricated depth.
		return traceQuerySemanticSpanContext{
			chainRelevance: "on_chain",
			causality:      "on_wakeup_chain",
			rawRelationMs:  fam.ProjectedImpactMs,
			onChainBasis:   fam.OnChainBasis,
		}
	}
	if fam.OnChain && fam.OnChainBasis == tracequery.RootCauseOnChainBasisSemanticChainIntervalRelation {
		return traceQuerySemanticSpanContext{
			chainRelevance: "on_chain",
			causality:      "on_wakeup_chain",
			chainDepth:     fam.ChainDepth,
			overlapMs:      fam.ProjectedImpactMs,
			rawRelationMs:  fam.ProjectedImpactMs,
			onChainBasis:   fam.OnChainBasis,
		}
	}
	if fam.OnChain {
		return traceQuerySemanticSpanContext{
			chainRelevance: "on_chain",
			causality:      "on_wakeup_chain",
			chainDepth:     fam.ChainDepth,
			overlapMs:      fam.ProjectedImpactMs,
		}
	}
	if chain == nil || (len(chain.Nodes) == 0 && len(chain.CausalImpacts) == 0 && len(chain.Edges) == 0) {
		return traceQuerySemanticSpanContext{}
	}
	if traceQueryWindowOverlapMS(span.StartTs, span.EndTs, chain.Window.StartTs, chain.Window.EndTs) > 0 {
		return traceQuerySemanticSpanContext{chainRelevance: "adjacent", causality: "adjacent_to_wakeup_chain"}
	}
	return traceQuerySemanticSpanContext{chainRelevance: "background", causality: "background"}
}

func traceQueryResultWakeupChain(result tracequery.Result) *tracequery.ChainResult {
	if result.WakeupChain != nil {
		return result.WakeupChain
	}
	if result.FrameRootCauseBundle != nil && result.FrameRootCauseBundle.WakeupChain != nil {
		return result.FrameRootCauseBundle.WakeupChain
	}
	return nil
}

func traceQueryFrameWaitEvidence(result tracequery.Result) *types.TraceFrameWaitEvidence {
	var wait types.TraceFrameWaitEvidence
	if diagnosis := result.FrameBlockingDiagnosis; diagnosis != nil {
		wait.Diagnosis, wait.TargetTID = diagnosis, diagnosis.Target.PID
	}
	if chain := traceQueryResultWakeupChain(result); chain != nil && chain.DependencyWait != nil {
		wait.Dependency = chain.DependencyWait
		wait.TargetTID = chain.Target.PID
	}
	if stats := result.WindowStats; stats != nil && stats.BufferWait != nil {
		wait.Buffer = stats.BufferWait
		wait.TargetTID = stats.BufferWait.WaiterTID
	}
	if wait.Dependency == nil && wait.Buffer == nil && wait.Diagnosis == nil {
		return nil
	}
	return &wait
}

func traceQuerySameThreadRef(a, b tracequery.ThreadRef) bool {
	if a.PID > 0 && b.PID > 0 {
		return a.PID == b.PID
	}
	al, bl := traceThreadLabelOptional(a), traceThreadLabelOptional(b)
	return al != "" && bl != "" && al == bl
}

func traceQueryWindowOverlapMS(aStart, aEnd, bStart, bEnd float64) float64 {
	if aEnd <= aStart || bEnd <= bStart {
		return 0
	}
	start := traceQueryMaxFloat(aStart, bStart)
	end := traceQueryMinFloat(aEnd, bEnd)
	if end <= start {
		return 0
	}
	return (end - start) * 1000
}

func traceQueryMaxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func traceQueryMinFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func traceQuerySemanticTraceSpanSummary(span tracequery.TraceSpanSummary, ctx traceQuerySemanticSpanContext) string {
	parts := []string{
		fmt.Sprintf("semantic trace span %q class=%s lasted %.3fms", span.Name, traceQueryShaderOutcomeQualifiedClass(span.SemanticClass, span.Subcategory), span.DurationMs),
	}
	if ctx.chainRelevance != "" {
		parts = append(parts, "chain_relevance="+ctx.chainRelevance)
	}
	if ctx.overlapMs > 0 {
		parts = append(parts, fmt.Sprintf("overlap=%.3fms", ctx.overlapMs))
	}
	// CROWNSEM-1 (§40.28 ①, restoring R3/R4; bounded by HMC377 E2): the
	// single-member record speaks the SAME credential rule as the family
	// summary and its own typed effective note — the share inside the wait
	// the host's wakeup ended / exact intersection IS the priced effective;
	// the mechanism stays a disclosure, never a zero.
	if ctx.onChainBasis == tracequery.RootCauseOnChainBasisHostWakeupEdge && ctx.rawRelationMs > 0 {
		parts = append(parts,
			fmt.Sprintf("inside_wait_share=%.3fms priced on-chain (the part inside the analysis target's waits that the host's own wakeup ended)", ctx.rawRelationMs),
			"semantic_completion_mechanism=unproven (disclosure only)",
			fmt.Sprintf("effective_impact=%.3fms", ctx.rawRelationMs))
	} else if ctx.onChainBasis == tracequery.RootCauseOnChainBasisSemanticChainIntervalRelation && ctx.rawRelationMs > 0 {
		parts = append(parts,
			fmt.Sprintf("chain_interval_intersection=%.3fms priced on-chain (interval-proven credential, R4)", ctx.rawRelationMs),
			"semantic_completion_mechanism=unproven (disclosure only)",
			fmt.Sprintf("effective_impact=%.3fms", ctx.rawRelationMs))
	}
	if ctx.chainDepth > 0 {
		parts = append(parts, fmt.Sprintf("chain_depth=%d", ctx.chainDepth))
	}
	return strings.Join(parts, "; ")
}

func traceQuerySemanticTraceSpanConfidence(relevance string) float64 {
	switch strings.TrimSpace(relevance) {
	case "on_chain":
		return 0.82
	case "adjacent":
		return 0.70
	case "background":
		return 0.62
	default:
		return 0.66
	}
}

func traceQueryTypedThreadDurationObservations(items []tracequery.ThreadDuration, window tracequery.TimeWindow, ref types.ObservationSourceRef, scope, at, family, predicate, state, label string, confidence float64) []types.ObservationRecord {
	var out []types.ObservationRecord
	for i, td := range items {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		thread := traceThreadLabel(td.Thread)
		if strings.TrimSpace(thread) == "" || td.DurationMs <= 0 {
			continue
		}
		// 修复轮二 件B (2026-07-13; h2 banned-word HEAD parity 实录): the
		// per-GROUP refined-D proof and the unanimous wait-object symbol ride
		// the window_stats face records themselves, so the refined 「D-state」
		// word no longer depends on a rank-family row reaching the ledger
		// (dispatch 无关化). EXISTING registered keys, engine-typed accessors
		// only; absent on any coverage gap (absence never proves) and on the
		// non-D/IO duration families.
		refined := ""
		if state == "d_state" && td.DStateAllNonIOProvenGroup() {
			refined = "true"
		}
		caller := ""
		if state == "d_state" || state == "io_wait" {
			caller = td.UnanimousCauseSymbol()
		}
		notes := traceQueryTypedKVNotes([][2]string{
			{"state", state},
			{"duration", traceQueryObservationMSValue(td.DurationMs)},
			{types.TraceNoteKeyWindow, traceQueryWindowValue(td.StartTs, td.EndTs)},
			{"cpu", traceKnownCPU(td.CPU >= 0, td.CPU)},
			{"core_class", td.CoreClass},
			{"freq", traceQueryTypedInt64(td.Frequency)},
			{"priority", traceQueryPriorityPair(td.Priority, td.PriorityClass)},
			{types.TraceNoteKeyDStateRefinedNonIO, refined},
			{types.TraceNoteKeyBlockedReasonCaller, sanitizeForBanner(caller)},
			// F-2 (统一复核 2026-07-04, NEW-8 pattern): the row's own `window`
			// above is the cumulative state envelope; the selected QUERY window
			// travels via the same typed note as every other selected-window
			// family. RN-12 collection refuses totals without it (禁猜), and
			// these predicates stay outside the CMP-2 anchor whitelist —
			// display/cross-reference carrier only, never an anchor.
			{types.TraceNoteKeySelectedWindow, traceQuerySelectedWindowNoteValue(window)},
			{"duration_aggregation_authority", "ranked_bucket_not_complete_subject_total"},
			{"subject_total_authority", "target_window_states_or_full_uncapped_subject_aggregation_only"},
		})
		out = append(out, types.ObservationRecord{
			ID:                 fmt.Sprintf("trace_query:%s#%s:%d", scope, family, i+1),
			MeasurementSources: traceQueryThreadDurationMeasurementSources(td),
			StateAccounting:    types.TraceSchedulerStateAccounts(td.Accounting),
			Origin:             types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:           "trace_query",
			Role:               types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy:    types.ClaimGroundingHard,
			ProvenanceLane:     types.ObservationProvenanceArtifactSpan,
			SourceRef:          ref,
			Span:               types.ObservationSpan{LineStart: td.LineStart, LineEnd: td.LineEnd, StartTs: td.StartTs, EndTs: td.EndTs},
			ClaimKey:           predicate + ":" + thread,
			Subject:            thread,
			Predicate:          predicate,
			Object:             state,
			Value:              traceQueryObservationMSValue(td.DurationMs),
			Unit:               "ms",
			Summary:            fmt.Sprintf("%s %s %.3fms%s", thread, label, td.DurationMs, traceThreadDurationLocation(td)),
			RichNotes:          notes,
			SupportRefs:        traceQueryObservationSupportRefs(ref, td.LineStart, td.LineEnd),
			ObservedAt:         at,
			Confidence:         confidence,
		})
	}
	return out
}

func traceQueryTypedResourceObservations(label string, items []tracequery.RuntimeResourceSummary, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	var out []types.ObservationRecord
	for i, item := range items {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(item.Path) == "" && strings.TrimSpace(item.Address) == "" && strings.TrimSpace(item.Dev) == "" && strings.TrimSpace(item.Operation) == "" {
			continue
		}
		notes := traceQueryTypedKVNotes([][2]string{
			{"op", item.Operation},
			{types.TraceNoteKeyPath, item.Path},
			{types.TraceNoteKeyDev, item.Dev},
			{types.TraceNoteKeyAddress, item.Address},
			{"thread", traceThreadLabel(item.Thread)},
			{"count", traceQueryTypedCount(item.Count)},
			{"total_latency", traceQueryObservationMSValue(item.TotalLatencyMs)},
			{"max_latency", traceQueryObservationMSValue(item.MaxLatencyMs)},
			{"bytes", traceQueryTypedInt64(item.Bytes)},
			{"line", traceQueryTypedCount(item.Line)},
		})
		if strings.TrimSpace(item.Callstack) != "" {
			notes = append(notes, "callstack="+sanitizeForBanner(item.Callstack))
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#%s_resource:%d", scope, label, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingSoft,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: item.Line, LineEnd: item.Line},
			ClaimKey:        types.TraceResourceObservationClaimKey(label, item.Operation, item.Path, item.Dev, item.Address, strconv.Itoa(item.Thread.PID)),
			Subject:         types.TraceResourceObservationSubject(label, item.Path, item.Dev, item.Address),
			Predicate:       label + "_resource",
			Object:          item.Operation,
			Value:           traceQueryObservationMSValue(item.TotalLatencyMs),
			Unit:            "ms",
			Summary:         traceQueryTypedResourceSummary(label, item),
			RichNotes:       notes,
			SupportRefs:     traceQueryObservationSupportRefs(ref, item.Line, item.Line),
			ObservedAt:      at,
			Confidence:      0.68,
		})
	}
	return out
}

func traceQueryTypedInterruptObservations(label string, items []tracequery.InterruptActivity, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	var out []types.ObservationRecord
	for i, item := range items {
		if i >= traceQueryWidthTypedFamilyRowCap() {
			break
		}
		if strings.TrimSpace(item.Summary) == "" {
			continue
		}
		out = append(out, types.ObservationRecord{
			ID:              fmt.Sprintf("trace_query:%s#%s:%d", scope, label, i+1),
			Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "trace_query",
			Role:            types.AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: types.ClaimGroundingSoft,
			ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
			SourceRef:       ref,
			Span:            types.ObservationSpan{LineStart: item.LineStart, LineEnd: item.LineEnd, StartTs: item.StartTs, EndTs: item.EndTs},
			ClaimKey:        label + ":" + firstNonEmptyTraceString(item.Name, strconv.Itoa(item.Vector)),
			Subject:         fmt.Sprintf("cpu=%d", item.CPU),
			Predicate:       label,
			Object:          item.Name,
			Value:           traceQueryObservationMSValue(item.ActiveMs),
			Unit:            "ms",
			Summary:         item.Summary,
			RichNotes: traceQueryTypedKVNotes([][2]string{
				{"kind", item.Kind},
				{"core_class", item.CoreClass},
				{"vector", traceQueryTypedCount(item.Vector)},
				{"count", traceQueryTypedCount(item.Count)},
				{"paired", traceQueryTypedCount(item.PairedCount)},
				{"max", traceQueryObservationMSValue(item.MaxActiveMs)},
				{"target_mask", item.TargetMask},
				{"target_cpus", traceIntList(item.TargetCPUs)},
			}),
			SupportRefs: traceQueryObservationSupportRefs(ref, item.LineStart, item.LineEnd),
			ObservedAt:  at,
			Confidence:  0.60,
		})
	}
	return out
}

func traceQueryTypedTopIOInodeSummary(item tracequery.TopIOInodeSummary) string {
	parts := []string{"top_io_inode"}
	for _, kv := range [][2]string{
		{"inode", item.Inode},
		{"dev", item.Dev},
		{"name", item.EntryName},
		{"count", traceQueryTypedCount(item.Count)},
		{"reads", traceQueryTypedCount(item.ReadCount)},
		{"writes", traceQueryTypedCount(item.WriteCount)},
		{"completions", traceQueryTypedCount(item.CompletionCount)},
		{"bytes", traceQueryTypedInt64(item.Bytes)},
		{"adds", traceQueryTypedCount(item.PageCacheAdds)},
		{"deletes", traceQueryTypedCount(item.PageCacheDeletes)},
		{"max_latency", traceQueryObservationMSValue(item.MaxLatencyMs)},
		{"threads", traceQueryTypedCount(item.ThreadCount)},
		{"top_threads", traceTopIOInodeThreadRoster(item.TopThreadLatencies)},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+sanitizeForBanner(kv[1]))
		}
	}
	return strings.Join(parts, " ")
}

func traceQueryTypedFileIOSummary(item tracequery.FileIOSummary) string {
	parts := []string{"file_io_by_inode"}
	for _, kv := range [][2]string{
		{"inode", item.Inode},
		{"dev", item.Dev},
		{"name", item.EntryName},
		{"op", item.Operation},
		{"bytes", traceQueryTypedInt64(item.Bytes)},
		{"count", traceQueryTypedCount(item.Count)},
		{"completions", traceQueryTypedCount(item.CompletionCount)},
		{"total_latency", traceQueryObservationMSValue(item.TotalLatencyMs)},
		{"max_latency", traceQueryObservationMSValue(item.MaxLatencyMs)},
		{"ret", traceQueryTypedInt64(item.Ret)},
		{"offsets", traceQueryTypedOffsetRange(item.MinOffset, item.MaxOffset)},
		{"example", item.Example},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+sanitizeForBanner(kv[1]))
		}
	}
	if summary := strings.TrimSpace(item.Summary); summary != "" {
		parts = append(parts, "detail="+sanitizeForBanner(summary))
	}
	return strings.Join(parts, " ")
}

func traceQueryTypedStorageLatencySummary(item tracequery.StorageLatencySummary) string {
	parts := []string{"storage_latency_by_layer"}
	if item.RequestLatencyDistribution != nil {
		// The compact prompt's summary budget is intentionally small. Publish
		// the complete compact numeric snapshot before the example/detail,
		// while independent rich notes retain every field and group identity.
		parts = []string{traceQueryIORequestLatencySummary(item.RequestLatencyDistribution), "storage_latency_by_layer"}
	}
	parts = append(parts, traceQueryStorageGroupDisplay(item), item.CountBasis())
	for _, kv := range [][2]string{
		{"count", traceQueryTypedCount(item.Count)},
		{"paired", traceQueryTypedCount(item.PairedCount)},
		{"unpaired_start", traceQueryTypedCount(item.UnpairedStartCount)},
		{"unpaired_done", traceQueryTypedCount(item.UnpairedDoneCount)},
		{"ambiguous_cohorts", traceQueryTypedCount(item.AmbiguousCohortCount)},
		{"pairing_suppressed", traceQueryTypedCount(item.PairingSuppressedCount)},
		{"max_latency", traceQueryObservationMSValue(item.MaxLatencyMs)},
		{"avg_latency", traceQueryObservationMSValue(item.AvgLatencyMs)},
		{"bytes", traceQueryTypedInt64(item.Bytes)},
		{"example", item.Example},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+sanitizeForBanner(kv[1]))
		}
	}
	if summary := strings.TrimSpace(item.SupplementalSummary()); summary != "" {
		parts = append(parts, "detail="+sanitizeForBanner(summary))
	}
	return strings.Join(parts, " ")
}

func traceQueryIOActivityValueContext() []types.ObservationValueContext {
	return []types.ObservationValueContext{{
		Fields: "block_max,storage_max,d_state,io_wait,iowait_blocked",
		Method: "admitted_io_activity_operands",
		Detail: tracequery.IOActivityDurationBoundary,
	}}
}

func traceQueryIOPressureAccountText(item tracequery.IOPressureSummary, label string, groups []tracequery.StorageLatencySummary) string {
	parts := []string{label}
	for _, kv := range [][2]string{
		{"io_pressure_signal", item.Signal},
		{"activity_index", traceQueryTypedFloat(item.Score)},
		// A short summary may end before the individual operands.
		{"storage_max_origin", item.StorageMaxOrigin(groups)},
		{"evidence_quality", item.EvidenceQuality},
		{"score_caliber", item.ScoreCaliber},
		{"pressure_conclusion", traceQueryIOPressureConclusion(item.EvidenceQuality)},
		{"score_breakdown", traceQueryIOPressureScoreBreakdown(item)},
		{"comparison_scope", traceQueryIOPressureComparisonScope(item)},
		{"absolute_level", traceQueryIOPressureAbsoluteLevel(item)},
		{"block_max", tracequery.IOActivityDurationText(item.BlockMaxLatencyMs, "not_accounted")},
		{"storage_max", tracequery.IOActivityDurationText(item.StorageMaxLatencyMs, "not_accounted")},
		{"iowait_blocked", strconv.Itoa(item.IOWaitBlockedCount)},
		{types.TraceNoteKeyDState, tracequery.IOActivityDurationText(item.DStateMs, "not_accounted")},
		{types.TraceNoteKeyIOWait, tracequery.IOActivityDurationText(item.IOWaitMs, "not_accounted")},
		{"file_bytes", strconv.FormatInt(item.FileIOBytes, 10)},
		{"file_events", strconv.Itoa(item.FileIOEvents)},
		{"page_cache_churn", strconv.Itoa(item.PageCacheChurn)},
		{"top_inode", item.TopInode},
		{"top_dev", item.TopDev},
		{"top_name", item.TopEntryName},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+sanitizeForBanner(kv[1]))
		}
	}
	// The producer summary repeats these operands; do not forward a second
	// free-text copy (including legacy default zeros) beside the typed values.
	return strings.Join(parts, " ")
}

func traceQueryIOPressureScoreBreakdown(item tracequery.IOPressureSummary) string {
	if strings.TrimSpace(item.Signal) != "blocked_reason_iowait_count_only" ||
		strings.TrimSpace(item.ScoreCaliber) != tracequery.IOPressureScoreCaliberCountWeightedActivityIndex {
		return ""
	}
	return fmt.Sprintf("iowait_blocked_count(%d)*5=%.3f", item.IOWaitBlockedCount, item.Score)
}

func traceQueryIOPressureComparisonScope(item tracequery.IOPressureSummary) string {
	if traceQueryIOPressureScoreBreakdown(item) == "" {
		return ""
	}
	return "same_score_caliber_capture_conditions_and_window_duration"
}

func traceQueryIOPressureAbsoluteLevel(item tracequery.IOPressureSummary) string {
	if traceQueryIOPressureScoreBreakdown(item) == "" {
		return ""
	}
	return "not_defined"
}

func traceQueryIOPressureConclusion(evidenceQuality string) string {
	if strings.TrimSpace(evidenceQuality) == tracequery.IOPressureEvidenceQualityActivityMarkerOnly {
		return "pressure_unproven"
	}
	return "supporting_context_only"
}

func traceQueryTypedThreadCPULoadSummary(item tracequery.ThreadCPULoadSummary) string {
	parts := []string{"thread_cpu_load"}
	for _, kv := range [][2]string{
		{"thread", traceThreadLabel(item.Thread)},
		{types.TraceNoteKeyRunning, traceQueryObservationMSValue(item.RunningMs)},
		{types.TraceNoteKeyThreadCPULoadRunningScope, traceThreadCPULoadRunningScope(item)},
		{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(item.RunnableWaitMs)},
		{types.TraceNoteKeyThreadCPULoadRunnableScope, traceThreadCPULoadRunnableScope(item)},
		{"high_prio_running", traceQueryObservationMSValue(item.HighPriorityRunningMs)},
		{"system_or_kernel_running", traceQueryObservationMSValue(item.SystemOrKernelRunningMs)},
		{types.TraceNoteKeyThreadCPULoadValueScope, traceThreadCPULoadValueScope(item)},
		{"cpu", traceKnownCPU(item.CPU >= 0, item.CPU)},
		{types.TraceNoteKeyThreadCPULoadCPUScope, traceThreadCPULoadCPUScope(item)},
		{"core_class", item.CoreClass},
		{"freq", traceQueryTypedInt64(item.Frequency)},
		{"priority", traceQueryPriorityPair(item.Priority, item.PriorityClass)},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+sanitizeForBanner(kv[1]))
		}
	}
	return strings.Join(parts, " ")
}

func traceThreadCPULoadRunningScope(item tracequery.ThreadCPULoadSummary) string {
	return firstNonEmptyTraceString(item.RunningScope, tracequery.ThreadCPULoadRunningScope)
}

func traceThreadCPULoadRunnableScope(item tracequery.ThreadCPULoadSummary) string {
	return firstNonEmptyTraceString(item.RunnableScope, tracequery.ThreadCPULoadRunnableScope)
}

func traceThreadCPULoadValueScope(item tracequery.ThreadCPULoadSummary) string {
	return firstNonEmptyTraceString(item.ValueScope, tracequery.ThreadCPULoadValueScope)
}

func traceThreadCPULoadCPUScope(item tracequery.ThreadCPULoadSummary) string {
	return firstNonEmptyTraceString(item.CPUScope, tracequery.ThreadCPULoadCPUScope)
}

func traceQueryTypedCPUConstraintSummary(item tracequery.CPUConstraintSummary) string {
	parts := []string{"cpu_constraint"}
	for _, kv := range [][2]string{
		{"thread", traceThreadLabel(item.Thread)},
		{"kind", item.Kind},
		{"allowed_cpus", traceIntList(item.AllowedCPUs)},
		{"allowed_cpus_authority", item.AllowedCPUsAuthority},
		{"restriction_proof", item.RestrictionProof},
		{"excluded_trace_cpus", traceIntList(item.ExcludedCPUs)},
		{"excluded_cpu_idle", traceQueryObservationMSValue(item.ExcludedCPUIdleMs)},
		{"allowed_core_classes", strings.Join(item.AllowedCoreClasses, ",")},
		{"cpuset", item.CPUSet},
		{"policy", item.Policy},
		{"observed_cpu", traceKnownCPU(item.ObservedCPUKnown, item.ObservedCPU)},
		{"observed_core_class", item.ObservedCoreClass},
		{"migrations", traceQueryTypedCount(item.MigrationCount)},
		{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(item.RunnableWaitMs)},
		{"restricted_runnable", traceQueryObservationMSValue(item.RestrictedRunnableWaitMs)},
		{"constraint_epoch_total", traceQueryTypedCount(item.EpochTotal)},
		{"constraint_epoch_emitted", traceQueryTypedCount(item.EpochEmitted)},
		{"constraint_epoch_status", traceCPUConstraintEpochStatus(item)},
		{"constraint_epoch_roster", tracequery.CPUConstraintEpochDigest(item.Epochs, item.EpochTotal)},
		{"other_cpu_idle", traceQueryObservationMSValue(item.OtherCPUIdleMs)},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+sanitizeForBanner(kv[1]))
		}
	}
	if summary := strings.TrimSpace(item.Summary); summary != "" {
		parts = append(parts, "detail="+sanitizeForBanner(summary))
	}
	return strings.Join(parts, " ")
}

func traceQueryTypedRunnableContextSummary(item tracequery.RunnableContextSummary) string {
	parts := []string{"runnable_context"}
	for _, kv := range [][2]string{
		{"thread", traceThreadLabel(item.Thread)},
		{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(item.RunnableWaitMs)},
		{"cpu", traceKnownCPU(item.CPU >= 0, item.CPU)},
		{"core_class", item.CoreClass},
		{"freq", traceQueryTypedInt64(item.Frequency)},
		{"query_window_same_cpu_busy", traceQueryObservationMSValue(item.SameCPUBusyMs)},
		{"query_window_same_cpu_idle", traceQueryObservationMSValue(item.SameCPUIdleMs)},
		{"query_window_other_cpu_idle", fmt.Sprintf("%.3fcpu_ms", item.OtherCPUIdleMs)},
		{"query_window_high_prio_running", traceQueryObservationMSValue(item.HighPriorityRunningMs)},
		{"high_prio_overlap", traceQueryObservationMSValue(item.HighPriorityRunningOverlapMs)},
		{"query_window_system_or_kernel_running", traceQueryObservationMSValue(item.SystemOrKernelRunningMs)},
		{"system_or_kernel_overlap", traceQueryObservationMSValue(item.SystemOrKernelRunningOverlapMs)},
		{"system_or_kernel_competitors", traceQueryTypedCount(item.SystemOrKernelCompetitorCount)},
		{"top_background_threads", traceQueryRunnableContextBackgroundThreads(item.TopBackgroundThreads)},
		{"top_background_process", traceQueryRunnableContextBackgroundProcess(item.TopBackgroundProcess)},
		{"constraint", traceQueryRunnableContextConstraint(item.CPUConstraint)},
		{"verdict", item.Verdict},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+sanitizeForBanner(kv[1]))
		}
	}
	parts = append(parts, "detail="+traceQuerySchedulerContextDetail(item.ContextScope, item.Summary))
	return strings.Join(parts, " ")
}

func traceQuerySchedulerContextDetail(scope *tracequery.SchedulerContextScope, legacySummary string) string {
	detail := tracequery.SchedulerContextScopeSummary(scope)
	if scope == nil && strings.TrimSpace(legacySummary) != "" {
		detail += "; " + legacySummary
	}
	return sanitizeForBanner(detail)
}

// Existing rich-note keys are display-only and keep their registered identity.
// Bind each background value to its query scope even if a consumer omits the
// companion summary; no old numeric value becomes a local wait measurement.
func traceQuerySchedulerBackgroundValue(value float64, cpuTime bool, scope *tracequery.SchedulerContextScope) string {
	unit := "ms"
	if cpuTime {
		unit = "cpu_ms"
	}
	window := "unknown"
	if scope != nil && scope.QueryWindowKnown {
		window = fmt.Sprintf("%.6f..%.6f", scope.QueryWindow.StartTs, scope.QueryWindow.EndTs)
	}
	return fmt.Sprintf("%.3f%s (query-window background %s; not wait-interval)", value, unit, window)
}

func traceQueryTypedRunnableContextNotes(item tracequery.RunnableContextSummary) []string {
	return traceQueryTypedKVNotes([][2]string{
		{"thread", traceThreadLabel(item.Thread)},
		{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(item.RunnableWaitMs)},
		{"cpu", traceKnownCPU(item.CPU >= 0, item.CPU)},
		{"core_class", item.CoreClass},
		{"freq", traceQueryTypedInt64(item.Frequency)},
		{"priority", traceQueryPriorityPair(item.Priority, item.PriorityClass)},
		{"same_cpu_busy", traceQuerySchedulerBackgroundValue(item.SameCPUBusyMs, false, item.ContextScope)},
		{"same_cpu_idle", traceQuerySchedulerBackgroundValue(item.SameCPUIdleMs, false, item.ContextScope)},
		{"other_cpu_idle", traceQuerySchedulerBackgroundValue(item.OtherCPUIdleMs, true, item.ContextScope)},
		{"high_prio_running", traceQuerySchedulerBackgroundValue(item.HighPriorityRunningMs, false, item.ContextScope)},
		{"high_prio_overlap", traceQueryObservationMSValue(item.HighPriorityRunningOverlapMs)},
		{"system_or_kernel_running", traceQuerySchedulerBackgroundValue(item.SystemOrKernelRunningMs, false, item.ContextScope)},
		{"system_or_kernel_overlap", traceQueryObservationMSValue(item.SystemOrKernelRunningOverlapMs)},
		{"system_or_kernel_competitors", traceQueryTypedCount(item.SystemOrKernelCompetitorCount)},
		{"top_background_threads", traceQueryRunnableContextBackgroundThreads(item.TopBackgroundThreads)},
		{"top_background_process", traceQueryRunnableContextBackgroundProcess(item.TopBackgroundProcess)},
		{"constraint", traceQueryRunnableContextConstraint(item.CPUConstraint)},
		{"verdict", item.Verdict},
	})
}

func traceQueryTypedProcessCPULoadSummary(item tracequery.ProcessCPULoadSummary) string {
	parts := []string{"process_cpu_load"}
	for _, kv := range [][2]string{
		{"process", traceThreadLabel(item.Process)},
		{"threads", traceQueryTypedCount(item.ThreadCount)},
		{types.TraceNoteKeyRunning, traceQueryObservationMSValue(item.RunningMs)},
		{types.TraceNoteKeyRunnable, traceQueryObservationMSValue(item.RunnableWaitMs)},
		{"high_prio_running", traceQueryObservationMSValue(item.HighPriorityRunningMs)},
		{"system_or_kernel_running", traceQueryObservationMSValue(item.SystemOrKernelRunningMs)},
		{"top_thread", traceThreadLabel(item.TopThread)},
		{"top_thread_ms", traceQueryObservationMSValue(item.TopThreadMs)},
		{"cpus", traceIntList(item.CPUs)},
		{"core_classes", strings.Join(item.CoreClasses, ",")},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+sanitizeForBanner(kv[1]))
		}
	}
	if summary := strings.TrimSpace(item.Summary); summary != "" {
		parts = append(parts, "detail="+sanitizeForBanner(summary))
	}
	return strings.Join(parts, " ")
}

func traceQueryRunnableContextBackgroundThreads(items []tracequery.ThreadCPULoadSummary) string {
	if len(items) == 0 {
		return ""
	}
	var parts []string
	for i, item := range items {
		if i >= 4 {
			break
		}
		parts = append(parts, fmt.Sprintf("%s/%.3fms", traceThreadLabel(item.Thread), item.RunningMs+item.RunnableWaitMs))
	}
	return strings.Join(parts, ",")
}

func traceQueryRunnableContextBackgroundProcess(item *tracequery.ProcessCPULoadSummary) string {
	if item == nil {
		return ""
	}
	return fmt.Sprintf("%s/%.3fms", traceThreadLabel(item.Process), item.RunningMs+item.RunnableWaitMs)
}

func traceQueryRunnableContextConstraint(item *tracequery.CPUConstraintSummary) string {
	if item == nil {
		return ""
	}
	parts := []string{}
	if cpus := traceIntList(item.AllowedCPUs); cpus != "" {
		parts = append(parts, "allowed_cpus="+cpus)
	}
	if item.AllowedCPUsAuthority != "" {
		parts = append(parts, "allowed_cpus_authority="+item.AllowedCPUsAuthority)
	}
	if item.RestrictionProof != "" {
		parts = append(parts, "restriction_proof="+item.RestrictionProof)
	}
	if cpus := traceIntList(item.ExcludedCPUs); cpus != "" {
		parts = append(parts, "excluded_trace_cpus="+cpus)
	}
	if item.ExcludedCPUIdleMs > 0 {
		parts = append(parts, fmt.Sprintf("excluded_cpu_idle=%.3fms", item.ExcludedCPUIdleMs))
	}
	if len(item.AllowedCoreClasses) > 0 {
		parts = append(parts, "allowed_core_classes="+strings.Join(item.AllowedCoreClasses, ","))
	}
	if item.CPUSet != "" {
		parts = append(parts, "cpuset="+item.CPUSet)
	}
	if item.Policy != "" {
		parts = append(parts, "policy="+item.Policy)
	}
	return strings.Join(parts, ";")
}

func traceQueryTypedResourceSummary(label string, item tracequery.RuntimeResourceSummary) string {
	parts := []string{label + "_resource"}
	for _, kv := range [][2]string{
		{"op", item.Operation},
		{types.TraceNoteKeyPath, item.Path},
		{types.TraceNoteKeyDev, item.Dev},
		{types.TraceNoteKeyAddress, item.Address},
		{"total_latency", traceQueryObservationMSValue(item.TotalLatencyMs)},
		{"max_latency", traceQueryObservationMSValue(item.MaxLatencyMs)},
		{"bytes", traceQueryTypedInt64(item.Bytes)},
		{"count", traceQueryTypedCount(item.Count)},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+kv[1])
		}
	}
	return strings.Join(parts, " ")
}

func traceQueryTypedPluginObservations(stats tracequery.WindowStats, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	var out []types.ObservationRecord
	ordinal := 0
	for _, group := range [][]tracequery.TracePluginSummary{stats.AbilityEvents, stats.XPowerEvents, stats.HiSystemEvents} {
		for _, item := range group {
			if ordinal >= traceQueryWidthTypedFamilyRowCap() {
				return out
			}
			if strings.TrimSpace(item.Kind) == "" && strings.TrimSpace(item.EventName) == "" {
				continue
			}
			ordinal++
			out = append(out, types.ObservationRecord{
				ID:              fmt.Sprintf("trace_query:%s#plugin_event:%d", scope, ordinal),
				Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
				Producer:        "trace_query",
				Role:            types.AnswerAggregateRoleSupportingCoverage,
				GroundingPolicy: types.ClaimGroundingSoft,
				ProvenanceLane:  types.ObservationProvenanceArtifactSpan,
				SourceRef:       ref,
				Span:            types.ObservationSpan{LineStart: item.Line, LineEnd: item.Line},
				ClaimKey:        types.TracePluginObservationClaimKey(item.Kind, item.Domain, item.EventName, item.Metric, item.Value, item.Category, strconv.Itoa(item.Thread.PID)),
				Subject:         firstNonEmptyTraceString(item.Domain, item.Kind, "plugin_event"),
				Predicate:       firstNonEmptyTraceString(item.Kind, "plugin_event"),
				Object:          firstNonEmptyTraceString(item.EventName, item.Metric),
				Value:           item.Value,
				Summary:         traceQueryTypedPluginSummary(item),
				RichNotes: traceQueryTypedKVNotes([][2]string{
					{"kind", item.Kind},
					{"domain", item.Domain},
					{"event", item.EventName},
					{"metric", item.Metric},
					{"value", item.Value},
					{"category", item.Category},
					{"thread", traceThreadLabel(item.Thread)},
					{"count", traceQueryTypedCount(item.Count)},
					{"line", traceQueryTypedCount(item.Line)},
				}),
				SupportRefs: traceQueryObservationSupportRefs(ref, item.Line, item.Line),
				ObservedAt:  at,
				Confidence:  0.68,
			})
		}
	}
	return out
}

func traceQueryTypedPluginSummary(item tracequery.TracePluginSummary) string {
	parts := []string{"plugin_event"}
	for _, kv := range [][2]string{
		{"kind", item.Kind},
		{"domain", item.Domain},
		{"event", item.EventName},
		{"metric", item.Metric},
		{"value", item.Value},
		{"category", item.Category},
		{"count", traceQueryTypedCount(item.Count)},
	} {
		if strings.TrimSpace(kv[1]) != "" {
			parts = append(parts, kv[0]+"="+kv[1])
		}
	}
	return strings.Join(parts, " ")
}

// traceQueryWakeupCensusSplitSummary renders the exit split for the census
// record Summary (WAKE-CENSUS-D 2A) — the tracequery banner renderer is the
// single label source; "" on legacy pairs without a split.
func traceQueryWakeupCensusSplitSummary(pair tracequery.WakeupEdgeCensusPair) string {
	label := tracequery.WakeupEdgeCensusExitSplitLabel(pair)
	if label == "" {
		return ""
	}
	return " " + label
}

// traceQueryHolderSelfContradictionNoteValues (G10-EN 根修, QH2-A 2026-07-14)
// renders the typed witness-component note values. All-"" when the guard
// never fired — traceQueryTypedKVNotes zero-drops empties, so the quintet
// rides or drops together with the legacy zh string.
func traceQueryHolderSelfContradictionNoteValues(parts *types.TraceHolderSelfContradictionWitness) (holder, ownerTid, queuedMs, spanMs, lines string) {
	if parts == nil {
		return "", "", "", "", ""
	}
	return parts.Holder, strconv.Itoa(parts.OwnerTid),
		fmt.Sprintf("%.3f", parts.QueuedMs), fmt.Sprintf("%.3f", parts.SpanMs),
		fmt.Sprintf("%d-%d", parts.LineStart, parts.LineEnd)
}

func traceQueryTypedKVNotes(pairs [][2]string) []string {
	var notes []string
	for _, kv := range pairs {
		if strings.TrimSpace(kv[1]) == "" {
			continue
		}
		notes = append(notes, kv[0]+"="+kv[1])
	}
	return notes
}

func traceQueryTypedOffsetRange(minOffset, maxOffset int64) string {
	if minOffset == 0 && maxOffset == 0 {
		return ""
	}
	return fmt.Sprintf("%d..%d", minOffset, maxOffset)
}

// traceQuerySelfGapSemanticOverlapsNote renders the XLANE-2 件2 disclosure
// roster ("overlapMs@lineStart..lineEnd" joined with "|" — the ONE producer
// format the projection compile parses). "" on an empty roster (zero-drop).
// traceQueryP3MeasureCoverageNote renders the P3MEASURE-1 coverage meta
// (§29.169): the measurement discloses its own counterexample-family
// coverage on every seat it spoke about (any non-empty disposition — honest
// absence forms disclose coverage too; 量测披露自身覆盖, 宁缺勿噪). "" on
// unmeasured rows (zero-dropped).
func traceQueryP3MeasureCoverageNote(disposition string) string {
	if strings.TrimSpace(disposition) == "" {
		return ""
	}
	return tracequery.P3MeasureCoverageFamilies
}

func traceQuerySelfGapSemanticOverlapsNote(overlaps []tracequery.RootCauseSelfGapSemanticOverlap) string {
	if len(overlaps) == 0 {
		return ""
	}
	parts := make([]string, 0, len(overlaps))
	for _, o := range overlaps {
		parts = append(parts, fmt.Sprintf("%.3f@%d..%d", o.OverlapMs, o.LineStart, o.LineEnd))
	}
	return strings.Join(parts, "|")
}

// traceQueryCrossDirectionOverlapsNote renders the AXIOM-V2 件2 pair roster
// as the typed cross_direction_overlaps note
// ("overlapMs@lineStart..lineEnd@direction@basis" joined with "|" — the
// single producer format the projection decode mirrors).
func traceQueryCrossDirectionOverlapsNote(overlaps []tracequery.RootCauseCrossDirectionOverlap) string {
	if len(overlaps) == 0 {
		return ""
	}
	parts := make([]string, 0, len(overlaps))
	for _, o := range overlaps {
		parts = append(parts, fmt.Sprintf("%.3f@%d..%d@%s@%s", o.OverlapMs, o.LineStart, o.LineEnd, o.Direction, o.Basis))
	}
	return strings.Join(parts, "|")
}

// traceQueryDirectionConservationNote renders the AXIOM-V2 件3 violation
// finding ("direction@sumMs@windowMs@seatCount"; "" when the seat is clean —
// 合规形 zero bytes).
func traceQueryDirectionConservationNote(finding *tracequery.RootCauseDirectionConservation) string {
	if finding == nil {
		return ""
	}
	return fmt.Sprintf("%s@%.3f@%.3f@%d", finding.Direction, finding.SumMs, finding.WindowMs, finding.SeatCount)
}

func traceQueryTypedCount(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func traceQueryTypedBool(v bool) string {
	if !v {
		return ""
	}
	return "true"
}

// traceQueryWakeRelayUpstreamLabel publishes the upstream waker of a typed
// wake-relay row only beside the verdict itself (HMC377 D2).
func traceQueryWakeRelayUpstreamLabel(item tracequery.CriticalBlockingCandidate) string {
	if !item.WakeRelay {
		return ""
	}
	return traceThreadLabelOptional(item.WakeRelayUpstream)
}

// traceQueryMeasuredStateAccountNote publishes a rank seat's measured-account
// identity only where the pricing identity is withheld. Both are the same
// producer hash, so a row never carries it twice and every row that already
// publishes state_account_key keeps its exact bytes.
func traceQueryMeasuredStateAccountNote(item tracequery.RootCauseRankItem) string {
	if strings.TrimSpace(item.StateAccountKey) != "" {
		return ""
	}
	return strings.TrimSpace(item.MeasuredStateAccountKey)
}

// traceQueryChainCredentialCensusNote is THE single emission helper for the
// CHAINGUARD-1 chain-credential census verdict (件2, §29.204.1 spec §3② /
// CHAINGUARD-F5: the chain_relevance/credential note family is already
// scattered across ≥7 tool emission points — the census note is forbidden
// from repeating that divergence; every future producer must route through
// this helper). The verdict travels verbatim from the ONE engine mint point
// (censusChainSeatCredential); "" zero-drops, so chainless boards and
// out-of-population rows carry no key at all (渐进兼容 by absence).
func traceQueryChainCredentialCensusNote(item tracequery.RootCauseRankItem) [2]string {
	return [2]string{types.TraceNoteKeyChainCredentialCensus, strings.TrimSpace(item.ChainCredentialCensus)}
}

// traceQueryPriorityEvidenceHard is the publication-side fail-closed mirror
// of tracequery's point-authority proof lattice. Only the two frozen hard
// calibers may publish a relation/candidate. Empty legacy records, advisory
// nearest values, unknown values, and future unrecognized calibers retain
// their raw priority context but never wear proven-inversion wording.
func traceQueryPriorityEvidenceHard(caliber string) bool {
	switch strings.TrimSpace(caliber) {
	case "exact_at_point", "closed_range_stable":
		return true
	default:
		return false
	}
}

func traceQueryPriorityRelationForPublication(relation, caliber string) string {
	if !traceQueryPriorityEvidenceHard(caliber) {
		return ""
	}
	return strings.TrimSpace(relation)
}

func traceQueryPriorityInversionForPublication(candidate bool, caliber string) bool {
	return candidate && traceQueryPriorityEvidenceHard(caliber)
}

// traceQueryPriorityArtifactUniverse is the publication-side closed world for
// physical priority provenance. Engine results carry artifact:N tokens bound
// to Result.TraceArtifacts; compatibility-only hand-built carriers may use the
// single compat:index token only when no physical artifact ledger exists.
// The open form is retained solely for focused leaf-render helpers/tests that
// do not own a Result; it validates token shape but cannot prove an index.
type traceQueryPriorityArtifactUniverse struct {
	artifacts []tracequery.TraceArtifactSource
	closed    bool
}

func traceQueryPriorityArtifactUniverseForResult(result tracequery.Result) traceQueryPriorityArtifactUniverse {
	return traceQueryPriorityArtifactUniverse{artifacts: result.TraceArtifacts, closed: true}
}

func traceQueryPriorityOpenArtifactUniverse() traceQueryPriorityArtifactUniverse {
	return traceQueryPriorityArtifactUniverse{}
}

func (u traceQueryPriorityArtifactUniverse) authorizes(source string) bool {
	source = strings.TrimSpace(source)
	if source == "" {
		return false
	}
	if source == "compat:index" {
		return !u.closed || len(u.artifacts) == 0
	}
	if !strings.HasPrefix(source, "artifact:") {
		return false
	}
	rawIndex := strings.TrimPrefix(source, "artifact:")
	index, err := strconv.Atoi(rawIndex)
	if err != nil || index < 0 || strconv.Itoa(index) != rawIndex {
		return false
	}
	if !u.closed {
		return true
	}
	return index < len(u.artifacts) && u.artifacts[index].CausalCompatible
}

func (u traceQueryPriorityArtifactUniverse) authorizesRelation(sources []string) bool {
	if len(sources) == 0 {
		return false
	}
	seen := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		source = strings.TrimSpace(source)
		if !u.authorizes(source) {
			return false
		}
		seen[source] = struct{}{}
	}
	return len(seen) > 0
}

// traceQueryPriorityCoverageNoteValues publishes the two-sided coverage
// account as a pair (including authoritative zeroes) whenever the producer
// stamped any relation-authority evidence. Negative/non-finite values are not
// converted into apparently valid durations; their individual note is
// omitted while the caliber and any valid peer remain available for audit.
func traceQueryPriorityCoverageNoteValues(caliber string, provenLower, unknownOrNonLower float64) (string, string) {
	if strings.TrimSpace(caliber) == "" && provenLower == 0 && unknownOrNonLower == 0 {
		return "", ""
	}
	valid := func(value float64) bool {
		return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
	}
	// A non-hard caliber cannot own any "proven lower" duration. Preserve a
	// finite malformed/persisted account without lying by moving its claimed
	// proven share into the unknown/non-lower remainder. Overflow or any
	// non-finite operand omits that remainder instead of manufacturing a
	// bounded-looking duration.
	if !traceQueryPriorityEvidenceHard(caliber) {
		unknown := unknownOrNonLower
		if !valid(unknown) {
			unknown = math.NaN()
		}
		if valid(provenLower) && valid(unknown) {
			unknown += provenLower
			if math.IsInf(unknown, 0) || math.IsNaN(unknown) {
				unknown = math.NaN()
			}
		}
		provenLower = 0
		unknownOrNonLower = unknown
	}
	format := func(value float64) string {
		if !valid(value) {
			return ""
		}
		return fmt.Sprintf("%.3f", value)
	}
	return format(provenLower), format(unknownOrNonLower)
}

// traceQueryPriorityRootCauseForPublication is the final root/frame/tool
// fail-closed boundary. A priority-inversion row is a principal cause only
// when it carries a frozen hard caliber and a finite positive effective
// impact. Legacy/advisory/malformed rows remain as state context, but lose
// the rank seat, inversion type, gated composition, score, and any upstream
// summary prose that could otherwise re-mint the rejected claim.
func traceQueryPriorityRootCauseForPublication(item tracequery.RootCauseRankItem) tracequery.RootCauseRankItem {
	return traceQueryPriorityRootCauseForPublicationInUniverse(item, traceQueryPriorityOpenArtifactUniverse())
}

func traceQueryPriorityRootCauseForPublicationInUniverse(item tracequery.RootCauseRankItem, universe traceQueryPriorityArtifactUniverse) tracequery.RootCauseRankItem {
	published, _ := traceQueryPriorityRootCausePublicationInUniverse(item, universe)
	return published
}

// traceQueryPriorityRootCausePublicationInUniverse is the gate itself; it also
// returns its decision for the row: withdrawn=true when it published the row
// as context only (the fail-closed arm below). HMC377 fix round 9 (R9-1): that
// decision is the typed signal the rank publisher re-validates the engine's
// share claims against — a claim names a holder only while the holder is
// published as the seat the engine resolved it to.
func traceQueryPriorityRootCausePublicationInUniverse(item tracequery.RootCauseRankItem, universe traceQueryPriorityArtifactUniverse) (tracequery.RootCauseRankItem, bool) {
	item.MeasurementSources = types.CloneTraceSchedulerMeasurementSources(item.MeasurementSources)
	if item.Type != "priority_inversion_runnable_wait" {
		item.PriorityOverlap = nil
	}
	if !runtimeTracePriorityInversionCandidateType(item.Type) {
		return item, false
	}
	// Priority proof is evaluated against the engine-owned value before the
	// separate background publication caliber clears that private ordering
	// scalar. Otherwise a valid off-chain priority observation would be
	// mislabeled as malformed context instead of retained as background.
	effective := tracequery.RootCauseRankItemEffectiveImpactMs(item)
	relationProvenanceAuthorized := universe.authorizesRelation(item.PriorityRelationArtifactSources)
	if traceQueryPriorityCoverageAuthorizesImpact(item.PriorityRelationCaliber, item.PriorityRelationProvenLowerMs, effective) &&
		relationProvenanceAuthorized {
		if w := item.PriorityOverlap; w != nil {
			path := firstNonEmptyTraceString(item.PhysicalSourcePath, w.SourcePath)
			item.PriorityOverlap = w.ForRankMember(path, types.TraceThreadCoordinate{TID: item.Thread.PID, TGID: max(item.Thread.TGID, 0)},
				item.StartTs, item.EndTs)
		}
		return item, false
	}
	item.Rank = 0
	item.Tier = tracequery.RootCauseTierContextOnly
	item.Type = "unknown_state"
	item.PriorityOverlap = nil
	item.Score = 0
	item.EffectiveImpactMs = 0
	item.GatedRunnableMs = 0
	item.GatedRunningDeficitMs = 0
	item.GatedCapabilitySource = ""
	item.GatedClusterTopology = ""
	item.PriorityInversionLockDominated = false
	coverageCaliber := item.PriorityRelationCaliber
	if !relationProvenanceAuthorized {
		coverageCaliber = ""
	}
	item.PriorityRelationProvenLowerMs, item.PriorityRelationUnknownOrNonLowerMs =
		traceQueryPriorityCoverageForPublication(coverageCaliber, item.PriorityRelationProvenLowerMs, item.PriorityRelationUnknownOrNonLowerMs)
	item.Summary = fmt.Sprintf("scheduler state retained as context: priority relation caliber %q does not authorize a finite positive inversion root", strings.TrimSpace(item.PriorityRelationCaliber))
	return item, true
}

// traceQueryRootCauseForPublication applies row-level proof validation. The
// enclosing rank publisher additionally clears a background row's private
// ordering scalar from its wire copy; scalar readers independently return
// zero for background so direct summary/observation helpers are equally safe.
// This separation keeps the priority proof transform idempotent when an
// already-published row is rendered again.
func traceQueryRootCauseForPublication(item tracequery.RootCauseRankItem) tracequery.RootCauseRankItem {
	return traceQueryRootCauseForPublicationInUniverse(item, traceQueryPriorityOpenArtifactUniverse())
}

func traceQueryRootCauseForPublicationInUniverse(item tracequery.RootCauseRankItem, universe traceQueryPriorityArtifactUniverse) tracequery.RootCauseRankItem {
	return traceQueryPriorityRootCauseForPublicationInUniverse(item, universe)
}

// traceQueryRootCauseRankWireItemPublicationInUniverse publishes one rank row
// and returns the priority gate's decision for it (withdrawn=true: published
// as context only).
func traceQueryRootCauseRankWireItemPublicationInUniverse(item tracequery.RootCauseRankItem, universe traceQueryPriorityArtifactUniverse) (tracequery.RootCauseRankItem, bool) {
	item, withdrawn := traceQueryPriorityRootCausePublicationInUniverse(item, universe)
	if traceQueryRootCauseItemRelevance(item) == "background" {
		item.EffectiveImpactMs = 0
		if measured, ok := traceQueryBackgroundPublishedMeasurement(item); ok {
			// The engine caps background impact for ordering, not measurement.
			// Repair only the publication copy so JSON, notes, observations and
			// the projection share the original native account. Score and the
			// engine-owned item remain untouched; this grants no causal credit.
			item.ImpactMs, item.ProjectedImpactMs = measured, measured
		}
	}
	return item, withdrawn
}

func traceQueryBackgroundPublishedMeasurement(item tracequery.RootCauseRankItem) (float64, bool) {
	if measured, ok := traceQueryBackgroundStateMeasurement(item); ok {
		return measured, true
	}
	return traceQueryBackgroundNativeDurationMeasurement(item)
}

// These exact native producers preserve their own timing account before the
// background ordering cap. The family folder keys on type, producer, physical
// source, thread, lane and query window; its three timing calibers preserve a
// disjoint sum, interval union or strongest measured member (a lower bound).
// Neither a different producer nor an arbitrary cumulative/envelope channel is
// evidence of elapsed time. In particular this excludes count/index, weighted
// supply/accounting, file-IO advisory and blocking-span envelope families.
func traceQueryBackgroundNativeDurationMeasurement(item tracequery.RootCauseRankItem) (float64, bool) {
	var source string
	switch item.Type {
	case "io_latency":
		source = "window_stats"
	case "irq_activity":
		source = "window_stats.irq_activity"
	case "ipi_activity":
		source = "window_stats.ipi_activity"
	case "workqueue_activity":
		source = "window_stats.workqueue_activity"
	case "dma_fence_activity":
		source = "window_stats.dma_fence_activity"
	default:
		return 0, false
	}
	if item.Source != source || item.MemberCount < 0 {
		return 0, false
	}
	if item.MemberCount > 1 {
		switch item.MemberFoldCaliber {
		case tracequery.RootCauseMemberFoldCaliberSumDisjoint,
			tracequery.RootCauseMemberFoldCaliberIntervalUnion,
			tracequery.RootCauseMemberFoldCaliberMaxOverlapFallback:
		default:
			return 0, false
		}
	} else if item.MemberFoldCaliber != "" {
		return 0, false
	}
	measured := item.CumulativeImpactMs
	return measured, measured > 0 && !math.IsNaN(measured) && !math.IsInf(measured, 0)
}

// traceQueryBackgroundStateMeasurement reads a closed, pure scheduler-state
// lane's own account. A dominant state on a composite/semantic/IO-device row,
// cumulative chain amount, interval envelope, or description is not a source
// of this measurement. Legacy rows without a positive state account retain
// their existing publication; absent measurements are not manufactured zeros.
func traceQueryBackgroundStateMeasurement(item tracequery.RootCauseRankItem) (float64, bool) {
	var measured float64
	switch strings.TrimSpace(item.Type) {
	case "running", "fragmented_running":
		measured = item.RunningMs
	case "runnable", "runnable_wait", "fragmented_runnable_wait", "scheduler_latency":
		measured = item.RunnableMs
	case "sleep", "s_sleep", "sleep_wait", "fragmented_sleep_wait":
		measured = item.SleepMs
	case "d", "d_sleep", "d_state":
		measured = item.DStateMs
	case "io_wait":
		measured = item.IOWaitMs
	case "d_state_or_io_wait", "fragmented_d_state_or_io_wait":
		// This typed producer partitions one account into mutually exclusive
		// D and IO components (including the strongest-member fallback).
		if item.DStateMs < 0 || item.IOWaitMs < 0 {
			return 0, false
		}
		measured = item.DStateMs + item.IOWaitMs
	default:
		return 0, false
	}
	return measured, measured > 0 && !math.IsNaN(measured) && !math.IsInf(measured, 0)
}

func traceQueryPriorityCausalImpactForPublication(impact tracequery.WakeupCausalImpact) tracequery.WakeupCausalImpact {
	return traceQueryPriorityCausalImpactForPublicationInUniverse(impact, traceQueryPriorityOpenArtifactUniverse())
}

func traceQueryPriorityCausalImpactForPublicationInUniverse(impact tracequery.WakeupCausalImpact, universe traceQueryPriorityArtifactUniverse) tracequery.WakeupCausalImpact {
	impact.MeasurementSources = types.CloneTraceSchedulerMeasurementSources(impact.MeasurementSources)
	hard := traceQueryPriorityEvidenceHard(impact.PriorityRelationCaliber)
	relationClaim := strings.TrimSpace(impact.PriorityRelation) != "" ||
		impact.PriorityRelationProvenLowerMs != 0 || impact.PriorityRelationUnknownOrNonLowerMs != 0 ||
		len(impact.PriorityRelationArtifactSources) > 0
	relationProvenanceAuthorized := !relationClaim || universe.authorizesRelation(impact.PriorityRelationArtifactSources)
	negativeCoverage := impact.PriorityRelationProvenLowerMs < 0 || impact.PriorityRelationUnknownOrNonLowerMs < 0
	gatedAuthorized := traceQueryPriorityCoverageAuthorizesImpact(
		impact.PriorityRelationCaliber, impact.PriorityRelationProvenLowerMs, impact.PriorityInversionGatedMs) &&
		relationProvenanceAuthorized
	componentsClosed := impact.PriorityInversionGatedMs > 0 && impact.GatedRunnableMs >= 0 && impact.GatedRunningDeficitMs >= 0 &&
		math.Abs(impact.PriorityInversionGatedMs-(impact.GatedRunnableMs+impact.GatedRunningDeficitMs)) <= 1e-9
	if impact.PriorityInversionCandidate && gatedAuthorized && componentsClosed {
		return impact
	}
	if hard && !impact.PriorityInversionCandidate && impact.NextStepKind != tracequery.NextStepKindPriorityInversion &&
		impact.PriorityInversionGatedMs == 0 && impact.GatedRunnableMs == 0 && impact.GatedRunningDeficitMs == 0 &&
		relationProvenanceAuthorized && !negativeCoverage {
		return impact
	}
	hasPrioritySurface := impact.PriorityInversionCandidate || strings.TrimSpace(impact.PriorityRelation) != "" ||
		strings.TrimSpace(impact.PriorityRelationCaliber) != "" || impact.PriorityRelationProvenLowerMs != 0 ||
		impact.PriorityRelationUnknownOrNonLowerMs != 0 ||
		len(impact.PriorityRelationArtifactSources) > 0 || impact.NextStepKind == tracequery.NextStepKindPriorityInversion ||
		impact.PriorityInversionGatedMs != 0 || impact.GatedRunnableMs != 0 || impact.GatedRunningDeficitMs != 0
	if !hasPrioritySurface {
		return impact
	}
	impact.PriorityInversionCandidate = false
	if !hard || !relationProvenanceAuthorized {
		impact.PriorityRelation = ""
	}
	traceQueryClearFinitePriorityGatedImpact(&impact.PriorityInversionGatedMs, &impact.GatedRunnableMs, &impact.GatedRunningDeficitMs)
	impact.GatedCapabilitySource = ""
	impact.GatedClusterTopology = ""
	coverageCaliber := impact.PriorityRelationCaliber
	if !relationProvenanceAuthorized {
		coverageCaliber = ""
	}
	impact.PriorityRelationProvenLowerMs, impact.PriorityRelationUnknownOrNonLowerMs =
		traceQueryPriorityCoverageForPublication(coverageCaliber, impact.PriorityRelationProvenLowerMs, impact.PriorityRelationUnknownOrNonLowerMs)
	impact.NextStepKind = ""
	if hard && relationProvenanceAuthorized {
		impact.NextStep = "inspect scheduler-state and same-window resource evidence; the hard priority relation does not carry a finite positive runnable/running gated impact"
		impact.Summary = fmt.Sprintf("%s scheduler-state context retained; hard priority relation does not authorize an inversion candidate without finite positive runnable/running gated impact",
			traceThreadLabel(impact.Thread))
	} else {
		impact.NextStep = "inspect scheduler-state and same-window resource evidence; the priority relation remains advisory"
		impact.Summary = fmt.Sprintf("%s scheduler-state context retained; priority relation caliber %q is not hard evidence",
			traceThreadLabel(impact.Thread), strings.TrimSpace(impact.PriorityRelationCaliber))
	}
	return impact
}

func traceQueryClearFinitePriorityGatedImpact(values ...*float64) {
	for _, value := range values {
		if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
			continue
		}
		*value = 0
	}
}

func traceQueryPriorityCausalAggregateForPublication(aggregate tracequery.WakeupCausalAggregate) tracequery.WakeupCausalAggregate {
	return traceQueryPriorityCausalAggregateForPublicationInUniverse(aggregate, traceQueryPriorityOpenArtifactUniverse())
}

func traceQueryPriorityCausalAggregateForPublicationInUniverse(aggregate tracequery.WakeupCausalAggregate, universe traceQueryPriorityArtifactUniverse) tracequery.WakeupCausalAggregate {
	aggregate.MeasurementSources = types.CloneTraceSchedulerMeasurementSources(aggregate.MeasurementSources)
	// This function publishes the aggregate ROW itself. A sleep/D/IO-dominant
	// aggregate may own a valid separate scheduling sub-seat on root_cause_rank,
	// but relabeling this dominant-state row would pair its raw blocking bar
	// with the smaller gated scalar. Keep the aggregate face on the historical
	// composite-row predicate; the independent seat is published by the rank
	// lane where it has its own type/value identity.
	typedInversion := tracequery.WakeupCausalAggregateInversionTyped(aggregate)
	hard := traceQueryPriorityEvidenceHard(aggregate.PriorityRelationCaliber)
	relationClaim := strings.TrimSpace(aggregate.PriorityRelation) != "" ||
		aggregate.PriorityRelationProvenLowerMs != 0 || aggregate.PriorityRelationUnknownOrNonLowerMs != 0 ||
		len(aggregate.PriorityRelationArtifactSources) > 0
	relationProvenanceAuthorized := !relationClaim || universe.authorizesRelation(aggregate.PriorityRelationArtifactSources)
	negativeCoverage := aggregate.PriorityRelationProvenLowerMs < 0 || aggregate.PriorityRelationUnknownOrNonLowerMs < 0
	authorized := typedInversion && traceQueryPriorityCoverageAuthorizesImpact(
		aggregate.PriorityRelationCaliber, aggregate.PriorityRelationProvenLowerMs, aggregate.PriorityInversionGatedMs) &&
		relationProvenanceAuthorized
	needsSanitize := (aggregate.PriorityInversion && !authorized) ||
		(relationClaim && !relationProvenanceAuthorized) ||
		negativeCoverage ||
		(!hard && (strings.TrimSpace(aggregate.PriorityRelation) != "" ||
			strings.TrimSpace(aggregate.PriorityRelationCaliber) != "" ||
			aggregate.PriorityRelationProvenLowerMs > 0 || len(aggregate.PriorityRelationArtifactSources) > 0))
	if !needsSanitize {
		return aggregate
	}
	aggregate.PriorityInversion = false
	traceQueryClearFinitePriorityGatedImpact(&aggregate.PriorityInversionGatedMs, &aggregate.GatedRunnableMs, &aggregate.GatedRunningDeficitMs)
	aggregate.GatedCapabilitySource = ""
	aggregate.GatedClusterTopology = ""
	coverageCaliber := aggregate.PriorityRelationCaliber
	if !relationProvenanceAuthorized {
		coverageCaliber = ""
	}
	aggregate.PriorityRelationProvenLowerMs, aggregate.PriorityRelationUnknownOrNonLowerMs =
		traceQueryPriorityCoverageForPublication(coverageCaliber, aggregate.PriorityRelationProvenLowerMs, aggregate.PriorityRelationUnknownOrNonLowerMs)
	if !hard || !relationProvenanceAuthorized {
		aggregate.PriorityRelation = ""
	}
	aggregate.Summary = fmt.Sprintf("%s aggregated scheduler-state context retained; priority relation caliber %q does not authorize an inversion claim",
		traceThreadLabel(aggregate.Thread), strings.TrimSpace(aggregate.PriorityRelationCaliber))
	return aggregate
}

// traceQueryPriorityCoverageAuthorizesImpact is the publication-side account
// gate for a duration-bearing inversion claim. A hard token alone proves only
// its own origin; it cannot manufacture measured coverage after an upstream
// bug or a legacy/hand-built result. The charged impact must be finite,
// positive, and wholly contained by a finite positive proven-lower account.
func traceQueryPriorityCoverageAuthorizesImpact(caliber string, provenLower, impact float64) bool {
	if !traceQueryPriorityEvidenceHard(caliber) || provenLower <= 0 || impact <= 0 ||
		math.IsNaN(provenLower) || math.IsInf(provenLower, 0) ||
		math.IsNaN(impact) || math.IsInf(impact, 0) {
		return false
	}
	const accountEpsilonMs = 1e-9
	return impact <= provenLower+accountEpsilonMs
}

func traceQueryPriorityCoverageForPublication(caliber string, provenLower, unknownOrNonLower float64) (float64, float64) {
	if math.IsNaN(provenLower) || math.IsInf(provenLower, 0) ||
		math.IsNaN(unknownOrNonLower) || math.IsInf(unknownOrNonLower, 0) {
		// Keep non-finite engine corruption intact so traceQueryMarshalPayload
		// fails loud; zeroing it here would manufacture a valid-looking account.
		return provenLower, unknownOrNonLower
	}
	if provenLower < 0 || unknownOrNonLower < 0 {
		// Negative durations have no lawful publication interpretation. Zero is
		// the JSON-omitted absence form; never transfer a negative into another
		// coverage bucket.
		return 0, 0
	}
	if traceQueryPriorityEvidenceHard(caliber) {
		return provenLower, unknownOrNonLower
	}
	unknownOrNonLower += provenLower
	// Addition overflow deliberately stays +Inf so JSON serialization fails.
	return 0, unknownOrNonLower
}

func traceQueryPriorityWakeupEdgeForPublication(edge tracequery.WakeupEdge) tracequery.WakeupEdge {
	return traceQueryPriorityWakeupEdgeForPublicationInUniverse(edge, traceQueryPriorityOpenArtifactUniverse())
}

func traceQueryWakeupEdgeLatencyForPublication(edge tracequery.WakeupEdge) tracequery.WakeupEdge {
	if strings.TrimSpace(edge.LatencyCaliber) == "" {
		edge.LatencyCaliber = tracequery.WakeupEdgeLatencyCaliberSleepStartToSchedWakeup
	}
	return edge
}

func traceQueryPriorityWakeupEdgeForPublicationInUniverse(edge tracequery.WakeupEdge, universe traceQueryPriorityArtifactUniverse) tracequery.WakeupEdge {
	hasClaim := strings.TrimSpace(edge.PriorityRelation) != "" || edge.PriorityInversionCandidate
	if !hasClaim {
		return edge
	}
	wakerSource := strings.TrimSpace(edge.WakerPriorityArtifactSource)
	wakeeSource := strings.TrimSpace(edge.WakeePriorityArtifactSource)
	authorized := traceQueryPriorityEvidenceHard(edge.PriorityRelationCaliber) &&
		traceQueryPriorityEvidenceHard(edge.WakerPrioritySource) &&
		strings.TrimSpace(edge.WakeePriorityAuthority) == "exact_at_point" &&
		edge.WakerPriority > 0 && edge.WakeePriority > 0 &&
		wakerSource == wakeeSource && universe.authorizes(wakerSource)
	if authorized {
		if edge.PriorityInversionCandidate && strings.TrimSpace(edge.PriorityRelation) != "lower_priority_waker" {
			edge.PriorityInversionCandidate = false
		}
		return edge
	}
	edge.PriorityRelation = ""
	edge.PriorityInversionCandidate = false
	return edge
}

// traceQueryPriorityRootEvidenceForPublication removes the reduced-shape
// priority-inversion twins from the model-readable result. RootEvidence does
// not carry PriorityRelationCaliber (nor the gated duration account), so the
// publication boundary cannot distinguish a hard engine witness from a
// legacy/advisory hand-built record. The richer CausalImpacts and
// RootCauseRank lanes are the single proof-bearing authorities and remain
// available; publishing this redundant untyped twin would let its type and
// summary bypass their fail-closed sanitizers.
func traceQueryPriorityRootEvidenceForPublication(roots []tracequery.RootEvidence) []tracequery.RootEvidence {
	if len(roots) == 0 {
		return roots
	}
	published := make([]tracequery.RootEvidence, 0, len(roots))
	for _, root := range roots {
		if runtimeTracePriorityInversionCandidateType(root.Type) {
			continue
		}
		root.MeasurementSources = types.CloneTraceSchedulerMeasurementSources(root.MeasurementSources)
		published = append(published, root)
	}
	return published
}

// traceQueryPriorityEvidencePackForPublication applies the same fail-closed
// rule to EvidencePack. Facts derived from RootEvidence carry the inversion
// token in Predicate; facts derived from RootCauseRank carry it in Object.
// Neither fact shape carries the proof caliber, so both redundant projections
// are omitted and the sanitized structured lanes remain authoritative.
func traceQueryPriorityEvidencePackForPublication(facts []tracequery.EvidenceFact) []tracequery.EvidenceFact {
	if len(facts) == 0 {
		return facts
	}
	published := make([]tracequery.EvidenceFact, 0, len(facts))
	for _, fact := range facts {
		if runtimeTracePriorityInversionCandidateType(fact.Predicate) ||
			runtimeTracePriorityInversionCandidateType(fact.Object) {
			continue
		}
		published = append(published, fact)
	}
	return published
}

func traceQueryPriorityChainForPublication(chain *tracequery.ChainResult) *tracequery.ChainResult {
	return traceQueryPriorityChainForPublicationInUniverse(chain, traceQueryPriorityOpenArtifactUniverse())
}

func traceQueryPriorityChainForPublicationInUniverse(chain *tracequery.ChainResult, universe traceQueryPriorityArtifactUniverse) *tracequery.ChainResult {
	if chain == nil {
		return nil
	}
	published := *chain
	published.Edges = append([]tracequery.WakeupEdge(nil), chain.Edges...)
	for i := range published.Edges {
		published.Edges[i] = traceQueryPriorityWakeupEdgeForPublicationInUniverse(published.Edges[i], universe)
	}
	published.CausalImpacts = append([]tracequery.WakeupCausalImpact(nil), chain.CausalImpacts...)
	for i := range published.CausalImpacts {
		published.CausalImpacts[i] = traceQueryPriorityCausalImpactForPublicationInUniverse(published.CausalImpacts[i], universe)
	}
	published.AggregatedImpacts = append([]tracequery.WakeupCausalAggregate(nil), chain.AggregatedImpacts...)
	for i := range published.AggregatedImpacts {
		published.AggregatedImpacts[i] = traceQueryPriorityCausalAggregateForPublicationInUniverse(published.AggregatedImpacts[i], universe)
	}
	published.RootEvidence = traceQueryPriorityRootEvidenceForPublication(chain.RootEvidence)
	published.Nodes = append([]tracequery.ChainNode(nil), chain.Nodes...)
	for i := range published.Nodes {
		if published.Nodes[i].Impact == nil {
			continue
		}
		impact := traceQueryPriorityCausalImpactForPublicationInUniverse(*published.Nodes[i].Impact, universe)
		if impact.Summary != published.Nodes[i].Impact.Summary {
			published.Nodes[i].Summary = impact.Summary
		}
		published.Nodes[i].Impact = &impact
	}
	return &published
}

func traceQueryPriorityRankForPublication(rank *tracequery.RootCauseRankResult) *tracequery.RootCauseRankResult {
	return traceQueryPriorityRankForPublicationInUniverse(rank, traceQueryPriorityOpenArtifactUniverse())
}

func traceQueryPriorityRankForPublicationInUniverse(rank *tracequery.RootCauseRankResult, universe traceQueryPriorityArtifactUniverse) *tracequery.RootCauseRankResult {
	if rank == nil {
		return nil
	}
	published := *rank
	published.Items = append([]tracequery.RootCauseRankItem(nil), rank.Items...)
	withdrawn := make([]bool, len(published.Items))
	for i := range published.Items {
		published.Items[i], withdrawn[i] = traceQueryRootCauseRankWireItemPublicationInUniverse(published.Items[i], universe)
	}
	published.AbsorbedItems = append([]tracequery.RootCauseRankItem(nil), rank.AbsorbedItems...)
	withdrawnDetail := make([]bool, len(published.AbsorbedItems))
	for i := range published.AbsorbedItems {
		published.AbsorbedItems[i], withdrawnDetail[i] = traceQueryRootCauseRankWireItemPublicationInUniverse(published.AbsorbedItems[i], universe)
	}
	// HMC377 round 10 (batch-owner ruling R-377-10 ①): the gate's typed
	// withdrawal decision is applied once, here, on the published copy: a
	// withdrawn row holds no share and makes no claim, and the engine's one
	// resolver re-runs against this published board. This is the one choke
	// point every consumer reads (the share_claims note and its holder
	// positions, the projection's represented marker and partial share, the
	// gated-share split's withdrawal marker, the renderer's holder words and
	// the ◎ exclusions). A board with no withdrawn row is untouched.
	// HMC377 round 12 (R-377-12 ①): the same re-run decides every
	// lossless-detail pairing again — a detail row whose absorber the gate
	// withdrew, or that the re-run leaves with instants of its own, returns
	// to the published board. HMC377 round 13 (R-377-13 ⑤): the re-run owns
	// the publication's rows — it writes the board and detail rows back into
	// this copy, so no caller can drop them.
	tracequery.WithdrawRankShareHolders(&published, withdrawn, withdrawnDetail)
	return &published
}

// traceQueryPriorityResultForPublication is the single last-mile authority for
// every model-readable trace_query face: payload JSON, compact summary,
// refinement and typed observations. It makes a shallow result copy plus
// private copies of every priority-bearing carrier before fail-closing
// advisory/malformed claims, so callers never mutate the deterministic engine
// result and no one output face can drift from another.
func traceQueryPriorityResultForPublication(result tracequery.Result) tracequery.Result {
	published := result
	universe := traceQueryPriorityArtifactUniverseForResult(result)
	if result.BundleWindowStatsEvidenceCount > 0 {
		start := len(result.EvidencePack) - result.BundleWindowStatsEvidenceCount
		windowStats := traceQueryPriorityEvidencePackForPublication(result.EvidencePack[start:])
		published.EvidencePack = append(traceQueryPriorityEvidencePackForPublication(result.EvidencePack[:start]), windowStats...)
		published.BundleWindowStatsEvidenceCount = len(windowStats)
	} else {
		published.EvidencePack = traceQueryPriorityEvidencePackForPublication(result.EvidencePack)
	}
	published.WakeupChain = traceQueryPriorityChainForPublicationInUniverse(result.WakeupChain, universe)
	published.RootCauseRank = traceQueryPriorityRankForPublicationInUniverse(result.RootCauseRank, universe)
	if result.FrameRootCauseBundle != nil {
		bundle := *result.FrameRootCauseBundle
		bundle.WakeupChain = traceQueryPriorityChainForPublicationInUniverse(result.FrameRootCauseBundle.WakeupChain, universe)
		bundle.RootCauseRank = traceQueryPriorityRankForPublicationInUniverse(result.FrameRootCauseBundle.RootCauseRank, universe)
		published.FrameRootCauseBundle = &bundle
	}
	return published
}

func traceQueryPriorityProofBannerFields(prioritySource, priorityArtifactSource, targetPrioritySource, targetPriorityArtifactSource string, relationArtifactSources []string, caliber, provenLower, unknownOrNonLower string) string {
	var fields []string
	for _, pair := range [][2]string{
		{types.TraceNoteKeyPrioritySource, prioritySource},
		{types.TraceNoteKeyPriorityArtifactSource, priorityArtifactSource},
		{types.TraceNoteKeyTargetPrioritySource, targetPrioritySource},
		{types.TraceNoteKeyTargetPriorityArtifactSource, targetPriorityArtifactSource},
		{types.TraceNoteKeyPriorityRelationArtifactSources, traceQueryPriorityArtifactSourcesValue(relationArtifactSources)},
		{types.TraceNoteKeyPriorityRelationCaliber, caliber},
		{types.TraceNoteKeyPriorityRelationProvenLowerMS, provenLower},
		{types.TraceNoteKeyPriorityRelationUnknownOrNonLowerMS, unknownOrNonLower},
	} {
		if value := strings.TrimSpace(pair[1]); value != "" {
			fields = append(fields, pair[0]+"="+sanitizeForBanner(value))
		}
	}
	if len(fields) == 0 {
		return ""
	}
	return " " + strings.Join(fields, " ")
}

func traceQueryPriorityArtifactSourcesValue(sources []string) string {
	if len(sources) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		source = strings.TrimSpace(source)
		if source != "" {
			seen[source] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return ""
	}
	ordered := make([]string, 0, len(seen))
	for source := range seen {
		ordered = append(ordered, source)
	}
	sort.Strings(ordered)
	return strings.Join(ordered, ",")
}

func traceQueryTypedBoolPtr(v *bool) string {
	if v == nil {
		return ""
	}
	return strconv.FormatBool(*v)
}

func traceQueryBoolPtrBanner(v *bool) string {
	if v == nil {
		return "unknown"
	}
	return strconv.FormatBool(*v)
}

func traceQueryPriorityPair(priority int, class string) string {
	if priority <= 0 && strings.TrimSpace(class) == "" {
		return ""
	}
	if strings.TrimSpace(class) == "" {
		return strconv.Itoa(priority)
	}
	return fmt.Sprintf("%d/%s", priority, sanitizeForBanner(class))
}

func traceQueryCausalityLabel(onChain bool) string {
	if onChain {
		return "on_wakeup_chain"
	}
	return "background"
}

func traceQueryTypedInt64(n int64) string {
	if n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func traceQueryTypedFloat(v float64) string {
	if v <= 0 {
		return ""
	}
	return fmt.Sprintf("%.3f", v)
}

func firstPositiveTraceFloat(values ...float64) float64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

func traceQueryTypedTimeWindow(w tracequery.TimeWindow) string {
	if w.StartTs == 0 && w.EndTs == 0 {
		return ""
	}
	return fmt.Sprintf("%.6f..%.6f", w.StartTs, w.EndTs)
}

// traceQueryTypedPositiveTimestamp renders one positive trace timestamp at
// the engine's µs precision; zero/negative renders empty (the typed-KV
// zero-drop contract — absence never fabricates an anchor).
func traceQueryTypedPositiveTimestamp(ts float64) string {
	if ts <= 0 {
		return ""
	}
	return fmt.Sprintf("%.6f", ts)
}

type traceQueryRequestTarget struct {
	PID         int
	Thread      string
	Source      string
	TargetScope string
}

// traceQueryMaxInheritedPID is the shared Linux PID_MAX_LIMIT sanity cap
// (types.RuntimeTargetMaxPID) — one home for the emit-analysis normalizer, the
// inheritance lane here, and the B1 anchor-election ledger carrier (F4
// 教义统一).
const traceQueryMaxInheritedPID = types.RuntimeTargetMaxPID

func traceQueryApplyRequestModelTarget(ctx *types.BusContext, p traceQueryParams) (traceQueryParams, string) {
	if tracequery.CanonicalViewName(p.View) == tracequery.ViewMeasurements {
		return p, "trace_query_target_inheritance_skipped=measurements; raw resource identity does not imply thread/process ownership"
	}
	if tracequery.CanonicalViewName(p.View) == tracequery.ViewProcessMeasurements || tracequery.CanonicalViewName(p.View) == tracequery.ViewPreferredFrameRate {
		return traceQueryProcessMeasurementTarget(ctx, p)
	}
	if tracequery.CanonicalViewName(p.View) == tracequery.ViewLaunchInstances {
		p, caveat := traceQueryProcessOwnedViewTarget(ctx, p, tracequery.ViewLaunchInstances)
		if p.PID.Int() > 0 {
			p.TargetScope = tracequery.TargetScopeProcess
		}
		return p, caveat
	}
	if tracequery.CanonicalViewName(p.View) == tracequery.ViewCPUStateFrequency {
		return p, "trace_query_target_inheritance_skipped=cpu_state_frequency; control lanes are CPU-owned, not emitter-thread-owned"
	}
	if p.PID.Int() > 0 || strings.TrimSpace(p.Thread) != "" {
		return p, ""
	}
	// In a frame investigation the I/O completion may be emitted by a worker
	// or IRQ thread. An all-emitter endpoint search must survive the target TID
	// recorded by a preceding wait query on this same capture.
	if tracequery.CanonicalViewName(p.View) == tracequery.FallbackViewEventSearch && ctx != nil && ctx.AnalysisIR != nil {
		if sel := ctx.AnalysisIR.RequestModel.NativeFrameSelection; sel != nil && sel.Workbench != nil {
			for _, family := range parseTraceQueryEventTypes(p.EventTypes.Strings()) {
				switch family {
				case tracequery.EventBlockIssue, tracequery.EventBlockComplete, tracequery.EventBlockRemap, tracequery.EventStorage, tracequery.EventFilesystem:
					return p, "trace_query_target_inheritance_skipped=frame_io_endpoints; search includes issuers and completing threads"
				}
			}
		}
	}
	if tracequery.CanonicalViewName(p.View) == tracequery.FallbackViewEventSearch && len(p.EventFieldFilters) > 0 {
		// A payload-field inventory is not an emitter-TID query. Inheriting a
		// prior analysis target would silently hide markers for other emitters.
		// Explicit PID/thread above remains an intentional AND filter.
		return p, "trace_query_target_inheritance_skipped=event_field_filters; payload application identity does not imply emitter TID ownership"
	}
	if globalTypes := traceQueryCPUGlobalEventSearchTypes(p); len(globalTypes) > 0 {
		// CPU frequency/idle/control rows describe a CPU-global state lane. The
		// ftrace row header names whichever task happened to emit the change;
		// inheriting the analysis target would silently turn that incidental
		// emitter into an ownership filter and can manufacture a zero result.
		// Keep the query unscoped and disclose the skipped inheritance. Explicit
		// selectors are rejected earlier in Execute so the two authorities never
		// disagree.
		return p, fmt.Sprintf("trace_query_target_inheritance_skipped=cpu_global_event_search event_types=[%s]; pid/thread would filter emitter identity rather than CPU-state ownership", strings.Join(globalTypes, ","))
	}
	target, ok, lookupApplicable := traceQueryThreadLookup(ctx, p)
	if !lookupApplicable {
		target, ok = traceQuerySingleRuntimeTarget(ctx)
	}
	if !ok {
		return p, traceQueryUntypedTargetHintCaveat(ctx)
	}
	if target.TargetScope == tracequery.TargetScopeProcess {
		return p, "trace_query_target_inheritance_skipped=process_target; an implicit process identity is not an exact thread selector"
	}
	if traceQueryMarkerNavigationSkipsCursor(ctx, p, target) {
		return p, "trace_query_target_inheritance_skipped=marker_navigation; prior exploration cursor is not a marker owner; explicit time/line/name filters are unchanged"
	}
	if target.PID > 0 {
		p.PID = FlexInt(target.PID)
	}
	if target.Thread != "" {
		p.Thread = target.Thread
	}
	return p, traceQueryRequestTargetCaveat(target)
}

// traceQueryCPUGlobalEventSearchTypes returns the exact CPU-state/control
// families whose event rows have no thread ownership semantics. It deliberately
// applies only to event_search: target-scoped window_stats/root-cause views use
// PID to select the analyzed thread while consuming these same events as global
// context, which is correct and must remain allowed.
func traceQueryCPUGlobalEventSearchTypes(p traceQueryParams) []string {
	if tracequery.CanonicalViewName(p.View) != tracequery.FallbackViewEventSearch {
		return nil
	}
	global := tracequery.CPUGlobalEventSearchTypes(parseTraceQueryEventTypes(p.EventTypes.Strings()))
	out := make([]string, 0, len(global))
	for _, eventType := range global {
		out = append(out, string(eventType))
	}
	return out
}

func traceQueryRecordExplicitRuntimeTarget(ctx *types.BusContext, p traceQueryParams) {
	if ctx == nil {
		return
	}
	// SUPP-CORE 修复轮 件4 (2026-07-14): the system supplement's own engine
	// calls must not write their (lane-derived) target back as a model
	// exploration cursor — the feedback loop could flip the exactly-one
	// target determination on a revisit round.
	if ctx.Mutable != nil && ctx.Mutable.SystemTraceSupplementInProgress() {
		return
	}
	pid := p.PID.Int()
	thread := strings.TrimSpace(p.Thread)
	// EVAL-B13-AJ1 (2026-07-31): cursor identity must use the SAME selector
	// grammar as the engine. "CompThread_0-2955" and "pid=2955" are legal
	// spellings of one TID, not two thread-only labels. Keeping their raw
	// spellings here made the deterministic supplement fail no_typed_target
	// under an otherwise exact user window.
	if parsedPID, parsedName, ok := tracequery.ParseThreadSelectorIdentity(thread); ok {
		switch {
		case pid <= 0:
			pid = parsedPID
			thread = parsedName
		case pid == parsedPID:
			thread = parsedName
		}
	}
	if pid <= 0 && thread == "" {
		return
	}
	// CURSORKIND (NW-02 残余①, 2026-07-24): the schema's bare pid is an exact
	// thread TID (target_scope defaults to thread) — only an EXPLICIT
	// target_scope=process may mint a process-kind cursor. Since Batch1 the
	// cursor Kind carries scope into the frame-bundle supplement, so a
	// pid-only process default would silently upgrade an exact-TID
	// investigation to process scope (thread/未知不升级 invariant).
	kind := types.RuntimeTargetKindThread
	if strings.EqualFold(strings.TrimSpace(p.TargetScope), tracequery.TargetScopeProcess) {
		kind = types.RuntimeTargetKindProcess
	}
	target := types.RuntimeTarget{
		Kind:       kind,
		PID:        pid,
		Thread:     thread,
		Source:     traceQueryExplicitToolCallTargetSource,
		Confidence: 1,
	}
	if !target.Active() {
		return
	}
	if ctx.AnalysisIR != nil {
		ctx.AnalysisIR.RequestModel.RuntimeTargets = traceQueryAppendRuntimeTarget(ctx.AnalysisIR.RequestModel.RuntimeTargets, target)
	}
	if ctx.Mutable != nil {
		if rm := ctx.Mutable.RequestModel(); rm != nil {
			before := len(rm.RuntimeTargets)
			rm.RuntimeTargets = traceQueryAppendRuntimeTarget(rm.RuntimeTargets, target)
			if len(rm.RuntimeTargets) != before {
				ctx.Mutable.SetRequestModel(*rm)
			}
		}
	}
}

// traceQueryExplicitToolCallTargetSource marks RuntimeTargets recorded from
// explicit trace_query tool-call pid/thread parameters — the model's own
// exploration cursor, as opposed to analyzer-pinned user-focus targets. Alias
// of the promoted types-layer constant (types.RuntimeTargetSourceExplicitToolCall)
// so the ledger B1 anchor election and this recovery lane share ONE exclusion
// key.
const traceQueryExplicitToolCallTargetSource = types.RuntimeTargetSourceExplicitToolCall

// analyzerPinnedFocusThreadPID returns the analyzer-pinned user-focus thread
// pid from the typed RuntimeTargets lane (the H4 BusContext channel; RN-14b
// §7.9). Explicit trace_query tool-call targets are excluded — they track
// where the model is currently looking, not what the user asked about. The
// focus must be unambiguous: exactly one distinct pinned pid, or, when
// several pinned targets exist, exactly one with the typed source
// "user_explicit". Anything else returns false — this feeds soft recovery
// hints only, and a guessed focus would be worse than none.
func analyzerPinnedFocusThreadPID(ctx *types.BusContext) (int, bool) {
	if ctx == nil {
		return 0, false
	}
	var pinned []types.RuntimeTarget
	collect := func(rm *types.RequestModel) {
		if rm == nil {
			return
		}
		for _, target := range rm.RuntimeTargets {
			if target.PID <= 0 || target.PID > traceQueryMaxInheritedPID {
				continue
			}
			if types.RuntimeTargetIsExplorationCursorSource(target.Source) {
				continue
			}
			pinned = append(pinned, target)
		}
	}
	if ctx.AnalysisIR != nil {
		collect(&ctx.AnalysisIR.RequestModel)
	}
	if ctx.Mutable != nil {
		collect(ctx.Mutable.RequestModel())
	}
	distinct := map[int]bool{}
	userExplicit := map[int]bool{}
	for _, target := range pinned {
		distinct[target.PID] = true
		if strings.TrimSpace(target.Source) == "user_explicit" {
			userExplicit[target.PID] = true
		}
	}
	if len(distinct) == 1 {
		for pid := range distinct {
			return pid, true
		}
	}
	if len(userExplicit) == 1 {
		for pid := range userExplicit {
			return pid, true
		}
	}
	return 0, false
}

func traceQueryAppendRuntimeTarget(existing []types.RuntimeTarget, target types.RuntimeTarget) []types.RuntimeTarget {
	if !target.Active() {
		return existing
	}
	key := traceQueryRuntimeTargetKey(target)
	for index, current := range existing {
		if traceQueryRuntimeTargetKey(current) == key {
			return existing
		}
		// Cursor entries are model exploration locations, so equivalent legal
		// selector spellings for the same positive PID are one identity. Merge
		// only within this provenance lane and kind; user-pinned targets are
		// never rewritten. A name adds display precision, while two genuinely
		// different names conservatively collapse to pid-only. Distinct PIDs
		// remain separate and therefore keep the supplement fail-closed.
		if types.RuntimeTargetIsExplorationCursorSource(target.Source) &&
			types.RuntimeTargetIsExplorationCursorSource(current.Source) &&
			types.NormalizeRuntimeTargetKind(current.Kind) == types.NormalizeRuntimeTargetKind(target.Kind) &&
			current.PID > 0 && current.PID == target.PID {
			merged := append([]types.RuntimeTarget(nil), existing...)
			currentName := strings.TrimSpace(current.Thread)
			targetName := strings.TrimSpace(target.Thread)
			switch {
			case currentName == "":
				merged[index].Thread = targetName
			case targetName == "":
				// Keep the existing, more informative name.
			case !strings.EqualFold(currentName, targetName):
				merged[index].Thread = ""
			}
			if target.Confidence > merged[index].Confidence {
				merged[index].Confidence = target.Confidence
			}
			return merged
		}
	}
	return append(existing, target)
}

func traceQueryRuntimeTargetKey(target types.RuntimeTarget) string {
	return fmt.Sprintf("%s:%d:%s", types.NormalizeRuntimeTargetKind(target.Kind), target.PID, strings.ToLower(strings.TrimSpace(target.Thread)))
}

func traceQuerySingleRuntimeTarget(ctx *types.BusContext) (traceQueryRequestTarget, bool) {
	if ctx == nil {
		return traceQueryRequestTarget{}, false
	}
	if ctx.AnalysisIR != nil {
		if target, ok := traceQuerySingleRuntimeTargetFromRequestModel(&ctx.AnalysisIR.RequestModel); ok {
			return target, true
		}
		for _, target := range ctx.AnalysisIR.RequestModel.RuntimeTargets {
			if target.Active() {
				return traceQueryRequestTarget{}, false
			}
		}
	}
	if ctx.Mutable != nil {
		if target, ok := traceQuerySingleRuntimeTargetFromRequestModel(ctx.Mutable.RequestModel()); ok {
			return target, true
		}
	}
	return traceQueryRequestTarget{}, false
}

func traceQueryTypedRuntimeTargetSafe(target traceQueryRequestTarget) bool {
	if target.PID < 0 || target.PID > traceQueryMaxInheritedPID {
		return false
	}
	if strings.TrimSpace(target.Thread) == "" {
		return target.PID > 0
	}
	if len(target.Thread) > 120 || strings.ContainsAny(target.Thread, "\n\r\t/\\") {
		return false
	}
	return true
}

func traceQueryRequestTargetCaveat(target traceQueryRequestTarget) string {
	parts := []string{"trace_query_target_inherited=true"}
	if target.PID > 0 {
		parts = append(parts, fmt.Sprintf("pid=%d", target.PID))
	}
	if target.Thread != "" {
		parts = append(parts, fmt.Sprintf("thread=%q", target.Thread))
	}
	if target.Source != "" {
		parts = append(parts, "source="+target.Source)
	}
	parts = append(parts, "reason=single typed request target was preserved because the tool call omitted pid/thread")
	return strings.Join(parts, "; ")
}

func traceQueryJoinCallCaveats(items ...string) string {
	var out []string
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return strings.Join(out, "\n")
}

func traceQueryUntypedTargetHintCaveat(ctx *types.BusContext) string {
	// Follow the same request-source precedence as single-target inheritance.
	// Multiple typed candidates are not missing analyzer declarations. This
	// diagnostic must not ask the model to recreate already accepted targets or
	// imply that an intentionally broad query needs a target to succeed.
	var request *types.RequestModel
	if ctx != nil {
		if ctx.AnalysisIR != nil {
			for _, target := range ctx.AnalysisIR.RequestModel.RuntimeTargets {
				if target.Active() {
					request = &ctx.AnalysisIR.RequestModel
					break
				}
			}
		}
		if request == nil && ctx.Mutable != nil {
			request = ctx.Mutable.RequestModel()
		}
	}
	if request != nil {
		for _, target := range request.RuntimeTargets {
			if _, valid := traceQuerySingleRuntimeTargetFromRequestModel(&types.RequestModel{RuntimeTargets: []types.RuntimeTarget{target}}); valid {
				return "trace_query_target_not_inherited=true; reason=typed target candidates did not resolve to one inheritable selector; no implicit pid/thread filter was applied; unscoped queries remain valid, and an explicit pid/thread is needed only when narrowing to a particular subject is intended"
			}
		}
	}
	if !traceQueryHasUntypedTargetHints(ctx) {
		return ""
	}
	return "trace_query_target_not_inherited=true; reason=only untyped analyzer target strings were present; pass pid/thread explicitly or provide request_model.runtime_targets for typed inheritance"
}

func traceQueryHasUntypedTargetHints(ctx *types.BusContext) bool {
	if ctx == nil {
		return false
	}
	if ctx.AnalysisIR != nil && traceQueryRequestModelHasUntypedTargetHints(&ctx.AnalysisIR.RequestModel) {
		return true
	}
	if ctx.Mutable != nil && traceQueryRequestModelHasUntypedTargetHints(ctx.Mutable.RequestModel()) {
		return true
	}
	return false
}

func traceQueryRequestModelHasUntypedTargetHints(rm *types.RequestModel) bool {
	if rm == nil {
		return false
	}
	return len(rm.AnalyzerHints.ExactTargets) > 0 ||
		len(rm.AnalyzerHints.MentionedEntities) > 0 ||
		len(rm.AnalyzerHints.PrimaryEntities) > 0 ||
		len(rm.AnalyzerHints.Entities) > 0
}
