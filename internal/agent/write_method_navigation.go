package agent

import (
	"slices"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func withWriteMethodNavigation(ctx *types.AgentContext, schemas []llm.ToolSchema, emit string) []llm.ToolSchema {
	if ctx == nil {
		return schemas
	}
	// Teach one copy even if both planning transports are offered. A
	// skeleton-only turn owns the same project_test_observations fields.
	if emit == emitChangePlanToolName && !slices.ContainsFunc(schemas, func(s llm.ToolSchema) bool { return s.Name == emit }) {
		emit = emitPlanSkeletonToolName
	}
	for i, schema := range schemas {
		if schema.Name != emit {
			continue
		}
		methods := tool.CurrentWriteMethodNavigation(types.ToolBusContext(ctx, ctx.AgentName))
		if methods == "" {
			return schemas
		}
		out := append([]llm.ToolSchema(nil), schemas...)
		hint := "For a caller result, cite the line inside the method checking that input and result (including inside loops) as evidence_ref. Imports can support setup, not the assertion."
		if emit == emitChangePlanToolName || emit == emitPlanSkeletonToolName {
			hint = "Map only inspected checks, not setup. For unchanged tests, copy both fields of a matching candidate if shown; keep the full module.Class in assertion_suite. Proposed spellings only; current runner results take precedence."
		}
		out[i].Description += " Read unittest declarations (navigation, not proof): " + methods + ". " + hint
		return out
	}
	return schemas
}
