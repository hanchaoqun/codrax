package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A new symbolic account can accompany a previously accepted total. Keep that
// total and its receipt when adding the native call detail.
func measureWorkbenchFunctions(ctx context.Context, idx *tracequery.Index, side *types.WorkbenchFrameSide, names []string, sleeps []tracequery.TimeWindow, periodMS float64) error {
	keys := make([]string, 0, len(names))
	for _, name := range names {
		keys = append(keys, strings.TrimPrefix(name, "function."))
	}
	measured, err := tracequery.MeasureWorkbenchFrameFunctions(ctx, idx, side, keys, sleeps)
	if err != nil {
		return err
	}
	var facts map[string]json.RawMessage
	if raw := side.Facts["codrax_functions"]; len(raw) > 0 {
		_ = json.Unmarshal(raw, &facts)
	}
	if facts == nil {
		facts = make(map[string]json.RawMessage)
	}
	updated := false
	for _, key := range keys {
		m := measured[key]
		metric := types.WorkbenchFrameMetric{Producer: "codrax_trace", Caliber: "exclusive_running", Reason: m.Reason}
		if m.Reason == "" {
			metric.ValueNS, metric.Coverage = &m.ExclusiveRunningNS, "complete"
			metric.EvidenceRef = fmt.Sprintf("%s#tid=%d,window_ns=%d-%d,function=%s,line=%d", side.Path, side.Frame.TID, side.Window.StartNS, side.Window.EndNS, key, m.Calls[0].Begin)
			raw, err := json.Marshal(m)
			if err != nil {
				return err
			}
			facts[key] = raw
			updated = true
		}
		previous := side.Metrics["function."+key]
		if previous.ValueNS == nil || previous.Coverage != "complete" {
			side.Metrics["function."+key] = metric
			if m.Reason == "" && periodMS > 0 && float64(m.ExclusiveRunningNS)/1e6 > periodMS {
				recordClosedFrameWork(side, key, m)
			}
		}
	}
	if updated {
		if side.Facts == nil {
			side.Facts = make(map[string]json.RawMessage)
		}
		data, err := json.Marshal(facts)
		if err != nil {
			return err
		}
		side.Facts["codrax_functions"] = data
	}
	return nil
}

// Only CPU work on the verified callback thread can by itself exceed its
// budget. A broad-window total may include other callbacks, delegated
// rendering or several symbols folded under a shared key.
func recordClosedFrameWork(side *types.WorkbenchFrameSide, key string, m *tracequery.WorkbenchFunctionMeasure) {
	switch strings.ToLower(side.Platform) {
	case "aosp", "android", "guest", "harmony", "openharmony":
	default:
		return
	}
	if side.ClosedRunningNS == nil || m.ExclusiveRunningNS > *side.ClosedRunningNS ||
		m.Breakdown.DistinctSymbols != 1 || m.Breakdown.TopSymbols[0].Name != key {
		return
	}
	first, last := m.Calls[0], m.Calls[len(m.Calls)-1]
	for _, call := range m.Calls {
		if call.TID != side.Frame.TID || call.StartNS < side.Frame.StartNS || call.EndNS > side.Frame.EndNS ||
			call.Begin <= 0 || call.End < call.Begin {
			return
		}
	}
	side.MeasuredFrameWork = append(side.MeasuredFrameWork, types.TraceCausalProjectionNode{
		TypeToken: "trace_span", SpanName: key, OnChainBasis: "self_deterministic_span",
		ChainRelevance: "on_chain", Causality: "self_deterministic", StateKind: "running",
		StartTs: float64(first.StartNS) / 1e9, EndTs: float64(last.EndNS) / 1e9,
		LineStart: first.Begin, LineEnd: last.End, ImpactMS: float64(m.ExclusiveRunningNS) / 1e6,
	})
}

