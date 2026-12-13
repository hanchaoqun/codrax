package tracequery

import (
	"cmp"
	"fmt"
	"slices"
	"sort"

	"github.com/hanchaoqun/codrax/internal/types"
)

// MeasureFrameBlockingDiagnosis uses scheduler interval endpoints to avoid
// matching independent wakes, owner IDs or span lengths by resemblance.
func MeasureFrameBlockingDiagnosis(idx *Index, q Query, result Result) *types.TraceBlockingDiagnosis {
	if q.PID <= 0 || q.TimeEnd <= q.TimeStart || result.ViewCancellation != nil {
		return nil
	}
	target := ThreadRef{PID: q.PID}
	targetQuery := Query{PID: q.PID, TimeStart: q.TimeStart, TimeEnd: q.TimeEnd, TimeStartSet: true, TimeEndSet: true, runCancel: q.runCancel}
	cache := newChainQueryCache(idx, q.runCancel)
	var timeline TimelineResult
	var binder *TargetWindowBinderWaitInventory
	var locks []CriticalBlockingCandidate
	if b := result.FrameRootCauseBundle; b != nil && b.nativeTargetTimeline != nil && b.Target.PID == q.PID &&
		b.Window.StartTs == q.TimeStart && b.Window.EndTs == q.TimeEnd {
		timeline = *b.nativeTargetTimeline
		if b.TargetWindowStates != nil {
			binder = b.TargetWindowStates.BinderWaitInventory
		}
		if b.CriticalBlocking != nil {
			locks = b.CriticalBlocking.Items
		}
	} else {
		timeline = cache.timeline(targetQuery, target)
	}
	if timeline.IntegrityFailure != "" {
		return nil
	}
	target = timeline.Thread
	const minWaitMs = 1.0
	var waits []Interval
	var totalWait float64
	for _, wait := range timeline.Intervals {
		if binderInventorySleep(wait) {
			totalWait += wait.DurationMs
			if wait.DurationMs >= minWaitMs {
				waits = append(waits, wait)
			}
		}
	}
	if totalWait < minWaitMs {
		return nil
	}
	slices.SortFunc(waits, func(a, b Interval) int {
		return cmp.Or(cmp.Compare(b.DurationMs, a.DurationMs), cmp.Compare(a.StartLine, b.StartLine))
	})
	if binder == nil && !idx.RelationScoped {
		binder = buildTargetWindowBinderWaitInventory(idx, targetQuery, timeline, TimeWindow{StartTs: q.TimeStart, EndTs: q.TimeEnd})
	}
	if len(locks) == 0 && result.WindowStats != nil {
		for _, row := range collectBlockingSpanRows(idx, targetQuery, *result.WindowStats) {
			locks = append(locks, row.cand)
		}
	}
	byCPU, coreSource := resolveCoreTopology(idx, q.CoreTopology)
	capability := cache.coreCapability(q.CoreTopology)
	var bestCapacity float64
	for cpu := range byCPU {
		if capacity, known := capability.capabilityForKnown(cpu); known {
			bestCapacity = max(bestCapacity, capacity)
		}
	}
	out := &types.TraceBlockingDiagnosis{
		Target: types.RuntimeWakeupThread(target), Window: types.ObservationSpan{StartTs: q.TimeStart, EndTs: q.TimeEnd},
		CoreSource: coreSource,
	}
	wakeups := map[int]map[int]*Event{target.PID: waitClosingWakeups(cache, target)}
	out.Recurring = frameRecurringWaits(idx, targetQuery, timeline, wakeups[target.PID])
	peerTimelines := map[int]TimelineResult{target.PID: timeline}
	peerSpans := map[int][]TraceSpanSummary{}
	spansFor := func(pid int) []TraceSpanSummary {
		if _, cached := peerSpans[pid]; !cached {
			spanQuery := targetQuery
			spanQuery.PID = pid
			// Count every closed marker before choosing a few examples to display.
			peerSpans[pid], _ = FindSpanWindows(idx, spanQuery, len(idx.Events))
		}
		return peerSpans[pid]
	}
	var measure func(ThreadRef, Interval, int) types.TraceBlockingWait
	measure = func(waiter ThreadRef, wait Interval, depth int) types.TraceBlockingWait {
		out := types.TraceBlockingWait{Waiter: types.RuntimeWakeupThread(waiter),
			Wait:  types.ObservationSpan{StartTs: wait.StartTs, EndTs: wait.EndTs, LineStart: wait.StartLine, LineEnd: wait.EndLine},
			State: string(wait.State), Caller: wait.BlockedReasonCaller}
		if waiter.PID == target.PID {
			for _, lock := range locks {
				if lock.Thread.PID == waiter.PID && lock.BlockingKind != "" && lock.StartTs <= wait.StartTs && lock.EndTs >= wait.EndTs {
					id := firstPositive(lock.OwnerTidRaw, lock.Peer.PID)
					source := lock.HolderSource
					if len(lock.HolderHandoff) != 0 || lock.HolderSelfContradiction != "" {
						source = ""
					}
					out.Lock = &types.TraceBlockingLock{Object: firstNonEmpty(lock.HolderSite, lock.WaitObject, lock.BlockingKind),
						OwnerID: id, Holder: types.RuntimeWakeupThread(lock.Peer), Source: source, MarkerLine: lock.LineStart,
						Marker: types.ObservationSpan{StartTs: lock.StartTs, EndTs: lock.EndTs, LineStart: lock.LineStart, LineEnd: lock.LineEnd}}
					break
				}
			}
			if binder != nil {
				for _, call := range binder.Occurrences {
					if call.StartLine == wait.StartLine && call.EndLine == wait.EndLine {
						out.Binder = &types.TraceBlockingBinder{Receiver: types.RuntimeWakeupThread(call.Peer),
							Transaction: call.RequestTransactionID, Service: types.ObservationSpan{StartTs: call.RequestReceiveTs,
								EndTs: call.ReplySendTs, LineStart: call.RequestReceiveLine, LineEnd: call.ReplySendLine}}
						break
					}
				}
			}
		}
		wake := wakeups[waiter.PID][firstPositive(wait.WakeupLine, wait.EndLine)]
		if wake != nil && wake.Ts != wait.EndTs {
			wake = nil
		}
		var peer ThreadRef
		if wake != nil {
			out.WakeupLine = wake.Line
			peer = ThreadRef{PID: wake.PID, TGID: wake.TGID, Comm: wake.Comm}
			out.Waker = types.RuntimeWakeupThread(peer)
		}
		if out.Binder == nil && (out.Lock == nil || out.Lock.Source == "") {
			rawLock, preceding := blockingWaitMarker(idx, waiter, wait, peerTimelines[waiter.PID], spansFor(waiter.PID))
			if rawLock != nil {
				out.Lock = rawLock
			} else if out.Lock == nil {
				out.PrecedingLock = preceding
			}
		}
		if out.Binder != nil {
			peer = ThreadRef(out.Binder.Receiver)
		} else if out.Lock != nil && (out.Lock.Source == CounterpartSourceContentionPayload ||
			out.Lock.Source == CounterpartSourceNsSpanDerivation) {
			peer = ThreadRef(out.Lock.Holder)
		}
		if peer.PID <= 0 || peer.PID == waiter.PID {
			return out
		}
		account := &types.TraceBlockingPeer{Thread: types.RuntimeWakeupThread(peer)}
		out.Peer = account
		pt, cached := peerTimelines[peer.PID]
		if !cached {
			peerQuery := targetQuery
			peerQuery.PID = peer.PID
			pt = cache.timeline(peerQuery, peer)
			peerTimelines[peer.PID] = pt
		}
		var upstream Interval
		foundUpstream := false
		var covered float64
		var modeledMs, modelCoveredMs float64
		cpus := map[string]float64{}
		var running []Interval
		var runningWindows []TimeWindow
		var longestMs float64
		for _, state := range pt.Intervals[sort.Search(len(pt.Intervals), func(i int) bool { return pt.Intervals[i].EndTs > wait.StartTs }):] {
			lo, hi := max(wait.StartTs, state.StartTs), min(wait.EndTs, state.EndTs)
			if hi <= lo {
				break
			}
			ms := (hi - lo) * 1000
			switch state.State {
			case StateRunning:
				account.RunningMs += ms
				part := state
				part.StartTs, part.EndTs, part.DurationMs = lo, hi, ms
				running = append(running, part)
				runningWindows = append(runningWindows, TimeWindow{StartTs: lo, EndTs: hi})
				if ms > longestMs {
					longestMs = ms
					account.LongestRun = types.ObservationSpan{StartTs: lo, EndTs: hi, LineStart: state.StartLine, LineEnd: state.EndLine}
					account.LongestRunCPU = nil
					if state.CPUKnown {
						cpu := state.CPU
						account.LongestRunCPU = &cpu
					}
				}
				if state.CPUKnown {
					class := byCPU[state.CPU]
					if class == "" {
						class = fmt.Sprintf("CPU%d", state.CPU)
					}
					cpus[class] += ms
					if capacity, known := capability.capabilityForKnown(state.CPU); known && bestCapacity > 0 {
						modelCoveredMs += ms
						modeledMs += ms * (1 - capacity/bestCapacity)
					}
				}
			case StateRunnable:
				account.RunnableMs += ms
			case StateSSleep:
				account.SleepMs += ms
			case StateDSleep:
				account.DStateMs += ms
			case StateIOWait:
				account.IOWaitMs += ms
			default:
				continue
			}
			covered += ms
			if state.BlockedReasonCaller != "" && !slices.Contains(account.WaitSites, state.BlockedReasonCaller) && len(account.WaitSites) < 3 {
				account.WaitSites = append(account.WaitSites, state.BlockedReasonCaller)
			}
			if depth > 0 && binderInventorySleep(state) && state.EndTs < wait.EndTs &&
				ms > max(minWaitMs, upstream.DurationMs) {
				upstream, foundUpstream = state, true
				upstream.StartTs, upstream.EndTs, upstream.DurationMs = lo, hi, ms
			}
		}
		account.UncoveredMs = max((wait.EndTs-wait.StartTs)*1000-covered, 0)
		if modeledMs > 0 && account.RunningMs-modelCoveredMs < 0.000001 {
			account.PlacementModelMs = &modeledMs
		}
		for class, ms := range cpus {
			account.CPUTime = append(account.CPUTime, types.TraceBlockingCPU{Class: class, RunningMs: ms})
		}
		slices.SortFunc(account.CPUTime, func(a, b types.TraceBlockingCPU) int {
			return cmp.Or(cmp.Compare(b.RunningMs, a.RunningMs), cmp.Compare(a.Class, b.Class))
		})
		if foundUpstream {
			if wakeups[peer.PID] == nil {
				wakeups[peer.PID] = waitClosingWakeups(cache, peer)
			}
			next := measure(peer, upstream, depth-1)
			out.Upstream = &next
		}
		if account.RunningMs >= minWaitMs {
			measureBlockingPeerWork(account, wait, spansFor(peer.PID), pt.Intervals, runningWindows)
			if account.RunningMs-modelCoveredMs < 0.000001 {
				ideal, basis := cache.supplyFoldRunningIntervals(q, wait.StartTs, wait.EndTs, running)
				if basis.ReferenceClass != "" && basis.UnknownMs < 0.000001 && ideal < account.RunningMs-0.000001 {
					savings := account.RunningMs - ideal
					account.SupplyModelMs, account.SupplyReferenceKHz = &savings, basis.FmaxKHz
				}
			}
		}
		return out
	}
	const displayLimit = 5
	for _, wait := range waits[:min(displayLimit, len(waits))] {
		out.Waits = append(out.Waits, measure(target, wait, 4))
	}
	out.Omitted = len(waits) - len(out.Waits)
	if q.runCancel.fired() || len(out.Waits)+len(out.Recurring) == 0 {
		return nil
	}
	return out
}

