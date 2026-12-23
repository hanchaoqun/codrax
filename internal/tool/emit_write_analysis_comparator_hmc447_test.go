package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC447ComparatorTeaching(t *testing.T) {
	registry := skill.NewRegistry()
	skill.RegisterDefaults(registry)
	sk, err := registry.Get("write-analysis-skill")
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Join(sk.Workflow, "\n")
	if !strings.Contains(body, "shared rule across inputs") || !strings.Contains(body, "equals or returns") ||
		!strings.Contains(body, "Omit comparator") ||
		!strings.Contains(body, "same_as") || strings.Contains(body, "attach that reference as comparator") {
		t.Error("analysis must distinguish a shared rule from a separate comparison")
	}
	var schema map[string]any
	if err := json.Unmarshal((&EmitWriteAnalysis{}).Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"properties", "behavior_contracts", "items", "properties", "comparator", "properties"} {
		schema, _ = schema[key].(map[string]any)
	}
	for key, want := range map[string]string{
		"relation":     "equal observations",
		"expected":     "not a constant",
		"evidence_ref": "reference's own",
	} {
		field, _ := schema[key].(map[string]any)
		desc, _ := field["description"].(string)
		if !strings.Contains(desc, want) {
			t.Errorf("comparator.%s missing %q: %q", key, want, desc)
		}
	}
}

func TestHMC447ExplicitComparisonKeepsSeparateSources(t *testing.T) {
	bus := newTestBusForWriteAnalysis()
	res, err := (&EmitWriteAnalysis{}).Execute(bus, json.RawMessage(`{
		"task":{"kind":"bugfix","scope":"micro","summary":"match the reference decoder for empty input"},
		"risk":{"overall":"low"},
		"behavior_contracts":[{
			"id":"empty","kind":"invariant","subject":"fast(empty)","operator":"equals","expected":"0","evidence_ref":"test.py:8",
			"comparator":{"subject":"reference(empty)","operator":"equals","expected":"0","relation":"same_as","evidence_ref":"test.py:23"}
		}]
	}`))
	if err != nil || !res.Success {
		t.Fatalf("comparison rejected: %v %s", err, res.Summary)
	}
	got := bus.Mutable.WriteAnalysisIR().Request.BehaviorContracts
	if len(got) != 1 || got[0].EvidenceRef != "test.py:8" || got[0].Comparator == nil ||
		got[0].Comparator.Relation != types.WriteBehaviorComparatorSameAs || got[0].Comparator.EvidenceRef != "test.py:23" {
		t.Fatalf("independent source bindings lost: %+v", got)
	}
}
