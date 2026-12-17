package types

import "strings"

// ProofBehaviorCriterion is the controller-owned wire form shared by dispatch
// and presentation. Required indexes the marker in strings.Fields(row).
// Unknown or ambiguous forms are left intact by both consumers.
type ProofBehaviorCriterion struct {
	Ref      string
	Legacy   bool
	Required int
}

func ParseProofBehaviorCriterion(row string) (ProofBehaviorCriterion, bool) {
	known := map[string]string{}
	required := -1
	for i, f := range strings.Fields(row) {
		key, val, ok := strings.Cut(f, "=")
		if !ok {
			return ProofBehaviorCriterion{}, false
		}
		switch key {
		case "impact_obligation", "kind", "contract_ref", "evidence_ref", "verification_probe_required":
			if _, duplicate := known[key]; duplicate {
				return ProofBehaviorCriterion{}, false
			}
			known[key] = val
			if f == "verification_probe_required=true" {
				required = i
			}
		}
	}
	if required < 0 || known["kind"] != "behavior_contract" || known["impact_obligation"] == "" {
		return ProofBehaviorCriterion{}, false
	}
	id, explicit := known["contract_ref"]
	if !explicit {
		id = known["evidence_ref"]
	}
	return ProofBehaviorCriterion{Ref: id, Legacy: !explicit, Required: required}, id != "" && !strings.Contains(id, ",")
}
