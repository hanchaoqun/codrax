package agent

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC464ProofCriterionSourceRoles(t *testing.T) {
	const row = "impact_obligation=a kind=behavior_contract contract_ref=metric verification_probe_required=true"
	for _, tc := range []struct{ subject, evidence, want string }{
		{"lib.py::new", "lib.py:1-2", "analysis_support="},
		{"lib.py::new", "test_lib.py:8", "source_ref="},
		{"lib.py::new(4)", "lib.py:1-2", "source_ref="},
		{"lib.py::Class.new", "lib.py:1-2", "source_ref="},
	} {
		c := types.WriteBehaviorContract{ID: "metric", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpSatisfies,
			Required: true, Subject: tc.subject, EvidenceRef: tc.evidence}
		v := plannerProofPresentation{grant: &types.NativeTestRegistrationAuthorization{Contracts: []types.WriteBehaviorContract{c}}}
		got := v.criterion(row)
		if !strings.Contains(got, tc.want+tc.evidence) || !strings.Contains(got, "fresh_verification_evidence_required=true") {
			t.Errorf("lost source role for %s: %s", tc.subject, got)
		}
	}
}

// Both obligations cite the only pre-edit function. The new definition
// must be located independently, even without a successful probe.
func TestHMC464PublicPlannerDeliveredDefinition(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", root, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	const file = "pkg/math.py"
	const applied = "def increase(x):\n    return x + 1\n\n\ndef decrease(x):\n    return x - 1\n"
	git("init", "-q")
	writeRepoFile(t, root, file, "def increase(x):\n    return x\n")
	git("add", file)
	git("commit", "-qm", "base")
	writeRepoFile(t, root, file, applied)
	git("commit", "-qam", "apply")
	head := git("rev-parse", "HEAD")
	diff := git("-c", "core.quotePath=false", "show", "--format=medium", "--no-color", head)
	d := types.VerificationDeliverySnapshot{SourcePlanID: "source", AppliedCommitSHA: head, PatchEffect: &types.PatchEffectRecord{
		PlanID: "source", HeadRef: head, Source: "applied_commit", RecordID: "edit", DiffFingerprint: fmt.Sprintf("%x", sha256.Sum256([]byte(diff))),
		Files: []types.PatchEffectFile{{Path: file}},
	}}
	mu := currentBatchPromptFixture()
	ir := mu.WriteAnalysisIR()
	for _, name := range []string{"increase", "decrease"} {
		ir.Request.BehaviorContracts = append(ir.Request.BehaviorContracts, types.WriteBehaviorContract{
			ID: name, Kind: types.WriteBehaviorObservable, Subject: file + "::" + name, Operator: types.WriteBehaviorOpSatisfies,
			Expected: "integer", Required: true, Source: "write_analyzer", EvidenceRef: file + ":1-2",
		})
	}
	mu.SetWriteAnalysisIR(ir)
	run := mu.WriteWorkflowRun()
	run.ProgressLedger = []types.WriteWorkflowProgress{{BatchID: "batch-1", ReasonCode: "verification_proof_followup_requested", FollowupBatchID: "proof-2"}}
	run.Batches[1].ExpectedPaths = []string{file}
	run.Batches[1].SuccessCriteria = []string{"impact_obligation=a kind=behavior_contract contract_ref=decrease verification_probe_required=true source=verification_proof_ledger"}
	mu.SetWriteWorkflowRun(run)
	if err := mu.AuthorizeNativeTestRegistration(root, d, ir.Request.BehaviorContracts, []string{file}); err != nil {
		t.Fatal(err)
	}
	bus := &types.BusContext{Mutable: mu, RepoRoot: root, WorkDir: t.TempDir(), Mode: types.ModeApply}
	registry := tool.NewRegistry()
	tool.RegisterDefaults(registry)
	before := b1122JSON(t, []any{ir, run, mu.NativeTestRegistrationAuthorization()})
	capture := func() string {
		t.Helper()
		llm := &traceTeachingCaptureLLM{stop: errors.New("capture only")}
		planner := NewPlannerAgent(&Dependencies{LLM: llm, Tools: registry, MaxIterations: 1})
		_, err := planner.Execute(ctxbuilder.BuildAgentContext(bus, types.AgentPlanner, types.StagePlan), traceTeachingSkill(t, "change-plan-skill"))
		if !errors.Is(err, llm.stop) || llm.calls != 1 {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, msg := range llm.messages {
			b.WriteString(msg.Content)
		}
		return b.String()
	}
	got := capture()
	for _, row := range []string{"id=increase ", "id=decrease "} {
		_, after, ok := strings.Cut(got, row)
		line, _, _ := strings.Cut(after, "\n")
		want := file + ":1-2"
		if row == "id=decrease " {
			want = file + ":5-6"
		}
		if !ok || !strings.Contains(line, "analysis_support="+file+":1-2") || !strings.Contains(line, "delivered_definition="+want) {
			t.Errorf("%s missing distinct support and %s: %s", row, want, line)
		}
	}
	if strings.Contains(got, " source_ref="+file+":1-2") {
		t.Error("pre-edit coordinate still offered as the new definition")
	}
	writeRepoFile(t, root, file, "\n"+applied)
	if strings.Contains(capture(), "delivered_definition=") {
		t.Error("drifted source still supplied a delivered definition")
	}
	if !bytes.Equal(before, b1122JSON(t, []any{mu.WriteAnalysisIR(), mu.WriteWorkflowRun(), mu.NativeTestRegistrationAuthorization()})) || mu.ChangePlan() != nil || mu.ChangeReport() != nil {
		t.Error("display changed durable contracts or granted evidence")
	}
}
