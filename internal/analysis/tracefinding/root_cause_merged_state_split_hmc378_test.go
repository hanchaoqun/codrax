package tracefinding

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// The wait-composition sentence of a ×N merged D/IO row states what the merge
// decided about its split. A plain split keeps today's sentence; a partial Σ
// names how many of the merged rows published a breakdown; a value that is not
// a member sum says that no breakdown is given instead of dropping the
// sentence. The candidate carries the qualifier with the numbers, and a partial
// pure-IO Σ does not prove that all of the row's waiting is I/O.

func mergedSplitReportItem(t *testing.T, node types.TraceCausalProjectionNode) (*types.TraceRootCauseItemV2, types.TraceCauseDecision) {
	t.Helper()
	node.EvidenceID, node.Subject, node.Rank, node.ChainRelevance = "E1", "worker-9", 1, "on_chain"
	contract, err := CompileCandidateContract(types.ObservationLedger{}, types.TraceCausalProjectionSet{
		Projections: []types.TraceCausalProjection{{RankedSeats: []types.TraceCausalProjectionNode{node}}}}, SeatFrameCausalityAuthority{Applicable: true})
	if err != nil || len(contract.Candidates) != 1 {
		t.Fatalf("compile: %v %+v", err, contract)
	}
	contract.RootCauseReportEnabled = true
	report, err := BindRootCauseReportSelection(&types.TraceRootCauseReportV2{SchemaVersion: 2,
		RootCauses: []*types.TraceRootCauseItemV2{{CandidateID: contract.Candidates[0].Decision.CandidateID}}}, contract)
	if err != nil {
		t.Fatal(err)
	}
	return report.RootCauses[0], contract.Candidates[0].Decision
}

func TestHMC378MergedRowWaitCompositionStatesItsBasis(t *testing.T) {
	merged := func(d, io float64, basis string, members int) types.TraceCausalProjectionNode {
		return types.TraceCausalProjectionNode{TypeToken: "d_state_or_io_wait", ImpactMS: 7.3, MergedCount: 5,
			DStateSplitMS: d, IOWaitSplitMS: io, MergedStateSplitBasis: basis, MergedStateSplitMembers: members}
	}
	for _, tc := range []struct {
		name         string
		node         types.TraceCausalProjectionNode
		zh, en       string
		basis        string
		members      int
		mergedRows   int
		category     types.TraceRootCauseCategory
		componentsOK bool
	}{
		{"plain", merged(7.3, 0, "", 0),
			"等待组成：D 状态（未标记为 IO 等待） 7.300 ms，I/O 等待 0.000 ms；不是可直接消除的承诺",
			"wait composition: D-state without an IO-wait mark 7.300 ms, I/O wait 0.000 ms; not a promise of directly eliminable time",
			"", 0, 0, types.TraceRootCauseSleepBlocking, true},
		{"partial", merged(4, 0.5, types.TraceMergedStateSplitMemberSumPartial, 3),
			"等待组成：D 状态（未标记为 IO 等待） 4.000 ms，I/O 等待 0.500 ms（合并的 5 行中 3 行给出分项）；不是可直接消除的承诺",
			"wait composition: D-state without an IO-wait mark 4.000 ms, I/O wait 0.500 ms (3 of the 5 merged rows publish a breakdown); not a promise of directly eliminable time",
			types.TraceMergedStateSplitMemberSumPartial, 3, 5, types.TraceRootCauseSleepBlocking, true},
		{"not_derivable", merged(0, 0, types.TraceMergedStateSplitNotDerivable, 0),
			"等待组成：合并行的取值不是成员之和，未给出分项",
			"wait composition: the merged value is not a sum of its members; no breakdown is given",
			types.TraceMergedStateSplitNotDerivable, 0, 5, types.TraceRootCauseSleepBlocking, true},
		{"partial_pure_io_is_not_proven_io", merged(0, 2, types.TraceMergedStateSplitMemberSumPartial, 2),
			"等待组成：D 状态（未标记为 IO 等待） 0.000 ms，I/O 等待 2.000 ms（合并的 5 行中 2 行给出分项）；不是可直接消除的承诺",
			"wait composition: D-state without an IO-wait mark 0.000 ms, I/O wait 2.000 ms (2 of the 5 merged rows publish a breakdown); not a promise of directly eliminable time",
			types.TraceMergedStateSplitMemberSumPartial, 2, 5, types.TraceRootCauseSleepBlocking, true},
		{"plain_pure_io_is_io", merged(0, 7.3, "", 0),
			"等待组成：D 状态（未标记为 IO 等待） 0.000 ms，I/O 等待 7.300 ms；不是可直接消除的承诺",
			"wait composition: D-state without an IO-wait mark 0.000 ms, I/O wait 7.300 ms; not a promise of directly eliminable time",
			"", 0, 0, types.TraceRootCauseIOBlocking, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item, decision := mergedSplitReportItem(t, tc.node)
			parts := decision.Magnitude.Components
			if parts == nil {
				t.Fatalf("the candidate must carry the split components: %+v", decision.Magnitude)
			}
			if parts.StateSplitBasis != tc.basis || parts.StateSplitMembers != tc.members || parts.StateSplitMergedRows != tc.mergedRows {
				t.Fatalf("components basis %q members %d rows %d, want %q %d %d", parts.StateSplitBasis, parts.StateSplitMembers, parts.StateSplitMergedRows, tc.basis, tc.members, tc.mergedRows)
			}
			if got := RootCauseValueDescriptionForLanguage(decision, "zh"); got != tc.zh {
				t.Fatalf("zh wait composition\n got %q\nwant %q", got, tc.zh)
			}
			if got := RootCauseValueDescriptionForLanguage(decision, "en"); got != tc.en {
				t.Fatalf("en wait composition\n got %q\nwant %q", got, tc.en)
			}
			if !strings.Contains(strings.Join(item.Evidence, " "), tc.zh) {
				t.Fatalf("the side file states the same composition %q: %+v", tc.zh, item.Evidence)
			}
			if item.Category != tc.category {
				t.Fatalf("category %s, want %s", item.Category, tc.category)
			}
		})
	}
}

// A plain split row keeps every byte of its candidate: no qualifier field, so
// the contract identity of a row the rule leaves plain does not move.
func TestHMC378PlainSplitCandidateCarriesNoQualifier(t *testing.T) {
	_, decision := mergedSplitReportItem(t, types.TraceCausalProjectionNode{TypeToken: "d_state_or_io_wait", ImpactMS: 7.3,
		MergedCount: 5, DStateSplitMS: 7.3})
	if parts := decision.Magnitude.Components; parts == nil || parts.StateSplitBasis != "" || parts.StateSplitMembers != 0 || parts.StateSplitMergedRows != 0 {
		t.Fatalf("a plain split carries no qualifier: %+v", decision.Magnitude.Components)
	}
}
