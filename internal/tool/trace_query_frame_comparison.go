package tool

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

type traceFrameComparisonEvidence struct {
	SelectionGrade  string                               `json:"selection_grade,omitempty"`
	Window          *types.TraceComparisonFact           `json:"window_reference,omitempty"`
	States          []*types.TraceComparisonFact         `json:"thread_states"`
	Phases          []*types.TraceComparisonFact         `json:"internal_phases"`
	Relations       []traceFrameRelation                 `json:"relations"`
	SpanDeltas      []types.TraceFrameSpanDelta          `json:"span_deltas,omitempty"`
	RunningDeltas   []types.TraceFrameSpanDelta          `json:"exclusive_running_deltas,omitempty"`
	BaselineRunning *types.TraceFrameRunningAccount      `json:"baseline_running_account,omitempty"`
	CurrentRunning  *types.TraceFrameRunningAccount      `json:"current_running_account,omitempty"`
	LockWaits       []types.TraceFrameLockWaitComparison `json:"lock_waits,omitempty"`
	LockWork        []types.TraceLockWorkComparison      `json:"lock_holder_work,omitempty"`
	WaitEvidence    []types.TraceFrameWaitEvidenceSide   `json:"wait_evidence,omitempty"`
	BaselineJoint   *types.TraceFrameJointAnalysis       `json:"baseline_joint_analysis,omitempty"`
	CurrentJoint    *types.TraceFrameJointAnalysis       `json:"current_joint_analysis,omitempty"`
	Missing         []string                             `json:"missing"`
}

type traceFrameRelation struct {
	Side     string                `json:"side"`
	Kind     string                `json:"kind"`
	Subject  string                `json:"subject"`
	Object   string                `json:"object"`
	Evidence string                `json:"observation_id"`
	Source   string                `json:"source"`
	Span     types.ObservationSpan `json:"span"`
}

func buildTraceFrameComparison(ctx *types.BusContext, result types.ToolResult, inputs [2]types.NativeMeasurementPairSide) *traceFrameComparisonEvidence {
	if ctx == nil || ctx.AnalysisIR == nil || ctx.Mutable == nil {
		return nil
	}
	pair, active := ctx.AnalysisIR.RequestModel.RequestedTraceFramePair()
	if !active || !pair.Baseline.HasWindow() || !pair.Current.HasWindow() {
		return nil
	}
	sides := ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile.Comparison.Sides()
	for i, input := range inputs {
		var p traceQueryParams
		if json.Unmarshal(input.Request, &p) != nil || (p.View != "window_stats" && p.View != "frame_root_cause_bundle") ||
			!types.RuntimeArtifactComparisonPathEqual(p.Path, sides[i].Path, ctx.RepoRoot) {
			return nil
		}
		start, _ := types.TraceComparisonTimeNS(p.TimeStart.Seconds())
		end, _ := types.TraceComparisonTimeNS(p.TimeEnd.Seconds())
		anchor := [2]types.TraceFrameAnchor{pair.Baseline, pair.Current}[i]
		if !anchor.MatchesWindow(p.PID.Int(), start, end) {
			return nil
		}
	}
	catalog := types.BuildRuntimeComparisonCatalog(ctx, result)
	window, states, phases, missing := catalog.FrameComparisonEvidence()
	evidence := &traceFrameComparisonEvidence{SelectionGrade: pair.SelectionStatus, Window: window, States: states, Phases: phases, Missing: missing}
	if verified := catalog.VerifiedFrameComparison(); verified != nil {
		evidence.LockWork = verified.LockWork
		evidence.BaselineRunning, evidence.CurrentRunning = verified.BaselineRunning, verified.CurrentRunning
		evidence.WaitEvidence = verified.WaitEvidence
		evidence.BaselineJoint, evidence.CurrentJoint = verified.BaselineJoint, verified.CurrentJoint
		evidence.SpanDeltas, evidence.RunningDeltas, evidence.LockWaits = verified.SpanDeltas, verified.RunningDeltas, verified.LockWaits
	}
	for i, input := range inputs {
		if !ctx.Mutable.CurrentNativeTracePublication(input.Result) {
			continue
		}
		role := [2]string{"baseline", "current"}[i]
		counts := make(map[string]int)
		for _, row := range input.Result.Observations {
			kind := row.Predicate
			if row.TraceRankSubjects != nil {
				kind = "ranked_candidate"
			}
			if kind != "ranked_candidate" && kind != "critical_blocking" && kind != "wakeup_chain_edge" {
				continue
			}
			if counts[kind] >= 2 || !catalog.HasFramePairObservation(row.ID) || row.Span.LineStart <= 0 {
				continue
			}
			counts[kind]++
			evidence.Relations = append(evidence.Relations, traceFrameRelation{
				Side: role, Kind: kind, Subject: row.Subject, Object: row.Object, Evidence: row.ID,
				Source: sides[i].Path, Span: row.Span,
			})
		}
		if ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.RequestsFrameCausality() && counts["wakeup_chain_edge"] == 0 {
			evidence.Missing = append(evidence.Missing, role+": source-backed wakeup relation")
		}
	}
	return evidence
}

