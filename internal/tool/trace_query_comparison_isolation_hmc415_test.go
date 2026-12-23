package tool

import (
	"os"
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A complete target partition supplies comparison operands AND a timeline.
// Neither credential may be substituted for or invalidate the other.
func TestHMC415ComparisonOperandDoesNotMutateSealedMeasurement(t *testing.T) {
	raw, err := os.ReadFile("../../eval/fixtures/hmosperf_business_io_chain/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	ctx, path := businessRefTestContext(t, string(raw))
	result := businessRefTestQuery(t, ctx, map[string]any{
		"view": "window_stats", "path": path, "pid": 100, "time_start": .999, "time_end": 1.051,
	})
	if !result.Success || !ctx.Mutable.CurrentNativeTracePublication(result) {
		t.Fatalf("missing sealed publication: %s", result.Summary)
	}
	owner, timeline := -1, -1
	for i, row := range result.Observations {
		if row.Predicate == TraceThreadTimelinePredicate {
			timeline = i
		}
		if len(row.TraceComparisonMeasurements) > 0 {
			if owner >= 0 || types.RuntimeMeasurementPredicateIsRegistered(row.Predicate) {
				t.Fatalf("comparison operands leaked to %s or have multiple owners", row.Predicate)
			}
			owner = i
		}
	}
	if owner < 0 || timeline < 0 {
		t.Fatal("both comparison operands and timeline must remain available")
	}
	carrier, facts := result.Observations[owner], result.Observations[timeline]
	if carrier.ID == facts.ID || carrier.SourceRef.Path != facts.SourceRef.Path ||
		carrier.SourceRef.QueryScopeID == "" || carrier.SourceRef.QueryScopeID != facts.SourceRef.QueryScopeID ||
		carrier.Role != types.AnswerAggregateRoleSupportingCoverage {
		t.Fatal("comparison carrier lost its query identity or exceeded its authority")
	}
	result.Observations = slices.Clone(result.Observations)
	carrier.TraceComparisonMeasurements = slices.Clone(carrier.TraceComparisonMeasurements)
	carrier.TraceComparisonMeasurements[0].Metric = "altered"
	result.Observations[owner] = carrier
	if ctx.Mutable.CurrentNativeTracePublication(result) {
		t.Fatal("comparison operands escaped the native publication seal")
	}
}
