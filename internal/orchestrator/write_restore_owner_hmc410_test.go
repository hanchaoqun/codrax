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

// The public emitter has already accepted the probe. A durable follow-up
// predating command separation must not add back an ineligible observation.
func TestHMC410RestoredProbeReferenceOwners(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workflow.json")
	run := &types.WriteWorkflowRun{
		RunID: "restore", ActiveBatchID: "proof", Status: types.WriteWorkflowRunInProgress,
		Batches: []types.WriteWorkflowBatch{{
			ID: "proof", Status: types.WriteWorkflowBatchReadyToPlan, Purpose: "verification_proof_followup",
			Goal: "check increment", ExpectedPaths: []string{"value.py"},
			SuccessCriteria: []string{
				"impact_obligation=first kind=behavior_contract contract_ref=output",
				"impact_obligation=second kind=behavior_contract contract_ref=negative,exit,missing",
				"impact_obligation=third kind=behavior_contract contract_ref=positive,negative",
			},
		}},
		ProgressLedger: []types.WriteWorkflowProgress{{BatchID: "source", ReasonCode: "verification_proof_followup_requested"}},
	}
	if err := types.WriteWorkflowRunToFile(run, path); err != nil {
		t.Fatal(err)
	}
	restored, err := types.LoadWriteWorkflowRunFromFile(path)
	if err != nil || restored == nil {
		t.Fatalf("load workflow: %v", err)
	}
	mu := types.NewMutableState("check increment")
	mu.SetWriteWorkflowRun(restored)
	mu.SetWriteAnalysisIR(&types.WriteAnalysisIR{Request: types.WriteRequestModel{
		BehaviorContracts: []types.WriteBehaviorContract{
			{ID: "positive", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpEquals, Expected: "5", Required: true},
			{ID: "negative", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpEquals, Expected: "-4", Required: true},
			{ID: "output", Kind: types.WriteBehaviorStdout, Required: true, Operator: types.WriteBehaviorOpSatisfies,
				CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandStdout, WorkingDir: ".", Argv: []string{"python3", "value.py"}}},
			{ID: "exit", Kind: types.WriteBehaviorCommandResult, Operator: types.WriteBehaviorOpSatisfies, Source: types.WriteBehaviorContractSourcePlanningOnlyUngrounded,
				CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandExitCode, WorkingDir: ".", Argv: []string{"python3", "value.py"}}},
		},
	}})
	ar, sr, sar := buildRegistries(nil)
	o := New(types.PipelineSettings{WriteWorkflowEngine: types.WriteWorkflowEngineController}, ar, sr, sar)
	o.busCtx = &types.BusContext{Mutable: mu, Mode: types.ModeApply, PipelineStage: types.StagePlan, AnalysisIR: &types.AnalysisIR{}, WorkDir: t.TempDir(), RepoRoot: t.TempDir()}
	o.cancelTokenPtr.Store(NewCancelToken())
	o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
		if stage != types.StagePlan || *steps != 0 {
			t.Fatalf("unexpected dispatch %s, steps=%d", stage, *steps)
		}
		*steps++
		controllerRegistrationTool(t, o.busCtx, (&tool.EmitChangePlan{}).Execute, map[string]any{
			"summary": "Check existing implementation directly", "changes": []any{},
			"verification_probes": []types.VerificationProbe{{
				ID: "call", Language: "python", Code: "from value import increment\nassert increment(4) == 5\nassert increment(-5) == -4",
				ContractRefs: []string{"positive"}, ChangedSymbolRefs: []string{"path:value.py"},
			}},
		})
		p := mu.ChangePlan()
		if !types.IsPersistedProofProbeOnlyPlan(p) || !slices.Equal(p.VerificationProbes[0].ContractRefs, []string{"positive"}) {
			t.Fatalf("unexpected public plan: %+v", p)
		}
		return &agent.StageOutput{}, nil
	}
	if err := o.runControllerPlanBatch(&writeflow.WriteBatchPlan{ID: "proof", Purpose: "verification_proof_followup"}, new(int)); err != nil {
		t.Fatal(err)
	}
	p := mu.ChangePlan()
	if got := p.VerificationProbes[0].ContractRefs; !slices.Equal(got, []string{"positive", "negative"}) {
		t.Fatalf("restored follow-up changed reference ownership: %q", got)
	}
	for _, id := range []string{"exit", "output"} {
		if status, _ := types.ResolveChangePlanBehaviorContractIDs(p).Lookup(id); status != types.WriteBehaviorContractIDActive {
			t.Errorf("command %q must remain active", id)
		}
	}
}

func TestHMC410RetiredProbeBinding(t *testing.T) {
	p := &types.ChangePlan{
		BehaviorContracts:             []types.WriteBehaviorContract{{ID: "typed"}, {ID: "legacy"}, {ID: "keep"}},
		SupersededBehaviorContracts:   []types.WriteBehaviorContractTombstone{{ID: "typed"}},
		SupersededBehaviorContractIDs: []string{"legacy"},
	}
	criteria := []string{"impact_obligation=old kind=behavior_contract contract_ref=typed,legacy,keep"}
	if got := proofFollowupContractRefsFromCriteria(criteria, p); !slices.Equal(got, []string{"keep"}) {
		t.Fatalf("retired IDs must stay retired: %q", got)
	}
}
