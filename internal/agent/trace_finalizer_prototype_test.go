package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/analysis/tracefinding"
	"github.com/hanchaoqun/codrax/internal/config"
	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/loginput"
	"github.com/hanchaoqun/codrax/internal/outputdump"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The probe is opt-in because it runs the configured live model on saved Trace evidence.
func TestSingleFrameTraceFinalizerPrototypeAB(t *testing.T) {
	outDir := os.Getenv("CODRAX_TRACE_PROTOTYPE_OUT")
	if outDir == "" {
		t.Skip("set CODRAX_TRACE_PROTOTYPE_OUT to run the live paired experiment")
	}
	providers, err := config.LoadProviders(os.Getenv("CODRAX_TRACE_PROTOTYPE_PROVIDERS"))
	if err != nil {
		t.Fatal(err)
	}
	provider := config.ResolveProvider(providers, "finalizer")
	inner, err := llm.NewFromConfig(provider)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		t.Fatal(err)
	}
	logger, err := logging.NewFromFlags(filepath.Join(outDir, "logs"), "debug", false)
	if err != nil {
		t.Fatal(err)
	}
	logging.SetDefault(logger)
	t.Cleanup(func() { logging.SetDefault(nil); logger.Close() })

	skills := skill.NewRegistry()
	skill.RegisterDefaults(skills)
	sk, err := skills.Get("answer-document-skill")
	if err != nil {
		t.Fatal(err)
	}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})

	work := t.TempDir()
	frozen, frozenSHA, records := freezeTraceFinalizerPrototype(t, os.Getenv("CODRAX_TRACE_PROTOTYPE_LOG"), os.Getenv("CODRAX_TRACE_PROTOTYPE_FRAME"), work)
	dispatch := frozen.Mutable.DispatchToolResults()
	supplement := frozen.Mutable.SystemTraceSupplementMeta()
	supplementResults := frozen.Mutable.SystemTraceSupplementResults()
	var runs []traceFinalizerPrototypeRun
	for _, arm := range []string{"prototype", "baseline"} {
		copy := *frozen
		ac := &copy
		ac.Mutable = frozen.Mutable.ForkForExploreDispatch()
		for _, result := range dispatch {
			ac.Mutable.AppendDispatchToolResult(result)
		}
		if supplement != nil {
			ac.Mutable.SetSystemTraceSupplement(*supplement, supplementResults)
		}
		digest := tracePrototypeEvidenceSHA(ac)
		if digest != frozenSHA {
			t.Fatal("finalizer branch did not retain the frozen Explorer evidence")
		}
		t.Logf("starting %s model=%s evidence=%s observations=%d", arm, inner.ModelID(), digest, records)
		standard := arm == "baseline" && os.Getenv("CODRAX_TRACE_PROTOTYPE_BASELINE") == "standard"
		adapter := &traceFinalizerPrototypeAdapter{Adapter: inner, ac: ac, skill: sk, groupedEvidence: arm == "prototype", standard: standard}
		agent := NewFinalizerAgent(&Dependencies{LLM: adapter, Tools: registry, MaxIterations: 6,
			AgentSettings: types.ResolvedAgentSettings(types.AgentSettings{})})
		started := time.Now()
		adapter.started = started
		var firstRequest func() ([]llm.Message, []llm.ToolSchema, error)
		if !standard {
			firstRequest = adapter.directRequest
		}
		out, runErr := agent.(*BaseAgent).execute(ac, sk, firstRequest)
		run := traceFinalizerPrototypeRun{Arm: arm, Model: inner.ModelID(), EvidenceSHA256: digest,
			Rounds: adapter.rounds, RequestPreparationSeconds: adapter.preparation.Seconds(), FinalizerSeconds: time.Since(started).Seconds(),
			GroupedBusinessEvidence: adapter.groupedBusinessEvidence}
		if runErr != nil {
			run.Error = runErr.Error()
		}
		answer := ac.Mutable.AnswerDocumentV2()
		root := ac.Mutable.TraceRootCauseReport()
		run.Accepted = answer != nil && out != nil && out.FinalAnswer != ""
		if run.Accepted {
			dest := filepath.Join(outDir, arm)
			run.Report = outputdump.WriteResult(outputdump.Args{Dir: dest, Max: 5, Language: ac.Language,
				Request: ac.Mutable.TurnAArtifacts().UserQuestion, Answer: out.FinalAnswer, AnswerSurfaces: ac.Mutable.AnswerRenderedSurfaces(),
				HasTrace: true, RequireRootCauseJSON: true, RootCauseReport: root})
			run.ReportReadySeconds = time.Since(started).Seconds()
			saveTracePrototypeJSON(t, filepath.Join(outDir, arm+"-document.json"), answer)
		}
		runs = append(runs, run)
		saveTracePrototypeJSON(t, filepath.Join(outDir, "ab.json"), runs)
		t.Logf("%s accepted=%t finalizer=%.3fs calls=%d error=%s", arm, run.Accepted, run.FinalizerSeconds, len(run.Rounds), run.Error)
	}
	for _, run := range runs {
		if !run.Accepted || run.Report.HTMLPath == "" || run.Report.RootCauseJSONPath == "" {
			t.Errorf("%s did not produce an accepted Trace report", run.Arm)
		}
	}
}

