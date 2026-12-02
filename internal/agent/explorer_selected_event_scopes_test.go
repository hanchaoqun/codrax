package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestExplorerSelectedFrameEventSearchCoverage(t *testing.T) {
	t.Setenv("GOTMPDIR", "")
	ctx := blobEscapeObservationOnlyContext(t, types.NewMutableState("explain frame"))
	path := filepath.Join(ctx.RepoRoot, "current.systrace")
	data, err := os.ReadFile(filepath.Join("..", "..", "eval", "fixtures", "hmosperf_dual_source_windows", "current.systrace"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	anchor := &types.TraceFrameAnchor{ID: 1, TID: 41, StartNS: 999_000_000, EndNS: 1_012_000_000}
	frame := &types.WorkbenchFrameResult{
		Target:    types.WorkbenchFrameSide{Path: path, Frame: anchor, Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: anchor.StartNS, EndNS: anchor.EndNS}, Coverage: "complete"}},
		Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Frame: anchor, Verified: true}},
	}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: frame}
	describe := func() string {
		return (&explorerEvaluator{}).FilterToolSchemas(ctx, []llm.ToolSchema{{Name: "trace_query"}})[0].Description
	}
	if !strings.Contains(describe(), "Do not call frame_catalog") {
		t.Fatal("locked frame should be visible before the first query")
	}
	frame.Baseline = &types.WorkbenchFrameSide{}
	if strings.Contains(describe(), "Do not call frame_catalog") {
		t.Fatal("unverified baseline should leave pair selection open")
	}
	frame.Baseline = nil
	query := func(start, end float64, events []string) types.ToolResult {
		t.Helper()
		args, err := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search", "time_start": start, "time_end": end, "event_types": events, "limit": 1})
		if err != nil {
			t.Fatal(err)
		}
		result, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), args)
		if err != nil || !result.Success {
			t.Fatalf("event_search: %v %s", err, result.Summary)
		}
		return result
	}
	ioTypes := []string{"block_rq_issue", "block_rq_complete"}
	ctx.Mutable.AppendDispatchToolResult(query(1.004, 1.009, ioTypes))
	ctx.Mutable.AppendDispatchToolResult(query(.999, 1.012, []string{"sched_switch"}))
	if strings.Contains(describe(), "recorded_matches") {
		t.Fatal("an empty window or a limited page cannot establish a recorded zero")
	}
	complete := query(.999, 1.012, ioTypes)
	for _, row := range complete.Observations {
		if row.EventSearchInventory == nil {
			continue
		}
		partial := complete
		r := row
		r.EventSearchInventory = types.CloneTraceEventSearchInventory(row.EventSearchInventory)
		r.EventSearchInventory.Coverage.EnumerationComplete = false
		r.EventSearchInventory.RowsComplete = false
		partial.Observations = []types.ObservationRecord{r}
		ctx.Mutable.AppendDispatchToolResult(partial)
		if strings.Contains(describe(), "recorded_matches") {
			t.Fatal("incomplete enumeration must keep its uncertainty")
		}
		// The indexed lane counts parsed events. Its timestamp row count
		// stays unknown even when matching and the selected scan are complete.
		r = row
		r.EventSearchInventory = types.CloneTraceEventSearchInventory(row.EventSearchInventory)
		r.EventSearchInventory.Coverage.ScopeTimestampRows = 0
		r.EventSearchInventory.Coverage.ScanScope.ObservedBasis = "parsed_events"
		r.EventSearchInventory.Caveats = append(r.EventSearchInventory.Caveats, "platform_detection_basis=partial")
		complete.Observations = []types.ObservationRecord{r}
		break
	}
	ctx.Mutable.AppendDispatchToolResult(complete)
	got := describe()
	for _, term := range []string{`"recorded_matches":0`, `"scanned_seconds":[0.999,1.012]`, "block_rq_issue", "block_rq_complete", "other filters unchanged"} {
		if !strings.Contains(got, term) {
			t.Fatalf("missing %q in scoped search hint: %s", term, got)
		}
	}
}
