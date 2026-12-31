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

func TestHMC463FirstPlanUnittestCandidates(t *testing.T) {
	const body = "import unittest\nclass Bounds(unittest.TestCase):\n    def test_floor(self): self.assertEqual(0,0)\n    def test_ceil(self): self.assertEqual(1,1)\n"
	for _, tc := range []struct {
		name, dir, file, prefix, module string
	}{
		{"nested", "packages/client", "tests/deep/test_round.py", "python/unittest@packages/client::", "tests.deep.test_round"},
		{"root", ".", "test_round.py", "", "test_round"},
		{"ambiguous-component", "app", "tests/test.other.py", "", ""},
		{"pytest", "pkg", "tests/test_round.py", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			write := func(rel, body string) {
				t.Helper()
				name := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.ToSlash(filepath.Join(tc.dir, tc.file))
			write(filepath.Join(tc.dir, "setup.py"), "")
			if tc.name == "pytest" {
				write(filepath.Join(tc.dir, "pytest.ini"), "[pytest]\n")
			}
			write(path, body)
			ctx := &types.AgentContext{AgentName: types.AgentPlanner, Stage: types.StagePlan, Mode: types.ModePlan, RepoRoot: root, WorkDir: root, Mutable: types.NewMutableState("test")}
			ir := &types.WriteAnalysisIR{Request: types.WriteRequestModel{Constraints: []types.WriteConstraint{{Kind: types.WriteConstraintRunExistingTest, Target: path}}}}
			ctx.Mutable.SetWriteAnalysisIR(ir)
			schemas := []llm.ToolSchema{{Name: "emit_change_plan", Description: "base"}}
			hint := func() string { return (&plannerEvaluator{}).FilterToolSchemas(ctx, schemas)[0].Description }
			read := func(offset, limit int) {
				t.Helper()
				raw, _ := json.Marshal(map[string]any{"path": path, "line_offset": offset, "limit": limit})
				r, err := (&tool.ReadFile{}).Execute(types.ToolBusContext(ctx, ctx.AgentName), raw)
				if err != nil || !r.Success {
					t.Fatal(err, r.Summary)
				}
				ctx.Mutable.AppendDispatchToolResult(r)
			}
			read(1, 2)
			if hint() != "base" {
				t.Fatal("incomplete read")
			}
			read(0, 20)
			got := hint()
			if !strings.Contains(got, `"method":"test_floor","lines":[3,3]`) || strings.Contains(got, "assertion_ref") || schemas[0].Description != "base" || ctx.Mutable.ChangePlan() != nil || ctx.Mutable.ChangeReport() != nil {
				t.Fatalf("lost navigation or manufactured authority: %s", got)
			}
			if tc.module == "" {
				if strings.Contains(got, `"assertion_suite":`) {
					t.Fatalf("invalid exact-file candidate: %s", got)
				}
				return
			}
			for _, method := range []string{"test_floor", "test_ceil"} {
				want := `"assertion_suite":"` + tc.prefix + tc.module + `.Bounds","assertion_id":"` + tc.prefix + method + `"`
				if strings.Count(got, want) != 1 {
					t.Errorf("missing exact pair %s in %s", want, got)
				}
			}
			skeleton := llm.ToolSchema{Name: emitPlanSkeletonToolName, Description: "base"}
			planner := &plannerEvaluator{}
			if planner.FilterToolSchemas(ctx, []llm.ToolSchema{skeleton})[0].Description != got {
				t.Fatal("skeleton and full planning identities differ")
			}
			both := planner.FilterToolSchemas(ctx, []llm.ToolSchema{skeleton, schemas[0]})
			if both[0].Description != "base" || both[1].Description != got {
				t.Fatal("duplicated or dropped planning hints")
			}
			if view := (&plannerEvaluator{proofFollowupMaterializationOnly: true}).FilterToolSchemas(ctx, schemas)[0].Description; view != "base" {
				t.Fatal("registration/probe-only branch must not use initial hints")
			}
			ctx.Mutable.SetChangeReport(&types.ChangeReport{PlanID: "verified"})
			if strings.Contains(hint(), `"assertion_suite":`) {
				t.Fatal("guessed pairs compete with a held report")
			}
			ctx.Mutable.SetChangeReport(nil)
			write(path, body+"\n")
			if hint() != "base" {
				t.Fatal("stale file version")
			}
		})
	}
}
