package types

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// TraceBusinessSpanPredicate is the deterministic trace reader's factual
// ordinary-work interval lane. It deliberately is not a semantic/rank lane.
const TraceBusinessSpanPredicate = "trace_business_span"

// TraceBusinessSpanFactLimit is shared by the visible fact handoff and the
// ordinary-span choice list: never publish an unidentifiable hidden choice.
const TraceBusinessSpanFactLimit = 16

// RuntimeWorkRelationRequested reads only the analyzer's typed request
// carriers. The dedicated profile flag and an active, required legacy answer
// dimension express the same presentation obligation. Neither carrier grants
// runtime evidence authority or selects a work row or conclusion.
func RuntimeWorkRelationRequested(requestModel RequestModel) bool {
	if requestModel.RuntimeQuestionProfile.RequestsRuntimeWorkRelation() {
		return true
	}
	dimensions := requestModel.RequestedAnswerDimensions
	if !dimensions.Active() {
		return false
	}
	for _, dimension := range dimensions.Dimensions {
		if dimension.Required && dimension.Role == RequestedAnswerDimensionRuntimeWorkRelation {
			return true
		}
	}
	return false
}

// RuntimeWorkRelationConclusion is the model-selected conclusion for one
// exact typed runtime-work observation.  The system publishes the available
// rows and evidence ceiling, but never selects this value from request or
// answer prose.
type RuntimeWorkRelationConclusion string

const (
	RuntimeWorkRelationConclusionUnknown                     RuntimeWorkRelationConclusion = ""
	RuntimeWorkRelationConclusionRelatedCausalityUnproven    RuntimeWorkRelationConclusion = "related_causality_unproven"
	RuntimeWorkRelationConclusionTargetSelfWorkObserved      RuntimeWorkRelationConclusion = "target_self_work_observed"
	RuntimeWorkRelationConclusionCausalContributionSupported RuntimeWorkRelationConclusion = "causal_contribution_supported"
	RuntimeWorkRelationConclusionRelationUnproven            RuntimeWorkRelationConclusion = "relation_unproven"
)

func (c RuntimeWorkRelationConclusion) IsValid() bool {
	switch c {
	case RuntimeWorkRelationConclusionRelatedCausalityUnproven,
		RuntimeWorkRelationConclusionTargetSelfWorkObserved,
		RuntimeWorkRelationConclusionCausalContributionSupported,
		RuntimeWorkRelationConclusionRelationUnproven:
		return true
	default:
		return false
	}
}

// RuntimeWorkRelationRow is one exact evidence-backed choice published to the
// finalizer.  Credential and Boundary are closed typed reader facts.  They are
// never inferred from the work name or model-authored prose.
type RuntimeWorkRelationRow struct {
	ObservationID      string
	ArtifactLabel      string
	WorkLabel          string
	Subject            string
	MeasuredDurationMS float64
	AllowedConclusions []RuntimeWorkRelationConclusion
	Credential         string
	Boundary           string
	// Only the deterministic ordinary-span compiler can stamp this value.
	// Kept private and value-only: it neither changes the model wire nor
	// aliases evidence across the existing contract/document clone paths.
	businessMeasurement RuntimeWorkBusinessMeasurement
	businessMeasured    bool
	semanticMeasurement RuntimeWorkSemanticMeasurement
	// Disclosure only. Comparison uses the source's own requested scope.
	// Neither a nearby query nor a work occurrence defines that population.
	supplementaryQuery bool
	// FrameCausalityApplicable (RECEIPT-1, §40.31.1 ○14 → §40.32, 2026-09-02)
	// is the analyzer's typed frame decision (FrameCausalityQualifierApplicable)
	// stamped on the system-bound row at contract build time: the receipt's
	// unproven-mechanism wording names a dropped frame / frame deadline only
	// when the request is a frame question; otherwise it speaks the generic
	// target-wait / completion mechanism. System-owned — the model authors
	// only observation_id + conclusion.
	FrameCausalityApplicable bool
}

// RuntimeWorkBusinessMeasurement preserves the two existing observation
// rulers. MeasuredDurationMS remains the query-clipped value on the row;
// FullDurationMS is optional same-record paired-marker metadata, never a
// replacement measurement or a causal credential. Callers receive a copy.
type RuntimeWorkBusinessMeasurement struct {
	QueryStartTs, QueryEndTs float64
	StartTs, EndTs           float64
	FullStartTs, FullEndTs   float64
	FullDurationMS           float64
	FullKnown                bool
}

