package agent

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

const (
	toolHandoffRenderMaxCarriers = 8
	toolHandoffRenderMaxRefs     = 12
)

// toolHandoffRepeatedWindowMeasurementLine counts the later witnesses of a
// window-scoped table that a carrier leaves out because the handoff carries
// the table under the observation that published it first (§391 T2/N9).
// Model-facing; worded like the finalizer observation view's lead ("repeat a
// window measurement that another query published first").
const toolHandoffRepeatedWindowMeasurementLine = "  - %d observation(s) repeat a window measurement that another observation in this handoff published first; duplicate listings omitted.\n"

// toolHandoffContentPublishedElsewhereLine counts the refs a carrier leaves
// out because the fact/coverage sections publish their content under another
// observation id: a record equal to theirs by the record guard
// (types.TraceQueryRecordContentKey), or their window table's first witness
// (§391 R-391-4). Model-facing. It says "repeat the content of another
// observation", never "already published": the ref's own id is published
// nowhere, which is what the own-id line above it says of its refs.
const toolHandoffContentPublishedElsewhereLine = "  - %d observation(s) repeat the content of another observation published in the fact/coverage sections; duplicate identity listings omitted.\n"

type toolHandoffRenderOptions struct {
	HistoricalProducerLabels bool
	CurrentStageAllowedTools []string
	MaxCarriers              int
	MaxRefs                  int
	// ObservationDetails is an optional, ID-keyed value projection for
	// observation families whose exact bounded values must survive beside a
	// handoff ref. The generic carrier remains identity-only.
	ObservationDetails map[string]types.ObservationPromptRecord
	// Native facts already published in the same prompt. Elide only duplicate
	// identity listings, not the underlying carrier or unshown observations.
	PresentedObservationIDs map[string]bool
	// Identity is the answer request's identity table, nil for every other
	// stage: with it an evidence or observation location names a capture by
	// its trace file's name.
	Identity *types.AnswerRequestIdentity
	// WindowTableTwins maps a repeated publication of one window-scoped table
	// to its first witness (§391 T2): refs are listed once per table.
	WindowTableTwins map[string]string
	// PresentedContentElsewhere maps a ref whose own id is not presented to a
	// presented observation whose record carries the same content (equal
	// non-empty record guards, types.TraceQueryRecordContentKey; §391
	// R-391-4): such a ref takes no preview slot. nil keeps today's listing.
	PresentedContentElsewhere map[string]string
}

