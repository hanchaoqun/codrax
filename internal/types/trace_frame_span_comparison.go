package types

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

type TraceDependencyWaitAccount struct {
	WaitMs        float64                   `json:"observed_target_wait_ms"`
	CoveredMs     float64                   `json:"peer_covered_wait_ms"`
	UncoveredMs   float64                   `json:"uncovered_wait_ms"`
	PeerOverlapMs float64                   `json:"peer_overlap_excess_ms"`
	Peers         []TraceDependencyWaitPeer `json:"peers"`
}

type TraceFrameWaitEvidence struct {
	TargetTID  int                         `json:"target_tid"`
	Dependency *TraceDependencyWaitAccount `json:"dependency,omitempty"`
	Buffer     *TraceBufferWaitAccount     `json:"buffer,omitempty"`
	Diagnosis  *TraceBlockingDiagnosis     `json:"diagnosis,omitempty"`
}

type TraceFrameWaitEvidenceSide struct {
	Side   string                  `json:"side"`
	Source string                  `json:"source"`
	Window *TraceFrameWaitWindow   `json:"window,omitempty"`
	Wait   *TraceFrameWaitEvidence `json:"wait"`
}

type TraceFrameWaitWindow struct {
	Kind    string  `json:"kind"`
	StartTs float64 `json:"start_ts"`
	EndTs   float64 `json:"end_ts"`
}

const (
	TraceWaitSelectedFrameWindow    = "selected_frame"
	TraceWaitDeclaredAnalysisWindow = "declared_analysis_window"
)

// TraceFrameDelaySection partitions the declared analysis window at the
// native frame boundaries. Submission and present need independent evidence.
type TraceFrameDelaySection struct {
	Phase      string  `json:"phase"`
	StartTs    float64 `json:"start_ts"`
	EndTs      float64 `json:"end_ts"`
	RunningMs  float64 `json:"running_ms"`
	RunnableMs float64 `json:"runnable_ms"`
	SleepMs    float64 `json:"sleep_ms"`
	DStateMs   float64 `json:"d_state_ms"`
	IOWaitMs   float64 `json:"io_wait_ms"`
	UnknownMs  float64 `json:"unknown_ms"`
}

type TraceDependencyWaitPeer struct {
	TID         int     `json:"tid"`
	Name        string  `json:"name"`
	Occurrences int     `json:"occurrences"`
	FirstLine   int     `json:"first_line,omitempty"`
	CoveredMs   float64 `json:"covered_ms"`
	RunningMs   float64 `json:"running_ms"`
	RunnableMs  float64 `json:"runnable_ms"`
	SleepMs     float64 `json:"sleep_ms"`
	DStateMs    float64 `json:"d_state_ms"`
	IOWaitMs    float64 `json:"io_wait_ms"`
}

type TraceBufferWaitAccount struct {
	WaiterTID      int                      `json:"waiter_tid"`
	ObservedWaitMs float64                  `json:"observed_wait_ms"`
	Links          []TraceBufferReleaseLink `json:"same_queue_release_wakeups,omitempty"`
}

type TraceBufferReleaseLink struct {
	QueueID        string `json:"queue_id"`
	BufferSequence string `json:"released_buffer_sequence"`
	ReleaserTID    int    `json:"releaser_tid"`
	WakeupLine     int    `json:"wakeup_line"`
	RequestLine    int    `json:"request_line"`
	RequestEndLine int    `json:"request_end_line"`
	ReleaseLine    int    `json:"release_line"`
}

// TraceFrameSpanSample is an occurrence on one selected frame's observed marker stack.
type TraceFrameSpanSample struct {
	Path               []string
	Span               ObservationSpan
	Wait               *TraceFrameLockWait
	ExclusiveRunningMs *float64
}

type TraceFrameRunningAccount struct {
	Paths        []TraceFrameRunningPath `json:"paths"`
	MappedMs     float64                 `json:"mapped_running_ms"`
	UnassignedMs *float64                `json:"unassigned_running_ms,omitempty"`
}

type TraceFrameRunningPath struct {
	Path      []string `json:"path"`
	Calls     int      `json:"calls"`
	RunningMs float64  `json:"exclusive_running_ms"`
	FirstLine int      `json:"first_line"`
}

