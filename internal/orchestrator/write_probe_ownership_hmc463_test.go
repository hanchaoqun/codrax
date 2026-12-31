package orchestrator

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// The emitter supplies no cumulative scope. Contract ownership has to come
// from the applied plan before the controller stamps the follow-up.
func TestHMC463FollowupProbeOwnersPublic(t *testing.T) {
	f := newControllerRegistrationSource(t, "slice-1", "def increment(value):\n    return value + 1\ndef previous(value):\n    return value - 1\n")
	o, source := f.o, f.source
	o.reportDir = filepath.Dir(f.sourceRef)
	ctx := o.busCtx
	mu := ctx.Mutable
	// Opaque IDs, one native test and two functions on the same path.
	for _, id := range []string{"c1", "c2", "c3"} {
		c := source.BehaviorContracts[0]
		c.ID, c.Expected = id, id+" value"
		source.BehaviorContracts = append(source.BehaviorContracts, c)
	}
	source.VerificationProbes = []types.VerificationProbe{
		{ID: "first", Language: "python", Code: "from value import previous\nprevious(3)", ChangedSymbolRefs: []string{"path:value.py", "previous"}, ContractRefs: []string{"c1"}},
		{ID: "second", Language: "python", Code: "from value import increment\nincrement(3)", ChangedSymbolRefs: []string{"increment", "path:value.py"}, ContractRefs: []string{"c2"}},
	}
	source.ProjectTestObservations = []types.ProjectTestObservation{{ID: "native", TestPath: "test_value.py", AssertionSuite: "test_value.ValueTest", AssertionID: "test_increment", ContractRefs: []string{"c3"}}}
	if err := types.WritePlanToFile(source, f.sourceRef); err != nil {
		t.Fatal(err)
	}
	f.ir.Request.BehaviorContracts = source.BehaviorContracts
	mu.SetWriteAnalysisIR(f.ir)
	mu.SetChangePlan(source)
	run := mu.WriteWorkflowRun()
	run.Batches[1].SuccessCriteria = []string{
		"impact_obligation=one kind=behavior_contract paths=value.py contract_ref=c1 verification_probe_required=true",
		"impact_obligation=two kind=behavior_contract paths=value.py contract_ref=c2 verification_probe_required=true",
		"impact_obligation=three kind=behavior_contract paths=value.py contract_ref=c3 verification_probe_required=true",
	}
	mu.SetWriteWorkflowRun(run)
	ctx.PipelineStage = types.StagePlan
	o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
		*steps++
		controllerRegistrationTool(t, ctx, (&tool.EmitChangePlan{}).Execute, map[string]any{
			"summary": "Recheck the already-applied implementation", "changes": []any{},
			"verification_probes": []types.VerificationProbe{{
				ID: "third", Language: "python", Code: "from value import increment\nassert increment(5) == 6",
				ChangedSymbolRefs: []string{"path:value.py", "increment"}, ContractRefs: []string{"increment-result"},
			}},
		})
		p := mu.ChangePlan()
		if !types.IsPersistedProofProbeOnlyPlan(p) || p.CumulativeVerificationScope != nil || !slices.Equal(p.VerificationProbes[0].ContractRefs, []string{"increment-result"}) {
			t.Fatalf("unexpected public plan: %+v", p.VerificationProbes)
		}
		return &agent.StageOutput{}, nil
	}
	if err := o.runControllerPlanBatch(&writeflow.WriteBatchPlan{ID: "proof", Purpose: "verification_proof_followup"}, new(int)); err != nil {
		t.Fatal(err)
	}
	if got := mu.ChangePlan().VerificationProbes[0].ContractRefs; !slices.Equal(got, []string{"increment-result", "c2"}) {
		t.Fatalf("wrong follow-up contract ownership: %q", got)
	}
}

func TestHMC463ContractProbeBoundaries(t *testing.T) {
	c := types.WriteBehaviorContract{ID: "c", Kind: types.WriteBehaviorObservable, Required: true, Subject: "same/path::misleading"}
	path := "path:lib/data.py"
	for _, tc := range []struct {
		name         string
		probe, owner []string
		fields       string
		want         bool
	}{
		{"only_declaration", []string{path, "Load"}, nil, "paths=lib/data.py", false},
		{"criterion_symbol", []string{path, "Load"}, nil, "path=lib/data.py symbol=Load", true},
		{"same_path", []string{path, "Load"}, []string{path, "Save"}, "paths=lib/data.py", false},
		{"same_name", []string{path, "Load"}, []string{"path:peer/data.py", "Load"}, "", false},
		{"same_owner", []string{path, "Load"}, []string{"Load", path}, "", true},
		{"other_path_in_row", []string{path, "Load"}, []string{path, "Load"}, "paths=peer/data.py", false},
		{"other_symbol_in_row", []string{path, "Load"}, []string{path, "Load"}, "symbol=load", false},
		{"path_does_not_own_method", []string{path}, []string{path, "Load"}, "", false},
		{"native", []string{path}, nil, "code=project_test_assertion_not_observed", false},
		{"replaced", []string{path}, []string{path}, "", false},
		{"conflicting", []string{path, "Load"}, []string{path, "Load"}, "", false},
		{"symbol_without_path", []string{path, "Load"}, nil, "symbol=Load", false},
		{"legacy_file", []string{path}, nil, "paths=lib/data.py", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := &types.ChangePlan{BehaviorContracts: []types.WriteBehaviorContract{c}}
			source := &types.ChangePlan{BehaviorContracts: []types.WriteBehaviorContract{c}}
			if tc.owner != nil {
				source.VerificationProbes = []types.VerificationProbe{{ID: "a", ChangedSymbolRefs: tc.owner, ContractRefs: []string{"c"}}}
			}
			switch tc.name {
			case "replaced":
				source.BehaviorContracts[0].Expected = "stale"
			case "conflicting":
				source.VerificationProbes = append(source.VerificationProbes, types.VerificationProbe{ID: "b", ChangedSymbolRefs: []string{path, "Save"}, ContractRefs: []string{"c"}})
			}
			criteria := []string{"impact_obligation=x kind=behavior_contract contract_ref=c " + tc.fields}
			slices.Sort(tc.probe)
			if got := ownsProofProbeRef(plan, source, "c", tc.probe, criteria); got != tc.want {
				t.Fatalf("completion=%v want %v", got, tc.want)
			}
		})
	}
}

func TestHMC463SingleFileCompletion(t *testing.T) {
	o := &Orchestrator{}
	p := &types.ChangePlan{
		TargetPaths:        []string{"pkg/a.py"},
		BehaviorContracts:  []types.WriteBehaviorContract{{ID: "c"}},
		VerificationProbes: []types.VerificationProbe{{ID: "p"}},
	}
	for _, symbol := range []string{"path:pkg/a.py", "path:pkg/b.py", "other"} {
		criteria := []string{"kind=behavior_contract contract_ref=c", "kind=changed_symbol symbol=" + symbol}
		var want []string
		if symbol == "path:pkg/a.py" {
			want = []string{"c"}
		}
		if got := o.proofProbeAdditions(nil, criteria, p); !slices.Equal(got, want) {
			t.Fatalf("%s: got %v, want %v", symbol, got, want)
		}
	}
}
