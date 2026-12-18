package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC414IOComparisonRequiresSameWindowDefinition(t *testing.T) {
	side := func(rule string) types.WorkbenchFrameSide {
		window := types.WorkbenchFrameRange{StartNS: 1, EndNS: 5000001}
		s := types.WorkbenchFrameSide{
			Frame:  &types.TraceFrameAnchor{ID: 1, TID: 17, StartNS: 2, EndNS: window.EndNS},
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: window, Rule: rule, Coverage: "complete"},
		}
		s.SetMeasuredIOIntervalBreakdown(&types.WorkbenchIOWaitBreakdown{WorkbenchFrameRange: window, Coverage: "complete", TID: 17})
		return s
	}
	baseline, paired := side("callback"), side("callback")
	frame := &types.WorkbenchFrameResult{Target: side("jank"), Baseline: &baseline, Comparison: "descriptive",
		Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{Verified: true}}}
	check := func(want int) {
		t.Helper()
		for _, prompt := range []string{workbenchFrameInstructions(frame), frameFinalizerMeasurements(frame, nil, nil)} {
			if got := strings.Count(prompt, "I/O interval attribution, target minus baseline"); got != want {
				t.Errorf("comparison count %d, want %d", got, want)
			}
		}
	}
	check(0)
	frame.PairedTarget = &paired
	check(1)
	frame.Selection.Baseline.Verified = false
	check(0)
	frame.Selection.Baseline.Verified = true
	paired.Window.Coverage = "incomplete"
	check(0)
	paired.Window = nil
	check(0)
}
