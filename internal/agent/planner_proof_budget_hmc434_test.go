package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC434ProofReadExhaustionPreservesCurrentChoices(t *testing.T) {
	for _, mode := range []string{"authorized", "failed_reads", "revoked", "other_root", "probe_only"} {
		t.Run(mode, func(t *testing.T) {
			ctx := proofFollowupReadContext(t)
			ctx.RepoRoot = t.TempDir()
			if mode != "probe_only" {
				sha := strings.Repeat("a", 40)
				delivery := types.VerificationDeliverySnapshot{SourcePlanID: "source", AppliedCommitSHA: sha,
					PatchEffect: &types.PatchEffectRecord{PlanID: "source", RecordID: "effect", Source: "applied_commit", HeadRef: sha, DiffFingerprint: strings.Repeat("b", 64)}}
				if err := ctx.Mutable.AuthorizeNativeTestRegistration(ctx.RepoRoot, delivery, []types.WriteBehaviorContract{{ID: "behavior"}}, []string{"widget.py"}); err != nil {
					t.Fatal(err)
				}
			}
			e := newPlannerEvaluatorForTest(t)
			initial := e.BuildInitialInstruction(ctx, nil)
			if strings.Contains(initial, "permits read-only existing-test registration") != (mode != "probe_only") {
				t.Fatal("initial prompt does not match dispatch")
			}
			n := plannerHandoffSynthesisBaseReadBudget
			if mode == "failed_reads" {
				n = plannerReadFailureBudget
			}
			for i := 0; i < n; i++ {
				e.ObserveToolResults(ctx, LoopObservation{CurrentToolResults: []types.ToolResult{{ToolName: "read_file", Success: mode != "failed_reads"}}})
			}
			switch mode {
			case "revoked":
				ctx.Mutable.RevokeNativeTestRegistrationAuthorization()
			case "other_root":
				ctx.RepoRoot = t.TempDir()
			}
			obs := LoopObservation{Phase: PhaseMidLoop, CurrentToolResults: []types.ToolResult{{ToolName: "read_file", Repair: &types.ToolRepair{Code: unavailableToolSurfaceCode}}}}
			e.ObserveToolResults(ctx, obs)
			signal := e.Observe(ctx, obs)
			choices := toolSchemaNameSet(e.FilterToolSchemas(ctx, proofFollowupReadSchemas()))
			allowed := mode == "authorized" || mode == "failed_reads"
			if !signal.HintRequested || choices["read_file"] || choices[emitPlanSkeletonToolName] != allowed ||
				!strings.Contains(signal.Hint, "changes: []") || !strings.Contains(signal.Hint, "verification_probes[]") ||
				strings.Contains(signal.Hint, "project_test_observations[]") != allowed {
				t.Fatalf("proof hint and live surface diverged: %v %s", choices, signal.Hint)
			}
			if allowed && (!strings.Contains(signal.Hint, "entire") || !strings.Contains(signal.Hint, "do not combine") ||
				strings.Contains(signal.Hint, "and at least one `verification_probes[]`")) {
				t.Fatalf("registration cannot invent unread test files or require a probe: %s", signal.Hint)
			}
		})
	}
}
