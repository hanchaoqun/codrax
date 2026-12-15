package types

import (
	"reflect"
	"slices"
	"strings"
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
	receipt, _ := nativeTestRegistrationAssertionReceipt(plan, report, observation, commandIndex, resultIndex)
	return receipt != nil
}

func nativeTestRegistrationAssertionReceipt(plan *ChangePlan, report *ChangeReport, observation ProjectTestObservation, commandIndex, resultIndex int) (*ExistingTestExecutionReceipt, bool) {
	if plan == nil || report == nil || NativeTestRegistrationDigest(plan) == "" ||
		commandIndex < 0 || commandIndex >= len(report.ExecutedCommands) ||
		resultIndex < 0 || resultIndex >= len(report.TestResults) ||
		len(report.ExistingTestExecutions) > MaxExistingTestExecutionReceipts {
		return nil, false
	}
	declared := false
	for _, current := range plan.ProjectTestObservations {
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
		row.Suite != observation.AssertionSuite || row.AssertionID != observation.AssertionID ||
		(command.ExitCode == 0) != row.Passed {
		return nil, false
	}
	delivery, ok := ResolveVerificationDelivery(plan)
	if !ok {
		return nil, false
	}
	digest := NativeTestRegistrationDigest(plan)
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

// A method span describes a source location, not its semantic coverage. Use
// identical containment for historical navigation and current verification.
func (r ExistingTestExecutionReceipt) methodRange(digest string) ExistingTestAssertionSourceRange {
	var span ExistingTestAssertionSourceRange
	if len(r.AssertionSourceRanges) > r.AssertionCount {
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

// An exact equality reference can identify the test supplying the expected
// behavior even when the primary evidence points to production code. Other
// comparison relations may cite a contrast or context, not this assertion.
func nativeMethodComparison(c WriteBehaviorContract) (AnswerSourceLocationSurface, bool) {
	if c.CommandObservation != nil || c.Comparator == nil || c.Comparator.Relation != WriteBehaviorComparatorSameAs {
		return AnswerSourceLocationSurface{}, false
	}
	return ParseAnswerSourceLocationSurface(c.Comparator.EvidenceRef)
}

// NativeTestRegistrationContractRefs keeps the exact execution identity and
// contract applicability distinct. When the active contract names a line in
// a registered test file, only the same physical method range can witness it.
// Non-test evidence and ordinary plans retain their existing protocol. A
// method range is a necessary source binding, not a semantic proof by itself.
func NativeTestRegistrationContractRefs(plan *ChangePlan, report *ChangeReport, observation ProjectTestObservation, commandIndex, resultIndex int) []string {
	if plan == nil || report == nil {
		return nil
	}
	if !nativeTestRegistrationProofScope(plan, report) {
		return observation.ContractRefs
	}
	receipt, unique := nativeTestRegistrationAssertionReceipt(plan, report, observation, commandIndex, resultIndex)
	if receipt == nil {
		return nil
	}
	var span ExistingTestAssertionSourceRange
	if unique {
		span = receipt.methodRange(ExistingTestAssertionDigest(report.TestResults[resultIndex]))
	}
	var out []string
	for _, ref := range observation.ContractRefs {
		var contract WriteBehaviorContract
		count := 0
		for _, current := range plan.BehaviorContracts {
			if current.ID == ref {
				contract = current
				count++
			}
		}
		if count != 1 {
			continue
		}
		if loc, ok := ParseAnswerSourceLocationSurface(contract.EvidenceRef); ok && nativeTestRegistrationFileSHA(plan, loc.File) != "" {
			if !span.contains(receipt.TestPath, loc) {
				continue
			}
		}
		if loc, ok := nativeMethodComparison(contract); ok && nativeTestRegistrationFileSHA(plan, loc.File) != "" {
			// Never transfer a passing sibling's result to the referenced
			// method. This is necessary scope, not evidence by itself.
			if !span.contains(receipt.TestPath, loc) {
				continue
			}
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
	if !nativeTestRegistrationProofScope(plan, report) {
		return true
	}
	for commandIndex := range report.ExecutedCommands {
		for _, covered := range NativeTestRegistrationContractRefs(plan, report, observation, commandIndex, resultIndex) {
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
	if !nativeTestRegistrationProofScope(plan, report) {
		// A detached display row is not evidence if the plan and all its
		// typed receipts are gone. Other sources keep their ordinary rules.
		return slices.DeleteFunc(records, func(r VerificationConfidenceRecord) bool { return r.Source == registeredSourceConfidenceOwner })
	}
	out := make([]VerificationConfidenceRecord, 0, len(records)+2)
	for _, record := range records {
		witness, _ := VerificationConfidenceRecordWitnessKind(record)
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
	if plan == nil {
		return out
	}
	out = append(out, RegisteredSourceComparisonConfidence(plan, report)...)
	required := RequiredWriteBehaviorContractIDs(ChangePlanVerificationBehaviorContracts(plan), true)
	declared, observed := map[string]bool{}, map[string]bool{}
	for _, observation := range plan.ProjectTestObservations {
		for _, ref := range observation.ContractRefs {
			if _, ok := required[ref]; ok {
				declared[ref] = true
			}
		}
		if report != nil {
			for ri, row := range report.TestResults {
				if !row.Passed || row.Suite != observation.AssertionSuite || row.AssertionID != observation.AssertionID {
					continue
				}
				for ci := range report.ExecutedCommands {
					for _, ref := range NativeTestRegistrationContractRefs(plan, report, observation, ci, ri) {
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
			Detail: "Registered native assertion proof requires this plan's fresh file-bound invocation and any explicitly cited test lines to be in that assertion's observed method range."}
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
