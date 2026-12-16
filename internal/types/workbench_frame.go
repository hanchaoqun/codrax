package types

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
)

const WorkbenchFrameSchema = "workbench-frame/1"
const WorkbenchJankMarkerWindowRule = "jank_marker_lookback_to_render_end"

type WorkbenchFrameRange struct {
	StartNS int64 `json:"start_ns"`
	EndNS   int64 `json:"end_ns"`
}

func (r WorkbenchFrameRange) Valid() bool { return r.StartNS >= 0 && r.EndNS > r.StartNS }
func (r WorkbenchFrameRange) Contains(start, end int64) bool {
	return end > start && start >= r.StartNS && end <= r.EndNS
}

type WorkbenchFrameWindow struct {
	WorkbenchFrameRange
	Rule     string `json:"rule"`
	Coverage string `json:"coverage"`
}

type WorkbenchFrameStep struct {
	Key         string `json:"key"`
	Matches     int    `json:"matches"`
	EvidenceRef string `json:"evidence_ref"`
}

type WorkbenchFrameSide struct {
	SourceID           string                          `json:"source_id"`
	SourceVersion      string                          `json:"source_version"`
	Path               string                          `json:"path"`
	Platform           string                          `json:"platform"`
	Search             WorkbenchFrameRange             `json:"search"`
	Coverage           WorkbenchFrameRange             `json:"coverage"`
	Frame              *TraceFrameAnchor               `json:"frame,omitempty"`
	Window             *WorkbenchFrameWindow           `json:"window,omitempty"`
	WindowMissing      string                          `json:"window_missing,omitempty"`
	Step               *WorkbenchFrameStep             `json:"business_step,omitempty"`
	Metrics            map[string]WorkbenchFrameMetric `json:"metrics,omitempty"`
	UnacceptedMetrics  map[string]WorkbenchFrameMetric `json:"unaccepted_metrics,omitempty"`
	Facts              map[string]json.RawMessage      `json:"facts,omitempty"`
	Candidates         []WorkbenchFrameCandidate       `json:"candidates,omitempty"`
	JankEvent          *WorkbenchFrameJankEvent        `json:"observed_jank_event,omitempty"`
	ClosedRunningNS    *int64                          `json:"closed_frame_running_ns,omitempty"`
	ClosedPhaseWallNS  map[string]int64                `json:"closed_phase_wall_ns,omitempty"`
	ClosedPhaseWindows map[string]WorkbenchFrameRange  `json:"closed_phase_windows,omitempty"`
	OriginalJankWindow *WorkbenchOriginalJankWindow    `json:"original_jank_window,omitempty"`
	ioWaitBreakdown    *WorkbenchIOWaitBreakdown
	pairedPriority     *WorkbenchFramePrioritySide
	// Populated only by the current native marker and scheduler pass. A
	// submitted metric or saved function breakdown cannot supply rank seats.
	MeasuredFrameWork []TraceCausalProjectionNode `json:"-"`
}

// The baseline's own marker window remains independently measured when a
// different comparison window supplies the paired deltas.
type WorkbenchOriginalJankWindow struct {
	Window        WorkbenchFrameWindow `json:"window"`
	MainRunningNS *int64               `json:"main_running_ns,omitempty"`
}

type WorkbenchFrameJankEvent struct {
	StartNS, EndNS  int64
	Frames          int64
	Line            int
	MarkerNS        int64 `json:",omitempty"`
	RenderTID       int   `json:",omitempty"`
	RenderStartNS   int64 `json:",omitempty"`
	RenderEndNS     int64 `json:",omitempty"`
	RenderStartLine int   `json:",omitempty"`
	RenderEndLine   int   `json:",omitempty"`
}

type WorkbenchFrameMetric struct {
	Producer    string `json:"producer,omitempty"`
	ValueNS     *int64 `json:"value_ns,omitempty"`
	Caliber     string `json:"caliber"`
	Coverage    string `json:"coverage,omitempty"`
	Reason      string `json:"reason,omitempty"`
	EvidenceRef string `json:"evidence_ref,omitempty"`
}

