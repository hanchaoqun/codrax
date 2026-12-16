package tool

import (
	"fmt"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

const TraceFrameJointPredicate = "frame_joint_analysis"

func traceQueryJointFrameID(ctx *types.BusContext, p traceQueryParams, q tracequery.Query) *uint64 {
	if ctx == nil || ctx.AnalysisIR == nil {
		return nil
	}
	rm := ctx.AnalysisIR.RequestModel
	if pair, ok := rm.RequestedTraceFramePair(); ok {
		for i, side := range rm.RuntimeArtifactScopeProfile.Comparison.Sides() {
			if !types.RuntimeArtifactComparisonPathEqual(p.Path, side.Path, ctx.RepoRoot) {
				continue
			}
			frame := [2]types.TraceFrameAnchor{pair.Baseline, pair.Current}[i]
			window := frame
			if i == 1 && rm.NativeFrameSelection != nil {
				wide := rm.NativeFrameSelection.AnalysisWindow
				if start, end := wide.Seconds(); q.PID == wide.TID && q.TimeStart == start && q.TimeEnd == end {
					window = wide
				}
			}
			if start, end := window.Seconds(); window.HasWindow() && q.PID == window.TID && q.TimeStart == start && q.TimeEnd == end {
				return &frame.ID
			}
		}
		return nil
	}
	if pair, ok := types.ParseTraceFramePair(rm.RawRequest); ok && pair.Current.HasWindow() {
		frame := pair.Current
		if start, end := frame.Seconds(); q.PID == frame.TID && q.TimeStart == start && q.TimeEnd == end {
			return &frame.ID
		}
	}
	return nil
}

func traceQueryJointFrameObservation(joint *types.TraceFrameJointAnalysis, ref types.ObservationSourceRef, scope, at, payloadRef string) types.ObservationRecord {
	return types.ObservationRecord{
		ID: fmt.Sprintf("trace_query:%s#%s", scope, TraceFrameJointPredicate), Origin: types.AnswerEvidenceOriginRuntimeArtifact,
		Producer: "trace_query", Role: types.AnswerAggregateRoleSupportingCoverage, GroundingPolicy: types.ClaimGroundingHard,
		SourceRef: ref, Span: joint.AnalysisWindow, Subject: fmt.Sprintf("frame %d", joint.Frame.ID),
		Predicate: TraceFrameJointPredicate, Summary: fmt.Sprintf("Same-frame renderer TID %d, delegated main-thread Sleep %.3f ms, assessment %s", joint.RenderTID, float64(joint.DelegatedSleepNS)/1e6, joint.Assessment),
		SupportRefs: []string{payloadRef}, ObservedAt: at, Scope: scope, TraceFrameJoint: joint,
	}
}
