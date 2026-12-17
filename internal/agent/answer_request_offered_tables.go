package agent

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// AnswerRequestMeasurementTables is the §391 B2 instrument check of one
// answer request: the trace_query observation ids that carry a measurement
// table in the contract of the input the request was built from
// (answerRequestObservedLedgerInput), those the request's messages name
// (as a whole token), and those it names that its answer schema neither
// offers nor maps, through the one window-table twin decision, to an offered
// selector. It is a check for the gate and the tests; nothing in a request
// depends on it.
//
// NamedTwins (§391 B1/N-7) is stricter: the observation ids the request names
// (as a whole token) that the one window-table twin decision names as a later
// witness of a table — with or without a measurement table of their own. A
// request that lists one selector per typed identity names none of them.
type AnswerRequestMeasurementTables struct {
	TableIDs        []string
	Named           []string
	ShownNotOffered []string
	NamedTwins      []string
}

// AnswerRequestCallCapacityStamps is the §391 B2 instrument check of the
// call-level truncation fact in one answer request: the trace_query calls
// (publications) of the input the request was built from
// (answerRequestObservedLedgerInput) a record of which holds its call's typed
// capacity stamp;
// those the request names; those whose query_record line in the request's
// trace-file unit carries the fact; and those the request names on no line
// that also carries the fact (required: none). It reads the request's text
// for an observer only; nothing in a request depends on it.
type AnswerRequestCallCapacityStamps struct {
	Stamped         []string
	Named           []string
	LineStated      []string
	NamedNotVisible []string
}

// answerRequestObservedLedgerInput is the ledger input an observed request
// presents: the input its dispatch's dynamic context was built from, as the
// evaluator kept it for its observer (integration fix-up, review FACES-2 /
// BYTES-1 / CR-2). The dispatch resets its running tool-result buffer after
// the request's messages are built and before the observer runs, so the
// agent context read at observation time can lack a call the request
// presents (a result Turn A dropped that only the previous dispatch's buffer
// still held: §391 T3, F-P1). The instrument reads the request's own set;
// only a dispatch that kept none falls back to the context.
func answerRequestObservedLedgerInput(eval any, ctx *types.AgentContext) types.ObservationLedgerInput {
	if owner, ok := eval.(interface {
		observedRequestLedgerInput() (types.ObservationLedgerInput, bool)
	}); ok {
		if input, kept := owner.observedRequestLedgerInput(); kept {
			return input
		}
	}
	return types.ObservationLedgerInputFromAgentContext(ctx, types.ObservationPromptRecordLimit)
}

func answerRequestText(messages []llm.Message) string {
	var text strings.Builder
	for _, message := range messages {
		text.WriteString(message.Content)
		text.WriteByte('\n')
	}
	return text.String()
}

func answerRequestCallCapacityStamps(input types.ObservationLedgerInput, messages []llm.Message) AnswerRequestCallCapacityStamps {
	var out AnswerRequestCallCapacityStamps
	seen := map[string]bool{}
	for _, results := range [][]types.ToolResult{input.ToolResults, input.SystemTraceSupplementResults} {
		for _, result := range results {
			if !result.Success || result.ToolName != "trace_query" {
				continue
			}
			for _, r := range result.Observations {
				publication, _, found := strings.Cut(strings.TrimSpace(r.ID), "#")
				if !found || !strings.HasPrefix(publication, "trace_query:") || seen[publication] || !r.TraceQueryCallCapacityStamped() {
					continue
				}
				seen[publication] = true
				out.Stamped = append(out.Stamped, publication)
			}
		}
	}
	if len(out.Stamped) == 0 {
		return out
	}
	lines := strings.Split(answerRequestText(messages), "\n")
	for _, publication := range out.Stamped {
		named, visible, stated := false, false, false
		for _, line := range lines {
			if !answerRequestContainsToken(line, publication) {
				continue
			}
			named = true
			if strings.Contains(line, types.TraceQueryCallCapacityStampNote) {
				visible = true
				stated = stated || strings.HasPrefix(line, "- query_record=`"+publication+"`")
			}
		}
		if named {
			out.Named = append(out.Named, publication)
		}
		if stated {
			out.LineStated = append(out.LineStated, publication)
		}
		if named && !visible {
			out.NamedNotVisible = append(out.NamedNotVisible, publication)
		}
	}
	return out
}

func answerRequestMeasurementTables(input types.ObservationLedgerInput, messages []llm.Message, tools []llm.ToolSchema) AnswerRequestMeasurementTables {
	var out AnswerRequestMeasurementTables
	contract := types.BuildRuntimeMeasurementContract(input)
	shown := answerRequestText(messages)
	var twins map[string]string
	if contract != nil {
		twins = contract.TraceWindowTableRecordTwins()
	} else {
		twins = types.TraceWindowTableRecordTwinsFor(input)
	}
	for _, results := range [][]types.ToolResult{input.ToolResults, input.SystemTraceSupplementResults} {
		for _, result := range results {
			for _, r := range result.Observations {
				if _, twin := twins[r.ID]; twin && answerRequestContainsToken(shown, r.ID) && !slices.Contains(out.NamedTwins, r.ID) {
					out.NamedTwins = append(out.NamedTwins, r.ID)
				}
			}
		}
	}
	if contract == nil {
		return out
	}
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
