package types

// WorkbenchFramePairedContribution is one measured operand on its own
// capture clock. A missing baseline witness leaves its line list empty.
type WorkbenchFramePairedContribution struct {
	Mechanism string              `json:"-"`
	Identity  string              `json:"identity"`
	TID       int                 `json:"tid"`
	AmountNS  int64               `json:"amount_ns"`
	Source    string              `json:"source"`
	Window    WorkbenchFrameRange `json:"window"`
	Lines     []int               `json:"lines,omitempty"`
}

type WorkbenchFramePairedEvidence struct {
	States        map[string]int64
	Contributions []WorkbenchFramePairedContribution
}

type WorkbenchFrameDifference struct {
	Mechanism      string                           `json:"mechanism"`
	State          string                           `json:"scheduler_state"`
	Target         WorkbenchFramePairedContribution `json:"target"`
	Baseline       WorkbenchFramePairedContribution `json:"baseline"`
	BaselineStatus string                           `json:"baseline_status"`
	StateDeltaNS   int64                            `json:"state_delta_ns"`
	ContributionNS int64                            `json:"contribution_delta_ns"`
	ImpactNS       int64                            `json:"impact_duration_ns"`
	ImpactKind     string                           `json:"impact_kind"`
}