type traceFinalizerPrototypeRun struct {
	Arm                       string
	Model                     string
	EvidenceSHA256            string
	Rounds                    []traceFinalizerPrototypeRound
	RequestPreparationSeconds float64
	FinalizerSeconds          float64
	ReportReadySeconds        float64
	GroupedBusinessEvidence   bool
	Accepted                  bool
	Error                     string
	Report                    outputdump.Result
}

type traceFinalizerPrototypeRound struct {
	Compact         bool
	Repair          bool
	RequestBytes    int
	ProviderSeconds float64
	Usage           llm.TokenUsage
	StopReason      string
	Error           string
}

func saveTracePrototypeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func matchesArchivedBusinessSpan(archived, fresh types.TraceBusinessSpanReplayLocator) bool {
	// Older hand-authored fixtures provide only explicit thread and window.
	if archived.SourceVersion == "" && archived.QueryDigest == "" && archived.StartLine == 0 && archived.EndLine == 0 {
		return archived.TID == fresh.TID && archived.Start == fresh.Start && archived.End == fresh.End
	}
	fresh.Old = archived.Old
	return archived == fresh
}

func TestFrameBudgetBusinessReplay(t *testing.T) {
	archived := types.TraceBusinessSpanReplayLocator{Old: "first", TID: 31, Start: 1, End: 2, StartLine: 10, EndLine: 19, SourceVersion: "source", QueryDigest: "query"}
	fresh := archived
	fresh.Old = "second"
	if !matchesArchivedBusinessSpan(archived, fresh) {
		t.Fatal("new token must bind to the same published instance")
	}
	for _, change := range []func(*types.TraceBusinessSpanReplayLocator){
		func(l *types.TraceBusinessSpanReplayLocator) { l.StartLine++ },
		func(l *types.TraceBusinessSpanReplayLocator) { l.QueryDigest = "other" },
		func(l *types.TraceBusinessSpanReplayLocator) { l.SourceVersion = "new generation" },
		func(l *types.TraceBusinessSpanReplayLocator) { l.TID++ },
		func(l *types.TraceBusinessSpanReplayLocator) { l.End++ },
	} {
		other := fresh
		change(&other)
		if matchesArchivedBusinessSpan(archived, other) {
			t.Fatal(other)
		}
	}
}