func (r RuntimeWorkRelationRow) BusinessSpanMeasurement() (RuntimeWorkBusinessMeasurement, bool) {
	return r.businessMeasurement, r.businessMeasured
}

// RuntimeWorkSemanticMeasurement describes the native work observation, not
// the amount credited to the causal chain. For a group, the query-window
// amount on the row measures the retained members, not their envelope, raw
// sum, longest member or number of physical occurrences.
type RuntimeWorkSemanticMeasurement struct {
	QueryStartTs, QueryEndTs float64
	MemberCount              int
	OverlapDeduplicated      bool
	LongestLabel             string
	LongestMS                float64
	FullDurationMS           float64
}

func (m RuntimeWorkSemanticMeasurement) HasQueryWindow() bool {
	return TraceCausalProjectionWindowPresent(m.QueryStartTs, m.QueryEndTs) && !math.IsInf(m.QueryEndTs, 0)
}

func (r RuntimeWorkRelationRow) SemanticSpanMeasurement() RuntimeWorkSemanticMeasurement {
	return r.semanticMeasurement
}

func (r RuntimeWorkRelationRow) queryWindow() (float64, float64) {
	if r.businessMeasured {
		return r.businessMeasurement.QueryStartTs, r.businessMeasurement.QueryEndTs
	}
	return r.semanticMeasurement.QueryStartTs, r.semanticMeasurement.QueryEndTs
}

// SupplementaryQuery returns the actual query, never the event's span.
func (r RuntimeWorkRelationRow) SupplementaryQuery() string {
	if !r.supplementaryQuery {
		return ""
	}
	start, end := r.queryWindow()
	return FormatTraceTimeRange(start, end, "–")
}

// RuntimeWorkRelationContract is active only when the analyzer explicitly
// declared the independent work/span-to-target subquestion and the ledger has
// at least one exact measured-work row. Ordinary spans retain an unproven
// work-to-target relation, independent of semantic optimization credentials.
type RuntimeWorkRelationContract struct {
	Rows                []RuntimeWorkRelationRow
	businessSpanAliases map[string]string
}

func (c *RuntimeWorkRelationContract) Active() bool {
	return c != nil && len(c.Rows) > 0
}

// AnswerRuntimeWorkRelationReceipt is authored by the model on one visible
// principal block.  Only the exact row id and conclusion cross the wire.  The
// remaining facts are bound from the typed contract after validation so the
// renderer can display exact name/duration/credential/boundary without asking
// the model to recopy numbers or letting the system choose the conclusion.
type AnswerRuntimeWorkRelationReceipt struct {
	ObservationID string                        `json:"observation_id"`
	Conclusion    RuntimeWorkRelationConclusion `json:"conclusion"`
	BoundRow      RuntimeWorkRelationRow        `json:"-"`
}

func (r *AnswerRuntimeWorkRelationReceipt) IsBound() bool {
	return r != nil && strings.TrimSpace(r.BoundRow.ObservationID) != ""
}

func BindRuntimeWorkRelationReceipt(r *AnswerRuntimeWorkRelationReceipt, contract *RuntimeWorkRelationContract) bool {
	if r == nil || !contract.Active() || !r.Conclusion.IsValid() {
		return false
	}
	id := strings.TrimSpace(r.ObservationID)
	if canonical := contract.businessSpanAliases[id]; canonical != "" {
		id = canonical
	}
	for _, row := range contract.Rows {
		if id == row.ObservationID && runtimeWorkRelationConclusionAllowed(r.Conclusion, row.AllowedConclusions) {
			r.ObservationID = id
			r.BoundRow = row
			return true
		}
	}
	return false
}

// BuildRuntimeWorkRelationContract compiles exact typed measured-work rows.
// It does not inspect the request or answer prose. requested comes
// from RuntimeQuestionProfile.RuntimeWorkRelationRequested.
func BuildRuntimeWorkRelationContract(input ObservationLedgerInput, requested bool) *RuntimeWorkRelationContract {
	if !requested {
		return nil
	}
	ledger := CompileObservationLedger(input)
	return buildRuntimeWorkRelationContractFromProjection(input, ledger, CompileTraceCausalProjectionSet(ledger))
}

