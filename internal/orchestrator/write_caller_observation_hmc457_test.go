package orchestrator

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

func TestHMC457DirectCallProof(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		covered    bool
	}{
		{"missing", "", false},
		{"printed_prediction", "print(-6)", false},
		{"other_input", "print(previous(9))", false},
		{"duplicate", "print(previous(-5),previous(-5))", false},
		{"indirect", "def nested(): return previous(-5)\nnested()", false},
		{"actual", "result = previous(-5)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newControllerRegistrationSource(t, "slice-1", "def increment(value):\n    return value + 1\n\n\ndef previous(value):\n    return value - 1\n")
			o, p := f.o, f.source
			ctx := o.busCtx
			ctx.WorktreePath, ctx.PlanPath = ctx.RepoRoot, f.sourceRef
			run := ctx.Mutable.WriteWorkflowRun()
			run.Batches, run.ProgressLedger = run.Batches[:1], nil
			run.ActiveBatchID = run.Batches[0].ID
			run.Batches[0].Attempts[0].ArtifactRef = f.head
			ctx.Mutable.SetWriteWorkflowRun(run)
			req := &f.ir.Request
			req.RawRequest = "Please call previous with -5 once and report the actual return value."
			req.Constraints = []types.WriteConstraint{{Kind: "observe_call", Target: "value.py::previous(-5)", Note: req.RawRequest}}
			p.WriteAnalysisIR = f.ir
			if tc.code != "" {
				p.VerificationProbes = []types.VerificationProbe{{ID: "caller", Language: "python", WorkingDir: ".", ChangedSymbolRefs: []string{"path:value.py"}, Code: "from value import previous\n" + tc.code}}
			}
			ctx.Mutable.SetChangePlan(p)
			if err := types.WritePlanToFile(p, f.sourceRef); err != nil {
				t.Fatal(err)
			}
			ctx.Mutable.ResetChangeReport()
			r := runReview404(t, o)
			if got := types.RenderCallerObservations(p, r, true); strings.Contains(got, "previous(-5) = -6") != tc.covered {
				t.Fatalf("unexpected rendered receipt: %q", got)
			}
			if tc.covered {
				ctx.Mutable.ResetChangeReport()
				second := runReview404(t, o)
				both := types.BuildVerificationProofLedger(p, second, []types.VerificationProofArtifact{{Plan: p, Report: r}})
				if !hasCallerStatus(both, types.VerificationProofLedgerItemUnverified) {
					t.Fatal("second process mistaken for review of the same process")
				}
				old := *p.PatchEffect
				old.RecordID += "other"
				stale := *p
				stale.PatchEffect = &old
				if types.RenderCallerObservations(&stale, r, false) != "" {
					t.Fatal("stale observation reused")
				}
			}
			ledger := types.BuildVerificationProofLedger(p, r, []types.VerificationProofArtifact{{Plan: p, Report: r}})
			for _, row := range ledger.Obligations {
				if row.Kind != "caller_observation" {
					continue
				}
				if (row.Status == types.VerificationProofLedgerItemCovered) != tc.covered || (tc.covered && (!strings.Contains(row.Detail, "-6") || row.EvidenceRef == "")) {
					t.Fatalf("wrong caller proof: %+v", row)
				}
				if types.BehaviorContractRefHasVerificationWitness(p, r, "increment-result") {
					t.Fatal("call upgraded to assertion")
				}
				if tc.name == "missing" {
					ref := o.publishChangeReportSnapshot(r).ReportID
					b := &run.Batches[0]
					b.VerifyRef = ref
					b.Attempts = append(b.Attempts, types.WriteWorkflowAttempt{Kind: "verify", Status: "passed", PlanID: p.ID, ReportID: ref})
					ctx.Mutable.SetWriteWorkflowRun(run)
					passed := writeflow.VerifyAttemptOutcome{Kind: writeflow.VerifyOutcomeReportPassed, ReasonCode: "tests_passed"}
					if ok, err := o.appendCumulativePatchReviewFollowupIfNeeded(run, r, passed); err != nil || !ok {
						t.Fatalf("review unavailable: %v", err)
					}
					active, ok := activeWorkflowBatch(run)
					if !ok || !strings.Contains(strings.Join(active.SuccessCriteria, "\n"), "caller:value.py::previous(-5)") || !proofFollowupPurpose(active.Purpose) {
						t.Fatalf("missing call in review: %v", active.SuccessCriteria)
					}
					matched := false
					for _, criterion := range active.SuccessCriteria {
						if target, valid := types.ParseProofCallerCriterion(criterion); valid && target == req.Constraints[0].Target {
							matched = true
						}
					}
					if !matched {
						t.Fatalf("planner cannot recover caller criterion: %v", active.SuccessCriteria)
					}
					for _, item := range repairItemsForLedger(p, ledger) {
						if item.Kind == row.Kind && impactRepairQueueItemRequiresFollowup(item) && item.Path == "value.py" {
							return
						}
					}
					t.Fatal("missing observation not handed to controller")
				}
				return
			}
			t.Fatal("requested observation disappeared")
		})
	}
}

func hasCallerStatus(ledger types.VerificationProofLedger, status types.VerificationProofLedgerItemStatus) bool {
	for _, row := range ledger.Obligations {
		if row.Kind == "caller_observation" && row.Status == status {
			return true
		}
	}
	return false
}
