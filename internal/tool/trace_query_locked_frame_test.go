package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchLockedFrameDefaultsBothOmittedBounds(t *testing.T) {
	side := func(path string, start int64) types.WorkbenchFrameSide {
		return types.WorkbenchFrameSide{Path: path,
			Frame:  &types.TraceFrameAnchor{StartNS: start + 45e6, EndNS: start + 50e6},
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: start, EndNS: start + 50e6}, Coverage: "complete"}}
	}
	base := side("base.ftrace", 2e9)
	frame := &types.WorkbenchFrameResult{Target: side("target.ftrace", 1e9), Baseline: &base,
		Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{Verified: true}}}
	ctx := &types.BusContext{RepoRoot: t.TempDir()}
	for _, tc := range []struct {
		path, view string
		lo, hi     float64
	}{
		{"target.ftrace", "event_search", 1, 1.05},
		{"base.ftrace", "event_search", 2, 2.05},
		{"base.ftrace", "thread_timeline", 2.045, 2.05},
	} {
		p := traceQueryParams{Path: tc.path, View: tc.view}
		bound, repair := traceQueryBindWorkbenchFrame(ctx, &p, nil, frame)
		if !bound || repair != nil || p.TimeStart.Seconds() != tc.lo || p.TimeEnd.Seconds() != tc.hi {
			t.Fatalf("%+v produced %v, %v, %v", tc, p.TimeStart, p.TimeEnd, repair)
		}
	}
	p := traceQueryParams{Path: "base.ftrace", View: "event_search", TimeStart: traceSecondFromAutoWindow(2)}
	if _, repair := traceQueryBindWorkbenchFrame(ctx, &p, nil, frame); repair == nil {
		t.Fatal("silently changed a partial explicit window")
	}
}

func TestLockedTraceFramePairTargetQuote(t *testing.T) {
	_, pair := bindInputTraceFramePair(lockedFramePairInput, "")
	confidence := 0.85
	profile := &emitRuntimeTargetProfileParam{Declaration: "named_target", SourceQuote: "线程号 56888", Confidence: &confidence}
	targets := []types.RuntimeTarget{
		{Kind: types.RuntimeTargetKindThread, PID: 56888, Source: "user_explicit"},
		{Kind: types.RuntimeTargetKindThread, PID: 64884, Source: "user_explicit"},
	}
	bound := bindTraceFramePairTargetQuote(lockedFramePairInput, pair, profile, targets)
	validated, issue, _ := parseRuntimeTargetProfile(lockedFramePairInput, true, bound, targets)
	if issue != "" || validated.SourceQuote != pair.SourceQuote || profile.SourceQuote != "线程号 56888" {
		t.Fatalf("literal roster quote failed validation: profile=%+v issue=%s", validated, issue)
	}
	targets[1].PID++
	if bindTraceFramePairTargetQuote(lockedFramePairInput, pair, profile, targets) != profile {
		t.Fatal("repaired a roster with a TID outside the two frame declarations")
	}
}

