package orchestrator

import (
	"os"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/analysis/tracefinding"
	promptctx "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/outputdump"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

// record_task_finalize.go — the finalize-record concern: copy the
// finalizer's answer onto the task result, log it for post-run audit,
// run the observation-only answer-style advisory, persist the
// transcript dump, and emit the objective-done event. Split out of
// orchestrator.go (STYLE-1, §29.96.3) when the advisory pushed that
// file over the IR-delivery line ratchet.

// recordTaskFinalize copies the finalizer's FinalAnswer into
// Mutable.result and emits the objective-done event. Empty answers
// are still recorded — callers downstream (render layer) treat an
// empty result as "no answer" and display the fail state instead.
func (o *Orchestrator) recordTaskFinalize(out *agent.StageOutput) {
	answer := ""
	if out != nil {
		answer = out.FinalAnswer
	}
	// This existing terminal record point follows all exploration/recovery.
	// Delivery executes through the agent, never as a scheduler tool call.
	surfaces := o.finalAnswerRenderedSurfaces(answer)
	if surfaces == nil || surfaces.ComparisonReport == nil || surfaces.ComparisonReport.VerifiedEvidence == nil {
		catalog := types.BuildRuntimeComparisonCatalog(o.busCtx)
		if verified := catalog.VerifiedFrameComparison(); verified != nil {
			evidence := render.RenderAnswerDocumentSurfaces(&types.AnswerDocumentV2{VerifiedTraceComparison: verified}, o.language)
			answer = strings.TrimSpace(answer + "\n\n" + evidence.Answer)
			if surfaces == nil {
				surfaces = &types.AnswerRenderedSurfaces{}
			}
			if report := surfaces.ComparisonReport; report != nil {
				for _, fact := range report.Comparisons {
					evidence.ComparisonReport.Add(fact)
				}
			}
			surfaces.ComparisonReport = evidence.ComparisonReport
		}
	}
	answer = agent.FinalizeTraceCatalogExports(promptctx.BuildAgentContext(o.busCtx, types.AgentFinalizer, types.StageFinalize), answer, o.language)
	if surfaces != nil {
		surfaces.Answer = answer
	}
	if out != nil {
		out.FinalAnswer = answer
	}
	o.busCtx.Mutable.SetResult(answer)
	// INFO (post-2026-04-30): default log level captures the agent-
	// emitted raw markdown so post-run audit can find the answer
	// without enabling DEBUG. Pre-fix this was DEBUG, which meant
	// the only INFO-level record of the final answer was the REPL/
	// single-shot dispatch's own log line; if those changed shape
	// or got truncated, the orchestrator-level record was silently
	// invisible. Promotion is cheap (final answer is one log entry
	// per Run, ≤ 30 KB typical, no rotation impact).
	logging.Info("[orchestrator] final answer (len=%d):\n%s\n---", len(answer), answer)

	// STYLE-1 advisory lint (§29.96.3): count Chinese AI-register
	// filler phrases in the final answer. OBSERVATION ONLY — a noisy
	// signal per the precise-signals red line, so it is a WARN log
	// line for humans (and an eval observation column derived from
	// this line). It never gates emits, never enters a verdict,
	// never blocks the answer, and is never fed back into any LLM
	// prompt or retry hint. Zero hits log nothing (no noise).
	if hits, breakdown := skill.CountAnswerStyleFillerHits(answer); hits > 0 {
		logging.Warning("[orchestrator] answer style advisory (observation-only, never gates): ai_style_hits=%d %s", hits, breakdown)
	}

	// Final-answer transcript dump. Persist every non-empty final
	// answer, including best-effort fallback answers that never landed
	// an AnswerDocumentV2. The dump is the raw markdown answer body
	// that feeds REPL rendering, not ANSI/border terminal chrome.
	// Best-effort: the helper logs and swallows every IO error so the
	// dump never affects the rest of the pipeline.
	if o.outputDumpDir != "" && strings.TrimSpace(answer) != "" {
		dumpRequest := o.outputTranscriptRequestForDump()
		rootCauses := o.busCtx.Mutable.TraceRootCauseReport()
		if surfaces != nil && rootCauses != nil && len(rootCauses.RootCauses) > 0 {
			rootCauses = tracefinding.CompleteRootCausesFromAnswerTable(rootCauses,
				o.busCtx.Mutable.AnswerDocumentV2(), o.busCtx.Mutable.TraceFindingContract())
		}
		result := writeFinalOutputDumpResult(dumpFinalOutputArgs{
			dir:      o.outputDumpDir,
			max:      o.outputDumpMax,
			language: o.language,
			request:  dumpRequest,
			answer:   answer,
			// Already bound before the terminal-only delivery append. Replaying
			// registered raw caveats again would duplicate them and lose binding.
			answerSurfaces: surfaces,
			hasLog:         o.attachedLog != "",
			logBytes:       len(o.attachedLog),
			hasTrace:       o.attachedHitrace != "",
			traceB:         len(o.attachedHitrace),
			artifacts: outputdump.MergeRuntimeArtifacts(
				outputdump.RuntimeArtifactsFromRequest(dumpRequest),
				outputdump.RuntimeArtifactsFromAttachment("log", o.attachedLog),
				outputdump.RuntimeArtifactsFromAttachment("trace", o.attachedHitrace, o.attachedTraceMaterial),
			),
			rootCauses:                 rootCauses,
			requireRootCauseJSON:       o.hasTraceRootCauseOutputContext(o.busCtx),
			rootCauseUnavailableReason: traceRootCauseUnavailableReason(o.busCtx.Mutable, rootCauses),
			now:                        time.Now(),
			pid:                        os.Getpid(),
		})
		o.rootCauseOutputErr = result.RootCauseJSONError
		if result.MarkdownPath != "" || result.HTMLPath != "" || result.RootCauseJSONPath != "" {
			o.busCtx.Mutable.SetFinalAnswerArtifactPaths(result.MarkdownPath, result.HTMLPath, result.RootCauseJSONPath)
		}
	}
	_ = o.ensureDefaultTraceRootCauseOutput(o.busCtx) // Exposed separately via RootCauseOutputError.

	o.emit(render.Event{
		Kind:      render.EventObjectiveDone,
		Timestamp: time.Now(),
		Objective: o.busCtx.Mutable.Objective(),
	})
}

// traceRootCauseUnavailableReason picks the customer reason_code from typed
// state only (outputdump.AllRootCauseUnavailableReasonCodes is the closed
// list). "rejected" (§40.44 residual a) is the model's most recent selector
// submission failing the binder with no valid selection stored or staged
// since; "follow-up not sent" (HMC §377 D1) is the never-selected arm whose
// offered follow-up was never shown to the model; "unavailable" is the
// never-selected arm otherwise.
func traceRootCauseUnavailableReason(mutable *types.MutableState, report *types.TraceRootCauseReportV2) string {
	if report != nil {
		return ""
	}
	if mutable == nil {
		return outputdump.RootCauseReasonRuntimeUnavailable
	}
	contract := mutable.TraceFindingContract()
	if contract == nil {
		return outputdump.RootCauseReasonContractNotActive
	}
	if !contract.RootCauseReportEnabled {
		return outputdump.RootCauseReasonNoSelectableCandidates
	}
	if mutable.TraceRootCauseSelectorRejected() {
		return outputdump.RootCauseReasonSelectionRejected
	}
	if mutable.AnswerFollowUpDelivery().RootCauseSelectionNotSent() {
		return outputdump.RootCauseReasonSelectionFollowUpNotSent
	}
	return outputdump.RootCauseReasonValidSelectionUnavailable
}

func (o *Orchestrator) outputTranscriptRequestForDump() string {
	if o == nil || o.busCtx == nil || o.busCtx.Mutable == nil {
		if o != nil && strings.TrimSpace(o.outputTranscriptRequest) != "" {
			return o.outputTranscriptRequest
		}
		return ""
	}
	if request := strings.TrimSpace(o.busCtx.Mutable.OutputTranscriptRequest()); request != "" {
		return request
	}
	return types.StripConversationPrefix(o.busCtx.Mutable.Objective())
}
