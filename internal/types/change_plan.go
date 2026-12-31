package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ChangePlanJSONShapeFirstTeaching is the compact carrier decision shared by
// the planner skill, emit tool description, and repair reminder. Keeping this
// before semantic plan guidance prevents models from spending a retry deciding
// whether structured siblings should be native JSON or JSON-encoded strings.
const ChangePlanJSONShapeFirstTeaching = "JSON SHAPE FIRST: emit exactly one JSON object. changes[], acceptance_tests[], verification_probes[], project_test_observations[], and every changes[i].verification_probes[] value are native JSON arrays, not strings containing JSON. Inside those entries, encode ordinary string values (including code) with standard JSON escaping. Probe field fragment (both are arrays of strings, even for numeric output): {\"changed_symbol_refs\":[\"path:src/module.py\"],\"expected_stdout\":[\"42\"]}. Probe ids are unique across the whole plan: place each logical probe in exactly one carrier—top-level verification_probes[] for a batch-wide probe or the owning changes[i].verification_probes[] for a change-local probe—and never duplicate the same id/payload across both. If a repair asks you to re-emit an array, preserve every intended entry that is legal for the current typed plan shape. Do not delete data merely to make decoding pass; when a precise repair says a field is forbidden on this plan shape, omit only that field and keep the remaining legal entries. Controller-owned evidence from earlier applied plans is retained separately and must not be re-authored into a source-free proof plan."

// AcceptanceTestsPlanningTeaching is identical for complete and split plans.
// A different transport must not turn the same prose into proof or a new gate.
const AcceptanceTestsPlanningTeaching = "Optional natural-language planning checklist for selecting verification. It does not itself create proof or a hard completion obligation; bind grounded behavior_contract ids to executed verification_probes or exact project_test_observations for typed authority."

// NativeProjectTestObservationBindingTeaching separates the observation's
// existing test input from the plan's actual file mutations. Both ordinary
// authoring and language-repair guidance use this rule; source-free proof
// sentinels retain their separate, probe-only contract.
const NativeProjectTestObservationBindingTeaching = "Prefer an existing native project-test assertion that you have inspected. An unchanged test file may be referenced by project_test_observations[].test_path without adding it to changes[]. Add or edit a test only if the needed assertion is missing and the edit is authorized; include only actual file changes in changes[]. Emit one project_test_observations[] row per concrete assertion with test_path, contract_refs, and its exact assertion_suite/assertion_id pair; an offered assertion_ref may replace only that pair in currently authorized read-only registration. " + NativeProjectTestObservationIdentityTeaching

// Identity spelling is shared by ordinary authoring and both plan schemas.
// It describes existing parser/qualifier output, not a new permission or join.
const NativeProjectTestObservationIdentityTeaching = "Use the exact TestResult.suite and TestResult.assertion_id pair from the current held report if available. A first plan does not require running tests: derive the pair from inspected tests and runner protocol. At repo root use raw identities; elsewhere prefix both suite and method ID once with runner[/framework]@working_dir:: (repo-relative; framework only for Python/Java when present). In pkg, test_ok (checks.Case) gives assertion_suite=python/unittest@pkg::checks.Case, assertion_id=python/unittest@pkg::test_ok; tests.checks.Case gives assertion_suite=python/unittest@pkg::tests.checks.Case, assertion_id=python/unittest@pkg::test_ok. A displayed identity is not proof or authorization."

const NativeTestRegistrationAssertionSelectionTeaching = "For currently authorized read-only registration, prefer an assertion_ref from the displayed retained-source identity choices instead of copying assertion_suite/assertion_id. It selects only that exact producer pair; still inspect the complete current test file and independently supply test_path and contract_refs. Omit both identity strings when using the reference, or provide the identical complete pair. A reference does not supply file-read permission, behavior mapping, or execution proof; verification must execute the same identity again. Without an offered reference, the explicit pair remains supported."

const NativeTestRegistrationAssertionSelectionShapeTeaching = "When the current schema offers assertion_ref, it may replace only assertion_suite/assertion_id; test_path and contract_refs remain independently required. "

const EmptyChangePlanTeaching = "Do not write an ordinary source-change plan whose changes[] array is empty. Empty changes have three separately validated typed routes: a scheduler-labelled verification_proof_followup with verification_probes[] over the already-applied worktree; a replan accepted by the emit tool as a typed passing-probe no-change sentinel; or current controller-authorized read-only existing-test registration with project_test_observations[] and no verification_probes or contract changes. Never infer any route from prose."

const nativeProjectTestScopeTeaching = "Root: raw. Non-root: both assertion_suite and assertion_id start with the same runner[/framework]@working_dir:: prefix. "

const NativeProjectTestObservationSuiteTeaching = "Exact TestResult.suite. " + nativeProjectTestScopeTeaching + "Raw suite: Go = go test -json Package (import path); unittest = full module and qualified class, including package components (text runner: inside (...) without the parentheses); pytest = nodeid before its last ::; Jest = testResults[].name; Cargo = cargo; JUnit = testsuite.name; RSpec = examples[].file_path; Swift = XCTest class."

const NativeProjectTestObservationAssertionIDTeaching = "Exact TestResult.assertion_id, not source assertion code, an expected value or prose. " + nativeProjectTestScopeTeaching + "Raw ID: Go = Test including /subtest; unittest = test method name; pytest = nodeid after its last :: including parameters; Jest = ancestor titles and test title joined by \" > \" (spaces included); Cargo = full test path; JUnit = classname#name, or name when classname is absent; RSpec = full_description; Swift = XCTest method."

// WriteBehaviorContractObservationTeaching is the single authoring contract
// shared by the always-on change-plan skill and the typed-contract planner
// framing. It is deliberately soft guidance: execution grants authority only
// through exact typed joins, never through planner prose or filenames.
const WriteBehaviorContractObservationTeaching = "When changing an existing guard, comparison, status check, selector, or lifecycle condition, preserve its pre-edit true/false partition except for the exact partition a typed behavior contract explicitly changes. Treat current tests as sampled witnesses, not the domain definition. A passing aggregate project runner proves that the selected suite passed; it does not by itself prove that every independent behavior contract was exercised. For each required or fallback behavior-contract id, choose a direct executable witness within the current typed plan's permissions: when source/test changes are authorized, use native tests as follows. " + NativeProjectTestObservationBindingTeaching + " Alternatively, use a supported verification_probe only when its current executor supplies the required assertion witness. A source-free probe-only plan must retain its separate instructions and may not add files or project_test_observations. Only when the current controller authorizes read-only existing-test registration may changes: [] instead declare project_test_observations for fully read and delivered Python unittest files, without verification_probes or contract changes; verification must execute them again. Earlier declarations and results remain on their original plans. Naming the contract in contract_refs and binding changed_symbol_refs alone do not supply that witness; a Python plain probe's changed-target execution is not per-contract assertion proof. Never bind a contract to a test file merely because the filename sounds relevant: inspect the concrete assertion first. The project-test declaration is not proof; run_tests grants it authority only after an exact typed test-surface candidate containing that path succeeds and the runner emits the same passed assertion identity with assertion-level scope. Aggregate rows such as a top-level Make target cannot discharge a behavior contract. For an authorized condition change, compare the old and proposed conditions and cover the applicable boundary classes through supported, authorized native project tests or verification evidence: negative/zero/positive, false/true, null/non-null, empty/non-empty, sentinel/ordinary, enum variants, or pre/post state. Do not list a natural-language acceptance test as if it were execution evidence. Do not narrow or widen a neighboring condition merely because the failing example exercises one class. The same rule applies across every supported source language. This is language-neutral soft guidance; no prose keyword or operator heuristic authorizes a hard gate."

// NativeProjectTestObservationRecoveryTeaching is emitted by the precise
// source-language mismatch validator. It tells the planner how to replace an
// invalid wrapper without falsely implying that acceptance prose is proof.
const NativeProjectTestObservationRecoveryTeaching = "remove this mismatched probe. When a behavior contract needs proof in this source/test change plan: " + NativeProjectTestObservationBindingTeaching + " Keep the native build/test command in acceptance_tests only as a planning statement, because that entry alone does not prove the contract. Aggregate runner rows cannot discharge a behavior contract. Otherwise use a probe runtime that directly matches a changed source target for the observation scope its executor supports. Target matching and contract_refs alone are not assertion proof; a Python plain probe can establish changed-target execution, not a behavior assertion. If no compatible assertion witness is available, preserve the narrower result and disclose the unverified boundary rather than repeatedly requesting an unavailable receipt"

// SourceFreeProofProbeRecoveryTeaching is selected only after construction of
// the existing source-free proof sentinel, not from request or probe prose.
// It neither grants file-write authority nor introduces a completion escape.
const SourceFreeProofProbeRecoveryTeaching = "this source-free proof plan must keep changes: [] and verify the already-applied worktree: do not add files or project_test_observations. Replace the mismatched probe with a supported runtime that directly exercises this target. Target execution and contract refs alone are not per-contract assertion proof. If unavailable, retain the unverified boundary for controller handling; do not omit required probes or change earlier source/test declarations."

// Plan status enum — legal values of ChangePlan.Status. The plan
// moves through these monotonically during a single apply Run;
// /plan list reads the string back to colour each row. Values are
// baked into the JSON schema so external tools (CI hooks that
// scan .codrax/plans/ for auditing) can filter deterministically.
const (
	// PlanStatusPending is the plan's initial state emitted by the
	// planner. Auto Pilot may apply it automatically when deterministic
	// risk policy returns allow; high-risk plans remain pending until an
	// approval record is written.
	PlanStatusPending = "pending_approval"
	// PlanStatusAppliedPendingVerify means apply landed every declared
	// change and the active workflow is waiting for the post-apply verifier
	// verdict. This keeps approval state ("pending_approval") separate from
	// execution state in controller prompts and durable workflow records.
	PlanStatusAppliedPendingVerify = "applied_pending_verify"
	// PlanStatusApplied means apply + verify both succeeded.
	PlanStatusApplied = "applied"
	// PlanStatusApplyFailed means apply_patch rejected a change
	// (W1 / W1b violation, git-apply refusal, stat error). Verify
	// never ran.
	PlanStatusApplyFailed = "applied_failed"
	// PlanStatusBlocked means a deterministic pre-apply policy gate
	// rejected the plan before any worktree write was attempted.
	// It is terminal and settled: the operator must create a new plan
	// rather than approve this one.
	PlanStatusBlocked = "blocked"
	// PlanStatusVerifyFailed means apply landed but verify's tests
	// failed. Distinct from applied_failed so operators can tell
	// "plan was broken" from "plan applied but surface regressed".
	PlanStatusVerifyFailed = "verify_failed"
	// PlanStatusUnverified means apply landed but local verification did
	// not produce a validating assertion. This covers environment/tooling
	// gaps such as FailureKindRunnerMissing (for example pytest missing in
	// a customer checkout) and zero-test discovery for runtime code. The
	// plan's bytes are on disk in the worktree, but no local test verdict
	// proved they work. Distinct from applied ("tests passed") and from
	// verify_failed ("tests/build ran and found a code failure").
	PlanStatusUnverified = "unverified"
	// PlanStatusPartiallyApplied means the apply stage hit a
	// rejection partway through plan.Changes — some files made it
	// to the worktree, some did not. Distinct from applied_failed
	// (apply produced zero successful units; the worktree is
	// untouched) and from applied (every TargetPath landed). The
	// state is unsettled: the operator decides whether to /reject
	// (discard the partial state along with the worktree) or
	// /approve --retry (re-plan from current AppliedSet to
	// finish the work). /merge is blocked on this status because
	// half-merging would land an incoherent diff onto main.
	PlanStatusPartiallyApplied = "partially_applied"
	// PlanStatusRejected is set by /reject — user reviewed the
	// plan and decided not to approve it.
	PlanStatusRejected = "rejected"
	// PlanStatusNoChangeRequired is an internal controller sentinel emitted
	// only during a replan round when the current applied worktree either
	// already satisfies a typed planner probe or needs a probe-only proof
	// follow-up. It is never applied as an empty patch: the controller restores
	// the prior applied plan and moves back to verify.
	PlanStatusNoChangeRequired = "no_change_required"
	// PlanStatusMerged is set by /merge — the applied plan's
	// commit(s) have been folded back into the main repo. Together
	// with PlanStatusRejected this completes the lifecycle: a plan
	// in either of these terminal states is "settled" and a new
	// plan can be created in the same project. Pre-2026-04-30 the
	// merged transition only flipped MergedAt timestamp without
	// changing Status; that left applied plans hanging as
	// "unsettled" forever from the lifecycle's point of view.
	PlanStatusMerged = "merged"
)

// IsUnsettledStatus reports whether a plan in `s` is still in the
// active lifecycle and would block creation of a NEW plan in the
// same project. The single-pending-plan invariant relies on this
// predicate at three layers:
//
//   - PlanStore.Save (data layer hard constraint)
//   - REPL /mode write switch (UX layer rejection)
//   - REPL banner (cold-start awareness)
//
// pending_approval / applied_pending_verify / applied / verify_failed / unverified /
// partially_applied are unsettled. merged / rejected /
// applied_failed / blocked are settled (terminal). applied_failed is
// terminal because apply itself crashed — nothing landed, the
// user moves on; treating it as unsettled would block forever on a
// dead plan. Unverified is unsettled because the user still needs
// to decide whether to add tests (verify the plan retroactively)
// or accept the work as-is (which transitions to merged via
// /merge). PartiallyApplied is unsettled because the worktree
// holds a partial diff — the operator must /reject to discard it
// or /approve --retry to finish the work.
func IsUnsettledStatus(s string) bool {
	switch s {
	case PlanStatusPending, PlanStatusAppliedPendingVerify, PlanStatusApplied, PlanStatusVerifyFailed, PlanStatusUnverified, PlanStatusPartiallyApplied:
		return true
	}
	return false
}

