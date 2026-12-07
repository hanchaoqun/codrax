package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/outputdump"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestAcceptedFrameComparisonDeadlineReplay(t *testing.T) {
	archive := os.Getenv("CODRAX_FRAME_DEADLINE_REPLAY")
	if archive == "" {
		t.Skip("no archived deadline request")
	}
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Request                      string
		Analysis, Draft, FlatSummary json.RawMessage
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	mu := types.NewMutableState(f.Request)
	work := t.TempDir()
	bus := &types.BusContext{Ctx: t.Context(), Mutable: mu, WorkDir: work, RepoRoot: work, Language: "zh", Mode: types.ModeRead, ActiveAgent: types.AgentAnalyzer, PipelineStage: types.StageAnalyze}
	if result, err := (&tool.EmitAnalysis{}).Execute(bus, f.Analysis); err != nil || !result.Success {
		t.Fatalf("archived Analyzer submission did not normalize: %v %s", err, result.Summary)
	}
	bus.AnalysisIR, err = buildAnalysisIR(ctxbuilder.BuildAgentContext(bus, types.AgentAnalyzer, types.StageAnalyze))
	if err != nil {
		t.Fatal(err)
	}
	bus.ActiveAgent, bus.PipelineStage = types.AgentExplorer, types.StageExplore
	result, ok := tool.MeasurePreparedFramePair(bus)
	if !ok {
		t.Fatalf("native comparison did not publish: %s", result.Summary)
	}
	mu.AppendDispatchToolResult(result)
	mu.SetTurnAArtifacts(types.TurnAArtifacts{UserQuestion: f.Request, ToolResults: []types.ToolResult{result}})
	bus.ToolResults = []types.ToolResult{result}
	bus.ActiveAgent, bus.PipelineStage = types.AgentFinalizer, types.StageFinalize
	ctx := ctxbuilder.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize)
	if profile := ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile; profile.Scope != types.RuntimeQuestionScopeBoundedFactSet || !profile.FrameCausalityRequested {
		t.Fatalf("runtime breadth or independent causality request lost: %+v", profile)
	}
	var draft types.AnswerDocumentV2
	if err := json.Unmarshal(f.Draft, &draft); err != nil || len(draft.Blocks) == 0 {
		t.Fatalf("invalid accepted archived draft: %v", err)
	}
	// Resume at the exact acceptance boundary recorded in the stalled run.
	// The archived advisory response should never be requested or executed.
	mu.SetAnswerDocumentV2WithMutation(types.MutationReplaceAll, &draft)
	e := &answerDocumentEvaluator{mu: mu, language: "zh"}
	sig := e.Observe(ctx, LoopObservation{Phase: PhaseMidLoop})
	if !sig.StopRequested || sig.HintRequested {
		t.Fatalf("accepted report still waits for an optional patch: %+v", sig)
	}
	snapshot := types.AnswerRuntimeComparisonSnapshot(&draft, bus)
	surfaces := render.RenderAnswerDocumentSurfaces(snapshot, "zh")
	if surfaces.ComparisonReport == nil || surfaces.ComparisonReport.VerifiedEvidence == nil ||
		!strings.Contains(surfaces.Answer, "+96.900 ms") || !strings.Contains(surfaces.Answer, "50874") {
		t.Fatal("stopping before the optional patch lost bound comparison evidence")
	}
	files := outputdump.WriteResult(outputdump.Args{Dir: work, Max: 1, Now: time.Now(), PID: os.Getpid(),
		Language: "zh", Request: f.Request, Answer: surfaces.Answer, AnswerSurfaces: &surfaces, RequireRootCauseJSON: true})
	for _, path := range []string{files.MarkdownPath, files.HTMLPath} {
		body, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(body, []byte("+96.900 ms")) || !bytes.Contains(body, []byte("50874")) {
			t.Fatalf("missing bound baseline and phase delta in %q: %v", path, err)
		}
	}
	body, err := os.ReadFile(files.RootCauseJSONPath)
	if err != nil {
		t.Fatal(err)
	}
	var artifact outputdump.DefaultRootCauseArtifact
	if err := json.Unmarshal(body, &artifact); err != nil || artifact.ComparisonReport == nil ||
		artifact.ComparisonReport.VerifiedEvidence == nil || artifact.AssessmentStatus != "not_evaluated" {
		t.Fatalf("invalid paired report JSON: %v", err)
	}
	evidence := artifact.ComparisonReport.VerifiedEvidence
	if evidence.Pair.Baseline.TID != 50874 || evidence.Pair.Current.TID != 46571 ||
		evidence.Pair.Baseline.StartNS != 3821454545000 || evidence.Pair.Baseline.EndNS != 3821768582000 ||
		evidence.Pair.Current.StartNS != 3733881334000 || evidence.Pair.Current.EndNS != 3734292230000 ||
		!slices.ContainsFunc(evidence.Phases, func(phase types.TraceComparisonPhase) bool {
			return phase.Duration != nil && phase.Duration.Metric == "traversal" && phase.Duration.Delta != nil &&
				fmt.Sprintf("%+.3f ms", float64(*phase.Duration.Delta)/1e6) == "+96.900 ms"
		}) {
		t.Fatalf("published JSON diverged from native frame evidence: %+v", evidence.Pair)
	}
	t.Log("Archived Analyzer JSON accepted once; accepted Finalizer draft stops before advisory with verified phase delta +96.900 ms")
	if len(f.FlatSummary) > 0 {
		flatState := types.NewMutableState("Summarize the supplied evidence.")
		flatBus := &types.BusContext{Ctx: t.Context(), Mutable: flatState, Language: "zh", WorkDir: work, RepoRoot: work}
		flat, err := (&tool.EmitAnswerDocument{}).Execute(flatBus, f.FlatSummary)
		if err != nil || !flat.Success || flatState.AnswerDocumentV2() == nil {
			t.Fatalf("archived flat summary failed: %v %s", err, flat.Summary)
		}
		t.Log("Archived flat Finalizer summary accepted through the normal block validator")
	}
}

