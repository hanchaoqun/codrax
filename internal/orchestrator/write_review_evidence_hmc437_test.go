package orchestrator

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Run a real file-selected suite with a wrong declared method identity. The
// execution counts, but the missing assertion must survive both review lanes.
func TestHMC437ReviewDispatch(t *testing.T) {
	f, run, _ := commandSource404(t, "exact")
	o, p := f.o, f.source
	ctx := o.busCtx
	auth, err := tool.ParseReviewedCommand(`[".","python3","-c","from value import increment; print(increment(7))"]`)
	if err != nil {
		t.Fatal(err)
	}
	ctx.Ctx = auth.Bind(context.Background())
	work := []string{"a", "b", "c", "d"}
	p.BehaviorContracts[0].ID = work[0]
	for _, id := range work[1:] {
		c := p.BehaviorContracts[0]
		c.ID = id
		p.BehaviorContracts = append(p.BehaviorContracts, c)
	}
	p.ProjectTestObservations = []types.ProjectTestObservation{{ID: "existing", TestPath: "test_value.py",
		AssertionSuite: "test_value.OtherTest", AssertionID: "test_increment", ContractRefs: []string{work[0]}}}
	f.ir.Request.BehaviorContracts = p.BehaviorContracts
	ctx.Mutable.SetWriteAnalysisIR(f.ir)
	ctx.Mutable.SetChangePlan(p)
	if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
		t.Fatal(err)
	}
	controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
	report := ctx.Mutable.ChangeReport()
	if report == nil || !report.Passed || report.IndependentExecution == nil || len(report.ExistingTestExecutions) != 1 {
		t.Fatal("missing native test or command execution")
	}
	source := &run.Batches[0]
	source.VerifyRef = o.publishChangeReportSnapshot(report).ReportID
	source.Attempts = append(source.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: source.VerifyRef})
	ctx.Mutable.SetWriteWorkflowRun(run)
	before := types.BuildVerificationProofLedger(p, report, nil)
	check := func(stage string, rows []string) {
		t.Helper()
		var refs []string
		for _, row := range rows {
			if c, ok := types.ParseProofBehaviorCriterion(row); ok {
				refs = append(refs, c.Ref)
			}
		}
		slices.Sort(refs)
		if len(rows) != 4 || !slices.Equal(refs, work) {
			t.Errorf("%s review should cover each of four contracts: %q", stage, rows)
		}
	}
	ordinary := impactObligationRepairFollowupBatch(run, run.ActiveBatchID, p, report)
	if ordinary == nil || ordinary.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly {
		t.Fatal("no verify-only ordinary review")
	}
	check("ordinary", ordinary.SuccessCriteria)
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, passed)
	active, ok := activeWorkflowBatch(run)
	if err != nil || !appended || !ok || active.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly {
		t.Fatalf("no verify-only cumulative review: %v", err)
	}
	check("cumulative", active.SuccessCriteria)
	if before.UncoveredCount == 0 || !reflect.DeepEqual(before, types.BuildVerificationProofLedger(p, report, nil)) {
		t.Fatal("dispatch changed the proof ledger")
	}
	review := runReview404(t, o)
	if review.IndependentExecution == nil || review.IndependentExecution.InvocationID != report.IndependentExecution.InvocationID ||
		reconcileProofFollowupVerifyOutcome(run, p, review, passed).Kind != writeflow.VerifyOutcomeVerificationIncomplete {
		t.Fatal("lost command receipt or granted unobserved assertions")
	}
}

