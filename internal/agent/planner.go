package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	repomaptypes "github.com/hanchaoqun/codrax/internal/tool/repomap/types"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// plannerEvaluator drives the planner agent's single-emit ReAct loop
// for B0 write-mode plan stage. The agent's one structured
// contribution is a call to emit_change_plan, which installs the
// ChangePlan on BusContext.Mutable. ParseOutput reads the installed
// plan and returns a success StageOutput; when the LLM fails to emit
// the plan within the loop cap, a clean error surfaces upstream so
// the plan stage hook writes a diagnostic to TaskState.LastError instead of
// a silent no-op.
//
// Shape is closest to the finalizer's answerDocumentEvaluator: one
// tool is expected, success is signaled by a populated slot on
// Mutable, and the loop should terminate as soon as the slot fills.
// Unlike the finalizer, planner does not support correction retries
// in B0 — if the first emit_change_plan call is rejected by the
// tool's schema validator, ParseOutput reports the failure instead
// of nudging for a retry. B1 will add retry-hint semantics once the
// plan content can be richer (open-question #1).
//
// Red-line discipline (L3): plannerEvaluator MUST NOT reference the
// ground.* package. Plan content is a structured proposal, not
// citation-bearing evidence; grounding has no meaning here.
type plannerEvaluator struct {
	// mu is captured in BuildInitialInstruction so ShouldStop can
	// check whether the emit_change_plan tool has installed a plan
	// without needing ctx at every Evaluator entry. Mirror of
	// answerDocumentEvaluator.mu.
	mu *types.MutableState

	// Default iteration caps from AgentSettings — used as the floor
	// when no per-dispatch override has been computed by the
	// orchestrator (e.g. unit tests that bypass orchestrator wiring,
	// or runs where the analyzer's IR is unavailable).
	defaultSoftIterCap int
	defaultHardIterCap int

	// Per-dispatch caps captured in BuildInitialInstruction from
	// ctx.MaxIterOverride. Zero means "no override seen — fall back
	// to the defaults above." This mirrors the per-dispatch
	// MaxIterOverride mechanism the explorer already consumes from
	// AgentContext (see internal/agent/agent.go::maxIter resolution
	// and orchestrator.go's per-dispatch scaling block). The single
	// MaxIterOverride channel carries the orchestrator's complexity-
	// aware budget decision; the planner interprets it as its inner-
	// cap soft floor (recovery slack added on top).
	dispatchSoftIterCap int
	dispatchHardIterCap int

	// Pre-emit investigation cache (Module A). Same fingerprint
	// pattern the explorer uses (explorer.go:553-570): when the
	// planner re-dispatches within the same Run with identical
	// analyzer signal, skip the keyword-search rebuild and reuse
	// the cached result. The stored key is scoped by repo root,
	// sub-repo topology, and active-set pending list so a REPL turn in
	// another repository or multi-repo focus cannot reuse a stale rank.
	searchResult      *keywordSearchResult
	searchFingerprint string

	// structuredEmitRepairActive is set after a typed planner emit tool
	// returns a failed ToolResult. The next few iterations may need a small
	// read-only diagnostic step (for example re-reading exact current bytes)
	// before the corrected emit can be sent. This flag only widens the
	// planner's soft-cap recovery window; the hard cap still bounds the loop.
	structuredEmitRepairActive bool
	// structuredEmitFailureStreak counts only typed failed plan-emitter results
	// in this dispatch. A successful structured emit or a new dispatch resets it.
	structuredEmitFailureStreak int

	// proofFollowupMaterializationOnly is true for controller-authorized
	// verification proof follow-up batches that do not currently have a typed
	// code-failure handoff requiring source repair. These batches materialize
	// probes over the already-applied worktree, with a bounded exact-file read
	// allowance but no broad exploration or source repair. Emit rejections
	// cannot renew that read allowance.
	proofFollowupMaterializationOnly bool

	// handoffSynthesisActive is true when the dispatch has typed exploration
	// handoff/context-pack material. In that state, soft-cap read-only tool
	// calls are likely exact-byte synthesis steps, not broad exploration, so
	// they are allowed until the hard cap.
	handoffSynthesisActive bool

	// handoffSynthesisReadBudget bounds ordinary repository-read calls after a
	// controller/explorer handoff has already localized the batch. The planner
	// may still read exact bytes for structured edits, but once this typed
	// budget is exhausted the schema narrows to materialization/probe tools so
	// planning cannot restart a broad investigation loop.
	// Successful reads are charged per call. Ordinary failures are charged once
	// per completed tool batch, so parallel misses leave a feedback/correction
	// opportunity; proof-only failures retain the per-call dispatch allowance.
	handoffSynthesisReadBudget   int
	handoffSynthesisReadCalls    int
	handoffSynthesisReadFailures int

	// structuredEmitRepairReadCalls bounds the exact-read window reopened after
	// a structured plan emit validator rejects a plan. This is deliberately
	// separate from the initial handoff synthesis budget: validation repair can
	// need a small current-byte check, but it must not reopen broad planning
	// exploration after the explorer has already localized the batch.
	// ReadFailures counts failed tool-result batches, not failed sibling calls.
	structuredEmitRepairReadCalls    int
	structuredEmitRepairReadFailures int

	// verifyFailureRepairActive is true when this dispatch is repairing a typed
	// verification failure rather than only materializing an initial handoff.
	// It gets a distinct bounded read/search window after ordinary handoff
	// synthesis is exhausted, because failed build/test observations can expose
	// a neighboring owner symbol that was not needed for the initial patch. This
	// remains a read-tool-only affordance; ordinary exec stays blocked by the
	// write planner policy.
	// ReadFailures counts failed tool-result batches, not failed sibling calls.
	verifyFailureRepairActive       bool
	verifyFailureRepairReadCalls    int
	verifyFailureRepairReadFailures int

	// verifyFailureProbeBatchComplete records that, after the already-bounded
	// handoff read window, the planner completed one typed run_tests probe
	// batch. The NEXT model turn can then focus on structured materialization
	// instead of reopening the same read/probe decision surface. This state is
	// advanced only between completed tool turns; it never interrupts an active
	// model byte stream and never inspects reasoning or answer prose.
	verifyFailureProbeBatchComplete bool
	verifyFailureProbeHintPending   bool

	// materializationSurfaceViolations counts typed unavailable-tool-surface
	// read attempts while the planner is in materialization-only mode. The
	// first violation gets a corrective hint; the second force-stops the dirty
	// dispatch so the controller can re-dispatch with a clean planning hint.
	materializationSurfaceViolations int
}

// plannerInvestigationTopN bounds the file list rendered into the
// planner's initial prompt. Tuned to fit comfortably in the prompt
// without crowding out the user's actual instructions; the planner
// can always grep / read_file for more if these N aren't enough.
const plannerInvestigationTopN = 12

// plannerTestSurfaceMaxItems caps each list (manifests / test dirs /
// runner hints) in the rendered Test surface so a monorepo with 50
// pyproject.toml files doesn't bury the prompt.
const plannerTestSurfaceMaxItems = 8

const (
	plannerHandoffSynthesisBaseReadBudget = 3
	plannerHandoffSynthesisMaxReadBudget  = 5
	plannerStructuredEmitRepairReadBudget = 2
	plannerVerifyFailureRepairReadBudget  = 3
	// Ordinary lanes allow two failed observation batches; proof-only retains
	// its stricter two-failed-read-call allowance for the whole dispatch.
	plannerReadFailureBudget             = 2
	plannerStructuredEmitFailureRollover = 3
)

// BuildInitialInstruction captures the Mutable pointer + per-dispatch
// iteration cap override for later ShouldStop inspection, and returns
// the PlanningHint supplement when the orchestrator's verify→plan
// retry loop (B2.3) has seeded one. The hint carries failure context
// from the previous ChangeReport so the planner knows what to avoid
// on this retry. When no hint is set (first attempt, or retry
// disabled), returns empty string and the skill's Workflow/Goal/
// Prohibitions drive the dispatch unchanged.
//
// PlannerSoftIterCapOverride consumption: the orchestrator's
// per-dispatch scaling block (orchestrator.go's StagePlan branch)
// writes the analyzer-complexity-scaled soft cap to
// ctx.PlannerSoftIterCapOverride. The hard cap is derived as soft +
// the agent-settings recovery slack (default hard - default soft).
// Zero override = no analyzer signal available → fall back to
// agent-settings defaults so unit tests and degraded paths still
// work. Distinct from MaxIterOverride (outer ReAct loop ceiling) so
// the outer cap remains a strict superset of the inner soft cap and
// the soft→hard recovery window can actually run.
func (e *plannerEvaluator) BuildInitialInstruction(ctx *types.AgentContext, sk *skill.Config) string {
	_ = sk
	e.structuredEmitRepairActive = false
	e.structuredEmitFailureStreak = 0
	e.proofFollowupMaterializationOnly = plannerContextHasProofFollowupMaterializationOnly(ctx)
	e.verifyFailureRepairActive = plannerContextHasVerifyFailureRepairMaterial(ctx)
	e.handoffSynthesisActive = plannerContextHasWriteHandoffMaterial(ctx)
	e.handoffSynthesisReadBudget = plannerHandoffSynthesisReadBudget(ctx)
	e.handoffSynthesisReadCalls = 0
	e.handoffSynthesisReadFailures = 0
	e.structuredEmitRepairReadCalls = 0
	e.structuredEmitRepairReadFailures = 0
	e.verifyFailureRepairReadCalls = 0
	e.verifyFailureRepairReadFailures = 0
	e.verifyFailureProbeBatchComplete = false
	e.verifyFailureProbeHintPending = false
	e.materializationSurfaceViolations = 0
	if ctx != nil {
		e.mu = ctx.Mutable
		if ctx.PlannerSoftIterCapOverride > 0 {
			e.dispatchSoftIterCap = ctx.PlannerSoftIterCapOverride
			recoverySlack := e.defaultHardIterCap - e.defaultSoftIterCap
			if recoverySlack < 1 {
				recoverySlack = 1
			}
			e.dispatchHardIterCap = e.dispatchSoftIterCap + recoverySlack
		} else {
			e.dispatchSoftIterCap = 0
			e.dispatchHardIterCap = 0
		}
	}
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}

	// Compose sections in this order so the planner reads its
	// orientation BEFORE the situational directive: task framing
	// (Module 0) → top-ranked files (Module A) → test infrastructure
	// facts (Module B) → planning context / retry hint (existing).
	// All sections are pure data — no "you should do X" prescriptions.
	var sections []string
	// Replan rounds open with current applied bytes before original task/source
	// framing. A nominally passing ChangeReport can still be sent back by typed
	// truth/proof authority, so this carrier is intentionally independent from
	// VerifyFailureHandoff.
	if receipt := e.buildReplanCurrentWorktreeReceiptSection(ctx); receipt != "" {
		sections = append(sections, receipt)
	}
	// Then show the latest typed verification failure, when one exists.
	if failure := e.buildVerifyFailureHandoffSection(ctx); failure != "" {
		sections = append(sections, failure)
	}
	if observations := buildWriteFailureObservationSection(ctx, types.WriteConsumerPlanner); observations != "" {
		sections = append(sections, observations)
	}
	if observations := buildWriteProbeExecutionObservationSection(ctx, types.WriteConsumerPlanner); observations != "" {
		sections = append(sections, observations)
	}
	if advice := plannerProbeRepairAdvice(ctx); advice != "" {
		sections = append(sections, advice)
	}
	if identities := buildWriteNativeTestIdentitySnapshot(ctx); identities != "" {
		sections = append(sections, identities)
	}
	if framing := e.buildTaskFramingSection(ctx); framing != "" {
		sections = append(sections, framing)
	}
	if advice := plannerIndependentCommandAdvice(ctx); advice != "" {
		sections = append(sections, advice)
	}
	if boundary := e.buildBehaviorDomainPreservationSection(ctx); boundary != "" {
		sections = append(sections, boundary)
	}
	if compatibility := e.buildCompatibilityRiskGuidanceSection(ctx); compatibility != "" {
		sections = append(sections, compatibility)
	}
	if workflow := e.buildWorkflowSeedSection(ctx); workflow != "" {
		sections = append(sections, workflow)
	}
	if proof := e.buildProofFollowupMaterializationSection(ctx); proof != "" {
		sections = append(sections, proof)
	}
	// A pre-apply exploration request is generation-scoped planning context.
	// Once typed post-apply verification has failed, current worktree bytes and
	// the failure handoff supersede that old proposed approach. Keeping it here
	// can make a rejected implementation strategy look like current authority.
	if !plannerContextHasCurrentVerifyFailureHandoff(ctx) {
		if req := e.buildWriteExplorationRequestSection(ctx); req != "" {
			sections = append(sections, req)
		}
	}
	if pack := buildWriteContextPackPromptSection(ctx, types.WriteConsumerPlanner, "Priority write context pack", 14); pack != "" {
		sections = append(sections, pack)
	} else if handoff := e.buildWriteExplorationHandoffSection(ctx); handoff != "" {
		sections = append(sections, handoff)
	}
	if !e.handoffSynthesisActive {
		if seed := e.buildInvestigationSeed(ctx); seed != "" {
			sections = append(sections, seed)
		}
	}
	if surface := e.buildTestSurfaceSection(ctx); surface != "" {
		sections = append(sections, surface)
	}
	if probes := e.buildProbeHistorySection(ctx); probes != "" {
		sections = append(sections, probes)
	}
	if history := e.buildIterationHistorySection(ctx); history != "" {
		sections = append(sections, history)
	}
	if pitfalls := e.buildActivePitfallsSection(ctx); pitfalls != "" {
		sections = append(sections, pitfalls)
	}
	if planning := e.buildPlanningContextSection(ctx); planning != "" {
		sections = append(sections, planning)
	}
	if len(sections) == 0 {
		return ""
	}
	return "\n\n" + strings.Join(sections, "\n\n")
}