func buildRuntimeWorkRelationContractFromProjection(input ObservationLedgerInput, ledger ObservationLedger, set TraceCausalProjectionSet) *RuntimeWorkRelationContract {
	frameQuestion := FrameCausalityQualifierApplicable(input.RequestModel)
	seen := map[string]bool{}
	var rows []RuntimeWorkRelationRow
	for _, projection := range set.Projections {
		for _, node := range projection.SemanticSpans {
			id := strings.TrimSpace(node.EvidenceID)
			if id == "" || seen[id] {
				continue
			}
			row, ok := runtimeWorkRelationRowFromNode(id, node)
			if !ok {
				continue
			}
			row.FrameCausalityApplicable = frameQuestion
			row.ArtifactLabel = projection.ArtifactLabel
			seen[id] = true
			rows = append(rows, row)
		}
	}
	aliases := map[string]string{}
	for i, record := range traceBusinessSpanFacts(ledger, input.RequestModel, aliases) {
		if i >= TraceBusinessSpanFactLimit {
			break
		}
		row, ok := runtimeWorkRelationRowFromBusinessSpan(record)
		if !ok || seen[row.ObservationID] {
			continue
		}
		row.FrameCausalityApplicable = frameQuestion
		_, label, path := traceCausalProjectionArtifactIdentity(record)
		// Preserve disambiguated labels for captures with equal basenames.
		for _, projection := range set.Projections {
			if path != "" && path == projection.ArtifactPath && projection.ArtifactLabel != "" {
				label = projection.ArtifactLabel
				break
			}
		}
		row.ArtifactLabel = label
		seen[row.ObservationID] = true
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil
	}
	// Keep the complete causal projection and every published conclusion.
	// Carry the difference in time rulers through full and partial authoring.
	scope := ledger.RuntimeArtifactScopeProfile
	if scope != nil && (scope.HasExplicitTimeWindows() || scope.Comparison != nil) {
		var byID map[string]*RuntimeArtifactScopeProfile
		if scope.Comparison != nil {
			byID = make(map[string]*RuntimeArtifactScopeProfile, len(rows))
			for _, row := range rows {
				byID[row.ObservationID] = nil
			}
			for _, record := range ledger.Records {
				if _, offered := byID[record.ID]; !offered {
					continue
				}
				if local, ok := ledger.RuntimeDisplayScope(record, scope); ok {
					byID[record.ID] = local
				}
			}
		}
		for i, row := range rows {
			local := scope
			if byID != nil {
				local = byID[row.ObservationID]
			}
			start, end := row.queryWindow()
			if local.HasExplicitTimeWindows() && traceQueryScopeWindowPresent(start, end) {
				_, exact := local.matchMeasurementWindow(start, end)
				rows[i].supplementaryQuery = !exact
			}
		}
	}
	// HMC376: order key, never the raw coordinate — two queries' rows must not
	// swap places when the same capture is read from another directory. Rows
	// that tie stay in publication order.
	sort.SliceStable(rows, func(i, j int) bool {
		return TraceObservationCoordinateLess(rows[i].ObservationID, rows[j].ObservationID)
	})
	return &RuntimeWorkRelationContract{Rows: rows, businessSpanAliases: aliases}
}

// TraceBusinessSpanFacts exposes the same factual supply to receipt and prompt
// consumers. Repeated queries of one exact source/window/span do not multiply
// the work, while distinct artifacts or selected windows never collapse.
// Callers may supply a window-filtered ledger; this reader never broadens it.
func TraceBusinessSpanFacts(ledger ObservationLedger, requestModel *RequestModel) []ObservationRecord {
	return traceBusinessSpanFacts(ledger, requestModel, nil)
}

