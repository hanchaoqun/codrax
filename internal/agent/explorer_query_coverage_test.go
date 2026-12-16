package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestExplorerWorkbenchShowsDistinctCompletedQueryScopes(t *testing.T) {
	// The native receipt resolves physical file identity. The build cache
	// and checkout may both be Windows junctions, so stage both captures
	// in the operating system's temp directory.
	t.Setenv("GOTMPDIR", "")
	ctx := blobEscapeObservationOnlyContext(t, types.NewMutableState("explain frame"))
	ctx.Stage = types.StageExplore
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: &types.WorkbenchFrameResult{}}
	dir := t.TempDir()
	for _, name := range []string{"current.systrace", "baseline.systrace"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "eval", "fixtures", "hmosperf_dual_source_windows", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	target, baseline := filepath.Join(dir, "current.systrace"), filepath.Join(dir, "baseline.systrace")
	const original = `{"view":"window_stats","pid":56888,"time_start":2500.495095,"time_end":2500.623095}`
	record := func(path, args string, success bool) {
		t.Helper()
		ref := ctx.Mutable.PrepareTraceQuerySourceRead(path)
		result := types.ToolResult{ToolName: "trace_query", Success: success, TraceQuerySourceRead: types.TraceQueryPhysicalSourceReadCandidate(path)}
		ctx.Mutable.StampTraceQueryWindowReplay(ref, &result, json.RawMessage(args))
		if _, _, current := ctx.Mutable.ResolveTraceQueryWindowReplay(result.TraceQueryWindowReplay); success && !current {
			t.Fatalf("fixture did not acquire a current native query ticket: input=%q, physical=%q", path, ref.Path())
		}
		ctx.Mutable.AppendDispatchToolResult(result)
	}
	record(target, original, true)
	record(target, original, true)
	record(baseline, original, true)
	record(target, `{"view":"window_stats","pid":56888,"time_start":2500.620287,"time_end":2500.623095}`, true)
	record(target, `{"view":"window_stats","pid":999,"time_start":2500.495095,"time_end":2500.623095}`, true)
	record(target, `{"view":"window_stats","pid":56888,"time_start":2500.495095,"time_end":2500.623095,"core_topology":"changed"}`, true)
	record(target, `{"view":"event_search","pattern":"failed-query"}`, false)
	schemas := []llm.ToolSchema{{Name: "trace_query", Description: "trace"}}
	e := &explorerEvaluator{}
	got := e.FilterToolSchemas(ctx, schemas)[0].Description
	if strings.Count(got, `"view":"window_stats"`) != 5 || !strings.Contains(got, "baseline.systrace") ||
		!strings.Contains(got, "current.systrace") || !strings.Contains(got, "core_topology") || !strings.Contains(got, "2500.620287") ||
		!strings.Contains(got, `"pid":999`) || strings.Contains(got, "failed-query") {
		t.Fatalf("unexpected completed scopes: %s", got)
	}
	_, params, _ := ctx.Mutable.ResolveTraceQueryWindowReplay(ctx.Mutable.DispatchToolResults()[0].TraceQueryWindowReplay)
	_, visible := compactFrameQueryHistory([]llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "trace_query", ID: "retained", Params: params}}},
		{Role: "tool", ToolCallID: "retained", Content: "completed target window"},
	})
	short := e.filterToolSchemas(ctx, schemas, visible)[0].Description
	var tail string
	stable := e.filterToolSchemasWithTail(ctx, schemas, visible, &tail)[0].Description
	if tail == "" || tail+stable != short || strings.Contains(stable, "Completed queries") {
		t.Fatalf("lost query context or unstable tool description: %s / %s", tail, stable)
	}
	if strings.Count(short, `"same_as_trace_query_number":1`) != 1 || strings.Count(short, `"view":"window_stats"`) != 4 ||
		!strings.Contains(short, "baseline.systrace") || !strings.Contains(short, "core_topology") ||
		!strings.Contains(short, "2500.620287") || !strings.Contains(short, `"pid":999`) || len(short) >= len(got) {
		t.Fatalf("changed source or effective filter: %s", short)
	}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = nil
	if got := e.FilterToolSchemas(ctx, schemas)[0].Description; strings.Contains(got, "Completed queries for the selected frames") {
		t.Fatal("Workbench coverage reached a personal investigation")
	}
}
