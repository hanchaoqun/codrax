package agent

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	promptctx "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestExplorerWorkbenchRoutesVerifiedFrameBeforeSourceFollowup(t *testing.T) {
	const request = "分析任务为单帧丢帧分析。请核实目标帧身份，说明丢帧主因、线程状态和关键时段，引用可核实的测量与时间窗口。对因果链中尚未解释的部分按需补查，并说明证据边界。"
	for _, paired := range []bool{false, true} {
		frame := &types.WorkbenchFrameResult{Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}},
			Target: types.WorkbenchFrameSide{Path: "outside/target.ftrace", Frame: &types.TraceFrameAnchor{ID: 4179, TID: 56888, StartNS: 2500620287000, EndNS: 2500623095000},
				Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 2500495095000, EndNS: 2500623095000}, Coverage: "complete"}}}
		if paired {
			frame.Selection.Baseline = &types.WorkbenchFrameIdentity{Verified: true}
			frame.Baseline = &types.WorkbenchFrameSide{Path: "outside/baseline.ftrace", Frame: &types.TraceFrameAnchor{ID: 4201, TID: 64884, StartNS: 2675000000000, EndNS: 2675011428000},
				Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 2674899428000, EndNS: 2675011428000}, Coverage: "complete"}}
		}
		selection := &types.NativeFrameSelection{Workbench: frame}
		m := types.NewMutableState(request)
		m.SetPreparedNativeFrameSelection(selection)
		bus := &types.BusContext{RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Mutable: m,
			TurnRouteHint: types.TurnRouteHint{Route: "repo", Source: "external_tool", NeedsRepoAccess: true, CurrentSourceEvidenceMode: types.TurnRouteCurrentSourceEvidenceOptional},
			RuntimeArtifactPreflight: types.RuntimeArtifactPreflightProfile{WorkbenchFrame: selection, RepoSourceCensus: types.RuntimeArtifactRepoSourceCensus{Completed: true},
				Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: frame.Target.Path, Carrier: "request_path"}}}}
		if paired {
			bus.RuntimeArtifactPreflight.Artifacts = append(bus.RuntimeArtifactPreflight.Artifacts, types.RuntimeArtifactPreflightArtifact{Kind: "trace", Source: frame.Baseline.Path, Carrier: "request_path"})
		}
		// These are the accepted model's source-policy fields on the failed single-frame run.
		rm := types.RequestModel{RawRequest: request, NativeFrameSelection: selection,
			CurrentSourceExplanationProfile: &types.CurrentSourceExplanationProfile{IsCurrentSourceExplanationRequested: true,
				Modes:        []types.CurrentSourceExplanationMode{types.CurrentSourceExplanationExplainCurrentMechanism, types.CurrentSourceExplanationVerifyCurrentStatus},
				SourceQuotes: []string{"对因果链中尚未解释的部分按需补查"}, TargetTerms: []string{"sync_buffer_read_wi", "lcom"}},
			ExternalObservationPolicy: &types.ExternalObservationPolicy{CurrentSourceMode: types.ExternalObservationCurrentSourceDefault}}
		if file := os.Getenv("CODRAX_TEST_WORKBENCH_ANALYZER_ARGS"); file != "" && !paired {
			args, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			result, err := (&tool.EmitAnalysis{}).Execute(bus, args)
			if err != nil || !result.Success {
				t.Fatalf("recorded Analyzer submission: %v %s", err, result.Summary)
			}
			rm = *m.RequestModel()
			if !rm.RequestedAnswerDimensions.Active() || rm.RuntimeQuestionProfile == nil || !rm.RuntimeQuestionProfile.FrameCausalityRequested {
				t.Fatal("recorded Analyzer intent or requested evidence dimensions were lost")
			}
		}
		m.SetRequestModel(rm)
		bus.AnalysisIR = &types.AnalysisIR{RequestModel: rm}
		ac := promptctx.BuildAgentContext(bus, types.AgentExplorer, types.StageExplore)
		ac.RetryHint = "DAG-scheduled investigation window"
		e := &explorerEvaluator{}
		prompt := e.BuildInitialInstruction(ac, nil)
		if e.phase != 1 || !traceQueryToolAvailable(ac) || !traceQueryToolVisible(ac) ||
			strings.Contains(prompt, "## Breadth Scan") || !strings.Contains(prompt, "outside/target.ftrace") ||
			!strings.Contains(prompt, "56888") || !strings.Contains(prompt, "2500.495095000") ||
			(paired && (!strings.Contains(prompt, "outside/baseline.ftrace") || !strings.Contains(prompt, "2674.899428000"))) {
			t.Fatalf("paired=%t: runtime investigation or selected sources missing: %.1000s", paired, prompt)
		}
		preflight := types.NormalizeRuntimeArtifactPreflightProfile(ac.RuntimeArtifactPreflight)
		if !preflight.ZeroCurrentSourceRepo() {
			t.Fatal("empty checkout with verified outside trace does not release source floors")
		}
		preflight.RepoSourceCensus.SourceFiles = 1
		if preflight.ZeroCurrentSourceRepo() {
			t.Fatal("current source follow-up lost in a source checkout")
		}
		preflight.RepoSourceCensus = types.RuntimeArtifactRepoSourceCensus{}
		if preflight.ZeroCurrentSourceRepo() {
			t.Fatal("incomplete source census treated as absence")
		}
		preflight.WorkbenchFrame = nil
		preflight.RepoSourceCensus.Completed = true
		if preflight.ZeroCurrentSourceRepo() {
			t.Fatal("ordinary outside trace changed personal source policy")
		}
	}
}