func TestPairedReportQualifiesWakeupOnlySchedulingClaim(t *testing.T) {
	question := "目标帧 doFrame 1689：线程号 56888，时间范围 [2494620186000, 2495035388000) ns。\n基线帧 doFrame 1812：线程号 64884，时间范围 [2669830907000, 2670160437000) ns。"
	ctx := &types.AgentContext{
		Mutable: types.NewMutableState(question), Stage: types.StageFinalize, AgentName: types.AgentFinalizer,
		AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
			RawRequest:             question,
			RuntimeQuestionProfile: &types.RuntimeQuestionProfile{FrameCausalityRequested: true},
			RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{Comparison: &types.RuntimeArtifactComparisonScope{
				Baseline: types.RuntimeArtifactComparisonSide{Path: "baseline.ftrace", RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: "基线"}},
				Current:  types.RuntimeArtifactComparisonSide{Path: "target.ftrace", RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: "目标"}},
			}},
		}},
	}
	ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
	original := "观测到主线程的睡眠与唤醒方就绪时间重叠。目标帧把更多时间花在「等协作线程被调度」上。因此丢失迟到的主因是目标帧自身的绘制工作量与运行频点供给。"
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Kind: types.BlockSection, Text: original,
		RuntimeComparison: &types.AnswerRuntimeComparisonReceipt{Bound: &types.TraceComparisonFact{Explanation: original}},
	}}}
	out, repaired := projectTraceCausalProse(ctx, doc, "zh")
	text := out.Blocks[0].Text
	if repaired != 2 || strings.Contains(text, "等协作线程被调度") || strings.Contains(text, "主因") || !strings.Contains(text, "未证实") ||
		!strings.Contains(text, "观测到主线程的睡眠与唤醒方就绪时间重叠") ||
		out.Blocks[0].RuntimeComparison.Bound.Explanation != text || doc.Blocks[0].Text != original {
		t.Fatalf("published prose/evidence are inconsistent: repairs=%d text=%q", repaired, text)
	}
}

