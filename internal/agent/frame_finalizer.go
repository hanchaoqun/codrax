package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func workbenchFrameInstructions(frame *types.WorkbenchFrameResult) string {
	if focus := tool.WorkbenchFramePairFocus(frame); focus != "" {
		return "\n\n## Paired frame investigation\n" + focus +
			"Start from the supplied difference in named stage wall time and both operands. When the phase bounds are supplied, batch window_stats for those exact phase bounds and physical TIDs only if its CPU/wait decomposition is material and missing. Use both exact callback bounds instead when a comparable substage still has to be identified. Keep repeated queries at the same bounds unless the causal question requires a different interval. Carry the resulting stage CPU and wait operands into the answer. Before another call identify which possible result would change the leading explanation; if none, submit completion now. Do not repeat supplied state totals, limit joins, verified dependencies or query a ranking merely to confirm its order. Anchor any newly opened query to the stated side, window and thread (CPU policy and storage event channels are not PID-filtered). " +
			"Follow the largest supported same-stage excess: for CPU work identify its named symbol or local supply mechanism; for a material wait follow its wake or completion endpoint. Query another branch only if it can change the explanation or answer an explicit request. Report minor measured costs without a separate ownership investigation unless relevant. A verified endpoint absence in its searched scope closes that question. " +
			"Finish with emit_investigation_complete once the target cause, comparable phase and specific remaining causal link are accounted for. Keep reason to a short lifecycle sentence. Put interpretation_role and interpretation_units inside native_fact_handoff. Use published measurement references for known operands, differences and modeled savings; omit copies of those rows from aggregate_facts. Submit newly derived stage comparisons once, with both operands, their common definition and the supporting references. Keep any unresolved causal link with the interpretation it qualifies.\n" +
			workbenchFrameEvidence(frame)
	}
	return "\n\n## Frame investigation\n" + workbenchFrameInvestigationPlan(frame) + "\n" + tool.WorkbenchFrameSupplyEvidence(frame) + workbenchFrameEvidence(frame) +
		"Investigate the open causes from the plan. Use trace_query with the side's path, explicit bounds in seconds and the physical TID for thread measurements. " +
		"Batch independent sides or gaps in one turn. Read all relevant sections of a current result before another query. " +
		"For business work, use each side's supplied function breakdown and measured pair difference. Otherwise window_stats on the frame TID and analysis window can return frame_function_breakdown and business_tree. " +
		"Preserve original business symbols, exclusive CPU, and temporal relation to the closed frame. Use the marker and callback/dispatch evidence if pre-frame work could delay entry. " +
		"For I/O, use the supplied classified intervals to explain the total and its timing. Inspect file_io_by_inode and block request pairs for unresolved ownership. If endpoint coverage is unclear, run event_search with event_types=[block_rq_issue, block_rq_complete, storage, filesystem] across all threads of that window without pid/thread. " +
		"Report the searched scope when no endpoints were recorded. A path in an unrelated marker does not identify the waited-on file. " +
		"For CPU supply, read target_window_states.running_by_cpu with core_topology and available affinity or placement records. Use frequencies and recorded policy/thermal limits for the same running intervals. " +
		"Consult a clipped thread_timeline when placement within the closed frame changes the finding. Reuse supplied cap and ramp estimates with their original subject and definition. If a recorded policy limit effective at the clip start is supplied, bind it to the same source, CPU or policy domain and covered running intervals, applying subsequent policy changes. An estimate in nanoseconds cannot supply a missing limit in kHz; without a recorded limit, leave the effective cap unknown. " +
		"Stop each gap once the observation answers it, or its required endpoint is unavailable in the scoped capture. " +
		"Hand off each finding in emit_investigation_complete: name side, thread, time scope, cause or missing link, and the supporting query/Trace references. " +
		"Reuse published native observations. When the result offers runtime_measurement observation_id/view selectors, use native_fact_handoff.runtime_measurements and convey each independent interpretation in interpretation_units (text, boundaries, support_refs and native_refs where available). " +
		"Otherwise use reason for the scoped interpretation. Carry unique derived measurements or categorical outcomes in aggregate_facts with matching dimensions and support_refs. For a bounded negative_observation include origin and the actual query scope.\n"
}

