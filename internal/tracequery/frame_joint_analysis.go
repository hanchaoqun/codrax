package tracequery

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// MeasureFrameJointAnalysis keeps the native per-thread state partitions and
// ranks frame participants on one impact threshold. The declared analysis
// window can be wider than the doFrame marker used to establish identity.
func MeasureFrameJointAnalysis(idx *Index, q Query, result Result, vsync *uint64) *types.TraceFrameJointAnalysis {
	if q.PID <= 0 || q.TimeEnd <= q.TimeStart || !queryBoundedTimeStart(q) || !queryBoundedTimeEnd(q) ||
		result.nativeTargetTimeline == nil || result.nativeTargetTimeline.Thread.PID != q.PID {
		return nil
	}
	main := result.nativeTargetTimeline
	if main.Window.StartTs != q.TimeStart || main.Window.EndTs != q.TimeEnd {
		return nil
	}
	spanQ := Query{TimeStart: q.TimeStart, TimeEnd: q.TimeEnd, TimeStartSet: true, TimeEndSet: true, runCancel: q.runCancel}
	if main.Thread.TGID > 0 {
		spanQ.PID, spanQ.TargetScope = main.Thread.TGID, TargetScopeProcess
	}
	spans, _ := FindSpanWindows(idx, spanQ, len(idx.Events))
	var frames []TraceSpanSummary
	var id uint64
	for _, span := range spans {
		if span.Kind != "sync" || span.Thread.PID != q.PID || span.Thread.TGID <= 0 ||
			span.StartTs >= q.TimeEnd || span.EndTs <= q.TimeStart || span.EndTs <= span.StartTs {
			continue
		}
		// A selected VSync identifies its callback independently of the jank
		// window, which can end at DrawFrame before that callback closes.
		if vsync == nil && (span.StartTs < q.TimeStart || span.EndTs > q.TimeEnd) {
			continue
		}
		value, ok := strings.CutPrefix(span.Name, "Choreographer#doFrame ")
		if !ok || !isAllDigits(value) {
			continue
		}
		candidate, err := strconv.ParseUint(value, 10, 64)
		if err == nil && (vsync == nil || *vsync == candidate) {
			id = candidate
			frames = append(frames, span)
		}
	}
	if len(frames) != 1 {
		return nil
	}
	frame := frames[0]
	var tasks []TraceSpanSummary
	for _, span := range spans {
		if span.Kind != "sync" || span.SourcePath != frame.SourcePath || span.Thread.PID == q.PID ||
			span.Thread.TGID != frame.Thread.TGID || span.EndTs <= frame.StartTs || span.StartTs >= q.TimeEnd || span.EndTs <= span.StartTs {
			continue
		}
		marker := frameCatalogDrawID.FindStringSubmatch(span.Name)
		if len(marker) == 2 {
			if drawID, err := strconv.ParseUint(marker[1], 10, 64); err == nil && drawID == id {
				tasks = append(tasks, span)
			}
		}
	}
	if len(tasks) != 1 || q.runCancel.fired() {
		return nil
	}
	task := tasks[0]
	analysis := &types.TraceFrameJointAnalysis{
		Frame:          types.TraceFrameAnchor{ID: id, Marker: frame.Name, TID: q.PID, StartNS: jointTimeNS(frame.StartTs), EndNS: jointTimeNS(frame.EndTs)},
		AnalysisWindow: types.ObservationSpan{StartTs: q.TimeStart, EndTs: q.TimeEnd},
		RenderTask:     jointSpan(task), RenderTID: task.Thread.PID, Assessment: "render_scheduler_unavailable",
		MainStatesNS:      jointStateTotals(*main),
		ImpactThresholdNS: (jointTimeNS(q.TimeEnd) - jointTimeNS(q.TimeStart) + 19) / 20,
	}
	stampShaderCacheOutcomeSubcategories(spans, spans)
	analysis.MainWork = frameOperations(spans, frame, main.Intervals, false)
	if q.CollectPairedFrameSpans || vsync != nil {
		wakes := waitClosingWakeups(newChainQueryCache(idx, q.runCancel), main.Thread)
		analysis.PhaseWaits = framePhaseWaits(spans, frame, task.Thread.PID, main.Intervals, wakes)
		if len(analysis.PhaseWaits) > 0 {
			// Service threads may belong to a different process.
			peers, _ := FindSpanWindows(idx, Query{TimeStart: q.TimeStart, TimeEnd: q.TimeEnd, TimeStartSet: true, TimeEndSet: true, runCancel: q.runCancel}, len(idx.Events))
			bindFrameWakerLocks(analysis.PhaseWaits, peers, frame.SourcePath)
		}
	}
	for _, span := range spans {
		if span.Kind == "sync" && span.SourcePath == frame.SourcePath && span.Thread.TGID == frame.Thread.TGID &&
			span.SemanticClass == "jit_compile" && strings.HasPrefix(strings.ToLower(span.Name), "jit compiling ") {
			start, end := max(span.StartTs, q.TimeStart), min(span.EndTs, q.TimeEnd)
			if start < end {
				analysis.Mechanisms = append(analysis.Mechanisms, types.TraceFrameJointMechanism{Kind: "jit_compile", Scope: "analysis_window", TID: span.Thread.PID,
					Marker: span.Name, Evidence: jointSpan(span), InWindow: types.ObservationSpan{StartTs: start, EndTs: end}})
			}
		}
		if span.Kind != "sync" || span.Thread.PID != q.PID || span.SourcePath != frame.SourcePath ||
			span.StartLine <= frame.StartLine || span.EndLine >= frame.EndLine || !postAndWaitMarker.MatchString(span.Name) {
			continue
		}
		start, end := max(span.StartTs, task.StartTs, q.TimeStart), min(span.EndTs, task.EndTs, q.TimeEnd)
		if start < end {
			analysis.Handoffs = append(analysis.Handoffs, types.TraceFrameWaitHandoff{Wait: jointSpan(span), Overlap: types.ObservationSpan{StartTs: start, EndTs: end}})
		}
	}
	analysis.DelegatedSleep, analysis.DelegatedSleepNS = frameDelegatedSleep(main.Intervals, analysis.Handoffs)
	renderQ := Query{View: "frame_root_cause_bundle", PID: task.Thread.PID, TimeStart: task.StartTs, TimeEnd: task.EndTs, TimeStartSet: true, TimeEndSet: true,
		CollectPairedFrameSpans: true,
		CoreTopology:            q.CoreTopology, Limit: q.Limit, MaxDepth: q.MaxDepth, runCancel: q.runCancel}
	renderSpans := spans
	if task.EndTs > q.TimeEnd {
		renderSpans, _ = FindSpanWindows(idx, renderQ, len(idx.Events))
		stampShaderCacheOutcomeSubcategories(renderSpans, renderSpans)
	}
	for _, span := range renderSpans {
		if span.Kind != "sync" || span.Thread.PID != task.Thread.PID || span.SourcePath != task.SourcePath ||
			span.StartLine <= task.StartLine || span.EndLine >= task.EndLine || span.EndTs <= span.StartTs {
			continue
		}
		switch span.SemanticClass {
		case "shader_compile", "gc_pause":
			analysis.Mechanisms = append(analysis.Mechanisms, types.TraceFrameJointMechanism{Kind: frameOperationKind(span), Scope: "render_task",
				TID: span.Thread.PID, Marker: span.Name, Evidence: jointSpan(span), InWindow: jointSpan(span)})
		}
	}
	renderResult := Run(idx, renderQ)
	renderTimeline := renderResult.nativeTargetTimeline
	if renderResult.FrameRootCauseBundle == nil || renderTimeline == nil || renderTimeline.Thread.PID != task.Thread.PID ||
		renderTimeline.Window.StartTs != task.StartTs || renderTimeline.Window.EndTs != task.EndTs || q.runCancel.fired() {
		return analysis
	}
	analysis.RenderStatesNS = jointStateTotals(*renderTimeline)
	analysis.RenderWork = frameOperations(renderSpans, task, renderTimeline.Intervals, true)
	var running *float64
	if analysis.RenderStatesNS[string(StateUnknown)] == 0 {
		ms := float64(analysis.RenderStatesNS[string(StateRunning)]) / 1e6
		running = &ms
	}
	analysis.RenderRunning = types.SummarizeFrameSpanRunning(CollectPairedFrameSpans(idx, renderQ, renderResult), running)
	analysis.EffectiveStatesNS = make(map[string]int64)
	for state, ns := range analysis.MainStatesNS {
		analysis.EffectiveStatesNS[state] = ns
	}
	analysis.EffectiveStatesNS[string(StateSSleep)] -= analysis.DelegatedSleepNS
	for state, ns := range analysis.RenderStatesNS {
		analysis.EffectiveStatesNS[state] += ns
	}
	var mainRank []RootCauseRankItem
	if bundle := result.FrameRootCauseBundle; bundle != nil && bundle.RootCauseRank != nil {
		mainRank = bundle.RootCauseRank.Items
	}
	var renderRank []RootCauseRankItem
	if rank := renderResult.FrameRootCauseBundle.RootCauseRank; rank != nil {
		renderRank = rank.Items
	}
	analysis.Candidates = frameJointCandidates(analysis, mainRank, renderRank)
	analysis.Assessment = "insufficient_evidence"
	for _, candidate := range analysis.Candidates {
		if candidate.Admission == "admitted" {
			analysis.Assessment = "candidates_admitted"
			break
		}
	}
	return analysis
}

