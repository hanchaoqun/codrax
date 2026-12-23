package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A decoded span can check the visibility of its exact public table without
// recreating private state. Its original population must bind independently.
func measurementDisplayKey(table types.RuntimeMeasurementTable) string {
	b, err := json.Marshal(table)
	if err != nil || !table.IsValid() {
		return ""
	}
	return string(b)
}

// Narrative compression additionally requires the current private binding.
func nativeFactHandoffViewKey(table types.RuntimeMeasurementTable) string {
	// Identical visible cells can come from different source generations.
	// A detached copy cannot stand in for a current source-owned table.
	basis, current := table.NativeSourceTitleBasis()
	b, err := json.Marshal([]any{table, current, basis})
	if err != nil || !table.IsValid() {
		return ""
	}
	return string(b)
}

func (p *answerDocNativePresentationReceipt) observeMeasurementView(table types.RuntimeMeasurementTable, complete bool) {
	p.observeMeasurementViewDetails(table, complete, complete)
}

// Row publication and producer-note publication have separate display
// boundaries. Neither implies capture completeness or semantic authority.
// The exact full-table key keeps this diagnostic local to its own selector.
type answerDocMeasurementViewPresentation struct {
	rowsComplete  bool
	notesComplete bool
}

func (p *answerDocNativePresentationReceipt) measurementViewPresentation(table types.RuntimeMeasurementTable) answerDocMeasurementViewPresentation {
	if p == nil {
		return answerDocMeasurementViewPresentation{}
	}
	if detail, found := p.measurementViewDetails[measurementDisplayKey(table)]; found {
		return detail
	}
	complete := p.measurementViews[nativeFactHandoffViewKey(table)]
	return answerDocMeasurementViewPresentation{complete, complete}
}

func (p *answerDocNativePresentationReceipt) observeMeasurementViewDetails(table types.RuntimeMeasurementTable, rowsComplete, notesComplete bool) {
	if p == nil {
		return
	}
	key := nativeFactHandoffViewKey(table)
	if key == "" {
		return
	}
	if p.measurementViews == nil {
		p.measurementViews = map[string]bool{}
	}
	display := measurementDisplayKey(table)
	if prior, found := p.measurementViewDetails[display]; found {
		rowsComplete = rowsComplete && prior.rowsComplete
		notesComplete = notesComplete && prior.notesComplete
	}
	if p.measurementViewDetails == nil {
		p.measurementViewDetails = map[string]answerDocMeasurementViewPresentation{}
	}
	p.measurementViewDetails[display] = answerDocMeasurementViewPresentation{rowsComplete, notesComplete}
	p.measurementViews[key] = rowsComplete && notesComplete
}

// Narrative ownership and native publication are separate facts. A bounded
// preview cannot turn an accepted lifecycle field back into a second diagnosis.
// Neither ownership nor this dispatch-local projection grants evidence authority.
type answerDocNativeNarrativeProjection struct {
	text                         string
	ownsCurrentNarrative         bool
	independentUnits             bool
	selectedViews                int
	completeViews                int
	rowsCompleteViews            int
	notesCompleteViews           int
	interpretationBytes          int
	publishedInterpretationBytes int
	sanitized                    bool
}

func (p answerDocNativeNarrativeProjection) nativeViewsComplete() bool {
	return p.selectedViews > 0 && p.completeViews == p.selectedViews
}

// The runtime-only lane continues to suppress unstructured synthesis. Only an
// explicitly independent, current accepted unit handoff can cross that lane,
// and only after its native references rebind to this dispatch's exact sources
// and query scope. This is advisory transport, not validation of the units or
// their proposed support_refs. Restored intent cannot acquire this exception.
func renderAnswerDocRuntimeInterpretationUnits(ctx *types.AgentContext, p *answerDocNativePresentationReceipt) string {
	projection := answerDocSeparatedNativeFactHandoff(ctx, p)
	if !projection.ownsCurrentNarrative || !projection.independentUnits {
		return ""
	}
	return projection.text
}

