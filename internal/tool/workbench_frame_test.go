package tool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchFrameRecordedSelection(t *testing.T) {
	path := os.Getenv("CODRAX_TEST_WORKBENCH_4179")
	if path == "" {
		t.Skip("set CODRAX_TEST_WORKBENCH_4179 to the 4179 handoff with the original trace exports")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var request types.WorkbenchFrameRequest
	if err := json.Unmarshal(data, &request); err != nil {
		t.Fatal(err)
	}
	if err := ValidateWorkbenchFrameRequest(request); err != nil {
		t.Fatal(err)
	}
	selection, err := PrepareWorkbenchFrame(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	receipt := selection.Workbench.Selection
	if !receipt.Target.Verified || receipt.Target.Frame.ID != 4179 || receipt.Baseline == nil ||
		!receipt.Baseline.Verified || receipt.Baseline.Frame.ID != 4201 || receipt.BaselineClue == nil ||
		receipt.BaselineClue.ID != 3503 || receipt.Grade != "reference_only" || len(receipt.Needed["baseline"]) == 0 {
		t.Fatalf("selection = %+v; baseline = %+v", receipt, receipt.Baseline)
	}
	t.Logf("target=%s baseline=%s grade=%s reason=%s required=%v", *receipt.Target.Frame, *receipt.Baseline.Frame,
		receipt.Grade, receipt.Reason, receipt.Needed)
}

func TestWorkbenchFrameRecordedMetrics(t *testing.T) {
	dir := os.Getenv("CODRAX_TEST_WORKBENCH_4179_CONTINUATION")
	if dir == "" {
		t.Skip("set CODRAX_TEST_WORKBENCH_4179_CONTINUATION to the 4179 continuation fixtures and native results")
	}
	for _, tc := range []struct {
		name, comparison, baselineStatus string
		deltaNS                          int64
	}{
		{"measured", "descriptive", "measured", -434_000},
		{"no-window", "incomparable", "", 0},
		{"assumed-zero", "descriptive", "assumed_zero", 20_566_000},
		{"native", "descriptive", "measured", 17_159_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, "4179-"+tc.name+"-continue.json"))
			if err != nil {
				t.Fatal(err)
			}
			var request types.WorkbenchFrameRequest
			if err := json.Unmarshal(data, &request); err != nil {
				t.Fatal(err)
			}
			if err := ValidateWorkbenchFrameRequest(request); err != nil {
				t.Fatal(err)
			}
			var recorded struct {
				Selection types.WorkbenchFrameReceipt `json:"selection"`
			}
			if err := json.Unmarshal(data, &recorded); err != nil {
				t.Fatal(err)
			}
			result := analyzeWorkbenchFrame(request, recorded.Selection)
			delta, exists := result.Deltas["main.io"]
			if result.Comparison != tc.comparison || exists != (tc.baselineStatus != "") ||
				exists && (delta.BaselineStatus != tc.baselineStatus || delta.DeltaNS != tc.deltaNS) {
				t.Fatalf("comparison=%s delta=%+v", result.Comparison, delta)
			}
			foundBaselineIO := false
			for _, observation := range result.Observations() {
				if observation.Subject == "baseline frame 4201" && observation.Predicate == "main.io" {
					foundBaselineIO = observation.Producer == "workbench_frame" && observation.SourceRef.RawRef != ""
				}
			}
			if foundBaselineIO != (tc.baselineStatus == "measured") {
				t.Fatalf("baseline I/O observation availability = %v", foundBaselineIO)
			}
		})
	}
}

