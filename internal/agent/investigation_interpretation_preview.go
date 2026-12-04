package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

type investigationInterpretationPreview struct {
	text                       string
	totalBytes, publishedBytes int
	sanitized                  bool
	indexOnly                  bool
	contextOmittedUnits        int
}

// Budget complete declared units, never a claim separated from its limits.
// The legacy paragraph lane is explicitly incomplete when anything is omitted;
// paragraph boundaries are not a claim that semantic limitations are complete.
func previewInvestigationInterpretation(h *types.InvestigationNativeFactHandoff, budget int, sanitize func(string) string) investigationInterpretationPreview {
	return previewInvestigationInterpretationWithNativeReferences(h, budget, sanitize, false)
}

func previewInvestigationInterpretationWithNativeReferences(h *types.InvestigationNativeFactHandoff, budget int, sanitize func(string) string, nativeReferencesCurrent bool) investigationInterpretationPreview {
	return previewInvestigationInterpretationWithReferenceContexts(h, budget, sanitize, nativeReferencesCurrent, nil)
}

func previewInvestigationInterpretationWithReferenceContexts(h *types.InvestigationNativeFactHandoff, budget int, sanitize func(string) string, nativeReferencesCurrent bool, contexts map[int][]investigationNativeReferenceContext) investigationInterpretationPreview {
	return previewInvestigationFactNarrative(h, budget, sanitize, nativeReferencesCurrent, contexts, nil)
}

// Only exact selected, freshly bound measurements qualify. A whole-view
// locator identifies the producer's table, not physical support for prose.
// No interpretation text is parsed. Keep the older lanes for relation/frame
// questions and for restored, stale, and legacy handoffs.
type boundedInvestigationFactSources map[string]bool

func investigationFactSources(ctx *types.AgentContext, selected []types.AnswerRuntimeMeasurementReceipt) boundedInvestigationFactSources {
	request := answerDocRequestModel(ctx)
	profile := request.RuntimeQuestionProfile
	if !profile.BoundedFactSet() || profile.RequestsFrameCausality() || types.RuntimeWorkRelationRequested(request) {
		return nil
	}
	sources := boundedInvestigationFactSources{}
	for _, r := range selected {
		if r.BoundTable != nil && r.BoundTable.HasNativeMeasurementFacts() {
			sources[r.ObservationID] = true
		}
	}
	return sources
}

func (s boundedInvestigationFactSources) wholeViewOnly(u types.InvestigationInterpretationUnit) bool {
	if len(s) == 0 || len(u.NativeRefs) != 0 || len(u.Boundaries) != 0 || len(u.SupportRefs) == 0 {
		return false
	}
	for _, ref := range u.SupportRefs {
		if !s[ref] {
			return false
		}
	}
	return true
}

