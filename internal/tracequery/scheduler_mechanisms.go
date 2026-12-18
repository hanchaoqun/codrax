package tracequery

import (
	"fmt"
	"slices"
	"sort"

	"github.com/hanchaoqun/codrax/internal/types"
)

type schedulerMechanismAmount struct {
	intervals   []foldInterval
	ms          float64
	first, last int
}

func (a *schedulerMechanismAmount) add(start, end float64, first, last int, factor float64) {
	if end <= start || factor <= 0 {
		return
	}
	a.intervals = append(a.intervals, foldInterval{start: start, end: end})
	a.ms += float64(jointTimeNS(end)-jointTimeNS(start)) / 1e6 * factor
	applyLineRange(&a.first, &a.last, first)
	applyLineRange(&a.first, &a.last, last)
}

func measureSchedulerMechanisms(idx *Index, q Query, target ThreadRef, cache *chainQueryCache, inspectIRQ, inspectPlacement bool) []RootCauseRankItem {
	// A rank can be rebuilt from the published chain and stats alone. Only
	// the optional scheduler measurements require a physical event index.
	if idx == nil || target.PID <= 0 || q.TargetScope == TargetScopeProcess || len(idx.TraceArtifacts) != 1 || idx.RelationScoped {
		return nil
	}
	timeline := cache.timeline(q, target)
	if timeline.IntegrityFailure != "" || timeline.MeasurementDomain == nil {
		return nil
	}
	running := make(map[int][]Interval)
	for _, it := range timeline.Intervals {
		if it.State == StateRunning && it.CPUKnown {
			running[it.CPU] = append(running[it.CPU], it)
		}
	}
	if len(running) == 0 {
		return nil
	}
	amounts := make(map[string]*schedulerMechanismAmount)
	record := func(token string, start, end float64, first, last int, factor float64) {
		if amounts[token] == nil {
			amounts[token] = new(schedulerMechanismAmount)
		}
		amounts[token].add(start, end, first, last, factor)
	}
	if inspectIRQ {
		for _, typ := range []EventType{EventIRQ, EventSoftIRQ} {
			computeInterruptActivityWithPairs(idx, q, typ, nil, 1, func(begin, end Event, a, b float64) {
				for _, it := range running[begin.CPU] {
					record(types.TraceIRQRunningOverlap, max(a, it.StartTs), min(b, it.EndTs), begin.Line, end.Line, 1)
				}
			})
		}
	}
	topology := cache.coreCapability(q.CoreTopology)
	cache.buildFreqIndex()
	cache.buildFreqLimitIndex()
	for cpu, runs := range running {
		if cache.frequencyLaneUnsafe(cpu) || cache.frequencyLimitLaneUnsafe(cpu) {
			continue
		}
		points, caps := cache.freqByCPU[cpu], cache.freqLimitByCPU[cpu]
		reference := topology.fmaxByCluster[topology.clusterLabelFor(cpu)]
		// A CPU-local measured maximum supplies a scoped reference even if
		// there is no reliable membership map for a multi-CPU domain.
		if reference <= 0 {
			for _, point := range points {
				reference = max(reference, point.khz)
			}
		}
		if reference <= 0 {
			continue
		}
		if len(points) == 0 {
			continue
		}
		rises := make([]int, len(points))
		var pending []int
		for i, point := range points {
			rises[i] = len(points)
			for len(pending) > 0 && point.khz > points[pending[len(pending)-1]].khz {
				rises[pending[len(pending)-1]] = i
				pending = pending[:len(pending)-1]
			}
			pending = append(pending, i)
		}
		for _, run := range runs {
			first := max(0, sort.Search(len(points), func(i int) bool { return points[i].ts > run.StartTs })-1)
			for i := first; i < len(points) && points[i].ts < run.EndTs; i++ {
				point := points[i]
				if point.khz <= 0 || point.khz >= reference {
					continue
				}
				a, b := max(run.StartTs, point.ts), run.EndTs
				if i+1 < len(points) {
					b = min(b, points[i+1].ts)
				}
				for a < b {
					at := sort.Search(len(caps), func(i int) bool { return caps[i].ts > a })
					end, ceiling := b, reference
					if at < len(caps) {
						end = min(end, caps[at].ts)
					}
					if at > 0 && caps[at-1].khz > 0 {
						ceiling = min(ceiling, caps[at-1].khz)
					}
					if ceiling < reference && float64(point.khz) >= .98*float64(ceiling) && float64(point.khz) <= 1.02*float64(ceiling) {
						record(types.TraceResourceFrequencyCap, a, end, run.StartLine, run.EndLine, 1-float64(point.khz)/float64(reference))
					} else if rise := rises[i]; rise < len(points) && points[rise].ts < run.EndTs &&
						jointTimeNS(points[rise].ts)-jointTimeNS(a) >= 1_000_000 && point.khz < ceiling {
						record(types.TraceFrequencyRampDelay, a, end, run.StartLine, run.EndLine, 1-float64(point.khz)/float64(ceiling))
					}
					a = end
				}
			}
		}
	}
	// A frequency co-movement estimate supports the existing supply model,
	// not an independent assertion that a faster CPU was available. Placement
	// requires a declared or independently keyed topology as well as occupancy.
	if inspectPlacement && schedulerPlacementTopologyKnown(topology) && schedulerStateIntegrityFailureForQuery(idx, q, 0) == nil {
		measureCapacityPlacements(idx, q, target, running, topology, record)
	}
	var items []RootCauseRankItem
	for _, token := range []string{types.TraceIRQRunningOverlap, types.TraceResourceFrequencyCap, types.TraceFrequencyRampDelay, types.TraceCapacityRestrictedRunning, types.TraceHigherCapacityIdle, types.TraceHigherCapacityOccupied} {
		a := amounts[token]
		if a == nil {
			continue
		}
		merged := foldIntervalUnion(a.intervals)
		if !types.TraceSchedulerEstimateMechanism(token) {
			a.ms = 0
			for _, it := range merged {
				a.ms += float64(jointTimeNS(it.end)-jointTimeNS(it.start)) / 1e6
			}
		}
		minimumMS := max(1, (q.TimeEnd-q.TimeStart)*50)
		if types.TraceSchedulerEstimateMechanism(token) {
			minimumMS = 1 // Workbench's minimum frequency-explanation amount.
		}
		if a.ms < minimumMS {
			continue
		}
		item := rootCauseItem(token, target, a.ms, 1, a.first, a.last, "window_stats.scheduler_mechanisms",
			fmt.Sprintf("%s %.3f ms in the analyzed thread. Frame deadline dependency requires separate evidence.", types.TraceSemanticWorkLabel(token, false), a.ms))
		item.StartTs, item.EndTs = merged[0].start, merged[len(merged)-1].end
		item.PhysicalSourcePath = idx.TraceArtifacts[0].SourcePath
		item.SpanName = types.TraceSemanticWorkLabel(token, false)
		item.EffectiveImpactMs = a.ms
		item.OnChainBasis = RootCauseOnChainBasisSelfDeterministicSpan
		item.Causality = RootCauseCausalitySelfDeterministic
		item.ChainRelevance = "on_chain"
		item.semanticMemberIntervals = merged
		items = append(items, item)
	}
	return items
}

