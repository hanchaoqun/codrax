package tool

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchWindowStatsMemoUsesSealedResult(t *testing.T) {
	// Stage the capture in the OS temp directory, outside checkout/build junctions.
	t.Setenv("GOTMPDIR", "")
	path := b1625TargetOutsideTopNTrace(t)
	frame := &types.WorkbenchFrameResult{
		Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}},
		Target: types.WorkbenchFrameSide{Path: path, Frame: &types.TraceFrameAnchor{TID: 42},
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1e9, EndNS: 1_020_000_000}, Coverage: "complete"}},
	}
	checkWorkbenchWindowStatsMemo(t, &types.NativeFrameSelection{Workbench: frame}, true)
}

func TestWorkbenchWindowStatsMemoRecordedTarget(t *testing.T) {
	file := os.Getenv("CODRAX_TEST_WORKBENCH_4179")
	if file == "" {
		t.Skip("no recorded Workbench input")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var req types.WorkbenchFrameRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatal(err)
	}
	selection, err := PrepareWorkbenchFrame(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	checkWorkbenchWindowStatsMemo(t, selection, false)
}

func checkWorkbenchWindowStatsMemo(t *testing.T, selection *types.NativeFrameSelection, checkScope bool) {
	t.Helper()
	side := &selection.Workbench.Target
	dir := t.TempDir()
	ctx := &types.BusContext{WorkDir: dir, RepoRoot: dir, PipelineStage: types.StageExplore, Mutable: types.NewMutableState("investigate frame"),
		AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{NativeFrameSelection: selection}}}
	ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
	args := map[string]any{"view": "window_stats", "source": "path", "path": side.Path, "pid": side.Frame.TID,
		"time_start": float64(side.Window.StartNS) / 1e9, "time_end": float64(side.Window.EndNS) / 1e9}
	run := func() types.ToolResult {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		res, err := (&TraceQuery{}).Execute(ctx, raw)
		if err != nil || !res.Success || len(res.Observations) == 0 {
			t.Fatalf("window_stats: %v %.400s", err, res.Summary)
		}
		t.Logf("window_stats source=%v took %s and returned %d original observations", args["source"], time.Since(now), len(res.Observations))
		return res
	}
	first := run()
	ctx.Mutable.AppendDispatchToolResult(first)
	capture := ctx.Mutable.PrepareTraceQuerySourceRead(side.Path)
	physical, _, current := ctx.Mutable.ResolveTraceQueryWindowReplay(first.TraceQueryWindowReplay)
	if capture.GenerationCacheKey() == "" || !current || physical != capture.Path() || !ctx.Mutable.CurrentNativeTracePublication(first) {
		t.Fatalf("first read did not seal the selected physical capture: input=%q resolved=%q ticket=%q current=%v", side.Path, capture.Path(), physical, current)
	}
	delete(args, "source")
	again := run()
	if !first.Timestamp.Equal(again.Timestamp) || !reflect.DeepEqual(first, again) || !ctx.Mutable.CurrentNativeTracePublication(again) {
		t.Fatalf("native result changed on repeat: %s -> %s", first.Timestamp, again.Timestamp)
	}
	if !checkScope {
		return
	}
	mustRecompute := func(label string) {
		t.Helper()
		if next := run(); first.Timestamp.Equal(next.Timestamp) {
			t.Fatalf("%s reused the original result", label)
		}
	}
	args["limit"] = 3
	mustRecompute("different limit")
	delete(args, "limit")
	args["time_end"] = 1.015
	mustRecompute("different window")
	args["time_end"] = 1.02
	ctx.WorkDir = t.TempDir()
	mustRecompute("different blob directory")
	ctx.WorkDir = dir
	previousIR := ctx.AnalysisIR
	copyIR := *previousIR
	ctx.AnalysisIR = &copyIR
	mustRecompute("different analysis")
	ctx.AnalysisIR = previousIR
	updated := time.Now().Add(time.Minute)
	if err := os.Chtimes(side.Path, updated, updated); err != nil {
		t.Fatal(err)
	}
	mustRecompute("different file version")
}
