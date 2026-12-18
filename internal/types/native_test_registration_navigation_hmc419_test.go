package types

import (
	"slices"
	"strings"
	"testing"
)

// A bounded work queue is not the complete set of source references.
// Use the public installation and display path; fixtures model a retained
// execution receipt, not a fresh test run or a proof.
func TestHMC419NativeMethodNavigation(t *testing.T) {
	plan, report := nativeRegistrationProofFixture(t)
	delivery := plan.NativeTestRegistration.Delivery
	r := &report.ExistingTestExecutions[0]
	report.PlanID, r.PlanID = delivery.SourcePlanID, delivery.SourcePlanID
	r.NativeTestRegistrationDigest = ""
	r.AssertionSourceRanges = []ExistingTestAssertionSourceRange{
		{AssertionDigest: r.AssertionDigests[0], LineStart: 7, LineEnd: 10},
	}
	r.AssertionSourceSHA256 = r.MethodSourceDigest(report.ExecutedCommands[0].InvocationID)
	at := func(id, ref string) WriteBehaviorContract {
		c := plan.BehaviorContracts[0]
		c.ID, c.EvidenceRef = id, ref
		return c
	}
	method := r.TestPath + ":10"
	command := at("shell-result", method)
	command.CommandObservation = &WriteCommandObservation{Channel: "stdout"}
	comparison := at("compare", method)
	comparison.Comparator = &WriteBehaviorComparator{Relation: WriteBehaviorComparatorSameAs, EvidenceRef: r.TestPath + ":5"}
	unknown := at("unknown", "unresolved")
	unknown.Comparator = &WriteBehaviorComparator{Relation: WriteBehaviorComparatorSameAs, EvidenceRef: "../external.py:3"}
	other := at("other", "other.py:8")
	other.Comparator = &WriteBehaviorComparator{Relation: WriteBehaviorComparatorSameAs, EvidenceRef: "other.py:7"}
	contracts := []WriteBehaviorContract{
		at("direct", method), at("import", r.TestPath+":3"), unknown, other,
		at("additional", "./"+method), comparison, command,
	}
	mu := NewMutableState("verify")
	batch := WriteWorkflowBatch{ID: "proof", Purpose: "verification_proof_followup", Status: WriteWorkflowBatchReadyToPlan}
	for _, c := range contracts[:4] {
		batch.SuccessCriteria = append(batch.SuccessCriteria, "impact_obligation=proof kind=behavior_contract contract_ref="+c.ID+" verification_probe_required=true")
	}
	mu.SetWriteWorkflowRun(&WriteWorkflowRun{RunID: "run", ActiveBatchID: batch.ID, Status: WriteWorkflowRunInProgress, Batches: []WriteWorkflowBatch{batch}})
	show := func(cs []WriteBehaviorContract) string {
		t.Helper()
		if err := mu.AuthorizeNativeTestRegistration("/repo", delivery, cs, plan.TargetPaths); err != nil {
			t.Fatal(err)
		}
		mu.InstallNativeTestRegistrationIdentity(mu.NativeTestRegistrationAuthorization().ID, report)
		out := mu.NativeTestRegistrationIdentitySnapshot("/repo")
		if len(out) > 8192 || len(mu.NativeTestRegistrationIdentityChoices("/repo")) != 1 || strings.Contains(out, "shell-result") {
			t.Fatal("navigation changed identity, exceeded budget or mixed a command with method evidence")
		}
		return out
	}

	before := existingIntentConsumerBytes(t, report)
	got := show(contracts)
	for _, want := range []string{
		`"lines":[7,10],"in_range":["direct","additional","compare"]`,
		`"outside_shown_methods":[{"contract_ref":"import","file":"` + r.TestPath + `","lines":[3,3]}`,
		`{"contract_ref":"compare","file":"` + r.TestPath + `","lines":[5,5],"comparison":true}`,
		`"unlocated":["unknown"]`,
		`"no_shown_range":["other"]`,
		`"unlocated_comparisons":["unknown"]`,
		`"no_shown_comparison_range":["other"]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing distinct navigation: %s", want)
		}
	}
	if before != existingIntentConsumerBytes(t, report) || mu.ChangeReport() != nil || mu.NativeTestRegistrationExecutionAuthorized(plan, "/repo") {
		t.Fatal("navigation changed evidence or authorized verification")
	}
	if out := show([]WriteBehaviorContract{unknown, other, command}); strings.Contains(out, `"lines":`) || strings.Contains(out, "outside_shown_methods") {
		t.Fatal("unrelated files or unresolved anchors consumed historical method scope")
	}
	full := append(slices.Clone(contracts), at(strings.Repeat("x", 8192), r.TestPath+":6"))
	if out := show(full); !strings.Contains(out, `"in_range":["direct","additional","compare"]`) || strings.Contains(out, strings.Repeat("x", 20)) {
		t.Fatal("large optional reference displaced trusted method lines or was clipped")
	}
	r.AssertionSourceSHA256 = ""
	if out := show(contracts); strings.Contains(out, "outside_shown_methods") || strings.Contains(out, `"in_range"`) {
		t.Fatal("missing receipt promoted to a range decision")
	}
}
