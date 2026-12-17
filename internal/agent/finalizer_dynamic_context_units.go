package agent

// dynamicContextUnitID names one registered unit of the finalizer's dynamic
// context. Its value is the unit's diagnostic name: the operator log and the
// dispatch clock's checkpoints print it, so it does not change when the code
// that renders the unit does.
type dynamicContextUnitID string

// dynamicContextUnit is what a unit declares when it registers with the
// builder of the finalizer's dynamic context. The builder decides from these
// properties and never from a unit's name or text.
type dynamicContextUnit struct {
	ID dynamicContextUnitID
	// SecondPass units are only given their position while the first pass
	// runs and are rendered once, in registration order, after it: they are
	// sized against the bytes every first-pass unit already occupies. A
	// dispatch without a byte allocation has nothing to size against and
	// renders them where they stand.
	SecondPass bool
}

// dynamicContextStopReason says why a unit was not built. Cancellation of the
// dispatch is the only reason: neither elapsed time nor size removes a unit.
type dynamicContextStopReason string

const dynamicContextStopCancelled dynamicContextStopReason = "cancelled"

// dynamicContextUnitNotExecuted is one row of the operator's account of a
// construction that stopped.
type dynamicContextUnitNotExecuted struct {
	Unit   dynamicContextUnitID     `json:"unit"`
	Reason dynamicContextStopReason `json:"reason"`
}

