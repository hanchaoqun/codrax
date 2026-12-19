package tool

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC430OriginReview(t *testing.T) {
	const objective = "Run existing tests, report `count --view`, and check the caller's own output."
	const runner = `{"argv":["chosen-runner"],"working_dir":".","stdout_contract_ref":{"report_as":"runner-text"}}`
	const command = `{"argv":["count","--view"],"working_dir":".","stdout_contract_ref":{"report_as":"view"}}`
	const caller = `{"id":"caller","kind":"observable","operator":"returns","expected":"private-result"}`
	const check = `{"id":"other","kind":"stdout","operator":"contains","expected":"private-text","required":true,"polarity":"expected"}`
	const marker = "Optional stdout review"
	emit := func(commands, rows, extra string) (*types.WriteAnalysisIR, types.ToolResult) {
		t.Helper()
		bus := protectedReadBus(t, originTestFile)
		bus.Mutable.SetObjective(objective)
		bus.Mutable.AppendDispatchToolResult(protectedReadResult(t, bus, originTestFile))
		raw := json.RawMessage(`{"task":{"kind":"bugfix","scope":"micro","summary":"Repair output"},"risk":{"overall":"low"},
			"constraints":[{"kind":"run_existing_test","target":"` + originTestFile + `"}` + extra + `],
			"command_invocations":[` + commands + `],"behavior_contracts":[` + rows + `]}`)
		r, err := (&EmitWriteAnalysis{}).Execute(bus, raw)
		if err != nil {
			t.Fatal(err)
		}
		return bus.Mutable.WriteAnalysisIR(), r
	}
	mixed := runner + "," + command
	_, base := emit(mixed, caller, "")
	if base.Success || base.Repair == nil || base.Repair.Code != "write_command_origin_required" ||
		!slices.Equal(base.Repair.Fields, []string{"command_invocations[0].stdout_contract_ref"}) || strings.Contains(base.Summary, marker) {
		t.Fatalf("missing original runner-only repair: %+v", base.Repair)
	}
	for _, op := range []string{"equals", "contains", "not_contains"} {
		row := strings.Replace(check, "contains", op, 1)
		ir, r := emit(mixed, caller+","+row, "")
		if ir != nil || r.Success || r.Repair == nil || r.Repair.Code != base.Repair.Code ||
			!slices.Equal(r.Repair.Fields, base.Repair.Fields) || !reflect.DeepEqual(r.Repair.Metadata, base.Repair.Metadata) ||
			!slices.Equal(r.UnresolvedCommandMentions, base.UnresolvedCommandMentions) {
			t.Fatalf("review changed origin failure or pending mentions: %+v", r)
		}
		for _, want := range []string{marker, "behavior_contracts[1]", "independent", "string ID"} {
			if !strings.Contains(r.Summary, want) || !strings.Contains(r.Repair.Hint, want) {
				t.Errorf("%s missing %s in origin repair: %s", op, want, r.Summary)
			}
		}
		for _, unwanted := range []string{"behavior_contracts[0]", "command_invocations[1]", "private-", "chosen-runner", "count --view", "runner-text"} {
			if strings.Contains(r.Summary+r.Repair.Hint, unwanted) {
				t.Errorf("review leaked %s", unwanted)
			}
		}
		// The same independent output comparison is legal without the invented
		// runner. It must retain its own obligation, not borrow command evidence.
		ir, r = emit(command, caller+","+row, "")
		if !r.Success || ir == nil || r.Repair != nil || strings.Contains(r.Summary, marker) {
			t.Fatalf("valid coexistence rejected: %s", r.Summary)
		}
		got := ir.Request.BehaviorContracts
		if len(got) != 3 || got[0].CommandObservation != nil || got[0].Expected != "private-result" ||
			got[1].CommandObservation != nil || !got[1].Required || string(got[1].Operator) != op || got[1].Expected != "private-text" ||
			got[2].CommandObservation == nil || got[2].CommandObservation.LiteralSupport == "" || got[2].Expected != "" {
			t.Fatalf("changed independent obligations: %+v", got)
		}
	}
	for _, tc := range []struct{ commands, rows, extra string }{
		{runner, check, ""},
		{strings.Replace(mixed, `"stdout_contract_ref":{"report_as":"view"}`, `"exit_code_contract_ref":{"report_as":"view"}`, 1), check, ""},
		{strings.Replace(mixed, `{"report_as":"view"}`, `"other"`, 1), check, ""},
		{mixed, strings.Replace(check, "stdout", "command_result", 1), ""},
		{mixed, strings.Replace(check, `"polarity":"expected"`, `"polarity":"observed"`, 1), ""},
		{mixed, check, `,{"kind":"unresolved_command_request","target":"other","note":"caller's own output"}`},
	} {
		if ir, r := emit(tc.commands, tc.rows, tc.extra); ir != nil || r.Success || r.Repair == nil || r.Repair.Code != base.Repair.Code || strings.Contains(r.Summary, marker) {
			t.Errorf("unrelated origin case got review: %s", r.Summary)
		}
	}
	var rows []string
	for i := range 20 {
		rows = append(rows, strings.Replace(check, "other", string(rune('a'+i)), 1))
	}
	_, many := emit(mixed, strings.Join(rows, ","), "")
	if strings.Count(many.Summary, marker) != 1 || strings.Count(many.Summary, "behavior_contracts[") != 3 || len(many.Summary)-len(base.Summary) > 400 {
		t.Errorf("unbounded or absent review: %s", many.Summary)
	}
}

func TestHMC430CommandReportScope(t *testing.T) {
	if !strings.Contains(types.WriteCommandReportTeaching, "even under another ID") {
		t.Fatal("report-only ownership must refer to the channel, not just the ID")
	}
}
