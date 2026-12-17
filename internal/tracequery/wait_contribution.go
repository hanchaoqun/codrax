package tracequery

import (
	"cmp"
	"slices"
	"sort"

	"github.com/hanchaoqun/codrax/internal/types"
)

// DependencyWaitAccount measures scheduler coverage along observed wakeup
// paths. A peer's coverage never establishes that it caused its entire share.
func dependencyWaitAccount(q Query, cache *chainQueryCache, chain *ChainResult, target []Interval) *types.TraceDependencyWaitAccount {
	accounts := make(map[int]*types.TraceDependencyWaitPeer)
	states := make(map[int]map[ThreadState][]foldInterval)
	var targetWaits, observed []foldInterval
	for _, interval := range target {
		switch interval.State {
		case StateSSleep, StateDSleep, StateIOWait:
			targetWaits = append(targetWaits, foldInterval{start: interval.StartTs, end: interval.EndTs})
		}
	}
	targetWaits, _ = foldIntervalUnionWithDisjoint(targetWaits)
	impacts := chain.CausalImpacts
	if short := shortWaitPeerImpacts(q, cache, chain.Target, target); len(short) > 0 {
		impacts = append(slices.Clone(impacts), short...)
	}
	for _, impact := range impacts {
		if q.runCancel.tick() {
			return nil
		}
		if !impact.OnChain || impact.ChainDepth == 0 || impact.Thread.PID == chain.Target.PID {
			continue
		}
		tid := impact.Thread.PID
		if accounts[tid] == nil {
			accounts[tid] = &types.TraceDependencyWaitPeer{TID: tid, Name: impact.Thread.Comm}
			states[tid] = make(map[ThreadState][]foldInterval)
		}
		peer := accounts[tid]
		peer.Occurrences++
		if impact.LineStart > 0 && (peer.FirstLine == 0 || impact.LineStart < peer.FirstLine) {
			peer.FirstLine = impact.LineStart
		}
		for _, interval := range impact.projectedIntervals {
			switch interval.State {
			case StateRunning, StateRunnable, StateSSleep, StateDSleep, StateIOWait:
				first := sort.Search(len(targetWaits), func(i int) bool { return targetWaits[i].end > interval.StartTs })
				for _, wait := range targetWaits[first:] {
					if wait.start >= interval.EndTs {
						break
					}
					part := foldInterval{start: max(interval.StartTs, wait.start), end: min(interval.EndTs, wait.end)}
					states[tid][interval.State] = append(states[tid][interval.State], part)
					observed = append(observed, part)
				}
			}
		}
	}
	if len(observed) == 0 {
		return nil
	}
	total, _ := foldIntervalUnionMs(targetWaits)
	covered, _ := foldIntervalUnionMs(observed)
	out := &types.TraceDependencyWaitAccount{WaitMs: total, CoveredMs: covered, UncoveredMs: max(total-covered, 0)}
	var combined float64
	for tid, peer := range accounts {
		peer.RunningMs, _ = foldIntervalUnionMs(states[tid][StateRunning])
		peer.RunnableMs, _ = foldIntervalUnionMs(states[tid][StateRunnable])
		peer.SleepMs, _ = foldIntervalUnionMs(states[tid][StateSSleep])
		peer.DStateMs, _ = foldIntervalUnionMs(states[tid][StateDSleep])
		peer.IOWaitMs, _ = foldIntervalUnionMs(states[tid][StateIOWait])
		peer.CoveredMs = peer.RunningMs + peer.RunnableMs + peer.SleepMs + peer.DStateMs + peer.IOWaitMs
		if peer.CoveredMs > 0 {
			combined += peer.CoveredMs
			out.Peers = append(out.Peers, *peer)
		}
	}
	out.PeerOverlapMs = max(combined-covered, 0)
	slices.SortFunc(out.Peers, func(a, b types.TraceDependencyWaitPeer) int {
		return cmp.Or(cmp.Compare(b.CoveredMs, a.CoveredMs), cmp.Compare(a.TID, b.TID))
	})
	return out
}

