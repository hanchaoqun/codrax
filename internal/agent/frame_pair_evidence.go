package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

func pairedFrameEvidenceRequest(ctx *types.AgentContext) bool {
	rm := requestModelFromContext(ctx)
	if rm == nil || ctx.Mode.IsWrite() || ctx.EmitStageRetryAttempt != 0 {
		return false
	}
	_, ok := rm.RequestedTraceFramePair()
	return ok
}

// A paired comparison is one evidence space but two clocks. References below
// identify *text*, never an observation, a candidate or a cross-capture link.
type pairEvidencePages struct {
	pages   []string
	maxRead int
}

func (p *pairEvidencePages) schema() llm.ToolSchema {
	s := readFrameEvidence
	s.Description = fmt.Sprintf("Read original evidence pages of this comparison. Call alone with all needed page numbers together. Each read replaces the previous selection. Read omitted evidence before relying on it. No new query. Maximum %d pages per read.", p.maxRead)
	s.Parameters = json.RawMessage(fmt.Sprintf(`{"type":"object","required":["pages"],"additionalProperties":false,"properties":{"pages":{"type":"array","minItems":1,"maxItems":%d,"uniqueItems":true,"items":{"type":"integer","minimum":1,"maximum":%d}}}}`, p.maxRead, len(p.pages)))
	return s
}

func (p *pairEvidencePages) read(call *llm.ToolCall) string {
	var args struct {
		Pages []int `json:"pages"`
	}
	const invalid = "Select distinct page numbers from the evidence index within the advertised limit. No evidence returned."
	params := call.Params
	call.Params = json.RawMessage("{}")
	if json.Unmarshal(params, &args) != nil || len(args.Pages) == 0 || len(args.Pages) > p.maxRead {
		return invalid
	}
	slices.Sort(args.Pages)
	var b strings.Builder
	for i, id := range args.Pages {
		if id < 1 || id > len(p.pages) || i > 0 && id == args.Pages[i-1] {
			return invalid
		}
		b.WriteString(p.pages[id-1])
	}
	// Do not carry unpriced, unrecognised tool arguments into the next request.
	call.Params, _ = json.Marshal(args)
	return b.String()
}

type pairEvidenceUnit struct {
	index, start int
	name         dynamicContextUnitID
	raw          string
}

// The renderer owns these boundaries. Match only an entire unique unit, never
// infer a section from headings embedded in an attachment or a model reply.
func pairEvidenceUnits(text string, units []DynamicContextUnit) []pairEvidenceUnit {
	var out []pairEvidenceUnit
	pos := 0
	for i, u := range units {
		name := dynamicContextUnitID(u.Unit)
		switch name {
		case dynamicUnitObservationLedger.ID, dynamicUnitRuntimeTraceDecisionHandoff.ID, dynamicUnitRuntimeTraceFinalDecisionBoundary.ID:
		default:
			continue
		}
		if u.Text == "" {
			continue
		}
		start := strings.Index(text, u.Text)
		if start < pos || strings.Contains(text[start+len(u.Text):], u.Text) {
			return nil
		}
		out = append(out, pairEvidenceUnit{i, start, name, u.Text})
		pos = start + len(u.Text)
	}
	return out
}

const pairRowKey = "Identical text [R#] is printed once. [=R#] repeats it here under the local scope. These keys are not observation IDs or proof of shared cause.\n"
const pairPageKey = "Paired evidence index. [P#] identifies an original page. Lines marked … are lookup hints only. Use read_frame_evidence for exact rows, sources, caveats and conflicts before using omitted details. Missing details are not negative evidence. Keep target and baseline scopes separate. If unresolved, qualify the conclusion.\n"

// Repeated lines are factored only when their complete spelling agrees.
// The first occurrence remains inline, including its original scope.
func pairSharedRows(parts []pairEvidenceUnit) map[string]int {
	counts := map[string]int{}
	for _, part := range parts {
		for line := range strings.SplitAfterSeq(part.raw, "\n") {
			if len(line) >= 96 && !strings.HasPrefix(strings.TrimSpace(line), "#") && !strings.HasPrefix(strings.TrimSpace(line), "{") {
				counts[line]++
			}
		}
	}
	for line, n := range counts {
		if n < 2 {
			delete(counts, line)
		} else {
			counts[line] = 0
		}
	}
	return counts
}

