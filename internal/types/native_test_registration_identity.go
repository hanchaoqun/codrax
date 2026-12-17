package types

import (
	"encoding/json"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

// InstallNativeTestRegistrationIdentity binds display-only source observations
// to the current private grant. It neither retains the old ChangeReport in the
// active verification lane nor installs declarations or execution receipts.
func (m *MutableState) InstallNativeTestRegistrationIdentity(authorizationID string, report *ChangeReport) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.nativeTestRegistrationAuthorization
	if g == nil || g.ID != authorizationID || g.contextDigest != m.nativeRegistrationContextDigestLocked() {
		return
	}
	g.identitySnapshot = ""
	g.identityChoices = nil
	view, files := nativeTestRegistrationSourceIdentities(g.Delivery.SourcePlanID, report)
	if view == nil {
		return
	}
	g.identitySnapshot, g.identityChoices = renderNativeTestIdentitySnapshotChoices(g.Delivery.SourcePlanID, view, true, g.ID)
	if len(g.identityChoices) != 0 && len(files) != 0 {
		data, _ := json.Marshal(files)
		hint := "Historical exact-file selectors only, not method mappings. Inspect relevant files with read_file: read_candidates=" + string(data) + "\n"
		if len(g.identitySnapshot)+len(hint) <= 8*1024 {
			g.identitySnapshot += hint
		}
	}
	g.appendMethodHints(report)
}

// NativeTestRegistrationSourceIdentitiesAvailable is a planning capability,
// not permission or proof. The controller must separately resolve the retained
// source and unchanged contracts before offering this read-only planning lane.
func NativeTestRegistrationSourceIdentitiesAvailable(sourcePlanID string, report *ChangeReport) bool {
	view, _ := nativeTestRegistrationSourceIdentities(sourcePlanID, report)
	return view != nil && len(view.TestResults) > 0
}

func nativeTestRegistrationSourceIdentities(sourcePlanID string, report *ChangeReport) (*ChangeReport, []string) {
	if sourcePlanID == "" || report == nil || report.PlanID != sourcePlanID || report.Channel != ChangeReportChannelPostApplyVerify {
		return nil, nil
	}
	// This registration route currently supports Python unittest only. A
	// unique producer invocation, not command prose, selects eligible rows.
	index := NewNativeTestInvocationIndex(report)
	view := ChangeReport{PlanID: report.PlanID, Channel: report.Channel, GeneratedAt: report.GeneratedAt}
	var files []string
	for i, row := range report.TestResults {
		if !nativeTestIdentitySnapshotEligible(row) || row.InvocationID == "" {
			continue
		}
		for j, command := range report.ExecutedCommands {
			if command.Runner == "python" && command.Framework == "unittest" && command.ProbeExecution == nil &&
				command.SourceCheckExecution == nil && index.Matches(j, i) {
				view.TestResults = append(view.TestResults, row)
				if len(files) < 3 && nativeTestIdentitySelectable(row) {
					if file := nativeRegistrationReadCandidate(command); file != "" && !slices.Contains(files, file) {
						files = append(files, file)
					}
				}
				break
			}
		}
	}
	return &view, files
}

// A successful invocation's exact file selector can guide a bounded reread.
// TestResult.Suite, assertion names and executable command text cannot.
func nativeRegistrationReadCandidate(command ExecutedCommand) string {
	if command.Outcome != ExecutedCommandOutcomeExecuted || command.ExitCode != 0 || path.Ext(command.Suite) != ".py" {
		return ""
	}
	file := path.Join(command.WorkingDir, command.Suite)
	if len(file) > 512 || !utf8.ValidString(file) || !nativeRegistrationPath(file) || strings.Contains(file, ":") ||
		!ExistingTestExactFileSelector(command.Runner, command.Framework, command.WorkingDir, command.Suite, file) {
		return ""
	}
	return file
}

// NativeTestIdentityChoice selects only a producer-published identity pair.
// It deliberately has no test path, contract mapping, or execution receipt.
type NativeTestIdentityChoice struct {
	Ref            string `json:"assertion_ref"`
	AssertionSuite string `json:"assertion_suite"`
	AssertionID    string `json:"assertion_id"`
}

// NativeTestRegistrationIdentityChoices shares the exact bounded rows shown
// to this live registration dispatch. JSON/history cannot restore selectors.
func (m *MutableState) NativeTestRegistrationIdentityChoices(root string) []NativeTestIdentityChoice {
	g := m.NativeTestRegistrationAuthorization()
	if g == nil || g.RepositoryRoot != root {
		return nil
	}
	return append([]NativeTestIdentityChoice(nil), g.identityChoices...)
}

// NativeTestRegistrationIdentitySnapshot is available only for the grant's
// repository and live context. Clearing/replacing/revoking that grant also
// clears this view; persisted workflows cannot resurrect it themselves.
func (m *MutableState) NativeTestRegistrationIdentitySnapshot(root string) string {
	g := m.NativeTestRegistrationAuthorization()
	if g == nil || g.RepositoryRoot != root {
		return ""
	}
	return g.identitySnapshot
}