func (e *plannerEvaluator) buildReplanCurrentWorktreeReceiptSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	receipt := ctx.Mutable.ReplanCurrentWorktreeReceipt()
	if receipt == nil || strings.TrimSpace(receipt.SourcePlanID) == "" || len(receipt.Paths) == 0 {
		return ""
	}
	if run := ctx.Mutable.WriteWorkflowRun(); run != nil && strings.TrimSpace(receipt.BatchID) != "" &&
		strings.TrimSpace(run.ActiveBatchID) != "" && strings.TrimSpace(receipt.BatchID) != strings.TrimSpace(run.ActiveBatchID) {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Current applied worktree generation (typed replan receipt)\n\n")
	b.WriteString("The original task/source framing describes intent and the repository baseline. Construct this replan against the current worktree bytes below: the source plan has already been applied. Do not re-add an already-applied edit. Preserve correct applied work and change only what the typed remaining obligation requires. This is current-state planning context, not permission to skip verification.\n\n")
	fmt.Fprintf(&b, "- batch: %s source_plan: %s apply_generation: %d\n", receipt.BatchID, receipt.SourcePlanID, receipt.ApplyGeneration)
	if receipt.PatchEffectRecordID != "" {
		fmt.Fprintf(&b, "- patch_effect_record: %s\n", receipt.PatchEffectRecordID)
	}
	if receipt.DiffFingerprint != "" {
		fmt.Fprintf(&b, "- applied_diff_sha256: %s\n", receipt.DiffFingerprint)
	}
	if receipt.TriggerReasonCode != "" {
		fmt.Fprintf(&b, "- replan_trigger: %s\n", receipt.TriggerReasonCode)
	}
	for _, path := range receipt.Paths {
		if strings.TrimSpace(path.Path) == "" {
			continue
		}
		fmt.Fprintf(&b, "- current_path: %s state=%s bytes=%d", path.Path, path.State, path.CurrentBytes)
		if path.CurrentSHA256 != "" {
			fmt.Fprintf(&b, " sha256=%s", path.CurrentSHA256)
		}
		fmt.Fprintf(&b, " applied_edit_receipts=%d/%d complete=%t\n", len(path.AppliedEdits), path.AppliedEditTotal, path.AppliedEditComplete)
		for _, edit := range path.AppliedEdits {
			fmt.Fprintf(&b, "  - already_applied_edit: kind=%s line=%d text_bytes=%d text_sha256=%s text_complete=%t text=%q\n",
				edit.Kind, edit.Line, edit.TextBytes, edit.TextSHA256, edit.TextComplete, edit.Text)
		}
		for _, snap := range path.CurrentSourceSnapshots {
			if strings.TrimSpace(snap.Snippet) == "" {
				continue
			}
			loc := path.Path
			if snap.LineStart > 0 {
				loc = fmt.Sprintf("%s:%d-%d", path.Path, snap.LineStart, snap.LineEnd)
			}
			parts := []string{"loc=" + loc, "reason_code=" + firstNonEmptyPlannerReceipt(snap.ReasonCode, "current_applied_generation")}
			if snap.OwnerSymbol != "" {
				parts = append(parts, "owner="+snap.OwnerSymbol)
			}
			if snap.AnchorSymbol != "" {
				parts = append(parts, "anchor="+snap.AnchorSymbol)
			}
			fmt.Fprintf(&b, "  - current_source_snapshot: %s\n", strings.Join(parts, " "))
			fmt.Fprintf(&b, "    bytes:\n%s\n", indentPlannerHandoffPreview(snap.Snippet, "      "))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func firstNonEmptyPlannerReceipt(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// buildTaskFramingSection renders the WriteAnalysisIR's task-shape
// fields as a "## Task framing" prompt section so the planner sees
// the user's classified intent BEFORE it reasons about
// keyword-ranked files. Returns "" when no WriteAnalysisIR is
// available (commit 1's write_analyzer either degraded or wasn't
// dispatched — read mode never gets here because read mode never
// invokes the planner). Pure data: kind, scope, summary, risk
// flags, scope anchors, constraints, expected outcomes — no
// "you should do X" framing.
func (e *plannerEvaluator) buildTaskFramingSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	ir := ctx.Mutable.WriteAnalysisIR()
	if ir == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Task framing\n\n")
	if ir.Request.Task.Summary != "" {
		fmt.Fprintf(&b, "- summary: %s\n", ir.Request.Task.Summary)
	}
	if ir.Request.Task.Kind != "" {
		fmt.Fprintf(&b, "- kind: %s\n", ir.Request.Task.Kind)
	}
	if ir.Request.Task.Scope != "" {
		fmt.Fprintf(&b, "- scope: %s\n", ir.Request.Task.Scope)
	}
	risks := []string{}
	if ir.Request.Risk.AffectsPublicAPI {
		risks = append(risks, "affects-public-api")
	}
	if ir.Request.Risk.ChangesPersistence {
		risks = append(risks, "changes-persistence")
	}
	if ir.Request.Risk.ChangesBuildSystem {
		risks = append(risks, "changes-build-system")
	}
	if len(risks) > 0 || ir.Request.Risk.Overall != "" {
		fmt.Fprintf(&b, "- risk: %s", ir.Request.Risk.Overall)
		if len(risks) > 0 {
			fmt.Fprintf(&b, " (%s)", strings.Join(risks, ", "))
		}
		b.WriteString("\n")
	}
	if len(ir.Request.ScopeAnchors) > 0 {
		fmt.Fprintf(&b, "- scope anchors: %s\n", strings.Join(ir.Request.ScopeAnchors, ", "))
	}
	if len(ir.Request.Constraints) > 0 {
		b.WriteString("- constraints:\n")
		missingCallers := plannerMissingCallerTargets(ctx)
		var retainedCallers []string
		for _, c := range ir.Request.Constraints {
			line := c.Kind
			if c.Kind == "observe_call" {
				if missingCallers != nil && !missingCallers[c.Target] {
					retainedCallers = append(retainedCallers, c.Target)
					continue
				}
				line = "Caller observation (not an assertion): use a separate authorized Python probe, directly import and call once at top level; store and print the returned value, never re-evaluate. Existing tests and independent commands are separate. Target"
			}
			if c.Target != "" {
				line += " on " + c.Target
			}
			if c.Note != "" {
				line += " — " + c.Note
			}
			fmt.Fprintf(&b, "  - %s\n", line)
		}
		if len(retainedCallers) > 0 {
			fmt.Fprintf(&b, "  - Do not replay %s. No new call requested in this batch. A missing assertion needs a witness, not another invocation; report only verified observations.\n", strings.Join(retainedCallers, "; "))
		}
	}
	if len(ir.Request.ExpectedOutcomes) > 0 {
		b.WriteString("- analyzer-proposed outcomes (planning guidance only; current request, exact preserve constraints, inspected source, and executed tests take precedence):\n")
		for _, o := range ir.Request.ExpectedOutcomes {
			fmt.Fprintf(&b, "  - %s\n", o)
		}
	}
	// V5-4 / §40.46: the framing renders the ACTIVE contract generation — the
	// analyzer snapshot projected through the run's tombstone ledger and the
	// verify-failure handoff — so no replan round advertises a retired id as
	// required.
	generation := ctx.Mutable.ProjectBehaviorContractGeneration(nil, nil)
	if len(generation.Contracts) > 0 || len(generation.Tombstones) > 0 {
		definitions := tool.DeliveredWriteDefinitions(types.ToolBusContext(ctx, ctx.AgentName))
		if len(definitions) > 0 {
			b.WriteString("- Delivered definitions locate code only; they prove neither execution nor assertions. Keep contract IDs and original evidence unchanged.\n")
		}
		b.WriteString("- behavior contracts:\n")
		for _, c := range generation.Contracts {
			fmt.Fprintf(&b, "  - id=%s kind=%s operator=%s", c.ID, c.Kind, c.Operator)
			if c.Polarity != "" {
				fmt.Fprintf(&b, " polarity=%s", c.Polarity)
			}
			if c.Subject != "" {
				fmt.Fprintf(&b, " subject=%s", c.Subject)
			}
			if c.Expected != "" {
				fmt.Fprintf(&b, " expected=%s", c.ExpectedForDisplay())
			}
			if c.CommandObservation != nil {
				fmt.Fprintf(&b, " %s", c.CommandObservation.Framing())
			}
			if c.IndependentFunctions != nil {
				fmt.Fprintf(&b, " %s", c.IndependentFunctions.Framing())
			}
			if c.Placement != nil {
				if c.Placement.Surface != "" {
					fmt.Fprintf(&b, " placement_surface=%s", c.Placement.Surface)
				}
				if c.Placement.Anchor != "" {
					fmt.Fprintf(&b, " placement_anchor=%s", c.Placement.Anchor)
				}
				if c.Placement.Expected != "" {
					fmt.Fprintf(&b, " placement_expected=%s", c.Placement.Expected)
				}
				if c.Placement.Relation != "" {
					fmt.Fprintf(&b, " placement_relation=%s", c.Placement.Relation)
				}
				if c.Placement.Delimiter != "" {
					fmt.Fprintf(&b, " placement_delimiter=%s", c.Placement.Delimiter)
				}
			}
			if requirement := c.RequirementForDisplay(); requirement != "" {
				b.WriteString(" " + requirement)
			}
			if _, _, ok := c.PythonFunctionSubject(); ok {
				if c.EvidenceRef != "" {
					fmt.Fprintf(&b, " analysis_support=%s", c.EvidenceRef)
				}
				if loc := definitions[c.Subject]; loc != "" {
					fmt.Fprintf(&b, " delivered_definition=%s", loc)
				}
			} else if c.EvidenceRef != "" {
				fmt.Fprintf(&b, " evidence_ref=%s", c.EvidenceRef)
			}
			b.WriteByte('\n')
		}
		for _, tombstone := range generation.Tombstones {
			fmt.Fprintf(&b, "  - retired contract id (do not reference): %s — %s\n", tombstone.ID, describeRetiredBehaviorContract(tombstone))
		}
		requiredIDs := types.RequiredWriteBehaviorContractIDs(generation.Contracts, true)
		if len(requiredIDs) > 0 {
			// Keep independently observed outcomes visible, but never suggest
			// assigning them to ordinary assertion or probe contract_refs.
			var independent, planningOnly []string
			for _, contract := range generation.Contracts {
				if (contract.CommandObservation != nil || contract.IndependentFunctions != nil) && types.IsHardRequiredWriteBehaviorContract(contract) {
					independent = append(independent, contract.ID)
					delete(requiredIDs, contract.ID)
				} else if types.IsPlanningOnlyWriteBehaviorContract(contract) {
					planningOnly = append(planningOnly, contract.ID)
				}
			}
			orderedRequired := make([]string, 0, len(requiredIDs))
			for id := range requiredIDs {
				if id = strings.TrimSpace(id); id != "" {
					orderedRequired = append(orderedRequired, id)
				}
			}
			sort.Strings(orderedRequired)
			independent = dedupSortedPlannerStrings(independent)
			planningOnly = dedupSortedPlannerStrings(planningOnly)
			b.WriteString("- verification proof carrier map (typed soft guidance; plan emission may remain partial):\n")
			if len(independent) > 0 {
				fmt.Fprintf(&b, "  - independent receipt only (not test or probe contract_refs): %s\n", strings.Join(independent, ", "))
			}
			if len(orderedRequired) > 0 {
				fmt.Fprintf(&b, "  - required contract_refs for a verified close: %s\n", strings.Join(orderedRequired, ", "))
			}
			if len(planningOnly) > 0 {
				fmt.Fprintf(&b, "  - planning-only context ids (these refs alone close no required proof): %s\n", strings.Join(planningOnly, ", "))
			}
			if len(orderedRequired) > 0 {
				b.WriteString("  - one exact project assertion or verification probe may reference multiple required ids only when it directly proves each one; partial mappings are legal but leave every omitted required id explicitly unverified.\n")
				b.WriteString("  - For Python, map an exact caller example to the project method asserting that input and result, including parameterized cases. Include its specific contract id, not just the general rule. A plain Python probe shows execution only.\n")
			}
		}
	}
	return b.String()
}

func dedupSortedPlannerStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func (e *plannerEvaluator) buildCompatibilityRiskGuidanceSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	ir := ctx.Mutable.WriteAnalysisIR()
	if ir == nil {
		return ""
	}
	risk := ir.Request.Risk
	if !risk.AffectsPublicAPI && !risk.ChangesPersistence && !risk.ChangesBuildSystem {
		return ""
	}
	var bullets []string
	if risk.AffectsPublicAPI {
		bullets = append(bullets, "public API surface may be affected: inspect the existing callable/configuration surface for the touched component before emitting changes, then prefer preserving existing behavior or provide a migration-compatible path when the current batch can do so cleanly.")
	}
	if risk.ChangesPersistence {
		bullets = append(bullets, "persistent output/layout/state may change: inspect nearby configuration registration, defaults, and output-path consumers before emitting changes; prefer a default-compatible path or an explicit opt-in/configuration switch unless the typed success criteria require a breaking default.")
	}
	if risk.ChangesBuildSystem {
		bullets = append(bullets, "build/test/install behavior may change: inspect the existing build/install configuration surface before emitting changes, and include a verification probe that exercises both the changed path and the existing stable path when practical.")
	}
	var b strings.Builder
	b.WriteString("## Compatibility risk guidance\n\n")
	b.WriteString("Soft planning guidance derived from typed risk flags. This section is not a hard gate; validation, approval, and verifier verdicts still consume structured artifacts only.\n")
	for _, bullet := range bullets {
		fmt.Fprintf(&b, "- %s\n", bullet)
	}
	b.WriteString("- If compatibility exploration finds an existing option/default registration, prefer extending that typed surface instead of replacing default behavior outright; include the touched config/default path in the ChangePlan.\n")
	b.WriteString("- When the plan intentionally changes default behavior, state that in the ChangePlan rationale and include a verification surface for the compatibility boundary.\n")
	return strings.TrimRight(b.String(), "\n")
}

// buildBehaviorDomainPreservationSection turns the presence of typed behavior
// contracts into one language-neutral planning reminder. It deliberately does
// not inspect the user's request, source text, patch text, model rationale, or
// final answer. Existing tests are witnesses, not a proof that unrepresented
// truth partitions may be discarded; the planner still owns the proposed edit
// and verifier artifacts, and all hard verdicts remain parser/tool driven.
func (e *plannerEvaluator) buildBehaviorDomainPreservationSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	ir := ctx.Mutable.WriteAnalysisIR()
	if ir == nil || len(ir.Request.BehaviorContracts) == 0 {
		return ""
	}
	return "## Existing behavior-domain preservation\n\n" +
		"Soft planning guidance activated by typed behavior contracts; this is not a hard gate and does not infer intent from prose. " +
		types.WriteBehaviorContractObservationTeaching
}

// buildWriteExplorationRequestSection renders a typed request for targeted
// read-only exploration before the planner emits a bounded ChangePlan. It is a
// soft workflow cue, not a hard gate: if the planner already has enough typed
// information it can still proceed through normal ChangePlan validation.
func (e *plannerEvaluator) buildWriteExplorationRequestSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	req := ctx.Mutable.WriteExplorationRequest()
	if req == nil {
		return ""
	}
	if req.Goal == "" &&
		len(req.ExplorationQuestions) == 0 &&
		len(req.CandidatePaths) == 0 &&
		len(req.Constraints) == 0 &&
		len(req.EvidenceRequirements) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Targeted source exploration request\n\n")
	proof := currentPlannerProofPresentation(ctx, ctx.Mutable.WriteWorkflowRun())
	if proof != nil && req.BatchID == proof.batch.ID {
		b.WriteString("Use these paths and requirements to locate current evidence with the reads allowed by Verification proof materialization. This does not authorize edits or broaden the dispatch.\n")
	} else {
		b.WriteString("This write batch may need read-only source exploration before planning edits. Use this typed request to guide any grep/read_file/repo_map work, then emit a bounded ChangePlan only after the relevant existing patterns, invariants, and verification surface are clear enough.\n")
	}
	if req.BatchID != "" {
		fmt.Fprintf(&b, "- batch_id: %s\n", req.BatchID)
	}
	if req.Goal != "" {
		fmt.Fprintf(&b, "- goal: %s\n", req.Goal)
	}
	if req.MaxRounds > 0 {
		fmt.Fprintf(&b, "- max_rounds: %d\n", req.MaxRounds)
	}
	writePlannerList(&b, "questions", req.ExplorationQuestions, 8)
	writePlannerList(&b, "candidate_paths", req.CandidatePaths, 10)
	writePlannerList(&b, "constraints", req.Constraints, 8)
	requirements := req.EvidenceRequirements
	if proof != nil && req.BatchID == proof.batch.ID {
		requirements = nil
		for _, criterion := range req.EvidenceRequirements {
			if !proof.ownsCriterion(criterion) {
				requirements = append(requirements, proof.criterion(criterion))
			}
		}
	}
	writePlannerList(&b, "evidence_requirements", requirements, 8)
	return strings.TrimSpace(b.String())
}