func TestPairedNegativeArchivalStateBinding(t *testing.T) {
	folder := os.Getenv("CODRAX_NEGATIVE_CASE_ARTIFACT")
	if folder == "" {
		t.Skip("set CODRAX_NEGATIVE_CASE_ARTIFACT to the original negative-delta case")
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	logs, err := filepath.Glob(filepath.Join(folder, "logs", "codrax*.log"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected one archived log, got %v %v", logs, err)
	}
	wireLine := func(log, name string, last bool) string {
		t.Helper()
		prefix := "tool=" + name + " params="
		pos := strings.Index(log, prefix)
		if last {
			pos = strings.LastIndex(log, prefix)
		}
		if pos < 0 {
			t.Fatalf("missing archived %s call", name)
		}
		raw, _, _ := strings.Cut(log[pos+len(prefix):], "\n")
		return raw
	}
	auditLog := string(read(logs[0]))
	var original struct {
		Report types.TraceComparisonReport `json:"comparison_report"`
	}
	if err := json.Unmarshal(read(filepath.Join(folder, "root-causes.json")), &original); err != nil {
		t.Fatal(err)
	}
	var draft types.AnswerDocumentV2
	if err := json.Unmarshal([]byte(wireLine(auditLog, "emit_answer_document", false)), &draft); err != nil {
		t.Fatal(err)
	}
	var wrong, frame *types.TraceComparisonFact
	for _, f := range original.Report.Comparisons {
		switch f.Metric {
		case "thread.running_wall_time":
			wrong = f
		case "frame.window_duration":
			frame = f
		}
	}
	if wrong == nil || frame == nil || wrong.Baseline.ThreadID == frame.Baseline.ThreadID {
		t.Fatal("archived report does not contain the original mixed-thread binding")
	}
	question := string(read(filepath.Join(folder, "request.md")))
	mu := types.NewMutableState(question)
	work := t.TempDir()
	bus := &types.BusContext{Mutable: mu, WorkDir: work, RepoRoot: work, Language: "zh", ActiveAgent: types.AgentAnalyzer, PipelineStage: types.StageAnalyze}
	if r, err := (&tool.EmitAnalysis{}).Execute(bus, json.RawMessage(wireLine(auditLog, "emit_analysis", true))); err != nil || !r.Success {
		t.Fatalf("archive analysis: %v %s", err, r.Summary)
	}
	bus.AnalysisIR, err = buildAnalysisIR(ctxbuilder.BuildAgentContext(bus, types.AgentAnalyzer, types.StageAnalyze))
	if err != nil {
		t.Fatal(err)
	}
	bus.ActiveAgent, bus.PipelineStage = types.AgentExplorer, types.StageExplore
	for _, m := range []*types.TraceComparisonMeasurement{frame.Baseline, frame.Current, wrong.Baseline} {
		raw, _ := json.Marshal(map[string]any{"view": "window_stats", "source": "path", "path": m.Source, "pid": m.ThreadID,
			"time_start": float64(m.StartNS) / 1e9, "time_end": float64(m.EndNS) / 1e9})
		result, err := (&tool.TraceQuery{}).Execute(bus, raw)
		if err != nil || !result.Success {
			t.Fatalf("native measurement for %d: %v %s", m.ThreadID, err, result.Summary)
		}
		mu.AppendDispatchToolResult(result)
		bus.ToolResults = append(bus.ToolResults, result)
	}
	catalog := types.BuildRuntimeComparisonCatalog(bus)
	blockIndex := slices.IndexFunc(draft.Blocks, func(b types.AnswerBlock) bool { return b.ID == wrong.ID })
	if blockIndex < 0 || draft.Blocks[blockIndex].RuntimeComparison == nil {
		t.Fatalf("missing original wrong selector for %s", wrong.ID)
	}
	block := draft.Blocks[blockIndex]
	if block.RuntimeComparison.Baseline.MeasurementID != wrong.Baseline.ID || block.RuntimeComparison.Current.MeasurementID != wrong.Current.ID {
		t.Fatal("archived wire selector differs from the published mixed-thread binding")
	}
	match := func(side map[string]types.TraceComparisonMeasurement, old *types.TraceComparisonMeasurement) *types.RuntimeComparisonOperand {
		t.Helper()
		for id, m := range side {
			if m.Metric == old.Metric && m.ThreadID == old.ThreadID && m.StartNS == old.StartNS && m.EndNS == old.EndNS {
				return &types.RuntimeComparisonOperand{MeasurementID: id}
			}
		}
		t.Fatalf("original state operand %s for %d was not republished by Trace", old.ID, old.ThreadID)
		return nil
	}
	block.RuntimeComparison.Baseline = match(catalog.Baseline, wrong.Baseline)
	block.RuntimeComparison.Current = match(catalog.Current, wrong.Current)
	block.RuntimeComparison.Bound, err = catalog.Bind(block.ID, block.Text, block.RuntimeComparison)
	if err != nil {
		t.Fatal(err)
	}
	out := render.RenderAnswerDocumentWithAttachmentSurfaces(&types.AnswerDocumentV2{Blocks: []types.AnswerBlock{block}}, nil, "zh")
	fact := out.ComparisonReport.Comparisons[0]
	if fact.Delta == nil || *fact.Delta != -1_060_000 || fact.Baseline.ThreadID != 10536 || !strings.Contains(out.Answer, "-1.060 ms") {
		t.Fatalf("report does not compare the two main threads: %+v", fact)
	}
}

func TestPairedFrameArchivedDraftEvidenceConsistency(t *testing.T) {
	path := os.Getenv("CODRAX_PAIRED_DRAFT_LOG")
	if path == "" {
		t.Skip("set CODRAX_PAIRED_DRAFT_LOG to the archived paired-frame run")
	}
	question, err := os.ReadFile(os.Getenv("CODRAX_PAIRED_DRAFT_QUESTION"))
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var analysis, completion, draft json.RawMessage
	var queries []json.RawMessage
	// Dispatch publications are run-local. Bind source-line and typed-row
	// coordinates from the original wire log to the fresh publication.
	candidatePattern := regexp.MustCompile("\\[trace_finding\\] candidate (\\S+) subject=(.*) evidence=\\[(.*?) (trace_query:publication-[a-f0-9]+)(#[^\\s\\]]+)\\] qualifier=")
	var candidates [][]string
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 8<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if match := candidatePattern.FindStringSubmatch(line); match != nil {
			candidates = append(candidates, match)
		}
		if !strings.Contains(line, "phase=toolcall call[") {
			continue
		}
		toolName, raw, ok := strings.Cut(line[strings.LastIndex(line, " tool=")+6:], " params=")
		if !ok {
			continue
		}
		switch toolName {
		case "emit_analysis":
			analysis = json.RawMessage(raw)
		case "trace_query":
			if strings.Contains(line, "[diag explorer]") {
				queries = append(queries, json.RawMessage(raw))
			}
		case "emit_investigation_complete":
			completion = json.RawMessage(raw)
		case "emit_answer_document":
			if draft == nil && strings.Contains(line, "[diag finalizer]") {
				draft = json.RawMessage(raw)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	scopedDraft := bytes.Contains(draft, []byte("目标侧 measure 内部")) && bytes.Contains(draft, []byte("等一个同进程辅助线程"))
	if len(queries) == 0 || len(analysis) == 0 || (!scopedDraft && !strings.Contains(string(draft), "目标侧并未变长")) {
		t.Fatal("archive must contain the original contradictory draft and its upstream calls")
	}
	mu := types.NewMutableState(string(question))
	work := t.TempDir()
	bus := &types.BusContext{Mutable: mu, WorkDir: work, RepoRoot: work, Language: "zh", ActiveAgent: types.AgentAnalyzer, PipelineStage: types.StageAnalyze}
	if result, err := (&tool.EmitAnalysis{}).Execute(bus, analysis); err != nil || !result.Success {
		t.Fatalf("analysis: %v %s", err, result.Summary)
	}
	bus.AnalysisIR, err = buildAnalysisIR(ctxbuilder.BuildAgentContext(bus, types.AgentAnalyzer, types.StageAnalyze))
	if err != nil {
		t.Fatal(err)
	}
	bus.ActiveAgent, bus.PipelineStage = types.AgentExplorer, types.StageExplore
	for i, query := range queries {
		result, err := (&tool.TraceQuery{}).Execute(bus, query)
		if err != nil {
			t.Fatalf("query %d: %v", i+1, err)
		}
		t.Logf("query %d: success=%t observations=%d", i+1, result.Success, len(result.Observations))
		mu.AppendDispatchToolResult(result)
		bus.ToolResults = append(bus.ToolResults, result)
	}
	result, err := (&tool.EmitInvestigationComplete{}).Execute(bus, completion)
	if err != nil || !result.Success || !mu.IsInvestigationComplete() {
		t.Fatalf("archived Explorer closure: %v %s", err, result.Summary)
	}
	bus.ToolResults = append(bus.ToolResults, result)
	mu.SetTurnAArtifacts(types.TurnAArtifacts{UserQuestion: string(question), ToolResults: bus.ToolResults})
	bus.ActiveAgent, bus.PipelineStage = types.AgentFinalizer, types.StageFinalize
	ctx := ctxbuilder.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize)
	if err := prepareTraceFindingContract(ctx); err != nil {
		t.Fatal(err)
	}
	publications := make(map[string]string)
	for _, old := range candidates {
		if !bytes.Contains(draft, []byte(old[1])) {
			continue
		}
		var matchedID string
		for _, candidate := range mu.TraceFindingContract().Candidates {
			decision := candidate.Decision
			if !candidate.PrimaryEligible || !slices.Contains(decision.EvidenceRefs, old[3]) {
				continue
			}
			for _, ref := range decision.EvidenceRefs {
				fresh, ok := strings.CutSuffix(ref, old[5])
				if !ok || !strings.HasPrefix(fresh, "trace_query:publication-") {
					continue
				}
				if matchedID != "" || publications[old[4]] != "" && publications[old[4]] != fresh {
					t.Fatalf("ambiguous replay of candidate %s at %s", old[1], old[3])
				}
				matchedID, publications[old[4]] = decision.CandidateID, fresh
			}
		}
		if matchedID == "" {
			t.Fatalf("original candidate %s was not published at %s %s", old[1], old[3], old[5])
		}
		draft = bytes.ReplaceAll(draft, []byte(old[1]), []byte(matchedID))
	}
	for old, fresh := range publications {
		draft = bytes.ReplaceAll(draft, []byte(old), []byte(fresh))
	}
	report, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(path)), "root-causes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var original struct {
		Report types.TraceComparisonReport `json:"comparison_report"`
	}
	if err := json.Unmarshal(report, &original); err != nil {
		t.Fatal(err)
	}
	if scopedDraft {
		var authored types.AnswerDocumentV2
		if err := json.Unmarshal(draft, &authored); err != nil {
			t.Fatal(err)
		}
		work := types.BuildRuntimeWorkRelationContract(types.ObservationLedgerInputFromAgentContext(ctx, types.ObservationPromptRecordLimit),
			types.RuntimeWorkRelationRequested(ctx.AnalysisIR.RequestModel))
		for _, block := range authored.Blocks {
			receipt := block.RuntimeWorkRelation
			if receipt == nil {
				continue
			}
			// In this archive the emitted receipt names the current frame's
			// doFrame business span. Rebind its publication ID to an exact
			// matching thread, closed marker and query interval.
			pair, _ := ctx.AnalysisIR.RequestModel.RequestedTraceFramePair()
			lo, hi := pair.Current.Seconds()
			match := ""
			for _, row := range work.Rows {
				m, ok := row.BusinessSpanMeasurement()
				if !ok || types.TraceComparisonMarkerName(row.WorkLabel) != "Choreographer#doFrame" ||
					!strings.HasSuffix(row.Subject, fmt.Sprintf("-%d", pair.Current.TID)) ||
					m.StartTs != lo || m.EndTs != hi || m.QueryStartTs != lo || m.QueryEndTs != hi ||
					(m.FullKnown && (m.FullStartTs != lo || m.FullEndTs != hi)) {
					continue
				}
				if match == "" || row.ObservationID < match {
					match = row.ObservationID
				}
			}
			if match == "" {
				t.Fatalf("archived work relation %q has no exact current-frame witness", receipt.ObservationID)
			}
			draft = bytes.ReplaceAll(draft, []byte(receipt.ObservationID), []byte(match))
		}
	}
	catalog := types.BuildRuntimeComparisonCatalog(bus)
	for _, comparison := range original.Report.Comparisons {
		for i, old := range []*types.TraceComparisonMeasurement{comparison.Baseline, comparison.Current} {
			if old == nil || old.ID == "" || !bytes.Contains(draft, []byte(old.ID)) {
				continue
			}
			side := []map[string]types.TraceComparisonMeasurement{catalog.Baseline, catalog.Current}[i]
			var match string
			for id, measurement := range side {
				if measurement.Source == old.Source && measurement.Metric == old.Metric && measurement.Caliber == old.Caliber &&
					measurement.ThreadID == old.ThreadID && measurement.StartNS == old.StartNS && measurement.EndNS == old.EndNS &&
					measurement.StartLine == old.StartLine && measurement.EndLine == old.EndLine {
					if match != "" {
						t.Fatalf("ambiguous replay of measurement %s", old.ID)
					}
					match = id
				}
			}
			if match == "" {
				t.Fatalf("original measurement %s (%s) was not published", old.ID, old.Metric)
			}
			draft = bytes.ReplaceAll(draft, []byte(old.ID), []byte(match))
		}
	}
	capture := &hmc376Adapter{window: 200000, script: func(n int) (llm.Response, error) {
		if n != 1 {
			return llm.Response{}, errors.New("unexpected model repair after replay")
		}
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "archived", Name: "emit_answer_document", Params: draft}}}, nil
	}}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	agent := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 3})
	out, err := agent.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
	if err != nil || len(capture.messages) != 1 || mu.AnswerDocumentV2() == nil {
		if len(capture.messages) > 1 {
			for _, message := range capture.messages[1] {
				if message.Role == "tool" || len(message.Content) < 3000 && message.Role == "user" {
					t.Logf("repair %s: %.3000s", message.Role, message.Content)
				}
			}
		}
		t.Fatalf("archived draft failed to publish in one call: %v (calls=%d, accepted=%t)", err, len(capture.messages), mu.AnswerDocumentV2() != nil)
	}
	surfaces := mu.AnswerRenderedSurfaces()
	if surfaces == nil || surfaces.ComparisonReport == nil || mu.TraceRootCauseReport() == nil {
		t.Fatal("missing published comparison or root-cause JSON")
	}
	if !strings.Contains(out.FinalAnswer, "+82.176 ms") || strings.Contains(out.FinalAnswer, "目标侧并未变长") {
		t.Fatal("published answer contradicts its bound measure difference")
	}
	if scopedDraft {
		if strings.Contains(out.FinalAnswer, "目标侧 measure 内部") || strings.Contains(out.FinalAnswer, "等一个同进程辅助线程") ||
			!strings.Contains(out.FinalAnswer, "等待对象") ||
			!strings.Contains(out.FinalAnswer, "Account-ApiDisp-57053 → .ugc.aweme.lite-56888") {
			t.Fatal("the published answer did not replace the unsupported waiting claim with its observed wakeup")
		}
		for _, heading := range []string{"目标侧与基线侧的耗时差异", "丢帧的深层原因"} {
			if !strings.Contains(out.FinalAnswer, heading) {
				t.Errorf("accepted narrative section was dropped: %s", heading)
			}
		}
	}
	for _, comparison := range surfaces.ComparisonReport.Comparisons {
		if comparison.Metric == "measure" && (comparison.Delta == nil || *comparison.Delta != 82_176_000 ||
			strings.Contains(comparison.Explanation, "目标侧并未变长") || comparison.CausalStatus != "unresolved") {
			t.Fatalf("inconsistent measure comparison: %+v", comparison)
		}
	}
	for _, cause := range mu.TraceRootCauseReport().RootCauses {
		if cause.ThreadName == "Account-ApiDisp-57053" {
			if cause.CausalQualifier != types.TraceCausalQualifierFrameUnproven {
				t.Fatalf("wakeup-only root cause is %q", cause.CausalQualifier)
			}
			return
		}
	}
	t.Fatal("archived Account-ApiDisp root-cause selection was lost")
}

