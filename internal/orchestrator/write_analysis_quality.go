package orchestrator

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// writeAnalysisIRQualityRejection returns a retry-worthy structural rejection
// for WriteAnalysisIR facts that are too precise to become P0 planning
// contracts without typed grounding. The check reads only the structured IR and
// verbatim raw-request evidence. It deliberately does not classify user intent
// by keywords or inspect model prose/rationale.
func writeAnalysisIRQualityRejection(ir *types.WriteAnalysisIR) string {
	return writeAnalysisIRQualityRejectionInRun(nil, ir)
}

func writeAnalysisIRQualityRejectionInRun(bus *types.BusContext, ir *types.WriteAnalysisIR) string {
	if ir == nil {
		return ""
	}
	raw := strings.TrimSpace(ir.Request.RawRequest)
	if raw == "" {
		return ""
	}
	for i, contract := range ir.Request.BehaviorContracts {
		if rejection := writeAnalysisPlacementQualityRejection(i, contract, raw); rejection != "" {
			return rejection
		}
		if reviewedReportContract(bus, raw, contract) || !ungroundedExactOperand(contract, raw) {
			continue
		}
		return fmt.Sprintf(
			"behavior_contracts[%d] id=%q uses exact operator %q with expected=%q, but that exact expected value is not present in raw_request and no grounded comparator is attached",
			i, contract.ID, contract.Operator, strings.TrimSpace(contract.Expected),
		)
	}
	return ""
}

func repairWriteAnalysisIRQuality(ir *types.WriteAnalysisIR) (*types.WriteAnalysisIR, []string) {
	return repairWriteAnalysisIRQualityInRun(nil, ir)
}

func repairWriteAnalysisIRQualityInRun(bus *types.BusContext, ir *types.WriteAnalysisIR) (*types.WriteAnalysisIR, []string) {
	if ir == nil {
		return nil, nil
	}
	raw := strings.TrimSpace(ir.Request.RawRequest)
	if raw == "" || len(ir.Request.BehaviorContracts) == 0 {
		return ir, nil
	}
	repaired := cloneWriteAnalysisIRForQualityRepair(ir)
	var repairs []string
	for i := range repaired.Request.BehaviorContracts {
		contract := &repaired.Request.BehaviorContracts[i]
		// An independently requested report has an observable even when
		// nobody knows its value in advance. Resolve this before generic
		// operand calibration can erase the whole channel.
		if reviewedReportContract(bus, raw, *contract) {
			continue
		}
		if rejection := writeAnalysisPlacementQualityRejection(i, *contract, raw); rejection != "" {
			// An incomplete or ungrounded local relation has no requirement
			// authority. Retain its meaning for planning: removing placement
			// would turn a local exclusion into an unrelated global one.
			contract.Required = false
			contract.Source = appendWriteAnalysisContractSource(contract.Source, types.WriteBehaviorContractSourcePlanningOnlyUngrounded)
			repairs = append(repairs, fmt.Sprintf("behavior_contracts[%d] id=%q authority=planning_only", i, contract.ID))
		}
		if ungroundedExactOperand(*contract, raw) || (writeAnalysisContractNeedsRequirementAuthority(*contract) &&
			!writeAnalysisContractHasRequirementAuthority(*contract, raw)) {
			// Missing grounding removes requirement authority, not the
			// model's proposed meaning (including a negative operator).
			contract.Required = false
			contract.Source = appendWriteAnalysisContractSource(contract.Source, types.WriteBehaviorContractSourcePlanningOnlyUngrounded)
			repairs = append(repairs, fmt.Sprintf("behavior_contracts[%d] id=%q authority=planning_only", i, contract.ID))
		}
	}
	if len(repairs) == 0 {
		return ir, nil
	}
	sort.Strings(repairs)
	return repaired, repairs
}

// Only a live, independently reviewed invocation can corroborate a simple
// observation without a known operand. Retain any exact comparison verbatim
// as an additional check: the authorized result is still shown on mismatch,
// but independentComparison cannot sign it. Neither a digit in argv nor a
// predicted value is evidence that the comparison passed.
func reviewedReportContract(bus *types.BusContext, raw string, c types.WriteBehaviorContract) bool {
	o := c.CommandObservation
	if o == nil || c.Source != "write_analyzer" || !types.IsHardRequiredWriteBehaviorContract(c) ||
		c.Polarity != types.WriteBehaviorPolarityExpected || c.Placement != nil || c.Comparator != nil || c.Transition != nil ||
		!(o.Channel == types.WriteCommandStdout && (c.Kind == types.WriteBehaviorStdout || c.Kind == types.WriteBehaviorCommandResult) ||
			o.Channel == types.WriteCommandExitCode && c.Kind == types.WriteBehaviorCommandResult) {
		return false
	}
	switch c.Operator {
	case types.WriteBehaviorOpSatisfies:
		if c.Expected != "" {
			return false
		}
	case types.WriteBehaviorOpEquals:
		// The existing receipt verifier compares the exact channel bytes.
	default:
		return false
	}
	return tool.ReviewedCommandReportRequested(bus, raw, o)
}

