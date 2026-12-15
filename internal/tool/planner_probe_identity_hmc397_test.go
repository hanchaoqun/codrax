package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC397FirstPlanIdentityFields(t *testing.T) {
	for name, raw := range map[string]json.RawMessage{
		"full": (&EmitChangePlan{}).Parameters(), "skeleton": (&EmitPlanSkeleton{}).Parameters(),
	} {
		var schema struct {
			Properties map[string]struct {
				Items struct {
					Properties map[string]struct{ Description string }
				}
			}
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		fields := schema.Properties["project_test_observations"].Items.Properties
		for field, peer := range map[string]string{"assertion_suite": "assertion_id", "assertion_id": "assertion_suite"} {
			help := fields[field].Description
			if !strings.Contains(help, peer) || !strings.Contains(help, "runner[/framework]@working_dir::") || !strings.Contains(help, "root") {
				t.Errorf("%s: %s lacks the paired root/non-root scope rule: %s", name, field, help)
			}
		}
	}
}

// The first planning probe sees both a root fallback and a nested native
// runner. Show the nested format before authors emit the first declaration,
// without treating the probe as execution of an existing test.
func TestHMC397FirstPlanNestedProbePublic(t *testing.T) {
	if _, ok := resolvePythonDryBuildRunner(); !ok {
		t.Skip("no usable Python on PATH")
	}
	root := t.TempDir()
	const dir = "packages/widget"
	for _, name := range []string{"setup.py", "widget.py", "tests/__init__.py", "tests/test_widget.py"} {
		target := filepath.Join(root, dir, name)
		b, err := os.ReadFile(filepath.Join("..", "..", "eval", "fixtures", "testdata", "nested_python_increment", dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, b, 0644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := newTestBusCtx()
	ctx.RepoRoot, ctx.MainRepoRoot = root, root
	ctx.Mode, ctx.PipelineStage = types.ModeApply, types.StagePlan
	result, err := (&RunTests{}).Execute(ctx, runTestsJSONParams(t, map[string]any{
		"dry_run": true,
		"verification_probe": map[string]any{
			"id": "before", "language": "python", "working_dir": dir,
			"code": "from widget import increment\nassert increment(7) == 8\n",
		},
	}))
	if err != nil || result.Success || !strings.Contains(result.Summary, "planner_probe verdict=FAILED") {
		t.Fatalf("expected a failing planner probe: %v / %s", err, result.Summary)
	}
	reports := ctx.Mutable.PlanStageProbeReports()
	if len(reports) != 1 || reports[0].TestSurface == nil || len(reports[0].ExecutedCommands) != 1 ||
		reports[0].ExecutedCommands[0].WorkingDir != dir || reports[0].ExecutedCommands[0].Runner != "verification_probe" ||
		ctx.Mutable.ChangeReport() != nil || ctx.Mutable.ChangePlan() != nil {
		t.Fatalf("planner probe lost its own scope or installed verification evidence: %+v", reports)
	}
	if !strings.Contains(result.Summary, "assertion_suite and assertion_id once with \"python/unittest@packages/widget::\"") ||
		strings.Contains(result.Summary, "python/unittest@.::") || !strings.Contains(result.Summary, "was not executed") {
		t.Fatalf("missing conditional local pair format: %s / %+v", result.Summary, reports[0].TestSurface)
	}
}

func TestHMC397PlannerProbeScopeUsesResultDialect(t *testing.T) {
	for _, tc := range []struct {
		name, runner, framework, dir string
		want                         bool
	}{
		{"jest", "node", "jest", "ui", true},
		{"qualified_java", "java", "maven", "app", true},
		{"literal_separator", "rust", "", "services::internal", true},
		{"root", "python", "unittest", ".", false},
		{"sibling", "python", "unittest", "app", false},
		{"unexecuted", "python", "unittest", "app", false},
		{"ambiguous", "python", "unittest", "app", false},
		{"overlapping_labels", "python", "unittest", "app::one", false},
		{"no_test_signal", "go", "", "api", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := types.TestSurfaceCandidate{Runner: tc.runner, Framework: tc.framework, WorkingDir: tc.dir, HasTestSignal: true}
			cmd := types.ExecutedCommand{Runner: "verification_probe", WorkingDir: tc.dir, Outcome: types.ExecutedCommandOutcomeExecuted}
			surface := types.TestSurface{Candidates: []types.TestSurfaceCandidate{candidate}}
			switch tc.name {
			case "sibling":
				cmd.WorkingDir = "other"
			case "unexecuted":
				cmd.Outcome = types.ExecutedCommandOutcomeProbeConfigError
			case "ambiguous":
				other := candidate
				other.Framework = "pytest"
				surface.Candidates = append(surface.Candidates, other)
			case "overlapping_labels":
				other := candidate
				other.WorkingDir = "app"
				surface.Candidates = append(surface.Candidates, other)
			case "no_test_signal":
				surface.Candidates[0].HasTestSignal = false
			}
			report := &types.ChangeReport{Passed: true, ExecutedCommands: []types.ExecutedCommand{cmd}, TestSurface: &surface}
			before, _ := json.Marshal(report)
			summary := renderPlannerVerificationProbeSummary(report, surface)
			after, _ := json.Marshal(report)
			if string(before) != string(after) || strings.Contains(summary, "assertion_id") != tc.want {
				t.Fatalf("unexpected handoff or report mutation: %s", summary)
			}
			if tc.want {
				root := t.TempDir()
				producer := runnerPlan{Runner: tc.runner, Framework: tc.framework, Root: filepath.Join(root, tc.dir)}
				row := qualifyChangeReport(&types.ChangeReport{TestResults: []types.TestResult{{Suite: "Suite", AssertionID: "method"}}}, producer, root).TestResults[0]
				prefix := strings.TrimSuffix(row.AssertionID, "method")
				if prefix == "" || row.Suite != prefix+"Suite" || !strings.Contains(summary, prefix) {
					t.Fatalf("candidate and emitted scope disagree: %s / %s", summary, prefix)
				}
			}
		})
	}
}
