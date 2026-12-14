package types

import "testing"

func TestIndependentExecutionFingerprintHMC396(t *testing.T) {
	plan := &ChangePlan{ID: "apply"}
	prior := PlanFingerprint(plan)
	spec := &WriteCommandObservation{WorkingDir: ".", Argv: []string{"test", "a b"}, Channel: WriteCommandStdout}
	c := WriteBehaviorContract{ID: "output", Required: true, Kind: WriteBehaviorStdout, Operator: WriteBehaviorOpEquals, Expected: "8\n", CommandObservation: spec}
	plan.BehaviorContracts = []WriteBehaviorContract{c}
	approved := PlanFingerprint(plan)
	if approved == prior {
		t.Error("adding a command binding did not invalidate an earlier approval")
	}
	plan.BehaviorContracts[0].Expected = "8"
	if PlanFingerprint(plan) == approved {
		t.Error("lost stdout trailing newline in approval")
	}
	plan.BehaviorContracts[0] = c
	spec.Argv = []string{"test", "a", "b"}
	if PlanFingerprint(plan) == approved {
		t.Error("lost argument boundaries in approval")
	}
	plan.BehaviorContracts = nil
	plan.CumulativeVerificationScope = &CumulativeVerificationScope{BehaviorContracts: []WriteBehaviorContract{c}}
	if PlanFingerprint(plan) == prior {
		t.Error("retained invocation omitted from approval")
	}
}
