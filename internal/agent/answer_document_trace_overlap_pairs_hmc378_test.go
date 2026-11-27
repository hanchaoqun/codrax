package agent

// answer_document_trace_overlap_pairs_hmc378_test.go — HMC378 L8 (RE-B6(a),
// R-378-3 ④(a), amend §3.6): the first request prints every cross-direction
// relation a row carries, not the first three. A relation the row publishes
// never leaves the request.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC378RequestPrintsEveryOverlapEntryOfARow(t *testing.T) {
	inside := true
	entries := []types.TraceCausalProjectionCrossDirectionOverlap{
		{OverlapMS: 79.961, LineStart: 103025, LineEnd: 208327, Direction: "frequency_thermal", Basis: "self_running_intervals"},
		{OverlapMS: 9.622, LineStart: 103351, LineEnd: 188626, Direction: "io_dependency", Basis: "dio_segment_intervals"},
		{OverlapMS: 2.129, LineStart: 103367, LineEnd: 208286, Direction: "lock_priority", Basis: "runnable_intervals"},
		{OverlapMS: 0.208, LineStart: 103773, LineEnd: 185209, Direction: "io_dependency", Basis: "dio_segment_intervals"},
		{OverlapMS: 0.072, LineStart: 152924, LineEnd: 152938, Direction: "io_dependency", Basis: "single_segment_identity"},
	}
	work := types.TraceCausalProjectionNode{
		EvidenceID: "own-work", Subject: "app-100", SemanticClass: "class_verification",
		ImpactMS: 92.026, EffectiveImpactMS: 92.026, Rank: 1, FixDirection: "self_workload",
		LineStart: 106712, LineEnd: 153146, CrossDirectionOverlaps: entries,
		WithinRequestedWindow: &inside,
	}
	projection := types.TraceCausalProjection{
		OnChainCauses: []types.TraceCausalProjectionNode{work},
		RankedSeats:   []types.TraceCausalProjectionNode{work},
	}
	got := renderAnswerDocTraceDecisionHandoffSet(
		types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{projection}},
		runtimeTraceGuidanceView{},
	)
	for index, entry := range entries {
		want := fmt.Sprintf("; physical_overlap_%d=`%.3fms@lines:%d..%d`; peer_fix_direction=`%s`; overlap_basis=`%s`; overlap_addition=`forbidden`",
			index+1, entry.OverlapMS, entry.LineStart, entry.LineEnd, entry.Direction, entry.Basis)
		if !strings.Contains(got, want) {
			t.Fatalf("the request must print entry %d of the row (%+v):\n%s", index+1, entry, got)
		}
	}
	if strings.Contains(got, "physical_overlap_6=") {
		t.Fatalf("no entry is invented beyond the row's own:\n%s", got)
	}
}