// Reconstruct typed evidence using the recorded Analyzer/Explorer tool calls.
// Both arms use the same saved accepted closure, Trace bytes and supplements.
func freezeTraceFinalizerPrototype(t *testing.T, logPath, inputPath, work string) (*types.AgentContext, string, int) {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	var request struct {
		Question, Trace, Facts string
		QueryCount             int
		RejectedQueries        []int
		Publications           []struct {
			Old, Suffix string
			Query       int
		}
		BusinessRefs []types.TraceBusinessSpanReplayLocator
	}
	if err := json.Unmarshal(input, &request); err != nil {
		t.Fatal(err)
	}
	var analyzer, explorer json.RawMessage
	var args []json.RawMessage
	var notes []string
	lines := strings.Split(string(data), "\n")
	selected := make(map[string]types.TraceBusinessSpanReplayLocator)
	for i, line := range lines {
		if _, raw, ok := strings.Cut(line, "[diag explorer] phase=business_span_locator data="); ok {
			var locator types.TraceBusinessSpanReplayLocator
			if json.Unmarshal([]byte(raw), &locator) != nil || locator.Old == "" || locator.SourceVersion == "" || locator.QueryDigest == "" {
				t.Fatal("missing native business locator coordinates")
			}
			if prior, ok := selected[locator.Old]; ok && prior != locator {
				t.Fatal("conflicting archived business locators")
			}
			selected[locator.Old] = locator
			continue
		}
		if strings.Contains(line, "[diag explorer]") && strings.Contains(line, "ASSISTANT content:") {
			for j := i + 1; j < len(lines) && strings.TrimSpace(lines[j]) != "---"; j++ {
				if strings.TrimSpace(lines[j]) != "" {
					notes = append(notes, strings.TrimSpace(lines[j]))
				}
			}
		}
		if !strings.Contains(line, "phase=toolcall") {
			continue
		}
		_, raw, ok := strings.Cut(line, " params=")
		if !ok {
			continue
		}
		wire := json.RawMessage(strings.TrimSpace(raw))
		switch {
		case strings.Contains(line, "[diag analyzer]") && strings.Contains(line, "tool=emit_analysis params="):
			analyzer = wire
		case strings.Contains(line, "[diag explorer]") && strings.Contains(line, "tool=trace_query params="):
			args = append(args, wire)
		case strings.Contains(line, "[diag explorer]") && strings.Contains(line, "tool=emit_investigation_complete params="):
			explorer = wire
		}
	}
	queryCount := request.QueryCount
	for _, locator := range request.BusinessRefs {
		if locator.Old == "" {
			t.Fatal("empty archived business token")
		}
		if _, captured := selected[locator.Old]; !captured {
			selected[locator.Old] = locator
		}
	}
	if queryCount == 0 {
		queryCount = 9
	}
	if len(args) != queryCount || !json.Valid(analyzer) || !json.Valid(explorer) {
		t.Fatalf("fixture missing, queries=%d", len(args))
	}
	mat, err := traceinput.Prepare(context.Background(), traceinput.Options{InputPath: request.Trace, RuntimeAnchor: work, PreviewBytes: 2 << 20})
	if err != nil {
		t.Fatal(err)
	}
	rawFacts, err := os.ReadFile(request.Facts)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := loginput.Prepare(context.Background(), []loginput.Input{{Name: request.Facts, Data: rawFacts}}, loginput.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mu := types.NewMutableState(request.Question)
	bus := &types.BusContext{Mutable: mu, WorkDir: work, RepoRoot: work, Language: "zh", ActiveAgent: types.AgentAnalyzer, PipelineStage: types.StageAnalyze, AttachedHitrace: mat.Preview(), AttachedHitraceSource: request.Trace, AttachedTraceMaterial: mat, AttachedLogCatalog: catalog, AttachedLog: string(rawFacts)}
	a, err := (&tool.EmitAnalysis{}).Execute(bus, analyzer)
	if err != nil || !a.Success {
		t.Fatalf("analysis: %v %s", err, a.Summary)
	}
	bus.AnalysisIR, err = buildAnalysisIR(ctxbuilder.BuildAgentContext(bus, types.AgentAnalyzer, types.StageAnalyze))
	if err != nil {
		t.Fatal(err)
	}
	bus.ActiveAgent, bus.PipelineStage = types.AgentExplorer, types.StageExplore
	var results []types.ToolResult
	var freshDraw, prefix string
	business := make(map[string]string)
	publications := make(map[string]string)
	for i, raw := range args {
		if request.QueryCount == 0 && i == 8 && freshDraw != "" {
			raw = bytes.ReplaceAll(raw, []byte("business-span:58e4f691ed141e8a7af0ae7b7c5f1e213d540729c86415a2"), []byte(freshDraw))
		}
		for _, locator := range selected {
			if !bytes.Contains(raw, []byte(locator.Old)) {
				continue
			}
			if business[locator.Old] == "" {
				t.Fatalf("query %d: archived business span was not republished", i+1)
			}
			raw = bytes.ReplaceAll(raw, []byte(locator.Old), []byte(business[locator.Old]))
		}
		q, err := (&tool.TraceQuery{}).Execute(bus, raw)
		if err != nil || q.Success == slices.Contains(request.RejectedQueries, i+1) {
			t.Fatalf("query %d: %v %s", i+1, err, q.Summary)
		}
		results = append(results, q)
		mu.AppendDispatchToolResult(q)
		for _, r := range q.TraceBusinessSpanRefs {
			d := r.Data()
			for _, locator := range selected {
				if !matchesArchivedBusinessSpan(locator, r.ReplayLocator()) {
					continue
				}
				if prior := business[locator.Old]; prior != "" && prior != r.Token() {
					t.Fatalf("query %d: ambiguous republished business span", i+1)
				}
				business[locator.Old] = r.Token()
			}
			if d.TID == 59899 && d.StartTs == 10976.474322 && d.EndTs == 10976.548627 {
				freshDraw = r.Token()
			}
		}
		for _, locator := range request.Publications {
			if locator.Query != i+1 {
				continue
			}
			for _, row := range q.Observations {
				if strings.HasSuffix(row.ID, locator.Suffix) {
					value, _, _ := strings.Cut(row.ID, "#")
					if previous := publications[locator.Old]; previous != "" && previous != value {
						t.Fatalf("query %d: ambiguous publication locator", i+1)
					}
					publications[locator.Old] = value
				}
			}
		}
		if i == 0 {
			for _, x := range q.Observations {
				if strings.HasSuffix(x.ID, "#thread_timeline_observation") {
					prefix, _, _ = strings.Cut(x.ID, "#")
					break
				}
			}
		}
		t.Logf("freeze query=%d observations=%d result_refs=%d", i+1, len(q.Observations), len(q.TraceBusinessSpanRefs))
	}
	if request.QueryCount == 0 {
		if prefix == "" || freshDraw == "" {
			t.Fatalf("cannot reconstruct native references prefix=%q draw=%v", prefix, freshDraw != "")
		}
		const oldPrefix = "trace_query:publication-3429ca5437242b315baf3bd44ea1dfd76767ddd3f038585b1feaa956248946c3"
		publications[oldPrefix] = prefix
	}
	for _, locator := range request.Publications {
		if publications[locator.Old] == "" {
			t.Fatalf("query %d: archive publication locator was not republished: %s", locator.Query, locator.Suffix)
		}
	}
	for old, current := range publications {
		explorer = bytes.ReplaceAll(explorer, []byte(old), []byte(current))
	}
	for old := range selected {
		if !bytes.Contains(explorer, []byte(old)) {
			continue
		}
		if business[old] == "" {
			t.Fatal("completion business span was not republished")
		}
		explorer = bytes.ReplaceAll(explorer, []byte(old), []byte(business[old]))
	}
	c, err := (&tool.EmitInvestigationComplete{}).Execute(bus, explorer)
	if err != nil || !c.Success || !mu.IsInvestigationComplete() {
		t.Fatalf("explore completion: %v %s", err, c.Summary)
	}
	results = append(results, c)
	mu.SetTurnAArtifacts(types.TurnAArtifacts{UserQuestion: request.Question, InvestigationNotes: notes, ToolResults: results})
	bus.ToolResults = results
	outcome := tool.RunTraceQuerySystemSupplement(bus)
	t.Logf("frozen supplement: executed=%v skip=%q", outcome.Executed, outcome.SkipReason)
	bus.ActiveAgent, bus.PipelineStage = types.AgentFinalizer, types.StageFinalize
	ac := ctxbuilder.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize)
	ir := types.ObservationLedgerInputFromAgentContext(ac, 64)
	ledger := types.CompileObservationLedger(ir)
	return ac, tracePrototypeEvidenceSHA(ac), len(ledger.Records)
}

