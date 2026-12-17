package orchestrator

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Local to one write-analysis phase (including retries), not the bus history.
// A successful retry owns its contracts; only an exhausted fallback needs
// this marker. Never replay an invocation or authorize edits from a rejection.
type writeAnalysisCommandGaps []string

func (g *writeAnalysisCommandGaps) collect(results []types.ToolResult) {
	for _, result := range results {
		if result.ToolName != "emit_write_analysis" || result.Success {
			continue
		}
		for _, quote := range result.UnresolvedCommandMentions {
			if !slices.Contains(*g, quote) {
				*g = append(*g, quote)
			}
		}
	}
}

func (g writeAnalysisCommandGaps) attach(r *types.WriteRequestModel) {
	for _, quote := range g {
		if quote == "" || strings.Count(r.RawRequest, quote) != 1 {
			continue
		}
		if len(r.BehaviorContracts) >= types.MaxWriteBehaviorContracts {
			// The unresolved set already blocks completion. Make the
			// disclosure explicit rather than truncating silently downstream.
			r.Task.Summary += " (additional unresolved command mentions exceed the contract budget)"
			break
		}
		id := fmt.Sprintf("unresolved-command-%d", len(r.BehaviorContracts)+1)
		r.Constraints = append(r.Constraints, types.WriteConstraint{Kind: types.WriteConstraintUnresolvedCommand, Target: id, Note: quote})
		r.BehaviorContracts = append(r.BehaviorContracts, types.WriteBehaviorContract{
			ID: id, Kind: types.WriteBehaviorCommandResult, Required: true,
			Operator: types.WriteBehaviorOpSatisfies, Polarity: types.WriteBehaviorPolarityExpected,
			Source:             "write_analysis_unresolved",
			Subject:            "Independent command outcome needs clarification; not an instruction to execute or change files.",
			CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandUnspecified, UnresolvedRequestQuote: quote},
		})
	}
}
