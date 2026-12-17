package types

func (c *RuntimeMeasurementContract) qualifyNativeDisplayDimensions(rm *RequestModel) {
	c.displayDimensionIndices = nativeDisplayDimensionIndices(rm)
	c.displayPopulationKeys = map[string][]int{}
	if len(c.displayDimensionIndices) == 0 {
		return
	}
	requested := map[int]*RuntimeRosterRequest{}
	for _, dim := range runtimeRequestedRosterDimensions(rm) {
		requested[dim.Index] = dim.RuntimeRoster
	}
	for _, table := range c.Choices() {
		key := table.ObservationID + "\x00" + string(table.View)
		display, complete := table.HasCompleteNativeDisplayPopulation(), table.coversMemberSetData(rm)
		for _, idx := range c.displayDimensionIndices {
			r := requested[idx]
			if (r == nil && display) || (complete && table.matchesRoster(r)) {
				c.displayPopulationKeys[key] = append(c.displayPopulationKeys[key], idx)
			}
		}
	}
}

// Index ownership is a current typed presentation decision. No label, source
// quote, user wording or answer prose is inspected. Source-bound dimensions
// remain source obligations even when native facts are available beside them.
func nativeDisplayDimensionIndices(rm *RequestModel) []int {
	if rm == nil || rm.RuntimeQuestionProfile == nil || rm.SourceInventoryProfile.Active() || !rm.RequestedAnswerDimensions.Active() {
		return nil
	}
	switch rm.RuntimeQuestionProfile.Scope {
	case RuntimeQuestionScopeBoundedFactSet, RuntimeQuestionScopeBoundedEffectVerdict, RuntimeQuestionScopeCausalDiagnosis, RuntimeQuestionScopeRelationAnalysis, RuntimeQuestionScopeSystemOverview:
	default:
		return nil
	}
	counts, sourceOwned := map[int]int{}, map[int]bool{}
	for _, hint := range rm.AnalyzerHints.RequiredFileHints {
		if CanonicalRequestedDimensionSource(hint.Path) == "" {
			continue
		}
		for _, index := range hint.RequestedDimensionIndices {
			sourceOwned[index] = true
		}
	}
	for _, dim := range rm.RequestedAnswerDimensions.Dimensions {
		counts[dim.Index]++
	}
	var indices []int
	for _, dim := range rm.RequestedAnswerDimensions.Dimensions {
		if dim.Index > 0 && counts[dim.Index] == 1 && !sourceOwned[dim.Index] && dim.Required && dim.Role == RequestedAnswerDimensionMemberSet {
			indices = append(indices, dim.Index)
		}
	}
	return indices
}

// NativeDisplayDimensionChoices publishes metadata only when at least one
// complete producer-owned display population is currently available.
func (c *RuntimeMeasurementContract) NativeDisplayDimensionChoices() []int {
	if c == nil {
		return nil
	}
	available := map[int]bool{}
	for _, indices := range c.displayPopulationKeys {
		for _, idx := range indices {
			available[idx] = true
		}
	}
	var indices []int
	for _, idx := range c.displayDimensionIndices {
		if available[idx] {
			indices = append(indices, idx)
		}
	}
	return indices
}

// NativeDisplayDimensionsForSelector is exactly the subset which the public
// block binder would accept for this selector, not the union across tables.
func (c *RuntimeMeasurementContract) NativeDisplayDimensionsForSelector(id string, v RuntimeMeasurementView) []int {
	if c == nil {
		return nil
	}
	return append([]int(nil), c.displayPopulationKeys[id+"\x00"+string(v)]...)
}

// BoundNativeDisplayDimensions rebinds against the current contract. This is
// visible display coverage for explicitly selected indices, not complete
// investigation/capture coverage or semantic/causal relevance certification.
func BoundNativeDisplayDimensions(block AnswerBlock, c *RuntimeMeasurementContract) ([]int, bool) {
	if block.Kind != BlockTable || block.RuntimeMeasurement == nil || len(block.RequestedDimensionIndices) == 0 {
		return nil, false
	}
	receipt := *block.RuntimeMeasurement
	if !BindRuntimeMeasurementReceipt(&receipt, c) {
		return nil, false
	}
	allowed, seen := map[int]bool{}, map[int]bool{}
	for _, index := range c.displayPopulationKeys[receipt.ObservationID+"\x00"+string(receipt.View)] {
		allowed[index] = true
	}
	for _, index := range block.RequestedDimensionIndices {
		if !allowed[index] || seen[index] {
			return nil, false
		}
		seen[index] = true
	}
	return append([]int(nil), block.RequestedDimensionIndices...), true
}