func tracePrototypeEvidenceSHA(ac *types.AgentContext) string {
	ir := types.ObservationLedgerInputFromAgentContext(ac, 64)
	digest, _ := json.Marshal([]any{ir.ToolResults, ir.SystemTraceSupplementResults, ac.Mutable.AcceptedInvestigationNativeFactHandoff(), ac.Mutable.StableInvestigationAggregateFacts()})
	return fmt.Sprintf("%x", sha256.Sum256(digest))
}

type traceFinalizerPrototypeAdapter struct {
	llm.Adapter
	ac                      *types.AgentContext
	skill                   *skill.Config
	rounds                  []traceFinalizerPrototypeRound
	started                 time.Time
	preparation             time.Duration
	directSelections        *tracePrototypeSelections
	groupedEvidence         bool
	groupedBusinessEvidence bool
	standard                bool
}

func (a *traceFinalizerPrototypeAdapter) Chat(ctx context.Context, messages []llm.Message, tools []llm.ToolSchema, opts llm.ChatOptions) (llm.Response, error) {
	return a.ChatWithRequestBudget(ctx, messages, tools, opts, 0)
}

func (a *traceFinalizerPrototypeAdapter) ChatWithRequestBudget(ctx context.Context, messages []llm.Message, tools []llm.ToolSchema, opts llm.ChatOptions, budget time.Duration) (llm.Response, error) {
	first := len(a.rounds) == 0
	var selections tracePrototypeSelections
	if first && !a.standard {
		var err error
		if a.directSelections != nil {
			selections = *a.directSelections
			tools = append([]llm.ToolSchema(nil), tools...)
			tools[0].Name = tracePrototypeTool
		} else {
			messages, tools, selections, err = a.firstRequest(messages, tools)
		}
		if err != nil {
			return llm.Response{}, err
		}
	}
	start := time.Now()
	if first {
		a.preparation = start.Sub(a.started)
	}
	resp, err := llm.ChatWithRequestBudget(ctx, a.Adapter, messages, tools, opts, budget)
	round := traceFinalizerPrototypeRound{Compact: first && !a.standard, Repair: !first && a.ac.Mutable.AnswerDocumentV2() == nil,
		RequestBytes: llm.EstimateRequestBytes(messages, tools), ProviderSeconds: time.Since(start).Seconds(), Usage: resp.Usage, StopReason: resp.StopReason}
	if err == nil && first && !a.standard && !resp.OutputTruncated() {
		err = expandTracePrototypeAnswer(&resp, selections)
	}
	if err != nil {
		round.Error = err.Error()
	}
	a.rounds = append(a.rounds, round)
	return resp, err
}

