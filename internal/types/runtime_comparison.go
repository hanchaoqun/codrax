package types

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// TraceComparisonMeasurement is a numeric native observation. A marker has
// only a start coordinate. Complete spans and state accounts also have an
// end coordinate and a value in nanoseconds.
type TraceComparisonMeasurement struct {
	ID           string `json:"measurement_id"`
	Source       string `json:"source_ref"`
	Query        string `json:"query_ref"`
	Generation   string `json:"source_generation"`
	Observation  string `json:"observation_id,omitempty"`
	Metric       string `json:"metric"`
	Caliber      string `json:"caliber"`
	Coverage     string `json:"coverage"`
	ThreadID     int    `json:"thread_id"`
	StartLine    int    `json:"start_line,omitempty"`
	EndLine      int    `json:"end_line,omitempty"`
	StartNS      int64  `json:"start_ns"`
	EndNS        int64  `json:"end_ns"`
	QueryStartNS *int64 `json:"query_start_ns,omitempty"`
	QueryEndNS   *int64 `json:"query_end_ns,omitempty"`
	Status       string `json:"status"`
	Value        *int64 `json:"value"`
}

type RuntimeComparisonOperand struct {
	MeasurementID string `json:"measurement_id,omitempty"`
	StartID       string `json:"start_id,omitempty"`
	EndID         string `json:"end_id,omitempty"`
}

type AnswerRuntimeComparisonReceipt struct {
	MissingMetric string                    `json:"missing_metric,omitempty"`
	Baseline      *RuntimeComparisonOperand `json:"baseline,omitempty"`
	Current       *RuntimeComparisonOperand `json:"current,omitempty"`
	// Only the current run's binding may populate this pointer.
	Bound *TraceComparisonFact `json:"-"`
}

func (r *AnswerRuntimeComparisonReceipt) Clone() *AnswerRuntimeComparisonReceipt {
	if r == nil {
		return nil
	}
	out := *r
	if r.Baseline != nil {
		v := *r.Baseline
		out.Baseline = &v
	}
	if r.Current != nil {
		v := *r.Current
		out.Current = &v
	}
	if r.Bound != nil {
		out.Bound = cloneTraceComparisonJSON(r.Bound)
	}
	return &out
}

type TraceComparisonFact struct {
	ID             string                      `json:"comparison_id"`
	Metric         string                      `json:"metric"`
	EvidenceRole   string                      `json:"evidence_role,omitempty"`
	QuantityKind   string                      `json:"quantity_kind"`
	Baseline       *TraceComparisonMeasurement `json:"baseline"`
	Current        *TraceComparisonMeasurement `json:"current"`
	Operation      string                      `json:"operation"`
	Unit           string                      `json:"unit"`
	Delta          *int64                      `json:"delta"`
	RelativeChange *float64                    `json:"relative_change_pct"`
	Status         string                      `json:"status"`
	Reason         string                      `json:"reason_code,omitempty"`
	RelativeReason string                      `json:"relative_change_reason,omitempty"`
	Summary        string                      `json:"summary"`
	Explanation    string                      `json:"explanation,omitempty"`
	CausalStatus   string                      `json:"causal_status"`
}

type TraceComparisonReport struct {
	SchemaVersion    int                           `json:"schema_version"`
	Status           string                        `json:"status"`
	Comparisons      []*TraceComparisonFact        `json:"comparisons"`
	VerifiedEvidence *TraceFrameComparisonEvidence `json:"verified_evidence,omitempty"`
}

func cloneTraceComparisonJSON[T any](in *T) *T {
	if in == nil {
		return nil
	}
	raw, _ := json.Marshal(in)
	var out T
	_ = json.Unmarshal(raw, &out)
	return &out
}

func (r *TraceComparisonReport) Clone() *TraceComparisonReport { return cloneTraceComparisonJSON(r) }

func (r *TraceComparisonReport) Add(fact *TraceComparisonFact) {
	r.SchemaVersion = 1
	r.Comparisons = append(r.Comparisons, cloneTraceComparisonJSON(fact))
	if len(r.Comparisons) == 1 {
		r.Status = "unavailable"
		if fact.Status == "available" {
			r.Status = "available"
		}
		return
	}
	if (r.Status == "available") != (fact.Status == "available") {
		r.Status = "partial"
	}
}

