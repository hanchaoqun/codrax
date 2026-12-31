package types

import (
	"fmt"
	"strconv"
	"strings"
)

// RenderNativeTestMethodResults projects only the selected run's native file
// receipts. A planned assertion ID, discovery row, or probe cannot describe
// the outcome of a method. This display never binds a behavior contract.
func RenderNativeTestMethodResults(plan *ChangePlan, report *ChangeReport, zh bool) string {
	d, ok := ResolveVerificationDelivery(plan)
	if !ok || !d.Valid() || report == nil || len(report.ExistingTestExecutions) == 0 ||
		len(report.ExistingTestExecutions) > MaxExistingTestExecutionReceipts {
		return ""
	}
	index := NewNativeTestInvocationIndex(report)
	owners := make(map[int]int)
	for _, r := range report.ExistingTestExecutions {
		owners[r.CommandIndex]++
	}
	const maxRows, maxBytes = 12, 4096
	var lines []string
	size, omitted := 0, 0
	for _, r := range report.ExistingTestExecutions {
		if owners[r.CommandIndex] != 1 || r.SourcePlanID != d.SourcePlanID ||
			!existingTestExecutionReceiptMatches(plan, d, report, r, index) ||
			report.ExecutedCommands[r.CommandIndex].InvocationID == "" {
			continue
		}
		// A receipt can name a subset of the report. Join the exact verdict
		// multiset within this invocation, not every result in the suite.
		left := map[string]int{}
		for _, digest := range r.AssertionDigests {
			left[digest]++
		}
		for i, row := range report.TestResults {
			if !index.Matches(r.CommandIndex, i) || row.ObservationScope != TestObservationScopeAssertion ||
				(row.Kind != "" && row.Kind != TestResultKindUnit) || !nativeTestIdentitySelectable(row) {
				continue
			}
			digest := ExistingTestAssertionDigest(row)
			if left[digest] == 0 {
				continue
			}
			left[digest]--
			prefix := r.CandidateID + "::"
			name := row.AssertionID
			if strings.HasPrefix(row.Suite, prefix) && strings.HasPrefix(name, prefix) {
				name = strings.TrimPrefix(name, prefix)
			}
			identity := strconv.Quote(row.Suite) + " / " + strconv.Quote(name)
			pass, fail := ": passed", ": failed"
			if zh {
				pass, fail = "：通过", "：未通过"
			}
			line := identity + fail
			if row.Passed {
				line = identity + pass
			}
			if len(lines) >= maxRows || size+len(line) > maxBytes {
				omitted++
				continue
			}
			size += len(line)
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	if omitted != 0 {
		lines = append(lines, fmt.Sprintf("… +%d", omitted))
	}
	return "    " + strings.Join(lines, "\n    ")
}