var (
	dynamicUnitRetryState                           = dynamicContextUnit{ID: "retry_state"}
	dynamicUnitSavedFrameEvidence                   = dynamicContextUnit{ID: "saved_frame_evidence"}
	dynamicUnitSemanticView                         = dynamicContextUnit{ID: "semantic_view"}
	dynamicUnitBlockContract                        = dynamicContextUnit{ID: "block_contract"}
	dynamicUnitExclusionPolicy                      = dynamicContextUnit{ID: "exclusion_policy"}
	dynamicUnitCandidateRoles                       = dynamicContextUnit{ID: "candidate_roles"}
	dynamicUnitMechanismAnchors                     = dynamicContextUnit{ID: "mechanism_anchors"}
	dynamicUnitCallChainEndpointBoundary            = dynamicContextUnit{ID: "call_chain_endpoint_boundary"}
	dynamicUnitCallChainTargetDiscovery             = dynamicContextUnit{ID: "call_chain_target_discovery"}
	dynamicUnitLocalFactOrder                       = dynamicContextUnit{ID: "local_fact_order"}
	dynamicUnitVisibleAnchorWhitelist               = dynamicContextUnit{ID: "visible_anchor_whitelist"}
	dynamicUnitErrorGranularity                     = dynamicContextUnit{ID: "error_granularity"}
	dynamicUnitDiagramContractResolve               = dynamicContextUnit{ID: "diagram_contract_resolve"}
	dynamicUnitDiagramContractPrompt                = dynamicContextUnit{ID: "diagram_contract_prompt"}
	dynamicUnitDiagramSeeds                         = dynamicContextUnit{ID: "diagram_seeds"}
	dynamicUnitDiagramFirstPassSkeleton             = dynamicContextUnit{ID: "diagram_first_pass_skeleton"}
	dynamicUnitConfigTraceRoleCoverage              = dynamicContextUnit{ID: "config_trace_role_coverage"}
	dynamicUnitCapabilitySurface                    = dynamicContextUnit{ID: "capability_surface"}
	dynamicUnitFacetCoverage                        = dynamicContextUnit{ID: "facet_coverage"}
	dynamicUnitExactResolution                      = dynamicContextUnit{ID: "exact_resolution"}
	dynamicUnitAnswerIntentContract                 = dynamicContextUnit{ID: "answer_intent_contract"}
	dynamicUnitRequestedAnswerDimensions            = dynamicContextUnit{ID: "requested_answer_dimensions"}
	dynamicUnitRequestedDimensionEvidenceOwnership  = dynamicContextUnit{ID: "requested_dimension_evidence_ownership"}
	dynamicUnitCurrentRunStageLaneAuthority         = dynamicContextUnit{ID: "current_run_stage_lane_authority"}
	dynamicUnitCurrentSourceExplanationProfile      = dynamicContextUnit{ID: "current_source_explanation_profile"}
	dynamicUnitClaimBindings                        = dynamicContextUnit{ID: "claim_bindings"}
	dynamicUnitRuntimeTraceDecisionHandoff          = dynamicContextUnit{ID: "runtime_trace_decision_handoff"}
	dynamicUnitRuntimeEnumerationAuthority          = dynamicContextUnit{ID: "runtime_enumeration_authority"}
	dynamicUnitObservationLedger                    = dynamicContextUnit{ID: "observation_ledger", SecondPass: true}
	dynamicUnitCommandMeasurementEvidencePath       = dynamicContextUnit{ID: "command_measurement_evidence_path"}
	dynamicUnitPerfThresholdProvenance              = dynamicContextUnit{ID: "perf_threshold_provenance"}
	dynamicUnitTargetWaitOccurrenceAuthority        = dynamicContextUnit{ID: "target_wait_occurrence_authority"}
	dynamicUnitSourceInventoryHandoff               = dynamicContextUnit{ID: "source_inventory_handoff"}
	dynamicUnitAcceptedClosure                      = dynamicContextUnit{ID: "accepted_closure"}
	dynamicUnitTypedToolHandoff                     = dynamicContextUnit{ID: "typed_tool_handoff"}
	dynamicUnitInvestigationNarrativeHandoff        = dynamicContextUnit{ID: "investigation_narrative_handoff", SecondPass: true}
	dynamicUnitAggregateFacts                       = dynamicContextUnit{ID: "aggregate_facts"}
	dynamicUnitPrincipalMemberSetContract           = dynamicContextUnit{ID: "principal_member_set_contract"}
	dynamicUnitTypedRelationSourceRoles             = dynamicContextUnit{ID: "typed_relation_source_roles"}
	dynamicUnitRelationSurfaceHandoff               = dynamicContextUnit{ID: "relation_surface_handoff"}
	dynamicUnitMechanismRelationAuthority           = dynamicContextUnit{ID: "mechanism_relation_authority"}
	dynamicUnitRuntimeGroundingDisposition          = dynamicContextUnit{ID: "runtime_grounding_disposition"}
	dynamicUnitReferencedArtifactLines              = dynamicContextUnit{ID: "referenced_artifact_lines"}
	dynamicUnitRuntimeTraceAnswerGuidance           = dynamicContextUnit{ID: "runtime_trace_answer_guidance"}
	dynamicUnitCurrentStatusDiagnostic              = dynamicContextUnit{ID: "current_status_diagnostic"}
	dynamicUnitInactiveScopeDisclosure              = dynamicContextUnit{ID: "inactive_scope_disclosure"}
	dynamicUnitSupportPlan                          = dynamicContextUnit{ID: "support_plan"}
	dynamicUnitLogSourceDrift                       = dynamicContextUnit{ID: "log_source_drift"}
	dynamicUnitExternalObservationSeeds             = dynamicContextUnit{ID: "external_observation_seeds"}
	dynamicUnitTypedExplorationEnrichment           = dynamicContextUnit{ID: "typed_exploration_enrichment"}
	dynamicUnitPrincipalAnswerBoundary              = dynamicContextUnit{ID: "principal_answer_boundary"}
	dynamicUnitRuntimeTracePrincipalValueAuthority  = dynamicContextUnit{ID: "runtime_trace_principal_value_authority"}
	dynamicUnitSubmissionChecklist                  = dynamicContextUnit{ID: "submission_checklist"}
	dynamicUnitStepBackbone                         = dynamicContextUnit{ID: "step_backbone"}
	dynamicUnitEnumerationBoundary                  = dynamicContextUnit{ID: "enumeration_boundary"}
	dynamicUnitScalarLookupDiscipline               = dynamicContextUnit{ID: "scalar_lookup_discipline"}
	dynamicUnitEnumerationSlate                     = dynamicContextUnit{ID: "enumeration_slate"}
	dynamicUnitSourceHeaderContexts                 = dynamicContextUnit{ID: "source_header_contexts"}
	dynamicUnitMultiTopicStructure                  = dynamicContextUnit{ID: "multi_topic_structure"}
	dynamicUnitMultiTopicEvidenceOwnership          = dynamicContextUnit{ID: "multi_topic_evidence_ownership"}
	dynamicUnitDiagramStructuralCompositionHandoff  = dynamicContextUnit{ID: "diagram_structural_composition_handoff"}
	dynamicUnitCallChainFinalEvidenceBoundary       = dynamicContextUnit{ID: "call_chain_final_evidence_boundary"}
	dynamicUnitRuntimePerfSampleStatisticalBoundary = dynamicContextUnit{ID: "runtime_perf_sample_statistical_boundary"}
	dynamicUnitRuntimeTargetCPUIdentityBoundary     = dynamicContextUnit{ID: "runtime_target_cpu_identity_boundary"}
	dynamicUnitRuntimeTraceFinalDecisionBoundary    = dynamicContextUnit{ID: "runtime_trace_final_decision_boundary"}
	dynamicUnitRuntimeBoundedFactFinalReaderHandoff = dynamicContextUnit{ID: "runtime_bounded_fact_final_reader_handoff"}
	dynamicUnitRuntimeLogPeerFinalDecisionBoundary  = dynamicContextUnit{ID: "runtime_log_peer_final_decision_boundary"}
)

