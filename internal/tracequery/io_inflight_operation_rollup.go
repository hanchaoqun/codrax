package tracequery

import "sort"

// A request belongs to one native operation within a source/layer/family/
// device tuple. The requests are disjoint as identities, not necessarily as
// wall-clock intervals. Merge integer endpoint deltas and sweep once; summing
// group peaks or non-empty durations would double-count concurrent intervals.
func buildIOInFlightOperationRollups(q Query, groups map[ioInFlightGroupKey]*ioInFlightGroupAccumulator, out *IOInFlightStats) bool {
	if out.Window == nil {
		return true
	}
	domains := map[ioInFlightGroupKey][]*ioInFlightGroupAccumulator{}
	for key, group := range groups {
		if q.runCancel.tick() {
			return false
		}
		if key.source == "" || key.layer == "" || key.family == "" || key.dev == "" || key.dev == "unknown" {
			continue
		}
		key.operation = ""
		domains[key] = append(domains[key], group)
	}
	for key, parts := range domains {
		if q.runCancel.tick() {
			return false
		}
		if len(parts) < 2 {
			continue // a singleton already has an identical group measurement
		}
		counts := &IOInFlightEndpointWindowCounts{}
		roll := IOInFlightOperationRollup{SourcePath: key.source, Layer: key.layer, EndpointFamily: key.family, Dev: key.dev,
			OperationCount: len(parts), EndpointWindowCounts: counts}
		acc := ioInFlightGroupAccumulator{deltas: map[float64]ioInFlightDelta{}}
		allKnown := true
		for _, p := range parts {
			if q.runCancel.tick() {
				return false
			}
			g := &p.group
			c := g.EndpointWindowCounts
			if g.Operation == "" || g.Operation == "unknown" || c == nil {
				allKnown = false // do not publish a known-only subset as a whole domain
				break
			}
			roll.FullResidenceMs = mergeIOResidence(roll.FullResidenceMs, roll.AcceptedPairCount, g.FullResidenceMs, g.AcceptedPairCount)
			roll.AcceptedPairCount += g.AcceptedPairCount
			roll.IssueCount += g.IssueCount
			counts.BothInside += c.BothInside
			counts.IssueOnly += c.IssueOnly
			counts.CompleteOnly += c.CompleteOnly
			counts.NeitherInside += c.NeitherInside
			// Preserve the owner even when its operation falls below the
			// detail cutoff. One extra entry marks an over-budget domain.
			if (c.IssueOnly > 0 || c.CompleteOnly > 0 || c.NeitherInside > 0) && len(roll.BoundaryOperations) <= ioInFlightGroupLimit {
				roll.BoundaryOperations = append(roll.BoundaryOperations, IOInFlightBoundaryOperation{
					Operation: g.Operation, IssueOnly: c.IssueOnly, CompleteOnly: c.CompleteOnly, NeitherInside: c.NeitherInside,
				})
			}
			for ts, d := range p.deltas {
				if q.runCancel.tick() {
					return false
				}
				// Operations may supply opposite sides of the same instant.
				// Count it once on the merged clock, not once per operation.
				acc.addDelta(ts, d)
			}
		}
		if !allKnown || roll.AcceptedPairCount == 0 {
			continue
		}
		if len(roll.BoundaryOperations) > ioInFlightGroupLimit {
			roll.BoundaryOperations = nil // do not name owners from an arbitrary subset
		}
		sort.Slice(roll.BoundaryOperations, func(i, j int) bool {
			return roll.BoundaryOperations[i].Operation < roll.BoundaryOperations[j].Operation
		})
		var peak IOInFlightPeakComposition
		if !finishIOInFlightGroup(q, &acc, *out.Window, &peak) {
			return false
		}
		roll.Values = acc.group.Values
		roll.SimultaneousEndpoints = acc.group.SimultaneousEndpoints
		roll.DepthDuration = acc.group.DepthDuration
		if roll.DepthDuration != nil && roll.DepthDuration.PeakDepth >= 2 {
			roll.PeakComposition = &peak
		}
		out.OperationRollups = append(out.OperationRollups, roll)
	}
	sort.Slice(out.OperationRollups, func(i, j int) bool {
		a, b := out.OperationRollups[i], out.OperationRollups[j]
		if a.AcceptedPairCount != b.AcceptedPairCount {
			return a.AcceptedPairCount > b.AcceptedPairCount
		}
		x, y := [...]string{a.SourcePath, a.Layer, a.EndpointFamily, a.Dev}, [...]string{b.SourcePath, b.Layer, b.EndpointFamily, b.Dev}
		for k := range x {
			if x[k] != y[k] {
				return x[k] < y[k]
			}
		}
		return false
	})
	if n := len(out.OperationRollups); n > ioInFlightGroupLimit {
		out.OmittedOperationRollups = n - ioInFlightGroupLimit
		out.OperationRollups = out.OperationRollups[:ioInFlightGroupLimit]
	}
	return true
}
