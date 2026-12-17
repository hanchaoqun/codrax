package orchestrator

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Exercise the emitter and the same calibration used by the live controller.
// No subprocess is started here: the source-bound report is tested independently.
func TestHMC399ReviewedCommandCalibration(t *testing.T) {
	const testPath = "tests/test_existing.py"
	const cmd = "python3 -c 'print(42)'"
	const request = "Keep existing checks. Separately report output and status from `" + cmd + "`."
	const review = `[".","python3","-c","print(42)"]`
	for _, tc := range []struct {
		name, auth, objective, exit, op string
		keep, compare                   bool
	}{
		{"report", review, request, "", "satisfies", true, false},
		{"standalone", review, request, "", "satisfies", true, false},
		{"standalone_echo", review, "Use the existing checks only.", "", "satisfies", false, false},
		{"predicted", review, request, "0", "equals", true, true},
		{"explicit", review, request + " Require exit 3.", "3", "equals", true, true},
		{"explicit_unrelated", review, request + " Require exit 17.", "17", "equals", true, true},
		{"program_digit", review, request, "3", "equals", true, true},
		{"wrong_directory", `["pkg","python3","-c","print(42)"]`, request, "0", "equals", false, false},
		{"wrong_vector", `[".","python3","-c","print(42)",""]`, request, "0", "equals", false, false},
		{"absent_review", "", request, "0", "equals", false, false},
		{"echo_only", review, "Run the tests.", "0", "equals", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, testPath)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("assert True\n"), 0600); err != nil {
				t.Fatal(err)
			}
			bus := &types.BusContext{Mutable: types.NewMutableState(tc.objective), RepoRoot: root, WorkDir: root, Mode: types.ModeApply, Ctx: context.Background()}
			if tc.auth != "" {
				review, err := tool.ParseReviewedCommand(tc.auth)
				if err != nil {
					t.Fatal(err)
				}
				bus.Ctx = review.Bind(bus.Ctx)
			}
			result, err := (&tool.ReadFile{}).Execute(bus, []byte(`{"path":"tests/test_existing.py"}`))
			if err != nil || !result.Success {
				t.Fatal(err, result.Summary)
			}
			bus.Mutable.AppendDispatchToolResult(result)
			raw := map[string]any{
				"raw_request": request,
				"task":        map[string]string{"summary": "repair a calculation"},
				"risk":        map[string]string{"overall": "low"},
				"constraints": []types.WriteConstraint{{Kind: types.WriteConstraintRunExistingTest, Target: testPath}},
				"behavior_contracts": []map[string]any{
					{"id": "output", "kind": "stdout", "operator": "satisfies", "expected": "", "subject": "print result", "required": true},
					{"id": "status", "kind": "command_result", "operator": tc.op, "expected": tc.exit, "subject": "process exit", "required": true},
					{"id": "ordinary", "kind": "observable", "operator": "satisfies", "expected": "unrelated claim", "required": true},
				},
				"command_invocations": []map[string]any{{"working_dir": ".", "argv": []string{"python3", "-c", "print(42)"}, "stdout_contract_ref": "output", "exit_code_contract_ref": "status"}},
			}
			if tc.name == "standalone" || tc.name == "standalone_echo" {
				delete(raw, "constraints")
			}
			wire, err := json.Marshal(raw)
			if err != nil {
				t.Fatal(err)
			}
			emitted, err := (&tool.EmitWriteAnalysis{}).Execute(bus, wire)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "echo_only" {
				if emitted.Success || bus.Mutable.WriteAnalysisIR() != nil {
					t.Fatal("model echo supplied authority")
				}
				return
			}
			if !emitted.Success {
				t.Fatal(emitted.Summary)
			}
			original := bus.Mutable.WriteAnalysisIR()
			before, _ := json.Marshal(original)
			ir, _ := repairWriteAnalysisIRQualityInRun(bus, original)
			after, _ := json.Marshal(original)
			if !reflect.DeepEqual(before, after) || writeAnalysisIRQualityRejectionInRun(bus, ir) != "" {
				t.Fatal("mutated original or rejected repaired IR")
			}
			again, repairs := repairWriteAnalysisIRQualityInRun(bus, ir)
			if len(repairs) > 0 || !reflect.DeepEqual(again, ir) {
				t.Fatal("calibration not idempotent")
			}
			cs := ir.Request.BehaviorContracts
			if len(cs) != 3 || types.IsHardRequiredWriteBehaviorContract(cs[2]) || !types.IsPlanningOnlyWriteBehaviorContract(cs[2]) {
				t.Fatal("ordinary proposal gained proof authority")
			}
			if types.IsHardRequiredWriteBehaviorContract(cs[0]) != tc.keep || types.IsHardRequiredWriteBehaviorContract(cs[1]) != tc.keep {
				t.Fatalf("observation scope lost or borrowed: %+v", cs)
			}
			if !tc.keep {
				return
			}
			if tc.compare {
				if cs[1].Operator != types.WriteBehaviorOpEquals || cs[1].Expected != tc.exit {
					t.Fatal("grounded comparison weakened")
				}
			} else if cs[1].Operator != types.WriteBehaviorOpSatisfies || cs[1].Expected != "" {
				t.Fatal("asserted a predicted exit")
			}
			if tc.name == "predicted" && writeAnalysisIRQualityRejection(ir) == "" {
				t.Fatal("the transient review was exported as generic assertion authority")
			}
			p := verificationDeliverySource()
			p.BehaviorContracts = cs
			p.WriteAnalysisIR = ir
			delivery, ok := types.ResolveVerificationDelivery(p)
			if !ok || !delivery.Valid() {
				t.Fatal("invalid fixture")
			}
			report := &types.ChangeReport{PlanID: p.ID, Channel: types.ChangeReportChannelPostApplyVerify, GeneratedAt: time.Now().UTC(), Passed: true}
			if !strings.Contains(types.RenderIndependentCommandResult(p, report, false), "No independent receipt") {
				t.Fatal("tests cannot sign command")
			}
			types.RecordIndependentExecution(p, report, delivery, "invocation", cs[0].CommandObservation.SpecID(), "/bin/python3", []byte("42\n"), nil, 7)
			covered := types.CoveredWriteBehaviorContractIDs(cs, types.EffectiveVerificationConfidence(p, report))
			if _, ok := covered["output"]; !ok {
				t.Fatal("stdout witness lost")
			}
			if _, ok := covered["status"]; ok != (tc.op == "satisfies") {
				t.Fatal("exit observation and comparison confused")
			}
			if got := types.RenderIndependentCommandResult(p, report, false); !strings.Contains(got, `stdout="42\n"`) || !strings.Contains(got, "exit_code=7") {
				t.Fatal(got)
			}
			if tc.name == "predicted" {
				// Matching the two assertions on the same generation must
				// be sufficient; a disagreement can't borrow either result.
				matched := &types.ChangeReport{PlanID: p.ID, Channel: types.ChangeReportChannelPostApplyVerify, GeneratedAt: report.GeneratedAt.Add(time.Second)}
				types.RecordIndependentExecution(p, matched, delivery, "matching", cs[0].CommandObservation.SpecID(), "/bin/python3", []byte("42\n"), nil, 0)
				if len(types.CoveredWriteBehaviorContractIDs(cs, types.EffectiveVerificationConfidence(p, matched))) != 2 {
					t.Fatal("matching command did not satisfy both channels")
				}
			}
		})
	}
}