func traceBusinessSpanFacts(ledger ObservationLedger, requestModel *RequestModel, aliases map[string]string) []ObservationRecord {
	type factKey struct {
		path, artifact, timeDomain, canonicalTimeDomain       string
		window, actualWindow, actualMS, subject, label, value string
		span                                                  ObservationSpan
		queryWindowKnown                                      bool
		queryStart, queryEnd                                  float64
		clockAlignment                                        string
		clockCalibrated                                       bool
		clockOffset, clockSlope                               string
	}
	seen := map[factKey]string{}
	var facts []ObservationRecord
	for _, record := range ledger.Records {
		if _, ok := runtimeWorkRelationRowFromBusinessSpan(record); !ok {
			continue
		}
		requested, qualified := ledger.RuntimeDisplayScope(record, ledger.RuntimeArtifactScopeProfile)
		if !qualified {
			continue
		}
		if requested.HasExplicitTimeWindows() {
			start, end, _ := TraceCausalProjectionSelectedWindowNote(record.RichNotes)
			if len(requested.ExplicitTimeWindows()) > 1 && record.SourceRef.QueryWindowKnown {
				start, end = record.SourceRef.QueryWindowStartTs, record.SourceRef.QueryWindowEndTs
			}
			if !requested.ContainsExplicitTimeWindow(start, end) {
				continue
			}
		}
		// Mirror the ordinary-fact named-target prompt lane. Causal diagnosis
		// deliberately keeps dependency-thread work; finite target-only lookup
		// must not publish a receipt for work its prompt has filtered away.
		if requestModel != nil && requestModel.RuntimeQuestionProfile.CarriesBoundedFactFamilies() &&
			!requestModel.RuntimeQuestionProfile.RequestsFactFamily(RuntimeQuestionFactOtherObservedValue) {
			named := false
			for _, target := range requestModel.RuntimeTargets {
				if !RuntimeTargetIsExplorationCursorSource(target.Source) &&
					((target.PID > 0 && target.PID <= RuntimeTargetMaxPID) || strings.TrimSpace(target.Thread) != "") {
					named = true
					break
				}
			}
			if named && !ObservationRecordMatchesUserRuntimeTarget(record, requestModel) {
				continue
			}
		}
		key := factKey{
			path: record.SourceRef.Path, artifact: record.SourceRef.ArtifactID,
			timeDomain: record.SourceRef.TimeDomain, canonicalTimeDomain: record.SourceRef.CanonicalTimeDomain,
			window:       traceObservationRichNoteValue(record.RichNotes, TraceNoteKeySelectedWindow),
			actualWindow: traceObservationRichNoteValue(record.RichNotes, TraceNoteKeyActualWindow),
			actualMS:     traceObservationRichNoteValue(record.RichNotes, TraceNoteKeyActualImpactMS),
			subject:      record.Subject, label: record.Object, value: record.Value, span: record.Span,
			queryWindowKnown: record.SourceRef.QueryWindowKnown,
			queryStart:       record.SourceRef.QueryWindowStartTs, queryEnd: record.SourceRef.QueryWindowEndTs,
			clockAlignment: record.SourceRef.ClockAlignment, clockCalibrated: record.SourceRef.ClockCalibrated,
		}
		if record.SourceRef.ClockOffsetSec != nil {
			key.clockOffset = strconv.FormatFloat(*record.SourceRef.ClockOffsetSec, 'g', -1, 64)
		}
		if record.SourceRef.ClockSlope != nil {
			key.clockSlope = strconv.FormatFloat(*record.SourceRef.ClockSlope, 'g', -1, 64)
		}
		if previous, duplicate := seen[key]; duplicate {
			if aliases != nil && record.ID != previous {
				aliases[record.ID] = previous
			}
			continue
		}
		seen[key] = record.ID
		facts = append(facts, record)
	}
	return facts
}