const tracePrototypeTool = "emit_single_frame_diagnosis"

const tracePrototypeSchema = `{
  "type":"object", "additionalProperties":false,
  "required":["conclusion","mechanism","impact","alternatives","uncertainty","caliber","causes"],
  "properties":{
    "conclusion":{"type":"string"},
    "mechanism":{"type":"string"},
    "impact":{"type":"string"},
    "alternatives":{"type":"string"},
    "uncertainty":{"type":"string"},
    "caliber":{"type":"string","enum":["no_causal_conclusion","bounded_window_candidate","typed_chain_cause","typed_frame_cause"]},
    "causes":{"type":"array","items":{"type":"string"},"description":"Ordered IDs from the candidate roster. Include the complete evidence-supported ordering; leave empty if unresolved."}
  }
}`

type tracePrototypeWorkBinding struct {
	BlockID       string `json:"block_id"`
	ObservationID string `json:"observation_id"`
	Conclusion    string `json:"conclusion"`
}

type tracePrototypeSelections struct {
	causes       map[string]string
	work         map[string]tracePrototypeWorkBinding
	relationPath bool
}

// Assemble the same small contract from frozen typed inputs without building
// the generic prompt or the generic answer-document schema.
func (a *traceFinalizerPrototypeAdapter) directRequest() ([]llm.Message, []llm.ToolSchema, error) {
	ac := a.ac
	var evidence strings.Builder
	if saved, ok := ac.AttachedLogCatalog.PreparedFrameFact(); ok {
		fmt.Fprintf(&evidence, "## Attached Runtime Log\nSaved frame preanalysis (%s). Verify its conclusions against the Trace and keep its measured values at their original scope.\n\n%s\n", saved.RecordRef, saved.Text)
	}
	if ac.TraceRootCauseBoard != "" {
		fmt.Fprintf(&evidence, "\n## %s\n%s\n", ctxbuilder.SectionTraceRootCauseBoard, ac.TraceRootCauseBoard)
	}
	if ac.TraceWaitEvidence != "" {
		fmt.Fprintf(&evidence, "\n## %s\n%s\n", ctxbuilder.SectionTraceWaitEvidence, ac.TraceWaitEvidence)
	}
	if len(ac.RelevantFacts) > 0 {
		fmt.Fprintf(&evidence, "\n## Known Facts\nEvidence previews retain their original scope and are not independent causal authority.\n%s\n", strings.Join(ac.RelevantFacts, "\n"))
	}
	evidence.WriteString("\n")
	evidence.WriteString(renderAnswerDocTraceDecisionHandoff(ac))
	evidence.WriteString("\n")
	evidence.WriteString(renderAnswerDocTargetWaitOccurrenceAuthority(ac))
	if a.groupedEvidence {
		account, err := renderPrototypeFrameBusinessAccount(ac)
		if err != nil {
			return nil, nil, err
		}
		a.groupedBusinessEvidence = account != ""
		evidence.WriteString(account)
	}

	work := types.BuildRuntimeWorkRelationContract(
		types.ObservationLedgerInputFromAgentContext(ac, types.ObservationPromptRecordLimit),
		types.RuntimeWorkRelationRequested(ac.AnalysisIR.RequestModel),
	)
	var bindings []tracePrototypeWorkBinding
	if work.Active() {
		for _, row := range work.Rows {
			for _, conclusion := range row.AllowedConclusions {
				if conclusion.IsValid() {
					bindings = append(bindings, tracePrototypeWorkBinding{"diagnosis", row.ObservationID, string(conclusion)})
				}
			}
		}
	}
	messages, tools, selections, err := a.firstRequestWithBindings([]llm.Message{{Role: "user", Content: evidence.String()}}, bindings)
	if err != nil {
		return nil, nil, err
	}
	// BaseAgent executes the expanded native call. The adapter uses the
	// prototype tool name only on the wire, matching the comparison arm.
	tools[0].Name = "emit_answer_document"
	a.directSelections = &selections
	return messages, tools, nil
}

