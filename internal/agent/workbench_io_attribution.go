package agent

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracefence"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Both planning and finalization see the same projection. The receipt retains
// each interval's clipped bounds, wake event and associated blocked reason.
func appendWorkbenchIOAttribution(b *strings.Builder, side *types.WorkbenchFrameSide) {
	d := side.IOIntervalBreakdown()
	if d == nil {
		return
	}
	windowNS := d.EndNS - d.StartNS
	fmt.Fprintf(b, "Main-thread I/O interval attribution for TID %d, coverage %s, classified intervals total %.3f ms of the %.3f ms analysis window (%.2f%%).\n",
		d.TID, d.Coverage, float64(d.TotalNS)/1e6, float64(windowNS)/1e6, 100*float64(d.TotalNS)/float64(windowNS))
	for _, group := range []struct {
		kind   string
		label  string
		source string
	}{{types.WorkbenchIOIRQSleep, "IRQ-woken S", "recorded waker"}, {types.WorkbenchIOMarkedD, "associated iowait D", tracefence.RecordedWaitEN + " caller"}} {
		summary := d.SummarizeKind(group.kind, side.Frame.StartNS, side.Frame.EndNS)
		fmt.Fprintf(b, "  %s: %d intervals, %.3f ms in the analysis window, %.3f ms overlapping the closed frame",
			group.label, summary.Count, float64(summary.TotalNS)/1e6, float64(summary.OverlapNS)/1e6)
		if example := summary.Longest; example != nil {
			fmt.Fprintf(b, "; longest [%.9f, %.9f) s, L%d–%d", float64(example.StartNS)/1e9, float64(example.EndNS)/1e9, example.StartLine, example.EndLine)
			if example.Waker != "" {
				fmt.Fprintf(b, ", woken by %s (TID %d)", example.Waker, example.WakerTID)
			}
			if example.BlockedReasonLine > 0 {
				fmt.Fprintf(b, ", blocked reason L%d, caller %s", example.BlockedReasonLine, example.Caller)
			}
		}
		b.WriteString(".\n")
		for _, part := range summary.Sources {
			fmt.Fprintf(b, "    %s %s: %d intervals, %.3f ms.\n", group.source, part.Name, part.Count, float64(part.TotalNS)/1e6)
		}
	}
}

func appendWorkbenchIOComparison(b *strings.Builder, frame *types.WorkbenchFrameResult) {
	if frame == nil || !frame.Selection.Target.Verified || frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified ||
		frame.Baseline == nil || frame.Baseline.Window == nil || frame.Baseline.Window.Rule == "" ||
		(frame.Comparison != "descriptive" && frame.Comparison != "attribution_allowed") {
		return
	}
	target := &frame.Target
	if frame.PairedTarget != nil {
		target = frame.PairedTarget
	}
	if target.Window == nil || target.Window.Rule != frame.Baseline.Window.Rule ||
		target.Window.Coverage != "complete" || frame.Baseline.Window.Coverage != "complete" {
		return
	}
	left, right := target.IOIntervalBreakdown(), frame.Baseline.IOIntervalBreakdown()
	if left == nil || right == nil || left.Coverage != "complete" || right.Coverage != "complete" {
		return
	}
	fmt.Fprintf(b, "I/O interval attribution, target minus baseline, same classification: IRQ-woken S %+.3f ms; associated iowait D %+.3f ms; total %+.3f ms.\n",
		float64(left.IRQSleepNS-right.IRQSleepNS)/1e6, float64(left.MarkedDNS-right.MarkedDNS)/1e6, float64(left.TotalNS-right.TotalNS)/1e6)
}
