package types

import (
	"encoding/json"
	"slices"
	"strconv"
)

const (
	RuntimeIssueCount           = "issue_count"
	RuntimeAcceptedPairCount    = "accepted_pair_count"
	RuntimePairedStartsInWindow = "paired_starts_in_window"
	RuntimeGroupMetricPath      = runtimeDimensionPath + "runtime_group_metric"
	RuntimeGroupMetricPlacement = RuntimeGroupMetricPath + " belongs on a required role=count row; roster_index references the index of the required role=member_set row with runtime_roster query_groups/io_inflight_groups. Give each row a unique positive index"
	RuntimeGroupMetricTeaching  = RuntimeGroupMetricPlacement + ". Count per IO group, one explicit window: {\"roster_index\":1,\"metric\":\"" + RuntimeIssueCount + "\"} for all starts inside; " + RuntimePairedStartsInWindow + " for the matched subset; " + RuntimeAcceptedPairCount + " for intersecting pairs including earlier starts. Omit for totals, concurrency, completions or unknown scope."
)

func RuntimeGroupMetricValues() []string {
	return []string{RuntimeIssueCount, RuntimeAcceptedPairCount, RuntimePairedStartsInWindow}
}

type RuntimeGroupMetricRequest struct {
	RosterIndex int    `json:"roster_index"`
	Metric      string `json:"metric"`
}

func (m RuntimeGroupMetricRequest) identity() string {
	return strconv.Itoa(m.RosterIndex) + ":" + m.Metric
}

// HasValidGroupMetric checks the two actual dimensions, not a count label or
// another roster that happens to have the same number of rows.
func (d RequestedAnswerDimension) HasValidGroupMetric(dims []RequestedAnswerDimension) bool {
	m := d.RuntimeGroupMetric
	if m == nil || !slices.Contains(RuntimeGroupMetricValues(), m.Metric) ||
		d.Role != RequestedAnswerDimensionCount || !d.Required || d.Index <= 0 || m.RosterIndex <= 0 || d.Index == m.RosterIndex {
		return false
	}
	var count, roster bool
	for _, other := range dims {
		switch other.Index {
		case d.Index:
			if count || !other.Required || other.Role != d.Role || other.RuntimeGroupMetric == nil || *other.RuntimeGroupMetric != *m {
				return false
			}
			count = true
		case m.RosterIndex:
			r := other.RuntimeRoster
			if roster || !other.Required || other.Role != RequestedAnswerDimensionMemberSet || !r.Valid() ||
				r.Level != "query_groups" || r.PopulationID != RuntimeIOInFlightGroupsPredicate {
				return false
			}
			roster = true
		}
	}
	return count && roster
}

// The producer owns these zero-based column addresses. The immutable private
// witness survives the normal clock/source finalizer, never wire replay.
type groupCountColumns struct {
	Issues, Pairs int
	PairedStarts  *int `json:",omitempty"` // absent on older witnesses; zero is a column address
}

func PublishIOGroupCountColumns(r ObservationRecord, issues, pairs int, pairedStarts ...int) ObservationRecord {
	if r.Predicate != RuntimeIOInFlightGroupsPredicate || r.Role != AnswerAggregateRoleSupportingCoverage {
		return r
	}
	p, ok := DecodeRuntimeMeasurementPublication(r)
	if !ok || p.Tables[0].View != RuntimeMeasurementMembers || issues < 0 || pairs < 0 || issues == pairs ||
		issues >= len(p.Tables[0].Columns) || pairs >= len(p.Tables[0].Columns) {
		return r
	}
	columns := groupCountColumns{Issues: issues, Pairs: pairs}
	if len(pairedStarts) == 1 {
		col := pairedStarts[0]
		if col >= 0 && col < len(p.Tables[0].Columns) && col != issues && col != pairs {
			columns.PairedStarts = &col
		}
	}
	data, _ := json.Marshal(columns)
	r.runtimeMeasurementFactIdentity = &runtimeMeasurementFactWitness{native: string(data), projection: runtimeRawProjectionDigest(r, p), record: runtimeSamplingDigest(r)}
	return r
}

func (c *RuntimeMeasurementContract) qualifyGroupColumns(p RuntimeMeasurementPublication, r ObservationRecord) {
	w := r.runtimeMeasurementFactIdentity
	if c == nil || r.Predicate != RuntimeIOInFlightGroupsPredicate || !p.nativeFixedDisplay || w == nil ||
		w.record != runtimeSamplingDigest(r) || w.projection != runtimeRawProjectionDigest(r, p) {
		return
	}
	var columns groupCountColumns
	if json.Unmarshal([]byte(w.native), &columns) != nil {
		return
	}
	if c.groupColumns == nil {
		c.groupColumns = make(map[string]groupCountColumns)
	}
	c.groupColumns[p.answerDisplayIdentity] = columns
}

// GroupCountColumn returns only display coverage for the current selected
// parent, not another membership index, a total or investigation completion.
func (c *RuntimeMeasurementContract) GroupCountColumn(rm *RequestModel, d RequestedAnswerDimension, block AnswerBlock) (int, bool) {
	if c == nil || rm == nil || block.SystemGeneratedKind != AnswerSystemGeneratedBlockUnknown ||
		!rm.RequestedAnswerDimensions.Active() || !d.HasValidGroupMetric(rm.RequestedAnswerDimensions.Dimensions) ||
		len(rm.RuntimeArtifactScopeProfile.ExplicitTimeWindows()) != 1 || rm.RuntimeArtifactScopeProfile.Comparison != nil {
		return 0, false
	}
	for _, hint := range rm.AnalyzerHints.RequiredFileHints {
		if CanonicalRequestedDimensionSource(hint.Path) != "" && slices.Contains(hint.RequestedDimensionIndices, d.Index) {
			return 0, false
		}
	}
	indices, valid := BoundNativeDisplayDimensions(block, c)
	if !valid || !slices.Contains(indices, d.RuntimeGroupMetric.RosterIndex) || !block.RuntimeMeasurement.IsBound() {
		return 0, false
	}
	bound := *block.RuntimeMeasurement
	table := bound.BoundTable
	if !BindRuntimeMeasurementReceipt(&bound, c) || !table.HasNativeMeasurementFacts() ||
		table.nativeSourcePresentation == nil || bound.BoundTable.nativeSourcePresentation == nil ||
		table.nativeSourcePresentation.generation != bound.BoundTable.nativeSourcePresentation.generation ||
		table.nativeMeasurementFactsDigest != bound.BoundTable.nativeMeasurementFactsDigest ||
		!bound.BoundTable.coversMemberSetData(rm) || !bound.BoundTable.matchesRoster(&RuntimeRosterRequest{Level: "query_groups", PopulationID: RuntimeIOInFlightGroupsPredicate}) {
		return 0, false
	}
	columns, ok := c.groupColumns[c.answerDisplayIdentities[bound.ObservationID]]
	switch d.RuntimeGroupMetric.Metric {
	case RuntimeIssueCount:
		return columns.Issues, ok
	case RuntimeAcceptedPairCount:
		return columns.Pairs, ok
	case RuntimePairedStartsInWindow:
		if ok && columns.PairedStarts != nil {
			return *columns.PairedStarts, true
		}
	}
	return 0, false
}