func TraceComparisonTimeNS(seconds float64) (int64, bool) {
	n := math.Round(seconds * 1e9)
	return int64(n), n >= 0 && n < float64(math.MaxInt64)
}

func traceComparisonID(value any) string {
	data, _ := json.Marshal(value)
	sum := sha256.Sum256(data)
	return fmt.Sprintf("cmp-%x", sum[:12])
}

// Make instance-numbered frame markers comparable without modifying any
// evidence coordinate or guessing that different business names match.
func TraceComparisonMarkerName(name string) string {
	for _, prefix := range []string{"Choreographer#doFrame", "DrawFrames"} {
		if suffix, ok := strings.CutPrefix(name, prefix+" "); ok {
			if _, err := strconv.ParseUint(suffix, 10, 64); err == nil {
				return prefix
			}
		}
	}
	return name
}

type RuntimeComparisonCatalog struct {
	measurementObservations  map[string]string
	frameObservationQueries  map[string]string
	Baseline                 map[string]TraceComparisonMeasurement
	Current                  map[string]TraceComparisonMeasurement
	UnresolvedFrameSelection bool
	framePairObservations    map[string]bool
	framePair                *TraceFramePair
	framePairUnavailable     [2]bool
	frameRelations           map[traceComparisonRelationKey]TraceComparisonRelation
	frameLockWork            [2][]TraceLockWorkWindow
	frameSpanInventories     [2]traceFrameSpanInventory
	frameWaitEvidence        [2]TraceFrameWaitEvidenceSide
	currentAnalysisWait      TraceFrameWaitEvidenceSide
	currentFrameDelay        []TraceFrameDelaySection
	frameJoint               [2]*TraceFrameJointAnalysis
	currentAnalysisJoint     *TraceFrameJointAnalysis
}

