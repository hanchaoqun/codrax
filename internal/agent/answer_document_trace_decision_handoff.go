package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tracefence"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// renderAnswerDocTraceDecisionHandoff gives the answer-writing model a compact,
// high-salience view of the same typed projection that is materialized after
// finalize. The system owns the measurements and causal ceiling; the model
// still owns diagnosis, prioritization, and user-facing conclusions.
//
// This is deliberately prompt-only. It neither creates an AnswerBlock nor
// inspects/replaces model prose, and no answer hard gate consumes it.
func renderAnswerDocTraceDecisionHandoff(ctx *types.AgentContext) string {
	return renderAnswerDocTraceDecisionHandoffProjection(ctx, false, nil, nil).expanded
}

// A row is addressable only inside its own projection, after the occupancy
// axis has actually printed it. Namesake subjects or equal durations alone
// do not authorize a reference in the attribution axis or final constraints.
type frameDecisionRows map[int][]types.TraceCausalProjectionNode

func (rows frameDecisionRows) reference(projection int, node types.TraceCausalProjectionNode) string {
	if node.EvidenceID == "" {
		return ""
	}
	for i, actual := range rows[projection] {
		if actual.EvidenceID == node.EvidenceID && reflect.DeepEqual(actual, node) {
			return fmt.Sprintf("A%d.%d", projection+1, i+1)
		}
	}
	return ""
}

func renderAnswerDocTraceDecisionHandoffProjection(ctx *types.AgentContext, allowCompact bool, rows frameDecisionRows, review *frameEvidenceReview) finalizerTextProjection {
	if ctx == nil {
		return finalizerTextProjection{}
	}
	findingContract := renderTraceFindingContractProjection(ctx, allowCompact)
	authority := answerDocRuntimeTraceGuidanceView(ctx)
	authority.identity = ctx.AnswerRequestIdentity
	authority.frameRows = rows
	authority.frameReview = review
	// A generic runtime/log observation ledger can compile an empty projection
	// partition. Only an actual typed trace source may activate this trace-only
	// synthesis handoff; raw request or artifact prose never participates.
	if !authority.RuntimeTrace {
		return findingContract
	}
	ledger := answerDocObservationLedger(ctx)
	set := answerDocTraceProjections(ctx, ledger)
	var requestModel *types.RequestModel
	if ctx.AnalysisIR != nil {
		requestModel = &ctx.AnalysisIR.RequestModel
	}
	// Reuse the exact publication authority consumed by the post-finalize
	// projection materializer. A bounded fact request must not be widened into
	// causal synthesis merely because exploration happened to collect a causal
	// row; explicit typed windows and causal/relation scopes remain authorized.
	if !types.RuntimeTraceReportMaterializationAllowed(requestModel, set) {
		return prependTraceDecisionContext(renderAnswerDocBoundedSemanticFacts(ctx, ledger), findingContract)
	}
	var claims []types.AnswerRelationClaim
	if ctx.Mutable != nil {
		claims = ctx.Mutable.StableInvestigationRelationClaims()
	}
	handoff := renderAnswerDocTraceDecisionHandoffSetWithAggregateFacts(
		set, authority, traceDecisionTypedAggregateFacts(ledger.Records), ledger.Records, claims,
	)
	return prependTraceDecisionContext(handoff, findingContract)
}

func prependTraceDecisionContext(prefix string, finding finalizerTextProjection) finalizerTextProjection {
	finding.expanded = strings.TrimSpace(prefix + finding.expanded)
	if finding.compact != "" {
		finding.compact = strings.TrimSpace(prefix + finding.compact)
	}
	return finding
}

func renderAnswerDocTraceDecisionHandoffSet(set types.TraceCausalProjectionSet, authority runtimeTraceGuidanceView, acceptedClaims ...[]types.AnswerRelationClaim) string {
	return renderAnswerDocTraceDecisionHandoffSetWithAggregateFacts(set, authority, nil, nil, acceptedClaims...)
}

