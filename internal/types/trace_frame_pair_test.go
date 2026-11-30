package types

import "testing"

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