func TestHMC437ReviewSeats(t *testing.T) {
	p := &types.ChangePlan{TargetPaths: []string{"a.py", "b.py"}}
	for _, ref := range []string{"a", "b", "c", "d", "e"} {
		p.BehaviorContracts = append(p.BehaviorContracts, types.WriteBehaviorContract{
			ID: ref, Kind: types.WriteBehaviorObservable, Source: "write_analyzer", Required: true,
			Operator: types.WriteBehaviorOpEquals, Expected: "1",
		})
	}
	main := func(ref string) impactRepairQueueItem {
		return impactRepairQueueItem{ID: ref, Kind: "behavior_contract", ContractRef: ref,
			Source: "verification_proof_ledger", Code: "behavior_contract_observation_missing",
			EvidenceRef: "change_plan_behavior_contract", Paths: []string{"a.py", "b.py"},
			CoverageStatus: impactCoverageUnverified, Priority: 10}
	}
	a, b, c, d, e := main("a"), main("b"), main("c"), main("d"), main("e")
	native := a
	native.ID, native.Code = "method", types.VerificationProjectTestAssertionNotObservedReasonCode
	native.EvidenceRef = "project_test_observation:project_test_contract_refs"
	for _, pair := range [][]impactRepairQueueItem{{a, native}, {native, a}} {
		first := pair[0]
		first.Priority = 2
		items := []impactRepairQueueItem{first, b, c, d, pair[1], e}
		before := slices.Clone(items)
		chosen := native
		chosen.Priority = first.Priority
		if got := reviewSeats(p, items); !reflect.DeepEqual(got, []impactRepairQueueItem{chosen, b, c, d}) || !reflect.DeepEqual(items, before) {
			t.Errorf("first=%s: diagnostic or review position lost: %+v", first.ID, got)
		}
	}
	for _, change := range []func(*impactRepairQueueItem){
		func(i *impactRepairQueueItem) { i.Source = "verification_confidence" },
		func(i *impactRepairQueueItem) { i.Code = "unknown" },
		func(i *impactRepairQueueItem) { i.EvidenceRef = "other" },
		func(i *impactRepairQueueItem) { i.ContractRef = "b" },
		func(i *impactRepairQueueItem) { i.Paths = []string{"a.py"} },
		func(i *impactRepairQueueItem) { i.RelatedPath = "other.py" },
		func(i *impactRepairQueueItem) { i.Symbol = "specific" },
		func(i *impactRepairQueueItem) { i.ProbeLanguage = "python" },
		func(i *impactRepairQueueItem) { i.CoverageStatus = impactCoverageUnavailable },
	} {
		for _, pos := range []int{0, 1} {
			items := []impactRepairQueueItem{a, native}
			change(&items[pos])
			if got := reviewSeats(p, items); !reflect.DeepEqual(got, items) {
				t.Errorf("collapsed distinct items: %+v => %+v", items, got)
			}
		}
	}
	alias := a
	alias.Code, alias.EvidenceRef = types.VerificationProbeMissingRequiredContractReasonCode, "verification_probe:probe_contract_refs"
	if got := reviewSeats(p, []impactRepairQueueItem{alias, native}); len(got) != 2 {
		t.Errorf("missing primary obligation: %+v", got)
	}
	for _, items := range [][]impactRepairQueueItem{{a, alias, native}, {native, alias, a}, {alias, native, a}} {
		if got := reviewSeats(p, items); !reflect.DeepEqual(got, []impactRepairQueueItem{native}) {
			t.Errorf("lost diagnostic among producer aliases: %+v", got)
		}
	}
	wide := *p
	wide.TargetPaths = []string{"a.py", "b.py", "c.py", "d.py", "e.py"}
	truncated := []impactRepairQueueItem{a, native}
	for i := range truncated {
		truncated[i].Paths = planSourceRepairPaths(&wide, 4)
	}
	if got := reviewSeats(&wide, truncated); !reflect.DeepEqual(got, truncated) {
		t.Errorf("truncated scope was treated as exact: %+v", got)
	}
	p.BehaviorContracts[0].Required = false
	if got := reviewSeats(p, []impactRepairQueueItem{a, native}); len(got) != 2 {
		t.Errorf("collapsed non-required observations: %+v", got)
	}
	p.BehaviorContracts[0].Required = true
	p.BehaviorContracts[0].CommandObservation = &types.WriteCommandObservation{Channel: types.WriteCommandStdout}
	if got := reviewSeats(p, []impactRepairQueueItem{a, native}); len(got) != 2 {
		t.Errorf("collapsed a command and method diagnostic: %+v", got)
	}
}
