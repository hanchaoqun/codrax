package tool

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchIOEndpointSearchIncludesPeerCompletion(t *testing.T) {
	makeSide := func(tid int) *types.WorkbenchFrameSide {
		path := hmc081WriteTrace(t, fmt.Sprintf("issuer-%d (%d) [001] .... 5.001000: block_rq_issue: 8,0 R 4096 () 123 + 8 [issuer]\n", tid, tid)+
			"completion-70 (70) [001] .... 5.005000: block_rq_complete: 8,0 R () 123 + 8 [0]\n")
		return &types.WorkbenchFrameSide{Path: path, Frame: &types.TraceFrameAnchor{TID: tid, StartNS: 5010000000, EndNS: 5020000000, ID: 1},
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 5000000000, EndNS: 5020000000}, Coverage: "complete"}}
	}
	frame := &types.WorkbenchFrameResult{Target: *makeSide(41), Baseline: makeSide(42)}
	for _, side := range []*types.WorkbenchFrameSide{&frame.Target, frame.Baseline} {
		rm := types.RequestModel{RuntimeTargets: []types.RuntimeTarget{{Kind: types.RuntimeTargetKindThread, PID: side.Frame.TID, Source: "user_explicit"}}}
		ctx := &types.BusContext{WorkDir: t.TempDir(), RepoRoot: t.TempDir(), Mutable: types.NewMutableState("explain wait"), AnalysisIR: &types.AnalysisIR{}}
		params := map[string]any{"view": "event_search", "source": "path", "path": side.Path, "time_start": 5, "time_end": 5.02,
			"event_types": []string{"block_rq_issue", "block_rq_complete"}}
		for _, test := range []struct {
			workbench, explicit bool
			want                string
		}{
			{false, false, "matched_events=1"},
			{true, false, "matched_events=2"},
			{true, true, "matched_events=1"},
		} {
			if test.workbench {
				rm.NativeFrameSelection = &types.NativeFrameSelection{Workbench: frame}
			}
			ctx.AnalysisIR.RequestModel = rm
			ctx.Mutable.SetRequestModel(rm)
			if test.explicit {
				params["pid"] = side.Frame.TID
			}
			raw, _ := json.Marshal(params)
			result, err := (&TraceQuery{}).Execute(ctx, raw)
			if err != nil || !result.Success || !strings.Contains(result.Summary, test.want) {
				t.Fatalf("source=%s case=%+v err=%v result=%s", side.Path, test, err, result.Summary)
			}
		}
	}
}