func schedulerPlacementTopologyKnown(topology coreCapabilityMap) bool {
	return topology.usable() && (topology.domains.source == ClusterFreqSourceExplicit ||
		topology.topologySource == CoreCapabilityTopologyKeyedRail || topology.source == CoreCapabilitySourceEvidence)
}

func measureCapacityPlacements(idx *Index, q Query, target ThreadRef, running map[int][]Interval, topology coreCapabilityMap, record func(string, float64, float64, int, int, float64)) {
	switches := make(map[int][]Event)
	targetSwitch := make(map[int]Event)
	for _, ev := range idx.Events {
		if q.runCancel.tick() {
			return
		}
		if ev.Type == EventSchedSwitch {
			cpuEvents := switches[ev.CPU]
			if len(cpuEvents) > 0 && cpuEvents[len(cpuEvents)-1].Ts > q.TimeEnd {
				continue
			}
			switches[ev.CPU] = append(cpuEvents, ev)
			if ev.NextPID == target.PID && len(ev.NextInfoAllowedCPUs) > 0 && ev.Ts <= q.TimeEnd {
				targetSwitch[ev.Line] = ev
			}
		}
	}
	maxCap := 0.0
	for _, cap := range topology.capByCluster {
		maxCap = max(maxCap, cap)
	}
	for cpu, runs := range running {
		actual, known := topology.capabilityForKnown(cpu)
		if !known || actual >= maxCap {
			continue
		}
		for _, run := range runs {
			witness, found := targetSwitch[run.StartLine]
			if !found || !slices.Contains(witness.NextInfoAllowedCPUs, cpu) {
				continue
			}
			var higher []int
			known = true
			for _, allowed := range witness.NextInfoAllowedCPUs {
				cap, ok := topology.capabilityForKnown(allowed)
				known = known && ok
				if ok && cap > actual {
					higher = append(higher, allowed)
				}
			}
			if !known {
				continue
			}
			if len(higher) == 0 {
				record(types.TraceCapacityRestrictedRunning, run.StartTs, run.EndTs, run.StartLine, run.EndLine, 1)
				continue
			}
			// Classify only intervals with separately witnessed occupancy on
			// every available faster core. Missing lanes remain unknown.
			measureHigherCPUOverlap(switches, higher, run, record)
		}
	}
}

func measureHigherCPUOverlap(switches map[int][]Event, higher []int, run Interval, record func(string, float64, float64, int, int, float64)) {
	var busy, idle [][]foldInterval
	for _, cpu := range higher {
		var coreBusy, coreIdle []foldInterval
		events := switches[cpu]
		for i := 1; i < len(events); i++ {
			prev, curr := events[i-1], events[i]
			if prev.NextPID != curr.PrevPID || prev.Ts >= curr.Ts {
				continue
			}
			a, b := max(prev.Ts, run.StartTs), min(curr.Ts, run.EndTs)
			if b <= a {
				continue
			}
			if prev.NextPID == 0 {
				coreIdle = append(coreIdle, foldInterval{start: a, end: b})
			} else {
				coreBusy = append(coreBusy, foldInterval{start: a, end: b})
			}
		}
		busy = append(busy, coreBusy)
		idle = append(idle, coreIdle)
	}
	allBusy := []foldInterval{{start: run.StartTs, end: run.EndTs}}
	for _, span := range busy {
		allBusy = intersectSchedulerSpans(allBusy, span)
	}
	for _, it := range allBusy {
		record(types.TraceHigherCapacityOccupied, it.start, it.end, run.StartLine, run.EndLine, 1)
	}
	for _, spans := range idle {
		for _, it := range spans {
			record(types.TraceHigherCapacityIdle, it.start, it.end, run.StartLine, run.EndLine, 1)
		}
	}
}

func intersectSchedulerSpans(a, b []foldInterval) []foldInterval {
	var out []foldInterval
	for _, l := range a {
		for _, r := range b {
			start, end := max(l.start, r.start), min(l.end, r.end)
			if end > start {
				out = append(out, foldInterval{start: start, end: end})
			}
		}
	}
	return foldIntervalUnion(out)
}