func TestWorkbenchFrameComparison(t *testing.T) {
	value := int64(20_566_000)
	zero := int64(0)
	higher := int64(21_000_000)
	target := &types.TraceFrameAnchor{ID: 4179, TID: 56888, StartNS: 2500620287000, EndNS: 2500623095000}
	baseline := &types.TraceFrameAnchor{ID: 4201, TID: 64884, StartNS: 2675009888000, EndNS: 2675011428000}
	window := func(start, end int64, rule string) *types.WorkbenchFrameWindow {
		return &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: start, EndNS: end},
			Rule: rule, Coverage: "complete"}
	}
	side := func(id string, frame *types.TraceFrameAnchor, wide *types.WorkbenchFrameWindow) types.WorkbenchFrameSide {
		return types.WorkbenchFrameSide{SourceID: id, SourceVersion: "fixture-v1", Platform: "aosp", Path: id + ".ftrace",
			Search: wide.WorkbenchFrameRange, Coverage: wide.WorkbenchFrameRange, Frame: frame, Window: wide}
	}
	metric := func(ns *int64, reason string) types.WorkbenchFrameMetric {
		return types.WorkbenchFrameMetric{ValueNS: ns, Caliber: "workbench-scheduler/1",
			Coverage: "complete", EvidenceRef: "fixture-evidence", Reason: reason}
	}
	for _, tc := range []struct {
		name, grade, status, baselineStatus, reason string
		baselineValue                               *int64
		noWindow                                    bool
		rebuilt                                     bool
		delta                                       int64
	}{
		{name: "measured", grade: "reference_only", status: "descriptive", baselineStatus: "measured", baselineValue: &higher, delta: value - higher},
		{name: "no window", grade: "reference_only", status: "incomparable", reason: "baseline_anchor_unavailable", noWindow: true},
		{name: "missing metric", grade: "reference_only", status: "descriptive", baselineStatus: "assumed_zero", delta: value},
		{name: "real zero", grade: "matched", status: "attribution_allowed", baselineStatus: "measured_zero", baselineValue: &zero, delta: value},
		{name: "rebuilt common window", grade: "reference_only", status: "descriptive", baselineStatus: "measured", baselineValue: &higher, rebuilt: true, delta: 2_000_000},
		{name: "unverified correspondence", grade: "unverified", status: "incomparable", reason: "frame_correspondence_unverified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := side("current", target, window(2500495095000, target.EndNS, "wide/1"))
			base := side("baseline", baseline, window(baseline.EndNS-128_000_000, baseline.EndNS, "wide/1"))
			current.Metrics = map[string]types.WorkbenchFrameMetric{"io_wait": metric(&value, "")}
			current.Candidates = []types.WorkbenchFrameCandidate{{Mechanism: "function_load", MechanismProven: true, ImpactNS: value, EvidenceRef: "original-window-call"}}
			base.Metrics = map[string]types.WorkbenchFrameMetric{"io_wait": metric(tc.baselineValue, "capture_event_unavailable")}
			if tc.noWindow {
				base.Window, base.WindowMissing = nil, "baseline_anchor_unavailable"
			}
			req := types.WorkbenchFrameRequest{Schema: types.WorkbenchFrameSchema, InvestigationID: "4179", Target: current, Baseline: &base}
			if tc.rebuilt {
				base.Window.Rule = "wide/2"
				paired := current
				paired.Candidates = nil
				paired.Window = window(current.Window.StartNS+5_000_000, target.EndNS, "wide/2")
				rebuilt := int64(23_000_000)
				paired.Metrics = map[string]types.WorkbenchFrameMetric{"io_wait": metric(&rebuilt, "")}
				req.PairedTarget = &paired
			}
			baseID := workbenchIdentity(base)
			receipt := types.WorkbenchFrameReceipt{Schema: req.Schema, InvestigationID: req.InvestigationID,
				Target: workbenchIdentity(current), Baseline: &baseID, Grade: tc.grade}
			receipt.Target.Verified, receipt.Baseline.Verified = true, true
			receipt.ReceiptID = workbenchReceiptID(receipt)
			if err := ValidateWorkbenchFrameRequest(req); err != nil {
				t.Fatal(err)
			}
			got := analyzeWorkbenchFrame(req, receipt)
			threshold := int64(6_400_000)
			if got.Comparison != tc.status || got.Reason != tc.reason || got.ThresholdNS != threshold ||
				got.Primary == nil || got.Primary.EvidenceRef != "original-window-call" {
				t.Fatalf("comparison = %+v", got)
			}
			delta, exists := got.Deltas["io_wait"]
			if exists != (tc.baselineStatus != "") || exists && (delta.DeltaNS != tc.delta || delta.BaselineStatus != tc.baselineStatus) {
				t.Fatalf("delta = %+v, exists=%v", delta, exists)
			}
		})
	}
}

