package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC-04.3 slice 6: the answer-stage launch section reads the records that
// passed the finalizer throat, appears only when the view was called, shows
// at most four queries with a typed omission line, and gives launch records
// no slot in the generic listing.

func launchHandoffFixture(t *testing.T) string {
	t.Helper()
	var lines []string
	ts := 10.0
	row := func(tid, tgid int, event string) {
		ts += 0.001
		lines = append(lines, fmt.Sprintf(" t-%d (%5d) [000] .... %.6f: %s", tid, tgid, ts, event))
	}
	row(400, 400, "sched_wakeup_new: comm=new pid=600 prio=120 target_cpu=001")
	row(7001, 7000, "tracing_mark_write: S|421|launching: com.c|1")
	row(600, 600, "tracing_mark_write: B|3131|ActivityThreadMain")
	row(600, 600, "tracing_mark_write: E|3131")
	row(600, 600, "tracing_mark_write: B|3131|activityStart")
	row(600, 600, "tracing_mark_write: B|3131|performCreate:com.c.Main")
	row(600, 600, "tracing_mark_write: E|3131")
	row(600, 600, "tracing_mark_write: E|3131")
	row(600, 600, "tracing_mark_write: B|3131|Choreographer#doFrame 1")
	row(600, 600, "tracing_mark_write: E|3131")
	row(7002, 7000, "tracing_mark_write: F|421|launching: com.c|1")
	path := filepath.Join(t.TempDir(), "launch.ftrace")
	if err := os.WriteFile(path, []byte(strings.Join(append(lines, ""), "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func launchHandoffCtx(t *testing.T) *types.AgentContext {
	return &types.AgentContext{RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Language: "zh", AgentName: types.AgentFinalizer, Stage: types.StageFinalize,
		Mutable: types.NewMutableState("启动过程"), AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{Language: "zh", PerfTrace: &types.PerfBundle{}}}}
}

func launchHandoffCall(t *testing.T, ctx *types.AgentContext, path string, end float64) types.ToolResult {
	t.Helper()
	args, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "launch_instances", "pid": 600, "time_start": 10.0, "time_end": end})
	r, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), args)
	if err != nil || !r.Success {
		t.Fatalf("launch query failed: %v %s", err, r.Summary)
	}
	return r
}

func TestLaunchInstancesHandoffAppearsOnlyWhenCalled(t *testing.T) {
	path := launchHandoffFixture(t)
	ctx := launchHandoffCtx(t)
	other, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search", "pattern": "launching", "time_start": 10.0, "time_end": 10.02})
	plain, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), other)
	if err != nil || !plain.Success {
		t.Fatalf("event search failed: %v %s", err, plain.Summary)
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{plain}})
	without := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	if strings.Contains(without, "### 启动实例") || strings.Contains(without, tracequery.LaunchInstancesHandoffTeaching) {
		t.Fatal("launch section present without a launch query")
	}
	launch := launchHandoffCall(t, ctx, path, 10.02)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{plain, launch}})
	with := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	if strings.Count(with, "### 启动实例（来自精确启动协议记录）") != 1 || !strings.Contains(with, tracequery.LaunchInstancesHandoffTeaching) ||
		!strings.Contains(with, "启动实例查询：可展示=1，已展示=1，另省略查询=0，记录不完整而未展示的查询=0，所问来源或时间窗之外而未展示的查询=0") {
		t.Fatalf("launch section missing or miscounted:\n%s", with)
	}
	if !strings.Contains(with, "container_activity:600/g1#1") {
		t.Fatal("launch instance not presented")
	}
	// Launch records take no generic listing slot (the typed tool handoff
	// still names their references like every other record's).
	launchIDs := map[string]bool{}
	for _, o := range launch.Observations {
		launchIDs[o.ID] = true
	}
	ledger := answerDocObservationLedger(ctx)
	listed := answerDocObservationPromptRecordsWithIdentity(ctx, ledger.Records, answerDocObservationLedgerPromptLimit, nil)
	if len(listed) == 0 {
		t.Fatal("generic listing is empty; the event search rows must stay listed")
	}
	for _, r := range listed {
		if launchIDs[r.ID] {
			t.Fatalf("launch record %s took a generic listing slot", r.ID)
		}
	}
}

