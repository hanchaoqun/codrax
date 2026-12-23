package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC450DirectCallOriginRepair(t *testing.T) {
	const objective = "Run existing tests. Separately call f(7) and report its return value."
	constraints := []types.WriteConstraint{
		{Kind: types.WriteConstraintRunExistingTest, Target: originTestFile},
		{Kind: writeConstraintCommandLiteral, Target: "call", Note: "call f(7)"},
	}
	contracts := []types.WriteBehaviorContract{
		{ID: "suite", Kind: types.WriteBehaviorCommandResult},
		{ID: "call", Kind: types.WriteBehaviorStdout, Expected: "guessed-output"},
	}
	specs := []writeRequestedInvocation{
		{WorkingDir: ".", Argv: []string{"chosen-runner"}, ExitCodeRef: "suite"},
		{WorkingDir: ".", Argv: []string{"interpreter", "-c", "print(f(7))"}, StdoutRef: "call"},
	}
	ir, r := emitCommandOriginFixture(t, objective, "", constraints, contracts, specs)
	if ir != nil || r.Success || r.Repair == nil || r.Repair.Code != "write_command_origin_required" || len(r.UnresolvedCommandMentions) != 0 {
		t.Fatalf("invented processes must not supply command evidence: %+v", r)
	}
	var schema struct {
		Properties map[string]struct{ Description string }
	}
	if err := json.Unmarshal((&EmitWriteAnalysis{}).Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"schema":    schema.Properties["command_invocations"].Description + schema.Properties["constraints"].Description,
		"grounding": skill.GateTeachingWriteExactContractGrounding.Text,
		"repair":    r.Repair.Hint,
		"summary":   r.Summary,
	} {
		for _, want := range []string{types.WriteCommandScopeTeaching, "inputs and requested observations", "do not invent a result", "return value into stdout or report_as", "Only a separately requested process missing exact argv or cwd"} {
			if strings.Count(text, want) != 1 {
				t.Errorf("%s: expected one instruction for %q: %s", name, want, text)
			}
		}
	}
	if strings.Count(r.Repair.Hint, types.WriteConstraintUnresolvedCommand) != 1 || strings.Contains(r.Repair.Hint, "guessed-output") {
		t.Fatalf("bad citation must not suggest a second unresolved fallback or echo a guess: %s", r.Repair.Hint)
	}
}