// A paired ordinary business interval proves only its name, owner and elapsed
// time. Never reinterpret its duration as CPU time, removable time or a chain
// contribution, even if its thread also occurs in a wakeup-chain projection.
func runtimeWorkRelationRowFromBusinessSpan(record ObservationRecord) (RuntimeWorkRelationRow, bool) {
	if record.Predicate != TraceBusinessSpanPredicate || !RuntimeObservationProducerIsDeterministicQuery(record.Producer) ||
		record.Origin != AnswerEvidenceOriginRuntimeArtifact ||
		record.SourceRef.Kind != ObservationSourceRuntimeArtifact ||
		record.ProvenanceLane != ObservationProvenanceArtifactSpan ||
		record.GroundingPolicy != ClaimGroundingHard || record.Unit != "ms" ||
		strings.TrimSpace(record.ID) == "" || strings.TrimSpace(record.Subject) == "" ||
		strings.TrimSpace(record.Object) == "" || strings.TrimSpace(record.SourceRef.Path) == "" ||
		record.Span.LineStart <= 0 || record.Span.LineEnd < record.Span.LineStart ||
		!TraceCausalProjectionWindowPresent(record.Span.StartTs, record.Span.EndTs) {
		return RuntimeWorkRelationRow{}, false
	}
	start, end, windowOK := TraceCausalProjectionSelectedWindowNote(record.RichNotes)
	ms, err := strconv.ParseFloat(record.Value, 64)
	// selected_window is a producer-formatted microsecond receipt. Allow only
	// that fixed formatting half-unit, not an inferred timing relationship.
	if !windowOK || record.Span.StartTs < start-0.000000501 || record.Span.EndTs > end+0.000000501 ||
		err != nil || ms <= 0 || math.IsNaN(ms) || math.IsInf(ms, 0) ||
		math.Abs(ms-(record.Span.EndTs-record.Span.StartTs)*1000) > 0.000501 {
		return RuntimeWorkRelationRow{}, false
	}
	for _, value := range []float64{start, end, record.Span.StartTs, record.Span.EndTs} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return RuntimeWorkRelationRow{}, false
		}
	}
	measurement := RuntimeWorkBusinessMeasurement{
		QueryStartTs: start, QueryEndTs: end,
		StartTs: record.Span.StartTs, EndTs: record.Span.EndTs,
	}
	fullStart, fullEnd, fullWindowOK := TraceCausalProjectionParseWindowValue(traceObservationRichNoteValue(record.RichNotes, TraceNoteKeyActualWindow))
	fullMS, fullErr := strconv.ParseFloat(traceObservationRichNoteValue(record.RichNotes, TraceNoteKeyActualImpactMS), 64)
	// Both notes are producer-formatted: endpoints to 1us and duration to
	// 1us. Accommodate only their combined rounding, never infer a full pair
	// from another observation, a label match, or one surviving note.
	if fullWindowOK && fullErr == nil && fullMS > 0 &&
		!math.IsNaN(fullMS) && !math.IsInf(fullMS, 0) &&
		!math.IsNaN(fullStart) && !math.IsInf(fullStart, 0) && !math.IsNaN(fullEnd) && !math.IsInf(fullEnd, 0) &&
		fullStart <= record.Span.StartTs+0.000000501 && fullEnd >= record.Span.EndTs-0.000000501 &&
		(fullStart < record.Span.StartTs-0.000000501 || fullEnd > record.Span.EndTs+0.000000501) &&
		math.Abs(fullMS-(fullEnd-fullStart)*1000) <= 0.001501 {
		measurement.FullStartTs, measurement.FullEndTs = fullStart, fullEnd
		measurement.FullDurationMS, measurement.FullKnown = fullMS, true
	}
	return RuntimeWorkRelationRow{
		ObservationID: record.ID, WorkLabel: record.Object, Subject: record.Subject,
		MeasuredDurationMS: ms,
		AllowedConclusions: []RuntimeWorkRelationConclusion{RuntimeWorkRelationConclusionRelationUnproven},
		Credential:         "none", Boundary: "work_to_target_relation_unproven",
		businessMeasurement: measurement, businessMeasured: true,
	}, true
}

