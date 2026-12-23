package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC427CommandScopeTeaching(t *testing.T) {
	var schema struct {
		Properties map[string]struct{ Description string }
	}
	if err := json.Unmarshal((&EmitWriteAnalysis{}).Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	registry := skill.NewRegistry()
	skill.RegisterDefaults(registry)
	sk, err := registry.Get("write-analysis-skill")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"initial": strings.Join(sk.Workflow, "\n"),
		"retry":   skill.GateTeachingWriteExactContractGrounding.Text,
		"schema":  schema.Properties["command_invocations"].Description,
	} {
		for _, part := range []string{types.WriteCommandReportTeaching, "imports, calls or prints inside argv", "separately requested direct function call", "use equals for exact comparison"} {
			if strings.Count(text, part) != 1 {
				t.Errorf("%s: expected one shared instruction for %q", name, part)
			}
		}
	}
}

// The same call can occur both inside argv and as a separately requested
// assertion. Matching text cannot authorize dropping either declaration.
func TestHMC427ExplicitCallerAlongsideCommand(t *testing.T) {
	bus := newTestBusForWriteAnalysis()
	bus.Mutable.SetObjective("Run `python3 -c 'from api import f; print(f(7))'`, report stdout and require exit 0. Separately check that f(7) returns 8.")
	raw := json.RawMessage(`{
		"task":{"kind":"bugfix","scope":"micro","summary":"Fix public function"},
		"risk":{"overall":"low"},
		"command_invocations":[{"working_dir":".","argv":["python3","-c","from api import f; print(f(7))"],"stdout_contract_ref":{"report_as":"out"},"exit_code_contract_ref":"status"}],
		"behavior_contracts":[{"id":"status","kind":"command_result","operator":"equals","expected":"0","required":true},
			{"id":"caller","kind":"observable","subject":"f(7)","operator":"equals","expected":"8","required":true}]
	}`)
	res, err := (&EmitWriteAnalysis{}).Execute(bus, raw)
	if err != nil || !res.Success {
		t.Fatal(err, res.Summary)
	}
	got := bus.Mutable.WriteAnalysisIR().Request.BehaviorContracts
	if len(got) != 3 || got[0].ID != "status" || got[0].CommandObservation == nil || got[0].Operator != types.WriteBehaviorOpEquals || got[0].Expected != "0" ||
		got[1].ID != "caller" || got[1].CommandObservation != nil || !got[1].Required || got[1].Operator != types.WriteBehaviorOpEquals || got[1].Expected != "8" ||
		got[2].ID != "out" || got[2].CommandObservation == nil || got[2].Expected != "" {
		t.Fatalf("lost caller, exact comparison or report: %+v", got)
	}
}
