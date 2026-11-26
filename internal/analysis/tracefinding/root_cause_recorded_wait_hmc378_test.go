package tracefinding

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A seat's stance is the row's own decision, snapshotted with its facts. A row
// merged from several records is a recorded wait only when every record it
// merged records a wait: the name it carries is one member's, and a fold
// across threads carries none, so the side file never decides from the name.
func TestHMC378SideFileStanceIsTheSeatsOwnDecision(t *testing.T) {
	const waitName, workName = "GC: Wait For Completion Alloc", "SuspendAllForGC"
	seat := func(name string, merged int, everyMemberWaits bool) types.TraceCausalProjectionNode {
		return types.TraceCausalProjectionNode{EvidenceID: "E1", Subject: "relay-200", TypeToken: "gc_pause", Rank: 1,
			ChainRelevance: "on_chain", OnChainBasis: types.TraceCausalOnChainBasisSemanticChainIntervalRelation, ImpactMS: 31,
			SemanticClass: "gc_pause", SpanName: name, MergedCount: merged, MergedRecordsWait: everyMemberWaits}
	}
	for _, c := range []struct {
		label string
		node  types.TraceCausalProjectionNode
		waits bool
	}{
		{"one record of a wait", seat(waitName, 0, false), true},
		{"one record of executed work", seat(workName, 0, false), false},
		{"merged, every member waits", seat(waitName, 3, true), true},
		{"merged across threads, every member waits, no name", seat("", 2, true), true},
		{"merged, one member executes, a wait's name carried", seat(waitName, 2, false), false},
	} {
		t.Run(c.label, func(t *testing.T) {
			contract, err := CompileCandidateContract(types.ObservationLedger{}, types.TraceCausalProjectionSet{
				Projections: []types.TraceCausalProjection{{RankedSeats: []types.TraceCausalProjectionNode{c.node}}}}, SeatFrameCausalityAuthority{})
			if err != nil || len(contract.Candidates) != 1 {
				t.Fatalf("compile: %v %+v", err, contract)
			}
			candidate := contract.Candidates[0]
			contract.RootCauseReportEnabled = true
			report, err := BindRootCauseReportSelection(&types.TraceRootCauseReportV2{SchemaVersion: types.TraceRootCauseReportSchemaVersion,
				RootCauses: []*types.TraceRootCauseItemV2{{CandidateID: candidate.Decision.CandidateID}}}, contract)
			if err != nil {
				t.Fatal(err)
			}
			item := report.RootCauses[0]
			noun, other := "确定性语义工作", "已记录的等待"
			if c.waits {
				noun, other = other, noun
			}
			evidence := strings.Join(item.Evidence, "\n")
			want := []string{"凭证=交集证明：该" + noun + "与目标唤醒链的 typed 区间精确相交，相交份计入"}
			if c.node.SpanName != "" {
				want = append(want, "机理与边界："+noun+" "+c.node.SpanName+"（gc_pause）；")
			}
			for _, sentence := range want {
				if !strings.Contains(evidence, sentence) {
					t.Errorf("missing %q in:\n%s", sentence, evidence)
				}
			}
			if strings.Contains(evidence, other) {
				t.Errorf("must not say %q:\n%s", other, evidence)
			}
			if item.Category != types.TraceRootCauseGCLongPause || item.ImpactSeconds == nil || *item.ImpactSeconds != .031 {
				t.Errorf("typed category or value moved: %+v", item)
			}
		})
	}
}

// The stance is derived from the row and never part of the contract's
// identity: two seats that differ only in it compile to the same candidate,
// the same contract hash and the same wire form of the facts.
func TestHMC378SideFileStanceLeavesTheContractIdentityAlone(t *testing.T) {
	compile := func(everyMemberWaits bool) *types.TraceFindingContract {
		node := types.TraceCausalProjectionNode{EvidenceID: "E1", Subject: "relay-200", TypeToken: "gc_pause", Rank: 1,
			ChainRelevance: "on_chain", OnChainBasis: types.TraceCausalOnChainBasisSemanticChainIntervalRelation, ImpactMS: 31,
			SemanticClass: "gc_pause", SpanName: "GC: Wait For Completion Alloc", MergedCount: 2, MergedRecordsWait: everyMemberWaits}
		contract, err := CompileCandidateContract(types.ObservationLedger{}, types.TraceCausalProjectionSet{
			Projections: []types.TraceCausalProjection{{RankedSeats: []types.TraceCausalProjectionNode{node}}}}, SeatFrameCausalityAuthority{})
		if err != nil || len(contract.Candidates) != 1 {
			t.Fatalf("compile: %v %+v", err, contract)
		}
		return contract
	}
	waits, work := compile(true), compile(false)
	if waits.ContractHash != work.ContractHash || waits.CandidateSetID != work.CandidateSetID ||
		waits.Candidates[0].Decision.CandidateID != work.Candidates[0].Decision.CandidateID {
		t.Fatalf("the stance changed the contract identity: %s / %s", waits.ContractHash, work.ContractHash)
	}
	a, _ := json.Marshal(waits.Candidates[0].Decision.EvidenceFacts)
	b, _ := json.Marshal(work.Candidates[0].Decision.EvidenceFacts)
	if string(a) != string(b) || strings.Contains(strings.ToLower(string(a)), "records_wait") || strings.Contains(string(a), "RecordsWait") {
		t.Fatalf("the stance reached the wire form of the facts:\n%s\n%s", a, b)
	}
}
