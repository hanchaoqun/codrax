package types

import (
	"reflect"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/canonpath"
)

// RegisteredSourceFile identifies a successful, file-selected invocation.
// It can bind a separate literal source observation, not supply that observation.
type RegisteredSourceFile struct {
	SHA256  string
	binding string
}

const MaxRegisteredSourceComparisons = 64
const registeredSourceConfidenceOwner = "registered_test_source"

type RegisteredSourceComparison struct {
	ContractRef string `json:"contract_ref"`
	Matched     bool   `json:"matched"`
	Binding     string `json:"binding"`
}

// RegisteredSourceLiteralContract is narrower than ordinary plan-owned
// source checking: only a positive literal at one exact retained line.
func RegisteredSourceLiteralContract(c WriteBehaviorContract) bool {
	return IsHardRequiredWriteBehaviorContract(c) && c.Placement == nil && c.Transition == nil && c.Comparator == nil &&
		strings.TrimSpace(c.Expected) != "" && WriteBehaviorWitnessSatisfies(c.Kind, WriteBehaviorWitnessSourceText) &&
		(c.Operator == WriteBehaviorOpContains || c.Operator == WriteBehaviorOpEquals)
}

func (f RegisteredSourceFile) Comparison(id string, matched bool) RegisteredSourceComparison {
	binding := nativeRegistrationHash(struct {
		File, Contract string
		Matched        bool
	}{f.binding, id, matched})
	return RegisteredSourceComparison{ContractRef: id, Matched: matched, Binding: binding}
}

// SuccessfulRegisteredSourceFiles uses the same execution receipt join as
// registered project assertions. Multiple receipts for one path are
// ambiguous here; a default discovery result is not a registration.
func SuccessfulRegisteredSourceFiles(plan *ChangePlan, report *ChangeReport) map[string]RegisteredSourceFile {
	if plan == nil || report == nil || len(report.ExistingTestExecutions) == 0 ||
		len(report.ExistingTestExecutions) > MaxExistingTestExecutionReceipts || !IsPersistedNativeTestRegistrationPlan(plan) {
		return nil
	}
	delivery, ok := ResolveVerificationDelivery(plan)
	if !ok {
		return nil
	}
	invocations := NewNativeTestInvocationIndex(report)
	files := map[string]RegisteredSourceFile{}
	seen := map[string]bool{}
	for _, r := range report.ExistingTestExecutions {
		if seen[r.TestPath] {
			delete(files, r.TestPath)
			continue
		}
		seen[r.TestPath] = true
		if r.FailedAssertionCount != 0 || !existingTestExecutionReceiptMatches(plan, delivery, report, r, invocations) {
			continue
		}
		complete := true
		for i, row := range report.TestResults {
			if invocations.Matches(r.CommandIndex, i) && (row.ObservationScope != TestObservationScopeAssertion || !row.Passed || row.Kind == TestResultKindBuildError) {
				complete = false
				break
			}
		}
		if !complete {
			continue
		}
		files[r.TestPath] = RegisteredSourceFile{SHA256: r.TestFileSHA256, binding: nativeRegistrationHash([3]string{
			r.NativeTestRegistrationDigest, r.TestPath, report.ExecutedCommands[r.CommandIndex].InvocationID,
		})}
	}
	return files
}

// NativeTestRegistrationAssertionMatches is the shared success/failure join
// for read-only native registrations. The caller's ordinary runner/path join
// remains necessary. No persisted confidence label, legacy blank invocation,
// or declaration alone can authorize a newly registered assertion.
func NativeTestRegistrationAssertionMatches(plan *ChangePlan, report *ChangeReport, observation ProjectTestObservation, commandIndex, resultIndex int) bool {
	if plan == nil || report == nil {
		return false
	}
	if !nativeTestRegistrationProofScope(plan, report) {
		return true // Preserve the existing ordinary source/test-plan protocol.
	}
	receipt, _ := nativeMethodAssertionReceipt(plan, report, observation, commandIndex, resultIndex)
	return receipt != nil
}

