package tool

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC394NativePairTeachingMatchesQualifiedRunner(t *testing.T) {
	root := t.TempDir()
	plan := runnerPlan{Runner: "python", Framework: "unittest", Root: filepath.Join(root, "pkg")}
	report, err := parseRunnerOutputForPlan(plan, "test_ok (checks.Case) ... ok\nRan 1 test\nOK\n", "", "fixture", nil)
	if err != nil || report == nil || len(report.TestResults) != 1 {
		t.Fatalf("runner fixture: %v / %+v", err, report)
	}
	row := qualifyChangeReport(report, plan, root).TestResults[0]
	for _, raw := range []json.RawMessage{(&EmitChangePlan{}).Parameters(), (&EmitPlanSkeleton{}).Parameters()} {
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
			!strings.Contains(field.Items.Properties["assertion_suite"].Description, "without the parentheses") {
			t.Errorf("schema does not teach the two exact non-root identity fields %q / %q", row.Suite, row.AssertionID)
		}
	}
}

func TestHMC394PlanArrayRepairSeparatesFieldAndElement(t *testing.T) {
	for _, tc := range []struct {
		name, fields, path, want string
	}{
		{"mixed", `"verification_probes":[{"expected_stdout":["ok",42]}]`, "$.verification_probes[].expected_stdout", "array element"},
		{"scalar", `"verification_probes":[{"expected_stdout":42}]`, "$.verification_probes[].expected_stdout", "whole field"},
		{"other", `"project_test_observations":[{"contract_refs":[false]}]`, "$.project_test_observations[].contract_refs", "array element"},
		{"local", `"changes":[{"verification_probes":[{"expected_stdout":[42]}]}]`, "$.changes[].verification_probes[].expected_stdout", "array element"},
		{"ordinary", `"verification_probes":[{"code":42}]`, "", ""},
	} {
		for name, emit := range map[string]func(*types.BusContext, json.RawMessage) (types.ToolResult, error){
			"full": (&EmitChangePlan{}).Execute, "skeleton": (&EmitPlanSkeleton{}).Execute,
		} {
			if tc.name == "local" && name == "skeleton" {
				continue // Skeleton changes carry only metadata.
			}
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				ctx := newTestBusCtx()
				res, err := emit(ctx, json.RawMessage(`{"request":"check the public plan carrier","summary":"Preserve every intended entry.",`+tc.fields+`}`))
				pack, ok := types.PlanRepairPackFromToolResult(res)
				if err == nil || res.Success || !ok || pack.ReasonCode != "strict_decode_failed" ||
					ctx.Mutable.ChangePlan() != nil || ctx.Mutable.PartialChangePlan() != nil {
					t.Fatalf("must reject without staging a plan: %v / %+v", err, res)
				}
				if tc.path == "" {
					if strings.Contains(pack.RetryInstruction, "array of strings") {
						t.Fatal("scalar field was taught as a string array")
					}
					return
				}
				if !slices.Contains(pack.FailingFieldPaths, tc.path) || !strings.Contains(pack.RetryInstruction, tc.want) ||
					!strings.Contains(pack.RetryInstruction, "JSON array of strings") || !strings.Contains(pack.Message, tc.want) {
					t.Fatalf("missing bounded repair: path=%v retry=%q err=%v", pack.FailingFieldPaths, pack.RetryInstruction, err)
				}
			})
		}
	}
}