func ungroundedExactOperand(c types.WriteBehaviorContract, raw string) bool {
	expected := strings.TrimSpace(c.Expected)
	return writeAnalysisContractNeedsExactGrounding(c) && expected != "" &&
		!strings.Contains(raw, expected) && !writeBehaviorContractGroundsExactExpected(c, raw)
}

func writeAnalysisContractNeedsRequirementAuthority(contract types.WriteBehaviorContract) bool {
	return contract.Required &&
		contract.Polarity != types.WriteBehaviorPolarityObserved &&
		!types.IsExpectedOutcomeFallbackWriteBehaviorContract(contract)
}

func writeAnalysisContractHasRequirementAuthority(contract types.WriteBehaviorContract, raw string) bool {
	if expected := strings.TrimSpace(contract.Expected); expected != "" && strings.Contains(raw, expected) {
		return true
	}
	if strings.TrimSpace(contract.EvidenceRef) != "" {
		return true
	}
	if contract.Placement != nil && strings.TrimSpace(contract.Placement.EvidenceRef) != "" {
		return true
	}
	if contract.Comparator != nil {
		if strings.TrimSpace(contract.Comparator.EvidenceRef) != "" {
			return true
		}
		if expected := strings.TrimSpace(contract.Comparator.Expected); expected != "" && strings.Contains(raw, expected) {
			return true
		}
	}
	if contract.Transition != nil {
		for _, step := range contract.Transition.Steps {
			if strings.TrimSpace(step.EvidenceRef) != "" {
				return true
			}
		}
	}
	return false
}

func writeAnalysisPlacementQualityRejection(index int, contract types.WriteBehaviorContract, raw string) string {
	// Observations and planning-only proposals retain local context without
	// acquiring the completeness/grounding obligations of a required target.
	if !types.IsPlacementRequiredWriteBehaviorContract(contract) {
		return ""
	}
	p := contract.Placement
	var missing []string
	if strings.TrimSpace(string(p.Surface)) == "" {
		missing = append(missing, "placement.surface")
	}
	if strings.TrimSpace(p.Anchor) == "" {
		missing = append(missing, "placement.anchor")
	}
	if writeAnalysisPlacementExpected(contract) == "" {
		missing = append(missing, "placement.expected")
	}
	if strings.TrimSpace(string(p.Relation)) == "" {
		missing = append(missing, "placement.relation")
	}
	if writeRenderedTextRelationRequiresDelimiter(p.Relation) && strings.TrimSpace(p.Delimiter) == "" {
		missing = append(missing, "placement.delimiter")
	}
	if len(missing) > 0 {
		return fmt.Sprintf(
			"behavior_contracts[%d] id=%q carries rendered-text placement but is missing %s; placement contracts require typed surface, anchor, expected, relation, and delimiter for boundary relations",
			index, contract.ID, strings.Join(missing, ", "),
		)
	}
	if !writeAnalysisPlacementGrounded(contract, raw) {
		return fmt.Sprintf(
			"behavior_contracts[%d] id=%q carries rendered-text placement but anchor=%q and expected=%q are not both present in raw_request and no placement/contract evidence_ref is attached",
			index, contract.ID, strings.TrimSpace(p.Anchor), writeAnalysisPlacementExpected(contract),
		)
	}
	return ""
}

func writeAnalysisPlacementExpected(contract types.WriteBehaviorContract) string {
	if contract.Placement != nil {
		if expected := strings.TrimSpace(contract.Placement.Expected); expected != "" {
			return expected
		}
	}
	return strings.TrimSpace(contract.Expected)
}

func writeRenderedTextRelationRequiresDelimiter(relation types.WriteRenderedTextRelation) bool {
	switch relation {
	case types.WriteRenderedTextSuffixBeforeDelimiter,
		types.WriteRenderedTextPrefixAfterDelimiter,
		types.WriteRenderedTextBetweenAnchorAndDelimiter:
		return true
	default:
		return false
	}
}

