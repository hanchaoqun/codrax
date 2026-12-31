package types

import (
	"strings"
	"time"
)

// WriteWorkflowRun is the outer write-controller persistence envelope. Batch 3
// introduces the schema so priority context packs have a durable home; Batch 4
// adds the store and controller that write this object.
type WriteWorkflowRun struct {
	RunID  string                 `json:"run_id"`
	Goal   string                 `json:"goal,omitempty"`
	Status WriteWorkflowRunStatus `json:"status,omitempty"`
	// Identity is the WFID-1 repo/task identity quintuple minted at seed time
	// (canonical repo root / repo fingerprint / base HEAD SHA / base branch /
	// goal hash). Auto-resume requires an exact match via
	// MatchWriteWorkflowRepoIdentity; legacy files decode to nil and never
	// auto-resume.
	Identity *WriteWorkflowRepoIdentity `json:"repo_identity,omitempty"`
	// ResumeAuthorization is the one-shot explicit-resume token stamped by
	// /workflow resume and consumed (cleared, identity re-stamped) by the
	// next loadOrSeedWriteWorkflowRun. Only
	// WriteWorkflowResumeAuthorizationExplicit is a valid value.
	ResumeAuthorization string `json:"resume_authorization,omitempty"`
	// ResumeAuthorizedRepoRoot binds the one-shot token to the canonical repo
	// root of the context that minted it (/workflow resume). Consumption via
	// WriteWorkflowRunExplicitResumeAuthorizationValid requires the current
	// context's canonical root to be string-equal; a token can never be spent
	// in a different repo context than the one the user authorized it in.
	// Canonicalisation happens at the stamp/consume sites (the read-run
	// single-point canonicaliser); this package only stores and compares.
	ResumeAuthorizedRepoRoot string                   `json:"resume_authorized_repo_root,omitempty"`
	ResumeAuthorizedAt       time.Time                `json:"resume_authorized_at,omitempty"`
	Completion               *WriteWorkflowCompletion `json:"completion,omitempty"`
	// PersistenceDegraded records that at least one durable persist attempt for
	// this run did not land — either no run store was wired
	// (WriteWorkflowPersistenceDegradedNoStore) or a Save call returned an
	// error (WriteWorkflowPersistenceDegradedSaveFailed). It is a precise
	// signal (bool + typed reason) that the on-disk workflow record may lag the
	// actual controller execution; the applied commit pinned in the main repo
	// (refs/codrax/applied/<id>) remains the independent durable channel, which
	// is why a degraded persist is disclosed rather than treated as a hard
	// block (§29.213 排期件4, ruling level medium). Sticky for the run's
	// lifetime: once a checkpoint is missed the durable history has a gap, so
	// the flag is never auto-cleared and rides forward to be flushed on the
	// next successful Save.
	PersistenceDegraded       bool                    `json:"persistence_degraded,omitempty"`
	PersistenceDegradedReason string                  `json:"persistence_degraded_reason,omitempty"`
	ActiveBatchID             string                  `json:"active_batch_id,omitempty"`
	CreatedAt                 time.Time               `json:"created_at,omitempty"`
	UpdatedAt                 time.Time               `json:"updated_at,omitempty"`
	Batches                   []WriteWorkflowBatch    `json:"batches,omitempty"`
	Edges                     []WriteWorkflowEdge     `json:"edges,omitempty"`
	ContextPacks              []WriteContextPack      `json:"context_packs,omitempty"`
	Budget                    WriteWorkflowBudget     `json:"budget,omitempty"`
	ProgressLedger            []WriteWorkflowProgress `json:"progress_ledger,omitempty"`
	// ApprovalRecords is the run's append-only approval decision ledger
	// (PIB-W W-2): every WriteApprovalRecord stamp (auto / manual /
	// denied / stale, orchestrator gate or /approve) is appended here in
	// decision order. plan.Approval stays the single "governing record
	// for this apply" slot; this ledger answers the post-hoc audit
	// question "which decisions did this run go through and why" that a
	// re-stamped single slot cannot.
	ApprovalRecords []WriteApprovalRecord `json:"approval_records,omitempty"`
	// BehaviorContractTombstones is the run's monotonic contract-retirement
	// ledger (§40.46) as of the last persist: every id any generation of this
	// run retired, with its typed reason and evidence. It is merged (never
	// replaced) into MutableState when the run is installed, so a resumed
	// process cannot reinstate a retired id.
	BehaviorContractTombstones []WriteBehaviorContractTombstone `json:"behavior_contract_tombstones,omitempty"`
	// NativeTestRegistrations is the controller-owned durable admission ledger;
	// neither an imported plan nor a past test result can author it.
	NativeTestRegistrations []NativeTestRegistrationRecord `json:"native_test_registrations,omitempty"`
	// Unlike verification attempts, planning probes have no winning report.
	PlannerCallerCounts []CallerProcessCount `json:"planner_caller_counts,omitempty"`
}

type WriteWorkflowRunStatus string

const (
	WriteWorkflowRunPlanned    WriteWorkflowRunStatus = "planned"
	WriteWorkflowRunInProgress WriteWorkflowRunStatus = "in_progress"
	WriteWorkflowRunComplete   WriteWorkflowRunStatus = "complete"
	WriteWorkflowRunBlocked    WriteWorkflowRunStatus = "blocked"
)