// BuildRuntimeComparisonCatalog accepts only current native producer results
// whose original capture matches the request's explicit side ownership.
func BuildRuntimeComparisonCatalog(bus *BusContext, currentResults ...ToolResult) *RuntimeComparisonCatalog {
	input := ObservationLedgerInputFromBusContext(bus, 0)
	input.ToolResults = append(input.ToolResults, currentResults...)
	if input.RequestModel == nil || input.RequestModel.RuntimeArtifactScopeProfile == nil {
		return nil
	}
	profile := input.RequestModel.RuntimeArtifactScopeProfile
	if !profile.Comparison.Valid() {
		return nil
	}
	out := &RuntimeComparisonCatalog{Baseline: map[string]TraceComparisonMeasurement{}, Current: map[string]TraceComparisonMeasurement{}, measurementObservations: map[string]string{}}
	if selection := input.RequestModel.NativeFrameSelection; selection != nil {
		out.UnresolvedFrameSelection = selection.Pair == nil
	}
	pair, unavailable, paired := resolveTraceFramePair(input.RequestModel, input.ToolResults, input.runtimeMeasurementPairConsumer, input.RepoRoot)
	if paired {
		out.framePair, out.framePairUnavailable = &pair, unavailable
		out.framePairObservations = make(map[string]bool)
		out.frameObservationQueries = make(map[string]string)
		out.frameRelations = make(map[traceComparisonRelationKey]TraceComparisonRelation)
	}
	add := func(result ToolResult) {
		hasOperands := false
		for _, row := range result.Observations {
			if len(row.TraceComparisonMeasurements) > 0 {
				hasOperands = true
				break
			}
		}
		if !hasOperands && !paired {
			return
		}
		if _, ok := nativeFactCurrentPublication(input.runtimeMeasurementPairConsumer, result); !ok {
			return
		}
		for _, row := range result.Observations {
			if len(row.TraceComparisonMeasurements) == 0 && !paired {
				continue
			}
			original, replay := runtimeMeasurementOriginalSourceReplay(input, result, row.SourceRef)
			if original == "" {
				continue
			}
			side := out.Current
			anchor := pair.Current
			role := "current"
			if RuntimeArtifactComparisonPathEqual(original, profile.Comparison.Baseline.Path, input.RepoRoot) {
				side = out.Baseline
				anchor = pair.Baseline
				role = "baseline"
			} else if !RuntimeArtifactComparisonPathEqual(original, profile.Comparison.Current.Path, input.RepoRoot) {
				continue
			}
			if paired && anchor.HasWindow() {
				frameStart, frameEnd := anchor.Seconds()
				lo, hi, known := TraceObservationContinuousQueryWindow(row.SourceRef)
				inFrame := known && TraceCausalProjectionPrincipalValueWindowContains(frameStart, frameEnd, lo, hi)
				out.framePairObservations[row.ID] = inFrame
				if joint := row.TraceFrameJoint; joint != nil && known && joint.Frame.ID == anchor.ID && joint.Frame.TID == anchor.TID {
					if lo == frameStart && hi == frameEnd {
						i := 1
						if role == "baseline" {
							i = 0
						}
						if previous := out.frameJoint[i]; previous == nil || len(joint.Candidates) >= len(previous.Candidates) {
							out.frameJoint[i] = joint
						}
					} else if role == "current" && input.RequestModel.NativeFrameSelection != nil {
						wideStart, wideEnd := input.RequestModel.NativeFrameSelection.AnalysisWindow.Seconds()
						if previous := out.currentAnalysisJoint; lo == wideStart && hi == wideEnd &&
							(previous == nil || len(joint.Candidates) >= len(previous.Candidates)) {
							out.currentAnalysisJoint = joint
						}
					}
				}
				var waitSide *TraceFrameWaitEvidenceSide
				waitKind := TraceWaitSelectedFrameWindow
				if inFrame && len(row.TraceComparisonMeasurements) > 0 && lo == frameStart && hi == frameEnd {
					i := 1
					if role == "baseline" {
						i = 0
					}
					waitSide = &out.frameWaitEvidence[i]
				} else if !inFrame && known && role == "current" && input.RequestModel.NativeFrameSelection != nil {
					wide := input.RequestModel.NativeFrameSelection.AnalysisWindow
					wideStart, wideEnd := wide.Seconds()
					if wide.TID == anchor.TID && lo == wideStart && hi == wideEnd {
						if len(result.TraceFrameDelay) > 0 {
							out.currentFrameDelay = result.TraceFrameDelay
						}
						waitSide, waitKind = &out.currentAnalysisWait, TraceWaitDeclaredAnalysisWindow
					}
				}
				diagnosis := row.TraceBlockingDiagnosis
				if waitSide != nil && diagnosis != nil && diagnosis.Target.PID == anchor.TID &&
					diagnosis.Window.StartTs == lo && diagnosis.Window.EndTs == hi {
					if waitSide.Wait == nil {
						*waitSide = TraceFrameWaitEvidenceSide{Side: role, Source: original,
							Window: &TraceFrameWaitWindow{Kind: waitKind, StartTs: lo, EndTs: hi},
							Wait:   &TraceFrameWaitEvidence{TargetTID: anchor.TID}}
					}
					waitSide.Wait.Diagnosis = diagnosis
				}
				if evidence := result.TraceFrameWaitEvidence; waitSide != nil && evidence != nil && evidence.TargetTID == anchor.TID {
					if waitSide.Wait == nil {
						*waitSide = TraceFrameWaitEvidenceSide{Side: role, Source: original,
							Window: &TraceFrameWaitWindow{Kind: waitKind, StartTs: lo, EndTs: hi},
							Wait:   &TraceFrameWaitEvidence{TargetTID: anchor.TID}}
					}
					if evidence.Dependency != nil {
						waitSide.Wait.Dependency = evidence.Dependency
					}
					if evidence.Buffer != nil {
						waitSide.Wait.Buffer = evidence.Buffer
					}
					if evidence.Diagnosis != nil {
						waitSide.Wait.Diagnosis = evidence.Diagnosis
					}
				}
				if !inFrame {
					continue
				}
				out.frameObservationQueries[row.ID] = row.SourceRef.QueryScopeID
				out.addFrameRelation(role, original, row, frameStart, frameEnd)
				if len(result.TraceFrameSpanSamples) > 0 && len(row.TraceComparisonMeasurements) > 0 && lo == frameStart && hi == frameEnd {
					i := 1
					if role == "baseline" {
						i = 0
					}
					out.frameSpanInventories[i] = traceFrameSpanInventory{source: original, samples: result.TraceFrameSpanSamples}
				}
				if len(result.TraceFrameLockWork) > 0 && lo == frameStart && hi == frameEnd &&
					(row.Predicate == "critical_blocking" || row.TraceRankSubjects != nil) {
					kind := traceCausalProjectionRichNoteValue(row.RichNotes, TraceNoteKeyBlockingKind)
					i := 1
					if role == "baseline" {
						i = 0
					}
					for _, window := range result.TraceFrameLockWork {
						if window.Kind != kind || window.WaiterTID != anchor.TID ||
							window.Lock.LineStart != row.Span.LineStart || window.Lock.LineEnd != row.Span.LineEnd {
							continue
						}
						if !slices.ContainsFunc(out.frameLockWork[i], func(prior TraceLockWorkWindow) bool {
							return prior.Lock.LineStart == window.Lock.LineStart && prior.Lock.LineEnd == window.Lock.LineEnd
						}) {
							window.Source, window.Observation = original, row.ID
							out.frameLockWork[i] = append(out.frameLockWork[i], window)
						}
					}
				}
			}
			for _, measurement := range row.TraceComparisonMeasurements {
				end := measurement.EndNS
				if end == measurement.StartNS {
					end++
				}
				if !profile.ComparisonWindowAllows(original, input.RepoRoot, float64(measurement.StartNS)/1e9, float64(end)/1e9) {
					continue
				}
				measurement.Status = "available"
				measurement.Source = original
				measurement.Query = row.SourceRef.QueryScopeID
				measurement.Generation = replay.source.identity.CacheToken()
				if replay.preparedSource != nil && replay.preparedSource.material != nil {
					measurement.Generation = replay.preparedSource.material.GenerationCacheKey()
				}
				// Coordinates and source generation identify the operand across repeated
				// observations. Retain one full query witness for the chosen instance.
				key := measurement
				key.Query = ""
				key.Observation = ""
				key.QueryStartNS, key.QueryEndNS = nil, nil
				measurement.ID = traceComparisonID(key)
				measurement.Observation = row.ID
				previous, exists := side[measurement.ID]
				if !exists || paired && matchesFrameStateAccount(anchor, measurement) && !matchesFrameStateAccount(anchor, previous) {
					side[measurement.ID] = measurement
					out.measurementObservations[measurement.ID] = row.ID
				}
			}
		}
	}
	for _, group := range [][]ToolResult{input.ToolResults, input.SystemTraceSupplementResults} {
		for _, result := range group {
			add(result)
			for _, child := range result.RuntimeMeasurementPair.comparisonResults {
				if child != nil {
					add(*child)
				}
			}
		}
	}
	return out
}