func jointTimeNS(ts float64) int64 { return int64(math.Round(ts * 1e9)) }

func jointSpan(span TraceSpanSummary) types.ObservationSpan {
	return types.ObservationSpan{StartTs: span.StartTs, EndTs: span.EndTs, LineStart: span.StartLine, LineEnd: span.EndLine}
}

func jointStateTotals(timeline TimelineResult) map[string]int64 {
	totals := make(map[string]int64)
	remaining := jointTimeNS(timeline.Window.EndTs) - jointTimeNS(timeline.Window.StartTs)
	for _, interval := range timeline.Intervals {
		if interval.State == StateUnknown {
			continue
		}
		ns := jointTimeNS(interval.EndTs) - jointTimeNS(interval.StartTs)
		totals[string(interval.State)] += ns
		remaining -= ns
	}
	totals[string(StateUnknown)] = max(0, remaining)
	return totals
}

func frameDelegatedSleep(intervals []Interval, handoffs []types.TraceFrameWaitHandoff) ([]types.ObservationSpan, int64) {
	var ranges []types.ObservationSpan
	for _, interval := range intervals {
		if interval.State != StateSSleep || interval.BlockedReasonIOWaitKnown && interval.BlockedReasonIOWait > 0 {
			continue
		}
		for _, handoff := range handoffs {
			start, end := max(interval.StartTs, handoff.Overlap.StartTs), min(interval.EndTs, handoff.Overlap.EndTs)
			if start < end {
				ranges = append(ranges, types.ObservationSpan{StartTs: start, EndTs: end, LineStart: interval.StartLine, LineEnd: interval.EndLine})
			}
		}
	}
	sort.SliceStable(ranges, func(i, j int) bool { return ranges[i].StartTs < ranges[j].StartTs })
	var total int64
	merged := ranges[:0]
	for _, span := range ranges {
		if n := len(merged); n > 0 && span.StartTs <= merged[n-1].EndTs {
			if span.EndTs > merged[n-1].EndTs {
				total += jointTimeNS(span.EndTs) - jointTimeNS(merged[n-1].EndTs)
				merged[n-1].EndTs, merged[n-1].LineEnd = span.EndTs, span.LineEnd
			}
			continue
		}
		merged = append(merged, span)
		total += jointTimeNS(span.EndTs) - jointTimeNS(span.StartTs)
	}
	return merged, total
}

