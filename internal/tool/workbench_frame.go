package tool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func ValidateWorkbenchFrameRequest(req types.WorkbenchFrameRequest) error {
	if req.Schema != types.WorkbenchFrameSchema || req.InvestigationID == "" || req.Target.Frame == nil {
		return fmt.Errorf("invalid Workbench frame schema, investigation ID or target anchor")
	}
	if req.JankFramePeriodMS < 0 {
		return fmt.Errorf("jank frame period must be nonnegative")
	}
	if rule := req.ReplayRule; rule != nil && (rule.Kind != types.FrameThreadRunnableAtLeast || rule.ThresholdNS <= 0) {
		return fmt.Errorf("replay_rule requires kind %q and a positive threshold_ns", types.FrameThreadRunnableAtLeast)
	}
	if side := req.PairedTarget; side != nil &&
		(req.Baseline == nil || side.SourceID != req.Target.SourceID || side.SourceVersion != req.Target.SourceVersion ||
			side.Platform != req.Target.Platform || side.Search != req.Target.Search || side.Path != req.Target.Path ||
			side.Coverage != req.Target.Coverage || !sameWorkbenchFrame(side.Frame, req.Target.Frame)) {
		return fmt.Errorf("rebuilt comparison target must belong to the original target frame and source")
	}
	sides := []*types.WorkbenchFrameSide{&req.Target, req.Baseline, req.PairedTarget}
	for i := range req.BaselineAlternatives {
		side := &req.BaselineAlternatives[i]
		base := req.Baseline
		if side.Frame == nil || base == nil || side.SourceID != base.SourceID || side.SourceVersion != base.SourceVersion ||
			side.Path != base.Path || side.Platform != base.Platform || side.Search != base.Search || side.Coverage != base.Coverage {
			return fmt.Errorf("alternative baseline must identify a frame within the original baseline source and scope")
		}
		sides = append(sides, side)
	}
	for _, side := range sides {
		if side == nil {
			continue
		}
		if side.SourceID == "" || side.SourceVersion == "" || side.Platform == "" || side.Path == "" ||
			!side.Search.Valid() || !side.Coverage.Valid() {
			return fmt.Errorf("invalid Workbench frame source or scope")
		}
		if f := side.Frame; f != nil && (!f.HasWindow() || !side.Search.Contains(f.StartNS, f.EndNS) ||
			!side.Coverage.Contains(f.StartNS, f.EndNS)) {
			return fmt.Errorf("frame anchor falls outside the declared search or coverage")
		}
		if w := side.Window; w != nil && (!w.Valid() || w.Rule == "" || side.Frame == nil ||
			w.Rule != types.WorkbenchJankMarkerWindowRule && !w.Contains(side.Frame.StartNS, side.Frame.EndNS) || !side.Search.Contains(w.StartNS, w.EndNS) ||
			w.Coverage == "complete" && !side.Coverage.Contains(w.StartNS, w.EndNS)) {
			return fmt.Errorf("invalid Workbench analysis window")
		}
		for name, metric := range side.Metrics {
			if metric.Producer != "" && metric.Producer != "workbench_frame" {
				return fmt.Errorf("input metric %q must originate from the Workbench", name)
			}
			if name == "" || metric.Caliber == "" || metric.ValueNS != nil && (*metric.ValueNS < 0 || metric.EvidenceRef == "") ||
				metric.ValueNS == nil && metric.Reason == "" {
				return fmt.Errorf("invalid Workbench metric %q", name)
			}
		}
		for _, candidate := range side.Candidates {
			for _, wait := range candidate.ProducerWait {
				if !wait.Valid() || !side.Search.Contains(wait.StartNS, wait.EndNS) ||
					!side.Coverage.Contains(wait.StartNS, wait.EndNS) {
					return fmt.Errorf("invalid producer wait range")
				}
			}
		}
	}
	return nil
}

func workbenchScope(req types.WorkbenchFrameRequest) *types.RuntimeArtifactScopeProfile {
	return &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, Confidence: 1,
		Comparison: &types.RuntimeArtifactComparisonScope{Baseline: workbenchScopeSide(req.Baseline), Current: workbenchScopeSide(&req.Target)}}
}

func workbenchScopeSide(side *types.WorkbenchFrameSide) types.RuntimeArtifactComparisonSide {
	start, end := float64(side.Search.StartNS)/1e9, float64(side.Search.EndNS)/1e9
	return types.RuntimeArtifactComparisonSide{Path: side.Path, RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{
		TimeStart: &start, TimeEnd: &end, SourceQuote: side.Path}}
}

