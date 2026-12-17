package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"

	promptctx "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

// This optional protocol does not change the assemble/render/append contract
// for other evaluators. resolve runs after the evaluator's dispatch reset, so
// the canonical schema filter and the one dynamic construction share state.
type budgetedInitialInstructionEvaluator interface {
	BuildInitialInstructionWithBudget(*types.AgentContext, *skill.Config, func() *finalizerPromptBudget) string
}

// These are local content-byte allocations, not provider token measurements.
// The soft ratio only sizes optional previews. Required facts may exceed that
// target. One eighth of the derived byte window is explicitly unallocated for
// density uncertainty only: no request, first or repair, may spend it, and it
// is NOT an invented output token limit. A repair request is held to the same
// allocation as the first request, so repair is planned inside the allocation
// (the Repair* fields below).
type finalizerPromptBudget struct {
	Policy                 types.FinalizerRequestBytePolicy `json:"policy"`
	WindowDerivedBytes     int                              `json:"window_derived_bytes"`
	SafetyReserveBytes     int                              `json:"safety_reserve_bytes"`
	OutputKnown            bool                             `json:"output_known"`
	OutputReserveBytes     *int                             `json:"output_reserve_bytes"`
	StaticBytes            int                              `json:"static_bytes"`
	SchemaBytes            int                              `json:"schema_bytes"`
	TailBytes              int                              `json:"tail_bytes"`
	RequestAllocationBytes int                              `json:"request_allocation_bytes"`
	OptionalTargetBytes    int                              `json:"optional_target_bytes"`
	DynamicAllocatedBytes  int                              `json:"dynamic_allocated_bytes"`
	DynamicPublishedBytes  int                              `json:"dynamic_published_bytes"`
	PreviewOmittedBytes    int                              `json:"preview_omitted_bytes"`
	PreviewOmittedGroups   int                              `json:"preview_omitted_dependency_groups"`
	// UnitsNotExecuted names every unit of the dynamic context the dispatch
	// did not build, with the reason; DynamicUnexecutedGroups is its length.
	// A request that reaches the adapter has none.
	DynamicUnexecutedGroups int                             `json:"dynamic_groups_not_executed"`
	UnitsNotExecuted        []dynamicContextUnitNotExecuted `json:"units_not_executed,omitempty"`
	EquivalentGroups        int                             `json:"equivalent_groups_compacted,omitempty"`
	EquivalentSavedBytes    int                             `json:"equivalent_bytes_saved,omitempty"`
	PairPageCount           int                             `json:"pair_page_count,omitempty"`
	PairPageSavedBytes      int                             `json:"pair_page_saved_bytes,omitempty"`
	NativeLedgerPlan        *finalizerNativeLedgerPlan      `json:"native_ledger_plan,omitempty"`
	// Planned repair frame, enforce policy only (all zero otherwise). The
	// envelope is what one repair round is planned to add. The dividend is the
	// exact static teaching a lane-matched repair request no longer carries;
	// zero when the teaching is not replaceable. The reserve is what optional
	// previews and expanded equivalent forms must additionally leave free.
	// The shortfall says by how much required units already sit inside the
	// reserve: operator accounting, never a reason to drop a required unit.
	RepairFrameEnvelopeBytes    int `json:"repair_frame_envelope_bytes"`
	RepairTeachingDividendBytes int `json:"repair_teaching_dividend_bytes"`
	RepairFrameReserveBytes     int `json:"repair_frame_reserve_bytes"`
	RepairFrameShortfallBytes   int `json:"repair_frame_shortfall_bytes"`
	// The sizing the allocation was computed from: the adapter's declared
	// window and, when OutputKnown, its output cap, both in tokens, and the
	// bytes one token is counted as. Read once per dispatch; the guard
	// enforces the allocation computed from this one reading.
	WindowTokens  int `json:"window_tokens"`
	OutputTokens  int `json:"output_tokens"`
	BytesPerToken int `json:"bytes_per_token"`
	// PlannedRequestBytes is what the plan expects the byte guard to measure
	// for the dispatch's first request: the static messages and the tails it
	// charged, the dynamic instruction in its message, and the tool schema of
	// the request it chose (PlannedSchemaBytes).
	// The guard's own figures are recorded at that guard, once, for the
	// first request only: GuardRequestBytes is what it measured,
	// GuardSchemaBytes the tool schema inside it, and PostPlanBytes the
	// difference to the plan (a message appended after planning, or a schema
	// that is not the one charged). All three are absent when the dispatch
	// stopped before its first request reached the guard.
	PlannedRequestBytes int  `json:"planned_request_bytes"`
	GuardRequestBytes   *int `json:"guard_request_bytes,omitempty"`
	GuardSchemaBytes    *int `json:"guard_schema_bytes,omitempty"`
	PostPlanBytes       *int `json:"post_plan_bytes,omitempty"`
	// ExpandedRequestBytes is the first request with every unit in its
	// expanded form. Units lists every unit of the dynamic context that
	// carries text or was not built, in the order they stand in it, and
	// BytesOutsideUnits what the dynamic instruction holds between them
	// (separators and the notes the builder writes itself): the units' bytes
	// and it add up to dynamic_published_bytes.
	ExpandedRequestBytes int                    `json:"expanded_request_bytes"`
	Units                []finalizerUnitAccount `json:"units,omitempty"`
	BytesOutsideUnits    int                    `json:"bytes_outside_units"`
	// WireBodyBytes is the length of the body the adapter marshals for the
	// first request, sized by the adapter's own marshal; absent when nothing
	// is marshalled (a refused request) or the adapter cannot size it.
	WireBodyBytes *int `json:"wire_body_bytes,omitempty"`
	// MinimalRequestBytes is the planned first request with every unit that
	// registered a shorter equivalent form in that form: the smallest form
	// the request has. HeadroomBytes is the allocation less that form, and
	// FloorBytes the share of the allocation the batch gate requires it to
	// leave free. All three are reporting only: no decision of the plan, the
	// guard or the repair ladder reads them.
	MinimalRequestBytes int `json:"minimal_request_bytes"`
	FloorBytes          int `json:"floor_bytes"`
	HeadroomBytes       int `json:"headroom_bytes"`
	minimalSavingBytes  int
	// PlannedSchemaBytes is the tool schema of the request the plan chose,
	// measured once its decisions are made, on the input the byte guard's
	// request is built from: where the dispatch's loop builds the first
	// request's tool schemas, after the dispatch has reset the running
	// tool-result buffer that still holds the previous dispatch's results
	// while the dynamic context is built. schema_bytes stays the schema the
	// allocation was computed with: before the decisions, on the input the
	// construction reads.
	PlannedSchemaBytes int `json:"planned_schema_bytes"`
	// plannedMessageBytes is the first request without its tool schema: the
	// static messages, the tails and the dynamic instruction's message.
	plannedMessageBytes int
	// Identity counts what the trace-file unit states and what the rows of
	// the committed units wrote in a compact spelling; nil when the dispatch
	// has no identity table.
	Identity                  *types.AnswerRequestIdentityReceipt `json:"identity,omitempty"`
	measureFirstRequestSchema func() int
	protectedDynamicBytes     int
	frameInterpretationSpare  int
	frameReadLimit            int
	frameReview               *frameEvidenceReview
}

