package types

// Only selected-frame measurements needed for display cross into the render
// snapshot. The original receipt retains the individual calls and intervals.
type AnswerFrameMeasurements struct {
	Scopes            []AnswerFrameMeasurementScope
	Rows              []AnswerFrameMeasurementRow
	Difference        bool
	ReferenceOnly     bool
	PairedPriority    *WorkbenchFramePriorityDifference
	PairedDifferences []WorkbenchFrameDifference
}

type AnswerFrameMeasurementScope struct {
	Role               string
	Frame              TraceFrameAnchor
	Window             WorkbenchFrameRange
	WindowRule         string
	OriginalJankWindow *WorkbenchOriginalJankWindow
	MainRunningNS      *int64
	JankEvent          *WorkbenchFrameJankEvent
	ClosedRunningNS    *int64
}

type AnswerFrameMeasurementKey struct {
	Kind, Group, Symbol string
}

type AnswerFrameMeasurementRow struct {
	AnswerFrameMeasurementKey
	Cells []*AnswerFrameMeasurementCell
	Delta *AnswerFrameMeasurementCell
}

type AnswerFrameMeasurementCell struct {
	TotalNS, OverlapNS int64
	Count              int
	Sources            []WorkbenchIOSourceSummary
	BusinessCalls      *AnswerFrameBusinessCalls
}

type AnswerFrameBusinessCalls struct {
	Total, Before, Overlapping, After int
}