// Typed reason codes for WriteWorkflowRun.PersistenceDegradedReason. These are
// the only values the persistence layer stamps; consumers match them exactly
// (precise signal), never a substring of a prose message.
const (
	// WriteWorkflowPersistenceDegradedNoStore means no run store was wired, so
	// the run only ever existed in memory (no durable checkpoint is possible).
	WriteWorkflowPersistenceDegradedNoStore = "no_durable_store"
	// WriteWorkflowPersistenceDegradedSaveFailed means a store was present but a
	// Save call returned an error, so the durable record fell behind execution.
	WriteWorkflowPersistenceDegradedSaveFailed = "save_failed"
	// The execution still happened, but its complete report was not retained.
	WriteWorkflowPersistenceDegradedReportSnapshot = "report_snapshot_unavailable"
	// WriteWorkflowPersistenceDegradedUnspecified is the generic fallback reason.
	// The persistence stamp sites pair the flag with a typed reason above,
	// so this never arises on the live path; it only
	// backfills a normalization-time asymmetry where a hand-crafted or legacy run
	// carries PersistenceDegraded=true with an empty reason (§29.213 PERSIST-1
	// FIX-3), keeping the flag+reason pair symmetric in both directions.
	WriteWorkflowPersistenceDegradedUnspecified = "persistence_degraded"
)

type WriteWorkflowBatchStatus string

const (
	WriteWorkflowBatchNeedsExploration WriteWorkflowBatchStatus = "needs_exploration"
	WriteWorkflowBatchReadyToPlan      WriteWorkflowBatchStatus = "ready_to_plan"
	WriteWorkflowBatchPlanned          WriteWorkflowBatchStatus = "planned"
	WriteWorkflowBatchPendingApproval  WriteWorkflowBatchStatus = "pending_approval"
	WriteWorkflowBatchApplying         WriteWorkflowBatchStatus = "applying"
	WriteWorkflowBatchVerifying        WriteWorkflowBatchStatus = "verifying"
	WriteWorkflowBatchComplete         WriteWorkflowBatchStatus = "complete"
	WriteWorkflowBatchBlocked          WriteWorkflowBatchStatus = "blocked"
)

// WriteWorkflowBatchExecutionMode is controller-owned routing authority for a
// durable batch. Empty means the ordinary change-capable workflow. Verify-only
// is minted only by deterministic controller code after an already-applied
// patch needs another observation; model-authored batch prose must never
// upgrade it back into a change-planning lane.
type WriteWorkflowBatchExecutionMode string

const (
	WriteWorkflowBatchExecutionVerifyOnly WriteWorkflowBatchExecutionMode = "verify_only"
)

type WriteWorkflowCompletionVerdict string

const (
	WriteWorkflowCompletionVerified       WriteWorkflowCompletionVerdict = "verified"
	WriteWorkflowCompletionUnverified     WriteWorkflowCompletionVerdict = "unverified"
	WriteWorkflowCompletionAcceptedFailed WriteWorkflowCompletionVerdict = "accepted_failed"
)

// WriteWorkflowCompletion is the typed terminal verdict for a completed run or
// batch. Status="complete" means the controller has converged; Completion says
// whether that convergence was locally verified, unverified because the
// environment/test surface was unavailable, or explicitly accepted despite a
// failed verification. Consumers must read this field instead of inferring from
// prose or progress-ledger text.
type WriteWorkflowCompletion struct {
	Verdict    WriteWorkflowCompletionVerdict `json:"verdict,omitempty"`
	ReasonCode string                         `json:"reason_code,omitempty"`
	Source     string                         `json:"source,omitempty"`
	At         time.Time                      `json:"at,omitempty"`
}

type WriteWorkflowEdgeKind string

const (
	WriteWorkflowEdgeSeed     WriteWorkflowEdgeKind = "seed"
	WriteWorkflowEdgeExplore  WriteWorkflowEdgeKind = "explore"
	WriteWorkflowEdgePlan     WriteWorkflowEdgeKind = "plan"
	WriteWorkflowEdgeApply    WriteWorkflowEdgeKind = "apply"
	WriteWorkflowEdgeVerify   WriteWorkflowEdgeKind = "verify"
	WriteWorkflowEdgeSplit    WriteWorkflowEdgeKind = "split"
	WriteWorkflowEdgeFollowup WriteWorkflowEdgeKind = "followup"
	WriteWorkflowEdgeBlocked  WriteWorkflowEdgeKind = "blocked"
)

type WriteWorkflowSlice struct {
	ID              string                   `json:"id"`
	Status          ChangePlanSliceStatus    `json:"status,omitempty"`
	PlanID          string                   `json:"plan_id,omitempty"`
	ChangeIndexes   []int                    `json:"change_indexes,omitempty"`
	Paths           []string                 `json:"paths,omitempty"`
	DependsOnSlices []string                 `json:"depends_on_slices,omitempty"`
	ApplyRef        string                   `json:"apply_ref,omitempty"`
	ObserveRef      string                   `json:"observe_ref,omitempty"`
	VerifyRef       string                   `json:"verify_ref,omitempty"`
	ApprovalRef     string                   `json:"approval_ref,omitempty"`
	Checkpoint      *WriteWorkflowCheckpoint `json:"checkpoint,omitempty"`
	Restore         *WriteWorkflowRestore    `json:"restore,omitempty"`
	ContextPackIDs  []string                 `json:"context_pack_ids,omitempty"`
	Completion      *WriteWorkflowCompletion `json:"completion,omitempty"`
	Attempts        []WriteWorkflowAttempt   `json:"attempts,omitempty"`
	CreatedAt       time.Time                `json:"created_at,omitempty"`
	UpdatedAt       time.Time                `json:"updated_at,omitempty"`
}

