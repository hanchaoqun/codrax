package tracediag

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestHMC438NativeSimultaneousEndpoints(t *testing.T) {
	sample := func(ts float64) *tracequery.IOInFlightSimultaneousEndpoints {
		return &tracequery.IOInFlightSimultaneousEndpoints{Count: 2, First: &tracequery.IOInFlightSimultaneousPoint{Ts: ts, Issues: 1, Completions: 3}}
	}
	result := tracequery.Result{View: "window_stats", WindowStats: &tracequery.WindowStats{IOInFlight: &tracequery.IOInFlightStats{
		Groups: []tracequery.IOInFlightGroup{
			{SimultaneousEndpoints: sample(0.000000001)},
			{SimultaneousEndpoints: &tracequery.IOInFlightSimultaneousEndpoints{}},
			{IssueCount: 3},
		},
		OperationRollups: []tracequery.IOInFlightOperationRollup{{SimultaneousEndpoints: sample(0)}},
	}}}
	rendered := renderStepBody(&Step{View: "window_stats", effMaxLines: 1000}, stepOutcome{result: &result})
	got := strings.Join(rendered.lines, "\n")
	for _, want := range []string{
		"groups[0].simultaneous_endpoints: count=2",
		"groups[0].simultaneous_endpoints.first: ts=0.000000001 issues=1 completions=3",
		"groups[1].simultaneous_endpoints: count=0",
		"operation_rollups[0].simultaneous_endpoints: count=2",
		"operation_rollups[0].simultaneous_endpoints.first: ts=0 issues=1 completions=3",
	} {
		if strings.Count(got, want) != 1 {
			t.Errorf("missing or duplicated %q: %s", want, got)
		}
	}
	if strings.Count(got, ".simultaneous_endpoints") != 5 {
		t.Fatalf("invented unknown/zero witness: %s", got)
	}
}