func frameJointCandidates(analysis *types.TraceFrameJointAnalysis, main, render []RootCauseRankItem) []types.TraceFrameJointCandidate {
	var candidates []types.TraceFrameJointCandidate
	for side, items := range [2][]RootCauseRankItem{render, main} {
		for _, item := range items {
			if item.ChainRelevance != "on_chain" || item.Tier == "target_self_state" || item.EffectiveImpactMs <= 0 || item.LineStart <= 0 {
				continue
			}
			candidate := types.TraceFrameJointCandidate{Participant: [2]string{"render", "main"}[side], TID: item.Thread.PID,
				Mechanism: item.Type, Label: firstNonEmpty(item.SpanName, item.HolderSite, item.BlockingFromSite),
				ImpactNS: int64(math.Round(item.EffectiveImpactMs * 1e6)), Causality: item.Causality,
				Evidence:     types.ObservationSpan{StartTs: item.StartTs, EndTs: item.EndTs, LineStart: item.LineStart, LineEnd: item.LineEnd},
				WaitRelation: "unresolved", Admission: "admitted"}
			if item.SpanSubcategory == "shader_cache_hit" {
				candidate.Mechanism = item.SpanSubcategory
			}
			if candidate.ImpactNS < analysis.ImpactThresholdNS {
				candidate.Admission = "below_frame_threshold"
			}
			if item.EndTs > item.StartTs {
				candidate.WaitRelation = "outside_delegated_sleep"
				for _, wait := range analysis.DelegatedSleep {
					overlaps := item.StartTs < wait.EndTs && wait.StartTs < item.EndTs
					if overlaps && types.TraceMeasuredMarkerMechanism(item.Type) {
						overlaps = foldIntervalIntersectionMs(item.semanticMemberIntervals, []foldInterval{{start: wait.StartTs, end: wait.EndTs}}) > 0
					}
					if overlaps {
						candidate.WaitRelation = "overlaps_delegated_sleep"
						if side == 1 && (item.Thread.PID != analysis.Frame.TID || item.DominantState == string(StateSSleep)) {
							candidate.Admission = "delegated_dependency_overlap"
						}
						break
					}
				}
			}
			candidates = append(candidates, candidate)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].ImpactNS > candidates[j].ImpactNS
	})
	return candidates
}