// recordFirstRequestGuard keeps the byte guard's figures for the dispatch's
// first request on the receipt; the loop calls it for that request only.
func (p *finalizerPromptBudget) recordFirstRequestGuard(messages []llm.Message, tools []llm.ToolSchema) {
	if p == nil {
		return
	}
	guard, schema := llm.EstimateRequestBytes(messages, tools), llm.EstimateToolSchemasBytes(tools)
	post := guard - p.PlannedRequestBytes
	p.GuardRequestBytes, p.GuardSchemaBytes, p.PostPlanBytes = &guard, &schema, &post
}

// The dispatch's byte receipt is written twice to the operator log, each
// time once: the plan's receipt where the dispatch has built its dynamic
// context (the line sealed-log tooling reads before the first request's
// messages), and the receipt closed on the first request where that
// request's byte guard has measured it.
func (p *finalizerPromptBudget) writePlanReceipt() {
	receipt, _ := json.Marshal(p)
	logging.Debug("[diag finalizer] phase=prompt_byte_budget receipt=%s", receipt)
}

func (p *finalizerPromptBudget) writeFirstRequestReceipt() {
	if p == nil {
		return
	}
	receipt, _ := json.Marshal(p)
	logging.Debug("[diag finalizer] phase=first_request_receipt receipt=%s", receipt)
}

// planRepairFrame records the repair plan of one dispatch before its dynamic
// instruction is built. Byte lengths only; nil-safe for an unknown window.
func (p *finalizerPromptBudget) planRepairFrame(teaching *finalizerRepairTeaching) {
	if p == nil || p.Policy != types.FinalizerRequestByteEnforce {
		return
	}
	p.RepairFrameEnvelopeBytes, p.RepairTeachingDividendBytes = p.WindowDerivedBytes/8, 0
	if teaching != nil && teaching.patchSystem != "" {
		draft := teaching.draftSystem
		if teaching.frameDraft != "" {
			draft = teaching.frameDraft
		}
		p.RepairTeachingDividendBytes = max(0, len(draft)-len(teaching.patchSystem))
	}
	p.RepairFrameReserveBytes = max(0, p.RepairFrameEnvelopeBytes-p.RepairTeachingDividendBytes)
}

// Operator-only accounting for two closed alternatives. These contain no
// source identities, facts or credentials and convey no evidence authority.
type finalizerNativeLedgerPlan struct {
	WithInventoryBytes    int  `json:"with_inventory_bytes"`
	WithoutInventoryBytes int  `json:"without_inventory_bytes"`
	InventoryPublished    bool `json:"inventory_published"`
	PublishedLedgerBytes  int  `json:"published_ledger_bytes"`
	// The trace-file unit each plan needs, charged to it beside its ledger
	// bytes; zero without an identity table.
	WithInventoryStatementBytes    int `json:"with_inventory_statement_bytes,omitempty"`
	WithoutInventoryStatementBytes int `json:"without_inventory_statement_bytes,omitempty"`
}

// Unresolved custom callers retain their advisory behavior. Production
// callers already use ResolvedAgentSettings, whose default is enforcement.
// Both modes share the same complete-unit planner and truthful receipt.
func finalizerRequestBytePolicy(settings types.AgentSettings) types.FinalizerRequestBytePolicy {
	if settings.FinalizerRequestBytePolicy == "" || settings.FinalizerRequestBytePolicy == types.FinalizerRequestByteLegacyAdvisory {
		return types.FinalizerRequestByteLegacyAdvisory
	}
	return types.FinalizerRequestByteEnforce
}

// firstRequestToolSchemas builds the tool schemas a first request of the
// dispatch carries as it stands now: the agent's schemas, filtered by the
// evaluator and the explore budget, compacted for the wire, as the loop builds
// them per request.
func (b *BaseAgent) firstRequestToolSchemas(ctx *types.AgentContext, sk *skill.Config) (base, effective []llm.ToolSchema) {
	base = b.buildToolSchemas(sk, ctx)
	effective = base
	if filter, ok := b.eval.(ToolSchemaFilter); ok {
		effective = filter.FilterToolSchemas(ctx, effective)
	}
	effective, _ = filterExploreToolSchemasByBudget(ctx, effective)
	return base, requestToolSchemas(ctx, effective)
}

func (b *BaseAgent) initialFinalizerBudget(ctx *types.AgentContext, sk *skill.Config, messages []llm.Message, teaching *finalizerRepairTeaching) *finalizerPromptBudget {
	base, effective := b.firstRequestToolSchemas(ctx, sk)
	// A relationship or overview needs no ranking board. Limit this shorter
	// teaching to the actual draft tool and retain full history for repairs.
	if rm := requestModelFromContext(ctx); teaching != nil && frameAnalysisRequest(rm) && !ctx.Mode.IsWrite() {
		reason := "selected"
		switch {
		case teaching.draftSystem == "":
			reason = "custom_teaching"
		case len(effective) != 1 || effective[0].Name != "emit_answer_document":
			reason = "tool_set"
		case !rm.ExternalObservationPolicy.ExcludesCurrentSource() && !runtimeObservationOnlyForAnswerDoc(ctx):
			reason = "source_scope"
		default:
			short := promptctx.AnswerDocumentTraceDraftSystemTeaching(teaching.initialContext, sk)
			if short != "" {
				short = b.appendMCPExternalGuidance([]llm.Message{{Role: "system", Content: short}}, ctx)[0].Content
			}
			if short == "" || len(short) >= len(teaching.draftSystem) {
				reason = "no_saving"
			} else {
				teaching.frameDraft = short
				messages = teaching.projectFrameDraft(messages, effective)
			}
		}
		logging.Debug("[diag finalizer] phase=frame_draft_teaching reason=%s original_bytes=%d selected_bytes=%d", reason, len(teaching.draftSystem), len(teaching.frameDraft))
	}
	var tails []llm.Message
	var surface toolSurfaceTransition
	if message, ok := surface.message(ctx, base, effective); ok {
		tails = append(tails, message)
	}
	if ctx != nil {
		_, request := types.SplitConversation(ctx.Objective)
		if nudge := promptctx.ReasoningLanguageTailNudge(ctx.Language, request); nudge != "" {
			tails = append(tails, llm.Message{Role: "user", Content: nudge})
		}
	}
	budget := b.finalizerBudget(messages, effective, tails)
	if budget == nil {
		return nil
	}
	rounds := b.deps.MaxIterations
	if ctx.MaxIterOverride > 0 {
		rounds = ctx.MaxIterOverride
	}
	if rounds > 1 && ctx.EmitStageRetryAttempt == 0 && len(effective) == 1 && effective[0].Name == "emit_answer_document" {
		budget.frameReadLimit = b.toolHistoryBudget()
	}
	// The answer schema is compiled from decisions the plan makes while it
	// builds the dynamic context (whether the request lists the event tables'
	// row IDs). The schema charged above is the one before those decisions;
	// the plan measures the schema of the request it chose once they are made,
	// where the loop builds it (closeFirstRequest).
	budget.measureFirstRequestSchema = func() int {
		_, effective := b.firstRequestToolSchemas(ctx, sk)
		return llm.EstimateToolSchemasBytes(effective)
	}
	return budget
}

