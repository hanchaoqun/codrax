package orchestrator

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	repotypes "github.com/hanchaoqun/codrax/internal/tool/repomap/types"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC463ProofFunctionReview(t *testing.T) {
	const src = "def increment(value):\n    return value + 1\n\ndef previous(value):\n    return value - 1\n"
	f := newControllerRegistrationSource(t, "slice-1", src)
	p, ctx := f.source, f.o.busCtx
	p.VerificationProbes = []types.VerificationProbe{{ID: "actual", Language: "python", WorkingDir: ".", ChangedSymbolRefs: []string{"path:value.py", "increment"}, ContractRefs: []string{"increment-result"}, Code: "from value import increment\nassert increment(4)==5\n"}}
	ctx.Mutable.SetChangePlan(p)
	ctx.PipelineStage = types.StageVerify
	controllerRegistrationTool(t, ctx, (&tool.RunTests{}).Execute, map[string]any{})
	report := ctx.Mutable.ChangeReport()
	file, whole := reviewExecutionFile(p, report, "value.py")
	if file == nil || whole != nil || !report.Passed || types.BehaviorContractRefHasVerificationWitness(p, report, "increment-result") {
		t.Fatal("invalid partial execution fixture")
	}
	seen := 0
	for _, s := range file.Symbols {
		if s.Name != "increment" && s.Name != "previous" {
			continue
		}
		finding := types.PatchReviewFinding{Path: file.RelPath, SubjectSymbol: string(repotypes.DeriveSymbolID(file, &s)), EvidenceRef: fmt.Sprintf("%s:%d", file.RelPath, s.Line)}
		if (reviewProofFunction(p, report, finding, file, whole) != nil) != (s.Name == "increment") {
			t.Fatalf("wrong execution for %s", s.Name)
		}
		seen++
		if s.Name == "previous" {
			continue
		}
		bad := finding
		bad.EvidenceRef = "value.py:2"
		if reviewProofFunction(p, report, bad, file, whole) != nil {
			t.Fatal("accepted wrong declaration line")
		}
		path := filepath.Join(p.WorktreePath, file.RelPath)
		if err := os.WriteFile(path, []byte(src+"# new generation\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if reviewProofFunction(p, report, finding, file, whole) != nil {
			t.Fatal("stale graph accepted after change")
		}
		if err := os.WriteFile(path, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if seen != 2 {
		t.Fatal("missing graph declarations")
	}
}
