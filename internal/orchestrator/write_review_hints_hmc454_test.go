package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

type reviewHints454 struct {
	controllerRegistrationLLM
	body strings.Builder
}

func (c *reviewHints454) Chat(_ context.Context, messages []llm.Message, _ []llm.ToolSchema, _ llm.ChatOptions) (llm.Response, error) {
	for _, m := range messages {
		c.body.WriteString(m.Content)
	}
	return llm.Response{}, context.Canceled
}

func captureReview454(t *testing.T, f controllerRegistrationFixture) string {
	t.Helper()
	ctx := f.o.busCtx
	capture := &reviewHints454{}
	registry := tool.NewRegistry()
	tool.RegisterDefaults(registry)
	planner := agent.NewPlannerAgent(&agent.Dependencies{Tools: registry, LLM: capture, MaxIterations: 1, AgentSettings: types.DefaultAgentSettings()})
	_, err := planner.Execute(&types.AgentContext{RepoRoot: ctx.RepoRoot, WorkDir: ctx.WorkDir, MainRepoRoot: ctx.MainRepoRoot, Mode: types.ModeApply, Stage: types.StagePlan, AgentName: types.AgentPlanner, Mutable: ctx.Mutable}, &skill.Config{ToolSuggestions: []string{"read_file", "emit_change_plan"}})
	if !errors.Is(err, context.Canceled) || capture.body.Len() == 0 {
		t.Fatalf("missing actual planner request: %v", err)
	}
	return capture.body.String()
}

func TestHMC454ReviewHints(t *testing.T) {
	for _, scenario := range []string{"assertions", "unbound", "missing-owner", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			f := registrationRoute441(t, scenario)
			body := captureReview454(t, f)
			seen := strings.Contains(body, "Reviewed probes already executed changed code")
			if seen != (scenario == "unbound") || f.o.busCtx.Mutable.NativeAssertionRepairOnly() != (scenario == "assertions") {
				t.Fatalf("reviewed execution hint=%v, wrong projection or authority", seen)
			}
			if scenario == "unbound" && (!strings.Contains(body, "native_assertion_unverified=true") ||
				!strings.Contains(body, "assertion_unbound=true")) {
				t.Fatal("unmatched native declaration and unbound assertion were conflated")
			}
		})
	}
}

// Reproduce a removed source line, an executed but unproved result, and
// an unrelated unbound assertion in the same real controller review.
func TestHMC454ReviewMixedSource(t *testing.T) {
	f := newControllerRegistrationFixtureForDelivery(t, "slice-1")
	o, p := f.o, f.source
	ctx, mu := o.busCtx, o.busCtx.Mutable
	ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
	ctx.WorktreeBaseSHA = strings.TrimSpace(runGitForWorkflowRestoreTest(t, ctx.RepoRoot, "rev-parse", "HEAD^"))
	p.BehaviorContracts = append(p.BehaviorContracts,
		types.WriteBehaviorContract{ID: "layout", Kind: types.WriteBehaviorFileLayout, Required: true, Operator: types.WriteBehaviorOpContains, Expected: "return value + 1", EvidenceRef: "value.py:2"},
		types.WriteBehaviorContract{ID: "other", Kind: types.WriteBehaviorObservable, Required: true, Operator: types.WriteBehaviorOpReturns, Expected: "3"})
	p.VerificationProbes = []types.VerificationProbe{{ID: "caller", Language: "python", Code: "from value import increment\nassert increment(4) == 5", ChangedSymbolRefs: []string{"path:value.py"}, ContractRefs: []string{"increment-result", "layout"}}}
	f.ir.Request.BehaviorContracts = p.BehaviorContracts
	f.ir.Request.Constraints = []types.WriteConstraint{{Kind: types.WriteConstraintRunExistingTest, Target: "test_value.py"}}
	p.WriteAnalysisIR = f.ir
	mu.SetWriteAnalysisIR(f.ir)
	mu.SetChangePlan(p)
	if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
		t.Fatal(err)
	}
	run := mu.WriteWorkflowRun()
	run.Batches, run.ProgressLedger = run.Batches[:1], nil
	run.ActiveBatchID = run.Batches[0].ID
	run.Batches[0].Attempts[0].ArtifactRef = f.head
	mu.SetWriteWorkflowRun(run)
	mu.ResetChangeReport()
	source := runReview404(t, o)
	o.recordWorkflowVerification(run, source, "passed", "tests_passed", true)
	mu.SetWriteWorkflowRun(run)
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	if ok, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, source, passed); !ok || err != nil {
		t.Fatalf("missing cumulative review: %v", err)
	}
	mu.ResetChangeReport()
	review := runReview404(t, o)
	checkReviewedProbe449(t, f, source, review)
	if out := reconcileProofFollowupVerifyOutcome(run, p, review, passed); out.Kind != writeflow.VerifyOutcomeVerificationIncomplete {
		t.Fatalf("expected outstanding assertion: %v", out)
	}
	o.recordWorkflowVerification(run, review, "unverified", "verification_proof_incomplete", true)
	updateWorkflowRunBatchStatus(run, run.ActiveBatchID, types.WriteWorkflowBatchComplete)
	mu.SetWriteWorkflowRun(run)
	d := o.normalizeControllerTypedStateDecision(writeflow.WriteWorkflowDecision{Action: writeflow.ActionFinish}, run)
	next, err := writeflow.ApplyWorkflowDecisionToRun(*run, d)
	if err != nil || d.Action != writeflow.ActionExploreCode {
		t.Fatalf("missing proof route: %s %v", d.Action, err)
	}
	updateWorkflowRunBatchStatus(&next, next.ActiveBatchID, types.WriteWorkflowBatchReadyToPlan)
	mu.SetWriteWorkflowRun(&next)
	o.prepareNativeTestRegistration(p)
	o.prepareControllerPlanningState()
	ctx.PipelineStage = types.StagePlan
	body := captureReview454(t, f)
	for _, want := range []string{"contract_ref=layout source_line_unresolved=true", "original_source_ref=value.py:2", "contract_ref=increment-result probe_assertion_unverified=true", "contract_ref=other assertion_unbound=true"} {
		if strings.Count(body, want) != 1 {
			t.Errorf("want one %s in actual planner request", want)
		}
	}
	if mu.NativeAssertionRepairOnly() || mu.ChangeReport() != nil || mu.ChangePlan() != nil {
		t.Fatal("projection changed authority or proof")
	}
}