func renderAnswerDocTraceDecisionHandoffSetWithAggregateFacts(set types.TraceCausalProjectionSet, authority runtimeTraceGuidanceView, aggregateFacts []traceDecisionAggregateFact, records []types.ObservationRecord, acceptedClaims ...[]types.AnswerRelationClaim) string {
	if len(set.Projections) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Trace Decision Inputs (Model Owns The Conclusion)\n\n")
	if authority.frameReview != nil {
		// The final boundary in this same request owns the axis, ceiling,
		// partition and relation rules. Do not teach them twice.
		b.WriteString("- Audit the accepted investigation against the measurements below. Resolve conflicts from the evidence. Own the conclusion and first validation step. Apply the Final Trace Decision Boundary. Keep control fields out of reader prose. Compare actual occupancy and modeled potential only where present. A state partition closes no causal gap. Sum only an explicitly authorized partition. same_observation=A1.1 inherits that exact axis A row, scope and constraints. Keep original IDs for receipts.\n")
	} else {
		b.WriteString("- The deterministic system owns only the typed measurements, rank seats, wakeup paths, and evidence boundary below. You own the diagnosis and final recommendation. Do not present this handoff as a system-authored conclusion and do not merely repeat the rows.\n")
		b.WriteString("- " + tracefence.OptimizationMeaningEN + "\n")
		b.WriteString("- " + types.AnswerControlMetadataVisibilityGuide + " This applies to every machine-facing Trace token below, including coverage/status, role, lane, caliber, authority, and candidate enums; keep the typed field in the tool payload when required, but use only its reader-language meaning in the visible answer.\n")
		hasActual, hasEliminable := traceDecisionAxesPresent(set)
		if authority.frameRows != nil && hasActual {
			b.WriteString("- same_observation=A1.1 refers to that axis A row with its source, measurement, scope and overlap constraints. Use the original evidence IDs in receipts.\n")
		}
		switch {
		case hasActual && hasEliminable:
			b.WriteString("- Write a concise synthesis before the detailed evidence. Compare the two distinct decision axes that are actually available (this distinction is not a claim of physical independence): (A) actual time occupancy / critical-path observations, including measured waiting and high-cost work that current formulas do not price, to identify new investigation or optimization directions; and (B) existing-rule modeled potential, to prioritize already-priced repairs. Explain why the leading direction matters and what to verify or change first.\n")
			b.WriteString("- Exhaustive-decomposition ceiling: describe a target wait, selected window, or elected path duration as fully explained/composed by listed Axis B seats only when one exact typed additive carrier publishes that same subtotal. Otherwise keep the Axis A occupancy/path duration and each Axis B seat separate; describe remaining on-chain occupancy as unpriced or unresolved instead of treating the arithmetic remainder as zero. Do not compute a residual by adding or subtracting overlapping rows unless a typed partition authorizes that arithmetic.\n")
		case hasActual:
			b.WriteString("- Write a concise synthesis of the available actual time occupancy / critical-path observations and the next investigation or optimization direction. No positive existing-rule modeled-potential seat is available here; do not invent one.\n")
		case hasEliminable:
			b.WriteString("- Write a concise synthesis of the available existing-rule modeled-potential seats and the first repair to validate. No separately bound typed actual-occupancy candidate is available here; do not invent one.\n")
		default:
			b.WriteString("- Synthesize only the available target-state, wakeup-path, and evidence-boundary inputs. Do not invent an occupancy or eliminable ranking that is absent below.\n")
		}
		b.WriteString("- Do not add values across arbitrary rows, fix directions, wall-clock and cpu·ms, or overlapping seats. Addition is authorized only by an exact typed additive carrier, such as the target's closed engine-state partition or a same-source disjoint bipartition with its published subtotal. Mutually exclusive partition members may be added to reconstruct that exact partition total; do not misstate mutual exclusion as general non-additivity. A high occupancy is not automatically eliminable; a high eliminable estimate is not automatically proven causality.\n")
		b.WriteString("- relation_authority=`typed_pair_only`: different state names, metric families, fix directions, rows, or threads do not by themselves prove independence, containment, overlap, mutual exclusion, or additivity. State one of those pairwise relations only from an exact typed relation/fold carrier or the target's closed engine-state partition. When a pair has no such carrier, say its physical relationship is unresolved and that cross-row addition is not authorized; do not upgrade missing relation evidence into the stronger physical claim that the rows are independent or intrinsically non-additive.\n")
		b.WriteString("- compact_unknowns: evidence_absence_implication=`unknown_not_false`; target_direct_blocking_not_established_does_not_prove_no_external_blocking=`true`; cross_direction_physical_relation=`unresolved_unless_an_exact_pair_row_says_otherwise`; absent_overlap_record_proves_independence=`false`; cause_decomposition_status=`not_closed_by_state_partition_or_ranked_seat_roster`; exhaustive_cause_wording=`requires_one_exact_typed_additive_cause_partition`. Keep separately published values separate and useful, but do not turn an unestablished typed mechanism into a claim that the mechanism is physically absent, summarize an unknown relation as independent/no-overlap, or summarize the listed mechanisms as all causes.\n")
	}
	traceDecisionWriteRepairDirectionAuthorityWithIdentity(&b, set, authority.identity)
	traceDecisionWriteRelationClaimHandoff(&b, set, acceptedClaims)
	if authority.frameReview == nil && authority.CausalUnproven && authority.CurrentCausalCeiling == types.TraceCausalClaimBoundedWindow {
		b.WriteString("- Causal evidence boundary: the selected evidence supports at most a bounded-window candidate or first validation direction; do not promote it to a proven cause.\n")
	}
	if authority.frameReview == nil && authority.FrameEvidenceStatus != "" {
		b.WriteString(renderTraceFrameEvidenceStatusSemantics(authority.FrameEvidenceStatus))
	}
	if traceDecisionHasPreWakeupDependency(set) {
		b.WriteString("- phase_semantics: `pre_wakeup_dependency` is an upstream on-chain dependency observation overlapping the downstream consumer's pre-wakeup interval. The row's typed state or semantic span, not this phase, distinguishes waiting, running, or semantic work; unclassified rows remain unspecified. This phase by itself does not prove a consumer wait, completion dependency, or direct blocking. Use direct-blocker or completion-dependency wording only when a separate typed holder/waiter or blocking relation provides that authority. This seat owns no post-wakeup runnable/dispatch delay; attribute that delay only from the consumer's own typed runnable interval plus same-CPU scheduler ordering.\n")
		b.WriteString("- A typed `priority_inversion_candidate` on that phase prices the dependency's own proven-lower runnable/running supply before the downstream wake. The candidate flag alone proves neither a lock holder/waiter relation nor post-wakeup preemption; treat PI-mutex or RT-promotion changes as validation directions unless separate typed evidence proves the corresponding mechanism.\n")
	}
	if traceDecisionHasEvidenceBoundary(set) {
		b.WriteString("- evidence_boundary_semantics: `missing_wakeup` means the selected trace/query window contains no matching `sched_wakeup` row for a measured sleep interval. Preserve the interval as a target-state symptom and a chain-drill coverage boundary; it does not prove that a physical wakeup was absent, does not identify a blocker, and owns no positive causal/eliminable amount. Window boundaries, event coverage/loss, or an unrepresented wake source remain possible until separately typed evidence resolves them.\n")
		b.WriteString("- A `trace_gap` has its own typed criterion: `no_sched_data` means no scheduler intervals in the producer's aligned scope; `no_eligible_wait` means scheduler intervals exist but none meets that query's minimum-duration floor. Neither means missing wakeup/completion events or unknown thread identity. An unspecified gap stays unspecified. A gap limits only its named evidence domain and scope: retain independently proved completion identities, wakeup edges, and measurements; it neither revokes them nor proves a blocker. Source query coordinates are navigation, not the missing aligned-scope bounds.\n")
	}
	if traceDecisionHasAccountOrRoleRelations(set) {
		b.WriteString("- typed_relation_semantics: consume each row's exact relation fields before comparing values. A `row_state_breakdown` describes only that observation's own state accounting; it does not establish containment, overlap, or identity with another row. `physical_overlap` rows share measured wall clock and are not additive. `resource_completion_closure` connects a completion path to an anchored wait but does not make the completion thread a resource holder. `sched_blocked_reason.caller` is a kernel-reported wait call-site/symbol, not a resource or lock owner; holder language requires a separate typed holder relation.\n")
		if traceDecisionHasOmittedOverlaps(set) {
			// HMC378 L8: taught only where a row carries the count, so a
			// request without one keeps its bytes.
			b.WriteString("- `physical_overlap_omitted` is the number of further physical overlaps of that row that this request does not list; like the listed ones they share measured wall clock with the row and are not additive.\n")
		}
	}
	b.WriteString("- Input provenance: the projection compiler merges accepted exploration observations with deterministic system-supplement observations when present; each candidate below preserves its own source lane.\n\n")
	traceDecisionWriteTypedAggregateFactsWithIdentity(&b, aggregateFacts, authority.identity)

	for index, projection := range set.Projections {
		label := strings.TrimSpace(projection.ArtifactLabel)
		if label == "" {
			label = fmt.Sprintf("trace-%d", index+1)
		}
		partners := traceDecisionOverlapPartnerIndex(projection)
		fmt.Fprintf(&b, "### Decision input: `%s`\n\n", label)
		if types.TraceCausalProjectionWindowPresent(projection.WindowStartTs, projection.WindowEndTs) {
			fmt.Fprintf(&b, "- selected_window=`%.6f..%.6f`; window_ms=%.3f\n",
				projection.WindowStartTs, projection.WindowEndTs, projection.WindowDurationMS())
		}
		if account := projection.TargetStateAccount; account != nil && strings.TrimSpace(account.Subject) != "" && account.TotalMS > 0 {
			fmt.Fprintf(&b, "- target_state_symptom: subject=`%s`; running=%.3fms; runnable=%.3fms; sleep=%.3fms; d_state=%.3fms; io_wait=%.3fms; total=%.3fms; partition_relation=`mutually_exclusive_and_additive_to_total`; partition_addition_authority=`these_five_members_only`. This describes what the target experienced, not the upstream cause or recoverable amount.\n",
				account.Subject, account.RunningMS, account.RunnableMS, account.SleepMS,
				account.DStateMS, account.IOWaitMS, account.TotalMS)
			b.WriteString("  - sleep_cause_authority=`not_provided_by_target_state_account`; zero_d_state_or_iowait_does_not_classify_sleep_reason=`true`. The state partition alone cannot classify S-sleep as normal frame pacing, lock/condition waiting, IPC, timer/event waiting, or another cause; use a typed blocking, wakeup, span, or frame relation before assigning that mechanism.\n")
			b.WriteString("- selected_window_value_authority: when describing the target's state or duration inside `selected_window`, copy the typed `target_state_symptom` values above. Whole-attachment extent, a switch-in after the selected-window end, and pre-triage navigation hypotheses are different calibers and must not replace this selected-window value. This is reasoning guidance only; you still own the conclusion and wording.\n")
		}
		traceDecisionWriteSelfRunnableTwoRulerFacts(&b, projection.SelfRunnableTwoRulerAccountings)
		if len(projection.WakeupPath) > 0 {
			fmt.Fprintf(&b, "- Confirmed wakeup dependency path: `%s`. Use it to connect observations, but do not claim a stronger causal mechanism than the evidence below establishes.\n",
				strings.Join(projection.WakeupPath, " -> "))
			b.WriteString("  - Reader meaning: an edge `A -> B` proves the recorded wakeup/dependency relation carried by that path. By itself it does not prove that B synchronously blocked waiting for A, that A held B's lock/resource, or that every hop formed one continuously blocking call chain. Use stronger blocked-wait/holder wording only when a separate typed blocking or holder relation provides that authority.\n")
		}
		for _, node := range traceDecisionEvidenceBoundaries(projection, 8) {
			traceDecisionWriteEvidenceBoundary(&b, node)
		}

		actual := traceDecisionActualOccupancyCandidates(projection, 8)
		if len(actual) > 0 || len(projection.BusinessSpanMentions) > 0 {
			b.WriteString("- axis_A_actual_occupancy_candidates (not a conclusion; keep each measured duration with its own scope, not the enclosing selected window or a single occurrence):\n")
			if authority.frameRows != nil {
				authority.frameRows[index] = actual
			}
			for i, node := range actual {
				b.WriteString("  - ")
				if authority.frameRows != nil && node.EvidenceID != "" {
					fmt.Fprintf(&b, "A%d.%d: ", index+1, i+1)
				}
				fmt.Fprintf(&b, "subject=`%s`; kind=`%s`; ", strings.TrimSpace(node.Subject), traceDecisionNodeKind(node))
				measured, measuredOK := traceFinalMeasuredStateOccupancy(node)
				if measuredOK {
					traceDecisionWriteMeasuredDuration(&b, node, measured, records)
				} else {
					b.WriteString("state_occupancy=`unavailable`; priced_impact_is_not_state_occupancy=`true`")
				}
				if node.CumulativeImpactMS > 0 && (!measuredOK || node.CumulativeImpactMS != measured) {
					fmt.Fprintf(&b, "; chain_total=%.3fms", node.CumulativeImpactMS)
				}
				if count, maxMS := traceDecisionNodeMultiplicity(node); count > 1 {
					if family := types.FormatTraceFamilyMeasurement(node.FamilyMemberCount, node.FamilyMemberMaxMS, node.FamilyFoldCaliber, "en"); family != "" {
						fmt.Fprintf(&b, "; %s", family)
					} else {
						fmt.Fprintf(&b, "; occurrences=%d; member_max=%.3fms", count, maxMS)
					}
				}
				if node.LineStart > 0 {
					fmt.Fprintf(&b, "; lines=%d..%d", node.LineStart, maxInt(node.LineStart, node.LineEnd))
				}
				fmt.Fprintf(&b, "; source_lane=`%s`", traceDecisionNodeSourceLane(node))
				traceDecisionWriteNodeIdentity(&b, node)
				traceDecisionWritePhase(&b, node)
				traceDecisionWriteNodeRelations(&b, partners, node)
				b.WriteString("\n")
			}
			business := traceDecisionBusinessSpanCandidates(projection.BusinessSpanMentions, 5)
			for _, span := range business {
				fmt.Fprintf(&b, "  - subject=`%s`; kind=`business_span_family`; span=`%s`; total=%.3fms; occurrences=%d; member_max=%.3fms%s; lines=%d..%d; basis=`%s`; source_lane=`projection_side_channel`\n",
					span.Subject, span.Name, span.TotalMS, span.Count, span.MaxMS, traceDecisionBusinessSpanAccount(span),
					span.StartLine, maxInt(span.StartLine, span.EndLine), span.Basis)
			}
		}
		traceDecisionWriteSemanticInventoryLanesForReview(&b, projection, authority.frameReview)

		seats := traceDecisionEliminableSeats(projection, 8)
		if len(seats) > 0 {
			b.WriteString("- axis_B_existing_rule_eliminable (ordered typed seats; cross_row_additivity=`not_authorized_without_exact_pair_carrier`):\n")
			for _, node := range seats {
				ref := authority.frameRows.reference(index, node)
				if ref != "" {
					fmt.Fprintf(&b, "  - rank=#%d; same_observation=%s; kind=`%s`; effective_attribution=%.3fms", node.Rank, ref, traceDecisionEliminableSeatKind(node), node.EffectiveImpactMS)
				} else {
					fmt.Fprintf(&b, "  - rank=#%d; subject=`%s`; kind=`%s`; effective_attribution=%.3fms",
						node.Rank, strings.TrimSpace(node.Subject), traceDecisionEliminableSeatKind(node), node.EffectiveImpactMS)
				}
				if family := types.FormatTraceFamilyMeasurement(node.FamilyMemberCount, node.FamilyMemberMaxMS, node.FamilyFoldCaliber, "en"); family != "" {
					fmt.Fprintf(&b, "; %s", family)
				}
				if relationRef := types.TraceAnswerRelationMemberRef(node); relationRef != "" {
					fmt.Fprintf(&b, "; relation_member_ref=`%s`", relationRef)
				}
				traceDecisionWriteModelFacingDirection(&b, node)
				if measured, ok := traceFinalMeasuredStateOccupancy(node); ref == "" && ok && measured != node.EffectiveImpactMS {
					b.WriteString("; ")
					traceDecisionWriteMeasuredDuration(&b, node, measured, records)
				} else if !ok && node.ImpactMS > 0 && node.ImpactMS != node.EffectiveImpactMS && node.Unit != types.TraceObservationUnitCompositeScore {
					fmt.Fprintf(&b, "; projected_row_impact=%.3fms", node.ImpactMS)
				}
				if ref == "" {
					fmt.Fprintf(&b, "; source_lane=`%s`", traceDecisionNodeSourceLane(node))
					traceDecisionWriteNodeIdentity(&b, node)
					traceDecisionWritePhase(&b, node)
				}
				traceDecisionWritePriorityCandidateClaimEnvelope(&b, node)
				if ref == "" {
					traceDecisionWriteNodeRelations(&b, partners, node)
				}
				b.WriteString("\n")
			}
		}
		contextRows := traceDecisionNonCausalContextRows(projection, 6)
		if len(contextRows) > 0 {
			b.WriteString("- contextual_noncausal_rows (these typed rows may constrain absence claims, but they are not target-causal proof and are not additive to either decision axis):\n")
			for _, row := range contextRows {
				node := row.node
				subject := strings.TrimSpace(node.Subject)
				if node.IsAggregateMetric() && !types.TraceCausalProjectionKnownSubject(subject) {
					subject = traceDecisionNodeKind(node)
				}
				valueText, readerCalibration := traceDecisionContextValuePresentation(node)
				fmt.Fprintf(&b, "  - lane=`%s`; subject=`%s`; kind=`%s`; value=%s; reader_calibration=`%s`; target_causal_authority=`not_provided`; cross_axis_addition=`forbidden`; source_lane=`%s`",
					row.lane, subject, traceDecisionNodeKind(node), valueText,
					readerCalibration, traceDecisionNodeSourceLane(node))
				traceDecisionWriteNodeIdentity(&b, node)
				traceDecisionWriteNodeRelations(&b, partners, node)
				b.WriteString("\n")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// traceDecisionWriteRepairDirectionAuthority is the compact, single-source
// interpretation of the detailed Axis-B roster. It gives the model the exact
// value role needed for a repair-direction answer without asking it to infer
// arithmetic or physical relations from a long list of seats. This is typed
// prompt context only: it does not inspect prose, reject an answer, or
// materialize a conclusion.
func traceDecisionWriteRepairDirectionAuthority(b *strings.Builder, set types.TraceCausalProjectionSet) {
	traceDecisionWriteRepairDirectionAuthorityWithIdentity(b, set, nil)
}

func traceDecisionWriteRepairDirectionAuthorityWithIdentity(b *strings.Builder, set types.TraceCausalProjectionSet, request *types.AnswerRequestIdentity) {
	if b == nil {
		return
	}
	for projectionIndex, projection := range set.Projections {
		groups := traceRankDisplayModelFacingDirectionGroups(projection, traceDecisionEliminableSeats(projection, 0))
		if len(groups) == 0 {
			continue
		}
		sections := tool.TraceAnswerDecisionDirectionSections(projection)
		label := strings.TrimSpace(projection.ArtifactLabel)
		if label == "" {
			label = fmt.Sprintf("trace-%d", projectionIndex+1)
		}
		fmt.Fprintf(b, "- repair_direction_authority: artifact=`%s`; value_role=`exact_typed_direction_subtotal_when_published_else_single_leader`; joint_total_authority=`not_provided`; unlisted_pair_physical_relation=`unresolved`; direction_independence_authority=`not_provided`; direction_overlap_authority=`exact_physical_overlap_rows_only`; instruction=`do_not_sum_across_directions_or_unlisted_members`. Leaders are local to one complete query board; missing board identity permits only an individual seat, not a direction leader.\n", traceDecisionPromptScalar(label))
		b.WriteString(traceDirectionInventory(projection, projectionIndex, label, request))
		emitted := len(groups)
		if emitted > 8 {
			emitted = 8
		}
		for _, group := range groups[:emitted] {
			leader := traceRankDirectionGroupLeader(group)
			section, sectionOK := traceRankDisplayModelFacingDirectionSection(projection, sections, group, leader)
			if sectionOK && section.Leader.Rank > 0 {
				leader = section.Leader
			}
			role := "leader"
			if !group.identity.Complete {
				role = "seat"
			}
			fmt.Fprintf(b, "  - %s=`%s`; member_count=%d; %s_rank=#%d; %s_subject=`%s`; %s_value=%.3fms",
				group.key, traceDecisionPromptScalar(group.value), len(group.members), role, leader.Rank,
				role, traceDecisionPromptScalar(leader.Subject), role, leader.EffectiveImpactMS)
			traceRankWriteDirectionDomainWithIdentity(b, group.identity, request)
			b.WriteString("; subtotal_binding_scope=`model_facing_subgroup`")
			switch {
			case sectionOK && section.Arithmetic == types.TraceAnswerDirectionArithmeticSubtotal:
				fmt.Fprintf(b, "; same_direction_subtotal_authority=`typed_pairwise_disjoint_section`; published_direction_value=`exact_subtotal`; direction_subtotal=%.3fms; subtotal_member_count=%d",
					section.SubtotalMS, len(section.Members))
				if len(section.MemberRefs) == len(section.Members) {
					fmt.Fprintf(b, "; subtotal_member_refs=`%s`", strings.Join(section.MemberRefs, ","))
				}
			case sectionOK && section.Arithmetic == types.TraceAnswerDirectionArithmeticOverlap:
				b.WriteString("; same_direction_subtotal_authority=`forbidden_by_typed_overlap`; published_direction_value=`leader_only`")
				b.WriteString("; " + types.TraceDirectionEnvelopeOverlapTeaching)
			case !group.identity.Complete:
				b.WriteString("; same_direction_subtotal_authority=`not_provided`; published_direction_value=`individual_seat`; board_leader_authority=`unavailable_without_complete_identity`")
			default:
				b.WriteString("; same_direction_subtotal_authority=`not_provided`; published_direction_value=`leader_only`")
			}
			switch {
			case types.TracePriorityMechanismQualifier(leader) == types.TraceMechanismSameCPURunnableOverlapCandidate:
				b.WriteString("; mechanism boundary: the leader prices measured same-CPU ready/run overlap only, not a lock or the whole wait")
			case traceDecisionNodeIsPriorityInversionCandidate(leader):
				b.WriteString("; mechanism_boundary=`lower_priority_dependency_supply_only`; lock_holder_or_priority_inheritance_need=`unproven_without_typed_relation`")
			case strings.TrimSpace(leader.FixDirection) == "frequency_thermal":
				b.WriteString("; mechanism_boundary=`compute_supply_opportunity`; compute_supply_value_role=`frequency_relative_headroom_against_published_ideal_basis`; compute_supply_value_proves_lower_frequency_cause=`false`; compute_supply_value_proves_governance_binding=`false`; policy_ceiling_proves_thermal_throttling_or_actual_binding=`false`")
			case strings.TrimSpace(leader.FixDirection) == "io_dependency":
				b.WriteString("; mechanism_boundary=`typed_io_or_kernel_wait_seat`; kernel_callsite_proves_resource_or_holder=`false`")
			}
			b.WriteString("\n")
		}
		if omitted := len(groups) - emitted; omitted > 0 {
			fmt.Fprintf(b, "  - repair_direction_groups_omitted=%d; total=%d; emitted=%d; omitted seats remain in the typed population.\n", omitted, len(groups), emitted)
		}
	}
}

// traceDecisionRepairDirectionRelation is one compact reasoning relation made
// only from typed projection carriers. It is deliberately prompt-only: the
// model remains responsible for deciding what the relation means for the
// customer's workload and for writing the conclusion.
type traceDecisionRepairDirectionRelation struct {
	scope      string
	directionA string
	directionB string
	memberRefs []string
	physical   string
	addition   string
	valueMS    float64
	valueRole  string
	reasoning  string
}

// traceDecisionRepairDirectionRelations compacts the two exact relationship
// carriers that are otherwise easy to miss in a long Trace handoff:
//   - a same-direction section whose shared arithmetic predicate proved every
//     published member pair disjoint and minted the exact subtotal; and
//   - a reciprocal cross-direction overlap whose two ranked seats resolve by
//     exact board, subject, line envelope and direction identity.
//
// Missing, one-sided, ambiguous, cross-board, or stale carriers mint no row.
// No request text, model prose, similarity or label heuristic participates.
func traceDecisionRepairDirectionRelations(projection types.TraceCausalProjection) []traceDecisionRepairDirectionRelation {
	var out []traceDecisionRepairDirectionRelation
	for _, section := range tool.TraceAnswerDecisionDirectionSections(projection) {
		if section.Arithmetic != types.TraceAnswerDirectionArithmeticSubtotal ||
			section.SubtotalMS <= 0 || len(section.MemberRefs) < 2 ||
			len(section.MemberRefs) != len(section.Members) {
			continue
		}
		out = append(out, traceDecisionRepairDirectionRelation{
			scope:      "same_direction",
			directionA: strings.TrimSpace(section.Direction),
			memberRefs: append([]string(nil), section.MemberRefs...),
			physical:   types.AnswerPhysicalRelationMutuallyExclusive,
			addition:   types.AnswerRelationAdditionAuthorized,
			valueMS:    section.SubtotalMS,
			valueRole:  "published_direction_subtotal",
			reasoning:  "separate_nonoverlapping_contributions_not_overlap_or_competition",
		})
	}

	seats := traceDecisionEliminableSeats(projection, 0)
	type overlapCandidate struct {
		left, right types.TraceCausalProjectionNode
		overlapMS   float64
	}
	var overlaps []overlapCandidate
	seenPairs := map[string]bool{}
	for _, left := range seats {
		leftRef := types.TraceAnswerRelationMemberRef(left)
		if leftRef == "" || strings.TrimSpace(left.FixDirection) == "" {
			continue
		}
		for _, wire := range left.CrossDirectionOverlaps {
			if wire.OverlapMS <= 0 || wire.LineStart <= 0 || wire.LineEnd < wire.LineStart {
				continue
			}
			var partner *types.TraceCausalProjectionNode
			for index := range seats {
				candidate := seats[index]
				if traceDecisionNodeIdentity(candidate) == traceDecisionNodeIdentity(left) ||
					candidate.LineStart != wire.LineStart || candidate.LineEnd != wire.LineEnd ||
					!strings.EqualFold(strings.TrimSpace(candidate.Subject), strings.TrimSpace(left.Subject)) ||
					strings.TrimSpace(candidate.FixDirection) != strings.TrimSpace(wire.Direction) ||
					!traceDecisionSameRankBoard(left, candidate) ||
					types.TraceAnswerRelationMemberRef(candidate) == "" {
					continue
				}
				if partner != nil {
					partner = nil // exact typed identity is ambiguous: fail closed
					break
				}
				copy := candidate
				partner = &copy
			}
			if partner == nil || strings.TrimSpace(partner.FixDirection) == strings.TrimSpace(left.FixDirection) {
				continue
			}
			// HMC378 L8 (R-378-8 ③): one relation per row pair, valued by the
			// pair's total from the helper the reader's mutual sentences read
			// too (parts of different support bases are one pair). A pair
			// whose sides disagree, or twins on one envelope, keep the
			// per-entry reciprocity below.
			overlapMS, totalOK := types.TraceCausalProjectionCrossDirectionPairOverlap(left, *partner)
			if !totalOK {
				if !traceDecisionHasReciprocalDirectionOverlap(*partner, left, wire.OverlapMS) {
					continue
				}
				overlapMS = wire.OverlapMS
			}
			rightRef := types.TraceAnswerRelationMemberRef(*partner)
			pairKey := leftRef + "\x00" + rightRef
			if rightRef < leftRef {
				pairKey = rightRef + "\x00" + leftRef
			}
			if seenPairs[pairKey] {
				continue
			}
			seenPairs[pairKey] = true
			overlaps = append(overlaps, overlapCandidate{left: left, right: *partner, overlapMS: overlapMS})
		}
	}
	sort.SliceStable(overlaps, func(i, j int) bool {
		if overlaps[i].left.Rank != overlaps[j].left.Rank {
			return overlaps[i].left.Rank < overlaps[j].left.Rank
		}
		return overlaps[i].right.Rank < overlaps[j].right.Rank
	})
	for _, overlap := range overlaps {
		leftRef := types.TraceAnswerRelationMemberRef(overlap.left)
		rightRef := types.TraceAnswerRelationMemberRef(overlap.right)
		out = append(out, traceDecisionRepairDirectionRelation{
			scope:      "cross_direction",
			directionA: strings.TrimSpace(overlap.left.FixDirection),
			directionB: strings.TrimSpace(overlap.right.FixDirection),
			memberRefs: []string{leftRef, rightRef},
			physical:   types.AnswerPhysicalRelationOverlap,
			addition:   types.AnswerRelationAdditionForbidden,
			valueMS:    overlap.overlapMS,
			valueRole:  "measured_physical_overlap",
			reasoning:  "shared_physical_time_only_at_the_published_overlap",
		})
	}
	return out
}

func traceDecisionSameRankBoard(left, right types.TraceCausalProjectionNode) bool {
	leftStart, leftEnd, leftOK := traceDecisionNodeQueryWindow(left)
	rightStart, rightEnd, rightOK := traceDecisionNodeQueryWindow(right)
	if !leftOK || !rightOK || !traceDecisionSameWindow(leftStart, leftEnd, rightStart, rightEnd) {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(left.RankBoardTarget), strings.TrimSpace(right.RankBoardTarget)) &&
		strings.TrimSpace(left.RankBoardParamsFingerprint) == strings.TrimSpace(right.RankBoardParamsFingerprint)
}

func traceDecisionHasReciprocalDirectionOverlap(from, to types.TraceCausalProjectionNode, overlapMS float64) bool {
	for _, wire := range from.CrossDirectionOverlaps {
		if wire.LineStart == to.LineStart && wire.LineEnd == to.LineEnd &&
			strings.TrimSpace(wire.Direction) == strings.TrimSpace(to.FixDirection) &&
			math.Abs(wire.OverlapMS-overlapMS) <= 0.0005 {
			return true
		}
	}
	return false
}

// Both callers compile the same ordered projection set from the dispatch ledger.
func traceDirectionInventory(projection types.TraceCausalProjection, index int, label string, request *types.AnswerRequestIdentity) string {
	return request.FrameInventory(fmt.Sprintf("directions:%d:%s", index, label),
		fmt.Sprintf("  - Reuse repair_direction_authority relations and presentation plan for artifact `%s` (projection %d).\n", label, index+1), func() string {
			var b strings.Builder
			traceDecisionWriteRepairDirectionRelationRoster(&b, projection, label, 8)
			traceDecisionWriteRepairDirectionPresentationPlanWithIdentity(&b, projection, label, 8, 12, request)
			return b.String()
		})
}

// traceDecisionWriteRepairDirectionRelationRoster is shared by the detailed
// decision handoff and the final compact boundary so those two prompt faces
// cannot disagree. The cap controls context size; omitted rows remain in the
// lossless typed projection and are explicitly counted.
func traceDecisionWriteRepairDirectionRelationRoster(b *strings.Builder, projection types.TraceCausalProjection, artifact string, limit int) {
	if b == nil {
		return
	}
	relations := traceDecisionRepairDirectionRelations(projection)
	total := len(relations)
	emitted := total
	if limit > 0 && emitted > limit {
		emitted = limit
	}
	if len(traceDecisionEliminableSeats(projection, 0)) < 2 {
		return
	}
	fmt.Fprintf(b, "  - repair_direction_relation_roster: artifact=`%s`; emitted=%d; total=%d; complete=`%t`; source=`typed_projection_relations_only`.\n",
		traceDecisionPromptScalar(artifact), emitted, total, emitted == total)
	b.WriteString("    - published_section_scope=`original_exact_member_refs_only`; board_rebinding=`not_authorized_by_shared_direction`; a receipt is not a subtotal or leader for another query board or an incomplete board identity.\n")
	for _, relation := range relations[:emitted] {
		fmt.Fprintf(b, "    - relation_scope=`%s`; direction_a=`%s`", relation.scope, relation.directionA)
		if relation.directionB != "" {
			fmt.Fprintf(b, "; direction_b=`%s`", relation.directionB)
		}
		fmt.Fprintf(b, "; member_refs=`%s`; physical_relation=`%s`; addition=`%s`; %s=%.3fms; reasoning_boundary=`%s`\n",
			strings.Join(relation.memberRefs, ","), relation.physical, relation.addition,
			relation.valueRole, relation.valueMS, relation.reasoning)
	}
	b.WriteString("    - relation_scope=`unlisted_pairs`; physical_relation=`unresolved`; addition=`forbidden_without_exact_typed_carrier`; independence=`not_authorized`; dependency=`not_authorized`; temporal_order=`not_authorized`.\n")
}

// traceDecisionWriteRepairDirectionPresentationPlan turns the exact direction
// arithmetic decision into a bounded authoring slate. It exists because a
// relation roster and a much larger seat list are easy to recombine
// incorrectly: only the section's exact member refs may participate in its
// published subtotal, while every other member remains a useful standalone
// value with unresolved pairwise arithmetic.
//
// The plan is prompt-only. It neither creates an answer row nor inspects or
// repairs model prose. All identities and values come from the same projection
// and direction-section compiler already used by the deterministic appendix.
func traceDecisionWriteRepairDirectionPresentationPlan(b *strings.Builder, projection types.TraceCausalProjection, artifact string, directionLimit, memberLimit int) {
	traceDecisionWriteRepairDirectionPresentationPlanWithIdentity(b, projection, artifact, directionLimit, memberLimit, nil)
}

func traceDecisionWriteRepairDirectionPresentationPlanWithIdentity(b *strings.Builder, projection types.TraceCausalProjection, artifact string, directionLimit, memberLimit int, request *types.AnswerRequestIdentity) {
	if b == nil {
		return
	}
	plans := traceRankDisplayDirectionGroups(projection, traceDecisionEliminableSeats(projection, 0))
	if len(plans) == 0 {
		return
	}
	sections := tool.TraceAnswerDecisionDirectionSections(projection)
	total := len(plans)
	emitted := total
	if directionLimit > 0 && emitted > directionLimit {
		emitted = directionLimit
	}
	fmt.Fprintf(b, "  - repair_direction_presentation_plan: artifact=`%s`; emitted=%d; total=%d; complete=`%t`; source=`same_typed_direction_sections_and_ranked_seats`; metadata_not_user_copy=true.\n",
		traceDecisionPromptScalar(artifact), emitted, total, emitted == total)
	for _, plan := range plans[:emitted] {
		headline := traceRankDirectionGroupLeader(plan)
		key, value, _ := traceDecisionModelFacingDirection(headline)
		section, sectionOK := traceRankDisplayDirectionSection(projection, sections, headline)
		headlineRole := "single_leader"
		if !plan.identity.Complete {
			headlineRole = "individual_seat"
		}
		headlineValue := headline.EffectiveImpactMS
		var headlineRefs []string
		if ref := types.TraceAnswerRelationMemberRef(headline); ref != "" {
			headlineRefs = []string{ref}
		}
		if sectionOK && section.Arithmetic == types.TraceAnswerDirectionArithmeticSubtotal &&
			section.SubtotalMS > 0 && len(section.MemberRefs) >= 2 && len(section.MemberRefs) == len(section.Members) {
			headlineRole = "exact_typed_subtotal"
			headlineValue = section.SubtotalMS
			headlineRefs = append([]string(nil), section.MemberRefs...)
		}
		headlineSet := make(map[string]bool, len(headlineRefs))
		for _, ref := range headlineRefs {
			headlineSet[ref] = true
		}
		var additionalRefs []string
		membersWithoutRef := 0
		for _, member := range plan.members {
			ref := types.TraceAnswerRelationMemberRef(member)
			if ref == "" {
				membersWithoutRef++
				continue
			}
			if !headlineSet[ref] {
				additionalRefs = append(additionalRefs, ref)
			}
		}
		additionalTotal := len(additionalRefs)
		additionalEmitted := additionalTotal
		if memberLimit > 0 && additionalEmitted > memberLimit {
			additionalEmitted = memberLimit
		}
		fmt.Fprintf(b, "    - direction=`%s`; %s=`%s`; member_count=%d; headline_value_role=`%s`; headline_value=%.3fms; headline_member_refs=`%s`; additional_unresolved_member_refs=`%s`; additional_members_emitted=%d; additional_members_total=%d; additional_members_complete=`%t`; members_without_stable_ref=%d; display_contract=`headline_arithmetic_applies_only_to_headline_member_refs|list_additional_members_as_separate_values|never_plus_join_additional_members|pairwise_relation_unresolved_unless_relation_roster_lists_it|independence_not_authorized`",
			traceDecisionPromptScalar(plan.direction), key, traceDecisionPromptScalar(value), len(plan.members), headlineRole, headlineValue,
			strings.Join(headlineRefs, ","), strings.Join(additionalRefs[:additionalEmitted], ","),
			additionalEmitted, additionalTotal, additionalEmitted == additionalTotal, membersWithoutRef)
		traceRankWriteDirectionDomainWithIdentity(b, plan.identity, request)
		b.WriteString(".\n")
	}
}

// renderTraceFrameEvidenceStatusSemantics is the single prompt source for the
// finite frame-evidence status vocabulary. It is soft reasoning context only:
// no validator scans model prose for these words and no system block uses it
// to author a frame verdict.
func renderTraceFrameEvidenceStatusSemantics(status string) string {
	switch strings.TrimSpace(status) {
	case "absent":
		return "- Frame evidence boundary: the selected evidence produced no frame or deadline observation bound to the target. This proves neither that a frame drop occurred nor that no frame drop occurred; do not state either outcome without separate typed frame/deadline evidence.\n"
	case "unavailable":
		return "- Frame evidence boundary: the available coverage could not evaluate frame or deadline evidence. This proves neither that a frame drop occurred nor that no frame drop occurred; disclose the coverage limit and do not state either outcome without separate typed frame/deadline evidence.\n"
	default:
		return ""
	}
}

// traceDecisionAggregateFact is a prompt-only carrier for an independently
// measured window aggregate. It deliberately does not become a projection
// node: adding model context must not change root-cause populations, ranks,
// folds, deterministic answer blocks, or the model's conclusion.
type traceDecisionAggregateFact struct {
	Artifact      string
	Kind          string
	Signal        string
	Value         float64
	Unit          string
	WindowStart   float64
	WindowEnd     float64
	EvidenceID    string
	SystemDerived bool
	Calibration   [][2]string
}

// traceDecisionTypedAggregateFacts admits only the producer's exact typed
// aggregate identity/window/value contract. Raw request text, model prose,
// summaries, labels and fuzzy matching are absent from the decision.
func traceDecisionTypedAggregateFacts(records []types.ObservationRecord) []traceDecisionAggregateFact {
	var out []traceDecisionAggregateFact
	seen := map[string]bool{}
	for _, record := range records {
		if record.Origin != types.AnswerEvidenceOriginRuntimeArtifact ||
			!types.RuntimeObservationProducerIsDeterministicQuery(record.Producer) ||
			record.GroundingPolicy != types.ClaimGroundingHard ||
			strings.TrimSpace(traceDecisionRichNoteValue(record.RichNotes, types.TraceNoteKeySubjectKind)) != types.TraceCausalSubjectKindAggregateMetric ||
			strings.TrimSpace(traceDecisionRichNoteValue(record.RichNotes, types.TraceNoteKeyChainRelevance)) != "background" ||
			strings.HasPrefix(strings.TrimSpace(record.Predicate), "root_cause_") ||
			strings.TrimSpace(traceDecisionRichNoteValue(record.RichNotes, types.TraceNoteKeyRank)) != "" {
			continue
		}
		kind := strings.TrimSpace(traceDecisionRichNoteValue(record.RichNotes, types.TraceNoteKeyType))
		unit := strings.TrimSpace(record.Unit)
		value, err := strconv.ParseFloat(strings.TrimSpace(record.Value), 64)
		windowStart, windowEnd, windowOK := types.TraceCausalProjectionSelectedWindowNote(record.RichNotes)
		if kind == "" || unit == "" || err != nil || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) || !windowOK {
			continue
		}
		artifact := strings.TrimSpace(record.SourceRef.CaptureIdentityPath)
		if artifact == "" {
			artifact = strings.TrimSpace(record.SourceRef.Path)
		}
		if artifact == "" {
			artifact = strings.TrimSpace(record.SourceRef.ArtifactID)
		}
		key := fmt.Sprintf("%s\x00%.6f\x00%.6f\x00%s\x00%s\x00%.9g\x00%s", artifact, windowStart, windowEnd, kind, strings.TrimSpace(record.Predicate), value, unit)
		if seen[key] {
			continue
		}
		seen[key] = true
		fact := traceDecisionAggregateFact{
			Artifact: artifact, Kind: kind, Signal: strings.TrimSpace(record.Predicate),
			Value: value, Unit: unit, WindowStart: windowStart, WindowEnd: windowEnd,
			EvidenceID: record.ID, SystemDerived: record.SystemSupplement,
		}
		for _, calibrationKey := range []string{
			types.TraceNoteKeyPressureDensity,
			types.TraceNoteKeyWindowMS,
			types.TraceNoteKeyIOPressureEvidenceQuality,
			types.TraceNoteKeyIOPressureScoreCaliber,
			"absolute_level",
			"comparison_scope",
			"score_breakdown",
		} {
			if calibrationValue := strings.TrimSpace(traceDecisionRichNoteValue(record.RichNotes, calibrationKey)); calibrationValue != "" {
				fact.Calibration = append(fact.Calibration, [2]string{calibrationKey, calibrationValue})
			}
		}
		out = append(out, fact)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Artifact != out[j].Artifact {
			return out[i].Artifact < out[j].Artifact
		}
		if out[i].WindowStart != out[j].WindowStart {
			return out[i].WindowStart < out[j].WindowStart
		}
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Signal < out[j].Signal
	})
	return out
}

func traceDecisionWriteTypedAggregateFacts(b *strings.Builder, facts []traceDecisionAggregateFact) {
	traceDecisionWriteTypedAggregateFactsWithIdentity(b, facts, nil)
}

func traceDecisionWriteTypedAggregateFactsWithIdentity(b *strings.Builder, facts []traceDecisionAggregateFact, request *types.AnswerRequestIdentity) {
	if b == nil || len(facts) == 0 {
		return
	}
	const limit = 8
	emitted := len(facts)
	if emitted > limit {
		emitted = limit
	}
	fmt.Fprintf(b, "- typed_window_aggregate_context (background measurements for synthesis only; target_causal_authority=`not_provided`; cross_axis_addition=`forbidden`; emitted=%d; total=%d):\n", emitted, len(facts))
	if emitted == len(facts) {
		b.WriteString("  All available background rows are included in this bounded handoff.\n")
	} else {
		fmt.Fprintf(b, "  Only %d of %d available background rows are included; do not claim complete background coverage.\n", emitted, len(facts))
	}
	for _, fact := range facts[:emitted] {
		fmt.Fprintf(b, "  - artifact=`%s`; selected_window=`%.6f..%.6f`; kind=`%s`; signal=`%s`; value=%.3f; unit=`%s`; evidence_id=`%s`; source_lane=`%s`",
			traceDecisionPromptScalar(request.Capture(fact.Artifact)), fact.WindowStart, fact.WindowEnd,
			traceDecisionPromptScalar(fact.Kind), traceDecisionPromptScalar(fact.Signal),
			fact.Value, traceDecisionAggregateDisplayUnit(fact), traceDecisionPromptScalar(fact.EvidenceID),
			map[bool]string{true: "system_supplement", false: "model_exploration"}[fact.SystemDerived])
		for _, calibration := range fact.Calibration {
			if traceDecisionAggregateCalibrationHasReaderMeaning(fact.Kind, calibration[0]) {
				continue
			}
			fmt.Fprintf(b, "; %s=`%s`", traceDecisionPromptScalar(calibration[0]), traceDecisionPromptScalar(calibration[1]))
		}
		if readerCalibration := traceDecisionAggregateReaderCalibration(fact); readerCalibration != "" {
			fmt.Fprintf(b, "; reader_calibration=`%s`", readerCalibration)
		}
		b.WriteString("\n")
	}
	b.WriteString("  These facts describe window-level pressure/caliber, not a target-thread cause or a recoverable amount. Use their typed calibration when explaining scale; do not infer severity from the raw number alone when no calibration field is present.\n\n")
}

func traceDecisionAggregateDisplayUnit(fact traceDecisionAggregateFact) string {
	if strings.TrimSpace(fact.Kind) == "io_pressure" {
		return "mixed-unit activity index (not wall-clock)"
	}
	return traceDecisionPromptScalar(fact.Unit)
}

func traceDecisionAggregateCalibrationHasReaderMeaning(kind, key string) bool {
	if strings.TrimSpace(kind) != "io_pressure" {
		return false
	}
	switch strings.TrimSpace(key) {
	case types.TraceNoteKeyIOPressureEvidenceQuality,
		types.TraceNoteKeyIOPressureScoreCaliber,
		"absolute_level", "comparison_scope", "score_breakdown":
		return true
	default:
		return false
	}
}

func traceDecisionAggregateReaderCalibration(fact traceDecisionAggregateFact) string {
	if strings.TrimSpace(fact.Kind) != "io_pressure" {
		return ""
	}
	evidenceQuality := ""
	for _, calibration := range fact.Calibration {
		if strings.TrimSpace(calibration[0]) == types.TraceNoteKeyIOPressureEvidenceQuality {
			evidenceQuality = strings.TrimSpace(calibration[1])
			break
		}
	}
	base := "mixed-unit activity index, not elapsed time, target-causal time, or a recoverable amount; absolute high/low is undefined; compare only the same caliber, capture conditions, and window duration"
	switch evidenceQuality {
	case tracequery.IOPressureEvidenceQualityActivityMarkerOnly:
		return base + "; count-only activity evidence does not prove high IO pressure"
	case tracequery.IOPressureEvidenceQualityWallClockOrLatencyCorroborated:
		return base + "; separate latency evidence exists but does not convert this index into time or prove absolute severity"
	default:
		return base
	}
}

func traceDecisionRichNoteValue(notes []string, key string) string {
	prefix := strings.TrimSpace(key) + "="
	if prefix == "=" {
		return ""
	}
	for _, note := range notes {
		if strings.HasPrefix(note, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(note, prefix))
		}
	}
	return ""
}

func traceDecisionPromptScalar(value string) string {
	value = strings.Join(strings.Fields(strings.ReplaceAll(value, "`", "'")), " ")
	const maxRunes = 240
	runes := []rune(value)
	if len(runes) > maxRunes {
		value = string(runes[:maxRunes]) + "…"
	}
	return value
}

func traceDecisionWriteRelationClaimHandoff(b *strings.Builder, set types.TraceCausalProjectionSet, acceptedClaims [][]types.AnswerRelationClaim) {
	if b == nil {
		return
	}
	authorities := types.CompileTraceAnswerRelationAuthorities(set)
	// V1-4 (§40.26 ③): a multi-trace fold keeps its partition key on every
	// public copy — the claim JSON carries artifact_label, and the lines are
	// grouped under the trace file they were compiled from (partition
	// order); the roster count is read from the ONE roster function.
	partitions := types.TraceCausalProjectionSetArtifactLabels(set)
	multiArtifact := len(partitions) > 1
	authorityCount := 0
	currentGroup, groupOpen := "", false
	for _, authority := range authorities {
		authorityCount++
		if multiArtifact && (!groupOpen || authority.ArtifactLabel != currentGroup) {
			currentGroup, groupOpen = authority.ArtifactLabel, true
			label := currentGroup
			if label == "" {
				label = "unlabeled"
			}
			fmt.Fprintf(b, "- relation_authority_trace_file: `%s` — the typed authorities below were compiled from this trace file only.\n", label)
		}
		claim := types.AnswerRelationClaimForAuthority(authority)
		copyJSON, err := json.Marshal(claim)
		if err != nil {
			continue
		}
		fmt.Fprintf(b, "- typed_relation_authority: relation_claim_copy=`%s`; copy_policy=`optional_prefer_omit`; typed_authority_auto_carried=`true`", copyJSON)
		members := claim.MemberRefs
		if authority.Kind == types.AnswerRelationAuthorityOverlappingMembers &&
			len(authority.MemberValuesMS) == len(members) {
			valueParts := make([]string, 0, len(members))
			for index, member := range members {
				valueParts = append(valueParts, fmt.Sprintf("%s:%.3fms", member, authority.MemberValuesMS[index]))
			}
			fmt.Fprintf(b, ".\n  relation_diagnostic_only: not_json_claim_fields=`true`; member_values=`%s`; fix_direction=`%s`; chain_lane=`%s`; members_independent=`false`",
				strings.Join(valueParts, ","), authority.FixDirection, authority.ChainLane)
			if authority.MeasuredOverlapMS != nil {
				fmt.Fprintf(b, "; measured_envelope_overlap=%.3fms", *authority.MeasuredOverlapMS)
			}
			if authority.ComparisonRule != "" {
				fmt.Fprintf(b, "; comparison_rule=`%s`", authority.ComparisonRule)
			}
			if authority.ComparisonValueMS != nil {
				fmt.Fprintf(b, "; comparison_value=%.3fms", *authority.ComparisonValueMS)
			}
			b.WriteString("; arithmetic_instruction=`preserve_each_member_but_never_publish_their_sum_as_a_total_or_eliminable_amount`")
		}
		b.WriteString(".\n")
	}
	if authorityCount > 0 && multiArtifact {
		fmt.Fprintf(b, "- relation_authority_partition: the typed relation authorities above come from %d trace files; `artifact_label` inside each `relation_claim_copy` names its trace file. A same-looking relation in two trace files is two authorities — never merge, compare, or add them as one accounting, and copy a claim with its `artifact_label` unchanged.\n", len(partitions))
	}
	if authorityCount > 0 {
		b.WriteString("- final_relation_claim_carrier: the typed authorities above are precise decision inputs and are already carried automatically. Prefer omitting optional `blocks[i].relation_claims`. If structured metadata is useful, copy only one complete `relation_claim_copy` JSON object; never copy any `relation_diagnostic_only` field, and never put claims at document-level `$.relation_claims`. Submitted metadata is validated, but omission does not trigger a retry. Deterministic checks never rewrite prose.\n")
	}
	if len(acceptedClaims) == 0 || len(acceptedClaims[0]) == 0 {
		return
	}
	currentClaims, supersededClaims := types.PartitionAnswerRelationClaimsByCurrentAuthorities(acceptedClaims[0], authorities)
	if len(supersededClaims) > 0 {
		fmt.Fprintf(b, "- accepted_model_relation_claims_superseded: count=%d. Later typed evidence replaced these investigation-time declarations; do not copy them into the final document. Use the final typed_relation_authority objects above and revise your own visible conclusion if their values differ. The system does not rewrite your prose.\n", len(supersededClaims))
	}
	if len(currentClaims) == 0 {
		return
	}
	b.WriteString("- accepted_model_relation_claims: these declarations were authored by the investigation model and already accepted against the typed authorities. Use them as decision context and keep your visible conclusion consistent; you do not need to duplicate them in the final document. If you choose to publish `blocks[i].relation_claims`, submitted metadata must remain exact. The system will reject an invalid submitted claim but will not rewrite your prose.\n")
	for _, raw := range currentClaims {
		claim := types.NormalizeAnswerRelationClaim(raw)
		fmt.Fprintf(b, "  - authority_id=`%s`", claim.AuthorityID)
		// §40.43 round-six #5 (§40.48: the identity of a relation authority
		// is the pair (id, artifact_label)): a claim that carries a label
		// echoes it — two-artifact twin claims are otherwise byte-identical
		// on this teaching surface, and a finalizer republishing from the
		// echo would collapse both onto one authority.
		if claim.ArtifactLabel != "" {
			fmt.Fprintf(b, "; artifact_label=`%s`", claim.ArtifactLabel)
		}
		fmt.Fprintf(b, "; member_refs=`%s`; physical_relation=`%s`; addition=`%s`",
			strings.Join(claim.MemberRefs, ","), claim.PhysicalRelation, claim.Addition)
		if claim.SubtotalValue != nil {
			fmt.Fprintf(b, "; subtotal_value=%.3f; subtotal_unit=`%s`", *claim.SubtotalValue, claim.SubtotalUnit)
		}
		b.WriteString("\n")
	}
}

func traceDecisionWriteSelfRunnableTwoRulerFacts(b *strings.Builder, records []types.TraceCausalProjectionSelfRunnableTwoRuler) {
	if b == nil {
		return
	}
	for index, record := range records {
		if index >= 4 || !types.TraceCausalProjectionSelfRunnableTwoRulerValid(record) {
			continue
		}
		fmt.Fprintf(b, "- authorized_relation_fact: family=`self_runnable_two_ruler`; subject=`%s`; self_wall_clock_seats=`%s`; self_wall_clock_subtotal=%.3fms; wakeup_edge_seats=`%s`; wakeup_edge_subtotal=%.3fms; same_ruler_addition=`authorized_to_published_subtotal`; cross_ruler_addition=`forbidden`; cross_ruler_physical_relation=`unresolved`. The two subtotals use different accounting rulers and must not be combined.\n",
			strings.TrimSpace(record.Subject), traceDecisionRulerSeats(record.WallRanks, record.WallEffsMS), record.WallSubtotalMS,
			traceDecisionRulerSeats(record.EdgeRanks, record.EdgeEffsMS), record.EdgeSubtotalMS)
	}
}

func traceDecisionRulerSeats(ranks []int, values []float64) string {
	parts := make([]string, 0, len(ranks))
	for i := range ranks {
		if i >= len(values) {
			break
		}
		parts = append(parts, fmt.Sprintf("#%d:%.3fms", ranks[i], values[i]))
	}
	return strings.Join(parts, ",")
}

func traceDecisionHasAccountOrRoleRelations(set types.TraceCausalProjectionSet) bool {
	for _, projection := range set.Projections {
		for _, lane := range [][]types.TraceCausalProjectionNode{
			projection.RankedSeats,
			projection.PrimaryRootCauses,
			projection.OnChainCauses,
			projection.SemanticSpans,
		} {
			for _, node := range lane {
				if len(node.CrossDirectionOverlaps) > 0 || node.CrossDirectionOverlapsOmitted > 0 || node.DStateSplitMS > 0 ||
					node.IOWaitSplitMS > 0 || node.MergedStateSplitBasis != "" || node.ResourceCompletionClosure ||
					node.HasBlockedReasonCause() ||
					strings.TrimSpace(node.BlockingKind) != "" {
					return true
				}
			}
		}
	}
	return false
}

// traceDecisionHasOmittedOverlaps reports whether a row the request prints
// counts physical overlaps the presentation merge left unlisted
// (physical_overlap_omitted).
func traceDecisionHasOmittedOverlaps(set types.TraceCausalProjectionSet) bool {
	for _, projection := range set.Projections {
		for _, lane := range [][]types.TraceCausalProjectionNode{
			projection.RankedSeats,
			projection.PrimaryRootCauses,
			projection.OnChainCauses,
			projection.SemanticSpans,
		} {
			for _, node := range lane {
				if node.CrossDirectionOverlapsOmitted > 0 {
					return true
				}
			}
		}
	}
	return false
}

// traceDecisionOverlapKey names one cross-direction partner of a row: the
// partner's exact line envelope and fix direction, as the entry states them.
type traceDecisionOverlapKey struct {
	start, end int
	direction  string
}

// traceDecisionOverlapPartners indexes the delivered rows of one projection
// by exact line envelope, every copy of a row in every lane that can carry a
// relation (absorbed chain rows and supporting hops are not delivered rows).
type traceDecisionOverlapPartners map[[2]int][]types.TraceCausalProjectionNode

func traceDecisionOverlapPartnerIndex(projection types.TraceCausalProjection) traceDecisionOverlapPartners {
	index := traceDecisionOverlapPartners{}
	for _, lane := range [][]types.TraceCausalProjectionNode{
		projection.PrimaryRootCauses,
		projection.RankedSeats,
		projection.OnChainCauses,
		projection.AdjacentCauses,
		projection.BackgroundCauses,
		projection.SemanticSpans,
	} {
		for _, node := range lane {
			key := [2]int{node.LineStart, node.LineEnd}
			index[key] = append(index[key], node)
		}
	}
	return index
}

// pairTotal is the figure of the pair between row and the partner its entry
// names, read from types.TraceCausalProjectionCrossDirectionPairOverlap. The
// partner is the ONE row identity of the projection at the key's exact line
// envelope, with the row's subject and the key's fix direction (an entry
// names a partner of another direction than the row's own, so the row is
// never its own candidate), and every copy of that row must state the pair
// back. ok=false when no such row exists, when two row identities sit at the
// envelope (twins: exact identity is ambiguous, fail closed) or when a copy
// does not state the same total back.
func (partners traceDecisionOverlapPartners) pairTotal(row types.TraceCausalProjectionNode, key traceDecisionOverlapKey) (float64, bool) {
	subject := strings.TrimSpace(row.Subject)
	partnerIdentity := ""
	total, found := 0.0, false
	for _, candidate := range partners[[2]int{key.start, key.end}] {
		if strings.TrimSpace(candidate.FixDirection) != key.direction ||
			!strings.EqualFold(strings.TrimSpace(candidate.Subject), subject) {
			continue
		}
		identity := traceDecisionNodeIdentity(candidate)
		if partnerIdentity != "" && identity != partnerIdentity {
			return 0, false
		}
		partnerIdentity = identity
		value, ok := types.TraceCausalProjectionCrossDirectionPairOverlap(row, candidate)
		if !ok {
			return 0, false
		}
		// Every copy that states the pair back states the row's own sum
		// toward this envelope and direction, so the copies agree.
		total, found = value, true
	}
	return total, found
}

// traceDecisionOverlapSingleBasis is the support basis of a row's entries
// toward one partner when they all name the same one, "" when they name more
// than one.
func traceDecisionOverlapSingleBasis(row types.TraceCausalProjectionNode, key traceDecisionOverlapKey) string {
	basis := ""
	for _, entry := range row.CrossDirectionOverlaps {
		if entry.LineStart != key.start || entry.LineEnd != key.end || strings.TrimSpace(entry.Direction) != key.direction {
			continue
		}
		next := strings.TrimSpace(entry.Basis)
		if basis != "" && next != basis {
			return ""
		}
		basis = next
	}
	return basis
}

func traceDecisionWriteNodeIdentity(b *strings.Builder, node types.TraceCausalProjectionNode) {
	if b == nil {
		return
	}
	if evidenceID := strings.TrimSpace(node.EvidenceID); evidenceID != "" {
		fmt.Fprintf(b, "; row_identity=`%s`", evidenceID)
	}
}

// traceDecisionWriteNodeRelations exposes already-compiled typed relations to
// the answer-writing model. It never derives a relation from prose, subject
// names, or approximate values, and it never rejects or rewrites an answer.
// partners resolves a cross-direction entry's partner row in the same
// projection (traceDecisionOverlapPartnerIndex); nil keeps every entry's own
// reading.
func traceDecisionWriteNodeRelations(b *strings.Builder, partners traceDecisionOverlapPartners, node types.TraceCausalProjectionNode) {
	if b == nil {
		return
	}
	switch {
	case node.MergedStateSplitBasis == types.TraceMergedStateSplitNotDerivable:
		// A merged row whose value is not its members' sum: no member split
		// adds up to it, and the request says so instead of dropping the
		// breakdown the members published.
		b.WriteString("; row_state_breakdown=`not_derivable`; state_breakdown_scope=`merged_value_is_not_a_member_sum`; cross_row_relation_authority=`not_provided_by_state_breakdown`")
	case node.DStateSplitMS > 0 || node.IOWaitSplitMS > 0:
		// DStateSplitMS/IOWaitSplitMS are row-local state-accounting fields.
		// They become a cross-row containment pointer only after the projection
		// renderer's exact pair adjudication (same subject/state family, value
		// identity, unique peer and compatible window). Do not mint that relation
		// here from the split alone: doing so gives the answer model stronger
		// authority than the deterministic user-visible projection actually has.
		scope := "this_observation_only"
		if node.MergedStateSplitBasis == types.TraceMergedStateSplitMemberSumPartial {
			// The members' Σ covers only the merged observations that
			// published a split; the scope names how many.
			scope = fmt.Sprintf("%d_of_%d_merged_observations", node.MergedStateSplitMembers, node.MergedCount)
		}
		fmt.Fprintf(b, "; row_state_breakdown=`d_state:%.3fms,io_wait:%.3fms`; state_breakdown_scope=`%s`; cross_row_relation_authority=`not_provided_by_state_breakdown`",
			node.DStateSplitMS, node.IOWaitSplitMS, scope)
	}
	// Every relation the row carries is printed (at most the engine's partner
	// cap): a relation the row publishes never leaves the request. HMC378 L8
	// (R-378-9 item 3, R-378-8 ③): the entries toward one partner row state
	// that partner ONCE, valued by the pair total from the helper the
	// reader's mutual sentences and the relation roster read. The parts of a
	// pair whose entries have different support bases stay in the typed
	// projection: printed beside the "not additive" teaching, a part reads as
	// the overlap. Such a clause names no basis (one entry per basis, never a
	// composite basis string, R-378-5 §C Q6). An entry whose partner does not
	// resolve to one row that states the same total back (twins on one
	// envelope, a one-sided entry) keeps its own reading.
	clause := 0
	stated := map[traceDecisionOverlapKey]bool{}
	for _, overlap := range node.CrossDirectionOverlaps {
		if overlap.OverlapMS <= 0 || overlap.LineStart <= 0 || overlap.LineEnd < overlap.LineStart {
			continue
		}
		key := traceDecisionOverlapKey{start: overlap.LineStart, end: overlap.LineEnd, direction: strings.TrimSpace(overlap.Direction)}
		value, basis := overlap.OverlapMS, strings.TrimSpace(overlap.Basis)
		if total, ok := partners.pairTotal(node, key); ok {
			if stated[key] {
				continue
			}
			stated[key] = true
			value, basis = total, traceDecisionOverlapSingleBasis(node, key)
		}
		clause++
		fmt.Fprintf(b, "; physical_overlap_%d=`%.3fms@lines:%d..%d`; peer_fix_direction=`%s`",
			clause, value, overlap.LineStart, overlap.LineEnd, key.direction)
		if basis != "" {
			fmt.Fprintf(b, "; overlap_basis=`%s`", basis)
		}
		b.WriteString("; overlap_addition=`forbidden`")
	}
	if node.CrossDirectionOverlapsOmitted > 0 {
		// The row's further overlaps the presentation merge left unlisted:
		// counted, never silent.
		fmt.Fprintf(b, "; physical_overlap_omitted=`%d`", node.CrossDirectionOverlapsOmitted)
	}
	if node.ResourceCompletionClosure {
		b.WriteString("; completion_relation=`resource_completion_closure_for_anchored_wait`; completion_thread_holder_authority=`not_provided`")
	}
	traceDecisionWriteNodeBlockingReasonAuthority(b, node)
	if strings.TrimSpace(node.BlockingKind) == "" {
		return
	}
	peer := strings.TrimSpace(node.BlockingPeer)
	if node.BlockingSubjectIsHolder {
		b.WriteString("; subject_lock_role=`typed_holder`")
		if peer != "" {
			fmt.Fprintf(b, "; blocked_waiter=`%s`", peer)
		}
		return
	}
	b.WriteString("; subject_lock_role=`blocked_waiter`")
	if peer != "" {
		fmt.Fprintf(b, "; typed_lock_holder=`%s`", peer)
	}
}

// traceDecisionWriteNodeBlockingReasonAuthority keeps kernel wait-callsite
// evidence local to the exact projection seat that carries it. A sibling seat
// may share the same subject and state family while representing the honest
// unproven remainder; subject/name proximity never transfers a caller.
func traceDecisionWriteNodeBlockingReasonAuthority(b *strings.Builder, node types.TraceCausalProjectionNode) {
	if b == nil {
		return
	}
	if node.DStateCauseUnprovenRemainder {
		b.WriteString("; blocking_reason_authority=`not_provided_by_this_seat`; blocked_reason_caller=`not_provided`; sibling_caller_transfer=`forbidden`; allowed_mechanism_scope=`measured_state_occupancy_with_unknown_blocking_reason`; not_authorized_mechanisms=`sibling_caller,irq_or_storage_cause,resource_or_holder_identity,cross_row_delay`")
		if node.BlockedReasonWindowCount > 0 {
			fmt.Fprintf(b, "; window_blocked_reason_records=%d; window_record_binding_to_this_seat=`not_provided`", node.BlockedReasonWindowCount)
		}
		return
	}
	// HMC377 R-377-11 ④: a ×N merged row names its causes (cause and ms,
	// largest first, then the ms no proven cause holds) in the same field,
	// through the one wording the reader faces use.
	if caller := node.BlockedReasonCauseText(false); caller != "" {
		if unproven := types.TraceBlockedReasonUnprovenText(node.BlockedReasonUnprovenMS, false); unproven != "" {
			caller += "; " + unproven
		}
		fmt.Fprintf(b, "; blocked_reason_caller=`%s`; caller_role=`kernel_reported_wait_callsite`; caller_scope=`this_seat_only`; sibling_caller_transfer=`forbidden`; holder_authority=`not_provided_by_caller`; allowed_mechanism_scope=`kernel_reported_wait_callsite_for_this_seat`; not_authorized_mechanisms=`sibling_or_cross_row_cause,holder_identity,resource_identity`", caller)
	}
}

func traceDecisionHasEvidenceBoundary(set types.TraceCausalProjectionSet) bool {
	for _, projection := range set.Projections {
		if len(traceDecisionEvidenceBoundaries(projection, 1)) > 0 {
			return true
		}
	}
	return false
}

func traceDecisionEvidenceBoundaries(projection types.TraceCausalProjection, limit int) []types.TraceCausalProjectionNode {
	pool := make([]types.TraceCausalProjectionNode, 0,
		len(projection.RankedSeats)+len(projection.PrimaryRootCauses)+len(projection.OnChainCauses)+
			len(projection.AdjacentCauses)+len(projection.BackgroundCauses)+len(projection.SupportingHops))
	pool = append(pool, projection.RankedSeats...)
	pool = append(pool, projection.PrimaryRootCauses...)
	pool = append(pool, projection.OnChainCauses...)
	pool = append(pool, projection.AdjacentCauses...)
	pool = append(pool, projection.BackgroundCauses...)
	pool = append(pool, projection.SupportingHops...)
	seen := map[string]bool{}
	out := make([]types.TraceCausalProjectionNode, 0, len(pool))
	for _, node := range pool {
		if !node.IsEvidenceBoundaryRow() ||
			(node.WithinRequestedWindow != nil && !*node.WithinRequestedWindow) {
			continue
		}
		key := traceDecisionEvidenceBoundaryKey(node)
		if key != "" && seen[key] {
			continue
		}
		if key != "" {
			seen[key] = true
		}
		out = append(out, node)
	}
	out = traceDecisionPreferProjectionWindowNodes(projection, out)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].StartTs != out[j].StartTs {
			return out[i].StartTs < out[j].StartTs
		}
		return traceDecisionNodeTieBefore(out[i], out[j])
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func traceDecisionHasPreWakeupDependency(set types.TraceCausalProjectionSet) bool {
	for _, projection := range set.Projections {
		for _, lane := range [][]types.TraceCausalProjectionNode{
			projection.RankedSeats,
			projection.PrimaryRootCauses,
			projection.OnChainCauses,
			projection.SemanticSpans,
		} {
			for _, node := range lane {
				if traceDecisionNodePhase(node) == "pre_wakeup_dependency" {
					return true
				}
			}
		}
	}
	return false
}

// traceDecisionNodePhase is a prompt-only semantic projection of the engine's
// typed chain depth. A positive depth is minted only for an upstream chain
// member measured in the edge-closed interval before it wakes its downstream
// consumer. The zero/absent lane stays unknown: legacy records and target
// depth zero share that wire shape, so absence must not guess a phase.
func traceDecisionNodePhase(node types.TraceCausalProjectionNode) string {
	if node.ChainDepth > 0 {
		return "pre_wakeup_dependency"
	}
	return ""
}

func traceDecisionWritePhase(b *strings.Builder, node types.TraceCausalProjectionNode) {
	if b == nil {
		return
	}
	if phase := traceDecisionNodePhase(node); phase != "" {
		fmt.Fprintf(b, "; impact_phase=`%s`", phase)
		if strings.TrimSpace(node.BlockingKind) == "" {
			b.WriteString("; mechanism_ceiling=`on_chain_prewakeup_observation_candidate_only`; target_wait_for_work_authority=`not_provided_by_this_seat`; work_completion_dependency_authority=`not_provided_by_this_seat`; direct_blocking_authority=`not_provided_by_this_seat`")
		}
		if types.TracePriorityMechanismQualifier(node) != types.TraceMechanismSameCPURunnableOverlapCandidate {
			b.WriteString("; post_wakeup_delay_authority=`not_provided_by_this_seat`")
		}
	}
}

func traceDecisionAxesPresent(set types.TraceCausalProjectionSet) (actual, eliminable bool) {
	for _, projection := range set.Projections {
		if len(traceDecisionActualOccupancyCandidates(projection, 1)) > 0 ||
			len(traceDecisionBusinessSpanCandidates(projection.BusinessSpanMentions, 1)) > 0 {
			actual = true
		}
		if len(traceDecisionEliminableSeats(projection, 1)) > 0 {
			eliminable = true
		}
		if actual && eliminable {
			return true, true
		}
	}
	return actual, eliminable
}

func traceDecisionActualOccupancyCandidates(projection types.TraceCausalProjection, limit int) []types.TraceCausalProjectionNode {
	return traceDecisionCollapseMeasuredFacts(traceDecisionActualOccupancyPublications(projection), limit)
}

// traceDecisionActualOccupancyPublications is every typed publication eligible
// for Axis A, in pool order. Several publications may still show one measured
// account: filters that judge a single publication (the window preference here,
// the reader's target-symptom filter) run on this population, so a publication
// they would reject can never stand in for one they would keep.
func traceDecisionActualOccupancyPublications(projection types.TraceCausalProjection) []types.TraceCausalProjectionNode {
	pool := make([]types.TraceCausalProjectionNode, 0,
		len(projection.PrimaryRootCauses)+len(projection.OnChainCauses)+len(projection.SemanticSpans))
	pool = append(pool, projection.PrimaryRootCauses...)
	pool = append(pool, projection.OnChainCauses...)
	pool = append(pool, projection.SemanticSpans...)
	seen := map[string]bool{}
	out := make([]types.TraceCausalProjectionNode, 0, len(pool))
	for _, node := range pool {
		if node.ImpactMS <= 0 || node.IsTargetSelfStateRow() || node.IsAggregateMetric() ||
			node.OnChainOverflowFold || node.Unit == types.TraceObservationUnitCompositeScore ||
			(node.WithinRequestedWindow != nil && !*node.WithinRequestedWindow) {
			continue
		}
		// Axis A is time actually spent in a typed state/span. A priced
		// composite seat without an underlying state/span belongs only to axis B.
		if strings.TrimSpace(node.StateKind) == "" && strings.TrimSpace(node.SemanticClass) == "" &&
			strings.TrimSpace(node.SpanName) == "" {
			continue
		}
		key := traceDecisionNodeIdentity(node)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, node)
	}
	return traceDecisionPreferProjectionWindowNodes(projection, out)
}

