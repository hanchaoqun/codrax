package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/loginput"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameInvestigationPreparedBundleBeforeFirstRequest(t *testing.T) {
	path, err := filepath.Abs("../tool/testdata/frame_lock_work/target.systrace")
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	mat, err := traceinput.Prepare(t.Context(), traceinput.Options{InputPath: path, RuntimeAnchor: work, PreviewBytes: 4096})
	if err != nil {
		t.Fatal(err)
	}
	const row = `{"record_kind":"frame","side":"target","metric_kind":"jank","count":1,"thread_id":110,"start_ns":24000000000,"end_ns":24044000000,"observation_id":"o","source_id":"s","frame_metrics":{"running":123}}`
	catalog, err := loginput.Prepare(t.Context(), []loginput.Input{{Name: "facts", Data: []byte(row)}}, loginput.Options{})
	if err != nil {
		t.Fatal(err)
	}
	start, end := 24.0, 24.044
	rm := types.RequestModel{RawRequest: "Explain the selected frame delay for tid 110", Intent: types.IntentTrace,
		RuntimeQuestionProfile:      &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: true},
		RuntimeTargetProfile:        &types.RuntimeTargetProfile{Declaration: types.RuntimeTargetDeclarationNamedTarget, SourceQuote: "tid 110"},
		RuntimeTargets:              []types.RuntimeTarget{{Kind: types.RuntimeTargetKindThread, PID: 110, Source: "user_explicit"}},
		RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "24 to 24.044 seconds"}}
	mu := types.NewMutableState(rm.RawRequest)
	mu.SetRequestModel(rm)
	mu.SetExploreBudget(&types.ExploreBudget{PerToolCap: map[string]int{"trace_query": 2}, OverallCap: 4})
	bus := &types.BusContext{Ctx: t.Context(), Mutable: mu, Mode: types.ModeRead, WorkDir: work, RepoRoot: work, Language: "en",
		AnalysisIR: &types.AnalysisIR{RequestModel: rm}, AttachedTraceMaterial: mat, AttachedHitrace: mat.Preview(), AttachedHitraceSource: path, AttachedLogCatalog: catalog, AttachedLog: row}
	ctx := ctxbuilder.BuildAgentContext(bus, types.AgentExplorer, types.StageExplore)
	ctx.Objective = rm.RawRequest
	reg := tool.NewRegistry()
	reg.Register(&tool.TraceQuery{})
	reg.Register(&tool.EmitInvestigationComplete{})
	deps := &Dependencies{Tools: reg, MaxIterations: 3}
	agent := NewBaseAgent(types.AgentExplorer, deps, &explorerEvaluator{})
	surface := map[string]bool{"trace_query": true}
	sk := traceTeachingSkill(t, "explore-skill")
	sk.ToolSuggestions = append(sk.ToolSuggestions, explorerCompletionToolName)
	if !slices.Equal(agent.skillForPrompt(ctx, sk).Workflow, sk.Workflow) {
		t.Fatal("source obligation lost")
	}
	rm.CurrentSourceExplanationProfile = &types.CurrentSourceExplanationProfile{IsCurrentSourceExplanationRequested: false, Confidence: 0.9}
	ctx.AnalysisIR.RequestModel = rm
	mu.SetRequestModel(rm)
	for _, tc := range []string{"no surface", "completion", "validation", "write", "changed window", "different thread"} {
		other := ctx.ShallowClone()
		copyIR := *ctx.AnalysisIR
		other.AnalysisIR = &copyIR
		names := surface
		switch tc {
		case "no surface":
			names = nil
		case "completion":
			other.CompletionOnlySurface = true
		case "validation":
			other.ExploreDispatchKind = types.NodeValidate
		case "write":
			other.Mode = types.ModeApply
		case "changed window":
			scope := *rm.RuntimeArtifactScopeProfile
			different := 24.040
			scope.TimeEnd = &different
			copyIR.RequestModel.RuntimeArtifactScopeProfile = &scope
		case "different thread":
			copyIR.RequestModel.RuntimeTargets = []types.RuntimeTarget{{Kind: types.RuntimeTargetKindThread, PID: 100, Source: "user_explicit"}}
		}
		if tc != "no surface" && !slices.Equal(agent.skillForPrompt(other, sk).Workflow, sk.Workflow) {
			t.Fatalf("unexpected workflow projection for %s", tc)
		}
		if _, r := agent.preparedFrameBundle(other, names); r != nil {
			t.Fatalf("preflight ran for %s", tc)
		}
	}
	capture := &traceTeachingCaptureLLM{stop: errors.New("captured frame request")}
	deps.LLM = capture
	_, err = NewExplorerAgent(deps).Execute(ctx, sk)
	if !errors.Is(err, capture.stop) || capture.calls != 1 {
		t.Fatalf("calls=%d err=%v", capture.calls, err)
	}
	results := mu.DispatchToolResults()
	if len(results) != 1 || !results[0].Success || len(results[0].TraceFrameBundleCoveredViews) == 0 || mu.BudgetRemaining("trace_query") != 1 {
		t.Fatalf("expected exactly one charged bundle, remaining=%d results=%d", mu.BudgetRemaining("trace_query"), len(results))
	}
	if review := results[0].TraceFrameBundleReview; review == "" || strings.Count(review, "### Major waits and counterpart timing") > 1 ||
		slices.ContainsFunc(capture.tools, func(s llm.ToolSchema) bool { return s.Name == readFrameEvidence.Name }) {
		t.Fatal("missing frame review, repeated diagnosis or premature recall tool")
	}
	system := capture.messages[0].Content
	if !strings.Contains(system, "Investigate the one bound frame") || strings.Contains(system, "PHASE 1 — Breadth scan") || !strings.Contains(system, "TRACE PRIORITY-INVERSION AUTHORITY") {
		t.Fatalf("frame workflow=%v breadth=%v priority limit=%v phase=%+v", strings.Contains(system, "Investigate the one bound frame"), strings.Contains(system, "PHASE 1"), strings.Contains(system, "TRACE PRIORITY-INVERSION AUTHORITY"), runtimeSourceNavigationPhaseForExplorer(ctx, true))
	}
	if !slices.ContainsFunc(capture.messages, func(m llm.Message) bool { return m.Role == "tool" && m.Content == results[0].Summary }) ||
		!slices.ContainsFunc(capture.tools, func(s llm.ToolSchema) bool {
			return s.Name == explorerCompletionToolName && strings.Contains(string(s.Parameters), "interpretation_units") && strings.Contains(string(s.Parameters), "measurement_refs") && strings.Contains(string(s.Parameters), "incremental findings")
		}) {
		t.Fatal("first model request lost the measured bundle or evidence handoff")
	}
}