func (b *BaseAgent) finalizerBudget(messages []llm.Message, tools []llm.ToolSchema, tails []llm.Message) *finalizerPromptBudget {
	p := measureContextRequestPressure(b.deps.LLM, messages, tools)
	if p.WindowBytes <= 0 {
		return nil
	}
	budget := &finalizerPromptBudget{Policy: finalizerRequestBytePolicy(b.deps.AgentSettings), WindowDerivedBytes: p.WindowBytes, SafetyReserveBytes: p.WindowBytes / 8,
		OutputKnown: p.OutputKnown, StaticBytes: p.MessageBytes, SchemaBytes: p.ToolBytes, TailBytes: llm.EstimateMessagesBytes(tails),
		WindowTokens: p.WindowTokens, OutputTokens: p.OutputTokens, BytesPerToken: types.BytesPerToken}
	budget.RequestAllocationBytes = p.WindowBytes - budget.SafetyReserveBytes
	if p.OutputKnown {
		reserve := int(^uint(0) >> 1)
		if p.OutputTokens <= reserve/types.BytesPerToken {
			reserve = p.OutputTokens * types.BytesPerToken
		}
		budget.OutputReserveBytes = &reserve
		budget.RequestAllocationBytes = max(0, budget.RequestAllocationBytes-min(reserve, budget.RequestAllocationBytes))
	}
	soft := b.deps.AgentSettings.ContextPressureSoftRatio
	if soft <= 0 || soft >= 1 {
		soft = .7
	}
	budget.OptionalTargetBytes = min(budget.RequestAllocationBytes, int(float64(p.WindowBytes)*soft))
	fixed := budget.StaticBytes + budget.SchemaBytes + budget.TailBytes + len("user")
	budget.DynamicAllocatedBytes = max(0, budget.RequestAllocationBytes-fixed)
	return budget
}

// Optional previews also leave the planned repair reserve free. The reserve
// never applies to required units or to the dispatch guard.
func (p *finalizerPromptBudget) optionalFits(nativeBytes int) bool {
	if p == nil {
		return true
	}
	target := min(p.OptionalTargetBytes, p.RequestAllocationBytes-p.RepairFrameReserveBytes)
	return nativeBytes <= target-p.StaticBytes-p.SchemaBytes-p.TailBytes-len("user")-p.protectedDynamicBytes
}

func (p *finalizerPromptBudget) requiredFits(nativeBytes int) bool {
	return p == nil || nativeBytes <= p.RequestAllocationBytes-p.StaticBytes-p.SchemaBytes-p.TailBytes-len("user")-p.protectedDynamicBytes
}

// AnswerContextByteBudgetError describes a local content-byte policy, not an
// exact tokenizer result or a provider capacity assertion. Structured callers
// can inspect its values without depending on prompt-facing error vocabulary.
type AnswerContextByteBudgetError struct {
	ActualBytes    int
	AllocatedBytes int
	FrameGroups    *FrameGroupAssessment
	// RequestsSent counts the requests the dispatch had already sent to the
	// model when this one was refused. Zero means the refused request was the
	// dispatch's first and nothing of the dispatch reached the model. The
	// error text does not carry it.
	RequestsSent int
}

func (e *AnswerContextByteBudgetError) Error() string {
	return fmt.Sprintf("answer context exceeds its content-byte allocation: messages and tool schemas=%d bytes; allocation=%d bytes; complete required units retained, no request sent. This local byte policy is not an exact provider token limit", e.ActualBytes, e.AllocatedBytes)
}

func (e *answerDocumentEvaluator) finalizerRequestByteError(ctx *types.AgentContext, messages []llm.Message, tools []llm.ToolSchema) error {
	if e == nil || e.promptBudget == nil || e.requestBytePolicy != types.FinalizerRequestByteEnforce || ctx == nil || e.mu != ctx.Mutable || ctx.Stage != types.StageFinalize {
		return nil
	}
	actual := llm.EstimateRequestBytes(messages, tools)
	if actual <= e.promptBudget.RequestAllocationBytes {
		return nil
	}
	return &AnswerContextByteBudgetError{ActualBytes: actual, AllocatedBytes: e.promptBudget.RequestAllocationBytes}
}

// finalizerRepairTeaching retains the representations of the canonical
// system message and the attempt history of one dispatch. patchSystem is
// empty when the teaching is not replaceable (a custom skill or assembler);
// the history still serves that dispatch. followUpSystem renders the
// accepted-answer follow-up representation for the patch operations the
// follow-up request publishes (empty = the whole surface); it is set only
// beside a patchSystem and returns "" for a rendering that would exceed it.
// Every projection is request-only: the durable history, each submitted tool
// call, validation feedback and evidence stay intact.
type finalizerRepairTeaching struct {
	draftSystem    string
	frameDraft     string
	patchSystem    string
	followUpSystem func(operations []string) string
	initialContext *types.PromptContext
	promptSkill    *skill.Config
	history        finalizerRepairHistory
}

