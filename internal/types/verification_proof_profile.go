package types

import (
	"sort"
	"strings"
)

const verificationProofMaxReasonCodes = 32
const verificationProofLedgerMaxItems = 64
const verificationProofLedgerMaxDisclosures = 256

// VerificationProjectTestAssertionNotObservedReasonCode is shared by the
// project-test receipt producer and the exact-ref proof-debt resolver. Keep
// the wire spelling stable; the older observation-level spelling is accepted
// below only for reports persisted before assertion-scoped receipts existed.
const VerificationProjectTestAssertionNotObservedReasonCode = "project_test_assertion_not_observed"

const VerificationProbeMissingRequiredContractReasonCode = "verification_probe_missing_required_contract_ref"

type VerificationProofStatus string

const (
	VerificationProofUnknown     VerificationProofStatus = "unknown"
	VerificationProofUnavailable VerificationProofStatus = "unavailable"
	VerificationProofFailed      VerificationProofStatus = "failed"
	VerificationProofWeak        VerificationProofStatus = "weak"
	VerificationProofAdequate    VerificationProofStatus = "adequate"
	VerificationProofStrong      VerificationProofStatus = "strong"
)

type VerificationProofRunnerEvidence string

const (
	VerificationProofRunnerNone              VerificationProofRunnerEvidence = "none"
	VerificationProofRunnerUnavailable       VerificationProofRunnerEvidence = "unavailable"
	VerificationProofRunnerProject           VerificationProofRunnerEvidence = "project_runner"
	VerificationProofRunnerVerificationProbe VerificationProofRunnerEvidence = "verification_probe"
	VerificationProofRunnerSyntaxFallback    VerificationProofRunnerEvidence = "syntax_fallback"
	VerificationProofRunnerMixed             VerificationProofRunnerEvidence = "mixed"
)

// VerificationProofProfile is the compact typed answer to "how strong was the
// local proof?". It is a projection from existing typed artifacts; it never
// reads terminal logs, model prose, issue text, or prompt content.
type VerificationProofProfile struct {
	Status                 VerificationProofStatus         `json:"status,omitempty"`
	VerificationStatus     VerificationStatus              `json:"verification_status,omitempty"`
	RunnerEvidence         VerificationProofRunnerEvidence `json:"runner_evidence,omitempty"`
	Cumulative             bool                            `json:"cumulative,omitempty"`
	ContributingReports    int                             `json:"contributing_reports,omitempty"`
	ReasonCodes            []string                        `json:"reason_codes,omitempty"`
	ConfidenceReasonCodes  []string                        `json:"confidence_reason_codes,omitempty"`
	TestCount              int                             `json:"test_count,omitempty"`
	CommandCount           int                             `json:"command_count,omitempty"`
	ProbeCount             int                             `json:"probe_count,omitempty"`
	ProjectRunnerCommands  int                             `json:"project_runner_commands,omitempty"`
	ProbeCommands          int                             `json:"probe_commands,omitempty"`
	SyntaxFallbackCommands int                             `json:"syntax_fallback_commands,omitempty"`
	TargetBehaviorPaths    int                             `json:"target_behavior_paths,omitempty"`
	TargetExecutionPaths   int                             `json:"target_execution_paths,omitempty"`
	SourceStaticPaths      int                             `json:"source_static_paths,omitempty"`
	SyntaxOnlyPaths        int                             `json:"syntax_only_paths,omitempty"`
	ImpactTargetCount      int                             `json:"impact_target_count,omitempty"`
	ImpactVerifiedCount    int                             `json:"impact_verified_count,omitempty"`
	ImpactUnverifiedCount  int                             `json:"impact_unverified_count,omitempty"`
	PatchReviewVerdict     PatchReviewCoverageVerdict      `json:"patch_review_verdict,omitempty"`
	LocalizationStatus     SourceLocalizationStatus        `json:"localization_status,omitempty"`
}

type VerificationProofLedgerState string

const (
	VerificationProofLedgerUnknown       VerificationProofLedgerState = "unknown"
	VerificationProofLedgerVerified      VerificationProofLedgerState = "verified"
	VerificationProofLedgerLowConfidence VerificationProofLedgerState = "low_confidence"
	VerificationProofLedgerUnavailable   VerificationProofLedgerState = "unavailable"
	VerificationProofLedgerFailed        VerificationProofLedgerState = "failed"
)

type VerificationProofLedgerItemStatus string

const (
	VerificationProofLedgerItemUnknown     VerificationProofLedgerItemStatus = "unknown"
	VerificationProofLedgerItemCovered     VerificationProofLedgerItemStatus = "covered"
	VerificationProofLedgerItemMissing     VerificationProofLedgerItemStatus = "missing"
	VerificationProofLedgerItemUnverified  VerificationProofLedgerItemStatus = "unverified"
	VerificationProofLedgerItemUnavailable VerificationProofLedgerItemStatus = "unavailable"
	VerificationProofLedgerItemFailed      VerificationProofLedgerItemStatus = "failed"
	VerificationProofLedgerItemAdvisory    VerificationProofLedgerItemStatus = "advisory"
)

// VerificationProofLedger is the auditable typed proof ledger behind a final
// local-verification confidence verdict. It is a projection from existing
// structured artifacts and never consumes user prose, model rationale, terminal
// narrative, or prompt text.
type VerificationProofLedger struct {
	State                      VerificationProofLedgerState    `json:"state,omitempty"`
	ProfileStatus              VerificationProofStatus         `json:"profile_status,omitempty"`
	VerificationStatus         VerificationStatus              `json:"verification_status,omitempty"`
	RunnerEvidence             VerificationProofRunnerEvidence `json:"runner_evidence,omitempty"`
	Cumulative                 bool                            `json:"cumulative,omitempty"`
	ReasonCodes                []string                        `json:"reason_codes,omitempty"`
	CoverageCounts             map[string]int                  `json:"coverage_counts,omitempty"`
	ObligationCount            int                             `json:"obligation_count,omitempty"`
	CoveredCount               int                             `json:"covered_count,omitempty"`
	UncoveredCount             int                             `json:"uncovered_count,omitempty"`
	UnavailableCount           int                             `json:"unavailable_count,omitempty"`
	FailedCount                int                             `json:"failed_count,omitempty"`
	CapabilityCount            int                             `json:"capability_count,omitempty"`
	CapabilityUnavailableCount int                             `json:"capability_unavailable_count,omitempty"`
	CapabilityFailedCount      int                             `json:"capability_failed_count,omitempty"`
	Obligations                []VerificationProofLedgerItem   `json:"obligations,omitempty"`
	Capabilities               []VerificationProofLedgerItem   `json:"capabilities,omitempty"`
	// Disclosures (V5-1) are typed advisory facts that neither resolve nor
	// count as obligations or capabilities: source-text presence for
	// runtime-kind contracts, matrix-rejected witnesses. Kept per
	// contract_ref under their own bound so they are never squeezed out
	// by executed-command capability rows.
	Disclosures     []VerificationProofLedgerItem `json:"disclosures,omitempty"`
	DisclosureCount int                           `json:"disclosure_count,omitempty"`
}

type VerificationProofLedgerItem struct {
	RepeatedDirectReturn    *int64                            `json:"repeated_direct_return,omitempty"` // Disclosure only, never a successful single-call witness.
	ObservedCallsLowerBound int                               `json:"observed_calls_lower_bound,omitempty"`
	ObservedCalls           int                               `json:"observed_calls,omitempty"`
	ID                      string                            `json:"id,omitempty"`
	Kind                    string                            `json:"kind,omitempty"`
	Status                  VerificationProofLedgerItemStatus `json:"status,omitempty"`
	Source                  string                            `json:"source,omitempty"`
	PlanID                  string                            `json:"plan_id,omitempty"`
	ReportPlanID            string                            `json:"report_plan_id,omitempty"`
	Category                string                            `json:"category,omitempty"`
	Severity                string                            `json:"severity,omitempty"`
	ReasonCode              string                            `json:"reason_code,omitempty"`
	Path                    string                            `json:"path,omitempty"`
	RelatedPath             string                            `json:"related_path,omitempty"`
	Symbol                  string                            `json:"symbol,omitempty"`
	ContractRef             string                            `json:"contract_ref,omitempty"`
	EvidenceRef             string                            `json:"evidence_ref,omitempty"`
	Capability              VerificationCapability            `json:"capability,omitempty"`
	Detail                  string                            `json:"detail,omitempty"`
}

// VerificationProofArtifact is one typed plan/report pair that may contribute
// to a workflow-level proof profile. Plan is optional because probe-only proof
// plans can have changes: [] and may not pass the stricter persisted-plan load
// path, while their ChangeReport confidence records remain authoritative.
type VerificationProofArtifact struct {
	Plan   *ChangePlan
	Report *ChangeReport
	// ExecutedAliases is a transient, workflow-checked symbol → path
	// projection. Never rewrite the selected report before verifying its ID.
	ExecutedAliases map[string]string `json:"-"`
	joined          *joinedProbeExecution
}