// traceDecisionOccupancyRanksBefore is the Axis A order: larger published
// impact first, typed identity as the stable tie-break.
func traceDecisionOccupancyRanksBefore(a, b types.TraceCausalProjectionNode) bool {
	if a.ImpactMS != b.ImpactMS {
		return a.ImpactMS > b.ImpactMS
	}
	return traceDecisionNodeTieBefore(a, b)
}

// traceDecisionCollapseMeasuredFacts states one native measured state account
// once, however many typed publications (a priced seat, its wakeup view) carry
// it, and then applies the limit. Identity is the producer's, never an equal
// value or name. The account keeps the list position of its best publication,
// so a seat priced below its measurement cannot sink the measurement out of the
// list. The row shown is the best-ranked seat, or the first publication in pool
// order when no seat carries the account.
func traceDecisionCollapseMeasuredFacts(publications []types.TraceCausalProjectionNode, limit int) []types.TraceCausalProjectionNode {
	type measuredFact struct {
		shown, lead types.TraceCausalProjectionNode
	}
	facts := make([]measuredFact, 0, len(publications))
	for _, node := range publications {
		mirror := -1
		for index := range facts {
			if types.TraceMeasuredStateFactSame(facts[index].shown, node) {
				mirror = index
				break
			}
		}
		if mirror < 0 {
			facts = append(facts, measuredFact{shown: node, lead: node})
			continue
		}
		fact := &facts[mirror]
		if traceDecisionOccupancyRanksBefore(node, fact.lead) {
			fact.lead = node
		}
		if node.Rank > 0 && (fact.shown.Rank <= 0 || node.Rank < fact.shown.Rank) {
			fact.shown = node
		}
	}
	sort.SliceStable(facts, func(i, j int) bool {
		return traceDecisionOccupancyRanksBefore(facts[i].lead, facts[j].lead)
	})
	out := make([]types.TraceCausalProjectionNode, 0, len(facts))
	for _, fact := range facts {
		out = append(out, fact.shown)
	}
	out = types.TraceCausalProjectionYieldingNodesLast(out)
	if limit = types.TraceCausalProjectionBoundedSeatLimit(out, limit); limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// The semantic inventory is handed over in two lanes decided by the stance of
// each row: work the listed thread executed, and waits the listed thread
// recorded while other work ran. The rows are selected once and only then
// partitioned, so every selected row is in exactly one lane with the same
// fields; each lane is written only when it holds a row.
const (
	traceDecisionSemanticWorkHeader     = "- deterministic_semantic_spans (typed in-window work inventory; not automatically target-thread work, causal, or eliminable):"
	traceDecisionRecordedWaitsHeader    = "- recorded_semantic_waits (typed in-window spans whose marker records the listed thread waiting for work another thread performs; waiting time of that thread, not work it executed; not automatically causal or eliminable):"
	traceDecisionSemanticMemberTeaching = "Every member row is a distinct typed span: copy that member's own span name, duration, and line range instead of reusing the family representative's name."
	traceDecisionSemanticWorkTeaching   = "This inventory is a dedicated visibility lane: state separately whether a span ran on the selected target, another on-chain thread, or only a process/window peer. Its presence neither proves an effect on the target nor proves no effect; the relationship stays unresolved without a typed relation. Scheduler-state rows such as runnable, running, sleep, D-state, and IO wait remain scheduler-state occupancy even when they are on-chain; do not rename one as deterministic semantic work. A deterministic semantic-work statement must name the corresponding typed span row from this inventory and preserve its own duration and relationship boundary. Its absence must not be inferred from a target-thread-only keyword search when this typed inventory is non-empty. " + traceDecisionSemanticMemberTeaching
	traceDecisionRecordedWaitsTeaching  = "Each row is a wait its thread recorded: state it as waiting time with its own duration and line range, never as running time or as deterministic work of that thread. The awaited work belongs to another thread; name that thread or work only from a typed row that carries it (a wakeup edge that ended the wait, or that thread's own span row), and say it is not identified when no such row exists. A recorded wait on a thread other than the selected target proves no wait of the target. " + traceDecisionSemanticMemberTeaching
)

func traceDecisionWriteSemanticInventoryLanes(b *strings.Builder, projection types.TraceCausalProjection) {
	traceDecisionWriteSemanticInventoryLanesForReview(b, projection, nil)
}

func traceDecisionWriteSemanticInventoryLanesForReview(b *strings.Builder, projection types.TraceCausalProjection, review *frameEvidenceReview) {
	work, waits := traceDecisionSplitRecordedSemanticWaits(traceDecisionSemanticOptimizationSpans(projection, 0))
	for _, lane := range []struct {
		header, teaching string
		rows             []types.TraceCausalProjectionNode
	}{
		{traceDecisionSemanticWorkHeader, traceDecisionSemanticWorkTeaching, work},
		{traceDecisionRecordedWaitsHeader, traceDecisionRecordedWaitsTeaching, waits},
	} {
		if len(lane.rows) == 0 {
			continue
		}
		b.WriteString(lane.header + "\n")
		for _, node := range lane.rows {
			traceDecisionWriteSemanticRowForReview(b, node, review)
		}
		b.WriteString("  " + lane.teaching + "\n")
	}
}

// traceDecisionSplitRecordedSemanticWaits partitions selected rows by the one
// stance decision of the projection package; both lanes keep the order of the
// selection.
func traceDecisionSplitRecordedSemanticWaits(nodes []types.TraceCausalProjectionNode) (work, waits []types.TraceCausalProjectionNode) {
	for _, node := range nodes {
		if types.TraceCausalProjectionNodeRecordsWait(node) {
			waits = append(waits, node)
		} else {
			work = append(work, node)
		}
	}
	return work, waits
}

// traceDecisionWriteSemanticInventoryRow is the one row grammar of both
// semantic inventory lanes.
func traceDecisionWriteSemanticInventoryRow(b *strings.Builder, node types.TraceCausalProjectionNode) {
	traceDecisionWriteSemanticRowForReview(b, node, nil)
}

func traceDecisionWriteSemanticRowForReview(b *strings.Builder, node types.TraceCausalProjectionNode, review *frameEvidenceReview) {
	fmt.Fprintf(b, "  - subject=`%s`; semantic_class=`%s`; span=`%s`; total=%.3fms",
		strings.TrimSpace(node.Subject), strings.TrimSpace(node.SemanticClass), strings.TrimSpace(node.SpanName), node.ImpactMS)
	if count, maxMS := traceDecisionNodeMultiplicity(node); count > 1 {
		fmt.Fprintf(b, "; occurrences=%d; member_max=%.3fms", count, maxMS)
	}
	if node.LineStart > 0 {
		fmt.Fprintf(b, "; lines=%d..%d", node.LineStart, maxInt(node.LineStart, node.LineEnd))
	}
	fmt.Fprintf(b, "; source_lane=`%s`", traceDecisionNodeSourceLane(node))
	traceDecisionWriteNodeIdentity(b, node)
	// Keep every family and its leading member. The remaining original
	// preview, including any producer truncation, is keyed to this row.
	if review != nil && len(node.FamilyMemberRoster) > 1 && review.optional[node.EvidenceID] {
		var members strings.Builder
		traceDecisionWriteSemanticMembers(&members, node, 8)
		first, tail, found := strings.Cut(members.String(), "\n")
		if found && tail != "" {
			ref := fmt.Sprintf("family-%d", review.familyCount+1)
			if review.deferDetail("families", ref+" continued:\n"+tail) {
				review.familyCount++
				fmt.Fprintf(b, "; read_frame_evidence=%s (member continuation, not a complete enumeration)\n%s\n", ref, first)
				return
			}
		}
	}
	b.WriteString("\n")
	traceDecisionWriteSemanticMembers(b, node, 8)
}

// traceDecisionSemanticOptimizationSpans keeps typed deterministic semantic
// work visible independently of the generic Axis-A top-N. A small JIT/class
// verification/GC family can otherwise disappear behind longer scheduler and
// business-span rows even when the user asks for that exact work class. This
// is prompt-only typed transport: it neither promotes the span onto the
// elected wakeup chain nor authors a diagnosis.
func traceDecisionSemanticOptimizationSpans(projection types.TraceCausalProjection, limit int) []types.TraceCausalProjectionNode {
	out := make([]types.TraceCausalProjectionNode, 0, len(projection.SemanticSpans))
	seen := map[string]bool{}
	for _, node := range projection.SemanticSpans {
		if node.ImpactMS <= 0 || strings.TrimSpace(node.SemanticClass) == "" ||
			(node.WithinRequestedWindow != nil && !*node.WithinRequestedWindow) {
			continue
		}
		key := traceDecisionSemanticInventoryIdentity(node)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, node)
	}
	out = traceDecisionPreferProjectionWindowNodes(projection, out)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ImpactMS != out[j].ImpactMS {
			return out[i].ImpactMS > out[j].ImpactMS
		}
		return traceDecisionNodeTieBefore(out[i], out[j])
	})
	out = types.TraceCausalProjectionYieldingNodesLast(out)
	if limit = types.TraceCausalProjectionBoundedSeatLimit(out, limit); limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func traceDecisionSemanticInventoryIdentity(node types.TraceCausalProjectionNode) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\x00%s\x00%s\x00%.6f\x00%d\x00%d\x00%d\x00",
		strings.TrimSpace(node.Subject), strings.TrimSpace(node.SemanticClass), strings.TrimSpace(node.SpanName),
		node.ImpactMS, node.LineStart, node.LineEnd, node.FamilyMemberCount)
	for index, member := range node.FamilyMemberRoster {
		fmt.Fprintf(&b, "%d:%s\x01", index, strings.TrimSpace(member))
	}
	for index, lineRange := range node.FamilyMemberLineRanges {
		fmt.Fprintf(&b, "%d:%d..%d\x01", index, lineRange[0], lineRange[1])
	}
	for index, value := range node.FamilyMemberWallMS {
		fmt.Fprintf(&b, "%d:%.6f\x01", index, value)
	}
	return b.String()
}

