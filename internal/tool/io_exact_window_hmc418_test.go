package tool

import (
	"os"
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// The BIO request at exactly 1s is a paired start for [1,1.01)
// but not for [1.000001,1.01). Fuzzy causal proximity cannot decide this.
func TestHMC418PublicGroupScope(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	start, end := 1.0, 1.01
	bus, result, _ := ioActivityPublicQuery(t, string(body), map[string]any{"time_start": start, "time_end": end})
	in := types.ObservationLedgerInputFromBusContext(bus, types.ObservationPromptRecordLimit)
	dims := []types.RequestedAnswerDimension{{Index: 1, Required: true, Role: types.RequestedAnswerDimensionMemberSet, Label: "groups", RuntimeRoster: &types.RuntimeRosterRequest{Level: "query_groups", PopulationID: types.RuntimeIOInFlightGroupsPredicate}}}
	for i, name := range []string{"accepted_pair_count", "issue_count", hmc416Paired} {
		dims = append(dims, types.RequestedAnswerDimension{Index: i + 2, Required: true, Role: types.RequestedAnswerDimensionCount, Label: name, RuntimeGroupMetric: &types.RuntimeGroupMetricRequest{RosterIndex: 1, Metric: name}})
	}
	rm := bus.AnalysisIR.RequestModel
	rm.RequestedAnswerDimensions = &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Confidence: 1, Dimensions: dims}
	rm.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "1..1.01"}
	in.RequestModel = &rm
	i := slices.IndexFunc(result.Observations, func(r types.ObservationRecord) bool { return r.Predicate == types.RuntimeIOInFlightGroupsPredicate })
	if i < 0 {
		t.Fatal("missing native groups")
	}
	r := result.Observations[i]
	in.RuntimeArtifactPreflight = types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Carrier: "attachment", Source: r.SourceRef.Path}}}

	for _, tc := range []struct {
		name    string
		begin   float64
		covered bool
	}{
		{"extends", 1.000001, false}, {"drilldown", .999999, false}, {"exact", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rm.RuntimeArtifactScopeProfile.TimeStart = &tc.begin
			if _, ok := rm.RuntimeArtifactScopeProfile.MatchExplicitTimeWindow(start, end); !ok {
				t.Fatal("causal window tolerance must stay available")
			}
			in.ToolResults = []types.ToolResult{result}
			c := types.BuildRuntimeMeasurementContract(in).Clone()
			sel := types.AnswerRuntimeMeasurementReceipt{ObservationID: r.ID, View: types.RuntimeMeasurementMembers}
			if !types.BindRuntimeMeasurementReceipt(&sel, c) {
				if tc.covered || tc.begin < start {
					t.Fatal("legitimate drilldown or exact population disappeared")
				}
				return
			}
			if sel.BoundTable.CoversMemberSet(&rm) != tc.covered {
				t.Error("wrong member coverage")
			}
			b := types.AnswerBlock{Kind: types.BlockTable, RequestedDimensionIndices: []int{1}, RuntimeMeasurement: &sel}
			for _, d := range dims[1:] {
				if _, ok := c.GroupCountColumn(&rm, d, b); ok != tc.covered {
					t.Errorf("%s coverage %v want %v", d.Label, ok, tc.covered)
				}
			}
		})
	}
}
