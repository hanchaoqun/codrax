package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchPlanAndFinalizerUseMeasuredIOIntervals(t *testing.T) {
	window := types.WorkbenchFrameRange{StartNS: 1_000_000, EndNS: 10_000_000}
	side := func(id uint64, irqNS int64, endLine int) types.WorkbenchFrameSide {
		d := types.WorkbenchIOWaitBreakdown{WorkbenchFrameRange: window, TID: 17, Coverage: "complete",
			IRQSleepNS: irqNS, MarkedDNS: 1_000_000, TotalNS: irqNS + 1_000_000,
			Intervals: []types.WorkbenchIOInterval{
				{Kind: types.WorkbenchIOIRQSleep, WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: window.StartNS, EndNS: window.StartNS + irqNS},
					StartLine: 3, EndLine: endLine, Waker: "udk-irq-2", WakerTID: 99},
				{Kind: types.WorkbenchIOMarkedD, WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 7_000_000, EndNS: 8_000_000},
					StartLine: endLine + 1, EndLine: endLine + 2, BlockedReasonLine: endLine + 3, Caller: "wait_for_buffer"},
			},
		}
		side := types.WorkbenchFrameSide{
			SourceID: "sample", SourceVersion: "v1",
			Frame:  &types.TraceFrameAnchor{ID: id, TID: 17, StartNS: 7_500_000, EndNS: window.EndNS},
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: window, Rule: "test-window", Coverage: "complete"},
		}
		side.SetMeasuredIOIntervalBreakdown(&d)
		return side
	}
	base := side(2, 1_000_000, 32)
	frame := &types.WorkbenchFrameResult{
		Target: side(1, 4_000_000, 12), Baseline: &base, Comparison: "descriptive",
		Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{Verified: true}, Grade: "reference_only"},
	}
	for _, prompt := range []string{workbenchFrameInstructions(frame), frameFinalizerMeasurements(frame, nil, nil)} {
		for _, want := range []string{"IRQ-woken S: 1 intervals, 4.000 ms", "associated iowait D: 1 intervals, 1.000 ms in the analysis window, 0.500 ms overlapping", "5.000 ms of the 9.000 ms analysis window (55.56%)", "recorded waker udk-irq-2: 1 intervals, 4.000 ms", "recorded wait caller wait_for_buffer: 1 intervals, 1.000 ms", "IRQ-woken S +3.000 ms; associated iowait D +0.000 ms", "L3–32"} {
			if !strings.Contains(prompt, want) {
				t.Errorf("missing interval evidence %q", want)
			}
		}
		if strings.Contains(prompt, `"blocked_reason_line":`) {
			t.Error("full occurrence payload leaked into the model prompt")
		}
	}
	delete(base.Facts, types.WorkbenchIOWaitBreakdownFact)
	if strings.Contains(frameFinalizerMeasurements(frame, nil, nil), "same classification: IRQ-woken S") {
		t.Fatal("derived a component difference with an unmeasured baseline")
	}
}