func BuildVerificationProofProfile(plan *ChangePlan, report *ChangeReport) VerificationProofProfile {
	report = EffectiveVerificationProbeReport(plan, report)
	plan = EffectiveBehaviorContractVerificationPlan(plan, report)
	out := VerificationProofProfile{RunnerEvidence: VerificationProofRunnerNone}
	addReason := func(code string) {
		code = strings.TrimSpace(code)
		if code != "" {
			out.ReasonCodes = append(out.ReasonCodes, code)
		}
	}
	if report == nil {
		out.Status = VerificationProofUnknown
		addReason("change_report_missing")
		return NormalizeVerificationProofProfile(out)
	}
	if BehaviorContractVerificationStateConflict(plan, report) {
		addReason("verification_plan_report_state_conflict")
	}
	status := report.NormalizeVerificationStatus()
	out.VerificationStatus = status
	out.TestCount = verificationProofUnitTestCount(report)
	out.CommandCount = len(report.ExecutedCommands)
	out.ProbeCount = len(report.VerificationConfidence)
	out.RunnerEvidence = verificationProofRunnerEvidence(report)
	verificationProofAddCapabilityCounts(&out, report)
	// Completion authority and proof-profile authority must describe the same
	// typed verification boundary. A passing source-shape check is useful, but
	// it cannot be published as strong local proof for changed production
	// behavior when no target execution/behavior receipt exists for that path.
	if report.HasProductionPathWithoutTargetExecutionCoverage() {
		addReason("production_verification_source_static_only")
	}
	confidence := verificationConfidenceRecordsForPlanRequiredDomain(plan, report.VerificationConfidence)
	for _, rec := range confidence {
		if code := strings.TrimSpace(rec.ReasonCode); code != "" {
			out.ConfidenceReasonCodes = append(out.ConfidenceReasonCodes, code)
			if verificationConfidenceRecordWeakensProof(rec) {
				addReason(code)
			}
		}
	}
	for _, cmd := range report.ExecutedCommands {
		switch verificationProofCommandClass(cmd) {
		case VerificationProofRunnerProject:
			out.ProjectRunnerCommands++
		case VerificationProofRunnerVerificationProbe:
			out.ProbeCommands++
		case VerificationProofRunnerSyntaxFallback:
			out.SyntaxFallbackCommands++
		}
	}
	if plan != nil {
		missingBehaviorContracts := missingRequiredWriteBehaviorContractObservationIDs(plan, report)
		if len(HardRequiredWriteBehaviorContractIDs(ChangePlanVerificationBehaviorContracts(plan))) > 0 &&
			out.TargetBehaviorPaths == 0 && len(missingBehaviorContracts) > 0 {
			addReason("target_behavior_verification_missing")
		}
		if len(missingBehaviorContracts) > 0 {
			addReason("behavior_contract_observation_missing")
		}
		if plan.PatchReview != nil {
			coverage := SummarizePatchReviewCoverage(*plan.PatchReview)
			out.PatchReviewVerdict = coverage.Verdict
			switch coverage.Verdict {
			case PatchReviewCoverageVerdictFailed:
				addReason("patch_review_failed")
			case PatchReviewCoverageVerdictUnverified:
				addReason("patch_review_semantic_unverified")
			}
			if coverage.HardBlock {
				addReason("patch_review_hard_block")
			}
		}
		if plan.ImpactAnalysis != nil {
			analysis := NormalizeImpactAnalysisResult(*plan.ImpactAnalysis)
			out.ImpactTargetCount = len(analysis.VerificationTargets)
			for _, target := range analysis.VerificationTargets {
				switch strings.TrimSpace(target.CoverageStatus) {
				case "verified":
					out.ImpactVerifiedCount++
				case "advisory":
					// Planning support is neither measured coverage nor a debt.
				case "", "unknown", "unverified", "unavailable":
					out.ImpactUnverifiedCount++
				default:
					out.ImpactUnverifiedCount++
				}
			}
			if out.ImpactUnverifiedCount > 0 {
				addReason("impact_targets_unverified")
			}
		}
		if plan.LocalizationReview != nil {
			localization := NormalizeSourceLocalizationReview(*plan.LocalizationReview)
			out.LocalizationStatus = localization.Status
			switch localization.Status {
			case SourceLocalizationMissing:
				addReason("source_localization_missing")
			case SourceLocalizationWeak:
				addReason("source_localization_weak")
			}
		}
	}
	// One verifier generation may legitimately split exact proof across
	// independent typed carriers: for example a bounded probe observes one
	// fallback-only outcome while exact project-test receipts observe the
	// remaining contracts. Resolve confidence warnings against the complete
	// report-local typed receipt set before assigning proof strength, just as
	// the cumulative multi-report path does later. This never promotes an
	// aggregate green suite: every missing ref must be closed by the same exact
	// contract/symbol ref in a satisfied confidence record.
	out.ReasonCodes = cumulativeVerificationProofReasonCodes(out.ReasonCodes, confidence)
	switch status {
	case VerificationStatusFailed:
		out.Status = VerificationProofFailed
		addReason(firstNonEmptyVerificationProof(string(report.FailureKind), "local_verification_failed"))
	case VerificationStatusUnavailable:
		out.Status = VerificationProofUnavailable
		addReason(firstNonEmptyVerificationProof(report.FailureReasonCode, string(report.FailureKind), "local_verification_unavailable"))
	case VerificationStatusPassed:
		if verificationProofHasHardFailure(out) {
			out.Status = VerificationProofFailed
		} else if len(out.ReasonCodes) > 0 {
			out.Status = VerificationProofWeak
		} else if out.RunnerEvidence == VerificationProofRunnerVerificationProbe ||
			out.RunnerEvidence == VerificationProofRunnerSyntaxFallback {
			out.Status = VerificationProofAdequate
		} else {
			out.Status = VerificationProofStrong
		}
	default:
		out.Status = VerificationProofUnknown
		addReason("verification_status_unknown")
	}
	return NormalizeVerificationProofProfile(out)
}

func verificationProofAddCapabilityCounts(profile *VerificationProofProfile, report *ChangeReport) {
	if profile == nil || report == nil {
		return
	}
	for _, row := range report.ChangedPathCoverage {
		if row.Status != ChangedPathVerificationCovered {
			continue
		}
		switch row.Capability {
		case VerificationCapabilityTargetBehavior:
			profile.TargetBehaviorPaths++
		case VerificationCapabilityTargetExecution:
			profile.TargetExecutionPaths++
		case VerificationCapabilitySourceStatic:
			profile.SourceStaticPaths++
		case VerificationCapabilitySyntaxOnly:
			profile.SyntaxOnlyPaths++
		}
	}
}

func verificationProofArtifactsHaveHardBehaviorContracts(artifacts []VerificationProofArtifact) bool {
	for _, artifact := range artifacts {
		if artifact.Plan != nil && len(HardRequiredWriteBehaviorContractIDs(ChangePlanVerificationBehaviorContracts(artifact.Plan))) > 0 {
			return true
		}
	}
	return false
}

func removeVerificationProofReason(reasons []string, remove string) []string {
	remove = strings.TrimSpace(remove)
	out := reasons[:0]
	for _, reason := range reasons {
		if strings.TrimSpace(reason) != remove {
			out = append(out, reason)
		}
	}
	return out
}

// BuildCumulativeVerificationProofProfile projects the proof strength of a
// coherent terminal workflow delivery chain. It keeps the primary report's
// failed/unavailable authority conservative, but lets later/earlier typed
// satisfied probe records cover missing contract/symbol proof records from a
// sibling batch in the same workflow. It never reads logs, issue prose, model
// rationale, or user text.
func BuildCumulativeVerificationProofProfile(primaryPlan *ChangePlan, primaryReport *ChangeReport, artifacts []VerificationProofArtifact) VerificationProofProfile {
	return cumulativeProofProfile(primaryPlan, primaryReport, artifacts, selectedJoinedExecution(primaryPlan, primaryReport, verificationProofUniqueArtifacts(primaryPlan, primaryReport, artifacts)))
}

func cumulativeProofProfile(primaryPlan *ChangePlan, primaryReport *ChangeReport, artifacts []VerificationProofArtifact, joined *joinedProbeExecution) VerificationProofProfile {
	primaryReport = EffectiveVerificationProbeReport(primaryPlan, primaryReport)
	artifacts = effectiveVerificationProofArtifacts(artifacts)
	unique := effectiveCumulativeNativeRegistrationArtifacts(primaryPlan, verificationProofUniqueArtifacts(primaryPlan, primaryReport, artifacts))
	unique = effectiveCumulativeBehaviorContractArtifacts(unique)
	if (primaryPlan != nil || primaryReport != nil) && len(unique) > 0 {
		primaryPlan = unique[0].Plan
	}
	base := cumulativeBehaviorContractDebtProfile(BuildVerificationProofProfile(joined.profilePlan(primaryPlan), primaryReport), unique)
	if len(unique) <= 1 {
		return base
	}
	out := base
	out.ContributingReports = 0
	out.TestCount = 0
	out.CommandCount = 0
	out.ProbeCount = 0
	out.ProjectRunnerCommands = 0
	out.ProbeCommands = 0
	out.SyntaxFallbackCommands = 0
	out.TargetBehaviorPaths = 0
	out.TargetExecutionPaths = 0
	out.SourceStaticPaths = 0
	out.SyntaxOnlyPaths = 0
	out.RunnerEvidence = VerificationProofRunnerNone
	var confidence []VerificationConfidenceRecord
	var confidenceReasonCodes []string
	resolved, blocked := false, false
	for _, artifact := range unique {
		if artifact.Report == nil {
			continue
		}
		out.ContributingReports++
		profile := BuildVerificationProofProfile(artifact.Plan, artifact.Report)
		out.TestCount += profile.TestCount
		out.CommandCount += profile.CommandCount
		out.ProbeCount += profile.ProbeCount
		out.ProjectRunnerCommands += profile.ProjectRunnerCommands
		out.ProbeCommands += profile.ProbeCommands
		out.SyntaxFallbackCommands += profile.SyntaxFallbackCommands
		out.TargetBehaviorPaths += profile.TargetBehaviorPaths
		out.TargetExecutionPaths += profile.TargetExecutionPaths
		out.SourceStaticPaths += profile.SourceStaticPaths
		out.SyntaxOnlyPaths += profile.SyntaxOnlyPaths
		out.RunnerEvidence = mergeVerificationProofRunnerEvidence(out.RunnerEvidence, profile.RunnerEvidence)
		for _, rec := range verificationConfidenceRecordsForPlanRequiredDomain(artifact.Plan, artifact.Report.VerificationConfidence) {
			if joined != nil && rec.ReasonCode == "verification_probe_target_execution_unobserved" {
				if joined.covers(artifact.Report.PlanID, rec) {
					resolved = true
					continue
				}
				blocked = true
			}
			confidence = append(confidence, rec)
		}
		confidenceReasonCodes = append(confidenceReasonCodes, profile.ConfidenceReasonCodes...)
	}
	if out.ContributingReports == 0 {
		return base
	}
	if out.ContributingReports <= 1 {
		return base
	}
	out.Cumulative = true
	if resolved && !blocked {
		out.ReasonCodes = removeVerificationProofReason(out.ReasonCodes, "verification_probe_target_execution_unobserved")
	}
	out.ConfidenceReasonCodes = append(out.ConfidenceReasonCodes, confidenceReasonCodes...)
	out.ReasonCodes = cumulativeVerificationProofReasonCodes(out.ReasonCodes, confidence)
	missingBehaviorContracts := missingCumulativeRequiredWriteBehaviorContractObservationIDs(unique)
	if len(missingBehaviorContracts) == 0 {
		out.ReasonCodes = removeVerificationProofReason(out.ReasonCodes, "behavior_contract_observation_missing")
	} else {
		out.ReasonCodes = append(out.ReasonCodes, "behavior_contract_observation_missing")
	}
	if out.TargetBehaviorPaths > 0 || len(missingBehaviorContracts) == 0 {
		out.ReasonCodes = removeVerificationProofReason(out.ReasonCodes, "target_behavior_verification_missing")
	} else if verificationProofArtifactsHaveHardBehaviorContracts(unique) {
		out.ReasonCodes = append(out.ReasonCodes, "target_behavior_verification_missing")
	}
	switch out.Status {
	case VerificationProofFailed, VerificationProofUnavailable, VerificationProofUnknown:
		// Preserve primary terminal authority for failed/unavailable/unknown.
	case VerificationProofWeak, VerificationProofAdequate, VerificationProofStrong:
		if verificationProofHasHardFailure(out) {
			out.Status = VerificationProofFailed
		} else if len(out.ReasonCodes) > 0 {
			out.Status = VerificationProofWeak
		} else if out.RunnerEvidence == VerificationProofRunnerVerificationProbe ||
			out.RunnerEvidence == VerificationProofRunnerSyntaxFallback {
			out.Status = VerificationProofAdequate
		} else {
			out.Status = VerificationProofStrong
		}
	}
	return NormalizeVerificationProofProfile(out)
}

func BuildVerificationProofLedger(primaryPlan *ChangePlan, primaryReport *ChangeReport, artifacts []VerificationProofArtifact) VerificationProofLedger {
	return BuildVerificationProofLedgerWithCallers(primaryPlan, primaryReport, artifacts, VerificationCallerHistory{})
}

