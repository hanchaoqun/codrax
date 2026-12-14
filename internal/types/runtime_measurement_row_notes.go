package types

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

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
