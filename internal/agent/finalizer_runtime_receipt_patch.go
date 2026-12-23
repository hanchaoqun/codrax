package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

type finalizerRuntimeReceiptPatch struct {
	draft    map[string]json.RawMessage
	edits    []map[string]json.RawMessage
	index    int
	blockIDs []string
}

func newFinalizerRuntimeReceiptPatch(result types.ToolResult, call llm.ToolCall) *finalizerRuntimeReceiptPatch {
	if result.Success || result.ToolName != call.Name || result.Repair == nil || len(result.Repair.Fields) == 0 {
		return nil
	}
	const receiptField = "runtime_work_relation"
	if call.Name == "emit_answer_document" {
		p := &finalizerRuntimeReceiptPatch{draft: map[string]json.RawMessage{}}
		for _, field := range result.Repair.Fields {
			id, ok := strings.CutPrefix(field, "blocks[id=")
			if !ok {
				return nil
			}
			id, ok = strings.CutSuffix(id, "]."+receiptField)
			if !ok || id == "" || slices.Contains(p.blockIDs, id) {
				return nil
			}
			raw, _ := json.Marshal(id)
			p.blockIDs = append(p.blockIDs, id)
			p.edits = append(p.edits, map[string]json.RawMessage{"block_id": raw, "field": json.RawMessage(`"runtime_work_relation"`)})
		}
		return p
	}
	if len(result.Repair.Fields) != 1 {
		return nil
	}
	field := result.Repair.Fields[0]
	if call.Name != "emit_answer_document_patch" || result.Repair.Code != "answer_doc_patch_receipt_branch_not_published" ||
		result.Repair.Metadata["field"] != receiptField || result.Repair.Metadata["reason"] != "value_not_published" {
		return nil
	}
	p := &finalizerRuntimeReceiptPatch{blockIDs: []string{result.Repair.Metadata["block_id"]}}
	if _, err := fmt.Sscanf(field, "block_receipt_edits_v1[%d]", &p.index); err != nil ||
		json.Unmarshal(call.Params, &p.draft) != nil || json.Unmarshal(p.draft["block_receipt_edits_v1"], &p.edits) != nil ||
		p.index < 0 || p.index >= len(p.edits) {
		return nil
	}
	return p
}

