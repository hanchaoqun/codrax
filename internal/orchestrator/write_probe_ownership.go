package orchestrator

import (
	"reflect"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// A queue item requests work; it is not permission to associate every
// outstanding contract with the only new probe. Keep the emitter's explicit
// bindings. Only complete a binding with a compatible, unambiguous owner.
// This happens before cumulative stamping, so never consume a purported
// source from the emitted follow-up, nor infer one from code or prose.
func (o *Orchestrator) proofProbeAdditions(run *types.WriteWorkflowRun, criteria []string, plan *types.ChangePlan) []string {
	refs := proofFollowupContractRefsFromCriteria(criteria, plan)
	if len(refs) == 0 {
		return nil
	}
	var source *types.ChangePlan
	if live := o.writeFinalReportAppliedPlanIDs(run); len(live) != 0 {
		active := writeflow.CurrentProofPlanningBatch(run, false)
		if active == nil {
			return nil
		}
		id, ok := writeflow.ProofFollowupSource(run, *active)
		batch := activeWorkflowBatchForUpdate(run, id)
		if !ok || id == "" || batch == nil || !slices.Contains(live, batch.PlanID) || batch.PlanID == plan.ID {
			return nil
		}
		source = o.loadDurablePlanArtifact(batch.PlanID)
		if _, ok := verificationSourcePlanDelivery(source); !ok || source.BehaviorContractGeneration != plan.BehaviorContractGeneration {
			return nil
		}
	}
	probe := plan.VerificationProbes[0]
	targets := dedupTrimControllerStrings(probe.ChangedSymbolRefs)
	if len(targets) == 0 {
		// A generated symbol cannot be evidence for another generated ref.
		// Retain legacy single-file completion only for file-level work.
		if paths := planSourceRepairPaths(plan, 2); len(paths) == 1 {
			path := "path:" + paths[0]
			requested := proofFollowupChangedSymbolRefsFromCriteria(criteria)
			if len(requested) == 0 || slices.Equal(requested, []string{path}) {
				targets = []string{path}
			}
		}
	}
	slices.Sort(targets)
	var out []string
	for _, ref := range refs {
		if !slices.Contains(probe.ContractRefs, ref) && ownsProofProbeRef(plan, source, ref, targets, criteria) {
			out = append(out, ref)
		}
	}
	return out
}

func ownsProofProbeRef(plan, source *types.ChangePlan, ref string, targets, criteria []string) bool {
	if len(targets) == 0 {
		return false
	}
	match := false
	if source != nil {
		// Match the entire definition, not a same-spelled ID from an older
		// generation. Native method identity is not a probe target.
		before, after := proofContractDefinition(source, ref), proofContractDefinition(plan, ref)
		if before == nil || !reflect.DeepEqual(before, after) {
			return false
		}
		for _, prior := range source.VerificationProbes {
			if slices.Contains(prior.ContractRefs, ref) {
				owners := dedupTrimControllerStrings(prior.ChangedSymbolRefs)
				slices.Sort(owners)
				if !slices.Equal(targets, owners) {
					return false
				}
				match = true
			}
		}
		for _, obs := range source.ProjectTestObservations {
			if slices.Contains(obs.ContractRefs, ref) && !match {
				return false
			}
		}
	}
	for _, row := range criteria {
		if !slices.Contains(proofCriterionRefs(row, "contract_ref"), ref) {
			continue
		}
		if slices.Contains(proofCriterionRefs(row, "code"), types.VerificationProjectTestAssertionNotObservedReasonCode) {
			return false
		}
		paths := append(proofCriterionRefs(row, "path"), proofCriterionRefs(row, "paths")...)
		for _, path := range paths {
			if !slices.Contains(targets, "path:"+path) {
				return false
			}
		}
		for _, symbol := range proofCriterionRefs(row, "symbol") {
			if !slices.Contains(targets, symbol) {
				return false
			}
			match = match || len(paths) == 1 && !strings.HasPrefix(symbol, "path:")
		}
	}
	return match || len(targets) == 1 && strings.HasPrefix(targets[0], "path:")
}

func proofContractDefinition(plan *types.ChangePlan, id string) *types.WriteBehaviorContract {
	var found *types.WriteBehaviorContract
	for _, contract := range types.ResolveChangePlanBehaviorContractIDs(plan).Contracts {
		if contract.ID == id {
			if found != nil {
				return nil
			}
			found = &contract
		}
	}
	return found
}
