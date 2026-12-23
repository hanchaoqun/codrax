package tool

import (
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC418CommandCitationRepairsOnlyOrigin(t *testing.T) {
	const objective = "Keep the existing tests; report `count --view` and verify its exit code."
	keep := types.WriteConstraint{Kind: types.WriteConstraintRunExistingTest, Target: originTestFile}
	cite := types.WriteConstraint{Kind: writeConstraintCommandLiteral, Target: "out", Note: "count --view"}
	specs := []writeRequestedInvocation{{WorkingDir: ".", Argv: []string{"count", "--view"}, StdoutRef: "out", ExitCodeRef: "status"}}
	emit := func(rows ...types.WriteConstraint) (*types.WriteAnalysisIR, types.ToolResult) {
		return emitCommandOriginFixture(t, objective, "", append([]types.WriteConstraint{{}, keep}, rows...), []types.WriteBehaviorContract{
			{ID: "out", Kind: types.WriteBehaviorStdout, Required: true},
			{ID: "status", Kind: types.WriteBehaviorCommandResult, Operator: types.WriteBehaviorOpEquals, Expected: "0", Required: true},
		}, specs)
	}
	for _, tc := range []struct {
		name, target, note string
		anchored           bool
	}{
		{"same channel", "out", cite.Note, true}, {"other channel", "status", cite.Note, true}, {"conflict", "status", "count --extra", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			duplicate := cite
			duplicate.Target, duplicate.Note = tc.target, tc.note
			ir, r := emit(cite, duplicate)
			if ir != nil || r.Success || r.Repair == nil || r.Repair.Code != "write_command_origin_required" {
				t.Fatal("failed proposal minted IR or lost repair")
			}
			if strings.Contains(r.Summary, "count --") || !strings.Contains(r.Summary, "constraints[2]") || !strings.Contains(r.Summary, "constraints[3]") {
				t.Errorf("need input-local fields and no echo: %s", r.Summary)
			}
			if tc.anchored {
				if !slices.Equal(r.UnresolvedCommandMentions, []string{cite.Note}) || !slices.Equal(r.Repair.Fields, []string{"constraints[3]"}) {
					t.Errorf("lost debt or marked valid outputs for repair: %+v %v", r.Repair, r.UnresolvedCommandMentions)
				}
			} else if len(r.UnresolvedCommandMentions) > 0 {
				t.Fatal("conflicting citations treated as grounded")
			}
		})
	}
	ir, r := emit(cite)
	if ir == nil || !r.Success {
		t.Fatal(r.Summary)
	}
	cs := ir.Request.BehaviorContracts
	if len(cs) != 2 || cs[0].CommandObservation == nil || cs[1].CommandObservation == nil || cs[1].Operator != types.WriteBehaviorOpEquals || cs[1].Expected != "0" {
		t.Fatalf("channel loss %+v", cs)
	}
}