// RenderIterationLedger builds the "## Iteration history" prompt
// section for the planner from the per-Run ledger. Each record is
// rendered verbatim (no truncation, no system pre-classification);
// when a FailureSummary is too large to inline cleanly, the section
// surfaces the inline text PLUS a blob ref pointer so the planner
// can call read_file with offset/limit to page through the rest.
//
// Empty result when the ledger is empty (FIRST plan attempt has no
// prior history) so the planner falls through to its workflow.
//
// This is a pure rendering function — exported so both the planner
// (internal/agent) and any future test harness can call it without
// cross-package dependencies.
func RenderIterationLedger(ledger []IterationRecord) string {
	if len(ledger) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Iteration history\n\n")
	b.WriteString("Each entry below is a completed verify→plan attempt within THIS Run, in append order. Read the entries fully — including raw failure summaries — to decide what to try next. The data is verbatim; no system pre-classification.\n\n")
	for _, rec := range ledger {
		fmt.Fprintf(&b, "### Attempt %d", rec.Attempt)
		if rec.PlanID != "" {
			fmt.Fprintf(&b, " (plan %s)", rec.PlanID)
		}
		b.WriteString("\n\n")
		if rec.PassedCount+rec.FailedCount > 0 {
			fmt.Fprintf(&b, "Tests: %d passed, %d failed.\n\n", rec.PassedCount, rec.FailedCount)
		}
		if rec.PlanSummary != "" {
			b.WriteString("Plan summary (verbatim):\n")
			b.WriteString(rec.PlanSummary)
			b.WriteString("\n\n")
		}
		if len(rec.ChangedFiles) > 0 {
			b.WriteString("Files this attempt's plan changed:\n")
			for _, p := range rec.ChangedFiles {
				fmt.Fprintf(&b, "  - %s\n", p)
			}
			b.WriteString("\n")
		}
		if rec.FailureSummary != "" {
			b.WriteString("Failure summary (verbatim runner output):\n")
			b.WriteString(rec.FailureSummary)
			b.WriteString("\n")
			if rec.FailureSummaryBlobRef != "" {
				fmt.Fprintf(&b, "(Full stderr available at %s — call read_file with offset/limit to page through.)\n", rec.FailureSummaryBlobRef)
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// IterationRecord is one row of the per-Run iteration ledger
// (Module C). The orchestrator's clearForReplan appends one record
// per completed verify→plan retry attempt BEFORE resetting Mutable
// state, so the planner on the next retry reads the FULL history.
//
// Every field is raw data (no system pre-classification): the
// planner reads the actual failure summary, the actual changed
// files, the actual pass/fail counts. When the failure summary is
// too large to embed inline, FailureSummaryBlobRef points at the
// blob path so the planner can read_file the full content.
//
// This is the Reflexion (Shinn et al. 2023) episodic-memory shape
// adapted for write mode: each retry is a memory entry; the planner
// is the actor that reads them and decides what to try next.
type IterationRecord struct {
	// Attempt is 1-indexed (first retry produces Attempt=1, second
	// produces Attempt=2, …).
	Attempt int `json:"attempt"`

	// PlanID identifies which plan this attempt's apply tried to
	// land. Empty when the attempt failed before a plan was emitted.
	PlanID string `json:"plan_id,omitempty"`

	// PlanSummary is the verbatim summary text the planner wrote
	// for this attempt's plan. Not truncated.
	PlanSummary string `json:"plan_summary,omitempty"`

	// ChangedFiles lists the repo-relative paths the plan declared
	// in TargetPaths.
	ChangedFiles []string `json:"changed_files,omitempty"`

	// PassedCount + FailedCount are the verify-stage test counts.
	PassedCount int `json:"passed_count"`
	FailedCount int `json:"failed_count"`

	// FailureSummary is the runner's verbatim summary. NOT truncated.
	// When too large it gets blobbed and the ref goes into
	// FailureSummaryBlobRef below.
	FailureSummary string `json:"failure_summary,omitempty"`

	// FailureSummaryBlobRef is the blob path produced by run_tests
	// (or qualify) when the full stderr exceeds the inline cap.
	// Empty when the summary fit inline. The planner can call
	// read_file on this path with offset/limit to page through.
	FailureSummaryBlobRef string `json:"failure_summary_blob_ref,omitempty"`

	// Timestamp records when this attempt's verify finished.
	Timestamp time.Time `json:"timestamp"`
}

// WriteApprovalReason mirrors writeflow.RiskReason without importing writeflow
// into the low-level types package. It is persisted on ChangePlan so an
// approval/denial can be audited after the original Run exits.
type WriteApprovalReason struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
	Path   string `json:"path,omitempty"`
	Level  string `json:"level"`
}

// WriteApprovalRecord is the persisted approval decision for the exact
// ChangePlan fingerprint that reached the apply boundary. Approval is separate
// from PlanStatus: Status tracks execution lifecycle, while this record tracks
// policy, risk, decision source, and whether a human explicitly approved a
// manual-risk plan.
type WriteApprovalRecord struct {
	Policy            string                `json:"policy,omitempty"`
	RiskLevel         string                `json:"risk_level,omitempty"`
	Action            string                `json:"action,omitempty"`
	UserDecision      string                `json:"user_decision,omitempty"`
	ReasonCode        string                `json:"reason_code,omitempty"`
	Reason            string                `json:"reason,omitempty"`
	Reasons           []WriteApprovalReason `json:"reasons,omitempty"`
	Source            string                `json:"source,omitempty"`
	PlanFingerprint   string                `json:"plan_fingerprint,omitempty"`
	EffectFingerprint string                `json:"effect_fingerprint,omitempty"`
	EffectScope       []string              `json:"effect_scope,omitempty"`
	EffectSource      string                `json:"effect_source,omitempty"`
	DecidedAt         *time.Time            `json:"decided_at,omitempty"`

	// Operator identifies who the decision was recorded for (the main
	// repo's git identity, falling back to the OS user). Deterministic
	// capture at record time; no flag.
	Operator string `json:"operator,omitempty"`

	// RecordFingerprint is the record's own tamper-evidence hash over
	// the canonical decision fields (see ApprovalRecordFingerprint).
	// Post-hoc edits to user_decision / decided_at / operator no
	// longer go unnoticed: apply re-verifies it next to the plan
	// fingerprint.
	RecordFingerprint string `json:"record_fingerprint,omitempty"`
}

// ApprovalRecordFingerprint computes the canonical tamper-evidence
// hash of the decision fields. Reasons[] is excluded (advisory detail,
// frequently re-rendered); everything that changes WHAT was decided,
// BY WHOM, and FOR WHICH plan is included.
func ApprovalRecordFingerprint(r *WriteApprovalRecord) string {
	if r == nil {
		return ""
	}
	decidedUnix := int64(0)
	if r.DecidedAt != nil {
		decidedUnix = r.DecidedAt.Unix()
	}
	canonical := strings.Join([]string{
		r.Policy, r.RiskLevel, r.Action, r.UserDecision, r.ReasonCode,
		r.Source, r.PlanFingerprint, r.EffectFingerprint,
		strings.Join(NormalizeApprovalEffectScope(r.EffectScope), ","),
		r.EffectSource, fmt.Sprintf("%d", decidedUnix), r.Operator,
	}, "|")
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

func StampApprovalRecordEffect(record *WriteApprovalRecord, fingerprint string, scope []string, source string) {
	if record == nil {
		return
	}
	record.EffectFingerprint = strings.TrimSpace(fingerprint)
	record.EffectScope = NormalizeApprovalEffectScope(scope)
	record.EffectSource = strings.TrimSpace(source)
	record.RecordFingerprint = ApprovalRecordFingerprint(record)
}

func NormalizeApprovalEffectScope(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}

// ApprovalRecordIntegrityOK reports whether the persisted record still
// matches its own fingerprint. Records written before fingerprinting
// (empty RecordFingerprint) are treated as legacy-valid.
func (p *ChangePlan) ApprovalRecordIntegrityOK() bool {
	if p == nil || p.Approval == nil {
		return true
	}
	if p.Approval.RecordFingerprint == "" {
		return true
	}
	return p.Approval.RecordFingerprint == ApprovalRecordFingerprint(p.Approval)
}

// ApprovalMatchesCurrentFingerprint reports whether the persisted approval was
// made against the plan bytes currently being considered for apply.
func (p *ChangePlan) ApprovalMatchesCurrentFingerprint() bool {
	if p == nil || p.Approval == nil {
		return false
	}
	return p.Approval.PlanFingerprint != "" && p.Approval.PlanFingerprint == PlanFingerprint(p)
}

// ChangePlan is the Plan stage's on-disk artifact — a structured
// description of the code change the planner intends to apply. Stored
// as .codrax/plans/<id>.json by emit_change_plan.Execute, consumed by
// the apply stage when the user opts in via --mode=write --write-phase=apply --plan-file.
//
// Schema is intentionally minimal for B0 skeleton. B1 will sharpen
// ChangeUnit (per open question #1) with fields like risk grading,
// explicit depends_on, acceptance_tests IR. Anything the B0 schema
// omits today gets added as a new optional field so old plan JSONs
// stay parseable.
//
// Lifecycle:
//  1. Plan stage: emit_change_plan.Execute writes <id>.json,
//     WriteClosure.PendingApplies is populated, Status="pending_approval"
//  2. User approves (REPL /approve) or policy auto-allows: Approval records
//     the decision and a separate Run() with --mode=write --write-phase=apply
//     consumes the file.
//  3. Apply stage reads <id>.json, iterates ChangeUnits through
//     apply_patch tool; sets applied_commit_sha on success.
//  4. Verify stage runs tests; outcome stored on ChangeReport (below).
type ChangePlan struct {
	// ID identifies this plan; format: plan-<unix-nano>-<pid>.
	// Same shape as memory.Turn.ID so PlanStore can reuse
	// timestamp-based ordering.
	ID string `json:"id"`

	// TriggerTurnID is the REPL turn ID that produced this plan.
	// Empty in single-shot mode. Used by REPL /undo (when session
	// memory has a Kind=plan IndexEntry with Refs=[this]) to walk
	// back to the user question that triggered the plan.
	TriggerTurnID string `json:"trigger_turn_id,omitempty"`

	// SessionID is the REPL session that produced this plan. Empty
	// in single-shot. Matches memory.Turn.SessionID naming so the
	// same-session boost in memory.BuildContext applies to plan
	// entries.
	SessionID string `json:"session_id,omitempty"`

	// Request is the user's natural-language request that produced
	// this plan. Stored verbatim so the approval UI / future code-
	// review tooling can re-present intent alongside the diff.
	Request string `json:"request"`

	// Summary is the planner's human-readable prose explanation of
	// what the plan does and why. Rendered as the user-visible
	// description in approval UI. 3-10 sentences typical.
	Summary string `json:"summary"`

	// Changes is the ordered list of file-level modifications the
	// apply stage will execute, one entry per file. Order is
	// significant — apply_patch processes them sequentially.
	Changes []FileChange `json:"changes"`

	// Slices are the deterministic online-convergence view over Changes.
	// They are authored by the harness or derived from Changes/DependsOn, not
	// required from the planner. The controller consumes this typed structure
	// to apply and observe small bounded slices without parsing planner prose.
	Slices []ChangePlanSlice `json:"slices,omitempty"`

	// AcceptanceTests is the planner's natural-language verification checklist.
	// It is useful guidance for choosing project tests and typed probes, but it
	// does not itself create completion authority: only grounded behavior
	// contracts joined to executed typed observations can do that. Empty is
	// legal. Keep this boundary explicit so a model-authored sentence cannot
	// silently become either a hard gate or a false proof claim.
	AcceptanceTests []string `json:"acceptance_tests,omitempty"`

	// VerificationProbes are optional, typed, bounded behavioural
	// checks the verify stage may execute when the project runner is
	// unavailable or its output cannot be parsed. They are not parsed
	// from acceptance_tests prose: the planner must emit this structured
	// lane explicitly, and run_tests consumes only the fields below.
	VerificationProbes []VerificationProbe `json:"verification_probes,omitempty"`

	// ProjectTestObservations bind exact behavior-contract IDs to a concrete
	// repository test file that the planner inspected or added. The declaration
	// is not proof by itself: run_tests may mint authority only when that exact
	// path belongs to a filesystem-derived TestSurface candidate and the exact
	// candidate command succeeds.
	ProjectTestObservations []ProjectTestObservation `json:"project_test_observations,omitempty"`

	// NativeTestRegistration is a controller-authorized read-only declaration,
	// independent from ordinary source edits and from probe-only proof plans.
	NativeTestRegistration *NativeTestRegistration `json:"native_test_registration,omitempty"`

	// BehaviorContracts is the write_analyzer contract snapshot visible when
	// this plan was emitted. It lets verify/probe coverage reference stable
	// atom IDs instead of re-reading mutable task prose after retries.
	BehaviorContracts []WriteBehaviorContract `json:"behavior_contracts,omitempty"`

	// BehaviorContractGeneration records controller/tool-owned authority for
	// the contract snapshot. It is never authored by the planner wire schema.
	// A verify-failure replan marks that fallback rows were rebuilt from the
	// active plan's acceptance tests, even when all of those tests deduplicate
	// against an explicit analyzer contract and no fallback row remains.
	BehaviorContractGeneration WriteBehaviorContractGeneration `json:"behavior_contract_generation,omitempty"`

	// SupersededBehaviorContracts is the controller-owned tombstone carrier of a
	// typed verify-failure replan (§40.23/§40.24): each retired id records its
	// typed reason, the evidence ids that authorized the retirement, and the
	// failed attempt identity, so cumulative verification scope cannot
	// reintroduce the id and a later reader can audit or reverse it. The
	// planner wire schema cannot author this field; attachWriteBehaviorContracts
	// is its only writer (census in internal/tool).
	SupersededBehaviorContracts []WriteBehaviorContractTombstone `json:"superseded_behavior_contracts,omitempty"`

	// SupersededBehaviorContractIDs is the derived id projection of
	// SupersededBehaviorContracts, kept for persisted-JSON compatibility: a
	// legacy plan carrying only this list resolves its ids as retired with
	// empty evidence. Readers go through SupersededWriteBehaviorContractTombstones.
	SupersededBehaviorContractIDs []string `json:"superseded_behavior_contract_ids,omitempty"`

	// CumulativeVerificationScope is a controller-owned snapshot of earlier
	// plans whose bytes are still present in the worktree after a replan. It is
	// deliberately separate from TargetPaths: apply must remain scoped to this
	// plan, while verify must also cover retained changes from earlier plans.
	// The controller rebuilds this field from durable typed workflow state; the
	// planner is never trusted as its authority.
	CumulativeVerificationScope *CumulativeVerificationScope `json:"cumulative_verification_scope,omitempty"`

	// TargetPaths is the declared write scope — the set of files
	// the apply stage is allowed to modify. Populated from Changes
	// but also stored independently so the apply-stage pre-flight
	// (W1 enforcer) can refuse to run if a ChangeUnit's patch
	// reaches outside this list.
	TargetPaths []string `json:"target_paths"`

	// AppliedPaths is the subset of TargetPaths that the coder
	// actually landed in the worktree (commit 42 P0). Persisted
	// at apply-post-hook time so /plan show on a partially_applied
	// plan can render WHICH files landed and which didn't —
	// pre-commit-42 only Status=partially_applied was visible
	// and the operator had no way to tell the work distribution
	// from a glance. AppliedPaths == TargetPaths on a fully-
	// applied plan; AppliedPaths is a proper subset on
	// partially_applied; empty on applied_failed (zero units
	// landed).
	AppliedPaths []string `json:"applied_paths,omitempty"`

	// Status transitions — see the PlanStatus* constants above.
	// Legal values: pending_approval, applied_pending_verify, applied,
	// applied_failed, verify_failed, unverified, partially_applied,
	// blocked, no_change_required, rejected, merged. Approval itself is
	// tracked by Approval, not by a separate status string.
	Status string `json:"status"`

	// PersistenceKind preserves a producer-validated proof-only payload across
	// verification/status changes. It is not an approval or execution capability
	// and is never requested from the planner. Ordinary plans omit it.
	PersistenceKind string `json:"persistence_kind,omitempty"`

	// AppliedCommitSHA is the git commit SHA produced inside the
	// worktree after all ChangeUnits applied successfully. Empty
	// while Status != "applied". B0 worktree-as-dry-run design:
	// this SHA lives inside the worktree, never cherry-picked to
	// main repo automatically — the user is responsible for merging.
	AppliedCommitSHA string `json:"applied_commit_sha,omitempty"`

	// ApplyCheckpoint is the typed outcome record of the post-apply
	// checkpoint commit that backs the durable delivery surface
	// (refs/codrax/applied/<plan-id>). A failed checkpoint means the
	// applied bytes exist ONLY in the live worktree — /merge-by-ref
	// and cherry-pick guidance would deliver a broken subset — so the
	// failure must be typed and disclosed, never a log-only WARN
	// (eval-audit 20260719 GAP-2). Per the completion-gate ownership
	// ruling it does not hard-block the workflow; it feeds the user
	// disclosure surfaces.
	ApplyCheckpoint *ApplyCheckpointRecord `json:"apply_checkpoint,omitempty"`

	// WorktreePath is the absolute path of the git worktree the
	// apply stage ran in. Left on disk for user inspection after
	// --mode=write --write-phase=apply finishes; cleaned up by the next
	// worktree.PruneDeadSessions startup reap or explicit REPL
	// /discard.
	WorktreePath string `json:"worktree_path,omitempty"`

	// WorktreeBaseSHA is the commit the write worktree was cut from — the
	// analysis tree every evidence_ref line refers to — and
	// WorktreeBaseDirtyPaths the tracked paths that were dirty in the main
	// checkout at that moment. Lifecycle metadata (not part of
	// PlanFingerprint), persisted so a preserved-worktree re-verify binds
	// source witnesses to the same base instead of guessing (V5-1).
	WorktreeBaseSHA        string   `json:"worktree_base_sha,omitempty"`
	WorktreeBaseDirtyPaths []string `json:"worktree_base_dirty_paths,omitempty"`

	// CreatedAt is the plan emission timestamp (wall clock).
	// Serves as the tie-breaker when PlanStore.List sorts plans.
	CreatedAt time.Time `json:"created_at"`

	// AppliedAt is set when the apply stage commits successfully.
	// Empty while Status != "applied".
	AppliedAt *time.Time `json:"applied_at,omitempty"`

	// MergedAt is set when /merge folds the worktree commit(s)
	// back into the main repo. Empty while Status != "merged".
	// Stamped together with Status = PlanStatusMerged in
	// PlanStore.Settle so the lifecycle stays explicit.
	MergedAt *time.Time `json:"merged_at,omitempty"`

	// RejectedAt is set when /reject (or PlanStore.Settle with
	// PlanStatusRejected) closes the plan as discarded. Empty
	// while Status != "rejected".
	RejectedAt *time.Time `json:"rejected_at,omitempty"`

	// RejectionReason carries the user's free-form note from
	// /reject [reason]. Empty when no reason was supplied or
	// Status != "rejected".
	RejectionReason string `json:"rejection_reason,omitempty"`

	// Approval records the latest deterministic write approval decision for
	// this exact plan fingerprint. A stale fingerprint never authorizes apply.
	Approval *WriteApprovalRecord `json:"approval,omitempty"`

	// PlanCritique is the optional pre-apply review text produced
	// by the plan_critic agent (commit 4 P1-F). Persisted onto
	// the plan so /plan show can render the critique even after a
	// REPL restart (the in-memory Mutable.PlanCritique slot is
	// per-Run; without persistence /plan show would lose the
	// review on every new session). Empty when the critic was
	// disabled or produced no risks.
	PlanCritique string `json:"plan_critique,omitempty"`

	// PatchReview is the post-apply typed review of the actual applied effect
	// against the active plan/slice scope. It is lifecycle audit metadata and
	// is deliberately excluded from PlanFingerprint.
	PatchReview *PatchReviewRecord `json:"patch_review,omitempty"`

	// PatchEffect is the typed factual view of the actual applied diff captured
	// from the worktree/applied commit. It is lifecycle/evidence metadata and
	// is deliberately excluded from PlanFingerprint.
	PatchEffect *PatchEffectRecord `json:"patch_effect,omitempty"`

	// LocalizationReview is the typed owner-boundary support review for the
	// plan's production source paths against prior localization context. It is
	// lifecycle/handoff metadata and is deliberately excluded from
	// PlanFingerprint.
	LocalizationReview *SourceLocalizationReview `json:"localization_review,omitempty"`

	// OwnerAnchors are the ranked typed owner/support anchors selected for this
	// plan from prior localization context. They explain which read/write
	// evidence justified the plan's source-owner surface. Lifecycle/audit
	// metadata only; deliberately excluded from PlanFingerprint.
	OwnerAnchors []OwnerAnchorViewItem `json:"owner_anchors,omitempty"`

	// ImpactObligations are the typed downstream obligations derived from the
	// plan's declared changes, dependencies, contracts, symbols, and probes.
	// They are advisory handoff/confidence inputs, not hard approval authority,
	// and are excluded from PlanFingerprint.
	ImpactObligations *ImpactObligationSet `json:"impact_obligations,omitempty"`

	// ImpactAnalysis is the durable first-class impact result derived from the
	// actual patch effect, plan contracts/probes, and repository graph. It is
	// the source for controller/verifier scheduling and Patch Critic semantic
	// coverage. ImpactObligations remains its compact compatibility projection.
	// Both are lifecycle metadata and are excluded from PlanFingerprint.
	ImpactAnalysis *ImpactAnalysisResult `json:"impact_analysis,omitempty"`

	// UnvalidatedReasons lists pre-apply static-check stages that
	// were skipped because their toolchain was unavailable (e.g.
	// "rust:cargo not in PATH", "java/maven:mvn not in PATH").
	// Populated by emit_change_plan's dry-build helpers when a
	// language-specific helper bails out on toolchain absence.
	// /plan show renders these as a "· unvalidated stages" warning
	// so the operator knows the plan reached apply with one or
	// more languages skipped — distinct from "validated and
	// passed" which would have an empty list. nil/empty means
	// every applicable stage ran.
	UnvalidatedReasons []string `json:"unvalidated_reasons,omitempty"`

	// WriteAnalysisIR is the pinned snapshot of the write-mode
	// analyzer's output that drove this plan (commit 9 #3).
	// Persisted on the plan so a subsequent Run (e.g. /approve
	// invoking apply-mode against this plan, or /approve --retry
	// after a partial apply) reuses the SAME IR instead of
	// re-dispatching write_analyzer and producing a (possibly
	// drifted) second classification. The orchestrator seeds
	// Mutable.WriteAnalysisIR from this slot at apply-stage entry
	// when present, falling through to a fresh write_analyzer
	// dispatch only when the slot is empty (legacy plans / pure
	// /mode write flow). Pointer rather than embed so plans
	// emitted before commit 9 stay JSON-compatible (omitempty
	// elides the field on disk).
	WriteAnalysisIR *WriteAnalysisIR `json:"write_analysis_ir,omitempty"`

	// PhaseGroupID, when non-empty, ties this plan to a parent
	// PlanGroup created by stage II's runPhaseGroup. Empty for
	// single-phase plans (back-compat — every plan emitted
	// before commit 18 has this empty). Lets /phase show
	// cross-link to the per-plan file; lets /merge / /reject
	// recognise that a plan is part of a multi-phase group and
	// route differently.
	PhaseGroupID string `json:"phase_group_id,omitempty"`

	// PhaseIndex is the 0-based position of this plan within
	// the parent PlanGroup.Phases slice. Meaningless when
	// PhaseGroupID is empty (zero value matches the absence
	// signal at PhaseGroupID=="").
	PhaseIndex int `json:"phase_index,omitempty"`
}

// ApplyCheckpointRecord is the typed outcome of the post-apply warm-retry
// checkpoint commit — the commit that becomes refs/codrax/applied/<plan-id>,
// i.e. the durable delivery surface for /merge-by-ref and cherry-pick.
// Every field is projected from git command outcomes, never from model
// prose. CommitError / TagError non-empty means the delivery surface is
// broken or incomplete and the user-facing landing guidance must say so
// (typed disclosure, not WARN-only — eval-audit 20260719 GAP-2).
type ApplyCheckpointRecord struct {
	// CommitSHA is the checkpoint commit inside the worktree. Empty when
	// the commit failed.
	CommitSHA string `json:"commit_sha,omitempty"`

	// RecoveryRef is the main-repo ref pinned to CommitSHA
	// (refs/codrax/applied/<plan-id>). Empty when tagging failed or was
	// never attempted.
	RecoveryRef string `json:"recovery_ref,omitempty"`

	// CommittedPaths are the repo-relative paths staged into the
	// checkpoint (the applied set actually delivered).
	CommittedPaths []string `json:"committed_paths,omitempty"`

	// SkippedGhostPaths are planned paths that were neither on disk nor
	// tracked at checkpoint time (planned-but-never-applied). They are
	// informational: skipping them is what KEEPS the applied bytes in
	// the durable chain.
	SkippedGhostPaths []string `json:"skipped_ghost_paths,omitempty"`

	// CommitError / TagError carry the git failure text when the
	// checkpoint commit or the recovery-ref tag failed.
	CommitError string `json:"commit_error,omitempty"`
	TagError    string `json:"tag_error,omitempty"`

	// Partial marks a checkpoint minted on a partially_applied
	// failure (PIB-W2 W-3): the commit preserves the units that DID
	// land so their bytes survive the failure-path worktree discard,
	// but it is a recovery/audit anchor, NOT a deliverable — /merge
	// and every success-lane consumer must treat a Partial checkpoint
	// as non-mergeable (plan.AppliedCommitSHA is deliberately left
	// unset on this lane as the second lock).
	Partial bool `json:"partial,omitempty"`

	At time.Time `json:"at,omitempty"`
}

// DeliveryBroken reports whether the durable delivery surface for this
// plan is unusable or incomplete: the checkpoint commit failed, or the
// recovery ref could not be pinned. Used by the render layer to swap
// the cherry-pick landing guidance for an explicit warning.
func (r *ApplyCheckpointRecord) DeliveryBroken() bool {
	if r == nil {
		return false
	}
	return strings.TrimSpace(r.CommitError) != "" || strings.TrimSpace(r.TagError) != ""
}

// PlanFingerprint returns a deterministic hash of the apply-relevant plan
// fields. It deliberately excludes lifecycle/handoff fields (Status, AppliedAt,
// WorktreePath, Approval, critique, patch review/effect, impact analysis)
// so persisting status/approval/context metadata does not invalidate the
// approved payload, while any change to requested file operations or test
// obligations does.
func PlanFingerprint(plan *ChangePlan) string {
	if plan == nil {
		return ""
	}
	payload := struct {
		ID                      string                   `json:"id"`
		Request                 string                   `json:"request,omitempty"`
		Summary                 string                   `json:"summary,omitempty"`
		Changes                 []FileChange             `json:"changes"`
		AcceptanceTests         []string                 `json:"acceptance_tests,omitempty"`
		VerificationProbes      []VerificationProbe      `json:"verification_probes,omitempty"`
		ProjectTestObservations []ProjectTestObservation `json:"project_test_observations,omitempty"`
		CommandBindings         []WriteBehaviorContract  `json:"command_bindings,omitempty"`
		TargetPaths             []string                 `json:"target_paths"`
		PhaseGroupID            string                   `json:"phase_group_id,omitempty"`
		PhaseIndex              int                      `json:"phase_index,omitempty"`
	}{
		ID:                      plan.ID,
		Request:                 plan.Request,
		Summary:                 plan.Summary,
		Changes:                 append([]FileChange(nil), plan.Changes...),
		AcceptanceTests:         append([]string(nil), plan.AcceptanceTests...),
		VerificationProbes:      append([]VerificationProbe(nil), plan.VerificationProbes...),
		ProjectTestObservations: append([]ProjectTestObservation(nil), plan.ProjectTestObservations...),
		TargetPaths:             append([]string(nil), plan.TargetPaths...),
		PhaseGroupID:            plan.PhaseGroupID,
		PhaseIndex:              plan.PhaseIndex,
	}
	// Preserve legacy fingerprints without independent commands. The process
	// spec, channel ownership and exact comparator are reviewed together.
	for _, contract := range ChangePlanVerificationBehaviorContracts(plan) {
		if contract.CommandObservation != nil || contract.IndependentFunctions != nil {
			payload.CommandBindings = append(payload.CommandBindings, contract)
		}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// VerificationProbe is a bounded, structured behavioural check attached to a
// ChangePlan. The executor is language-tagged and provider-backed so small
// local behaviour checks can run without parsing natural-language
// acceptance_tests or opening an arbitrary shell-command escape hatch.
type VerificationProbe struct {
	ID             string   `json:"id,omitempty"`
	Language       string   `json:"language"`
	WorkingDir     string   `json:"working_dir,omitempty"`
	Code           string   `json:"code"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	ExpectedStdout []string `json:"expected_stdout,omitempty"`
	ContractRefs   []string `json:"contract_refs,omitempty"`
	PlacementRefs  []string `json:"placement_refs,omitempty"`
	// ChangedSymbolRefs carries typed changed identities. Language-level
	// symbols remain bare (Axis.convert); file/module identities use the
	// path:<repo-relative-file> form.
	ChangedSymbolRefs      []string `json:"changed_symbol_refs,omitempty"`
	ExpectsBaselineFailure bool     `json:"expects_baseline_failure,omitempty"`
}

// ProjectTestObservation is a planner-authored, typed claim that one concrete
// project-test assertion directly observes the listed behavior contracts. It
// keeps the semantic claim separate from execution authority: the verifier
// requires an exact filesystem-derived test-surface membership edge, a
// successful matching command, and the same assertion-scoped result identity
// before any contract_ref is marked satisfied. No test source, runner prose,
// task prose, or model answer is scanned to infer this relation.
type ProjectTestObservation struct {
	ID             string   `json:"id"`
	TestPath       string   `json:"test_path"`
	AssertionSuite string   `json:"assertion_suite"`
	AssertionID    string   `json:"assertion_id"`
	ContractRefs   []string `json:"contract_refs"`
}

// CumulativeVerificationScope carries only verification inputs retained from
// earlier still-applied plans. The active plan's own paths, contracts and
// probes remain in their ordinary fields and are combined by the helpers
// below. SourcePlanIDs make the provenance auditable without parsing prose.
type CumulativeVerificationScope struct {
	SourcePlanIDs []string `json:"source_plan_ids,omitempty"`
	// AppliedSources are controller-owned retained delivery identities only;
	// they neither expand apply scope nor carry any previous execution result.
	AppliedSources          []VerificationDeliverySnapshot `json:"applied_sources,omitempty"`
	TargetPaths             []string                       `json:"target_paths,omitempty"`
	BehaviorContracts       []WriteBehaviorContract        `json:"behavior_contracts,omitempty"`
	VerificationProbes      []VerificationProbe            `json:"verification_probes,omitempty"`
	ProjectTestObservations []ProjectTestObservation       `json:"project_test_observations,omitempty"`
}

// FileChange describes one file-level modification the apply stage
// will execute. ChangePlan.Changes is an ordered list; apply_patch
// consumes one FileChange per Execute invocation.
//
// B0 skeleton uses "write_file" / "create" / "delete" semantics.
// B2 extends with unified-diff / line-range patch (open question #2:
// coder emit-once vs per-unit).
type FileChange struct {
	// Path is repo-relative; must be a prefix match of a
	// ChangePlan.TargetPaths entry or apply rejects (W1 enforcer).
	Path string `json:"path"`

	// Kind is the change type. Legal values:
	//   - "create": new file; NewContent is the full file body
	//   - "modify": overwrite file; NewContent is the full file body
	//   - "delete": remove the file; NewContent is ignored
	//   - "patch":  apply unified diff in Patch field
	//   - "rename": move file from Path to NewPath; NewContent ignored
	//               (a follow-on modify entry can edit the file at its
	//                new location). Git auto-detects the rename based
	//                on content similarity, preserving blame / history.
	Kind string `json:"kind"`

	// NewContent is the full file body for create/modify. Empty for
	// delete / rename. Unset for patch.
	NewContent string `json:"new_content,omitempty"`

	// Patch is the unified-diff payload for kind="patch".
	Patch string `json:"patch,omitempty"`

	// Edits is the structured-edit alternative for kind="patch".
	// Planner may use it for localized line operations instead of
	// hand-writing a unified diff. The tool layer deterministically
	// compiles Edits against current file bytes into Patch before
	// validation/apply. Raw Patch remains available for complex diffs.
	Edits []StructuredEdit `json:"edits,omitempty"`

	// NewPath is the destination path for kind="rename". Repo-
	// relative, must not collide with any existing file in the
	// worktree or with another change's Path / NewPath. Empty for
	// every other kind. Validation (emit_change_plan):
	//  - rename requires NewPath non-empty
	//  - the old Path must exist in the repo
	//  - the new NewPath must not yet exist
	//  - cross-change collision: NewPath cannot equal another
	//    entry's Path OR NewPath
	NewPath string `json:"new_path,omitempty"`

	// Rationale is the planner's prose explanation for WHY this
	// specific file needs this specific change. Rendered in the
	// approval UI per-file. 1-3 sentences typical.
	Rationale string `json:"rationale"`

	// DependsOn is the list of repo-relative paths of OTHER changes
	// in the same plan that MUST apply before this one. Empty slice
	// means "no explicit ordering" — the apply stage walks plan.
	// Changes in declaration order. Typical shape: a create(X) that
	// must land before modify(Y) where Y imports X.
	//
	// Validation (B1, emit_change_plan.Execute):
	//  - every entry must appear as another Changes[].Path
	//  - no cycles (DFS rejects circular depends_on graph)
	//  - one-change-per-file constraint means each DependsOn entry
	//    unambiguously identifies its target ChangeUnit
	//
	// Apply-stage uses DependsOn to drive a topological sort so
	// LLM-emitted per-unit apply_patch calls satisfy ordering
	// constraints even when the LLM picks a different emission
	// order. The W1 invariant (apply_patch.Execute) double-checks
	// at runtime that every DependsOn target is already in
	// WriteClosure.AppliedSet before the tool accepts the unit.
	DependsOn []string `json:"depends_on,omitempty"`

	// Apply records the actual apply engine/outcome for this change.
	// It is populated by apply_patch after the plan is approved and
	// written back to the plan artifact for audit. Planner-authored
	// plans leave this empty.
	Apply *FileChangeApplyRecord `json:"apply,omitempty"`
}

// FileChangeApplyRecord is the per-change apply audit trail. Source
// describes the plan payload shape; Engine describes the executor that
// actually touched bytes in the worktree.
type FileChangeApplyRecord struct {
	Status    string    `json:"status"`
	Source    string    `json:"source,omitempty"`
	Engine    string    `json:"engine,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	AppliedAt time.Time `json:"applied_at,omitempty"`
}

// StructuredEdit is a structured edit inside a single existing file.
// Line numbers are 1-based and refer to the file bytes read by the validator
// before any edit in this list is applied. Multiple edits in one FileChange are
// composed deterministically after overlap checks.
type StructuredEdit struct {
	// Kind is one of replace, delete, insert_before, insert_after,
	// insert_at_eof, insert_before_final_brace.
	Kind string `json:"kind"`

	// StartLine is required for line-addressed kinds. For replace/delete it
	// is the first line in the inclusive range. For insert_before/insert_after
	// it is the anchor line. It is ignored for insert_at_eof and
	// insert_before_final_brace.
	StartLine int `json:"start_line"`

	// EndLine is the inclusive 1-based last line for replace/delete;
	// omitted (0) it defaults to StartLine (single-line edit). Ignored
	// for insert kinds.
	EndLine int `json:"end_line,omitempty"`

	// Content is inserted or used as replacement text for insert/replace.
	// It may contain multiple lines and is preserved byte-for-byte.
	Content string `json:"content,omitempty"`

	// OldText optionally carries the exact original bytes expected at the
	// target range or insertion anchor. When set, the builder rejects stale
	// context instead of relying on line numbers alone.
	OldText string `json:"old_text,omitempty"`
}

// ChangeReport is the Verify stage's output — a structured summary
// of what passed, what failed, and any performance impact. Written
// alongside the plan JSON as .codrax/plans/<plan-id>.report.json so
// the verify outcome is recoverable across process restarts.
//
// Consumed by the write-mode ChangeReport rendering path: the
// finalize stage reads this file and renders a user-visible
// AnswerDocument describing the change and its test outcome.
type ChangeReport struct {
	FunctionRelations    []FunctionRelationReceipt    `json:"function_relations,omitempty"`
	IndependentExecution *IndependentExecutionReceipt `json:"independent_execution,omitempty"`

	// Read-only cumulative projection: a current native registration cannot
	// borrow these exact contract refs from another report. Never persisted.
	verificationExcludedContractRefs map[string]bool

	// PlanID names the ChangePlan this report corresponds to.
	// One-to-one: a single plan produces zero-or-one report.
	PlanID string `json:"plan_id"`

	// Channel records which scheduler lane produced the report. Hard workflow
	// decisions must only treat post_apply_verify reports as authoritative.
	// Planner probes are useful context, but they describe the pre-apply state
	// and must never drive finish/replan routing for the active batch.
	Channel ChangeReportChannel `json:"channel,omitempty"`

	// PhaseGroupID + PhaseIndex carry the multi-phase coordinates
	// when this report belongs to a stage II phase plan (commit
	// 32 schema gap fix). Both empty/zero on single-phase reports.
	// /history can group consecutive reports by PhaseGroupID
	// instead of rendering them as flat unrelated rows; without
	// these the multi-phase clustering signal lives only on
	// ChangePlan and reports look like 5 unrelated tasks.
	PhaseGroupID string `json:"phase_group_id,omitempty"`
	PhaseIndex   int    `json:"phase_index,omitempty"`

	// TestResults is the verify stage's assertion-level outcomes,
	// one entry per test case / assertion. Derived from run_tests
	// output by the language-specific parser (B3 open question #4).
	TestResults []TestResult `json:"test_results"`

	// MetricDeltas records before-vs-after measurements the verify
	// stage captured (benchmark output, lint counts, coverage
	// changes). Key naming is free-form; consumers grep for
	// specific metric names they care about.
	MetricDeltas map[string]MetricDelta `json:"metric_deltas,omitempty"`

	// Passed is the overall verdict: true iff every TestResult
	// entry has Passed=true and no MetricDelta regressed past its
	// configured threshold. Read by CritNoRegression evaluator.
	Passed bool `json:"passed"`

	// VerificationStatus is the scheduler-facing verdict for the verify
	// attempt. Passed remains the assertion aggregate for compatibility; this
	// field distinguishes "all executed assertions passed" from "no
	// authoritative local verification was available" (missing runner, parser
	// failure, or zero executed tests).
	VerificationStatus VerificationStatus `json:"verification_status,omitempty"`

	// BuildFailed is true when the test harness short-circuited
	// because the build/compile step failed before any test could
	// run. evalTestsPass uses this as a top-level fast-fail so
	// "tests_pass: 1 of 1 tests failed: java-build" doesn't show up
	// as the rejection reason — operators get a clear "build failed
	// before tests ran" message instead. Always true for
	// TestResults that contain a TestResultKindBuildError entry.
	BuildFailed bool `json:"build_failed,omitempty"`

	// FailureSummary is a human-readable explanation when
	// Passed=false. Rendered in the user-visible AnswerDocument.
	// Empty when Passed=true.
	FailureSummary string `json:"failure_summary,omitempty"`

	// FailureSummaryBlobRef is the blob path produced by run_tests
	// for complete runner output: large output is offloaded via
	// tool.StoreBlob, and failed verification also persists short output.
	// Empty when no blob was created. The planner can call
	// read_file with this path to page the complete content via
	// offset/limit — Module D's "feed complete error to model"
	// guarantee. Never used as the FailureSummary itself; the
	// inline FailureSummary stays the readable preview, the blob
	// ref is the full original.
	FailureSummaryBlobRef string `json:"failure_summary_blob_ref,omitempty"`

	// FailureReasonCode is a bounded, typed subreason for unavailable or
	// failed verification states. It refines FailureKind for controller /
	// replan handoff without requiring any consumer to parse FailureSummary
	// prose. Examples: pytest_import_startup_error,
	// pytest_json_report_missing, pytest_collection_error_no_cases.
	FailureReasonCode string `json:"failure_reason_code,omitempty"`

	// VerificationDiagnostics is the normalized diagnostic lane for verify
	// evidence that should survive across controller/planner/verifier
	// handoff, even when it is not the report's primary FailureReasonCode.
	// Examples include a bounded verification_probe authoring error followed
	// by a project-suite parser error, or a missing runner before a fallback
	// candidate runs. Items are derived from typed command/probe outcomes,
	// never from model prose.
	VerificationDiagnostics []VerificationDiagnostic `json:"verification_diagnostics,omitempty"`

	// VerificationConfidence records why a local verdict should or should not
	// be treated as strong evidence. This lane is separate from pass/fail:
	// missing pytest can leave delivery unverified without being a code
	// failure, while a passing probe can still be low-confidence when it does
	// not cover required behavior contracts or changed symbols. Records are
	// derived from ChangePlan probes/contracts, command outcomes, and typed
	// diagnostics; they are never inferred from model prose.
	VerificationConfidence []VerificationConfidenceRecord `json:"verification_confidence,omitempty"`

	// RegressionAssertions lists test AssertionIDs the verifier LLM
	// classified as "passed in baseline, fails now — caused by this
	// plan". Authoritative for evalNoRegression — populated by
	// emit_test_results when the verifier explicitly classifies
	// failures, falling back to a baseline-vs-current diff in
	// run_tests_parsers when the LLM doesn't. Empty when
	// BaselineReport is absent (regression check skipped).
	RegressionAssertions []string `json:"regression_assertions,omitempty"`

	// PreexistingAssertions lists test AssertionIDs that failed
	// in BOTH baseline AND current — unrelated to this plan.
	// Surfaced in the answer document so the operator knows which
	// failures predate the change. Populated alongside
	// RegressionAssertions by emit_test_results / run_tests_parsers.
	PreexistingAssertions []string `json:"preexisting_assertions,omitempty"`

	// FixedAssertions lists test AssertionIDs that failed in
	// baseline but pass now — a side-benefit of the plan. Bonus
	// signal; not used by any criterion but rendered to the user.
	FixedAssertions []string `json:"fixed_assertions,omitempty"`

	// NoTestsRunners records runner names with one or more invocations that
	// completed without direct test cases (e.g. pytest exit code 5, jest
	// "no tests found", go test ./... with no _test.go files). The
	// list is intentionally separate from FailureSummary so the
	// verifier evaluator can keep Passed=true while still surfacing
	// the local no-test observation to the LLM / operator. A runner may also
	// have successful assertions from another invocation or working directory;
	// this lossy census is not a whole-report verdict. ExecutedCommands keeps
	// the individual scope. An empty census does not prove any execution.
	//
	// Provenance: a Python-script-in-a-Go-repo apply triggered the
	// verify→plan retry loop because parsePytestJSONReport mapped exit
	// 5 ("no tests collected") to Passed=false; the planner then
	// hallucinated a test_*.py file to "fix" the absent suite. Making
	// "zero tests discovered" a first-class signal across all 12
	// runners stops the parser from inventing failures and lets the
	// verifier prompt drive a syntax-only fallback when appropriate.
	NoTestsRunners []string `json:"no_tests_runners,omitempty"`

	// FailureKind classifies terminal failed and unavailable states so
	// the verify→plan retry hint can surface resource exhaustion,
	// missing runners, parser dead-ends, and no-test outcomes distinctly
	// from a normal red test ("tests_failed"). Empty + Passed=false
	// defaults to "tests_failed". Set by run_tests when the
	// SupervisedRun exit kind is timeout / OOM / cpu_limit, and preserved
	// through merge/qualify so the heuristic hint reads it before the
	// planner re-dispatches.
	//
	// Provenance: the OOM-killed pytest event (RSS 2.47 GiB after 9 h
	// of CPU) demonstrated that a generic "tests failed" hint sends
	// the planner re-deriving the same bug from the same noisy
	// stderr; surfacing the resource-exhaustion signal explicitly
	// gives it a corrective direction the symptoms alone don't.
	FailureKind FailureKind `json:"failure_kind,omitempty"`

	// ExecutedCommands records each verification command this report's
	// run executed — or decided not to execute — with typed provenance
	// and exit data. Durable command evidence for audit and for the
	// verify-failure replan handoff; never derived from prose.
	ExecutedCommands []ExecutedCommand `json:"executed_commands,omitempty"`

	// ExistingTestExecutions are bounded, tool-owned native invocation receipts
	// for explicit run_existing_test requirements in the pinned request IR.
	ExistingTestExecutions []ExistingTestExecutionReceipt `json:"existing_test_executions,omitempty"`
	// At most MaxRegisteredSourceComparisons. Tool-owned, no source bytes or
	// model-supplied observations; older reports have no retained-file witness.
	RegisteredSourceComparisons []RegisteredSourceComparison `json:"registered_source_comparisons,omitempty"`

	// WorktreeAudit is the git-owned before/after integrity audit for the
	// verification command surface. It is deliberately independent from the
	// test verdict: a project runner may pass while creating an untracked build
	// artifact. Tracked drift fails verification; newly-created untracked files
	// remain visible as retained side effects but are never deleted implicitly.
	// Existing untracked paths are part of the baseline and are not attributed
	// to the current verification run.
	WorktreeAudit *VerificationWorktreeAudit `json:"worktree_audit,omitempty"`

	// ChangedPathCoverage is the per-source-path verification authority
	// ledger. A report cannot be a verified pass while a recognized changed
	// source path remains uncovered. Coverage is derived from typed runner
	// language/scope, exact source-check paths, or path-bound verification
	// probes; command text and natural-language summaries are never scanned.
	ChangedPathCoverage []ChangedPathVerificationCoverage `json:"changed_path_coverage,omitempty"`

	// TestSurface is the typed runnable-candidate inventory computed
	// before command selection for this run. Persisted with the report
	// so a failed attempt keeps the full decision context (what else
	// could have run), and so replan can suggest the next candidate.
	TestSurface *TestSurface `json:"test_surface,omitempty"`

	// GeneratedAt is the verify-stage completion timestamp.
	GeneratedAt time.Time `json:"generated_at"`
}

type ChangeReportChannel string

const (
	ChangeReportChannelPlannerProbe    ChangeReportChannel = "planner_probe"
	ChangeReportChannelPostApplyVerify ChangeReportChannel = "post_apply_verify"
)

type VerificationStatus string

const (
	VerificationStatusPassed      VerificationStatus = "passed"
	VerificationStatusFailed      VerificationStatus = "failed"
	VerificationStatusUnavailable VerificationStatus = "unavailable"
)

// FailureKind tags ChangeReport.FailureSummary so consumers can route
// the retry-hint narrative on the cause rather than the symptom.
type FailureKind string

const (
	// FailureKindTestsFailed — at least one test reported red but
	// the run completed within resource budget. Default when
	// Passed=false and no other kind applies.
	FailureKindTestsFailed FailureKind = "tests_failed"

	// FailureKindBuildFailure — the build/compile step failed before
	// any test could run. Same case BuildFailed=true tracks; this
	// kind exists so Passed=false can be classified by a single field.
	FailureKindBuildFailure FailureKind = "build_failure"

	// FailureKindPreexistingBuildFailure — the build/compile step failed, but
	// every structured file:line build diagnostic was proven to be outside the
	// current ChangePlan changed-line surface. This is unavailable local
	// verification, not evidence that the current patch is broken.
	FailureKindPreexistingBuildFailure FailureKind = "preexisting_build_failure"

	// FailureKindTimeout — wall-clock timeout fired before the test
	// run completed. The supervisor SIGKILLed the entire process
	// tree.
	FailureKindTimeout FailureKind = "timeout"

	// FailureKindOOM — kernel OOM-killed a process in the tree
	// (Unix exit 137 / signal SIGKILL classified by the supervisor)
	// or a JobObject memory limit fired (Windows). Most common cause
	// is unbounded allocation in test code; planner retry must
	// revise the test approach, not the production code.
	FailureKindOOM FailureKind = "oom"

	// FailureKindCPULimit — RLIMIT_CPU (Unix SIGXCPU) or
	// PerJobUserTimeLimit (Windows) fired. Distinct from Timeout
	// because the wall-clock budget may not have been reached;
	// CPU-time is what burned out. Common cause: infinite loop
	// without sleep/yield.
	FailureKindCPULimit FailureKind = "cpu_limit"

	// FailureKindCrash — process exited unexpectedly (segfault,
	// internal panic) without producing a parseable test report.
	// Reserved; not yet emitted by run_tests.
	FailureKindCrash FailureKind = "crash"

	// FailureKindRunnerMissing — the test runner binary itself is
	// not installed in the execution environment (e.g. `pytest:
	// command not found`, exit 127). Distinct from BuildFailure
	// (the runner ran but the project failed to build) and from
	// TestsFailed (the runner ran tests that reported red). Set
	// when the supervised process exits 127 with stderr containing
	// "command not found" / "executable file not found" / "No such
	// file or directory" patterns from sh / bash / Windows cmd.
	//
	// Retry policy: the verify→plan loop SKIPS retry on this kind.
	// Re-running the planner cannot fix a missing tool — only the
	// operator's environment can. The user-facing message names the
	// missing binary + a per-runner install hint; downstream
	// consumers (REPL, CLI exit code) treat this as a terminal
	// environment error rather than a plan defect.
	FailureKindRunnerMissing FailureKind = "runner_missing"

	// FailureKindParserError — the runner executed but Codrax could not
	// obtain the structured report required for an authoritative verdict
	// (for example pytest aborted during collection before
	// pytest-json-report wrote its file). This is a verifier/tooling or
	// environment compatibility gap, not evidence that the code patch is
	// wrong. Treat it as terminal unverified for the local run so the
	// planner does not chase infrastructure noise.
	FailureKindParserError FailureKind = "parser_error"

	// FailureKindVerificationIncomplete means verification commands may have
	// passed, but their typed language/path authority did not cover every
	// recognized changed source path. This is an unverified local result, not
	// evidence that the patch is behaviorally wrong.
	FailureKindVerificationIncomplete FailureKind = "verification_incomplete"

	// FailureKindNoTests — the selected runner completed or was skipped
	// cleanly but produced no executable tests for this plan. This is an
	// unavailable local verification signal, not proof of code failure.
	// The report may keep Passed=true for legacy no-test parser
	// compatibility; consumers must rely on VerificationStatus and this
	// typed reason rather than the legacy boolean alone.
	FailureKindNoTests FailureKind = "no_tests"

	// FailureKindVerificationSideEffect means the verification command changed
	// tracked worktree state after the apply checkpoint. The test assertion may
	// itself have passed, but the verifier cannot sign a clean post-apply tree.
	// This is derived from git status/fingerprints, never runner prose.
	FailureKindVerificationSideEffect FailureKind = "verification_side_effect"
)

// VerificationWorktreeAuditStatus classifies the post-run worktree surface.
type VerificationWorktreeAuditStatus string

const (
	VerificationWorktreeAuditClean                VerificationWorktreeAuditStatus = "clean"
	VerificationWorktreeAuditUntrackedSideEffects VerificationWorktreeAuditStatus = "untracked_side_effects"
	VerificationWorktreeAuditTrackedDrift         VerificationWorktreeAuditStatus = "tracked_drift"
	// VerificationWorktreeAuditTrackedDriftDisclosed (V5-2): every tracked
	// drift row was owned by a disclosed side-effect class and every lockfile
	// owner's locked re-verify passed; the verdict stands and the rows are
	// disclosed, not committed, not auto-reverted.
	VerificationWorktreeAuditTrackedDriftDisclosed VerificationWorktreeAuditStatus = "tracked_drift_disclosed"
	VerificationWorktreeAuditUnavailable           VerificationWorktreeAuditStatus = "unavailable"
)

// VerificationWorktreeEffectKind is a structure-owned filesystem delta.
type VerificationWorktreeEffectKind string

const (
	VerificationWorktreeEffectUntrackedCreated VerificationWorktreeEffectKind = "untracked_created"
	VerificationWorktreeEffectTrackedChanged   VerificationWorktreeEffectKind = "tracked_changed"
)

// VerificationWorktreeEffect records one path whose git-visible state changed
// while verification ran. Ownership remains unproven for untracked artifacts;
// Codrax therefore retains and discloses them rather than deleting them.
type VerificationWorktreeEffect struct {
	Path         string                         `json:"path"`
	Kind         VerificationWorktreeEffectKind `json:"kind"`
	BeforeStatus string                         `json:"before_status,omitempty"`
	AfterStatus  string                         `json:"after_status,omitempty"`
	Ownership    string                         `json:"ownership,omitempty"`
	Action       string                         `json:"action,omitempty"`
	// V5-2 (append-only): typed owner class, the executed runner that owns
	// it (lockfile / formatter lanes) and what the gate did with the row.
	DriftClass      VerificationWorktreeDriftClass        `json:"drift_class,omitempty"`
	OwnerRunner     string                                `json:"owner_runner,omitempty"`
	OwnerWorkingDir string                                `json:"owner_working_dir,omitempty"`
	Disposition     VerificationWorktreeEffectDisposition `json:"disposition,omitempty"`
	// LockfileFixedPoint (F-run-tests fold-in, append-only): the typed
	// fixed-point witness state of a dependency_lockfile_refresh row —
	// proven / disproven / unproven_* — read by every disclosure surface;
	// empty for rows of other classes.
	LockfileFixedPoint VerificationLockfileFixedPoint `json:"lockfile_fixed_point,omitempty"`
}

// VerificationWorktreeAudit is the bounded, typed integrity result attached
// to ChangeReport. Baseline counts make it explicit that pre-existing dirty
// state was observed without treating it as a new verification side effect.
type VerificationWorktreeAudit struct {
	Status               VerificationWorktreeAuditStatus `json:"status"`
	ReasonCode           string                          `json:"reason_code,omitempty"`
	BaselineDirtyTracked int                             `json:"baseline_dirty_tracked,omitempty"`
	BaselineUntracked    int                             `json:"baseline_untracked,omitempty"`
	TrackedEffectCount   int                             `json:"tracked_effect_count,omitempty"`
	UntrackedEffectCount int                             `json:"untracked_effect_count,omitempty"`
	Effects              []VerificationWorktreeEffect    `json:"effects,omitempty"`
	// V5-2 (append-only): disclosed vs refused tracked rows and the locked
	// re-verify records that proved (or failed to prove) a lockfile refresh.
	DisclosedTrackedEffectCount int                          `json:"disclosed_tracked_effect_count,omitempty"`
	RefusedTrackedEffectCount   int                          `json:"refused_tracked_effect_count,omitempty"`
	LockedReverify              []VerificationLockedReverify `json:"locked_reverify,omitempty"`
}

// VerificationDiagnostic is one typed verification diagnostic projected from
// command/probe/test-surface execution evidence. It is intentionally compact:
// hard routing still consumes ChangeReport fields directly, while this lane
// keeps secondary but important evidence available to controller/planner/
// verifier views without asking them to parse summaries.
type VerificationDiagnostic struct {
	Source     string `json:"source,omitempty"`
	Category   string `json:"category,omitempty"`
	Severity   string `json:"severity,omitempty"`
	ReasonCode string `json:"reason_code,omitempty"`
	Runner     string `json:"runner,omitempty"`
	Framework  string `json:"framework,omitempty"`
	WorkingDir string `json:"working_dir,omitempty"`
	Command    string `json:"command,omitempty"`
	Outcome    string `json:"outcome,omitempty"`
	ExitCode   int    `json:"exit_code,omitempty"`
	Detail     string `json:"detail,omitempty"`
	// FailureObservations preserves secondary model-probe failures without
	// changing this diagnostic's identity or the report's verification verdict.
	FailureObservations []VerificationFailureObservation `json:"failure_observations,omitempty"`
	// ProbeExecutionObservations carries independent execution output without
	// changing diagnostic identity, verdict, or comparator authority.
	ProbeExecutionObservations []VerificationProbeExecutionObservation `json:"probe_execution_observations,omitempty"`
}

type ChangedPathVerificationStatus string

const (
	ChangedPathVerificationCovered   ChangedPathVerificationStatus = "covered"
	ChangedPathVerificationUncovered ChangedPathVerificationStatus = "uncovered"
)

type ChangedPathVerificationCaliber string

const (
	ChangedPathVerificationProjectRunner        ChangedPathVerificationCaliber = "project_runner"
	ChangedPathVerificationDeclaredProjectCheck ChangedPathVerificationCaliber = "declared_project_check"
	ChangedPathVerificationSourceCheck          ChangedPathVerificationCaliber = "source_check"
	ChangedPathVerificationProbe                ChangedPathVerificationCaliber = "verification_probe"
)

// VerificationCapability states what a successful verification observation
// can prove. It is derived from typed runner/probe identity, exact path scope
// and contract binding; command text and model prose never participate.
type VerificationCapability string

const (
	VerificationCapabilityUnknown         VerificationCapability = "unknown"
	VerificationCapabilitySyntaxOnly      VerificationCapability = "syntax_only"
	VerificationCapabilitySourceStatic    VerificationCapability = "source_static"
	VerificationCapabilityTargetExecution VerificationCapability = "target_execution"
	VerificationCapabilityTargetBehavior  VerificationCapability = "target_behavior"
)

// ChangedPathVerificationCoverage records the strongest typed successful
// evidence for one recognized changed source path, or why no such evidence was
// available. LanguageFamilies are path-derived audit labels; Status is decided
// only from exact path/scope plus typed runner/probe authority.
type ChangedPathVerificationCoverage struct {
	Path             string                         `json:"path"`
	LanguageFamilies []VerificationLanguageFamily   `json:"language_families,omitempty"`
	Status           ChangedPathVerificationStatus  `json:"status"`
	Caliber          ChangedPathVerificationCaliber `json:"caliber,omitempty"`
	Capability       VerificationCapability         `json:"capability,omitempty"`
	Runner           string                         `json:"runner,omitempty"`
	Source           string                         `json:"source,omitempty"`
	ReasonCode       string                         `json:"reason_code,omitempty"`
}

// VerificationConfidenceRecord is a typed confidence signal for a local verify
// attempt. It intentionally does not replace VerificationStatus. Consumers use
// it to decide how much to trust a local pass/unavailable result without
// parsing natural-language summaries.
type VerificationConfidenceRecord struct {
	// Recomputed only from a matching command receipt, never from report JSON.
	independentContractDigest string
	structuralContractDigest  string

	Source            string   `json:"source,omitempty"`
	Category          string   `json:"category,omitempty"`
	Status            string   `json:"status,omitempty"`
	Severity          string   `json:"severity,omitempty"`
	ReasonCode        string   `json:"reason_code,omitempty"`
	ContractRefs      []string `json:"contract_refs,omitempty"`
	ChangedSymbolRefs []string `json:"changed_symbol_refs,omitempty"`
	Detail            string   `json:"detail,omitempty"`
	// WitnessKind names the source of a satisfied observation (V5-1,
	// write_behavior_contract_witness.go). Consumers admit a record for a
	// contract only when the contract's kind accepts this witness kind;
	// records persisted before stamping fall back to their category.
	WitnessKind WriteBehaviorWitnessKind `json:"witness_kind,omitempty"`
}

// HasTargetExecutionCoverage reports whether this result contains at least
// one exact changed-path observation with execution-or-behavior authority.
// Source-static and syntax-only rows are intentionally insufficient. The
// helper is shared by planner-probe presentation and the no-change replan gate
// so those two consumers cannot drift to different notions of "probe passed".
func (r *ChangeReport) HasTargetExecutionCoverage() bool {
	if r == nil {
		return false
	}
	for _, row := range EffectiveChangedPathVerificationCoverage(nil, r) {
		if row.Status != ChangedPathVerificationCovered {
			continue
		}
		switch row.Capability {
		case VerificationCapabilityTargetExecution, VerificationCapabilityTargetBehavior:
			return true
		}
	}
	return false
}

// HasProductionPathWithoutTargetExecutionCoverage reports whether a passed
// report covers at least one changed production path only through static,
// syntax, unknown, or uncovered evidence. The classification is path- and
// capability-typed; it never inspects commands, model prose, or user text.
//
// This is intentionally stricter than HasTargetExecutionCoverage: one strongly
// covered path must not blanket-sign a different production path that was only
// inspected as source text.
func (r *ChangeReport) HasProductionPathWithoutTargetExecutionCoverage() bool {
	if r == nil || !r.Passed || r.NormalizeVerificationStatus() != VerificationStatusPassed {
		return false
	}
	type pathCapability struct {
		seen   bool
		strong bool
	}
	byPath := map[string]pathCapability{}
	for _, row := range EffectiveChangedPathVerificationCoverage(nil, r) {
		path := strings.ReplaceAll(strings.TrimSpace(row.Path), `\`, "/")
		if path == "" || SourcePathRoleIsAuxiliary(ClassifySourcePathRole(path)) {
			continue
		}
		capability := byPath[path]
		capability.seen = true
		if row.Status == ChangedPathVerificationCovered &&
			(row.Capability == VerificationCapabilityTargetExecution ||
				row.Capability == VerificationCapabilityTargetBehavior) {
			capability.strong = true
		}
		byPath[path] = capability
	}
	for _, capability := range byPath {
		if capability.seen && !capability.strong {
			return true
		}
	}
	return false
}

// Score returns the (passed, total) test counts for this report,
// counting only TestResultKindUnit entries (build_error rows are
// classifications not assertions and would distort comparisons).
// Used by the verify→plan retry loop's best-known-good latch
// (clearForReplan) to detect retry regressions.
//
// (-1, -1) when the receiver is nil so callers can detect "no report
// captured yet" without a separate nil check at every call site.
func (r *ChangeReport) Score() (passed, total int) {
	if r == nil {
		return -1, -1
	}
	for _, t := range r.TestResults {
		kind := t.Kind
		if kind == "" {
			kind = TestResultKindUnit
		}
		if kind != TestResultKindUnit {
			continue
		}
		total++
		if t.Passed {
			passed++
		}
	}
	return passed, total
}

func (r *ChangeReport) NormalizeVerificationStatus() VerificationStatus {
	if r == nil {
		return ""
	}
	if r.FailureKind == FailureKindBuildFailure && FailureReasonCodeIndicatesVerificationUnavailable(r.FailureReasonCode) {
		return VerificationStatusUnavailable
	}
	if r.FailuresAreVerificationUnavailable() {
		return VerificationStatusUnavailable
	}
	switch r.FailureKind {
	case FailureKindRunnerMissing, FailureKindParserError, FailureKindVerificationIncomplete, FailureKindNoTests, FailureKindPreexistingBuildFailure:
		return VerificationStatusUnavailable
	}
	if r.NoTestsWithoutAssertionVerdict() {
		return VerificationStatusUnavailable
	}
	if !r.Passed {
		return VerificationStatusFailed
	}
	return VerificationStatusPassed
}

func (r *ChangeReport) EnsureVerificationStatus() {
	if r == nil {
		return
	}
	if r.NoTestsWithoutAssertionVerdict() && r.FailureKind == "" {
		r.FailureKind = FailureKindNoTests
	}
	r.VerificationStatus = r.NormalizeVerificationStatus()
}

// FailureReasonCodeIndicatesVerificationUnavailable returns true when every
// typed reason code describes local verifier/tooling/environment unavailability
// rather than evidence that the production patch is behaviorally wrong.
func FailureReasonCodeIndicatesVerificationUnavailable(raw string) bool {
	parts := strings.Split(raw, ",")
	seen := false
	for _, part := range parts {
		code := strings.TrimSpace(part)
		if code == "" {
			continue
		}
		seen = true
		switch code {
		case string(FailureKindNoTests),
			string(FailureKindRunnerMissing),
			string(FailureKindParserError),
			string(FailureKindVerificationIncomplete),
			string(FailureKindPreexistingBuildFailure),
			"not_configured",
			"project_runner_unavailable",
			"skip_verify",
			"accepted_without_local_verify",
			"make_dependency_file_missing",
			"make_python_module_missing",
			"make_target_missing",
			"pytest_import_startup_error",
			"unittest_loader_import_error",
			"verification_probe_import_error",
			"verification_probe_dependency_missing",
			"verification_probe_module_not_found",
			"verification_probe_runner_missing",
			"changed_path_verification_uncovered",
			"verification_probe_syntax_error":
			continue
		default:
			return false
		}
	}
	return seen
}

// FailureReasonCodeIndicatesCodeFailure returns true when every typed reason
// code describes a code/build/test failure rather than verifier availability.
// It is intentionally enum based: callers must not feed user prose or model
// rationale into hard workflow gates.
func FailureReasonCodeIndicatesCodeFailure(raw string) bool {
	parts := strings.Split(raw, ",")
	seen := false
	for _, part := range parts {
		code := strings.TrimSpace(part)
		if code == "" {
			continue
		}
		seen = true
		switch code {
		case string(FailureKindTestsFailed),
			string(FailureKindBuildFailure),
			string(FailureKindVerificationSideEffect),
			string(FailureKindTimeout),
			string(FailureKindOOM),
			string(FailureKindCPULimit),
			string(FailureKindCrash),
			"build_failed",
			"verify_error",
			"verification_probe_exception",
			"verification_probe_expected_stdout_missing",
			"verification_probe_name_error",
			"verification_probe_runtime_exception",
			"verification_probe_timeout":
			continue
		default:
			return false
		}
	}
	return seen
}

// VerificationUnavailableReasonCode returns the first typed reason proving the
// local verifier, probe, or project runner was unavailable. It inspects only
// schema fields emitted by Codrax tools, never model prose or human summaries.
func (r *ChangeReport) VerificationUnavailableReasonCode() string {
	if r == nil {
		return ""
	}
	if code := firstVerificationUnavailableReasonCode(r.FailureReasonCode); code != "" {
		return code
	}
	for _, rec := range r.VerificationConfidence {
		if strings.TrimSpace(rec.Status) != "unavailable" {
			continue
		}
		if code := firstVerificationUnavailableReasonCode(rec.ReasonCode); code != "" {
			return code
		}
	}
	for _, diag := range r.VerificationDiagnostics {
		if code := firstVerificationUnavailableReasonCode(diag.ReasonCode); code != "" {
			return code
		}
	}
	for _, cmd := range r.ExecutedCommands {
		if code := executedCommandUnavailableReasonCode(cmd); code != "" {
			return code
		}
	}
	for _, result := range r.TestResults {
		if code := firstVerificationUnavailableReasonCode(result.AssertionID); code != "" {
			return code
		}
		if code := firstVerificationUnavailableReasonCode(result.Suite); code != "" {
			return code
		}
	}
	return ""
}

// FailuresAreVerificationUnavailable reports whether every red evidence row in
// the report is explained by typed verifier/tooling/environment unavailable
// evidence. This is stricter than "has an unavailable hint": a real failed
// assertion remains failed even when secondary probe or runner diagnostics were
// also unavailable.
func (r *ChangeReport) FailuresAreVerificationUnavailable() bool {
	if r == nil || r.Passed || r.VerificationUnavailableReasonCode() == "" {
		return false
	}
	switch r.FailureKind {
	case FailureKindRunnerMissing, FailureKindParserError, FailureKindVerificationIncomplete, FailureKindNoTests, FailureKindPreexistingBuildFailure:
		return true
	case FailureKindBuildFailure:
		if FailureReasonCodeIndicatesVerificationUnavailable(r.FailureReasonCode) {
			return true
		}
	}
	if strings.TrimSpace(r.FailureReasonCode) != "" &&
		!FailureReasonCodeIndicatesVerificationUnavailable(r.FailureReasonCode) {
		return false
	}
	seenFailure := false
	for _, result := range r.TestResults {
		if result.Passed {
			continue
		}
		seenFailure = true
		if !r.testResultFailureIsVerificationUnavailable(result) {
			return false
		}
	}
	for _, cmd := range r.ExecutedCommands {
		if !executedCommandFailed(cmd) {
			continue
		}
		seenFailure = true
		if executedCommandUnavailableReasonCode(cmd) == "" {
			return false
		}
	}
	return seenFailure
}

func firstVerificationUnavailableReasonCode(raw string) string {
	for _, part := range strings.Split(raw, ",") {
		code := strings.TrimSpace(part)
		if code == "" {
			continue
		}
		if FailureReasonCodeIndicatesVerificationUnavailable(code) {
			return code
		}
	}
	return ""
}

// executedCommandUnavailableReasonCode is total over the closed
// ExecutedCommandOutcome set (consumer census) and reads the OUTCOME FIRST
// (fold-in round five, finding BB): the member decides whether the row's
// ReasonCode lane is an unavailable-reason lane at all. Launched, refusal
// and no-tests rows consult their ReasonCode (a typed runner / probe reason
// such as pytest_import_startup_error or verification_probe_module_not_found
// makes the row an unavailable reason) and then fall back to the member's
// own classification; the main-snapshot baseline evidence rows carry their
// own reason lane (the baseline family codes; the inner probe reason is the
// typed BaselineProbeReasonCode detail) and are NEVER an unavailable reason,
// whatever their ReasonCode says; the patch-review row is a failed
// verification step, not an unavailable one. Only a label outside the set
// is classified by its ReasonCode alone.
func executedCommandUnavailableReasonCode(cmd ExecutedCommand) string {
	switch strings.TrimSpace(cmd.Outcome) {
	case ExecutedCommandOutcomeRunnerMissing, ExecutedCommandOutcomeNotConfigured:
		if code := firstVerificationUnavailableReasonCode(cmd.ReasonCode); code != "" {
			return code
		}
		return string(FailureKindRunnerMissing)
	case ExecutedCommandOutcomeSyntheticNoTests, ExecutedCommandOutcomeZeroTests:
		if code := firstVerificationUnavailableReasonCode(cmd.ReasonCode); code != "" {
			return code
		}
		return string(FailureKindNoTests)
	case ExecutedCommandOutcomeSyntaxCheckFallback, ExecutedCommandOutcomeSyntaxPreflight:
		if code := firstVerificationUnavailableReasonCode(cmd.ReasonCode); code != "" {
			return code
		}
		if cmd.SourceCheckExecution != nil && !sourceCheckCommandExecutionCompleted(cmd) {
			return string(FailureKindVerificationIncomplete)
		}
		// Legacy negative diagnostics remain historical failures; missing
		// receipts never grant positive source-check authority elsewhere.
		return ""
	case "", ExecutedCommandOutcomeExecuted,
		ExecutedCommandOutcomeSuiteSkipped, ExecutedCommandOutcomeSuiteContinued, ExecutedCommandOutcomeTimeout,
		ExecutedCommandOutcomeOOM, ExecutedCommandOutcomeCPULimit, ExecutedCommandOutcomeParserError,
		ExecutedCommandOutcomeProbeConfigError, ExecutedCommandOutcomeExpectedStdoutMissing:
		// Launched rows: the typed reason lane decides.
		return firstVerificationUnavailableReasonCode(cmd.ReasonCode)
	case ExecutedCommandOutcomeExpectedFailureObserved, ExecutedCommandOutcomeExpectedFailureNotObserved,
		ExecutedCommandOutcomeBaselineUnavailable:
		// Baseline evidence rows: own reason lane, never unavailable.
		return ""
	case ExecutedCommandOutcomeFailed:
		// Patch-review lane: a failed step, never unavailable.
		return ""
	default:
		// Unknown label (not a member; the census pins every member above):
		// only the ReasonCode lane can classify it.
		return firstVerificationUnavailableReasonCode(cmd.ReasonCode)
	}
}

// ExecutedCommandUnavailableReasonCode exposes the same typed unavailable
// classification used by ChangeReport normalization. Cross-package workflow
// policy code uses this instead of re-parsing command summaries.
func ExecutedCommandUnavailableReasonCode(cmd ExecutedCommand) string {
	return executedCommandUnavailableReasonCode(cmd)
}

// executedCommandFailed is total over the closed ExecutedCommandOutcome set
// (consumer census): launched rows fail on their exit code, no-tests rows
// and the main-snapshot baseline evidence rows never fail (fold-in round
// four, finding K — expected_failure_observed is the probe's desired
// baseline result; expected_failure_not_observed and baseline_unavailable
// weaken proof through the probe_baseline confidence lane, they are not a
// failed command), every verdict-override label is a failure, the
// patch-review row (fold-in round five, finding CC) is always a failure, and
// an unknown label stays conservatively failed.
func executedCommandFailed(cmd ExecutedCommand) bool {
	switch strings.TrimSpace(cmd.Outcome) {
	case ExecutedCommandOutcomeSyntaxPreflight, ExecutedCommandOutcomeSyntaxCheckFallback:
		if cmd.SourceCheckExecution != nil && !sourceCheckCommandExecutionCompleted(cmd) {
			return false
		}
		// A nil legacy receipt retains negative diagnostics, not proof of
		// execution. An explicit unstarted/incomplete receipt is unavailable.
		return cmd.ExitCode != 0
	case "", ExecutedCommandOutcomeExecuted,
		ExecutedCommandOutcomeSuiteContinued, ExecutedCommandOutcomeSuiteSkipped:
		return cmd.ExitCode != 0
	case ExecutedCommandOutcomeSyntheticNoTests, ExecutedCommandOutcomeZeroTests:
		return false
	case ExecutedCommandOutcomeExpectedFailureObserved, ExecutedCommandOutcomeExpectedFailureNotObserved,
		ExecutedCommandOutcomeBaselineUnavailable:
		return false
	case ExecutedCommandOutcomeRunnerMissing, ExecutedCommandOutcomeTimeout, ExecutedCommandOutcomeOOM,
		ExecutedCommandOutcomeCPULimit, ExecutedCommandOutcomeParserError, ExecutedCommandOutcomeNotConfigured,
		ExecutedCommandOutcomeProbeConfigError, ExecutedCommandOutcomeExpectedStdoutMissing:
		return true
	case ExecutedCommandOutcomeFailed:
		return true
	default:
		// Unknown label (not a member; the census pins every member above).
		return true
	}
}

// ExecutedCommandFailed exposes the same typed execution-outcome classifier
// used by ChangeReport proof normalization. Workflow policy uses it to
// distinguish an auxiliary verification-probe failure from a failed project
// runner without re-parsing command text or diagnostic prose.
func ExecutedCommandFailed(cmd ExecutedCommand) bool {
	return executedCommandFailed(cmd)
}

func (r *ChangeReport) testResultFailureIsVerificationUnavailable(result TestResult) bool {
	if result.Passed {
		return true
	}
	if code := firstVerificationUnavailableReasonCode(result.AssertionID); code != "" {
		return true
	}
	if code := firstVerificationUnavailableReasonCode(result.Suite); code != "" {
		return true
	}
	surface := testResultVerificationSurface(result)
	if surface.Runner == "" {
		return false
	}
	for _, cmd := range r.ExecutedCommands {
		if executedCommandUnavailableReasonCode(cmd) == "" {
			continue
		}
		if verificationSurfacesMatch(surface, commandVerificationSurface(cmd)) {
			return true
		}
	}
	for _, rec := range r.VerificationConfidence {
		if strings.TrimSpace(rec.Status) != "unavailable" ||
			firstVerificationUnavailableReasonCode(rec.ReasonCode) == "" {
			continue
		}
		if surface.Runner == "verification_probe" &&
			(strings.Contains(strings.TrimSpace(rec.Source), "verification_probe") ||
				strings.TrimSpace(rec.Category) == "probe_execution") {
			return true
		}
	}
	return false
}

type verificationSurface struct {
	Runner     string
	WorkingDir string
}

func testResultVerificationSurface(result TestResult) verificationSurface {
	for _, raw := range []string{result.Suite, result.AssertionID} {
		if surface := parseVerificationSurfaceLabel(raw); surface.Runner != "" {
			return surface
		}
	}
	return verificationSurface{}
}

func commandVerificationSurface(cmd ExecutedCommand) verificationSurface {
	return verificationSurface{
		Runner:     normalizeVerificationSurfaceRunner(cmd.Runner),
		WorkingDir: normalizeVerificationWorkingDir(cmd.WorkingDir),
	}
}

func parseVerificationSurfaceLabel(raw string) verificationSurface {
	value := strings.TrimSpace(raw)
	if value == "" {
		return verificationSurface{}
	}
	if strings.Contains(value, "::") {
		var fallback verificationSurface
		parts := strings.Split(value, "::")
		for i, part := range parts {
			surface := parseVerificationSurfaceAtom(part)
			if surface.Runner == "" {
				continue
			}
			if surface.Runner == "verification_probe" {
				return surface
			}
			if i == 0 {
				fallback = surface
			}
		}
		return fallback
	}
	return parseVerificationSurfaceAtom(value)
}

func parseVerificationSurfaceAtom(raw string) verificationSurface {
	label := strings.TrimSpace(raw)
	if label == "" {
		return verificationSurface{}
	}
	if strings.HasPrefix(label, "verification_probe") {
		return verificationSurface{Runner: "verification_probe"}
	}
	runner := label
	workingDir := "."
	if before, after, ok := strings.Cut(label, "@"); ok {
		runner = before
		workingDir = after
	}
	runner = normalizeVerificationSurfaceRunner(runner)
	switch runner {
	case "make", "python", "verification_probe":
	default:
		return verificationSurface{}
	}
	return verificationSurface{Runner: runner, WorkingDir: normalizeVerificationWorkingDir(workingDir)}
}

func verificationSurfacesMatch(test, command verificationSurface) bool {
	if test.Runner == "" || command.Runner == "" || test.Runner != command.Runner {
		return false
	}
	if test.Runner == "verification_probe" {
		return true
	}
	return test.WorkingDir == "" || command.WorkingDir == "" || test.WorkingDir == command.WorkingDir
}

func normalizeVerificationSurfaceRunner(raw string) string {
	runner := strings.ToLower(strings.TrimSpace(raw))
	if before, _, ok := strings.Cut(runner, "/"); ok {
		runner = before
	}
	return runner
}

func normalizeVerificationWorkingDir(raw string) string {
	wd := strings.TrimSpace(raw)
	if wd == "" {
		return "."
	}
	return filepath.ToSlash(filepath.Clean(wd))
}

// IsBetterThan returns true when this report has strictly more
// passing tests than other (or, on a tie, this one has more total
// tests — defensive against a retry that converges by deleting tests
// rather than fixing them). A nil receiver loses to any non-nil
// report; nil-vs-nil returns false.
//
// "Strictly more" matters: ties on (passed, total) keep the existing
// best so the system never thrashes between equivalent plans.
func (r *ChangeReport) IsBetterThan(other *ChangeReport) bool {
	if r == nil {
		return false
	}
	if other == nil {
		return true
	}
	rp, rt := r.Score()
	op, ot := other.Score()
	if rp != op {
		return rp > op
	}
	return rt > ot
}

// TestResultKind tags a TestResult so downstream consumers can tell
// "compile error before tests ran" apart from "unit test failed".
// Replaces the earlier string convention (AssertionID="java-build" /
// "cargo-build" / "hvigor-build" / etc.) with a structured field.
type TestResultKind string

const (
	// TestResultKindUnit is a normal test case outcome from a
	// language-specific test runner. Default value when not
	// explicitly set.
	TestResultKindUnit TestResultKind = "unit"

	// TestResultKindBuildError is a synthetic TestResult emitted
	// when the build/compile step failed before any test ran. The
	// BuildErrors[] field carries structured file:line:msg entries
	// extracted from build-tool stdout; FailureDetail still carries
	// a free-form excerpt for human reading.
	TestResultKindBuildError TestResultKind = "build_error"
)

// BuildError is one structured compile-error entry parsed from
// build-tool stdout. Populated only on TestResultKindBuildError
// entries. Consumers (verifier prompt, /history rendering) walk
// BuildErrors[] to surface concrete file:line targets the LLM /
// operator can act on.
type BuildError struct {
	File    string `json:"file"`             // repo-relative or absolute as printed by the tool
	Line    int    `json:"line,omitempty"`   // 1-based; 0 = unknown
	Column  int    `json:"column,omitempty"` // 1-based; 0 = unknown
	Symbol  string `json:"symbol,omitempty"` // optional — e.g. "TS2304" / "AssertionError"
	Message string `json:"message"`          // the compiler's error text (single line)
}

// TestObservationScope separates an asserting framework result, an aggregate
// runner/build outcome, and a non-asserting test outcome. The value is
// producer-owned: consumers must not infer it from AssertionID spelling or Passed.
type TestObservationScope string

const (
	TestObservationScopeAssertion TestObservationScope = "assertion"
	TestObservationScopeAggregate TestObservationScope = "aggregate"
	// NonAsserting retains skip/pending/expected-failure identities without an
	// ordinary assertion witness. Some such tests execute code; this is not a
	// claim that no code ran. Passed retains its suite-level meaning.
	TestObservationScopeNonAsserting TestObservationScope = "non_asserting"
)

// TestResult is one row in ChangeReport.TestResults. Mirrors the
// shape common test harnesses (go test -json, pytest json-report,
// mocha --reporter json) expose so the B3 parser surface is
// minimal.
type TestResult struct {
	// InvocationID identifies the tool-owned native command that produced this
	// row. Empty is the legacy report shape; it is not assertion authority.
	InvocationID string `json:"invocation_id,omitempty"`

	// Kind classifies this TestResult. TestResultKindUnit for
	// normal test outcomes; TestResultKindBuildError for synthetic
	// rows describing a pre-test build failure.
	Kind TestResultKind `json:"kind,omitempty"`

	// ObservationScope is assertion only for a concrete asserting test result.
	// Empty, aggregate and non_asserting rows cannot discharge a behavior-contract
	// obligation; a skipped row can remain Passed=true for suite-level reporting.
	ObservationScope TestObservationScope `json:"observation_scope,omitempty"`

	// AssertionID is the runner-reported identity matched exactly by
	// ProjectTestObservation.AssertionID. AcceptanceTests is planning prose,
	// not this identity join. Native spelling is framework-specific and a
	// non-root project result preserves the executor's scope prefix.
	// For build-error entries, conventionally "<file>:<line>" of
	// the first error or empty when unparseable.
	AssertionID string `json:"assertion_id"`

	// Suite groups related assertions (Go import path, pytest module/class,
	// JUnit testsuite, etc.). One run_tests invocation may emit multiple suites.
	// A non-root result preserves the same project prefix as AssertionID.
	// "build" is conventional for build-error entries.
	Suite string `json:"suite"`

	// Passed is true when the framework reported success. Always
	// false for build-error entries.
	Passed bool `json:"passed"`

	// Duration is observed wall-clock time.
	Duration time.Duration `json:"duration"`

	// FailureDetail is framework stdout/stderr excerpt when the
	// test failed; empty on pass. Bounded to ~2 KB per test so a
	// ChangeReport stays readable.
	FailureDetail string `json:"failure_detail,omitempty"`

	// BuildErrors is populated only when Kind == TestResultKindBuildError.
	// Each entry is a parsed file:line:msg compile error from build-tool
	// stdout. Empty when the parser couldn't extract structured info —
	// FailureDetail is then the only signal.
	BuildErrors []BuildError `json:"build_errors,omitempty"`
}

// MetricDelta records one pre-vs-post change measurement the verify
// stage captured. Baseline is the value observed on the pre-apply
// worktree HEAD; Current is the value observed after apply. Unit is
// free-form ("ns/op", "MB", "lines", "%").
//
// CritNoRegression compares (Current - Baseline) against a
// user-specified or default threshold to decide whether the change
// regresses this metric.
type MetricDelta struct {
	Baseline  float64 `json:"baseline"`
	Current   float64 `json:"current"`
	Unit      string  `json:"unit"`
	Threshold float64 `json:"threshold,omitempty"` // max allowed regression
}

// WriteChangeReportToFile serialises a ChangeReport as indented
// JSON to path. Parent directories are created if missing.
// B1.3 the verify stage hook calls this after the run_tests parser
// populates the report so operators can inspect outcome post-Run
// even though the worktree itself is discarded.
//
// The companion plan file under .codrax/plans/<plan-id>.json
// already exists (written by B0 Day-6 emit_change_plan →
// PlanStore.Save or cmd/root.go writePlanFile); the report
// conventionally lives at the same directory with a .report.json
// suffix so the plan+report pair stays grep-able.
//
// Failure is non-fatal for verify stage completion — the caller
// logs a warning and continues. The ChangeReport still lives on
// Mutable, which is what the REPL renderer / single-shot stdout
// summary actually consumes for user display.
// LoadChangeReportFromFile reads a persisted ChangeReport JSON. Used by
// workflow resume to rebuild typed verify-failure context from the durable
// artifact chain.
func LoadChangeReportFromFile(path string) (*ChangeReport, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var report ChangeReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("parse change report %s: %w", path, err)
	}
	report.EnsureVerificationStatus()
	return &report, nil
}

func WriteChangeReportToFile(report *ChangeReport, path string) error {
	if report == nil {
		return fmt.Errorf("WriteChangeReportToFile: nil report")
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("WriteChangeReportToFile: empty path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("WriteChangeReportToFile: mkdir %s: %w", filepath.Dir(path), err)
	}
	report.EnsureVerificationStatus()
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("WriteChangeReportToFile: marshal: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("WriteChangeReportToFile: write %s: %w", path, err)
	}
	return nil
}

// WritePlanToFile serialises a ChangePlan as indented JSON and
// writes it to path atomically (tmp + rename). Used by the
// orchestrator after planPostHook fills late-bound fields like
// PlanCritique that the planner did not have at emit time. Plan
// files written by the REPL's PlanStore.Save go through their
// own atomic write — this helper is the fallback path the
// orchestrator uses to persist updates.
//
// Failure is non-fatal at the call site: callers log a warning
// and continue with the in-memory plan. Empty path returns an
// error so the caller can detect "this plan was never persisted"
// (typical for ModePlan dispatches before /approve).
func WritePlanToFile(plan *ChangePlan, path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("WritePlanToFile: empty path")
	}
	if plan == nil {
		return fmt.Errorf("WritePlanToFile: nil plan")
	}
	// Do not mutate the caller's snapshot while upgrading the legacy sentinel.
	snapshot := *plan
	PreserveProofProbeOnlyPlanIdentity(&snapshot)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("WritePlanToFile: mkdir %s: %w", filepath.Dir(path), err)
	}
	data, err := json.MarshalIndent(&snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("WritePlanToFile: marshal: %w", err)
	}
	if err := AtomicWriteFileSync(path, data, 0o644); err != nil {
		return fmt.Errorf("WritePlanToFile: write %s: %w", path, err)
	}
	return nil
}

// bestPlanReportPair is the on-disk companion shape for the
// best-known-good (plan, report) latch. Stored as a single JSON
// object beside the plan file so a process crash mid-retry doesn't
// drop the iteration history that drove the latch.
type bestPlanReportPair struct {
	Plan   *ChangePlan   `json:"plan"`
	Report *ChangeReport `json:"report"`
}

// WriteBestPlanReportPair serialises the (plan, report) pair to
// <plan-dir>/<plan-id>.best.json. Used by clearForReplan after the
// best-known-good latch updates so that a process restart mid-
// retry can recover the high-water mark via LoadBestPlanReportPair.
//
// Failure is non-fatal — the caller logs and continues; the
// in-memory latch is still authoritative for the rest of the Run.
// Persistence is "nice to have on crash recovery", not a hard
// invariant.
func WriteBestPlanReportPair(plan *ChangePlan, report *ChangeReport, planFilePath string) error {
	planFilePath = strings.TrimSpace(planFilePath)
	if planFilePath == "" {
		return fmt.Errorf("WriteBestPlanReportPair: empty planFilePath")
	}
	if plan == nil || report == nil {
		return fmt.Errorf("WriteBestPlanReportPair: nil plan or report")
	}
	planID := strings.TrimSpace(plan.ID)
	if planID == "" {
		return fmt.Errorf("WriteBestPlanReportPair: plan.ID empty")
	}
	dir := filepath.Dir(planFilePath)
	bestPath := filepath.Join(dir, planID+".best.json")
	snapshot := *plan
	PreserveProofProbeOnlyPlanIdentity(&snapshot)
	pair := bestPlanReportPair{Plan: &snapshot, Report: report}
	data, err := json.MarshalIndent(pair, "", "  ")
	if err != nil {
		return fmt.Errorf("WriteBestPlanReportPair: marshal: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("WriteBestPlanReportPair: mkdir %s: %w", dir, err)
	}
	if err := AtomicWriteFileSync(bestPath, data, 0o644); err != nil {
		return fmt.Errorf("WriteBestPlanReportPair: write %s: %w", bestPath, err)
	}
	return nil
}

// LoadBestPlanReportPair reads the (plan, report) pair from
// <plan-dir>/<plan-id>.best.json, returning (nil, nil, nil) when
// the file does not exist (the typical case — no prior best
// recorded). Returns a non-nil error only when the file exists
// but cannot be parsed.
//
// Used at Run entry to seed Mutable.SetBestPlanReport on a
// resumed retry cycle: a process killed between iteration N's
// best-update and iteration N+1's apply would otherwise lose the
// high-water mark and surface iteration N+1's worse plan as the
// final answer (the eval Batch K forth-py regression that
// motivated the latch in the first place).
func LoadBestPlanReportPair(planFilePath string) (*ChangePlan, *ChangeReport, error) {
	planFilePath = strings.TrimSpace(planFilePath)
	if planFilePath == "" {
		return nil, nil, nil
	}
	planID := strings.TrimSuffix(filepath.Base(planFilePath), ".json")
	if planID == "" {
		return nil, nil, nil
	}
	bestPath := filepath.Join(filepath.Dir(planFilePath), planID+".best.json")
	data, err := os.ReadFile(bestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("LoadBestPlanReportPair: read %s: %w", bestPath, err)
	}
	var pair bestPlanReportPair
	if err := json.Unmarshal(data, &pair); err != nil {
		return nil, nil, fmt.Errorf("LoadBestPlanReportPair: unmarshal %s: %w", bestPath, err)
	}
	PreserveProofProbeOnlyPlanIdentity(pair.Plan)
	return pair.Plan, pair.Report, nil
}

// UpdatePlanStatusOnDisk reads the plan JSON at path, replaces
// its Status (and optionally AppliedAt + WorktreePath), and
// rewrites the file. Used by the apply stage hook / the verify stage hook to
// record transitions (pending → applied / applied_failed /
// verify_failed) so /plan list in the REPL shows current lifecycle
// state; worktreePath is populated when Fix 4's keep-on-success
// preserves the worktree so /worktree list can later correlate
// preserved trees back to their originating plans.
//
// Preserves all other fields byte-for-byte via unmarshal →
// mutate → marshal; callers rely on this so AppliedCommitSHA /
// TriggerTurnID survive the update. An empty worktreePath means
// "don't touch" so callers that don't care (verify_failed, reject,
// etc.) can pass "" without clobbering a previously persisted path.
//
// Non-fatal: when path is empty or the file is missing, returns
// an error that the caller typically logs and swallows (failing
// to persist status must not break apply/verify itself).
func UpdatePlanStatusOnDisk(path, status string, appliedAt *time.Time, worktreePath string) error {
	return UpdatePlanStatusOnDiskWithApplied(path, status, appliedAt, worktreePath, nil)
}

// UpdatePlanStatusOnDiskWithApplied is the commit-42 variant
// that ALSO persists the AppliedPaths subset. Callers that
// know the apply outcome (apply post-hook for partially_applied)
// pass a non-nil slice so /plan show on the persisted plan
// can render WHICH files landed. Callers that don't (verify
// post-hook for applied / verify_failed) pass nil to leave
// the slot untouched.
func UpdatePlanStatusOnDiskWithApplied(path, status string, appliedAt *time.Time, worktreePath string, appliedPaths []string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("UpdatePlanStatusOnDisk: empty path")
	}
	plan, err := LoadChangePlanFromFile(path)
	if err != nil {
		return fmt.Errorf("UpdatePlanStatusOnDisk load: %w", err)
	}
	plan.Status = status
	if appliedAt != nil {
		plan.AppliedAt = appliedAt
	}
	if worktreePath != "" {
		plan.WorktreePath = worktreePath
	}
	if appliedPaths != nil {
		plan.AppliedPaths = appliedPaths
	}
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return fmt.Errorf("UpdatePlanStatusOnDisk marshal: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("UpdatePlanStatusOnDisk write %s: %w", path, err)
	}
	return nil
}

// PersistAppliedRecoveryOnDisk records the apply commit SHA on the
// plan's JSON file so /merge / /history / manual recovery can find
// it after the worktree is destroyed. The companion ref name is
// derived in the worktree package (worktree.AppliedRef(planID)) and
// is NOT persisted here — it's recomputable from the plan ID.
//
// Call this AFTER worktree.TagAppliedCommit succeeds so the
// invariant is "if the disk has AppliedCommitSHA, then either the
// worktree at WorktreePath or the ref refs/codrax/applied/<id>
// resolves it". Best-effort: an error here means the operator can't
// auto-recover via /merge, but the bytes are still in main_repo/.git
// /objects until git gc runs — manual recovery from log output is
// still possible.
func PersistAppliedRecoveryOnDisk(path, sha string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("PersistAppliedRecoveryOnDisk: empty path")
	}
	if strings.TrimSpace(sha) == "" {
		return fmt.Errorf("PersistAppliedRecoveryOnDisk: empty sha")
	}
	plan, err := LoadChangePlanFromFile(path)
	if err != nil {
		return fmt.Errorf("PersistAppliedRecoveryOnDisk load: %w", err)
	}
	plan.AppliedCommitSHA = sha
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return fmt.Errorf("PersistAppliedRecoveryOnDisk marshal: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("PersistAppliedRecoveryOnDisk write %s: %w", path, err)
	}
	return nil
}

// LoadChangePlanFromFile reads a ChangePlan JSON from disk and
// returns a deserialised *ChangePlan. Called by the orchestrator's
// the apply stage hook when --mode=write --write-phase=apply --plan-file=X needs to install
// the plan on Mutable before the coder agent dispatches.
//
// Validation is minimal (non-empty ID, non-nil Changes, reasonable
// Status); the tool-side emit_change_plan.Execute already enforced
// the strict graph invariants (dup paths / cycles / unknown
// depends_on) when the plan was originally produced, so loading a
// file that fell out of an earlier Run can trust those properties.
// Hand-edited plan files are a supported but edge-case workflow;
// they get the same structural check as a tool-emitted plan.
//
// Returns (nil, err) on any filesystem / JSON / validation failure
// so the caller can surface a clean error rather than proceeding
// with a corrupt plan.
func LoadChangePlanFromFile(path string) (*ChangePlan, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("LoadChangePlanFromFile: empty path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("LoadChangePlanFromFile: read %s: %w", path, err)
	}
	var plan ChangePlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return nil, fmt.Errorf("LoadChangePlanFromFile: unmarshal %s: %w", path, err)
	}
	if strings.TrimSpace(plan.ID) == "" {
		return nil, fmt.Errorf("LoadChangePlanFromFile: %s has empty plan ID", path)
	}
	PreserveProofProbeOnlyPlanIdentity(&plan)
	probeOnlyProofPlan := IsPersistedProofProbeOnlyPlan(&plan) || IsPersistedNativeTestRegistrationPlan(&plan)
	if len(plan.Changes) == 0 && !probeOnlyProofPlan {
		return nil, fmt.Errorf("LoadChangePlanFromFile: %s has no changes[] — refusing to install an empty plan", path)
	}
	if probeOnlyProofPlan {
		return &plan, nil
	}
	// Recompute TargetPaths from Changes so hand-edited plans whose
	// TargetPaths drifted from Changes (the emit tool keeps them in
	// sync but nothing guarantees hand-edits do) converge to a
	// consistent W1-enforcing snapshot.
	seen := make(map[string]struct{}, len(plan.Changes))
	canonical := make([]string, 0, len(plan.Changes))
	for _, c := range plan.Changes {
		if _, dup := seen[c.Path]; dup {
			return nil, fmt.Errorf("LoadChangePlanFromFile: %s has duplicate change for path %q (one-change-per-file constraint)", path, c.Path)
		}
		seen[c.Path] = struct{}{}
		canonical = append(canonical, c.Path)
	}
	plan.TargetPaths = canonical
	return &plan, nil
}

const PlanPersistenceProofProbeOnly = "proof_probe_only"

// PreserveProofProbeOnlyPlanIdentity upgrades only the previously accepted,
// strict no-change sentinel, before its status is changed. Already transitioned
// legacy empty plans have no surviving identity witness and are not inferred.
func PreserveProofProbeOnlyPlanIdentity(plan *ChangePlan) {
	if plan != nil && plan.PersistenceKind == "" && plan.Status == PlanStatusNoChangeRequired &&
		durableProbeOnlyProofPlanShape(plan) {
		plan.PersistenceKind = PlanPersistenceProofProbeOnly
	}
}

// IsPersistedProofProbeOnlyPlan recognizes a readable durable payload, NOT a
// request to apply it. Verification and terminal states may retain its identity;
// pending/apply/unknown states cannot borrow this empty-plan loading exception.
func IsPersistedProofProbeOnlyPlan(plan *ChangePlan) bool {
	if plan == nil || plan.PersistenceKind != PlanPersistenceProofProbeOnly || !durableProbeOnlyProofPlanShape(plan) {
		return false
	}
	switch plan.Status {
	case PlanStatusNoChangeRequired, PlanStatusApplied, PlanStatusUnverified, PlanStatusVerifyFailed,
		PlanStatusRejected, PlanStatusMerged:
		return true
	default:
		return false
	}
}

func durableProbeOnlyProofPlanShape(plan *ChangePlan) bool {
	if plan == nil || len(plan.Changes) != 0 ||
		len(plan.VerificationProbes) == 0 || len(plan.TargetPaths) == 0 || len(plan.ProjectTestObservations) != 0 {
		return false
	}
	seenPaths := make(map[string]struct{}, len(plan.TargetPaths))
	for _, raw := range plan.TargetPaths {
		path := strings.TrimSpace(raw)
		if path == "" {
			return false
		}
		if _, duplicate := seenPaths[path]; duplicate {
			return false
		}
		seenPaths[path] = struct{}{}
	}
	for _, probe := range plan.VerificationProbes {
		if strings.TrimSpace(probe.ID) == "" || strings.TrimSpace(probe.Language) == "" || strings.TrimSpace(probe.Code) == "" {
			return false
		}
	}
	return true
}
