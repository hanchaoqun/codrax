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
	case "packet_dns_observation":
		return runtimeMeasurementReferenceDNS
	default:
		return runtimeMeasurementReferenceUnspecified
	}
}

func (u runtimeMeasurementReferenceUse) limit() string {
	switch u {
	case runtimeMeasurementReferenceDNS:
		return "Percentiles use all uniquely timed pairs, not the preview. No observed reply does not prove timeout or loss. Capture intervals are not server, app or thread time."
	case runtimeMeasurementReferenceSchedulerPopulation:
		return "Closed system-wide intervals; runnable is not running. Zero contribution is not absence. Peak or busy time does not prove sustained saturation or a thread cause."
	case runtimeMeasurementReferenceThreadStates:
		return "Only this thread's observed states. Running, runnable (waiting for CPU), sleep, D and I/O wait are distinct; zero in one cannot rule out another. Wakeup is not execution."
	case runtimeMeasurementReferenceSamples:
		return "Only recorded sample points and weights. Unknown sample type does not establish running; no sample is not inactivity. Samples do not prove duration, a call, or a cause."
	case runtimeMeasurementReferenceEndpoints:
		return "Use the selected endpoint phase and group, not search hits. Direction rows partition the total; directions can span operations. Starts and completions are events, not pairs. " + IORequestStateBoundary
	case runtimeMeasurementReferenceInFlight:
		return "Keep detail apart from subtotals and paired endpoints apart from raw events. Separate full residence, window union and summed request time. " + IORequestStateBoundary
	default:
		return ""
	}
}
