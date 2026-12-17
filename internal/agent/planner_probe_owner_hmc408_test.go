package agent

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC408PlannerIndependentInvocationOwner(t *testing.T) {
	for _, mode := range []string{"mixed", "ordinary", "unresolved", "planning_only"} {
		t.Run(mode, func(t *testing.T) {
			mu := types.NewMutableState("Call the API directly and report command results.")
			contracts := []types.WriteBehaviorContract{{
				ID: "caller", Kind: types.WriteBehaviorObservable, Required: true, Operator: types.WriteBehaviorOpEquals, Expected: "15", Source: "write_analyzer",
			}}
			if mode != "ordinary" {
				for _, ch := range []string{types.WriteCommandStdout, types.WriteCommandExitCode} {
					c := types.WriteBehaviorContract{ID: ch, Kind: types.WriteBehaviorStdout, Required: true,
						Operator: types.WriteBehaviorOpSatisfies, Source: "write_analyzer",
						CommandObservation: &types.WriteCommandObservation{Channel: ch, WorkingDir: "pkg", Argv: []string{"python3", "-m", "sample"}}}
					if ch == types.WriteCommandExitCode {
						c.Kind = types.WriteBehaviorCommandResult
					}
					switch mode {
					case "planning_only":
						c.Source = types.WriteBehaviorContractSourcePlanningOnlyUngrounded
					case "unresolved":
						c.CommandObservation = &types.WriteCommandObservation{Channel: ch, UnresolvedRequestQuote: "report command results"}
					}
					contracts = append(contracts, c)
				}
			}
			mu.SetWriteAnalysisIR(&types.WriteAnalysisIR{Request: types.WriteRequestModel{
				Task: types.WriteTask{Kind: types.WriteTaskBugfix, Scope: types.ScopeMicro}, BehaviorContracts: contracts,
			}})
			bus := &types.BusContext{Mutable: mu, RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Mode: types.ModeApply}
			registry := tool.NewRegistry()
			tool.RegisterDefaults(registry)
			capture := &traceTeachingCaptureLLM{stop: errors.New("capture only")}
			before := b1122JSON(t, mu.WriteAnalysisIR())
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
			if !strings.Contains(got, "required contract_refs for a verified close: caller\n") || !strings.Contains(got, "child process") {
				t.Error("lost the separate caller check or in-process observation boundary")
			}
			const marker = "Do not repeat the independent command"
			if n := strings.Count(got, marker); n > 1 || (n == 1) != (mode == "mixed") {
				t.Errorf("wrong current-generation command guidance count: %d", strings.Count(got, marker))
			}
			if mode == "mixed" {
				for _, want := range []string{"independent receipt only (not test or probe contract_refs): exit_code, stdout", "equivalent subprocess", "in-process", "expected_stdout"} {
					if !strings.Contains(got, want) {
						t.Errorf("missing %s", want)
					}
				}
			}
			if !bytes.Equal(before, b1122JSON(t, mu.WriteAnalysisIR())) || mu.ChangeReport() != nil || mu.ChangePlan() != nil {
				t.Error("planning advice changed proof state")
			}
		})
	}
}

func TestHMC408PlannerIndependentFollowupScope(t *testing.T) {
	mu := currentBatchPromptFixture()
	run := mu.WriteWorkflowRun()
	run.ProgressLedger = []types.WriteWorkflowProgress{{BatchID: "batch-1", ReasonCode: "verification_proof_followup_requested"}}
	run.Batches[1].SuccessCriteria = []string{"impact_obligation=b kind=behavior_contract contract_ref=out verification_probe_required=true source=verification_proof_ledger"}
	mu.SetWriteWorkflowRun(run)
	sha := strings.Repeat("a", 40)
	delivery := types.VerificationDeliverySnapshot{SourcePlanID: "source", AppliedCommitSHA: sha,
		PatchEffect: &types.PatchEffectRecord{PlanID: "source", RecordID: "dispatch-fixture", Source: "applied_commit", HeadRef: sha, DiffFingerprint: strings.Repeat("b", 64)}}
	contracts := []types.WriteBehaviorContract{{ID: "out", Kind: types.WriteBehaviorStdout, Required: true,
		CommandObservation: &types.WriteCommandObservation{WorkingDir: ".", Argv: []string{"example"}, Channel: types.WriteCommandStdout}}}
	root := t.TempDir()
	if err := mu.AuthorizeNativeTestRegistration(root, delivery, contracts, []string{"current.py"}); err != nil {
		t.Fatal(err)
	}
	for _, repo := range []string{root, t.TempDir()} {
		prompt := (&plannerEvaluator{}).BuildInitialInstruction(&types.AgentContext{Mutable: mu, Mode: types.ModeApply, RepoRoot: repo}, nil)
		if strings.Contains(prompt, "independent_command_receipt_required=true") != (repo == root) ||
			strings.Contains(prompt, "Do not repeat the independent command") != (repo == root) {
			t.Error("follow-up guidance should come from the active registration scope, even without an analyzer command")
		}
	}
}

