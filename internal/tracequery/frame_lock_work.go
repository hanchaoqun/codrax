package tracequery

import (
	"slices"
	"sort"

	"github.com/hanchaoqun/codrax/internal/types"
)

// CollectFrameLockWork follows source-backed owner relations from an already
// measured frame. A wakeup-edge fallback does not identify a lock owner.
func CollectFrameLockWork(idx *Index, q Query, bundle *FrameRootCauseBundle) []types.TraceLockWorkWindow {
	if bundle.nativeTargetTimeline == nil || bundle.CriticalBlocking == nil {
		return nil
	}
	var windows []types.TraceLockWorkWindow
	var frequencyByCPU map[int][]CPUStateFrequencyInterval
	for _, lock := range bundle.CriticalBlocking.Items {
		if q.runCancel.fired() {
			return nil
		}
		if lock.Thread.PID != bundle.Target.PID || lock.BlockingKind == "" || lock.Peer.PID <= 0 ||
			lock.OwnerKeyUnregistered || len(lock.HolderHandoff) != 0 || lock.HolderSelfContradiction != "" ||
			(lock.HolderSource != CounterpartSourceContentionPayload && lock.HolderSource != CounterpartSourceNsSpanDerivation) ||
			(lock.HolderSite == "" && lock.BlockingFromSite == "") ||
			lock.LineStart <= 0 || lock.LineEnd <= lock.LineStart ||
			lock.ActualStartTs != 0 || lock.ActualEndTs != 0 || lock.EndTs <= lock.StartTs {
			continue
		}
		window := types.TraceLockWorkWindow{
			Kind: lock.BlockingKind, WaitSite: lock.BlockingFromSite, HolderSite: lock.HolderSite,
			WaiterTID: lock.Thread.PID, HolderTID: lock.Peer.PID, HolderSource: lock.HolderSource,
			Lock: types.ObservationSpan{StartTs: lock.StartTs, EndTs: lock.EndTs, LineStart: lock.LineStart, LineEnd: lock.LineEnd},
		}
		var waits []TimeWindow
		for _, state := range bundle.nativeTargetTimeline.Intervals {
			if state.State != StateSSleep && state.State != StateDSleep && state.State != StateIOWait {
				continue
			}
			start, end := max(state.StartTs, lock.StartTs), min(state.EndTs, lock.EndTs)
			if end > start {
				window.WaitMs += (end - start) * 1000
				if len(waits) > 0 && waits[len(waits)-1].EndTs == start {
					waits[len(waits)-1].EndTs = end
				} else {
					waits = append(waits, TimeWindow{StartTs: start, EndTs: end})
				}
			}
		}
		if len(waits) == 0 {
			continue
		}
		ownerQuery := Query{PID: lock.Peer.PID, TimeStart: waits[0].StartTs, TimeEnd: waits[len(waits)-1].EndTs,
			TimeStartSet: true, TimeEndSet: true, runCancel: q.runCancel}
		// The indexed frame already bounds the census. A display Top-N here
		// would silently alter both occurrence counts and ordinal alignment.
		spans, _ := FindSpanWindows(idx, ownerQuery, len(idx.Events))
		if len(spans) == 0 {
			windows = append(windows, window)
			continue
		}
		timeline := ThreadTimeline(idx, ownerQuery)
		if frequencyByCPU == nil {
			frequencyByCPU = make(map[int][]CPUStateFrequencyInterval)
			for _, cpu := range buildCPUStateFrequency(idx, Query{TimeStart: bundle.Window.StartTs, TimeEnd: bundle.Window.EndTs,
				CoreTopology: q.CoreTopology, runCancel: q.runCancel}).CPUs {
				frequencyByCPU[cpu.CPU] = cpu.Intervals
			}
		}
		var parents []TraceSpanSummary
		for _, span := range spans {
			if span.Kind != "sync" || span.Thread.PID != lock.Peer.PID || span.EndTs <= span.StartTs {
				continue
			}
			for len(parents) > 0 && parents[len(parents)-1].EndLine < span.EndLine {
				parents = parents[:len(parents)-1]
			}
			if slices.ContainsFunc(waits, func(wait TimeWindow) bool {
				return span.StartTs >= wait.StartTs && span.EndTs <= wait.EndTs
			}) {
				work := measureLockWorkInstance(span, timeline.Intervals, frequencyByCPU)
				for _, parent := range parents {
					work.Parents = append(work.Parents, parent.Name)
				}
				window.Work = append(window.Work, work)
			}
			parents = append(parents, span)
		}
		windows = append(windows, window)
	}
	if q.runCancel.fired() {
		return nil
	}
	return windows
}

func measureLockWorkInstance(span TraceSpanSummary, intervals []Interval, frequencyByCPU map[int][]CPUStateFrequencyInterval) types.TraceLockWorkInstance {
	work := types.TraceLockWorkInstance{Name: span.Name, ElapsedMs: span.DurationMs,
		Span: types.ObservationSpan{StartTs: span.StartTs, EndTs: span.EndTs, LineStart: span.StartLine, LineEnd: span.EndLine}}
	var weighted float64
	for _, state := range intervals[sort.Search(len(intervals), func(i int) bool { return intervals[i].EndTs > span.StartTs }):] {
		start, end := max(state.StartTs, span.StartTs), min(state.EndTs, span.EndTs)
		if start >= span.EndTs {
			break
		}
		if end <= start || state.State == StateUnknown {
			continue
		}
		ms := (end - start) * 1000
		work.SchedulerCoveredMs += ms
		switch state.State {
		case StateRunnable:
			work.RunnableMs += ms
		case StateRunning:
			work.RunningMs += ms
			if !state.CPUKnown {
				continue
			}
			if !slices.Contains(work.CPUs, state.CPU) {
				work.CPUs = append(work.CPUs, state.CPU)
			}
			frequencies := frequencyByCPU[state.CPU]
			for _, frequency := range frequencies[sort.Search(len(frequencies), func(i int) bool { return frequencies[i].EndTs > start }):] {
				if frequency.StartTs >= end {
					break
				}
				if !frequency.FrequencyKnown {
					continue
				}
				overlapMs := (min(end, frequency.EndTs) - max(start, frequency.StartTs)) * 1000
				weighted += float64(*frequency.FrequencyKHz) * overlapMs
				work.FrequencyCoveredMs += overlapMs
				if !slices.Contains(work.FrequencyLines, frequency.FrequencyLine) {
					work.FrequencyLines = append(work.FrequencyLines, frequency.FrequencyLine)
				}
			}
		}
	}
	if work.FrequencyCoveredMs > 0 {
		value := weighted / work.FrequencyCoveredMs
		work.WeightedKHz = &value
	}
	return work
}