func nativeMethodAssertionReceipt(plan *ChangePlan, report *ChangeReport, observation ProjectTestObservation, commandIndex, resultIndex int) (*ExistingTestExecutionReceipt, bool) {
	if plan == nil || report == nil ||
		commandIndex < 0 || commandIndex >= len(report.ExecutedCommands) ||
		resultIndex < 0 || resultIndex >= len(report.TestResults) ||
		len(report.ExistingTestExecutions) > MaxExistingTestExecutionReceipts {
		return nil, false
	}
	digest := NativeTestRegistrationDigest(plan)
	if nativeTestRegistrationProofScope(plan, report) && digest == "" {
		return nil, false // A broken registration must never become an ordinary plan.
	}
	declared := false
	for _, current := range ChangePlanVerificationProjectTestObservations(plan) {
		if reflect.DeepEqual(current, observation) {
			declared = true
			break
		}
	}
	if !declared {
		return nil, false
	}
	command, row := report.ExecutedCommands[commandIndex], report.TestResults[resultIndex]
	invocations := NewNativeTestInvocationIndex(report)
	if command.InvocationID == "" || !invocations.Matches(commandIndex, resultIndex) ||
		row.ObservationScope != TestObservationScopeAssertion || row.Kind == TestResultKindBuildError ||
		!nativeMethodSuiteMatches(plan, row.Suite, observation.AssertionSuite) || row.AssertionID != observation.AssertionID ||
		(command.ExitCode == 0) != row.Passed {
		return nil, false
	}
	delivery, ok := ResolveVerificationDelivery(plan)
	if !ok {
		return nil, false
	}
	assertionDigest := ExistingTestAssertionDigest(row)
	var found *ExistingTestExecutionReceipt
	for i := range report.ExistingTestExecutions {
		receipt := &report.ExistingTestExecutions[i]
		if receipt.NativeTestRegistrationDigest != digest || receipt.TestPath != observation.TestPath ||
			receipt.CommandIndex != commandIndex ||
			!existingTestExecutionReceiptMatches(plan, delivery, report, *receipt, invocations) {
			continue
		}
		for _, assertion := range receipt.AssertionDigests {
			if assertion == assertionDigest {
				if found != nil {
					return found, false // Execution is real, source binding is ambiguous.
				}
				found = receipt
			}
		}
	}
	return found, found != nil
}

// Registration selects the complete observed identity. Ordinary plans may
// declare the class without the module; the exact file receipt still binds it.
func nativeMethodSuiteMatches(plan *ChangePlan, observed, declared string) bool {
	if plan.NativeTestRegistration != nil || plan.PersistenceKind == PlanPersistenceNativeTestRegistration {
		return observed == declared
	}
	return ProjectTestAssertionSuiteMatches(observed, declared)
}

// A method span describes a source location, not its semantic coverage. Use
// identical containment for historical navigation and current verification.
func (r ExistingTestExecutionReceipt) methodRange(digest, invocationID string) ExistingTestAssertionSourceRange {
	var span ExistingTestAssertionSourceRange
	if len(r.AssertionSourceRanges) > r.AssertionCount || r.AssertionSourceSHA256 == "" || r.AssertionSourceSHA256 != r.MethodSourceDigest(invocationID) {
		return span
	}
	for _, current := range r.AssertionSourceRanges {
		if current.AssertionDigest == digest {
			if span.AssertionDigest != "" {
				return ExistingTestAssertionSourceRange{}
			}
			span = current
		}
	}
	return span
}

func (span ExistingTestAssertionSourceRange) contains(file string, loc AnswerSourceLocationSurface) bool {
	return loc.File == file && span.LineStart > 0 && span.LineEnd >= span.LineStart &&
		loc.LineStart >= span.LineStart && loc.LineEnd <= span.LineEnd
}

// Match repository-relative source aliases equally during navigation and
// proof. Never infer a test from a basename or resolve a parent traversal.
func nativeMethodLocation(raw string) (AnswerSourceLocationSurface, bool) {
	loc, ok := parseRawSourceLocationSurface(raw)
	if !ok {
		return loc, false
	}
	loc.File, ok = canonpath.CanonicalRepoRelativeIdentity(loc.File)
	return loc, ok
}