func workbenchFrameEvidence(frame *types.WorkbenchFrameResult) string {
	var evidence strings.Builder
	evidence.WriteString("I/O-classified time includes closed Sleep woken by udk-irq-N and D with a linked iowait=1 blocked_reason. Generic scheduler io_wait and cumulative participant work each retain their own definition.\n")
	for _, entry := range []struct {
		role     string
		side     *types.WorkbenchFrameSide
		verified bool
	}{{"target", &frame.Target, frame.Selection.Target.Verified},
		{"paired target", frame.PairedTarget, frame.Selection.Target.Verified},
		{"baseline", frame.Baseline, frame.Selection.Baseline != nil && frame.Selection.Baseline.Verified}} {
		if entry.side == nil || entry.side.Frame == nil {
			continue
		}
		side := entry.side
		fmt.Fprintf(&evidence, "%s source %s\n", entry.role, side.Path)
		if !entry.verified {
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(side.Facts)) {
			fact := side.Facts[key]
			if key == types.WorkbenchIOWaitBreakdownFact {
				continue // Projected from the matched intervals in the investigation plan.
			}
			if key == "codrax_functions" {
				// Original per-call coordinates stay in the structured receipt. The
				// measured business breakdown carries ranked symbols and trace lines.
				var functions map[string]tracequery.WorkbenchFunctionMeasure
				if json.Unmarshal(fact, &functions) == nil {
					for _, name := range slices.Sorted(maps.Keys(functions)) {
						group := functions[name]
						fmt.Fprintf(&evidence, "  %s accumulated inclusive wall %.3f ms, exclusive CPU %.3f ms.\n", name, float64(group.InclusiveWallNS)/1e6, float64(group.ExclusiveRunningNS)/1e6)
						if group.Breakdown != nil {
							fmt.Fprintf(&evidence, "  Function %s: %s\n", name, group.Breakdown.CompactText())
						} else if len(group.Calls) > 0 {
							fmt.Fprintf(&evidence, "  Function %s: %d measured segments; business breakdown pending. Example TID %d L%d–%d.\n",
								name, len(group.Calls), group.Calls[0].TID, group.Calls[0].Begin, group.Calls[0].End)
						}
					}
					continue
				}
			}
			fmt.Fprintf(&evidence, "  %s: %s\n", key, fact)
		}
	}
	if len(frame.Deltas) > 0 {
		deltas, _ := json.Marshal(frame.Deltas)
		fmt.Fprintf(&evidence, "Differences under their named definitions: %s\n", deltas)
	}
	return evidence.String()
}

// Add the native details for a saved preanalysis only when its thread and
// window match the request. The common prompt already carries the saved record.
func renderSavedFrameEvidence(ctx *types.AgentContext) string {
	if ctx == nil {
		return ""
	}
	ledger := answerDocObservationLedger(ctx)
	if rm := requestModelFromContext(ctx); rm != nil && rm.NativeFrameSelection != nil && rm.NativeFrameSelection.Workbench != nil {
		// Retained investigation assessments can describe a narrower interval
		// than the frame ledger. Their values are advisory until corroborated.
		facts := ctx.Mutable.StableInvestigationAggregateFacts()
		if ta := ctx.Mutable.TurnAArtifacts(); ta != nil {
			facts = types.MergeAnswerAggregateFacts(facts, ta.AcceptedAggregateFacts)
		}
		frame := rm.NativeFrameSelection.Workbench
		return tool.WorkbenchFrameAnswerEvidence(frame, ledger.Records) + frameFinalizerMeasurements(frame, facts, ledger.Records) + renderJointFrameEvidence(ledger)
	}
	jointEvidence := renderJointFrameEvidence(ledger)
	saved, prepared := ctx.AttachedLogCatalog.PreparedFrameFact()
	if !prepared || !ctx.AttachedTraceMaterial.SinglePhysicalSource() {
		return jointEvidence
	}
	pid, start, end, known := types.KnownSingleFrameTraceTarget(requestModelFromContext(ctx))
	startNS, startOK := types.TraceComparisonTimeNS(start)
	endNS, endOK := types.TraceComparisonTimeNS(end)
	if !known || !startOK || !endOK || pid != saved.TID || startNS != saved.StartNS || endNS != saved.EndNS {
		return jointEvidence
	}

	evidence := renderFrameUnresolvedSleepLead(ctx, ledger, pid, start, end)
	var frame struct {
		Metrics struct {
			Function string `json:"function_name"`
		} `json:"frame_metrics"`
	}
	if json.Unmarshal([]byte(saved.Text), &frame) == nil && frame.Metrics.Function != "" {
		evidence += renderFrameBusinessMeasurements(ledger, pid, start, end, frame.Metrics.Function)
	}
	return jointEvidence + evidence
}

