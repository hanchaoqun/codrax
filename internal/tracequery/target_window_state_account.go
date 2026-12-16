package tracequery

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// target_window_state_account.go — §29.27 ruling ② (COV-4, ledger
// docs/design/real_trace_campaign_20260705.md, user ruling 2026-07-11): the
// causal-projection coverage account expands from a pure-wait denominator to
// the FOCUSED THREAD's full-window four-state wall-clock partition. The five
// ENGINE lanes (running / runnable / sleep / d_state / io_wait) are the exact
// ThreadTimeline decomposition and DO sum (TotalMs = Σ five lanes): io_wait
// here is the D-opened interval carve-out the timeline itself reclassifies
// (D+iowait blocked_reason), i.e. a partition member. The DISPLAY folds
// io_wait back into its D-state term and shows it as the 「其中 IO等待」
// attribution label, so the USER-FACING account has exactly four addends
// (复核 B-2: the additive/label boundary sits between engine partition and
// display folding — this comment states which is which). SleepIOWaitMs, by
// contrast, is a pure REFINEMENT overlay (复核 A-1, G12 §29.13 platform
// semantics: Harmony IO waits sleep in S and the kernel emits a separate
// iowait=1 blocked_reason marker — the interval STAYS an S sleep and never
// reclassifies): its wall clock is already inside SleepMs, it never adds to
// TotalMs, and it feeds only the sleep term's 「其中 IO等待」 label. The
// display renders the account ONLY when the partition balances the analysis
// window at display precision (不平衡拒渲不造数, the engine never fabricates
// a residual lane for unobserved prefixes/stopped/dead time).
//
// Discipline:
//   - every lane is the exact ThreadTimeline decomposition already used by
//     the causal skeleton's target_state layer (one timeline scan per bundle,
//     shared — PERF #21 lesson: no second event rescan);
//   - DeterministicRunningMs is union(target-thread semantic-span member
//     intervals ∩ target running intervals) through the SAME foldInterval
//     algebra the §29.26③-1 on-chain semantic intersection uses (交集机械
//     复用) — wall clock, never a converted value;
//   - the span population is the bundle's complete classified span inventory
//     (the same population the semantic rank lanes fold, never the bounded
//     listing), so the account can never claim deterministic work the report
//     has no evidence row for, and never loses work the listing left out;
//   - SleepIOWaitMs pairs S-opened intervals with iowait>0 blocked_reason
//     markers through the SAME finder the D-state enrich consumes
//     (findBlockedReasonForWithSelection) — G12 single attribution untouched:
//     DStateTop/IOWaitTop and every duration lane book exactly what they
//     booked before (S never reclassifies, no additive lane grows).