func BuildVerificationProofLedgerWithCallers(primaryPlan *ChangePlan, primaryReport *ChangeReport, artifacts []VerificationProofArtifact, history VerificationCallerHistory) VerificationProofLedger {
	// Compare the exact original, before any read-only confidence projection.
	selected := verificationProofUniqueArtifacts(primaryPlan, primaryReport, artifacts)
	joined := selectedJoinedExecution(primaryPlan, primaryReport, selected)
	primaryReport = EffectiveVerificationProbeReport(primaryPlan, primaryReport)
	artifacts = effectiveVerificationProofArtifacts(artifacts)
	profile := cumulativeProofProfile(primaryPlan, primaryReport, artifacts, joined)
	out := VerificationProofLedger{
		ProfileStatus:      profile.Status,
		VerificationStatus: profile.VerificationStatus,
		RunnerEvidence:     profile.RunnerEvidence,
		Cumulative:         profile.Cumulative,
		ReasonCodes:        append([]string(nil), profile.ReasonCodes...),
		CoverageCounts:     map[string]int{},
	}
	unique := effectiveCumulativeNativeRegistrationArtifacts(primaryPlan, verificationProofUniqueArtifacts(primaryPlan, primaryReport, artifacts))
	unique = effectiveCumulativeBehaviorContractArtifacts(unique)
	if len(unique) == 0 {
		out.State = verificationProofLedgerStateFromProfile(profile)
		return NormalizeVerificationProofLedger(out)
	}
	for _, artifact := range unique {
		out.addVerificationReportLedgerItems(artifact.Plan, artifact.Report)
		out.addChangedPathCoverageLedgerItems(artifact.Report)
		// V5-1: an artifact without a loadable plan still passes through the
		// witness-matrix choke point against the primary plan's contracts —
		// the obligations its records could resolve are the primary plan's.
		confidencePlan := artifact.Plan
		if confidencePlan == nil {
			confidencePlan = primaryPlan
		}
		out.addVerificationConfidenceLedgerItems(confidencePlan, artifact.Report)
		out.addPatchReviewLedgerItems(artifact.Plan)
		out.addImpactLedgerItems(artifact.Plan)
	}
	// Path execution capability and behavior-contract observation are
	// orthogonal proof axes. A project runner may prove that changed bytes were
	// exercised without proving every independently declared expected outcome.
	// Keep every required contract (including expected-outcome fallbacks) as an
	// exact-ref obligation; only a typed executed observation carrying the same
	// contract_ref may resolve it below. Never let one target_behavior path
	// blanket-sign all contracts in the plan.
	for _, artifact := range unique {
		out.addRequiredBehaviorContractLedgerItems(artifact.Plan, artifact.Report)
	}
	// The ordinary ledger takes the latest report per plan. A call count
	// must instead see distinct processes across same-plan attempts.
	out.Obligations = append(out.Obligations, callerObservationItems(primaryPlan, append(
		[]VerificationProofArtifact{{Plan: primaryPlan, Report: primaryReport}}, artifacts...), history)...)
	out.resolveHistoricalVerificationFailures(primaryPlan, primaryReport, unique)
	out.resolveSuccessfulRunnerMissingEscalations(primaryReport)
	out.resolveCumulativeChangedPathObligations(primaryPlan, primaryReport)
	out.resolveNamedExecutions(selected)
	if joined != nil {
		d, _ := ResolveVerificationDelivery(primaryPlan)
		out.resolveJoinedExecution(joined, primaryPlan.ID, d.SourcePlanID)
	}
	// Probe disposition depends on the final exact obligation state. Resolve
	// controller-bound cumulative paths first; otherwise a retained path can
	// block advisory disposition and then close too late in this same pass.
	// Historical failures still require their separate exact-rerun receipts.
	out.resolveNonAuthoritativeProbeFailures(primaryReport)
	out.State = verificationProofLedgerStateFromProfile(profile)
	return NormalizeVerificationProofLedger(out)
}

// resolveNonAuthoritativeProbeFailures preserves a failed model-authored
// pre-suite probe as advisory evidence when the verifier explicitly stamped
// that probe non-authoritative and then obtained a concrete passing project
// result in the same terminal report. The three typed receipts must agree:
//
//   - the report itself is passed, contains a passed project assertion, and
//     leaves no proof obligation unresolved;
//   - the failed command is the pre_suite_verification_probe command; and
//   - probe_primary_suite_continued carries probe_non_authoritative.
//
// This does not turn the probe into proof and does not erase its command row.
// It only prevents a deliberately non-authoritative model comparator/fixture
// failure from vetoing the authoritative project verdict. Any failed project
// runner, build command, unclassified command source, or report without the
// exact continuation receipt remains failed.
func (ledger *VerificationProofLedger) resolveNonAuthoritativeProbeFailures(primary *ChangeReport) {
	if ledger == nil || primary == nil || primary.NormalizeVerificationStatus() != VerificationStatusPassed ||
		!changeReportHasConcretePassedAssertion(primary) || verificationProofLedgerHasUnresolvedObligation(ledger) {
		return
	}
	hasContinuation := false
	for _, cmd := range primary.ExecutedCommands {
		if strings.TrimSpace(cmd.Source) == "probe_primary_suite_continued" &&
			strings.TrimSpace(cmd.Outcome) == ExecutedCommandOutcomeSuiteContinued &&
			strings.TrimSpace(cmd.ReasonCode) == "probe_non_authoritative" &&
			cmd.ExitCode == 0 {
			hasContinuation = true
			break
		}
	}
	if !hasContinuation {
		return
	}
	planID := strings.TrimSpace(primary.PlanID)
	for i := range ledger.Capabilities {
		item := &ledger.Capabilities[i]
		if item.Kind != "executed_command" || item.Status != VerificationProofLedgerItemFailed ||
			strings.TrimSpace(item.ReportPlanID) != planID ||
			item.Category != string(VerificationProofRunnerVerificationProbe) ||
			strings.TrimSpace(item.Source) != "pre_suite_verification_probe" {
			continue
		}
		item.Status = VerificationProofLedgerItemAdvisory
		item.ReasonCode = "non_authoritative_probe_superseded_by_project_pass"
	}
}

func verificationProofLedgerHasUnresolvedObligation(ledger *VerificationProofLedger) bool {
	if ledger == nil {
		return true
	}
	for _, item := range resolveVerificationProofLedgerObligations(ledger.Obligations) {
		if item.Status != VerificationProofLedgerItemCovered && item.Status != VerificationProofLedgerItemAdvisory {
			return true
		}
	}
	return false
}

func changeReportHasConcretePassedAssertion(report *ChangeReport) bool {
	if report == nil {
		return false
	}
	for _, result := range report.TestResults {
		if result.Passed && strings.TrimSpace(result.AssertionID) != "" {
			return true
		}
	}
	return false
}

func NormalizeVerificationProofLedger(in VerificationProofLedger) VerificationProofLedger {
	switch in.State {
	case VerificationProofLedgerVerified,
		VerificationProofLedgerLowConfidence,
		VerificationProofLedgerUnavailable,
		VerificationProofLedgerFailed:
	default:
		in.State = VerificationProofLedgerUnknown
	}
	in.ProfileStatus = NormalizeVerificationProofProfile(VerificationProofProfile{Status: in.ProfileStatus}).Status
	in.RunnerEvidence = NormalizeVerificationProofProfile(VerificationProofProfile{RunnerEvidence: in.RunnerEvidence}).RunnerEvidence
	in.ReasonCodes = dedupTrimWriteWorkflowRunStringsBounded(in.ReasonCodes, verificationProofMaxReasonCodes)
	in.Obligations = normalizeVerificationProofLedgerItems(in.Obligations, verificationProofLedgerMaxItems)
	in.Obligations = resolveVerificationProofLedgerObligations(in.Obligations)
	in.Capabilities = normalizeVerificationProofLedgerItems(in.Capabilities, verificationProofLedgerMaxItems)
	in.Disclosures = normalizeVerificationProofLedgerItems(in.Disclosures, verificationProofLedgerMaxDisclosures)
	in.DisclosureCount = len(in.Disclosures)
	in.CoverageCounts = map[string]int{}
	for _, item := range in.Obligations {
		status := string(item.Status)
		if status == "" {
			status = string(VerificationProofLedgerItemUnknown)
		}
		in.CoverageCounts[status]++
	}
	if len(in.CoverageCounts) == 0 {
		in.CoverageCounts = nil
	}
	in.ObligationCount = len(in.Obligations)
	in.CapabilityCount = len(in.Capabilities)
	in.CoveredCount = 0
	in.UncoveredCount = 0
	in.UnavailableCount = 0
	in.FailedCount = 0
	in.CapabilityUnavailableCount = 0
	in.CapabilityFailedCount = 0
	for _, item := range in.Obligations {
		switch item.Status {
		case VerificationProofLedgerItemCovered, VerificationProofLedgerItemAdvisory:
			in.CoveredCount++
		case VerificationProofLedgerItemUnavailable:
			in.UnavailableCount++
			in.UncoveredCount++
		case VerificationProofLedgerItemFailed:
			in.FailedCount++
			in.UncoveredCount++
		case VerificationProofLedgerItemMissing,
			VerificationProofLedgerItemUnverified,
			VerificationProofLedgerItemUnknown:
			in.UncoveredCount++
		}
	}
	for _, item := range in.Capabilities {
		switch item.Status {
		case VerificationProofLedgerItemUnavailable:
			in.CapabilityUnavailableCount++
		case VerificationProofLedgerItemFailed:
			in.CapabilityFailedCount++
		}
	}
	if in.State == VerificationProofLedgerVerified && (in.FailedCount > 0 || in.UnavailableCount > 0 || in.UncoveredCount > 0) {
		in.State = VerificationProofLedgerLowConfidence
	}
	if (in.FailedCount > 0 || in.CapabilityFailedCount > 0) && in.State != VerificationProofLedgerUnavailable {
		in.State = VerificationProofLedgerFailed
	}
	return in
}

func verificationProofLedgerStateFromProfile(profile VerificationProofProfile) VerificationProofLedgerState {
	switch NormalizeVerificationProofProfile(profile).Status {
	case VerificationProofFailed:
		return VerificationProofLedgerFailed
	case VerificationProofUnavailable:
		return VerificationProofLedgerUnavailable
	case VerificationProofWeak:
		return VerificationProofLedgerLowConfidence
	case VerificationProofAdequate, VerificationProofStrong:
		return VerificationProofLedgerVerified
	default:
		return VerificationProofLedgerUnknown
	}
}

func (ledger *VerificationProofLedger) addVerificationReportLedgerItems(plan *ChangePlan, report *ChangeReport) {
	if ledger == nil || report == nil {
		return
	}
	status := report.NormalizeVerificationStatus()
	itemStatus := VerificationProofLedgerItemUnknown
	switch status {
	case VerificationStatusPassed:
		itemStatus = VerificationProofLedgerItemCovered
	case VerificationStatusUnavailable:
		itemStatus = VerificationProofLedgerItemUnavailable
	case VerificationStatusFailed:
		itemStatus = VerificationProofLedgerItemFailed
	}
	ledger.Capabilities = append(ledger.Capabilities, VerificationProofLedgerItem{
		ID:           verificationProofLedgerStableID("capability", report.PlanID, string(status), report.FailureReasonCode),
		Kind:         "local_verification",
		Status:       itemStatus,
		Source:       "change_report",
		ReportPlanID: strings.TrimSpace(report.PlanID),
		ReasonCode:   firstNonEmptyVerificationProof(report.FailureReasonCode, string(report.FailureKind)),
		Detail:       strings.TrimSpace(report.FailureSummary),
	})
	discoveryAdvisories := verificationDefaultDiscoveryAdvisories(plan, report)
	for i, cmd := range report.ExecutedCommands {
		class := verificationProofCommandClass(cmd)
		if class == VerificationProofRunnerNone {
			continue
		}
		unavailableReasonCode := verificationProofCommandUnavailableReasonCode(cmd, class)
		cmdStatus := VerificationProofLedgerItemCovered
		if unavailableReasonCode != "" {
			cmdStatus = VerificationProofLedgerItemUnavailable
		}
		if executedCommandFailed(cmd) && unavailableReasonCode == "" {
			cmdStatus = VerificationProofLedgerItemFailed
		}
		reason := firstNonEmptyVerificationProof(unavailableReasonCode, cmd.ReasonCode, cmd.Outcome)
		if discoveryAdvisories[i] {
			cmdStatus, reason = VerificationProofLedgerItemAdvisory, verificationDefaultDiscoveryAdvisory
		}
		ledger.Capabilities = append(ledger.Capabilities, VerificationProofLedgerItem{
			ID:           verificationProofCommandLedgerID(report.PlanID, cmd),
			Kind:         "executed_command",
			Status:       cmdStatus,
			Source:       firstNonEmptyVerificationProof(cmd.Source, "run_tests"),
			ReportPlanID: strings.TrimSpace(report.PlanID),
			Category:     string(class),
			ReasonCode:   reason,
			Path:         strings.TrimSpace(cmd.WorkingDir),
			RelatedPath:  strings.TrimSpace(cmd.Suite),
			EvidenceRef:  verificationProofCommandIdentity(cmd),
			Detail:       strings.TrimSpace(cmd.Command),
		})
	}
}

