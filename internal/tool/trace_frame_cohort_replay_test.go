package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/analysis/tracefinding"
	"github.com/hanchaoqun/codrax/internal/outputdump"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestCommonTraceFrameReportArchiveReplay(t *testing.T) {
	archive := os.Getenv("CODRAX_COMMON_REPORT_REPLAY")
	if archive == "" {
		t.Skip("no external report replay archive")
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Request, Phase string
		Delta, RunningDelta  int64
		Draft                json.RawMessage
		Contains, Absent     []string
		WakeupLines          []int
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("invalid replay corpus: %v", err)
	}
	for _, sample := range cases {
		t.Run(sample.Name, func(t *testing.T) {
			t.Parallel()
			ctx := &types.BusContext{Ctx: t.Context(), RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Language: "zh",
				Mutable: types.NewMutableState(sample.Request), Mode: types.ModeRead, PipelineStage: types.StageExplore, ActiveAgent: types.AgentExplorer}
			selection := PrepareNativeFrameSelection(ctx, sample.Request)
			scope, _ := bindInputTraceFramePair(sample.Request, ctx.RepoRoot)
			if selection != nil {
				scope = selection.Scope
			}
			if scope == nil {
				t.Fatal("original request did not resolve a comparison scope")
			}
			ctx.Mutable.ResetTurnAArtifacts()
			rm := types.RequestModel{RawRequest: sample.Request, Language: "zh", NativeFrameSelection: selection, RuntimeArtifactScopeProfile: scope,
				RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: true}}
			ctx.AnalysisIR = &types.AnalysisIR{RequestModel: rm}
			ctx.Mutable.SetRequestModel(rm)
			result, ok := MeasurePreparedFramePair(ctx)
			if !ok {
				t.Fatalf("native frame measurement did not run: %s", result.Summary)
			}
			ctx.Mutable.AppendDispatchToolResult(result)
			var draft types.AnswerDocumentV2
			if err := json.Unmarshal(sample.Draft, &draft); err != nil || len(draft.Blocks) == 0 {
				t.Fatalf("invalid archived narrative: %v", err)
			}
			snapshot := types.AnswerRuntimeComparisonSnapshot(&draft, ctx)
			surfaces := render.RenderAnswerDocumentSurfaces(snapshot, "zh")
			if surfaces.ComparisonReport == nil || surfaces.ComparisonReport.VerifiedEvidence == nil {
				t.Fatal("comparison evidence did not reach the common report")
			}
			evidence := surfaces.ComparisonReport.VerifiedEvidence
			var found bool
			for _, phase := range evidence.Phases {
				f := phase.Duration
				if f.Metric != sample.Phase {
					continue
				}
				if *f.Delta != sample.Delta || f.Baseline.Observation == "" || f.Current.Observation == "" {
					t.Fatalf("incorrect phase delta or lost observation references: %+v", f)
				}
				for _, state := range phase.States {
					if state.Metric == "thread.running_wall_time" {
						found = *state.Delta == sample.RunningDelta
					}
				}
			}
			if !found {
				t.Fatalf("missing validated running breakdown for %q", sample.Phase)
			}
			for _, relation := range evidence.Relations {
				if relation.CausalStatus != "unresolved" || relation.Evidence == "" {
					t.Fatalf("relation asserted unproven causality or lost source: %+v", relation)
				}
			}
			for _, line := range sample.WakeupLines {
				count := 0
				for _, r := range evidence.Relations {
					if r.Kind == "wakeup_event" && r.Span.LineStart == line {
						count++
					}
				}
				if count != 1 {
					t.Errorf("expected exactly one observation of raw wakeup line %d, got %d", line, count)
				}
			}
			for _, want := range sample.Contains {
				if !strings.Contains(surfaces.Answer, want) {
					t.Errorf("corrected narrative missing %q", want)
				}
			}
			for _, bad := range sample.Absent {
				if strings.Contains(surfaces.Answer, bad) {
					t.Errorf("unreconciled narrative claim %q", bad)
				}
			}
			body, err := outputdump.BuildHTML(sample.Name, surfaces.Answer)
			if err != nil || !strings.Contains(body, "已核验的内部阶段与线程状态") || !strings.Contains(body, sample.Phase) {
				t.Fatalf("HTML did not render the shared phase facts: %v", err)
			}
			out := filepath.Join(filepath.Dir(archive), sample.Name)
			if err := os.MkdirAll(out, 0755); err != nil {
				t.Fatal(err)
			}
			structured, err := json.MarshalIndent(surfaces.ComparisonReport, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(out, "report.html"), []byte(body), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(out, "comparison-report.json"), structured, 0644); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s delta=%d running_delta=%d, %d phase rows, %d source-stamped relations", sample.Phase, sample.Delta, sample.RunningDelta, len(evidence.Phases), len(evidence.Relations))
		})
	}
}