func TestFrameInvestigationPairReceiptsAndReport(t *testing.T) {
	dir := t.TempDir()
	side := func(name string, lo, hi float64) types.RuntimeArtifactComparisonSide {
		path := filepath.Join(dir, name+".systrace")
		data, err := os.ReadFile(filepath.Join("../tool/testdata/frame_lock_work", name+".systrace"))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return types.RuntimeArtifactComparisonSide{Path: path, RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{TimeStart: &lo, TimeEnd: &hi, SourceQuote: path}}
	}
	sides := &types.RuntimeArtifactComparisonScope{Baseline: side("baseline", 12, 12.033), Current: side("target", 24, 24.044)}
	request := fmt.Sprintf("对比两帧。\n目标 Trace：%s\n基线 Trace：%s\n目标帧 Choreographer#doFrame 901：线程号 110，时间范围 [24000000000, 24044000000) ns。\n基线帧 Choreographer#doFrame 901：线程号 100，时间范围 [12000000000, 12033000000) ns。", sides.Current.Path, sides.Baseline.Path)
	rm := types.RequestModel{RawRequest: request, Language: "zh", RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, Comparison: sides},
		RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: true}}
	var prior string
	var windows []types.TraceQueryCallWindow
	var targets []types.RuntimeTarget
	for _, cap := range []int{1, 2} {
		mu := types.NewMutableState(request)
		mu.SetRequestModel(rm)
		bus := &types.BusContext{Ctx: t.Context(), Mutable: mu, WorkDir: dir, RepoRoot: dir, Language: "zh", Mode: types.ModeRead, PipelineMaxParallelism: cap, PipelineStage: types.StageExplore, ActiveAgent: types.AgentExplorer, AnalysisIR: &types.AnalysisIR{RequestModel: rm}}
		ctx := ctxbuilder.BuildAgentContext(bus, types.AgentExplorer, types.StageExplore)
		child := types.ToolBusContext(ctx, types.AgentExplorer)
		if child.PipelineMaxParallelism != cap {
			t.Fatal("lost operator parallelism")
		}
		query := &tool.TraceQuery{}
		one, _ := json.Marshal(map[string]any{"comparison": map[string]any{"baseline": map[string]any{"source": "path", "path": sides.Baseline.Path, "view": "window_stats"}}})
		part, err := query.Execute(child, one)
		if err != nil || !part.Success {
			t.Fatalf("baseline measurement %v %s", err, part.Summary)
		}
		mu.AppendDispatchToolResult(part)
		if _, _, _, auto := tool.NativeFactHandoffSchemaChoices(child); auto {
			t.Fatal("partial pair accepted as complete")
		}
		mu.ResetDispatchToolResults()
		measured, ok := tool.MeasurePreparedFramePair(child)
		if !ok {
			t.Fatalf("measurement failed %s", measured.Summary)
		}
		schemas := projectExplorerNativeFactHandoffSchema(ctx, []llm.ToolSchema{{Name: explorerCompletionToolName, Parameters: (&tool.EmitInvestigationComplete{}).Parameters()}})
		var root map[string]any
		if err := json.Unmarshal(schemas[0].Parameters, &root); err != nil {
			t.Fatal(err)
		}
		handoff := frameSchemaObject(root, "properties", "native_fact_handoff")
		if !reflect.DeepEqual(handoff["required"], []any{"interpretation_role"}) || !strings.Contains(fmt.Sprint(handoff["description"]), "automatically") {
			t.Fatalf("expected producer-bound receipts, got %v %v", handoff["required"], handoff["description"])
		}
		mu.AppendDispatchToolResult(measured)
		const submission = `{"reason":"已完成","confidence":"high","result_kind":"resolved","native_fact_handoff":{"interpretation_role":"independent_analysis","interpretation_units":[{"text":"持锁线程的重复工作增加。","boundaries":["不能与等待区间重复相加。"]}]}}`
		raw := json.RawMessage(submission)
		if cap == 2 {
			_, aliases := shortFrameMeasurementRefs(schemas)
			if len(aliases) == 0 {
				t.Fatal("prepared frame must support compact handoff")
			}
			raw = expandFrameMeasurementRefs(json.RawMessage(strings.Replace(submission, `"reason":"已完成",`, "", 1)), aliases)
		}
		completion, err := (&tool.EmitInvestigationComplete{}).Execute(child, raw)
		accepted := mu.AcceptedInvestigationNativeFactHandoff()
		if err != nil || !completion.Success || accepted == nil || len(accepted.RuntimeMeasurements) != 2 ||
			len(accepted.InterpretationUnits) != 1 || len(accepted.InterpretationUnits[0].Boundaries) != 1 {
			t.Fatalf("frame handoff lost evidence or boundaries: %v %s", err, completion.Summary)
		}
		doc := types.AnswerRuntimeComparisonSnapshot(&types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "summary", Kind: types.BlockSection, Text: "对比两侧帧的额外耗时。"}}}, child)
		report := render.RenderAnswerDocumentSurfaces(doc, "zh")
		if report.ComparisonReport == nil || report.ComparisonReport.VerifiedEvidence == nil || len(report.ComparisonReport.VerifiedEvidence.LockWork) != 1 {
			t.Fatal("lost lock work")
		}
		if cap == 1 {
			prior = report.Answer
			windows = mu.TraceQueryCallWindows()
			targets = child.AnalysisIR.RequestModel.RuntimeTargets
		} else {
			if prior != report.Answer || !reflect.DeepEqual(windows, mu.TraceQueryCallWindows()) || !reflect.DeepEqual(targets, child.AnalysisIR.RequestModel.RuntimeTargets) {
				t.Fatalf("parallel changed answer=%v windows=%v targets=%v", prior != report.Answer, mu.TraceQueryCallWindows(), child.AnalysisIR.RequestModel.RuntimeTargets)
			}
			if err := os.WriteFile(sides.Current.Path, []byte("# changed capture\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, _, auto := tool.NativeFactHandoffSchemaChoices(child); auto {
				t.Fatal("stale pair accepted as complete")
			}
		}
	}
}
