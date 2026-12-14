package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

func reviewedCommandFixture(t *testing.T, code string) (*types.BusContext, *types.ChangePlan, *ReviewedCommand) {
	t.Helper()
	ctx, plan, _ := existingTestDeliveryPublicFixture(t)
	root := filepath.Join(t.TempDir(), "isolated")
	b1575FixtureGit(t, ctx.RepoRoot, "worktree", "add", "--quiet", "--detach", root, "HEAD")
	ctx.RepoRoot, ctx.WorktreePath, plan.WorktreePath = root, root, root
	argv := []string{"python3", "-c", code}
	wire, _ := json.Marshal(append([]string{"."}, argv...))
	auth, err := ParseReviewedCommand(string(wire))
	if err != nil {
		t.Fatal(err)
	}
	ctx.Ctx = auth.Bind(context.Background())
	for _, channel := range []string{types.WriteCommandStdout, types.WriteCommandExitCode} {
		c := types.WriteBehaviorContract{ID: channel, Kind: types.WriteBehaviorCommandResult, Required: true, Operator: types.WriteBehaviorOpSatisfies, Polarity: types.WriteBehaviorPolarityExpected, Source: "write_analyzer",
			CommandObservation: &types.WriteCommandObservation{WorkingDir: ".", Argv: argv, Channel: channel}}
		if channel == types.WriteCommandStdout {
			c.Operator, c.Expected = types.WriteBehaviorOpEquals, "8\n"
		}
		plan.BehaviorContracts = append(plan.BehaviorContracts, c)
	}
	ctx.Mutable.SetChangePlan(plan)
	return ctx, plan, auth
}

const commandBody396 = "from widget import increment; import sys; print(increment(7)); print('different', file=sys.stderr)"

func TestIndependentExecutionPublicHMC396(t *testing.T) {
	ctx, plan, auth := reviewedCommandFixture(t, commandBody396)
	r := existingTestDeliveryPublicRun(t, ctx)
	got := r.IndependentExecution
	if !auth.used.Load() || got == nil || got.ExitCode != 0 || string(got.Stdout) != "8\n" || string(got.Stderr) != "different\n" || got.AppliedCommitSHA != plan.AppliedCommitSHA || got.InvocationID == "" {
		t.Fatalf("no distinct terminal observation: used=%v receipt=%+v status=%v", auth.used.Load(), got, r.VerificationStatus)
	}
	coverage := func(r *types.ChangeReport) int {
		return len(types.CoveredWriteBehaviorContractIDs(plan.BehaviorContracts, types.EffectiveVerificationConfidence(plan, r)))
	}
	if coverage(r) != 2 {
		t.Fatalf("reload lost the two independent observations: %+v", types.EffectiveVerificationConfidence(plan, r))
	}
	n := 0
	for _, item := range types.BuildVerificationProofLedger(plan, r, nil).Obligations {
		if item.Kind == "behavior_contract" && (item.ContractRef == "stdout" || item.ContractRef == "exit_code") {
			n++
			if item.Status != types.VerificationProofLedgerItemCovered {
				t.Errorf("ledger still reports debt: %+v", item)
			}
		}
	}
	if n != 2 {
		t.Errorf("ledger did not keep two channel obligations: %d", n)
	}
	for _, mutation := range []string{"stdout", "stderr", "exit", "invocation", "revision", "generation", "plan", "channel", "spec", "comparison", "source", "remove"} {
		wire, _ := json.Marshal(r)
		var changed types.ChangeReport
		if err := json.Unmarshal(wire, &changed); err != nil {
			t.Fatal(err)
		}
		rc := changed.IndependentExecution
		switch mutation {
		case "stdout":
			rc.Stdout = []byte("8")
		case "stderr":
			rc.Stderr = nil
		case "exit":
			rc.ExitCode = 1
		case "invocation":
			rc.InvocationID = "other"
		case "revision":
			rc.AppliedCommitSHA = strings.Repeat("0", 40)
		case "generation":
			changed.GeneratedAt = changed.GeneratedAt.Add(time.Second)
		case "plan":
			changed.PlanID = "other"
		case "channel":
			changed.Channel = ""
		case "spec":
			rc.SpecID = "other"
		case "comparison":
			plan.BehaviorContracts[0].Expected = "8"
		case "source":
			plan.AppliedCommitSHA = strings.Repeat("1", 40)
		case "remove":
			changed.IndependentExecution = nil
		}
		if coverage(&changed) != 0 {
			t.Errorf("%s: stale or forged receipt accepted", mutation)
		}
		plan.BehaviorContracts[0].Expected = "8\n"
		plan.AppliedCommitSHA = got.AppliedCommitSHA
	}
	if next := existingTestDeliveryPublicRun(t, ctx); next.IndependentExecution != nil || coverage(next) != 0 {
		t.Fatal("one-shot authority reused")
	}
}

func TestIndependentExecutionDeniedHMC396(t *testing.T) {
	for _, k := range []string{"no-grant", "wrong-argv", "wrong-root", "dirty", "pre-apply", "other-commit", "cancel"} {
		t.Run(k, func(t *testing.T) {
			ctx, p, a := reviewedCommandFixture(t, commandBody396)
			r := &types.ChangeReport{PlanID: p.ID, Channel: types.ChangeReportChannelPostApplyVerify, GeneratedAt: time.Now()}
			switch k {
			case "no-grant":
				ctx.Ctx = context.Background()
			case "wrong-argv":
				p.BehaviorContracts[0].CommandObservation.Argv[2] += " "
			case "wrong-root":
				ctx.MainRepoRoot = ctx.RepoRoot
			case "dirty":
				if err := os.WriteFile(filepath.Join(ctx.RepoRoot, "widget.py"), []byte("# drift"), 0644); err != nil {
					t.Fatal(err)
				}
			case "pre-apply":
				ctx.PipelineStage = types.StagePlan
			case "other-commit":
				p.AppliedCommitSHA = strings.Repeat("2", 40)
			case "cancel":
				var cancel context.CancelFunc
				ctx.Ctx, cancel = context.WithCancel(ctx.Ctx)
				cancel()
			}
			observeReviewedCommand(ctx, p, r, 10*time.Second)
			if r.IndependentExecution != nil || a.used.Load() {
				t.Fatal("unauthorized process started")
			}
		})
	}
}

