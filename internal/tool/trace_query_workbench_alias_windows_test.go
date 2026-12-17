package tool

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchExtendedDriveSourceUsesBoundPath(t *testing.T) {
	makeSide := func(tid int) *types.WorkbenchFrameSide {
		path := hmc081WriteTrace(t, fmt.Sprintf("ui-%d (%d) [001] .... 5.001000: tracing_mark_write: B|%d|work\nui-%d (%d) [001] .... 5.005000: tracing_mark_write: E\n", tid, tid, tid, tid, tid))
		return &types.WorkbenchFrameSide{Path: `\\?\` + path, Frame: &types.TraceFrameAnchor{TID: tid, StartNS: 5000000000, EndNS: 5020000000, ID: 1},
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 5000000000, EndNS: 5020000000}, Coverage: "complete"}}
	}
	frame := &types.WorkbenchFrameResult{Target: *makeSide(41), Baseline: makeSide(42)}
	current := types.RuntimeArtifactComparisonSide{Path: frame.Target.Path}
	current.SourceQuote = current.Path
	baseline := types.RuntimeArtifactComparisonSide{Path: frame.Baseline.Path}
	baseline.SourceQuote = baseline.Path
	scope := &types.RuntimeArtifactScopeProfile{Comparison: &types.RuntimeArtifactComparisonScope{Current: current, Baseline: baseline}}
	rm := types.RequestModel{NativeFrameSelection: &types.NativeFrameSelection{Workbench: frame}, RuntimeArtifactScopeProfile: scope}
	ctx := &types.BusContext{WorkDir: t.TempDir(), RepoRoot: t.TempDir(), Mutable: types.NewMutableState("compare"), AnalysisIR: &types.AnalysisIR{RequestModel: rm}}
	ctx.Mutable.SetRequestModel(rm)
	operands := map[string]any{}
	for role, side := range map[string]*types.WorkbenchFrameSide{"current": &frame.Target, "baseline": frame.Baseline} {
		path := filepath.ToSlash(strings.TrimPrefix(side.Path, `\\?\`))
		p := traceQueryParams{View: "window_stats", Source: "path", Path: path, TimeStart: traceSecondFromAutoWindow(5), TimeEnd: traceSecondFromAutoWindow(5.02)}
		if locked, repair := traceQueryBindLockedFrame(ctx, &p, nil); !locked || repair != nil || p.Path != side.Path {
			t.Fatalf("%s alias did not rebind to its own selected file: %q, %+v", role, p.Path, repair)
		}
		p.Path = hmc081WriteTrace(t, "unrelated peer content\n")
		if _, repair := traceQueryBindLockedFrame(ctx, &p, nil); repair == nil {
			t.Fatal("unselected file accepted")
		}
		operands[role] = map[string]any{"source": "path", "path": path, "view": "window_stats", "pid": side.Frame.TID, "time_start": 5, "time_end": 5.02}
	}
	params, _ := json.Marshal(map[string]any{"comparison": operands})
	result, err := (&TraceQuery{}).Execute(ctx, params)
	report, ok := result.RuntimeMeasurementPair.Report()
	if err != nil || !result.Success || !ok {
		t.Fatalf("no pair: %v, %s", err, result.Summary)
	}
	for i, wantPath := range []string{frame.Baseline.Path, frame.Target.Path} {
		var p traceQueryParams
		if err := json.Unmarshal(report.Sides[i].Request, &p); err != nil || p.Path != wantPath {
			t.Fatalf("pair role %d: want approved source %q, got %+v", i, wantPath, report.Sides[i])
		}
	}
}
