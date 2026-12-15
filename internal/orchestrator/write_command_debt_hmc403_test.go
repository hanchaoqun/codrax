package orchestrator

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC403CommandDebtOnFallback(t *testing.T) {
	const fragment = "calc --value 'one two'"
	const request = "Run " + fragment + "，then verify a direct function call."
	for _, tc := range []string{"fallback", "later_success", "echo_only", "prior_turn", "duplicate", "unrelated_failure"} {
		t.Run(tc, func(t *testing.T) {
			objective := request
			if tc == "echo_only" {
				objective = "Verify a direct function call."
			}
			if tc == "duplicate" {
				objective += " " + request
			}
			mu := types.NewMutableState(objective)
			emit := func(valid bool) types.ToolResult {
				payload := map[string]any{
					"raw_request":         request,
					"task":                map[string]any{"summary": "Verify caller behavior"},
					"risk":                map[string]string{"overall": "low"},
					"behavior_contracts":  []map[string]any{{"id": "client-choice", "kind": "stdout", "expected": "invented", "required": true}, {"id": "behavior", "kind": "observable"}},
					"command_invocations": []map[string]any{{"argv": []string{"calc", "--value", "one two"}, "working_dir": "untrusted", "stdout_contract_ref": "client-choice"}},
				}
				if valid {
					delete(payload, "command_invocations")
					delete(payload, "behavior_contracts")
				} else {
					// Caller behavior is not another process outcome.
					payload["constraints"] = []map[string]string{{"kind": "unresolved_command_request", "target": "behavior", "note": "verify a direct function call"}}
				}
				wire, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				result, err := (&tool.EmitWriteAnalysis{}).Execute(&types.BusContext{Mutable: mu, Mode: types.ModeApply}, wire)
				if err != nil || result.Success != valid {
					t.Fatalf("emit success=%v err=%v: %s", result.Success, err, result.Summary)
				}
				return result
			}
			calls := 0
			analyzer := func(ctx *types.AgentContext, _ *skill.Config) (*agent.StageOutput, error) {
				calls++
				if calls == 2 && tc == "later_success" {
					return &agent.StageOutput{ToolResults: []types.ToolResult{emit(true)}}, nil
				}
				out := &agent.StageOutput{Error: "write_analyzer emit rejected"}
				if calls == 1 && tc != "unrelated_failure" && tc != "prior_turn" {
					r := emit(false)
					// No parsing of the diagnostic text. Duplicate observations must coalesce.
					r.Summary = "rejected"
					out.ToolResults = []types.ToolResult{r, r}
				}
				return out, nil
			}
			ar, sr, sar := buildRegistries(map[types.AgentName]func(*types.AgentContext, *skill.Config) (*agent.StageOutput, error){types.AgentWriteAnalyzer: analyzer})
			o := New(types.PipelineSettings{}, ar, sr, sar)
			o.busCtx = &types.BusContext{Mutable: mu, Mode: types.ModeApply, AnalysisIR: dagIR(types.AnswerContract{Language: "en"})}
			if tc == "prior_turn" {
				o.busCtx.ToolResults = []types.ToolResult{emit(false)}
			}
			if _, err := o.runWriteAnalyzePhase(); err != nil || calls != 2 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			ir := mu.WriteAnalysisIR()
			if ir == nil {
				t.Fatal("no write analysis")
			}
			cc := ir.Request.BehaviorContracts
			if tc != "fallback" {
				if len(cc) != 0 {
					t.Fatalf("leaked failed/stale command: %+v", cc)
				}
				return
			}
			if len(cc) != 1 || !types.IsHardRequiredWriteBehaviorContract(cc[0]) {
				t.Fatalf("missing pending command after exhausted retry: %+v", cc)
			}
			c := cc[0]
			obs := c.CommandObservation
			if obs == nil || obs.UnresolvedRequestQuote != fragment || obs.Channel != types.WriteCommandUnspecified || len(obs.Argv) != 0 || obs.WorkingDir != "" || obs.SpecID() != "" || c.Expected != "" || c.ID == "client-choice" {
				t.Fatalf("rejection conferred authority: %+v %+v", c, obs)
			}
			plan := &types.ChangePlan{ID: "source", BehaviorContracts: cc}
			report := &types.ChangeReport{PlanID: plan.ID, Passed: true, Channel: types.ChangeReportChannelPostApplyVerify}
			ledger := types.BuildVerificationProofLedger(plan, report, nil)
			if ledger.State == types.VerificationProofLedgerVerified || ledger.UncoveredCount == 0 || types.BehaviorContractRefHasVerificationWitness(plan, report, c.ID) {
				t.Fatalf("false closure: %+v", ledger)
			}
			if wire, err := tool.UnbindWriteRequestedInvocationsForRetry(cc, ir.Request.Constraints...); err != nil || len(wire) != 0 {
				t.Fatalf("retry invented command %s: %v", wire, err)
			}
		})
	}
}

func TestHMC403CommandDebtDispatchBoundary(t *testing.T) {
	result := types.ToolResult{ToolName: "emit_write_analysis"}
	for i := 0; i <= types.MaxWriteBehaviorContracts; i++ {
		result.UnresolvedCommandMentions = append(result.UnresolvedCommandMentions, fmt.Sprintf("cmd %03d", i))
	}
	raw, err := json.Marshal(result)
	if err != nil || strings.Contains(string(raw), "cmd 001") {
		t.Fatalf("runtime ticket leaked: %s, %v", raw, err)
	}
	req := types.WriteRequestModel{RawRequest: strings.Join(result.UnresolvedCommandMentions, "\n")}
	var gaps writeAnalysisCommandGaps
	gaps.collect([]types.ToolResult{result})
	gaps.attach(&req)
	if len(req.BehaviorContracts) != types.MaxWriteBehaviorContracts || len(req.Constraints) != len(req.BehaviorContracts) || req.Task.Summary == "" {
		t.Fatal("silent truncation or orphaned references")
	}
}
