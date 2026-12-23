package skill

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC414CommandReportHasOneDeclaration(t *testing.T) {
	r := NewRegistry()
	RegisterDefaults(r)
	sk, err := r.Get("write-analysis-skill")
	if err != nil {
		t.Fatal(err)
	}
	body := allWorkflowBodies(sk) + "\n" + sk.OutputFormat
	if strings.Count(body, types.WriteCommandReportTeaching) != 1 ||
		strings.Count(body, "report_as") != strings.Count(types.WriteCommandReportTeaching, "report_as") {
		t.Error("teach inline reports once, from the same source as the command schema")
	}
	for _, step := range sk.Workflow {
		if strings.Contains(step, types.WriteCommandReportTeaching) && !strings.HasPrefix(step, GateTeachingWriteExactContractGrounding.Text) {
			t.Error("distinguish reporting from comparison before advising explicit contracts")
		}
	}
	if strings.Contains(body, "also emit behavior_contracts[]") {
		t.Error("an inline command report must not be declared again as an explicit contract")
	}
	for _, want := range []string{"direct function call", "requested comparisons", "comparator", "polarity=observed"} {
		if !strings.Contains(body, want) {
			t.Errorf("lost ordinary behavior or comparison guidance: %s", want)
		}
	}
	for _, field := range []string{"- command_invocations[]", "argv", "working_dir", "stdout_contract_ref", "exit_code_contract_ref", "- behavior_contracts[]"} {
		if strings.Count(sk.OutputFormat, field) != 1 {
			t.Errorf("expected one output guide for %s", field)
		}
	}
}
