package tracequery

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
)

// This file is the single source of truth for per-view trace_query result-row
// budgets (E4). Every numeric value here is a literal consolidation of caps
// that already shipped — changing any of them changes model-visible result
// width, which historically (3bde10fa) pushed the model to abandon trace_query
// for grep, so TestViewCapacityTablePinsCurrentBehavior pins them and any
// future change must be a deliberate test edit. The per-call index budgets
// (defaultTraceIndexMaxEvents 250K, tool-side 512MiB scoped byte budget) are
// deliberately NOT in this table: they belong to the C3/Gap3 index ladder and
// bound a different stage (parse-time index growth, not result rows).

// Canonical fallback tokens for the C3 recovery surfaces. Both the engine's
// IndexEventLimitError.RecoveryParams and the tool-side guard/index-limit
// refinements interpolate these, so the two surfaces cannot drift.
const (
	// FallbackViewEventSearch is the C3 streaming escape hatch: event_search
	// scans without materializing the in-memory event index, so every budget
	// or scope failure can steer to it. It must never itself be told to
	// switch views on over-capacity (133520c1) — its over-cap remedy is a
	// narrower window or a concrete limit, encoded by its empty FallbackView.
	FallbackViewEventSearch = "event_search"
	// FallbackParentCoverageStateCluster is the C3 dense-window parent
	// coverage mode published as parent_coverage by the index-limit
	// refinement (StreamStateCluster, not a query view).
	FallbackParentCoverageStateCluster = "stream_state_cluster"
)

// StreamStateClusterDefaultMax bounds the per-state Top-N rows of the C3
// StreamStateCluster fallback (tool call site and the function's own floor).
const StreamStateClusterDefaultMax = 8

// sharedDefaultResultLimit is normalizeQuery's shared Limit default. It is
// view-independent on purpose: per-view hard clamps (MaxLimit below) apply on
// top of it, so e.g. scheduler_latency_stats' effective default stays
// min(40,20)=20. Introducing per-view defaults here would silently change
// those effective values.
const sharedDefaultResultLimit = 40

// spanWindowFloorLimit is FindSpanWindows' floor when a caller passes max<=0
// directly (bypassing normalizeQuery's shared default).
const spanWindowFloorLimit = 8

// Business-tree display budgets are independent of the legacy TraceSpans
// Top-N lens and of Query.Limit. Compute inclusive/self costs over the full
// observed stack before truncating nodes or disconnected account segments;
// the native result discloses both omitted counts.
const (
	TraceMarkerTreeNodeLimit    = 32
	TraceMarkerTreeSegmentLimit = 16
)

// Accepted IO member witnesses have their own display budget. All admitted
// pairs still contribute to the numeric sweep, independently of this cap,
// legacy latency Top-N, chronological depth segments, and Query.Limit.
const IOInFlightMemberLimit = 16

// Independent display budgets; full accepted scheduler populations are
// accumulated before publishing any of these bounded lenses.
const (
	SchedulerConcurrencyMemberLimit = 16
	SchedulerConcurrencyDepthLimit  = 32
	SchedulerConcurrencyBucketLimit = 32
)

// IO activity summaries consume all admitted endpoint events before these
// independent group / chronological-bucket display limits are applied.
const (
	IOActivityGroupLimit  = 16
	IOActivityBucketLimit = 32
)

// Wakeup-chain recursion caps.
//
// CHAIN-BUDGET (user ruling 2026-07-18, onchain_fix_spec 预算尺度裁定): the
// O10 "raising MaxBranches is deferred pending real cases" freeze is
// SUPERSEDED — the real cases arrived. Measured on the real traces (probe
// 2026-07-18, main 5b891792b): tieba 59566 had 12 qualifying depth-0 segments
// against the old cap of 8, and ALL 4 dropped segments carried real
// sched_wakeup edges — the 20.7%/26.0% reverse-form leak
// (onchain_segment_audit_20260718.md) was ENTIRELY the depth-0 cap; donghu
// 17267 needed 13. MaxBranches now also caps the per-node segment expansions
// at every depth (top-1 guaranteed + budget-gated extras), and the global
// MaxChainNodes budget below bounds total chain growth, so the per-node cap
// no longer needs to be the only defense. 16 covers the measured demand
// (12/13) with headroom; donghu 2955's 28 qualifying segments stay
// deliberately capped (够用即止) with the honest dropped-segment caveat.
const (
	wakeupChainDefaultMaxDepth    = 10
	wakeupChainDefaultMaxBranches = 16
)

