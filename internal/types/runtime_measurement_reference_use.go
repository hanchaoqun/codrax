package types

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
	default:
		return runtimeMeasurementReferenceUnspecified
	}
}

func (u runtimeMeasurementReferenceUse) limit() string {
	switch u {
	case runtimeMeasurementReferenceSchedulerPopulation:
		return "Closed system-wide intervals; runnable is not running. Zero contribution is not absence. Peak or busy time does not prove sustained saturation or a thread cause."
	case runtimeMeasurementReferenceThreadStates:
		return "Only this thread's observed states. Running, runnable (waiting for CPU), sleep, D and I/O wait are distinct; zero in one cannot rule out another. Wakeup is not execution."
	case runtimeMeasurementReferenceSamples:
		return "Only recorded sample points and weights. Unknown sample type does not establish running; no sample is not inactivity. Samples do not prove duration, a call, or a cause."
	case runtimeMeasurementReferenceEndpoints:
		return "Only the cited endpoint phase and group. Use the native selection, not expanded search hits. Starts and completions are separate events, not pairs."
	case runtimeMeasurementReferenceInFlight:
		return "Use the cited group only; detail is not subtotal. Separate full residence, window union and summed request time. Neither device state, queue nor thread wait follows."
	default:
		return ""
	}
}