// answerDocDynamicContextUnits lists every registered unit in the order the
// builder reaches it. A unit a request does not need is still listed: whether
// it applies is decided where it registers.
var answerDocDynamicContextUnits = []dynamicContextUnit{
	dynamicUnitRetryState,
	dynamicUnitSavedFrameEvidence,
	dynamicUnitSemanticView,
	dynamicUnitBlockContract,
	dynamicUnitExclusionPolicy,
	dynamicUnitCandidateRoles,
	dynamicUnitMechanismAnchors,
	dynamicUnitCallChainEndpointBoundary,
	dynamicUnitCallChainTargetDiscovery,
	dynamicUnitLocalFactOrder,
	dynamicUnitVisibleAnchorWhitelist,
	dynamicUnitErrorGranularity,
	dynamicUnitDiagramContractResolve,
	dynamicUnitDiagramContractPrompt,
	dynamicUnitDiagramSeeds,
	dynamicUnitDiagramFirstPassSkeleton,
	dynamicUnitConfigTraceRoleCoverage,
	dynamicUnitCapabilitySurface,
	dynamicUnitFacetCoverage,
	dynamicUnitExactResolution,
	dynamicUnitAnswerIntentContract,
	dynamicUnitRequestedAnswerDimensions,
	dynamicUnitRequestedDimensionEvidenceOwnership,
	dynamicUnitCurrentRunStageLaneAuthority,
	dynamicUnitCurrentSourceExplanationProfile,
	dynamicUnitClaimBindings,
	dynamicUnitRuntimeTraceDecisionHandoff,
	dynamicUnitRuntimeEnumerationAuthority,
	dynamicUnitObservationLedger,
	dynamicUnitCommandMeasurementEvidencePath,
	dynamicUnitPerfThresholdProvenance,
	dynamicUnitTargetWaitOccurrenceAuthority,
	dynamicUnitSourceInventoryHandoff,
	dynamicUnitAcceptedClosure,
	dynamicUnitTypedToolHandoff,
	dynamicUnitInvestigationNarrativeHandoff,
	dynamicUnitAggregateFacts,
	dynamicUnitPrincipalMemberSetContract,
	dynamicUnitTypedRelationSourceRoles,
	dynamicUnitRelationSurfaceHandoff,
	dynamicUnitMechanismRelationAuthority,
	dynamicUnitRuntimeGroundingDisposition,
	dynamicUnitReferencedArtifactLines,
	dynamicUnitRuntimeTraceAnswerGuidance,
	dynamicUnitCurrentStatusDiagnostic,
	dynamicUnitInactiveScopeDisclosure,
	dynamicUnitSupportPlan,
	dynamicUnitLogSourceDrift,
	dynamicUnitExternalObservationSeeds,
	dynamicUnitTypedExplorationEnrichment,
	dynamicUnitPrincipalAnswerBoundary,
	dynamicUnitRuntimeTracePrincipalValueAuthority,
	dynamicUnitSubmissionChecklist,
	dynamicUnitStepBackbone,
	dynamicUnitEnumerationBoundary,
	dynamicUnitScalarLookupDiscipline,
	dynamicUnitEnumerationSlate,
	dynamicUnitSourceHeaderContexts,
	dynamicUnitMultiTopicStructure,
	dynamicUnitMultiTopicEvidenceOwnership,
	dynamicUnitDiagramStructuralCompositionHandoff,
	dynamicUnitCallChainFinalEvidenceBoundary,
	dynamicUnitRuntimePerfSampleStatisticalBoundary,
	dynamicUnitRuntimeTargetCPUIdentityBoundary,
	dynamicUnitRuntimeTraceFinalDecisionBoundary,
	dynamicUnitRuntimeBoundedFactFinalReaderHandoff,
	dynamicUnitRuntimeLogPeerFinalDecisionBoundary,
}

// dynamicContextUnitPosition is the unit's place in the registration order. A
// unit the table does not list comes after every listed one.
func dynamicContextUnitPosition(unit dynamicContextUnit) int {
	for i, registered := range answerDocDynamicContextUnits {
		if registered.ID == unit.ID {
			return i
		}
	}
	return len(answerDocDynamicContextUnits)
}

// dynamicContextUnitsRegisteredAfter lists the units the builder registers
// after the given one.
func dynamicContextUnitsRegisteredAfter(unit dynamicContextUnit) []dynamicContextUnit {
	if position := dynamicContextUnitPosition(unit); position < len(answerDocDynamicContextUnits) {
		return answerDocDynamicContextUnits[position+1:]
	}
	return nil
}