func TestExplorerWorkbenchFrameInvestigatesOpenCauses(t *testing.T) {
	ctx := blobEscapeObservationOnlyContext(t, types.NewMutableState("explain frame"))
	ctx.Objective = "explain the frame"
	raw := json.RawMessage(`{"callsByFamily":{"exclusive_running_ns":1000000,"calls":[{"tid":7,"begin_line":50123,"end_line":50124}],"breakdown":{"call_count":1,"before_frame":1,"distinct_symbols":1,"top_symbols":[{"name":"Checkout.Render","exclusive_running_ns":1000000,"call_count":1,"example_tid":7,"begin_line":23,"end_line":24}]}}}`)
	anchor := &types.TraceFrameAnchor{ID: 2, TID: 7, StartNS: 10000000, EndNS: 20000000}
	source := types.WorkbenchFrameSide{Path: "first.ftrace", Frame: anchor, Window: &types.WorkbenchFrameWindow{
		WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1000000, EndNS: anchor.EndNS}, Coverage: "complete",
	}, Facts: map[string]json.RawMessage{"codrax_functions": raw}}
	base := source
	base.Path = "second.ftrace"
	base.Facts = map[string]json.RawMessage{"conclusions": json.RawMessage(`["unverified-only-secret"]`)}
	frame := &types.WorkbenchFrameResult{Target: source, Baseline: &base, Selection: types.WorkbenchFrameReceipt{
		Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{},
	}}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: frame}
	prompt := (&explorerEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, want := range []string{"first.ftrace", "second.ftrace", "Checkout.Render", "L23–24", "window_stats", "interpretation_units", "across all threads", "running_by_cpu", "Use the selected Trace sources"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing %q from frame investigation", want)
		}
	}
	for _, unexpected := range []string{"50123", "unverified-only-secret", "as the first trace query after any required attachment reads"} {
		if strings.Contains(prompt, unexpected) {
			t.Errorf("unexpected evidence or duplicate acquisition instruction %q", unexpected)
		}
	}
	if string(frame.Target.Facts["codrax_functions"]) != string(raw) {
		t.Error("compacting the prompt changed the underlying receipt")
	}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = nil
	if strings.Contains(renderExplorerTraceFramePairGuide(ctx), "frame_function_breakdown") {
		t.Fatal("a standalone trace received the Workbench-specific workflow")
	}
}