type WorkbenchFrameCandidate struct {
	Mechanism        string                `json:"mechanism"`
	ContributionID   string                `json:"contribution_id,omitempty"`
	ImpactNS         int64                 `json:"impact_ns"`
	ImpactKind       string                `json:"impact_kind"`
	EvidenceLevel    string                `json:"evidence_level,omitempty"`
	EvidenceRef      string                `json:"evidence_ref"`
	MechanismProven  bool                  `json:"mechanism_proven"`
	CriticalPath     bool                  `json:"critical_path,omitempty"`
	ResourceID       string                `json:"resource_id,omitempty"`
	StartEvidenceRef string                `json:"start_evidence_ref,omitempty"`
	EndEvidenceRef   string                `json:"end_evidence_ref,omitempty"`
	ProducerWait     []WorkbenchFrameRange `json:"producer_wait_ranges,omitempty"`
	Admission        string                `json:"admission,omitempty"`
}

type WorkbenchFrameRequest struct {
	ReplayRule           *WorkbenchReplayRule `json:"replay_rule,omitempty"`
	JankFramePeriodMS    float64              `json:"jank_frame_period_ms,omitempty"`
	Schema               string               `json:"schema"`
	InvestigationID      string               `json:"investigation_id"`
	Request              string               `json:"request,omitempty"`
	Target               WorkbenchFrameSide   `json:"target"`
	PairedTarget         *WorkbenchFrameSide  `json:"paired_target,omitempty"`
	Baseline             *WorkbenchFrameSide  `json:"baseline,omitempty"`
	RequiredMetrics      []string             `json:"required_metrics,omitempty"`
	BaselineAlternatives []WorkbenchFrameSide `json:"baseline_alternatives,omitempty"`
}

const FrameThreadRunnableAtLeast = "frame_thread_runnable_at_least"

// The first registered issue counts callbacks with at least 4 ms of measured
// Runnable delay. Explicit Workbench requests may supply their own threshold.
const DefaultFrameThreadRunnableThresholdNS int64 = 4_000_000

type WorkbenchReplayRule struct {
	Kind        string `json:"kind"`
	ThresholdNS int64  `json:"threshold_ns"`
}

type WorkbenchReplaySeed struct {
	SourceID      string `json:"source_id"`
	SourceVersion string `json:"source_version"`
	Platform      string `json:"platform"`
	FrameID       uint64 `json:"frame_id"`
	ThreadID      int    `json:"thread_id"`
	WorkbenchFrameRange
}

// WorkbenchFrameReplay measures the callback itself on the seed capture.
// A wider attribution window and the ranked root cause have separate semantics.
type WorkbenchFrameReplay struct {
	Schema string `json:"schema"`
	WorkbenchReplayRule
	Seed        WorkbenchReplaySeed `json:"seed"`
	Status      string              `json:"status"`
	MeasuredNS  *int64              `json:"measured_ns,omitempty"`
	EvidenceRef string              `json:"evidence_ref,omitempty"`
	Reason      string              `json:"reason,omitempty"`
}

type WorkbenchFrameIdentity struct {
	SourceID      string              `json:"source_id"`
	SourceVersion string              `json:"source_version"`
	Search        WorkbenchFrameRange `json:"search"`
	Frame         *TraceFrameAnchor   `json:"frame,omitempty"`
	Verified      bool                `json:"verified"`
}

type WorkbenchFrameReceipt struct {
	Schema          string                  `json:"schema"`
	InvestigationID string                  `json:"investigation_id"`
	ReceiptID       string                  `json:"receipt_id"`
	Target          WorkbenchFrameIdentity  `json:"target"`
	Baseline        *WorkbenchFrameIdentity `json:"baseline,omitempty"`
	BaselineClue    *TraceFrameAnchor       `json:"baseline_clue,omitempty"`
	Grade           string                  `json:"selection_grade"`
	Reason          string                  `json:"reason"`
	Evidence        map[string]float64      `json:"selection_evidence,omitempty"`
	StepEvidence    []string                `json:"business_step_evidence,omitempty"`
	Needed          map[string][]string     `json:"needed,omitempty"`
}

