package tool

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmitPlanUnittestSuiteKeepsPackageAndModule(t *testing.T) {
	root := t.TempDir()
	runner := runnerPlan{Runner: "python", Framework: "unittest", Root: filepath.Join(root, "pkg")}
	report, err := parseRunnerOutputForPlan(runner, "test_ok (tests.checks.Case) ... ok\nRan 1 test\nOK\n", "", "fixture", nil)
	if err != nil || report == nil || len(report.TestResults) != 1 {
		t.Fatalf("unittest producer: %v / %+v", err, report)
	}
	row := qualifyChangeReport(report, runner, root).TestResults[0]
	for name, raw := range map[string]json.RawMessage{"full": (&EmitChangePlan{}).Parameters(), "skeleton": (&EmitPlanSkeleton{}).Parameters()} {
		var schema struct {
			Properties map[string]struct {
				Description string
				Items       struct {
					Properties map[string]struct{ Description string }
				}
			}
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		field := schema.Properties["project_test_observations"]
		if !strings.Contains(field.Description, "assertion_suite="+row.Suite+", assertion_id="+row.AssertionID) ||
			!strings.Contains(field.Items.Properties["assertion_suite"].Description, "module") {
			t.Errorf("%s schema does not teach the package-qualified pair %s / %s", name, row.Suite, row.AssertionID)
		}
	}
}
