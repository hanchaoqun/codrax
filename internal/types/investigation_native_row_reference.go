package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	MaxInvestigationNativeRowReferences = 8
	MaxInvestigationNativeRowIndices    = 32
)

var InvestigationNativeRowBudgetTeaching = fmt.Sprintf("Per unit: up to %d distinct observation_id/view pairs. Combine compared groups in one row_indices array per pair (1–%d unique original zero-based indices). Split independent findings across units, never truncate support.", MaxInvestigationNativeRowReferences, MaxInvestigationNativeRowIndices)

var InvestigationNativeRowReferenceTeaching = InvestigationNativeRowBudgetTeaching + " In each unit cite each operand's metric, phase and group in its own view, even for equal numbers. Another unit's references cannot supply missing operands. Totals do not cite breakdowns or extend local cutoffs. Respect source, range, units and notes. Never swap evidence to repair a link. Keep verified row_indices in native_refs when correcting a selector; support_refs strings cannot cite rows. Addresses do not verify explanations, arithmetic, causes or diagrams."

// A row address has no model-authored measurement, source alias or scope label.
// It resolves only inside one exact current producer table and its query.
type InvestigationNativeRowReference struct {
	ObservationID string                 `json:"observation_id"`
	View          RuntimeMeasurementView `json:"view"`
	RowIndices    []int                  `json:"row_indices"`
}

func (r InvestigationNativeRowReference) valid() bool {
	return len(r.rowIssues(InvestigationNativeRowIssue{})) == 0
}

// Collect before applying the disclosure budget. Positions identify entries
// of the submitted array, not replacements. A nil count is shape-only.
func (r InvestigationNativeRowReference) rowIssues(base InvestigationNativeRowIssue) []InvestigationNativeRowIssue {
	n := len(r.RowIndices)
	invalidCount := n == 0 || n > MaxInvestigationNativeRowIndices
	if invalidCount {
		base.SubmittedCount, base.MaxIndices = &n, MaxInvestigationNativeRowIndices
	}
	if strings.TrimSpace(r.ObservationID) == "" || !r.View.IsValid() || invalidCount {
		base.Code = "invalid_ref_shape"
		return []InvestigationNativeRowIssue{base}
	}
	var issues []InvestigationNativeRowIssue
	seen := map[int]bool{}
	for pos, i := range r.RowIndices {
		if i < 0 || base.RowCount != nil && i >= *base.RowCount {
			base.Code, base.RowPosition = "row_out_of_range", &pos
			issues = append(issues, base)
		}
		if seen[i] {
			base.Code, base.RowPosition = "duplicate_row", &pos
			issues = append(issues, base)
		}
		seen[i] = true
	}
	return issues
}

type InvalidInvestigationNativeRow struct {
	Unit int `json:"unit"`
	Ref  int `json:"ref"`
}

// InvestigationNativeRowRepairs carries only bounded, zero-based positions
// and checked view names. Never replay a submitted ID, row payload or prose.
type InvestigationNativeRowRepairs struct {
	InvalidRows []InvalidInvestigationNativeRow `json:"-"`
	Entries     []InvestigationNativeRowIssue   `json:"entries"`
	Omitted     int                             `json:"omitted"`
}

type InvestigationNativeRowIssue struct {
	UnitIndex      int                    `json:"unit_index"`
	RefIndex       int                    `json:"ref_index"`
	View           RuntimeMeasurementView `json:"view,omitempty"`
	Code           string                 `json:"code"`
	RowCount       *int                   `json:"row_count,omitempty"`
	RowPosition    *int                   `json:"row_position,omitempty"`
	SubmittedCount *int                   `json:"submitted_count,omitempty"`
	MaxIndices     int                    `json:"max_indices,omitempty"`
	MaxRefs        int                    `json:"max_refs,omitempty"`
}