func traceDecisionWriteSemanticMembers(b *strings.Builder, node types.TraceCausalProjectionNode, limit int) {
	if b == nil || node.FamilyMemberCount <= 0 {
		return
	}
	if len(node.FamilyMemberRoster) != node.FamilyMemberCount ||
		len(node.FamilyMemberLineRanges) != node.FamilyMemberCount ||
		len(node.FamilyMemberWallMS) != node.FamilyMemberCount {
		traceDecisionWriteBoundedSemanticRoster(b, node, limit)
		return
	}
	count := node.FamilyMemberCount
	if limit > 0 && count > limit {
		count = limit
	}
	for index := 0; index < count; index++ {
		rangeValue := node.FamilyMemberLineRanges[index]
		fmt.Fprintf(b, "    - member_%d span=`%s`; duration=%.3fms; lines=%d..%d\n",
			index+1, traceDecisionPromptScalar(node.FamilyMemberRoster[index]),
			node.FamilyMemberWallMS[index], rangeValue[0], rangeValue[1])
	}
	if count < node.FamilyMemberCount {
		fmt.Fprintf(b, "    - members_omitted=%d; complete_roster_available_in_projection=`true`\n", node.FamilyMemberCount-count)
	}
}

// traceDecisionWriteBoundedSemanticRoster (HMC377 E1E6-R2): a family whose
// value is folded from more members than its typed roster lists (the roster
// is the largest-first bounded prefix; per-member line ranges and walls are
// published only for complete rosters) still hands over its largest members
// with their durations, and says how many are not listed — never silence.
func traceDecisionWriteBoundedSemanticRoster(b *strings.Builder, node types.TraceCausalProjectionNode, limit int) {
	roster := node.FamilyMemberRoster
	if len(roster) == 0 || len(roster) >= node.FamilyMemberCount {
		return
	}
	count := len(roster)
	if limit > 0 && count > limit {
		count = limit
	}
	for index := 0; index < count; index++ {
		fmt.Fprintf(b, "    - member_%d span_with_duration=`%s`\n", index+1, traceDecisionPromptScalar(roster[index]))
	}
	fmt.Fprintf(b, "    - members_omitted=%d; members_listed_largest_first=%d; member_line_ranges=not_published_for_a_bounded_roster\n",
		node.FamilyMemberCount-count, count)
}

