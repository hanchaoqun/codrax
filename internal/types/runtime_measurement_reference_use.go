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
	default:
		return runtimeMeasurementReferenceUnspecified
	}
}

// The producer owns both the interpretation limit and the row-address
// requirement. A single observation can expose different counting units.
func (u runtimeMeasurementReferenceUse) policy(view RuntimeMeasurementView) (limit string, citeRows bool) {
	switch u {
	case runtimeMeasurementReferenceInventory:
		switch view {
		case RuntimeMeasurementSummary:
			return "Whole capture totals only. Cite distribution rows for category counts, not this total or the preview.", true
		case RuntimeMeasurementDistribution:
			return "Each dimension partitions the whole capture. Sum within one dimension only; never add protocol, decode and direction totals together.", true
		case RuntimeMeasurementMembers:
			return "Record preview only. Absence here does not establish absence from the capture.", true
		}
	case runtimeMeasurementReferenceFlows:
		switch view {
		case RuntimeMeasurementSummary:
			return "For a target, matched + nonmatching + unresolved = scanned. Grouped + ungrouped = in-scope records. Empty scope has zero frame byte sums but no times. Groups are not sessions.", true
		case RuntimeMeasurementMembers:
			return "Directions belong to one displayed endpoint group, not distinct connections. A/B do not establish client/server roles.", true
		case RuntimeMeasurementDistribution:
			return "Reasons partition ungrouped in-scope records, not address misses or omitted groups.", true
		}
	case runtimeMeasurementReferenceDNS:
		return "Percentiles use all uniquely timed pairs, not the preview. No observed reply does not prove timeout or loss. Capture intervals are not server, app or thread time.", true
	case runtimeMeasurementReferenceTCPHandshakes:
		switch view {
		case RuntimeMeasurementSummary:
			return "Whole-capture count of eligible SYN → SYN-ACK → ACK triples, not all connections or failed attempts. Cite member rows for intervals.", true
		case RuntimeMeasurementMembers:
			return "Preview in SYN packet order. Only SYN → third ACK spans all three packets. Capture intervals do not prove server, application, or thread delay.", true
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