// TargetWindowStateAccount is the focused thread's full-window scheduling
// state partition over the bundle's analysis window.
type TargetWindowStateAccount struct {
	MeasurementDomain *types.TraceSchedulerMeasurementDomain `json:"measurement_domain,omitempty"`
	Thread            ThreadRef                              `json:"thread"`
	Window            TimeWindow                             `json:"window"`
	WindowMs          float64                                `json:"window_ms"`
	// The five active-state lanes (ms, window-clamped). TotalMs = Σ(five
	// lanes); it equals WindowMs only when the timeline covered the whole
	// window (complete head carry-in, no unobserved/stopped/dead gaps).
	RunningMs  float64 `json:"running_ms,omitempty"`
	RunnableMs float64 `json:"runnable_ms,omitempty"`
	SleepMs    float64 `json:"sleep_ms,omitempty"`
	DStateMs   float64 `json:"d_state_ms,omitempty"`
	IOWaitMs   float64 `json:"io_wait_ms,omitempty"`
	TotalMs    float64 `json:"total_ms,omitempty"`
	// SleepIOWaitMs is the 复核 A-1 REFINEMENT overlay: the wall clock of the
	// S-opened sleep intervals whose wakeup paired an iowait>0
	// sched_blocked_reason marker (G12 §29.13 Harmony platform IO-wait form).
	// Already contained in SleepMs — NEVER an addend of TotalMs; display
	// consumes it as the sleep term's 「其中 IO等待」 label only.
	SleepIOWaitMs float64 `json:"sleep_io_wait_ms,omitempty"`
	// DeterministicRunningMs is the wall-clock union of the focused thread's
	// OWN semantic-span (deterministic-optimization class) intervals
	// intersected with its running intervals, inside the window.
	DeterministicRunningMs     float64                      `json:"deterministic_running_ms,omitempty"`
	DeterministicRunningStatus types.TraceRunningWorkStatus `json:"deterministic_running_status,omitempty"`
	// RunningWorkScopeID binds a possible refinement to the frozen native
	// source universe and its unfiltered measurement lens, not to a display
	// view or a query-specific publication identifier.
	RunningWorkScopeID string `json:"-"`
	// RunningByCPU is the target-owned, pre-global-cap CPU roster built from
	// the SAME running intervals that feed RunningMs.  It is deliberately
	// separate from WindowStats.TopRunning, whose global top-N contract can
	// omit smaller CPU buckets of the focused thread.  Only intervals with a
	// typed CPUKnown witness enter this roster; unknown-CPU running time stays
	// explicit in RunningCPUUnknownMs and is never guessed from nearby rows.
	RunningByCPU               []TargetWindowCPURunning `json:"running_by_cpu,omitempty"`
	RunningCPURosterTotal      int                      `json:"running_cpu_roster_total,omitempty"`
	RunningCPURosterEmitted    int                      `json:"running_cpu_roster_emitted,omitempty"`
	RunningCPURosterStatus     string                   `json:"running_cpu_roster_status,omitempty"`
	RunningCPUAssignmentStatus string                   `json:"running_cpu_assignment_status,omitempty"`
	RunningCPUKnownMs          float64                  `json:"running_cpu_known_ms,omitempty"`
	RunningCPUUnknownMs        float64                  `json:"running_cpu_unknown_ms,omitempty"`
	RunningCPUOverflowMs       float64                  `json:"running_cpu_overflow_ms,omitempty"`
	// HeadCarryMs / HeadCarryState (§29.140 G6, ANSWERFACE-1 件2): the
	// window-head prefix segment carried from the RECOVERED pre-window
	// scheduler state (TimelineHeadState.Status=="recovered") — the span
	// from the window start to the first in-window scheduler event of the
	// focused thread has no in-window event coverage of its own; its state
	// is sound carry-in reconstruction, and its wall clock is ALREADY inside
	// the lane named by HeadCarryState (running/runnable/sleep/d_state/
	// io_wait). Disclosure only, never an addend (禁静默折入 — the display
	// annotates the receiving term instead of silently folding).
	HeadCarryMs    float64 `json:"head_carry_ms,omitempty"`
	HeadCarryState string  `json:"head_carry_state,omitempty"`
	// TailOpenMs / TailOpenState: same disclosure family for the window-tail
	// suffix flushed from the final still-open interval (EndLine==0 — the
	// state was proven by its opening event but no in-window closing event
	// bounds it; the timeline extends it to the window end). Wall clock
	// already inside the lane named by TailOpenState.
	TailOpenMs    float64 `json:"tail_open_ms,omitempty"`
	TailOpenState string  `json:"tail_open_state,omitempty"`
	FragmentCount int     `json:"fragment_count,omitempty"`
	LineStart     int     `json:"line_start,omitempty"`
	LineEnd       int     `json:"line_end,omitempty"`
	// WaitOccurrences is the bounded, chronologically ordered roster of the
	// focused thread's D/io-wait intervals. It is built from the SAME
	// timeline intervals and interval-local blocked_reason enrichment as the
	// aggregate lanes; consumers must not reconstruct occurrence duration by
	// subtracting unrelated scheduler rows. S-state rows enter only when the
	// interval carries a proven iowait=1 marker (Harmony platform form).
	WaitOccurrences       []TargetWindowStateOccurrence `json:"wait_occurrences,omitempty"`
	WaitOccurrenceTotal   int                           `json:"wait_occurrence_total,omitempty"`
	WaitOccurrenceEmitted int                           `json:"wait_occurrence_emitted,omitempty"`
	WaitOccurrenceStatus  string                        `json:"wait_occurrence_status,omitempty"`
	// SleepInventory is a separate all-S/D/IO scheduler inventory. It does
	// not widen the D/IO-only WaitOccurrences contract or attribute a cause.
	SleepInventory *TargetWindowSleepInventory `json:"sleep_inventory,omitempty"`
	// BinderWaitInventory is a separate confirmed-subset account. It neither
	// replaces the full sleep census nor adds donors to the causal chain.
	BinderWaitInventory *TargetWindowBinderWaitInventory `json:"binder_wait_inventory,omitempty"`
}