type WorkbenchFrameDelta struct {
	TargetNS       int64  `json:"target_ns"`
	BaselineNS     int64  `json:"baseline_ns"`
	DeltaNS        int64  `json:"delta_ns"`
	BaselineStatus string `json:"baseline_status"`
	BaselineReason string `json:"baseline_reason,omitempty"`
	Caliber        string `json:"caliber"`
}

type WorkbenchFrameResult struct {
	Replay            *WorkbenchFrameReplay             `json:"replay,omitempty"`
	Selection         WorkbenchFrameReceipt             `json:"selection"`
	Target            WorkbenchFrameSide                `json:"target"`
	PairedTarget      *WorkbenchFrameSide               `json:"paired_target,omitempty"`
	Baseline          *WorkbenchFrameSide               `json:"baseline,omitempty"`
	Comparison        string                            `json:"comparison_status"`
	Reason            string                            `json:"comparison_reason,omitempty"`
	ThresholdNS       int64                             `json:"impact_threshold_ns,omitempty"`
	Deltas            map[string]WorkbenchFrameDelta    `json:"deltas,omitempty"`
	PairedPriority    *WorkbenchFramePriorityDifference `json:"paired_priority,omitempty"`
	PairedDifferences []WorkbenchFrameDifference        `json:"paired_differences,omitempty"`
	Missing           map[string]string                 `json:"missing,omitempty"`
	Candidates        []WorkbenchFrameCandidate         `json:"candidates,omitempty"`
	Primary           *WorkbenchFrameCandidate          `json:"primary,omitempty"`
}

// HasVerifiedWorkbenchFrame reports a native selection made against the target capture.
func (s *NativeFrameSelection) HasVerifiedWorkbenchFrame() bool {
	return s != nil && s.Workbench != nil && s.Workbench.Selection.Target.Verified
}

func (r WorkbenchFrameResult) Observations() []ObservationRecord {
	var records []ObservationRecord
	for _, item := range []struct {
		role     string
		side     *WorkbenchFrameSide
		verified bool
	}{
		{"target", &r.Target, r.Selection.Target.Verified},
		{"paired_target", r.PairedTarget, r.Selection.Target.Verified},
		{"baseline", r.Baseline, r.Selection.Baseline != nil && r.Selection.Baseline.Verified},
	} {
		side := item.side
		if !item.verified || side == nil || side.Window == nil || side.Window.Coverage != "complete" {
			continue
		}
		for name, metric := range side.Metrics {
			if metric.ValueNS == nil || metric.Coverage != "complete" {
				continue
			}
			producer := metric.Producer
			if producer == "" {
				producer = "workbench_frame"
			}
			records = append(records, ObservationRecord{
				ID:     producer + ":" + r.Selection.ReceiptID + "#" + item.role + "/" + name,
				Origin: AnswerEvidenceOriginRuntimeArtifact, Producer: producer,
				Role: AnswerAggregateRoleSupportingCoverage, GroundingPolicy: ClaimGroundingHard,
				SourceRef: ObservationSourceRef{Kind: ObservationSourceRuntimeArtifact, Path: side.Path, RawRef: metric.EvidenceRef,
					ArtifactID: side.SourceID, ArtifactKind: "trace"},
				Span:    ObservationSpan{StartTs: float64(side.Window.StartNS) / 1e9, EndTs: float64(side.Window.EndNS) / 1e9},
				Subject: fmt.Sprintf("%s frame %d", item.role, side.Frame.ID), Predicate: name, Object: metric.Caliber,
				Value: strconv.FormatInt(*metric.ValueNS, 10), Unit: "ns", SupportRefs: []string{metric.EvidenceRef},
			})
		}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return records
}
