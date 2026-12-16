package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Keep the rejected full draft local. A summary strength is a model decision,
// not a typo correction: offer only strengths allowed by the current ledger.
type frameCaliberPatch struct {
	draft   map[string]json.RawMessage
	blocks  []json.RawMessage
	summary map[string]json.RawMessage
	index   int
	choices []types.TraceCausalClaimCaliber
	schema  llm.ToolSchema
	message llm.Message
}

func newFrameCaliberPatch(ctx *types.AgentContext, call llm.ToolCall, result types.ToolResult) *frameCaliberPatch {
	if result.Success || call.Name != "emit_answer_document" || result.ToolName != call.Name || result.Repair == nil ||
		ctx.Mode.IsWrite() || !frameAnalysisRequest(requestModelFromContext(ctx)) {
		return nil
	}
	var path string
	switch result.Repair.Code {
	case tool.InvalidTraceCaliber:
		if len(result.Repair.Fields) != 1 {
			return nil
		}
		path = result.Repair.Fields[0]
	case toolRepairCodeToolParamsSchemaInvalid:
		path = strings.TrimPrefix(call.ParamSchemaValidationPath, "$.")
	default:
		return nil
	}
	index, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(path, "blocks["), "].trace_causal_claim_caliber"))
	if err != nil || path != fmt.Sprintf("blocks[%d].trace_causal_claim_caliber", index) {
		return nil
	}
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	if view == nil || !view.TraceCausalClaimContract.Active() {
		return nil
	}
	p := projectFrameCaliberPatch(call.Params, index, view.TraceCausalClaimContract)
	if p != nil {
		p.message.Content += "\nCurrent request:\n" + types.StripConversationPrefix(ctx.Objective)
	}
	return p
}

func projectFrameCaliberPatch(raw json.RawMessage, index int, contract *types.TraceCausalClaimContract) *frameCaliberPatch {
	p := &frameCaliberPatch{index: index, choices: contract.Allowed}
	if json.Unmarshal(raw, &p.draft) != nil || json.Unmarshal(p.draft["blocks"], &p.blocks) != nil || index < 0 || index >= len(p.blocks) ||
		json.Unmarshal(p.blocks[index], &p.summary) != nil || string(p.summary["kind"]) != `"summary"` {
		return nil
	}
	const key = "trace_causal_claim_caliber"
	params, _ := json.Marshal(map[string]any{"type": "object", "additionalProperties": false, "required": []string{key}, "properties": map[string]any{
		key: map[string]any{"type": "string", "enum": p.choices},
	}})
	p.schema = llm.ToolSchema{Name: "emit_answer_document", Description: "Correct only the principal summary's trace_causal_claim_caliber. The complete document will be checked again.", Parameters: params}
	p.message = llm.Message{Role: "user", Content: fmt.Sprintf("Select the strength actually asserted by the saved summary. The allowed ceiling %q does not establish a cause. Keep unproven candidates bounded. Do not upgrade a claim or rewrite the report.\nSummary: %s", contract.Ceiling, p.blocks[index])}
	return p
}

func (p *frameCaliberPatch) expand(raw json.RawMessage) json.RawMessage {
	const key = "trace_causal_claim_caliber"
	var fields map[string]types.TraceCausalClaimCaliber
	if json.Unmarshal(raw, &fields) != nil || len(fields) != 1 || !slices.Contains(p.choices, fields[key]) {
		return json.RawMessage("{}")
	}
	summary, blocks, draft := maps.Clone(p.summary), slices.Clone(p.blocks), maps.Clone(p.draft)
	summary[key], _ = json.Marshal(fields[key])
	blocks[p.index], _ = json.Marshal(summary)
	draft["blocks"], _ = json.Marshal(blocks)
	out, _ := json.Marshal(draft)
	return out
}
