package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC418NarrowWindowPublicInstruction(t *testing.T) {
	start, end := 1.0000001, 1.0000004
	path := filepath.Join(t.TempDir(), "narrow.systrace")
	body := "io-40 (40) [003] .... 1.000000100: block_rq_issue: 8,0 R 4096 () 8 + 8 [io]\n" +
		"irq-2 (2) [003] .... 1.000000400: block_rq_complete: 8,0 R () 8 + 8 [0]\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := &types.AgentContext{RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Language: "zh", AgentName: types.AgentFinalizer, Stage: types.StageFinalize,
		Mutable: types.NewMutableState("Describe this IO window"), AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{Language: "zh", PerfTrace: &types.PerfBundle{}, RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactResourcePressure}}}}}
	ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "1.0000001..1.0000004"}
	params, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "window_stats", "time_start": start, "time_end": end})
	result, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), params)
	if err != nil || !result.Success {
		t.Fatal(err, result.Summary)
	}
	ctx.Mutable.AppendDispatchToolResult(result)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: ctx.Mutable.DispatchToolResults()})
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, row := range result.Observations {
		if row.Predicate != "io_inflight" {
			continue
		}
		rows := ioInFlightPublicAllPromptRows(prompt, row.ID)
		if !strings.Contains(rows, "query_window=`1.0000001..1.0000004`") || !strings.Contains(rows, "1.0000001–1.0000004") ||
			strings.Contains(rows, "1.000000..1.000000") || strings.Contains(rows, "1.000000–1.000000") {
			t.Fatalf("lost distinction: %s", rows)
		}
		return
	}
	t.Fatal("missing measurement")
}
