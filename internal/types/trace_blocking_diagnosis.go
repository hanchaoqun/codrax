package types

// TraceBlockingDiagnosis measures a frame's major waits and each peer in
// the interval during which the downstream thread was waiting.
type TraceBlockingDiagnosis struct {
	Target     RuntimeWakeupThread  `json:"target"`
	Window     ObservationSpan      `json:"window"`
	Waits      []TraceBlockingWait  `json:"waits"`
	Recurring  []TraceRecurringWait `json:"recurring_waits,omitempty"`
	Omitted    int                  `json:"additional_waits,omitempty"`
	CoreSource string               `json:"core_source,omitempty"`
}

type TraceRecurringWait struct {
	Waker     RuntimeWakeupThread `json:"waker"`
	Phase     string              `json:"phase,omitempty"`
	Count     int                 `json:"count"`
	WaitMs    float64             `json:"wait_ms"`
	FirstLine int                 `json:"first_wakeup_line"`
}

type TraceBlockingWait struct {
	Waiter        RuntimeWakeupThread  `json:"waiter"`
	Wait          ObservationSpan      `json:"wait"`
	State         string               `json:"state"`
	Caller        string               `json:"kernel_wait_site,omitempty"`
	WakeupLine    int                  `json:"wakeup_line,omitempty"`
	Waker         RuntimeWakeupThread  `json:"waker,omitzero"`
	Peer          *TraceBlockingPeer   `json:"peer,omitempty"`
	Binder        *TraceBlockingBinder `json:"binder,omitempty"`
	Lock          *TraceBlockingLock   `json:"lock,omitempty"`
	PrecedingLock *TraceBlockingLock   `json:"preceding_lock,omitempty"`
	Upstream      *TraceBlockingWait   `json:"upstream,omitempty"`
}

type TraceBlockingPeer struct {
	Thread             RuntimeWakeupThread      `json:"thread"`
	RunningMs          float64                  `json:"running_ms"`
	RunnableMs         float64                  `json:"runnable_ms"`
	SleepMs            float64                  `json:"sleep_ms"`
	DStateMs           float64                  `json:"d_state_ms"`
	IOWaitMs           float64                  `json:"io_wait_ms"`
	UncoveredMs        float64                  `json:"uncovered_ms"`
	CPUTime            []TraceBlockingCPU       `json:"cpu_time,omitempty"`
	Work               []TraceBlockingWork      `json:"observed_work,omitempty"`
	WorkGroups         []TraceBlockingWorkGroup `json:"work_groups,omitempty"`
	MarkedRunningMs    float64                  `json:"marked_running_ms,omitempty"`
	LongestRun         ObservationSpan          `json:"longest_run,omitzero"`
	LongestRunCPU      *int                     `json:"longest_run_cpu,omitempty"`
	WaitSites          []string                 `json:"peer_wait_sites,omitempty"`
	PlacementModelMs   *float64                 `json:"placement_model_ms,omitempty"`
	SupplyModelMs      *float64                 `json:"supply_model_ms,omitempty"`
	SupplyReferenceKHz int64                    `json:"supply_reference_khz,omitempty"`
}

type TraceBlockingCPU struct {
	Class     string  `json:"class"`
	RunningMs float64 `json:"running_ms"`
}

type TraceBlockingWork struct {
	Name      string          `json:"name"`
	Span      ObservationSpan `json:"span"`
	RunningMs float64         `json:"running_ms"`
}

type TraceBlockingWorkGroup struct {
	Kind       string             `json:"kind"`
	Count      int                `json:"count"`
	RunningMs  float64            `json:"running_ms"`
	Example    TraceBlockingWork  `json:"example"`
	FirstNamed *TraceBlockingWork `json:"first_named,omitempty"`
	LastNamed  *TraceBlockingWork `json:"last_named,omitempty"`
}

type TraceBlockingBinder struct {
	Receiver    RuntimeWakeupThread `json:"receiver"`
	Transaction int                 `json:"transaction"`
	Service     ObservationSpan     `json:"service"`
}

type TraceBlockingLock struct {
	Object     string              `json:"object"`
	OwnerID    int                 `json:"owner_id,omitempty"`
	OwnerName  string              `json:"owner_name,omitempty"`
	Holder     RuntimeWakeupThread `json:"holder,omitempty"`
	Source     string              `json:"holder_source,omitempty"`
	MarkerLine int                 `json:"marker_line"`
	Marker     ObservationSpan     `json:"marker,omitzero"`
}