// IndexEdits returns an ordered, complete list of individually replaceable
// indices. A table selection conflict or an omitted issue needs a full retry.
// Both retained JSON-pointer edits and the compact picker use this boundary.
func (r InvestigationNativeRowRepairs) IndexEdits(units []InvestigationInterpretationUnit) []InvestigationNativeRowIssue {
	if r.Omitted != 0 {
		return nil
	}
	for i, issue := range r.Entries {
		u, j := issue.UnitIndex, issue.RefIndex
		if issue.Code != "row_out_of_range" || issue.RowPosition == nil || issue.RowCount == nil || u < 0 || u >= len(units) || j < 0 || j >= len(units[u].NativeRefs) {
			return nil
		}
		ref := units[u].NativeRefs[j]
		pos, n := *issue.RowPosition, *issue.RowCount
		if ref.View != issue.View || n <= 0 || pos < 0 || pos >= len(ref.RowIndices) || ref.RowIndices[pos] < n {
			return nil
		}
		if i > 0 {
			prev := r.Entries[i-1]
			if u < prev.UnitIndex || u == prev.UnitIndex && (j < prev.RefIndex || j == prev.RefIndex && pos <= *prev.RowPosition) {
				return nil
			}
		}
	}
	return r.Entries
}

func (r *InvestigationNativeRowRepairs) add(issue InvestigationNativeRowIssue) {
	const maxIssues = 8
	if len(r.Entries) == maxIssues {
		r.Omitted++
		return
	}
	r.Entries = append(r.Entries, issue)
}

func (r *InvestigationNativeRowRepairs) tooManyRefs(unit, n int) {
	r.add(InvestigationNativeRowIssue{
		UnitIndex: unit, RefIndex: MaxInvestigationNativeRowReferences, Code: "too_many_refs",
		SubmittedCount: &n, MaxRefs: MaxInvestigationNativeRowReferences,
	})
}

// InvestigationNativeRowShapeRepairs needs no selection. In particular, an
// invalid unit cannot grant a table by implicitly selecting one of its rows.
// Report positions and limits only, never source, view, or patch authority.
func InvestigationNativeRowShapeRepairs(units []InvestigationInterpretationUnit) InvestigationNativeRowRepairs {
	var repairs InvestigationNativeRowRepairs
	if len(units) > MaxInvestigationInterpretationUnits {
		return repairs
	}
	for i, unit := range units {
		if n := len(unit.NativeRefs); n > MaxInvestigationNativeRowReferences {
			repairs.tooManyRefs(i, n)
			continue
		}
		for j, ref := range unit.NativeRefs {
			for _, issue := range ref.rowIssues(InvestigationNativeRowIssue{UnitIndex: i, RefIndex: j}) {
				repairs.add(issue)
			}
		}
	}
	return repairs
}