// resolveHistoricalVerificationFailures keeps earlier failures visible while
// preventing an exact terminal rerun of the same typed command from making
// the final ledger falsely failed. Only a passed primary report can supersede
// an earlier command, and identity excludes outcome/status so no prose match
// or fuzzy command relation is involved.
func (ledger *VerificationProofLedger) resolveHistoricalVerificationFailures(primaryPlan *ChangePlan, primary *ChangeReport, artifacts []VerificationProofArtifact) {
	if ledger == nil || primary == nil || primary.NormalizeVerificationStatus() != VerificationStatusPassed {
		return
	}
	primaryPlanID := strings.TrimSpace(primary.PlanID)
	covered := map[string]bool{}
	probePasses := map[string][]*VerificationProbeExecutionReceipt{}
	for commandIndex, cmd := range primary.ExecutedCommands {
		if executedCommandFailed(cmd) || verificationProofCommandUnavailableReasonCode(cmd, verificationProofCommandClass(cmd)) != "" {
			continue
		}
		if !nativeTestRegistrationCommandProofMatches(primaryPlan, primary, commandIndex) {
			continue
		}
		if key := verificationProofCommandIdentity(cmd); key != "" {
			if verificationProofCommandUsesProbeIdentity(cmd) {
				if cmd.Outcome == ExecutedCommandOutcomeExecuted && cmd.ExitCode == 0 {
					probePasses[key] = append(probePasses[key], cmd.ProbeExecution)
				}
			} else {
				covered[key] = true
			}
		}
	}
	probeReruns := map[string]bool{}
	for _, artifact := range artifacts {
		if artifact.Report == nil || artifact.Report.PlanID == primary.PlanID {
			continue
		}
		for _, cmd := range artifact.Report.ExecutedCommands {
			if !verificationProofCommandUsesProbeIdentity(cmd) {
				continue
			}
			for _, current := range probePasses[verificationProofCommandIdentity(cmd)] {
				old := cmd.ProbeExecution
				if old != nil && current.ExecutionID != old.ExecutionID && !current.StartedAt.Before(old.FinishedAt) {
					probeReruns[verificationProofCommandLedgerID(artifact.Report.PlanID, cmd)] = true
				}
			}
		}
	}
	if len(covered) == 0 && len(probeReruns) == 0 {
		return
	}
	supersededReports := map[string]bool{}
	remainingFailures := map[string]bool{}
	for i := range ledger.Capabilities {
		item := &ledger.Capabilities[i]
		if item.Kind != "executed_command" || item.Status != VerificationProofLedgerItemFailed ||
			item.ReportPlanID == primaryPlanID {
			continue
		}
		if covered[item.EvidenceRef] || probeReruns[item.ID] {
			item.Status = VerificationProofLedgerItemAdvisory
			item.ReasonCode = "superseded_by_terminal_exact_command_pass"
			supersededReports[item.ReportPlanID] = true
		} else {
			remainingFailures[item.ReportPlanID] = true
		}
	}
	for i := range ledger.Capabilities {
		item := &ledger.Capabilities[i]
		if item.Kind == "local_verification" && item.Status == VerificationProofLedgerItemFailed &&
			supersededReports[item.ReportPlanID] && !remainingFailures[item.ReportPlanID] {
			item.Status = VerificationProofLedgerItemAdvisory
			item.ReasonCode = "superseded_by_terminal_exact_command_pass"
		}
	}
}

// resolveSuccessfulRunnerMissingEscalations keeps the unavailable candidate
// visible without letting it veto an exact typed fallback that actually ran.
// run_tests marks the replacement command with runner_missing_escalation.  A
// replacement may change framework/command (for example pytest -> unittest),
// so the stable target identity is runner + working directory + exact suite.
// Empty suites, different targets, ordinary project passes, and failed or
// unavailable replacement commands cannot resolve the capability.
func (ledger *VerificationProofLedger) resolveSuccessfulRunnerMissingEscalations(primary *ChangeReport) {
	if ledger == nil || primary == nil || primary.NormalizeVerificationStatus() != VerificationStatusPassed {
		return
	}
	passedTargets := map[string]bool{}
	unavailableTargetsByItem := map[string]string{}
	for _, cmd := range primary.ExecutedCommands {
		target := verificationProofCommandTargetIdentity(cmd)
		if target == "" {
			continue
		}
		unavailable := verificationProofCommandUnavailableReasonCode(cmd, verificationProofCommandClass(cmd))
		if strings.TrimSpace(cmd.Source) == "runner_missing_escalation" &&
			!executedCommandFailed(cmd) && unavailable == "" {
			passedTargets[target] = true
		}
		if unavailable == string(FailureKindRunnerMissing) {
			// Resolve the exact item emitted by addVerificationReportLedgerItems;
			// never duplicate its identity recipe at this read-side join.
			itemID := verificationProofCommandLedgerID(primary.PlanID, cmd)
			unavailableTargetsByItem[itemID] = target
		}
	}
	if len(passedTargets) == 0 || len(unavailableTargetsByItem) == 0 {
		return
	}
	for i := range ledger.Capabilities {
		item := &ledger.Capabilities[i]
		if item.Kind != "executed_command" || item.Status != VerificationProofLedgerItemUnavailable ||
			strings.TrimSpace(item.ReportPlanID) != strings.TrimSpace(primary.PlanID) ||
			strings.TrimSpace(item.ReasonCode) != string(FailureKindRunnerMissing) {
			continue
		}
		if target := unavailableTargetsByItem[item.ID]; target != "" && passedTargets[target] {
			item.Status = VerificationProofLedgerItemAdvisory
			item.ReasonCode = "superseded_by_exact_runner_missing_escalation"
			item.Detail = "the unavailable candidate was replaced by a passing typed runner escalation for the same exact suite target"
		}
	}
}

// resolveCumulativeChangedPathObligations lets a terminal verification report
// cover earlier still-applied edits only when the controller explicitly bound
// those source plans and exact paths into the active plan's cumulative verify
// scope. This is deliberately stricter than a same-path heuristic: a passing
// report alone cannot erase an unrelated historical obligation, and neither
// command text nor plan/report prose participates.
func (ledger *VerificationProofLedger) resolveCumulativeChangedPathObligations(primaryPlan *ChangePlan, primaryReport *ChangeReport) {
	if ledger == nil || primaryPlan == nil || primaryReport == nil ||
		primaryReport.NormalizeVerificationStatus() != VerificationStatusPassed ||
		primaryPlan.CumulativeVerificationScope == nil ||
		strings.TrimSpace(primaryPlan.ID) == "" ||
		strings.TrimSpace(primaryReport.PlanID) != strings.TrimSpace(primaryPlan.ID) {
		return
	}
	sourcePlans := map[string]bool{}
	for _, id := range primaryPlan.CumulativeVerificationScope.SourcePlanIDs {
		if id = strings.TrimSpace(id); id != "" {
			sourcePlans[id] = true
		}
	}
	scopedPaths := map[string]bool{}
	for _, path := range primaryPlan.CumulativeVerificationScope.TargetPaths {
		if path = strings.TrimSpace(path); path != "" {
			scopedPaths[path] = true
		}
	}
	coveredPaths := map[string]bool{}
	for _, row := range primaryReport.ChangedPathCoverage {
		path := strings.TrimSpace(row.Path)
		if path != "" && row.Status == ChangedPathVerificationCovered && scopedPaths[path] {
			coveredPaths[path] = true
		}
	}
	if len(sourcePlans) == 0 || len(coveredPaths) == 0 {
		return
	}
	for i := range ledger.Obligations {
		item := &ledger.Obligations[i]
		if item.Status != VerificationProofLedgerItemUnverified && item.Status != VerificationProofLedgerItemMissing {
			continue
		}
		if item.Kind != "changed_file" || !sourcePlans[strings.TrimSpace(item.PlanID)] ||
			!coveredPaths[strings.TrimSpace(item.Path)] {
			continue
		}
		item.Status = VerificationProofLedgerItemCovered
		item.ReasonCode = "resolved_by_terminal_cumulative_changed_path"
		item.Detail = "covered by the terminal report through controller-owned cumulative verification scope"
	}
	for i := range ledger.Capabilities {
		item := &ledger.Capabilities[i]
		if item.Kind != "changed_path_verification" || item.Status != VerificationProofLedgerItemUnverified ||
			!sourcePlans[strings.TrimSpace(item.ReportPlanID)] || !coveredPaths[strings.TrimSpace(item.Path)] {
			continue
		}
		item.Status = VerificationProofLedgerItemAdvisory
		item.ReasonCode = "superseded_by_terminal_cumulative_changed_path"
		item.Detail = "the terminal cumulative verification report covered this exact retained path"
	}
}

func verificationProofCommandIdentity(cmd ExecutedCommand) string {
	if verificationProofCommandUsesProbeIdentity(cmd) {
		return verificationProbeExecutionIdentity(cmd.ProbeExecution)
	}
	return verificationProofLedgerStableID(
		"command_identity",
		cmd.Runner,
		cmd.Framework,
		cmd.WorkingDir,
		cmd.Suite,
		cmd.Command,
	)
}

func verificationProofCommandLedgerID(planID string, cmd ExecutedCommand) string {
	// Normalization deduplicates by this ID, not EvidenceRef. Keep the typed
	// executor scope here too so identical command text in different packages
	// or runners cannot merge outcomes. Labels retain empty field positions.
	id := verificationProofLedgerStableID("command", planID, cmd.Source, cmd.Suite, cmd.Outcome, cmd.Command,
		"runner:"+cmd.Runner, "framework:"+cmd.Framework, "working_dir:"+cmd.WorkingDir)
	if verificationProofCommandUsesProbeIdentity(cmd) && cmd.ProbeExecution != nil {
		return verificationProofLedgerStableID(id, cmd.ProbeExecution.ExecutionID)
	}
	return id
}

func verificationProofCommandUsesProbeIdentity(cmd ExecutedCommand) bool {
	return cmd.Runner == "verification_probe" || cmd.ProbeExecution != nil ||
		verificationProofCommandClass(cmd) == VerificationProofRunnerVerificationProbe
}

func verificationProofCommandTargetIdentity(cmd ExecutedCommand) string {
	runner := strings.TrimSpace(cmd.Runner)
	workingDir := strings.TrimSpace(cmd.WorkingDir)
	suite := strings.TrimSpace(cmd.Suite)
	if runner == "" || suite == "" {
		return ""
	}
	return verificationProofLedgerStableID("command_target", runner, workingDir, suite)
}

