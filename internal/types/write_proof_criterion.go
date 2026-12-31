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
	known, required := proofCriterionFields(row, "behavior_contract")
	if required < 0 {
		return ProofBehaviorCriterion{}, false
	}
	id, explicit := known["contract_ref"]
	if !explicit {
		id = known["evidence_ref"]
	}
	return ProofBehaviorCriterion{Ref: id, Legacy: !explicit, Required: required}, id != "" && !strings.Contains(id, ",")
}

// ParseProofCallerCriterion selects an outstanding observation, not a
// behavior assertion or a changed symbol, even for the same function.
// The result is for planner guidance, never an execution grant or proof.
func ParseProofCallerCriterion(row string) (target string, ok bool) {
	fields, required := proofCriterionFields(row, "caller_observation")
	if required < 0 || fields["code"] != "caller_observation_missing" ||
		fields["source"] != "verification_proof_ledger" || fields["evidence_ref"] != "verification_probe" ||
		fields["contract_ref"] != "" || fields["symbol"] != "" {
		return "", false
	}
	target, ok = strings.CutPrefix(fields["impact_obligation"], "verification-proof-ledger:caller:")
	file, signature, split := strings.Cut(target, "::")
	if !ok || !split || file == "" || fields["path"] != file || !callerSignature.MatchString(signature) {
		return "", false
	}
	return target, true
}

func proofCriterionFields(row, kind string) (map[string]string, int) {
	known := map[string]string{}
	required := -1
	for i, f := range strings.Fields(row) {
		key, val, ok := strings.Cut(f, "=")
		if !ok {
			return nil, -1
		}
		if kind == "behavior_contract" {
			// Legacy behavior criteria permit uninterpreted auxiliary fields.
			switch key {
			case "impact_obligation", "kind", "contract_ref", "evidence_ref", "verification_probe_required":
			default:
				continue
			}
		}
		if _, duplicate := known[key]; duplicate {
			return nil, -1
		}
		known[key] = val
		if f == "verification_probe_required=true" {
			required = i
		}
	}
	if required < 0 || known["kind"] != kind || known["impact_obligation"] == "" {
		return nil, -1
	}
	return known, required
}
