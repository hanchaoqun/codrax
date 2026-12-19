package tool

import (
	"encoding/json"
	"strings"
	"testing"

	promptctx "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC436PerMemberTeachingOnAnalyzerAndSchema(t *testing.T) {
	pc := promptctx.BuildPromptContext(&types.AgentContext{
		AgentName: types.AgentAnalyzer, Stage: types.StageAnalyze, Objective: "report counts",
	}, skill.BuildAnalysisSkill())
	var workflow, contract string
	for _, section := range pc.SystemSections {
		switch section.Title {
		case promptctx.SectionWorkflow:
			workflow = section.Content
		case promptctx.SectionOutputFormat:
			contract = section.Content
		}
	}
	if strings.Count(workflow, skill.AnalysisAggregateInventoryTeaching) != 1 {
		t.Fatal("workflow lost the input coverage vs output roster distinction")
	}
	var schema map[string]any
	if err := json.Unmarshal((&EmitAnalysis{}).Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	predicates := schema["properties"].(map[string]any)["predicates"].(map[string]any)
	field := predicates["properties"].(map[string]any)["has_per_member_table"].(map[string]any)
	description := field["description"].(string)
	if description == "" || strings.Count(contract, description) != 1 {
		t.Error("analyzer and predicate schema must deliver one shared per-member decision rule")
	}
	for _, want := range []string{"各有多少", "how many distinct groups", "count dimensions", "逐组列出", "one row per", "named config keys", "completion obligation"} {
		if !strings.Contains(description, want) {
			t.Errorf("per-member predicate lacks %q", want)
		}
	}
}

// Replay typed declarations, not a classifier heuristic. Even an erroneous
// explicit table declaration on aggregate dimensions must still bind.
func TestHMC436PerMemberThroughCompletion(t *testing.T) {
	for _, tc := range []struct {
		name          string
		table, roster bool
	}{
		{"separate counts and boundary", false, false},
		{"independent named rows", true, true},
		{"explicit table still binds without roster dimension", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const coverage = "检查全部记录"
			phrases := []string{coverage, "成功和失败各有多少", "how many distinct groups", "说明覆盖边界"}
			roles := []string{"count", "count", "boundary"}
			if tc.roster {
				phrases = append(phrases, "逐组列出组名和数量")
				roles = append(roles, "member_set")
			}
			var dims []map[string]any
			for i, role := range roles {
				dims = append(dims, map[string]any{"index": i + 1, "label": phrases[i+1], "role": role, "source_quote": phrases[i+1], "required": true})
			}
			_, payload := mixedRuntimePayload(t, "causal_attribution", false, false)
			payload["predicates"].(map[string]any)["has_per_member_table"] = tc.table
			payload["requested_answer_dimensions"] = map[string]any{"is_dimensioned_answer": true, "confidence": .95, "dimensions": dims}
			payload["completeness_obligation"] = map[string]any{"required": true, "source_quote": coverage}
			payload["runtime_artifact_scope_profile"] = map[string]any{"requested_scope": "full_artifact", "source_quote": coverage, "confidence": .95}
			payload["runtime_question_profile"] = map[string]any{"scope": "bounded_fact_set", "fact_families": []string{"count_or_duration"}, "runtime_work_relation_requested": false, "frame_causality_requested": false, "source_quote": phrases[1], "confidence": .95}
			ok, summary, rm := executeMixedRuntime(t, strings.Join(phrases, "; "), payload)
			if !ok || rm == nil {
				t.Fatalf("emit_analysis: %s", summary)
			}
			if !rm.CompletenessObligation.IsActive() || rm.Predicates.HasPerMemberTable != tc.table || rm.Predicates.IsScalarAnswer || rm.Predicates.IsCountQuestion || types.RequestsAggregateWithoutMemberRoster(*rm) == tc.table {
				t.Fatalf("coverage or aggregate shape changed: %+v", rm.Predicates)
			}
			if rm.RequestedAnswerDimensions == nil || len(rm.RequestedAnswerDimensions.Dimensions) != len(roles) {
				t.Fatal("lost independent dimensions")
			}
			for i, d := range rm.RequestedAnswerDimensions.Dimensions {
				if !d.Required || string(d.Role) != roles[i] {
					t.Fatalf("dimension %d changed: %+v", i, d)
				}
			}
			bus := &types.BusContext{WorkDir: t.TempDir(), Mutable: types.NewMutableState(rm.RawRequest), AnalysisIR: &types.AnalysisIR{RequestModel: *rm}}
			res, err := (&EmitInvestigationComplete{}).Execute(bus, json.RawMessage(`{"reason":"all records examined","confidence":"high","result_kind":"resolved"}`))
			if err != nil || !res.Success || bus.Mutable.IsInvestigationComplete() == tc.table || (res.Repair != nil && res.Repair.Code == "principal_member_set_handoff") != tc.table {
				t.Fatalf("unexpected completion: %v %s repair=%+v", err, res.Summary, res.Repair)
			}
		})
	}
}