func (t *finalizerRepairTeaching) projectFrameDraft(messages []llm.Message, tools []llm.ToolSchema) []llm.Message {
	if t.frameDraft == "" || len(tools) != 1 || tools[0].Name != "emit_answer_document" ||
		messages[0].Role != "system" || messages[0].Content != t.draftSystem {
		return messages
	}
	out := append([]llm.Message(nil), messages...)
	out[0].Content = t.frameDraft
	return out
}

// project applies the repair ladder to one request. A request that fits is
// returned untouched. Each rung runs only when the request is still over the
// unchanged allocation after the rung before it:
//
//  1. lane-matched static teaching (patch-only lane, canonical teaching): the
//     repair representation for a necessary repair, the follow-up one for the
//     optional follow-up after an accepted answer;
//  2. the staged-draft checkpoint, where the latest call proves it (necessary
//     repair only: an accepted answer has no staged draft);
//  3. the free text that accompanied superseded answer attempts and calls to
//     an answer tool the request did not offer;
//  4. the free text that accompanied the latest answer attempt.
//
// Rungs 3 and 4 apply in every lane and keep every submitted call with its
// arguments, its paired result and every correction. They give up the content
// channel only: reasoning a provider returned on its own channel stays with
// its tool call, so the request size still grows with that channel. What is
// still over the allocation can compact optional first-draft context before
// the dispatch guard. With an accepted answer, only the follow-up is projected
// (HMC §377 D1); the accepted answer itself stays intact.
func (t *finalizerRepairTeaching) project(ctx *types.AgentContext, eval Evaluator, messages []llm.Message, tools []llm.ToolSchema) []llm.Message {
	e, ok := eval.(*answerDocumentEvaluator)
	if !ok || e == nil || ctx == nil || ctx.Mutable == nil || len(messages) == 0 {
		return messages
	}
	messages = t.projectFrameDraft(messages, tools)
	err, over := e.finalizerRequestByteError(ctx, messages, tools).(*AnswerContextByteBudgetError)
	followUp := e.keepAcceptedAnswerUnderPressure(ctx)
	if !over || (ctx.Mutable.AnswerDocumentV2() != nil && !followUp) {
		return messages
	}
	out := messages
	lane, phase := "", "repair_prompt_budget"
	switch {
	case followUp:
		// HMC377 F5: the teaching of the operations this request publishes,
		// the same set the projection applied and the receipt records.
		phase = "follow_up_prompt_budget"
		if t.followUpSystem != nil {
			lane = t.followUpSystem(e.followUpPublishedOperations)
		}
	case (e.preferPatchNext || e.emitFullDocFailStreak >= 2) && !e.forceFullEmitNext:
		lane = t.patchSystem
	}
	if lane != "" && len(tools) == 1 && tools[0].Name == answerDocumentPatchToolName &&
		messages[0].Role == "system" && messages[0].Content == t.draftSystem {
		out = append([]llm.Message(nil), messages...)
		out[0].Content = lane
		logging.Debug("[diag finalizer] phase=%s draft_request_bytes=%d repair_request_bytes=%d allocation_bytes=%d replaced_system_bytes=%d",
			phase, err.ActualBytes, llm.EstimateRequestBytes(out, tools), err.AllocatedBytes, len(t.draftSystem)-len(lane))
		if e.finalizerRequestByteError(ctx, out, tools) == nil {
			return out
		}
		if checkpoint := t.history.project(ctx.Mutable, out); checkpoint != nil {
			before, after := llm.EstimateRequestBytes(out, tools), llm.EstimateRequestBytes(checkpoint, tools)
			if after < before {
				logging.Debug("[diag finalizer] phase=repair_generation_budget previous_bytes=%d current_bytes=%d allocation_bytes=%d", before, after, err.AllocatedBytes)
				out = checkpoint
			}
		}
	}
	for _, latest := range []bool{false, true} {
		if e.finalizerRequestByteError(ctx, out, tools) == nil {
			return out
		}
		if projected, removed := t.history.projectFreeText(out, latest); projected != nil {
			logging.Debug("[diag finalizer] phase=repair_free_text_budget previous_bytes=%d current_bytes=%d allocation_bytes=%d free_text_bytes=%d latest_attempt=%t",
				llm.EstimateRequestBytes(out, tools), llm.EstimateRequestBytes(projected, tools), err.AllocatedBytes, removed, latest)
			out = projected
		}
	}
	out = t.compactInitialContext(ctx, e, out, tools)
	if e.finalizerRequestByteError(ctx, out, tools) != nil && ctx.TraceRootCauseBoard != "" &&
		len(tools) == 1 && tools[0].Name == "emit_answer_document" &&
		out[0].Role == "system" && out[0].Content == t.draftSystem &&
		(answerDocRequestModel(ctx).ExternalObservationPolicy.ExcludesCurrentSource() || runtimeObservationOnlyForAnswerDoc(ctx)) {
		if compact := promptctx.AnswerDocumentTraceDraftSystemTeaching(t.initialContext, t.promptSkill); compact != "" && len(compact) < len(t.draftSystem) {
			before := llm.EstimateRequestBytes(out, tools)
			out = append([]llm.Message(nil), out...)
			out[0].Content = compact
			logging.Debug("[diag finalizer] phase=trace_draft_teaching_compaction previous_bytes=%d current_bytes=%d allocation_bytes=%d",
				before, llm.EstimateRequestBytes(out, tools), err.AllocatedBytes)
		}
	}
	return out
}