func renderTypedToolHandoffCarriers(title string, carriers []types.ToolHandoffCarrier, options ...toolHandoffRenderOptions) string {
	opts := toolHandoffRenderOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	carriers = types.NormalizeToolHandoffCarriers(carriers)
	// Documentation is delivered whole in its own prompt section. A doc-only
	// carrier must not displace repair/evidence identities from this short list.
	filtered := carriers[:0]
	for _, carrier := range carriers {
		if types.ToolHandoffCarrierIsDocumentationOnly(carrier) {
			continue
		}
		carrier.Documentation = nil
		if !carrier.Empty() {
			filtered = append(filtered, carrier)
		}
	}
	carriers = filtered
	if len(carriers) == 0 {
		return ""
	}
	sort.SliceStable(carriers, func(i, j int) bool {
		return types.ToolHandoffCarrierProjectionRank(carriers[i]) < types.ToolHandoffCarrierProjectionRank(carriers[j])
	})
	maxCarriers := opts.MaxCarriers
	if maxCarriers <= 0 {
		maxCarriers = toolHandoffRenderMaxCarriers
	}
	maxRefs := opts.MaxRefs
	if maxRefs <= 0 {
		maxRefs = toolHandoffRenderMaxRefs
	}
	if len(carriers) > maxCarriers {
		carriers = carriers[:maxCarriers]
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "### Typed tool handoff carriers"
	}
	var b strings.Builder
	b.WriteString(title)
	b.WriteString("\n\n")
	b.WriteString("Typed carrier fields from prior stages. Hard gates consume the underlying ToolRepair, ObservationRecord, and EvidenceItem artifacts; this view is a bounded prompt projection.\n\n")
	if opts.HistoricalProducerLabels {
		b.WriteString("Tool names below identify prior-stage producers or prior-stage refinements, not current-stage callable tools.")
		if len(opts.CurrentStageAllowedTools) > 0 {
			b.WriteString(" Current callable tools here: `")
			b.WriteString(strings.Join(opts.CurrentStageAllowedTools, "`, `"))
			b.WriteString("`.")
		}
		b.WriteString(" Do not reopen investigation from this handoff; convert unresolved prior-stage refinements into a caveat or lower-confidence structured emit.\n\n")
	}
	// §391 T2: a witnessed table is listed once in the whole handoff, under
	// the observation that published it first (its representative, the
	// offered id); the two records are equal by the record guard but for the
	// call's locators. The listing follows the decision, never the carriers'
	// rank order (integration fix-up, review FACES-1 / CR-1 / CR-6):
	//   - a representative's own ref is listed in its own carrier exactly as
	//     before and is never counted as a repeat;
	//   - a later witness's ref is not listed when the handoff carries its
	//     representative's own ref, so a call's carrier (and its refinement
	//     flags) never lists another call's observation;
	//   - when no rendered carrier holds the representative's own ref, the
	//     first later witness met is listed under the representative's id and
	//     every further one is a repeat (so one carrier never lists one id
	//     twice, inside or past its bounded preview).
	// Refs of other records are listed exactly as before.
	lines := make([]string, len(carriers))
	carried := map[string]bool{}
	for i, carrier := range carriers {
		if lines[i] = renderTypedToolHandoffCarrierLine(carrier, opts); lines[i] == "" || len(opts.WindowTableTwins) == 0 {
			continue
		}
		for _, ref := range carrier.ObservationRefs {
			if id := strings.TrimSpace(ref.ID); id != "" {
				if _, twin := opts.WindowTableTwins[id]; !twin {
					carried[id] = true
				}
			}
		}
	}
	listedByLaterWitness := map[string]bool{}
	for i, carrier := range carriers {
		line := lines[i]
		if line == "" {
			continue
		}
		b.WriteString("- ")
		b.WriteString(line)
		b.WriteString("\n")
		if refs := renderTypedToolHandoffEvidenceRefs(carrier.AcceptedEvidence, maxRefs, opts.Identity); refs != "" {
			b.WriteString(refs)
		}
		observationRefs := make([]types.ToolObservationRef, 0, len(carrier.ObservationRefs))
		alreadyPublished, publishedElsewhere, repeats := 0, 0, 0
		for _, ref := range carrier.ObservationRefs {
			id := strings.TrimSpace(ref.ID)
			presented := opts.PresentedObservationIDs[id]
			_, elsewhere := opts.PresentedContentElsewhere[id]
			rep, twin := opts.WindowTableTwins[id]
			if twin {
				id = rep
				elsewhere = elsewhere || opts.PresentedObservationIDs[rep]
			}
			_, hasDedicatedDetails := opts.ObservationDetails[id]
			// §391 R-391-4: the fact/coverage sections present this ref's
			// content under its own id (counted as published) or under another
			// observation id — its window table's first witness, or a record
			// equal to its own by the record guard (counted as a repeat of that
			// content). Either way it takes no bounded preview slot.
			if presented && !hasDedicatedDetails {
				alreadyPublished++
				continue
			}
			if elsewhere && !hasDedicatedDetails {
				publishedElsewhere++
				continue
			}
			if twin {
				if carried[rep] || listedByLaterWitness[rep] {
					repeats++
					continue
				}
				listedByLaterWitness[rep] = true
				ref.ID = rep
			}
			observationRefs = append(observationRefs, ref)
		}
		if alreadyPublished > 0 {
			fmt.Fprintf(&b, "  - %d observation(s) already published in the fact/coverage sections; duplicate identity listings omitted.\n", alreadyPublished)
		}
		if publishedElsewhere > 0 {
			fmt.Fprintf(&b, toolHandoffContentPublishedElsewhereLine, publishedElsewhere)
		}
		// §391 N9: a later witness left out because the handoff carries its
		// table under the observation that published it first is said to be
		// that, not "published in the sections". The line names no place in
		// the handoff: that observation may stand in an earlier carrier, a later
		// one, or below in this one.
		if repeats > 0 {
			fmt.Fprintf(&b, toolHandoffRepeatedWindowMeasurementLine, repeats)
		}
		if refs := renderTypedToolHandoffObservationRefs(observationRefs, maxRefs, opts.ObservationDetails, opts.Identity); refs != "" {
			b.WriteString(refs)
		}
	}
	b.WriteString("\n")
	return b.String()
}