// wakeupChainDefaultMaxChainNodes is the CHAIN-BUDGET global chain-node
// budget (user ruling 2026-07-18): the admission gate for EXTRA sleep-segment
// expansions (per-node top-2..k, ordered by wall-clock value). The guaranteed
// tier — depth-0 top-MaxBranches branches, each recursing its single most
// interesting interval per node (the pre-CHAIN-BUDGET behavior) — is
// deliberately NOT gated by this budget: with the budget at its floor the
// chain degenerates byte-identically to the legacy shape, modulo the single
// budget disclosure caveat (退化恒等 pin). An
// extra expansion is admitted only while len(nodes) is below this budget;
// candidates left behind are disclosed by the typed
// chain_expansion_budget_reached caveat. 96 ≈ 4× the largest measured
// guaranteed-tier chain (donghu 2955: 36 nodes at the old caps), bounding
// worst-case build cost while letting every measured real-trace extras
// inventory (≤6 segments) expand fully.
const wakeupChainDefaultMaxChainNodes = 96

// WakeupChainExtraSegmentFloorMs is the CHAIN-BUDGET value floor for EXTRA
// sleep-segment expansion candidates (价值地板, user ruling 2026-07-18):
// a segment competes for extra-expansion budget only at/above
// max(MinDurationMs, this floor). The guaranteed top-1 lane keeps the plain
// MinDurationMs floor (degenerate identity), so lowering min_duration_ms
// below 1ms sharpens the primary spine without flooding the budget frontier
// with sub-millisecond noise segments.
const WakeupChainExtraSegmentFloorMs = 1.0

// Typed compaction dimensions. One label per truncated row family so the
// refinement layer can name what was cut without parsing caveat prose.
const (
	CompactionDimensionCandidates = "candidates"
	CompactionDimensionEdges      = "edges"
	CompactionDimensionSpans      = "spans"
	CompactionDimensionIntervals  = "intervals"
	CompactionDimensionEvents     = "events"
	CompactionDimensionPeers      = "peers"
	CompactionDimensionPhaseSpans = "phase_spans"
	CompactionDimensionBuckets    = "buckets"
)

// ViewCapacity is one row of the per-view capacity table.
type ViewCapacity struct {
	View string
	// Execution is an explicit adapter declaration, separate from result budgets.
	Execution ViewExecutionMode
	// DefaultLimit is the effective row cap when the caller passes limit<=0
	// (normalizeQuery's shared default, then MaxLimit clamps on top).
	DefaultLimit int
	// MaxLimit is the hard upper clamp on the emitted row count; 0 means the
	// view honors the requested limit without an upper clamp.
	MaxLimit int
	// FloorLimit is the fallback cap for call sites that pass max<=0 without
	// going through normalizeQuery (span_window's FindSpanWindows floor).
	FloorLimit int
	// Dimension names the row family the limit truncates.
	Dimension string
	// HeavyView marks views that expand scheduler/resource aggregates and
	// need a bounded time/line/span/pattern scope on large traces.
	HeavyView bool
	// RelationScoped marks views whose event consumption is a provable
	// subset of the target pid's threads, their transitive scheduler wakers,
	// and binder rows — the only views for which relation-scope index
	// pruning is complete (verified design w9ffnwv29).
	RelationScoped bool
	// Composite marks bundle views that assemble multiple sub-views; their
	// row budgets live on the sub-view entries.
	Composite bool
	// FallbackView is the behaviorally-established recovery view on
	// over-capacity / unbounded-scope failures. Empty for event_search: it
	// IS the C3 escape hatch and must never be told to leave itself.
	FallbackView string
	// FallbackEventTypes are the discovery filters that accompany
	// FallbackView (the heavy-view guard's event_search+trace_mark shape).
	FallbackEventTypes []string
	// MaxDepth / MaxBranches are the wakeup_chain recursion caps. MaxBranches
	// truncation stays caveat-only (O10), and since CHAIN-BUDGET (2026-07-18)
	// MaxBranches also caps the per-node segment expansions at every depth.
	MaxDepth    int
	MaxBranches int
	// MaxChainNodes is the CHAIN-BUDGET (2026-07-18) global chain-node
	// budget: the admission gate for extra (top-2..k) sleep-segment
	// expansions. The guaranteed top-1 tier is never gated by it.
	MaxChainNodes int
	// Advisory window_stats sub-caps. These document literals that stay at
	// their call sites (they are not consumed by any clamp path here); the
	// generic/semantic trace-mark caps are DELIBERATELY two entries — v7 O1
	// reserved semantic-class spans their own slots so a short JIT/verify
	// span is not evicted by longer generic spans, and collapsing them into
	// one number would revert that. Spans classified only by the platform
	// vocabulary have a third, separate entry for the same reason: they must
	// never take one of the built-in semantic seats.
	AdvisoryBackgroundThreads              int
	AdvisoryBackgroundProcesses            int
	AdvisoryGenericTraceMarkSpans          int
	AdvisorySemanticTraceMarkSpans         int
	AdvisoryPlatformSemanticTraceMarkSpans int
}

