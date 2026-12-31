package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

const relation461 = `{"id":"shape","kind":"file_layout","operator":"satisfies","polarity":"expected","subject":"widget.py","independent_functions":{"first":"upper","second":"lower"},"expected":"","required":true,"evidence_ref":"widget.py:1"}`

func TestHMC461StructureAdmission(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{"upper", "upper"}, {"upper", "lower"}, {"upper", "a(x)"}, {"file_layout", "invariant"}, {"satisfies", "equals"},
		{`"required":true`, `"required":false`}, {`"expected":""`, `"expected":"returns 5"`}, {"widget.py", "../widget.py"},
	} {
		bus := newTestBusForWriteAnalysis()
		atom := strings.Replace(relation461, tc.from, tc.to, 1)
		res, err := (&EmitWriteAnalysis{}).Execute(bus, json.RawMessage(`{"task":{"kind":"bugfix","scope":"micro","summary":"change behavior"},"risk":{"overall":"low"},"behavior_contracts":[`+atom+`]}`))
		if err != nil || res.Success != (tc.from == tc.to) {
			t.Fatalf("%s: %v %s", atom, err, res.Summary)
		}
		if !res.Success {
			continue
		}
		cs := bus.Mutable.WriteAnalysisIR().Request.BehaviorContracts
		if len(cs) != 1 || !types.IsHardRequiredWriteBehaviorContract(cs[0]) || len(probeCoverageContractRefs(cs)) != 0 || types.IsWriteBehaviorSourceOutline(cs[0]) {
			t.Fatal(cs)
		}
		if ok, _ := types.PlannerSupersedableWriteBehaviorContract(cs[0]); ok {
			t.Fatal("mandatory structure check could be retired")
		}
		p := &types.ChangePlan{BehaviorContracts: cs, VerificationProbes: []types.VerificationProbe{{ContractRefs: []string{"shape"}}}}
		if msg, _, _ := validatePlanBehaviorContractRefs(p); !strings.Contains(msg, "delivered definitions") {
			t.Fatal(msg)
		}
		p.VerificationProbes = nil
		p.ProjectTestObservations = []types.ProjectTestObservation{{ContractRefs: []string{"shape"}}}
		if msg, _, _ := validatePlanBehaviorContractRefs(p); !strings.Contains(msg, "delivered definitions") {
			t.Fatal(msg)
		}
	}
}

func TestHMC461StructureNeverSilentlyDropped(t *testing.T) {
	var prefix string
	for i := 0; i < types.MaxWriteBehaviorContracts; i++ {
		prefix += fmt.Sprintf(`{"id":"a%d","kind":"observable","expected":"test"},`, i)
	}
	for _, atoms := range []string{prefix + relation461, relation461 + "," + relation461, `{"kind":"observable","expected":"first"},` + strings.Replace(relation461, "shape", "contract-1", 1)} {
		bus := newTestBusForWriteAnalysis()
		res, err := (&EmitWriteAnalysis{}).Execute(bus, json.RawMessage(`{"task":{"kind":"bugfix","scope":"micro","summary":"change behavior"},"risk":{"overall":"low"},"behavior_contracts":[`+atoms+`]}`))
		if err != nil || res.Success || !strings.Contains(res.Summary, "unique ID") || bus.Mutable.WriteAnalysisIR() != nil {
			t.Fatal(err, res.Summary)
		}
	}
}

func TestHMC461StructureNoCheckoutParser(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "python3"), []byte("not a parser"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	if got := relationParser(&types.BusContext{RepoRoot: root}); got != "" {
		t.Fatal(got)
	}
}

