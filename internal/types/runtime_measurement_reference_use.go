package types

// A small measured depth is as inconclusive about a hardware queue as a
// large one. This limit survives even when no explanation units are shown.
const IORequestStateBoundary = "Request observations neither confirm nor rule out device queueing, saturation, idle time or thread waits."

// An interpretation boundary is producer teaching, not new evidence or a
// hard check on model prose. The current source/row binder owns when it can
// accompany a reference. Unknown producer semantics keep the legacy path.
type runtimeMeasurementReferenceUse uint8

const (
	runtimeMeasurementReferenceUnspecified runtimeMeasurementReferenceUse = iota
	runtimeMeasurementReferenceSchedulerPopulation
	runtimeMeasurementReferenceThreadStates
	runtimeMeasurementReferenceSamples
	runtimeMeasurementReferenceEndpoints
	runtimeMeasurementReferenceInFlight
	runtimeMeasurementReferenceDNS
	runtimeMeasurementReferenceInventory
	runtimeMeasurementReferenceFlows
	runtimeMeasurementReferenceTCPHandshakes
	runtimeMeasurementReferenceTCPOverlaps
	runtimeMeasurementReferenceTCPFirstByte
	runtimeMeasurementReferenceTCPThroughput
)

func (c runtimeMeasurementProducerContract) referenceUse() runtimeMeasurementReferenceUse {
	switch c.predicate {
	case "scheduler_concurrency":
		return runtimeMeasurementReferenceSchedulerPopulation
	case "thread_timeline_observation":
		return runtimeMeasurementReferenceThreadStates
	case RuntimeSamplingMeasurementPredicate:
		return runtimeMeasurementReferenceSamples
	case "io_activity":
		return runtimeMeasurementReferenceEndpoints
	case "io_inflight", RuntimeIOInFlightGroupsPredicate:
		return runtimeMeasurementReferenceInFlight
	case "packet_inventory_observation":
		return runtimeMeasurementReferenceInventory
	case "packet_flows_observation":
		return runtimeMeasurementReferenceFlows
	case "packet_dns_observation":
		return runtimeMeasurementReferenceDNS
	case "packet_tcp_handshakes_observation":
		return runtimeMeasurementReferenceTCPHandshakes
	case "packet_tcp_overlaps_observation":
		return runtimeMeasurementReferenceTCPOverlaps
	case "packet_tcp_throughput_observation":
		return runtimeMeasurementReferenceTCPThroughput
	case "packet_tcp_first_byte_observation":
		return runtimeMeasurementReferenceTCPFirstByte
	default:
		return runtimeMeasurementReferenceUnspecified
	}
}

// The producer owns both the interpretation limit and the row-address
// requirement. A single observation can expose different counting units.
func (u runtimeMeasurementReferenceUse) policy(view RuntimeMeasurementView) (limit string, citeRows bool) {
	const packetScope = " Query retention is not answer coverage. Unreported data may exist in the capture."
	const packetTiming = " Record time differences neither imply missing packets nor locate delay on a link, intermediary, client, server, app or thread."
	switch u {
	case runtimeMeasurementReferenceInventory:
		switch view {
		case RuntimeMeasurementSummary:
			return "Whole capture totals only. Cite distribution rows for category counts, not this total or the preview." + packetScope, true
		case RuntimeMeasurementDistribution:
			return "Each dimension partitions the whole capture. Sum within one dimension only; never add protocol, decode and direction totals together." + packetScope, true
		case RuntimeMeasurementMembers:
			return "Retained records only." + packetScope, true
		}
	case runtimeMeasurementReferenceFlows:
		switch view {
		case RuntimeMeasurementSummary:
			return "For a target, matched + nonmatching + unresolved = scanned. Grouped + ungrouped = in-scope records. Empty scope has zero frame byte sums but no times. Groups are not sessions." + packetScope, true
		case RuntimeMeasurementMembers:
			return "Directions belong to one retained endpoint group, not distinct connections. A/B do not establish client/server roles." + packetScope, true
		case RuntimeMeasurementDistribution:
			return "Reasons partition ungrouped in-scope records, not address misses or omitted groups." + packetScope, true
		}
	case runtimeMeasurementReferenceDNS:
		return "Percentiles use all uniquely timed pairs, not the preview. No observed reply does not prove timeout or loss." + packetTiming + packetScope, true
	case runtimeMeasurementReferenceTCPHandshakes:
		switch view {
		case RuntimeMeasurementSummary:
			return "Whole-capture count of eligible SYN → SYN-ACK → ACK triples, not all connections or failed attempts. No unmatched-flow census. Cite member rows for intervals." + packetTiming + packetScope, true
		case RuntimeMeasurementMembers:
			return "Retained in SYN packet order. Only SYN → third ACK spans all three packets." + packetTiming + packetScope, true
		}
	case runtimeMeasurementReferenceTCPThroughput:
		const scope = " First-observed sequence positions are not delivered bytes. Repeats cannot establish or rule out peer receipt. Neither link capacity nor application throughput is measured."
		switch view {
		case RuntimeMeasurementSummary:
			return "Full capture counts, not rates. Cite member rows for rates." + scope + packetScope, true
		case RuntimeMeasurementMembers:
			return "Three disjoint contributions per window. Use actual observed duration; missing rates are not zero." + scope + packetScope, true
		}
	case runtimeMeasurementReferenceTCPFirstByte:
		const limit = " First reverse data after initiator data can differ from stream offset zero, even at equal times. No application response or timeout proof."
		switch view {
		case RuntimeMeasurementSummary:
			return "Full eligible openings, not the preview. Count only anchored reverse points; cite members for exceptions." + limit + packetTiming + packetScope, true
		case RuntimeMeasurementMembers:
			return "Parenthesized byte offsets are positions, not lengths. A peer point before initiator data has no elapsed time; missing is not zero." + limit + packetTiming + packetScope, true
		}
	case runtimeMeasurementReferenceTCPOverlaps:
		const boundary = " Repeated positions do not establish sequence holes, equal content, retransmission or loss. Capture visibility neither proves nor rules out peer receipt."
		switch view {
		case RuntimeMeasurementSummary:
			return "Candidates are a subset of overlapping packets. Keep packet and byte counts separate; cite members for examples." + boundary + packetScope, true
		case RuntimeMeasurementMembers:
			return "Only rows with a SYN witness are candidates. Prior packet and elapsed time refer to the lowest repeated position, not the entire payload." + boundary + packetTiming + packetScope, true
		}
	case runtimeMeasurementReferenceSchedulerPopulation:
		return "Closed system-wide intervals; runnable is not running. Zero contribution is not absence. Peak or busy time does not prove sustained saturation or a thread cause.", false
	case runtimeMeasurementReferenceThreadStates:
		return "Only this thread's observed states. Running, runnable (waiting for CPU), sleep, D and I/O wait are distinct; zero in one cannot rule out another. Wakeup is not execution.", false
	case runtimeMeasurementReferenceSamples:
		return "Only recorded sample points and weights. Unknown sample type does not establish running; no sample is not inactivity. Samples do not prove duration, a call, or a cause.", false
	case runtimeMeasurementReferenceEndpoints:
		return "Cited endpoint phase/group, not search hits. Directions partition totals and may span operations. Event counts or deltas cannot establish pairs, tail state or residence. " + IORequestStateBoundary, true
	case runtimeMeasurementReferenceInFlight:
		return "Separate detail/subtotal; starts/paired starts/pairs; residence/union/area. " + IORequestStateBoundary, true
	}
	return "", false
}