func writeAnalysisPlacementGrounded(contract types.WriteBehaviorContract, raw string) bool {
	if strings.TrimSpace(contract.EvidenceRef) != "" {
		return true
	}
	if contract.Placement == nil {
		return true
	}
	if strings.TrimSpace(contract.Placement.EvidenceRef) != "" {
		return true
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	anchor := strings.TrimSpace(contract.Placement.Anchor)
	expected := writeAnalysisPlacementExpected(contract)
	return anchor != "" && expected != "" && strings.Contains(raw, anchor) && strings.Contains(raw, expected)
}

func writeAnalysisContractNeedsExactGrounding(contract types.WriteBehaviorContract) bool {
	if !contract.Required || contract.Polarity == types.WriteBehaviorPolarityObserved {
		return false
	}
	switch contract.Operator {
	case types.WriteBehaviorOpEquals, types.WriteBehaviorOpNotEquals,
		types.WriteBehaviorOpContains, types.WriteBehaviorOpNotContains,
		types.WriteBehaviorOpExists, types.WriteBehaviorOpNotExists,
		types.WriteBehaviorOpRaises, types.WriteBehaviorOpNotRaises,
		types.WriteBehaviorOpReturns:
		return true
	default:
		return false
	}
}

func writeBehaviorContractGroundsExactExpected(contract types.WriteBehaviorContract, rawRequest string) bool {
	if strings.TrimSpace(contract.EvidenceRef) != "" {
		return true
	}
	if contract.Placement != nil && strings.TrimSpace(contract.Placement.EvidenceRef) != "" {
		return true
	}
	return writeBehaviorComparatorGroundsExactExpected(contract.Comparator, rawRequest)
}

func writeBehaviorComparatorGroundsExactExpected(c *types.WriteBehaviorComparator, rawRequest string) bool {
	if c == nil {
		return false
	}
	if evidenceRef := strings.TrimSpace(c.EvidenceRef); evidenceRef != "" {
		return true
	}
	expected := strings.TrimSpace(c.Expected)
	return expected != "" && strings.Contains(rawRequest, expected)
}

func cloneWriteAnalysisIRForQualityRepair(ir *types.WriteAnalysisIR) *types.WriteAnalysisIR {
	if ir == nil {
		return nil
	}
	repaired := *ir
	repaired.Request.ScopeAnchors = slices.Clone(ir.Request.ScopeAnchors)
	repaired.Request.Constraints = slices.Clone(ir.Request.Constraints)
	repaired.Request.ExpectedOutcomes = slices.Clone(ir.Request.ExpectedOutcomes)
	repaired.PitfallsApplied = slices.Clone(ir.PitfallsApplied)
	repaired.PrescanFiles = slices.Clone(ir.PrescanFiles)
	repaired.RepoFacts.Manifests = slices.Clone(ir.RepoFacts.Manifests)
	repaired.PhaseProposal.Phases = slices.Clone(ir.PhaseProposal.Phases)
	for i := range repaired.PhaseProposal.Phases {
		repaired.PhaseProposal.Phases[i].RoughTargetPaths = slices.Clone(ir.PhaseProposal.Phases[i].RoughTargetPaths)
	}
	repaired.Request.BehaviorContracts = slices.Clone(ir.Request.BehaviorContracts)
	if len(ir.Request.BehaviorContracts) > 0 {
		for i, contract := range ir.Request.BehaviorContracts {
			if contract.CommandObservation != nil {
				command := *contract.CommandObservation
				command.Argv = slices.Clone(command.Argv)
				repaired.Request.BehaviorContracts[i].CommandObservation = &command
			}
			if contract.Transition != nil {
				transition := *contract.Transition
				transition.Steps = slices.Clone(transition.Steps)
				repaired.Request.BehaviorContracts[i].Transition = &transition
			}
			if contract.Placement != nil {
				placement := *contract.Placement
				repaired.Request.BehaviorContracts[i].Placement = &placement
			}
			if contract.Comparator != nil {
				comparator := *contract.Comparator
				repaired.Request.BehaviorContracts[i].Comparator = &comparator
			}
		}
	}
	return &repaired
}

func appendWriteAnalysisContractSource(source, marker string) string {
	source = strings.TrimSpace(source)
	marker = strings.TrimSpace(marker)
	if marker == "" {
		return source
	}
	if source == "" {
		return marker
	}
	for _, part := range strings.Split(source, ";") {
		if strings.TrimSpace(part) == marker {
			return source
		}
	}
	return source + ";" + marker
}
