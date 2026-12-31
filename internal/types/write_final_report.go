package types

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const WriteFinalReportSchemaVersion = 1

// WriteFinalReport is the durable typed delivery summary for a write workflow.
// It is a projection from existing typed artifacts, not a new source of routing
// authority. Consumers must not infer hard state from terminal logs or model
// prose when this artifact is available.
type WriteFinalReport struct {
	SchemaVersion int             `json:"schema_version"`
	Kind          WriteOutputKind `json:"kind"`
	GeneratedAt   time.Time       `json:"generated_at,omitempty"`

	RunID           string                           `json:"run_id,omitempty"`
	RunStatus       WriteWorkflowRunStatus           `json:"run_status,omitempty"`
	Goal            string                           `json:"goal,omitempty"`
	Completion      *WriteWorkflowCompletion         `json:"completion,omitempty"`
	ActiveBatchID   string                           `json:"active_batch_id,omitempty"`
	Batches         []WriteFinalBatchSummary         `json:"batches,omitempty"`
	Artifacts       WriteFinalArtifactRefs           `json:"artifacts,omitempty"`
	Plan            WriteFinalPlanSummary            `json:"plan,omitempty"`
	Patch           WriteFinalPatchSummary           `json:"patch,omitempty"`
	Verification    WriteFinalVerificationSummary    `json:"verification,omitempty"`
	Proof           VerificationProofProfile         `json:"proof,omitempty"`
	ProofLedger     VerificationProofLedger          `json:"proof_ledger,omitempty"`
	Delivery        WriteFinalDeliverySummary        `json:"delivery,omitempty"`
	SourceAuthority WriteFinalSourceAuthoritySummary `json:"source_authority,omitempty"`
	PatchReview     WriteFinalPatchReviewSummary     `json:"patch_review,omitempty"`
	Impact          WriteFinalImpactSummary          `json:"impact,omitempty"`
	Handoff         WriteFinalHandoffSummary         `json:"handoff,omitempty"`
	Loop            *WriteFinalLoopSummary           `json:"loop,omitempty"`
	ReasoningGraph  *WriteFinalReasoningGraphSummary `json:"reasoning_graph,omitempty"`
	ResidualRisks   []WriteFinalResidualRisk         `json:"residual_risks,omitempty"`
}

type WriteFinalArtifactRefs struct {
	PlanPath     string `json:"plan_path,omitempty"`
	ReportPath   string `json:"report_path,omitempty"`
	WorkflowPath string `json:"workflow_path,omitempty"`
}

type WriteFinalBatchSummary struct {
	ID                  string                   `json:"id,omitempty"`
	Status              WriteWorkflowBatchStatus `json:"status,omitempty"`
	PlanID              string                   `json:"plan_id,omitempty"`
	ApplyRef            string                   `json:"apply_ref,omitempty"`
	VerifyRef           string                   `json:"verify_ref,omitempty"`
	Completion          *WriteWorkflowCompletion `json:"completion,omitempty"`
	LatestAttemptKind   string                   `json:"latest_attempt_kind,omitempty"`
	LatestAttemptStatus string                   `json:"latest_attempt_status,omitempty"`
	LatestReasonCode    string                   `json:"latest_reason_code,omitempty"`
	ActiveSliceID       string                   `json:"active_slice_id,omitempty"`
	ActiveSliceStatus   ChangePlanSliceStatus    `json:"active_slice_status,omitempty"`
}

type WriteFinalPlanSummary struct {
	ID                 string                    `json:"id,omitempty"`
	Status             string                    `json:"status,omitempty"`
	PlanFingerprint    string                    `json:"plan_fingerprint,omitempty"`
	TargetPaths        []string                  `json:"target_paths,omitempty"`
	AppliedPaths       []string                  `json:"applied_paths,omitempty"`
	SourcePaths        []string                  `json:"source_paths,omitempty"`
	TestPaths          []string                  `json:"test_paths,omitempty"`
	ApprovalAction     string                    `json:"approval_action,omitempty"`
	ApprovalRiskLevel  string                    `json:"approval_risk_level,omitempty"`
	ApprovalReasonCode string                    `json:"approval_reason_code,omitempty"`
	AppliedCommitSHA   string                    `json:"applied_commit_sha,omitempty"`
	Localization       *SourceLocalizationReview `json:"localization,omitempty"`
	OwnerAnchors       []OwnerAnchorViewItem     `json:"owner_anchors,omitempty"`
	OwnerAnchorGaps    []WriteFinalOwnerGap      `json:"owner_anchor_gaps,omitempty"`
}

// WriteFinalOwnerGap is a typed final-report audit row for a production source
// path that the plan edited after only file/scope localization, without a
// strong owner/evidence anchor in the prior context. It is advisory confidence
// metadata, not an apply/verify gate.
type WriteFinalOwnerGap struct {
	Path             string `json:"path,omitempty"`
	ReasonCode       string `json:"reason_code,omitempty"`
	RequiredEvidence string `json:"required_evidence,omitempty"`
	Source           string `json:"source,omitempty"`
}

type WriteFinalPatchSummary struct {
	PatchEffectID    string                       `json:"patch_effect_id,omitempty"`
	DiffFingerprint  string                       `json:"diff_fingerprint,omitempty"`
	DiffBytes        int                          `json:"diff_bytes,omitempty"`
	ChangedFiles     []string                     `json:"changed_files,omitempty"`
	SourceFiles      []string                     `json:"source_files,omitempty"`
	TestFiles        []string                     `json:"test_files,omitempty"`
	LanguageFamilies []VerificationLanguageFamily `json:"language_families,omitempty"`
	EffectEventCodes []string                     `json:"effect_event_codes,omitempty"`
}

type WriteFinalVerificationSummary struct {
	ReportID              string                          `json:"report_id,omitempty"`
	Status                VerificationStatus              `json:"status,omitempty"`
	Passed                bool                            `json:"passed,omitempty"`
	FailureKind           FailureKind                     `json:"failure_kind,omitempty"`
	FailureReasonCode     string                          `json:"failure_reason_code,omitempty"`
	TestCount             int                             `json:"test_count,omitempty"`
	PassedCount           int                             `json:"passed_count,omitempty"`
	FailedCount           int                             `json:"failed_count,omitempty"`
	CommandCount          int                             `json:"command_count,omitempty"`
	RunnerFamilies        []VerificationLanguageFamily    `json:"runner_families,omitempty"`
	ConfidenceReasonCodes []string                        `json:"confidence_reason_codes,omitempty"`
	NoTestsRunners        []string                        `json:"no_tests_runners,omitempty"`
	WorktreeAuditStatus   VerificationWorktreeAuditStatus `json:"worktree_audit_status,omitempty"`
	TrackedEffectCount    int                             `json:"tracked_effect_count,omitempty"`
	UntrackedEffectCount  int                             `json:"untracked_effect_count,omitempty"`
	WorktreeEffects       []VerificationWorktreeEffect    `json:"worktree_effects,omitempty"`
	// Independent observed model-probe failures do not change Passed or counts.
	FailureObservations []VerificationFailureObservation `json:"failure_observations,omitempty"`
	// Execution output is independent of failures, Passed, proof and counts.
	ProbeExecutionObservations []VerificationProbeExecutionObservation `json:"probe_execution_observations,omitempty"`
}

