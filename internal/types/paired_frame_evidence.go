package types

import (
	"cmp"
	"slices"
	"strings"
)

// TracePhaseStateCaliber identifies a complete scheduler partition of one
// closed business span, separate from the enclosing frame partition.
const TracePhaseStateCaliber = "closed_sync_span_state_partition"

const traceFrameWindowReference = "frame_window_reference"

// TraceComparisonFindingBlockID identifies the authored qualitative finding
// that can accompany the renderer's verified frame delta.
const TraceComparisonFindingBlockID = "trace_comparison_finding"

type TraceComparisonRelation struct {
	Side         string          `json:"side"`
	Kind         string          `json:"kind"`
	Subject      string          `json:"subject"`
	Object       string          `json:"object"`
	Evidence     string          `json:"observation_id"`
	Source       string          `json:"source"`
	Span         ObservationSpan `json:"span"`
	CausalStatus string          `json:"causal_status"`
}

type traceComparisonRelationKey struct {
	Side, Source, Kind, Subject, Object string
	StartLine, EndLine                  int
}

func (c *RuntimeComparisonCatalog) addFrameRelation(role, source string, row ObservationRecord, start, end float64) {
	add := func(kind string, span ObservationSpan) {
		point := kind == "wakeup_event"
		if span.LineStart <= 0 || span.StartTs < start || span.EndTs < span.StartTs || span.EndTs > end || point && span.StartTs >= end {
			return
		}
		key := traceComparisonRelationKey{Side: role, Source: source, Kind: kind, StartLine: span.LineStart, EndLine: span.LineEnd}
		if !point {
			key.Subject, key.Object = row.Subject, row.Object
		}
		previous, found := c.frameRelations[key]
		if !found || strings.Contains(previous.Evidence, "#wakeup_edge_census:") && row.Predicate != "wakeup_edge_census" {
			c.frameRelations[key] = TraceComparisonRelation{Side: role, Kind: kind, Subject: row.Subject, Object: row.Object,
				Evidence: row.ID, Source: source, Span: span, CausalStatus: "unresolved"}
		}
	}
	switch row.Predicate {
	case "scheduler_wakeup_event", "wakeup_chain_edge":
		if event, ok := DecodeRuntimeWakeupEvent(row); ok {
			add("wakeup_event", ObservationSpan{LineStart: event.Line, LineEnd: event.Line, StartTs: event.Timestamp, EndTs: event.Timestamp})
		}
	case "wakeup_edge_census":
		// First and last are physical rows retained by the raw scheduler scan.
		// Aggregate counts do not stand in for individual event references.
		add("wakeup_event", ObservationSpan{LineStart: row.Span.LineStart, LineEnd: row.Span.LineStart, StartTs: row.Span.StartTs, EndTs: row.Span.StartTs})
		add("wakeup_event", ObservationSpan{LineStart: row.Span.LineEnd, LineEnd: row.Span.LineEnd, StartTs: row.Span.EndTs, EndTs: row.Span.EndTs})
	case "critical_blocking":
		add(row.Predicate, row.Span)
	}
}

type TraceComparisonPhase struct {
	Duration *TraceComparisonFact   `json:"duration"`
	ParentID string                 `json:"parent_comparison_id,omitempty"`
	States   []*TraceComparisonFact `json:"states"`
	Missing  []string               `json:"missing_states,omitempty"`
}