// Only fully measured paths get totals. Remaining frame CPU time is an
// unassigned remainder, including frame-root self time and unknown paths.
func SummarizeFrameSpanRunning(samples []TraceFrameSpanSample, frameRunningMs *float64) *TraceFrameRunningAccount {
	paths := make(map[string]*TraceFrameRunningPath)
	partial := make(map[string]bool)
	for _, sample := range samples {
		key := strings.Join(sample.Path, "\x00")
		path := paths[key]
		if path == nil {
			path = &TraceFrameRunningPath{Path: sample.Path, FirstLine: sample.Span.LineStart}
			paths[key] = path
		}
		path.Calls++
		if sample.ExclusiveRunningMs == nil {
			partial[key] = true
		} else {
			path.RunningMs += *sample.ExclusiveRunningMs
		}
	}
	out := &TraceFrameRunningAccount{}
	for key, path := range paths {
		if !partial[key] {
			out.Paths = append(out.Paths, *path)
		}
	}
	if len(samples) == 0 || len(out.Paths) == 0 && frameRunningMs == nil {
		return nil
	}
	slices.SortFunc(out.Paths, func(a, b TraceFrameRunningPath) int {
		return cmp.Or(cmp.Compare(b.RunningMs, a.RunningMs), slices.Compare(a.Path, b.Path))
	})
	for _, path := range out.Paths {
		out.MappedMs += path.RunningMs
	}
	if frameRunningMs != nil && *frameRunningMs+0.000001 >= out.MappedMs {
		unassigned := max(*frameRunningMs-out.MappedMs, 0)
		out.UnassignedMs = &unassigned
	}
	return out
}

type TraceFrameSpanSide struct {
	Source             string            `json:"source"`
	Occurrences        []ObservationSpan `json:"occurrences"`
	ElapsedMs          float64           `json:"elapsed_ms"`
	ExclusiveRunningMs *float64          `json:"exclusive_running_ms,omitempty"`
}

type TraceFrameSpanDelta struct {
	Path                    []string           `json:"path"`
	Baseline                TraceFrameSpanSide `json:"baseline"`
	Current                 TraceFrameSpanSide `json:"current"`
	DeltaMs                 float64            `json:"delta_ms"`
	ExclusiveRunningDeltaMs *float64           `json:"exclusive_running_delta_ms,omitempty"`
}

type TraceFrameLockWait struct {
	Span              ObservationSpan               `json:"marker_span"`
	Kind              string                        `json:"kind"`
	WaiterTID         int                           `json:"waiter_tid"`
	WaitSite          string                        `json:"wait_site,omitempty"`
	HolderSite        string                        `json:"holder_site,omitempty"`
	MarkerOwnerChain  []string                      `json:"marker_owner_chain,omitempty"`
	OwnerNamespaceTID int                           `json:"owner_raw_tid,omitempty"`
	WaitMs            *float64                      `json:"observed_wait_ms,omitempty"`
	Blocked           []ObservationSpan             `json:"blocked_intervals,omitempty"`
	Holder            *TraceFrameLockHolderEvidence `json:"holder_evidence,omitempty"`
}

type TraceFrameLockHolderEvidence struct {
	TID         int                           `json:"tid"`
	Comm        string                        `json:"comm"`
	Source      string                        `json:"identity_source"`
	WakeupLine  int                           `json:"wakeup_line,omitempty"`
	WakeupTs    float64                       `json:"wakeup_ts,omitempty"`
	RunningMs   float64                       `json:"running_ms"`
	RunnableMs  float64                       `json:"runnable_ms"`
	SleepMs     float64                       `json:"sleep_ms"`
	DStateMs    float64                       `json:"d_state_including_io_ms"`
	IOWaitMs    float64                       `json:"scheduler_marked_io_wait_ms"`
	CoveredMs   float64                       `json:"scheduler_covered_ms"`
	RequestedMs float64                       `json:"wait_window_ms"`
	Activity    *TraceFrameLockHolderActivity `json:"closing_activity,omitempty"`
}

type TraceFrameLockHolderActivity struct {
	Name string          `json:"name"`
	Span ObservationSpan `json:"span"`
}

type TraceFrameLockWaitComparison struct {
	Path             []string                        `json:"path"`
	BaselineSource   string                          `json:"baseline_source"`
	CurrentSource    string                          `json:"current_source"`
	Baseline         []TraceFrameLockWait            `json:"baseline,omitempty"`
	Current          []TraceFrameLockWait            `json:"current,omitempty"`
	DeltaMs          *float64                        `json:"wait_delta_ms,omitempty"`
	HolderStateDelta *TraceFrameLockHolderStateDelta `json:"holder_state_delta_ms,omitempty"`
}

type TraceFrameLockHolderStateDelta struct {
	Running  float64 `json:"running"`
	Runnable float64 `json:"runnable"`
	Sleep    float64 `json:"sleep"`
	DState   float64 `json:"d_state_including_io"`
	IOWait   float64 `json:"scheduler_marked_io_wait"`
}

type traceFrameSpanInventory struct {
	source  string
	samples []TraceFrameSpanSample
}

