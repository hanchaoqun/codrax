package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

type investigationInterpretationPreview struct {
	text                       string
	totalBytes, publishedBytes int
	sanitized                  bool
	indexOnly                  bool
	contextOmittedUnits        int
	partial                    bool
	shown, unitBytes           []int
}

func investigationOmissionStatus(kind string, count int, shown []int, omitted int) string {
	return fmt.Sprintf("Interpretation is partial: %d of %d %s shown whole (source indices %v); %d bytes omitted.", len(shown), count, kind, shown, omitted)
}

func investigationOmissionNotice(kind string, count int, shown []int, omitted int) string {
	return investigationOmissionStatus(kind, count, shown, omitted) + " Omitted material may contain essential limitations: do not treat this preview as a complete interpretation. Full original native_fact_handoff remains available for audit.\n"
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

// Scope comes from the request, not the number of native fact producers.
// Raw measurements can have exact, published row addresses without acquiring
// the authority of a native fact set.
func boundedInvestigationFactScope(ctx *types.AgentContext) bool {
	request := answerDocRequestModel(ctx)
	profile := request.RuntimeQuestionProfile
	return profile.BoundedFactSet() && !profile.RequestsFrameCausality() && !types.RuntimeWorkRelationRequested(request)
}

func investigationFactSources(ctx *types.AgentContext, selected []types.AnswerRuntimeMeasurementReceipt) boundedInvestigationFactSources {
	if !boundedInvestigationFactScope(ctx) {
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
	return previewInvestigationFactNarrativeWithOfferedSelectors(h, budget, sanitize, nativeReferencesCurrent, contexts, factSources, nil)
}

// investigationUnitWithOfferedSelectors is the copy of a unit a request whose
// listings and answer schema name one selector per typed window-table
// identity (§391 T2) prints (§391 B1): every native_refs observation_id and
// every support_refs entry that names a later witness of a table is printed
// as the selector the request lists for that table — the one window-table
// twin decision (twins: RuntimeMeasurementContract.TraceWindowTableRecordTwins,
// the map OfferedSelector reads; a native reference keeps its view). Only the
// printed copy changes: the explorer's stored handoff, its binding and
// digests, the unit's eligibility and budget checks and its current-address
// status read the explorer's own selectors, and a reference's row_indices
// stay valid because twin tables carry identical rows (the table guard). A
// nil or empty map returns the unit unchanged.
func investigationUnitWithOfferedSelectors(u types.InvestigationInterpretationUnit, twins map[string]string) types.InvestigationInterpretationUnit {
	if len(twins) == 0 {
		return u
	}
	out := u
	out.NativeRefs = append([]types.InvestigationNativeRowReference(nil), u.NativeRefs...)
	for i, ref := range out.NativeRefs {
		if rep, twin := twins[ref.ObservationID]; twin {
			out.NativeRefs[i].ObservationID = rep
		}
	}
	out.SupportRefs = append([]string(nil), u.SupportRefs...)
	for i, ref := range out.SupportRefs {
		if rep, twin := twins[strings.TrimSpace(ref)]; twin {
			out.SupportRefs[i] = rep
		}
	}
	return out
}

// previewInvestigationFactNarrativeWithOfferedSelectors is
// previewInvestigationFactNarrative for a request that lists one selector
// per typed window-table identity: each unit is printed through
// investigationUnitWithOfferedSelectors with that request's twin decision.
func previewInvestigationFactNarrativeWithOfferedSelectors(h *types.InvestigationNativeFactHandoff, budget int, sanitize func(string) string, nativeReferencesCurrent bool, contexts map[int][]investigationNativeReferenceContext, factSources boundedInvestigationFactSources, twins map[string]string) investigationInterpretationPreview {
	return previewInvestigationFactNarrativeWithRowSpace(h, budget, 0, sanitize, nativeReferencesCurrent, contexts, factSources, twins)
}

func previewInvestigationFactNarrativeWithRowSpace(h *types.InvestigationNativeFactHandoff, budget, rowSpace int, sanitize func(string) string, nativeReferencesCurrent bool, contexts map[int][]investigationNativeReferenceContext, factSources boundedInvestigationFactSources, twins map[string]string) investigationInterpretationPreview {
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
	referenceBases := make(map[int]string)
	publishedBases := make(map[int]string)
	requiredRowBytes := make(map[int]int)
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
			raw, _ := json.Marshal(investigationUnitWithOfferedSelectors(unit, twins))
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
				part += "  native_reference_status=" + status + "; Address validation does not validate text, arithmetic, causality or diagram notes"
				confirmed := part + ".\n\n"
				part += ", and does not certify row publication.\n\n"
				if context := contexts[i]; nativeReferencesCurrent && len(context) > 0 {
					withoutScope := len(part)
					if limits := investigationNativeReferenceLimits(context); len(limits) > 0 {
						encoded, _ := json.Marshal(limits)
						part += "  native_reference_limits=" + string(encoded) + "\n\n"
						confirmed += "  native_reference_limits=" + string(encoded) + "\n\n"
					}
					// Keep the original unit, status and all reference metadata atomic
					// under the SAME existing narrative budget. No context truncation.
					base = part
					referenceBases[i] = part
					// Publication is witnessed separately, for every cited
					// view in this request. Only then is a second warning
					// about missing publication redundant.
					if len(context) == len(unit.NativeRefs) && !slices.ContainsFunc(context, func(c investigationNativeReferenceContext) bool {
						return !c.publishedInRequest
					}) {
						publishedBases[i] = confirmed
					}
					encoded, _ := json.Marshal(investigationNativeReferenceNavigation(context))
					part += "  native_reference_context=" + string(encoded) + "\n\n"
					encoded, _ = json.Marshal(compactInvestigationNativeReferenceContexts(context))
					compactPart = base + "  native_reference_context=" + string(encoded) + "\n\n"
					// A group-local claim must not outlive its actual population.
					// If even compact coordinates do not fit, omit the whole unit.
					for _, ref := range context {
						if ref.requireCitedRows {
							base = compactPart
							if len(part) <= len(base) {
								base = part
							}
							requiredRowBytes[i] = len(base) - withoutScope
							break
						}
					}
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
	// A short last partition must not win simply because an earlier,
	// mandatory annotation grew. Reserve complete disjoint raw rosters
	// atomically, with their original row metadata and narrative limits.
	var plan investigationCitationPlan
	if unitMode && nativeReferencesCurrent && factSources != nil && len(factSources) == 0 {
		set := publishedInvestigationRows{contexts: contexts}
		for _, unit := range h.InterpretationUnits {
			set.units = append(set.units, investigationUnitWithOfferedSelectors(unit, twins))
		}
		plan = set.rowCitationPlan()
	}
	for _, i := range append(exact, other...) {
		if len(plan.partitions) != 0 && slices.Contains(shown, i) {
			continue
		}
		group := linkedInvestigationUnits(i, plan.partitions)
		space, cost, valid := rowSpace, 0, true
		for _, j := range group {
			if !eligible[j] {
				valid = false
				break
			}
			part := parts[j]
			if bases[j] != "" {
				part = bases[j]
			}
			// Unused row space covers only mandatory row navigation,
			// never text, optional detail or an omitted finding.
			credit := min(space, requiredRowBytes[j])
			space -= credit
			cost += len(part) - credit
		}
		if valid && cost <= budget-baseBytes {
			rowSpace, baseBytes = space, baseBytes+cost
			shown = append(shown, group...)
		}
	}
	// Reserve whole eligible units with their current source-owned limits
	// first. Optional navigation cannot crowd out a finding or its limits.
	// Then spend only the remaining budget on whole full/compact descriptors.
	if len(plan.partitions) > 0 {
		slices.Sort(shown)
	}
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
				// Keep aligned producer details ahead of optional source
				// navigation. Never abbreviate notes or displace a unit.
				context := contexts[i]
				rows := compactInvestigationNativeReferenceContexts(context)
				hasDetails := false
				for j := range rows {
					rows[j].RowDetails = context[j].RowDetails
					hasDetails = hasDetails || len(rows[j].RowDetails) > 0
				}
				if hasDetails {
					// Only the exact view already published in this request
					// can supply its own header. Share columns first, then
					// its display title; never drop a coordinate or row note.
					for header := 0; header < 5; header++ {
						prefix := referenceBases[i]
						if header >= 3 {
							if prefix = publishedBases[i]; prefix == "" {
								break
							}
						}
						if header > 0 {
							for j := range rows {
								if context[j].publishedInRequest {
									rows[j].Columns, rows[j].ColumnsInView = nil, true
									if header == 2 {
										rows[j].Label = ""
									}
									// After all full profiles, reuse only a separately
									// bound supplement already shown in this request.
									// Keep every row, annotation and original use limit.
									if header == 4 && len(context[j].rowDetailCores) == len(rows[j].Rows) {
										rows[j].RowDetails = context[j].rowDetailCores
									}
								}
							}
						}
						encoded, _ := json.Marshal(rows)
						withDetails := prefix + "  native_reference_context=" + string(encoded) + "\n\n"
						if cost := len(withDetails) - len(bases[i]); cost <= extra {
							part, compactCost = withDetails, cost
							break
						}
					}
				}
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
		out.partial = true
		kind := "legacy paragraphs"
		if unitMode {
			kind = "declared units"
			for _, part := range parts {
				out.unitBytes = append(out.unitBytes, len(part))
			}
		}
		b.WriteString(investigationOmissionNotice(kind, len(parts), shown, out.totalBytes-out.publishedBytes))
	}
	out.shown = shown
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
