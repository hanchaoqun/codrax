package tool

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

const originTestFile = "tests/original.py"

func emitCommandOriginFixture(t *testing.T, objective, echo string, constraints []types.WriteConstraint, contracts []types.WriteBehaviorContract, specs []writeRequestedInvocation) (*types.WriteAnalysisIR, types.ToolResult) {
	t.Helper()
	ctx := protectedReadBus(t, originTestFile)
	ctx.Mutable.SetObjective(objective)
	ctx.Mutable.AppendDispatchToolResult(protectedReadResult(t, ctx, originTestFile))
	payload := map[string]any{"raw_request": echo, "task": map[string]string{"summary": "Preserve behavior"}, "risk": map[string]string{"overall": "low"}, "constraints": constraints, "behavior_contracts": contracts}
	if specs != nil {
		payload["command_invocations"] = specs
	}
	wire, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	got, err := (&EmitWriteAnalysis{}).Execute(ctx, wire)
	if err != nil {
		t.Fatal(err)
	}
	return ctx.Mutable.WriteAnalysisIR(), got
}

func TestMixedWriteCommandRequestOriginPublic(t *testing.T) {
	existing := types.WriteConstraint{Kind: types.WriteConstraintRunExistingTest, Target: originTestFile}
	spec := writeRequestedInvocation{WorkingDir: ".", Argv: []string{"python3", "-m", "unittest", "pkg.checks"}, ExitCodeRef: "out"}
	const literal = "python3 -m unittest pkg.checks"
	contracts := []types.WriteBehaviorContract{{ID: "out", Kind: types.WriteBehaviorCommandResult, Subject: "separate outcome"}}
	for _, tc := range []struct {
		name, objective, echo, note, dir, origin string
		args                                     []string
	}{
		{"selected_runner", "Run the existing checks.", "", "", "", "", nil},
		{"do_not_trust_echo", "Run the existing checks.", literal, literal, "", "", nil},
		{"no_objective", "", literal, literal, "", "", nil},
		{"explicit_unittest", "Compare the baseline. Separately try\n " + literal + "\nthen discuss.", "", literal, ".", types.WriteCommandArgvMention, nil},
		{"explicit_alternative_command", "Report from `count --view 'two words' ''`.", "", "count --view 'two words' ''", ".", types.WriteCommandArgvMention, []string{"count", "--view", "two words", ""}},
		{"dir_mentioned_elsewhere", "Use old/dir for the other check. Separately run `" + literal + "`.", "", literal, "old/dir", types.WriteCommandArgvMention, nil},
		{"scoped_literal", "Run `cd sub && " + literal + "`.", "", "cd sub && " + literal, "sub", types.WriteCommandScopedMention, nil},
		{"scoped_mismatch", "Run `cd other && " + literal + "`.", "", "cd other && " + literal, "sub", "", nil},
		{"repeated_excerpt", literal + "; then " + literal, "", literal, ".", "", nil},
		{"legacy_prefix_is_not_vector", "Inspect python3 -c 'x y' extra.", "", "", ".", "", []string{"python3", "-c", "x y"}},
		{"cited_prefix_is_not_vector", "Inspect `python3 -c 'x y' extra`.", "", "python3 -c 'x y'", ".", "", []string{"python3", "-c", "x y"}},
		{"cited_partial_program", "Inspect `oldpython3 -c 'x y'`.", "", "python3 -c 'x y'", ".", "", []string{"python3", "-c", "x y"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := spec
			if tc.dir != "" {
				s.WorkingDir = tc.dir
			}
			if tc.args != nil {
				s.Argv = tc.args
			}
			hints := []types.WriteConstraint{existing}
			if tc.note != "" {
				hints = append(hints, types.WriteConstraint{Kind: writeConstraintCommandLiteral, Target: "out", Note: tc.note})
			}
			ir, r := emitCommandOriginFixture(t, tc.objective, tc.echo, hints, contracts, []writeRequestedInvocation{s})
			if tc.origin == "" {
				if r.Success || ir != nil {
					t.Fatal("accepted unsupported concrete command scope")
				}
				return
			}
			if !r.Success || len(ir.Request.BehaviorContracts) != 1 {
				t.Fatal(r.Summary)
			}
			o := ir.Request.BehaviorContracts[0].CommandObservation
			if o == nil || o.LiteralSupport != tc.origin || o.WorkingDir != s.WorkingDir || !slices.Equal(s.Argv, o.Argv) {
				t.Fatalf("wrong lexical support: %+v", o)
			}
			if tc.origin == types.WriteCommandArgvMention && !strings.Contains(o.Framing(), types.WriteCommandArgvMention) {
				t.Fatal("render implied that cwd was witnessed")
			}
		})
	}
	// Repairing the false mixed proposal by retaining the actual file-selected
	// test needs no spurious command or independent result at all.
	ir, r := emitCommandOriginFixture(t, "Run the existing checks.", "", []types.WriteConstraint{existing}, nil, nil)
	if !r.Success || len(ir.Request.Constraints) != 1 || len(ir.Request.BehaviorContracts) != 0 {
		t.Fatal(r.Summary)
	}
}

