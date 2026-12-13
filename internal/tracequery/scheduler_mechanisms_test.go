package tracequery

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestSchedulerMechanismRank(t *testing.T) {
	raw, err := os.ReadFile("testdata/scheduler_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	base := string(raw)
	for _, tc := range []struct {
		name, trace string
		want        map[string]float64
	}{
		{"binding limit, subsequent rise and only same CPU IRQ", base, map[string]float64{
			types.TraceIRQRunningOverlap: 3, types.TraceResourceFrequencyCap: 3, types.TraceFrequencyRampDelay: 2,
		}},
		{"unclosed IRQ", strings.Replace(base, "irq_handler_exit: irq=17 ret=handled", "irq_handler_exit: irq=16 ret=handled", 1), map[string]float64{
			types.TraceResourceFrequencyCap: 3, types.TraceFrequencyRampDelay: 2,
		}},
		{"cap never binding", strings.Replace(base, "max=1000000", "max=1600000", 1), map[string]float64{
			types.TraceIRQRunningOverlap: 3, types.TraceFrequencyRampDelay: 4.25,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "scheduler.ftrace")
			if err := os.WriteFile(path, []byte(tc.trace), 0600); err != nil {
				t.Fatal(err)
			}
			idx, err := BuildIndex(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			q := Query{PID: 100, TimeStart: 5, TimeEnd: 5.020, TimeStartSet: true, TimeEndSet: true, Limit: 32, CoreTopology: "little=0"}
			rank := BuildRootCauseRank(idx, q)
			want := maps.Clone(tc.want)
			for _, row := range rank.Items {
				if !types.TraceSchedulerEstimateMechanism(row.Type) && !types.TraceSchedulerOverlapMechanism(row.Type) {
					continue
				}
				expect, ok := want[row.Type]
				if !ok || row.Rank <= 0 || row.EffectiveImpactMs != expect || row.LineStart <= 0 {
					t.Fatalf("unexpected scheduler ranking %s rank=%d impact=%.6f, expected %.6f", row.Type, row.Rank, row.EffectiveImpactMs, expect)
				}
				delete(want, row.Type)
			}
			if len(want) > 0 {
				t.Fatalf("missing scheduler mechanisms %v", want)
			}
		})
	}
}

func TestSchedulerMechanismCapacityPlacementRank(t *testing.T) {
	raw, err := os.ReadFile("testdata/cpu_capacity_placement.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	base := string(raw)
	for _, tc := range []struct {
		name, trace string
		want        map[string]float64
	}{
		{"higher CPU alternates idle and occupied", base, map[string]float64{types.TraceHigherCapacityIdle: 13, types.TraceHigherCapacityOccupied: 5}},
		{"switch-in mask excludes higher CPU", strings.Replace(base, "next_info=3", "next_info=1", 1), map[string]float64{types.TraceCapacityRestrictedRunning: 18}},
		{"no switch-in affinity", strings.Replace(base, " next_info=3,4,1,0,0", "", 1), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := buildTraceIndex(t, "capacity.htrace", tc.trace)
			q := Query{PID: 100, TimeStart: 5, TimeEnd: 5.020, TimeStartSet: true, TimeEndSet: true, Limit: 32, CoreTopology: "little=0,big=1", TraceFlavorHint: TraceFlavorHarmonyHitrace}
			rank := BuildRootCauseRank(idx, q)
			want := maps.Clone(tc.want)
			for _, row := range rank.Items {
				if !types.TraceSchedulerOverlapMechanism(row.Type) {
					continue
				}
				expect, ok := want[row.Type]
				if !ok || row.Rank <= 0 || row.EffectiveImpactMs != expect {
					t.Fatalf("unexpected capacity rank %s: rank %d, impact %.6f (wanted %.6f)", row.Type, row.Rank, row.EffectiveImpactMs, expect)
				}
				delete(want, row.Type)
			}
			if len(want) > 0 {
				t.Fatalf("missing capacity mechanisms %v", want)
			}
		})
	}
}