// Produce navigation, not a rewritten finding. Retain whole measurements,
// scope boundaries, counterevidence, causal restrictions and candidate JSON
// outside the detail classes below. Unknown rows stay inline.
func pairRowPreview(name dynamicContextUnitID, line string) string {
	if len(line) < 144 {
		return line
	}
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "- "))
	switch name {
	case dynamicUnitObservationLedger.ID:
		if strings.HasPrefix(s, "thread_account=") {
			var a struct {
				Thread json.RawMessage `json:"thread"`
				States struct {
					Coverage string `json:"coverage"`
				} `json:"states"`
			}
			if json.Unmarshal([]byte(s[len("thread_account="):]), &a) == nil && len(a.Thread) > 0 {
				return fmt.Sprintf("- thread_account=%s coverage=%q …\n", a.Thread, a.States.Coverage)
			}
			return line
		}
		switch {
		case strings.HasPrefix(s, "`") && strings.Contains(s, "origin=`runtime_artifact`") && strings.Contains(s, "role=`supporting_coverage`"):
			id, _, _ := strings.Cut(s, ": origin=")
			_, rest, ok := strings.Cut(s, "; claim=")
			if !ok {
				return line
			}
			claim, _, _ := strings.Cut(rest, ";")
			return "- " + id + " supporting_coverage " + claim + " …\n"
		case strings.HasPrefix(s, "业务 "), strings.HasPrefix(s, "业务="):
			head, _, _ := strings.Cut(s, "；所选窗口")
			head, _, _ = strings.Cut(head, "；实例=")
			if head != s {
				return "- " + head + " …\n"
			}
		case strings.HasPrefix(s, "observation_id="):
			for _, sep := range []string{"; source_title=", "；source="} {
				if head, _, ok := strings.Cut(s, sep); ok {
					return "- " + head + " …\n"
				}
			}
		case strings.HasPrefix(s, "id=`") && strings.Contains(s, "owner_scope=`selected_window_context`"):
			if head, _, ok := strings.Cut(s, "; predicate="); ok {
				return "- " + head + " …\n"
			}
		}
	case dynamicUnitRuntimeTraceDecisionHandoff.ID:
		if strings.HasPrefix(s, "subject=") || strings.HasPrefix(s, "lane=`adjacent`") {
			fields := strings.SplitN(line, "; ", 6)
			if len(fields) == 6 {
				return strings.Join(fields[:5], "; ") + " …\n"
			}
		}
	}
	return line
}

// For smaller windows keep both captures' measurements, candidate contracts,
// clock boundaries and restrictions verbatim. The remaining rows are indexed
// by page, never presented as a complete set or used as a negative finding.
func pairDecisionAnchor(line string) bool {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "- "))
	for _, key := range []string{
		"Scoped metric references", "[[metric:", "[[peer:", "#", "{", "```json", "artifact=", "rank=#", "reader_rank=", "target_state_symptom:", "typed_relation_authority:",
		"selected_window_authority ", "query_scope:", "工件 ", "compact_authority ", "sleep_cause_authority=",
		"relation_authority=", "compact_unknowns:", "Principal Trace summary contract:", "Trace JSON field scope:",
		"Modeled potential ", "Exhaustive-decomposition ceiling:", "Do not add ", "unresolved",
		"selected_window=", "target_state=", "causal_ceiling=", "comparison=", "baseline=", "current=",
	} {
		if strings.HasPrefix(s, key) {
			return true
		}
	}
	// A qualifier may follow the measurement on the same line.
	return strings.Contains(s, "counterevidence") || strings.Contains(s, "contradiction") ||
		strings.Contains(s, "not_comparable") || strings.Contains(s, "反证") ||
		strings.Contains(s, "不可比") || strings.Contains(s, "证据不足")
}