func TestWorkbenchFrameCandidateAdmission(t *testing.T) {
	input := []types.WorkbenchFrameCandidate{
		{Mechanism: "jit_compile", ImpactNS: 25, MechanismProven: true, EvidenceRef: "process overlap"},
		{Mechanism: "cpu_supply", ImpactNS: 10, ImpactKind: "estimated", MechanismProven: true, EvidenceRef: "participating threads"},
		{Mechanism: "buffer_capacity", ImpactNS: 9, ImpactKind: "measured", MechanismProven: true, EvidenceRef: "wait"},
		{Mechanism: "function_load", ImpactNS: 7, MechanismProven: true, EvidenceRef: "call", ContributionID: "call:1"},
		{Mechanism: "function_load", ImpactNS: 6, MechanismProven: true, EvidenceRef: "call", ContributionID: "call:1"},
		{Mechanism: "gpu_wait", ImpactNS: 6, ImpactKind: "measured", MechanismProven: true, EvidenceRef: "wait", ResourceID: "fence", StartEvidenceRef: "block", EndEvidenceRef: "signal"},
		{Mechanism: "function_load", ImpactNS: 5, MechanismProven: true, EvidenceRef: "other call"},
		{Mechanism: "lock_contention", ImpactNS: 8, ImpactKind: "measured", MechanismProven: true, EvidenceRef: "owner name only"},
	}
	got := rankWorkbenchCandidates(input, 6, types.WorkbenchFrameRange{StartNS: 0, EndNS: 120})
	want := []string{"supplementary", "admitted", "supplementary", "supplementary", "admitted", "duplicate", "admitted", "supplementary"}
	for i, item := range got {
		if item.Admission != want[i] {
			t.Fatalf("%s = %s, want %s", item.Mechanism, item.Admission, want[i])
		}
	}
}

func TestWorkbenchFrameProducerWaitUnion(t *testing.T) {
	wait := []types.WorkbenchFrameRange{{StartNS: 0, EndNS: 2_013_000}, {StartNS: 1_000_000, EndNS: 2_989_000}}
	if actual := workbenchWaitUnion(wait, types.WorkbenchFrameRange{StartNS: 400_000, EndNS: 2_900_000}); actual != 2_500_000 {
		t.Fatalf("producer wait union = %d", actual)
	}
}

func TestWorkbenchFrameReselectedBaselineEvidence(t *testing.T) {
	old := &types.TraceFrameAnchor{ID: 3503, TID: 7, StartNS: 10, EndNS: 20}
	chosen := &types.TraceFrameAnchor{ID: 4201, TID: 7, StartNS: 40, EndNS: 60}
	scope := types.WorkbenchFrameRange{StartNS: 1, EndNS: 100}
	target := types.WorkbenchFrameSide{SourceID: "target", SourceVersion: "v1", Path: "target.trace", Platform: "aosp",
		Search: scope, Coverage: scope, Frame: old, Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: scope, Rule: "wide", Coverage: "complete"}}
	base := target
	base.SourceID, base.Path = "baseline", "baseline.trace"
	value := int64(5)
	base.Metrics = map[string]types.WorkbenchFrameMetric{"main.io": {ValueNS: &value, Caliber: "workbench_main_scheduler", Coverage: "complete", EvidenceRef: "old"}}
	base.Facts = map[string]json.RawMessage{"old": json.RawMessage("true")}
	base.Candidates = []types.WorkbenchFrameCandidate{{Mechanism: "old cause"}}
	base.Step = &types.WorkbenchFrameStep{Key: "old step"}
	for _, alternative := range []bool{false, true} {
		clue := base
		req := types.WorkbenchFrameRequest{Schema: types.WorkbenchFrameSchema, InvestigationID: "pair", Target: target, Baseline: &clue, RequiredMetrics: []string{"main.io"}}
		if alternative {
			exact := base
			exact.Frame, exact.Step, exact.Candidates, exact.Facts = chosen, nil, nil, nil
			exact.Metrics = map[string]types.WorkbenchFrameMetric{"main.io": {ValueNS: &value, Caliber: "workbench_main_scheduler", Coverage: "complete", EvidenceRef: "chosen"}}
			req.BaselineAlternatives = []types.WorkbenchFrameSide{exact}
			req.BaselineAlternatives[0].SourceVersion = "different-capture"
			if err := ValidateWorkbenchFrameRequest(req); err == nil {
				t.Fatal("accepted an alternative from a different capture")
			}
			req.BaselineAlternatives[0].SourceVersion = base.SourceVersion
		}
		if err := ValidateWorkbenchFrameRequest(req); err != nil {
			t.Fatal(err)
		}
		left, right := workbenchIdentity(target), workbenchIdentity(base)
		left.Verified, right.Verified, right.Frame = true, true, chosen
		receipt := types.WorkbenchFrameReceipt{Target: left, Baseline: &right, BaselineClue: old, Grade: "reference_only", Needed: make(map[string][]string)}
		bindWorkbenchSelectedSources(&req, &receipt, [2]workbenchFrameWindows{})
		got := analyzeWorkbenchFrame(req, receipt)
		if got.Baseline.Frame != chosen || got.Selection.BaselineClue != old || got.Target.Window != target.Window ||
			len(got.Baseline.Candidates) != 0 || len(got.Baseline.Facts) != 0 || got.Baseline.Step != nil {
			t.Fatalf("invalid evidence after reselecting baseline: %+v", got)
		}
		if alternative {
			if got.Baseline.Metrics["main.io"].EvidenceRef != "chosen" || len(receipt.Needed["baseline"]) != 0 {
				t.Fatalf("exact baseline evidence was not reused: %+v", got.Baseline)
			}
		} else if got.Baseline.Window != nil || len(got.Baseline.Metrics) != 0 || got.Missing["baseline.main.io"] == "" || got.Missing["baseline.wide_window"] == "" {
			t.Fatalf("old baseline evidence survived or missing checks were omitted: %+v", got)
		}
	}
}