// WriteWorkflowCheckpoint is durable slice-level restore metadata. It records
// the worktree commit/ref produced by an apply step so future rewind/fork
// flows can preserve verified slices without inferring state from prose or
// transient logs.
type WriteWorkflowCheckpoint struct {
	Ref          string    `json:"ref,omitempty"`
	CommitSHA    string    `json:"commit_sha,omitempty"`
	WorktreePath string    `json:"worktree_path,omitempty"`
	Source       string    `json:"source,omitempty"`
	ReasonCode   string    `json:"reason_code,omitempty"`
	At           time.Time `json:"at,omitempty"`
}

// WriteWorkflowRestore records that a slice resumed from a known checkpoint.
// It is metadata only; the actual reset/fork operation remains owned by the
// deterministic worktree/effect executor.
type WriteWorkflowRestore struct {
	CheckpointRef string    `json:"checkpoint_ref,omitempty"`
	CommitSHA     string    `json:"commit_sha,omitempty"`
	WorktreePath  string    `json:"worktree_path,omitempty"`
	Source        string    `json:"source,omitempty"`
	ReasonCode    string    `json:"reason_code,omitempty"`
	At            time.Time `json:"at,omitempty"`
}

type WriteWorkflowSliceEventKind string

const (
	WriteWorkflowSliceEventPlanned          WriteWorkflowSliceEventKind = "slice_planned"
	WriteWorkflowSliceEventApplyStarted     WriteWorkflowSliceEventKind = "slice_apply_started"
	WriteWorkflowSliceEventApplyCompleted   WriteWorkflowSliceEventKind = "slice_apply_completed"
	WriteWorkflowSliceEventObserveStarted   WriteWorkflowSliceEventKind = "slice_observe_started"
	WriteWorkflowSliceEventObserveCompleted WriteWorkflowSliceEventKind = "slice_observe_completed"
	WriteWorkflowSliceEventVerified         WriteWorkflowSliceEventKind = "slice_verified"
	WriteWorkflowSliceEventUnverified       WriteWorkflowSliceEventKind = "slice_unverified"
	WriteWorkflowSliceEventFailed           WriteWorkflowSliceEventKind = "slice_failed"
	WriteWorkflowSliceEventRestored         WriteWorkflowSliceEventKind = "slice_restored"
	WriteWorkflowSliceEventReplanRequested  WriteWorkflowSliceEventKind = "slice_replan_requested"
	WriteWorkflowSliceEventBlocked          WriteWorkflowSliceEventKind = "slice_blocked"
)

type WriteWorkflowSliceEvent struct {
	SliceID     string                      `json:"slice_id,omitempty"`
	Event       WriteWorkflowSliceEventKind `json:"event,omitempty"`
	Status      ChangePlanSliceStatus       `json:"status,omitempty"`
	ReasonCode  string                      `json:"reason_code,omitempty"`
	PlanID      string                      `json:"plan_id,omitempty"`
	ReportID    string                      `json:"report_id,omitempty"`
	ArtifactRef string                      `json:"artifact_ref,omitempty"`
	SurfaceRef  string                      `json:"surface_ref,omitempty"`
	At          time.Time                   `json:"at,omitempty"`
}

type WriteWorkflowBatch struct {
	ID              string                          `json:"id"`
	Goal            string                          `json:"goal,omitempty"`
	Purpose         string                          `json:"purpose,omitempty"`
	ExecutionMode   WriteWorkflowBatchExecutionMode `json:"execution_mode,omitempty"`
	ExpectedPaths   []string                        `json:"expected_paths,omitempty"`
	SuccessCriteria []string                        `json:"success_criteria,omitempty"`
	Status          WriteWorkflowBatchStatus        `json:"status,omitempty"`
	Completion      *WriteWorkflowCompletion        `json:"completion,omitempty"`
	DependsOn       []string                        `json:"depends_on,omitempty"`
	PlanID          string                          `json:"plan_id,omitempty"`
	PlanRef         string                          `json:"plan_ref,omitempty"`
	ApplyRef        string                          `json:"apply_ref,omitempty"`
	VerifyRef       string                          `json:"verify_ref,omitempty"`
	ApprovalRef     string                          `json:"approval_ref,omitempty"`
	ContextPackIDs  []string                        `json:"context_pack_ids,omitempty"`
	Attempts        []WriteWorkflowAttempt          `json:"attempts,omitempty"`
	Revisions       []WriteWorkflowRevision         `json:"revisions,omitempty"`
	ActiveSliceID   string                          `json:"active_slice_id,omitempty"`
	Slices          []WriteWorkflowSlice            `json:"slices,omitempty"`
	SliceEvents     []WriteWorkflowSliceEvent       `json:"slice_events,omitempty"`
	CreatedAt       time.Time                       `json:"created_at,omitempty"`
	UpdatedAt       time.Time                       `json:"updated_at,omitempty"`
}

