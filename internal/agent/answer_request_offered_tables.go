package agent

import (
	"encoding/json"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// AnswerRequestMeasurementTables is the §391 B2 instrument check of one
// answer request: the trace_query observation ids that carry a measurement
// table in the request's current contract, those the request's messages name
// (as a whole token), and those it names that its answer schema neither
// offers nor maps, through the one window-table twin decision, to an offered
// selector. It is a check for the gate and the tests; nothing in a request
// depends on it.
type AnswerRequestMeasurementTables struct {
	TableIDs        []string
	Named           []string
	ShownNotOffered []string
}

func answerRequestMeasurementTables(ctx *types.AgentContext, messages []llm.Message, tools []llm.ToolSchema) AnswerRequestMeasurementTables {
	var out AnswerRequestMeasurementTables
	if ctx == nil {
		return out
	}
	contract := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromAgentContext(ctx, types.ObservationPromptRecordLimit))
	if contract == nil {
		return out
	}
	var text strings.Builder
	for _, message := range messages {
		text.WriteString(message.Content)
		text.WriteByte('\n')
	}
	shown := text.String()
	offered := map[string]bool{}
	for _, tool := range tools {
		var root any
		if err := json.Unmarshal(tool.Parameters, &root); err != nil {
			continue
		}
		definitions, _ := root.(map[string]any)["$defs"].(map[string]any)
		answerRequestSchemaIdentities(root, "", "", definitions, func(property, value, _ string) {
			if property == "observation_id" {
				offered[value] = true
			}
		})
	}
	views := map[string][]types.RuntimeMeasurementView{}
	for _, table := range contract.Tables {
		id := table.ObservationID
		if !strings.HasPrefix(id, "trace_query:") {
			continue
		}
		if _, known := views[id]; !known {
			out.TableIDs = append(out.TableIDs, id)
		}
		views[id] = append(views[id], table.View)
	}
	for _, id := range out.TableIDs {
		if !answerRequestContainsToken(shown, id) {
			continue
		}
		out.Named = append(out.Named, id)
		if offered[id] {
			continue
		}
		mapped := len(views[id]) > 0
		for _, view := range views[id] {
			rep, _ := contract.OfferedSelector(id, view)
			mapped = mapped && rep != id && offered[rep]
		}
		if !mapped {
			out.ShownNotOffered = append(out.ShownNotOffered, id)
		}
	}
	return out
}
