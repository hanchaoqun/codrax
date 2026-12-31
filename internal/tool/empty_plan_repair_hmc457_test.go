package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Identical request and probe. Only the scheduler receipt changes.
func TestHMC457EmptyPlanAuthorizationRepair(t *testing.T) {
	for _, entry := range []string{"full", "skeleton"} {
		for _, lane := range []string{"ordinary_append", "wrong_generation", "issued", "ordinary_edit"} {
			t.Run(entry+"/"+lane, func(t *testing.T) {
				ctx := b1704ProofContext(t, "verification_proof_followup")
				run := ctx.Mutable.WriteWorkflowRun()
				run.Batches[0].DependsOn = []string{"source"}
				receipt := &run.ProgressLedger[0]
				receipt.Stage, receipt.Status, receipt.FollowupBatchID = string(types.StageWriteController), "progress", "proof"
				payload := b1704Payload("javascript")
				switch lane {
				case "ordinary_append", "ordinary_edit":
					run.Batches[0].Purpose = "follow-up"
					receipt.Status, receipt.ReasonCode = "append_batch", ""
				case "wrong_generation":
					receipt.FollowupBatchID = "earlier"
				}
				ctx.Mutable.SetWriteWorkflowRun(run)
				if lane == "issued" || lane == "ordinary_edit" {
					delete(payload, "verification_probes")
				}
				res := b1704Execute(t, entry, ctx, payload)
				if res.Success || ctx.Mutable.ChangePlan() != nil || ctx.Mutable.PartialChangePlan() != nil {
					t.Fatal("rejected empty plan must not publish any plan")
				}
				pack := mustPlanRepairPack(t, res)
				wantReason, wantHint := "probe_only_not_authorized", "unverified"
				switch lane {
				case "issued":
					wantReason, wantHint = "changes_empty", "verification_probes[]"
				case "ordinary_edit":
					wantReason, wantHint = "changes_empty", "real edit"
				}
				if pack.ReasonCode != wantReason {
					t.Errorf("reason: got %q, want %q", pack.ReasonCode, wantReason)
				}
				summary, _, _ := strings.Cut(res.Summary, "\n")
				for _, hint := range []string{summary, pack.RetryInstruction} {
					if !strings.Contains(hint, wantHint) || strings.Contains(hint, "at least one FileChange") ||
						lane != "issued" && strings.Contains(hint, "verification_probes[]") ||
						lane != "ordinary_edit" && strings.Contains(hint, "real edit") ||
						strings.Contains(hint, "project_test_observations[]") {
						t.Errorf("incorrect retry advice: %.320s", hint)
					}
				}
				if lane == "issued" {
					if retry := b1704Execute(t, entry, ctx, b1704Payload("javascript")); !retry.Success {
						t.Fatalf("legitimate probe retry failed: %s", retry.Summary)
					}
					return
				}
				change := map[string]any{"path": "src/widget.ts", "kind": "modify", "rationale": "return the new value"}
				if entry == "full" {
					change["new_content"] = "export function widget(): number { return 2; }\n"
				}
				payload["changes"] = []any{change}
				delete(payload, "verification_probes")
				edit := b1704Execute(t, entry, ctx, payload)
				if lane == "wrong_generation" {
					if edit.Success || mustPlanRepairPack(t, edit).ReasonCode != "proof_followup_changes_without_failure" ||
						strings.Contains(edit.Summary, "Emit changes: [] with verification_probes[]") {
						t.Errorf("stale receipt may neither authorize edits nor suggest an unavailable retry: %.320s", edit.Summary)
					}
				} else if !edit.Success {
					t.Errorf("ordinary real edit blocked: %s", edit.Summary)
				}
			})
		}
	}
}

func TestHMC457RegistrationIsNotProbeAuthority(t *testing.T) {
	for _, entry := range []string{"full", "skeleton"} {
		t.Run(entry, func(t *testing.T) {
			ctx, source, _ := nativeRegistrationPublicFixture(t, nativeRegistrationTestBody)
			res := b1704Execute(t, entry, ctx, b1704Payload("python"))
			pack := mustPlanRepairPack(t, res)
			if res.Success || pack.ReasonCode != "probe_only_not_authorized" ||
				!strings.Contains(pack.RetryInstruction, "project_test_observations[]") || strings.Contains(pack.RetryInstruction, "verification_probes[]") ||
				ctx.Mutable.ChangePlan().ID != source.ID {
				t.Fatalf("registration cannot issue probes or displace applied source: %s", res.Summary)
			}
			nativeRegistrationPublicRead(t, ctx, true, 100)
			if retry := nativeRegistrationPublicEmit(t, ctx, entry, nativeRegistrationPublicPayload()); !retry.Success {
				t.Fatalf("current registration was not preserved: %s", retry.Summary)
			}
		})
	}
}