func TestLockedTraceFramePairArchivedAnalyzerFirstCalls(t *testing.T) {
	root := os.Getenv("CODRAX_PAIRED_ANALYZER_ARCHIVE")
	if root == "" {
		t.Skip("set CODRAX_PAIRED_ANALYZER_ARCHIVE to replay existing paired runs")
	}
	manifest, err := os.ReadFile(filepath.Join(root, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, Request string }
	if err := json.Unmarshal(manifest, &cases); err != nil {
		t.Fatal(err)
	}
	firstCall := regexp.MustCompile(`(?m)\[diag analyzer\] iter=0 phase=toolcall call\[\d+\] tool=emit_analysis params=([^\r\n]+)`)
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			folder := tc.Name
			if folder == "3606-2758" {
				folder = "2758-3606"
			}
			logs, err := filepath.Glob(filepath.Join(root, folder, "logs", "codrax*.log"))
			if err != nil || len(logs) != 1 {
				t.Fatalf("expected one original log, got %v, %v", logs, err)
			}
			log, err := os.ReadFile(logs[0])
			if err != nil {
				t.Fatal(err)
			}
			request, err := os.ReadFile(tc.Request)
			if err != nil {
				t.Fatal(err)
			}
			raw := strings.TrimPrefix(string(request), "\ufeff")
			if tc.Name == "1689-1812" {
				raw += "\n本次复跑请用正文和数据表，不生成图示。"
			}
			call := firstCall.FindSubmatch(log)
			if call == nil {
				t.Fatal("missing the original Analyzer arguments")
			}
			var params emitAnalysisParams
			if err := json.Unmarshal(call[1], &params); err != nil {
				t.Fatal(err)
			}
			scope, pair := bindInputTraceFramePair(raw, "")
			if scope == nil {
				t.Fatal("archived request does not bind both original captures")
			}
			targets, _, issue := parseRuntimeTargets(params.RuntimeTargets)
			if issue != "" {
				t.Fatal(issue)
			}
			bound := bindTraceFramePairTargetQuote(raw, pair, params.RuntimeTargetProfile, targets)
			wantIssue := "requires a required requested_answer_dimensions causal role"
			if tc.Name == "1689-1812" {
				if bound != params.RuntimeTargetProfile || len(targets) != 3 {
					t.Fatal("repair overrode a roster with an additional, unbound thread")
				}
				wantIssue = "identity is not supported by runtime_target_profile.source_quote"
			} else {
				validated, issue, _ := parseRuntimeTargetProfile(raw, true, bound, targets)
				if issue != "" || bound == params.RuntimeTargetProfile || validated.SourceQuote != pair.SourceQuote {
					t.Fatalf("no validated literal roster quote on replay: %+v, %s", validated, issue)
				}
				_, previousIssue, _ := parseRuntimeTargetProfile(raw, true, params.RuntimeTargetProfile, targets)
				if !strings.Contains(previousIssue, "identity is not supported") {
					t.Fatalf("archived roster did not exercise the original failure: %s", previousIssue)
				}
			}
			ctx := &types.BusContext{Mutable: types.NewMutableState(raw)}
			result, err := (&EmitAnalysis{}).Execute(ctx, call[1])
			if err != nil || result.Success || !strings.Contains(result.Summary, wantIssue) {
				t.Fatalf("archived first submission did not reach expected remaining error: %v %s", err, result.Summary)
			}
		})
	}
}