func traceDecisionEliminableSeats(projection types.TraceCausalProjection, limit int) []types.TraceCausalProjectionNode {
	return types.TraceAnswerDecisionEliminableSeats(projection, limit)
}

// traceDecisionPreferProjectionWindowNodes prevents a local drilldown board
// from competing as the principal decision board when the projection also
// carries rows measured over its exact requested/elected window. Other-window
// rows remain losslessly available in the observation ledger and projection
// appendix; this high-salience decision handoff simply keeps one caliber.
// Absence of an exact-window row preserves the previous bounded evidence.
func traceDecisionPreferProjectionWindowNodes(projection types.TraceCausalProjection, nodes []types.TraceCausalProjectionNode) []types.TraceCausalProjectionNode {
	if len(nodes) == 0 || !types.TraceCausalProjectionWindowPresent(projection.WindowStartTs, projection.WindowEndTs) {
		return nodes
	}
	matching := make([]types.TraceCausalProjectionNode, 0, len(nodes))
	for _, node := range nodes {
		start, end, ok := traceDecisionNodeQueryWindow(node)
		if !ok || !traceDecisionSameWindow(start, end, projection.WindowStartTs, projection.WindowEndTs) {
			continue
		}
		matching = append(matching, node)
	}
	if len(matching) == 0 {
		return nodes
	}
	return matching
}