func comparisonOperand(selection *RuntimeComparisonOperand, catalog map[string]TraceComparisonMeasurement) (*TraceComparisonMeasurement, error) {
	if selection == nil {
		return nil, nil
	}
	if selection.MeasurementID != "" && selection.StartID == "" && selection.EndID == "" {
		value, ok := catalog[selection.MeasurementID]
		if !ok || value.Value == nil {
			return nil, fmt.Errorf("unknown or non-scalar measurement %q", selection.MeasurementID)
		}
		return &value, nil
	}
	if selection.MeasurementID != "" || selection.StartID == "" || selection.EndID == "" {
		return nil, fmt.Errorf("select one measurement_id or both marker endpoints")
	}
	start, startOK := catalog[selection.StartID]
	end, endOK := catalog[selection.EndID]
	isMarker := func(m TraceComparisonMeasurement) bool {
		return m.Caliber == "marker_begin" || m.Caliber == "marker_instant"
	}
	if !startOK || !endOK || !isMarker(start) || !isMarker(end) ||
		start.Source != end.Source || start.Generation != end.Generation || start.ThreadID != end.ThreadID || end.StartNS <= start.StartNS || end.StartLine <= start.StartLine {
		return nil, fmt.Errorf("marker endpoints must be ordered and belong to the same source, generation and thread")
	}
	value := end.StartNS - start.StartNS
	start.ID = traceComparisonID([2]string{start.ID, end.ID})
	start.Query += " | " + end.Query
	// The exact interval is delimited by two endpoint receipts, which may
	// have different acquisition windows.
	start.QueryStartNS, start.QueryEndNS = nil, nil
	start.EndNS, start.EndLine = end.StartNS, end.StartLine
	start.Metric += " → " + end.Metric
	start.Caliber, start.Coverage, start.Value = start.Caliber+"_to_"+end.Caliber, "endpoints_observed", &value
	return &start, nil
}

type TraceComparisonOperandError struct {
	Side string
	Err  error
}

