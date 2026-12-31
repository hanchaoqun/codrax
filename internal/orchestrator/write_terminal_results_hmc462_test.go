package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Consume the sealed run through the ordinary terminal publisher. No worktree
// is needed to report what the selected native execution observed at the time.
func TestHMC462TerminalArchive(t *testing.T) {
	path := os.Getenv("CODRAX_HMC462_PRIOR")
	if path == "" {
		t.Skip("requires the sealed §461 B workflow")
	}
	var run types.WriteWorkflowRun
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &run) != nil || len(run.Batches) != 3 {
		t.Fatalf("invalid archived workflow: %v", err)
	}
	mu := types.NewMutableState("")
	o := &Orchestrator{busCtx: &types.BusContext{Mutable: mu, Language: "zh"}, reportDir: filepath.Dir(filepath.Dir(path))}
	batch := &run.Batches[2]
	p := o.loadDurablePlanArtifact(batch.PlanID)
	r, reason := o.loadWorkflowAttemptReport(latestBatchReportAttempt(*batch, batch.VerifyRef, batch.PlanID))
	if !types.IsPersistedNativeTestRegistrationPlan(p) || r == nil {
		t.Fatalf("missing read-only registration: %s", reason)
	}
	mu.SetChangePlan(p)
	mu.SetChangeReport(r)
	mu.SetWriteWorkflowRun(&run)
	o.publishWriteWorkflowCompletionResult(run, "done")
	got := mu.Result()
	for _, want := range []string{"test_negative_integers", "test_positive_integers", "test_zero", "decrement(12)", "2 次", "均返回 11", "未完全验证"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("missing or duplicated %s: %s", want, got)
		}
	}
	if strings.Count(got, "：通过") != 3 || strings.Contains(got, "直接调用一次") {
		t.Errorf("incorrect native or caller verdict: %s", got)
	}
	batch.VerifyRef = ""
	mu.SetWriteWorkflowRun(&run)
	mu.SetResult("")
	o.publishWriteWorkflowCompletionResult(run, "done")
	if strings.Contains(mu.Result(), "test_zero") {
		t.Error("unselected native report displayed")
	}
}