func traceDecisionNodeQueryWindow(node types.TraceCausalProjectionNode) (float64, float64, bool) {
	if types.TraceCausalProjectionWindowPresent(node.RankQueryWindowStartTs, node.RankQueryWindowEndTs) {
		return node.RankQueryWindowStartTs, node.RankQueryWindowEndTs, true
	}
	if types.TraceCausalProjectionWindowPresent(node.QueryWindowStartTs, node.QueryWindowEndTs) {
		return node.QueryWindowStartTs, node.QueryWindowEndTs, true
	}
	return 0, 0, false
}

func traceDecisionSameWindow(aStart, aEnd, bStart, bEnd float64) bool {
	return types.TraceCausalProjectionPrincipalValueSameWindow(aStart, aEnd, bStart, bEnd)
}

type traceDecisionContextRow struct {
	lane string
	node types.TraceCausalProjectionNode
}

// traceDecisionContextValuePresentation maps the producer-owned token class to
// a model-facing value ruler. It shares tracequery's exact token registry with
// ranking and the deterministic projection renderer, so legacy records that
// still carry Unit=ms cannot turn count-derived or mixed-unit values into
// elapsed time. This is prompt context only; it does not change the value,
// rank, lane, causal authority, or the model's conclusion.
func traceDecisionContextValuePresentation(node types.TraceCausalProjectionNode) (value, readerCalibration string) {
	for _, token := range []string{node.TypeToken, node.Object, node.Predicate} {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		switch tracequery.CausalTokenCaliberSideClass(token) {
		case tracequery.CausalCaliberSideCount:
			return fmt.Sprintf("%.3f", node.ImpactMS), "count-derived observation (not elapsed time)"
		case tracequery.CausalCaliberSideCompositeScore:
			return fmt.Sprintf("%.3f", node.ImpactMS), "mixed-unit activity index (not elapsed time or a recoverable amount; absolute high/low is undefined)"
		}
		if tracequery.CausalTokenCompositeValueWire(token) {
			return fmt.Sprintf("%.3f", node.ImpactMS), "mixed-unit activity index (not elapsed time or a recoverable amount; absolute high/low is undefined)"
		}
	}
	unit := strings.TrimSpace(node.Unit)
	if unit == "" {
		unit = "ms"
	}
	// A unit alone does not establish the scalar's ruler: legacy rank values
	// may still contain a policy cap. Keep such values without upgrading them
	// to measurements. The publication-owned marker is display-only evidence.
	calibration := "published in the stated unit; adjacent/background context only, not target-causal or recoverable time"
	if node.IsAggregateMetric() {
		calibration = "window-level background value in the stated unit; not target-causal or recoverable time"
	}
	if node.RankValueCaliber == types.TraceRankValueCaliberNativeDuration {
		calibration = "measured in the stated unit; adjacent/background context only, not target-causal or recoverable time"
		if family := types.FormatTraceFamilyMeasurement(node.FamilyMemberCount, node.FamilyMemberMaxMS, node.FamilyFoldCaliber, "en"); family != "" {
			calibration += "; " + family
		}
	}
	return fmt.Sprintf("%.3f%s", node.ImpactMS, unit), calibration
}

