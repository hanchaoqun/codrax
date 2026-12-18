package agent

import (
	"encoding/json"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

const explorerCompletionToolName = "emit_investigation_complete"

// Project optional completion fields from the same typed authorities used by
// emit_investigation_complete. A frame pair can still need to report a missing
// side before both measurements exist, including on a repair attempt.
//
// The input slice and its RawMessage bytes are never mutated. Malformed or
// unfamiliar schemas fail open so schema projection cannot strand the agent.
func projectExplorerCompletionOptions(ctx *types.AgentContext, schemas []llm.ToolSchema) []llm.ToolSchema {
	var omit []string
	if !explorerHasCopyableTraceRelationAuthority(ctx) {
		omit = append(omit, "relation_claims")
	}
	if ctx != nil && ctx.AnalysisIR != nil {
		if _, paired := ctx.AnalysisIR.RequestModel.RequestedTraceFramePair(); !paired {
			omit = append(omit, "missing_frame_measurement_sides")
		}
	}
	if len(omit) == 0 {
		return schemas
	}
	var out []llm.ToolSchema
	for i, schema := range schemas {
		if strings.TrimSpace(schema.Name) != explorerCompletionToolName {
			continue
		}
		projected, ok := omitJSONSchemaTopLevelProperty(schema.Parameters, omit...)
		if !ok {
			continue
		}
		if out == nil {
			out = append([]llm.ToolSchema(nil), schemas...)
		}
		out[i].Parameters = projected
	}
	if out == nil {
		return schemas
	}
	return out
}

func explorerHasCopyableTraceRelationAuthority(ctx *types.AgentContext) bool {
	// ObservationLedgerInputFromAgentContext intentionally reads the shared
	// mutable dispatch buffer. A nil Mutable means no current-dispatch typed
	// trace result can exist, and also avoids asking the context adapter to read
	// mutable-only supplement state.
	if ctx == nil || ctx.Mutable == nil {
		return false
	}
	ledger := types.CompileObservationLedger(types.ObservationLedgerInputFromAgentContext(
		ctx, types.ObservationExtractLedgerEvidenceLimit,
	))
	return len(types.CompileTraceAnswerRelationAuthoritiesFromLedger(ledger)) > 0
}

func omitJSONSchemaTopLevelProperty(raw json.RawMessage, names ...string) (json.RawMessage, bool) {
	if len(raw) == 0 || len(names) == 0 {
		return nil, false
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, false
	}
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(root["properties"], &properties); err != nil {
		return nil, false
	}
	before := len(properties)
	for _, name := range names {
		if strings.TrimSpace(name) != "" {
			delete(properties, name)
		}
	}
	if len(properties) == before {
		return nil, false
	}
	propertiesJSON, err := json.Marshal(properties)
	if err != nil {
		return nil, false
	}
	root["properties"] = propertiesJSON
	projected, err := json.Marshal(root)
	if err != nil {
		return nil, false
	}
	return json.RawMessage(projected), true
}