// AppendWriteWorkflowApprovalRecord appends one approval decision to
// the run's append-only decision ledger (PIB-W W-2, ledger
// docs/design/pi_borrow_analysis_20260729.md §7.2). plan.Approval is a
// single overwritten slot — good enough for "what governs THIS apply"
// but useless for the post-hoc question "which decisions did this run
// go through and why". The run-level ledger keeps every stamp (auto /
// manual / denied / stale) in order, as values, so a later restamp
// cannot mutate history. Nil-safe no-op on nil run or record.
func AppendWriteWorkflowApprovalRecord(run *WriteWorkflowRun, record *WriteApprovalRecord) {
	if run == nil || record == nil {
		return
	}
	run.ApprovalRecords = append(run.ApprovalRecords, *record)
}

// WriteWorkflowRevision records one operator /revise decision on a
// pending-approval plan (PIB-W W-1, ledger
// docs/design/pi_borrow_analysis_20260729.md §7.2): the superseded plan
// is settled for audit while the batch returns to planning carrying the
// operator's verbatim feedback. ConsumedBy is the id of the plan minted
// by the replan that consumed this feedback — the batch's pending
// revision is the LAST entry whose ConsumedBy is empty (precise
// signal: a single string field comparison, no text parsing).
type WriteWorkflowRevision struct {
	PlanID      string    `json:"plan_id,omitempty"`
	Feedback    string    `json:"feedback,omitempty"`
	RequestedAt time.Time `json:"requested_at,omitempty"`
	ConsumedBy  string    `json:"consumed_by,omitempty"`
}

// WriteWorkflowBatchPendingRevision returns the batch's pending
// (not-yet-consumed) operator revision, or nil. Append-only history
// plus this accessor keeps "is there feedback waiting for the planner"
// a precise single-field signal.
func WriteWorkflowBatchPendingRevision(batch WriteWorkflowBatch) *WriteWorkflowRevision {
	for i := len(batch.Revisions) - 1; i >= 0; i-- {
		if strings.TrimSpace(batch.Revisions[i].ConsumedBy) == "" {
			rev := batch.Revisions[i]
			return &rev
		}
	}
	return nil
}

type WriteWorkflowAttempt struct {
	ID                  string                            `json:"id,omitempty"`
	Kind                string                            `json:"kind,omitempty"`
	Status              string                            `json:"status,omitempty"`
	ReasonCode          string                            `json:"reason_code,omitempty"`
	FailureReasonCode   string                            `json:"failure_reason_code,omitempty"`
	PlanID              string                            `json:"plan_id,omitempty"`
	ReportID            string                            `json:"report_id,omitempty"`
	ArtifactRef         string                            `json:"artifact_ref,omitempty"`
	SurfaceRef          string                            `json:"surface_ref,omitempty"`
	StartedAt           time.Time                         `json:"started_at,omitempty"`
	FinishedAt          time.Time                         `json:"finished_at,omitempty"`
	VerificationResults *WriteWorkflowVerificationResults `json:"verification_results,omitempty"`
}

type WriteWorkflowEdge struct {
	FromBatchID string                `json:"from_batch_id,omitempty"`
	ToBatchID   string                `json:"to_batch_id,omitempty"`
	Kind        WriteWorkflowEdgeKind `json:"kind"`
	ReasonCode  string                `json:"reason_code,omitempty"`
}

type WriteWorkflowBudget struct {
	MaxBatches            int `json:"max_batches,omitempty"`
	MaxExplorationRounds  int `json:"max_exploration_rounds,omitempty"`
	BatchesUsed           int `json:"batches_used,omitempty"`
	ExplorationRoundsUsed int `json:"exploration_rounds_used,omitempty"`
}

// WriteWorkflowBatchBudgetView separates retained roster size from recorded
// historical consumption. A pruned roster cannot refund an already-used slot.
type WriteWorkflowBatchBudgetView struct {
	RosterBatches int
	RecordedUsed  int
	Used          int
	Limit         int
}

func WriteWorkflowBatchBudget(run WriteWorkflowRun) WriteWorkflowBatchBudgetView {
	view := WriteWorkflowBatchBudgetView{RecordedUsed: max(0, run.Budget.BatchesUsed), Limit: max(0, run.Budget.MaxBatches)}
	ids := make(map[string]struct{}, len(run.Batches))
	for _, batch := range run.Batches {
		if id := strings.TrimSpace(batch.ID); id != "" {
			ids[id] = struct{}{}
		}
	}
	view.RosterBatches = len(ids)
	view.Used = max(view.RosterBatches, view.RecordedUsed)
	return view
}

type WriteWorkflowProgress struct {
	// FollowupBatchID is set only by the scheduler; BatchID is the issuer.
	FollowupBatchID string `json:"followup_batch_id,omitempty"`
	BatchID         string `json:"batch_id,omitempty"`
	Stage           string `json:"stage,omitempty"`
	Status          string `json:"status,omitempty"`
	ReasonCode      string `json:"reason_code,omitempty"`
	Message         string `json:"message,omitempty"`
	// AdvisoryMessage preserves a model explanation for audit, not default
	// completion display. It is never a result count or terminal authority.
	AdvisoryMessage string    `json:"advisory_message,omitempty"`
	FactKeys        []string  `json:"fact_keys,omitempty"`
	At              time.Time `json:"at,omitempty"`
}

