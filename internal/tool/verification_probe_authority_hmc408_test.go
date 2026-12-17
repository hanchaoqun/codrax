package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC408ProbeOutputSchemas(t *testing.T) {
	type field struct {
		Description string
		Type        string
		Properties  map[string]*field
		Items       *field
	}
	for name, data := range map[string]json.RawMessage{
		"plan": (&EmitChangePlan{}).Parameters(), "skeleton": (&EmitPlanSkeleton{}).Parameters(), "dry_run": (&RunTests{}).Parameters(),
	} {
		t.Run(name, func(t *testing.T) {
			var schema field
			if err := json.Unmarshal(data, &schema); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), "child process") {
				t.Error("missing executor observation boundary")
			}
			probes := []*field{schema.Properties["verification_probe"]}
			if name != "dry_run" {
				probes[0] = schema.Properties["verification_probes"].Items
				if name == "plan" {
					probes = append(probes, schema.Properties["changes"].Items.Properties["verification_probes"].Items)
				}
			}
			for _, p := range probes {
				f := p.Properties["expected_stdout"]
				if f == nil || f.Type != "array" || f.Items == nil || f.Items.Type != "string" || !strings.Contains(f.Description, `["42"]`) ||
					!strings.Contains(f.Description, "this probe") || !strings.Contains(f.Description, "separate command") ||
					!strings.Contains(f.Description, "silent assertions") {
					t.Errorf("ambiguous output schema: %+v", f)
				}
			}
		})
	}
}

func TestHMC408ProbeOutputRepair(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		emit         func(*types.BusContext, json.RawMessage) (types.ToolResult, error)
	}{
		{"batch", `"verification_probes":[{"expected_stdout":[8,"ok"]}]`, (&EmitChangePlan{}).Execute},
		{"local", `"changes":[{"verification_probes":[{"expected_stdout":8}]}]`, (&EmitChangePlan{}).Execute},
		{"skeleton", `"verification_probes":[{"expected_stdout":["ok",8]}]`, (&EmitPlanSkeleton{}).Execute},
		{"other", `"verification_probes":[{"contract_refs":[8,"ok"]}]`, (&EmitChangePlan{}).Execute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := newTestBusCtx()
			result, err := tc.emit(ctx, json.RawMessage(`{"request":"Verify this change.","summary":"Exercise the current implementation.",`+tc.fields+`}`))
			pack, ok := types.PlanRepairPackFromToolResult(result)
			if err == nil || result.Success || !ok || pack.ReasonCode != "strict_decode_failed" || ctx.Mutable.ChangePlan() != nil || ctx.Mutable.PartialChangePlan() != nil {
				t.Fatal("invalid arrays must still be rejected before staging")
			}
			for _, want := range []string{`["42"]`, "this probe", "separate command", "silent assertions"} {
				if strings.Contains(pack.RetryInstruction, want) != (tc.name != "other") {
					t.Errorf("field-local repair lacks or leaks %q: %s", want, pack.RetryInstruction)
				}
			}
		})
	}
}
