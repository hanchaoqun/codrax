package types

import (
	"reflect"
	"testing"
)

func TestHMC398IndependentDebtPartition(t *testing.T) {
	c := WriteBehaviorContract{ID: "process", Kind: WriteBehaviorCommandResult, Required: true, Operator: WriteBehaviorOpSatisfies, Polarity: WriteBehaviorPolarityExpected, CommandObservation: &WriteCommandObservation{WorkingDir: ".", Argv: []string{"check"}, Channel: WriteCommandExitCode}}
	plan := &ChangePlan{BehaviorContracts: []WriteBehaviorContract{c}}
	missing := VerificationConfidenceRecord{Status: "missing", Source: "verification_probe", Category: "probe_contract_refs", ReasonCode: "verification_probe_missing_required_contract_ref", ContractRefs: []string{"unrelated", "process", "other"}}
	native := VerificationConfidenceRecord{Status: "missing", Source: "project_test_observation", Category: "project_test_contract_refs", ReasonCode: VerificationProjectTestAssertionNotObservedReasonCode, ContractRefs: []string{"process"}}
	failed, unknown, noRefs := missing, native, missing
	failed.Status = "failed"
	unknown.ReasonCode = "future_diagnostic"
	noRefs.ContractRefs = nil
	in := []VerificationConfidenceRecord{missing, native, failed, unknown, noRefs}
	out := IndependentCommandConfidence(plan, in)
	kept := missing
	kept.ContractRefs = []string{"unrelated", "other"}
	if len(out) != 5 || !reflect.DeepEqual(out[:4], []VerificationConfidenceRecord{kept, failed, unknown, noRefs}) || out[4].ReasonCode != independentCommandNotObserved || !reflect.DeepEqual(out[4].ContractRefs, []string{"process"}) {
		t.Fatalf("wrong ownership or lost diagnostics: %+v", out)
	}
	if !reflect.DeepEqual(out, IndependentCommandConfidence(plan, out)) || !reflect.DeepEqual(missing.ContractRefs, []string{"unrelated", "process", "other"}) {
		t.Fatal("non-idempotent projection or mutation")
	}
}