type WriteFinalDeliverySummary struct {
	Materialization *WriteFinalMaterializationReceipt `json:"materialization,omitempty"`

	Status                  string   `json:"status,omitempty"`
	Relation                string   `json:"relation,omitempty"`
	ReasonCode              string   `json:"reason_code,omitempty"`
	FinalPlanID             string   `json:"final_plan_id,omitempty"`
	ReportPlanID            string   `json:"report_plan_id,omitempty"`
	PrimarySourcePlanID     string   `json:"primary_source_plan_id,omitempty"`
	SourceOwnerPlanIDs      []string `json:"source_owner_plan_ids,omitempty"`
	SourcePaths             []string `json:"source_paths,omitempty"`
	TestPaths               []string `json:"test_paths,omitempty"`
	FinalPlanTestOnly       bool     `json:"final_plan_test_only,omitempty"`
	FinalPlanValidationOnly bool     `json:"final_plan_validation_only,omitempty"`
}

type WriteFinalSourceAuthoritySummary struct {
	PlanID          string                    `json:"plan_id,omitempty"`
	SourcePaths     []string                  `json:"source_paths,omitempty"`
	Localization    *SourceLocalizationReview `json:"localization,omitempty"`
	OwnerAnchors    []OwnerAnchorViewItem     `json:"owner_anchors,omitempty"`
	OwnerAnchorGaps []WriteFinalOwnerGap      `json:"owner_anchor_gaps,omitempty"`
}

type WriteFinalPatchReviewSummary struct {
	Status          string                     `json:"status,omitempty"`
	Verdict         PatchReviewCoverageVerdict `json:"verdict,omitempty"`
	HardBlock       bool                       `json:"hard_block,omitempty"`
	ReasonCodes     []string                   `json:"reason_codes,omitempty"`
	BlockReason     string                     `json:"block_reason,omitempty"`
	TotalFindings   int                        `json:"total_findings,omitempty"`
	UnverifiedKinds []string                   `json:"unverified_kinds,omitempty"`
}

type WriteFinalImpactSummary struct {
	ResultID            string                     `json:"result_id,omitempty"`
	ChangedSurfaceCount int                        `json:"changed_surface_count,omitempty"`
	VerificationTargets int                        `json:"verification_targets,omitempty"`
	CoverageCounts      map[string]int             `json:"coverage_counts,omitempty"`
	UncoveredTargets    []ImpactVerificationTarget `json:"uncovered_targets,omitempty"`
}

type WriteFinalHandoffSummary struct {
	TotalItems   int                     `json:"total_items,omitempty"`
	TopItems     []WriteFinalHandoffItem `json:"top_items,omitempty"`
	OwnerAnchors []OwnerAnchorViewItem   `json:"owner_anchors,omitempty"`
}

type WriteFinalHandoffItem struct {
	Priority    WriteContextPriority `json:"priority,omitempty"`
	Kind        string               `json:"kind,omitempty"`
	SourceStage string               `json:"source_stage,omitempty"`
	SourceID    string               `json:"source_id,omitempty"`
	EvidenceRef string               `json:"evidence_ref,omitempty"`
	Fingerprint string               `json:"fingerprint,omitempty"`
}

// WriteFinalLoopSummary is the compact replay/audit envelope for the online
// write loop. It is projected from typed loop events by the orchestrator, not
// inferred from terminal logs or model prose.
type WriteFinalLoopSummary struct {
	RunID          string                         `json:"run_id,omitempty"`
	Status         string                         `json:"status,omitempty"`
	ActiveUnitID   string                         `json:"active_unit_id,omitempty"`
	EventCount     int                            `json:"event_count,omitempty"`
	LastEventKind  string                         `json:"last_event_kind,omitempty"`
	LastReasonCode string                         `json:"last_reason_code,omitempty"`
	EventRefs      []string                       `json:"event_refs,omitempty"`
	RuntimeUnits   []WriteFinalRuntimeUnitSummary `json:"runtime_units,omitempty"`
	Truth          TruthLedger                    `json:"truth,omitempty"`
	Proof          WriteFinalAuthoritySummary     `json:"proof,omitempty"`
	Localization   WriteFinalAuthoritySummary     `json:"localization,omitempty"`
	Permission     WriteFinalAuthoritySummary     `json:"permission,omitempty"`
}

type WriteFinalRuntimeUnitSummary struct {
	UnitID     string      `json:"unit_id,omitempty"`
	Status     string      `json:"status,omitempty"`
	ReasonCode string      `json:"reason_code,omitempty"`
	Truth      TruthLedger `json:"truth,omitempty"`
}

type WriteFinalAuthoritySummary struct {
	State               string   `json:"state,omitempty"`
	ReasonCode          string   `json:"reason_code,omitempty"`
	RecommendedAction   string   `json:"recommended_action,omitempty"`
	Source              string   `json:"source,omitempty"`
	RequiresUser        bool     `json:"requires_user,omitempty"`
	SourcePaths         []string `json:"source_paths,omitempty"`
	OwnerSupportedPaths []string `json:"owner_supported_paths,omitempty"`
	OwnerMissingPaths   []string `json:"owner_missing_paths,omitempty"`
}

// WriteFinalReasoningGraphSummary is a compact typed evidence-ledger header.
// Full graph events are stored separately; final reports carry only stable refs
// and lane counts for support, eval, and offline audit consumers.
type WriteFinalReasoningGraphSummary struct {
	GraphID            string   `json:"graph_id,omitempty"`
	EventCount         int      `json:"event_count,omitempty"`
	LastEventKind      string   `json:"last_event_kind,omitempty"`
	LastReasonCode     string   `json:"last_reason_code,omitempty"`
	EventRefs          []string `json:"event_refs,omitempty"`
	WorkflowEventCount int      `json:"workflow_event_count,omitempty"`
	ToolEventCount     int      `json:"tool_event_count,omitempty"`
	RepairEventCount   int      `json:"repair_event_count,omitempty"`
	LLMEventCount      int      `json:"llm_event_count,omitempty"`
	NodeCount          int      `json:"node_count,omitempty"`
}