// traceDecisionNonCausalContextRows carries the bounded adjacent/background
// rows that the deterministic projection will publish after finalization. The
// answer model needs these rows to avoid denying evidence that the system will
// later display, while their typed lane keeps them below root-cause and
// eliminable authority. No request or answer prose participates.
func traceDecisionNonCausalContextRows(projection types.TraceCausalProjection, limit int) []traceDecisionContextRow {
	pool := make([]traceDecisionContextRow, 0, len(projection.AdjacentCauses)+len(projection.BackgroundCauses))
	for _, node := range projection.AdjacentCauses {
		pool = append(pool, traceDecisionContextRow{lane: "adjacent", node: node})
	}
	for _, node := range projection.BackgroundCauses {
		pool = append(pool, traceDecisionContextRow{lane: "background", node: node})
	}
	seen := map[string]bool{}
	out := make([]traceDecisionContextRow, 0, len(pool))
	for _, row := range pool {
		node := row.node
		if node.ImpactMS <= 0 || node.IsEvidenceBoundaryRow() ||
			(node.WithinRequestedWindow != nil && !*node.WithinRequestedWindow) {
			continue
		}
		key := row.lane + "\x00" + traceDecisionNodeIdentity(node)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, row)
	}
	if types.TraceCausalProjectionWindowPresent(projection.WindowStartTs, projection.WindowEndTs) {
		matching := make([]traceDecisionContextRow, 0, len(out))
		for _, row := range out {
			start, end, ok := traceDecisionNodeQueryWindow(row.node)
			if ok && traceDecisionSameWindow(start, end, projection.WindowStartTs, projection.WindowEndTs) {
				matching = append(matching, row)
			}
		}
		if len(matching) > 0 {
			out = matching
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].lane != out[j].lane {
			return out[i].lane < out[j].lane
		}
		if out[i].node.ImpactMS != out[j].node.ImpactMS {
			return out[i].node.ImpactMS > out[j].node.ImpactMS
		}
		return traceDecisionNodeTieBefore(out[i].node, out[j].node)
	})
	if limit > 0 && len(out) > limit {
		kept := append([]traceDecisionContextRow(nil), out[:limit]...)
		// Adjacent rows sort before background rows by design, but a global
		// cap must not turn "adjacent exists" into "background absent". Keep
		// the legacy first-N order and replace only the final row when the cap
		// would otherwise erase the entire background lane. The replacement is
		// the background lane's own highest-valued row from the same typed
		// window; no prose or label matching participates.
		hasBackground := false
		for _, row := range kept {
			if row.lane == "background" {
				hasBackground = true
				break
			}
		}
		if !hasBackground {
			for _, row := range out[limit:] {
				if row.lane == "background" {
					kept[len(kept)-1] = row
					break
				}
			}
		}
		out = kept
	}
	return out
}