func TestIndependentExecutionFollowupHMC396(t *testing.T) {
	ctx, p, _ := reviewedCommandFixture(t, commandBody396)
	first := existingTestDeliveryPublicRun(t, ctx)
	snapshot, ok := types.VerificationDeliverySnapshotFromAppliedPlan(p)
	if !ok || first.IndependentExecution == nil {
		t.Fatal("missing source receipt")
	}
	follow := &types.ChangePlan{
		ID: "retained", Status: types.PlanStatusNoChangeRequired, PersistenceKind: types.PlanPersistenceProofProbeOnly, WorktreePath: ctx.RepoRoot,
		TargetPaths: p.TargetPaths, VerificationProbes: []types.VerificationProbe{{ID: "check", Language: "python", Code: "import widget\nassert widget.increment(3)==4"}},
		CumulativeVerificationScope: &types.CumulativeVerificationScope{SourcePlanIDs: []string{p.ID}, AppliedSources: []types.VerificationDeliverySnapshot{snapshot}, BehaviorContracts: append([]types.WriteBehaviorContract(nil), p.BehaviorContracts...)},
	}
	ctx.Mutable.SetChangePlan(follow)
	check := func() *types.IndependentExecutionReceipt {
		r := &types.ChangeReport{PlanID: follow.ID, GeneratedAt: time.Now(), Channel: types.ChangeReportChannelPostApplyVerify}
		observeReviewedCommand(ctx, follow, r, 10*time.Second)
		return r.IndependentExecution
	}
	r := check()
	if r == nil || r.PlanID != follow.ID || r.ExecutionPlanID != p.ID || r.InvocationID != first.IndependentExecution.InvocationID || r.Seal == first.IndependentExecution.Seal {
		t.Fatalf("wrong proof-only join: %+v", r)
	}
	stale := &types.ChangeReport{PlanID: follow.ID, GeneratedAt: first.GeneratedAt, Channel: types.ChangeReportChannelPostApplyVerify}
	observeReviewedCommand(ctx, follow, stale, 10*time.Second)
	if stale.IndependentExecution != nil {
		t.Error("same timestamp cannot establish a later review")
	}
	for _, status := range []string{types.PlanStatusRejected, types.PlanStatusMerged} {
		follow.Status = status
		if check() != nil {
			t.Errorf("archived plan %s borrowed a live observation", status)
		}
	}
	follow.Status = types.PlanStatusNoChangeRequired
	follow.CumulativeVerificationScope.BehaviorContracts[0].Expected = "8"
	if check() != nil {
		t.Fatal("rewritten binding reused source observation")
	}
	follow.CumulativeVerificationScope.BehaviorContracts[0].Expected = "8\n"
	follow.CumulativeVerificationScope.AppliedSources[0].PatchEffect.RecordID = "other"
	if check() != nil {
		t.Fatal("changed effect borrowed source observation")
	}
}

func TestIndependentExecutionTerminalHMC396(t *testing.T) {
	for _, code := range []string{"import sys; print('8',end=''); sys.exit(3)", "print('a'*65537)", "import sys; print('a'*65537,file=sys.stderr)", "open('widget.py','a').write('# drift')"} {
		ctx, p, a := reviewedCommandFixture(t, code)
		r := &types.ChangeReport{PlanID: p.ID, Channel: types.ChangeReportChannelPostApplyVerify, GeneratedAt: time.Now()}
		observeReviewedCommand(ctx, p, r, 10*time.Second)
		if !a.used.Load() {
			t.Fatalf("did not run: %s", code)
		}
		if strings.Contains(code, "sys.exit") {
			rc := r.IndependentExecution
			if rc == nil || rc.ExitCode != 3 || string(rc.Stdout) != "8" {
				t.Fatalf("missing nonzero terminal %+v", rc)
			}
			covered := types.CoveredWriteBehaviorContractIDs(p.BehaviorContracts, types.EffectiveVerificationConfidence(p, r))
			if _, ok := covered["exit_code"]; !ok || len(covered) != 1 {
				t.Fatalf("trimmed stdout signed exact comparison: %v", covered)
			}
			zh := types.RenderIndependentCommandResult(p, r, true)
			if !strings.Contains(zh, "标准输出=\"8\"") || !strings.Contains(zh, "退出码=3") || !strings.Contains(zh, "未证实预期") {
				t.Fatalf("terminal: %s", zh)
			}
			r.VerificationConfidence = types.EffectiveVerificationConfidence(p, r)
			if len(types.EffectiveVerificationConfidence(nil, r)) != 0 {
				t.Fatal("unbound report replayed result")
			}
		} else if r.IndependentExecution != nil {
			t.Fatalf("invalid execution accepted: %s", code)
		}
	}
	for _, bad := range []string{`[".","python3",null]`, `[".","./python3"]`, `["../","python3"]`, `[".","python3","\u0000"]`, `[".","python3"] true`, `{"argv":["python3"]}`} {
		if _, err := ParseReviewedCommand(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