type WriteFinalResidualRisk struct {
	Code     string `json:"code"`
	Source   string `json:"source,omitempty"`
	Severity string `json:"severity,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type WriteFinalReportInput struct {
	Run               *WriteWorkflowRun
	Plan              *ChangePlan
	PrimarySourcePlan *ChangePlan
	Report            *ChangeReport
	// ReportID is producer-owned exact artifact identity. Nil preserves legacy
	// callers; a non-nil empty value explicitly discloses a publication gap.
	ReportID       *string
	ProofArtifacts []VerificationProofArtifact
	CallerHistory  VerificationCallerHistory
	Delivery       WriteFinalDeliverySummary
	PlanPath       string
	ReportPath     string
	WorkflowPath   string
	GeneratedAt    time.Time
	ReasoningGraph *WriteFinalReasoningGraphSummary
}

func BuildWriteFinalReport(input WriteFinalReportInput) WriteFinalReport {
	generatedAt := input.GeneratedAt
	if generatedAt.IsZero() {
		generatedAt = time.Now()
	}
	out := WriteFinalReport{
		SchemaVersion: WriteFinalReportSchemaVersion,
		Kind:          WriteOutputFinalReport,
		GeneratedAt:   generatedAt,
		Artifacts: WriteFinalArtifactRefs{
			PlanPath:     strings.TrimSpace(input.PlanPath),
			ReportPath:   strings.TrimSpace(input.ReportPath),
			WorkflowPath: strings.TrimSpace(input.WorkflowPath),
		},
	}
	var runContextPacks []WriteContextPack
	if input.Run != nil {
		run := NormalizeWriteWorkflowRun(*input.Run)
		out.RunID = strings.TrimSpace(run.RunID)
		out.RunStatus = run.Status
		out.Goal = strings.TrimSpace(run.Goal)
		out.ActiveBatchID = strings.TrimSpace(run.ActiveBatchID)
		if run.Completion != nil {
			completion := *run.Completion
			out.Completion = &completion
		}
		out.Batches = writeFinalBatchSummaries(run)
		out.Handoff = writeFinalHandoffSummary(run.ContextPacks, 16)
		runContextPacks = run.ContextPacks
	}
	if input.Plan != nil {
		out.Plan = writeFinalPlanSummary(input.Plan, runContextPacks)
		out.Patch = writeFinalPatchSummary(input.Plan.PatchEffect)
		out.PatchReview = writeFinalPatchReviewSummary(input.Plan.PatchReview)
		out.Impact = writeFinalImpactSummary(input.Plan.ImpactAnalysis)
	}
	if input.Report != nil {
		out.Verification = writeFinalVerificationSummary(input.Plan, input.Report)
	}
	if input.ReportID != nil {
		out.Verification.ReportID = strings.TrimSpace(*input.ReportID)
	}
	out.Delivery = NormalizeWriteFinalDeliverySummary(input.Delivery)
	if input.PrimarySourcePlan != nil {
		out.SourceAuthority = writeFinalSourceAuthoritySummary(input.PrimarySourcePlan, runContextPacks)
	} else if input.Plan != nil && out.Delivery.PrimarySourcePlanID != "" &&
		strings.TrimSpace(input.Plan.ID) == out.Delivery.PrimarySourcePlanID {
		out.SourceAuthority = writeFinalSourceAuthoritySummary(input.Plan, runContextPacks)
	}
	out.Proof = BuildCumulativeVerificationProofProfile(input.Plan, input.Report, input.ProofArtifacts)
	out.ProofLedger = BuildVerificationProofLedgerWithCallers(input.Plan, input.Report, input.ProofArtifacts, input.CallerHistory)
	out.ReasoningGraph = normalizeWriteFinalReasoningGraphSummaryPtr(input.ReasoningGraph)
	out.ResidualRisks = writeFinalResidualRisks(out)
	if input.ReportID != nil && (strings.TrimSpace(*input.ReportID) == "" || input.Report == nil) {
		out.ResidualRisks = append(out.ResidualRisks, WriteFinalResidualRisk{Code: "verification_report_original_unavailable", Source: "change_report", Severity: "warning", Detail: "Complete original report unavailable; no replacement report or new execution is inferred."})
	}
	return NormalizeWriteFinalReport(out)
}

func NormalizeWriteFinalReport(in WriteFinalReport) WriteFinalReport {
	if in.SchemaVersion == 0 {
		in.SchemaVersion = WriteFinalReportSchemaVersion
	}
	if in.Kind == "" {
		in.Kind = WriteOutputFinalReport
	}
	in.RunID = strings.TrimSpace(in.RunID)
	in.Goal = strings.TrimSpace(in.Goal)
	in.ActiveBatchID = strings.TrimSpace(in.ActiveBatchID)
	in.Artifacts.PlanPath = strings.TrimSpace(in.Artifacts.PlanPath)
	in.Artifacts.ReportPath = strings.TrimSpace(in.Artifacts.ReportPath)
	in.Artifacts.WorkflowPath = strings.TrimSpace(in.Artifacts.WorkflowPath)
	in.Plan.TargetPaths = dedupTrimWriteWorkflowRunStrings(in.Plan.TargetPaths)
	in.Plan.AppliedPaths = dedupTrimWriteWorkflowRunStrings(in.Plan.AppliedPaths)
	in.Plan.SourcePaths = dedupTrimWriteWorkflowRunStrings(in.Plan.SourcePaths)
	in.Plan.TestPaths = dedupTrimWriteWorkflowRunStrings(in.Plan.TestPaths)
	in.Plan.OwnerAnchorGaps = normalizeWriteFinalOwnerGaps(in.Plan.OwnerAnchorGaps)
	in.Plan.Localization = writeFinalPlanLocalizationReview(in.Plan.Localization, in.Plan.OwnerAnchorGaps)
	in.Plan.OwnerAnchors = NormalizeOwnerAnchorView(OwnerAnchorView{Items: in.Plan.OwnerAnchors}, 12).Items
	in.Patch.ChangedFiles = dedupTrimWriteWorkflowRunStrings(in.Patch.ChangedFiles)
	in.Patch.SourceFiles = dedupTrimWriteWorkflowRunStrings(in.Patch.SourceFiles)
	in.Patch.TestFiles = dedupTrimWriteWorkflowRunStrings(in.Patch.TestFiles)
	in.Patch.LanguageFamilies = NormalizeVerificationLanguageFamilies(in.Patch.LanguageFamilies)
	in.Patch.EffectEventCodes = dedupTrimWriteWorkflowRunStrings(in.Patch.EffectEventCodes)
	in.Verification.RunnerFamilies = NormalizeVerificationLanguageFamilies(in.Verification.RunnerFamilies)
	in.Verification.ConfidenceReasonCodes = dedupTrimWriteWorkflowRunStrings(in.Verification.ConfidenceReasonCodes)
	in.Verification.NoTestsRunners = dedupTrimWriteWorkflowRunStrings(in.Verification.NoTestsRunners)
	in.Verification.FailureObservations = MergeVerificationFailureObservations(in.Verification.FailureObservations)
	in.Verification.ProbeExecutionObservations = MergeVerificationProbeExecutionObservations(in.Verification.ProbeExecutionObservations)
	in.Proof = NormalizeVerificationProofProfile(in.Proof)
	in.ProofLedger = NormalizeVerificationProofLedger(in.ProofLedger)
	in.Delivery = NormalizeWriteFinalDeliverySummary(in.Delivery)
	in.SourceAuthority = normalizeWriteFinalSourceAuthoritySummary(in.SourceAuthority)
	in.PatchReview.ReasonCodes = dedupTrimWriteWorkflowRunStrings(in.PatchReview.ReasonCodes)
	in.PatchReview.UnverifiedKinds = dedupTrimWriteWorkflowRunStrings(in.PatchReview.UnverifiedKinds)
	in.Impact.UncoveredTargets = writeFinalBoundedImpactTargets(in.Impact.UncoveredTargets, 12)
	in.Handoff.OwnerAnchors = NormalizeOwnerAnchorView(OwnerAnchorView{Items: in.Handoff.OwnerAnchors}, 12).Items
	in.Loop = normalizeWriteFinalLoopSummaryPtr(in.Loop)
	in.ReasoningGraph = normalizeWriteFinalReasoningGraphSummaryPtr(in.ReasoningGraph)
	in.ResidualRisks = writeFinalNormalizeRisks(in.ResidualRisks)
	return in
}

func LoadWriteFinalReportFromFile(path string) (*WriteFinalReport, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var report WriteFinalReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("parse write final report %s: %w", path, err)
	}
	report = NormalizeWriteFinalReport(report)
	return &report, nil
}

func WriteFinalReportToFile(report *WriteFinalReport, path string) error {
	if report == nil {
		return fmt.Errorf("WriteFinalReportToFile: nil report")
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("WriteFinalReportToFile: empty path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("WriteFinalReportToFile: mkdir %s: %w", filepath.Dir(path), err)
	}
	normalized := NormalizeWriteFinalReport(*report)
	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("WriteFinalReportToFile: marshal: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("WriteFinalReportToFile: write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("WriteFinalReportToFile: rename %s -> %s: %w", tmp, path, err)
	}
	return nil
}

func NormalizeWriteFinalDeliverySummary(in WriteFinalDeliverySummary) WriteFinalDeliverySummary {
	in.Materialization = cloneWriteFinalMaterializationReceipt(in.Materialization)
	in.Status = strings.TrimSpace(in.Status)
	in.Relation = strings.TrimSpace(in.Relation)
	in.ReasonCode = strings.TrimSpace(in.ReasonCode)
	in.FinalPlanID = strings.TrimSpace(in.FinalPlanID)
	in.ReportPlanID = strings.TrimSpace(in.ReportPlanID)
	in.PrimarySourcePlanID = strings.TrimSpace(in.PrimarySourcePlanID)
	in.SourceOwnerPlanIDs = dedupTrimWriteWorkflowRunStrings(in.SourceOwnerPlanIDs)
	in.SourcePaths = dedupTrimWriteWorkflowRunStrings(in.SourcePaths)
	in.TestPaths = dedupTrimWriteWorkflowRunStrings(in.TestPaths)
	return in
}

func writeFinalBatchSummaries(run WriteWorkflowRun) []WriteFinalBatchSummary {
	out := make([]WriteFinalBatchSummary, 0, len(run.Batches))
	for _, batch := range run.Batches {
		item := WriteFinalBatchSummary{
			ID:                strings.TrimSpace(batch.ID),
			Status:            batch.Status,
			PlanID:            strings.TrimSpace(batch.PlanID),
			ApplyRef:          strings.TrimSpace(batch.ApplyRef),
			VerifyRef:         strings.TrimSpace(batch.VerifyRef),
			ActiveSliceID:     strings.TrimSpace(batch.ActiveSliceID),
			ActiveSliceStatus: batchActiveSliceStatus(batch),
		}
		if batch.Completion != nil {
			completion := *batch.Completion
			item.Completion = &completion
		}
		if len(batch.Attempts) > 0 {
			attempt := batch.Attempts[len(batch.Attempts)-1]
			item.LatestAttemptKind = strings.TrimSpace(attempt.Kind)
			item.LatestAttemptStatus = strings.TrimSpace(attempt.Status)
			item.LatestReasonCode = strings.TrimSpace(attempt.ReasonCode)
		}
		out = append(out, item)
	}
	return out
}

func batchActiveSliceStatus(batch WriteWorkflowBatch) ChangePlanSliceStatus {
	active := strings.TrimSpace(batch.ActiveSliceID)
	if active == "" {
		return ""
	}
	for _, slice := range batch.Slices {
		if strings.TrimSpace(slice.ID) == active {
			return slice.Status
		}
	}
	return ""
}

func writeFinalPlanSummary(plan *ChangePlan, prior []WriteContextPack) WriteFinalPlanSummary {
	out := WriteFinalPlanSummary{
		ID:               strings.TrimSpace(plan.ID),
		Status:           strings.TrimSpace(plan.Status),
		PlanFingerprint:  PlanFingerprint(plan),
		TargetPaths:      append([]string(nil), plan.TargetPaths...),
		AppliedPaths:     append([]string(nil), plan.AppliedPaths...),
		AppliedCommitSHA: strings.TrimSpace(plan.AppliedCommitSHA),
	}
	for _, path := range plan.TargetPaths {
		if writeFinalLooksLikeTestPath(path) {
			out.TestPaths = append(out.TestPaths, path)
		} else {
			out.SourcePaths = append(out.SourcePaths, path)
		}
	}
	if plan.Approval != nil {
		out.ApprovalAction = strings.TrimSpace(plan.Approval.Action)
		out.ApprovalRiskLevel = strings.TrimSpace(plan.Approval.RiskLevel)
		out.ApprovalReasonCode = strings.TrimSpace(plan.Approval.ReasonCode)
	}
	out.OwnerAnchors = OwnerAnchorViewFromChangePlan(plan, 12).Items
	out.OwnerAnchorGaps = writeFinalOwnerGaps(prior, plan)
	out.Localization = writeFinalPlanLocalizationReview(plan.LocalizationReview, out.OwnerAnchorGaps)
	return out
}

func writeFinalPatchSummary(effect *PatchEffectRecord) WriteFinalPatchSummary {
	if effect == nil {
		return WriteFinalPatchSummary{}
	}
	out := WriteFinalPatchSummary{
		PatchEffectID:   strings.TrimSpace(effect.RecordID),
		DiffFingerprint: strings.TrimSpace(effect.DiffFingerprint),
		DiffBytes:       effect.DiffBytes,
	}
	for _, file := range effect.Files {
		path := strings.TrimSpace(file.Path)
		if path == "" {
			path = strings.TrimSpace(file.OldPath)
		}
		if path != "" {
			out.ChangedFiles = append(out.ChangedFiles, path)
			if file.PathRole == SourcePathRoleTest || writeFinalLooksLikeTestPath(path) {
				out.TestFiles = append(out.TestFiles, path)
			} else {
				out.SourceFiles = append(out.SourceFiles, path)
			}
			out.LanguageFamilies = append(out.LanguageFamilies, VerificationLanguageFamiliesFromPath(path)...)
			out.LanguageFamilies = append(out.LanguageFamilies, VerificationLanguageFamiliesFromRunner(file.Language, "")...)
		}
		for _, event := range file.Events {
			if code := strings.TrimSpace(event.Code); code != "" {
				out.EffectEventCodes = append(out.EffectEventCodes, code)
			}
		}
	}
	return out
}

func writeFinalVerificationSummary(plan *ChangePlan, report *ChangeReport) WriteFinalVerificationSummary {
	if report == nil {
		return WriteFinalVerificationSummary{}
	}
	status := report.NormalizeVerificationStatus()
	passed, total := report.Score()
	failed := 0
	if total >= 0 && passed >= 0 {
		failed = total - passed
	}
	reportID := ""
	if planID := strings.TrimSpace(report.PlanID); planID != "" {
		reportID = planID + ".report.json"
	}
	out := WriteFinalVerificationSummary{
		ReportID:                   reportID,
		Status:                     status,
		Passed:                     status == VerificationStatusPassed,
		FailureKind:                report.FailureKind,
		FailureReasonCode:          strings.TrimSpace(report.FailureReasonCode),
		TestCount:                  total,
		PassedCount:                passed,
		FailedCount:                failed,
		CommandCount:               len(report.ExecutedCommands),
		RunnerFamilies:             VerificationLanguageFamiliesFromReport(report),
		NoTestsRunners:             append([]string(nil), report.NoTestsRunners...),
		FailureObservations:        CurrentReportFailureObservations(report),
		ProbeExecutionObservations: CurrentReportProbeExecutionObservations(report),
	}
	if report.WorktreeAudit != nil {
		out.WorktreeAuditStatus = report.WorktreeAudit.Status
		out.TrackedEffectCount = report.WorktreeAudit.TrackedEffectCount
		out.UntrackedEffectCount = report.WorktreeAudit.UntrackedEffectCount
		out.WorktreeEffects = append([]VerificationWorktreeEffect(nil), report.WorktreeAudit.Effects...)
	}
	if plan != nil && plan.ID != report.PlanID {
		plan = nil
	}
	for _, rec := range EffectiveVerificationConfidence(plan, report) {
		if code := strings.TrimSpace(rec.ReasonCode); code != "" {
			out.ConfidenceReasonCodes = append(out.ConfidenceReasonCodes, code)
		}
	}
	return out
}

func writeFinalPatchReviewSummary(review *PatchReviewRecord) WriteFinalPatchReviewSummary {
	if review == nil {
		return WriteFinalPatchReviewSummary{}
	}
	normalized := NormalizePatchReviewRecord(*review)
	coverage := SummarizePatchReviewCoverage(normalized)
	out := WriteFinalPatchReviewSummary{
		Status:        strings.TrimSpace(normalized.Status),
		Verdict:       coverage.Verdict,
		HardBlock:     normalized.HardBlock || coverage.HardBlock,
		ReasonCodes:   append([]string(nil), coverage.ReasonCodes...),
		BlockReason:   strings.TrimSpace(coverage.BlockReason),
		TotalFindings: coverage.TotalFindings,
	}
	for _, item := range coverage.ImpactKindCoverage {
		if item.Unverified > 0 || item.Unavailable > 0 || item.Unknown > 0 {
			out.UnverifiedKinds = append(out.UnverifiedKinds, item.Kind)
		}
	}
	return out
}

func writeFinalImpactSummary(analysis *ImpactAnalysisResult) WriteFinalImpactSummary {
	if analysis == nil {
		return WriteFinalImpactSummary{}
	}
	normalized := NormalizeImpactAnalysisResult(*analysis)
	out := WriteFinalImpactSummary{
		ResultID:            strings.TrimSpace(normalized.ResultID),
		ChangedSurfaceCount: len(normalized.ChangedSurfaces),
		VerificationTargets: len(normalized.VerificationTargets),
		CoverageCounts:      map[string]int{},
	}
	for _, target := range normalized.VerificationTargets {
		status := strings.TrimSpace(target.CoverageStatus)
		if status == "" {
			status = "unknown"
		}
		out.CoverageCounts[status]++
		if status != "verified" {
			out.UncoveredTargets = append(out.UncoveredTargets, target)
		}
	}
	if len(out.CoverageCounts) == 0 {
		out.CoverageCounts = nil
	}
	return out
}

func writeFinalSourceAuthoritySummary(plan *ChangePlan, prior []WriteContextPack) WriteFinalSourceAuthoritySummary {
	if plan == nil {
		return WriteFinalSourceAuthoritySummary{}
	}
	out := WriteFinalSourceAuthoritySummary{
		PlanID:          strings.TrimSpace(plan.ID),
		Localization:    writeFinalPlanLocalizationReview(plan.LocalizationReview, writeFinalOwnerGaps(prior, plan)),
		OwnerAnchors:    OwnerAnchorViewFromChangePlan(plan, 12).Items,
		OwnerAnchorGaps: writeFinalOwnerGaps(prior, plan),
	}
	for _, path := range writeFinalSourceAuthorityPlanPaths(plan) {
		if path == "" || SourcePathRoleIsAuxiliary(ClassifySourcePathRole(path)) {
			continue
		}
		out.SourcePaths = append(out.SourcePaths, path)
	}
	return normalizeWriteFinalSourceAuthoritySummary(out)
}

func writeFinalSourceAuthorityPlanPaths(plan *ChangePlan) []string {
	if plan == nil {
		return nil
	}
	var out []string
	add := func(raw string) {
		path := strings.TrimSpace(filepath.ToSlash(raw))
		path = strings.TrimPrefix(path, "./")
		if path == "" {
			return
		}
		out = append(out, path)
	}
	for _, path := range plan.TargetPaths {
		add(path)
	}
	for _, path := range plan.AppliedPaths {
		add(path)
	}
	for _, change := range plan.Changes {
		add(change.Path)
		add(change.NewPath)
	}
	return dedupTrimWriteWorkflowRunStrings(out)
}

func normalizeWriteFinalSourceAuthoritySummary(in WriteFinalSourceAuthoritySummary) WriteFinalSourceAuthoritySummary {
	in.PlanID = strings.TrimSpace(in.PlanID)
	in.SourcePaths = dedupTrimWriteWorkflowRunStrings(in.SourcePaths)
	in.OwnerAnchorGaps = normalizeWriteFinalOwnerGaps(in.OwnerAnchorGaps)
	in.Localization = writeFinalPlanLocalizationReview(in.Localization, in.OwnerAnchorGaps)
	in.OwnerAnchors = NormalizeOwnerAnchorView(OwnerAnchorView{Items: in.OwnerAnchors}, 12).Items
	if in.PlanID == "" &&
		len(in.SourcePaths) == 0 &&
		in.Localization == nil &&
		len(in.OwnerAnchors) == 0 &&
		len(in.OwnerAnchorGaps) == 0 {
		return WriteFinalSourceAuthoritySummary{}
	}
	return in
}

func writeFinalHandoffSummary(packs []WriteContextPack, limit int) WriteFinalHandoffSummary {
	var merged WriteContextPack
	for _, pack := range packs {
		merged.Items = append(merged.Items, NormalizeWriteContextPack(pack).Items...)
	}
	merged = NormalizeWriteContextPack(merged)
	view := merged.View(WriteConsumerController, limit)
	out := WriteFinalHandoffSummary{
		TotalItems:   len(merged.Items),
		OwnerAnchors: OwnerAnchorViewFromWriteContextPack(merged, WriteConsumerController, "", "", 12).Items,
	}
	for _, item := range view.Items {
		out.TopItems = append(out.TopItems, WriteFinalHandoffItem{
			Priority:    item.Priority,
			Kind:        strings.TrimSpace(item.Kind),
			SourceStage: strings.TrimSpace(item.SourceStage),
			SourceID:    strings.TrimSpace(item.SourceID),
			Fingerprint: strings.TrimSpace(item.Fingerprint),
			EvidenceRef: writeFinalEvidenceRefID(item.EvidenceRef),
		})
	}
	return out
}

func normalizeWriteFinalLoopSummaryPtr(in *WriteFinalLoopSummary) *WriteFinalLoopSummary {
	if in == nil {
		return nil
	}
	out := *in
	out.RunID = strings.TrimSpace(out.RunID)
	out.Status = strings.TrimSpace(out.Status)
	out.ActiveUnitID = strings.TrimSpace(out.ActiveUnitID)
	out.LastEventKind = strings.TrimSpace(out.LastEventKind)
	out.LastReasonCode = strings.TrimSpace(out.LastReasonCode)
	out.EventRefs = dedupTrimWriteWorkflowRunStrings(out.EventRefs)
	out.RuntimeUnits = normalizeWriteFinalRuntimeUnits(out.RuntimeUnits)
	out.Truth = normalizeWriteFinalTruthLedger(out.Truth)
	out.Proof = normalizeWriteFinalAuthoritySummary(out.Proof)
	out.Localization = normalizeWriteFinalAuthoritySummary(out.Localization)
	out.Permission = normalizeWriteFinalAuthoritySummary(out.Permission)
	if out.RunID == "" &&
		out.Status == "" &&
		out.ActiveUnitID == "" &&
		out.EventCount == 0 &&
		out.LastEventKind == "" &&
		out.LastReasonCode == "" &&
		len(out.EventRefs) == 0 &&
		len(out.RuntimeUnits) == 0 &&
		out.Truth.State == "" &&
		out.Proof.State == "" &&
		out.Localization.State == "" &&
		out.Permission.State == "" {
		return nil
	}
	return &out
}

func normalizeWriteFinalRuntimeUnits(in []WriteFinalRuntimeUnitSummary) []WriteFinalRuntimeUnitSummary {
	out := make([]WriteFinalRuntimeUnitSummary, 0, len(in))
	seen := map[string]bool{}
	for _, unit := range in {
		unit.UnitID = strings.TrimSpace(unit.UnitID)
		unit.Status = strings.TrimSpace(unit.Status)
		unit.ReasonCode = strings.TrimSpace(unit.ReasonCode)
		unit.Truth = normalizeWriteFinalTruthLedger(unit.Truth)
		if unit.UnitID == "" && unit.Status == "" && unit.ReasonCode == "" && unit.Truth.State == "" {
			continue
		}
		key := unit.UnitID + "|" + unit.Status + "|" + unit.ReasonCode + "|" + string(unit.Truth.State) + "|" + unit.Truth.ReasonCode
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, unit)
	}
	return out
}

func normalizeWriteFinalTruthLedger(in TruthLedger) TruthLedger {
	out := NormalizeTruthLedger(in)
	if out.State == TruthLedgerUnknown {
		return TruthLedger{}
	}
	return out
}

func normalizeWriteFinalAuthoritySummary(in WriteFinalAuthoritySummary) WriteFinalAuthoritySummary {
	in.State = strings.TrimSpace(in.State)
	in.ReasonCode = strings.TrimSpace(in.ReasonCode)
	in.RecommendedAction = strings.TrimSpace(in.RecommendedAction)
	in.Source = strings.TrimSpace(in.Source)
	in.SourcePaths = dedupTrimWriteWorkflowRunStrings(in.SourcePaths)
	in.OwnerSupportedPaths = dedupTrimWriteWorkflowRunStrings(in.OwnerSupportedPaths)
	in.OwnerMissingPaths = dedupTrimWriteWorkflowRunStrings(in.OwnerMissingPaths)
	if in.State == "" &&
		in.ReasonCode == "" &&
		in.RecommendedAction == "" &&
		in.Source == "" &&
		!in.RequiresUser &&
		len(in.SourcePaths) == 0 &&
		len(in.OwnerSupportedPaths) == 0 &&
		len(in.OwnerMissingPaths) == 0 {
		return WriteFinalAuthoritySummary{}
	}
	return in
}

func normalizeWriteFinalReasoningGraphSummaryPtr(in *WriteFinalReasoningGraphSummary) *WriteFinalReasoningGraphSummary {
	if in == nil {
		return nil
	}
	out := *in
	out.GraphID = strings.TrimSpace(out.GraphID)
	out.LastEventKind = strings.TrimSpace(out.LastEventKind)
	out.LastReasonCode = strings.TrimSpace(out.LastReasonCode)
	out.EventRefs = dedupTrimWriteWorkflowRunStrings(out.EventRefs)
	if out.EventCount < 0 {
		out.EventCount = 0
	}
	if out.WorkflowEventCount < 0 {
		out.WorkflowEventCount = 0
	}
	if out.ToolEventCount < 0 {
		out.ToolEventCount = 0
	}
	if out.RepairEventCount < 0 {
		out.RepairEventCount = 0
	}
	if out.LLMEventCount < 0 {
		out.LLMEventCount = 0
	}
	if out.NodeCount < 0 {
		out.NodeCount = 0
	}
	if out.GraphID == "" &&
		out.EventCount == 0 &&
		out.LastEventKind == "" &&
		out.LastReasonCode == "" &&
		len(out.EventRefs) == 0 &&
		out.WorkflowEventCount == 0 &&
		out.ToolEventCount == 0 &&
		out.RepairEventCount == 0 &&
		out.LLMEventCount == 0 &&
		out.NodeCount == 0 {
		return nil
	}
	return &out
}

func writeFinalResidualRisks(report WriteFinalReport) []WriteFinalResidualRisk {
	var risks []WriteFinalResidualRisk
	add := func(code, source, severity, detail string) {
		code = strings.TrimSpace(code)
		if code == "" {
			return
		}
		risks = append(risks, WriteFinalResidualRisk{
			Code:     code,
			Source:   strings.TrimSpace(source),
			Severity: strings.TrimSpace(severity),
			Detail:   strings.TrimSpace(detail),
		})
	}
	if report.Completion != nil && report.Completion.Verdict != WriteWorkflowCompletionVerified {
		add(string(report.Completion.Verdict), "workflow_completion", "warning", report.Completion.ReasonCode)
	}
	if report.RunStatus != "" && report.RunStatus != WriteWorkflowRunComplete && report.RunStatus != WriteWorkflowRunBlocked {
		add("workflow_nonterminal", "workflow_run", "warning", string(report.RunStatus))
	}
	if report.Verification.Status == VerificationStatusUnavailable {
		add("verification_unavailable", "change_report", "warning", report.Verification.FailureReasonCode)
	} else if report.Verification.Status == VerificationStatusFailed {
		add("verification_failed", "change_report", "error", string(report.Verification.FailureKind))
	}
	switch report.Verification.WorktreeAuditStatus {
	case VerificationWorktreeAuditTrackedDrift:
		add("verification_worktree_tracked_drift", "worktree_audit", "error",
			strings.Join(writeFinalWorktreeRefusedEffectPaths(report.Verification.WorktreeEffects), ","))
		if disclosed := writeFinalWorktreeDisclosedEffects(report.Verification.WorktreeEffects); len(disclosed) > 0 {
			add(VerificationTrackedSideEffectDisclosedReason, "worktree_audit", "warning", strings.Join(disclosed, ","))
		}
	case VerificationWorktreeAuditTrackedDriftDisclosed:
		add(VerificationTrackedSideEffectDisclosedReason, "worktree_audit", "warning",
			strings.Join(writeFinalWorktreeDisclosedEffects(report.Verification.WorktreeEffects), ","))
	case VerificationWorktreeAuditUnavailable:
		add("verification_worktree_audit_unavailable", "worktree_audit", "warning", "post-run worktree cleanliness not proven")
	}
	// The untracked lane is a residual risk independent of the tracked
	// lane's disposition (shared types predicate): untracked-only, disclosed
	// and refused runs all name the outputs verification left behind.
	if untracked := VerificationWorktreeUntrackedRetainedPaths(report.Verification.WorktreeEffects, 0); len(untracked) > 0 {
		add("verification_worktree_untracked_side_effects", "worktree_audit", "warning", strings.Join(untracked, ","))
	}
	switch report.ProofLedger.State {
	case VerificationProofLedgerFailed:
		add("verification_proof_failed", "verification_proof_ledger", "error", strings.Join(report.ProofLedger.ReasonCodes, ","))
	case VerificationProofLedgerUnavailable:
		add("verification_proof_unavailable", "verification_proof_ledger", "warning", strings.Join(report.ProofLedger.ReasonCodes, ","))
	case VerificationProofLedgerLowConfidence:
		add("verification_proof_low_confidence", "verification_proof_ledger", "warning", strings.Join(report.ProofLedger.ReasonCodes, ","))
	case VerificationProofLedgerUnknown:
		switch report.Proof.Status {
		case VerificationProofFailed:
			add("verification_proof_failed", "verification_proof", "error", strings.Join(report.Proof.ReasonCodes, ","))
		case VerificationProofUnavailable:
			add("verification_proof_unavailable", "verification_proof", "warning", strings.Join(report.Proof.ReasonCodes, ","))
		case VerificationProofWeak:
			add("verification_proof_weak", "verification_proof", "warning", strings.Join(report.Proof.ReasonCodes, ","))
		}
	}
	if report.PatchReview.HardBlock {
		add("patch_review_hard_block", "patch_review", "error", report.PatchReview.BlockReason)
	}
	if report.PatchReview.Verdict == PatchReviewCoverageVerdictUnverified {
		add("patch_review_semantic_unverified", "patch_review", "warning", strings.Join(report.PatchReview.UnverifiedKinds, ","))
	}
	if report.Plan.Localization != nil {
		localization := NormalizeSourceLocalizationReview(*report.Plan.Localization)
		switch localization.Status {
		case SourceLocalizationMissing:
			add("source_localization_missing", "source_localization", "warning", strings.Join(localization.MissingPaths, ","))
		case SourceLocalizationWeak:
			add("source_localization_weak", "source_localization", "warning", strings.Join(localization.ReasonCodes, ","))
		}
	}
	if len(report.Plan.OwnerAnchorGaps) > 0 {
		add("source_owner_anchor_missing", "source_localization", "warning", strings.Join(writeFinalOwnerGapPaths(report.Plan.OwnerAnchorGaps), ","))
	}
	for status, count := range report.Impact.CoverageCounts {
		if count <= 0 || status == "verified" {
			continue
		}
		add("impact_"+status, "impact_analysis", "warning", fmt.Sprintf("%d target(s)", count))
	}
	return risks
}

func writeFinalNormalizeRisks(in []WriteFinalResidualRisk) []WriteFinalResidualRisk {
	seen := map[string]int{}
	var out []WriteFinalResidualRisk
	for _, risk := range in {
		risk.Code = strings.TrimSpace(risk.Code)
		risk.Source = strings.TrimSpace(risk.Source)
		risk.Severity = strings.TrimSpace(risk.Severity)
		risk.Detail = strings.TrimSpace(risk.Detail)
		if risk.Code == "" {
			continue
		}
		key := risk.Code + "|" + risk.Source + "|" + risk.Detail
		if idx, ok := seen[key]; ok {
			if out[idx].Severity == "" {
				out[idx].Severity = risk.Severity
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, risk)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Severity != out[j].Severity {
			return writeFinalSeverityRank(out[i].Severity) < writeFinalSeverityRank(out[j].Severity)
		}
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Code < out[j].Code
	})
	return out
}

func writeFinalOwnerGaps(prior []WriteContextPack, plan *ChangePlan) []WriteFinalOwnerGap {
	paths := WritePlanSourcePathsWithoutOwnerAnchor(prior, plan)
	if len(paths) == 0 {
		return nil
	}
	out := make([]WriteFinalOwnerGap, 0, len(paths))
	for _, path := range paths {
		out = append(out, WriteFinalOwnerGap{
			Path:             path,
			ReasonCode:       "plan_source_path_without_owner_anchor",
			RequiredEvidence: localizationRequirementRequiredOwnerEvidence,
			Source:           "prior_context",
		})
	}
	return normalizeWriteFinalOwnerGaps(out)
}

func writeFinalPlanLocalizationReview(review *SourceLocalizationReview, gaps []WriteFinalOwnerGap) *SourceLocalizationReview {
	out := CloneSourceLocalizationReviewPtr(review)
	gaps = normalizeWriteFinalOwnerGaps(gaps)
	if len(gaps) == 0 {
		return out
	}
	if out == nil {
		out = &SourceLocalizationReview{
			Source:      "write_final_owner_authority",
			ReasonCodes: []string{"plan_source_path_without_owner_anchor"},
		}
	}
	for _, gap := range gaps {
		out.SourcePaths = append(out.SourcePaths, gap.Path)
		out.MissingPaths = append(out.MissingPaths, gap.Path)
		out.OwnerMissingPaths = append(out.OwnerMissingPaths, gap.Path)
		if gap.ReasonCode != "" {
			out.ReasonCodes = append(out.ReasonCodes, gap.ReasonCode)
		}
	}
	normalized := NormalizeSourceLocalizationReview(*out)
	if len(normalized.OwnerMissingPaths) > 0 && normalized.Status == SourceLocalizationSupported {
		normalized.Status = SourceLocalizationWeak
	}
	return CloneSourceLocalizationReviewPtr(&normalized)
}

func normalizeWriteFinalOwnerGaps(in []WriteFinalOwnerGap) []WriteFinalOwnerGap {
	seen := map[string]int{}
	var out []WriteFinalOwnerGap
	for _, gap := range in {
		gap.Path = strings.TrimSpace(filepath.ToSlash(gap.Path))
		gap.ReasonCode = strings.TrimSpace(gap.ReasonCode)
		gap.RequiredEvidence = strings.TrimSpace(gap.RequiredEvidence)
		gap.Source = strings.TrimSpace(gap.Source)
		if gap.Path == "" {
			continue
		}
		if gap.ReasonCode == "" {
			gap.ReasonCode = "plan_source_path_without_owner_anchor"
		}
		if gap.RequiredEvidence == "" {
			gap.RequiredEvidence = localizationRequirementRequiredOwnerEvidence
		}
		if gap.Source == "" {
			gap.Source = "prior_context"
		}
		key := gap.Path + "|" + gap.ReasonCode + "|" + gap.Source
		if idx, ok := seen[key]; ok {
			if out[idx].RequiredEvidence == "" {
				out[idx].RequiredEvidence = gap.RequiredEvidence
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, gap)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].ReasonCode != out[j].ReasonCode {
			return out[i].ReasonCode < out[j].ReasonCode
		}
		return out[i].Source < out[j].Source
	})
	return out
}

func writeFinalOwnerGapPaths(gaps []WriteFinalOwnerGap) []string {
	var paths []string
	for _, gap := range normalizeWriteFinalOwnerGaps(gaps) {
		paths = append(paths, gap.Path)
	}
	return paths
}

func writeFinalSeverityRank(severity string) int {
	switch strings.TrimSpace(severity) {
	case "error":
		return 0
	case "warning":
		return 1
	case "info":
		return 2
	default:
		return 3
	}
}

func writeFinalBoundedImpactTargets(in []ImpactVerificationTarget, limit int) []ImpactVerificationTarget {
	if limit <= 0 || len(in) <= limit {
		return in
	}
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].Priority != in[j].Priority {
			return in[i].Priority < in[j].Priority
		}
		if in[i].Kind != in[j].Kind {
			return in[i].Kind < in[j].Kind
		}
		return in[i].Path < in[j].Path
	})
	return append([]ImpactVerificationTarget(nil), in[:limit]...)
}

func writeFinalEvidenceRefID(ref *WriteExplorationEvidenceRef) string {
	if ref == nil {
		return ""
	}
	for _, value := range []string{ref.ID, ref.Source, ref.OwnerSymbol, ref.Subject, ref.AnchorSymbol} {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func writeFinalLooksLikeTestPath(path string) bool {
	path = strings.ToLower(strings.TrimSpace(filepath.ToSlash(path)))
	if path == "" {
		return false
	}
	parts := strings.Split(path, "/")
	base := parts[len(parts)-1]
	for _, part := range parts {
		switch part {
		case "test", "tests", "testing", "__tests__", "spec", "specs":
			return true
		}
	}
	return strings.HasPrefix(base, "test_") ||
		strings.Contains(base, "_test.") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.")
}

// writeFinalWorktreeDisclosedEffects renders "path=class" for disclosed
// tracked rows (V5-2); the paths are not part of the delivery commit. A
// lockfile row whose fixed point is UNPROVEN carries the single-sourced
// plain-words phrase (comma-free, so the joined detail stays parseable).
func writeFinalWorktreeDisclosedEffects(effects []VerificationWorktreeEffect) []string {
	var out []string
	for _, effect := range effects {
		if effect.Disposition != VerificationWorktreeEffectDisclosed {
			continue
		}
		row := effect.Path + "=" + string(effect.DriftClass)
		if phrase := VerificationLockfileFixedPointDisclosure(effect.LockfileFixedPoint, false); phrase != "" {
			row += " [" + phrase + "]"
		}
		out = append(out, row)
	}
	return out
}

// writeFinalWorktreeRefusedEffectPaths lists the tracked rows the gate
// refused (rows without a disposition are legacy refused rows); disclosed
// rows never appear in the error risk.
func writeFinalWorktreeRefusedEffectPaths(effects []VerificationWorktreeEffect) []string {
	var out []string
	for _, effect := range effects {
		if effect.Kind != VerificationWorktreeEffectTrackedChanged || effect.Disposition == VerificationWorktreeEffectDisclosed {
			continue
		}
		if path := strings.TrimSpace(effect.Path); path != "" {
			out = append(out, path)
		}
	}
	return out
}
