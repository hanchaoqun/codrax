package tool

import (
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Only wrap our own two unittest launch forms. Run the same selection
// once, in the original interpreter, including imports and discovery.
// Never parse a user command, inject a test or grant probe authority.
func observeUnittestCalls(ctx *types.BusContext, invocation runnerPlan, observed *existingTestUnittestInvocation, command, id string) (*pythonTargetObservation, string) {
	if ctx.PipelineStage != types.StageVerify || invocation.Runner != "python" || invocation.Framework != pythonFrameworkUnittest {
		return nil, command
	}
	plan := ctx.Mutable.ChangePlan()
	if plan == nil || plan.WriteAnalysisIR == nil {
		return nil, command
	}
	if selected, _ := types.RequestedCallerObservations(plan.WriteAnalysisIR.Request); len(selected) == 0 {
		return nil, command
	}
	interp := pythonRuntimeInterpreter(invocation.Root, ctx.MainRepoRoot)
	prefix := interp + " -m unittest"
	script := "import runpy\nrunpy.run_module('unittest',run_name='__main__',alter_sys=True)\n"
	if observed != nil {
		script = existingTestUnittestObserver
		prefix = interp + " -c " + shellQuoteWord(script)
	}
	args, ok := strings.CutPrefix(command, prefix)
	if !ok || !strings.HasPrefix(args, " ") {
		return nil, command
	}
	observer := preparePythonObservation(ctx, types.VerificationProbe{ID: id}, true)
	if observer == nil || observer.OutputPath == "" {
		observer.cleanup()
		return nil, command
	}
	// Keep instrumentation out of command displays and runner identities.
	// atexit covers SystemExit and runs after test-owned cleanup handlers.
	code := pythonTargetExecutionObserver + "\nimport atexit\natexit.register(_codrax_target_observer.finish)\n" + script
	return observer, interp + " -c " + shellQuoteWord(code) + args
}

func finishUnittestCalls(o *pythonTargetObservation, id string) []types.CallerProcessCount {
	if o == nil {
		return nil
	}
	defer o.cleanup()
	r := o.receipt
	o.readObservation(&r)
	return types.CallerProcessCounts(o.ctx.Mutable.ChangePlan(), id, &r)
}
