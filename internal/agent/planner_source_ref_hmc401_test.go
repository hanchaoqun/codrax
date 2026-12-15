package agent

import (
	"github.com/hanchaoqun/codrax/internal/types"
	"strings"
	"testing"
)

func TestHMC401CriterionSeparatesSource(t *testing.T) {
	v := &plannerProofPresentation{grant: &types.NativeTestRegistrationAuthorization{Contracts: []types.WriteBehaviorContract{{ID: "out", EvidenceRef: "checks/test_value.py:9-10"}}}}
	prefix := "impact_obligation=a kind=behavior_contract verification_probe_required=true "
	for _, fields := range []string{"evidence_ref=out", "contract_ref=out evidence_ref=out", "contract_ref=out"} {
		got := v.criterion(prefix + fields)
		if strings.Contains(got, "evidence_ref=out") || strings.Count(got, "contract_ref=out") != 1 || !strings.Contains(got, "source_ref=checks/test_value.py:9-10") || !strings.Contains(got, "fresh_verification_evidence_required=true") {
			t.Errorf("conflated criterion: %s", got)
		}
	}
	unmapped := prefix + "evidence_ref=checks/test_value.py:9-10"
	if v.criterion(unmapped) != unmapped {
		t.Fatal("treated a location as a contract ID")
	}
}