// An exact equality reference can identify the test supplying the expected
// behavior even when the primary evidence points to production code. Other
// comparison relations may cite a contrast or context, not this assertion.
func nativeMethodComparison(c WriteBehaviorContract) (AnswerSourceLocationSurface, bool) {
	if c.CommandObservation != nil || c.Comparator == nil || c.Comparator.Relation != WriteBehaviorComparatorSameAs {
		return AnswerSourceLocationSurface{}, false
	}
	return nativeMethodLocation(c.Comparator.EvidenceRef)
}

// Only file-selected unittest has a physical assertion-range protocol. Use
// the requested/selected scope, not merely the receipts left in a report:
// losing a receipt must not upgrade a method citation to a file-level pass.
// Legacy suites without a delivery and other runner protocols are unchanged.
func nativeMethodAnchors(plan *ChangePlan, report *ChangeReport) map[string][]AnswerSourceLocationSurface {
	if plan == nil || report == nil {
		return nil
	}
	files := map[string]bool{}
	for _, path := range RegisteredNativeTestPaths(plan) {
		files[path] = true
	}
	for _, path := range RequiredExistingTestPaths(plan) {
		if strings.HasSuffix(path, ".py") {
			files[path] = true
		}
	}
	for _, r := range report.ExistingTestExecutions {
		files[r.TestPath] = true
	}
	if plan.AppliedCommitSHA != "" || plan.PatchEffect != nil || plan.CumulativeVerificationScope != nil {
		for _, obs := range ChangePlanVerificationProjectTestObservations(plan) {
			for _, cmd := range report.ExecutedCommands {
				if ExistingTestExactFileSelector(cmd.Runner, cmd.Framework, cmd.WorkingDir, cmd.Suite, obs.TestPath) {
					files[obs.TestPath] = true
					break
				}
			}
		}
	}
	if len(files) == 0 {
		return nil
	}
	anchors := map[string][]AnswerSourceLocationSurface{}
	for _, c := range ChangePlanVerificationBehaviorContracts(plan) {
		id := strings.TrimSpace(c.ID)
		if loc, ok := nativeMethodLocation(c.EvidenceRef); ok && files[loc.File] {
			anchors[id] = append(anchors[id], loc)
		}
		if loc, ok := nativeMethodComparison(c); ok && files[loc.File] {
			anchors[id] = append(anchors[id], loc)
		}
	}
	return anchors
}

// NativeTestRegistrationContractRefs keeps the exact execution identity and
// contract applicability distinct. A method range is a necessary source
// binding, never an assertion by itself. An ordinary declaration without a
// test citation keeps its original runner join, even in a mixed observation.
func NativeTestRegistrationContractRefs(plan *ChangePlan, report *ChangeReport, observation ProjectTestObservation, commandIndex, resultIndex int) []string {
	if plan == nil || report == nil {
		return nil
	}
	return nativeMethodContractRefs(plan, report, observation, commandIndex, resultIndex, nativeMethodAnchors(plan, report))
}

// NativeAssertionReviewRefs is a subset of current project-test proof.
// A cumulative diff cannot own executions. To omit redundant review work
// require both a contract witness and a unique physical assertion receipt,
// including for contracts without a test-line citation.
func NativeAssertionReviewRefs(plan *ChangePlan, report *ChangeReport) map[string]bool {
	rows := nativeAssertionReviewCoverage(plan, report)
	if rows == nil {
		return nil
	}
	out := make(map[string]bool)
	for _, row := range rows {
		out[row.ref] = true
	}
	return out
}

// Project the same review join at two granularities. A contract may be
// removed from the work queue without exhausting every method in its file.
type nativeAssertionCoverage struct{ path, sha, suite, method, ref string }