func investigationNativeRowBindings(h *InvestigationNativeFactHandoff, c *RuntimeMeasurementContract, repairs *InvestigationNativeRowRepairs) (map[string]string, bool) {
	selected, ok := BindInvestigationNativeFactHandoff(h, c)
	if !ok {
		return nil, false
	}
	type pair struct {
		id   string
		view RuntimeMeasurementView
	}
	tables := map[pair]RuntimeMeasurementTable{}
	for _, receipt := range selected {
		tables[pair{receipt.ObservationID, receipt.View}] = *receipt.BoundTable
	}
	// Only for rejected addresses. Keep lengths, not tables: navigation
	// cannot supply a source or a binding for an unselected pair.
	var lengths map[pair]int
	unselectedLength := func(key pair) (int, bool) {
		if lengths == nil {
			lengths = make(map[pair]int)
			for _, choice := range c.Choices() {
				if _, current := choice.NativeSourceTitleBasis(); current && choice.EventData == nil {
					lengths[pair{choice.ObservationID, choice.View}] = len(choice.Rows)
				}
			}
		}
		n, exists := lengths[key]
		return n, exists
	}
	bindings := map[string]string{}
	valid := true
	for i, unit := range h.InterpretationUnits {
		if !unit.Valid() {
			valid = false
			if repairs == nil {
				return nil, false
			}
			if n := len(unit.NativeRefs); n > MaxInvestigationNativeRowReferences {
				repairs.tooManyRefs(i, n)
				continue
			}
		}
		seen := map[pair]bool{}
		for j, ref := range unit.NativeRefs {
			key := pair{ref.ObservationID, ref.View}
			table, found := tables[key]
			source, current := table.NativeSourceTitleBasis()
			issue := InvestigationNativeRowIssue{UnitIndex: i, RefIndex: j}
			if ref.View.IsValid() {
				issue.View = ref.View
			}
			if current {
				n := len(table.Rows)
				issue.RowCount = &n
			}
			switch {
			case !found:
				if repairs == nil {
					return nil, false
				}
				issue.Code = "source_not_current"
				if n, available := unselectedLength(key); available {
					issue.Code, issue.RowCount = "not_selected", &n
				}
			case !current:
				issue.Code = "source_not_current"
			case seen[key]:
				issue.Code = "duplicate_view"
			}
			seen[key] = true
			issues := ref.rowIssues(issue)
			if issue.Code != "" || len(issues) > 0 {
				if repairs == nil {
					return nil, false
				}
				repairs.InvalidRows = append(repairs.InvalidRows, InvalidInvestigationNativeRow{Unit: i, Ref: j})
				if issue.Code != "" {
					repairs.add(issue)
				}
				for _, row := range issues {
					repairs.add(row)
				}
				valid = false
			}
			if !valid {
				continue
			}
			raw, err := json.Marshal([]any{source, table, ref})
			if err != nil {
				return nil, false
			}
			digest := sha256.Sum256(raw)
			bindings[fmt.Sprintf("%d/%d", i, j)] = hex.EncodeToString(digest[:])
		}
	}
	if !valid {
		return nil, false
	}
	return bindings, true
}

// Seal only after the public completion selector binds against fresh native
// sources. JSON retains addresses, never this private comparison credential.
func SealInvestigationNativeRowReferences(h *InvestigationNativeFactHandoff, c *RuntimeMeasurementContract) bool {
	return sealInvestigationNativeRowReferences(h, c, nil)
}

// SealInvestigationNativeRowReferencesWithRepairs uses the same all-or-nothing
// binder as revalidation, continuing only to report other bad addresses.
func SealInvestigationNativeRowReferencesWithRepairs(h *InvestigationNativeFactHandoff, c *RuntimeMeasurementContract) (InvestigationNativeRowRepairs, bool) {
	var repairs InvestigationNativeRowRepairs
	ok := sealInvestigationNativeRowReferences(h, c, &repairs)
	return repairs, ok
}

func sealInvestigationNativeRowReferences(h *InvestigationNativeFactHandoff, c *RuntimeMeasurementContract, repairs *InvestigationNativeRowRepairs) bool {
	if h == nil {
		return false
	}
	h.nativeRowBindings = nil
	bindings, ok := investigationNativeRowBindings(h, c, repairs)
	if ok {
		h.nativeRowBindings = bindings
	}
	return ok
}

// Rebinding verifies an address and its unchanged source/query/table, not prose
// correctness or prompt publication. The caller also requires current accepted
// completion ownership; a reconstructed handoff cannot acquire that ownership.
func InvestigationNativeRowReferencesCurrent(h *InvestigationNativeFactHandoff, c *RuntimeMeasurementContract) bool {
	if h == nil || len(h.nativeRowBindings) == 0 {
		return false
	}
	current, ok := investigationNativeRowBindings(h, c, nil)
	if !ok || len(current) != len(h.nativeRowBindings) {
		return false
	}
	for key, digest := range current {
		if h.nativeRowBindings[key] != digest {
			return false
		}
	}
	return true
}