func runtimeWorkRelationRowFromNode(id string, node TraceCausalProjectionNode) (RuntimeWorkRelationRow, bool) {
	// Value is the native semantic span's selected-window measurement. The
	// projection also carries ranking, intersection and full-pair values;
	// none can stand in for this one, including on legacy replays.
	ms, err := strconv.ParseFloat(node.Value, 64)
	label := strings.TrimSpace(node.SpanName)
	if node.Unit != "ms" || err != nil || !runtimeWorkPositiveMS(ms) || label == "" {
		return RuntimeWorkRelationRow{}, false
	}
	row := RuntimeWorkRelationRow{
		ObservationID: id, WorkLabel: label, Subject: strings.TrimSpace(node.Subject), MeasuredDurationMS: ms,
	}
	measurement := RuntimeWorkSemanticMeasurement{QueryStartTs: node.QueryWindowStartTs, QueryEndTs: node.QueryWindowEndTs}
	if node.FamilyMemberCount > 1 {
		switch node.FamilyFoldCaliber {
		case TraceFamilyFoldSumDisjoint:
		case TraceFamilyFoldIntervalUnion:
			measurement.OverlapDeduplicated = true
		default:
			return RuntimeWorkRelationRow{}, false // unknown ruler is not elapsed time
		}
		row.WorkLabel = node.SemanticClass
		measurement.MemberCount = node.FamilyMemberCount
		if runtimeWorkPositiveMS(node.FamilyMemberMaxMS) && node.FamilyMemberMaxMS <= ms {
			measurement.LongestLabel, measurement.LongestMS = label, node.FamilyMemberMaxMS
		}
	}
	// The actual_* pair is optional and separate. Its enclosing range is
	// not an amount for a family (there can be gaps between its members).
	if measurement.HasQueryWindow() && runtimeWorkPositiveMS(node.ActualImpactMS) && node.ActualImpactMS > ms &&
		TraceCausalProjectionWindowPresent(node.ActualWindowStartTs, node.ActualWindowEndTs) &&
		!math.IsInf(node.ActualWindowEndTs, 0) && TraceCausalProjectionWindowPresent(node.StartTs, node.EndTs) &&
		node.ActualWindowStartTs <= node.StartTs+0.000000501 && node.ActualWindowEndTs >= node.EndTs-0.000000501 {
		envelopeMS := (node.ActualWindowEndTs - node.ActualWindowStartTs) * 1000
		// Producer endpoints and duration each round to 1µs. A single
		// interval's measure must match its range; a union can be smaller.
		const fullPairToleranceMS = 0.001501
		if node.ActualImpactMS <= envelopeMS+fullPairToleranceMS &&
			(measurement.MemberCount > 1 || math.Abs(node.ActualImpactMS-envelopeMS) <= fullPairToleranceMS) {
			measurement.FullDurationMS = node.ActualImpactMS
		}
	}
	row.semanticMeasurement = measurement
	switch strings.TrimSpace(node.OnChainBasis) {
	case TraceCausalOnChainBasisHostWakeupEdgeSpan:
		row.AllowedConclusions = []RuntimeWorkRelationConclusion{
			RuntimeWorkRelationConclusionRelatedCausalityUnproven,
			RuntimeWorkRelationConclusionRelationUnproven,
		}
		row.Credential = "host_direct_wakeup_edge"
		row.Boundary = "work_completion_target_wait_and_frame_causality_unproven"
	case TraceCausalOnChainBasisSemanticChainIntervalRelation:
		row.AllowedConclusions = []RuntimeWorkRelationConclusion{
			RuntimeWorkRelationConclusionRelatedCausalityUnproven,
			RuntimeWorkRelationConclusionRelationUnproven,
		}
		row.Credential = "typed_chain_interval_overlap"
		row.Boundary = "work_completion_target_wait_and_frame_causality_unproven"
	case TraceCausalOnChainBasisSelfDeterministicSpan:
		row.AllowedConclusions = []RuntimeWorkRelationConclusion{
			RuntimeWorkRelationConclusionTargetSelfWorkObserved,
			RuntimeWorkRelationConclusionRelationUnproven,
		}
		row.Credential = "target_self_execution"
		row.Boundary = "frame_or_deadline_causality_unproven"
	default:
		if node.EffectiveImpactPublished && node.EffectiveImpactMS > 0 {
			row.AllowedConclusions = []RuntimeWorkRelationConclusion{
				RuntimeWorkRelationConclusionCausalContributionSupported,
				RuntimeWorkRelationConclusionRelatedCausalityUnproven,
				RuntimeWorkRelationConclusionRelationUnproven,
			}
			row.Credential = "typed_chain_effective_attribution"
			row.Boundary = "bounded_by_typed_chain_evidence"
		} else {
			row.AllowedConclusions = []RuntimeWorkRelationConclusion{
				RuntimeWorkRelationConclusionRelationUnproven,
			}
			row.Credential = "none"
			row.Boundary = "work_to_target_relation_unproven"
		}
	}
	return row, true
}

func runtimeWorkPositiveMS(value float64) bool {
	return value > 0 && !math.IsInf(value, 0) && !math.IsNaN(value)
}

func runtimeWorkRelationConclusionAllowed(got RuntimeWorkRelationConclusion, allowed []RuntimeWorkRelationConclusion) bool {
	for _, candidate := range allowed {
		if got == candidate {
			return true
		}
	}
	return false
}
