package types

// ResolveRuntimeNativeFactDisplay is the shared, ordered presentation plan
// for both the answer request and the document publisher. Only explicitly
// selected views have layout intent (a complete supported surface can
// position them). Defaults remain separate: only a complete table covers
// them. Inspection, citation and prompt visibility select neither.
func ResolveRuntimeNativeFactDisplay(h *InvestigationNativeFactHandoff, rm *RequestModel, c *RuntimeMeasurementContract) (explicit, defaults []AnswerRuntimeMeasurementReceipt, unavailable int) {
	selected, unavailable := ResolveInvestigationNativeAnswerDisplay(h, rm, c)
	// Resolve the original witness first. Only a verified twin can then
	// use the offered selector. Never transfer authority by content alone.
	seen := make(map[string]bool, len(selected))
	for _, r := range selected {
		offered, ok := c.OfferedReceipt(r)
		if !ok {
			unavailable++
			continue
		}
		key := nativeAnswerDisplayKey(offered)
		if !seen[key] {
			seen[key] = true
			explicit = append(explicit, offered)
		}
	}
	return explicit, RuntimeNativeFactDisplaySelections(rm, c), unavailable
}

// RuntimeNativeFactDisplaySelections is a display default, not a hard gate.
// A finite fact profile or required dimensions select this presentation domain; no labels,
// request text, answer prose or inferred keyword relevance is inspected.
func RuntimeNativeFactDisplaySelections(rm *RequestModel, contract *RuntimeMeasurementContract) []AnswerRuntimeMeasurementReceipt {
	if !RuntimeNativeFactDisplayDomain(rm) {
		return nil
	}
	var selected []AnswerRuntimeMeasurementReceipt
	choices := contract.Offer()
	defaults := map[string]int{}
	for _, table := range choices {
		if table.DefaultPresentation {
			defaults[table.ObservationID]++
		}
	}
	for _, table := range choices {
		if table.DefaultPresentation && defaults[table.ObservationID] == 1 {
			selected = append(selected, AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View})
		}
	}
	// Keep every original selector available, but display a complete exact
	// repeated population once. Query-envelope diagnostics remain in their
	// original publications; differing table notes do not share this identity.
	seen := map[string]bool{}
	out := selected[:0]
	for _, receipt := range selected {
		key := RuntimeMeasurementDisplayKey(receipt, contract)
		if !seen[key] {
			seen[key] = true
			out = append(out, receipt)
		}
	}
	return out
}

// This existing typed fact domain is shared by producer defaults and explicit
// investigation display intent. It does not confer any evidence authority.
func RuntimeNativeFactDisplayDomain(rm *RequestModel) bool {
	if rm == nil || rm.RuntimeQuestionProfile == nil || rm.SourceInventoryProfile.Active() {
		return false
	}
	// Overall analysis breadth does not erase an independently requested
	// finite fact dimension. This supplies display only, never causal scope.
	switch rm.RuntimeQuestionProfile.Scope {
	case RuntimeQuestionScopeBoundedFactSet, RuntimeQuestionScopeBoundedEffectVerdict,
		RuntimeQuestionScopeCausalDiagnosis, RuntimeQuestionScopeRelationAnalysis, RuntimeQuestionScopeSystemOverview:
	default:
		return false
	}
	// A bounded fact request already declares its finite domain. Do not require
	// the analyzer to repeat it in a second optional profile just for display.
	// Explicit dimensions still own presentation when present, and broader
	// analysis scopes continue to require an independent fact dimension.
	requested := !rm.RequestedAnswerDimensions.Active() &&
		rm.RuntimeQuestionProfile.Scope == RuntimeQuestionScopeBoundedFactSet &&
		len(rm.RuntimeQuestionProfile.FactFamilies) > 0
	if rm.RequestedAnswerDimensions.Active() {
		for _, dimension := range rm.RequestedAnswerDimensions.Dimensions {
			if !dimension.Required {
				continue
			}
			switch dimension.Role {
			case RequestedAnswerDimensionObservedValue, RequestedAnswerDimensionMemberSet, RequestedAnswerDimensionCount:
				requested = true
			}
		}
	}
	return requested
}

const RuntimeNativeFactDisplayTeaching = "Each final_display status applies only to its observation_id/view. A summary does not include a separate detail view. Do not promise an appendix or rows the answer does not deliver. Keep original units, unknowns and coverage limits. Do not infer names, states, time alignment or causes. A pure fact request needs no extra interpretation. Keep requested effects, business explanations, source-code and causal analysis in separate evidence-supported blocks."