// TargetWindowCPURunning is one exact CPU bucket of the focused thread's
// RunningMs account.  RunningMs is wall-clock running time on this one CPU;
// summing every row equals RunningCPUKnownMs when the roster status is
// complete.  It is supporting supply evidence, never a causal/root seat.
type TargetWindowCPURunning struct {
	CPU          int     `json:"cpu"`
	RunningMs    float64 `json:"running_ms"`
	SegmentCount int     `json:"segment_count,omitempty"`
	StartTs      float64 `json:"start_ts,omitempty"`
	EndTs        float64 `json:"end_ts,omitempty"`
	LineStart    int     `json:"line_start,omitempty"`
	LineEnd      int     `json:"line_end,omitempty"`
	// RepresentativeFrequency is one already-observed running-bucket context
	// value. Its presence does not imply constant frequency, residency, full
	// frequency coverage, or an effective policy ceiling on this target.
	RepresentativeFrequency *TargetWindowCPURepresentativeFrequency `json:"representative_frequency,omitempty"`
}

const TargetWindowCPURepresentativeFrequencyCaliber = "last_positive_running_segment_start"

// TargetWindowCPURepresentativeFrequency preserves ThreadDuration.Frequency's
// existing caliber: the last positive sample governing a judged running segment
// start in this thread/CPU bucket. It is neither a weighted average nor a peak.
// A nil parent pointer means unknown; this carrier is minted only for positive
// values. Nil ClusterDonorCPU therefore means the CPU's own sample timeline.
type TargetWindowCPURepresentativeFrequency struct {
	FrequencyKHz       int64  `json:"frequency_khz"`
	Caliber            string `json:"caliber"`
	ClusterDonorCPU    *int   `json:"cluster_donor_cpu,omitempty"`
	ClusterDonorSource string `json:"cluster_donor_source,omitempty"`
}

// This receipt never crosses JSON/cache boundaries. The complete exported
// Query fingerprint includes line/event/target/topology filters, not just time
// endpoints. The concrete Index pointer keeps separate captures independent
// even if their paths, timestamps, TIDs and numeric values happen to match.
type targetCPURepresentativeFrequencyCensus struct {
	index       *Index
	queryDigest [32]byte
	rows        map[string]TargetWindowCPURepresentativeFrequency
}

func targetCPURepresentativeFrequencyQueryDigest(idx *Index, q Query) ([32]byte, bool) {
	encoded, err := json.Marshal(ensureQueryFlavor(idx, q))
	if err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256(encoded), true
}

func newTargetCPURepresentativeFrequencyCensus(idx *Index, q Query) *targetCPURepresentativeFrequencyCensus {
	if idx == nil || q.runCancel.fired() {
		return nil
	}
	digest, ok := targetCPURepresentativeFrequencyQueryDigest(idx, q)
	if !ok {
		return nil
	}
	return &targetCPURepresentativeFrequencyCensus{
		index: idx, queryDigest: digest, rows: map[string]TargetWindowCPURepresentativeFrequency{},
	}
}

// Both actual account publication sites call this display-only join with the
// query that produced stats. It neither re-reads events nor uses public TopN
// slices, comm/TGID aliases, another state bucket, or a CPU-global last value.
func stampTargetWindowCPURepresentativeFrequencies(account *TargetWindowStateAccount, idx *Index, q Query, stats *WindowStats) {
	if account == nil || idx == nil || stats == nil || account.Thread.PID <= 0 || q.runCancel.fired() {
		return
	}
	if q.PID > 0 && q.PID != account.Thread.PID {
		return
	}
	census := stats.targetCPUFrequencyCensus
	if census == nil || census.index != idx || stats.Window != account.Window || account.Window != queryResultTimeWindow(q) {
		return
	}
	digest, ok := targetCPURepresentativeFrequencyQueryDigest(idx, q)
	if !ok || census.queryDigest != digest {
		return
	}
	for i := range account.RunningByCPU {
		row := &account.RunningByCPU[i]
		if row.CPU < 0 || row.RunningMs <= 0 {
			continue
		}
		frequency, ok := census.rows[threadCPUKey(account.Thread, row.CPU)]
		if !ok || frequency.FrequencyKHz <= 0 {
			continue
		}
		// Published rows own their optional scalar pointer; consumers cannot
		// mutate the private census through an earlier account's donor field.
		if frequency.ClusterDonorCPU != nil {
			donor := *frequency.ClusterDonorCPU
			frequency.ClusterDonorCPU = &donor
		}
		row.RepresentativeFrequency = &frequency
	}
}