func NormalizeWriteWorkflowRun(in WriteWorkflowRun) WriteWorkflowRun {
	in.RunID = trimWriteWorkflowRunText(in.RunID)
	in.Goal = trimWriteWorkflowRunText(in.Goal)
	in.Identity = NormalizeWriteWorkflowRepoIdentityPtr(in.Identity)
	in.ResumeAuthorization, in.ResumeAuthorizedRepoRoot, in.ResumeAuthorizedAt = normalizeWriteWorkflowResumeAuthorizationFields(in.ResumeAuthorization, in.ResumeAuthorizedRepoRoot, in.ResumeAuthorizedAt)
	in.ActiveBatchID = trimWriteWorkflowRunText(in.ActiveBatchID)
	in.PersistenceDegradedReason = trimWriteWorkflowRunText(in.PersistenceDegradedReason)
	if !in.PersistenceDegraded {
		// Flag off ⇒ no orphan reason string.
		in.PersistenceDegradedReason = ""
	} else if in.PersistenceDegradedReason == "" {
		// Flag on ⇒ the pair must not lose its reason; backfill the generic
		// fallback so the disclosure surfaces a stable typed value even when a
		// hand-crafted or legacy run set the flag without a reason (§29.213
		// PERSIST-1 FIX-3, symmetric with the flag-off clear above).
		in.PersistenceDegradedReason = WriteWorkflowPersistenceDegradedUnspecified
	}
	in.Status = normalizeWriteWorkflowRunStatus(in.Status)
	in.Completion = normalizeWriteWorkflowCompletionPtr(in.Completion)
	if in.Status != WriteWorkflowRunComplete {
		in.Completion = nil
	}
	in.Batches = normalizeWriteWorkflowBatches(in.Batches)
	if in.Status == WriteWorkflowRunComplete && in.Completion == nil {
		in.Completion = inferWriteWorkflowRunCompletionFromBatches(in.Batches)
	}
	in.Edges = normalizeWriteWorkflowEdges(in.Edges)
	in.ContextPacks = normalizeWriteWorkflowContextPacks(in.ContextPacks)
	in.ProgressLedger = normalizeWriteWorkflowProgress(in.ProgressLedger)
	in.BehaviorContractTombstones = MergeWriteBehaviorContractTombstones(nil, in.BehaviorContractTombstones...)
	in.NativeTestRegistrations = append([]NativeTestRegistrationRecord(nil), in.NativeTestRegistrations...)
	in.PlannerCallerCounts = append([]CallerProcessCount(nil), in.PlannerCallerCounts...)
	if in.Budget.MaxBatches < 0 {
		in.Budget.MaxBatches = 0
	}
	if in.Budget.MaxExplorationRounds < 0 {
		in.Budget.MaxExplorationRounds = 0
	}
	if in.Budget.BatchesUsed < 0 {
		in.Budget.BatchesUsed = 0
	}
	if in.Budget.ExplorationRoundsUsed < 0 {
		in.Budget.ExplorationRoundsUsed = 0
	}
	return in
}

func CloneWriteWorkflowRun(in WriteWorkflowRun) WriteWorkflowRun {
	return NormalizeWriteWorkflowRun(in)
}

func normalizeWriteWorkflowRunStatus(in WriteWorkflowRunStatus) WriteWorkflowRunStatus {
	switch in {
	case WriteWorkflowRunPlanned, WriteWorkflowRunInProgress, WriteWorkflowRunComplete, WriteWorkflowRunBlocked:
		return in
	default:
		return ""
	}
}

func normalizeWriteWorkflowBatchStatus(in WriteWorkflowBatchStatus) WriteWorkflowBatchStatus {
	switch in {
	case WriteWorkflowBatchNeedsExploration, WriteWorkflowBatchReadyToPlan, WriteWorkflowBatchPlanned,
		WriteWorkflowBatchPendingApproval, WriteWorkflowBatchApplying, WriteWorkflowBatchVerifying,
		WriteWorkflowBatchComplete, WriteWorkflowBatchBlocked:
		return in
	default:
		return ""
	}
}

func NormalizeWriteWorkflowBatchExecutionMode(in WriteWorkflowBatchExecutionMode) WriteWorkflowBatchExecutionMode {
	switch in {
	case WriteWorkflowBatchExecutionVerifyOnly:
		return in
	default:
		return ""
	}
}

func normalizeWriteWorkflowCompletionPtr(in *WriteWorkflowCompletion) *WriteWorkflowCompletion {
	if in == nil {
		return nil
	}
	out := normalizeWriteWorkflowCompletion(*in)
	if out.Verdict == "" && out.ReasonCode == "" && out.Source == "" && out.At.IsZero() {
		return nil
	}
	return &out
}

func normalizeWriteWorkflowCompletion(in WriteWorkflowCompletion) WriteWorkflowCompletion {
	in.Verdict = normalizeWriteWorkflowCompletionVerdict(in.Verdict)
	in.ReasonCode = trimWriteWorkflowRunText(in.ReasonCode)
	in.Source = trimWriteWorkflowRunText(in.Source)
	if in.Verdict == "" && in.ReasonCode == "" && in.Source == "" && in.At.IsZero() {
		return WriteWorkflowCompletion{}
	}
	return in
}