func TestLockedTraceFramePairArchivedMarkerCollision(t *testing.T) {
	root := os.Getenv("CODRAX_PAIRED_MARKER_ARCHIVE")
	if root == "" {
		t.Skip("set CODRAX_PAIRED_MARKER_ARCHIVE to the original dispatch directory")
	}
	logs, err := filepath.Glob(filepath.Join(root, "logs", "codrax*.log"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected one original log: %v %v", logs, err)
	}
	log, err := os.ReadFile(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	call := regexp.MustCompile(`\[diag analyzer\] iter=0 phase=toolcall call\[\d+\] tool=emit_analysis params=([^\r\n]+)`).FindSubmatch(log)
	if call == nil {
		t.Fatal("missing first Analyzer payload")
	}
	request, err := os.ReadFile(filepath.Join(root, "request.md"))
	if err != nil {
		t.Fatal(err)
	}
	question := strings.TrimPrefix(string(request), "\ufeff")
	const dimensions = "requires a required requested_answer_dimensions causal role"
	const roster = "runtime_targets[0] is structurally invalid"
	ctx := &types.BusContext{Mutable: types.NewMutableState(question)}
	result, err := (&EmitAnalysis{}).Execute(ctx, call[1])
	if err != nil || result.Success || strings.Contains(result.Summary, roster) || !strings.Contains(result.Summary, dimensions) {
		t.Fatalf("real frame-marker collision did not resolve to the independent dimension issue: %v %s", err, result.Summary)
	}
	// A TID outside the request must not receive the same correction.
	var args map[string]json.RawMessage
	var targets []emitRuntimeTargetParam
	if err := json.Unmarshal(call[1], &args); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(args["runtime_targets"], &targets); err != nil {
		t.Fatal(err)
	}
	conflicting := *targets[0].PID + 1
	targets[0].PID = &conflicting
	args["runtime_targets"], _ = json.Marshal(targets)
	encoded, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	result, err = (&EmitAnalysis{}).Execute(ctx, encoded)
	if err != nil || result.Success || !strings.Contains(result.Summary, roster) || !strings.Contains(result.Summary, dimensions) {
		t.Fatalf("independent issues were not reported together: %v %s", err, result.Summary)
	}
}

func TestLockedTraceFramePairArchivedTableDoesNotDeclareMemberRoster(t *testing.T) {
	root := os.Getenv("CODRAX_PAIRED_TABLE_ARCHIVE")
	if root == "" {
		t.Skip("set CODRAX_PAIRED_TABLE_ARCHIVE to the original dispatch directory")
	}
	logs, err := filepath.Glob(filepath.Join(root, "logs", "codrax*.log"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected one original dispatch log: %v %v", logs, err)
	}
	log, err := os.ReadFile(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	before, _, ok := strings.Cut(string(log), "TOOLRESULT emit_analysis ok=true")
	calls := regexp.MustCompile(`tool=emit_analysis params=([^\r\n]+)`).FindAllStringSubmatch(before, -1)
	if !ok || len(calls) == 0 {
		t.Fatal("no accepted original Analyzer payload")
	}
	args := json.RawMessage(calls[len(calls)-1][1])
	var params emitAnalysisParams
	if err := json.Unmarshal(args, &params); err != nil || params.Predicates.HasPerMemberTable == nil || !*params.Predicates.HasPerMemberTable {
		t.Fatalf("original request did not exercise the roster mismatch: %v", err)
	}
	request, err := os.ReadFile(filepath.Join(root, "request.md"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := &types.BusContext{Mutable: types.NewMutableState(strings.TrimPrefix(string(request), "\ufeff"))}
	result, err := (&EmitAnalysis{}).Execute(ctx, args)
	if err != nil || !result.Success {
		t.Fatalf("archived Analyzer payload failed: %v %s", err, result.Summary)
	}
	rm := ctx.Mutable.RequestModel()
	if rm == nil || rm.Predicates.HasPerMemberTable || !rm.RequestedAnswerDimensions.Active() {
		t.Fatalf("incorrect comparison table binding: %+v", rm)
	}
	if _, paired := rm.RequestedTraceFramePair(); !paired {
		t.Fatal("lost the two bound frames")
	}
	t.Run("native phase without model selection", func(t *testing.T) {
		query := regexp.MustCompile(`tool=trace_query params=(\{"comparison":[^\r\n]+)`).FindSubmatch(log)
		if query == nil {
			t.Fatal("no original bilateral window_stats tool call")
		}
		ctx.WorkDir = t.TempDir()
		ctx.RepoRoot = ctx.WorkDir
		ctx.AnalysisIR = &types.AnalysisIR{RequestModel: *rm}
		ctx.ActiveAgent, ctx.PipelineStage, ctx.Language = types.AgentExplorer, types.StageExplore, "zh"
		result, err := (&TraceQuery{}).Execute(ctx, json.RawMessage(query[1]))
		if err != nil || !result.Success {
			t.Fatalf("original native comparison failed: %v %s", err, result.Summary)
		}
		ctx.Mutable.AppendDispatchToolResult(result)
		ctx.ToolResults = []types.ToolResult{result}
		draft := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "lead", Kind: types.BlockSummary, Text: "No selected phase receipt."}}}
		snapshot := types.AnswerRuntimeComparisonSnapshot(draft, ctx)
		for _, block := range snapshot.Blocks {
			if block.RuntimeComparison == nil || block.RuntimeComparison.Bound.Metric != "H:UITaskScheduler::FlushTask" {
				continue
			}
			fact := block.RuntimeComparison.Bound
			if fact.Delta == nil || *fact.Delta != 72_000 || fact.CausalStatus != "unresolved" || len(draft.Blocks) != 1 {
				t.Fatalf("changed phase amount, causal status or draft: %+v", fact)
			}
			if !strings.Contains(snapshot.Blocks[0].Text, fact.Metric) {
				t.Fatalf("native phase missing from the conclusion: %s", snapshot.Blocks[0].Text)
			}
			t.Log(fact.Summary)
			return
		}
		t.Fatalf("native phase missing despite bilateral coverage: %s", snapshot.Blocks[0].Text)
	})
}

const lockedFramePairInput = `Investigate the target frame and the difference from its baseline.
目标 Trace：original-target.ftrace
目标 Trace 裁片：target.ftrace
基线 Trace：original-baseline.ftrace
基线 Trace 裁片：baseline.ftrace
目标帧 doFrame 1689：线程号 56888，时间范围 [2494620186000, 2495035388000) ns。
基线帧 Choreographer#doFrame 1812：线程号 64884，时间范围 [2669830907000, 2670160437000) ns。`

func TestLockedTraceFramePairBindsDeclaredSourcesAndTopics(t *testing.T) {
	scope, pair := bindInputTraceFramePair(lockedFramePairInput, "")
	if scope == nil || scope.Comparison.Current.Path != "target.ftrace" || scope.Comparison.Baseline.Path != "baseline.ftrace" || pair.Baseline.ID != 1812 || pair.Current.ID != 1689 {
		t.Fatalf("scope=%+v, pair=%+v", scope, pair)
	}
	if lo, hi := pair.Current.Seconds(); lo != 2494.620186 || hi != 2495.035388 || *scope.Comparison.Current.TimeEnd != hi {
		t.Fatalf("target seconds %g..%g", lo, hi)
	}
	topics := []types.SubTopic{
		{Summary: "分析目标帧 doFrame 1689 丢帧的深层原因。", Entities: []string{"doFrame", "measure"}},
		{Entities: []string{"doFrame 1689", "Choreographer#doFrame 1812"}},
		{Summary: "对比目标帧与基线帧 Choreographer#doFrame 1812 的耗时差异。", Entities: []string{"Choreographer#doFrame", "64884"}},
		{Summary: "doFrame 16890 的调度行为", Entities: []string{"doFrame 16890"}},
	}
	bindTraceFramePairSubTopics(topics, pair)
	if topics[0].FramePairRole != "current" || topics[1].FramePairRole != "difference" || topics[2].FramePairRole != "baseline" || topics[3].FramePairRole != "" {
		t.Fatalf("topics = %+v", topics)
	}
	if invalid, _ := bindInputTraceFramePair(strings.Replace(lockedFramePairInput, "基线 Trace 裁片：baseline.ftrace", "基线 Trace 裁片：target.ftrace", 1), ""); invalid != nil {
		t.Fatal("bound one capture as both sides")
	}
}

func TestLockedTraceFramePairDefaultsSecondsAndRejectsWrongWindow(t *testing.T) {
	scope, _ := bindInputTraceFramePair(lockedFramePairInput, "")
	ctx := &types.BusContext{AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{RawRequest: lockedFramePairInput, RuntimeArtifactScopeProfile: scope}}}
	for _, tc := range []struct {
		name       string
		json       string
		pid        int
		start, end float64
		invalid    bool
	}{
		{"current default", `{"source":"path","path":"target.ftrace","view":"window_stats"}`, 56888, 2494.620186, 2495.035388, false},
		{"baseline default", `{"source":"path","path":"baseline.ftrace","view":"root_cause_rank"}`, 64884, 2669.830907, 2670.160437, false},
		{"peer render", `{"source":"path","path":"target.ftrace","view":"window_stats","pid":57081}`, 57081, 2494.620186, 2495.035388, false},
		{"subinterval", `{"source":"path","path":"target.ftrace","view":"thread_timeline","time_start":2494.647407,"time_end":2494.733268}`, 56888, 2494.647407, 2494.733268, false},
		{"wrong units", `{"source":"path","path":"target.ftrace","view":"window_stats","time_start":2494620186,"time_end":2495035388}`, 0, 0, 0, true},
		{"wrong side", `{"source":"path","path":"baseline.ftrace","view":"window_stats","time_start":2494.620186,"time_end":2495.035388}`, 0, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p traceQueryParams
			if err := json.Unmarshal([]byte(tc.json), &p); err != nil {
				t.Fatal(err)
			}
			locked, repair := traceQueryBindLockedFrame(ctx, &p, nil)
			if !locked || (repair != nil) != tc.invalid {
				t.Fatalf("locked=%t, repair=%+v", locked, repair)
			}
			if !tc.invalid && (p.PID.Int() != tc.pid || p.TimeStart.Seconds() != tc.start || p.TimeEnd.Seconds() != tc.end) {
				t.Fatalf("selector tid=%d, %.9f..%.9f", p.PID.Int(), p.TimeStart.Seconds(), p.TimeEnd.Seconds())
			}
		})
	}
	if failure := traceFramePairCompletionFailure(ctx, nil, ""); failure == nil || failure.Repair == nil || len(failure.Repair.Targets) != 2 {
		t.Fatalf("pair without current evidence closed: %+v", failure)
	}
}

func TestLockedTraceFramePairHarmonyReceiveVsync(t *testing.T) {
	raw := strings.NewReplacer("doFrame 1689", "ReceiveVsync 10843", "Choreographer#doFrame 1812", "ReceiveVsync 11387").Replace(lockedFramePairInput)
	scope, pair := bindInputTraceFramePair(raw, "")
	if scope == nil || pair.Current.Marker != "ReceiveVsync 10843" || pair.Baseline.Marker != "ReceiveVsync 11387" {
		t.Fatalf("Harmony input was not bound: %+v", pair)
	}
	ctx := &types.BusContext{AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{RawRequest: raw, RuntimeArtifactScopeProfile: scope}}}
	p := traceQueryParams{Source: "path", Path: "baseline.ftrace", View: "thread_timeline"}
	locked, repair := traceQueryBindLockedFrame(ctx, &p, nil)
	if !locked || repair != nil || p.PID.Int() != 64884 || p.TimeStart.Seconds() != 2669.830907 || p.TimeEnd.Seconds() != 2670.160437 {
		t.Fatalf("Harmony selector = %+v, repair=%+v", p, repair)
	}
	if p.Platform != "" || p.TraceFlavor != "" {
		t.Fatal("locking a Harmony frame must leave native platform detection in charge")
	}
}

