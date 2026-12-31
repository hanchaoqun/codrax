package orchestrator

import (
	"context"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

type callerController460 struct {
	*nativeRegistrationControllerWiringAdapter
	prompt strings.Builder
}

func (c *callerController460) Chat(ctx context.Context, messages []llm.Message, schemas []llm.ToolSchema, opts llm.ChatOptions) (llm.Response, error) {
	for _, m := range messages {
		c.prompt.WriteString(m.Content)
	}
	return c.nativeRegistrationControllerWiringAdapter.Chat(ctx, messages, schemas, opts)
}

// A read-only registration executes the native assertion, not the source
// probe. The next controller request must not ask for another physical call.
func TestHMC460CallerAfterRegistration(t *testing.T) {
	f := newControllerRegistrationSource(t, "slice-1", "def increment(value):\n    return value + 1\n\n\ndef previous(value):\n    return value - 1\n")
	o, p, mu := f.o, f.source, f.o.busCtx.Mutable
	o.busCtx.WorktreePath, o.busCtx.PlanPath = o.busCtx.RepoRoot, f.sourceRef
	f.ir.Request.RawRequest = "call previous(-5) once"
	f.ir.Request.Constraints = []types.WriteConstraint{{Kind: "observe_call", Target: "value.py::previous(-5)", Note: f.ir.Request.RawRequest}}
	p.WriteAnalysisIR = f.ir
	p.VerificationProbes = []types.VerificationProbe{{ID: "source", Language: "python", WorkingDir: ".", Code: "from value import previous\nresult = previous(-5)", ChangedSymbolRefs: []string{"path:value.py"}}}
	mu.SetChangePlan(p)
	mu.SetWriteAnalysisIR(f.ir)
	if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
		t.Fatal(err)
	}
	run := mu.WriteWorkflowRun()
	run.ActiveBatchID = "source"
	run.Batches[0].Attempts[0].ArtifactRef = f.head
	mu.SetWriteWorkflowRun(run)
	mu.ResetChangeReport()
	source := runReview404(t, o)
	o.recordWorkflowVerification(run, source, "passed", "tests_passed", false)
	run.ActiveBatchID = "proof"
	mu.SetWriteWorkflowRun(run)
	plan := f.register(t, "emit_change_plan")
	report := runReview404(t, o)
	run = mu.WriteWorkflowRun()
	o.recordWorkflowVerification(run, report, "passed", "tests_passed", false)
	mu.SetWriteWorkflowRun(run)
	if len(types.ChangePlanVerificationProbes(plan)) != 0 || !strings.Contains(types.RenderWorkflowCallerObservations(plan, report, o.callerHistory(run, plan), true), "previous(-5) = -6") {
		t.Fatal("expected the source call without a registration probe")
	}
	dispatch := func() string {
		t.Helper()
		c := &callerController460{nativeRegistrationControllerWiringAdapter: &nativeRegistrationControllerWiringAdapter{controllerRegistrationLLM: &controllerRegistrationLLM{t: t}, actions: []string{"finish"}}}
		installNativeRegistrationController(o.agents, o.skills, c)
		if _, err := o.dispatchWriteControllerDecision(); err != nil {
			t.Fatal(err)
		}
		return c.prompt.String()
	}
	const repeat = "Directly import and call once in a Python probe"
	if got := dispatch(); strings.Contains(got, repeat) || !strings.Contains(got, "caller_observed") || !strings.Contains(got, "value.py::previous(-5) = -6") {
		t.Errorf("controller discarded an observed call after registration (asked again=%t)", strings.Contains(got, repeat))
	}
	for _, scenario := range []string{"lost-source", "lost-attempt", "stale-registration"} {
		t.Run(scenario, func(t *testing.T) {
			next := types.CloneWriteWorkflowRun(*run)
			switch scenario {
			case "lost-source":
				next.Batches[0].Attempts[1].ReportID = ""
			case "lost-attempt":
				next.Batches[0].Attempts = next.Batches[0].Attempts[:1]
			case "stale-registration":
				next.Batches[1].VerifyRef = next.Batches[0].VerifyRef
			}
			mu.SetWriteWorkflowRun(&next)
			if got := dispatch(); strings.Contains(got, repeat) || strings.Contains(got, "caller_observed") || !strings.Contains(got, "caller_history_incomplete") {
				t.Error("lost or mismatched history was treated as a success or a retry request")
			}
		})
	}
}
