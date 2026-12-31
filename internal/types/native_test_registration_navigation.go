package types

import (
	"encoding/json"
	"slices"
)

// Method locations are navigation for the retained dispatch, never fields
// on a selector, declaration or read receipt. Charge only spare snapshot bytes.
type nativeMethodHint struct {
	Ref               string   `json:"assertion_ref"`
	File              string   `json:"file"`
	Lines             [2]int   `json:"lines"`
	InRange           []string `json:"in_range"`
	ComparatorInRange []string `json:"comparator_in_range,omitempty"`
}

type nativeMethodAnchor struct {
	id         string
	loc        AnswerSourceLocationSurface
	comparison bool
	contained  bool
}

func nativeMethodNavigationAnchors(contracts []WriteBehaviorContract) []nativeMethodAnchor {
	var anchors []nativeMethodAnchor
	for _, c := range contracts {
		if c.CommandObservation != nil || c.IndependentFunctions != nil {
			continue
		}
		loc, ok := nativeMethodLocation(c.EvidenceRef)
		if !ok {
			loc = AnswerSourceLocationSurface{}
		}
		anchors = append(anchors, nativeMethodAnchor{id: c.ID, loc: loc})
		if c.Comparator != nil && c.Comparator.Relation == WriteBehaviorComparatorSameAs {
			other, ok := nativeMethodComparison(c)
			if !ok {
				other = AnswerSourceLocationSurface{}
			}
			anchors = append(anchors, nativeMethodAnchor{id: c.ID, loc: other, comparison: true})
		}
	}
	return anchors
}

func (g *NativeTestRegistrationAuthorization) appendMethodHints(report *ChangeReport) {
	if len(g.identityChoices) == 0 || len(report.ExistingTestExecutions) == 0 {
		return
	}
	// Review seats are a work budget. Use the retained dispatch's complete
	// contracts, including other IDs that cite the same assertion.
	anchors := nativeMethodNavigationAnchors(g.Contracts)
	if len(anchors) == 0 {
		return
	}

	index := NewNativeTestInvocationIndex(report)
	receipts := g.historicalMethodReceipts(report, index)

	// No positional zip: selectors may be deduplicated, filtered or reordered.
	const guide = "Historical method lines (inclusive). Contract IDs by source (in_range) and same_as reference (comparator_in_range), not proof. Review every ID per method, even beyond queue entries. Re-read the whole file; bind only tested inputs and results.\n"
	var hints []nativeMethodHint
	shown := make(map[string]bool)
	for _, choice := range g.identityChoices {
		row := -1
		for i, t := range report.TestResults {
			if t.Suite == choice.AssertionSuite && t.AssertionID == choice.AssertionID {
				if row >= 0 {
					row = -1
					break
				}
				row = i
			}
		}
		if row < 0 {
			continue
		}
		for j, r := range receipts {
			if r == nil || !index.Matches(j, row) || !slices.ContainsFunc(anchors, func(a nativeMethodAnchor) bool { return a.loc.File == r.TestPath }) {
				continue
			}
			digest := ExistingTestAssertionDigest(report.TestResults[row])
			if !slices.Contains(r.AssertionDigests, digest) {
				continue
			}
			span := r.methodRange(digest, report.ExecutedCommands[j].InvocationID)
			if span.LineStart <= 0 || span.LineEnd < span.LineStart {
				continue
			}
			hint := nativeMethodHint{Ref: choice.Ref, File: r.TestPath, Lines: [2]int{span.LineStart, span.LineEnd}, InRange: []string{}}
			shown[r.TestPath] = true
			for i, a := range anchors {
				if span.contains(r.TestPath, a.loc) {
					anchors[i].contained = true
					if a.comparison {
						hint.ComparatorInRange = append(hint.ComparatorInRange, a.id)
					} else {
						hint.InRange = append(hint.InRange, a.id)
					}
				}
			}
			hints = append(hints, hint)
		}
	}
	if len(hints) > 0 {
		encoded, _ := json.Marshal(hints)
		if len(g.identitySnapshot)+len(guide)+len(encoded)+1 <= 8*1024 {
			g.identitySnapshot += guide + string(encoded) + "\n"
			g.appendUnmappedMethodHints(anchors, shown)
		}
	}
}

// Never infer a negative from a hidden method or a missing file receipt.
// Only compare a coordinate to the historical ranges actually printed above.
func (g *NativeTestRegistrationAuthorization) appendUnmappedMethodHints(anchors []nativeMethodAnchor, shown map[string]bool) {
	if !slices.ContainsFunc(anchors, func(a nativeMethodAnchor) bool { return !a.contained }) {
		return
	}
	type reference struct {
		ID         string `json:"contract_ref"`
		File       string `json:"file"`
		Lines      [2]int `json:"lines"`
		Comparison bool   `json:"comparison,omitempty"`
	}
	var gaps struct {
		Outside              []reference `json:"outside_shown_methods,omitempty"`
		Unlocated            []string    `json:"unlocated,omitempty"`
		NoShownRange         []string    `json:"no_shown_range,omitempty"`
		UnlocatedComparisons []string    `json:"unlocated_comparisons,omitempty"`
		NoComparisonRange    []string    `json:"no_shown_comparison_range,omitempty"`
	}
	for _, a := range anchors {
		switch {
		case a.contained:
			continue
		case shown[a.loc.File]:
			gaps.Outside = append(gaps.Outside, reference{a.id, a.loc.File, [2]int{a.loc.LineStart, a.loc.LineEnd}, a.comparison})
		case a.loc.File == "" && a.comparison:
			gaps.UnlocatedComparisons = append(gaps.UnlocatedComparisons, a.id)
		case a.loc.File == "":
			gaps.Unlocated = append(gaps.Unlocated, a.id)
		case a.comparison:
			gaps.NoComparisonRange = append(gaps.NoComparisonRange, a.id)
		default:
			gaps.NoShownRange = append(gaps.NoShownRange, a.id)
		}
	}
	const guide = "Do not assign outside_shown_methods to these methods. Unlocated references and files without shown ranges are unknown, not mismatches. Omitted methods are not assessed.\n"
	body, _ := json.Marshal(gaps)
	if len(g.identitySnapshot)+len(guide)+len(body)+1 <= 8*1024 {
		g.identitySnapshot += guide + string(body) + "\n"
	}
}

func (g *NativeTestRegistrationAuthorization) historicalMethodReceipts(report *ChangeReport, index *NativeTestInvocationIndex) map[int]*ExistingTestExecutionReceipt {
	receipts := make(map[int]*ExistingTestExecutionReceipt)
	for i := range report.ExistingTestExecutions {
		r := &report.ExistingTestExecutions[i]
		_, duplicate := receipts[r.CommandIndex]
		receipts[r.CommandIndex] = nil
		if duplicate || len(r.AssertionSourceRanges) == 0 || r.NativeTestRegistrationDigest != "" ||
			r.SourcePlanID != g.Delivery.SourcePlanID ||
			!nativeFileInvocationMatches(g.Delivery.SourcePlanID, g.Delivery, report, *r, index) ||
			nativeRegistrationReadCandidate(report.ExecutedCommands[r.CommandIndex]) != r.TestPath {
			continue
		}
		receipts[r.CommandIndex] = r
	}
	return receipts
}
