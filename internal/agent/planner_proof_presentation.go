package agent

import (
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// This is a reader projection of the current dispatch, not a new proof
// format or a grant. Legacy controller criteria stay durable and unchanged.
type plannerProofPresentation struct {
	batch *types.WriteWorkflowBatch
	grant *types.NativeTestRegistrationAuthorization
	spent map[string]bool
}

// nil preserves ordinary implementation planning. For an already-applied
// delivery, the original request is history: only an addressed, outstanding
// caller criterion needs a new invocation. An empty set asserts no success.
func plannerMissingCallerTargets(ctx *types.AgentContext) map[string]bool {
	run := ctx.Mutable.WriteWorkflowRun()
	if run == nil {
		return nil
	}
	proof := currentPlannerProofPresentation(ctx, run)
	if proof == nil {
		batch := currentWriteBatch(run)
		if batch == nil || strings.TrimSpace(batch.Purpose) == "verification_proof_followup" ||
			strings.TrimSpace(batch.Purpose) == "impact_and_verification_proof_followup" {
			return map[string]bool{}
		}
		return nil
	}
	missing := map[string]bool{}
	if !proof.grant.AssertionRepairOnly() {
		for _, row := range proof.batch.SuccessCriteria {
			if target, ok := types.ParseProofCallerCriterion(row); ok && !proof.spent[target] {
				missing[target] = true
			}
		}
	}
	return missing
}

// A closed read budget does not change the proof routes. Recheck the
// dispatch on each turn: the grant may have been revoked since the prompt.
func plannerRegistrationAvailable(ctx *types.AgentContext) bool {
	if ctx == nil || ctx.Mutable == nil {
		return false
	}
	proof := currentPlannerProofPresentation(ctx, ctx.Mutable.WriteWorkflowRun())
	return proof != nil && proof.grant != nil
}

func plannerNativeRegistrationFor(ctx *types.AgentContext, run *types.WriteWorkflowRun) *types.NativeTestRegistrationAuthorization {
	if ctx == nil || ctx.Mutable == nil || run == nil || ctx.RepoRoot == "" {
		return nil
	}
	g := ctx.Mutable.NativeTestRegistrationAuthorization()
	if g == nil || g.RepositoryRoot != ctx.RepoRoot || g.RunID != run.RunID || g.BatchID != run.ActiveBatchID {
		return nil
	}
	return g
}

func currentPlannerProofPresentation(ctx *types.AgentContext, run *types.WriteWorkflowRun) *plannerProofPresentation {
	batch := plannerProofFollowupBatch(ctx, run)
	if batch == nil {
		return nil
	}
	v := &plannerProofPresentation{batch: batch, grant: plannerNativeRegistrationFor(ctx, run)}
	for _, c := range tool.SpentProofCallers(types.ToolBusContext(ctx, ctx.AgentName)) {
		if v.spent == nil {
			v.spent = make(map[string]bool)
		}
		v.spent[c.Target] = true
	}
	return v
}

func (v *plannerProofPresentation) ownsCriterion(row string) bool {
	if v == nil {
		return false
	}
	for _, current := range v.batch.SuccessCriteria {
		if row == current {
			return true
		}
	}
	return false
}

func (v *plannerProofPresentation) reviewedAssertionsVisible() bool {
	if v.grant == nil || v.grant.AssertionRepairOnly() {
		return false
	}
	for _, row := range v.batch.SuccessCriteria {
		if c, ok := types.ParseProofBehaviorCriterion(row); ok && v.grant.ReviewedAssertion(c.Ref) != types.ReviewedAssertionUnknown {
			return true
		}
	}
	return false
}

// Only a controller-shaped behavior obligation for an exact contract in the
// private grant gets a more specific evidence requirement. An unrecognized
// or probe-only row keeps its original wording. No task or answer prose is
// read, and this projection is never consumed by a validation gate.
func (v *plannerProofPresentation) criterion(row string) string {
	if v != nil && len(v.spent) > 0 {
		if target, ok := types.ParseProofCallerCriterion(row); ok && v.spent[target] {
			return "Call already observed for " + target + ". Do not replay. Check assertion evidence separately."
		}
	}
	if v == nil || v.grant == nil {
		return row
	}
	criterion, ok := types.ParseProofBehaviorCriterion(row)
	if !ok {
		return row
	}
	fields := strings.Fields(row)
	id, required := criterion.Ref, criterion.Required
	for _, contract := range v.grant.Contracts {
		if id != "" && id == contract.ID {
			fields[required] = "fresh_verification_evidence_required=true"
			if contract.CommandObservation != nil {
				fields[required] = "independent_command_receipt_required=true"
			} else if contract.IndependentFunctions != nil {
				fields[required] = "automatic_source_check_only=true"
			} else if v.grant.AssertionRepairOnly() && !slices.Contains(v.grant.AssertionRepairRefs(), id) {
				fields[required] = "outside_registration_scope=true"
			} else if !v.grant.AssertionRepairOnly() {
				switch v.grant.ReviewedAssertion(id) {
				case types.ReviewedSourceUnresolved:
					fields[required] = "source_line_unresolved=true"
				case types.ReviewedProbeAssertion:
					fields[required] = "probe_assertion_unverified=true"
				case types.ReviewedNativeAssertion:
					fields[required] = "native_assertion_unverified=true"
				case types.ReviewedAssertionUnbound:
					fields[required] = "assertion_unbound=true"
				}
			}
			// Older criteria use evidence_ref as the obligation ID. Only
			// the current grant can supply the actual source coordinate.
			ledger := !criterion.Legacy && slices.Contains(fields, "source=verification_proof_ledger")
			if loc, ok := types.ParseAnswerSourceLocationSurface(contract.EvidenceRef); ok {
				out := fields[:0]
				for _, f := range fields {
					if f != "evidence_ref="+id && !(ledger && f == "evidence_ref=change_plan_behavior_contract") {
						out = append(out, f)
					}
				}
				if criterion.Legacy {
					out = append(out, "contract_ref="+id)
				}
				if file, _, function := contract.PythonFunctionSubject(); function && file == loc.File {
					fields = append(out, "analysis_support="+contract.EvidenceRef)
				} else if v.grant.ReviewedAssertion(id) == types.ReviewedSourceUnresolved {
					fields = append(out, "original_source_ref="+contract.EvidenceRef)
				} else {
					fields = append(out, "source_ref="+contract.EvidenceRef)
				}
			}
			if c := contract.Comparator; contract.CommandObservation == nil && c != nil && c.Relation == types.WriteBehaviorComparatorSameAs && c.EvidenceRef != contract.EvidenceRef {
				if _, ok := types.ParseAnswerSourceLocationSurface(c.EvidenceRef); ok {
					fields = append(fields, "comparison_ref="+c.EvidenceRef)
				}
			}
			if ledger {
				for i, f := range fields {
					if strings.HasPrefix(f, "impact_obligation=verification-proof-ledger:") {
						fields[i] = strings.ReplaceAll(f, "\x00", `\u0000`)
					}
				}
			}
			return strings.Join(fields, " ")
		}
	}
	return row
}