func nativeAssertionReviewCoverage(plan *ChangePlan, report *ChangeReport) []nativeAssertionCoverage {
	if plan == nil || report == nil || plan.ID == "" || report.PlanID != plan.ID ||
		!report.Passed || BehaviorContractVerificationStateConflict(plan, report) {
		return nil
	}
	anchors := nativeMethodAnchors(plan, report)
	var bound []nativeAssertionCoverage
	for _, obs := range ChangePlanVerificationProjectTestObservations(plan) {
		for ri, row := range report.TestResults {
			if !row.Passed || row.AssertionID != obs.AssertionID || !nativeMethodSuiteMatches(plan, row.Suite, obs.AssertionSuite) {
				continue
			}
			for ci, cmd := range report.ExecutedCommands {
				if row.InvocationID == "" || cmd.InvocationID != row.InvocationID {
					continue
				}
				receipt, unique := nativeMethodAssertionReceipt(plan, report, obs, ci, ri)
				if unique {
					for _, ref := range methodBoundRefs(obs, anchors, receipt, row, cmd.InvocationID) {
						bound = append(bound, nativeAssertionCoverage{receipt.TestPath, receipt.TestFileSHA256, row.Suite, row.AssertionID, ref})
					}
				}
			}
		}
	}
	if len(bound) == 0 {
		return nil
	}
	covered := map[string]bool{}
	contracts := ChangePlanVerificationBehaviorContracts(plan)
	for _, r := range EffectiveVerificationConfidence(plan, report) {
		if r.Source != "project_test_observation" || r.Category != "project_test_contract_refs" ||
			r.Status != "satisfied" || r.ReasonCode != "project_test_contract_ref_observed" {
			continue
		}
		for _, c := range contracts {
			if c.CommandObservation == nil && !IsPlanningOnlyWriteBehaviorContract(c) &&
				VerificationConfidenceRecordCoversContract(r, c) {
				covered[c.ID] = true
			}
		}
	}
	return slices.DeleteFunc(bound, func(r nativeAssertionCoverage) bool { return !covered[r.ref] })
}

func nativeMethodContractRefs(plan *ChangePlan, report *ChangeReport, observation ProjectTestObservation, commandIndex, resultIndex int, anchors map[string][]AnswerSourceLocationSurface) []string {
	registered := nativeTestRegistrationProofScope(plan, report)
	if !registered && len(anchors) == 0 {
		return observation.ContractRefs
	}
	receipt, unique := nativeMethodAssertionReceipt(plan, report, observation, commandIndex, resultIndex)
	if registered && receipt == nil {
		return nil
	}
	if !unique {
		return methodBoundRefs(observation, anchors, nil, TestResult{}, "")
	}
	return methodBoundRefs(observation, anchors, receipt, report.TestResults[resultIndex], report.ExecutedCommands[commandIndex].InvocationID)
}

func methodBoundRefs(observation ProjectTestObservation, anchors map[string][]AnswerSourceLocationSurface, receipt *ExistingTestExecutionReceipt, row TestResult, invocation string) []string {
	var span ExistingTestAssertionSourceRange
	if receipt != nil {
		span = receipt.methodRange(ExistingTestAssertionDigest(row), invocation)
	}
	var out []string
	for _, ref := range observation.ContractRefs {
		if slices.ContainsFunc(anchors[strings.TrimSpace(ref)], func(loc AnswerSourceLocationSurface) bool {
			return receipt == nil || !span.contains(receipt.TestPath, loc)
		}) {
			continue
		}
		out = append(out, ref)
	}
	return out
}

func nativeTestRegistrationProofScope(plan *ChangePlan, report *ChangeReport) bool {
	if plan != nil && (plan.NativeTestRegistration != nil || plan.PersistenceKind == PlanPersistenceNativeTestRegistration) {
		return true
	}
	if report != nil {
		if len(report.RegisteredSourceComparisons) != 0 {
			return true
		}
		for _, receipt := range report.ExistingTestExecutions {
			if receipt.NativeTestRegistrationDigest != "" {
				return true
			}
		}
	}
	return false
}