// TargetWindowStateOccurrence is one engine-paired target wait interval.
// DurationMs is the clamped interval wall clock and Start/End are its exact
// scheduler boundaries. State=s_sleep plus IOWait=true is the Harmony
// sleep-side IO refinement; state=d_sleep/io_wait belongs to the D family.
type TargetWindowStateOccurrence struct {
	Ordinal       int         `json:"ordinal"`
	State         ThreadState `json:"state"`
	PrevStateRaw  string      `json:"prev_state_raw,omitempty"`
	StartTs       float64     `json:"start_ts"`
	EndTs         float64     `json:"end_ts"`
	DurationMs    float64     `json:"duration_ms"`
	StartLine     int         `json:"start_line,omitempty"`
	EndLine       int         `json:"end_line,omitempty"`
	IOWait        bool        `json:"io_wait,omitempty"`
	IOWaitKnown   bool        `json:"io_wait_known,omitempty"`
	Caller        string      `json:"caller,omitempty"`
	ReasonLine    int         `json:"reason_line,omitempty"`
	WindowClamped bool        `json:"window_clamped,omitempty"`
}

const targetWindowWaitOccurrenceCap = 32
const targetWindowCPURunningRosterCap = 256

// windowStateAccountLane maps a timeline interval state to the account's
// published lane token (the JSON field family running/runnable/sleep/
// d_state/io_wait). stopped/dead/unknown own no lane (§7.11 B-1 ruling) and
// return "" — a boundary segment in those states is never disclosed as a
// lane fold because the account never booked it.
func windowStateAccountLane(state ThreadState) string {
	switch state {
	case StateRunning:
		return "running"
	case StateRunnable:
		return "runnable"
	case StateSSleep:
		return "sleep"
	case StateDSleep:
		return "d_state"
	case StateIOWait:
		return "io_wait"
	default:
		return ""
	}
}

// stampWindowStateBoundaryFolds publishes the account's window-boundary
// extrapolated components (§29.140 G6 typed disclosure). Both detections are
// PRECISE signals: the head arm fires only on the typed recovered head-state
// carry (HeadState.Status=="recovered" and the earliest interval opening at
// the window edge), the tail arm only on the final flush interval's typed
// EndLine==0 (no in-window closing event). A single interval covering the
// whole window counts once (head arm wins; the tail arm skips the same
// interval) so the two disclosures never double-book one span.
func stampWindowStateBoundaryFolds(account *TargetWindowStateAccount, tl TimelineResult) {
	if account == nil || len(tl.Intervals) == 0 {
		return
	}
	const edgeTol = 1e-9
	headIdx := -1
	if tl.HeadState != nil && tl.HeadState.Status == "recovered" {
		earliest := -1
		for i, it := range tl.Intervals {
			if earliest < 0 || it.StartTs < tl.Intervals[earliest].StartTs {
				earliest = i
			}
		}
		if earliest >= 0 {
			first := tl.Intervals[earliest]
			if first.StartTs <= account.Window.StartTs+edgeTol && first.DurationMs > 0 {
				if lane := windowStateAccountLane(first.State); lane != "" {
					account.HeadCarryMs = first.DurationMs
					account.HeadCarryState = lane
					headIdx = earliest
				}
			}
		}
	}
	latest := -1
	for i, it := range tl.Intervals {
		if it.EndLine != 0 || it.DurationMs <= 0 {
			continue
		}
		if latest < 0 || it.EndTs > tl.Intervals[latest].EndTs {
			latest = i
		}
	}
	if latest >= 0 && latest != headIdx {
		last := tl.Intervals[latest]
		if last.EndTs >= account.Window.EndTs-edgeTol {
			if lane := windowStateAccountLane(last.State); lane != "" {
				account.TailOpenMs = last.DurationMs
				account.TailOpenState = lane
			}
		}
	}
}

// targetWindowTimeline runs the focused thread's timeline decomposition over
// the analysis window — the ONE scan shared by the causal skeleton's
// target_state layer and the §29.27② state account.
func targetWindowTimeline(idx *Index, q Query, target ThreadRef, window TimeWindow) (TimelineResult, bool) {
	if idx == nil || (target.PID <= 0 && strings.TrimSpace(target.Comm) == "") {
		return TimelineResult{}, false
	}
	if window.EndTs <= window.StartTs {
		return TimelineResult{}, false
	}
	tq := q
	tq.View = ""
	tq.PID = target.PID
	tq.Thread = target.Comm
	tq.ThreadInput = ""
	tq.TimeStart = window.StartTs
	tq.TimeEnd = window.EndTs
	return ThreadTimeline(idx, tq), true
}

