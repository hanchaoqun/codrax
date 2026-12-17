package tool

import (
	"os"
	"reflect"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestIOInFlightQueryGroupRosterPublic(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	result, native := ioInFlightPresencePublicQuery(t, string(body), "window_stats")
	stats := native.WindowStats.IOInFlight
	var roster types.ObservationRecord
	summaries := map[string][]string{}
	for _, r := range result.Observations {
		switch r.Predicate {
		case types.RuntimeIOInFlightGroupsPredicate:
			if roster.ID != "" {
				t.Fatal("duplicate all-group census")
			}
			roster = r
		case "io_inflight":
			p, ok := types.DecodeRuntimeMeasurementPublication(r)
			if !ok {
				t.Fatal("native child summary missing")
			}
			for _, table := range p.Tables {
				if table.View == types.RuntimeMeasurementSummary {
					summaries[r.ClaimKey] = table.Rows[0]
				}
			}
		}
	}
	p, ok := types.DecodeRuntimeMeasurementPublication(roster)
	if !ok || len(p.Tables) != 2 || p.Source.QueryScopeID == "" || p.Source.PayloadRef == "" || roster.Role != types.AnswerAggregateRoleSupportingCoverage {
		t.Fatalf("missing source-bound, coverage-only query census: %q", roster.ID)
	}
	table := p.Tables[0]
	dist := p.Tables[1]
	if dist.View != types.RuntimeMeasurementDistribution || dist.MemberSet != nil || len(dist.Rows) != len(stats.Groups)+len(stats.OperationRollups) || len(stats.OperationRollups) == 0 {
		t.Fatal("missing or over-authorized endpoint distribution", dist)
	}
	m := table.MemberSet
	if stats.GroupCount != 4 || len(summaries) != 4 || table.View != types.RuntimeMeasurementMembers || m == nil || !m.Complete || m.PopulationID != types.RuntimeIOInFlightGroupsPredicate || m.TotalRows != 4 || len(m.RowIDs) != 4 || len(table.Rows) != 4 {
		t.Fatalf("not the four actual query groups: %+v", m)
	}
	for i, key := range m.RowIDs {
		g := stats.Groups[i]
		row := table.Rows[i]
		if len(row) != 11 || !reflect.DeepEqual(row[:4], []string{g.Layer, g.EndpointFamily, g.Dev, g.Operation}) || !reflect.DeepEqual(row[4:10], summaries[key]) {
			t.Fatalf("group %d lost its native identity or measures: %v", i, row)
		}
		delete(summaries, key)
	}
	if len(summaries) != 0 {
		t.Fatal("native group reused or omitted")
	}
}

func TestIOInFlightQueryGroupRosterAccounting(t *testing.T) {
	ref := types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: "one", PayloadRef: "evidence", QueryScopeID: "scope"}
	stats := tracequery.IOInFlightStats{GroupCount: 4, OmittedGroups: 2, Groups: []tracequery.IOInFlightGroup{{SourcePath: "one"}, {SourcePath: "one"}}}
	r, ok := traceQueryIOInFlightGroupRoster(&stats, ref, "q", "", []string{"a", "b"})
	if !ok {
		t.Fatal("valid prefix unavailable")
	}
	p, ok := types.DecodeRuntimeMeasurementPublication(r)
	if !ok || p.Tables[0].MemberSet.Complete || p.Tables[0].MemberSet.TotalRows != 4 || len(p.Tables[0].Rows) != 2 {
		t.Fatal("prefix extrapolated or true count lost")
	}
	for _, ids := range [][]string{{"a"}, {"a", "a"}, {"a", ""}} {
		if _, ok := traceQueryIOInFlightGroupRoster(&stats, ref, "q", "", ids); ok {
			t.Fatal("unbound or repeated native group accepted")
		}
	}
	stats.OmittedGroups = 0
	if _, ok := traceQueryIOInFlightGroupRoster(&stats, ref, "q", "", []string{"a", "b"}); ok {
		t.Fatal("contradictory count minted a census")
	}
	stats.GroupCount = 2
	stats.Groups[1].SourcePath = "other"
	if _, ok := traceQueryIOInFlightGroupRoster(&stats, ref, "q", "", []string{"a", "b"}); ok {
		t.Fatal("mixed physical sources accepted on a single source receipt")
	}
}

func TestIOEndpointWindowMissingContradictoryAndZero(t *testing.T) {
	c := tracequery.IOInFlightEndpointWindowCounts{}
	zero, one := 0, 1
	if got := ioInFlightEndpointCells(&c, 0, 3, &zero); !reflect.DeepEqual(got, []string{"0", "0", "0", "0"}) {
		t.Fatalf("no accepted pairs is not three unmatched starts: %v", got)
	}
	if ioInFlightEndpointCells(nil, 0, 0, nil) != nil || ioInFlightEndpointCells(&c, 1, 1, nil) != nil ||
		ioInFlightEndpointCells(&c, 0, 1, &one) != nil {
		t.Fatal("unknown, wrong total, or contradictory paired-start marginal produced a matrix")
	}
}
