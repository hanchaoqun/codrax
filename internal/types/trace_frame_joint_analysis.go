package types

// TraceFrameJointAnalysis measures participating threads on the same physical
// capture clock. Effective work can exceed elapsed frame time.
type TraceFrameJointAnalysis struct {
	PhaseWaits        []TracePhaseWait           `json:"phase_waits,omitempty"`
	MainWork          []TraceFrameOperation      `json:"main_work,omitempty"`
	RenderWork        []TraceFrameOperation      `json:"render_work,omitempty"`
	Frame             TraceFrameAnchor           `json:"frame"`
	AnalysisWindow    ObservationSpan            `json:"analysis_window"`
	RenderTask        ObservationSpan            `json:"render_task"`
	RenderTID         int                        `json:"render_tid"`
	Handoffs          []TraceFrameWaitHandoff    `json:"handoffs,omitempty"`
	DelegatedSleep    []ObservationSpan          `json:"delegated_sleep,omitempty"`
	DelegatedSleepNS  int64                      `json:"delegated_sleep_ns"`
	MainStatesNS      map[string]int64           `json:"main_states_ns"`
	RenderStatesNS    map[string]int64           `json:"render_states_ns"`
	RenderRunning     *TraceFrameRunningAccount  `json:"render_exclusive_running,omitempty"`
	EffectiveStatesNS map[string]int64           `json:"effective_states_ns"`
	ImpactThresholdNS int64                      `json:"impact_threshold_ns"`
	Assessment        string                     `json:"assessment"`
	Candidates        []TraceFrameJointCandidate `json:"candidates,omitempty"`
	Mechanisms        []TraceFrameJointMechanism `json:"mechanisms,omitempty"`
}

// Each operation is a union on one thread. Different operations can nest.
type TraceFrameOperation struct {
	SleepMs       float64         `json:"sleep_ms,omitempty"`
	BlockedMs     float64         `json:"blocked_ms,omitempty"`
	Kind          string          `json:"kind"`
	Within        string          `json:"within,omitempty"`
	Count         int             `json:"count"`
	WallMs        float64         `json:"wall_ms"`
	RunningMs     float64         `json:"running_ms"`
	SelfRunningMs float64         `json:"self_running_ms"`
	Largest       string          `json:"largest"`
	Example       ObservationSpan `json:"example"`
}

type TraceFrameWaitHandoff struct {
	Wait    ObservationSpan `json:"wait"`
	Overlap ObservationSpan `json:"overlap"`
}

type TraceFrameJointCandidate struct {
	Participant  string          `json:"participant"`
	TID          int             `json:"tid"`
	Mechanism    string          `json:"mechanism"`
	Label        string          `json:"label,omitempty"`
	ImpactNS     int64           `json:"impact_ns"`
	Evidence     ObservationSpan `json:"evidence"`
	Causality    string          `json:"causality,omitempty"`
	WaitRelation string          `json:"wait_relation"`
	Admission    string          `json:"admission"`
}

type TraceFrameJointMechanism struct {
	Kind     string          `json:"kind"`
	Scope    string          `json:"scope"`
	TID      int             `json:"tid"`
	Marker   string          `json:"marker"`
	Evidence ObservationSpan `json:"evidence"`
	InWindow ObservationSpan `json:"in_window"`
}

// A scheduler interval belongs to its innermost named dependency.
// A wake edge alone does not identify a lock holder or a Binder receiver.
type TracePhaseWait struct {
	Phase      string              `json:"phase"`
	Kind       string              `json:"kind"`
	Object     string              `json:"object"`
	State      string              `json:"state"`
	Wait       ObservationSpan     `json:"wait"`
	MarkerLine int                 `json:"marker_line,omitempty"`
	Waker      RuntimeWakeupThread `json:"waker"`
	WakerLocks []TraceWakerLock    `json:"waker_locks,omitempty"`
}
type TraceWakerLock struct {
	Span  ObservationSpan `json:"span"`
	Owner string          `json:"owner"`
	Site  string          `json:"site"`
}
