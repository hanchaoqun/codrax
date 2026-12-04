package orchestrator

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWriteAnalysisRetryIndependentInvocationRoundTrip(t *testing.T) {
	// Contract order differs from both declaration and channel order. Same
	// argv in different directories and space/empty argument boundaries are
	// distinct. An ordinary observable remains ordinary.
	const request = "Repair the implementation and report the specified command outcomes."
	const params = `{
		"task":{"kind":"bugfix","scope":"micro","summary":"repair"},
		"risk":{"overall":"low"},
		"behavior_contracts":[
			{"id":"r-exit","kind":"command_result","subject":"process exit"},
			{"id":"p-out","kind":"stdout","operator":"equals","expected":" keep\n"},
			{"id":"ordinary","kind":"observable","subject":"application behavior"},
			{"id":"r-out","kind":"stdout","subject":"process stdout"},
			{"id":"r-other","kind":"command_result","subject":"process exit"}
		],
		"command_invocations":[
			{"working_dir":"pkg","argv":["tool","a b",""],"stdout_contract_ref":"p-out"},
			{"working_dir":".","argv":["tool","a","b"],"exit_code_contract_ref":"r-other"},
			{"working_dir":".","argv":["tool","a b",""],"stdout_contract_ref":"r-out","exit_code_contract_ref":"r-exit"}
		]}`
	emit := func(payload string) *types.WriteAnalysisIR {
		t.Helper()
		bus := &types.BusContext{Mutable: types.NewMutableState(request), Mode: types.ModePlan}
		got, err := (&tool.EmitWriteAnalysis{}).Execute(bus, json.RawMessage(payload))
		if err != nil || !got.Success {
			t.Fatalf("public emit rejected: %s (%v)", got.Summary, err)
		}
		return bus.Mutable.WriteAnalysisIR()
	}
	first := emit(params)
	before, _ := json.Marshal(first)
	template := renderWriteAnalysisRetryPayload(first)
	_, wire, ok := strings.Cut(template, "```json\n")
	if !ok {
		t.Fatal("missing retry template")
	}
	wire, rest, ok := strings.Cut(wire, "\n```")
	if !ok || rest != "" {
		t.Fatal("malformed retry template")
	}
	var in struct {
		Specs []struct {
			Dir  string   `json:"working_dir"`
			Args []string `json:"argv"`
			Out  string   `json:"stdout_contract_ref"`
			Exit string   `json:"exit_code_contract_ref"`
		} `json:"command_invocations"`
		Contracts []types.WriteBehaviorContract `json:"behavior_contracts"`
	}
	if err := json.Unmarshal([]byte(wire), &in); err != nil {
		t.Fatal(err)
	}
	if len(in.Specs) != 3 || len(in.Contracts) != 5 {
		t.Fatal("lost or duplicated an invocation or contract")
	}
	if a, b, c := in.Specs[0], in.Specs[1], in.Specs[2]; a.Dir != "." || a.Exit != "r-exit" || a.Out != "r-out" || !reflect.DeepEqual(a.Args, []string{"tool", "a b", ""}) || b.Dir != "pkg" || b.Out != "p-out" || b.Exit != "" || !reflect.DeepEqual(b.Args, a.Args) || c.Dir != "." || c.Out != "" || c.Exit != "r-other" || !reflect.DeepEqual(c.Args, []string{"tool", "a", "b"}) {
		t.Fatal("wrong invocation/channel ownership")
	}
	for _, c := range in.Contracts {
		if c.CommandObservation != nil {
			t.Fatal("producer-only binding in public retry wire")
		}
	}
	second := emit(wire)
	if !reflect.DeepEqual(first.Request.BehaviorContracts, second.Request.BehaviorContracts) || second.Request.BehaviorContracts[1].Expected != " keep\n" {
		t.Fatal("re-emission changed a contract")
	}
	after, _ := json.Marshal(first)
	if string(before) != string(after) || template != renderWriteAnalysisRetryPayload(second) {
		t.Fatal("render mutated its input or did not stabilize")
	}
}

func TestWriteAnalysisRetryLegacyBytesAndIsolation(t *testing.T) {
	const request = "Repair the implementation. Separately run toolbox inspect --format json in packages/widget; report actual stdout and exit status."
	old := &types.BusContext{Mutable: types.NewMutableState(request), Mode: types.ModePlan}
	got, err := (&tool.EmitWriteAnalysis{}).Execute(old, []byte(`{"task":{"kind":"bugfix","scope":"micro","summary":"repair the implementation"},"risk":{"overall":"low"},"behavior_contracts":[{"id":"out","kind":"stdout","subject":"process standard output"},{"id":"exit","kind":"command_result","subject":"process exit"}]}`))
	if err != nil || !got.Success {
		t.Fatal("ordinary emit", err, got.Summary)
	}
	// Complete prompt digest, including whitespace, prior public JSON shape
	// and instructions on main before the inverse projection existed.
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(renderWriteAnalysisRetryPayload(old.Mutable.WriteAnalysisIR())))); got != "ca7b38699a3c5508a0629a2332410e46324e018f3482f9d6482459bd8fa6624b" {
		t.Fatalf("legacy retry bytes changed: %s", got)
	}

	c := types.WriteBehaviorContract{ID: "x", Kind: types.WriteBehaviorCommandResult, CommandObservation: &types.WriteCommandObservation{Channel: types.WriteCommandExitCode, WorkingDir: ".", Argv: []string{"tool", ""}}, Transition: &types.WriteBehaviorTransition{Steps: []types.WriteBehaviorTransitionStep{{Operation: "open"}}}}
	ir := &types.WriteAnalysisIR{Request: types.WriteRequestModel{BehaviorContracts: []types.WriteBehaviorContract{c}}}
	copyIR := cloneWriteAnalysisIRForQualityRepair(ir)
	copyIR.Request.BehaviorContracts[0].CommandObservation.Argv[1] = "changed"
	copyIR.Request.BehaviorContracts[0].CommandObservation.WorkingDir = "pkg"
	copyIR.Request.BehaviorContracts[0].Transition.Steps[0].Operation = "changed"
	if c.CommandObservation.Argv[1] != "" || c.CommandObservation.WorkingDir != "." || c.Transition.Steps[0].Operation != "open" {
		t.Fatal("repair modified the original contract generation")
	}

	for _, invalid := range []func([]types.WriteBehaviorContract){
		func(cs []types.WriteBehaviorContract) { cs[0].CommandObservation.Channel = "other" },
		func(cs []types.WriteBehaviorContract) { cs[0].CommandObservation.WorkingDir = "../x" },
		func(cs []types.WriteBehaviorContract) { cs[0].ID = "" },
		func(cs []types.WriteBehaviorContract) { cs[1] = cs[0]; cs[1].ID = "y" }, // two owners for one channel
	} {
		trial := cloneWriteAnalysisIRForQualityRepair(ir)
		trial.Request.BehaviorContracts = append(trial.Request.BehaviorContracts, types.WriteBehaviorContract{ID: "z", Kind: types.WriteBehaviorObservable})
		invalid(trial.Request.BehaviorContracts)
		before, _ := json.Marshal(trial)
		if template := renderWriteAnalysisRetryPayload(trial); template != "" {
			t.Fatal("non-representable IR turned into a weaker repair template")
		}
		after, _ := json.Marshal(trial)
		if string(before) != string(after) {
			t.Fatal("failure mutated the original IR")
		}
	}
}