func previewInvestigationFactNarrative(h *types.InvestigationNativeFactHandoff, budget int, sanitize func(string) string, nativeReferencesCurrent bool, contexts map[int][]investigationNativeReferenceContext, factSources boundedInvestigationFactSources) investigationInterpretationPreview {
	var out investigationInterpretationPreview
	if h == nil || h.InterpretationRole == types.InvestigationNativeRestatement {
		return out
	}
	if h.InterpretationRole != types.InvestigationIndependentAnalysis {
		factSources = nil
	}
	budget = max(0, budget)
	var parts []string
	var bases, compactParts []string
	var eligible []bool
	var deferred []int
	unitMode := len(h.InterpretationUnits) > 0
	if unitMode {
		unchangedContent := func(s string) bool {
			// The existing draft sanitizer normalizes paragraph whitespace.
			// Formatting alone is not content removal; retain original bytes
			// (and charge them) while still dropping a whole filtered unit.
			return interpretationParagraphWhitespace(sanitize(s)) == interpretationParagraphWhitespace(s)
		}
		for i, unit := range h.InterpretationUnits {
			raw, _ := json.Marshal(unit)
			// A current handoff selector does not bind an unreferenced unit.
			// Keep this status in the atomic unit, not in a shared header that
			// could lend another unit's source identity to independent reasoning.
			status := "no_native_row_address"
			if len(unit.NativeRefs) > 0 {
				status = "unverified_address"
				if nativeReferencesCurrent {
					status = "current_exact_rows"
				}
			}
			part := fmt.Sprintf("- unit[%d]: %s\n\n", i, raw)
			var base, compactPart string
			if len(unit.NativeRefs) > 0 {
				part += "  native_reference_status=" + status + "; Address validation does not validate text, arithmetic, causality or diagram notes, and does not certify row publication.\n\n"
				if context := contexts[i]; nativeReferencesCurrent && len(context) > 0 {
					if limits := investigationNativeReferenceLimits(context); len(limits) > 0 {
						encoded, _ := json.Marshal(limits)
						part += "  native_reference_limits=" + string(encoded) + "\n\n"
					}
					// Keep the original unit, status and all reference metadata atomic
					// under the SAME existing narrative budget. No context truncation.
					base = part
					encoded, _ := json.Marshal(investigationNativeReferenceNavigation(context))
					part += "  native_reference_context=" + string(encoded) + "\n\n"
					encoded, _ = json.Marshal(compactInvestigationNativeReferenceContexts(context))
					compactPart = base + "  native_reference_context=" + string(encoded) + "\n\n"
				}
			} else {
				part += "  native_reference_status=" + status + "\n\n"
			}
			parts = append(parts, part)
			bases, compactParts = append(bases, base), append(compactParts, compactPart)
			unchanged := unchangedContent(unit.Text)
			for _, fields := range [][]string{unit.Boundaries, unit.SupportRefs} {
				for _, field := range fields {
					unchanged = unchanged && unchangedContent(field)
				}
			}
			eligible = append(eligible, unit.Valid() && unchanged)
			if eligible[i] && factSources.wholeViewOnly(unit) {
				deferred = append(deferred, i)
				eligible[i] = false
			}
			out.sanitized = out.sanitized || !unchanged
		}
	} else {
		original := strings.TrimSpace(h.NarrativeInterpretation())
		clean := sanitize(original)
		out.sanitized = clean != original
		if clean == "" {
			return out
		}
		// Preserve byte identity for small legacy narratives. Only an oversized
		// legacy narrative uses whole paragraphs, with explicit incompleteness.
		if len(clean) <= budget {
			out.text, out.totalBytes, out.publishedBytes = clean, len(clean), len(clean)
			return out
		}
		for _, paragraph := range strings.Split(clean, "\n\n") {
			if paragraph = strings.TrimSpace(paragraph); paragraph != "" {
				parts = append(parts, paragraph+"\n\n")
				bases, compactParts = append(bases, ""), append(compactParts, "")
				eligible = append(eligible, true)
			}
		}
	}
	var b strings.Builder
	var shown []int
	baseBytes := 0
	// Reserve exact-row navigation first when a bounded answer already has
	// native facts. Preserve order within each tier and original unit indices.
	var exact, other []int
	for i, part := range parts {
		out.totalBytes += len(part)
		if unitMode && len(factSources) > 0 && nativeReferencesCurrent && len(h.InterpretationUnits[i].NativeRefs) > 0 {
			exact = append(exact, i)
		} else {
			other = append(other, i)
		}
	}
	for _, i := range append(exact, other...) {
		part := parts[i]
		if bases[i] != "" {
			part = bases[i]
		}
		if eligible[i] && len(part) <= budget-baseBytes {
			baseBytes += len(part)
			shown = append(shown, i)
		}
	}
	// Reserve whole eligible units with their current source-owned limits
	// first. Optional navigation cannot crowd out a finding or its limits.
	// Then spend only the remaining budget on whole full/compact descriptors.
	extra := budget - baseBytes
	for _, i := range shown {
		part := parts[i]
		if bases[i] != "" {
			fullCost := len(part) - len(bases[i])
			compactCost := len(compactParts[i]) - len(bases[i])
			switch {
			case fullCost <= extra:
				extra -= fullCost
			case compactCost <= extra:
				part = compactParts[i]
				extra -= compactCost
				out.contextOmittedUnits++
			default:
				part = bases[i]
				out.contextOmittedUnits++
			}
		}
		b.WriteString(part)
		out.publishedBytes += len(part)
	}
	if out.contextOmittedUnits > 0 {
		fmt.Fprintf(&b, "Native reference context is compact or omitted for %d shown units under the existing budget; full source/query/notes remain in each original native table. This does not verify the interpretation.\n", out.contextOmittedUnits)
	}
	if len(deferred) > 0 {
		fmt.Fprintf(&b, "Audit-only follow-ups (original unit indices %v): each supplied only a whole-view locator to a selected measurement, without row addresses, separate sources or declared limits. Use the native tables for findings; the original opinions and their source locators remain available in those investigation units.\n", deferred)
		out.indexOnly = len(deferred) == len(parts)
	}
	if len(shown) < len(parts) && !out.indexOnly {
		kind := "legacy paragraphs"
		if unitMode {
			kind = "declared units"
		}
		fmt.Fprintf(&b, "Interpretation is partial: %d of %d %s shown whole (source indices %v); %d bytes omitted. Omitted material may contain essential limitations: do not treat this preview as a complete interpretation. Full original native_fact_handoff remains available for audit.\n", len(shown), len(parts), kind, shown, out.totalBytes-out.publishedBytes)
	}
	out.text = b.String()
	return out
}

func interpretationParagraphWhitespace(s string) string {
	var paragraphs []string
	for _, p := range priorDraftParaSplitRe.Split(s, -1) {
		if p = strings.TrimSpace(p); p != "" {
			paragraphs = append(paragraphs, p)
		}
	}
	return strings.Join(paragraphs, "\n\n")
}