func TestWorkbenchFrameSelectedBusinessStep(t *testing.T) {
	side := func(name string, first uint64) types.WorkbenchFrameSide {
		path := filepath.Join(t.TempDir(), name+".ftrace")
		var trace strings.Builder
		for i, ms := range []int{100, 110, 200, 210, 220} {
			fmt.Fprintf(&trace, "app-7 (7) [000] .... 1.%03d000: tracing_mark_write: B|7|Choreographer#doFrame %d\n", ms, first+uint64(i))
			fmt.Fprintf(&trace, "app-7 (7) [000] .... 1.%03d000: tracing_mark_write: B|7|traversal\n", ms+1)
			fmt.Fprintf(&trace, "app-7 (7) [000] .... 1.%03d000: tracing_mark_write: E|7\n", ms+2)
			fmt.Fprintf(&trace, "app-7 (7) [000] .... 1.%03d000: tracing_mark_write: E|7\n", ms+3)
		}
		if err := os.WriteFile(path, []byte(trace.String()), 0600); err != nil {
			t.Fatal(err)
		}
		scope := types.WorkbenchFrameRange{StartNS: 1_000_000_000, EndNS: 1_300_000_000}
		return types.WorkbenchFrameSide{SourceID: name, SourceVersion: "v1", Path: path, Platform: "aosp", Search: scope, Coverage: scope,
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: scope, Rule: "wide", Coverage: "complete"}}
	}
	target, baseSource := side("target", 100), side("baseline", 900)
	target.Frame = &types.TraceFrameAnchor{ID: 102, TID: 7, StartNS: 1_200_000_000, EndNS: 1_203_000_000}
	clue := &types.TraceFrameAnchor{ID: 901, TID: 7, StartNS: 1_110_000_000, EndNS: 1_113_000_000}
	pick := &types.TraceFrameAnchor{ID: 902, TID: 7, StartNS: 1_200_000_000, EndNS: 1_203_000_000}
	targetStep := &types.WorkbenchFrameStep{Key: "open.detail", Matches: 1, EvidenceRef: "target/step"}
	baseStep := &types.WorkbenchFrameStep{Key: targetStep.Key, Matches: 1, EvidenceRef: "baseline/clue"}
	selectedStep := &types.WorkbenchFrameStep{Key: targetStep.Key, Matches: 1, EvidenceRef: "baseline/pick"}
	for _, tc := range []struct {
		name        string
		selected    *types.TraceFrameAnchor
		alternative *types.WorkbenchFrameStep
		wantRef     string
	}{
		{name: "original verified clue", selected: clue, wantRef: baseStep.EvidenceRef},
		{name: "verified replacement", selected: pick, alternative: selectedStep, wantRef: selectedStep.EvidenceRef},
		{name: "replacement without proof", selected: pick},
		{name: "ambiguous step", selected: pick, alternative: &types.WorkbenchFrameStep{Key: targetStep.Key, Matches: 2, EvidenceRef: "two"}},
		{name: "different step", selected: pick, alternative: &types.WorkbenchFrameStep{Key: "other", Matches: 1, EvidenceRef: "other"}},
		{name: "no source evidence", selected: pick, alternative: &types.WorkbenchFrameStep{Key: targetStep.Key, Matches: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, alternate := baseSource, baseSource
			base.Frame, alternate.Frame, alternate.Step = clue, pick, tc.alternative
			target.Step = targetStep
			if tc.selected == clue {
				base.Step = baseStep
			}
			req := types.WorkbenchFrameRequest{
				Schema: types.WorkbenchFrameSchema, InvestigationID: "steps", Target: target, Baseline: &base,
				BaselineAlternatives: []types.WorkbenchFrameSide{alternate},
			}
			if err := ValidateWorkbenchFrameRequest(req); err != nil {
				t.Fatal(err)
			}
			result, err := PrepareWorkbenchFrame(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			r := result.Workbench.Selection
			if tc.wantRef == "" {
				if r.Grade != "reference_only" || r.Reason != "native_frame_catalog_rank_replaced_workbench_clue" ||
					result.Workbench.Comparison != "descriptive" || len(r.StepEvidence) != 0 {
					t.Fatalf("unproven correspondence: %+v", r)
				}
			} else if r.Grade != "matched" || r.Reason != "unique_business_step_on_both_sides" ||
				result.Workbench.Comparison != "attribution_allowed" || len(r.StepEvidence) != 2 ||
				r.StepEvidence[0] != targetStep.EvidenceRef || r.StepEvidence[1] != tc.wantRef {
				t.Fatalf("incorrect evidence for selected baseline: %+v", r)
			}
			if !sameWorkbenchFrame(r.BaselineClue, clue) || !sameWorkbenchFrame(r.Baseline.Frame, tc.selected) || r.ReceiptID != workbenchReceiptID(r) {
				t.Fatalf("selection identity changed: %+v", r)
			}
		})
	}
}

