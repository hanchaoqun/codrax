package agent

import (
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Publish the producer's annotations for the rows actually previewed, including
// non-contiguous timeline samples. Stage definitions and references together:
// an omitted record cannot seed the dictionary or claim note completeness.
func (n runtimeMeasurementNoteNavigation) publishRowNotes(b *strings.Builder, t types.RuntimeMeasurementTable, preview measurementHandoffPreview, written map[string]bool, p *answerDocNativePresentationReceipt) []string {
	if len(t.RowNoteIndices) == 0 || len(preview.Rows) == 0 || !t.IsValid() {
		return nil
	}
	var notes []string
	annotations := t.RowAnnotations()
	for i := range preview.Rows {
		pos := i
		if len(preview.SourceRowIndices) > 0 {
			pos = preview.SourceRowIndices[i]
		}
		note := annotations[pos]
		if note != "" && !written[note] {
			notes = append(notes, note)
		}
	}
	if len(notes) == 0 {
		return nil
	}
	pending := make(runtimeMeasurementNoteNavigation, len(n))
	for k, v := range n {
		pending[k] = v
	}
	var definitions strings.Builder
	refs := pending.references(&definitions, notes)
	nav := "  additional_note_refs=" + refs + "\n"
	if p != nil && len(nav) > nativePresentationNavigationByteLimit-p.navigationBytes || !p.takePresentationBytes(definitions.Len()) {
		return nil
	}
	b.WriteString(definitions.String())
	p.writePresentationNavigation(b, nav)
	for _, note := range notes {
		n[note] = pending[note]
	}
	return notes
}

// After optional deletion a row note may occupy a former scope or boundary
// slot. Only the row preview can publish it, even if previously interned.
func measurementGeneralNotes(t types.RuntimeMeasurementTable) []string {
	if len(t.RowNoteIndices) == 0 {
		return t.Notes
	}
	rowNotes := make(map[string]bool, len(t.RowNoteIndices))
	for _, note := range t.RowAnnotations() {
		if note != "" {
			rowNotes[note] = true
		}
	}
	var general []string
	for _, note := range t.Notes {
		if !rowNotes[note] {
			general = append(general, note)
		}
	}
	return general
}
