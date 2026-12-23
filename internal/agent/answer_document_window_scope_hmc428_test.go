package agent

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A query may surround, equal or clip the operation. Its boundaries alone
// neither establish nor rule out an exact match with the business interval.
func TestHMC428TraceQueryAndBusinessBounds(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_business_io_chain/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		start, end float64
		explicit   bool
	}{
		{"wider", 0.999, 1.051, false},
		{"equal", 1, 1.05, true},
		{"clipped", 1.01, 1.02, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := hmosBusinessIOFinalizerContext(t)
			ctx.Mutable = types.NewMutableState("Explain the operation and its blocking dependency")
			if tc.explicit {
				ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{
					RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &tc.start, TimeEnd: &tc.end,
				}
			}
			params, err := json.Marshal(map[string]any{
				"view": "root_cause_rank", "source": "path", "path": path, "pid": 100,
				"time_start": tc.start, "time_end": tc.end, "trace_flavor": "harmony_hitrace",
			})
			if err != nil {
				t.Fatal(err)
			}
			result, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), params)
			if err != nil || !result.Success {
				t.Fatalf("query: %v %s", err, result.Summary)
			}
			ctx.Mutable.AppendDispatchToolResult(result)
			ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: ctx.Mutable.DispatchToolResults()})
			for _, check := range []struct {
				lang, header, rule, work, elapsed, pair string
				maxBytes                                int
			}{
				{"zh", "所选分析窗口：", "仅凭查询窗不能界定业务或帧", "业务 \"OpenDocument\"", "耗时 %.3f 毫秒", "原始配对范围 1.000000–1.050000", 267},
				{"en", "Selected analysis window: ", "Query bounds alone", "Work \"OpenDocument\"", "elapsed %.3f ms", "physical paired range 1.000000–1.050000", 299},
			} {
				ctx.Language, ctx.AnalysisIR.RequestModel.Language = check.lang, check.lang
				prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
				header := check.header
				_, card, found := strings.Cut(prompt, header)
				_, rest, _ := strings.Cut(card, "\n")
				boundary, _, _ := strings.Cut(rest, "\n")
				if !found || !strings.Contains(boundary, check.rule) {
					t.Errorf("%s lacks independent business/frame guidance at %q: %s", check.lang, header, boundary)
				}
				// Keep this row within its original byte allocation in each language.
				if len(strings.TrimPrefix(boundary, "  - ")) > check.maxBytes {
					t.Errorf("%s window guidance grew: %d bytes", check.lang, len(boundary))
				}
				_, facts, _ := strings.Cut(prompt, check.work)
				row, _, _ := strings.Cut(facts, "\n")
				ms := 50.0
				if tc.name == "clipped" {
					ms = 10
					if !strings.Contains(row, check.pair) {
						t.Errorf("%s lost independent full pair: %s", check.lang, row)
					}
				}
				if !strings.Contains(row, fmt.Sprintf(check.elapsed, ms)) {
					t.Errorf("%s lost marker-local duration: %s", check.lang, row)
				}
			}
		})
	}
}
