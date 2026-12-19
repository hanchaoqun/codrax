package types

import "testing"

func TestHMC441WorkScopeDoesNotRepriceOrRemoveWork(t *testing.T) {
	start, end := 1.0, 2.0
	requested := &RuntimeArtifactScopeProfile{RequestedScope: RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "1–2"}
	for _, tc := range []struct {
		name     string
		request  *RuntimeArtifactScopeProfile
		from, to float64
		extra    bool
	}{
		{"unscoped", nil, 0.5, 2.5, false},
		{"unknown query", requested, 0, 0, false},
		{"exact", requested, 1, 2, false},
		{"near but not exact", requested, 1, 2.0000001, true},
		{"drilldown", requested, 1.2, 1.4, true},
		{"expanded", requested, 0.5, 2.5, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := TraceCausalProjectionNode{EvidenceID: "work", Unit: "ms", SpanName: "render", Value: "3.5", StartTs: 1.31, EndTs: 1.3135, QueryWindowStartTs: tc.from, QueryWindowEndTs: tc.to}
			set := TraceCausalProjectionSet{Projections: []TraceCausalProjection{{SemanticSpans: []TraceCausalProjectionNode{node}}}}
			c := buildRuntimeWorkRelationContractFromProjection(ObservationLedgerInput{}, ObservationLedger{RuntimeArtifactScopeProfile: tc.request}, set)
			if !c.Active() || len(c.Rows) != 1 {
				t.Fatal("lost work")
			}
			r := c.Rows[0]
			if (r.SupplementaryQuery() != "") != tc.extra || r.MeasuredDurationMS != 3.5 || len(r.AllowedConclusions) != 1 || r.AllowedConclusions[0] != RuntimeWorkRelationConclusionRelationUnproven {
				t.Fatalf("changed evidence or scope: %+v", r)
			}
			if tc.extra && r.SupplementaryQuery() != FormatTraceTimeRange(tc.from, tc.to, "–") {
				t.Fatalf("wrong query: %s", r.SupplementaryQuery())
			}
		})
	}
}
