package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC409IndependentReferenceOwner(t *testing.T) {
	for _, tc := range []struct {
		name, lane, ref, reason string
	}{
		{"command", "probe", "output", verificationProbeContractRefsFailedReason},
		{"local", "local", "exit", verificationProbeContractRefsFailedReason},
		{"method", "method", "output", projectTestObservationContractRefsFailedReason},
		{"planning", "method", "exit", projectTestObservationContractRefsFailedReason},
		{"ordinary", "probe", "value", ""},
		{"ordinary_method", "method", "value", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := newTestBusCtx()
			ctx.RepoRoot = t.TempDir()
			if err := os.WriteFile(filepath.Join(ctx.RepoRoot, "test_value.py"), []byte("def test_value(): assert True\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(ctx.RepoRoot, "value.py"), []byte("n = 1\n"), 0600); err != nil {
				t.Fatal(err)
			}
			contracts := []types.WriteBehaviorContract{
				{ID: "value", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpEquals, Expected: "42", Required: true},
				{ID: "output", Kind: types.WriteBehaviorStdout, Required: true, Operator: types.WriteBehaviorOpSatisfies,
					CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandStdout, WorkingDir: ".", Argv: []string{"python3", "value.py"}}},
				{ID: "exit", Kind: types.WriteBehaviorCommandResult, Source: types.WriteBehaviorContractSourcePlanningOnlyUngrounded, Operator: types.WriteBehaviorOpSatisfies,
					CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandExitCode, WorkingDir: ".", Argv: []string{"python3", "value.py"}}},
			}
			ctx.Mutable.SetWriteAnalysisIR(&types.WriteAnalysisIR{Request: types.WriteRequestModel{BehaviorContracts: contracts}})
			change := map[string]any{"path": "value.py", "kind": "modify", "new_content": "n = 42\n", "rationale": "set the value"}
			params := map[string]any{"request": "fix value", "summary": "set the value", "changes": []any{change}}
			probes := []any{map[string]any{"id": "call", "language": "python", "code": "import value\nassert value.n == 42", "changed_symbol_refs": []string{"path:value.py"}, "contract_refs": []string{tc.ref}}}
			switch tc.lane {
			case "probe":
				params["verification_probes"] = probes
			case "local":
				change["verification_probes"] = probes
			case "method":
				params["project_test_observations"] = []any{map[string]any{"id": "obs", "test_path": "test_value.py", "assertion_suite": "test_value", "assertion_id": "test_value", "contract_refs": []string{tc.ref}}}
			}
			wire, err := json.Marshal(params)
			if err != nil {
				t.Fatal(err)
			}
			result, err := (&EmitChangePlan{}).Execute(ctx, wire)
			if err != nil {
				t.Fatal(err)
			}
			if tc.reason == "" {
				if !result.Success || ctx.Mutable.ChangePlan() == nil {
					t.Fatalf("ordinary assertion rejected: %s", result.Summary)
				}
				return
			}
			pack, ok := types.PlanRepairPackFromToolResult(result)
			if result.Success || !ok || pack.ReasonCode != tc.reason || ctx.Mutable.ChangePlan() != nil ||
				!strings.Contains(result.Summary, "independent command") || !strings.Contains(result.Summary, "[value]") {
				t.Fatalf("wrong reference ownership: success=%v reason=%s %s", result.Success, pack.ReasonCode, result.Summary)
			}
		})
	}
}
