package types

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

// AppendRowDetails preserves the producer's existing single note for
// renderers. Only the producer knows the boundaries, including empty rows.
func (t *RuntimeMeasurementTable) AppendRowDetails(prefix string, rows []string) {
	var b strings.Builder
	b.WriteString(prefix)
	offsets := []int{b.Len()}
	for _, s := range rows {
		b.WriteString(s)
		offsets = append(offsets, b.Len())
	}
	if b.Len() == 0 {
		return
	}
	t.Notes = append(t.Notes, b.String())
	if b.Len() > len(prefix) {
		t.RowDetailOffsets, t.RowDetailKey = offsets, runtimeSamplingDigest(b.String())
	}
}

func (t RuntimeMeasurementTable) validRowDetails() bool {
	offsets := t.RowDetailOffsets
	if len(offsets) == 0 {
		return t.RowDetailKey == "" && len(t.SharedRowDetailBytes) == 0 && len(t.RowDetailCoreBytes) == 0
	}
	if len(offsets) != len(t.Rows)+1 || len(t.RowDetailKey) != sha256.Size*2 {
		return false
	}
	if _, err := hex.DecodeString(t.RowDetailKey); err != nil {
		return false
	}
	for i, end := range offsets {
		if end < 0 || i > 0 && end < offsets[i-1] {
			return false
		}
	}
	if len(t.SharedRowDetailBytes) != 0 {
		if len(t.SharedRowDetailBytes) != len(t.Rows) {
			return false
		}
		for i, size := range t.SharedRowDetailBytes {
			if size < 0 || size > offsets[i+1]-offsets[i] {
				return false
			}
		}
	}
	if len(t.RowDetailCoreBytes) != 0 {
		if len(t.RowDetailCoreBytes) != len(t.Rows) {
			return false
		}
		for i, size := range t.RowDetailCoreBytes {
			width := offsets[i+1] - offsets[i]
			if size < 0 || size > width || size == 0 && width != 0 {
				return false
			}
		}
	}
	return true
}

// A removed, shortened or changed optional note supplies no coordinates.
// Do not search its text for labels or reconstruct it from another view.
func (t RuntimeMeasurementTable) RowDetails() []string {
	rows, _ := t.rowDetailSlot()
	return rows
}

// RowDetailCores returns an all-row compact display only for the unchanged
// native table and its original producer note. Never guess a text boundary.
func (t RuntimeMeasurementTable) RowDetailCores() []string {
	if len(t.RowDetailCoreBytes) == 0 || !t.HasNativeMeasurementFacts() {
		return nil
	}
	rows, slot := t.rowDetailSlot()
	if slot < 0 {
		return nil
	}
	shorter := false
	for i, size := range t.RowDetailCoreBytes {
		shorter = shorter || size < len(rows[i])
		rows[i] = rows[i][:size]
		if !utf8.ValidString(rows[i]) {
			return nil
		}
	}
	if !shorter {
		return nil
	}
	return rows
}

func (t RuntimeMeasurementTable) rowDetailSlot() ([]string, int) {
	offsets := t.RowDetailOffsets
	if len(offsets) == 0 || !t.validRowDetails() {
		return nil, -1
	}
	for index, note := range t.Notes {
		if len(note) != offsets[len(offsets)-1] || runtimeSamplingDigest(note) != t.RowDetailKey {
			continue
		}
		out := make([]string, len(t.Rows))
		for i := range out {
			out[i] = note[offsets[i]:offsets[i+1]]
			if !utf8.ValidString(out[i]) {
				return nil, -1
			}
		}
		return out, index
	}
	return nil, -1
}

// AppendRowNotes binds a producer's row annotations before any optional
// deletions. A key is only a lookup aid: the source receipt still verifies
// the publication, including indices, keys and retained Notes.
func (t *RuntimeMeasurementTable) AppendRowNotes(notes []string) {
	if len(notes) == 0 {
		return
	}
	for len(t.RowNoteKeys) < len(t.Notes) {
		t.RowNoteKeys = append(t.RowNoteKeys, "")
	}
	for _, note := range notes {
		key := ""
		if strings.TrimSpace(note) != "" {
			key = runtimeSamplingDigest(note)
		}
		t.RowNoteIndices = append(t.RowNoteIndices, len(t.Notes))
		t.RowNoteKeys = append(t.RowNoteKeys, key)
		t.Notes = append(t.Notes, note)
	}
}

func (t RuntimeMeasurementTable) validRowNoteBindings() bool {
	if len(t.RowNoteIndices) == 0 {
		return len(t.RowNoteKeys) == 0
	}
	if len(t.RowNoteIndices) != len(t.Rows) {
		return false
	}
	for _, index := range t.RowNoteIndices {
		if index < 0 {
			return false
		}
		if len(t.RowNoteKeys) == 0 {
			// Unkeyed tables still require a present, non-empty slot.
			if index >= len(t.Notes) || strings.TrimSpace(t.Notes[index]) == "" {
				return false
			}
			continue
		}
		if index >= len(t.RowNoteKeys) || len(t.RowNoteKeys[index]) != sha256.Size*2 {
			return false
		}
		if _, err := hex.DecodeString(t.RowNoteKeys[index]); err != nil {
			return false
		}
	}
	return true
}

// RowAnnotations returns only present annotations in original row order.
// A deleted optional note leaves an empty slot, never a shifted binding.
func (t RuntimeMeasurementTable) RowAnnotations() []string {
	if len(t.RowNoteIndices) == 0 || !t.validRowNoteBindings() {
		return nil
	}
	var current map[string]string
	if len(t.RowNoteKeys) != 0 {
		current = make(map[string]string, len(t.Notes))
		for _, note := range t.Notes {
			current[runtimeSamplingDigest(note)] = note
		}
	}
	out := make([]string, len(t.RowNoteIndices))
	for row, index := range t.RowNoteIndices {
		if current == nil {
			out[row] = t.Notes[index]
		} else {
			out[row] = current[t.RowNoteKeys[index]]
		}
	}
	return out
}
