package tool

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC424RepairSingleCommandCitationPreservesChannels(t *testing.T) {
	const operand = "export report"
	const command = "print-summary --title '" + operand + "'"
	const raw = "Keep the tests. Report both channels of `" + command + "`."
	spec := writeRequestedInvocation{WorkingDir: "lib", Argv: []string{"print-summary", "--title", operand}, StdoutRef: "actual", ExitCodeRef: "code"}
	contracts := []types.WriteBehaviorContract{
		{ID: "actual", Kind: types.WriteBehaviorStdout, Required: true},
		{ID: "code", Kind: types.WriteBehaviorCommandResult, Required: true},
		{ID: "direct", Kind: types.WriteBehaviorObservable, Subject: "use the caller API directly"},
	}
	emit := func(objective, note string, s writeRequestedInvocation) (*types.WriteAnalysisIR, types.ToolResult) {
		hints := []types.WriteConstraint{{}, {Kind: types.WriteConstraintRunExistingTest, Target: originTestFile},
			{Kind: writeConstraintCommandLiteral, Target: "code", Note: note}}
		return emitCommandOriginFixture(t, objective, raw, hints, contracts, []writeRequestedInvocation{s})
	}
	const wrong = command + " (directory and explanation are not part of the command)"
	ir, result := emit(raw, wrong, spec)
	if ir != nil || result.Success || result.Repair == nil || result.Repair.Code != "write_command_origin_required" || len(result.UnresolvedCommandMentions) != 0 {
		t.Fatalf("invalid citation minted evidence: %+v", result)
	}
	// The public tool adds its JSON surface after validation. That must
	// point to the same single wire field, with no channel retargeting.
	var surface struct {
		Paths []string `json:"failing_field_paths"`
	}
	schema := result.Repair.Metadata["tool_json_surface"]
	if !slices.Equal(result.Repair.Fields, []string{"constraints[2].note"}) || len(result.Repair.Metadata) != 1 ||
		json.Unmarshal([]byte(schema), &surface) != nil || !slices.Equal(surface.Paths, []string{"$.constraints[2].note"}) ||
		strings.Contains(schema, "print-summary") || strings.Contains(schema, operand) ||
		!strings.Contains(result.Summary, "command_invocations[0]") || !strings.Contains(result.Summary, "constraints[2].note") ||
		strings.Contains(result.Summary, "print-summary") || strings.Contains(result.Summary, "export report") {
		t.Errorf("citation-only error blamed valid channels or echoed data: %+v", result.Repair)
	}
	for _, objective := range []string{"Keep the original tests.", raw + " " + command} {
		ir, r := emit(objective, wrong, spec)
		if ir != nil || r.Success || r.Repair == nil || slices.Contains(r.Repair.Fields, "constraints[2].note") || !slices.Contains(r.Repair.Fields, "command_invocations[0].stdout_contract_ref") {
			t.Error("missing or ambiguous command was promoted using the echo", r.Summary)
		}
	}
	// Literal shell delimiters in argv change the operand; no auto-unquoting.
	changed := spec
	changed.Argv = slices.Clone(spec.Argv)
	changed.Argv[2] = "'" + operand + "'"
	if accepted, r := emit(raw, command, changed); accepted != nil || r.Success {
		t.Fatal("silently changed argv")
	}
	got, r := emit(raw, command, spec)
	if !r.Success || got == nil {
		t.Fatal(r.Summary)
	}
	rows := got.Request.BehaviorContracts
	if len(rows) != 3 || rows[0].CommandObservation == nil || rows[1].CommandObservation == nil || rows[2].CommandObservation != nil ||
		rows[0].CommandObservation.Channel != types.WriteCommandStdout || rows[1].CommandObservation.Channel != types.WriteCommandExitCode ||
		!slices.Equal(rows[0].CommandObservation.Argv, spec.Argv) || rows[0].CommandObservation.WorkingDir != "lib" {
		t.Fatal("retry must retain both channels and keep caller separate", rows)
	}
}