// TraceFrameComparisonEvidence is populated from current native observations
// at report time, independently of the comparison blocks selected by the model.
type TraceFrameComparisonEvidence struct {
	Pair              TraceFramePair                 `json:"frame_pair"`
	SelectionGrade    string                         `json:"selection_grade"`
	Window            *TraceComparisonFact           `json:"window_reference,omitempty"`
	States            []*TraceComparisonFact         `json:"thread_states"`
	Phases            []TraceComparisonPhase         `json:"internal_phases"`
	Relations         []TraceComparisonRelation      `json:"relations"`
	SpanDeltas        []TraceFrameSpanDelta          `json:"span_deltas,omitempty"`
	RunningDeltas     []TraceFrameSpanDelta          `json:"exclusive_running_deltas,omitempty"`
	BaselineRunning   *TraceFrameRunningAccount      `json:"baseline_running_account,omitempty"`
	CurrentRunning    *TraceFrameRunningAccount      `json:"current_running_account,omitempty"`
	LockWaits         []TraceFrameLockWaitComparison `json:"lock_waits,omitempty"`
	LockWork          []TraceLockWorkComparison      `json:"lock_holder_work,omitempty"`
	WaitEvidence      []TraceFrameWaitEvidenceSide   `json:"wait_evidence,omitempty"`
	CurrentFrameDelay []TraceFrameDelaySection       `json:"current_frame_delay_sections,omitempty"`
	BaselineJoint     *TraceFrameJointAnalysis       `json:"baseline_joint_analysis,omitempty"`
	CurrentJoint      *TraceFrameJointAnalysis       `json:"current_joint_analysis,omitempty"`
	CurrentWideJoint  *TraceFrameJointAnalysis       `json:"current_declared_window_joint_analysis,omitempty"`
	Missing           []string                       `json:"missing,omitempty"`
}

var comparisonStateMetrics = [...]string{
	"thread.running_wall_time", "thread.sleep_wall_time", "thread.runnable_wall_time",
	"thread.d_state_excluding_io_wall_time", "thread.scheduler_marked_io_wait_wall_time",
}

type phaseComparisonScope struct {
	Source, Generation          string
	Thread, FirstLine, LastLine int
	Start, End                  int64
}

func comparisonPhaseScope(m *TraceComparisonMeasurement) phaseComparisonScope {
	return phaseComparisonScope{m.Source, m.Generation, m.ThreadID, m.StartLine, m.EndLine, m.StartNS, m.EndNS}
}

func indexComparisonPhaseStates(side map[string]TraceComparisonMeasurement) map[phaseComparisonScope]map[string]TraceComparisonMeasurement {
	byScope := make(map[phaseComparisonScope]map[string]TraceComparisonMeasurement)
	for _, m := range side {
		if m.Caliber != TracePhaseStateCaliber || m.Coverage != "complete" || m.Value == nil {
			continue
		}
		key := comparisonPhaseScope(&m)
		states := byScope[key]
		if states == nil {
			states = make(map[string]TraceComparisonMeasurement)
			byScope[key] = states
		}
		if previous, exists := states[m.Metric]; exists && (previous.ID == "" || *previous.Value != *m.Value) {
			states[m.Metric] = TraceComparisonMeasurement{}
		} else if !exists || m.ID < previous.ID {
			states[m.Metric] = m
		}
	}
	return byScope
}