// Work from builder-owned sections, so a heading supplied by the user or an
// artifact cannot become a deletion boundary. The request, answer contract,
// evidence pool, runtime decision inputs and source-bound qualifiers stand.
func (t *finalizerRepairTeaching) compactInitialContext(ctx *types.AgentContext, e *answerDocumentEvaluator, messages []llm.Message, tools []llm.ToolSchema) []llm.Message {
	if t.initialContext == nil || ctx.Mutable.AnswerDocumentV2() != nil {
		return messages
	}
	err, over := e.finalizerRequestByteError(ctx, messages, tools).(*AnswerContextByteBudgetError)
	if !over {
		return messages
	}
	pc := *t.initialContext
	userIndex := 0
	if len(pc.SystemSections) > 0 {
		userIndex = 1
	}
	// The canonical renderer installs these sections as the first user
	// message. Later user messages carry the dynamic instruction and tails.
	if len(pc.UserSections) == 0 || userIndex >= len(messages) || messages[userIndex].Role != "user" {
		return messages
	}
	priority := []string{promptctx.SectionUnverifiedLeads, promptctx.SectionUnverifiedAnalyzer,
		promptctx.SectionAnalyzerPrescan, promptctx.SectionSubjectMatchSummary, promptctx.SectionRelevantFiles,
		promptctx.SectionRelationDossier}
	if ctx.TraceRootCauseBoard != "" && (answerDocRequestModel(ctx).ExternalObservationPolicy.ExcludesCurrentSource() || runtimeObservationOnlyForAnswerDoc(ctx)) {
		// The scoped Trace board, accepted closure/ledger and user question
		// are retained. Earlier prose reports and general fact dumps are
		// supplementary for this artifact-only diagnosis.
		priority = append(priority, promptctx.SectionKnownFacts, promptctx.SectionPriorStageFindings)
	}
	limit := len(messages[userIndex].Content) - (err.ActualBytes - err.AllocatedBytes)
	sections := append([]types.PromptSection(nil), pc.UserSections...)
	pc.SystemSections = nil
	bytes := -len("\n\n")
	for _, s := range sections {
		bytes += len("## ") + len(s.Title) + len("\n") + len(s.Content) + len("\n\n")
	}
	var omitted []string
	for _, title := range priority {
		if bytes <= limit || len(sections) <= 1 {
			break
		}
		for i, s := range sections {
			if s.Title == title {
				sections = append(sections[:i], sections[i+1:]...)
				bytes -= len("## ") + len(s.Title) + len("\n") + len(s.Content) + len("\n\n")
				omitted = append(omitted, title)
				break
			}
		}
	}
	if len(omitted) == 0 || bytes >= len(messages[userIndex].Content) {
		return messages
	}
	pc.UserSections = sections
	out := append([]llm.Message(nil), messages...)
	out[userIndex].Content = promptctx.ToMessages(&pc)[0].Content
	logging.Debug("[diag finalizer] phase=initial_context_compaction previous_bytes=%d current_bytes=%d allocation_bytes=%d omitted_sections=%q",
		err.ActualBytes, llm.EstimateRequestBytes(out, tools), err.AllocatedBytes, omitted)
	return out
}

type answerDocDeferredSection struct {
	offset int
	unit   dynamicContextUnit
	render func() string
	// kept is the section's position among the units kept for a request
	// observer, -1 when none are kept.
	kept int
}

type finalizerTextProjection struct {
	expanded string
	compact  string
}

// These are builder-owned byte ranges, never matches in source, user or
// model prose. Replacement is permitted only by the producer of the section.
type finalizerEquivalentSection struct {
	start, end int
	compact    string
	// unit is the section's position among the units kept for a request
	// observer, -1 when none are kept.
	unit int
}

func (s finalizerEquivalentSection) savings() int { return s.end - s.start - len(s.compact) }

func compactEquivalentFinalizerSections(full string, sections []finalizerEquivalentSection, limit int) (string, int, int) {
	out, selected, saved := selectEquivalentFinalizerSections(full, sections, limit)
	count := 0
	for _, taken := range selected {
		if taken {
			count++
		}
	}
	return out, count, saved
}

// selectEquivalentFinalizerSections is compactEquivalentFinalizerSections
// with the choice itself: selected[i] says whether sections[i] is carried in
// its compact form. selected is nil when nothing had to be compacted.
func selectEquivalentFinalizerSections(full string, sections []finalizerEquivalentSection, limit int) (string, []bool, int) {
	if len(full) <= limit || len(sections) == 0 {
		return full, nil, 0
	}
	order := make([]int, len(sections))
	for i := range order {
		order[i] = i
	}
	// Prefer replacing fewer sections; ties keep their assembly order.
	sort.SliceStable(order, func(i, j int) bool { return sections[order[i]].savings() > sections[order[j]].savings() })
	selected := make([]bool, len(sections))
	saved := 0
	for _, i := range order {
		selected[i] = true
		saved += sections[i].savings()
		if len(full)-saved <= limit {
			break
		}
	}
	var out strings.Builder
	out.Grow(len(full) - saved)
	pos := 0
	for i, s := range sections {
		if selected[i] {
			out.WriteString(full[pos:s.start])
			out.WriteString(s.compact)
			pos = s.end
		}
	}
	out.WriteString(full[pos:])
	// If even the equivalent minimum cannot fit, the unchanged dispatch
	// guard still refuses it. No required unit is dropped to force a fit.
	return out.String(), selected, saved
}

// finishBudgeted completes the whole-request plan of one dispatch. The first
// pass has rendered every first-pass unit in its expanded form (phase 1) and
// positioned the second-pass units. What remains runs in the plan's order:
//
//   - the second-pass units are rendered once each, in registration order,
//     however long the first pass took; the observation ledger decides its
//     optional event preview inside its own rendering, where every byte
//     before it is known (phase 3, for the one optional unit there is), and a
//     unit rendered after it reads only the receipt the ledger committed;
//   - the trace-file unit (phase 4), the one unit that states each trace
//     file and query record once, assembled from the uses of the units the
//     request carries and placed after the head note (stateIdentities); the
//     ledger computed it per alternative when it decided its preview;
//   - forms (phase 5): with every byte known, units that registered an
//     equivalent shorter form use it for frames, or when the dynamic text
//     exceeds its share less the repair reserve, largest saving first.
//
// The account of the dynamic context closes here; the account of the first
// request closes where the dispatch's loop builds that request's tool
// schemas (closeFirstRequest). Only a cancelled dispatch leaves a unit out;
// it is then named on the receipt and nothing is sent. Offsets are builder
// positions, never markers scanned from prose.
func (t *answerDocDynamicTrace) finishBudgeted(base string) string {
	if t == nil || t.promptBudget == nil {
		return base
	}
	expanded, relocated := t.renderSecondPass(base)
	expanded, relocated = t.stateIdentities(expanded, relocated)
	instruction := t.chooseForms(expanded, relocated)
	t.closePlan(instruction)
	t.freezeIdentities()
	return instruction
}

