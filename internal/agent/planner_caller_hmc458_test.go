package agent

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC458CallerPlannerDispatch(t *testing.T) {
	const first = "current.py::adjust(-3)"
	const second = "current.py::scale(7)"
	const missing = "impact_obligation=verification-proof-ledger:caller:" + second + " kind=caller_observation code=caller_observation_missing path=current.py verification_probe_required=true evidence_ref=verification_probe source=verification_proof_ledger"
	const assertion = "impact_obligation=verification-proof-ledger:required_behavior_contract\x00result kind=behavior_contract code=behavior_contract_observation_missing paths=current.py contract_ref=result verification_probe_required=true source=verification_proof_ledger"
	for _, tc := range []struct {
		name, row string
		want      int
	}{
		{"initial", "", 2},
		{"assertion_only", assertion, 0},
		{"same_file_only_second", missing, 1},
		{"reordered", strings.Replace(missing, "kind=caller_observation code=caller_observation_missing", "code=caller_observation_missing kind=caller_observation", 1), 1},
		{"ambiguous", strings.Replace(missing, "_missing", "_ambiguous", 1), 0},
		{"duplicate", missing + " code=caller_observation_missing", 0},
		{"mixed_carriers", missing + " contract_ref=result", 0},
		{"wrong_source", strings.Replace(missing, "source=verification_proof_ledger", "source=other", 1), 0},
		{"wrong_path", strings.Replace(missing, "path=current.py", "path=old.py", 1), 0},
		{"wrong_signature", strings.Replace(missing, "(7)", "(8)", 1), 0},
		{"no_probe", strings.Replace(missing, "required=true", "required=false", 1), 0},
		{"stale_dispatch", missing, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mu := currentBatchPromptFixture()
			ir := mu.WriteAnalysisIR()
			ir.Request.RawRequest = "call adjust with -3 and call scale with 7. " + missing
			ir.Request.Constraints = []types.WriteConstraint{
				{Kind: "observe_call", Target: first, Note: "call adjust with -3"},
				{Kind: "observe_call", Target: second, Note: "call scale with 7"},
			}
			ir.Request.BehaviorContracts = []types.WriteBehaviorContract{{
				ID: "result", Kind: types.WriteBehaviorObservable, Required: true,
				Operator: types.WriteBehaviorOpReturns, Subject: first, Expected: "12", Source: "write_analyzer",
			}}
			mu.SetWriteAnalysisIR(ir)
			run := mu.WriteWorkflowRun()
			run.Batches[0].SuccessCriteria = []string{strings.Replace(missing, second, first, 1)}
			run.Batches[1].SuccessCriteria = []string{tc.row}
			run.ProgressLedger = []types.WriteWorkflowProgress{{BatchID: "batch-1", ReasonCode: "verification_proof_followup_requested",
				FollowupBatchID: "proof-2", Stage: string(types.StageWriteController), Status: "progress"}}
			switch tc.name {
			case "initial":
				run = nil
			case "stale_dispatch":
				run.ProgressLedger[0].FollowupBatchID = "other"
			}
			mu.SetWriteWorkflowRun(run)
			before := b1122JSON(t, []any{mu.WriteAnalysisIR(), mu.WriteWorkflowRun()})
			bus := &types.BusContext{Mutable: mu, RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Mode: types.ModeApply}
			registry := tool.NewRegistry()
			tool.RegisterDefaults(registry)
			capture := &traceTeachingCaptureLLM{stop: errors.New("capture only")}
			planner := NewPlannerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1})
			_, err := planner.Execute(ctxbuilder.BuildAgentContext(bus, types.AgentPlanner, types.StagePlan), traceTeachingSkill(t, "change-plan-skill"))
			if !errors.Is(err, capture.stop) || capture.calls != 1 {
				t.Fatalf("missing initial request: %v", err)
			}
			var b strings.Builder
			for _, row := range capture.messages {
				b.WriteString(row.Content)
			}
			got := b.String()
			const action = "directly import and call once"
			if n := strings.Count(got, action); n != tc.want {
				t.Errorf("caller execution guidance: got %d, want %d", n, tc.want)
			}
			if tc.want < 2 && (!strings.Contains(got, "Do not replay "+first) || strings.Contains(got, "retain a separately requested direct call")) {
				t.Error("caller replay still suggested for an assertion, unknown state or other function")
			}
			if tc.want == 1 {
				_, after, _ := strings.Cut(got, action)
				if line, _, _ := strings.Cut(after, "\n"); !strings.Contains(line, second) || strings.Contains(line, first) {
					t.Error("lost the separate missing caller")
				}
			}
			if !strings.Contains(got, "required contract_refs for a verified close: result") || !bytes.Equal(before, b1122JSON(t, []any{mu.WriteAnalysisIR(), mu.WriteWorkflowRun()})) {
				t.Fatal("planning advice changed requirements or durable state")
			}
		})
	}
}
