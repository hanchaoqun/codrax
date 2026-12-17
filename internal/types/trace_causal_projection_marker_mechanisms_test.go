package types

import "testing"

func TestProjectionKeepsDistinctComponentBuildMechanisms(t *testing.T) {
	build := TraceCausalProjectionNode{
		EvidenceID: "component-build", Role: TraceCausalRoleRootCauseContext,
		Subject: "app-100", Predicate: "root_cause_secondary", Object: TraceOHUIBuild, TypeToken: TraceOHUIBuild,
		Rank: 2, ChainRelevance: "on_chain", LineStart: 40, LineEnd: 60,
		ImpactMS: 2.347, EffectiveImpactMS: 2.347, EffectiveImpactPublished: true,
	}
	custom := build
	custom.EvidenceID, custom.Object, custom.TypeToken, custom.Rank = "custom-build", TraceOHCustomBuild, TraceOHCustomBuild, 3
	republication := custom
	republication.EvidenceID = "custom-build-republished"
	projection := TraceCausalProjection{OnChainCauses: []TraceCausalProjectionNode{build, custom, republication}}

	traceCausalProjectionAggregateForPresentation(&projection)
	ranked := traceCausalProjectionCollectRankedSeats(projection.OnChainCauses)
	if len(ranked) != 2 || ranked[0].TypeToken != TraceOHUIBuild || ranked[1].TypeToken != TraceOHCustomBuild ||
		ranked[0].EffectiveImpactMS != 2.347 || ranked[1].EffectiveImpactMS != 2.347 {
		t.Fatalf("expected both mechanisms at 2.347 ms, got %#v", ranked)
	}
	if len(ranked[1].MergedEvidenceIDs) != 1 || ranked[1].MergedEvidenceIDs[0] != republication.EvidenceID {
		t.Fatalf("same-mechanism evidence should still merge, got %v", ranked[1].MergedEvidenceIDs)
	}
}