func normalizeWriteWorkflowCompletionVerdict(in WriteWorkflowCompletionVerdict) WriteWorkflowCompletionVerdict {
	switch in {
	case WriteWorkflowCompletionVerified, WriteWorkflowCompletionUnverified, WriteWorkflowCompletionAcceptedFailed:
		return in
	default:
		return ""
	}
}

func normalizeWriteWorkflowEdgeKind(in WriteWorkflowEdgeKind) WriteWorkflowEdgeKind {
	switch in {
	case WriteWorkflowEdgeSeed, WriteWorkflowEdgeExplore, WriteWorkflowEdgePlan, WriteWorkflowEdgeApply,
		WriteWorkflowEdgeVerify, WriteWorkflowEdgeSplit, WriteWorkflowEdgeFollowup, WriteWorkflowEdgeBlocked:
		return in
	default:
		return ""
	}
}

func normalizeWriteWorkflowBatches(in []WriteWorkflowBatch) []WriteWorkflowBatch {
	out := make([]WriteWorkflowBatch, 0, len(in))
	for _, batch := range in {
		batch.ID = trimWriteWorkflowRunText(batch.ID)
		if batch.ID == "" {
			continue
		}
		batch.Goal = trimWriteWorkflowRunText(batch.Goal)
		batch.Purpose = trimWriteWorkflowRunText(batch.Purpose)
		batch.ExecutionMode = NormalizeWriteWorkflowBatchExecutionMode(batch.ExecutionMode)
		batch.ExpectedPaths = dedupTrimWriteWorkflowRunStrings(batch.ExpectedPaths)
		batch.SuccessCriteria = dedupTrimWriteWorkflowRunStrings(batch.SuccessCriteria)
		batch.DependsOn = dedupTrimWriteWorkflowRunStrings(batch.DependsOn)
		batch.PlanID = trimWriteWorkflowRunText(batch.PlanID)
		batch.PlanRef = trimWriteWorkflowRunText(batch.PlanRef)
		batch.ApplyRef = trimWriteWorkflowRunText(batch.ApplyRef)
		batch.VerifyRef = trimWriteWorkflowRunText(batch.VerifyRef)
		batch.ApprovalRef = trimWriteWorkflowRunText(batch.ApprovalRef)
		batch.Status = normalizeWriteWorkflowBatchStatus(batch.Status)
		batch.Completion = normalizeWriteWorkflowCompletionPtr(batch.Completion)
		if batch.Status != WriteWorkflowBatchComplete {
			batch.Completion = nil
		}
		if batch.Status == WriteWorkflowBatchComplete && batch.Completion == nil {
			batch.Completion = inferWriteWorkflowCompletionFromAttempts(batch.Attempts)
		}
		batch.ContextPackIDs = dedupWriteContextPackRefs(batch.ContextPackIDs)
		batch.Attempts = normalizeWriteWorkflowAttempts(batch.Attempts)
		batch.ActiveSliceID = trimWriteWorkflowRunText(batch.ActiveSliceID)
		batch.Slices = normalizeWriteWorkflowSlices(batch.Slices)
		if batch.ActiveSliceID == "" && len(batch.Slices) > 0 {
			batch.ActiveSliceID = batch.Slices[0].ID
		}
		batch.SliceEvents = normalizeWriteWorkflowSliceEvents(batch.SliceEvents)
		out = append(out, batch)
	}
	return out
}

func inferWriteWorkflowCompletionFromAttempts(attempts []WriteWorkflowAttempt) *WriteWorkflowCompletion {
	for i := len(attempts) - 1; i >= 0; i-- {
		attempt := attempts[i]
		if trimWriteWorkflowRunText(attempt.Kind) != "verify" {
			continue
		}
		reason := trimWriteWorkflowRunText(attempt.ReasonCode)
		if reason == "" {
			reason = trimWriteWorkflowRunText(attempt.Status)
		}
		out := WriteWorkflowCompletion{
			ReasonCode: reason,
			Source:     "attempts_backfill",
			At:         attempt.FinishedAt,
		}
		switch trimWriteWorkflowRunText(attempt.Status) {
		case "passed":
			out.Verdict = WriteWorkflowCompletionVerified
		case "unverified":
			out.Verdict = WriteWorkflowCompletionUnverified
		case "failed":
			out.Verdict = WriteWorkflowCompletionAcceptedFailed
		default:
			return nil
		}
		return &out
	}
	return nil
}

func inferWriteWorkflowRunCompletionFromBatches(batches []WriteWorkflowBatch) *WriteWorkflowCompletion {
	sawComplete := false
	out := WriteWorkflowCompletion{
		Verdict:    WriteWorkflowCompletionVerified,
		ReasonCode: "all_batches_verified",
		Source:     "batch_completion_backfill",
	}
	for _, batch := range batches {
		if batch.Status != WriteWorkflowBatchComplete {
			continue
		}
		sawComplete = true
		if batch.Completion == nil {
			out.Verdict = WriteWorkflowCompletionUnverified
			out.ReasonCode = "missing_terminal_verify_verdict"
			continue
		}
		switch batch.Completion.Verdict {
		case WriteWorkflowCompletionAcceptedFailed:
			return &WriteWorkflowCompletion{
				Verdict:    WriteWorkflowCompletionAcceptedFailed,
				ReasonCode: batch.Completion.ReasonCode,
				Source:     "batch_completion_backfill",
				At:         batch.Completion.At,
			}
		case WriteWorkflowCompletionUnverified:
			if out.Verdict != WriteWorkflowCompletionAcceptedFailed {
				out.Verdict = WriteWorkflowCompletionUnverified
				out.ReasonCode = batch.Completion.ReasonCode
				out.At = batch.Completion.At
			}
		case WriteWorkflowCompletionVerified:
			if out.At.IsZero() {
				out.At = batch.Completion.At
			}
		}
	}
	if !sawComplete {
		return nil
	}
	return &out
}