func renderPrototypeFrameBusinessAccount(ac *types.AgentContext) (string, error) {
	saved, ok := ac.AttachedLogCatalog.PreparedFrameFact()
	if !ok {
		return "", fmt.Errorf("paired experiment requires the saved frame record")
	}
	var frame struct {
		Metrics struct {
			Function string `json:"function_name"`
		} `json:"frame_metrics"`
	}
	if err := json.Unmarshal([]byte(saved.Text), &frame); err != nil {
		return "", err
	}
	pid, start, end, ok := types.KnownSingleFrameTraceTarget(&ac.AnalysisIR.RequestModel)
	if !ok || frame.Metrics.Function == "" {
		return "", fmt.Errorf("paired experiment requires a single typed frame target and a saved business marker")
	}
	return renderFrameBusinessMeasurements(answerDocObservationLedger(ac), pid, start, end, frame.Metrics.Function), nil
}

func (a *traceFinalizerPrototypeAdapter) firstRequest(original []llm.Message, originalTools []llm.ToolSchema) ([]llm.Message, []llm.ToolSchema, tracePrototypeSelections, error) {
	var bindings []tracePrototypeWorkBinding
	for _, originalTool := range originalTools {
		if originalTool.Name != "emit_answer_document" {
			continue
		}
		var originalSchema struct {
			Properties struct {
				Work struct {
					OneOf []struct {
						Properties map[string]struct{ Const string }
					}
				} `json:"runtime_work_binding"`
			}
		}
		if err := json.Unmarshal(originalTool.Parameters, &originalSchema); err != nil {
			return nil, nil, tracePrototypeSelections{}, err
		}
		if len(originalSchema.Properties.Work.OneOf) == 0 {
			continue
		}
		for _, choice := range originalSchema.Properties.Work.OneOf {
			bindings = append(bindings, tracePrototypeWorkBinding{"diagnosis", choice.Properties["observation_id"].Const, choice.Properties["conclusion"].Const})
		}
	}
	return a.firstRequestWithBindings(original, bindings)
}