func (e *TraceComparisonOperandError) Error() string { return e.Side + ": " + e.Err.Error() }

func (c *RuntimeComparisonCatalog) Bind(id, explanation string, r *AnswerRuntimeComparisonReceipt) (*TraceComparisonFact, error) {
	if c == nil {
		return nil, fmt.Errorf("runtime_comparison requires request-owned baseline and current Trace sources")
	}
	b, err := comparisonOperand(r.Baseline, c.Baseline)
	if err != nil {
		return nil, &TraceComparisonOperandError{Side: "baseline", Err: err}
	}
	t, err := comparisonOperand(r.Current, c.Current)
	if err != nil {
		return nil, &TraceComparisonOperandError{Side: "current", Err: err}
	}
	if b == nil && t == nil && (strings.TrimSpace(r.MissingMetric) == "" || len(r.MissingMetric) > 192) {
		return nil, fmt.Errorf("select observed operands or specify the missing metric")
	}
	if (b != nil || t != nil) && r.MissingMetric != "" {
		return nil, fmt.Errorf("missing_metric is only for two missing operands")
	}
	metric := r.MissingMetric
	if b != nil {
		metric = b.Metric
	}
	return c.buildTraceComparisonFact(id, explanation, metric, b, t), nil
}

func (c *RuntimeComparisonCatalog) Revalidate(id, explanation string, r *AnswerRuntimeComparisonReceipt) (*TraceComparisonFact, error) {
	if r.Bound == nil {
		return nil, fmt.Errorf("no accepted comparison to revalidate")
	}
	var b, t *TraceComparisonMeasurement
	if c != nil {
		b, _ = comparisonOperand(r.Baseline, c.Baseline)
		t, _ = comparisonOperand(r.Current, c.Current)
	}
	return c.buildTraceComparisonFact(id, explanation, r.Bound.Metric, b, t), nil
}

func (c *RuntimeComparisonCatalog) buildTraceComparisonFact(id, explanation, metric string, b, t *TraceComparisonMeasurement) *TraceComparisonFact {
	b, t = c.alignFrameStateOperands(b, t)
	f := &TraceComparisonFact{ID: id, QuantityKind: "measured_duration", Baseline: b, Current: t, Operation: "current_minus_baseline", Unit: "ns", Status: "unavailable", Explanation: explanation, CausalStatus: "unresolved"}
	switch {
	case b == nil && t == nil:
		f.Metric, f.Reason = metric, "both_measurements_unavailable"
	case b == nil:
		f.Metric, f.Reason = t.Metric, "baseline_measurement_unavailable"
	case t == nil:
		f.Metric, f.Reason = b.Metric, "current_measurement_unavailable"
	case c != nil && c.UnresolvedFrameSelection:
		f.Metric, f.Status, f.Reason = t.Metric, "not_comparable", "unresolved_frame_correspondence"
	case b.Source == t.Source || b.Metric != t.Metric || b.Caliber != t.Caliber:
		f.Metric, f.Status, f.Reason = t.Metric, "not_comparable", "incompatible_measurement"
	default:
		f.Metric = t.Metric
		delta := *t.Value - *b.Value
		f.Delta, f.Status = &delta, "available"
		if *b.Value != 0 {
			pct := float64(delta) / float64(*b.Value) * 100
			f.RelativeChange = &pct
		} else {
			f.RelativeReason = "baseline_is_zero"
		}
	}
	if f.Delta == nil {
		if f.Baseline == nil {
			f.Baseline = &TraceComparisonMeasurement{Metric: f.Metric, Status: "unavailable"}
		}
		if f.Current == nil {
			f.Current = &TraceComparisonMeasurement{Metric: f.Metric, Status: "unavailable"}
		}
		f.RelativeReason = "comparison_unavailable"
		f.Summary = fmt.Sprintf("%s — %s", f.Metric, f.Reason)
	} else {
		f.Summary = fmt.Sprintf("%s — 目标 %.3f ms，基线 %.3f ms，差值 %+.3f ms。", f.Metric, float64(*t.Value)/1e6, float64(*b.Value)/1e6, float64(*f.Delta)/1e6)
	}
	return f
}