// buildWriteExplorationHandoffSection renders the compact read-only
// exploration handoff for the current write batch. This is advisory planning
// context only: it never bypasses ChangePlan validation, apply safety checks,
// or verifier requirements. The section exists so a write planner can reuse
// source exploration without unfolding the repository again.
func (e *plannerEvaluator) buildWriteExplorationHandoffSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	handoff := ctx.Mutable.WriteExplorationHandoff()
	if handoff == nil {
		return ""
	}
	if handoff.Goal == "" &&
		len(handoff.ExplorationQuestions) == 0 &&
		len(handoff.TargetFiles) == 0 &&
		len(handoff.RelevantSymbols) == 0 &&
		len(handoff.ExistingPatterns) == 0 &&
		len(handoff.Invariants) == 0 &&
		len(handoff.TestSurface) == 0 &&
		len(handoff.RiskNotes) == 0 &&
		len(handoff.Unknowns) == 0 &&
		len(handoff.EvidenceRefs) == 0 &&
		plannerConventionGraphNodeCount(handoff.ConventionGraph) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("## Prior code exploration handoff\n\n")
	b.WriteString("Read-only findings from an earlier source exploration for this write batch. Use them as planning context: preserve listed invariants, follow existing patterns, prefer bounded edits in the target files, and run focused verification. If material unknowns remain, use read-only tools before emitting a ChangePlan. Do not treat this handoff as final-answer evidence and do not skip ChangePlan validation.\n")
	if handoff.BatchID != "" {
		fmt.Fprintf(&b, "- batch_id: %s\n", handoff.BatchID)
	}
	if handoff.Goal != "" {
		fmt.Fprintf(&b, "- goal: %s\n", handoff.Goal)
	}
	if handoff.Confidence != "" {
		fmt.Fprintf(&b, "- confidence: %s\n", handoff.Confidence)
	}
	writePlannerList(&b, "exploration_questions", handoff.ExplorationQuestions, 8)
	writePlannerList(&b, "target_files", handoff.TargetFiles, 10)
	writePlannerList(&b, "relevant_symbols", handoff.RelevantSymbols, 12)
	writePlannerList(&b, "existing_patterns", handoff.ExistingPatterns, 8)
	writePlannerList(&b, "invariants", handoff.Invariants, 8)
	writePlannerList(&b, "test_surface", handoff.TestSurface, 8)
	writePlannerList(&b, "risk_notes", handoff.RiskNotes, 8)
	writePlannerList(&b, "unknowns", handoff.Unknowns, 8)
	writePlannerList(&b, "conventions", plannerConventionGraphRows(handoff.ConventionGraph, 8), 8)
	if len(handoff.EvidenceRefs) > 0 {
		limit := len(handoff.EvidenceRefs)
		if limit > 8 {
			limit = 8
		}
		b.WriteString("- evidence_refs:\n")
		for _, ref := range handoff.EvidenceRefs[:limit] {
			label := ref.Subject
			if label == "" {
				label = ref.AnchorSymbol
			}
			if label == "" {
				label = ref.Kind
			}
			loc := ref.Source
			if ref.LineStart > 0 {
				loc += fmt.Sprintf(":%d", ref.LineStart)
			}
			if ref.LineEnd > ref.LineStart {
				loc += fmt.Sprintf("-%d", ref.LineEnd)
			}
			switch {
			case loc != "" && label != "":
				fmt.Fprintf(&b, "  - %s @ %s", label, loc)
			case loc != "":
				fmt.Fprintf(&b, "  - %s", loc)
			case label != "":
				fmt.Fprintf(&b, "  - %s", label)
			default:
				b.WriteString("  - evidence")
			}
			if ref.Summary != "" {
				fmt.Fprintf(&b, " — %s", ref.Summary)
			}
			b.WriteByte('\n')
		}
		if len(handoff.EvidenceRefs) > limit {
			fmt.Fprintf(&b, "  - ... +%d more evidence ref(s)\n", len(handoff.EvidenceRefs)-limit)
		}
	}
	return strings.TrimSpace(b.String())
}

func writePlannerList(b *strings.Builder, label string, values []string, limit int) {
	if len(values) == 0 {
		return
	}
	if limit <= 0 || limit > len(values) {
		limit = len(values)
	}
	fmt.Fprintf(b, "- %s: %s", label, strings.Join(values[:limit], ", "))
	if len(values) > limit {
		fmt.Fprintf(b, ", +%d more", len(values)-limit)
	}
	b.WriteByte('\n')
}

func plannerConventionGraphNodeCount(graph *types.ConventionGraph) int {
	if graph == nil {
		return 0
	}
	normalized := types.NormalizeConventionGraph(*graph)
	return len(normalized.Nodes)
}

