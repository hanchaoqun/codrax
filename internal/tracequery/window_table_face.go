package tracequery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// WindowTableFaces are the engine's typed keys for the window-scoped faces a
// Run published (§391 T1). A face key names exactly the inputs the face's
// computation reads: the normalized query with only the fields proven unread
// by that computation removed (windowFaceQueryOf), plus, where the face can
// differ by computation lane, that lane. Two Runs over one index slice whose
// keys are equal published the same face: the key is computed from inputs,
// never from the published rows. An empty key means "not keyable" — every
// consumer then keeps the publication's own per-call identity.
type WindowTableFaces struct {
	// Stats keys res.WindowStats for every family the anchored rank lane
	// leaves unchanged (§29.61.10: the exported faces of the plain and the
	// anchored sweep are identical except for which spans hold the platform
	// vocabulary seats when that pool overflows).
	Stats string
	// StatsLane adds the computation lane (plain, or anchored with the
	// chain's typed anchor windows): span/business/mark families key here.
	StatsLane string
	// StatsView adds the canonical view: the in-flight IO census is
	// collected only for window_stats (buildIOInFlightStats reads q.View).
	StatsView string
	// Target keys the target account and the native target timeline (a
	// thread_timeline view's own returned timeline is published only with
	// the account admitted from it, admission "returned_timeline"): the
	// admission branch (which reads q.View), the canonical query, the
	// resolved thread and window, and the stats it read, by lane (its
	// running-work measurement reads the lane-keyed span families; "" when
	// the Run published no stats).
	Target string
	// Launch keys the launch_instances view (launch_instances_exec.go): the
	// physical source generation, the launch protocol table version, the
	// parse flavor hint, the pid and the effective window — the only inputs
	// its projection reads.
	Launch string
}

// WindowTableFaces returns the typed face keys of this result.
func (r Result) WindowTableFaces() WindowTableFaces { return r.windowFaces }

// windowFaceQuery is Query minus the fields no window-scoped face reads.
// Removed, with every read site (cd1c345d5):
//   - View: the face computations never branch on it (targetWindowTimeline
//     clears it; ComputeWindowStats' only reader is buildIOInFlightStats, keyed
//     separately by StatsView); its normalization effects land in the other
//     fields kept below; the target admission branch is keyed in Target.
//   - IncludeWindowStats, windowStatsSpecified: read only by Run's
//     wakeup_chain gate and normalizeQuery (whether the face is published).
//   - MaxDepth, MaxBranches, MaxChainNodes, ViaThread: read only by
//     normalizeQuery's clamps and the chain builders (expandChain,
//     buildWakeupChainWithCache, drainChainExpansionBudget,
//     registerExtraCandidates) and rootCauseBoardParamsFingerprint; the
//     chain reaches a stats face only through its anchor windows, which are
//     keyed as the lane.
//   - normalizationCaveats: read only by Run (result caveats) and the chain
//     builder.
//   - runCancel, statsSweepProbe, perfRoleContextScanProbe: plumbing; a
//     published face is complete (a fired run discards the face).
//   - schedulerWakeCompletions: recomputed from (idx, q) inside
//     ComputeWindowStats (withSchedulerWakeCompletions).
//   - statsSchedulerHead: local memo installed on a private query copy
//     inside the stats sweep. Never reuse a key for a preloaded snapshot.
//   - chainAnchorWindowsByPID: keyed as the lane (StatsLane).
//
// Every other field is kept, including ones no face reads today: a field is
// removed only with its read-site proof, and TestWindowFaceQueryClassifiesEveryQueryField
// fails when Query gains a field that is not classified here.
type windowFaceQuery struct {
	SamplingDepth             int
	SamplingRoot              string
	Thread                    string
	ThreadInput               string
	ThreadPIDInferred         bool
	PID                       int
	TargetScope               string
	TimeStart                 float64
	TimeEnd                   float64
	TimeStartSet              bool
	TimeEndSet                bool
	LineStart                 int
	LineEnd                   int
	EventTypes                []EventType
	EventNames                []string
	TraceMarkActions          []TraceMarkAction
	Pattern                   string
	Patterns                  []string
	EventFieldFilters         []EventFieldFilter
	SpanName                  string
	FrameWindowAutoDerived    bool
	CollectPairedFrameSpans   bool `json:",omitempty"`
	InteractionDirection      string
	RecipeName                string
	MinDurationMs             float64
	Limit                     int
	BucketMs                  float64
	PerfTimelineDefaultBucket bool
	CoreTopology              string
	TraceFlavor               TraceFlavor
	TraceFlavorHint           TraceFlavor
	TraceFlavorHintSource     string
	TracePlatform             TracePlatform
	TracePlatformHint         TracePlatform
	TracePlatformSource       string
	TimeStartBackfilled       bool
	TimeEndBackfilled         bool
}

