package tracequery

import "github.com/hanchaoqun/codrax/internal/types"

func (r Result) FrameDelaySections(start, end float64) []types.TraceFrameDelaySection {
	if r.nativeTargetTimeline == nil {
		return nil
	}
	tl := r.nativeTargetTimeline
	segments := [...]types.TraceFrameDelaySection{
		{Phase: "before_frame", StartTs: tl.Window.StartTs, EndTs: start},
		{Phase: "inside_frame", StartTs: start, EndTs: end},
		{Phase: "after_frame", StartTs: end, EndTs: tl.Window.EndTs},
	}
	var out []types.TraceFrameDelaySection
	for _, segment := range segments {
		lo, hi := segment.StartTs, segment.EndTs
		if lo < tl.Window.StartTs || hi > tl.Window.EndTs || hi <= lo {
			continue
		}
		for _, interval := range tl.Intervals {
			ms := (min(hi, interval.EndTs) - max(lo, interval.StartTs)) * 1000
			if ms <= 0 {
				continue
			}
			switch interval.State {
			case StateRunning:
				segment.RunningMs += ms
			case StateRunnable:
				segment.RunnableMs += ms
			case StateSSleep:
				segment.SleepMs += ms
			case StateDSleep:
				segment.DStateMs += ms
			case StateIOWait:
				segment.IOWaitMs += ms
			}
		}
		segment.UnknownMs = max((hi-lo)*1000-segment.RunningMs-segment.RunnableMs-segment.SleepMs-segment.DStateMs-segment.IOWaitMs, 0)
		out = append(out, segment)
	}
	return out
}