func renderJointFrameEvidence(ledger types.ObservationLedger) string {
	var b strings.Builder
	seen := make(map[string]bool)
	for _, row := range ledger.Records {
		frame := row.TraceFrameJoint
		if row.Producer != "trace_query" || frame == nil || seen[row.ID] {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("\n\n## Native frame handoff evidence\n" + skill.TraceFrameJointEvidenceTeaching + "\n")
		}
		seen[row.ID] = true
		fmt.Fprintf(&b, "Observation `%s`\n%s", row.ID, render.RenderFrameJointAnalysis(frame, ""))
	}
	return b.String()
}

func renderFrameUnresolvedSleepLead(ctx *types.AgentContext, ledger types.ObservationLedger, pid int, start, end float64) string {
	if ctx.Mutable == nil || ctx.Mutable.StableInvestigationResultKind() != "unresolved" {
		return ""
	}
	// The closure supplies the missing link for a specific wakeup. Keep the
	// measurement and participants grounded in the matching native observation.
	_, closure, hasClosure := strings.Cut(ctx.Mutable.StableInvestigationCompleteReason(), " | Dominant sleep remains unresolved. ")
	if !hasClosure {
		return ""
	}
	for _, record := range ledger.Records {
		wait, ok := types.DecodeTraceWakeupMeasuredWait(record)
		if !ok || wait.SegmentState != "s_sleep" || wait.EndTs > end {
			continue
		}
		event, _ := types.DecodeRuntimeWakeupEvent(record)
		if event.Wakee.PID != pid {
			continue
		}
		inFrameStart := math.Max(start, wait.StartTs)
		if wait.EndTs-inFrameStart <= (end-start)/2 {
			continue
		}
		gap := fmt.Sprintf("TID %d → TID %d: wakeup at L%d is observed. Missing evidence linking what TID %d was waiting for at sleep entry L%d to the operation TID %d completed at the handoff",
			event.Waker.PID, pid, event.Line, pid, wait.StartLine, event.Waker.PID)
		if !strings.Contains(closure, gap) {
			continue
		}
		return fmt.Sprintf("## Verified frame finding for the lead\n"+
			"- Longest sleep of the target thread %s within the frame: %.3f ms ([%.9f, %.9f) seconds, clipped to the frame if needed). This is one sleep, not the total sleep in the frame.\n"+
			"- Direct waker: %s, recorded at line %d.\n"+
			"- Blocking cause remains unconfirmed. The Trace lacks a record that links what the target thread was waiting for at sleep entry (line %d) to the corresponding completion by the waker.\n"+
			"- Native observation: %s. Evidence: %s.\n\n",
			types.RuntimeWakeupThreadLabel(event.Wakee), (wait.EndTs-inFrameStart)*1000, inFrameStart, wait.EndTs,
			types.RuntimeWakeupThreadLabel(event.Waker), event.Line, wait.StartLine, record.ID, strings.Join(record.SupportRefs, ", "))
	}
	return ""
}

func renderFrameBusinessMeasurements(ledger types.ObservationLedger, pid int, start, end float64, marker string) string {
	var b strings.Builder
	seen := make(map[string]bool)
	for _, record := range ledger.Records {
		fact, ok := tool.DecodeTraceBusinessTreeFact(record)
		if !ok || fact.Window.StartTs != start || fact.Window.EndTs != end {
			continue
		}
		node := fact.Node
		if node.Thread.PID != pid || node.Name != marker || node.Closure != "closed" || seen[node.ID] ||
			node.Inclusive == nil || node.Inclusive.States == nil || node.Inclusive.States.Values == nil ||
			node.Self == nil || node.Self.States == nil || node.Self.States.Values == nil {
			continue
		}
		seen[node.ID] = true
		if b.Len() == 0 {
			b.WriteString("\n\n## Target-thread business measurement\nKeep these measurements together. Self running excludes the union of complete direct child intervals.\n")
		}
		fmt.Fprintf(&b, "- %s on %s, [%.9f, %.9f) seconds, observation=%s, evidence=%s. Inclusive wall %.3f ms; inclusive running %.3f ms (coverage %s); self running %.3f ms (coverage %s).\n",
			node.Name, record.Subject, record.Span.StartTs, record.Span.EndTs, record.ID, strings.Join(record.SupportRefs, ", "),
			node.Inclusive.DurationMs, node.Inclusive.States.Values.RunningMs, node.Inclusive.States.Coverage,
			node.Self.States.Values.RunningMs, node.Self.States.Coverage)
	}
	return b.String()
}
