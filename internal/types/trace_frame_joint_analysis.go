package types

// TraceFrameJointAnalysis measures participating threads on the same physical
// capture clock. Effective work can exceed elapsed frame time.
type TraceFrameJointAnalysis struct {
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
