package agent

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC444MemberRetentionHintKeepsOnlyCompleteModelRoster(t *testing.T) {
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{
		{ID: "keep"},
		{ID: "extra", SystemGeneratedKind: types.AnswerSystemGeneratedPrincipalEnumerationRows},
	}}
	if !strings.Contains(measurementMemberRetentionHint(doc, true), `{"unchanged_block_ids":["keep"]}`) {
		t.Fatal("do not include automatic supplements in the model patch")
	}
	for _, bad := range []string{"", " spaced ", "extra", strings.Repeat("x", 512)} {
		doc.Blocks[0].ID = bad
		if measurementMemberRetentionHint(doc, false) != "" {
			t.Fatal("ambiguous or oversize patch suggested")
		}
	}
}

func TestHMC444MemberCheckPreservesInterpretationPublic(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_native_resource_identity/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search", "time_start": .0005, "time_end": .0055, "limit": 50})
	ctx := traceEventInventoryPublicContext(nil)
	ctx.RepoRoot, ctx.WorkDir = t.TempDir(), t.TempDir()
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	rm := &ctx.AnalysisIR.RequestModel
	rm.Intent = types.IntentExplain
	rm.PerfTrace = &types.PerfBundle{}
	rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactResourcePressure}}
	start, end := .0005, .0055
	rm.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "0.0005–0.0055"}
	ctx.RuntimeArtifactPreflight = types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: path, Carrier: "attachment"}}}
	res, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), args)
	if err != nil || !res.Success {
		t.Fatalf("query %v %s", err, res.Summary)
	}
	ctx.Mutable.AppendDispatchToolResult(res)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{res}})
	rm.RequestedAnswerDimensions = &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Dimensions: []types.RequestedAnswerDimension{{Index: 1, Role: types.RequestedAnswerDimensionMemberSet, Required: true, Label: "resources"}}}
	ctx.Mutable.SetRequestModel(*rm)
	var id string
	for _, tbl := range types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract.Choices() {
		if tbl.View == types.RuntimeMeasurementMembers {
			id = tbl.ObservationID
			break
		}
	}
	if id == "" {
		t.Fatalf("missing native event selector (%d observations)", len(res.Observations))
	}
	summary := "HeapSize 8192 → 4096 → 4128; MmapSize 4096 → 8192."
	selector := map[string]any{"view": "members", "observation_id": id, "event_selection": map[string]any{"field_keys": []string{"event.trace_time_seconds", "marker.action", "resource.operation", "counter.value", "marker.name"}}}
	raw, _ := json.Marshal(map[string]any{"blocks": []any{
		map[string]any{"id": "trend", "kind": "summary", "text": summary},
		map[string]any{"id": "observations", "kind": "table", "runtime_measurement": selector, "facet_ids": []string{"member_set"}},
		map[string]any{"id": "limits", "kind": "caveat", "text": "Same timestamp does not prove pairing."},
	}})
	bus := types.ToolBusContext(ctx, types.AgentFinalizer)
	result, err := (&tool.EmitAnswerDocument{}).Execute(bus, raw)
	if err != nil || !result.Success {
		t.Fatalf("emit %v %s", err, result.Summary)
	}

	doc := ctx.Mutable.AnswerDocumentV2()
	before, _ := json.Marshal(doc)
	const patch = `{"unchanged_block_ids":["trend","observations","limits"]}`
	for _, lang := range []string{"zh", "en"} {
		hint, required := postEmitAdvisoryLanes[0].detect(ctx, doc, lang)
		if !required || !strings.Contains(hint, patch) || strings.Contains(hint, "requested_dimension_indices") {
			t.Errorf("missing safe retain option %s: %s", lang, hint)
		}
	}
	result, err = (&tool.EmitAnswerDocumentPatch{}).Execute(bus, []byte(patch))
	if err != nil || !result.Success {
		t.Fatalf("preserve %v %s", err, result.Summary)
	}
	after, _ := json.Marshal(ctx.Mutable.AnswerDocumentV2())
	if string(before) != string(after) || len(missingRequestedAnswerDimensionsInDocument(ctx, ctx.Mutable.AnswerDocumentV2())) != 1 {
		t.Fatal("retaining changed the draft or promoted an event selection to a complete roster")
	}
}