func normalizeWriteWorkflowAttempts(in []WriteWorkflowAttempt) []WriteWorkflowAttempt {
	out := make([]WriteWorkflowAttempt, 0, len(in))
	for _, attempt := range in {
		attempt.ID = trimWriteWorkflowRunText(attempt.ID)
		attempt.Kind = trimWriteWorkflowRunText(attempt.Kind)
		attempt.Status = trimWriteWorkflowRunText(attempt.Status)
		attempt.ReasonCode = trimWriteWorkflowRunText(attempt.ReasonCode)
		attempt.FailureReasonCode = trimWriteWorkflowRunText(attempt.FailureReasonCode)
		attempt.PlanID = trimWriteWorkflowRunText(attempt.PlanID)
		attempt.ReportID = trimWriteWorkflowRunText(attempt.ReportID)
		attempt.ArtifactRef = trimWriteWorkflowRunText(attempt.ArtifactRef)
		attempt.SurfaceRef = trimWriteWorkflowRunText(attempt.SurfaceRef)
		attempt.VerificationResults = normalizeWriteWorkflowVerificationResults(attempt.VerificationResults, attempt)
		if attempt.ID == "" && attempt.Kind == "" && attempt.Status == "" && attempt.ReasonCode == "" &&
			attempt.FailureReasonCode == "" && attempt.PlanID == "" && attempt.ReportID == "" && attempt.ArtifactRef == "" && attempt.SurfaceRef == "" &&
			attempt.StartedAt.IsZero() && attempt.FinishedAt.IsZero() {
			continue
		}
		out = append(out, attempt)
	}
	return out
}

func normalizeWriteWorkflowSlices(in []WriteWorkflowSlice) []WriteWorkflowSlice {
	out := make([]WriteWorkflowSlice, 0, len(in))
	for _, slice := range in {
		slice.ID = trimWriteWorkflowRunText(slice.ID)
		if slice.ID == "" {
			continue
		}
		slice.Status = normalizeChangePlanSliceStatus(slice.Status)
		if slice.Status == "" {
			slice.Status = ChangePlanSlicePending
		}
		slice.PlanID = trimWriteWorkflowRunText(slice.PlanID)
		slice.ChangeIndexes = normalizeWorkflowSliceIndexes(slice.ChangeIndexes)
		slice.Paths = dedupTrimWriteWorkflowRunStrings(slice.Paths)
		slice.DependsOnSlices = dedupTrimWriteWorkflowRunStrings(slice.DependsOnSlices)
		slice.ApplyRef = trimWriteWorkflowRunText(slice.ApplyRef)
		slice.ObserveRef = trimWriteWorkflowRunText(slice.ObserveRef)
		slice.VerifyRef = trimWriteWorkflowRunText(slice.VerifyRef)
		slice.ApprovalRef = trimWriteWorkflowRunText(slice.ApprovalRef)
		slice.Checkpoint = normalizeWriteWorkflowCheckpointPtr(slice.Checkpoint)
		slice.Restore = normalizeWriteWorkflowRestorePtr(slice.Restore)
		slice.ContextPackIDs = dedupWriteContextPackRefs(slice.ContextPackIDs)
		slice.Completion = normalizeWriteWorkflowCompletionPtr(slice.Completion)
		if slice.Status != ChangePlanSliceVerified &&
			slice.Status != ChangePlanSliceUnverified &&
			slice.Status != ChangePlanSliceFailed &&
			slice.Status != ChangePlanSliceBlocked {
			slice.Completion = nil
		}
		slice.Attempts = normalizeWriteWorkflowAttempts(slice.Attempts)
		out = append(out, slice)
	}
	return out
}

func normalizeWriteWorkflowCheckpointPtr(in *WriteWorkflowCheckpoint) *WriteWorkflowCheckpoint {
	if in == nil {
		return nil
	}
	out := WriteWorkflowCheckpoint{
		Ref:          trimWriteWorkflowRunText(in.Ref),
		CommitSHA:    trimWriteWorkflowRunText(in.CommitSHA),
		WorktreePath: trimWriteWorkflowRunText(in.WorktreePath),
		Source:       trimWriteWorkflowRunText(in.Source),
		ReasonCode:   trimWriteWorkflowRunText(in.ReasonCode),
		At:           in.At,
	}
	if out.Ref == "" && out.CommitSHA == "" && out.WorktreePath == "" && out.Source == "" && out.ReasonCode == "" && out.At.IsZero() {
		return nil
	}
	return &out
}

