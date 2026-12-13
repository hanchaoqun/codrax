package tool

import (
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestSchedulerMechanismsPublishReports(t *testing.T) {
	trace, err := os.ReadFile("../tracequery/testdata/scheduler_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, phase, label, quantity, evidence string
		ms                                      float64
	}{
		{types.TraceIRQRunningOverlap, "interrupt overlap on scheduled CPU", "中断占用所在 CPU", "实测重叠", "与同核完整中断执行的实测重叠", 3},
		{types.TraceResourceFrequencyCap, "frequency cap", "限频", "估算频率缺口", "按同调频域线性频率比例估算的缺口", 3},
		{types.TraceFrequencyRampDelay, "frequency ramp delay", "提频慢", "估算频率缺口", "按同调频域线性频率比例估算的缺口", 2},
	} {
		t.Run(tc.token, func(t *testing.T) {
			assertTraceMarkerPublication(t, string(trace), "app", 100, 5, 5.020, tc.token, tc.phase, tc.label, tc.quantity, tc.evidence, types.TraceRootCausePhaseHighLoad, tc.ms)
		})
	}
}

func TestCapacityPlacementPublishesReports(t *testing.T) {
	raw, err := os.ReadFile("../tracequery/testdata/cpu_capacity_placement.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, trace string
		ms           float64
	}{
		{types.TraceHigherCapacityIdle, string(raw), 13},
		{types.TraceHigherCapacityOccupied, string(raw), 5},
		{types.TraceCapacityRestrictedRunning, strings.Replace(string(raw), "next_info=3", "next_info=1", 1), 18},
	} {
		t.Run(tc.token, func(t *testing.T) {
			const topology = "little=0,big=1"
			ctx, path := optimizationCaliberPublicQueryWithTopology(t, tc.trace, 100, 5, 5.020, topology)
			assertPublishedTraceMarker(t, ctx, path, "app", 100, 5, 5.020, tc.token,
				types.TraceSemanticWorkLabel(tc.token, false), types.TraceSemanticWorkLabel(tc.token, true),
				"实测重叠", "与切入亲和或可用核状态的实测重叠", types.TraceRootCausePhaseHighLoad, tc.ms)
		})
	}
}
