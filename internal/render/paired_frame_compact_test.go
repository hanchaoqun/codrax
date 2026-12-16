package render

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestGroupOnlyConfirmedZeroFrameWaits(t *testing.T) {
	zero, small := 0.0, 0.0001
	side := []types.TraceFrameLockWait{
		{WaitMs: &zero}, {WaitMs: &zero}, {}, {WaitMs: &small},
		{WaitMs: &zero, Holder: &types.TraceFrameLockHolderEvidence{TID: 42, Comm: "worker"}},
		{WaitMs: &zero, Blocked: []types.ObservationSpan{{LineStart: 50, LineEnd: 53}}},
		{WaitMs: &zero, MarkerOwnerChain: []string{"owner"}},
	}
	for i := range side {
		side[i].WaiterTID = 123
		side[i].Span = types.ObservationSpan{LineStart: i + 1, LineEnd: i + 2}
	}
	out := RenderPairedFrameSpans(nil, []types.TraceFrameLockWaitComparison{{CurrentSource: "x", Current: side}}, "zh")
	for _, want := range []string{"2 条锁标记", "x:1–2", "x:2–3", "调度覆盖不足", "x:4–5", "worker", "等待起止行 50–53", "x:7–8"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}