func TestUnresolvedWriteCommandRequestCannotBeSigned(t *testing.T) {
	const phrase = "show what the separate report produces"
	const objective = "Run the existing tests, then " + phrase + "."
	constraints := []types.WriteConstraint{
		{Kind: types.WriteConstraintRunExistingTest, Target: originTestFile},
		{Kind: types.WriteConstraintUnresolvedCommand, Target: "stdout", Note: phrase},
		{Kind: types.WriteConstraintUnresolvedCommand, Target: "result", Note: phrase},
	}
	contracts := []types.WriteBehaviorContract{{ID: "stdout", Kind: types.WriteBehaviorStdout, Expected: " end\n"}, {ID: "result", Kind: types.WriteBehaviorCommandResult, Expected: " 0\n"}}
	ir, r := emitCommandOriginFixture(t, objective, "", constraints, contracts, nil)
	if !r.Success {
		t.Fatal(r.Summary)
	}
	for i, c := range ir.Request.BehaviorContracts {
		o := c.CommandObservation
		if o == nil || o.SpecID() != "" || len(o.Argv) != 0 || o.WorkingDir != "" || o.UnresolvedRequestQuote != phrase || !types.IsHardRequiredWriteBehaviorContract(c) || o.Channel != []string{types.WriteCommandStdout, types.WriteCommandUnspecified}[i] || c.Expected != contracts[i].Expected {
			t.Fatalf("guessed or lost unresolved identity: %+v", c)
		}
	}
	// A typed test receipt or probe cannot establish either still-unknown
	// observation, even after the plan has been persisted and reopened.
	serialized, _ := json.Marshal(types.ChangePlan{ID: "source", BehaviorContracts: ir.Request.BehaviorContracts})
	var persisted types.ChangePlan
	if err := json.Unmarshal(serialized, &persisted); err != nil {
		t.Fatal(err)
	}
	report := &types.ChangeReport{PlanID: "source", Passed: true, VerificationConfidence: []types.VerificationConfidenceRecord{{Source: "project_test_observation", Category: "project_test_contract_refs", Status: "satisfied", ContractRefs: []string{"stdout", "result"}, WitnessKind: types.WriteBehaviorWitnessProjectTest}}}
	missing := false
	for _, row := range types.EffectiveVerificationConfidence(&persisted, report) {
		if row.Status == "satisfied" && (slices.Contains(row.ContractRefs, "stdout") || slices.Contains(row.ContractRefs, "result")) {
			t.Fatal("a test row signed unresolved process output")
		}
		if row.Status == "missing" && slices.Contains(row.ContractRefs, "stdout") && slices.Contains(row.ContractRefs, "result") {
			missing = true
		}
	}
	if !missing || types.BehaviorContractRefHasVerificationWitness(&persisted, report, "stdout") {
		t.Fatal("lost unresolved debt on reload")
	}
	for _, category := range []string{"project_test_contract_refs", "probe_contract_refs", "behavior_contract"} {
		rc := *report
		row := report.VerificationConfidence[0]
		row.Category = category
		rc.VerificationConfidence = []types.VerificationConfidenceRecord{row}
		var unresolved []string
		for _, item := range types.BuildVerificationProofLedger(&persisted, &rc, nil).Obligations {
			if item.Kind == "behavior_contract" && item.PlanID == persisted.ID && item.ReasonCode == "independent_command_execution_not_observed" && item.Status == types.VerificationProofLedgerItemMissing {
				unresolved = append(unresolved, item.ContractRef)
			}
		}
		if !slices.Contains(unresolved, "result") || !slices.Contains(unresolved, "stdout") {
			t.Fatalf("ledger lost unresolved channels for %s: %v", category, unresolved)
		}
	}
	retry := slices.Clone(ir.Request.BehaviorContracts)
	wire, err := UnbindWriteRequestedInvocationsForRetry(retry, constraints...)
	if err != nil || len(wire) != 0 || retry[0].CommandObservation != nil {
		t.Fatal("invented an executable on retry", err)
	}
	next, r := emitCommandOriginFixture(t, objective, "", constraints, retry, nil)
	if !r.Success || !reflect.DeepEqual(ir.Request.BehaviorContracts, next.Request.BehaviorContracts) {
		t.Fatal("lost an unresolved request on retry", r.Summary)
	}
	for _, tc := range []struct {
		name, objective string
		change          func([]types.WriteConstraint, []types.WriteBehaviorContract)
	}{
		{"wrong_request", "Run tests", func(_ []types.WriteConstraint, _ []types.WriteBehaviorContract) {}},
		{"ambiguous_quote", phrase + "; " + phrase, func(_ []types.WriteConstraint, _ []types.WriteBehaviorContract) {}},
		{"wrong_ref", objective, func(c []types.WriteConstraint, _ []types.WriteBehaviorContract) { c[1].Target = "absent" }},
		{"duplicate_ref", objective, func(c []types.WriteConstraint, _ []types.WriteBehaviorContract) { c[2].Target = c[1].Target }},
		{"observed", objective, func(_ []types.WriteConstraint, c []types.WriteBehaviorContract) { c[0].Polarity = " OBSERVED " }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, c := slices.Clone(constraints), slices.Clone(contracts)
			tc.change(h, c)
			_, r := emitCommandOriginFixture(t, tc.objective, objective, h, c, nil)
			if r.Success {
				t.Fatal("accepted unsupported proof")
			}
		})
	}
}