func TestWorkbenchFrameReturnsWeakReferencePair(t *testing.T) {
	dir := t.TempDir()
	scope := types.WorkbenchFrameRange{StartNS: 1_000_000_000, EndNS: 1_030_000_000}
	write := func(name string, first int) types.WorkbenchFrameSide {
		t.Helper()
		path := filepath.Join(dir, name+".ftrace")
		trace := fmt.Sprintf("app-7 (7) [000] .... 1.000: tracing_mark_write: B|7|Choreographer#doFrame %d\napp-7 (7) [000] .... 1.003: tracing_mark_write: E|7\napp-7 (7) [000] .... 1.010: tracing_mark_write: B|7|Choreographer#doFrame %d\napp-7 (7) [000] .... 1.013: tracing_mark_write: E|7\n", first, first+1)
		if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
			t.Fatal(err)
		}
		return types.WorkbenchFrameSide{SourceID: name, SourceVersion: "v1", Path: path, Platform: "aosp", Search: scope, Coverage: scope}
	}
	target, baseline := write("target", 10), write("baseline", 100)
	target.Frame = &types.TraceFrameAnchor{ID: 11, TID: 7, StartNS: 1_010_000_000, EndNS: 1_013_000_000}
	req := types.WorkbenchFrameRequest{Schema: types.WorkbenchFrameSchema, InvestigationID: "weak-reference", Target: target, Baseline: &baseline}
	got, err := PrepareWorkbenchFrame(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pair == nil || got.Pair.Current.ID != 11 || got.Pair.Baseline.ID != 101 || got.Pair.SelectionStatus != "reference_only" {
		t.Fatalf("missing workbench reference pair: %+v", got.Pair)
	}
	receipt := got.Workbench.Selection
	if receipt.Grade != "reference_only" || !receipt.Baseline.Verified || receipt.Evidence["local_points"] != 0 || got.Workbench.Comparison != "descriptive" {
		t.Fatalf("weak pair must be verified on both traces and compared as a reference: %+v, comparison=%s", receipt, got.Workbench.Comparison)
	}
}

