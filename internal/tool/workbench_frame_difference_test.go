package tool

import (
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchPairedDifferenceStateGatesAndOperands(t *testing.T) {
	row := func(kind, name string, ms int64) types.WorkbenchFramePairedContribution {
		return types.WorkbenchFramePairedContribution{Mechanism: kind, Identity: name, AmountNS: ms * 1_000_000,
			TID: 4, Lines: []int{10, 20}}
	}
	target := &types.WorkbenchFramePairedEvidence{
		States: map[string]int64{"running": 12e6, "runnable": 8e6, "sleep": 10e6, "io": 9e6, "d": 5e6},
		Contributions: []types.WorkbenchFramePairedContribution{
			row("cpu_supply", "capacity/frequency", 2), row("function_load", "business", 6),
			row("cpu_scheduling_delay", "workers", 6),
			row("lock_contention", "Foo.java:20", 3), row("sleep_dependency", "wake-peer", 7),
			row("io_blocking", "dev 8:0 ino 0x1", 6), row("d_wait", "wait_on_page", 5),
		},
	}
	baseline := &types.WorkbenchFramePairedEvidence{
		States: map[string]int64{"running": 8e6, "runnable": 2e6, "sleep": 3e6, "io": 4e6, "d": 1e6},
		Contributions: []types.WorkbenchFramePairedContribution{
			row("function_load", "business", 1), row("cpu_scheduling_delay", "workers", 2),
			row("lock_contention", "Foo.java:20", 1), row("synchronous_wait", "wake-peer", 2),
			row("io_blocking", "dev 8:0 ino 0x1", 2), row("io_blocking", "dev 8:0 ino 0x2", 2),
		},
	}
	side := &types.WorkbenchFrameSide{Path: "reference.ftrace", Window: &types.WorkbenchFrameWindow{
		WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1, EndNS: 50e6},
	}}
	got := selectWorkbenchPairedDifferences(target, baseline, side, false)
	want := []struct {
		state, mechanism, status string
		ns                       int64
	}{
		{"sleep", "lock_contention", "measured", 2e6},
		{"runnable", "cpu_scheduling_delay", "measured", 4e6},
		{"io", "io_blocking", "measured", 4e6},
		{"running", "cpu_supply", "not_applicable", 2e6},
		{"d", "lock_contention", "no_matching_witness", 4e6},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, want := range want {
		if got[i].State != want.state || got[i].Mechanism != want.mechanism || got[i].ImpactNS != want.ns || got[i].BaselineStatus != want.status {
			t.Errorf("finding %d = %+v, want %+v", i, got[i], want)
		}
	}
	target.Contributions = slices.DeleteFunc(target.Contributions, func(r types.WorkbenchFramePairedContribution) bool {
		return r.Mechanism == "cpu_supply" || r.Mechanism == "lock_contention"
	})
	got = selectWorkbenchPairedDifferences(target, baseline, side, true)
	if got[0].Mechanism != "sleep_dependency" || got[0].Baseline.AmountNS != 2e6 || got[0].ImpactNS != 5e6 {
		t.Fatalf("missing matched wake peer: %+v", got)
	}
	if slices.ContainsFunc(got, func(x types.WorkbenchFrameDifference) bool { return x.State == "runnable" }) ||
		!slices.ContainsFunc(got, func(x types.WorkbenchFrameDifference) bool {
			return x.Mechanism == "function_load" && x.ImpactNS == 4e6
		}) {
		t.Fatalf("priority precedence or exclusive work fallback missing: %+v", got)
	}
}