func answerDocSeparatedNativeFactHandoff(ctx *types.AgentContext, p *answerDocNativePresentationReceipt) answerDocNativeNarrativeProjection {
	var projection answerDocNativeNarrativeProjection
	if ctx == nil || ctx.Mutable == nil {
		return projection
	}
	h, accepted := currentInvestigationNarrativeHandoff(ctx)
	if h == nil {
		return projection
	}
	// Eligibility and rendering use the same immutable handoff snapshot.
	projection.independentUnits = h.InterpretationRole == types.InvestigationIndependentAnalysis && len(h.InterpretationUnits) > 0
	nativeReferencesCurrent := false
	var factSources boundedInvestigationFactSources
	var referenceContexts map[int][]investigationNativeReferenceContext
	var published investigationViewPublications
	// §391 B1: the units are printed with the selectors this request lists,
	// through the one window-table twin decision (the offer's). A current
	// handoff reads it from the contract it binds to; a restored one from the
	// decision over the same results.
	var twins map[string]string
	twinsRead := false
	// Only the private current completion credential plus fresh source binding
	// can own the current narrative. Restored JSON and stale references retain
	// their conservative advisory/legacy path, independent of display budgets.
	if accepted {
		if view := types.BuildAnswerSemanticViewForAgentContext(ctx); view != nil {
			twins, twinsRead = view.RuntimeMeasurementContract.TraceWindowTableRecordTwins(), true
			if selected, ok := types.BindInvestigationNativeFactHandoff(h, view.RuntimeMeasurementContract); ok {
				factSources = investigationFactSources(ctx, selected)
				projection.ownsCurrentNarrative = true
				nativeReferencesCurrent = types.InvestigationNativeRowReferencesCurrent(h, view.RuntimeMeasurementContract)
				referenceContexts = investigationNativeReferenceContexts(h, view.RuntimeMeasurementContract)
				published = make(investigationViewPublications, len(selected))
				for _, r := range selected {
					// §391 B1: presence and completeness are the offered
					// view's: a later witness of a typed table identity is
					// presented by the selector the request offers for it,
					// and witnesses of one identity count one view.
					if offered, bound := view.RuntimeMeasurementContract.OfferedReceipt(r); bound {
						r = offered
					}
					key := investigationOfferedView{r.ObservationID, r.View}
					if _, counted := published[key]; counted {
						continue
					}
					projection.selectedViews++
					detail := p.measurementViewPresentation(*r.BoundTable)
					published[key] = detail.rowsComplete && detail.notesComplete && p.measurementViews[nativeFactHandoffViewKey(*r.BoundTable)]
					if published[key] {
						projection.completeViews++
					}
					if detail.rowsComplete {
						projection.rowsCompleteViews++
					}
					if detail.notesComplete {
						projection.notesCompleteViews++
					}
				}
			}
		}
	}
	budget := 900
	if projection.ownsCurrentNarrative {
		budget += 900
	}
	frameDraft := projection.ownsCurrentNarrative && projection.independentUnits && !ctx.Mode.IsWrite() && frameAnalysisRequest(requestModelFromContext(ctx))
	if frameDraft && p != nil && p.promptBudget != nil {
		budget = min(8*1024, budget+p.promptBudget.frameInterpretationSpare)
	}
	if !twinsRead && investigationUnitsCarryReferences(h) {
		twins = types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	}
	// Only a fully published, current selector in this very request may
	// supply column headings for a compact copy of the cited rows.
	if nativeReferencesCurrent {
		set := bindPublishedInvestigationRows(h, referenceContexts, factSources, twins, published)
		for i := range set.units {
			for j := range referenceContexts[i] {
				referenceContexts[i][j].publishedInRequest = true
			}
		}
	}
	preview := previewInvestigationFactNarrativeWithOfferedSelectors(h, budget, sanitizePriorDraftForSummary, nativeReferencesCurrent, referenceContexts, factSources, twins)
	header := "## Independent Investigation Interpretation\n\nModel-authored hypotheses, diagnostic boundaries and source/business clues; advisory only, not native measurements or proof of a causal relation.\n\n"
	if len(h.InterpretationUnits) > 0 && len(factSources) > 0 {
		header += "Keep each finding with its boundaries; support_refs are proposed locators, not verified evidence. Use the native rows and their limits for prose, tables and diagrams. Check each operand's group, scope and unit before comparing; a difference of counts alone does not identify excluded members. An opinion cannot prove or rule out a state, relation or cause.\n\n"
	} else if len(h.InterpretationUnits) > 0 {
		header += "Read each unit together with all its boundaries. Its support_refs are proposed locators, not verified evidence. Completion acceptance and delivery do not verify the unit's claims; if a unit conflicts with source-bound native facts or typed causal boundaries, use those facts/boundaries and do not promote the unit into a fact, ordered relation or root cause.\n\n"
	}
	// In a bounded fact set only cited views are dependencies of the row
	// index. Keep the full selection check for other lanes (including
	// causal questions), and the publication diagnostic for every lane.
	// A wholly unaddressed handoff has no row binding to validate. Only
	// compact it for a current, bounded native fact set; never treat a
	// stale or partly bound handoff as an unaddressed one.
	rowIndex := nativeReferencesCurrent && (projection.nativeViewsComplete() || boundedInvestigationFactScope(ctx))
	headerBudget := len(header)
	shown := preview.shown
	advisoryIndex := len(factSources) > 0 && projection.independentUnits && unaddressedInvestigationUnits(h.InterpretationUnits)
	if preview.partial && !preview.sanitized && (rowIndex || advisoryIndex) {
		if lead, body, ok := investigationPublishedRowIndex(h, referenceContexts, factSources, twins, published, len(header), budget); ok {
			header, preview.text, preview.publishedBytes = lead, body, len(body)
			shown = make([]int, len(h.InterpretationUnits))
			for i := range shown {
				shown[i] = i
			}
		} else if lead, extended := extendInvestigationPreview(preview, h, referenceContexts, factSources, twins, published, len(header), budget); lead != "" {
			header, preview = lead, extended
			shown = preview.shown
		}
	}
	if nativeReferencesCurrent && !preview.indexOnly && !preview.sanitized && len(shown) > 0 {
		// The dictionary may already occupy part of the body. Charge only
		// unspent navigation space; the original prose cap is never raised.
		spare := headerBudget - len(header) + budget - preview.publishedBytes
		if legend := investigationCitationLegend(referenceContexts, shown, spare); legend != "" {
			header = investigationIndexHeading + legend + header[len(investigationIndexHeading):]
		}
	}
	if frameDraft && p != nil {
		p.frameUnits = make(map[int]string, len(preview.shown))
		for _, i := range preview.shown {
			unit := h.InterpretationUnits[i]
			if len(unit.NativeRefs) > 0 && !nativeReferencesCurrent {
				continue
			}
			// The frame renderer can move later paragraphs to the appendix.
			// Reuse only a single paragraph so no limitation travels separately.
			body := strings.Join(append([]string{unit.Text}, unit.Boundaries...), " ")
			if !strings.ContainsAny(body, "\r\n") {
				p.frameUnits[i] = body
			}
		}
	}
	projection.sanitized = preview.sanitized
	projection.interpretationBytes = preview.totalBytes
	projection.publishedInterpretationBytes = preview.publishedBytes
	var prose strings.Builder
	if preview.indexOnly {
		prose.WriteString("## Investigation follow-up index\n\n" + preview.text + "\n")
	} else if preview.text != "" {
		prose.WriteString(header)
		prose.WriteString(preview.text + "\n\n")
	}
	if projection.sanitized {
		prose.WriteString("Interpretation safety filtering changed the displayed material; the original remains audit-only, not a second answer narrative.\n\n")
	}
	if projection.ownsCurrentNarrative && !projection.nativeViewsComplete() {
		fmt.Fprintf(&prose, "Native reference publication: %d of %d selected views are completely represented in this prompt; %d of %d selected views have all retained rows represented, and %d of %d have all producer notes represented. These are separate prompt-publication checks, not capture completeness. A failed check means partial or unconfirmed publication for that component, not missing source facts; narrative ownership does not complete it.\n\n", projection.completeViews, projection.selectedViews, projection.rowsCompleteViews, projection.selectedViews, projection.notesCompleteViews, projection.selectedViews)
	}
	projection.text = prose.String()
	return projection
}

// investigationUnitsCarryReferences reports whether a unit of the handoff
// names a native reference or a support reference.
func investigationUnitsCarryReferences(h *types.InvestigationNativeFactHandoff) bool {
	if h == nil {
		return false
	}
	for _, unit := range h.InterpretationUnits {
		if len(unit.NativeRefs) > 0 || len(unit.SupportRefs) > 0 {
			return true
		}
	}
	return false
}
