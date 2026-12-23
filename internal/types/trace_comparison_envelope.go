package types

import "reflect"

const TraceComparisonOperandsPredicate = "trace_comparison_measurements"

// Comparison operands are input to the comparison catalog, not a second
// publication of a query's rows. Keep the full ledger and its seal intact.
// Only ignore the exact envelope: unknown future fields, even in-process
// evidence, must continue to participate in presentation and completeness.
func (record *ObservationRecord) IsTraceComparisonEnvelope() bool {
	if record == nil || record.Predicate != TraceComparisonOperandsPredicate {
		return false
	}
	r := *record
	if len(r.TraceComparisonMeasurements) == 0 ||
		r.Scope == "" || r.ID != "trace_query:"+r.Scope+"#"+TraceComparisonOperandsPredicate ||
		r.SourceRef.Path == "" || r.SourceRef.QueryScopeID == "" ||
		r.Origin != AnswerEvidenceOriginRuntimeArtifact || !RuntimeObservationProducerIsDeterministicQuery(r.Producer) ||
		r.Role != AnswerAggregateRoleSupportingCoverage ||
		(r.ClaimAuthority != ObservationClaimAuthorityUnknown && r.ClaimAuthority != ObservationClaimAuthorityDirectObservation) ||
		(r.GroundingPolicy != ClaimGroundingUnknown && r.GroundingPolicy != ClaimGroundingSoft) {
		return false
	}
	if r.TraceQueryCallCapacityStamped() {
		if len(r.RichNotes) != 1 || r.traceQueryCallCapacityStampAt != 1 || r.RichNotes[0] != TraceQueryCallCapacityStampNote {
			return false
		}
		r.traceQueryCallCapacityStampAt, r.RichNotes = 0, nil
	}
	r.ID, r.Producer, r.Scope, r.ObservedAt, r.Predicate = "", "", "", "", ""
	r.Origin, r.Role, r.GroundingPolicy, r.ClaimAuthority = "", "", "", ""
	r.SourceRef = ObservationSourceRef{}
	r.TraceComparisonMeasurements, r.SystemSupplement = nil, false
	return reflect.ValueOf(r).IsZero()
}