func TestHMC408PlannerProbeRepairBoundToReport(t *testing.T) {
	for _, mode := range []string{"passed", "handoff", "detached", "other_plan", "dry_run", "unavailable", "other_reason", "expected_stdout", "stale_batch", "reset"} {
		t.Run(mode, func(t *testing.T) {
			mu := types.NewMutableState("unsupported_child_execution in request text alone is not a signal")
			mu.SetChangePlan(&types.ChangePlan{ID: "current"})
			now := time.Now()
			exec := &types.VerificationProbeExecutionReceipt{Version: 1, ExecutionID: "local", DefinitionSHA256: strings.Repeat("1", 64),
				InvocationSHA256: strings.Repeat("2", 64), RepositoryRoot: "/repo", Executable: "python3", Args: []string{"probe.py"}, WorkingDir: "/repo", StartedAt: now, FinishedAt: now}
			target := &types.VerificationProbeTargetExecutionReceipt{Version: 1, PlanID: "current", ProbeID: "call", Status: "unknown",
				ReasonCode: "unsupported_child_execution", InvocationBindingSHA256: types.VerificationProbeTargetInvocationSHA256(exec)}
			exec.TargetExecution = target
			report := &types.ChangeReport{PlanID: "current", Channel: types.ChangeReportChannelPostApplyVerify,
				ExecutedCommands: []types.ExecutedCommand{{Runner: "verification_probe", Framework: "python", Outcome: types.ExecutedCommandOutcomeExecuted, ProbeExecution: exec}}}
			switch mode {
			case "passed":
				report.Passed = true
			case "other_plan":
				report.PlanID, target.PlanID = "old", "old"
			case "dry_run":
				report.Channel = types.ChangeReportChannelPlannerProbe
			case "detached":
				exec.ExecutionID = "other"
			case "other_reason":
				target.ReasonCode = "unsupported_thread_execution"
			case "expected_stdout":
				report.ExecutedCommands[0].Outcome = types.ExecutedCommandOutcomeExpectedStdoutMissing
				exec.TargetExecution = nil
			}
			if mode == "handoff" || mode == "unavailable" || mode == "stale_batch" || mode == "reset" {
				h := types.BuildVerifyFailureHandoff(report, "active", 1, "", "")
				if mode == "stale_batch" || mode == "reset" {
					mu.SetChangePlan(nil)
					id := "current"
					if mode == "stale_batch" {
						id = "new"
					}
					mu.SetWriteWorkflowRun(&types.WriteWorkflowRun{ActiveBatchID: "active", Batches: []types.WriteWorkflowBatch{{ID: "active", PlanID: id}}})
				}
				if mode == "unavailable" {
					h.ReportEvidenceStatus = types.VerifyFailureReportEvidenceUnavailable
				}
				mu.SetVerifyFailureHandoff(h)
			} else {
				mu.SetChangeReport(report)
			}
			before := b1122JSON(t, []any{mu.ChangeReport(), mu.VerifyFailureHandoff()})
			got := (&plannerEvaluator{}).BuildInitialInstruction(&types.AgentContext{Mutable: mu, Mode: types.ModeApply}, nil)
			if strings.Contains(got, "Replace the child process") != (mode == "passed" || mode == "handoff" || mode == "reset") ||
				strings.Contains(got, "Check expected_stdout") != (mode == "expected_stdout") {
				t.Error("missing or misattributed runtime repair")
			}
			if !bytes.Equal(before, b1122JSON(t, []any{mu.ChangeReport(), mu.VerifyFailureHandoff()})) {
				t.Fatal("repair advice changed evidence")
			}
		})
	}
}
