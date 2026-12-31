package agent

import (
	"encoding/json"
	"strings"
	"testing"

	toolpkg "github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC457PlannerCarriesProbeOnlyBoundaryWithoutRenderedSummary(t *testing.T) {
	for _, entry := range []toolpkg.Tool{&toolpkg.EmitChangePlan{}, &toolpkg.EmitPlanSkeleton{}} {
		t.Run(entry.Name(), func(t *testing.T) {
			e := newPlannerEvaluatorForTest(t)
			ctx := &types.BusContext{Mutable: e.mu, RepoRoot: t.TempDir(), Mode: types.ModeApply, PipelineStage: types.StagePlan}
			res, err := entry.Execute(ctx, json.RawMessage(`{"request":"verify","summary":"check the applied code","changes":[],"verification_probes":[{"id":"probe","language":"python","code":"assert True"}]}`))
			if err != nil || res.Success {
				t.Fatalf("unexpected probe-only result: %+v %v", res, err)
			}
			res.Summary = "UNTRUSTED: add a file to proceed"
			out, err := e.ParseOutput(&types.AgentContext{Mutable: e.mu}, nil, []types.ToolResult{res}, nil)
			if err == nil || out == nil || !strings.Contains(out.Error, "probe_only_not_authorized") ||
				!strings.Contains(out.Error, "unverified") || strings.Contains(out.Error, "UNTRUSTED") {
				t.Fatalf("lost typed rejection: %+v %v", out, err)
			}
		})
	}
}