func plannerConventionGraphRows(graph *types.ConventionGraph, limit int) []string {
	if graph == nil {
		return nil
	}
	normalized := types.NormalizeConventionGraph(*graph)
	if limit <= 0 || limit > len(normalized.Nodes) {
		limit = len(normalized.Nodes)
	}
	rows := make([]string, 0, limit)
	for _, node := range normalized.Nodes[:limit] {
		row := string(node.Category) + ": " + node.Summary
		if node.Source != "" {
			row += " @ " + node.Source
			if node.LineStart > 0 {
				row += fmt.Sprintf(":%d", node.LineStart)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// buildWorkflowSeedSection renders the write_analyzer's typed task shape as a
// rolling workflow seed. This is soft planning context only: it gives the
// planner a bounded "next batch" frame without becoming a hard gate or parsing
// user/model prose. The existing ChangePlan remains the concrete apply unit.
func (e *plannerEvaluator) buildWorkflowSeedSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	if run := ctx.Mutable.WriteWorkflowRun(); run != nil {
		return buildCurrentWriteBatchPrompt(run, plannerProofFollowupBatch(ctx, run) != nil)
	}
	ir := ctx.Mutable.WriteAnalysisIR()
	if ir == nil {
		return ""
	}
	plan := writeflow.NormalizeWorkflowPlan(writeflow.WorkflowSeedFromWriteAnalysis(ir))
	if plan.Goal == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Rolling write workflow\n\n")
	b.WriteString("Structured workflow seed from write_analyzer. Use it to scope this dispatch to one bounded next batch; this is planning context, not a hard gate. Do not unfold the whole project when a smaller batch can be explored, planned, applied, and verified first.\n\n")
	fmt.Fprintf(&b, "- goal: %s\n", plan.Goal)
	if plan.Strategy != "" {
		fmt.Fprintf(&b, "- strategy: %s\n", plan.Strategy)
	}
	if plan.MaxBatches > 0 {
		fmt.Fprintf(&b, "- max_batches: %d\n", plan.MaxBatches)
	}
	if len(plan.KnownConstraints) > 0 {
		b.WriteString("- known_constraints:\n")
		for _, c := range plan.KnownConstraints {
			fmt.Fprintf(&b, "  - %s\n", c)
		}
	}
	if len(plan.SuccessCriteria) > 0 {
		b.WriteString("- success_criteria:\n")
		for _, c := range plan.SuccessCriteria {
			fmt.Fprintf(&b, "  - %s\n", c)
		}
	}
	if plan.NextBatch != nil {
		batch := *plan.NextBatch
		b.WriteString("- next_batch:\n")
		if batch.ID != "" {
			fmt.Fprintf(&b, "  - id: %s\n", batch.ID)
		}
		fmt.Fprintf(&b, "  - goal: %s\n", batch.Goal)
		if batch.Status != "" {
			fmt.Fprintf(&b, "  - status: %s\n", batch.Status)
		}
		if batch.NeedsCodeExploration {
			b.WriteString("  - needs_code_exploration: true\n")
		}
		if batch.Purpose != "" {
			fmt.Fprintf(&b, "  - purpose: %s\n", batch.Purpose)
		}
		if batch.WhyThisBatch != "" {
			fmt.Fprintf(&b, "  - why_this_batch: %s\n", batch.WhyThisBatch)
		}
		if len(batch.ExploreTargets) > 0 {
			fmt.Fprintf(&b, "  - explore_targets: %s\n", strings.Join(batch.ExploreTargets, ", "))
		}
		if len(batch.ExpectedPaths) > 0 {
			fmt.Fprintf(&b, "  - expected_paths: %s\n", strings.Join(batch.ExpectedPaths, ", "))
		}
		if len(batch.SuccessCriteria) > 0 {
			b.WriteString("  - batch_success_criteria:\n")
			for _, c := range batch.SuccessCriteria {
				fmt.Fprintf(&b, "    - %s\n", c)
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (e *plannerEvaluator) buildProofFollowupMaterializationSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	proof := currentPlannerProofPresentation(ctx, ctx.Mutable.WriteWorkflowRun())
	if proof == nil {
		return ""
	}
	batch := proof.batch
	var b strings.Builder
	b.WriteString("## Verification proof materialization\n\n")
	b.WriteString("Typed workflow state marks this active batch as a verification proof follow-up over an already-applied worktree, with no typed code-failure handoff currently authorizing repair. Keep `changes: []`. Do not create or edit production, test, fixture, documentation, or other auxiliary files to manufacture proof; any file repair requires a separate impact batch or a same-batch typed verification-failure handoff.\n")
	if proof.grant.AssertionRepairOnly() {
		fmt.Fprintf(&b, "Changed targets already executed. Only existing-test registration is available. Read the entire current unittest file and receive it in a model turn. Emit project_test_observations using test_path and an offered assertion_ref or exact assertion_suite/assertion_id. Review all pending contract_refs for their original files: %s. Bind only directly tested inputs and results. No probes or dry runs. Verification runs the tests again; unsupported assertions stay unverified.\n", strings.Join(proof.grant.AssertionRepairRefs(), ", "))
	} else if proof.grant != nil {
		b.WriteString("This dispatch permits read-only existing-test registration: first read each entire existing Python unittest file and receive its contents in a model turn. For fresh_verification_evidence_required, register only a new method/contract pair directly checking the missing behavior: emit `project_test_observations[]` with test_path, existing contract_refs, and an offered assertion_ref or the exact assertion_suite/assertion_id pair. It is not a test pass: verification must execute these exact tests again. No additional metadata fields are needed. Registration and probes are separate; do not combine these two plan shapes. Do not change contracts. Registration does not replace verification_probe_required. Only a matching independent receipt, not a test or probe, can establish independent_command_receipt_required.\n")
		if covered := proof.grant.ReviewedMethodCoverage(); covered != "" {
			fmt.Fprintf(&b, "Already covered on this delivery [file, suite, method, contract], not registration candidates: %s. If execution is missing and no new method checks a missing behavior, emit only verification_probes for the outstanding targets. Do not replay observed calls or relabel unrelated assertions.\n", covered)
		}
	}
	if !proof.grant.AssertionRepairOnly() {
		if proof.reviewedAssertionsVisible() {
			b.WriteString("Reviewed probes already executed changed code. Unverified probe or native declarations and unbound assertions need direct evidence, not a repeat of the same call. Check existing methods for the exact input and result. An unresolved original line cannot establish the current source value. Use a new probe only for distinct missing execution; keep unsupported obligations unverified.\n")
		}
		b.WriteString("A separate `verification_probes[]` plan can execute changed code and bind target-execution criteria. For behavior proof, the selected runtime must emit a compatible assertion witness. Python plain probes are execution-only: if no applicable native assertion or other authorized assertion witness is available, retain any execution evidence and leave behavior unverified.\n")
	}
	fmt.Fprintf(&b, "Before forming the verification plan, use bounded `read_file` calls if needed to inspect the current worktree's changed code, relevant tests, and necessary project metadata. Use the current repository root and returned source paths; do not assume prior plan summaries contain current bytes. This dispatch allows up to %d successful reads or %d failed reads; the next turn closes reads when either count is reached, including all calls already admitted in the same tool batch. Rejected plan submissions do not refresh this allowance. Repository search and source writes remain unavailable in this proof-only lane.\n", plannerHandoffSynthesisBaseReadBudget, plannerReadFailureBudget)
	if len(batch.ExpectedPaths) > 0 {
		fmt.Fprintf(&b, "- expected_paths: %s\n", strings.Join(batch.ExpectedPaths, ", "))
	}
	if len(batch.SuccessCriteria) > 0 {
		b.WriteString("- proof_criteria:\n")
		for _, c := range batch.SuccessCriteria {
			fmt.Fprintf(&b, "  - %s\n", proof.criterion(c))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// buildInvestigationSeed implements Module A's pre-emit investigation
// orientation. Runs the same keywordSearchWithOptions API the
// read-mode explorer uses (explorer.go:553-570) so the planner sees
// the same structural-rank + IDF + entity-boost ranking. Caches the
// graph on Mutable.SearchGraph() if not already present so the
// emit_evidence grounder + later tool calls can re-rank without
// rebuilding. Returns a "## Likely-relevant files" section listing
// the top N paths — pure data, no prescription.
//
// Returns "" when the analyzer signal is absent (e.g. no keywords)
// or the repo has no rankable files. The planner falls through to
// its skill workflow without orientation in that case.
func (e *plannerEvaluator) buildInvestigationSeed(ctx *types.AgentContext) string {
	if ctx == nil {
		return ""
	}
	keywords := irKeywords(ctx)
	if len(keywords) == 0 || ctx.RepoRoot == "" {
		return ""
	}

	// Re-rank fingerprint mirrors explorer's pattern. Includes the
	// signal axes that change the ranking; matches what's passed to
	// keywordSearchWithOptions below.
	entities := irEntities(ctx)
	mentionedEntities := irMentionedEntities(ctx)
	primaryEntities := irPrimaryEntities(ctx)
	domainHints := irDomainHints(ctx)
	maxFiles := MaxFilesForComplexity(irComplexity(ctx))
	exactContract := irExactResolutionContract(ctx)
	sourceScope := irSourceScopeProfile(ctx)
	var exactTargets []string
	exactPolicy := ""
	if exactContract != nil {
		exactTargets = exactContract.Targets
		exactPolicy = string(exactContract.RelatedContextPolicy)
	}
	suppressExactAnchors := observationOnlyRuntimeArtifactForExplorer(ctx)
	fp := keywordSearchScopedFingerprint(ctx, keywordSearchFingerprint(keywords, entities, mentionedEntities, primaryEntities, domainHints, exactTargets, exactPolicy, maxFiles, suppressExactAnchors, sourceScope.Fingerprint()))

	var sr *keywordSearchResult
	switch {
	case e.searchResult != nil && e.searchFingerprint == fp:
		sr = e.searchResult
	default:
		sr = keywordSearchWithOptions(keywords, ctx.RepoRoot, keywordSearchOptions{
			Entities:                   entities,
			MentionedEntities:          mentionedEntities,
			PrimaryEntities:            primaryEntities,
			DomainHints:                domainHints,
			MaxFiles:                   maxFiles,
			ExactResolution:            exactContract,
			SourceScope:                sourceScope,
			SuppressExactEntityAnchors: suppressExactAnchors,
			MultiGraph:                 ctx.MultiGraph,
			SearchGraph:                keywordSearchGraphHandle(ctx, ctx.RepoRoot),
			PendingSubRepos:            ctx.PendingSubRepos,
		})
		e.searchResult = sr
		e.searchFingerprint = fp
		if sr != nil && sr.Graph != nil && ctx.Mutable != nil {
			// Publish so later tool calls in this dispatch (and
			// downstream Coder if SearchGraph stays alive across
			// stages) can read without rebuilding.
			ctx.Mutable.SetSearchGraph(sr.Graph)
		}
	}
	if sr == nil || len(sr.Files) == 0 {
		return ""
	}

	limit := plannerInvestigationTopN
	if limit > len(sr.Files) {
		limit = len(sr.Files)
	}
	var b strings.Builder
	b.WriteString("## Likely-relevant files\n\n")
	b.WriteString("Top files ranked by structural importance (repo_map) + keyword match (grep IDF) + entity boost. These are advisory candidates only; the bounded ChangePlan must still be based on current file bytes and typed workflow context.\n\n")
	for i := 0; i < limit; i++ {
		f := sr.Files[i]
		fmt.Fprintf(&b, "  - %s\n", f.Path)
	}
	if len(sr.Files) > limit {
		fmt.Fprintf(&b, "  - … (+%d more — call repo_map for the full list)\n", len(sr.Files)-limit)
	}
	return b.String()
}

// buildTestSurfaceSection implements Module B. Derives the
// testing-layout navigation from the cached repomap Graph (no new disk
// I/O). File names identify project/build families or explicit framework
// configuration markers, not a selected runner or native assertion protocol.
//
// Returns "" when no graph is available (analyzer signal too weak,
// or first dispatch in a non-explorer-led plan-only path) so the
// planner just falls through to its workflow without this hint.
func (e *plannerEvaluator) buildTestSurfaceSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	graph := plannerSearchGraph(ctx)
	if graph == nil {
		return ""
	}
	profile := extractTestProfile(graph)
	if profile.empty() {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Test surface\n\n")
	b.WriteString("Read-only testing-layout navigation from repo_map paths, without inspecting manifest contents or probing the environment. Generic manifests identify language/build families, not a test framework, test command, or installed runner; explicit configuration markers apply only to their containing project. These hints do not choose the selected native protocol or establish execution or assertion identities. Current typed test-surface selection and observed native identities remain separate authorities.\n\n")
	if len(profile.Manifests) > 0 {
		b.WriteString("Manifests detected: ")
		b.WriteString(strings.Join(profile.Manifests, ", "))
		b.WriteString("\n")
	}
	if len(profile.TestDirs) > 0 {
		b.WriteString("Test directories observed: ")
		b.WriteString(strings.Join(profile.TestDirs, ", "))
		b.WriteString("\n")
	}
	if len(profile.RunnerHints) > 0 {
		b.WriteString("Project/build and configuration markers: ")
		b.WriteString(strings.Join(profile.RunnerHints, ", "))
		b.WriteString("\n")
	}
	return b.String()
}

// buildProbeHistorySection renders Module E's plan-stage probe
// results into the planner's initial prompt. Each probe is one
// run_tests(dry_run=true, verification_probe={...}) call the planner made earlier in this
// dispatch (or in a prior dispatch within the same Run, before a
// retry). The section enumerates probes in order with verbatim
// pass/fail counts + failure summary so the planner can compare
// "what the existing suite reports today" against the changes it's
// about to propose.
//
// Empty when no probe has fired this Run.
func (e *plannerEvaluator) buildProbeHistorySection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	probes := ctx.Mutable.PlanStageProbeReports()
	if len(probes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Probe results\n\n")
	b.WriteString("Each entry is a run_tests(dry_run=true, verification_probe={...}) probe you fired earlier in this Run. First-plan probes describe small typed behavior checks before apply; verify-failure replan probes describe the current already-applied worktree. The rows are typed probe facts with pass/fail counts and bounded probe output.\n\n")
	if plannerProbeHistorySupportsNoChangeSentinel(ctx.Mutable) {
		b.WriteString("No-change sentinel available: the current applied-plan probe satisfies the shared typed qualification, including target authority and remaining confidence checks. A bounded ChangePlan with `changes: []` records `no_change_required` when the current already-applied worktree satisfies the failure point, avoiding a duplicate edit against stale bytes. A probe pass alone is not this qualification.\n\n")
	}
	for i, r := range probes {
		if r == nil {
			continue
		}
		passed := 0
		failed := 0
		for _, tr := range r.TestResults {
			if tr.Passed {
				passed++
			} else {
				failed++
			}
		}
		fmt.Fprintf(&b, "### Probe %d\n\n", i+1)
		fmt.Fprintf(&b, "Tests: %d passed, %d failed.\n\n", passed, failed)
		for _, cmd := range r.ExecutedCommands {
			if strings.TrimSpace(cmd.Command) == "" {
				continue
			}
			fmt.Fprintf(&b, "Command: `%s` (cwd=%s, exit=%d)\n\n", cmd.Command, cmd.WorkingDir, cmd.ExitCode)
		}
		if r.FailureSummary != "" {
			b.WriteString("Failure summary (verbatim):\n")
			b.WriteString(r.FailureSummary)
			b.WriteString("\n")
			if r.FailureSummaryBlobRef != "" {
				fmt.Fprintf(&b, "(Full stderr at %s — call read_file with line_offset/limit to page through.)\n", r.FailureSummaryBlobRef)
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func plannerProbeHistorySupportsNoChangeSentinel(mu *types.MutableState) bool {
	if mu == nil {
		return false
	}
	// Availability is presentation of the existing tool/controller decision,
	// not a second qualification inferred from an aggregate passing score.
	return writeflow.QualifyNoChangeReplanSentinel(writeflow.NoChangeReplanQualificationInput{
		VerifyFailureHandoff: mu.VerifyFailureHandoff(),
		PriorPlan:            mu.ChangePlan(),
		PlannerProbeReports:  mu.PlanStageProbeReports(),
		RequireAppliedWork:   true,
	}).Allowed
}

// buildIterationHistorySection renders Module C's iteration ledger
// into the planner's initial prompt. Empty on the first plan attempt
// (ledger is empty until clearForReplan appends after attempt 1's
// verify failure). The section gives the planner the FULL history
// of prior attempts in this Run — every PlanSummary verbatim, every
// FailureSummary verbatim, every changed-files list. The planner
// reads them and decides; the system attaches no commentary.
func (e *plannerEvaluator) buildIterationHistorySection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	return types.RenderIterationLedger(ctx.Mutable.IterationLedger())
}

// buildActivePitfallsSection renders the stage-3 Failure
// Taxonomy entries the orchestrator deemed relevant to this
// plan dispatch. Each pitfall shows up as a single bullet
// (name + 1-line description + trigger) so the planner sees
// the WHAT + WHY without losing context budget. Empty when
// no pitfalls apply (typical for first plan in a fresh repo,
// for tasks whose kind doesn't match any pattern, or when
// the failure-taxonomy feature is disabled).
//
// The framing is descriptive (these patterns happened
// before), not prescriptive (you must do X). The LLM reads
// the pattern + decides for itself whether THIS plan
// triggers it.
func (e *plannerEvaluator) buildActivePitfallsSection(ctx *types.AgentContext) string {
	if ctx == nil || len(ctx.ActivePitfalls) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Known active pitfalls in this repo\n\n")
	b.WriteString("Past plans in this repo failed due to the patterns below. Each one is annotated with what triggers it. When emitting your plan, check whether THIS task could trip any of them; if so, structure the plan to avoid the trigger. The planner is the decider — these are observations, not instructions.\n\n")
	for _, p := range ctx.ActivePitfalls {
		fmt.Fprintf(&b, "- **%s** — %s\n", strings.TrimSpace(p.Name), strings.TrimSpace(p.Description))
		if t := strings.TrimSpace(p.Trigger); t != "" {
			fmt.Fprintf(&b, "  - Trigger: %s\n", t)
		}
		if c := strings.TrimSpace(p.Consequence); c != "" {
			fmt.Fprintf(&b, "  - Typical consequence: %s\n", c)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// buildPlanningContextSection renders the existing PlanningHint —
// verify→plan retry hint, scaffold directive, or stream-stall
// recovery directive. Unchanged behavior; just refactored out of
// BuildInitialInstruction so the three-section composition stays
// readable.
func (e *plannerEvaluator) buildPlanningContextSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	hint := ctx.Mutable.PlanningHint()
	if hint == "" {
		return ""
	}
	// Consume-once: clear the hint so a subsequent sub-dispatch
	// within the same retry iteration does not double-apply it.
	ctx.Mutable.ResetPlanningHint()
	// The header is intentionally generic ("Planning context"). The
	// hint body itself carries the situation tag:
	//   - verify→plan retry — body opens with "Previous attempt N
	//     verify failed ..." (buildRetryHint).
	//   - empty-repo scaffold — body opens with "SCAFFOLD DIRECTIVE
	//     —" (planPreHook proactive seed).
	//   - streaming-stall recovery — body opens with "RETRY
	//     DIRECTIVE —" (write_scheduler transient retry).
	// Keeping the wrapper neutral avoids hardcoding "verify failed"
	// under branches where it isn't true.
	return "## Planning context\n\n" + hint +
		"\n\nFollow the directive in the planning context above. It was added because the system observed a condition that affects how this dispatch must emit."
}

// plannerSearchGraph returns the repomap.Graph cached on Mutable
// (typically by the explorer's BuildInitialInstruction or our own
// buildInvestigationSeed). Returns nil when nothing was cached or
// the cached value isn't a recognised graph type — caller handles
// nil gracefully so the planner can dispatch without the hint.
func plannerSearchGraph(ctx *types.AgentContext) *repomaptypes.Graph {
	if ctx == nil || ctx.Mutable == nil {
		return nil
	}
	g, ok := ctx.Mutable.SearchGraph().(*repomaptypes.Graph)
	if !ok {
		return nil
	}
	return g
}

// repoTestProfile is bounded testing-layout navigation for the planner.
// RunnerHints is a historical internal name for filename-derived project/
// configuration markers; it does not hold the verifier's runner selection.
type repoTestProfile struct {
	Manifests   []string
	TestDirs    []string
	RunnerHints []string
}

func (p *repoTestProfile) empty() bool {
	return len(p.Manifests) == 0 && len(p.TestDirs) == 0 && len(p.RunnerHints) == 0
}

// plannerManifestRunner supplies navigation labels from file names only.
// Generic project manifests cannot establish test frameworks, scripts,
// targets or wrapper availability. Explicit framework configuration names
// remain useful scoped leads, never evidence of installation or execution.
// Actual runner selection reads manifest contents and native test signals in
// the verifier; this map deliberately does not predict that richer decision.
var plannerManifestRunner = map[string]string{
	"go.mod":              "go (module)",
	"package.json":        "node (package manifest)",
	"pyproject.toml":      "python (project manifest)",
	"pytest.ini":          "python (pytest configuration marker)",
	"setup.py":            "python (package manifest)",
	"Cargo.toml":          "rust (Cargo project)",
	"pom.xml":             "java (Maven project)",
	"build.gradle":        "java (Gradle project)",
	"build.gradle.kts":    "java (Gradle project)",
	"Gemfile":             "ruby (Bundler manifest)",
	"CMakeLists.txt":      "cmake (build project)",
	"meson.build":         "meson (build project)",
	"Makefile":            "make (build file)",
	"oh-package.json5":    "hvigor (project/build marker)",
	"build-profile.json5": "hvigor (project/build marker)",
	"hvigorfile.ts":       "hvigor (project/build marker)",
	"cjpm.toml":           "cjpm (Cangjie project)",
	"Package.swift":       "swift (Swift package)",
}

// extractTestProfile walks the repomap Graph (zero disk I/O — the
// graph already carries every file's RelPath from the scan) and
// emits a navigation-only profile of the repo's test surface. Three
// categories:
//
//  1. Manifests: project/build or framework configuration filenames
//     (one entry per distinct manifest file path).
//  2. TestDirs: directories named tests/test/spec/__tests__ or whose
//     path contains a test-segment hint.
//  3. RunnerHints: human-readable navigation labels derived from the
//     manifest set, deduplicated.
//
// No prescription — the planner reads these and decides whether its
// plan needs to update a manifest or add a test file. Caps each list
// at plannerTestSurfaceMaxItems so a monorepo doesn't drown the
// prompt.
func extractTestProfile(g *repomaptypes.Graph) repoTestProfile {
	var profile repoTestProfile
	if g == nil {
		return profile
	}
	manifestSet := map[string]bool{}
	testDirSet := map[string]bool{}
	runnerSet := map[string]bool{}
	for _, fi := range g.Files {
		if fi == nil || fi.RelPath == "" {
			continue
		}
		base := filepath.Base(fi.RelPath)
		if hint, ok := plannerManifestRunner[base]; ok {
			manifestSet[fi.RelPath] = true
			runnerSet[hint] = true
		}
		// Test directory detection: walk path segments.
		dir := filepath.Dir(fi.RelPath)
		for _, seg := range strings.Split(filepath.ToSlash(dir), "/") {
			switch seg {
			case "tests", "test", "spec", "__tests__", "testdata":
				testDirSet[dir] = true
			}
		}
	}
	profile.Manifests = sortedKeysCapped(manifestSet, plannerTestSurfaceMaxItems)
	profile.TestDirs = sortedKeysCapped(testDirSet, plannerTestSurfaceMaxItems)
	profile.RunnerHints = sortedKeysCapped(runnerSet, plannerTestSurfaceMaxItems)
	return profile
}

// sortedKeysCapped is a small helper used by extractTestProfile so
// the rendered lists are deterministic across runs (sort) and
// bounded (cap). Cap of 0 returns the full list; positive cap
// truncates to the first N after sorting.
func sortedKeysCapped(m map[string]bool, cap int) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	if cap > 0 && len(out) > cap {
		out = out[:cap]
	}
	return out
}

// ShouldStop terminates the ReAct loop as soon as a ChangePlan has
// been installed on Mutable (any of the three emit paths' happy
// path) or when the loop has burned through its iteration cap.
//
// Three emit paths land a finished plan on Mutable.ChangePlan:
//
//  1. emit_change_plan single-shot — LLM emits the whole plan in one
//     tool call. Smallest LLM round count when the plan fits.
//
//  2. emit_plan_skeleton + emit_plan_change multi-round — skeleton
//     first (metadata only, payload-bounded), then per-file body
//     emits. The LAST emit_plan_change call promotes
//     PartialChangePlan → ChangePlan once every body slot is filled.
//
// All three names belong to the recovery list because every one of
// them is a structured emit whose function.arguments string can be
// truncated by a streaming gateway; the LLM's clean retry of any of
// them at the soft cap must be allowed to execute before the hard
// cap forces termination. The cap is the per-dispatch value captured
// in BuildInitialInstruction; when no per-dispatch override is
// present (zero value), the agent-settings default takes over.
func (e *plannerEvaluator) ShouldStop(resp llm.Response, iteration int) bool {
	if e.mu != nil && e.mu.ChangePlan() != nil {
		return true
	}
	soft, hard := e.dispatchSoftIterCap, e.dispatchHardIterCap
	if soft <= 0 || hard <= soft {
		soft, hard = e.defaultSoftIterCap, e.defaultHardIterCap
	}
	// Two-stage cap: soft cap is the normal stop; the soft→hard window
	// spares recovery iterations when the LLM is actively calling one of the
	// planner's structured-emit tools. It also spares a bounded read-only
	// diagnostic step after a structured emit was rejected: some validators
	// return typed repair data that must be consumed by re-reading exact bytes
	// before the corrected emit can be formed. The hard cap still bounds every
	// recovery path.
	if iteration >= hard {
		return true
	}
	if iteration < soft {
		return false
	}
	if plannerResponseCallsAny(resp, plannerStructuredEmitTools()...) {
		return false
	}
	if (e.materializationOnlySurfaceActive() || e.proofFollowupMaterializationOnly) && !e.verifyFailureProbeBatchComplete && plannerResponseCallsAny(resp, "run_tests") {
		return false
	}
	if e.proofFollowupReadAllowed() && plannerResponseCallsAny(resp, "read_file") {
		return false
	}
	handoffReadAllowed := e.handoffSynthesisActive && !e.proofFollowupMaterializationOnly && !e.handoffSynthesisReadBudgetExhausted()
	repairReadAllowed := e.structuredEmitRepairActive && !e.proofFollowupMaterializationOnly && !e.structuredEmitRepairReadBudgetExhausted()
	verifyFailureReadAllowed := e.verifyFailureRepairActive && !e.proofFollowupMaterializationOnly &&
		e.handoffSynthesisReadBudgetExhausted() && !e.verifyFailureRepairReadBudgetExhausted()
	if (repairReadAllowed || handoffReadAllowed || verifyFailureReadAllowed) && plannerResponseCallsAny(resp, plannerStructuredEmitRepairTools()...) {
		return false
	}
	return true
}

// FilterToolSchemas implements ToolSchemaFilter. Controller-led source
// exploration already spent the broad localization budget before this planner
// dispatch. In that typed-handoff state the planner gets a small exact-byte
// synthesis window; after that, the current turn's schema is narrowed to
// structured plan emit tools plus the typed dry-run probe tool. This keeps the
// model flexible enough to validate runtime assumptions while preventing a
// second full investigation loop from consuming every planning iteration.
func (e *plannerEvaluator) FilterToolSchemas(ctx *types.AgentContext, schemas []llm.ToolSchema) []llm.ToolSchema {
	if e == nil || len(schemas) == 0 {
		return schemas
	}
	if !e.proofFollowupMaterializationOnly {
		schemas = withWriteMethodNavigation(ctx, schemas, "emit_change_plan")
	}
	requiresReplacementPatch := plannerContextRequiresReplacementPatch(ctx)
	if requiresReplacementPatch {
		schemas = filterOutPlannerToolSchema(schemas, "run_tests")
		if len(schemas) == 0 {
			return schemas
		}
	}
	if !e.handoffSynthesisActive {
		return schemas
	}
	if e.proofFollowupMaterializationOnly {
		// Applied/localized does not imply the planner has current source bytes.
		// Permit only bounded exact-file reads, never the full exploration tool
		// set or source edits. Emit failures cannot renew this dispatch budget.
	} else if e.structuredEmitRepairActive {
		if !e.structuredEmitRepairReadBudgetExhausted() {
			return schemas
		}
	} else if e.verifyFailureRepairActive && e.handoffSynthesisReadBudgetExhausted() {
		if !e.verifyFailureProbeBatchComplete && !e.verifyFailureRepairReadBudgetExhausted() {
			return schemas
		}
	} else if !e.handoffSynthesisReadBudgetExhausted() {
		return schemas
	}
	allowed := plannerHandoffSynthesisMaterializationToolNames()
	if e.proofFollowupMaterializationOnly {
		allowed = plannerProofFollowupMaterializationToolNames()
		if plannerRegistrationAvailable(ctx) {
			allowed[emitPlanSkeletonToolName] = true
			if ctx.Mutable.NativeTestRegistrationAuthorization().AssertionRepairOnly() {
				delete(allowed, "run_tests")
			}
		}
		if e.proofFollowupReadAllowed() {
			allowed["read_file"] = true
		}
	}
	if e.verifyFailureProbeBatchComplete {
		// The completed typed probe batch remains in tool history. Repeating it
		// here adds no new decision surface; leave only model-authored structured
		// plan emits for the next turn.
		delete(allowed, "run_tests")
	}
	if requiresReplacementPatch {
		delete(allowed, "run_tests")
	}
	out := make([]llm.ToolSchema, 0, len(schemas))
	for _, schema := range schemas {
		if allowed[strings.TrimSpace(schema.Name)] {
			out = append(out, schema)
		}
	}
	if len(out) == 0 {
		return schemas
	}
	if e.proofFollowupMaterializationOnly {
		logging.Debug("[planner] proof-followup read allowance (success=%d/%d failure=%d/%d); tool surface=%s",
			e.handoffSynthesisReadCalls, e.handoffSynthesisReadBudget,
			e.handoffSynthesisReadFailures, plannerReadFailureBudget, strings.Join(sortedToolSchemaNames(out), ","))
	} else if e.structuredEmitRepairActive {
		logging.Debug("[planner] structured emit repair read budget exhausted (success=%d/%d failure_rounds=%d/%d); narrowed tool surface to %s",
			e.structuredEmitRepairReadCalls, plannerStructuredEmitRepairReadBudget,
			e.structuredEmitRepairReadFailures, plannerReadFailureBudget, strings.Join(sortedToolSchemaNames(out), ","))
	} else if e.verifyFailureRepairActive && e.handoffSynthesisReadBudgetExhausted() {
		logging.Debug("[planner] verify-failure repair read budget exhausted (success=%d/%d failure_rounds=%d/%d); narrowed tool surface to %s",
			e.verifyFailureRepairReadCalls, plannerVerifyFailureRepairReadBudget,
			e.verifyFailureRepairReadFailures, plannerReadFailureBudget, strings.Join(sortedToolSchemaNames(out), ","))
	} else {
		logging.Debug("[planner] handoff synthesis read budget exhausted (success=%d/%d failure_rounds=%d/%d); narrowed tool surface to %s",
			e.handoffSynthesisReadCalls, e.handoffSynthesisReadBudget,
			e.handoffSynthesisReadFailures, plannerReadFailureBudget, strings.Join(sortedToolSchemaNames(out), ","))
	}
	return out
}

func filterOutPlannerToolSchema(schemas []llm.ToolSchema, name string) []llm.ToolSchema {
	name = strings.TrimSpace(name)
	if name == "" || len(schemas) == 0 {
		return schemas
	}
	out := make([]llm.ToolSchema, 0, len(schemas))
	removed := false
	for _, schema := range schemas {
		if strings.TrimSpace(schema.Name) == name {
			removed = true
			continue
		}
		out = append(out, schema)
	}
	if !removed {
		return schemas
	}
	return out
}

func plannerContextRequiresReplacementPatch(ctx *types.AgentContext) bool {
	if ctx == nil || ctx.Mutable == nil {
		return false
	}
	return writeflow.VerifyFailureRequiresReplacementPatch(ctx.Mutable.VerifyFailureHandoff()) != ""
}

const (
	emitChangePlanToolName   = "emit_change_plan"
	emitPlanSkeletonToolName = "emit_plan_skeleton"
	emitPlanChangeToolName   = "emit_plan_change"
)

func plannerStructuredEmitTools() []string {
	return []string{
		emitChangePlanToolName,
		emitPlanSkeletonToolName,
		emitPlanChangeToolName,
	}
}

func plannerStructuredEmitRepairTools() []string {
	return []string{
		"read_file",
		"grep",
		"list_files",
		"repo_map",
	}
}

func plannerHandoffSynthesisMaterializationToolNames() map[string]bool {
	return map[string]bool{
		"run_tests":              true,
		emitChangePlanToolName:   true,
		emitPlanSkeletonToolName: true,
		emitPlanChangeToolName:   true,
	}
}

func plannerProofFollowupMaterializationToolNames() map[string]bool {
	return map[string]bool{
		"run_tests":            true,
		emitChangePlanToolName: true,
	}
}

func plannerReadSynthesisToolNames() map[string]bool {
	out := make(map[string]bool, len(plannerStructuredEmitRepairTools()))
	for _, name := range plannerStructuredEmitRepairTools() {
		out[name] = true
	}
	return out
}

func plannerResponseCallsAny(resp llm.Response, names ...string) bool {
	if len(resp.ToolCalls) == 0 || len(names) == 0 {
		return false
	}
	allowed := make(map[string]struct{}, len(names))
	for _, name := range names {
		allowed[strings.TrimSpace(name)] = struct{}{}
	}
	for _, tc := range resp.ToolCalls {
		if _, ok := allowed[strings.TrimSpace(tc.Name)]; ok {
			return true
		}
	}
	return false
}

func (e *plannerEvaluator) handoffSynthesisReadBudgetExhausted() bool {
	if e == nil || !e.handoffSynthesisActive {
		return false
	}
	if e.handoffSynthesisReadBudget <= 0 {
		return true
	}
	return e.handoffSynthesisReadCalls >= e.handoffSynthesisReadBudget ||
		e.handoffSynthesisReadFailures >= plannerReadFailureBudget
}

func (e *plannerEvaluator) proofFollowupReadAllowed() bool {
	return e != nil && e.handoffSynthesisActive && e.proofFollowupMaterializationOnly &&
		!e.handoffSynthesisReadBudgetExhausted()
}

func (e *plannerEvaluator) structuredEmitRepairReadBudgetExhausted() bool {
	if e == nil || !e.structuredEmitRepairActive {
		return false
	}
	if e.proofFollowupMaterializationOnly {
		return true
	}
	return e.structuredEmitRepairReadCalls >= plannerStructuredEmitRepairReadBudget ||
		e.structuredEmitRepairReadFailures >= plannerReadFailureBudget
}

func (e *plannerEvaluator) verifyFailureRepairReadBudgetExhausted() bool {
	if e == nil || !e.verifyFailureRepairActive {
		return false
	}
	if e.proofFollowupMaterializationOnly {
		return true
	}
	return e.verifyFailureRepairReadCalls >= plannerVerifyFailureRepairReadBudget ||
		e.verifyFailureRepairReadFailures >= plannerReadFailureBudget
}

func (e *plannerEvaluator) materializationOnlySurfaceActive() bool {
	if e == nil || !e.handoffSynthesisActive {
		return false
	}
	if e.proofFollowupMaterializationOnly {
		return !e.proofFollowupReadAllowed()
	}
	if e.structuredEmitRepairActive {
		return e.structuredEmitRepairReadBudgetExhausted()
	}
	if e.verifyFailureRepairActive && e.handoffSynthesisReadBudgetExhausted() {
		if e.verifyFailureProbeBatchComplete {
			return true
		}
		return e.verifyFailureRepairReadBudgetExhausted()
	}
	return e.handoffSynthesisReadBudgetExhausted()
}

func plannerFailedStructuredEmitCount(results []types.ToolResult) int {
	count := 0
	for _, result := range results {
		if result.Success {
			continue
		}
		switch strings.TrimSpace(result.ToolName) {
		case emitChangePlanToolName, emitPlanSkeletonToolName, emitPlanChangeToolName:
			count++
		}
	}
	return count
}

func plannerToolResultsContainFailedStructuredEmit(results []types.ToolResult) bool {
	return plannerFailedStructuredEmitCount(results) > 0
}

func plannerLastStructuredEmitRejection(results []types.ToolResult) (types.ToolResult, bool) {
	for i := len(results) - 1; i >= 0; i-- {
		result := results[i]
		if result.Success {
			continue
		}
		switch strings.TrimSpace(result.ToolName) {
		case emitChangePlanToolName, emitPlanSkeletonToolName, emitPlanChangeToolName:
			return result, true
		}
	}
	return types.ToolResult{}, false
}

func plannerStructuredEmitRejectionReason(result types.ToolResult) string {
	const fallback = "the proposed change plan was rejected by structured validation; correct the plan using the typed schema and retry"
	if pack, ok := types.PlanRepairPackFromToolResult(result); ok {
		return plannerPlanRepairPackReason(pack)
	}
	if result.Repair != nil {
		return plannerToolRepairReason(result.Repair)
	}
	return fallback
}

func plannerPlanRepairPackReason(pack types.PlanRepairPack) string {
	pack = types.NormalizePlanRepairPack(pack)
	parts := []string{"the proposed change plan was rejected by structured validation"}
	if pack.ReasonCode != "" {
		parts = append(parts, "reason="+pack.ReasonCode)
	}
	if len(pack.FailingPaths) > 0 {
		parts = append(parts, "paths="+strings.Join(plannerLimitStrings(pack.FailingPaths, 4), ","))
	}
	if len(pack.FailingFieldPaths) > 0 {
		parts = append(parts, "fields="+strings.Join(plannerLimitStrings(pack.FailingFieldPaths, 4), ","))
	}
	if len(pack.CurrentBytes) > 0 {
		surfaces := make([]string, 0, len(pack.CurrentBytes))
		for _, current := range pack.CurrentBytes {
			label := strings.TrimSpace(current.Path)
			if current.StartLine > 0 {
				label += fmt.Sprintf(":%d", current.StartLine)
				if current.EndLine > current.StartLine {
					label += fmt.Sprintf("-%d", current.EndLine)
				}
			}
			if label != "" {
				surfaces = append(surfaces, label)
			}
			if len(surfaces) >= 4 {
				break
			}
		}
		if len(surfaces) > 0 {
			parts = append(parts, "current_bytes="+strings.Join(surfaces, ","))
		}
	}
	if pack.RetryInstruction != "" {
		parts = append(parts, "retry="+pack.RetryInstruction)
	}
	return strings.Join(parts, "; ")
}

func plannerToolRepairReason(repair *types.ToolRepair) string {
	if repair == nil {
		return "the proposed change plan was rejected by structured validation; correct the plan using the typed schema and retry"
	}
	parts := []string{"the proposed change plan was rejected by structured validation"}
	if code := strings.TrimSpace(repair.Code); code != "" {
		parts = append(parts, "repair="+code)
	}
	if len(repair.Fields) > 0 {
		parts = append(parts, "fields="+strings.Join(plannerLimitStrings(repair.Fields, 4), ","))
	}
	if len(repair.Targets) > 0 {
		targets := make([]string, 0, len(repair.Targets))
		for _, target := range repair.Targets {
			file := strings.TrimSpace(target.File)
			if file == "" {
				continue
			}
			targets = append(targets, file)
			if len(targets) >= 4 {
				break
			}
		}
		if len(targets) > 0 {
			parts = append(parts, "targets="+strings.Join(targets, ","))
		}
	}
	if hint := strings.TrimSpace(repair.Hint); hint != "" {
		parts = append(parts, "retry="+limitWriteControllerText(hint, 480))
	}
	return strings.Join(parts, "; ")
}

func plannerLimitStrings(in []string, max int) []string {
	out := make([]string, 0, len(in))
	for _, value := range in {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		out = append(out, limitWriteControllerText(value, 160))
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out
}

func plannerToolResultsContainSuccessfulStructuredEmit(results []types.ToolResult) bool {
	for _, result := range results {
		if !result.Success {
			continue
		}
		switch strings.TrimSpace(result.ToolName) {
		case emitChangePlanToolName, emitPlanSkeletonToolName, emitPlanChangeToolName:
			return true
		}
	}
	return false
}

func plannerToolResultsContainCompletedProbeBatch(results []types.ToolResult) bool {
	for _, result := range results {
		if result.Success && strings.TrimSpace(result.ToolName) == "run_tests" {
			return true
		}
	}
	return false
}

func plannerContextHasWriteHandoffMaterial(ctx *types.AgentContext) bool {
	if ctx == nil || ctx.Mutable == nil {
		return false
	}
	if plannerContextHasProofFollowupMaterializationOnly(ctx) {
		return true
	}
	if plannerWorkflowSeedLocalizationCount(ctx) > 0 {
		return true
	}
	if handoff := ctx.Mutable.WriteExplorationHandoff(); handoff != nil {
		if plannerExplorationHandoffLocalizationCount(*handoff) > 0 {
			return true
		}
	}
	if pack := ctx.Mutable.WriteContextPack(); pack != nil {
		batchID, sliceID := activeWriteContextScope(ctx)
		return plannerExplorationPackLocalizationCount(*pack, batchID, sliceID) > 0
	}
	return false
}

func plannerContextHasVerifyFailureRepairMaterial(ctx *types.AgentContext) bool {
	if ctx == nil || ctx.Mutable == nil {
		return false
	}
	if plannerContextHasProofFollowupMaterializationOnly(ctx) {
		return false
	}
	if plannerContextRequiresReplacementPatch(ctx) {
		return false
	}
	return ctx.Mutable.VerifyFailureHandoff() != nil
}

// On a follow-up the controller can carry contracts not present in the
// analyzer's original snapshot. Describe ownership once, not per channel.
func plannerIndependentCommandAdvice(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil || !ctx.Mode.IsWrite() {
		return ""
	}
	var contracts []types.WriteBehaviorContract
	if proof := currentPlannerProofPresentation(ctx, ctx.Mutable.WriteWorkflowRun()); proof != nil && proof.grant != nil {
		contracts = proof.grant.Contracts
	} else {
		contracts = ctx.Mutable.ProjectBehaviorContractGeneration(nil, nil).Contracts
	}
	for _, c := range contracts {
		cmd := c.CommandObservation
		if cmd != nil && cmd.UnresolvedRequestQuote == "" && len(cmd.Argv) > 0 && cmd.WorkingDir != "" && types.IsHardRequiredWriteBehaviorContract(c) {
			return "Do not repeat the independent command in a probe, even via an equivalent subprocess. Keep caller checks in-process; exclude command output from expected_stdout. Leave independent execution to the verifier and its authorization checks. Report stdout and exit status from its own receipt or leave them unverified."
		}
	}
	return ""
}

// A passing process can still have an unobserved target. Offer repair advice
// for the current verification only; never turn it into proof or a rerun.
func plannerProbeRepairAdvice(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil || !ctx.Mode.IsWrite() {
		return ""
	}
	var current string
	if plan := ctx.Mutable.ChangePlan(); plan != nil {
		current = plan.ID
	} else if batch := currentWriteBatch(ctx.Mutable.WriteWorkflowRun()); batch != nil {
		current = batch.PlanID
	}
	var planID string
	var commands []types.ExecutedCommand
	if report := ctx.Mutable.ChangeReport(); report != nil {
		if current == "" || report.Channel != types.ChangeReportChannelPostApplyVerify {
			return ""
		}
		planID, commands = report.PlanID, report.ExecutedCommands
	} else if h := ctx.Mutable.VerifyFailureHandoff(); h != nil && h.ReportEvidenceStatus == types.VerifyFailureReportEvidenceAvailable && plannerContextHasCurrentVerifyFailureHandoff(ctx) {
		// The current batch's handoff survives the per-round plan reset.
		planID, commands = h.PlanID, h.Executed
	}
	if planID == "" || (current != "" && current != planID) {
		return ""
	}
	var child, missing bool
	for _, cmd := range commands {
		if cmd.Runner != "verification_probe" {
			continue
		}
		switch cmd.Outcome {
		case types.ExecutedCommandOutcomeExpectedStdoutMissing:
			missing = true
		case types.ExecutedCommandOutcomeExecuted:
			if cmd.Framework != "python" || cmd.ProbeExecution == nil {
				continue
			}
			t := cmd.ProbeExecution.TargetExecution
			if t != nil && t.PlanID == planID && t.ProbeID != "" && t.Status == "unknown" &&
				t.ReasonCode == "unsupported_child_execution" && t.InvocationBindingSHA256 != "" &&
				t.InvocationBindingSHA256 == types.VerificationProbeTargetInvocationSHA256(cmd.ProbeExecution) {
				child = true
			}
		case types.ExecutedCommandOutcomeSyntheticNoTests,
			types.ExecutedCommandOutcomeSyntaxCheckFallback,
			types.ExecutedCommandOutcomeSyntaxPreflight,
			types.ExecutedCommandOutcomeSuiteSkipped,
			types.ExecutedCommandOutcomeSuiteContinued,
			types.ExecutedCommandOutcomeRunnerMissing,
			types.ExecutedCommandOutcomeTimeout,
			types.ExecutedCommandOutcomeOOM,
			types.ExecutedCommandOutcomeCPULimit,
			types.ExecutedCommandOutcomeParserError,
			types.ExecutedCommandOutcomeZeroTests,
			types.ExecutedCommandOutcomeNotConfigured,
			types.ExecutedCommandOutcomeProbeConfigError,
			types.ExecutedCommandOutcomeExpectedFailureObserved,
			types.ExecutedCommandOutcomeExpectedFailureNotObserved,
			types.ExecutedCommandOutcomeBaselineUnavailable,
			types.ExecutedCommandOutcomeFailed:
			// No invocation advice for unrelated or unavailable outcomes.
			continue
		}
	}
	var advice []string
	if child {
		advice = append(advice, "Python target execution unknown: Replace the child process with an in-process import and direct call when that preserves the required behavior. If a child is essential, leave target execution unverified. Do not change production just to obtain evidence.")
	}
	if missing {
		advice = append(advice, "Check expected_stdout against this probe's own prints and the required behavior. Preserve supported expectations; a missing fragment alone does not prove a production defect.")
	}
	return strings.Join(advice, "\n")
}

func plannerContextHasCurrentVerifyFailureHandoff(ctx *types.AgentContext) bool {
	if ctx == nil || ctx.Mutable == nil {
		return false
	}
	handoff := ctx.Mutable.VerifyFailureHandoff()
	if handoff == nil {
		return false
	}
	run := ctx.Mutable.WriteWorkflowRun()
	if run == nil || strings.TrimSpace(handoff.BatchID) == "" || strings.TrimSpace(run.ActiveBatchID) == "" {
		return true
	}
	return strings.TrimSpace(handoff.BatchID) == strings.TrimSpace(run.ActiveBatchID)
}

func plannerWorkflowSeedLocalizationCount(ctx *types.AgentContext) int {
	if ctx == nil || ctx.Mutable == nil {
		return 0
	}
	seen := map[string]bool{}
	add := func(values ...string) {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value != "" {
				seen[value] = true
			}
		}
	}
	if run := ctx.Mutable.WriteWorkflowRun(); run != nil {
		activeID := strings.TrimSpace(run.ActiveBatchID)
		for _, batch := range run.Batches {
			if activeID != "" && strings.TrimSpace(batch.ID) != activeID {
				continue
			}
			add(batch.ExpectedPaths...)
			if activeID != "" {
				break
			}
		}
	}
	if ir := ctx.Mutable.WriteAnalysisIR(); ir != nil {
		add(ir.Request.ScopeAnchors...)
	}
	return len(seen)
}

func plannerContextHasProofFollowupMaterializationOnly(ctx *types.AgentContext) bool {
	if ctx == nil || ctx.Mutable == nil {
		return false
	}
	return plannerProofFollowupBatch(ctx, ctx.Mutable.WriteWorkflowRun()) != nil
}

func plannerProofFollowupBatch(ctx *types.AgentContext, run *types.WriteWorkflowRun) *types.WriteWorkflowBatch {
	if ctx == nil || ctx.Mutable == nil {
		return nil
	}
	return writeflow.CurrentProofPlanningBatch(run, ctx.Mutable.VerifyFailureHandoff() != nil)
}

func plannerExplorationHandoffLocalizationCount(handoff types.WriteExplorationHandoff) int {
	normalized := types.NormalizeWriteExplorationHandoff(handoff)
	ownerAnchorCount := 0
	if normalized.SourceLocalization != nil {
		ownerAnchorCount = types.OwnerAnchorViewFromSourceLocalizationReview(*normalized.SourceLocalization, 0).StrongCount()
	}
	return len(normalized.TargetFiles) +
		len(normalized.RelevantSymbols) +
		len(normalized.ExistingPatterns) +
		len(normalized.Invariants) +
		len(normalized.TestSurface) +
		len(normalized.EvidenceRefs) +
		ownerAnchorCount +
		plannerConventionGraphNodeCount(normalized.ConventionGraph)
}

func plannerExplorationPackLocalizationCount(pack types.WriteContextPack, batchID, sliceID string) int {
	normalized := types.NormalizeWriteContextPack(pack)
	ownerAnchorCount := 0
	ownerView := types.OwnerAnchorViewFromWriteContextPack(normalized, types.WriteConsumerPlanner, batchID, sliceID, 0)
	for _, anchor := range ownerView.Items {
		stage := strings.TrimSpace(anchor.SourceStage)
		if stage == "" {
			stage = strings.TrimSpace(normalized.SourceStage)
		}
		if stage != "explore" || types.SourcePathRoleIsAuxiliary(anchor.Role) {
			continue
		}
		switch anchor.Strength {
		case types.SourceLocalizationAnchorOwner, types.SourceLocalizationAnchorSupporting:
			ownerAnchorCount++
		}
	}
	view := normalized.ViewForScope(types.WriteConsumerPlanner, 0, batchID, sliceID)
	count := ownerAnchorCount
	for _, item := range view.Items {
		stage := strings.TrimSpace(item.SourceStage)
		if stage == "" {
			stage = strings.TrimSpace(normalized.SourceStage)
		}
		if stage != "explore" || !plannerExplorationPackLocalizationKind(strings.TrimSpace(item.Kind)) {
			continue
		}
		count++
	}
	return count
}

func plannerExplorationPackLocalizationKind(kind string) bool {
	switch kind {
	case "target_file", "evidence_ref", "symbol", "invariant", "test_surface", "pattern_hint", "convention":
		return true
	default:
		return false
	}
}

// ObserveToolResults implements ToolResultObserver. It consumes only typed tool
// result metadata, never model prose, so it can widen the planner recovery
// window without creating a prompt-routing hard gate.
func (e *plannerEvaluator) ObserveToolResults(_ *types.AgentContext, obs LoopObservation) {
	readSuccesses, readFailures := plannerReadSynthesisToolResultCounts(obs.CurrentToolResults)
	// All siblings were selected before the model saw any result in this
	// batch. Charge one ordinary failure round, preserving a chance to act on
	// the returned diagnostics. Successful acquisitions remain per-call, and
	// the proof-only branch below deliberately keeps per-call failure charging.
	readFailureRounds := 0
	if readFailures > 0 {
		readFailureRounds = 1
	}
	if e.handoffSynthesisActive {
		if e.proofFollowupMaterializationOnly {
			// The only admitted proof-only read is read_file. Its successful and
			// failed results consume one dispatch-long allowance, including after
			// emit rejection; unavailable broad-search attempts do not consume it.
			readSuccesses, readFailures = plannerReadToolResultCounts(obs.CurrentToolResults, map[string]bool{"read_file": true})
			e.handoffSynthesisReadCalls += readSuccesses
			e.handoffSynthesisReadFailures += readFailures
		} else if e.structuredEmitRepairActive {
			e.structuredEmitRepairReadCalls += readSuccesses
			e.structuredEmitRepairReadFailures += readFailureRounds
		} else if e.verifyFailureRepairActive && e.handoffSynthesisReadBudgetExhausted() {
			e.verifyFailureRepairReadCalls += readSuccesses
			e.verifyFailureRepairReadFailures += readFailureRounds
		} else {
			e.handoffSynthesisReadCalls += readSuccesses
			e.handoffSynthesisReadFailures += readFailureRounds
		}
	}
	if e.verifyFailureRepairActive && e.handoffSynthesisReadBudgetExhausted() &&
		plannerToolResultsContainCompletedProbeBatch(obs.CurrentToolResults) {
		e.verifyFailureProbeBatchComplete = true
		e.verifyFailureProbeHintPending = true
	}
	if plannerToolResultsContainSuccessfulStructuredEmit(obs.CurrentToolResults) {
		e.structuredEmitRepairActive = false
		e.structuredEmitRepairReadCalls = 0
		e.structuredEmitRepairReadFailures = 0
		e.structuredEmitFailureStreak = 0
		return
	}
	if failed := plannerFailedStructuredEmitCount(obs.CurrentToolResults); failed > 0 {
		e.structuredEmitRepairActive = true
		e.structuredEmitRepairReadCalls = 0
		e.structuredEmitRepairReadFailures = 0
		e.structuredEmitFailureStreak += failed
		e.materializationSurfaceViolations = 0
		return
	}
	if e.materializationOnlySurfaceActive() && plannerToolResultsContainUnavailableReadTool(obs.CurrentToolResults) {
		e.materializationSurfaceViolations++
	}
}

// Observe implements LoopController for planner-local materialization
// convergence. The signal reads only typed tool names, current tool-surface
// availability, and ToolRepair.Code values. It does not inspect request text,
// model rationale, or natural-language summaries.
func (e *plannerEvaluator) Observe(ctx *types.AgentContext, obs LoopObservation) LoopSignal {
	if obs.Phase != PhaseMidLoop || e == nil {
		return LoopSignal{}
	}
	if e.structuredEmitFailureStreak >= plannerStructuredEmitFailureRollover {
		return LoopSignal{
			StopRequested: true,
			StopReason:    "planner structured plan submission rejected repeatedly; restart with the latest typed repair context",
		}
	}
	if e.verifyFailureProbeHintPending && e.materializationOnlySurfaceActive() {
		e.verifyFailureProbeHintPending = false
		return LoopSignal{
			HintRequested:  true,
			HintKey:        "planner.verify-failure-probe-materialization",
			BypassThrottle: true,
			BypassBudget:   true,
			Hint:           "The bounded source-read phase and one typed verification-probe batch are complete for this verify-failure replan. On the next turn, use the current worktree snapshots, authoritative failure rows, and probe results already in context to emit the smallest structured replacement ChangePlan. Do not rerun the same probes or reopen repository exploration; a no-change/probe-only plan remains valid only when those typed results prove source repair is unnecessary.",
		}
	}
	if !e.materializationOnlySurfaceActive() {
		return LoopSignal{}
	}
	if !plannerToolResultsContainUnavailableReadTool(obs.CurrentToolResults) {
		return LoopSignal{}
	}
	if e.materializationSurfaceViolations >= 2 {
		return LoopSignal{
			StopRequested: true,
			StopReason:    "planner materialization-only tool surface ignored twice",
		}
	}
	hint := "The planning read/repair budget for this batch is exhausted. Do not call repository-reading tools in this planning round. Use the typed handoff, prior tool results, and any validator rejection already visible to emit a bounded ChangePlan now via `emit_change_plan`, or use `emit_plan_skeleton` followed by `emit_plan_change` for a large plan. `run_tests` is available only as `dry_run=true` with a `verification_probe` object; `suite` remains a test selector and must not contain `python -c` or runner flags."
	if e.proofFollowupMaterializationOnly {
		hint = "The bounded current-file read allowance for this proof-follow-up dispatch is exhausted. Do not read or edit files. Keep `changes: []`. "
		registration := plannerRegistrationAvailable(ctx)
		if registration && ctx.Mutable.NativeTestRegistrationAuthorization().AssertionRepairOnly() {
			hint += "Register only directly checked project_test_observations from an entire current test file already received. No probes or dry runs. Leave unsupported assertions unverified."
		} else {
			if registration {
				hint += "For a directly checked contract, register `project_test_observations[]` only for new method/contract pairs from an entire current test file already received. For target execution use a separate `verification_probes[]` plan; do not combine these routes. Neither replaces an independent command receipt. "
			} else {
				hint += "Bind at least one `verification_probes[]` entry to the typed proof criteria using current evidence. "
			}
			hint += "`run_tests` is available only as `dry_run=true` with a `verification_probe` object."
		}
	} else if e.verifyFailureRepairActive {
		hint = "The typed verify-failure repair read/search budget for this batch is exhausted. Do not call repository-reading tools in this planning round. Use the verify-failure handoff, failure observations, prior tool results, and current visible bytes to emit the smallest replacement ChangePlan that addresses the failed build/test signal, or emit a no-change/probe plan only when the typed evidence proves source repair is unnecessary. `run_tests` is available only as `dry_run=true` with a `verification_probe` object; ordinary command execution remains unavailable in planning."
	}
	return LoopSignal{
		HintRequested:  true,
		HintKey:        e.materializationSurfaceHintKey(),
		BypassThrottle: true,
		BypassBudget:   true,
		Hint:           hint,
	}
}

func (e *plannerEvaluator) materializationSurfaceHintKey() string {
	if e != nil && e.proofFollowupMaterializationOnly {
		return "planner.proof-followup-materialization-tool-surface"
	}
	if e != nil && e.structuredEmitRepairActive {
		return "planner.structured-emit-repair-tool-surface"
	}
	if e != nil && e.verifyFailureRepairActive {
		return "planner.verify-failure-repair-tool-surface"
	}
	return "planner.materialization-tool-surface"
}

func plannerReadSynthesisToolResultCounts(results []types.ToolResult) (successes, failures int) {
	return plannerReadToolResultCounts(results, plannerReadSynthesisToolNames())
}

func plannerReadToolResultCounts(results []types.ToolResult, readTools map[string]bool) (successes, failures int) {
	if len(results) == 0 {
		return 0, 0
	}
	for _, result := range results {
		if !readTools[strings.TrimSpace(result.ToolName)] {
			continue
		}
		if result.Success {
			successes++
		} else {
			failures++
		}
	}
	return successes, failures
}

func plannerToolResultsContainUnavailableReadTool(results []types.ToolResult) bool {
	if len(results) == 0 {
		return false
	}
	readTools := plannerReadSynthesisToolNames()
	for _, result := range results {
		if !readTools[strings.TrimSpace(result.ToolName)] || result.Repair == nil {
			continue
		}
		if strings.TrimSpace(result.Repair.Code) == unavailableToolSurfaceCode {
			return true
		}
	}
	return false
}

func plannerHandoffSynthesisReadBudget(ctx *types.AgentContext) int {
	if !plannerContextHasWriteHandoffMaterial(ctx) {
		return 0
	}
	if plannerContextHasProofFollowupMaterializationOnly(ctx) {
		return plannerHandoffSynthesisBaseReadBudget
	}
	budget := plannerHandoffSynthesisBaseReadBudget
	if ctx == nil || ctx.Mutable == nil {
		return budget
	}
	localizationCount := 0
	if handoff := ctx.Mutable.WriteExplorationHandoff(); handoff != nil {
		localizationCount += plannerExplorationHandoffLocalizationCount(*handoff)
	}
	localizationCount += plannerWorkflowSeedLocalizationCount(ctx)
	if pack := ctx.Mutable.WriteContextPack(); pack != nil {
		batchID, sliceID := activeWriteContextScope(ctx)
		localizationCount += plannerExplorationPackLocalizationCount(*pack, batchID, sliceID)
	}
	if localizationCount > 4 {
		budget++
	}
	if localizationCount > 10 {
		budget++
	}
	if budget > plannerHandoffSynthesisMaxReadBudget {
		budget = plannerHandoffSynthesisMaxReadBudget
	}
	return budget
}

// ParseOutput reads the installed ChangePlan, or reports a clean
// failure if emit_change_plan was never called successfully. The
// returned StageOutput carries MissingPiece (required by
// orchestrator's decision path) and an Error field when the
// emission failed.
func (e *plannerEvaluator) ParseOutput(
	ctx *types.AgentContext,
	messages []llm.Message,
	toolResults []types.ToolResult,
	_ []types.MCPResponse,
) (*StageOutput, error) {
	_ = messages
	out := &StageOutput{}

	var plan *types.ChangePlan
	if ctx != nil && ctx.Mutable != nil {
		plan = ctx.Mutable.ChangePlan()
	}

	if plan == nil {
		// Three failure shapes to distinguish so the caller's retry
		// hint and the user-visible LastError both carry actionable
		// information instead of "did not emit":
		//
		//  (a) Partial plan installed but file contents still missing
		//      — the outline landed, the model was midway through
		//      per-file content emits when the loop bound hit. List
		//      the missing paths so the next round knows what to do.
		//  (b) Most recent structured emit was rejected — surface the
		//      validator's reason verbatim.
		//  (c) Nothing emitted at all — generic message.
		//
		// User-facing wording deliberately avoids tool names
		// (emit_change_plan / emit_plan_skeleton / emit_plan_change)
		// and structural slot names (PartialChangePlan / ChangePlan)
		// because this string ends up on TaskState.LastError and is
		// surfaced verbatim to the user; internal tool names confuse
		// without adding actionable signal. Operator log lines below
		// keep enough breadcrumbs for ops debugging.
		var partial *types.ChangePlan
		if ctx != nil && ctx.Mutable != nil {
			partial = ctx.Mutable.PartialChangePlan()
		}
		var reason string
		if partial != nil {
			missing := plannerMissingBodies(partial)
			total := plannerNonDeleteSlotCount(partial)
			if len(missing) == 0 {
				if tr, ok := plannerLastStructuredEmitRejection(toolResults); ok {
					// A finalize-time validator can reject after every body
					// slot is filled. The partial plan is retained for a
					// one-file repair, so surface the validator's typed
					// rejection instead of misclassifying this as an internal
					// promotion mismatch.
					logging.Warning("[planner] structured emit rejected after complete partial plan: tool=%s summary=%s", tr.ToolName, tr.Summary)
					reason = plannerStructuredEmitRejectionReason(tr)
				} else {
					// Outline + every body present yet ChangePlan slot
					// stayed empty. Internal mismatch — log details, give
					// the user a short non-jargon line.
					logging.Warning("[planner] partial plan id=%s has every body filled but promotion to ChangePlan never fired (internal state mismatch)", partial.ID)
					reason = "the change plan was outlined and every file body provided, but the plan was never finalized (please retry)"
				}
			} else {
				preview := missing
				if len(preview) > 5 {
					preview = preview[:5]
				}
				logging.Warning("[planner] partial plan id=%s has %d/%d file bodies missing: %v", partial.ID, len(missing), total, missing)
				reason = fmt.Sprintf(
					"the change plan listed %d files but %d still need their contents written. Pending files: %s",
					total, len(missing),
					strings.Join(preview, ", "))
				if len(missing) > len(preview) {
					reason += fmt.Sprintf(" (and %d more)", len(missing)-len(preview))
				}
			}
		} else {
			// Default message stays neutral; operator log captures
			// the failed-tool diagnostics for ops investigation.
			reason = "no change plan was produced this round"
			for i := len(toolResults) - 1; i >= 0; i-- {
				tr := toolResults[i]
				if !tr.Success && (tr.ToolName == emitChangePlanToolName ||
					tr.ToolName == emitPlanSkeletonToolName ||
					tr.ToolName == emitPlanChangeToolName) {
					logging.Warning("[planner] structured emit rejected: tool=%s summary=%s", tr.ToolName, tr.Summary)
					reason = plannerStructuredEmitRejectionReason(tr)
					break
				}
			}
		}
		logging.Warning("[planner] no plan installed: %s", reason)
		out.MissingPiece = types.MissingFacts
		out.Error = reason
		return out, fmt.Errorf("%s", reason)
	}

	logging.Info("[planner] plan installed: id=%s changes=%d target_paths=%d",
		plan.ID, len(plan.Changes), len(plan.TargetPaths))
	out.MissingPiece = types.MissingNone
	return out, nil
}

// DetermineMissingPiece returns MissingNone on success (plan emitted)
// and MissingFacts when the emit failed — matching ParseOutput's
// decision so upstream code can observe a consistent signal.
func (e *plannerEvaluator) DetermineMissingPiece(_ *types.AgentContext, output *StageOutput) types.MissingPiece {
	if output == nil {
		return types.MissingFacts
	}
	return output.MissingPiece
}

// plannerMissingBodies returns the repo-relative paths of partial
// plan changes that still need their content written (kind in
// {create, modify} with empty NewContent, or kind=patch with empty
// Patch). delete kinds are body-trivial and excluded.
//
// Used by ParseOutput to surface the precise gap when the loop
// terminates with a partial plan installed but no completed plan.
// Pure read of partial.Changes — no mutation.
func plannerMissingBodies(partial *types.ChangePlan) []string {
	if partial == nil {
		return nil
	}
	var missing []string
	for _, c := range partial.Changes {
		switch strings.TrimSpace(c.Kind) {
		case "create", "modify":
			if strings.TrimSpace(c.NewContent) == "" {
				missing = append(missing, c.Path)
			}
		case "patch":
			if strings.TrimSpace(c.Patch) == "" && len(c.Edits) == 0 {
				missing = append(missing, c.Path)
			}
		}
	}
	return missing
}

// plannerNonDeleteSlotCount returns the number of changes that
// require a body fill (kinds: create / modify / patch). Used as the
// denominator in ParseOutput's "X/Y files still need contents"
// message so the user sees a concrete progress fraction.
func plannerNonDeleteSlotCount(partial *types.ChangePlan) int {
	if partial == nil {
		return 0
	}
	n := 0
	for _, c := range partial.Changes {
		if strings.TrimSpace(c.Kind) != "delete" {
			n++
		}
	}
	return n
}

// NewPlannerAgent constructs the B0 plan-stage agent. Wiring
// mirrors NewFinalizerAgent: a single Evaluator impl on top of
// BaseAgent's ReAct loop. The change-plan-skill provides the
// prompt and ToolSuggestions (read_file / grep / list_files /
// repo_map / exec_command / emit_change_plan).
func NewPlannerAgent(deps *Dependencies) Agent {
	return NewBaseAgent(types.AgentPlanner, deps, &plannerEvaluator{
		defaultSoftIterCap: deps.AgentSettings.PlannerSoftIterCap,
		defaultHardIterCap: deps.AgentSettings.PlannerHardIterCap,
	})
}

// buildVerifyFailureHandoffSection renders the typed carrier for the latest
// failed post-apply verification as the planner's lead section on replan
// rounds. Every row is projected from the typed ChangeReport (assertions,
// build errors, executed commands, artifact refs) — the planner gets
// failure-local repair targets instead of re-deriving the problem from
// prose or restarting broad exploration.
func (e *plannerEvaluator) buildVerifyFailureHandoffSection(ctx *types.AgentContext) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	h := ctx.Mutable.VerifyFailureHandoff()
	if h == nil {
		return ""
	}
	// Defense in depth behind the scheduler's batch-switch reset: a carrier
	// addressed to another batch must never lead this batch's plan.
	if run := ctx.Mutable.WriteWorkflowRun(); run != nil && h.BatchID != "" &&
		strings.TrimSpace(run.ActiveBatchID) != "" && h.BatchID != run.ActiveBatchID {
		return ""
	}
	var b strings.Builder
	if h.ReportEvidenceStatus == types.VerifyFailureReportEvidenceUnavailable {
		b.WriteString("## Latest verification failure (bounded durable evidence)\n\n")
	} else if h.FailureAuthority == types.VerifyFailureAuthorityModelProbeObservation {
		b.WriteString("## Latest verification observation (model probe; production verdict unproven)\n\n")
	} else {
		b.WriteString("## Latest verification failure (authoritative)\n\n")
	}
	if h.FailureAuthority == types.VerifyFailureAuthorityModelProbeObservation {
		b.WriteString("The model-authored probe outcome below was observed, but a probe-only failure is not by itself authority that production code is wrong. For an assertion or expected-output mismatch, check its comparator against typed behavior contracts or existing project tests first. If unsupported, replace the probe on the already-applied worktree instead of changing production source; if corroborated, produce a bounded repair plan. Do not restart broad exploration.\n\n")
	} else {
		b.WriteString("The previous apply of this batch failed verification. Produce a bounded repair plan that addresses these findings on the same target files — do not restart broad exploration.\n\n")
	}
	fmt.Fprintf(&b, "- plan: %s attempt: %d", h.PlanID, h.Attempt)
	if h.FailureKind != "" {
		fmt.Fprintf(&b, " failure_kind: %s", h.FailureKind)
	}
	b.WriteString("\n")
	if h.ReportEvidenceStatus != "" {
		fmt.Fprintf(&b, "- report_evidence_status: %s", h.ReportEvidenceStatus)
		if h.ReportEvidenceReasonCode != "" {
			fmt.Fprintf(&b, " reason_code=%s", h.ReportEvidenceReasonCode)
		}
		b.WriteString("\n")
	}
	if h.FailureAuthority != "" {
		fmt.Fprintf(&b, "- failure_authority: %s", h.FailureAuthority)
		if h.FailureAuthorityReasonCode != "" {
			fmt.Fprintf(&b, " reason_code=%s", h.FailureAuthorityReasonCode)
		}
		b.WriteString("\n")
	}
	if h.ReportEvidenceStatus == types.VerifyFailureReportEvidenceUnavailable {
		b.WriteString("- report-backed commands, failing tests, build errors, diagnostics, confidence, runner output, and next-surface choice: not_evaluated; do not infer them from the attempt reason code\n")
	}
	if line := renderVerifyFailureContractRelevance(h.ContractRelevance); line != "" {
		b.WriteString(line)
	}
	for _, cmd := range h.Executed {
		if strings.TrimSpace(cmd.Command) == "" {
			continue
		}
		fmt.Fprintf(&b, "- command: `%s` (cwd=%s, exit=%d, runner=%s)\n", cmd.Command, cmd.WorkingDir, cmd.ExitCode, cmd.Runner)
	}
	for _, diag := range h.Diagnostics {
		if strings.TrimSpace(diag.Category) == "" && strings.TrimSpace(diag.ReasonCode) == "" {
			continue
		}
		parts := []string{}
		if diag.Category != "" {
			parts = append(parts, "category="+diag.Category)
		}
		if diag.Severity != "" {
			parts = append(parts, "severity="+diag.Severity)
		}
		if diag.ReasonCode != "" {
			parts = append(parts, "reason_code="+diag.ReasonCode)
		}
		if diag.Runner != "" {
			parts = append(parts, "runner="+diag.Runner)
		}
		if diag.Outcome != "" {
			parts = append(parts, "outcome="+diag.Outcome)
		}
		if diag.WorkingDir != "" {
			parts = append(parts, "cwd="+diag.WorkingDir)
		}
		fmt.Fprintf(&b, "- diagnostic: %s\n", strings.Join(parts, " "))
	}
	for _, confidence := range h.Confidence {
		if strings.TrimSpace(confidence.Category) == "" && strings.TrimSpace(confidence.ReasonCode) == "" {
			continue
		}
		parts := []string{}
		if confidence.Category != "" {
			parts = append(parts, "category="+confidence.Category)
		}
		if confidence.Status != "" {
			parts = append(parts, "status="+confidence.Status)
		}
		if confidence.Severity != "" {
			parts = append(parts, "severity="+confidence.Severity)
		}
		if confidence.ReasonCode != "" {
			parts = append(parts, "reason_code="+confidence.ReasonCode)
		}
		if len(confidence.ContractRefs) > 0 {
			parts = append(parts, "contract_refs="+strings.Join(confidence.ContractRefs, ","))
		}
		if len(confidence.ChangedSymbolRefs) > 0 {
			parts = append(parts, "changed_symbol_refs="+strings.Join(confidence.ChangedSymbolRefs, ","))
		}
		if confidence.Source != "" {
			parts = append(parts, "source="+confidence.Source)
		}
		if detail := types.VerificationConfidenceDisplayDetail(confidence); detail != "" {
			parts = append(parts, "detail="+limitWriteControllerText(detail, 700))
		}
		fmt.Fprintf(&b, "- confidence: %s\n", strings.Join(parts, " "))
	}
	const maxRows = 10
	shown := 0
	for _, signal := range h.FailureSignals {
		if shown >= maxRows {
			fmt.Fprintf(&b, "- … (+%d more failure signals)\n", len(h.FailureSignals)-shown)
			break
		}
		if text := types.RenderTestFailureSignal(signal); text != "" {
			fmt.Fprintf(&b, "- failure_signal: %s\n", limitWriteControllerText(text, 700))
			shown++
		}
	}
	shown = 0
	for _, tr := range h.FailingTests {
		if shown >= maxRows {
			fmt.Fprintf(&b, "- … (+%d more failing tests)\n", len(h.FailingTests)-shown)
			break
		}
		row := "- failing_test: " + tr.AssertionID
		if tr.Suite != "" {
			row += " (suite=" + tr.Suite + ")"
		}
		if detail := strings.TrimSpace(tr.FailureDetail); detail != "" {
			row += " — " + limitWriteControllerText(detail, 200)
		}
		b.WriteString(row + "\n")
		shown++
	}
	shown = 0
	for _, be := range h.BuildErrors {
		if shown >= maxRows {
			fmt.Fprintf(&b, "- … (+%d more build errors)\n", len(h.BuildErrors)-shown)
			break
		}
		loc := be.File
		if be.Line > 0 {
			loc = fmt.Sprintf("%s:%d", be.File, be.Line)
		}
		fmt.Fprintf(&b, "- build_error: %s — %s\n", loc, limitWriteControllerText(be.Message, 200))
		shown++
	}
	if h.FailureSummary != "" {
		fmt.Fprintf(&b, "- summary: %s\n", limitWriteControllerText(h.FailureSummary, 300))
	}
	if h.BlobRef != "" {
		fmt.Fprintf(&b, "- full runner output: %s (page with read_file offset/limit)\n", h.BlobRef)
	}
	for _, snap := range h.RepairSourceSnapshots {
		if strings.TrimSpace(snap.Path) == "" || strings.TrimSpace(snap.Snippet) == "" {
			continue
		}
		loc := snap.Path
		if snap.LineStart > 0 {
			if snap.LineEnd > snap.LineStart {
				loc = fmt.Sprintf("%s:%d-%d", snap.Path, snap.LineStart, snap.LineEnd)
			} else {
				loc = fmt.Sprintf("%s:%d", snap.Path, snap.LineStart)
			}
		}
		parts := []string{"loc=" + loc}
		if snap.ReasonCode != "" {
			parts = append(parts, "reason_code="+snap.ReasonCode)
		}
		if snap.OwnerSymbol != "" {
			parts = append(parts, "owner="+snap.OwnerSymbol)
		}
		if snap.AnchorSymbol != "" {
			parts = append(parts, "anchor="+snap.AnchorSymbol)
		}
		fmt.Fprintf(&b, "- current_source_snapshot: %s\n", strings.Join(parts, " "))
		fmt.Fprintf(&b, "  bytes:\n%s\n", indentPlannerHandoffPreview(snap.Snippet, "    "))
	}
	if h.DiffArtifactRef != "" {
		fmt.Fprintf(&b, "- previous attempt patch: %s\n", h.DiffArtifactRef)
		if h.DiffArtifactPath != "" {
			fmt.Fprintf(&b, "  read_file path: %s\n", h.DiffArtifactPath)
			if preview := readVerifyFailureArtifactPreview(h.DiffArtifactPath); preview != "" {
				fmt.Fprintf(&b, "  preview:\n%s\n", indentPlannerHandoffPreview(preview, "    "))
			}
		}
	}
	if h.SurfaceArtifactRef != "" {
		fmt.Fprintf(&b, "- test surface artifact: %s\n", h.SurfaceArtifactRef)
		if h.SurfaceArtifactPath != "" {
			fmt.Fprintf(&b, "  read_file path: %s\n", h.SurfaceArtifactPath)
			if preview := readVerifyFailureArtifactPreview(h.SurfaceArtifactPath); preview != "" {
				fmt.Fprintf(&b, "  preview:\n%s\n", indentPlannerHandoffPreview(preview, "    "))
			}
		}
	}
	if h.NextSurfaceCandidateID != "" {
		fmt.Fprintf(&b, "- unexecuted runnable test candidate: %s\n", h.NextSurfaceCandidateID)
	}
	return strings.TrimRight(b.String(), "\n")
}

func readVerifyFailureArtifactPreview(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	const maxBytes = 4096
	if len(data) > maxBytes {
		return types.CutPrefixRuneSafe(string(data), maxBytes) + "\n[truncated]"
	}
	return string(data)
}

func indentPlannerHandoffPreview(s, prefix string) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

// renderVerifyFailureContractRelevance renders the typed join between the
// failed rows and the failed plan's declared contract refs (§40.23), e.g.
// "- contract_relevance: status=available hits=c1(failed_verification_probe; probe:p1)".
func renderVerifyFailureContractRelevance(r *types.VerifyFailureContractRelevance) string {
	if r == nil || strings.TrimSpace(r.Status) == "" {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "- contract_relevance: status=%s", r.Status)
	if r.ReasonCode != "" {
		fmt.Fprintf(&b, " reason_code=%s", r.ReasonCode)
	}
	if len(r.Hits) > 0 {
		hits := make([]string, 0, len(r.Hits))
		for _, hit := range r.Hits {
			hits = append(hits, fmt.Sprintf("%s(%s; %s)", hit.ContractID, hit.Reason, strings.Join(hit.EvidenceRefs, ",")))
		}
		fmt.Fprintf(&b, " hits=%s", strings.Join(hits, " "))
	}
	b.WriteString("\n")
	return b.String()
}

// describeRetiredBehaviorContract words one tombstone for the model without
// internal carrier names: the reason, the failed attempt, and the evidence ids.
func describeRetiredBehaviorContract(t types.WriteBehaviorContractTombstone) string {
	var b strings.Builder
	switch t.Reason {
	case types.WriteBehaviorContractRetiredPlannerSupersession:
		b.WriteString("superseded by the repair plan")
	case types.WriteBehaviorContractRetiredFallbackGenerationRebase:
		b.WriteString("replaced by the current plan's acceptance_tests")
	case "":
		b.WriteString("retired by an earlier verification failure")
	default:
		b.WriteString("retired by failed verification evidence")
	}
	if t.Attempt > 0 || t.PlanID != "" {
		b.WriteString(" after verification attempt")
		if t.Attempt > 0 {
			fmt.Fprintf(&b, " %d", t.Attempt)
		}
		if t.PlanID != "" {
			fmt.Fprintf(&b, " of plan %s", t.PlanID)
		}
		b.WriteString(" failed")
		if t.FailureKind != "" {
			fmt.Fprintf(&b, " (%s)", t.FailureKind)
		}
	}
	if len(t.EvidenceRefs) > 0 {
		fmt.Fprintf(&b, "; evidence %s", strings.Join(t.EvidenceRefs, ", "))
	}
	return b.String()
}