// The archive is exported from actual provider/tool logs. Reacquire the
// native observations because deserialized evidence has no current authority.
func TestTraceFrameCohortArchivedReplay(t *testing.T) {
	path := os.Getenv("CODRAX_TRACE_FRAME_REPLAY")
	if path == "" {
		t.Skip("no external Trace replay archive")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Request string
		Drafts        []struct {
			Line int
			Args json.RawMessage
		}
		Queries []json.RawMessage
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("invalid replay corpus: %v", err)
	}
	for _, sample := range cases {
		t.Run(sample.Name, func(t *testing.T) {
			t.Parallel()
			ctx := &types.BusContext{Ctx: t.Context(), RepoRoot: t.TempDir(), WorkDir: t.TempDir(),
				Mutable: types.NewMutableState(sample.Request), Mode: types.ModeRead, PipelineStage: types.StageExplore, ActiveAgent: types.AgentExplorer}
			selection := PrepareNativeFrameSelection(ctx, sample.Request)
			scope, _ := bindInputTraceFramePair(sample.Request, ctx.RepoRoot)
			if selection != nil {
				if selection.Pair == nil || selection.Status != "reference_only" {
					t.Fatalf("native preflight did not retain the reference: %+v", selection)
				}
				scope = selection.Scope
				t.Logf("analysis=%s native=%s baseline=%s", selection.AnalysisWindow, selection.Pair.Current, selection.Pair.Baseline)
			}
			ctx.Mutable.ResetTurnAArtifacts()
			rm := types.RequestModel{RawRequest: sample.Request, Language: "zh",
				RuntimeArtifactScopeProfile: scope, NativeFrameSelection: selection,
				RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: true},
				ExternalObservationPolicy: &types.ExternalObservationPolicy{CurrentSourceMode: types.ExternalObservationCurrentSourceExclude,
					ExclusionKind: types.ExternalObservationSourceExclusionExplicitUserBoundary, SourceQuotes: []string{sample.Request}}}
			ctx.AnalysisIR = &types.AnalysisIR{RequestModel: rm}
			ctx.Mutable.SetRequestModel(rm)
			result, measured := MeasurePreparedFramePair(ctx)
			if !measured {
				t.Fatalf("native frame measurement did not run: %s", result.Summary)
			}
			body, err := os.ReadFile(result.RawRef)
			if err != nil {
				t.Fatal(err)
			}
			var pack struct {
				FrameEvidence *traceFrameComparisonEvidence `json:"frame_evidence"`
			}
			if err := json.Unmarshal(body, &pack); err != nil || pack.FrameEvidence == nil || pack.FrameEvidence.Window == nil {
				t.Fatalf("missing bound comparison pack: %v, %s", err, result.Summary)
			}
			e := pack.FrameEvidence
			if len(e.States) == 0 || len(e.Phases) == 0 {
				t.Errorf("comparison pack lacks phases or states: %s", result.Summary)
			}
			t.Logf("first tool response: %d phases, %d frame states, %d relation witnesses, %d gaps, %d bytes preview", len(e.Phases), len(e.States), len(e.Relations), len(e.Missing), len(result.Summary))
			ctx.Mutable.AppendDispatchToolResult(result)
			bound := types.BuildRuntimeComparisonCatalog(ctx).FrameWindowObservationIDs()
			if bound[0] == "" || bound[1] == "" {
				t.Fatalf("native frame states not bound: %v\n%s", bound, result.Summary)
			}
			for _, draft := range sample.Drafts {
				decoded, _, err := decodeEmitInvestigationCompleteParamsStrict(ctx, "emit_investigation_complete", draft.Args, (&EmitInvestigationComplete{}).Parameters())
				if err != nil {
					t.Errorf("original line %d failed decoding: %v", draft.Line, err)
					continue
				}
				handoff, err := completionNativeFactHandoffSelection(ctx, decoded.NativeFactHandoff, decoded.Reason)
				if err != nil || handoff == nil || len(handoff.RuntimeMeasurements) < 2 {
					t.Errorf("original line %d failed direct handoff: %v", draft.Line, err)
					continue
				}
				if decoded.NativeFactHandoff != nil && len(handoff.InterpretationUnits) != len(decoded.NativeFactHandoff.InterpretationUnits) {
					t.Errorf("line %d lost interpretation", draft.Line)
				}
				t.Logf("original line %d: %d bound measurements; interpretation preserved", draft.Line, len(handoff.RuntimeMeasurements))
			}
			for _, q := range sample.Queries {
				result, err := (&TraceQuery{}).Execute(ctx, q)
				if err != nil || !result.Success {
					t.Fatalf("original causal query failed: %v %s", err, result.Summary)
				}
				ctx.Mutable.AppendDispatchToolResult(result)
				input := types.ObservationLedgerInputFromBusContext(ctx, 0)
				ledger := types.CompileObservationLedger(input)
				contract, err := tracefinding.CompileCandidateContract(ledger, types.CompileTraceCausalProjectionSet(ledger), tracefinding.BuildSeatFrameCausalityAuthority(input))
				if err != nil || len(contract.Candidates) == 0 {
					t.Fatalf("causal replay produced no candidates: %v", err)
				}
				for _, candidate := range contract.Candidates {
					if candidate.Decision.CausalQualifier == types.TraceCausalQualifierProven {
						t.Errorf("rank-only replay certified frame causality: %s", candidate.Decision.SubjectName)
					}
				}
				t.Logf("original causal query: %d candidates, no proven frame causes", len(contract.Candidates))
			}
		})
	}
}