// AnswerRuntimeComparisonSnapshot revalidates accepted comparison operands once
// before the final render. The rendered text and JSON share this projection.
func AnswerRuntimeComparisonSnapshot(doc *AnswerDocumentV2, bus *BusContext) *AnswerDocumentV2 {
	if doc == nil {
		return nil
	}
	var snapshot *AnswerDocumentV2
	var catalog *RuntimeComparisonCatalog
	for i, block := range doc.Blocks {
		if block.RuntimeComparison == nil || block.RuntimeComparison.Bound == nil {
			continue
		}
		if snapshot == nil {
			snapshot = cloneAnswerDocumentV2(doc)
			catalog = BuildRuntimeComparisonCatalog(bus)
		}
		current := &snapshot.Blocks[i]
		current.RuntimeComparison.Bound, _ = catalog.Revalidate(current.ID, current.Text, current.RuntimeComparison)
	}
	if catalog == nil && bus != nil && bus.AnalysisIR != nil {
		if _, paired := bus.AnalysisIR.RequestModel.RequestedTraceFramePair(); paired {
			catalog = BuildRuntimeComparisonCatalog(bus)
		}
	}
	_, _, paired := catalog.FramePairState()
	if paired && snapshot == nil {
		snapshot = cloneAnswerDocumentV2(doc)
	}
	if !paired && bus != nil && bus.AnalysisIR != nil && bus.Mutable != nil {
		if pid, start, end, ok := KnownSingleFrameTraceTarget(&bus.AnalysisIR.RequestModel); ok {
			if _, saved := bus.AttachedLogCatalog.PreparedFrameFact(); saved {
				if snapshot == nil {
					snapshot = cloneAnswerDocumentV2(doc)
				}
				snapshot.HideFrameIntakeReview = true
			}
			input := ObservationLedgerInputFromBusContext(bus, 0)
			for _, result := range input.ToolResults {
				if !bus.Mutable.CurrentNativeTracePublication(result) {
					continue
				}
				for _, row := range result.Observations {
					diagnosis := row.TraceBlockingDiagnosis
					if diagnosis != nil && diagnosis.Target.PID == pid && diagnosis.Window.StartTs == start && diagnosis.Window.EndTs == end {
						if snapshot == nil {
							snapshot = cloneAnswerDocumentV2(doc)
						}
						snapshot.VerifiedFrameBlocking = diagnosis
					}
					joint := row.TraceFrameJoint
					if joint != nil && joint.Frame.TID == pid && joint.AnalysisWindow.StartTs == start && joint.AnalysisWindow.EndTs == end {
						if snapshot == nil {
							snapshot = cloneAnswerDocumentV2(doc)
						}
						if previous := snapshot.VerifiedFrameJoint; previous == nil || len(joint.Candidates) >= len(previous.Candidates) {
							snapshot.VerifiedFrameJoint = joint
						}
					}
				}
			}
		}
	}
	if snapshot != nil {
		appendFrameComparisonEvidence(snapshot, catalog, bus.Language)
		if paired {
			snapshot.FrameComparisonLead = nil
			snapshot.VerifiedTraceComparison = catalog.VerifiedFrameComparison()
			reconcileBoundFrameClaims(snapshot)
		}
		return snapshot
	}
	return doc
}