// renderSecondPass renders the second-pass units where the first pass
// positioned them and returns the dynamic text with every unit in its
// expanded form, with the equivalent sections moved to their positions in it.
func (t *answerDocDynamicTrace) renderSecondPass(base string) (string, []finalizerEquivalentSection) {
	p := t.promptBudget
	// Keep the existing conservative allowance for the already bounded
	// narrative and boundary notes. Actual bytes are rechecked before Chat;
	// operator accounting itself is not model context.
	p.protectedDynamicBytes = len(base) + 8*1024
	var out strings.Builder
	pos := 0
	var relocated []finalizerEquivalentSection
	nextEquivalent := 0
	copyBase := func(end int) {
		shift := out.Len() - pos
		for nextEquivalent < len(t.equivalent) && t.equivalent[nextEquivalent].end <= end {
			section := t.equivalent[nextEquivalent]
			section.start += shift
			section.end += shift
			relocated = append(relocated, section)
			nextEquivalent++
		}
		out.WriteString(base[pos:end])
		pos = end
	}
	t.deferredPass = true
	for _, section := range t.deferred {
		copyBase(section.offset)
		if t.cancelled(section.unit) {
			t.notExecuted = append(t.notExecuted, section.unit)
			continue
		}
		stop := t.startSection(string(section.unit.ID))
		if section.unit.ID == dynamicUnitInvestigationNarrativeHandoff.ID {
			// Spend only unused soft allocation after the ledger, base text,
			// narrative/boundary allowance and repair reserve are protected.
			target := min(p.DynamicAllocatedBytes-p.RepairFrameReserveBytes, p.OptionalTargetBytes-(p.RequestAllocationBytes-p.DynamicAllocatedBytes))
			p.frameInterpretationSpare = max(0, target-p.protectedDynamicBytes-(out.Len()-pos))
		}
		text := t.render(section.render)
		stop()
		appendAnswerDocDynamicSectionOutput(&out, text)
		out.WriteString("\n\n")
		if section.kept >= 0 {
			t.units[section.kept].Text, t.units[section.kept].NotBuilt = text, false
		}
	}
	copyBase(len(base))
	return out.String(), relocated
}

// chooseForms is phase 5. Local resource-policy numbers belong to this
// dispatch and diagnostics, not answer evidence. Native omissions,
// completeness and navigation are still rendered by their actual fact
// groups, with no operational duplicate. Equivalent compact forms are
// lossless, so they also yield to the planned repair reserve; what required
// units still occupy of it is only recorded.
func (t *answerDocDynamicTrace) chooseForms(expanded string, relocated []finalizerEquivalentSection) string {
	p := t.promptBudget
	planned := p.DynamicAllocatedBytes - p.RepairFrameReserveBytes
	// Frame candidates often share the same window and scope note. Use
	// every registered lossless reference even when the expanded copy fits.
	target := planned
	if len(relocated) > 0 && frameAnalysisRequest(requestModelFromContext(t.ctx)) {
		target = 0
	}
	instruction, compacted, saved := selectEquivalentFinalizerSections(expanded, relocated, target)
	p.EquivalentSavedBytes, p.EquivalentGroups, p.minimalSavingBytes = saved, 0, 0
	for i, section := range relocated {
		if taken := i < len(compacted) && compacted[i]; !taken {
			// The request carries this unit expanded; its registered shorter
			// form is what the request's smallest form would carry.
			p.minimalSavingBytes += section.savings()
			if section.unit >= 0 {
				t.units[section.unit].Shorter = section.compact
			}
			continue
		}
		p.EquivalentGroups++
		if section.unit >= 0 {
			t.units[section.unit].Expanded, t.units[section.unit].Text = t.units[section.unit].Text, section.compact
		}
	}
	p.RepairFrameShortfallBytes = min(p.RepairFrameReserveBytes, max(0, len(instruction)-planned))
	return instruction
}

// closePlan writes the plan's account of the dynamic context onto the
// receipt. The account of the first request itself follows from the tool
// schema that request carries, which the plan measures where the dispatch's
// loop builds it (closeFirstRequest).
func (t *answerDocDynamicTrace) closePlan(instruction string) {
	p := t.promptBudget
	p.DynamicPublishedBytes = len(instruction)
	p.UnitsNotExecuted = t.unitsNotExecuted()
	p.DynamicUnexecutedGroups = len(p.UnitsNotExecuted)
	// The first request is the static messages, the dynamic instruction in a
	// user message of its own when there is one, the tails and the schema of
	// the request the plan chose.
	p.plannedMessageBytes = p.StaticBytes + p.TailBytes
	if instruction != "" {
		p.plannedMessageBytes += len("user") + len(instruction)
	}
	p.FloorBytes = finalizerRequestFloorBytes(p.RequestAllocationBytes)
	p.Units, p.BytesOutsideUnits = finalizerUnitAccounts(t.units), len(instruction)
	for _, unit := range p.Units {
		p.BytesOutsideUnits -= unit.Bytes
	}
}

// closeFirstRequest completes the plan's account of the first request and
// writes the plan's receipt. The dispatch calls it once, after its dynamic
// context is built: where its loop builds the first request's tool schemas,
// after the reset of the running tool-result buffer, so the schema the plan
// measures is built from the input the byte guard's request is built from.
// A dispatch withdrawn while it built its dynamic context never reaches its
// loop; it closes its plan where it stopped.
func (p *finalizerPromptBudget) closeFirstRequest() {
	if p == nil {
		return
	}
	size := p.SchemaBytes
	if p.measureFirstRequestSchema != nil {
		size = p.measureFirstRequestSchema()
	}
	p.closeFirstRequestWithSchema(size)
}

func (p *finalizerPromptBudget) closeFirstRequestWithSchema(size int) {
	p.PlannedSchemaBytes = size
	p.PlannedRequestBytes = p.plannedMessageBytes + p.PlannedSchemaBytes
	// Every unit in its expanded form: the request without the forms phase 5
	// chose.
	p.ExpandedRequestBytes = p.PlannedRequestBytes + p.EquivalentSavedBytes + p.PairPageSavedBytes
	// Every unit in its smallest registered form, and the floor the batch
	// gate holds that form to: reporting only, the plan's target is still
	// the allocation less the planned repair reserve.
	p.MinimalRequestBytes = p.PlannedRequestBytes - p.minimalSavingBytes
	p.HeadroomBytes = p.RequestAllocationBytes - p.MinimalRequestBytes
	p.writePlanReceipt()
}

// finalizerRequestFloorBytes is the free share of an allocation the batch gate
// requires of a first request in its smallest registered form (R-378-7 §1):
// 3 % of the allocation, rounded up, and never less than 16 KiB, which takes
// over below an allocation of about 546 KB. It is a gate criterion stated on
// the receipt for the operator: never a runtime input, never a reason to
// refuse a request.
func finalizerRequestFloorBytes(allocation int) int {
	const permille, absolute = 30, 16 * 1024
	return max((max(allocation, 0)*permille+999)/1000, absolute)
}

