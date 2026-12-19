package skill

import (
	"strings"
	"testing"
)

func TestHMC434DependencyRoleTeaching(t *testing.T) {
	cfg := BuildAnalysisSkill()
	workflow := strings.Join(append([]string{cfg.Goal, cfg.OutputFormat}, cfg.Workflow...), "\n")
	for name, face := range map[string]string{
		"workflow":    workflow,
		"role schema": AnalysisRuntimeDimensionSchemaTeaching,
	} {
		for _, want := range []string{
			"the dependency responsible for a delay",
			"use required `causal_attribution`, not `relation_path`",
			"Keep any separate `target_effect_verdict`",
			"a path plus a verdict alone does not request cause discovery",
		} {
			if strings.Count(face, want) != 1 {
				t.Errorf("%s must teach %q exactly once", name, want)
			}
		}
	}
	for name, face := range map[string]string{"workflow": workflow, "scope schema": AnalysisRuntimeScopeSchemaTeaching} {
		for _, rule := range []string{AnalysisRuntimeMixedCausalVerdictTeaching, AnalysisRuntimeConflictingClassifierRepairTeaching} {
			if strings.Count(face, rule) != 1 {
				t.Errorf("%s lost or duplicated independent verdict/repair rule", name)
			}
		}
	}
}