func (ledger *VerificationProofLedger) addChangedPathCoverageLedgerItems(report *ChangeReport) {
	if ledger == nil || report == nil {
		return
	}
	for _, row := range report.ChangedPathCoverage {
		status := VerificationProofLedgerItemUnverified
		if row.Status == ChangedPathVerificationCovered {
			status = VerificationProofLedgerItemCovered
		}
		ledger.Capabilities = append(ledger.Capabilities, VerificationProofLedgerItem{
			ID:           verificationProofLedgerStableID("changed_path_capability", report.PlanID, row.Path, string(row.Caliber), string(row.Capability)),
			Kind:         "changed_path_verification",
			Status:       status,
			Source:       firstNonEmptyVerificationProof(row.Source, "changed_path_coverage"),
			ReportPlanID: strings.TrimSpace(report.PlanID),
			Category:     string(row.Caliber),
			ReasonCode:   strings.TrimSpace(row.ReasonCode),
			Path:         strings.TrimSpace(row.Path),
			Capability:   normalizeVerificationCapability(row.Capability),
		})
	}
}

func verificationProofCommandUnavailableReasonCode(cmd ExecutedCommand, class VerificationProofRunnerEvidence) string {
	if code := executedCommandUnavailableReasonCode(cmd); code != "" {
		return code
	}
	outcome := strings.TrimSpace(cmd.Outcome)
	if class == VerificationProofRunnerUnavailable {
		if outcome == ExecutedCommandOutcomeSyntaxCheckFallback || outcome == ExecutedCommandOutcomeSyntaxPreflight {
			return string(FailureKindVerificationIncomplete)
		}
		return firstNonEmptyVerificationProof(outcome, string(FailureKindParserError))
	}
	// Total over the closed ExecutedCommandOutcome set (consumer census).
	// The legacy FailureKindNoTests spelling ("no_tests") is not an Outcome
	// member; it is kept for reports persisted before the labels closed.
	switch outcome {
	case ExecutedCommandOutcomeParserError:
		return string(FailureKindParserError)
	case ExecutedCommandOutcomeRunnerMissing, ExecutedCommandOutcomeNotConfigured:
		return string(FailureKindRunnerMissing)
	case string(FailureKindNoTests), ExecutedCommandOutcomeSyntheticNoTests, ExecutedCommandOutcomeZeroTests:
		return string(FailureKindNoTests)
	case "", ExecutedCommandOutcomeExecuted, ExecutedCommandOutcomeSyntaxCheckFallback, ExecutedCommandOutcomeSyntaxPreflight,
		ExecutedCommandOutcomeSuiteSkipped, ExecutedCommandOutcomeSuiteContinued, ExecutedCommandOutcomeTimeout,
		ExecutedCommandOutcomeOOM, ExecutedCommandOutcomeCPULimit, ExecutedCommandOutcomeProbeConfigError,
		ExecutedCommandOutcomeExpectedStdoutMissing, ExecutedCommandOutcomeExpectedFailureObserved,
		ExecutedCommandOutcomeExpectedFailureNotObserved, ExecutedCommandOutcomeBaselineUnavailable:
		return ""
	case ExecutedCommandOutcomeFailed:
		// Patch-review lane (fold-in round five, finding CC): failed, never
		// unavailable.
		return ""
	default:
		// Unknown label (not a member; the census pins every member above).
		return ""
	}
}

func (ledger *VerificationProofLedger) addVerificationConfidenceLedgerItems(plan *ChangePlan, report *ChangeReport) {
	if ledger == nil || report == nil {
		return
	}
	for _, rec := range verificationConfidenceRecordsForPlanRequiredDomain(plan, report.VerificationConfidence) {
		status := verificationProofLedgerStatusFromConfidence(rec.Status)
		kind := verificationProofLedgerKindFromConfidence(rec.Category)
		source := firstNonEmptyVerificationProof(rec.Source, "verification_confidence")
		base := VerificationProofLedgerItem{
			Kind:         kind,
			Status:       status,
			Source:       source,
			ReportPlanID: strings.TrimSpace(report.PlanID),
			Category:     strings.TrimSpace(rec.Category),
			Severity:     strings.TrimSpace(rec.Severity),
			ReasonCode:   strings.TrimSpace(rec.ReasonCode),
			Detail:       VerificationConfidenceDisplayDetail(rec),
		}
		add := func(item VerificationProofLedgerItem) {
			if item.ID == "" {
				item.ID = verificationProofLedgerItemKey(item)
			}
			ledger.Obligations = append(ledger.Obligations, item)
		}
		switch strings.TrimSpace(rec.Category) {
		case "probe_contract_refs", "probe_soft_contract_refs", "project_test_contract_refs", "source_contract_refs", "probe_placement_refs", "independent_command_observations":
			refs := dedupTrimWriteWorkflowRunStrings(rec.ContractRefs)
			if len(refs) == 0 {
				add(base)
				continue
			}
			for _, ref := range refs {
				item := base
				item.ContractRef = ref
				add(item)
			}
		case "source_text_presence", "contract_witness_rejected", "worktree_side_effect":
			// V5-1/V5-2: disclosures, not obligations — they neither resolve nor
			// count toward obligation/covered/capability totals; the ledger
			// still names them per contract_ref on their own list.
			refs := dedupTrimWriteWorkflowRunStrings(rec.ContractRefs)
			if len(refs) == 0 {
				refs = []string{""}
			}
			for _, ref := range refs {
				item := base
				item.ContractRef = ref
				if item.ID == "" {
					item.ID = verificationProofLedgerItemKey(item)
				}
				ledger.Disclosures = append(ledger.Disclosures, item)
			}
		case "probe_changed_symbol":
			refs := dedupTrimWriteWorkflowRunStrings(rec.ChangedSymbolRefs)
			if len(refs) == 0 {
				add(base)
				continue
			}
			for _, ref := range refs {
				item := base
				item.Symbol = ref
				add(item)
			}
		case "probe_execution":
			base.Kind = "verification_probe_execution"
			ledger.Capabilities = append(ledger.Capabilities, base)
		default:
			add(base)
		}
	}
}

// verificationConfidenceRecordsForPlanRequiredDomain prevents an advisory
// project-test observation from becoming a verifier completion obligation.
// ProjectTestObservation.ContractRefs may name planning-only contracts so the
// planner can keep an intended test surface. Those contracts are deliberately
// absent from RequiredWriteBehaviorContractIDs and must stay absent from the
// proof profile and ledger even when an older persisted report contains a
// project_test_assertion_not_observed record for them. Other confidence
// categories already derive their refs from the required-domain helpers and
// are preserved byte-for-byte.
func verificationConfidenceRecordsForPlanRequiredDomain(plan *ChangePlan, in []VerificationConfidenceRecord) []VerificationConfidenceRecord {
	if len(in) == 0 {
		return nil
	}
	if plan == nil {
		return append([]VerificationConfidenceRecord(nil), in...)
	}
	contracts := ChangePlanVerificationBehaviorContracts(plan)
	required := RequiredWriteBehaviorContractIDs(contracts, true)
	contractByID := make(map[string]WriteBehaviorContract, len(contracts))
	for _, contract := range contracts {
		if id := strings.TrimSpace(contract.ID); id != "" {
			contractByID[id] = contract
		}
	}
	out := make([]VerificationConfidenceRecord, 0, len(in))
	for _, rec := range in {
		if strings.TrimSpace(rec.Category) == "project_test_contract_refs" {
			filtered := make([]string, 0, len(rec.ContractRefs))
			for _, raw := range rec.ContractRefs {
				ref := strings.TrimSpace(raw)
				if _, ok := required[ref]; ok {
					filtered = append(filtered, ref)
				}
			}
			filtered = dedupTrimWriteWorkflowRunStrings(filtered)
			if len(filtered) == 0 {
				continue
			}
			rec.ContractRefs = filtered
		}
		if VerificationConfidenceRecordIsContractWitness(rec) {
			var planning, active []string
			for _, ref := range rec.ContractRefs {
				contract, known := contractByID[strings.TrimSpace(ref)]
				if known && IsPlanningOnlyWriteBehaviorContract(contract) {
					planning = append(planning, ref)
				} else {
					active = append(active, ref)
				}
			}
			if len(planning) > 0 {
				advisory := rec
				advisory.ContractRefs = planning
				advisory.Status, advisory.Severity = "advisory", "info"
				advisory.ReasonCode = "planning_only_contract_reference"
				out = append(out, advisory)
				if len(active) == 0 {
					continue
				}
				rec.ContractRefs = active
			}
		}
		// V5-1 witness matrix choke point: a satisfied contract-lane record
		// keeps only the refs whose contract kind admits its witness kind; the
		// rest become an advisory disclosure that can never resolve an
		// obligation. New producers never emit a rejected pair (census-pinned);
		// this demotes records persisted before the matrix existed.
		if strings.TrimSpace(rec.Status) == "satisfied" && VerificationConfidenceRecordIsContractWitness(rec) {
			admitted, rejected := splitVerificationConfidenceRefsByWitnessMatrix(rec, contractByID)
			if len(rejected) > 0 {
				if len(admitted) > 0 {
					kept := rec
					kept.ContractRefs = admitted
					out = append(out, kept)
				}
				out = append(out, verificationConfidenceWitnessRejectedRecord(rec, rejected))
				continue
			}
		}
		out = append(out, rec)
	}
	return out
}

// splitVerificationConfidenceRefsByWitnessMatrix partitions a satisfied
// record's refs into those its witness may cover and those it may not. Refs
// naming no known contract stay admitted (nothing to judge them against and
// they never satisfy a required obligation).
func splitVerificationConfidenceRefsByWitnessMatrix(rec VerificationConfidenceRecord, contractByID map[string]WriteBehaviorContract) (admitted, rejected []string) {
	for _, raw := range rec.ContractRefs {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}
		contract, known := contractByID[ref]
		if !known || VerificationConfidenceRecordCoversContract(rec, contract) {
			admitted = append(admitted, ref)
			continue
		}
		rejected = append(rejected, ref)
	}
	return dedupTrimWriteWorkflowRunStrings(admitted), dedupTrimWriteWorkflowRunStrings(rejected)
}

// verificationConfidenceWitnessRejectedRecord is the advisory form of a
// matrix-rejected witness. Category source_text_presence when the witness is
// a source reading (the only witness the matrix ever rejects for a known
// kind); contract_witness_rejected when the witness itself is unresolved.
func verificationConfidenceWitnessRejectedRecord(rec VerificationConfidenceRecord, rejected []string) VerificationConfidenceRecord {
	witness, ok := VerificationConfidenceRecordWitnessKind(rec)
	category := "contract_witness_rejected"
	reason := "contract_witness_kind_unresolved"
	detail := "the observation's witness kind could not be resolved; it cannot discharge these contracts"
	switch {
	case ok && witness == WriteBehaviorWitnessSourceText:
		category = "source_text_presence"
		reason = "source_witness_not_admitted_for_contract_kind"
		detail = "a post-apply source reading cannot observe the runtime kind of these contracts; an executed verification probe or project test must observe them"
	case ok:
		reason = "witness_not_admitted_for_contract_kind"
		detail = "a " + string(witness) + " witness is not admitted for the kind of these contracts"
	}
	return VerificationConfidenceRecord{
		Source:       firstNonEmptyVerificationProof(strings.TrimSpace(rec.Source), "verification_confidence"),
		Category:     category,
		Status:       "advisory",
		Severity:     "info",
		ReasonCode:   reason,
		ContractRefs: rejected,
		WitnessKind:  witness,
		Detail:       detail,
	}
}

