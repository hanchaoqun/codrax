package types

type WorkbenchFramePrioritySide struct {
	Semantics        string              `json:"semantics"`
	SelectedPriority int                 `json:"selected_priority"`
	SelectedNS       int64               `json:"selected_priority_runnable_ns"`
	RunnableNS       int64               `json:"runnable_ns"`
	TID              int                 `json:"tid"`
	Window           WorkbenchFrameRange `json:"window"`
	SourcePath       string              `json:"source_path"`
	Lines            []int               `json:"evidence_lines"`
}

type WorkbenchFramePriorityDifference struct {
	Mechanism string                     `json:"mechanism"`
	Target    WorkbenchFramePrioritySide `json:"target"`
	Baseline  WorkbenchFramePrioritySide `json:"baseline"`
	ImpactNS  int64                      `json:"impact_duration_ns"`
}

func (side *WorkbenchFrameSide) SetMeasuredPairedPriority(priority *WorkbenchFramePrioritySide) {
	side.pairedPriority = priority
}

func (side *WorkbenchFrameSide) MeasuredPairedPriority() *WorkbenchFramePrioritySide {
	if side.pairedPriority != nil && side.Window != nil && side.pairedPriority.Window == side.Window.WorkbenchFrameRange {
		return side.pairedPriority
	}
	return nil
}
