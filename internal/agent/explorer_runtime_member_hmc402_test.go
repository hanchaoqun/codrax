package agent

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The IO inquiry asked for one row per group as a comparison axis. Inspecting
// those same rows did not discharge the separate member-set obligation.
func TestHMC402RuntimeMemberHandoffRepair(t *testing.T) {
	for _, tc := range []string{"io_groups", "cpu_distribution", "different_window", "scoped_thread"} {
		t.Run(tc, func(t *testing.T) {
			var ctx *types.AgentContext
			if tc == "cpu_distribution" {
				ctx, _ = measurementMemberPublicContext(t)
			} else {
				ctx = queryMembersHMC402(t, tc)
			}
			ctx.AgentName, ctx.Stage = types.AgentExplorer, types.StageExplore
			emit := &tool.EmitInvestigationComplete{}
			schema := (&explorerEvaluator{}).FilterToolSchemas(ctx, []llm.ToolSchema{{Name: emit.Name(), Description: emit.Description(), Parameters: emit.Parameters()}})[0]
			var fields struct {
				Properties map[string]struct {
					Description string
					Items       struct {
						Enum []types.AnswerRuntimeMeasurementReceipt
					}
				}
			}
			if err := json.Unmarshal(schema.Parameters, &fields); err != nil {
				t.Fatal(err)
			}
			const key = "runtime_measurement_member_sets"
			choices := fields.Properties[key].Items.Enum
			t.Logf("current member candidates: %+v", choices)
			p := map[string]any{"confidence": "high", "reason": "Measurement review complete", "result_kind": "resolved"}
			offered := tc == "io_groups" || tc == "cpu_distribution"
			if offered {
				if len(choices) != 1 {
					t.Fatalf("expected the complete query population, got %+v", choices)
				}
				if !strings.Contains(fields.Properties[key].Description, "native_fact_handoff.runtime_measurements") {
					t.Fatal("schema does not distinguish roster selection from inspection")
				}
				p["native_fact_handoff"] = map[string]any{"runtime_measurements": choices, "interpretation_role": "independent_analysis", "interpretation": ""}
			}
			submit := func() types.ToolResult {
				data, _ := json.Marshal(p)
				if err := toolparam.Validate(data, schema.Parameters); err != nil {
					t.Fatal(err)
				}
				r, err := emit.Execute(types.ToolBusContext(ctx, types.AgentExplorer), data)
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			r := submit()
			repairs := ctx.Mutable.EvidenceClosure().ActiveRepairs()
			if !r.Success || r.Repair == nil || r.Repair.Code != "principal_member_set_handoff" || len(repairs) != 1 || ctx.Mutable.IsInvestigationComplete() || len(ctx.Mutable.InvestigationMeasurementMemberSets()) != 0 {
				t.Fatalf("expected unfulfilled member obligation: %s", r.Summary)
			}
			surfaces := []string{r.Summary, r.Repair.Hint, repairs[0].Rationale, strings.Join(r.Repair.Fields, " ")}
			for _, s := range surfaces {
				if strings.Contains(s, key) != offered || !strings.Contains(s, "aggregate_facts") {
					t.Errorf("repair contradicts available choices: %s", s)
				}
			}
			if !offered {
				if _, visible := fields.Properties[key]; visible {
					t.Fatal("a narrower query cannot supply all members")
				}
				return
			}
			encoded, _ := json.Marshal(choices[0])
			if strings.Contains(repairs[0].Rationale, choices[0].ObservationID) {
				t.Fatal("queued guidance carried a request-specific address")
			}
			if !strings.Contains(r.Summary, string(encoded)) || !strings.Contains(r.Summary, "native_fact_handoff.runtime_measurements") {
				t.Errorf("no exact top-level alternative to display: %s", r.Summary)
			}
			p[key] = choices
			if accepted := submit(); !accepted.Success || !ctx.Mutable.IsInvestigationComplete() || len(ctx.Mutable.InvestigationMeasurementMemberSets()) != 1 {
				t.Fatalf("offered choice could not discharge the obligation: %s", accepted.Summary)
			}
		})
	}
}

func queryMembersHMC402(t *testing.T, mode string) *types.AgentContext {
	t.Helper()
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	start, end := 1.0, 1.01
	if mode == "different_window" {
		end = 1.02
	}
	rm := types.RequestModel{
		Language: "zh", Intent: types.IntentExplain, Scenario: types.ScenarioGeneric, PerfTrace: &types.PerfBundle{},
		Predicates:                  types.SemanticPredicates{HasPerMemberTable: true},
		RuntimeTargetProfile:        &types.RuntimeTargetProfile{Declaration: types.RuntimeTargetDeclarationNoNamedTarget},
		RuntimeQuestionProfile:      &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactIOLatency, types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactResourcePressure}},
		RequestedAnswerDimensions:   &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Dimensions: []types.RequestedAnswerDimension{{Index: 1, Label: "RQ/BIO, device and operation", Role: types.RequestedAnswerDimensionComparisonAxis, Required: true}}},
		RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "在指定时间窗内"},
	}
	mu := types.NewMutableState("Show IO groups in this capture")
	mu.SetRequestModel(rm)
	ctx := &types.AgentContext{
		RepoRoot: filepath.Dir(path), WorkDir: t.TempDir(), Mutable: mu, AnalysisIR: &types.AnalysisIR{RequestModel: rm},
		RuntimeArtifactPreflight: types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: path, Carrier: "attachment"}}},
	}
	query := map[string]any{"source": "path", "path": path, "time_start": 1.0, "time_end": 1.01, "view": "window_stats"}
	if mode == "scoped_thread" {
		query["pid"] = 40
	}
	raw, _ := json.Marshal(query)
	result, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !result.Success {
		t.Fatalf("trace_query failed: %v %s", err, result.Summary)
	}
	mu.AppendDispatchToolResult(result)
	mu.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: mu.DispatchToolResults()})
	return ctx
}