// Opt-in replay of native evidence. The adapter captures the real public
// Finalizer dispatch locally and returns before any provider is contacted.
func TestFrameFinalizerProductionDispatchReplay(t *testing.T) {
	path := os.Getenv("CODRAX_FRAME_DISPATCH_REPLAY")
	if path == "" {
		t.Skip("set CODRAX_FRAME_DISPATCH_REPLAY to use the archived frame fixtures")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixtures struct {
		SingleFrame, SingleLog, PairQuestion string
		PairAnalyzer, PairQuery              json.RawMessage
	}
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	t.Run("single", func(t *testing.T) {
		ctx, _, _ := freezeTraceFinalizerPrototype(t, fixtures.SingleLog, fixtures.SingleFrame, t.TempDir())
		assertFrameFinalizerDispatch(t, ctx, "saved frame preanalysis", "Target-thread business measurement")
	})
	t.Run("pair", func(t *testing.T) {
		mu := types.NewMutableState(fixtures.PairQuestion)
		work := t.TempDir()
		bus := &types.BusContext{Mutable: mu, WorkDir: work, RepoRoot: work, Language: "zh", ActiveAgent: types.AgentAnalyzer, PipelineStage: types.StageAnalyze}
		if result, err := (&tool.EmitAnalysis{}).Execute(bus, fixtures.PairAnalyzer); err != nil || !result.Success {
			t.Fatalf("analysis: %v %s", err, result.Summary)
		}
		bus.AnalysisIR, err = buildAnalysisIR(ctxbuilder.BuildAgentContext(bus, types.AgentAnalyzer, types.StageAnalyze))
		if err != nil {
			t.Fatal(err)
		}
		bus.ActiveAgent, bus.PipelineStage = types.AgentExplorer, types.StageExplore
		result, err := (&tool.TraceQuery{}).Execute(bus, fixtures.PairQuery)
		if err != nil || !result.Success {
			t.Fatalf("pair query: %v %s", err, result.Summary)
		}
		mu.AppendDispatchToolResult(result)
		mu.SetTurnAArtifacts(types.TurnAArtifacts{UserQuestion: fixtures.PairQuestion, ToolResults: []types.ToolResult{result}})
		mu.SetInvestigationComplete("Native frame windows measured on both sides")
		bus.ToolResults = []types.ToolResult{result}
		bus.ActiveAgent, bus.PipelineStage = types.AgentFinalizer, types.StageFinalize
		ctx := ctxbuilder.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize)
		assertFrameFinalizerDispatch(t, ctx, "Bound Trace comparison measurements")

		doc := gapcG13SummaryDoc("已完成同口径帧耗时对比。")
		if snapshot := types.AnswerRuntimeComparisonSnapshot(doc, bus); snapshot.VerifiedTraceComparison == nil {
			t.Fatal("fixture did not publish verified paired evidence")
		}
		candidateBus, _, _ := b1672Context("zh")
		mu.SetTraceFindingContract(candidateBus.Mutable.TraceFindingContract())
		e := &answerDocumentEvaluator{language: "zh"}
		if signal := e.postEmitAdvisorySignal(ctx, doc); !signal.HintRequested ||
			!strings.Contains(signal.Hint, "replace_trace_root_causes") {
			t.Fatalf("verified comparison suppressed the missing structured decision: %+v", signal)
		}
	})
}