// buildTargetWindowStateAccount assembles the typed account from the shared
// timeline scan. nil when the timeline has no measurable intervals (the
// account is honestly absent — absence never fabricates zeros).
func buildTargetWindowStateAccount(idx *Index, tl TimelineResult, ok bool, target ThreadRef, window TimeWindow, stats *WindowStats) *TargetWindowStateAccount {
	if !ok {
		return nil
	}
	bd := summarizeThreadStateBreakdown(tl)
	if bd == nil {
		return nil
	}
	account := &TargetWindowStateAccount{
		MeasurementDomain: types.CloneTraceSchedulerMeasurementDomain(tl.MeasurementDomain),
		Thread:            bd.Thread,
		Window:            window,
		WindowMs:          (window.EndTs - window.StartTs) * 1000,
		RunningMs:         bd.RunningMs,
		RunnableMs:        bd.RunnableMs,
		SleepMs:           bd.SleepMs,
		DStateMs:          bd.DStateMs,
		IOWaitMs:          bd.IOWaitMs,
		TotalMs:           bd.TotalMs,
		FragmentCount:     bd.FragmentCount,
		LineStart:         bd.LineStart,
		LineEnd:           bd.LineEnd,
	}
	var running []foldInterval
	for _, it := range tl.Intervals {
		if it.State == StateRunning && it.EndTs > it.StartTs {
			running = append(running, foldInterval{start: it.StartTs, end: it.EndTs})
		}
		// 复核 A-1 (G12 §29.13 platform form): an S-opened sleep whose wakeup
		// pairs an iowait>0 blocked_reason marker is the Harmony IO wait —
		// book its wall clock into the SleepIOWaitMs refinement overlay. The
		// interval itself stays an S sleep (single attribution: SleepMs and
		// every published duration lane are untouched); the SAME finder the
		// D-state enrich consumes decides the pairing, so the two state
		// families can never disagree on what an IO wait is.
		// The shared blocked-reason matcher owns the closing-boundary tolerance;
		// this caller passes the physical interval unchanged so the allowance is
		// exactly 5µs rather than accidentally doubled.
		if it.State == StateSSleep && it.DurationMs > 0 &&
			it.BlockedReasonIOWaitKnown && it.BlockedReasonIOWait > 0 {
			account.SleepIOWaitMs += it.DurationMs
		}
	}
	stampTargetWindowCPURunningRoster(account, tl.Intervals)
	account.WaitOccurrences = targetWindowWaitOccurrences(tl.Intervals)
	account.WaitOccurrenceTotal = len(account.WaitOccurrences)
	if account.WaitOccurrenceTotal > targetWindowWaitOccurrenceCap {
		account.WaitOccurrences = account.WaitOccurrences[:targetWindowWaitOccurrenceCap]
		account.WaitOccurrenceStatus = "incomplete"
	} else {
		account.WaitOccurrenceStatus = "complete"
	}
	account.WaitOccurrenceEmitted = len(account.WaitOccurrences)
	account.DeterministicRunningStatus = types.TraceRunningWorkNotMeasured
	if stats != nil && stats.Window == window && stats.traceSpanMeasurementEvaluated && len(running) > 0 {
		account.DeterministicRunningStatus = types.TraceRunningWorkMeasured
		appImageMarkers := artAppImageUpdateMarkers(idx, target.PID, stats.traceSpanFullInventory)
		decode, parse, ffrt, children := findKnownMarkerCPUWork(idx, target.PID, stats.traceSpanFullInventory)
		var markedWork []foldInterval
		for _, marker := range append(append(appImageMarkers, decode...), ffrt...) {
			markedWork = append(markedWork, foldInterval{start: marker.StartTs, end: marker.EndTs})
		}
		for _, marker := range completePhysicalThreadMarkers(idx, target.PID, stats.traceSpanFullInventory, networkHTTPCallbackMarker.MatchString) {
			markedWork = append(markedWork, foldInterval{start: marker.StartTs, end: marker.EndTs})
		}
		closed := completePhysicalThreadMarkers(idx, target.PID, stats.traceSpanFullInventory, nil)
		basicStages := harmonyRenderMarkers(closed)
		basicChildren := harmonyRenderChildIntervals(closed, basicStages)
		for _, markers := range basicStages {
			for _, marker := range markers {
				work := []foldInterval{{start: marker.StartTs, end: marker.EndTs}}
				markedWork = append(markedWork, foldIntervalSubtract(work, basicChildren[marker.StartLine])...)
			}
		}
		for _, marker := range completePhysicalThreadMarkers(idx, target.PID, stats.traceSpanFullInventory, func(name string) bool {
			return databaseQueryMarker.MatchString(name) || databaseCommitMarker.MatchString(name)
		}) {
			markedWork = append(markedWork, foldInterval{start: marker.StartTs, end: marker.EndTs})
		}
		renderScope := Query{TimeStart: window.StartTs, TimeEnd: window.EndTs}
		aosp, aospChildren := aospApplicationMarkerGroups(idx, renderScope, target, closed)
		for _, stage := range aospApplicationCPUTokens {
			for _, marker := range aosp[stage] {
				work := []foldInterval{{start: marker.StartTs, end: marker.EndTs}}
				markedWork = append(markedWork, foldIntervalSubtract(work, aospChildren[marker.StartLine])...)
			}
		}
		fine, fineChildren, _ := harmonyFineRenderMarkers(idx, renderScope, target, closed, tl)
		for stage, markers := range fine {
			if types.TraceMeasuredMarkerWaitMechanism(stage) {
				continue
			}
			for _, marker := range markers {
				work := []foldInterval{{start: marker.StartTs, end: marker.EndTs}}
				if stage != types.TraceOHDirtyLayout && stage != types.TraceOHActiveAnimation {
					work = foldIntervalSubtract(work, fineChildren[marker.StartLine])
				}
				markedWork = append(markedWork, work...)
			}
		}
		_, linked := linkedAOSPRenderMarkers(idx, renderScope, target, closed, false)
		for _, marker := range linked {
			markedWork = append(markedWork, foldInterval{start: marker.StartTs, end: marker.EndTs})
		}
		supplementary, supplementaryChildren := supplementaryCPUMarkers(closed)
		for _, markers := range supplementary {
			for _, marker := range markers {
				work := []foldInterval{{start: marker.StartTs, end: marker.EndTs}}
				markedWork = append(markedWork, foldIntervalSubtract(work, supplementaryChildren[marker.StartLine])...)
			}
		}
		gc := gcCollectionMarkers(closed)
		if len(gc) > 0 {
			gcChildren := markerChildIntervals(closed, gc)
			for _, marker := range gc {
				work := []foldInterval{{start: marker.StartTs, end: marker.EndTs}}
				markedWork = append(markedWork, foldIntervalSubtract(work, gcChildren[marker.StartLine])...)
			}
		}
		memory := runtimeMemoryMarkerGroups(closed)
		for _, markers := range [][]TraceSpanSummary{memory.pageFault, memory.directReclaim} {
			for _, marker := range markers {
				work := []foldInterval{{start: marker.StartTs, end: marker.EndTs}}
				markedWork = append(markedWork, foldIntervalSubtract(work, memory.children[marker.StartLine])...)
			}
		}
		nativeAPI, nativeAPIChildren := nativeAPIRunningMarkers(closed)
		for _, markers := range nativeAPI {
			for _, marker := range markers {
				work := []foldInterval{{start: marker.StartTs, end: marker.EndTs}}
				markedWork = append(markedWork, foldIntervalSubtract(work, nativeAPIChildren[marker.StartLine])...)
			}
		}
		for _, marker := range parse {
			work := []foldInterval{{start: marker.StartTs, end: marker.EndTs}}
			markedWork = append(markedWork, foldIntervalSubtract(work, children[marker.StartLine])...)
		}
		reviewed := reviewedExecutionMarkers(closed)
		for _, markers := range [][]TraceSpanSummary{reviewed.jit, reviewed.nativeUpload, reviewed.frameUpload} {
			for _, marker := range markers {
				work := []foldInterval{{start: marker.StartTs, end: marker.EndTs}}
				markedWork = append(markedWork, foldIntervalSubtract(work, reviewed.children[marker.StartLine])...)
			}
		}
		semanticStats := withoutGCCollectionSpans(reviewed.withoutLegacySpans(*stats), gc)
		account.DeterministicRunningMs = targetSemanticRunningMs(&semanticStats, target, window, running, markedWork...)
	}
	stampWindowStateBoundaryFolds(account, tl)
	account.SleepInventory = buildTargetWindowSleepInventory(tl, window)
	return account
}

