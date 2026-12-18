package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Exercise the composed controller prompt, not a synthetic confidence row.
func TestHMC416IndependentCommandControllerEvidence(t *testing.T) {
	for _, tc := range []struct {
		name             string
		operator         types.WriteBehaviorOperator
		expected, status string
	}{
		{"observed", types.WriteBehaviorOpSatisfies, "", "reported"},
		{"exact", types.WriteBehaviorOpEquals, " x\n", "assertion_satisfied"},
		{"whitespace", types.WriteBehaviorOpEquals, " x", "observed_assertion_unverified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := types.WriteCommandObservation{WorkingDir: "pkg", Argv: []string{"demo", "literal with spaces"}, Channel: types.WriteCommandStdout, LiteralSupport: types.WriteCommandArgvMention}
			exit := cmd
			exit.Channel = types.WriteCommandExitCode
			contracts := []types.WriteBehaviorContract{
				{ID: "output", Kind: types.WriteBehaviorStdout, Polarity: types.WriteBehaviorPolarityExpected, Operator: tc.operator, Expected: tc.expected, Required: true, CommandObservation: &cmd},
				{ID: "status", Kind: types.WriteBehaviorCommandResult, Polarity: types.WriteBehaviorPolarityExpected, Operator: types.WriteBehaviorOpSatisfies, Required: true, CommandObservation: &exit},
			}
			sha := strings.Repeat("a", 40)
			ir := &types.WriteAnalysisIR{Request: types.WriteRequestModel{BehaviorContracts: contracts}}
			p := &types.ChangePlan{ID: "delivery", Status: types.PlanStatusApplied, AppliedCommitSHA: sha, BehaviorContracts: contracts, WriteAnalysisIR: ir,
				PatchEffect: &types.PatchEffectRecord{RecordID: "effect", PlanID: "delivery", Source: "applied_commit", BaseRef: strings.Repeat("b", 40), HeadRef: sha, DiffFingerprint: strings.Repeat("c", 64)}}
			d, ok := types.ResolveVerificationDelivery(p)
			if !ok || !d.Valid() {
				t.Fatal("bad delivery")
			}
			r := &types.ChangeReport{PlanID: p.ID, Channel: types.ChangeReportChannelPostApplyVerify, GeneratedAt: time.Unix(100, 0), Passed: true}
			held := types.RecordIndependentExecution(p, r, d, "proc-1", cmd.SpecID(), "/bin/demo", []byte(" x\n"), nil, 7)
			m := types.NewMutableState("request")
			m.SetWriteAnalysisIR(ir)
			m.SetChangePlan(p)
			pack := types.WriteContextPackFromWriteAnalysisIR(ir)
			m.SetWriteContextPack(&pack)
			ctx := &types.AgentContext{Mode: types.ModeApply, Mutable: m}
			prompt := func(report *types.ChangeReport) string {
				m.SetChangeReport(report)
				before, _ := json.Marshal([]any{p, report})
				got := (&writeControllerEvaluator{}).BuildInitialInstruction(ctx, nil)
				after, _ := json.Marshal([]any{p, report})
				if string(before) != string(after) {
					t.Fatal("rendering modified proof")
				}
				return got
			}
			review := &types.ChangeReport{PlanID: p.ID, Channel: r.Channel, GeneratedAt: r.GeneratedAt.Add(time.Second), Passed: true}
			held.AttachToFollowup(types.WithIndependentExecutionReview(context.Background(), p, r), p, review)
			if review.IndependentExecution == nil {
				t.Fatal("same delivery lost its receipt")
			}
			for _, report := range []*types.ChangeReport{r, review} {
				got := prompt(report)
				for _, want := range []string{`contract_ref="output" channel=stdout status=` + tc.status, `contract_ref="status" channel=exit_code status=reported`, `stdout=" x\n"`, "exit_code=7", "proc-1", cmd.SpecID(), "not an edit request"} {
					if !strings.Contains(got, want) {
						t.Fatalf("missing %q in controller proof:\n%s", want, got)
					}
				}
				if strings.Count(got, "command_spec=") != 2 || strings.Count(got, `stdout=" x\n"`) != 1 ||
					strings.Contains(got, "proposed_command_only=") || strings.Contains(got, `expected=""`) || strings.Contains(got, "retained original invocation, not rerun") != (report == review) {
					t.Fatalf("conflicting proposal or execution identity: %s", got)
				}
			}
			review.IndependentExecution.Stdout = []byte("forged")
			review.VerificationConfidence = types.EffectiveVerificationConfidence(p, r)
			got := prompt(review)
			if !strings.Contains(got, `contract_ref="status" channel=exit_code status=no_matching_receipt`) || strings.Contains(got, "status=reported") || strings.Contains(got, "forged") || strings.Contains(got, "proc-1") {
				t.Fatalf("invalid receipt or old label leaked: %s", got)
			}
			m.SetWriteAnalysisIR(&types.WriteAnalysisIR{Request: types.WriteRequestModel{BehaviorContracts: []types.WriteBehaviorContract{contracts[0]}}})
			m.WriteAnalysisIR().Request.BehaviorContracts[0].CommandObservation = &types.WriteCommandObservation{WorkingDir: ".", Argv: cmd.Argv, Channel: cmd.Channel}
			if got := prompt(r); strings.Contains(got, "proc-1") {
				t.Fatal("same id from a different active specification borrowed execution")
			}
		})
	}
}
