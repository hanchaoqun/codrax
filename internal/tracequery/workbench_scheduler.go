package tracequery

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// WorkbenchSchedulerGap discards an unclosed episode whose CPU switch records conflict.
const WorkbenchSchedulerGap EventType = "workbench_scheduler_gap"

// ReadWorkbenchSchedulerEvents collects the selected thread's switch, wake and
// blocked-reason records without building a call tree or indexing every CPU.
// ParseLine still determines the typed event, the actual subject and wake success.
func ReadWorkbenchSchedulerEvents(ctx context.Context, path string, tid int, scope types.WorkbenchFrameRange, reconcileCPUs bool) ([]Event, error) {
	tidText := strconv.Itoa(tid)
	intern := newStringInterner()
	var events []Event
	runningCPU := make(map[int]int)
	threadRunning := false
	_, err := StreamAdmittedTraceTextLines(ctx, path, func(line AdmittedTraceTextLine) bool {
		if !strings.Contains(line.Text, "sched_") || !strings.Contains(line.Text, tidText) &&
			!(reconcileCPUs && strings.Contains(line.Text, "sched_switch:")) {
			return true
		}
		ev, ok := ParseLine(line.Number, line.Text, intern)
		if !ok {
			return true
		}
		ns := int64(math.Round(ev.Ts * 1e9))
		if ns < scope.StartNS || ns > scope.EndNS {
			return true
		}
		switch ev.Type {
		case EventSchedSwitch:
			if reconcileCPUs {
				prev, known := runningCPU[ev.CPU]
				if known && prev != ev.PrevPID && (prev == tid || ev.PrevPID == tid) ||
					ev.NextPID == tid && threadRunning && (!known || prev != tid) {
					events = append(events, Event{Type: WorkbenchSchedulerGap, Line: ev.Line, Ts: ev.Ts, CPU: ev.CPU})
					threadRunning = false
				}
				runningCPU[ev.CPU] = ev.NextPID
				if ev.NextPID == tid || ev.PrevPID == tid {
					threadRunning = ev.NextPID == tid
				}
			}
			if ev.NextPID != tid && ev.PrevPID != tid {
				return true
			}
		case EventSchedWaking, EventSchedWakeup, EventSchedBlockedReason:
			if ev.WakeePID != tid {
				return true
			}
		default:
			return true
		}
		events = append(events, ev)
		return true
	})
	return events, err
}