// A partition hash proves the state sequence, not the file generation or
// marker lens. Stamp those separately from the index's held-source ledger;
// never restat or reread a pathname to requalify an already measured result.
func stampTargetWindowRunningWorkScope(account *TargetWindowStateAccount, idx *Index, q Query) {
	if account == nil || account.MeasurementDomain == nil || idx == nil || len(idx.TraceArtifacts) == 0 || q.runCancel.fired() ||
		(q.TargetScope != "" && q.TargetScope != "thread") || (q.PID > 0 && q.PID != account.Thread.PID) ||
		q.SpanName != "" || q.Pattern != "" || len(q.Patterns)+len(q.EventTypes)+len(q.EventNames)+len(q.EventFieldFilters)+len(q.TraceMarkActions) != 0 {
		return
	}
	w := schedulerPartitionHash{digest: sha256.New()}
	w.text("target_running_work:v1")
	w.text(idx.Path)
	w.flag(q.timeEndBackfilled)
	w.integer(len(idx.TraceArtifacts))
	for _, source := range idx.TraceArtifacts {
		if source.SourcePath == "" || !source.sourceIdentity.Strong() ||
			source.SourceBytes != source.sourceIdentity.Size() || source.SourceModUnixNano != source.sourceIdentity.ModUnixNano() {
			return
		}
		w.text(source.SourcePath)
		w.text(source.sourceIdentity.CacheToken())
		w.text(source.SourceSHA256)
		w.text(source.CaptureID)
		w.integer(source.VirtualLineBase)
		w.text(source.TimeDomain)
		w.text(source.CanonicalTimeDomain)
		w.text(source.ClockAlignment)
		w.flag(source.CausalCompatible)
		w.flag(source.ClockCalibrated)
		for _, p := range []*float64{source.ClockOffsetSec, source.ClockSlope} {
			w.flag(p != nil)
			if p != nil {
				w.number(*p)
			}
		}
	}
	account.RunningWorkScopeID = fmt.Sprintf("running_work:v1:%x", w.digest.Sum(nil))
}