func normalizeWriteWorkflowRestorePtr(in *WriteWorkflowRestore) *WriteWorkflowRestore {
	if in == nil {
		return nil
	}
	out := WriteWorkflowRestore{
		CheckpointRef: trimWriteWorkflowRunText(in.CheckpointRef),
		CommitSHA:     trimWriteWorkflowRunText(in.CommitSHA),
		WorktreePath:  trimWriteWorkflowRunText(in.WorktreePath),
		Source:        trimWriteWorkflowRunText(in.Source),
		ReasonCode:    trimWriteWorkflowRunText(in.ReasonCode),
		At:            in.At,
	}
	if out.CheckpointRef == "" && out.CommitSHA == "" && out.WorktreePath == "" && out.Source == "" && out.ReasonCode == "" && out.At.IsZero() {
		return nil
	}
	return &out
}

func normalizeWorkflowSliceIndexes(in []int) []int {
	seen := map[int]struct{}{}
	out := make([]int, 0, len(in))
	for _, idx := range in {
		if idx < 0 {
			continue
		}
		if _, ok := seen[idx]; ok {
			continue
		}
		seen[idx] = struct{}{}
		out = append(out, idx)
	}
	return out
}

func normalizeWriteWorkflowSliceEvents(in []WriteWorkflowSliceEvent) []WriteWorkflowSliceEvent {
	out := make([]WriteWorkflowSliceEvent, 0, len(in))
	for _, event := range in {
		event.SliceID = trimWriteWorkflowRunText(event.SliceID)
		event.Event = normalizeWriteWorkflowSliceEventKind(event.Event)
		event.Status = normalizeChangePlanSliceStatus(event.Status)
		event.ReasonCode = trimWriteWorkflowRunText(event.ReasonCode)
		event.PlanID = trimWriteWorkflowRunText(event.PlanID)
		event.ReportID = trimWriteWorkflowRunText(event.ReportID)
		event.ArtifactRef = trimWriteWorkflowRunText(event.ArtifactRef)
		event.SurfaceRef = trimWriteWorkflowRunText(event.SurfaceRef)
		if event.SliceID == "" && event.Event == "" && event.Status == "" && event.ReasonCode == "" &&
			event.PlanID == "" && event.ReportID == "" && event.ArtifactRef == "" && event.SurfaceRef == "" &&
			event.At.IsZero() {
			continue
		}
		out = append(out, event)
	}
	return out
}

func normalizeWriteWorkflowSliceEventKind(in WriteWorkflowSliceEventKind) WriteWorkflowSliceEventKind {
	switch in {
	case WriteWorkflowSliceEventPlanned, WriteWorkflowSliceEventApplyStarted,
		WriteWorkflowSliceEventApplyCompleted, WriteWorkflowSliceEventObserveStarted,
		WriteWorkflowSliceEventObserveCompleted, WriteWorkflowSliceEventVerified,
		WriteWorkflowSliceEventUnverified, WriteWorkflowSliceEventFailed, WriteWorkflowSliceEventRestored,
		WriteWorkflowSliceEventReplanRequested, WriteWorkflowSliceEventBlocked:
		return in
	default:
		return ""
	}
}

func normalizeWriteWorkflowEdges(in []WriteWorkflowEdge) []WriteWorkflowEdge {
	out := make([]WriteWorkflowEdge, 0, len(in))
	for _, edge := range in {
		edge.FromBatchID = trimWriteWorkflowRunText(edge.FromBatchID)
		edge.ToBatchID = trimWriteWorkflowRunText(edge.ToBatchID)
		edge.Kind = normalizeWriteWorkflowEdgeKind(edge.Kind)
		edge.ReasonCode = trimWriteWorkflowRunText(edge.ReasonCode)
		if edge.Kind == "" {
			continue
		}
		out = append(out, edge)
	}
	return out
}

func normalizeWriteWorkflowContextPacks(in []WriteContextPack) []WriteContextPack {
	out := make([]WriteContextPack, 0, len(in))
	for _, pack := range in {
		pack = NormalizeWriteContextPack(pack)
		if pack.PackID == "" && len(pack.Items) == 0 {
			continue
		}
		out = append(out, pack)
	}
	return out
}

func normalizeWriteWorkflowProgress(in []WriteWorkflowProgress) []WriteWorkflowProgress {
	out := make([]WriteWorkflowProgress, 0, len(in))
	for _, item := range in {
		item.FollowupBatchID = trimWriteWorkflowRunText(item.FollowupBatchID)
		item.BatchID = trimWriteWorkflowRunText(item.BatchID)
		item.Stage = trimWriteWorkflowRunText(item.Stage)
		item.Status = trimWriteWorkflowRunText(item.Status)
		item.ReasonCode = trimWriteWorkflowRunText(item.ReasonCode)
		item.Message = trimWriteWorkflowRunText(item.Message)
		item.AdvisoryMessage = strings.TrimSpace(item.AdvisoryMessage)
		item.FactKeys = dedupTrimWriteWorkflowRunStrings(item.FactKeys)
		if item.BatchID == "" && item.Stage == "" && item.Status == "" && item.ReasonCode == "" && item.Message == "" && item.AdvisoryMessage == "" && len(item.FactKeys) == 0 && item.At.IsZero() {
			continue
		}
		out = append(out, item)
	}
	return out
}

func trimWriteWorkflowRunText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	return strings.Join(strings.Fields(raw), " ")
}

func dedupTrimWriteWorkflowRunStrings(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, value := range in {
		value = trimWriteWorkflowRunText(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, value)
	}
	return out
}
