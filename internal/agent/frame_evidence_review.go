package agent

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	promptctx "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A read changes the presentation of this dispatch only. It neither runs
// trace_query again nor publishes a new observation, selection or authority.
var readFrameEvidence = llm.ToolSchema{
	Name:        "read_frame_evidence",
	Description: "Call alone to reopen the omitted details of this frame from the same investigation before deciding. No new query. Use for unresolved details, conflicts or missing locators. Use trace_query in exploration for a different scope.",
	Parameters:  json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
}

type frameBundleHistory struct {
	id, full, review      string
	restore               bool
	initialUser, followup string
}

// The attachment head is navigation. Once the scoped bundle is available,
// retain the request, saved facts, directives and other evidence verbatim.
// Only the canonical renderer gives us a typed section boundary.
func (h *frameBundleHistory) prepareFollowup(pc *types.PromptContext, messages []llm.Message) {
	sections := slices.Clone(pc.UserSections)
	for i, section := range sections {
		if section.Title != promptctx.SectionAttachedPerfTrace {
			continue
		}
		sections[i].Content = "Attachment preview already shown. Use the scoped trace_query results below and query the same capture for missing raw lines. Preview omissions prove no absence."
		if len(sections[i].Content) >= len(section.Content) {
			return
		}
		for _, m := range messages {
			if m.Role == "user" {
				h.initialUser = m.Content
				h.followup = promptctx.ToMessages(&types.PromptContext{UserSections: sections})[0].Content
				return
			}
		}
	}
}

func (h frameBundleHistory) projectFollowup(messages []llm.Message) []llm.Message {
	for i, m := range messages {
		if m.Role == "user" && m.Content == h.initialUser && len(m.ContentParts) == 0 {
			out := slices.Clone(messages)
			out[i].Content = h.followup
			return out
		}
	}
	return messages
}

// Keep the first exposure and the durable transcript intact. In later
// requests substitute only the exact preflight result, never a fresh query.
func (h frameBundleHistory) project(messages []llm.Message) ([]llm.Message, bool) {
	for i, m := range messages {
		if m.Role != "tool" || m.ToolCallID != h.id || len(m.ContentParts) > 0 {
			continue
		}
		content := h.review
		if m.Content != h.full {
			if !strings.HasPrefix(m.Content, "[earlier tool result elided") {
				continue
			}
			content = "Earlier frame bundle elided. Call read_frame_evidence alone for the original result."
		}
		if h.restore {
			content = h.full
		}
		out := slices.Clone(messages)
		out[i].Content = content
		return out, !h.restore
	}
	return messages, false
}

type frameEvidenceReview struct {
	pair                 *pairEvidencePages
	optional             map[string]bool
	familyCount          int
	publication          string
	shortIDs, receiptIDs *strings.Replacer
	details              []frameDetail
	requested            []string
	limit                int
}

// One frame publication per dispatch. Only complete quoted coordinates
// from its accepted rows are addressable. A different query with the same
// suffix is neither abbreviated nor admitted by the reverse mapping.
func (r *frameEvidenceReview) bindObservationIDs(publication string, records []types.ObservationRecord) {
	var display, receipts []string
	for _, row := range records {
		suffix, ok := strings.CutPrefix(row.ID, publication+"#")
		if !ok {
			continue
		}
		key := "frame#" + suffix
		id, _ := json.Marshal(row.ID)
		alias, _ := json.Marshal(key)
		display = append(display, string(id), string(alias), "`"+row.ID+"`", "`"+key+"`")
		receipts = append(receipts, `"observation_id":`+string(alias), `"observation_id":`+string(id))
	}
	r.publication = publication
	r.shortIDs = strings.NewReplacer(display...)
	r.receiptIDs = strings.NewReplacer(receipts...)
}

func (r *frameEvidenceReview) projectSchemas(tools []llm.ToolSchema) []llm.ToolSchema {
	if r == nil || r.shortIDs == nil || len(tools) != 1 || tools[0].Name != "emit_answer_document" {
		return tools
	}
	wire := slices.Clone(tools)
	wire[0].Parameters = json.RawMessage(r.shortIDs.Replace(string(tools[0].Parameters)))
	return wire
}

// Restore only observation_id fields before local validation. Keep the
// original JSON on parse failures, including truncated calls. Never
// decode and re-encode a whole submission or rewrite its narrative.
func (r *frameEvidenceReview) restoreReceipt(call *llm.ToolCall) {
	if r == nil || r.receiptIDs == nil || !bytes.Contains(call.Params, []byte("frame#")) {
		return
	}
	var raw bytes.Buffer
	if json.Compact(&raw, call.Params) != nil {
		return
	}
	call.Params = json.RawMessage(r.receiptIDs.Replace(raw.String()))
}

// Leave a detail inline unless its complete representation can be returned
// in one tool message under this dispatch's history budget.
func (r *frameEvidenceReview) deferDetail(group, detail string) bool {
	if len(detail) > r.limit {
		return false
	}
	r.limit -= len(detail)
	if r.shortIDs != nil {
		detail = r.shortIDs.Replace(detail)
	}
	r.details = append(r.details, frameDetail{group, detail})
	return true
}

