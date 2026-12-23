package tool

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

const hmc416Paired = "paired_starts_in_window"

func TestHMC416PairedStartsAnalysis(t *testing.T) {
	var schema any
	if err := json.Unmarshal((&EmitAnalysis{}).Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"properties", "requested_answer_dimensions", "properties", "dimensions", "items", "properties", "runtime_group_metric"} {
		obj, ok := schema.(map[string]any)
		if !ok || obj[key] == nil {
			t.Fatalf("missing schema node %s", key)
		}
		schema = obj[key]
	}
	field := schema.(map[string]any)
	values := field["properties"].(map[string]any)["metric"].(map[string]any)["enum"].([]any)
	if !slices.Contains(values, any(hmc416Paired)) || !strings.Contains(field["description"].(string), hmc416Paired) {
		t.Errorf("unavailable in public schema: %v", field)
	}

	raw, p := mixedRuntimePayload(t, "causal_attribution", false, true)
	raw += "; list IO groups and matched starts per group"
	dims := p["requested_answer_dimensions"].(map[string]any)
	roster := map[string]any{"index": 6, "label": "rows", "source_quote": "IO groups", "role": "member_set", "required": true, "runtime_roster": map[string]any{"level": "query_groups", "population_id": "io_inflight_groups"}}
	count := map[string]any{"index": 5, "label": "count", "source_quote": "matched starts per group", "role": "count", "required": true, "runtime_group_metric": map[string]any{"roster_index": 6, "metric": hmc416Paired}}
	dims["dimensions"] = append(dims["dimensions"].([]any), count, roster)
	ok, msg, rm := executeMixedRuntime(t, raw, p)
	if !ok {
		t.Fatal(msg)
	}
	for _, d := range rm.RequestedAnswerDimensions.Dimensions {
		if d.Index == 5 && d.HasValidGroupMetric(rm.RequestedAnswerDimensions.Dimensions) && d.RuntimeGroupMetric.Metric == hmc416Paired {
			return
		}
	}
	t.Fatal("paired-start dimension lost or remapped")
}

func TestHMC416PairedStartsPublicColumn(t *testing.T) {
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
	// Derive negative controls from this same producer and manifest. Change
	// only a different group's intersection; a good first row cannot certify
	// a column whose remaining rows are unavailable or inconsistent.
	p, ok := types.DecodeRuntimeMeasurementPublication(r)
	if !ok {
		t.Fatal("missing native table")
	}
	raw, err := os.ReadFile(r.SourceRef.PayloadRef)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"native", "legacy", "missing", "contradiction", "zero"} {
		switch mode {
		case "legacy":
			result.Observations[i] = types.PublishIOGroupCountColumns(r, 9, 8)
		case "missing", "contradiction", "zero":
			var data tracequery.Result
			if err := json.Unmarshal(raw, &data); err != nil {
				t.Fatal(err)
			}
			stats := data.WindowStats.IOInFlight
			last := &stats.Groups[len(stats.Groups)-1]
			if mode == "missing" {
				last.PairedStartsInWindow = nil
			} else {
				*last.PairedStartsInWindow = 0
				if mode == "zero" {
					last.EndpointWindowCounts = &tracequery.IOInFlightEndpointWindowCounts{CompleteOnly: last.AcceptedPairCount}
				}
			}
			scope := strings.TrimSuffix(strings.TrimPrefix(r.ID, "trace_query:"), "#"+r.Predicate)
			row, ok := traceQueryIOInFlightGroupRoster(stats, r.SourceRef, scope, r.ObservedAt, p.Tables[0].MemberSet.RowIDs)
			if !ok {
				t.Fatalf("%s lost the original group roster", mode)
			}
			result.Observations[i] = row
		}
		in.ToolResults = []types.ToolResult{result}
		c := types.BuildRuntimeMeasurementContract(in).Clone()
		sel := types.AnswerRuntimeMeasurementReceipt{ObservationID: r.ID, View: types.RuntimeMeasurementMembers}
		if !types.BindRuntimeMeasurementReceipt(&sel, c) {
			t.Fatal("unbound roster")
		}
		b := types.AnswerBlock{Kind: types.BlockTable, RequestedDimensionIndices: []int{1}, RuntimeMeasurement: &sel}
		for j, value := range []string{"4", "6", "3"} {
			col, ok := c.GroupCountColumn(&rm, dims[j+1], b)
			if mode != "native" && mode != "zero" && j == 2 {
				if ok {
					t.Fatalf("%s receipt certified the intersection", mode)
				}
				if mode != "legacy" && sel.BoundTable.Rows[len(sel.BoundTable.Rows)-1][10] != "unavailable" {
					t.Fatalf("%s row published an unverified count", mode)
				}
				continue
			}
			if !ok || col != 8+j || sel.BoundTable.Rows[0][col] != value {
				t.Errorf("%s metric=%s got %d/%v want column %d with %s", mode, dims[j+1].Label, col, ok, 8+j, value)
			}
			if mode == "zero" && j == 2 && sel.BoundTable.Rows[len(sel.BoundTable.Rows)-1][10] != "0" {
				t.Fatal("measured zero not retained")
			}
		}
		b.RequestedDimensionIndices = nil
		if _, ok := c.GroupCountColumn(&rm, dims[3], b); ok {
			t.Fatal("unselected roster earned count")
		}
	}
}