// Keep citations beside the short cost comparison. Do not join the two
// captures by timestamp or promote a marker to an observed blocking edge.
func writeFrameEvidenceIndex(b *strings.Builder, frame *traceFrameComparisonEvidence) {
	b.WriteString("\nSelected-frame source lines (inclusive phases overlap).\n")
	for _, f := range frame.Phases {
		fmt.Fprintf(b, "%s baseline=%d-%d current=%d-%d\n", f.Metric,
			f.Baseline.StartLine, f.Baseline.EndLine, f.Current.StartLine, f.Current.EndLine)
	}
	for i, joint := range []*types.TraceFrameJointAnalysis{frame.BaselineJoint, frame.CurrentJoint} {
		role := [2]string{"baseline", "current"}[i]
		// Group spans only within one capture, participant and evidence kind.
		var labels []string
		lines := make(map[string][]string)
		add := func(label string, span types.ObservationSpan) {
			if span.LineStart <= 0 || span.LineEnd < span.LineStart {
				return
			}
			if lines[label] == nil {
				labels = append(labels, label)
			}
			lines[label] = append(lines[label], fmt.Sprintf("%d-%d", span.LineStart, span.LineEnd))
		}
		if joint != nil {
			for _, c := range joint.Candidates {
				add(fmt.Sprintf("tid=%d %s %s", c.TID, c.Mechanism, c.Admission), c.Evidence)
			}
		}
		for _, group := range frame.LockWaits {
			waits := [2][]types.TraceFrameLockWait{group.Baseline, group.Current}[i]
			for _, w := range waits {
				add(fmt.Sprintf("waiter=%d %s marker", w.WaiterTID, w.Kind), w.Span)
			}
		}
		for _, label := range labels {
			fmt.Fprintf(b, "%s %s=%s\n", role, label, strings.Join(slices.Compact(lines[label]), ","))
		}
	}
	writeFrameRelationCoverage(b, frame)
}

func writeTraceFrameComparison(b *strings.Builder, evidence *traceFrameComparisonEvidence) {
	b.WriteString("\nBound comparisons for the closed frames (target minus baseline).\n")
	if evidence.SelectionGrade != "" {
		fmt.Fprintf(b, "Match grade: %s.\n", evidence.SelectionGrade)
	}
	writeFact := func(f *types.TraceComparisonFact) {
		fmt.Fprintf(b, "- %s | baseline %s lines %d–%d | current %s lines %d–%d\n",
			f.Summary, f.Baseline.ID, f.Baseline.StartLine, f.Baseline.EndLine, f.Current.ID, f.Current.StartLine, f.Current.EndLine)
	}
	if evidence.Window != nil {
		b.WriteString("Window accounting only:\n")
		writeFact(evidence.Window)
	}
	if len(evidence.States) > 0 {
		b.WriteString("Whole-frame scheduler state differences, in investigation order. The first changes account for the direction of the frame duration difference. Opposing changes offset it. Locate these changes before widening to other phases or relationships.\n")
		for _, f := range evidence.States {
			writeFact(f)
		}
	}
	if len(evidence.SpanDeltas) == 0 {
		for _, f := range evidence.Phases[:min(6, len(evidence.Phases))] {
			writeFact(f)
		}
		if len(evidence.Phases) > 0 {
			b.WriteString("Internal phase values are inclusive. Nested phases share time and must not be added.\n")
		}
		if len(evidence.Phases) > 6 {
			fmt.Fprintf(b, "Additional bound phases in the artifact: %d.\n", len(evidence.Phases)-6)
		}
	}
	writeFrameRelationCoverage(b, evidence)
}

func writeFrameRelationCoverage(b *strings.Builder, evidence *traceFrameComparisonEvidence) {
	for _, row := range evidence.Relations {
		fmt.Fprintf(b, "- %s %s: %s → %s, native lines %d–%d, observation %s\n",
			row.Side, row.Kind, row.Subject, row.Object, row.Span.LineStart, row.Span.LineEnd, row.Evidence)
	}
	b.WriteString("Wakeup, overlap and ranked candidate rows describe their observed relation or candidate only. A frame-causal claim requires independent evidence.\n")
	if len(evidence.Missing) > 0 {
		fmt.Fprintf(b, "Uncovered in this pack: %s. Query only an uncovered fact required by the request.\n", strings.Join(evidence.Missing, ", "))
	} else {
		b.WriteString("The listed evidence is ready for reuse. Query only a specific additional fact required by the request.\n")
	}
}
