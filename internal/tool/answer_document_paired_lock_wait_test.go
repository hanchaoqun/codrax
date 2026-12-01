package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestPairedLockWaitRejectsCandidateAsActualWait(t *testing.T) {
	baseline, current, delta := 7.325, 29.775, 22.450
	e := &types.TraceFrameComparisonEvidence{LockWaits: []types.TraceFrameLockWaitComparison{{
		Path: []string{"layout", "monitor_contention: AssetManager"},
		Baseline: []types.TraceFrameLockWait{{WaiterTID: 10910, WaitMs: &baseline, Holder: &types.TraceFrameLockHolderEvidence{
			TID: 11673, Source: "wakeup_edge", RunningMs: 4.485, RunnableMs: 0.228, SleepMs: 1.283, DStateMs: 1.329, IOWaitMs: 1.329,
		}}},
		Current: []types.TraceFrameLockWait{{WaiterTID: 11621, WaitMs: &current, Holder: &types.TraceFrameLockHolderEvidence{
			TID: 12343, Source: "wakeup_edge", RunningMs: 15.755, RunnableMs: 1.413, SleepMs: 2.592, DStateMs: 10.015, IOWaitMs: 10.015,
		}}},
		DeltaMs: &delta,
		HolderStateDelta: &types.TraceFrameLockHolderStateDelta{
			Running: 11.270, Runnable: 1.185, Sleep: 1.309, DState: 8.686, IOWait: 8.686,
		},
	}}}
	section := renderRequiredPairedLockWaits(e)
	for _, want := range []string{"7.325 ms", "29.775 ms", "+22.450 ms", "priority_inversion_runnable_wait",
		"running 4.485 ms, runnable 0.228 ms", "running 15.755 ms, runnable 1.413 ms",
		"target minus baseline, both during their own wait): running +11.270 ms; runnable +1.185 ms"} {
		if !strings.Contains(section, want) {
			t.Fatalf("required evidence missing %q: %s", want, section)
		}
	}
	for _, tc := range []struct {
		text   string
		reject bool
	}{
		{"可量化的锁等待差异 <1.3 ms，占比不足帧窗差的 0.6%。", true},
		{"锁等待增量 +1.159 ms。", true},
		{"两侧都没有实际锁争用。", true},
		{"优先级反转候选有效归因为 1.202 ms 和 0.043 ms，相差 1.159 ms。", false},
		{"优先级反转候选的锁等待差异 1.159 ms。", false},
		{"没有在目标侧确认持锁线程。实际锁等待增量 +22.450 ms。", false},
		{"两侧未观测到 futex 锁等待。", false},
	} {
		d := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "lead", Text: tc.text}}}
		err := validatePairedLockWaitClaims(d, e)
		if (err != nil) != tc.reject {
			t.Errorf("%q rejection=%v, want %t", tc.text, err, tc.reject)
		}
	}
}