type frameDetail struct {
	group, text string
}

// Plan against the actual first-request schema, including the read tool.
// A requested group either arrives intact now or remains available for read.
// Both routes use the same renderings, IDs, omission counts and source order.
func (r *frameEvidenceReview) prefill(spare int) string {
	const header = "\n\n## Investigation-requested frame details\nThese read_frame_evidence groups are already included here. Use their original scopes, selectors and limits. No new measurements or causal links. Groups:"
	sizes := make(map[string]int)
	for _, part := range r.details {
		sizes[part.group] += len(part.text)
	}
	spare -= len(header) + 1
	var groups []string
	for _, group := range r.requested {
		n := sizes[group]
		if n > 0 && n+1+len(group) <= spare {
			groups = append(groups, group)
			spare -= n + 1 + len(group)
			delete(sizes, group)
		}
	}
	if len(groups) == 0 {
		return ""
	}
	return header + " " + strings.Join(groups, " ") + "\n" + r.take(groups)
}

// Offer only unresolved groups. Keep every row of a selected group and
// preserve producer order even when the caller lists groups out of order.
func (r *frameEvidenceReview) readSchema() llm.ToolSchema {
	if r.pair != nil {
		return r.pair.schema()
	}
	var groups []string
	for _, part := range r.details {
		if !slices.Contains(groups, part.group) {
			groups = append(groups, part.group)
		}
	}
	schema := readFrameEvidence
	schema.Description = "Call alone only if required to resolve a gap. Request all needed groups together: families = remaining span members, members = measurement rows, segments = business self-time endpoints, relations = optional diagram anchors. Omit groups for all remaining details. Use with existing headers, sources and limits. No new measurement."
	schema.Parameters, _ = json.Marshal(map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
		"groups": map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": groups}},
	}})
	return schema
}

func (r *frameEvidenceReview) read(call *llm.ToolCall) string {
	if r.pair != nil {
		return r.pair.read(call)
	}
	var args struct {
		Groups []string `json:"groups"`
	}
	if len(call.Params) == 0 {
		call.Params = json.RawMessage("{}")
	}
	if json.Unmarshal(call.Params, &args) != nil {
		return "Use groups from the offered list, or {} for all remaining frame details."
	}
	if detail := r.take(args.Groups); detail != "" {
		return detail
	}
	return "No requested group is outstanding. Use the current list or {}."
}

func (r *frameEvidenceReview) take(groups []string) string {
	var out strings.Builder
	left := r.details[:0]
	for _, part := range r.details {
		if len(groups) == 0 || slices.Contains(groups, part.group) {
			out.WriteString(part.text)
		} else {
			left = append(left, part)
		}
	}
	r.details = left
	return out.String()
}

// Only an accepted, freshly bound choice of measurements identifies which
// bundle supplied the diagnosis. A second query or a restored draft must not
// lose its evidence just because the thread or the values look similar.
func newFrameEvidenceReview(ctx *types.AgentContext, view *types.AnswerSemanticView, limit int) *frameEvidenceReview {
	h, accepted := currentInvestigationNarrativeHandoff(ctx)
	if !accepted || h.InterpretationRole != types.InvestigationIndependentAnalysis || len(h.InterpretationUnits) == 0 || view == nil || view.Family != types.QFRootCauseTrace || view.DiagramPlan != nil || view.NeedsEnumerationSlate() || view.NeedsOrderedPrincipalList() || view.NeedsPrincipalScalar() {
		return nil
	}
	selected, ok := types.BindInvestigationNativeFactHandoff(h, view.RuntimeMeasurementContract)
	ta := ctx.Mutable.TurnAArtifacts()
	if !ok || ta == nil {
		return nil
	}
	keep := map[string]bool{}
	for _, r := range selected {
		keep[r.ObservationID] = true
	}
	for _, r := range h.AnswerDisplay {
		keep[r.ObservationID] = true
	}
	for _, unit := range h.InterpretationUnits {
		for _, r := range unit.NativeRefs {
			keep[r.ObservationID] = true
		}
		for _, id := range unit.SupportRefs {
			keep[id] = true
		}
	}
	for _, result := range ta.ToolResults {
		if !result.Success || len(result.TraceFrameBundleCoveredViews) == 0 {
			continue
		}
		optional := map[string]bool{}
		selectedHere := false
		var publication string
		for _, r := range result.Observations {
			if !keep[r.ID] {
				optional[r.ID] = true
			} else if slices.ContainsFunc(selected, func(s types.AnswerRuntimeMeasurementReceipt) bool { return s.ObservationID == r.ID }) {
				selectedHere = true
				if pub, _, found := strings.Cut(r.ID, "#"); found && strings.HasPrefix(pub, "trace_query:publication-") {
					publication = pub
				}
			}
		}
		if selectedHere && len(optional) > 0 {
			review := &frameEvidenceReview{optional: optional, limit: limit, requested: h.FrameReviewGroups}
			if publication != "" {
				review.bindObservationIDs(publication, result.Observations)
			}
			return review
		}
	}
	return nil
}