func TestLockedTraceFrameAllowsOnlyTargetDeclaredDelayWindow(t *testing.T) {
	scope, pair := bindInputTraceFramePair(lockedFramePairInput, "")
	wide := pair.Current
	wide.StartNS -= 1000000
	start, end := wide.Seconds()
	scope.Comparison.Current.TimeStart = &start
	selection := &types.NativeFrameSelection{Scope: scope, Pair: &pair, AnalysisWindow: wide}
	ctx := &types.BusContext{AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
		RawRequest: lockedFramePairInput, RuntimeArtifactScopeProfile: scope, NativeFrameSelection: selection,
	}}}
	p := traceQueryParams{Path: "target.ftrace", View: "window_stats",
		TimeStart: traceSecondFromAutoWindow(start), TimeEnd: traceSecondFromAutoWindow(end)}
	if locked, repair := traceQueryBindLockedFrame(ctx, &p, nil); !locked || repair != nil || p.PID.Int() != wide.TID {
		t.Fatalf("declared target window was rejected: %+v", repair)
	}
	p.PID = FlexInt(wide.TID + 1)
	if _, repair := traceQueryBindLockedFrame(ctx, &p, nil); repair == nil {
		t.Fatal("wider target window was applied to a peer")
	}
	p.PID = FlexInt(wide.TID)
	p.TimeStart = traceSecondFromAutoWindow(start - 0.010)
	if _, repair := traceQueryBindLockedFrame(ctx, &p, nil); repair == nil {
		t.Fatal("window outside the declared target range was accepted")
	}
	p = traceQueryParams{Path: "target.ftrace", View: "window_stats"}
	if _, repair := traceQueryBindLockedFrame(ctx, &p, nil); repair != nil || p.TimeStart.Seconds() == start {
		t.Fatalf("default selected frame was replaced with the wide window: %+v", p)
	}
}
