package types

import "testing"

func TestTraceFramePairNativeSelectorPrecedence(t *testing.T) {
	const declarations = "target frame doFrame 41: tid 7, window [10, 30) ns.\nbaseline frame doFrame 23: tid 8, window [40, 75) ns.\n"
	const selector = "target frame doFrame 41: comparison.target_frame_vsync=41, current.pid=7"
	for _, tc := range []struct {
		name, raw       string
		valid, selected bool
	}{
		{"declared pair", declarations, true, false},
		{"native selector", declarations + selector, true, true},
		{"wrong selector", declarations + "target frame doFrame 42: comparison.target_frame_vsync=42", false, false},
		{"inconsistent selector", declarations + "target frame doFrame 41: comparison.target_frame_vsync=42", false, false},
		{"two selectors", declarations + selector + "\n" + selector, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair, ok := ParseTraceFramePair(tc.raw)
			if ok != tc.valid || ok && (pair.NativeSelectionRequested != tc.selected || pair.BaselineSpecified == tc.selected || pair.Current.ID != 41) {
				t.Fatalf("frame pair = %+v, ok = %t", pair, ok)
			}
		})
	}
}

func TestTraceFramePairWindowOperands(t *testing.T) {
	baseline := TraceFrameAnchor{ID: 1812, TID: 64884, StartNS: 10, EndNS: 30}
	current := TraceFrameAnchor{ID: 1689, TID: 56888, StartNS: 40, EndNS: 70}
	pair := TraceFramePair{Baseline: baseline, Current: current}
	value := int64(30)
	operand := TraceComparisonMeasurement{Metric: "frame.window_duration", Caliber: "target_thread_state_partition", Coverage: "complete", StartLine: 7, EndLine: 30, Value: &value}
	wrongThread := operand
	wrongThread.ThreadID, wrongThread.StartNS, wrongThread.EndNS = 57081, current.StartNS, current.EndNS
	shortWindow := operand
	shortWindow.ThreadID, shortWindow.StartNS, shortWindow.EndNS = current.TID, current.StartNS, current.EndNS-1
	covered := operand
	covered.ThreadID, covered.StartNS, covered.EndNS = baseline.TID, baseline.StartNS, baseline.EndNS
	covered.QueryStartNS, covered.QueryEndNS = &baseline.StartNS, &baseline.EndNS
	catalog := RuntimeComparisonCatalog{
		Baseline: map[string]TraceComparisonMeasurement{"baseline": covered},
		Current:  map[string]TraceComparisonMeasurement{"peer": wrongThread, "short": shortWindow},
	}
	if refs := catalog.FrameWindowOperands(pair); refs != [2]string{"baseline", ""} {
		t.Fatalf("refs = %v, expected the baseline only", refs)
	}
	covered.ThreadID, covered.StartNS, covered.EndNS = current.TID, current.StartNS, current.EndNS
	catalog.Current["current"] = covered
	if refs := catalog.FrameWindowOperands(pair); refs != [2]string{"baseline", ""} {
		t.Fatalf("refs = %v, accepted an exact measurement from the wrong query window", refs)
	}
	covered.QueryStartNS, covered.QueryEndNS = &current.StartNS, &current.EndNS
	catalog.Current["current"] = covered
	if refs := catalog.FrameWindowOperands(pair); refs != [2]string{"baseline", "current"} {
		t.Fatalf("refs = %v, expected both frame windows", refs)
	}
}
