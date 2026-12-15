package orchestrator

import (
	"context"
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

func TestHMC405ReviewBudgetBeforeTruncation(t *testing.T) {
	p := &types.ChangePlan{}
	var items []impactRepairQueueItem
	for _, ref := range []string{"out", "a", "b", "c", "d"} {
		c := types.WriteBehaviorContract{ID: ref, Kind: types.WriteBehaviorObservable, Required: true, Source: "write_analyzer", Operator: types.WriteBehaviorOpEquals, Expected: "8"}
		if ref == "out" {
			c.Kind = types.WriteBehaviorStdout
			c.CommandObservation = &types.WriteCommandObservation{Channel: types.WriteCommandStdout, WorkingDir: ".", Argv: []string{"run"}}
		}
		p.BehaviorContracts = append(p.BehaviorContracts, c)
		items = append(items, impactRepairQueueItem{ID: ref, Kind: "behavior_contract", Code: "behavior_contract_without_verify_coverage", EvidenceRef: ref, Source: "patch_review", Priority: 10})
	}
	got := reviewSeats(p, items)
	if len(got) != 4 || got[0].ContractRef != "a" || got[3].ContractRef != "d" || items[0].ContractRef != "" {
		t.Fatalf("unobserved command displaced actionable work or mutated the source: %+v", got)
	}
	items[0].Priority = 1
	if got := reviewSeats(p, items); got[0].ContractRef != "out" {
		t.Fatalf("priority inverted: %+v", got)
	}
	if got := reviewSeats(p, items[:4]); len(got) != 4 || got[0].ContractRef != "out" {
		t.Fatalf("missing command erased: %+v", got)
	}
	for _, mutate := range []func(*impactRepairQueueItem){
		func(i *impactRepairQueueItem) { i.Paths = []string{"other.py"} },
		func(i *impactRepairQueueItem) { i.ContractRef = "out" },
		func(i *impactRepairQueueItem) { i.Symbol = "other" },
		func(i *impactRepairQueueItem) { i.Source = "unknown" },
		func(i *impactRepairQueueItem) { i.Code = "unknown" },
		func(i *impactRepairQueueItem) { i.EvidenceRef = "other" },
	} {
		extra := items[1]
		mutate(&extra)
		got := reviewSeats(p, []impactRepairQueueItem{items[1], extra})
		if len(got) != 2 {
			t.Fatalf("distinct finding collapsed: %+v", extra)
		}
	}
}

func TestHMC405RegistrationDispatchIdentity(t *testing.T) {
	f := newControllerRegistrationFixture(t)
	f.register(t, "emit_change_plan")
	p := f.reload(t)
	run := f.o.busCtx.Mutable.WriteWorkflowRun()
	batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
	batch.Status = types.WriteWorkflowBatchPlanned
	if readOnlyProofEventFor(p).prefix != "native_test_registration" {
		t.Fatal("persisted project test registration reported as probe")
	}
	d, ok := f.o.controllerDecisionFromTypedStateAfterDispatchError(run)
	if !ok || d.Action != writeflow.ActionVerifyBatch || d.ReasonCode != "native_test_registration_verify_required" ||
		!workflowProgressHasReason(run.ProgressLedger, "controller_dispatch_recovered_native_test_registration_verify") {
		t.Fatalf("wrong recovery: %+v", d)
	}
	d = f.o.normalizeControllerTypedStateDecision(writeflow.WriteWorkflowDecision{Action: writeflow.ActionFinish}, run)
	if d.Action != writeflow.ActionVerifyBatch || d.ReasonCode != "native_test_registration_verify_required" ||
		!workflowProgressHasReason(run.ProgressLedger, "native_test_registration_verify_action_overridden") {
		t.Fatalf("wrong override: %+v", d)
	}
}

// A declared probe reference creates an impact target and a patch-review
// finding in addition to the proof ledger. Exercise the real cumulative
// queue with more aliases than the four authoring seats.
func TestHMC405CumulativeReviewSeats(t *testing.T) {
	f, run, _ := commandSource404(t, "exact")
	o, p := f.o, f.source
	ctx := o.busCtx
	auth, err := tool.ParseReviewedCommand(`[".","python3","-c","from value import increment; print(increment(7))"]`)
	if err != nil {
		t.Fatal(err)
	}
	ctx.Ctx = auth.Bind(context.Background())
	work := []string{"work-a", "work-b", "work-c", "work-d"}
	p.BehaviorContracts[0].ID = work[0]
	for _, id := range work[1:] {
		c := p.BehaviorContracts[0]
		c.ID = id
		p.BehaviorContracts = append(p.BehaviorContracts, c)
	}
	p.VerificationProbes = []types.VerificationProbe{{ID: "exercise", Language: "python", WorkingDir: ".",
		Code: "from value import increment\nprint(increment(7))", TimeoutSeconds: 10,
		ExpectedStdout: []string{"8"}, ContractRefs: append([]string{"out", "exit"}, work...)}}
	f.ir.Request.BehaviorContracts = p.BehaviorContracts
	ctx.Mutable.SetWriteAnalysisIR(f.ir)
	ctx.Mutable.SetChangePlan(p)
	if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
		t.Fatal(err)
	}
	controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
	report := ctx.Mutable.ChangeReport()
	if report == nil || !report.Passed || report.IndependentExecution == nil {
		t.Fatal("expected an independently observed command and successful verification")
	}
	snapshot := o.publishChangeReportSnapshot(report)
	b := &run.Batches[0]
	b.VerifyRef = snapshot.ReportID
	b.Attempts = append(b.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: snapshot.ReportID})
	ctx.Mutable.SetWriteWorkflowRun(run)
	view := o.buildCumulativePatchReviewPlan(run, report, nil)
	original := selectImpactRepairQueueItems(view, report, 0)
	var aliases int
	for _, item := range original {
		if item.EvidenceRef == "exit" || item.ContractRef == "exit" {
			aliases++
		}
	}
	if aliases < 4 {
		t.Fatal("fixture did not exercise all producers")
	}
	one := slices.DeleteFunc(slices.Clone(original), func(item impactRepairQueueItem) bool {
		return item.EvidenceRef != work[0] && item.ContractRef != work[0]
	})
	if seats := reviewSeats(view, one); len(seats) != 1 || seats[0].ContractRef != work[0] || !impactRepairQueueItemFromVerificationProof(seats[0]) {
		t.Fatalf("one proof dispatched more than once or sent as a code edit: %+v", seats)
	}
	for _, item := range o.reconcileCumulativeCommandRows(run, view, report, original) {
		if item.EvidenceRef == "exit" || item.ContractRef == "exit" {
			t.Errorf("satisfied command alias survived: %+v", item)
		}
	}
	passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
	appended, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, report, passed)
	active, ok := activeWorkflowBatch(run)
	if err != nil || !appended || !ok || active.ExecutionMode != types.WriteWorkflowBatchExecutionVerifyOnly {
		t.Fatalf("expected verify-only review, got %v, %v, %q %v", err, appended, active.ExecutionMode, active.SuccessCriteria)
	}
	check := func(criteria []string) {
		t.Helper()
		var got []string
		for _, row := range criteria {
			if c, ok := types.ParseProofBehaviorCriterion(row); ok {
				got = append(got, c.Ref)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, work) {
			t.Fatalf("expected one seat per unproven behavior, got %v: %q", got, criteria)
		}
	}
	check(active.SuccessCriteria)
	review := runReview404(t, o)
	if review.IndependentExecution == nil || review.IndependentExecution.InvocationID != report.IndependentExecution.InvocationID {
		t.Fatal("independent receipt lost during review")
	}
	outcome := reconcileProofFollowupVerifyOutcome(run, p, review, passed)
	if outcome.Kind != writeflow.VerifyOutcomeVerificationIncomplete {
		t.Fatal("probe output alone must not certify the business assertions")
	}
	batch := activeWorkflowBatchForUpdate(run, run.ActiveBatchID)
	batch.Status = types.WriteWorkflowBatchComplete
	batch.Attempts = append(batch.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "unverified", ReasonCode: outcome.ReasonCode, PlanID: p.ID})
	ctx.Mutable.SetWriteWorkflowRun(run)
	next, route := o.verificationProofPlanningFollowupDecision(run, p, review)
	if !route {
		t.Fatal("no actionable proof follow-up")
	}
	check(next.SuccessCriteria)
}