// Each page is built from the original bytes, before row sharing or previews.
// Never split a JSON record or bind a row from one artifact to another.
func renderPairEvidence(parts []pairEvidenceUnit, shared map[string]int, pageBytes int, indexOnly bool) ([]string, *pairEvidencePages) {
	var pages *pairEvidencePages
	if pageBytes > 0 {
		pages = &pairEvidencePages{}
	}
	next := 0
	texts := make([]string, len(parts))
	for i, part := range parts {
		var b strings.Builder
		if i == 0 {
			if len(shared) > 0 {
				b.WriteString(pairRowKey)
			}
			if pages != nil {
				b.WriteString(pairPageKey)
			}
		}
		var raw strings.Builder
		var omitted int
		var topic string
		flush := func() {
			if raw.Len() == 0 {
				return
			}
			if omitted > 0 {
				fmt.Fprintf(&b, "… %d rows%s\n", omitted, topic)
				omitted, topic = 0, ""
			}
			id := len(pages.pages) + 1
			pages.pages = append(pages.pages, fmt.Sprintf("\n[P%d %s]\n%s", id, part.name, raw.String()))
			raw.Reset()
		}
		lines := strings.SplitAfter(part.raw, "\n")
		for j := 0; j < len(lines); j++ {
			line := lines[j]
			// The handoff emits each candidate contract on one JSON line.
			// Keep its fences together with it, including at a page boundary.
			if part.name == dynamicUnitRuntimeTraceDecisionHandoff.ID && strings.TrimSpace(line) == "```json" &&
				j+2 < len(lines) && strings.TrimSpace(lines[j+2]) == "```" {
				line += lines[j+1] + lines[j+2]
				j += 2
			}
			shown := line
			if pages != nil {
				if raw.Len() > 0 && raw.Len()+len(line) > pageBytes {
					flush()
				}
				if raw.Len() == 0 {
					fmt.Fprintf(&b, "\n[P%d]\n", len(pages.pages)+1)
				}
				raw.WriteString(line)
				if !pairDecisionAnchor(line) {
					if indexOnly {
						if strings.TrimSpace(line) != "" {
							omitted++
							if topic == "" {
								// A page can start in the middle of a long section.
								row := strings.TrimLeft(line, " -\t")
								if end := strings.IndexAny(row, "=: [；"); end > 0 && end <= 32 {
									topic = " incl. " + row[:end]
								}
							}
						}
						continue
					}
					shown = pairRowPreview(part.name, line)
				}
			}
			if id, ok := shared[line]; ok {
				if id != 0 {
					fmt.Fprintf(&b, "[=R%d]\n", id)
					continue
				}
				next++
				shared[line] = next
				fmt.Fprintf(&b, "[R%d] ", next)
			}
			b.WriteString(shown)
		}
		if pages != nil {
			flush()
		}
		texts[i] = b.String()
	}
	return texts, pages
}

// Price the actual wire schema. A page must fit both the tool-history
// allowance and the next request. Leave room for the assistant call, tool
// envelope and the pressure directive. No partial plan is committed.
func (e *answerDocumentEvaluator) planPairEvidence(instruction string, schemaBytes int) string {
	p := e.promptBudget
	parts := pairEvidenceUnits(instruction, e.dynamicUnits)
	if len(parts) == 0 {
		return instruction
	}
	original := 0
	for _, part := range parts {
		original += len(part.raw)
	}
	fixed := p.plannedMessageBytes + schemaBytes - original
	shared := pairSharedRows(parts)
	texts, _ := renderPairEvidence(parts, shared, 0, false)
	size := func(rows []string) int {
		n := 0
		for _, s := range rows {
			n += len(s)
		}
		return n
	}
	n := min(size(texts), original)
	for _, indexOnly := range []bool{false, true} {
		if fixed+n <= p.RequestAllocationBytes || p.frameReadLimit <= 0 {
			break
		}
		// A smaller read can keep the more detailed presentation in budget.
		// A single indivisible record can exceed this target and is priced below.
		const pageSize = 11 << 10
		for k := range shared {
			shared[k] = 0
		}
		projected, pages := renderPairEvidence(parts, shared, min(pageSize, p.frameReadLimit), indexOnly)
		projectedBytes := size(projected)
		longest := 0
		for _, s := range pages.pages {
			longest = max(longest, len(s))
		}
		const envelope = 2048
		// Size the schema with the largest possible page count. Reducing
		// maxItems cannot grow the serialized schema.
		pages.maxRead = len(pages.pages)
		readSchemaBytes := llm.EstimateToolSchemasBytes([]llm.ToolSchema{pages.schema()})
		available := min(p.frameReadLimit, p.RequestAllocationBytes-fixed-projectedBytes-envelope-readSchemaBytes)
		pages.maxRead = min(len(pages.pages), available/(longest+16))
		if pages.maxRead > 0 {
			texts, n = projected, projectedBytes
			p.frameReview = &frameEvidenceReview{pair: pages}
			p.PairPageCount = len(pages.pages)
		}
	}
	if n >= original {
		return instruction
	}
	var b strings.Builder
	pos := 0
	for i, part := range parts {
		b.WriteString(instruction[pos:part.start])
		b.WriteString(texts[i])
		pos = part.start + len(part.raw)
		u := &e.dynamicUnits[part.index]
		if u.Expanded == "" {
			u.Expanded = u.Text
		}
		u.Text = texts[i]
		u.Paged = p.PairPageCount > 0
	}
	b.WriteString(instruction[pos:])
	saved := original - n
	if p.PairPageCount > 0 {
		p.PairPageSavedBytes = saved
	} else {
		p.EquivalentSavedBytes += saved
		p.EquivalentGroups++
	}
	p.plannedMessageBytes -= saved
	p.DynamicPublishedBytes -= saved
	p.RepairFrameShortfallBytes = min(p.RepairFrameReserveBytes, max(0, p.DynamicPublishedBytes-p.DynamicAllocatedBytes+p.RepairFrameReserveBytes))
	p.Units = finalizerUnitAccounts(e.dynamicUnits)
	e.dynamicContext = b.String()
	return e.dynamicContext
}
