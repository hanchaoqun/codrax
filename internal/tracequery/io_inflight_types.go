package tracequery

const (
	IOInFlightPopulationCompletePairs = "accepted_complete_pairs"
	IOInFlightIssuerScopeAll          = "all_issuers"
	IOInFlightCoverageAvailable       = "available"
	IOInFlightCoveragePartial         = "partial"
	IOInFlightCoverageUnavailable     = "unavailable"
)

// IOInFlightStats measures only requests admitted by the existing physical
// endpoint pairing contracts. It does not establish capture completeness,
// device queue occupancy, target-thread blocking, or causal eligibility.
type IOInFlightStats struct {
	Window                  *IOInFlightWindow `json:"window,omitempty"`
	WindowUnavailableReason string            `json:"window_unavailable_reason,omitempty"`
	Population              string            `json:"population"`
	IssuerScope             string            `json:"issuer_scope"`
	// QueryPID records the query target, not a filter on this all-issuer face.
	QueryPID      int                         `json:"query_pid,omitempty"`
	LineStart     int                         `json:"line_start,omitempty"`
	LineEnd       int                         `json:"line_end,omitempty"`
	GroupCount    int                         `json:"group_count"`
	Groups        []IOInFlightGroup           `json:"groups,omitempty"`
	OmittedGroups int                         `json:"omitted_groups"`
	Coverage      []IOInFlightPairingCoverage `json:"coverage"`
	// OperationRollups are separately bounded same-domain measurements, not
	// additional operation groups or rows to include in a grand total.
	OperationRollups        []IOInFlightOperationRollup `json:"operation_rollups,omitempty"`
	OmittedOperationRollups int                         `json:"omitted_operation_rollups,omitempty"`
}

// Bounds on the trace's seconds axis. IOInFlightStats.Window requires a
// determined, finite, positive-width selection. A member's contribution can
// instead be a measured zero-width intersection. Real zero remains explicit.
type IOInFlightWindow struct {
	StartTs float64 `json:"start_ts"`
	EndTs   float64 `json:"end_ts"`
}

type IOInFlightGroup struct {
	SourcePath        string `json:"source_path"`
	Layer             string `json:"layer"`
	EndpointFamily    string `json:"endpoint_family"`
	Dev               string `json:"dev,omitempty"`
	Operation         string `json:"operation,omitempty"`
	AcceptedPairCount int    `json:"accepted_pair_count"`
	// PairedStartsInWindow is the intersection of the accepted-pair and
	// arrival populations, not the size of either. Only a finite pure time
	// query has this half-open-window statistic. Old publications omit it.
	PairedStartsInWindow  *int                             `json:"paired_starts_in_window,omitempty"`
	EndpointWindowCounts  *IOInFlightEndpointWindowCounts  `json:"endpoint_window_counts,omitempty"`
	SimultaneousEndpoints *IOInFlightSimultaneousEndpoints `json:"simultaneous_endpoints,omitempty"`
	FullResidenceMs       *IOInFlightResidenceRange        `json:"full_residence_ms,omitempty"`
	// IssueCount counts admitted start endpoints inside the selected query,
	// independently of whether they later formed an unambiguous complete pair.
	IssueCount              int                    `json:"issue_count"`
	Values                  *IOInFlightValues      `json:"values,omitempty"`
	DepthDuration           *IntervalDepthDuration `json:"depth_duration,omitempty"`
	ValuesUnavailableReason string                 `json:"values_unavailable_reason,omitempty"`
	Segments                []IOInFlightSegment    `json:"segments,omitempty"`
	OmittedSegments         int                    `json:"omitted_segments"`
	// Members are bounded witnesses of accepted pairs, not the population
	// used to recompute Values or a roster for each merged depth segment.
	// These three disjoint sets exactly partition AcceptedPairCount:
	// len(Members) + OmittedMembers + MemberWitnessUnavailableCount.
	Members                       []IOInFlightMember `json:"members,omitempty"`
	OmittedMembers                int                `json:"omitted_members"`
	MemberWitnessUnavailableCount int                `json:"member_witness_unavailable_count"`
}

// IOInFlightEndpointWindowCounts partitions the entire accepted pair
// population by membership of the actual issue and completion instants in
// [start,end). A completion at end is outside even if the request interval
// fits exactly. NeitherInside does not imply positive residence: preserve
// the existing matcher's boundary-touching and zero-duration admissions.
// This is not a count of all observed (potentially unpaired) events.
type IOInFlightEndpointWindowCounts struct {
	BothInside    int `json:"both_inside"`
	IssueOnly     int `json:"issue_only"`
	CompleteOnly  int `json:"complete_only"`
	NeitherInside int `json:"neither_inside"`
}

// IOInFlightSimultaneousEndpoints counts distinct in-window instants with
// both actual issues and completions of positive-duration accepted pairs.
// A measured zero has no First; a missing account is not a measured zero.
type IOInFlightSimultaneousEndpoints struct {
	Count int                          `json:"count"`
	First *IOInFlightSimultaneousPoint `json:"first,omitempty"`
}

// Counts at one trace timestamp in seconds, not a pairing or ordering
// between the completing and newly issued requests.
type IOInFlightSimultaneousPoint struct {
	Ts          float64 `json:"ts"`
	Issues      int     `json:"issues"`
	Completions int     `json:"completions"`
}

