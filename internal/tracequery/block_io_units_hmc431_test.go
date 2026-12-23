package tracequery

import (
	"strings"
	"testing"
)

func TestHMC431BlockRequestProjectedUnits(t *testing.T) {
	for _, family := range []string{"rq", "bio"} {
		idx := ioValueCaliberIndex(t, family, "S", true)
		const display = "sector=123 len=8 len_unit=sectors"
		for _, pid := range []int{41, 99} {
			q := Query{View: "root_cause_rank", PID: pid, TimeStart: 5.00014, TimeEnd: 5.001, MinDurationMs: .001, Limit: 64}
			rank := Run(idx, q).RootCauseRank
			if rank == nil {
				t.Fatal("missing rank")
			}
			found := false
			for _, row := range append(rank.Items, rank.AbsorbedItems...) {
				if row.Type != "io_latency" || row.Thread.PID != 41 {
					continue
				}
				found = true
				projected, actual := .060, .100
				if pid == 41 {
					projected, actual = .070, .090
				}
				if row.MemberKey != "family=block_"+family+" dev=8,0 op=R sector=123 len=8" ||
					!near(row.CumulativeImpactMs, projected, .000001) || !near(row.ActualImpactMs, actual, .000001) {
					t.Errorf("changed member or projection: %s %v %v", row.MemberKey, row.CumulativeImpactMs, row.ActualImpactMs)
				}
				if !strings.Contains(row.Summary, display) {
					t.Errorf("rank lacks unit: %s", row.Summary)
				}
			}
			if !found {
				t.Fatalf("missing %s rank for pid %d", family, pid)
			}
		}
		blocking := BuildCriticalBlockingCalls(idx, Query{PID: 41, TimeStart: 5, TimeEnd: 5.001, MinDurationMs: .001, Limit: 64})
		var summary string
		for _, item := range blocking.Items {
			if item.Type == "io_latency" {
				summary = item.Summary
			}
		}
		if !strings.Contains(summary, display) {
			t.Errorf("%s blocking lacks unit: %s", family, summary)
		}
	}
}