// Repeated short sleeps can justify one lookup per waker without expanding
// each occurrence into another recursive chain.
func shortWaitPeerImpacts(q Query, cache *chainQueryCache, target ThreadRef, intervals []Interval) []WakeupCausalImpact {
	type group struct {
		thread ThreadRef
		waits  []foldInterval
		total  float64
		line   int
	}
	byPeer := make(map[int]*group)
	var wakeups map[int]*Event
	for _, interval := range intervals {
		if q.runCancel.tick() {
			return nil
		}
		if interval.State != StateSSleep || interval.DurationMs <= 0 || interval.DurationMs >= q.MinDurationMs {
			continue
		}
		if wakeups == nil {
			wakeups = waitClosingWakeups(cache, target)
		}
		wake := wakeups[interval.EndLine]
		if wake == nil || wake.PID <= 0 || wake.PID == target.PID || wake.Ts <= interval.StartTs || wake.Ts > interval.EndTs {
			continue
		}
		g := byPeer[wake.PID]
		if g == nil {
			g = &group{thread: ThreadRef{PID: wake.PID, TGID: wake.TGID, Comm: wake.Comm}, line: wake.Line}
			byPeer[wake.PID] = g
		}
		g.waits = append(g.waits, foldInterval{start: interval.StartTs, end: wake.Ts})
		g.total += (wake.Ts - interval.StartTs) * 1000
	}
	var ranked []*group
	for _, g := range byPeer {
		if len(g.waits) > 1 && g.total >= q.MinDurationMs {
			ranked = append(ranked, g)
		}
	}
	slices.SortFunc(ranked, func(a, b *group) int {
		return cmp.Or(cmp.Compare(b.total, a.total), cmp.Compare(a.thread.PID, b.thread.PID))
	})
	var impacts []WakeupCausalImpact
	for _, g := range ranked[:min(max(q.MaxBranches, 0), len(ranked))] {
		if threadIncarnationConflictForQuery(cache.idx, q, g.thread.PID) != nil {
			continue
		}
		tq := q
		tq.PID, tq.Thread = g.thread.PID, g.thread.Comm
		tq.TimeStart, tq.TimeEnd = g.waits[0].start, g.waits[len(g.waits)-1].end
		tl := cache.timeline(tq, g.thread)
		if tl.IntegrityFailure != "" {
			continue
		}
		for _, wait := range g.waits {
			first := sort.Search(len(tl.Intervals), func(i int) bool { return tl.Intervals[i].EndTs > wait.start })
			impact := WakeupCausalImpact{Thread: g.thread, OnChain: true, ChainDepth: 1, LineStart: g.line}
			for _, state := range tl.Intervals[first:] {
				if state.StartTs >= wait.end {
					break
				}
				state.StartTs, state.EndTs = max(state.StartTs, wait.start), min(state.EndTs, wait.end)
				impact.projectedIntervals = append(impact.projectedIntervals, state)
			}
			impacts = append(impacts, impact)
		}
	}
	return impacts
}

// The timeline's sleep endpoint already supplies the closing trace line.
// Index it once rather than searching the same wakeup roster for every wait.
func waitClosingWakeups(cache *chainQueryCache, target ThreadRef) map[int]*Event {
	wakeups := make(map[int]*Event)
	visit := func(i int) {
		event := &cache.idx.Events[i]
		if (event.Type == EventSchedWakeup || event.Type == EventSchedWaking) &&
			!schedWakeupStartsNewIncarnation(*event) && threadMatches(target, event.WakeePID, event.WakeeComm) {
			wakeups[event.Line] = event
		}
	}
	if ids, indexed := cache.wakeupsForThread(target); indexed {
		for _, id := range ids {
			visit(id)
		}
	} else {
		for i := range cache.idx.Events {
			visit(i)
		}
	}
	return wakeups
}