func (c *RuntimeComparisonCatalog) VerifiedFrameComparison() *TraceFrameComparisonEvidence {
	pair, unavailable, active := c.FramePairState()
	if !active || unavailable[0] || unavailable[1] || !pair.Baseline.HasWindow() || !pair.Current.HasWindow() {
		return nil
	}
	window, states, phases, missing := c.FrameComparisonEvidence()
	if window == nil {
		return nil
	}
	grade := pair.SelectionStatus
	if grade == "" {
		grade = "unverified"
	}
	e := &TraceFrameComparisonEvidence{Pair: pair, SelectionGrade: grade, Window: window, States: states, Missing: missing,
		LockWork: compareFrameLockWork(c.frameLockWork), CurrentFrameDelay: c.currentFrameDelay,
		BaselineJoint: c.frameJoint[0], CurrentJoint: c.frameJoint[1], CurrentWideJoint: c.currentAnalysisJoint}
	var frameRunning [2]*float64
	for _, state := range states {
		if state.Metric == "thread.running_wall_time" {
			b, t := float64(*state.Baseline.Value)/1e6, float64(*state.Current.Value)/1e6
			frameRunning = [2]*float64{&b, &t}
			break
		}
	}
	e.BaselineRunning = SummarizeFrameSpanRunning(c.frameSpanInventories[0].samples, frameRunning[0])
	e.CurrentRunning = SummarizeFrameSpanRunning(c.frameSpanInventories[1].samples, frameRunning[1])
	e.SpanDeltas, e.RunningDeltas, e.LockWaits = compareFrameSpanInventories(c.frameSpanInventories, [2]*TraceFrameRunningAccount{e.BaselineRunning, e.CurrentRunning})
	for _, side := range c.frameWaitEvidence {
		if side.Wait != nil {
			e.WaitEvidence = append(e.WaitEvidence, side)
		}
	}
	if c.currentAnalysisWait.Wait != nil {
		e.WaitEvidence = append(e.WaitEvidence, c.currentAnalysisWait)
	}
	baseline, current := indexComparisonPhaseStates(c.Baseline), indexComparisonPhaseStates(c.Current)
	for _, f := range phases {
		phase := TraceComparisonPhase{Duration: f}
		b, t := baseline[comparisonPhaseScope(f.Baseline)], current[comparisonPhaseScope(f.Current)]
		for _, metric := range comparisonStateMetrics {
			bm, tm := b[metric], t[metric]
			if bm.ID == "" || tm.ID == "" {
				phase.Missing = append(phase.Missing, metric)
				continue
			}
			id := "native-phase-state-" + traceComparisonID([2]string{bm.ID, tm.ID})
			phase.States = append(phase.States, c.buildTraceComparisonFact(id, "", metric, &bm, &tm))
		}
		var parent *TraceComparisonFact
		for _, candidate := range phases {
			if strictlyNestedComparisonSpan(f.Baseline, candidate.Baseline) && strictlyNestedComparisonSpan(f.Current, candidate.Current) &&
				(parent == nil || *candidate.Current.Value < *parent.Current.Value) {
				parent = candidate
			}
		}
		if parent != nil {
			phase.ParentID = parent.ID
		}
		e.Phases = append(e.Phases, phase)
	}
	for _, relation := range c.frameRelations {
		e.Relations = append(e.Relations, relation)
	}
	slices.SortFunc(e.Relations, func(a, b TraceComparisonRelation) int {
		return cmp.Or(cmp.Compare(a.Side, b.Side), cmp.Compare(a.Span.StartTs, b.Span.StartTs), cmp.Compare(a.Evidence, b.Evidence))
	})
	return e
}

// Frame-entry and render-frame markers define accounting windows.
func isPairedFrameWindowReference(metric string) bool {
	if metric == "frame.window_duration" {
		return true
	}
	fields := strings.Fields(strings.ToLower(metric))
	if len(fields) == 0 {
		return false
	}
	name := strings.TrimPrefix(fields[0], "h:")
	if i := strings.LastIndex(name, "::"); i >= 0 {
		name = name[i+2:]
	}
	switch name {
	case "doframe", "choreographer#doframe", "drawframes", "receivevsync", "recievevsync":
		return true
	}
	return false
}

// FrameComparisonEvidence projects native operands before the model selects
// report blocks. It supplies the paired evidence returned by trace_query.
func (c *RuntimeComparisonCatalog) FrameComparisonEvidence() (window *TraceComparisonFact, states, phases []*TraceComparisonFact, missing []string) {
	pair, _, active := c.FramePairState()
	if !active {
		return nil, nil, nil, nil
	}
	for _, metric := range []string{"frame.window_duration", "thread.running_wall_time", "thread.sleep_wall_time",
		"thread.runnable_wall_time", "thread.d_state_excluding_io_wall_time", "thread.scheduler_marked_io_wait_wall_time"} {
		ids := c.frameStateOperands(pair, metric)
		for i, side := range []string{"baseline", "current"} {
			if ids[i] == "" {
				missing = append(missing, side+": "+metric)
			}
		}
		if ids[0] == "" || ids[1] == "" {
			continue
		}
		f, err := c.Bind(metric, "", &AnswerRuntimeComparisonReceipt{
			Baseline: &RuntimeComparisonOperand{MeasurementID: ids[0]}, Current: &RuntimeComparisonOperand{MeasurementID: ids[1]},
		})
		if err != nil || f.Status != "available" {
			missing = append(missing, "paired: "+metric)
			continue
		}
		if metric == "frame.window_duration" {
			f.EvidenceRole = traceFrameWindowReference
			window = f
		} else {
			states = append(states, f)
		}
	}
	if window != nil {
		rankFrameStateDifferences(states, *window.Delta)
		phases = pairedFrameCandidatePhases(c, window)
	}
	if len(phases) == 0 {
		missing = append(missing, "paired: unique closed internal phase")
	}
	return window, states, phases, missing
}