func nativeTestRegistrationFileSHA(plan *ChangePlan, path string) string {
	if plan == nil || plan.NativeTestRegistration == nil {
		return ""
	}
	for _, file := range plan.NativeTestRegistration.Tests {
		if file.Path == path {
			return file.SHA256
		}
	}
	return ""
}

func nativeTestRegistrationFailureRefMatches(plan *ChangePlan, report *ChangeReport, observation ProjectTestObservation, resultIndex int, ref string) bool {
	anchors := nativeMethodAnchors(plan, report)
	if !nativeTestRegistrationProofScope(plan, report) && len(anchors[strings.TrimSpace(ref)]) == 0 {
		return true
	}
	for commandIndex := range report.ExecutedCommands {
		for _, covered := range nativeMethodContractRefs(plan, report, observation, commandIndex, resultIndex, anchors) {
			if ref == covered {
				return true
			}
		}
	}
	return false
}

func nativeTestRegistrationCommandProofMatches(plan *ChangePlan, report *ChangeReport, commandIndex int) bool {
	if !nativeTestRegistrationProofScope(plan, report) {
		return true
	}
	if plan == nil || report == nil {
		return false
	}
	for _, observation := range plan.ProjectTestObservations {
		for resultIndex := range report.TestResults {
			if NativeTestRegistrationAssertionMatches(plan, report, observation, commandIndex, resultIndex) {
				return true
			}
		}
	}
	return false
}

// Rebuild this lane's contract records from current receipts on every read,
// including JSON recovery. Raw success/failure labels remain in the stored
// report, but cannot rebind themselves after a registration or contract change.
func effectiveNativeTestRegistrationConfidence(plan *ChangePlan, report *ChangeReport, records []VerificationConfidenceRecord) []VerificationConfidenceRecord {
	registered := nativeTestRegistrationProofScope(plan, report)
	anchors := nativeMethodAnchors(plan, report)
	if !registered {
		// A detached display row is not evidence if the plan and all its
		// typed receipts are gone. Other sources keep their ordinary rules.
		records = slices.DeleteFunc(records, func(r VerificationConfidenceRecord) bool { return r.Source == registeredSourceConfidenceOwner })
		if len(anchors) == 0 {
			return records
		}
	}
	out := make([]VerificationConfidenceRecord, 0, len(records)+2)
	declared, observed := map[string]bool{}, map[string]bool{}
	for _, record := range records {
		witness, _ := VerificationConfidenceRecordWitnessKind(record)
		if !registered {
			// An ordinary plan still needs the runner's own successful join.
			// Recheck only its cited positives, never synthesize a new pass.
			if strings.TrimSpace(record.Status) == "satisfied" && witness == WriteBehaviorWitnessProjectTest &&
				VerificationConfidenceRecordIsContractWitness(record) && len(record.ContractRefs) > 0 {
				record.ContractRefs = slices.DeleteFunc(slices.Clone(record.ContractRefs), func(ref string) bool {
					ref = strings.TrimSpace(ref)
					if len(anchors[ref]) == 0 {
						return false
					}
					declared[ref] = true
					return true
				})
				if len(record.ContractRefs) == 0 {
					continue
				}
			}
			out = append(out, record)
			continue
		}
		if record.Category == "source_contract_refs" || witness == WriteBehaviorWitnessSourceText && record.Status == "satisfied" {
			// Only the existing plan-owned lane may keep its ordinary
			// confidence row. All other static authority must be rebuilt.
			if !nativeRegistrationPlanOwnedSourceConfidence(plan, record) {
				continue
			}
		}
		if record.Category != "project_test_contract_refs" && witness != WriteBehaviorWitnessProjectTest {
			out = append(out, record)
		}
	}
	if plan == nil || !registered && len(declared) == 0 {
		return out
	}
	out = append(out, RegisteredSourceComparisonConfidence(plan, report)...)
	required := RequiredWriteBehaviorContractIDs(ChangePlanVerificationBehaviorContracts(plan), true)
	for _, observation := range ChangePlanVerificationProjectTestObservations(plan) {
		if registered {
			for _, ref := range observation.ContractRefs {
				if _, ok := required[ref]; ok {
					declared[ref] = true
				}
			}
		}
		if report != nil {
			for ri, row := range report.TestResults {
				if !row.Passed || !nativeMethodSuiteMatches(plan, row.Suite, observation.AssertionSuite) || row.AssertionID != observation.AssertionID {
					continue
				}
				for ci := range report.ExecutedCommands {
					for _, ref := range nativeMethodContractRefs(plan, report, observation, ci, ri, anchors) {
						if _, ok := required[ref]; ok {
							observed[ref] = true
						}
					}
				}
			}
		}
	}
	for _, status := range []string{"satisfied", "missing"} {
		var refs []string
		for ref := range declared {
			if observed[ref] == (status == "satisfied") {
				refs = append(refs, ref)
			}
		}
		if len(refs) == 0 {
			continue
		}
		record := VerificationConfidenceRecord{Source: "project_test_observation", Category: "project_test_contract_refs", Status: status, Severity: "warning",
			ReasonCode: VerificationProjectTestAssertionNotObservedReasonCode, ContractRefs: dedupVerificationScopeStrings(refs),
			Detail: "Native assertion proof requires this plan's fresh file-bound invocation and any explicitly cited test lines to be in that assertion's observed method range."}
		if status == "satisfied" {
			record.Severity, record.ReasonCode, record.WitnessKind = "info", "project_test_contract_ref_observed", WriteBehaviorWitnessProjectTest
		}
		out = append(out, record)
	}
	return out
}

