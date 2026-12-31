package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC467PublicMemberAppend(t *testing.T) {
	const env = "CODRAX_HMC467_PCAP_LOG"
	first := sealedInvestigationArgs(t, env, "f6794fb307750cb6d711e5908d2e09955f6632eeaba8819ce3cd2be79c9b3270")
	wrong := sealedInvestigationArgs(t, env, "dd119bec616f9369882f780370924a14cc3a4336cb7569a80e33988e8d957a87")
	ctx, _ := packetRowPartitionContext(t,
		`{"source":"attached_trace","view":"packet_inventory","limit":64}`,
		`{"source":"attached_trace","view":"packet_tcp_handshakes","limit":64}`,
		`{"source":"attached_trace","view":"packet_tcp_first_byte","limit":64}`,
		`{"source":"attached_trace","view":"packet_tcp_overlaps","limit":64}`,
	)
	rm := &ctx.AnalysisIR.RequestModel
	rm.Predicates.HasPerMemberTable = true
	rm.RuntimeQuestionProfile.FactFamilies = []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOccurrenceTime, types.RuntimeQuestionFactOtherObservedValue}
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	bus.PipelineStage = types.StageExplore
	complete := &tool.EmitInvestigationComplete{}
	submit := func(raw json.RawMessage) types.ToolResult {
		t.Helper()
		result, err := complete.Execute(bus, raw)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	const path = "/aggregate_facts/-"
	result := submit(first)
	saved, paths := bus.Mutable.InvestigationCompletionDraft()
	if !result.Success || result.Repair == nil || result.Repair.Code != "principal_member_set_handoff" || !slices.Equal(paths, []string{path}) {
		t.Fatalf("append not offered: %.200s", result.Summary)
	}
	base := []llm.ToolSchema{{Name: explorerCompletionToolName, Parameters: complete.Parameters()}}
	schema := func() string {
		return string(projectExplorerMeasurementMemberSchema(ctx, base)[0].Parameters)
	}
	var root struct {
		Properties struct {
			Repair struct {
				Properties map[string]struct {
					Type       string
					Required   []string
					Properties map[string]struct{ Enum []string }
				}
				Required   []string
				Additional bool `json:"additionalProperties"`
			} `json:"repair_patch"`
		}
	}
	if err := json.Unmarshal([]byte(schema()), &root); err != nil {
		t.Fatal(err)
	}
	patch := root.Properties.Repair
	item := patch.Properties[path]
	if patch.Additional || len(patch.Properties) != 1 || !slices.Equal(patch.Required, []string{path}) || item.Type != "object" || !slices.Contains(item.Required, "members") || !slices.Equal(item.Properties["kind"].Enum, []string{"member_set"}) {
		t.Errorf("no precise member object: fields=%d", len(patch.Properties))
	}

	ev := &explorerEvaluator{mutable: bus.Mutable, analysisIR: ctx.AnalysisIR}
	hint := ev.postClosureRepairSignal(ctx, LoopObservation{LastToolResult: &result, AllToolResults: []types.ToolResult{result}})
	if !hint.HintRequested || !strings.Contains(hint.Hint, path) || strings.Contains(hint.Hint, "emit_investigation_complete(reason, confidence, result_kind)") {
		t.Errorf("conflicting hint: %.260s", hint.Hint)
	}
	closed := &explorerEvaluator{mutable: bus.Mutable, analysisIR: ctx.AnalysisIR}
	if h := closed.postClosureRepairSignal(ctx, LoopObservation{LastToolResult: &result, ToolSurfaceKnown: true}); strings.Contains(h.Hint, path) {
		t.Fatal("offered a tool absent from this request")
	}
	bus.Mutable.SetInvestigationCompletionDraft(saved, []string{path, "/reason"})
	if strings.Contains(schema(), path) {
		t.Fatal("ambiguous edit was projected as one slot")
	}
	bus.Mutable.SetInvestigationCompletionDraft(saved, paths)
	if submit(wrong).Success {
		t.Fatal("array alias must stay rejected")
	}
	if draft, fields := bus.Mutable.InvestigationCompletionDraft(); string(saved) != string(draft) || !slices.Equal(paths, fields) {
		t.Fatal("failed alias changed retained draft")
	}
	var retry struct {
		Patch map[string][]json.RawMessage `json:"repair_patch"`
	}
	if json.Unmarshal(wrong, &retry) != nil || len(retry.Patch["aggregate_facts"]) != 1 {
		t.Fatal("fixture lost member")
	}
	raw, _ := json.Marshal(map[string]any{"repair_patch": map[string]any{path: retry.Patch["aggregate_facts"][0]}})
	done := submit(raw)
	h := bus.Mutable.AcceptedInvestigationNativeFactHandoff()
	if !done.Success || h == nil || len(h.InterpretationUnits) != 10 {
		t.Fatalf("corrected member did not preserve units: %.260s", done.Summary)
	}
	if strings.Contains(schema(), path) {
		t.Fatal("append leaked into next request")
	}
}
