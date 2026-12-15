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

func (g *NativeTestRegistrationAuthorization) appendMethodHints(report *ChangeReport) {
	if len(g.identityChoices) == 0 || len(report.ExistingTestExecutions) == 0 {
		return
	}
	type anchor struct {
		id         string
		loc        AnswerSourceLocationSurface
		comparison bool
	}
	anchors := map[string][]anchor{}
	for _, c := range g.Contracts {
		if loc, ok := nativeMethodLocation(c.EvidenceRef); ok && c.CommandObservation == nil {
			anchors[loc.File] = append(anchors[loc.File], anchor{id: c.ID, loc: loc})
		}
		if loc, ok := nativeMethodComparison(c); ok {
			anchors[loc.File] = append(anchors[loc.File], anchor{id: c.ID, loc: loc, comparison: true})
		}
	}
	if len(anchors) == 0 {
		return
	}

	index := NewNativeTestInvocationIndex(report)
	receipts := g.historicalMethodReceipts(report, index)

	// No positional zip: selectors may be deduplicated, filtered or reordered.
	const guide = "Historical method lines (inclusive). in_range: behavior sources inside the method; comparator_in_range: matching comparison sources. These are contract IDs, not proof. Re-read the whole file; map only assertions checking the required inputs and result.\n"
	var hints []nativeMethodHint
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
			if r == nil || len(anchors[r.TestPath]) == 0 || !index.Matches(j, row) {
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
			for _, a := range anchors[r.TestPath] {
				if span.contains(r.TestPath, a.loc) {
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
		}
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