func stampTargetWindowCPURunningRoster(account *TargetWindowStateAccount, intervals []Interval) {
	if account == nil || account.RunningMs <= 0 {
		return
	}
	byCPU := map[int]*TargetWindowCPURunning{}
	for _, it := range intervals {
		if it.State != StateRunning || it.DurationMs <= 0 {
			continue
		}
		if !it.CPUKnown || it.CPU < 0 {
			account.RunningCPUUnknownMs += it.DurationMs
			continue
		}
		row := byCPU[it.CPU]
		if row == nil {
			row = &TargetWindowCPURunning{CPU: it.CPU}
			byCPU[it.CPU] = row
		}
		firstSegment := row.SegmentCount == 0
		row.RunningMs += it.DurationMs
		row.SegmentCount++
		if firstSegment || it.StartTs < row.StartTs {
			row.StartTs = it.StartTs
		}
		if firstSegment || it.EndTs > row.EndTs {
			row.EndTs = it.EndTs
		}
		if startLine := firstPositive(it.StartLine, it.WakeupLine, it.EndLine); startLine > 0 && (row.LineStart == 0 || startLine < row.LineStart) {
			row.LineStart = startLine
		}
		if endLine := firstPositive(it.EndLine, it.WakeupLine, it.StartLine); endLine > row.LineEnd {
			row.LineEnd = endLine
		}
	}
	rows := make([]TargetWindowCPURunning, 0, len(byCPU))
	for _, cpu := range sortedKeys(byCPU) {
		row := byCPU[cpu]
		rows = append(rows, *row)
		account.RunningCPUKnownMs += row.RunningMs
	}
	// CPU order, rather than duration rank, makes the roster deterministic
	// and prevents a display ranking from being mistaken for completeness.
	sort.Slice(rows, func(i, j int) bool { return rows[i].CPU < rows[j].CPU })
	account.RunningCPURosterTotal = len(rows)
	account.RunningCPURosterStatus = "complete"
	if len(rows) > targetWindowCPURunningRosterCap {
		for _, row := range rows[targetWindowCPURunningRosterCap:] {
			account.RunningCPUOverflowMs += row.RunningMs
		}
		rows = rows[:targetWindowCPURunningRosterCap]
		account.RunningCPURosterStatus = "incomplete"
	}
	account.RunningByCPU = rows
	account.RunningCPURosterEmitted = len(rows)
	const epsilonMs = 1e-6
	switch {
	case account.RunningCPUKnownMs <= epsilonMs && account.RunningCPUUnknownMs > epsilonMs:
		account.RunningCPUAssignmentStatus = "unavailable"
	case account.RunningCPUUnknownMs > epsilonMs:
		account.RunningCPUAssignmentStatus = "partial"
	default:
		account.RunningCPUAssignmentStatus = "complete"
	}
}

