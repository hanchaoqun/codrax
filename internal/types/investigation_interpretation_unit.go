package types

import "strings"

const MaxInvestigationInterpretationUnits = 16

// A model-authored explanation and its declared limits travel together. Refs
// locate proposed support only; they grant no measurement or causal authority.
type InvestigationInterpretationUnit struct {
	Text        string                            `json:"text"`
	Boundaries  []string                          `json:"boundaries,omitempty"`
	SupportRefs []string                          `json:"support_refs,omitempty"`
	NativeRefs  []InvestigationNativeRowReference `json:"native_refs,omitempty"`
}

const InvestigationInterpretationFormTeaching = "Provide non-empty interpretation_units and omit interpretation, or provide legacy interpretation as a string; an empty string explicitly means no independent interpretation. Do not omit both."

const InvestigationFindingTeaching = "Hand off incremental findings only. Each unit requires nonblank text for one finding, with its boundaries and citations. Do not restate table values."

const InvestigationInterpretationUnitsTeaching = InvestigationFindingTeaching + " Units share a byte budget; each is shown or omitted whole. Cite each compared group's own rows in native_refs when offered; support_refs are other locators, not proof. " + InvestigationInterpretationFormTeaching + " Units take precedence. In runtime-only answers based on direct query results, only current independent_analysis units can carry findings forward; legacy text stays audit-only. Neither is causal proof."

func (u InvestigationInterpretationUnit) Valid() bool {
	return strings.TrimSpace(u.Text) != "" && u.validAttachments()
}

// MissingTextOnly is a structural repair, not evidence validation. The
// native row binder still checks each address against the current selection.
func (u InvestigationInterpretationUnit) MissingTextOnly() bool {
	return strings.TrimSpace(u.Text) == "" && u.validAttachments()
}

func (u InvestigationInterpretationUnit) validAttachments() bool {
	if len(u.Boundaries) > 8 || len(u.SupportRefs) > 16 || len(u.NativeRefs) > MaxInvestigationNativeRowReferences {
		return false
	}
	valid := true
	for _, ref := range u.NativeRefs {
		valid = valid && ref.valid()
	}
	for _, fields := range [][]string{u.Boundaries, u.SupportRefs} {
		for _, field := range fields {
			valid = valid && strings.TrimSpace(field) != ""
		}
	}
	return valid
}

func cloneInvestigationInterpretationUnits(in []InvestigationInterpretationUnit) []InvestigationInterpretationUnit {
	if in == nil {
		return nil
	}
	out := make([]InvestigationInterpretationUnit, len(in))
	for i, unit := range in {
		out[i] = unit
		out[i].Boundaries = append([]string(nil), unit.Boundaries...)
		out[i].SupportRefs = append([]string(nil), unit.SupportRefs...)
		out[i].NativeRefs = append([]InvestigationNativeRowReference(nil), unit.NativeRefs...)
		for j, ref := range unit.NativeRefs {
			out[i].NativeRefs[j].RowIndices = append([]int(nil), ref.RowIndices...)
		}
	}
	return out
}