func (ledger *VerificationProofLedger) addRequiredBehaviorContractLedgerItems(plan *ChangePlan, report *ChangeReport) {
	if ledger == nil || plan == nil {
		return
	}
	contracts := ChangePlanVerificationBehaviorContracts(plan)
	ids := RequiredWriteBehaviorContractIDs(contracts, true)
	independent := map[string]bool{}
	relations := map[string]WriteBehaviorContract{}
	for _, c := range contracts {
		if c.IndependentFunctions != nil {
			relations[strings.TrimSpace(c.ID)] = c
		}
		if c.CommandObservation != nil {
			independent[strings.TrimSpace(c.ID)] = true
		}
	}
	ordered := make([]string, 0, len(ids))
	observed := map[string]VerificationConfidenceRecord{}
	if len(independent) > 0 && report != nil {
		for _, r := range effectiveIndependentConfidence(plan, report, nil) {
			if r.Category == "independent_command_observations" && len(r.ContractRefs) == 1 {
				observed[r.ContractRefs[0]] = r
			}
		}
	}
	for id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			ordered = append(ordered, id)
		}
	}
	sort.Strings(ordered)
	for _, id := range ordered {
		reason, detail := "behavior_contract_observation_missing", "required behavior contract has no typed observation carrying this exact contract_ref"
		status := VerificationProofLedgerItemMissing
		if c, structural := relations[id]; structural {
			reason, detail = relationUnobserved, "A full source check on this revision has not established independent definitions. Execution samples cannot substitute."
			if verifiedFunctionRelation(plan, report, c) {
				status, reason, detail = VerificationProofLedgerItemCovered, "independent_functions_observed", "Independent definitions were verified on this revision, not their runtime results."
			}
		}
		if independent[id] {
			reason, detail = independentCommandNotObserved, "required independent command channel has no execution receipt for the requested invocation on the applied revision"
			if rec, ok := observed[id]; ok {
				reason, detail = rec.ReasonCode, rec.Detail
				if rec.Status == "satisfied" {
					status, reason = VerificationProofLedgerItemCovered, rec.ReasonCode
				}
			}
		}
		ledger.Obligations = append(ledger.Obligations, VerificationProofLedgerItem{
			ID:          verificationProofLedgerStableID("required_behavior_contract", plan.ID, id),
			Kind:        "behavior_contract",
			Status:      status,
			Source:      "change_plan_behavior_contract",
			PlanID:      strings.TrimSpace(plan.ID),
			ReasonCode:  reason,
			ContractRef: id,
			Detail:      detail,
		})
	}
}

