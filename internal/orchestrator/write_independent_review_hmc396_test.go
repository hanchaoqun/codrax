package orchestrator

import (
	"context"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The source report is immutable history. The plan-less review must start
// with an empty active report and may carry just its selected invocation.
func TestHMC396ControllerReviewSelectsOnlyOriginalAttempt(t *testing.T) {
	p := verificationDeliverySource()
	cmd := &types.WriteCommandObservation{Channel: types.WriteCommandStdout, WorkingDir: ".", Argv: []string{"echo", "value"}}
	p.BehaviorContracts = []types.WriteBehaviorContract{{ID: "out", Kind: types.WriteBehaviorStdout, Required: true, Source: "write_analyzer",
		CommandObservation: cmd, Polarity: types.WriteBehaviorPolarityExpected, Operator: types.WriteBehaviorOpEquals, Expected: "value\n"}}
	m := types.NewMutableState("review the original command")
	m.SetChangePlan(p)
	base := context.Background()
	o := &Orchestrator{busCtx: &types.BusContext{Mutable: m, Mode: types.ModeApply, Ctx: base}, reportDir: t.TempDir()}
	d, ok := types.ResolveVerificationDelivery(p)
	if !ok || !d.Valid() {
		t.Fatal("invalid source")
	}
	at := time.Now().UTC()
	next := func(delta time.Duration) *types.ChangeReport {
		return &types.ChangeReport{PlanID: p.ID, Channel: types.ChangeReportChannelPostApplyVerify, GeneratedAt: at.Add(delta)}
	}
	source := next(0)
	held := types.RecordIndependentExecution(p, source, d, "original", cmd.SpecID(), "/bin/echo", []byte("value\n"), nil, 0)
	first := o.publishChangeReportSnapshot(source)
	other := next(time.Second)
	types.RecordIndependentExecution(p, other, d, "different", cmd.SpecID(), "/bin/echo", []byte("value\n"), nil, 0)
	second := o.publishChangeReportSnapshot(other)
	if first == nil || second == nil {
		t.Fatal("failed to publish attempts")
	}
	for _, scenario := range []string{"current", "unrequested", "another-owner", "other-attempt", "not-review", "not-verify-only", "missing-attempt", "plan-changed", "same-time", "another-plan"} {
		t.Run(scenario, func(t *testing.T) {
			run := verificationDeliveryRun()
			run.ActiveBatchID = "review"
			run.ProgressLedger = []types.WriteWorkflowProgress{{BatchID: "source-batch", ReasonCode: "verification_proof_followup_requested"}}
			run.Batches = append(run.Batches, types.WriteWorkflowBatch{ID: "review", ExecutionMode: types.WriteWorkflowBatchExecutionVerifyOnly, Purpose: "verification_proof_followup"})
			b := &run.Batches[0]
			b.PlanID, b.VerifyRef = p.ID, first.ReportID
			for _, id := range []string{first.ReportID, second.ReportID} {
				b.Attempts = append(b.Attempts, types.WriteWorkflowAttempt{Kind: "verify", PlanID: p.ID, ReportID: id})
			}
			current := next(2 * time.Second)
			switch scenario {
			case "unrequested":
				run.ProgressLedger = nil
			case "another-plan":
				run.Batches[1].PlanID = "unrelated"
			case "another-owner":
				run.ProgressLedger[0].BatchID = "unrelated"
			case "other-attempt":
				b.VerifyRef = second.ReportID
			case "not-review":
				run.Batches[1].Purpose = "verify"
			case "not-verify-only":
				run.Batches[1].ExecutionMode = ""
			case "missing-attempt":
				b.Attempts = nil
			case "same-time":
				current = next(0)
			}
			m.SetWriteWorkflowRun(run)
			called := false
			o.controllerWriteStageFn = func(stage types.PipelineStage, _ *int) (*agent.StageOutput, error) {
				called = true
				if stage != types.StageVerify || m.ChangeReport() != nil {
					t.Fatal("review installed a stale report")
				}
				plan := *p
				if scenario == "plan-changed" {
					plan.Summary = "other plan"
				}
				held.AttachToFollowup(o.busCtx.Context(), &plan, current)
				return nil, nil
			}
			if err := o.runControllerVerifyBatch(new(int)); err != nil || !called || o.busCtx.Ctx != base {
				t.Fatal("review stage or context cleanup", err)
			}
			if got := current.IndependentExecution; scenario == "current" {
				if got == nil || got.InvocationID != "original" || !got.ObservedAt.Equal(at) || got.Seal == source.IndependentExecution.Seal {
					t.Fatal("did not retain original invocation")
				}
			} else if got != nil {
				t.Fatal("review borrowed an execution")
			}
		})
	}
}