func TestWorkbenchFrameSingleRequestVerifiesTrace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "single.ftrace")
	if err := os.WriteFile(path, []byte("app-7 (7) [000] .... 1.000: tracing_mark_write: B|7|Choreographer#doFrame 9\napp-7 (7) [000] .... 1.003: tracing_mark_write: E|7\n"), 0600); err != nil {
		t.Fatal(err)
	}
	scope := types.WorkbenchFrameRange{StartNS: 900_000_000, EndNS: 1_004_000_000}
	req := types.WorkbenchFrameRequest{Schema: types.WorkbenchFrameSchema, InvestigationID: "single", Target: types.WorkbenchFrameSide{
		SourceID: "target", SourceVersion: "v1", Path: path, Platform: "aosp", Search: scope, Coverage: scope,
		Frame:  &types.TraceFrameAnchor{ID: 9, TID: 7, StartNS: 1_000_000_000, EndNS: 1_003_000_000},
		Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: scope, Rule: "original", Coverage: "complete"},
	}}
	value := int64(200)
	req.Target.Metrics = map[string]types.WorkbenchFrameMetric{"main.io": {ValueNS: &value, Coverage: "complete", EvidenceRef: "target-ref", Caliber: "workbench_main_scheduler"}}
	if err := ValidateWorkbenchFrameRequest(req); err != nil {
		t.Fatal(err)
	}
	got, err := PrepareWorkbenchFrame(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Workbench.Selection.Target.Verified || len(got.Workbench.Observations()) != 1 || got.Workbench.Comparison != "single" {
		t.Fatalf("independent single-frame read failed: %+v", got.Workbench)
	}
	m := req.Target.Metrics["main.io"]
	m.Producer = "codrax_trace"
	req.Target.Metrics["main.io"] = m
	if err := ValidateWorkbenchFrameRequest(req); err == nil {
		t.Fatal("input was allowed to claim a locally computed measurement")
	}
	got.Workbench.Target.Metrics["main.io"] = m
	if obs := got.Workbench.Observations(); obs[0].Producer != "codrax_trace" {
		t.Fatalf("local measurement lost its origin: %+v", obs)
	}
	m.Producer = ""
	req.Target.Metrics["main.io"] = m
	req.Target.Frame.ID = 99
	got, err = PrepareWorkbenchFrame(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Workbench.Selection.Target.Verified || len(got.Workbench.Target.Metrics) != 0 || got.Workbench.Missing["target.frame_identity"] == "" {
		t.Fatalf("evidence from an unverified frame admitted: %+v", got.Workbench)
	}
}

func TestWorkbenchFrameCaliberMismatchRetainsAudit(t *testing.T) {
	v := int64(100)
	userMetric := types.WorkbenchFrameMetric{ValueNS: &v, Coverage: "complete", Caliber: "generic_wall", EvidenceRef: "old-meaning"}
	request := types.WorkbenchFrameRequest{RequiredMetrics: []string{"main.io", "function.measure"}, Target: types.WorkbenchFrameSide{
		Frame:   &types.TraceFrameAnchor{ID: 9, TID: 7, StartNS: 100, EndNS: 200},
		Window:  &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 100, EndNS: 200}, Rule: "test", Coverage: "complete"},
		Metrics: map[string]types.WorkbenchFrameMetric{"main.io": userMetric, "function.measure": userMetric},
	}}
	id := workbenchIdentity(request.Target)
	id.Verified = true
	receipt := types.WorkbenchFrameReceipt{Target: id, Needed: make(map[string][]string)}
	bindWorkbenchSelectedSources(&request, &receipt, [2]workbenchFrameWindows{})
	got := analyzeWorkbenchFrame(request, receipt)
	for _, name := range request.RequiredMetrics {
		raw := got.Target.UnacceptedMetrics[name]
		if raw.ValueNS != &v || raw.EvidenceRef != userMetric.EvidenceRef || raw.Caliber != "generic_wall" ||
			got.Missing["target."+name] != "metric_caliber_mismatch" || got.Target.Metrics[name].ValueNS != nil {
			t.Fatalf("mismatched %s metric accepted or original record discarded: %+v", name, got)
		}
	}
	if len(receipt.Needed["target"]) != 2 || len(got.Observations()) != 0 {
		t.Fatalf("mismatched evidence admitted: %+v", got)
	}
	base := request.Target
	base.UnacceptedMetrics = nil
	base.Metrics = map[string]types.WorkbenchFrameMetric{"main.io": userMetric}
	request.Target.Metrics = map[string]types.WorkbenchFrameMetric{"main.io": {ValueNS: &v, Coverage: "complete", Caliber: "workbench_main_scheduler", EvidenceRef: "accepted"}}
	request.Baseline = &base
	request.RequiredMetrics = nil
	receipt.Baseline = &id
	receipt.Grade = "reference_only"
	bindWorkbenchSelectedSources(&request, &receipt, [2]workbenchFrameWindows{})
	got = analyzeWorkbenchFrame(request, receipt)
	if _, exists := got.Deltas["main.io"]; exists || got.Missing["baseline.main.io"] != "metric_caliber_mismatch" {
		t.Fatalf("mismatched optional metric became an assumed-zero difference: %+v", got)
	}
}