func renderTypedToolHandoffCarrierLine(carrier types.ToolHandoffCarrier, options ...toolHandoffRenderOptions) string {
	opts := toolHandoffRenderOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	carrier = types.NormalizeToolHandoffCarrier(carrier)
	parts := []string{}
	if carrier.ToolName != "" {
		field := "tool"
		if opts.HistoricalProducerLabels {
			field = "producer_tool"
		}
		parts = append(parts, field+"="+quoteHandoffValue(carrier.ToolName))
	}
	if carrier.ReasonCode != "" {
		parts = append(parts, "reason="+quoteHandoffValue(carrier.ReasonCode))
	}
	if carrier.RepairCode != "" {
		parts = append(parts, "repair="+quoteHandoffValue(carrier.RepairCode))
	}
	if carrier.SupportedJSON != nil {
		if len(carrier.SupportedJSON.FailingFieldPaths) > 0 {
			parts = append(parts, "json_fields="+quoteHandoffValue(strings.Join(carrier.SupportedJSON.FailingFieldPaths, ",")))
		}
		if len(carrier.SupportedJSON.AcceptedFieldPaths) > 0 {
			parts = append(parts, "accepted_json_fields="+quoteHandoffValue(strings.Join(boundedStringSlice(carrier.SupportedJSON.AcceptedFieldPaths, 12), ",")))
		}
		if len(carrier.SupportedJSON.AcceptedEnums) > 0 {
			keys := make([]string, 0, len(carrier.SupportedJSON.AcceptedEnums))
			for key := range carrier.SupportedJSON.AcceptedEnums {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			parts = append(parts, "enum_fields="+quoteHandoffValue(strings.Join(keys, ",")))
		}
	}
	if len(carrier.AcceptedEvidence) > 0 {
		parts = append(parts, fmt.Sprintf("evidence_refs=%d", len(carrier.AcceptedEvidence)))
		if counts := handoffEvidenceGroundingCounts(carrier.AcceptedEvidence); counts != "" {
			parts = append(parts, "evidence_grounding="+quoteHandoffValue(counts))
		}
	}
	if len(carrier.ObservationRefs) > 0 {
		parts = append(parts, fmt.Sprintf("observation_refs=%d", len(carrier.ObservationRefs)))
	}
	parts = append(parts, renderTypedToolRefinementParts(carrier.Refinement, opts)...)
	return strings.Join(parts, " · ")
}

func renderTypedToolRefinementParts(refinement *types.ToolRefinementHint, options ...toolHandoffRenderOptions) []string {
	opts := toolHandoffRenderOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	return types.ToolRefinementPromptFields(refinement, types.ToolRefinementPromptFieldOptions{
		HistoricalProducerLabels: opts.HistoricalProducerLabels,
		QuoteValues:              true,
	})
}

func boundedStringSlice(values []string, limit int) []string {
	if limit > 0 && len(values) > limit {
		return values[:limit]
	}
	return values
}

func renderTypedToolHandoffEvidenceRefs(refs []types.AcceptedEvidenceRef, limit int, identity *types.AnswerRequestIdentity) string {
	if len(refs) == 0 || limit <= 0 {
		return ""
	}
	if len(refs) > limit {
		refs = refs[:limit]
	}
	var b strings.Builder
	for _, ref := range refs {
		if ref.Empty() {
			continue
		}
		fmt.Fprintf(&b, "  - evidence=%s", quoteHandoffValue(ref.ID))
		if ref.Source != "" {
			loc := identity.Capture(ref.Source)
			if ref.LineStart > 0 {
				loc = fmt.Sprintf("%s:%d", loc, ref.LineStart)
			}
			fmt.Fprintf(&b, " @ %s", quoteHandoffValue(loc))
		}
		if ref.OwnerSymbol != "" {
			fmt.Fprintf(&b, " owner=%s", quoteHandoffValue(ref.OwnerSymbol))
		}
		if ref.AnchorSymbol != "" {
			fmt.Fprintf(&b, " anchor=%s", quoteHandoffValue(ref.AnchorSymbol))
		}
		if ref.ClaimForm != types.ClaimUnknown {
			fmt.Fprintf(&b, " claim_form=%s", quoteHandoffValue(string(ref.ClaimForm)))
		}
		if boundary := types.MechanismAuthorityBoundaryForClaimForm(ref.ClaimForm); boundary != "" {
			fmt.Fprintf(&b, " authority=%s", quoteHandoffValue(boundary))
		}
		if ref.SourcePathRole != "" {
			fmt.Fprintf(&b, " role=%s", quoteHandoffValue(string(ref.SourcePathRole)))
		}
		status := strings.TrimSpace(string(ref.GroundingStatus))
		if status == "" {
			status = "unspecified"
		}
		fmt.Fprintf(&b, " grounding=%s", quoteHandoffValue(status))
		// This compact carrier retains the same system-owned limitation as
		// its full EvidenceItem. A grounded location is not derivation proof.
		if boundary := types.EvidenceDerivationBoundary(types.EvidenceItem{DerivationCandidate: ref.DerivationCandidate}); boundary != "" {
			fmt.Fprintf(&b, " qualification=%s", quoteHandoffValue(boundary))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func handoffEvidenceGroundingCounts(refs []types.AcceptedEvidenceRef) string {
	if len(refs) == 0 {
		return ""
	}
	counts := map[string]int{}
	for _, ref := range refs {
		status := strings.TrimSpace(string(ref.GroundingStatus))
		if status == "" {
			status = "unspecified"
		}
		counts[status]++
	}
	order := []string{
		string(types.GroundingGrounded),
		string(types.GroundingRecovered),
		string(types.GroundingUngrounded),
		"unspecified",
	}
	parts := make([]string, 0, len(counts))
	for _, status := range order {
		if count := counts[status]; count > 0 {
			parts = append(parts, fmt.Sprintf("%s:%d", status, count))
			delete(counts, status)
		}
	}
	if len(counts) > 0 {
		rest := make([]string, 0, len(counts))
		for status := range counts {
			rest = append(rest, status)
		}
		sort.Strings(rest)
		for _, status := range rest {
			parts = append(parts, fmt.Sprintf("%s:%d", status, counts[status]))
		}
	}
	return strings.Join(parts, ",")
}

func renderTypedToolHandoffObservationRefs(refs []types.ToolObservationRef, limit int, details map[string]types.ObservationPromptRecord, identity *types.AnswerRequestIdentity) string {
	if len(refs) == 0 || limit <= 0 {
		return ""
	}
	omitted := 0
	if len(refs) > limit {
		omitted = len(refs) - limit
		refs = refs[:limit]
	}
	var b strings.Builder
	if omitted > 0 {
		fmt.Fprintf(&b, "  - Additional observation identities omitted from this bounded carrier preview: %d (not absent facts).\n", omitted)
	}
	for _, ref := range refs {
		if ref.Empty() {
			continue
		}
		fmt.Fprintf(&b, "  - observation=%s", quoteHandoffValue(ref.ID))
		if ref.Source != "" {
			loc := identity.Capture(ref.Source)
			if ref.LineStart > 0 {
				loc = fmt.Sprintf("%s:%d", loc, ref.LineStart)
			}
			fmt.Fprintf(&b, " @ %s", quoteHandoffValue(loc))
		}
		if ref.Producer != "" {
			fmt.Fprintf(&b, " producer=%s", quoteHandoffValue(ref.Producer))
		}
		if ref.ClaimKey != "" {
			fmt.Fprintf(&b, " claim=%s", quoteHandoffValue(ref.ClaimKey))
		}
		b.WriteString("\n")
		if record, ok := details[strings.TrimSpace(ref.ID)]; ok {
			for _, note := range targetWaitOccurrenceHandoffNotes(record.Notes) {
				fmt.Fprintf(&b, "    - observation_value=%q\n", note)
			}
		}
	}
	return b.String()
}

func targetWaitOccurrenceHandoffNotes(notes []string) []string {
	if len(notes) == 0 {
		return nil
	}
	prefixes := []string{
		types.TraceNoteKeyTargetWaitOccurrencePrompt + "=",
		types.TraceNoteKeyTargetWaitOccurrencePromptSum + "=",
		types.TraceNoteKeyTargetWaitOccurrence + "=",
	}
	out := make([]string, 0, len(notes))
	for _, note := range notes {
		note = strings.TrimSpace(note)
		for _, prefix := range prefixes {
			if strings.HasPrefix(note, prefix) {
				out = append(out, note)
				break
			}
		}
	}
	return out
}

func quoteHandoffValue(value string) string {
	value = truncateExtractorPromptText(strings.TrimSpace(value), 180)
	if value == "" {
		return "\"\""
	}
	value = strings.ReplaceAll(value, "\n", " ")
	return "`" + value + "`"
}
