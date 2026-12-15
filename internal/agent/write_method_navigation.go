package agent

import (
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func withWriteMethodNavigation(ctx *types.AgentContext, schemas []llm.ToolSchema, emit string) []llm.ToolSchema {
	if ctx == nil {
		return schemas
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
		if emit == "emit_change_plan" {
			hint = "Map only inspected checks, not setup. Raw suite = module.Class; raw assertion_id = method only. For nested unittest prefix each once with python/unittest@<working_dir>::."
		}
		out[i].Description += " Read unittest declarations (navigation, not proof): " + methods + ". " + hint
		return out
	}
	return schemas
}