// IOInFlightResidenceRange measures actual issue-to-completion times of
// every admitted pair, not their window intersections or retained witnesses.
// Nil means empty, unmeasurable or unpublished; a zero-width range is real.
type IOInFlightResidenceRange struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// IOInFlightOperationRollup combines distinct native operation partitions
// of one source, layer, endpoint family and known device. Pair and arrival
// counts add; simultaneous instants and depth use the merged timeline.
// No detail roster is implied.
type IOInFlightOperationRollup struct {
	SourcePath            string                           `json:"source_path"`
	Layer                 string                           `json:"layer"`
	EndpointFamily        string                           `json:"endpoint_family"`
	Dev                   string                           `json:"dev"`
	OperationCount        int                              `json:"operation_count"`
	AcceptedPairCount     int                              `json:"accepted_pair_count"`
	IssueCount            int                              `json:"issue_count"`
	EndpointWindowCounts  *IOInFlightEndpointWindowCounts  `json:"endpoint_window_counts,omitempty"`
	SimultaneousEndpoints *IOInFlightSimultaneousEndpoints `json:"simultaneous_endpoints,omitempty"`
	FullResidenceMs       *IOInFlightResidenceRange        `json:"full_residence_ms,omitempty"`
	Values                *IOInFlightValues                `json:"values,omitempty"`
	DepthDuration         *IntervalDepthDuration           `json:"depth_duration,omitempty"`
	PeakComposition       *IOInFlightPeakComposition       `json:"peak_composition,omitempty"`
	BoundaryOperations    []IOInFlightBoundaryOperation    `json:"boundary_operations,omitempty"`
}

// IOInFlightBoundaryOperation attributes the three cells with at least one
// endpoint outside the half-open window to the rollup's native operations.
// A present list is complete, even when detail groups have been omitted.
// An absent list grants no ownership; counts remain on EndpointWindowCounts.
type IOInFlightBoundaryOperation struct {
	Operation     string `json:"operation"`
	IssueOnly     int    `json:"issue_only,omitempty"`
	CompleteOnly  int    `json:"complete_only,omitempty"`
	NeitherInside int    `json:"neither_inside,omitempty"`
}

// Only time at the merged peak (depth >= 2), not all time with overlap.
// At each instant either one or several native operations are represented.
// Zero is measured. A missing partition cannot be inferred from group peaks.
type IOInFlightPeakComposition struct {
	SingleOperationMs    float64 `json:"single_operation_ms"`
	MultipleOperationsMs float64 `json:"multiple_operations_ms"`
}

// IOInFlightMember preserves endpoints from the existing successful matcher.
// It conveys request residence, not issuer blocking or causal eligibility.
// Members sort by physical issue/completion line, independently of latency
// Top-N. Identity binds source, layer/family and actual endpoint instances;
// reused device/sector/name values cannot merge independent requests.
type IOInFlightMember struct {
	ID                string    `json:"id"`
	SourcePath        string    `json:"source_path"`
	IssueThread       ThreadRef `json:"issue_thread"`
	CompleteThread    ThreadRef `json:"complete_thread"`
	IssueLine         int       `json:"issue_line"`          // index-global virtual line
	CompleteLine      int       `json:"complete_line"`       // index-global virtual line
	IssueLocalLine    int       `json:"issue_local_line"`    // physical source-local line
	CompleteLocalLine int       `json:"complete_local_line"` // physical source-local line
	ActualStartTs     float64   `json:"actual_start_ts"`
	ActualEndTs       float64   `json:"actual_end_ts"`
	// Only minted from the original accepted pair, independently of any
	// selected window. An absent measurement is not a measured zero.
	FullResidenceMs *float64 `json:"full_residence_ms,omitempty"`
	// Nil contribution_ms means the selected continuous time window is not
	// established (e.g. line-selected query), never a measured zero. A known
	// zero has a non-nil value; its interval is nil only for disjoint bounds.
	WindowContribution   *IOInFlightWindow `json:"window_contribution,omitempty"`
	WindowContributionMs *float64          `json:"window_contribution_ms,omitempty"`
}

// Values are exact for the admitted-pair population, never an estimate of
// withheld/incomplete requests. Nil is unavailable; measured zero is explicit.
type IOInFlightValues struct {
	PeakRequests int     `json:"peak_requests"`
	MeanRequests float64 `json:"mean_requests"`
	BusyMs       float64 `json:"busy_ms"`
	RequestMs    float64 `json:"request_ms"`
}

// Constant depth on [StartTs, EndTs), including retained idle segments.
type IOInFlightSegment struct {
	StartTs  float64 `json:"start_ts"`
	EndTs    float64 `json:"end_ts"`
	Requests int     `json:"requests"`
}

// IOInFlightWindowStarts counts endpoint events, not distinct physical IOs.
// PairedStartsInWindow is the intersection, not all accepted pairs. A nil
// account means no comparable time/source scope, never a measured zero.
type IOInFlightWindowStarts struct {
	IssueCount           int `json:"issue_count"`
	PairedStartsInWindow int `json:"paired_starts_in_window"`
}

// Coverage belongs to the block or non-block pairing family, not an inferred
// device group. These typed counters describe the existing pairing query
// cohort; zero exclusions never prove that capture enabled every IO event.
type IOInFlightPairingCoverage struct {
	WindowStarts           *IOInFlightWindowStarts `json:"window_starts,omitempty"`
	Family                 string                  `json:"family"`
	Status                 string                  `json:"status"`
	TopologyComplete       bool                    `json:"topology_complete"`
	AcceptedPairCount      int                     `json:"accepted_pair_count"`
	UnpairedStartCount     int                     `json:"unpaired_start_count"`
	UnpairedDoneCount      int                     `json:"unpaired_done_count"`
	AmbiguousCohortCount   int                     `json:"ambiguous_cohort_count"`
	PairingSuppressedCount int                     `json:"pairing_suppressed_count"`
	RejectedEndpointRows   int                     `json:"rejected_endpoint_rows"`
	UnresolvedSources      int                     `json:"unresolved_sources"`
	Reasons                []string                `json:"reasons,omitempty"`
}
