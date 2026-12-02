package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// This is the Finalizer's evidence input. The full protocol envelope and its
// provenance stay available to the investigator and the structured receipt.
func frameFinalizerMeasurements(frame *types.WorkbenchFrameResult, facts []types.AnswerAggregateFact, records []types.ObservationRecord) string {
	var b strings.Builder
	b.WriteString("\n\nWrite one frame analysis in the usual answer document. Weigh the possible explanations against the observations. " +
		"Open with the result in prose. Then use ordinary narrative sections to explain the sequence of events, what each measurement establishes, and which causal link remains open. Keep the measured tables and the complete timeline as supporting detail after that explanation. " +
		"Apply the comparison grade from the first sentence onward. For a reference-only pair or a difference without a verified frame critical path, lead with the material measured window difference and state that its causal effect on frame duration is unresolved. " +
		"Use a percentage only with an explicit numerator and denominator for that quantity, subject and window. Otherwise give the measured values. " +
		"A marker count counts records. Individual state intervals and their durations require matched endpoints.\n" +
		"Locate findings for the reader by frame, thread, time interval and Trace event. Producer names, protocol keys and analysis stages belong to internal provenance.\n" +
		"Explain each material contribution at the deepest level reached in the investigation. Name measured business symbols with self CPU and their timing relative to the frame. For I/O distinguish a waiting caller from a linked file, device or request, and give the searched scope when attribution is unresolved. For CPU supply explain actual core placement, eligibility and frequency evidence separately from modeled savings. Only link these to a missed frame or a frame-to-frame difference when the frame dependency is evidenced.\n" +
		"## Frame measurements\n" +
		"Main-thread I/O-classified time is the sum over the analysis window of two disjoint kinds of interval. Either condition qualifies independently:\n" +
		"A. A closed S interval whose waker is udk-irq-N. This condition needs no kernel iowait flag.\n" +
		"B. A D interval with an associated blocked_reason carrying iowait=1. This condition needs no IRQ waker.\n" +
		"The sum covers A ∪ B. Report the two classified components from their matched intervals. A generic scheduler D roster has separate event membership and cannot supply either component by subtraction. " +
		"Whole-window totals establish neither a single wait of that length nor an order between waits and CPU work. Device or request attribution needs linked endpoints.\n")
	for _, s := range []struct {
		role     string
		side     *types.WorkbenchFrameSide
		verified bool
	}{{"Target", &frame.Target, frame.Selection.Target.Verified}, {"Comparison target", frame.PairedTarget, frame.Selection.Target.Verified},
		{"Baseline", frame.Baseline, frame.Selection.Baseline != nil && frame.Selection.Baseline.Verified}} {
		side := s.side
		if side == nil {
			continue
		}
		fmt.Fprintf(&b, "\n%s\n", s.role)
		if side.WindowMissing != "" {
			fmt.Fprintf(&b, "Analysis window unavailable: %s\n", side.WindowMissing)
		}
		if !s.verified {
			b.WriteString("Frame identity unverified. Its values cannot establish findings about the requested frame.\n")
			continue
		}
		if a := side.Frame; a != nil {
			fmt.Fprintf(&b, "Frame %d, TID %d, marker %q", a.ID, a.TID, a.Marker)
			if a.EndNS > a.StartNS {
				lo, hi := a.Seconds()
				fmt.Fprintf(&b, ". Closed invocation [%.9f, %.9f) s = %.3f ms", lo, hi, float64(a.EndNS-a.StartNS)/1e6)
			}
			b.WriteString(".\n")
		}
		if w := side.Window; w != nil {
			fmt.Fprintf(&b, "Analysis window [%.9f, %.9f) s = %.3f ms. Coverage %s. Rule %s.\n",
				float64(w.StartNS)/1e9, float64(w.EndNS)/1e9, float64(w.EndNS-w.StartNS)/1e6, w.Coverage, w.Rule)
		}
		appendWorkbenchIOAttribution(&b, side)
		if step := side.Step; step != nil {
			fmt.Fprintf(&b, "Business step %q, %d matches (ref %s)\n", step.Key, step.Matches, step.EvidenceRef)
		}
		for _, name := range slices.Sorted(maps.Keys(side.Metrics)) {
			m := side.Metrics[name]
			if m.ValueNS != nil && m.Coverage == "complete" {
				fmt.Fprintf(&b, "  %s = %.3f ms (ref %s)\n", frameFinalizerQuantity(name, m.Caliber), float64(*m.ValueNS)/1e6, m.EvidenceRef)
			}
		}
		var states map[string]int64
		_ = json.Unmarshal(side.Facts["work_states_ns"], &states)
		for _, state := range slices.Sorted(maps.Keys(states)) {
			fmt.Fprintf(&b, "  Participants combined, cumulative %s = %.3f ms\n", state, float64(states[state])/1e6)
		}
		var unknown int64
		if raw := side.Facts["unknown_ns"]; raw != nil && string(raw) != "null" && json.Unmarshal(raw, &unknown) == nil {
			fmt.Fprintf(&b, "  Participants combined, cumulative unclassified work = %.3f ms. This belongs exclusively to the participant account.\n", float64(unknown)/1e6)
		}
		// These are the independent explanations and supporting details, selected
		// on the actual frame. Do not repeat its source manifest, search inputs,
		// or the main-thread measurements as another copy of the envelope.
		for _, key := range slices.Sorted(maps.Keys(side.Facts)) {
			switch key {
			case "work_states_ns", "unknown_ns", "impact_threshold_ns", types.WorkbenchIOWaitBreakdownFact:
				continue
			case "codrax_functions":
				var functions map[string]tracequery.WorkbenchFunctionMeasure
				if json.Unmarshal(side.Facts[key], &functions) == nil {
					for _, fn := range slices.Sorted(maps.Keys(functions)) {
						m := functions[fn]
						fmt.Fprintf(&b, "  %s: participants' exclusive running %.3f ms, accumulated inclusive wall %.3f ms", fn, float64(m.ExclusiveRunningNS)/1e6, float64(m.InclusiveWallNS)/1e6)
						if m.Calls != nil {
							fmt.Fprintf(&b, ", %d measured segments", len(m.Calls))
						}
						b.WriteString("\n")
						if m.Breakdown != nil {
							fmt.Fprintf(&b, "  %s: %s\n", fn, m.Breakdown.CompactText())
						}
					}
				}
			default:
				if !strings.HasSuffix(key, "_ref") {
					fmt.Fprintf(&b, "  %s: %s\n", key, side.Facts[key])
				}
			}
		}
		if side.Frame != nil {
			frameStart, frameEnd := side.Frame.Seconds()
			seen := make(map[string]bool)
			for _, r := range records {
				ref := r.SourceRef
				switch r.Predicate {
				case "frame_function_breakdown", "target_cpu_running", "target_window_wait_occurrences":
					if ref.QueryTargetPID != side.Frame.TID {
						continue
					}
				case "io_activity_coverage":
					// Inventory covers the producer's query. It does not identify the waiting thread or its file.
				default:
					continue
				}
				if r.Producer != "trace_query" || !ref.QueryWindowKnown ||
					(!types.RuntimeArtifactComparisonPathEqual(ref.Path, side.Path, "") && !types.RuntimeArtifactComparisonPathEqual(ref.CaptureIdentityPath, side.Path, "")) {
					continue
				}
				inFrame := types.TraceCausalProjectionPrincipalValueSameWindow(ref.QueryWindowStartTs, ref.QueryWindowEndTs, frameStart, frameEnd)
				w := side.Window
				if !inFrame && (w == nil || !types.TraceCausalProjectionPrincipalValueSameWindow(ref.QueryWindowStartTs, ref.QueryWindowEndTs, float64(w.StartNS)/1e9, float64(w.EndNS)/1e9)) {
					continue
				}
				pidScope := "no PID filter"
				if ref.QueryTargetPID > 0 {
					pidScope = fmt.Sprintf("query TID %d", ref.QueryTargetPID)
				}
				line := fmt.Sprintf("  %s, query [%.9f, %.9f) s, %s: %s", r.Subject, ref.QueryWindowStartTs, ref.QueryWindowEndTs, pidScope, r.Summary)
				if !seen[line] {
					fmt.Fprintf(&b, "%s (observation %s)\n", line, r.ID)
					seen[line] = true
				}
			}
		}
		if side != &frame.Target && len(side.Candidates) > 0 {
			fmt.Fprintf(&b, "%s explanations to assess against this side's measurements:\n", s.role)
			appendFrameContributionEvidence(&b, side.Candidates)
		}
	}
	if frame.Primary != nil || len(frame.Candidates) > 0 {
		if primary := frame.Primary; primary != nil {
			fmt.Fprintf(&b, "\nHighest-ranked eligible target-window contribution: %s, %.3f ms (%s). Distinguish this finding from its underlying cause and its proven effect on the frame. Total running is occupancy; only a measured or modeled saving supports a removable-time claim.\n", primary.Mechanism, float64(primary.ImpactNS)/1e6, primary.ImpactKind)
		}
		fmt.Fprintf(&b, "\nPossible target contributions, window threshold %.3f ms. Assess their support and causal extent independently.\n", float64(frame.ThresholdNS)/1e6)
		candidates := frame.Candidates
		if len(candidates) == 0 {
			candidates = []types.WorkbenchFrameCandidate{*frame.Primary}
		}
		appendFrameContributionEvidence(&b, candidates)
	}
	if frame.Selection.Baseline != nil {
		fmt.Fprintf(&b, "\nComparison: %s (%s). %s\n", frame.Comparison, frame.Selection.Grade, frame.Reason)
		appendWorkbenchIOComparison(&b, frame)
		b.WriteString("For each measured function-group difference, include its exclusive CPU on both selected frames and target minus baseline. Give the measured symbols and timing on both sides.\n")
		if len(frame.Selection.StepEvidence) > 0 {
			fmt.Fprintf(&b, "Business-step correspondence evidence: %s\n", strings.Join(frame.Selection.StepEvidence, ", "))
		}
		if clue := frame.Selection.BaselineClue; clue != nil && frame.Baseline != nil && frame.Baseline.Frame != nil && clue.ID != frame.Baseline.Frame.ID {
			fmt.Fprintf(&b, "Original suggestion %d; the selection receipt chose frame %d. Report which baseline was selected separately from the evidence for business-step correspondence.\n", clue.ID, frame.Baseline.Frame.ID)
		}
		if frame.Comparison == "descriptive" {
			b.WriteString("These are independent observations on different invocations. Compare totals descriptively. A change between totals provides no evidence that one state or interval replaced another or that it caused the frame difference.\n")
		}
		for _, name := range slices.Sorted(maps.Keys(frame.Deltas)) {
			d := frame.Deltas[name]
			if d.BaselineStatus == "assumed_zero" {
				fmt.Fprintf(&b, "  %s: target %.3f ms, baseline unmeasured (%s). Difference of %+.3f ms assumes zero baseline.\n",
					frameFinalizerQuantity(name, d.Caliber), float64(d.TargetNS)/1e6, d.BaselineReason, float64(d.DeltaNS)/1e6)
				continue
			}
			fmt.Fprintf(&b, "  %s: target %.3f ms, baseline %.3f ms (%s), target minus baseline %+.3f ms\n",
				frameFinalizerQuantity(name, d.Caliber), float64(d.TargetNS)/1e6, float64(d.BaselineNS)/1e6, d.BaselineStatus, float64(d.DeltaNS)/1e6)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(frame.Missing)) {
		fmt.Fprintf(&b, "Measurement unavailable: %s (%s)\n", key, frame.Missing[key])
	}
	for _, f := range facts {
		if f.Kind != types.AnswerAggregateScalar {
			continue
		}
		fmt.Fprintf(&b, "Independent investigation scalar (supporting assessment, check against its scoped Trace events): %s = %s %s", f.Label, f.Value, f.Unit)
		for _, d := range f.Dimensions {
			fmt.Fprintf(&b, ", %s=%s", d.Name, d.Value)
		}
		if len(f.SupportRefs) > 0 {
			fmt.Fprintf(&b, " (refs %s)", strings.Join(f.SupportRefs, ", "))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func appendFrameContributionEvidence(b *strings.Builder, candidates []types.WorkbenchFrameCandidate) {
	for _, c := range candidates {
		fmt.Fprintf(b, "  %s: %.3f ms (%s, %s, eligible mechanism=%t, linked to critical path=%t). Internal evidence reference %s", c.Mechanism, float64(c.ImpactNS)/1e6, c.ImpactKind, c.Admission, c.MechanismProven, c.CriticalPath, c.EvidenceRef)
		if c.ResourceID != "" || c.StartEvidenceRef != "" || c.EndEvidenceRef != "" {
			fmt.Fprintf(b, " resource=%s endpoints=[%s, %s]", c.ResourceID, c.StartEvidenceRef, c.EndEvidenceRef)
		}
		if c.EvidenceLevel == "same_queue_release_wakeup" {
			b.WriteString(" Same-queue release and wake observed during the producer wait. Attribution to queue capacity, GPU work, or the releasing thread requires separate evidence.")
		}
		b.WriteString("\n")
		for _, w := range c.ProducerWait {
			fmt.Fprintf(b, "    Producer wait interval [%.9f, %.9f) s, %.3f ms. Use the union when accounting for overlapping producer waits.\n",
				float64(w.StartNS)/1e9, float64(w.EndNS)/1e9, float64(w.EndNS-w.StartNS)/1e6)
		}
	}
}

func frameFinalizerQuantity(name, caliber string) string {
	switch caliber {
	case "workbench_main_scheduler":
		state := strings.TrimPrefix(name, "main.")
		if state == "io" {
			state = "I/O-classified time (A ∪ B)"
		}
		return "Main thread, entire analysis window, total " + state
	case "exclusive_running":
		return "Participants combined, accumulated exclusive running of " + strings.TrimPrefix(name, "function.")
	case "workbench_frame_supply":
		return "CPU supply estimate on accumulated participant work, " + strings.TrimSuffix(strings.TrimPrefix(name, "cpu_supply."), "_ns")
	}
	return name + " (" + caliber + ")"
}