// finalizerUnitAccount is one unit of the dynamic context on the receipt: its
// registered id, its class, the form the request carries it in and its bytes
// there, and its expanded bytes when it is carried in a shorter form. Every
// registered unit is required; the one optional unit, the native event
// preview, is decided inside the observation ledger and is accounted for by
// the ledger's plan (native_ledger_plan, preview_omitted_*).
type finalizerUnitAccount struct {
	Unit          dynamicContextUnitID `json:"unit"`
	Class         string               `json:"class"`
	Form          string               `json:"form"`
	Bytes         int                  `json:"bytes"`
	ExpandedBytes int                  `json:"expanded_bytes,omitempty"`
}

const (
	finalizerUnitClassRequired = "required"
	finalizerUnitFormExpanded  = "expanded"
	finalizerUnitFormShorter   = "shorter"
	finalizerUnitFormNotBuilt  = "not_built"
)

// finalizerUnitAccounts lists, in the order they stand in the dynamic
// context, the units that carry text and the units that were not built.
func finalizerUnitAccounts(units []DynamicContextUnit) []finalizerUnitAccount {
	var out []finalizerUnitAccount
	for _, unit := range units {
		account := finalizerUnitAccount{Unit: dynamicContextUnitID(unit.Unit), Class: finalizerUnitClassRequired, Form: finalizerUnitFormExpanded, Bytes: len(unit.Text)}
		switch {
		case unit.NotBuilt:
			account.Form = finalizerUnitFormNotBuilt
		case unit.Paged:
			account.Form, account.ExpandedBytes = "paged", len(unit.Expanded)
		case unit.Expanded != "":
			account.Form, account.ExpandedBytes = finalizerUnitFormShorter, len(unit.Expanded)
		case unit.Text == "":
			continue
		}
		out = append(out, account)
	}
	return out
}

// Optional native dependencies are committed together. A rejected candidate
// cannot populate the receipt later used to suppress another fact or claim
// that an independent investigation's native references were fully shown.
func cloneNativePresentationReceipt(p *answerDocNativePresentationReceipt) *answerDocNativePresentationReceipt {
	c := *p
	c.measurementViews = maps.Clone(p.measurementViews)
	c.measurementViewDetails = maps.Clone(p.measurementViewDetails)
	c.queries = maps.Clone(p.queries)
	c.records = maps.Clone(p.records)
	c.eventMembers = maps.Clone(p.eventMembers)
	c.samplingSelections = maps.Clone(p.samplingSelections)
	c.samplingAggregates = maps.Clone(p.samplingAggregates)
	c.samplingIdentities = maps.Clone(p.samplingIdentities)
	c.nativeSources = maps.Clone(p.nativeSources)
	c.samplingTableIdentities = maps.Clone(p.samplingTableIdentities)
	c.samplingCohortIDs = maps.Clone(p.samplingCohortIDs)
	for key, value := range c.samplingCohortIDs {
		c.samplingCohortIDs[key] = maps.Clone(value)
	}
	c.businessAnnotations = append([]types.NativeBusinessDiagramAnnotation(nil), p.businessAnnotations...)
	c.eventSelectorRows = maps.Clone(p.eventSelectorRows)
	return &c
}

type answerDocNativeDeferredGroups struct {
	singleFrame                                      bool
	inventory, measurements, business, genericOffset int
	destination, inventoryPublication                *answerDocNativePresentationReceipt
	inventoryText                                    string
	publishedMetadata                                map[string]bool
	generic                                          []answerDocObservationRecordPlan
	// identity is the request's identity table; inventoryUses is what the
	// planned preview used of it, committed only when the preview is
	// published.
	identity      *types.AnswerRequestIdentity
	inventoryUses types.AnswerRequestIdentityUses
}

func (g *answerDocNativeDeferredGroups) finish(base string, ctx *types.AgentContext, ledger, principal types.ObservationLedger, p *answerDocNativePresentationReceipt) string {
	// Inventory was planned first on its own receipt. These protected groups
	// keep their existing order/budgets and are also constructed only once.
	// The measurement tables unit owns two forms: one for a request that
	// lists the event tables' selector row IDs (only the event preview lists
	// them) and one for a request that does not. Each closed alternative
	// below carries its own form.
	var measurements answerDocMeasurementChoiceForms
	if ctx.AnalysisIR != nil {
		// The two forms differ only in the selector teaching: they name the
		// same identities, and one of them is always written, so what they
		// use goes to this unit's own record, as the business accounts' does.
		measurements = renderAnswerDocRuntimeMeasurementChoiceForms(ctx, p)
	}
	business := renderAnswerDocScopedBusinessTreeFacts(ctx, ledger, principal, p)
	generic := g.planGeneric(principal, p)
	generic.identity = g.identity
	footer := ""
	if p.navigationOmitted > 0 {
		footer = fmt.Sprintf("- Native presentation reference records omitted=%d by the separate whole-record navigation budget; original references remain in the audit ledger. Omitted navigation is not missing evidence, zero results or complete presentation.\n", p.navigationOmitted)
	}
	inventory := g.inventoryText
	var navigation string
	var navigationUses types.AnswerRequestIdentityUses
	if inventory != "" {
		navigationUses = g.identity.Record(func() { navigation = renderAnswerDocBudgetedInventoryNavigation(ctx, ledger, principal) })
	}
	// Each closed alternative carries the trace-file unit it needs (phase 4
	// computed per alternative): the identities every unit committed so far,
	// those this unit wrote outside its alternatives, and the alternative's
	// own.
	statementBytes := func(alternative ...types.AnswerRequestIdentityUses) int {
		if g.identity == nil {
			return 0
		}
		return len(g.identity.Statement(types.MergeAnswerRequestIdentityUses(append([]types.AnswerRequestIdentityUses{g.identity.Committed(), g.identity.Pending()}, alternative...)...)))
	}
	protectedBytes := len(base) + len(business) + len(footer)
	fullBytes := protectedBytes + len(measurements.listed) + generic.bytes(true) + len(inventory)
	fullStatement := statementBytes(generic.uses(true), g.inventoryUses)
	withInventory := inventory != "" && p.promptBudget.optionalFits(fullBytes+fullStatement)
	if inventory != "" {
		omittedBytes := protectedBytes + len(measurements.notListed) + generic.bytes(false) + len(navigation)
		omittedStatement := statementBytes(generic.uses(false), navigationUses)
		// Omitting a preview can cost MORE when it also removes the complete
		// source dictionary. Compare the two closed ledger plans, not an alias-
		// bearing body with a missing dictionary. Soft is only a preference;
		// the fixed outer reservation and final whole-request guard
		// still apply before this byte-saving complete plan may be sent. Each
		// plan is charged the trace-file unit it needs.
		withInventory = withInventory || fullBytes+fullStatement < omittedBytes+omittedStatement && p.promptBudget.requiredFits(fullBytes+fullStatement)
		p.promptBudget.NativeLedgerPlan = &finalizerNativeLedgerPlan{WithInventoryBytes: fullBytes,
			WithoutInventoryBytes: omittedBytes, InventoryPublished: withInventory,
			WithInventoryStatementBytes: fullStatement, WithoutInventoryStatementBytes: omittedStatement}
		if !withInventory {
			p.promptBudget.PreviewOmittedBytes += len(inventory)
			p.promptBudget.PreviewOmittedGroups++
			inventory = navigation
			g.identity.Commit(navigationUses)
		} else {
			g.identity.Commit(g.inventoryUses)
		}
		// The decision is a typed input of the answer schema: without the
		// preview no message lists an event row ID, so no selector may name
		// one; with it, a table's selector may name only the rows the
		// preview lists for that table.
		listing := types.FinalizerEventRowsListed
		if !withInventory {
			listing = types.FinalizerEventRowsNotListed
		}
		var listed map[string][]string
		if g.inventoryPublication != nil {
			listed = g.inventoryPublication.eventSelectorRows
		}
		ctx.Mutable.SetFinalizerEventRowListing(listing, listed)
	}
	measurementText := measurements.listed
	if inventory != "" && !withInventory {
		measurementText = measurements.notListed
	}
	// Assemble exact renderer-owned units. No string search, clipping, second
	// fact compilation or provisional source alias can affect the final text.
	type insertion struct {
		offset int
		text   string
	}
	items := []insertion{{g.inventory, inventory}, {g.measurements, measurementText}, {g.business, business}}
	if len(g.generic) > 0 {
		items = append(items, insertion{g.genericOffset, generic.render(withInventory)})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].offset < items[j].offset })
	var out strings.Builder
	pos := 0
	for _, item := range items {
		out.WriteString(base[pos:item.offset])
		out.WriteString(item.text)
		pos = item.offset
	}
	out.WriteString(base[pos:])
	out.WriteString(footer)
	if plan := p.promptBudget.NativeLedgerPlan; plan != nil {
		plan.PublishedLedgerBytes = out.Len()
	}
	if withInventory {
		commitAnswerDocInventoryPresentation(p, g.inventoryPublication)
	}
	*g.destination = *p
	return out.String()
}