// targetWindowWaitOccurrences returns the narrow scheduler-marked D/IO-wait
// roster. It intentionally includes only D, explicit io_wait, and S intervals
// whose paired blocked-reason row carries iowait=1. Ordinary S intervals and
// other wait mechanisms are outside this roster; an empty result therefore
// never means that the target did not sleep, wait, or block by another
// mechanism.
func targetWindowWaitOccurrences(intervals []Interval) []TargetWindowStateOccurrence {
	out := make([]TargetWindowStateOccurrence, 0)
	for _, it := range intervals {
		if it.DurationMs <= 0 {
			continue
		}
		isDWait := it.State == StateDSleep || it.State == StateIOWait
		isSleepIOWait := it.State == StateSSleep &&
			it.BlockedReasonIOWaitKnown && it.BlockedReasonIOWait > 0
		if !isDWait && !isSleepIOWait {
			continue
		}
		out = append(out, TargetWindowStateOccurrence{
			State:         it.State,
			PrevStateRaw:  it.PrevStateRaw,
			StartTs:       it.StartTs,
			EndTs:         it.EndTs,
			DurationMs:    it.DurationMs,
			StartLine:     it.StartLine,
			EndLine:       it.EndLine,
			IOWait:        it.BlockedReasonIOWaitKnown && it.BlockedReasonIOWait > 0,
			IOWaitKnown:   it.BlockedReasonIOWaitKnown,
			Caller:        strings.TrimSpace(it.BlockedReasonCaller),
			ReasonLine:    it.BlockedReasonLine,
			WindowClamped: it.WindowClamped(),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].StartTs != out[j].StartTs {
			return out[i].StartTs < out[j].StartTs
		}
		if out[i].EndTs != out[j].EndTs {
			return out[i].EndTs < out[j].EndTs
		}
		return out[i].StartLine < out[j].StartLine
	})
	for i := range out {
		out[i].Ordinal = i + 1
	}
	return out
}

// targetSemanticRunningMs computes union(target semantic-span member
// intervals) ∩ union(target running intervals) in ms — the 确定性工作 lane of
// the running partition. Same pairwise-intersection-then-union algebra as
// semanticTraceSpanChainIntersectionProjection (§29.26③-1 交集机械). A marker
// that records a wait names no work the target ran, so it adds nothing here.
func targetSemanticRunningMs(stats *WindowStats, target ThreadRef, window TimeWindow, running []foldInterval, markedWork ...foldInterval) float64 {
	if stats == nil || len(running) == 0 {
		return 0
	}
	var members []foldInterval
	// The complete classified inventory, not the listed spans: the display
	// bound must not decide how much of the thread's running time is its own
	// deterministic work. The stance predicate is the fold's own, so this lane
	// and the own-work rows agree on what is work and what is a wait.
	for _, span := range stats.semanticSpanInventory() {
		if !sameThreadRef(span.Thread, target) {
			continue
		}
		if strings.TrimSpace(span.SemanticClass) == "" && traceSpanSemanticClass(span.Name) == "" {
			continue
		}
		if semanticSpanRecordsWait(strings.TrimSpace(span.Name)) {
			continue
		}
		start, end, ok := overlapTimeWindow(span.StartTs, span.EndTs, window.StartTs, window.EndTs)
		if !ok {
			continue
		}
		members = append(members, foldInterval{start: start, end: end})
	}
	members = append(members, markedWork...)
	if len(members) == 0 {
		return 0
	}
	mergedMembers, _ := foldIntervalUnionWithDisjoint(members)
	mergedRunning, _ := foldIntervalUnionWithDisjoint(running)
	var intersections []foldInterval
	for _, member := range mergedMembers {
		for _, run := range mergedRunning {
			start := maxFloat(member.start, run.start)
			end := minFloat(member.end, run.end)
			if end > start {
				intersections = append(intersections, foldInterval{start: start, end: end})
			}
		}
	}
	ms, _ := foldIntervalUnionMs(intersections)
	return ms
}
