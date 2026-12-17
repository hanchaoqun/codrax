package orchestrator

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Exercise both queues. The first is over a synthetic cumulative diff. The
// second has a fresh verifier report and must not feed old command obligations
// to a test/probe author. Neither queue is authority to execute the command.
func TestHMC404CumulativeCommandReview(t *testing.T) {
	const (
		observed = "independent_command_observed"
		unproven = "independent_command_assertion_unverified"
		missing  = "independent_command_execution_not_observed"
	)
	for _, tc := range []struct {
		name, stdout, exit string
	}{
		{"exact", observed, observed},
		{"all-satisfied", observed, observed},
		{"comparator", unproven, observed},
		{"only-comparator", unproven, observed},
		{"missing", missing, missing},
		{"bad-seal", missing, missing},
		{"stale-criteria", observed, observed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, run, report := commandSource404(t, tc.name)
			o, p := f.o, f.source
			onlyComparator := tc.name == "only-comparator"
			nativeObserved := onlyComparator || tc.name == "all-satisfied"
			checkLedger := func(r *types.ChangeReport) {
				t.Helper()
				seen := map[string]string{}
				for _, row := range types.BuildVerificationProofLedger(p, r, nil).Obligations {
					if row.Source == "change_plan_behavior_contract" {
						seen[row.ContractRef] = row.ReasonCode
						if (row.ContractRef == "out" || row.ContractRef == "exit") &&
							(row.Status == types.VerificationProofLedgerItemCovered) != (row.ReasonCode == observed) {
							t.Fatalf("inconsistent %s ledger: %s (%s)", row.ContractRef, row.Status, row.ReasonCode)
						}
					}
				}
				if seen["out"] != tc.stdout || seen["exit"] != tc.exit ||
					types.BehaviorContractRefHasVerificationWitness(p, r, "increment-result") != nativeObserved {
					t.Fatalf("wrong execution or contract authority: %v", seen)
				}
			}
			checkLedger(report)
			passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
			appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, passed)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "all-satisfied" {
				if appended {
					active, _ := activeWorkflowBatch(run)
					t.Fatalf("completed delivery reopened for review: %q", active.SuccessCriteria)
				}
				return
			}
			if !appended && onlyComparator {
				return // No executable follow-up is necessary for a comparison alone.
			}
			active, ok := activeWorkflowBatch(run)
			if !appended || !ok || active.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly {
				t.Fatalf("missing cumulative verify-only review: %v", active.SuccessCriteria)
			}
			for _, row := range active.SuccessCriteria {
				fields := strings.Fields(row)
				stdout, exit := slices.Contains(fields, "contract_ref=out"), slices.Contains(fields, "contract_ref=exit")
				if !stdout && !exit {
					continue
				}
				if tc.stdout == missing {
					if !slices.Contains(fields, "code="+missing) {
						t.Errorf("untrusted command credited: %q", row)
					}
				} else if exit || tc.stdout != unproven || !slices.Contains(fields, "code="+unproven) {
					t.Errorf("cumulative review lost the source observation: %q", row)
				}
			}
			if tc.name == "stale-criteria" {
				// A restored verify-only batch may have been queued before
				// receipt-aware cumulative review was available.
				batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
				batch.SuccessCriteria = append(batch.SuccessCriteria,
					"impact_obligation=legacy kind=behavior_contract code="+missing+" contract_ref=out verification_probe_required=true")
				o.busCtx.Mutable.SetWriteWorkflowRun(run)
			}
			review := runReview404(t, o)
			original, got := report.IndependentExecution, review.IndependentExecution
			if tc.stdout == missing {
				if got != nil {
					t.Fatal("verify-only review recovered an unauthorized invocation")
				}
			} else if got == nil || got.InvocationID != original.InvocationID ||
				!got.ObservedAt.Equal(original.ObservedAt) || got.Seal == original.Seal {
				t.Fatal("verify-only review did not retain the original invocation")
			}
			checkLedger(review)
			outcome := reconcileProofFollowupVerifyOutcome(run, p, review, passed)
			if outcome.Kind != writeflow.VerifyOutcomeVerificationIncomplete {
				t.Fatal("review erased a remaining obligation")
			}
			batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
			batch.Status = types.WriteWorkflowBatchComplete
			batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "unverified", ReasonCode: outcome.ReasonCode, PlanID: p.ID})
			o.busCtx.Mutable.SetWriteWorkflowRun(run)
			next, route := o.verificationProofPlanningFollowupDecision(run, p, review)
			if onlyComparator {
				if route {
					t.Errorf("comparison-only debt dispatched to a probe author: %q", next.SuccessCriteria)
				}
				return
			}
			if !route {
				t.Fatal("lost the independent registration opportunity")
			}
			found := false
			for _, row := range next.SuccessCriteria {
				fields := strings.Fields(row)
				found = found || slices.Contains(fields, "contract_ref=increment-result")
				if slices.Contains(fields, "contract_ref=out") || slices.Contains(fields, "contract_ref=exit") {
					t.Errorf("command channel dispatched for registration/probing: %q", row)
				}
			}
			if !found {
				t.Errorf("missing implementable follow-up: %q", next.SuccessCriteria)
			}
		})
	}
}

