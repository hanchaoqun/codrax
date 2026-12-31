package orchestrator

import (
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC466Join(t *testing.T) {
	f := newControllerRegistrationSource(t, "slice-1", "def increment(value):\n    return value + 1\n\n\ndef previous(value):\n    return value - 1\n")
	o, p := f.o, f.source
	ctx := o.busCtx
	ctx.WorktreePath = ctx.RepoRoot
	mu := ctx.Mutable
	p.BehaviorContracts[0].Operator = types.WriteBehaviorOpSatisfies
	p.BehaviorContracts[0].EvidenceRef = "test_value.py:4"
	p.ProjectTestObservations = []types.ProjectTestObservation{{ID: "existing", TestPath: "test_value.py",
		AssertionSuite: "test_value.ValueTest", AssertionID: "test_increment", ContractRefs: []string{"increment-result"}}}
	p.VerificationProbes = []types.VerificationProbe{{ID: "first", Language: "python", WorkingDir: ".", Code: "from value import previous\nassert previous(12) == 11\n", ContractRefs: []string{"increment-result"}, ChangedSymbolRefs: []string{"path:value.py", "previous"}}}
	run := prepareProofCommand(t, f, true)
	ids := map[string]bool{}
	var terminal *types.ChangeReport
	o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
		*steps++
		switch stage {
		case types.StagePlan:
			probe := types.VerificationProbe{ID: "increment-proof", Language: "python", Code: "from value import increment\nassert increment(4) == 5\n", ChangedSymbolRefs: []string{"path:value.py", "increment"}, ContractRefs: []string{"increment-result"}}
			res := controllerRegistrationTool(t, ctx, (&tool.EmitChangePlan{}).Execute, map[string]any{
				"summary": "Execute the changed function and assert its result", "changes": []any{},
				"verification_probes": []types.VerificationProbe{probe},
			})
			out := &agent.StageOutput{ToolResults: []types.ToolResult{res}}
			return out, planPostHook(o, out)
		case types.StageVerify:
			res := controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
			plan, report := mu.ChangePlan(), mu.ChangeReport()
			if report == nil || !report.Passed || len(plan.VerificationProbes) != 1 {
				t.Fatalf("unexpected verification: %s", plan.ID)
			}
			if paths := types.ResolveVerificationProbeTargetExecution(plan, plan.VerificationProbes[0], report).Paths; len(paths) != 0 {
				t.Fatalf("partial run claimed %v", paths)
			}
			for _, c := range report.ExecutedCommands {
				if c.ProbeExecution != nil && c.ReviewedProbeReportID == "" && c.Source != "verification_probe_main_snapshot_baseline" {
					ids[c.ProbeExecution.ExecutionID] = true
				}
			}
			if plan.ID != p.ID {
				terminal = report
			}
			out := &agent.StageOutput{ToolResults: []types.ToolResult{res}}
			return out, verifyPostHook(o, out)
		}
		t.Fatal(stage)
		return nil, nil
	}
	if err := o.runWriteControllerWorkflow(new(int)); err != nil {
		t.Fatal(err)
	}
	run = mu.WriteWorkflowRun()
	if terminal == nil || len(ids) != 2 || ids[""] {
		t.Fatalf("expected two distinct probes: %v %v", ids, run.Completion)
	}
	plan := mu.ChangePlan()
	arts := o.writeFinalReportProofArtifacts(run, plan, terminal)
	ledger := types.BuildVerificationProofLedger(plan, terminal, arts)
	joined, graph := 0, 0
	for _, r := range ledger.Obligations {
		if r.Status == "covered" && r.ReasonCode == "python_changed_owners_joined" && r.Symbol == "path:value.py" {
			joined++
		}
		if r.Status == "covered" && r.PlanID == p.ID && r.Kind == "changed_symbol" && r.Path == "value.py" && (r.Source == "impact_engine" || r.Source == "patch_review") {
			graph++
		}
		if r.Status != "covered" {
			t.Log(r.Status, r.Source, r.Symbol, r.ReasonCode)
		}
	}
	if joined != 2 || graph != 4 {
		t.Fatalf("expected two resolved paths and two graph entries per producer, got %d/%d", joined, graph)
	}
	if ledger.State != types.VerificationProofLedgerVerified || run.Completion == nil || run.Completion.Verdict != types.WriteWorkflowCompletionVerified {
		t.Fatalf("ledger=%v reasons=%v verdict=%+v", ledger.State, ledger.ReasonCodes, run.Completion)
	}
	for _, reason := range []string{"verification_proof_incomplete", "runner_missing"} {
		copyRun := types.CloneWriteWorkflowRun(*run)
		batch := workflowReportOwningBatch(&copyRun, plan.ID)
		last := &batch.Attempts[len(batch.Attempts)-1]
		if last.Kind != "verify" {
			t.Fatal(last.Kind)
		}
		last.Status, last.ReasonCode = "unverified", reason
		records := o.writeFinalReportProofArtifacts(&copyRun, plan, terminal)
		_, ok := types.JoinedExecutionPlan(plan, terminal, records)
		if ok != (reason == "verification_proof_incomplete") {
			t.Fatal("execution authority for", reason, ok)
		}
	}
}