func frameRecurringWaits(idx *Index, q Query, timeline TimelineResult, closes map[int]*Event) []types.TraceRecurringWait {
	type key struct {
		pid   int
		phase string
	}
	var phases []TraceSpanSummary
	spans, _ := FindSpanWindows(idx, q, 256)
	for _, span := range spans {
		switch span.Name {
		case "layout", "measure", "traversal", "postAndWait":
			if span.Kind == "sync" && span.Thread.PID == q.PID {
				phases = append(phases, span)
			}
		}
	}
	groups := map[key]types.TraceRecurringWait{}
	for _, wait := range timeline.Intervals {
		if !binderInventorySleep(wait) {
			continue
		}
		wake := closes[firstPositive(wait.WakeupLine, wait.EndLine)]
		if wake == nil || wake.PID <= 0 || wake.Ts != wait.EndTs {
			continue
		}
		var phase string
		var narrowest float64
		for _, span := range phases {
			if span.StartTs <= wait.StartTs && wait.EndTs <= span.EndTs && (narrowest == 0 || span.DurationMs < narrowest) {
				narrowest = span.DurationMs
				phase = span.Name
			}
		}
		k := key{wake.PID, phase}
		group := groups[k]
		if group.Count == 0 {
			group.Waker = types.RuntimeWakeupThread{PID: wake.PID, TGID: wake.TGID, Comm: wake.Comm}
			group.Phase, group.FirstLine = phase, wake.Line
		}
		group.Count++
		group.WaitMs += wait.DurationMs
		groups[k] = group
	}
	var recurring []types.TraceRecurringWait
	for _, group := range groups {
		if group.Count > 1 && group.WaitMs >= 2 {
			recurring = append(recurring, group)
		}
	}
	slices.SortFunc(recurring, func(a, b types.TraceRecurringWait) int {
		return cmp.Or(cmp.Compare(b.WaitMs, a.WaitMs), cmp.Compare(a.FirstLine, b.FirstLine))
	})
	return recurring[:min(4, len(recurring))]
}