func commandSource404(t *testing.T, scenario string) (controllerRegistrationFixture, *types.WriteWorkflowRun, *types.ChangeReport) {
	t.Helper()
	f := newControllerRegistrationFixtureForDelivery(t, "slice-1")
	o, p := f.o, f.source
	ctx := o.busCtx
	ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
	argv := []string{"python3", "-c", "from value import increment; print(increment(7))"}
	if scenario != "missing" {
		wire, _ := json.Marshal(append([]string{"."}, argv...))
		auth, err := tool.ParseReviewedCommand(string(wire))
		if err != nil {
			t.Fatal(err)
		}
		ctx.Ctx = auth.Bind(context.Background())
	}
	compare := scenario == "comparator" || scenario == "only-comparator"
	out := types.WriteBehaviorContract{ID: "out", Kind: types.WriteBehaviorStdout, Source: "write_analyzer",
		Required: true, Polarity: types.WriteBehaviorPolarityExpected, Operator: types.WriteBehaviorOpEquals, Expected: "8\n",
		CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandStdout, WorkingDir: ".", Argv: argv}}
	if compare {
		out.Comparator = &types.WriteBehaviorComparator{Subject: "integer result", Operator: types.WriteBehaviorOpEquals,
			Expected: "8", Relation: types.WriteBehaviorComparatorSameAs, EvidenceRef: "value.py:2"}
	}
	p.BehaviorContracts = append(p.BehaviorContracts, out, types.WriteBehaviorContract{
		ID: "exit", Kind: types.WriteBehaviorCommandResult, Source: "write_analyzer", Required: true,
		Polarity: types.WriteBehaviorPolarityExpected, Operator: types.WriteBehaviorOpSatisfies,
		CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandExitCode, WorkingDir: ".", Argv: argv}})
	if scenario == "only-comparator" || scenario == "all-satisfied" {
		p.ProjectTestObservations = []types.ProjectTestObservation{{ID: "existing", TestPath: "test_value.py",
			AssertionSuite: "test_value.ValueTest", AssertionID: "test_increment", ContractRefs: []string{"increment-result"}}}
	}
	f.ir.Request.BehaviorContracts = p.BehaviorContracts
	ctx.Mutable.SetWriteAnalysisIR(f.ir)
	ctx.Mutable.SetChangePlan(p)
	if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
		t.Fatal(err)
	}
	// Use the fixture's actual source apply, before its prearranged
	// registration batch. The controller must select its own follow-up.
	run := ctx.Mutable.WriteWorkflowRun()
	run.Batches, run.ProgressLedger = run.Batches[:1], nil
	source := &run.Batches[0]
	run.ActiveBatchID = source.ID
	source.Attempts[0].ArtifactRef = f.head
	ctx.Mutable.SetWriteWorkflowRun(run)
	controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
	report := ctx.Mutable.ChangeReport()
	if report == nil {
		t.Fatal("missing real source report")
	}
	original := report.IndependentExecution
	if !report.Passed || (original == nil) != (scenario == "missing") ||
		original != nil && (original.AppliedCommitSHA != f.head || string(original.Stdout) != "8\n" || original.ExitCode != 0) {
		t.Fatal("source verification did not produce the expected real execution")
	}
	if scenario == "bad-seal" {
		original.Seal = "invalid" // Previously satisfied confidence must not survive.
	}
	snapshot := o.publishChangeReportSnapshot(report)
	if snapshot == nil {
		t.Fatal("missing durable source report")
	}
	source.VerifyRef = snapshot.ReportID
	source.Attempts = append(source.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: snapshot.ReportID})
	ctx.Mutable.SetWriteWorkflowRun(run)
	return f, run, report
}

func runReview404(t *testing.T, o *Orchestrator) *types.ChangeReport {
	t.Helper()
	ctx := o.busCtx
	o.controllerWriteStageFn = func(stage types.PipelineStage, steps *int) (*agent.StageOutput, error) {
		if stage != types.StageVerify {
			t.Fatalf("unexpected stage %s", stage)
		}
		*steps++
		result := controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
		return &agent.StageOutput{ToolResults: []types.ToolResult{result}}, nil
	}
	if err := o.runControllerVerifyBatch(new(int)); err != nil {
		t.Fatal(err)
	}
	review := ctx.Mutable.ChangeReport()
	if review == nil || !review.Passed {
		t.Fatal("missing real verify-only review")
	}
	return review
}