// windowFaceQueryOf returns the canonical face query; ok=false when the query
// carries an input that cannot be keyed (a bound raw perf record or a
// scheduler snapshot without an independent source-generation identity).
func windowFaceQueryOf(q Query) (windowFaceQuery, bool) {
	if q.rawPerfRecordBinding != nil || q.statsSchedulerHead != nil {
		return windowFaceQuery{}, false
	}
	return windowFaceQuery{
		SamplingDepth: q.SamplingDepth, SamplingRoot: q.SamplingRoot,
		Thread: q.Thread, ThreadInput: q.ThreadInput, ThreadPIDInferred: q.ThreadPIDInferred, PID: q.PID, TargetScope: q.TargetScope,
		TimeStart: q.TimeStart, TimeEnd: q.TimeEnd, TimeStartSet: q.TimeStartSet, TimeEndSet: q.TimeEndSet,
		LineStart: q.LineStart, LineEnd: q.LineEnd,
		EventTypes: q.EventTypes, EventNames: q.EventNames, TraceMarkActions: q.TraceMarkActions,
		Pattern: q.Pattern, Patterns: q.Patterns, EventFieldFilters: q.EventFieldFilters,
		SpanName: q.SpanName, FrameWindowAutoDerived: q.FrameWindowAutoDerived, InteractionDirection: q.InteractionDirection,
		CollectPairedFrameSpans: q.CollectPairedFrameSpans,
		RecipeName:              q.RecipeName, MinDurationMs: q.MinDurationMs, Limit: q.Limit, BucketMs: q.BucketMs,
		PerfTimelineDefaultBucket: q.perfTimelineDefaultBucket, CoreTopology: q.CoreTopology,
		TraceFlavor: q.TraceFlavor, TraceFlavorHint: q.TraceFlavorHint, TraceFlavorHintSource: q.TraceFlavorHintSource,
		TracePlatform: q.TracePlatform, TracePlatformHint: q.TracePlatformHint, TracePlatformSource: q.TracePlatformSource,
		TimeStartBackfilled: q.timeStartBackfilled, TimeEndBackfilled: q.timeEndBackfilled,
	}, true
}

func windowFaceDigest(parts ...any) string {
	raw, err := json.Marshal(parts)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// windowFaceLane is the typed computation lane of a stats sweep: "plain", or
// the anchored sweep with its exact anchor windows (sorted by PID).
func windowFaceLane(anchors map[int][]TimeWindow) any {
	if anchors == nil {
		return "plain"
	}
	pids := make([]int, 0, len(anchors))
	for pid := range anchors {
		pids = append(pids, pid)
	}
	sort.Ints(pids)
	type lane struct {
		PID     int
		Windows []TimeWindow
	}
	out := make([]lane, 0, len(pids))
	for _, pid := range pids {
		out = append(out, lane{pid, anchors[pid]})
	}
	return out
}

// windowStatsFacesFor keys a stats face computed by ComputeWindowStats(idx, q)
// on the given lane, published under view.
func windowStatsFacesFor(q Query, anchors map[int][]TimeWindow, view string) WindowTableFaces {
	fq, ok := windowFaceQueryOf(q)
	if !ok {
		return WindowTableFaces{}
	}
	stats := windowFaceDigest("window_stats", fq)
	return WindowTableFaces{
		Stats:     stats,
		StatsLane: windowFaceDigest("window_stats_lane", stats, windowFaceLane(anchors)),
		StatsView: windowFaceDigest("window_stats_view", stats, CanonicalViewName(view)),
	}
}

// targetWindowFaceFor keys the target account/timeline published by one Run;
// statsLane is the StatsLane key of the stats the account read.
func targetWindowFaceFor(q Query, admission string, target ThreadRef, window TimeWindow, statsLane string) string {
	fq, ok := windowFaceQueryOf(q)
	if !ok {
		return ""
	}
	return windowFaceDigest("target_window", admission, fq, target, window, statsLane)
}

// withStats replaces the stats keys (a Run publishes one stats face).
func (f WindowTableFaces) withStats(stats WindowTableFaces) WindowTableFaces {
	f.Stats, f.StatsLane, f.StatsView = stats.Stats, stats.StatsLane, stats.StatsView
	return f
}