func TestLaunchInstancesHandoffCapsQueriesAndDropsTwins(t *testing.T) {
	path := launchHandoffFixture(t)
	ctx := launchHandoffCtx(t)
	var results []types.ToolResult
	for i := 0; i < answerDocLaunchInstancesQueryLimit+1; i++ {
		results = append(results, launchHandoffCall(t, ctx, path, 10.012+float64(i)*0.001))
	}
	// A repeated call with one face is one query.
	results = append(results, launchHandoffCall(t, ctx, path, 10.012))
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	want := fmt.Sprintf("启动实例查询：可展示=%d，已展示=%d，另省略查询=1", answerDocLaunchInstancesQueryLimit+1, answerDocLaunchInstancesQueryLimit)
	if !strings.Contains(prompt, want) {
		t.Fatalf("omission line %q missing:\n%s", want, prompt)
	}
	if n := strings.Count(prompt, "## 启动实例（launch_instances）"); n != answerDocLaunchInstancesQueryLimit {
		t.Fatalf("queries shown %d", n)
	}
	// A call missing one of its instance records is refused whole and
	// counted, never shown partially.
	var window types.ObservationRecord
	for _, o := range results[0].Observations {
		if tool.IsTraceLaunchWindowRecord(o) {
			window = o
		}
	}
	if got := renderAnswerDocLaunchInstances(nil, types.ObservationLedger{Records: []types.ObservationRecord{window}}); !strings.Contains(got, "记录不完整而未展示的查询=1") || strings.Contains(got, "## 启动实例（launch_instances）") {
		t.Fatalf("incomplete call rendered: %s", got)
	}
	if got := renderAnswerDocLaunchInstances(nil, types.ObservationLedger{}); got != "" {
		t.Fatalf("empty ledger rendered %q", got)
	}
}

// A bounded fact question about a named thread keeps only generic rows whose
// subject names that thread; a launch record names a launch. The launch
// section reads the ledger itself, so the query the model made still
// reaches the answer stage, and the generic listing stays projected.
func TestLaunchInstancesHandoffSurvivesTheBoundedTargetProjection(t *testing.T) {
	path := launchHandoffFixture(t)
	ctx := launchHandoffCtx(t)
	rm := &ctx.AnalysisIR.RequestModel
	rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet,
		FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration}}
	rm.RuntimeTargets = []types.RuntimeTarget{{Kind: types.RuntimeTargetKindThread, PID: 7001, Source: "user_explicit"}}
	if !rm.RuntimeQuestionProfile.SuppressesRootCauseRankingPrompt() || !answerDocHasUserRuntimeTarget(rm) {
		t.Fatal("fixture is not a bounded named-target request")
	}
	launch := launchHandoffCall(t, ctx, path, 10.02)
	other, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search", "pattern": "launching", "time_start": 10.0, "time_end": 10.02})
	plain, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), other)
	if err != nil || !plain.Success {
		t.Fatalf("event search failed: %v %s", err, plain.Summary)
	}
	// Alone, and next to generic rows the projection keeps.
	for _, results := range [][]types.ToolResult{{launch}, {plain, launch}} {
		ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
		ledger := answerDocObservationLedger(ctx)
		kept, _, _ := answerDocFinalizerObservationRecordsWithRepeats(ctx, ledger.Records)
		for _, r := range kept {
			if tool.IsTraceLaunchInstanceRecord(r) {
				t.Fatalf("the projection kept launch record %s; this pin no longer covers the bounded-target case", r.ID)
			}
		}
		if len(results) == 2 && len(kept) == 0 {
			t.Fatal("the projection kept no generic row; the second form no longer covers the main path")
		}
		prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
		if strings.Count(prompt, "### 启动实例（来自精确启动协议记录）") != 1 || !strings.Contains(prompt, "container_activity:600/g1#1") ||
			!strings.Contains(prompt, "启动实例查询：可展示=1，已展示=1，另省略查询=0，记录不完整而未展示的查询=0，所问来源或时间窗之外而未展示的查询=0") {
			t.Fatalf("launch section lost under a bounded named-target request (%d results):\n%s", len(results), prompt)
		}
	}
}

// A launch query whose window is not inside the user's explicit window is
// not shown and is counted, like the other dedicated sections' scope rule.
func TestLaunchInstancesHandoffCountsQueriesOutsideTheRequestedWindow(t *testing.T) {
	path := launchHandoffFixture(t)
	ctx := launchHandoffCtx(t)
	start, end := 10.0, 10.015
	ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow,
		TimeStart: &start, TimeEnd: &end, SourceQuote: "10.0..10.015"}
	if !ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile.HasExplicitTimeWindows() {
		t.Fatal("fixture has no explicit window")
	}
	inside := launchHandoffCall(t, ctx, path, 10.012)
	beyond := launchHandoffCall(t, ctx, path, 10.02)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{inside, beyond}})
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	if strings.Count(prompt, "## 启动实例（launch_instances）") != 1 ||
		!strings.Contains(prompt, "启动实例查询：可展示=1，已展示=1，另省略查询=0，记录不完整而未展示的查询=0，所问来源或时间窗之外而未展示的查询=1") {
		t.Fatalf("outside query shown or not counted:\n%s", prompt)
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{beyond}})
	if prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil); strings.Contains(prompt, "### 启动实例（来自精确启动协议记录）") ||
		!strings.Contains(prompt, "所问来源或时间窗之外而未展示的查询=1") {
		t.Fatalf("only-outside query: %s", prompt)
	}
}