// Inventory planning has no sampling/detail/navigation budget side effects.
// Its detached receipt contains only these display-completeness maps. Commit
// them after the complete inventory and all member references survive; no
// original observation, source authority or query population is re-signed.
func commitAnswerDocInventoryPresentation(dst, inventory *answerDocNativePresentationReceipt) {
	merge := func(base, additions map[string]bool) map[string]bool {
		if base == nil && len(additions) > 0 {
			base = make(map[string]bool, len(additions))
		}
		for key, value := range additions {
			if prior, exists := base[key]; exists {
				value = value && prior
			}
			base[key] = value
		}
		return base
	}
	dst.queries = merge(dst.queries, inventory.queries)
	dst.records = merge(dst.records, inventory.records)
	if dst.eventMembers == nil && len(inventory.eventMembers) > 0 {
		dst.eventMembers = make(map[answerDocEventMemberKey]bool, len(inventory.eventMembers))
	}
	for key, shown := range inventory.eventMembers {
		if shown {
			dst.eventMembers[key] = true
		}
	}
}

func renderAnswerDocBudgetedInventoryNavigation(ctx *types.AgentContext, accepted, principal types.ObservationLedger) string {
	ledger, request := answerDocTraceEventInventoryDisplayInput(ctx, accepted, principal)
	requested := ledger.RuntimeArtifactScopeProfile
	if request != nil {
		requested = request.RuntimeArtifactScopeProfile
	}
	var b strings.Builder
	b.WriteString("### Native event preview dependency group not published\n\n")
	b.WriteString("Full source/query receipts below remain navigation and census only. No event row, row_ref or field-value dictionary is supplied by this omitted group. Use an exact native table selector without event_selection.row_ids for its retained original rows; do not invent row IDs, infer missing fields or expand preview timestamps into total/query coverage.\n")
	contents, conflicts := map[string]string{}, map[string]bool{}
	for _, r := range ledger.Records {
		if !types.IsValidTraceEventSearchInventoryRecord(r) {
			continue
		}
		if _, qualified := ledger.RuntimeDisplayScope(r, requested); !qualified {
			continue
		}
		key := nativePresentationQueryKey(r)
		if key == "" {
			continue
		}
		encoded, _ := json.Marshal(r.EventSearchInventory)
		if prior, exists := contents[key]; exists && prior != string(encoded) {
			conflicts[key] = true
		}
		contents[key] = string(encoded)
	}
	seen := map[string]bool{}
	shown := 0
	// A source object prints no observation id: with the answer request's
	// identity table it names the query record it left its stored record to.
	identity := ctx.AnswerRequestIdentity
	for _, r := range ledger.Records {
		if !types.IsValidTraceEventSearchInventoryRecord(r) {
			continue
		}
		if _, qualified := ledger.RuntimeDisplayScope(r, requested); !qualified {
			continue
		}
		key := nativePresentationQueryKey(r)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if shown == traceEventInventoryPromptQueryLimit {
			continue
		}
		shown++
		if conflicts[key] {
			nav, _ := json.Marshal(struct {
				Source   any    `json:"source"`
				Boundary string `json:"boundary"`
			}{identity.JSONRef(r.SourceRef), "same_query_payload_conflict; census and rows not published"})
			fmt.Fprintf(&b, "- original_query_navigation=%s\n", nav)
			continue
		}
		v := r.EventSearchInventory
		nav, _ := json.Marshal(struct {
			Source       any                                     `json:"source"`
			Query        types.TraceEventSearchInventoryQuery    `json:"query"`
			Coverage     types.TraceEventSearchInventoryCoverage `json:"coverage"`
			RetainedRows int                                     `json:"retained_rows"`
			PromptRows   int                                     `json:"prompt_rows"`
		}{identity.JSONRef(r.SourceRef), v.Query, v.Coverage, len(v.Rows), 0})
		fmt.Fprintf(&b, "- original_query_navigation=%s\n", nav)
	}
	fmt.Fprintf(&b, "- query_navigation_shown=%d; query_navigation_omitted=%d; preview_rows_shown=0. Other complete query originals remain in the lossless ledger.\n", shown, len(seen)-shown)
	b.WriteString("\n")
	return b.String()
}