// Sort measured changes in the direction of the frame duration difference
// first, then display opposing changes as offsets. Equal windows use magnitude.
func rankFrameStateDifferences(states []*TraceComparisonFact, windowDelta int64) {
	contribution := func(delta int64) bool {
		return windowDelta > 0 && delta > 0 || windowDelta < 0 && delta < 0
	}
	slices.SortStableFunc(states, func(a, b *TraceComparisonFact) int {
		aDelta, bDelta := *a.Delta, *b.Delta
		if aFirst, bFirst := contribution(aDelta), contribution(bDelta); aFirst != bFirst {
			if aFirst {
				return -1
			}
			return 1
		}
		return cmp.Compare(comparisonDeltaMagnitude(bDelta), comparisonDeltaMagnitude(aDelta))
	})
}

func pairedFrameCandidatePhases(catalog *RuntimeComparisonCatalog, frame *TraceComparisonFact) []*TraceComparisonFact {
	unique := func(side map[string]TraceComparisonMeasurement, window *TraceComparisonMeasurement) map[string]TraceComparisonMeasurement {
		result := make(map[string]TraceComparisonMeasurement)
		for _, metric := range side {
			if metric.Caliber != "closed_sync_span" || metric.Coverage != "complete" || metric.Value == nil ||
				metric.StartLine <= 0 || metric.EndLine <= metric.StartLine || isPairedFrameWindowReference(metric.Metric) ||
				!strictlyNestedComparisonSpan(&metric, window) {
				continue
			}
			if _, exists := result[metric.Metric]; exists {
				result[metric.Metric] = TraceComparisonMeasurement{} // Ambiguous occurrence.
			} else {
				result[metric.Metric] = metric
			}
		}
		return result
	}
	baseline, current := unique(catalog.Baseline, frame.Baseline), unique(catalog.Current, frame.Current)
	var phases []*TraceComparisonFact
	for name, b := range baseline {
		t := current[name]
		if b.ID == "" || t.ID == "" {
			continue
		}
		id := "native-phase-" + traceComparisonID([2]string{b.ID, t.ID})
		fact, err := catalog.Bind(id, "", &AnswerRuntimeComparisonReceipt{
			Baseline: &RuntimeComparisonOperand{MeasurementID: b.ID},
			Current:  &RuntimeComparisonOperand{MeasurementID: t.ID},
		})
		if err == nil && fact.Status == "available" && fact.Delta != nil {
			phases = append(phases, fact)
		}
	}
	slices.SortFunc(phases, func(a, b *TraceComparisonFact) int {
		if order := cmp.Compare(comparisonDeltaMagnitude(*b.Delta), comparisonDeltaMagnitude(*a.Delta)); order != 0 {
			return order
		}
		return cmp.Compare(a.Metric, b.Metric)
	})
	return phases
}

func strictlyNestedComparisonSpan(inner, outer *TraceComparisonMeasurement) bool {
	return inner.Source == outer.Source && inner.Generation == outer.Generation && inner.ThreadID == outer.ThreadID &&
		inner.StartNS >= outer.StartNS && inner.EndNS <= outer.EndNS &&
		(inner.StartNS > outer.StartNS || inner.EndNS < outer.EndNS)
}

func comparisonDeltaMagnitude(delta int64) int64 {
	if delta < 0 {
		return -delta
	}
	return delta
}