func (a *traceFinalizerPrototypeAdapter) firstRequestWithBindings(original []llm.Message, bindings []tracePrototypeWorkBinding) ([]llm.Message, []llm.ToolSchema, tracePrototypeSelections, error) {
	contract := a.ac.Mutable.TraceFindingContract()
	if contract == nil || contract.MultiArtifact() {
		return nil, nil, tracePrototypeSelections{}, fmt.Errorf("prototype requires one Trace finding contract")
	}
	teaching := a.skill.AnswerDocumentTraceDraftTeaching()
	system := teaching.Goal + "\n" + strings.Join(teaching.Workflow[1:3], "\n") + "\n" +
		"Return one emit_single_frame_diagnosis call and no parallel prose. Write in the request's language. " +
		"Answer all five requested topics with focused prose. Reconcile the saved measurements and saved causal claims with the typed Trace measurements. Explicitly distinguish their respective values and scopes when they differ, including elapsed and running time when both are measured for the main work span. " +
		"Keep decisive durations with their measurement scope and unit. In your prose name the evidence-bearing thread, operation, or query. Leave absolute timestamps, paths, line numbers and evidence index locators to the runtime. Never turn a source locator into a time coordinate. " +
		"Choose causal strength explicitly and keep candidate ordering grounded in the supplied roster. " +
		"The runtime renders the validated causal projection, native measurement tables and evidence references. Do not emit diagrams, tables or appendices."
	relationPath := false
	if dimensions := a.ac.AnalysisIR.RequestModel.RequestedAnswerDimensions; dimensions != nil {
		for _, dimension := range requestedDimensionsToCover(dimensions.Dimensions) {
			if dimension.Role == types.RequestedAnswerDimensionRelationPath {
				relationPath = true
				break
			}
		}
	}
	if relationPath {
		system += " The mechanism field must describe the observed path in order, with the exact subject, direction and evidence for each decisive connection. Mark any unproven hop explicitly."
	}
	var body strings.Builder
	body.WriteString(a.ac.Mutable.TurnAArtifacts().UserQuestion)
	for _, message := range original {
		if message.Role != "user" {
			continue
		}
		var heading string
		var keep bool
		for _, line := range strings.Split(message.Content, "\n") {
			if strings.HasPrefix(line, "## ") {
				heading = strings.TrimPrefix(line, "## ")
				switch heading {
				case "Attached Runtime Log", "Known Facts", "Runtime Trace Root-Cause Board (authoritative order)", "Runtime Trace Kernel Wait Call-Site & Wakeup Evidence",
					"Trace Decision Inputs (Model Owns The Conclusion)", "目标线程的调度器标记等待清单", "Target-thread business measurement":
					keep = true
					body.WriteString("\n\n")
				default:
					keep = false
				}
			}
			if keep {
				body.WriteString(line)
				body.WriteByte('\n')
			}
		}
	}
	selectable := tracefinding.SelectableRootCauseCandidates(contract)
	groups, _, err := traceRootCauseRosterGroups(selectable, contract)
	if err != nil {
		return nil, nil, tracePrototypeSelections{}, err
	}
	aliases := make(map[string]string, len(selectable))
	replacements := make([]string, 0, 2*len(selectable))
	for i, c := range selectable {
		id := fmt.Sprintf("r%d", i+1)
		aliases[id] = c.Decision.CandidateID
		replacements = append(replacements, c.Decision.CandidateID, id)
	}
	body.WriteString("\n\n")
	body.WriteString(renderTraceRootCauseRosters("Root-cause selection roster (choose short candidate IDs):\n", groups, false, false))
	schema := llm.ToolSchema{Name: tracePrototypeTool, Description: "Submit evidence-grounded single-frame diagnosis; runtime constructs the structured report.", Parameters: json.RawMessage(tracePrototypeSchema)}
	work := make(map[string]tracePrototypeWorkBinding)
	if len(bindings) > 0 {
		var compactSchema struct {
			Type                 string         `json:"type"`
			AdditionalProperties bool           `json:"additionalProperties"`
			Required             []string       `json:"required"`
			Properties           map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(schema.Parameters, &compactSchema); err != nil {
			return nil, nil, tracePrototypeSelections{}, err
		}
		var ids []string
		body.WriteString("\n\nRequired runtime work selection. Select one authorized observation/conclusion pair using work_choice.\n")
		for i, binding := range bindings {
			id := fmt.Sprintf("w%d", i+1)
			work[id] = binding
			ids = append(ids, id)
			fmt.Fprintf(&body, "%s: %s %s\n", id, binding.ObservationID, binding.Conclusion)
		}
		compactSchema.Required = append(compactSchema.Required, "work_choice")
		compactSchema.Properties["work_choice"] = map[string]any{"type": "string", "enum": ids}
		schema.Parameters, err = json.Marshal(compactSchema)
		if err != nil {
			return nil, nil, tracePrototypeSelections{}, err
		}
	}
	return []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: strings.NewReplacer(replacements...).Replace(body.String())}}, []llm.ToolSchema{schema}, tracePrototypeSelections{causes: aliases, work: work, relationPath: relationPath}, nil
}