func (p *finalizerRuntimeReceiptPatch) project(ctx *types.AgentContext, original llm.ToolSchema) (llm.ToolSchema, llm.Message, map[string]json.RawMessage) {
	var schema struct {
		Properties struct {
			Edits struct {
				Items struct {
					Branches []struct {
						Properties struct {
							BlockID struct {
								Enum []string `json:"enum"`
							} `json:"block_id"`
							Field struct {
								Const string `json:"const"`
							} `json:"field"`
							Value struct {
								Choices []struct {
									Properties map[string]struct {
										Const string `json:"const"`
									} `json:"properties"`
								} `json:"oneOf"`
							} `json:"value"`
						} `json:"properties"`
					} `json:"oneOf"`
				} `json:"items"`
			} `json:"block_receipt_edits_v1"`
		} `json:"properties"`
	}
	if len(p.blockIDs) > 1 && (ctx.Mode.IsWrite() || !frameAnalysisRequest(requestModelFromContext(ctx))) || json.Unmarshal(original.Parameters, &schema) != nil {
		return llm.ToolSchema{}, llm.Message{}, nil
	}
	rows := map[string]types.RuntimeWorkRelationRow{}
	captures := map[string]bool{}
	if view := types.BuildAnswerSemanticViewForAgentContext(ctx); view != nil && view.RuntimeWorkRelationContract.Active() {
		for _, row := range view.RuntimeWorkRelationContract.Rows {
			rows[row.ObservationID] = row
			captures[row.ArtifactLabel] = true
		}
	}
	choices := map[string]json.RawMessage{}
	var ids, notes []string
	for _, branch := range schema.Properties.Edits.Items.Branches {
		props := branch.Properties
		if props.Field.Const != "runtime_work_relation" {
			continue
		}
		for _, id := range p.blockIDs {
			if len(props.BlockID.Enum) > 0 && !slices.Contains(props.BlockID.Enum, id) {
				return llm.ToolSchema{}, llm.Message{}, nil
			}
		}
		for _, value := range props.Value.Choices {
			observation, conclusion := value.Properties["observation_id"].Const, value.Properties["conclusion"].Const
			row, known := rows[observation]
			if len(p.blockIDs) > 1 && (!known || conclusion == "") {
				return llm.ToolSchema{}, llm.Message{}, nil
			}
			id := fmt.Sprintf("r%d", len(ids)+1)
			ids = append(ids, id)
			choices[id], _ = json.Marshal(map[string]string{"observation_id": observation, "conclusion": conclusion})
			subject := row.Subject
			if len(captures) > 1 && row.ArtifactLabel != "" {
				subject = fmt.Sprintf("%q %s", row.ArtifactLabel, subject)
			}
			scope := ""
			if query := row.SupplementaryQuery(); query != "" {
				scope = " (supplementary query " + query + " s, not the requested total)"
			}
			notes = append(notes, fmt.Sprintf("%s: %s %s %.3fms%s; %s; %s; %s", id, subject, row.WorkLabel, row.MeasuredDurationMS, scope, conclusion, row.Credential, row.Boundary))
		}
	}
	if len(ids) == 0 {
		return llm.ToolSchema{}, llm.Message{}, nil
	}
	texts := map[string]string{}
	if base := answerDocumentPatchBaseDocumentAcrossMutableState(ctx, nil); base != nil {
		for _, b := range base.Blocks {
			if slices.Contains(p.blockIDs, b.ID) {
				texts[b.ID] = b.Text
			}
		}
	}
	var blocks strings.Builder
	required := make([]string, len(p.blockIDs))
	properties := map[string]any{}
	for i, id := range p.blockIDs {
		if len(p.blockIDs) > 1 && strings.TrimSpace(texts[id]) == "" {
			return llm.ToolSchema{}, llm.Message{}, nil
		}
		key := p.receiptKey(i)
		required[i] = key
		properties[key] = map[string]any{"type": "string", "enum": ids}
		fmt.Fprintf(&blocks, "%s (block %q): %s\n", key, id, texts[id])
	}
	params, _ := json.Marshal(map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false})
	return llm.ToolSchema{Name: original.Name, Description: "Select one exact replacement receipt per listed block.", Parameters: params},
		llm.Message{Role: "user", Content: "Repair only the listed evidence receipts. Select a row and evidence-bounded verdict independently for each block. A wakeup identifies the waker but cannot establish the waiting object or prove that rendering blocked the target. Keep the answer and citations unchanged.\nCurrent request: " + types.StripConversationPrefix(ctx.Objective) + "\n" + blocks.String() + "Current choices:\n" + strings.Join(notes, "\n")}, choices
}

func (p *finalizerRuntimeReceiptPatch) receiptKey(i int) string {
	if len(p.blockIDs) == 1 {
		return "receipt"
	}
	return fmt.Sprintf("receipt%d", i+1)
}

func (p *finalizerRuntimeReceiptPatch) expand(raw json.RawMessage, choices map[string]json.RawMessage) json.RawMessage {
	var reply map[string]string
	if json.Unmarshal(raw, &reply) != nil || len(reply) != len(p.blockIDs) {
		return json.RawMessage("{}")
	}
	for i := range p.blockIDs {
		value := choices[reply[p.receiptKey(i)]]
		if value == nil {
			return json.RawMessage("{}")
		}
		p.edits[p.index+i]["value"] = value
	}
	p.draft["block_receipt_edits_v1"], _ = json.Marshal(p.edits)
	out, _ := json.Marshal(p.draft)
	return out
}