func TestHMC461StructurePublic(t *testing.T) {
	if _, ok := resolvePythonDryBuildRunner(); !ok {
		t.Skip("no usable Python")
	}
	ctx, p := b1575PythonExecutionSourceContext(t, "def upper(x):\n    return x + 2\n\ndef lower(y):\n    return y - 2\n", "import widget\nassert widget.upper(3)==5\n", []int{2, 5})
	var c types.WriteBehaviorContract
	if err := json.Unmarshal([]byte(relation461), &c); err != nil {
		t.Fatal(err)
	}
	p.BehaviorContracts = append(p.BehaviorContracts, c)
	ctx.Mutable.SetChangePlan(p)
	r := b1575PublicPythonReport(t, ctx)
	if !types.BehaviorContractRefHasVerificationWitness(p, r, c.ID) || types.BehaviorContractRefHasVerificationWitness(p, r, "value-result") {
		t.Fatalf("wanted only structural witness; got %+v", types.EffectiveVerificationConfidence(p, r))
	}
	if len(r.FunctionRelations) != 1 || r.FunctionRelations[0].Lines != [2]int{1, 4} {
		t.Fatal(r.FunctionRelations)
	}
	for _, item := range types.BuildVerificationProofLedger(p, r, nil).Obligations {
		if item.ContractRef == c.ID && item.Status != types.VerificationProofLedgerItemCovered {
			t.Fatalf("unresolved current check: %+v", item)
		}
	}
	altered := *p
	altered.BehaviorContracts = append([]types.WriteBehaviorContract(nil), p.BehaviorContracts...)
	altered.BehaviorContracts[1].IndependentFunctions = &types.WriteFunctionPair{First: "upper", Second: "other"}
	if types.PlanFingerprint(p) == types.PlanFingerprint(&altered) || types.BehaviorContractRefHasVerificationWitness(&altered, r, c.ID) {
		t.Fatal("other declaration kept the original approval or receipt")
	}
	stale := *r
	stale.FunctionRelations = nil
	changed := *p
	changed.ID = "next"
	stale.PlanID = changed.ID
	if types.BehaviorContractRefHasVerificationWitness(&changed, &stale, c.ID) {
		t.Fatal("stored labels became proof")
	}
	ledger := types.BuildVerificationProofLedger(&changed, &stale, []types.VerificationProofArtifact{{Plan: p, Report: r}})
	var missing bool
	for _, item := range ledger.Obligations {
		if item.ContractRef == c.ID && item.PlanID == changed.ID && item.Status == types.VerificationProofLedgerItemMissing {
			missing = true
		}
	}
	if !missing {
		t.Fatal("prior source discharged missing check")
	}
	r.FunctionRelations[0].Lines[0]++
	if types.BehaviorContractRefHasVerificationWitness(p, r, c.ID) {
		t.Fatal("corrupt line receipt")
	}
	other := *p
	other.WorktreePath = t.TempDir()
	ctx.Mutable.SetChangePlan(&other)
	if got := b1575PublicPythonReport(t, ctx); len(got.FunctionRelations) != 0 {
		t.Fatal("proof issued for another worktree")
	}
}

func TestHMC461StructureClosedExpressions(t *testing.T) {
	if _, ok := resolvePythonDryBuildRunner(); !ok {
		t.Skip("no usable Python")
	}
	pair := types.WriteFunctionPair{First: "price", Second: "tax"}
	for _, tc := range []struct {
		src  string
		want bool
	}{
		{"def price(n: int): return n*2 if n else 0\ndef tax(i): return i/5 # price()\n", true},
		{"def price(n): return tax(n)\ndef tax(i): return i", false},
		{"def price(n): return n\ndef tax(i): return price(i)", false},
		{"def price(n): return n\ndef tax(i): return alias(i)\nalias=price", false},
		{"def price(n): return n\ndef tax(i): return i\ndef tax(y): return y", false},
		{"def price(n): return n\n@wrapper\ndef tax(i): return i", false},
		{"def price(n): return n\ndef tax(i): return globals()['price'](i)", false},
		{"def price(n): return n\ndef tax(i): return i\ninvalid(", false},
		{"def price(n): return n", false},
	} {
		_, ok := pythonIndependentFunctions(context.Background(), pythonSyntaxCheckInterpreter(nil), []byte(tc.src), pair)
		if ok != tc.want {
			t.Errorf("%s: %t", tc.src, ok)
		}
	}
}