// ViewCompaction is the typed record of one result truncation, published on
// Result.Compactions alongside the existing prose caveat (caveats stay
// verbatim — tests and §7.11 consumers pin them). Total==0 means the producer
// stopped scanning at the cap and the true total is unknown (indexed
// event_search). LastEmittedTs/LastEmittedLine come from the final emitted
// row and are what make concrete window-split suggestions possible.
type ViewCompaction struct {
	View            string  `json:"view"`
	Dimension       string  `json:"dimension,omitempty"`
	Total           int     `json:"total,omitempty"`
	Emitted         int     `json:"emitted"`
	LastEmittedTs   float64 `json:"last_emitted_ts,omitempty"`
	LastEmittedLine int     `json:"last_emitted_line,omitempty"`
}

var viewCapacityTable = map[string]ViewCapacity{
	ViewPacketTCPHandshakes: {View: ViewPacketTCPHandshakes, Execution: ExecutionStreamingPacket, DefaultLimit: pcapinput.DefaultLimit, MaxLimit: pcapinput.MaxLimit, Dimension: CompactionDimensionEvents},
	ViewPacketTCPOverlaps:   {View: ViewPacketTCPOverlaps, Execution: ExecutionStreamingPacket, DefaultLimit: pcapinput.DefaultLimit, MaxLimit: pcapinput.MaxLimit, Dimension: CompactionDimensionEvents},
	ViewPacketTCPFirstByte:  {View: ViewPacketTCPFirstByte, Execution: ExecutionStreamingPacket, DefaultLimit: pcapinput.DefaultLimit, MaxLimit: pcapinput.MaxLimit, Dimension: CompactionDimensionEvents},
	ViewPacketTCPThroughput: {View: ViewPacketTCPThroughput, Execution: ExecutionStreamingPacket, DefaultLimit: pcapinput.DefaultLimit, MaxLimit: pcapinput.MaxLimit, Dimension: CompactionDimensionEvents},
	ViewPacketDNS:           {View: ViewPacketDNS, Execution: ExecutionStreamingPacket, DefaultLimit: pcapinput.DefaultLimit, MaxLimit: pcapinput.MaxLimit, Dimension: CompactionDimensionEvents},
	ViewPacketFlows:         {View: ViewPacketFlows, Execution: ExecutionStreamingPacket, DefaultLimit: pcapinput.DefaultLimit, MaxLimit: pcapinput.MaxLimit, Dimension: CompactionDimensionEvents},
	ViewPacketInventory:     {View: ViewPacketInventory, Execution: ExecutionStreamingPacket, DefaultLimit: pcapinput.DefaultLimit, MaxLimit: pcapinput.MaxLimit, Dimension: CompactionDimensionEvents},
	ViewPerfSamplingTree:    {View: ViewPerfSamplingTree, Execution: ExecutionIndexedTrace, DefaultLimit: 64, MaxLimit: 256, Dimension: CompactionDimensionEvents},
	ViewTransactionHandoffs: {View: ViewTransactionHandoffs, Execution: ExecutionIndexedTrace, DefaultLimit: sharedDefaultResultLimit, MaxLimit: TransactionHandoffsLimit, Dimension: CompactionDimensionEvents},
	ViewProcessMeasurements: {View: ViewProcessMeasurements, Execution: ExecutionIndexedTrace, DefaultLimit: sharedDefaultResultLimit, MaxLimit: ProcessMeasurementsLimit, Dimension: CompactionDimensionIntervals},
	ViewMeasurements:        {View: ViewMeasurements, Execution: ExecutionIndexedTrace, DefaultLimit: sharedDefaultResultLimit, MaxLimit: MeasurementsLimit, Dimension: CompactionDimensionIntervals},
	ViewPreferredFrameRate:  {View: ViewPreferredFrameRate, Execution: ExecutionIndexedTrace, DefaultLimit: sharedDefaultResultLimit, MaxLimit: PreferredFrameRateSeriesLimit, Dimension: CompactionDimensionIntervals},
	ViewLaunchInstances:     {View: ViewLaunchInstances, Execution: ExecutionIndexedTrace, DefaultLimit: LaunchInstancesInstanceCap, MaxLimit: LaunchInstancesInstanceCap, Dimension: CompactionDimensionCandidates},
	ViewRenderingCandidates: {View: ViewRenderingCandidates, Execution: ExecutionIndexedTrace, DefaultLimit: sharedDefaultResultLimit, MaxLimit: RenderingCandidatesLimit, Dimension: CompactionDimensionCandidates, HeavyView: true, FallbackView: FallbackViewEventSearch, FallbackEventTypes: []string{string(EventTraceMark)}},
	ViewResourceStack:       {View: ViewResourceStack, Execution: ExecutionIndexedTrace, DefaultLimit: sharedDefaultResultLimit, MaxLimit: 40, Dimension: CompactionDimensionEvents},
	ViewCPUStateFrequency: {
		Execution: ExecutionIndexedTrace,
		View:      ViewCPUStateFrequency, DefaultLimit: sharedDefaultResultLimit,
		Dimension: CompactionDimensionIntervals,
	},
	"process_profile": {
		Execution: ExecutionIndexedTrace,
		View:      "process_profile", DefaultLimit: sharedDefaultResultLimit, MaxLimit: 40,
		HeavyView: true, FallbackView: FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventSchedSwitch)},
	},
	"event_search": {
		Execution:    ExecutionIndexedTrace,
		View:         "event_search",
		DefaultLimit: sharedDefaultResultLimit,
		Dimension:    CompactionDimensionEvents,
	},
	// window_sweep is a streaming coverage scan (§4.7 W3): like event_search
	// it never materializes the in-memory event index, so it stays non-heavy
	// and never needs a fallback view. DefaultLimit is the hotspot top-K; the
	// coverage-table fold is annotated via caveats, deliberately NOT via
	// Compactions (a typed compaction would trigger the result_compacted
	// refinement and steer the model back into window splitting — the exact
	// loop this view exists to break).
	ViewFrameCatalog: {View: ViewFrameCatalog, Execution: ExecutionStreamingTrace, DefaultLimit: 40, MaxLimit: 80, Dimension: CompactionDimensionPhaseSpans},
	ViewWindowSweep: {
		Execution:    ExecutionStreamingTrace,
		View:         ViewWindowSweep,
		DefaultLimit: WindowSweepDefaultTopK,
		Dimension:    CompactionDimensionBuckets,
	},
	"span_window": {
		Execution:          ExecutionIndexedTrace,
		View:               "span_window",
		DefaultLimit:       sharedDefaultResultLimit,
		FloorLimit:         spanWindowFloorLimit,
		Dimension:          CompactionDimensionSpans,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"thread_timeline": {
		Execution:          ExecutionIndexedTrace,
		View:               "thread_timeline",
		HeavyView:          true,
		RelationScoped:     true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"window_stats": {
		Execution:                              ExecutionIndexedTrace,
		View:                                   "window_stats",
		HeavyView:                              true,
		FallbackView:                           FallbackViewEventSearch,
		FallbackEventTypes:                     []string{string(EventTraceMark)},
		AdvisoryBackgroundThreads:              4,
		AdvisoryBackgroundProcesses:            8,
		AdvisoryGenericTraceMarkSpans:          8,
		AdvisorySemanticTraceMarkSpans:         traceMarkSemanticSpanCap,
		AdvisoryPlatformSemanticTraceMarkSpans: traceMarkPlatformSemanticSpanCap,
	},
	"perf_stats": {
		Execution:          ExecutionIndexedTrace,
		View:               "perf_stats",
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"perf_timeline": {
		Execution:          ExecutionIndexedTrace,
		View:               "perf_timeline",
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"trace_perf_bundle": {
		Execution:          ExecutionIndexedTrace,
		View:               "trace_perf_bundle",
		HeavyView:          true,
		Composite:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"scheduler_latency_stats": {
		Execution:          ExecutionIndexedTrace,
		View:               "scheduler_latency_stats",
		DefaultLimit:       20,
		MaxLimit:           20,
		Dimension:          CompactionDimensionIntervals,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"ipc_graph": {
		Execution:          ExecutionIndexedTrace,
		View:               "ipc_graph",
		DefaultLimit:       sharedDefaultResultLimit,
		Dimension:          CompactionDimensionEdges,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"wakeup_chain": {
		Execution:          ExecutionIndexedTrace,
		View:               "wakeup_chain",
		HeavyView:          true,
		RelationScoped:     true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
		MaxDepth:           wakeupChainDefaultMaxDepth,
		MaxBranches:        wakeupChainDefaultMaxBranches,
		MaxChainNodes:      wakeupChainDefaultMaxChainNodes,
	},
	"root_cause_rank": {
		Execution:          ExecutionIndexedTrace,
		View:               "root_cause_rank",
		DefaultLimit:       12,
		MaxLimit:           12,
		Dimension:          CompactionDimensionCandidates,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"frame_root_cause_bundle": {
		Execution:          ExecutionIndexedTrace,
		View:               "frame_root_cause_bundle",
		HeavyView:          true,
		Composite:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"critical_blocking_calls": {
		Execution:          ExecutionIndexedTrace,
		View:               "critical_blocking_calls",
		DefaultLimit:       20,
		MaxLimit:           20,
		Dimension:          CompactionDimensionCandidates,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"interaction_stats": {
		Execution:          ExecutionIndexedTrace,
		View:               "interaction_stats",
		DefaultLimit:       20,
		MaxLimit:           20,
		Dimension:          CompactionDimensionPeers,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"frame_window": {
		Execution:          ExecutionIndexedTrace,
		View:               "frame_window",
		DefaultLimit:       20,
		MaxLimit:           20,
		Dimension:          CompactionDimensionPhaseSpans,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"render_pipeline": {
		Execution:          ExecutionIndexedTrace,
		View:               "render_pipeline",
		DefaultLimit:       20,
		MaxLimit:           20,
		Dimension:          CompactionDimensionPhaseSpans,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"frame_timeline": {
		Execution:          ExecutionIndexedTrace,
		View:               "frame_timeline",
		DefaultLimit:       20,
		MaxLimit:           20,
		Dimension:          CompactionDimensionPhaseSpans,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"frame_flow": {
		Execution:          ExecutionIndexedTrace,
		View:               "frame_flow",
		DefaultLimit:       20,
		MaxLimit:           20,
		Dimension:          CompactionDimensionPhaseSpans,
		HeavyView:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"recipe": {
		Execution:          ExecutionIndexedTrace,
		View:               "recipe",
		HeavyView:          true,
		Composite:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
	"evidence_pack": {
		Execution:          ExecutionIndexedTrace,
		View:               "evidence_pack",
		HeavyView:          true,
		Composite:          true,
		FallbackView:       FallbackViewEventSearch,
		FallbackEventTypes: []string{string(EventTraceMark)},
	},
}

// CanonicalViewNames returns the sorted canonical view-name universe of the
// capacity table — the ONE exported view enumerator (TDIAG B1, §28.13,
// real_trace_campaign_20260705.md, 2026-07-09). Derived from
// viewCapacityTable's keys so it can never drift from the engine's real view
// set: adding/renaming a view in the table changes this list in the same
// edit. Deterministic consumers (tracediag collection scripts) validate their
// step "view" field against exactly this list; aliases stay out by
// construction (the table keys are canonical).
func CanonicalViewNames() []string {
	out := make([]string, 0, len(viewCapacityTable))
	for name := range viewCapacityTable {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// CanonicalViewName resolves the empty-view default and the caller-facing
// view aliases normalizeQuery accepts, so capacity lookups, normalizeQuery,
// and the tool layer agree on one name.
func CanonicalViewName(view string) string {
	view = strings.TrimSpace(view)
	switch view {
	case "":
		return "event_search"
	case "frame_bundle", "frame_rootcause_bundle", "frame_root_cause":
		return "frame_root_cause_bundle"
	}
	return view
}

// ValidateViewName checks the execution boundary against the same closed view
// universe as capacity lookup. Defaults and established engine aliases remain
// valid; an unknown name must not silently select another query operation.
func ValidateViewName(view string) error {
	if _, ok := viewCapacityTable[CanonicalViewName(view)]; ok {
		return nil
	}
	return fmt.Errorf("unsupported view %q; valid views: %s", strings.TrimSpace(view), strings.Join(CanonicalViewNames(), ", "))
}

// ViewCapacityFor returns the capacity row for a (possibly aliased) view.
// Unknown views get a zero row with only the canonical name set, matching the
// old switch defaults (not heavy, not relation-scoped, no clamp).
func ViewCapacityFor(view string) ViewCapacity {
	capacity, ok := viewCapacityTable[CanonicalViewName(view)]
	if !ok {
		return ViewCapacity{View: CanonicalViewName(view)}
	}
	// Copy the slice so callers converting FallbackEventTypes into their own
	// parameter carriers cannot mutate the table entry.
	capacity.FallbackEventTypes = append([]string(nil), capacity.FallbackEventTypes...)
	return capacity
}

// IsHeavyView reports whether a view expands scheduler/resource aggregates
// and therefore needs a bounded scope on large traces (the former tool-side
// switch list, now table-driven). The two streaming channels — event_search
// and window_sweep — are deliberately NOT heavy: they never materialize the
// in-memory event index.
func IsHeavyView(view string) bool {
	return ViewCapacityFor(view).HeavyView
}

// RelationScopedView reports whether relation-scope index pruning is complete
// for a view (verified design w9ffnwv29: only thread_timeline/wakeup_chain).
func RelationScopedView(view string) bool {
	return ViewCapacityFor(view).RelationScoped
}

// ClampLimit applies the view's clamp rule to a requested limit,
// byte-identical to the historical per-site literals: for clamped views,
// limit<=0 or limit>MaxLimit collapses to MaxLimit; unclamped views only
// substitute DefaultLimit for limit<=0.
func (c ViewCapacity) ClampLimit(limit int) int {
	if c.MaxLimit > 0 && (limit <= 0 || limit > c.MaxLimit) {
		return c.MaxLimit
	}
	if limit <= 0 {
		return c.DefaultLimit
	}
	return limit
}

// ClampMaxDepth applies the recursion ceiling recorded on this capacity row.
// A zero ceiling means the view has no depth-shaped resource parameter.
func (c ViewCapacity) ClampMaxDepth(depth int) int {
	if c.MaxDepth <= 0 {
		return depth
	}
	if depth <= 0 || depth > c.MaxDepth {
		return c.MaxDepth
	}
	return depth
}

// ClampMaxBranches is the branch-count twin of ClampMaxDepth.
func (c ViewCapacity) ClampMaxBranches(branches int) int {
	if c.MaxBranches <= 0 {
		return branches
	}
	if branches <= 0 || branches > c.MaxBranches {
		return c.MaxBranches
	}
	return branches
}

// ClampMaxChainNodes is the CHAIN-BUDGET global-node-budget twin of
// ClampMaxBranches: unset/zero collapses to the table default, larger
// requests clamp to it, and any explicit 1..default value is honored (1 is
// the tightest tier — no extra expansion ever admits, the 退化恒等 pin's
// configuration).
func (c ViewCapacity) ClampMaxChainNodes(nodes int) int {
	if c.MaxChainNodes <= 0 {
		return nodes
	}
	if nodes <= 0 || nodes > c.MaxChainNodes {
		return c.MaxChainNodes
	}
	return nodes
}