// A referenced candidate names a group worth investigating; its numeric
// claims are not imported as a measured function total.
func workbenchFunctionGroups(side *types.WorkbenchFrameSide) []string {
	var keys []string
	for metricName, metric := range side.Metrics {
		if key, ok := strings.CutPrefix(metricName, "function."); ok && metric.ValueNS != nil && metric.Coverage == "complete" && metric.Caliber == "exclusive_running" {
			keys = append(keys, key)
		}
	}
	var candidates []struct {
		Function    string `json:"function"`
		EvidenceRef string `json:"evidence_ref"`
	}
	if raw := side.Facts["function_candidates"]; len(raw) > 0 && json.Unmarshal(raw, &candidates) == nil {
		for _, c := range candidates {
			if key := strings.TrimSpace(c.Function); key != "" && c.EvidenceRef != "" {
				keys = append(keys, key)
			}
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

// Look at the compact breakdown header without decoding the full call rows.
type workbenchFunctionHeader struct {
	Breakdown *tracequery.WorkbenchFunctionBreakdown `json:"breakdown"`
}

func workbenchKnownFunctionBreakdowns(side *types.WorkbenchFrameSide) map[string]workbenchFunctionHeader {
	var existing map[string]workbenchFunctionHeader
	if raw := side.Facts["codrax_functions"]; len(raw) > 0 {
		_ = json.Unmarshal(raw, &existing)
	}
	return existing
}

// A measured function or a referenced candidate can identify the group to
// investigate. Its symbolic attribution comes from the selected Trace window.
func workbenchQueryFunctionBreakdown(ctx *types.BusContext, idx *tracequery.Index, path string, q tracequery.Query) (*tracequery.WorkbenchQueryFunctionBreakdown, error) {
	if ctx == nil || ctx.AnalysisIR == nil || ctx.AnalysisIR.RequestModel.NativeFrameSelection == nil {
		return nil, nil
	}
	f := ctx.AnalysisIR.RequestModel.NativeFrameSelection.Workbench
	if f == nil || q.LineStart != 0 || q.LineEnd != 0 || q.TargetScope == tracequery.TargetScopeProcess {
		return nil, nil
	}
	for i, side := range []*types.WorkbenchFrameSide{&f.Target, f.PairedTarget, f.Baseline} {
		if !workbenchWindowReady(side) || side.Frame == nil || side.Frame.TID != q.PID ||
			(i == 2 && (f.Selection.Baseline == nil || !f.Selection.Baseline.Verified)) || (i != 2 && !f.Selection.Target.Verified) ||
			float64(side.Window.StartNS)/1e9 != q.TimeStart || float64(side.Window.EndNS)/1e9 != q.TimeEnd ||
			!types.RuntimeArtifactComparisonPathEqual(path, side.Path, ctx.RepoRoot) {
			continue
		}
		existing := workbenchKnownFunctionBreakdowns(side)
		var keys []string
		for _, key := range workbenchFunctionGroups(side) {
			if existing[key].Breakdown == nil {
				keys = append(keys, key)
			}
		}
		if len(keys) == 0 {
			return nil, nil
		}
		var sleeps []tracequery.TimeWindow
		workbenchSchedulerStates(idx.Events, side.Frame.TID, side.Window.WorkbenchFrameRange, &sleeps)
		measured, err := tracequery.MeasureWorkbenchFrameFunctions(traceQueryIndexContext(ctx), idx, side, keys, sleeps)
		if err != nil {
			return nil, err
		}
		groups := make(map[string]*tracequery.WorkbenchFunctionBreakdown)
		for key, m := range measured {
			if m.Breakdown != nil {
				groups[key] = m.Breakdown
			}
		}
		if len(groups) > 0 {
			return &tracequery.WorkbenchQueryFunctionBreakdown{Frame: *side.Frame, Groups: groups}, nil
		}
		return nil, nil
	}
	return nil, nil
}

func workbenchFunctionBreakdownObservations(result tracequery.Result, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	d := result.FrameFunctionBreakdown
	if d == nil {
		return nil
	}
	var out []types.ObservationRecord
	for _, key := range slices.Sorted(maps.Keys(d.Groups)) {
		group := d.Groups[key]
		data, _ := json.Marshal(group)
		refs := []string{ref.PayloadRef}
		for _, symbol := range group.TopSymbols {
			refs = append(refs, traceQueryObservationSupportRefs(ref, symbol.BeginLine, symbol.EndLine)...)
		}
		out = append(out, types.ObservationRecord{
			ID:     fmt.Sprintf("trace_query:%s#frame_function_breakdown:%s", scope, key),
			Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", Role: types.AnswerAggregateRoleSupportingCoverage, GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane: types.ObservationProvenanceArtifactSpan, SourceRef: ref, Span: types.ObservationSpan{StartTs: result.TimeStart, EndTs: result.TimeEnd},
			Predicate: "frame_function_breakdown", Subject: fmt.Sprintf("frame %d, TID %d", d.Frame.ID, d.Frame.TID), Object: key, Value: string(data),
			Summary: group.CompactText(), ObservedAt: at,
			SupportRefs: refs,
		})
	}
	return out
}
