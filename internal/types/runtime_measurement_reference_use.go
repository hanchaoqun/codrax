package types

// A small measured depth is as inconclusive about a hardware queue as a
// large one. This limit survives even when no explanation units are shown.
const IORequestStateBoundary = "Request observations neither confirm nor rule out device queueing, saturation, idle time or thread waits."

// The same limits travel with query selection and the selected native
// rows. A complete file traversal is not an end-to-end visibility claim.
const (
	PacketVisibilityBoundary = "Scanning every record does not prove complete capture. Undecoded does not mean absent."
	PacketCutoffBoundary     = "Stop each opening at close (inclusive), else capture end. This cutoff cannot explain missing data."
	PacketTimingBoundary     = "Report the observed range, not fixed or immediate timing."
)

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
	const packetScope = " Scanned, decoded, retained per query and shown can differ. " + PacketVisibilityBoundary
	const packetRange = " Only explicit full-scan ranges cover omitted rows."
	const packetTiming = " " + PacketTimingBoundary + " Record time differences neither imply missing packets nor locate delay at capture point, link, intermediary, client, server, app or thread. Repeats cannot establish loss, fixed delay or added app RTT."
	switch u {
	case runtimeMeasurementReferenceInventory:
		switch view {
		case RuntimeMeasurementSummary:
			return "Totals cannot extend group lifetimes. Cite each operand: distribution for protocol, decode or direction counts; summary for truncation." + packetScope, true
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
		const triples = " Handshakes, not initiator data. Cite packet_tcp_first_byte summary for post-open counts."
		switch view {
		case RuntimeMeasurementSummary:
			return "Eligible SYN → SYN-ACK → ACK triples only. No unmatched-flow or failure census. Cite members for individual intervals." + triples + packetRange + packetTiming + packetScope, true
		case RuntimeMeasurementMembers:
			return "Retained in SYN packet order. Only SYN → third ACK spans all three packets." + triples + packetTiming + packetScope, true
		}
	case runtimeMeasurementReferenceTCPThroughput:
		const scope = " First-seen bytes are not deliveries. Repeats cannot prove or exclude peer receipt. No link capacity or app throughput." + packetTiming
		switch view {
		case RuntimeMeasurementSummary:
			return "Full capture counts, not rates. Cite member rows for rates." + scope + packetScope, true
		case RuntimeMeasurementMembers:
			return "Three disjoint contributions per window. Use actual observed duration; missing rates are not zero." + scope + packetScope, true
		}
	case runtimeMeasurementReferenceTCPFirstByte:
		const limit = " Cite this summary for exclusions and initiator data counts. " + PacketCutoffBoundary + " Compare only rows with both intervals; different packets can tie. ACKs, payload, missing data and capture span do not prove app request, response or timeout."
		switch view {
		case RuntimeMeasurementSummary:
			return "All eligible openings. Count anchored points only; cite members for exceptions." + packetRange + limit + packetTiming + packetScope, true
		case RuntimeMeasurementMembers:
			return "Offsets are positions, not lengths. No interval before initiator data. Missing is not zero." + limit + packetTiming + packetScope, true
		}
	case runtimeMeasurementReferenceTCPOverlaps:
		const boundary = " Repeated positions do not establish sequence holes, equal content, retransmission or loss. Capture visibility neither proves nor rules out peer receipt."
		switch view {
		case RuntimeMeasurementSummary:
			return "Candidates are a subset of overlapping packets. Keep packet and byte counts separate; cite members for examples." + packetRange + boundary + packetTiming + packetScope, true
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