func TestWorkbenchFrameSharedFinalizerDispatch(t *testing.T) {
	for _, name := range []string{"single", "pair"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "capture.systrace")
			target := &types.TraceFrameAnchor{ID: 18, TID: 7, StartNS: 47_000_000, EndNS: 55_000_000}
			ns := int64(4_321_000)
			frame := &types.WorkbenchFrameResult{
				Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Frame: target, Verified: true}},
				Target: types.WorkbenchFrameSide{Frame: target, Path: path,
					Window:  &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 40_000_000, EndNS: target.EndNS}, Coverage: "complete"},
					Metrics: map[string]types.WorkbenchFrameMetric{"main.io": {ValueNS: &ns, Coverage: "complete", Caliber: "workbench_main_scheduler", EvidenceRef: "event/L123"}},
					Facts:   map[string]json.RawMessage{"conclusions": json.RawMessage(`[{"root_cause":"IO wait on the frame thread"}]`), "unknown_ns": json.RawMessage("10000")}},
				Primary:    &types.WorkbenchFrameCandidate{Mechanism: "io_blocking", ImpactNS: ns, ImpactKind: "measured", EvidenceRef: "wake/L133"},
				Comparison: "single",
			}
			request := "分析目标帧丢帧的原因。"
			want := []string{"Write the opening summary as a short conclusion in prose", "call the mechanism a candidate throughout the report",
				"IO wait on the frame thread", "event/L123", "wake/L133", "total I/O-classified time (A ∪ B) = 4.321 ms",
				"Closed invocation [0.047000000, 0.055000000) s = 8.000 ms", "Analysis window [0.040000000, 0.055000000) s = 15.000 ms",
				"Participants combined, cumulative unclassified work = 0.010 ms", "Independent investigation scalar (supporting assessment, check against its scoped Trace events): Kernel-marked D = 1.500 ms, window=0.041-0.043 s"}
			if name == "pair" {
				request = "对比两帧的差异。"
				base := &types.TraceFrameAnchor{ID: 10, TID: 7, StartNS: 10_000_000, EndNS: 15_000_000}
				baseNS := int64(1_234_000)
				frame.Selection.Baseline = &types.WorkbenchFrameIdentity{Frame: base, Verified: true}
				frame.Selection.Grade = "reference_only"
				frame.Target.Step = &types.WorkbenchFrameStep{Key: "layout", Matches: 2, EvidenceRef: "trace/step"}
				frame.Baseline = &types.WorkbenchFrameSide{Frame: base, Path: path,
					Candidates: []types.WorkbenchFrameCandidate{{Mechanism: "buffer_wait", EvidenceRef: "baseline/buffer", ResourceID: "queue-3"}}}
				frame.Candidates = []types.WorkbenchFrameCandidate{*frame.Primary, {
					Mechanism: "postAndWait", ImpactKind: "measured", ImpactNS: 1_000_000, StartEvidenceRef: "handoff/start", EndEvidenceRef: "handoff/end",
					ProducerWait: []types.WorkbenchFrameRange{{StartNS: 49_000_000, EndNS: 50_000_000}},
				}}
				frame.Deltas = map[string]types.WorkbenchFrameDelta{"main.io": {TargetNS: ns, BaselineNS: baseNS, DeltaNS: ns - baseNS, BaselineStatus: "measured", Caliber: "workbench_main_scheduler"}}
				frame.Comparison = "descriptive"
				want = append(want, "target 4.321 ms, baseline 1.234 ms (measured), target minus baseline +3.087 ms", "descriptive (reference_only)",
					`Business step "layout", 2 matches (ref trace/step)`, "endpoints=[handoff/start, handoff/end]", "Producer wait interval [0.049000000, 0.050000000) s, 1.000 ms",
					"Baseline explanations to assess against this side's measurements", "baseline/buffer resource=queue-3")
			}
			rm := types.RequestModel{RawRequest: request, Intent: types.IntentTrace, NativeFrameSelection: &types.NativeFrameSelection{Workbench: frame}}
			mu := types.NewMutableState(request)
			mu.SetRequestModel(rm)
			mu.SetInvestigationComplete("Scoped scheduler measurements recorded")
			mu.SetInvestigationAggregateFacts([]types.AnswerAggregateFact{{Kind: types.AnswerAggregateScalar,
				Label: "Kernel-marked D", Value: "1.500", Unit: "ms", Dimensions: []types.AnswerAggregateDimension{{Name: "window", Value: "0.041-0.043 s"}}}})
			mu.AppendDispatchToolResult(types.ToolResult{Success: true, Observations: frame.Observations()})
			bus := &types.BusContext{Mutable: mu, RepoRoot: dir, WorkDir: dir, Language: "zh",
				AnalysisIR:               &types.AnalysisIR{RequestModel: rm, AnswerContract: types.AnswerContract{Language: "zh"}},
				RuntimeArtifactPreflight: types.RuntimeArtifactPreflightProfile{Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: path, Carrier: "path"}}}}
			ctx := ctxbuilder.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize)
			assertFrameFinalizerDispatch(t, ctx, want...)
		})
	}
}