// traceDecisionBusinessSpanCandidates (HMC377 E3) delegates to the one shared
// budgeted rule: the analysed thread's own phases first by their own time,
// then the dependency threads by their counted part, at most limit per tier.
// The former single re-sort by total let a dependency thread's long span and
// the wrappers around the target's work take every budgeted row.
func traceDecisionBusinessSpanCandidates(in []types.TraceCausalProjectionBusinessSpanMention, limit int) []types.TraceCausalProjectionBusinessSpanMention {
	return types.TraceBusinessSpanMentionBudgetedSelection(in, limit)
}

// traceDecisionBusinessSpanAccount renders the facts behind a business-clue
// row's total for the handoff: own time and scheduler split of an own phase,
// or the in-window span wall of a dependency row counted only inside its
// waits (HMC377 E3-R1: the wall is clipped to the query window, never the
// span's full length).
func traceDecisionBusinessSpanAccount(span types.TraceCausalProjectionBusinessSpanMention) string {
	var b strings.Builder
	if types.TraceBusinessSpanMentionOwnPhase(span) && span.SelfKnown {
		fmt.Fprintf(&b, "; own_time_not_in_child_phases=%.3fms", span.SelfMS)
		if st := span.States; st != nil {
			fmt.Fprintf(&b, "; running=%.3fms; runnable=%.3fms; sleep=%.3fms; uninterruptible=%.3fms; io_wait=%.3fms; no_scheduler_record=%.3fms",
				st.RunningMS, st.RunnableMS, st.SleepMS, st.DStateMS, st.IOWaitMS, st.UnknownMS)
		}
	}
	if types.TraceBusinessSpanMentionDependencyPart(span) {
		fmt.Fprintf(&b, "; total_counts_only_inside_the_waits_its_wakeups_ended=true; in_window_span_wall=%.3fms", span.WallMS)
	}
	return b.String()
}

// traceDecisionNodeTieBefore breaks a tie between two equally placed rows. An
// evidence id names a publication and hashes where the capture was read from, so
// only its in-publication part may order rows. Rows still tied keep publication
// order under the callers' stable sorts.
func traceDecisionNodeTieBefore(a, b types.TraceCausalProjectionNode) bool {
	return types.TraceObservationCoordinateLess(traceDecisionNodeIdentity(a), traceDecisionNodeIdentity(b))
}

func traceDecisionNodeIdentity(node types.TraceCausalProjectionNode) string {
	if id := strings.TrimSpace(node.EvidenceID); id != "" {
		return id
	}
	return fmt.Sprintf("%s\x00%s\x00%s\x00%.6f\x00%.6f\x00%.6f",
		strings.TrimSpace(node.Subject), strings.TrimSpace(node.Predicate),
		strings.TrimSpace(node.Object), node.ImpactMS, node.StartTs, node.EndTs)
}

func traceDecisionNodeKind(node types.TraceCausalProjectionNode) string {
	for _, value := range []string{node.SemanticClass, node.StateKind, node.Object, node.Predicate} {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return "runtime_candidate"
}

// traceDecisionEliminableSeatKind keeps the producer's exact typed cause kind
// visible on the decision row. StateKind remains useful for occupancy rows,
// but it is too lossy for a ranked composite seat: a
// priority_inversion_candidate whose dominant state is runnable must not be
// presented to the answer model as an ordinary runnable row. This is prompt
// display only; it does not change admission, ranking, or answer validation.
func traceDecisionEliminableSeatKind(node types.TraceCausalProjectionNode) string {
	if kind := strings.TrimSpace(node.TypeToken); kind != "" {
		return kind
	}
	return traceDecisionNodeKind(node)
}

// traceDecisionNodeIsPriorityInversionCandidate reads only producer-owned
// typed fields. The bool is the preferred carrier; TypeToken covers ranked
// aggregate rows whose state-oriented merge retained the exact cause token but
// not the duplicate display flag. Object, fix-direction and prose are
// deliberately excluded so an ordinary runnable/lock-priority row cannot be
// upgraded by inference.
func traceDecisionNodeIsPriorityInversionCandidate(node types.TraceCausalProjectionNode) bool {
	return types.TraceNodeIsPriorityInversionCandidate(node)
}

// traceDecisionWriteModelFacingDirection keeps the registry's internal
// grouping token from becoming a stronger mechanism claim in model context.
// A measured priority-inversion candidate without a typed holder/waiter row is
// a priority/dependency SUPPLY validation direction, not proof of a lock.
// Ranking, projection grouping, values, and deterministic report rendering
// continue to consume node.FixDirection unchanged.
func traceDecisionWriteModelFacingDirection(b *strings.Builder, node types.TraceCausalProjectionNode) {
	if b == nil {
		return
	}
	key, value, ok := traceDecisionModelFacingDirection(node)
	if ok {
		fmt.Fprintf(b, "; %s=`%s`", key, value)
	}
}

func traceDecisionModelFacingDirection(node types.TraceCausalProjectionNode) (key, value string, ok bool) {
	if strings.TrimSpace(node.FixDirection) == "" {
		return "", "", false
	}
	switch types.TracePriorityMechanismQualifier(node) {
	case types.TraceMechanismSameCPURunnableOverlapCandidate:
		return "validation_direction", "priority_and_scheduler_contention", true
	case types.TraceMechanismLowerPriorityDependencyCandidate:
		return "validation_direction", "priority_or_dependency_supply", true
	}
	return "fix_direction", strings.TrimSpace(node.FixDirection), true
}

// traceDecisionWritePriorityCandidateClaimEnvelope is the single concise
// model-facing semantic envelope for an unconfirmed candidate seat. It reads
// typed node fields only and remains prompt-only: no user/model/final prose is
// inspected, no gate consumes the words, and no answer is authored or edited.
func traceDecisionWritePriorityCandidateClaimEnvelope(b *strings.Builder, node types.TraceCausalProjectionNode) {
	if b == nil || !traceDecisionNodeIsPriorityInversionCandidate(node) {
		return
	}
	if types.TracePriorityMechanismQualifier(node) == types.TraceMechanismSameCPURunnableOverlapCandidate {
		b.WriteString("; scope is measured same-CPU ready/run overlap, not the full ready wait or proof of a lock, synchronous blocker, or wait for completion")
		if witness := node.PriorityOverlap.ReaderDescription(false); witness != "" {
			b.WriteString("; " + witness)
		} else {
			b.WriteString("; this row does not identify an exact pair and wakeup interval in the current evidence")
		}
		return
	}
	b.WriteString("; claim_envelope=`measured_lower_priority_dependency_supply_candidate`")
	b.WriteString("; candidate_mechanism_authority=`lower_priority_dependency_only`")
	b.WriteString("; allowed_mechanism_scope=`measured_dependency_scheduler_supply_before_downstream_wakeup`")
	b.WriteString("; not_authorized_mechanisms=`priority_inversion_occurrence,post_wakeup_delay,lock_or_holder_waiter,synchronous_blocking`")
	// These two absence facts used to be repeated as raw authority keys on
	// every candidate row. They are prompt-only, have no machine consumer, and
	// were consequently copied verbatim into customer prose. Keep the exact
	// evidence ceiling, but state it as reader language rather than teaching
	// another pair of control-field spellings. The final reader card repeats the
	// same boundary in the requested locale.
	b.WriteString("; this seat does not establish a synchronous blocker, a lock or resource holder, or a holder/waiter relation")
	b.WriteString("; conclusion_caliber=`validation_candidate`")
	if traceDecisionNodePhase(node) == "pre_wakeup_dependency" {
		b.WriteString("; priority_candidate_scope=`dependency_scheduler_supply_before_downstream_wakeup`")
		b.WriteString("; post_wakeup_preemption_authority=`not_provided_by_this_seat`")
	}
}

func traceDecisionNodeMultiplicity(node types.TraceCausalProjectionNode) (int, float64) {
	if node.FamilyMemberCount > 1 {
		maxMS := node.FamilyMemberMaxMS
		if maxMS <= 0 {
			maxMS = node.ImpactMS
		}
		return node.FamilyMemberCount, maxMS
	}
	if node.MergedCount > 1 {
		maxMS := node.MergedMaxMS
		if maxMS <= 0 {
			maxMS = node.ImpactMS
		}
		return node.MergedCount, maxMS
	}
	return 1, node.ImpactMS
}

func traceDecisionNodeSourceLane(node types.TraceCausalProjectionNode) string {
	if node.SystemSupplement {
		return "deterministic_system_supplement"
	}
	return "accepted_exploration"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