func nativeRegistrationPlanOwnedSourceConfidence(plan *ChangePlan, record VerificationConfidenceRecord) bool {
	if !IsPersistedNativeTestRegistrationPlan(plan) || len(record.ContractRefs) != 1 {
		return false
	}
	for _, c := range plan.BehaviorContracts {
		if c.ID == record.ContractRefs[0] {
			loc, ok := ParseWriteSourceComparisonLine(c.EvidenceRef)
			return ok && slices.Contains(ChangePlanVerificationTargetPaths(plan, nil), loc.File)
		}
	}
	return false
}

// RegisteredSourceComparisonConfidence never reads stored confidence labels.
// The registration digest binds the whole contract; the file binding includes
// this execution and the comparison result. A missing or repeated receipt
// cannot supply a positive (or a false "compared and missing") observation.
func RegisteredSourceComparisonConfidence(plan *ChangePlan, report *ChangeReport) []VerificationConfidenceRecord {
	if report == nil || len(report.RegisteredSourceComparisons) == 0 || len(report.RegisteredSourceComparisons) > MaxRegisteredSourceComparisons {
		return nil
	}
	files := SuccessfulRegisteredSourceFiles(plan, report)
	if len(files) == 0 {
		return nil
	}
	counts := map[string]int{}
	for _, r := range report.RegisteredSourceComparisons {
		counts[r.ContractRef]++
	}
	var out []VerificationConfidenceRecord
	for _, c := range plan.BehaviorContracts {
		loc, ok := ParseWriteSourceComparisonLine(c.EvidenceRef)
		f, found := files[loc.File]
		if counts[c.ID] != 1 || !ok || !found || !RegisteredSourceLiteralContract(c) {
			continue
		}
		for _, r := range report.RegisteredSourceComparisons {
			if r.ContractRef != c.ID || f.Comparison(c.ID, r.Matched) != r {
				continue
			}
			rec := VerificationConfidenceRecord{Source: registeredSourceConfidenceOwner, Category: "source_contract_refs", ContractRefs: []string{c.ID},
				WitnessKind: WriteBehaviorWitnessSourceText, Status: "missing", Severity: "warning", ReasonCode: "post_apply_source_contract_value_mismatch",
				Detail: "The registered test file's preserved source line did not match the stated literal."}
			if r.Matched {
				rec.Status, rec.Severity, rec.ReasonCode = "satisfied", "info", "post_apply_source_contract_observed"
				rec.Detail = "The registered test file's preserved source line matched the stated literal; the native assertion result is separate."
			}
			out = append(out, rec)
		}
	}
	return out
}
