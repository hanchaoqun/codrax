package types

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestIndependentCommandObservationOwnership(t *testing.T) {
	command := WriteCommandObservation{WorkingDir: "packages/widget", Argv: []string{"runner", "argument with spaces", ""}, Channel: WriteCommandStdout}
	exit := command
	exit.Channel = WriteCommandExitCode
	if command.SpecID() != exit.SpecID() {
		t.Fatal("channels must refer to the same specification, not two executions")
	}
	split := command
	split.Argv = []string{"runner", "argument", "with spaces", ""}
	moved := command
	moved.WorkingDir = "."
	if command.SpecID() == split.SpecID() || command.SpecID() == moved.SpecID() {
		t.Fatal("argv boundaries or directory lost in identity")
	}
	ind := WriteBehaviorContract{ID: "same-id", Required: true, Kind: WriteBehaviorStdout, Operator: WriteBehaviorOpSatisfies, CommandObservation: &command}
	other := WriteBehaviorContract{ID: "ordinary", Required: true, Kind: WriteBehaviorStdout, Operator: WriteBehaviorOpEquals, Expected: "ok"}
	cs := NormalizeWriteBehaviorContracts([]WriteBehaviorContract{ind, other}, nil)
	if len(cs) != 2 || !IsHardRequiredWriteBehaviorContract(cs[0]) {
		t.Fatalf("unpredicted independent result was dropped: %+v", cs)
	}
	source := &ChangePlan{ID: "source", BehaviorContracts: cs}
	follow := &ChangePlan{ID: "follow", CumulativeVerificationScope: &CumulativeVerificationScope{BehaviorContracts: cs}}
	wire, err := json.Marshal(follow)
	if err != nil {
		t.Fatal(err)
	}
	var reload ChangePlan
	if err = json.Unmarshal(wire, &reload); err != nil {
		t.Fatal(err)
	}
	if got := ChangePlanVerificationBehaviorContracts(&reload); !reflect.DeepEqual(got, cs) {
		t.Fatalf("lost cumulative binding: %+v", got)
	}
	r := VerificationConfidenceRecord{Source: "project_test_observation", Category: "project_test_contract_refs", Status: "satisfied", ContractRefs: []string{ind.ID, other.ID}, WitnessKind: WriteBehaviorWitnessProjectTest}
	report := &ChangeReport{PlanID: source.ID, Passed: true, VerificationConfidence: []VerificationConfidenceRecord{r}}
	if BehaviorContractRefHasVerificationWitness(source, report, ind.ID) || !BehaviorContractRefHasVerificationWitness(source, report, other.ID) {
		t.Fatal("native method loaned its process result or lost its own assertion")
	}
	rows := EffectiveVerificationConfidence(source, report)
	var foundMissing, foundOrdinary bool
	for _, row := range rows {
		if row.Status == "satisfied" && slices.Contains(row.ContractRefs, ind.ID) {
			t.Fatal("effective report promotes a foreign invocation")
		}
		foundOrdinary = foundOrdinary || (row.Status == "satisfied" && slices.Contains(row.ContractRefs, other.ID))
		foundMissing = foundMissing || (row.ReasonCode == independentCommandNotObserved && slices.Contains(row.ContractRefs, ind.ID))
	}
	if !foundOrdinary || !foundMissing || !reflect.DeepEqual(report.VerificationConfidence, []VerificationConfidenceRecord{r}) {
		t.Fatal("effective disclosure or original receipt changed")
	}
	if second := IndependentCommandConfidence(source, rows); !reflect.DeepEqual(rows, second) {
		t.Fatal("projection not idempotent")
	}
	for _, cat := range []string{"probe_contract_refs", "probe_soft_contract_refs", "project_test_contract_refs", "source_contract_refs"} {
		rec := VerificationConfidenceRecord{Category: cat, Status: "satisfied", ContractRefs: []string{ind.ID}}
		if VerificationConfidenceRecordCoversContract(rec, ind) {
			t.Fatalf("%s signed independent result", cat)
		}
	}
	legacy := ind
	legacy.CommandObservation = nil
	legacy.Subject = "original output"
	legacyPlan := &ChangePlan{ID: "earlier", BehaviorContracts: []WriteBehaviorContract{legacy}}
	legacyReport := &ChangeReport{PlanID: "earlier", Passed: true, VerificationConfidence: []VerificationConfidenceRecord{r}}
	artifacts := []VerificationProofArtifact{{Plan: legacyPlan, Report: legacyReport}, {Plan: source, Report: report}}
	if missing := missingCumulativeRequiredWriteBehaviorContractObservationIDs(artifacts); !slices.Contains(missing, ind.ID) {
		t.Fatalf("old ref signed different invocation: %+v", missing)
	}
	ledger := BuildVerificationProofLedger(source, report, artifacts[:1])
	var missing bool
	for _, item := range ledger.Obligations {
		if item.PlanID == source.ID && item.Kind == "behavior_contract" && item.ContractRef == ind.ID {
			if item.Status == VerificationProofLedgerItemCovered {
				t.Fatalf("old receipt resolved current ledger: %+v", item)
			}
			missing = missing || item.ReasonCode == independentCommandNotObserved
		}
	}
	if !missing {
		t.Fatal("final proof ledger lost the unresolved independent obligation")
	}
}

func TestIndependentCommandObservationContext(t *testing.T) {
	o := WriteCommandObservation{WorkingDir: "pkg", Argv: []string{"run", "literal\nword"}, Channel: WriteCommandStdout}
	c := WriteBehaviorContract{ID: "c", Kind: WriteBehaviorStdout, Required: true, CommandObservation: &o}
	text := renderWriteBehaviorContractContext(c)
	if !strings.Contains(text, `"argv":["run","literal\nword"]`) || !strings.Contains(text, `"channel":"stdout"`) || !strings.Contains(text, `"working_dir":"pkg"`) {
		t.Fatal(text)
	}
	packID := func() string {
		p := WriteContextPackFromWriteAnalysisIR(&WriteAnalysisIR{Request: WriteRequestModel{BehaviorContracts: []WriteBehaviorContract{c}}})
		for _, it := range p.Items {
			if it.Kind == "behavior_contract" {
				return it.ID
			}
		}
		t.Fatal("no consumer item")
		return ""
	}
	first := packID()
	o.WorkingDir = "other"
	if first == packID() {
		t.Fatal("two contexts collide on unchanged prose with different cwd")
	}
	o.Argv = []string{"run", strings.Repeat("x", 1000)}
	if text := o.Framing(); !strings.Contains(text, "omitted") || !strings.Contains(text, "stdout") || len(text) > 220 {
		t.Fatal("long spec silently became a partial command")
	}
	exit := o
	exit.Channel = WriteCommandExitCode
	if !strings.Contains(o.Framing(), o.SpecID()) || !strings.Contains(exit.Framing(), o.SpecID()) || !strings.Contains(exit.Framing(), "exit_code") {
		t.Fatal("long argv channels lost shared spec identity")
	}
	c.Expected = " x\n"
	if c.ExpectedForDisplay() != `" x\n"` {
		t.Fatal("significant stdout bytes lost in consumer view")
	}
}