func expandTracePrototypeAnswer(resp *llm.Response, selections tracePrototypeSelections) error {
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != tracePrototypeTool {
		return fmt.Errorf("expected one %s call", tracePrototypeTool)
	}
	call := &resp.ToolCalls[0]
	var draft struct {
		Conclusion, Mechanism, Impact, Alternatives, Uncertainty string
		Caliber                                                  types.TraceCausalClaimCaliber
		Causes                                                   []string
		WorkChoice                                               string `json:"work_choice"`
	}
	dec := json.NewDecoder(bytes.NewReader(call.Params))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&draft); err != nil {
		return err
	}
	for _, txt := range []string{draft.Conclusion, draft.Mechanism, draft.Impact, draft.Alternatives, draft.Uncertainty} {
		if strings.TrimSpace(txt) == "" {
			return fmt.Errorf("all five diagnosis fields are required")
		}
	}
	if !draft.Caliber.IsValid() || draft.Causes == nil {
		return fmt.Errorf("causal caliber and cause selection are required")
	}
	type selected struct {
		CandidateID string `json:"candidate_id"`
	}
	causes := make([]selected, 0, len(draft.Causes))
	for _, id := range draft.Causes {
		canonical, ok := selections.causes[id]
		if !ok {
			return fmt.Errorf("unknown cause selection %q", id)
		}
		causes = append(causes, selected{canonical})
	}
	observation := string(types.FacetObservedArtifactFact)
	claimUses := []types.RenderedClaimUse{{FacetID: observation, ClaimForm: types.ClaimExternalObservation}}
	mechanismFacets := []string{observation}
	if selections.relationPath {
		mechanismFacets = append(mechanismFacets, string(types.RequestedAnswerDimensionRelationPath))
	}
	blocks := []types.AnswerBlock{
		{ID: "diagnosis", Kind: types.BlockSummary, SurfaceRole: types.SurfacePrincipal,
			Text: "### 主要问题\n" + draft.Conclusion, TraceCausalClaimCaliber: draft.Caliber,
			FacetIDs: []string{observation}, ClaimUses: claimUses},
		{ID: "mechanism", Kind: types.BlockSection, Title: "具体机制及证据", SurfaceRole: types.SurfacePrincipal,
			Text:     draft.Mechanism + "\n\n### 可量化的关键路径影响\n" + draft.Impact + "\n\n### 竞争解释\n" + draft.Alternatives,
			FacetIDs: mechanismFacets, ClaimUses: claimUses},
		{ID: "uncertainty", Kind: types.BlockCaveat, Title: "未确认项", Text: draft.Uncertainty, FacetIDs: []string{"uncertainty_boundary"}},
	}
	wire := map[string]any{"blocks": blocks, "trace_root_causes": map[string]any{"schema_version": types.TraceRootCauseReportSchemaVersion, "root_causes": causes}}
	if len(selections.work) > 0 || draft.WorkChoice != "" {
		binding, ok := selections.work[draft.WorkChoice]
		if !ok {
			return fmt.Errorf("unknown work selection %q", draft.WorkChoice)
		}
		wire["runtime_work_binding"] = binding
	}
	params, err := json.Marshal(wire)
	if err != nil {
		return err
	}
	call.Name = "emit_answer_document"
	call.Params = params
	return nil
}
