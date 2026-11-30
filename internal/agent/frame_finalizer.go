package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Add the native details for a saved preanalysis only when its thread and
// window match the request. The common prompt already carries the saved record.
func renderSavedFrameEvidence(ctx *types.AgentContext) string {
	if ctx == nil {
		return ""
	}
	saved, prepared := ctx.AttachedLogCatalog.PreparedFrameFact()
	if !prepared || !ctx.AttachedTraceMaterial.SinglePhysicalSource() {
		return ""
	}
	pid, start, end, known := types.KnownSingleFrameTraceTarget(requestModelFromContext(ctx))
	startNS, startOK := types.TraceComparisonTimeNS(start)
	endNS, endOK := types.TraceComparisonTimeNS(end)
	if !known || !startOK || !endOK || pid != saved.TID || startNS != saved.StartNS || endNS != saved.EndNS {
		return ""
	}

	ledger := answerDocObservationLedger(ctx)
	evidence := renderFrameUnresolvedSleepLead(ctx, ledger, pid, start, end)
	var frame struct {
		Metrics struct {
			Function string `json:"function_name"`
		} `json:"frame_metrics"`
	}
	if json.Unmarshal([]byte(saved.Text), &frame) == nil && frame.Metrics.Function != "" {
		evidence += renderFrameBusinessMeasurements(ledger, pid, start, end, frame.Metrics.Function)
	}
	return evidence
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
