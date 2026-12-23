package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC452OnceProbeTeaching(t *testing.T) {
	type field struct {
		Description string
		Properties  map[string]field
		Items       *field
	}
	schema := func(raw json.RawMessage) map[string]field {
		t.Helper()
		var root field
		if err := json.Unmarshal(raw, &root); err != nil {
			t.Fatal(err)
		}
		return root.Properties
	}
	plan := schema((&EmitChangePlan{}).Parameters())
	if plan["changes"].Items == nil {
		t.Fatal("missing change-local schema")
	}
	registry := skill.NewRegistry()
	skill.RegisterDefaults(registry)
	planner, err := registry.Get("change-plan-skill")
	if err != nil {
		t.Fatal(err)
	}
	// Check each location, not a global substring in the full plan schema:
	// the planner can author the same probe at either level.
	for name, body := range map[string]string{
		"planner":  strings.Join(planner.Workflow, "\n"),
		"plan":     plan["verification_probes"].Description,
		"local":    plan["changes"].Items.Properties["verification_probes"].Description,
		"skeleton": schema((&EmitPlanSkeleton{}).Parameters())["verification_probes"].Description,
		"dry_run":  schema((&RunTests{}).Parameters())["verification_probe"].Properties["language"].Description,
	} {
		for _, want := range []string{types.PythonPlainProbeAuthorityTeaching, "requested import form", "User call limits override boundary-case guidance", "evaluate once and reuse the result for assertions and output", "target_execution, not target_behavior"} {
			if strings.Count(body, want) != 1 {
				t.Errorf("%s: expected one occurrence of %q", name, want)
			}
		}
	}
}