func workbenchIdentity(side types.WorkbenchFrameSide) types.WorkbenchFrameIdentity {
	return types.WorkbenchFrameIdentity{SourceID: side.SourceID, SourceVersion: side.SourceVersion, Search: side.Search, Frame: side.Frame}
}

func sameWorkbenchFrame(a, b *types.TraceFrameAnchor) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.MatchesWindow(b.TID, b.StartNS, b.EndNS)
}

func selectWorkbenchFrame(ctx context.Context, req types.WorkbenchFrameRequest) (types.WorkbenchFrameReceipt, [2]workbenchFrameWindows, error) {
	var windows [2]workbenchFrameWindows
	out := types.WorkbenchFrameReceipt{Schema: req.Schema, InvestigationID: req.InvestigationID,
		Target: workbenchIdentity(req.Target), Grade: "unverified", Reason: "target_point_unverified",
		Needed: make(map[string][]string)}
	if req.Baseline != nil {
		baseline := workbenchIdentity(*req.Baseline)
		baseline.Frame = nil
		out.Baseline, out.BaselineClue = &baseline, req.Baseline.Frame
	}
	readCatalog := func(side types.WorkbenchFrameSide, tid int, thread string) (tracequery.FrameCatalog, error) {
		start, end := max(side.Search.StartNS, side.Coverage.StartNS), side.Search.EndNS
		if side.Coverage.EndNS < end {
			end = side.Coverage.EndNS
		}
		return tracequery.StreamWorkbenchFrameCatalog(ctx, side.Path, tracequery.Query{
			PID: tid, Thread: thread, TimeStart: float64(start) / 1e9, TimeEnd: float64(end) / 1e9,
			TimeStartSet: true, TimeEndSet: true,
		}, side.Platform)
	}
	current, err := readCatalog(req.Target, req.Target.Frame.TID, "")
	if err != nil {
		return out, windows, err
	}
	frame, err := tracequery.FrameCatalogTarget(current, req.Target.Frame.ID)
	if err == nil && req.Target.Frame.MatchesWindow(frame.TID, int64(frame.StartNS), int64(frame.EndNS)) {
		out.Target.Verified = true
		windows[0] = workbenchObservedWindows(current, req.Target, out.Target.Frame)
		out.Reason = "target_point_verified"
		if req.Baseline != nil {
			baseline, err := readCatalog(*req.Baseline, 0, frame.Thread)
			if err != nil {
				return out, windows, err
			}
			baseline.Frames = slices.DeleteFunc(baseline.Frames, func(frame tracequery.FrameCatalogEntry) bool {
				start, end := int64(frame.StartNS), int64(frame.EndNS)
				return !req.Baseline.Search.Contains(start, end) || !req.Baseline.Coverage.Contains(start, end)
			})
			match, err := tracequery.MatchFrameCatalog(current, baseline, req.Target.Frame.ID, 5)
			out.Reason = "baseline_selection_unresolved"
			if clue := req.Baseline.Frame; clue != nil {
				observed, locateErr := tracequery.FrameCatalogTarget(baseline, clue.ID)
				if locateErr == nil && clue.MatchesWindow(observed.TID, int64(observed.StartNS), int64(observed.EndNS)) {
					out.Baseline.Frame, out.Baseline.Verified = clue, true
					out.Reason = "baseline_point_verified_without_correspondence"
				}
			}
			retainClue := out.Baseline.Verified && matchedWorkbenchStep(req.Target.Step, req.Baseline.Step)
			if !retainClue && err == nil && match.SelectedID != "" {
				pick := match.Candidates[0].Frame
				out.Baseline.Frame = &types.TraceFrameAnchor{ID: pick.Vsync, TID: pick.TID,
					StartNS: int64(pick.StartNS), EndNS: int64(pick.EndNS)}
				out.Baseline.Verified = true
				out.Grade, out.Reason = "reference_only", "native_frame_catalog_rank"
				out.Evidence = match.Candidates[0].Evidence
				if req.Baseline.Frame != nil && !sameWorkbenchFrame(out.Baseline.Frame, req.Baseline.Frame) {
					out.Reason = "native_frame_catalog_rank_replaced_workbench_clue"
				}
			}
			if out.Baseline.Verified {
				windows[1] = workbenchObservedWindows(baseline, *req.Baseline, out.Baseline.Frame)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return out, windows, err
	}
	return out, windows, nil
}

// Bind evidence only after the native catalog has resolved the actual frame identities.
func bindWorkbenchSelectedSources(req *types.WorkbenchFrameRequest, out *types.WorkbenchFrameReceipt, windows [2]workbenchFrameWindows) {
	for i, item := range []struct {
		role     string
		side     *types.WorkbenchFrameSide
		identity *types.WorkbenchFrameIdentity
	}{{"target", &req.Target, &out.Target}, {"baseline", req.Baseline, out.Baseline}} {
		if item.side == nil {
			continue
		}
		side := item.side
		if !item.identity.Verified || !sameWorkbenchFrame(side.Frame, item.identity.Frame) {
			caps := side.Facts["clip_frequency_caps"]
			*side = types.WorkbenchFrameSide{SourceID: side.SourceID, SourceVersion: side.SourceVersion,
				Path: side.Path, Platform: side.Platform, Search: side.Search, Coverage: side.Coverage,
				Frame: item.identity.Frame, WindowMissing: "selected_frame_requires_wide_window"}
			if caps != nil && item.identity.Verified {
				side.Facts = map[string]json.RawMessage{"clip_frequency_caps": caps}
			}
			if item.role == "target" {
				req.PairedTarget = nil
			}
			if !item.identity.Verified {
				out.Needed[item.role] = append(out.Needed[item.role], "frame_identity")
				continue
			}
			for i := range req.BaselineAlternatives {
				alternative := &req.BaselineAlternatives[i]
				if item.role == "baseline" && sameWorkbenchFrame(alternative.Frame, item.identity.Frame) {
					*side = *alternative
					break
				}
			}
		}
		w := windows[i]
		side.OriginalJankWindow = nil
		if i == 1 && w.jankEvent != nil && w.original != nil {
			original := &types.WorkbenchOriginalJankWindow{Window: *w.original}
			if side.Window != nil && *side.Window == *w.original {
				m := side.Metrics["main.running"]
				if m.Caliber == "workbench_main_scheduler" && m.Coverage == "complete" {
					original.MainRunningNS = m.ValueNS
				}
			}
			side.OriginalJankWindow = original
		}
		pairBaseline := i == 1 && req.PairedTarget != nil && side.Window != nil && w.common != nil && side.Window.Rule == w.common.Rule
		if pairBaseline {
			setWorkbenchMeasuredWindow(side, w.common)
		} else if w.observed {
			oldJank := side.Window != nil && (side.Window.Rule == "severity_fixed_periods_ending_at_do_frame_end" || side.Window.Rule == "jank_counter_or_actual_start_to_frame_end" || side.Window.Rule == types.WorkbenchJankMarkerWindowRule)
			switch {
			case w.jankEvent != nil || w.missing != "":
				setWorkbenchMeasuredWindow(side, w.original)
				side.WindowMissing = w.missing
			case oldJank:
				setWorkbenchMeasuredWindow(side, nil)
				side.WindowMissing = "jank_marker_unavailable"
			case side.WindowMissing == "legacy_jank_window_requires_remeasurement" || side.WindowMissing == "jank_marker_or_unique_same_frame_render_end_unavailable":
				reason := side.WindowMissing
				setWorkbenchMeasuredWindow(side, nil)
				side.WindowMissing = reason
			case !workbenchWindowReady(side) && w.original != nil:
				setWorkbenchMeasuredWindow(side, w.original)
			}
		}
		if !workbenchWindowReady(side) {
			out.Needed[item.role] = append(out.Needed[item.role], "wide_window")
		}
		acceptWorkbenchMetricCalibers(side)
		for _, name := range req.RequiredMetrics {
			if m := side.Metrics[name]; m.ValueNS == nil || m.Coverage != "complete" {
				out.Needed[item.role] = append(out.Needed[item.role], name)
			}
		}
	}
	if req.PairedTarget != nil {
		if w := windows[0]; w.observed && req.PairedTarget.Window != nil {
			switch req.PairedTarget.Window.Rule {
			case "previous_do_frame_end_to_do_frame_end":
				setWorkbenchMeasuredWindow(req.PairedTarget, w.common)
			case types.WorkbenchJankMarkerWindowRule, "severity_fixed_periods_ending_at_do_frame_end", "jank_counter_or_actual_start_to_frame_end":
				setWorkbenchMeasuredWindow(req.PairedTarget, w.original)
			}
		}
		acceptWorkbenchMetricCalibers(req.PairedTarget)
	}
	if out.Target.Verified && out.Baseline != nil && out.Baseline.Verified && matchedWorkbenchStep(req.Target.Step, req.Baseline.Step) {
		out.Grade, out.Reason = "matched", "unique_business_step_on_both_sides"
		out.StepEvidence = []string{req.Target.Step.EvidenceRef, req.Baseline.Step.EvidenceRef}
	}
	if workbenchWindowReady(&req.Target) && workbenchWindowReady(req.Baseline) &&
		req.Target.Window.Rule != req.Baseline.Window.Rule &&
		(!workbenchWindowReady(req.PairedTarget) || req.PairedTarget.Window.Rule != req.Baseline.Window.Rule) {
		out.Needed["target"] = append(out.Needed["target"], "common_wide_window")
		out.Needed["baseline"] = append(out.Needed["baseline"], "common_wide_window")
	}
	out.ReceiptID = workbenchReceiptID(*out)
}

// Keep conflicting imported values with their original evidence. A native
// follow-up is allowed to fill only the canonical metric on the selected side.
func acceptWorkbenchMetricCalibers(side *types.WorkbenchFrameSide) {
	for name, metric := range side.Metrics {
		var caliber string
		if _, known := workbenchStateNames[name]; known {
			caliber = "workbench_main_scheduler"
		} else if strings.HasPrefix(name, "function.") {
			caliber = "exclusive_running"
		} else {
			continue
		}
		if metric.Caliber == caliber {
			continue
		}
		if side.UnacceptedMetrics == nil {
			side.UnacceptedMetrics = make(map[string]types.WorkbenchFrameMetric)
		}
		side.UnacceptedMetrics[name] = metric
		side.Metrics[name] = types.WorkbenchFrameMetric{Caliber: caliber, Reason: "metric_caliber_mismatch"}
	}
}

func workbenchReceiptID(receipt types.WorkbenchFrameReceipt) string {
	receipt.ReceiptID = ""
	payload, _ := json.Marshal(receipt)
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func matchedWorkbenchStep(left, right *types.WorkbenchFrameStep) bool {
	return left != nil && right != nil && left.Matches == 1 && right.Matches == 1 &&
		left.Key != "" && left.Key == right.Key && left.EvidenceRef != "" && right.EvidenceRef != ""
}

func workbenchWindowReady(side *types.WorkbenchFrameSide) bool {
	return side != nil && side.Window != nil && side.Window.Coverage == "complete"
}

func PrepareWorkbenchFrame(ctx context.Context, req types.WorkbenchFrameRequest) (*types.NativeFrameSelection, error) {
	r, windows, err := selectWorkbenchFrame(ctx, req)
	if err != nil {
		return nil, err
	}
	if req.Baseline != nil {
		base := *req.Baseline
		req.Baseline = &base
	}
	bindWorkbenchSelectedSources(&req, &r, windows)
	if err := completeWorkbenchFrameGaps(ctx, &req, r, windows); err != nil {
		return nil, err
	}
	result := analyzeWorkbenchFrame(req, r)
	if err := collectWorkbenchPairedDifferences(ctx, &req, result); err != nil {
		return nil, err
	}
	f := req.Target.Frame
	if req.ReplayRule != nil || r.Target.Verified && f.EndNS-f.StartNS >= types.DefaultFrameThreadRunnableThresholdNS {
		rule := types.WorkbenchReplayRule{Kind: types.FrameThreadRunnableAtLeast, ThresholdNS: types.DefaultFrameThreadRunnableThresholdNS}
		if req.ReplayRule != nil {
			rule = *req.ReplayRule
		}
		replay, err := measureWorkbenchReplay(ctx, req.Target, r.Target.Verified, rule)
		if err != nil {
			return nil, err
		}
		if req.ReplayRule != nil || replay.Status == "confirmed" {
			result.Replay = replay
		}
	}
	selection := &types.NativeFrameSelection{Status: r.Grade, Workbench: result}
	if r.Baseline != nil {
		selection.Scope = workbenchScope(req)
	}
	if r.Baseline != nil && r.Target.Verified && r.Baseline.Verified {
		selection.Pair = &types.TraceFramePair{Current: *r.Target.Frame, Baseline: *r.Baseline.Frame, SelectionStatus: r.Grade}
	}
	return selection, nil
}

func measureWorkbenchReplay(ctx context.Context, side types.WorkbenchFrameSide, verified bool, rule types.WorkbenchReplayRule) (*types.WorkbenchFrameReplay, error) {
	f := side.Frame
	bounds := types.WorkbenchFrameRange{StartNS: f.StartNS, EndNS: f.EndNS}
	result := &types.WorkbenchFrameReplay{
		Schema: "frame-issue-replay/1", WorkbenchReplayRule: rule, Status: "insufficient",
		Seed: types.WorkbenchReplaySeed{SourceID: side.SourceID, SourceVersion: side.SourceVersion,
			Platform: side.Platform, FrameID: f.ID, ThreadID: f.TID, WorkbenchFrameRange: bounds},
	}
	switch strings.ToLower(side.Platform) {
	case "aosp", "android", "guest", "harmony", "openharmony":
	default:
		result.Reason = "unsupported_frame_platform_or_domain"
		return result, nil
	}
	if !verified {
		result.Reason = "frame_identity_unverified"
		return result, nil
	}
	scope := types.WorkbenchFrameRange{StartNS: max(side.Search.StartNS, side.Coverage.StartNS), EndNS: side.Search.EndNS}
	if side.Coverage.EndNS < scope.EndNS {
		scope.EndNS = side.Coverage.EndNS
	}
	events, err := tracequery.ReadWorkbenchSchedulerEvents(ctx, side.Path, f.TID, scope, true)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		result.Reason = fmt.Sprintf("scheduler_evidence_unavailable: %v", err)
		return result, nil
	}
	states := workbenchSchedulerStates(events, f.TID, bounds, nil)
	if states == nil {
		result.Reason = "scheduler_coverage_incomplete"
		return result, nil
	}
	measured := states["runnable"]
	result.MeasuredNS = &measured
	result.EvidenceRef = fmt.Sprintf("%s@%s#frame_id=%d,tid=%d,window_ns=%d-%d,main.runnable", side.SourceID, side.SourceVersion, f.ID, f.TID, bounds.StartNS, bounds.EndNS)
	result.Status = "excluded"
	if *result.MeasuredNS >= rule.ThresholdNS {
		result.Status = "confirmed"
	}
	return result, nil
}

func analyzeWorkbenchFrame(req types.WorkbenchFrameRequest, r types.WorkbenchFrameReceipt) *types.WorkbenchFrameResult {
	out := &types.WorkbenchFrameResult{Selection: r, Target: req.Target, PairedTarget: req.PairedTarget, Baseline: req.Baseline,
		Comparison: "single", Missing: make(map[string]string)}
	if r.Target.Verified && workbenchWindowReady(&req.Target) {
		n := req.Target.Window.EndNS - req.Target.Window.StartNS
		out.ThresholdNS = 1 + (n-1)/20
		out.Candidates = rankWorkbenchCandidates(req.Target.Candidates, out.ThresholdNS, req.Target.Window.WorkbenchFrameRange)
		for _, candidate := range out.Candidates {
			if candidate.Admission == "admitted" {
				out.Primary = &candidate
				break
			}
		}
	}
	for _, item := range []struct {
		role     string
		side     *types.WorkbenchFrameSide
		identity *types.WorkbenchFrameIdentity
	}{{"target", &req.Target, &r.Target}, {"baseline", req.Baseline, r.Baseline}} {
		if item.side == nil {
			continue
		}
		if !item.identity.Verified {
			out.Missing[item.role+".frame_identity"] = "frame_identity_unverified"
		}
		if !workbenchWindowReady(item.side) {
			out.Missing[item.role+".wide_window"] = fallbackWorkbenchReason(item.side.WindowMissing, "wide_window_unavailable")
		}
		for name := range item.side.UnacceptedMetrics {
			if item.side.Metrics[name].Reason == "metric_caliber_mismatch" {
				out.Missing[item.role+"."+name] = "metric_caliber_mismatch"
			}
		}
		for _, name := range req.RequiredMetrics {
			metric := item.side.Metrics[name]
			if metric.ValueNS == nil || metric.Coverage != "complete" {
				out.Missing[item.role+"."+name] = fallbackWorkbenchReason(metric.Reason, "measurement_missing")
			}
		}
	}
	if req.Baseline == nil {
		return out
	}
	targetSide := workbenchPairTarget(&req)
	out.Comparison = "incomparable"
	switch {
	case !r.Target.Verified || !r.Baseline.Verified:
		out.Reason = "frame_identity_unverified"
	case !workbenchWindowReady(targetSide):
		out.Reason = fallbackWorkbenchReason(targetSide.WindowMissing, "target_wide_window_unavailable")
	case !workbenchWindowReady(req.Baseline):
		out.Reason = fallbackWorkbenchReason(req.Baseline.WindowMissing, "baseline_wide_window_unavailable")
	case targetSide.Window.Rule != req.Baseline.Window.Rule:
		out.Reason = "wide_window_rule_mismatch"
	case r.Grade == "unverified":
		out.Reason = "frame_correspondence_unverified"
	default:
		out.Comparison = "descriptive"
		if r.Grade == "matched" {
			out.Comparison = "attribution_allowed"
			out.PairedPriority = workbenchPairedPriorityDifference(targetSide, req.Baseline)
		}
		out.Deltas = make(map[string]types.WorkbenchFrameDelta)
		for name, target := range targetSide.Metrics {
			if target.ValueNS == nil || target.Coverage != "complete" {
				out.Missing["target."+name] = fallbackWorkbenchReason(target.Reason, "measurement_missing_or_incomplete")
				continue
			}
			baseline, found := req.Baseline.Metrics[name]
			if found && (baseline.Caliber != target.Caliber || baseline.Reason == "metric_caliber_mismatch") {
				out.Missing["baseline."+name] = "metric_caliber_mismatch"
				continue
			}
			delta := types.WorkbenchFrameDelta{TargetNS: *target.ValueNS, Caliber: target.Caliber, BaselineStatus: "measured"}
			if baseline.ValueNS == nil || baseline.Coverage != "complete" {
				delta.BaselineStatus = "assumed_zero"
				delta.BaselineReason = fallbackWorkbenchReason(baseline.Reason, "measurement_missing_or_incomplete")
				out.Missing["baseline."+name] = delta.BaselineReason
			} else {
				delta.BaselineNS = *baseline.ValueNS
				if delta.BaselineNS == 0 {
					delta.BaselineStatus = "measured_zero"
				}
			}
			delta.DeltaNS = delta.TargetNS - delta.BaselineNS
			out.Deltas[name] = delta
		}
	}
	return out
}

func fallbackWorkbenchReason(reason, fallback string) string {
	if reason != "" {
		return reason
	}
	return fallback
}

func rankWorkbenchCandidates(input []types.WorkbenchFrameCandidate, threshold int64, window types.WorkbenchFrameRange) []types.WorkbenchFrameCandidate {
	out := append([]types.WorkbenchFrameCandidate(nil), input...)
	for i := range out {
		if len(out[i].ProducerWait) != 0 {
			out[i].ImpactNS = workbenchWaitUnion(out[i].ProducerWait, window)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ImpactNS > out[j].ImpactNS })
	seen := make(map[string]bool)
	for i := range out {
		c := &out[i]
		c.Admission = "supplementary"
		if !c.MechanismProven || c.EvidenceRef == "" || c.ImpactNS < threshold {
			continue
		}
		switch c.Mechanism {
		case "lock_contention", "lock_wait", "lock_blocking", "buffer_capacity", "bufferqueue_wait", "buffer_wait", "harmony_buffer_wait", "gpu_wait":
			if c.ImpactKind != "measured" || c.ResourceID == "" || c.StartEvidenceRef == "" || c.EndEvidenceRef == "" {
				continue
			}
		case "first_frame", "jit_compile", "shader_compile", "independent_video_layer", "host_presentation":
			if !c.CriticalPath {
				continue
			}
		}
		if c.ContributionID != "" && seen[c.ContributionID] {
			c.Admission = "duplicate"
			continue
		}
		if c.ContributionID != "" {
			seen[c.ContributionID] = true
		}
		c.Admission = "admitted"
	}
	return out
}

func workbenchWaitUnion(input []types.WorkbenchFrameRange, window types.WorkbenchFrameRange) int64 {
	ranges := append([]types.WorkbenchFrameRange(nil), input...)
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].StartNS < ranges[j].StartNS })
	var total int64
	end := window.StartNS
	for _, wait := range ranges {
		start := max(wait.StartNS, end)
		stop := wait.EndNS
		if stop > window.EndNS {
			stop = window.EndNS
		}
		if stop > start {
			total += stop - start
			end = stop
		}
	}
	return total
}