// A bound doFrame pair identifies the two frame instances. Add only a phase
// that matches uniquely within both frames, without drawing a causal inference.
func appendFrameComparisonEvidence(doc *AnswerDocumentV2, catalog *RuntimeComparisonCatalog, language string) {
	doc.FrameComparisonLead = nil
	var frame *TraceComparisonFact
	for _, block := range doc.Blocks {
		if block.RuntimeComparison == nil {
			continue
		}
		fact := block.RuntimeComparison.Bound
		if fact == nil || fact.Status != "available" || fact.Metric != "Choreographer#doFrame" ||
			fact.Baseline.Caliber != "closed_sync_span" {
			continue
		}
		if frame != nil && (frame.Baseline.ID != fact.Baseline.ID || frame.Current.ID != fact.Current.ID) {
			return
		}
		frame = fact
	}
	if frame == nil {
		pair, _, locked := catalog.FramePairState()
		if !locked {
			return
		}
		exact := func(side map[string]TraceComparisonMeasurement, anchor TraceFrameAnchor) string {
			var id string
			for _, m := range side {
				if m.Metric != "Choreographer#doFrame" || m.Caliber != "closed_sync_span" ||
					!anchor.MatchesWindow(m.ThreadID, m.StartNS, m.EndNS) {
					continue
				}
				if id != "" {
					return ""
				}
				id = m.ID
			}
			return id
		}
		b, t := exact(catalog.Baseline, pair.Baseline), exact(catalog.Current, pair.Current)
		if b == "" || t == "" {
			return
		}
		var err error
		frame, err = catalog.Bind("locked-frame-phase-parent", "", &AnswerRuntimeComparisonReceipt{
			Baseline: &RuntimeComparisonOperand{MeasurementID: b},
			Current:  &RuntimeComparisonOperand{MeasurementID: t},
		})
		if err != nil || frame.Status != "available" {
			return
		}
	}
	appendEvidence := func(id, explanation string, receipt *AnswerRuntimeComparisonReceipt) *TraceComparisonFact {
		for {
			if !slices.ContainsFunc(doc.Blocks, func(b AnswerBlock) bool { return b.ID == id }) {
				break
			}
			id += "-evidence"
		}
		fact, err := catalog.Bind(id, explanation, receipt)
		if err != nil {
			return nil
		}
		receipt.Bound = fact
		doc.Blocks = append(doc.Blocks, AnswerBlock{
			ID: id, Kind: BlockSection, Text: explanation,
			SystemGeneratedKind: AnswerSystemGeneratedEvidenceSupplement,
			RuntimeComparison:   receipt,
		})
		return fact
	}
	measure := func(side map[string]TraceComparisonMeasurement, parent *TraceComparisonMeasurement) string {
		id := ""
		for _, m := range side {
			if m.Metric != "measure" || m.Caliber != "closed_sync_span" || m.Source != parent.Source ||
				m.Generation != parent.Generation || m.ThreadID != parent.ThreadID ||
				m.StartLine <= parent.StartLine || m.EndLine >= parent.EndLine ||
				m.StartNS < parent.StartNS || m.EndNS > parent.EndNS {
				continue
			}
			if id != "" {
				return ""
			}
			id = m.ID
		}
		return id
	}
	const submission = "doFrame → queueBuffer"
	b, t := measure(catalog.Baseline, frame.Baseline), measure(catalog.Current, frame.Current)
	var measureFact *TraceComparisonFact
	hasSubmission := false
	for _, block := range doc.Blocks {
		if block.RuntimeComparison == nil {
			continue
		}
		fact := block.RuntimeComparison.Bound
		if fact == nil {
			continue
		}
		if measureFact == nil && fact.Status == "available" && fact.Metric == "measure" &&
			fact.Baseline.ID == b && fact.Current.ID == t {
			measureFact = fact
		}
		hasSubmission = hasSubmission || fact.Metric == submission || fact.Status == "available" && strings.Contains(fact.Metric, "→ queueBuffer")
	}
	chinese := strings.HasPrefix(strings.ToLower(language), "zh")
	if b != "" && t != "" {
		reconcileFrameMeasurementDisplay(doc, catalog.Baseline[b], frame.Baseline, catalog.Baseline, language)
	}
	if b != "" && t != "" && measureFact == nil {
		explanation := "Both durations are closed measure spans on the respective doFrame threads."
		if chinese {
			explanation = "两侧数值均取自各自 doFrame 主线程内完整闭合的 measure 区间。"
		}
		measureFact = appendEvidence("frame-measure-comparison", explanation, &AnswerRuntimeComparisonReceipt{
			Baseline: &RuntimeComparisonOperand{MeasurementID: b},
			Current:  &RuntimeComparisonOperand{MeasurementID: t},
		})
	}
	if b != "" && t != "" && measureFact != nil && *measureFact.Delta != 0 {
		doc.FrameComparisonLead = measureFact
	}
	hasEndpoint := func(side map[string]TraceComparisonMeasurement) bool {
		for _, m := range side {
			if m.Metric == "queueBuffer" {
				return true
			}
		}
		return false
	}
	if !hasSubmission && (!hasEndpoint(catalog.Baseline) || !hasEndpoint(catalog.Current)) {
		explanation := "Insufficient evidence for the submission interval: the retained measurements do not contain a queueBuffer endpoint on both sides."
		if chinese {
			explanation = "提交链证据不足：保留的测量未覆盖两侧的 queueBuffer 端点。"
		}
		appendEvidence("frame-submission-evidence", explanation, &AnswerRuntimeComparisonReceipt{MissingMetric: submission})
	}
}
