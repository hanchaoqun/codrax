package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC406ProofCarrierPresentation(t *testing.T) {
	const row = "impact_obligation=verification-proof-ledger:required_behavior_contract\x00caller kind=behavior_contract contract_ref=caller evidence_ref=change_plan_behavior_contract verification_probe_required=true source=verification_proof_ledger"
	if got := (&plannerProofPresentation{}).criterion(row); got != row {
		t.Fatal("no authorization must leave the probe criterion intact")
	}
	c := types.WriteBehaviorContract{ID: "caller", EvidenceRef: "widget.py:2", Comparator: &types.WriteBehaviorComparator{
		Relation: types.WriteBehaviorComparatorSameAs, EvidenceRef: "test_widget.py:6",
	}}
	v := &plannerProofPresentation{grant: &types.NativeTestRegistrationAuthorization{Contracts: []types.WriteBehaviorContract{c}}}
	got := v.criterion(row)
	for _, want := range []string{"contract_ref=caller", "source_ref=widget.py:2", "comparison_ref=test_widget.py:6", "fresh_verification_evidence_required=true"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q: %s", want, got)
		}
	}
	if strings.ContainsAny(got, "\x00") || strings.Contains(got, "evidence_ref=") || strings.Contains(got, "verification_probe_required") {
		t.Fatal("controller identity presented as source or probe mandate")
	}
	const symbol = "impact_obligation=s kind=changed_symbol symbol=caller verification_probe_required=true"
	if v.criterion(symbol) != symbol {
		t.Fatal("registration displaced a separate execution obligation")
	}
}