// missingRequiredWriteBehaviorContractObservationIDs applies the V5-1
// contract-kind → witness-kind matrix (VerificationConfidenceRecordCoversContract):
// a satisfied record discharges a contract only when the contract's kind
// admits the record's witness kind.
func missingRequiredWriteBehaviorContractObservationIDs(plan *ChangePlan, report *ChangeReport) []string {
	if plan == nil {
		return nil
	}
	contracts := ChangePlanVerificationBehaviorContracts(plan)
	required := RequiredWriteBehaviorContractIDs(contracts, true)
	if len(required) == 0 {
		return nil
	}
	covered := map[string]struct{}{}
	if report != nil {
		covered = CoveredWriteBehaviorContractIDs(contracts, EffectiveVerificationConfidence(plan, report))
	}
	missing := make([]string, 0, len(required))
	for id := range required {
		if _, ok := covered[id]; !ok {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	return missing
}

func missingCumulativeRequiredWriteBehaviorContractObservationIDs(artifacts []VerificationProofArtifact) []string {
	required := map[string]struct{}{}
	localDebt := map[string]bool{}
	var contracts []WriteBehaviorContract
	var records []VerificationConfidenceRecord
	for _, artifact := range artifacts {
		if artifact.Plan != nil {
			planContracts := ChangePlanVerificationBehaviorContracts(artifact.Plan)
			contracts = append(contracts, planContracts...)
			for id := range RequiredWriteBehaviorContractIDs(planContracts, true) {
				required[id] = struct{}{}
			}
		}
		local := EffectiveVerificationConfidence(artifact.Plan, artifact.Report)
		records = append(records, local...)
		// Exact refs and argv may be identical across different applied
		// revisions. A different report cannot attest this execution.
		for _, c := range ChangePlanVerificationBehaviorContracts(artifact.Plan) {
			if (c.CommandObservation == nil && c.IndependentFunctions == nil) || !IsHardRequiredWriteBehaviorContract(c) {
				continue
			}
			if _, ok := CoveredWriteBehaviorContractIDs([]WriteBehaviorContract{c}, local)[strings.TrimSpace(c.ID)]; !ok {
				localDebt[strings.TrimSpace(c.ID)] = true
			}
		}
	}
	covered := CoveredWriteBehaviorContractIDs(contracts, records)
	for id := range localDebt {
		delete(covered, id)
	}
	missing := make([]string, 0, len(required))
	for id := range required {
		if _, ok := covered[id]; !ok {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	return missing
}

func (ledger *VerificationProofLedger) addPatchReviewLedgerItems(plan *ChangePlan) {
	if ledger == nil || plan == nil || plan.PatchReview == nil {
		return
	}
	review := NormalizePatchReviewRecord(*plan.PatchReview)
	for _, finding := range review.Findings {
		if finding.Category != PatchReviewCategorySemanticCoverage &&
			finding.CoverageStatus == "" &&
			!review.HardBlock {
			continue
		}
		kind := firstNonEmptyVerificationProof(patchReviewImpactKindForFinding(finding), string(finding.Category), "patch_review")
		status := verificationProofLedgerStatusFromPatchCoverage(finding.CoverageStatus)
		if review.HardBlock && status != VerificationProofLedgerItemCovered {
			status = VerificationProofLedgerItemFailed
		}
		ref, reason := "", strings.TrimSpace(finding.Code)
		if kind == "behavior_contract" && finding.Category == PatchReviewCategorySemanticCoverage {
			ref = strings.TrimSpace(finding.EvidenceRef)
			if status == VerificationProofLedgerItemUnverified {
				reason = derivedBehaviorContractWitnessMissing
			}
		}
		ledger.Obligations = append(ledger.Obligations, VerificationProofLedgerItem{
			ID:          verificationProofLedgerStableID("patch_review", plan.ID, finding.Code, string(finding.CoverageStatus), finding.Path, finding.SubjectSymbol, finding.EvidenceRef),
			Kind:        kind,
			Status:      status,
			Source:      firstNonEmptyVerificationProof(finding.SourceStage, "patch_review"),
			PlanID:      strings.TrimSpace(plan.ID),
			Category:    string(finding.Category),
			Severity:    string(finding.Severity),
			ReasonCode:  reason,
			ContractRef: ref,
			Path:        strings.TrimSpace(finding.Path),
			RelatedPath: strings.TrimSpace(finding.RelatedPath),
			Symbol:      strings.TrimSpace(finding.SubjectSymbol),
			EvidenceRef: strings.TrimSpace(finding.EvidenceRef),
			Detail:      firstNonEmptyVerificationProof(finding.Message, finding.ContextSummary),
		})
	}
}

func (ledger *VerificationProofLedger) addImpactLedgerItems(plan *ChangePlan) {
	if ledger == nil || plan == nil || plan.ImpactAnalysis == nil {
		return
	}
	analysis := NormalizeImpactAnalysisResult(*plan.ImpactAnalysis)
	for _, target := range analysis.VerificationTargets {
		ref, reason := strings.TrimSpace(target.ContractRef), firstNonEmptyVerificationProof(target.CoverageStatus, "coverage_unknown")
		if target.Kind == "behavior_contract" {
			ref = firstNonEmptyVerificationProof(ref, target.EvidenceRef)
			if target.CoverageStatus == "unverified" {
				reason = derivedBehaviorContractWitnessMissing
			}
		}
		ledger.Obligations = append(ledger.Obligations, VerificationProofLedgerItem{
			ID:          verificationProofLedgerStableID("impact", plan.ID, target.ID, target.Kind, target.CoverageStatus, target.Path, target.RelatedPath, target.Symbol, target.ContractRef),
			Kind:        firstNonEmptyVerificationProof(target.Kind, "impact_target"),
			Status:      verificationProofLedgerStatusFromImpactCoverage(target.CoverageStatus),
			Source:      firstNonEmptyVerificationProof(target.Source, "impact_analysis"),
			PlanID:      strings.TrimSpace(plan.ID),
			ReasonCode:  reason,
			Path:        strings.TrimSpace(target.Path),
			RelatedPath: strings.TrimSpace(target.RelatedPath),
			Symbol:      strings.TrimSpace(target.Symbol),
			ContractRef: ref,
			EvidenceRef: strings.TrimSpace(target.EvidenceRef),
			Detail:      strings.TrimSpace(target.ProbeID),
		})
	}
}

func NormalizeVerificationProofProfile(in VerificationProofProfile) VerificationProofProfile {
	switch in.Status {
	case VerificationProofUnavailable, VerificationProofFailed, VerificationProofWeak, VerificationProofAdequate, VerificationProofStrong:
	default:
		in.Status = VerificationProofUnknown
	}
	switch in.RunnerEvidence {
	case VerificationProofRunnerUnavailable,
		VerificationProofRunnerProject,
		VerificationProofRunnerVerificationProbe,
		VerificationProofRunnerSyntaxFallback,
		VerificationProofRunnerMixed:
	default:
		in.RunnerEvidence = VerificationProofRunnerNone
	}
	in.ReasonCodes = dedupTrimWriteWorkflowRunStringsBounded(in.ReasonCodes, verificationProofMaxReasonCodes)
	in.ConfidenceReasonCodes = dedupTrimWriteWorkflowRunStringsBounded(in.ConfidenceReasonCodes, verificationProofMaxReasonCodes)
	if in.TestCount < 0 {
		in.TestCount = 0
	}
	if in.CommandCount < 0 {
		in.CommandCount = 0
	}
	if in.ProbeCount < 0 {
		in.ProbeCount = 0
	}
	if in.ProjectRunnerCommands < 0 {
		in.ProjectRunnerCommands = 0
	}
	if in.ProbeCommands < 0 {
		in.ProbeCommands = 0
	}
	if in.SyntaxFallbackCommands < 0 {
		in.SyntaxFallbackCommands = 0
	}
	if in.TargetBehaviorPaths < 0 {
		in.TargetBehaviorPaths = 0
	}
	if in.TargetExecutionPaths < 0 {
		in.TargetExecutionPaths = 0
	}
	if in.SourceStaticPaths < 0 {
		in.SourceStaticPaths = 0
	}
	if in.SyntaxOnlyPaths < 0 {
		in.SyntaxOnlyPaths = 0
	}
	if in.ContributingReports < 0 {
		in.ContributingReports = 0
	}
	if in.ImpactTargetCount < 0 {
		in.ImpactTargetCount = 0
	}
	if in.ImpactVerifiedCount < 0 {
		in.ImpactVerifiedCount = 0
	}
	if in.ImpactUnverifiedCount < 0 {
		in.ImpactUnverifiedCount = 0
	}
	return in
}

func resolveVerificationProofLedgerObligations(in []VerificationProofLedgerItem) []VerificationProofLedgerItem {
	coveredContracts := map[string]bool{}
	coveredSymbols := map[string]bool{}
	unresolvedDerivedContracts := map[string]bool{}
	for _, item := range in {
		if item.Kind == "behavior_contract" && ((item.Status == VerificationProofLedgerItemUnverified && item.ReasonCode == derivedBehaviorContractWitnessMissing) ||
			(item.Status == VerificationProofLedgerItemMissing && (item.ReasonCode == independentCommandNotObserved || item.ReasonCode == relationUnobserved || item.ReasonCode == "independent_command_assertion_unverified"))) {
			unresolvedDerivedContracts[item.PlanID+"\x00"+item.ContractRef] = true
		}
		if item.Status != VerificationProofLedgerItemCovered {
			continue
		}
		if item.Kind == "behavior_contract" && item.ContractRef != "" {
			coveredContracts[item.ContractRef] = true
		}
		if item.Kind == "changed_symbol" && item.Symbol != "" && item.ReasonCode != namedExecution && item.ReasonCode != joinedExecution {
			coveredSymbols[item.Symbol] = true
		}
	}
	out := make([]VerificationProofLedgerItem, 0, len(in))
	for _, item := range in {
		if item.Status == VerificationProofLedgerItemUnverified && verificationPythonProbeProjectedDebt(item.Source, item.Category, item.ReasonCode) {
			// A separate admitted receipt may close the exact obligation, but
			// it cannot turn the old Python observation into an assertion.
			if (item.Kind == "behavior_contract" && item.ContractRef != "" && coveredContracts[item.ContractRef]) ||
				(item.Kind == "changed_symbol" && item.Symbol != "" && coveredSymbols[item.Symbol]) {
				item.Status = VerificationProofLedgerItemAdvisory
			}
		}
		if item.Status == VerificationProofLedgerItemMissing {
			switch item.Kind {
			case "behavior_contract":
				if item.ContractRef != "" && coveredContracts[item.ContractRef] && !unresolvedDerivedContracts[item.PlanID+"\x00"+item.ContractRef] {
					item.Status = VerificationProofLedgerItemCovered
					// This is the resolved obligation placeholder, not the original
					// observation. Its diagnostic must follow the existing state
					// transition without copying witness prose or changing authority.
					item.ReasonCode = "resolved_by_cumulative_proof"
					item.Detail = "behavior contract is covered by cumulative proof carrying the exact contract_ref"
				}
			case "changed_symbol":
				if item.Symbol != "" && coveredSymbols[item.Symbol] {
					item.Status = VerificationProofLedgerItemCovered
					item.ReasonCode = "resolved_by_cumulative_proof"
					item.Detail = "changed symbol is covered by cumulative proof carrying the exact symbol ref"
				}
			}
		}
		out = append(out, item)
	}
	return normalizeVerificationProofLedgerItems(out, verificationProofLedgerMaxItems)
}

func normalizeVerificationProofLedgerItems(in []VerificationProofLedgerItem, limit int) []VerificationProofLedgerItem {
	seen := map[string]int{}
	var out []VerificationProofLedgerItem
	for _, item := range in {
		item.ID = strings.TrimSpace(item.ID)
		item.Kind = strings.TrimSpace(item.Kind)
		item.Source = strings.TrimSpace(item.Source)
		item.PlanID = strings.TrimSpace(item.PlanID)
		item.ReportPlanID = strings.TrimSpace(item.ReportPlanID)
		item.Category = strings.TrimSpace(item.Category)
		item.Severity = strings.TrimSpace(item.Severity)
		item.ReasonCode = strings.TrimSpace(item.ReasonCode)
		item.Path = strings.TrimSpace(item.Path)
		item.RelatedPath = strings.TrimSpace(item.RelatedPath)
		item.Symbol = strings.TrimSpace(item.Symbol)
		item.ContractRef = strings.TrimSpace(item.ContractRef)
		item.EvidenceRef = strings.TrimSpace(item.EvidenceRef)
		item.Capability = normalizeVerificationCapability(item.Capability)
		item.Detail = strings.TrimSpace(item.Detail)
		item.Status = normalizeVerificationProofLedgerItemStatus(item.Status)
		if item.Kind == "" {
			continue
		}
		if item.ID == "" {
			item.ID = verificationProofLedgerItemKey(item)
		}
		if idx, ok := seen[item.ID]; ok {
			out[idx] = mergeVerificationProofLedgerItem(out[idx], item)
			continue
		}
		seen[item.ID] = len(out)
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if verificationProofLedgerStatusRank(out[i].Status) != verificationProofLedgerStatusRank(out[j].Status) {
			return verificationProofLedgerStatusRank(out[i].Status) < verificationProofLedgerStatusRank(out[j].Status)
		}
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].ID < out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func mergeVerificationProofLedgerItem(a, b VerificationProofLedgerItem) VerificationProofLedgerItem {
	if verificationProofLedgerStatusRank(b.Status) < verificationProofLedgerStatusRank(a.Status) {
		a.Status = b.Status
	}
	if a.Source == "" {
		a.Source = b.Source
	}
	if a.PlanID == "" {
		a.PlanID = b.PlanID
	}
	if a.ReportPlanID == "" {
		a.ReportPlanID = b.ReportPlanID
	}
	if a.Category == "" {
		a.Category = b.Category
	}
	if a.Severity == "" {
		a.Severity = b.Severity
	}
	if a.ReasonCode == "" {
		a.ReasonCode = b.ReasonCode
	}
	if a.Path == "" {
		a.Path = b.Path
	}
	if a.RelatedPath == "" {
		a.RelatedPath = b.RelatedPath
	}
	if a.Symbol == "" {
		a.Symbol = b.Symbol
	}
	if a.ContractRef == "" {
		a.ContractRef = b.ContractRef
	}
	if a.EvidenceRef == "" {
		a.EvidenceRef = b.EvidenceRef
	}
	if verificationCapabilityRank(b.Capability) > verificationCapabilityRank(a.Capability) {
		a.Capability = b.Capability
	}
	if a.Detail == "" {
		a.Detail = b.Detail
	}
	return a
}

func normalizeVerificationProofLedgerItemStatus(in VerificationProofLedgerItemStatus) VerificationProofLedgerItemStatus {
	switch in {
	case VerificationProofLedgerItemCovered,
		VerificationProofLedgerItemMissing,
		VerificationProofLedgerItemUnverified,
		VerificationProofLedgerItemUnavailable,
		VerificationProofLedgerItemFailed,
		VerificationProofLedgerItemAdvisory:
		return in
	default:
		return VerificationProofLedgerItemUnknown
	}
}

func normalizeVerificationCapability(in VerificationCapability) VerificationCapability {
	switch in {
	case VerificationCapabilitySyntaxOnly,
		VerificationCapabilitySourceStatic,
		VerificationCapabilityTargetExecution,
		VerificationCapabilityTargetBehavior:
		return in
	default:
		return VerificationCapabilityUnknown
	}
}

func verificationCapabilityRank(in VerificationCapability) int {
	switch normalizeVerificationCapability(in) {
	case VerificationCapabilityTargetBehavior:
		return 4
	case VerificationCapabilityTargetExecution:
		return 3
	case VerificationCapabilitySourceStatic:
		return 2
	case VerificationCapabilitySyntaxOnly:
		return 1
	default:
		return 0
	}
}

func verificationProofLedgerStatusRank(status VerificationProofLedgerItemStatus) int {
	switch normalizeVerificationProofLedgerItemStatus(status) {
	case VerificationProofLedgerItemFailed:
		return 0
	case VerificationProofLedgerItemUnavailable:
		return 1
	case VerificationProofLedgerItemMissing:
		return 2
	case VerificationProofLedgerItemUnverified:
		return 3
	case VerificationProofLedgerItemUnknown:
		return 4
	case VerificationProofLedgerItemCovered:
		return 5
	case VerificationProofLedgerItemAdvisory:
		return 6
	default:
		return 7
	}
}

func verificationProofLedgerStatusFromConfidence(status string) VerificationProofLedgerItemStatus {
	switch strings.TrimSpace(status) {
	case "satisfied", "covered", "passed", "verified":
		return VerificationProofLedgerItemCovered
	case "missing":
		return VerificationProofLedgerItemMissing
	case "unavailable":
		return VerificationProofLedgerItemUnavailable
	case "failed", "error":
		return VerificationProofLedgerItemFailed
	case "unverified":
		return VerificationProofLedgerItemUnverified
	case "advisory":
		// V5-1: a source-text presence disclosure for a runtime-kind contract.
		// Advisory items never resolve a required obligation.
		return VerificationProofLedgerItemAdvisory
	default:
		return VerificationProofLedgerItemUnknown
	}
}

func verificationProofLedgerStatusFromPatchCoverage(status PatchReviewCoverageStatus) VerificationProofLedgerItemStatus {
	switch status {
	case PatchReviewCoverageVerified:
		return VerificationProofLedgerItemCovered
	case PatchReviewCoverageUnavailable:
		return VerificationProofLedgerItemUnavailable
	case PatchReviewCoverageUnverified:
		return VerificationProofLedgerItemUnverified
	case PatchReviewCoverageAdvisory:
		return VerificationProofLedgerItemAdvisory
	default:
		return VerificationProofLedgerItemUnknown
	}
}

func verificationProofLedgerStatusFromImpactCoverage(status string) VerificationProofLedgerItemStatus {
	switch strings.TrimSpace(status) {
	case "advisory":
		return VerificationProofLedgerItemAdvisory
	case "verified", "covered", "passed":
		return VerificationProofLedgerItemCovered
	case "unavailable":
		return VerificationProofLedgerItemUnavailable
	case "unverified":
		return VerificationProofLedgerItemUnverified
	case "failed", "error":
		return VerificationProofLedgerItemFailed
	case "missing":
		return VerificationProofLedgerItemMissing
	default:
		return VerificationProofLedgerItemUnknown
	}
}

func verificationProofLedgerKindFromConfidence(category string) string {
	switch strings.TrimSpace(category) {
	case "probe_contract_refs", "probe_soft_contract_refs", "project_test_contract_refs", "source_contract_refs":
		return "behavior_contract"
	case "probe_placement_refs":
		return "rendered_text_placement_contract"
	case "source_text_presence", "contract_witness_rejected", "worktree_side_effect":
		// V5-1/V5-2: deliberately NOT "behavior_contract" so the advisory lane
		// can never resolve a required_behavior_contract obligation.
		return strings.TrimSpace(category)
	case "probe_changed_symbol":
		return "changed_symbol"
	case "probe_execution":
		return "verification_probe_execution"
	default:
		return firstNonEmptyVerificationProof(strings.TrimSpace(category), "verification_confidence")
	}
}

func verificationProofLedgerItemKey(item VerificationProofLedgerItem) string {
	return verificationProofLedgerStableID(
		item.Kind,
		string(item.Status),
		item.Source,
		item.PlanID,
		item.ReportPlanID,
		item.Category,
		item.ReasonCode,
		item.Path,
		item.RelatedPath,
		item.Symbol,
		item.ContractRef,
		item.EvidenceRef,
		string(item.Capability),
	)
}

func verificationProofLedgerStableID(parts ...string) string {
	trimmed := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			trimmed = append(trimmed, part)
		}
	}
	return strings.Join(trimmed, "\x00")
}

func verificationProofUniqueArtifacts(primaryPlan *ChangePlan, primaryReport *ChangeReport, artifacts []VerificationProofArtifact) []VerificationProofArtifact {
	raw := make([]VerificationProofArtifact, 0, len(artifacts)+1)
	raw = append(raw, VerificationProofArtifact{Plan: primaryPlan, Report: primaryReport})
	raw = append(raw, artifacts...)
	seen := map[string]bool{}
	var out []VerificationProofArtifact
	for _, artifact := range raw {
		if artifact.Plan == nil && artifact.Report == nil {
			continue
		}
		key := verificationProofArtifactKey(artifact)
		if key != "" {
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		out = append(out, artifact)
	}
	return out
}

func verificationProofArtifactKey(artifact VerificationProofArtifact) string {
	if artifact.Report != nil {
		if planID := strings.TrimSpace(artifact.Report.PlanID); planID != "" {
			return "report:" + planID
		}
	}
	if artifact.Plan != nil {
		if planID := strings.TrimSpace(artifact.Plan.ID); planID != "" {
			return "plan:" + planID
		}
	}
	return ""
}

func mergeVerificationProofRunnerEvidence(a, b VerificationProofRunnerEvidence) VerificationProofRunnerEvidence {
	a = NormalizeVerificationProofProfile(VerificationProofProfile{RunnerEvidence: a}).RunnerEvidence
	b = NormalizeVerificationProofProfile(VerificationProofProfile{RunnerEvidence: b}).RunnerEvidence
	switch {
	case a == VerificationProofRunnerNone:
		return b
	case b == VerificationProofRunnerNone:
		return a
	case a == b:
		return a
	case a == VerificationProofRunnerMixed || b == VerificationProofRunnerMixed:
		return VerificationProofRunnerMixed
	default:
		return VerificationProofRunnerMixed
	}
}

func cumulativeVerificationProofReasonCodes(current []string, records []VerificationConfidenceRecord) []string {
	unresolved := unresolvedVerificationProofConfidenceReasons(records)
	var out []string
	seen := map[string]bool{}
	for _, code := range current {
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		if verificationProofReasonCanBeResolvedByConfidence(code) && !unresolved[code] {
			continue
		}
		if !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	for code := range unresolved {
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, code)
	}
	return out
}

func unresolvedVerificationProofConfidenceReasons(records []VerificationConfidenceRecord) map[string]bool {
	type missingRecord struct {
		code     string
		category string
		refs     []string
	}
	var missing []missingRecord
	hardCovered := map[string]bool{}
	softCovered := map[string]bool{}
	projectTestCovered := map[string]bool{}
	sourceCovered := map[string]bool{}
	placementCovered := map[string]bool{}
	changedCovered := false
	for _, rec := range records {
		status := strings.TrimSpace(rec.Status)
		category := strings.TrimSpace(rec.Category)
		code := strings.TrimSpace(rec.ReasonCode)
		if status == "unverified" && verificationPythonProbeProjectedDebt(rec.Source, category, code) {
			status = "missing"
		}
		switch status {
		case "satisfied":
			switch category {
			case "probe_contract_refs":
				for _, ref := range rec.ContractRefs {
					if ref = strings.TrimSpace(ref); ref != "" {
						hardCovered[ref] = true
					}
				}
			case "probe_soft_contract_refs":
				for _, ref := range rec.ContractRefs {
					if ref = strings.TrimSpace(ref); ref != "" {
						softCovered[ref] = true
					}
				}
			case "project_test_contract_refs":
				for _, ref := range rec.ContractRefs {
					if ref = strings.TrimSpace(ref); ref != "" {
						projectTestCovered[ref] = true
					}
				}
			case "source_contract_refs":
				for _, ref := range rec.ContractRefs {
					if ref = strings.TrimSpace(ref); ref != "" {
						sourceCovered[ref] = true
					}
				}
			case "probe_placement_refs":
				for _, ref := range rec.ContractRefs {
					if ref = strings.TrimSpace(ref); ref != "" {
						placementCovered[ref] = true
					}
				}
			case "probe_changed_symbol":
				for _, ref := range rec.ChangedSymbolRefs {
					if strings.TrimSpace(ref) != "" {
						changedCovered = true
						break
					}
				}
			}
		case "missing":
			if code == "" {
				continue
			}
			switch category {
			case "probe_contract_refs", "probe_soft_contract_refs", "project_test_contract_refs", "source_contract_refs", "probe_placement_refs":
				missing = append(missing, missingRecord{code: code, category: category, refs: append([]string(nil), rec.ContractRefs...)})
			case "probe_changed_symbol":
				missing = append(missing, missingRecord{code: code, category: category, refs: append([]string(nil), rec.ChangedSymbolRefs...)})
			default:
				missing = append(missing, missingRecord{code: code, category: category})
			}
		}
	}
	contractCovered := map[string]bool{}
	for ref := range hardCovered {
		contractCovered[ref] = true
	}
	for ref := range softCovered {
		contractCovered[ref] = true
	}
	for ref := range projectTestCovered {
		contractCovered[ref] = true
	}
	for ref := range sourceCovered {
		contractCovered[ref] = true
	}
	unresolved := map[string]bool{}
	for _, miss := range missing {
		switch miss.category {
		case "probe_contract_refs":
			if !allVerificationProofRefsCovered(miss.refs, contractCovered) {
				unresolved[miss.code] = true
			}
		case "probe_soft_contract_refs":
			if !allVerificationProofRefsCovered(miss.refs, contractCovered) {
				unresolved[miss.code] = true
			}
		case "project_test_contract_refs":
			if !allVerificationProofRefsCovered(miss.refs, contractCovered) {
				unresolved[miss.code] = true
			}
		case "source_contract_refs":
			if !allVerificationProofRefsCovered(miss.refs, contractCovered) {
				unresolved[miss.code] = true
			}
		case "probe_placement_refs":
			if !allVerificationProofRefsCovered(miss.refs, placementCovered) {
				unresolved[miss.code] = true
			}
		case "probe_changed_symbol":
			if len(dedupTrimWriteWorkflowRunStrings(miss.refs)) == 0 {
				if !changedCovered {
					unresolved[miss.code] = true
				}
			} else if !allVerificationProofRefsCovered(miss.refs, verificationProofChangedSymbolCoveredMap(records)) {
				unresolved[miss.code] = true
			}
		default:
			unresolved[miss.code] = true
		}
	}
	return unresolved
}

func verificationProofChangedSymbolCoveredMap(records []VerificationConfidenceRecord) map[string]bool {
	out := map[string]bool{}
	for _, rec := range records {
		if strings.TrimSpace(rec.Status) != "satisfied" || strings.TrimSpace(rec.Category) != "probe_changed_symbol" {
			continue
		}
		for _, ref := range rec.ChangedSymbolRefs {
			if ref = strings.TrimSpace(ref); ref != "" {
				out[ref] = true
			}
		}
	}
	return out
}

func allVerificationProofRefsCovered(refs []string, covered map[string]bool) bool {
	refs = dedupTrimWriteWorkflowRunStrings(refs)
	if len(refs) == 0 {
		return false
	}
	for _, ref := range refs {
		if !covered[ref] {
			return false
		}
	}
	return true
}

func verificationProofReasonCanBeResolvedByConfidence(code string) bool {
	switch strings.TrimSpace(code) {
	case VerificationProbeMissingRequiredContractReasonCode,
		"verification_probe_missing_required_placement_ref",
		"verification_probe_missing_soft_contract_ref",
		"verification_probe_missing_changed_symbol_ref",
		VerificationProjectTestAssertionNotObservedReasonCode,
		"project_test_observation_not_executed",
		"python_plain_probe_assertion_witness_missing", "python_target_execution_unobserved":
		return true
	default:
		return false
	}
}

func verificationProofRunnerEvidence(report *ChangeReport) VerificationProofRunnerEvidence {
	if report == nil {
		return VerificationProofRunnerNone
	}
	if report.NormalizeVerificationStatus() == VerificationStatusUnavailable {
		return VerificationProofRunnerUnavailable
	}
	classes := map[VerificationProofRunnerEvidence]struct{}{}
	for _, cmd := range report.ExecutedCommands {
		class := verificationProofCommandClass(cmd)
		if class != VerificationProofRunnerNone && class != VerificationProofRunnerUnavailable {
			classes[class] = struct{}{}
		}
	}
	if len(classes) == 0 {
		for _, result := range report.TestResults {
			if strings.HasPrefix(strings.TrimSpace(result.Suite), "verification_probe/") {
				classes[VerificationProofRunnerVerificationProbe] = struct{}{}
			} else if result.Kind == TestResultKindUnit {
				classes[VerificationProofRunnerProject] = struct{}{}
			}
		}
	}
	if len(classes) == 0 {
		return VerificationProofRunnerNone
	}
	if len(classes) > 1 {
		return VerificationProofRunnerMixed
	}
	for class := range classes {
		return class
	}
	return VerificationProofRunnerNone
}

func verificationProofCommandClass(cmd ExecutedCommand) VerificationProofRunnerEvidence {
	source := strings.TrimSpace(cmd.Source)
	suite := strings.TrimSpace(cmd.Suite)
	outcome := strings.TrimSpace(cmd.Outcome)
	if outcome == ExecutedCommandOutcomeSyntaxCheckFallback || outcome == ExecutedCommandOutcomeSyntaxPreflight {
		if sourceCheckCommandExecutionCompleted(cmd) {
			return VerificationProofRunnerSyntaxFallback
		}
		return VerificationProofRunnerUnavailable
	}
	if strings.Contains(source, "verification_probe") ||
		strings.HasPrefix(suite, "verification_probe/") {
		return VerificationProofRunnerVerificationProbe
	}
	// Total over the closed ExecutedCommandOutcome set (consumer census):
	// environment refusals and skips are the unavailable class; every other
	// member is a project runner row when it names a runner or command.
	switch outcome {
	case ExecutedCommandOutcomeRunnerMissing, ExecutedCommandOutcomeParserError, ExecutedCommandOutcomeNotConfigured,
		ExecutedCommandOutcomeSuiteSkipped:
		return VerificationProofRunnerUnavailable
	case "", ExecutedCommandOutcomeExecuted, ExecutedCommandOutcomeSyntheticNoTests, ExecutedCommandOutcomeSyntaxCheckFallback,
		ExecutedCommandOutcomeSyntaxPreflight, ExecutedCommandOutcomeSuiteContinued, ExecutedCommandOutcomeTimeout,
		ExecutedCommandOutcomeOOM, ExecutedCommandOutcomeCPULimit, ExecutedCommandOutcomeZeroTests,
		ExecutedCommandOutcomeProbeConfigError, ExecutedCommandOutcomeExpectedStdoutMissing,
		ExecutedCommandOutcomeExpectedFailureObserved, ExecutedCommandOutcomeExpectedFailureNotObserved,
		ExecutedCommandOutcomeBaselineUnavailable:
	case ExecutedCommandOutcomeFailed:
		// Patch-review lane (fold-in round five, finding CC): a project-level
		// verification step (runner patch_review), classified by presence
		// like the launched members.
	default:
		// Unknown label (not a member; the census pins every member above):
		// classified by runner/command presence like a member.
	}
	if strings.TrimSpace(cmd.Runner) != "" || strings.TrimSpace(cmd.Command) != "" {
		return VerificationProofRunnerProject
	}
	return VerificationProofRunnerNone
}

func verificationProofUnitTestCount(report *ChangeReport) int {
	if report == nil {
		return 0
	}
	var n int
	for _, result := range report.TestResults {
		kind := result.Kind
		if kind == "" {
			kind = TestResultKindUnit
		}
		if kind == TestResultKindUnit {
			n++
		}
	}
	return n
}

func verificationConfidenceRecordWeakensProof(rec VerificationConfidenceRecord) bool {
	switch strings.TrimSpace(rec.Status) {
	case "missing", "unavailable", "failed", "error":
		return true
	case "unverified":
		return verificationPythonProbeProjectedDebt(rec.Source, rec.Category, rec.ReasonCode)
	default:
		return false
	}
}

func verificationPythonProbeProjectedDebt(source, category, reason string) bool {
	if source != "verification_probe" {
		return false
	}
	switch category {
	case "probe_contract_refs", "probe_soft_contract_refs", "probe_placement_refs":
		return reason == "python_plain_probe_assertion_witness_missing"
	case "probe_changed_symbol":
		return reason == "python_target_execution_unobserved"
	default:
		return false
	}
}

func verificationProofHasHardFailure(profile VerificationProofProfile) bool {
	for _, code := range profile.ReasonCodes {
		switch code {
		case "patch_review_failed", "patch_review_hard_block":
			return true
		}
	}
	return false
}

func firstNonEmptyVerificationProof(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func dedupTrimWriteWorkflowRunStringsBounded(in []string, limit int) []string {
	out := dedupTrimWriteWorkflowRunStrings(in)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