func assertFrameFinalizerDispatch(t *testing.T, ctx *types.AgentContext, wanted ...string) {
	t.Helper()
	capture := &hmc376Adapter{window: 200000, script: func(int) (llm.Response, error) {
		return llm.Response{}, errors.New("local capture complete")
	}}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	agent := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1})
	_, _ = agent.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
	if len(capture.messages) != 1 || len(capture.messages[0]) < 2 {
		t.Fatalf("expected one finalizer request, captured %d", len(capture.messages))
	}
	if count := strings.Count(capture.messages[0][0].Content, ctxbuilder.TraceAnalysisWritingGuidance); count != 1 {
		t.Errorf("shared Trace writing guidance appears %d times, want 1", count)
	}
	for _, needle := range append(wanted, "structural emit-time constraints") {
		if !slices.ContainsFunc(capture.messages[0], func(message llm.Message) bool { return strings.Contains(message.Content, needle) }) {
			t.Errorf("request missing %q", needle)
		}
	}
	if len(capture.tools[0]) == 0 || capture.tools[0][0].Name != "emit_answer_document" {
		t.Fatal("native answer-document tool was not offered")
	}
	t.Logf("native request bytes=%d", capture.size(0))
}

func TestWorkbenchFrameFinalizerKeepsQuerySourceThreadAndWindow(t *testing.T) {
	f := &types.WorkbenchFrameResult{
		Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}},
		Target: types.WorkbenchFrameSide{Path: "target.ftrace", Frame: &types.TraceFrameAnchor{ID: 26, TID: 7, StartNS: 48_000_000, EndNS: 50_000_000},
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 40_000_000, EndNS: 50_000_000}, Coverage: "complete"}},
	}
	row := types.ObservationRecord{ID: "target-row", Producer: "trace_query", Predicate: "frame_function_breakdown", Subject: "TID 7",
		Summary: "DisplayList exclusive CPU, before frame", SourceRef: types.ObservationSourceRef{Path: "target.ftrace", QueryTargetPID: 7,
			QueryWindowKnown: true, QueryWindowStartTs: .040, QueryWindowEndTs: .050}}
	otherSource, otherWindow, otherThread := row, row, row
	otherSource.Summary, otherSource.SourceRef.Path = "wrong source", "baseline.ftrace"
	otherWindow.Summary, otherWindow.SourceRef.QueryWindowStartTs = "wrong window", .041
	otherThread.Summary, otherThread.SourceRef.QueryTargetPID = "wrong TID", 91
	report := frameFinalizerMeasurements(f, nil, []types.ObservationRecord{otherSource, otherWindow, otherThread, row, row})
	if strings.Count(report, row.Summary) != 1 || strings.Contains(report, "wrong ") {
		t.Fatalf("frame findings lost query scope or duplicated an observation: %s", report)
	}
}