func compareFrameSpanInventories(sides [2]traceFrameSpanInventory, running [2]*TraceFrameRunningAccount) ([]TraceFrameSpanDelta, []TraceFrameSpanDelta, []TraceFrameLockWaitComparison) {
	if sides[0].source == "" || sides[1].source == "" {
		return nil, nil, nil
	}
	type spanGroup struct {
		path      []string
		spans     [2]TraceFrameSpanSide
		waits     [2][]TraceFrameLockWait
		elapsedNS [2]int64
	}
	groups := make(map[string]*spanGroup)
	var runByPath [2]map[string]float64
	for side, inventory := range sides {
		runByPath[side] = make(map[string]float64)
		if running[side] != nil {
			for _, path := range running[side].Paths {
				runByPath[side][strings.Join(path.Path, "\x00")] = path.RunningMs
			}
		}
		for _, sample := range inventory.samples {
			key := strings.Join(sample.Path, "\x00")
			group := groups[key]
			if group == nil {
				group = &spanGroup{path: sample.Path}
				groups[key] = group
			}
			from, _ := TraceComparisonTimeNS(sample.Span.StartTs)
			to, _ := TraceComparisonTimeNS(sample.Span.EndTs)
			group.elapsedNS[side] += to - from
			group.spans[side].Source = inventory.source
			group.spans[side].Occurrences = append(group.spans[side].Occurrences, sample.Span)
			if sample.Wait != nil {
				group.waits[side] = append(group.waits[side], *sample.Wait)
			}
		}
	}
	var ranked, rankedRunning []TraceFrameSpanDelta
	var waits []TraceFrameLockWaitComparison
	for key, group := range groups {
		if b, c := group.spans[0], group.spans[1]; len(b.Occurrences) > 0 && len(c.Occurrences) > 0 {
			b.ElapsedMs, c.ElapsedMs = float64(group.elapsedNS[0])/1e6, float64(group.elapsedNS[1])/1e6
			row := TraceFrameSpanDelta{Path: group.path, Baseline: b, Current: c, DeltaMs: float64(group.elapsedNS[1]-group.elapsedNS[0]) / 1e6}
			br, baseKnown := runByPath[0][key]
			cr, currentKnown := runByPath[1][key]
			if baseKnown {
				row.Baseline.ExclusiveRunningMs = &br
			}
			if currentKnown {
				row.Current.ExclusiveRunningMs = &cr
			}
			if baseKnown && currentKnown {
				delta := cr - br
				row.ExclusiveRunningDeltaMs = &delta
				rankedRunning = append(rankedRunning, row)
			}
			ranked = append(ranked, row)
		}
		b, c := group.waits[0], group.waits[1]
		if len(b)+len(c) == 0 {
			continue
		}
		wait := TraceFrameLockWaitComparison{Path: group.path, BaselineSource: sides[0].source, CurrentSource: sides[1].source, Baseline: b, Current: c}
		// Only compare measured waits. An unobserved side is not a zero wait.
		if len(b) > 0 && len(c) > 0 {
			totals := [2]int64{}
			complete := true
			for i, side := range group.waits {
				for _, value := range side {
					if value.WaitMs == nil {
						complete = false
						continue
					}
					ns, _ := TraceComparisonTimeNS(*value.WaitMs / 1000)
					totals[i] += ns
				}
			}
			if complete {
				delta := float64(totals[1]-totals[0]) / 1e6
				wait.DeltaMs = &delta
			}
		}
		if len(b) == 1 && len(c) == 1 {
			bh, ch := b[0].Holder, c[0].Holder
			if bh != nil && ch != nil && bh.Source == ch.Source && bh.Comm == ch.Comm &&
				bh.CoveredMs >= bh.RequestedMs-0.000001 && ch.CoveredMs >= ch.RequestedMs-0.000001 {
				wait.HolderStateDelta = &TraceFrameLockHolderStateDelta{
					Running: ch.RunningMs - bh.RunningMs, Runnable: ch.RunnableMs - bh.RunnableMs,
					Sleep: ch.SleepMs - bh.SleepMs, DState: ch.DStateMs - bh.DStateMs, IOWait: ch.IOWaitMs - bh.IOWaitMs,
				}
			}
		}
		waits = append(waits, wait)
	}
	slices.SortFunc(ranked, func(a, b TraceFrameSpanDelta) int {
		magnitude := func(ms float64) int64 { return comparisonDeltaMagnitude(int64(math.Round(ms * 1e6))) }
		return cmp.Or(cmp.Compare(magnitude(b.DeltaMs), magnitude(a.DeltaMs)), slices.Compare(a.Path, b.Path))
	})
	slices.SortFunc(waits, func(a, b TraceFrameLockWaitComparison) int { return slices.Compare(a.Path, b.Path) })
	slices.SortFunc(rankedRunning, func(a, b TraceFrameSpanDelta) int {
		return cmp.Or(cmp.Compare(math.Abs(*b.ExclusiveRunningDeltaMs), math.Abs(*a.ExclusiveRunningDeltaMs)), slices.Compare(a.Path, b.Path))
	})
	return ranked[:min(8, len(ranked))], rankedRunning[:min(8, len(rankedRunning))], waits
}
