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

func TestHMC407ReadMethodNavigation(t *testing.T) {
	const src = "import unittest\nfrom demo import value\nclass Checks(unittest.TestCase):\n    def test_values(self):\n        for v in (-1, 0):\n            self.assertEqual(value(v),v)\n    def setUp(self): pass\n"
	for _, plan := range []bool{false, true} {
		root := t.TempDir()
		path := filepath.Join(root, "test_demo.py")
		if err := os.WriteFile(path, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		ctx := &types.AgentContext{AgentName: types.AgentWriteAnalyzer, Stage: types.StageWriteAnalyze, Mode: types.ModePlan, RepoRoot: root, WorkDir: root, Mutable: types.NewMutableState("test")}
		name := "emit_write_analysis"
		if plan {
			ctx.AgentName, ctx.Stage, name = types.AgentPlanner, types.StagePlan, "emit_change_plan"
		}
		read := func(offset, limit int) {
			raw, _ := json.Marshal(map[string]any{"path": "test_demo.py", "line_offset": offset, "limit": limit})
			r, err := (&tool.ReadFile{}).Execute(types.ToolBusContext(ctx, ctx.AgentName), raw)
			if err != nil || !r.Success {
				t.Fatal(err, r.Summary)
			}
			ctx.Mutable.AppendDispatchToolResult(r)
		}
		in := []llm.ToolSchema{{Name: name, Description: "base"}}
		hint := func() string {
			if plan {
				return (&plannerEvaluator{}).FilterToolSchemas(ctx, in)[0].Description
			}
			return (&writeAnalyzerEvaluator{}).FilterToolSchemas(ctx, in)[0].Description
		}
		read(1, 3)
		if hint() != "base" {
			t.Fatal("partial read")
		}
		read(0, 100)
		got := hint()
		if !strings.Contains(got, `"method":"test_values","lines":[4,6]`) || !strings.Contains(got, "setup") || strings.Contains(got, "setUp") || in[0].Description != "base" {
			t.Fatalf("%s: wrong method hints: %s", name, got)
		}
		if err := os.WriteFile(path, []byte(src+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if hint() != "base" {
			t.Fatal("old file version")
		}
		shadowed := src + "    @unittest.skip('disabled')\n    def test_values(self): pass\n"
		if err := os.WriteFile(path, []byte(shadowed), 0600); err != nil {
			t.Fatal(err)
		}
		read(0, 100)
		if hint() != "base" {
			t.Fatal("shadowed declaration offered as the active method")
		}
	}
}
